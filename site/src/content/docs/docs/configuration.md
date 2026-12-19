---
title: Configuration files
description: Reference for polybridge.yaml and polybridge.providers.yaml.
---

## `polybridge.yaml`

Describes how to run one provider. You meet it in three places:

- **Written by `polybridge add`** under `~/.config/polybridge/providers/<host>/<namespace>/<name>/<version>.yaml`.
  It's yours to read; to change it, run `add` again.
- **In a provider's repository**, so its author and contributors can install a checkout with
  `polybridge add --from polybridge.yaml`. See [`examples/hello-python-sdk`](https://github.com/NoamCohen48/polybridge/blob/main/examples/hello-python-sdk/polybridge.yaml).
- **Next to a provider binary**, or named by `$POLYBRIDGE_MANIFEST`, which the shim reads before the store. This is
  for development and debugging.

```yaml
apiVersion: polybridge.dev/v1alpha1      # optional
provider:
  name: hello                            # the provider name (hello_* resources)
  version: 0.1.0                         # checked against what the provider reports
  source: polybridge.local/polybridge/hello   # optional; written by add
runtime:
  adapter: uv                            # exec, uv or docker
  params:                                # the adapter's flags; a value is a string or a list
    project: .                           # relative to this file
    script: provider.py
  cwd: .                                 # relative to this file; empty: Terraform's working directory
  env:
    set:
      PYTHONUNBUFFERED: "1"
  startTimeout: 60s                      # wait for the provider to start (default 30s)
```

| Field | Required | Meaning |
|---|---|---|
| `provider.name` | no | Provider name. Default: `add`'s `NAME`, else what the provider reports |
| `provider.version` | no | When set, the shim refuses to run a provider that reports a different version |
| `runtime.adapter` | yes | How the provider runs: `exec`, `uv` or `docker` (see [Adapters](../cli/#adapters)) |
| `runtime.params` | depends | The adapter's arguments, named like its `add` flags: `command` for `exec`; `project`, `script` for `uv`; `image`, `mount`, `pass-env`, `arg`, `args` for `docker`. Relative paths resolve against the file's directory |
| `runtime.cwd` | no | Working directory. Relative paths resolve against the file's directory. `add --from` stores it as an absolute path |
| `runtime.env.set` | no | Extra environment variables, on top of Terraform's environment. With `docker`, only these and `pass-env` reach the container |
| `runtime.startTimeout` | no | Go duration (`30s`, `2m`). Counts until the provider answers its first call |

Unknown fields are errors, so a typo doesn't silently do nothing.

## `polybridge.providers.yaml`

The providers a project uses, checked in next to its Terraform code and installed with `polybridge sync`.

```yaml
providers:
  hello:                                    # the provider name
    adapter: exec
    params:
      command: ["uvx", "hello-provider==0.3.0"]
  github:
    version: 1.2.0                          # optional when the provider reports its version
    adapter: docker
    params:
      image: ghcr.io/me/gh-provider:1.2.0
      pass-env: GITHUB_TOKEN
    env:
      GH_PROVIDER_LOG: info
    startTimeout: 2m
  mine:
    from: ../my-provider/polybridge.yaml    # runtime, cwd and env from a provider's own manifest
  tools:
    adapter: uv
    params:
      project: ./providers/tools            # relative to this file
      script: tools-provider
```

| Field | Meaning |
|---|---|
| `adapter`, `params` | As in `polybridge.yaml`'s `runtime`. Either `adapter` or `from` |
| `from` | Path to a `polybridge.yaml`, relative to this file. Its provider name must match the key |
| `version` | Install as this version. Default: what the provider reports |
| `cwd` | Working directory, relative to this file. Default: Terraform's working directory |
| `env` | Extra environment variables (a plain map, unlike `polybridge.yaml`'s `env.set`) |
| `startTimeout` | As in `polybridge.yaml` |
