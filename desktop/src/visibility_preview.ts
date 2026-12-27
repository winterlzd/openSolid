import * as THREE from "three";
import type { Snapshot } from "./mygo";
import { DeferredBounds } from "./viewport_pages";

// The overlay is independent from selection, interference, picking and the
// normal assembly batches. It borrows geometry but owns its single material.
export class HiddenPreview {
  readonly root = new THREE.Group();
  private readonly bounds = new DeferredBounds();
  private readonly tint = new THREE.MeshBasicMaterial({
    color: 0x599bda, transparent: true, opacity: .34, depthWrite: false,
    depthTest: false, side: THREE.DoubleSide,
  });

  constructor() {
    this.root.visible = false;
    this.bounds.lines.material.depthTest = false;
    this.bounds.lines.renderOrder = 9;
    this.tint.forceSinglePass = true;
  }

  show(s: Snapshot, meshes: Iterable<THREE.Mesh>) {
    this.root.clear();
    // Keep lightweight and paused documents within the normal paging
    // budgets. Unloaded occurrences get outlines at their display poses.
    this.bounds.update(s, true);
    if (this.bounds.lines.visible) this.root.add(this.bounds.lines);
    for (const source of meshes) {
      source.updateWorldMatrix(true, false);
      const ghost = new THREE.Mesh(source.geometry, this.tint);
      ghost.matrixAutoUpdate = false;
      ghost.matrix.copy(source.matrixWorld);
      ghost.renderOrder = 8;
      this.root.add(ghost);
    }
    return this.root.visible = this.root.children.length > 0;
  }

  hide() {
    this.root.visible = false;
    this.root.clear();
    this.bounds.clear();
  }

  dispose() {
    this.hide();
    this.tint.dispose();
    this.bounds.lines.geometry.dispose();
    this.bounds.lines.material.dispose();
  }
}
