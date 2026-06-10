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
