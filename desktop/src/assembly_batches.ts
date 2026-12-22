import * as THREE from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";

// LineSegments2 already instances its screen-space quads. Share one world
// segment buffer per repeated shape. Bound its extra storage across the
// assembly (6 floats per segment, up to 6 MB on each side of WebGL).
const MAX_SEGMENTS = 250_000;
// Avoid merging a very dense family, where giving up per-instance frustum
// culling while zoomed in could cost more than the saved draw calls.
const MAX_TRIANGLES_PER_BATCH = 1_000_000;
export const MIN_COPIES = 4;

export interface DrawCopy {
  group: THREE.Group;
  mesh: THREE.Mesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  edges: LineSegments2 | null;
  localEdges?: ArrayLike<number>;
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

// Sources remain the sole owners of geometry, edge material and topology.
// Picking and mates use the original individual meshes even when a shared
// draw replaces their display. No reference to an instance is persisted
// in the CAD document.
class Batch {
  readonly solid: THREE.InstancedMesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  readonly lines?: LineSegments2;
  private readonly positions?: Float32Array;

  constructor(parent: THREE.Group, source: DrawCopy, capacity: number, readonly segments: number) {
    const material = source.mesh.material.clone();
    material.color.set(0xffffff);
    this.solid = new THREE.InstancedMesh(source.mesh.geometry, material, capacity);
    this.solid.name = "assembly-instances";
    parent.add(this.solid);
    if (segments && source.edges) {
      this.positions = new Float32Array(6*segments);
      const geometry = new LineSegmentsGeometry().setPositions(this.positions);
      this.lines = new LineSegments2(geometry, source.edges.material);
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
    let offset = 0;
    for (let i = 0; i < copies.length; i++) {
      const { group, mesh, edges, localEdges } = copies[i]!;
      this.solid.setMatrixAt(i, group.matrix);
      this.solid.setColorAt(i, mesh.material.color);
      if (this.positions && edges?.visible && localEdges) {
        offset = writeEdges(this.positions, offset, localEdges, group.matrix);
      }
      group.visible = false;
    }
    this.solid.count = copies.length;
    this.solid.instanceMatrix.needsUpdate = true;
    this.solid.instanceColor!.needsUpdate = true;
    this.solid.computeBoundingSphere();
    if (this.lines) {
      // Borrow from a currently eligible source. The previous first copy
      // may now be highlighted, transparent, hidden or deleted.
      this.lines.material = first.edges!.material;
      const geometry = this.lines.geometry;
      geometry.instanceCount = offset/6;
      const start = geometry.getAttribute("instanceStart") as THREE.InterleavedBufferAttribute;
      start.data.needsUpdate = true;
      geometry.boundingSphere!.copy(this.solid.boundingSphere!);
      geometry.boundingSphere!.getBoundingBox(geometry.boundingBox!);
    }
  }

  dispose() {
    this.solid.removeFromParent();
    this.solid.dispose();
    this.solid.material.dispose();
    this.lines?.removeFromParent();
    this.lines?.geometry.dispose();
  }
}

export class AssemblyBatches {
  private batches = new Map<string, Batch>();
  copies = 0;
  readonly root = new THREE.Group();

  // Called at shape, pose, selection or material changes. Navigation never
  // rebuilds these buffers. Unsupported styles retain their individual draw.
  update(groups: Map<string, DrawCopy[]>) {
    let remaining = MAX_SEGMENTS;
    this.copies = 0;
    const next = new Map<string, Batch>();
    for (const [key,copies] of groups) {
      if (copies.length < MIN_COPIES) continue;
      const geometry = copies[0]!.mesh.geometry;
      const vertices = geometry.index?.count ?? geometry.getAttribute("position").count;
      if (vertices * copies.length > MAX_TRIANGLES_PER_BATCH * 3) continue;
      const segments = copies.reduce((n,c) =>
        n + (c.edges?.visible && c.localEdges ? c.localEdges.length/6 : 0), 0);
      if (segments > remaining) continue;

      let batch = this.batches.get(key);
      if (batch) {
        this.batches.delete(key);
        const capacity = batch.solid.instanceMatrix.count;
        if (batch.solid.material.envMap !== copies[0]!.mesh.material.envMap || capacity < copies.length || capacity > copies.length*2 ||
            batch.segments < segments || batch.segments > Math.min(segments*2, remaining)) {
          batch.dispose();
          batch = undefined;
        }
      }
      batch ??= new Batch(this.root, copies[0]!, copies.length, segments);
      remaining -= batch.segments;
      this.copies += copies.length;
      batch.update(copies);
      next.set(key,batch);
    }
    for (const batch of this.batches.values()) batch.dispose();
    this.batches = next;
  }

  dispose() {
    for (const batch of this.batches.values()) batch.dispose();
    this.batches.clear();
    this.copies = 0;
  }
}
