SHELL := /bin/bash
export PATH := $(HOME)/go/bin:$(PATH)

.PHONY: all gen gen-go gen-python lint lint-go lint-python build site preview preview-cli preview-python test test-go test-python fuzz e2e chaos e2e-docker chaos-docker check clean

PREVIEW_VERSION ?= 0.1.0
PREVIEW_DIR = $(CURDIR)/.build/preview/$(PREVIEW_VERSION)
PREVIEW_PLATFORM = $(shell go env GOOS)_$(shell go env GOARCH)

PROTO_PY = uv run --frozen python -m grpc_tools.protoc -I $(CURDIR)/protocol polybridge/v1/provider.proto
EXAMPLES = hello-python hello-python-sdk
ENGINES ?= tofu terraform
CHAOS_ENGINE ?= tofu

all: gen build test

## Generate stubs from protocol/polybridge/v1/provider.proto
gen: gen-go gen-python

gen-go:
	buf lint
	buf generate

gen-python:
	cd sdk/python && uv sync --frozen --quiet && \
	  $(PROTO_PY) --python_out=src --grpc_python_out=src --pyi_out=src
	cd examples/hello-python && uv sync --frozen --quiet && mkdir -p gen && \
	  $(PROTO_PY) --python_out=gen --grpc_python_out=gen --pyi_out=gen

lint: lint-go lint-python

lint-go:
	buf lint
	go vet ./...
	test -z "$$(gofmt -l cmd internal)" || (gofmt -l cmd internal; exit 1)

lint-python:
	cd sdk/python && uv run --frozen ruff check && uv run --frozen ruff format --check
	cd examples/hello-python-sdk && uv run --frozen ruff check && uv run --frozen ruff format --check

## Build polybridge (CLI and shim in one binary)
build:
	go build -o .build/polybridge ./cmd/polybridge

## Build the docs site into site/dist (Astro + Starlight; needs npm)
site:
	cd site && npm ci && npm run build

## Build a preview CLI archive and both Python distributions
preview: preview-cli preview-python

## CLI archive for the current GOOS/GOARCH (cross-compile with GOARCH=arm64 make preview-cli)
preview-cli:
	mkdir -p "$(PREVIEW_DIR)/bin/$(PREVIEW_PLATFORM)"
	CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(PREVIEW_VERSION)" \
	  -o "$(PREVIEW_DIR)/bin/$(PREVIEW_PLATFORM)/polybridge" ./cmd/polybridge
	tar -czf "$(PREVIEW_DIR)/polybridge_$(PREVIEW_VERSION)_$(PREVIEW_PLATFORM).tar.gz" \
	  -C "$(PREVIEW_DIR)/bin/$(PREVIEW_PLATFORM)" polybridge -C "$(CURDIR)" LICENSE

preview-python:
	uv build --no-create-gitignore --out-dir "$(PREVIEW_DIR)" sdk/python
	uv build --no-create-gitignore --out-dir "$(PREVIEW_DIR)" examples/hello-python-sdk

test: test-go test-python

test-go:
	go test ./...

test-python:
	cd sdk/python && uv run --frozen pytest -q

fuzz:
	go test ./internal/values -run '^$$' -fuzz FuzzFromJSON -fuzztime 30s

## End-to-end against real engines (binaries from .tools/bin or PATH)
e2e:
	npm --prefix examples/hello-typescript ci --ignore-scripts
	npm --prefix examples/hello-typescript run build
	for e in $(ENGINES); do \
	  for ex in $(EXAMPLES); do scripts/e2e.sh $$e $$ex || exit 1; done; \
	  scripts/state-upgrade.sh $$e && scripts/typescript-e2e.sh $$e || exit 1; \
	done

chaos:
	for ex in $(EXAMPLES); do scripts/chaos.sh $(CHAOS_ENGINE) $$ex || exit 1; done

## The same scenario with the provider in a container (docker adapter; needs a Docker Engine)
e2e-docker:
	for e in $(ENGINES); do scripts/e2e.sh $$e hello-python-sdk docker || exit 1; done

chaos-docker:
	scripts/chaos.sh $(CHAOS_ENGINE) hello-python-sdk docker

check: lint test e2e chaos e2e-docker chaos-docker

clean:
	rm -rf .build
