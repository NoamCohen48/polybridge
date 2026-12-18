---
title: CLI reference
description: Every polybridge command and flag.
---

```
polybridge add [NAME] [flags] -- COMMAND [ARGS...]
polybridge add --from polybridge.yaml [flags]
polybridge list                    (alias: ls)
polybridge remove NAME [--version V] (alias: rm)
polybridge sync [--file polybridge.providers.yaml]
polybridge init [--engine terraform|tofu] [-- INIT_ARGS...]
polybridge version
```

Flags may go before or after `NAME`. Everything after `--` is the command, passed as is (no shell). Use
`sh -c '…'` if you need one.

## `polybridge add`

Installs a provider for Terraform and OpenTofu.

```bash
polybridge add -- uvx hello-provider==0.3.0                   # name and version from the provider
polybridge add hello --version 0.3.0 -- python3 -m hello_provider
polybridge add hello --cwd ~/src/hello-provider -- uv run hello-provider
polybridge add --from ~/src/hello-provider/polybridge.yaml
```

What it does:

1. Starts the command and asks the provider for its schema, name and version. This catches a wrong command now
   instead of during a plan. It waits up to 5 minutes, enough for a first `uvx` download.
2. Fails if the provider reports a different name than `NAME`, or a different version than `--version`.
3. Writes the launcher Terraform will run into the plugin directory, and the command into polybridge's config
   directory (see [Where things go](../using-providers/#where-things-go)). Running `add` again for the same name
   and version replaces the earlier install.
4. Prints the `required_providers` entry to use, plus a warning if `polybridge` isn't on your `PATH` or your CLI
   configuration hides the plugin directory.

| Flag | Meaning |
|---|---|
| `NAME` | Provider name (`hello` → `hello_*` resources). Default: what the provider reports |
| `--version V` | Version to install as. Default: what the provider reports |
| `--cwd DIR` | Directory the provider runs in. Default: Terraform's working directory |
| `--env KEY=VALUE` | Environment variable for the provider; repeatable. Terraform's own environment is passed on too |
| `--start-timeout D` | How long the shim waits for the provider to start in each Terraform run (default `30s`) |
| `--from FILE` | Take the command, `cwd`, `env`, name and version from a [`polybridge.yaml`](../configuration/#polybridgeyaml). Other flags override it |
| `--no-check` | Don't start the provider. Needs `NAME` and `--version` |
| `--copy` | Copy the `polybridge` binary instead of writing a launcher script. Default on Windows. A copy doesn't follow polybridge upgrades, and its hash in the lock file changes with every polybridge build |
| `--plugin-dir DIR` | Install somewhere else (default `$POLYBRIDGE_PLUGIN_DIR`, else `~/.terraform.d/plugins`) |
| `--host H`, `--namespace N` | The source address, `H/N/NAME`. Default `polybridge.local/polybridge` |

## `polybridge list`

```
SOURCE                             VERSION  COMMAND
polybridge.local/polybridge/hello  0.3.0    uvx hello-provider==0.3.0
polybridge.local/polybridge/mydev  0.1.0    uv run hello-provider  (in /home/you/src/hello-provider)
```

An entry marked `[no shim in …]` has a command but no launcher in the plugin directory, for example after you
deleted `~/.terraform.d`. Run `add` again.

Takes `--plugin-dir`, `--host` and `--namespace` as `add` does.

## `polybridge remove`

```bash
polybridge remove hello --version 0.3.0   # one version
polybridge remove hello                   # every version
```

This removes the launcher and the command. It refuses to delete a plugin directory holding anything it didn't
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
| `POLYBRIDGE_CONFIG_DIR` | CLI, shim | Where commands are kept (default `$XDG_CONFIG_HOME/polybridge`, usually `~/.config/polybridge`) |
| `POLYBRIDGE_BIN` | launcher | The `polybridge` to run, when it isn't on `PATH` |
| `POLYBRIDGE_MANIFEST` | shim | Use this `polybridge.yaml` for every provider (debugging) |
| `TF_CLI_CONFIG_FILE` | CLI | Checked for a `provider_installation` block that hides the plugin directory |

The shim also sets variables for the provider process. See [Writing a provider](../writing-providers/#the-contract).
