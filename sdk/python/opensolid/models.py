"""Typed data models and exceptions for the openSolid Python SDK."""

from __future__ import annotations

import base64
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any


class OpenSolidError(Exception):
    """Base exception for all openSolid SDK errors."""


class TransportError(OpenSolidError):
    """Raised when an HTTP/network error occurs communicating with MCP server."""

    def __init__(
        self,
        message: str,
        *,
        status_code: int | None = None,
        body: str = "",
    ) -> None:
        super().__init__(message)
        self.status_code = status_code
        self.body = body


class SessionError(TransportError):
    """Raised when the MCP session ID is missing, invalid, or expired."""


class JSONRPCError(OpenSolidError):
    """Raised when the MCP server returns a JSON-RPC 2.0 error object."""

    def __init__(self, code: int, message: str, data: Any = None) -> None:
        super().__init__(f"JSON-RPC error {code}: {message}")
        self.code = code
        self.message = message
        self.data = data


class ToolError(OpenSolidError):
    """Raised when an MCP tool returns a result with ``isError: true``."""

    def __init__(
        self,
        tool_name: str,
        message: str,
        *,
        code: str | None = None,
        detail: Any = None,
        raw: Any = None,
    ) -> None:
        super().__init__(f"{tool_name}: {message}" if tool_name else message)
        self.tool_name = tool_name
        self.message = message
        self.code = code
        self.detail = detail
        self.raw = raw


class RevisionConflictError(OpenSolidError):
    """Raised on optimistic concurrency failure (stale ``ifRevision`` or ``revision``)."""

    def __init__(
        self,
        message: str,
        *,
        expected_revision: int | None = None,
        actual_revision: int | None = None,
        doc_id: str | None = None,
        raw: Any = None,
    ) -> None:
        super().__init__(message)
        self.expected_revision = expected_revision
        self.actual_revision = actual_revision
        self.doc_id = doc_id
        self.raw = raw


class CLIError(OpenSolidError):
    """Raised when ``opensolid-cli`` fails or exits with a non-zero status."""

    def __init__(
        self,
        message: str,
        *,
        command: list[str] | None = None,
        returncode: int | None = None,
        stdout: str = "",
        stderr: str = "",
    ) -> None:
        super().__init__(message)
        self.command = command or []
        self.returncode = returncode
        self.stdout = stdout
        self.stderr = stderr


class CLINotFoundError(CLIError):
    """Raised when the ``opensolid-cli`` executable cannot be found."""


@dataclass(frozen=True)
class Bounds:
    """Axis-aligned 3D bounding box in document units (default mm)."""

    min: tuple[float, float, float]
    max: tuple[float, float, float]

    @classmethod
    def from_dict(cls, data: dict[str, Any] | None) -> Bounds | None:
        if not isinstance(data, dict):
            return None
        mn = data.get("min")
        mx = data.get("max")
        if not (isinstance(mn, (list, tuple)) and len(mn) == 3):
            return None
        if not (isinstance(mx, (list, tuple)) and len(mx) == 3):
            return None
        return cls(
            min=(float(mn[0]), float(mn[1]), float(mn[2])),
            max=(float(mx[0]), float(mx[1]), float(mx[2])),
        )


@dataclass(frozen=True)
class ToolInfo:
    """Metadata for a registered MCP tool returned by ``tools/list``."""

    name: str
    description: str = ""
    input_schema: dict[str, Any] = field(default_factory=dict)
    annotations: dict[str, Any] = field(default_factory=dict)

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> ToolInfo:
        return cls(
            name=str(data.get("name", "")),
            description=str(data.get("description", "")),
            input_schema=dict(data.get("inputSchema") or {}),
            annotations=dict(data.get("annotations") or {}),
        )


@dataclass(frozen=True)
class ContentBlock:
    """Single block in an MCP ``ToolResult.content`` array."""

    type: str
    text: str | None = None
    data: str | None = None
    mime_type: str | None = None

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> ContentBlock:
        return cls(
            type=str(data.get("type", "")),
            text=data.get("text"),
            data=data.get("data"),
            mime_type=data.get("mimeType"),
        )


@dataclass(frozen=True)
class SnapshotImage:
    """Visual snapshot returned by ``inspect(what="snapshot")``."""

    mime_type: str
    data_base64: str
    meta: dict[str, Any] = field(default_factory=dict)
    raw: dict[str, Any] = field(default_factory=dict)

    def to_bytes(self) -> bytes:
        """Decode the base64 image payload to raw bytes."""
        return base64.b64decode(self.data_base64)

    def save(self, path: str | Path) -> Path:
        """Write the decoded image bytes to ``path``."""
        target = Path(path)
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(self.to_bytes())
        return target


