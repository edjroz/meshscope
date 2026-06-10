package actions

import (
	"context"
	"errors"
	"testing"
)

// fakeActions is a recording test double used by the UI tests and as a
// sanity check that Actions can be satisfied by something other than the
// embedded adapter.
type fakeActions struct {
	connectArgs        []string
	disconnectArgs     []string
	addRepAddrs        []string
	addRepCollections  []string
	deleteRepID        string
	deleteRepColls     []string
	addP2PCollIDs      []string
	deleteP2PCollIDs   []string
	connectErr         error
}

func (f *fakeActions) Connect(_ context.Context, addrs []string) error {
	f.connectArgs = append([]string(nil), addrs...)
	return f.connectErr
}
func (f *fakeActions) Disconnect(_ context.Context, addrs []string) error {
	f.disconnectArgs = append([]string(nil), addrs...)
	return nil
}
func (f *fakeActions) AddReplicator(_ context.Context, addrs, collections []string) error {
	f.addRepAddrs = append([]string(nil), addrs...)
	f.addRepCollections = append([]string(nil), collections...)
	return nil
}
func (f *fakeActions) DeleteReplicator(_ context.Context, id string, collections []string) error {
	f.deleteRepID = id
	f.deleteRepColls = append([]string(nil), collections...)
	return nil
}
func (f *fakeActions) AddP2PCollections(_ context.Context, ids []string) error {
	f.addP2PCollIDs = append([]string(nil), ids...)
	return nil
}
func (f *fakeActions) DeleteP2PCollections(_ context.Context, ids []string) error {
	f.deleteP2PCollIDs = append([]string(nil), ids...)
	return nil
}

// TestFakeActionsSatisfiesInterface fails to compile if Actions does not
// declare every method we plan to wire from the UI.
func TestFakeActionsSatisfiesInterface(t *testing.T) {
	var _ Actions = (*fakeActions)(nil)
}

func TestFakeActionsRecordsCalls(t *testing.T) {
	f := &fakeActions{connectErr: errors.New("nope")}
	ctx := context.Background()

	if err := f.Connect(ctx, []string{"/ip4/1.2.3.4/tcp/9171/p2p/abc"}); err == nil {
		t.Fatal("Connect: want error, got nil")
	}
	if got := f.connectArgs; len(got) != 1 || got[0] != "/ip4/1.2.3.4/tcp/9171/p2p/abc" {
		t.Errorf("connectArgs = %v", got)
	}
	_ = f.AddReplicator(ctx, []string{"/ip4/1/tcp/2/p2p/x"}, []string{"User", "Post"})
	if got := f.addRepCollections; len(got) != 2 || got[0] != "User" {
		t.Errorf("addRepCollections = %v", got)
	}
	_ = f.DeleteReplicator(ctx, "peer-1", []string{"User"})
	if f.deleteRepID != "peer-1" {
		t.Errorf("deleteRepID = %q", f.deleteRepID)
	}
}
