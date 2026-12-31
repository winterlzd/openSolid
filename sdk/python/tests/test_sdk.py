"""Comprehensive unittest suite for the openSolid zero-dependency Python SDK."""

from __future__ import annotations

import base64
import json
import os
import stat
import sys
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

# Ensure sdk/python is importable regardless of working directory.
SDK_ROOT = Path(__file__).resolve().parents[1]
if str(SDK_ROOT) not in sys.path:
    sys.path.insert(0, str(SDK_ROOT))

from opensolid import (
    BuildPartResult,
    CLICheckResult,
    CLIError,
    CLINotFoundError,
    ExportResult,
    JSONRPCError,
    MutationSummary,
    OpenSolidCLI,
    OpenSolidClient,
    RevisionConflictError,
    SessionError,
    SnapshotImage,
    ToolError,
    TransportError,
    __version__,
)


ALL_11_TOOLS = [
    "workspace",
    "inspect",
    "create_primitive",
    "create_feature",
    "build_part",
    "manage_feature",
    "ref_geom",
    "sketch",
    "export",
    "assembly",
    "drawing",
]


class _MockMCPState:
    def __init__(self) -> None:
        self.lock = threading.Lock()
        self.session_counter = 0
        self.sessions: dict[str, dict[str, Any]] = {}
        self.require_session = True
        self.version = "0.2.0"
        self.doc_id = "doc-1"
        self.doc_type = "part"
        self.title = "Part1"
        self.units = "mm"
        self.revision = 1
        self.feature_count = 0
        self.calls: list[dict[str, Any]] = []
        self.force_http_409 = False
        self.force_jsonrpc_conflict = False
        self.force_http_500 = False
        self.force_sse_response = False

    def reset_calls(self) -> None:
        with self.lock:
            self.calls.clear()


