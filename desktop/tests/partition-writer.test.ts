import { expect, test } from "bun:test";
import { parse } from "sldprt/src/parasolid/xt.js";
import { encodeSolid, encodePartition } from "../integrations/sldprt/partition-writer.js";
import { retainGeometry } from "../integrations/sldprt/retain-geometry.js";

const z = [0,0,1], origin = [0,0,0], x = [1,0,0];

function records(bytes: Uint8Array) {
  const result = parse(bytes,true);
  expect(result.error).toBeFalsy();
  expect(result.terminated).toBe(true);
  expect(result.unresolved).toHaveLength(0);
  return result.nodes as {index:number, type:number, values:Record<string,any>}[];
}

// Check the XT geometry records independently of a display tessellation.
test("revolved profiles and offset bases belong to the body and link back to the surface", () => {
  for (const pole of [false,true]) {
    const curve = {type:"bspline", degree:2, ctrl:[pole ? origin : x,[1,0,1],[1,0,2]],knots:[0,0,0,1,1,1]};
    const surfaces = [
      {type:"spun", curve, c:origin, a:z},
      {type:"swept", curve, d:[0,1,0]},
      {type:"offset", basis:{type:"plane",p:origin,n:z,x},d:.001},
    ];
    const faces = surfaces.map(surface => ({surface,sameSense:true,loops:[]}));
    const nodes = records(encodeSolid([{vertices:new Map(), edges:new Map(), faces}]));
    const value = (id:number) => nodes.find(n => n.index === id)!.values;
    const body = nodes.find(n=>n.type===12)!;
    const spun = nodes.find(n=>n.type===68)!.values;
    expect(spun.start_param).toBe(pole ? 0 : null);
    expect(spun.start).toEqual(pole ? origin : [null,null,null]);
    expect(spun.end_param).toBeNull();
    expect(spun.end).toEqual([null,null,null]);
    expect(body.values.boundary_curve).toBe(spun.profile);
    const deps = nodes.filter(n=>[60,67,68].includes(n.type));
    expect(deps).toHaveLength(3);
    for (const n of deps) {
      const id = n.values.profile ?? n.values.section ?? n.values.surface;
      const child = value(id);
      expect(child.owner).toBe(body.index);
      const ring = value(child.geometric_owner);
      expect(ring.owner).toBe(n.index);
      expect(ring.shared_geometry).toBe(id);
      expect(ring.next).toBe(child.geometric_owner);
      expect(ring.previous).toBe(child.geometric_owner);
    }
  }
});

