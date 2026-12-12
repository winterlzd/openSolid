import { expect, test } from "bun:test";
import { dimensionText } from "../src/sketch";
import { dimensionLabel, fromUserUnit, isSketchDimension, toUserUnit } from "../src/ui";
import type { Constraint } from "../src/mygo";

const dimension = (kind: string, value: number) => ({ id:"d", kind, value, driving:true }) as Constraint;

test("small nonzero radius survives sketch labels and unit field round trips", () => {
  const radius = dimension("radius", 0.000095);
  expect(dimensionText(radius)).toBe("R0.000095");
  expect(dimensionLabel(radius)).toBe("R0.000095 mm");
  for (const unit of ["MMGS", "CGS", "MKS", "IPS"] as const) {
    const shown = toUserUnit(-0.000095, unit);
    expect(shown).toBeLessThan(0);
    expect(fromUserUnit(shown,unit)).toBeCloseTo(-0.000095, 9);
  }
  expect(dimensionText(dimension("diameter",10))).toBe("⌀10");
  expect(dimensionLabel(dimension("angle", 0.0003))).toBe("0.0003°");
});

test("arc lengths participate in the repair list, geometric relations have no mode toggle", () => {
  for (const kind of ["distance","angle","radius","diameter","arcLength"])
    expect(isSketchDimension(dimension(kind,2))).toBeTrue();
  for (const kind of ["tangent","equalRadius","coincident","fixed"])
    expect(isSketchDimension(dimension(kind,0))).toBeFalse();
});
