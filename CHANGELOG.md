# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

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
  a `▶` marker. `d` / `u` route to the selected row's endpoint
  (currently always `local` — Phase C will make this per-endpoint).

### Changed
- Default `--p2p-listen` is now `/ip4/0.0.0.0/tcp/0` (OS-assigned port)
  instead of `/ip4/0.0.0.0/tcp/9171`, so the TUI no longer collides with
  a sibling defradb (e.g. the docker scale rig's seed) that already owns
  the canonical 9171 on the host.

## [0.0.1] - 2026-06-10
### Added
- Initial scaffolding for `defra-control`, an embedded-node TUI for DefraDB.
- Bubble Tea UI with Overview, Peers, Replicators, Topology, Events tabs.
- In-process subscription to the DefraDB event bus for real-time updates.
- Periodic snapshot collector as a self-healing fallback for missed events.
- ASCII star topology renderer for the local node and its connected peers.
- `deploy/docker-compose.yml` scale rig (seed + N worker nodes) for dev testing.
