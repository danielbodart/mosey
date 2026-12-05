package world

import (
	"encoding/base64"
	"time"
)

// Fake fills the world with a synthetic but realistic session: three
// spaces, agents in each state, a named tab, a sub-agent tree and a plain
// shell. The terminals are hc Terminal records, as events.subscribe sends
// them.
func (w *World) Fake(now time.Time) {
	ms := func(ago time.Duration) float64 { return float64(now.Add(-ago).UnixMilli()) }
	w.SetSpaces([]Space{
		{ID: "1", Name: "mosey", Folder: "~/Projects/mosey", Branch: "trunk", ActiveTab: "1.2", Tabs: []Tab{
			{ID: "1.1", Name: "1"}, {ID: "1.2", Name: "fix login", Named: true}, {ID: "1.3", Name: "3"},
		}},
		{ID: "2", Name: "herdr-app", Folder: "~/Projects/herdrdev/herdr-app", Branch: "main", ActiveTab: "2.1", Tabs: []Tab{
			{ID: "2.1", Name: "1"}, {ID: "2.2", Name: "2"},
		}},
		{ID: "3", Name: "nix-config", Folder: "~/Projects/nix-config", Branch: "master", ActiveTab: "3.1", Tabs: []Tab{
			{ID: "3.1", Name: "1"},
		}},
	}, "1")
	term := func(addr, tab, argv0, state, app, title string, since time.Duration) map[string]any {
		t := map[string]any{
			"address": addr, "argv": []any{argv0}, "cwd": "/home/user", "state": "live",
			"created_ms": ms(3 * time.Hour), "screen": "exact", "cols": 120.0, "rows": 40.0,
			"labels": map[string]any{}, "title": "", "parent": nil, "name": nil, "template": nil,
		}
		if tab != "" {
			t["labels"] = map[string]any{"herdr.space": tab[:1], "herdr.tab": tab}
		}
		if state != "" {
			t["status"] = map[string]any{"state": state, "app": app, "title": title}
			t["status_ms"] = ms(since)
			t["reported"] = true
		}
		return t
	}
	sub := func(addr, parent, name, state string) map[string]any {
		t := term(addr, "", "claude", state, "claude", "", time.Minute)
		t["parent"] = parent
		t["name"] = name
		return t
	}
	w.SetTerminals([]map[string]any{
		term("t1", "1.1", "claude", "working", "claude", "✳ Port the flexbox layer", 4*time.Minute),
		term("t2", "1.2", "codex", "blocked", "codex", "[ ! ] Run the migration?", 2*time.Minute),
		term("t3", "1.3", "zsh", "", "", "", 0),
		term("t4", "2.1", "pi", "done", "pi", "Audit the mods", 12*time.Minute),
		term("t5", "2.2", "claude", "idle", "claude", "", 3*time.Hour),
		term("t6", "3.1", "opencode", "working", "opencode", "⠋ Bump the mosey pin", 40*time.Second),
		sub("t7", "t1", "layout-tests", "working"),
		sub("t8", "t1", "svg-icons", "done"),
		sub("t9", "t7", "fuzz", "blocked"),
	})
	w.Focus("t2")
}

// OSC7501 is the status report a program writes to its terminal: the
// format herdr-core's status.rs encodes, used by the fake agents run in a
// real core.
func OSC7501(state, app, title string) string {
	s := "\x1b]7501;state=" + state
	if app != "" {
		s += ":app=" + app
	}
	if title != "" {
		s += ":title=" + base64.StdEncoding.EncodeToString([]byte(title))
	}
	return s + "\x1b\\"
}
