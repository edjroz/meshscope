package actions

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/ipfs/go-cid"
	"github.com/sourcenetwork/corekv/blockstore"
	"github.com/sourcenetwork/defradb/client"
	"github.com/sourcenetwork/defradb/client/options"
)

// fakeP2P records every call the adapter makes against client.P2P. Only
// the methods the adapter touches need real bodies; everything else
// returns zero values so the compiler accepts the interface.
type fakeP2P struct {
	connectAddrs    []string
	disconnectAddrs []string

	addRepAddrs   []string
	addRepOptions options.AddReplicatorOptions

	deleteRepID      string
	deleteRepOptions options.DeleteReplicatorOptions

	addP2PColls    []string
	deleteP2PColls []string

	returnErr error
}

func (f *fakeP2P) PeerInfo(_ context.Context, _ ...options.Enumerable[options.PeerInfoOptions]) ([]string, error) {
	return nil, nil
}
func (f *fakeP2P) ActivePeers(_ context.Context, _ ...options.Enumerable[options.ActivePeersOptions]) ([]string, error) {
	return nil, nil
}
func (f *fakeP2P) Connect(_ context.Context, addrs []string, _ ...options.Enumerable[options.ConnectOptions]) error {
	f.connectAddrs = append([]string(nil), addrs...)
	return f.returnErr
}
func (f *fakeP2P) Disconnect(_ context.Context, addrs []string, _ ...options.Enumerable[options.DisconnectOptions]) error {
	f.disconnectAddrs = append([]string(nil), addrs...)
	return f.returnErr
}
func (f *fakeP2P) AddReplicator(
	_ context.Context,
	addrs []string,
	opts ...options.Enumerable[options.AddReplicatorOptions],
) error {
	f.addRepAddrs = append([]string(nil), addrs...)
	applyOpts(&f.addRepOptions, opts)
	return f.returnErr
}
func (f *fakeP2P) DeleteReplicator(
	_ context.Context,
	id string,
	opts ...options.Enumerable[options.DeleteReplicatorOptions],
) error {
	f.deleteRepID = id
	applyOpts(&f.deleteRepOptions, opts)
	return f.returnErr
}

// applyOpts drains an Enumerable[func(*T)] and applies each function in
// order to target. Mirrors the helper DefraDB uses internally.
func applyOpts[T any](target *T, opts []options.Enumerable[T]) {
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		for {
			has, err := opt.Next()
			if err != nil || !has {
				break
			}
			fn, err := opt.Value()
			if err != nil {
				break
			}
			if fn != nil {
				fn(target)
			}
		}
		opt.Reset()
	}
}
func (f *fakeP2P) ListReplicators(_ context.Context, _ ...options.Enumerable[options.ListReplicatorsOptions]) ([]client.Replicator, error) {
	return nil, nil
}
func (f *fakeP2P) AddP2PCollections(_ context.Context, ids []string, _ ...options.Enumerable[options.AddP2PCollectionsOptions]) error {
	f.addP2PColls = append([]string(nil), ids...)
	return f.returnErr
}
func (f *fakeP2P) DeleteP2PCollections(_ context.Context, ids []string, _ ...options.Enumerable[options.DeleteP2PCollectionsOptions]) error {
	f.deleteP2PColls = append([]string(nil), ids...)
	return f.returnErr
}
func (f *fakeP2P) ListP2PCollections(_ context.Context, _ ...options.Enumerable[options.ListP2PCollectionsOptions]) ([]string, error) {
	return nil, nil
}
func (f *fakeP2P) AddP2PDocuments(_ context.Context, _ []string, _ ...options.Enumerable[options.AddP2PDocumentsOptions]) error {
	return nil
}
func (f *fakeP2P) DeleteP2PDocuments(_ context.Context, _ []string, _ ...options.Enumerable[options.DeleteP2PDocumentsOptions]) error {
	return nil
}
func (f *fakeP2P) ListP2PDocuments(_ context.Context, _ ...options.Enumerable[options.ListP2PDocumentsOptions]) ([]string, error) {
	return nil, nil
}
func (f *fakeP2P) SyncDocuments(_ context.Context, _ string, _ []string, _ ...options.Enumerable[options.SyncDocumentsOptions]) error {
	return nil
}
func (f *fakeP2P) SyncCollectionVersions(_ context.Context, _ []string, _ ...options.Enumerable[options.SyncCollectionVersionsOptions]) error {
	return nil
}
func (f *fakeP2P) SyncBranchableCollection(_ context.Context, _ string, _ ...options.Enumerable[options.SyncBranchableCollectionOptions]) error {
	return nil
}

