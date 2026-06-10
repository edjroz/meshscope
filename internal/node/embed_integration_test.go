//go:build integration

package node

import (
	"context"
	"testing"
	"time"
)

func TestEmbeddedStartCloseEphemeral(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	e, err := Start(ctx, Config{
		Ephemeral:   true,
		DisableP2P:  true,
		DisableHTTP: true,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = e.Close(context.Background()) })

	if e.Node == nil {
		t.Fatal("Embedded.Node is nil after Start")
	}
	if e.Node.DB == nil {
		t.Fatal("Embedded.Node.DB is nil after Start")
	}

	// We can subscribe to the bus on a freshly started DB.
	sub, err := e.Node.DB.Events().Subscribe()
	if err != nil {
		t.Fatalf("Events().Subscribe: %v", err)
	}
	e.Node.DB.Events().Unsubscribe(sub)
}

func TestEmbeddedSourceMethodsWorkWithP2P(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	e, err := Start(ctx, Config{
		Ephemeral:   true,
		DisableHTTP: true,
		P2PListen:   []string{"/ip4/127.0.0.1/tcp/0"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = e.Close(context.Background()) })

	// PeerInfo must yield our own libp2p host's multiaddrs and PeerID.
	pi, err := e.PeerInfo(ctx)
	if err != nil {
		t.Fatalf("PeerInfo: %v", err)
	}
	if pi.ID == "" {
		t.Errorf("PeerInfo.ID is empty; multiaddrs=%v", pi.Addresses)
	}
	if len(pi.Addresses) == 0 {
		t.Errorf("PeerInfo.Addresses is empty")
	}

	// We are not connected to anyone, so ConnectedPeers must succeed and be empty.
	peers, err := e.ConnectedPeers(ctx)
	if err != nil {
		t.Fatalf("ConnectedPeers: %v", err)
	}
	if len(peers) != 0 {
		t.Errorf("ConnectedPeers = %v, want []", peers)
	}

	reps, err := e.GetAllReplicators(ctx)
	if err != nil {
		t.Fatalf("GetAllReplicators: %v", err)
	}
	if len(reps) != 0 {
		t.Errorf("GetAllReplicators = %v, want []", reps)
	}

	cols, err := e.GetAllP2PCollections(ctx)
	if err != nil {
		t.Fatalf("GetAllP2PCollections: %v", err)
	}
	if len(cols) != 0 {
		t.Errorf("GetAllP2PCollections = %v, want []", cols)
	}
}
