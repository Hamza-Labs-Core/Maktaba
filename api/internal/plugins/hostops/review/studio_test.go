package review

import (
	"math"
	"testing"
)

func TestSegmentClipWindow(t *testing.T) {
	a, b := SegmentClipWindow(10.0, 22.0, nil, nil)
	if math.Abs(a-9.75) > 0.001 || math.Abs(b-22.25) > 0.001 {
		t.Fatalf("segment window = [%.2f, %.2f], want [9.75, 22.25]", a, b)
	}
	// Clamped at 0 and capped at 30s
	a, b = SegmentClipWindow(0.1, 45.0, nil, nil)
	if a != 0 || math.Abs(b-30.0) > 0.001 {
		t.Fatalf("clamped window = [%.2f, %.2f], want [0.00, 30.00]", a, b)
	}
	// Explicit word sub-range overrides segment bounds
	rs, re := 12.0, 14.5
	a, b = SegmentClipWindow(10.0, 22.0, &rs, &re)
	if math.Abs(a-11.75) > 0.001 || math.Abs(b-14.75) > 0.001 {
		t.Fatalf("word sub-range = [%.2f, %.2f], want [11.75, 14.75]", a, b)
	}
}
