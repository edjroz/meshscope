package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/edjroz/defra-control/internal/actions"
	"github.com/edjroz/defra-control/internal/events"
	"github.com/edjroz/defra-control/internal/metrics"
	"github.com/edjroz/defra-control/internal/model"
	"github.com/edjroz/defra-control/internal/otel"
	"github.com/edjroz/defra-control/internal/remote"
	"github.com/edjroz/defra-control/internal/snapshot"
)

type tab int

const (
	tabOverview tab = iota
	tabPeers
	tabReplicators
	tabTopology
	tabEvents
	tabCollections
	// Reserved for Phase A: per-collection replication progress bars.
	tabProgress
	// Reserved for Phase B: OTel runtime metrics scraped from the
	// collector. Each phase's subagent fills in its viewer; this stub
	// just keeps the iota order stable across the two parallel
	// branches so the merge does not reshuffle indices.
	tabMetrics
)

var tabLabels = [...]string{"Overview", "Peers", "Replicators", "Topology", "Events", "Collections", "Progress", "Metrics"}

// StaleCheckMsg is the periodic message the Model schedules to scan
// endpoints and demote any that have missed too many snapshots.
type StaleCheckMsg struct{}

// defaultTick is what the Model assumes for stale-detection if WithTick is
// not called. Kept in sync with main.go's --tick default.
const defaultTick = 2 * time.Second

type Model struct {
	state       model.State
	tab         tab
	width       int
	height      int
	selectedRow map[tab]int

	// Mutating-ops state (Phase A). actionsByEndpoint maps each endpoint id
	// to its Actions adapter; the embedded local node and every remote
	// endpoint each register one. Phase C routes the selected row's
	// endpoint through this map.
	actionsByEndpoint map[model.EndpointID]actions.Actions
	modal             *Modal
	lastResult        *actions.ResultMsg

	// Stale-detection state (Phase B). tick scales the stale threshold to
	// 3*tick; now is an injectable clock for deterministic tests.
	tick time.Duration
	now  func() time.Time

	// Phase A: replication rate counters. Nil when no Registry was wired
	// (older callers / tests that use plain New()); viewProgress treats
	// nil and "registry with no samples" the same — both show the
	// empty-state hint.
	metrics *metrics.Registry

	// otelSamples is the latest scraper snapshot. nil means no
	// --prometheus flag, which the Metrics tab renders as an empty-state
	// hint. Field name intentionally avoids `metrics` because Phase A
	// claims that field name for its *metrics.Registry.
	otelSamples *otel.Snapshot

	// v0.0.7: latest document-id sample per collection on the local
	// node, populated by CollectionSampleMsg. The Collections tab
	// renders this under the selected row's schema so the operator can
	// confirm data is actually landing.
	collectionSamples map[string]CollectionSample

	// v0.0.8: one viewport per tab so each body scrolls independently
	// and keeps its YOffset across tab switches. Constructed lazily on
	// the first ensureViewport call; SetContent is called from View
	// on every render.
	viewports map[tab]*viewport.Model

	// v0.0.8 free-form GraphQL query overlay. nil = closed. Opens on
	// '?' against the Querier wired via WithQuerier.
	query   *QueryOverlay
	querier actions.Querier
}

// WithQuerier wires a Querier (typically the embedded local node's
// adapter) into the Model. With it set, '?' opens the free-form
// query overlay; without it, '?' is a no-op (the feature degrades
// gracefully on a read-only Model).
func (m Model) WithQuerier(q actions.Querier) Model {
	m.querier = q
	return m
}

// queryOverlayPrefill derives a sensible starter query based on the
// active tab. The Collections tab with a selected row gets a 5-doc
// projection of that collection; anywhere else gets blank.
func (m Model) queryOverlayPrefill() string {
	if m.tab != tabCollections {
		return ""
	}
	cols := m.state.P2PCollections[model.LocalEndpoint]
	idx := m.selectedRow[tabCollections]
	if idx < 0 || idx >= len(cols) {
		return ""
	}
	return fmt.Sprintf("query { %s(limit: 5) { _docID } }", cols[idx])
}

// tabHasSelection is true for tabs whose ↑/↓ moves a selectedRow
// marker; false for read-only bodies where arrows scroll instead.
func tabHasSelection(t tab) bool {
	switch t {
	case tabPeers, tabReplicators, tabCollections:
		return true
	}
	return false
}

// activeViewport is a nil-safe helper for the current tab's viewport.
// Returns nil if View hasn't rendered the tab yet (the viewport map
// is populated lazily on first render).
func (m *Model) activeViewport() *viewport.Model {
	if m.viewports == nil {
		return nil
	}
	return m.viewports[m.tab]
}

