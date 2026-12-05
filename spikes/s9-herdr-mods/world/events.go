package world

import "encoding/json"

// Apply applies one events.subscribe line to the terminals, as hc's
// schema describes the event types (created, restarted, removed, finished,
// lost, status, title, labels, size, keep, turn, foreground). It answers
// whether anything changed. A line it cannot read changes nothing.
func (w *World) Apply(line []byte) bool {
	var m struct {
		Method string
		Params struct {
			Type      string
			Terminal  string
			Data      map[string]any
			Terminals []map[string]any
		}
	}
	if json.Unmarshal(line, &m) != nil {
		return false
	}
	p := m.Params
	w.mu.Lock()
	changed := w.apply(m.Method, p.Type, p.Terminal, p.Data, p.Terminals)
	w.mu.Unlock()
	if changed {
		w.changed()
	}
	return changed
}

func (w *World) apply(method, kind, addr string, data map[string]any, snapshot []map[string]any) bool {
	if method == "missed" {
		w.terminals = snapshot
		return true
	}
	if method != "event" {
		return false
	}
	at := -1
	for i, t := range w.terminals {
		if str(t, "address") == addr {
			at = i
		}
	}
	switch kind {
	case "created", "restarted":
		if at >= 0 {
			w.terminals[at] = data
		} else {
			w.terminals = append(w.terminals, data)
		}
		return true
	case "removed":
		if at < 0 {
			return false
		}
		w.terminals = append(w.terminals[:at], w.terminals[at+1:]...)
		return true
	}
	if at < 0 {
		return false
	}
	t := w.terminals[at]
	set := func(keys ...string) {
		for _, k := range keys {
			t[k] = data[k]
		}
	}
	switch kind {
	case "finished":
		set("reason", "exit_code", "signal", "finished_ms")
		t["state"] = "finished"
	case "lost":
		set("reason", "exit_code", "signal", "finished_ms")
	case "status":
		set("status", "records", "reported", "status_ms")
	case "title":
		set("title")
	case "labels":
		set("labels")
	case "size":
		set("cols", "rows")
	case "keep":
		set("keep")
	case "turn":
		set("turn")
	case "foreground":
		t["foreground"] = data
	default:
		return false
	}
	return true
}
