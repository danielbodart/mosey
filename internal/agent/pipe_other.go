//go:build !windows

package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// dialPipe fails off Windows: only Windows has named pipes of this form.
func dialPipe(_ context.Context, path string) (net.Conn, error) {
	return nil, fmt.Errorf("the agent %s is a Windows named pipe: %w", path, errors.ErrUnsupported)
}
