import type { Constraint3DKind, ConstraintKind } from "./mygo";

type SketchRelation = Exclude<ConstraintKind, "distance" | "radius" | "diameter" | "angle" | "arcLength">;
type Sketch3DRelation = Exclude<Constraint3DKind, "distance_3d" | "angle_3d" | "radius_3d">;

const line = (d: string) => `<path d="${d}"/>`;
const circle = (x: number, y: number, r: number) => `<circle cx="${x}" cy="${y}" r="${r}"/>`;
const dot = (x: number, y: number) => `<circle cx="${x}" cy="${y}" r="2.4" fill="#389568" stroke="none"/>`;

const planar = {
  coincident: ["重合", line("M12 3v4m0 10v4M3 12h4m10 0h4") + circle(12, 12, 5) + dot(12, 12)],
  horizontal: ["水平", line("M3 12h18")],
  vertical: ["竖直", line("M12 3v18")],
  parallel: ["平行", line("M4 18 13 5m-2 14 9-13")],
  perpendicular: ["垂直", line("M4 18h16M12 18V5")],
  tangent: ["相切", circle(12, 9, 6) + line("M3 15h18") + dot(12, 15)],
  concentric: ["同心", circle(12, 12, 8) + circle(12, 12, 4)],
  coradial: ["同心且等半径", circle(12, 12, 8) + line("M8 10h8m-8 4h8")],
  equal: ["相等", line("M4 9h16M4 15h16")],
  midpoint: ["中点", line("M3 12h18m-9-6v3m0 6v3") + dot(12, 12)],
  pointOnLine: ["点在线上", line("M5 19 19 5") + dot(12, 12)],
  pointOnCircle: ["点在圆上", circle(11, 13, 7) + dot(16, 8)],
  symmetric: ["对称", line("M12 3v3m0 3v2m0 3v2m0 3v2M8 7l-5 5 5 5m8-10 5 5-5 5")],
  fixed: ["固定", line("M8 10V7a4 4 0 0 1 8 0v3m-10 0h12v10H6zm6 4v2")],
  equalRadius: ["等半径", line("M3 17a8 8 0 0 1 8-8M3 17l6-6m4 2h7m-7 4h7")],
  collinear: ["共线", line("M3 17l6-3m3-2 1-.5m2-1 6-3")],
  pierce: ["穿透", line("M7 8h14l-4 9H3zm5-5v5m0 7v7") + dot(12, 12)],
} satisfies Record<SketchRelation, [string, string]>;

const spatial = {
  along_x: ["沿 X", line("M3 18h18m-4-3 4 3-4 3M8 4l6 8m0-8-6 8")],
  along_y: ["沿 Y", line("M6 21V3m-3 4 3-4 3 4m3 0 3 4 3-4m-3 4v5")],
  along_z: ["沿 Z", line("m4 19 15-8m-5-1 5 1-2 5M5 4h7l-7 7h7")],
  coincident_3d: planar.coincident,
  perpendicular_3d: planar.perpendicular,
  parallel_3d: planar.parallel,
  equal_3d: planar.equal,
  fixed_3d: planar.fixed,
} satisfies Record<Sketch3DRelation, [string, string]>;

const relations: Record<string, [string, string]> = { ...planar, ...spatial };

export function relationIconName(kind: string): string {
  return `relation:${kind}`;
}

export function relationLabel(kind: string): string {
  return Object.hasOwn(relations, kind) ? relations[kind]![0] : kind;
}

export const RELATION_ICONS = Object.fromEntries(Object.entries(relations).map(([kind, [, shape]]) => [
  relationIconName(kind),
  `<g fill="none" stroke="#389568" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">${shape}</g>`,
]));

export function relationIcon(kind: string): string {
  const glyph = RELATION_ICONS[relationIconName(kind)];
  return glyph ? `<svg viewBox="0 0 24 24" aria-hidden="true">${glyph.replaceAll("#389568", "currentColor")}</svg>` : "";
}

export function relationBadge(kind: string): string {
  const svg = relationIcon(kind);
  return svg ? `<span class="rel-glyph" aria-hidden="true">${svg}</span>` : "";
}
