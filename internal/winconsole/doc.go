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
// ReleaseOwnConsole, also in console_windows.go, lets a window program
// close the console that Windows made for it alone (moseygui, G9).
//
// golang.org/x/sys/windows has no ReadConsoleInputW, GetConsoleProcessList
// or FreeConsole, so the package loads them from kernel32.dll itself.
package winconsole
