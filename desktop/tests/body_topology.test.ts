import { expect, test } from "bun:test";
import { buildBodyTopology } from "../src/body_topology";
import type { BodyViewEx } from "../src/viewport";

const a = {x: 0, y: 0, z: 0}, b = {x: 1, y: 0, z: 0};
const up = {x: 0, y: 0, z: 1};

function square(dz = 0): BodyViewEx {
  return {
    id:"square", area:1, volume:0, triangles:2,
    positions:[0,0,0, 1,0,0, 1,1,0, 0,0,0, 1,1,0, 0,1,dz],
    normals:[], edges:[],
  };
}

test("kernel order, labels, normals and boundaries agree in parts and assemblies", () => {
  const body = square();
  body.normals = [0,0,1, 0,0,1, 0,0,1, 0,1,0, 0,1,0, 0,1,0];
  body.faceGroups = [1,0].map(t => ({
    center:b, normal:up, origin:a, planar:true, triStart:t, triCount:1, faceId:1-t, topoId:"face"+t,
  }));
  body.edgeGroups = [{a, b, edgeId:2, topoId:"edge2", convex:true, pts:[a,{x:.5,y:0,z:0},b]}];
  for (const part of [true,false]) {
    const data = buildBodyTopology(body,part);
    expect(Array.from(data.triToFace)).toEqual([1,0]);
    expect(Array.from(data.smoothNormals)).toEqual(body.normals);
    expect(data.faceGroups[0]?.positions.buffer).toBe(data.positions.buffer);
    expect(Array.from(data.faceGroups[0]!.positions)).toEqual(body.positions.slice(9));
    expect(data.faceGroups[1]?.topoId).toBe("face0");
    expect(data.edgeSegments.map(e=>e.topoId)).toEqual(["edge2","edge2"]);
    expect(data.vertices).toEqual([a,b]);
    expect(data.sharpPositions).toEqual([0,0,0,.5,0,0, .5,0,0,1,0,0]);
    expect(data.smoothEdges.length).toBe(0);
  }
});

test("legacy mesh welds vertices across triangles without exposing planar diagonals", () => {
  const body = square();
  body.positions[9] = -.000001;
  for (const part of [true,false]) {
    const data = buildBodyTopology(body,part);
    expect(Array.from(data.triToFace)).toEqual([0,0]);
    expect(data.faceGroups[0]?.center.x).toBeCloseTo(.5,5);
    expect(data.faceGroups[0]?.center.y).toBeCloseTo(.5,5);
    expect(data.faceGroups[0]?.normal.z).toBeCloseTo(1,5);
    expect(data.vertices.length).toBe(4);
    expect(data.edgeSegments.length).toBe(4);
    expect(data.smoothEdges.length).toBe(0);
    expect(Array.from(data.smoothNormals)).toEqual(Array(6).fill([0,0,1]).flat());
  }
});

test("distinct vertices with the same int32 hash remain separate", () => {
  const body = square();
  for (let i=9; i<body.positions.length; i+=3) body.positions[i]! -= 2 ** 32 / 1e4;
  const data = buildBodyTopology(body);
  expect(data.vertices.length).toBe(6);
  expect(data.edgeSegments.length).toBe(6);
  expect(Array.from(data.triToFace)).toEqual([0,1]);
});

test("shallow dihedrals get a dynamic silhouette, sharp creases keep split normals", () => {
  const shallow = square(.1);
  expect(buildBodyTopology(shallow,true).smoothEdges.length).toBe(1);
  expect(buildBodyTopology(shallow,false).smoothEdges.length).toBe(0);
  const data = buildBodyTopology(square(1));
  expect(data.edgeSegments.length).toBe(5);
  expect(data.smoothEdges.length).toBe(0);
  expect(Array.from(data.triToFace)).toEqual([0,1]);
  expect(data.smoothNormals[2]).toBe(1);
  expect(data.smoothNormals[11]).toBeCloseTo(1/Math.sqrt(3));
  expect(buildBodyTopology({...square(), positions:[]}).smoothNormals.length).toBe(0);
});

test("flush boss spans share one highlight but keep distinct support IDs and pick ranges", () => {
  const body = square();
  body.faceGroups = [0,1].map(t => ({
    center:b, normal:up, origin:a, planar:true, triStart:t, triCount:1,
    faceId:t, topoId:"face"+t, planarRegion:"face0",
  }));
  for (const part of [true,false]) {
    const data = buildBodyTopology(body,part);
    const [first,second] = data.faceGroups;
    expect(Array.from(data.triToFace)).toEqual([0,1]);
    expect(second?.topoId).toBe("face1");
    expect(second?.positions.length).toBe(9);
    expect(first?.regionPositions).toBe(second?.regionPositions);
    expect(Array.from(first!.regionPositions!)).toEqual(body.positions);
  }
});
