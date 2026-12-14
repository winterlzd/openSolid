import { expect,test } from "bun:test";
import { curveIntersections, tangentContacts } from "../src/sketch_snaps";
import type { Entity } from "../src/mygo";

const arc: Entity = { id:"a", kind:"arc", pts:[{x:0,y:0},{x:50,y:0},{x:0,y:50}] };
const circle: Entity = { id:"c", kind:"circle", pts:[{x:60,y:0}], radius:50 };

test("two circles give two crossings, clipped by the finite arc and its sweep", () => {
  const full: Entity = {id:"a",kind:"circle",pts:[{x:0,y:0}],radius:50};
  const pair = curveIntersections(full,circle);
  expect(pair).toHaveLength(2);
  expect(pair).toContainEqual({x:30,y:-40});
  expect(pair).toContainEqual({x:30,y:40});
  expect(curveIntersections(arc,circle)).toEqual([{x:30,y:40}]);
  expect(curveIntersections(circle,{...arc,cw:true})).toEqual([{x:30,y:-40}]);
  expect(curveIntersections(full,full)).toEqual([]);
});

test("tangencies and intersections are bounded by the arc and segment endpoints", () => {
  const line: Entity = {id:"l",kind:"line",pts:[{x:-80,y:50},{x:50,y:50}]};
  expect(curveIntersections(arc,line)).toEqual([{x:0,y:50}]);
  expect(curveIntersections(line,circle)).toEqual([]);
  expect(curveIntersections({...line,pts:[{x:-80,y:-10},{x:80,y:-10}]},arc)).toEqual([]);
  expect(tangentContacts({x:100,y:0},arc)).toHaveLength(1);
  expect(tangentContacts({x:5,y:6},arc)).toEqual([]);
});
