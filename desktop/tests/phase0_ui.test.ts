import { describe, expect, test } from "bun:test";
import fs from "node:fs";
import path from "node:path";

import type { Entity, Entity3D, Snapshot } from "../src/mygo";
import { sampleEntity } from "../src/sketch";
import {
  entity3DPolyline,
  sampleAdvanced2DEntity,
  sampleArc3D,
  sampleCenterpointArcSlot2D,
  sampleConic2D,
  sampleParabola2D,
  samplePartialEllipse2D,
  sampleSpline3D,
} from "../src/sketch3d";
import {
  assemblyFeatureDraftToInput,
  assemblyStatusText,
  MATE_LABELS,
  type AssemblyFeatureDraft,
} from "../src/ui_assembly";
import {
  defaultDrawingWeldDraft,
  formatDrawingViewLabel,
  formatScaleRatio,
  makeDrawingViewInput,
} from "../src/ui_drawing";
import {
  defaultWeldmentDraft,
  WELDMENT_COMMAND_GROUPS,
  weldmentFeatureIcon,
} from "../src/ui_weldment";

const FIXTURE_DIR = path.resolve(import.meta.dir, "..", "testdata", "phase0");

describe("Phase 0 Module 1 & 2: 3D Sketch and 2D Advanced Entities", () => {
  test("sampleArc3D and sampleSpline3D produce valid 3D polylines", () => {
    const arcPts = sampleArc3D(
      { x: 10, y: 0, z: 0 },
      { x: 0, y: 10, z: 0 },
      { x: -10, y: 0, z: 0 },
    );
    expect(arcPts.length).toBeGreaterThanOrEqual(14);
    expect(arcPts[0]).toEqual({ x: 10, y: 0, z: 0 });
    expect(arcPts.at(-1)).toEqual({ x: -10, y: 0, z: 0 });
    for (const p of arcPts) {
      expect(Math.hypot(p.x, p.y, p.z)).toBeCloseTo(10, 4);
    }

    // Collinear fallback still returns finite points
    expect(
      sampleArc3D({ x: 0, y: 0, z: 0 }, { x: 5, y: 0, z: 0 }, { x: 10, y: 0, z: 0 }).length,
    ).toBe(3);

    const ctrl = [
      { x: 0, y: 0, z: 0 },
      { x: 15, y: 10, z: 5 },
      { x: 30, y: 0, z: 20 },
    ];
    const open = sampleSpline3D(ctrl, false);
    expect(open.length).toBe(25);
    expect(open[0]).toEqual(ctrl[0]);
    expect(open[12]!.x).toBeCloseTo(ctrl[1]!.x, 6);
    expect(open[12]!.y).toBeCloseTo(ctrl[1]!.y, 6);
    expect(open.at(-1)).toEqual(ctrl[2]);

    const closed = sampleSpline3D(ctrl, true);
    expect(closed.length).toBe(37);
    expect(closed.at(-1)).toEqual(ctrl[0]);
  });

  test("entity3DPolyline dispatches all 5 3D entity kinds", () => {
    const cases: Array<{ ent: Entity3D; minPts: number }> = [
      { ent: { id: "l", kind: "3d_line", pts: [{ x: 0, y: 0, z: 0 }, { x: 10, y: 0, z: 0 }] }, minPts: 2 },
      { ent: { id: "cl", kind: "3d_centerline", pts: [{ x: 0, y: 0, z: 0 }, { x: 0, y: 10, z: 0 }], construction: true }, minPts: 2 },
      { ent: { id: "a", kind: "3d_arc", pts: [{ x: 0, y: 0, z: 0 }, { x: 5, y: 5, z: 0 }, { x: 10, y: 0, z: 0 }] }, minPts: 14 },
      { ent: { id: "sp", kind: "3d_spline", pts: [{ x: 0, y: 0, z: 0 }, { x: 5, y: 5, z: 5 }, { x: 10, y: 0, z: 10 }] }, minPts: 25 },
      { ent: { id: "pt", kind: "3d_point", pts: [{ x: 1, y: 2, z: 3 }] }, minPts: 1 },
    ];
    for (const c of cases) {
      expect(entity3DPolyline(c.ent).length).toBeGreaterThanOrEqual(c.minPts);
    }
    expect(entity3DPolyline({ id: "bad", kind: "unknown", pts: [] })).toEqual([]);
  });

  test("2D parabola, conic, partial_ellipse, centerpoint_arc_slot, and text samplers match CAD math", () => {
    // Parabola: focus (0,10), apex (0,0) -> p=10 -> y = x^2 / 40
    const parab = sampleParabola2D([
      { x: 0, y: 10 },
      { x: 0, y: 0 },
      { x: -20, y: 10 },
      { x: 20, y: 10 },
    ]);
    expect(parab.length).toBeGreaterThanOrEqual(16);
    for (const pt of parab) {
      expect(pt.y).toBeCloseTo((pt.x * pt.x) / 40, 5);
    }

    // Conic: rho = 0.65 -> midpoint y = 0.65 * 30 = 19.5
    const conic = sampleConic2D(
      [
        { x: 0, y: 0 },
        { x: 40, y: 0 },
        { x: 20, y: 30 },
      ],
      0.65,
    );
    expect(conic.length).toBeGreaterThanOrEqual(20);
    const mid = conic[Math.floor(conic.length / 2)]!;
    expect(mid.x).toBeCloseTo(20, 4);
    expect(mid.y).toBeCloseTo(19.5, 1);

    // Partial ellipse
    const pe: Entity = {
      id: "pe",
      kind: "partial_ellipse",
      pts: [{ x: 0, y: 0 }],
      rx: 30,
      ry: 15,
      startAngle: 0,
      endAngle: Math.PI,
    };
    const pePts = samplePartialEllipse2D(pe);
    expect(pePts.length).toBeGreaterThanOrEqual(16);
    expect(pePts[0]!.x).toBeCloseTo(30, 5);
    expect(pePts.at(-1)!.x).toBeCloseTo(-30, 5);

    // Centerpoint arc slot
    const cas: Entity = {
      id: "cas",
      kind: "centerpoint_arc_slot",
      pts: [{ x: 0, y: 0 }],
      radius: 30,
      startAngle: 0,
      endAngle: Math.PI / 2,
      width: 10,
    };
    const casPts = sampleCenterpointArcSlot2D(cas);
    expect(casPts.length).toBeGreaterThan(20);
    expect(casPts[0]).toEqual(casPts.at(-1));
    expect(sampleCenterpointArcSlot2D({ ...cas, radius: 4, width: 10 })).toEqual([]);

    // Text wireframe & unified sketch.ts dispatch
    const txt: Entity = {
      id: "t1",
      kind: "text",
      pts: [{ x: 10, y: 20 }],
      text: "CAD",
      textHeight: 12,
    };
    expect(sampleAdvanced2DEntity(txt).length).toBe(5);
    expect(sampleAdvanced2DEntity({ id: "p1", kind: "parabola", pts: [{ x: 0, y: 10 }, { x: 0, y: 0 }, { x: -20, y: 10 }, { x: 20, y: 10 }] }).length).toBeGreaterThanOrEqual(16);
    expect(sampleAdvanced2DEntity({ id: "c1", kind: "conic", pts: [{ x: 0, y: 0 }, { x: 40, y: 0 }, { x: 20, y: 30 }], rho: 0.65 }).length).toBeGreaterThanOrEqual(20);
    expect(sampleEntity({ id: "s1", kind: "spline", pts: [{ x: 0, y: 0 }, { x: 10, y: 10 }, { x: 20, y: 0 }] }).length).toBeGreaterThanOrEqual(24);
  });
});

