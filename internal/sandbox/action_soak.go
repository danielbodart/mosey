//go:build soak

package sandbox

// A soak build takes MOSEY_SOAK_ACTION (kill, errno, log or the SIGSYS
// one), so CI can soak an architecture under Kill before its default
// changes, and the discovery procedure can log every syscall or crash with
// the stack that made a missing one (server.md §6.3, §9). A release build
// has no such knob: this file is not in it.
const soakBuild = true
