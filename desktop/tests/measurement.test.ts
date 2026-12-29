import { expect, test } from "bun:test";
import { measurementFields, measurementRows, sameMeasureTarget, worldPoint, worldWitnesses } from "../src/measurement";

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

test("local mass center returns to world coordinates with an inclined basis", () => {
  const c = Math.SQRT1_2;
  const local = {x:3,y:-4,z:2};
  const point = worldPoint(local, {pos:{x:12,y:2,z:9}, xdir:{x:c,y:0,z:c}, ydir:{x:0,y:1,z:0}});
  expect(point.x).toBeCloseTo(12+c, 10);
  expect(point.y).toBe(-2);
  expect(point.z).toBeCloseTo(9+5*c, 10);
  expect(worldPoint(local)).toEqual(local);
});

test("rotated translated measurement witnesses stay on the model", () => {
  expect(worldWitnesses([{x:30,y:0,z:0},{x:4,y:5,z:-12}],{
    pos:{x:0,y:-30,z:12},xdir:{x:0,y:1,z:0},ydir:{x:-1,y:0,z:0},
  })).toEqual([{x:0,y:0,z:12},{x:-5,y:-26,z:0}]);
});

test("measurement choices distinguish paths, modes and round geometry", () => {
  const p = {x:0,y:0,z:0};
  const pin = {kind:"face",componentId:"c3/c2",face:{topoId:"cyl",surfaceKind:"cylinder" as const,point:p,normal:{...p,z:1}}};
  const next = {...pin, componentId:"pat6:c3:1:0/c2"};
  expect(sameMeasureTarget(pin,next)).toBe(false);
  expect(sameMeasureTarget(pin,{...pin,mode:"axis",point:{...p,z:1}})).toBe(true);
  const a = {label:"A",ref:pin};
  const b = {label:"B",ref:next};
  expect(measurementRows([a])[0]?.mode).toBe("geometry");
  expect(measurementRows([a,b]).map(r=>r.mode)).toEqual(["axis","axis"]);
  const rim = {kind:"edge", edge:{topoId:"rim",curveKind:"circle",a:p,b:p}};
  expect(measurementRows([{label:"A",ref:rim}])[0]?.options.map(o=>o.id)).toEqual(["geometry","center","axis"]);
  const dim = measurementFields({kind:"axis-axis",label:"间距",distance:105,dy:1.42e-15,dz:0.000004,angle:0});
  expect(dim).toMatchObject({distance:105,dy:0,dz:0.000004,angle:0});
});

test("elliptic section modes require live topology and distinguish the normal from a cone axis", () => {
  const p = {x:0,y:0,z:0};
  for (const curveKind of ["ellipse","ellipseArc"]) {
    const edge = {curveKind, topoId:"section", a:p, b:{...p,x:2}};
    const [row] = measurementRows([{label:"A",ref:{kind:"edge",edge}}]);
    expect(row?.mode).toBe("geometry");
    expect(row?.options.map(o=>o.id)).toEqual(["geometry","center","axis","trimmed"]);
    expect(row?.options[2]?.label).toBe("截面法轴");
    const [unresolved] = measurementRows([{label:"A",ref:{kind:"edge",edge:{...edge,topoId:""}}}]);
    expect(unresolved?.options.map(o=>o.id)).toEqual(["geometry"]);
  }
});
