import * as THREE from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";

// LineSegments2 already instances its screen-space quads. Share one world
// segment buffer per repeated shape. Bound its extra storage across the
// assembly (6 floats per segment, up to 6 MB on each side of WebGL).
const MAX_SEGMENTS = 250_000;
// Keep dense families in independently culled groups when zoomed in.
const MAX_TRIANGLES_PER_BATCH = 1_000_000;
const SPATIAL_BATCH_TRIANGLES = 120_000;
const SPATIAL_BATCH_COPIES = 32;
export const MIN_COPIES = 4;
export const ASSEMBLY_SHADED_EDGE_LAYER = 1;
export const DENSE_SHADED_EDGE_SEGMENTS = 20_000;

export interface DrawCopy {
  group: THREE.Group;
  mesh: THREE.Mesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  edges: LineSegments2 | null;
  localEdges?: ArrayLike<number>;
}

export interface ProjectionSource {
  sample: DrawCopy;
  draws: { solid: THREE.InstancedMesh; lines?: LineSegments2 }[];
  groups: THREE.Group[];
  count: number;
}

// A translation-only family can share a projected colour and depth field
// with orthographic viewing and directional studio lights. Reject the
// entire draw if even one instance would need a different projection.
function projectionKey(copies: DrawCopy[]) {
  const { group, mesh, edges } = copies[0]!;
  const e = group.matrix.elements;
  if (mesh.material.clippingPlanes?.length || mesh.material instanceof THREE.MeshPhysicalMaterial) return;
  for (const other of copies) {
    if (other.edges?.visible !== edges?.visible) return;
    if (mesh.material.envMap && !other.mesh.material.color.equals(mesh.material.color)) return;
    const m = other.group.matrix.elements;
    for (let i=0; i<12; i++) if (m[i] !== e[i]) return;
  }
  const finish = mesh.material.envMap ? mesh.material.color.getHex() : "palette";
  return [mesh.geometry.id, mesh.material.name, finish, edges?.visible, ...e.slice(0,12)].join(":");
}

function writeEdges(out: Float32Array, offset: number, src: ArrayLike<number>, m: THREE.Matrix4) {
  const e = m.elements;
  for (let i = 0; i < src.length; i += 3) {
    const x = src[i]!, y = src[i+1]!, z = src[i+2]!;
    out[offset++] = e[0]*x + e[4]*y + e[8]*z + e[12];
    out[offset++] = e[1]*x + e[5]*y + e[9]*z + e[13];
    out[offset++] = e[2]*x + e[6]*y + e[10]*z + e[14];
  }
  return offset;
}

// Partition along the longest axis of the occurrence centres. Tree order
// can interleave distant copies, giving every batch almost the full view.
function spatialBatches(copies: DrawCopy[], capacity: number) {
  const center = copies[0]!.mesh.geometry.boundingBox!.getCenter(new THREE.Vector3());
  const entries = copies.map(copy => ({ copy, center: center.clone().applyMatrix4(copy.group.matrix) }));
  const result: DrawCopy[][] = [];
  const bounds = new THREE.Box3(), size = new THREE.Vector3();
  const split = (items: typeof entries) => {
    if (items.length <= capacity) {
      result.push(items.map(item => item.copy));
      return;
    }
    bounds.makeEmpty();
    for (const item of items) bounds.expandByPoint(item.center);
    bounds.getSize(size);
    const axis = size.x >= size.y && size.x >= size.z ? "x" : size.y >= size.z ? "y" : "z";
    items.sort((a,b) => a.center[axis] - b.center[axis]);
    const mid = Math.floor(items.length / 2);
    split(items.slice(0, mid));
    split(items.slice(mid));
  };
  split(entries);
  return result;
}

// Sources remain the sole owners of geometry, edge material and topology.
// Picking and mates use the original individual meshes even when a shared
// draw replaces their display. No reference to an instance is persisted
// in the CAD document.
class Batch {
  readonly solid: THREE.InstancedMesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  readonly lines?: LineSegments2;
  readonly bounds = new THREE.Box3();
  private readonly boundsScratch = new THREE.Box3();
  private readonly positions?: Float32Array;