// scrollActive moves the active tab's viewport by `lines` rows. No-op
// when the viewport isn't built yet (a key fired before first render).
func (m *Model) scrollActive(lines int) {
	vp := m.activeViewport()
	if vp == nil {
		return
	}
	if lines > 0 {
		vp.ScrollDown(lines)
	} else if lines < 0 {
		vp.ScrollUp(-lines)
	}
}

// ensureViewport returns the tab's viewport, creating it if needed
// and applying the latest width/height without resetting YOffset. The
// returned pointer is stable across calls — callers (View, key
// handlers, mouse handler) can persist their own references safely.
func (m *Model) ensureViewport(t tab, width, height int) *viewport.Model {
	if m.viewports == nil {
		// Defensive — New() initialises this; only nil for callers
		// that constructed a Model{} literal.
		m.viewports = map[tab]*viewport.Model{}
	}
	vp, ok := m.viewports[t]
	if !ok {
		v := viewport.New(width, height)
		vp = &v
		m.viewports[t] = vp
		return vp
	}
	if vp.Width != width || vp.Height != height {
		// Preserve YOffset: resize via direct field assignment instead
		// of viewport.New (which would zero internal state).
		vp.Width = width
		vp.Height = height
	}
	return vp
}

// CollectionSampleMsg delivers a freshly-fetched batch of document
// IDs for one collection on the local node. Produced by main.go's
// per-tick fetch goroutine (Phase C).
type CollectionSampleMsg struct {
	Collection string
	Docs       []string
	Err        error
	At         time.Time
}

// CollectionSample is the Model's view of a delivered sample.
type CollectionSample struct {
	Docs []string
	Err  error
	At   time.Time
}

// New constructs a Model with no Actions adapters. Mutating keys
// (c/d/a/s/u) become no-ops; the TUI is read-only. Kept for tests
// that don't care about mutations.
func New() Model {
	return Model{
		selectedRow:       map[tab]int{},
		actionsByEndpoint: map[model.EndpointID]actions.Actions{},
		tick:              defaultTick,
		now:               time.Now,
		// viewports is initialised here so the lazily-mutated-by-View
		// path actually propagates. Model is a value type and value
		// receivers can't write through to the caller's copy unless the
		// field is a reference (a map / slice / pointer) shared across
		// copies — initialising once at New() time gives us that.
		viewports: map[tab]*viewport.Model{},
	}
}

// NewWithActions wires the model to a single mutating-ops adapter for
// the local endpoint. Kept for callers/tests that only need the local
// embedded node — equivalent to NewWithActionsByEndpoint with one entry
// keyed under model.LocalEndpoint.
func NewWithActions(a actions.Actions) Model {
	m := New()
	if a != nil {
		m.actionsByEndpoint[model.LocalEndpoint] = a
	}
	return m
}

// NewWithActionsByEndpoint wires per-endpoint Actions adapters into a
// fresh Model. Mutations on a row routed through the row's owning
// endpoint look the adapter up here.
func NewWithActionsByEndpoint(byEndpoint map[model.EndpointID]actions.Actions) Model {
	m := New()
	for id, a := range byEndpoint {
		if a != nil {
			m.actionsByEndpoint[id] = a
		}
	}
	return m
}

// clearResultMsg is sent by a tea.Tick to drop the status-bar result
// after a short timeout.
type clearResultMsg struct{}

// Layout helpers (v0.0.7 mouse). These mirror View()'s structure so a
// MouseMsg can be mapped to (tab, row). Kept package-private but
// accessible to tests in the same package.

// tabBarRow returns the Y position of the tab-label row in the
// rendered View. Row 0 is the header; if lastResult is shown, that
// adds one row before the tab bar.
func tabBarRow(m Model) int {
	if m.lastResult != nil {
		return 2
	}
	return 1
}

// bodyTopRow is the first Y row occupied by the active tab's body
// (immediately after tab bar + blank separator).
func bodyTopRow(m Model) int { return tabBarRow(m) + 2 }

// tabSpan returns the [start, end) column range of the i'th tab
// label as rendered by View. Format is `[N] LABEL`, separators
// between tabs are two spaces. Out-of-range i returns (0, 0).
func tabSpan(i int) (int, int) {
	if i < 0 || i >= len(tabLabels) {
		return 0, 0
	}
	col := 0
	for k, label := range tabLabels {
		segWidth := 4 + len(label) // "[N] " + label
		if k == i {
			return col, col + segWidth
		}
		col += segWidth + 2 // separator
	}
	return 0, 0
}

// WithTick returns a copy of the Model configured with the given snapshot
// interval — used to scale the stale threshold (3*tick).
func (m Model) WithTick(d time.Duration) Model {
	m.tick = d
	return m
}

