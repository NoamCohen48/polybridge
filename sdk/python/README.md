# polybridge (Python SDK)

Write Terraform and OpenTofu providers in Python. Fields are type annotations, flags come from `attr()`, and the
lifecycle methods run on the data itself.

```python
from polybridge import NotFound, Provider, Resource, attr

app = Provider("hello")


@app.resource("file")
class File(Resource):
    """A local text file."""

    path: str = attr(requires_replace=True)  # required (no `| None`)
    content: str
    tags: dict[str, str] | None = None  # optional
    id: str = attr(computed=True, use_state_for_unknown=True)

    def create(self, ctx):  # self is the plan
        write(self.path, self.content)
        self.id = self.path
        return self

    def read(self, ctx):  # self is the stored state
        if not exists(self.id):
            raise NotFound()
        self.content = load(self.id)
        return self

    def update(self, prior, ctx): ...
    def delete(self, ctx): ...


if __name__ == "__main__":
    app.serve()
```

| Annotation | Terraform |
|---|---|
| `str`, `bool`, `int`, `float`, `Decimal` | string, bool, number |
| `list[T]`, `set[T]`, `dict[str, T]` | list, set, map |
| `SomeModel` / `list[SomeModel]` / `set[SomeModel]` / `dict[str, SomeModel]` | single, list, set, map nested attributes |
| `T \| None` | optional (otherwise required), unless `attr()` says otherwise |

- Computed fields arrive as `polybridge.Unknown` in `create`/`update`. Set them before returning.
- `raise ProviderError("summary", "detail", attribute="path")` shows an error on that attribute.
  `ctx.warn(...)` shows a warning.
- `python provider.py --schema` prints the schema.
- Handlers may be `async def`.

**Version.** `Provider("hello", version="0.3.0")` is reported to the shim, which refuses to run when it differs from
the version Terraform installed (`polybridge add`). Left out, it is the version of the installed distribution that
contains your module (also an editable one, as under `uv run`), so `uvx hello-provider==0.3.0` reports 0.3.0; a
plain script reports none and isn't checked.

## Defaults

```python
class Server(Resource):
    port: int = 8080  # Terraform default: shown in the plan when not configured
    tags: dict[str, str] = attr(default={"env": "dev"})
    zones: list[str] | None = None  # `= None` means no default
```

- A field with a default is optional, and computed in resources (Terraform requires that).
- They work at any depth in resources, and on top-level provider config fields (the shim fills them in before
  `configure`). Data sources can't have defaults.
- A default must pass the field's own validators.

## Validation

```python
from polybridge import validators as v


class Rule(Model):
    proto: str = attr(validate=v.one_of("tcp", "udp"))
    port: int = attr(validate=v.between(1, 65535))  # int fields also reject 1.5
    name: str = attr(validate=[v.length(1, 64), v.matches(r"^[a-z-]+$", "must be lowercase")])


class Firewall(Resource):
    __rules__ = (v.exactly_one_of("cidr", "any"),)

    rules: list[Rule] = attr(validate=v.size(min=1, max=50))
    cidr: str | None = None
    any: bool | None = None

    def validate(self, ctx):  # optional custom checks; self is the config
        if self.rules is Unknown:
            return
        for i, r in enumerate(self.rules):
            if r.port is not Unknown and r.port == 22 and r.proto == "udp":
                ctx.error("SSH is TCP", attribute=("rules", i, "proto"))
```

- `length`, `matches` (RE2 syntax), `one_of`, `between`, `size` and the rules (`conflicting`,
  `required_together`, `at_least_one_of`, `exactly_one_of`) are part of the schema. The shim checks them at plan
  time without running your code.
- `validate()` runs at plan time, before `configure`. Values that depend on other resources are `Unknown`, so skip
  checks on them. `ctx.error()` reports several problems at once; `raise ProviderError` stops at the first.
- `attr(validate_each=...)` checks every element of a `list`, `set` or `dict` of `str` or numbers:
  `tags: dict[str, str] = attr(validate_each=v.length(max=64))`. Errors name the element (`tags["env"]`).
- Use `v.size`, not a bare `size` import: a field called `size` would shadow it inside the class body.

## Timeouts

```python
class Cluster(Resource):
    __timeouts__ = Timeouts(create="30m", delete=timedelta(minutes=10))

    def create(self, ctx):
        while not ready():
            if ctx.time_remaining() < 5:
                raise ProviderError("Cluster not ready in time")
            time.sleep(5)
```

Users can change them with `timeouts { create = "1h" }`. The shim enforces the deadline; `ctx.time_remaining()`
lets long waits stop cleanly.

## Private state

```python
def update(self, prior, ctx):
    api.put(self.id, self, if_match=ctx.private.get("etag"))
    ctx.private["etag"] = api.last_etag
```

`ctx.private` is a dict stored with the resource but never shown to users or usable in configuration. Changes in
`create`, `read`, `update` and `import_` are saved; `plan` and `delete` can only read it.

## Planning

```python
class File(Resource):
    content: str
    owner: str | None = None
    sha256: str = attr(computed=True)

    def plan(self, prior, ctx):  # self is the proposed plan; prior is None on create
        if self.content is not Unknown:
            self.sha256 = sha(self.content)  # shown in the plan instead of "(known after apply)"
        if prior and prior.owner and self.owner not in (None, Unknown, prior.owner):
            ctx.requires_replace("owner")  # changing hands recreates it
```

- Optional. It runs after defaults and `attr()` plan flags, during plan and again at apply, not on destroy.
- Only computed fields may change. Set them to a value (create/update must then produce exactly that) or to
  `Unknown`.
- `ctx.resource_config` is the configuration as written, to tell a value the user set from a default.

Development: `uv sync`, `uv run pytest`, `uv run ruff check`, `uv run ruff format`.
