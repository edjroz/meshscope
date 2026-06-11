package otel

import (
	"strings"
	"testing"
)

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

// promBody is a minimal Prometheus text-format payload modelled on what
// the otel-collector's `prometheus` exporter emits: each defradb
// instance shows up as a separate sample of the same metric with a
// `service_name` (or `job`) label. Sprinkled with a non-allow-listed
// metric to confirm the scraper drops it.
const promBody = `# HELP go_goroutines Number of goroutines.
# TYPE go_goroutines gauge
go_goroutines{service_name="seed"} 32
go_goroutines{service_name="worker-1"} 27
# HELP go_memstats_heap_alloc_bytes Heap allocation in bytes.
# TYPE go_memstats_heap_alloc_bytes gauge
go_memstats_heap_alloc_bytes{service_name="seed"} 4.4257e+07
# HELP process_cpu_seconds_total CPU time consumed (sec).
# TYPE process_cpu_seconds_total counter
process_cpu_seconds_total{service_name="seed"} 0.412
# HELP otelcol_receiver_accepted_metric_points Should be filtered out.
# TYPE otelcol_receiver_accepted_metric_points counter
otelcol_receiver_accepted_metric_points{receiver="otlp"} 99
`

func TestParseFiltersToAllowList(t *testing.T) {
	samples, err := Parse(strings.NewReader(promBody))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(samples) == 0 {
		t.Fatalf("Parse returned no samples")
	}
	for _, s := range samples {
		if !IsAllowedMetric(s.Name) {
			t.Errorf("non-allow-listed metric leaked through: %s", s.Name)
		}
	}
	// Expect at least: 2x go_goroutines, 1x heap_alloc, 1x cpu_seconds = 4 samples.
	if got := len(samples); got != 4 {
		t.Fatalf("len(samples)=%d, want 4 — samples: %+v", got, samples)
	}
}
