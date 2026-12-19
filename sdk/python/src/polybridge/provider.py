"""Provider, Resource and DataSource: the authoring API, plus the gRPC server."""

from __future__ import annotations

import asyncio
import contextlib
import dataclasses
import importlib.metadata
import inspect
import json
import os
import re
import signal
import sys
import threading
import traceback
from collections.abc import Awaitable, Callable, Mapping
from concurrent import futures
from datetime import timedelta
from decimal import Decimal
from typing import Any, TypeVar

import grpc
from google.protobuf import json_format

from .codec import PathT, ValueError_, decode, encode, encode_plan, to_pb_path
from .model import Model, SchemaError, block
from .v1 import provider_pb2 as pb
from .v1 import provider_pb2_grpc as rpc

PROTOCOL_VERSION = "1.0"

M = TypeVar("M", bound=type[Model])
State = dict[str, Any]
StateUpgrader = Callable[[State], State | Awaitable[State]]


# ---------------------------------------------------------------- errors


class ProviderError(Exception):
    """Raise to report an error diagnostic to the Terraform user.

    ``attribute`` points at the attribute it's about: ``"path"``,
    ``("extra_files", 0, "name")`` or ``("tags", Key("env"))``.
    """

    def __init__(self, summary: str, detail: str = "", attribute: str | PathT | None = None) -> None:
        super().__init__(summary)
        self.summary = summary
        self.detail = detail
        self.attribute = attribute


class NotFound(Exception):
    """Raise from Resource.read() when the remote object no longer exists.
    Terraform removes it from state and plans to create it again."""


def _path(attribute: str | PathT) -> pb.Path:
    return to_pb_path((attribute,) if isinstance(attribute, str) else tuple(attribute))


def _diag(
    severity: int, summary: str, detail: str = "", attribute: str | PathT | None = None
) -> pb.Diagnostic:
    d = pb.Diagnostic(severity=severity, summary=summary, detail=detail)
    if attribute is not None:
        d.attribute.CopyFrom(_path(attribute))
    return d


# ---------------------------------------------------------------- context


_PER_REQUEST = frozenset({"private", "resource_config"})


class Context:
    """Passed to every handler.

    Attributes you set in ``configure`` (``ctx.client = ...``) are shared by all
    later calls. ``ctx.config`` is the provider configuration model.
    """

    def __init__(self, shared: dict[str, Any] | None = None) -> None:
        object.__setattr__(self, "_shared", {} if shared is None else shared)
        object.__setattr__(self, "_diagnostics", [])
        object.__setattr__(self, "_replace", [])
        object.__setattr__(self, "_rpc", None)
        object.__setattr__(self, "private", {})  # replaced per request; {} lets tests build a Context()

    def __getattr__(self, name: str) -> Any:
        try:
            return self._shared[name]
        except KeyError:
            raise AttributeError(
                f"ctx has no attribute {name!r}; set it in the provider's configure() function"
            ) from None

    def __setattr__(self, name: str, value: Any) -> None:
        if name in _PER_REQUEST:
            object.__setattr__(self, name, value)  # belongs to this call, not shared
            return
        self._shared[name] = value

    def warn(self, summary: str, detail: str = "", attribute: str | PathT | None = None) -> None:
        """Show a warning to the Terraform user."""
        self._diagnostics.append(_diag(pb.Diagnostic.SEVERITY_WARNING, summary, detail, attribute))

    def error(self, summary: str, detail: str = "", attribute: str | PathT | None = None) -> None:
        """Report an error and keep going, e.g. to list every problem from ``validate()``.
        The operation fails once the handler returns. Raise ``ProviderError`` to stop at once."""
        self._diagnostics.append(_diag(pb.Diagnostic.SEVERITY_ERROR, summary, detail, attribute))

    def requires_replace(self, *attributes: str | PathT) -> None:
        """From ``plan()``: changing these attributes destroys and recreates the
        resource, e.g. ``ctx.requires_replace(("metadata", "owner"))``."""
        self._replace.extend(_path(a) for a in attributes)

    def time_remaining(self) -> float | None:
        """Seconds until this operation's deadline (from the resource's
        ``__timeouts__`` or the user's ``timeouts`` block), or None if it has
        none. Long-running handlers should stop waiting once it reaches 0."""
        return self._rpc.time_remaining() if self._rpc is not None else None

    def _request(self, rpc_context: Any = None) -> Context:
        """A per-request view: shared attributes, separate diagnostics."""
        ctx = Context(self._shared)
        object.__setattr__(ctx, "_rpc", rpc_context)
        return ctx


