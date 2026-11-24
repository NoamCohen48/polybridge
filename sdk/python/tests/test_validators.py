from __future__ import annotations

import json
from decimal import Decimal

import pytest

from polybridge import DataSource, Model, Provider, ProviderError, Resource, SchemaError, Unknown, attr
from polybridge.model import block
from polybridge.provider import Servicer
from polybridge.v1 import provider_pb2 as pb
from polybridge.validators import (
    at_least_one_of,
    between,
    conflicting,
    exactly_one_of,
    integer,
    length,
    matches,
    one_of,
    required_together,
    size,
)

ERROR = pb.Diagnostic.SEVERITY_ERROR


class Rule(Model):
    proto: str = attr(validate=one_of("tcp", "udp"))
    port: int = attr(validate=between(1, 65535))


class Server(Resource):
    __rules__ = [conflicting("cidr", "any"), required_together("cert", "key")]

    name: str = attr(validate=[length(1, 64), matches(r"^[a-z][a-z0-9-]*$", "must be a lowercase name")])
    ratio: float | None = attr(validate=between(0, Decimal("0.5")))
    count: int | None = None
    rules: list[Rule] | None = attr(validate=size(max=10))
    tags: dict[str, str] | None = attr(validate=size(min=1))
    cidr: str | None = None
    any: bool | None = None
    cert: str | None = None
    key: str | None = attr(sensitive=True)
    id: str = attr(computed=True)


class RuledInner(Model):
    __rules__ = [conflicting("a", "b")]
    a: str | None = None
    b: str | None = None


class WithRuledInner(Resource):
    inner: RuledInner | None = None


def attrs(model):
    return block(model).attributes


def kinds(a: pb.Attribute) -> list[str]:
    return [v.WhichOneof("kind") for v in a.validators]


def test_validators_in_schema():
    a = attrs(Server)
    assert kinds(a["name"]) == ["length", "pattern"]
    assert a["name"].validators[0].length.min == 1 and a["name"].validators[0].length.max == 64
    assert a["name"].validators[1].pattern.message == "must be a lowercase name"
    assert a["ratio"].validators[0].range.min == "0" and a["ratio"].validators[0].range.max == "0.5"
    assert kinds(a["rules"]) == ["size"]
    assert not a["rules"].validators[0].size.HasField("min")
    inner = a["rules"].nested.attributes
    assert kinds(inner["proto"]) == ["one_of"]
    assert kinds(inner["port"]) == ["integer", "range"]  # int fields get a whole-number check
    assert kinds(a["count"]) == ["integer"]
    assert kinds(a["id"]) == []  # computed-only: never configured


def test_rules_in_schema():
    rules = block(Server).rules
    assert [(r.kind, list(r.attributes)) for r in rules] == [
        (pb.ConfigRule.KIND_CONFLICTING, ["cidr", "any"]),
        (pb.ConfigRule.KIND_REQUIRED_TOGETHER, ["cert", "key"]),
    ]
    assert exactly_one_of("a", "b").kind == pb.ConfigRule.KIND_EXACTLY_ONE_OF
    assert at_least_one_of("a", "b").kind == pb.ConfigRule.KIND_AT_LEAST_ONE_OF


def test_integer_not_duplicated():
    class M(Model):
        n: int = attr(validate=[integer(), between(min=0)])

    assert kinds(attrs(M)["n"]) == ["integer", "range"]


@pytest.mark.parametrize(
    ("make", "message"),
    [
        (lambda: length(), "needs min, max or both"),
        (lambda: length(5, 1), "min 5 is greater than max 1"),
        (lambda: size(-1), "non-negative"),
        (lambda: one_of(), "one or more strings"),
        (lambda: between(), "needs min, max or both"),
        (lambda: between(10, 1), "greater than max"),
        (lambda: between(True), "must be a number"),
        (lambda: between(float("inf")), "finite"),
        (lambda: conflicting("a"), "two or more"),
    ],
)
def test_validator_arguments(make, message):
    with pytest.raises(ValueError, match=message):
        make()


@pytest.mark.parametrize(
    ("ann", "value", "message"),
    [
        ("int", attr(validate=length(1)), r"M\.x: length\(\) does not apply to int"),
        ("str", attr(validate=between(1)), r"M\.x: between\(\) does not apply to str"),
        ("str", attr(validate=size(1)), r"M\.x: size\(\) does not apply to str"),
        ("Rule", attr(validate=size(1)), r"M\.x: size\(\) does not apply to Rule"),
        ("str", attr(computed=True, validate=length(1)), "computed-only"),
    ],
)
def test_validator_type_errors(ann, value, message):
    M = type("M", (Model,), {"__annotations__": {"x": ann}, "x": value, "__module__": __name__})
    with pytest.raises(SchemaError, match=message):
        attrs(M)


def test_validate_takes_only_checks():
    with pytest.raises(TypeError, match=r"polybridge\.validators"):
        attr(validate="nope")


def test_rule_errors():
    class A(Resource):
        __rules__ = [conflicting("a", "missing")]
        a: str | None = None

    with pytest.raises(SchemaError, match="no field 'missing'"):
        block(A)

    class B(Resource):
        __rules__ = [conflicting("a", "id")]
        a: str | None = None
        id: str = attr(computed=True)

    with pytest.raises(SchemaError, match="id is computed-only"):
        block(B)

    with pytest.raises(SchemaError, match="not nested models"):
        block(WithRuledInner)


# ---------------------------------------------------------------- validate()


class Cfg(Model):
    region: str | None = None

    def validate(self, ctx):
        if self.region == "mars":
            raise ProviderError("No such region", attribute="region")


