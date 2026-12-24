//go:build !unix && !windows

package driver

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

func TestWithNoPeerCheckTheDriverDoesNotStart(t *testing.T) {
	dirs := userenv.Dirs{Runtime: t.TempDir()}
	if s, err := Listen(dirs, 1); !errors.Is(err, errors.ErrUnsupported) {
		if s != nil {
			s.Close()
		}
		t.Fatalf("Listen gave %v, not ErrUnsupported", err)
	}
}

func TestWithNoPeerCheckTheClientFindsNoDriver(t *testing.T) {
	dirs := userenv.Dirs{Runtime: t.TempDir()}
	status, _, errOut := client(dirs, "", "tree")
	if status != 1 || !strings.Contains(errOut, "MOSEYGUI_DRIVER=1") {
		t.Fatalf("%d %q", status, errOut)
	}
}
