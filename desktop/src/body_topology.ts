import { Vector3 } from "three";
import type { Vec3 } from "./mygo";
import type { BodyViewEx, EdgeGroupView } from "./viewport";
import { boundaryVertices } from "./selection_topology";
import { Silhouette } from "./silhouette";

export interface DisplayFace {
  faceId: number;
  topoId?: string;
  surfaceKind?: string;
  normal: Vector3;
  origin: Vector3;
  center: Vector3;
  radius: number;
  planar: boolean;
  positions: Float32Array;
  regionPositions?: Float32Array;
}

export interface DisplayEdge {
  a: Vec3;
  b: Vec3;
  topoId?: string;
  edgeGroup?: EdgeGroupView;
}

function table(size: number) {
  // At least 25% empty for linear probing. Zero means unused, indices are stored +1.
  return new Int32Array(2 ** Math.ceil(Math.log2(Math.max(size*4/3,8))));
}

function weld(pos: number[], count: number) {
  const buckets = table(count), mask = buckets.length-1;
  const ids = new Int32Array(count);
  const vertices: Vec3[] = [];
  for (let i=0; i<count; i++) {
    const x = pos[3*i]!, y = pos[3*i+1]!, z = pos[3*i+2]!;
    // Preserve the original 0.0001 mm quantization. Hash collisions, negative
    // values and coordinates outside int32 range must not join unrelated points.
    const a = Math.round(x*1e4), b = Math.round(y*1e4), c = Math.round(z*1e4);
    const hash = Math.imul(a,73856093)^Math.imul(b,19349663)^Math.imul(c,83492791);
    let slot = (hash^(hash>>>16))&mask;
    while (buckets[slot]) {
      const q = vertices[buckets[slot]!-1]!;
      if (a===Math.round(q.x*1e4) && b===Math.round(q.y*1e4) && c===Math.round(q.z*1e4)) break;
      slot = (slot+1)&mask;
    }
    if (!buckets[slot]) buckets[slot] = vertices.push({x,y,z});
    ids[i] = buckets[slot]!-1;
  }
  return { ids,vertices };
}

function faceNormals(pos: number[], raw: number[], count: number) {
  const normals = new Array<Vector3>(count);
  for (let t=0; t<count; t++) {
    const i = t*9;
    const ux = pos[i+3]!-pos[i]!, uy = pos[i+4]!-pos[i+1]!, uz = pos[i+5]!-pos[i+2]!;
    const vx = pos[i+6]!-pos[i]!, vy = pos[i+7]!-pos[i+1]!, vz = pos[i+8]!-pos[i+2]!;
    const n = new Vector3(uy*vz-uz*vy,uz*vx-ux*vz,ux*vy-uy*vx);
    if (n.lengthSq()>1e-18) n.normalize();
    else if (raw.length >= i+3) n.fromArray(raw,i).normalize();
    else n.set(0,1,0);
    normals[t] = n;
  }
  return normals;
}

function next(i: number) { return i%3 === 2 ? i-2 : i+1; }

// One entry per undirected edge, in first triangle order. Keep the first
// two incident triangles, just as for legacy non-manifold input.
function neighbors(ids: Int32Array) {
  const buckets = table(ids.length), mask = buckets.length-1;
  const partner = new Int32Array(ids.length);
  for (let i=0; i<ids.length; i++) {
    const a = ids[i]!, b = ids[next(i)]!;
    const hash = Math.imul(Math.min(a,b),73856093)^Math.imul(Math.max(a,b),19349663);
    let slot = (hash^(hash>>>16))&mask;
    while (buckets[slot]) {
      const j = buckets[slot]!-1, p = ids[j]!, q = ids[next(j)]!;
      if ((a===p && b===q) || (a===q && b===p)) {
        if (!partner[j]) partner[j] = Math.floor(i/3)+1;
        partner[i] = -1;
        break;
      }
      slot = (slot+1)&mask;
    }
    if (!buckets[slot]) buckets[slot] = i+1;
  }
  return partner;
}

