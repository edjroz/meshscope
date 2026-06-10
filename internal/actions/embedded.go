package actions

import (
	"context"

	"github.com/sourcenetwork/defradb/client"
	"github.com/sourcenetwork/defradb/client/options"

	embed "github.com/edjroz/defra-control/internal/node"
)

// embedded is the Actions adapter backed by a client.P2P, which in
// practice is the embedded node's DB. It is kept package-private so
// callers go through NewFromP2P / NewEmbedded — that lets us swap the
// transport (e.g. an HTTP-backed P2P) without touching every call site.
type embedded struct {
	p2p client.P2P
}

// NewFromP2P wraps any client.P2P (e.g. e.Node.DB) in an Actions adapter.
// Exposed for tests that want to feed a fake; production code should
// prefer NewEmbedded.
func NewFromP2P(p2p client.P2P) Actions {
	return &embedded{p2p: p2p}
}

// NewEmbedded returns an Actions backed by the embedded DefraDB node.
// The embedded node's DB already satisfies client.P2P, so this is just
// a typed convenience wrapper.
func NewEmbedded(e *embed.Embedded) Actions {
	if e == nil || e.Node == nil {
		return nil
	}
	return NewFromP2P(e.Node.DB)
}

func (a *embedded) Connect(ctx context.Context, addresses []string) error {
	return a.p2p.Connect(ctx, addresses)
}

func (a *embedded) Disconnect(ctx context.Context, addresses []string) error {
	return a.p2p.Disconnect(ctx, addresses)
}

func (a *embedded) AddReplicator(ctx context.Context, addresses []string, collections []string) error {
	return a.p2p.AddReplicator(
		ctx,
		addresses,
		options.AddReplicator().SetCollectionNames(collections),
	)
}

func (a *embedded) DeleteReplicator(ctx context.Context, id string, collections []string) error {
	return a.p2p.DeleteReplicator(
		ctx,
		id,
		options.DeleteReplicator().SetCollectionNames(collections),
	)
}

func (a *embedded) AddP2PCollections(ctx context.Context, ids []string) error {
	return a.p2p.AddP2PCollections(ctx, ids)
}

func (a *embedded) DeleteP2PCollections(ctx context.Context, ids []string) error {
	return a.p2p.DeleteP2PCollections(ctx, ids)
}
