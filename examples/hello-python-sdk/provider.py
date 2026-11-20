"""The hello provider again, written with the polybridge Python SDK.

Same schema and behaviour as ../hello-python (raw protoc stubs) in about 40%
less code: fields are type annotations, and each lifecycle method runs on the
data itself. Both pass the same scripts/e2e.sh scenario.
"""

from __future__ import annotations

import hashlib
import os
import time
from datetime import UTC, datetime
from pathlib import Path

from polybridge import DataSource, Model, NotFound, Provider, ProviderError, Resource, attr


def sha256(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


class Config(Model):
    root: str | None = attr(
        description="Directory that relative file paths resolve against. Defaults to the working directory."
    )


app = Provider("hello", config=Config)


@app.configure
def configure(config: Config, ctx) -> None:
    ctx.root = Path(config.root).expanduser().resolve() if config.root else Path.cwd()


def resolve(ctx, p: str) -> Path:
    path = Path(p)
    return (path if path.is_absolute() else ctx.root / path).resolve()


class Metadata(Model):
    owner: str | None = None
    labels: dict[str, str] | None = None
    written_at: str = attr(computed=True, description="When the provider last wrote the file (UTC).")


class ExtraFile(Model):
    name: str = attr(
        requires_replace=True,
        description="File name next to the main file. Renaming replaces the resource.",
    )
    content: str
    id: str = attr(computed=True, use_state_for_unknown=True)
    sha256: str = attr(computed=True)


class Grant(Model):
    user: str
    access: str


@app.resource("file")
class File(Resource):
    """A local text file."""

    path: str = attr(requires_replace=True, description="File path. Changing it replaces the file.")
    content: str = attr(description="File contents.")
    tags: dict[str, str] | None = attr(description="Free-form tags, kept in state only.")
    id: str = attr(computed=True, use_state_for_unknown=True, description="Absolute path of the file.")
    sha256: str = attr(computed=True, description="SHA-256 of the contents.")
    size: int = attr(computed=True, description="Size in bytes.")
    metadata: Metadata | None = attr(description="Bookkeeping kept in state.")
    extra_files: list[ExtraFile] | None = attr(description="Companion files written next to the main file.")
    acl: set[Grant] | None = attr(description="Who may use the file, kept in state only.")

    def _write(self, ctx, prior: File | None = None) -> File:
        path = resolve(ctx, self.path)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(self.content)
        self.id, self.sha256, self.size = str(path), sha256(self.content), path.stat().st_size

        for e in self.extra_files or []:
            p = path.parent / e.name
            p.write_text(e.content)
            e.id, e.sha256 = str(p), sha256(e.content)
        kept = {e.id for e in self.extra_files or []}
        for old in (prior.extra_files if prior else None) or []:
            if old.id not in kept:
                Path(old.id).unlink(missing_ok=True)

        if self.metadata is not None:
            self.metadata.written_at = datetime.now(UTC).isoformat(timespec="microseconds")
        return self

    def create(self, ctx) -> File:
        path = resolve(ctx, self.path)
        if path.exists():
            raise ProviderError(
                "File already exists",
                f"{path} exists. Import it with `terraform import` or choose another path.",
                attribute="path",
            )
        return self._write(ctx)

    def read(self, ctx) -> File:
        # Test hook for scripts/chaos.sh: keep the provider busy so the shim can be killed mid-operation.
        time.sleep(float(os.environ.get("HELLO_TEST_READ_DELAY", "0")))
        path = Path(self.id)
        if not path.is_file():
            raise NotFound()
        self.content = path.read_text()
        self.sha256, self.size = sha256(self.content), path.stat().st_size
        for e in self.extra_files or []:
            p = Path(e.id)
            e.content = p.read_text() if p.is_file() else ""  # missing companion = drift
            e.sha256 = sha256(e.content)
        return self

    def update(self, prior: File, ctx) -> File:
        return self._write(ctx, prior)

    def delete(self, ctx) -> None:
        Path(self.id).unlink(missing_ok=True)
        for e in self.extra_files or []:
            Path(e.id).unlink(missing_ok=True)

    @classmethod
    def import_(cls, id: str, ctx) -> File:
        path = resolve(ctx, id)
        if not path.is_file():
            raise ProviderError("File not found", f"No file at {path}.")
        content = path.read_text()
        return cls(path=id, content=content, id=str(path), sha256=sha256(content), size=path.stat().st_size)


@app.data_source("file")
class FileData(DataSource):
    """Reads a local text file."""

    path: str
    content: str = attr(computed=True)
    sha256: str = attr(computed=True)

    def read(self, ctx) -> FileData:
        path = resolve(ctx, self.path)
        if not path.is_file():
            raise ProviderError("File not found", f"No file at {path}.", attribute="path")
        self.content = path.read_text()
        self.sha256 = sha256(self.content)
        return self


if __name__ == "__main__":
    app.serve()
