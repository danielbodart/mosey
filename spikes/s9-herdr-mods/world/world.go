// Package world is the herdr model the mods read: spaces and tabs, and the
// core's terminals, from which it derives panes, agents and statuses the
// way herdr.d.ts and AGENTS.md describe them. The terminals come either
// from a real herdr-core (hc.go) or from a synthetic set (fake.go); both
// are hc Terminal records, so the derivation is the same code.
//
// Written from herdr's documentation, not its Rust: where the derivation
// is a guess, the comment says so.
package world

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Tab is a tab in a space.
type Tab struct {
	ID, Name string
	Named    bool
}

// Space is a place to work, with its tabs.
type Space struct {
	ID, Name, Folder, Branch string
	Named                    bool
	Tabs                     []Tab
	ActiveTab                string
}

// Program is a row of programs.json, as herdr.d.ts's Program.
type Program struct {
	Key   string  `json:"key"`
	Name  string  `json:"name"`
	Icon  *string `json:"icon"`
	Tint  bool    `json:"tint"`
	Tile  *string `json:"tile"`
	Color *string `json:"color"`
	Shell bool    `json:"shell"`
	Agent bool    `json:"agent"`
	match []string
}

// World is the model. Its methods lock it.
type World struct {
	mu        sync.Mutex
	spaces    []Space
	active    string
	terminals []map[string]any
	focused   string // a terminal address
	theme     map[string]string
	layout    any
	programs  map[string]Program
	shells    map[string]bool
	order     []string
	// Changed is signalled when the model changed.
	Changed chan struct{}
}

// New reads the theme, the layout and the program table from herdr-app's
// defaults folder.
func New(defaults string) (*World, error) {
	w := &World{programs: map[string]Program{}, shells: map[string]bool{}, Changed: make(chan struct{}, 1)}
	var theme struct {
		Background, Foreground, Selection string
		Ansi                              []string
	}
	if err := readJSON(filepath.Join(defaults, "themes/atom-one-dark.json"), &theme); err != nil {
		return nil, err
	}
	w.theme = deriveTheme(theme.Background, theme.Foreground, theme.Selection, theme.Ansi)
	if err := readJSON(filepath.Join(defaults, "layouts/main.json"), &w.layout); err != nil {
		return nil, err
	}
	var progs struct {
		Shells   []string
		Programs map[string]struct {
			Name, Icon, Tile, Color string
			Tint                    bool
			Match                   []string
		}
	}
	if err := readJSON(filepath.Join(defaults, "programs.json"), &progs); err != nil {
		return nil, err
	}
	for _, s := range progs.Shells {
		w.shells[s] = true
	}
	for k, p := range progs.Programs {
		pr := Program{Key: k, Name: p.Name, Tint: p.Tint, match: p.Match}
		if p.Icon != "" {
			pr.Icon = &p.Icon
		}
		if p.Tile != "" {
			pr.Tile = &p.Tile
		}
		if p.Color != "" {
			pr.Color = &p.Color
		}
		w.programs[k] = pr
	}
	return w, nil
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	return nil
}

// SetSpaces replaces the spaces and tabs; active is the shown space.
func (w *World) SetSpaces(spaces []Space, active string) {
	w.mu.Lock()
	w.spaces, w.active = spaces, active
	w.mu.Unlock()
	w.changed()
}

// SetTerminals replaces the core's terminals (hc Terminal records).
func (w *World) SetTerminals(ts []map[string]any) {
	w.mu.Lock()
	w.terminals = ts
	w.mu.Unlock()
	w.changed()
}

// Focus makes a terminal the focused pane.
func (w *World) Focus(addr string) {
	w.mu.Lock()
	w.focused = addr
	w.mu.Unlock()
	w.changed()
}

