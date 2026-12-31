"""Run by TestPythonMCPInteractions against its isolated Go workspace."""

import math
import os
import sys
import tempfile
from pathlib import Path

from opensolid import OpenSolidClient, RevisionConflictError

ops = [
    {"type": "primitive", "params": {"kind": "box", "width": 40, "height": 30, "depth": 8}},
    {"type": "feature", "params": {"kind": "hole", "attach": "top", "diameter": 8, "through": True}},
]

with OpenSolidClient(sys.argv[1]) as client:
    assert len(client.list_tools()) == 7
    start = client.inspect()
    trial = client.build_part(ops, strict=True, dry_run=True, inspect={"what": "views", "mapWidth": 0})
    assert trial.dry_run and trial.ok and trial.check["valid"] and trial.commit_guard
    assert [v["view"] for v in trial.inspection["views"]] == ["front", "top", "right"]
    assert (client.doc_id, client.revision) == (start["docId"], start["revision"])
    built = client.build_part(ops, strict=True, **trial.commit_guard)
    assert built.ok and built.summary.body_count == 1 and built.revision == client.revision

    top = client.select("face", geometry="plane", normal=(0, 1, 0), mode="one")
    rim = client.select("edge", geometry="circle", radius=4, adjacent_to=[top["topoId"]],
                        mode="one", doc_id=top["docId"], if_revision=top["revision"])
    assert rim["total"] == 1 and rim["topoId"] == rim["matches"][0]["topoId"]
    cut = client.inspect("section_view", view="top", offset=4, at=[0], map_width=0)["views"][0]
    assert cut["loopCount"] == 2 and len(cut["rows"][0]["materialU"]) == 2
    picked = client.inspect("pick", view="top", probes=[(0, 0), (10, 0)], layers=2)["views"][0]["probes"]
    assert picked[0]["hit"] is None and picked[1]["totalThickness"] == 8
    assert picked[0]["behind"] == []
    assert picked[1]["behind"][0]["depth"] == 0
    assert picked[1]["behind"][0]["normal"] == [0, -1, 0]
    ray = client.inspect("ray", origin=(10, 20, 0), direction=(0, -2, 0))
    assert ray["hit"]["distance"] == 12 and ray["moreHits"]
    second = client.inspect(**ray["nextInspect"][0])
    assert second["hit"]["primitiveParams"] == picked[1]["hit"]["primitiveParams"]
    assert second["materialDistance"] == [[12, 20]]
    assert second["behind"][0]["distance"] == 20 and second["totalThickness"] == 8
    drilled = client.inspect("holes")
    assert drilled["total"] == 1 and not drilled.get("reviewIndices")
    site = drilled["holes"][0]
    assert site["sourceWall"] and site["axisCheck"] == "clear" and site["remainingThickness"] == 0
    client.create_primitive("cylinder", radius=2, depth=3, **picked[1]["hit"]["primitiveParams"])
    v = client.inspect("views", view="top", probes=[(10, 0)], map_width=0)["views"][0]
    assert v["probes"][0]["totalThickness"] == 11
    page = client.inspect("features", start=0, limit=1)
    assert len(client.inspect(**page["nextInspect"][0])["features"]) == 1

    client.sketch("begin", plane="left")
    client.sketch("add_entities", entities=[{
        "kind": "line", "pts": [{"x": 0, "y": 0}, {"x": 6, "y": -6}],
        "anchors": [{"kind": "fixed", "point": 0}],
    }])
    rev = client.revision
    first = client.inspect("sketches", kind="points", id="$1", limit=1)
    endpoint = client.inspect(**first["nextInspect"][0])["sketches"][0]["points"][0]
    assert endpoint["pointIndex"] == 1 and endpoint["point"] == [6, -6]
    info = client.sketch("select_chain", entity_id=endpoint["entityId"])
    assert info["entityIds"] == [endpoint["entityId"]] and not info["closed"]
    move = client.sketch("move", entity_id=endpoint["entityId"], point_index=endpoint["pointIndex"],
                         point=(4, 5), preview=True)
    assert move["solvedPoint"] == [4, 5] and client.revision == rev
    client.sketch("move", entity_id="$1", point_index=1, point=(4, 5))
    assert client.revision == rev + 1

    client.workspace("new", doc_kind="part")
    net = {"degreeU": 1, "degreeV": 1,
           "points": [[[0, 0, 0], [8, 0, 0]], [[0, 6, 0], [8, 6, 4]]]}
    sheet = client.create_feature("surfaceNurbs", net=net)
    assert sheet.surface_count == 1 and sheet.body_count == 0 and sheet.created_id
    pick = client.inspect("surfaces", id=sheet.created_id, uv=(0, 0), patch=0)
    assert abs(pick["evaluation"]["gaussianCurvature"] + 1/144) < 1e-12
    client.manage_feature("update", feature_id=sheet.created_id,
                          params={"insertKnot": {"axis": "U", "knot": .5}})
    middle = client.inspect("surfaces", id=sheet.created_id, pole=(1, 1))
    assert middle["pole"]["point"] == [4, 6, 2]
    client.manage_feature("update", feature_id=sheet.created_id,
                          params={"pole": {"u": 1, "v": 1, "point": [4, 6, 8]}})
    point = client.inspect("surfaces", uv=(.5, 1))["evaluation"]["point"]
    assert point == {"x": 4, "y": 6, "z": 8}, point


    client.workspace("new", doc_kind="part")
    surface = client.create_feature("surfaceBoundary", network={"points": net["points"]})
    assert surface.surface_count == 1 and surface.created_id
    corner = client.inspect("surfaces", id=surface.created_id, through_point=(1, 1))
    assert corner["throughPoint"]["point"] == [8, 6, 4]
    client.manage_feature("update", feature_id=surface.created_id,
                          params={"throughPoint": {"u": 1, "v": 1, "point": [8, 6, 8]}})
    mid = client.inspect("surfaces", uv=(.5, .5))["evaluation"]["point"]
    assert all(abs(mid[k] - expected) < 1e-12 for k, expected in zip("xyz", (4, 3, 2))), mid

    other = client.create_feature("surfaceNurbs", net={
        "degreeU": 1, "degreeV": 1,
        "points": [[[16, 0, 1], [24, 0, 1]], [[16, 6, 8], [24, 6, 8]]],
    })
    assert other.created_id
    bridge = client.create_feature("surfaceBlend", surface_ids=[surface.created_id, other.created_id],
                                   blend_ends=[{"side": "u1", "continuity": "G2"},
                                               {"side": "u0", "continuity": "G1", "gain": 1.2}])
    assert bridge.surface_count == 3 and bridge.created_id
    report = client.inspect("surfaces", id=bridge.created_id)["surfaces"][0]["seams"]
    assert len(report) == 2 and report[0]["maxCurvatureJump"] < 1e-8, report
    assert all(q["maxGap"] < 1e-8 and q["maxNormalAngleDeg"] < 1e-6 for q in report), report
    sewn = client.create_feature("surfaceKnit", surface_ids=[surface.created_id, bridge.created_id, other.created_id])
    assert sewn.surface_count == 1

    skin = client.create_feature("surfaceLoft", loft_continuity="natural", profiles=[
        {"plane": "front", "offset": z, "profile": {"kind": "circle", "radius": r}}
        for z, r in [(0, 6), (7, 10), (28, 7)]
    ])
    assert skin.surface_count == 2 and skin.created_id
    end = client.inspect("surfaces", id=skin.created_id, boundary={"side": "v1", "t": .25})
    assert end["surfaces"][0]["blendSides"] == ["v0", "v1"], end
    point = end["boundary"]["point"]
    assert end["boundary"]["closed"] and abs(point["z"] - 28) < 1e-10 and abs(point["y"] - 7) < 1e-10, end
    shifted = client.inspect("surfaces", id=skin.created_id,
                             boundary={"side": "v1", "t": .875, "reverse": True, "seam": .125})
    edge = shifted["boundary"]
    assert edge["circular"] and abs(edge["sourceT"] - .25) < 1e-12 and edge["seam"] == .125, edge
    assert abs(edge["point"]["y"] - 7) < 1e-10 and edge["tangent"]["x"] > .99999, edge
    probe = client.inspect("surfaces", id=skin.created_id, patch=4, uv=(.35, 0))
    assert probe["patchCount"] == 8
    p = probe["evaluation"]["point"]
    assert abs(math.hypot(p["x"], p["y"]) - 10) < 1e-9 and abs(p["z"] - 7) < 1e-9, p

    if os.environ.get("OPEN_SOLID_OCCT_WORKER"):
        client.workspace("new", doc_kind="part")
        base = client.create_feature("surfaceNurbs", net={
            "degreeU": 2, "degreeV": 1,
            "points": [[[8, 0, z], [8, 8, z, math.sqrt(.5)], [0, 8, z]] for z in (0, 12)],
        })
        assert base.created_id
        wall = client.create_feature("thicken", source_feature=base.created_id, thickness=1,
                                     midplane=True, require_exact=True)
        diagnostic = client.inspect("surfaces", id=wall.created_id, uv=(.5, .25))
        assert abs(diagnostic["normalWall"]["integralVolume"] - 48*math.pi) < 1e-7
        assert diagnostic["stage"] == "beforeBoolean" and diagnostic["count"] == 0
        for key, radius in (("start", 7.5), ("end", 8.5)):
            point = diagnostic["wallPoints"][key]
            assert abs(point["z"] - 3) < 1e-9 and abs(math.hypot(point["x"], point["y"]) - radius) < 1e-9

        client.workspace("new", doc_kind="part")
        client.create_primitive("box", min=[-20, -20, 0], max=[20, 20, 30])
        client.create_feature("moveCopyBody", body_indices=[0], copy=True, count=2,
                              delta=[10, 0, 0], require_exact=True)
        cut = client.create_feature("combine", body_indices=(1, 0), combine_op="subtract", require_exact=True)
        selected = client.inspect("exact", body_indices=[0], doc_id=cut.doc_id, if_revision=cut.revision)
        assert selected["bodyIndices"] == [0] and abs(selected["model"]["volume"] - 12000) < 1e-5
        assert abs(selected["massProperties"]["centerOfMass"]["x"] - 25) < 1e-6
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "selection.step"
            client.export("step-exact", path, body_index=1, doc_id=cut.doc_id, if_revision=cut.revision)
            assert path.stat().st_size > 500
        assert client.inspect()["revision"] == cut.revision

    if os.environ.get("OPEN_SOLID_E2E_SLDPRT") == "1":
        path = Path("../../desktop/node_modules/sldprt/samples/sw2022/C04_cube_hole_5mm.SLDPRT").resolve()
        source = client.workspace("open", path=path, sketch_mode="auto")
        part = client.workspace("open", path=path, sketch_mode="rebuild")
        assert source["docId"] != part["docId"] and part["requireExact"]
        features = client.inspect(**part["inspectFeatures"])["features"]
        sketches = client.inspect(**part["inspectSketches"])["sketches"]
        assert len(features) == len(sketches) == 2
        assert features[1]["reconstructedFrom"]["rule"] == "through"
        assert sketches[1]["featureId"] == features[1]["id"] and not sketches[1]["detached"]
        check = client.inspect("compare", doc_id=part["docId"], if_revision=part["revision"],
                               reference_doc_id=source["docId"], reference_revision=source["revision"])
        assert check["comparison"]["match"]

        # This public cube does not store a driving diameter. Add a native
        # dimension, then change it after closing the sketch.
        source_sketch = sketches[1]["id"]
        client.sketch("edit", sketch_id=source_sketch)
        client.sketch("add_dimension", dimension={"kind": "diameter", "refs": ["$1"], "value": 5})
        client.sketch("finish")
        dims = client.inspect("sketches", kind="dimensions", sketch_id=source_sketch)["sketches"][0]
        edit = [{"type": "sketch", "params": {"action": "update_dimension", "sketchId": source_sketch,
                                               "dimensionId": dims["dimensions"][0]["id"], "value": 6}}]
        exact = client.build_part(edit, dry_run=True, require_exact=True, inspect={"what": "exact"})
        assert abs(exact.exact_model["volume"] - (1000 - 90 * math.pi)) < 1e-6, exact
        test = client.build_part(edit, dry_run=True, require_exact=True, inspect={"what": "compare", "params": {
            "referenceDocId": source["docId"], "referenceRevision": source["revision"]}})
        removed = math.pi * (3**2 - 2.5**2) * 10
        assert test.comparison["extra"]["solids"] == 0 and abs(test.comparison["missing"]["volume"] - removed) < 1e-6
        assert test.commit_guard["referenceGuard"] == {"docId": source["docId"], "ifRevision": source["revision"]}
        assert client.doc_id == part["docId"] and client.revision == test.commit_guard["ifRevision"]
        updated = client.build_part(edit, require_exact=True, **test.commit_guard)
        assert abs(updated.summary.raw["deltaVolume"] + removed) < .001, updated
        client.workspace("undo", doc_id=part["docId"], if_revision=updated.revision)
        direct = client.sketch("update_dimension", sketch_id=source_sketch,
                               dimension_id=dims["dimensions"][0]["id"], value=6)
        assert abs(direct["deltaVolume"] + removed) < .001, direct

