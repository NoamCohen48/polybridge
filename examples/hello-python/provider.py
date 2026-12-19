"""PolyBridge M0 example provider: `hello_file` manages a local text file.

Written against the raw protoc-generated stubs, with no PolyBridge SDK, to show
the path any language can take: implement the ProviderService servicer and
declare the schema in code from GetSchema.

Regenerate stubs with: make gen-python  (writes ./gen)
"""

from __future__ import annotations

import hashlib
import json
import os
import sys
import threading
import time
from concurrent import futures
from datetime import datetime, timezone
from pathlib import Path

import grpc

sys.path.insert(0, str(Path(__file__).parent / "gen"))
from polybridge.v1 import provider_pb2 as pb  # noqa: E402
from polybridge.v1 import provider_pb2_grpc as rpc  # noqa: E402

T = pb.Type
STRING = T(primitive=T.PRIMITIVE_STRING)


N = pb.NestedAttributes


def _flags(required=False, optional=False, computed=False, sensitive=False,
           description="", requires_replace=False, use_state_for_unknown=False, validators=()):
    return dict(
        required=required, optional=optional, computed=computed,
        sensitive=sensitive, description=description, validators=validators,
        plan=pb.PlanHints(requires_replace=requires_replace,
                          use_state_for_unknown=use_state_for_unknown),
    )


# Declarative validators: the shim checks these at plan time, no RPC needed.
def matches(regex, message=""):
    return pb.Validator(pattern=pb.Validator.Pattern(regex=regex, message=message))


def one_of(*values):
    return pb.Validator(one_of=pb.Validator.OneOf(values=values))


def at_most(n):
    return pb.Validator(size=pb.Validator.Size(max=n))


def attr(t, **flags):
    """An attribute of a single type."""
    return pb.Attribute(type=t, **_flags(**flags))


def nested(nesting, attributes, **flags):
    """Nested attributes: each inner attribute has its own flags and plan hints."""
    return pb.Attribute(nested=N(nesting=nesting, attributes=attributes), **_flags(**flags))


SCHEMA = pb.Schema(
    provider=pb.Block(attributes={
        "mkdirs": pb.Attribute(type=T(primitive=T.PRIMITIVE_BOOL), optional=True, default_value=b"true",
                               description="Create missing parent directories."),
        "root": attr(STRING, optional=True,
                     description="Directory that relative file paths resolve against. Defaults to the working directory."),
    }),
    resources={
        "file": pb.ResourceSchema(
            description="A local text file.",
            custom_plan=True,  # the shim calls PlanResource for this type
            # Users can change these in a `timeouts { read = "30s" }` block; the shim enforces them.
            timeouts=pb.Timeouts(create="2m", read="1m", update="2m", delete="1m"),
            block=pb.Block(attributes={
                "path": attr(STRING, required=True, requires_replace=True,
                             description="File path. Changing it replaces the file."),
                "content": attr(STRING, required=True, description="File contents."),
                "tags": pb.Attribute(type=T(map=STRING), optional=True,
                                     # checked on every value: tags["env"] must not contain whitespace
                                     element_validators=[matches(r"^\S*$", "must not contain whitespace")],
                                     description="Free-form tags, kept in state only."),
                "id": attr(STRING, computed=True, use_state_for_unknown=True,
                           description="Absolute path of the file."),
                "sha256": attr(STRING, computed=True, description="SHA-256 of the contents."),
                "size": attr(T(primitive=T.PRIMITIVE_NUMBER), computed=True,
                             description="Size in bytes."),
                # Single nested object with a computed field inside.
                "metadata": nested(N.NESTING_SINGLE, {
                    "owner": attr(STRING, optional=True,
                                  validators=[matches(r"^[a-z][a-z0-9-]*$", "must be a lowercase team name")]),
                    "labels": attr(T(map=STRING), optional=True),
                    "written_at": attr(STRING, computed=True,
                                       description="When the provider last wrote the file (UTC)."),
                }, optional=True, description="Bookkeeping kept in state."),
                # List of nested objects with plan hints at depth.
                "extra_files": nested(N.NESTING_LIST, {
                    "name": attr(STRING, required=True, requires_replace=True,
                                 description="File name next to the main file. Renaming replaces the resource."),
                    "content": attr(STRING, required=True),
                    "id": attr(STRING, computed=True, use_state_for_unknown=True),
                    "sha256": attr(STRING, computed=True),
                }, optional=True, validators=[at_most(5)],
                   description="Companion files written next to the main file."),
                # Set of nested objects (no plan hints allowed inside sets).
                "acl": nested(N.NESTING_SET, {
                    "user": attr(STRING, required=True),
                    "access": attr(STRING, required=True, validators=[one_of("r", "rw")]),
                }, optional=True, description="Who may use the file, kept in state only."),
                "mode": attr(STRING, optional=True, description="File permissions, e.g. 0644.",
                             validators=[matches(r"^0?[0-7]{3}$", 'must be an octal file mode such as "0644"')]),
                "executable": attr(T(primitive=T.PRIMITIVE_BOOL), optional=True,
                                   description="Shortcut for mode 0755."),
                # A default must be optional + computed; the plan shows it.
                "encoding": pb.Attribute(type=STRING, optional=True, computed=True, default_value=b'"utf-8"',
                                         validators=[one_of("utf-8", "utf-16", "latin-1")],
                                         description="Text encoding of the file."),
            }, rules=[
                pb.ConfigRule(kind=pb.ConfigRule.KIND_CONFLICTING, attributes=["mode", "executable"]),
            ]),
        ),
    },
    data_sources={
        "file": pb.ResourceSchema(
            description="Reads a local text file.",
            block=pb.Block(attributes={
                "path": attr(STRING, required=True),
                "encoding": attr(STRING, optional=True, description="Text encoding; UTF-8 when unset."),
                "content": attr(STRING, computed=True),
                "sha256": attr(STRING, computed=True),
            }),
        ),
    },
)


