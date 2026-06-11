package otel

import "testing"

// IsAllowedMetric is the scraper-level filter that decides whether a
// metric name is worth surfacing in the Metrics tab. The renderer only
// knows how to display a small handful of runtime stats; everything
// else from the collector (HTTP request histograms, process FDs, etc.)
// would just be noise.
func TestIsAllowedMetric(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"goroutines", "go_goroutines", true},
		{"go_memstats_heap_alloc", "go_memstats_heap_alloc_bytes", true},
		{"go_memstats_anything", "go_memstats_sys_bytes", true},
		{"process_cpu_seconds", "process_cpu_seconds_total", true},
		{"gc_duration", "go_gc_duration_seconds", true},
		{"random_otelcol_metric", "otelcol_receiver_accepted_metric_points", false},
		{"http_requests", "http_server_request_duration_seconds_bucket", false},
		{"empty", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := IsAllowedMetric(c.in)
			if got != c.want {
				t.Fatalf("IsAllowedMetric(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}
