"""Local F3D exchange. No server, user-provided paths or executable requests."""
from pathlib import Path
import re
import threading
import time

import adsk.core
import adsk.fusion

_ROOT = Path.home() / ".opensolid-fusion"
_EVENT = "dev.opensolid.exchange.v1"
_handler = _event = _worker = _stop = None


def _convert(app, folder, kind):
    if kind not in ("step", "f3d"):
        raise ValueError("Invalid conversion")
    source = folder / (folder.name + "-in." + kind)
    target = folder / (folder.name + "-out." + ("step" if kind == "f3d" else "f3d"))
    if source.is_symlink() or not source.is_file() or target.exists() or target.is_symlink():
        raise ValueError("Invalid input or output file")
    if not 0 < source.stat().st_size <= 128 * 1024 * 1024:
        raise ValueError("Invalid file size")
    manager = app.importManager
    options = (manager.createFusionArchiveImportOptions(str(source)) if kind == "f3d"
               else manager.createSTEPImportOptions(str(source)))
    doc = manager.importToNewDocument(options)
    if not doc:
        raise RuntimeError("Fusion could not open the input file")
    try:
        design = adsk.fusion.Design.cast(doc.products.itemByProductType("DesignProductType"))
        if not design:
            raise ValueError("Expected a Fusion design")
        export = design.exportManager
        options = (export.createSTEPExportOptions(str(target)) if kind == "f3d"
                   else export.createFusionArchiveExportOptions(str(target)))
        if not options or not export.execute(options):
            raise RuntimeError("Fusion export failed")
    finally:
        doc.close(False)


class _Exchange(adsk.core.CustomEventHandler):
    def notify(self, args):
        name = args.additionalInfo
        if not re.fullmatch(r"job-[0-9]+", name):
            return
        folder = _ROOT / name
        pending = folder / "pending"
        if folder.is_symlink() or pending.is_symlink() or not pending.is_file():
            return
        try:
            if time.time() - pending.stat().st_mtime > 120:
                return
            with pending.open("rb") as stream:
                kind = stream.read(5).decode("ascii")
            _convert(adsk.core.Application.get(), folder, kind)
            result = "ok"
        except Exception as exc:
            result = "error: " + str(exc)[:800]
        try:
            reply = folder / "reply"
            with reply.open("x", encoding="utf-8") as stream:
                stream.write(result)
            reply.replace(folder / "done")
        except OSError:
            pass  # The caller timed out and removed the temporary directory.


def _watch(app, stop):
    # All design/document API calls run on Fusion's main thread in notify().
    while not stop.is_set():
        (_ROOT / "heartbeat").touch()
        for folder in _ROOT.glob("job-*"):
            if folder.is_symlink() or not re.fullmatch(r"job-[0-9]+", folder.name):
                continue
            try:
                ready = folder / "ready"
                if not ready.is_file() or ready.is_symlink():
                    continue
                ready.rename(folder / "pending")
                app.fireCustomEvent(_EVENT, folder.name)
            except OSError:
                continue
        stop.wait(0.5)


def run(context):
    global _handler, _event, _worker, _stop
    _ROOT.mkdir(mode=0o700, exist_ok=True)
    app = adsk.core.Application.get()
    _event = app.registerCustomEvent(_EVENT)
    _handler = _Exchange()
    _event.add(_handler)
    _stop = threading.Event()
    _worker = threading.Thread(target=_watch, args=(app, _stop), daemon=True)
    _worker.start()


def stop(context):
    if _stop:
        _stop.set()
        _worker.join(timeout=2)
    if _event:
        _event.remove(_handler)
        adsk.core.Application.get().unregisterCustomEvent(_EVENT)
    (_ROOT / "heartbeat").unlink(missing_ok=True)
