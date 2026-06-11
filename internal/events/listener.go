package events

import (
	"context"
	"log"
	"sort"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sourcenetwork/defradb/client"
	"github.com/sourcenetwork/defradb/event"
)

type PeerJoinedMsg struct {
	PeerID string
	Topic  string
	At     time.Time
}

type PeerLeftMsg struct {
	PeerID string
	Topic  string
	At     time.Time
}

type PeerInfoMsg struct {
	Info client.PeerInfo
}

type ReplicatorMsg struct {
	PeerID      string
	Addresses   []string
	Collections []string
}

type ReplicationFailureMsg struct {
	PeerID string
	DocID  string
	At     time.Time
}

type MergeCompleteMsg struct {
	DocID        string
	FromPeer     string
	ByPeer       string
	CollectionID string
	At           time.Time
}

type UpdateMsg struct {
	DocID        string
	CollectionID string
	At           time.Time
}

var subscribedEvents = []event.Name{
	event.TopicPeerEventName,
	event.PeerInfoName,
	event.ReplicatorName,
	event.ReplicatorFailureName,
	event.ReplicatorCompletedName,
	event.MergeCompleteName,
	event.UpdateName,
}

type Listener struct {
	NowFunc func() time.Time

	bus     event.Bus
	out     chan tea.Msg
	dropped atomic.Int64
}

func NewListener(bus event.Bus, bufferCap int) *Listener {
	return &Listener{
		bus: bus,
		out: make(chan tea.Msg, bufferCap),
	}
}

func (l *Listener) Messages() <-chan tea.Msg { return l.out }

func (l *Listener) Dropped() int64 { return l.dropped.Load() }

func (l *Listener) now() time.Time {
	if l.NowFunc != nil {
		return l.NowFunc()
	}
	return time.Now()
}

func (l *Listener) Start(ctx context.Context) error {
	sub, err := l.bus.Subscribe(subscribedEvents...)
	if err != nil {
		return err
	}
	go l.pump(ctx, sub)
	return nil
}

func (l *Listener) pump(ctx context.Context, sub event.Subscription) {
	defer l.bus.Unsubscribe(sub)
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-sub.Message():
			if !ok {
				return
			}
			l.dispatch(m)
		}
	}
}

func (l *Listener) dispatch(m event.Message) {
	// v0.0.6: one line per delivery so an "Events tab empty" report
	// can answer "did anything fire at all?" by grepping the log
	// without cranking --log-level=debug. The local bus is the only
	// source; one process worth of traffic is bounded.
	log.Printf("events: bus delivered %s", m.Name)
	switch m.Name {
	case event.TopicPeerEventName:
		ev, ok := m.Data.(event.TopicPeerEvent)
		if !ok {
			return
		}
		switch ev.EventType {
		case "JOINED":
			l.send(PeerJoinedMsg{PeerID: ev.PeerID, Topic: ev.Topic, At: l.now()})
		case "LEFT":
			l.send(PeerLeftMsg{PeerID: ev.PeerID, Topic: ev.Topic, At: l.now()})
		}

	case event.PeerInfoName:
		if ev, ok := m.Data.(event.PeerInfo); ok {
			l.send(PeerInfoMsg{Info: ev.Info})
		}

	case event.ReplicatorName:
		ev, ok := m.Data.(event.Replicator)
		if !ok {
			return
		}
		cols := make([]string, 0, len(ev.Collections))
		for c := range ev.Collections {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		l.send(ReplicatorMsg{
			PeerID:      ev.Info.ID,
			Addresses:   append([]string(nil), ev.Info.Addresses...),
			Collections: cols,
		})

	case event.ReplicatorFailureName:
		if ev, ok := m.Data.(event.ReplicatorFailure); ok {
			l.send(ReplicationFailureMsg{
				PeerID: ev.PeerID.String(),
				DocID:  ev.DocID,
				At:     l.now(),
			})
		}

	case event.MergeCompleteName:
		if ev, ok := m.Data.(event.MergeComplete); ok {
			l.send(MergeCompleteMsg{
				DocID:        ev.Merge.DocID,
				FromPeer:     ev.Merge.FromPeer,
				ByPeer:       ev.Merge.ByPeer,
				CollectionID: ev.Merge.CollectionID,
				At:           l.now(),
			})
		}

	case event.UpdateName:
		if ev, ok := m.Data.(event.Update); ok {
			l.send(UpdateMsg{
				DocID:        ev.DocID,
				CollectionID: ev.CollectionID,
				At:           l.now(),
			})
		}
	}
}

func (l *Listener) send(msg tea.Msg) {
	select {
	case l.out <- msg:
	default:
		l.dropped.Add(1)
	}
}
