// Command streamer is a small traffic generator for the defra-control
// scale rig: it adds the demo collections in deploy/schemas/ to a
// running DefraDB endpoint, then writes random documents into them at
// a configurable rate. Used by the docker compose 'traffic' profile
// to keep the Topology / Events / Progress / Metrics tabs busy.
//
// Uses only the Go standard library so it builds in any image without
// needing the project's local-replace defradb dependency.
//
// Usage:
//
//	streamer schemas --endpoint URL --schemas-dir DIR
//	streamer stream  --endpoint URL --collection NAME --rate N/{s,m,h} [--seed N]
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "schemas":
		os.Exit(runSchemas(os.Args[2:]))
	case "stream":
		os.Exit(runStream(os.Args[2:]))
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "streamer: unknown subcommand %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `streamer — demo traffic generator for defra-control's scale rig

usage:
  streamer schemas --endpoint URL --schemas-dir DIR
  streamer stream  --endpoint URL --collection NAME --rate N/{s,m,h} [--seed N]`)
}

func runSchemas(argv []string) int {
	fs := flag.NewFlagSet("schemas", flag.ExitOnError)
	endpoint := fs.String("endpoint", "http://127.0.0.1:9181", "DefraDB HTTP endpoint")
	dir := fs.String("schemas-dir", "deploy/schemas", "directory of .graphql files to add")
	_ = fs.Parse(argv)

	entries, err := os.ReadDir(*dir)
	if err != nil {
		log.Printf("streamer schemas: read dir %q: %v", *dir, err)
		return 1
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".graphql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	client := &http.Client{Timeout: 30 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Collection names we'll subscribe the target to AFTER all schemas
	// are added. The pubsub subscribe step makes writes against this
	// node propagate to peer subscribers — without it the seed accepts
	// docs locally but never publishes to the gossipsub topic.
	var collectionNames []string

	for _, name := range names {
		path := filepath.Join(*dir, name)
		sdl, err := os.ReadFile(path)
		if err != nil {
			log.Printf("streamer schemas: read %q: %v", path, err)
			return 1
		}
		if err := addCollection(ctx, client, *endpoint, string(sdl)); err != nil {
			// AddCollection errors when the collection already exists.
			// On rig restart this is the common case, so log and
			// continue rather than fail.
			if strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "duplicate") {
				log.Printf("streamer schemas: %s already present, skipping", name)
			} else {
				log.Printf("streamer schemas: add %q: %v", name, err)
				return 1
			}
		} else {
			log.Printf("streamer schemas: added %s", name)
		}
		// Filename like "user.graphql" -> "User". Each demo schema declares
		// a single top-level type whose name matches the title-cased
		// filename root; matches the pre-baked set in deploy/schemas/.
		base := strings.TrimSuffix(name, ".graphql")
		if base == "" {
			continue
		}
		collectionNames = append(collectionNames, strings.ToUpper(base[:1])+base[1:])
	}

	if len(collectionNames) > 0 {
		if err := addP2PCollections(ctx, client, *endpoint, collectionNames); err != nil {
			log.Printf("streamer schemas: subscribe %v: %v", collectionNames, err)
			return 1
		}
		log.Printf("streamer schemas: subscribed publisher to %v", collectionNames)
	}
	return 0
}

// addP2PCollections POSTs the given collection names to /api/v1/p2p/collections.
// DefraDB's AddP2PCollections resolves names to CollectionIDs internally,
// so passing display names is fine — and makes the call site readable.
func addP2PCollections(ctx context.Context, client *http.Client, endpoint string, names []string) error {
	url := strings.TrimRight(endpoint, "/") + "/api/v1/p2p/collections"
	body, err := json.Marshal(names)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return do(client, req)
}

func runStream(argv []string) int {
	fs := flag.NewFlagSet("stream", flag.ExitOnError)
	endpoint := fs.String("endpoint", "http://127.0.0.1:9181", "DefraDB HTTP endpoint")
	collection := fs.String("collection", "", "collection name (User|Post|Sensor|Event)")
	rateStr := fs.String("rate", "1/s", "documents per N/{s,m,h}")
	seed := fs.Uint64("seed", 1, "deterministic rng seed")
	_ = fs.Parse(argv)

	if *collection == "" {
		fmt.Fprintln(os.Stderr, "streamer stream: --collection is required")
		return 2
	}
	period, err := parseRate(*rateStr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	gen := newGenerator(*seed)
	if probe := gen.next(*collection); probe == nil {
		fmt.Fprintf(os.Stderr, "streamer stream: unknown collection %q (want User|Post|Sensor|Event)\n", *collection)
		return 2
	}

	client := &http.Client{Timeout: 15 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() { <-sigCh; cancel() }()

	log.Printf("streamer stream: %s @ %s every %s", *collection, *endpoint, period)
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-ticker.C:
			doc := gen.next(*collection)
			if err := writeDoc(ctx, client, *endpoint, *collection, doc); err != nil {
				log.Printf("streamer stream: write %s: %v", *collection, err)
				// Keep going on transient errors; docker compose's
				// restart policy catches catastrophic failures.
			}
		}
	}
}

// addCollection POSTs the GraphQL SDL string to /api/v1/collections.
// DefraDB accepts the raw SDL as the request body with no envelope.
func addCollection(ctx context.Context, client *http.Client, endpoint, sdl string) error {
	url := strings.TrimRight(endpoint, "/") + "/api/v1/collections"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(sdl))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/plain")
	return do(client, req)
}

// writeDoc POSTs a GraphQL create mutation to /api/v1/graphql.
func writeDoc(ctx context.Context, client *http.Client, endpoint, collection string, doc map[string]any) error {
	input, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	// DefraDB's create mutation is named add_<Collection>, not
	// create_<Collection> — confirmed against a live rig's GraphQL
	// schema. Sibling mutations: upsert_<C>, update_<C>, delete_<C>.
	query := fmt.Sprintf("mutation { add_%s(input: %s) { _docID } }", collection, gqlObject(input))
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		return err
	}
	url := strings.TrimRight(endpoint, "/") + "/api/v1/graphql"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return do(client, req)
}

func do(client *http.Client, req *http.Request) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		// GraphQL responses can be 200 but still carry errors.
		body, _ := io.ReadAll(resp.Body)
		var env struct {
			Errors []struct{ Message string } `json:"errors"`
		}
		if json.Unmarshal(body, &env) == nil && len(env.Errors) > 0 {
			return fmt.Errorf("graphql: %s", env.Errors[0].Message)
		}
		return nil
	}
	body, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
}

// gqlObject converts a JSON object (keys quoted, RFC 8259) into a
// GraphQL input-object literal (keys bare). Sufficient for the flat
// docs the generator produces — no nesting, no arrays of objects.
func gqlObject(jsonBytes []byte) string {
	s := string(jsonBytes)
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '"' {
			j := i + 1
			for j < len(s) && s[j] != '"' {
				if s[j] == '\\' && j+1 < len(s) {
					j += 2
					continue
				}
				j++
			}
			key := s[i+1 : j]
			k := j + 1
			for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
				k++
			}
			if k < len(s) && s[k] == ':' {
				b.WriteString(key)
			} else {
				b.WriteString(s[i : j+1])
			}
			i = j + 1
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
