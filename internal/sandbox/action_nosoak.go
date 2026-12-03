//go:build !soak

package sandbox

// A release build takes no action from the environment (server.md §6.1).
const soakBuild = false
