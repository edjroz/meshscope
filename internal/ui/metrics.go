package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/edjroz/defra-control/internal/otel"
)

// viewMetrics renders the Metrics tab. Distinguishes three empty
// states so the user gets actionable info instead of always seeing
// "not reachable":
//
//   - snap == nil OR ScrapedAt.IsZero()  -> collector never reached;
//     point at `make scale-up OTEL=true`.
//   - scrapeErr != nil                   -> last scrape failed; show err.
//   - Samples is empty after a successful scrape -> collector reached
//     but every metric was filtered out; tell the user.
//
// height is honored only loosely: the table is short at the supported
// endpoint counts.
func viewMetrics(snap *otel.Snapshot, _ int) string {
	url := snap.URL()
	if url == "" {
		url = otel.DefaultScrapeURL
	}
	samples, scrapedAt, scrapeErr := snap.Read()
	if len(samples) == 0 {
		return renderMetricsEmptyHint(url, scrapedAt, scrapeErr)
	}
	return renderMetrics(samples, url, scrapeErr)
}

func renderMetricsEmptyHint(url string, scrapedAt time.Time, scrapeErr error) string {
	var b strings.Builder
	switch {
	case scrapeErr != nil:
		fmt.Fprintf(&b, "OTel collector scrape failed: %v\n", scrapeErr)
		fmt.Fprintf(&b, "Source: %s\n", url)
	case !scrapedAt.IsZero():
		fmt.Fprintf(&b, "Collector reached, but no metrics in the allow-list passed.\n")
		fmt.Fprintf(&b, "Source: %s\n", url)
		fmt.Fprintf(&b, "If DefraDB is running with telemetry, give it a few ticks; otherwise check the rig was started with OTEL=true.\n")
	default:
		fmt.Fprintf(&b, "OTel collector not reachable at %s\n", url)
		fmt.Fprintf(&b, "Enable with `make scale-up OTEL=true`.\n")
	}
	return dimStyle.Render(b.String())
}

func renderMetrics(samples []otel.Sample, url string, scrapeErr error) string {
	byEndpoint := map[string][]otel.Sample{}
	for _, s := range samples {
		ep := s.Endpoint
		if ep == "" {
			ep = "unknown"
		}
		byEndpoint[ep] = append(byEndpoint[ep], s)
	}
	endpoints := make([]string, 0, len(byEndpoint))
	for ep := range byEndpoint {
		endpoints = append(endpoints, ep)
	}
	sort.Strings(endpoints)

	var b strings.Builder
	if scrapeErr != nil {
		// Show the prior snapshot but flag that the last poll failed.
		fmt.Fprintf(&b, "%s\n", dimStyle.Render(fmt.Sprintf("scrape error: %v", scrapeErr)))
	}
	for _, ep := range endpoints {
		fmt.Fprintf(&b, "== %s ==\n", ep)
		rows := summarizeRows(byEndpoint[ep])
		for _, row := range rows {
			fmt.Fprintf(&b, "  %-26s %s\n", row.label, row.value)
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintf(&b, "%s\n", dimStyle.Render("source: "+url))
	return b.String()
}

type metricRow struct {
	label string
	value string
}

// summarizeRows folds the raw allow-listed sample set for one endpoint
// into the four headline numbers the plan calls out. Any expected
// metric that's missing from the input is dropped from the output
// rather than rendered as zero — a missing value is more honest than
// a fabricated one.
func summarizeRows(samples []otel.Sample) []metricRow {
	// Sum across label sets — the otel-collector's prometheus exporter
	// emits one sample per (metric, label-set) tuple, so a single
	// "service.instance.id" pivot can produce multiple samples for the
	// same family. Counters / histogram-sums are additive across those.
	sum := map[string]float64{}
	for _, s := range samples {
		sum[s.Name] += s.Value
	}
	var rows []metricRow
	// Legacy prometheus-client surface (defradb may revert here later).
	if v, ok := sum["go_goroutines"]; ok {
		rows = append(rows, metricRow{"goroutines", fmt.Sprintf("%d", int(v))})
	}
	if v, ok := sum["go_memstats_heap_alloc_bytes"]; ok {
		rows = append(rows, metricRow{"heap alloc", humanBytes(v)})
	}
	if v, ok := sum["go_gc_duration_seconds"]; ok {
		rows = append(rows, metricRow{"gc pause (total)", fmt.Sprintf("%.1f ms", v*1000)})
	}
	if v, ok := sum["process_cpu_seconds_total"]; ok {
		rows = append(rows, metricRow{"cpu time (total)", fmt.Sprintf("%.0f ms", v*1000)})
	}
	// OTel runtime contrib + libp2p RPC (the actual set DefraDB ships
	// today on the telemetry build tag). Counters first, then the one
	// histogram-sum we can sensibly project to a single number.
	if v, ok := sum["rpc_inbound_messages_total"]; ok {
		rows = append(rows, metricRow{"inbound msgs", fmt.Sprintf("%d", int(v))})
	}
	if v, ok := sum["rpc_outbound_requests_total"]; ok {
		rows = append(rows, metricRow{"outbound reqs", fmt.Sprintf("%d", int(v))})
	}
	if v, ok := sum["rpc_outbound_request_errors_total"]; ok {
		rows = append(rows, metricRow{"outbound errors", fmt.Sprintf("%d", int(v))})
	}
	if v, ok := sum["go_schedule_duration_seconds"]; ok {
		rows = append(rows, metricRow{"sched latency (sum)", fmt.Sprintf("%.1f ms", v*1000)})
	}
	if v, ok := sum["rpc_inbound_bytes"]; ok {
		rows = append(rows, metricRow{"inbound bytes (sum)", humanBytes(v)})
	}
	if v, ok := sum["rpc_outbound_bytes"]; ok {
		rows = append(rows, metricRow{"outbound bytes (sum)", humanBytes(v)})
	}
	return rows
}

// humanBytes formats a byte count as MB / KB / B. Coarse on purpose:
// the Metrics tab is a glanceable health monitor, not a profiler.
func humanBytes(v float64) string {
	const (
		kb = 1024.0
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case v >= gb:
		return fmt.Sprintf("%.1f GB", v/gb)
	case v >= mb:
		return fmt.Sprintf("%.1f MB", v/mb)
	case v >= kb:
		return fmt.Sprintf("%.1f KB", v/kb)
	default:
		return fmt.Sprintf("%.0f B", v)
	}
}
