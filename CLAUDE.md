# PolyBridge

Write Terraform/OpenTofu providers in any language: a generic Go shim (`cmd/`, `internal/`) talks gRPC
(`protocol/polybridge/v1/provider.proto`) to the provider implementation, which runs as a child process.

## Working rules

- **Not in production. Breaking changes are fine.** Change the protocol, shim or SDK APIs freely whenever it
  improves the design. Don't keep backward compatibility, deprecation shims or migration paths. Ignore
  `buf breaking`.
- **`.docs/` is context, not a strict plan.** The product, requirements, design and report docs describe intent
  and past decisions. They are not rules to follow to the letter. Deviate from them when a better approach shows
  up, and update the docs (`.docs/report.md` especially) so they reflect what was actually built and why.
- **Python: uv and ruff.** Use `uv` for environments, dependencies, running and building (`uv run`, `uv add`,
  `uv sync`, `uv_build` backend), and `ruff` for linting and formatting. No pip, venv, poetry, black or flake8.
- **Never write outside the repo.** No changes to the user's `~/.terraform.d`, `~/.terraformrc`, XDG dirs or other
  global files. Tests and scripts sandbox `HOME` (as `scripts/e2e.sh` does) or use `--plugin-dir`; anything that
  must hit real global paths runs in Docker.

## Layout

- `site/`: the docs site (Astro + Starlight), deployed to GitHub Pages. User docs live in
  `site/src/content/docs/docs/`; there is no separate `docs/` folder. `make site` builds it.
- `internal/adapter`: runtime adapters (`exec`, `uv`, `docker`): how the shim runs a provider. See
  `.docs/adapters.md`.
- `sdk/python`: the Python SDK. `examples/hello-python-sdk` uses it; `examples/hello-python` is the same provider on
  raw stubs. Both must keep passing the same `scripts/e2e.sh` scenario.

## Commands

- `make gen`: regenerate Go and Python stubs from the `.proto` (needs `buf`, `protoc-gen-go`, `protoc-gen-go-grpc`, `uv`)
- `make lint test`: buf lint, go vet, gofmt, ruff; Go unit tests and SDK pytest
- `make e2e`: `polybridge sync` + `init`, then the full lifecycle for every example against real OpenTofu and Terraform
  (binaries in `.tools/bin` or on PATH), with `HOME` sandboxed in `.build/`.
  One example: `scripts/e2e.sh tofu hello-python-sdk`
- `make chaos`: SIGKILL the shim mid-plan and check the child process tree dies. Run e2e for the same
  engine first. OpenTofu is the default and `CHAOS_ENGINE=terraform` selects Terraform.
- `make e2e-docker chaos-docker`: the same scenario and kill test with the SDK example in a container (docker
  adapter, `examples/hello-python-sdk/Dockerfile`). Needs a native Docker Engine.
