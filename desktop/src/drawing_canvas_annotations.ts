import { buildCutListTableSVGGroup } from "./ui_weldment"; // W3-A: Weldments
import type {
  DrawingCenterline,
  DrawingDatum,
  DrawingGDT,
  DrawingHoleCallout,
  DrawingHoleTable,
  DrawingRevisionTable,
  DrawingSheetView,
  DrawingSurfaceFinish,
  DrawingWeld,
  Vec2,
} from "./mygo";
import { gdtModSym, gdtSymbol } from "./ui_dimxpert";

const SVG_NS = "http://www.w3.org/2000/svg";
const COLOR_SELECT = "#2b7cff";
const COLOR_INK = "#111827";
const COLOR_CENTER = "#225588";

function svgEl<K extends keyof SVGElementTagNameMap>(
  tag: K,
  attrs?: Record<string, string | number | undefined>,
  text?: string,
): SVGElementTagNameMap[K] {
  const el = document.createElementNS(SVG_NS, tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v !== undefined) el.setAttribute(k, String(v));
    }
  }
  if (text !== undefined) el.textContent = text;
  return el;
}

function arrowPts(fromX: number, fromY: number, tipX: number, tipY: number, length = 2.8, halfW = 0.9): string | null {
  const dx = tipX - fromX;
  const dy = tipY - fromY;
  const len = Math.hypot(dx, dy);
  if (len < 1e-4) return null;
  const ux = dx / len;
  const uy = dy / len;
  const bx = tipX - ux * length;
  const by = tipY - uy * length;
  const px = -uy * halfW;
  const py = ux * halfW;
  return `${tipX.toFixed(2)},${tipY.toFixed(2)} ${(bx + px).toFixed(2)},${(by + py).toFixed(2)} ${(bx - px).toFixed(2)},${(by - py).toFixed(2)}`;
}

function approxTextWidth(s: string, sizeMM: number): number {
  let w = 0;
  for (const ch of s) {
    w += ch.charCodeAt(0) > 127 ? 0.95 : 0.6;
  }
  return w * sizeMM;
}

export function renderExtraDrawingAnnotations(
  layer: SVGGElement,
  sh: DrawingSheetView,
  fy: (y: number) => number,
  isSelected: (kind: string, id: string) => boolean,
) {
  // 1. Centerlines
  const clG = svgEl("g", { class: "drw-centerlines" });
  for (const cl of sh.centerlines ?? []) {
    clG.appendChild(buildCenterlineGroup(cl, fy, isSelected("centerline", cl.id)));
  }
  layer.appendChild(clG);

  // 2. GD&T Feature Control Frames
  const gdtG = svgEl("g", { class: "drw-gdts" });
  for (const g of sh.gdts ?? []) {
    gdtG.appendChild(buildGDTGroup(g, fy, isSelected("gdt", g.id)));
  }
  layer.appendChild(gdtG);

  // 3. Datum Feature Symbols
  const dtmG = svgEl("g", { class: "drw-datums" });
  for (const dt of sh.datums ?? []) {
    dtmG.appendChild(buildDatumGroup(dt, fy, isSelected("datum", dt.id)));
  }
  layer.appendChild(dtmG);

  // 4. Surface Finish Symbols
  const sfG = svgEl("g", { class: "drw-surface-finishes" });
  for (const sf of sh.surfaceFinishes ?? []) {
    sfG.appendChild(buildSurfaceFinishGroup(sf, fy, isSelected("surfaceFinish", sf.id)));
  }
  layer.appendChild(sfG);

  // 5. Weld Symbols
  const wldG = svgEl("g", { class: "drw-welds" });
  for (const w of sh.welds ?? []) {
    wldG.appendChild(buildWeldGroup(w, fy, isSelected("weld", w.id)));
  }
  layer.appendChild(wldG);

  // 6. Hole Callouts
  const hcG = svgEl("g", { class: "drw-hole-callouts" });
  for (const hc of sh.holeCallouts ?? []) {
    hcG.appendChild(buildHoleCalloutGroup(hc, fy, isSelected("holeCallout", hc.id)));
  }
  layer.appendChild(hcG);

  // 7. Hole Tables
  const htG = svgEl("g", { class: "drw-hole-tables" });
  for (const ht of sh.holeTables ?? []) {
    htG.appendChild(buildHoleTableGroup(ht, fy, isSelected("holeTable", ht.id)));
  }
  layer.appendChild(htG);

  // 8. Revision Tables
  const rtG = svgEl("g", { class: "drw-revision-tables" });
  for (const rt of sh.revisionTables ?? []) {
    rtG.appendChild(buildRevisionTableGroup(rt, fy, isSelected("revisionTable", rt.id)));
  }
  layer.appendChild(rtG);

  // 9. W3-A: Weldment Cut List Tables
  const cltG = svgEl("g", { class: "drw-cut-list-tables" });
  for (const ct of sh.cutListTables ?? []) {
    cltG.appendChild(buildCutListTableSVGGroup(ct, fy, isSelected("cutListTable", ct.id)));
  }
  layer.appendChild(cltG);
}

