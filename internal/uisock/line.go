package uisock

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// The session socket's lines (ui.md §5.2, §15).
const (
	// MaxUILine bounds one line, its LF included [derived, ui.md §15:
	// compact JSON with no needless escape takes at most about 6 bytes
	// for one TLV byte, so a surface of MaxSurface is at most about
	// 98,304 bytes of JSON; its pictures, MaxSurfaceImageBytes as
	// base64 in data: URLs, add 87,384 bytes and 23 for each prefix;
	// with the envelope, that is rounded up to a power of two]. It
	// follows MaxSurface and the bounds of the pictures. A bound open to
	// discussion, not a hard limit (ui.md §15).
	MaxUILine = 262144
	// Version is A2UI's version, which every line carries (S13,
	// jump.md §11.2).
	Version = "1.0"
	// TypeError is A2UI's error message (G20 (5), ui.md §5.3).
	TypeError = "error"
	// TypeCapabilities is the one member of the capabilities line, the
	// first line that proto writes on each connection (ui.md §5.4, B29
	// of docs/plans/base-catalog-and-themes.md). Its value is A2UI's
	// renderer_capabilities.json object, version keys and all, under a
	// name of its own [D: Dan, 2026-12-28]. So the line has no envelope
	// version: the version is the key inside.
	TypeCapabilities = "a2uiRendererCapabilities"
)

// The refusals of a line (ui.md §5.3, jump.md §11.2).
var (
	// ErrInvalid is a line outside the grammar: not one JSON object in
	// UTF-8 then LF, a duplicate member, not the envelope, or a body
	// outside its message's grammar.
	ErrInvalid = errors.New("uisock: invalid message")
	// ErrNotJSON is the part of ErrInvalid that is a framing error: a
	// line that is not one line of UTF-8 JSON. proto closes the
	// connection after it, because the next line boundary is not sure
	// (ui.md §5.3). It wraps ErrInvalid, so its error line has the code
	// "invalid".
	ErrNotJSON = fmt.Errorf("%w: not one line of JSON in UTF-8", ErrInvalid)
	// ErrInvalidCall is the part of ErrInvalid that is a function call
	// that names a catalog id that mosey does not have. A2UI answers it
	// with the code INVALID_FUNCTION_CALL [A2UI a2ui_protocol.md,
	// callRendererFunction] (§3.7 rule 5 of
	// docs/plans/base-catalog-and-themes.md). It wraps ErrInvalid.
	ErrInvalidCall = fmt.Errorf("%w: a call to a catalog that mosey does not have", ErrInvalid)
	// ErrUnsupported is a valid line of a message type that its reader
	// does not take.
	ErrUnsupported = errors.New("uisock: unsupported message")
	// ErrTooLong is a line over its bound: MaxUILine, or a message
	// type's own smaller bound.
	ErrTooLong = errors.New("uisock: a line over its bound")
)

// Refused says whether err is a refusal of a line, which proto answers
// with an error line, rather than an error of the connection itself. A
// partial line at EOF is one: the peer closed only its write side, and
// ui.md §5.3 answers it while the socket still takes a line.
func Refused(err error) bool {
	return errors.Is(err, ErrInvalid) || errors.Is(err, ErrUnsupported) || errors.Is(err, ErrTooLong) ||
		errors.Is(err, io.ErrUnexpectedEOF)
}

// LineReader reads the session socket's lines, each at most MaxUILine
// bytes with its LF.
type LineReader struct{ r *bufio.Reader }

// NewLineReader reads lines from r.
func NewLineReader(r io.Reader) *LineReader { return newLineReader(r, MaxUILine) }

// newLineReader reads lines of at most max bytes. The fuzz target uses a
// small max, so that it reaches the bound; bufio takes no size under 16.
func newLineReader(r io.Reader, max int) *LineReader {
	return &LineReader{r: bufio.NewReaderSize(r, max)}
}

// Next returns the next line with its LF; the slice is valid until the
// next call. It returns ErrTooLong for a line over the bound, io.EOF at a
// clean end, and io.ErrUnexpectedEOF for an end inside a line. Each of
// these is a framing error, after which the next line boundary is not
// sure (ui.md §5.3), so the reader is not used again.
func (l *LineReader) Next() ([]byte, error) {
	line, err := l.r.ReadSlice('\n')
	switch {
	case err == nil:
		return line, nil
	case errors.Is(err, bufio.ErrBufferFull):
		return nil, ErrTooLong
	case errors.Is(err, io.EOF) && len(line) > 0:
		return nil, io.ErrUnexpectedEOF
	}
	return nil, err
}

// Envelope is a line's message: its type, the name of the one member
// beside version, and that member's value.
type Envelope struct {
	// Type is the message type, such as "mosey_handup" or
	// "createSurface".
	Type string
	// Body is the type member's value, as raw JSON: a copy, so the line
	// stays the caller's.
	Body []byte
}

