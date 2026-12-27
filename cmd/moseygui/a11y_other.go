//go:build !linux

package main

// startA11y does nothing outside Linux: AT-SPI is the Linux desktop's.
// macOS and Windows have accessibility APIs of their own, which moseygui
// does not use yet.
func (w *window) startA11y() {}