# ---------------------------------------------------------------- resources


class Resource(Model):
    """A managed resource. Subclass it, declare fields, implement the lifecycle.

    The object a method is called on *is* the data:

    - ``create(self, ctx)``: ``self`` is the plan. Set computed fields, then
      return ``self`` (or nothing).
    - ``read(self, ctx)``: ``self`` is the stored state. Refresh it from the
      real object and return it; ``raise NotFound()`` if it's gone.
    - ``update(self, prior, ctx)``: ``self`` is the plan, ``prior`` the state.
    - ``delete(self, ctx)``: ``self`` is the state.
    - ``import_(cls, id, ctx)``: optional classmethod; return the object for ``id``.
    - ``plan(self, prior, ctx)``: optional. ``self`` is the proposed plan
      (config plus defaults; computed fields are ``Unknown`` unless
      ``use_state_for_unknown`` kept them), ``prior`` the state or None on
      create, ``ctx.resource_config`` the configuration as written. Set
      computed fields that can be known before apply (the plan then shows
      them, and create/update must produce the same values), set fields to
      ``Unknown`` that will change, and call ``ctx.requires_replace(...)``.
      Only computed fields may change. Return ``self`` (or nothing). It runs
      during plan and apply, not on destroy.
    - ``ctx.private`` (in all of the above): a dict stored with the resource
      but never shown to users, e.g. an etag. Changes made in create, read,
      update and import are saved; plan and delete can only read it.
    - ``__timeouts__``: optional, e.g. ``Timeouts(create="20m",
      delete=timedelta(minutes=5))``. Users can change them in a ``timeouts { ... }``
      block; the call fails once the time is up. Check
      ``ctx.time_remaining()`` in long waits.
    - ``validate(self, ctx)``: optional custom checks beyond ``attr(validate=...)``
      and ``__rules__``. ``self`` is the configuration as written: computed
      fields are None, and values that depend on other resources are
      ``Unknown``, so skip checks on those. It runs during ``validate`` and
      ``plan``, before ``configure``, so ``ctx`` has no shared attributes yet.
      Report problems with ``ctx.error(...)`` (all of them) or ``raise
      ProviderError(...)`` (the first). Provider config models can define it too.
    """

    def create(self, ctx: Context) -> Resource | None:
        raise NotImplementedError(f"{type(self).__name__}.create() is not implemented")

    def read(self, ctx: Context) -> Resource | None:
        return self

    def update(self, prior: Any, ctx: Context) -> Resource | None:
        raise ProviderError(
            f"{type(self).__name__} cannot be updated in place",
            "Implement update(), or mark the changing attributes requires_replace=True.",
        )

    def delete(self, ctx: Context) -> None:
        raise NotImplementedError(f"{type(self).__name__}.delete() is not implemented")


class DataSource(Model):
    """A data source. ``read(self, ctx)``: ``self`` holds the configuration;
    fill in the computed fields and return it. Optional ``validate(self, ctx)``
    as for Resource."""

    def read(self, ctx: Context) -> DataSource | None:
        raise NotImplementedError(f"{type(self).__name__}.read() is not implemented")


def _supports_import(cls: type[Resource]) -> bool:
    return callable(getattr(cls, "import_", None))


Duration = str | timedelta


@dataclasses.dataclass(frozen=True)
class Timeouts:
    """Default timeouts, set as ``__timeouts__ = Timeouts(create="20m")`` on a
    Resource. Durations are strings such as ``"90s"``, ``"20m"`` or
    ``"1h30m"``, or ``timedelta``. Operations left out have no deadline and
    users can't set one."""

    create: Duration | None = None
    read: Duration | None = None
    update: Duration | None = None
    delete: Duration | None = None