// ParseEnvelope checks line's framing in full (ui.md §5.3 step 1,
// jump.md §11.2): at most MaxUILine bytes, one line that ends in LF,
// UTF-8, one valid JSON object with no duplicate member at any depth,
// version "1.0", and exactly one other member, whose name is the type.
// Every refusal is ErrTooLong or ErrInvalid, and a line that is not one
// line of UTF-8 JSON is also ErrNotJSON; it never changes line. It
// does not judge the type: the reader that owns a type checks its body,
// and refuses a type it does not take with ErrUnsupported.
func ParseEnvelope(line []byte) (Envelope, error) {
	if len(line) > MaxUILine {
		return Envelope{}, ErrTooLong
	}
	b, ok := bytes.CutSuffix(line, []byte{'\n'})
	if !ok || bytes.IndexByte(b, '\n') >= 0 {
		return Envelope{}, fmt.Errorf("%w: not one line", ErrNotJSON)
	}
	// encoding/json would read invalid UTF-8 inside a string as U+FFFD;
	// RFC 8259 §8.1 says the text is UTF-8, so it is refused instead.
	if !utf8.Valid(b) || !json.Valid(b) {
		return Envelope{}, ErrNotJSON
	}
	if err := noDuplicates(b); err != nil {
		return Envelope{}, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return Envelope{}, fmt.Errorf("%w: not an object", ErrInvalid)
	}
	var (
		e       Envelope
		version string
	)
	for d.More() {
		t, err := d.Token()
		name, ok := t.(string)
		if err != nil || !ok {
			return Envelope{}, fmt.Errorf("%w: a member name", ErrInvalid)
		}
		switch {
		case name == "version":
			t, err := d.Token()
			if version, ok = t.(string); err != nil || !ok {
				return Envelope{}, fmt.Errorf("%w: a version that is not a string", ErrInvalid)
			}
		case e.Type != "":
			return Envelope{}, fmt.Errorf("%w: a member besides version and %s", ErrInvalid, e.Type)
		default:
			var body json.RawMessage
			if err := d.Decode(&body); err != nil {
				return Envelope{}, fmt.Errorf("%w: %v", ErrInvalid, err)
			}
			// "" is not a type: the empty name would read as "none".
			if name == "" {
				return Envelope{}, fmt.Errorf("%w: an empty message type", ErrInvalid)
			}
			e = Envelope{Type: name, Body: body}
		}
	}
	switch {
	case version != Version:
		return Envelope{}, fmt.Errorf("%w: version %q", ErrInvalid, version)
	case e.Type == "":
		return Envelope{}, fmt.Errorf("%w: no message type", ErrInvalid)
	}
	return e, nil
}

// noDuplicates refuses b, valid JSON, if any object in it has a member
// name twice, after escapes are read (ui.md §5.3 step 1): "a" and
// "a" are the same name.
func noDuplicates(b []byte) error {
	// frame is one open object or array; next says the object's next
	// token is a member name.
	type frame struct {
		object bool
		next   bool
		seen   map[string]struct{}
	}
	var stack []*frame
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if top != nil && top.object && top.next {
			if t == json.Delim('}') {
				stack = stack[:len(stack)-1]
				continue
			}
			name, _ := t.(string)
			if _, dup := top.seen[name]; dup {
				return fmt.Errorf("%w: a duplicate member %q", ErrInvalid, name)
			}
			top.seen[name] = struct{}{}
			top.next = false
			continue
		}
		// t is a value, or the end of an array. A value in an object is
		// followed by a name or the object's end.
		if top != nil && top.object {
			top.next = true
		}
		switch t {
		case json.Delim('{'):
			stack = append(stack, &frame{object: true, next: true, seen: map[string]struct{}{}})
		case json.Delim('['):
			stack = append(stack, &frame{})
		case json.Delim(']'):
			stack = stack[:len(stack)-1]
		}
	}
}

// MarshalLine writes v as one line, its LF included, as mosey writes
// every line (jump.md §11.2): json.Encoder with SetEscapeHTML(false),
// then LF, which Encode adds. It refuses a line over MaxUILine.
func MarshalLine(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, fmt.Errorf("uisock: encoding a line: %w", err)
	}
	if b.Len() > MaxUILine {
		return nil, fmt.Errorf("%w: %d bytes", ErrTooLong, b.Len())
	}
	return b.Bytes(), nil
}

// Code is an error line's code (ui.md §5.3) [choice]. None is one of
// A2UI's validation codes, so each error line is A2UI's generic error.
type Code string

