package titlebar

import (
	"strings"
	"testing"
)

func TestALongHopNameIsCutToMaxLine(t *testing.T) {
	if got := HopName(strings.Repeat("a", 2*MaxLine)); len(got) > MaxLine || !strings.HasSuffix(got, ellipsis) {
		t.Errorf("a long name is not cut: %d bytes", len(got))
	}
}
