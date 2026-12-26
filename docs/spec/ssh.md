# SSH in Go: mosey's own SSH client (spike S10)

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Owner: **bootstrap-client**. Packages: `internal/sshconfig` (new),
`internal/sshclient` (new), and the seam in `internal/bootstrap/ssh.go`.
The scope is `docs/plans/gui-and-platforms.md` §5. This document is the
design. It comes before the code (PLAN §4).

Decisions implemented: D6 (start over SSH, with the user's config; as
amended 2026-12-03, mosey's own SSH is the only SSH), D7
(the upload runs over the same SSH), D25 (agent forwarding with a
trustworthy session-bind, or no agent), D28 (plain `ssh -A` semantics, no
agent-specific code). PLAN §2 is locked. If this text and PLAN disagree,
PLAN is correct.

Provenance tags:

- **[ssh]**: black-box behaviour of OpenSSH 10.6 (10.6p1 and 10.6p2),
  or its documents (`ssh(1)`, `ssh_config(5)`, `PROTOCOL.agent`,
  draft-miller-ssh-agent). "Checked black-box" means a test compares our
  result with `ssh -G`. mosey follows this release, not an older one.
- **[x/crypto]**: `golang.org/x/crypto` v0.59.0, read in the Go module
  cache. It is BSD-licensed. Reading it is allowed.
- **[RFC n]**: RFC 4251 (architecture), 4252 (authentication), 4253
  (transport), 4254 (connection).
- **[§5]**: the plan's §5. **[D*n*]**: a locked decision.
- **[derived]**, **[choice]**: as in `bootstrap.md`.

No Mosh source was consulted. Mosh has no SSH client of its own.

---

## 1. Why, and what stays the same

Android has no system `ssh`. Windows has `ssh.exe` only as an optional
feature, with its agent off by default (plan §6.1). So the client needs
its own SSH. The other platforms get it too ("batteries included") [§5].

The goal: the same behaviour as `ssh -A`. That is agent forwarding,
pinned host keys, and no prompt to accept a new key. An unknown host is a
hard failure, with no prompt [§5].

In this document, **mosey's own SSH** is `internal/sshconfig` and
`internal/sshclient` together. §10 uses the older name "the Go path" for
it.

These things hold:

1. **mosey's own SSH is the only SSH.** *Changed 2026-12-03 (Dan): "Lets
   drop the real ssh" (PLAN D6, amended).* Until then the system ssh was
   the default, and this Go path was an option. Now the client runs no
   `ssh` program and has no `ssh -G` step. There is no fallback and no
   setting to choose another SSH.
2. **It is always on.** `app.Main` sets `bootstrap.SSH.Transport` to
   `sshclient.OS` for every client. `app.Options.OwnSSH`, `MOSEY_SSH`
   and the `-ssh PROGRAM` flag are removed. Tests give `SSH.Transport`
   directly.
3. **The lines, the probe, the upload and every protocol number stay the
   same.** mosey's own SSH runs the same `RemoteCommand` string
   (`bootstrap.md` §4.1) with an `exec` request [RFC 4254 §6.5]. The
   server sees no difference.
4. **The launcher has no agent trigger.** *Changed 2026-12-03 (Dan:
   "remove").* The trigger made the system ssh send its bind. mosey's own
   SSH makes the bind itself, so the trigger and the client's stub that
   answered it are removed (§6.4, `bootstrap.md` §8).

---

## 2. Package layout

```
internal/sshconfig   ()                          -- the ssh_config subset: parse, match, expand
internal/sshclient   (sshconfig, bootstrap, agent; golang.org/x/crypto/ssh,
                      ssh/knownhosts, ssh/agent) -- dial, proxy, host keys, auth, forwarding, the bind
```

In the import list of `architecture.md` §1, `sshconfig` goes next to
`startup` (it imports nothing of ours), and `sshclient` goes after
`bootstrap` and `agent`. `client` and `app` may import `sshclient`.
`bootstrap` imports `sshconfig` for the `Resolved` type (§2.4), but never
`sshclient`. It only declares the interfaces that `sshclient` implements
(§2.3). So the DAG stays a DAG.

Each package has a `doc.go` that says what it is for and why it has its
shape.

### 2.1 `internal/sshconfig`

It reads the config files and the user's ssh options, and gives the
values for one destination. It does no network I/O and runs no program.

```go
// Request is what the user typed: the destination and the ssh options
// that bootstrap.SplitSSHOptions kept (bootstrap.md §2.1).
type Request struct {
	Destination string   // host, user@host, or ssh://[user@]host[:port]
	Args        []string // normal form: -o K=V, -p N, -l U, -i F, -F FILE, -J HOPS
	Agent       byte     // 'A', 'a' or 0, as bootstrap.SSHOptions.Agent
}

// Env is everything outside the files: tests replace all of it.
type Env struct {
	Home      string                       // $HOME; "~" expands to it
	LocalUser string                       // the default User
	ReadFile  func(string) ([]byte, error) // bounded by the caller (§3.6)
	Glob      func(string) ([]string, error)
	System    string                       // the system config, "/etc/ssh/ssh_config"
	LookupEnv func(string) (string, bool)  // ${VAR}
	UID       string                       // %i; "" is unknown
	LocalHost string                       // %l, %L, %C; "" is unknown
}

// Resolved is the result for one destination: every value after the
// first-match rule, the token expansion and the defaults.
type Resolved struct {
	Host               string   // the destination's host, as typed (§3.3)
	HostName           string   // lower case
	Port               int
	User               string
	IdentityFiles      []string // expanded, in order
	IdentitiesOnly     bool
	ForwardAgent       bool
	ConnectTimeout     time.Duration // 0 is the OS default
	StrictHostKeyChecking string     // as ssh -G prints it, for the log; behaviour is §5.3
	UserKnownHosts     []string // expanded; empty for "none"
	GlobalKnownHosts   []string
	ProxyCommand       string   // expanded; "" for none
	ProxyJump          []Hop    // §3.10; tokens expanded; nil for none or not set.
	                            // Hop is {User, Host, Port int (0: not given)}
	ProxyJumpText      string   // the hops in normal form, before expansion;
	                            // "" for none or not set
	IdentityAgent      string   // as ssh -G prints it; "" when not set
	HostKeyAlias       string   // lower case; "" when not set
	// The §3.9 values as written, with their +, - or ^; "" when not set.
	KexAlgorithms, Ciphers, MACs                string
	HostKeyAlgorithms, PubkeyAcceptedAlgorithms string
	ForwardUI          string   // MoseyForwardUI (§3.11): allow or refuse;
	                            // refuse when not set
}

func Resolve(r Request, e Env) (Resolved, error)
```

A parse error names the file and the line. A directive outside the subset
gives an error that names the directive, but only when its block may
apply to the connection (§3.7).

### 2.2 `internal/sshclient`

It implements the seam (§2.3) with x/crypto/ssh.

| File | Job |
|---|---|
| `transport.go` | `Transport`: `Resolve` gives `sshconfig.Resolved`; `Exec` takes it and returns a `Cmd` |
| `cmd.go` | `Cmd`: one SSH connection, one session, one `exec` request |
| `dial.go` | TCP dial with `ConnectTimeout`, each address in turn (§4.1) |
| `proxy_unix.go`, `proxy_other.go` | `ProxyCommand` with `/bin/sh -c` (§7). `unix` only, Android included; the other file returns `errors.ErrUnsupported` |
| `jump.go` | a connection over the jump host: `Transport.Jump`, a dialer that `internal/jump` gives, returns a `net.Conn` over a `direct-tcp` stream (§3.10, `jump.md` §7.1). `Cmd.run` uses it in place of `dialDirect` and `startProxy` when it is set |
| `hostkey.go` | known_hosts check and `HostKeyAlgorithms` (§5) |
| `auth.go` | public-key auth from the agent and `IdentityFile` (§4.3) |
| `forward.go` | the bind for authentication (§4.3) |
| `kextap.go` | reads the server's first key exchange to get the bind's signature (§6.3) |

### 2.3 The seam in `internal/bootstrap/ssh.go`

`bootstrap` declares two interfaces, and `sshclient` implements them.
`Cmd` has the shape of the parts of `*exec.Cmd` that the client uses:

```go
// Transport is how a bootstrap reaches the host: mosey's own SSH.
type Transport interface {
	Resolve(ctx context.Context, dest string, o SSHOptions) (sshconfig.Resolved, error)
	Exec(ctx context.Context, c sshconfig.Resolved, r ExecRequest) Cmd
}

// ExecRequest is what the bootstrap asks the far side to run.
type ExecRequest struct {
	Remote       string // SSH.RemoteCommand(), or uploadCommand
	ForwardAgent bool   // §6.4: send auth-agent-req@openssh.com
	Batch        bool   // R3's reconnect: nothing may ask the user (§7)
}

// Cmd is one run, with the shape of *exec.Cmd.
type Cmd interface {
	SetStdio(stdin io.Reader, stdout, stderr io.Writer) // before Start
	Start() error
	Wait() error // an error with ExitCode() int, as *exec.ExitError
	Run() error
	Signal(os.Signal) error // os.Kill is Kill
	Pid() int               // the process; 0 for a run in this process
	Name() string           // for messages: "ssh", or "mosey's ssh"
}
```

- `SSH.Resolve` calls `Transport.Resolve`. A remote `SSH` needs a
  `Transport`.
- `SSH.Command` and `SSH.UploadCommand` call `Transport.Exec` and return
  its `Cmd`.
- `ExitStatus` reads any error that has `ExitCode() int`, not only
  `*exec.ExitError`. So the client's status switch (0, 126, 127, 255)
  works for mosey's own SSH and for the local launcher.
- `Pid` is 0 for every remote run, because the run is in the client's
  process. So the run writes to the client's own copies of the pipe ends.
  The client closes those copies when the run ends, not after `Start`.
  Then stdout reads EOF when the run ends, as it does when a process
  exits.
- `bootstrap.ExecCmd` wraps only the local launcher (`bootstrap.md`
  §2.2).

How the client uses the seam:

- `app.Main` sets `SSH.Transport` to `sshclient.OS`: the user's config
  files and the agent at `SSH_AUTH_SOCK`.
- The client uses `Cmd` everywhere: the bootstrap, the upload, `-list`
  and `-kill`.
- If `AgentSocket` says that ssh forwards the agent, the client sets
  `SSH.ForwardAgent`. The line then says agent=yes, and the bootstrap's
  `ExecRequest` has `ForwardAgent` (§6.4). The upload never asks for the
  agent.
- After the credential line, the client calls `SessionBind` (§6.5). With
  no bind, it writes the agent line of `agent.md` §2.4 once, with the
  reason.

The seam has one production `Transport`: `sshclient`. It stays an
interface for two reasons. `bootstrap` imports no SSH library (§2). The
client's tests give their own `Transport`, which runs the remote command
with `/bin/sh`.

*Until 2026-12-03 the seam also had a system ssh path. `Pid` then named
the ssh process for D25's bind capture. Both are removed (D6 as amended).*

### 2.4 What `Transport.Resolve` gives

`Resolve` gives the typed `sshconfig.Resolved` of §2.1. The client and
`Exec` use the same value. Nothing writes it as text or reads it back.

`Resolve` also builds the algorithm lists of §3.9. If a list is empty,
`Resolve` refuses the host before any connection (§3.9).

The client uses these fields:

| Field | Used for |
|---|---|
| `ForwardAgent`, `IdentityAgent` | the agent decision: `AgentSocket` (`bootstrap.md` §5) |
| `HostName`, `Port`, `HostKeyAlias`, `UserKnownHosts`, `GlobalKnownHosts` | the pin of the bind (`agent.md` §2.3) |
| `HostName` | the UDP address fallback: `ChooseAddr` (`bootstrap.md` §7.2) |
| `ProxyCommand` | the note that UDP does not follow a proxy (`bootstrap.md` §7.2) |
| `ProxyJump` | the jump host (`jump.md` §3, §5); more than one hop stops the client (`jump.md` §8) |
| `User`, `HostName`, `Port` | the remembered host (`bootstrap.md` §4.7.5) |

`Exec` uses every field. It builds the §3.9 lists again from the values.
It refuses a value that leaves no algorithm, and a value with no
`HostName`, no `User` or a `Port` outside 1 to 65535. A value from
`Resolve` is never one of these, but a test can make one by hand.

*Until 2026-12-06 `Resolve` wrote the values as the keywords that
`ssh -G` prints, and `Exec` parsed them back. That form came from the
system ssh path, which is removed (D6 as amended 2026-12-03).*

---

## 3. The ssh_config subset

### 3.1 The directives

Only the directives in Dan's nix-config are supported [§5], and two that
the system files need. §3.8 lists each directive of the nix-config and
what mosey's own SSH does with it.

| Directive | Values | Tokens |
|---|---|---|
| `Host` | one or more patterns (§3.3) | none |
| `HostName` | a name or an address | `%h`, `%%` |
| `User` | a user name, with no `%` and no `${` (§3.3) | none |
| `Port` | 1 to 65535, with an optional `+`, or a service name such as `http` [ssh] | none |
| `IdentityFile` | a path; several lines add files, each path once | the path tokens (§3.3), `~`, `${VAR}` |
| `IdentitiesOnly` | `yes`, `no` | none |
| `ForwardAgent` | `yes`, `no` | none |
| `ConnectTimeout` | a time in ssh's format, or `none`; 0 is `none` (§3.3) [ssh] | none |
| `StrictHostKeyChecking` | `yes`, `no`, `ask`, `accept-new`, `off` | none |
| `UserKnownHostsFile` | one or more paths, or `none` | the path tokens, `~`, `${VAR}` |
| `GlobalKnownHostsFile` | one or more paths, or `none`, as written | none, and no `~` [ssh] |
| `Include` | one or more paths with globs (§3.4) | `~`, `${VAR}` |
| `ProxyCommand` | the rest of the line, or `none` in any case [ssh] | `%h`, `%n`, `%p`, `%r`, `%%` |
| `ProxyJump` | `none`, or a comma list of `[user@]host[:port]` or `ssh://[user@]host[:port]` (§3.10) | `%h`, `%n`, `%p`, `%r`, `%%`, at connect time (§3.10) |
| `IdentityAgent` | `none`, `SSH_AUTH_SOCK`, `$VAR`, or a socket path (§4.3) | in a path: the path tokens, `~`, `${VAR}` |
| `HostKeyAlias` | a name; known_hosts is asked about it (§5.1) | none; lower-cased [ssh] |
| `KexAlgorithms`, `Ciphers`, `MACs` | a list, with an optional `+`, `-` or `^` (§3.9) | none |
| `HostKeyAlgorithms`, `PubkeyAcceptedAlgorithms` | the same, and patterns in each form (§3.9). `PubkeyAcceptedKeyTypes` is the old name of `PubkeyAcceptedAlgorithms` [ssh] | none |
| `Match` | criteria (§3.7) | none |
| `IgnoreUnknown` | one comma list of patterns (§3.11) | none |
| `MoseyForwardUI` | `allow` or `refuse`, in any case; `refuse` when not set (§3.11) | none |
| `AddKeysToAgent` | `yes`, `no`, `ask`, `confirm`, `confirm TIME` or `TIME`, in any case; `no` when not set (§4.3.3) | none |
| `BatchMode` | `yes`, `no`, `true`, `false`, in any case; `no` when not set (§4.3.2) | none |

`Port` and `GlobalKnownHostsFile` are not in the §5 list. NixOS writes
`GlobalKnownHostsFile` in `/etc/ssh/ssh_config` (checked on dan-desktop,
2026-12-02): it is how the system names the "system known hosts" that §5
asks for. `Port` is the config form of `-p` and of `ssh://host:port`. See
§10, question 2.

`ForwardAgent` takes only `yes` and `no` here. A socket path or a `$VAR`
value is outside the subset (§3.5).

`IdentityAgent` values are kept as `ssh -G` prints them [ssh: checked
black-box, OpenSSH 10.6p2]. `none`, `SSH_AUTH_SOCK` and `$VAR` are kept
as written. Only `none` in lower case is "no agent": `None` is a path.
Any other value is a path: `~`, the tokens and `${VAR}` are expanded.

### 3.2 The files and the order

1. The `-o` options on the command line, in order. Then `-p`, `-l`,
   `-i`. Then the user part and the port of the destination.
2. The file of `-F`, if given. Else `~/.ssh/config`, then the system
   file `/etc/ssh/ssh_config` [ssh: `ssh(1)` says `-F` makes ssh ignore
   the system file].

A file that does not exist is skipped, except the file of `-F`: it must
exist [ssh: checked black-box]. A file that exists but cannot be read is
an error.

**First match wins.** For each directive, the first value obtained is
used [ssh: `ssh_config(5)`]. A later value of the same directive is
ignored. Exceptions [ssh]:

- `IdentityFile`: every value adds a file, in the order read. A path
  that is already in the list is not added again. The comparison is on
  the text before the expansion [ssh: checked black-box: `-i /k` and
  `IdentityFile /k` give `/k` once; `/k/%h` and `/k/h` give both].
- `Include`: every line is processed.
- `UserKnownHostsFile`, `GlobalKnownHostsFile`: the first line wins, and
  that one line can name several files.

`-A` and `-a` override `ForwardAgent` from every source (`bootstrap.md`
§2.1).

The user comes from, first to last: the first of `-l` and `-o User` on
the command line, the destination's `user@`, the first `User` line, the
local user name [ssh: checked black-box, OpenSSH 10.6p2]. The port comes
from the first of `-p` and `-o Port`, the destination's `:port`, the
first `Port` line, then 22 [ssh: checked black-box].

**Names from the command line.** ssh puts `%h` and `%r` into
`ProxyCommand` with no quoting, and a shell runs it (§7). So ssh refuses
a host or a user from the command line that holds a shell character
[ssh: checked black-box, OpenSSH 10.6p2, each printable ASCII
character]. mosey refuses the same, so that a destination mosey did not
type itself (an `ssh://` link, a saved target) cannot run a command.
OpenSSH 9.6 added this check for CVE-2023-51385 (its release notes).
Older or patched builds refuse fewer characters: Apple's OpenSSH 9.9p2
accepts `$` and `\` in a user and `,` in a host [M: dan-mac,
2026-12-02]. mosey does not accept them. The rules are:

- The host of the destination: a control character, a leading `-`, a
  backquote, or one of `"` `$` `&` `'` `(` `)` `,` `;` `<` `>` `\` `{`
  `|` `}`.
- The user of the destination, of `-l` and of `-o User`: a control
  character, a leading `-`, or one of the same characters except `,`.

`HostName` and `User` from a config file are not checked, as ssh does
not check them: the config is the user's own file [§5].

Defaults [ssh: `ssh_config(5)`]:

- `UserKnownHostsFile`: `~/.ssh/known_hosts ~/.ssh/known_hosts2`.
- `GlobalKnownHostsFile`: `/etc/ssh/ssh_known_hosts
  /etc/ssh/ssh_known_hosts2`.
- `IdentityFile`: `~/.ssh/id_rsa`, `~/.ssh/id_ecdsa`,
  `~/.ssh/id_ecdsa_sk`, `~/.ssh/id_ed25519`, `~/.ssh/id_ed25519_sk`,
  `~/.ssh/id_mldsa44_ed25519` [ssh: checked black-box, `ssh -G` of
  OpenSSH 10.6p2]. These apply only when no `IdentityFile` is set.
- `ForwardAgent no`, `IdentitiesOnly no`, `StrictHostKeyChecking ask`.

`~` is `Env.Home`, which is `$HOME`. ssh uses the password database. We
use `$HOME` so that tests can replace it, and because Android has no
password database for the app [choice].

### 3.3 Lines, `Host` and patterns

**Lines** [ssh: `ssh_config(5)`]:

- A line is a keyword, then its arguments. Whitespace or one optional
  `=` separates them.
- Keywords are case-insensitive. Arguments are case-sensitive.
- An empty line and a line whose first non-blank is `#` are comments.
- Double quotes and single quotes hold whitespace. A quoted part joins
  the text next to it: `a"b c"d` is `ab cd`. An unclosed quote is an
  error [ssh: checked black-box, OpenSSH 10.6p2].
- A backslash before `\`, `"` or `'` gives that character, in quotes or
  not. A backslash before a space outside quotes gives the space. Every
  other backslash stays [ssh: checked black-box].
- An argument that starts with `#` outside quotes starts a comment. A `#`
  inside an argument is a plain character [ssh: checked black-box].
- `ProxyCommand` takes the rest of the line as it is, quotes included.
  The shell reads it (§7).

To read quotes as plain text is not safe. `Host 'foo'` would match no
host, and the block's `HostName` and `User` would be lost with no error.

**Values** [ssh: checked black-box, OpenSSH 10.6p2]:

- `ConnectTimeout` is `none`, or terms of a decimal number and an
  optional unit `s`, `m`, `h`, `d` or `w`, in either case. The terms are
  added: `1h30m` is 5400 seconds. A number with no unit is seconds. At
  most one term is in seconds (ssh refuses `1s1s` and `1s1`). The sum is
  at most 2147483647 seconds. `None` and `NONE` are errors.
- A `User` from the config or `-o` can hold tokens and `${VAR}` in
  ssh. mosey does not expand them, so a `%` or `${` in it is an error. A
  user from `-l` or the destination is taken as it is, as ssh takes it.

**Blocks.** A `Host` or `Match` line starts a block. The lines before the
first such line in a file apply to every host. A block applies when its
`Host` line matches the host, or when its `Match` line is true (§3.7).
The lines of a block that does not apply are parsed for syntax only.
Their values are not used, and an unsupported directive in them is not
an error (§3.5).

**Which name is matched.** The `Host` patterns match the host as the user
typed it, not the `HostName`, with no change of case [ssh: checked
black-box, OpenSSH 10.6p2: `ssh -G Foo` prints `host Foo`, and `Host foo`
does not match it]. Only the resulting `hostname` is lower-cased, after
the expansion of `HostName` [ssh: checked black-box: `HostName %h.LAN`
gives `foo.lan`].

**Patterns** [ssh: `ssh_config(5)` PATTERNS]:

- `*` matches zero or more characters. `?` matches exactly one.
- All other characters match only themselves.
- A pattern that starts with `!` is negated.
- A `Host` line matches when at least one plain pattern matches and no
  negated pattern matches. A line with only negated patterns never
  matches.
- The comparison is case-sensitive [ssh: checked black-box].

The matcher is iterative, with no recursion, so a pattern of many `*`
cannot use much stack. Its time is O(len(pattern) × len(host)) [derived].

**Tokens** [ssh: `ssh_config(5)` TOKENS]:

| Token | Value |
|---|---|
| `%%` | a literal `%` |
| `%h` | in `HostName`: the host as typed (lower case). Elsewhere: the `HostName` after its own expansion |
| `%p` | the port |
| `%r` | the remote user |
| `%n` | the host as typed |
| `%d` | the home directory, `Env.Home` |
| `%u` | the local user, `Env.LocalUser` |
| `%i` | the local user ID, `Env.UID` |
| `%l` | the local host name, `Env.LocalHost` |
| `%L` | `%l` up to the first `.` |
| `%k` | `HostKeyAlias` if set, else the host as typed |
| `%j` | the host of the last `ProxyJump` hop, as written; empty when it is not set or is `none` (§3.10) |
| `%C` | the SHA-1 of `%l%h%p%r%j`, in hex [ssh: checked black-box] |

The path tokens are all of these. `IdentityFile`, `UserKnownHostsFile`
and `IdentityAgent` take them [ssh: `ssh_config(5)` TOKENS]. `HostName`
takes `%h` and `%%`. `ProxyCommand` and `ProxyJump` take `%h`, `%n`,
`%p`, `%r` and `%%`. When `Env` does not know `%i` or `%l`, the token is an error, not
a wrong path. Any other `%` sequence, and a `%` at the end, is an error
[ssh: ssh refuses an unknown token]. A directive with no tokens in the
table of §3.1 takes `%` as a plain character.

**Variables** [ssh: `ssh_config(5)` ENVIRONMENT VARIABLES]: `${VAR}` is
the variable from `Env.LookupEnv`. The tokens and the variables are
expanded in one pass, so a value is never expanded again: `%%${HOME}`
gives `%` and the home [ssh: checked black-box]. `$VAR` with no braces
stays as it is. A `${` with no `}` and an empty name are errors. A
variable that is not set is an error in `UserKnownHostsFile` [ssh:
checked black-box] and in `IdentityFile` [choice: no key is read from a
path that ssh does not use]. In `Include`, that path is skipped, as ssh
skips it [ssh: checked black-box].

The values are expanded after all files are read, because `%p` and `%r`
can come from a later line than the line that uses them [ssh: checked
black-box].

### 3.4 `Include`

[ssh: `ssh_config(5)`, `Include`]:

- One `Include` line can name several paths.
- A path can hold glob characters (`*`, `?`, `[...]`). Matches are
  processed in lexical order.
- `~` at the start of a path is the home directory.
- A relative path is relative to `~/.ssh` in a user file, and to
  `/etc/ssh` in the system file. A file named by `-F` counts as a user
  file.
- A glob that matches nothing is not an error. An explicit path that does
  not exist is not an error [ssh: checked black-box].
- An `Include` inside a `Host` block that does not apply is read, and a
  bad value in it is an error. But nothing in it applies, not even after
  a `Host *` in it [ssh: checked black-box].
- A `Host` line in the included file starts a block for the rest of that
  file. When the included file ends, the block of the `Include` line is in
  force again [ssh: checked black-box].

Bounds [choice]: the depth is at most 16. All files together are at most
64. A file that includes itself, directly or not, is an error, not a
loop.

### 3.5 Directives outside the subset

The parser puts each directive in one of three classes:

1. **Supported**: §3.1.
2. **Ignored**: directives that change nothing for a two-line,
   non-interactive bootstrap, or that the bootstrap turns off anyway
   (`bootstrap.md` §4.1). For example `ForwardX11`, `ForwardX11Trusted`,
   `ClearAllForwardings`, `LocalForward`, `RemoteForward`,
   `DynamicForward`, `ControlMaster`, `ControlPath`, `ControlPersist`,
   `RequestTTY`, `EscapeChar`, `PermitLocalCommand`, `LocalCommand`,
   `RemoteCommand`, `SessionType`, `StdinNull`,
   `ForkAfterAuthentication`, `Tunnel`, `TunnelDevice`, `SendEnv`,
   `SetEnv`, `ServerAliveInterval`, `ServerAliveCountMax`,
   `TCPKeepAlive`, `HashKnownHosts`, `CheckHostIP`, `VisualHostKey`,
   `LogLevel`, `Compression`, `AddressFamily any`,
   `UpdateHostKeys`. `AddressFamily` only with `any`, and
   `PubkeyAuthentication` only with `yes`. `GSSAPIAuthentication` in all
   its values [D: Dan, 2026-12-16]: stock Ubuntu sets it to `yes` under
   `Host *`. With `yes`, ssh tries GSSAPI, then the other methods
   [ssh: `ssh_config(5)`]. mosey's own SSH has no GSSAPI, so it does as
   ssh does with no Kerberos ticket. The "off" values of directives
   that turn off something mosey's own SSH does not have [D: Dan, 2026-12-19]:
   `KbdInteractiveAuthentication` and `PasswordAuthentication` only with
   `no` or `false`, and `PKCS11Provider` only with `none`. These values
   turn off something that is already off, so they change nothing. Each
   value can be in any case, as ssh reads it [ssh: checked black-box with
   `ssh -G -F`, OpenSSH 10.6p2]. The old names of these keywords act the
   same (§3.11). The list is a table in the code, with the reason for
   each.
3. **Refused**: every other directive. These can change the
   destination, the trust or the authentication: for example
   `KnownHostsCommand`, `CertificateFile`, `CanonicalizeHostname`, `ProxyUseFdpass`,
   `PKCS11Provider /usr/lib/p11.so`, `PasswordAuthentication yes`,
   `KbdInteractiveAuthentication yes`, `PubkeyAuthentication no`. To
   ignore them could connect to another host, or trust another key. So mosey stops with
   one line: `mosey: FILE:LINE: mosey's own SSH does not support
   DIRECTIVE`.

Class 2 and 3 apply only in a block that applies (§3.3, §3.7). For
example, NixOS's `/etc/ssh/ssh_config` includes systemd's file, which has
`ProxyUseFdpass` under `Host unix/* vsock/* machine/*`. That block does
not apply to a normal host, so it is not an error.

### 3.6 Bounds

The config is the user's own file, so it is not attacker input [§5]. It
gets a fuzz target anyway [§5]. Bounds [choice]:

- a file: at most 256 KiB (as `bootstrap.MaxConfig`);
- a line: at most 4 KiB;
- the `Host` patterns of one line: at most 256;
- the expanded value of one directive: at most 4 KiB.

### 3.7 `Match`, and which blocks can stop a connection

**Rule 1.** Something that mosey's own SSH cannot honour stops only the
connections that its block applies to, or may apply to [D: Dan,
2026-12-02]. A block that cannot apply to the connection is skipped,
whatever it holds. So a new `Host` block for one host never stops
mosey for the other hosts.

"May apply" is important. A block that mosey cannot rule out is not
skipped: it stops each connection that it may apply to (below). To skip
it could drop a value that ssh uses for every connection.

A line that ssh refuses in every block stops every connection, as it
stops ssh: a line with no keyword, an unclosed quote, a bad value of a
supported directive (`Port abc`), or a bad `Match` line (below). ssh
refuses the whole file for these [ssh: checked black-box, OpenSSH
10.6p2].

mosey is less strict than ssh in one way: it does not check the values
of an ignored or refused directive in a block that cannot apply. ssh
refuses `BatchMode maybe` in any block.

**The criteria** [ssh: `ssh_config(5)` Match; each rule checked
black-box with `ssh -G`, OpenSSH 10.6p2]:

| Criterion | mosey | True when |
|---|---|---|
| `all` | tests | always |
| `canonical` | tests | in the second pass only (below) |
| `final` | tests | in the second pass only |
| `host LIST` | tests | the host name so far matches LIST, case-insensitive |
| `originalhost LIST` | tests | the host as typed matches LIST, case-insensitive |
| `user LIST` | tests | the remote user so far matches LIST, case-sensitive |
| `localuser LIST` | tests | `Env.LocalUser` matches LIST, case-sensitive |
| `exec`, `localnetwork`, `tagged`, `command`, `version`, `sessiontype` | cannot test | |

- LIST is a comma-separated list of patterns, as for `Host` (§3.3): one
  plain pattern matches, and no negated pattern matches.
- `!` before a criterion negates it. `NAME=ARG` is the same as `NAME ARG`.
- Criterion names are case-insensitive.
- The block applies when every criterion is true.
- "The host name so far" is the first `HostName` read before the `Match`
  line, with `%h` expanded, in lower case. With no `HostName`, it is the
  host as typed. A later `HostName` line does not count.
- "The remote user so far" is the first `User` read before the line
  (the command line and the destination come first). With none, it is
  the local user.

**A bad `Match` line** stops every connection, as ssh stops: no
criterion, an unknown criterion, a criterion with no argument or an empty
one, `all`, `canonical` or `final` with `=`, `!!`, or `all` that is not
alone or right after one `canonical` or `final`.

**A criterion that mosey cannot test.** ssh tests the criteria from left
to right and stops at the first false one. mosey tests every criterion
that it can. Then:

1. If one of them is false, the block cannot apply. It is skipped. For
   example, `Match localuser root exec "x"` is skipped for user dan.
2. Else the block may apply. The connection stops with one line that
   names the file, the line and the criterion: `mosey:
   FILE:LINE: mosey's own SSH cannot test Match exec on-vpn, so it
   cannot tell if this block applies to HOST`.

mosey never runs the program of `exec`. ssh runs it when no criterion
before it is false.

**The second pass.** A `Match` line with `final` (not `!final`) asks for
a second pass over all the files. It asks even when its block cannot
apply, and even in an `Include` that applies nothing. The second pass:

- keeps every value of the first pass: the first value still wins;
- fixes the host name first: the `HostName` of the first pass, expanded
  and lower-cased, or the host as typed in lower case. `HostName` lines
  then change nothing;
- matches `Host` lines and `Match host` against that host name, not the
  host as typed. `Match originalhost` still sees the host as typed;
- makes `canonical` and `final` true.

mosey does not canonicalize: `CanonicalizeHostname` is refused where it
applies. So `canonical` is true only in the second pass, as with ssh
when `CanonicalizeHostname` is off.

**The server's system config.** Dan's host "server" has this block in
`/etc/ssh/ssh_config` (nix-config `hosts/server/auto-upgrade.nix`):

```
Match localuser root host github.com
  IdentityAgent /run/ssh-tpm-host-agent/sock
  IdentityFile /nix/store/...-ssh-tpm.pub
  IdentitiesOnly yes
```

For user dan, to any host, it cannot apply, so it is skipped. For root
to `github.com`, it applies.

### 3.8 The directives of Dan's nix-config

Each directive in Dan's nix-config ssh files (`features/ssh`,
`features/wake-on-lan`, `features/access-point`, `hosts/*/ssh.nix`, and
`programs.ssh` in any module), and in NixOS's `/etc/ssh/ssh_config` and
systemd's file that it includes:

