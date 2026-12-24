"""Minimal JSON-RPC stdio client for the packaged openSolid executable.

Use OPEN_SOLID_EXE to override the macOS application path.
"""

import json
import os
import subprocess
from contextlib import suppress

DEFAULT_EXE = "/Applications/openSolid.app/Contents/MacOS/openSolid"
EXE = os.environ.get("OPEN_SOLID_EXE", DEFAULT_EXE)
OCCT_WORKER = os.environ.get("OPEN_SOLID_OCCT_WORKER")


class OpenSolid:
    def __init__(self, exe=EXE, log_path=None, occt_worker=OCCT_WORKER):
        self.exe = exe
        env = dict(os.environ)
        if occt_worker:
            env["OPEN_SOLID_OCCT_WORKER"] = occt_worker
        self.proc = subprocess.Popen(
            [exe, "--mcp-stdio"],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
            encoding="utf-8",
            bufsize=1,
            env=env,
        )
        self._id = 0
        self.log_path = log_path

    def notify(self, method, params=None):
        m = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            m["params"] = params
        self.proc.stdin.write(json.dumps(m, ensure_ascii=False) + "\n")
        self.proc.stdin.flush()

    def request(self, method, params=None):
        self._id += 1
        m = {"jsonrpc": "2.0", "id": self._id, "method": method}
        if params is not None:
            m["params"] = params
        self.proc.stdin.write(json.dumps(m, ensure_ascii=False) + "\n")
        self.proc.stdin.flush()
        line = self.proc.stdout.readline()
        if not line:
            raise RuntimeError("openSolid closed stdout during " + method)
        resp = json.loads(line)
        if resp.get("id") != self._id:
            raise RuntimeError(f"Unexpected response to {method}: {resp}")
        if self.log_path:
            with open(self.log_path, "a", encoding="utf-8") as log:
                log.write(json.dumps({"request": m, "response": resp}, ensure_ascii=False) + "\n")
        return resp

    def call(self, name, args=None):
        resp = self.request("tools/call", {"name": name, "arguments": args or {}})
        if "error" in resp:
            return {"_rpc_error": resp["error"]}
        result = resp.get("result", {})
        content = result.get("content", [])
        text = content[0].get("text", "") if content else ""
        try:
            data = json.loads(text)
        except json.JSONDecodeError:
            return text
        if isinstance(data, dict):
            if result.get("isError"):
                data["_isError"] = True
            return data
        return data

    def close(self):
        with suppress(BrokenPipeError):
            self.proc.stdin.close()
        try:
            self.proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.proc.kill()
            self.proc.wait()
        self.proc.stdout.close()

    def __enter__(self):
        try:
            result = self.request(
                "initialize",
                {
                    "protocolVersion": "2025-06-18",
                    "capabilities": {},
                    "clientInfo": {"name": "openSolid-flange", "version": "1.0"},
                },
            )
            if "result" not in result:
                raise RuntimeError(result)
            self.notify("notifications/initialized", {})
        except BaseException:
            self.close()
            raise
        return self

    def __exit__(self, *a):
        self.close()
