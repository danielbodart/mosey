// Package sshconfig reads the ssh_config subset of plan §5 and gives the
// values that `ssh -G` gives for one destination (ssh.md §3). It is the
// first half of mosey's own SSH (spike S10): Android has no system ssh,
// so the client must read the user's config itself (D6).
//
// KexAlgorithms, Ciphers, MACs, HostKeyAlgorithms and
// PubkeyAcceptedAlgorithms are read because the system file sets them for
// OpenSSH. Algorithms applies one to mosey's own list, so the config can
// drop or reorder an algorithm but never add one (ssh.md §3.9).
//
// It is a package of its own, with nothing of ours under it, because it
// does no network I/O and runs no program. All the files, the home
// directory and the local user come through Env, so the tests replace
// all of them and never read ~/.ssh or /etc/ssh.
//
// The subset is small on purpose. A directive outside it in a block that
// applies is an error, not a silent skip: a directive such as
// KnownHostsCommand or CertificateFile can change the key that is trusted,
// and to ignore it could connect to another host (ssh.md §3.5). The
// directives that change nothing for a two-line, non-interactive
// bootstrap are in a table of their own, each with its reason.
//
// A refusal stops only the connections that its block applies to, or may
// apply to (ssh.md §3.7, Dan's rule of 2026-12-02): a new Host block for
// one host must not stop mosey for the others. So Match is evaluated for
// the criteria mosey has facts for, and a block that one of them rules
// out is skipped, whatever it holds. A block that mosey cannot rule out,
// because a criterion such as exec cannot be tested, is an error that
// names it, never a silent skip.
//
// The behaviour follows OpenSSH 10.6 black-box (ssh.md provenance [ssh]),
// and agreement_test.go compares it with `ssh -G` where ssh is installed.
// Two measured facts are easy to get wrong: the `Host` patterns match the
// host as typed, case-sensitively, and only the resulting hostname is
// lower-cased; and -l, -p and -o on the command line come before the user
// and the port of the destination, the first of them winning (ssh.md
// §3.2, §3.3).
//
// ProxyJump and -J (G21) are read here as the jump hosts: Resolve gives
// the hops of the destination, and Request.ForHop the request that
// resolves one hop with its own config and the file of -F (ssh.md §3.10).
// What is done with a jump host is jump.md.
//
// The config is the user's own file, so it is not attacker input (§5).
// It is bounded and fuzzed anyway (ssh.md §3.6, §9).
package sshconfig
