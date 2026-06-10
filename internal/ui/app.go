package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/edjroz/defra-control/internal/events"
	"github.com/edjroz/defra-control/internal/model"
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
)

var tabLabels = [...]string{"Overview", "Peers", "Replicators", "Topology", "Events"}

// StaleCheckMsg is the periodic message the Model schedules to scan
// endpoints and demote any that have missed too many snapshots.
type StaleCheckMsg struct{}

// defaultTick is what the Model assumes for stale-detection if WithTick is
// not called. Kept in sync with main.go's --tick default.
const defaultTick = 2 * time.Second

type Model struct {
	state  model.State
	tab    tab
	width  int
	height int

	tick  time.Duration   // snapshot interval; we mark stale at 3*tick
	now   func() time.Time // injectable clock for tests
}

func New() Model {
	return Model{
		tick: defaultTick,
		now:  time.Now,
	}
}

// WithTick returns a copy of the Model configured with the given snapshot
// interval — used to scale the stale threshold (3*tick).
func (m Model) WithTick(d time.Duration) Model {
	m.tick = d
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
		return m, nil

	case events.UpdateMsg:
		m.state = m.state.AppendEvent(model.EventEntry{
			Name: "update", At: msg.At,
			Summary: fmt.Sprintf("%s in %s", msg.DocID, msg.CollectionID),
		})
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
	}
	return m, nil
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
		b.WriteString(viewOverviewAt(m.state, width, m.now()))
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

func viewPeers(s model.State) string {
	if s.PeerCount() == 0 {
		return dimStyle.Render("(no peers connected)\n")
	}
	var b strings.Builder
	for _, e := range s.Endpoints {
		peers := s.Peers[e.ID]
		if len(peers) == 0 {
			continue
		}
		fmt.Fprintf(&b, "== %s (%d) ==\n", e.Label, len(peers))
		fmt.Fprintln(&b, "PeerID                                  Multiaddr                              ConnectedAt")
		for _, id := range sortedPeerIDs(peers) {
			p := peers[id]
			fmt.Fprintf(&b, "%-40s%-40s%s\n", shortPeer(p.PeerID), p.Multiaddr, p.ConnectedAt.Format("15:04:05"))
		}
		fmt.Fprintln(&b)
	}
	return b.String()
}

func viewReplicators(s model.State) string {
	if s.ReplicatorCount() == 0 {
		return dimStyle.Render("(no replicators configured)\n")
	}
	var b strings.Builder
	for _, e := range s.Endpoints {
		reps := s.Replicators[e.ID]
		if len(reps) == 0 {
			continue
		}
		fmt.Fprintf(&b, "== %s (%d) ==\n", e.Label, len(reps))
		fmt.Fprintln(&b, "Target                                  Status    Collections")
		ids := make([]string, 0, len(reps))
		for id := range reps {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			r := reps[id]
			fmt.Fprintf(&b, "%-40s%-10s%s\n", shortPeer(r.PeerID), r.Status.String(), strings.Join(r.Collections, ","))
		}
		fmt.Fprintln(&b)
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
