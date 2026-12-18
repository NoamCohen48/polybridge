---
title: Install
description: Download the polybridge CLI and the Python packages, then run the example provider on Terraform or OpenTofu.
---

The preview includes the PolyBridge CLI, the Python SDK and the `hello` example provider.
Consumers need the artifacts, Python 3.11 or newer, uv and Terraform or OpenTofu.

## Get the artifacts

Download them from [GitHub Releases](https://github.com/NoamCohen48/polybridge/releases). Each release has:

- `polybridge_<version>_linux_amd64.tar.gz` and `polybridge_<version>_linux_arm64.tar.gz`, with the CLI.
- `polybridge-<version>-py3-none-any.whl` (the Python SDK) and its source distribution.
- `hello_provider_sdk-<version>-py3-none-any.whl` (the example provider) and its source distribution.
- `SHA256SUMS`. Check downloads with `sha256sum --check --ignore-missing SHA256SUMS`.

To build the same files from a checkout, run `make preview`. They land in `.build/preview/0.1.0/`.

The SDK wheel can also be installed into a provider author's environment, for example with `uv add /path/to/polybridge-0.1.0-py3-none-any.whl` for local development.
The wheels still use Python package dependencies such as gRPC and Protobuf from your package index.

## Install and run the example

Set `ARTIFACTS` to the absolute directory containing the archive and wheels. Use an archive that matches
your machine. This example uses Linux x86-64.

```bash
mkdir -p "$PWD/bin"
tar -xzf "$ARTIFACTS/polybridge_0.1.0_linux_amd64.tar.gz" -C "$PWD/bin"
export PATH="$PWD/bin:$PATH"
uv tool install --python '>=3.11' --with "$ARTIFACTS/polybridge-0.1.0-py3-none-any.whl" \
  "$ARTIFACTS/hello_provider_sdk-0.1.0-py3-none-any.whl"
```

Put the uv tool directory on `PATH` if needed. Find the directory with `uv tool dir --bin`.

Create `polybridge.providers.yaml`:

```yaml
providers:
  hello:
    version: 0.1.0
    command: ["hello-provider"]
```

Create `main.tf` in the same directory:

```hcl
terraform {
  required_providers {
    hello = {
      source  = "polybridge.local/polybridge/hello"
      version = "0.1.0"
    }
  }
}

resource "hello_file" "greeting" {
  path    = "greeting.txt"
  content = "Hello from the PolyBridge preview!\n"
}
```

```bash
polybridge init
terraform apply
cat greeting.txt
terraform destroy
```

With OpenTofu, use `polybridge init --engine tofu`, `tofu apply` and `tofu destroy`.
The launchers and runtime settings go into your usual local PolyBridge locations.
See [Using providers](../using-providers/#where-things-go) for paths and overrides.

## Cutting a release

1. Set the same version in `sdk/python/pyproject.toml` and `examples/hello-python-sdk/pyproject.toml`.
2. Commit, then tag and push: `git tag v0.1.0 && git push origin v0.1.0`.

[The release workflow](https://github.com/NoamCohen48/polybridge/blob/main/.github/workflows/release.yml) reruns the full CI suite, fails if the tag doesn't
match the package versions, builds the artifacts and publishes a GitHub Release. Versions starting with `0.`
or with a suffix such as `-rc1` are marked as pre-releases.
