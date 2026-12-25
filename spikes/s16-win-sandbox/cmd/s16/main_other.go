//go:build !windows

// Command s16 is spike S16, a Windows-only program; see main.go.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "s16 runs on Windows only")
	os.Exit(2)
}
