"""Models: typed classes whose annotated fields are Terraform attributes.

A Model's fields come from its type annotations. ``attr()`` adds Terraform
flags; without it, ``T | None`` means optional and plain ``T`` means required.
"""

from __future__ import annotations

import dataclasses
import typing
from decimal import Decimal
from types import NoneType, UnionType
from typing import Any, ClassVar, Union, get_args, get_origin

from .v1 import provider_pb2 as pb


class _UnknownType:
    """A value Terraform doesn't know yet (planning). Computed fields of the
    object passed to create()/update() are Unknown until the provider sets them."""

    _instance = None

    def __new__(cls):
        if cls._instance is None:
            cls._instance = super().__new__(cls)
        return cls._instance

    def __repr__(self) -> str:
        return "Unknown"

    def __bool__(self) -> bool:
        raise TypeError("Unknown has no truth value; compare with `is Unknown`")

    def __reduce__(self):
        return (_UnknownType, ())


Unknown: Any = _UnknownType()
"""Sentinel for values that are unknown during planning. Test with ``x is Unknown``."""

_MISSING = object()


@dataclasses.dataclass
class FieldInfo:
    required: bool | None = None
    optional: bool | None = None
    computed: bool = False
    sensitive: bool = False
    description: str = ""
    deprecated: str = ""
    requires_replace: bool = False
    use_state_for_unknown: bool = False
    default: Any = None


def attr(
    *,
    required: bool | None = None,
    optional: bool | None = None,
    computed: bool = False,
    sensitive: bool = False,
    description: str = "",
    deprecated: str = "",
    requires_replace: bool = False,
    use_state_for_unknown: bool = False,
    default: Any = None,
) -> Any:
    """Declare Terraform flags for a field.

    - ``required`` / ``optional``: inferred from the annotation when omitted
      (``T | None`` is optional, ``T`` is required), unless ``computed=True``.
    - ``computed``: the provider sets the value. Combine with ``optional=True``
      for values the user may set and the provider fills in otherwise.
    - ``requires_replace``: changing the value replaces the resource.
    - ``use_state_for_unknown``: computed values that don't change after
      creation (ids) keep their prior value in plans instead of becoming unknown.
    - ``default``: the Python value used when constructing the model without
      this field (not a Terraform default).
    """
    return FieldInfo(
        required,
        optional,
        computed,
        sensitive,
        description,
        deprecated,
        requires_replace,
        use_state_for_unknown,
        default,
    )


@dataclasses.dataclass
class Field:
    name: str
    tp: Any  # the annotation without `| None`
    nullable: bool  # annotation allowed None
    info: FieldInfo
    owner: str  # class name, for messages

    @property
    def flags(self) -> tuple[bool, bool, bool]:
        """(required, optional, computed) after inference."""
        i = self.info
        if i.required is not None or i.optional is not None:
            return bool(i.required), bool(i.optional), i.computed
        if i.computed:
            return False, False, True
        return (not self.nullable), self.nullable, False


class SchemaError(TypeError):
    """A model can't be turned into a Terraform schema."""


def strip_optional(tp: Any) -> tuple[Any, bool]:
    origin = get_origin(tp)
    if origin in (Union, UnionType):
        args = [a for a in get_args(tp) if a is not NoneType]
        if len(args) != len(get_args(tp)):
            if len(args) == 1:
                return args[0], True
            raise SchemaError(f"unions are not supported: {tp}")
        raise SchemaError(f"unions are not supported: {tp}")
    return tp, False


class Model:
    """Base class for provider config, resources, data sources and nested objects."""

    __polybridge_fields__: ClassVar[dict[str, Field] | None] = None

    def __init__(self, **values: Any) -> None:
        fields = type(self)._fields()
        for name in values:
            if name not in fields:
                raise TypeError(f"{type(self).__name__} has no attribute {name!r}")
        for name, f in fields.items():
            value = values.get(name, _MISSING)
            if value is _MISSING:
                d = f.info.default
                value = d() if callable(d) else d
            object.__setattr__(self, name, value)

    @classmethod
    def _fields(cls) -> dict[str, Field]:
        if cls.__dict__.get("__polybridge_fields__") is None:
            try:
                hints = typing.get_type_hints(cls)
            except NameError as e:
                raise SchemaError(
                    f"{cls.__name__}: cannot resolve annotation ({e}). "
                    "Define nested models before they are used, at module level."
                ) from e
            fields: dict[str, Field] = {}
            for name, hint in hints.items():
                if name.startswith("_") or get_origin(hint) is ClassVar:
                    continue
                raw = getattr(cls, name, _MISSING)
                info = (
                    raw if isinstance(raw, FieldInfo) else FieldInfo(default=None if raw is _MISSING else raw)
                )
                tp, nullable = strip_optional(hint)
                fields[name] = Field(name, tp, nullable, info, cls.__name__)
            cls.__polybridge_fields__ = fields
        return cls.__dict__["__polybridge_fields__"]

    def _values(self) -> tuple:
        return tuple(_hashable(getattr(self, n)) for n in type(self)._fields())

    def __eq__(self, other: object) -> bool:
        return type(other) is type(self) and other._values() == self._values()  # type: ignore[attr-defined]

    def __hash__(self) -> int:
        return hash((type(self), self._values()))

    def __repr__(self) -> str:
        parts = ", ".join(f"{n}={getattr(self, n)!r}" for n in type(self)._fields())
        return f"{type(self).__name__}({parts})"


