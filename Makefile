DEFRADB_REPO ?= $(HOME)/Repos/defradb
DEFRADB_IMAGE ?= defra-control/defradb:dev
SCALE ?= 5
# WORKER_PORTS=true publishes each scaled worker's HTTP API on a host port
# in the range BASE_WORKER_PORT..MAX_WORKER_PORT so the TUI can reach them
# via --endpoint NAME=URL flags.
WORKER_PORTS ?= false
BASE_WORKER_PORT ?= 9182
MAX_WORKER_PORT ?= 9281

COMPOSE_BASE = -f deploy/docker-compose.yml
ifeq ($(WORKER_PORTS),true)
COMPOSE_OVERLAY = -f deploy/docker-compose.worker-ports.yml
endif
COMPOSE = docker compose $(COMPOSE_BASE) $(COMPOSE_OVERLAY)

export DEFRADB_IMAGE
export BASE_WORKER_PORT
export MAX_WORKER_PORT

.PHONY: test test-int build build-defradb scale-up scale-down scale-logs scale-clean scale-ports run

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

scale-up:
	$(COMPOSE) up -d --scale node=$(SCALE)
ifeq ($(WORKER_PORTS),true)
	@$(MAKE) -s scale-ports
endif

# scale-ports prints the host port each worker landed on, formatted as
# --endpoint flags so the operator can copy-paste them into the TUI.
scale-ports:
	@docker ps --filter "label=com.docker.compose.project=defra-control-scale" \
	  --filter "label=com.docker.compose.service=node" \
	  --format '{{.Names}} {{.Ports}}' | awk '\
	    { \
	      match($$0, /0\.0\.0\.0:([0-9]+)->9181/, a); \
	      if (a[1] != "") { \
	        n=split($$1, parts, "-"); \
	        idx=parts[n]; \
	        printf "  --endpoint w%s=http://127.0.0.1:%s \\\n", idx, a[1] \
	      } \
	    }'

scale-down:
	$(COMPOSE) down

scale-logs:
	$(COMPOSE) logs -f --tail=50

scale-clean: scale-down
	rm -rf scale-data/

run:
	go run .
