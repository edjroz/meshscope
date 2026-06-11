package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/edjroz/defra-control/internal/model"
)

// TestMain forces a color profile on the default lipgloss renderer so
// the colored-topology test can assert ANSI escapes. Without this,
// lipgloss detects "no TTY" in test runs and emits plain text.
func TestMain(m *testing.M) {
	lipgloss.SetColorProfile(termenv.ANSI)
	os.Exit(m.Run())
}

func mkState(peerIDs ...string) model.State {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	s := model.State{}.SetIdentity(model.LocalEndpoint, model.NodeIdentity{
		PeerID:     "12D3KooWSelfXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
		Multiaddrs: []string{"/ip4/0.0.0.0/tcp/9171"},
	})
	for _, id := range peerIDs {
		s = s.ApplyPeerConnected(id, "/ip4/1.1.1.1/tcp/9171", at)
	}
	return s
}

// TestPeerDisplayResolvesEndpointLabel proves the reverse lookup from a
// peer's libp2p PeerID back to its endpoint label. When the user passes
// --endpoint w1=http://… the TUI learns that worker's PeerID via its
// snapshot's PeerInfo; from that point any peer whose id matches must
// render as "w1", not as a truncated PeerID.
func TestPeerDisplayResolvesEndpointLabel(t *testing.T) {
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelf"}).
		SetIdentity(model.EndpointID("w1"), model.NodeIdentity{PeerID: "12D3KooWWorkerOne"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedSelf"})

	cases := []struct {
		peer    string
		label   string
		known   bool
	}{
		{"12D3KooWWorkerOne", "w1", true},
		{"12D3KooWSeedSelf", "seed", true},
		{"12D3KooWStranger", shortPeer("12D3KooWStranger"), false},
	}
	for _, c := range cases {
		t.Run(c.peer, func(t *testing.T) {
			label, known := peerDisplay(state, c.peer)
			if label != c.label {
				t.Errorf("label = %q, want %q", label, c.label)
			}
			if known != c.known {
				t.Errorf("known = %v, want %v", known, c.known)
			}
		})
	}
}

// TestDrawEdgeUsesUniformRunePerEdge proves the renderer picks one rune
// from the edge's overall (dx, dy) and applies it to every cell — the
// fix for the user's "broken line" complaint where near-vertical edges
// were a mixed ─/╱/│ stair pattern from per-step rune choice. The test
// drives drawEdge directly with a near-vertical delta and asserts the
// only rune that appears in the filled cells is │.
func TestDrawEdgeUsesUniformRunePerEdge(t *testing.T) {
	g := newRGrid(20, 30)
	// Near-vertical edge: dx=2, dy=20 -> overall vertical.
	g.drawEdge(5, 1, 7, 21)

	saw := map[rune]int{}
	for _, row := range g.cells {
		for _, r := range row {
			if r != ' ' {
				saw[r]++
			}
		}
	}
	if saw['│'] == 0 {
		t.Fatalf("expected │ runes for a near-vertical edge; saw %v", saw)
	}
	// No other line runes — ─, ╱, ╲ would mean we picked per-step again.
	for _, bad := range []rune{'─', '╱', '╲'} {
		if saw[bad] > 0 {
			t.Errorf("near-vertical edge contains %q (%d times); want only │\n  saw: %v",
				bad, saw[bad], saw)
		}
	}
}

// TestRenderTopologyElidesKnownPeerToHubEdge proves the structural fix
// the user asked for after seeing a "circle of IDs" in the 15-node case:
// when a peer's PeerID matches some endpoint we already render as a hub,
// the renderer must NOT place that peer as a separate node — it must
// draw a hub-to-hub edge between the owning endpoint and the matched one.
func TestRenderTopologyElidesKnownPeerToHubEdge(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	const w1PeerID = "12D3KooWWorkerOneFFFFFF"
	const w2PeerID = "12D3KooWWorkerTwoFFFFFF"
	const strangerID = "12D3KooWStrangerFFFFFF"

	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelfFFFFFF"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedSelfFFFFFF"}).
		SetIdentity(model.EndpointID("w1"), model.NodeIdentity{PeerID: w1PeerID}).
		SetIdentity(model.EndpointID("w2"), model.NodeIdentity{PeerID: w2PeerID}).
		// Seed sees w1, w2 (both known endpoints) and one anonymous peer.
		ApplySnapshot(model.EndpointID("seed"), model.Snapshot{
			At: at,
			Peers: []model.PeerView{
				{PeerID: w1PeerID, Multiaddr: "/ip4/172.21.0.3/tcp/9171"},
				{PeerID: w2PeerID, Multiaddr: "/ip4/172.21.0.4/tcp/9171"},
				{PeerID: strangerID, Multiaddr: "/ip4/9.9.9.9/tcp/9171"},
			},
		})

	out := stripANSI(RenderTopology(160, 28, state))

	// Known peers must not appear by PeerID — they are hubs already.
	for _, id := range []string{w1PeerID, w2PeerID} {
		if strings.Contains(out, shortPeer(id)) {
			t.Errorf("known peer %s should be elided; output still contains %q\n%s",
				id, shortPeer(id), out)
		}
	}
	// All four hubs must be labelled.
	for _, lbl := range []string{"local", "seed", "w1", "w2"} {
		if !strings.Contains(out, lbl) {
			t.Errorf("hub label %q missing\n%s", lbl, out)
		}
	}
	// The stranger peer (no matching endpoint) is still drawn as a peer
	// node — proves the unknown branch was not regressed.
	if !strings.Contains(out, shortPeer(strangerID)) {
		t.Errorf("anonymous peer %s missing\n%s", strangerID, out)
	}
}