// WithMetrics wires a *metrics.Registry into the model. The reducer's
// MergeComplete / Update branches Observe into it; the Progress tab
// reads back via Snapshot. Pass nil (or just don't call this) to keep
// the tab in its empty-state mode — useful for tests that don't
// exercise the rate path.
func (m Model) WithMetrics(r *metrics.Registry) Model {
	m.metrics = r
	return m
}

// WithMetricsSnapshot wires the OTel scraper's Snapshot into the
// Model. The Snapshot is written to from a goroutine main.go spawns;
// the Metrics tab's renderer reads it under that snapshot's mutex.
// Pass a non-nil *otel.Snapshot to enable the Metrics tab.
func (m Model) WithMetricsSnapshot(snap *otel.Snapshot) Model {
	m.otelSamples = snap
	return m
}

// withClock is a test-only knob to inject a deterministic clock.
func (m Model) withClock(now func() time.Time) Model {
	m.now = now
	return m
}

func (m Model) Init() tea.Cmd {
	return scheduleStaleCheck(m.tick)
}

func scheduleStaleCheck(tick time.Duration) tea.Cmd {
	if tick <= 0 {
		tick = defaultTick
	}
	return tea.Tick(tick, func(time.Time) tea.Msg { return StaleCheckMsg{} })
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// v0.0.8 query overlay short-circuit. While the overlay is open it
	// owns the keyboard + mouse. Non-input messages (snapshots,
	// metrics) still flow to the underlying reducer so background
	// data keeps refreshing.
	if m.query != nil {
		switch msg := msg.(type) {
		case tea.KeyMsg, tea.MouseMsg:
			cmd, keepOpen := m.query.Update(msg, m.querier, m.now)
			if !keepOpen {
				m.query = nil
			}
			return m, cmd
		case QuerySubmitMsg:
			// Synchronous submit so tests (and the production
			// ctrl+enter path with its inline 15s timeout) see the
			// result reflected immediately in the next View().
			if m.querier != nil {
				cmd := m.query.Submit(m.querier, m.now)
				if cmd != nil {
					if result, ok := cmd().(queryResultMsg); ok {
						m.query.ApplyResult(result)
					}
				}
			}
			return m, nil
		case queryResultMsg:
			m.query.ApplyResult(msg)
			return m, nil
		}
	}

	// Modal short-circuit: while a modal is up, every key event flows
	// into it. Other messages (snapshots, events, ResultMsg) still flow
	// into the main reducer so the background loop keeps working.
	if m.modal != nil {
		if km, ok := msg.(tea.KeyMsg); ok {
			updated, cmd := m.modal.Update(km)
			if updated.Done() {
				m.modal = nil
			} else {
				m.modal = &updated
			}
			return m, cmd
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tea.MouseMsg:
		// v0.0.8 mouse wheel: delegate to the active tab's viewport so
		// scrolling Just Works in the same body region the click
		// handlers operate on.
		if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
			if vp := m.activeViewport(); vp != nil {
				updated, cmd := vp.Update(tea.MouseMsg(msg))
				m.viewports[m.tab] = &updated
				return m, cmd
			}
			return m, nil
		}
		// v0.0.7 mouse: left-press on the tab bar switches tabs;
		// left-press elsewhere is interpreted as a body-row click and
		// updates selectedRow for the active tab. Right/middle and
		// non-press actions are ignored — release/motion would just
		// re-fire the same select.
		if msg.Button != tea.MouseButtonLeft || msg.Action != tea.MouseActionPress {
			return m, nil
		}
		if msg.Y == tabBarRow(m) {
			for i := range tabLabels {
				lo, hi := tabSpan(i)
				if msg.X >= lo && msg.X < hi {
					m.tab = tab(i)
					return m, nil
				}
			}
			return m, nil
		}
		if msg.Y >= bodyTopRow(m) {
			rowIdx := msg.Y - bodyTopRow(m)
			n := m.rowCount(m.tab)
			if n > 0 && rowIdx >= 0 && rowIdx < n {
				if m.selectedRow == nil {
					m.selectedRow = map[tab]int{}
				}
				m.selectedRow[m.tab] = rowIdx
			}
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "1":
			m.tab = tabOverview
		case "2":
			m.tab = tabPeers
		case "3":
			m.tab = tabReplicators
		case "4":
			m.tab = tabTopology
		case "5":
			m.tab = tabEvents
		case "6":
			m.tab = tabCollections
		case "7":
			m.tab = tabProgress
		case "8":
			m.tab = tabMetrics
		case "down", "j":
			if tabHasSelection(m.tab) {
				m.moveSelection(+1)
			} else {
				m.scrollActive(+1)
			}
		case "up", "k":
			if tabHasSelection(m.tab) {
				m.moveSelection(-1)
			} else {
				m.scrollActive(-1)
			}
		case "pgdown", "pgdn":
			m.scrollActive(+5)
		case "pgup":
			m.scrollActive(-5)
		case "home":
			if vp := m.activeViewport(); vp != nil {
				vp.GotoTop()
			}
		case "end":
			if vp := m.activeViewport(); vp != nil {
				vp.GotoBottom()
			}
		case "c":
			if m.tab == tabPeers && m.actionsFor(model.LocalEndpoint) != nil {
				m.openConnectModal()
			}
		case "d":
			if cmd := m.handleDeleteKey(); cmd != nil {
				return m, cmd
			}
		case "a":
			if m.tab == tabReplicators && m.actionsFor(model.LocalEndpoint) != nil {
				m.openAddReplicatorModal()
			}
		case "s":
			if m.tab == tabCollections && m.actionsFor(model.LocalEndpoint) != nil {
				m.openSubscribeModal()
			}
		case "u":
			if m.tab == tabCollections && m.actionsFor(model.LocalEndpoint) != nil {
				if cmd := m.handleUnsubscribeKey(); cmd != nil {
					return m, cmd
				}
			}
		case "?":
			if m.querier != nil {
				prefill := m.queryOverlayPrefill()
				w, h := m.width, m.height
				if w <= 0 {
					w = 80
				}
				if h <= 0 {
					h = 24
				}
				ov := NewQueryOverlay(w, h, prefill)
				m.query = ov
			}
		}
		return m, nil

	case actions.ResultMsg:
		m.lastResult = &msg
		entry := model.EventEntry{
			Name:    msg.Op,
			At:      msg.At,
			Summary: resultSummary(msg),
		}
		m.state = m.state.AppendEvent(entry)
		return m, tea.Tick(3*time.Second, func(time.Time) tea.Msg { return clearResultMsg{} })

	case clearResultMsg:
		m.lastResult = nil
		return m, nil

	case snapshot.SnapshotMsg:
		m.state = m.state.ApplySnapshot(msg.Endpoint, msg.Snap)
		if msg.Identity.PeerID != "" {
			m.state = m.state.SetIdentity(msg.Endpoint, msg.Identity)
		}
		// Classify any transport / HTTP-status error into an EndpointStatus
		// so the Overview tab can render the right icon. A clean snapshot
		// clears any prior error and snaps the endpoint back to OK.
		if msg.Err != nil {
			status := remote.ClassifyError(msg.Err)
			if status == model.EndpointOK {
				// classifier didn't recognize the error; still mark
				// unreachable so the user sees that something broke.
				status = model.EndpointUnreachable
			}
			m.state = m.state.SetEndpointStatus(msg.Endpoint, status, msg.Err.Error())
		} else {
			m.state = m.state.SetEndpointStatus(msg.Endpoint, model.EndpointOK, "")
		}
		return m, nil

	case events.PeerJoinedMsg:
		m.state = m.state.ApplyPeerConnected(msg.PeerID, "", msg.At)
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "peer-joined", At: msg.At, Summary: msg.PeerID + " topic=" + msg.Topic,
		})
		return m, nil

	case events.PeerLeftMsg:
		m.state = m.state.ApplyPeerDisconnected(msg.PeerID, msg.At)
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "peer-left", At: msg.At, Summary: msg.PeerID + " topic=" + msg.Topic,
		})
		return m, nil

	case events.MergeCompleteMsg:
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "merge-complete", At: msg.At,
			Summary: fmt.Sprintf("%s in %s from %s", msg.DocID, msg.CollectionID, msg.FromPeer),
		})
		// Attribute the merge to the endpoint that received it (ByPeer).
		// Unknown peers (e.g. a remote node we haven't snapshotted yet)
		// fall back to LocalEndpoint so the rate isn't silently dropped.
		if m.metrics != nil {
			ep := model.LocalEndpoint
			if e, ok := endpointByPeerID(m.state)[msg.ByPeer]; ok {
				ep = e.ID
			}
			m.metrics.Observe(metrics.Key{Endpoint: ep, Collection: msg.CollectionID}, msg.At)
		}
		return m, nil

	case events.UpdateMsg:
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "update", At: msg.At,
			Summary: fmt.Sprintf("%s in %s", msg.DocID, msg.CollectionID),
		})
		// UpdateMsg comes from the local node's own write path, so we
		// always attribute it to LocalEndpoint.
		if m.metrics != nil {
			m.metrics.Observe(metrics.Key{Endpoint: model.LocalEndpoint, Collection: msg.CollectionID}, msg.At)
		}
		return m, nil

	case StaleCheckMsg:
		m.state = applyStaleCheck(m.state, m.now(), m.tick)
		return m, scheduleStaleCheck(m.tick)

	case events.ReplicationFailureMsg:
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "replicator-failure", At: msg.At,
			Summary: fmt.Sprintf("%s doc=%s", msg.PeerID, msg.DocID),
		})
		return m, nil

	case CollectionSampleMsg:
		if m.collectionSamples == nil {
			m.collectionSamples = map[string]CollectionSample{}
		}
		m.collectionSamples[msg.Collection] = CollectionSample{
			Docs: append([]string(nil), msg.Docs...),
			Err:  msg.Err,
			At:   msg.At,
		}
		return m, nil

	case otel.MetricsMsg:
		// The scraper goroutine writes to its Snapshot directly, but
		// it also sends a MetricsMsg through the program so the UI
		// repaints on each scrape. If no snapshot is wired we drop
		// the message — the user didn't ask for metrics.
		if m.otelSamples != nil {
			m.otelSamples.Apply(msg)
		}
		return m, nil
	}
	return m, nil
}

