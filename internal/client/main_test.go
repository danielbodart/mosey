package client

import (
	"os"
	"testing"

	"github.com/danielbodart/mosey/internal/testkit/askpasstest"
)

// TestMain lets this test binary be the askpass program of a test
// (askpasstest), which a shell script cannot be on Windows.
func TestMain(m *testing.M) {
	askpasstest.Main()
	os.Exit(m.Run())
}
