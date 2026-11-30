//go:build darwin && cgo

package guiload

import "testing"

func TestTheFrameworksAreLoadedAndTheObserverIsAdded(t *testing.T) {
	if !Loaded() {
		t.Error("the notification center or a framework is missing")
	}
}
