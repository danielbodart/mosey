package theme

import "testing"

func TestTheZeroZoomIsTheNormalSize(t *testing.T) {
	var z Zoom
	if z.Scale() != 1 || z.Size() != FontSize {
		t.Fatalf("zoom 0 is scale %v, size %v", z.Scale(), z.Size())
	}
}

func TestZoomStepsGrowAndShrinkAndStopAtTheEnds(t *testing.T) {
	var z Zoom
	prev := z.Scale()
	for range 2 * len(scales) {
		z = z.In()
		if s := z.Scale(); s < prev {
			t.Fatalf("a step in made the scale smaller: %v after %v", s, prev)
		}
		prev = z.Scale()
	}
	if z.Scale() != 3 || z.In() != z {
		t.Fatalf("the largest step is %v (scale %v)", z, z.Scale())
	}
	for range 2 * len(scales) {
		z = z.Out()
	}
	if z.Scale() != 0.5 || z.Out() != z {
		t.Fatalf("the smallest step is %v (scale %v)", z, z.Scale())
	}
}

func TestAZoomOutsideTheStepsIsHeldToTheNearestEnd(t *testing.T) {
	if got := Zoom(100).Scale(); got != 3 {
		t.Errorf("zoom 100 is scale %v", got)
	}
	if got := Zoom(-100).Scale(); got != 0.5 {
		t.Errorf("zoom -100 is scale %v", got)
	}
}

func TestOneStepFromNormalIsTenPercent(t *testing.T) {
	var z Zoom
	if got := z.In().Scale(); got != 1.1 {
		t.Errorf("one step in is %v", got)
	}
	if got := z.Out().Scale(); got != 0.9 {
		t.Errorf("one step out is %v", got)
	}
}
