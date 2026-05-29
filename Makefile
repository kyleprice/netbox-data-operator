.PHONY: build test test-integration lint docker-build

IMAGE ?= netbox-data-operator:latest

build:
	go build -o bin/netbox-sync ./cmd/netbox-sync

test:
	go test ./...

test-integration:
	@echo "Integration tests log progress to stderr; use INTEGRATION_VERBOSE=1 for command output"
	go test -tags=integration -timeout=30m -count=1 -v ./test/integration/...

lint:
	go vet ./...
	go test ./...

docker-build:
	docker build -t $(IMAGE) .
