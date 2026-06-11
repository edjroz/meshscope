// Package otel polls a Prometheus endpoint (typically an
// otel-collector running with the `prometheus` exporter) and forwards
// a narrow slice of runtime metrics to the TUI. The receiver is
// loopback-only by convention: the collector container maps
// 8889:8889 and Scraper.URL defaults to http://127.0.0.1:8889/metrics.
package otel

import (
	"io"
	"strings"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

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
var endpointLabels = []string{"service_name", "job", "instance"}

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
	case "go_goroutines", "go_gc_duration_seconds":
		return true
	}
	if strings.HasPrefix(name, "go_memstats_") {
		return true
	}
	if strings.HasPrefix(name, "process_cpu_") {
		return true
	}
	return false
}