describe("Phase 0 Module 3: Weldments & Cut List UI Helpers", () => {
  test("command groups, feature icons, and defaultWeldmentDraft", () => {
    const cmdIds = WELDMENT_COMMAND_GROUPS.flatMap((g) => g.items.map((i) => i.id));
    expect(cmdIds).toEqual([
      "weld:structuralMember",
      "weld:weldmentTrim",
      "weld:endCap",
      "weld:gusset",
      "weld:weldBead",
      "weld:cutList",
    ]);
    expect(weldmentFeatureIcon("structuralMember")).toBe("structuralMember");
    expect(weldmentFeatureIcon("weldmentTrim")).toBe("weldmentTrim");
    expect(weldmentFeatureIcon("endCap")).toBe("endCap");
    expect(weldmentFeatureIcon("gusset")).toBe("gusset");
    expect(weldmentFeatureIcon("weldBead")).toBe("weldBead");
    expect(weldmentFeatureIcon("extrude")).toBeNull();

    const snap = {
      docType: "part",
      sketches: [{ id: "sk1" }],
      sketches3d: [{ id: "sk3d_1" }],
      weldment: {
        members: [
          { id: "m1", kind: "structural_member", bodyIndex: 0 },
          { id: "m2", kind: "structural_member", bodyIndex: 1 },
        ],
        cutList: { items: [] },
      },
    } as unknown as Snapshot;

    const d = defaultWeldmentDraft("structuralMember", snap, []);
    expect(d.sketchId).toBe("sk3d_1");
    expect(d.standard).toBe("ISO");
    expect(d.profileType).toBe("square_tube");
    expect(d.profileSize).toBe("40×40×3");
    expect(d.toolKind).toBe("body");
    expect(d.targetBodyIds).toEqual(["m1"]);
    expect(d.toolBodyIds).toEqual(["m2"]);
    expect(defaultWeldmentDraft("weldBead",snap,[])).toMatchObject({
      weldLeg:3, weldPitch:0, weldLength:0, weldOffset:0, reverse:false, previewVisible:true,
    });
  });
});

