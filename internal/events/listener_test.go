package events

import (
	"context"
	"testing"
	"time"

	"github.com/sourcenetwork/defradb/event"
)

const recvDeadline = time.Second

func TestListenerEmitsPeerJoinedFromTopicPeerEvent(t *testing.T) {
	bus := event.NewChannelBus(8, 8)
	defer bus.Close()

	fixedNow := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	l := NewListener(bus, 16)
	l.NowFunc = func() time.Time { return fixedNow }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := l.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	bus.Publish(event.NewMessage(event.TopicPeerEventName, event.TopicPeerEvent{
		PeerID:    "12D3KooWAlice",
		Topic:     "User",
		EventType: "JOINED",
	}))

	select {
	case m := <-l.Messages():
		msg, ok := m.(PeerJoinedMsg)
		if !ok {
			t.Fatalf("got %T, want PeerJoinedMsg", m)
		}
		if msg.PeerID != "12D3KooWAlice" {
			t.Errorf("PeerID = %q, want %q", msg.PeerID, "12D3KooWAlice")
		}
		if msg.Topic != "User" {
			t.Errorf("Topic = %q, want %q", msg.Topic, "User")
		}
		if !msg.At.Equal(fixedNow) {
			t.Errorf("At = %v, want %v", msg.At, fixedNow)
		}
	case <-time.After(recvDeadline):
		t.Fatalf("no message received within %s", recvDeadline)
	}
}
