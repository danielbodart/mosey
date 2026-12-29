// Package userenv holds the process environment and the host facts as
// small typed values. main reads them one time. Several packages share
// the values.
//
// Only main reads the environment (os.Environ) and the arguments (Dan,
// 2026-12-03). main gives the raw list to app.Main. app.Main makes an
// Environ from the list with New. Then it parses each concern one time:
//
//   - the directories (Dirs)
//   - the login user and the login shell (Login)
//   - the agent socket (Agent)
//   - the command search path (SearchPath)
//   - the session socket of the session that this process runs in (UI)
//
// Each package below app gets the typed value that it needs, as a
// parameter or as a struct field. It never gets a getenv function. Thus
// a fallback occurs in one place only. A test makes the value that it
// needs. It does not set the environment.
//
// The same rule applies to host facts. A host fact is a fact about this
// machine or this process that changes what mosey does. Without the
// rule, a test gets the fact from the machine that runs it. The host
// facts are:
//
//   - the host name
//   - the working directory
//   - the path of the program's own file
//   - the user id
//   - the user name from the user database
//   - a UTF-8 locale that the host has (`locale -a`), read only when a
//     server spawner asks for it
//   - the local time zone (time.Local), which moseygui's day grid uses
//
// main reads each host fact one time into a Host and gives it to
// app.Main. app gives each package only the facts that it needs.
//
// A check of a peer or of a file owner is different. It calls os.Getuid
// itself, because the kernel supplies the other side of the comparison.
//
// A concern that only one package uses stays in that package. For
// example, render.ParseCapabilities parses the terminal, and
// bootstrap.ClientEnv parses the variables that the client line
// carries. This package holds the concerns that the client, the server
// roles and the installer share.
//
// Environ keeps the full raw list for two jobs:
//
//   - the environment that a child process gets
//   - a lookup of a name that only a config file knows, such as
//     ssh_config's ${VAR}
package userenv