class _MockMCPHandler(BaseHTTPRequestHandler):
    server: _MockMCPHTTPServer  # type: ignore[assignment]

    def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
        return

    def _write_json(
        self,
        status: int,
        payload: Any,
        headers: dict[str, str] | None = None,
    ) -> None:
        raw = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        if headers:
            for k, v in headers.items():
                self.send_header(k, v)
        self.end_headers()
        self.wfile.write(raw)

    def _write_sse_json(
        self,
        payload: Any,
        headers: dict[str, str] | None = None,
    ) -> None:
        raw = f"event: message\ndata: {json.dumps(payload)}\n\n".encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Content-Length", str(len(raw)))
        if headers:
            for k, v in headers.items():
                self.send_header(k, v)
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:  # noqa: N802
        state = self.server.state
        if self.path == "/health":
            self._write_json(
                200,
                {
                    "status": "ok",
                    "name": "openSolid",
                    "version": "0.2.0",
                    "protocol": "mcp-streamable-http",
                    "tools": len(ALL_11_TOOLS),
                },
            )
            return
        self._write_json(404, {"error": "not found"})

    def do_DELETE(self) -> None:  # noqa: N802
        state = self.server.state
        if self.path != "/mcp":
            self._write_json(404, {"error": "not found"})
            return
        sid = self.headers.get("Mcp-Session-Id", "").strip()
        if not sid:
            self._write_json(400, {"error": "missing Mcp-Session-Id header"})
            return
        with state.lock:
            existed = state.sessions.pop(sid, None) is not None
        if not existed:
            self._write_json(404, {"error": "session not found"})
            return
        self.send_response(204)
        self.end_headers()

    def do_POST(self) -> None:  # noqa: N802
        state = self.server.state
        if self.path != "/mcp":
            self._write_json(404, {"error": "not found"})
            return

        if state.force_http_500:
            self._write_json(500, {"error": "internal mock server error"})
            return

        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length).decode("utf-8")
        req = json.loads(body)
        method = req.get("method", "")
        req_id = req.get("id")
        params = req.get("params") or {}
        sid = self.headers.get("Mcp-Session-Id", "").strip()

        if method != "initialize":
            if sid:
                with state.lock:
                    if sid not in state.sessions:
                        self._write_json(404, {"error": "session not found"})
                        return
            elif state.require_session:
                self._write_json(400, {"error": "missing Mcp-Session-Id header"})
                return

        # Notification
        if req_id is None:
            if method == "notifications/initialized" and sid:
                with state.lock:
                    if sid in state.sessions:
                        state.sessions[sid]["initialized"] = True
            self.send_response(202)
            self.end_headers()
            return

        if method == "initialize":
            with state.lock:
                state.session_counter += 1
                new_sid = f"sess-{state.session_counter}"
                pv = params.get("protocolVersion", "2025-06-18")
                state.sessions[new_sid] = {
                    "protocolVersion": pv,
                    "initialized": False,
                    "clientInfo": params.get("clientInfo"),
                }
            self._write_json(
                200,
                {
                    "jsonrpc": "2.0",
                    "id": req_id,
                    "result": {
                        "protocolVersion": pv,
                        "capabilities": {
                            "tools": {"listChanged": True},
                            "resources": {"listChanged": True},
                            "prompts": {"listChanged": True},
                        },
                        "serverInfo": {"name": "openSolid", "version": state.version},
                        "instructions": "openSolid parametric 3D CAD MCP",
                    },
                },
                headers={
                    "Mcp-Session-Id": new_sid,
                    "MCP-Protocol-Version": pv,
                },
            )
            return

        resp_headers = {}
        if sid:
            resp_headers["Mcp-Session-Id"] = sid

        if method == "ping":
            self._write_json(200, {"jsonrpc": "2.0", "id": req_id, "result": {}}, resp_headers)
            return

        if method == "tools/list":
            tools = [
                {
                    "name": name,
                    "description": f"{name} tool",
                    "inputSchema": {"type": "object"},
                }
                for name in ALL_11_TOOLS
            ]
            self._write_json(
                200,
                {"jsonrpc": "2.0", "id": req_id, "result": {"tools": tools}},
                resp_headers,
            )
            return

        if method == "resources/list":
            resources = [
                {"uri": "opensolid://workspace", "name": "workspace", "mimeType": "application/json"},
                {"uri": "opensolid://document/active", "name": "active_document", "mimeType": "application/json"},
            ]
            self._write_json(
                200,
                {"jsonrpc": "2.0", "id": req_id, "result": {"resources": resources}},
                resp_headers,
            )
            return

        if method == "resources/read":
            uri = params.get("uri", "")
            with state.lock:
                if uri == "opensolid://workspace":
                    content = {
                        "activeDocId": state.doc_id,
                        "docType": state.doc_type,
                        "revision": state.revision,
                    }
                elif uri == "opensolid://document/active":
                    content = {
                        "docId": state.doc_id,
                        "docType": state.doc_type,
                        "title": state.title,
                        "units": state.units,
                        "revision": state.revision,
                    }
                else:
                    self._write_json(
                        200,
                        {
                            "jsonrpc": "2.0",
                            "id": req_id,
                            "error": {"code": -32002, "message": f"resource not found: {uri}"},
                        },
                        resp_headers,
                    )
                    return
            self._write_json(
                200,
                {
                    "jsonrpc": "2.0",
                    "id": req_id,
                    "result": {
                        "contents": [
                            {
                                "uri": uri,
                                "mimeType": "application/json",
                                "text": json.dumps(content),
                            }
                        ]
                    },
                },
                resp_headers,
            )
            return

        if method == "prompts/list":
            self._write_json(
                200,
                {
                    "jsonrpc": "2.0",
                    "id": req_id,
                    "result": {"prompts": [{"name": "model_part", "description": "Modeling guide"}]},
                },
                resp_headers,
            )
            return

        if method == "prompts/get":
            name = params.get("name", "")
            if name != "model_part":
                self._write_json(
                    200,
                    {
                        "jsonrpc": "2.0",
                        "id": req_id,
                        "error": {"code": -32602, "message": f"unknown prompt: {name}"},
                    },
                    resp_headers,
                )
                return
            goal = (params.get("arguments") or {}).get("goal", "")
            self._write_json(
                200,
                {
                    "jsonrpc": "2.0",
                    "id": req_id,
                    "result": {
                        "description": "openSolid modeling workflow",
                        "messages": [
                            {"role": "user", "content": {"type": "text", "text": f"Goal: {goal}"}}
                        ],
                    },
                },
                resp_headers,
            )
            return

        if method == "tools/call":
            tool_name = params.get("name", "")
            args = params.get("arguments") or {}
            with state.lock:
                state.calls.append(
                    {
                        "name": tool_name,
                        "arguments": args,
                        "sessionId": sid,
                        "protocolVersion": self.headers.get("MCP-Protocol-Version", ""),
                    }
                )

            if state.force_http_409:
                self._write_json(
                    409,
                    {
                        "error": "revision_conflict",
                        "message": "HTTP 409 revision conflict",
                        "expectedRevision": args.get("ifRevision"),
                        "actualRevision": state.revision,
                        "docId": state.doc_id,
                    },
                    resp_headers,
                )
                return

            if state.force_jsonrpc_conflict:
                self._write_json(
                    200,
                    {
                        "jsonrpc": "2.0",
                        "id": req_id,
                        "error": {
                            "code": -32009,
                            "message": "revision mismatch on ifRevision",
                            "data": {
                                "expectedRevision": args.get("ifRevision"),
                                "actualRevision": state.revision,
                                "docId": state.doc_id,
                            },
                        },
                    },
                    resp_headers,
                )
                return

            if tool_name not in ALL_11_TOOLS:
                self._write_json(
                    200,
                    {
                        "jsonrpc": "2.0",
                        "id": req_id,
                        "error": {"code": -32602, "message": f"unknown tool: {tool_name}"},
                    },
                    resp_headers,
                )
                return

            result = self._handle_tool_call(tool_name, args)
            if state.force_sse_response:
                self._write_sse_json(
                    {"jsonrpc": "2.0", "id": req_id, "result": result},
                    resp_headers,
                )
                return
            self._write_json(
                200,
                {"jsonrpc": "2.0", "id": req_id, "result": result},
                resp_headers,
            )
            return

        self._write_json(
            200,
            {
                "jsonrpc": "2.0",
                "id": req_id,
                "error": {"code": -32601, "message": f"method not found: {method}"},
            },
            resp_headers,
        )

    def _json_tool_result(self, payload: Any, *, is_error: bool = False) -> dict[str, Any]:
        return {
            "content": [{"type": "text", "text": json.dumps(payload)}],
            "isError": is_error,
        }

    def _check_if_revision(self, args: dict[str, Any]) -> dict[str, Any] | None:
        state = self.server.state
        if "ifRevision" in args and args["ifRevision"] is not None:
            expected = args["ifRevision"]
            if expected != state.revision:
                return self._json_tool_result(
                    {
                        "error": "revision_conflict",
                        "message": f"stale ifRevision {expected}, current revision is {state.revision}",
                        "expectedRevision": expected,
                        "actualRevision": state.revision,
                        "docId": state.doc_id,
                    },
                    is_error=True,
                )
        return None

    def _summary(self, created_id: str = "") -> dict[str, Any]:
        state = self.server.state
        out: dict[str, Any] = {
            "docId": state.doc_id,
            "docType": state.doc_type,
            "title": state.title,
            "units": state.units,
            "revision": state.revision,
            "featureCount": state.feature_count,
            "bodyCount": 1 if state.feature_count > 0 else 0,
            "volume": 96000.0 if state.feature_count > 0 else 0.0,
            "bounds": {"min": [-50.0, -40.0, 0.0], "max": [50.0, 40.0, 12.0]},
        }
        if created_id:
            out["createdId"] = created_id
        return out

    def _handle_tool_call(self, name: str, args: dict[str, Any]) -> dict[str, Any]:
        state = self.server.state
        with state.lock:
            if name == "inspect":
                what = args.get("what", "summary")
                if what == "snapshot":
                    img_b64 = base64.b64encode(b"FAKEJPEGDATA").decode("ascii")
                    meta = {
                        "view": args.get("view", "iso"),
                        "width": args.get("width", 640),
                        "height": args.get("height", 480),
                        "docId": state.doc_id,
                        "revision": state.revision,
                    }
                    return {
                        "content": [
                            {"type": "image", "data": img_b64, "mimeType": "image/jpeg"},
                            {"type": "text", "text": json.dumps(meta)},
                        ]
                    }
                if what == "mass":
                    return self._json_tool_result({"mass": 0.7536, "volume": 96000.0, "density": 7850})
                if what == "faces":
                    return self._json_tool_result({"faces": [{"topoId": "f1:top", "planar": True}]})
                if what == "unknown_target":
                    return self._json_tool_result("unknown inspect target", is_error=True)
                return self._json_tool_result(self._summary())

            if name == "workspace":
                action = args.get("action", "status")
                if action == "status":
                    return self._json_tool_result(
                        {"activeDocId": state.doc_id, "docType": state.doc_type, "revision": state.revision}
                    )
                if action == "thumbnail":
                    return self._json_tool_result({
                        "tabId": args["docId"], "tabRevision": args.get("ifRevision"), "available": False
                    })
                if action == "new":
                    state.doc_id = "doc-2"
                    state.doc_type = args.get("docKind", "part")
                    state.title = args.get("title", "NewPart")
                    state.revision = 1
                    state.feature_count = 0
                    return self._json_tool_result(self._summary())
                if action == "save":
                    conflict = self._check_if_revision(args)
                    if conflict:
                        return conflict
                    return self._json_tool_result({"path": args.get("path"), "summary": self._summary()})
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                if action == "set_units":
                    state.units = args.get("units", "mm")
                state.revision += 1
                return self._json_tool_result(self._summary())

            if name == "create_primitive":
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                if args.get("kind") == "invalid":
                    return self._json_tool_result("unsupported primitive kind", is_error=True)
                state.revision += 1
                state.feature_count += 1
                return self._json_tool_result(self._summary(f"f{state.feature_count}"))

            if name == "create_feature":
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                state.revision += 1
                state.feature_count += 1
                return self._json_tool_result(self._summary(f"f{state.feature_count}"))

            if name == "build_part":
                if args.get("dryRun"):
                    return self._json_tool_result({
                        "ok": True, "committed": False, "dryRun": True,
                        "executed": len(args["ops"]),
                        "summary": {**self._summary(), "docId": "preview", "revision": 0},
                        "inspection": {"views": [{"view": args["inspect"]["view"]}]},
                        "commitGuard": {"docId": state.doc_id, "ifRevision": state.revision},
                    })
                if not args.get("newPart"):
                    conflict = self._check_if_revision(args)
                    if conflict:
                        return conflict
                else:
                    state.doc_id = "doc-batch"
                    state.title = args.get("title", "BatchPart")
                    state.revision = 0
                    state.feature_count = 0
                ops = args.get("ops") or []
                created = []
                for _ in ops:
                    state.feature_count += 1
                    created.append(f"f{state.feature_count}")
                state.revision += 1
                return self._json_tool_result(
                    {
                        "ok": True,
                        "executed": len(ops),
                        "createdIds": created,
                        "summary": self._summary(created[-1] if created else ""),
                        "check": {"valid": True, "watertight": True},
                    }
                )

            if name == "manage_feature":
                action = args.get("action", "get")
                if action == "get":
                    return self._json_tool_result({"featureId": args.get("featureId"), "params": {"depth": 12}})
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                state.revision += 1
                return self._json_tool_result(self._summary(args.get("featureId", "")))

            if name == "ref_geom":
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                state.revision += 1
                return self._json_tool_result(self._summary("rp1"))

            if name == "sketch":
                action = args.get("action", "")
                if action == "move" and args.get("preview"):
                    return self._json_tool_result({"preview": True, "revision": state.revision})
                if action in ("diagnose", "check_profile"):
                    return self._json_tool_result({"status": "fully", "extrudable": True})
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                state.revision += 1
                if action == "add_entities":
                    return self._json_tool_result({"createdIds": ["e1", "e2"], "summary": self._summary()})
                return self._json_tool_result(self._summary("sk1"))

            if name == "export":
                return self._json_tool_result(
                    {
                        "path": args.get("path"),
                        "format": args.get("format"),
                        "bytes": 2048,
                        "exact": {"model": {"solids": 1, "volume": 96000.0}},
                    }
                )

            if name == "assembly":
                action = args.get("action", "")
                if action == "linear_travel":
                    return self._json_tool_result({"docId": state.doc_id, "revision": state.revision,
                                                   "sampled": True, "ranges": []})
                if action == "inspect":
                    return self._json_tool_result({"docId": state.doc_id, "revision": state.revision, "components": []})
                if action == "create_from_parts":
                    state.doc_id = "asm-1"
                    state.doc_type = "assembly"
                    state.revision = 1
                    return self._json_tool_result(self._summary("asm-1"))
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                state.revision += 1
                return self._json_tool_result(
                    {"docId": state.doc_id, "revision": state.revision, "changed": True}
                )

            if name == "drawing":
                action = args.get("action", "")
                if action == "inspect":
                    return self._json_tool_result({"docId": state.doc_id, "revision": state.revision, "views": []})
                if action == "create_from_doc":
                    state.doc_id = "drw-1"
                    state.doc_type = "drawing"
                    state.revision = 1
                    return self._json_tool_result(self._summary("drw-1"))
                conflict = self._check_if_revision(args)
                if conflict:
                    return conflict
                state.revision += 1
                return self._json_tool_result(self._summary())

        return self._json_tool_result("unhandled", is_error=True)


