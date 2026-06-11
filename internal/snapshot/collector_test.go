package snapshot

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sourcenetwork/defradb/client"

	"github.com/edjroz/defra-control/internal/model"
)

type fakeSource struct {
	peerInfo       client.PeerInfo
	peerInfoErr    error
	connected      []ConnectedPeer
	connectedErr   error
	replicators    []client.Replicator
	replicatorsErr error
	p2pCollections []string
	p2pCollErr     error
}

func (f *fakeSource) PeerInfo(ctx context.Context) (client.PeerInfo, error) {
	return f.peerInfo, f.peerInfoErr
}
func (f *fakeSource) ConnectedPeers(ctx context.Context) ([]ConnectedPeer, error) {
	return f.connected, f.connectedErr
}
func (f *fakeSource) GetAllReplicators(ctx context.Context) ([]client.Replicator, error) {
	return f.replicators, f.replicatorsErr
}
func (f *fakeSource) GetAllP2PCollections(ctx context.Context) ([]string, error) {
	return f.p2pCollections, f.p2pCollErr
}
func (f *fakeSource) CollectionDefinitions(ctx context.Context) ([]model.CollectionDef, error) {
	return nil, nil
}

var at = time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

func TestCollectAggregatesAllSources(t *testing.T) {
	src := &fakeSource{
		peerInfo: client.PeerInfo{ID: "self", Addresses: []string{"/ip4/0.0.0.0/tcp/9171"}},
		connected: []ConnectedPeer{
			{PeerID: "alice", Multiaddrs: []string{"/ip4/1.1.1.1/tcp/9171"}, ConnectedAt: at.Add(-time.Minute)},
			{PeerID: "bob", Multiaddrs: []string{"/ip4/2.2.2.2/tcp/9171"}, ConnectedAt: at.Add(-30 * time.Second)},
		},
		replicators: []client.Replicator{
			{ID: "alice", Addresses: []string{"/ip4/1.1.1.1/tcp/9171"}, CollectionIDs: []string{"User"}},
		},
		p2pCollections: []string{"User", "Post"},
	}

	msg := Collect(context.Background(), model.LocalEndpoint, src, at)

	if msg.Err != nil {
		t.Fatalf("Err = %v, want nil", msg.Err)
	}
	if !msg.Snap.At.Equal(at) {
		t.Errorf("Snap.At = %v, want %v", msg.Snap.At, at)
	}
	if len(msg.Snap.Peers) != 2 {
		t.Errorf("Peers len = %d, want 2", len(msg.Snap.Peers))
	}
	if got := msg.Snap.Peers[0].PeerID; got != "alice" {
		t.Errorf("first peer = %q, want alice", got)
	}
	if got := msg.Snap.Peers[0].Multiaddr; got != "/ip4/1.1.1.1/tcp/9171" {
		t.Errorf("first peer multiaddr = %q, want /ip4/1.1.1.1/tcp/9171", got)
	}
	if len(msg.Snap.Replicators) != 1 {
		t.Errorf("Replicators len = %d, want 1", len(msg.Snap.Replicators))
	}
	if got := msg.Snap.P2PCollections; len(got) != 2 || got[0] != "User" || got[1] != "Post" {
		t.Errorf("P2PCollections = %v", got)
	}
	if msg.Identity.PeerID != "self" {
		t.Errorf("Identity.PeerID = %q, want self", msg.Identity.PeerID)
	}
	if msg.Endpoint != model.LocalEndpoint {
		t.Errorf("Endpoint = %q, want %q", msg.Endpoint, model.LocalEndpoint)
	}
}

func TestCollectReportsSourceErrorButReturnsPartialSnapshot(t *testing.T) {
	boom := errors.New("boom")
	src := &fakeSource{
		peerInfo:    client.PeerInfo{ID: "self"},
		connectedErr: boom,
		replicators: []client.Replicator{
			{ID: "alice"},
		},
		p2pCollections: []string{"User"},
	}

	msg := Collect(context.Background(), model.LocalEndpoint, src, at)

	if !errors.Is(msg.Err, boom) {
		t.Errorf("Err = %v, want it to wrap %v", msg.Err, boom)
	}
	// Failing branch yields zero peers but the others still populate.
	if len(msg.Snap.Peers) != 0 {
		t.Errorf("Peers len = %d, want 0 on connectedPeers failure", len(msg.Snap.Peers))
	}
	if len(msg.Snap.Replicators) != 1 {
		t.Errorf("Replicators len = %d, want 1 (unaffected)", len(msg.Snap.Replicators))
	}
	if len(msg.Snap.P2PCollections) != 1 {
		t.Errorf("P2PCollections len = %d, want 1 (unaffected)", len(msg.Snap.P2PCollections))
	}
}
