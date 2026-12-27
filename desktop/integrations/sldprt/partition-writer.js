// Translate only the OCCT worker's own millimetre STEP. Each imported
// feature owns one standalone XT body, with its own one-based node table.
import { boundedRevolution } from "./spun-profile.js";
import { trimClosedSpline } from "./trim-closed-spline.js";
import { bases } from "sldprt/src/parasolid/xt.js";
import { parse, readBrep } from "sldprt/src/step/read.js";
import { curveRange, curvePoint, curveProject, sub, dot, mul, norm, unit, cross } from "sldprt/src/geom/eval.js";

// Keep procedural faces in their native form. The profile, axis and offset
// share the STEP reader's coordinate frame and its conversion to metres.
function extraSurface(e, {get, curve, surface, pt, dir, L}) {
  const a = e.args;
  switch (e.type) {
    case "OFFSET_SURFACE": return {type: "offset", basis: surface(a[1]), d: L(a[2])};
    case "SURFACE_OF_LINEAR_EXTRUSION": return {type: "swept", curve: curve(a[1]), d: dir(get(a[2]).args[1])};
    case "SURFACE_OF_REVOLUTION": {
      const axis = get(a[2]);
      if (axis.type !== "AXIS1_PLACEMENT") throw Error("Invalid revolution axis");
      return {type: "spun", curve: curve(a[1]), c: pt(axis.args[1]), a: axis.args[2] ? dir(axis.args[2]) : [0,0,1]};
    }
    default: throw Error("STEP: unsupported surface " + e.type);
  }
}

// Some OCCT STEP toroidal bends have the whole trimming wire reversed
// relative to the neighbouring cylinders. Propagate winding from a cap,
// keeping the surface normals and edge parameter directions unchanged.
function orientShell(model) {
  const uses = new Map(), neighbours = new Map();
  for (const f of model.faces) {
    neighbours.set(f, []);
    for (const loop of f.loops) for (const c of loop.coedges) {
      const other = uses.get(c.edge);
      if (other === undefined) uses.set(c.edge, {face: f, sense: c.sense});
      else {
        if (!other) throw Error("Non-manifold edge");
        const flip = c.sense === other.sense;
        neighbours.get(f).push([other.face, flip]);
        neighbours.get(other.face).push([f, flip]);
        uses.set(c.edge, null);
      }
    }
  }
  const first = model.faces.find(f => f.surface.type === "plane") ?? model.faces[0];
  const flips = new Map([[first, false]]);
  for (const [f, reverse] of flips) {
    for (const [g, flip] of neighbours.get(f)) {
      const value = reverse !== flip;
      if (flips.has(g) && flips.get(g) !== value) throw Error("Inconsistent shell orientation");
      flips.set(g, value);
    }
    if (reverse) for (const l of f.loops) for (const c of l.coedges.reverse()) c.sense = !c.sense;
  }
  if (flips.size !== model.faces.length) throw Error("Disconnected shell");
  return model;
}

function chain(items, next = "next", previous = "previous") {
  for (let i = 0; i < items.length; i++) {
    items[i][next] = items[i+1];
    if (previous) items[i][previous] = items[i-1];
  }
  return items[0];
}

// An enclosed cavity is a second boundary of the same material region.
// OCCT writes its own oriented shell. Undo that orientation on both the
// surface and the trimming wires when forming the XT material boundary.
function readSolid(entities, part) {
  const shells = [orientShell(readBrep(entities, part, extraSurface))];
  if (part.type === "BREP_WITH_VOIDS") {
    if (!part.args[2]?.length) throw Error("Missing void shell");
    for (const ref of part.args[2]) {
      const inner = entities.get(ref.ref);
      const sense = inner?.args?.[3]?.enum;
      if (inner?.type !== "ORIENTED_CLOSED_SHELL" || (sense !== "F" && sense !== "T"))
        throw Error("Invalid oriented void shell");
      const shell = orientShell(readBrep(entities, {args: ["", inner.args[2]]}, extraSurface));
      if (sense === "F") {
        for (const face of shell.faces) {
          face.sameSense = !face.sameSense;
          for (const loop of face.loops) for (const c of loop.coedges.reverse()) c.sense = !c.sense;
        }
      }
      shells.push(shell);
    }
  }
  return shells;
}

