import type { JointView, LimitReading, MateRef, MateView } from "./mygo";
import type { MateDraft } from "./ui_assembly";
import { escapeHTML, fromUserUnit, unitLabel, type UnitSystem } from "./ui";

export function isLimit(kind: string): boolean {
  return kind === "limitDistance" || kind === "limitAngle";
}

function hasPlane(ref: MateRef) {
  return ref.refKind === "plane" || (ref.refKind === "face" && (ref.radius ?? 0) <= 1e-9);
}

export function canFlipLimit(kind: string, refs: MateRef[]) {
  return kind === "limitAngle" || (kind === "limitDistance" && refs.some(hasPlane));
}

export function limitDefaults(kind: string) {
  return { min: 0, max: kind === "limitAngle" ? 90 : 50 };
}

const statusText = { inside: "范围内", lower: "下限", upper: "上限", outside: "超限", locked: "锁定" };

function formatTravel(value: number, angle: boolean, units: UnitSystem) {
  const v = angle ? value : value / fromUserUnit(1, units);
  return String(Number(v.toFixed(units === "MKS" ? 7 : units === "IPS" ? 5 : 4)));
}

export function travelLabel(m: MateView, units: UnitSystem) {
  const angle = m.kind === "limitAngle";
  const fmt = (n: number) => formatTravel(n, angle, units);
  const unit = angle ? "°" : " " + unitLabel(units);
  const bounds = `${fmt(m.min)} … ${fmt(m.max)}${unit}`;
  return m.limit ? `${fmt(m.limit.value)}${unit} · ${statusText[m.limit.status]} [${bounds}]` : bounds;
}

function readingHTML(reading: LimitReading | undefined, units: UnitSystem) {
  if (!reading) return "选择两个有效参考以预览行程";
  const r = reading, angle = r.unit === "deg";
  const unit = angle ? "°" : " " + unitLabel(units);
  const fmt = (n: number) => formatTravel(n, angle, units) + unit;
  const pct = r.max > r.min ? Math.max(0, Math.min(100, r.toLower / (r.max - r.min) * 100)) : 50;
  return `<div class="travel-value"><span>当前位置</span><b>${fmt(r.value)}</b><span>${statusText[r.status]}</span></div>
    <div class="travel-track" aria-hidden="true"><i style="left:${pct}%"></i></div>
    <div class="travel-remaining"><span>距下限 ${fmt(r.toLower)}</span><span>距上限 ${fmt(r.toUpper)}</span></div>`;
}

export function renderTravel(host: HTMLElement, reading: LimitReading | undefined, units: UnitSystem, invalid = false) {
  const output = host.querySelector<HTMLElement>("#mate-travel");
  if (output) output.innerHTML = invalid ? "当前设置无法预览" : readingHTML(reading, units);
}

export function limitFields(draft: MateDraft, units: UnitSystem) {
  if (!isLimit(draft.kind)) return "";
  const angle = draft.kind === "limitAngle";
  const canFlip = canFlipLimit(draft.kind, draft.refs.map(r => r.ref));
  const defaults = limitDefaults(draft.kind);
  const input = (key: "min" | "max", title: string) => {
    const value = draft[key] ?? defaults[key];
    // Keep full bounds in model units until the corresponding field is edited.
    const display = angle ? value : Number((value / fromUserUnit(1, units)).toPrecision(13));
    return `<div class="pm-row"><label for="mate-${key}">${title}</label>
      <input type="number" step="any" id="mate-${key}" required ${angle ? 'min="0" max="180"' : ""}
        value="${Number.isFinite(display) ? display : ""}"><span class="unit">${angle ? "°" : unitLabel(units)}</span></div>`;
  };
  return `<div class="mate-limits">${input("min", "下限")}${input("max", "上限")}
    ${canFlip ? `<label class="pm-check"><input type="checkbox" id="mate-reverse" ${draft.flip ? "checked" : ""}>${angle ? "按补角计算" : "反向测量"}</label>` : ""}
    <div id="mate-travel" role="status">${readingHTML(draft.limit, units)}</div>
    <div class="pm-note">${angle ? "夹角范围为 0° 至 180°。" : canFlip ? "沿参考平面法向测量，距离可为负。" : "点距和轴线间距不能为负。"}上下限相等时锁定。</div>
  </div>`;
}

export function bindLimitFields(wrap: HTMLElement, draft: MateDraft, units: UnitSystem, update: (patch: Partial<MateDraft>) => void) {
  for (const key of ["min", "max"] as const) {
    const el = wrap.querySelector<HTMLInputElement>("#mate-" + key);
    el?.addEventListener("input", () => {
      const v = el.valueAsNumber;
      update({ [key]: draft.kind === "limitAngle" ? v : fromUserUnit(v, units) });
    });
  }
}

type JointAction = (id: string, target: number, preview: boolean) => Promise<void>;

