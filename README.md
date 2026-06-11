# meshscope

A terminal UI for monitoring a live [DefraDB](https://github.com/sourcenetwork/defradb)
peer-to-peer network. `meshscope` **embeds DefraDB as a library** and runs
as a node itself, so it can subscribe directly to the in-process event bus
instead of polling — peer join/leave, replicator state, and document merges
appear in real time.

## Status

Experimental, **v0.0.9**. APIs, keybindings, and the on-disk layout will
change. Treat the embedded badger store as throwaway.

## Quick start

Requires Go 1.25.9+ (matches DefraDB's minimum; older toolchains will
auto-download via `GOTOOLCHAIN=auto`, which is Go's default).

```bash
# stand-alone node, ephemeral store, dial one bootstrap peer
go run . \
  --ephemeral \
  --bootstrap /ip4/127.0.0.1/tcp/9282/p2p/12D3KooW...
```

The TUI takes over the terminal (alt-screen). DefraDB's own logs are
redirected to `./meshscope.log` so they don't corrupt the display.

## Demo flow (full v0.0.4+ feature surface)

Brings up a 15-worker rig, the demo traffic profile, and the OTel
collector. Subscribes the local node to the four demo collections so
the Progress tab fills.

```bash
make build-defradb
make stream-up SCALE=15 WORKER_PORTS=true OTEL=true

SEED_PID=$(docker exec meshscope-seed /defradb client p2p info \
  | jq -r '.[0]' | awk -F'/p2p/' '{print $2}')

go run . \
  --bootstrap /ip4/127.0.0.1/tcp/9171/p2p/$SEED_PID \
  --endpoint seed=http://127.0.0.1:9181 \
  --schemas-dir deploy/schemas \
  --subscribe User,Post,Sensor,Event \
  --auto-replicate-from seed \
  $(make -s scale-ports)
```

### v0.0.7 conveniences

- **Tab 8 Metrics** is now per-instance — one section per
  `seed` / `meshscope-scale-node-N` rather than fleet-aggregated.
- **Tab 4 Topology** colors the seed yellow and any of local's
  replicator targets magenta. Unhealthy endpoints still go yellow
  (stale) or red (unreachable / p2p-disabled).
- **Tab 6 Collections** expands the selected row with the schema
  AND a refreshing sample of the most recent 5 `_docID`s — at-a-
  glance confirmation that documents are landing.
- **Mouse** — left-click on a tab label switches tabs; left-click on
  a body row selects it. Most terminals work out of the box.

### v0.0.8 conveniences

- **Scrollable tab bodies.** `pgup` / `pgdn` page-scroll, `home` /
  `end` jump, mouse wheel scrolls. On Peers / Replicators /
  Collections, `↑/↓` still moves the selected row; everywhere else
  arrows scroll. Each tab's scroll position persists across tab
  switches.
- **Ad-hoc GraphQL queries.** Press `?` from any tab to open the
  query overlay — multi-line textarea + result viewport,
  `ctrl+enter` runs, `ctrl+r` walks history, `esc` closes. On
  Collections it pre-fills `query { <SelectedCollection>(limit: 5) { _docID } }`.

Flag intent:
- `--schemas-dir` adds the demo `*.graphql` to the local node so
  `--subscribe` can find them. Each DefraDB instance has its own
  schema registry; the streamer-seeder only adds them to seed.
- `--subscribe` joins the local node to the four collections' P2P
  topics. Required for the Progress + Events tabs to receive merge
  events.
- `--auto-replicate-from seed` asks the seed (via its HTTP API) to
  `AddReplicator` targeting the local node's libp2p multiaddr for
  those collections. Push-based; deterministic. Without it the demo
  relies on gossipsub mesh formation which has been observed to
  silently not graft local into seed's topic mesh.

After ~30 seconds:

- Tab 7 **Progress** — one bar per `(local, collection)` filling at the
  streamer's rate.
- Tab 8 **Metrics** — one `DefraDB` section with fleet-aggregated
  counters (inbound msgs, outbound reqs, sched latency, bytes).
  Per-instance breakdown is a known v0.0.6 follow-up; DefraDB hard-codes
  `service.name=DefraDB`, so all instances collapse into one label set.

## Scale rig

A docker-compose stack in `deploy/` boots a seed node plus N workers so
you can exercise the topology view against a real mesh:

```bash
make scale-up           # seed + 5 workers
make scale-up SCALE=20  # seed + 20 workers
make scale-logs
make scale-down
make scale-clean        # nuke ./scale-data/
```

The seed uses a fixed Ed25519 keypair from `deploy/seed-key.bin` so other
nodes (and your local TUI) have a stable multiaddr to dial. **That key is
a development fixture — never reuse it in production.**

Then run the TUI against the seed. By default the TUI binds its libp2p
host to an OS-assigned port (`tcp/0`) so it does not collide with the
seed's 9171 published on the host:

```bash
# grab the seed's PeerID
docker exec meshscope-seed /defradb client p2p info

# point the TUI at the seed (use 127.0.0.1, the bridge IP isn't host-routable)
go run . --bootstrap /ip4/127.0.0.1/tcp/9171/p2p/12D3Koo...
```

## Keybindings

| Key      | Action                  |
| -------- | ----------------------- |
| `1`–`5`  | switch tabs             |
| `q`      | quit                    |
| `r`      | force snapshot refresh  |
| `/`      | filter (peers/events)   |
| `?`      | help                    |

## Development

This project follows strict TDD with **one commit per red/green/refactor
phase**. The git log should read as an interleaved sequence of `red:` /
`green:` / `refactor:` commits across packages.

```bash
make test         # go test ./...
make test-int     # integration tests (-tags integration), slower
make scale-up
make scale-down
```

Package roles:

- `internal/model` — pure data types and the snapshot reducer.
- `internal/events` — `event.Bus` subscriber that emits `tea.Msg`.
- `internal/snapshot` — periodic state collector behind a `peerSource` interface.
- `internal/node` — embedded `*node.Node` bootstrap.
- `internal/ui` — Bubble Tea model, tabs, and the topology renderer.

## Future goals

- **Gossipsub investigation** — `--auto-replicate-from` works around an
  observed flake where local doesn't graft into seed's gossipsub topic
  mesh; the underlying defradb-side cause is still unknown.
- **Multi-endpoint auto-replicate** — `--auto-replicate-from "*"` to
  ask every registered endpoint to push, not just one.
- **Streamer determinism across restarts** — v0.0.9 added a monotonic
  per-call sequence so a single run never collides; the counter is
  in-memory though, so the *next* run replays the same first-N docs
  and dedups against them. Persist the counter (or seed it from
  wall-clock) so consecutive restarts keep producing fresh content.
- **Cross-session stale-replicator GC** — `--auto-replicate-from`
  deletes any prior replicator on the remote whose target PeerID
  matches the local node's *current* PeerID. PeerIDs from earlier
  sessions don't match (libp2p port / keypair change on restart) and
  pile up as dead Status=Inactive rows on the seed. Surface a
  Replicators-tab "purge stale" action, or a `--gc-stale-replicators`
  flag that scans the remote's list and removes any that fail to
  dial.
- **Auto-detect reachable multiaddr** — `pickReplicableMultiaddr` does
  a first-non-loopback pick; NAT-traversal / relay multiaddrs deserve
  smarter handling.
- **Per-endpoint Progress** — the Progress tab currently shows only the
  local endpoint's view. A more architectural fix is per-endpoint
  GraphQL doc-count polling so remote endpoints' rates appear too.
- **Per-row precision in selection auto-scroll** — v0.0.8 uses an
  approximate Y-offset for body clicks and selection scroll; precise
  mapping needs per-tab layout introspection.
- **Query target switching in the overlay** — v0.0.8 hardcodes the
  local node. A future iteration adds a `target: NAME` header line
  so `--endpoint` remote nodes are queryable too.
- **Query history persistence** — currently an in-process ring of 10;
  serializing to `~/.cache/meshscope/history` would survive
  restarts.
- **Field projection in Collection sample** — currently `_docID`-only;
  the schema's first 2-3 scalar fields could project alongside.
- **Per-document replication progress** — show which specific document
  landed where (today aggregate at collection level).
- **OTel trace viewer** — the otel-collector pipeline already ingests
  traces alongside metrics; surface them in a future Traces tab.
- **Authenticated Prometheus / OTel endpoints** — currently the scraper
  assumes the collector is on loopback; add `--prometheus-auth bearer:TOKEN`
  for production rigs.
- **Production-grade traffic generator** — the v0.0.4 streamer is for
  demos; benchmarking workloads need separate tooling (rate-bound, mix
  control, multi-target).
- **Recorded sessions** — `--record session.jsonl` to capture events for
  offline replay and demos.
- **Alert view** — surface `ReplicatorFailure` bursts as a dedicated panel.
- **Configurable themes** — Lip Gloss styles selectable via `--theme`.
- **WebGL companion** — additive browser viewer rendering the same
  `model.State` as a rotatable 3D mesh (TUI's ASCII Topology tab stays).

## License

[MIT](./LICENSE) © 2026 Eduardo Diaz.
