"""PolyBridge: write Terraform and OpenTofu providers in Python.

from polybridge import Provider, Resource, attr

app = Provider("hello")

@app.resource("file")
class File(Resource):
    path: str = attr(requires_replace=True)
    content: str
    id: str = attr(computed=True, use_state_for_unknown=True)

    def create(self, ctx):
        ...
        self.id = "..."
        return self

if __name__ == "__main__":
    app.serve()
"""

from . import validators
from .codec import Key
from .model import Model, SchemaError, Unknown, attr
from .provider import Context, DataSource, NotFound, Provider, ProviderError, Resource, Timeouts

__all__ = [
    "Context",
    "DataSource",
    "Key",
    "Model",
    "NotFound",
    "Provider",
    "ProviderError",
    "Resource",
    "SchemaError",
    "Timeouts",
    "Unknown",
    "attr",
    "validators",
]
