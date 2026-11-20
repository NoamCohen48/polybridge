from __future__ import annotations

import json
from decimal import Decimal

import pytest
from conftest import Extra, Grant, Meta, Team

from polybridge import Key, Unknown
from polybridge.codec import ValueError_, decode, encode
from polybridge.v1 import provider_pb2 as pb


def path(*steps):
    p = pb.Path()
    for s in steps:
        if isinstance(s, Key):
            p.steps.add(key=str(s))
        elif isinstance(s, int):
            p.steps.add(index=s)
        else:
            p.steps.add(attribute=s)
    return p


FULL = {
    "name": "core",
    "size": 3,
    "ratio": 0.5,
    "budget": "12345678901234567890.25",
    "active": True,
    "tags": {"env": "dev"},
    "members": ["a", "b"],
    "meta": {"owner": "me", "written_at": "t"},
    "extras": [{"name": "x", "content": "c", "id": "i"}],
    "grants": [{"user": "u", "access": "r"}],
    "envs": {"prod": {"user": "p", "access": "rw"}},
    "id": "team-core",
}


def test_decode_types():
    t = decode(Team, json.dumps(FULL).encode())
    assert t.size == 3 and isinstance(t.size, int)
    assert t.ratio == 0.5
    assert t.budget == Decimal("12345678901234567890.25")
    assert t.members == {"a", "b"}
    assert t.meta == Meta(owner="me", written_at="t")
    assert t.extras == [Extra(name="x", content="c", id="i")]
    assert t.grants == {Grant(user="u", access="r")}
    assert t.envs == {"prod": Grant(user="p", access="rw")}


def test_round_trip():
    t = decode(Team, json.dumps(FULL).encode())
    assert json.loads(encode(t, Team)) == FULL


def test_unknown_paths():
    data = {**FULL, "id": None, "extras": [{"name": "x", "content": "c", "id": None}], "tags": {"env": None}}
    t = decode(
        Team, json.dumps(data).encode(), [path("id"), path("extras", 0, "id"), path("tags", Key("env"))]
    )
    assert t.id is Unknown
    assert t.extras[0].id is Unknown
    assert t.tags["env"] is Unknown
    assert t.size == 3


def test_unknown_left_in_result_is_an_error():
    t = decode(Team, json.dumps({**FULL, "id": None}).encode(), [path("id")])
    with pytest.raises(ValueError_, match=r"id: is still unknown"):
        encode(t, Team)
    t.id = "set"
    t.extras[0].id = Unknown
    with pytest.raises(ValueError_, match=r"extras\[0\]\.id: is still unknown"):
        encode(t, Team)


def test_big_ints_and_decimals():
    t = Team(name="n", id="i", size=2**60, budget=Decimal("0.1"))
    out = json.loads(encode(t, Team))
    assert out["size"] == str(2**60)
    assert out["budget"] == "0.1"
    assert decode(Team, json.dumps(out).encode()).size == 2**60


def test_int_field_rejects_fractions():
    with pytest.raises(ValueError_, match=r"size: expected a whole number"):
        decode(Team, json.dumps({**FULL, "size": 1.5}).encode())


@pytest.mark.parametrize(
    ("field", "value", "message"),
    [
        ("name", 3, r"name: expected a str"),
        ("active", "yes", r"active: expected a bool"),
        ("size", "3", r"size: expected a number"),
        ("tags", ["x"], r"tags: expected a dict"),
        ("extras", "x", r"extras: expected a list"),
        ("meta", {"owner": "x"}, r"meta: expected a Meta"),
    ],
)
def test_encode_type_errors_name_the_path(field, value, message):
    t = decode(Team, json.dumps(FULL).encode())
    setattr(t, field, value)
    with pytest.raises(ValueError_, match=message):
        encode(t, Team)


def test_sets_encode_deterministically():
    a = Team(name="n", id="i", members={"b", "a", "c"})
    assert json.loads(encode(a, Team))["members"] == ["a", "b", "c"]