def _timeouts_of(cls: type[Resource]) -> pb.Timeouts | None:
    t = cls.__dict__.get("__timeouts__")
    if t is None:
        return None
    if not isinstance(t, Timeouts):
        raise SchemaError(f"{cls.__name__}.__timeouts__ must be polybridge.Timeouts(...), got {t!r}")
    out = pb.Timeouts()
    for op in ("create", "read", "update", "delete"):
        d = getattr(t, op)
        if d is None:
            continue
        if isinstance(d, timedelta):
            if d.total_seconds() <= 0:
                raise SchemaError(f"{cls.__name__}.__timeouts__.{op} must be positive")
            us = d // timedelta(microseconds=1)  # exact, unlike float seconds with :g
            d = f"{us // 1_000_000}s" if us % 1_000_000 == 0 else f"{us}us"
        if not isinstance(d, str) or not _DURATION.fullmatch(d):
            raise SchemaError(
                f"{cls.__name__}.__timeouts__.{op}: {d!r} is not a duration such as '90s', '20m' or '1h30m'"
            )
        setattr(out, op, d)
    if not out.ListFields():
        raise SchemaError(f"{cls.__name__}.__timeouts__: set at least one of create, read, update, delete")
    return out


_DURATION = re.compile(r"(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+")


def _planner_of(cls: type[Resource]) -> Callable[..., Any] | None:
    fn = getattr(cls, "plan", None)
    return fn if callable(fn) else None


def _validator_of(cls: type[Model] | None) -> Callable[..., Any] | None:
    fn = getattr(cls, "validate", None) if cls is not None else None
    return fn if callable(fn) else None


# ---------------------------------------------------------------- provider


