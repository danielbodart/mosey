package driver

import (
	"bytes"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

// client runs moseygui -driver with args and gives its exit status,
// stdout and stderr.
func client(dirs userenv.Dirs, stdin string, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	status := Main(args, dirs, strings.NewReader(stdin), &out, &errOut)
	return status, out.String(), errOut.String()
}

func TestOffKeepsNothing(t *testing.T) {
	var s Sink = Off{}
	if s.On() {
		t.Fatal("Off is on")
	}
	s.Event("x")
	s.Screen(nil)
	s.Close()
}
