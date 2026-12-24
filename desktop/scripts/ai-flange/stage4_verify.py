"""Stage 4: reopen every saved native file in a fresh process and verify persisted model/exports."""

import csv
import json
import pathlib
import subprocess

from opensolid_client import OpenSolid

BASE = pathlib.Path.cwd()
LOG = str(BASE / "diagnostics.jsonl")
DIAG = BASE / "diagnostics.md"
R = {}


def log(title, obj):
    txt = obj if isinstance(obj, str) else json.dumps(obj, ensure_ascii=False, indent=1)
    with open(DIAG, "a", encoding="utf-8") as f:
        f.write(f"\n## {title}\n\n```text\n{txt}\n```\n")
    print(f"\n--- {title} ---\n{txt[:1100]}")


def docid(resp):
    return resp.get("docId") or resp.get("summary", {}).get("docId")


with OpenSolid(log_path=LOG) as c:
    st = json.loads((BASE / "state.json").read_text(encoding="utf-8"))
    exp = st["expected"]

    # ---------------- reopen 4 parts ----------------
    parts = [
        (
            "主法兰",
            "主法兰.osd",
            exp["flange"],
            {
                "配合间隙": 0.2,
                "中心孔径": 32.2,
                "法兰外径": 120,
                "法兰厚度": 12,
                "凸台直径": 60,
                "凸台高度": 24,
            },
        ),
        (
            "带肩轴套",
            "带肩轴套.osd",
            exp["bushing"],
            {"轴套外径": 32, "轴套内径": 20.2, "挡肩直径": 44, "主件总高": 36, "挡肩高度": 4},
        ),
        (
            "阶梯轴",
            "阶梯轴.osd",
            exp["shaft"],
            {"轴径": 20, "轴颈长度": 44, "轴头直径": 26, "轴头高度": 8, "轴总长": 52},
        ),
        (
            "安装螺钉",
            "安装螺钉.osd",
            exp["screw"],
            {"头径": 14, "头高": 6, "杆径": 8.3, "杆长": 15, "螺钉总长": 21},
        ),
    ]
    R["parts"] = {}
    for name, fname, expected_v, expected_vars in parts:
        op = c.call("workspace", {"action": "open", "path": str(BASE / fname)})
        doc = docid(op)
        assert doc, op
        ex = c.call("inspect", {"what": "exact", "docId": doc})
        chk = c.call("inspect", {"what": "check", "docId": doc})
        des = c.call("inspect", {"what": "design", "docId": doc})
        vp = c.call("inspect", {"what": "validate_part", "docId": doc, "params": {"requireExact": True}})
        di = c.call("workspace", {"action": "design_intent", "docId": doc, "params": {"action": "get"}})
        vol = ex["model"]["volume"]
        vars_ = {v["name"]: v["value"] for v in des.get("variables", [])}
        params = {
            p["key"]: {"value": p["value"], "expression": p["expression"], "driven": p["driven"]}
            for p in des.get("parameters", [])
        }
        log(
            f"重开零件 {name}",
            {
                "revision_after_open": op.get("summary", {}).get("revision") or op.get("revision"),
                "exact.volume": vol,
                "expected": expected_v,
                "check": {
                    k: chk.get(k) for k in ["valid", "watertight", "bodyCount", "openEdges", "nonManifoldEdges"]
                },
                "validate.ok": vp.get("ok"),
                "variables": vars_,
                "intent.goal": di["intent"]["goal"],
            },
        )
        assert abs(vol - expected_v) < 0.02, (name, vol, expected_v)
        assert chk.get("valid") and chk.get("watertight") and chk.get("bodyCount") == 1
        assert vp.get("ok") is True, vp
        assert vp["boundsBasis"] == "occt" and vp["volumeBasis"] == "occt"
        assert len(di["intent"]["acceptance"]) == len(vp["checks"]) == (13 if name == "主法兰" else 6)
        for k, v in expected_vars.items():
            assert abs(vars_[k] - v) < 1e-6, (name, k, vars_.get(k), v)
        assert any(p["driven"] for p in des.get("parameters", [])), des
        R["parts"][name] = {
            "volume": vol,
            "expectedVolume": expected_v,
            "volumeError": vol - expected_v,
            "watertight": True,
            "bodyCount": 1,
            "validateOk": True,
            "variables": vars_,
            "checks": vp["checks"],
            "openQuestions": di["intent"].get("openQuestions", []),
            "drivenParameters": {k: v for k, v in params.items() if v["driven"]},
            "acceptanceCount": len(vp.get("checks", [])),
            "acceptancePassed": sum(1 for x in vp.get("checks", []) if x.get("passed")),
        }

    # ---------------- reopen assembly ----------------
    op = c.call("workspace", {"action": "open", "path": str(BASE / "法兰轴套总成.osa")})
    asm = docid(op)
    assert asm, op
    ins = c.call("assembly", {"action": "inspect", "docId": asm})
    inter = c.call(
        "assembly",
        {"action": "interference", "docId": asm, "params": {"requireExact": True, "includeCoincidence": True}},
    )
    mass = c.call("assembly", {"action": "mass", "docId": asm, "params": {"requireExact": True}})
    bom = c.call(
        "assembly", {"action": "generate_bom", "docId": asm, "revision": ins["revision"], "requireExact": True}
    )
    assert bom["massBasis"] == "occt" and abs(bom["totalMassKg"] - mass["mass"]) < 1e-9
    comps = ins["components"]
    inst = ins.get("patternInstances", [])
    expected_vol = exp["flange"] + exp["bushing"] + exp["shaft"] + 6 * exp["screw"]
    expected_mass = (
        exp["flange"] * 7850 + exp["bushing"] * 8800 + exp["shaft"] * 7850 + 6 * exp["screw"] * 7900
    ) / 1e9
    log(
        "重开装配：inspect / interference / mass / BOM",
        {
            "revision": ins["revision"],
            "solverStatus": ins["solverStatus"],
            "components": [
                (
                    x["id"],
                    x["name"],
                    x["pos"],
                    x.get("remainingDof"),
                    x.get("dofStatus"),
                    x.get("material"),
                    x.get("density"),
                )
                for x in comps
            ],
            "patternInstances": inst,
            "mates": [(m["id"], m["kind"], m["status"]) for m in ins["mates"]],
            "interference": {
                k: inter.get(k)
                for k in [
                    "componentCount",
                    "examined",
                    "hasInterference",
                    "interferenceCount",
                    "contactCount",
                    "violationCount",
                    "totalVolume",
                    "summary",
                ]
            },
            "mass": {k: mass.get(k) for k in ["basis", "kernel", "componentCount", "volume", "mass"]},
            "bom": [
                (r["partName"], r["quantity"], r["kgEach"], r["totalKg"], r["material"])
                for r in bom.get("rows", [])
            ],
            "bomTotalQuantity": bom.get("totalQuantity"),
            "bomTotalMassKg": bom.get("totalMassKg"),
        },
    )
    assert ins["solverStatus"] == "fully_defined" and len(comps) == 4 and len(inst) == 5
    assert all(m["status"] == "satisfied" for m in ins["mates"]) and len(ins["mates"]) == 6
    assert inst == ["pat12:c9:1", "pat12:c9:2", "pat12:c9:3", "pat12:c9:4", "pat12:c9:5"], inst
    assert inter.get("hasInterference") is False and inter.get("interferenceCount") == 0
    assert inter.get("componentCount") == 9 and inter.get("examined") == 9 and inter.get("contactCount") == 8
    assert abs(mass["volume"] - expected_vol) < 0.05, (mass["volume"], expected_vol)
    assert abs(mass["mass"] - expected_mass) < 1e-5, (mass["mass"], expected_mass)
    assert mass.get("componentCount") == 9
    qty = {r["partName"].split(" [")[0]: r["quantity"] for r in bom["rows"]}
    assert qty == {"主法兰": 1, "带肩轴套": 1, "阶梯轴": 1, "安装螺钉": 6}, qty
    assert bom["totalQuantity"] == 9
    with (BASE / "法兰轴套总成明细表.csv").open("w", encoding="utf-8-sig", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow(["序号", "零件名", "说明", "材料", "数量", "单件质量 (kg)", "合计质量 (kg)"])
        for r in bom["rows"]:
            writer.writerow(
                [
                    r["item"],
                    r["partName"],
                    r["description"],
                    r["material"],
                    r["quantity"],
                    f"{r['kgEach']:.12f}",
                    f"{r['totalKg']:.12f}",
                ]
            )
        writer.writerow(["", "总计", "", "", bom["totalQuantity"], "", f"{bom['totalMassKg']:.12f}"])
    # contact pairs come from the three intended seating interfaces
    contacts = [(p["compA"], p["compB"], p["status"]) for p in inter.get("pairs", [])]
    R["assembly"] = {
        "solverStatus": ins["solverStatus"],
        "directComponents": len(comps),
        "patternInstances": inst,
        "totalInstances": len(comps) + len(inst),
        "mates": [{"id": m["id"], "kind": m["kind"], "status": m["status"]} for m in ins["mates"]],
        "components": [
            {
                "id": x["id"],
                "name": x["name"],
                "partName": x["partName"],
                "pos": x["pos"],
                "fixed": x["fixed"],
                "dofStatus": x.get("dofStatus"),
                "material": x.get("material"),
                "density": x.get("density"),
            }
            for x in comps
        ],
        "interference": {
            "hasInterference": inter.get("hasInterference"),
            "interferenceCount": inter.get("interferenceCount"),
            "contactCount": inter.get("contactCount"),
            "examined": inter.get("examined"),
            "componentCount": inter.get("componentCount"),
            "totalIntersectionVolume": inter.get("totalVolume"),
            "contacts": contacts,
        },
        "mass": {
            "volume": mass["volume"],
            "expectedVolume": expected_vol,
            "mass": mass["mass"],
            "expectedMass": expected_mass,
            "basis": mass["basis"],
            "kernel": mass["kernel"],
            "componentCount": mass.get("componentCount"),
        },
        "bom": {
            "rowCount": bom["rowCount"],
            "massBasis": bom["massBasis"],
            "totalQuantity": bom["totalQuantity"],
            "totalMassKg": bom.get("totalMassKg"),
            "rows": [
                {
                    "partName": r["partName"],
                    "quantity": r["quantity"],
                    "kgEach": r["kgEach"],
                    "totalKg": r["totalKg"],
                    "material": r["material"],
                }
                for r in bom["rows"]
            ],
            "qty": qty,
        },
    }

    # ---------------- reopen drawing ----------------
    op = c.call("workspace", {"action": "open", "path": str(BASE / "法兰轴套总成工程图.osdrw")})
    drw = docid(op)
    assert drw, op
    dinsp = c.call("drawing", {"action": "inspect", "docId": drw})
    dval = c.call(
        "drawing",
        {
            "action": "validate_drawing",
            "docId": drw,
            "params": {"requireBom": True, "requireLinkedDimensions": False},
        },
    )
    dval_strict = c.call(
        "drawing",
        {
            "action": "validate_drawing",
            "docId": drw,
            "params": {
                "requireBom": True,
                "requireLinkedDimensions": True,
                "requireInsideFrame": True,
                "requireExact": True,
                "expectedDimensions": st["nominalDimensions"],
            },
        },
    )
    dims = dinsp["dimensions"]
    log(
        "重开工程图：inspect / validate_drawing",
        {
            "revision": dinsp.get("revision"),
            "titleBlock": dinsp.get("titleBlock"),
            "views": [(v["id"], v["name"], v["orientation"], v["bounds"], v["scale"]) for v in dinsp["views"]],
            "dimensions": [
                (d["id"], d["label"], d["kind"], d["status"], d["value"], d["viewId"]) for d in dims
            ],
            "bomCount": dinsp.get("bomCount"),
            "bomRows": [(r["partName"], r["qty"], r["kgEach"]) for r in dinsp["bom"][0]["rows"]],
            "balloonCount": dinsp.get("balloonCount"),
            "noteCount": dinsp.get("noteCount"),
            "validate.ok": dval.get("ok"),
            "validate.issueCount": dval.get("issueCount"),
            "validate.codes": sorted({i["code"] for i in dval.get("issues", [])}),
            "strict.ok": dval_strict.get("ok"),
            "strict.errorCount": dval_strict.get("errorCount"),
        },
    )
    assert (
        dinsp["dimensionCount"] == 10
        and dinsp["bomCount"] == 1
        and dinsp["balloonCount"] == 4
        and dinsp["noteCount"] >= 7
    )
    linked = [d for d in dims if d["status"] == "linked"]
    local = [d for d in dims if d["status"] == "local"]
    assert len(linked) == 10 and not local, dims
    assert len(dinsp["views"]) == 5
    (axial,) = [v for v in dinsp["views"] if v["kind"] == "section"]
    assert axial["scale"] == 1 and axial["hatchLineCount"] > 0 and axial["bounds"] == [275, 133, 395, 185]
    owners = {
        "52": "c6",
        "12": "c2",
        "24": "c2",
        "Ø92": "c2",
        "Ø120": "c2",
        "Ø60": "c2",
        "Ø44": "c3",
        "Ø26": "c6",
        "Ø14": "c9",
        "Ø8.5": "c2",
    }
    assert {d["label"]: d["componentIds"] for d in dims} == {
        label: [component] for label, component in owners.items()
    }
    assert (
        dinsp["titleBlock"].get("drawingNo") == "OS-ASM-002"
        and dinsp["titleBlock"].get("title") == "法兰轴套总成"
    )
    assert (
        dinsp["titleBlock"].get("projectionMethod") == "thirdAngle"
        and dinsp["titleBlock"].get("scale") == "1:2"
    )
    bq = {r["partName"].split(" [")[0]: r["qty"] for r in dinsp["bom"][0]["rows"]}
    assert bq == {"主法兰": 1, "带肩轴套": 1, "阶梯轴": 1, "安装螺钉": 6}, bq
    assert dval.get("ok") is True and dval.get("exportReady") is True and dval.get("errorCount") == 0
    assert dval_strict["ok"] and dval_strict["exportReady"] and dval_strict["issueCount"] == 0, dval_strict
    table = dinsp["bom"][0]
    assert table["massBasis"] == "occt" and abs(table["totalMassKg"] - mass["mass"]) < 1e-9, table
    assert len(table["rows"]) == len(bom["rows"]) == 4
    for a, b in zip(table["rows"], bom["rows"]):
        assert a["partName"] == b["partName"] and abs(a["kgEach"] - b["kgEach"]) < 1e-10
    R["drawing"] = {
        "dimensionCount": dinsp["dimensionCount"],
        "linkedCount": len(linked),
        "localCount": len(local),
        "dimensions": [
            {
                k: d[k]
                for k in (
                    "id",
                    "label",
                    "kind",
                    "status",
                    "value",
                    "viewId",
                    "componentIds",
                    "boltCircleFeatureId",
                )
                if k in d
            }
            for d in dims
        ],
        "views": [
            {
                "id": v["id"],
                "name": v["name"],
                "kind": v["kind"],
                "hatchLineCount": v.get("hatchLineCount", 0),
                "orientation": v["orientation"],
                "scale": v["scale"],
                "bounds": v["bounds"],
            }
            for v in dinsp["views"]
        ],
        "bom": {
            "rowCount": table["rowCount"],
            "rows": table["rows"],
            "totalMassKg": table["totalMassKg"],
            "massBasis": table["massBasis"],
            "balloonCount": dinsp["balloonCount"],
        },
        "noteCount": dinsp["noteCount"],
        "titleBlock": dinsp["titleBlock"],
        "validate": {
            "ok": dval.get("ok"),
            "exportReady": dval.get("exportReady"),
            "errorCount": dval.get("errorCount"),
            "warningCodes": sorted({i["code"] for i in dval.get("issues", [])}),
        },
        "strictLinkedOnly": {"ok": dval_strict.get("ok"), "errorCount": dval_strict.get("errorCount")},
        "strict": {k: dval_strict[k] for k in ("ok", "exportReady", "issueCount", "warnings")},
    }

    # ---------------- files + STEP structure + PDF/PNG ----------------
    files = {}
    for name in [
        "主法兰.osd",
        "带肩轴套.osd",
        "阶梯轴.osd",
        "安装螺钉.osd",
        "法兰轴套总成.osa",
        "法兰轴套总成工程图.osdrw",
        "主法兰.step",
        "带肩轴套.step",
        "阶梯轴.step",
        "安装螺钉.step",
        "法兰轴套总成.step",
        "法兰轴套总成工程图.pdf",
        "法兰轴套总成工程图.png",
    ]:
        p = BASE / name
        assert p.exists() and p.stat().st_size > 500, name
        files[name] = p.stat().st_size
    step_info = {}
    csv_path = BASE / "法兰轴套总成明细表.csv"
    with csv_path.open(encoding="utf-8-sig", newline="") as stream:
        records = list(csv.reader(stream))
    assert len(records) == 6 and int(records[-1][4]) == 9
    assert abs(float(records[-1][6]) - mass["mass"]) < 1e-9
    files[csv_path.name] = csv_path.stat().st_size
    for name in ["主法兰.step", "带肩轴套.step", "阶梯轴.step", "安装螺钉.step", "法兰轴套总成.step"]:
        txt = (BASE / name).read_text(encoding="utf-8", errors="ignore")
        info = {
            "ISO-10303-21": "ISO-10303-21" in txt,
            "MANIFOLD_SOLID_BREP": txt.count("MANIFOLD_SOLID_BREP"),
            "CARTESIAN_POINT": txt.count("CARTESIAN_POINT"),
            "PRODUCT": txt.count("PRODUCT("),
            "NEXT_ASSEMBLY_USAGE_OCCURRENCE": txt.count("NEXT_ASSEMBLY_USAGE_OCCURRENCE"),
        }
        assert info["ISO-10303-21"] and info["MANIFOLD_SOLID_BREP"] >= 1, (name, info)
        if name == "法兰轴套总成.step":
            assert (
                info["MANIFOLD_SOLID_BREP"] == 4
                and info["PRODUCT"] == 5
                and info["NEXT_ASSEMBLY_USAGE_OCCURRENCE"] == 9
            ), info
        step_info[name] = info
    log("交付文件与 STEP 结构检查", {"files": files, "step": step_info})
    R["files"] = files
    R["stepStructure"] = step_info

    R["stepReadback"] = {}
    for name, volume, count in [(n, r["volume"], 1) for n, r in R["parts"].items()] + [
        ("法兰轴套总成", mass["volume"], 9)
    ]:
        ro = c.call("workspace", {"action": "open", "path": str(BASE / (name + ".step"))})
        model = c.call("inspect", {"what": "exact", "docId": docid(ro)})["model"]
        assert model["solids"] == count and abs(model["volume"] - volume) < 1e-5, (name, model)
        R["stepReadback"][name] = model
    log("五份 STEP 回读", R["stepReadback"])

    # PDF header / PNG pixel size
    pdf_head = (BASE / "法兰轴套总成工程图.pdf").read_bytes()[:8]
    assert pdf_head.startswith(b"%PDF-")
    sp = subprocess.run(
        ["sips", "-g", "pixelWidth", "-g", "pixelHeight", str(BASE / "法兰轴套总成工程图.png")],
        capture_output=True,
        text=True,
        check=True,
    )
    sizes = {
        line.strip().split(": ")[0]: int(line.split(": ")[1])
        for line in sp.stdout.splitlines()
        if line.strip().startswith("pixel")
    }
    assert sizes["pixelWidth"] > sizes["pixelHeight"] > 700, sizes
    R["raster"] = {"pdfHeader": pdf_head.decode("latin1"), **sizes}
    log("PDF/PNG 检查", R["raster"])

    R["parameterChangeTest"] = st["stage1"]["flange"]
    R["design"] = {
        "parts": 4,
        "instances": 9,
        "mainFlange": {
            "Ø120×12": True,
            "bossØ60×24": True,
            "centerBoreØ32.2": True,
            "PCDØ92": True,
            "boltHoles6×Ø8.5": True,
            "holesSource": "1 seed hole + circularPattern count 6 angle 360 axis Y",
        },
        "bushing": "Ø32×36 body + Ø44×4 shoulder + Ø20.2 bore",
        "shaft": "Ø20×44 journal + Ø26×8 step",
        "screw": "Ø14×6 head C0.8 + Ø8.3×15 plain shank ×6 (feature-driven component pattern)",
        "mating": "3 concentric mates with rotation locked, 3 coincident mates and a pattern driven by the flange holes",
        "clearances": {
            "bushingOD_to_flangeBore": 0.1,
            "shaft_to_bushingBore": 0.1,
            "screwShank_to_hole": 0.1,
            "unit": "mm radial, diametral 0.2",
        },
    }
    R["reopen"] = {"parts": 4, "assembly": 1, "drawing": 1, "allWithinSameFreshProcess": True}
    (BASE / "verification.json").write_text(json.dumps(R, ensure_ascii=False, indent=1), encoding="utf-8")
    log(
        "验证结果汇总 verification.json",
        {
            "partsOk": {k: v["validateOk"] for k, v in R["parts"].items()},
            "assembly": {k: R["assembly"][k] for k in ["solverStatus", "totalInstances", "mates"]},
            "mass": R["assembly"]["mass"],
            "interference": R["assembly"]["interference"],
            "drawing": {
                k: R["drawing"][k] for k in ["dimensionCount", "linkedCount", "localCount", "noteCount", "bom"]
            },
            "files": files,
        },
    )
    print("\nSTAGE4 OK")
