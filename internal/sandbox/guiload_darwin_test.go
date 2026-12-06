//go:build darwin && cgo

package sandbox

// With cgo on darwin, this test binary also loads what the Gio GUI loads:
// AppKit, QuartzCore and Metal, a locked main thread and a notification
// observer. The sandboxed copies of the binary that the tests start then
// show whether one macOS binary can be both the GUI and the server (GO2,
// G1). CI's macos job runs these tests so.
import _ "github.com/danielbodart/mosey/internal/testkit/guiload"
