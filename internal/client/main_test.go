package client

import (
	"os"
	"testing"

	"github.com/danielbodart/mosey/internal/testkit/askpasstest"
)

// TestMain lets this test binary be the askpass program of a test
// (askpasstest), which a shell script cannot be on Windows, and the
// process of a passphrase prompt that a test signals (promptChild).
func TestMain(m *testing.M) {
	askpasstest.Main()
	if len(os.Args) > 1 && os.Args[1] == promptChildArg {
		os.Exit(promptChild())
	}
	os.Exit(m.Run())
}
