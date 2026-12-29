// Command dragsrc is the source of a file drag for the headless harness
// (scripts/gui-harness.sh). It is a test aid and never ships. Dan chose
// it over a manual check of file drop (docs/spec/terminal.md §9; step
// 7d of docs/plans/gui-and-platforms.md).
//
// usage: dragsrc PATH...
//
// It opens a small window (an xdg_toplevel with app_id mosey-dragsrc and
// a wl_shm buffer) and offers the paths as text/uri-list (RFC 2483) and
// as text/plain, as a file manager does. When the seat's pointer presses
// on its window, it starts a drag with that press's serial
// (wl_data_device.start_drag). The harness's vpointer then moves the
// pointer onto the target and releases it, and the compositor drops the
// paths there. dragsrc ends when the drop is finished (status 0) or
// cancelled (status 1).
//
// It writes one line to stdout for each step, so the harness waits on
// the steps, not on time:
//
//	ready           the window shows
//	enter           the pointer is on the window
//	drag started    the compositor has the drag request
//	target MIME     the window under the pointer accepts MIME ("" for none)
//	action N        the action the compositor chose (1 is copy)
//	dropped         the user released the pointer on a target
//	sent MIME N     the target read N bytes as MIME
//	finished        the target has the data
//	cancelled       the drag ended with no drop
//
// No tool in Nix starts a Wayland drag, and the plan allows no new
// dependency, so this speaks the Wayland wire format itself with the
// standard library, as scripts/vpointer does, from the protocol documents
// wayland.xml and xdg-shell.xml.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// The object ids. The client picks them (wayland.xml, "new_id"), and a
// fixed set is enough for one window and one drag.
const (
	display    = 1 // wl_display is always object 1
	registry   = 2
	syncGlobal = 3 // the callback of the wl_display.sync after the globals
	compositor = 4
	shm        = 5
	wmBase     = 6
	seat       = 7
	manager    = 8 // wl_data_device_manager
	surface    = 9
	xdgSurface = 10
	toplevel   = 11
	pointer    = 12
	source     = 13 // wl_data_source
	device     = 14 // wl_data_device
	pool       = 15
	buffer     = 16
	syncReady  = 17 // the sync after the first buffer
	syncDrag   = 18 // the sync after start_drag
)

// The globals that dragsrc binds, with the version of each. Version 3 of
// wl_data_device_manager has the drag actions (set_actions,
// dnd_finished); the others need only version 1.
var globals = []struct {
	iface   string
	version uint32
	id      uint32
}{
	{"wl_compositor", 1, compositor},
	{"wl_shm", 1, shm},
	{"xdg_wm_base", 1, wmBase},
	{"wl_seat", 1, seat},
	{"wl_data_device_manager", 3, manager},
}

// The window's size in pixels, and its colour (xrgb8888).
const (
	width, height = 100, 100
	stride        = width * 4
	colour        = 0x3070c0
)

// Constants from wayland.xml.
const (
	formatXRGB8888 = 1 // wl_shm.format
	actionCopy     = 1 // wl_data_device_manager.dnd_action
	buttonPressed  = 1 // wl_pointer.button_state
)

// The MIME types that the drag offers.
const (
	uriListType = "text/uri-list"
	textType    = "text/plain;charset=utf-8"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: dragsrc PATH...")
		os.Exit(2)
	}
	status, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "dragsrc:", err)
		os.Exit(1)
	}
	os.Exit(status)
}

