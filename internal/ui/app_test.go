package ui

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/edjroz/defra-control/internal/events"
	"github.com/edjroz/defra-control/internal/model"
	"github.com/edjroz/defra-control/internal/snapshot"
)

func TestNewModelDefaultsToOverviewTab(t *testing.T) {
	m := New()
	if m.tab != tabOverview {
		t.Fatalf("tab = %d, want tabOverview (%d)", m.tab, tabOverview)
	}
}

func TestUpdateTabSwitchKeys(t *testing.T) {
	cases := []struct {
		key  string
		want tab
	}{
		{"1", tabOverview},
		{"2", tabPeers},
		{"3", tabReplicators},
		{"4", tabTopology},
		{"5", tabEvents},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			m := New()
			next, _ := m.Update(keyMsg(tc.key))
			got := next.(Model).tab
			if got != tc.want {
				t.Errorf("after key %q tab = %d, want %d", tc.key, got, tc.want)
			}
		})
	}
}

func TestUpdateQuitKeyReturnsQuitCmd(t *testing.T) {
	m := New()
	_, cmd := m.Update(keyMsg("q"))
	if cmd == nil {
		t.Fatalf("Update(q): cmd = nil, want a Cmd")
	}
	if got := cmd(); !reflect.DeepEqual(got, tea.Quit()) {
		t.Errorf("cmd() = %#v, want tea.Quit()", got)
	}
}

func TestUpdatePeerJoinedMsgAddsPeerToState(t *testing.T) {
	m := New()
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	next, _ := m.Update(events.PeerJoinedMsg{PeerID: "alice", Topic: "User", At: at})

	state := next.(Model).state
	if _, ok := state.Peers[model.LocalEndpoint]["alice"]; !ok {
		t.Errorf("peer alice missing from state after PeerJoinedMsg")
	}
}

func TestUpdateSnapshotMsgReplacesState(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	m := New()
	// pre-load stale state
	next, _ := m.Update(events.PeerJoinedMsg{PeerID: "stale", At: at})
	m = next.(Model)

	snap := model.Snapshot{
		At:    at.Add(time.Second),
		Peers: []model.PeerView{{PeerID: "fresh", Multiaddr: "/ip4/1.1.1.1/tcp/9171", ConnectedAt: at}},
	}
	next, _ = m.Update(snapshot.SnapshotMsg{
		Endpoint: model.LocalEndpoint,
		Snap:     snap,
		Identity: model.NodeIdentity{PeerID: "self"},
	})

	state := next.(Model).state
	if _, ok := state.Peers[model.LocalEndpoint]["stale"]; ok {
		t.Errorf("stale peer should have been evicted by snapshot")
	}
	if _, ok := state.Peers[model.LocalEndpoint]["fresh"]; !ok {
		t.Errorf("fresh peer missing after snapshot")
	}
	if state.LocalIdentity().PeerID != "self" {
		t.Errorf("Identity not updated: %v", state.LocalIdentity())
	}
}

func TestViewIncludesAllTabLabels(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	out := m.View()
	for _, label := range []string{"Overview", "Peers", "Replicators", "Topology", "Events", "Collections"} {
		if !strings.Contains(out, label) {
			t.Errorf("View() missing label %q", label)
		}
	}
}

func TestKey6SwitchesToCollectionsTab(t *testing.T) {
	m := New()
	next, _ := m.Update(keyMsg("6"))
	if got := next.(Model).tab; got != tabCollections {
		t.Errorf("after 6: tab = %d, want tabCollections (%d)", got, tabCollections)
	}
}

func TestCollectionsTabShowsEmptyHintWhenNoCollections(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	next, _ := m.Update(keyMsg("6"))
	out := next.(Model).View()
	if !strings.Contains(out, "(empty)") {
		t.Errorf("Collections tab missing (empty) hint; got:\n%s", out)
	}
}

