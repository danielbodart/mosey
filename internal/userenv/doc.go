// Package userenv is the process environment, read once by main and
// parsed here into small typed values that several packages share.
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
// A concern that one package owns keeps its parse there, as
// render.ParseCapabilities does for the terminal and bootstrap.ClientEnv
// for the variables the client line carries. This package holds the
// concerns that the client, the server roles and the installer share.
//
// Environ itself stays close to raw for two jobs that need the whole
// list: the environment a child process inherits, and a lookup of a name
// that only a config file knows, such as ssh_config's ${VAR}.
package userenv
