# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.0.9] - 2026-06-10
### Changed
- **Project renamed to `meshscope`.** Module path is now
  `github.com/edjroz/meshscope`; binary, docker-compose service
  prefixes (`meshscope-seed`, `meshscope-scale-node-N`,
  `meshscope-otel-collector`), and the runtime log file
  (`meshscope.log`) follow.

### Fixed
- **Streamer no longer dedups itself into silence.** The generator
  bakes a monotonic per-call sequence into `User.email`,
  `Post.title`, `Sensor.deviceID`, and `Event.payload`. Without
  it the seeded RNG's small combinatoric space (~3,920 unique
  User combos) saturated within minutes, producing identical
  field sets → identical content-addressed `_docID`s → DefraDB
  silently dedup'd subsequent writes and the Events / Progress
  tabs went quiet. Determinism for a given `--seed` is preserved.
- **Query overlay submits on terminals that fold `ctrl+enter` into
  plain `enter`.** macOS Terminal.app (among others) sends
  identical bytes for the two; the overlay now also accepts `F5`,
  `alt+enter`, and `ctrl+s` as submit aliases. Placeholder and
  footer hints updated to surface the alternatives.

## [0.0.8] - 2026-06-11
### Added
- **Scrollable tab bodies.** Each tab now owns a `bubbles/viewport`;
  content that exceeds the body height scrolls instead of being
  chopped at the bottom. Keys: `↑/↓` (scrolls on read-only tabs;
  moves selection on Peers/Replicators/Collections); `pgup`/`pgdn`
  page-scroll on any tab; `home`/`end` jump to top/bottom; mouse
  wheel delegates to the active viewport. Per-tab YOffset persists
  across tab switches.
- **Free-form GraphQL query overlay.** Press `?` on any tab to open
  a fullscreen `bubbles/textarea` + `bubbles/viewport`. `ctrl+enter`
  runs against the local node, `ctrl+r` walks a 10-entry history,
  `esc` closes. On the Collections tab with a selected row the
  textarea pre-fills `query { <Collection>(limit: 5) { _docID } }`.

### Changed
- `internal/actions/actions.go` adds a `Querier` interface (separate
  from the mutating `Actions`) implemented by the embedded local
  node via `e.Node.DB.ExecRequest`.

## [0.0.7] - 2026-06-10
### Added
- **Per-instance OTel labels.** Each defradb container emits
  `service.instance.id` via `OTEL_RESOURCE_ATTRIBUTES`; the seed is
  hardcoded to `seed` and each scaled `node` container dynamically
  exports its hostname. The scraper's endpoint-label precedence now
  prefers `service_instance_id` over the fleet-wide `service_name=
  DefraDB`. Result: the Metrics tab breaks down per-instance.
- **Topology palette** — seed hubs render in yellow; hubs whose
  PeerID appears as a target in `state.Replicators[LocalEndpoint]`
  render in magenta. Status colors (stale / unreachable / bad) still
  take precedence so an unhealthy seed turns yellow→red.
- **Collections inline sample** — the selected row on tab 6 now
  shows up to 5 recent `_docID`s alongside the schema, refreshed on
  the snapshot tick. Confirms at a glance that data is actually
  landing.
- **Mouse** — `tea.WithMouseCellMotion()` is enabled; left-click on a
  tab label switches tabs, left-click on a body row updates
  `selectedRow` for the active tab.