class _MockMCPHTTPServer(ThreadingHTTPServer):
    def __init__(self, server_address: tuple[str, int], state: _MockMCPState) -> None:
        self.state = state
        super().__init__(server_address, _MockMCPHandler)


class TestOpenSolidMCPClient(unittest.TestCase):
    def setUp(self) -> None:
        self.state = _MockMCPState()
        self.httpd = _MockMCPHTTPServer(("127.0.0.1", 0), self.state)
        self.port = self.httpd.server_address[1]
        self.mcp_url = f"http://127.0.0.1:{self.port}/mcp"
        self.thread = threading.Thread(target=self.httpd.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self) -> None:
        self.httpd.shutdown()
        self.httpd.server_close()
        self.thread.join(timeout=2)

    def test_sketch_dimension_selectors(self) -> None:
        with OpenSolidClient(self.mcp_url) as client:
            client.sketch("update_dimension", sketch_id="sk2", doc_id="doc-1", source_dimension="D4", value=7.5)
            args = self.state.calls[-1]["arguments"]
            self.assertEqual(args["params"], {"sourceDimension": "D4", "value": 7.5})
            self.assertEqual(args["sketchId"], "sk2")
            self.assertEqual(args["docId"], "doc-1")
            client.sketch("update_dimension", sketch_id="sk2", source_dimension="D4", label_pos=(0, 0))
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"sourceDimension": "D4", "labelPos": [0, 0]})
            client.sketch("update_dimension", sketch_id="sk2", dimension_id="c9", restore_label=True)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"dimensionId": "c9", "restoreLabel": True})
            client.sketch("update_dimension", dimension_id="c9", value=0)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"dimensionId": "c9", "value": 0})

    def test_scoped_bodies_and_export_guard(self) -> None:
        with OpenSolidClient(self.mcp_url) as client:
            client.inspect()
            client.create_feature("combine", body_indices=(2, 0), combine_op="subtract")
            args = self.state.calls[-1]["arguments"]["params"]
            self.assertEqual(args, {"bodyIndices": [2, 0], "combineOp": "subtract"})
            client.inspect("exact", body_indices=(0, 1), density=2700)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"bodyIndices": [0, 1]})
            client.export("step-exact", "/tmp/selected.step", body_indices=[0], doc_id="doc-1", if_revision=2)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"],
                             {"bodyIndices": [0], "docId": "doc-1", "ifRevision": 2})

    def test_strict_configure_requires_supported_server(self) -> None:
        # 3.6 knows requireExact for other actions but ignores it on configure.
        change = {"action": "create", "name": "Tall"}
        for version in ("3.6.0", "3.6.90", "", "unknown"):
            with self.subTest(version=version):
                self.state.version = version
                client = OpenSolidClient(self.mcp_url)
                try:
                    with self.assertRaisesRegex(ToolError, "3.7"):
                        client.configure(change, require_exact=True)
                    with self.assertRaisesRegex(ToolError, "3.7"):
                        client.workspace("configure", params={**change, "requireExact": True})
                    with self.assertRaisesRegex(ToolError, "3.7"):
                        client.configure({**change, "requireExact": True})
                    self.assertFalse(self.state.calls, "strict change reached a legacy server")
                finally:
                    client.close()
        self.state.version = "3.10.0"
        client = OpenSolidClient(self.mcp_url)
        try:
            client.configure(change, require_exact=True)
            self.assertTrue(self.state.calls[-1]["arguments"]["requireExact"])
        finally:
            client.close()
        # Ordinary configuration changes remain available on older versions.
        self.state.version = "3.6.0"
        with OpenSolidClient(self.mcp_url) as client:
            client.configure(change)
            self.assertEqual(self.state.calls[-1]["arguments"]["action"], "configure")

    def test_configuration_preview_and_commit_guard(self) -> None:
        self.state.version = "3.7.0"
        change = {"action": "set", "parameters": {"$last.depth": "10mm"}}
        with OpenSolidClient(self.mcp_url) as client:
            client.inspect()
            # A server predating 3.7 returns the live table for unknown kinds.
            with self.assertRaisesRegex(ToolError, "3.7"):
                client.preview_configuration(change, id="$last", start=0, limit=1, require_exact=True,
                                             doc_id="doc-1", if_revision=1)
            self.assertEqual(self.state.calls[-1]["arguments"], {
                "what": "design", "kind": "preview", "id": "$last", "start": 0, "limit": 1,
                "params": {"change": change, "requireExact": True}, "docId": "doc-1", "ifRevision": 1,
            })
            client.configure(change, require_exact=True)
            self.assertEqual(self.state.calls[-1]["arguments"], {
                "action": "configure", "params": change, "docId": "doc-1", "ifRevision": 1, "requireExact": True,
            })
            with self.assertRaisesRegex(ToolError, "Conflicting"):
                client.configure({**change, "requireExact": False}, require_exact=True)
            client.configure(change, if_revision=None)
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])
            self.assertNotIn("docId", self.state.calls[-1]["arguments"])
            self.assertNotIn("requireExact", change)

    def test_numeric_views_and_preview_preserve_live_guard(self) -> None:
        with OpenSolidClient(self.mcp_url) as client:
            client.inspect()
            params = {"view": "top", "at": [0], "probes": [[1, 2]], "mapWidth": 0}
            client.inspect("views", view="top", at=(0,), probes=[(1, 2)], map_width=0,
                           doc_id="doc-1", if_revision=1)
            self.assertEqual(self.state.calls[-1]["arguments"], {
                "what": "views", **params, "docId": "doc-1", "ifRevision": 1,
            })
            client.inspect("section_view", offset=0, normal=(1, 1, 0))
            self.assertEqual(self.state.calls[-1]["arguments"]["offset"], 0)
            client.inspect("faces", start=0)
            self.assertEqual(self.state.calls[-1]["arguments"]["start"], 0)
            client.sketch("move", entity_id="$1", point_index=0, point=(1, 2), preview=True)
            self.assertEqual(self.state.calls[-1]["arguments"]["pointIndex"], 0)
            self.assertEqual(self.state.calls[-1]["arguments"]["entityId"], "$1")
            ops = [{"type": "primitive", "params": {"kind": "box", "size3": [4, 5, 6]}}]
            trial = client.build_part(ops, dry_run=True, inspect={"what": "views", **params})
            self.assertEqual(self.state.calls[-1]["arguments"]["docId"], "doc-1")
            self.assertIsNone(trial.comparison)
            self.assertIsNone(trial.exact_model)
            self.assertTrue(trial.dry_run)
            self.assertIsNone(trial.doc_id)
            self.assertIsNone(trial.revision)
            self.assertEqual(trial.inspection, {"views": [{"view": "top"}]})
            self.assertEqual(trial.commit_guard, {"docId": "doc-1", "ifRevision": 1})
            self.assertEqual(client.doc_id, "doc-1")
            self.assertEqual(client.revision, 1)
            self.assertNotIn("preview", client.revisions_by_doc)
            committed = client.build_part(ops, **trial.commit_guard)
            self.assertEqual(self.state.calls[-1]["arguments"], {"ops": ops, **trial.commit_guard})
            self.assertFalse(committed.dry_run)
            self.assertEqual(client.revision, 2)

    def test_preview_exact_and_reference_guard(self) -> None:
        ref = {"docId": "ref", "ifRevision": 3}
        guard = {"docId": "doc-1", "ifRevision": 1, "referenceGuard": ref}
        trial = BuildPartResult.from_dict({"dryRun": True, "ok": True, "executed": 1, "commitGuard": guard,
                                          "inspection": {"comparison": {"match": False}}})
        self.assertEqual(trial.comparison, {"match": False})
        self.assertEqual(BuildPartResult.from_dict({"inspection": {"model": {"volume": 6}}}).exact_model, {"volume": 6})
        with OpenSolidClient(self.mcp_url) as client:
            ops = [{"type": "primitive", "params": {"kind": "box", "size3": [4, 5, 6]}}]
            client.build_part(ops, **trial.commit_guard)
            self.assertEqual(self.state.calls[-1]["arguments"], {"ops": ops, **guard})
            client.build_part(ops, doc_id="doc-1", if_revision=2, reference_guard=ref)
            self.assertEqual(self.state.calls[-1]["arguments"]["referenceGuard"], ref)

    def test_linked_plane_arguments_and_guards(self) -> None:
        with OpenSolidClient(self.mcp_url) as c:
            state = c.workspace("status")
            c.ref_geom("add_plane", base="Front", point_ids=("pt2",), params={"offset": 4})
            sent = self.state.calls[-1]["arguments"]
            self.assertEqual(sent["params"], {"pointIds": ["pt2"], "offset": 4})
            self.assertEqual(sent["ifRevision"], state["revision"])
            self.assertEqual(sent["docId"], state["activeDocId"])
            c.ref_geom("edit_plane", id="rp1", kind="midplane", base="Front", second_id="rp2",
                       doc_id=state["activeDocId"], if_revision=c.revision)
            sent = self.state.calls[-1]["arguments"]
            self.assertEqual(sent["params"], {"secondId": "rp2"})
            self.assertEqual(sent["id"], "rp1")
            self.assertEqual(sent["docId"], state["activeDocId"])
            c.create_feature("extrude", plane="front", target_datum_id="$rp",
                             profile={"kind": "rect", "width": 10, "height": 5})
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"targetDatumId": "$rp"})
            c.ref_geom("point", kind="edge", edge_topo_id="edge1", distance=2.5, from_end=True)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"datum": {"distance": 2.5, "fromEnd": True}})
            c.ref_geom("point", kind="edge", edge_topo_id="edge1", fraction=.4)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"datum": {"fraction": .4}})

    def test_linked_axis_replacement(self) -> None:
        with OpenSolidClient(self.mcp_url) as c:
            state = c.workspace("status")
            c.ref_geom("add_axis", kind="pointPair", point_ids=("pt3", "pt4"), flip=False)
            sent = self.state.calls[-1]["arguments"]
            self.assertEqual(sent["params"], {"pointIds": ["pt3", "pt4"], "flip": False})
            self.assertEqual(sent["ifRevision"], state["revision"])
            self.assertEqual(sent["docId"], state["activeDocId"])
            previous = c.revision
            c.ref_geom("edit_axis", id="ra2", kind="pointNormal", point_ids=["pt3"], plane1="Front", flip=True)
            sent = self.state.calls[-1]["arguments"]
            self.assertEqual(sent["params"], {"pointIds": ["pt3"], "plane1": "Front", "flip": True})
            self.assertEqual(sent["id"], "ra2")
            self.assertEqual(sent["ifRevision"], previous)
            c.ref_geom("edit_axis", id="ra2", kind="twoPlane", plane1="rp5", plane2="Top")
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"plane1": "rp5", "plane2": "Top"})
            previous = c.revision
            c.ref_geom("add_axis", kind="vertexPair", vertex_ids=("vertex:a", "vertex:b"), flip=True)
            sent = self.state.calls[-1]["arguments"]
            self.assertEqual(sent["ifRevision"], previous)
            self.assertEqual(sent["params"], {"vertexIds": ["vertex:a", "vertex:b"], "flip": True})

    def test_native_import_and_surface_parameters(self) -> None:
        with OpenSolidClient(self.mcp_url) as c:
            c.workspace("open", path="example.sldprt", sketch_mode="require")
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"sketchMode": "require"})
            c.workspace("open", path="example.sldasm", configuration_id=0, recover_mates=True)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"configurationId": "0", "recoverMates": True})
            c.ref_geom("set_material", body_id="body1", material_id="aluminum_bronze")
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"bodyId": "body1", "materialId": "aluminum_bronze"})
            net = {"degreeU": 1, "degreeV": 1,
                   "points": [[[0, 0, 0], [8, 0, 0]], [[0, 6, 0], [8, 6, 4]]]}
            c.create_feature("surfaceNurbs", net=net, require_exact=True)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"net": net, "requireExact": True})
            c.create_feature("surfaceBoundary", network={"points": net["points"]})
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"network": {"points": net["points"]}})
            c.create_feature("surfaceLoft", profile_sketch_ids=["s1", "s2", "s3"], loft_continuity="natural")
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"loftContinuity": "natural"})
            ends = [{"side": "u1", "continuity": "G2"}, {"side": "v0", "continuity": "G1", "reverse": True, "gain": 1.2}]
            c.create_feature("surfaceBlend", surface_ids=["a", "b"], blend_ends=ends)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"surfaceIds": ["a", "b"], "blendEnds": ends})
            c.create_feature("thicken", source_feature="f5", thickness=1.5, midplane=True, require_exact=True)
            args = self.state.calls[-1]["arguments"]
            self.assertEqual(args["params"], {"sourceFeature": "f5", "requireExact": True})
            self.assertEqual(args["thickness"], 1.5)
            self.assertTrue(args["midplane"])
            probe = {"side": "v1", "t": 0.25, "reverse": True, "seam": 0.125}
            c.inspect("surfaces", id="f5", boundary=probe)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"boundary": probe})
            c.inspect("surfaces", id="f5", through_point=(1, 0))
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"throughPoint": [1, 0]})
            c.select("edge", geometry="circular", mode="one", radius={"max": 5}, axis_point=(1, 2, 3),
                     adjacent_to=["face1", "face2"], convex=False, body_index=0, tolerance=0)
            query = self.state.calls[-1]["arguments"]
            self.assertEqual((query["what"], query["kind"]), ("select", "edge"))
            self.assertEqual(query["params"], {"geometry": "circular", "mode": "one", "radius": {"max": 5},
                                              "axisPoint": [1, 2, 3], "adjacentTo": ["face1", "face2"],
                                              "convex": False, "bodyIndex": 0, "tolerance": 0})
            c.inspect("compare", reference_doc_id="part-A", reference_revision=10)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"referenceDocId": "part-A", "referenceRevision": 10})
            c.inspect("surfaces", uv=(0.5, 0.8), patch=0)
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"uv": [0.5, 0.8], "patch": 0})
            c.inspect("surfaces", id="f3", pole=(1, 0))
            self.assertEqual(self.state.calls[-1]["arguments"]["params"], {"pole": [1, 0]})
            c.build_part([{"type": "feature", "kind": "surfaceNurbs", "net": net}], require_exact=True)
            self.assertTrue(self.state.calls[-1]["arguments"]["requireExact"])

    def test_lifecycle_discovery_and_context_manager(self) -> None:
        with OpenSolidClient(self.mcp_url) as client:
            health = client.health()
            self.assertEqual(health["status"], "ok")
            self.assertEqual(health["tools"], 11)
            self.assertTrue(client.initialized)
            self.assertIsNotNone(client.session_id)
            self.assertEqual(client.server_info["name"], "openSolid")
            self.assertEqual(self.state.sessions[client.session_id]["clientInfo"]["version"], __version__)

            self.assertEqual(client.ping(), {})
            tools = client.list_tools()
            self.assertEqual([t.name for t in tools], ALL_11_TOOLS)

            resources = client.list_resources()
            self.assertEqual(len(resources), 2)
            active = client.read_resource("opensolid://document/active")
            self.assertEqual(active["docId"], "doc-1")
            self.assertEqual(client.revision, 1)

            prompts = client.list_prompts()
            self.assertEqual(prompts[0]["name"], "model_part")
            prompt = client.get_prompt("model_part", {"goal": "flange"})
            self.assertIn("flange", prompt["messages"][0]["content"]["text"])

            saved_sid = client.session_id

        self.assertFalse(client.initialized)
        self.assertIsNone(client.session_id)
        # Reusing an old session ID returns 404 -> SessionError.
        client._session_id = saved_sid  # noqa: SLF001
        client._initialized = True  # noqa: SLF001
        with self.assertRaises(SessionError):
            client.list_tools()

    def test_all_11_tool_wrappers_and_if_revision_tracking(self) -> None:
        with OpenSolidClient(self.mcp_url) as client:
            # 1. workspace (new switches doc and resets revision to 1)
            ws = client.workspace("new", doc_kind="part", title="Flange")
            self.assertEqual(ws["docId"], "doc-2")
            self.assertEqual(client.doc_id, "doc-2")
            self.assertEqual(client.revision, 1)

            # workspace("status") is read-only -> no ifRevision sent
            status = client.workspace("status")
            self.assertEqual(status["activeDocId"], "doc-2")
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            # Previews use a separate tab revision and cannot retarget a subsequent edit.
            peek = client.workspace("thumbnail", doc_id="doc-1", if_revision=9)
            self.assertEqual(peek["tabRevision"], 9)
            self.assertEqual((client.doc_id, client.revision), ("doc-2", 1))
            client.workspace("thumbnail", doc_id="doc-1")
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            # 2. create_primitive -> sends ifRevision=1, server increments to 2
            prim = client.create_primitive(
                "box", plane="front", width=100, height=80, depth=12
            )
            self.assertIsInstance(prim, MutationSummary)
            self.assertEqual(prim.created_id, "f1")
            self.assertEqual(prim.revision, 2)
            self.assertEqual(client.revision, 2)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 1)

            # 3. create_feature -> sends ifRevision=2, server increments to 3
            feat = client.create_feature(
                "chamfer", distance=1.5, edge_filter="top"
            )
            self.assertEqual(feat.created_id, "f2")
            self.assertEqual(client.revision, 3)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 2)

            # 4. manage_feature("get") is read-only; "update" sends ifRevision=3 -> 4
            got = client.manage_feature("get", feature_id="f1")
            self.assertEqual(got["featureId"], "f1")
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            upd = client.manage_feature("update", feature_id="f1", params={"depth": 15})
            self.assertEqual(upd["revision"], 4)
            self.assertEqual(client.revision, 4)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 3)
            self.assertEqual(self.state.calls[-1]["arguments"]["docId"], ws["docId"])
            self.assertNotIn("revision", self.state.calls[-1]["arguments"])

            # 5. ref_geom -> sends ifRevision=4 -> 5
            rg = client.ref_geom("add_plane", kind="offset", base="front", params={"offset": 10})
            self.assertEqual(rg["revision"], 5)
            self.assertEqual(client.revision, 5)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 4)
            self.assertEqual(self.state.calls[-1]["arguments"]["docId"], ws["docId"])

            # 6. sketch -> begin (5->6), add_entities (nested summary 6->7), diagnose (read-only), finish (7->8)
            sk_begin = client.sketch("begin", plane="front")
            self.assertEqual(sk_begin["revision"], 6)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 5)

            sk_ent = client.sketch("add_entities", entities=[{"kind": "circle", "r": 5}])
            self.assertEqual(sk_ent["createdIds"], ["e1", "e2"])
            self.assertEqual(client.revision, 7)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 6)

            sk_diag = client.sketch("diagnose")
            self.assertTrue(sk_diag["extrudable"])
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            client.sketch("finish")
            self.assertEqual(client.revision, 8)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 7)

            # 7. inspect (summary, mass, snapshot) -> read-only, no ifRevision
            mass = client.inspect("mass")
            self.assertAlmostEqual(mass["mass"], 0.7536)
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            snap = client.snapshot(view="iso")
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])
            guarded = client.snapshot(view="top", doc_id=client.doc_id, if_revision=client.revision)
            self.assertEqual(self.state.calls[-1]["arguments"], {
                "what": "snapshot", "view": "top", "docId": ws["docId"], "ifRevision": 8,
            })
            self.assertEqual(guarded.meta["revision"], 8)
            self.assertIsInstance(snap, SnapshotImage)
            self.assertEqual(snap.mime_type, "image/jpeg")
            self.assertEqual(snap.to_bytes(), b"FAKEJPEGDATA")
            with tempfile.TemporaryDirectory() as tmp:
                saved = snap.save(Path(tmp) / "snap.jpg")
                self.assertEqual(saved.read_bytes(), b"FAKEJPEGDATA")

            # 8. export -> read-only, returns ExportResult
            exp = client.export("step-exact", "/tmp/flange.step")
            self.assertIsInstance(exp, ExportResult)
            self.assertEqual(exp.format, "step-exact")
            self.assertEqual(exp.bytes, 2048)
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            # 9. build_part with new_part=True does NOT attach stale ifRevision
            bp = client.build_part(
                [{"type": "primitive", "params": {"kind": "box", "width": 10}}],
                new_part=True,
                title="Batch",
            )
            self.assertIsInstance(bp, BuildPartResult)
            self.assertTrue(bp.ok)
            self.assertEqual(bp.doc_id, "doc-batch")
            self.assertEqual(bp.revision, 1)
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            # build_part without new_part sends tracked ifRevision=1 -> 2
            bp2 = client.build_part([{"type": "feature", "params": {"kind": "chamfer", "distance": 1}}])
            self.assertEqual(bp2.revision, 2)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 1)

            # 10. assembly -> create_from_parts, inspect (ro), properties (sends ifRevision + docId + revision)
            client.assembly("create_from_parts", part_doc_ids=["doc-batch"])
            self.assertEqual(client.doc_id, "asm-1")
            self.assertEqual(client.revision, 1)
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            client.assembly("inspect")
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            report = client.assembly("linear_travel", component_id="c3", against_id="c2", direction=(0, 0, 1),
                                     min_offset=0, max_offset=100, intervals=12, tolerance=0.001,
                                     doc_id=client.doc_id, revision=client.revision)
            self.assertTrue(report["sampled"])
            self.assertEqual(self.state.calls[-1]["arguments"], {
                "action": "linear_travel", "componentId": "c3", "docId": "asm-1", "revision": 1,
                "params": {"againstId": "c2", "direction": [0, 0, 1], "minOffset": 0, "maxOffset": 100,
                           "intervals": 12, "tolerance": 0.001},
            })

            asm_prop = client.assembly("properties", component_id="c1", params={"material": "6061"})
            self.assertTrue(asm_prop["changed"])
            last_asm_args = self.state.calls[-1]["arguments"]
            self.assertEqual(last_asm_args["ifRevision"], 1)
            self.assertEqual(last_asm_args["docId"], "asm-1")
            self.assertEqual(last_asm_args["revision"], 1)
            self.assertEqual(client.revision, 2)

            # 11. drawing -> create_from_doc, inspect (ro), update_sheet (sends ifRevision + docId + revision)
            client.drawing("create_from_doc", source_doc_id="asm-1")
            self.assertEqual(client.doc_id, "drw-1")
            self.assertEqual(client.revision, 1)

            client.drawing("inspect")
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            client.drawing("update_sheet", params={"scale": 0.5})
            last_drw_args = self.state.calls[-1]["arguments"]
            self.assertEqual(last_drw_args["ifRevision"], 1)
            self.assertEqual(last_drw_args["docId"], "drw-1")
            self.assertEqual(last_drw_args["revision"], 1)
            self.assertEqual(client.revision, 2)

    def test_revision_conflict_and_error_handling(self) -> None:
        with OpenSolidClient(self.mcp_url) as client:
            client.create_primitive("box", width=10, height=10, depth=10)
            self.assertEqual(client.revision, 2)

            # Simulate an external GUI edit bumping server revision without client knowing.
            with self.state.lock:
                self.state.revision = 5

            with self.assertRaises(RevisionConflictError) as ctx:
                client.create_feature("chamfer", distance=1.0)
            self.assertEqual(ctx.exception.expected_revision, 2)
            self.assertEqual(ctx.exception.actual_revision, 5)
            self.assertEqual(ctx.exception.doc_id, "doc-1")

            # Passing if_revision=None skips the concurrency guard for one call.
            res = client.create_feature("chamfer", distance=1.0, if_revision=None)
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])
            self.assertEqual(res.revision, 6)
            self.assertEqual(client.revision, 6)

            # HTTP 409 conflict raises RevisionConflictError.
            self.state.force_http_409 = True
            with self.assertRaises(RevisionConflictError):
                client.create_primitive("box", width=5, height=5, depth=5)
            self.state.force_http_409 = False

            # JSON-RPC conflict error raises RevisionConflictError.
            self.state.force_jsonrpc_conflict = True
            with self.assertRaises(RevisionConflictError):
                client.create_primitive("box", width=5, height=5, depth=5)
            self.state.force_jsonrpc_conflict = False

            # Tool-level error raises ToolError.
            with self.assertRaises(ToolError) as tool_ctx:
                client.inspect("unknown_target")
            self.assertEqual(tool_ctx.exception.tool_name, "inspect")

            # Unknown JSON-RPC method/tool raises JSONRPCError.
            with self.assertRaises(JSONRPCError) as rpc_ctx:
                client.call_tool("nonexistent_tool", {})
            self.assertEqual(rpc_ctx.exception.code, -32602)

            # HTTP 500 raises TransportError.
            self.state.force_http_500 = True
            with self.assertRaises(TransportError) as http_ctx:
                client.ping()
            self.assertEqual(http_ctx.exception.status_code, 500)
            self.state.force_http_500 = False

    def test_unreachable_server_raises_transport_error(self) -> None:
        unused_port = self.port
        self.httpd.shutdown()
        self.httpd.server_close()
        client = OpenSolidClient(f"http://127.0.0.1:{unused_port}/mcp", timeout=1.0)
        with self.assertRaises(TransportError):
            client.initialize()

    def test_sse_response_and_track_revision_disabled(self) -> None:
        with OpenSolidClient(self.mcp_url, track_revision=False) as client:
            self.state.force_sse_response = True
            prim = client.create_primitive("cylinder", radius=10, depth=20)
            self.state.force_sse_response = False
            self.assertEqual(prim.revision, 2)
            self.assertNotIn("ifRevision", self.state.calls[-1]["arguments"])

            # Explicit if_revision overrides track_revision=False.
            prim2 = client.create_primitive("box", width=5, height=5, depth=5, if_revision=2)
            self.assertEqual(prim2.revision, 3)
            self.assertEqual(self.state.calls[-1]["arguments"]["ifRevision"], 2)


