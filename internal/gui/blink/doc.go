// Package blink is when moseygui's cursor shows while it blinks
// (docs/plans/gui-and-platforms.md §3.6), as in GNOME Console.
//
// GNOME gives three settings in org.gnome.desktop.interface
// (gsettings-desktop-schemas): cursor-blink, whether the cursor blinks;
// cursor-blink-time, the length of one whole cycle, on and off, in
// milliseconds; and cursor-blink-timeout, the time in seconds after which
// the cursor stops blinking. The window reads them through the settings
// portal. The timeout counts from the last key, paste or new output, and
// each of them also starts the cycle again with the cursor on, so the
// cursor shows while the user types.
//
// The program can ask for a blinking or a steady cursor with DECSCUSR
// [xterm]: an odd shape blinks, an even one is steady, and 0 is the
// terminal's default. VTE's default, VTE_CURSOR_BLINK_SYSTEM, follows
// the desktop's setting, and so does moseygui's default. A program's
// blinking shape still does not blink while the desktop's cursor-blink
// is off [D]: users turn blinking off for a reason, and the program does
// not know it.
//
// The package is plain time arithmetic, with no Gio, no clock of its
// own and no timer. The window asks it at each frame whether the cursor
// shows and when that changes next, and asks Gio for one frame then
// (op.InvalidateCmd). After the timeout it gives no next time, so a
// still window draws no more frames.
package blink
