// Package sshdtest is what every test harness with a real, throwaway
// sshd gives the far side: its whole environment, the same on any
// developer's host.
//
// A login through sshd runs the user's login shell, and that shell reads
// the host's own files. On NixOS, /etc/set-environment exports the host's
// environment.variables afresh in every new shell. A host may put its own
// SSH_AUTH_SOCK or PATH there: Dan's chase-trusted container exports
// frisket's agent socket unconditionally. Then a test that asks what agent
// or PATH the far side has gets the host's answer, not the test's. So the
// far side's environment is set in full here: the marker that says
// /etc/set-environment is read already, the test's own PATH, and a session
// shell that reads no profile.
//
// It is for tests only; no production package imports it.
package sshdtest
