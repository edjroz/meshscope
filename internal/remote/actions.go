package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/edjroz/defra-control/internal/actions"
)

// Actions returns an actions.Actions adapter that talks to this remote
// DefraDB's P2P routes over HTTP. It reuses the Source's transport, base
// URL, and bearer token so authentication and timeouts are consistent
// with the snapshot-reading paths.
func (s *Source) Actions() actions.Actions { return remoteActions{src: s} }

// Compile-time assertion.
var _ actions.Actions = remoteActions{}

type remoteActions struct {
	src *Source
}

func (a remoteActions) Connect(ctx context.Context, addresses []string) error {
	return a.src.postJSON(ctx, http.MethodPost, "p2p/connect", addresses)
}

func (a remoteActions) Disconnect(ctx context.Context, addresses []string) error {
	return a.src.postJSON(ctx, http.MethodPost, "p2p/disconnect", addresses)
}

func (a remoteActions) AddReplicator(ctx context.Context, addresses, collections []string) error {
	body := struct {
		Addresses   []string `json:"addresses"`
		Collections []string `json:"collections,omitempty"`
	}{addresses, collections}
	return a.src.postJSON(ctx, http.MethodPost, "p2p/replicators", body)
}

func (a remoteActions) DeleteReplicator(ctx context.Context, id string, collections []string) error {
	body := struct {
		ID          string   `json:"id"`
		Collections []string `json:"collections,omitempty"`
	}{id, collections}
	return a.src.postJSON(ctx, http.MethodDelete, "p2p/replicators", body)
}

func (a remoteActions) AddP2PCollections(ctx context.Context, ids []string) error {
	return a.src.postJSON(ctx, http.MethodPost, "p2p/collections", ids)
}

func (a remoteActions) DeleteP2PCollections(ctx context.Context, ids []string) error {
	return a.src.postJSON(ctx, http.MethodDelete, "p2p/collections", ids)
}

// postJSON issues a method/path request with a JSON-encoded body. Reuses
// the Source's bearer-token forwarding and follows the same non-2xx
// error-envelope unwrapping ClassifyError keys off of.
func (s *Source) postJSON(ctx context.Context, method, path string, body any) error {
	u := s.apiURL.JoinPath(path)
	buf, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if s.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.bearerToken)
	}
	res, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return nil
	}
	bodyBytes, _ := io.ReadAll(res.Body)
	var env struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(bodyBytes, &env) == nil && env.Error != "" {
		return fmt.Errorf("%s (status %d)", env.Error, res.StatusCode)
	}
	return fmt.Errorf("remote returned status %d: %s", res.StatusCode, strings.TrimSpace(string(bodyBytes)))
}
