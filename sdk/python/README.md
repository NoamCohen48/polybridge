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

Development: `uv sync`, `uv run pytest`, `uv run ruff check`, `uv run ruff format`.
