package events

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ipfs/go-cid"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/sourcenetwork/defradb/client"
	"github.com/sourcenetwork/defradb/event"
	tea "github.com/charmbracelet/bubbletea"
)

const recvDeadline = time.Second

var (
	fixedNow = time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	zeroCid  = cid.NewCidV1(cid.Raw, []byte{0x00})
)

func newTestListener(t *testing.T) (*Listener, event.Bus, context.CancelFunc) {
	t.Helper()
	bus := event.NewChannelBus(16, 16)
	l := NewListener(bus, 32)
	l.NowFunc = func() time.Time { return fixedNow }
	ctx, cancel := context.WithCancel(context.Background())
	if err := l.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		bus.Close()
	})
	return l, bus, cancel
}

func TestListenerDispatch(t *testing.T) {
	alicePID, err := peer.Decode("12D3KooWLnFvxgXdC2tetkRcZBL2vKBkRRGSV7Q1bMrTwHKp6tZB")
	if err != nil {
		t.Fatalf("Decode peer: %v", err)
	}

	cases := []struct {
		name string
		in   event.Message
		want tea.Msg
	}{
		{
			name: "TopicPeerEvent JOINED -> PeerJoinedMsg",
			in: event.NewMessage(event.TopicPeerEventName, event.TopicPeerEvent{
				PeerID: "alice", Topic: "User", EventType: "JOINED",
			}),
			want: PeerJoinedMsg{PeerID: "alice", Topic: "User", At: fixedNow},
		},
		{
			name: "TopicPeerEvent LEFT -> PeerLeftMsg",
			in: event.NewMessage(event.TopicPeerEventName, event.TopicPeerEvent{
				PeerID: "alice", Topic: "User", EventType: "LEFT",
			}),
			want: PeerLeftMsg{PeerID: "alice", Topic: "User", At: fixedNow},
		},
		{
			name: "PeerInfo -> PeerInfoMsg",
			in: event.NewMessage(event.PeerInfoName, event.PeerInfo{
				Info: client.PeerInfo{ID: "self", Addresses: []string{"/ip4/0.0.0.0/tcp/9171"}},
			}),
			want: PeerInfoMsg{Info: client.PeerInfo{ID: "self", Addresses: []string{"/ip4/0.0.0.0/tcp/9171"}}},
		},
		{
			name: "Replicator -> ReplicatorMsg",
			in: event.NewMessage(event.ReplicatorName, event.Replicator{
				Info:        client.PeerInfo{ID: "bob", Addresses: []string{"/ip4/2.2.2.2/tcp/9171"}},
				Collections: map[string]struct{}{"User": {}, "Post": {}},
			}),
			want: ReplicatorMsg{
				PeerID:      "bob",
				Addresses:   []string{"/ip4/2.2.2.2/tcp/9171"},
				Collections: []string{"Post", "User"}, // sorted for deterministic UI
			},
		},
		{
			name: "ReplicatorFailure -> ReplicationFailureMsg",
			in: event.NewMessage(event.ReplicatorFailureName, event.ReplicatorFailure{
				PeerID: alicePID, DocID: "doc-1",
			}),
			want: ReplicationFailureMsg{PeerID: alicePID.String(), DocID: "doc-1", At: fixedNow},
		},
		{
			name: "MergeComplete -> MergeCompleteMsg",
			in: event.NewMessage(event.MergeCompleteName, event.MergeComplete{
				Merge: event.Merge{
					DocID: "doc-1", ByPeer: "bob", FromPeer: "alice",
					Cid: zeroCid, CollectionID: "User",
				},
			}),
			want: MergeCompleteMsg{
				DocID: "doc-1", ByPeer: "bob", FromPeer: "alice",
				CollectionID: "User", At: fixedNow,
			},
		},
		{
			name: "Update -> UpdateMsg",
			in: event.NewMessage(event.UpdateName, event.Update{
				DocID: "doc-1", CollectionID: "User", Cid: zeroCid,
			}),
			want: UpdateMsg{DocID: "doc-1", CollectionID: "User", At: fixedNow},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, bus, _ := newTestListener(t)
			bus.Publish(tc.in)

			select {
			case got := <-l.Messages():
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("got %#v, want %#v", got, tc.want)
				}
			case <-time.After(recvDeadline):
				t.Fatalf("no message within %s", recvDeadline)
			}
		})
	}
}

func TestListenerDropsWhenBufferFull(t *testing.T) {
	bus := event.NewChannelBus(32, 32)
	defer bus.Close()
	l := NewListener(bus, 1) // cap = 1
	l.NowFunc = func() time.Time { return fixedNow }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := l.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	for i := 0; i < 10; i++ {
		bus.Publish(event.NewMessage(event.TopicPeerEventName, event.TopicPeerEvent{
			PeerID: "alice", Topic: "User", EventType: "JOINED",
		}))
	}

	// Give the pump goroutine time to drain into the (1-slot) out buffer
	// and increment dropped for the rest.
	deadline := time.Now().Add(recvDeadline)
	for time.Now().Before(deadline) {
		if l.Dropped() > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if l.Dropped() == 0 {
		t.Fatalf("Dropped = 0, expected > 0 after saturating the 1-slot buffer")
	}
}
