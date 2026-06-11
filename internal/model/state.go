package model

import "time"

type ReplicatorStatus int

const (
	ReplicatorInactive ReplicatorStatus = iota
	ReplicatorActive
)

func (s ReplicatorStatus) String() string {
	switch s {
	case ReplicatorActive:
		return "Active"
	case ReplicatorInactive:
		return "Inactive"
	default:
		return "Unknown"
	}
}

const DefaultEventCap = 500

// EndpointID identifies one DefraDB node the TUI talks to. The embedded
// local node always uses LocalEndpoint; remote HTTP endpoints get whatever
// name the user passed via --endpoint NAME=URL.
type EndpointID string

const LocalEndpoint EndpointID = "local"

type EndpointStatus int

const (
	EndpointOK EndpointStatus = iota
	EndpointStale
	EndpointUnreachable
	EndpointUnauthorized
	EndpointP2PDisabled
)

func (s EndpointStatus) String() string {
	switch s {
	case EndpointOK:
		return "OK"
	case EndpointStale:
		return "stale"
	case EndpointUnreachable:
		return "unreachable"
	case EndpointUnauthorized:
		return "unauthorized"
	case EndpointP2PDisabled:
		return "p2p-disabled"
	default:
		return "unknown"
	}
}

type Endpoint struct {
	ID             EndpointID
	Label          string
	Local          bool
	Identity       NodeIdentity
	Status         EndpointStatus
	LastSnapshotAt time.Time
	LastError      string
}

type NodeIdentity struct {
	PeerID     string
	Multiaddrs []string
}

type EventEntry struct {
	Name    string
	At      time.Time
	Summary string
}

type PeerView struct {
	PeerID      string
	Multiaddr   string
	ConnectedAt time.Time
	LastSeen    time.Time
}

type ReplicatorView struct {
	PeerID      string
	Collections []string
	Status      ReplicatorStatus
	LastChange  time.Time
}

// FieldDef is one field on a CollectionDef. Kind is the DefraDB
// field-kind name ("String", "Int", "Float", "DateTime", …). Used by
// the Collections tab's per-row schema expansion.
type FieldDef struct {
	Name string
	Kind string
}

// CollectionDef is a thin projection of a DefraDB CollectionVersion.
// We carry only what the UI renders.
type CollectionDef struct {
	Name   string
	Fields []FieldDef
}

type Snapshot struct {
	At             time.Time
	Peers          []PeerView
	Replicators    []ReplicatorView
	P2PCollections []string
	Schemas        []CollectionDef
}

type State struct {
	Endpoints      []Endpoint
	Peers          map[EndpointID]map[string]PeerView
	Replicators    map[EndpointID]map[string]ReplicatorView
	// Schemas holds the local-only per-collection field listing. Keyed
	// first by endpoint, then by collection name. Populated by
	// ApplySnapshot from snapshot.Snapshot.Schemas.
	Schemas        map[EndpointID]map[string]CollectionDef
	P2PCollections map[EndpointID][]string
	Events         []EventEntry
	EventCap       int
}

// Endpoint returns the registered endpoint with the given id, or nil if it
// has not been registered yet.
func (s State) Endpoint(id EndpointID) *Endpoint {
	for i := range s.Endpoints {
		if s.Endpoints[i].ID == id {
			return &s.Endpoints[i]
		}
	}
	return nil
}

// LocalIdentity is a convenience for the UI status bar that always wants
// our own libp2p PeerID. Returns the zero value if the local endpoint has
// not been registered or has not yet snapshotted.
func (s State) LocalIdentity() NodeIdentity {
	if e := s.Endpoint(LocalEndpoint); e != nil {
		return e.Identity
	}
	return NodeIdentity{}
}

// PeerCount returns the number of distinct peers across all endpoints.
// A peer that appears in multiple endpoints' active-peers lists counts once.
func (s State) PeerCount() int {
	seen := map[string]struct{}{}
	for _, peers := range s.Peers {
		for id := range peers {
			seen[id] = struct{}{}
		}
	}
	return len(seen)
}

