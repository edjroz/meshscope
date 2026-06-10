package model

import (
	"testing"
	"time"
)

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

	state = state.ApplySnapshot(snap)

	if _, ok := state.Peers["stale-peer"]; ok {
		t.Errorf("stale peer should have been removed by snapshot")
	}
	if _, ok := state.Peers["fresh-peer"]; !ok {
		t.Errorf("fresh peer missing after snapshot")
	}
	if got := len(state.Replicators); got != 1 {
		t.Errorf("Replicators len = %d, want 1", got)
	}
	if got := state.Replicators["fresh-peer"].Status; got != ReplicatorActive {
		t.Errorf("Status = %v, want ReplicatorActive", got)
	}
	if got := state.P2PCollections; len(got) != 2 || got[0] != "User" || got[1] != "Post" {
		t.Errorf("P2PCollections = %v, want [User Post]", got)
	}
	if !state.LastSnapshotAt.Equal(at.Add(time.Second)) {
		t.Errorf("LastSnapshotAt = %v, want %v", state.LastSnapshotAt, at.Add(time.Second))
	}
}

func TestApplyPeerDisconnectedRemovesPeer(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := State{}.ApplyPeerConnected("12D3KooWPeerA", "/ip4/1.2.3.4/tcp/9171", at)

	state = state.ApplyPeerDisconnected("12D3KooWPeerA", at.Add(time.Second))

	if _, ok := state.Peers["12D3KooWPeerA"]; ok {
		t.Fatalf("peer 12D3KooWPeerA should have been removed")
	}
}

func TestApplyPeerDisconnectedUnknownPeerIsNoop(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	state := State{}.ApplyPeerDisconnected("12D3KooWNobody", at)

	if len(state.Peers) != 0 {
		t.Fatalf("Peers len = %d, want 0", len(state.Peers))
	}
}

func TestApplyPeerConnectedAddsPeer(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := State{}

	state = state.ApplyPeerConnected("12D3KooWPeerA", "/ip4/1.2.3.4/tcp/9171", at)

	if got := len(state.Peers); got != 1 {
		t.Fatalf("Peers len = %d, want 1", got)
	}
	p, ok := state.Peers["12D3KooWPeerA"]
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
