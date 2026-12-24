//go:build !unix

package nocore

// noCoreLimit has nothing to set off unix: Windows has no RLIMIT_CORE.
// It returns nil, not errors.ErrUnsupported, because Process fails
// closed on an error, and the Windows client must start. Windows writes
// a crash dump only when an administrator turns on Windows Error
// Reporting's LocalDumps; that dump is the administrator's choice, not
// a default [D: Dan, 2026-12-24: the Windows client, stage 1].
func noCoreLimit() error { return nil }