| Directive | Where | mosey's own SSH |
|---|---|---|
| `Host` | every file | supported |
| `Match` | `hosts/server/auto-upgrade.nix` | supported (§3.7) |
| `HostName` (with `%h`) | `features/ssh`, `features/access-point`, `hosts/*` | supported |
| `User` | `hosts/server`, `hosts/gateway`, `hosts/modem`, access points, systemd's file | supported |
| `Port` | `hosts/dan-phone` | supported |
| `IdentityFile` | `features/ssh` (`tpmIdentity`), `hosts/server/auto-upgrade.nix` | supported |
| `IdentitiesOnly` | the same | supported |
| `IdentityAgent` | `hosts/server/auto-upgrade.nix` (a path), `hosts/modem` (`none`), `platforms/openwrt/flash.sh` (`-o IdentityAgent=none`) | supported |
| `ForwardAgent yes` | `features/ssh`, `hosts/server`, `hosts/dan-mac` | supported |
| `ConnectTimeout` | `features/ssh` | supported |
| `StrictHostKeyChecking` | `features/ssh`, systemd's file | supported (§5.3) |
| `UserKnownHostsFile` | `features/ssh` (`none`), systemd's file | supported |
| `GlobalKnownHostsFile` | NixOS `/etc/ssh/ssh_config` | supported |
| `Include` | NixOS `/etc/ssh/ssh_config` | supported |
| `ProxyCommand` (with `%h %p`) | `features/wake-on-lan`, systemd's file | supported (§7) |
| `HostKeyAlias` | `hosts/dan-phone` | supported (§5.1) |
| `KexAlgorithms`, `Ciphers`, `MACs` | the system file: nix-darwin on the Mac, NixOS `programs.ssh` | supported (§3.9) |
| `HostKeyAlgorithms`, `PubkeyAcceptedAlgorithms` | the system file, from `features/ssh/_policy.nix` | supported (§3.9) |
| `ForwardX11 no` | NixOS `/etc/ssh/ssh_config` | ignored |
| `CheckHostIP no` | systemd's file | ignored |
| `BatchMode yes` | `features/sudo-gate` (`-o BatchMode=yes`) | supported: no passphrase prompt (§4.3.2) |
| `ProxyUseFdpass yes` | systemd's file (`Host unix/*` and others) | refused; that block applies only to those names |
| `HostkeyAlgorithms +ssh-rsa` | `hosts/modem` | supported; `ssh-rsa` is dropped (§3.9) |
| `PubkeyAcceptedAlgorithms +ssh-rsa` | `hosts/modem` | supported; `ssh-rsa` is dropped (§3.9) |
| `PubkeyAuthentication no` | `hosts/modem` | refused; the modem only |