  constructor(parent: THREE.Group, source: DrawCopy, capacity: number, readonly segments: number, readonly dense: boolean) {
    const material = source.mesh.material.clone();
    material.color.set(0xffffff);
    this.solid = new THREE.InstancedMesh(source.mesh.geometry, material, capacity);
    this.solid.name = "assembly-instances";
    parent.add(this.solid);
    if (segments && source.edges) {
      const positions = new Float32Array(6*segments);
      const geometry = new LineSegmentsGeometry().setPositions(positions);
      let lineMaterial = source.edges.material;
      if (dense) {
        // LineSegments2 instances a quad per segment. Repeat each pair of
        // local endpoints for all copies, varying only the pose in the shader.
        positions.set(source.localEdges!);
        const start = geometry.getAttribute("instanceStart") as THREE.InterleavedBufferAttribute;
        (start.data as THREE.InstancedInterleavedBuffer).meshPerAttribute = capacity;
        geometry.instanceCount = capacity * segments;
        lineMaterial = lineMaterial.clone();
        lineMaterial.uniforms.copyTransforms = { value: this.solid.instanceMatrix.array };
        lineMaterial.uniforms.copyCount = { value: capacity };
        lineMaterial.vertexShader = `uniform mat4 copyTransforms[${capacity}];\nuniform int copyCount;\n` +
          lineMaterial.vertexShader.replace(/modelViewMatrix \* vec4\( instance(Start|End),/g,
            "modelViewMatrix * copyTransforms[gl_InstanceID % copyCount] * vec4( instance$1,");
      } else this.positions = positions;
      this.lines = new LineSegments2(geometry, lineMaterial);
      this.lines.layers.set(ASSEMBLY_SHADED_EDGE_LAYER);
      this.lines.renderOrder = source.edges.renderOrder;
      this.lines.frustumCulled = false;
      parent.add(this.lines);
    }
  }

  update(copies: DrawCopy[]) {
    const first = copies[0]!;
    const material = this.solid.material;
    const clips = first.mesh.material.clippingPlanes;
    if (material.clippingPlanes?.length !== clips?.length) material.needsUpdate = true;
    material.clippingPlanes = clips;
    this.bounds.makeEmpty();
    let offset = 0;
    for (let i = 0; i < copies.length; i++) {
      const { group, mesh, edges, localEdges } = copies[i]!;
      this.solid.setMatrixAt(i, group.matrix);
      this.solid.setColorAt(i, mesh.material.color);
      this.bounds.union(this.boundsScratch.copy(mesh.geometry.boundingBox!).applyMatrix4(group.matrix));
      if (edges?.visible) this.bounds.union(this.boundsScratch.copy(edges.geometry.boundingBox!).applyMatrix4(group.matrix));
      if (this.positions && edges?.visible && localEdges) {
        offset = writeEdges(this.positions, offset, localEdges, group.matrix);
      }
      group.visible = false;
    }
    this.solid.count = copies.length;
    this.solid.instanceMatrix.needsUpdate = true;
    this.solid.instanceColor!.needsUpdate = true;
    this.bounds.getBoundingSphere(this.solid.boundingSphere ??= new THREE.Sphere());
    if (this.lines) {
      // Borrow from a currently eligible source. The previous first copy
      // may now be highlighted, transparent, hidden or deleted.
      const geometry = this.lines.geometry;
      if (this.dense) {
        const mat=this.lines.material;
        if (mat.clippingPlanes?.length !== clips?.length) mat.needsUpdate=true;
        mat.clippingPlanes=clips;
        mat.uniformsNeedUpdate=true;
      } else {
        this.lines.material = first.edges!.material;
        geometry.instanceCount = offset/6;
        const start = geometry.getAttribute("instanceStart") as THREE.InterleavedBufferAttribute;
        start.data.needsUpdate = true;
      }
      geometry.boundingSphere!.copy(this.solid.boundingSphere);
      geometry.boundingBox!.copy(this.bounds);
    }
  }

  dispose() {
    this.solid.removeFromParent();
    this.solid.dispose();
    this.solid.material.dispose();
    this.lines?.removeFromParent();
    this.lines?.geometry.dispose();
    if (this.dense) this.lines?.material.dispose();
  }
}

export class AssemblyBatches {
  private batches = new Map<string, Batch>();
  readonly projections = new Map<string, ProjectionSource>();
  copies = 0;
  readonly root = new THREE.Group();
  private readonly transforms: number;

  constructor(vertexUniforms = 256, private readonly triangleLimit = MAX_TRIANGLES_PER_BATCH,
              private readonly software = false) {
    // Leave at least 64 vec4 uniforms for the camera, clipping and line style.
    this.transforms = Math.min(64, Math.floor((vertexUniforms - 64) / 4));
  }

