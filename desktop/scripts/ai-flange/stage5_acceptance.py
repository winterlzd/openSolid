"""Check cut geometry, assembly fits, drawing links and failure recovery via MCP."""

import json
import math
import shutil
import tempfile
from pathlib import Path

from opensolid_client import OpenSolid

BASE = Path.cwd()
LOG = BASE / "diagnostics.jsonl"
VERIFY = BASE / "verification.json"
PART = "主法兰.osd"
SHAFT = "阶梯轴.osd"
ASSEMBLY = "法兰轴套总成.osa"
SHEET = "法兰轴套总成工程图.osdrw"
STRICT = {
    "action": "validate_drawing",
    "requireExact": True,
    "requireInsideFrame": True,
    "requireLinkedDimensions": True,
    "requireBom": True,
}
report = json.loads(VERIFY.read_text())
results = {}


def open_doc(c, name):
    return c.call("workspace", {"action": "open", "path": str(BASE / name)})["docId"]


def measure(c, *refs):
    r = c.call("inspect", {"what": "measure", "refs": refs, "requireExact": True})
    assert r["basis"] == "occt", r
    return r


def verify_holes(c, count, pcd):
    seed = "f13:hole:e12:wall"
    holes = [{"faceTopoId": seed if not i else f"f14:instance_{i}:{seed}"} for i in range(count)]
    checks = []
    for i, ref in enumerate(holes):
        face = measure(c, ref)
        a = i * math.tau / count
        expected = [pcd / 2 * math.cos(a), 6, -pcd / 2 * math.sin(a)]
        assert math.dist(face["center"], expected) < 0.0001, face
        assert abs(face["radius"] - 4.25) < 1e-6 and abs(face["area"] - math.pi * 8.5 * 12) < 1e-6, face
        gap = measure(c, ref, {"faceTopoId": "f10:hole:e9:wall"})["distance"]
        chord = measure(c, ref, holes[(i + 1) % count])["distance"] + 8.5
        assert abs(2 * (gap + 16.1 + 4.25) - pcd) < 1e-6
        assert abs(chord - pcd * math.sin(math.pi / count)) < 1e-6
        checks.append(
            {
                "center": face["center"],
                "radius": face["radius"],
                "wallArea": face["area"],
                "distanceToBore": gap,
                "adjacentChord": chord,
            }
        )
    return checks


def verify_fits(c, count=6):
    doc = json.loads((BASE / ASSEMBLY).read_text())
    gaps = {}
    for mate in doc["mates"]:
        if mate["kind"] != "concentric":
            continue
        a, b = [
            {"componentId": r["componentId"], "faceTopoId": r["topoId"]} for r in (mate["refA"], mate["refB"])
        ]
        gaps[a["componentId"]] = measure(c, a, b)["distance"]
        if a["componentId"] == "c9":
            for i in range(1, count):
                cid = f"pat12:c9:{i}"
                gaps[cid] = measure(
                    c, dict(a, componentId=cid), dict(b, faceTopoId=f"f14:instance_{i}:" + b["faceTopoId"])
                )["distance"]
    assert len(gaps) == count + 2 and all(abs(g - 0.1) < 1e-7 for g in gaps.values()), gaps
    return gaps


