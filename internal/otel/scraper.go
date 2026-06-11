// Package otel polls a Prometheus endpoint (typically an
// otel-collector running with the `prometheus` exporter) and forwards
// a narrow slice of runtime metrics to the TUI. The receiver is
// loopback-only by convention: the collector container maps
// 8889:8889 and Scraper.URL defaults to http://127.0.0.1:8889/metrics.
package otel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// DefaultScrapeURL is the loopback Prometheus endpoint the
// otel-collector exposes when launched via `docker compose -f
// docker-compose.yml -f docker-compose.otel.yml up`.
const DefaultScrapeURL = "http://127.0.0.1:8889/metrics"

// DefaultTimeout caps a single Fetch's HTTP request. We default short
// because the TUI is on the same host as the collector — anything
// longer than a couple seconds is the collector being dead, not slow.
const DefaultTimeout = 2 * time.Second

// Scraper polls a Prometheus-format endpoint and emits MetricsMsg
// values. It is safe to construct once and call Fetch many times from
// the same goroutine; it is NOT safe to call Fetch concurrently with
// itself (the http.Client is shared but the snapshot it builds is
// per-call).
type Scraper struct {
	URL     string
	Client  *http.Client
	Timeout time.Duration
}

// NewScraper returns a Scraper pointed at url. A zero timeout means
// "use DefaultTimeout"; pass a small value (e.g. 50ms) in tests.
func NewScraper(url string, timeout time.Duration) *Scraper {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Scraper{
		URL:     url,
		Client:  &http.Client{Timeout: timeout},
		Timeout: timeout,
	}
}

// Fetch performs one HTTP GET against s.URL, parses the body, and
// returns a MetricsMsg. Any transport, status, or parse error is
// folded into MetricsMsg.Err — Fetch never panics and never returns a
// nil Samples slice on success.
func (s *Scraper) Fetch(now time.Time) MetricsMsg {
	ctx, cancel := context.WithTimeout(context.Background(), s.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return MetricsMsg{ScrapedAt: now, Err: err}
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return MetricsMsg{ScrapedAt: now, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return MetricsMsg{ScrapedAt: now, Err: fmt.Errorf("scrape %s: HTTP %d", s.URL, resp.StatusCode)}
	}
	samples, err := Parse(resp.Body)
	if err != nil {
		return MetricsMsg{ScrapedAt: now, Err: fmt.Errorf("parse %s: %w", s.URL, err)}
	}
	for i := range samples {
		samples[i].At = now
	}
	return MetricsMsg{Samples: samples, ScrapedAt: now}
}

// Snapshot is the latest scraper state the UI Model reads. The
// scraper goroutine owns the only writer, but readers (the Update
// reducer + View) may race with it, so we guard with a mutex.
type Snapshot struct {
	mu        sync.RWMutex
	samples   []Sample
	scrapedAt time.Time
	err       error
	url       string
}

// NewSnapshot returns an empty Snapshot tagged with the scrape URL
// (used by the empty-state hint).
func NewSnapshot(url string) *Snapshot {
	return &Snapshot{url: url}
}

// URL returns the configured scrape URL for empty-state rendering.
func (s *Snapshot) URL() string {
	if s == nil {
		return ""
	}
	return s.url
}

// Apply stores the latest MetricsMsg. A successful scrape replaces
// samples; a failure keeps the prior samples but records err so the
// UI can paint a hint without losing the last-known values.
func (s *Snapshot) Apply(msg MetricsMsg) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scrapedAt = msg.ScrapedAt
	s.err = msg.Err
	if msg.Err == nil {
		s.samples = msg.Samples
	}
}

// Read returns a defensive copy of the snapshot state.
func (s *Snapshot) Read() (samples []Sample, scrapedAt time.Time, err error) {
	if s == nil {
		return nil, time.Time{}, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Sample, len(s.samples))
	copy(out, s.samples)
	return out, s.scrapedAt, s.err
}

// Run polls s.URL every interval until ctx is cancelled, feeding each
// MetricsMsg through emit. The first scrape happens immediately so
// the UI has something to render on tab switch without waiting a full
// tick.
func (s *Scraper) Run(ctx context.Context, interval time.Duration, emit func(MetricsMsg)) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	emit(s.Fetch(time.Now()))
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			emit(s.Fetch(now))
		}
	}
}