// TestRenderTopologySeedHubIsYellow proves the v0.0.7 palette change:
// a hub named "seed" (the demo rig's anchor) renders in yellow
// (ANSI 11), distinct from regular OK remote hubs (green ANSI 10).
// Replicator-target hubs render in magenta.
func TestRenderTopologySeedHubIsYellow(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelf"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedSelf"}).
		SetIdentity(model.EndpointID("w1"), model.NodeIdentity{PeerID: "12D3KooWWorkerOne"}).
		ApplySnapshot(model.LocalEndpoint, model.Snapshot{
			At: at,
			// Local has a replicator targeting w1 — that hub should render magenta.
			Replicators: []model.ReplicatorView{
				{PeerID: "12D3KooWWorkerOne", Collections: []string{"User"}, Status: model.ReplicatorActive},
			},
		}).
		ApplySnapshot(model.EndpointID("seed"), model.Snapshot{
			At:    at,
			Peers: []model.PeerView{{PeerID: "12D3KooWStrangerAA"}},
		})

	out := RenderTopology(140, 22, state)

	// Seed label wrapped in yellow (ANSI 38;5;11 or bold 33 / 93).
	// The exact escape depends on lipgloss profile, but the only place
	// the new yellow style touches is "seed" — find the seed token
	// and confirm it carries the high-intensity yellow code (33/93/11).
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(stripANSI(line), "◆ seed") {
			if !strings.Contains(line, "\x1b[") {
				t.Errorf("seed hub line has no ANSI: %q", line)
			}
			// 11 = bright yellow in xterm-256; lipgloss in ANSI profile
			// usually maps to one of 33/93.
			if !strings.Contains(line, "33") && !strings.Contains(line, "93") && !strings.Contains(line, "11") {
				t.Errorf("seed hub should carry a yellow ANSI code; got %q", line)
			}
			return
		}
	}
	t.Errorf("seed label not found in:\n%s", out)
}

