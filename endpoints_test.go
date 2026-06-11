package main

import "testing"

func TestParseEndpointFlagBasic(t *testing.T) {
	name, url, err := parseEndpointFlag("seed=http://127.0.0.1:9181")
	if err != nil {
		t.Fatalf("parseEndpointFlag: %v", err)
	}
	if name != "seed" {
		t.Errorf("name = %q, want %q", name, "seed")
	}
	if url != "http://127.0.0.1:9181" {
		t.Errorf("url = %q, want %q", url, "http://127.0.0.1:9181")
	}
}

func TestParseEndpointFlagAllowsEqualsInURL(t *testing.T) {
	// query strings can contain '='; we only split on the first '='.
	name, url, err := parseEndpointFlag("w1=http://1.2.3.4:9181/?token=abc")
	if err != nil {
		t.Fatalf("parseEndpointFlag: %v", err)
	}
	if name != "w1" {
		t.Errorf("name = %q", name)
	}
	if url != "http://1.2.3.4:9181/?token=abc" {
		t.Errorf("url = %q", url)
	}
}

func TestParseEndpointFlagRejectsEmptyName(t *testing.T) {
	if _, _, err := parseEndpointFlag("=http://x"); err == nil {
		t.Errorf("empty name should error")
	}
}

func TestParseEndpointFlagRejectsMissingEquals(t *testing.T) {
	if _, _, err := parseEndpointFlag("seed-no-equals"); err == nil {
		t.Errorf("missing '=' should error")
	}
}

func TestParseEndpointFlagRejectsLocalReservedName(t *testing.T) {
	// "local" is reserved for the embedded node.
	if _, _, err := parseEndpointFlag("local=http://x"); err == nil {
		t.Errorf(`name "local" should be reserved`)
	}
}

func TestParseEndpointFlagsCollects(t *testing.T) {
	raw := []string{
		"seed=http://127.0.0.1:9181",
		"w1=http://127.0.0.1:9182",
	}
	eps, err := parseEndpointFlags(raw, nil)
	if err != nil {
		t.Fatalf("parseEndpointFlags: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("len(eps) = %d, want 2", len(eps))
	}
	if eps[0].Name != "seed" || eps[1].Name != "w1" {
		t.Errorf("names = %q, %q", eps[0].Name, eps[1].Name)
	}
}

func TestParseEndpointFlagsRejectsDuplicateName(t *testing.T) {
	raw := []string{
		"seed=http://127.0.0.1:9181",
		"seed=http://127.0.0.1:9182",
	}
	if _, err := parseEndpointFlags(raw, nil); err == nil {
		t.Errorf("duplicate name should error")
	}
}

func TestParseEndpointFlagsAttachesTokens(t *testing.T) {
	raw := []string{"seed=http://1.2.3.4:9181"}
	tokens := []string{"seed=secret"}
	eps, err := parseEndpointFlags(raw, tokens)
	if err != nil {
		t.Fatalf("parseEndpointFlags: %v", err)
	}
	if eps[0].Token != "secret" {
		t.Errorf("token = %q, want %q", eps[0].Token, "secret")
	}
}

func TestParseEndpointFlagsRejectsTokenForUnknownName(t *testing.T) {
	raw := []string{"seed=http://1.2.3.4:9181"}
	tokens := []string{"unknown=secret"}
	if _, err := parseEndpointFlags(raw, tokens); err == nil {
		t.Errorf("token for unknown endpoint should error")
	}
}

func TestParseSubscribeFlag(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"User", []string{"User"}},
		{"User,Post,Sensor,Event", []string{"User", "Post", "Sensor", "Event"}},
		{"  User , Post  ,  Sensor  ", []string{"User", "Post", "Sensor"}},
		{"User,,Post", []string{"User", "Post"}},
		{"User,Post,User", []string{"User", "Post"}},
		{",,,", nil},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got := parseSubscribeFlag(c.in)
			if len(got) != len(c.want) {
				t.Fatalf("parseSubscribeFlag(%q) = %v, want %v", c.in, got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("parseSubscribeFlag(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
				}
			}
		})
	}
}

func TestPickReplicableMultiaddr(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want string
	}{
		{"empty", nil, ""},
		{"only loopback v4", []string{"/ip4/127.0.0.1/tcp/9171/p2p/x"}, ""},
		{"only any-addr v4", []string{"/ip4/0.0.0.0/tcp/9171/p2p/x"}, ""},
		{"mixed: first is loopback, pick next",
			[]string{"/ip4/127.0.0.1/tcp/9171/p2p/x", "/ip4/192.168.1.5/tcp/9171/p2p/x"},
			"/ip4/192.168.1.5/tcp/9171/p2p/x"},
		{"mixed: first is any, pick next",
			[]string{"/ip4/0.0.0.0/tcp/9171/p2p/x", "/ip4/10.0.0.5/tcp/9171/p2p/x"},
			"/ip4/10.0.0.5/tcp/9171/p2p/x"},
		{"docker-host gateway is fine",
			[]string{"/ip4/192.168.65.1/tcp/41946/p2p/x"},
			"/ip4/192.168.65.1/tcp/41946/p2p/x"},
		{"no /p2p/ tail still selectable when non-loopback",
			[]string{"/ip4/10.0.0.5/tcp/9171"},
			"/ip4/10.0.0.5/tcp/9171"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := pickReplicableMultiaddr(c.in)
			if got != c.want {
				t.Errorf("pickReplicableMultiaddr(%v) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}