// actionsFor returns the Actions adapter registered for the given
// endpoint, or nil if none.
func (m Model) actionsFor(id model.EndpointID) actions.Actions {
	if m.actionsByEndpoint == nil {
		return nil
	}
	return m.actionsByEndpoint[id]
}

// resultSummary builds the human-readable string for a ResultMsg, used
// in both the appended EventEntry and the status-bar overlay.
func resultSummary(r actions.ResultMsg) string {
	if r.OK {
		return fmt.Sprintf("%s @%s OK", r.Op, r.Endpoint)
	}
	if r.Err != nil {
		return fmt.Sprintf("%s @%s err: %v", r.Op, r.Endpoint, r.Err)
	}
	return fmt.Sprintf("%s @%s failed", r.Op, r.Endpoint)
}

// runActionCmd wraps a mutating op so it executes in a goroutine and
// emits a ResultMsg back through Update. The endpoint argument lets
// row-based mutations attribute the op to the row's owning endpoint;
// modal-initiated mutations pass model.LocalEndpoint.
func runActionCmd(op string, endpoint model.EndpointID, fn func(ctx context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := fn(ctx)
		return actions.ResultMsg{
			Op:       op,
			Endpoint: endpoint,
			OK:       err == nil,
			Err:      err,
			At:       time.Now(),
		}
	}
}