# A full-profile session on the same isolated server exercises the two tools
# outside the text-only modeling subset.
with OpenSolidClient(sys.argv[1].partition("?")[0], timeout=130) as client:
    client.workspace("new", doc_kind="part")
    client.ref_geom("point", kind="xyz", origin=[0, 0, 10])
    client.ref_geom("add_plane", base="Front", point_ids=["$pt"], offset=2)
    block = client.create_feature("extrude", plane="Front", target_datum_id="$rp",
                                  profile={"kind": "rect", "width": 8, "height": 5})
    assert abs(client.inspect("mass")["volume"] - 480) < 1e-5
    client.ref_geom("edit_plane", id="$rp", base="Front", point_ids=["$pt"], offset=4)
    assert abs(client.inspect("mass")["volume"] - 560) < 1e-5
    edge = next(e for e in client.inspect("edges")["edges"] if abs(e["length"] - 14) < 1e-6)
    client.ref_geom("point", kind="edge", edge_topo_id=edge["topoId"], distance=3, from_end=True)
    item = next(v for v in client.inspect("references")["references"] if v.get("edgeTopoId") == edge["topoId"])
    assert item["distance"] == 3 and item["startVertexId"] == edge["endVertexId"], item
    assert item["afterId"] == block.created_id and abs(abs(item["origin"][2] - edge["end"][2]) - 3) < 1e-6, item
    client.ref_geom("add_axis", kind="pointPair", point_ids=["$pt1", "$pt2"])
    refs = client.inspect("references")["references"]
    linked = next(v for v in refs if v.get("method") == "pointPair")
    assert linked["origin"] == [0, 0, 10] and len(linked["pointIds"]) == 2, linked
    client.ref_geom("edit_axis", id="$ra", kind="pointNormal", point_ids=["$pt1"], plane1="$rp", flip=True)
    normal = client.inspect("references", id=linked["id"])["references"][0]
    assert normal["id"] == linked["id"] and normal["dir"] == [0, 0, -1] and normal["flip"], normal
    assert normal["pointIds"] == linked["pointIds"][:1] and normal["plane1"] != "$rp", normal
    client.ref_geom("edit_axis", id="$ra", kind="twoPlane", plane1="Front", plane2="Top")
    crossing = client.inspect("references", id=linked["id"])["references"][0]
    assert crossing["plane2"] == "Top" and "pointIds" not in crossing and abs(crossing["dir"][0]) == 1, crossing
    vertices = [edge["startVertexId"], edge["endVertexId"]]
    client.ref_geom("add_axis", kind="vertexPair", vertex_ids=vertices, flip=True)
    vertical = next(v for v in client.inspect("references")["references"] if v.get("vertexIds"))
    assert vertical["method"] == "pointPair" and vertical["vertexIds"] == vertices, vertical
    assert vertical["flip"] and len(vertical["pointIds"]) == 2, vertical
    client.workspace("undo")
    assert all(v["id"] not in [vertical["id"], *vertical["pointIds"]]
               for v in client.inspect("references")["references"])
    client.workspace("new", doc_kind="part")
    client.create_primitive("box", width=10, height=20, depth=30)
    client.ref_geom("set_material", material_id="aluminum_bronze")
    assert abs(client.inspect("mass")["density"] - 7400) < 1e-6
    client.ref_geom("set_material", material_id="aluminum_1060", body_id="body1")
    assert abs(client.inspect("mass")["density"] - 2700) < 1e-6
    client.ref_geom("clear_material", body_id="body1")
    assert abs(client.inspect("mass")["density"] - 7400) < 1e-6
    if os.environ.get("OPEN_SOLID_OCCT_WORKER"):
        path = Path("../../desktop/testdata/r5/flanged-slide.osa").resolve()
        client.workspace("open", path=path)
        doc, rev = client.doc_id, client.revision
        scan = client.assembly("linear_travel", component_id="c3", against_id="c2", direction=(0, 0, 1),
                               min_offset=-100, max_offset=100, intervals=4, doc_id=doc, revision=rev)
        assert scan["sampled"] and abs(scan["ranges"][0]["span"] - 160) < 0.002, scan
        assert (client.doc_id, client.revision) == (doc, rev)


