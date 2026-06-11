package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/edjroz/defra-control/internal/actions"
)

// QueryOverlay is the v0.0.8 free-form GraphQL prompt: a textarea on
// top for the query, a viewport below for the result, and a small
// ring-buffer history. It runs against the LOCAL node via the
// Querier wired into the parent Model.
type QueryOverlay struct {
	input    textarea.Model
	output   viewport.Model
	history  []string
	histIdx  int
	lastErr  error
	statusFn func() string
}

const queryHistoryCap = 10

// QuerySubmitMsg is the trigger emitted by ctrl+enter (or the test
// path) to run the current textarea content via the Querier.
type QuerySubmitMsg struct{}

// queryResultMsg carries the Querier's reply back to Update.
type queryResultMsg struct {
	query   string
	data    any
	gqlErrs []string
	err     error
	at      time.Time
}

// NewQueryOverlay constructs the overlay with sensible sizes for the
// current window. Pre-fills the textarea with `prefill` (the parent
// Model derives this from the active tab — e.g. a selected Collections
// row pre-fills a 5-doc query).
func NewQueryOverlay(width, height int, prefill string) *QueryOverlay {
	ta := textarea.New()
	ta.Placeholder = "query { ... } — F5 or ctrl+enter to run, ctrl+s also works"
	ta.SetWidth(width - 4)
	ta.SetHeight(6)
	ta.SetValue(prefill)
	ta.Focus()
	vp := viewport.New(width-4, height-ta.Height()-6)
	return &QueryOverlay{input: ta, output: vp}
}

// SetInput overwrites the textarea content. Test helper; user-driven
// edits flow through textarea.Update.
func (q *QueryOverlay) SetInput(s string) { q.input.SetValue(s) }

// Submit returns a tea.Cmd that runs the current input via the given
// Querier and emits a queryResultMsg. Called from the parent Model's
// Update when a QuerySubmitMsg arrives.
func (q *QueryOverlay) Submit(querier actions.Querier, now func() time.Time) tea.Cmd {
	query := strings.TrimSpace(q.input.Value())
	if query == "" {
		return nil
	}
	// Push onto history (most-recent-first; cap at queryHistoryCap).
	q.history = append([]string{query}, q.history...)
	if len(q.history) > queryHistoryCap {
		q.history = q.history[:queryHistoryCap]
	}
	q.histIdx = 0
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		data, gqlErrs, err := querier.ExecQuery(ctx, query)
		t := time.Now()
		if now != nil {
			t = now()
		}
		return queryResultMsg{query: query, data: data, gqlErrs: gqlErrs, err: err, at: t}
	}
}

// ApplyResult sets the viewport's content from a Querier reply.
func (q *QueryOverlay) ApplyResult(msg queryResultMsg) {
	q.lastErr = msg.err
	q.output.SetContent(renderQueryResult(msg))
	q.output.GotoTop()
}

// View renders the overlay full-screen — the parent Model defers
// entirely to this when m.query != nil.
func (q *QueryOverlay) View() string {
	var b strings.Builder
	b.WriteString(headerStyle.Render("Query"))
	b.WriteString("\n")
	b.WriteString(q.input.View())
	b.WriteString("\n\n")
	b.WriteString(q.output.View())
	b.WriteString("\n")
	hint := "F5 / ctrl+enter / ctrl+s run · ctrl+r prev history · esc close"
	if q.lastErr != nil {
		hint = fmt.Sprintf("error: %v · %s", q.lastErr, hint)
	}
	b.WriteString(dimStyle.Render(hint))
	return b.String()
}

// Update delegates key/mouse events to the right sub-model. The
// parent Model calls this in its tea.MouseMsg / tea.KeyMsg branches
// when q.query != nil — Update returns a tea.Cmd the parent threads
// back. Returns whether the overlay should remain open (false → the
// parent clears m.query).
func (q *QueryOverlay) Update(msg tea.Msg, querier actions.Querier, now func() time.Time) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case tea.KeyMsg:
		switch m.String() {
		case "esc":
			return nil, false
		// Submit aliases: many terminals (incl. macOS Terminal.app)
		// can't distinguish ctrl+enter from plain enter — they send
		// the same bytes — so the overlay listens on several common
		// alternatives. f5 is the safest single-key option; alt+enter
		// works in most modern emulators; ctrl+s is a habit from
		// editor-style apps. Plain enter stays a newline in the
		// textarea so multi-line queries still work.
		case "ctrl+enter", "f5", "alt+enter", "ctrl+s":
			return q.Submit(querier, now), true
		case "ctrl+r":
			q.cyclePrevHistory()
			return nil, true
		}
		var cmd tea.Cmd
		q.input, cmd = q.input.Update(msg)
		return cmd, true
	case tea.MouseMsg:
		// Mouse wheel scrolls the output viewport; other mouse events
		// just stay focused on the textarea.
		if m.Button == tea.MouseButtonWheelUp || m.Button == tea.MouseButtonWheelDown {
			var cmd tea.Cmd
			q.output, cmd = q.output.Update(msg)
			return cmd, true
		}
		return nil, true
	}
	return nil, true
}

func (q *QueryOverlay) cyclePrevHistory() {
	if len(q.history) == 0 {
		return
	}
	if q.histIdx >= len(q.history) {
		q.histIdx = len(q.history) - 1
	}
	q.input.SetValue(q.history[q.histIdx])
	q.histIdx = (q.histIdx + 1) % len(q.history)
}

// renderQueryResult formats data + errors for the viewport. We
// pretty-print via json.MarshalIndent; errors render dim above the
// data, mirroring GraphQL's payload shape.
func renderQueryResult(msg queryResultMsg) string {
	var b strings.Builder
	if msg.err != nil {
		fmt.Fprintf(&b, "transport error: %v\n\n", msg.err)
	}
	if len(msg.gqlErrs) > 0 {
		b.WriteString("graphql errors:\n")
		for _, e := range msg.gqlErrs {
			fmt.Fprintf(&b, "  - %s\n", e)
		}
		b.WriteString("\n")
	}
	if msg.data != nil {
		buf, jerr := json.MarshalIndent(msg.data, "", "  ")
		if jerr != nil {
			fmt.Fprintf(&b, "(failed to format result: %v)", jerr)
		} else {
			b.Write(buf)
		}
	}
	if b.Len() == 0 {
		return "(empty result)"
	}
	return b.String()
}