func (w *World) changed() {
	select {
	case w.Changed <- struct{}{}:
	default:
	}
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func labels(t map[string]any) map[string]any {
	l, _ := t["labels"].(map[string]any)
	return l
}

// word is a terminal's 7501 state: hc keeps the record, herdr's lists
// carry the word.
func word(t map[string]any) string {
	if st, ok := t["status"].(map[string]any); ok {
		return str(st, "state")
	}
	s, _ := t["status"].(string)
	return s
}

// status maps the core's word to herdr's four: error counts as blocked.
func status(word string) any {
	switch word {
	case "working", "blocked", "done", "idle":
		return word
	case "error":
		return "blocked"
	}
	return nil
}

var rank = map[string]int{"blocked": 4, "done": 3, "working": 2, "idle": 1}

// program finds a terminal's program: the app its 7501 report names, else
// its foreground process, else its argv[0], in programs.json; a shell, or
// a program herdr does not know, is shown by its own name. A guess at
// herdr's matching, which the docs do not spell out.
func (w *World) program(t map[string]any) Program {
	var names []string
	if st, ok := t["status"].(map[string]any); ok && str(st, "app") != "" {
		names = append(names, str(st, "app"))
	}
	if fg, ok := t["foreground"].(map[string]any); ok {
		names = append(names, str(fg, "name"))
	}
	if argv, ok := t["argv"].([]any); ok && len(argv) > 0 {
		s, _ := argv[0].(string)
		names = append(names, filepath.Base(s))
	}
	reported := t["reported"] == true || word(t) != ""
	for _, n := range names {
		if p, ok := w.programs[n]; ok {
			p.Agent = reported
			return p
		}
		for _, p := range w.programs {
			for _, m := range p.match {
				if m == n {
					p.Agent = reported
					return p
				}
			}
		}
	}
	name := "Terminal"
	if len(names) > 0 && names[0] != "" {
		name = names[0]
	}
	return Program{Key: name, Name: name, Shell: w.shells[name], Agent: reported}
}

func (w *World) title(t map[string]any) string {
	if s := str(t, "title"); s != "" {
		return s
	}
	if st, ok := t["status"].(map[string]any); ok {
		return str(st, "title")
	}
	return ""
}

// Snapshot is host.World's.
func (w *World) Snapshot(kind string) any {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch kind {
	case "spaces":
		return w.spacesJSON()
	case "panes":
		return w.panesJSON()
	case "agents":
		return w.agentsJSON()
	case "terminals":
		return w.terminalsJSON()
	case "focused":
		return w.focusedJSON()
	case "theme":
		return w.theme
	case "layout":
		return w.layout
	case "window":
		return map[string]any{"platform": "linux", "titlebar": "none", "buttons": true, "maximized": false,
			"fullscreen": false, "active": true, "visible": true}
	case "settings":
		return map[string]any{"zoom": 1, "dark": true, "font_family": "Go"}
	case "machines":
		return []any{map[string]any{"name": nil, "layout": "ready"}}
	}
	return nil
}

// panes are the live terminals with a herdr.tab label and no parent; a
// sub-agent (a parent, no labels) belongs to its parent's tab without a
// pane (AGENTS.md, "Sub-agents").
func (w *World) paneTerms() []map[string]any {
	var out []map[string]any
	for _, t := range w.terminals {
		if str(t, "state") != "live" || labels(t)["herdr.tab"] == nil {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (w *World) tabOf(id string) (*Space, int, *Tab) {
	for si := range w.spaces {
		for ti := range w.spaces[si].Tabs {
			if w.spaces[si].Tabs[ti].ID == id {
				return &w.spaces[si], ti, &w.spaces[si].Tabs[ti]
			}
		}
	}
	return nil, 0, nil
}

func (w *World) panesJSON() []map[string]any {
	var out []map[string]any
	for _, t := range w.paneTerms() {
		addr := str(t, "address")
		tab, _ := labels(t)["herdr.tab"].(string)
		cwd := str(t, "cwd")
		if fg, ok := t["foreground"].(map[string]any); ok && str(fg, "cwd") != "" {
			cwd = str(fg, "cwd")
		}
		out = append(out, map[string]any{
			"pane": "p-" + addr, "terminal": addr, "tab": tab, "title": w.title(t), "name": t["name"],
			"cwd": cwd, "branch": nil, "status": status(word(t)), "app": appOf(t), "program": w.program(t),
			"focused": addr == w.focused, "zoomed": false, "movable": true, "program_background": nil,
		})
	}
	return out
}

func appOf(t map[string]any) any {
	if st, ok := t["status"].(map[string]any); ok && str(st, "app") != "" {
		return str(st, "app")
	}
	return nil
}

func (w *World) agentsJSON() []map[string]any {
	var out []map[string]any
	seq := 0
	for _, t := range w.paneTerms() {
		st := status(word(t))
		if st == nil {
			continue
		}
		seq++
		addr := str(t, "address")
		tabID, _ := labels(t)["herdr.tab"].(string)
		sp, ti, tab := w.tabOf(tabID)
		if sp == nil {
			continue
		}
		var since any
		if ms, ok := t["status_ms"].(float64); ok {
			since = ms
		}
		out = append(out, map[string]any{
			"address": addr, "pane": "p-" + addr, "space": sp.ID, "space_name": sp.Name,
			"tab": tab.ID, "tab_index": ti, "tab_name": tab.Name, "status": st, "since": since,
			"app": appOf(t), "program": w.program(t), "title": w.title(t), "pane_name": nil,
			"seq": seq, "pinned": labels(t)["herdr.pinned"] != nil, "focused": addr == w.focused,
		})
	}
	return out
}

func (w *World) terminalsJSON() []map[string]any {
	var out []map[string]any
	for _, t := range w.terminals {
		c := map[string]any{}
		for k, v := range t {
			c[k] = v
		}
		c["status"] = word(t)
		c["program"] = w.program(t)
		out = append(out, c)
	}
	return out
}

func (w *World) focusedJSON() any {
	for _, t := range w.paneTerms() {
		if str(t, "address") != w.focused {
			continue
		}
		tabID, _ := labels(t)["herdr.tab"].(string)
		sp, _, _ := w.tabOf(tabID)
		var agent any
		if status(word(t)) != nil {
			agent = w.focused
		}
		if sp == nil {
			return nil
		}
		return map[string]any{"space": sp.ID, "tab": tabID, "pane": "p-" + w.focused, "terminal": w.focused,
			"shown": "p-" + w.focused, "agent": agent, "cwd": str(t, "cwd"), "selection": nil}
	}
	return nil
}

func (w *World) spacesJSON() []map[string]any {
	// A tab's status is the most urgent of its agents, a space's of its tabs.
	tabStatus := map[string]string{}
	panes := map[string]int{}
	for _, t := range w.paneTerms() {
		tab, _ := labels(t)["herdr.tab"].(string)
		panes[tab]++
		if s, ok := status(word(t)).(string); ok && rank[s] > rank[tabStatus[tab]] {
			tabStatus[tab] = s
		}
	}
	var out []map[string]any
	for si, sp := range w.spaces {
		var tabs []map[string]any
		spaceStatus := ""
		for ti, tb := range sp.Tabs {
			var st any
			if s := tabStatus[tb.ID]; s != "" {
				st = s
				if rank[s] > rank[spaceStatus] {
					spaceStatus = s
				}
			}
			tabs = append(tabs, map[string]any{
				"id": tb.ID, "index": ti, "name": tb.Name, "named": tb.Named, "active": tb.ID == sp.ActiveTab,
				"status": st, "panes": panes[tb.ID], "zoomed": false, "settled": false, "settled_at": nil,
				"changed_at": nil, "working_since": nil,
			})
		}
		var st any
		if spaceStatus != "" {
			st = spaceStatus
		}
		out = append(out, map[string]any{
			"id": sp.ID, "index": si, "name": sp.Name, "named": sp.Named, "folder": sp.Folder,
			"machine": nil, "branch": sp.Branch, "active": sp.ID == w.active, "status": st, "tabs": tabs,
		})
	}
	return out
}

// Run is host.World's: the commands the spike's mods send that change
// what they show.
func (w *World) Run(name string, args map[string]any) {
	w.mu.Lock()
	switch name {
	case "tab.select":
		id, _ := args["id"].(string)
		if sp, _, _ := w.tabOf(id); sp != nil {
			sp.ActiveTab = id
			w.active = sp.ID
		}
	case "pane.focus":
		if a, ok := args["terminal"].(string); ok {
			w.focused = a
		} else if p, ok := args["pane"].(string); ok {
			w.focused = strings.TrimPrefix(p, "p-")
		}
		for _, t := range w.terminals {
			if str(t, "address") == w.focused {
				if tab, ok := labels(t)["herdr.tab"].(string); ok {
					if sp, _, _ := w.tabOf(tab); sp != nil {
						sp.ActiveTab, w.active = tab, sp.ID
					}
				}
			}
		}
	case "terminal.pin":
		addr, _ := args["terminal"].(string)
		on, _ := args["pinned"].(bool)
		for _, t := range w.terminals {
			if str(t, "address") == addr {
				l := labels(t)
				if on {
					l["herdr.pinned"] = fmt.Sprint(time.Now().UnixMilli())
				} else {
					delete(l, "herdr.pinned")
				}
			}
		}
	}
	w.mu.Unlock()
	w.changed()
}

// Addresses is the terminals' addresses, sorted, for logs.
func (w *World) Addresses() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, t := range w.terminals {
		out = append(out, str(t, "address")+":"+word(t))
	}
	sort.Strings(out)
	return out
}
