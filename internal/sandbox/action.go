package sandbox

import "github.com/danielbodart/mosey/internal/userenv"

// builtAction is the action each architecture's binary is built with,
// never chosen by the environment in a release build (server.md §6.1).
//
// D22: Kill on both architectures. The KILL soak (server.md §9, CI's
// kill-soak job, scripts/soak.sh) covers both on every push, and
// TestReleaseAction keeps it so. arm64 switched from Errno after CI run
// 43626969195 (commit 1c73272) soaked it under Kill for 150 s on
// ubuntu-24.04-arm with a CPU quota, with no role killed.
var builtAction = map[Arch]Action{
	AMD64: Kill,
	ARM64: Kill,
}

// DefaultAction is the action this architecture's binary is built with.
func DefaultAction() Action {
	arch, err := Native()
	if err != nil {
		return Kill
	}
	return builtAction[arch]
}

// ParseAction is the action the server's roles enter their sandbox with:
// in a soak build (action_soak.go) MOSEY_SOAK_ACTION's, if it names one,
// so the soak can run either architecture under Kill, or Log for
// discovery, before its default changes; else DefaultAction. A release
// build never reads e. app parses it once, from what main read.
func ParseAction(e userenv.Environ) Action {
	if soakBuild {
		if a, ok := parseActionName(e.Get("MOSEY_SOAK_ACTION")); ok {
			return a
		}
	}
	return DefaultAction()
}

// parseActionName is the Action that String names, if any.
func parseActionName(name string) (Action, bool) {
	switch name {
	case "kill":
		return Kill, true
	case "errno":
		return Errno, true
	case "log":
		return Log, true
	case "trap":
		return Trap, true
	}
	return 0, false
}
