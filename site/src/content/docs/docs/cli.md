---
title: CLI reference
description: Every polybridge command and flag.
---

```
polybridge add [NAME] ADAPTER [ARGS...] [flags] [-- REST...]
polybridge add [NAME] --from polybridge.yaml [flags]
polybridge list                    (alias: ls)
polybridge remove NAME [--version V] (alias: rm)
polybridge sync [--file polybridge.providers.yaml]
polybridge init [--engine terraform|tofu] [-- INIT_ARGS...]
polybridge version
```

## `polybridge add`

Installs a provider for Terraform and OpenTofu. The adapter says how the provider runs:

```bash
polybridge add exec -- uvx hello-provider==0.3.0                  # name and version from the provider
polybridge add hello exec --version 0.3.0 -- python3 -m hello_provider
polybridge add hello uv ~/src/hello-provider --script hello-provider
polybridge add hello docker ghcr.io/me/hello:0.3.0 --mount ./data:/data
polybridge add --from ~/src/hello-provider/polybridge.yaml
```

The first words are the name (optional) and the adapter; flags come after them. Each adapter adds its own flags; run
`polybridge add NAME ADAPTER -h` to list them. Everything after `--` goes to the adapter as is (no shell).

### Adapters

| Adapter | Runs | Arguments and flags |
|---|---|---|
| `exec` | Any command: a binary, `uvx`, `node`, `python3 -m …` | The command after `--`. Use `sh -c '…'` if you need a shell |
| `uv` | A script of a Python project with `uv run --frozen` | `PROJECT` (the directory with `pyproject.toml`), `--script NAME` (a project script, or a `.py` file in the project) |
| `docker` | A container image with `docker run` | `IMAGE`; `--mount HOST:CONTAINER[:OPTS]`, `--pass-env NAME`, `--arg FLAG` (an extra `docker run` flag), all repeatable; arguments for the image after `--` |

Relative paths (the uv project, a docker mount's host side) are made absolute when you run `add`, so the
provider works from any directory.

**uv.** `add` runs `uv sync` first, so the environment is ready before the first plan. Each run uses
`uv run --frozen`, which never changes `uv.lock`.

**docker** needs a native Docker Engine on Linux (rootful or rootless). Docker Desktop and macOS aren't supported:
the shim and the provider share a Unix socket through a bind mount, and Docker Desktop's VM can't pass sockets
through. `add` pulls the image (or uses a local one). The container runs as your user, with
`--rm -i --init`, and is labelled `polybridge.owner=<shim pid>`. The shim removes it when Terraform is done, and
the next run removes any container left behind by a shim that was killed. Only the variables you name with
`--env` or `--pass-env` reach the container. A container start adds about a second to every Terraform command.

What `add` does:

1. Prepares the adapter (`uv sync`, `docker pull`).
2. Starts the provider and asks it for its schema, name and version. This catches a wrong setup now instead of
   during a plan. It waits up to 5 minutes, enough for a first `uvx` download.
3. Fails if the provider reports a different name than `NAME`, or a different version than `--version`.
4. Writes the launcher Terraform will run into the plugin directory, and the runtime into polybridge's config
   directory (see [Where things go](../using-providers/#where-things-go)). Running `add` again for the same name
   and version replaces the earlier install.
5. Prints the `required_providers` entry to use, plus a warning if `polybridge` isn't on your `PATH` or your CLI
   configuration hides the plugin directory.

| Flag | Meaning |
|---|---|
| `NAME` | Provider name (`hello` → `hello_*` resources). Default: what the provider reports |
| `--version V` | Version to install as. Default: what the provider reports |
| `--cwd DIR` | Directory the provider runs in. Default: Terraform's working directory |
| `--env KEY=VALUE` | Environment variable for the provider; repeatable. Terraform's own environment is passed on too (except into containers) |
| `--start-timeout D` | How long the shim waits for the provider to start in each Terraform run (default `30s`) |
| `--from FILE` | Take the runtime, `cwd`, `env`, name and version from a [`polybridge.yaml`](../configuration/#polybridgeyaml). Other flags override it |
| `--no-check` | Don't prepare or start the provider. Needs `NAME` and `--version` |
| `--copy` | Copy the `polybridge` binary instead of writing a launcher script. Default on Windows. A copy doesn't follow polybridge upgrades, and its hash in the lock file changes with every polybridge build |
| `--plugin-dir DIR` | Install somewhere else (default `$POLYBRIDGE_PLUGIN_DIR`, else `~/.terraform.d/plugins`) |
| `--host H`, `--namespace N` | The source address, `H/N/NAME`. Default `polybridge.local/polybridge` |

## `polybridge list`

```
SOURCE                             VERSION  RUNTIME
polybridge.local/polybridge/hello  0.3.0    exec -- uvx hello-provider==0.3.0
polybridge.local/polybridge/mydev  0.1.0    uv /home/you/src/hello-provider --script hello-provider
polybridge.local/polybridge/box    0.2.0    docker ghcr.io/me/box:0.2.0 --mount /srv/data:/data
```

The RUNTIME column is written the way `add` takes it. An entry marked `[no shim in …]` has a runtime but no launcher in the plugin directory, for example after you
deleted `~/.terraform.d`. Run `add` again.

Takes `--plugin-dir`, `--host` and `--namespace` as `add` does.

## `polybridge remove`

```bash
polybridge remove hello --version 0.3.0   # one version
polybridge remove hello                   # every version
```

This removes the launcher and the runtime. It refuses to delete a plugin directory holding anything it didn't
install. Configurations that still use the provider fail at `terraform init` until you install it again.

Takes `--plugin-dir`, `--host` and `--namespace` as `add` does. Pass the same values you installed with.

## `polybridge sync`

```bash
polybridge sync                          # reads ./polybridge.providers.yaml
polybridge sync --file infra/providers.yaml
```

Runs `add` for every provider in a [`polybridge.providers.yaml`](../configuration/#polybridgeprovidersyaml). It stops at
the first one that fails. It doesn't remove providers that aren't listed, because other projects on the machine
may use them. Takes `--no-check`, `--copy`, `--plugin-dir`, `--host` and `--namespace` as `add` does.

## `polybridge init`

```bash
polybridge init
polybridge init --engine tofu -- -input=false
polybridge init --file infra/providers.yaml
```

Runs `sync` and then `terraform init` in the current directory. Choose `--engine tofu` to run `tofu init`.
It accepts the same installation flags as `sync`. Arguments after `--` go to the engine's `init` command.
If provider setup fails, initialization stops before the engine runs.

## Environment variables

| Variable | Read by | Meaning |
|---|---|---|
| `POLYBRIDGE_PLUGIN_DIR` | CLI | Plugin directory to install into |
| `POLYBRIDGE_CONFIG_DIR` | CLI, shim | Where runtimes are kept (default `$XDG_CONFIG_HOME/polybridge`, usually `~/.config/polybridge`) |
| `POLYBRIDGE_BIN` | launcher | The `polybridge` to run, when it isn't on `PATH` |
| `POLYBRIDGE_MANIFEST` | shim | Use this `polybridge.yaml` for every provider (debugging) |
| `TF_CLI_CONFIG_FILE` | CLI | Checked for a `provider_installation` block that hides the plugin directory |

The shim also sets variables for the provider process. See [Writing a provider](../writing-providers/#the-contract).