func run(args []string) (int, error) {
	paths := make([]string, len(args))
	for i, a := range args {
		p, err := filepath.Abs(a)
		if err != nil {
			return 0, fmt.Errorf("making %q absolute: %w", a, err)
		}
		paths[i] = p
	}
	data := map[string]string{
		uriListType: uriList(paths),
		textType:    strings.Join(paths, "\n"),
	}

	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		return 0, errors.New("WAYLAND_DISPLAY is not set")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), name)
	}
	uc, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: name, Net: "unix"})
	if err != nil {
		return 0, fmt.Errorf("connecting to the compositor: %w", err)
	}
	c := &conn{c: uc}
	defer c.c.Close()

	// get_registry (opcode 1) and sync (opcode 0): the compositor lists
	// its globals, then says done.
	if err := c.send(append(request(display, 1, uintArg(registry)), request(display, 0, uintArg(syncGlobal))...)); err != nil {
		return 0, fmt.Errorf("asking for the globals: %w", err)
	}
	names, err := c.globals(syncGlobal)
	if err != nil {
		return 0, err
	}
	b, err := setup(names, data)
	if err != nil {
		return 0, err
	}
	if err := c.send(b); err != nil {
		return 0, fmt.Errorf("making the window: %w", err)
	}

	shown, dragging := false, false
	for {
		obj, op, body, err := c.event()
		if err != nil {
			return 0, fmt.Errorf("reading the compositor's events: %w", err)
		}
		var out []byte
		switch {
		case obj == display && op == 0:
			return 0, fmt.Errorf("the compositor refused a request: %s", errorText(body))
		case obj == wmBase && op == 0 && len(body) >= 4:
			// ping: answer with pong (opcode 3), or the compositor
			// takes the window for a hung one.
			out = request(wmBase, 3, body[:4])
		case obj == xdgSurface && op == 0 && len(body) >= 4:
			// configure: ack_configure (opcode 4), then the first
			// buffer, or a commit of the same one.
			out = request(xdgSurface, 4, body[:4])
			if !shown {
				shown = true
				f, err := pixels()
				if err != nil {
					return 0, err
				}
				// create_pool (in show) takes the file as a file
				// descriptor beside the bytes.
				err = c.send(append(out, show()...), int(f.Fd()))
				f.Close()
				if err != nil {
					return 0, fmt.Errorf("showing the window: %w", err)
				}
				out = nil
			} else {
				out = append(out, request(surface, 6)...)
			}
		case obj == toplevel && op == 1:
			// close
			return 1, nil
		case obj == syncReady && op == 0:
			say("ready")
		case obj == pointer && op == 0:
			say("enter")
		case obj == pointer && op == 3:
			serial, ok := pressSerial(body)
			if ok && !dragging {
				dragging = true
				out = startDrag(serial)
			}
		case obj == syncDrag && op == 0:
			say("drag started")
		case obj == source:
			done, status, b, err := c.sourceEvent(op, body, data)
			if err != nil {
				return 0, err
			}
			if done {
				return status, nil
			}
			out = b
		}
		if out != nil {
			if err := c.send(out); err != nil {
				return 0, fmt.Errorf("answering the compositor: %w", err)
			}
		}
	}
}

func say(s string) { fmt.Println(s) }

// setup is the requests that bind the globals and make the window, the
// pointer and the drag's data source.
func setup(names map[string]uint32, data map[string]string) ([]byte, error) {
	var b []byte
	for _, g := range globals {
		n, ok := names[g.iface]
		if !ok {
			return nil, fmt.Errorf("the compositor has no %s", g.iface)
		}
		// wl_registry.bind (opcode 0): name, interface, version, new id.
		b = append(b, request(registry, 0, uintArg(n), stringArg(g.iface), uintArg(g.version), uintArg(g.id))...)
	}
	b = append(b, request(compositor, 0, uintArg(surface))...)                  // create_surface
	b = append(b, request(wmBase, 2, uintArg(xdgSurface), uintArg(surface))...) // get_xdg_surface
	b = append(b, request(xdgSurface, 1, uintArg(toplevel))...)                 // get_toplevel
	b = append(b, request(toplevel, 2, stringArg("dragsrc"))...)                // set_title
	b = append(b, request(toplevel, 3, stringArg("mosey-dragsrc"))...)          // set_app_id
	b = append(b, request(seat, 0, uintArg(pointer))...)                        // get_pointer
	b = append(b, request(manager, 0, uintArg(source))...)                      // create_data_source
	for _, t := range []string{uriListType, textType} {
		if _, ok := data[t]; ok {
			b = append(b, request(source, 0, stringArg(t))...) // offer
		}
	}
	// set_actions (opcode 2): copy only. A move would let the target
	// ask the source to delete the files.
	b = append(b, request(source, 2, uintArg(actionCopy))...)
	b = append(b, request(manager, 1, uintArg(device), uintArg(seat))...) // get_data_device
	// The first commit has no buffer: xdg-shell asks for it, and the
	// compositor then sends the first configure.
	return append(b, request(surface, 6)...), nil
}

// show is the requests after the pool's file: the pool's buffer on the
// surface, and a sync whose done says that the window shows.
func show() []byte {
	b := request(shm, 0, uintArg(pool), uintArg(stride*height)) // create_pool, its fd beside
	// create_buffer (opcode 0): id, offset, width, height, stride, format.
	b = append(b, request(pool, 0, uintArg(buffer), uintArg(0), uintArg(width), uintArg(height), uintArg(stride), uintArg(formatXRGB8888))...)
	b = append(b, request(surface, 1, uintArg(buffer), uintArg(0), uintArg(0))...)                 // attach
	b = append(b, request(surface, 2, uintArg(0), uintArg(0), uintArg(width), uintArg(height))...) // damage
	b = append(b, request(surface, 6)...)                                                          // commit
	return append(b, request(display, 0, uintArg(syncReady))...)
}

