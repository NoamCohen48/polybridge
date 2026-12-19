"""Models: typed classes whose annotated fields are Terraform attributes.

A Model's fields come from its type annotations. ``attr()`` adds Terraform
flags; without it, ``T | None`` means optional and plain ``T`` means required.
"""

from __future__ import annotations

import copy
import dataclasses
import json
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
    validators: tuple[pb.Validator, ...] = ()
    element_validators: tuple[pb.Validator, ...] = ()


Checks = pb.Validator | list[pb.Validator] | tuple[pb.Validator, ...]


def _checks(arg: str, value: Checks) -> tuple[pb.Validator, ...]:
    vs = (value,) if isinstance(value, pb.Validator) else tuple(value)
    for v in vs:
        if not isinstance(v, pb.Validator):
            raise TypeError(f"attr({arg}=...) takes polybridge.validators checks, got {v!r}")
    return vs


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
    validate: Checks = (),
    validate_each: Checks = (),
) -> Any:
    """Declare Terraform flags for a field.

    - ``required`` / ``optional``: inferred from the annotation when omitted
      (``T | None`` is optional, ``T`` is required), unless ``computed=True``.
    - ``computed``: the provider sets the value. Combine with ``optional=True``
      for values the user may set and the provider fills in otherwise.
    - ``requires_replace``: changing the value replaces the resource.
    - ``use_state_for_unknown``: computed values that don't change after
      creation (ids) keep their prior value in plans instead of becoming unknown.
    - ``default``: the Terraform default, used when the configuration leaves
      the field null; the plan shows it. ``port: int = 80`` is shorthand for
      ``attr(default=80)``. A field with a default is optional (and, in
      resources, computed). Also used when constructing the model in Python.
      Not allowed in data sources, and only on top-level provider config fields.
    - ``validate``: one or more checks from ``polybridge.validators``
      (``length``, ``matches``, ``one_of``, ``between``, ``size``), enforced by
      the shim at plan time. ``int`` fields also get a whole-number check.
    - ``validate_each``: checks on every element of a ``list``, ``set`` or
      ``dict`` of ``str`` or numbers, e.g. ``tags: dict[str, str] =
      attr(validate_each=v.length(max=64))``. Errors name the element.
      ``list[int]`` and friends get the whole-number check on each element.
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
        _checks("validate", validate),
        _checks("validate_each", validate_each),
    )


@dataclasses.dataclass
class Field:
    name: str
    tp: Any  # the annotation without `| None`
    nullable: bool  # annotation allowed None
    info: FieldInfo
    owner: str  # class name, for messages

    @property
    def has_default(self) -> bool:
        return self.info.default is not None

    @property
    def flags(self) -> tuple[bool, bool, bool]:
        """(required, optional, computed) after inference."""
        i = self.info
        if self.has_default:
            return False, True, i.computed
        req, opt = i.required, i.optional
        if req is None and opt is None:
            if i.computed:
                return False, False, True
            return (not self.nullable), self.nullable, False
        # One flag given explicitly: infer the other from it, so attr(required=False)
        # means optional and attr(optional=False) means required (unless computed).
        if req is None:
            req = not opt and not i.computed
        if opt is None:
            opt = not req and not i.computed
        return bool(req), bool(opt), i.computed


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
                value = copy.deepcopy(f.info.default)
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
                if any(callable(b.__dict__.get(name)) for b in cls.__mro__[1:]):
                    raise SchemaError(
                        f"{cls.__name__}.{name}: the name is taken by the {name}() method; rename the field"
                    )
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
        if kind == "set" and _collection(elem):
            raise SchemaError(f"{where}: set elements must be str, int, float, Decimal or bool, not {elem}")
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


Kind = typing.Literal["resource", "data_source", "provider"]


def block(model: type[Model], kind: Kind = "resource") -> pb.Block:
    """The root block of a resource, data source or provider config, with its rules."""
    fields = model._fields()
    rules = list(model.__dict__.get("__rules__", ()))
    for r in rules:
        if not isinstance(r, pb.ConfigRule):
            raise SchemaError(
                f"{model.__name__}.__rules__ takes rules from polybridge.validators "
                f"(conflicting, exactly_one_of, ...), got {r!r}"
            )
        for n in r.attributes:
            if n not in fields:
                raise SchemaError(f"{model.__name__}.__rules__: no field {n!r}")
            req, opt, _ = fields[n].flags
            if not (req or opt):
                raise SchemaError(
                    f"{model.__name__}.__rules__: {n} is computed-only, so it is never configured"
                )
    return pb.Block(attributes=_attributes(model, kind, top=True), rules=rules)


def _attributes(model: type[Model], kind: Kind, top: bool) -> dict[str, pb.Attribute]:
    return {f.name: attribute(f, kind, top) for f in model._fields().values()}


def _default(f: Field, kind: Kind, top: bool) -> bytes:
    """The default as wire JSON, checked against the field's type."""
    if not f.has_default:
        return b""
    where = f"{f.owner}.{f.name}"
    if f.info.required:
        raise SchemaError(f"{where}: a field with a default cannot be required")
    if kind == "data_source":
        raise SchemaError(f"{where}: data source fields cannot have a default")
    if kind == "provider" and not top:
        raise SchemaError(f"{where}: provider config defaults are only supported on top-level fields")
    if f.info.default is Unknown:
        raise SchemaError(f"{where}: the default cannot be Unknown")
    from .codec import ValueError_, _encode  # codec imports this module

    try:
        return json.dumps(_encode(f.tp, f.info.default, (), None), separators=(",", ":")).encode()
    except ValueError_ as e:
        raise SchemaError(f"{where}: invalid default {f.info.default!r}: {e.message}") from None