class Pair(Resource):
    a: str | None = None
    b: str | None = None
    n: int | None = None
    id: str = attr(computed=True)

    def validate(self, ctx):
        if self.a is not Unknown and self.b is not Unknown and self.a is not None and self.a == self.b:
            ctx.error("a and b must differ", attribute="b")
            ctx.error("second problem")
        if self.id is not None:
            raise AssertionError("computed fields are None in config")


class Plain(Resource):
    a: str | None = None


class Look(DataSource):
    q: str

    async def validate(self, ctx):
        if not self.q.strip():
            ctx.warn("empty query", attribute="q")


def provider(*resources) -> Provider:
    app = Provider("t", config=Cfg)
    for r in resources:
        app.resource(r.__name__.lower())(r)
    app.data_source("look")(Look)
    return app


def test_capability_only_when_validate_defined():
    assert provider(Pair).schema().capabilities.validate_config

    class C(Model):
        x: str | None = None

    app = Provider("t", config=C)
    app.resource("plain")(Plain)
    assert not app.schema().capabilities.validate_config


def test_validate_resource_collects_errors():
    svc = Servicer(provider(Pair, Plain))
    cfg = json.dumps({"a": "x", "b": "x", "n": None, "id": None}).encode()
    resp = svc.ValidateResourceConfig(pb.ValidateResourceConfigRequest(type="pair", config=cfg), None)
    assert [(d.severity, d.summary) for d in resp.diagnostics] == [
        (ERROR, "a and b must differ"),
        (ERROR, "second problem"),
    ]
    assert resp.diagnostics[0].attribute.steps[0].attribute == "b"

    ok = json.dumps({"a": "x", "b": "y", "n": None, "id": None}).encode()
    assert not svc.ValidateResourceConfig(
        pb.ValidateResourceConfigRequest(type="pair", config=ok), None
    ).diagnostics


def test_validate_skips_unknown():
    svc = Servicer(provider(Pair))
    cfg = json.dumps({"a": "x", "b": None, "n": None, "id": None}).encode()
    unknown = [pb.Path(steps=[pb.Path.Step(attribute="b")])]
    resp = svc.ValidateResourceConfig(
        pb.ValidateResourceConfigRequest(type="pair", config=cfg, unknown=unknown), None
    )
    assert not resp.diagnostics


def test_validate_skips_badly_shaped_values():
    # n = 1.5 for an int field: the shim's integer check reports it, so validate() is not called.
    svc = Servicer(provider(Pair))
    cfg = json.dumps({"a": "x", "b": "x", "n": 1.5, "id": None}).encode()
    assert not svc.ValidateResourceConfig(
        pb.ValidateResourceConfigRequest(type="pair", config=cfg), None
    ).diagnostics


def test_validate_without_method_is_noop():
    svc = Servicer(provider(Pair, Plain))
    resp = svc.ValidateResourceConfig(
        pb.ValidateResourceConfigRequest(type="plain", config=b'{"a":"x"}'), None
    )
    assert not resp.diagnostics


def test_validate_provider_and_async_data_source():
    svc = Servicer(provider(Pair))
    resp = svc.ValidateProviderConfig(pb.ValidateProviderConfigRequest(config=b'{"region":"mars"}'), None)
    assert resp.diagnostics[0].summary == "No such region"
    resp = svc.ValidateDataSourceConfig(
        pb.ValidateDataSourceConfigRequest(type="look", config=b'{"q":" "}'), None
    )
    assert resp.diagnostics[0].summary == "empty query"
    resp = svc.ValidateDataSourceConfig(pb.ValidateDataSourceConfigRequest(type="nope", config=b"{}"), None)
    assert resp.diagnostics[0].summary == "Unknown data source 'nope'"


class Tagged(Resource):
    tags: dict[str, str] | None = attr(validate_each=[length(max=64), matches(r"^\S*$")])
    ports: list[int] | None = attr(validate=size(max=3), validate_each=between(1, 65535))
    weights: set[int] | None = None
    names: list[str] | None = None
    ids: list[str] = attr(computed=True)


def test_element_validators_in_schema():
    a = attrs(Tagged)
    assert [v.WhichOneof("kind") for v in a["tags"].element_validators] == ["length", "pattern"]
    assert [v.WhichOneof("kind") for v in a["ports"].validators] == ["size"]
    assert [v.WhichOneof("kind") for v in a["ports"].element_validators] == ["integer", "range"]
    assert [v.WhichOneof("kind") for v in a["weights"].element_validators] == ["integer"]  # automatic
    assert not a["names"].element_validators
    assert not a["ids"].element_validators  # computed-only: nothing to check


class EachOnStr(Resource):
    name: str = attr(validate_each=length(max=3))


class EachWrongKind(Resource):
    ports: list[int] = attr(validate_each=one_of("a"))


class EachOnModels(Resource):
    rules: list[Rule] = attr(validate_each=size(max=3))


@pytest.mark.parametrize(
    ("model", "message"),
    [
        (EachOnStr, "EachOnStr.name: validate_each applies to lists, sets and dicts .* not str"),
        (EachWrongKind, r"EachWrongKind.ports: one_of\(\) does not apply to elements of type int"),
        (EachOnModels, "validate_each applies to lists, sets and dicts of str or numbers"),
    ],
)
def test_element_validator_errors(model, message):
    with pytest.raises(SchemaError, match=message):
        block(model)


def test_validate_each_takes_only_checks():
    with pytest.raises(TypeError, match=r"attr\(validate_each=...\)"):
        attr(validate_each="nope")
