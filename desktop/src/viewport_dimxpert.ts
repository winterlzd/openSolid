import * as THREE from "three";
import type { DimXpertView, Vec3 } from "./mygo";
import { formatDimXpertDimension, gdtModSym, gdtSymbol } from "./ui_dimxpert";

export interface DimXpertViewportCallbacks {
  onSelect?(kind: "datum" | "dimension" | "gdt", id: string, faceId?: string): void;
  onEdit?(kind: "datum" | "dimension" | "gdt", id: string): void;
  onDelete?(kind: "datum" | "dimension" | "gdt", id: string): void;
}

interface PMICalloutEntry {
  id: string;
  worldPos: THREE.Vector3;
  el: HTMLElement;
}

interface BodyFaceGeoRef {
  visible: boolean;
  faceGroups: { topoId?: string; positions: Float32Array }[];
}

function v3(p: Vec3): THREE.Vector3 {
  return new THREE.Vector3(p.x, p.y, p.z);
}

function disposeGroup(group: THREE.Group) {
  while (group.children.length > 0) {
    const ch = group.children.pop()!;
    group.remove(ch);
    if ((ch as THREE.Mesh).geometry) (ch as THREE.Mesh).geometry.dispose();
    const mat = (ch as THREE.Mesh).material;
    if (Array.isArray(mat)) mat.forEach((m) => m.dispose());
    else if (mat) mat.dispose();
  }
}

export class DimXpertViewportLayer {
  readonly root = new THREE.Group();
  private readonly tolStatusGroup = new THREE.Group();
  private readonly pmiGroup = new THREE.Group();
  private readonly overlayEl: HTMLElement;
  private callouts: PMICalloutEntry[] = [];
  private callbacks: DimXpertViewportCallbacks = {};
  private readonly projVec = new THREE.Vector3();
  private lastDx: DimXpertView | null = null;
  private selectedId: string | null = null;
  private visible = true;

  constructor(overlayHost: HTMLElement) {
    this.root.add(this.tolStatusGroup, this.pmiGroup);
    this.overlayEl = document.createElement("div");
    this.overlayEl.className = "pmi-overlay";
    overlayHost.appendChild(this.overlayEl);
  }

  setCallbacks(cb: DimXpertViewportCallbacks) {
    this.callbacks = cb;
  }

  setVisible(v: boolean) {
    this.visible = v;
    this.root.visible = v;
    this.overlayEl.style.display = v ? "" : "none";
  }

  setSelectedId(id: string | null, bodies: BodyFaceGeoRef[]) {
    if (this.selectedId === id) return;
    this.selectedId = id;
    this.update(this.lastDx, bodies);
  }