@dataclass(frozen=True)
class MutationSummary:
    """Compact summary returned by mutating openSolid MCP tools."""

    doc_id: str
    doc_type: str
    revision: int
    title: str = ""
    units: str = ""
    created_id: str = ""
    feature_count: int = 0
    body_count: int = 0
    surface_count: int = 0
    volume: float = 0.0
    bounds: Bounds | None = None
    warnings: list[str] = field(default_factory=list)
    message: str = ""
    rebuild: dict[str, Any] | None = None
    raw: dict[str, Any] = field(default_factory=dict)

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> MutationSummary:
        return cls(
            doc_id=str(data.get("docId", "")),
            doc_type=str(data.get("docType", "")),
            revision=int(data.get("revision", 0) or 0),
            title=str(data.get("title", "")),
            units=str(data.get("units", "")),
            created_id=str(data.get("createdId", "")),
            feature_count=int(data.get("featureCount", 0) or 0),
            body_count=int(data.get("bodyCount", 0) or 0),
            surface_count=int(data.get("surfaceCount", 0) or 0),
            volume=float(data.get("volume", 0.0) or 0.0),
            bounds=Bounds.from_dict(data.get("bounds")),
            warnings=[str(w) for w in (data.get("warnings") or [])],
            message=str(data.get("message", "")),
            rebuild=dict(data["rebuild"]) if isinstance(data.get("rebuild"), dict) else None,
            raw=dict(data),
        )


@dataclass(frozen=True)
class BuildPartResult:
    """Result returned by ``build_part``."""

    ok: bool
    executed: int
    created_ids: list[str] = field(default_factory=list)
    summary: MutationSummary | None = None
    check: dict[str, Any] = field(default_factory=dict)
    errors: list[str] = field(default_factory=list)
    raw: dict[str, Any] = field(default_factory=dict)

    @property
    def dry_run(self) -> bool:
        return self.raw.get("dryRun") is True

    @property
    def inspection(self) -> dict[str, Any] | None:
        return self.raw.get("inspection")

    @property
    def comparison(self) -> dict[str, Any] | None:
        """Two-way solid difference from a successful compare trial."""
        return (self.inspection or {}).get("comparison")

    @property
    def exact_model(self) -> dict[str, Any] | None:
        """OCCT metrics of the trial part in world coordinates."""
        return (self.inspection or {}).get("model")

    @property
    def commit_guard(self) -> dict[str, Any] | None:
        """Fields to replay only after validating a successful preview."""
        guard = self.raw.get("commitGuard")
        return dict(guard) if isinstance(guard, dict) else None

    @property
    def revision(self) -> int | None:
        return self.summary.revision if self.summary is not None and not self.dry_run else None

    @property
    def doc_id(self) -> str | None:
        return self.summary.doc_id if self.summary is not None and not self.dry_run else None

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> BuildPartResult:
        summary_raw = data.get("summary")
        summary = MutationSummary.from_dict(summary_raw) if isinstance(summary_raw, dict) else None
        return cls(
            ok=bool(data.get("ok", False)),
            executed=int(data.get("executed", 0) or 0),
            created_ids=[str(item) for item in (data.get("createdIds") or [])],
            summary=summary,
            check=dict(data.get("check") or {}),
            errors=[str(e) for e in (data.get("errors") or [])],
            raw=dict(data),
        )


@dataclass(frozen=True)
class ExportResult:
    """Result returned by the ``export`` MCP tool."""

    path: str
    format: str
    bytes: int
    frame_id: str = ""
    exact: dict[str, Any] | None = None
    raw: dict[str, Any] = field(default_factory=dict)

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> ExportResult:
        return cls(
            path=str(data.get("path", "")),
            format=str(data.get("format", "")),
            bytes=int(data.get("bytes", 0) or 0),
            frame_id=str(data.get("frameId", "")),
            exact=dict(data["exact"]) if isinstance(data.get("exact"), dict) else None,
            raw=dict(data),
        )


@dataclass(frozen=True)
class ToolResponse:
    """Decoded MCP ``tools/call`` envelope."""

    data: Any
    content: list[ContentBlock] = field(default_factory=list)
    images: list[SnapshotImage] = field(default_factory=list)
    raw: dict[str, Any] = field(default_factory=dict)


@dataclass(frozen=True)
class CLIResult:
    """Result of invoking an ``opensolid-cli`` subcommand."""

    command: list[str]
    returncode: int
    stdout: str
    stderr: str
    data: Any = None


@dataclass(frozen=True)
class CLICheckResult:
    """Result of ``opensolid-cli check``."""

    passed: bool
    returncode: int
    stdout: str
    stderr: str
    data: Any = None
    raw_result: CLIResult | None = None


@dataclass(frozen=True)
class VariantSpec:
    """Single variant definition for ``OpenSolidCLI.batch_variants``."""

    name: str
    params: dict[str, Any] = field(default_factory=dict)
    config: str | None = None
    format: str | None = None

    @classmethod
    def from_mapping(cls, data: VariantSpec | dict[str, Any]) -> VariantSpec:
        if isinstance(data, VariantSpec):
            return data
        return cls(
            name=str(data["name"]),
            params=dict(data.get("params") or {}),
            config=data.get("config"),
            format=data.get("format"),
        )


@dataclass(frozen=True)
class BatchVariantResult:
    """Outcome for one variant in ``OpenSolidCLI.batch_variants``."""

    name: str
    ok: bool
    params: dict[str, Any] = field(default_factory=dict)
    config: str | None = None
    part_path: Path | None = None
    export_path: Path | None = None
    check_result: CLICheckResult | None = None
    error: str | None = None
