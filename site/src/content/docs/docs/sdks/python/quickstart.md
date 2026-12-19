---
title: Python quickstart
sidebar:
  label: Quickstart
description: Write a Python provider with one resource, register it with polybridge, and apply it with Terraform.
---

You'll write a small provider with one resource, `hello_file`, install it, and apply it with Terraform or
OpenTofu.

**You need:** [uv](https://docs.astral.sh/uv/) and `terraform` or `tofu`.

## 1. Install the `polybridge` binary

Follow [Install](../../../install/) and check that `polybridge version` works.

The SDK isn't on PyPI yet, so you also need a checkout for step 2:

```bash
git clone https://github.com/NoamCohen48/polybridge.git
```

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
$ polybridge add uv ../hello-provider --script hello-provider
Starting `uv /home/you/hello-provider --script hello-provider` to check it... ok (hello 0.1.0: 1 resource, 0 data sources)

Installed polybridge.local/polybridge/hello 0.1.0
  shim:    ~/.terraform.d/plugins/polybridge.local/polybridge/hello/0.1.0/linux_amd64/terraform-provider-hello_v0.1.0
  runtime: uv /home/you/hello-provider --script hello-provider
  saved:   ~/.config/polybridge/providers/polybridge.local/polybridge/hello/0.1.0.yaml

Use it with:
  terraform {
    required_providers {
      hello = { source = "polybridge.local/polybridge/hello", version = "0.1.0" }
    }
  }
```

The `uv` adapter runs the `hello-provider` script of your project with `uv run`. `add` stored the project as an
absolute path, set up its environment with `uv sync`, then started your provider once to check it and read its
name (`hello`) and version (`0.1.0`, from `pyproject.toml`).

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
...
Warning: Incomplete lock file information for providers
...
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

`init` warns that the lock file only has checksums for your platform. You can ignore that: the launcher is the
same file on every platform, so the checksum matches everywhere.

Now try the rest of the lifecycle:

- Edit `content` and apply: an in-place update.
- Edit `greeting.txt` by hand and plan: Terraform shows the drift.
- Change `path`: Terraform plans a replacement.
- `terraform destroy`.

The provider runs in Terraform's working directory, so `greeting.txt` lands next to `main.tf`.

## 5. Change the code

`uv run` always runs your current code, so there's nothing to reinstall. Edit `src/hello_provider/__init__.py`
and run `terraform plan` again. Run the `add` line again only after bumping `version` in `pyproject.toml`. See the
[guide](../guide/#the-development-loop).

## Next

- [Guide](../guide/): project layout, testing, publishing to PyPI.
- [Reference](../reference/): validators, defaults, nested attributes, data sources, the plan hook,
  timeouts, private state.
- [Using providers](../../../using-providers/): teams, CI, pinning versions.