The modem block stays refused, because of `PubkeyAuthentication no`. The modem uses a password, which the Go
path never asks for (§4.3). It also needs `ssh-rsa` signatures with
SHA-1, which mosey's own SSH does not accept (§5.2). See §10, question 6.

### 3.9 `KexAlgorithms`, `Ciphers`, `MACs`, `HostKeyAlgorithms` and `PubkeyAcceptedAlgorithms`

*Added 2026-12-05 (Dan).* nix-config puts these three directives in the
system file `/etc/ssh/ssh_config`, which mosey reads (§3.2). Before, mosey
refused them. They can only narrow or reorder mosey's own lists (§4.2).
They can never add an algorithm.

The syntax is OpenSSH's [ssh: `ssh_config(5)`; checked black-box with
`ssh -G`, OpenSSH 10.6p2]:

- One value. A second word is an error.
- `-a,b`: mosey's list, less each name that `a` or `b` matches. Only this
  form takes patterns with `*` and `?`. `-` alone removes nothing.
- `+a,b`: mosey's list, then `a` and `b`.
- `^a,b`: `a` and `b`, then the rest of mosey's list.
- `a,b`: `a` and `b`, in this order.
- An empty name is skipped: `a,,b` is `a` and `b`. A list with no name,
  such as `,` or `+`, is an error. A `*` or `?` in a list that does not
  start with `-` is an error.

