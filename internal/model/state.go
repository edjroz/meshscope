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

type Snapshot struct {
	At             time.Time
	Peers          []PeerView
	Replicators    []ReplicatorView
	P2PCollections []string
}

type State struct {
	Identity       NodeIdentity
	Peers          map[string]PeerView
	Replicators    map[string]ReplicatorView
	P2PCollections []string
	Events         []EventEntry
	EventCap       int
	LastSnapshotAt time.Time
}

func (s State) SetIdentity(id NodeIdentity) State {
	s.Identity = id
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

func (s State) ApplyPeerConnected(peerID, multiaddr string, at time.Time) State {
	if s.Peers == nil {
		s.Peers = map[string]PeerView{}
	}
	s.Peers[peerID] = PeerView{
		PeerID:      peerID,
		Multiaddr:   multiaddr,
		ConnectedAt: at,
		LastSeen:    at,
	}
	return s
}

func (s State) ApplyPeerDisconnected(peerID string, at time.Time) State {
	if s.Peers == nil {
		return s
	}
	delete(s.Peers, peerID)
	return s
}

func (s State) ApplySnapshot(snap Snapshot) State {
	s.Peers = make(map[string]PeerView, len(snap.Peers))
	for _, p := range snap.Peers {
		s.Peers[p.PeerID] = p
	}
	s.Replicators = make(map[string]ReplicatorView, len(snap.Replicators))
	for _, r := range snap.Replicators {
		s.Replicators[r.PeerID] = r
	}
	s.P2PCollections = append(s.P2PCollections[:0], snap.P2PCollections...)
	s.LastSnapshotAt = snap.At
	return s
}
