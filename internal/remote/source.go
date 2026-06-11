package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sourcenetwork/defradb/client"

	"github.com/edjroz/defra-control/internal/model"
	"github.com/edjroz/defra-control/internal/snapshot"
)

// Source is a snapshot.Source backed by a remote DefraDB node's HTTP API.
// It speaks the same routes the embedded node exposes via defradb's http
// package, but we own the transport so we can attach bearer tokens and
// classify status codes without going through defradb's body-only error
// envelope (see ClassifyError).
type Source struct {
	endpoint    model.EndpointID
	baseURL     *url.URL
	apiURL      *url.URL
	bearerToken string
	http        *http.Client
}

// NewSource builds a Source. rawURL is the worker's base URL (e.g.
// http://127.0.0.1:9181); bearer may be empty.
func NewSource(endpoint model.EndpointID, rawURL, bearer string) (*Source, error) {
	if !strings.HasPrefix(rawURL, "http") {
		rawURL = "http://" + rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse remote url %q: %w", rawURL, err)
	}
	return &Source{
		endpoint:    endpoint,
		baseURL:     u,
		apiURL:      u.JoinPath("/api/v0"),
		bearerToken: bearer,
		http:        &http.Client{Timeout: 10 * time.Second},
	}, nil
}

// Compile-time assertion that Source satisfies snapshot.Source.
var _ snapshot.Source = (*Source)(nil)

// EndpointID returns the endpoint id this source is bound to.
func (s *Source) EndpointID() model.EndpointID { return s.endpoint }

// PeerInfo implements snapshot.Source. The DefraDB endpoint returns a list of
// multiaddrs; we extract the trailing /p2p/<id> to populate PeerInfo.ID.
func (s *Source) PeerInfo(ctx context.Context) (client.PeerInfo, error) {
	var addrs []string
	if err := s.getJSON(ctx, "p2p/info", &addrs); err != nil {
		return client.PeerInfo{}, err
	}
	return client.PeerInfo{ID: extractPeerID(addrs), Addresses: addrs}, nil
}

// ConnectedPeers implements snapshot.Source by grouping the flat list of
// connected-peer multiaddrs by peer id (same shape as the embedded adapter).
func (s *Source) ConnectedPeers(ctx context.Context) ([]snapshot.ConnectedPeer, error) {
	var addrs []string
	if err := s.getJSON(ctx, "p2p/active-peers", &addrs); err != nil {
		return nil, err
	}
	byPeer := map[string][]string{}
	order := []string{}
	for _, a := range addrs {
		pid := extractPeerID([]string{a})
		if pid == "" {
			continue
		}
		if _, seen := byPeer[pid]; !seen {
			order = append(order, pid)
		}
		byPeer[pid] = append(byPeer[pid], a)
	}
	out := make([]snapshot.ConnectedPeer, 0, len(order))
	now := time.Now()
	for _, pid := range order {
		out = append(out, snapshot.ConnectedPeer{
			PeerID:      pid,
			Multiaddrs:  byPeer[pid],
			ConnectedAt: now, // remote DefraDB does not expose connect time either
		})
	}
	return out, nil
}

// GetAllReplicators implements snapshot.Source.
func (s *Source) GetAllReplicators(ctx context.Context) ([]client.Replicator, error) {
	var reps []client.Replicator
	if err := s.getJSON(ctx, "p2p/replicators", &reps); err != nil {
		return nil, err
	}
	return reps, nil
}

// GetAllP2PCollections implements snapshot.Source.
func (s *Source) GetAllP2PCollections(ctx context.Context) ([]string, error) {
	var cols []string
	if err := s.getJSON(ctx, "p2p/collections", &cols); err != nil {
		return nil, err
	}
	return cols, nil
}

// CollectionDefinitions implements snapshot.Source. Remote endpoints
// would need to GET /api/v1/collections and unmarshal the full
// CollectionVersion (heavy and version-coupled). The Collections tab
// today renders the LOCAL schema only, so we skip the remote fetch
// and return nil + nil. A future per-endpoint schema feature can
// implement this properly.
func (s *Source) CollectionDefinitions(ctx context.Context) ([]model.CollectionDef, error) {
	return nil, nil
}

// getJSON issues a GET to apiURL/path with optional bearer auth and JSON-
// decodes a successful (2xx) response. On non-2xx it returns an error
// whose message contains the server's {"error":"..."} body when present,
// which ClassifyError pattern-matches.
func (s *Source) getJSON(ctx context.Context, path string, out any) error {
	u := s.apiURL.JoinPath(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if s.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.bearerToken)
	}
	res, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if out == nil {
			return nil
		}
		return json.Unmarshal(body, out)
	}
	// Non-2xx: try to surface the server's error message. Mirror the shape
	// defradb's own http client uses so ClassifyError can substring-match.
	var env struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil && env.Error != "" {
		return fmt.Errorf("%s (status %d)", env.Error, res.StatusCode)
	}
	return fmt.Errorf("remote returned status %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
}

// extractPeerID pulls the /p2p/<id> tail off the first multiaddr that has one.
// Duplicated (intentionally small) from internal/node/embed.go so the two
// packages don't depend on each other.
func extractPeerID(addrs []string) string {
	for _, a := range addrs {
		const marker = "/p2p/"
		if i := strings.LastIndex(a, marker); i >= 0 {
			return a[i+len(marker):]
		}
	}
	return ""
}
