GO ?= go
GOFMT ?= gofmt

.PHONY: check fmt vet test build lint

check: fmt vet test

fmt:
	@out=$$(gofmt -l . 2>/dev/null | grep -v '^vendor/' || true); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi; \
	echo "gofmt ok"

vet:
	@pkgs=$$($(GO) list ./... 2>/dev/null || true); \
	if [ -z "$$pkgs" ]; then echo "no go packages yet"; exit 0; fi; \
	$(GO) vet ./... && echo "vet ok"

test:
	@pkgs=$$($(GO) list ./... 2>/dev/null || true); \
	if [ -z "$$pkgs" ]; then echo "no go packages yet"; exit 0; fi; \
	$(GO) test ./...

build:
	@if [ ! -d cmd/sephira ]; then echo "cmd/sephira not created yet"; exit 0; fi; \
	CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o bin/sephira ./cmd/sephira && echo "built bin/sephira"

lint:
	@if command -v golangci-lint >/dev/null 2>&1; then \
		pkgs=$$($(GO) list ./... 2>/dev/null || true); \
		if [ -z "$$pkgs" ]; then echo "no go packages yet"; exit 0; fi; \
		golangci-lint run ./...; \
	else echo "golangci-lint not installed, skipped"; fi