function buildCenterlineGroup(cl: DrawingCenterline, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "centerline", "data-id": cl.id, cursor: "pointer" });
  g.appendChild(svgEl("line", {
    x1: cl.p1.x, y1: fy(cl.p1.y), x2: cl.p2.x, y2: fy(cl.p2.y),
    stroke: "transparent", "stroke-width": 2.6,
  }));
  g.appendChild(svgEl("line", {
    x1: cl.p1.x, y1: fy(cl.p1.y), x2: cl.p2.x, y2: fy(cl.p2.y),
    stroke: sel ? COLOR_SELECT : COLOR_CENTER,
    "stroke-width": sel ? 0.36 : 0.2,
    "stroke-dasharray": "5 1.2 1 1.2",
  }));
  return g;
}

function buildGDTGroup(gdt: DrawingGDT, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "gdt", "data-id": gdt.id, cursor: "move" });
  const stroke = sel ? COLOR_SELECT : COLOR_INK;
  const boxH = 7.0;
  const sym = gdtSymbol(gdt.characteristic);
  const tolTxt = `${gdt.diameterZone ? "Ø" : ""}${Math.round(gdt.tolerance * 1000) / 1000}${gdtModSym(gdt.materialCondition)}`;
  const cells = [sym, tolTxt];
  const widths = [7.0, Math.max(12.0, approxTextWidth(tolTxt, 3.2) + 3.5)];
  const addD = (lbl?: string, mod?: string) => {
    if (!lbl) return;
    const t = `${lbl}${gdtModSym(mod)}`;
    cells.push(t);
    widths.push(Math.max(7.0, approxTextWidth(t, 3.2) + 3.0));
  };
  addD(gdt.datum1, gdt.datum1Mod);
  addD(gdt.datum2, gdt.datum2Mod);
  addD(gdt.datum3, gdt.datum3Mod);
  const totalW = widths.reduce((a, b) => a + b, 0);
  const x0 = gdt.pos.x;
  const yTop = fy(gdt.pos.y + boxH);

  if (gdt.hasLeader) {
    const attach: Vec2 = gdt.anchor.x > x0 + totalW ? { x: x0 + totalW, y: gdt.pos.y + boxH * 0.5 } : { x: x0, y: gdt.pos.y + boxH * 0.5 };
    const elbow: Vec2 = gdt.elbow && (Math.abs(gdt.elbow.x) + Math.abs(gdt.elbow.y) > 1e-4)
      ? gdt.elbow
      : { x: attach.x + (attach.x > x0 ? 4 : -4), y: attach.y };
    g.appendChild(svgEl("polyline", {
      points: `${attach.x},${fy(attach.y)} ${elbow.x},${fy(elbow.y)} ${gdt.anchor.x},${fy(gdt.anchor.y)}`,
      fill: "none", stroke, "stroke-width": 0.24,
    }));
    const ap = arrowPts(elbow.x, fy(elbow.y), gdt.anchor.x, fy(gdt.anchor.y));
    if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke }));
  }

  g.appendChild(svgEl("rect", {
    x: x0, y: yTop, width: totalW, height: boxH,
    fill: sel ? "#eef6ff" : "#ffffff", stroke, "stroke-width": sel ? 0.45 : 0.3,
  }));
  let cx = x0;
  for (let i = 0; i < cells.length; i++) {
    if (i > 0) {
      g.appendChild(svgEl("line", { x1: cx, y1: yTop, x2: cx, y2: yTop + boxH, stroke, "stroke-width": 0.25 }));
    }
    g.appendChild(svgEl("text", {
      x: cx + widths[i]! * 0.5, y: yTop + boxH * 0.72,
      fill: stroke, "font-size": 3.4, "text-anchor": "middle",
    }, cells[i]!));
    cx += widths[i]!;
  }
  if (gdt.aboveText) {
    g.appendChild(svgEl("text", { x: x0, y: yTop - 1.2, fill: stroke, "font-size": 2.8 }, gdt.aboveText));
  }
  if (gdt.belowText) {
    g.appendChild(svgEl("text", { x: x0, y: yTop + boxH + 3.2, fill: stroke, "font-size": 2.8 }, gdt.belowText));
  }
  return g;
}

