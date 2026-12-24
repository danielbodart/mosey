package statusmark

import (
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

func TestTheWindowAsksForAttentionOnceWhenAProgramStartsToWait(t *testing.T) {
	working := Mark{State: screen.StatusWorking}
	blocked := Mark{State: screen.StatusBlocked}
	if !blocked.WantsAttention(working, false) {
		t.Error("a program that starts to wait in a window without the focus asks nothing")
	}
	if !blocked.WantsAttention(Mark{}, false) {
		t.Error("a first mark that waits asks nothing")
	}
	if blocked.WantsAttention(blocked, false) {
		t.Error("a mark that stays blocked asks again")
	}
	if blocked.WantsAttention(working, true) {
		t.Error("the window with the focus asks for attention")
	}
	if (Mark{State: screen.StatusDone}).WantsAttention(working, false) {
		t.Error("a done mark asks for attention")
	}
}