// OCCT may encode an untrimmed sphere (or the outside of its trims)
// with a VERTEX_LOOP at a pole. In XT a fin without an edge there
// corrupts the body. Omit only a verified, isolated marker. A pole on
// an actual boundary, including a meridian, must retain its vertex.
function sphereMarkers(model) {
  let markers;
  for (const {surface:s, loops} of model.faces) {
    if (s.type !== "sphere") continue;
    for (const l of loops) {
      const {vertex,coedges} = l;
      if (!vertex || coedges.length) continue;
      const p = model.vertices.get(vertex)?.p;
      if (!p || !(s.r > 0)) continue;
      const d = sub(p,s.c), pole = mul(s.a, dot(d,s.a) < 0 ? -s.r : s.r);
      if (norm(sub(d,pole)) <= 1e-11) (markers ??= new Map()).set(vertex,l);
    }
  }
  if (!markers) return;
  for (const {v} of model.edges.values()) {
    markers.delete(v[0]);
    markers.delete(v[1]);
  }
  for (const {loops} of model.faces) {
    for (const l of loops) if (l.vertex && markers.get(l.vertex) !== l) markers.delete(l.vertex);
  }
  return markers;
}

function solid(models, add) {
  const sheet = models[0].sheet === true;
  const body = add(12, { body_type: sheet ? 3 : 1, state: 1, nom_geom_state: 1, res_size: 1000, res_linear: 1e-8 });
  // The exterior and every enclosed void have their own front-face chain.
  // An open sheet has exactly one void region. Each face lies on both
  // sides of its shell. No artificial cap or wall thickness is added.
  const voids = sheet ? [] : models.map(() => add(19, { body, type: "V" }));
  const inside = add(19, { body, type: sheet ? "V" : "S" });
  body.region = chain([...voids, inside]);
  const material = models.map(() => add(13, { region: inside, body }));
  body.shell = inside.shell = chain(material, "next", null);

  function knots(values) {
    const unique = [], counts = [];
    for (const v of values) {
      if (v === unique.at(-1)) counts[counts.length-1]++;
      else { unique.push(v); counts.push(1); }
    }
    return [unique.length, add(127, { mult: counts }), add(128, { knots: unique })];
  }
  function spline(g, surface) {
    const points = surface ? g.ctrl.flat() : g.ctrl;
    const weights = surface ? g.weights?.flat() : g.weights;
    const vertices = points.flatMap((p, i) => weights ? [...p.map(v => v * weights[i]), weights[i]] : p);
    const common = { bspline_vertices: add(45, { vertices }), rational: !!weights, vertex_dim: weights ? 4 : 3 };
    if (surface) {
      const [n_u_knots, u_knot_mult, u_knots] = knots(g.ku);
      const [n_v_knots, v_knot_mult, v_knots] = knots(g.kv);
      return add(126, { ...common, surface_form: 1, u_knot_type: 2, v_knot_type: 2, u_degree: g.du, v_degree: g.dv, u_closed: g.uClosed, v_closed: g.vClosed,
        n_u_vertices: g.ctrl.length, n_v_vertices: g.ctrl[0].length, n_u_knots, n_v_knots,
        u_knot_mult, v_knot_mult, u_knots, v_knots });
    }
    const [n_knots, knot_mult, knotValues] = knots(g.knots);
    return add(136, { ...common, curve_form: 1, knot_type: n_knots === 2 ? 5 : 2, degree: g.degree, closed: g.closed, n_vertices: points.length,
      n_knots, knot_mult, knots: knotValues });
  }
  const basisSurfaces = [], profiles = [];
  // In XT a surface's basis or profile is indirectly attached to the
  // topology. It belongs to the body boundary chain, with a separate ring
  // of GEOMETRIC_OWNER records pointing back to the referring surfaces.
  // We emit a distinct basis for each use, so each ring has one element.
  function dependent(g, parent, chain) {
    const child = geometry(g, body, "+");
    const link = add(141, {owner: parent, shared_geometry: child});
    child.geometric_owner = link.next = link.previous = link;
    chain.push(child);
    return child;
  }
  function geometry(g, owner, sense) {
    const fields = { owner, sense, pvec: g.p, centre: g.c, axis: g.a, normal: g.n, x_axis: g.x, radius: g.r };
    switch (g.type) {
      case "line": return add(30, { ...fields, direction: g.d });
      case "circle": return add(31, fields);
      case "ellipse": return add(32, { ...fields, major_radius: g.r1, minor_radius: g.r2 });
      case "plane": return add(50, fields);
      case "cylinder": return add(51, fields);
      case "cone": return add(52, { ...fields, sin_half_angle: Math.sin(g.angle), cos_half_angle: Math.cos(g.angle) });
      case "sphere": return add(53, fields);
      case "torus": return add(54, { ...fields, major_radius: g.R, minor_radius: g.r });
      case "offset": {
        const offset = add(60, { ...fields, check: "U", true_offset: true, offset: g.d, scale: 1 });
        offset.surface = dependent(g.basis, offset, basisSurfaces);
        return offset;
      }
      case "swept": {
        const sweep = add(67, { ...fields, sweep: g.d, scale: 1 });
        sweep.section = dependent(g.curve, sweep, profiles);
        return sweep;
      }
      case "spun": {
        const [t0, t1] = curveRange(g.curve);
        if (!Number.isFinite(t0) || !Number.isFinite(t1)) throw Error("Unbounded revolution profile");
        const start = curvePoint(g.curve, t0), end = curvePoint(g.curve, t1);
        const radial = p => {
          const v = sub(p, g.c);
          return sub(v, mul(g.a, dot(v,g.a)));
        };
        const points = g.curve.ctrl ?? Array.from({length: 5}, (_,i) => curvePoint(g.curve, t0+(t1-t0)*i/4));
        const ref = [start, end, ...points].map(radial).find(v => norm(v)>1e-12);
        if (!ref) throw Error("Degenerate revolution profile");
        const axis = unit(ref), missing = [null,null,null];
        const normal = cross(g.a,axis);
        const planar = points.every(p => Math.abs(dot(sub(p,g.c),normal)) < 1e-11);
        // SPUN_SURF start/end describe poles on the rotation axis.
        // A bounded profile does not by itself imply a pole.
        const low = norm(radial(start)) < 1e-12, high = norm(radial(end)) < 1e-12;
        const spun = add(68, { ...fields, base: g.c, x_axis: planar ? axis : missing,
          start: low ? start : missing, end: high ? end : missing,
          start_param: low ? t0 : null, end_param: high ? t1 : null, scale: 1 });
        spun.profile = dependent(g.curve, spun, profiles);
        return spun;
      }
      case "bspline": {
        const surface = g.ku !== undefined;
        // Native XT readers also require the geometric data node. A
        // bare control net can round-trip through permissive readers
        // while the kernel discards the entire imported feature.
        const nurbs = spline(g, surface);
        if (!surface) return add(134, { ...fields, nurbs, data: add(135, { self_int: 1 }) });
        const u = [g.ku[g.du], g.ku[g.ctrl.length]];
        const v = [g.kv[g.dv], g.kv[g.ctrl[0].length]];
        const data = add(125, {
          original_uint: u, original_vint: v, extended_uint: u, extended_vint: v,
          self_int: 1, original_u_start: "B", original_u_end: "B", original_v_start: "B", original_v_end: "B",
          extended_u_start: "B", extended_u_end: "B", extended_v_start: "B", extended_v_end: "B",
          analytic_form_type: "?", swept_form_type: "?", spun_form_type: "?", blend_form_type: "?",
        });
        return add(124, { ...fields, nurbs, data });
      }
      default: throw Error("Unsupported STEP geometry: " + g.type);
    }
  }

  const allVertices = [], allEdges = [], surfaces = [];
  for (const [i, model] of models.entries()) {
    const shell = material[i], region = voids[i];
    const front = sheet ? shell : (region.shell = add(13, { region }));
    const vertices = new Map(), edges = new Map();
    const markers = sphereMarkers(model);
    for (const v of model.vertices.values()) {
      if (markers?.has(v.id)) continue;
      const vertex = add(18, { owner: body, tolerance: null });
      vertex.point = add(29, { owner: vertex, pvec: v.p });
      vertices.set(v.id, vertex);
    }
    for (const e of model.edges.values()) {
      const edge = add(16, { owner: body, tolerance: null });
      const a = model.vertices.get(e.v[0]).p, b = model.vertices.get(e.v[1]).p;
      const arc = trimClosedSpline(e.curve, e.sameSense ? a : b, e.sameSense ? b : a);
      edge.curve = geometry(arc, edge, e.sameSense ? "+" : "-");
      edges.set(e.id, edge);
    }
    const faces = model.faces.map(f => {
      // XT uses (profile, angle) on SPUN_SURF, STEP uses (angle, profile).
      // Swapping the parameter axes reverses the natural surface normal.
      const forward = f.surface.type === "spun" ? !f.sameSense : f.sameSense;
      const face = add(14, { shell, front_shell: front, sense: forward ? "+" : "-", tolerance: null });
      face.surface = geometry(boundedRevolution(model, f), face, "+");
      const loops = markers ? f.loops.filter(l => !markers.has(l.vertex)) : f.loops;
      face.loop = chain(loops.map(l => {
        const loop = add(15, { face });
        const fins = l.vertex ? [add(17, { loop, vertex: vertices.get(l.vertex), sense: "+" })] : l.coedges.map(c => {
          const edge = edges.get(c.edge);
          const vertex = vertices.get(model.edges.get(c.edge).v[c.sense ? 1 : 0]);
          const fin = add(17, { loop, edge, vertex, sense: c.sense ? "+" : "-" });
          if (edge.fin) {
            if (edge.fin.other || edge.fin.sense === fin.sense) throw Error("Non-manifold or inconsistently oriented edge");
            fin.other = edge.fin;
            edge.fin.other = fin;
          }
          if (!edge.fin || c.sense) edge.fin = fin;
          return fin;
        });
        for (let i = 0; i < fins.length; i++) {
          const fin = fins[i];
          fin.forward = fins[(i+1) % fins.length];
          fin.backward = fins[(i+fins.length-1) % fins.length];
          fin.next_at_vx = fin.vertex.fin;
          fin.vertex.fin = fin;
        }
        loop.fin = fins[0];
        return loop;
      }), "next", null);
      return face;
    });
    for (const [id,edge] of edges) {
      if (edge.fin?.other) continue;
      if (!sheet || !edge.fin) throw Error("Open solid edge");
      // In XT even a free edge has positive and negative fins. The
      // unused one carries its end vertex, but belongs to no loop.
      const fin = edge.fin, positive = fin.sense === "-";
      const vertex = vertices.get(model.edges.get(id).v[positive ? 1 : 0]);
      const other = fin.other = add(17, {edge, vertex, other:fin, sense:positive ? "+" : "-"});
      // The vertex chain must include *all* fins ending there, even
      // when this fin has no loop. Omitting it breaks Body2.Check3.
      other.next_at_vx = vertex.fin;
      vertex.fin = other;
      if (positive) edge.fin = other;
    }
    shell.face = chain(faces);
    front.front_face = chain(faces, "next_front", "previous_front");
    for (const v of vertices.values()) allVertices.push(v);
    for (const e of edges.values()) allEdges.push(e);
    for (const face of faces) surfaces.push(face.surface);
  }
  body.vertex = chain(allVertices);
  body.edge = chain(allEdges);
  body.boundary_point = chain(allVertices.map(v => v.point));
  body.boundary_curve = chain(allEdges.map(e => e.curve).concat(profiles));
  body.boundary_surface = chain(surfaces.concat(basisSurfaces));
  return body;
}