func TestCollectionsTabListsLocalP2PCollections(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := model.Snapshot{
		At:             at,
		P2PCollections: []string{"User", "Post"},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	next, _ = m.Update(keyMsg("6"))
	out := next.(Model).View()
	if !strings.Contains(out, "User") || !strings.Contains(out, "Post") {
		t.Errorf("Collections tab missing collection names; got:\n%s", out)
	}
}

type recordingActions struct {
	connect    [][]string
	disconnect [][]string
	addRep     []struct {
		Addrs       []string
		Collections []string
	}
	deleteRep []struct {
		ID          string
		Collections []string
	}
	addP2P    [][]string
	deleteP2P [][]string

	connectErr error
}

func (r *recordingActions) Connect(_ context.Context, addrs []string) error {
	r.connect = append(r.connect, append([]string(nil), addrs...))
	return r.connectErr
}
func (r *recordingActions) Disconnect(_ context.Context, addrs []string) error {
	r.disconnect = append(r.disconnect, append([]string(nil), addrs...))
	return nil
}
func (r *recordingActions) AddReplicator(_ context.Context, addrs, collections []string) error {
	r.addRep = append(r.addRep, struct {
		Addrs       []string
		Collections []string
	}{append([]string(nil), addrs...), append([]string(nil), collections...)})
	return nil
}
func (r *recordingActions) DeleteReplicator(_ context.Context, id string, collections []string) error {
	r.deleteRep = append(r.deleteRep, struct {
		ID          string
		Collections []string
	}{id, append([]string(nil), collections...)})
	return nil
}
func (r *recordingActions) AddP2PCollections(_ context.Context, ids []string) error {
	r.addP2P = append(r.addP2P, append([]string(nil), ids...))
	return nil
}
func (r *recordingActions) DeleteP2PCollections(_ context.Context, ids []string) error {
	r.deleteP2P = append(r.deleteP2P, append([]string(nil), ids...))
	return nil
}

func TestPeersTabCKeyOpensConnectModal(t *testing.T) {
	r := &recordingActions{}
	m := NewWithActions(r)
	next, _ := m.Update(keyMsg("2"))
	m = next.(Model)
	next, _ = m.Update(keyMsg("c"))
	m = next.(Model)
	if m.modal == nil {
		t.Fatal("after pressing c on Peers tab: modal is nil")
	}
	if m.modal.Title != "Connect peer" {
		t.Errorf("modal title = %q, want Connect peer", m.modal.Title)
	}
}

func TestConnectModalSubmitInvokesActionsConnect(t *testing.T) {
	r := &recordingActions{}
	m := NewWithActions(r)
	// Open modal via c on Peers tab.
	next, _ := m.Update(keyMsg("2"))
	m = next.(Model)
	next, _ = m.Update(keyMsg("c"))
	m = next.(Model)
	// Type address.
	for _, r := range "/ip4/1.1.1.1/tcp/9171/p2p/abc" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	// Press enter.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.modal != nil {
		t.Errorf("after enter, modal still open")
	}
	if cmd == nil {
		t.Fatal("Submit returned no Cmd")
	}
	// Run the cmd; it must emit a ResultMsg that hits Update.
	msg := cmd()
	if msg == nil {
		t.Fatal("submit cmd returned nil msg")
	}
	if len(r.connect) != 1 || r.connect[0][0] != "/ip4/1.1.1.1/tcp/9171/p2p/abc" {
		t.Errorf("Actions.Connect not called as expected: %v", r.connect)
	}
}

func TestUpdateDownKeyMovesSelectionOnPeersTab(t *testing.T) {
	m := New()
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// Seed three peers on the local endpoint.
	snap := model.Snapshot{
		At: at,
		Peers: []model.PeerView{
			{PeerID: "alice", ConnectedAt: at},
			{PeerID: "bob", ConnectedAt: at},
			{PeerID: "carol", ConnectedAt: at},
		},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	// Move to peers tab.
	next, _ = m.Update(keyMsg("2"))
	m = next.(Model)
	if got := m.selectedRow[tabPeers]; got != 0 {
		t.Errorf("initial selectedRow[peers] = %d, want 0", got)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	if got := m.selectedRow[tabPeers]; got != 1 {
		t.Errorf("after KeyDown selectedRow[peers] = %d, want 1", got)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = next.(Model)
	if got := m.selectedRow[tabPeers]; got != 0 {
		t.Errorf("after KeyUp selectedRow[peers] = %d, want 0", got)
	}
}

func TestSelectionRendersArrowMarker(t *testing.T) {
	m := New()
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := model.Snapshot{
		At: at,
		Peers: []model.PeerView{
			{PeerID: "alice", ConnectedAt: at},
			{PeerID: "bob", ConnectedAt: at},
		},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	next, _ = m.Update(keyMsg("2"))
	m = next.(Model)
	m.width, m.height = 120, 30
	out := m.View()
	if !strings.Contains(out, "▶ ") {
		t.Errorf("View() missing ▶ selection marker; got:\n%s", out)
	}
}

func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "q":
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
}
