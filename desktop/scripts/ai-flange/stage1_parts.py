"""Stage 1: build the four parameterized parts of the vertical flanged bushing assembly.

Parts (all Y-up, mm):
  主法兰.osd      Ø120×12 flange + Ø60×24 coaxial boss + Ø32.2 through bore
                  + 6×Ø8.5 through holes on Ø92 PCD (1 seed hole + circular pattern 6)
  带肩轴套.osd    Ø32×36 bushing body + Ø44×4 top shoulder + Ø20.2 through bore
  阶梯轴.osd      Ø20×44 journal (y=-4..40) + Ø26×8 step (y=40..48)
  安装螺钉.osd    Ø14×6 head (chamfer C0.8) + Ø8.3×15 plain shank (no thread)

Each part gets variables/formulas, a persisted design_intent with acceptance checks,
validate_part (exact OCCT), exact / check / holes queries, native save and STEP export.
The flange additionally tests a key parameter change (配合间隙 0.2 -> 0.4 -> 0.2) with rebuild.
"""

import json
import math
import pathlib

from opensolid_client import OpenSolid

BASE = pathlib.Path.cwd()
LOG = str(BASE / "diagnostics.jsonl")
DIAG = BASE / "diagnostics.md"


def log(title, obj):
    txt = obj if isinstance(obj, str) else json.dumps(obj, ensure_ascii=False, indent=1)
    with open(DIAG, "a", encoding="utf-8") as f:
        f.write(f"\n## {title}\n\n```text\n{txt}\n```\n")
    print(f"\n--- {title} ---\n{txt[:1400]}")


def build(c, title, ops, intent, expected_volume):
    fname = title + ".osd"
    req = {
        "newPart": True,
        "strict": True,
        "title": title,
        "ops": [*ops, {"type": "design_intent", "params": intent}],
    }
    inspect = {"what": "validate_part", "params": {"requireExact": True}}
    d = c.call("build_part", {**req, "dryRun": True, "inspect": inspect})
    log(f"{title} 试算 dryRun", {k: d.get(k) for k in ["ok", "executed", "check", "message", "errors"]})
    assert d.get("ok") and d["inspection"]["ok"] and d["inspection"]["boundsBasis"] == "occt", d
    assert len(d["inspection"]["checks"]) == len(intent["acceptance"])
    b = c.call("build_part", {**req, **d["commitGuard"]})
    assert b.get("ok"), b
    log(f"{title} 正式创建", {k: b.get(k) for k in ["ok", "createdIds", "summary", "message"]})
    doc, rev = b["summary"]["docId"], b["summary"]["revision"]
    vp = c.call(
        "inspect", {"what": "validate_part", "docId": doc, "ifRevision": rev, "params": {"requireExact": True}}
    )
    log(
        f"{title} validate_part（精确）",
        {k: vp.get(k) for k in ["ok", "checks", "issues", "warnings", "volumeBasis"]},
    )
    assert vp.get("ok") is True and vp["boundsBasis"] == "occt", vp
    assert all(
        row["basis"] == "occt"
        for row in vp["checks"]
        if row["kind"] in ("size", "boundsMin", "boundsMax", "volume")
    )
    exact = c.call("inspect", {"what": "exact", "docId": doc, "ifRevision": rev})
    log(
        f"{title} exact",
        {
            "volume": exact["model"]["volume"],
            "solids": exact["model"]["solids"],
            "faces": exact["model"]["faces"],
            "cylinders": exact["model"]["cylinders"],
        },
    )
    assert abs(exact["model"]["volume"] - expected_volume) < 0.02, (exact["model"]["volume"], expected_volume)
    chk = c.call("inspect", {"what": "check", "docId": doc, "ifRevision": rev})
    log(f"{title} check", chk)
    assert chk.get("valid") and chk.get("watertight")
    save = c.call("workspace", {"action": "save", "docId": doc, "ifRevision": rev, "path": str(BASE / fname)})
    log(f"{title} 保存原生零件", save)
    assert save["revision"] > rev and save["docId"] == doc
    step = c.call(
        "export",
        {
            "format": "step-exact",
            "path": str(BASE / fname.replace(".osd", ".step")),
            "docId": doc,
            "ifRevision": save["revision"],
        },
    )
    log(
        f"{title} STEP 导出",
        {k: step.get(k) for k in ["path", "bytes", "format"]} if isinstance(step, dict) else step,
    )
    assert isinstance(step, dict) and step.get("bytes", 0) > 1000, step
    ev = step.get("exact", {}).get("model", {}).get("volume")
    assert ev is not None and abs(ev - expected_volume) < 0.02, (ev, expected_volume, step)
    return doc, save["revision"], exact["model"]["volume"], b["createdIds"]


