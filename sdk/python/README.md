# openSolid Python SDK

Zero-dependency Python SDK (standard library only) for **openSolid** parametric 3D CAD:

- `OpenSolidClient`: connects to openSolid Desktop's local MCP Streamable HTTP server (`http://127.0.0.1:1206/mcp`), handles `initialize` / `Mcp-Session-Id` / `tools/list` / `tools/call` / `resources/read`, tracks `docId` and `revision` with automatic `ifRevision` optimistic concurrency, and provides typed wrappers for all 11 openSolid MCP tools.
- `OpenSolidCLI`: subprocess wrapper around the headless `opensolid-cli` binary for CI/CD automation (`build`, `inspect`, `export`, `check`, `drawing`, `commands`, `batch_variants`).

## Installation

Add `sdk/python` to `PYTHONPATH` or install in editable mode:

```bash
pip install -e sdk/python
```

Requires Python 3.10+ with **no external runtime dependencies**.

## Quick Start: MCP Client (`OpenSolidClient`)

Start openSolid Desktop (which exposes `http://127.0.0.1:1206/mcp`), then run:

```python
from opensolid import OpenSolidClient, RevisionConflictError

with OpenSolidClient() as cad:
    cad.workspace("new", doc_kind="part", title="Flange")

    base = cad.create_primitive(
        "box", plane="front", width=100, height=80, depth=12
    )
    print("Revision:", cad.revision, "Volume:", base.volume)

    # Subsequent in-document mutations automatically include ifRevision=<current>
    cad.create_feature(
        "hole",
        plane="front",
        offset=12,
        standard="ISO",
        size="M6",
        holeType="counterbore",
        through=True,
        points=[[-35, -25], [35, -25], [35, 25], [-35, 25]],
    )
    cad.create_feature("chamfer", distance=1.5, edge_filter="top")

    # Inspect & export
    mass = cad.inspect("mass")
    snap = cad.snapshot(view="iso", doc_id=cad.doc_id, if_revision=cad.revision)
    snap.save("flange-iso.jpg")
    cad.export("step-exact", "flange.step")
```

### Optimistic Concurrency (`ifRevision`)

`snapshot()` accepts optional `doc_id` and `if_revision` guards. Pass both to capture the exact revision you measured. A conflicting edit or tab switch raises `RevisionConflictError`. An unguarded call captures the active document.

`OpenSolidClient` automatically records `docId` and `revision` from every tool response and attaches `ifRevision` to subsequent in-document mutations when tracking is enabled. It also sends the active `docId` for `manage_feature`, `ref_geom`, `workspace("configure")`, and in-place `build_part`, and both `docId` and `revision` for `assembly` and `drawing` mutations. If the document was modified externally, the client raises `RevisionConflictError`. You can also pass `if_revision=...` explicitly or `if_revision=None` to skip for a single call.

For a small preview of another open tab, read its `id` and `revision` from `client.workspace("status")["tabs"]`, then call `client.workspace("thumbnail", doc_id=tab["id"], if_revision=tab["revision"])`. Check `available` before using the base64 PNG in `image.data`. A preview returns `tabId` and `tabRevision` and leaves the client's active edit guards unchanged. Text-only profiles omit this action.

## Numeric views and isolated previews

For a text-only session, use `?profile=text` to list seven tools. This example previews a plate and checks the material thickness before creating the new part. The server reports millimetres. The thickness and section data come from the display tessellation.

```python
from opensolid import OpenSolidClient

ops = [
    {"type": "primitive", "params": {"kind": "box", "width": 40, "height": 30, "depth": 8}},
    {"type": "feature", "params": {"kind": "hole", "attach": "top", "diameter": 8, "through": True}},
]
with OpenSolidClient("http://127.0.0.1:1206/mcp?profile=text") as client:
    trial = client.build_part(ops, new_part=True, strict=True, dry_run=True, inspect={
        "what": "views", "view": "top", "mapWidth": 0, "probes": [[0, 0], [10, 0]],
    })
    if not (trial.ok and trial.check.get("valid") and trial.inspection and trial.commit_guard):
        raise ValueError(trial.raw)
    probes = trial.inspection["views"][0]["probes"]
    if [p.get("totalThickness") for p in probes] != [0, 8]:
        raise ValueError(probes)
    client.build_part(ops, new_part=True, strict=True, **trial.commit_guard)
    section = client.inspect("section_view", view="top", offset=4, at=[0], map_width=0)
    print(section["views"][0]["sectionArea"])
    for args in client.inspect()["nextInspect"]:
        print(client.inspect(**args))
```