test("the optional analytic transfer re-encodes intersection charts and discards external references", () => {
  // This minimal record graph exercises both fixed-width arrays and the
  // variable-width chart. It is not used as a CAD fixture.
  const body = {index:1,kind:12,body_type:1,state:1,nom_geom_state:1,res_size:1000,res_linear:1e-8};
  const plane = {index:2,kind:50,owner:body,sense:"+",pvec:origin,normal:z,x_axis:x};
  const cyl = {index:3,kind:51,owner:body,sense:"+",pvec:origin,axis:z,x_axis:x,radius:1};
  const chart = {index:4,kind:40,base_parameter:0,base_scale:1,chart_count:2,
    chordal_error:1e-9,angular_error:0,parameter_error:[0,1e-9],hvec:[x,[0,1,0]]};
  const curve = {index:5,kind:38,owner:body,sense:"+",surface:[plane,cyl],chart};
  const loose = {index:6,kind:29,owner:body,pvec:x};
  const data = encodePartition([{...body,boundary_curve:curve,surface:plane,point:loose}, plane,cyl,chart,curve,loose]);
  const parsed = parse(data,true);
  const root = parsed.nodes[0].values;
  root.attributes_groups = root.key = root.ref_instance = 91;
  parsed.nodes.push({type:81,index:91,values:{owner:1}});
  const model = {bodies:[{type:"solid"}], vertices:new Map(),edges:new Map(),
    faces:[{surface:{type:"sphere",r:1,c:origin}}]};
  const packet = retainGeometry(parsed,model);
  expect(packet).toBeDefined();
  const view = new DataView(packet!.buffer);
  expect(view.getUint32(48,true)).toBe(1);
  expect(view.getUint32(52,true)).toBe(packet!.length-56);
  const nodes = records(packet!.subarray(56));
  expect(nodes).toHaveLength(5);
  expect(nodes[0]!.values.surface).toBe(2); // referenced by the intersection
  expect(nodes[0]!.values.point).toBe(0);   // unreferenced construction geometry
  expect(nodes[0]!.values.attributes_groups).toBe(0);
  expect(nodes[0]!.values.ref_instance).toBe(0);
  expect(nodes[0]!.values.key).toBe(0);
  expect(nodes[3]!.values.hvec).toEqual(chart.hvec);
  expect(nodes[3]!.values.parameter_error).toEqual(chart.parameter_error);
  expect(nodes[4]!.values.surface).toEqual([2,3]);
  expect(retainGeometry({...parsed,terminated:false},model)).toBeUndefined();
  expect(retainGeometry({...parsed,unresolved:[1]},model)).toBeUndefined();
  expect(retainGeometry(parsed,{...model,bodies:[...model.bodies,...model.bodies]})).toBeUndefined();
  root.boundary_curve = 91;
  expect(retainGeometry(parsed,model)).toBeUndefined();
  root.boundary_curve = 5;
  parsed.nodes.push({type:14,index:99,values:{}});
  expect(retainGeometry(parsed,model)).toBeUndefined();
});

test("an analytic solid keeps the trim interval of a circular basis curve", () => {
  const body = {index:1,kind:12,body_type:1,state:1,nom_geom_state:1,res_size:1000,res_linear:1e-8};
  const circle = {index:2,kind:31,owner:body,sense:"+",centre:origin,normal:z,x_axis:x,radius:1};
  const trim = {index:3,kind:133,owner:body,sense:"+",basis_curve:circle,
    point_1:x,point_2:[0,1,0],parm_1:0,parm_2:Math.PI/2};
  const parsed = parse(encodePartition([{...body,boundary_curve:trim},circle,trim]),true);
  const model = {bodies:[{type:"solid"}], vertices:new Map(),edges:new Map(),
    faces:[{surface:{type:"sphere",r:1,c:origin}}]};
  const packet = retainGeometry(parsed,model);
  expect(packet).toBeDefined();
  const nodes = records(packet!.subarray(56));
  expect(nodes.map(n => n.type)).toEqual([12,31,133]);
  expect(nodes[0]!.values.boundary_curve).toBe(3);
  expect(nodes[2]!.values.basis_curve).toBe(2);
  for (const field of ["point_1","point_2","parm_1","parm_2"]) {
    expect(nodes[2]!.values[field]).toEqual(parsed.nodes[2].values[field]);
  }
  parsed.nodes[2].values.basis_curve = 42;
  expect(retainGeometry(parsed,model)).toBeUndefined();
});

test("a second exchange preserves analytic boundaries after construction trims are discarded", () => {
  const body = {index:1,kind:12,body_type:1,state:1,nom_geom_state:1,res_size:1000,res_linear:1e-8};
  const circle = {index:2,kind:31,owner:body,sense:"+",centre:origin,normal:z,x_axis:x,radius:1};
  const loose = {index:3,kind:133,owner:body,sense:"+",basis_curve:circle,
    point_1:x,point_2:[0,1,0],parm_1:0,parm_2:Math.PI/2};
  const model = {bodies:[{type:"solid"}], vertices:new Map(),edges:new Map(),
    faces:[{surface:{type:"sphere",r:1,c:origin}}]};
  const source = encodePartition([{...body,boundary_curve:circle,curve:loose},circle,loose]);
  const first = retainGeometry(parse(source,true),model)!;
  expect(records(first.subarray(56)).map(n=>n.type)).toEqual([12,31]);
  const second = retainGeometry(parse(first.subarray(56),true),model);
  expect(second).toEqual(first);
});