function buildDatumGroup(dt: DrawingDatum, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "datum", "data-id": dt.id, cursor: "move" });
  const stroke = sel ? COLOR_SELECT : COLOR_INK;
  const boxS = 6.5;
  const dx = dt.pos.x - dt.anchor.x;
  const dy = dt.pos.y - dt.anchor.y;
  const len = Math.hypot(dx, dy);
  const ux = len > 0.5 ? dx / len : 0;
  const uy = len > 0.5 ? dy / len : 1;
  const px = -uy;
  const py = ux;
  const baseL = { x: dt.anchor.x + px * 2.2, y: dt.anchor.y + py * 2.2 };
  const baseR = { x: dt.anchor.x - px * 2.2, y: dt.anchor.y - py * 2.2 };
  const apex = { x: dt.anchor.x + ux * 3.6, y: dt.anchor.y + uy * 3.6 };
  const stemEnd = { x: dt.pos.x - ux * boxS * 0.5, y: dt.pos.y - uy * boxS * 0.5 };

  g.appendChild(svgEl("polygon", {
    points: `${baseL.x},${fy(baseL.y)} ${baseR.x},${fy(baseR.y)} ${apex.x},${fy(apex.y)}`,
    fill: dt.filledTriangle ? stroke : "#ffffff", stroke, "stroke-width": 0.28,
  }));
  g.appendChild(svgEl("line", { x1: apex.x, y1: fy(apex.y), x2: stemEnd.x, y2: fy(stemEnd.y), stroke, "stroke-width": 0.28 }));
  g.appendChild(svgEl("rect", {
    x: dt.pos.x - boxS * 0.5, y: fy(dt.pos.y + boxS * 0.5), width: boxS, height: boxS,
    fill: sel ? "#eef6ff" : "#ffffff", stroke, "stroke-width": sel ? 0.5 : 0.35,
  }));
  g.appendChild(svgEl("text", {
    x: dt.pos.x, y: fy(dt.pos.y) + 1.3,
    fill: stroke, "font-size": 3.8, "font-weight": "bold", "text-anchor": "middle",
  }, dt.label));
  return g;
}

function buildSurfaceFinishGroup(sf: DrawingSurfaceFinish, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "surfaceFinish", "data-id": sf.id, cursor: "move" });
  const stroke = sel ? COLOR_SELECT : COLOR_INK;
  const p = sf.pos;
  // Invisible hit rect for easy clicking/dragging
  g.appendChild(svgEl("rect", { x: p.x - 4, y: fy(p.y + 10), width: 16, height: 11, fill: "transparent" }));
  if (sf.hasLeader) {
    g.appendChild(svgEl("line", { x1: p.x, y1: fy(p.y), x2: sf.anchor.x, y2: fy(sf.anchor.y), stroke, "stroke-width": 0.24 }));
    const ap = arrowPts(p.x, fy(p.y), sf.anchor.x, fy(sf.anchor.y), 2.6, 0.85);
    if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke }));
  }
  const leftTop = { x: p.x - 2.6, y: p.y + 4.5 };
  const rightTop = { x: p.x + 5.2, y: p.y + 9.0 };
  g.appendChild(svgEl("polyline", {
    points: `${leftTop.x},${fy(leftTop.y)} ${p.x},${fy(p.y)} ${rightTop.x},${fy(rightTop.y)}`,
    fill: "none", stroke, "stroke-width": 0.32,
  }));
  if (sf.kind === "machining") {
    g.appendChild(svgEl("line", { x1: leftTop.x, y1: fy(leftTop.y), x2: p.x + 2.6, y2: fy(p.y + 4.5), stroke, "stroke-width": 0.32 }));
  } else if (sf.kind === "prohibited") {
    g.appendChild(svgEl("circle", { cx: p.x, cy: fy(p.y + 3.2), r: 1.55, fill: "none", stroke, "stroke-width": 0.3 }));
  }
  if (sf.method) {
    const barLen = Math.max(10, approxTextWidth(sf.method, 2.6) + 3);
    g.appendChild(svgEl("line", { x1: rightTop.x, y1: fy(rightTop.y), x2: rightTop.x + barLen, y2: fy(rightTop.y), stroke, "stroke-width": 0.28 }));
    g.appendChild(svgEl("text", { x: rightTop.x + 1, y: fy(rightTop.y) - 1, fill: stroke, "font-size": 2.6 }, sf.method));
  }
  const val = sf.ra ? `Ra ${sf.ra}` : sf.rz ? `Rz ${sf.rz}` : "";
  if (val) {
    g.appendChild(svgEl("text", { x: p.x, y: fy(p.y + 6.2), fill: stroke, "font-size": 2.8, "text-anchor": "middle" }, val));
  }
  if (sf.lay) {
    g.appendChild(svgEl("text", { x: p.x + 4.2, y: fy(p.y + 0.6), fill: stroke, "font-size": 2.8 }, sf.lay));
  }
  if (sf.allAround) {
    g.appendChild(svgEl("circle", { cx: p.x, cy: fy(p.y), r: 1.4, fill: "none", stroke, "stroke-width": 0.25 }));
  }
  return g;
}

