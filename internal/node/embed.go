package node

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sourcenetwork/defradb/client"
	"github.com/sourcenetwork/defradb/client/options"
	"github.com/sourcenetwork/defradb/node"

	"github.com/edjroz/defra-control/internal/model"
	"github.com/edjroz/defra-control/internal/snapshot"
)

type Config struct {
	StorePath       string
	Ephemeral       bool
	P2PListen       []string
	BootstrapPeers  []string
	HTTPAddr        string
	DisableHTTP     bool
	DisableP2P      bool
}

type Embedded struct {
	Node      *node.Node
	startedAt time.Time
}

func Start(ctx context.Context, cfg Config) (*Embedded, error) {
	if cfg.StorePath == "" && !cfg.Ephemeral {
		return nil, errors.New("StorePath required unless Ephemeral is set")
	}
	if len(cfg.P2PListen) == 0 {
		// tcp/0 = OS picks a free port. Avoids colliding with a sibling
		// defradb that already owns the canonical 9171 (common when the
		// docker scale rig is up and publishes seed's 9171 onto the host).
		cfg.P2PListen = []string{"/ip4/0.0.0.0/tcp/0"}
	}

	b := options.Node().
		SetDisableP2P(cfg.DisableP2P).
		SetDisableAPI(cfg.DisableHTTP)

	store := b.Store()
	if cfg.Ephemeral {
		store = store.SetBadgerInMemory(true)
	} else {
		store = store.SetPath(cfg.StorePath)
	}
	b = store.Node()

	if !cfg.DisableP2P {
		b = b.P2P().
			SetListenAddresses(cfg.P2PListen...).
			SetBootstrapPeers(cfg.BootstrapPeers...).
			Node()
	}
	if !cfg.DisableHTTP && cfg.HTTPAddr != "" {
		b = b.HTTP().SetAddress(cfg.HTTPAddr).Node()
	}

	n, err := node.New(ctx, b)
	if err != nil {
		return nil, fmt.Errorf("node.New: %w", err)
	}
	if err := n.Start(ctx); err != nil {
		return nil, fmt.Errorf("node.Start: %w", err)
	}
	return &Embedded{Node: n, startedAt: time.Now()}, nil
}

func (e *Embedded) Close(ctx context.Context) error {
	if e == nil || e.Node == nil {
		return nil
	}
	return e.Node.Close(ctx)
}

// PeerInfo implements snapshot.Source.
func (e *Embedded) PeerInfo(ctx context.Context) (client.PeerInfo, error) {
	addrs, err := e.Node.DB.PeerInfo(ctx)
	if err != nil {
		return client.PeerInfo{}, err
	}
	return client.PeerInfo{ID: extractPeerID(addrs), Addresses: addrs}, nil
}

// ConnectedPeers implements snapshot.Source.
func (e *Embedded) ConnectedPeers(ctx context.Context) ([]snapshot.ConnectedPeer, error) {
	addrs, err := e.Node.DB.ActivePeers(ctx)
	if err != nil {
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
			ConnectedAt: now, // best-effort; DefraDB does not expose connect time
		})
	}
	return out, nil
}

// GetAllReplicators implements snapshot.Source.
func (e *Embedded) GetAllReplicators(ctx context.Context) ([]client.Replicator, error) {
	return e.Node.DB.ListReplicators(ctx)
}

// GetAllP2PCollections implements snapshot.Source.
func (e *Embedded) GetAllP2PCollections(ctx context.Context) ([]string, error) {
	return e.Node.DB.ListP2PCollections(ctx)
}

// ExecQuery runs an arbitrary GraphQL query / mutation against the
// local node. Used by the v0.0.8 free-form query overlay. The shape
// mirrors actions.Querier so the UI can mock it; we surface
// data + gqlErrors separately so the renderer can format them
// distinctly without re-parsing.
func (e *Embedded) ExecQuery(ctx context.Context, query string) (any, []string, error) {
	result := e.Node.DB.ExecRequest(ctx, query)
	var gqlErrs []string
	for _, gqlErr := range result.GQL.Errors {
		gqlErrs = append(gqlErrs, gqlErr.Error())
	}
	return result.GQL.Data, gqlErrs, nil
}

// SampleDocuments returns up to `limit` document IDs from the named
// collection on the local node. Used by the Collections tab's
// inline-sample feature so the operator can confirm at a glance that
// data is actually landing. Uses GraphQL ExecRequest because the
// straight collection REST API doesn't expose listing with limit in
// every DefraDB version.
func (e *Embedded) SampleDocuments(ctx context.Context, collection string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 5
	}
	query := fmt.Sprintf("query { %s(limit: %d) { _docID } }", collection, limit)
	result := e.Node.DB.ExecRequest(ctx, query)
	if len(result.GQL.Errors) > 0 {
		return nil, result.GQL.Errors[0]
	}
	// result.GQL.Data is `map[string]any{ collection: [{ _docID: ... }, ...] }`
	dataMap, ok := result.GQL.Data.(map[string]any)
	if !ok {
		return nil, nil
	}
	rows, ok := dataMap[collection].([]any)
	if !ok {
		return nil, nil
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		row, ok := r.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := row["_docID"].(string); ok {
			out = append(out, id)
		}
	}
	return out, nil
}

// CollectionDefinitions implements snapshot.Source: returns a small
// projection of the local node's full schema set so the Collections
// tab can expand the selected row. Internal CollectionVersions carry
// far more (indexes, ACP, vector embeddings) than we render — we
// surface name + (field-name, field-kind-string) only.
func (e *Embedded) CollectionDefinitions(ctx context.Context) ([]model.CollectionDef, error) {
	cols, err := e.Node.DB.GetCollections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.CollectionDef, 0, len(cols))
	for _, c := range cols {
		v := c.Version()
		def := model.CollectionDef{Name: v.Name, Fields: make([]model.FieldDef, 0, len(v.Fields))}
		for _, f := range v.Fields {
			if f.Name == "_docID" {
				// Synthetic field every collection carries; noise in
				// the UI expansion.
				continue
			}
			kind := ""
			if f.Kind != nil {
				kind = f.Kind.String()
			}
			def.Fields = append(def.Fields, model.FieldDef{Name: f.Name, Kind: kind})
		}
		out = append(out, def)
	}
	return out, nil
}

// extractPeerID pulls the /p2p/<id> tail off the first multiaddr that has one.
func extractPeerID(addrs []string) string {
	for _, a := range addrs {
		const marker = "/p2p/"
		if i := strings.LastIndex(a, marker); i >= 0 {
			return a[i+len(marker):]
		}
	}
	return ""
}