func TestRenderTopologyReplicatorTargetHubIsMagenta(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelf"}).
		SetIdentity(model.EndpointID("w1"), model.NodeIdentity{PeerID: "12D3KooWWorkerOne"}).
		ApplySnapshot(model.LocalEndpoint, model.Snapshot{
			At: at,
			// Local has a replicator targeting w1.
			Replicators: []model.ReplicatorView{
				{PeerID: "12D3KooWWorkerOne", Collections: []string{"User"}, Status: model.ReplicatorActive},
			},
		})

	out := RenderTopology(140, 22, state)

	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(stripANSI(line), "◆ w1") {
			// 13 = bright magenta; ANSI 35 / 95.
			if !strings.Contains(line, "35") && !strings.Contains(line, "95") && !strings.Contains(line, "13") {
				t.Errorf("w1 hub should carry a magenta ANSI code (replicator target); got %q", line)
			}
			return
		}
	}
	t.Errorf("w1 label not found in:\n%s", out)
}

// TestRenderTopologyAppliesColors enriches the topology view with lipgloss
// styling: the local hub, remote hubs, shared peers, and replicator-target
// peers each carry their own ANSI escape sequence so the user can read the
// mesh at a glance.
func TestRenderTopologyAppliesColors(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelf"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedSelf"}).
		ApplySnapshot(model.LocalEndpoint, model.Snapshot{
			At: at,
			Peers: []model.PeerView{
				{PeerID: "12D3KooWShared"},
				{PeerID: "12D3KooWLocalOnly"},
			},
			Replicators: []model.ReplicatorView{
				{PeerID: "12D3KooWShared", Collections: []string{"User"}, Status: model.ReplicatorActive},
			},
		}).
		ApplySnapshot(model.EndpointID("seed"), model.Snapshot{
			At:    at,
			Peers: []model.PeerView{{PeerID: "12D3KooWShared"}, {PeerID: "12D3KooWSeedOnly"}},
		})

	out := RenderTopology(140, 24, state)

	// At least one ANSI escape must be present — the renderer is now coloured.
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("colored topology missing any ANSI escape:\n%s", out)
	}
	// The replicator marker (★) must appear in the canvas so users can see
	// which peers are replication targets without scanning the Replicators
	// tab.
	if !strings.Contains(out, "★") {
		t.Errorf("replicator-target peer should be marked with ★; got:\n%s", out)
	}
}

func TestRenderTopologyEmptyShowsEmptyHint(t *testing.T) {
	out := RenderTopology(80, 20, mkState())
	if !strings.Contains(strings.ToLower(out), "no peers") {
		t.Errorf("expected an empty-state hint, got:\n%s", out)
	}
}

func TestRenderTopologyIncludesSelfAndPeers(t *testing.T) {
	state := mkState("12D3KooWAliceAAAAA", "12D3KooWBobBBBBBBB", "12D3KooWCarolCCCCC")
	out := RenderTopology(80, 20, state)

	if !strings.Contains(out, shortPeer("12D3KooWSelfXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX")) {
		t.Errorf("self peer id missing from output:\n%s", out)
	}
	for _, p := range []string{"12D3KooWAliceAAAAA", "12D3KooWBobBBBBBBB", "12D3KooWCarolCCCCC"} {
		if !strings.Contains(out, shortPeer(p)) {
			t.Errorf("peer %s missing from output:\n%s", p, out)
		}
	}
}

func TestRenderTopologyRespectsWidth(t *testing.T) {
	state := mkState("12D3KooWAlice", "12D3KooWBob")
	for _, width := range []int{40, 60, 80, 120, 180} {
		out := RenderTopology(width, 20, state)
		for i, line := range strings.Split(out, "\n") {
			if visualWidth(line) > width {
				t.Errorf("width=%d line[%d] is %d cols, exceeds limit:\n%q", width, i, visualWidth(line), line)
			}
		}
	}
}