// silence unused-import linters: io, blockstore, cid would be needed only
// if we ever extended fakeP2P with the Host methods; keep them imported
// here so future tests in this file can reuse the type as a Host fake
// without a new round of import dance.
var (
	_ = io.EOF
	_ = blockstore.IPLDStore(nil)
	_ = cid.Cid{}
)

func TestEmbeddedConnectForwards(t *testing.T) {
	p := &fakeP2P{}
	a := NewFromP2P(p)
	if err := a.Connect(context.Background(), []string{"/ip4/1.2.3.4/tcp/9171/p2p/abc"}); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if got := p.connectAddrs; len(got) != 1 || got[0] != "/ip4/1.2.3.4/tcp/9171/p2p/abc" {
		t.Errorf("connectAddrs = %v", got)
	}
}

func TestEmbeddedConnectPropagatesError(t *testing.T) {
	wantErr := errors.New("nope")
	p := &fakeP2P{returnErr: wantErr}
	a := NewFromP2P(p)
	err := a.Connect(context.Background(), []string{"/ip4/1/tcp/2"})
	if !errors.Is(err, wantErr) {
		t.Errorf("Connect err = %v, want %v", err, wantErr)
	}
}

func TestEmbeddedAddReplicatorSetsCollectionNames(t *testing.T) {
	p := &fakeP2P{}
	a := NewFromP2P(p)
	err := a.AddReplicator(
		context.Background(),
		[]string{"/ip4/1.1.1.1/tcp/9171/p2p/abc"},
		[]string{"User", "Post"},
	)
	if err != nil {
		t.Fatalf("AddReplicator: %v", err)
	}
	if got := p.addRepAddrs; len(got) != 1 || got[0] != "/ip4/1.1.1.1/tcp/9171/p2p/abc" {
		t.Errorf("addRepAddrs = %v", got)
	}
	want := []string{"User", "Post"}
	if got := p.addRepOptions.CollectionNames; !equalStrings(got, want) {
		t.Errorf("addRepOptions.CollectionNames = %v, want %v", got, want)
	}
}

func TestEmbeddedAddReplicatorEmptyCollectionsAllowed(t *testing.T) {
	// nil collections means "replicate everything" per DefraDB semantics;
	// SetCollectionNames(nil) is a no-op so CollectionNames stays nil.
	p := &fakeP2P{}
	a := NewFromP2P(p)
	if err := a.AddReplicator(context.Background(), []string{"/x"}, nil); err != nil {
		t.Fatalf("AddReplicator: %v", err)
	}
	if got := p.addRepOptions.CollectionNames; len(got) != 0 {
		t.Errorf("CollectionNames = %v, want empty", got)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestEmbeddedDisconnectForwards(t *testing.T) {
	p := &fakeP2P{}
	a := NewFromP2P(p)
	if err := a.Disconnect(context.Background(), []string{"/ip4/1.2.3.4/tcp/9171/p2p/abc"}); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	if got := p.disconnectAddrs; len(got) != 1 || got[0] != "/ip4/1.2.3.4/tcp/9171/p2p/abc" {
		t.Errorf("disconnectAddrs = %v", got)
	}
}

func TestEmbeddedDeleteReplicatorForwards(t *testing.T) {
	p := &fakeP2P{}
	a := NewFromP2P(p)
	if err := a.DeleteReplicator(
		context.Background(),
		"12D3KooWAlice",
		[]string{"User"},
	); err != nil {
		t.Fatalf("DeleteReplicator: %v", err)
	}
	if p.deleteRepID != "12D3KooWAlice" {
		t.Errorf("deleteRepID = %q", p.deleteRepID)
	}
	if got := p.deleteRepOptions.CollectionNames; !equalStrings(got, []string{"User"}) {
		t.Errorf("deleteRepOptions.CollectionNames = %v", got)
	}
}

func TestEmbeddedAddP2PCollectionsForwards(t *testing.T) {
	p := &fakeP2P{}
	a := NewFromP2P(p)
	if err := a.AddP2PCollections(context.Background(), []string{"User", "Post"}); err != nil {
		t.Fatalf("AddP2PCollections: %v", err)
	}
	if got := p.addP2PColls; !equalStrings(got, []string{"User", "Post"}) {
		t.Errorf("addP2PColls = %v", got)
	}
}

func TestEmbeddedDeleteP2PCollectionsForwards(t *testing.T) {
	p := &fakeP2P{}
	a := NewFromP2P(p)
	if err := a.DeleteP2PCollections(context.Background(), []string{"User"}); err != nil {
		t.Fatalf("DeleteP2PCollections: %v", err)
	}
	if got := p.deleteP2PColls; !equalStrings(got, []string{"User"}) {
		t.Errorf("deleteP2PColls = %v", got)
	}
}