describe("Phase 0 Module 4 & 5: Assembly Features & ISO/GB Fasteners UI Helpers", () => {
  test("assemblyFeatureDraftToInput maps planes, hole series, and scoped cuts", () => {
    const baseDraft: AssemblyFeatureDraft = {
      kind: "hole_series",
      standardPlane: "Top",
      planeOffset: 24,
      profileKind: "circle",
      centerX: 15,
      centerY: -10,
      width: 20,
      height: 10,
      radius: 5,
      depth: 30,
      through: true,
      midplane: false,
      holeStandard: "ISO",
      holeSize: "M8",
      holeType: "hole",
      holeDiameter: 9,
      autoSelect: false,
      scopeCompIds: ["c1", "c2"],
    };
    const topInput = assemblyFeatureDraftToInput(baseDraft);
    expect(topInput.kind).toBe("hole_series");
    expect(topInput.planeOrigin).toEqual({ x: 0, y: 24, z: 0 });
    expect(topInput.planeNormal).toEqual({ x: 0, y: 1, z: 0 });
    expect(topInput.holeCenters).toEqual([{ x: 15, y: -10 }]);
    expect(topInput.scopeCompIds).toEqual(["c1", "c2"]);

    const rightAuto = assemblyFeatureDraftToInput({
      ...baseDraft,
      kind: "extrude_cut",
      standardPlane: "Right",
      autoSelect: true,
    });
    expect(rightAuto.planeOrigin).toEqual({ x: 24, y: 0, z: 0 });
    expect(rightAuto.planeNormal).toEqual({ x: 1, y: 0, z: 0 });
    expect(rightAuto.scopeCompIds).toEqual([]);
  });

  test("mate labels and assembly status formatting include limit mates", () => {
    expect(MATE_LABELS.limitDistance?.label).toBeTruthy();
    expect(MATE_LABELS.limitAngle?.label).toBeTruthy();
    expect(assemblyStatusText("fully_defined", 0).cls).toBe("fully");
    expect(assemblyStatusText("over_defined", 0).cls).toBe("over");
    expect(assemblyStatusText("unsatisfied", 0).cls).toBe("warn");
    expect(assemblyStatusText("under_defined", 2).text).toContain("2");
  });
});

describe("Phase 0 Module 6: Advanced Drawing Views UI Helpers", () => {
  test("formatDrawingViewLabel, formatScaleRatio, and makeDrawingViewInput", () => {
    expect(formatScaleRatio(1)).toBe("1:1");
    expect(formatScaleRatio(0.5)).toBe("1:2");
    expect(formatScaleRatio(2)).toBe("2:1");

    expect(
      formatDrawingViewLabel({
        id: "dv_aux",
        name: "辅助视图 A",
        kind: "auxiliary",
        orientation: "custom",
        ext: { auxiliary: { label: "A", start: { x: 0, y: 0 }, end: { x: 10, y: 10 } } },
      } as never),
    ).toBe("辅助视图 A");

    expect(
      formatDrawingViewLabel({
        id: "dv_sec",
        name: "剖面",
        kind: "section",
        orientation: "front",
        sectionLine: { label: "B", mode: "offset" },
      } as never),
    ).toBe("阶梯剖面 B-B");

    const viewInput = makeDrawingViewInput(
      {
        orientation: "iso",
        sourceDocId: "doc_1",
        scale: 0.5,
        displayStyle: "shadedEdges",
        exploded: true,
        posX: 120,
        posY: 80,
        showLabel: true,
      },
      "assembly",
    );
    expect(viewInput.kind).toBe("iso");
    expect(viewInput.sourceKind).toBe("assembly");
    expect(viewInput.exploded).toBe(true);
    expect(defaultDrawingWeldDraft().weldType).toBe("fillet");
  });
});

