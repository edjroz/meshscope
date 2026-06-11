package snapshot

import (
	"context"
	"errors"
	"time"

	"github.com/sourcenetwork/defradb/client"

	"github.com/edjroz/defra-control/internal/model"
)

type ConnectedPeer struct {
	PeerID      string
	Multiaddrs  []string
	ConnectedAt time.Time
}

type Source interface {
	PeerInfo(ctx context.Context) (client.PeerInfo, error)
	ConnectedPeers(ctx context.Context) ([]ConnectedPeer, error)
	GetAllReplicators(ctx context.Context) ([]client.Replicator, error)
	GetAllP2PCollections(ctx context.Context) ([]string, error)
	// CollectionDefinitions returns the full schema (name + fields)
	// for every collection registered on the node. Used by the
	// Collections tab to expand the selected row. Sources that don't
	// support this (e.g. older remote endpoints) MAY return nil + nil.
	CollectionDefinitions(ctx context.Context) ([]model.CollectionDef, error)
}

type SnapshotMsg struct {
	Endpoint model.EndpointID
	Snap     model.Snapshot
	Identity model.NodeIdentity
	Err      error
}

func Collect(ctx context.Context, endpoint model.EndpointID, src Source, at time.Time) SnapshotMsg {
	msg := SnapshotMsg{Endpoint: endpoint, Snap: model.Snapshot{At: at}}
	var errs []error

	if pi, err := src.PeerInfo(ctx); err != nil {
		errs = append(errs, err)
	} else {
		msg.Identity = model.NodeIdentity{
			PeerID:     pi.ID,
			Multiaddrs: append([]string(nil), pi.Addresses...),
		}
	}

	if peers, err := src.ConnectedPeers(ctx); err != nil {
		errs = append(errs, err)
	} else {
		msg.Snap.Peers = make([]model.PeerView, 0, len(peers))
		for _, p := range peers {
			var addr string
			if len(p.Multiaddrs) > 0 {
				addr = p.Multiaddrs[0]
			}
			msg.Snap.Peers = append(msg.Snap.Peers, model.PeerView{
				PeerID:      p.PeerID,
				Multiaddr:   addr,
				ConnectedAt: p.ConnectedAt,
				LastSeen:    at,
			})
		}
	}

	if reps, err := src.GetAllReplicators(ctx); err != nil {
		errs = append(errs, err)
	} else {
		msg.Snap.Replicators = make([]model.ReplicatorView, 0, len(reps))
		for _, r := range reps {
			msg.Snap.Replicators = append(msg.Snap.Replicators, model.ReplicatorView{
				PeerID:      r.ID,
				Collections: append([]string(nil), r.CollectionIDs...),
				Status:      mapStatus(r.Status),
				LastChange:  r.LastStatusChange,
			})
		}
	}

	if cols, err := src.GetAllP2PCollections(ctx); err != nil {
		errs = append(errs, err)
	} else {
		msg.Snap.P2PCollections = append([]string(nil), cols...)
	}

	if defs, err := src.CollectionDefinitions(ctx); err != nil {
		errs = append(errs, err)
	} else {
		msg.Snap.Schemas = append([]model.CollectionDef(nil), defs...)
	}

	if len(errs) > 0 {
		msg.Err = errors.Join(errs...)
	}
	return msg
}

func mapStatus(s client.ReplicatorStatus) model.ReplicatorStatus {
	if s == client.ReplicatorStatusActive {
		return model.ReplicatorActive
	}
	return model.ReplicatorInactive
}
