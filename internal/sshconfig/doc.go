// Package sshconfig reads the ssh_config subset of plan §5 and gives the
// values that `ssh -G` gives for one destination (ssh.md §3). It is the
// first half of mosey's own SSH (spike S10): Android has no system ssh,
// so the client must read the user's config itself (D6).
//
// It is a package of its own, with nothing of ours under it, because it
// does no network I/O and runs no program. All the files, the home
// directory and the local user come through Env, so the tests replace
// all of them and never read ~/.ssh or /etc/ssh.
//
// The subset is small on purpose. A directive outside it in a block that
// applies is an error, not a silent skip: a directive such as ProxyJump
// or HostKeyAlias can change the host or the key that is trusted, and to
// ignore it could connect to another host (ssh.md §3.5). The directives
// that change nothing for a two-line, non-interactive bootstrap are in a
// table of their own, each with its reason.
//
// The behaviour follows OpenSSH 10.6 black-box (ssh.md provenance [ssh]),
// and agreement_test.go compares it with `ssh -G` where ssh is installed.
// Two measured facts are easy to get wrong: the `Host` patterns match the
// host as typed, case-sensitively, and only the resulting hostname is
// lower-cased; and -l, -p and -o on the command line come before the user
// and the port of the destination, the first of them winning (ssh.md
// §3.2, §3.3).
//
// The config is the user's own file, so it is not attacker input (§5).
// It is bounded and fuzzed anyway (ssh.md §3.6, §9).
package sshconfig
