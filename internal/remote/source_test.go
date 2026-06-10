package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/edjroz/defra-control/internal/model"
)

// fakeDefra spins up a httptest.Server that answers the subset of DefraDB's
// /api/v0 routes the snapshot.Source needs. It records the auth header it
// saw so we can assert bearer-token propagation.
type fakeDefra struct {
	t       *testing.T
	srv     *httptest.Server
	authSaw string

	peerInfo       []string
	activePeers    []string
	replicators    string // raw json
	p2pCollections []string
}

func newFakeDefra(t *testing.T) *fakeDefra {
	t.Helper()
	f := &fakeDefra{t: t}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v0/p2p/info", func(w http.ResponseWriter, r *http.Request) {
		f.authSaw = r.Header.Get("Authorization")
		writeJSON(w, f.peerInfo)
	})
	mux.HandleFunc("/api/v0/p2p/active-peers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, f.activePeers)
	})
	mux.HandleFunc("/api/v0/p2p/replicators", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := f.replicators
		if body == "" {
			body = "[]"
		}
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/api/v0/p2p/collections", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, f.p2pCollections)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestSourceEndpointIDReturnsConfiguredID(t *testing.T) {
	f := newFakeDefra(t)
	s, err := NewSource(model.EndpointID("seed"), f.srv.URL, "")
	if err != nil {
		t.Fatalf("NewSource: %v", err)
	}
	if got := s.EndpointID(); got != model.EndpointID("seed") {
		t.Fatalf("EndpointID = %q, want %q", got, "seed")
	}
}

func TestSourcePeerInfoExtractsPeerID(t *testing.T) {
	f := newFakeDefra(t)
	f.peerInfo = []string{
		"/ip4/127.0.0.1/tcp/9171/p2p/12D3KooWSeedPeerXXXX",
		"/ip4/10.0.0.5/tcp/9171/p2p/12D3KooWSeedPeerXXXX",
	}
	s, err := NewSource("seed", f.srv.URL, "")
	if err != nil {
		t.Fatalf("NewSource: %v", err)
	}
	pi, err := s.PeerInfo(context.Background())
	if err != nil {
		t.Fatalf("PeerInfo: %v", err)
	}
	if pi.ID != "12D3KooWSeedPeerXXXX" {
		t.Errorf("PeerID = %q, want extracted peer id", pi.ID)
	}
	if len(pi.Addresses) != 2 {
		t.Errorf("Addresses = %v, want 2 entries", pi.Addresses)
	}
}

func TestSourceConnectedPeersGroupsByPeerID(t *testing.T) {
	f := newFakeDefra(t)
	f.activePeers = []string{
		"/ip4/1.1.1.1/tcp/9171/p2p/12D3KooWAlice",
		"/ip4/2.2.2.2/tcp/9171/p2p/12D3KooWAlice",
		"/ip4/3.3.3.3/tcp/9171/p2p/12D3KooWBob",
	}
	s, err := NewSource("seed", f.srv.URL, "")
	if err != nil {
		t.Fatalf("NewSource: %v", err)
	}
	peers, err := s.ConnectedPeers(context.Background())
	if err != nil {
		t.Fatalf("ConnectedPeers: %v", err)
	}
	if len(peers) != 2 {
		t.Fatalf("len(peers) = %d, want 2 (alice+bob)", len(peers))
	}
	got := map[string]int{}
	for _, p := range peers {
		got[p.PeerID] = len(p.Multiaddrs)
	}
	if got["12D3KooWAlice"] != 2 {
		t.Errorf("alice multiaddrs = %d, want 2", got["12D3KooWAlice"])
	}
	if got["12D3KooWBob"] != 1 {
		t.Errorf("bob multiaddrs = %d, want 1", got["12D3KooWBob"])
	}
}

func TestSourceGetAllReplicatorsDecodesRows(t *testing.T) {
	f := newFakeDefra(t)
	f.replicators = `[
		{"info":{"id":"12D3KooWAlice","addrs":[]},"schemas":["User"],"status":1,"lastStatusChange":"2026-06-10T12:00:00Z"},
		{"info":{"id":"12D3KooWBob","addrs":[]},"schemas":["Order"],"status":0,"lastStatusChange":"2026-06-10T12:00:00Z"}
	]`
	s, err := NewSource("seed", f.srv.URL, "")
	if err != nil {
		t.Fatalf("NewSource: %v", err)
	}
	reps, err := s.GetAllReplicators(context.Background())
	if err != nil {
		t.Fatalf("GetAllReplicators: %v", err)
	}
	if len(reps) != 2 {
		t.Fatalf("len(reps) = %d, want 2", len(reps))
	}
}

func TestSourceGetAllP2PCollectionsDecodesList(t *testing.T) {
	f := newFakeDefra(t)
	f.p2pCollections = []string{"User", "Order"}
	s, err := NewSource("seed", f.srv.URL, "")
	if err != nil {
		t.Fatalf("NewSource: %v", err)
	}
	got, err := s.GetAllP2PCollections(context.Background())
	if err != nil {
		t.Fatalf("GetAllP2PCollections: %v", err)
	}
	if len(got) != 2 || got[0] != "User" || got[1] != "Order" {
		t.Fatalf("collections = %v, want [User Order]", got)
	}
}

func TestSourceErrorPathSurfacesClassifiableMessage(t *testing.T) {
	// When the server returns 503 with a defradb-shaped error envelope,
	// the resulting error must carry the canonical text so ClassifyError
	// can promote it to EndpointP2PDisabled.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"p2p network is disabled"}`))
	}))
	defer srv.Close()
	s, err := NewSource("seed", srv.URL, "")
	if err != nil {
		t.Fatalf("NewSource: %v", err)
	}
	_, callErr := s.PeerInfo(context.Background())
	if callErr == nil {
		t.Fatal("expected error from 503 server")
	}
	if got := ClassifyError(callErr); got != model.EndpointP2PDisabled {
		t.Errorf("ClassifyError = %v, want EndpointP2PDisabled (err=%v)", got, callErr)
	}
}

func TestSourceForwardsBearerToken(t *testing.T) {
	f := newFakeDefra(t)
	f.peerInfo = []string{"/ip4/127.0.0.1/tcp/9171/p2p/12D3KooWX"}
	s, err := NewSource("seed", f.srv.URL, "shhh")
	if err != nil {
		t.Fatalf("NewSource: %v", err)
	}
	if _, err := s.PeerInfo(context.Background()); err != nil {
		t.Fatalf("PeerInfo: %v", err)
	}
	if !strings.Contains(f.authSaw, "shhh") {
		t.Errorf("Authorization header = %q, want it to contain bearer token 'shhh'", f.authSaw)
	}
}
