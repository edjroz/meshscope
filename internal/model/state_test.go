package model

import (
	"testing"
	"time"
)

func TestSetIdentityStoresPeerIDAndMultiaddrs(t *testing.T) {
	state := State{}.SetIdentity(LocalEndpoint, NodeIdentity{
		PeerID:     "12D3KooWSelf",
		Multiaddrs: []string{"/ip4/0.0.0.0/tcp/9171"},
	})

	id := state.LocalIdentity()
	if id.PeerID != "12D3KooWSelf" {
		t.Errorf("PeerID = %q, want %q", id.PeerID, "12D3KooWSelf")
	}
	if got := id.Multiaddrs; len(got) != 1 || got[0] != "/ip4/0.0.0.0/tcp/9171" {
		t.Errorf("Multiaddrs = %v, want [/ip4/0.0.0.0/tcp/9171]", got)
	}
}

func TestAppendEventRingBufferDropsOldestPastCapacity(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := State{EventCap: 3}

	for i, name := range []string{"a", "b", "c", "d", "e"} {
		state = state.AppendEvent(EventEntry{
			Name:    name,
			At:      at.Add(time.Duration(i) * time.Second),
			Summary: name + "-summary",
		})
	}

	if got := len(state.Events); got != 3 {
		t.Fatalf("Events len = %d, want 3 (capacity)", got)
	}
	want := []string{"c", "d", "e"}
	for i, name := range want {
		if state.Events[i].Name != name {
			t.Errorf("Events[%d].Name = %q, want %q", i, state.Events[i].Name, name)
		}
	}
}

func TestAppendEventDefaultsToReasonableCap(t *testing.T) {
	state := State{}
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	for i := 0; i < DefaultEventCap+10; i++ {
		state = state.AppendEvent(EventEntry{Name: "x", At: at})
	}

	if got := len(state.Events); got != DefaultEventCap {
		t.Errorf("Events len = %d, want %d (default cap)", got, DefaultEventCap)
	}
}

func TestTwoEndpointsCoexistWithoutCrossContamination(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	seed := EndpointID("seed")
	worker := EndpointID("w1")

	state := State{}.ApplySnapshot(seed, Snapshot{
		At:    at,
		Peers: []PeerView{{PeerID: "alice"}, {PeerID: "bob"}},
		Replicators: []ReplicatorView{
			{PeerID: "alice", Collections: []string{"User"}, Status: ReplicatorActive},
		},
		P2PCollections: []string{"User"},
	})
	state = state.ApplySnapshot(worker, Snapshot{
		At:    at,
		Peers: []PeerView{{PeerID: "carol"}},
	})

	// Per-endpoint isolation
	if len(state.Peers[seed]) != 2 {
		t.Errorf("seed peers = %d, want 2", len(state.Peers[seed]))
	}
	if len(state.Peers[worker]) != 1 {
		t.Errorf("worker peers = %d, want 1", len(state.Peers[worker]))
	}
	if _, ok := state.Peers[worker]["alice"]; ok {
		t.Errorf("worker should not see seed's alice peer")
	}
	if _, ok := state.Peers[seed]["carol"]; ok {
		t.Errorf("seed should not see worker's carol peer")
	}

	// Aggregate counts use a set union — alice/bob/carol = 3 distinct peers
	if got := state.PeerCount(); got != 3 {
		t.Errorf("PeerCount = %d, want 3", got)
	}
	// Only seed has replicators; total = 1
	if got := state.ReplicatorCount(); got != 1 {
		t.Errorf("ReplicatorCount = %d, want 1", got)
	}

	// Endpoints registered in arrival order
	if len(state.Endpoints) != 2 {
		t.Fatalf("Endpoints len = %d, want 2", len(state.Endpoints))
	}
	if state.Endpoints[0].ID != seed || state.Endpoints[1].ID != worker {
		t.Errorf("endpoint order = %v, want [seed w1]", state.Endpoints)
	}

	// A snapshot on one endpoint must NOT clobber the other endpoint's data.
	state = state.ApplySnapshot(seed, Snapshot{At: at.Add(time.Second)}) // empty snapshot
	if _, ok := state.Peers[worker]["carol"]; !ok {
		t.Errorf("worker carol gone after seed re-snapshot — leakage between endpoints")
	}
}

