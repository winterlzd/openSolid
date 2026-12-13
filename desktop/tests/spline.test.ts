import { describe, expect, test } from "bun:test";
import { sampleSpline } from "../src/spline";

const fit = [[0, 0], [3, 0], [20, 40], [2, 37], [0, 32]].map(([x, y]) => ({ x: x!, y: y! }));

describe("centripetal fit point display", () => {
  // Independent values from cad.sampleSpline at 12 samples per interval.
  for (const closed of [false, true]) {
    test(closed ? "cyclic seam" : "mirrored ends", () => {
      const p = sampleSpline(fit, closed);
      expect(p.length).toBe(closed ? 61 : 49);
      fit.forEach((point, i) => expect(p[12 * i]).toEqual(point));
      expect(p.at(-1)).toEqual(closed ? fit[0] : fit.at(-1));
      expect(p[6]!.x).toBeCloseTo(closed ? 1.37395914008862 : 1.46186378195672, 10);
      expect(p[6]!.y).toBeCloseTo(closed ? -0.560412105535661 : -0.273316747403757, 10);
      expect(p[17]!.x).toBeCloseTo(12.2084867313698, 10);
      expect(p[17]!.y).toBeCloseTo(14.9180095539777, 10);
      expect(p[27]!.y).toBeCloseTo(41.0374361539541, 10);
      expect(p[44]!.y).toBeCloseTo(closed ? 34.1047952675988 : 33.7545466450087, 10);
      if (closed) expect(p[59]!.x).toBeCloseTo(-0.547264593504876, 10);
    });
  }

  test("coincident cursor and incomplete preview", () => {
    expect(sampleSpline(fit.slice(0, 2))).toEqual(fit.slice(0, 2));
    expect(sampleSpline([])).toEqual([]);
    const pending = sampleSpline([...fit, fit.at(-1)!]);
    expect(pending.every(p => Number.isFinite(p.x) && Number.isFinite(p.y))).toBe(true);
  });
});
