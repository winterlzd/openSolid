import type { Plane } from "./mygo";
import type { SectionPresetPlane } from "./section_math";
import { gbViewsEnabled } from "./settings";

export type StandardPlaneID = SectionPresetPlane;

export function sidePlane(): "Left" | "Right" {
  return gbViewsEnabled() ? "Left" : "Right";
}

export function sideView(): "left" | "right" {
  return gbViewsEnabled() ? "left" : "right";
}

export function sideLabel(): string {
  return gbViewsEnabled() ? "左视" : "右视";
}

export function standardPlanes(): StandardPlaneID[] {
  return ["Front", "Top", sidePlane()];
}

export function isStandardPlane(key: string | undefined): key is StandardPlaneID {
  return key === "Front" || key === "Top" || key === "Left" || key === "Right";
}

export function planeName(key: string): string {
  switch (key) {
    case "Front": return "前视基准面";
    case "Top": return "上视基准面";
    case "Right": return "右视基准面";
    case "Left": return "左视基准面";
    default: return key;
  }
}

// Matches cad.StandardPlane. Never reinterpret a stored support ID.
export function standardPlane(key: StandardPlaneID): Plane {
  const origin = { x: 0, y: 0, z: 0 };
  const ydir = { x: 0, y: 1, z: 0 };
  const xdir = { x: 1, y: 0, z: 0 };
  switch (key) {
    case "Front": return { origin, xdir, ydir };
    case "Top": return { origin, xdir, ydir: { x: 0, y: 0, z: -1 } };
    default: return { origin, xdir: { x: 0, y: 0, z: key === "Left" ? 1 : -1 }, ydir };
  }
}