function suppliedFaces(b: BodyViewEx, positions: Float32Array, triToFace: Int32Array) {
  const faces: DisplayFace[] = [];
  const regions = new Map<string, DisplayFace[]>();
  for (const f of b.faceGroups ?? []) {
    const start = Math.max(0,f.triStart), end = Math.min(f.triStart+f.triCount,triToFace.length);
    triToFace.fill(faces.length,start,end);
    const center = new Vector3().copy(f.center ?? f.origin ?? {x:0,y:0,z:0});
    const normal = new Vector3().copy(f.normal);
    if (normal.lengthSq()>1e-12) normal.normalize();
    else normal.set(0,1,0);
    faces.push({
      faceId:f.faceId ?? faces.length, topoId:f.topoId ?? f.id, surfaceKind:f.surfaceKind,
      normal, origin:new Vector3().copy(f.origin ?? center), center, radius:f.radius ?? 0,
      planar:f.planar, positions:positions.subarray(start*9,end*9),
    });
    if (f.planar && f.planarRegion) {
      const members = regions.get(f.planarRegion) ?? [];
      members.push(faces[faces.length-1]!);
      regions.set(f.planarRegion, members);
    }
  }
  // Keep per-feature pick and reference spans intact. Only the overlay
  // spans a connected plane, shared by all participating source faces.
  for (const members of regions.values()) {
    if (members.length < 2) continue;
    const overlay = new Float32Array(members.reduce((n,f) => n + f.positions.length, 0));
    let offset = 0;
    for (const f of members) {
      overlay.set(f.positions, offset);
      offset += f.positions.length;
      f.regionPositions = overlay;
    }
  }
  return faces;
}

// Old meshes without CAD face groups still have to be selectable. Cluster
// the triangles connected by a shallow dihedral, computing an area centroid.
function legacyFaces(pos: number[], triToFace: Int32Array, normals: Vector3[], adjacent: number[][]) {
  const faces: DisplayFace[] = [];
  const a = new Vector3(), b = new Vector3(), c = new Vector3(), ac = new Vector3(), cr = new Vector3();
  for (let t=0; t<triToFace.length; t++) {
    if (triToFace[t] !== -1) continue;
    const faceId = faces.length, pending = [t], tris: number[] = [];
    triToFace[t] = faceId;
    const normal = new Vector3(), center = new Vector3();
    let sum = 0;
    while (pending.length) {
      const current = pending.pop()!, i=current*9;
      tris.push(current);
      a.fromArray(pos,i); b.fromArray(pos,i+3); c.fromArray(pos,i+6);
      cr.subVectors(b,a).cross(ac.subVectors(c,a));
      const weight = cr.length();
      normal.add(cr);
      center.addScaledVector(a.add(b).add(c), weight/3);
      sum += weight;
      for (const neighbor of adjacent[current]!) if (triToFace[neighbor] === -1) {
        triToFace[neighbor] = faceId;
        pending.push(neighbor);
      }
    }
    if (sum>2e-12) center.divideScalar(sum);
    else center.fromArray(pos,9*t);
    if (normal.lengthSq()>1e-18) normal.normalize();
    else normal.copy(normals[t]!);
    const positions = new Float32Array(tris.length*9);
    tris.forEach((tri,k) => { for (let j=0;j<9;j++) positions[9*k+j]=pos[9*tri+j]!; });
    faces.push({ faceId, normal, origin:center.clone(), center, radius:0, planar:true, positions });
  }
  return faces;
}

function vertexNormals(ids: Int32Array, normals: Vector3[], triToFace: Int32Array) {
  const sums = new Map<number,Vector3>(), out = new Float32Array(ids.length*3);
  const key = (i:number) => (triToFace[Math.floor(i/3)]!+1)*ids.length+ids[i]!;
  for (let i=0; i<ids.length; i++) {
    const k = key(i);
    let sum = sums.get(k);
    if (!sum) sums.set(k,sum = new Vector3());
    sum.add(normals[Math.floor(i/3)]!);
  }
  for (const sum of sums.values()) sum.normalize();
  for (let i=0; i<ids.length; i++) sums.get(key(i))!.toArray(out,3*i);
  return out;
}

