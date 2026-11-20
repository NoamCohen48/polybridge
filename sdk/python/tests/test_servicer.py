from __future__ import annotations

import json

import pytest
from conftest import FULL_PLAN, STORE, make_provider

from polybridge.provider import Servicer
from polybridge.v1 import provider_pb2 as pb

ERROR = pb.Diagnostic.SEVERITY_ERROR
WARNING = pb.Diagnostic.SEVERITY_WARNING


def path(*steps):
    p = pb.Path()
    for s in steps:
        if isinstance(s, int):
            p.steps.add(index=s)
        else:
            p.steps.add(attribute=s)
    return p


@pytest.fixture
def svc():
    STORE.clear()
    s = Servicer(make_provider())
    resp = s.ConfigureProvider(
        pb.ConfigureProviderRequest(config=b'{"endpoint":"https://x","token":null}'), None
    )
    assert not resp.diagnostics
    return s


def j(b: bytes) -> dict:
    return json.loads(b)


def create(svc, **overrides):
    plan = {**FULL_PLAN, **overrides}
    return svc.CreateResource(
        pb.CreateResourceRequest(
            type="team",
            planned=json.dumps(plan).encode(),
            config=json.dumps(plan).encode(),
            unknown=[path("id"), path("active"), path("meta", "written_at"), path("extras", 0, "id")],
        ),
        None,
    )


def test_get_schema(svc):
    resp = svc.GetSchema(pb.GetSchemaRequest(protocol_version="1.0"), None)
    assert "team" in resp.schema.resources
    bad = svc.GetSchema(pb.GetSchemaRequest(protocol_version="2.0"), None)
    assert bad.diagnostics[0].summary == "Protocol version mismatch"


def test_create_fills_computed_values(svc):
    resp = create(svc)
    assert not resp.diagnostics, resp.diagnostics
    state = j(resp.state)
    assert state["id"] == "team-core"
    assert state["active"] is True
    assert state["meta"]["written_at"] == "now"
    assert state["extras"][0]["id"] == "team-core-0"


def test_read_and_not_found(svc):
    state = create(svc).state
    resp = svc.ReadResource(pb.ReadResourceRequest(type="team", state=state), None)
    assert not resp.not_found and j(resp.state)["size"] == 3
    STORE.clear()
    gone = svc.ReadResource(pb.ReadResourceRequest(type="team", state=state), None)
    assert gone.not_found and not gone.diagnostics


def test_update_returning_none_uses_self_and_warns(svc):
    state = create(svc).state
    plan = {**j(state), "size": 5}
    resp = svc.UpdateResource(
        pb.UpdateResourceRequest(
            type="team", prior=state, planned=json.dumps(plan).encode(), config=json.dumps(plan).encode()
        ),
        None,
    )
    assert j(resp.state)["size"] == 5
    assert [(d.severity, d.summary) for d in resp.diagnostics] == [(WARNING, "updated")]
    assert resp.diagnostics[0].attribute.steps[0].attribute == "tags"


def test_provider_error_points_at_attribute(svc):
    state = create(svc).state
    plan = {**j(state), "size": -1}
    resp = svc.UpdateResource(
        pb.UpdateResourceRequest(
            type="team", prior=state, planned=json.dumps(plan).encode(), config=json.dumps(plan).encode()
        ),
        None,
    )
    d = next(x for x in resp.diagnostics if x.severity == ERROR)
    assert d.summary == "size must be positive"
    assert d.attribute.steps[0].attribute == "size"
    assert not resp.state


def test_unexpected_exception_becomes_diagnostic(svc, monkeypatch):
    from conftest import Team

    def boom(self, ctx):
        raise RuntimeError("database down")

    monkeypatch.setattr(Team, "create", boom)
    resp = create(svc)
    assert resp.diagnostics[0].summary == "Team.create failed: RuntimeError: database down"
    assert "Traceback" in resp.diagnostics[0].detail or "database down" in resp.diagnostics[0].detail


def test_leaving_computed_unknown_is_reported(svc, monkeypatch):
    from conftest import Team

    monkeypatch.setattr(Team, "create", lambda self, ctx: self)
    resp = create(svc)
    d = resp.diagnostics[0]
    assert d.summary == "Team.create returned an invalid value"
    assert "still unknown" in d.detail
    assert [s.attribute for s in d.attribute.steps] == ["active"]


def test_import(svc):
    resp = svc.ImportResource(pb.ImportResourceRequest(type="team", id="team-core"), None)
    assert j(resp.state)["name"] == "core"


def test_delete(svc):
    state = create(svc).state
    svc.DeleteResource(pb.DeleteResourceRequest(type="team", prior=state), None)
    assert STORE == {}


def test_async_data_source_uses_configured_context(svc):
    resp = svc.ReadDataSource(
        pb.ReadDataSourceRequest(type="lookup", config=b'{"name":"a","found":null}', unknown=[path("found")]),
        None,
    )
    assert j(resp.state) == {"name": "a", "found": True}


def test_unknown_type(svc):
    resp = svc.CreateResource(pb.CreateResourceRequest(type="nope", planned=b"{}"), None)
    assert resp.diagnostics[0].summary == "Unknown resource type 'nope'"
