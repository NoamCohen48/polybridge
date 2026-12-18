SHELL := /bin/bash
export PATH := $(HOME)/go/bin:$(PATH)

.PHONY: all gen gen-go gen-python lint build preview test test-go test-python fuzz e2e chaos check clean

PREVIEW_VERSION ?= 0.1.0
PREVIEW_DIR = $(CURDIR)/.build/preview/$(PREVIEW_VERSION)
PREVIEW_PLATFORM = $(shell go env GOOS)_$(shell go env GOARCH)

PROTO_PY = uv run --frozen python -m grpc_tools.protoc -I $(CURDIR)/protocol polybridge/v1/provider.proto
EXAMPLES = hello-python hello-python-sdk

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

lint:
	buf lint
	go vet ./...
	test -z "$$(gofmt -l cmd internal)" || (gofmt -l cmd internal; exit 1)
	cd sdk/python && uv run --frozen ruff check && uv run --frozen ruff format --check
	cd examples/hello-python-sdk && uv run --frozen ruff check && uv run --frozen ruff format --check

## Build polybridge (CLI and shim in one binary)
build:
	go build -o .build/polybridge ./cmd/polybridge

## Build a preview CLI archive and both Python distributions
preview:
	mkdir -p "$(PREVIEW_DIR)/bin"
	go build -trimpath -ldflags "-X main.version=$(PREVIEW_VERSION)" -o "$(PREVIEW_DIR)/bin/polybridge" ./cmd/polybridge
	tar -czf "$(PREVIEW_DIR)/polybridge_$(PREVIEW_VERSION)_$(PREVIEW_PLATFORM).tar.gz" -C "$(PREVIEW_DIR)/bin" polybridge -C "$(CURDIR)" LICENSE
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
	for ex in $(EXAMPLES); do for e in tofu terraform; do scripts/e2e.sh $$e $$ex || exit 1; done; done

chaos:
	for ex in $(EXAMPLES); do scripts/chaos.sh tofu $$ex || exit 1; done

check: lint test e2e chaos

clean:
	rm -rf .build