A preview leaves the client's active document and revision unchanged. Re-read the summary after a revision conflict. `inspect("pick", view="top", probes=[(10, 0)])` returns an optional `hit` with `primitiveParams` for a planar part face. See [the integration test](tests/live_text_client.py) for placement, paging and `sketch("move", preview=True)`. To run it in an isolated temporary workspace, use `OPEN_SOLID_E2E_SDK=1 go test -count=1 -run '^TestPythonMCPInteractions$' .` from `desktop/`.

### Check a configuration before applying it

SDK 0.5.0 adds `preview_configuration` and `configure`. Use openSolid Desktop 3.7 or later for previews and strict commits. Version 3.6 accepts `requireExact` on configuration changes without enforcing it. Before sending a strict change, the SDK checks the running server's version and raises `ToolError` if support cannot be confirmed. Ordinary configuration edits remain available on older versions.

For `import_csv`, `require_exact=True` checks every row, including inactive configurations. A row without a verified OCCT result rejects the table. The reported volume describes the new active configuration.

Desktop 3.7 can evaluate a proposed configuration without changing the part or its undo history. This example uses the [crescent and gauge](../../desktop/testdata/advanced/crescent-stop.osd) in its initial configuration. Open the part in the desktop app first. Volumes are in mm³. A positive delta means that the new part takes up more volume.

```python
from opensolid import OpenSolidClient

change = {"action": "set", "parameters": {
    "f12.radiusA": "11", "f12.radiusB": "9.5", "f12.centerDistance": "13.2",
}}
with OpenSolidClient() as client:
    design = client.inspect("design", id="f12")
    trial = client.preview_configuration(
        change, id="f12", require_exact=True,
        doc_id=design["docId"], if_revision=design["revision"],
    )
    print(trial["volume"], trial["deltaVolume"])  # about 1708.183 and +404.788
    if trial["bodyCount"] == 2 and trial["deltaExact"] and 404 < trial["deltaVolume"] < 405:
        client.configure(change, require_exact=True,
                         doc_id=trial["docId"], if_revision=trial["revision"])
```

Use the same change and the original guards on later preview pages. Pass `nextStart` as `start`. The `id` filter limits the returned dimensions. The entire proposed configuration still takes part in the rebuild. `require_exact=True` requires an OCCT result for this call. Check `deltaExact` to confirm that the original volume was also verified. If another client edits or switches the part between calls, read the active table again and repeat the preview.

### Headless HTTP and filtered sketch queries

