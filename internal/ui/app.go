package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	tea "github.com/charmbracelet/bubbletea"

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
}

func New() Model { return Model{selectedRow: map[tab]int{}} }

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
		}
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