// startDrag is wl_data_device.start_drag (opcode 0): the source, the
// origin surface, no icon, and the serial of the press that starts it.
// The sync after it says when the compositor has it.
func startDrag(serial uint32) []byte {
	b := request(device, 0, uintArg(source), uintArg(surface), uintArg(0), uintArg(serial))
	return append(b, request(display, 0, uintArg(syncDrag))...)
}

// pressSerial reads wl_pointer.button (serial, time, button, state) and
// gives its serial if it is a press.
func pressSerial(body []byte) (uint32, bool) {
	if len(body) < 16 || binary.LittleEndian.Uint32(body[12:]) != buttonPressed {
		return 0, false
	}
	return binary.LittleEndian.Uint32(body), true
}

// sourceEvent handles an event of the data source. done says that the
// drag has ended, with the exit status.
func (c *conn) sourceEvent(op uint16, body []byte, data map[string]string) (done bool, status int, out []byte, err error) {
	switch op {
	case 0: // target: the MIME type the target accepts, or null
		t, _, _ := parseString(body)
		say(fmt.Sprintf("target %s", t))
	case 1: // send: the MIME type, and a file descriptor to write to
		fd, err := c.takeFD()
		if err != nil {
			return false, 0, nil, err
		}
		f := os.NewFile(uintptr(fd), "the target's pipe")
		t, _, _ := parseString(body)
		d := data[t]
		_, err = io.WriteString(f, d)
		f.Close()
		if err != nil {
			return false, 0, nil, fmt.Errorf("writing the %s data: %w", t, err)
		}
		say(fmt.Sprintf("sent %s %d", t, len(d)))
	case 2: // cancelled
		say("cancelled")
		return true, 1, nil, nil
	case 3: // dnd_drop_performed
		say("dropped")
	case 4: // dnd_finished
		say("finished")
		return true, 0, nil, nil
	case 5: // action
		if len(body) >= 4 {
			say(fmt.Sprintf("action %d", binary.LittleEndian.Uint32(body)))
		}
	}
	return false, 0, nil, nil
}

// uriList is the paths as a text/uri-list: one file URI on each line,
// each line ended by CR LF (RFC 2483 §5). url.URL escapes the bytes that
// a URI path may not hold, a space for example.
func uriList(paths []string) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString((&url.URL{Scheme: "file", Path: p}).String())
		b.WriteString("\r\n")
	}
	return b.String()
}

// pixels is the buffer's pixels in a file that the compositor maps. The
// file is in XDG_RUNTIME_DIR (a tmpfs) and removed at once, so only the
// open file stays. libwayland's clients do the same where memfd_create
// is missing: the standard library's syscall package has no
// memfd_create on amd64, and the plan allows no golang.org/x/sys here.
func pixels() (*os.File, error) {
	f, err := os.CreateTemp(os.Getenv("XDG_RUNTIME_DIR"), "dragsrc-*")
	if err != nil {
		return nil, fmt.Errorf("making the buffer's file: %w", err)
	}
	os.Remove(f.Name())
	px := make([]byte, stride*height)
	for i := 0; i < len(px); i += 4 {
		binary.LittleEndian.PutUint32(px[i:], colour)
	}
	if _, err := f.Write(px); err != nil {
		f.Close()
		return nil, fmt.Errorf("writing the buffer: %w", err)
	}
	return f, nil
}

// conn is the connection to the compositor. Wayland sends file
// descriptors beside the bytes (SCM_RIGHTS), so it reads with
// ReadMsgUnix and keeps the descriptors in order until an event takes
// one.
type conn struct {
	c   *net.UnixConn
	in  []byte // bytes read and not yet parsed
	fds []int  // descriptors read and not yet taken
}

func (c *conn) send(b []byte, fds ...int) error {
	var oob []byte
	if len(fds) > 0 {
		oob = syscall.UnixRights(fds...)
	}
	_, _, err := c.c.WriteMsgUnix(b, oob, nil)
	return err
}

// maxFDs bounds the descriptors of one read. libwayland sends at most
// 28 in one message (its MAX_FDS_OUT).
const maxFDs = 28

// event reads one event: the object, the opcode and the arguments.
func (c *conn) event() (uint32, uint16, []byte, error) {
	for {
		obj, op, body, rest, ok, err := splitEvent(c.in)
		if err != nil {
			return 0, 0, nil, err
		}
		if ok {
			c.in = rest
			return obj, op, body, nil
		}
		buf := make([]byte, 4096)
		oob := make([]byte, syscall.CmsgSpace(maxFDs*4))
		n, oobn, _, _, err := c.c.ReadMsgUnix(buf, oob)
		if err != nil {
			return 0, 0, nil, err
		}
		if n == 0 && oobn == 0 {
			return 0, 0, nil, io.EOF
		}
		c.in = append(c.in, buf[:n]...)
		if err := c.addFDs(oob[:oobn]); err != nil {
			return 0, 0, nil, err
		}
	}
}

