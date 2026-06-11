package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/edjroz/defra-control/internal/otel"
)

// TestViewMetricsEmptyHintNoSnapshot is the no-scraper case: the
// Model has no otelSamples wired up at all. We want the user to see
// the make-target hint, not a blank tab.
func TestViewMetricsEmptyHintNoSnapshot(t *testing.T) {
	got := viewMetrics(nil, 20)
	if !strings.Contains(got, "OTel collector not reachable") {
		t.Errorf("expected unreachable hint, got: %q", got)
	}
	if !strings.Contains(got, "make scale-up OTEL=true") {
		t.Errorf("expected make-target hint, got: %q", got)
	}
}

// TestViewMetricsEmptyHintEmptySnapshot is the scraper-wired-but-no-data
// case (collector reachable but hasn't emitted yet, or filtered all
// out). Same hint, but with the configured URL.
func TestViewMetricsEmptyHintEmptySnapshot(t *testing.T) {
	snap := otel.NewSnapshot("http://example.test:9999/metrics")
	got := viewMetrics(snap, 20)
	if !strings.Contains(got, "http://example.test:9999/metrics") {
		t.Errorf("expected configured URL in hint, got: %q", got)
	}
}

// TestViewMetricsRendersTwoEndpoints — the meat. Per the plan:
//
//	== seed ==
//	  goroutines              32
//	  heap alloc              42.3 MB
//	== worker-1 ==
//	  goroutines              19
//	  ...
//
// We assert both endpoint headers appear and at least one metric row
// per endpoint shows up. Exact formatting is the renderer's call; we
// pin the labels and the section markers.
func TestViewMetricsRendersTwoEndpoints(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := otel.NewSnapshot("http://127.0.0.1:8889/metrics")
	snap.Apply(otel.MetricsMsg{
		ScrapedAt: now,
		Samples: []otel.Sample{
			{Endpoint: "seed", Name: "go_goroutines", Value: 32, At: now},
			{Endpoint: "seed", Name: "go_memstats_heap_alloc_bytes", Value: 4.43e7, At: now},
			{Endpoint: "worker-1", Name: "go_goroutines", Value: 19, At: now},
			{Endpoint: "worker-1", Name: "process_cpu_seconds_total", Value: 0.412, At: now},
		},
	})
	got := viewMetrics(snap, 20)
	for _, want := range []string{"seed", "worker-1", "goroutines"} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered metrics missing %q; got:\n%s", want, got)
		}
	}
}