def sha256(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


def error(summary: str, detail: str = "", attribute: str | tuple | None = None) -> pb.Diagnostic:
    d = pb.Diagnostic(severity=pb.Diagnostic.SEVERITY_ERROR, summary=summary, detail=detail)
    for step in (attribute,) if isinstance(attribute, str) else attribute or ():
        if isinstance(step, int):
            d.attribute.steps.add(index=step)
        else:
            d.attribute.steps.add(attribute=step)
    return d


def written(state: dict) -> bytes:
    """Private state: what we wrote, to spot edits made outside Terraform. Never shown to users."""
    return json.dumps({"written_sha256": state["sha256"]}).encode()


def steps_of(path) -> tuple:
    return tuple(getattr(s, s.WhichOneof("step")) for s in path.steps)


def is_unknown(unknown, *steps) -> bool:
    """Whether the value at `steps` (or a parent of it) is unknown."""
    for p in unknown:
        got = steps_of(p)
        if steps[:len(got)] == got:
            return True
    return False


class HelloProvider(rpc.ProviderServiceServicer):
    def __init__(self) -> None:
        self.root = Path.cwd()
        self.mkdirs = True

    def resolve(self, p: str) -> Path:
        path = Path(p)
        return (path if path.is_absolute() else self.root / path).resolve()

    # ---------------------------------------------------------------- schema

    def GetSchema(self, request, context):
        return pb.GetSchemaResponse(
            protocol_version="1.0",
            # The shim refuses to run if these differ from the installed provider's.
            provider_name="hello",
            provider_version="0.1.0",
            schema=SCHEMA,
            capabilities=pb.Capabilities(import_resource=True, validate_config=True),
        )

    def ConfigureProvider(self, request, context):
        cfg = json.loads(request.config or b"{}") or {}
        if cfg.get("root"):
            self.root = Path(cfg["root"]).expanduser().resolve()
        self.mkdirs = bool(cfg.get("mkdirs"))  # the shim fills in the default (true)
        return pb.ConfigureProviderResponse()

    # ---------------------------------------------------------------- validation

    # Custom checks the declarative validators can't express. Runs at plan time,
    # before ConfigureProvider; values may be unknown. ValidateProviderConfig and
    # ValidateDataSourceConfig are left unimplemented, which the shim accepts.
    def ValidateResourceConfig(self, request, context):
        cfg = json.loads(request.config)
        unknown = list(request.unknown)
        if is_unknown(unknown, "path") or is_unknown(unknown, "extra_files"):
            return pb.ValidateResourceConfigResponse()
        seen = {Path(cfg["path"]).name}
        problems = []
        for i, e in enumerate(cfg.get("extra_files") or []):
            if is_unknown(unknown, "extra_files", i, "name"):
                continue
            if e["name"] in seen:
                problems.append(error(
                    "Duplicate file name",
                    f"{e['name']!r} is already used by this resource; each file needs its own name.",
                    attribute=("extra_files", i, "name")))
            seen.add(e["name"])
        return pb.ValidateResourceConfigResponse(diagnostics=problems)

    # ---------------------------------------------------------------- planning

    # Called during plan for resources with custom_plan, after the shim applied
    # defaults and plan hints. Fills in values that are known before apply and
    # decides replacement from the values.
    def PlanResource(self, request, context):
        plan = json.loads(request.proposed)
        prior = json.loads(request.prior)  # None on create
        unknown = list(request.proposed_unknown)
        filled = set()
        if not is_unknown(unknown, "content") and not is_unknown(unknown, "encoding"):
            plan["sha256"] = sha256(plan["content"])
            plan["size"] = len(plan["content"].encode(plan["encoding"]))
            filled |= {("sha256",), ("size",)}
        for i, e in enumerate(plan.get("extra_files") or []):
            if not is_unknown(unknown, "extra_files", i, "content"):
                e["sha256"] = sha256(e["content"])
                filled.add(("extra_files", i, "sha256"))
        still_unknown = [p for p in unknown if steps_of(p) not in filled]

        # Handing the file to another team recreates it; setting the first owner doesn't.
        replace = []
        old = ((prior or {}).get("metadata") or {}).get("owner")
        new = (plan.get("metadata") or {}).get("owner")
        if old and new is not None and not is_unknown(unknown, "metadata", "owner") and new != old:
            replace.append(pb.Path(steps=[pb.Path.Step(attribute="metadata"), pb.Path.Step(attribute="owner")]))

        return pb.PlanResourceResponse(planned=json.dumps(plan).encode(), unknown=still_unknown,
                                       requires_replace=replace)

    # ---------------------------------------------------------------- resource

    def _write(self, planned: dict, prior: dict | None = None) -> dict:
        path = self.resolve(planned["path"])
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(planned["content"], encoding=planned["encoding"])
        if planned.get("mode") or planned.get("executable"):
            path.chmod(int(planned["mode"], 8) if planned.get("mode") else 0o755)
        state = {**planned, "id": str(path), "sha256": sha256(planned["content"]),
                 "size": path.stat().st_size}

        extras = []
        for e in planned.get("extra_files") or []:
            p = path.parent / e["name"]
            p.write_text(e["content"])
            extras.append({**e, "id": str(p), "sha256": sha256(e["content"])})
        state["extra_files"] = extras if planned.get("extra_files") is not None else None
        kept = {e["id"] for e in extras}
        for old in (prior or {}).get("extra_files") or []:
            if old["id"] not in kept:
                Path(old["id"]).unlink(missing_ok=True)

        if planned.get("metadata") is not None:
            state["metadata"] = {**planned["metadata"],
                                 "written_at": datetime.now(timezone.utc).isoformat(timespec="microseconds")}
        return state

    def CreateResource(self, request, context):
        planned = json.loads(request.planned)
        path = self.resolve(planned["path"])
        if path.exists():
            return pb.CreateResourceResponse(diagnostics=[error(
                "File already exists", f"{path} exists. Import it with `terraform import` or choose another path.",
                attribute="path")])
        if not self.mkdirs and not path.parent.is_dir():
            return pb.CreateResourceResponse(diagnostics=[error(
                "Directory does not exist", f"{path.parent} does not exist, and the provider has mkdirs = false.",
                attribute="path")])
        state = self._write(planned)
        return pb.CreateResourceResponse(state=json.dumps(state).encode(), private=written(state))

    def ReadResource(self, request, context):
        # Test hook for scripts/chaos.sh: keep the provider busy so the shim can be killed mid-operation.
        time.sleep(float(os.environ.get("HELLO_TEST_READ_DELAY", "0")))
        state = json.loads(request.state)
        path = Path(state["id"])
        if not path.is_file():
            return pb.ReadResourceResponse(not_found=True)
        content = path.read_text(encoding=state["encoding"])
        state.update(content=content, sha256=sha256(content), size=path.stat().st_size)
        diagnostics = []
        mine = json.loads(request.private) if request.private else {}
        if mine.get("written_sha256") not in (None, state["sha256"]):
            diagnostics.append(pb.Diagnostic(
                severity=pb.Diagnostic.SEVERITY_WARNING, summary="File changed outside Terraform",
                detail=f"{path} no longer has the content Terraform wrote; the next apply restores it.",
                attribute=pb.Path(steps=[pb.Path.Step(attribute="content")])))
        for e in state.get("extra_files") or []:
            p = Path(e["id"])
            text = p.read_text() if p.is_file() else ""   # missing companion = drift
            e.update(content=text, sha256=sha256(text))
        # `private` left unset: the shim keeps what Create/Update stored.
        return pb.ReadResourceResponse(state=json.dumps(state).encode(), diagnostics=diagnostics)

    def UpdateResource(self, request, context):
        planned = json.loads(request.planned)
        prior = json.loads(request.prior)
        state = self._write(planned, prior)
        return pb.UpdateResourceResponse(state=json.dumps(state).encode(), private=written(state))

    def DeleteResource(self, request, context):
        prior = json.loads(request.prior)
        Path(prior["id"]).unlink(missing_ok=True)
        for e in prior.get("extra_files") or []:
            Path(e["id"]).unlink(missing_ok=True)
        return pb.DeleteResourceResponse()

    def ImportResource(self, request, context):
        path = self.resolve(request.id)
        if not path.is_file():
            return pb.ImportResourceResponse(diagnostics=[error("File not found", f"No file at {path}.")])
        content = path.read_text()
        state = {"path": request.id, "content": content, "tags": None, "id": str(path), "encoding": "utf-8",
                 "sha256": sha256(content), "size": path.stat().st_size}
        return pb.ImportResourceResponse(state=json.dumps(state).encode())

    # ---------------------------------------------------------------- data source

    def ReadDataSource(self, request, context):
        cfg = json.loads(request.config)
        path = self.resolve(cfg["path"])
        if not path.is_file():
            return pb.ReadDataSourceResponse(diagnostics=[error(
                "File not found", f"No file at {path}.", attribute="path")])
        content = path.read_text(encoding=cfg.get("encoding") or "utf-8")
        out = {"path": cfg["path"], "encoding": cfg.get("encoding"), "content": content, "sha256": sha256(content)}
        return pb.ReadDataSourceResponse(state=json.dumps(out).encode())


def exit_when_parent_dies() -> None:
    """Belt and braces next to the shim's Pdeathsig: exit if the shim is gone."""
    parent = int(os.environ.get("POLYBRIDGE_PARENT_PID", "0"))
    if not parent:
        return

    def watch() -> None:
        while True:
            time.sleep(1)
            try:
                os.kill(parent, 0)
            except (ProcessLookupError, PermissionError):  # gone, or the pid was reused
                os._exit(0)

    threading.Thread(target=watch, daemon=True).start()


def main() -> None:
    addr = os.environ.get("POLYBRIDGE_ADDR")
    if not addr:
        sys.exit("POLYBRIDGE_ADDR is not set: this program is started by the PolyBridge shim, not directly.")
    exit_when_parent_dies()
    server = grpc.server(futures.ThreadPoolExecutor(max_workers=10))
    rpc.add_ProviderServiceServicer_to_server(HelloProvider(), server)
    server.add_insecure_port(addr)
    server.start()
    print(f"hello provider listening on {addr}", file=sys.stderr)
    server.wait_for_termination()


if __name__ == "__main__":
    main()
