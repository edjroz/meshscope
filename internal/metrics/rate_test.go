package metrics

import (
	"testing"
	"time"
)

func TestRatePerMinuteZeroWhenNoEvents(t *testing.T) {
	var r Rate
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	if got := r.PerMinute(now); got != 0 {
		t.Errorf("PerMinute on empty Rate = %v, want 0", got)
	}
}

func TestRatePerMinuteCountsRecentEvents(t *testing.T) {
	var r Rate
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// 3 events, all within the last minute.
	r.Record(t0)
	r.Record(t0.Add(10 * time.Second))
	r.Record(t0.Add(20 * time.Second))
	if got := r.PerMinute(t0.Add(30 * time.Second)); got != 3 {
		t.Errorf("PerMinute = %v, want 3", got)
	}
}

// TestRatePerMinuteEvictsExpiredBuckets pins the sliding-window
// semantic: an event recorded at t0 contributes to PerMinute for
// 60s, then disappears. After 90s of idle the counter is back to
// zero — proves the ring buffer actually evicts.
func TestRatePerMinuteEvictsExpiredBuckets(t *testing.T) {
	var r Rate
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	r.Record(t0)
	if got := r.PerMinute(t0); got != 1 {
		t.Fatalf("PerMinute at t0 = %v, want 1", got)
	}
	if got := r.PerMinute(t0.Add(90 * time.Second)); got != 0 {
		t.Errorf("PerMinute at t0+90s = %v, want 0 (bucket should have expired)", got)
	}
}

// TestRatePerMinuteEvictsWalkedWindow covers the partial-walk
// branch: events at t0 and t0+30s, queried at t0+70s. The t0
// bucket has fallen off but the +30 bucket still counts.
func TestRatePerMinuteEvictsWalkedWindow(t *testing.T) {
	var r Rate
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	r.Record(t0)
	r.Record(t0.Add(30 * time.Second))
	if got := r.PerMinute(t0.Add(70 * time.Second)); got != 1 {
		t.Errorf("PerMinute at t0+70s = %v, want 1 (only the +30 event survives)", got)
	}
}
