# PolyBridge

**Write Terraform / OpenTofu providers in any language.**

PolyBridge is a generic Go provider (the *shim*) that starts your code as a child process and talks to it over a
small gRPC protocol, [`protocol/polybridge/v1/provider.proto`](protocol/polybridge/v1/provider.proto). Your code
declares real, typed resources from `GetSchema`, so users write `hello_file`, not an untyped blob. Any language
with gRPC support works from the `protoc`-generated stubs.

> Status: **M0 spike**. The shim, protocol and a Python example work end to end on OpenTofu and Terraform. There
> is no SDK yet; the example uses raw stubs. Plan and design: [`.docs/report.md`](.docs/report.md).

## How it works

```
Terraform/OpenTofu ──tfplugin6──▶ shim (Go, terraform-provider-<name>) ──polybridge.v1 gRPC, unix socket──▶ your code
```

1. Terraform starts `terraform-provider-<name>`, which is the shim binary under that name.
2. The shim reads `polybridge.yaml` (from `$POLYBRIDGE_MANIFEST`, or next to the binary) and starts
   `runtime.command` with `POLYBRIDGE_ADDR=unix:///…/s.sock`.
3. Your code serves `ProviderService` on that address. The shim calls `GetSchema`, builds the Terraform schema at
   runtime, and forwards every operation. Values travel as JSON.
4. The shim does the Terraform-specific work: planning (computed values, `requires_replace`,
   `use_state_for_unknown`), value conversion, validating your responses, and process supervision.

## Try the example

Requirements: Go, [uv](https://docs.astral.sh/uv/), and `tofu` or `terraform` (on PATH or in `.tools/bin`).

```bash
make gen          # Go + Python stubs from the .proto
make e2e          # create / update / drift / replace / import / destroy on tofu and terraform
make chaos        # SIGKILL the shim mid-plan; checks the Python process dies too
```

The example provider is [`examples/hello-python/provider.py`](examples/hello-python/provider.py), about 200 lines of
plain Python against the generated stubs.

## Layout

| Path | What |
|---|---|
| `protocol/polybridge/v1/provider.proto` | The protocol. The only contract between shim and provider |
| `cmd/terraform-provider-polybridge` | Shim entry point |
| `internal/manifest` | `polybridge.yaml` discovery and parsing |
| `internal/child` | Starting and supervising the provider process (unix socket, process group, Pdeathsig) |
| `internal/schema` | `polybridge.v1.Schema` → terraform-plugin-framework schemas |
| `internal/values` | Terraform values ⇄ JSON + unknown paths (strict, fuzzed) |
| `internal/provider` | Runtime-built framework provider, resources, data sources, default planner |
| `examples/hello-python` | M0 example: `hello_file` resource + data source in Python |
| `scripts/` | End-to-end and orphan tests |
| `.docs/` | Product, requirements, design, alternatives, **report** |
