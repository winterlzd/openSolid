import { expect, test } from "bun:test";
import { edgePosition, positionFields } from "../src/datum_position";
import type { DatumInput } from "../src/mygo";
import { fromUserUnit } from "../src/ui_values";

const point: DatumInput = {kind:"edge", edgeId:"e", pos:{x:0,y:0,z:0},fraction:0.25};

test("switching length rules retains physical position or distance", () => {
  const end = {...point,...positionFields(point,"end",40)};
  expect(edgePosition(end)).toBe("end");
  expect(end.fraction).toBeUndefined();
  expect(end.distance).toBe(30);
  expect(positionFields(end,"fraction",40)).toEqual({fraction:.25});
  const start = {...end,...positionFields(end,"start",40)};
  expect(edgePosition(start)).toBe("start");
  expect(start.distance).toBe(30);
  expect(positionFields(start,"fraction",40)).toEqual({fraction:.75});
  expect(positionFields({...point,fraction:0},"start",10).distance).toBe(5);
  expect(positionFields({...point,fraction:1},"end",10).distance).toBe(5);
  expect(positionFields({...point,fraction:1},"end").distance).toBe(1);
});

test("unit changes preserve mm, invalidated lengths never introduce an endpoint", () => {
  const inch = {...point,...positionFields(point,"end",50.8), distance:fromUserUnit(1,"IPS")};
  expect(positionFields(inch,"fraction",50.8).fraction).toBeCloseTo(.5,10);
  expect(positionFields(inch,"fraction",10).fraction).toBe(.5);
  expect(positionFields(inch,"start",10).distance).toBeCloseTo(25.4,10);
});
