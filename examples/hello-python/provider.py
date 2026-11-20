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
from pathlib import Path

import grpc

sys.path.insert(0, str(Path(__file__).parent / "gen"))
from polybridge.v1 import provider_pb2 as pb  # noqa: E402
from polybridge.v1 import provider_pb2_grpc as rpc  # noqa: E402

T = pb.Type
STRING = T(primitive=T.PRIMITIVE_STRING)


def attr(t, *, required=False, optional=False, computed=False, sensitive=False,
         description="", requires_replace=False, use_state_for_unknown=False):
    return pb.Attribute(
        type=t, required=required, optional=optional, computed=computed,
        sensitive=sensitive, description=description,
        plan=pb.PlanHints(requires_replace=requires_replace,
                          use_state_for_unknown=use_state_for_unknown),
    )


SCHEMA = pb.Schema(
    provider=pb.Block(attributes={
        "root": attr(STRING, optional=True,
                     description="Directory that relative file paths resolve against. Defaults to the working directory."),
    }),
    resources={
        "file": pb.ResourceSchema(
            description="A local text file.",
            block=pb.Block(attributes={
                "path": attr(STRING, required=True, requires_replace=True,
                             description="File path. Changing it replaces the file."),
                "content": attr(STRING, required=True, description="File contents."),
                "tags": attr(T(map=STRING), optional=True,
                             description="Free-form tags, kept in state only."),
                "id": attr(STRING, computed=True, use_state_for_unknown=True,
                           description="Absolute path of the file."),
                "sha256": attr(STRING, computed=True, description="SHA-256 of the contents."),
                "size": attr(T(primitive=T.PRIMITIVE_NUMBER), computed=True,
                             description="Size in bytes."),
            }),
        ),
    },
    data_sources={
        "file": pb.ResourceSchema(
            description="Reads a local text file.",
            block=pb.Block(attributes={
                "path": attr(STRING, required=True),
                "content": attr(STRING, computed=True),
                "sha256": attr(STRING, computed=True),
            }),
        ),
    },
)


def sha256(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


def error(summary: str, detail: str = "", attribute: str | None = None) -> pb.Diagnostic:
    d = pb.Diagnostic(severity=pb.Diagnostic.SEVERITY_ERROR, summary=summary, detail=detail)
    if attribute:
        d.attribute.steps.add(attribute=attribute)
    return d


class HelloProvider(rpc.ProviderServiceServicer):
    def __init__(self) -> None:
        self.root = Path.cwd()

    def resolve(self, p: str) -> Path:
        path = Path(p)
        return (path if path.is_absolute() else self.root / path).resolve()

    # ---------------------------------------------------------------- schema

    def GetSchema(self, request, context):
        return pb.GetSchemaResponse(
            protocol_version="1.0",
            schema=SCHEMA,
            capabilities=pb.Capabilities(import_resource=True),
        )

    def ConfigureProvider(self, request, context):
        cfg = json.loads(request.config or b"{}") or {}
        if cfg.get("root"):
            self.root = Path(cfg["root"]).expanduser().resolve()
        return pb.ConfigureProviderResponse()

    # ---------------------------------------------------------------- resource

    def _write(self, planned: dict) -> dict:
        path = self.resolve(planned["path"])
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(planned["content"])
        return {**planned, "id": str(path), "sha256": sha256(planned["content"]),
                "size": path.stat().st_size}

    def CreateResource(self, request, context):
        planned = json.loads(request.planned)
        path = self.resolve(planned["path"])
        if path.exists():
            return pb.CreateResourceResponse(diagnostics=[error(
                "File already exists", f"{path} exists. Import it with `terraform import` or choose another path.",
                attribute="path")])
        state = self._write(planned)
        return pb.CreateResourceResponse(state=json.dumps(state).encode())

    def ReadResource(self, request, context):
        # Test hook for scripts/chaos.sh: keep the provider busy so the shim can be killed mid-operation.
        time.sleep(float(os.environ.get("HELLO_TEST_READ_DELAY", "0")))
        state = json.loads(request.state)
        path = Path(state["id"])
        if not path.is_file():
            return pb.ReadResourceResponse(not_found=True)
        content = path.read_text()
        state.update(content=content, sha256=sha256(content), size=path.stat().st_size)
        return pb.ReadResourceResponse(state=json.dumps(state).encode())

    def UpdateResource(self, request, context):
        planned = json.loads(request.planned)
        state = self._write(planned)
        return pb.UpdateResourceResponse(state=json.dumps(state).encode())

    def DeleteResource(self, request, context):
        prior = json.loads(request.prior)
        Path(prior["id"]).unlink(missing_ok=True)
        return pb.DeleteResourceResponse()

    def ImportResource(self, request, context):
        path = self.resolve(request.id)
        if not path.is_file():
            return pb.ImportResourceResponse(diagnostics=[error("File not found", f"No file at {path}.")])
        content = path.read_text()
        state = {"path": request.id, "content": content, "tags": None, "id": str(path),
                 "sha256": sha256(content), "size": path.stat().st_size}
        return pb.ImportResourceResponse(state=json.dumps(state).encode())

    # ---------------------------------------------------------------- data source

    def ReadDataSource(self, request, context):
        cfg = json.loads(request.config)
        path = self.resolve(cfg["path"])
        if not path.is_file():
            return pb.ReadDataSourceResponse(diagnostics=[error(
                "File not found", f"No file at {path}.", attribute="path")])
        content = path.read_text()
        out = {"path": cfg["path"], "content": content, "sha256": sha256(content)}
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
            except ProcessLookupError:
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
