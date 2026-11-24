"""Declarative validators, checked by the PolyBridge shim at validate/plan time.

They are part of the schema, so Terraform reports bad values before any
provider code runs, and null or unknown values are skipped automatically.

    from polybridge import validators as v

    class Rule(Model):
        name: str = attr(validate=[v.length(1, 64), v.matches(r"^[a-z][a-z0-9-]*$", "must be lowercase")])
        port: int = attr(validate=v.between(1, 65535))
        protocol: str = attr(validate=v.one_of("tcp", "udp"))

Prefer the module alias over importing the functions: inside a class body, a
field named ``size`` or ``length`` would shadow the function.

Rules across top-level attributes go in ``__rules__`` on a resource, data
source or provider config class:

    class Bucket(Resource):
        __rules__ = (v.exactly_one_of("name", "name_prefix"),)

For anything else, define ``validate(self, ctx)`` on the class (see Resource).
"""

from __future__ import annotations

from decimal import Decimal

from .v1 import provider_pb2 as pb

Number = int | float | Decimal | str


def _bounds(what: str, lo: int | None, hi: int | None) -> dict[str, int]:
    if lo is None and hi is None:
        raise ValueError(f"{what}() needs min, max or both")
    for b in (lo, hi):
        if b is not None and (not isinstance(b, int) or isinstance(b, bool) or b < 0):
            raise ValueError(f"{what}() bounds must be non-negative ints, got {b!r}")
    if lo is not None and hi is not None and lo > hi:
        raise ValueError(f"{what}(): min {lo} is greater than max {hi}")
    return {k: v for k, v in (("min", lo), ("max", hi)) if v is not None}


def length(min: int | None = None, max: int | None = None) -> pb.Validator:
    """Strings: length in characters, inclusive. ``length(1)``, ``length(max=64)``."""
    return pb.Validator(length=pb.Validator.Length(**_bounds("length", min, max)))


def matches(regex: str, message: str = "") -> pb.Validator:
    """Strings: must match ``regex`` (RE2 syntax, so no backreferences or
    lookarounds; unanchored, so use ``^...$``). ``message`` replaces the
    default "must match the regular expression ..." text."""
    return pb.Validator(pattern=pb.Validator.Pattern(regex=regex, message=message))


def one_of(*values: str) -> pb.Validator:
    """Strings: must be one of ``values``."""
    if not values or not all(isinstance(v, str) for v in values):
        raise ValueError("one_of() needs one or more strings")
    return pb.Validator(one_of=pb.Validator.OneOf(values=values))


def _decimal(what: str, v: Number | None) -> str:
    if v is None:
        return ""
    if isinstance(v, bool) or not isinstance(v, (int, float, Decimal, str)):
        raise ValueError(f"between() {what} must be a number, got {v!r}")
    try:
        d = Decimal(str(v))
    except ArithmeticError:
        raise ValueError(f"between() {what} {v!r} is not a number") from None
    if not d.is_finite():
        raise ValueError(f"between() {what} must be finite, got {v!r}")
    return format(d, "f")


def between(min: Number | None = None, max: Number | None = None) -> pb.Validator:
    """Numbers: inclusive range. ``between(1, 65535)``, ``between(min=0)``."""
    lo, hi = _decimal("min", min), _decimal("max", max)
    if not lo and not hi:
        raise ValueError("between() needs min, max or both")
    if lo and hi and Decimal(lo) > Decimal(hi):
        raise ValueError(f"between(): min {lo} is greater than max {hi}")
    return pb.Validator(range=pb.Validator.Range(min=lo, max=hi))


def integer() -> pb.Validator:
    """Numbers: must be whole. Added automatically to ``int`` fields."""
    return pb.Validator(integer=pb.Validator.Integer())


def size(min: int | None = None, max: int | None = None) -> pb.Validator:
    """Lists, sets and maps (nested ones too): number of elements, inclusive."""
    return pb.Validator(size=pb.Validator.Size(**_bounds("size", min, max)))


# ---------------------------------------------------------------- rules


def _rule(kind: int, names: tuple[str, ...]) -> pb.ConfigRule:
    if len(names) < 2 or not all(isinstance(n, str) for n in names):
        raise ValueError("config rules need two or more attribute names")
    return pb.ConfigRule(kind=kind, attributes=names)


def conflicting(*names: str) -> pb.ConfigRule:
    """At most one of these attributes may be set."""
    return _rule(pb.ConfigRule.KIND_CONFLICTING, names)


def required_together(*names: str) -> pb.ConfigRule:
    """Set all of these attributes or none of them."""
    return _rule(pb.ConfigRule.KIND_REQUIRED_TOGETHER, names)


def at_least_one_of(*names: str) -> pb.ConfigRule:
    """One or more of these attributes must be set."""
    return _rule(pb.ConfigRule.KIND_AT_LEAST_ONE_OF, names)


def exactly_one_of(*names: str) -> pb.ConfigRule:
    """Exactly one of these attributes must be set."""
    return _rule(pb.ConfigRule.KIND_EXACTLY_ONE_OF, names)


__all__ = [
    "at_least_one_of",
    "between",
    "conflicting",
    "exactly_one_of",
    "integer",
    "length",
    "matches",
    "one_of",
    "required_together",
    "size",
]