def verify_relocation(folder):
    # Keep the originals open while editing their same-named siblings in a
    # different directory. A stale absolute path can otherwise look correct.
    names = [PART, SHAFT, "带肩轴套.osd", "安装螺钉.osd", ASSEMBLY, SHEET]
    initial = {name: (BASE / name).read_bytes() for name in names}
    for name in names:
        shutil.copyfile(BASE / name, folder / name)
    for name in [ASSEMBLY, SHEET]:
        text = initial[name].decode()
        assert str(BASE) not in text and '"sourceDocId"' not in text and f'"./{PART}"' in text
    nominal = {d["id"]: d["value"] for d in report["drawing"]["dimensions"]}
    revised = {k: {92: 96, 120: 124}.get(v, v) for k, v in nominal.items()}
    pcd = next(d for d in report["drawing"]["dimensions"] if "boltCircleFeatureId" in d)
    inspect = {"action": "inspect", "includeAnnotations": True, "viewId": pcd["viewId"], "limit": 64}
    note_text = "3.  8 × Ø8.5 通孔均布在 Ø96 节圆上，相邻孔夹角为 45°。"
    with OpenSolid(log_path=LOG) as c:
        original = open_doc(c, SHEET)
        part = open_doc(c, folder / PART)
        assembly = open_doc(c, folder / ASSEMBLY)
        drawing = open_doc(c, folder / SHEET)
        info = c.call("drawing", inspect)
        assert c.call("drawing", dict(STRICT, expectedDimensions=nominal))["ok"]
        # Reproduce an ordinary two-hole measurement alongside the true PCD.
        centers = sorted(
            (
                p["center"]
                for p in info["circlePicks"]["circles"]
                if p["componentId"] == "c2" and p["modelDiameter"] == 8.5
            ),
            key=lambda point: point["x"],
        )
        legacy = c.call(
            "drawing",
            {
                "action": "add_dimension",
                "docId": drawing,
                "revision": info["revision"],
                "viewId": pcd["viewId"],
                "dimension": {"kind": "horizontal", "componentId": "c2", "p1": centers[0], "p2": centers[-1]},
            },
        )["createdId"]
        assert c.call("drawing", dict(STRICT, expectedDimensions={legacy: 92}))["ok"]
        rev = c.call("workspace", {"action": "switch", "docId": part})["revision"]
        change = c.call(
            "workspace",
            {
                "action": "configure",
                "docId": part,
                "ifRevision": rev,
                "params": {"action": "set", "variables": {"法兰外径": "124mm", "安装孔数量": "8"}},
            },
        )
        saved = c.call("workspace", {"action": "save", "docId": part, "ifRevision": change["revision"]})
        assert saved["revision"] > change["revision"]
        c.call("workspace", {"action": "switch", "docId": assembly})
        bom = c.call("assembly", {"action": "generate_bom", "requireExact": True})
        assert bom["totalQuantity"] == 11 and bom["rows"][-1]["quantity"] == 8
        c.call("workspace", {"action": "switch", "docId": drawing})
        changed = c.call("drawing", inspect)
        dims = {d["id"]: d for d in changed["dimensions"]}
        assert dims[pcd["id"]]["label"] == "Ø96" and dims[pcd["id"]]["status"] == "linked"
        assert (
            dims[legacy]["status"] == "linked"
            and abs(dims[legacy]["value"] - 48 * (1 + math.sqrt(0.5))) < 0.0001
        )
        mismatch = c.call("drawing", dict(STRICT, expectedDimensions={**revised, legacy: 96}))
        assert not mismatch["ok"] and any(
            issue["code"] == "dimension_mismatch" and issue["dimensionId"] == legacy
            for issue in mismatch["issues"]
        ), mismatch
        repaired = c.call(
            "drawing",
            {
                "action": "reattach_dimension",
                "docId": drawing,
                "revision": changed["revision"],
                "dimensionId": legacy,
                "viewId": pcd["viewId"],
                "dimension": {
                    "kind": "linear",
                    "componentId": "c2",
                    "boltCircleFeatureId": pcd["boltCircleFeatureId"],
                },
            },
        )
        fixed = next(d for d in c.call("drawing", inspect)["dimensions"] if d["id"] == legacy)
        assert fixed["label"] == "Ø96" and fixed["status"] == "linked" and repaired["createdId"] == legacy
        deleted = c.call(
            "drawing",
            {
                "action": "delete_dimension",
                "docId": drawing,
                "revision": repaired["revision"],
                "dimensionId": legacy,
            },
        )
        note = next(a for a in changed["annotations"]["items"] if "6 × Ø8.5" in a.get("text", ""))
        updated = c.call(
            "drawing",
            {
                "action": "update_note",
                "docId": drawing,
                "revision": deleted["revision"],
                "id": note["id"],
                "note": {"text": note_text},
            },
        )
        refreshed = c.call(
            "drawing",
            {
                "action": "refresh_bom",
                "docId": drawing,
                "revision": updated["revision"],
                "id": changed["bom"][0]["id"],
            },
        )
        assert c.call("drawing", dict(STRICT, expectedDimensions=revised))["ok"]
        saved = c.call("workspace", {"action": "save", "docId": drawing, "ifRevision": refreshed["revision"]})
        assert saved["revision"] > refreshed["revision"]
        c.call("workspace", {"action": "switch", "docId": original})
        assert c.call("drawing", dict(STRICT, expectedDimensions=nominal))["ok"]
        assert c.call("drawing", inspect)["bom"][0]["rows"][-1]["qty"] == 6
    with OpenSolid(log_path=LOG) as c:
        open_doc(c, folder / SHEET)
        check = c.call("drawing", dict(STRICT, expectedDimensions=revised))
        assert check["ok"] and check["exportReady"] and check["issueCount"] == 0, check
        info = c.call("drawing", inspect)
        assert info["dimensionCount"] == 10 and info["bom"][0]["rows"][-1]["qty"] == 8
        assert abs(info["bom"][0]["totalMassKg"] - bom["totalMassKg"]) < 1e-9
        after = next(a for a in info["annotations"]["items"] if a["id"] == note["id"])
        assert after["text"] == note_text and after["pos"] == note["pos"]
        assert all((BASE / name).read_bytes() == initial[name] for name in names)
        return {
            "reopenedCopyAlone": True,
            "originalFilesUnchanged": True,
            "assemblyQuantity": bom["totalQuantity"],
            "drawingMassKg": info["bom"][0]["totalMassKg"],
            "updatedNote": after["text"],
            "twoHoleDistanceMM": dims[legacy]["value"],
            "nominalMismatchDetected": True,
            "reattachedLabel": fixed["label"],
            "automaticPCD": dims[pcd["id"]]["label"],
            "strictIssues": check["issueCount"],
        }