describe("Phase 0 Committed Fixture Integrity & Document Versions (.osd v17, .osa v5, .osdrw v10)", () => {
  test("all 6 phase0 fixtures exist and satisfy version and module schema requirements", () => {
    const readJSON = (name: string) => {
      const p = path.join(FIXTURE_DIR, name);
      expect(fs.existsSync(p)).toBe(true);
      return JSON.parse(fs.readFileSync(p, "utf8"));
    };

    const sk3 = readJSON("sketch3d-pipe-frame.osd");
    expect(sk3.sketches3d?.length).toBeGreaterThanOrEqual(2);

    const sk2 = readJSON("sketch2d-adv-plate.osd");
    expect(sk2.sketchBlocks?.length).toBeGreaterThanOrEqual(1);
    const kinds2d = new Set(
      (sk2.sketches ?? []).flatMap((s: { entities?: Array<{ kind: string }> }) =>
        (s.entities ?? []).map((e) => e.kind),
      ),
    );
    for (const k of ["parabola", "conic", "partial_ellipse", "centerpoint_arc_slot", "text"]) {
      expect(kinds2d.has(k)).toBe(true);
    }

    const weld = readJSON("weldment-frame.osd");
    expect(weld.version).toBe(17);
    expect(weld.features.some((f: { kind: string }) => f.kind === "structuralMember")).toBe(true);
    expect(weld.features.some((f: { kind: string }) => f.kind === "endCap")).toBe(true);

    const asm = readJSON("assembly-cut-fasteners.osa");
    expect(asm.version).toBe(5);
    expect(asm.docKind).toBe("assembly");
    expect(asm.features.some((f: { kind: string }) => f.kind === "hole_series")).toBe(true);
    expect(asm.features.some((f: { kind: string }) => f.kind === "extrude_cut")).toBe(true);
    const tbKinds = new Set(
      (asm.components ?? [])
        .map((c: { toolboxSpec?: { kind: string } }) => c.toolboxSpec?.kind)
        .filter(Boolean),
    );
    for (const k of ["hex_bolt", "socket_cap_screw", "hex_nut", "plain_washer", "ball_bearing"]) {
      expect(tbKinds.has(k)).toBe(true);
    }

    const drwAdv = readJSON("drawing-adv-views.osdrw");
    expect(drwAdv.version).toBe(10);
    expect(drwAdv.docKind).toBe("drawing");
    const shAdv = drwAdv.sheets[0];
    expect(shAdv.views.some((v: { kind: string }) => v.kind === "auxiliary")).toBe(true);
    expect(shAdv.views.some((v: { ext?: { break?: unknown } }) => Boolean(v.ext?.break))).toBe(true);
    expect(shAdv.views.some((v: { ext?: { crop?: unknown } }) => Boolean(v.ext?.crop))).toBe(true);
    expect(shAdv.views.some((v: { ext?: { brokenOut?: unknown[] } }) => (v.ext?.brokenOut?.length ?? 0) > 0)).toBe(true);
    expect(shAdv.views.some((v: { ext?: { altPositions?: unknown[] } }) => (v.ext?.altPositions?.length ?? 0) > 0)).toBe(true);
    expect(shAdv.controls.some((c: { finish?: unknown }) => Boolean(c.finish))).toBe(true);

    const drwWeld = readJSON("drawing-weldment-cutlist.osdrw");
    expect(drwWeld.version).toBe(10);
    expect(drwWeld.sheets[0].cutListTables?.length).toBe(1);
    expect(drwWeld.sheets[0].cutListTables[0].rows.length).toBeGreaterThanOrEqual(3);
  });
});
