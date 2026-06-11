package ui

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/edjroz/defra-control/internal/actions"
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

// TestMouseClickOnTabBarSwitchesTab proves the v0.0.7 quick win: a
// left-mouse-press on the tab bar row at the X-range corresponding to
// a tab label switches m.tab to that index.
// TestEnsureViewportIdempotent: requesting the same (tab, width,
// height) twice returns the same instance with identical state.
// Resizing keeps YOffset so a scroll position survives a terminal
// resize that doesn't change content.
func TestEnsureViewportIdempotent(t *testing.T) {
	m := New()
	vp1 := m.ensureViewport(tabPeers, 80, 20)
	vp2 := m.ensureViewport(tabPeers, 80, 20)
	if vp1 != vp2 {
		t.Fatalf("ensureViewport returned different instances for same args")
	}
	// Scroll, then resize, then confirm offset survives.
	vp1.SetContent(strings.Repeat("line\n", 50))
	vp1.SetYOffset(10)
	vp3 := m.ensureViewport(tabPeers, 100, 25)
	if vp3 != vp1 {
		t.Fatalf("ensureViewport replaced the instance on resize")
	}
	if vp3.YOffset != 10 {
		t.Errorf("YOffset = %d, want 10 (preserved across resize)", vp3.YOffset)
	}
	if vp3.Width != 100 || vp3.Height != 25 {
		t.Errorf("resize did not stick: width=%d height=%d", vp3.Width, vp3.Height)
	}
}

// TestPageDownScrollsActiveTabViewport: pgdn moves the active tab's
// viewport YOffset > 0 once content is taller than the body. Uses
// the Events tab because its body is plain (no selection).
func TestPageDownScrollsActiveTabViewport(t *testing.T) {
	m := New()
	m.width, m.height = 80, 12
	// Fill the events ring with enough to overflow.
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 30; i++ {
		next, _ := m.Update(events.PeerJoinedMsg{PeerID: "alice", Topic: "User", At: at})
		m = next.(Model)
	}
	next, _ := m.Update(keyMsg("5"))
	m = next.(Model)
	// Render once so the viewport is constructed with content.
	_ = m.View()
	// pgdn.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	m = next.(Model)
	if m.viewports == nil {
		t.Fatal("viewports map is nil after pgdn")
	}
	vp := m.viewports[tabEvents]
	if vp == nil || vp.YOffset == 0 {
		t.Errorf("pgdn did not advance YOffset (have %v)", vp)
	}
}

// fakeQuerier records calls and returns canned results. The UI's
// query overlay uses it to populate the result viewport without
// touching a real defradb.
type fakeQuerier struct {
	called   []string
	data     any
	gqlErrs  []string
	err      error
}

func (f *fakeQuerier) ExecQuery(_ context.Context, q string) (any, []string, error) {
	f.called = append(f.called, q)
	return f.data, f.gqlErrs, f.err
}

// TestQueryOverlayOpensAndSubmits: pressing '?' opens the overlay;
// typing a query and dispatching the submit triggers the Querier
// and renders the result.
func TestQueryOverlayOpensAndSubmits(t *testing.T) {
	q := &fakeQuerier{
		data: map[string]any{"User": []any{
			map[string]any{"_docID": "bafy-1"},
			map[string]any{"_docID": "bafy-2"},
		}},
	}
	m := New().WithQuerier(q)
	m.width, m.height = 100, 30

	// '?' opens the overlay.
	next, _ := m.Update(keyMsg("?"))
	m = next.(Model)
	if m.query == nil {
		t.Fatal("expected query overlay to be open after '?'")
	}
	// Set the query content directly (textarea typing is exercised by
	// bubbles/textarea itself) and submit.
	m.query.SetInput("query { User { _docID } }")
	next, _ = m.Update(QuerySubmitMsg{})
	m = next.(Model)

	if len(q.called) != 1 {
		t.Fatalf("Querier.ExecQuery called %d times, want 1", len(q.called))
	}
	if q.called[0] != "query { User { _docID } }" {
		t.Errorf("ExecQuery query = %q, want pre-filled value", q.called[0])
	}
	out := stripANSI(m.View())
	for _, want := range []string{"bafy-1", "bafy-2"} {
		if !strings.Contains(out, want) {
			t.Errorf("overlay output missing %q; got:\n%s", want, out)
		}
	}
}

