import { BufferAttribute, BufferGeometry, type Mesh } from "three";

export interface FaceTarget {
  mesh: Mesh;
  triToFace: Int32Array;
  faceGroups: {faceId: number}[];
}

interface Mask {
  original: BufferGeometry;
  hidden: Set<number>;
  geometry: BufferGeometry;
  indices: BufferAttribute;
}

function releaseMask(geometry: BufferGeometry) {
  // Only the temporary index belongs to the mask. Attributes and the
  // picking tree on the original remain live in other instances.
  for (const key of Object.keys(geometry.attributes)) geometry.deleteAttribute(key);
  geometry.dispose();
}

/** Temporary "Select Other" face visibility, scoped to a single popup. */
export class OtherFaces {
  private masks = new Map<Mesh, Mask>();

  hide(target: FaceTarget, faceId: number): boolean {
    const { mesh, triToFace, faceGroups } = target;
    const group = faceGroups.findIndex(f => f.faceId === faceId);
    if (group < 0) return false;
    let mask = this.masks.get(mesh);
    if (!mask) {
      const original = mesh.geometry;
      const geometry = new BufferGeometry();
      for (const [key, attribute] of Object.entries(original.attributes)) geometry.setAttribute(key, attribute);
      const indices = new BufferAttribute(new Uint32Array(triToFace.length * 3), 1);
      for (let i = 0; i < indices.count; i++) indices.setX(i, original.index?.getX(i) ?? i);
      geometry.setIndex(indices);
      geometry.boundingSphere = original.boundingSphere;
      geometry.boundingBox = original.boundingBox;
      mask = { original, geometry, indices, hidden: new Set() };
      this.masks.set(mesh, mask);
      mesh.geometry = geometry;
    }
    if (mask.hidden.has(group)) return false;
    mask.hidden.add(group);
    // Collapse hidden triangles in-place. Removing them would change
    // faceIndex and give later raycasts the wrong topology and mate IDs.
    for (let t = 0; t < triToFace.length; t++) {
      if (triToFace[t] === group) mask.indices.array.fill(0, 3*t, 3*t+3);
    }
    mask.indices.needsUpdate = true;
    return true;
  }

  restore() {
    if (this.masks.size === 0) return false;
    for (const [mesh, { original, geometry }] of this.masks) {
      if (mesh.geometry === geometry) mesh.geometry = original;
      releaseMask(geometry);
    }
    this.masks.clear();
    return true;
  }
}
