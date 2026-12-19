# PolyBridge

[![CI](https://github.com/NoamCohen48/polybridge/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/NoamCohen48/polybridge/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

**Write Terraform / OpenTofu providers in any language.**

PolyBridge is a generic Go provider (the *shim*) that starts your code as a child process and talks to it over a
small gRPC protocol, [`protocol/polybridge/v1/provider.proto`](protocol/polybridge/v1/provider.proto). Your code
declares real, typed resources from `GetSchema`, so users write `hello_file`, not an untyped blob. Any language
with gRPC support works from the `protoc`-generated stubs.

> Status: **early, not in production.** The shim, the protocol (nested attributes, validators, defaults, a plan hook, private state, timeouts),
> a Python SDK and the `polybridge` CLI (local installs) work end to end on OpenTofu and Terraform. Plan and design: [`.docs/report.md`](.docs/report.md).

## Python in one screen

```python
from polybridge import NotFound, Provider, Resource, attr

app = Provider("hello", version="0.1.0")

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

## Installing a provider

The author publishes the code (e.g. to PyPI). The user decides how to run it and installs it with the
`polybridge` CLI:

```console
$ polybridge add hello exec -- uvx hello-provider==0.1.0
Starting `exec -- uvx hello-provider==0.1.0` to check it... ok (hello 0.1.0: 1 resource, 1 data source)

Installed polybridge.local/polybridge/hello 0.1.0
  shim:    ~/.terraform.d/plugins/polybridge.local/polybridge/hello/0.1.0/linux_amd64/terraform-provider-hello_v0.1.0
  runtime: exec -- uvx hello-provider==0.1.0
  saved:   ~/.config/polybridge/providers/polybridge.local/polybridge/hello/0.1.0.yaml

Use it with:
  terraform {
    required_providers {
      hello = { source = "polybridge.local/polybridge/hello", version = "0.1.0" }
    }
  }
```

The user picks an adapter: `exec` runs any command (`python3 -m hello_provider`, a virtualenv's Python, a binary),
`uv` runs a Python project's script, and `docker` runs an image
(`polybridge add hello docker ghcr.io/me/hello:0.1.0`, native Docker Engine on Linux). `terraform init` and `tofu init` find the provider in
their default local plugin directory.

- `add` starts the provider once, so a broken command fails now and not in the middle of a plan. It reads the
  name and version from the provider, or takes them as `NAME` and `--version`.
- At every start the shim compares the version the provider reports with the installed one and refuses to run
  on a mismatch. A `python3 -m hello_provider` that picks up 0.2.0 when Terraform locked 0.1.0 fails loudly.
- `polybridge list`, `polybridge remove hello [--version V]`.
- Teams check in a `polybridge.providers.yaml` and run `polybridge init` locally and in CI (use `--engine tofu` for OpenTofu):

  ```yaml
  providers:
    hello:
      adapter: exec
      params: {command: ["uvx", "hello-provider==0.1.0"]}
    mydev:
      from: ../my-provider/polybridge.yaml   # an author's checkout, run with its own manifest
  ```

The `polybridge` binary is both the CLI and the shim. `add` writes a tiny launcher into the plugin directory as
`terraform-provider-hello_v0.1.0` (`exec polybridge shim "$0" "$@"`, so `polybridge` must be on `PATH`) and keeps the
runtime in `~/.config/polybridge`. The launcher is identical for every install, so Terraform's lock file hash
doesn't change when the runtime, the machine, the platform or polybridge itself changes. `--plugin-dir` (or
`$POLYBRIDGE_PLUGIN_DIR`) installs elsewhere. If your CLI config has its own `provider_installation` block, which
turns the local plugin directory off, `add` prints the `filesystem_mirror` block to add.

Download the CLI and Python artifacts from [GitHub Releases](https://github.com/NoamCohen48/polybridge/releases), or
install the CLI with `go install github.com/NoamCohen48/polybridge/cmd/polybridge@latest`. See [Install](https://noamcohen48.github.io/polybridge/docs/install/).
Full documentation: **[noamcohen48.github.io/polybridge](https://noamcohen48.github.io/polybridge/)** (source in [`site/`](site/)).

## How it works

```
Terraform/OpenTofu ──tfplugin6──▶ shim (Go, terraform-provider-<name>) ──polybridge.v1 gRPC, unix socket──▶ your code
```

1. Terraform starts `terraform-provider-<name>`, the launcher, which runs `polybridge shim`.
2. The shim reads the provider's manifest (from `~/.config/polybridge`, next to the binary, or `$POLYBRIDGE_MANIFEST`) and starts
   the command its runtime adapter (`exec`, `uv`, `docker`; see [`.docs/adapters.md`](.docs/adapters.md)) builds, with `POLYBRIDGE_ADDR=unix:///…/s.sock`, in Terraform's working directory unless the manifest
   sets `cwd`.
3. Your code serves `ProviderService` on that address. The shim calls `GetSchema`, checks the provider's name and
   version against the manifest, builds the Terraform schema at runtime, and forwards every operation. Values travel as JSON.
4. The shim does the Terraform-specific work: planning (computed values, `requires_replace`,
   `use_state_for_unknown`, plus an optional plan hook into your code), declarative validators, config rules and defaults, value conversion, validating your responses,
   and process supervision.

## Try the example

Requirements: Go, [uv](https://docs.astral.sh/uv/), npm (for the TypeScript example), and `tofu` or `terraform` (on PATH or in `.tools/bin`).

```bash
make gen          # Go + Python stubs from the .proto
make test         # Go and Python unit tests
make e2e          # polybridge init, then create / update / nested / drift / replace / import / destroy for both
                  # Python examples, a state upgrade, and the TypeScript data source, on tofu + terraform.
                  # HOME is sandboxed in .build/: your ~/.terraform.d is untouched. ENGINES=terraform picks one
make chaos        # SIGKILL the shim mid-plan; checks the Python process dies too
```

CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) runs the same targets as separate jobs: the Go shim
(`lint-go test-go fuzz`), the Python SDK (`lint-python test-python`), and one end-to-end job per engine
(`e2e chaos`) against real Terraform and OpenTofu binaries.

There are two implementations of the same `hello` provider, and both pass the same scenario:
[`examples/hello-python-sdk`](examples/hello-python-sdk/src/hello_provider_sdk/__init__.py) uses the SDK, and
[`examples/hello-python`](examples/hello-python/provider.py) uses raw `protoc` stubs. The
[tiny TypeScript example](examples/hello-typescript/README.md) implements a data source directly against the
same protobuf service.

## Layout

| Path | What |
|---|---|
| `protocol/polybridge/v1/provider.proto` | The protocol. The only contract between shim and provider |
| `cmd/polybridge` | The one binary: the CLI, or the shim when started as `terraform-provider-<name>` |
| `internal/cli` | `polybridge add / list / remove / sync` |
| `internal/shim` | Shim entry point: manifest, then serve |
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

## License

PolyBridge is licensed under [Apache-2.0](LICENSE).
