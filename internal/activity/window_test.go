package activity

import (
	"testing"
	"time"
)

func TestWindowUsesNonOverlappingIntervals(t *testing.T) {
	now := time.Unix(10000, 0)
	w := NewWindow(now)
	for _, offset := range []time.Duration{-time.Second, 0, 74 * time.Second, 75 * time.Second, 30 * time.Minute, time.Hour - time.Nanosecond, time.Hour} {
		w.Record(now.Add(-offset))
	}
	want := [48]int{0: 1, 23: 1, 46: 1, 47: 2}
	if w.Buckets != want {
		t.Fatalf("buckets: got %v, want %v", w.Buckets, want)
	}
}
