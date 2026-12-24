// Package winconsole reads the Windows console's input records: the keys
// and the window size changes, which come mixed in one queue.
//
// Windows has no SIGWINCH. The console tells a program of a new size
// only with a WINDOW_BUFFER_SIZE_EVENT record, in the same queue as the
// keys, which only ReadConsoleInput gives (docs/plans/gui-and-platforms.md
// §6.1). So the client reads records, not bytes, and resize is event
// driven, with no poll of the size [D: Dan, 2026-12-24].
//
// The package has two parts. The Record type and the Decoder are pure
// code with no build tag, so they are tested and fuzzed on any platform.
// Input, in console_windows.go, is the one part that calls Win32: it
// waits for records, or for a stop event, and reads them.
//
// AttachParent and Free, also in console_windows.go, let moseygui, a
// GUI-subsystem program with no console, write its version and usage to
// the console of the shell that started it.
//
// golang.org/x/sys/windows has no ReadConsoleInputW, AttachConsole,
// FreeConsole or VkKeyScanW, so the package loads them from kernel32.dll
// and user32.dll itself.
package winconsole
