package model

import (
	"testing"
	"time"
)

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
