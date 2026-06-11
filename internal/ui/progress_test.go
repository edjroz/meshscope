package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/edjroz/defra-control/internal/metrics"
	"github.com/edjroz/defra-control/internal/model"
	"github.com/edjroz/defra-control/internal/snapshot"
)

// TestViewProgressEmptyHint — when no Registry is wired or no
// observations have arrived, the Progress tab nudges the user
// toward the demo traffic profile so they get unblocked.
func TestViewProgressEmptyHint(t *testing.T) {
	m := New()
	out := viewProgress(m, 20)
	if !strings.Contains(out, "no replication activity yet") {
		t.Errorf("empty-state hint missing 'no replication activity yet': %q", out)
	}
	if !strings.Contains(out, "make stream-up") {
		t.Errorf("empty-state hint should mention 'make stream-up': %q", out)
	}
}

// TestViewProgressEmptyHintWhenRegistryHasNoSamples — Registry
// wired but no Observes yet. Same hint as the no-registry case.
func TestViewProgressEmptyHintWhenRegistryHasNoSamples(t *testing.T) {
	m := New().WithMetrics(metrics.NewRegistry())
	out := viewProgress(m, 20)
	if !strings.Contains(out, "no replication activity yet") {
		t.Errorf("empty-state hint missing when registry has no samples: %q", out)
	}
}

// TestViewProgressRendersOneRowPerKey — once the Registry has
// observations, viewProgress emits one row per (endpoint,
// collection) with the per-minute number and the collection
// name. Sorted most-active first.
func TestViewProgressRendersOneRowPerKey(t *testing.T) {
	reg := metrics.NewRegistry()
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		reg.Observe(metrics.Key{Endpoint: "seed", Collection: "Post"}, t0.Add(time.Duration(i)*time.Second))
	}
	reg.Observe(metrics.Key{Endpoint: "seed", Collection: "User"}, t0)

	m := New().WithMetrics(reg).withClock(func() time.Time { return t0.Add(10 * time.Second) })
	out := viewProgress(m, 20)

	if !strings.Contains(out, "Post") {
		t.Errorf("output missing Post collection row: %q", out)
	}
	if !strings.Contains(out, "User") {
		t.Errorf("output missing User collection row: %q", out)
	}
	if !strings.Contains(out, "5.0/min") && !strings.Contains(out, "5/min") {
		t.Errorf("output missing 5/min counter for Post: %q", out)
	}
	// Most-active first: Post must appear before User in the rendered text.
	if strings.Index(out, "Post") > strings.Index(out, "User") {
		t.Errorf("Post should be rendered before User (more active): %q", out)
	}
}

// TestSnapshotMsgDoesNotObserve — the Registry only counts events
// from the event listener (Merge/Update). Snapshot ticks just
// refresh state; counting them would conflate "we polled" with
// "a doc merged" and the bars would lie. Regression test for a
// plausible future bug where someone wires snapshot polling into
// the rate counter.
func TestSnapshotMsgDoesNotObserve(t *testing.T) {
	reg := metrics.NewRegistry()
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	m := New().WithMetrics(reg)

	snap := model.Snapshot{
		At:    t0,
		Peers: []model.PeerView{{PeerID: "alice", Multiaddr: "/ip4/1.1.1.1/tcp/9171", ConnectedAt: t0}},
	}
	m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})

	if got := reg.Snapshot(t0.Add(time.Second)); len(got) != 0 {
		t.Errorf("Snapshot tick incremented the rate counter: %+v", got)
	}
}

// TestViewProgressBarFillClampsAtTarget — events well above the
// target rate must NOT cause the bar to overflow visually; the
// fill percentage caps at 100%.
func TestViewProgressBarFillClampsAtTarget(t *testing.T) {
	reg := metrics.NewRegistry()
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// Default target is 60/min. Fire 600/min worth (10× target).
	for i := 0; i < 600; i++ {
		reg.Observe(metrics.Key{Endpoint: model.LocalEndpoint, Collection: "Sensor"}, t0)
	}
	m := New().WithMetrics(reg).withClock(func() time.Time { return t0.Add(time.Second) })
	out := viewProgress(m, 20)
	if !strings.Contains(out, "100%") {
		t.Errorf("bar at 10x target should render 100%%: %q", out)
	}
}