def _hashable(v: Any) -> Any:
    if isinstance(v, list):
        return tuple(_hashable(x) for x in v)
    if isinstance(v, (set, frozenset)):
        return frozenset(_hashable(x) for x in v)
    if isinstance(v, dict):
        return frozenset((k, _hashable(x)) for k, x in v.items())
    return v


def is_model(tp: Any) -> bool:
    return isinstance(tp, type) and issubclass(tp, Model)


# ---------------------------------------------------------------- schema

_PRIMITIVES = {
    str: pb.Type.PRIMITIVE_STRING,
    bool: pb.Type.PRIMITIVE_BOOL,
    int: pb.Type.PRIMITIVE_NUMBER,
    float: pb.Type.PRIMITIVE_NUMBER,
    Decimal: pb.Type.PRIMITIVE_NUMBER,
}


def _collection(tp: Any) -> tuple[str, Any] | None:
    """('list'|'set'|'map', element type) for collection annotations."""
    if tp in (list, set, frozenset, dict):
        raise SchemaError(f"{tp.__name__} needs an element type, e.g. {tp.__name__}[str]")
    origin = get_origin(tp)
    args = get_args(tp)
    if origin is list:
        return "list", _one_arg(tp, args)
    if origin in (set, frozenset):
        return "set", _one_arg(tp, args)
    if origin is dict:
        if len(args) != 2 or args[0] is not str:
            raise SchemaError(f"maps must be dict[str, T], got {tp}")
        return "map", args[1]
    return None


def _one_arg(tp: Any, args: tuple) -> Any:
    if len(args) != 1:
        raise SchemaError(f"{tp} needs an element type, e.g. list[str]")
    return args[0]


def wire_type(tp: Any, where: str) -> pb.Type:
    """The wire Type for a non-nested annotation."""
    if tp in _PRIMITIVES:
        return pb.Type(primitive=_PRIMITIVES[tp])
    coll = _collection(tp)
    if coll:
        kind, elem = coll
        if is_model(elem):
            raise SchemaError(
                f"{where}: models are only allowed directly as a field type, "
                f"list[Model], set[Model] or dict[str, Model], not inside {tp}"
            )
        return pb.Type(**{kind: wire_type(elem, where)})
    if is_model(tp):
        raise SchemaError(f"{where}: nested model {tp.__name__} is only allowed at field level")
    raise SchemaError(
        f"{where}: unsupported type {tp!r}. Use str, int, float, Decimal, bool, "
        "list[T], set[T], dict[str, T] or a Model"
    )


_NESTING = {
    "list": pb.NestedAttributes.NESTING_LIST,
    "set": pb.NestedAttributes.NESTING_SET,
    "map": pb.NestedAttributes.NESTING_MAP,
}


def nested_of(tp: Any) -> tuple[int, type[Model]] | None:
    """(nesting, model) when the annotation is a nested attribute."""
    if is_model(tp):
        return pb.NestedAttributes.NESTING_SINGLE, tp
    coll = _collection(tp)
    if coll and is_model(coll[1]):
        return _NESTING[coll[0]], coll[1]
    return None


def block(model: type[Model]) -> pb.Block:
    return pb.Block(attributes={f.name: attribute(f) for f in model._fields().values()})


def attribute(f: Field) -> pb.Attribute:
    req, opt, comp = f.flags
    i = f.info
    common = dict(
        required=req,
        optional=opt,
        computed=comp,
        sensitive=i.sensitive,
        description=i.description,
        deprecation_message=i.deprecated,
        plan=pb.PlanHints(requires_replace=i.requires_replace, use_state_for_unknown=i.use_state_for_unknown),
    )
    where = f"{f.owner}.{f.name}"
    n = nested_of(f.tp)
    if n:
        nesting, model = n
        return pb.Attribute(
            nested=pb.NestedAttributes(nesting=nesting, attributes=block(model).attributes), **common
        )
    return pb.Attribute(type=wire_type(f.tp, where), **common)
