//go:build !linux && !darwin

package client

const promptChildArg = "--prompt-child"

// promptChild is only for the Unix signal tests.
func promptChild() int { return 2 }
