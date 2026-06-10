package model

import "time"

type PeerView struct {
	PeerID      string
	Multiaddr   string
	ConnectedAt time.Time
	LastSeen    time.Time
}

type State struct {
	Peers map[string]PeerView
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