// Neutral binary numbers are big endian. Pointers are one-based on disk,
// with the high part carried by a second word for larger node tables.
export function encodePartition(nodes, limit = 128 << 20) {
  let buf = new Uint8Array(65536), view = new DataView(buf.buffer), pos = 0;
  function put(kind, value) {
    if (pos + 8 > buf.length) {
      if (buf.length >= limit) throw Error("Partition too large");
      const next = new Uint8Array(buf.length * 2);
      next.set(buf); buf = next; view = new DataView(buf.buffer);
    }
    switch (kind) {
      case "p": {
        const index = (value?.index ?? 0) + 1;
        if (index <= 32767) return put("n", index);
        const high = Math.floor((index-1)/32767);
        put("n", high*32767-index); put("n", high); break;
      }
      case "c": buf[pos++] = value.charCodeAt(0); break;
      case "u": case "l": buf[pos++] = Number(value ?? 0); break;
      case "n": view.setInt16(pos, value ?? 0); pos += 2; break;
      case "d": view.setInt32(pos, value ?? 0); pos += 4; break;
      case "f":
        if (value !== null && !Number.isFinite(value)) throw Error("Invalid geometry value");
        view.setFloat64(pos, value ?? -3.14158e13); pos += 8; break;
      case "i": put("f", value[0]); put("f", value[1]); break;
      case "h": case "v":
        if (value.length !== 3) throw Error("Invalid 3D vector");
        for (const v of value) put("f", v);
        break;
      default: throw Error("Unsupported XT field " + kind);
    }
  }
  const text = s => { for (const c of s) put("c", c); };
  const description = ": TRANSMIT FILE created by modeller version 1300060";
  const schema = "SCH_1300060_13006_13006";
  text("PS\0\0"); put("n", description.length); text(description);
  // The upper bound on node types is exclusive. GEOMETRIC_OWNER is 141.
  put("d", schema.length); text(schema); put("n", 142); put("d", 0);
  // Declare the layout on first use for readers of self-describing streams.
  const layouts = new Set();
  for (const node of nodes) {
    put("n", node.kind);
    if (!layouts.has(node.kind)) { put("u", 255); layouts.add(node.kind); }
    const fields = bases[node.kind];
    const array = fields.find(f => f.count === "*");
    if (array) put("d", node[array.name].length);
    put("p", node);
    for (const field of fields) {
      const value = node[field.name];
      if (field.count === 1) put(field.kind, value);
      else {
        if (field.count !== "*" && value.length !== field.count) throw Error("Invalid XT field count");
        for (const v of value) put(field.kind, v);
      }
    }
  }
  put("n", 1); put("p", null);
  return buf.slice(0, pos);
}

