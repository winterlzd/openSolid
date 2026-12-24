"""Stage 2: build, verify and export the mated assembly (9 instances, 4 part types).

Solver constraints:
  c3 带肩轴套 : concentric(OD Ø32 to flange bore Ø32.2) + coincident(shoulder underside to boss top y=36)
  c6 阶梯轴   : concentric(journal Ø20 to bushing bore Ø20.2) + coincident(collar underside to shoulder top y=40)
  c9 安装螺钉 : concentric(shank Ø8.3 to seed hole Ø8.5) + coincident(head underside to flange top y=12)
  pat12 follows the circular hole pattern on the flange, including count and step angle.
lockRotation=true on each concentric mate removes the idle spin DOF so the solver reports fully_defined.
"""

import json
import pathlib

from opensolid_client import OpenSolid

BASE = pathlib.Path.cwd()
LOG = str(BASE / "diagnostics.jsonl")
DIAG = BASE / "diagnostics.md"


def log(title, obj):
    txt = obj if isinstance(obj, str) else json.dumps(obj, ensure_ascii=False, indent=1)
    with open(DIAG, "a", encoding="utf-8") as f:
        f.write(f"\n## {title}\n\n```text\n{txt}\n```\n")
    print(f"\n--- {title} ---\n{txt[:1000]}")


def face(cid, topo):
    return {"componentId": cid, "refKind": "face", "topoId": topo}


