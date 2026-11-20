from __future__ import annotations

from decimal import Decimal

from polybridge import DataSource, Model, NotFound, Provider, ProviderError, Resource, Unknown, attr


class Meta(Model):
    owner: str | None = None
    written_at: str = attr(computed=True)


class Extra(Model):
    name: str = attr(requires_replace=True)
    content: str
    id: str = attr(computed=True, use_state_for_unknown=True)


class Grant(Model):
    user: str
    access: str


class Config(Model):
    """Provider settings."""

    endpoint: str | None = attr(description="API endpoint")
    token: str | None = attr(sensitive=True)


STORE: dict[str, dict] = {}

# A create plan as the shim sends it: every attribute present, unknowns as null.
FULL_PLAN = {
    "name": "core",
    "size": 3,
    "ratio": None,
    "budget": None,
    "active": None,
    "tags": {"env": "dev"},
    "members": None,
    "meta": {"owner": "me", "written_at": None},
    "extras": [{"name": "x", "content": "c", "id": None}],
    "grants": None,
    "envs": None,
    "id": None,
}


class Team(Resource):
    """A team."""

    name: str = attr(requires_replace=True, description="Team name")
    size: int | None = None
    ratio: float | None = None
    budget: Decimal | None = None
    active: bool = attr(optional=True, computed=True)
    tags: dict[str, str] | None = None
    members: set[str] | None = None
    meta: Meta | None = None
    extras: list[Extra] | None = None
    grants: set[Grant] | None = None
    envs: dict[str, Grant] | None = None
    id: str = attr(computed=True, use_state_for_unknown=True)

    def create(self, ctx):
        self.id = f"team-{self.name}"
        if self.active is Unknown:
            self.active = True
        if self.meta is not None:
            self.meta.written_at = "now"
        for i, e in enumerate(self.extras or []):
            e.id = f"{self.id}-{i}"
        STORE[self.id] = {"size": self.size}
        return self

    def read(self, ctx):
        if self.id not in STORE:
            raise NotFound()
        self.size = STORE[self.id]["size"]
        return self

    def update(self, prior, ctx):
        if self.size is not None and self.size < 0:
            raise ProviderError("size must be positive", "Use 0 or more.", attribute="size")
        ctx.warn("updated", attribute=("tags",))
        STORE[self.id] = {"size": self.size}

    def delete(self, ctx):
        STORE.pop(self.id, None)

    @classmethod
    def import_(cls, id, ctx):
        return cls(name=id.removeprefix("team-"), id=id, active=True)


class Lookup(DataSource):
    name: str
    found: bool = attr(computed=True)

    async def read(self, ctx):
        self.found = self.name in ctx.known
        return self


def make_provider() -> Provider:
    app = Provider("acme", config=Config)

    @app.configure
    def configure(cfg, ctx):
        ctx.known = {"a", "b"}
        ctx.endpoint = cfg.endpoint

    app.resource("team")(Team)
    app.data_source("lookup")(Lookup)
    return app
