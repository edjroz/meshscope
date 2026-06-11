// Package otel polls a Prometheus endpoint (typically an
// otel-collector running with the `prometheus` exporter) and forwards
// a narrow slice of runtime metrics to the TUI. The receiver is
// loopback-only by convention: the collector container maps
// 8889:8889 and Scraper.URL defaults to http://127.0.0.1:8889/metrics.
package otel

import "strings"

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
