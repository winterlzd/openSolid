import { describe, expect, test } from "bun:test";
import {
  closestPointOnSegment2D,
  computeRayAxisParam,
  nearestPointOnSquareEdge,
  sectionPlaneNormal,
  snapSectionOffset,
} from "../src/section_math";

describe("section_math", () => {
  test("sectionPlaneNormal returns expected unit normals including Left", () => {
    expect(sectionPlaneNormal("Front")).toEqual({ x: 0, y: 0, z: 1 });
    expect(sectionPlaneNormal("Top")).toEqual({ x: 0, y: 1, z: 0 });
    expect(sectionPlaneNormal("Right")).toEqual({ x: 1, y: 0, z: 0 });
    expect(sectionPlaneNormal("Left")).toEqual({ x: -1, y: 0, z: 0 });
  });

  test("computeRayAxisParam solves exact 1:1 perspective ray along Right and Left normals", () => {
    const len = Math.hypot(25, 100);
    const rayDir = { x: 25 / len, y: 0, z: -100 / len };
    // Right (+X): ray from (0,0,100) through (25,0,0) -> t = +25
    const tRight = computeRayAxisParam(
      { x: 0, y: 0, z: 100 },
      rayDir,
      { x: 0, y: 0, z: 0 },
      sectionPlaneNormal("Right"),
      true,
    );
    expect(tRight).not.toBeNull();
    expect(tRight!).toBeCloseTo(25, 6);

    // Left (-X): same ray hits x = +25 which is -25 along (-1,0,0)
    const tLeft = computeRayAxisParam(
      { x: 0, y: 0, z: 100 },
      rayDir,
      { x: 0, y: 0, z: 0 },
      sectionPlaneNormal("Left"),
      true,
    );
    expect(tLeft).not.toBeNull();
    expect(tLeft!).toBeCloseTo(-25, 6);
  });

  test("computeRayAxisParam handles orthographic rays and returns null when parallel or behind camera", () => {
    const tOrtho = computeRayAxisParam(
      { x: 12.5, y: 40, z: 100 },
      { x: 0, y: 0, z: -1 },
      { x: 0, y: 0, z: 0 },
      { x: 1, y: 0, z: 0 },
      false,
    );
    expect(tOrtho).toBeCloseTo(12.5, 6);

    // Parallel ray looking straight down section normal
    const tParallel = computeRayAxisParam(
      { x: 0, y: 0, z: 100 },
      { x: 0, y: 0, z: -1 },
      { x: 0, y: 0, z: 0 },
      { x: 0, y: 0, z: 1 },
      true,
    );
    expect(tParallel).toBeNull();

    // Closest point behind perspective camera
    const tBehind = computeRayAxisParam(
      { x: 0, y: 0, z: 100 },
      { x: 0, y: 0, z: 1 },
      { x: 0, y: 0, z: 0 },
      { x: 1, y: 0, z: 0 },
      true,
    );
    expect(tBehind).toBeNull();
  });

  test("closestPointOnSegment2D measures distance and clamps parameter u", () => {
    const mid = closestPointOnSegment2D(50, 15, 0, 10, 100, 10);
    expect(mid.dist).toBeCloseTo(5, 6);
    expect(mid.u).toBeCloseTo(0.5, 6);

    const pastEnd = closestPointOnSegment2D(120, 10, 0, 10, 100, 10);
    expect(pastEnd.dist).toBeCloseTo(20, 6);
    expect(pastEnd.u).toBe(1);
  });

  test("nearestPointOnSquareEdge snaps interior point to closest border edge", () => {
    expect(nearestPointOnSquareEdge(42, 10, 50)).toEqual({ u: 50, v: 10 });
    expect(nearestPointOnSquareEdge(-45, 5, 50)).toEqual({ u: -50, v: 5 });
    expect(nearestPointOnSquareEdge(5, 48, 50)).toEqual({ u: 5, v: 50 });
    expect(nearestPointOnSquareEdge(-2, -49, 50)).toEqual({ u: -2, v: -50 });
  });

  test("snapSectionOffset adapts precision to camera distance and avoids -0", () => {
    expect(snapSectionOffset(12.34, 150)).toBe(12.3);
    expect(snapSectionOffset(12.346, 20)).toBe(12.35);
    expect(Object.is(snapSectionOffset(-0.001, 150), -0)).toBe(false);
    expect(snapSectionOffset(-0.001, 150)).toBe(0);
  });
});
