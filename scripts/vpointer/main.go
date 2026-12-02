// Command vpointer gives the headless harness's seat a pointer
// (scripts/gui-harness.sh). It is a test aid and never ships.
//
// Headless sway has no input devices (WLR_LIBINPUT_NO_DEVICES=1). A
// client makes its wl_pointer only when the seat says it has a pointer,
// so without one, no pointer event reaches a window. vpointer makes one
// virtual pointer (zwlr_virtual_pointer_manager_v1, from wlr-protocols)
// and keeps it until it is stopped. Thus the seat keeps its pointer for
// the whole run, as the harness's long-lived wtype keeps its keyboard
// (GO6).
//
// It reads commands from stdin, one on each line, and sends each as
// pointer events with a frame:
//
//	move X Y        the pointer to pixel (X, Y) of the 1280x800 output
//	press BUTTON    left, middle or right goes down
//	release BUTTON  and comes up
//	wheel N [V]     N notches of the wheel, down if N > 0, up if N < 0,
//	                with an axis value of V a notch (default 15)
//	swipe DY MS     fingers on a touchpad: DY in all, down if DY > 0,
//	                over MS milliseconds, then the fingers leave
//
// All events come from one connection, so sway takes them in order.
// sway's own "seat seat0 cursor press button4" gives no wheel event to
// the window, so the wheel needs this anyway [M].
//
// No tool in Nix holds a virtual pointer open: wlrctl makes one for each
// call and removes it at the end, which gives the same lost events as
// one wtype for each call (GO6). The plan allows no new dependency, so
// this speaks the Wayland wire format itself, with the standard library,
// from the protocol documents wayland.xml and
// wlr-virtual-pointer-unstable-v1.xml.
package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	display  = 1 // wl_display is always object 1
	registry = 2
	sync1    = 3 // the callback of the first wl_display.sync
	manager  = 4
	vpointer = 5
	sync2    = 6 // the callback of the second
)

const managerInterface = "zwlr_virtual_pointer_manager_v1"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "vpointer:", err)
		os.Exit(1)
	}
}

func run() error {
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		return errors.New("WAYLAND_DISPLAY is not set")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), name)
	}
	c, err := net.Dial("unix", name)
	if err != nil {
		return fmt.Errorf("connecting to the compositor: %w", err)
	}
	defer c.Close()

	// wl_display.get_registry (opcode 1) and wl_display.sync (opcode 0):
	// the compositor lists its globals, then says done.
	if _, err := c.Write(append(request(display, 1, newID(registry)), request(display, 0, newID(sync1))...)); err != nil {
		return fmt.Errorf("asking for the globals: %w", err)
	}
	global, err := find(c, managerInterface, sync1)
	if err != nil {
		return err
	}
	// wl_registry.bind (opcode 0): name, interface, version, new id.
	// Version 1 has all that this needs.
	bind := request(registry, 0, uintArg(global), stringArg(managerInterface), uintArg(1), newID(manager))
	// create_virtual_pointer (opcode 0): a null seat is the default
	// seat, and the new pointer's id.
	create := request(manager, 0, uintArg(0), newID(vpointer))
	if _, err := c.Write(append(append(bind, create...), request(display, 0, newID(sync2))...)); err != nil {
		return fmt.Errorf("making the virtual pointer: %w", err)
	}
	if _, err := find(c, "", sync2); err != nil {
		return err
	}
	// Read so that the compositor's events never fill the socket. When
	// the compositor ends, so does vpointer.
	go func() {
		_, err := io.Copy(io.Discard, c)
		fmt.Fprintln(os.Stderr, "vpointer: the compositor closed the connection:", err)
		os.Exit(1)
	}()
	start := time.Now()
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		ms := uint32(time.Since(start).Milliseconds())
		b, err := command(lines.Text(), ms)
		if err != nil {
			fmt.Fprintln(os.Stderr, "vpointer:", err)
			continue
		}
		if _, err := c.Write(b); err != nil {
			return fmt.Errorf("sending %q: %w", lines.Text(), err)
		}
	}
	// stdin ended: keep the connection, and so the pointer, until the
	// harness stops this process.
	select {}
}