class Provider:
    """A provider: a name plus registered resources and data sources.

    >>> app = Provider("hello")
    >>> @app.resource("file")
    ... class File(Resource): ...
    >>> app.serve()

    ``version`` is reported to the shim, which refuses to run when it differs
    from the version Terraform installed. Left out, it is the version of the
    installed distribution that contains the module creating the provider (so
    ``hello-provider==0.3.0`` reports ``0.3.0``); a plain script reports none.
    """

    def __init__(self, name: str, config: type[Model] | None = None, version: str | None = None) -> None:
        self.name = name
        self.config_model = config
        self._version = version
        self._module = _caller_module()
        self.resources: dict[str, type[Resource]] = {}
        self._state_upgrades: dict[str, tuple[int, dict[int, StateUpgrader]]] = {}
        self.data_sources: dict[str, type[DataSource]] = {}
        self._configure: Callable[..., Any] | None = None
        self.ctx = Context()

    @property
    def version(self) -> str | None:
        if self._version is None:
            self._version = _distribution_version(self._module) or ""
        return self._version or None

    # registration -------------------------------------------------------

    def resource(
        self,
        type_name: str,
        *,
        schema_version: int = 0,
        state_upgraders: Mapping[int, StateUpgrader] | None = None,
    ) -> Callable[[M], M]:
        """Register a resource, optionally with functions from prior schema versions to the current one."""
        if type(schema_version) is not int or not 0 <= schema_version < 2**63:
            raise SchemaError("schema_version must be a nonnegative int64")
        upgraders = dict(state_upgraders or {})
        for prior, upgrade in upgraders.items():
            if type(prior) is not int or not 0 <= prior < schema_version:
                raise SchemaError(
                    f"state upgrade version {prior!r} must be nonnegative and below {schema_version}"
                )
            if not callable(upgrade):
                raise SchemaError(f"state upgrader for version {prior} must be callable")

        def register(cls: M) -> M:
            if not issubclass(cls, Resource):
                raise TypeError(f"@resource({type_name!r}): {cls.__name__} must subclass polybridge.Resource")
            self.resources[type_name] = cls
            self._state_upgrades[type_name] = (schema_version, upgraders)
            return cls

        return register

    def data_source(self, type_name: str) -> Callable[[M], M]:
        def register(cls: M) -> M:
            if not issubclass(cls, DataSource):
                raise TypeError(
                    f"@data_source({type_name!r}): {cls.__name__} must subclass polybridge.DataSource"
                )
            self.data_sources[type_name] = cls
            return cls

        return register

    def configure(self, fn: Callable[..., Any]) -> Callable[..., Any]:
        """Register ``fn(config, ctx)``, called once with the provider configuration."""
        self._configure = fn
        return fn

    # schema -------------------------------------------------------------

    def schema(self) -> pb.GetSchemaResponse:
        s = pb.Schema(provider=block(self.config_model, "provider") if self.config_model else pb.Block())
        for name, cls in self.resources.items():
            version, upgraders = self._state_upgrades.get(name, (0, {}))
            s.resources[name].CopyFrom(
                pb.ResourceSchema(
                    version=version,
                    state_upgrade_versions=sorted(upgraders),
                    description=_doc(cls),
                    block=block(cls, "resource"),
                    custom_plan=_planner_of(cls) is not None,
                    timeouts=_timeouts_of(cls),
                )
            )
        for name, cls in self.data_sources.items():
            s.data_sources[name].CopyFrom(
                pb.ResourceSchema(description=_doc(cls), block=block(cls, "data_source"))
            )
        return pb.GetSchemaResponse(
            protocol_version=PROTOCOL_VERSION,
            provider_name=self.name,
            provider_version=self.version or "",
            schema=s,
            capabilities=pb.Capabilities(
                import_resource=any(_supports_import(c) for c in self.resources.values()),
                validate_config=any(
                    _validator_of(c)
                    for c in [self.config_model, *self.resources.values(), *self.data_sources.values()]
                ),
            ),
        )

    # serving ------------------------------------------------------------

    def serve(self) -> None:
        """Run the provider. Started by the PolyBridge shim, which sets $POLYBRIDGE_ADDR.

        ``python provider.py --schema`` prints the schema as JSON instead.
        """
        if "--schema" in sys.argv[1:]:
            print(json_format.MessageToJson(self.schema(), sort_keys=True))
            return
        addr = os.environ.get("POLYBRIDGE_ADDR")
        if not addr:
            sys.exit(
                "POLYBRIDGE_ADDR is not set: this program is started by the PolyBridge shim. "
                "Run it through Terraform/OpenTofu, or pass --schema to print its schema."
            )
        self.schema()  # fail fast on schema errors, before Terraform asks
        stopped = threading.Event()  # set by the stdin watcher
        # A signal handler runs on the main thread, possibly while it holds
        # stopped's lock inside wait(); stopped.set() there would deadlock. So
        # SIGTERM only sets a flag, and the main thread polls it. Installed
        # before listening: the shim may stop us as soon as the socket exists.
        terminated: list[int] = []
        signal.signal(signal.SIGTERM, lambda signum, _: terminated.append(signum))
        server = grpc.server(futures.ThreadPoolExecutor(max_workers=10))
        rpc.add_ProviderServiceServicer_to_server(Servicer(self), server)
        server.add_insecure_port(addr)
        server.start()
        _stop_when_stdin_closes(stopped)
        print(f"polybridge: provider {self.name!r} listening on {addr}", file=sys.stderr, flush=True)
        while not terminated and not stopped.wait(0.2):
            pass
        # Let in-flight calls finish briefly, then exit without joining busy worker
        # threads (a normal exit would wait for them). The wait is bounded in case
        # a handler is stuck, and os._exit runs even if stderr's reader (the
        # shim) is gone and the flush fails.
        try:
            server.stop(grace=1).wait(timeout=2)
            sys.stderr.flush()
        finally:
            os._exit(0)


def _doc(cls: type) -> str:
    return inspect.cleandoc(cls.__dict__.get("__doc__") or "")


def _stop_when_stdin_closes(stopped: threading.Event) -> None:
    """The shim holds our stdin open and never writes to it. EOF means the shim is
    gone (even if it was SIGKILLed, and through uv, npx or docker run -i)."""

    def watch() -> None:
        try:
            while os.read(0, 4096):
                pass
        except OSError:
            return  # no usable stdin: rely on the shim's signals
        stopped.set()

    threading.Thread(target=watch, daemon=True, name="polybridge-stdin-watch").start()


# ---------------------------------------------------------------- gRPC servicer

_loop: asyncio.AbstractEventLoop | None = None
_loop_lock = threading.Lock()


