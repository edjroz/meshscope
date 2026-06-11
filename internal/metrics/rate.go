// Package metrics provides lightweight in-process counters that feed
// the TUI's replication progress bars. The core type is a sliding
// 60-second window keyed by (endpoint, collection) so the Progress
// tab can answer "how many docs/min did this replicator merge".
package metrics

import "time"

// bucketCount is the number of one-second buckets we ring-buffer to
// cover a full minute. The trade-off is straightforward: fewer
// buckets → coarser PerMinute granularity; more buckets → bigger
// per-key footprint. 60×1s matches the "per minute" semantic of
// the public surface exactly.
const bucketCount = 60

// Rate is a sliding-window event counter over the last 60 seconds.
// One Rate per (endpoint, collection). Zero value is ready to use.
type Rate struct {
	buckets  [bucketCount]int
	lastSec  int64 // unix-second of the most recently advanced bucket
	primed   bool  // false until the first Record, so PerMinute on a fresh Rate stays 0
}

// Record counts one event observed at the given instant.
func (r *Rate) Record(at time.Time) {
	sec := at.Unix()
	r.advance(sec)
	idx := int(sec % int64(bucketCount))
	if idx < 0 {
		idx += bucketCount
	}
	r.buckets[idx]++
}

// PerMinute returns the total number of events recorded in the
// 60-second window ending at now.
func (r *Rate) PerMinute(now time.Time) float64 {
	if !r.primed {
		return 0
	}
	r.advance(now.Unix())
	sum := 0
	for _, v := range r.buckets {
		sum += v
	}
	return float64(sum)
}

// advance zeroes out any buckets that fall outside the new
// 60-second window ending at sec. If more than bucketCount seconds
// have elapsed since the last advance, the whole ring resets.
func (r *Rate) advance(sec int64) {
	if !r.primed {
		r.lastSec = sec
		r.primed = true
		return
	}
	if sec <= r.lastSec {
		return
	}
	delta := sec - r.lastSec
	if delta >= int64(bucketCount) {
		for i := range r.buckets {
			r.buckets[i] = 0
		}
		r.lastSec = sec
		return
	}
	for i := int64(1); i <= delta; i++ {
		idx := (r.lastSec + i) % int64(bucketCount)
		if idx < 0 {
			idx += int64(bucketCount)
		}
		r.buckets[idx] = 0
	}
	r.lastSec = sec
}
