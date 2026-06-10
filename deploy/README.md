# Scale rig

A docker-compose stack that boots a DefraDB seed node and N worker nodes
so the TUI can be exercised against a real P2P mesh.

## Image

The compose file uses `${DEFRADB_IMAGE:-defra-control/defradb:dev}`. Build
it from a local DefraDB checkout (the upstream repo ships a containerfile
at `tools/defradb.containerfile`):

```bash
make build-defradb            # defaults to DEFRADB_REPO=$HOME/Repos/defradb
make build-defradb DEFRADB_REPO=/path/to/defradb
```

To use an upstream-published image instead, set `DEFRADB_IMAGE` and skip
the local build:

```bash
DEFRADB_IMAGE=sourcenetwork/defradb:vX.Y.Z make scale-up
```

## Topology

- `seed` — single bootstrap node. HTTP API on host port 9181, P2P on 9171.
  Persists its identity at `./scale-data/seed/` so the PeerID is stable
  across `scale-down`/`scale-up`.
- `node` — scalable worker service. Each replica fetches the seed's
  multiaddr via the seed's HTTP API and starts with `--peers <multiaddr>`.
  Workers are ephemeral (no volume).

## Networking notes

Workers and the seed share the `defra` bridge network. The seed's libp2p
host listens on `0.0.0.0:9171` and reports its bridge IP in its `peerinfo`
response — workers dial that directly. Loopback addresses (`127.0.0.1`,
`0.0.0.0`) are rewritten to the `seed` DNS name as a safety net.

## Caveats

- The compose stack uses `--no-keyring`, which means no encryption keys
  and no signing identity. Suitable for local development only.
- The seed's keyring directory is checked-into-volume but the contents are
  generated on first run — there is no committed key fixture.