function buildWeldGroup(w: DrawingWeld, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "weld", "data-id": w.id, cursor: "move" });
  const stroke = sel ? COLOR_SELECT : COLOR_INK;
  const elbow = w.elbow && (Math.abs(w.elbow.x) + Math.abs(w.elbow.y) > 1e-4) ? w.elbow : { x: w.pos.x - 20, y: w.pos.y };
  const refEnd = Math.hypot(w.pos.x - elbow.x, w.pos.y - elbow.y) < 10 ? { x: elbow.x + 20, y: elbow.y } : w.pos;

  g.appendChild(svgEl("rect", {
    x: Math.min(elbow.x, refEnd.x) - 2, y: fy(elbow.y + 6), width: Math.abs(refEnd.x - elbow.x) + 8, height: 12, fill: "transparent",
  }));
  g.appendChild(svgEl("polyline", {
    points: `${w.anchor.x},${fy(w.anchor.y)} ${elbow.x},${fy(elbow.y)} ${refEnd.x},${fy(refEnd.y)}`,
    fill: "none", stroke, "stroke-width": 0.3,
  }));
  const ap = arrowPts(elbow.x, fy(elbow.y), w.anchor.x, fy(w.anchor.y));
  if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke }));

  if (w.allAround) {
    g.appendChild(svgEl("circle", { cx: elbow.x, cy: fy(elbow.y), r: 1.5, fill: "none", stroke, "stroke-width": 0.28 }));
  }
  if (w.fieldWeld) {
    g.appendChild(svgEl("line", { x1: elbow.x, y1: fy(elbow.y), x2: elbow.x, y2: fy(elbow.y + 5.5), stroke, "stroke-width": 0.3 }));
    g.appendChild(svgEl("polygon", {
      points: `${elbow.x},${fy(elbow.y + 5.5)} ${elbow.x + 4},${fy(elbow.y + 4.3)} ${elbow.x},${fy(elbow.y + 3)}`,
      fill: stroke,
    }));
  }

  const midX = (elbow.x + refEnd.x) * 0.5;
  const drawSide = (below: boolean) => {
    const sign = below ? -1 : 1;
    const y0 = elbow.y;
    switch (w.weldType) {
      case "v_groove":
        g.appendChild(svgEl("polyline", {
          points: `${midX - 2.5},${fy(y0 + sign * 3.5)} ${midX},${fy(y0)} ${midX + 2.5},${fy(y0 + sign * 3.5)}`,
          fill: "none", stroke, "stroke-width": 0.32,
        }));
        break;
      case "bevel":
        g.appendChild(svgEl("polyline", {
          points: `${midX - 1.5},${fy(y0 + sign * 3.5)} ${midX - 1.5},${fy(y0)} ${midX + 2.2},${fy(y0 + sign * 3.5)}`,
          fill: "none", stroke, "stroke-width": 0.32,
        }));
        break;
      case "square":
        g.appendChild(svgEl("line", { x1: midX - 1.2, y1: fy(y0), x2: midX - 1.2, y2: fy(y0 + sign * 3.5), stroke, "stroke-width": 0.32 }));
        g.appendChild(svgEl("line", { x1: midX + 1.2, y1: fy(y0), x2: midX + 1.2, y2: fy(y0 + sign * 3.5), stroke, "stroke-width": 0.32 }));
        break;
      case "plug":
        g.appendChild(svgEl("rect", {
          x: midX - 2.2, y: fy(below ? y0 : y0 + 3.0), width: 4.4, height: 3.0, fill: "none", stroke, "stroke-width": 0.32,
        }));
        break;
      case "spot":
        g.appendChild(svgEl("circle", { cx: midX, cy: fy(y0 + sign * 1.8), r: 1.6, fill: "none", stroke, "stroke-width": 0.32 }));
        break;
      default:
        g.appendChild(svgEl("polygon", {
          points: `${midX - 2},${fy(y0)} ${midX - 2},${fy(y0 + sign * 3.6)} ${midX + 2},${fy(y0)}`,
          fill: "none", stroke, "stroke-width": 0.32,
        }));
    }
    if (w.size) {
      g.appendChild(svgEl("text", { x: midX - 3, y: fy(y0 + sign * 1.2) + 1, fill: stroke, "font-size": 2.8, "text-anchor": "end" }, w.size));
    }
    if (w.length) {
      const lp = w.pitch ? `${w.length}-${w.pitch}` : w.length;
      g.appendChild(svgEl("text", { x: midX + 3.2, y: fy(y0 + sign * 1.2) + 1, fill: stroke, "font-size": 2.8 }, lp));
    }
  };
  if (w.side === "other") drawSide(false);
  else if (w.side === "both") { drawSide(true); drawSide(false); }
  else drawSide(true);

  if (w.tailNote) {
    const dirX = refEnd.x < elbow.x ? -1 : 1;
    g.appendChild(svgEl("polyline", {
      points: `${refEnd.x + dirX * 3},${fy(refEnd.y + 2.5)} ${refEnd.x},${fy(refEnd.y)} ${refEnd.x + dirX * 3},${fy(refEnd.y - 2.5)}`,
      fill: "none", stroke, "stroke-width": 0.28,
    }));
    g.appendChild(svgEl("text", {
      x: refEnd.x + dirX * 3.6, y: fy(refEnd.y) + 1, fill: stroke, "font-size": 2.8,
      "text-anchor": dirX < 0 ? "end" : "start",
    }, w.tailNote));
  }
  return g;
}