MOCK_CLI_SCRIPT = """#!/usr/bin/env python3
import json
import sys
from pathlib import Path

args = sys.argv[1:]
if not args:
    sys.stderr.write("missing subcommand\\n")
    sys.exit(2)

sub = args[0]

def log_call(entry):
    log_path = Path(__file__).with_name("cli_calls.jsonl")
    with log_path.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(entry) + "\\n")

if sub == "build":
    file_arg = args[1]
    sets = []
    config = None
    out = None
    i = 2
    while i < len(args):
        if args[i] == "--set":
            sets.append(args[i + 1])
            i += 2
        elif args[i] == "--config":
            config = args[i + 1]
            i += 2
        elif args[i] == "--out":
            out = args[i + 1]
            i += 2
        else:
            i += 1
    log_call({"sub": "build", "file": file_arg, "sets": sets, "config": config, "out": out})
    if out:
        Path(out).parent.mkdir(parents=True, exist_ok=True)
        Path(out).write_text(json.dumps({"builtFrom": file_arg, "sets": sets, "config": config}))
    print(json.dumps({"ok": True, "out": out, "sets": sets, "config": config}))
    sys.exit(0)

if sub == "inspect":
    file_arg = args[1]
    as_json = "--json" in args
    exact = "--exact" in args
    log_call({"sub": "inspect", "file": file_arg, "json": as_json, "exact": exact})
    payload = {"file": file_arg, "features": 3, "volume": 12000.0, "exactReady": exact}
    if as_json:
        print(json.dumps(payload))
    else:
        print(f"Summary for {file_arg}")
    sys.exit(0)

if sub == "export":
    file_arg = args[1]
    fmt = None
    out = None
    config = None
    i = 2
    while i < len(args):
        if args[i] == "--format":
            fmt = args[i + 1]
            i += 2
        elif args[i] == "--out":
            out = args[i + 1]
            i += 2
        elif args[i] == "--config":
            config = args[i + 1]
            i += 2
        else:
            i += 1
    log_call({"sub": "export", "file": file_arg, "format": fmt, "out": out, "config": config})
    Path(out).parent.mkdir(parents=True, exist_ok=True)
    Path(out).write_text(f"EXPORT {fmt} FROM {file_arg} CONFIG {config}\\n")
    print(json.dumps({"format": fmt, "out": out}))
    sys.exit(0)

if sub == "check":
    file_arg = args[1]
    strict = "--strict-exact" in args
    log_call({"sub": "check", "file": file_arg, "strict": strict})
    if "broken" in Path(file_arg).name or (strict and "approx" in Path(file_arg).name):
        print(json.dumps({"passed": False, "watertight": False, "exactReady": False}))
        sys.stderr.write("geometry check failed\\n")
        sys.exit(2)
    print(json.dumps({"passed": True, "watertight": True, "exactReady": True}))
    sys.exit(0)

if sub == "drawing":
    file_arg = args[1]
    fmt = args[args.index("--export") + 1]
    out = args[args.index("--out") + 1]
    log_call({"sub": "drawing", "file": file_arg, "format": fmt, "out": out})
    Path(out).parent.mkdir(parents=True, exist_ok=True)
    Path(out).write_text(f"DRAWING {fmt}\\n")
    print(json.dumps({"format": fmt, "out": out}))
    sys.exit(0)

if sub == "commands":
    log_call({"sub": "commands"})
    print(json.dumps([{"id": "part.extrude", "category": "part"}]))
    sys.exit(0)

sys.stderr.write(f"unknown subcommand: {sub}\\n")
sys.exit(1)
"""