func (m *Model) openConnectModal() {
	mo := NewModal("Connect peer (local)", []Field{
		{Key: "addr", Label: "Multiaddr", Placeholder: "/ip4/.../tcp/.../p2p/..."},
	}, func(v map[string]string) tea.Cmd {
		addr := v["addr"]
		a := m.actionsFor(model.LocalEndpoint)
		if addr == "" || a == nil {
			return nil
		}
		return runActionCmd("connect", model.LocalEndpoint, func(ctx context.Context) error {
			return a.Connect(ctx, []string{addr})
		})
	})
	m.modal = &mo
}

func (m *Model) openAddReplicatorModal() {
	mo := NewModal("Add Replicator (local)", []Field{
		{Key: "addr", Label: "Target multiaddr", Placeholder: "/ip4/.../tcp/.../p2p/..."},
		{Key: "collections", Label: "Collections (csv, blank for all)"},
	}, func(v map[string]string) tea.Cmd {
		addr := v["addr"]
		a := m.actionsFor(model.LocalEndpoint)
		if addr == "" || a == nil {
			return nil
		}
		cols := splitCSV(v["collections"])
		return runActionCmd("add-replicator", model.LocalEndpoint, func(ctx context.Context) error {
			return a.AddReplicator(ctx, []string{addr}, cols)
		})
	})
	m.modal = &mo
}

func (m *Model) openSubscribeModal() {
	mo := NewModal("Subscribe Collection (local)", []Field{
		{Key: "id", Label: "Collection ID"},
	}, func(v map[string]string) tea.Cmd {
		id := v["id"]
		a := m.actionsFor(model.LocalEndpoint)
		if id == "" || a == nil {
			return nil
		}
		return runActionCmd("subscribe", model.LocalEndpoint, func(ctx context.Context) error {
			return a.AddP2PCollections(ctx, []string{id})
		})
	})
	m.modal = &mo
}

