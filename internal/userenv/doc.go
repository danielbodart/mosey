// Package userenv is the process environment and the host facts, read
// once by main and parsed here into small typed values that several
// packages share.
//
// main is the only code that reads the environment (os.Environ) or the
// arguments (Dan, 2026-12-03). It gives the raw list to app.Main, which
// makes an Environ of it with New and parses each concern once: the
// directories (Dirs), the login user and shell (Login), the agent socket
// (Agent) and the command search path (SearchPath). Each package below
// app takes the typed value it needs as a parameter or a struct field,
// never a getenv function, so a fallback is applied once and a test
// builds the value it wants instead of setting the environment.
//
// The same rule applies to host facts. A host fact is a fact about this
// machine or this process that changes what mosey does. Without the
// rule, a test gets it from the machine it runs on. The host facts are
// the host name, the working directory, the program's own file, the user
// id and the user database's name. main reads each one once into a Host
// and gives it to app.Main. app gives each package only the facts that
// it needs. A check of a peer or a file owner is different: it calls
// os.Getuid itself, because the kernel gives the other side of the
// comparison.
//
// A concern that one package owns keeps its parse there, as
// render.ParseCapabilities does for the terminal and bootstrap.ClientEnv
// for the variables the client line carries. This package holds the
// concerns that the client, the server roles and the installer share.
//
// Environ itself stays close to raw for two jobs that need the whole
// list: the environment a child process inherits, and a lookup of a name
// that only a config file knows, such as ssh_config's ${VAR}.
package userenv
