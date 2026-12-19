"""Regressions for bugs found in review: errors that escaped as raw gRPC
failures, lost private state, and schema inference corner cases."""

from datetime import datetime, timedelta

import pytest

from polybridge import NotFound, Provider, Resource, Timeouts, attr
from polybridge.model import SchemaError
from polybridge.provider import Servicer
from polybridge.v1 import provider_pb2 as pb


def servicer(cls, name="doc"):
    app = Provider("t", version="1.0.0")
    app.resource(name)(cls)
    return Servicer(app)


STATE = b'{"id":"a"}'


class _Base(Resource):
    id: str


def errors(resp):
    return [d.summary for d in resp.diagnostics if d.severity == pb.Diagnostic.SEVERITY_ERROR]


def test_unserialisable_private_state_is_a_diagnostic():
    class Doc(_Base):
        def create(self, ctx):
            ctx.private["at"] = datetime(2026, 1, 1)
            return self

    resp = servicer(Doc).CreateResource(pb.CreateResourceRequest(type="doc", planned=STATE), None)
    assert errors(resp) == ["Invalid private state"]


def test_corrupt_private_state_is_a_diagnostic():
    class Doc(_Base):
        def read(self, ctx):
            return self

    resp = servicer(Doc).ReadResource(pb.ReadResourceRequest(type="doc", state=STATE, private=b"{nope"), None)
    assert errors(resp) == ["Invalid private state"]


def test_not_found_in_delete_means_done():
    class Doc(_Base):
        def delete(self, ctx):
            raise NotFound()

    resp = servicer(Doc).DeleteResource(pb.DeleteResourceRequest(type="doc", prior=STATE), None)
    assert errors(resp) == []


def test_not_found_in_update_is_a_diagnostic():
    class Doc(_Base):
        def update(self, prior, ctx):
            raise NotFound()

    resp = servicer(Doc).UpdateResource(
        pb.UpdateResourceRequest(type="doc", planned=STATE, prior=STATE), None
    )
    assert errors(resp) == ["update: object not found"]


def test_assigning_ctx_private_is_kept_and_not_shared():
    class Doc(_Base):
        def create(self, ctx):
            ctx.private = {"etag": "e1"}
            return self

    svc = servicer(Doc)
    resp = svc.CreateResource(pb.CreateResourceRequest(type="doc", planned=STATE), None)
    assert resp.private == b'{"etag":"e1"}'
    assert "private" not in svc.p.ctx._shared


def test_sets_of_collections_are_rejected():
    class Doc(_Base):
        tags: set[dict[str, str]] | None = None

    with pytest.raises(SchemaError, match="set elements"):
        servicer(Doc).p.schema()


def test_field_named_like_a_method_is_rejected():
    class Doc(_Base):
        read: bool = False

    with pytest.raises(SchemaError, match="taken by the read"):
        servicer(Doc).p.schema()


@pytest.mark.parametrize(
    ("info", "flags"),
    [
        (attr(required=False), (False, True, False)),
        (attr(optional=False), (True, False, False)),
        (attr(required=False, computed=True), (False, False, True)),
        (attr(optional=True, computed=True), (False, True, True)),
    ],
)
def test_one_explicit_flag_infers_the_other(info, flags):
    class Doc(_Base):
        name: str = info

    a = servicer(Doc).p.schema().schema.resources["doc"].block.attributes["name"]
    assert (a.required, a.optional, a.computed) == flags


@pytest.mark.parametrize(
    ("delta", "text"),
    [
        (timedelta(days=12), "1036800s"),
        (timedelta(microseconds=1500), "1500us"),
        (timedelta(minutes=2), "120s"),
    ],
)
def test_timedelta_timeouts_format_exactly(delta, text):
    class Doc(_Base):
        __timeouts__ = Timeouts(create=delta)

    assert servicer(Doc).p.schema().schema.resources["doc"].timeouts.create == text
