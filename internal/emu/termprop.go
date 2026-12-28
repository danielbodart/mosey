package emu

import (
	"bytes"
	"strings"

	"github.com/danielbodart/mosey/internal/screen"
)

// termpropOSC is the OSC number VTE reads its termprops from, the container
// mark among them (docs/spec/screen.md §4.6).
const termpropOSC = 666

// maxTermpropBody bounds the OSC 666 body emu reads: four values of
// MaxContainerValue bytes, each at most doubled by escaping, are 2 KiB,
// and the rest is room for termprops not carried [derived, §3]. A longer
// body is ignored whole.
const maxTermpropBody = 8 << 10

// The termprops carried: the container mark's three, mosey's remote and
// root marks (§8.8), and the prefixes that unset each family. A printed
// root mark is carried as a claim, FarRoot, never as the measured Root
// (§4.8): it can only add red [D: Dan, 2026-12-28].
const (
	containerPrefix  = "vte.container."
	containerName    = containerPrefix + "name"
	containerRuntime = containerPrefix + "runtime"
	containerUID     = containerPrefix + "uid"
	moseyPrefix      = "vte.ext.mosey."
	moseyRemote      = moseyPrefix + "remote"
	moseyRoot        = moseyPrefix + "root"
)

// termprops are the marks emu keeps from OSC 666: the container mark, and
// the remote mark a mosey client nested in the session writes
// (docs/spec/screen.md §4.6).
type termprops struct {
	container screen.Container
	remote    string
	// root is a nested client's root mark: a claim (screen.Grid.FarRoot).
	root bool
}

// applyTermprops is the marks after the OSC 666 body data, as tuios hands
// it over ("666;item;item..."), given the marks cur. It returns false, and
// the caller keeps cur, when the body is not OSC 666, is over
// maxTermpropBody, or carries a value that is badly escaped or fails the
// allow-list: a rejected sequence changes nothing (§4.6). Every item that
// is not one of the carried properties or prefixes is skipped.
//
// This is not an escape-sequence parser: tuios has already found the
// sequence and its body (D9, D19). It only splits the item list, as VTE
// does, at ';'.
func applyTermprops(cur termprops, data []byte) (termprops, bool) {
	if len(data) > maxTermpropBody {
		return cur, false
	}
	rest, ok := bytes.CutPrefix(data, []byte("666"))
	if !ok || (len(rest) > 0 && rest[0] != ';') {
		return cur, false
	}
	if len(rest) == 0 {
		return cur, true
	}
	c := cur
	for _, item := range strings.Split(string(rest[1:]), ";") {
		switch item {
		case containerPrefix:
			c.container = screen.Container{}
			continue
		case moseyPrefix:
			// The prefix unsets all of mosey's marks, as a nested client's
			// Leave writes it.
			c.remote, c.root = "", false
			continue
		}
		key, value, set := strings.Cut(item, "=")
		if key == moseyRoot {
			// A VTE bool (§8.8): 1, true or TRUE set it, 0 or false
			// unset it, and so does the bare name. Any other value
			// refuses the whole sequence, as a bad string does
			// [D: Claude: VTE ignores the one item; mosey refuses all, its
			// rule for every carried value].
			switch {
			case !set || value == "0" || strings.EqualFold(value, "false"):
				c.root = false
			case value == "1" || strings.EqualFold(value, "true"):
				c.root = true
			default:
				return cur, false
			}
			continue
		}
		var field *string
		valid := screen.ValidContainerValue
		switch key {
		case containerName:
			field = &c.container.Name
		case containerRuntime:
			field = &c.container.Runtime
		case containerUID:
			field, valid = &c.container.UID, screen.ValidContainerUID
		case moseyRemote:
			field = &c.remote
		default:
			continue
		}
		if !set {
			// A bare name unsets the one property, as the prefix unsets
			// all of them [derived, §4.6].
			*field = ""
			continue
		}
		v, ok := unescapeTermprop(value)
		if !ok || !valid(v) {
			return cur, false
		}
		*field = v
	}
	return c, true
}

// unescapeTermprop reads VTE's escapes in a termprop value: \\ is a
// backslash, \s a semicolon and \n a newline; any other escape, or a
// backslash at the end, is refused (flong DESIGN.md "OSC 666"). A newline
// is a C0 control, so a value with one then fails the allow-list.
func unescapeTermprop(s string) (string, bool) {
	if !strings.Contains(s, `\`) {
		return s, true
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 >= len(s) {
			return "", false
		}
		i++
		switch s[i] {
		case '\\':
			b.WriteByte('\\')
		case 's':
			b.WriteByte(';')
		case 'n':
			b.WriteByte('\n')
		default:
			return "", false
		}
	}
	return b.String(), true
}