def _check_kinds(where: str, vs: list[pb.Validator], tp: Any, is_collection: bool, what: str) -> None:
    is_number = tp in (int, float, Decimal)
    for v in vs:
        kind = v.WhichOneof("kind")
        ok = {
            "length": tp is str,
            "pattern": tp is str,
            "one_of": tp is str,
            "range": is_number,
            "integer": is_number,
            "size": is_collection,
        }.get(kind, False)
        if not ok:
            name = "matches" if kind == "pattern" else "between" if kind == "range" else kind
            raise SchemaError(f"{where}: {name}() does not apply to {what}{_type_name(tp)}")


def _with_integer(vs: list[pb.Validator], tp: Any) -> list[pb.Validator]:
    if tp is int and not any(v.WhichOneof("kind") == "integer" for v in vs):
        return [pb.Validator(integer=pb.Validator.Integer()), *vs]
    return vs


def _validators(f: Field, nested: bool) -> tuple[list[pb.Validator], list[pb.Validator]]:
    """The field's validators and element validators."""
    where = f"{f.owner}.{f.name}"
    req, opt, _ = f.flags
    vs, evs = list(f.info.validators), list(f.info.element_validators)
    if (vs or evs) and not (req or opt):
        raise SchemaError(f"{where}: validators only apply to fields users can set, not computed-only ones")
    coll = None if nested else _collection(f.tp)
    _check_kinds(where, vs, f.tp, (nested and not is_model(f.tp)) or coll is not None, "")
    elem = coll[1] if coll else None
    if evs:
        if elem not in (str, int, float, Decimal):
            raise SchemaError(
                f"{where}: validate_each applies to lists, sets and dicts of str or numbers, "
                f"not {_type_name(f.tp)}"
            )
        _check_kinds(where, evs, elem, False, "elements of type ")
    if not (req or opt):
        return vs, evs
    return _with_integer(vs, f.tp), _with_integer(evs, elem)


def _type_name(tp: Any) -> str:
    return getattr(tp, "__name__", None) or str(tp)


def attribute(f: Field, kind: Kind = "resource", top: bool = True) -> pb.Attribute:
    req, opt, comp = f.flags
    i = f.info
    default = _default(f, kind, top)
    if default and kind == "resource":
        comp = True  # Terraform requires computed for attributes with a default
    common = dict(
        required=req,
        optional=opt,
        computed=comp,
        sensitive=i.sensitive,
        description=i.description,
        deprecation_message=i.deprecated,
        plan=pb.PlanHints(requires_replace=i.requires_replace, use_state_for_unknown=i.use_state_for_unknown),
        default_value=default,
    )
    where = f"{f.owner}.{f.name}"
    n = nested_of(f.tp)
    common["validators"], common["element_validators"] = _validators(f, nested=n is not None)
    if n:
        nesting, model = n
        if model.__dict__.get("__rules__"):
            raise SchemaError(
                f"{model.__name__}.__rules__: rules only apply to resource, data source "
                "and provider config classes, not nested models"
            )
        return pb.Attribute(
            nested=pb.NestedAttributes(nesting=nesting, attributes=_attributes(model, kind, top=False)),
            **common,
        )
    return pb.Attribute(type=wire_type(f.tp, where), **common)
