import * as THREE from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";
import { LineMaterial } from "three/examples/jsm/lines/LineMaterial.js";

// Scratch lines for interactive sketch tools. Reuse both GPU buffers and
// shader variants as a cursor moves; only grow on a longer curve or trail.
export class SketchLines extends THREE.Group {
  private readonly solid: LineSegments2[] = [];
  private readonly dashed: LineSegments2[] = [];
  private solidCount = 0;
  private dashCount = 0;

  constructor(private readonly order: number, private readonly opacity: number) {
    super();
  }

  begin() {
    const hadLines = this.solidCount + this.dashCount > 0;
    for (let i = 0; i < this.solidCount; i++) this.solid[i]!.visible = false;
    for (let i = 0; i < this.dashCount; i++) this.dashed[i]!.visible = false;
    this.solidCount = this.dashCount = 0;
    return hadLines;
  }

  get active() {
    return this.solidCount + this.dashCount > 0;
  }

  draw(positions: number[], color: string, width: number, dashed = false) {
    if (positions.length < 6) return;
    const lines = dashed ? this.dashed : this.solid;
    const index = dashed ? this.dashCount++ : this.solidCount++;
    let line = lines[index];
    const count = positions.length / 6;
    if (!line || line.geometry.getAttribute("instanceStart").count < count) {
      const capacity = 2 ** Math.ceil(Math.log2(count));
      const geometry = new LineSegmentsGeometry();
      geometry.setPositions(new Float32Array(6 * capacity));
      const start = geometry.getAttribute("instanceStart") as THREE.InterleavedBufferAttribute;
      start.data.setUsage(THREE.DynamicDrawUsage);
      if (dashed) {
        const distance = new THREE.InstancedInterleavedBuffer(new Float32Array(capacity * 2), 2, 1);
        distance.setUsage(THREE.DynamicDrawUsage);
        geometry.setAttribute("instanceDistanceStart", new THREE.InterleavedBufferAttribute(distance, 1, 0));
        geometry.setAttribute("instanceDistanceEnd", new THREE.InterleavedBufferAttribute(distance, 1, 1));
      }
      if (line) {
        line.geometry.dispose();
        line.geometry = geometry;
      } else {
        const material = new LineMaterial({
          dashed, dashSize: 2.5, gapSize: 2, transparent: true, opacity: this.opacity, depthTest: false,
        });
        line = new LineSegments2(geometry, material);
        line.renderOrder = this.order;
        line.frustumCulled = false;
        lines.push(line);
        this.add(line);
      }
    }

    const g = line.geometry;
    line.visible = true;
    line.material.color.set(color);
    line.material.linewidth = width;
    g.instanceCount = count; // never draw the tail from a previous, longer curve
    const coords = (g.getAttribute("instanceStart") as THREE.InterleavedBufferAttribute).data;
    coords.array.set(positions);
    coords.clearUpdateRanges();
    coords.addUpdateRange(0, positions.length);
    coords.needsUpdate = true;
    if (dashed) {
      const distance = (g.getAttribute("instanceDistanceStart") as THREE.InterleavedBufferAttribute).data;
      let length = 0;
      for (let i = 0, j = 0; i < positions.length; i += 6) {
        const dx = positions[i + 3]! - positions[i]!;
        const dy = positions[i + 4]! - positions[i + 1]!;
        const dz = positions[i + 5]! - positions[i + 2]!;
        distance.array[j++] = length;
        length += Math.sqrt(dx * dx + dy * dy + dz * dz);
        distance.array[j++] = length;
      }
      distance.clearUpdateRanges();
      distance.addUpdateRange(0, count * 2);
      distance.needsUpdate = true;
    }
  }

  dispose() {
    for (const line of this.children as LineSegments2[]) {
      line.geometry.dispose();
      line.material.dispose();
    }
    this.clear();
    this.solidCount = this.dashCount = this.solid.length = this.dashed.length = 0;
  }
}
