---
title: Python guide
sidebar:
  label: Guide
description: Lay out, develop, test and publish a provider written with the Python SDK.
---

How to set up a Python provider project and work on it day to day. For every SDK feature, see the
[reference](../reference/). For what applies to providers in any language, see
[Writing a provider](../../../writing-providers/).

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

:::note[The SDK isn't on PyPI yet]
Until it is, depend on it from a checkout: `uv add --editable /path/to/polybridge/sdk/python`, or in
`pyproject.toml`:

```toml
[tool.uv.sources]
polybridge = { path = "/path/to/polybridge/sdk/python" }
```
:::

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
polybridge add hello -- uv run --project "$PWD" hello-provider
```

Then edit and run `terraform plan` or `apply`; there's nothing to rebuild. After bumping `version` in
`pyproject.toml`, run the `add` line again (see
[the development loop](../../../writing-providers/#the-development-loop)).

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

### Unit tests

Resources are plain classes, so test them like any other code:

```python
from polybridge import Context, Unknown
from hello_provider import File


def test_create_writes_the_file(tmp_path, monkeypatch):
    monkeypatch.chdir(tmp_path)      # the provider runs in Terraform's working directory
    f = File(path="a.txt", content="hi", id=Unknown)
    out = f.create(Context())
    assert (tmp_path / "a.txt").read_text() == "hi"
    assert out.id == str(tmp_path / "a.txt")
```

`Context()` is a fresh context with empty `ctx.private`. Set on it whatever `configure` would have set (an API
client, say, `ctx.client = FakeClient()`) before you call the method.

### End to end

Run real Terraform in a sandboxed `HOME`, as shown in
[Testing end to end](../../../writing-providers/#testing-end-to-end).

## Publishing

```bash
uv build
uv publish          # to PyPI, or --publish-url for a private index
```

That's the whole release. See [Publishing](../../../writing-providers/#publishing) for what to tell users and
what to check before each release.

## Next

- [Reference](../reference/): every SDK feature.
- [How it works](../../../how-it-works/): what runs when, and where errors come from.
