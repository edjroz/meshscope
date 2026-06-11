DEFRADB_REPO ?= $(HOME)/Repos/defradb
DEFRADB_IMAGE ?= defra-control/defradb:dev
SCALE ?= 5
# WORKER_PORTS=true publishes each scaled worker's HTTP API on a host port
# in the range BASE_WORKER_PORT..MAX_WORKER_PORT so the TUI can reach them
# via --endpoint NAME=URL flags.
WORKER_PORTS ?= false
BASE_WORKER_PORT ?= 9182
MAX_WORKER_PORT ?= 9281
# OTEL=true layers docker-compose.otel.yml so the otel-collector
# service comes up alongside the rig and every defradb pushes OTLP to
# it. The TUI's Metrics tab then scrapes http://127.0.0.1:8889/metrics.
OTEL ?= false

COMPOSE_BASE = -f deploy/docker-compose.yml
ifeq ($(WORKER_PORTS),true)
COMPOSE_OVERLAY += -f deploy/docker-compose.worker-ports.yml
endif
ifeq ($(OTEL),true)
COMPOSE_OVERLAY += -f deploy/docker-compose.otel.yml
endif
COMPOSE = docker compose $(COMPOSE_BASE) $(COMPOSE_OVERLAY)

export DEFRADB_IMAGE
export BASE_WORKER_PORT
export MAX_WORKER_PORT

.PHONY: test test-int build build-defradb build-streamer scale-up scale-down scale-logs scale-clean scale-purge scale-ports stream-up stream-down stream-logs run

test:
	go test ./...

test-int:
	go test -tags integration ./...

build:
	go build -o defra-control .

build-defradb:
	docker build \
	  -f $(DEFRADB_REPO)/tools/defradb.containerfile \
	  -t $(DEFRADB_IMAGE) \
	  $(DEFRADB_REPO)

# build-streamer builds the cmd/streamer demo-traffic image. Compose's
# 'streamer-*' services trigger this automatically via 'build:' on
# 'stream-up', so this target is mostly for manual rebuilds.
build-streamer:
	docker build \
	  -f deploy/streamer.Dockerfile \
	  -t defra-control/streamer:dev \
	  .

scale-up:
	$(COMPOSE) up -d --scale node=$(SCALE)
ifeq ($(WORKER_PORTS),true)
	@$(MAKE) -s scale-ports
endif

# scale-ports prints the host port each worker landed on, formatted as
# --endpoint flags so the operator can copy-paste them into the TUI.
# Uses POSIX shell + grep + sed so it works on macOS's BSD awk (which
# lacks gawk's match-capture syntax).
scale-ports:
	@docker ps --filter "label=com.docker.compose.project=defra-control-scale" \
	  --filter "label=com.docker.compose.service=node" \
	  --format '{{.Names}}|{{.Ports}}' \
	| while IFS='|' read name ports; do \
	    idx=$${name##*-}; \
	    port=$$(printf '%s\n' "$$ports" | grep -oE '0\.0\.0\.0:[0-9]+->9181' | head -n1 | sed -E 's/.*:([0-9]+).*/\1/'); \
	    if [ -n "$$port" ]; then \
	      printf "  --endpoint w%s=http://127.0.0.1:%s\n" "$$idx" "$$port"; \
	    fi; \
	  done

# stream-up brings up the scale rig AND the 'traffic' profile that
# adds demo schemas + four continuous streamers. Composes nicely with
# WORKER_PORTS=true / OTEL=true.
stream-up:
	$(COMPOSE) --profile traffic up -d --scale node=$(SCALE) --build
ifeq ($(WORKER_PORTS),true)
	@$(MAKE) -s scale-ports
endif

stream-down:
	$(COMPOSE) --profile traffic down --remove-orphans

stream-logs:
	$(COMPOSE) --profile traffic logs -f --tail=50 streamer-user streamer-post streamer-sensor streamer-event

# --remove-orphans makes the down robust against services declared by
# an overlay that the operator didn't include on the down command
# (e.g. `make scale-up OTEL=true` then `make scale-down` without the
# flag leaves the otel-collector running and the network undeletable).
scale-down:
	$(COMPOSE) down --remove-orphans

scale-logs:
	$(COMPOSE) logs -f --tail=50

scale-clean: scale-down
	rm -rf scale-data/

# scale-purge is the full reset: stop containers, drop anonymous volumes
# and orphan containers, delete the persisted data dir, and remove the
# local defradb image. The next `make scale-up` will rebuild everything
# from scratch.
scale-purge:
	$(COMPOSE) down -v --remove-orphans
	rm -rf scale-data/
	-docker rmi $(DEFRADB_IMAGE)

run:
	go run .
