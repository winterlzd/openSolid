import type { ProfileCell, SketchView } from "./mygo";
import * as THREE from "three";

// The CAD kernel already knows containment. Testing the first sampled
// vertex against another display polygon can misclassify a narrow annulus.
export function defaultCut(cells: ProfileCell[]) {
  const parents = new Set(cells.flatMap(c => c.parentId ? [c.parentId] : []));
  if (!parents.size) return undefined;
  return cells.filter(c => !parents.has(c.id)).map(c => c.id);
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
