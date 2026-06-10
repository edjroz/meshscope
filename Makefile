DEFRADB_REPO ?= $(HOME)/Repos/defradb
DEFRADB_IMAGE ?= defra-control/defradb:dev
SCALE ?= 5

COMPOSE = docker compose -f deploy/docker-compose.yml
export DEFRADB_IMAGE

.PHONY: test test-int build build-defradb scale-up scale-down scale-logs scale-clean run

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

scale-down:
	$(COMPOSE) down

scale-logs:
	$(COMPOSE) logs -f --tail=50

scale-clean: scale-down
	rm -rf scale-data/

run:
	go run .
