---
title: Writing a provider
description: Structure, test, version and publish a provider written with the Python SDK.
---

This guide covers a provider's whole life: project setup, the development loop, testing, and publishing. For
every SDK feature, see the [Python SDK reference](../python-sdk/).

## Project layout

A provider is an ordinary Python package with a command that starts it:

```
hello-provider/
├── pyproject.toml
├── README.md                  tell users how to install it (see "Publishing")
├── src/hello_provider/
│   ├── __init__.py            app = Provider(...), resources, def main()
│   └── __main__.py            optional: `python -m hello_provider`
└── tests/
```

```toml
[project]
name = "hello-provider"
version = "0.1.0"                     # this is the provider's version in Terraform
requires-python = ">=3.11"
dependencies = ["polybridge"]

[project.scripts]
hello-provider = "hello_provider:main"

[build-system]
requires = ["uv_build>=0.13,<0.14"]
build-backend = "uv_build"
```

```python
# src/hello_provider/__init__.py
from polybridge import Provider

app = Provider("hello")   # "hello" makes resources hello_*; the version comes from pyproject.toml

# ... resources and data sources ...

def main():
    app.serve()
```

```python
# src/hello_provider/__main__.py
from hello_provider import main

main()
```

`uv init --package hello-provider` creates most of this.

> **The SDK isn't on PyPI yet.** Until it is, depend on it from a checkout:
> `uv add --editable /path/to/polybridge/sdk/python`, or in `pyproject.toml`:
>
> ```toml
> [tool.uv.sources]
> polybridge = { path = "/path/to/polybridge/sdk/python" }
> ```

### The version

`Provider("hello")` reports the version of the installed package that contains it, which is the `version` in
`pyproject.toml`. That's what `polybridge add` installs it as, and the shim checks it every time it starts the
provider. Keep `pyproject.toml` the only place you write it. Pass `Provider("hello", version="…")` only for a
provider that isn't a package, such as a single `provider.py` script. A script with neither reports no version
and isn't checked.

## The development loop

Install your checkout once, using `uv run` so the provider always runs your current code:

```bash
cd hello-provider
polybridge add hello --cwd . -- uv run hello-provider
```

In a Terraform directory, use `source = "polybridge.local/polybridge/hello"` with your current version. Then edit,
and run `terraform plan`/`apply`. Every Terraform command starts the provider fresh, so there's nothing to rebuild
or reinstall. The exceptions:

- **When you bump `version`,** run the `add` line again. Until you do, the version check stops plans with a
  message saying so. Then update `required_providers` and run `terraform init -upgrade`.
- **When you change the schema** (attributes, types), Terraform picks it up on the next command. Existing state
  must still fit the new schema.

**Logging.** Anything the provider prints to stdout or stderr ends up in Terraform's log:

```bash
TF_LOG=DEBUG terraform plan 2>&1 | grep 'polybridge child'
```

Errors meant for users go through `raise ProviderError(...)` or `ctx.error(...)`/`ctx.warn(...)`, which
Terraform shows next to the attribute concerned.

**See the schema** that Terraform will get:

```bash
uv run hello-provider --schema
```

## Testing

### Unit tests: call your methods

Resources are plain classes, so test them like any other code:

```python
from polybridge import Context, Unknown
from hello_provider import File


def test_create_writes_the_file(tmp_path):
    ctx = Context()
    ctx.root = tmp_path              # what configure() would have set
    f = File(path="a.txt", content="hi", id=Unknown)
    out = f.create(ctx)
    assert (tmp_path / "a.txt").read_text() == "hi"
    assert out.id == str(tmp_path / "a.txt")
```

`Context()` is a fresh context with empty `ctx.private`. Set on it whatever `configure` would have set (an API
client, say, `ctx.client = FakeClient()`) before you call the method.

### End to end: real Terraform, sandboxed

Run Terraform against the provider in a throwaway home directory, so the test never touches your real
`~/.terraform.d` or `~/.config`:

```bash
#!/usr/bin/env bash
set -euo pipefail
WORK="$(mktemp -d)"
UV_CACHE_DIR="$(uv cache dir)" UV_PYTHON_INSTALL_DIR="$(uv python dir)"
export UV_CACHE_DIR UV_PYTHON_INSTALL_DIR          # keep uv's real cache
export HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/home/.config" XDG_DATA_HOME="$WORK/home/.local/share"
export CHECKPOINT_DISABLE=1
unset TF_CLI_CONFIG_FILE

polybridge add hello --cwd "$PWD" -- uv run hello-provider
cp tests/tf/main.tf "$WORK/" && cd "$WORK"
terraform init
terraform apply -auto-approve
terraform plan -detailed-exitcode      # 0: no changes after apply
terraform destroy -auto-approve
```

The PolyBridge repo's [`scripts/e2e.sh`](https://github.com/NoamCohen48/polybridge/blob/main/scripts/e2e.sh) does this at length: updates, drift, replacement,
import, validation, timeouts, on both Terraform and OpenTofu.

## Publishing

```bash
uv build
uv publish          # to PyPI, or --publish-url for a private index
```

That's the whole release. You don't compile or upload anything for Terraform's registry. Tell users how to
install it, for example in your README:

````markdown
## Install

```bash
polybridge add hello -- uvx hello-provider==0.3.0
```

```hcl
terraform {
  required_providers {
    hello = { source = "polybridge.local/polybridge/hello", version = "0.3.0" }
  }
}
```
````

Release checklist:

- Bump `version` in `pyproject.toml`. That's the provider version users put in `required_providers`.
- Don't break existing state. Renaming or retyping an attribute breaks resources that users already have. Add
  new attributes as optional or computed instead.
- Mention changes that force replacement (new `requires_replace` attributes) in your changelog.

## Next

- [Python SDK reference](../python-sdk/)
- [How it works](../how-it-works/): what runs when, and where errors come from
