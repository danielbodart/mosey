//go:build !windows

package links

import "errors"

// Open is Windows's opener. Elsewhere the window runs Command's program.
func Open(string) error { return errors.ErrUnsupported }
