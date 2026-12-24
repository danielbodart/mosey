//go:build !linux && !darwin && !windows

package filewatch

import "errors"

// Only Linux, macOS and Windows have a watch (ui.md §11). Elsewhere moseygui reads
// the files only at start.
func start([]watched, chan<- struct{}, chan struct{}) (func(), error) {
	return nil, errors.ErrUnsupported
}