// The size of the output, which motion_absolute's extent is. The
// harness's sway has one output of this size (gui-harness.sh).
const outputW, outputH = 1280, 800

// From input-event-codes.h, as wl_pointer.button names them.
var buttons = map[string]uint32{"left": 0x110, "right": 0x111, "middle": 0x112}

// wheelNotch is one notch's axis value. libinput gives a wheel's
// rotation in degrees, and its documented default click angle is 15.
// mutter sends 10 a notch to a client of wl_seat version 5 instead [M].
const wheelNotch = 15

// swipeStep is the time between two events of a swipe, in milliseconds:
// a touchpad sends about one event a frame.
const swipeStep = 10

// The wl_pointer.axis_source values of wayland.xml.
const (
	sourceWheel  = 0
	sourceFinger = 1
)

// command is the requests for one line of input.
func command(line string, ms uint32) ([]byte, error) {
	f := strings.Fields(line)
	if len(f) == 0 {
		return nil, errors.New("an empty command")
	}
	num := func(i int) (int, error) {
		if i >= len(f) {
			return 0, fmt.Errorf("%q: too few arguments", line)
		}
		n, err := strconv.Atoi(f[i])
		if err != nil {
			return 0, fmt.Errorf("%q: %w", line, err)
		}
		return n, nil
	}
	var b []byte
	switch f[0] {
	case "move":
		x, err := num(1)
		if err != nil {
			return nil, err
		}
		y, err := num(2)
		if err != nil {
			return nil, err
		}
		if x < 0 || x >= outputW || y < 0 || y >= outputH {
			return nil, fmt.Errorf("%q: outside the output", line)
		}
		// motion_absolute (opcode 1): time, x, y, x extent, y extent.
		b = request(vpointer, 1, uintArg(ms), uintArg(uint32(x)), uintArg(uint32(y)), uintArg(outputW), uintArg(outputH))
	case "press", "release":
		if len(f) < 2 || buttons[f[1]] == 0 {
			return nil, fmt.Errorf("%q: no such button", line)
		}
		state := uint32(0)
		if f[0] == "press" {
			state = 1
		}
		// button (opcode 2): time, button, state.
		b = request(vpointer, 2, uintArg(ms), uintArg(buttons[f[1]]), uintArg(state))
	case "wheel":
		n, err := num(1)
		if err != nil {
			return nil, err
		}
		if n == 0 || n > 100 || n < -100 {
			return nil, fmt.Errorf("%q: 1 to 100 notches", line)
		}
		v := wheelNotch
		if len(f) > 2 {
			if v, err = num(2); err != nil {
				return nil, err
			}
			if v < 1 || v > 120 {
				return nil, fmt.Errorf("%q: a notch's value is 1 to 120", line)
			}
		}
		// axis_source (opcode 5). axis_discrete (opcode 7): time, axis
		// (vertical is 0), value, notches.
		b = request(vpointer, 5, uintArg(sourceWheel))
		b = append(b, request(vpointer, 7, uintArg(ms), uintArg(0), fixedArg(float64(n*v)), uintArg(uint32(int32(n))))...)
	case "swipe":
		dy, err := num(1)
		if err != nil {
			return nil, err
		}
		d, err := num(2)
		if err != nil {
			return nil, err
		}
		if d < swipeStep || d > 10000 || dy == 0 || dy > 100000 || dy < -100000 {
			return nil, fmt.Errorf("%q: a distance, and %d to 10000 ms", line, swipeStep)
		}
		return swipe(float64(dy), uint32(d), ms), nil
	default:
		return nil, fmt.Errorf("%q: no such command", line)
	}
	// frame (opcode 4) ends the group of events.
	return append(b, request(vpointer, 4)...), nil
}