test("legacy XT preserves the complete spline without optional helix descriptors", () => {
  const knots = [0,0,0,1,1,1];
  const curve = {type:"bspline", degree:2, ctrl:[x,[1,1,1],[0,1,2]], knots, weights:[1, Math.SQRT1_2, 1]};
  const patch = {type:"bspline", du:2, dv:1, ku:knots, kv:[0,0,1,1],
    ctrl:curve.ctrl.map(([a,b,c]) => [[a,b,c],[a,b,c!+1]]), weights:curve.weights.map(w => [w,w])};
  const faces = [patch, {type:"swept", curve, d:z}].map(surface => ({surface,sameSense:true,loops:[]}));
  const parsed = parse(encodeSolid([{vertices:new Map(),edges:new Map(),faces}]),true);
  const one = (type:number) => parsed.nodes.find((n:{type:number}) => n.type === type);
  const model = {bodies:[{type:"solid"}], vertices:new Map(),edges:new Map(),
    faces:[{surface:{type:"sphere",r:1,c:origin}}]};
  const surface = one(125).values, line = one(135).values;
  surface.analytic_form_type = "H";
  surface.analytic_form = 500;
  line.analytic_form = 501;
  parsed.nodes.push({type:163,index:500,values:{}}, {type:184,index:501,values:{}});
  const packet = retainGeometry(parsed,model);
  expect(packet).toBeDefined();
  const out = records(packet!.subarray(56));
  expect(out.every(n => n.type < 142)).toBe(true);
  expect(out.find(n => n.type === 125)!.values.analytic_form_type).toBe("?");
  for (const type of [125,135]) expect(out.find(n => n.type === type)!.values.analytic_form).toBe(0);
  for (const type of [45,126,127,128,136]) {
    const geometry = (nodes: typeof out) => nodes.filter(n=>n.type===type).map(n=>n.values);
    expect(geometry(out)).toEqual(geometry(parsed.nodes));
  }
  for (const type of [126,136]) expect(out.find(n=>n.type===type)!.values.vertex_dim).toBe(4);
  expect(surface.analytic_form_type).toBe("H");
  expect(line.analytic_form).toBe(501);
  one(184).type = 185;
  expect(retainGeometry(parsed,model)).toBeUndefined();
  one(185).type = 184;
  one(134).values.nurbs = 0;
  expect(retainGeometry(parsed,model)).toBeUndefined();
});

