//go:build !windows

package main

// attachConsole and releaseConsole do nothing off Windows: there
// moseygui writes to the terminal or the pipe that it was given.
func attachConsole()  {}
func releaseConsole() {}
