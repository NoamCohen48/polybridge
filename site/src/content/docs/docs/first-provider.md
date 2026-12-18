---
title: Your first provider
description: Write a Python provider with one resource, register it with polybridge, and apply it with Terraform.
---

You'll write a small provider with one resource, `hello_file`, install it, and apply it with Terraform or
OpenTofu.

**You need:** [uv](https://docs.astral.sh/uv/), `terraform` or `tofu`, and Go 1.27+ if you install with `go install`.

## 1. Install the `polybridge` binary

Download the Linux archive for your machine from
[GitHub Releases](https://github.com/NoamCohen48/polybridge/releases) and put `polybridge` on your `PATH`, or
install it with Go:

```bash
go install github.com/NoamCohen48/polybridge/cmd/polybridge@latest   # lands in $(go env GOPATH)/bin
polybridge version
```

The SDK isn't on PyPI yet, so you also need a checkout for step 2:

```bash
git clone https://github.com/NoamCohen48/polybridge.git
```

This one binary is both the CLI and the shim that Terraform runs. Terraform finds it through `PATH`, so it must be
on the `PATH` Terraform sees, or set `POLYBRIDGE_BIN=/full/path/to/polybridge`.

## 2. Create the provider

```bash
uv init --package hello-provider
cd hello-provider
uv add --editable /path/to/polybridge/sdk/python   # the SDK isn't on PyPI yet
```

Replace `src/hello_provider/__init__.py` with:

```python
from pathlib import Path

from polybridge import NotFound, Provider, Resource, attr

app = Provider("hello")


@app.resource("file")
class File(Resource):
    """A local text file."""

    path: str = attr(requires_replace=True, description="Changing it replaces the file.")
    content: str
    id: str = attr(computed=True, use_state_for_unknown=True)

    def create(self, ctx):  # self is the planned resource
        Path(self.path).write_text(self.content)
        self.id = str(Path(self.path).resolve())
        return self

    def read(self, ctx):  # self is what's in state; return what's really there
        p = Path(self.id)
        if not p.is_file():
            raise NotFound()  # gone: Terraform plans to create it again
        self.content = p.read_text()
        return self

    def update(self, prior, ctx):
        return self.create(ctx)

    def delete(self, ctx):
        Path(self.id).unlink(missing_ok=True)


def main():
    app.serve()
```

`uv init --package` already added `[project.scripts] hello-provider = "hello_provider:main"` to `pyproject.toml`,
so the package has a `hello-provider` command.

## 3. Install it for Terraform

From a scratch directory for your Terraform configuration:

```console
$ mkdir ../tf && cd ../tf
$ polybridge add -- uvx --from ../hello-provider hello-provider
Starting `uvx --from ../hello-provider hello-provider` to check it... ok (hello 0.1.0: 1 resource, 0 data sources)

Installed polybridge.local/polybridge/hello 0.1.0
  shim:    ~/.terraform.d/plugins/polybridge.local/polybridge/hello/0.1.0/linux_amd64/terraform-provider-hello_v0.1.0
  command: ~/.config/polybridge/providers/polybridge.local/polybridge/hello/0.1.0.yaml

Use it with:
  terraform {
    required_providers {
      hello = { source = "polybridge.local/polybridge/hello", version = "0.1.0" }
    }
  }
```

`add` started your provider once to check it, and read its name (`hello`) and version (`0.1.0`, from
`pyproject.toml`) from it. The command is kept as you typed it and runs in Terraform's working directory, so
`../hello-provider` works from `tf/` but not from elsewhere. Use an absolute path (or `--cwd`) for a provider you
want to use from several configurations.

## 4. Use it

`main.tf`:

```hcl
terraform {
  required_providers {
    hello = { source = "polybridge.local/polybridge/hello", version = "0.1.0" }
  }
}

resource "hello_file" "greeting" {
  path    = "greeting.txt"
  content = "hello from python\n"
}
```

```console
$ terraform init
- Installing polybridge.local/polybridge/hello v0.1.0...
$ terraform apply
  + resource "hello_file" "greeting" {
      + content = <<-EOT
            hello from python
        EOT
      + id      = (known after apply)
      + path    = "greeting.txt"
    }
...
Apply complete! Resources: 1 added, 0 changed, 0 destroyed.
$ cat greeting.txt
hello from python
```

Now try the rest of the lifecycle:

- Edit `content` and apply: an in-place update.
- Edit `greeting.txt` by hand and plan: Terraform shows the drift.
- Change `path`: Terraform plans a replacement.
- `terraform destroy`.

The provider runs in Terraform's working directory, so `greeting.txt` lands next to `main.tf`.

## 5. Change the code

With `uvx --from <directory>`, uvx caches the build of your package, so pick up edits with
`uvx --reinstall …`, or install the provider from your checkout instead:

```bash
polybridge add hello --cwd ../hello-provider -- uv run hello-provider
```

`uv run` uses the project's own environment and always runs the current code. That's the usual setup while
developing. See [Writing a provider](../writing-providers/#the-development-loop).

## Next

- [Writing a provider](../writing-providers/): project layout, testing, publishing to PyPI.
- [Python SDK reference](../python-sdk/): validators, defaults, nested attributes, data sources, the plan hook,
  timeouts, private state.
- [Using providers](../using-providers/): teams, CI, pinning versions.
