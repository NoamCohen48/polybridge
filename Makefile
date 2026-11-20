SHELL := /bin/bash
export PATH := $(HOME)/go/bin:$(PATH)

.PHONY: all gen gen-go gen-python lint build test fuzz e2e chaos check clean

all: gen build test

## Generate stubs from protocol/polybridge/v1/provider.proto
gen: gen-go gen-python

gen-go:
	buf lint
	buf generate

gen-python:
	cd examples/hello-python && uv sync --frozen --quiet && mkdir -p gen && \
	  uv run --frozen python -m grpc_tools.protoc -I ../../protocol \
	    --python_out=gen --grpc_python_out=gen --pyi_out=gen polybridge/v1/provider.proto

lint:
	buf lint
	go vet ./...
	test -z "$$(gofmt -l cmd internal)" || (gofmt -l cmd internal; exit 1)

## Build the generic shim
build:
	go build -o .build/terraform-provider-polybridge ./cmd/terraform-provider-polybridge

test:
	go test ./...

fuzz:
	go test ./internal/values -run '^$$' -fuzz FuzzFromJSON -fuzztime 30s

## End-to-end against real engines (binaries from .tools/bin or PATH)
e2e:
	scripts/e2e.sh tofu
	scripts/e2e.sh terraform

chaos:
	scripts/chaos.sh tofu

check: lint test e2e chaos

clean:
	rm -rf .build