// handleDeleteKey routes the 'd' key to the right Actions method based
// on which tab is active and what row is selected. The Actions adapter
// for the row's owning endpoint is looked up at call time so v0.0.3's
// multi-endpoint world routes per row, not always to local.
func (m *Model) handleDeleteKey() tea.Cmd {
	switch m.tab {
	case tabPeers:
		p, ep := m.selectedPeer()
		if p == nil {
			return nil
		}
		a := m.actionsFor(ep)
		if a == nil {
			return nil
		}
		addr := p.Multiaddr
		if addr == "" {
			addr = p.PeerID
		}
		return runActionCmd("disconnect", ep, func(ctx context.Context) error {
			return a.Disconnect(ctx, []string{addr})
		})
	case tabReplicators:
		r, ep := m.selectedReplicator()
		if r == nil {
			return nil
		}
		a := m.actionsFor(ep)
		if a == nil {
			return nil
		}
		id := r.PeerID
		cols := append([]string(nil), r.Collections...)
		return runActionCmd("delete-replicator", ep, func(ctx context.Context) error {
			return a.DeleteReplicator(ctx, id, cols)
		})
	}
	return nil
}

func (m *Model) handleUnsubscribeKey() tea.Cmd {
	cols := m.state.P2PCollections[model.LocalEndpoint]
	idx := m.selectedRow[tabCollections]
	if idx < 0 || idx >= len(cols) {
		return nil
	}
	name := cols[idx]
	a := m.actionsFor(model.LocalEndpoint)
	if a == nil {
		return nil
	}
	return runActionCmd("unsubscribe", model.LocalEndpoint, func(ctx context.Context) error {
		return a.DeleteP2PCollections(ctx, []string{name})
	})
}

// selectedPeer returns the PeerView at selectedRow[tabPeers] and the
// EndpointID that owns it. Iterates endpoints in the same order
// viewPeers does so visual position matches selection index.
func (m *Model) selectedPeer() (*model.PeerView, model.EndpointID) {
	target := m.selectedRow[tabPeers]
	idx := 0
	for _, e := range m.state.Endpoints {
		peers := m.state.Peers[e.ID]
		for _, id := range sortedPeerIDs(peers) {
			if idx == target {
				p := peers[id]
				return &p, e.ID
			}
			idx++
		}
	}
	return nil, ""
}

// selectedReplicator returns the ReplicatorView at
// selectedRow[tabReplicators] and the EndpointID that owns it.
func (m *Model) selectedReplicator() (*model.ReplicatorView, model.EndpointID) {
	target := m.selectedRow[tabReplicators]
	idx := 0
	for _, e := range m.state.Endpoints {
		reps := m.state.Replicators[e.ID]
		ids := make([]string, 0, len(reps))
		for id := range reps {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			if idx == target {
				r := reps[id]
				return &r, e.ID
			}
			idx++
		}
	}
	return nil, ""
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// rowCount returns the number of selectable rows in the active tab. Used
// to clamp selectedRow as snapshots add/remove rows.
func (m Model) rowCount(t tab) int {
	switch t {
	case tabPeers:
		n := 0
		for _, e := range m.state.Endpoints {
			n += len(m.state.Peers[e.ID])
		}
		return n
	case tabReplicators:
		n := 0
		for _, e := range m.state.Endpoints {
			n += len(m.state.Replicators[e.ID])
		}
		return n
	case tabCollections:
		return len(m.state.P2PCollections[model.LocalEndpoint])
	default:
		return 0
	}
}

// moveSelection adjusts selectedRow[m.tab] by delta within [0, rowCount).
// Out-of-range moves are clamped, not wrapped — predictable for keyboard
// navigation.
func (m *Model) moveSelection(delta int) {
	if m.selectedRow == nil {
		m.selectedRow = map[tab]int{}
	}
	n := m.rowCount(m.tab)
	if n == 0 {
		m.selectedRow[m.tab] = 0
		return
	}
	cur := m.selectedRow[m.tab] + delta
	if cur < 0 {
		cur = 0
	}
	if cur >= n {
		cur = n - 1
	}
	m.selectedRow[m.tab] = cur
}

// applyStaleCheck downgrades any endpoint that is currently OK and whose
// LastSnapshotAt is older than 3*tick to EndpointStale. Endpoints in
// non-OK states (Unreachable / Unauthorized / P2PDisabled) are left alone:
// those are stronger signals than "stale" and shouldn't be overridden by
// the timer. An endpoint that has never produced a snapshot (zero time)
// also stays put — it just hasn't been polled yet.
func applyStaleCheck(s model.State, now time.Time, tick time.Duration) model.State {
	threshold := 3 * tick
	for _, e := range s.Endpoints {
		if e.Status != model.EndpointOK {
			continue
		}
		if e.LastSnapshotAt.IsZero() {
			continue
		}
		if now.Sub(e.LastSnapshotAt) >= threshold {
			s = s.SetEndpointStatus(e.ID, model.EndpointStale, "no snapshot in 3 ticks")
		}
	}
	return s
}

var (
	tabActiveStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")).Underline(true)
	tabInactiveStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	headerStyle        = lipgloss.NewStyle().Bold(true)
	dimStyle           = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	staleEndpointStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	badEndpointStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
)

func formatAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}

