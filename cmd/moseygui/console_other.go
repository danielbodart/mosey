//go:build !windows

package main

// releaseConsole does nothing off Windows: a desktop starts moseygui
// with no terminal of its own.
func releaseConsole() {}
