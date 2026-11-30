//go:build darwin && cgo

package guiload

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AppKit -framework QuartzCore -framework Metal
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import <Metal/Metal.h>

// guiloadInit does what Gio's gio_init does at package start: it adds an
// observer to the default notification center. It also names one class or
// function from each framework, so that the linker keeps each one.
static int guiloadInit(void) {
	@autoreleasepool {
		NSNotificationCenter *c = [NSNotificationCenter defaultCenter];
		if (c == nil) {
			return 0;
		}
		[c addObserverForName:NSApplicationDidHideNotification
			object:nil
			queue:nil
			usingBlock:^(NSNotification *n) {}];
		Class layer = [CAMetalLayer class];
		void *device = (void *)&MTLCreateSystemDefaultDevice;
		return layer != nil && device != NULL;
	}
}
*/
import "C"

import "runtime"

var loaded bool

func init() {
	// Gio locks the main goroutine to the main thread at package start,
	// because AppKit must run on the main thread. A role then runs on
	// that locked thread too.
	runtime.LockOSThread()
	loaded = C.guiloadInit() == 1
}

// Loaded says whether the frameworks are loaded and the observer is in
// place.
func Loaded() bool { return loaded }
