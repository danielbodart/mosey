package view

import (
	"slices"
	"testing"
)

func TestAListsLeastLengthIsItsFirstRows(t *testing.T) {
	for _, c := range []struct {
		sizes []int
		rows  int
		want  int
	}{
		{[]int{40, 40, 40, 40}, 3, 120},
		{[]int{40, 60}, 3, 100},
		{nil, 3, 0},
		{[]int{40}, 0, 0},
		{[]int{30, 50, 20}, 2, 80},
	} {
		if got := LeastRows(c.sizes, c.rows); got != c.want {
			t.Errorf("LeastRows(%v, %d) = %d, want %d", c.sizes, c.rows, got, c.want)
		}
	}
}

func TestAChildWithNoWeightKeepsRoomForTheListsAfterIt(t *testing.T) {
	for _, c := range []struct {
		left, reserve, least, want int
	}{
		{300, 0, 0, 300},   // nothing to keep
		{300, 120, 0, 180}, // a List after it keeps 120
		{100, 120, 0, 0},   // no room for it at all
		{100, 120, 60, 60}, // it holds a List itself: its own least first
		{40, 0, 60, 40},    // never more than is left
		{-5, 0, 60, 0},
	} {
		if got := Room(c.left, c.reserve, c.least); got != c.want {
			t.Errorf("Room(%d, %d, %d) = %d, want %d", c.left, c.reserve, c.least, got, c.want)
		}
	}
}

func TestSharesFollowTheWeightsWhenEachShareIsAtLeastItsLeast(t *testing.T) {
	got := Shares(300, []float32{1, 2}, []int{50, 0})
	if want := []int{100, 200}; !slices.Equal(got, want) {
		t.Errorf("shares %v, want %v", got, want)
	}
	// No least at all: the shares of a flex as before, with no pixel lost.
	got = Shares(100, []float32{1, 1, 1}, nil)
	if want := []int{33, 33, 34}; !slices.Equal(got, want) {
		t.Errorf("shares %v, want %v", got, want)
	}
}

func TestAListShortOfItsLeastGetsItAndTheOthersShareTheRest(t *testing.T) {
	got := Shares(300, []float32{1, 1, 1}, []int{0, 200, 0})
	if want := []int{50, 200, 50}; !slices.Equal(got, want) {
		t.Errorf("shares %v, want %v", got, want)
	}
	// A second round: after the first fix, another one is short.
	got = Shares(300, []float32{1, 1, 1}, []int{0, 150, 90})
	if want := []int{60, 150, 90}; !slices.Equal(got, want) {
		t.Errorf("shares %v, want %v", got, want)
	}
}

func TestListsThatDoNotFitGetTheirLeastInOrderWhileThereIsRoom(t *testing.T) {
	got := Shares(150, []float32{1, 1, 1}, []int{100, 100, 0})
	if want := []int{100, 50, 0}; !slices.Equal(got, want) {
		t.Errorf("shares %v, want %v", got, want)
	}
	got = Shares(0, []float32{1}, []int{100})
	if want := []int{0}; !slices.Equal(got, want) {
		t.Errorf("shares %v, want %v", got, want)
	}
}

func TestSharesNeverAddUpToMoreThanIsLeft(t *testing.T) {
	for left := 0; left < 400; left += 7 {
		for _, least := range [][]int{nil, {0, 90, 0}, {200, 200, 200}, {10, 10, 300}} {
			got := Shares(left, []float32{1, 2, 0.5}, least)
			sum := 0
			for _, s := range got {
				if s < 0 {
					t.Fatalf("Shares(%d, %v) gives %v", left, least, got)
				}
				sum += s
			}
			if sum > left {
				t.Fatalf("Shares(%d, %v) = %v adds up to %d", left, least, got, sum)
			}
		}
	}
}
