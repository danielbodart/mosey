package main

import (
	"os"

	"github.com/danielbodart/mosey/internal/app"
)

// version is set at build time (scripts/build.sh); a plain go build says
// so rather than claim a release.
var version = "dev"

func main() {
	os.Exit(app.Main(os.Args, os.Environ(), app.Options{Version: version}))
}