with OpenSolid(log_path=LOG) as c:
    open_doc(c, SHEET)
    assert c.call("drawing", STRICT)["ok"]
    i = c.call("drawing", {"action": "inspect", "viewId": "dv3", "limit": 64, "includeAnnotations": True})
    assert i["annotations"]["frame"] == [{"x": 25, "y": 10}, {"x": 410, "y": 287}]
    center = next(p["center"] for p in i["circlePicks"]["circles"] if p["modelDiameter"] == 26)
    wrong = c.call(
        "drawing",
        {
            "action": "add_dimension",
            "viewId": "dv3",
            "dimension": {"kind": "diameter", "center": center, "radius": 13, "textPos": [60, 190]},
        },
    )
    assert (
        "modelDiameter" in str(wrong) and c.call("drawing", {"action": "inspect"})["revision"] == i["revision"]
    ), wrong
    c.call("drawing", {"action": "add_note", "note": {"text": "越界测试", "pos": [14, 82]}})
    frame = c.call("drawing", STRICT)
    assert not frame["ok"] and any(x["code"] == "note_outside_frame" for x in frame["issues"]), frame
    results["drawingGuards"] = {
        "reopenedAlone": True,
        "rejectedWrongUnits": True,
        "frameIssues": frame["issues"],
    }

with OpenSolid(log_path=LOG) as c:
    part_id = open_doc(c, PART)
    asm_id = open_doc(c, ASSEMBLY)
    c.call("workspace", {"action": "switch", "docId": part_id})
    dfm = c.call(
        "inspect", {"what": "check_manufacturability", "minHoleDiameter": 8, "requireThroughHoles": True}
    )
    assert dfm["ok"] and not c.call("inspect", {"what": "check_manufacturability", "minHoleDiameter": 9})["ok"]
    results["holeRules"] = dfm["checks"]
    results["sixHoles"] = verify_holes(c, 6, 92)
    c.call(
        "workspace",
        {
            "action": "configure",
            "params": {"action": "set", "variables": {"法兰外径": "124mm", "安装孔数量": "8"}},
        },
    )
    failed = c.call("inspect", {"what": "validate_part", "requireExact": True})
    assert {x["kind"] for x in failed["checks"] if not x["passed"]} == {
        "size",
        "boundsMin",
        "boundsMax",
        "volume",
        "holeCount",
        "boltCircleDiameter",
    }
    delta = c.call("inspect", {"what": "compare_revision", "params": {"undoSteps": 1}})
    assert delta["changed"] and delta["comparison"]["volumeConsistent"]
    assert abs(delta["volumeDelta"] - math.pi * 12 * (62**2 - 60**2 - 2 * 4.25**2)) < 0.0001
    results["eightHolesTrial"] = {"holes": verify_holes(c, 8, 96), "volumeDelta": delta["volumeDelta"]}
    c.call("workspace", {"action": "switch", "docId": asm_id})
    assembly = c.call("assembly", {"action": "inspect"})
    assert assembly["solverStatus"] == "fully_defined" and len(assembly["patternInstances"]) == 7, assembly
    interference = c.call(
        "assembly", {"action": "interference", "requireExact": True, "includeCoincidence": True}
    )
    assert interference["interferenceCount"] == 0 and interference["contactCount"] == 10, interference
    bom = c.call("assembly", {"action": "generate_bom", "requireExact": True})
    assert bom["totalQuantity"] == 11 and bom["rows"][-1]["quantity"] == 8, bom
    results["eightHolesTrial"].update(
        occtRadialClearanceMM=verify_fits(c, 8),
        instanceCount=bom["totalQuantity"],
        contacts=interference["contactCount"],
        interferenceCount=interference["interferenceCount"],
    )
    c.call("workspace", {"action": "switch", "docId": part_id})
    c.call("workspace", {"action": "undo"})
    assert c.call("inspect", {"what": "validate_part", "requireExact": True})["ok"]
    c.call("workspace", {"action": "switch", "docId": asm_id})
    assert c.call("assembly", {"action": "generate_bom", "requireExact": True})["totalQuantity"] == 9

