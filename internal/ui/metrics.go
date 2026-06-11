package ui

import (
	"github.com/edjroz/defra-control/internal/model"
)

// viewMetrics is a stub reserved for Phase B (OTel runtime metrics).
// Phase B's subagent replaces this with a per-endpoint table scraped
// from the otel-collector. Until then it shows an empty-state hint so
// tab 8 doesn't crash on a fresh main build.
func viewMetrics(_ model.State, _ int) string {
	return dimStyle.Render("(metrics land in v0.0.4 Phase B — enable via 'make scale-up OTEL=true')\n")
}
