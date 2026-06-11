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
