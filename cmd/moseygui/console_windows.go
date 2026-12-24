package main

import (
	"fmt"
	"os"

	"github.com/danielbodart/mosey/internal/winconsole"
)

// releaseConsole closes the console that Windows made for moseygui
// alone, when Explorer or the Start menu started it: moseygui is a
// console program, so its -version and usage reach a shell, but a
// window needs no empty console beside it (G9,
// docs/plans/gui-and-platforms.md §6.1). A console that a shell shares
// stays. main calls it before it reads whether stdin is a terminal, so
// the copy question does not go to a console that is gone.
func releaseConsole() {
	if _, err := winconsole.ReleaseOwnConsole(); err != nil {
		fmt.Fprintf(os.Stderr, "moseygui: %v\n", err)
	}
}
