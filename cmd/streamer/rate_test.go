package main

import (
	"testing"
	"time"
)

func TestParseRate(t *testing.T) {
	cases := []struct {
		in     string
		period time.Duration
		err    bool
	}{
		{"1/s", time.Second, false},
		{"10/s", 100 * time.Millisecond, false},
		{"3/m", 20 * time.Second, false},
		{"1/h", time.Hour, false},

		{"0/s", 0, true},
		{"", 0, true},
		{"5", 0, true},
		{"5/x", 0, true},
		{"-2/s", 0, true},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got, err := parseRate(c.in)
			if c.err {
				if err == nil {
					t.Errorf("parseRate(%q) = %v, want error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseRate(%q): %v", c.in, err)
			}
			if got != c.period {
				t.Errorf("parseRate(%q) = %v, want %v", c.in, got, c.period)
			}
		})
	}
}
