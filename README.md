# PolyBridge

**Write Terraform / OpenTofu providers in any language.**

PolyBridge is a generic Go provider (the *shim*) that starts your code as a child process and talks to it over a
small gRPC protocol, [`protocol/polybridge/v1/provider.proto`](protocol/polybridge/v1/provider.proto). Your code
declares real, typed resources from `GetSchema`, so users write `hello_file`, not an untyped blob. Any language
with gRPC support works from the `protoc`-generated stubs.

> Status: **early, not in production.** The shim, the protocol (nested attributes, validators, defaults, a plan hook, private state, timeouts) and a Python SDK
> work end to end on OpenTofu and Terraform. Plan and design: [`.docs/report.md`](.docs/report.md).

## Python in one screen

```python
from polybridge import NotFound, Provider, Resource, attr

app = Provider("hello")

@app.resource("file")
class File(Resource):
    """A local text file."""
    path: str = attr(requires_replace=True)
    content: str
    id: str = attr(computed=True, use_state_for_unknown=True)

    def create(self, ctx):          # self is the plan
        write(self.path, self.content)
        self.id = self.path
        return self

    def read(self, ctx):            # self is the stored state
        if not exists(self.id):
            raise NotFound()
        self.content = load(self.id)
        return self

    def update(self, prior, ctx): ...
    def delete(self, ctx): ...

app.serve()
```

Users then write `resource "hello_file" "x" { path = "a.txt", content = "hi" }`. See [`sdk/python`](sdk/python).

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
   `use_state_for_unknown`, plus an optional plan hook into your code), declarative validators, config rules and defaults, value conversion, validating your responses,
   and process supervision.

## Try the example

Requirements: Go, [uv](https://docs.astral.sh/uv/), and `tofu` or `terraform` (on PATH or in `.tools/bin`).

```bash
make gen          # Go + Python stubs from the .proto
make test         # Go and Python unit tests
make e2e          # create / update / nested / drift / replace / import / destroy, both examples, tofu + terraform
make chaos        # SIGKILL the shim mid-plan; checks the Python process dies too
```

There are two implementations of the same `hello` provider, and both pass the same scenario:
[`examples/hello-python-sdk`](examples/hello-python-sdk/provider.py) uses the SDK, and
[`examples/hello-python`](examples/hello-python/provider.py) uses raw `protoc` stubs, the path any language can take.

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
| `sdk/python` | Python SDK (`polybridge` package): models from type hints, lifecycle methods, gRPC server |
| `examples/hello-python-sdk` | `hello_file` resource + data source with the SDK |
| `examples/hello-python` | The same provider with raw `protoc` stubs, no SDK |
| `scripts/` | End-to-end and orphan tests |
| `.docs/` | Product, requirements, design, alternatives, **report** |
