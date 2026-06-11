package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/edjroz/defra-control/internal/otel"
)

// viewMetrics renders the Metrics tab. Snapshot is nil when the user
// didn't pass --prometheus, so the tab shows the make-target hint and
// nothing else. When the snapshot is wired but empty (collector
// reachable but quiet, or all samples filtered out), we show the same
// hint with the configured URL — the operator should see exactly
// where the scraper is pointed.
//
// height is honored only loosely: the table is short enough that
// scrolling isn't a concern at the supported endpoint counts.
func viewMetrics(snap *otel.Snapshot, _ int) string {
	url := snap.URL()
	if url == "" {
		url = otel.DefaultScrapeURL
	}
	samples, _, scrapeErr := snap.Read()
	if len(samples) == 0 {
		return renderMetricsEmptyHint(url, scrapeErr)
	}
	return renderMetrics(samples, url, scrapeErr)
}

func renderMetricsEmptyHint(url string, scrapeErr error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "OTel collector not reachable at %s\n", url)
	fmt.Fprintf(&b, "Enable with `make scale-up OTEL=true`.\n")
	if scrapeErr != nil {
		fmt.Fprintf(&b, "Last error: %v\n", scrapeErr)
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
	idx := map[string]float64{}
	for _, s := range samples {
		idx[s.Name] = s.Value
	}
	var rows []metricRow
	if v, ok := idx["go_goroutines"]; ok {
		rows = append(rows, metricRow{"goroutines", fmt.Sprintf("%d", int(v))})
	}
	if v, ok := idx["go_memstats_heap_alloc_bytes"]; ok {
		rows = append(rows, metricRow{"heap alloc", humanBytes(v)})
	}
	if v, ok := idx["go_gc_duration_seconds"]; ok {
		// summary sample sum — express as ms to match the plan's example.
		rows = append(rows, metricRow{"gc pause (total)", fmt.Sprintf("%.1f ms", v*1000)})
	}
	if v, ok := idx["process_cpu_seconds_total"]; ok {
		rows = append(rows, metricRow{"cpu time (total)", fmt.Sprintf("%.0f ms", v*1000)})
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