def _run(result: Any, timeout: float | None = None) -> Any:
    """Await coroutines on a shared background loop, so async handlers work.
    A coroutine still running at the operation's deadline is cancelled."""
    if not inspect.isawaitable(result):
        return result
    global _loop
    with _loop_lock:
        if _loop is None:
            _loop = asyncio.new_event_loop()
            threading.Thread(target=_loop.run_forever, daemon=True, name="polybridge-asyncio").start()
    fut = asyncio.run_coroutine_threadsafe(result, _loop)  # type: ignore[arg-type]
    try:
        return fut.result(timeout=None if timeout is None else max(timeout, 0))
    except futures.TimeoutError:
        fut.cancel()
        raise


def _load_private(ctx: Context, raw: bytes) -> None:
    try:
        ctx.private = json.loads(raw) if raw else {}
    except ValueError as e:
        raise ProviderError("Invalid private state", f"The saved private state is not JSON: {e}") from e


def _dump_private(ctx: Context) -> bytes:
    if not ctx.private:
        return b""
    if not isinstance(ctx.private, dict):
        raise ProviderError(
            "Invalid private state", f"ctx.private must be a dict, got {type(ctx.private).__name__}"
        )
    try:
        return json.dumps(ctx.private, separators=(",", ":")).encode()
    except (TypeError, ValueError) as e:
        raise ProviderError("Invalid private state", f"ctx.private must be JSON-serialisable: {e}") from e


class _Failed(Exception):
    def __init__(self, diagnostics: list[pb.Diagnostic]) -> None:
        self.diagnostics = diagnostics