Then the result keeps only the names in mosey's list (§4.2), each once,
in the configured order. A name that mosey does not know is dropped, not
refused: the system file is shared with OpenSSH, which knows more names.
So `+` and `^` can only reorder.

If the result is empty, the host is refused with status 255. The message
names the directive, the value and the host: `mosey: KexAlgorithms
curve25519-sha256 for old leaves no algorithm that mosey's own SSH
accepts (mlkem768x25519-sha256)`.

The first value wins, as for every directive (§3.3). `Resolved` keeps
the value as written. `Transport.Resolve` and `Exec` build the list from
it, with `sshconfig.Algorithms` (§2.4).

**`HostKeyAlgorithms` and `PubkeyAcceptedAlgorithms`.** *Added
2026-12-05.* Before, mosey refused them. Now nix-config can set them in
the system file for OpenSSH too. They follow the rules above, with these
changes [ssh: checked black-box with `ssh -G`, OpenSSH 10.6p2]:

- Each form takes patterns with `*` and `?`, not only the `-` form. In a
  list that does not start with `-`, a pattern stands for each name of
  mosey's list that it matches, in the order of mosey's list. So
  `ecdsa-*` gives `ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,...`.
- `PubkeyAcceptedKeyTypes` is the old name of `PubkeyAcceptedAlgorithms`.
  They are one directive, and the first of the two wins.
- ssh refuses a name that it does not know (`Bad key types`). mosey does
  not, as for `KexAlgorithms`. ssh already checks the shared file, and
  ssh knows more names than mosey.

mosey's own lists:

- `HostKeyAlgorithms`: the algorithms of the table of §5.2, in its order.
  It has no certificate name, because mosey does not use
  `@cert-authority` (§5.1). So the config's certificate names, such as
  `ssh-mldsa44-ed25519-cert`, are dropped.
- `PubkeyAcceptedAlgorithms`: `ssh-mldsa44-ed25519`, `ssh-ed25519`,
  `sk-ssh-ed25519@openssh.com`, `ecdsa-sha2-nistp256`, `-nistp384`,
  `-nistp521`, `sk-ecdsa-sha2-nistp256@openssh.com`, `rsa-sha2-512`,
  `rsa-sha2-256`, each followed by its certificate name [x/crypto]. A
  certificate signs only through the agent. `ssh-rsa` (SHA-1) is not in
  the list.

A name that is not in mosey's list is dropped with no message. This
includes the `-cert` names that mosey does not use, and `ssh-rsa`. The
rule is the same as for `KexAlgorithms`: the result can be empty, and
then the host is refused with the message above.

How mosey uses the lists:

- `HostKeyAlgorithms` sets the order of the host key algorithms. §5.2
  keeps only the algorithms of keys that known_hosts lists for the host.
- `PubkeyAcceptedAlgorithms` selects the user keys and their signature
  algorithms (§4.3).

`Resolve` writes the results as `hostkeyalgorithms` and
`pubkeyacceptedalgorithms` (§2.4).

### 3.10 `ProxyJump` and `-J` (G21)

*Added 2026-12-09 (G21 (2)): mosey supports `-J` and `ProxyJump`,
faithful to OpenSSH. Until then they were refused.* What mosey does with
the jump host is `jump.md`. This section is only the config.

**The value** [ssh: `ssh_config(5)` `ProxyJump`, `ssh(1)` `-J`]:

- `none` (any case), or one or more hops separated by commas, with no
  spaces. A hop is `[user@]host[:port]` or `ssh://[user@]host[:port]`.
  The host and the user follow the rules of a destination (§3.2). An
  IPv6 host is in brackets: `[::1]:2202`.
- The hops are visited in order. The last hop connects to the
  destination.
