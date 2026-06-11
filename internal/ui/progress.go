package ui

import (
	"github.com/edjroz/defra-control/internal/model"
)

// viewProgress is a stub reserved for Phase A (replication progress
// bars). Phase A's subagent replaces this with per-collection rate
// bars derived from MergeComplete/Update events. Until then it shows
// an empty-state hint so users get a clean experience on tab 7.
func viewProgress(_ model.State, _ int) string {
	return dimStyle.Render("(progress bars land in v0.0.4 Phase A — wire your traffic via 'make stream-up')\n")
}
