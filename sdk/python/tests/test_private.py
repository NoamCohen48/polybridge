from __future__ import annotations

import json

from polybridge import Context, Provider, Resource
from polybridge.provider import Servicer
from polybridge.v1 import provider_pb2 as pb

seen: list = []


class Doc(Resource):
    name: str

    def create(self, ctx):
        ctx.private["etag"] = "v1"

    def read(self, ctx):
        seen.append(dict(ctx.private))
        if self.name == "forget":
            ctx.private.clear()

    def update(self, prior, ctx):
        ctx.private["etag"] = ctx.private["etag"] + "+"

    def delete(self, ctx):
        seen.append(dict(ctx.private))


def servicer() -> Servicer:
    app = Provider("t")
    app.resource("doc")(Doc)
    return Servicer(app)


def test_private_round_trip():
    svc = servicer()
    state = b'{"name":"a"}'
    created = svc.CreateResource(pb.CreateResourceRequest(type="doc", planned=state), None)
    assert not created.diagnostics
    assert json.loads(created.private) == {"etag": "v1"}

    seen.clear()
    read = svc.ReadResource(pb.ReadResourceRequest(type="doc", state=state, private=created.private), None)
    assert seen == [{"etag": "v1"}]
    assert read.private == created.private

    updated = svc.UpdateResource(
        pb.UpdateResourceRequest(type="doc", prior=state, planned=state, private=read.private), None
    )
    assert json.loads(updated.private) == {"etag": "v1+"}

    svc.DeleteResource(pb.DeleteResourceRequest(type="doc", prior=state, private=updated.private), None)
    assert seen[-1] == {"etag": "v1+"}


def test_empty_private_clears_and_errors_keep():
    svc = servicer()
    read = svc.ReadResource(
        pb.ReadResourceRequest(type="doc", state=b'{"name":"forget"}', private=b'{"etag":"x"}'), None
    )
    assert read.HasField("private") and read.private == b""  # sent, empty: the shim removes it

    req = pb.UpdateResourceRequest(type="doc", prior=b"{}", planned=b'{"name":"a"}')
    failed = svc.UpdateResource(req, None)
    assert failed.diagnostics  # KeyError: no etag
    assert not failed.HasField("private")  # unset: the shim keeps what is stored


def test_bare_context_has_private_state():
    # Unit tests call resource methods with Context(); private state must exist there too.
    ctx = Context()
    assert ctx.private == {}
    ctx.private["etag"] = "x"
    assert Context().private == {}