// PeerCount treats peers that show up under multiple endpoints as one peer.
func TestPeerCountUnionsAcrossEndpoints(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := State{}.
		ApplySnapshot("a", Snapshot{At: at, Peers: []PeerView{{PeerID: "shared"}, {PeerID: "only-a"}}}).
		ApplySnapshot("b", Snapshot{At: at, Peers: []PeerView{{PeerID: "shared"}, {PeerID: "only-b"}}})

	if got := state.PeerCount(); got != 3 {
		t.Errorf("PeerCount = %d, want 3 (shared counted once)", got)
	}
}

func TestApplySnapshotReplacesPeersAndReplicators(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := State{}.
		ApplyPeerConnected("stale-peer", "/ip4/9.9.9.9/tcp/9171", at)

	snap := Snapshot{
		At: at.Add(time.Second),
		Peers: []PeerView{
			{PeerID: "fresh-peer", Multiaddr: "/ip4/1.1.1.1/tcp/9171", ConnectedAt: at, LastSeen: at.Add(time.Second)},
		},
		Replicators: []ReplicatorView{
			{PeerID: "fresh-peer", Collections: []string{"User"}, Status: ReplicatorActive, LastChange: at},
		},
		P2PCollections: []string{"User", "Post"},
	}

	state = state.ApplySnapshot(LocalEndpoint, snap)

	if _, ok := state.Peers[LocalEndpoint]["stale-peer"]; ok {
		t.Errorf("stale peer should have been removed by snapshot")
	}
	if _, ok := state.Peers[LocalEndpoint]["fresh-peer"]; !ok {
		t.Errorf("fresh peer missing after snapshot")
	}
	if got := len(state.Replicators[LocalEndpoint]); got != 1 {
		t.Errorf("Replicators len = %d, want 1", got)
	}
	if got := state.Replicators[LocalEndpoint]["fresh-peer"].Status; got != ReplicatorActive {
		t.Errorf("Status = %v, want ReplicatorActive", got)
	}
	if got := state.P2PCollections[LocalEndpoint]; len(got) != 2 || got[0] != "User" || got[1] != "Post" {
		t.Errorf("P2PCollections = %v, want [User Post]", got)
	}
	if e := state.Endpoint(LocalEndpoint); e == nil || !e.LastSnapshotAt.Equal(at.Add(time.Second)) {
		t.Errorf("LastSnapshotAt = %v, want %v", e.LastSnapshotAt, at.Add(time.Second))
	}
}

func TestApplyPeerDisconnectedRemovesPeer(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := State{}.ApplyPeerConnected("12D3KooWPeerA", "/ip4/1.2.3.4/tcp/9171", at)

	state = state.ApplyPeerDisconnected("12D3KooWPeerA", at.Add(time.Second))

	if _, ok := state.Peers[LocalEndpoint]["12D3KooWPeerA"]; ok {
		t.Fatalf("peer 12D3KooWPeerA should have been removed")
	}
}

func TestApplyPeerDisconnectedUnknownPeerIsNoop(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	state := State{}.ApplyPeerDisconnected("12D3KooWNobody", at)

	if len(state.Peers[LocalEndpoint]) != 0 {
		t.Fatalf("Peers len = %d, want 0", len(state.Peers[LocalEndpoint]))
	}
}

func TestApplyPeerConnectedAddsPeer(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := State{}

	state = state.ApplyPeerConnected("12D3KooWPeerA", "/ip4/1.2.3.4/tcp/9171", at)

	if got := len(state.Peers[LocalEndpoint]); got != 1 {
		t.Fatalf("Peers len = %d, want 1", got)
	}
	p, ok := state.Peers[LocalEndpoint]["12D3KooWPeerA"]
	if !ok {
		t.Fatalf("peer 12D3KooWPeerA not present")
	}
	if p.Multiaddr != "/ip4/1.2.3.4/tcp/9171" {
		t.Errorf("Multiaddr = %q, want %q", p.Multiaddr, "/ip4/1.2.3.4/tcp/9171")
	}
	if !p.ConnectedAt.Equal(at) {
		t.Errorf("ConnectedAt = %v, want %v", p.ConnectedAt, at)
	}
	if !p.LastSeen.Equal(at) {
		t.Errorf("LastSeen = %v, want %v", p.LastSeen, at)
	}
}
