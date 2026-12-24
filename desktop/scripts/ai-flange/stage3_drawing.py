"""Stage 3: A3 third-angle assembly drawing, section, BOM, balloons, linked dimensions, notes and PDF."""

import json
import pathlib
import subprocess

from opensolid_client import OpenSolid

BASE = pathlib.Path.cwd()
LOG = str(BASE / "diagnostics.jsonl")
DIAG = BASE / "diagnostics.md"


def log(title, obj):
    txt = obj if isinstance(obj, str) else json.dumps(obj, ensure_ascii=False, indent=1)
    with open(DIAG, "a", encoding="utf-8") as f:
        f.write(f"\n## {title}\n\n```text\n{txt}\n```\n")
    print(f"\n--- {title} ---\n{txt[:900]}")


with OpenSolid(log_path=LOG) as c:
    op = c.call("workspace", {"action": "open", "path": str(BASE / "法兰轴套总成.osa")})
    log(
        "打开装配用于出图",
        {k: op.get(k) for k in ["docId", "docType", "title", "revision"]} if isinstance(op, dict) else op,
    )
    asm = op.get("docId") or op.get("summary", {}).get("docId")
    assert asm, op
    made = c.call(
        "drawing",
        {
            "action": "create_from_doc",
            "sourceDocId": asm,
            "name": "法兰轴套总成工程图",
            "params": {
                "paperSize": "A3",
                "orientation": "landscape",
                "projectionMethod": "third",
                "includeIso": True,
            },
        },
    )
    log("创建工程图（标准三视图 + 等轴测，A3 横向，第三角法，1:2）", made)
    drw = made["docId"]
    rev = made["revision"]
    assert made.get("featureCount") == 4, made
    insp0 = c.call("drawing", {"action": "inspect", "docId": drw})
    views = {v["id"]: v for v in insp0["views"]}
    log("视图与边界", [(v["id"], v["name"], v["orientation"], v["bounds"], v["scale"]) for v in insp0["views"]])
    for vid in ["dv2", "dv3", "dv4", "dv5"]:
        assert vid in views, views.keys()

    # auto balloons creates the linked BOM table + 4 balloons
    ab = c.call("drawing", {"action": "auto_balloon", "docId": drw, "revision": rev, "requireExact": True})
    log("自动序号与关联 BOM", ab)
    assert isinstance(ab, dict) and ab.get("createdId"), ab
    rev = ab.get("revision", rev)

    # Resolve component-specific picks from the projection, in paper mm.
    def picks(view, group, key):
        out = []
        while True:
            p = c.call("drawing", {"action": "inspect", "viewId": view, "start": len(out), "limit": 32})[group]
            out.extend(p[key])
            if not p["truncated"]:
                return out
            assert p[key]

    rims = picks("dv2", "rimPicks", "points")
    circles = picks("dv3", "circlePicks", "circles")
    patterns = picks("dv3", "boltCirclePicks", "patterns")
    (flange_pattern,) = [p for p in patterns if p["componentId"] == "c2"]
    assert flange_pattern["count"] == 6 and abs(flange_pattern["modelDiameter"] - 92) < 1e-6

    def ends(component):
        return [p["point"] for p in rims if p["componentId"] == component]

    def rim(component, side, level):
        pts = ends(component)
        y = sorted({round(p["y"], 5) for p in pts})[level]
        return side((p for p in pts if abs(p["y"] - y) < 1e-4), key=lambda p: p["x"])

    def center(component, d, x, y):
        candidates = [
            p["center"] for p in circles if p["componentId"] == component and abs(p["modelDiameter"] - d) < 1e-5
        ]
        # Prefer the closest occurrence to avoid stacking the hole and head leaders.
        return min(candidates, key=lambda p: (p["x"] - x) ** 2 + (p["y"] - y) ** 2)

    def radial(component, d, x, y):
        return {
            "viewId": "dv3",
            "componentId": component,
            "kind": "diameter",
            "center": center(component, d, x, y),
            "modelDiameter": d,
            "textPos": [x, y],
        }

    dim_specs = [
        (
            "总高 52",
            {
                "viewId": "dv2",
                "kind": "vertical",
                "componentId": "c6",
                "p1": rim("c6", min, 0),
                "p2": rim("c6", min, -1),
                "textPos": [68, 118],
            },
            52,
        ),
        (
            "法兰厚 12",
            {
                "viewId": "dv2",
                "kind": "vertical",
                "componentId": "c2",
                "p1": rim("c2", min, 0),
                "p2": rim("c2", min, 1),
                "textPos": [80, 110],
            },
            12,
        ),
        (
            "凸台高 24",
            {
                "viewId": "dv2",
                "kind": "vertical",
                "componentId": "c2",
                "p1": rim("c2", max, 1),
                "p2": rim("c2", max, 2),
                "textPos": [160, 119],
            },
            24,
        ),
        ("Ø120 法兰", radial("c2", 120, 55, 258), 120),
        ("Ø60 凸台", radial("c2", 60, 122, 265), 60),
        ("Ø44 挡肩", radial("c3", 44, 54, 226), 44),
        ("Ø26 轴头", radial("c6", 26, 62, 190), 26),
        ("Ø14 螺钉头", radial("c9", 14, 180, 206), 14),
        ("Ø8.5 安装孔", radial("c2", 8.5, 172, 252), 8.5),
        (
            "安装孔节圆 Ø92",
            {
                "viewId": "dv3",
                "kind": "linear",
                "componentId": "c2",
                "boltCircleFeatureId": flange_pattern["featureId"],
                "textPos": [117.4, 174],
            },
            92,
        ),
    ]
    nominal = {}
    for label, d, expected in dim_specs:
        r = c.call(
            "drawing",
            {
                "action": "add_dimension",
                "docId": drw,
                "revision": rev,
                "dimension": d,
                "requireLinkedDimensions": True,
            },
        )
        log(f"添加尺寸 {label}", r)
        assert isinstance(r, dict) and r.get("createdId"), r
        nominal[r["createdId"]] = expected
        rev = r.get("revision", rev)

    # Technical requirements / assembly notes in the lower-left free area
    notes = [
        {"text": "装配说明    /    设计验证样件", "pos": [34, 83], "bold": True, "fontSize": 4},
        {"text": "1.  轴套挡肩落在凸台顶面，轴头支承于挡肩，轴端伸出法兰底面 4 mm。", "pos": [34, 74]},
        {
            "text": "2.  法兰孔 Ø32.2 配轴套 Ø32，轴套孔 Ø20.2 配轴 Ø20，名义单边间隙均为 0.1 mm。",
            "pos": [34, 66],
        },
        {"text": "3.  6 × Ø8.5 通孔均布在 Ø92 节圆上，相邻孔夹角为 60°。", "pos": [34, 58]},
        {"text": "4.  安装螺钉采用 Ø8.3 光杆简化模型，头部倒角 C0.8，杆端伸出法兰底面 3 mm。", "pos": [34, 50]},
        {"text": "5.  明细表列出单件质量，按模型体积与指定材料密度计算。", "pos": [34, 42]},
        {"text": "6.  螺纹、紧固方式及配合公差待确认。本图仅供设计验证。", "pos": [34, 34]},
    ]
    for n in notes:
        r = c.call("drawing", {"action": "add_note", "docId": drw, "revision": rev, "note": n})
        assert isinstance(r, dict) and r.get("revision"), r
        rev = r["revision"]
    log("添加技术要求/装配说明注释", {"count": len(notes), "revision": rev})

    # Section through the shaft and two mounting holes, derived from the right view.
    x, y = views["dv4"]["pos"]
    section = c.call(
        "drawing",
        {
            "action": "add_view",
            "docId": drw,
            "revision": rev,
            "viewKind": "section",
            "parentViewId": "dv4",
            "scale": 1,
            "pos": [335, 159],
            "sectionLine": {
                "label": "A",
                "mode": "straight",
                "start": [x, y - 18],
                "end": [x, y + 19],
                "flipDir": True,
            },
        },
    )
    assert section["featureCount"] == 5, section
    rev = section["revision"]

    tb = c.call(
        "drawing",
        {
            "action": "update_sheet",
            "docId": drw,
            "revision": rev,
            "params": {
                "titleBlock": {
                    "title": "法兰轴套总成",
                    "drawingNo": "OS-ASM-002",
                    "partNo": "OS-ASM-002",
                    "material": "见明细表",
                    "drawnBy": "openSolid AI",
                    "checkedBy": "待审",
                    "company": "openSolid 设计验证",
                    "revision": "A",
                }
            },
        },
    )
    log("更新标题栏", tb)
    assert tb["revision"] > rev, tb
    rev = tb["revision"]

    # validate drawing before export
    val = c.call(
        "drawing",
        {
            "action": "validate_drawing",
            "docId": drw,
            "revision": rev,
            "params": {
                "requireBom": True,
                "requireLinkedDimensions": True,
                "requireInsideFrame": True,
                "requireExact": True,
                "expectedDimensions": nominal,
            },
        },
    )
    log("validate_drawing", val)
    assert isinstance(val, dict) and val.get("ok") is True, val

    insp = c.call("drawing", {"action": "inspect", "docId": drw, "includeAnnotations": True})
    axial = next(v for v in insp["views"] if v["id"] == section["createdId"])
    assert axial["hatchLineCount"] > 0 and axial["bounds"] == [275, 133, 395, 185], axial
    log("A-A 轴向剖面", axial)
    assert len(insp["annotations"]["items"]) == len(notes) + 4
    dims = insp["dimensions"]
    assert dims[-1]["boltCircleFeatureId"] == flange_pattern["featureId"] and dims[-1]["label"] == "Ø92"
    log(
        "工程图最终 inspect 摘要",
        {
            "revision": insp.get("revision"),
            "sheets": insp.get("sheets"),
            "views": [(v["id"], v["name"], v["orientation"], v["bounds"]) for v in insp["views"]],
            "dimensionCount": insp.get("dimensionCount"),
            "dimensions": [
                (d["id"], d["label"], d["kind"], d["status"], d["viewId"], d.get("pos")) for d in dims
            ],
            "bomCount": insp.get("bomCount"),
            "bom": insp.get("bom"),
            "balloonCount": insp.get("balloonCount"),
            "noteCount": insp.get("noteCount"),
            "titleBlock": insp.get("titleBlock"),
        },
    )
    assert insp["dimensionCount"] == len(dim_specs), insp["dimensionCount"]
    assert insp["bomCount"] == 1 and insp["balloonCount"] == 4
    # each dim value matches expectation; record linked vs local
    statuses = {}
    for d, (label, requested, expected) in zip(dims, dim_specs):
        assert d["componentIds"] == [requested["componentId"]], d
        assert abs(d["value"] - expected) < 1e-6, (label, d)
        statuses[label] = {
            "id": d["id"],
            "label": d["label"],
            "kind": d["kind"],
            "value": d["value"],
            "status": d["status"],
            "viewId": d["viewId"],
            "pos": d.get("pos"),
        }
    qty = {r["partName"].split(" [")[0]: r["qty"] for r in insp["bom"][0]["rows"]}
    assert qty == {"主法兰": 1, "带肩轴套": 1, "阶梯轴": 1, "安装螺钉": 6}, qty
    linked = [k for k, v in statuses.items() if v["status"] == "linked"]
    local = [k for k, v in statuses.items() if v["status"] == "local"]
    log("尺寸关联状态汇总", {"linked": linked, "local": local})
    assert len(linked) == 10 and not local, statuses

    save = c.call(
        "workspace",
        {
            "action": "save",
            "docId": drw,
            "ifRevision": insp["revision"],
            "path": str(BASE / "法兰轴套总成工程图.osdrw"),
            "params": {"relativeSources": True},
        },
    )
    log("保存工程图", save)
    assert save["docId"] == drw and save["revision"] > rev
    pdf = c.call(
        "export",
        {
            "format": "pdf",
            "path": str(BASE / "法兰轴套总成工程图.pdf"),
            "docId": drw,
            "ifRevision": save["revision"],
        },
    )
    log("导出工程图 PDF", pdf)
    pdf_path = BASE / "法兰轴套总成工程图.pdf"
    assert pdf["bytes"] == pdf_path.stat().st_size > 5000, pdf
    # rasterize for visual check (macOS sips)
    png = BASE / "法兰轴套总成工程图.png"
    subprocess.run(
        ["sips", "-s", "format", "png", str(pdf_path), "--out", str(png)],
        capture_output=True,
        text=True,
        check=True,
    )

    st = json.loads((BASE / "state.json").read_text(encoding="utf-8"))
    st.update(
        {
            "drawingDoc": drw,
            "drawingDimIds": list(nominal),
            "nominalDimensions": nominal,
            "dimensionStatuses": statuses,
            "drawing": {
                "revision": insp["revision"],
                "linked": linked,
                "local": local,
                "bomQty": qty,
                "bom": insp["bom"],
                "pdfBytes": pdf_path.stat().st_size,
                "validate": val,
            },
        }
    )
    (BASE / "state.json").write_text(json.dumps(st, ensure_ascii=False, indent=1), encoding="utf-8")
    print(
        "\nSTAGE3 OK",
        json.dumps({"linked": linked, "local": local, "pdfBytes": pdf_path.stat().st_size}, ensure_ascii=False),
    )