// The saved view envelope is only a framing aid. Sample trimmed curved
// edges as well as vertices (a full cylinder can have only two vertices).
// The solid and mass properties never use these samples.
export function extendView(box, model) {
  const point = p => {
    for (let i=0; i<3; i++) {
      box[i] = Math.min(box[i], p[i]);
      box[i+3] = Math.max(box[i+3], p[i]);
    }
  };
  for (const v of model.vertices.values()) point(v.p);
  for (const e of model.edges.values()) {
    const c = e.curve;
    if (c.type === "line") continue;
    let [start,end] = curveRange(c);
    if (c.type === "circle" && e.v && e.v[0] !== e.v[1]) {
      const [a,b] = e.v.map(id => curveProject(c,model.vertices.get(id).p).t);
      start = e.sameSense ? a : b;
      end = e.sameSense ? b : a;
      if (end < start) end += 2*Math.PI;
    }
    for (let i=0; i<=16; i++) point(curvePoint(c,start+(end-start)*i/16));
  }
  for (const {surface: s} of model.faces) {
    if (s.type === "sphere") {
      point(s.c.map(v => v-s.r));
      point(s.c.map(v => v+s.r));
    }
  }
}

export function encodeFeatureBodies(bytes) {
  let text = "";
  for (let i = 0; i < bytes.length; i += 8192) text += String.fromCharCode(...bytes.subarray(i, i+8192));
  const entities = parse(text);
  const solids = [], sheets = [];
  // Keep solid ordinals stable for display states. OCCT groups one or
  // more independent OPEN_SHELLs in a surface model.
  for (const e of entities.values()) {
    if (e.type === "MANIFOLD_SOLID_BREP" || e.type === "BREP_WITH_VOIDS") solids.push(e);
    if (e.type === "SHELL_BASED_SURFACE_MODEL") {
      for (const ref of e.args[1]) sheets.push({sheet:true,args:["",ref]});
    }
  }
  const features = solids.concat(sheets);
  if (!features.length || features.length > 256) throw Error("Expected 1–256 solid or sheet bodies");
  const box = [Infinity,Infinity,Infinity,-Infinity,-Infinity,-Infinity];
  const budget = {nodes:0};
  let total = 52;
  const bodies = features.map(part => {
    const shells = readSolid(entities, part);
    if (part.sheet) shells[0].sheet = true;
    extendView(box, shells[0]);
    const data = encodeSolid(shells, budget);
    total += 4 + data.length;
    if (total > 128 << 20) throw Error("Solid bodies too large");
    return data;
  });
  return packBodies(box, bodies);
}

export function encodeSolid(shells, budget = {nodes:0}) {
  const nodes = [];
  const add = (kind, fields) => {
    if (++budget.nodes >= 200000) throw Error("Too many Parasolid nodes");
    const index = nodes.length + 1;
    const n = {kind, index, node_id:index, ...fields};
    nodes.push(n);
    return n;
  };
  const body = solid(shells, add);
  body.highest_node_id = nodes.length;
  return encodePartition(nodes);
}

export function packBodies(box, bodies) {
  const total = bodies.reduce((size,b) => size + 4 + b.length, 52);
  // Private worker protocol, six LE doubles (view bounds in metres), then a
  // little-endian uint32 count and uint32-sized standalone bodies.
  const result = new Uint8Array(total), view = new DataView(result.buffer);
  box.forEach((v, i) => view.setFloat64(i*8, v, true));
  view.setUint32(48, bodies.length, true);
  let at = 52;
  for (const body of bodies) {
    view.setUint32(at, body.length, true);
    result.set(body, at + 4);
    at += 4 + body.length;
  }
  return result;
}
