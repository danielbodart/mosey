//go:build !linux

package main

// serverBinary is "" off Linux: there moseygui is the one binary, GUI and
// server (G1). macOS's sandbox works with cgo on (GO2, confirmed in CI).
func serverBinary(string) string { return "" }
