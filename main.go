package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sourcenetwork/corelog"

	"github.com/edjroz/defra-control/internal/actions"
	"github.com/edjroz/defra-control/internal/events"
	"github.com/edjroz/defra-control/internal/metrics"
	"github.com/edjroz/defra-control/internal/model"
	embed "github.com/edjroz/defra-control/internal/node"
	otelpkg "github.com/edjroz/defra-control/internal/otel"
	"github.com/edjroz/defra-control/internal/remote"
	"github.com/edjroz/defra-control/internal/snapshot"
	"github.com/edjroz/defra-control/internal/ui"
)

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(s string) error { *m = append(*m, s); return nil }

func main() {
	var (
		storePath   = flag.String("store", "./defra-control-data", "badger store path (ignored if --ephemeral)")
		ephemeral   = flag.Bool("ephemeral", false, "use in-memory badger; discard state on exit")
		httpAddr    = flag.String("http", "127.0.0.1:9281", "embedded HTTP API bind address (--no-http to disable)")
		disableHTTP = flag.Bool("no-http", false, "do not start the embedded HTTP API server")
		disableP2P  = flag.Bool("no-p2p", false, "do not start the libp2p subsystem")
		logLevel    = flag.String("log-level", "error", "log level for DefraDB output (error|warn|info|debug)")
		logFile     = flag.String("log-file", "./defra-control.log", "redirect DefraDB log output here (TUI uses the terminal)")
		tick        = flag.Duration("tick", 2*time.Second, "snapshot poll interval")
		prometheus  = flag.String("prometheus", otelpkg.DefaultScrapeURL, "Prometheus scrape URL exposed by the otel-collector (set to empty to disable the Metrics tab)")
		subscribe   = flag.String("subscribe", "", "CSV of collection names to subscribe the local node to on startup so MergeComplete events flow into the Progress tab (e.g. --subscribe User,Post,Sensor,Event)")
		schemasDir         = flag.String("schemas-dir", "", "directory of .graphql files to add to the local node's schema before subscribing — required so --subscribe finds the collection (default deploy/schemas in the demo flow)")
		autoReplicateFrom  = flag.String("auto-replicate-from", "", "after subscribe completes, ask this --endpoint NAME to AddReplicator targeting the local node's multiaddr for the subscribed collections (push-based replication; reliable demo path)")
	)
	var p2pListen multiFlag
	var bootstrap multiFlag
	var endpoints multiFlag
	var endpointTokens multiFlag
	flag.Var(&p2pListen, "p2p-listen", "libp2p listen multiaddr (repeatable; default /ip4/0.0.0.0/tcp/0, OS-assigned port)")
	flag.Var(&bootstrap, "bootstrap", "peer multiaddr to dial on startup (repeatable)")
	flag.Var(&endpoints, "endpoint", "remote DefraDB endpoint NAME=URL (repeatable; e.g. seed=http://127.0.0.1:9181)")
	flag.Var(&endpointTokens, "endpoint-token", "bearer token NAME=TOKEN for a remote endpoint (repeatable)")
	flag.Parse()

	remoteEndpoints, err := parseEndpointFlags(endpoints, endpointTokens)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}

	if err := setupLogging(*logFile, *logLevel); err != nil {
		fmt.Fprintf(os.Stderr, "log setup: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
	}()

	cfg := embed.Config{
		StorePath:      *storePath,
		Ephemeral:      *ephemeral,
		P2PListen:      p2pListen,
		BootstrapPeers: bootstrap,
		HTTPAddr:       *httpAddr,
		DisableHTTP:    *disableHTTP,
		DisableP2P:     *disableP2P,
	}
	e, err := embed.Start(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "start defradb: %v\n", err)
		os.Exit(1)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer closeCancel()
		_ = e.Close(closeCtx)
	}()

	listener := events.NewListener(e.Node.DB.Events(), 256)
	if err := listener.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "start listener: %v\n", err)
		os.Exit(1)
	}

	// Build the per-endpoint Actions map: local always present (embedded),
	// each remote endpoint gets an HTTP-backed adapter. The Model routes
	// row-based mutations to the row's owning endpoint via this map.
	actionsByEndpoint := map[model.EndpointID]actions.Actions{
		model.LocalEndpoint: actions.NewEmbedded(e),
	}

	// Construct remote sources up-front so we can register their Actions
	// alongside the snapshot loop spawn below.
	remoteSources := make([]*remote.Source, 0, len(remoteEndpoints))
	for _, ep := range remoteEndpoints {
		src, err := remote.NewSource(model.EndpointID(ep.Name), ep.URL, ep.Token)
		if err != nil {
			fmt.Fprintf(os.Stderr, "endpoint %s: %v\n", ep.Name, err)
			continue
		}
		remoteSources = append(remoteSources, src)
		actionsByEndpoint[src.EndpointID()] = src.Actions()
	}

	// v0.0.5: add demo schemas to the local node, then auto-subscribe to
	// the named collections. The Progress tab needs MergeComplete events
	// on the LOCAL bus; without a P2P subscription nothing flows. And
	// subscription itself fails ("collection not found") unless the
	// local node has the schema — the streamer-seeder only adds schemas
	// to the seed.
	if *schemasDir != "" {
		schemaCtx, schemaCancel := context.WithTimeout(ctx, 30*time.Second)
		if err := addSchemasFromDir(schemaCtx, e, *schemasDir); err != nil {
			log.Printf("schemas-dir %s: %v", *schemasDir, err)
		}
		schemaCancel()
	}
	subscribeCols := parseSubscribeFlag(*subscribe)
	if len(subscribeCols) > 0 {
		subCtx, subCancel := context.WithTimeout(ctx, 10*time.Second)
		if err := actionsByEndpoint[model.LocalEndpoint].AddP2PCollections(subCtx, subscribeCols); err != nil {
			// Non-fatal: surface in the log; the operator can still
			// subscribe manually via the Collections tab.
			log.Printf("subscribe %v: %v", subscribeCols, err)
		} else {
			log.Printf("subscribed local to %v", subscribeCols)
		}
		subCancel()
	}

	// v0.0.6: deterministic demo replication. The remote named here
	// pushes new docs for our subscribe set to local's libp2p host
	// directly — no gossipsub mesh dance.
	if *autoReplicateFrom != "" {
		setupAutoReplicate(ctx, e, actionsByEndpoint, model.EndpointID(*autoReplicateFrom), subscribeCols)
	}

	// Startup banner: a single line so future "Events empty" reports
	// can confirm the basics from defra-control.log alone.
	{
		bannerCtx, bannerCancel := context.WithTimeout(ctx, 3*time.Second)
		if pi, err := e.PeerInfo(bannerCtx); err == nil {
			log.Printf("local node: peerID=%s listen=%v subscribed=%v auto-replicate-from=%q",
				pi.ID, pi.Addresses, subscribeCols, *autoReplicateFrom)
		} else {
			log.Printf("local node: PeerInfo unavailable (%v); subscribed=%v auto-replicate-from=%q",
				err, subscribeCols, *autoReplicateFrom)
		}
		bannerCancel()
	}

	// Phase A: per-(endpoint, collection) sliding-window rate counters
	// feeding the Progress tab. Constructed at start, populated by the
	// reducer's MergeComplete/Update branches, and snapshot-read by
	// viewProgress.
	registry := metrics.NewRegistry()

	// Phase B: build the OTel snapshot + scraper if the operator enabled
	// it (--prometheus URL). The snapshot is stored on the Model so the
	// Metrics tab can render under its mutex; the scraper goroutine
	// spawned further down both updates the snapshot directly AND
	// sends each MetricsMsg through the bubbletea program so the UI
	// repaints on each scrape.
	var otelSnap *otelpkg.Snapshot
	var otelScraper *otelpkg.Scraper
	if *prometheus != "" {
		otelSnap = otelpkg.NewSnapshot(*prometheus)
		otelScraper = otelpkg.NewScraper(*prometheus, 0)
		log.Printf("metrics: scraping %s every %s", *prometheus, *tick)
	} else {
		log.Printf("metrics: --prometheus is empty; Metrics tab will show the not-reachable hint")
	}

	p := tea.NewProgram(
		ui.NewWithActionsByEndpoint(actionsByEndpoint).
			WithTick(*tick).
			WithMetrics(registry).
			WithMetricsSnapshot(otelSnap).
			WithQuerier(e),
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithContext(ctx),
	)

	go func() {
		for msg := range listener.Messages() {
			p.Send(msg)
		}
	}()

	go func() {
		// initial snapshot so the UI has something to paint immediately
		p.Send(snapshot.Collect(ctx, model.LocalEndpoint, e, time.Now()))
		t := time.NewTicker(*tick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				p.Send(snapshot.Collect(ctx, model.LocalEndpoint, e, now))
			}
		}
	}()

	// OTel scrape loop. Mirrors the snapshot goroutines: an immediate
	// first scrape so the Metrics tab paints on tab switch, then a
	// ticker. The scraper writes to the snapshot directly (so View
	// reads are fresh even between MetricsMsg deliveries) and emits
	// MetricsMsg to nudge a repaint.
	if otelScraper != nil {
		go otelScraper.Run(ctx, *tick, func(msg otelpkg.MetricsMsg) {
			if otelSnap != nil {
				otelSnap.Apply(msg)
			}
			p.Send(msg)
		})
	}

	// v0.0.7 Collections inline sample. Once per tick, fetch up to N
	// document IDs from each --subscribed collection on the LOCAL node
	// and send CollectionSampleMsg into the program. Only locally
	// subscribed collections are sampled (remote endpoints would
	// require their own GraphQL clients; out of scope for v0.0.7).
	if len(subscribeCols) > 0 {
		go func() {
			fetch := func() {
				for _, c := range subscribeCols {
					sampleCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
					docs, err := e.SampleDocuments(sampleCtx, c, 5)
					cancel()
					p.Send(ui.CollectionSampleMsg{
						Collection: c,
						Docs:       docs,
						Err:        err,
						At:         time.Now(),
					})
				}
			}
			fetch() // immediate first sample
			tk := time.NewTicker(*tick)
			defer tk.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tk.C:
					fetch()
				}
			}
		}()
	}

	// One snapshot goroutine per remote endpoint, mirroring the local one.
	// Errors propagate through the SnapshotMsg.Err field; the reducer
	// classifies them into EndpointStatus.
	for _, src := range remoteSources {
		go func(src *remote.Source) {
			p.Send(snapshot.Collect(ctx, src.EndpointID(), src, time.Now()))
			t := time.NewTicker(*tick)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-t.C:
					p.Send(snapshot.Collect(ctx, src.EndpointID(), src, now))
				}
			}
		}(src)
	}

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tui exited with error: %v\n", err)
	}
}

