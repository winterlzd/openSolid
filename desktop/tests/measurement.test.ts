import { expect, test } from "bun:test";
import { measurementFields, worldWitnesses } from "../src/measurement";

test("distinguish zero distance from an undefined measurement", () => {
  expect(measurementFields({kind:"point",label:"A",center:{x:0,y:0,z:0},distance:0,area:0})).toEqual({summary:"A",position:{x:0,y:0,z:0}});
  const zero = measurementFields({kind:"distance",label:"0"});
  expect(zero.distance).toBe(0);
  expect(zero.angle).toBeUndefined();
  const arc = measurementFields({kind:"arc",label:"R",radius:12,center:{x:7,y:4,z:3},area:0});
  expect(arc.position?.x).toBe(7);
  expect(arc.radius).toBe(12);
  expect(arc.area).toBeUndefined();
});

test("rotated translated measurement witnesses stay on the model", () => {
  expect(worldWitnesses([{x:30,y:0,z:0},{x:4,y:5,z:-12}],{
    pos:{x:0,y:-30,z:12},xdir:{x:0,y:1,z:0},ydir:{x:-1,y:0,z:0},
  })).toEqual([{x:0,y:0,z:12},{x:-5,y:-26,z:0}]);
});
