package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/edjroz/defra-control/internal/actions"
	"github.com/edjroz/defra-control/internal/events"
	"github.com/edjroz/defra-control/internal/model"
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
)

var tabLabels = [...]string{"Overview", "Peers", "Replicators", "Topology", "Events", "Collections"}

type Model struct {
	state       model.State
	tab         tab
	width       int
	height      int
	selectedRow map[tab]int
	actions     actions.Actions
	modal       *Modal
	lastResult  *actions.ResultMsg
}

// New constructs a Model with no Actions adapter. Mutating keys (c/d/a/s/u)
// become no-ops; the TUI is read-only. Kept for legacy callers and tests
// that don't care about mutations.
func New() Model { return Model{selectedRow: map[tab]int{}} }

// NewWithActions wires the model to a mutating-ops adapter. v0.0.2 only
// supports a single endpoint (model.LocalEndpoint); Phase C will route
// per row's endpoint.
func NewWithActions(a actions.Actions) Model {
	return Model{selectedRow: map[tab]int{}, actions: a}
}

// clearResultMsg is sent by a tea.Tick to drop the status-bar result
// after a short timeout.
type clearResultMsg struct{}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
		case "down", "j":
			m.moveSelection(+1)
		case "up", "k":
			m.moveSelection(-1)
		case "c":
			if m.tab == tabPeers && m.actions != nil {
				m.openConnectModal()
			}
		case "d":
			if m.actions != nil {
				if cmd := m.handleDeleteKey(); cmd != nil {
					return m, cmd
				}
			}
		case "a":
			if m.tab == tabReplicators && m.actions != nil {
				m.openAddReplicatorModal()
			}
		case "s":
			if m.tab == tabCollections && m.actions != nil {
				m.openSubscribeModal()
			}
		case "u":
			if m.tab == tabCollections && m.actions != nil {
				if cmd := m.handleUnsubscribeKey(); cmd != nil {
					return m, cmd
				}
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
		return m, nil

	case events.UpdateMsg:
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "update", At: msg.At,
			Summary: fmt.Sprintf("%s in %s", msg.DocID, msg.CollectionID),
		})
		return m, nil

	case events.ReplicationFailureMsg:
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "replicator-failure", At: msg.At,
			Summary: fmt.Sprintf("%s doc=%s", msg.PeerID, msg.DocID),
		})
		return m, nil
	}
	return m, nil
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
// emits a ResultMsg back through Update.
func runActionCmd(op string, fn func(ctx context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := fn(ctx)
		return actions.ResultMsg{
			Op:       op,
			Endpoint: model.LocalEndpoint,
			OK:       err == nil,
			Err:      err,
			At:       time.Now(),
		}
	}
}

func (m *Model) openConnectModal() {
	mo := NewModal("Connect peer", []Field{
		{Key: "addr", Label: "Multiaddr", Placeholder: "/ip4/.../tcp/.../p2p/..."},
	}, func(v map[string]string) tea.Cmd {
		addr := v["addr"]
		if addr == "" || m.actions == nil {
			return nil
		}
		a := m.actions
		return runActionCmd("connect", func(ctx context.Context) error {
			return a.Connect(ctx, []string{addr})
		})
	})
	m.modal = &mo
}

func (m *Model) openAddReplicatorModal() {
	mo := NewModal("Add Replicator", []Field{
		{Key: "addr", Label: "Target multiaddr", Placeholder: "/ip4/.../tcp/.../p2p/..."},
		{Key: "collections", Label: "Collections (csv, blank for all)"},
	}, func(v map[string]string) tea.Cmd {
		addr := v["addr"]
		if addr == "" || m.actions == nil {
			return nil
		}
		cols := splitCSV(v["collections"])
		a := m.actions
		return runActionCmd("add-replicator", func(ctx context.Context) error {
			return a.AddReplicator(ctx, []string{addr}, cols)
		})
	})
	m.modal = &mo
}

func (m *Model) openSubscribeModal() {
	mo := NewModal("Subscribe Collection", []Field{
		{Key: "id", Label: "Collection ID"},
	}, func(v map[string]string) tea.Cmd {
		id := v["id"]
		if id == "" || m.actions == nil {
			return nil
		}
		a := m.actions
		return runActionCmd("subscribe", func(ctx context.Context) error {
			return a.AddP2PCollections(ctx, []string{id})
		})
	})
	m.modal = &mo
}

