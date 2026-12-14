"""Exercise the local protocol with an API double, without launching Fusion."""
import importlib.util
from pathlib import Path
import sys
import tempfile
import time
from types import SimpleNamespace
import unittest
from unittest.mock import MagicMock, patch


class FusionBridgeTest(unittest.TestCase):
    def test_exchange(self):
        app = MagicMock()
        core = SimpleNamespace(CustomEventHandler=object, Application=MagicMock())
        core.Application.get.return_value = app
        fusion = MagicMock()
        module = SimpleNamespace(core=core, fusion=fusion)
        path = Path(__file__).parent / "OpenSolidExchange" / "OpenSolidExchange.py"
        spec = importlib.util.spec_from_file_location("OpenSolidExchange", path)
        addon = importlib.util.module_from_spec(spec)
        with patch.dict(sys.modules, {"adsk": module, "adsk.core": core, "adsk.fusion": fusion}):
            spec.loader.exec_module(addon)

        for method in ("createSTEPImportOptions", "createFusionArchiveImportOptions"):
            getattr(app.importManager, method).side_effect = Path
        export = fusion.Design.cast.return_value.exportManager
        for method in ("createSTEPExportOptions", "createFusionArchiveExportOptions"):
            getattr(export, method).side_effect = Path
        export.execute.side_effect = lambda dst: dst.write_bytes(b"converted")
        app.fireCustomEvent.side_effect = lambda _, job: addon._handler.notify(
            SimpleNamespace(additionalInfo=job))
        doc = app.importManager.importToNewDocument.return_value

        with tempfile.TemporaryDirectory() as tmp:
            addon._ROOT = Path(tmp)
            addon.run(None)
            try:
                for i, (source, target) in enumerate([("step", "f3d"), ("f3d", "step"), ("f3d", "step")]):
                    job = addon._ROOT / f"job-{i}"
                    job.mkdir()
                    if i == 2:
                        export.execute.side_effect = RuntimeError("export failed")
                    (job / f"{job.name}-in.{source}").write_bytes(b"input")
                    (job / "request").write_text(source)
                    (job / "request").rename(job / "ready")
                    deadline = time.monotonic() + 5
                    reply = job / "done"
                    while not reply.exists() and time.monotonic() < deadline:
                        time.sleep(0.02)
                    if i == 2:
                        self.assertIn("export failed", reply.read_text())
                    else:
                        self.assertEqual(reply.read_text(), "ok")
                        self.assertEqual((job / f"{job.name}-out.{target}").read_bytes(), b"converted")
                self.assertEqual(doc.close.call_count, 3)
                doc.close.assert_called_with(False)
                app.importManager.createSTEPImportOptions.assert_called_once()
                export.createFusionArchiveExportOptions.assert_called_once()
                app.activeDocument.close.assert_not_called()
            finally:
                addon.stop(None)
            self.assertFalse((addon._ROOT / "heartbeat").exists())


if __name__ == "__main__":
    unittest.main()
