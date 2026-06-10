//go:build visualcheck

package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/edjroz/defra-control/internal/model"
)

func TestVisualCheckTopology(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	state := model.State{}.SetIdentity(model.LocalEndpoint, model.NodeIdentity{
		PeerID: "12D3KooWSelfXXXXXXXXXXXXXXXXXXXXXX",
	})
	peers := []string{"alice12345678", "bob12345678", "carol1234567", "dave12345678", "eve123456789",
		"frank1234567", "gwen12345678"}
	for _, p := range peers {
		state = state.ApplyPeerConnected(p, "/ip4/1.1.1.1/tcp/9171", at)
	}
	for _, w := range []int{80, 120} {
		for _, h := range []int{16, 20} {
			fmt.Printf("--- w=%d h=%d ---\n%s\n", w, h, RenderTopology(w, h, state))
		}
	}
}