// TestQueryOverlayEscDismisses: pressing esc closes the overlay and
// returns the user to the underlying tab body.
func TestQueryOverlayEscDismisses(t *testing.T) {
	m := New().WithQuerier(&fakeQuerier{})
	m.width, m.height = 100, 30
	next, _ := m.Update(keyMsg("?"))
	m = next.(Model)
	if m.query == nil {
		t.Fatal("overlay should be open")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.query != nil {
		t.Errorf("esc should dismiss overlay; still open")
	}
}

func TestMouseClickOnTabBarSwitchesTab(t *testing.T) {
	m := New()
	m.width, m.height = 140, 30
	// Tab labels are "[1] Overview", "  [2] Peers", … rendered on row 1
	// when no lastResult line is present. Click roughly in the middle
	// of the [2] Peers segment.
	peersStart, _ := tabSpan(1)
	next, _ := m.Update(tea.MouseMsg{
		X: peersStart + 2, Y: tabBarRow(m),
		Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
	})
	got := next.(Model).tab
	if got != tabPeers {
		t.Errorf("click on Peers tab label set tab to %d, want %d", got, tabPeers)
	}
}

// TestMouseClickOnBodyRowSelectsRow proves clicking within a list
// body updates selectedRow for the active tab. The body's top row
// (just after the tab bar + blank line) corresponds to selection 0.
func TestMouseClickOnBodyRowSelectsRow(t *testing.T) {
	m := New()
	m.width, m.height = 140, 30
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := model.Snapshot{
		At: at,
		Peers: []model.PeerView{
			{PeerID: "alice", Multiaddr: "/ip4/1.1.1.1/tcp/9171/p2p/alice"},
			{PeerID: "bob", Multiaddr: "/ip4/2.2.2.2/tcp/9171/p2p/bob"},
		},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	// Switch to Peers tab via key first.
	next, _ = m.Update(keyMsg("2"))
	m = next.(Model)
	// Click within the body region at (Y - bodyTopRow) == 1. The
	// v0.0.7 handler treats body Y offset as the selection index
	// directly (clamped to row count). Exact line-by-line mapping to
	// visual rows is a future refinement; the quick win is "any body
	// click moves selection".
	next, _ = m.Update(tea.MouseMsg{
		X: 5, Y: bodyTopRow(m) + 1,
		Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
	})
	if next.(Model).selectedRow[tabPeers] != 1 {
		t.Errorf("expected selection to be row 1 after click; got %d", next.(Model).selectedRow[tabPeers])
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
	out := stripANSI(m.View())
	for _, label := range []string{"Overview", "Peers", "Replicators", "Topology", "Events", "Collections"} {
		if !strings.Contains(out, label) {
			t.Errorf("View() missing label %q\n%s", label, out)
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

// TestCollectionsTabRendersDocumentSample expands the selected row
// with both the schema (already covered) AND a small sample of recent
// document IDs fetched from the local node. v0.0.7's inline-query
// feature.
func TestCollectionsTabRendersDocumentSample(t *testing.T) {
	m := New()
	m.width, m.height = 120, 30
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := model.Snapshot{
		At:             at,
		P2PCollections: []string{"User"},
		Schemas: []model.CollectionDef{
			{Name: "User", Fields: []model.FieldDef{{Name: "name", Kind: "String"}}},
		},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	// Deliver a sample for User.
	next, _ = m.Update(CollectionSampleMsg{
		Collection: "User",
		Docs:       []string{"bafy-doc-1", "bafy-doc-2", "bafy-doc-3"},
		At:         at,
	})
	m = next.(Model)
	next, _ = m.Update(keyMsg("6"))
	out := stripANSI(next.(Model).View())

	for _, want := range []string{"bafy-doc-1", "bafy-doc-2", "bafy-doc-3"} {
		if !strings.Contains(out, want) {
			t.Errorf("Collections tab missing sample doc ID %q; got:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "3 docs") {
		t.Errorf("expected a doc count summary like '3 docs'; got:\n%s", out)
	}
}

// TestCollectionsTabShowsSchemaForSelectedRow expands the selected
// collection row with its field list. Users get a glimpse of the
// schema definition (name + kind) without leaving the TUI.
func TestCollectionsTabShowsSchemaForSelectedRow(t *testing.T) {
	m := New()
	m.width, m.height = 120, 30
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := model.Snapshot{
		At:             at,
		P2PCollections: []string{"User", "Post"},
		Schemas: []model.CollectionDef{
			{Name: "User", Fields: []model.FieldDef{
				{Name: "name", Kind: "String"},
				{Name: "email", Kind: "String"},
				{Name: "age", Kind: "Int"},
			}},
			{Name: "Post", Fields: []model.FieldDef{
				{Name: "title", Kind: "String"},
				{Name: "body", Kind: "String"},
			}},
		},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	next, _ = m.Update(keyMsg("6"))
	m = next.(Model)
	// Selection starts at row 0 (User). Expand should show User's fields.
	out := stripANSI(next.(Model).View())
	for _, want := range []string{"name", "email", "age", "String", "Int"} {
		if !strings.Contains(out, want) {
			t.Errorf("selected User row should expose field %q in the schema view; got:\n%s", want, out)
		}
	}
	// Post's fields should NOT show (it isn't selected).
	if strings.Contains(out, "body") {
		t.Errorf("Post is not selected; its 'body' field should not be rendered:\n%s", out)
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
	if !strings.HasPrefix(m.modal.Title, "Connect peer") {
		t.Errorf("modal title = %q, want prefix \"Connect peer\"", m.modal.Title)
	}
}

// Phase C: a Peers row that belongs to a remote endpoint must route its
// disconnect through that endpoint's Actions adapter, not the local one.
func TestPeersTabDKeyRoutesToRowsEndpoint(t *testing.T) {
	local := &recordingActions{}
	seed := &recordingActions{}
	m := NewWithActionsByEndpoint(map[model.EndpointID]actions.Actions{
		model.LocalEndpoint:     local,
		model.EndpointID("seed"): seed,
	})

	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// Local sees alice; seed sees bob. Endpoints render in registration
	// order — local first, then seed — so the second row in the Peers
	// tab is bob, owned by seed.
	m.state = m.state.ApplySnapshot(model.LocalEndpoint, model.Snapshot{
		At:    at,
		Peers: []model.PeerView{{PeerID: "alice", Multiaddr: "/ip4/1.1.1.1/tcp/9171/p2p/alice"}},
	})
	m.state = m.state.ApplySnapshot(model.EndpointID("seed"), model.Snapshot{
		At:    at,
		Peers: []model.PeerView{{PeerID: "bob", Multiaddr: "/ip4/2.2.2.2/tcp/9171/p2p/bob"}},
	})

	next, _ := m.Update(keyMsg("2"))
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	_, cmd := m.Update(keyMsg("d"))
	if cmd == nil {
		t.Fatal("d on Peers tab returned no Cmd")
	}
	result := cmd().(actions.ResultMsg)
	if result.Endpoint != model.EndpointID("seed") {
		t.Errorf("ResultMsg.Endpoint = %q, want seed", result.Endpoint)
	}
	if len(seed.disconnect) != 1 {
		t.Fatalf("seed.Disconnect calls = %d, want 1", len(seed.disconnect))
	}
	if len(local.disconnect) != 0 {
		t.Errorf("local.Disconnect should not have been called; got %d calls", len(local.disconnect))
	}
}

func TestPeersTabDKeyDisconnectsSelectedPeer(t *testing.T) {
	r := &recordingActions{}
	m := NewWithActions(r)
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := model.Snapshot{
		At: at,
		Peers: []model.PeerView{
			{PeerID: "alice", Multiaddr: "/ip4/1.1.1.1/tcp/9171/p2p/alice", ConnectedAt: at},
			{PeerID: "bob", Multiaddr: "/ip4/2.2.2.2/tcp/9171/p2p/bob", ConnectedAt: at},
		},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	next, _ = m.Update(keyMsg("2"))
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	next, cmd := m.Update(keyMsg("d"))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("d on Peers tab returned no Cmd")
	}
	// Drain the cmd.
	_ = cmd()
	if len(r.disconnect) != 1 {
		t.Fatalf("Disconnect calls = %d, want 1", len(r.disconnect))
	}
	if got := r.disconnect[0][0]; got != "/ip4/2.2.2.2/tcp/9171/p2p/bob" {
		t.Errorf("Disconnect addr = %q, want bob's addr", got)
	}
}

func TestReplicatorsTabAKeyOpensAddReplicatorModal(t *testing.T) {
	r := &recordingActions{}
	m := NewWithActions(r)
	next, _ := m.Update(keyMsg("3"))
	m = next.(Model)
	next, _ = m.Update(keyMsg("a"))
	m = next.(Model)
	if m.modal == nil {
		t.Fatal("a on Replicators tab: modal nil")
	}
	if len(m.modal.Fields) != 2 {
		t.Errorf("AddReplicator modal fields = %d, want 2", len(m.modal.Fields))
	}
}

func TestCollectionsTabSKeyOpensSubscribeModal(t *testing.T) {
	r := &recordingActions{}
	m := NewWithActions(r)
	next, _ := m.Update(keyMsg("6"))
	m = next.(Model)
	next, _ = m.Update(keyMsg("s"))
	m = next.(Model)
	if m.modal == nil {
		t.Fatal("s on Collections tab: modal nil")
	}
}

func TestCollectionsTabUKeyUnsubscribesSelected(t *testing.T) {
	r := &recordingActions{}
	m := NewWithActions(r)
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	snap := model.Snapshot{
		At:             at,
		P2PCollections: []string{"User", "Post"},
	}
	next, _ := m.Update(snapshot.SnapshotMsg{Endpoint: model.LocalEndpoint, Snap: snap})
	m = next.(Model)
	next, _ = m.Update(keyMsg("6"))
	m = next.(Model)
	next, cmd := m.Update(keyMsg("u"))
	_ = next
	if cmd == nil {
		t.Fatal("u on Collections returned no cmd")
	}
	_ = cmd()
	if len(r.deleteP2P) != 1 || r.deleteP2P[0][0] != "User" {
		t.Errorf("DeleteP2PCollections = %v, want [User]", r.deleteP2P)
	}
}

func TestResultMsgAppendsEventAndStashesLastResult(t *testing.T) {
	m := New()
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	next, cmd := m.Update(actions.ResultMsg{
		Op: "connect", Endpoint: model.LocalEndpoint, OK: true, At: at,
	})
	m = next.(Model)
	if m.lastResult == nil {
		t.Fatal("lastResult nil after ResultMsg")
	}
	if !m.lastResult.OK {
		t.Errorf("lastResult.OK = false, want true")
	}
	if got := len(m.state.Events); got != 1 {
		t.Fatalf("Events len = %d, want 1", got)
	}
	if got := m.state.Events[0].Name; got != "connect" {
		t.Errorf("event name = %q, want connect", got)
	}
	if cmd == nil {
		t.Error("ResultMsg should return tea.Tick cmd for auto-clear")
	}
}

func TestClearResultMsgWipesLastResult(t *testing.T) {
	m := New()
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	next, _ := m.Update(actions.ResultMsg{Op: "x", OK: true, At: at})
	m = next.(Model)
	if m.lastResult == nil {
		t.Fatal("setup: lastResult nil")
	}
	next, _ = m.Update(clearResultMsg{})
	m = next.(Model)
	if m.lastResult != nil {
		t.Errorf("lastResult not cleared after clearResultMsg")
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
