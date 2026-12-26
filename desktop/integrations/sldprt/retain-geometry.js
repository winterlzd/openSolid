// When an imported part hasn't been modified, keep its analytic
// intersections, rolling-ball blends and paired surface trims. STEP can
// approximate these with a spline while losing continuity at a seam.
// Rebuild a *new* standalone XT graph using the same schema as the STEP
// writer. Only reachable topology and supported geometry are eligible.
// Never transfer document streams, attributes, instances or history.
import { bases } from "sldprt/src/parasolid/xt.js";
import { encodePartition, packBodies, extendView } from "./partition-writer.js";

const supported = new Set([
  12,13,14,15,16,17,18,19,                   // solid and sheet topology
  29,30,31,32,38,40,41,45,                   // points, curves, intersection charts
  50,51,52,53,54,56,59,60,67,68,             // surfaces and blend boundaries
  124,125,126,127,128,133,134,135,136,137,141 // splines, trims and indirect owners
]);
const detached = new Set(["surface","curve","point","key","ref_instance","next","previous","owner"]);

function geometry(byID, root, claimed) {
  const pending = new Map();
  function link(id) {
    if (id === 0) return null;
    if (pending.has(id)) return pending.get(id);
    const src = byID.get(id)?.node;
    if (claimed.has(id) || !src || !supported.has(src.type) || (src.type === 12 && src !== root)) throw Error("Unsupported XT link");
    const target = {kind:src.type,index:pending.size+1,source:byID.get(id).order};
    claimed.add(id);
    pending.set(id,target);
    return target;
  }
  const body = link(root.index);
  // The growing map is the work queue as well as the cycle/identity map.
  for (const [id,out] of pending) {
    const src = byID.get(id)?.node;
    for (const field of bases[out.kind]) {
      const k = field.name;
      if (k === "attributes_groups" || k === "attribute_chains" || (out === body && detached.has(k))) continue;
      const v = src.values[k];
      if (v === undefined) throw Error("Missing XT geometry field");
      if (k === "node_id") out[k] = out.index;
      else if (field.kind === "p") out[k] = field.count === 1 ? link(v) : v.map(link);
      else out[k] = v;
    }
  }
  // Auxiliary geometry is usually construction history. However a
  // surface trim can refer back to a member of one of these lists. The
  // links above have already collected its chain in both directions.
  // Restore just the heads that were reached from the actual boundary.
  for (const k of ["surface","curve","point"]) {
    const head = pending.get(root.values[k]);
    if (head) body[k] = head;
  }
  // Preserve relative edge and face order for deterministic spline fits
  // and STEP generation. No original identifiers are retained.
  const result = [...pending.values()].sort((a,b) => a.source-b.source);
  for (let i=0; i<result.length; i++) {
    const mapped = result[i];
    mapped.index = i+1;
    if (mapped.node_id !== undefined) mapped.node_id = mapped.index;
  }
  body.highest_node_id = result.length;
  return result;
}

export function retainGeometry(parsed, model) {
  if (!parsed.terminated || parsed.error || parsed.unresolved?.length || parsed.nodes.length > 60000 ||
      !model.bodies.length || model.bodies.length > 256) return;
  // Simple analytic solids already have a lossless STEP representation.
  const roots = parsed.nodes.filter(n => n.type === 12);
  if (roots.length !== model.bodies.length || roots.some(({values:v},i) => v.state !== 1 ||
      (v.body_type === 1 ? model.bodies[i].type !== "solid" : v.body_type !== 3 || model.bodies[i].type !== "sheet"))) return;
  if (!roots.some(n => n.values.body_type === 3) &&
      !parsed.nodes.some(n => n.type === 38 || n.type === 56 || n.type === 137)) return;
  try {
    const byID = new Map(parsed.nodes.map((node,order) => [node.index,{node,order}]));
    if (byID.size !== parsed.nodes.length) return;
    // Every feature has its own XT graph. Skip the optional transfer if
    // any geometry crosses body boundaries, or any topology is missing.
    // As in the STEP writer, solid ordinals precede independent sheets.
    roots.sort((a,b) => a.values.body_type-b.values.body_type);
    const claimed = new Set(), bodies = [];
    let remaining = (8 << 20) + 4;
    for (const root of roots) {
      const data = encodePartition(geometry(byID,root,claimed), remaining);
      remaining -= data.length+4;
      if (remaining < 0) return;
      bodies.push(data);
    }
    if (parsed.nodes.some(n => n.type >= 12 && n.type <= 19 && !claimed.has(n.index))) return;
    const box = [Infinity,Infinity,Infinity,-Infinity,-Infinity,-Infinity];
    extendView(box, model);
    if (!box.every(Number.isFinite) || !box.slice(0,3).some((v,i) => v < box[i+3])) return;
    return packBodies(box, bodies);
  } catch {
    // An unfamiliar field or a large graph disables this optional path.
    // The regular transfer still uses OCCT's validated model.
  }
}
