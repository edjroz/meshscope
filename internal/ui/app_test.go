package ui

import (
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

func TestUpdateSnapshotMsgWithErrorMarksEndpointUnreachable(t *testing.T) {
	m := New()
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// pre-register endpoint as OK via a successful snapshot
	next, _ := m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at},
	})
	m = next.(Model)
	if got := m.state.Endpoint(model.EndpointID("seed")).Status; got != model.EndpointOK {
		t.Fatalf("after clean snapshot status = %v, want EndpointOK", got)
	}

	// Send a SnapshotMsg with a transport-style error.
	next, _ = m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at.Add(time.Second)},
		Err:      &netErrStub{},
	})
	m = next.(Model)
	if got := m.state.Endpoint(model.EndpointID("seed")).Status; got != model.EndpointUnreachable {
		t.Errorf("after errored snapshot status = %v, want EndpointUnreachable", got)
	}
	if m.state.Endpoint(model.EndpointID("seed")).LastError == "" {
		t.Errorf("expected LastError to be set after errored snapshot")
	}
}

func TestUpdateSnapshotMsgWithoutErrorClearsLastError(t *testing.T) {
	m := New()
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// First push an errored snapshot so the endpoint records a LastError.
	next, _ := m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at},
		Err:      &netErrStub{},
	})
	m = next.(Model)
	if m.state.Endpoint(model.EndpointID("seed")).LastError == "" {
		t.Fatalf("setup: expected LastError after errored snapshot")
	}
	// Now a clean snapshot must clear LastError and set status OK.
	next, _ = m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at.Add(time.Second)},
	})
	m = next.(Model)
	e := m.state.Endpoint(model.EndpointID("seed"))
	if e.Status != model.EndpointOK {
		t.Errorf("after recovery status = %v, want EndpointOK", e.Status)
	}
	if e.LastError != "" {
		t.Errorf("after recovery LastError = %q, want empty", e.LastError)
	}
}

// netErrStub satisfies net.Error so ClassifyError treats it as unreachable.
type netErrStub struct{}

func (netErrStub) Error() string   { return "stub network failure" }
func (netErrStub) Timeout() bool   { return false }
func (netErrStub) Temporary() bool { return true }

func TestUpdateStaleTickDowngradesOldEndpoint(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	tick := 2 * time.Second

	m := New().WithTick(tick)
	// Send a clean snapshot at t=at
	next, _ := m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at},
	})
	m = next.(Model)
	// Inject a clock 7s later → 3.5 * tick has passed.
	m = m.withClock(func() time.Time { return at.Add(7 * time.Second) })

	next, _ = m.Update(StaleCheckMsg{})
	m = next.(Model)

	if got := m.state.Endpoint(model.EndpointID("seed")).Status; got != model.EndpointStale {
		t.Errorf("after StaleCheckMsg status = %v, want EndpointStale", got)
	}
}

func TestUpdateStaleTickLeavesFreshEndpointAlone(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	tick := 2 * time.Second

	m := New().WithTick(tick)
	next, _ := m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at},
	})
	m = next.(Model)
	// Only 1 tick has passed.
	m = m.withClock(func() time.Time { return at.Add(2 * time.Second) })

	next, _ = m.Update(StaleCheckMsg{})
	m = next.(Model)
	if got := m.state.Endpoint(model.EndpointID("seed")).Status; got != model.EndpointOK {
		t.Errorf("fresh endpoint status = %v, want EndpointOK", got)
	}
}

func TestUpdateStaleTickIgnoresAlreadyUnreachable(t *testing.T) {
	// A stale check must not promote an Unreachable endpoint to Stale
	// (Unreachable is a stronger signal — we know it's broken, not just slow).
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	tick := 2 * time.Second

	m := New().WithTick(tick)
	next, _ := m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at},
		Err:      &netErrStub{},
	})
	m = next.(Model)
	m = m.withClock(func() time.Time { return at.Add(7 * time.Second) })

	next, _ = m.Update(StaleCheckMsg{})
	m = next.(Model)
	if got := m.state.Endpoint(model.EndpointID("seed")).Status; got != model.EndpointUnreachable {
		t.Errorf("Unreachable endpoint should stay Unreachable, got %v", got)
	}
}

func TestOverviewShowsAgeAndHighlightsStale(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	m := New().WithTick(2 * time.Second)
	// Register two endpoints with snapshots at different times.
	next, _ := m.Update(snapshot.SnapshotMsg{
		Endpoint: model.LocalEndpoint,
		Snap:     model.Snapshot{At: at},
	})
	m = next.(Model)
	next, _ = m.Update(snapshot.SnapshotMsg{
		Endpoint: model.EndpointID("seed"),
		Snap:     model.Snapshot{At: at},
	})
	m = next.(Model)
	// Mark seed as stale via the clock + stale tick.
	m = m.withClock(func() time.Time { return at.Add(7 * time.Second) })
	next, _ = m.Update(StaleCheckMsg{})
	m = next.(Model)
	m.width, m.height = 120, 30

	out := m.View()
	if !strings.Contains(out, "stale") {
		t.Errorf("Overview should mark stale endpoint, got:\n%s", out)
	}
	// Age column should appear.
	if !strings.Contains(out, "age") {
		t.Errorf("Overview should include an age column, got:\n%s", out)
	}
}

func TestViewIncludesAllTabLabels(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	out := m.View()
	for _, label := range []string{"Overview", "Peers", "Replicators", "Topology", "Events"} {
		if !strings.Contains(out, label) {
			t.Errorf("View() missing label %q", label)
		}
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
