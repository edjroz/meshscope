package metrics

import (
	"testing"
	"time"

	"github.com/edjroz/defra-control/internal/model"
)

func TestRegistrySnapshotEmpty(t *testing.T) {
	r := NewRegistry()
	if got := r.Snapshot(time.Now()); len(got) != 0 {
		t.Errorf("Snapshot on empty Registry = %v, want []", got)
	}
}

func TestRegistryObserveAccumulatesPerKey(t *testing.T) {
	r := NewRegistry()
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	postKey := Key{Endpoint: "seed", Collection: "Post"}
	userKey := Key{Endpoint: "seed", Collection: "User"}

	r.Observe(postKey, t0)
	r.Observe(postKey, t0.Add(time.Second))
	r.Observe(postKey, t0.Add(2*time.Second))
	r.Observe(userKey, t0)

	got := r.Snapshot(t0.Add(3 * time.Second))
	if len(got) != 2 {
		t.Fatalf("Snapshot returned %d samples, want 2", len(got))
	}
	// Most-active first: Post (3) before User (1).
	if got[0].Key != postKey {
		t.Errorf("Snapshot[0].Key = %+v, want %+v", got[0].Key, postKey)
	}
	if got[0].PerMinute != 3 {
		t.Errorf("Snapshot[0].PerMinute = %v, want 3", got[0].PerMinute)
	}
	if got[1].Key != userKey {
		t.Errorf("Snapshot[1].Key = %+v, want %+v", got[1].Key, userKey)
	}
	if got[1].PerMinute != 1 {
		t.Errorf("Snapshot[1].PerMinute = %v, want 1", got[1].PerMinute)
	}
}

// TestRegistrySnapshotDeterministicTieBreak — when two keys have the
// same PerMinute, the order must be deterministic (sorted by
// Endpoint then Collection). Otherwise the Progress tab would
// reshuffle on every redraw.
func TestRegistrySnapshotDeterministicTieBreak(t *testing.T) {
	r := NewRegistry()
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	r.Observe(Key{Endpoint: "seed", Collection: "User"}, t0)
	r.Observe(Key{Endpoint: "local", Collection: "Post"}, t0)
	r.Observe(Key{Endpoint: "seed", Collection: "Post"}, t0)

	got := r.Snapshot(t0.Add(time.Second))
	want := []Key{
		{Endpoint: "local", Collection: "Post"},
		{Endpoint: "seed", Collection: "Post"},
		{Endpoint: "seed", Collection: "User"},
	}
	for i, s := range got {
		if s.Key != want[i] {
			t.Errorf("Snapshot[%d].Key = %+v, want %+v", i, s.Key, want[i])
		}
	}
}

func TestRegistryObserveTracksLast(t *testing.T) {
	r := NewRegistry()
	k := Key{Endpoint: model.LocalEndpoint, Collection: "User"}
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(5 * time.Second)
	r.Observe(k, t0)
	r.Observe(k, t1)
	got := r.Snapshot(t1.Add(time.Second))
	if len(got) != 1 {
		t.Fatalf("Snapshot len = %d, want 1", len(got))
	}
	if !got[0].Last.Equal(t1) {
		t.Errorf("Sample.Last = %v, want %v", got[0].Last, t1)
	}
}