class Servicer(rpc.ProviderServiceServicer):
    """Translates protocol calls into Resource/DataSource method calls."""

    def __init__(self, provider: Provider) -> None:
        self.p = provider

    def _call(self, what: str, fn: Callable[[], Any], ctx: Context) -> Any:
        try:
            return _run(fn(), ctx.time_remaining())
        except (ProviderError, NotFound, _Failed):
            raise
        except ValueError_ as e:
            raise _Failed(
                [
                    *ctx._diagnostics,
                    _diag(pb.Diagnostic.SEVERITY_ERROR, f"{what}: invalid value", e.message, e.path),
                ]
            ) from e
        except Exception as e:
            tb = traceback.format_exc()
            print(tb, file=sys.stderr, flush=True)
            lines = tb.strip().splitlines()
            raise _Failed(
                [
                    *ctx._diagnostics,
                    _diag(
                        pb.Diagnostic.SEVERITY_ERROR,
                        f"{what} failed: {type(e).__name__}: {e}",
                        "\n".join(lines[-12:]),
                    ),
                ]
            ) from e

    def _handle(
        self,
        response_type: type,
        what: str,
        body: Callable[[Context], dict[str, Any]],
        rpc_context: Any = None,
    ) -> Any:
        ctx = self.p.ctx._request(rpc_context)
        try:
            out = body(ctx)
        except _Failed as e:
            return response_type(diagnostics=e.diagnostics)
        except ProviderError as e:
            return response_type(
                diagnostics=[
                    *ctx._diagnostics,
                    _diag(pb.Diagnostic.SEVERITY_ERROR, e.summary, e.detail, e.attribute),
                ]
            )
        except NotFound:
            return response_type(
                diagnostics=[
                    *ctx._diagnostics,
                    _diag(
                        pb.Diagnostic.SEVERITY_ERROR,
                        f"{what}: object not found",
                        "NotFound is only meaningful in a resource's read() and delete().",
                    ),
                ]
            )
        except Exception as e:  # a bug in the SDK or in decoding: report it, don't fail the RPC
            tb = traceback.format_exc()
            print(tb, file=sys.stderr, flush=True)
            return response_type(
                diagnostics=[
                    *ctx._diagnostics,
                    _diag(
                        pb.Diagnostic.SEVERITY_ERROR,
                        f"{what} failed: {type(e).__name__}: {e}",
                        "\n".join(tb.strip().splitlines()[-12:]),
                    ),
                ]
            )
        return response_type(diagnostics=ctx._diagnostics, **out)

    def _resource(self, type_name: str) -> type[Resource]:
        try:
            return self.p.resources[type_name]
        except KeyError:
            raise ProviderError(f"Unknown resource type {type_name!r}") from None

    def _result(self, cls: type[Model], obj: Any, fallback: Model, what: str) -> bytes:
        if obj is None:
            obj = fallback
        if not isinstance(obj, cls):
            raise ProviderError(f"{what} returned {type(obj).__name__}, expected {cls.__name__} or None")
        try:
            return encode(obj, cls)
        except ValueError_ as e:
            raise ProviderError(f"{what} returned an invalid value", e.message, e.path) from e

    # rpc methods ---------------------------------------------------------

    def GetSchema(self, request, context):
        major = request.protocol_version.split(".")[0]
        if major and major != PROTOCOL_VERSION.split(".")[0]:
            return pb.GetSchemaResponse(
                diagnostics=[
                    _diag(
                        pb.Diagnostic.SEVERITY_ERROR,
                        "Protocol version mismatch",
                        f"The shim speaks {request.protocol_version}, this SDK speaks {PROTOCOL_VERSION}.",
                    )
                ]
            )
        return self.p.schema()

    def ConfigureProvider(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cfg = (
                decode(self.p.config_model, request.config, list(request.unknown))
                if self.p.config_model
                else None
            )
            ctx.config = cfg
            ctx.terraform_version = request.terraform_version
            if self.p._configure:
                self._call("configure", lambda: self.p._configure(cfg, ctx), ctx)
            return {}

        return self._handle(pb.ConfigureProviderResponse, "configure", body, context)

    def CreateResource(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._resource(request.type)
            plan = decode(cls, request.planned, list(request.unknown))
            _load_private(ctx, b"")
            what = f"{cls.__name__}.create"
            out = self._call(what, lambda: plan.create(ctx), ctx)
            return {"state": self._result(cls, out, plan, what), "private": _dump_private(ctx)}

        return self._handle(pb.CreateResourceResponse, "create", body, context)

    def ReadResource(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._resource(request.type)
            state = decode(cls, request.state)
            _load_private(ctx, request.private)
            what = f"{cls.__name__}.read"
            try:
                out = self._call(what, lambda: state.read(ctx), ctx)
            except NotFound:
                return {"not_found": True}
            return {"state": self._result(cls, out, state, what), "private": _dump_private(ctx)}

        return self._handle(pb.ReadResourceResponse, "read", body, context)

    def UpdateResource(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._resource(request.type)
            plan = decode(cls, request.planned, list(request.unknown))
            prior = decode(cls, request.prior)
            _load_private(ctx, request.private)
            what = f"{cls.__name__}.update"
            out = self._call(what, lambda: plan.update(prior, ctx), ctx)
            return {"state": self._result(cls, out, plan, what), "private": _dump_private(ctx)}

        return self._handle(pb.UpdateResourceResponse, "update", body, context)

    def DeleteResource(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._resource(request.type)
            prior = decode(cls, request.prior)
            _load_private(ctx, request.private)
            with contextlib.suppress(NotFound):  # already gone: that's what delete wanted
                self._call(f"{cls.__name__}.delete", lambda: prior.delete(ctx), ctx)
            return {}

        return self._handle(pb.DeleteResourceResponse, "delete", body, context)

    def ImportResource(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._resource(request.type)
            if not _supports_import(cls):
                raise ProviderError(
                    f"{cls.__name__} does not support import", "Add an `import_(cls, id, ctx)` classmethod."
                )
            _load_private(ctx, b"")
            what = f"{cls.__name__}.import_"
            out = self._call(what, lambda: cls.import_(request.id, ctx), ctx)  # type: ignore[attr-defined]
            if out is None:
                raise ProviderError(f"{what} returned None", "Return the imported object.")
            return {"state": self._result(cls, out, out, what), "private": _dump_private(ctx)}

        return self._handle(pb.ImportResourceResponse, "import", body, context)

    def UpgradeResourceState(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._resource(request.type)
            _, upgraders = self.p._state_upgrades.get(request.type, (0, {}))
            upgrade = upgraders.get(request.prior_version)
            if upgrade is None:
                raise ProviderError(
                    f"{cls.__name__} does not support upgrading state from version {request.prior_version}"
                )
            try:
                prior = json.loads(request.prior_state, parse_float=Decimal)
            except ValueError as e:
                raise ProviderError("Invalid saved state JSON", str(e)) from e
            if not isinstance(prior, dict):
                raise ProviderError("Expected a saved state object")
            state = self._call("state upgrade", lambda: upgrade(prior), ctx)
            if not isinstance(state, dict):
                raise ProviderError("State upgrader must return a complete state dict")
            try:
                return {"state": json.dumps(state, default=_state_number, allow_nan=False).encode()}
            except (TypeError, ValueError) as e:
                raise ProviderError("State upgrader returned invalid JSON", str(e)) from e

        return self._handle(pb.UpgradeResourceStateResponse, "state upgrade", body, context)

    def PlanResource(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._resource(request.type)
            if _planner_of(cls) is None:
                raise ProviderError(f"{cls.__name__} has no plan() method")
            plan = decode(cls, request.proposed, list(request.proposed_unknown))
            prior = None if json.loads(request.prior or b"null") is None else decode(cls, request.prior)
            config = decode(cls, request.config, list(request.config_unknown))
            ctx.resource_config = config
            _load_private(ctx, request.private)
            what = f"{cls.__name__}.plan"
            out = self._call(what, lambda: plan.plan(prior, ctx), ctx)  # type: ignore[attr-defined]
            if out is None:
                out = plan
            if not isinstance(out, cls):
                raise ProviderError(f"{what} returned {type(out).__name__}, expected {cls.__name__} or None")
            try:
                planned, unknown = encode_plan(out, cls)
            except ValueError_ as e:
                raise ProviderError(f"{what} returned an invalid value", e.message, e.path) from e
            return {"planned": planned, "unknown": unknown, "requires_replace": ctx._replace}

        return self._handle(pb.PlanResourceResponse, "plan", body, context)

    def _validate(self, cls: type[Model] | None, request: Any, ctx: Context) -> None:
        if _validator_of(cls) is None:
            return
        try:
            obj = decode(cls, request.config, list(request.unknown))
        except ValueError_:
            return  # a value of the wrong shape: the shim's own checks report it
        self._call(f"{cls.__name__}.validate", lambda: obj.validate(ctx), ctx)  # type: ignore[attr-defined]

    def ValidateProviderConfig(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            self._validate(self.p.config_model, request, ctx)
            return {}

        return self._handle(pb.ValidateProviderConfigResponse, "validate", body, context)

    def ValidateResourceConfig(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            self._validate(self._resource(request.type), request, ctx)
            return {}

        return self._handle(pb.ValidateResourceConfigResponse, "validate", body, context)

    def ValidateDataSourceConfig(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            self._validate(self._data_source(request.type), request, ctx)
            return {}

        return self._handle(pb.ValidateDataSourceConfigResponse, "validate", body, context)

    def _data_source(self, type_name: str) -> type[DataSource]:
        try:
            return self.p.data_sources[type_name]
        except KeyError:
            raise ProviderError(f"Unknown data source {type_name!r}") from None

    def ReadDataSource(self, request, context):
        def body(ctx: Context) -> dict[str, Any]:
            cls = self._data_source(request.type)
            cfg = decode(cls, request.config, list(request.unknown))
            what = f"{cls.__name__}.read"
            out = self._call(what, lambda: cfg.read(ctx), ctx)
            return {"state": self._result(cls, out, cfg, what)}

        return self._handle(pb.ReadDataSourceResponse, "read", body, context)


def _state_number(value: Any) -> str:
    if isinstance(value, Decimal) and value.is_finite():
        return str(value)
    raise TypeError(f"Cannot encode {type(value).__name__} in upgraded state")


def _caller_module() -> str:
    """The importable name of the module that called Provider(...)."""
    g = sys._getframe(2).f_globals
    name = g.get("__name__", "")
    if name == "__main__":
        spec = g.get("__spec__")  # set by `python -m pkg.mod`, None for a script
        name = spec.name if spec is not None else ""
    return name


def _distribution_version(module: str) -> str | None:
    """Version of the installed distribution that provides ``module``."""
    if not module:
        return None
    top = module.split(".")[0]
    dists = set(importlib.metadata.packages_distributions().get(top, []))
    # Editable installs (`uv run` in the provider's own project) don't list their
    # modules; fall back to the distribution named like the package
    # (hello_provider -> hello-provider: lookups normalise - and _).
    for name in [*dists, top] if len(dists) == 1 else [top]:
        try:
            return importlib.metadata.version(name)
        except importlib.metadata.PackageNotFoundError:
            continue
    return None