// addSchemasFromDir reads every .graphql file in dir and adds each to
// the embedded node's schema via e.Node.DB.AddCollection. Already-
// present collections aren't an error — rig restarts pass through this
// step unchanged, which is the common case. Used by --schemas-dir so
// --subscribe doesn't fail with "collection not found" on a fresh
// local store.
// setupAutoReplicate looks up the named remote endpoint and asks it to
// AddReplicator targeting the local node's reachable multiaddr for the
// subscribed collections. All failure modes are non-fatal: TUI starts
// regardless, the operator can still configure replicators manually
// via the Replicators tab.
func setupAutoReplicate(
	ctx context.Context,
	e *embed.Embedded,
	actionsByEndpoint map[model.EndpointID]actions.Actions,
	from model.EndpointID,
	collections []string,
) {
	if len(collections) == 0 {
		log.Printf("auto-replicate: nothing to replicate (no --subscribe collections)")
		return
	}
	remote, ok := actionsByEndpoint[from]
	if !ok || remote == nil {
		log.Printf("auto-replicate: --endpoint %q not registered; pass --endpoint %s=URL first", from, from)
		return
	}

	infoCtx, infoCancel := context.WithTimeout(ctx, 5*time.Second)
	defer infoCancel()
	pi, err := e.PeerInfo(infoCtx)
	if err != nil {
		log.Printf("auto-replicate: read local PeerInfo: %v", err)
		return
	}
	target := pickReplicableMultiaddr(pi.Addresses)
	if target == "" {
		log.Printf("auto-replicate: no non-loopback multiaddr in PeerInfo %v; set --p2p-listen explicitly", pi.Addresses)
		return
	}

	// Drop any prior replicator the remote has for our PeerID. The
	// local node's libp2p port is OS-assigned (tcp/0) and changes on
	// every restart, so a stale replicator from a previous session
	// targets a dead address and silently fails to dial. DeleteReplicator
	// is idempotent (succeeds with no-op if not present).
	delCtx, delCancel := context.WithTimeout(ctx, 5*time.Second)
	if err := remote.DeleteReplicator(delCtx, pi.ID, nil); err != nil {
		log.Printf("auto-replicate: prior DeleteReplicator(%s) failed (probably none existed): %v", pi.ID, err)
	}
	delCancel()

	repCtx, repCancel := context.WithTimeout(ctx, 10*time.Second)
	defer repCancel()
	if err := remote.AddReplicator(repCtx, []string{target}, collections); err != nil {
		log.Printf("auto-replicate: %s.AddReplicator(%s, %v): %v", from, target, collections, err)
		return
	}
	log.Printf("auto-replicate: %s will push %v to %s", from, collections, target)
}

func addSchemasFromDir(ctx context.Context, e *embed.Embedded, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, en := range entries {
		if !en.IsDir() && strings.HasSuffix(en.Name(), ".graphql") {
			names = append(names, en.Name())
		}
	}
	// Sort for deterministic ordering, mirroring cmd/streamer.
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && names[j-1] > names[j]; j-- {
			names[j-1], names[j] = names[j], names[j-1]
		}
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		sdl, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		cols, err := e.Node.DB.AddCollection(ctx, string(sdl))
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "already exists") || strings.Contains(msg, "duplicate") {
				log.Printf("schemas: %s already present, skipping", name)
				continue
			}
			return fmt.Errorf("add %s: %w", name, err)
		}
		for _, c := range cols {
			log.Printf("schemas: added %s", c.Name)
		}
	}
	return nil
}

func setupLogging(path, level string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	corelog.SetConfig(corelog.Config{
		Level:        level,
		Format:       "text",
		Output:       path,
		DisableColor: true,
	})
	log.SetOutput(f)
	return nil
}
