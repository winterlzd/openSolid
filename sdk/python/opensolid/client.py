"""Zero-dependency HTTP/JSON-RPC MCP client for openSolid Desktop."""

from __future__ import annotations

import itertools
import json
import re
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any, Mapping, Sequence

from .models import (
    BuildPartResult,
    ContentBlock,
    ExportResult,
    JSONRPCError,
    MutationSummary,
    RevisionConflictError,
    SessionError,
    SnapshotImage,
    ToolError,
    ToolInfo,
    ToolResponse,
    TransportError,
)

SDK_VERSION = "0.5.0"
DEFAULT_MCP_URL = "http://127.0.0.1:1206/mcp"
DEFAULT_PROTOCOL_VERSION = "2025-06-18"

_UNSET: Any = object()

_READ_ONLY_ACTIONS: dict[str, set[str]] = {
    "workspace": {"status", "settings", "references", "recent", "thumbnail", "list_recovery"},
    "sketch": {"diagnose", "check_profile"},
    "assembly": {
        "inspect",
        "mass",
        "interference",
        "linear_travel",
        "clearance",
        "hole_alignment",
        "toolbox_catalog",
    },
    "drawing": {"inspect"},
}

_DOC_SWITCH_ACTIONS: dict[str, set[str]] = {
    "workspace": {"new", "open", "switch", "recover"},
    "assembly": {"create_from_parts"},
    "drawing": {"create_from_doc"},
}


def _drop_none(mapping: Mapping[str, Any]) -> dict[str, Any]:
    return {k: v for k, v in mapping.items() if v is not None}


def _is_revision_conflict_message(
    message: str,
    code: str | None = None,
    detail: Any = None,
) -> bool:
    if code and "revision" in code.lower():
        return True
    low = message.lower()
    if "ifrevision" in low or "revision_conflict" in low:
        return True
    if "revision" in low and any(
        tok in low for tok in ("conflict", "mismatch", "stale", "expected", "outdated")
    ):
        return True
    if ("修订" in message or "版本" in message) and ("过期" in message or "冲突" in message or "不匹配" in message):
        return True
    if isinstance(detail, Mapping) and (
        "expectedRevision" in detail or "actualRevision" in detail
    ):
        return True
    return False


def _extract_revision_fields(
    payload: Any,
) -> tuple[int | None, int | None, str | None]:
    if not isinstance(payload, Mapping):
        return None, None, None
    expected = payload.get("expectedRevision", payload.get("expected_revision"))
    actual = payload.get("actualRevision", payload.get("actual_revision"))
    if actual is None and "currentRevision" in payload:
        actual = payload.get("currentRevision")
    doc_id = payload.get("docId", payload.get("doc_id"))
    detail = payload.get("detail")
    if isinstance(detail, Mapping):
        if expected is None:
            expected = detail.get("expectedRevision", detail.get("expected_revision"))
        if actual is None:
            actual = detail.get("actualRevision", detail.get("actual_revision", detail.get("currentRevision")))
        if doc_id is None:
            doc_id = detail.get("docId", detail.get("doc_id"))
    return (
        int(expected) if isinstance(expected, int) and not isinstance(expected, bool) else None,
        int(actual) if isinstance(actual, int) and not isinstance(actual, bool) else None,
        str(doc_id) if isinstance(doc_id, str) and doc_id else None,
    )


