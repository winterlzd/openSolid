import { expect, test } from "bun:test";
import { boundaryVertices } from "../src/selection_topology";

const a = {x: 4,y: 3,z: 0}, b = {x: 2,y: 3,z: 0}, c = {x: 2,y: 5,z: 0};
test("only open edge end points survive tessellation and seam filtering", () => {
  const circle = {curveKind:"circle",a,b,pts:[a,c,b]};
  expect(boundaryVertices([circle,{curveKind:"polyline",a,b,closed:true}])).toEqual([]);
  expect(boundaryVertices([circle, {a,b,curveKind:"line"},{start:b,end:c,curveKind:"arc"}])).toEqual([a,b,c]);
});
