//go:build mosey_e2e_unjumped

package transport

// A build with this tag is a server from before the feature jumped
// (jump.md §7.3): its hello understands no feature. Only the end-to-end
// test of jump.md §9's line for an old B builds it; no release does.
func init() { serverHello.Features = nil }
