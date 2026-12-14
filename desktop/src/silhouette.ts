import type { Vec3 } from "./mygo";

// Static topology, dynamic eye. The sign of the plane equation at the camera
// is shared by all three edges of a triangle, even under perspective zoom.
export class Silhouette {
  private readonly planes: Float64Array;
  private readonly sides: Uint8Array;
  private readonly pairs: Uint32Array;
  private readonly segments: Float32Array;

  constructor(edges: number[], vertices: Vec3[], normals: Vec3[]) {
    const count = edges.length / 4;
    this.segments = new Float32Array(count * 6);
    this.pairs = new Uint32Array(count * 2);

    const ids = new Int32Array(count === 0 ? 0 : normals.length).fill(-1);
    let faces = 0;
    for (let i = 0; i < edges.length; i += 4) {
      for (let side = 0; side < 2; side++) {
        const t = edges[i + side]!;
        if (ids[t] === -1) ids[t] = faces++;
        this.pairs[i / 2 + side] = ids[t]!;
      }
    }
    this.planes = new Float64Array(faces * 4);
    this.sides = new Uint8Array(faces);
    for (let i = 0, k = 0; i < edges.length; i += 4) {
      for (let side = 0; side < 2; side++) {
        const v = vertices[edges[i + side + 2]!]!;
        this.segments[k++] = v.x;
        this.segments[k++] = v.y;
        this.segments[k++] = v.z;
        const t = edges[i + side]!;
        if (ids[t] === -1) continue;
        const j = ids[t]! * 4;
        const n = normals[t]!;
        this.planes[j] = n.x;
        this.planes[j + 1] = n.y;
        this.planes[j + 2] = n.z;
        this.planes[j + 3] = n.x * v.x + n.y * v.y + n.z * v.z;
        ids[t] = -1;
      }
    }
  }

  get length() {
    return this.pairs.length / 2;
  }

  // Return the number of floats written, for BufferAttribute.addUpdateRange.
  write(eye: Vec3, out: Float32Array, parallel = false): number {
    const { planes, pairs, segments, sides } = this;
    const { x, y, z } = eye;
    for (let i = 0, plane = 0; i < sides.length; i++, plane += 4) {
      sides[i] = planes[plane]! * x + planes[plane + 1]! * y + planes[plane + 2]! * z >= (parallel ? 0 : planes[plane + 3]!) ? 1 : 0;
    }
    let end = 0;
    for (let i = 0; i < pairs.length; i += 2) {
      if (sides[pairs[i]!] === sides[pairs[i + 1]!]) continue;
      const a = i * 3;
      for (let k = a; k < a + 6; k++) out[end++] = segments[k]!;
    }
    return end;
  }
}