// handleDeleteKey routes the 'd' key to the right Actions method based
// on which tab is active and what row is selected. Returns nil if no
// action is dispatchable (no selection, no Actions adapter).
func (m *Model) handleDeleteKey() tea.Cmd {
	switch m.tab {
	case tabPeers:
		p := m.selectedPeer()
		if p == nil {
			return nil
		}
		addr := p.Multiaddr
		if addr == "" {
			addr = p.PeerID
		}
		a := m.actions
		return runActionCmd("disconnect", func(ctx context.Context) error {
			return a.Disconnect(ctx, []string{addr})
		})
	case tabReplicators:
		r := m.selectedReplicator()
		if r == nil {
			return nil
		}
		a := m.actions
		id := r.PeerID
		cols := append([]string(nil), r.Collections...)
		return runActionCmd("delete-replicator", func(ctx context.Context) error {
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
	a := m.actions
	return runActionCmd("unsubscribe", func(ctx context.Context) error {
		return a.DeleteP2PCollections(ctx, []string{name})
	})
}

// selectedPeer returns the PeerView at selectedRow[tabPeers], iterating
// endpoints in the same order viewPeers does.
func (m *Model) selectedPeer() *model.PeerView {
	target := m.selectedRow[tabPeers]
	idx := 0
	for _, e := range m.state.Endpoints {
		peers := m.state.Peers[e.ID]
		for _, id := range sortedPeerIDs(peers) {
			if idx == target {
				p := peers[id]
				return &p
			}
			idx++
		}
	}
	return nil
}

// selectedReplicator returns the ReplicatorView at selectedRow[tabReplicators].
func (m *Model) selectedReplicator() *model.ReplicatorView {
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
				return &r
			}
			idx++
		}
	}
	return nil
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

var (
	tabActiveStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")).Underline(true)
	tabInactiveStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	headerStyle      = lipgloss.NewStyle().Bold(true)
	dimStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

func (m Model) View() string {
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

	switch m.tab {
	case tabOverview:
		b.WriteString(viewOverview(m.state, width))
	case tabPeers:
		b.WriteString(viewPeers(m.state, m.selectedRow[tabPeers]))
	case tabReplicators:
		b.WriteString(viewReplicators(m.state, m.selectedRow[tabReplicators]))
	case tabTopology:
		b.WriteString(RenderTopology(width, bodyHeight, m.state))
	case tabEvents:
		b.WriteString(viewEvents(m.state, bodyHeight))
	case tabCollections:
		b.WriteString(viewCollections(m.state, m.selectedRow[tabCollections]))
	}

	b.WriteString("\n")
	b.WriteString(dimStyle.Render("q quit · 1-6 tab · ↑/↓ select · c connect · d disconnect · a add · s subscribe · u unsubscribe"))
	return b.String()
}

func viewOverview(s model.State, width int) string {
	var b strings.Builder
	if len(s.Endpoints) == 0 {
		return dimStyle.Render("(no endpoints registered)\n")
	}
	fmt.Fprintln(&b, "endpoint     status        peers  reps  identity")
	for _, e := range s.Endpoints {
		peers := len(s.Peers[e.ID])
		reps := len(s.Replicators[e.ID])
		fmt.Fprintf(&b, "%-12s %-13s %-6d %-5d %s\n",
			e.Label, e.Status.String(), peers, reps, shortPeer(e.Identity.PeerID))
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

func viewCollections(s model.State, selected int) string {
	cols := s.P2PCollections[model.LocalEndpoint]
	if len(cols) == 0 {
		return dimStyle.Render("(empty)\n")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "== local (%d) ==\n", len(cols))
	for i, c := range cols {
		fmt.Fprintf(&b, "%s%s\n", rowMarker(i, selected), c)
	}
	return b.String()
}

func viewEvents(s model.State, height int) string {
	if len(s.Events) == 0 {
		return dimStyle.Render("(no events yet)\n")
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