test("sheet boundary fins link to both vertices, including edges opposite the loop", () => {
  const points = [origin, x, [1,1,0], [0,1,0]];
  const vertices = new Map(points.map((p,i) => [i+1,{p,id:i+1}]));
  const edges = new Map([[1,2],[3,2],[3,4],[1,4]].map(([i,j],index) => {
    const p = points[i!-1]!, q = points[j!-1]!;
    const curve = {type:"line",p,d:q.map((a,k) => a-p[k]!)};
    return [index+1,{id:index+1,v:[i,j],curve,sameSense:true}];
  }));
  const coedges = [true,false,true,false].map((sense,i) => ({edge:i+1,sense}));
  const faces = [{surface:{type:"plane",p:origin,n:z,x},sameSense:true,loops:[{coedges}]}];
  const shape = {vertices,edges,faces};
  expect(() => encodeSolid([shape])).toThrow("Open solid edge");
  const bytes = encodeSolid([{...shape,sheet:true}]);
  const parsed = parse(bytes,true);
  const nodes = records(bytes);
  const ofKind = (kind:number) => nodes.filter(n => n.type === kind);
  const value = (id:number) => nodes.find(n => n.index === id)!.values;
  expect(ofKind(12)[0]!.values.body_type).toBe(3);
  expect(ofKind(19).map(n => n.values.type)).toEqual(["V"]);
  const face = ofKind(14)[0]!.values;
  expect(face.front_shell).toBe(face.shell);
  expect(ofKind(17)).toHaveLength(8);
  for (const {values:e} of ofKind(16)) {
    const fin = value(e.fin), other = value(fin.other);
    expect([fin.sense,other.sense]).toEqual(["+","-"]);
    expect(other.other).toBe(e.fin);
    expect(Number(!fin.loop)+Number(!other.loop)).toBe(1);
  }
  for (const {index,values:v} of ofKind(18)) {
    const first = value(v.fin), second = value(first.next_at_vx);
    expect([first.vertex,second.vertex,second.next_at_vx]).toEqual([index,index,0]);
    expect(Number(!first.loop)+Number(!second.loop)).toBe(1);
  }
  // Solid ordinals must survive a sheet that precedes them in the source.
  const root = parsed.nodes.find((n:any) => n.type === 12);
  const extra = {...root,index:999,values:{...root.values,body_type:1}};
  const mixed = {...parsed,nodes:[...parsed.nodes,extra]};
  const model = {...shape,bodies:[{type:"sheet"},{type:"solid"}]};
  expect(retainGeometry(mixed,model)).toBeUndefined(); // shared topology
  for (const key of ["vertex","edge","region","shell","boundary_point","boundary_curve","boundary_surface"]) extra.values[key] = 0;
  const packet = retainGeometry(mixed,model)!;
  const view = new DataView(packet.buffer);
  expect(view.getUint32(48,true)).toBe(2);
  const end = 56+view.getUint32(52,true);
  expect(records(packet.subarray(56,end))[0]!.values.body_type).toBe(1);
  expect(records(packet.subarray(end+4))[0]!.values.body_type).toBe(3);
});

test("a pole marker on a full sphere is not a dangling XT fin", () => {
  for (const sign of [1,-1]) {
    const s = {type:"sphere",c:[1,2,3],a:x,x:z,r:.25};
    const p = [1+.25*sign,2,3], loop = {vertex:9,coedges:[]};
    const vertices = new Map([[9,{id:9,p}]]);
    const faces = [{surface:s,sameSense:true,loops:[loop]}];
    const nodes = records(encodeSolid([{vertices,edges:new Map(),faces}]));
    expect(nodes.find(n=>n.type===14)!.values.loop).toBe(0);
    expect(nodes.find(n=>n.type===12)!.values.vertex).toBe(0);
    expect(nodes.some(n=>[15,17,18,29].includes(n.type))).toBe(false);
    expect(nodes.find(n=>n.type===53)!.values.radius).toBe(.25);
    expect(faces[0]!.loops).toHaveLength(1);
    expect(vertices.size).toBe(1);
  }
});

test("discarding a sphere marker keeps every boundary and shared pole", () => {
  const s = {type:"sphere",c:origin,a:z,x,r:1};
  const vertices = new Map([[1,{id:1,p:z}],[2,{id:2,p:[0,0,-1]}]]);
  const edges = new Map([[1,{id:1,v:[1,1],sameSense:true,curve:{type:"circle",c:origin,n:[0,1,0],x,r:1}}]]);
  const loops = [{coedges:[],vertex:2},{coedges:[{edge:1,sense:true}]}];
  const faces = [{surface:s,sameSense:true,loops}];
  const nodes = records(encodeSolid([{vertices,edges,faces,sheet:true}]));
  for (const type of [15,16,18]) expect(nodes.filter(n=>n.type===type)).toHaveLength(1);
  const edge = nodes.find(n=>n.type===16)!;
  const vertex = nodes.find(n=>n.type===18)!;
  const ends = nodes.filter(n=>n.type===17);
  expect(ends).toHaveLength(2);
  for (const fin of ends) {
    expect(fin.values.edge).toBe(edge.index);
    expect(fin.values.vertex).toBe(vertex.index);
  }
});