with OpenSolid(log_path=LOG) as c:
    st = json.loads((BASE / "state.json").read_text(encoding="utf-8"))
    exp = st["expected"]

    new = c.call("workspace", {"action": "new", "docKind": "assembly", "title": "法兰轴套总成"})
    log("新建装配", new)
    asm = new["docId"]
    rev = new["revision"]

    # ---- insert flange (first component auto-fixed at origin) ----
    r = c.call(
        "assembly", {"action": "insert", "docId": asm, "revision": rev, "sourcePath": str(BASE / "主法兰.osd")}
    )
    log("插入 主法兰", r)
    flange = r["createdId"]
    rev = r["revision"]
    ins0 = c.call("assembly", {"action": "inspect", "docId": asm})
    assert any(x["id"] == flange and x["fixed"] and x["pos"] == [0, 0, 0] for x in ins0["components"]), ins0

    def mate(kind, refA, refB, title, **extra):
        global rev
        args = {
            "action": "mate",
            "docId": asm,
            "revision": rev,
            "mateKind": kind,
            "refA": refA,
            "refB": refB,
            **extra,
        }
        m = c.call("assembly", args)
        log(title, m)
        assert isinstance(m, dict) and m.get("createdId"), m
        rev = m["revision"]
        return m["createdId"]

    # ---- bushing: concentric + coincident ----
    r = c.call(
        "assembly",
        {
            "action": "insert",
            "docId": asm,
            "revision": rev,
            "sourcePath": str(BASE / "带肩轴套.osd"),
            "params": {"pos": [0, 0, 0]},
        },
    )
    log("插入 带肩轴套", r)
    bushing = r["createdId"]
    rev = r["revision"]
    mates = {}
    mates["bushing_concentric"] = mate(
        "concentric",
        face(bushing, "f4:side:0:0:0"),
        face(flange, "f10:hole:e9:wall"),
        "配合 轴套-主法兰 同轴心(Ø32/Ø32.2)",
        lockRotation=True,
    )
    mates["bushing_coincident"] = mate(
        "coincident", face(bushing, "f7:cap_bot"), face(flange, "f7:cap_top"), "配合 轴套挡肩底面-凸台顶面 重合"
    )

    # ---- shaft: concentric + coincident ----
    r = c.call(
        "assembly",
        {
            "action": "insert",
            "docId": asm,
            "revision": rev,
            "sourcePath": str(BASE / "阶梯轴.osd"),
            "params": {"pos": [0, 0, 0]},
        },
    )
    log("插入 阶梯轴", r)
    shaft = r["createdId"]
    rev = r["revision"]
    mates["shaft_concentric"] = mate(
        "concentric",
        face(shaft, "f4:side:0:0:0"),
        face(bushing, "f10:hole:e9:wall"),
        "配合 轴颈-轴套内孔 同轴心(Ø20/Ø20.2)",
        lockRotation=True,
    )
    mates["shaft_coincident"] = mate(
        "coincident", face(shaft, "f7:cap_bot"), face(bushing, "f7:cap_top"), "配合 轴头底面-挡肩顶面 重合"
    )

    # ---- seed screw: concentric + coincident ----
    r = c.call(
        "assembly",
        {
            "action": "insert",
            "docId": asm,
            "revision": rev,
            "sourcePath": str(BASE / "安装螺钉.osd"),
            "params": {"pos": [46, 12, 0]},
        },
    )
    log("插入 安装螺钉(种子)", r)
    screw = r["createdId"]
    rev = r["revision"]
    mates["screw_concentric"] = mate(
        "concentric",
        face(screw, "f7:side:0:0:0"),
        face(flange, "f13:hole:e12:wall"),
        "配合 螺钉光杆-种子安装孔 同轴心(Ø8.3/Ø8.5)",
        lockRotation=True,
    )
    mates["screw_coincident"] = mate(
        "coincident", face(screw, "f4:cap_bot"), face(flange, "f4:cap_top"), "配合 螺钉头底面-法兰顶面 重合"
    )

    ins = c.call("assembly", {"action": "inspect", "docId": asm})
    rev = ins["revision"]
    log(
        "装配中间检查（4 个直接实例，6 个配合）",
        {
            "solverStatus": ins["solverStatus"],
            "revision": rev,
            "components": [
                (x["id"], x["name"], x["pos"], x["remainingDof"], x["dofStatus"]) for x in ins["components"]
            ],
            "mates": [(m["id"], m["kind"], m["status"]) for m in ins["mates"]],
        },
    )
    assert ins["solverStatus"] == "fully_defined" and len(ins["components"]) == 4
    assert all(m["status"] == "satisfied" for m in ins["mates"]) and len(ins["mates"]) == 6

    # ---- circular component pattern: 6 screws total incl. seed ----
    pat = c.call(
        "assembly",
        {
            "action": "pattern",
            "docId": asm,
            "revision": rev,
            "pattern": {
                "kind": "pattern_driven",
                "name": "随法兰安装孔阵列",
                "sourceIds": [screw],
                "hostCompId": flange,
                "hostFeatureId": st["holePatternId"],
            },
        },
    )
    log("创建装配圆周阵列（安装螺钉 6x）", pat)
    assert isinstance(pat, dict) and pat.get("createdId"), pat
    patid = pat["createdId"]
    rev = pat["revision"]

    ins = c.call("assembly", {"action": "inspect", "docId": asm})
    rev = ins["revision"]
    comps = ins["components"]
    log(
        "装配最终 inspect",
        {
            "solverStatus": ins["solverStatus"],
            "componentCount": len(comps),
            "patternInstances": ins.get("patternInstances"),
            "mateCount": len(ins["mates"]),
            "components": [
                (
                    x["id"],
                    x["name"],
                    [round(v, 4) for v in x["pos"]],
                    x["remainingDof"],
                    x["dofStatus"],
                    x["partName"],
                )
                for x in comps
            ],
        },
    )
    inst = ins.get("patternInstances", [])
    assert ins["solverStatus"] == "fully_defined" and len(comps) == 4 and len(inst) == 5, (len(comps), inst)
    assert [round(v, 4) for v in comps[0]["pos"]] == [0, 0, 0]
    assert [round(v, 4) for v in comps[2]["pos"]] == [0, 0, 0]
    assert [round(v, 4) for v in comps[3]["pos"]] == [46, 12, 0]
    assert all(m["status"] == "satisfied" for m in ins["mates"])

    # ---- material / description properties (BOM + exact mass use them) ----
    props = [
        (flange, {"material": "45钢", "density": 7850, "color": "#7f8c9a", "description": "带凸台，孔均布"}),
        (bushing, {"material": "ZCuSn10P1", "density": 8800, "color": "#c9a45c", "description": "锡青铜，带挡肩"}),
        (shaft, {"material": "40Cr 调质", "density": 7850, "color": "#9aa7b4", "description": "调质，圆柱轴颈"}),
        (
            screw,
            {"material": "不锈钢304", "density": 7900, "color": "#d7dde2", "description": "光杆简化件，未建螺纹"},
        ),
    ]
    for cid, p in props:
        pr = c.call(
            "assembly", {"action": "properties", "componentId": cid, "docId": asm, "revision": rev, "params": p}
        )
        log(f"设置零件属性 {cid}", pr)
        assert isinstance(pr, dict) and pr["revision"] > rev, pr
        rev = pr["revision"]
    ins = c.call("assembly", {"action": "inspect", "docId": asm})
    rev = ins["revision"]
    log("属性后的组件材料/密度", [(x["id"], x.get("material"), x.get("density")) for x in ins["components"]])

    # ---- exact interference / clearance / mass / rays / BOM ----
    inter = c.call(
        "assembly",
        {
            "action": "interference",
            "docId": asm,
            "revision": rev,
            "params": {"requireExact": True, "includeCoincidence": True},
        },
    )
    log(
        "精确干涉检查（含接触，OCCT）",
        {
            k: inter.get(k)
            for k in [
                "componentCount",
                "examined",
                "hasInterference",
                "interferenceCount",
                "contactCount",
                "violationCount",
                "minDistance",
                "totalVolume",
                "summary",
            ]
        },
    )
    if isinstance(inter, dict):
        if inter.get("revision"):
            rev = inter["revision"]
        log(
            "干涉检查 pairs 摘要",
            [(p["compA"], p["compB"], p["status"], round(p["distance"], 4)) for p in inter.get("pairs", [])],
        )
    assert (
        inter.get("hasInterference") is False
        and inter.get("interferenceCount") == 0
        and inter.get("componentCount") == 9
    )

    clear = c.call(
        "assembly",
        {
            "action": "clearance",
            "docId": asm,
            "revision": rev,
            "params": {"requireExact": True, "minClearance": 0.15},
        },
    )
    log(
        "精确间隙检查（阈值0.15mm）",
        {
            k: clear.get(k)
            for k in [
                "componentCount",
                "examined",
                "threshold",
                "minDistance",
                "contactCount",
                "violationCount",
                "summary",
            ]
        }
        if isinstance(clear, dict)
        else clear,
    )
    if isinstance(clear, dict) and clear.get("pairs"):
        log(
            "间隙检查 pairs 摘要",
            [(p["compA"], p["compB"], p["status"], round(p["distance"], 4)) for p in clear.get("pairs", [])][:20],
        )

    mass = c.call("assembly", {"action": "mass", "docId": asm, "revision": rev, "params": {"requireExact": True}})
    log(
        "精确质量检查（OCCT）",
        {
            k: mass.get(k)
            for k in ["basis", "kernel", "componentCount", "volume", "mass", "centerOfMass", "summary"]
        }
        if isinstance(mass, dict)
        else mass,
    )
    expected_vol = exp["flange"] + exp["bushing"] + exp["shaft"] + 6 * exp["screw"]
    expected_mass = (
        exp["flange"] * 7850 + exp["bushing"] * 8800 + exp["shaft"] * 7850 + 6 * exp["screw"] * 7900
    ) / 1e9
    assert abs(mass["volume"] - expected_vol) < 0.05, (mass["volume"], expected_vol)
    actual_mass = mass["mass"]
    log(
        "装配理论体积与质量",
        {"expectedVolume": expected_vol, "expectedMass": expected_mass, "actualMass": actual_mass},
    )
    used_custom_density = (
        abs(actual_mass - expected_mass) < 1e-4 and abs(actual_mass - expected_vol * 7850e-9) > 1e-5
    )

    # ray probes across the three designed radial clearances (diametral 0.2 => gap 0.1 each side)
    ray1 = c.call(
        "inspect", {"what": "ray", "docId": asm, "origin": [16.05, 20, 0], "direction": [1, 0, 0], "layers": 2}
    )
    ray2 = c.call(
        "inspect", {"what": "ray", "docId": asm, "origin": [10.05, 25, 0], "direction": [1, 0, 0], "layers": 2}
    )
    ray3 = c.call(
        "inspect", {"what": "ray", "docId": asm, "origin": [46, 4, 4.2], "direction": [0, 0, -1], "layers": 2}
    )
    log(
        "间隙射线探针（轴套/法兰孔、轴/轴套孔、螺钉/安装孔）",
        [
            {
                "hit": r.get("hit"),
                "behind": (r.get("behind") or [None])[0] if r.get("behind") else None,
                "materialDistance": r.get("materialDistance"),
            }
            for r in (ray1, ray2, ray3)
        ],
    )
    # from x=16.05 (bushing gap centre) towards +X first material is flange bore wall at 16.1 => distance 0.05
    assert all(r["basis"] == "mesh" for r in (ray1, ray2, ray3))
    assert ray3["materialDistance"][0][1] < ray3["materialDistance"][1][0], ray3

    # probe stack heights: top of shaft 48, top of shoulder 40, top of boss 36, top of flange 12
    top_rays = []
    for x, z in [(0, 0), (15, 0), (25, 0), (55, 0)]:
        rr = c.call(
            "inspect", {"what": "ray", "docId": asm, "origin": [x, 60, z], "direction": [0, -1, 0], "layers": 4}
        )
        top_rays.append(
            {"x": x, "materialDistance": rr.get("materialDistance"), "totalThickness": rr.get("totalThickness")}
        )
    log("轴向射线（顶面 Y 坐标依次为 48、40、36、12 mm）", top_rays)

    bom = c.call("assembly", {"action": "generate_bom", "docId": asm, "revision": rev, "requireExact": True})
    assert bom.get("massBasis") == "occt" and abs(bom["totalMassKg"] - mass["mass"]) < 1e-9, bom
    log("装配 BOM（generate_bom）", bom)
    assert isinstance(bom, dict) and bom.get("totalQuantity") == 9 and bom.get("rowCount") == 4, bom
    qty = {row["partName"].split(" [")[0]: row["quantity"] for row in bom["rows"]}
    log("BOM 数量汇总", qty)
    assert qty == {"主法兰": 1, "带肩轴套": 1, "阶梯轴": 1, "安装螺钉": 6}, qty

    save = c.call(
        "workspace",
        {
            "action": "save",
            "docId": asm,
            "ifRevision": rev,
            "path": str(BASE / "法兰轴套总成.osa"),
            "params": {"relativeSources": True},
        },
    )
    log("保存装配", save)
    assert save["docId"] == asm and save["revision"] > rev
    step = c.call(
        "export",
        {
            "format": "step-exact",
            "path": str(BASE / "法兰轴套总成.step"),
            "docId": asm,
            "ifRevision": save["revision"],
        },
    )
    log(
        "装配 STEP 导出",
        step
        if not isinstance(step, dict)
        else {k: step.get(k) for k in ["path", "bytes", "format", "exact", "message"]},
    )
    assert isinstance(step, dict) and step.get("bytes", 0) > 1000, step

    st.update(
        {
            "assemblyDoc": asm,
            "comps": {"flange": flange, "bushing": bushing, "shaft": shaft, "screw": screw},
            "patternId": patid,
            "mates": mates,
            "stepBytes": step.get("bytes"),
            "stage2": {
                "totalVolume": mass["volume"],
                "expectedVolume": expected_vol,
                "mass": actual_mass,
                "expectedMass": expected_mass,
                "customDensity": used_custom_density,
                "contacts": inter.get("contactCount"),
                "interferenceCount": inter.get("interferenceCount"),
                "bomQty": qty,
                "patternInstances": inst,
            },
        }
    )
    (BASE / "state.json").write_text(json.dumps(st, ensure_ascii=False, indent=1), encoding="utf-8")
    print("\nSTAGE2 OK")
