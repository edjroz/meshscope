# Tiny container that bundles cmd/streamer with no transitive deps.
# Two stages: a Go builder, then a Debian-slim runtime that just holds
# the static binary. Build context is the project root (set by the
# docker compose 'build.context' to '..' from this file's directory).

FROM docker.io/golang:1.25-bookworm AS build
WORKDIR /src
# A minimal stand-alone go.mod so the streamer builds in isolation
# without the project's defradb replace directive.
COPY deploy/streamer.gomod ./go.mod
COPY cmd/streamer ./cmd/streamer
RUN CGO_ENABLED=0 go build -o /out/streamer ./cmd/streamer

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/streamer /usr/local/bin/streamer
ENTRYPOINT ["/usr/local/bin/streamer"]
