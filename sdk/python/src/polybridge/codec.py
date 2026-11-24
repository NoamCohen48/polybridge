"""Wire values (JSON + unknown paths) <-> typed Python models."""

from __future__ import annotations

import json
import math
from decimal import Decimal, InvalidOperation
from typing import Any

from .model import Field, Model, Unknown, _collection, is_model
from .v1 import provider_pb2 as pb

MAX_SAFE_INT = 2**53

PathT = tuple[str | int, ...]


class Key(str):
    """A map key in a diagnostic path, e.g. ``("tags", Key("env"))``."""


class ValueError_(ValueError):
    """A value doesn't match the schema. ``path`` says where."""

    def __init__(self, path: PathT, message: str) -> None:
        super().__init__(f"{format_path(path)}: {message}")
        self.path = path
        self.message = message


def format_path(path: PathT) -> str:
    out = ""
    for step in path:
        if isinstance(step, Key):
            out += f'["{step}"]'
        elif isinstance(step, int):
            out += f"[{step}]"
        else:
            out += ("." if out else "") + step
    return out or "(root)"


def to_pb_path(path: PathT) -> pb.Path:
    p = pb.Path()
    for step in path:
        if isinstance(step, Key):
            p.steps.add(key=str(step))
        elif isinstance(step, int):
            p.steps.add(index=step)
        else:
            p.steps.add(attribute=step)
    return p


# ---------------------------------------------------------------- decode


def _apply_unknown(data: Any, paths: list[pb.Path]) -> Any:
    """Replace the values at `paths` with Unknown (they arrive as null)."""
    for p in paths:
        steps = list(p.steps)
        if not steps:
            return Unknown
        node = data
        for i, s in enumerate(steps):
            which = s.WhichOneof("step")
            key = s.attribute if which == "attribute" else s.key if which == "key" else s.index
            last = i == len(steps) - 1
            try:
                if last:
                    node[key] = Unknown
                else:
                    node = node[key]
            except (KeyError, IndexError, TypeError):
                break  # path points inside a null/unknown parent: already covered
    return data


def decode(model: type[Model], raw: bytes, unknown: list[pb.Path] | None = None) -> Model:
    data = json.loads(raw or b"null")
    if data is None:
        data = {}
    if unknown:
        data = _apply_unknown(data, list(unknown))
    return _decode_model(model, data, ())


def _decode_model(model: type[Model], data: Any, path: PathT) -> Model:
    if not isinstance(data, dict):
        raise ValueError_(path, f"expected an object for {model.__name__}")
    values = {}
    for name, f in model._fields().items():
        values[name] = _decode(f, f.tp, data.get(name), (*path, name))
    return model(**values)


def _decode(f: Field, tp: Any, v: Any, path: PathT) -> Any:
    if v is None or v is Unknown:
        return v
    if is_model(tp):
        return _decode_model(tp, v, path)
    coll = _collection(tp)
    if coll:
        kind, elem = coll
        if kind == "map":
            return {k: _decode(f, elem, x, (*path, Key(k))) for k, x in v.items()}
        items = [_decode(f, elem, x, (*path, i)) for i, x in enumerate(v)]
        return set(items) if kind == "set" else items
    if tp is bool or tp is str:
        return v
    if tp in (int, float, Decimal):
        try:
            d = Decimal(str(v))
        except InvalidOperation:
            raise ValueError_(path, f"invalid number {v!r}") from None
        if tp is int:
            if d != d.to_integral_value():
                raise ValueError_(path, f"expected a whole number, got {v}")
            return int(d)
        return float(d) if tp is float else d
    return v


# ---------------------------------------------------------------- encode


def encode(obj: Model, model: type[Model]) -> bytes:
    """Encode a fully known value (state)."""
    if not isinstance(obj, model):
        raise TypeError(f"expected a {model.__name__}, got {type(obj).__name__}")
    return json.dumps(_encode_model(obj, (), None), separators=(",", ":")).encode()


def encode_plan(obj: Model, model: type[Model]) -> tuple[bytes, list[pb.Path]]:
    """Encode a plan: ``Unknown`` values become null and are returned as paths."""
    if not isinstance(obj, model):
        raise TypeError(f"expected a {model.__name__}, got {type(obj).__name__}")
    unknown: list[PathT] = []
    data = json.dumps(_encode_model(obj, (), unknown), separators=(",", ":")).encode()
    return data, [to_pb_path(p) for p in unknown]


# `unknown` is None when Unknown is an error (state), else the list collecting
# the paths of Unknown values (plans).


def _encode_model(obj: Any, path: PathT, unknown: list[PathT] | None) -> dict:
    out = {}
    for name, f in type(obj)._fields().items():
        out[name] = _encode(f.tp, getattr(obj, name), (*path, name), unknown)
    return out


def _encode(tp: Any, v: Any, path: PathT, unknown: list[PathT] | None) -> Any:
    if v is None:
        return None
    if v is Unknown:
        if unknown is None:
            raise ValueError_(path, "is still unknown; set it before returning")
        unknown.append(path)
        return None
    if is_model(tp):
        if not isinstance(v, tp):
            raise ValueError_(path, f"expected a {tp.__name__}, got {type(v).__name__}")
        return _encode_model(v, path, unknown)
    coll = _collection(tp)
    if coll:
        kind, elem = coll
        if kind == "map":
            if not isinstance(v, dict):
                raise ValueError_(path, f"expected a dict, got {type(v).__name__}")
            return {str(k): _encode(elem, x, (*path, Key(str(k))), unknown) for k, x in v.items()}
        if kind == "list":
            if not isinstance(v, (list, tuple)):
                raise ValueError_(path, f"expected a list, got {type(v).__name__}")
            return [_encode(elem, x, (*path, i), unknown) for i, x in enumerate(v)]
        if not isinstance(v, (set, frozenset, list, tuple)):
            raise ValueError_(path, f"expected a set, got {type(v).__name__}")
        # Sets are sent sorted. Unknown paths inside an element are indexes into
        # the sent array, so they follow their element.
        items = []
        for j, x in enumerate(v):
            inner: list[PathT] | None = None if unknown is None else []
            items.append((_encode(elem, x, (*path, j), inner), inner or []))
        items.sort(key=lambda it: json.dumps(it[0], sort_keys=True))
        if unknown is not None:
            n = len(path)
            for i, (_, inner) in enumerate(items):
                unknown.extend((*path, i, *p[n + 1 :]) for p in inner)
        return [x for x, _ in items]
    if tp is str:
        if not isinstance(v, str):
            raise ValueError_(path, f"expected a str, got {type(v).__name__}")
        return v
    if tp is bool:
        if not isinstance(v, bool):
            raise ValueError_(path, f"expected a bool, got {type(v).__name__}")
        return v
    if tp in (int, float, Decimal):
        if isinstance(v, bool) or not isinstance(v, (int, float, Decimal)):
            raise ValueError_(path, f"expected a number, got {type(v).__name__}")
        if isinstance(v, int):
            return v if abs(v) <= MAX_SAFE_INT else str(v)
        if isinstance(v, float):
            if not math.isfinite(v):
                raise ValueError_(path, f"{v} is not a valid Terraform number")
            return v
        return str(v)
    return v