with OpenSolid(log_path=LOG) as c:
    results = {}

    # ======================= 1. 主法兰 =======================
    R_FLANGE, T_FLANGE = 60.0, 12.0
    R_BOSS, H_BOSS = 30.0, 24.0
    BORE = 32.2
    PCD_R, D_BOLT = 46.0, 8.5
    N_BOLT = 6
    V_FLANGE = math.pi * (
        R_FLANGE**2 * T_FLANGE
        + R_BOSS**2 * H_BOSS
        - (BORE / 2) ** 2 * (T_FLANGE + H_BOSS)
        - N_BOLT * (D_BOLT / 2) ** 2 * T_FLANGE
    )
    flange_ops = [
        {
            "type": "primitive",
            "params": {
                "kind": "cylinder",
                "plane": "top",
                "radius": R_FLANGE,
                "depth": T_FLANGE,
                "name": "法兰盘Ø120x12",
            },
        },
        {
            "type": "primitive",
            "params": {
                "kind": "cylinder",
                "attach": {"face": "top", "featureId": "$op1"},
                "radius": R_BOSS,
                "depth": H_BOSS,
                "merge": True,
                "name": "同轴凸台Ø60x24",
            },
        },
        {
            "type": "feature",
            "params": {
                "kind": "hole",
                "attach": "top",
                "diameter": BORE,
                "through": True,
                "name": "中心通孔Ø32.2",
            },
        },
        {
            "type": "feature",
            "params": {
                "kind": "hole",
                "attach": {"face": "top", "featureId": "$op1"},
                "diameter": D_BOLT,
                "points": [[PCD_R, 0]],
                "through": True,
                "name": "安装孔Ø8.5",
            },
        },
        {
            "type": "feature",
            "params": {
                "kind": "circularPattern",
                "sourceFeature": "$op4",
                "count": N_BOLT,
                "axis": "y",
                "angle": 360,
                "name": "安装孔圆周阵列6x",
            },
        },
    ]
    F1, F2, F3, F4, F5 = "$op1", "$op2", "$op3", "$op4", "$op5"
    fl_vars = {
        "法兰外径": "120mm",
        "法兰厚度": "12mm",
        "凸台直径": "60mm",
        "凸台高度": "24mm",
        "轴套外径": "32mm",
        "配合间隙": "0.2mm",
        "中心孔径": "轴套外径+配合间隙",
        "节圆直径": "法兰外径-28mm",
        "安装孔径": "8.5mm",
        "安装孔数量": "6",
    }
    fl_params = {
        f"{F1}.diameter": "法兰外径",
        f"{F1}.depth": "法兰厚度",
        f"{F2}.diameter": "凸台直径",
        f"{F2}.depth": "凸台高度",
        f"{F3}.diameter": "中心孔径",
        f"{F4}.diameter": "安装孔径",
        f"{F5}.boltCircleDiameter": "节圆直径",
        f"{F5}.count": "安装孔数量",
    }
    fl_intent = {
        "goal": "Y轴立式可拆法兰轴套总成的主法兰：Ø120×12法兰盘、Ø60×24同轴凸台、Ø32.2贯穿中心孔、节圆Ø92上6个等角Ø8.5贯穿安装孔",
        "requirements": [
            "法兰盘Ø120×12",
            "同轴凸台Ø60×24",
            "中心孔Ø32.2贯穿总高36",
            "6×Ø8.5贯穿孔位于Ø92节圆，等角60°",
            "中心孔径=轴套外径+配合间隙（直径间隙0.2）",
            "节圆直径=法兰外径-28mm",
        ],
        "assumptions": [
            "材料45钢，密度7850 kg/m³",
            "未注线性公差GB/T 1804-m",
            "安装孔由单个种子孔经6等分圆周阵列生成",
        ],
        "openQuestions": ["安装孔是否需要沉头/沉孔以容纳螺钉头？当前采用外露头简化"],
        "variables": fl_vars,
        "parameters": fl_params,
        "acceptance": [
            {"name": "外形120x36x120", "kind": "size", "expected": [120, 36, 120], "tolerance": 0.01},
            {"name": "包围盒最小", "kind": "boundsMin", "expected": [-60, 0, -60], "tolerance": 0.01},
            {"name": "包围盒最大", "kind": "boundsMax", "expected": [60, 36, 60], "tolerance": 0.01},
            {"name": "精确体积", "kind": "volume", "expected": round(V_FLANGE, 6), "tolerance": 0.02},
            {"name": "实体数", "kind": "bodyCount", "expected": 1},
            {"name": "水密", "kind": "watertight", "expected": True},
            {"name": "中心孔Ø32.2", "kind": "holeDiameter", "expected": 32.2, "featureId": F3},
            {"name": "中心孔数量1", "kind": "holeCount", "expected": 1, "featureId": F3},
            {"name": "种子安装孔Ø8.5", "kind": "holeDiameter", "expected": 8.5, "featureId": F4},
            {"name": "种子安装孔数量1", "kind": "holeCount", "expected": 1, "featureId": F4},
            {"name": "阵列含种子共六孔", "kind": "holeCount", "expected": 6, "featureId": F5},
            {
                "name": "节圆直径",
                "kind": "boltCircleDiameter",
                "expected": 92,
                "featureId": F5,
                "tolerance": 0.001,
            },
            {"name": "贯通阵列", "kind": "holeThrough", "expected": True, "featureId": F5},
        ],
    }
    fdoc, frev, fvol, fids = build(c, "主法兰", flange_ops, fl_intent, V_FLANGE)

    # verify 6 bolt holes + center bore with holes/view queries
    fholes = c.call("inspect", {"what": "holes", "docId": fdoc, "ifRevision": frev, "limit": 8})
    log(
        "主法兰 holes（孔向导原始孔位）",
        {
            "count": len(fholes.get("holes", [])),
            "items": [
                {k: h.get(k) for k in ["site", "uv", "design", "axisCheck", "remainingThickness"]}
                for h in fholes.get("holes", [])
            ],
        },
    )
    fview = c.call(
        "inspect",
        {
            "what": "views",
            "view": "top",
            "docId": fdoc,
            "ifRevision": frev,
            "params": {"probes": [[46, 0], [-46, 0], [0, 0], [0, 46], [23, 39.8372]], "mapWidth": 0},
        },
    )
    circles = [(round(x["diameter"], 3), [round(v, 3) for v in x["uv"]]) for x in fview["views"][0]["circles"]]
    log(
        "主法兰 top 视图圆与探针",
        {"circles": circles, "probes": [(p["uv"], p["totalThickness"]) for p in fview["views"][0]["probes"]]},
    )
    assert sum(1 for d, _ in circles if abs(d - 8.5) < 1e-3) == 6, circles
    assert all(p["totalThickness"] == 0 for p in fview["views"][0]["probes"][:3]), fview["views"][0]["probes"]
    assert fview["views"][0]["probes"][3]["totalThickness"] == 12, fview["views"][0]["probes"]
    assert fview["views"][0]["probes"][4]["totalThickness"] == 0, fview["views"][0]["probes"]

    # ---- key parameter change test: 配合间隙 0.2 -> 0.4 (derived 中心孔径 32.4), rebuild, inspect, restore ----
    ch = c.call(
        "workspace",
        {
            "action": "configure",
            "docId": fdoc,
            "ifRevision": frev,
            "params": {"action": "set", "variables": {"配合间隙": "0.4mm"}},
        },
    )
    log("主法兰 关键参数试改：配合间隙 0.2->0.4mm", ch)
    assert isinstance(ch, dict) and ch.get("revision"), ch
    frev = ch["revision"]
    ex40 = c.call("inspect", {"what": "exact", "docId": fdoc, "ifRevision": frev})
    des40 = c.call("inspect", {"what": "design", "docId": fdoc, "ifRevision": frev})
    vars40 = {v["name"]: v["value"] for v in des40["variables"]}
    v40 = ex40["model"]["volume"]
    expected_delta = math.pi / 4 * (32.4**2 - 32.2**2) * 36.0
    log(
        "主法兰 改参后 exact/派生值",
        {
            "volume": v40,
            "delta": v40 - fvol,
            "expectedDelta": -expected_delta,
            "配合间隙": vars40.get("配合间隙"),
            "中心孔径": vars40.get("中心孔径"),
        },
    )
    assert abs(vars40["中心孔径"] - 32.4) < 1e-6, vars40
    assert abs((fvol - v40) - expected_delta) < 0.02, (fvol - v40, expected_delta)
    vw40 = c.call(
        "inspect",
        {
            "what": "views",
            "view": "top",
            "docId": fdoc,
            "ifRevision": frev,
            "params": {"probes": [[46, 0], [0, 0]], "mapWidth": 0},
        },
    )
    assert sum(1 for x in vw40["views"][0]["circles"] if abs(x["diameter"] - 8.5) < 1e-3) == 6
    assert any(abs(x["diameter"] - 32.4) < 1e-3 for x in vw40["views"][0]["circles"])
    vp40 = c.call(
        "inspect", {"what": "validate_part", "docId": fdoc, "ifRevision": frev, "params": {"requireExact": True}}
    )
    log(
        "主法兰改参后检查中心孔径和体积两项失败",
        {"ok": vp40.get("ok"), "failed": [x for x in vp40.get("checks", []) if not x.get("passed")]},
    )
    assert vp40.get("ok") is False and {x["kind"] for x in vp40["checks"] if not x["passed"]} == {
        "holeDiameter",
        "volume",
    }
    back = c.call(
        "workspace",
        {
            "action": "configure",
            "docId": fdoc,
            "ifRevision": frev,
            "params": {"action": "set", "variables": {"配合间隙": "0.2mm"}},
        },
    )
    log("主法兰 恢复 配合间隙 0.2mm", back)
    assert isinstance(back, dict) and back.get("revision"), back
    frev = back["revision"]
    exback = c.call("inspect", {"what": "exact", "docId": fdoc, "ifRevision": frev})
    vpback = c.call(
        "inspect", {"what": "validate_part", "docId": fdoc, "ifRevision": frev, "params": {"requireExact": True}}
    )
    log("主法兰 恢复后 exact/validate", {"volume": exback["model"]["volume"], "ok": vpback.get("ok")})
    assert abs(exback["model"]["volume"] - V_FLANGE) < 0.02 and vpback.get("ok") is True
    save_back = c.call(
        "workspace", {"action": "save", "docId": fdoc, "ifRevision": frev, "path": str(BASE / "主法兰.osd")}
    )
    log("主法兰 恢复后保存", save_back)
    assert save_back["docId"] == fdoc and save_back["revision"] > frev
    results["flange"] = {
        "volume": fvol,
        "volumeAfterClearance04": v40,
        "expectedDelta": -expected_delta,
        "volumeRestored": exback["model"]["volume"],
        "validated": True,
    }

    # ======================= 2. 带肩轴套 =======================
    V_BUSH = math.pi * (16.0**2 * 36.0 + 22.0**2 * 4.0 - 10.1**2 * 40.0)
    bush_ops = [
        {
            "type": "primitive",
            "params": {"kind": "cylinder", "plane": "top", "radius": 16, "depth": 36, "name": "轴套筒体Ø32x36"},
        },
        {
            "type": "primitive",
            "params": {
                "kind": "cylinder",
                "attach": "top",
                "radius": 22,
                "depth": 4,
                "merge": True,
                "name": "顶端挡肩Ø44x4",
            },
        },
        {
            "type": "feature",
            "params": {
                "kind": "hole",
                "attach": "top",
                "diameter": 20.2,
                "through": True,
                "name": "阶梯通孔Ø20.2",
            },
        },
    ]
    B1, B2, B3 = "$op1", "$op2", "$op3"
    bu_vars = {
        "主件总高": "36mm",
        "轴套外径": "32mm",
        "挡肩直径": "44mm",
        "挡肩高度": "4mm",
        "轴径": "20mm",
        "配合间隙": "0.2mm",
        "轴套内径": "轴径+配合间隙",
    }
    bu_params = {
        f"{B1}.diameter": "轴套外径",
        f"{B1}.depth": "主件总高",
        f"{B2}.diameter": "挡肩直径",
        f"{B2}.depth": "挡肩高度",
        f"{B3}.diameter": "轴套内径",
    }
    bu_intent = {
        "goal": "独立带肩轴套：筒体Ø32×36插入主法兰Ø32.2中心孔，顶端Ø44×4挡肩坐落在凸台顶面，内孔Ø20.2与Ø20轴配合",
        "requirements": ["筒体Ø32×36，长度适配主件总高36", "顶端挡肩Ø44×4", "贯穿内孔Ø20.2=轴径20+直径间隙0.2"],
        "assumptions": [
            "装配指定 ZCuSn10P1 锡青铜，密度 8800 kg/m³",
            "未注公差GB/T 1804-m",
            "外圆与主法兰孔单边间隙0.1mm",
        ],
        "variables": bu_vars,
        "parameters": bu_params,
        "acceptance": [
            {"name": "外形44x40x44", "kind": "size", "expected": [44, 40, 44], "tolerance": 0.01},
            {"name": "精确体积", "kind": "volume", "expected": round(V_BUSH, 6), "tolerance": 0.02},
            {"name": "实体数1", "kind": "bodyCount", "expected": 1},
            {"name": "水密", "kind": "watertight", "expected": True},
            {"name": "内孔Ø20.2", "kind": "holeDiameter", "expected": 20.2, "featureId": B3},
            {"name": "内孔数量1", "kind": "holeCount", "expected": 1, "featureId": B3},
        ],
    }
    bdoc, _, bvol, _ = build(c, "带肩轴套", bush_ops, bu_intent, V_BUSH)
    results["bushing"] = {"volume": bvol}

    # ======================= 3. 阶梯轴 =======================
    V_SHAFT = math.pi * (10.0**2 * 44.0 + 13.0**2 * 8.0)
    shaft_ops = [
        {
            "type": "primitive",
            "params": {
                "kind": "cylinder",
                "plane": "top",
                "offset": -4,
                "radius": 10,
                "depth": 44,
                "name": "轴颈Ø20x44",
            },
        },
        {
            "type": "primitive",
            "params": {
                "kind": "cylinder",
                "attach": "top",
                "radius": 13,
                "depth": 8,
                "merge": True,
                "name": "轴头Ø26x8",
            },
        },
    ]
    S1, S2 = "$op1", "$op2"
    sh_vars = {
        "轴径": "20mm",
        "轴颈长度": "44mm",
        "轴头直径": "26mm",
        "轴头高度": "8mm",
        "轴总长": "轴颈长度+轴头高度",
    }
    sh_params = {
        f"{S1}.diameter": "轴径",
        f"{S1}.depth": "轴颈长度",
        f"{S2}.diameter": "轴头直径",
        f"{S2}.depth": "轴头高度",
    }
    sh_intent = {
        "goal": "Ø20阶梯轴：Ø20×44轴颈穿过轴套内孔Ø20.2并向下伸出法兰4mm，顶端Ø26×8轴头抵在轴套挡肩顶面",
        "requirements": [
            "轴颈Ø20×44（y=-4..40）",
            "轴头Ø26×8（y=40..48）",
            "轴颈与轴套单边间隙0.1mm",
            "轴头底面与挡肩顶面贴合",
        ],
        "assumptions": [
            "装配指定 40Cr 调质，密度 7850 kg/m³",
            "未注公差GB/T 1804-m",
            "轴总长=轴颈长度+轴头高度=52mm",
        ],
        "variables": sh_vars,
        "parameters": sh_params,
        "acceptance": [
            {"name": "外形26x52x26", "kind": "size", "expected": [26, 52, 26], "tolerance": 0.01},
            {"name": "包围盒最小", "kind": "boundsMin", "expected": [-13, -4, -13], "tolerance": 0.01},
            {"name": "包围盒最大", "kind": "boundsMax", "expected": [13, 48, 13], "tolerance": 0.01},
            {"name": "精确体积", "kind": "volume", "expected": round(V_SHAFT, 6), "tolerance": 0.02},
            {"name": "实体数1", "kind": "bodyCount", "expected": 1},
            {"name": "水密", "kind": "watertight", "expected": True},
        ],
    }
    sdoc, _, svol, _ = build(c, "阶梯轴", shaft_ops, sh_intent, V_SHAFT)
    results["shaft"] = {"volume": svol}

    # ======================= 4. 安装螺钉 =======================
    V_SCREW = math.pi * (7.0**2 * 6.0 + 4.15**2 * 15.0) - math.pi * 0.8**2 * (7.0 - 0.8 / 3.0)
    screw_ops = [
        {
            "type": "primitive",
            "params": {"kind": "cylinder", "plane": "top", "radius": 7, "depth": 6, "name": "螺钉头Ø14x6"},
        },
        {
            "type": "primitive",
            "params": {
                "kind": "cylinder",
                "attach": "bottom",
                "radius": 4.15,
                "depth": 15,
                "merge": True,
                "name": "光杆Ø8.3x15",
            },
        },
        {
            "type": "feature",
            "params": {"kind": "chamfer", "distance": 0.8, "edgeFilter": "top", "name": "头部倒角C0.8"},
        },
    ]
    C1, C2, C3 = "$op1", "$op2", "$op3"
    sc_vars = {
        "头径": "14mm",
        "头高": "6mm",
        "杆径": "8.3mm",
        "杆长": "15mm",
        "螺钉总长": "头高+杆长",
        "安装孔径": "8.5mm",
    }
    sc_params = {
        f"{C1}.diameter": "头径",
        f"{C1}.depth": "头高",
        f"{C2}.diameter": "杆径",
        f"{C2}.depth": "杆长",
        f"{C3}.distance": "0.8mm",
    }
    sc_intent = {
        "goal": "带头安装螺钉（简化无螺纹）：Ø14×6头+C0.8倒角，Ø8.3×15光杆，6件沿Ø92节圆均布，头部支承在法兰顶面，杆端伸出法兰底面3mm",
        "requirements": [
            "头部Ø14×6，顶缘倒角C0.8",
            "光杆Ø8.3×15，穿过Ø8.5安装孔（单边间隙0.1mm）",
            "总长21=头高6+杆长15",
            "螺钉头底面与法兰顶面贴合，杆端伸出3mm（15-12）",
        ],
        "assumptions": ["简化无螺纹光杆", "装配指定 304 不锈钢，密度 7900 kg/m³", "未注公差GB/T 1804-m"],
        "openQuestions": ["实际紧固方式、螺纹规格与配合公差待确认"],
        "variables": sc_vars,
        "parameters": sc_params,
        "acceptance": [
            {"name": "外形14x21x14", "kind": "size", "expected": [14, 21, 14], "tolerance": 0.01},
            {"name": "包围盒最小", "kind": "boundsMin", "expected": [-7, -15, -7], "tolerance": 0.01},
            {"name": "包围盒最大", "kind": "boundsMax", "expected": [7, 6, 7], "tolerance": 0.01},
            {"name": "精确体积", "kind": "volume", "expected": round(V_SCREW, 6), "tolerance": 0.02},
            {"name": "实体数1", "kind": "bodyCount", "expected": 1},
            {"name": "水密", "kind": "watertight", "expected": True},
        ],
    }
    cdoc, _, cvol, _ = build(c, "安装螺钉", screw_ops, sc_intent, V_SCREW)
    results["screw"] = {"volume": cvol}

    (BASE / "state.json").write_text(
        json.dumps(
            {
                "parts": {"flange": fdoc, "bushing": bdoc, "shaft": sdoc, "screw": cdoc},
                "holePatternId": fids[4],
                "expected": {"flange": V_FLANGE, "bushing": V_BUSH, "shaft": V_SHAFT, "screw": V_SCREW},
                "stage1": results,
            },
            ensure_ascii=False,
            indent=1,
        ),
        encoding="utf-8",
    )
    print("\nSTAGE1 OK", json.dumps(results, ensure_ascii=False, indent=1))
