// Command streamer is a small traffic generator for the defra-control
// scale rig: it adds the demo collections in deploy/schemas/ to a
// running DefraDB endpoint, then writes random documents into them at
// a configurable rate. Used by the docker compose 'traffic' profile
// to keep the Topology / Events / Progress / Metrics tabs busy.
//
// Usage:
//
//	streamer schemas --endpoint URL --schemas-dir DIR
//	streamer stream  --endpoint URL --collection NAME --rate N/{s,m,h} [--seed N]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/sourcenetwork/defradb/http"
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

	client, err := http.NewClient(*endpoint)
	if err != nil {
		log.Printf("streamer schemas: %v", err)
		return 1
	}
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

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for _, name := range names {
		path := filepath.Join(*dir, name)
		sdl, err := os.ReadFile(path)
		if err != nil {
			log.Printf("streamer schemas: read %q: %v", path, err)
			return 1
		}
		cols, err := client.AddCollection(ctx, string(sdl))
		if err != nil {
			// AddCollection errors when the collection already exists.
			// On a rig restart this is the common case, so log and
			// continue rather than fail.
			if strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "duplicate") {
				log.Printf("streamer schemas: %s already present, skipping", name)
				continue
			}
			log.Printf("streamer schemas: add %q: %v", name, err)
			return 1
		}
		for _, c := range cols {
			log.Printf("streamer schemas: added %s", c.Name)
		}
	}
	return 0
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

	client, err := http.NewClient(*endpoint)
	if err != nil {
		log.Printf("streamer stream: %v", err)
		return 1
	}
	gen := newGenerator(*seed)

	if probe := gen.next(*collection); probe == nil {
		fmt.Fprintf(os.Stderr, "streamer stream: unknown collection %q (want User|Post|Sensor|Event)\n", *collection)
		return 2
	}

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
			if err := writeDoc(ctx, client, *collection, doc); err != nil {
				log.Printf("streamer stream: write %s: %v", *collection, err)
			}
		}
	}
}

// writeDoc executes a GraphQL create mutation against the endpoint.
func writeDoc(ctx context.Context, client *http.Client, collection string, doc map[string]any) error {
	input, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	query := fmt.Sprintf("mutation { create_%s(input: %s) { _docID } }", collection, gqlObject(input))
	result := client.ExecRequest(ctx, query)
	if len(result.GQL.Errors) > 0 {
		return fmt.Errorf("graphql: %v", result.GQL.Errors[0])
	}
	return nil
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