# Both clients read the same part. A stale depth edit must not replace
# the first client's newer parameters or take an undo slot.
with OpenSolidClient(sys.argv[1]) as left, OpenSolidClient(sys.argv[1]) as right:
    left.workspace("new", doc_kind="part")
    box = left.create_primitive("box", width=20, height=10, depth=3)
    right.inspect()
    initial = right.revision
    left.manage_feature("update", feature_id=box.created_id, params={"depth": 5})
    try:
        right.manage_feature("update", feature_id=box.created_id, params={"depth": 4})
    except RevisionConflictError as exc:
        assert exc.expected_revision == initial and exc.actual_revision == left.revision
    else:
        raise AssertionError("A stale client overwrote the current depth")
    assert right.inspect()["revision"] == left.revision
    assert right.manage_feature("get", feature_id=box.created_id)["params"]["depth"] == 5
    right.workspace("undo")
    assert right.manage_feature("get", feature_id=box.created_id)["params"]["depth"] == 3

# A preview is a read. The same change can be committed with its guard.
with OpenSolidClient(sys.argv[1]) as left, OpenSolidClient(sys.argv[1]) as right:
    left.workspace("new", doc_kind="part")
    left.create_primitive("box", width=20, height=10, depth=3)
    live = left.inspect("design")
    change = {"action": "create", "name": "Tall", "variables": {"h": "1cm"},
              "parameters": {"$last.depth": "h+2"}}
    exact = bool(os.environ.get("OPEN_SOLID_OCCT_WORKER"))
    trial = left.preview_configuration(change, doc_id=live["docId"], if_revision=live["revision"],
                                       id="$last", limit=1, require_exact=exact)
    assert trial["configurationCount"] == 2 and trial["nextStart"] == 1, trial
    assert abs(trial["volume"] - 2400) < 1e-6 and abs(trial["deltaVolume"] - 1800) < 1e-6
    assert not exact or trial["exact"] and trial["deltaExact"]
    assert left.inspect("design") == live
    right.inspect()
    edit = left.configure(change, doc_id=trial["docId"], if_revision=trial["revision"], require_exact=exact)
    assert edit["volume"] == 2400 and edit["revision"] == live["revision"]+1
    try:
        right.configure({"action": "set", "parameters": {"$last.depth": "7"}})
    except RevisionConflictError as exc:
        assert exc.actual_revision == edit["revision"]
    else:
        raise AssertionError("A stale configuration changed the part")
    left.workspace("undo")
    assert left.inspect("design")["activeId"] == live["activeId"]