// addFDs keeps the descriptors of a read's control messages.
func (c *conn) addFDs(oob []byte) error {
	if len(oob) == 0 {
		return nil
	}
	msgs, err := syscall.ParseSocketControlMessage(oob)
	if err != nil {
		return fmt.Errorf("reading the control messages: %w", err)
	}
	for i := range msgs {
		fds, err := syscall.ParseUnixRights(&msgs[i])
		if err != nil {
			return fmt.Errorf("reading the file descriptors: %w", err)
		}
		c.fds = append(c.fds, fds...)
	}
	return nil
}

// takeFD gives the oldest descriptor that no event has taken.
func (c *conn) takeFD() (int, error) {
	if len(c.fds) == 0 {
		return 0, errors.New("an event with a file descriptor came with none")
	}
	fd := c.fds[0]
	c.fds = c.fds[1:]
	return fd, nil
}

// globals reads events until the callback done arrives, and gives the
// global name of each interface. It fails on a protocol error.
func (c *conn) globals(done uint32) (map[string]uint32, error) {
	names := map[string]uint32{}
	for {
		obj, op, body, err := c.event()
		if err != nil {
			return nil, fmt.Errorf("reading the globals: %w", err)
		}
		switch {
		case obj == display && op == 0:
			return nil, fmt.Errorf("the compositor refused a request: %s", errorText(body))
		case obj == registry && op == 0:
			if n, iface, ok := parseGlobal(body); ok {
				names[iface] = n
			}
		case obj == done && op == 0:
			return names, nil
		}
	}
}

// maxEvent bounds one event's size. The wire format's size field is 16
// bits, so no event is larger.
const maxEvent = 1 << 16

// splitEvent takes one event from the front of b, if b holds all of it:
// the object, the opcode, the arguments and the bytes after it.
func splitEvent(b []byte) (obj uint32, op uint16, body, rest []byte, ok bool, err error) {
	if len(b) < 8 {
		return 0, 0, nil, b, false, nil
	}
	so := binary.LittleEndian.Uint32(b[4:])
	size := int(so >> 16)
	if size < 8 || size%4 != 0 || size > maxEvent {
		return 0, 0, nil, b, false, fmt.Errorf("an event of size %d", size)
	}
	if len(b) < size {
		return 0, 0, nil, b, false, nil
	}
	return binary.LittleEndian.Uint32(b), uint16(so), b[8:size:size], b[size:], true, nil
}

// parseGlobal reads wl_registry.global: name, interface, version.
func parseGlobal(b []byte) (uint32, string, bool) {
	if len(b) < 8 {
		return 0, "", false
	}
	s, rest, ok := parseString(b[4:])
	if !ok || len(rest) < 4 {
		return 0, "", false
	}
	return binary.LittleEndian.Uint32(b), s, true
}

// parseString reads a string argument: its length with the NUL, the
// bytes, and padding to 4 bytes. A length of 0 is a null string, which
// reads as "".
func parseString(b []byte) (string, []byte, bool) {
	if len(b) < 4 {
		return "", nil, false
	}
	n := int(binary.LittleEndian.Uint32(b))
	if n == 0 {
		return "", b[4:], true
	}
	padded := (n + 3) &^ 3
	if padded > len(b)-4 {
		return "", nil, false
	}
	return string(b[4 : 4+n-1]), b[4+padded:], true
}

// errorText is wl_display.error's message: object, code, message.
func errorText(b []byte) string {
	if len(b) < 8 {
		return "(no message)"
	}
	s, _, ok := parseString(b[8:])
	if !ok {
		return "(no message)"
	}
	return fmt.Sprintf("object %d, code %d: %s", binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:]), s)
}

// request is one request: the object, the size and opcode, the
// arguments.
func request(obj uint32, op uint16, args ...[]byte) []byte {
	size := 8
	for _, a := range args {
		size += len(a)
	}
	b := binary.LittleEndian.AppendUint32(nil, obj)
	b = binary.LittleEndian.AppendUint32(b, uint32(size)<<16|uint32(op))
	for _, a := range args {
		b = append(b, a...)
	}
	return b
}

func uintArg(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func stringArg(s string) []byte {
	n := len(s) + 1
	b := binary.LittleEndian.AppendUint32(nil, uint32(n))
	b = append(b, s...)
	return append(b, make([]byte, (n+3)&^3-len(s))...)
}
