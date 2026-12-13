"""Subprocess wrapper around the headless ``opensolid-cli`` binary for CI scripts."""

from __future__ import annotations

import json
import os
import subprocess
from pathlib import Path
from typing import Any, Mapping, Sequence

from .models import (
    BatchVariantResult,
    CLICheckResult,
    CLIError,
    CLINotFoundError,
    CLIResult,
    VariantSpec,
)


def _format_set_value(value: Any) -> str:
    if isinstance(value, bool):
        return "true" if value else "false"
    return str(value)


def _try_parse_json(text: str) -> Any:
    stripped = text.strip()
    if not stripped:
        return None
    if not stripped.startswith(("{", "[")):
        return None
    try:
        return json.loads(stripped)
    except json.JSONDecodeError:
        return None


class OpenSolidCLI:
    """Wrapper around ``opensolid-cli`` for headless CI/batch CAD pipelines.

    Uses only Python standard library ``subprocess``, ``json``, and ``pathlib``.
    """

    def __init__(
        self,
        binary: str | Path = "opensolid-cli",
        *,
        cwd: str | Path | None = None,
        env: Mapping[str, str] | None = None,
        timeout: float | None = 120.0,
    ) -> None:
        self.binary = str(binary)
        self.cwd = str(cwd) if cwd is not None else None
        self.env = dict(env) if env is not None else None
        self.timeout = timeout

    def _run(
        self,
        args: Sequence[str],
        *,
        check: bool = True,
        timeout: float | None = None,
    ) -> CLIResult:
        cmd = [self.binary, *args]
        run_env = None
        if self.env is not None:
            run_env = os.environ.copy()
            run_env.update(self.env)

        effective_timeout = self.timeout if timeout is None else timeout
        try:
            proc = subprocess.run(
                cmd,
                cwd=self.cwd,
                env=run_env,
                capture_output=True,
                text=True,
                timeout=effective_timeout,
                check=False,
            )
        except FileNotFoundError as exc:
            raise CLINotFoundError(
                f"opensolid-cli binary not found: {self.binary}",
                command=cmd,
            ) from exc
        except subprocess.TimeoutExpired as exc:
            stdout = exc.stdout.decode("utf-8", errors="replace") if isinstance(exc.stdout, bytes) else (exc.stdout or "")
            stderr = exc.stderr.decode("utf-8", errors="replace") if isinstance(exc.stderr, bytes) else (exc.stderr or "")
            raise CLIError(
                f"opensolid-cli timed out after {effective_timeout}s",
                command=cmd,
                returncode=None,
                stdout=stdout,
                stderr=stderr,
            ) from exc
        except OSError as exc:
            raise CLIError(f"failed to execute {self.binary}: {exc}", command=cmd) from exc

        result = CLIResult(
            command=cmd,
            returncode=proc.returncode,
            stdout=proc.stdout,
            stderr=proc.stderr,
            data=_try_parse_json(proc.stdout),
        )
        if check and proc.returncode != 0:
            detail = proc.stderr.strip() or proc.stdout.strip() or f"exit code {proc.returncode}"
            raise CLIError(
                f"opensolid-cli failed ({proc.returncode}): {detail}",
                command=cmd,
                returncode=proc.returncode,
                stdout=proc.stdout,
                stderr=proc.stderr,
            )
        return result

    def build(
        self,
        file: str | Path,
        *,
        params: Mapping[str, Any] | None = None,
        set_values: Sequence[str] | None = None,
        config: str | None = None,
        out: str | Path | None = None,
        timeout: float | None = None,
    ) -> CLIResult:
        """Run ``opensolid-cli build <file> [--set name=val ...] [--config name] [--out path]``."""
        args: list[str] = ["build", str(file)]
        if params:
            for key, val in params.items():
                args.extend(["--set", f"{key}={_format_set_value(val)}"])
        if set_values:
            for item in set_values:
                args.extend(["--set", str(item)])
        if config:
            args.extend(["--config", config])
        if out is not None:
            args.extend(["--out", str(out)])
        return self._run(args, check=True, timeout=timeout)

    def inspect(
        self,
        file: str | Path,
        *,
        json_output: bool = True,
        exact: bool = False,
        timeout: float | None = None,
    ) -> Any:
        """Run ``opensolid-cli inspect <file> [--json] [--exact]``."""
        args: list[str] = ["inspect", str(file)]
        if json_output:
            args.append("--json")
        if exact:
            args.append("--exact")
        res = self._run(args, check=True, timeout=timeout)
        if json_output:
            if res.data is not None:
                return res.data
            try:
                return json.loads(res.stdout)
            except json.JSONDecodeError as exc:
                raise CLIError(
                    f"opensolid-cli inspect --json returned non-JSON output: {exc}",
                    command=res.command,
                    returncode=res.returncode,
                    stdout=res.stdout,
                    stderr=res.stderr,
                ) from exc
        return res.stdout

    def export(
        self,
        file: str | Path,
        *,
        format: str,
        out: str | Path,
        config: str | None = None,
        timeout: float | None = None,
    ) -> CLIResult:
        """Run ``opensolid-cli export <file> --format <format> --out <out> [--config all|name]``."""
        args: list[str] = [
            "export",
            str(file),
            "--format",
            format,
            "--out",
            str(out),
        ]
        if config:
            args.extend(["--config", config])
        return self._run(args, check=True, timeout=timeout)

    def check(
        self,
        file: str | Path,
        *,
        strict_exact: bool = False,
        raise_on_failure: bool = False,
        timeout: float | None = None,
    ) -> CLICheckResult:
        """Run ``opensolid-cli check <file> [--strict-exact]``."""
        args: list[str] = ["check", str(file)]
        if strict_exact:
            args.append("--strict-exact")
        res = self._run(args, check=raise_on_failure, timeout=timeout)
        return CLICheckResult(
            passed=(res.returncode == 0),
            returncode=res.returncode,
            stdout=res.stdout,
            stderr=res.stderr,
            data=res.data,
            raw_result=res,
        )

    def drawing(
        self,
        file: str | Path,
        *,
        export_format: str,
        out: str | Path,
        timeout: float | None = None,
    ) -> CLIResult:
        """Run ``opensolid-cli drawing <file.osdrw> --export pdf|svg|dxf --out <path>``."""
        args: list[str] = [
            "drawing",
            str(file),
            "--export",
            export_format,
            "--out",
            str(out),
        ]
        return self._run(args, check=True, timeout=timeout)

    def commands(self, *, timeout: float | None = None) -> Any:
        """Run ``opensolid-cli commands`` and return parsed JSON specs."""
        res = self._run(["commands"], check=True, timeout=timeout)
        if res.data is not None:
            return res.data
        try:
            return json.loads(res.stdout)
        except json.JSONDecodeError as exc:
            raise CLIError(
                f"opensolid-cli commands returned non-JSON output: {exc}",
                command=res.command,
                returncode=res.returncode,
                stdout=res.stdout,
                stderr=res.stderr,
            ) from exc

    def batch_variants(
        self,
        file: str | Path,
        variants: Sequence[VariantSpec | Mapping[str, Any]] | None = None,
        *,
        out_dir: str | Path,
        export_format: str | None = None,
        configs: Sequence[str] | None = None,
        save_parts: bool = True,
        check: bool = False,
        strict_exact: bool = False,
        fail_fast: bool = True,
        timeout: float | None = None,
    ) -> list[BatchVariantResult]:
        """Build, optionally health-check, and export multiple parametric/config variants.

        Either ``variants`` (explicit parameter/config definitions) or ``configs``
        (configuration names such as ``["default", "heavy"]`` or ``["all"]``) must
        be provided.
        """
        src = Path(file)
        dest_dir = Path(out_dir)
        dest_dir.mkdir(parents=True, exist_ok=True)

        specs: list[VariantSpec] = []
        if variants is not None:
            for item in variants:
                specs.append(VariantSpec.from_mapping(item))
        elif configs is not None:
            for cfg in configs:
                specs.append(VariantSpec(name=cfg, config=cfg))
        else:
            raise ValueError("either 'variants' or 'configs' must be provided")

        ext_map = {
            "step": "step",
            "step-exact": "step",
            "iges": "iges",
            "stl": "stl",
            "obj": "obj",
            "3mf": "3mf",
            "dxf": "dxf",
            "svg": "svg",
            "pdf": "pdf",
        }

        results: list[BatchVariantResult] = []
        for spec in specs:
            fmt = spec.format or export_format
            part_path: Path | None = None
            export_path: Path | None = None
            check_result: CLICheckResult | None = None

            try:
                needs_build = bool(spec.params) or save_parts or check
                source_for_export = src
                if needs_build:
                    suffix = src.suffix or ".osd"
                    part_path = dest_dir / f"{spec.name}{suffix}"
                    self.build(
                        src,
                        params=spec.params or None,
                        config=spec.config,
                        out=part_path,
                        timeout=timeout,
                    )
                    source_for_export = part_path

                if check:
                    check_result = self.check(
                        source_for_export,
                        strict_exact=strict_exact,
                        raise_on_failure=fail_fast,
                        timeout=timeout,
                    )

                if fmt:
                    ext = ext_map.get(fmt.lower(), fmt.lower())
                    export_path = dest_dir / f"{spec.name}.{ext}"
                    self.export(
                        source_for_export,
                        format=fmt,
                        out=export_path,
                        config=spec.config if not spec.params else None,
                        timeout=timeout,
                    )

                ok = True if check_result is None else check_result.passed
                results.append(
                    BatchVariantResult(
                        name=spec.name,
                        ok=ok,
                        params=dict(spec.params),
                        config=spec.config,
                        part_path=part_path,
                        export_path=export_path,
                        check_result=check_result,
                        error=None if ok else "geometry check failed",
                    )
                )
            except CLIError as exc:
                if fail_fast:
                    raise
                results.append(
                    BatchVariantResult(
                        name=spec.name,
                        ok=False,
                        params=dict(spec.params),
                        config=spec.config,
                        part_path=part_path,
                        export_path=export_path,
                        check_result=check_result,
                        error=str(exc),
                    )
                )

        return results
