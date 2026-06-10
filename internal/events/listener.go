package events

import (
	"context"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sourcenetwork/defradb/event"
)

type PeerJoinedMsg struct {
	PeerID string
	Topic  string
	At     time.Time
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
	sub, err := l.bus.Subscribe(event.TopicPeerEventName)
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
	switch m.Name {
	case event.TopicPeerEventName:
		ev, ok := m.Data.(event.TopicPeerEvent)
		if !ok {
			return
		}
		switch ev.EventType {
		case "JOINED":
			l.send(PeerJoinedMsg{PeerID: ev.PeerID, Topic: ev.Topic, At: l.now()})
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
