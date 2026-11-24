from __future__ import annotations

import re

import pytest
from conftest import make_provider

from polybridge import Model, Provider, Resource, SchemaError, attr
from polybridge.v1 import provider_pb2 as pb

N = pb.NestedAttributes
STRING = pb.Type(primitive=pb.Type.PRIMITIVE_STRING)
NUMBER = pb.Type(primitive=pb.Type.PRIMITIVE_NUMBER)


@pytest.fixture
def team():
    return make_provider().schema().schema.resources["team"]


def a(team, name):
    return team.block.attributes[name]


def test_descriptions_and_capabilities():
    resp = make_provider().schema()
    assert resp.protocol_version == "1.0"
    assert resp.capabilities.import_resource
    assert resp.schema.resources["team"].description == "A team."
    assert resp.schema.provider.attributes["token"].sensitive
    assert resp.schema.provider.attributes["endpoint"].description == "API endpoint"


def test_flags_inferred_from_annotations(team):
    name = a(team, "name")
    assert (name.required, name.optional, name.computed) == (True, False, False)
    assert name.plan.requires_replace
    size = a(team, "size")
    assert (size.required, size.optional, size.computed) == (False, True, False)
    active = a(team, "active")
    assert (active.required, active.optional, active.computed) == (False, True, True)
    ident = a(team, "id")
    assert (ident.required, ident.optional, ident.computed) == (False, False, True)
    assert ident.plan.use_state_for_unknown


def test_types(team):
    assert a(team, "size").type == NUMBER
    assert a(team, "ratio").type == NUMBER
    assert a(team, "budget").type == NUMBER
    assert a(team, "active").type == pb.Type(primitive=pb.Type.PRIMITIVE_BOOL)
    assert a(team, "tags").type == pb.Type(map=STRING)
    assert a(team, "members").type == pb.Type(set=STRING)


def test_nested(team):
    assert a(team, "meta").nested.nesting == N.NESTING_SINGLE
    assert a(team, "meta").nested.attributes["written_at"].computed
    extras = a(team, "extras").nested
    assert extras.nesting == N.NESTING_LIST
    assert extras.attributes["name"].plan.requires_replace
    assert extras.attributes["id"].plan.use_state_for_unknown
    assert a(team, "grants").nested.nesting == N.NESTING_SET
    assert a(team, "envs").nested.nesting == N.NESTING_MAP


def _schema_of(**annotations):
    ns = {"__annotations__": annotations}
    cls = type("Bad", (Resource,), ns)
    app = Provider("x")
    app.resource("bad")(cls)
    return app.schema()


class Inner(Model):
    v: str


@pytest.mark.parametrize(
    ("annotation", "message"),
    [
        (object, "unsupported type"),
        (dict[int, str], "maps must be dict[str, T]"),
        (list[list[Inner]], "models are only allowed directly"),
        (int | str, "unions are not supported"),
        (list, "needs an element type"),
    ],
)
def test_schema_errors(annotation, message):
    with pytest.raises(SchemaError, match=re.escape(message)):
        _schema_of(field=annotation)


def test_register_wrong_base():
    app = Provider("x")
    with pytest.raises(TypeError, match=re.escape("must subclass polybridge.Resource")):
        app.resource("bad")(Inner)


def test_model_init_rejects_unknown_fields():
    with pytest.raises(TypeError, match="has no attribute 'nope'"):
        Inner(nope=1)


def test_attr_default():
    class WithDefault(Model):
        items: list[str] = attr(default=["a"])

    assert WithDefault().items == ["a"]
    assert WithDefault().items is not WithDefault().items  # copied, not shared