// Sample is the single (metric, label-set) → value tuple the Metrics
// tab renders. Endpoint is derived from the Prometheus
// `service_name`/`job` label (the otel-collector exporter populates
// one of those from the OTel resource attribute `service.name`).
type Sample struct {
	Endpoint string
	Name     string
	Labels   map[string]string
	Value    float64
	At       time.Time
}

// MetricsMsg is the bubbletea message a Scraper emits each tick. A
// non-nil Err means the most recent scrape failed; Samples may still
// be a stale copy from the previous successful scrape so the UI can
// keep rendering the last-known values while showing the error.
type MetricsMsg struct {
	Samples   []Sample
	ScrapedAt time.Time
	Err       error
}

// endpointLabels is the ordered list of labels we treat as "the
// endpoint identity" — the otel-collector's prometheus exporter
// usually emits one of these, depending on its config.
// endpointLabels is consulted in order; first non-empty value wins.
// service_instance_id is first because the otel-collector pivots
// per-container when OTEL_RESOURCE_ATTRIBUTES=service.instance.id=$(hostname)
// is set in the rig overlay — that's the v0.0.7 per-instance breakdown.
// service_name comes second but is fleet-wide ("DefraDB") in the
// shipped defradb today; only useful when service.instance.id is
// absent. job and instance round out coverage for non-otel scraper
// configs.
var endpointLabels = []string{"service_instance_id", "service_name", "job", "instance"}

// Parse reads a Prometheus text-format response body and returns one
// Sample per allow-listed series. Non-allow-listed metric families are
// dropped at parse time so the UI never sees them. A nil reader is a
// programmer error and panics; an empty body returns an empty slice.
func Parse(r io.Reader) ([]Sample, error) {
	// UTF8Validation matches the otel-collector's prometheus exporter
	// output (it emits names like `process_runtime_go_mem_heap_alloc_bytes`
	// which are valid in either scheme, but the parser refuses to run
	// with the zero-value UnsetValidation).
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(r)
	if err != nil {
		return nil, err
	}
	out := make([]Sample, 0, len(families))
	for name, fam := range families {
		if !IsAllowedMetric(name) {
			continue
		}
		for _, m := range fam.Metric {
			s := Sample{Name: name, Labels: map[string]string{}}
			for _, lp := range m.Label {
				k, v := lp.GetName(), lp.GetValue()
				s.Labels[k] = v
			}
			for _, key := range endpointLabels {
				if v, ok := s.Labels[key]; ok && v != "" {
					s.Endpoint = v
					break
				}
			}
			s.Value = valueOf(m)
			out = append(out, s)
		}
	}
	return out, nil
}

// valueOf collapses a Prometheus Metric (gauge / counter / summary /
// histogram) into a single float. For summaries we use the sample sum
// (good enough for "GC pause total" which the renderer averages).
func valueOf(m *dto.Metric) float64 {
	switch {
	case m.Gauge != nil:
		return m.Gauge.GetValue()
	case m.Counter != nil:
		return m.Counter.GetValue()
	case m.Untyped != nil:
		return m.Untyped.GetValue()
	case m.Summary != nil:
		return m.Summary.GetSampleSum()
	case m.Histogram != nil:
		return m.Histogram.GetSampleSum()
	}
	return 0
}

// IsAllowedMetric reports whether a Prometheus metric name should be
// surfaced to the Metrics tab. We restrict to a small allow-list of Go
// runtime + process metrics because that's all viewMetrics knows how
// to render — anything else (collector internals, HTTP request
// histograms) is noise we'd have to drop in the UI anyway.
func IsAllowedMetric(name string) bool {
	if name == "" {
		return false
	}
	switch name {
	case "go_goroutines", "go_gc_duration_seconds",
		// OTel runtime contrib (the actual family DefraDB ships
		// today on -tags telemetry).
		"go_schedule_duration_seconds":
		return true
	}
	if strings.HasPrefix(name, "go_memstats_") {
		return true
	}
	if strings.HasPrefix(name, "process_cpu_") {
		return true
	}
	// libp2p RPC instruments (inbound/outbound counters, latency, byte
	// histograms). Same prefix family — accept the lot.
	if strings.HasPrefix(name, "rpc_") {
		return true
	}
	return false
}
