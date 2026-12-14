import type { ProfileCell, SketchView, Vec2 } from "./mygo";
import * as THREE from "three";

export function insideLoop(p: Vec2, loop: Vec2[]) {
  let inside = false;
  for (let i = 0, j = loop.length - 1; i < loop.length; j = i++) {
    const a = loop[i]!, b = loop[j]!;
    if ((a.y > p.y) !== (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x) inside = !inside;
  }
  return inside;
}

export function cellAt(cells: ProfileCell[], point: Vec2) {
  let hit: ProfileCell | undefined;
  for (const c of cells) {
    if ((!hit || c.depth > hit.depth) && insideLoop(point, c.outer)) hit = c;
  }
  return hit;
}

// Omitted IDs preserve legacy alternating fill and follow new loops on rebuild.
export function defaultCut(cells: ProfileCell[]) {
  if (!cells.some(c => c.depth > 0)) return undefined;
  return cells.filter(c => !cells.some(child => child.depth === c.depth + 1 &&
    insideLoop(child.outer[0]!, c.outer))).map(c => c.id);
}

export function selectedCells(sk: SketchView, ids?: string[]) {
  return ids ?? (sk.contours ?? []).filter(c => c.depth % 2 === 0).map(c => c.id);
}

export function sketchPlane(sk: SketchView) {
  const p = sk.plane;
  const normal = new THREE.Vector3().crossVectors(p.xdir, p.ydir).normalize();
  return new THREE.Plane().setFromNormalAndCoplanarPoint(normal, new THREE.Vector3().copy(p.origin));
}

export function coplanar(a: SketchView, b: SketchView) {
  const plane = sketchPlane(a);
  return Math.abs(plane.normal.dot(sketchPlane(b).normal)) >= 1-1e-9 &&
    Math.abs(plane.distanceToPoint(new THREE.Vector3().copy(b.plane.origin))) <= 1e-6;
}

export function regionPatch(sketches: SketchView[], primary: string, ids: string[]) {
  const profileSketchIds = sketches.filter(s => s.id !== primary &&
    s.contours?.some(c => ids.includes(c.id))).map(s => s.id);
  return { contourIds: ids, profileSketchIds };
}

// Keep the primary sketch pickable even when consumed by a prior feature.
export function pickableProfiles(sketches: SketchView[], primary: string, extras?: string[]) {
  const base = sketches.find(s => s.id === primary);
  if (!base) return [];
  return [base, ...sketches.filter(s => s !== base && s.contours?.length &&
    (s.visible || extras?.includes(s.id)) && coplanar(base,s))];
}