// The codes of ui.md §5.3.
const (
	// CodeInvalid is a message that breaks a grammar or the catalog, or
	// names a surface that its connection does not have.
	CodeInvalid Code = "invalid"
	// CodeUnsupported is a message type that proto does not take.
	CodeUnsupported Code = "unsupported"
	// CodeTooLarge is a line over its bound, or a surface over
	// MaxSurface.
	CodeTooLarge Code = "too-large"
	// CodeLimit is a limit of ui.md §15 on the connection, the origin or
	// the session.
	CodeLimit Code = "limit"
	// CodeNotAllowed is a message that this listener may not send.
	CodeNotAllowed Code = "not-allowed"
	// CodeInvalidCall is a function call that names a catalog id that
	// mosey does not have. The name is A2UI's own [A2UI
	// a2ui_protocol.md], and it is not one of A2UI's validation codes, so
	// the line is still A2UI's generic error.
	CodeInvalidCall Code = "INVALID_FUNCTION_CALL"
)

// known says whether c is one of ui.md §5.3's codes.
func (c Code) known() bool {
	switch c {
	case CodeInvalid, CodeUnsupported, CodeTooLarge, CodeLimit, CodeNotAllowed, CodeInvalidCall:
		return true
	}
	return false
}

// The texts of the error lines for a refused line (jump.md §11.2, §11):
// A2UI's error carries a message for a person, and nothing reads it as a
// code.
const (
	MessageInvalid     = "invalid message"
	MessageUnsupported = "unsupported message"
	MessageTooLong     = "message too long"
	MessageInvalidCall = "invalid function call"
)

// ErrorFor is the code and text of the error line that answers err, a
// refusal of LineReader.Next, ParseEnvelope or a type's own parser
// (jump.md §11: "unsupported" with "unsupported message", "too-large"
// with "message too long", "invalid" with "invalid message").
func ErrorFor(err error) (Code, string) {
	switch {
	case errors.Is(err, ErrUnsupported):
		return CodeUnsupported, MessageUnsupported
	case errors.Is(err, ErrTooLong):
		return CodeTooLarge, MessageTooLong
	case errors.Is(err, ErrInvalidCall):
		return CodeInvalidCall, MessageInvalidCall
	}
	return CodeInvalid, MessageInvalid
}

// MarshalError is A2UI's error line, its LF included (ui.md §5.3):
//
//	{"version":"1.0","error":{"code":C,"surfaceId":S,"message":M}}
//
// surfaceID is the id that the refused message named, or "" when it named
// none: A2UI's generic error needs exactly one of surfaceId and
// functionCallId, and no surface id is empty, so "" names none
// [A2UI renderer_to_agent.json]. It refuses an unknown code, an empty
// message, and a text that is not UTF-8.
func MarshalError(code Code, surfaceID, message string) ([]byte, error) {
	if !code.known() {
		return nil, fmt.Errorf("uisock: the error code %q", code)
	}
	if message == "" || !utf8.ValidString(message) || !utf8.ValidString(surfaceID) {
		return nil, fmt.Errorf("uisock: the error message %q for %q", message, surfaceID)
	}
	type errorBody struct {
		Code      Code   `json:"code"`
		SurfaceID string `json:"surfaceId"`
		Message   string `json:"message"`
	}
	return MarshalLine(struct {
		Version string    `json:"version"`
		Error   errorBody `json:"error"`
	}{Version, errorBody{code, surfaceID, message}})
}

// MarshalCapabilities is the capabilities line, its LF included (ui.md
// §5.4, B29 of docs/plans/base-catalog-and-themes.md):
//
//	{"a2uiRendererCapabilities":{"1.0":{"supportedCatalogIds":[…]}}}
//
// ids are the catalogs that the renderer takes, in the order of the
// caller's table. It refuses no ids, an empty id and an id that is not
// UTF-8: each is a mistake in the table.
func MarshalCapabilities(ids []string) ([]byte, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("uisock: %d catalog ids", len(ids))
	}
	for _, id := range ids {
		if id == "" || !utf8.ValidString(id) {
			return nil, fmt.Errorf("uisock: the catalog id %q", id)
		}
	}
	type caps struct {
		SupportedCatalogIDs []string `json:"supportedCatalogIds"`
	}
	return MarshalLine(struct {
		Caps map[string]caps `json:"a2uiRendererCapabilities"`
	}{map[string]caps{Version: {ids}}})
}

// IsCapabilities says whether line is a capabilities line: one line of a
// JSON object whose only member is TypeCapabilities, with an object as
// its value. An owner that reads proto's lines skips it (ui.md §5.4). It
// does not judge the object: an owner that only skips the line needs no
// more.
func IsCapabilities(line []byte) bool {
	if len(line) > MaxUILine {
		return false
	}
	b, ok := bytes.CutSuffix(line, []byte{'\n'})
	if !ok || bytes.IndexByte(b, '\n') >= 0 || !utf8.Valid(b) || !json.Valid(b) || noDuplicates(b) != nil {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || len(m) != 1 {
		return false
	}
	v, ok := m[TypeCapabilities]
	return ok && bytes.HasPrefix(bytes.TrimLeft(v, " \t\r"), []byte{'{'})
}
