package main

import (
	"fmt"
	"strings"
)

// endpointConfig is the parsed --endpoint NAME=URL (with optional bearer
// token) record main.go consumes to spin up per-endpoint snapshot goroutines.
type endpointConfig struct {
	Name  string
	URL   string
	Token string
}

// parseEndpointFlag splits one --endpoint value of the form NAME=URL.
// Splits on the first '=' only, so URLs that contain query-string '=' work.
// The name "local" is reserved for the embedded node.
func parseEndpointFlag(raw string) (name, url string, err error) {
	i := strings.IndexByte(raw, '=')
	if i < 0 {
		return "", "", fmt.Errorf("--endpoint %q: expected NAME=URL", raw)
	}
	name = raw[:i]
	url = raw[i+1:]
	if name == "" {
		return "", "", fmt.Errorf("--endpoint %q: empty name", raw)
	}
	if url == "" {
		return "", "", fmt.Errorf("--endpoint %q: empty url", raw)
	}
	if name == "local" {
		return "", "", fmt.Errorf("--endpoint %q: name 'local' is reserved for the embedded node", raw)
	}
	return name, url, nil
}

// parseSubscribeFlag turns "User,Post,Sensor,Event" into a clean slice of
// collection names: trims whitespace, drops empty segments, deduplicates
// (first-occurrence wins). Returns nil for an empty or whitespace-only
// input so the caller can skip the subscribe step without a guard on
// len()==0 of an allocated slice.
func parseSubscribeFlag(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// parseEndpointFlags walks the user-supplied --endpoint values and optional
// --endpoint-token values, returning one endpointConfig per declared
// endpoint. Tokens whose name doesn't match a declared endpoint are an error.
func parseEndpointFlags(raws []string, tokens []string) ([]endpointConfig, error) {
	out := make([]endpointConfig, 0, len(raws))
	byName := map[string]int{}
	for _, r := range raws {
		name, url, err := parseEndpointFlag(r)
		if err != nil {
			return nil, err
		}
		if _, dup := byName[name]; dup {
			return nil, fmt.Errorf("--endpoint %q: duplicate name", r)
		}
		byName[name] = len(out)
		out = append(out, endpointConfig{Name: name, URL: url})
	}
	for _, t := range tokens {
		i := strings.IndexByte(t, '=')
		if i < 0 {
			return nil, fmt.Errorf("--endpoint-token %q: expected NAME=TOKEN", t)
		}
		name, tok := t[:i], t[i+1:]
		idx, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("--endpoint-token %q: no matching --endpoint %s", t, name)
		}
		out[idx].Token = tok
	}
	return out, nil
}