- The host and the user may hold tokens. The port may not:
  `ProxyJump %r@j%h:%p` and `ProxyJump j:%p` are refused at read time,
  and `ProxyJump u%h@j` is taken [ssh: black-box, 2026-12-10, "Invalid
  ProxyJump"]. Each hop is expanded after the split, so a comma from a
  token does not make a second hop [ssh: black-box, 2026-12-10:
  `HostName a,b` with `ProxyJump x%h` gives "hostname contains invalid
  characters"]. The parser checks each hop before and after the
  expansion.

More black-box facts [ssh: OpenSSH 10.6p2, 2026-12-10]:

- The user is up to the last `@`: `a@b@c` is the user `a@b` at `c`.
- The port is empty (no port), a number from 1 to 65535 with an
  optional `+`, or a service name: `a:`, `a:022`, `a:+22` and `a:http`
  are taken. `a:0`, `::1` and `a:1:2` are refused.
- `ssh://` takes one trailing `/`. It takes no brackets and no `%`:
  `ssh://[::1]` and `ssh://j%h` are refused.
- `ssh -G` prints each hop but the last as written, and the last in
  normal form: `u@a:22` for `ssh://u@a:022/`, `a:80` for `a:http`,
  `a` for `[a]`. `ProxyJumpText` is every hop in this normal form.
- ssh checks the host and the user as for a destination only in `-J`
  and `-o ProxyJump`. In a file, it takes `ProxyJump a;b`. In a file, it
  also reads the value as the rest of the line, with its quotes and
  backslashes kept: `ProxyJump "a b"` is the host `"a b"`.
- ssh cuts the value at the first `#`, from any source: `-J 'a#b'`,
  `-o ProxyJump=a#b` and `ProxyJump a#b` in a file all print
  `proxyjump a`.

mosey refuses a little more than ssh, but only in a value that applies
(§3.7). In a block that does not apply, it refuses only what ssh
refuses. Where the value applies, mosey refuses:

- a host or a user that a destination may not hold (§3.2), from a file
  too;
- a quote, a backslash or a space in the value from a file;
- a `#` in the value from any source, `-J` and `-o ProxyJump` too;
- a host in brackets that holds a bracket, or that is empty (ssh takes
  `[[a]` and `[]`);
- one hop `none:`, `[none]` or `ssh://none`. ssh takes it as the host
  `none`, but prints it as `none`, which means no jump host;
- a user that starts with `ssh://`, because it prints as the other
  form.

**First wins, with `ProxyCommand`** [ssh: `ssh_config(5)`: "whichever
is specified first will prevent later instances of the other from
taking effect"]. Each directive keeps its first value, as every
directive does (§3.3). Then, from the black-box facts below:

- A `ProxyCommand` of any value, `none` too, stops a later `ProxyJump`.
- A `ProxyJump` with hops stops a later `ProxyCommand`.
- `ProxyJump none` stops only a later `ProxyJump`.

Each fact is an agreement test against `ssh -G`:

| Input | Result |
|---|---|
| config `ProxyCommand x`, then `ProxyJump j` | `proxycommand x` |
| config `ProxyJump j`, then `ProxyCommand x` | `proxyjump j` |
| `-J j`, config `ProxyCommand x` | `proxyjump j` |
| `-J a -o ProxyCommand=x` | `proxyjump a`, no proxycommand |
| `-o ProxyJump=a -o ProxyCommand=x` | `proxyjump a` |
| `-o ProxyCommand=x -J a` | error: `mosey: -J cannot be used with a ProxyCommand given before it` |
| `-J none`, config `ProxyJump j`, then `ProxyCommand x` | `proxycommand x`: `none` blocks a later `ProxyJump`, not a later `ProxyCommand` |
| `-o ProxyCommand=none`, config `ProxyJump j` | neither |
| `-J u1@a:2201,[::1]:2202 c` | `proxyjump u1@a:2201,[::1]:2202` |
| `-o ProxyCommand=none -J a` | error, as above [ssh: `Cannot specify -J with ProxyCommand`, 2026-12-10] |
| two `-J` | error: `mosey: only one -J is allowed; separate jump hosts with commas` |
| `-o ProxyJump=b -J a`, also with `-o ProxyJump=none` | error, as for two `-J` [ssh: `Only a single -J option is permitted`, 2026-12-10] |
| `-F f -J a b`, with `a` defined only in `f` | the hop `a` is resolved from `f` [ssh: black-box, 2026-12-10: a `ProxyCommand` in `f`'s `Host a` block ran for the hop]; the test compares the hop with `ssh -G -F f a` |

So `-J V` is `-o ProxyJump=V` at its place among the options, with two
more rules: only one `-J`, with no `-o ProxyJump` before it, and an
error if a `ProxyCommand` of any value, `none` too, came before it on
the command line. mosey's own `-J`
flag counts as the first ssh option (`bootstrap.md` §2).

**Each hop uses its own config** [ssh: `ssh_config(5)`: the
destination's config is "not generally applied to jump hosts"]. The
client resolves each hop as a destination of its own, with no `-o`,
`-p`, `-l` or `-i` from the command line. It reads the same files as
for the destination: `-F FILE` applies to every hop, as in OpenSSH
(table above); without `-F`, the user's and the system's files. The
hop's own `User` and `Port` give way to those in the hop's text. A
hop's own `ProxyJump` makes a longer chain, which `jump.md` §3 stops
with one line. A hop's own `ProxyCommand` is used for the SSH to that
hop.

**Tokens.** `%j` is the host of the last hop, as written: no token
expanded, the case kept, and no brackets [ssh: black-box, 2026-12-10,
from `ssh -G`, which expands `IdentityAgent`: `u@a:1,v@b:2` gives `b`,
`u@[::1]:22` gives `::1`, `j%h` gives `j%h`]. `ssh_config(5)` says "the
contents of the ProxyJump option", but ssh does not do that. `%C` is
the SHA-1 of `%l%h%p%r%j`, so a `ProxyJump` changes it, as in OpenSSH.
For `none`, `%j` is empty.

### 3.11 `IgnoreUnknown` and mosey's own keywords

mosey's own keywords start with `Mosey` [D: Dan, 2026-12-16, step 26
(2)]. OpenSSH does not know them, and refuses a file that holds one. So
the documented line for OpenSSH is this, at the top of `~/.ssh/config`:

```
IgnoreUnknown Mosey*
```

mosey reads `IgnoreUnknown` with OpenSSH's rules [ssh: `ssh_config(5)`
IgnoreUnknown; checked black-box, OpenSSH 10.6p2]:

- Its value is one comma list of patterns, as for `Match` (§3.3, §3.7).
  `!` negates a pattern. No value, or two words, is an error.
- The patterns match the keyword in any case: `mosey*` covers
  `MoseyForwardUI`.
- It covers only a keyword that OpenSSH does not know. A keyword in
  `ssh_config(5)`, such as `KnownHostsCommand`, is not unknown, so
  `IgnoreUnknown *` does not hide it, and §3.5 still refuses it. The
  list is a table in the code.
- An old name that ssh still reads is its main keyword, not an unknown
  keyword. mosey reads it as the main keyword in every rule
  [ssh: `ssh_config(5)`; checked black-box with `ssh -G -F`, OpenSSH
  10.6p2]. The old names are `PubkeyAcceptedKeyTypes`
  (`PubkeyAcceptedAlgorithms`), `HostbasedKeyTypes`
  (`HostbasedAcceptedAlgorithms`), `DSAAuthentication`
  (`PubkeyAuthentication`), `ChallengeResponseAuthentication`,
  `SkeyAuthentication` and `TISAuthentication`
  (`KbdInteractiveAuthentication`), `KeepAlive` (`TCPKeepAlive`),
  `SmartcardDevice` (`PKCS11Provider`) and `IdentityFile2`
  (`IdentityFile`). So `IgnoreUnknown *` does not hide
  `DSAAuthentication no`, and §3.5 refuses it. And
  `ChallengeResponseAuthentication no` and `SmartcardDevice none` are
  ignored, as their main keywords are (§3.5).
- It applies to the lines after it, not to the lines before it.
- The first `IgnoreUnknown` in a block that applies wins, as for every
  directive. `-o IgnoreUnknown=…` comes before every file (§3.2).
- A covered keyword is ignored. A keyword that it does not cover is
  refused where it applies (§3.5).

mosey always reads its own keywords, whatever `IgnoreUnknown` says. A
`Mosey` keyword that this build does not know is unknown: `IgnoreUnknown
Mosey*` covers it, so a later keyword does not stop an older mosey.

**`MoseyForwardUI allow | refuse`** says whether moseygui offers the UI
channel to the host (`ui.md` §3.4) [D: Dan, 2026-12-16, step 26 (2),
(3)]. The values are the family's words, as in frisket, chase and
quoin. The default is `refuse`, the safe one. `allow` is the grant, as
`ForwardAgent yes` and `ForwardX11 yes` are. There is no `ask`, as
`ForwardX11` has only yes and no: use `refuse` for a new machine until
you trust it, then `allow` [D: Dan, 2026-12-19]. `ask` is a bad value.
The value is the first that applies, as for every directive, so a
`Host` block gives each host its own. `-o MoseyForwardUI=allow` gives
the grant for one connection, as `-o ForwardX11=yes` does: the command
line comes first, so its value wins [D: Dan, 2026-12-19]. The terminal
client draws no surfaces, so it never offers `ui`, whatever the value.

---

## 4. The connection

### 4.1 Dial

- With `ProxyCommand`, §7 gives the connection.
- Else resolve `HostName` and dial each address in turn, in the order
  the resolver gives. `ConnectTimeout` applies to each address on its
  own [ssh: `ssh_config(5)`]. Go's `net.Dialer` divides one timeout
  among the addresses, so the code dials each address with its own
  `Dialer`.
- `ConnectTimeout` also bounds the version exchange and the key exchange
  [ssh: `ssh_config(5)`]. It does not bound authentication, so an agent's
  confirmation prompt has the time it needs (nix-config,
  `features/ssh/home.nix`: "It limits the TCP connect only, not a login
  or an approval"). It applies with a `ProxyCommand` too [ssh: checked
  black-box, OpenSSH 10.6p2: `ConnectTimeout=1` with `ProxyCommand sleep
  4` fails after 1 s, "Connection timed out during banner exchange"]. The
  code sets a deadline on the connection, and clears it when the
  authentication starts.

### 4.2 The SSH handshake

`ssh.NewClientConn` over the connection [x/crypto], with:

- `HostKeyCallback`: §5.
- `HostKeyAlgorithms`: §5.2.
- `KeyExchanges`, `Ciphers` and `MACs`: the lists below, or a part of
  them in another order when the config sets `KexAlgorithms`, `Ciphers`
  or `MACs` (§3.9).
- `KeyExchanges`: `mlkem768x25519-sha256` only. *Changed 2026-12-05
  (Dan: strict, post-quantum only).* It is a hybrid of ML-KEM-768 and
  X25519 [draft-ietf-sshm-mlkem-hybrid-kex]. A session that an attacker
  records now stays secret against a future quantum computer.
  - There is no classical fallback, and no setting that adds one.
    `KexAlgorithms` can only remove or reorder (§3.9).
  - Every host that Dan reaches with mosey offers it: OpenSSH 9.9 and
    later, and GitHub.
  - A server with no common method fails with status 255. The message
    names the methods of each side, with no pseudo-method such as
    `ext-info-c` or `kex-strict-c-v00@openssh.com`: `mosey: ssh: box
    port 22: no common algorithm for key exchange: the server offers
    curve25519-sha256; mosey's own SSH accepts only
    mlkem768x25519-sha256`.
  - The method answers with message 31 [x/crypto], which §6.3 needs.
    The tap of §6.3 also reads message 31 of the classical methods and
    message 33, the group exchange reply [RFC 4419 §3]. So a method can
    join this list with no change to the tap. A test checks
    `mlkem768x25519-sha256` and `diffie-hellman-group-exchange-sha256`
    against an x/crypto server.
- `Ciphers`: `aes256-gcm@openssh.com`, `chacha20-poly1305@openssh.com`,
  in this order [choice]. Both are AEAD ciphers with a 256-bit key.
  Grover's search halves the strength of a key against a quantum
  computer, so a 256-bit key keeps a wide margin. AES-GCM is first,
  because amd64 and arm64 have instructions for it [Go `crypto/aes`].
  `aes128-gcm@openssh.com` is not in the list: every OpenSSH server
  also has the two ciphers above, so it adds nothing.
- `MACs`: `hmac-sha2-512-etm@openssh.com`,
  `hmac-sha2-256-etm@openssh.com`. An AEAD cipher has its own tag, so
  no MAC is negotiated [x/crypto]. The list is set so that a weaker MAC
  is never offered.
- `ClientVersion`: the x/crypto default. It is not mosey's version, so
  the server learns nothing new.
- `User`: `Resolved.User`.
- `Auth`: §4.3.

### 4.3 Authentication

Public key only [RFC 4252 §7]. mosey's own SSH never asks for a
password. A server that wants only `password` or `keyboard-interactive`
gives `Permission denied`, with status 255. See §10, question 8.

mosey's own SSH asks for the passphrase of an encrypted key file, as ssh
does (§4.3.1) [D: Dan, 2026-12-19]. It asks only on an interactive
start, never on a reconnect (§4.3.2).

The keys, in the order ssh uses [ssh: `ssh_config(5)`,
`IdentitiesOnly`]:

1. Read each `IdentityFile` (at most 64 KiB each [choice]). A file that
   does not exist is skipped.
   - A public key (one `authorized_keys` line): use it only through the
     agent. Dan's config names `.pub` files in this way.
   - An unencrypted private key: a signer of its own.
   - An encrypted private key: its public key comes from the file, or
     from `FILE.pub` when the file does not hold it. If the agent has
     the key, the agent signs. Else the file signs, after a passphrase
     prompt (§4.3.1). With no prompt (§4.3.2), skip it and log why.
2. Ask the agent for its keys (`SSH_AGENTC_REQUEST_IDENTITIES`), if
   there is an agent. `IdentityAgent` selects it [ssh: `ssh_config(5)`
   IdentityAgent]: `none` is no agent; no value and `SSH_AUTH_SOCK` are
   the default agent (`Transport.DialAgent`); `$VAR` is the socket in
   that variable; any other value is a socket path. An agent that cannot
   be reached is no agent: the keys of the files still sign.
3. With `IdentitiesOnly yes`: only the keys of step 1, each through the
   agent if the agent has it, else from its file.
4. With `IdentitiesOnly no`: the agent's keys in the agent's order, then
   the keys of step 1 that the agent does not have.
5. Keep only the keys that can sign with an algorithm of
   `PubkeyAcceptedAlgorithms` (§3.9). The order of the keys does not
   change [ssh: `ssh_config(5)`]. A key that is dropped gets a note,
   such as `ssh-ed25519 key SHA256:...: not in
   PubkeyAcceptedAlgorithms`. The notes show only when the
   authentication fails.

The agent connection for authentication gets a session-bind with
`is_forwarding = 0` before the first signature, as ssh sends one [ssh:
`PROTOCOL.agent`]. §6.3 says how. Without it, an agent refuses keys with
destination constraints. Only the agent's keys send it. A key from a
file signs with no bind.

RSA keys sign with `rsa-sha2-512` or `rsa-sha2-256`, never `ssh-rsa`
(SHA-1). The order is the order in `PubkeyAcceptedAlgorithms`. x/crypto
uses the first one that the server's `server-sig-algs` also lists.

#### 4.3.1 The passphrase prompt

mosey does what ssh does [ssh: checked black-box, OpenSSH 10.6p2, with
a throwaway `sshd`, agent and askpass script, 2026-12-19]:

- **When.** mosey asks only after the server accepts the key's public
  key. x/crypto first asks the server if it accepts the key, and only
  then signs [x/crypto v0.60.0, `client_auth.go`]. So the key file signs
  through a lazy signer: its `Sign` asks for the passphrase. A key that
  the server refuses never causes a prompt.
- **The prompt** is `Enter passphrase for key 'FILE': `, with `FILE` as
  the config gives it.
- **Tries.** At most 3 tries. A wrong passphrase asks again.
  `NumberOfPasswordPrompts` is not read; ssh's default is 3.
- **Decline.** An empty passphrase declines the key at once.
- **The next key.** After a decline or 3 wrong passphrases, mosey goes on
  to the next key, as ssh does. x/crypto stops its `publickey` method
  when a signer fails. mosey's `ClientConfig.AuthCallback` then gives a
  new `publickey` method with the keys after the declined key, on the
  same connection [x/crypto v0.60.0: an error of a method is not fatal,
  and `AuthCallback` may return a method again]. The host key is
  already checked, and nothing about it changes. When no key is left,
  the login fails with `Permission denied`, and a note says why each
  key gave no signature.
- **One process, one unlock.** A `KeyStore` keeps each unlocked key in
  memory for the life of the process. All copies of the `Transport`
  share it. So reconnects and the three logins of an upload start use
  the key with no prompt. A declined key is also kept: the process does
  not ask for it again. Two logins at once ask once: the second waits
  for the first prompt to end.
- **No copies.** The passphrase is a `[]byte`, never a `string`. mosey
  zeroes it on every path, at once after the parse. Before the first
  prompt, mosey calls `nocore.NotDumpable` again. On Linux the client is
  already not dumpable (`nocore.Process`), so the call changes nothing
  there. On darwin it does nothing (threat-model.md §4.9).

#### 4.3.2 Who asks, and when not

- **Only an interactive start asks.** A reconnect (R3,
  `ExecRequest.Batch`) never asks. It uses a key that an earlier
  prompt unlocked, or the agent.
- **`BatchMode yes`** means no prompt, as in ssh. The sudo gate uses
  `-o BatchMode=yes` (§3.8).
- **A hand-up login** (jump.md §14.2) signs only through the agent, so it
  never asks.
- **mosey** reads the passphrase from `/dev/tty` with echo off, and puts
  the echo back after. It writes the prompt to `/dev/tty` too. ssh uses
  the controlling terminal, not stdin [ssh: checked black-box: with stdin
  from `/dev/null` and a terminal, ssh asks on the terminal].
- **A signal at the prompt** puts the echo back first, as
  readpassphrase(3) does for OpenSSH. On Unix, mosey catches SIGHUP,
  SIGINT, SIGQUIT and SIGTERM while the prompt is open, puts the echo
  back, and sends the signal again. So Ctrl+C ends mosey with the echo
  on. A stop signal (SIGTSTP, SIGTTIN, SIGTTOU) puts the echo back and
  stops mosey. When mosey continues, the echo goes off and the prompt
  comes again. mosey stops with SIGSTOP, because Go's own handler of a
  stop signal does not stop the process [D: Claude, 2026-12-26].
- **moseygui** asks on its terminal when its stdin is one, as for the
  copy question (ui.md §7.4). Else it shows a local surface (ui.md
  §7.5). With `SSH_ASKPASS_REQUIRE` `prefer` or `force`, it uses the
  askpass program instead (§4.3.4) [D: Claude, 2026-12-19: PLAN D17,
  "zenity-compatible prompts"].
- With no terminal, no surface and no askpass program, there is no
  prompt. The key gets a note, and mosey goes on to the next key.

#### 4.3.3 `AddKeysToAgent`

mosey takes ssh's grammar and default [ssh: `ssh_config(5)`; checked
black-box with `ssh -G -F`, OpenSSH 10.6p2]:

| value | means |
|---|---|
| `no`, `false`, or not set | add no key |
| `yes`, `true` | add the key with no lifetime |
| `ask` | ask first; then as `yes` |
| `confirm` | add the key; the agent confirms each use |
| `confirm TIME` | as `confirm`, with a lifetime |
| `TIME` | add the key with a lifetime |

- `TIME` is ssh's time format, as for `ConnectTimeout` (§3.3), from 0
  to 2147483647 seconds. `0` is no lifetime: `0` is `yes`, and
  `confirm 0` is `confirm`. The words are in any case. `yes TIME`,
  `ask TIME`, `none`, `off` and a third word are errors, as in ssh.
- **Which keys.** A key from a file that signed in this login, encrypted
  or not. ssh also adds an unencrypted key [ssh: checked black-box]. A
  key that the server refused is not added. A key that the agent already
  has signs through the agent, so it is not added again.
- **Which agent.** The agent that `IdentityAgent` selects (§4.3, step
  2). With no agent, mosey adds nothing and says nothing, as ssh does
  [ssh: checked black-box].
- **The comment** is the comment of `FILE.pub` when it has one, else
  the file's path [D: Claude, 2026-12-19: x/crypto does not give the
  comment inside a private key file; ssh uses that comment].
- **`ask`** asks `Add key FILE (COMMENT) to agent?`, as ssh's askpass
  prompt [ssh: checked black-box]. On the terminal and in moseygui it is
  a yes/no question with no as the default: the terminal shows `[y/N]`,
  and only `y` or `yes` agrees [D: Dan, 2026-12-19]. The surface's
  primary button is No, and Enter answers No. Through an askpass
  program, mosey sets `SSH_ASKPASS_PROMPT=confirm`. An exit status of 0
  with an empty answer or `yes` (any case) agrees, as with ssh [ssh:
  checked black-box: `y`, `no` and a non-zero exit do not]. A batch
  login never asks, so it adds nothing for `ask`. A no is kept for the
  process: mosey does not ask again for that key.
- **A failed add** writes one line, `mosey: ssh: adding FILE to the
  agent: ERROR`, and the login goes on.
- Each key is added at most once in the life of the process.

#### 4.3.4 `SSH_ASKPASS`

mosey uses ssh's rules [ssh: `ssh(1)`, `ssh-add(1)`; checked
black-box, OpenSSH 10.6p2]:

