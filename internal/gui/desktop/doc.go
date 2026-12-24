// Package desktop is the desktop settings that moseygui follows: GNOME's
// window button layout (§3.1 of docs/plans/gui-and-platforms.md) and its
// cursor blink settings (§3.6).
//
// The window reads them from the XDG settings portal
// (org.freedesktop.portal.Settings), which a desktop on Linux gives on
// the session bus, and watches its SettingChanged signal. That code is in
// cmd/moseygui, because it needs the bus. This package only turns a
// namespace, a key and a value into the settings, so tests reach it.
// Another process gives the values, so a value of the wrong type
// changes nothing, and the numbers are held to the schema's ranges.
//
// Windows has no portal: moseygui reads the caret's registry values
// there, and FromWindows turns them into the same keys, so the window
// keeps one model.
package desktop