// ReplicatorCount returns the total number of replicator entries across
// all endpoints (replicators are per-endpoint by definition).
func (s State) ReplicatorCount() int {
	n := 0
	for _, reps := range s.Replicators {
		n += len(reps)
	}
	return n
}

func (s State) registerEndpoint(id EndpointID) State {
	if s.Endpoint(id) != nil {
		return s
	}
	s.Endpoints = append(s.Endpoints, Endpoint{
		ID:    id,
		Label: string(id),
		Local: id == LocalEndpoint,
	})
	return s
}

func (s State) SetIdentity(id EndpointID, identity NodeIdentity) State {
	s = s.registerEndpoint(id)
	e := s.Endpoint(id)
	e.Identity = identity
	return s
}

func (s State) SetEndpointStatus(id EndpointID, status EndpointStatus, lastError string) State {
	s = s.registerEndpoint(id)
	e := s.Endpoint(id)
	e.Status = status
	e.LastError = lastError
	return s
}

func (s State) AppendEvent(e EventEntry) State {
	cap := s.EventCap
	if cap <= 0 {
		cap = DefaultEventCap
	}
	s.Events = append(s.Events, e)
	if overflow := len(s.Events) - cap; overflow > 0 {
		s.Events = append([]EventEntry(nil), s.Events[overflow:]...)
	}
	return s
}

// ApplyPeerConnected records a peer connection on the local endpoint —
// in-process events only fire on the embedded node.
func (s State) ApplyPeerConnected(peerID, multiaddr string, at time.Time) State {
	s = s.registerEndpoint(LocalEndpoint)
	if s.Peers == nil {
		s.Peers = map[EndpointID]map[string]PeerView{}
	}
	if s.Peers[LocalEndpoint] == nil {
		s.Peers[LocalEndpoint] = map[string]PeerView{}
	}
	s.Peers[LocalEndpoint][peerID] = PeerView{
		PeerID:      peerID,
		Multiaddr:   multiaddr,
		ConnectedAt: at,
		LastSeen:    at,
	}
	return s
}

func (s State) ApplyPeerDisconnected(peerID string, at time.Time) State {
	if s.Peers == nil || s.Peers[LocalEndpoint] == nil {
		return s
	}
	delete(s.Peers[LocalEndpoint], peerID)
	return s
}

// ApplySnapshot replaces the peers, replicators, and P2P collections of
// the given endpoint with the snapshot contents. Snapshots from one
// endpoint never touch another endpoint's data.
func (s State) ApplySnapshot(id EndpointID, snap Snapshot) State {
	s = s.registerEndpoint(id)

	if s.Peers == nil {
		s.Peers = map[EndpointID]map[string]PeerView{}
	}
	peers := make(map[string]PeerView, len(snap.Peers))
	for _, p := range snap.Peers {
		peers[p.PeerID] = p
	}
	s.Peers[id] = peers

	if s.Replicators == nil {
		s.Replicators = map[EndpointID]map[string]ReplicatorView{}
	}
	reps := make(map[string]ReplicatorView, len(snap.Replicators))
	for _, r := range snap.Replicators {
		reps[r.PeerID] = r
	}
	s.Replicators[id] = reps

	if s.P2PCollections == nil {
		s.P2PCollections = map[EndpointID][]string{}
	}
	s.P2PCollections[id] = append([]string(nil), snap.P2PCollections...)

	if s.Schemas == nil {
		s.Schemas = map[EndpointID]map[string]CollectionDef{}
	}
	schemas := make(map[string]CollectionDef, len(snap.Schemas))
	for _, c := range snap.Schemas {
		schemas[c.Name] = c
	}
	s.Schemas[id] = schemas

	e := s.Endpoint(id)
	e.LastSnapshotAt = snap.At
	return s
}
