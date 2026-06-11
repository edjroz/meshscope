# defra-control

A terminal UI for monitoring a live [DefraDB](https://github.com/sourcenetwork/defradb)
peer-to-peer network. `defra-control` **embeds DefraDB as a library** and runs
as a node itself, so it can subscribe directly to the in-process event bus
instead of polling — peer join/leave, replicator state, and document merges
appear in real time.

## Status

Experimental, **v0.0.1**. APIs, keybindings, and the on-disk layout will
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
redirected to `./defra-control.log` so they don't corrupt the display.

## Demo flow (full v0.0.4+ feature surface)

Brings up a 15-worker rig, the demo traffic profile, and the OTel
collector. Subscribes the local node to the four demo collections so
the Progress tab fills.

```bash
make build-defradb
make stream-up SCALE=15 WORKER_PORTS=true OTEL=true

SEED_PID=$(docker exec defra-control-seed /defradb client p2p info \
  | jq -r '.[0]' | awk -F'/p2p/' '{print $2}')

go run . \
  --bootstrap /ip4/127.0.0.1/tcp/9171/p2p/$SEED_PID \
  --endpoint seed=http://127.0.0.1:9181 \
  --schemas-dir deploy/schemas \
  --subscribe User,Post,Sensor,Event \
  $(make -s scale-ports)
```

`--schemas-dir` adds the demo `*.graphql` to the local node before
`--subscribe` runs, since each DefraDB instance has its own schema
registry. Without it, the subscribe call would error with
"collection not found".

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
docker exec defra-control-seed /defradb client p2p info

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

- **Per-endpoint Progress** — the Progress tab currently shows only the
  local endpoint's view. A more architectural fix is per-endpoint
  GraphQL doc-count polling so remote endpoints' rates appear too.
- **Per-instance Metrics** — every DefraDB instance currently labels
  itself `service.name=DefraDB`, so the Metrics tab fleet-aggregates.
  Needs a defradb-side patch (or `OTEL_RESOURCE_ATTRIBUTES` override)
  to split per container.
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

TBD.