The SDK connects over HTTP. To use it without an open window, launch the desktop executable with `--mcp-http`. Add `--gb-views` for the left side and first-angle projection. This starts a fresh independent workspace. Save any documents you want to keep before stopping the process. For clients supporting the standard input/output transport, see [the separate stdio instructions](../../desktop/MCP.md#启动独立建模进程).

Run the following with the plate from the example above. `layers` includes the front hit. Rear faces are listed in `behind`. Section and pick data are expressed in world coordinates and millimetres. The sketch edit uses local coordinates in its support plane.

```python
with OpenSolidClient("http://127.0.0.1:1206/mcp?profile=text") as client:
    view = client.inspect("pick", view="top", probes=[(10, 0)], layers=2)["views"][0]
    probe = view["probes"][0]
    print(probe["hit"]["depth"], probe["behind"][0]["depth"])
    ray = client.inspect("ray", origin=(10, 20, 0), direction=(0, -1, 0), layers=2)
    print(ray["materialDistance"])  # [[12, 20]] in mm from the ray origin
    site = client.inspect("holes")["holes"][0]
    print(site["axisCheck"], site["sourceWall"])  # clear, True
    client.sketch("begin", plane="left")
    client.sketch("add_entities", entities=[
        {"kind": "line", "pts": [{"x": 0, "y": 0}, {"x": 6, "y": -6}]}
    ])
    points = client.inspect("sketches", kind="points", id="$1")["sketches"][0]["points"]
    target = points[1]
    print(client.sketch("select_chain", entity_id=target["entityId"]))
    print(client.sketch("move", entity_id=target["entityId"],
                        point_index=target["pointIndex"], point=(4, 5), preview=True))
    client.sketch("cancel")
```

### Find a hole rim by geometry

On a plate with one 8 mm through hole and a top face normal to +Y, query the face and restrict the edge to its boundary. Use the returned revision for the next call. With `mode="one"`, missing, ambiguous and unstable matches raise `ToolError`. Omit the mode to page through candidates. Area and directional extrema use preview topology.

```python
top = client.select("face", geometry="plane", normal=(0, 1, 0), mode="one")
rim = client.select("edge", geometry="circle", radius=4, adjacent_to=[top["topoId"]],
                    mode="one", doc_id=top["docId"], if_revision=top["revision"])
print(rim["topoId"])
```

### Inspect and open saved SOLIDWORKS files offline

Use `report_only=True` to inspect saved part configurations, assembly references or drawing sheets without opening a tab. The assembly report checks whether a candidate file exists. OCCT validates its geometry during import.

```python
from pathlib import Path

root = Path("/models")
report = client.workspace("open", path=root / "plate.SLDPRT", report_only=True)
cfg = next(c for c in report["configurations"] if c["partition"])
part = client.workspace("open", path=root / "plate.SLDPRT", configuration_id=cfg["id"])

assembly_path = root / "Machine.SLDASM"
options = dict(path=assembly_path, search_roots=[root / "parts"])
plan = client.workspace("open", **options, report_only=True, only_issues=True)
if not plan["missing"] and not plan["unsupported"]:
    assembly = client.workspace("open", **options, configuration_id=plan["configurationId"])
    client.workspace("save", path=root / "Machine.osa")

sheets = client.workspace("open", path=root / "layout.SLDDRW", report_only=True)
if sheets["cachedSheets"]:
    client.workspace("open", path=root / "layout.SLDDRW")
    client.workspace("save", path=root / "layout.osdrw")
```

Imported assemblies contain fixed placements. Use `allow_partial=True` only when you want unresolved occurrences suppressed. Check `assembly["import"]` for missing files and unsupported instances. Drawing previews retain cached pixels and source labels without live links. Do not measure distances on the preview.

Pass `recover_mates=True` on a full assembly open to recover verified top-level mates. Compare `assembly["recoveredMateCount"]` with `assembly["import"]["mateRecords"]`. The import fails if no mate can be verified. Layout 17000 currently supports concentric mates only. Placements remain fixed until you explicitly float an instance.

### Associative planes

Start with a new part and create a plane through a point. Replace its definition to move it 2 mm above the point. The plane keeps its ID, and dependent sketches and features rebuild together.

```python
client.workspace("new")
client.ref_geom("point", kind="xyz", origin=[0, 0, 12])
client.ref_geom("add_plane", base="Front", point_ids=["$pt"])
client.ref_geom("edit_plane", id="$rp", base="Front", point_ids=["$pt"], params={"offset": 2})
client.create_feature("extrude", plane="Front", target_datum_id="$rp",
                      profile={"kind": "rect", "width": 8, "height": 5})
edge = next(e for e in client.inspect("edges")["edges"] if abs(e["length"] - 14) < 1e-6)
client.ref_geom("point", kind="edge", edge_topo_id=edge["topoId"], distance=3, from_end=True)
```

The last point stays 3 mm from its named endpoint. Use either `fraction=0.25` for a quarter of the curve length or `distance=3` for a fixed distance in mm. A distance must be strictly inside the edge.

Use `kind="threePoint"` and three different point IDs for a plane controlled by three positions. Use `kind="midplane"` with `base` and `second_id` for the plane halfway between parallel supports. Read actual IDs with `client.inspect("references")` before editing older planes.

### Associative reference axes

In the part above, the first point is the origin of the axis. The direction runs from the first point to the second. Replacing the definition preserves the axis ID and updates dependent circular patterns.

```python
client.ref_geom("add_axis", kind="pointPair", point_ids=["$pt1", "$pt2"])
client.ref_geom("edit_axis", id="$ra", kind="pointNormal",
                point_ids=["$pt1"], plane1="$rp", flip=True)
axis = next(row for row in client.inspect("references")["references"]
            if row.get("method") == "pointNormal")
print(axis["id"], axis["origin"], axis["dir"])
```

To track two named corners directly, use `vertexPair`. The order determines the origin and direction. The axis and its two hidden, editable points are one undo step. The two IDs below can also come from different edges.

```python
ends = [edge["startVertexId"], edge["endVertexId"]]
client.ref_geom("add_axis", kind="vertexPair", vertex_ids=ends)
```

Use `kind="twoPlane", plane1="Front", plane2="Top"` for the intersection of two nonparallel planes. Supply the complete definition on each edit. Use the returned IDs when working in a document that already has other references.

### Materials and sampled linear travel

Use the full MCP profile for `ref_geom` and `assembly`. A verified SOLIDWORKS density appears in `cfg["materialDensity"]` in kg/m³. `client.inspect("materials")` reports `sourceDensity` while it is active. A body assignment overrides just that body. Setting or clearing the part material replaces the source density.

```python
client.ref_geom("set_material", material_id="clear_glass", body_id="body1")
client.ref_geom("clear_material", body_id="body1")
```

Run this example from the repository root. The [flanged slide](../../desktop/testdata/r5/flanged-slide.osa) has physical stops at offsets of −80 and 80 mm. The command samples the two solids along a world direction and leaves the document unchanged. Allow up to two minutes for a large scan.

```python
from pathlib import Path
from opensolid import OpenSolidClient

with OpenSolidClient(timeout=130) as client:
    client.workspace("open", path=Path("desktop/testdata/r5/flanged-slide.osa").resolve())
    scan = client.assembly("linear_travel", component_id="c3", against_id="c2",
                           direction=(0, 0, 1), min_offset=-100, max_offset=100,
                           intervals=12, tolerance=0.001,
                           doc_id=client.doc_id, revision=client.revision)
    for interval in scan["ranges"]:
        print(interval["span"], interval["start"]["centerOfMass"], interval["end"]["centerOfMass"])
```

The check allows touching and ignores mates and other parts. `blockedOffset` records a nearby measured overlap. An endpoint without that field is the scan boundary. Narrow obstructions can fall between samples.

### Reconstruct an editable SOLIDWORKS part

Use `sketch_mode="rebuild"` to opt in to a native history. Supported single-solid cases include extrusions, cuts, full revolutions and cylinder root fillets. Parameters may be inferred. The app compares the rebuilt solid against the translated source before opening a new tab. This test covers the shape at import time. Use a fresh comparison after editing. Ordinary `auto` import keeps detached sketches and the saved solid.

```python
source = client.workspace("open", path=path, sketch_mode="auto")
part = client.workspace("open", path=path, sketch_mode="rebuild")
features = client.inspect(**part["inspectFeatures"])
sketches = client.inspect(**part["inspectSketches"])
check = client.inspect("compare", doc_id=part["docId"], if_revision=part["revision"],
                       reference_doc_id=source["docId"], reference_revision=source["revision"])
print(features["features"], sketches["sketches"], check["comparison"]["match"])
```

### Change a recovered driving dimension

Use a sketch ID from the current document and the **live** dimension row. A name such as `D1` is local to its sketch. For duplicate names or new dimensions, pass `dimension_id=row["id"]` instead of `source_dimension`. Linear values use mm and angles use degrees.

```python
sk = next(s for s in sketches["sketches"] if s["name"] == "草图5")
page = client.inspect("sketches", kind="dimensions", sketch_id=sk["id"])
row = next(d for d in page["sketches"][0]["dimensions"]
           if d.get("sourceDimension") == "D1" and d["driving"] and d["unit"] == "mm")
edited = client.sketch("update_dimension", doc_id=page["docId"], sketch_id=sk["id"],
                       source_dimension=row["sourceDimension"], value=row["value"] + .5,
                       if_revision=page["revision"])
print(edited["deltaVolume"])
```

On a finished sketch this applies a single undoable rebuild. An active sketch stays open until `finish`. For a guarded preview use the [batch recipe](../../desktop/MCP.md#按原始标注修改尺寸). For recovered references, check `linkedCount` and `fixedCount` on each sketch. Fixed construction geometry remains at the imported position.

Use `label_pos` to place the text in local sketch millimetres. The current anchor is `pos`. A checked source anchor also has `sourcePos`. Each call accepts one of `value`, `label_pos` and `restore_label=True`. A direct placement leaves the driving value and geometry untouched.

```python
if "sourcePos" in row:
    moved = client.sketch("update_dimension", sketch_id=sk["id"], dimension_id=row["id"],
                          label_pos=(-12, 15), doc_id=page["docId"], if_revision=edited["revision"])
    restored = client.sketch("update_dimension", sketch_id=sk["id"], dimension_id=row["id"],
                             restore_label=True, doc_id=page["docId"], if_revision=moved["revision"])
```

### Check an edit without changing either part

Use this in place of the direct edit above. Keep the imported source open and the editable candidate active. Trials work on a private copy. Both models need one solid and no separate sheets for a comparison.

```python
ops = [{"type": "sketch", "params": {
    "action": "update_dimension", "sketchId": sk["id"],
    "sourceDimension": row["sourceDimension"], "value": row["value"] + .5,
}}]
exact = client.build_part(ops, dry_run=True, require_exact=True, inspect={"what": "exact"})
print(exact.exact_model)
trial = client.build_part(ops, dry_run=True, require_exact=True, inspect={
    "what": "compare", "params": {
        "referenceDocId": source["docId"], "referenceRevision": source["revision"]
    }
})
print(trial.comparison["missing"], trial.comparison["extra"])
```

Omit the reference to compare against the unchanged active part. Check `trial.comparison["volumeConsistent"]` and the signed `volumeResidualMM3`. An inconsistent comparison returns no commit guard. After reviewing the result, replay with `client.build_part(ops, require_exact=True, **trial.commit_guard)`. An external reference adds a nested `referenceGuard` to the active tab guard. If either revision has changed, run another trial. The preview result exposes no usable feature IDs.

### Compare two open parts

The active tab holds the candidate. Read the reference ID and revision from the same workspace snapshot. Both parts need a single closed exact solid. Missing material is measured on the reference and extra material on the candidate. The comparison uses world coordinates.

```python
status = client.workspace("status")
reference = next(tab for tab in status["tabs"] if tab["title"] == "Reference")
report = client.inspect("compare", doc_id=status["activeDocId"], if_revision=status["revision"],
                        reference_doc_id=reference["id"], reference_revision=reference["revision"])
print(report["comparison"])
```

### Inspect and refine a rational surface

Start with an empty part. Each row runs along U. Coordinates are in millimetres and the optional fourth value is a positive weight. Both parameters run from zero to one.

```python
net = {"degreeU": 1, "degreeV": 1,
       "points": [[[0, 0, 0], [8, 0, 0]], [[0, 6, 0], [8, 6, 4]]]}
sheet = client.create_feature("surfaceNurbs", net=net)
sid = sheet.created_id
point = client.inspect("surfaces", id=sid, patch=0, uv=(0, 0))
assert abs(point["evaluation"]["gaussianCurvature"] + 1/144) < 1e-12
client.manage_feature("update", feature_id=sid,
                      params={"insertKnot": {"axis": "U", "knot": .5}})
assert client.inspect("surfaces", id=sid, pole=(1, 1))["pole"]["point"] == [4, 6, 2]
```

Knot insertion preserves the shape. Editing a pole can change it. See the [closed shell example](../../desktop/testdata/advanced/nurbs-solid.json) for exact validation. For local SOLIDWORKS part import, use `client.workspace("open", path=path, sketch_mode="require")` to reject an incomplete set of indexed sketches. The recovered sketches are independent of the imported solid.

### Thicken one untrimmed NURBS sheet

A 90° cylindrical sheet of radius 8 mm and length 12 mm becomes a wall between radii 7.5 and 8.5 mm. This operation requires the OCCT worker. Use an independent control net with at least C² continuity at internal knots and at most 64 knot cells.

```python
import math

client.workspace("new", doc_kind="part")
base = client.create_feature("surfaceNurbs", net={
    "degreeU": 2, "degreeV": 1,
    "points": [[[8, 0, z], [8, 8, z, math.sqrt(.5)], [0, 8, z]] for z in (0, 12)],
})
wall = client.create_feature("thicken", source_feature=base.created_id,
                             thickness=1, midplane=True, require_exact=True)
probe = client.inspect("surfaces", id=wall.created_id, uv=(.5, .25))
assert abs(probe["normalWall"]["integralVolume"] - 48*math.pi) < 1e-7
assert probe["stage"] == "beforeBoolean"
for key, radius in (("start", 7.5), ("end", 8.5)):
    point = probe["wallPoints"][key]
    assert abs(math.hypot(point["x"], point["y"]) - radius) < 1e-9
```

The positive side follows the cross product of the U and V tangents. Use `reverse=True` for the opposite side or `midplane=True` for symmetric offsets. The wall probe describes positions before any merge. Use `client.inspect("exact")` for final mass properties. See the [nonuniform example](../../desktop/testdata/advanced/normal-canopy.json).

### Interpolate through a grid or two curve families

`surfaceBoundary` can interpolate a grid of world points with natural cubic splines. U runs across each row. Each patch has its own local parameter square. The following example reuses the four points defined above.

```python
grid = client.create_feature("surfaceBoundary", network={"points": net["points"]})
sid = grid.created_id
assert client.inspect("surfaces", id=sid, through_point=(1, 1))["throughPoint"]["point"] == [8, 6, 4]
client.manage_feature("update", feature_id=sid,
                      params={"throughPoint": {"u": 1, "v": 1, "point": [8, 6, 8]}})
mid = client.inspect("surfaces", id=sid, patch=0, uv=(.5, .5))["evaluation"]["point"]
assert all(abs(mid[k] - v) < 1e-12 for k, v in zip("xyz", (4, 3, 2)))
```

For a Gordon network use `network={"uCount": 3}` with three ordered U profiles followed by the V profiles. Each curve must have a break at every crossing. Each family supports 2–8 curves. See the [six-curve recipe](../../desktop/testdata/advanced/curve-network.json) and the [solid with an interpolated lid](../../desktop/testdata/advanced/network-solid.json).

### Bridge two existing surfaces

Continuing with the edited grid above, the following example connects its U=1 boundary to U=0 of a new sheet. U is constant on these boundaries and V runs along them. Use `reverse=True` on one end if the traversal is reversed.

```python
other = client.create_feature("surfaceNurbs", net={
    "degreeU": 1, "degreeV": 1,
    "points": [[[16, 0, 1], [24, 0, 1]], [[16, 6, 8], [24, 6, 8]]],
})
bridge = client.create_feature("surfaceBlend", surface_ids=[sid, other.created_id],
                               blend_ends=[{"side": "u1", "continuity": "G2"},
                                           {"side": "u0", "continuity": "G1", "gain": 1.2}])
checks = client.inspect("surfaces", id=bridge.created_id)["surfaces"][0]["seams"]
assert checks[0]["maxCurvatureJump"] < 1e-8
assert all(q["maxGap"] < 1e-8 and q["maxNormalAngleDeg"] < 1e-6 for q in checks)
```

The two checks report sampled gap in mm, normal angle in degrees and transverse normal curvature jump in inverse mm. Curvature matching applies to G2 ends. The source sheets remain available for sewing. Use the [closed lid recipe](../../desktop/testdata/advanced/bridge-solid.json) for a complete example. Set `inspect={"what": "surfaces", "id": "$op5"}` in a dry run to check the intermediate bridge after sewing. Use actual feature IDs after committing.

### Inspect the end of an extrusion or loft

`v0` selects the first section and `v1` selects the last. A closed boundary can join another complete closed boundary. The following example creates two cylinders and an open transition sheet. Use the [capped part recipe](../../desktop/testdata/advanced/blend-ring.json) to make a solid.

```python
with OpenSolidClient() as client:
    client.workspace("new", doc_kind="part")
    walls = [
        client.create_feature("surfaceExtrude", plane="front", offset=z, depth=8,
                              profile={"kind": "circle", "radius": r}).created_id
        for z, r in [(0, 8), (24, 12)]
    ]
    probe = client.inspect("surfaces", id=walls[0], boundary={"side": "v1", "t": 0.25})
    assert probe["boundary"]["closed"]
    assert abs(probe["boundary"]["point"]["z"] - 8) < 1e-8
    bridge = client.create_feature("surfaceBlend", surface_ids=walls, require_exact=True,
                                   blend_ends=[{"side": "v1", "continuity": "G2"},
                                               {"side": "v0", "continuity": "G2"}])
    info = client.inspect("surfaces", id=bridge.created_id)["surfaces"][0]
    assert info["boundaryLoops"] == 2 and len(info["seams"]) == 2
    assert info["internalSeams"]["maxCurvatureJump"] < 1e-7
    start = client.inspect("surfaces", id=walls[1],
                           boundary={"side": "v0", "seam": 0.125, "reverse": True, "t": 0})
    assert start["boundary"]["sourceT"] == 0.125
```

For the [45° shifted ring](../../desktop/testdata/advanced/shifted-ring.json), add `"seam": 0.125` to the second `blend_ends` entry. The parameter selects a source point before reversal. Nonzero values require a closed section and must be below 1. Each rational span has equal parameter width. Complete circles use matching angular increments from the chosen points. Query `sourceT` to map a probe back to its unshifted source.

`boundary` accepts an optional `reverse` flag. Traversal follows the native parameter, with equal width for each boundary piece. The returned `outward` vector lies in the tangent plane, perpendicular to the edge. `normalCurvature` is the signed normal curvature in that direction in inverse mm. Do not combine a boundary probe with a UV or control point query.

## Exact natural loft

For a sheet, use `"surfaceLoft"` in the same call and omit `op`. The station ordering follows the first sketch normal. Each station may also have its own `origin` and `normal` in world coordinates. Use closed, single-loop sections for a solid.

```python
with OpenSolidClient() as client:
    client.workspace("new", doc_kind="part")
    loft = client.create_feature("loft", op="boss", loft_continuity="natural", profiles=[
        {"plane": "front", "offset": z, "profile": {"kind": "circle", "center": center, "radius": r}}
        for z, center, r in [(-5, [0, 0], 6), (2, [3, 1], 10), (23, [-1, -2], 7)]
    ])
    report = client.inspect("surfaces", id=loft.created_id, patch=4, uv=(.35, 0))
    assert report["loftSkin"]["stage"] == "beforeCapsAndBoolean"
    assert report["patchCount"] == 8 and abs(report["evaluation"]["point"]["z"] - 2) < 1e-9
```

Patch indices run along a profile first, then along the loft. A solid query describes the generating wall before the end caps and Boolean operations. It adds no sheet bodies. Use `client.inspect("exact")` for the final B-Rep and the [strict recipe](../../desktop/testdata/advanced/natural-loft.json) for atomic creation.

## Quick Start: Headless CLI (`OpenSolidCLI`)

```python
from opensolid import OpenSolidCLI

cli = OpenSolidCLI("opensolid-cli")

# Rebuild with parameter overrides and check geometry health
cli.build("part.osd", params={"width": 120, "depth": 15}, out="part-wide.osd")
check = cli.check("part-wide.osd", strict_exact=True)
assert check.passed

# Batch generate parametric variants and export STEP files
results = cli.batch_variants(
    "part.osd",
    variants=[
        {"name": "small", "params": {"width": 60}},
        {"name": "large", "params": {"width": 140}},
    ],
    out_dir="dist/variants",
    export_format="step",
    check=True,
)
```

## Running Tests

```bash
python3 -m unittest discover -s sdk/python/tests -v
```


### Selected solid bodies

For a closed multibody part use the same zero-based indices for inspection and exact STEP or IGES export. Capture the document and revision after the last edit.

```python
state = client.inspect()
guard = dict(doc_id=state["docId"], if_revision=state["revision"])
report = client.inspect("exact", body_indices=[0], density=7850, **guard)
client.export("step-exact", "selected.step", body_indices=[0], **guard)
```

`client.create_feature("combine", combine_op="subtract", body_indices=[1, 0])` subtracts body 0 from body 1 and leaves other bodies in place.
