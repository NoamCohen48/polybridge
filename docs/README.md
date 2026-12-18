# PolyBridge documentation

PolyBridge lets you write Terraform and OpenTofu providers in any language. A provider is ordinary code, such as a
Python package. Users install it with the `polybridge` CLI and choose a command such as `uvx` or their own Python.
Terraform sees a normal typed provider.

> **Status: unpublished Linux preview.** [Preview artifacts](preview.md) can be built from source and handed
> to users as a CLI archive and Python packages. APIs may still change.

## Start here

| If you want to… | Read |
|---|---|
| Try the packaged SDK and example on Linux | [Preview](preview.md) |
| Build and use a provider in ten minutes | [Getting started](getting-started.md) |
| Use a provider someone else wrote | [Using providers](using-providers.md) |
| Write, test and publish a provider in Python | [Writing a provider](writing-providers.md) |
| Look up an SDK feature (validators, defaults, plan hook, timeouts…) | [Python SDK reference](python-sdk.md) |
| Look up a CLI command or flag | [CLI reference](cli.md) |
| Look up `polybridge.yaml` or `polybridge.providers.yaml` | [Configuration files](files.md) |
| Write a provider in a language without an SDK | [Other languages](other-languages.md) |
| Understand what happens at run time, or fix a problem | [How it works and troubleshooting](how-it-works.md) |

## The idea in one picture

```
author                         user
──────                         ────
writes provider code    ──▶    polybridge add hello -- uvx hello-provider==0.1.0
publishes it (e.g. PyPI)       terraform init / plan / apply

                               Terraform ──▶ terraform-provider-hello (the polybridge shim)
                                                 └─▶ uvx hello-provider==0.1.0 (your code), over gRPC
```

Provider authors ship their own packages. On Linux, PolyBridge installs a launcher under the provider’s name
and stores the command in the PolyBridge config directory.