export function buildBodyTopology(b: BodyViewEx, silhouettes = true) {
  const pos = b.positions ?? [], triCount = Math.floor(pos.length/9);
  const positions = new Float32Array(pos);
  const triToFace = new Int32Array(triCount).fill(-1);
  let faceGroups = suppliedFaces(b,positions,triToFace);
  const sharpPositions: number[] = [], edgeSegments: DisplayEdge[] = [];
  const add = (a: Vec3, b: Vec3, edgeGroup?: EdgeGroupView) => {
    sharpPositions.push(a.x,a.y,a.z,b.x,b.y,b.z);
    edgeSegments.push({ a,b,topoId:edgeGroup?.topoId ?? edgeGroup?.id,edgeGroup });
  };
  for (const e of b.edgeGroups ?? []) {
    const pts = e.pts ?? e.points;
    if (pts && pts.length>=6 && typeof pts[0]==="number") {
      const flat = pts as number[];
      const at = (i:number) => ({x:flat[i]!,y:flat[i+1]!,z:flat[i+2]!});
      for (let i=3; i+2<flat.length; i+=3) add(at(i-3),at(i),e);
    } else if (pts && pts.length>=2 && typeof pts[0] === "object") {
      const points = pts as Vec3[];
      for (let i=1; i<points.length; i++) add(points[i-1]!,points[i]!,e);
    } else if ((e.a ?? e.start) && (e.b ?? e.end)) add(e.a ?? e.start!,e.b ?? e.end!,e);
  }

  const kernelEdges = edgeSegments.length>0;
  let vertices = kernelEdges ? boundaryVertices(b.edgeGroups!) : [];
  // The kernel already area-weights the normals within each face. It also
  // sorts triangles in face order, so highlights share the mesh's buffer.
  const raw = b.normals ?? [];
  const supplied = b.smoothNormals?.length === pos.length ? b.smoothNormals :
    (faceGroups.length || !silhouettes) && raw.length===pos.length ? raw : null;
  let smoothNormals = supplied ? new Float32Array(supplied) : null;
  let smoothEdges = new Silhouette([],[],[]);
  const needContours = silhouettes && (!kernelEdges || !faceGroups.length || faceGroups.some(f=>!f.planar));
  if (needContours || !kernelEdges || !faceGroups.length || !smoothNormals) {
    const welded = weld(pos,triCount*3);
    const { ids } = welded;
    const normals = faceNormals(pos,raw,triCount);
    const partners = neighbors(ids);
    const adjacent = faceGroups.length ? null : Array.from({length:triCount}, ():number[]=>[]);
    const smoothPairs: number[] = [];
    const cutoff = Math.cos(22*Math.PI/180);
    for (let i=0; i<ids.length; i++) {
      if (partners[i] === -1) continue;
      const t0 = Math.floor(i/3), t1 = partners[i]!-1;
      const a = Math.min(ids[i]!,ids[next(i)]!), c = Math.max(ids[i]!,ids[next(i)]!);
      const dot = t1>=0 ? normals[t0]!.dot(normals[t1]!) : -1;
      if (dot>=cutoff) {
        adjacent?.[t0]!.push(t1);
        adjacent?.[t1]!.push(t0);
        if (needContours && dot<1-1e-14) smoothPairs.push(t0,t1,a,c);
      } else if (!kernelEdges) add(welded.vertices[a]!,welded.vertices[c]!);
    }
    if (smoothPairs.length) smoothEdges = new Silhouette(smoothPairs,welded.vertices,normals);
    if (adjacent) faceGroups = legacyFaces(pos,triToFace,normals,adjacent);
    if (!kernelEdges) vertices = welded.vertices;
    smoothNormals ??= vertexNormals(ids,normals,triToFace);
  }
  if (!edgeSegments.length && b.edges?.length) {
    const at = (i:number) => ({x:b.edges[i]!,y:b.edges[i+1]!,z:b.edges[i+2]!});
    for (let i=3; i+2<b.edges.length; i+=6) add(at(i-3),at(i));
  }
  return { positions, faceGroups, triToFace, sharpPositions, edgeSegments, vertices, smoothEdges, smoothNormals };
}
