package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/edjroz/defra-control/internal/model"
)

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
			if visibleLen(line) > width {
				t.Errorf("width=%d line[%d] is %d cols, exceeds limit:\n%q", width, i, visibleLen(line), line)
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
		if visibleLen(line) > 140 {
			t.Errorf("line %d is %d cols, exceeds 140:\n%q", i, visibleLen(line), line)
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
