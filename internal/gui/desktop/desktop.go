package desktop

import (
	"github.com/danielbodart/mosey/internal/gui/blink"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
)

// Settings is what moseygui takes from the desktop.
type Settings struct {
	Buttons titlebar.Buttons
	Blink   blink.Settings
}

// Default is GNOME's defaults, for when the portal is missing or fails.
func Default() Settings {
	return Settings{Buttons: titlebar.ParseButtons(titlebar.DefaultButtons), Blink: blink.Default()}
}

// Key is one setting: its GSettings schema and key.
type Key struct{ Namespace, Name string }

const (
	wm        = "org.gnome.desktop.wm.preferences"
	iface     = "org.gnome.desktop.interface"
	layout    = "button-layout"
	blinks    = "cursor-blink"
	blinkTime = "cursor-blink-time"
	timeout   = "cursor-blink-timeout"
)

// Keys is every setting the window reads.
var Keys = []Key{{wm, layout}, {iface, blinks}, {iface, blinkTime}, {iface, timeout}}

// Set takes one setting's value. It says whether the value was one of
// Keys, of the right type.
func (s *Settings) Set(namespace, name string, value any) bool {
	switch (Key{namespace, name}) {
	case Key{wm, layout}:
		v, ok := value.(string)
		if ok {
			s.Buttons = titlebar.ParseButtons(v)
		}
		return ok
	case Key{iface, blinks}:
		v, ok := value.(bool)
		if ok {
			s.Blink.Blink = v
		}
		return ok
	case Key{iface, blinkTime}:
		v, ok := integer(value)
		if ok {
			s.Blink.Cycle = blink.CycleMillis(v)
		}
		return ok
	case Key{iface, timeout}:
		v, ok := integer(value)
		if ok {
			s.Blink.Timeout = blink.TimeoutSeconds(v)
		}
		return ok
	}
	return false
}

// integer is a GSettings integer, which the bus gives as int32 ("i").
func integer(v any) (int64, bool) {
	switch v := v.(type) {
	case int32:
		return int64(v), true
	case int64:
		return v, true
	case uint32:
		return int64(v), true
	}
	return 0, false
}