// The range thumb follows the constrained reading, even during a drag which
// also moves another component. Only explicit slider changes drive the joint.
export function refreshMoveLimits(host: ParentNode, mates: (MateView | JointView)[], units: UnitSystem) {
  host.querySelectorAll<HTMLElement>("[data-joint]").forEach(row => {
    const r = mates.find(m => m.id === row.dataset.joint)?.limit;
    if (!r) return;
    const slider = row.querySelector<HTMLInputElement>("[type=range]")!;
    row.querySelector("output")!.textContent = statusText[r.status];
    if (slider.matches(":active")) return;
    slider.value = String(r.value);
    const number = row.querySelector<HTMLInputElement>("[type=number]")!;
    if (number !== document.activeElement) number.value = formatTravel(r.value, r.unit === "deg", units);
  });
}

export function mountMoveLimits(wrap: HTMLElement, mates: MateView[], compId: string, units: UnitSystem, move: JointAction, joints: JointView[] = []) {
  const matches = (ref: MateRef) => ref.componentId === compId || (ref.subPath && `${ref.componentId}/${ref.subPath}` === compId);
  const active = [
    ...mates.filter(m => m.limit && (matches(m.refA) || matches(m.refB))),
    ...joints.filter(j => j.limit && (j.id.startsWith(compId + "/") || j.members?.includes(compId))),
  ];
  if (!active.length) return;
  const group = document.createElement("div");
  group.className = "pm-group";
  group.innerHTML = '<div class="pm-group-hd">限位定位</div>';
  wrap.querySelector(".pm-body > .pm-group")?.after(group);
  for (const m of active) {
    const r = m.limit!;
    const angle = r.unit === "deg", unit = angle ? "°" : unitLabel(units);
    const fmt = (n: number) => formatTravel(n, angle, units);
    const row = document.createElement("div");
    row.dataset.joint = m.id;
    row.className = "pm-group-body position-mate";
    const disabled = r.status === "locked" || r.status === "outside" ? "disabled" : "";
    row.innerHTML = `<div class="travel-value"><b>${escapeHTML(m.name)}</b><output>${statusText[r.status]}</output></div>
      <input type="range" aria-label="${escapeHTML(m.name)}行程" min="${r.min}" max="${r.max}" step="any" value="${r.value}" ${disabled}>
      <div class="travel-remaining"><span>${fmt(r.min)} ${unit}</span><span>${fmt(r.max)} ${unit}</span></div>
      <div class="pm-row"><input type="number" step="any" aria-label="${escapeHTML(m.name)}目标" value="${fmt(r.value)}" ${disabled}>
        <span class="unit">${unit}</span><button class="relbtn" type="button" ${disabled}>定位</button></div>
      <div class="pm-error" role="alert" hidden></div>`;
    group.appendChild(row);
    const slider = row.querySelector<HTMLInputElement>("[type=range]")!;
    const number = row.querySelector<HTMLInputElement>("[type=number]")!;
    const error = row.querySelector<HTMLElement>(".pm-error")!;
    const apply = async (target: number, preview: boolean) => {
      error.hidden = true;
      try {
        if (!Number.isFinite(target)) throw new Error("请输入目标位置");
        await move(m.id, target, preview);
      } catch (e) {
        const live = row.isConnected ? row : document.querySelector<HTMLElement>('[data-joint="' + CSS.escape(m.id) + '"]');
        if (!live) return;
        const alert = live.querySelector<HTMLElement>(".pm-error")!;
        alert.textContent = e instanceof Error ? e.message : String(e);
        alert.hidden = false;
        if (row.isConnected) slider.value = String(r.value);
      }
    };
    let frame = 0;
    const cancelFrame = () => { cancelAnimationFrame(frame); frame = 0; };
    slider.addEventListener("input", () => {
      number.value = fmt(slider.valueAsNumber);
      row.querySelector("output")!.textContent = slider.valueAsNumber === r.min ? "下限" : slider.valueAsNumber === r.max ? "上限" : "范围内";
      if (!frame) frame = requestAnimationFrame(() => {
        frame = 0;
        if (row.isConnected) void apply(slider.valueAsNumber, true);
      });
    });
    slider.addEventListener("change", () => {
      cancelFrame();
      if (row.isConnected) void apply(slider.valueAsNumber, false);
    });
    slider.addEventListener("pointercancel", () => {
      cancelFrame();
      slider.value = String(r.value);
      number.value = fmt(r.value);
      void apply(r.value, true);
    });
    number.addEventListener("input", () => { number.dataset.edited = "yes"; });
    const submit = () => {
      number.dataset.edited = "no";
      const v = number.valueAsNumber;
      // Map entered display endpoints back to the exact range (e.g. inches).
      const target = v === Number(fmt(r.min)) ? r.min : v === Number(fmt(r.max)) ? r.max : angle ? v : fromUserUnit(v, units);
      void apply(target, false);
    };
    row.querySelector("button")!.addEventListener("click", submit);
    number.addEventListener("keydown", e => {
      if (e.key === "Enter") { e.preventDefault(); e.stopPropagation(); submit(); }
    });
  }
}
