# Linux preview

The preview includes the PolyBridge CLI, the Python SDK and the `hello` example provider.
Consumers need the artifacts, Python 3.11 or newer, uv and Terraform or OpenTofu.

## Build the artifacts

From the PolyBridge checkout, run `make preview`. The output in `.build/preview/0.1.0/` includes:

- `polybridge_0.1.0_linux_amd64.tar.gz` on Linux x86-64, with the CLI for that platform.
- `polybridge-0.1.0-py3-none-any.whl` and its source distribution.
- `hello_provider_sdk-0.1.0-py3-none-any.whl` and its source distribution.

Share the archive and both wheels with the consumer. The SDK wheel can also be installed into a provider
author's environment, for example with `uv add /path/to/polybridge-0.1.0-py3-none-any.whl` for local development.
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
See [Using providers](using-providers.md#where-things-go) for paths and overrides.