// swipe is a swipe of fingers on a touchpad that ends at ms: an axis
// event every swipeStep milliseconds, each with its own time and an
// equal part of dy, then the axis stop swipeStep after the last. The
// times are in the events, so the speed that the window sees does not
// depend on when they arrive.
func swipe(dy float64, d, ms uint32) []byte {
	n := d / swipeStep
	start := ms - min(ms, n*swipeStep)
	var b []byte
	for i := range n {
		// axis_source, then axis (opcode 3): time, axis (vertical is
		// 0), value. Each with a frame.
		b = append(b, request(vpointer, 5, uintArg(sourceFinger))...)
		b = append(b, request(vpointer, 3, uintArg(start+i*swipeStep), uintArg(0), fixedArg(dy/float64(n)))...)
		b = append(b, request(vpointer, 4)...)
	}
	// axis_stop (opcode 6): time, axis.
	b = append(b, request(vpointer, 5, uintArg(sourceFinger))...)
	b = append(b, request(vpointer, 6, uintArg(start+n*swipeStep), uintArg(0))...)
	return append(b, request(vpointer, 4)...)
}

// find reads events until the callback done arrives, and gives the
// global name of the interface iface ("" for none). It fails on a
// protocol error, so a refused request does not pass as done.
func find(r io.Reader, iface string, done uint32) (uint32, error) {
	var name uint32
	found := iface == ""
	for {
		obj, op, body, err := readEvent(r)
		if err != nil {
			return 0, fmt.Errorf("reading the compositor's events: %w", err)
		}
		switch {
		case obj == display && op == 0:
			return 0, fmt.Errorf("the compositor refused a request: %s", errorText(body))
		case obj == registry && op == 0 && !found:
			n, i, ok := parseGlobal(body)
			if ok && i == iface {
				name, found = n, true
			}
		case obj == done && op == 0:
			if !found {
				return 0, fmt.Errorf("the compositor has no %s", iface)
			}
			return name, nil
		}
	}
}

// maxEvent bounds one event's size. The wire format's size field is 16
// bits, so no event is larger.
const maxEvent = 1 << 16

// readEvent reads one event: the object, the opcode and the arguments.
func readEvent(r io.Reader) (uint32, uint16, []byte, error) {
	var h [8]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, 0, nil, err
	}
	obj := binary.LittleEndian.Uint32(h[0:])
	so := binary.LittleEndian.Uint32(h[4:])
	size, op := int(so>>16), uint16(so)
	if size < 8 || size%4 != 0 || size > maxEvent {
		return 0, 0, nil, fmt.Errorf("an event of size %d", size)
	}
	body := make([]byte, size-8)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, 0, nil, err
	}
	return obj, op, body, nil
}

// parseGlobal reads wl_registry.global: name, interface, version. The
// version is not used: version 1 has all that vpointer needs.
func parseGlobal(b []byte) (uint32, string, bool) {
	if len(b) < 8 {
		return 0, "", false
	}
	name := binary.LittleEndian.Uint32(b)
	s, rest, ok := parseString(b[4:])
	if !ok || len(rest) < 4 {
		return 0, "", false
	}
	return name, s, true
}

// parseString reads a string argument: its length with the NUL, the
// bytes, and padding to 4 bytes.
func parseString(b []byte) (string, []byte, bool) {
	if len(b) < 4 {
		return "", nil, false
	}
	n := int(binary.LittleEndian.Uint32(b))
	padded := (n + 3) &^ 3
	if n < 1 || padded > len(b)-4 {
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

// fixedArg is a wl_fixed: a signed 24.8 fixed-point number.
func fixedArg(v float64) []byte { return uintArg(uint32(int32(math.Round(v * 256)))) }
func newID(v uint32) []byte { return uintArg(v) }

func stringArg(s string) []byte {
	n := len(s) + 1
	b := binary.LittleEndian.AppendUint32(nil, uint32(n))
	b = append(b, s...)
	return append(b, make([]byte, (n+3)&^3-len(s))...)
}
