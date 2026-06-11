package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
)

// defaultProgressTarget is the per-minute rate that fills the bar to
// 100%. Picked so a steady 1 doc/s saturates — matches the
// "sensor.graphql streams at 10/s" demo profile saturating immediately
// and the lower-rate streams (User=1/s, Post=3/s) being visually
// meaningful without overflowing.
const defaultProgressTarget = 60.0

// progressBarWidth is the cell width of the rendered bar. Compact so a
// row stays on one line even on narrow terminals.
const progressBarWidth = 30

// viewProgress renders the Progress tab body. It pulls a Snapshot from
// the Model's *metrics.Registry, draws one bar per (endpoint,
// collection), and falls back to a "no traffic yet" hint when the
// registry is unset or empty.
func viewProgress(m Model, _ int) string {
	hint := dimStyle.Render("(no replication activity yet — run 'make stream-up' and re-launch with --subscribe User,Post,Sensor,Event so MergeComplete events flow to the local bus)\n")
	if m.metrics == nil {
		return hint
	}
	now := time.Now()
	if m.now != nil {
		now = m.now()
	}
	samples := m.metrics.Snapshot(now)
	if len(samples) == 0 {
		return hint
	}

	bar := progress.New(
		progress.WithDefaultGradient(),
		progress.WithWidth(progressBarWidth),
	)

	var b strings.Builder
	for _, s := range samples {
		fill := s.PerMinute / defaultProgressTarget
		if fill > 1.0 {
			fill = 1.0
		}
		if fill < 0 {
			fill = 0
		}
		age := "-"
		if !s.Last.IsZero() {
			age = formatAge(now.Sub(s.Last))
		}
		fmt.Fprintf(&b, "%-10s %-16s %s  %5.1f/min  %s\n",
			string(s.Endpoint), s.Collection, bar.ViewAs(fill), s.PerMinute, age)
	}
	return b.String()
}