with OpenSolid(log_path=LOG) as c, tempfile.TemporaryDirectory(dir=BASE) as tmp:
    docs = {p: open_doc(c, p) for p in [PART, SHAFT, ASSEMBLY]}
    results["occtRadialClearanceMM"] = verify_fits(c)
    docs[SHEET] = open_doc(c, SHEET)
    assert c.call("drawing", STRICT)["ok"]

    def switch(name):
        return c.call("workspace", {"action": "switch", "docId": docs[name]})["revision"]

    def edit(name, variables):
        rev = switch(name)
        change = c.call(
            "workspace",
            {
                "action": "configure",
                "docId": docs[name],
                "ifRevision": rev,
                "params": {"action": "set", "variables": variables},
            },
        )
        assert change["revision"] > rev, change

    def inspect_drawing():
        return c.call("drawing", {"action": "inspect", "includeAnnotations": True})

    initial = inspect_drawing()
    edit(PART, {"法兰外径": "124mm", "凸台高度": "25mm"})
    edit(SHAFT, {"轴头直径": "28mm", "轴头高度": "10mm"})
    switch(ASSEMBLY)
    assert c.call("assembly", {"action": "inspect"})["solverStatus"] == "fully_defined"
    mass = c.call("assembly", {"action": "mass", "requireExact": True})["mass"]
    assert abs(mass - report["assembly"]["mass"]["mass"]) > 0.1
    assert (
        abs(c.call("assembly", {"action": "generate_bom", "requireExact": True})["totalMassKg"] - mass) < 1e-9
    )
    switch(SHEET)
    changed = inspect_drawing()
    assert [d["label"] for d in changed["dimensions"]] == [
        "54",
        "12",
        "25",
        "Ø124",
        "Ø60",
        "Ø44",
        "Ø28",
        "Ø14",
        "Ø8.5",
        "Ø96",
    ], changed["dimensions"]
    assert all(
        d["status"] == "linked" and d["componentIds"] == old["componentIds"]
        for d, old in zip(changed["dimensions"], initial["dimensions"])
    )
    bad = c.call("drawing", STRICT)
    errors = {x["code"] for x in bad["issues"]}
    assert not bad["ok"] and not bad["exportReady"] and errors >= {"bom_mass_unavailable", "export_blocked"}, (
        bad
    )
    table = changed["bom"][0]
    assert table["massBasis"] == "unavailable" and "totalMassKg" not in table, table
    pdf = Path(tmp) / "trial.pdf"
    rejected = c.call("export", {"format": "pdf", "path": str(pdf)})
    assert not pdf.exists() and "明细表" in str(rejected), rejected
    refreshed = c.call(
        "drawing",
        {"action": "refresh_bom", "id": table["id"], "docId": docs[SHEET], "revision": changed["revision"]},
    )
    assert refreshed["massBasis"] == "occt", refreshed
    checked = c.call("drawing", STRICT)
    assert checked["ok"] and checked["exportReady"], checked
    after = inspect_drawing()
    assert after["annotations"] == changed["annotations"] and after["bom"][0]["pos"] == table["pos"]
    assert abs(after["bom"][0]["totalMassKg"] - mass) < 1e-9
    assert c.call("export", {"format": "pdf", "path": str(pdf)})["bytes"] > 5000
    results["rebuild"] = {
        "updatedLabels": [d["label"] for d in after["dimensions"]],
        "blockedErrors": sorted(errors),
        "assemblyMassKg": mass,
        "drawingMassKg": after["bom"][0]["totalMassKg"],
        "preservedAnnotations": True,
    }

with tempfile.TemporaryDirectory(dir=BASE) as tmp:
    results["relocation"] = verify_relocation(Path(tmp))
report["acceptance"] = results
VERIFY.write_text(json.dumps(report, ensure_ascii=False, indent=2))
print("STAGE5 OK", results["rebuild"])
