//go:build !linux && !darwin

package client

// guardSignals does nothing here. On Windows, Ctrl+C at the console
// prompt ends the prompt's context (endSignals in internal/app), and the
// prompt puts the echo back as it ends.
func guardSignals(*echoGuard, func() error, func(error)) (stop func()) { return func() {} }
