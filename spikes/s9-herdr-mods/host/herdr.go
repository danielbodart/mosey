package host

import (
	"fmt"

	"github.com/dop251/goja"
)

// herdrExports is the "herdr" module: what tabs and agents call, and the
// cheap rest of herdr.d.ts. Promise-returning machine calls (exec, hc,
// readTextFile, ...) reject: they need a core connection the mod host
// does not have in this spike.
func (h *Host) herdrExports() map[string]any {
	snap := func(kind string) func() goja.Value {
		return func() goja.Value { return h.toJS(h.world.Snapshot(kind)) }
	}
	reject := func(name string) func() goja.Value {
		return func() goja.Value {
			p, _, rej := h.vm.NewPromise()
			rej(h.vm.NewGoError(fmt.Errorf("%s is not in the S9 spike", name)))
			return h.vm.ToValue(p)
		}
	}
	overlays := 0
	return map[string]any{
		"spaces":    snap("spaces"),
		"panes":     snap("panes"),
		"agents":    snap("agents"),
		"terminals": snap("terminals"),
		"focused":   snap("focused"),
		"theme":     snap("theme"),
		"window":    snap("window"),
		"layout":    snap("layout"),
		"settings":  snap("settings"),
		"machines":  snap("machines"),
		"layouts":   func() []string { return []string{"main"} },
		"keys":      func() []any { return []any{} },
		"commands":  func() []any { return []any{} },
		"layoutOptions": func() goja.Value {
			// The active layout's declared defaults (herdr.d.ts).
			out := map[string]any{}
			if l, ok := h.world.Snapshot("layout").(map[string]any); ok {
				if opts, ok := l["options"].(map[string]any); ok {
					for k, v := range opts {
						if o, ok := v.(map[string]any); ok {
							out[k] = o["default"]
						}
					}
				}
			}
			return h.toJS(out)
		},
		"props": func() goja.Value {
			if h.cur == nil {
				return goja.Null()
			}
			return h.cur.props
		},
		"shared": func(k string) goja.Value {
			v, ok := h.shared[k]
			if !ok {
				return goja.Undefined()
			}
			return h.toJS(v)
		},
		"setShared": func(k string, v goja.Value) goja.Value {
			h.shared[k] = v.Export()
			for _, i := range h.insts {
				h.notify(i)
			}
			return goja.Null()
		},
		"setAgentOrder": func(list []string) goja.Value {
			return goja.Null()
		},
		"run": func(name string, args map[string]any) goja.Value {
			h.logf("run %s %v", name, args)
			h.world.Run(name, args)
			return goja.Null()
		},
		"openOverlay": func(spec map[string]any) string {
			overlays++
			h.logf("openOverlay %v", spec)
			return fmt.Sprintf("o%d", overlays)
		},
		"closeOverlay":   func(id string) goja.Value { h.logf("closeOverlay %s", id); return goja.Null() },
		"notify":         func(n map[string]any) goja.Value { h.logf("notify %v", n); return goja.Null() },
		"placement":      func() goja.Value { return goja.Null() },
		"terminalRows":   func(string, int, int) goja.Value { return goja.Null() },
		"setWindowTitle": func(string) goja.Value { return goja.Null() },
		"setBadge":       func(string) goja.Value { return goja.Null() },
		"playSound":      func(string) goja.Value { return goja.Null() },
		"home":           func() string { return "/home/user" },
		"exec":           reject("exec"),
		"hc":             reject("hc"),
		"readTextFile":   reject("readTextFile"),
		"nextCommand": func() goja.Value {
			// Never resolves: no key commands reach a mod in the spike.
			p, _, _ := h.vm.NewPromise()
			return h.vm.ToValue(p)
		},
	}
}