function buildHoleCalloutGroup(hc: DrawingHoleCallout, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "holeCallout", "data-id": hc.id, cursor: "move" });
  const stroke = sel ? COLOR_SELECT : COLOR_INK;
  const txt = hc.overrideText || hc.text || `Ø${hc.diameter}`;
  g.appendChild(svgEl("polyline", {
    points: `${hc.anchor.x},${fy(hc.anchor.y)} ${hc.elbow.x},${fy(hc.elbow.y)} ${hc.textPos.x},${fy(hc.textPos.y)}`,
    fill: "none", stroke, "stroke-width": 0.24,
  }));
  const ap = arrowPts(hc.elbow.x, fy(hc.elbow.y), hc.anchor.x, fy(hc.anchor.y));
  if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke }));
  const isLeft = hc.textPos.x < hc.elbow.x;
  g.appendChild(svgEl("text", {
    x: hc.textPos.x + (isLeft ? -1 : 1), y: fy(hc.textPos.y) - 0.8,
    fill: stroke, "font-size": 3.2, "text-anchor": isLeft ? "end" : "start",
  }, txt));
  return g;
}

function buildHoleTableGroup(ht: DrawingHoleTable, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "holeTable", "data-id": ht.id, cursor: "move" });
  const stroke = sel ? COLOR_SELECT : COLOR_INK;
  // Origin datum axes on view
  const o = ht.origin;
  g.appendChild(svgEl("line", { x1: o.x, y1: fy(o.y), x2: o.x + 10, y2: fy(o.y), stroke, "stroke-width": 0.3 }));
  g.appendChild(svgEl("line", { x1: o.x, y1: fy(o.y), x2: o.x, y2: fy(o.y + 10), stroke, "stroke-width": 0.3 }));
  const axX = arrowPts(o.x, fy(o.y), o.x + 10, fy(o.y), 2.5, 0.8);
  const axY = arrowPts(o.x, fy(o.y), o.x, fy(o.y + 10), 2.5, 0.8);
  if (axX) g.appendChild(svgEl("polygon", { points: axX, fill: stroke }));
  if (axY) g.appendChild(svgEl("polygon", { points: axY, fill: stroke }));
  g.appendChild(svgEl("text", { x: o.x - 2, y: fy(o.y) + 3.2, fill: stroke, "font-size": 2.6 }, ht.originLabel || "0,0"));

  for (const row of ht.rows ?? []) {
    g.appendChild(svgEl("text", {
      x: row.centerSheet.x + 2, y: fy(row.centerSheet.y) - 2,
      fill: "#1d4ed8", "font-size": 2.8, "font-weight": "bold",
    }, row.tag));
  }

  const colW = [16, 20, 20, 48];
  const headers = ["标签", "X", "Y", "尺寸"];
  const totalW = colW.reduce((a, b) => a + b, 0);
  const rowH = 6.5;
  const rows = ht.rows ?? [];
  const nRows = rows.length + (ht.showHeader ? 1 : 0);
  const topY = fy(ht.pos.y);
  const leftX = ht.pos.x;

  g.appendChild(svgEl("rect", {
    x: leftX, y: topY, width: totalW, height: nRows * rowH,
    fill: sel ? "#f2f8ff" : "#ffffff", stroke, "stroke-width": sel ? 0.65 : 0.45,
  }));
  let curRow = 0;
  if (ht.showHeader) {
    let cx = leftX;
    for (let i = 0; i < headers.length; i++) {
      g.appendChild(svgEl("text", {
        x: cx + colW[i]! * 0.5, y: topY + rowH * 0.7,
        fill: stroke, "font-size": 2.8, "font-weight": "bold", "text-anchor": "middle",
      }, headers[i]!));
      cx += colW[i]!;
    }
    curRow++;
    g.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.4 }));
  }
  for (const row of rows) {
    const vals = [row.tag, String(Math.round(row.x * 100) / 100), String(Math.round(row.y * 100) / 100), row.size];
    let cx = leftX;
    for (let i = 0; i < vals.length; i++) {
      g.appendChild(svgEl("text", {
        x: cx + colW[i]! * 0.5, y: topY + curRow * rowH + rowH * 0.7,
        fill: stroke, "font-size": 2.6, "text-anchor": "middle",
      }, vals[i]!));
      cx += colW[i]!;
    }
    curRow++;
    if (curRow < nRows) {
      g.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.25 }));
    }
  }
  let cx = leftX;
  for (let i = 0; i + 1 < colW.length; i++) {
    cx += colW[i]!;
    g.appendChild(svgEl("line", { x1: cx, y1: topY, x2: cx, y2: topY + nRows * rowH, stroke, "stroke-width": 0.25 }));
  }
  return g;
}

