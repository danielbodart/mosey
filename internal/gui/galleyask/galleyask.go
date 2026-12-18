package galleyask

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// Version is galley's protocol version, wire.Version in galley's
// package wire. galley takes only its own version and refuses any other,
// so a galley of another version is not there for moseygui, which then
// asks its own question.
const Version = 5

// Title is the question's title. galley groups its questions by title,
// as frisket's are all "Allow this request?" [D: Claude, 2026-12-18].
const Title = "Show a window?"

// maxLine is the longest line that the window may send. An answer to a
// question is one short JSON object; a longer line is no answer
// [D: Claude, 2026-12-18].
const maxLine = 4096

// ErrNotThere says that galley did not take the question: there is no
// socket, nothing listens on it, its directory or its listener fails
// the checks, or the window refused the question, as a window of
// another protocol version does. moseygui then asks its own question.
var ErrNotThere = errors.New("galley is not there")

// Socket is where galley listens, as galley's own client finds it:
// $GALLEY_SOCKET when it is set, else galley/sock in $XDG_RUNTIME_DIR,
// or "" when neither is set. main reads the two variables (AGENTS.md,
// Style) and guienv gives them here.
func Socket(galleySocket, runtimeDir string) string {
	if galleySocket != "" {
		return galleySocket
	}
	if runtimeDir == "" {
		return ""
	}
	return filepath.Join(runtimeDir, "galley", "sock")
}

// hello is wire.Hello with a question: the fields that `galley
// --question --no-markup --ok-label=Allow --cancel-label=Refuse` sends,
// with the same buttons, keys and default.
type hello struct {
	Galley int  `json:"galley"`
	Item   item `json:"item"`
}

type item struct {
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Icon    string   `json:"icon"`
	Buttons []button `json:"buttons"`
	Default int      `json:"default"`
}

type button struct {
	Answer    string `json:"answer"`
	Label     string `json:"label"`
	Key       string `json:"key"`
	Underline int    `json:"underline"`
}

// answerOK is galley's answer for the OK button, here Allow.
const answerOK = "ok"

// Question is the line that asks text: Refuse, then Allow, and Allow is
// the default, so Enter answers it [D: Dan, 2026-12-17, step 26 (10)].
// The text is plain: galley shows no markup in it.
func Question(text string) []byte {
	b, err := json.Marshal(hello{Galley: Version, Item: item{
		Kind:  "question",
		Title: Title,
		Text:  text,
		Icon:  "dialog-question",
		Buttons: []button{
			{Answer: "cancel", Label: "Refuse", Key: "r", Underline: 0},
			{Answer: answerOK, Label: "Allow", Key: "a", Underline: 0},
		},
		Default: 1,
	}})
	if err != nil {
		// Only strings and ints: Marshal cannot fail.
		panic(err)
	}
	return append(b, '\n')
}

// Grant asks text in the galley at path, with Refuse and Allow, and says
// whether the answer is Allow. The answer is for one connection: galley
// keeps no rule, and the grant has no "always" (ui.md §3.4).
//
// The error wraps ErrNotThere when galley did not take the question.
// Once galley has it, every other end is Refuse: an answer other than
// Allow, the window's close with no answer, a line that is not an
// answer. The end of ctx withdraws the question from galley, and is
// Refuse with ctx's error.
func Grant(ctx context.Context, path, text string) (bool, error) {
	if path == "" {
		return false, fmt.Errorf("%w: no socket: neither GALLEY_SOCKET nor XDG_RUNTIME_DIR is set", ErrNotThere)
	}
	c, err := dial(ctx, path)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("%w: %v", ErrNotThere, err)
	}
	defer c.Close()
	// Closing the connection withdraws the question: galley drops its
	// row unanswered.
	defer context.AfterFunc(ctx, func() { c.Close() })()

	if _, err := c.Write(Question(text)); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("%w: sending the question: %v", ErrNotThere, err)
	}
	allowed, err := ReadAnswer(c)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return allowed, err
}

// ReadAnswer reads the window's lines until its answer, and says whether
// it is Allow. It passes over the lines that come before an answer, a
// notification's queued and a scale's partial, as galley's own clients
// do. An error line wraps ErrNotThere: the window refused the question.
// Anything else that is not an answer is Refuse with an error: the end
// of the lines (the window closed with no answer), a line longer than
// maxLine, or a line that is not JSON.
func ReadAnswer(r io.Reader) (bool, error) {
	br := bufio.NewReaderSize(r, maxLine)
	for {
		line, err := br.ReadSlice('\n')
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			return false, errors.New("galley sent a line too long to be an answer")
		case err != nil && len(line) > 0:
			return false, errors.New("galley closed the connection in a line")
		case err != nil:
			return false, fmt.Errorf("galley closed the question with no answer: %w", err)
		}
		var a struct {
			Answer  string          `json:"answer"`
			Error   string          `json:"error"`
			Queued  bool            `json:"queued"`
			Partial json.RawMessage `json:"partial"`
		}
		if err := json.Unmarshal(bytes.TrimSuffix(line, []byte("\n")), &a); err != nil {
			return false, fmt.Errorf("galley sent a line that is not an answer: %w", err)
		}
		if a.Error != "" {
			return false, fmt.Errorf("%w: galley refused the question: %q", ErrNotThere, a.Error)
		}
		if a.Queued || a.Partial != nil {
			continue
		}
		return a.Answer == answerOK, nil
	}
}

// dial connects to the window at path, after the checks of galley's own
// client: the socket's directory is this user's alone, and the process
// that listens runs as this user. A check of a file owner or a peer
// calls os.Getuid itself (AGENTS.md, Style).
func dial(ctx context.Context, path string) (*net.UnixConn, error) {
	dir := filepath.Dir(path)
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s is not a directory that only this user can open", dir)
	}
	var d net.Dialer
	nc, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	c := nc.(*net.UnixConn)
	uid, err := peerUID(c)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("reading the listener's uid: %w", err)
	}
	if uid != os.Getuid() {
		c.Close()
		return nil, fmt.Errorf("the window at %s runs as uid %d, not as this user", path, uid)
	}
	return c, nil
}
