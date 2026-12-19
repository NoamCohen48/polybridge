---
title: Using providers
description: Install a provider someone else wrote, choose how it runs, and set it up for a team or CI.
---

This page is for people who use a PolyBridge provider in their Terraform or OpenTofu configuration. You don't
need to know the language it's written in. You do pick how it runs on your machine.

## One-time setup

[Install](../install/) the `polybridge` binary on every machine that runs Terraform, including CI. Terraform runs
every PolyBridge provider through it.

## Install a provider

The provider's documentation tells you its package or image. You choose how to run it, with an
[adapter](../cli/#adapters):

```bash
polybridge add hello exec -- uvx hello-provider==0.3.0           # uv downloads and caches it
polybridge add hello exec -- pipx run --spec hello-provider==0.3.0 hello-provider
polybridge add hello exec -- python3 -m hello_provider           # a Python where you installed it yourself
polybridge add hello exec -- /opt/venvs/hello/bin/hello-provider # a dedicated virtualenv
polybridge add hello docker ghcr.io/me/hello-provider:0.3.0      # a container image
```

`add` starts the provider once to check it works and to read the provider's name and version. Then it installs
the provider for Terraform. After that, `terraform init` finds it like any other provider:

```hcl
terraform {
  required_providers {
    hello = { source = "polybridge.local/polybridge/hello", version = "0.3.0" }
  }
}

provider "hello" {
  # the provider's own settings, if it has any
}
```

:::note[Containers]
The `docker` adapter needs a native Docker Engine on Linux; Docker Desktop and macOS aren't supported yet.
A container sees only what you give it: mount the files it reads with `--mount ./data:/data`, and pass variables
with `--env KEY=VALUE` or `--pass-env NAME`. See [the docker adapter](../cli/#adapters).
:::

### Versions

The version in `required_providers` is the version you installed. The shim also checks it every time it starts the
provider: if the runtime runs different code (say `python3 -m hello_provider` now finds 0.2.0 installed), the plan
stops with:

```
version mismatch: Terraform is using hello 0.3.0, but `python3 -m hello_provider` started hello 0.2.0.
```

So **pin the version** in the command (`uvx hello-provider==0.3.0`) or the image tag where your tool allows it.

Several versions can be installed side by side. Each configuration picks one with `version = "..."`:

```bash
polybridge add hello exec -- uvx hello-provider==0.4.0
polybridge list
```

```
SOURCE                             VERSION  RUNTIME
polybridge.local/polybridge/hello  0.3.0    exec -- uvx hello-provider==0.3.0
polybridge.local/polybridge/hello  0.4.0    exec -- uvx hello-provider==0.4.0
```

To upgrade a configuration, install the new version, change `version` in `required_providers`, and run
`terraform init -upgrade`.

### Changing how a provider runs

Run `add` again for the same version with a different adapter or command. Terraform doesn't notice: no `init` is needed and
the lock file stays valid. Only the version matters to Terraform.

### Removing

```bash
polybridge remove hello --version 0.3.0   # one version
polybridge remove hello                   # all versions
```

## Teams and CI

Check in a `polybridge.providers.yaml` next to your Terraform code:

```yaml
providers:
  hello:
    adapter: exec
    params:
      command: ["uvx", "hello-provider==0.3.0"]
  github:
    version: 1.2.0
    adapter: docker
    params:
      image: ghcr.io/me/gh-provider:1.2.0
      pass-env: [GITHUB_TOKEN]
    env:
      GH_PROVIDER_LOG: info
```

Everyone, including CI, runs `polybridge init` to set up the project:

```bash
polybridge init              # installs the listed providers, then runs terraform init
polybridge init --engine tofu
```

Use `polybridge sync` when you only need to register the providers. In CI, put the engine, PolyBridge and
any tools the adapters need (`uv`, `docker`, the commands you named) on `PATH`, then run:

```bash
polybridge init -- -input=false
terraform plan -input=false
```

**Lock files.** Commit `.terraform.lock.hcl` as usual. The file `add` puts in Terraform's plugin directory is the
same on every machine, platform and polybridge version, so the recorded hash matches everywhere. `init` warns that
the lock file only has checksums for your platform; you can ignore that, and don't need
`terraform providers lock`.

**Settings for one machine.** Someone who needs another runtime (no `uv` on their machine, a corporate Python…)
runs their own `polybridge add hello exec --version 0.3.0 -- …` after `init`. Run the override again if you re-run
`init` or `sync`, since those commands reinstall the project’s defaults.

## Where things go

| What | Where | Override |
|---|---|---|
| The launcher Terraform runs | `~/.terraform.d/plugins/polybridge.local/polybridge/<name>/<version>/<os>_<arch>/` | `--plugin-dir`, `$POLYBRIDGE_PLUGIN_DIR` |
| The runtime and its settings | `~/.config/polybridge/providers/polybridge.local/polybridge/<name>/<version>.yaml` | `$POLYBRIDGE_CONFIG_DIR` |

The config directory follows your platform's convention (`$XDG_CONFIG_HOME/polybridge` on Linux). `~/.terraform.d/plugins` is a
directory both Terraform and OpenTofu search on their own.

**If your CLI configuration (`~/.terraformrc`, `~/.tofurc` or `$TF_CLI_CONFIG_FILE`) has a
`provider_installation` block,** Terraform stops searching that directory. `add` notices and prints what to add.
Together, the blocks look like this:

```hcl
provider_installation {
  filesystem_mirror {
    path    = "/home/you/.terraform.d/plugins"
    include = ["polybridge.local/*/*"]
  }
  direct {
    exclude = ["polybridge.local/*/*"]
  }
}
```

## The provider's working directory

The provider runs in Terraform's working directory (where you run `terraform`), so relative paths in your
configuration mean what you'd expect. `--cwd DIR` runs it somewhere else, and then relative paths resolve
against `DIR` instead. To run a provider from a source checkout, prefer a command that names the checkout, such
as `uv run --project /path/to/checkout hello-provider`.

## Problems?

See [Troubleshooting](../troubleshooting/).
