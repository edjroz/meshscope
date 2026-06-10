package node

import "testing"

func TestExtractPeerID(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want string
	}{
		{"single multiaddr with /p2p/", []string{"/ip4/1.2.3.4/tcp/9171/p2p/12D3KooWAlice"}, "12D3KooWAlice"},
		{"first addr no /p2p/, second has it", []string{"/ip4/1.2.3.4/tcp/9171", "/ip4/5.6.7.8/tcp/9171/p2p/12D3KooWBob"}, "12D3KooWBob"},
		{"no /p2p/ anywhere", []string{"/ip4/1.2.3.4/tcp/9171"}, ""},
		{"empty input", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractPeerID(tc.in); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
