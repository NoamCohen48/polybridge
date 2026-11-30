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

from polybridge import DataSource, Model, NotFound, Provider, ProviderError, Resource, Timeouts, Unknown, attr
from polybridge import validators as v


def sha256(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


class Config(Model):
    root: str | None = attr(
        description="Directory that relative file paths resolve against. Defaults to the working directory."
    )
    mkdirs: bool = attr(default=True, description="Create missing parent directories.")


app = Provider("hello", config=Config, version="0.1.0")  # checked against the installed version


@app.configure
def configure(config: Config, ctx) -> None:
    ctx.root = Path(config.root).expanduser().resolve() if config.root else Path.cwd()
    ctx.mkdirs = config.mkdirs  # True unless set: the shim fills in provider config defaults


def resolve(ctx, p: str) -> Path:
    path = Path(p)
    return (path if path.is_absolute() else ctx.root / path).resolve()


class Metadata(Model):
    owner: str | None = attr(validate=v.matches(r"^[a-z][a-z0-9-]*$", "must be a lowercase team name"))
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
    access: str = attr(validate=v.one_of("r", "rw"))


@app.resource("file")
class File(Resource):
    """A local text file."""

    __rules__ = (v.conflicting("mode", "executable"),)
    # Users can change these in a `timeouts { read = "30s" }` block; the shim enforces them.
    __timeouts__ = Timeouts(create="2m", read="1m", update="2m", delete="1m")

    path: str = attr(requires_replace=True, description="File path. Changing it replaces the file.")
    content: str = attr(description="File contents.")
    tags: dict[str, str] | None = attr(
        validate_each=v.matches(r"^\S*$", "must not contain whitespace"),
        description="Free-form tags, kept in state only.",
    )
    id: str = attr(computed=True, use_state_for_unknown=True, description="Absolute path of the file.")
    sha256: str = attr(computed=True, description="SHA-256 of the contents.")
    size: int = attr(computed=True, description="Size in bytes.")
    metadata: Metadata | None = attr(description="Bookkeeping kept in state.")
    extra_files: list[ExtraFile] | None = attr(
        validate=v.size(max=5), description="Companion files written next to the main file."
    )
    acl: set[Grant] | None = attr(description="Who may use the file, kept in state only.")
    mode: str | None = attr(
        validate=v.matches(r"^0?[0-7]{3}$", 'must be an octal file mode such as "0644"'),
        description="File permissions, e.g. 0644.",
    )
    executable: bool | None = attr(description="Shortcut for mode 0755.")
    encoding: str = attr(
        default="utf-8",
        validate=v.one_of("utf-8", "utf-16", "latin-1"),
        description="Text encoding of the file.",
    )

    def validate(self, ctx) -> None:
        if self.extra_files is Unknown or self.path is Unknown:
            return
        seen = {Path(self.path).name}
        for i, e in enumerate(self.extra_files or []):
            if e.name is Unknown:
                continue
            if e.name in seen:
                ctx.error(
                    "Duplicate file name",
                    f"{e.name!r} is already used by this resource; each file needs its own name.",
                    attribute=("extra_files", i, "name"),
                )
            seen.add(e.name)

    def plan(self, prior: File | None, ctx) -> None:
        # Known before apply: the plan shows the new hash and size instead of "(known after apply)".
        if self.content is not Unknown and self.encoding is not Unknown:
            self.sha256, self.size = sha256(self.content), len(self.content.encode(self.encoding))
        if self.extra_files is not Unknown:
            for e in self.extra_files or []:
                if e.content is not Unknown:
                    e.sha256 = sha256(e.content)
        # Handing the file to another team recreates it; setting the first owner doesn't.
        old = prior.metadata.owner if prior and prior.metadata else None
        new = self.metadata.owner if self.metadata not in (None, Unknown) else None
        if old and new is not None and new is not Unknown and new != old:
            ctx.requires_replace(("metadata", "owner"))

    def _write(self, ctx, prior: File | None = None) -> File:
        path = resolve(ctx, self.path)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(self.content, encoding=self.encoding)
        if self.mode or self.executable:
            path.chmod(int(self.mode, 8) if self.mode else 0o755)
        self.id, self.sha256, self.size = str(path), sha256(self.content), path.stat().st_size
        ctx.private["written_sha256"] = self.sha256  # private state: kept in Terraform state, never shown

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
        if not ctx.mkdirs and not path.parent.is_dir():
            raise ProviderError(
                "Directory does not exist",
                f"{path.parent} does not exist, and the provider has mkdirs = false.",
                attribute="path",
            )
        return self._write(ctx)

    def read(self, ctx) -> File:
        # Test hook for scripts/chaos.sh: keep the provider busy so the shim can be killed mid-operation.
        time.sleep(float(os.environ.get("HELLO_TEST_READ_DELAY", "0")))
        path = Path(self.id)
        if not path.is_file():
            raise NotFound()
        self.content = path.read_text(encoding=self.encoding)
        self.sha256, self.size = sha256(self.content), path.stat().st_size
        written = ctx.private.get("written_sha256")
        if written and written != self.sha256:
            ctx.warn(
                "File changed outside Terraform",
                f"{path} no longer has the content Terraform wrote; the next apply restores it.",
                attribute="content",
            )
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
    encoding: str | None = attr(description="Text encoding; UTF-8 when unset.")  # no defaults in data sources
    content: str = attr(computed=True)
    sha256: str = attr(computed=True)

    def read(self, ctx) -> FileData:
        path = resolve(ctx, self.path)
        if not path.is_file():
            raise ProviderError("File not found", f"No file at {path}.", attribute="path")
        self.content = path.read_text(encoding=self.encoding or "utf-8")
        self.sha256 = sha256(self.content)
        return self


if __name__ == "__main__":
    app.serve()