function buildRevisionTableGroup(rt: DrawingRevisionTable, fy: (y: number) => number, sel: boolean): SVGGElement {
  const g = svgEl("g", { "data-kind": "revisionTable", "data-id": rt.id, cursor: "move" });
  const stroke = sel ? COLOR_SELECT : COLOR_INK;
  const colW = [14, 14, 52, 24, 22];
  const headers = ["区域", "版本", "说明", "日期", "批准"];
  const totalW = colW.reduce((a, b) => a + b, 0);
  const rowH = 6.5;
  const rows = rt.rows ?? [];
  const nRows = rows.length + (rt.showHeader ? 1 : 0);
  const topY = fy(rt.pos.y);
  const leftX = rt.pos.x;

  g.appendChild(svgEl("rect", {
    x: leftX, y: topY, width: totalW, height: nRows * rowH,
    fill: sel ? "#f2f8ff" : "#ffffff", stroke, "stroke-width": sel ? 0.65 : 0.45,
  }));
  let curRow = 0;
  if (rt.showHeader) {
    let cx = leftX;
    for (let i = 0; i < headers.length; i++) {
      g.appendChild(svgEl("text", {
        x: cx + colW[i]! * 0.5, y: topY + rowH * 0.7,
        fill: stroke, "font-size": 2.8, "font-weight": "bold", "text-anchor": "middle",
      }, headers[i]!));
      cx += colW[i]!;
    }
    curRow++;
    g.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.4 }));
  }
  for (const row of rows) {
    const vals = [row.zone || "", row.rev, row.description, row.date, row.approved || ""];
    let cx = leftX;
    for (let i = 0; i < vals.length; i++) {
      g.appendChild(svgEl("text", {
        x: cx + colW[i]! * 0.5, y: topY + curRow * rowH + rowH * 0.7,
        fill: stroke, "font-size": 2.6, "text-anchor": "middle",
      }, vals[i]!));
      cx += colW[i]!;
    }
    curRow++;
    if (curRow < nRows) {
      g.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.25 }));
    }
  }
  let cx = leftX;
  for (let i = 0; i + 1 < colW.length; i++) {
    cx += colW[i]!;
    g.appendChild(svgEl("line", { x1: cx, y1: topY, x2: cx, y2: topY + nRows * rowH, stroke, "stroke-width": 0.25 }));
  }
  return g;
}
