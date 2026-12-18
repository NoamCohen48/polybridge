import json
from decimal import Decimal

import pytest

from polybridge import Provider, Resource, SchemaError
from polybridge.provider import Servicer
from polybridge.v1 import provider_pb2 as pb


class Record(Resource):
    total: Decimal


def test_upgrade_from_an_older_schema_without_number_rounding():
    app = Provider("example")

    def upgrade(state):
        return {"total": state["old_total"]}

    app.resource("record", schema_version=2, state_upgraders={0: upgrade})(Record)
    schema = app.schema().schema.resources["record"]
    assert schema.version == 2
    assert list(schema.state_upgrade_versions) == [0]

    request = pb.UpgradeResourceStateRequest(
        type="record", prior_version=0, prior_state=b'{"old_total":12345678901234567890.125}'
    )
    result = Servicer(app).UpgradeResourceState(request, None)
    assert not result.diagnostics
    assert json.loads(result.state) == {"total": "12345678901234567890.125"}

    request.prior_version = 1
    result = Servicer(app).UpgradeResourceState(request, None)
    assert "does not support upgrading state from version 1" in result.diagnostics[0].summary
    assert not result.state


def test_upgrader_must_target_a_newer_schema():
    with pytest.raises(SchemaError, match="below 1"):
        Provider("example").resource("record", schema_version=1, state_upgraders={1: lambda state: state})
