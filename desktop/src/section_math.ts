import type { Vec3 } from "./mygo";

export type SectionPresetPlane = "Front" | "Top" | "Right" | "Left";
export type SectionPlaneKey = SectionPresetPlane | "custom";

/** Returns the outward unit normal for a standard section preset plane. */
export function sectionPlaneNormal(plane: SectionPresetPlane): Vec3 {
  switch (plane) {
    case "Top":
      return { x: 0, y: 1, z: 0 };
    case "Right":
      return { x: 1, y: 0, z: 0 };
    case "Left":
      return { x: -1, y: 0, z: 0 };
    case "Front":
    default:
      return { x: 0, y: 0, z: 1 };
  }
}

/**
 * Closest-point parameter t along line L(t) = lineOrigin + t * lineDir
 * to ray R(s) = rayOrigin + s * rayDir (both directions must be unit vectors).
 * Returns null if the ray is nearly parallel to the line (denom <= 0.04) or
 * when requirePositiveRayS is true and the closest point lies behind the camera.
 */
export function computeRayAxisParam(
  rayOrigin: Vec3,
  rayDir: Vec3,
  lineOrigin: Vec3,
  lineDir: Vec3,
  requirePositiveRayS: boolean,
): number | null {
  const w0x = rayOrigin.x - lineOrigin.x;
  const w0y = rayOrigin.y - lineOrigin.y;
  const w0z = rayOrigin.z - lineOrigin.z;
  const b = rayDir.x * lineDir.x + rayDir.y * lineDir.y + rayDir.z * lineDir.z;
  const denom = 1 - b * b;
  if (denom <= 0.04) return null;
  const d = rayDir.x * w0x + rayDir.y * w0y + rayDir.z * w0z;
  const e = lineDir.x * w0x + lineDir.y * w0y + lineDir.z * w0z;
  const t = (e - b * d) / denom;
  if (!Number.isFinite(t)) return null;
  if (requirePositiveRayS) {
    const s = b * t - d;
    if (s <= 0.01) return null;
  }
  return t;
}

/**
 * Snaps a raw section offset delta to a clean increment based on camera distance,
 * clamped to a safe world range.
 */
export function snapSectionOffset(rawOffset: number, cameraDistance: number): number {
  const scale = cameraDistance < 30 ? 100 : 10;
  const snapped = Math.round(rawOffset * scale) / scale;
  const clamped = Math.max(-100000, Math.min(100000, snapped));
  return Object.is(clamped, -0) ? 0 : clamped;
}

/**
 * Projects a 2D point (px, py) onto segment (ax, ay)-(bx, by), returning
 * both the Euclidean distance and clamped parameter u in [0, 1].
 */
export function closestPointOnSegment2D(
  px: number,
  py: number,
  ax: number,
  ay: number,
  bx: number,
  by: number,
): { dist: number; u: number } {
  const vx = bx - ax;
  const vy = by - ay;
  const lenSq = vx * vx + vy * vy;
  const u = lenSq > 1e-8 ? Math.max(0, Math.min(1, ((px - ax) * vx + (py - ay) * vy) / lenSq)) : 0;
  const cx = ax + vx * u;
  const cy = ay + vy * u;
  return { dist: Math.hypot(px - cx, py - cy), u };
}

/**
 * Maps a local (u, v) coordinate inside (or near) a centered square [-half, half]^2
 * onto the closest point on the square's perimeter.
 */
export function nearestPointOnSquareEdge(u: number, v: number, half: number): { u: number; v: number } {
  const cu = Math.max(-half, Math.min(half, u));
  const cv = Math.max(-half, Math.min(half, v));
  const duPos = half - cu;
  const duNeg = cu + half;
  const dvPos = half - cv;
  const dvNeg = cv + half;
  const m = Math.min(duPos, duNeg, dvPos, dvNeg);
  if (m === duPos) return { u: half, v: cv };
  if (m === duNeg) return { u: -half, v: cv };
  if (m === dvPos) return { u: cu, v: half };
  return { u: cu, v: -half };
}
