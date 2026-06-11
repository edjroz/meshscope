//go:build visualcheck

package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/edjroz/defra-control/internal/model"
)


func TestVisualCheckTopology(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := model.State{}.SetIdentity(model.LocalEndpoint, model.NodeIdentity{
		PeerID: "12D3KooWSelfXXXXXXXXXXXXXXXXXXXXXX",
	})
	peers := []string{"alice12345678", "bob12345678", "carol1234567", "dave12345678", "eve123456789",
		"frank1234567", "gwen12345678"}
	for _, p := range peers {
		state = state.ApplyPeerConnected(p, "/ip4/1.1.1.1/tcp/9171", at)
	}
	for _, w := range []int{80, 120} {
		for _, h := range []int{16, 20} {
			fmt.Printf("--- w=%d h=%d ---\n%s\n", w, h, RenderTopology(w, h, state))
		}
	}
}

// TestVisualCheckMultiHubFifteenWorkers reproduces the user's 15-worker
// scale-rig case at 210x35: local + seed + 15 workers, every worker
// passed as a registered endpoint with a known PeerID, and each worker
// reported as a peer of every other worker by seed. The expected
// rendering is a 17-hub mesh with direct hub-to-hub edges and NO peer
// nodes labelled by PeerID.
func TestVisualCheckMultiHubFifteenWorkers(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	workerPeerIDs := make([]string, 15)
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelfFFFFFF"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedSelfFFFFFF"})
	for i := 0; i < 15; i++ {
		pid := fmt.Sprintf("12D3KooWWorker%02dSelfFFFFFF", i+1)
		workerPeerIDs[i] = pid
		state = state.SetIdentity(model.EndpointID(fmt.Sprintf("w%d", i+1)), model.NodeIdentity{PeerID: pid})
	}
	// Seed sees every worker as a peer (the typical scale-rig topology).
	seedPeers := make([]model.PeerView, len(workerPeerIDs))
	for i, pid := range workerPeerIDs {
		seedPeers[i] = model.PeerView{PeerID: pid}
	}
	state = state.ApplySnapshot(model.EndpointID("seed"), model.Snapshot{At: at, Peers: seedPeers})

	fmt.Printf("--- 15-worker scale rig at 210x35 ---\n%s\n", RenderTopology(210, 35, state))
}

// TestVisualCheckMultiHubFromUserScreenshot mirrors the four-endpoint
// scale-rig case the user reported as "convoluted" (~210x35 terminal),
// so we can eyeball the new colored layout side-by-side.
func TestVisualCheckMultiHubFromUserScreenshot(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	mk := func(ids ...string) []model.PeerView {
		out := make([]model.PeerView, len(ids))
		for i, id := range ids {
			out[i] = model.PeerView{PeerID: id, Multiaddr: "/ip4/9.9.9.9/tcp/9171"}
		}
		return out
	}
	shared := []string{"12D3KooWPbfvZDJauCLAAziQ", "12D3KooWo3XPJYDx", "12D3KooWjQ3Egdwg",
		"12D3KooW1wJdZB53", "12D3KooW65wK15jA", "12D3KooW6pfNX3q2"}
	state := model.State{}.
		SetIdentity(model.LocalEndpoint, model.NodeIdentity{PeerID: "12D3KooWLocalSelfFFFFFF"}).
		SetIdentity(model.EndpointID("seed"), model.NodeIdentity{PeerID: "12D3KooWSeedSelfFFFFFF"}).
		SetIdentity(model.EndpointID("w1"), model.NodeIdentity{PeerID: "12D3KooWW1SelfFFFFFF"}).
		SetIdentity(model.EndpointID("w2"), model.NodeIdentity{PeerID: "12D3KooWW2SelfFFFFFF"}).
		ApplySnapshot(model.LocalEndpoint, model.Snapshot{
			At:    at,
			Peers: mk("12D3KooWLocalOnly"),
			Replicators: []model.ReplicatorView{
				{PeerID: "12D3KooWPbfvZDJauCLAAziQ", Collections: []string{"User"}, Status: model.ReplicatorActive},
			},
		}).
		ApplySnapshot(model.EndpointID("seed"), model.Snapshot{At: at, Peers: mk(shared...)}).
		ApplySnapshot(model.EndpointID("w1"), model.Snapshot{At: at, Peers: mk(shared...)}).
		ApplySnapshot(model.EndpointID("w2"), model.Snapshot{At: at, Peers: mk(shared...)})

	fmt.Printf("--- w=210 h=35 (user's terminal size) ---\n%s\n", RenderTopology(210, 35, state))
	fmt.Printf("--- w=160 h=28 ---\n%s\n", RenderTopology(160, 28, state))
}
