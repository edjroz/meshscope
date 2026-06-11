// Package actions defines the small mutating-ops surface the TUI uses to
// drive a DefraDB peer-to-peer node. The embedded node implements it
// directly; a future remote (HTTP) adapter will implement the same
// interface so the UI can route a key press to any endpoint.
package actions

import (
	"context"
	"time"

	"github.com/edjroz/defra-control/internal/model"
)

// Actions is the subset of client.P2P the TUI mutates. Methods accept
// already-parsed values from modal input (multiaddrs, collection
// names, peer ids) — option-builder construction is the adapter's job.
type Actions interface {
	Connect(ctx context.Context, addresses []string) error
	Disconnect(ctx context.Context, addresses []string) error
	AddReplicator(ctx context.Context, addresses []string, collections []string) error
	DeleteReplicator(ctx context.Context, id string, collections []string) error
	AddP2PCollections(ctx context.Context, ids []string) error
	DeleteP2PCollections(ctx context.Context, ids []string) error
}

// Querier is the read-only sibling of Actions used by the v0.0.8
// free-form GraphQL overlay. Kept separate so tests can fake it
// without implementing the full mutating Actions surface, and so
// remote endpoints can opt in independently from mutations.
type Querier interface {
	ExecQuery(ctx context.Context, query string) (data any, gqlErrors []string, err error)
}

// ResultMsg is the outcome of a mutating op. The UI dispatches it back
// through Update so the status bar and Events tab can react.
type ResultMsg struct {
	Op       string
	Endpoint model.EndpointID
	OK       bool
	Err      error
	At       time.Time
}
