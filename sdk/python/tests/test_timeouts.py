from __future__ import annotations

from datetime import timedelta

import pytest

from polybridge import Provider, Resource, SchemaError, Timeouts
from polybridge.provider import Servicer
from polybridge.v1 import provider_pb2 as pb

left: list = []


class Slow(Resource):
    __timeouts__ = Timeouts(create="20m", delete=timedelta(minutes=1, seconds=30))
    name: str

    def create(self, ctx):
        left.append(ctx.time_remaining())


class Fast(Resource):
    name: str


def schema(*classes):
    app = Provider("t")
    for i, c in enumerate(classes):
        app.resource(f"r{i}")(c)
    return app.schema().schema


def test_timeouts_in_schema():
    s = schema(Slow, Fast)
    t = s.resources["r0"].timeouts
    assert (t.create, t.read, t.update, t.delete) == ("20m", "", "", "90s")
    assert not s.resources["r1"].HasField("timeouts")


@pytest.mark.parametrize(
    ("value", "message"),
    [
        (Timeouts(), "set at least one of create, read, update, delete"),
        ({"create": "1m"}, r"must be polybridge.Timeouts\(...\)"),
        (Timeouts(create="20 minutes"), "is not a duration such as"),
        (Timeouts(create=60), "is not a duration such as"),
        (Timeouts(create=timedelta(0)), "must be positive"),
    ],
)
def test_timeouts_errors(value, message):
    cls = type("Bad", (Resource,), {"__annotations__": {"name": "str"}, "__timeouts__": value})
    with pytest.raises(SchemaError, match=message):
        schema(cls)


class FakeRPC:
    def time_remaining(self):
        return 42.0


def test_time_remaining_comes_from_the_call():
    app = Provider("t")
    app.resource("slow")(Slow)
    svc = Servicer(app)
    left.clear()
    svc.CreateResource(pb.CreateResourceRequest(type="slow", planned=b'{"name":"a"}'), FakeRPC())
    svc.CreateResource(pb.CreateResourceRequest(type="slow", planned=b'{"name":"a"}'), None)
    assert left == [42.0, None]