func (m Model) View() string {
	// v0.0.8 overlay short-circuit. When open, the overlay owns the
	// screen — the underlying tab body would just look like noise
	// beside the query input + result viewport.
	if m.query != nil {
		return m.query.View()
	}

	var b strings.Builder

	b.WriteString(headerStyle.Render("defra-control"))
	b.WriteString("  ")
	b.WriteString(dimStyle.Render("PeerID: " + shortPeer(m.state.LocalIdentity().PeerID)))
	b.WriteString("  ")
	b.WriteString(dimStyle.Render(fmt.Sprintf("peers %d  reps %d", m.state.PeerCount(), m.state.ReplicatorCount())))
	b.WriteString("\n")
	if m.lastResult != nil {
		b.WriteString(dimStyle.Render(resultSummary(*m.lastResult)))
		b.WriteString("\n")
	}

	for i, label := range tabLabels {
		if i > 0 {
			b.WriteString("  ")
		}
		if tab(i) == m.tab {
			b.WriteString(tabActiveStyle.Render(fmt.Sprintf("[%d] %s", i+1, label)))
		} else {
			b.WriteString(tabInactiveStyle.Render(fmt.Sprintf("[%d] %s", i+1, label)))
		}
	}
	b.WriteString("\n\n")

	width := m.width
	if width <= 0 {
		width = 80
	}
	bodyHeight := m.height - 6
	if bodyHeight < 8 {
		bodyHeight = 8
	}

	if m.modal != nil {
		b.WriteString(m.modal.View())
		b.WriteString("\n")
		b.WriteString(dimStyle.Render("q quit · 1-6 tab · ↑/↓ select · c connect · d disconnect · a add · s subscribe · u unsubscribe"))
		return b.String()
	}

	var body string
	switch m.tab {
	case tabOverview:
		body = viewOverviewAt(m.state, width, m.now())
	case tabPeers:
		body = viewPeers(m.state, m.selectedRow[tabPeers])
	case tabReplicators:
		body = viewReplicators(m.state, m.selectedRow[tabReplicators])
	case tabTopology:
		body = RenderTopology(width, bodyHeight, m.state)
	case tabEvents:
		body = viewEvents(m.state, bodyHeight)
	case tabCollections:
		body = viewCollections(m.state, m.selectedRow[tabCollections], m.collectionSamples)
	case tabProgress:
		body = viewProgress(m, bodyHeight)
	case tabMetrics:
		body = viewMetrics(m.otelSamples, bodyHeight)
	}
	vp := m.ensureViewport(m.tab, width, bodyHeight)
	vp.SetContent(body)
	b.WriteString(vp.View())

	b.WriteString("\n")
	b.WriteString(dimStyle.Render("q quit · 1-8 tab · ↑/↓ select · c connect · d disconnect · a add · s subscribe · u unsubscribe"))
	return b.String()
}

// viewOverviewAt renders the Overview tab. It takes an explicit clock so
// the "age" column is deterministic when called from tests; the production
// View path passes m.now (which is time.Now by default).
func viewOverviewAt(s model.State, width int, now time.Time) string {
	var b strings.Builder
	if len(s.Endpoints) == 0 {
		return dimStyle.Render("(no endpoints registered)\n")
	}
	fmt.Fprintln(&b, "endpoint     status        peers  reps  age      identity")
	for _, e := range s.Endpoints {
		peers := len(s.Peers[e.ID])
		reps := len(s.Replicators[e.ID])
		age := "-"
		if !e.LastSnapshotAt.IsZero() {
			age = formatAge(now.Sub(e.LastSnapshotAt))
		}
		row := fmt.Sprintf("%-12s %-13s %-6d %-5d %-8s %s",
			e.Label, e.Status.String(), peers, reps, age, shortPeer(e.Identity.PeerID))
		switch e.Status {
		case model.EndpointStale:
			b.WriteString(staleEndpointStyle.Render(row))
		case model.EndpointUnreachable, model.EndpointUnauthorized, model.EndpointP2PDisabled:
			b.WriteString(badEndpointStyle.Render(row))
		default:
			b.WriteString(row)
		}
		b.WriteString("\n")
	}

	if local := s.Endpoint(model.LocalEndpoint); local != nil {
		fmt.Fprintln(&b)
		fmt.Fprintf(&b, "Local PeerID: %s\n", local.Identity.PeerID)
		fmt.Fprintf(&b, "Listening:    %s\n", strings.Join(local.Identity.Multiaddrs, ", "))
		fmt.Fprintf(&b, "P2P collections (local): %s\n", strings.Join(s.P2PCollections[model.LocalEndpoint], ", "))
		if !local.LastSnapshotAt.IsZero() {
			fmt.Fprintf(&b, "Last snapshot: %s\n", local.LastSnapshotAt.Format("15:04:05"))
		}
	}
	return b.String()
}

