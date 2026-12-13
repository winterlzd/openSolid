"""Zero-dependency Python SDK for openSolid parametric 3D CAD."""

from .cli import OpenSolidCLI
from .client import DEFAULT_MCP_URL, DEFAULT_PROTOCOL_VERSION, OpenSolidClient
from .models import (
    BatchVariantResult,
    Bounds,
    BuildPartResult,
    CLICheckResult,
    CLIError,
    CLINotFoundError,
    CLIResult,
    ContentBlock,
    ExportResult,
    JSONRPCError,
    MutationSummary,
    OpenSolidError,
    RevisionConflictError,
    SessionError,
    SnapshotImage,
    ToolError,
    ToolInfo,
    ToolResponse,
    TransportError,
    VariantSpec,
)

__version__ = "0.2.0"

__all__ = [
    "DEFAULT_MCP_URL",
    "DEFAULT_PROTOCOL_VERSION",
    "OpenSolidClient",
    "OpenSolidCLI",
    "OpenSolidError",
    "TransportError",
    "SessionError",
    "JSONRPCError",
    "ToolError",
    "RevisionConflictError",
    "CLIError",
    "CLINotFoundError",
    "Bounds",
    "ToolInfo",
    "ContentBlock",
    "SnapshotImage",
    "MutationSummary",
    "BuildPartResult",
    "ExportResult",
    "ToolResponse",
    "CLIResult",
    "CLICheckResult",
    "VariantSpec",
    "BatchVariantResult",
]