class OpenSolidClient:
    """Typed Python client for openSolid Desktop's local MCP Streamable HTTP server.

    Uses only Python standard library modules (``urllib.request``, ``json``).
    Automatically tracks ``docId`` and ``revision`` from server responses and
    attaches ``ifRevision`` on in-document mutations for optimistic concurrency.
    """

    def __init__(
        self,
        url: str = DEFAULT_MCP_URL,
        *,
        protocol_version: str = DEFAULT_PROTOCOL_VERSION,
        client_name: str = "opensolid-python-sdk",
        client_version: str = SDK_VERSION,
        timeout: float = 30.0,
        auto_initialize: bool = True,
        track_revision: bool = True,
        send_doc_guard: bool = True,
    ) -> None:
        self.url = url.rstrip("/") if url.endswith("/mcp/") else url
        self.protocol_version = protocol_version
        self.client_name = client_name
        self.client_version = client_version
        self.timeout = timeout
        self.auto_initialize = auto_initialize
        self.track_revision = track_revision
        self.send_doc_guard = send_doc_guard

        self._id_counter = itertools.count(1)
        self._session_id: str | None = None
        self._initialized: bool = False
        self._server_info: dict[str, Any] = {}
        self._capabilities: dict[str, Any] = {}
        self._instructions: str = ""

        self._doc_id: str | None = None
        self._revision: int | None = None
        self._revisions_by_doc: dict[str, int] = {}

    @property
    def health_url(self) -> str:
        parsed = urllib.parse.urlsplit(self.url)
        return urllib.parse.urlunsplit((parsed.scheme, parsed.netloc, "/health", "", ""))

    @property
    def session_id(self) -> str | None:
        return self._session_id

    @property
    def initialized(self) -> bool:
        return self._initialized

    @property
    def server_info(self) -> dict[str, Any]:
        return dict(self._server_info)

    @property
    def capabilities(self) -> dict[str, Any]:
        return dict(self._capabilities)

    @property
    def instructions(self) -> str:
        return self._instructions

    @property
    def doc_id(self) -> str | None:
        return self._doc_id

    @property
    def revision(self) -> int | None:
        return self._revision

    @property
    def revisions_by_doc(self) -> dict[str, int]:
        return dict(self._revisions_by_doc)

    def set_revision(self, revision: int | None, doc_id: str | None = None) -> None:
        """Manually override the tracked optimistic-concurrency revision."""
        self._revision = revision
        if doc_id is not None:
            self._doc_id = doc_id
            if revision is not None:
                self._revisions_by_doc[doc_id] = revision

    def reset_revision(self) -> None:
        """Clear tracked ``docId`` and ``revision`` state."""
        self._doc_id = None
        self._revision = None
        self._revisions_by_doc.clear()

    def __enter__(self) -> OpenSolidClient:
        if not self._initialized:
            self.initialize()
        return self

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.close()

    # --- HTTP / JSON-RPC transport ---

    def _next_id(self) -> int:
        return next(self._id_counter)

    def _build_headers(self, extra: Mapping[str, str] | None = None) -> dict[str, str]:
        headers = {
            "Content-Type": "application/json",
            "Accept": "application/json, text/event-stream",
        }
        if self._session_id:
            headers["Mcp-Session-Id"] = self._session_id
        if self._initialized and self.protocol_version:
            headers["MCP-Protocol-Version"] = self.protocol_version
        if extra:
            headers.update(extra)
        return headers

    def _http_request(
        self,
        method: str,
        target_url: str,
        *,
        body: bytes | None = None,
        headers: Mapping[str, str] | None = None,
    ) -> tuple[int, dict[str, str], bytes]:
        req = urllib.request.Request(
            target_url,
            data=body,
            headers=dict(headers or {}),
            method=method,
        )
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                status = getattr(resp, "status", resp.getcode())
                resp_headers = {k.lower(): v for k, v in resp.headers.items()}
                raw = resp.read()
                return status, resp_headers, raw
        except urllib.error.HTTPError as exc:
            try:
                resp_headers = {k.lower(): v for k, v in exc.headers.items()} if exc.headers else {}
                raw = exc.read() if exc.fp is not None else b""
                return exc.code, resp_headers, raw
            finally:
                exc.close()
        except urllib.error.URLError as exc:
            raise TransportError(f"failed to connect to {target_url}: {exc.reason}") from exc
        except OSError as exc:
            raise TransportError(f"network error communicating with {target_url}: {exc}") from exc

    def _parse_http_json_or_sse(self, raw: bytes, content_type: str) -> Any:
        text = raw.decode("utf-8", errors="replace").strip()
        if not text:
            return None
        if "text/event-stream" in content_type.lower():
            messages: list[Any] = []
            for line in text.splitlines():
                if line.startswith("data:"):
                    payload = line[5:].strip()
                    if payload:
                        messages.append(json.loads(payload))
            if not messages:
                return None
            return messages[-1]
        return json.loads(text)

    def _rpc(
        self,
        method: str,
        params: Mapping[str, Any] | None = None,
        *,
        is_notification: bool = False,
    ) -> Any:
        if not is_notification and method != "initialize" and not self._initialized:
            if self.auto_initialize:
                self.initialize()

        payload: dict[str, Any] = {
            "jsonrpc": "2.0",
            "method": method,
        }
        if not is_notification:
            payload["id"] = self._next_id()
        if params is not None:
            payload["params"] = dict(params)

        encoded = json.dumps(payload, separators=(",", ":"), ensure_ascii=False).encode("utf-8")
        status, resp_headers, raw = self._http_request(
            "POST",
            self.url,
            body=encoded,
            headers=self._build_headers(),
        )

        if "mcp-session-id" in resp_headers:
            self._session_id = resp_headers["mcp-session-id"].strip()
        if "mcp-protocol-version" in resp_headers:
            pv = resp_headers["mcp-protocol-version"].strip()
            if pv:
                self.protocol_version = pv

        if status in (202, 204):
            return None

        decoded_text = raw.decode("utf-8", errors="replace")

        if status == 404 and self._session_id:
            raise SessionError(
                f"MCP session expired or not found ({self._session_id})",
                status_code=status,
                body=decoded_text,
            )

        if status == 400 and "session" in decoded_text.lower():
            raise SessionError(
                f"MCP session error (HTTP 400): {decoded_text}",
                status_code=status,
                body=decoded_text,
            )

        parsed: Any = None
        if raw:
            try:
                parsed = self._parse_http_json_or_sse(
                    raw,
                    resp_headers.get("content-type", "application/json"),
                )
            except json.JSONDecodeError as exc:
                if status >= 400:
                    raise TransportError(
                        f"HTTP {status} from {self.url}: {decoded_text}",
                        status_code=status,
                        body=decoded_text,
                    ) from exc
                raise TransportError(
                    f"invalid JSON response from {self.url}: {exc}",
                    status_code=status,
                    body=decoded_text,
                ) from exc

        if status == 409:
            exp, act, did = _extract_revision_fields(parsed)
            msg = (
                parsed.get("message") or parsed.get("error")
                if isinstance(parsed, Mapping)
                else decoded_text
            ) or "revision conflict"
            raise RevisionConflictError(
                str(msg),
                expected_revision=exp,
                actual_revision=act,
                doc_id=did or self._doc_id,
                raw=parsed,
            )

        if isinstance(parsed, Mapping) and isinstance(parsed.get("error"), Mapping):
            err_obj = parsed["error"]
            code = int(err_obj.get("code", -32603))
            message = str(err_obj.get("message", "unknown JSON-RPC error"))
            data = err_obj.get("data")
            if _is_revision_conflict_message(message, detail=data):
                exp, act, did = _extract_revision_fields(data)
                raise RevisionConflictError(
                    message,
                    expected_revision=exp,
                    actual_revision=act,
                    doc_id=did or self._doc_id,
                    raw=parsed,
                )
            raise JSONRPCError(code, message, data=data)

        if status >= 400:
            raise TransportError(
                f"HTTP {status} from {self.url}: {decoded_text}",
                status_code=status,
                body=decoded_text,
            )

        if is_notification:
            return None

        if isinstance(parsed, Mapping) and "result" in parsed:
            return parsed["result"]
        return parsed

    # --- MCP lifecycle & discovery ---

    def health(self) -> dict[str, Any]:
        """Query ``GET /health`` on the openSolid MCP server."""
        status, _, raw = self._http_request("GET", self.health_url)
        text = raw.decode("utf-8", errors="replace")
        if status >= 400:
            raise TransportError(
                f"health check failed with HTTP {status}: {text}",
                status_code=status,
                body=text,
            )
        try:
            data = json.loads(text)
        except json.JSONDecodeError as exc:
            raise TransportError(
                f"invalid JSON from /health: {exc}",
                status_code=status,
                body=text,
            ) from exc
        if not isinstance(data, dict):
            raise TransportError("unexpected /health payload type", status_code=status, body=text)
        return data

    def initialize(
        self,
        protocol_version: str | None = None,
        *,
        send_initialized_notification: bool = True,
    ) -> dict[str, Any]:
        """Perform MCP ``initialize`` handshake and ``notifications/initialized``."""
        pv = protocol_version or self.protocol_version
        result = self._rpc(
            "initialize",
            {
                "protocolVersion": pv,
                "capabilities": {},
                "clientInfo": {
                    "name": self.client_name,
                    "version": self.client_version,
                },
            },
        )
        if not isinstance(result, dict):
            raise TransportError("unexpected initialize result")
        if result.get("protocolVersion"):
            self.protocol_version = str(result["protocolVersion"])
        self._server_info = dict(result.get("serverInfo") or {})
        self._capabilities = dict(result.get("capabilities") or {})
        self._instructions = str(result.get("instructions") or "")
        self._initialized = True

        if send_initialized_notification:
            self._rpc("notifications/initialized", is_notification=True)

        return result

    def ping(self) -> dict[str, Any]:
        """Send JSON-RPC ``ping``."""
        res = self._rpc("ping")
        return res if isinstance(res, dict) else {}

    def close(self, *, ignore_missing: bool = True) -> None:
        """Close the active MCP session via ``DELETE /mcp``."""
        if not self._session_id:
            self._initialized = False
            return
        headers = {"Mcp-Session-Id": self._session_id}
        try:
            status, _, raw = self._http_request("DELETE", self.url, headers=headers)
            if status >= 400 and not (ignore_missing and status == 404):
                raise SessionError(
                    f"failed to close MCP session (HTTP {status})",
                    status_code=status,
                    body=raw.decode("utf-8", errors="replace"),
                )
        finally:
            self._session_id = None
            self._initialized = False

    def list_tools(self) -> list[ToolInfo]:
        """List all registered MCP tools via ``tools/list``."""
        res = self._rpc("tools/list")
        tools = res.get("tools", []) if isinstance(res, Mapping) else []
        return [ToolInfo.from_dict(t) for t in tools if isinstance(t, dict)]

    def list_resources(self) -> list[dict[str, Any]]:
        """List available MCP resources via ``resources/list``."""
        res = self._rpc("resources/list")
        items = res.get("resources", []) if isinstance(res, Mapping) else []
        return [dict(item) for item in items if isinstance(item, Mapping)]

    def read_resource(self, uri: str) -> Any:
        """Read an MCP resource via ``resources/read`` and parse JSON content."""
        res = self._rpc("resources/read", {"uri": uri})
        contents = res.get("contents", []) if isinstance(res, Mapping) else []
        if not contents:
            return None
        first = contents[0]
        if isinstance(first, Mapping) and isinstance(first.get("text"), str):
            text = first["text"]
            mime = str(first.get("mimeType", ""))
            if mime == "application/json" or text.lstrip().startswith(("{", "[")):
                try:
                    data = json.loads(text)
                    self._update_revision_from_payload(data)
                    return data
                except json.JSONDecodeError:
                    return text
            return text
        return dict(first) if isinstance(first, Mapping) else first

    def list_prompts(self) -> list[dict[str, Any]]:
        """List built-in MCP prompts via ``prompts/list``."""
        res = self._rpc("prompts/list")
        items = res.get("prompts", []) if isinstance(res, Mapping) else []
        return [dict(item) for item in items if isinstance(item, Mapping)]

    def get_prompt(
        self,
        name: str,
        arguments: Mapping[str, str] | None = None,
    ) -> dict[str, Any]:
        """Fetch a built-in MCP prompt via ``prompts/get``."""
        params: dict[str, Any] = {"name": name}
        if arguments:
            params["arguments"] = dict(arguments)
        res = self._rpc("prompts/get", params)
        return dict(res) if isinstance(res, Mapping) else {}

    # --- Revision tracking & tool invocation ---

    def _classify_mutation(
        self,
        tool_name: str,
        args: Mapping[str, Any],
        *,
        mutating: bool | None = None,
    ) -> tuple[bool, bool]:
        """Return ``(is_mutating, is_doc_switch)`` for a tool invocation."""
        if mutating is not None:
            return mutating, False
        if tool_name in ("inspect", "export"):
            return False, False
        action = str(args.get("action", "")).strip().lower()
        if tool_name in _READ_ONLY_ACTIONS and action in _READ_ONLY_ACTIONS[tool_name]:
            return False, False
        if tool_name in _DOC_SWITCH_ACTIONS and action in _DOC_SWITCH_ACTIONS[tool_name]:
            return True, True
        if tool_name == "build_part" and bool(args.get("newPart")):
            return True, True
        return True, False

    def _update_revision_from_payload(self, payload: Any) -> None:
        # A build preview's summary is from an isolated workspace. Its
        # synthetic docId and revision must never guard the next live edit.
        if not isinstance(payload, Mapping) or payload.get("dryRun") is True:
            return
        candidates: list[Mapping[str, Any]] = [payload]
        summary = payload.get("summary")
        if isinstance(summary, Mapping):
            candidates.append(summary)

        doc_id: str | None = None
        revision: int | None = None
        for cand in candidates:
            if doc_id is None:
                raw_doc = cand.get("docId") or cand.get("activeDocId")
                if isinstance(raw_doc, str) and raw_doc:
                    doc_id = raw_doc
            if revision is None:
                raw_rev = cand.get("revision")
                if isinstance(raw_rev, int) and not isinstance(raw_rev, bool):
                    revision = raw_rev

        if doc_id is not None:
            self._doc_id = doc_id
        if revision is not None:
            self._revision = revision
            target_doc = doc_id or self._doc_id
            if target_doc:
                self._revisions_by_doc[target_doc] = revision

    def _decode_tool_result(
        self,
        tool_name: str,
        raw_result: Any,
        *,
        sent_if_revision: int | None,
    ) -> ToolResponse:
        if not isinstance(raw_result, Mapping):
            return ToolResponse(data=raw_result, raw={"result": raw_result})

        raw_blocks = raw_result.get("content") or []
        blocks = [ContentBlock.from_dict(b) for b in raw_blocks if isinstance(b, Mapping)]
        text_parts = [b.text for b in blocks if b.type == "text" and b.text is not None]
        combined_text = "\n".join(text_parts)

        images: list[SnapshotImage] = []
        meta_data: Any = None
        if combined_text:
            try:
                meta_data = json.loads(combined_text)
            except json.JSONDecodeError:
                meta_data = combined_text
        elif "structuredContent" in raw_result and raw_result["structuredContent"] is not None:
            meta_data = raw_result["structuredContent"]

        meta_dict = dict(meta_data) if isinstance(meta_data, Mapping) else {}
        for b in blocks:
            if b.type == "image" and b.data is not None:
                images.append(
                    SnapshotImage(
                        mime_type=b.mime_type or "image/jpeg",
                        data_base64=b.data,
                        meta=meta_dict,
                        raw=dict(raw_result),
                    )
                )

        if raw_result.get("isError"):
            err_code: str | None = None
            err_msg = combined_text or "tool returned an error"
            err_detail: Any = None
            if isinstance(meta_data, Mapping):
                if "error" in meta_data:
                    err_code = str(meta_data["error"])
                if "message" in meta_data:
                    err_msg = str(meta_data["message"])
                err_detail = meta_data.get("detail")
            if _is_revision_conflict_message(err_msg, code=err_code, detail=meta_data):
                exp, act, did = _extract_revision_fields(meta_data)
                raise RevisionConflictError(
                    err_msg,
                    expected_revision=exp if exp is not None else sent_if_revision,
                    actual_revision=act,
                    doc_id=did or self._doc_id,
                    raw=meta_data,
                )
            raise ToolError(
                tool_name,
                err_msg,
                code=err_code,
                detail=err_detail,
                raw=dict(raw_result),
            )

        data: Any
        if images:
            merged: dict[str, Any] = dict(meta_dict)
            merged["image"] = {
                "mimeType": images[0].mime_type,
                "data": images[0].data_base64,
            }
            if len(images) > 1:
                merged["images"] = [
                    {"mimeType": im.mime_type, "data": im.data_base64} for im in images
                ]
            data = merged
        else:
            data = meta_data

        self._update_revision_from_payload(data)
        return ToolResponse(
            data=data,
            content=blocks,
            images=images,
            raw=dict(raw_result),
        )

    def _guard_exact_configuration(self, payload: Mapping[str, Any]) -> None:
        # Older desktops recognize the flag for set_kernel but silently
        # ignore it on configure. Check before sending any such mutation.
        nested = payload.get("params")
        nested_exact = nested.get("requireExact") if isinstance(nested, Mapping) else None
        exact = payload.get("requireExact", nested_exact)
        if nested_exact is not None and nested_exact != exact:
            raise ToolError("workspace", "Conflicting requireExact values for configure")
        if not exact:
            return
        if not self._initialized and self.auto_initialize:
            self.initialize()
        version = str(self._server_info.get("version", "")) if self._initialized else ""
        match = re.fullmatch(r"v?([0-9]+)\.([0-9]+)\.[0-9]+(?:[-+][\w.+-]+)?", version)
        if not match or tuple(map(int, match.groups())) < (3, 7):
            raise ToolError("workspace", "Exact configuration changes require openSolid Desktop 3.7 or later")

    def call_tool_raw(
        self,
        name: str,
        arguments: Mapping[str, Any] | None = None,
        *,
        if_revision: int | None | object = _UNSET,
        track_revision: bool | None = None,
        mutating: bool | None = None,
    ) -> ToolResponse:
        """Invoke ``tools/call`` and return the decoded :class:`ToolResponse`."""
        payload = dict(arguments or {})
        effective_track = self.track_revision if track_revision is None else track_revision
        is_mutating, is_doc_switch = self._classify_mutation(name, payload, mutating=mutating)

        config_edit = name == "workspace" and str(payload.get("action", "")).strip().lower() == "configure"
        if config_edit:
            self._guard_exact_configuration(payload)

        sent_if_revision: int | None = None
        if if_revision is not _UNSET:
            if isinstance(if_revision, int) and not isinstance(if_revision, bool):
                payload.setdefault("ifRevision", if_revision)
                sent_if_revision = if_revision
        elif effective_track and is_mutating and not is_doc_switch and self._revision is not None:
            payload.setdefault("ifRevision", self._revision)
            sent_if_revision = int(payload["ifRevision"])
            if self.send_doc_guard and (config_edit or name in ("assembly", "drawing", "build_part", "manage_feature", "ref_geom")):
                if self._doc_id:
                    payload.setdefault("docId", self._doc_id)
                if name in ("assembly", "drawing"):
                    payload.setdefault("revision", self._revision)

        if "ifRevision" in payload and sent_if_revision is None:
            val = payload["ifRevision"]
            if isinstance(val, int) and not isinstance(val, bool):
                sent_if_revision = val

        raw_result = self._rpc(
            "tools/call",
            {
                "name": name,
                "arguments": payload,
            },
        )
        return self._decode_tool_result(
            name,
            raw_result,
            sent_if_revision=sent_if_revision,
        )

    def call_tool(
        self,
        name: str,
        arguments: Mapping[str, Any] | None = None,
        *,
        if_revision: int | None | object = _UNSET,
        track_revision: bool | None = None,
        mutating: bool | None = None,
    ) -> Any:
        """Invoke ``tools/call`` and return the decoded JSON/data payload."""
        return self.call_tool_raw(
            name,
            arguments,
            if_revision=if_revision,
            track_revision=track_revision,
            mutating=mutating,
        ).data

    # --- 11 Typed openSolid MCP Tool Wrappers ---

    def workspace(
        self,
        action: str = "status",
        *,
        doc_kind: str | None = None,
        doc_id: str | None = None,
        path: str | Path | None = None,
        units: str | None = None,
        title: str | None = None,
        name: str | None = None,
        recovery_id: str | None = None,
        replace: bool | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        sketch_mode: str | None = None,
        configuration_id: str | int | None = None,
        configuration: str | None = None,
        search_roots: Sequence[str | Path] | None = None,
        report_only: bool | None = None,
        allow_partial: bool | None = None,
        recover_mates: bool | None = None,
        only_issues: bool | None = None,
        offset: int | None = None,
        limit: int | None = None,
        **extra: Any,
    ) -> dict[str, Any]:
        """Call ``workspace`` tool (tabs, files, units, undo/redo, rebuild, configure)."""
        opts = dict(params or {})
        opts.update(_drop_none({
            "sketchMode": sketch_mode,
            "configurationId": str(configuration_id) if configuration_id is not None else None,
            "configuration": configuration,
            "searchRoots": [str(p) for p in search_roots] if search_roots is not None else None,
            "reportOnly": report_only,
            "allowPartial": allow_partial,
            "recoverMates": recover_mates,
            "onlyIssues": only_issues,
            "offset": offset,
            "limit": limit,
        }))
        args = _drop_none(
            {
                "action": action,
                "docKind": doc_kind,
                "docId": doc_id,
                "path": str(path) if path is not None else None,
                "units": units,
                "title": title,
                "name": name,
                "recoveryId": recovery_id,
                "replace": replace,
                "params": opts if opts or params is not None else None,
            }
        )
        args.update(extra)
        res = self.call_tool("workspace", args, if_revision=if_revision)
        return res if isinstance(res, dict) else {"result": res}

    def preview_configuration(
        self,
        change: Mapping[str, Any],
        *,
        require_exact: bool = False,
        doc_id: str | None = None,
        if_revision: int | None = None,
        id: str | None = None,
        start: int | None = None,
        limit: int | None = None,
    ) -> dict[str, Any]:
        """Evaluate a design change on a copy of the active part (Desktop 3.7+).

        The returned docId and revision identify the unchanged source. Pass
        both to configure() when committing, even after intervening queries.
        Volume and deltaVolume are in cubic millimetres.
        """
        result = self.inspect(
            "design", kind="preview", id=id, start=start, limit=limit,
            doc_id=doc_id, if_revision=if_revision,
            params={"change": dict(change), "requireExact": require_exact},
        )
        # Older servers may ignore kind and return the current design table.
        if result.get("preview") is not True or result.get("committed") is not False:
            raise ToolError("inspect", "Configuration previews require openSolid Desktop 3.7 or later")
        if require_exact and result.get("exact") is not True:
            raise ToolError("inspect", "OCCT did not verify this configuration")
        return result

    def configure(
        self,
        change: Mapping[str, Any],
        *,
        require_exact: bool = False,
        doc_id: str | None = None,
        if_revision: int | None | object = _UNSET,
    ) -> dict[str, Any]:
        """Commit a design change as one undoable edit (Desktop 3.7+)."""
        return self.workspace(
            "configure", params=change, doc_id=doc_id, if_revision=if_revision,
            **({"requireExact": True} if require_exact else {}),
        )

    def select(
        self,
        kind: str,
        *,
        geometry: str | None = None,
        mode: str | None = None,
        radius: float | Mapping[str, float] | None = None,
        area: float | Mapping[str, float] | None = None,
        length: float | Mapping[str, float] | None = None,
        normal: Sequence[float] | None = None,
        axis: Sequence[float] | None = None,
        axis_point: Sequence[float] | None = None,
        center: Sequence[float] | None = None,
        furthest: Sequence[float] | None = None,
        adjacent_to: Sequence[str] | None = None,
        angle_tolerance: float | None = None,
        tolerance: float | None = None,
        convex: bool | None = None,
        cylinder_root: bool | None = None,
        doc_id: str | None = None,
        if_revision: int | None = None,
        body_index: int | None = None,
        feature_id: str | None = None,
        start: int | None = None,
        limit: int | None = None,
    ) -> dict[str, Any]:
        """Query faces or edges. mode="one" fails on missing or ambiguous matches."""
        options = _drop_none({
            "geometry": geometry,
            "mode": mode,
            "radius": radius,
            "area": area,
            "length": length,
            "normal": list(normal) if normal is not None else None,
            "axis": list(axis) if axis is not None else None,
            "axisPoint": list(axis_point) if axis_point is not None else None,
            "center": list(center) if center is not None else None,
            "furthest": list(furthest) if furthest is not None else None,
            "adjacentTo": list(adjacent_to) if adjacent_to is not None else None,
            "angleTolerance": angle_tolerance,
            "tolerance": tolerance,
            "convex": convex,
            "cylinderRoot": cylinder_root,
            "bodyIndex": body_index,
            "featureId": feature_id,
        })
        return self.inspect("select", kind=kind, doc_id=doc_id, if_revision=if_revision,
                            start=start, limit=limit, params=options)

    def inspect(
        self,
        what: str = "summary",
        *,
        kind: str | None = None,
        view: str | None = None,
        at: Sequence[float] | None = None,
        probes: Sequence[Sequence[float]] | None = None,
        layers: int | None = None,
        offset: float | None = None,
        map_width: int | None = None,
        start: int | None = None,
        doc_id: str | None = None,
        if_revision: int | None = None,
        id: str | None = None,
        sketch_id: str | None = None,
        feature_id: str | None = None,
        frame_id: str | None = None,
        body_index: int | None = None,
        body_indices: Sequence[int] | None = None,
        planar_only: bool | None = None,
        normal: Sequence[float] | None = None,
        origin: Sequence[float] | None = None,
        direction: Sequence[float] | None = None,
        density: float | None = None,
        angle: float | None = None,
        refs: Sequence[Mapping[str, Any]] | None = None,
        limit: int | None = None,
        width: int | None = None,
        height: int | None = None,
        format: str | None = None,
        quality: int | None = None,
        keep_camera: bool | None = None,
        source: str | None = None,
        include_meta: bool | None = None,
        standard: str | None = None,
        profile_type: str | None = None,
        category: str | None = None,
        size: str | None = None,
        params: Mapping[str, Any] | None = None,
        reference_doc_id: str | None = None,
        reference_revision: int | None = None,
        uv: Sequence[float] | None = None,
        patch: int | None = None,
        pole: Sequence[int] | None = None,
        through_point: Sequence[int] | None = None,
        boundary: Mapping[str, Any] | None = None,
        **extra: Any,
    ) -> dict[str, Any]:
        """Call ``inspect`` tool (read-only geometry, topology, eval, snapshot)."""
        opts = dict(params or {})
        opts.update(_drop_none({
            "bodyIndices": list(body_indices) if body_indices is not None else None,
            "referenceDocId": reference_doc_id,
            "referenceRevision": reference_revision,
            "uv": list(uv) if uv is not None else None,
            "patch": patch,
            "pole": list(pole) if pole is not None else None,
            "throughPoint": list(through_point) if through_point is not None else None,
            "boundary": dict(boundary) if boundary is not None else None,
        }))
        args = _drop_none(
            {
                "what": what,
                "kind": kind,
                "view": view,
                "at": list(at) if at is not None else None,
                "probes": [list(p) for p in probes] if probes is not None else None,
                "layers": layers,
                "offset": offset,
                "mapWidth": map_width,
                "start": start,
                "docId": doc_id,
                "ifRevision": if_revision,
                "id": id,
                "sketchId": sketch_id,
                "featureId": feature_id,
                "frameId": frame_id,
                "bodyIndex": body_index,
                "planarOnly": planar_only,
                "normal": list(normal) if normal is not None else None,
                "origin": list(origin) if origin is not None else None,
                "direction": list(direction) if direction is not None else None,
                "density": density,
                "angle": angle,
                "refs": [dict(r) for r in refs] if refs is not None else None,
                "limit": limit,
                "width": width,
                "height": height,
                "format": format,
                "quality": quality,
                "keepCamera": keep_camera,
                "source": source,
                "includeMeta": include_meta,
                "standard": standard,
                "profileType": profile_type,
                "category": category,
                "size": size,
                "params": opts if opts or params is not None else None,
            }
        )
        args.update(extra)
        res = self.call_tool("inspect", args, mutating=False)
        return res if isinstance(res, dict) else {"result": res}

    def snapshot(
        self,
        *,
        view: str = "iso",
        doc_id: str | None = None,
        if_revision: int | None = None,
        width: int | None = None,
        height: int | None = None,
        format: str | None = None,
        quality: int | None = None,
        keep_camera: bool | None = None,
        source: str | None = None,
        include_meta: bool | None = None,
        normal: Sequence[float] | None = None,
        origin: Sequence[float] | None = None,
        **extra: Any,
    ) -> SnapshotImage:
        """Capture a viewport image, optionally requiring a specific document and revision."""
        args = _drop_none(
            {
                "what": "snapshot",
                "view": view,
                "docId": doc_id,
                "ifRevision": if_revision,
                "width": width,
                "height": height,
                "format": format,
                "quality": quality,
                "keepCamera": keep_camera,
                "source": source,
                "includeMeta": include_meta,
                "normal": list(normal) if normal is not None else None,
                "origin": list(origin) if origin is not None else None,
            }
        )
        args.update(extra)
        resp = self.call_tool_raw("inspect", args, mutating=False)
        if not resp.images:
            raise ToolError("inspect", "snapshot returned no image block", raw=resp.raw)
        return resp.images[0]

    def create_primitive(
        self,
        kind: str,
        *,
        op: str = "boss",
        plane: str | None = None,
        face_topo_id: str | None = None,
        offset: float | None = None,
        center: Sequence[float] | None = None,
        origin: Sequence[float] | None = None,
        normal: Sequence[float] | None = None,
        width: float | None = None,
        height: float | None = None,
        depth: float | None = None,
        size: float | None = None,
        radius: float | None = None,
        diameter: float | None = None,
        radius1: float | None = None,
        diameter1: float | None = None,
        radius2: float | None = None,
        diameter2: float | None = None,
        outer_radius: float | None = None,
        outer_diameter: float | None = None,
        inner_radius: float | None = None,
        inner_diameter: float | None = None,
        wall: float | None = None,
        sides: int | None = None,
        inscribed: bool | None = None,
        midplane: bool | None = None,
        reverse: bool | None = None,
        merge: bool | None = None,
        name: str | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        **extra: Any,
    ) -> MutationSummary:
        """Call ``create_primitive`` tool (box, cylinder, cone, sphere, prism, tube)."""
        args = _drop_none(
            {
                "kind": kind,
                "op": op,
                "plane": plane,
                "faceTopoId": face_topo_id,
                "offset": offset,
                "center": list(center) if center is not None else None,
                "origin": list(origin) if origin is not None else None,
                "normal": list(normal) if normal is not None else None,
                "width": width,
                "height": height,
                "depth": depth,
                "size": size,
                "radius": radius,
                "diameter": diameter,
                "radius1": radius1,
                "diameter1": diameter1,
                "radius2": radius2,
                "diameter2": diameter2,
                "outerRadius": outer_radius,
                "outerDiameter": outer_diameter,
                "innerRadius": inner_radius,
                "innerDiameter": inner_diameter,
                "wall": wall,
                "sides": sides,
                "inscribed": inscribed,
                "midplane": midplane,
                "reverse": reverse,
                "merge": merge,
                "name": name,
                "params": dict(params) if params is not None else None,
            }
        )
        args.update(extra)
        res = self.call_tool("create_primitive", args, if_revision=if_revision)
        return MutationSummary.from_dict(res if isinstance(res, dict) else {})

    def create_feature(
        self,
        kind: str,
        *,
        op: str | None = None,
        sketch_id: str | None = None,
        plane: str | None = None,
        face_topo_id: str | None = None,
        offset: float | None = None,
        profile: Mapping[str, Any] | None = None,
        holes: Sequence[Mapping[str, Any]] | None = None,
        profiles: Sequence[Mapping[str, Any]] | None = None,
        ruled: bool | None = None,
        loft_continuity: str | None = None,
        profile_sketch_ids: Sequence[str] | None = None,
        depth: float | None = None,
        depth2: float | None = None,
        end_condition: str | None = None,
        target_datum_id: str | None = None,
        reverse: bool | None = None,
        midplane: bool | None = None,
        both: bool | None = None,
        through: bool | None = None,
        angle: float | None = None,
        angle2: float | None = None,
        axis: str | None = None,
        radius: float | None = None,
        distance: float | None = None,
        distance2: float | None = None,
        chamfer_angle: float | None = None,
        tangent_prop: bool | None = None,
        thickness: float | None = None,
        shell_outward: bool | None = None,
        body_indices: Sequence[int] | None = None,
        combine_op: str | None = None,
        mirror_plane: str | None = None,
        consume_bodies: Sequence[int] | None = None,
        keep_bodies: bool | None = None,
        edge_topo_ids: Sequence[str] | None = None,
        edge_filter: str | None = None,
        face_topo_ids: Sequence[str] | None = None,
        face_filter: str | None = None,
        merge: bool | None = None,
        name: str | None = None,
        sheet: Mapping[str, Any] | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        net: Mapping[str, Any] | None = None,
        network: Mapping[str, Any] | None = None,
        continuity: str | None = None,
        blend_ends: Sequence[Mapping[str, Any]] | None = None,
        surface_ids: Sequence[str] | None = None,
        source_feature: str | None = None,
        require_exact: bool | None = None,
        **extra: Any,
    ) -> MutationSummary:
        """Call ``create_feature`` tool (extrude, revolve, hole, fillet, chamfer, shell, etc.)."""
        opts = dict(params or {})
        opts.update(_drop_none({
            "bodyIndices": list(body_indices) if body_indices is not None else None,
            "combineOp": combine_op,
            "mirrorPlane": mirror_plane,
            "consumeBodies": list(consume_bodies) if consume_bodies is not None else None,
            "keepBodies": keep_bodies,
            "net": dict(net) if net is not None else None,
            "network": dict(network) if network is not None else None,
            "loftContinuity": loft_continuity,
            "targetDatumId": target_datum_id,
            "continuity": continuity,
            "blendEnds": [dict(e) for e in blend_ends] if blend_ends is not None else None,
            "surfaceIds": list(surface_ids) if surface_ids is not None else None,
            "sourceFeature": source_feature,
            "requireExact": require_exact,
        }))
        args = _drop_none(
            {
                "kind": kind,
                "op": op,
                "sketchId": sketch_id,
                "plane": plane,
                "faceTopoId": face_topo_id,
                "offset": offset,
                "profile": dict(profile) if profile is not None else None,
                "holes": [dict(h) for h in holes] if holes is not None else None,
                "profiles": [dict(p) for p in profiles] if profiles is not None else None,
                "ruled": ruled,
                "profileSketchIds": list(profile_sketch_ids) if profile_sketch_ids is not None else None,
                "depth": depth,
                "depth2": depth2,
                "endCondition": end_condition,
                "reverse": reverse,
                "midplane": midplane,
                "both": both,
                "through": through,
                "angle": angle,
                "angle2": angle2,
                "axis": axis,
                "radius": radius,
                "distance": distance,
                "distance2": distance2,
                "chamferAngle": chamfer_angle,
                "tangentProp": tangent_prop,
                "thickness": thickness,
                "shellOutward": shell_outward,
                "edgeTopoIds": list(edge_topo_ids) if edge_topo_ids is not None else None,
                "edgeFilter": edge_filter,
                "faceTopoIds": list(face_topo_ids) if face_topo_ids is not None else None,
                "faceFilter": face_filter,
                "merge": merge,
                "name": name,
                "sheet": dict(sheet) if sheet is not None else None,
                "params": opts if opts or params is not None else None,
            }
        )
        args.update(extra)
        res = self.call_tool("create_feature", args, if_revision=if_revision)
        return MutationSummary.from_dict(res if isinstance(res, dict) else {})

    def build_part(
        self,
        ops: Sequence[Mapping[str, Any]],
        *,
        new_part: bool | None = None,
        dry_run: bool | None = None,
        inspect: Mapping[str, Any] | None = None,
        reference_guard: Mapping[str, Any] | None = None,
        doc_id: str | None = None,
        title: str | None = None,
        units: str | None = None,
        rollback_on_error: bool | None = None,
        if_revision: int | None | object = _UNSET,
        require_exact: bool | None = None,
        **extra: Any,
    ) -> BuildPartResult:
        """Build a part, or try the same operations with dry_run=True.

        With dry_run=True use inspect={"what": "exact"} for B-Rep metrics
        or inspect={"what": "compare"} for changes from the current part.
        A comparison can also name a second open referenceDocId. Review the
        result and replay ops with **preview.commit_guard to guard both tabs.
        """
        args = _drop_none(
            {
                "requireExact": require_exact,
                "ops": [dict(op) for op in ops],
                "newPart": new_part,
                "dryRun": dry_run,
                "inspect": dict(inspect) if inspect is not None else None,
                "referenceGuard": dict(reference_guard) if reference_guard is not None else None,
                "docId": doc_id,
                "title": title,
                "units": units,
                "rollbackOnError": rollback_on_error,
            }
        )
        args.update(extra)
        res = self.call_tool("build_part", args, if_revision=if_revision)
        return BuildPartResult.from_dict(res if isinstance(res, dict) else {})

    def manage_feature(
        self,
        action: str,
        *,
        feature_id: str | None = None,
        before_id: str | None = None,
        name: str | None = None,
        visible: bool | None = None,
        kind: str | None = None,
        cascade: bool | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        **extra: Any,
    ) -> dict[str, Any]:
        """Call ``manage_feature`` tool (get, update, pmi, delete, suppress, reorder, rollback, rename, set_visible)."""
        args = _drop_none(
            {
                "action": action,
                "featureId": feature_id,
                "beforeId": before_id,
                "name": name,
                "visible": visible,
                "kind": kind,
                "cascade": cascade,
                "params": dict(params) if params is not None else None,
            }
        )
        args.update(extra)
        is_ro = action.strip().lower() == "get"
        res = self.call_tool(
            "manage_feature",
            args,
            if_revision=if_revision,
            mutating=False if is_ro else None,
        )
        return res if isinstance(res, dict) else {"result": res}

    def ref_geom(
        self,
        action: str,
        *,
        id: str | None = None,
        name: str | None = None,
        kind: str | None = None,
        base: str | None = None,
        face_topo_id: str | None = None,
        edge_topo_id: str | None = None,
        point_ids: Sequence[str] | None = None,
        vertex_ids: Sequence[str] | None = None,
        plane1: str | None = None,
        plane2: str | None = None,
        flip: bool | None = None,
        datum: Mapping[str, Any] | None = None,
        distance: float | None = None,
        from_end: bool | None = None,
        fraction: float | None = None,
        second_id: str | None = None,
        doc_id: str | None = None,
        material_id: str | None = None,
        body_id: str | None = None,
        cascade: bool | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        **extra: Any,
    ) -> dict[str, Any]:
        """Call ``ref_geom`` tool (planes, axes, points, frames, 3D curves, materials)."""
        opts = dict(params or {})
        position = _drop_none({"distance": distance, "fromEnd": from_end, "fraction": fraction})
        if datum is not None or position:
            data = dict(opts.get("datum", {}))
            data.update(datum or {})
            data.update(position)
            opts["datum"] = data
        opts.update(_drop_none({
            "materialId": material_id,
            "bodyId": body_id,
            "pointIds": list(point_ids) if point_ids is not None else None,
            "vertexIds": list(vertex_ids) if vertex_ids is not None else None,
            "plane1": plane1,
            "plane2": plane2,
            "flip": flip,
            "secondId": second_id,
        }))
        args = _drop_none(
            {
                "action": action,
                "id": id,
                "name": name,
                "kind": kind,
                "base": base,
                "faceTopoId": face_topo_id,
                "edgeTopoId": edge_topo_id,
                "docId": doc_id,
                "cascade": cascade,
                "params": opts if opts or params is not None else None,
            }
        )
        args.update(extra)
        res = self.call_tool("ref_geom", args, if_revision=if_revision)
        return res if isinstance(res, dict) else {"result": res}

    def sketch(
        self,
        action: str,
        *,
        sketch_id: str | None = None,
        doc_id: str | None = None,
        plane: str | None = None,
        face_topo_id: str | None = None,
        edge_topo_id: str | None = None,
        selection: str | None = None,
        entities: Sequence[Mapping[str, Any]] | None = None,
        entity_ids: Sequence[str] | None = None,
        entity_id: str | None = None,
        point_index: int | None = None,
        point: Sequence[float] | None = None,
        delta: Sequence[float] | None = None,
        radius: float | None = None,
        contacts: Sequence[Mapping[str, Any]] | None = None,
        preview: bool | None = None,
        cascade: bool | None = None,
        source_dimension: str | None = None,
        dimension_id: str | None = None,
        value: float | None = None,
        label_pos: Sequence[float] | None = None,
        restore_label: bool | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        **extra: Any,
    ) -> dict[str, Any]:
        """Call ``sketch`` tool (2D/3D parametric sketch creation, entities, constraints, repair)."""
        opts = dict(params or {})
        opts.update(_drop_none({
            "sourceDimension": source_dimension, "dimensionId": dimension_id, "value": value,
            "labelPos": list(label_pos) if label_pos is not None else None, "restoreLabel": restore_label,
        }))
        args = _drop_none(
            {
                "action": action,
                "sketchId": sketch_id,
                "docId": doc_id,
                "plane": plane,
                "faceTopoId": face_topo_id,
                "edgeTopoId": edge_topo_id,
                "selection": selection,
                "entities": [dict(e) for e in entities] if entities is not None else None,
                "entityIds": list(entity_ids) if entity_ids is not None else None,
                "entityId": entity_id,
                "pointIndex": point_index,
                "point": list(point) if point is not None else None,
                "delta": list(delta) if delta is not None else None,
                "radius": radius,
                "contacts": [dict(c) for c in contacts] if contacts is not None else None,
                "preview": preview,
                "cascade": cascade,
                "params": opts or None,
            }
        )
        args.update(extra)
        res = self.call_tool("sketch", args, if_revision=if_revision)
        return res if isinstance(res, dict) else {"result": res}

    def export(
        self,
        format: str,
        path: str | Path,
        *,
        frame_id: str | None = None,
        sketch_id: str | None = None,
        body_index: int | None = None,
        body_indices: Sequence[int] | None = None,
        doc_id: str | None = None,
        if_revision: int | None = None,
        params: Mapping[str, Any] | None = None,
        **extra: Any,
    ) -> ExportResult:
        """Call ``export`` tool (STEP, IGES, STL, 3MF, OBJ, SVG, DXF, PDF, CSV)."""
        opts = dict(params or {})
        opts.update(_drop_none({
            "bodyIndex": body_index,
            "bodyIndices": list(body_indices) if body_indices is not None else None,
            "docId": doc_id,
            "ifRevision": if_revision,
        }))
        args = _drop_none(
            {
                "format": format,
                "path": str(path),
                "frameId": frame_id,
                "sketchId": sketch_id,
                "params": opts or None,
            }
        )
        args.update(extra)
        res = self.call_tool("export", args, mutating=False)
        return ExportResult.from_dict(res if isinstance(res, dict) else {})

    def assembly(
        self,
        action: str,
        *,
        component_id: str | None = None,
        against_id: str | None = None,
        direction: Sequence[float] | None = None,
        min_offset: float | None = None,
        max_offset: float | None = None,
        intervals: int | None = None,
        tolerance: float | None = None,
        feature_id: str | None = None,
        mate_id: str | None = None,
        mate_kind: str | None = None,
        name: str | None = None,
        source_doc_id: str | None = None,
        source_path: str | Path | None = None,
        doc_id: str | None = None,
        revision: int | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        **extra: Any,
    ) -> dict[str, Any]:
        """Call ``assembly`` for components, mates, interference, sampled travel or mass."""
        opts = dict(params or {})
        opts.update(_drop_none({
            "againstId": against_id,
            "direction": list(direction) if direction is not None else None,
            "minOffset": min_offset,
            "maxOffset": max_offset,
            "intervals": intervals,
            "tolerance": tolerance,
        }))
        args = _drop_none(
            {
                "action": action,
                "componentId": component_id,
                "featureId": feature_id,
                "mateId": mate_id,
                "mateKind": mate_kind,
                "name": name,
                "sourceDocId": source_doc_id,
                "sourcePath": str(source_path) if source_path is not None else None,
                "docId": doc_id,
                "revision": revision,
                "params": opts if opts or params is not None else None,
            }
        )
        args.update(extra)
        res = self.call_tool("assembly", args, if_revision=if_revision)
        return res if isinstance(res, dict) else {"result": res}

    def drawing(
        self,
        action: str,
        *,
        id: str | None = None,
        source_doc_id: str | None = None,
        sheet_id: str | None = None,
        view_id: str | None = None,
        name: str | None = None,
        doc_id: str | None = None,
        revision: int | None = None,
        params: Mapping[str, Any] | None = None,
        if_revision: int | None | object = _UNSET,
        **extra: Any,
    ) -> dict[str, Any]:
        """Call ``drawing`` tool (sheets, views, dimensions, GD&T, BOM, welds, tables)."""
        args = _drop_none(
            {
                "action": action,
                "id": id,
                "sourceDocId": source_doc_id,
                "sheetId": sheet_id,
                "viewId": view_id,
                "name": name,
                "docId": doc_id,
                "revision": revision,
                "params": dict(params) if params is not None else None,
            }
        )
        args.update(extra)
        res = self.call_tool("drawing", args, if_revision=if_revision)
        return res if isinstance(res, dict) else {"result": res}
