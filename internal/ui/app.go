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
)

var tabLabels = [...]string{"Overview", "Peers", "Replicators", "Topology", "Events"}

type Model struct {
	state  model.State
	tab    tab
	width  int
	height int
}

func New() Model { return Model{} }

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
		}
		return m, nil

	case snapshot.SnapshotMsg:
		m.state = m.state.ApplySnapshot(msg.Snap).SetIdentity(msg.Identity)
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
	b.WriteString(dimStyle.Render("PeerID: " + shortPeer(m.state.Identity.PeerID)))
	b.WriteString("  ")
	b.WriteString(dimStyle.Render(fmt.Sprintf("peers %d  reps %d", len(m.state.Peers), len(m.state.Replicators))))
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
		b.WriteString(viewPeers(m.state))
	case tabReplicators:
		b.WriteString(viewReplicators(m.state))
	case tabTopology:
		b.WriteString(RenderTopology(width, bodyHeight, m.state))
	case tabEvents:
		b.WriteString(viewEvents(m.state, bodyHeight))
	}

	b.WriteString("\n")
	b.WriteString(dimStyle.Render("q quit · r refresh · 1-5 switch tab"))
	return b.String()
}

func viewOverview(s model.State, width int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "PeerID:     %s\n", s.Identity.PeerID)
	fmt.Fprintf(&b, "Listening:  %s\n", strings.Join(s.Identity.Multiaddrs, ", "))
	fmt.Fprintf(&b, "Peers:      %d\n", len(s.Peers))
	fmt.Fprintf(&b, "Replicators:%d\n", len(s.Replicators))
	fmt.Fprintf(&b, "P2P collections: %s\n", strings.Join(s.P2PCollections, ", "))
	if !s.LastSnapshotAt.IsZero() {
		fmt.Fprintf(&b, "Last snapshot: %s\n", s.LastSnapshotAt.Format("15:04:05"))
	}
	return b.String()
}

func viewPeers(s model.State) string {
	var b strings.Builder
	if len(s.Peers) == 0 {
		return dimStyle.Render("(no peers connected)\n")
	}
	fmt.Fprintln(&b, "PeerID                                  Multiaddr                              ConnectedAt")
	for _, id := range sortedPeerIDs(s.Peers) {
		p := s.Peers[id]
		fmt.Fprintf(&b, "%-40s%-40s%s\n", shortPeer(p.PeerID), p.Multiaddr, p.ConnectedAt.Format("15:04:05"))
	}
	return b.String()
}

func viewReplicators(s model.State) string {
	if len(s.Replicators) == 0 {
		return dimStyle.Render("(no replicators configured)\n")
	}
	var b strings.Builder
	fmt.Fprintln(&b, "Target                                  Status    Collections")
	ids := make([]string, 0, len(s.Replicators))
	for id := range s.Replicators {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := s.Replicators[id]
		fmt.Fprintf(&b, "%-40s%-10s%s\n", shortPeer(r.PeerID), r.Status.String(), strings.Join(r.Collections, ","))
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
