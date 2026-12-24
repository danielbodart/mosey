//go:build !windows

package links

import (
	"errors"
	"testing"
)

func TestOpenIsWindowsOnly(t *testing.T) {
	if err := Open("https://example.com/"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Open = %v, want ErrUnsupported", err)
	}
}
