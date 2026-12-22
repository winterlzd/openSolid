import type { ComponentView, LinearTravelOptions, LinearTravelResult, TravelEndpoint, Vec3 } from "./mygo";
import { escapeHTML, fromUserUnit, unitLabel, type UnitSystem } from "./ui";

// Only the displayed transform is interpolated during playback. The positions
// and mass centres at the measured ends come from the same immutable study.
export function showTravelStudy(parts: ComponentView[], selected: string[], units: UnitSystem, actions: {
  scan(options: LinearTravelOptions, signal: AbortSignal): Promise<LinearTravelResult>;
  present(id: string, pos: Vec3): void;
  restore(): void;
}) {
  if (document.querySelector(".travel-dialog[open]")) return;
  const moving = parts.find(c => c.id === selected[0]) ?? parts.find(c => !c.fixed) ?? parts[1];
  const fixed = parts.find(c => c.id === selected[1] && c !== moving) ?? parts.find(c => c !== moving);
  if (!moving || !fixed) throw new Error("请选择两个未压缩的零件实例");
  const options = (current: ComponentView) => parts.map(c =>
    `<option value="${escapeHTML(c.id)}" ${c === current ? "selected" : ""}>${escapeHTML(c.name)} · ${escapeHTML(c.id)}</option>`).join("");
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog drive-dialog travel-dialog";
  dialog.setAttribute("aria-label", "直线行程检查");
  const u = unitLabel(units);
  const fmt = (mm: number) => String(Number((mm / fromUserUnit(1, units)).toFixed(units === "MKS" ? 9 : 7)));
  const xyz = (v: Vec3) => [v.x, v.y, v.z].map(fmt).join(", ");
  dialog.innerHTML = `<form>
    <header><strong>直线行程检查</strong><button type="button" data-close aria-label="关闭">×</button></header>
    <section>
      <fieldset>
        <label>移动件<select name="moving">${options(moving)}</select></label>
        <label>参照件<select name="fixed">${options(fixed)}</select></label>
        <label>世界方向<select name="axis"><option>X</option><option>Y</option><option selected>Z</option></select></label>
        <label>起始偏移 (${u})<input name="lo" type="number" step="any" value="0" required></label>
        <label>结束偏移 (${u})<input name="hi" type="number" step="any" value="${fmt(200)}" required></label>
        <label>采样区间数<input name="intervals" type="number" min="2" max="64" value="12" required></label>
        <label>边界容差 (${u})<input name="tolerance" type="number" step="any" min="${1e-5 / fromUserUnit(1, units)}" max="${1 / fromUserUnit(1, units)}" value="${fmt(0.001)}" required></label>
      </fieldset>
      <p>只检查所选两件，按装配位置试移，允许接触。忽略固定与配合，不修改文档。小于步长的干涉可能漏检。</p>
      <div role="status"></div>
      <div data-result hidden>
        <select aria-label="行程区间" name="range"></select>
        <output></output>
        <div class="drive-motion"><button type="button" data-play>▶ 播放</button><input type="range" aria-label="行程进度" min="0" max="1" step="0.001" value="0"></div>
        <p data-current></p>
      </div>
    </section>
    <footer><span role="alert"></span><button type="button" data-close>关闭</button><button type="submit" class="design-primary">检查</button></footer>
  </form>`;
  const form = dialog.querySelector("form")!;
  const fields = form.querySelector("fieldset")!;
  const alert = form.querySelector<HTMLElement>("[role=alert]")!;
  const status = form.querySelector<HTMLElement>("[role=status]")!;
  const ok = form.querySelector<HTMLButtonElement>("[type=submit]")!;
  const result = form.querySelector<HTMLElement>("[data-result]")!;
  const ranges = form.querySelector<HTMLSelectElement>("[name=range]")!;
  const progress = form.querySelector<HTMLInputElement>("[type=range]")!;
  const play = form.querySelector<HTMLButtonElement>("[data-play]")!;
  const current = form.querySelector<HTMLElement>("[data-current]")!;
  let study: LinearTravelResult | undefined;
  const lifetime = new AbortController();
  let frame = 0;
  function stop() {
    cancelAnimationFrame(frame);
    frame = 0;
    play.textContent = "▶ 播放";
  }
  function reset() {
    stop();
    if (study) actions.restore();
    study = undefined;
    result.hidden = true;
    status.textContent = alert.textContent = "";
  }
  function preview() {
    const span = study?.ranges[ranges.selectedIndex];
    if (!study || !span) return;
    const t = progress.valueAsNumber;
    const pos = span.start.position;
    const d = study.direction;
    const delta = span.span * t;
    try {
      actions.present(study.componentId, {x: pos.x + delta*d.x, y: pos.y + delta*d.y, z: pos.z + delta*d.z});
      current.textContent = `预览偏移 ${fmt(span.start.offset+delta)} ${u}`;
    } catch (err) {
      reset();
      alert.textContent = err instanceof Error ? err.message : String(err);
    }
  }
  function showRange() {
    stop();
    const span = study?.ranges[ranges.selectedIndex];
    if (!span) return;
    const label = (e: TravelEndpoint) => e.blockedOffset == null ? "扫描端点" : "干涉边界";
    const endpoint = (e: TravelEndpoint) => `<span>${label(e)}</span><strong>${fmt(e.offset)} ${u}</strong>
      <span>两件重心</span><strong>${xyz(e.centerOfMass)} ${u}</strong>`;
    form.querySelector("output")!.innerHTML = `${endpoint(span.start)}${endpoint(span.end)}<span>区间长度</span><strong>${fmt(span.span)} ${u}</strong>`;
    progress.value = "0";
    progress.disabled = play.disabled = span.span === 0;
    preview();
  }
  fields.oninput = reset;
  ranges.onchange = showRange;
  progress.oninput = () => { stop(); preview(); };
  play.onclick = () => {
    if (frame) return stop();
    if (progress.valueAsNumber === 1) progress.value = "0";
    const start = performance.now() - progress.valueAsNumber * 2400;
    play.textContent = "Ⅱ 暂停";
    const tick = (now: number) => {
      progress.valueAsNumber = Math.min(1, (now-start)/2400);
      preview();
      if (!study || !dialog.open || progress.valueAsNumber >= 1) stop();
      else frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
  };
  form.onsubmit = async event => {
    event.preventDefault();
    if (ok.disabled) return;
    reset();
    const data = new FormData(form);
    const axis = data.get("axis");
    const mm = (key: string) => fromUserUnit(Number(data.get(key)), units);
    ok.disabled = fields.disabled = true;
    status.textContent = "正在用 OCCT 检查各采样位置…";
    try {
      const report = await actions.scan({ componentId: String(data.get("moving")), againstId: String(data.get("fixed")),
        direction: { x: Number(axis === "X"), y: Number(axis === "Y"), z: Number(axis === "Z") },
        minOffset: mm("lo"), maxOffset: mm("hi"), intervals: Number(data.get("intervals")), tolerance: mm("tolerance") }, lifetime.signal);
      if (!dialog.open) return;
      study = report;
      status.textContent = `${report.checks} 次检查 · 步长 ${fmt(report.step)} ${u} · 两件共 ${Number(report.mass.toPrecision(7))} kg`;
      if (!report.ranges.length) {
        status.textContent += "。所有采样位置均有干涉。";
        return;
      }
      ranges.replaceChildren(...report.ranges.map((r, i) => new Option(`区间 ${i+1}　${fmt(r.start.offset)} 至 ${fmt(r.end.offset)} ${u}`)));
      ranges.selectedIndex = 0;
      result.hidden = false;
      showRange();
    } catch (err) {
      status.textContent = "";
      alert.textContent = err instanceof Error ? err.message : String(err);
    } finally { ok.disabled = fields.disabled = false; }
  };
  form.querySelectorAll<HTMLButtonElement>("[data-close]").forEach(b => b.onclick = () => dialog.close());
  dialog.onclose = () => { lifetime.abort(); reset(); dialog.remove(); };
  document.body.appendChild(dialog);
  dialog.showModal();
}