// TestRenderTopologySingleEndpointRendersStar is a regression guard: with
// exactly one endpoint registered, the topology renderer must keep producing
// the v0.0.1 single-hub star — even after multi-hub support lands.
func TestRenderTopologySingleEndpointRendersStar(t *testing.T) {
	state := mkState("12D3KooWAlice", "12D3KooWBob", "12D3KooWCarol")
	if len(state.Endpoints) != 1 {
		t.Fatalf("test setup: want 1 endpoint, got %d", len(state.Endpoints))
	}
	out := RenderTopology(120, 24, state)
	// Hub is the local self peer, rendered as "◆ <short>".
	selfLbl := "◆ " + shortPeer(state.LocalIdentity().PeerID)
	if !strings.Contains(out, selfLbl) {
		t.Fatalf("single-endpoint output missing hub label %q:\n%s", selfLbl, out)
	}
	for _, p := range []string{"12D3KooWAlice", "12D3KooWBob", "12D3KooWCarol"} {
		if !strings.Contains(out, shortPeer(p)) {
			t.Errorf("single-endpoint output missing peer %s:\n%s", p, out)
		}
	}
	// At width 120 the star renderer draws diagonal edges; the multi-hub
	// fall-through must not strip those.
	if !strings.ContainsAny(out, "╱╲─│") {
		t.Errorf("expected edge characters in single-endpoint star, got:\n%s", out)
	}
}

// TestRenderTopologyMultiEndpointShowsAllHubs covers the N>1 branch: every
// registered endpoint's label must appear in the canvas at least once, and
// the canvas must not exceed the requested width on any line.
func TestRenderTopologyMultiEndpointShowsAllHubs(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{
			PeerID: "12D3KooWLocalAAAAAAAAAAAAAAAAAAAAA",
		}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{
			PeerID: "12D3KooWSeedAAAAAAAAAAAAAAAAAAAAAA",
		}).
		ApplySnapshot(model.LocalEndpoint, model.Snapshot{
			At: at,
			Peers: []model.PeerView{
				{PeerID: "12D3KooWSharedZZZZZZ", Multiaddr: "/ip4/9.9.9.9/tcp/9171"},
			},
		}).
		ApplySnapshot(model.EndpointID("seed"), model.Snapshot{
			At: at,
			Peers: []model.PeerView{
				{PeerID: "12D3KooWSharedZZZZZZ", Multiaddr: "/ip4/9.9.9.9/tcp/9171"},
				{PeerID: "12D3KooWSeedOnlyYY", Multiaddr: "/ip4/8.8.8.8/tcp/9171"},
			},
		})

	out := RenderTopology(140, 24, state)

	// Both endpoint labels visible.
	for _, lbl := range []string{"local", "seed"} {
		if !strings.Contains(out, lbl) {
			t.Errorf("multi-hub output missing endpoint label %q:\n%s", lbl, out)
		}
	}
	// Shared peer present exactly once.
	shared := shortPeer("12D3KooWSharedZZZZZZ")
	if c := strings.Count(out, shared); c != 1 {
		t.Errorf("shared peer rendered %d times, want exactly 1:\n%s", c, out)
	}
	// Width respected.
	for i, line := range strings.Split(out, "\n") {
		if visualWidth(line) > 140 {
			t.Errorf("line %d is %d cols, exceeds 140:\n%q", i, visualWidth(line), line)
		}
	}
}

