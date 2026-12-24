// Package askpasstest gives a test an askpass program that runs on every
// OS that mosey's client builds for: the test binary itself, linked or
// copied into a temporary directory, which acts as the test says.
//
// A shell script cannot be the program on Windows, which runs no
// "#!/bin/sh" file. So the package's TestMain calls Main first: in the
// copy, Main acts and exits, and in the test binary it returns.
//
// The copy finds what to do in a file beside it, not in an environment
// variable: mosey gives the askpass program only the environment that
// main read, and a test often gives it none (ssh.md §4.3.4).
//
// It is for tests only; no production package imports it.
package askpasstest