### Fixed
- streamer's `create_<Collection>` mutation corrected to
  `add_<Collection>` (DefraDB's actual create verb). Combined with
  v0.0.6's auto-replicate, the Progress + Events tabs now fill
  during the demo flow.
- `setupAutoReplicate` deletes any prior replicator on the remote
  before adding a fresh one, so a TUI restart's new random port
  doesn't leave a stale dead-address replicator on seed.

## [0.0.6] - 2026-06-10
### Added
- `--auto-replicate-from NAME` flag — references an `--endpoint NAME`
  and asks that remote to `AddReplicator` targeting the local node's
  multiaddr for the `--subscribe` collections on startup. Replaces
  reliance on gossipsub mesh formation in the demo flow; push-based,
  deterministic. Recommended:
  `--auto-replicate-from seed`.
- `--schemas-dir PATH` flag (rolled in from the v0.0.5 follow-up) —
  reads every `.graphql` in the directory and adds it to the LOCAL
  node's schema on startup, before `--subscribe` runs. Closes a hole
  where `--subscribe User` would fail with "collection not found"
  because the streamer-seeder only added schemas to the seed.
- Listener emits one log line per event the local bus delivers
  (`events: bus delivered <name>`), so future "Events tab empty"
  reports can diagnose themselves with `grep` on `meshscope.log`.
- Startup banner: `local node: peerID=… listen=[…] subscribed=[…]
  auto-replicate-from="…"` after embed.Start + subscribe + auto-
  replicate finish.
- Streamer's `schemas` subcommand also calls `AddP2PCollections` on
  the same endpoint so the publisher (seed) actually broadcasts on
  writes — without it the seed wrote docs locally but never
  published.

### Fixed
- Events / Progress tabs no longer empty in the documented demo
  flow. The previous gossipsub-only path occasionally failed to
  graft local into the seed's topic mesh; the explicit push
  replicator path is the spine of the demo now.
- Events tab empty-state hint now points the user at the
  `events: bus delivered` log line and the `--auto-replicate-from`
  flag.

## [0.0.5] - 2026-06-10
### Added
- `--subscribe COLS,COLS` flag — auto-subscribes the local embedded
  node to the listed collections on startup so P2P replication can
  actually flow into the Progress tab. Recommended demo:
  `--subscribe User,Post,Sensor,Event` paired with `make stream-up`.
- Startup log line `metrics: scraping <URL> every <tick>` in
  `meshscope.log` so future "Metrics empty" reports have a
  breadcrumb to follow.

### Fixed
- **Progress tab** showed empty even when the demo workflow was
  running, because the TUI subscribes to the LOCAL node's bus and
  the streamer writes hit the seed's bus. The local node had no P2P
  subscription so MergeComplete events never propagated. The new
  `--subscribe` flag closes the loop.
- **Metrics tab** showed "not reachable" even when the OTel collector
  was running and serving data. Root cause: the scraper's allow-list
  was built for legacy prometheus-client names
  (`go_memstats_*`, `process_cpu_*`, `go_goroutines`, `go_gc_duration_seconds`),
  but DefraDB on `-tags telemetry` actually emits OTel runtime
  contrib + libp2p RPC names (`go_schedule_duration_seconds`,
  `rpc_inbound_messages_total`, …). Allow-list expanded; renderer
  now shows the actually-available counters.

### Changed
- Metrics tab empty-state distinguishes three cases instead of one:
  `not reachable` (never scraped), `scrape failed: <err>` (scraped
  but failed), `Collector reached, but no metrics in the allow-list
  passed` (scraped fine but filter dropped everything — most often
  means the data shape moved on us).
- Progress tab empty-state names the `--subscribe` flag so a user
  landing on tab 7 sees exactly what to do.

### Known limitations (promoted to Future Goals)
- Metrics tab fleet-aggregates because every DefraDB container
  labels itself `service.name=DefraDB`. Per-instance split needs a
  defradb-side resource-attribute change.

## [0.0.4] - 2026-06-10
### Added
- **Streaming traffic generator** — new `cmd/streamer` Go binary with
  two subcommands (`schemas` to add four demo GraphQL schemas:
  `User`/`Post`/`Sensor`/`Event`; `stream` to push random docs at a
  configurable rate). New docker-compose `traffic` profile wires one
  seeder + four continuous streamers via
  `make stream-up SCALE=N WORKER_PORTS=true`.
- **Replication progress bars** (tab 7 — "Progress") — per
  `(endpoint, collection)` sliding-window rate counters fed by the
  existing `MergeComplete` / `Update` event listener, rendered as
  `bubbles/progress` bars saturating at a tunable target (default
  60/min ≈ 1 doc/s).
- **OpenTelemetry consumption** (tab 8 — "Metrics") — opt-in
  otel-collector container via `make scale-up OTEL=true`; new
  `internal/otel` package scrapes Prometheus exposition from the
  collector, filters to runtime metrics (goroutines, heap, GC, CPU),
  and renders one section per endpoint. Configurable via the
  `--prometheus URL` flag.
- New Makefile targets: `stream-up` / `stream-down` / `stream-logs`,
  `build-streamer`. `OTEL=true` overlay composes with existing
  `WORKER_PORTS=true`.

### Changed
- **Topology readability pass.** Peers whose PeerID matches a registered
  endpoint are now elided as hub-to-hub edges instead of placed as
  separate centroid nodes — the "circle of IDs" artifact at 15+ workers
  is gone when every worker is passed via `--endpoint NAME=URL`. Each
  edge now picks one rune from its overall slope so near-vertical lines
  stop emitting interloper `─` cells from per-step rounding (the
  "broken line" artifact). All peer-label sites (star, multi-hub,
  narrow fallback) resolve through a single `peerDisplay` helper so a
  peer matching a known endpoint always shows that endpoint's friendly
  label.
- **Topology rendering enriched.** Multi-hub canvas now collapses each
  `(hub, peer-group)` to a single edge to the group's centroid, ending
  the v0.0.3 "stacked offset parallel lines" artifact when many peers
  shared a centroid. Hub layout is tighter (clamps `radiusX` so hubs no
  longer get stranded in the corners of wide terminals).
- **Topology colors.** Cyan-bold for the local hub; green/yellow/red
  for remote hubs by `EndpointStatus`; bold blue for "bridge" peers
  (seen by more than one endpoint); bold magenta plus a `★` marker for
  any peer that is the target of a replicator on any endpoint; light
  gray for exclusive peers; dim gray for edges. Lipgloss styles are
  applied via a cell-level color-band system so ANSI escapes never
  collide with column accounting.

## [0.0.3] - 2026-06-10
### Added
- `--endpoint NAME=URL` (repeatable) — render remote DefraDB nodes alongside
  the local embedded node. Each endpoint runs its own snapshot goroutine
  feeding the shared TUI.
- `--endpoint-token NAME=TOKEN` — optional bearer token forwarded to a
  remote endpoint as `Authorization: Bearer …`.
- `internal/remote` package: HTTP-backed `snapshot.Source` plus
  `ClassifyError` which maps `net.Error`/`syscall.ECONNREFUSED`/context
  cancellation → `EndpointUnreachable`, defradb's 401/403 messages →
  `EndpointUnauthorized`, and the 503 "p2p network is disabled" message →
  `EndpointP2PDisabled`. Each remote `Source` also implements
  `actions.Actions` via `http.NewClient`, so the TUI's `c`/`d`/`a`/`s`/`u`
  keys route mutations to the selected row's endpoint.
- Multi-hub topology renderer with shared-peer centroids: hubs sit on a
  regular N-gon, peers are placed at the centroid of the endpoints that
  see them, so cross-endpoint peers visually bridge their hubs.
- Stale endpoint detection: a periodic `StaleCheckMsg` demotes any OK
  endpoint that has not produced a fresh snapshot in `3 × --tick`.
- `deploy/docker-compose.worker-ports.yml` overlay and
  `make scale-up WORKER_PORTS=true`: publishes each scaled worker's HTTP
  API on a host port (default range `9182..9281`) and prints the resulting
  `--endpoint` flags so the operator can paste them into the TUI.

## [0.0.2] - 2026-06-10
### Added
- `internal/actions` package defining the `Actions` interface
  (Connect / Disconnect / AddReplicator / DeleteReplicator /
  AddP2PCollections / DeleteP2PCollections) and a `ResultMsg` payload
  for async outcome feedback. Embedded adapter wires straight onto
  `*node.Embedded`'s `client.P2P` via `options.AddReplicator().SetCollectionNames`.
- Connect / disconnect peers from the Peers tab (`c`, `d`).
- Add / delete replicators from the Replicators tab (`a`, `d`).
- New Collections tab (`6`) with subscribe / unsubscribe (`s`, `u`)
  and an `(empty)` hint when the local node has no P2P collections.
- Bubble Tea modal input system (`ui.Modal`) with `tab` focus cycling,
  `esc` cancel, and `enter` submit (calls user-supplied `tea.Cmd`).
- Per-action result feedback: ResultMsg appends an `EventEntry` to the
  Events tab and surfaces a status line below the header that auto-clears
  via `tea.Tick` after ~3 seconds.
- Row selection on the Peers, Replicators, and Collections tabs.
  `↑`/`↓` (or `k`/`j`) moves selection; the selected row renders with
  a `▶` marker. `d` / `u` route to the selected row's endpoint.

### Changed
- Default `--p2p-listen` is now `/ip4/0.0.0.0/tcp/0` (OS-assigned port)
  instead of `/ip4/0.0.0.0/tcp/9171`, so the TUI no longer collides with
  a sibling defradb (e.g. the docker scale rig's seed) that already owns
  the canonical 9171 on the host.
- `SnapshotMsg` now carries an `Err` field; the UI reducer classifies any
  error into an `EndpointStatus` (OK / Unreachable / Unauthorized /
  P2PDisabled / Stale) and stores the message on the endpoint's
  `LastError`.

## [0.0.1] - 2026-06-10
### Added
- Initial scaffolding for `meshscope`, an embedded-node TUI for DefraDB.
- Bubble Tea UI with Overview, Peers, Replicators, Topology, Events tabs.
- In-process subscription to the DefraDB event bus for real-time updates.
- Periodic snapshot collector as a self-healing fallback for missed events.
- ASCII star topology renderer for the local node and its connected peers.
- `deploy/docker-compose.yml` scale rig (seed + N worker nodes) for dev testing.
