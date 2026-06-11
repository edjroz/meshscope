package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// parseRate converts a "N/unit" string into the period between two
// successive documents. The streamer ticks at that period; e.g. "10/s"
// means one document every 100ms.
//
// Supported units: s (seconds), m (minutes), h (hours). N must be a
// positive integer.
func parseRate(s string) (time.Duration, error) {
	slash := strings.IndexByte(s, '/')
	if slash <= 0 || slash == len(s)-1 {
		return 0, fmt.Errorf("rate %q: want N/<unit>", s)
	}
	n, err := strconv.Atoi(s[:slash])
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("rate %q: count must be a positive integer", s)
	}
	var window time.Duration
	switch s[slash+1:] {
	case "s":
		window = time.Second
	case "m":
		window = time.Minute
	case "h":
		window = time.Hour
	default:
		return 0, fmt.Errorf("rate %q: unit must be one of s/m/h", s)
	}
	return window / time.Duration(n), nil
}
