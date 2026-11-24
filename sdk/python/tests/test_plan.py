from __future__ import annotations

import hashlib
import json

from polybridge import Model, Provider, Resource, Unknown, attr
from polybridge.codec import Key, encode_plan, format_path
from polybridge.provider import Servicer
from polybridge.v1 import provider_pb2 as pb


def p(*steps) -> pb.Path:
    path = pb.Path()
    for s in steps:
        if isinstance(s, int):
            path.steps.add(index=s)
        elif isinstance(s, Key):
            path.steps.add(key=str(s))
        else:
            path.steps.add(attribute=s)
    return path


def steps(path: pb.Path) -> tuple:
    return tuple(getattr(s, s.WhichOneof("step")) for s in path.steps)


class Part(Model):
    name: str
    digest: str = attr(computed=True)


class Blob(Resource):
    owner: str | None = None
    content: str
    digest: str = attr(computed=True)
    version: int = attr(computed=True, use_state_for_unknown=True)
    parts: list[Part] | None = None

    def plan(self, prior, ctx):
        seen.append((prior, ctx.resource_config))
        if self.content is not Unknown:
            self.digest = hashlib.sha256(self.content.encode()).hexdigest()
        if prior is not None and self.content != prior.content:
            self.version = Unknown  # bumped on apply
        for part in self.parts or []:
            part.digest = part.name.upper()
        if prior is not None and prior.owner and self.owner != prior.owner:
            ctx.requires_replace("owner")


class Plain(Resource):
    a: str


seen: list = []


def servicer() -> Servicer:
    app = Provider("t")
    app.resource("blob")(Blob)
    app.resource("plain")(Plain)
    return Servicer(app)


def plan(svc, prior=None, proposed=None, unknown=(), config=None):
    proposed = proposed or {}
    return svc.PlanResource(
        pb.PlanResourceRequest(
            type="blob",
            prior=json.dumps(prior).encode(),
            proposed=json.dumps(proposed).encode(),
            proposed_unknown=list(unknown),
            config=json.dumps(config if config is not None else proposed).encode(),
        ),
        None,
    )


def test_custom_plan_flag_in_schema():
    s = servicer().p.schema().schema
    assert s.resources["blob"].custom_plan
    assert not s.resources["plain"].custom_plan


def test_create_fills_computed_values():
    seen.clear()
    resp = plan(
        servicer(),
        proposed={"content": "hi", "owner": None, "parts": [{"name": "a"}]},
        unknown=[p("digest"), p("version"), p("parts", 0, "digest")],
    )
    assert not resp.diagnostics
    out = json.loads(resp.planned)
    assert out["digest"] == hashlib.sha256(b"hi").hexdigest()
    assert out["parts"] == [{"name": "a", "digest": "A"}]
    assert [steps(u) for u in resp.unknown] == [("version",)]  # still unknown, sent as null
    assert out["version"] is None
    prior, config = seen[0]
    assert prior is None
    assert config.content == "hi"


def test_update_marks_unknown_and_requires_replace():
    prior = {"content": "old", "owner": "a", "digest": "x", "version": 3, "parts": None}
    resp = plan(servicer(), prior=prior, proposed={**prior, "content": "new", "owner": "b"})
    assert not resp.diagnostics
    assert [steps(u) for u in resp.unknown] == [("version",)]
    assert [steps(r) for r in resp.requires_replace] == [("owner",)]


def test_unknown_input_stays_unknown():
    resp = plan(servicer(), proposed={"content": None}, unknown=[p("content"), p("digest"), p("version")])
    assert {steps(u) for u in resp.unknown} == {("content",), ("digest",), ("version",)}


class Bad(Resource):
    a: str
    n: int = attr(computed=True)

    def plan(self, prior, ctx):
        self.n = "nope"


def test_plan_errors_become_diagnostics():
    app = Provider("t")
    app.resource("bad")(Bad)
    resp = Servicer(app).PlanResource(
        pb.PlanResourceRequest(type="bad", prior=b"null", proposed=b'{"a":"x"}'), None
    )
    assert resp.diagnostics[0].summary == "Bad.plan returned an invalid value"
    assert steps(resp.diagnostics[0].attribute) == ("n",)


class Item(Model):
    k: str
    v: str | None = attr(computed=True)


class Holder(Model):
    items: set[Item]


def test_set_unknown_paths_follow_sorted_elements():
    h = Holder(items=[Item(k="z", v=Unknown), Item(k="a", v="1")])
    data, unknown = encode_plan(h, Holder)
    assert [i["k"] for i in json.loads(data)["items"]] == ["a", "z"]
    assert [format_path(steps(u)) for u in unknown] == ["items[1].v"]
