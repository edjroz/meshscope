package otel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

		// v0.0.5: DefraDB's actual emitted set uses OTel runtime + libp2p
		// rpc instrument names, not the legacy prometheus client ones.
		// These four families were live-verified via curl :8889/metrics
		// against the rig and need to surface in the Metrics tab.
		{"otel_runtime_schedule", "go_schedule_duration_seconds", true},
		{"rpc_inbound_messages", "rpc_inbound_messages_total", true},
		{"rpc_outbound_requests", "rpc_outbound_requests_total", true},
		{"rpc_outbound_errors", "rpc_outbound_request_errors_total", true},
		{"rpc_inbound_latency", "rpc_inbound_request_latency_milliseconds", true},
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

// TestParsePrefersServiceInstanceID confirms the v0.0.7 endpointLabels
// reordering: when the collector pivots metrics by service.instance.id
// (the per-container hostname), the scraper attributes each sample to
// that instance, NOT to the fleet-wide service.name="DefraDB" that
// defradb hardcodes.
func TestParsePrefersServiceInstanceID(t *testing.T) {
	const body = `# HELP go_goroutines Number of goroutines.
# TYPE go_goroutines gauge
go_goroutines{service_name="DefraDB",service_instance_id="defra-control-seed"} 32
go_goroutines{service_name="DefraDB",service_instance_id="defra-control-scale-node-3"} 27
`
	samples, err := Parse(strings.NewReader(body))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := map[string]float64{}
	for _, s := range samples {
		got[s.Endpoint] = s.Value
	}
	want := map[string]float64{
		"defra-control-seed":              32,
		"defra-control-scale-node-3":      27,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("Endpoint %q: value = %v, want %v (full: %#v)", k, got[k], v, got)
		}
	}
	if _, ok := got["DefraDB"]; ok {
		t.Errorf("service_name=DefraDB should not be picked when service_instance_id is present; got %#v", got)
	}
}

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

// promBodyJobLabel uses the `job` label form that the prometheus
// exporter emits by default when the OTel resource attribute
// `service.name` is mapped via target_info.
const promBodyJobLabel = `# TYPE go_goroutines gauge
go_goroutines{job="seed",instance="seed:8888"} 19
go_goroutines{job="worker-3",instance="worker:8888"} 41
`

func TestParseServiceNamePopulatesEndpoint(t *testing.T) {
	samples, err := Parse(strings.NewReader(promBody))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	gotByService := map[string]bool{}
	for _, s := range samples {
		gotByService[s.Endpoint] = true
	}
	for _, want := range []string{"seed", "worker-1"} {
		if !gotByService[want] {
			t.Errorf("service_name=%q never appeared as Sample.Endpoint; got %+v", want, gotByService)
		}
	}

	// `job` is the prometheus-exporter default mapping; the parser
	// must fall back to it when service_name is absent.
	samples, err = Parse(strings.NewReader(promBodyJobLabel))
	if err != nil {
		t.Fatalf("Parse(jobLabel): %v", err)
	}
	endpoints := map[string]bool{}
	for _, s := range samples {
		endpoints[s.Endpoint] = true
	}
	for _, want := range []string{"seed", "worker-3"} {
		if !endpoints[want] {
			t.Errorf("job=%q never appeared as Sample.Endpoint; got %+v", want, endpoints)
		}
	}
}

func TestScraperFetchSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = w.Write([]byte(promBody))
	}))
	defer srv.Close()

	s := NewScraper(srv.URL, 0)
	msg := s.Fetch(time.Now())
	if msg.Err != nil {
		t.Fatalf("Fetch returned err: %v", msg.Err)
	}
	if len(msg.Samples) != 4 {
		t.Fatalf("expected 4 samples, got %d (%+v)", len(msg.Samples), msg.Samples)
	}
	if msg.ScrapedAt.IsZero() {
		t.Fatal("ScrapedAt was zero on a successful fetch")
	}
}

func TestScraperFetchNetworkErrorReturnsMsgErr(t *testing.T) {
	// Point at a port we know is closed. Fetch must not panic and
	// must surface the transport error via MetricsMsg.Err.
	s := NewScraper("http://127.0.0.1:1/metrics", 50*time.Millisecond)
	msg := s.Fetch(time.Now())
	if msg.Err == nil {
		t.Fatal("expected MetricsMsg.Err on network failure, got nil")
	}
	// Samples must be a safe empty slice, never nil-deref territory
	// for the renderer.
	if msg.Samples == nil {
		// nil is fine too, just shouldn't carry stale data
		t.Logf("Samples == nil on error (acceptable)")
	}
}

func TestScraperFetchHTTPNonOKReturnsMsgErr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no scrape target configured", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	s := NewScraper(srv.URL, 0)
	msg := s.Fetch(time.Now())
	if msg.Err == nil {
		t.Fatal("expected MetricsMsg.Err on HTTP 503, got nil")
	}
}