// TestRenderTopologyN3OverlappingMemberships exercises the union-of-peers
// algorithm with three endpoints where peers fall into every membership
// pattern (exclusive, pairwise, shared-by-all). The renderer must:
//   - show all three hub labels
//   - render each unique peer exactly once (shared peer is one node, not three)
//   - never overflow the requested width
func TestRenderTopologyN3OverlappingMemberships(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	mk := func(ids ...string) []model.PeerView {
		out := make([]model.PeerView, len(ids))
		for i, id := range ids {
			out[i] = model.PeerView{PeerID: id, Multiaddr: "/ip4/9.9.9.9/tcp/9171"}
		}
		return out
	}
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelfFFFFFF"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedSelfFFFFFF"}).
		SetIdentity(model.EndpointID("w1"), model.NodeIdentity{PeerID: "12D3KooWW1SelfFFFFFF"}).
		ApplySnapshot(model.LocalEndpoint, model.Snapshot{
			At:    at,
			Peers: mk("12D3KooWPeerShared", "12D3KooWPeerLocalSeed", "12D3KooWPeerLocalOnly"),
		}).
		ApplySnapshot(model.EndpointID("seed"), model.Snapshot{
			At:    at,
			Peers: mk("12D3KooWPeerShared", "12D3KooWPeerLocalSeed", "12D3KooWPeerSeedW1"),
		}).
		ApplySnapshot(model.EndpointID("w1"), model.Snapshot{
			At:    at,
			Peers: mk("12D3KooWPeerShared", "12D3KooWPeerSeedW1"),
		})

	out := RenderTopology(160, 28, state)

	// All hubs present.
	for _, lbl := range []string{"local", "seed", "w1"} {
		if !strings.Contains(out, lbl) {
			t.Errorf("N=3 output missing hub %q:\n%s", lbl, out)
		}
	}

	// Every unique peer rendered exactly once.
	uniquePeers := []string{
		"12D3KooWPeerShared",
		"12D3KooWPeerLocalSeed",
		"12D3KooWPeerLocalOnly",
		"12D3KooWPeerSeedW1",
	}
	for _, p := range uniquePeers {
		short := shortPeer(p)
		if c := strings.Count(out, short); c != 1 {
			t.Errorf("peer %s rendered %d times, want 1:\n%s", p, c, out)
		}
	}

	// Width respected.
	for i, line := range strings.Split(out, "\n") {
		if visualWidth(line) > 160 {
			t.Errorf("line %d is %d cols, exceeds 160:\n%q", i, visualWidth(line), line)
		}
	}
}

// TestRenderTopologyMultiHubNarrowFallback verifies that below 80 cols the
// multi-hub renderer falls back to a per-endpoint vertical list (per plan
// B.4 "below 80 cols, fall back to a per-endpoint vertical list").
func TestRenderTopologyMultiHubNarrowFallback(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalFFFFFF"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedFFFFFF"}).
		ApplySnapshot(model.LocalEndpoint, model.Snapshot{
			At:    at,
			Peers: []model.PeerView{{PeerID: "12D3KooWAlice"}},
		}).
		ApplySnapshot(model.EndpointID("seed"), model.Snapshot{
			At:    at,
			Peers: []model.PeerView{{PeerID: "12D3KooWBob"}},
		})

	out := RenderTopology(70, 24, state)

	// Should not contain the diagonal edges of the multi-hub star.
	if strings.ContainsAny(out, "╱╲") {
		t.Errorf("narrow multi-hub fallback should not contain diagonal edges:\n%s", out)
	}
	// Both endpoint labels and both peers visible.
	for _, want := range []string{"local", "seed", shortPeer("12D3KooWAlice"), shortPeer("12D3KooWBob")} {
		if !strings.Contains(out, want) {
			t.Errorf("narrow multi-hub output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderTopologyNarrowFallsBackToVerticalList(t *testing.T) {
	state := mkState("12D3KooWAlice", "12D3KooWBob", "12D3KooWCarol")
	out := RenderTopology(50, 20, state)

	// In the narrow fallback we expect one peer per line and no box-drawing
	// edge characters that the star renderer uses.
	for _, edge := range []string{"╱", "╲"} {
		if strings.Contains(out, edge) {
			t.Errorf("narrow fallback should not draw diagonal edges, but contains %q:\n%s", edge, out)
		}
	}
	// Each peer should be on its own line.
	for _, p := range []string{"12D3KooWAlice", "12D3KooWBob", "12D3KooWCarol"} {
		short := shortPeer(p)
		// Count occurrences (we expect at least one per peer)
		if !strings.Contains(out, short) {
			t.Errorf("peer %s missing from narrow output:\n%s", p, out)
		}
	}
}