func viewPeers(s model.State, selected int) string {
	if s.PeerCount() == 0 {
		return dimStyle.Render("(no peers connected)\n")
	}
	var b strings.Builder
	rowIdx := 0
	for _, e := range s.Endpoints {
		peers := s.Peers[e.ID]
		if len(peers) == 0 {
			continue
		}
		fmt.Fprintf(&b, "== %s (%d) ==\n", e.Label, len(peers))
		fmt.Fprintln(&b, "  PeerID                                  Multiaddr                              ConnectedAt")
		for _, id := range sortedPeerIDs(peers) {
			p := peers[id]
			fmt.Fprintf(&b, "%s%-40s%-40s%s\n",
				rowMarker(rowIdx, selected),
				shortPeer(p.PeerID), p.Multiaddr, p.ConnectedAt.Format("15:04:05"))
			rowIdx++
		}
		fmt.Fprintln(&b)
	}
	return b.String()
}

// rowMarker returns "▶ " for the currently-selected row and "  " otherwise.
// Two-cell width keeps column alignment intact.
func rowMarker(row, selected int) string {
	if row == selected {
		return "▶ "
	}
	return "  "
}

func viewReplicators(s model.State, selected int) string {
	if s.ReplicatorCount() == 0 {
		return dimStyle.Render("(no replicators configured)\n")
	}
	var b strings.Builder
	rowIdx := 0
	for _, e := range s.Endpoints {
		reps := s.Replicators[e.ID]
		if len(reps) == 0 {
			continue
		}
		fmt.Fprintf(&b, "== %s (%d) ==\n", e.Label, len(reps))
		fmt.Fprintln(&b, "  Target                                  Status    Collections")
		ids := make([]string, 0, len(reps))
		for id := range reps {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			r := reps[id]
			fmt.Fprintf(&b, "%s%-40s%-10s%s\n",
				rowMarker(rowIdx, selected),
				shortPeer(r.PeerID), r.Status.String(), strings.Join(r.Collections, ","))
			rowIdx++
		}
		fmt.Fprintln(&b)
	}
	return b.String()
}

func viewCollections(s model.State, selected int, samples map[string]CollectionSample) string {
	cols := s.P2PCollections[model.LocalEndpoint]
	if len(cols) == 0 {
		return dimStyle.Render("(empty)\n")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "== local (%d) ==\n", len(cols))
	schemas := s.Schemas[model.LocalEndpoint]
	for i, c := range cols {
		fmt.Fprintf(&b, "%s%s\n", rowMarker(i, selected), c)
		if i != selected {
			continue
		}
		// Schema fields.
		def, ok := schemas[c]
		if !ok || len(def.Fields) == 0 {
			b.WriteString(dimStyle.Render("    (schema not loaded yet)\n"))
		} else {
			for _, f := range def.Fields {
				kind := f.Kind
				if kind == "" {
					kind = "?"
				}
				fmt.Fprintf(&b, "    %-16s %s\n", f.Name, dimStyle.Render(kind))
			}
		}
		// Document sample (v0.0.7). Only the selected row gets the
		// sample render — keeps the tab readable when several
		// collections are subscribed.
		if sample, ok := samples[c]; ok {
			if sample.Err != nil {
				fmt.Fprintf(&b, "    %s\n", dimStyle.Render("(sample error: "+sample.Err.Error()+")"))
			} else {
				fmt.Fprintf(&b, "    %s\n", dimStyle.Render(fmt.Sprintf("%d docs (latest %d):", len(sample.Docs), len(sample.Docs))))
				for _, id := range sample.Docs {
					fmt.Fprintf(&b, "      %s\n", id)
				}
			}
		} else {
			fmt.Fprintf(&b, "    %s\n", dimStyle.Render("(sampling…)"))
		}
	}
	return b.String()
}

func viewEvents(s model.State, height int) string {
	if len(s.Events) == 0 {
		return dimStyle.Render("(no events yet — if you ran 'make stream-up' and --subscribe, check defra-control.log for 'events: bus delivered' lines; consider --auto-replicate-from seed)\n")
	}
	start := 0
	if len(s.Events) > height {
		start = len(s.Events) - height
	}
	var b strings.Builder
	for _, e := range s.Events[start:] {
		fmt.Fprintf(&b, "%s  %-20s  %s\n", e.At.Format("15:04:05"), e.Name, e.Summary)
	}
	return b.String()
}
