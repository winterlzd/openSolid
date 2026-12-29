import * as THREE from "three";
import type { DatumView, Snapshot, Vec3 } from "./mygo";
import type { SelectionItem } from "./viewport";

function v(p: Vec3) { return new THREE.Vector3(p.x, p.y, p.z); }

export function datumItem(d: DatumView): SelectionItem {
  return d.kind === "refFrame"
    ? { kind: "refFrame", id: d.id, label: d.name, point: d.pos, plane: { origin: d.pos, xdir: d.xdir, ydir: d.ydir } }
    : { kind: "refPoint", id: d.id, label: d.name, point: d.pos };
}

// A temporary marker must never collide with a user-supplied datum ID.
const stopKey = Symbol("extrusionStop");
type StopLabel = { id: typeof stopKey; pos: Vec3; name: string };

// Screen-space annotations have a constant hit area. Project the entire
// basis into camera space so a foreshortened axis never changes handedness.
export class DatumOverlay {
  private readonly labels = new Map<string | typeof stopKey, HTMLElement>();
  private stop: StopLabel | null = null;

  setExtrusionStop(point: Vec3 | null, name: string) {
    if (point ? this.stop?.pos === point && this.stop.name === name : !this.stop) return false;
    this.stop = point ? { id: stopKey, pos: point, name } : null;
    return true;
  }

  private segment?: SVGSVGElement;
  private witnesses: Vec3[] = [];
  setWitnesses(points: Vec3[]) {
    if (!points.length && !this.witnesses.length) return false;
    this.witnesses = points;
    return true;
  }
  private massPosition: Vec3 | null = null;
  private massMarker?: HTMLElement;

  setMassCenter(point: Vec3 | null) {
    const current = this.massPosition;
    if (point === current || (point && current && point.x === current.x && point.y === current.y && point.z === current.z)) return false;
    this.massPosition = point;
    return true;
  }

  private preview: DatumView | null = null;

  setPreview(next: DatumView | null) {
    if (this.preview === next) return false;
    this.preview = next;
    return true;
  }

