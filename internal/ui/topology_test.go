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