- `SSH_ASKPASS` names the program. mosey runs it with the prompt as its
  only argument, and with no shell. It reads one line of stdout, at most
  `MaxSecret` bytes (ui.md §15), without the line end. It zeroes the
  buffer after the parse. A program that exits non-zero gives no
  passphrase.
- `SSH_ASKPASS_REQUIRE`:
  - `force`: use the program, also with a terminal.
  - `never`: never use the program.
  - `prefer`: use the program before the terminal, when `DISPLAY` or
    `WAYLAND_DISPLAY` is set.
  - not set, or another value: use the program only when there is no
    terminal and `DISPLAY` or `WAYLAND_DISPLAY` is set.
- A variable that is set to the empty string counts as not set.
- With `SSH_ASKPASS` not set, ssh runs a path that its build chose.
  mosey runs no program then [D: Claude, 2026-12-19: a static binary has
  no install path, and a search of `PATH` could run a program that the
  user did not name].
- The `ask` question of §4.3.3 sets `SSH_ASKPASS_PROMPT=confirm`. The
  passphrase prompt does not set it.
- Only `cmd/*/main.go` reads these variables. `app` parses them once
  into `userenv.Askpass`.

### 4.4 The session

One session channel [RFC 4254 §6.1]. No pty, no environment variables,
no X11 and no port forwarding. These are the rules of
`bootstrap.md` §4.1. Then, in order:

1. `auth-agent-req@openssh.com` if `ExecRequest.ForwardAgent` and the
   bind is verified (§6.3, §6.4).
2. `exec` with `ExecRequest.Remote` [RFC 4254 §6.5]. sshd runs it with
   the user's login shell, as with OpenSSH's ssh.
3. Copy `stdin` to the channel. At its end, send EOF [RFC 4254 §5.3].
   Copy the channel to `stdout` and its extended data to `stderr`.

### 4.5 Exit status

ssh exits with the remote command's status, or 255 if ssh had an error
[ssh: `ssh(1)`]. `Cmd.Wait` returns the same numbers:

| What happened | `ExitCode()` |
|---|---|
| `exit-status` N [RFC 4254 §6.10] | N |
| dial, proxy, host key, key exchange or auth failed | 255 |
| `exit-signal`, or the channel closed with no status | 255 [choice: the client then says "ssh failed"] |
| `Signal` or the context ended it | -1, as a killed process |

On a 255 of its own, `Cmd` writes one line to `stderr` before `Wait`
returns, in ssh's style: `mosey: ssh: connect to dan-desktop port 22:
connection refused`. The client then shows it as it shows ssh's stderr
(`bootstrap.md` §6.5).

`Start` returns at once. The dial and the handshake run in a goroutine.
So `Start` does not block the caller, and every failure arrives through
`Wait`, as it does from a process.

---

## 5. Host keys

`known_hosts`, the host key and everything from the server are attacker
input [§5].

### 5.1 The check

- The files: `UserKnownHostsFile` then `GlobalKnownHostsFile`, as
  resolved (§3.2). A file that does not exist is skipped. Each file is at
  most 16 MiB [choice]. A larger file is an error.
- The check is `knownhosts.New` with the files that exist [x/crypto]. It
  takes hashed hosts, `[host]:port`, `@revoked` and several keys for each
  host [§5]. It skips a line it cannot parse [x/crypto].
- The name is `HostName`, with `[host]:port` when the port is not 22, as
  `agent.Pin` looks it up. With `HostKeyAlias`, the name is the alias,
  with no port, as the client's pin looks it up (`agent.md` §2.3). An
  alias `none` is no alias, as the client takes it.
- `internal/agent/pin.go` and the host-key check share one function that
  builds the callback [§5].
- `@cert-authority` is not used. A host known only through a CA has no
  plain key, so it is unknown (§5.3). This is the same as `agent.Pin`
  (`bootstrap.md` §14).
- knownhosts accepts a `@cert-authority` key that the server shows as a
  plain host key [x/crypto]. So `agent.KnownHosts` finds every key on a
  `@cert-authority` line, and refuses such a key as unknown.

### 5.2 `HostKeyAlgorithms` from `known_hosts`

The client sets `HostKeyAlgorithms` before it dials. Otherwise a server
that prefers another key type fails as a mismatch [§5].

1. Ask the known_hosts callback about the host with a new random Ed25519
   key. It is not in any file, so the callback returns a
   `*knownhosts.KeyError`. Its `Want` lists every key the files have for
   the host, `@cert-authority` keys too [x/crypto]. `Want` can also hold
   a key that is `@revoked` [x/crypto]. Each key in `Want` is checked
   again with the callback of §5.1. A key whose check fails gives no
   type. So a `@cert-authority` key and a revoked key cannot add a type.
2. If no key gives a type, the host is unknown: stop before the dial (§5.3).
3. Map each key type to the signature algorithms for it:

   | Key type | Algorithms |
   |---|---|
   | `ssh-mldsa44-ed25519` | the same name |
   | `ssh-ed25519` | `ssh-ed25519` |
   | `ecdsa-sha2-nistp256` (384, 521) | the same name |
   | `sk-ssh-ed25519@openssh.com` | the same name |
   | `sk-ecdsa-sha2-nistp256@openssh.com` | the same name |

   A type that is not in the table gives no algorithm.
   - `ssh-mldsa44-ed25519` is a composite of ML-DSA-44 and Ed25519
     [draft-ietf-sshm-composite-sigs-01; x/crypto v0.60.0; OpenSSH
     10.6]. It is first, so a host that known_hosts lists with it signs
     with it. *Added 2026-12-05.*
   - `ssh-rsa` is not in the table. *Changed 2026-12-05 (Dan: strict).*
     No host that Dan reaches with mosey has only an RSA key. The one
     RSA host, the modem, is refused anyway (§3.8).
   - No certificate algorithm is in the table, also not
     `ssh-mldsa44-ed25519-cert`. A host certificate needs
     `@cert-authority`, which mosey does not use (§5.1).
4. Keep only the algorithms that are in `HostKeyAlgorithms` (§3.9), in
   the order of `HostKeyAlgorithms`. With no `HostKeyAlgorithms`, the
   order is the order of the table. There are no duplicates.
5. If the list is empty, the host is unknown. When known_hosts lists keys for
   the host but no key type is in the table, the message says so:
   `mosey: ssh: no usable host key for box: known_hosts lists only
   ssh-rsa, which mosey's own SSH does not accept`. When
   `HostKeyAlgorithms` removes every type, the message names it:
   `... known_hosts lists only ssh-ed25519, and HostKeyAlgorithms allows
   only ecdsa-sha2-nistp256`.

So with `HostKeyAlgorithms ssh-mldsa44-ed25519,ssh-ed25519,...` and a
known_hosts that pins both keys of a host, the server signs with the
ML-DSA key. The callback of §5.1 then checks that key against its pin.
The Ed25519 pin is not used for that connection.

The fuzz target of §9 checks that every algorithm in the list comes from
a key that the files list for that host.

### 5.3 No prompt

- An unknown host is a hard failure, with no prompt [§5]. The message
  names the host and the files read: `mosey: no known host key for
  dan-desktop in /etc/ssh/ssh_known_hosts`.
- A key that is not the listed key, or a revoked key, is a hard failure.
- mosey never writes `known_hosts`.
- `StrictHostKeyChecking` does not change this. `no`, `accept-new` and
  `ask` all act as `yes`. This is stricter than ssh, on purpose: §5 says
  "no prompt to accept a new key", and Dan's config sets `yes` for every
  pinned host. See §10, question 4.

---

## 6. Agent forwarding and the session-bind (D25)

### 6.1 Which agent

`AgentSocket` over the `Resolved` of §2.4 decides (`bootstrap.md` §5). The
agent is the one that `IdentityAgent` selects (§4.3), else
`SSH_AUTH_SOCK`, from the environment that the client's `main` reads.
`sshclient` takes the agent as a dial function that returns an agent
connection. So a later Android build can give an in-process agent (plan
§4, item 2) with no change here.

### 6.2 The problem

D25 says: agent forwarding replays the session-bind of the bootstrap's
SSH connection. With no trustworthy bind, the agent is off. There is no
system ssh to send a bind, so mosey's own SSH must make it (D25 as
amended on 2026-12-02). The bind is [ssh: `PROTOCOL.agent`; `agent.md`
§2.1]:

```
string hostkey ‖ string session-id ‖ string signature ‖ bool is_forwarding
```

The signature is the server's signature, with its host key, over the
exchange hash H of the first key exchange. H is the session identifier
[RFC 4253 §7.2, §8]. The agent verifies the signature, so mosey cannot
make it. Only the server's own signature works.

What x/crypto v0.59.0 gives [x/crypto]:

| Part | Exposed? | Where |
|---|---|---|
| host key | yes | `HostKeyCallback(hostname, remote, key)` |
| session identifier | yes | `ConnMetadata.SessionID()`, after `NewClientConn` returns |
| signature over H | **no** | `kexResult.Signature`, an unexported field; `verifyHostKeySignature` in `client.go` reads it and drops it |