  update(dx: DimXpertView | null | undefined, bodies: BodyFaceGeoRef[]) {
    this.lastDx = dx ?? null;
    disposeGroup(this.tolStatusGroup);
    disposeGroup(this.pmiGroup);
    this.overlayEl.replaceChildren();
    this.callouts = [];

    if (!dx) return;

    // 1. Tolerance Status Face Coloring (Green = fully, Yellow = under, Red = over)
    if (dx.showToleranceStatus && dx.faceStatuses && dx.faceStatuses.length > 0) {
      const statusMap = new Map<string, string>();
      for (const st of dx.faceStatuses) {
        statusMap.set(st.faceId, st.status);
      }
      const colorFor = (status: string): number => {
        if (status === "fully") return 0x2ecc71;
        if (status === "over") return 0xe53935;
        return 0xf5c518;
      };
      for (const b of bodies) {
        if (!b.visible) continue;
        for (const fg of b.faceGroups) {
          if (!fg.topoId || !fg.positions || fg.positions.length < 9) continue;
          const st = statusMap.get(fg.topoId);
          if (!st) continue;
          const geo = new THREE.BufferGeometry();
          geo.setAttribute("position", new THREE.BufferAttribute(fg.positions, 3));
          geo.computeVertexNormals();
          const mat = new THREE.MeshLambertMaterial({
            color: colorFor(st),
            transparent: true,
            opacity: 0.42,
            side: THREE.DoubleSide,
            depthWrite: false,
            polygonOffset: true,
            polygonOffsetFactor: -1.5,
            polygonOffsetUnits: -1.5,
          });
          const mesh = new THREE.Mesh(geo, mat);
          mesh.renderOrder = 8;
          this.tolStatusGroup.add(mesh);
        }
      }
    }

    // 2. 3D PMI Leaders + Projected Callouts
    if (!dx.showAnnotations) return;

    const addLeader = (from: THREE.Vector3, to: THREE.Vector3, selected: boolean) => {
      const len = from.distanceTo(to);
      if (len < 1e-4) return;
      const color = selected ? 0xff8b1a : 0x1d5fa7;
      const lineGeo = new THREE.BufferGeometry().setFromPoints([from, to]);
      const lineMat = new THREE.LineBasicMaterial({ color, depthTest: true });
      const line = new THREE.Line(lineGeo, lineMat);
      line.renderOrder = 18;
      this.pmiGroup.add(line);

      // Arrowhead cone at `from` pointing toward `from` along `from - to`
      const coneLen = Math.min(2.6, Math.max(1.0, len * 0.16));
      const coneRad = coneLen * 0.34;
      const coneGeo = new THREE.ConeGeometry(coneRad, coneLen, 10);
      const coneMat = new THREE.MeshBasicMaterial({ color });
      const cone = new THREE.Mesh(coneGeo, coneMat);
      const dir = new THREE.Vector3().subVectors(from, to).normalize();
      cone.position.copy(from).addScaledVector(dir, -coneLen * 0.5);
      cone.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), dir);
      cone.renderOrder = 19;
      this.pmiGroup.add(cone);
    };

    const registerChip = (
      kind: "datum" | "dimension" | "gdt",
      id: string,
      faceId: string | undefined,
      worldPos: THREE.Vector3,
      el: HTMLElement,
    ) => {
      el.addEventListener("click", (e) => {
        e.stopPropagation();
        this.callbacks.onSelect?.(kind, id, faceId);
      });
      el.addEventListener("dblclick", (e) => {
        e.stopPropagation();
        this.callbacks.onEdit?.(kind, id);
      });
      const del = document.createElement("button");
      del.type = "button";
      del.className = "pmi-del";
      del.title = "删除";
      del.textContent = "×";
      del.addEventListener("click", (e) => {
        e.stopPropagation();
        this.callbacks.onDelete?.(kind, id);
      });
      el.appendChild(del);
      this.overlayEl.appendChild(el);
      this.callouts.push({ id, worldPos, el });
    };

    // Datums
    for (const dt of dx.datums) {
      const sel = this.selectedId === dt.id;
      const a = v3(dt.anchor);
      const t = v3(dt.leaderEnd);
      addLeader(a, t, sel);
      const el = document.createElement("div");
      el.className = `pmi-chip pmi-datum ${sel ? "selected" : ""} ${dt.error ? "err" : ""}`;
      el.innerHTML = `<span class="pmi-datum-box">${dt.label}</span>`;
      registerChip("datum", dt.id, dt.faceId, t, el);
    }

    // Dimensions
    for (const dim of dx.dimensions) {
      const sel = this.selectedId === dim.id;
      const a1 = v3(dim.anchor);
      const t = v3(dim.textPos);
      addLeader(a1, t, sel);
      if (dim.anchor2 && (Math.abs(dim.anchor2.x) + Math.abs(dim.anchor2.y) + Math.abs(dim.anchor2.z) > 1e-4)) {
        const a2 = v3(dim.anchor2);
        if (a2.distanceTo(a1) > 1e-3) addLeader(a2, t, sel);
      }
      const el = document.createElement("div");
      el.className = `pmi-chip pmi-dim ${sel ? "selected" : ""} ${dim.error ? "err" : ""}`;
      const txt = document.createElement("span");
      txt.textContent = formatDimXpertDimension(dim);
      el.appendChild(txt);
      registerChip("dimension", dim.id, dim.faceId, t, el);
    }

    // GD&T Frames
    for (const g of dx.gdts) {
      const sel = this.selectedId === g.id;
      const a = v3(g.anchor);
      const t = v3(g.textPos);
      addLeader(a, t, sel);
      const el = document.createElement("div");
      el.className = `pmi-chip pmi-gdt ${sel ? "selected" : ""} ${g.error ? "err" : ""}`;
      const cells: string[] = [
        gdtSymbol(g.characteristic),
        `${g.diameterZone ? "Ø" : ""}${Math.round(g.tolerance * 1000) / 1000}${gdtModSym(g.materialCondition)}`,
      ];
      if (g.datum1) cells.push(`${g.datum1}${gdtModSym(g.datum1Mod)}`);
      if (g.datum2) cells.push(`${g.datum2}${gdtModSym(g.datum2Mod)}`);
      if (g.datum3) cells.push(`${g.datum3}${gdtModSym(g.datum3Mod)}`);
      for (const c of cells) {
        const sp = document.createElement("span");
        sp.className = "pmi-gdt-cell";
        sp.textContent = c;
        el.appendChild(sp);
      }
      registerChip("gdt", g.id, g.faceId, t, el);
    }
  }

  updateScreenPositions(camera: THREE.Camera, width: number, height: number) {
    if (!this.visible || this.callouts.length === 0 || width <= 0 || height <= 0) return;
    for (const item of this.callouts) {
      this.projVec.copy(item.worldPos).project(camera);
      if (this.projVec.z > 1 || this.projVec.z < -1) {
        item.el.style.display = "none";
        continue;
      }
      const sx = (this.projVec.x * 0.5 + 0.5) * width;
      const sy = (-this.projVec.y * 0.5 + 0.5) * height;
      item.el.style.display = "";
      item.el.style.transform = `translate(-50%, -50%) translate3d(${sx.toFixed(1)}px, ${sy.toFixed(1)}px, 0)`;
    }
  }

  dispose() {
    disposeGroup(this.tolStatusGroup);
    disposeGroup(this.pmiGroup);
    this.overlayEl.remove();
  }
}
