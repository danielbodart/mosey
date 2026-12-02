// Command ownssh is cmd/mosey with app.Options.OwnSSH set: the bootstrap
// runs through mosey's own SSH, not the system ssh (plan §5, ssh.md §1
// item 2). The end-to-end tests build it, since OwnSSH is not a CLI flag.
// It is under testdata so that no release builds it.
package main

import (
	"os"

	"github.com/danielbodart/mosey/internal/app"
)

var version = "dev"

func main() {
	os.Exit(app.Main(os.Args, app.Options{Version: version, OwnSSH: true}))
}
