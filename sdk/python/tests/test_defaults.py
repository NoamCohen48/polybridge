from __future__ import annotations

import json
from decimal import Decimal

import pytest

from polybridge import DataSource, Model, Provider, Resource, SchemaError, attr
from polybridge import validators as v
from polybridge.model import block


class Rule(Model):
    proto: str = "tcp"
    port: int


class Server(Resource):
    name: str
    port: int = 8080
    ratio: Decimal = Decimal("0.25")
    enabled: bool = attr(default=False, description="Off unless set.")
    tags: dict[str, str] = attr(default={"env": "dev"})
    rules: list[Rule] = attr(default=[Rule(port=53, proto="udp")])
    zones: list[str] | None = None  # `= None` is no default
    id: str = attr(computed=True)


def attrs(model, kind="resource"):
    return block(model, kind).attributes


def test_resource_defaults_on_the_wire():
    a = attrs(Server)
    assert json.loads(a["port"].default_value) == 8080
    assert json.loads(a["ratio"].default_value) == "0.25"  # Decimals stay exact
    assert json.loads(a["enabled"].default_value) is False
    assert json.loads(a["tags"].default_value) == {"env": "dev"}
    assert json.loads(a["rules"].default_value) == [{"proto": "udp", "port": 53}]
    assert json.loads(a["rules"].nested.attributes["proto"].default_value) == "tcp"
    assert a["zones"].default_value == b"" and a["name"].default_value == b""


def test_default_makes_resource_fields_optional_and_computed():
    a = attrs(Server)
    for name in ("port", "enabled", "tags", "rules"):
        assert (a[name].required, a[name].optional, a[name].computed) == (False, True, True), name
    assert a["name"].required
    assert a["port"].validators[0].WhichOneof("kind") == "integer"


def test_python_construction_uses_defaults():
    s = Server(name="x")
    assert s.port == 8080 and s.tags == {"env": "dev"} and s.rules[0].port == 53
    s.tags["more"] = "x"
    assert Server(name="y").tags == {"env": "dev"}  # each instance gets its own copy


class Config(Model):
    region: str = "eu-west-1"
    retries: int = attr(default=3, validate=v.between(0, 10))


def test_provider_defaults_optional_not_computed():
    a = attrs(Config, "provider")
    assert (a["region"].optional, a["region"].computed) == (True, False)
    assert json.loads(a["region"].default_value) == "eu-west-1"


def test_schema_through_provider():
    app = Provider("t", config=Config)
    app.resource("server")(Server)
    s = app.schema().schema
    assert json.loads(s.provider.attributes["retries"].default_value) == 3
    assert s.resources["server"].block.attributes["port"].computed


class Inner(Model):
    a: str = "x"


class WithInner(Model):
    inner: Inner | None = None


class Lookup(DataSource):
    q: str = "all"


@pytest.mark.parametrize(
    ("model", "kind", "message"),
    [
        (Lookup, "data_source", r"Lookup\.q: data source fields cannot have a default"),
        (WithInner, "provider", r"Inner\.a: provider config defaults are only supported on top-level"),
    ],
)
def test_where_defaults_are_allowed(model, kind, message):
    with pytest.raises(SchemaError, match=message):
        block(model, kind)


@pytest.mark.parametrize(
    ("ann", "value", "message"),
    [
        ("int", "eighty", r"M\.x: invalid default 'eighty': expected a number, got str"),
        ("list[str]", [1], r"M\.x: invalid default \[1\]"),
        ("str", attr(default="a", required=True), "cannot be required"),
    ],
)
def test_default_errors(ann, value, message):
    M = type("M", (Model,), {"__annotations__": {"x": ann}, "x": value, "__module__": __name__})
    with pytest.raises(SchemaError, match=message):
        attrs(M)