  // Called at shape, pose, selection or material changes. Navigation never
  // rebuilds these buffers. Unsupported styles retain their individual draw.
  update(groups: Map<string, DrawCopy[]>) {
    let remaining = MAX_SEGMENTS;
    this.copies = 0;
    this.projections.clear();
    const next = new Map<string, Batch>();
    const add = (key:string, copies:DrawCopy[], segments:number, dense:boolean) => {
      if (segments > remaining || copies.length < MIN_COPIES) return;
      let batch = this.batches.get(key);
      if (batch) {
        this.batches.delete(key);
        const capacity = batch.solid.instanceMatrix.count;
        if (batch.solid.material.envMap !== copies[0]!.mesh.material.envMap || capacity < copies.length || capacity > copies.length*2 ||
            (dense && capacity !== copies.length) || batch.segments < segments || batch.segments > Math.min(segments*2, remaining)) {
          batch.dispose();
          batch = undefined;
        }
      }
      batch ??= new Batch(this.root, copies[0]!, copies.length, segments, dense);
      remaining -= batch.segments;
      this.copies += copies.length;
      batch.update(copies);
      if (this.software) {
        const id = projectionKey(copies);
        if (id) {
          let source = this.projections.get(id);
          if (!source) this.projections.set(id, source = { sample: copies[0]!, draws: [], groups: [], count: 0 });
          source.draws.push(batch);
          for (const c of copies) source.groups.push(c.group);
          source.count += copies.length;
        }
      }
      next.set(key,batch);
    };
    for (const [key,copies] of groups) {
      if (copies.length < MIN_COPIES) continue;
      const geometry = copies[0]!.mesh.geometry;
      const vertices = geometry.index?.count ?? geometry.getAttribute("position").count;
      const segments = copies.reduce((n,c) =>
        n + (c.edges?.visible && c.localEdges ? c.localEdges.length/6 : 0), 0);
      if (!geometry.boundingBox) geometry.computeBoundingBox();
      const spatialCapacity = Math.min(this.transforms, SPATIAL_BATCH_COPIES,
        Math.floor(this.triangleLimit * 3 / vertices),
        Math.max(2 * MIN_COPIES, Math.floor(SPATIAL_BATCH_TRIANGLES * 3 / vertices)));
      const spatial = !this.software && spatialCapacity >= 2 * MIN_COPIES && copies.length >= 2 * MIN_COPIES &&
        (vertices * copies.length >= SPATIAL_BATCH_TRIANGLES * 3 || segments >= DENSE_SHADED_EDGE_SEGMENTS);
      if (spatial) {
        for (const showEdges of [true,false]) {
          const family = copies.filter(c => !!c.edges?.visible === showEdges);
          if (family.length < MIN_COPIES) continue;
          const chunks = spatialBatches(family, spatialCapacity);
          for (const [i, part] of chunks.entries()) {
            add(`${key}:spatial:${showEdges}:${i}`, part, showEdges ? part[0]!.localEdges!.length/6 : 0, true);
          }
        }
        continue;
      }
      if (segments <= remaining && vertices * copies.length <= this.triangleLimit * 3) {
        add(key,copies,segments,false);
        continue;
      }
      const count = Math.min(this.transforms, Math.floor(this.triangleLimit * 3 / vertices));
      if (count < MIN_COPIES) continue;
      for (const showEdges of [true,false]) {
        const family = copies.filter(c=>!!c.edges?.visible===showEdges);
        for (let i=0;i<family.length;i+=count) {
          const part = family.slice(i,i+count);
          add(`${key}:${showEdges}:${i}`,part,showEdges ? part[0]!.localEdges!.length/6 : 0,true);
        }
      }
    }
    for (const batch of this.batches.values()) batch.dispose();
    this.batches = next;
  }

  cull(frustum: THREE.Frustum) {
    let culled = 0;
    for (const batch of this.batches.values()) {
      const visible = frustum.intersectsBox(batch.bounds);
      batch.solid.visible = visible;
      if (batch.lines) batch.lines.visible = visible;
      if (!visible) culled += batch.solid.count;
    }
    return culled;
  }

  dispose() {
    for (const batch of this.batches.values()) batch.dispose();
    this.batches.clear();
    this.projections.clear();
    this.copies = 0;
  }
}
