//go:build !unix

package app

// leadsSession is false off unix: Windows has no session leader. So a
// Windows client takes no host from MOSEY_FROM (bootstrap.md §9.2.4),
// which only a unix terminal sets.
func leadsSession() bool { return false }
