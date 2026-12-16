package newwindow

import (
	"slices"
	"strings"
	"testing"
)

// A press on a session's row opens a window that attaches to it by its
// name, and a press on New session opens one with a new session: on the
// list's own host, each through its own login (ui.md §7.1).
func TestAPressOnTheSessionsListOpensAWindowOnThatHost(t *testing.T) {
	cases := []struct {
		host, action, session string
		want                  []string
	}{
		{"desk", SessionsAttach, "work", []string{"-s", "work", "desk"}},
		{"localhost", SessionsAttach, "gui-sessions-3", []string{"-s", "gui-sessions-3", "localhost"}},
		{"desk", SessionsAttach, "a.b_c-1", []string{"-s", "a.b_c-1", "desk"}},
		{"desk", SessionsNew, "", []string{"-new", "desk"}},
		// New session names none: a context with a name changes nothing.
		{"desk", SessionsNew, "-oProxyCommand=x", []string{"-new", "desk"}},
	}
	for _, c := range cases {
		l := ForSessionsPress(c.host, c.action, c.session)
		if !slices.Equal(l.Args, c.want) || l.Refused != "" || l.From != "" || l.Dir != "" {
			t.Errorf("%s %s %q: got %+v, want %q", c.host, c.action, c.session, l, c.want)
		}
	}
}

// A name or a host from the wire that is not in its grammar never goes
// on the command line: it could be read as an option, or as another
// word (bootstrap.md §2).
func TestAHostileNameOrHostOpensNoWindow(t *testing.T) {
	cases := []struct{ host, action, session string }{
		{"desk", SessionsAttach, "-oProxyCommand=touch /tmp/x"},
		{"desk", SessionsAttach, "-new"},
		{"desk", SessionsAttach, "--"},
		{"desk", SessionsAttach, ""},
		{"desk", SessionsAttach, "a b"},
		{"desk", SessionsAttach, "a\x00b"},
		{"desk", SessionsAttach, "a\nb"},
		{"desk", SessionsAttach, "é"},
		{"desk", SessionsAttach, ".hidden"},
		{"desk", SessionsAttach, strings.Repeat("a", 33)},
		{"-oProxyCommand=x", SessionsNew, ""},
		{"-J", SessionsAttach, "work"},
		{"", SessionsNew, ""},
		{"dan@desk", SessionsNew, ""},
		{"de sk", SessionsNew, ""},
		{"desk", "open", "work"},
		{"desk", "", "work"},
	}
	for _, c := range cases {
		l := ForSessionsPress(c.host, c.action, c.session)
		if l.Args != nil || l.Refused == "" {
			t.Errorf("%q %q %q: got %+v, want a refusal", c.host, c.action, c.session, l)
		}
	}
}

// FuzzForSessionsPress holds a press from the wire to the two shapes of
// ForSessionsPress: either no window, with a reason, or exactly the
// flag, then the words from the wire, none of which starts with "-", so
// mosey reads each as this one means it (bootstrap.md §2).
func FuzzForSessionsPress(f *testing.F) {
	f.Add("desk", SessionsAttach, "work")
	f.Add("localhost", SessionsNew, "")
	f.Add("-oX", SessionsAttach, "-oY")
	f.Fuzz(func(t *testing.T, host, action, session string) {
		l := ForSessionsPress(host, action, session)
		if l.Args == nil {
			if l.Refused == "" {
				t.Fatal("no window and no reason")
			}
			return
		}
		if l.Refused != "" || l.From != "" || l.Dir != "" {
			t.Fatalf("a window with %+v", l)
		}
		var want []string
		switch action {
		case SessionsAttach:
			want = []string{"-s", session, host}
		case SessionsNew:
			want = []string{"-new", host}
		default:
			t.Fatalf("a window for the action %q", action)
		}
		if !slices.Equal(l.Args, want) {
			t.Fatalf("args %q, want %q", l.Args, want)
		}
		for _, w := range l.Args[1:] {
			if w == "" || strings.HasPrefix(w, "-") || strings.ContainsAny(w, " \t\n\x00") {
				t.Fatalf("the word %q of %q can be read as an option or as two words", w, l.Args)
			}
		}
	})
}