class TestOpenSolidCLI(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp_dir = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp_dir.name)
        self.bin_path = self.root / "opensolid-cli"
        self.bin_path.write_text(MOCK_CLI_SCRIPT, encoding="utf-8")
        self.bin_path.chmod(self.bin_path.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
        self.log_path = self.root / "cli_calls.jsonl"
        self.part_path = self.root / "bracket.osd"
        self.part_path.write_text("{}", encoding="utf-8")
        if os.name == "nt":
            # CreateProcess does not interpret the test script's shebang.
            # Still exercise the SDK's real subprocess and error handling.
            script = str(self.bin_path)

            class ScriptCLI(OpenSolidCLI):
                def _run(self, args, **kwargs):
                    return super()._run([script, *args], **kwargs)

            self.cli = ScriptCLI(sys.executable)
        else:
            self.cli = OpenSolidCLI(self.bin_path)

    def tearDown(self) -> None:
        self.tmp_dir.cleanup()

    def _read_calls(self) -> list[dict[str, Any]]:
        if not self.log_path.exists():
            return []
        return [json.loads(line) for line in self.log_path.read_text(encoding="utf-8").splitlines() if line]

    def test_build_inspect_export_check_drawing_commands(self) -> None:
        out_osd = self.root / "out" / "bracket-wide.osd"
        build_res = self.cli.build(
            self.part_path,
            params={"width": 120, "mirrored": True},
            config="thick",
            out=out_osd,
        )
        self.assertEqual(build_res.returncode, 0)
        self.assertTrue(out_osd.exists())
        built_payload = json.loads(out_osd.read_text(encoding="utf-8"))
        self.assertEqual(built_payload["sets"], ["width=120", "mirrored=true"])
        self.assertEqual(built_payload["config"], "thick")

        insp = self.cli.inspect(out_osd, json_output=True, exact=True)
        self.assertEqual(insp["features"], 3)
        self.assertTrue(insp["exactReady"])

        insp_text = self.cli.inspect(out_osd, json_output=False)
        self.assertIn("Summary for", insp_text)

        step_out = self.root / "out" / "bracket.step"
        exp_res = self.cli.export(out_osd, format="step", out=step_out, config="all")
        self.assertEqual(exp_res.data["format"], "step")
        self.assertTrue(step_out.exists())

        chk_ok = self.cli.check(out_osd, strict_exact=True)
        self.assertIsInstance(chk_ok, CLICheckResult)
        self.assertTrue(chk_ok.passed)
        self.assertTrue(chk_ok.data["watertight"])

        broken = self.root / "broken-part.osd"
        broken.write_text("{}", encoding="utf-8")
        chk_bad = self.cli.check(broken, strict_exact=True)
        self.assertFalse(chk_bad.passed)
        self.assertEqual(chk_bad.returncode, 2)
        with self.assertRaises(CLIError):
            self.cli.check(broken, strict_exact=True, raise_on_failure=True)

        drw_in = self.root / "bracket.osdrw"
        drw_in.write_text("{}", encoding="utf-8")
        drw_pdf = self.root / "out" / "bracket.pdf"
        drw_res = self.cli.drawing(drw_in, export_format="pdf", out=drw_pdf)
        self.assertEqual(drw_res.data["format"], "pdf")
        self.assertTrue(drw_pdf.exists())

        cmds = self.cli.commands()
        self.assertEqual(cmds[0]["id"], "part.extrude")

    def test_batch_variants_and_failures(self) -> None:
        out_dir = self.root / "variants"
        results = self.cli.batch_variants(
            self.part_path,
            variants=[
                {"name": "small", "params": {"width": 60}},
                {"name": "large", "params": {"width": 140}, "config": "heavy"},
            ],
            out_dir=out_dir,
            export_format="step",
            check=True,
            strict_exact=True,
        )
        self.assertEqual(len(results), 2)
        self.assertTrue(all(r.ok for r in results))
        self.assertTrue((out_dir / "small.osd").exists())
        self.assertTrue((out_dir / "small.step").exists())
        self.assertTrue((out_dir / "large.osd").exists())
        self.assertTrue((out_dir / "large.step").exists())

        # Variant failure with fail_fast=False records per-variant error instead of aborting.
        approx_results = self.cli.batch_variants(
            self.part_path,
            variants=[
                {"name": "good", "params": {"width": 50}},
                {"name": "approx_bad", "params": {"width": 90}},
            ],
            out_dir=self.root / "variants-mixed",
            export_format="stl",
            check=True,
            strict_exact=True,
            fail_fast=False,
        )
        self.assertTrue(approx_results[0].ok)
        self.assertFalse(approx_results[1].ok)
        self.assertIsNotNone(approx_results[1].error)

        # Config-driven batch export without building intermediate parts.
        cfg_dir = self.root / "configs"
        cfg_results = self.cli.batch_variants(
            self.part_path,
            configs=["default", "light"],
            out_dir=cfg_dir,
            export_format="step",
            save_parts=False,
        )
        self.assertEqual(len(cfg_results), 2)
        self.assertTrue((cfg_dir / "default.step").exists())
        self.assertTrue((cfg_dir / "light.step").exists())
        calls = self._read_calls()
        self.assertTrue(any(c.get("sub") == "export" and c.get("config") == "light" for c in calls))

    def test_missing_binary_raises_cli_not_found(self) -> None:
        missing = OpenSolidCLI(self.root / "does-not-exist-opensolid-cli")
        with self.assertRaises(CLINotFoundError):
            missing.commands()


if __name__ == "__main__":
    unittest.main()
