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

## Publishing worker ports for the TUI (`WORKER_PORTS=true`)

By default only the seed publishes its HTTP API on the host (port 9181); the
worker replicas keep their APIs container-internal. To point the TUI at a
remote worker via `--endpoint NAME=URL`, you need that worker's HTTP API
reachable from the host. Pass `WORKER_PORTS=true` to layer the
`docker-compose.worker-ports.yml` overlay:

```bash
make scale-up SCALE=5 WORKER_PORTS=true
```

The overlay publishes each worker's port 9181 onto a host port in
`BASE_WORKER_PORT..MAX_WORKER_PORT` (defaults `9182..9281`). Docker picks
an unused port inside that window for each replica.

After `scale-up`, the Makefile prints a pre-formatted block of `--endpoint`
flags you can paste straight into the TUI invocation:

```
$ make scale-up SCALE=3 WORKER_PORTS=true
  --endpoint w1=http://127.0.0.1:9182 \
  --endpoint w2=http://127.0.0.1:9183 \
  --endpoint w3=http://127.0.0.1:9184 \

$ go run . \
    --endpoint seed=http://127.0.0.1:9181 \
    --endpoint w1=http://127.0.0.1:9182 \
    --endpoint w2=http://127.0.0.1:9183
```

To inspect mappings later (or rebuild the snippet), run `make scale-ports`.

## Caveats

- The compose stack uses `--no-keyring`, which means no encryption keys
  and no signing identity. Suitable for local development only.
- The seed's keyring directory is checked-into-volume but the contents are
  generated on first run — there is no committed key fixture.
