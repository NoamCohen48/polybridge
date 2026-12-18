---
title: Python SDK reference
sidebar:
  label: Reference
description: Models, attributes, validators, defaults, plan hooks, timeouts, private state and state upgrades.
---

`pip`/`uv` package: `polybridge` (in [`sdk/python`](https://github.com/NoamCohen48/polybridge/tree/main/sdk/python)). Python 3.10+.

```python
from polybridge import (Context, DataSource, Model, NotFound, Provider, ProviderError,
                        Resource, Timeouts, Unknown, attr)
from polybridge import validators as v
```

## Provider

```python
app = Provider("hello", config=Config)   # name, optional configuration model, optional version=

@app.configure
def configure(config: Config, ctx):      # once per Terraform run, before any resource call
    ctx.client = Client(token=config.token)

@app.resource("file")                    # resource "hello_file"
class File(Resource): ...

@app.data_source("file")                 # data "hello_file"
class FileData(DataSource): ...

def main():
    app.serve()                          # `hello-provider --schema` prints the schema instead
```

- **Name:** the provider name prefixes every type, so `Provider("hello")` with `@app.resource("file")` gives
  `hello_file`.
- **`config=`:** a `Model` for the `provider "hello" { … }` block.
- **`version=`:** defaults to the version of the installed package containing your module. See
  [the guide](../guide/#the-version).
- **`ctx`:** attributes you set on `ctx` in `configure` (`ctx.client`) are there in every later call.
  `ctx.config` is the configuration model.

## Models and fields

Fields are type annotations, and `attr()` adds Terraform flags:

```python
class File(Resource):
    path: str = attr(requires_replace=True)        # required
    content: str
    mode: str | None = None                         # optional
    encoding: str = "utf-8"                         # optional, with a default shown in the plan
    id: str = attr(computed=True, use_state_for_unknown=True)
    token: str | None = attr(sensitive=True)
```

| Annotation | Terraform type |
|---|---|
| `str`, `bool`, `int`, `float`, `Decimal` | string, bool, number |
| `list[T]`, `set[T]`, `dict[str, T]` | list, set, map |
| `SomeModel`, `list[SomeModel]`, `set[SomeModel]`, `dict[str, SomeModel]` | single, list, set, map nested attribute |
| `T \| None` | optional; without `\| None` it's required (unless `attr()` says otherwise) |

Nested attributes are `Model` subclasses:

```python
class Grant(Model):
    user: str
    access: str = attr(validate=v.one_of("r", "rw"))

class File(Resource):
    acl: set[Grant] | None = None     # acl = [{ user = "ann", access = "rw" }]
```

`attr()` parameters:

| Parameter | Meaning |
|---|---|
| `required`, `optional` | Override what the annotation implies |
| `computed` | The provider sets it. With `optional=True`: the user may set it, the provider fills it in otherwise |
| `sensitive` | Hidden in plans and output |
| `description`, `deprecated` | Shown in docs and editors; `deprecated` warns users who set it |
| `requires_replace` | Changing it replaces the resource |
| `use_state_for_unknown` | A computed value that never changes after create (an id) keeps its old value in plans instead of showing "(known after apply)" |
| `default` | Used when the configuration leaves it unset; shown in the plan. `port: int = 80` is short for `attr(default=80)` |
| `validate`, `validate_each` | Checks, see [Validation](#validation) |

## Resources

```python
class File(Resource):
    def create(self, ctx):          # self: the plan. Fill in computed fields, return self
    def read(self, ctx):            # self: the state. Return what really exists, or raise NotFound()
    def update(self, prior, ctx):   # self: the plan, prior: the state
    def delete(self, ctx):          # self: the state

    @classmethod
    def import_(cls, id, ctx):      # optional: `terraform import hello_file.x <id>`
        return cls(...)
```

- **`Unknown`:** computed fields arrive as `Unknown` in `create` and `update`. Set them all before returning.
- **`read`:** called on every plan (refresh). Returning different values from what's in state shows drift;
  `raise NotFound()` means the object is gone, and Terraform plans to create it again.
- **`update`:** without one, any change that isn't `requires_replace` fails with a message saying so.
- **Async:** every handler may be `async def`.

## State upgrades

Resources start at schema version `0`. When a release changes the shape of saved state, increase
`schema_version` and register an upgrader for each older version you support. This is separate from
the package version users select in Terraform.

```python
def upgrade_v0(state):
    state["size_bytes"] = state.pop("size")
    return state


@app.resource("file", schema_version=1, state_upgraders={0: upgrade_v0})
class File(Resource):
    path: str
    size_bytes: int = attr(computed=True)
    # Keep the resource lifecycle methods here.
```

Each function upgrades directly to the current schema. For example, at version 2, register separate
functions for versions 0 and 1. Terraform can call an upgrader before provider configuration or more
than once, so treat it as a pure transformation of the saved dict. Return every attribute the new
schema expects, including explicit `None` for absent values. Nested objects follow the same rule.
JSON fractions are passed to Python as `Decimal` to preserve precision. Raise `ProviderError` to report
state you cannot migrate.

PolyBridge keeps supported settings from the `timeouts` block and leaves private state to the engine.
The upgrader receives resource attributes only. It cannot migrate private state.

## Data sources

```python
class FileData(DataSource):
    path: str                        # input
    content: str = attr(computed=True)

    def read(self, ctx):             # self: the configuration
        self.content = load(self.path)
        return self
```

Data sources can't have defaults.

## Errors and warnings

```python
raise ProviderError("File already exists", f"{path} exists; import it instead.", attribute="path")
ctx.warn("File changed outside Terraform", attribute="content")
ctx.error("Duplicate name", attribute=("extra_files", 2, "name"))   # keep going, fail at the end
```

`attribute` is a field name, or a path tuple of names, list indexes and map keys (`polybridge.Key("k")`).
Terraform shows the message next to that attribute in the user's configuration. Any other exception becomes an
error naming the method that raised it.

## Defaults

```python
class Server(Resource):
    port: int = 8080
    tags: dict[str, str] = attr(default={"env": "dev"})
    zones: list[str] | None = None     # `= None` means no default
```

- **Where they work:** a field with a default is optional, and, in resources, computed (Terraform requires that).
  Defaults work at any depth in resources, and on top-level provider configuration fields. Data sources can't
  have them.
- **Validators:** a default must pass the field's own validators.

## Validation

Declarative checks are part of the schema, and the shim enforces them at plan time without running your code:

```python
class Rule(Model):
    proto: str = attr(validate=v.one_of("tcp", "udp"))
    port: int = attr(validate=v.between(1, 65535))          # int fields also reject 1.5
    name: str = attr(validate=[v.length(1, 64), v.matches(r"^[a-z-]+$", "must be lowercase")])
    tags: dict[str, str] | None = attr(validate_each=v.length(max=64))   # each value; errors say tags["env"]

class Firewall(Resource):
    __rules__ = (v.exactly_one_of("cidr", "any"),)
    rules: list[Rule] = attr(validate=v.size(min=1, max=50))
    cidr: str | None = None
    any: bool | None = None
```

| Validator | Applies to |
|---|---|
| `v.length(min, max)` | strings |
| `v.matches(regex, message)` | strings (RE2 syntax) |
| `v.one_of(*values)` | strings |
| `v.between(min, max)` | numbers |
| `v.integer()` | numbers (automatic for `int`) |
| `v.size(min, max)` | lists, sets, maps |
| `v.conflicting`, `v.required_together`, `v.at_least_one_of`, `v.exactly_one_of` | rules across fields, in `__rules__` |

For anything else, add a `validate` method:

```python
    def validate(self, ctx):   # self: the configuration as written
        if self.rules is Unknown:
            return             # depends on another resource: not known yet
        for i, r in enumerate(self.rules):
            if r.port == 22 and r.proto == "udp":
                ctx.error("SSH is TCP", attribute=("rules", i, "proto"))
```

- **When it runs:** at plan time, before `configure`, so `ctx` has no shared attributes yet.
- **`Unknown`:** values that depend on other resources are `Unknown`; skip checks on them.

Write `v.size`, not `from polybridge.validators import size`: a field named `size` would shadow it inside the class
body.

## Planning hook

```python
class File(Resource):
    content: str
    owner: str | None = None
    sha256: str = attr(computed=True)

    def plan(self, prior, ctx):     # self: the proposed plan; prior: the state, None on create
        if self.content is not Unknown:
            self.sha256 = sha(self.content)        # shown in the plan instead of "(known after apply)"
        if prior and prior.owner and self.owner not in (None, Unknown, prior.owner):
            ctx.requires_replace("owner")          # handing it over recreates it
```

- **Optional; when it runs:** it runs after defaults and `attr()` plan flags, during plan and again at apply, but
  not on destroy.
- **What it may change:** only computed fields. Set them to a value (create and update must then produce exactly
  that) or to `Unknown`.
- **`ctx.resource_config`:** the configuration as written. Use it to tell a value the user set from a default.

## Timeouts

```python
from datetime import timedelta

class Cluster(Resource):
    __timeouts__ = Timeouts(create="30m", delete=timedelta(minutes=10))

    def create(self, ctx):
        while not ready():
            if ctx.time_remaining() < 5:
                raise ProviderError("Cluster not ready in time")
            time.sleep(5)
```

- **Configuring:** users change the timeouts with `timeouts { create = "1h" }`. Operations you don't list have no
  deadline and can't be configured.
- **Enforcement:** the shim enforces the deadline and names the setting in the error. Your code keeps running
  unless it checks `ctx.time_remaining()` (seconds, or `None` without a deadline).

## Private state

```python
def update(self, prior, ctx):
    api.put(self.id, self, if_match=ctx.private.get("etag"))
    ctx.private["etag"] = api.last_etag
```

- **What it is:** `ctx.private` is a dict saved with the resource in Terraform state, never shown to users, and
  not usable in configuration. Values must be JSON-serialisable.
- **When changes are saved:** changes made in `create`, `read`, `update` and `import_` are saved. `plan` and
  `delete` can only read it.