There is no hook, no callback and no field that carries the signature.
`grep session-bind` in x/crypto finds nothing.

### 6.3 The options

**(a) Read the signature from the wire, then verify it.** Chosen by Dan
on 2026-12-02 ("okay go A on the SSH option"), and built.

The first key exchange is not encrypted: until each side sends
`SSH_MSG_NEWKEYS` (21), the packets are plain [RFC 4253 §6, §7.3]. The
server's reply to the key exchange (message 31 for every method of §4.2)
holds `string K_S` (the host key), `string Q_S` or `mpint f`, and
`string signature of H` [RFC 4253 §8, RFC 5656 §4]. A small reader, the
**tap**, wraps the connection below x/crypto. It reads a copy of what the
server sends:

1. Skip lines until the one that starts `SSH-` [RFC 4253 §4.2]. Skip at
   most 64 KiB in all [choice].
2. Read binary packets: `uint32 packet_length`, `byte padding_length`,
   the payload, the padding [RFC 4253 §6]. `packet_length` is at least 6
   (the padding length, 4 bytes of padding and a message number) and at
   most 35000 [RFC 4253 §6, §6.1]. `padding_length` must be at least 4,
   and less than `packet_length` minus 1, so the payload has its message
   number [RFC 4253 §6]. The tap holds at most one packet.
3. For a payload of type 31, or 33 (the group exchange reply [RFC 4419
   §3]): read three strings with nothing after them. Keep the first and
   the third as a candidate. Keep at most 4 candidates [choice]. The
   group exchange's own message 31 is two mpints, not three strings, so
   it gives no candidate.
4. At message 21 from the server, stop for ever. The bytes after it are
   encrypted. A candidate counts only when this message has come.

The tap never changes a byte and never returns an error to x/crypto. A
malformed packet only stops the tap, with no candidate. Then there is no
bind, so the agent is off. The connection itself does not change:
x/crypto reads and checks the same bytes on its own.

After `NewClientConn` returns, a candidate is the bind's signature only
if both are true:

- its `K_S` is byte for byte the host key that `HostKeyCallback` saw and
  that known_hosts accepted;
- the host key verifies the signature over `SessionID()`.

That is the same check that `agent.ParseBind` makes. x/crypto has
already verified a signature by this key over H, so a candidate that
passes is the server's signature over H. The client then:

1. builds the frame with `is_forwarding = 1`;
2. reads it back with `agent.ParseBind` as a self-check;
3. pins the key with `agent.Pin` (`bootstrap.md` §8 step 5).

The `Forwarder` and the replay are as `agent.md` §3 says.

The bind with `is_forwarding = 0` for authentication (§4.3) needs the
session identifier before `NewClientConn` returns. The data that a
public-key signature covers starts with `string session identifier`
[RFC 4252 §7]. So the signer wrapper reads it from the data that
x/crypto asks it to sign. It verifies a candidate against it as above,
and sends the bind on the agent connection before the first signature.
With no verified candidate, it sends no bind, and the agent decides.

- **Trust:** the bind comes from our own connection to a host whose key
  known_hosts accepts. No server code touches it, so there are no frames
  from the server to defend against.
- **Cost:** about 150 lines and a fuzz target (§9). It depends on the SSH
  wire format, which is an RFC, not on x/crypto's internals. A new key
  exchange method with another reply message must be added to the list
  of §4.2 and to the tap. The list is ours, so x/crypto cannot add one
  without us.
- **Decision rule:** it needs no fork, no new dependency, and no change
  of D25's rule. It needed a change of D25's words, which Dan made on
  2026-12-02 (PLAN D25, amended).
- **No candidate:** when there is no verified candidate, mosey's own SSH
  does not send `auth-agent-req@openssh.com`, and `SessionBind` says why.
  The client says it once, and the agent is off (D25).

The other options, as weighed on 2026-12-02:

| Option | What it is | Why not |
|---|---|---|
| **(b)** A fork of x/crypto | `kexResult.Signature` kept in the connection, and a method on `ssh.Client` that returns it. `go.mod` uses it with `replace`. The change is small (about 20 lines). | mosey then maintains a fork of a security library. Each x/crypto release, and each security fix, needs a rebase. The `replace` applies to every package in the module, so all of mosey uses the fork. |
| **(c)** A change upstream in x/crypto | A Go proposal to expose the signature, or the parts of a session-bind. | The proposal process can take months, and it can be refused. Until then, mosey needs (a), (b) or (e). It is worth doing next to (a) or (b): if it lands, the tap of (a) goes. |
| **(d)** Forward with no bind, as `ssh -A` did before OpenSSH 8.9 | | It weakens D25. The agent cannot tell this connection from a local one. Keys with destination constraints stop working or, with an agent that does not check, lose their protection. D25 says: no trustworthy bind, no agent. **Not acceptable.** It is listed only to be complete. |
| **(e)** The agent off on mosey's own SSH | | It keeps D25. But Android and Windows get no agent forwarding until (a), (b) or (c) lands. |

**Decision:** (a), chosen by Dan on 2026-12-02. (c) stays worth doing:
if x/crypto exposes the signature, the tap goes.

### 6.4 The agent on the bootstrap's own SSH connection

- When the agent is on and the bind is verified (§6.3), `Exec` sends
  `auth-agent-req@openssh.com` with want-reply [ssh:
  draft-miller-ssh-agent], before the `exec` request. A refusal means
  the server has `AllowAgentForwarding no`. Then the agent is off, as
  with `ssh -A` (`agent.md` §1), and `SessionBind` gives
  `sshclient.ErrAgentRefused`.
- The client refuses every `auth-agent@openssh.com` channel that the
  server opens on this connection. It registers no handler for the
  type, so x/crypto refuses it with `SSH_OPEN_UNKNOWN_CHANNEL_TYPE`
  [RFC 4254 §5.1]. The bootstrap connection is short, and mosey's own
  agent channel does the forwarding (`agent.md` §3). A program on the
  far side that connects to sshd's `SSH_AUTH_SOCK` during the bootstrap
  gets its connection closed.
- A launcher from before 2026-12-03 still opens the forwarded agent once,
  for its agent trigger. The trigger fails, and the launcher ignores the
  failure.

*Until 2026-12-03 the system ssh path ran ssh with `ForwardAgent` set to
a capture socket, and the launcher's trigger made ssh send its bind. The
trigger and the client's stub that answered it are removed (Dan:
"remove").*

### 6.5 How the client gets the bind

The `Cmd` of mosey's own SSH has one more method. The client finds it
with a type assertion:

```go
// SessionBind is the bind of this connection with is_forwarding = 1,
// verified (§6.3), or an error that says why there is none.
SessionBind() (agent.Bind, error)
```

With no verified candidate, the error wraps `sshclient.ErrNoSessionBind`.
After a refusal it wraps `sshclient.ErrAgentRefused`. If the run ends
before the agent request has its reply, the error wraps
`bootstrap.ErrNoAgentAnswer`. The run's own failure then says what went
wrong, and the client says nothing about the agent.

`SessionBind` waits until the agent request has its reply, or the run
ends. The client calls it before it writes the line (`finishAgent`).
The reply comes before the `exec` request, so the line waits at most
until then. Then the client pins the key and sets up the `Forwarder`
(`pinAndForward`). The line has `!agent=yes` only when the `Forwarder`
exists (`bootstrap.md` §8). `Pid` is not needed.

---

## 7. `ProxyCommand`

On a desktop [§5]:

- Run `/bin/sh -c 'exec COMMAND'`, as ssh does with the user's shell
  [ssh: `ssh_config(5)`: ssh runs it with `exec` so that no shell stays].
  `COMMAND` is the expanded value (§3.3). The plan says `sh -c`.
  `/bin/sh` is the same on Linux and macOS, and does not depend on the
  user's `$SHELL`.
- Its stdin and stdout are the connection. A small `net.Conn` wraps the
  two pipes. Its `RemoteAddr` is `0.0.0.0:PORT`, with the resolved port.
  x/crypto's known_hosts check calls `net.SplitHostPort` on the remote
  address every time, also when it is given a host name, and fails if
  the address does not parse [x/crypto v0.59.0: checked by a test]. The
  host-key callback is always given the name `[HostName]:Port`, so it
  matches by that name, never by this address alone. This is how
  `agent.Pin` calls it. Do not skip or weaken the callback for a
  `ProxyCommand` connection. Messages name the command, not this
  address.
- Its stderr goes to the `Cmd`'s stderr, through the client's filter
  (`bootstrap.md` §6.5). So the wake-on-LAN message "dan-desktop is not
  answering; waking it through the gateway" reaches the user, as with
  ssh.
- The environment is the client's. With `ExecRequest.Batch` (R3's
  reconnect), the proxy runs in a new session (`Setsid`), with
  `SSH_ASKPASS_REQUIRE=never`, as OpenSSH's ssh runs it
  (`bootstrap.md` §9.2.2). So nothing it starts can open `/dev/tty`.
- When the connection ends, close both pipes, send SIGTERM, and wait for
  the process. After 1 s [choice], send SIGKILL.
- `ProxyCommand none` is no proxy.

Android 10 and later have `/bin/sh`: `/bin` is a link to `/system/bin`
[M: dan-phone, Termux, 2026-12-06]. So Android uses the same code as
Linux and macOS. The command finds Termux's programs through the
client's `$PATH`. Do not use `/usr/bin/env` in a command for mosey on
Android. It works in a Termux shell only because Termux's
`libtermux-exec.so` rewrites the path when a program starts. mosey is
static and does not load that library [M: dan-phone].

On Windows, `proxy_other.go` returns `errors.ErrUnsupported`, and the
message says that `ProxyCommand` does not work on this platform yet.

---

## 8. The user's ssh options on mosey's own SSH

`bootstrap.SplitSSHOptions` gives the options in normal form
(`bootstrap.md` §2.1). mosey's own SSH takes:

| Option | Meaning |
|---|---|
| `-o KEYWORD=VALUE` | a line of config, before every file (§3.2). The keyword must be in §3.1, or the ignored class of §3.5 |
| `-p PORT` | `Port` |
| `-l USER` | `User` |
| `-i FILE` | an `IdentityFile`, before those of the files |
| `-F FILE` | the config file, in place of `~/.ssh/config` and the system file |
| `-A`, `-a` | agent forwarding on or off (`bootstrap.md` §5) |
| `-J HOPS` | `ProxyJump`, with the rules of §3.10 |

Every other option is a usage error. `bootstrap.ParseSSHOptions` refuses
it when the command line is read, before any connection:
`mosey: ssh option -L is not supported by mosey's own SSH`. A later step
can add an option when it is needed.

*Changed 2026-12-03:* until then the parser passed on `-4 -6 -C -K -k -q
-v -x -B -b -c -E -I -J -m -P` for the system ssh.

---

## 9. Tests

Test names say what is true. No test sleeps or uses wall-clock time to
force an order. No test reads `~/.ssh`, `/etc/ssh/ssh_config`, the real
known_hosts or the real agent: `Env` and `-F` replace all of them, and
`HOME` is `t.TempDir()`.

**`sshconfig`, unit tests:**

- First match wins.
- `Host` with several patterns and `!`.
- `%h` in `HostName`. `%h %p %r %%` in `ProxyCommand`. An unknown token
  is an error.
- `Include` with a glob, a relative path, a `Host` inside the included
  file, a loop, and the depth bound.
- An unsupported directive in a block that applies is an error. In a
  block that does not apply, it is not.
- Each `Match` rule of §3.7, as a table. A criterion that mosey cannot
  test is an error only where the block may apply.
- The server's system config: its `Match` block applies to root to
  `github.com` only. The modem block stops the modem only.
- Dan's nix-config shape as a fixture: `dan-blade dan-desktop` with
  `HostName %h.lan`, `.pub` identity files, `UserKnownHostsFile none`,
  and a `ProxyCommand` with `%h %p`.