  update(host: HTMLElement, snap: Snapshot | null, camera: THREE.Camera, width: number, height: number,
    hidden: Set<string>, selected: SelectionItem[], choose: (item: SelectionItem, e: PointerEvent) => void) {
    const hasDatums = !!(snap?.docType === "part" && !snap.sketch && ((snap.datums && snap.datums.length > 0) || this.preview || this.stop));
    if (!this.massPosition && this.witnesses.length !== 2 && !hasDatums && !this.massMarker && !this.segment && this.labels.size === 0) {
      return;
    }
    const center = this.massPosition && v(this.massPosition).project(camera);
    if (center && Math.abs(center.x) <= 1 && Math.abs(center.y) <= 1 && Math.abs(center.z) <= 1) {
      if (!this.massMarker) {
        this.massMarker = document.createElement("span");
        this.massMarker.className = "mass-marker";
        this.massMarker.style.left = "0px";
        this.massMarker.style.top = "0px";
        this.massMarker.style.willChange = "transform";
        this.massMarker.setAttribute("role", "img");
        this.massMarker.setAttribute("aria-label", "质心");
        host.append(this.massMarker);
      }
      this.massMarker.style.transform = `translate3d(${((1 + center.x) * width / 2).toFixed(1)}px,${((1 - center.y) * height / 2).toFixed(1)}px,0)`;
    } else if (this.massMarker) {
      this.massMarker.remove();
      this.massMarker = undefined;
    }
    if (this.witnesses.length === 2) {
      if (!this.segment) {
        this.segment = document.createElementNS("http://www.w3.org/2000/svg","svg");
        this.segment.style.cssText = "position:absolute;inset:0;width:100%;height:100%;pointer-events:none";
        this.segment.classList.add("measure-witness");
        host.append(this.segment);
      }
      const p = this.witnesses.map(w => v(w).project(camera));
      const dots = p.map(w => ({x:(w.x+1)*width/2,y:(1-w.y)*height/2}));
      const line = `M${dots[0]!.x},${dots[0]!.y} L${dots[1]!.x},${dots[1]!.y}`;
      this.segment.innerHTML = p.some(q => Math.abs(q.z)>1) ? "" :
        `<path d="${line}" stroke="white" stroke-width="4"/><path d="${line}" stroke="#c34d00" stroke-width="2" stroke-dasharray="6 2"/>
        ${dots.map(d => `<circle cx="${d.x}" cy="${d.y}" r="4" stroke="#a7400b" stroke-width="2" fill="#fff2b5"/>`).join("")}`;
    } else if (this.segment) { this.segment.remove(); this.segment = undefined; }
    const items: (DatumView | StopLabel)[] = snap?.docType === "part" && !snap.sketch
      ? (snap.datums ?? []).filter(d => !d.hidden && !d.error && d.id !== this.preview?.id &&
          !hidden.has(d.id) && !hidden.has(d.kind + ":" + d.id)) : [];
    if (this.preview && !snap?.sketch && snap?.docType === "part") items.push(this.preview);
    if (this.stop && snap?.docType === "part" && !snap.sketch && !snap.sketch3d) items.push(this.stop);
    const keep = new Set<string | typeof stopKey>();
    const positions: {x: number; y: number}[] = [];
    for (const d of items) {
      const ndc = v(d.pos).project(camera);
      if (Math.abs(ndc.z) > 1 || Math.abs(ndc.x) > 1 || Math.abs(ndc.y) > 1) continue;
      const x = (1 + ndc.x) * width / 2, y = (1 - ndc.y) * height / 2;
      const stop = d.id === stopKey;
      const frame = !stop && d.kind === "refFrame", trial = d === this.preview;
      const key = trial ? "_preview" : d.id;
      let el = this.labels.get(key);
      if (!el) {
        el = document.createElement(stop ? "span" : "button");
        if (stop) {
          el.dataset.extrusionStop = "vertex";
          el.setAttribute("role", "img");
        } else {
          el.setAttribute("type", "button");
        }
        el.style.left = "0px";
        el.style.top = "0px";
        el.style.willChange = "transform";
        el.innerHTML = '<i></i><span></span><svg width="108" height="108" viewBox="-54 -54 108 108"></svg>';
        host.append(el);
        this.labels.set(key, el);
      }
      keep.add(key);
      if (key !== stopKey && el.dataset.datum !== key) el.dataset.datum = key;
      const nextCls = ["datum-marker", frame ? "frame" : "point", trial || stop ? "trial" : "",
        !stop && selected.some(i => i.kind === d.kind && i.id === d.id) ? "selected" : ""].join(" ");
      if (el.className !== nextCls) el.className = nextCls;
      el.onpointerdown = stop ? null : e => {
        if (trial || e.button !== 0) return;
        e.stopPropagation();
        e.preventDefault();
        choose(datumItem(d), e);
      };
      const label = el.querySelector("span")!;
      if (label.textContent !== d.name) {
        label.textContent = d.name;
        if (stop) el.setAttribute("aria-label", d.name);
      }
      const dx = x > width - 124 ? -1 : 1;
      let yLabel = y + (frame ? 38 : -22);
      if (yLabel > height - 20 || yLabel < 12) yLabel = y - (frame ? 42 : -22);
      for (const q of positions) {
        if (Math.abs(x - q.x) < 96 && Math.abs(yLabel - q.y) < 17) yLabel = q.y + (y > height/2 ? -18 : 18);
      }
      positions.push({x, y:yLabel});
      label.style.transform = "translate(" + (dx === 1 ? "10px" : "calc(-100% - 10px)") + "," + (yLabel-y-8) + "px)";
      el.style.transform = `translate3d(${x.toFixed(1)}px,${y.toFixed(1)}px,0)`;
      const svg = el.querySelector("svg")!;
      if (!frame) {
        if (svg.childNodes.length > 0) svg.replaceChildren();
        continue;
      }
      const u = v(d.xdir), w = v(d.ydir);
      const axes = [u, w, u.clone().cross(w)];
      const nextMarkup = axes.map((dir,i) => {
        dir.transformDirection(camera.matrixWorldInverse);
        const a = (Math.atan2(-dir.y, dir.x) * 180/Math.PI).toFixed(1);
        const length = 38 * Math.hypot(dir.x, dir.y);
        const color = ["#cc413c", "#218644", "#1d69ce"][i];
        if (length < 6) return "";
        return `<g fill="${color}"><g transform="rotate(${a})"><path stroke="${color}" stroke-width="2" d="M0 0H${length.toFixed(1)}"/><path d="M${length.toFixed(1)} 0l-6 3v-6Z"/></g>
          <text x="${(46*dir.x).toFixed(1)}" y="${(-46*dir.y+4).toFixed(1)}" text-anchor="middle">${"XYZ"[i]}</text></g>`;
      }).join("");
      if (svg.dataset.sig !== nextMarkup) {
        svg.dataset.sig = nextMarkup;
        svg.innerHTML = nextMarkup;
      }
    }
    for (const [key, el] of this.labels) if (!keep.has(key)) { el.remove(); this.labels.delete(key); }
  }
}