**`sshconfig`, agreement with ssh.** Where `ssh` exists, a table test
runs `ssh -F FILE -G HOST` (`-F` makes ssh skip the system file). It
compares `hostname`, `port`, `user`, `identityfile`,
`userknownhostsfile`, `globalknownhostsfile`, `proxycommand`,
`forwardagent`, `identityagent` and `hostkeyalias` with ours.

- Its fixtures include `Match` criteria, the second pass, and every path
  token but `%d`. The fixtures use absolute paths only, because ssh
  expands `~` from the password database, not from `HOME`.
- The agreement tests read the release from `ssh -V`. They skip cleanly
  when there is no `ssh`, when it is not OpenSSH, or when it is older
  than OpenSSH 10.6, the release this spec documents. An older ssh is not
  a fault, but mosey does not follow it.
- A newer ssh that disagrees fails the test. This spec must then record
  the change.
- A second test gives each printable ASCII character in the host, the
  user, `-l` and `-o User`. It checks that mosey refuses exactly what ssh
  refuses (§3.2).

**Fuzz targets** (each one runs for some minutes before it lands; the
commit message has the duration and the exec count):

| Target | Input | Invariant |
|---|---|---|
| `FuzzParse` (sshconfig) | a config file and a destination | no panic; an accepted file, printed back in normal form and parsed again, gives the same `Resolved`; an accepted host holds no shell character (§3.2) |
| `FuzzBlockThatCannotApply` (sshconfig) | a config, a block under a header that cannot apply, and a destination | the block changes neither the result nor the error; or the error names a line of the block, and the block alone is refused too (§3.7) |
| `FuzzMatch` (sshconfig) | a pattern and a host | agrees with a reference matcher built on `regexp` |
| `FuzzExpand` (sshconfig) | a value with tokens | an error, or a result with no `%` sequence left but the `%` of `%%` |
| `FuzzExpandVars` (sshconfig) | a value with tokens and `${VAR}` | the same errors and result as a second, regexp-based expander |
| `FuzzProxyJump` (sshconfig) | a `ProxyJump` value | refused, or the hops print in normal form, and the normal form reads back as the same hops and prints the same; each hop is a destination with the same user, host and port; `-J` with the value gives the same text, or an error (§3.10) |
| `FuzzIgnoreUnknown` (sshconfig) | a config, a keyword and its value, and a destination | under `IgnoreUnknown *`, a line of a keyword that neither OpenSSH nor mosey knows changes neither the result nor the error, after it; with no `IgnoreUnknown`, the same line at the top is refused (§3.11) |
| `FuzzSplit` (sshconfig) | the arguments of a line | each argument, quoted and split again, gives the same arguments |
| `FuzzPin` (agent) | a known_hosts file | a key is pinned only when a line that is not `@cert-authority` holds it |
| `FuzzKexTap` (sshclient) | bytes from a server, read in chunks of any size | no panic; the bytes passed on equal the bytes read; the candidates are exactly those of a reference reader that reads the whole stream at once, so every candidate comes from a packet of type 31 or 33 before the server's message 21; the tap holds at most one packet and 4 candidates |
| `FuzzHostKeyAlgorithms` (sshclient) | a known_hosts file | every algorithm comes from a plain key that the file lists for the host; an empty result is "unknown host" |

**`sshclient`, in process.** An x/crypto server on a loopback TCP
connection (a `net.Pipe` has no buffer for the two version lines):

- Built: the tap's verified signature equals the one the server made,
  for each key exchange method of §4.2, for group exchange, and for an
  RSA host key. Ed25519 and RSA PKCS #1 v1.5 signatures are
  deterministic [RFC 8032, RFC 8017], so the test signs the session
  identifier with the server's key and compares. An
  `ssh-mldsa44-ed25519` signature is not deterministic [FIPS 204 §3.4],
  so for that host key the test verifies the tap's signature with the
  key.
- Built: the connection negotiates `mlkem768x25519-sha256` and
  `aes256-gcm@openssh.com`. A server with only classical key exchange
  is refused with the message of §4.2.
- Built: a server with an Ed25519 key and an `ssh-mldsa44-ed25519` key,
  both in known_hosts, signs with the composite. A host that
  known_hosts lists only with an RSA key fails before the dial.
- Built: an `ssh-mldsa44-ed25519` user key logs in from an
  `IdentityFile` and through the agent.
- Built: a host key that known_hosts does not list fails before
  authentication.
- Built, with a plain stream fed to the tap: a tampered signature,
  another accepted host key, another key in the reply, no reply, a reply
  after NEWKEYS, no NEWKEYS, a byte after the reply, a bad padding
  length, a packet over 35000 bytes or under 6, and no version line in
  64 KiB each give no signature. The same stream in reads of 1 byte, 7
  bytes and 1 MiB gives the same signature.
- Built: `Cmd` makes the bind; the login's agent gets the same bind with
  `is_forwarding = 0`; the agent request comes before `exec`; an agent
  channel that the server opens is refused. A server that
  refuses the agent gives `ErrAgentRefused`. When the tap reads no reply
  it trusts (here: more lines before the version than it reads, which
  x/crypto takes), no agent request is sent.

**End to end** (`internal/e2e`). A throwaway unprivileged `sshd` on
127.0.0.1, with throwaway host and user keys and a throwaway agent, all
under `t.TempDir()`, as the existing e2e tests do. It skips cleanly when
`sshd` is absent.

The tests of the connection are in `sshclient` (`sshd_test.go`). They
run `sshd -i` through a `ProxyCommand`, so there is no port and no wait
for a listener. The agent is an in-process keyring that records each
session-bind. Built: the agent gets the bind with the sshd's host key
and the session identifier of `SessionBind`, and `ssh-add -l` on the far
side gets no answer. Built: an sshd with `AllowAgentForwarding no`
gives `ErrAgentRefused` and no `SSH_AUTH_SOCK`. Built, when
`ssh-keygen` can make an `ssh-mldsa44-ed25519` key (OpenSSH 10.6 and
later), else skipped: an sshd known only by its `ssh-mldsa44-ed25519`
host key connects. A user key of that type from an OpenSSH key file logs
in, and the sshd logs it as `MLDSA44-ED25519`. Through the agent, the
same user key logs in, and the bind carries the composite host key
[M: OpenSSH 10.6p2, 2026-12-05]. Built: an sshd known only by its RSA
key is refused. Built, with ML-DSA keys: known_hosts pins the Ed25519
and the ML-DSA host key. With nix-config's `HostKeyAlgorithms` list, the
sshd logs `kex: host key algorithm: ssh-mldsa44-ed25519`. With
`ssh-ed25519` first, or `^ssh-ed25519`, or `-ssh-mldsa44-*`, it logs
`ssh-ed25519`. A wrong ML-DSA pin fails, also when the Ed25519 pin is
right. A wrong Ed25519 pin fails only when `ssh-ed25519` comes first.
Built, with ML-DSA keys: two key files, Ed25519 first. With
`PubkeyAcceptedAlgorithms ssh-mldsa44-ed25519` or `-ssh-ed25519`, the
sshd sees no Ed25519 key, and the ML-DSA key logs in. With a list that
has neither type, no key is offered. macOS's sshd cannot
open a session when it does not run as root: it logs "Could not create
new audit session" and closes the connection [M: dan-mac, macOS 15.7].
OpenSSH's own ssh fails the same way. A test skips when the sshd log
shows this line.

Since 2026-12-03 every `mosey` end-to-end test runs on mosey's own SSH.
The tests in `internal/e2e/ownssh_test.go` also give the client an empty
`PATH`, a throwaway `HOME`, and an `SSH_AUTH_SOCK` with no socket. So no
system ssh, `~/.ssh` or real agent of the user can take part. Every
throwaway sshd gives the far side the test's whole environment
(`internal/testkit/sshdtest`): NixOS's `/etc/set-environment` marked as read,
the test's `PATH`, and a shell that reads no profile. So a host that
exports its own `SSH_AUTH_SOCK` or `PATH` in every shell gives the same
results.

- Built: `mosey` with `-remote` starts a session, the far
  shell answers, `-list` lists it, and `exit` ends the client with 0.
- Built: with no mosey on the far host, the probe answers, the client
  asks, the upload copies the client, and the session runs. A second
  client's probe finds the copy. `-list` finds it too.
- Built: when the sshd refuses the agent, the client says once that the
  agent is not forwarded, also over the probe and the upload.
- Built: an unknown host fails with no prompt and no TCP connection.
- In `sshclient` only: a changed host key fails.
- A server with an Ed25519 key and an ECDSA key, where known_hosts
  lists only the ECDSA key, connects (§5.2).
- `ProxyCommand` that runs the test binary as a relay to sshd's port (no
  `nc` needed) connects, and its stderr reaches the client's stderr.
- Built (`agent_ssh_test.go`): with the agent on, a real throwaway
  `ssh-agent` accepts the replayed bind. The far shell's `ssh-add -l`
  lists its key. A key added with a destination constraint for the
  throwaway host and a hop signs for that hop over the forwarded agent,
  and not for a hop elsewhere.

---

## 10. Questions for Dan

1. **The session-bind (§6.3).** x/crypto does not expose the server's
   signature over H. Options: (a) read it from the plain first key
   exchange and verify it; (b) a fork of x/crypto; (c) a change
   upstream; (d) no bind, which D25 forbids; (e) agent off on the Go
   path. **Answered 2026-12-02: (a)** ("okay go A on the SSH option").
   D25 is amended to "the bind of the bootstrap's SSH connection,
   captured from the system ssh or made by mosey's own SSH from a
   host-key signature it verified". Built (§6.3 to §6.5).
2. **Two directives more than §5 lists:** `GlobalKnownHostsFile` (NixOS
   names the system known hosts with it) and `Port`. **Answered
   2026-12-02: yes**, by Dan's rule that the Go path supports what maps
   to a feature mosey has, above all what his config uses (§3.8).
3. *Superseded 2026-12-03: mosey's own SSH is the only SSH (D6, amended),
   and `app.Options.OwnSSH`, `MOSEY_SSH` and `programs.mosey.ownSSH` are
   removed.* **How Dan turns on the Go path on a desktop** to try it in
   daily use.
   This document adds only `app.Options.OwnSSH`, for builds and tests.
   An environment variable (for example `MOSEY_SSH=go`) is not a CLI
   flag, but it is a user setting. Is one wanted? **Answered
   2026-12-02: yes, to try it day to day.** `MOSEY_SSH=own` selects the
   Go path in `mosey` and moseygui. No value keeps the build's choice.
   Any other value stops the client with one line. The NixOS option
   `programs.mosey.ownSSH` sets it for every login session.
4. **`StrictHostKeyChecking no` and `accept-new`** act as `yes` on the
   Go path (§5.3), which is stricter than ssh. **Answered 2026-12-02:
   keep it strict.** Dan: a future startup screen will add machines and
   list their sessions. That screen is the deliberate way to accept a
   new host key (plan §3.7).
5. **Encrypted key files with no copy in the agent.** **Answered
   2026-12-19 (Dan): mosey asks for the passphrase, as ssh does**
   (§4.3.1 to §4.3.4).
6. **The modem (§3.8).** Its block asks for `ssh-rsa` with SHA-1, and it
   logs in with a password. The Go path has neither, so the block stops
   the modem only. To support it needs a password prompt and SHA-1 host
   keys for one host. **Answered 2026-12-02: leave it.** The modem runs
   locked-down firmware, not Linux, so it can never run a mosey server
   on either path.
7. **`Match tagged`** could be tested: mosey refuses `Tag` where it
   applies and has no `-P`, so the tag is always empty. It is refused
   now, as asked. **Answered 2026-12-02: keep it refused for now.** Dan
   finds tags a useful way to make configs smaller. `Tag`, `-P` and
   `Match tagged` are in the plan's deferred list (§3.7).
8. **Password login** stays unsupported [D: Dan, 2026-12-19]. It is a
   possible later fallback, for a host with no key. PLAN D20 holds with
   it too: the UDP session key does not depend on the SSH login method,
   because the bootstrap makes a new X-Wing key for each session.
