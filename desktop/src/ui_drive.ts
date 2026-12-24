import type { ComponentView, DriveReadout, MateView, Snapshot } from "./mygo";
import { escapeHTML, formatUnitValue, type UnitSystem } from "./ui";
import { linearFollower, powerKind } from "./ui_transmission";

export function isMechanical(kind: string) {
  return powerKind(kind) || kind === "gear" || kind === "rack" || kind === "screw";
}

export function driveRatio(m: Pick<MateView, "kind" | "value" | "flip">) {
  if(m.kind==="cam")return (m.flip?"反向 ":"")+"升程 "+m.value+" mm";
  if(m.kind==="chain"||m.kind==="belt")return (m.flip?"交叉 ":"同向 ")+"×"+Number(m.value.toPrecision(7));
  if (m.kind === "gear") return `${m.flip ? "同向" : "反向"} ×${Number(m.value.toPrecision(7))}`;
  return `${m.flip ? "反向 " : ""}${m.value} mm/转`;
}

// Each frame is an absolute trial against the same document revision. Playback
// never writes intermediate poses and accepting creates a single undo step.
export function showDriveEditor(m: MateView, components: ComponentView[], units: UnitSystem, handlers: {
  preview(driver: string, angle: number): Promise<Snapshot>;
  present(s: Snapshot): void;
  commit(driver: string, angle: number): Promise<void>;
  restore(): void;
}) {
  if (!m.drive || document.querySelector(".drive-dialog[open]")) return;
  const a = components.find(c => c.id === m.refA.componentId);
  const b = components.find(c => c.id === m.refB.componentId);
  if (!a || !b) return;
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog drive-dialog";
  dialog.setAttribute("aria-label", "驱动配合");
  dialog.innerHTML = `<form>
    <header><strong>驱动配合</strong><button type="button" data-close aria-label="关闭">×</button></header>
    <section>
      <div class="design-subtitle"><strong>${escapeHTML(m.name)}</strong><span>${driveRatio(m)}</span></div>
      <label>输入端<select name="driver">
        <option value="A" ${a.fixed ? "disabled" : ""}>A　${escapeHTML(a.name)}${a.fixed ? "（固定）":""}</option>
        ${linearFollower(m.kind) ? "" : `<option value="B" ${b.fixed ? "disabled" : ""}>B　${escapeHTML(b.name)}${b.fixed ? "（固定）":""}</option>`}
      </select></label>
      <label>增量 (°)<input type="number" name="degrees" step="any" required value="90"></label>
      <div class="drive-steps">
        <button type="button" data-angle="-360">−360°</button><button type="button" data-angle="-90">−90°</button>
        <button type="button" data-angle="90">+90°</button><button type="button" data-angle="360">+360°</button>
      </div>
      <div class="drive-motion"><button type="button" data-play>▶ 播放</button>
        <input aria-label="驱动进度" type="range" min="0" max="1" step="0.001" value="0"/></div>
      <output aria-live="polite"></output>
      <p>拖动进度条查看任意位置。确定后应用当前预览，不检查接触或碰撞。</p>
      <div role="alert"></div>
    </section>
    <footer><span data-amount></span><button type="button" data-close>取消</button><button class="design-primary" type="submit" disabled>确定</button></footer>
  </form>`;
  const form = dialog.querySelector("form")!;
  const driver = form.querySelector("select")!;
  if (a.fixed && !b.fixed && !linearFollower(m.kind)) driver.value = "B";
  const degrees = form.querySelector<HTMLInputElement>("[name=degrees]")!;
  const play = form.querySelector<HTMLButtonElement>("[data-play]")!;
  const progress = form.querySelector<HTMLInputElement>("[type=range]")!;
  const amount = form.querySelector<HTMLElement>("[data-amount]")!;
  const output = form.querySelector("output")!;
  const ok = form.querySelector<HTMLButtonElement>("[type=submit]")!;
  const alert = form.querySelector<HTMLElement>("[role=alert]")!;
  const angle = (n: number) => String(Number(n.toFixed(5))) + "°";
  const readout = (d: DriveReadout) => {
    const rows = [["A 转角", angle(d.angleA)]];
    if (!linearFollower(m.kind)) rows.push(["B 转角", angle(d.angleB)]);
    if (linearFollower(m.kind) || m.kind==="screw") rows.push([linearFollower(m.kind) ? "B 行程" : "轴向 B − A", formatUnitValue(d.travel, units)]);
    if (d.path) {
      const { links, length, linkLength } = d.path;
      rows.push(links ? [`链长 (${links} 节)`, formatUnitValue(linkLength!, units)] : ["带长", formatUnitValue(length, units)]);
    }
    output.innerHTML = rows.map(([k, v]) => `<span>${k}</span><strong>${v}</strong>`).join("");
  };
  const message = (e: unknown) => e instanceof Error ? e.message : String(e);
  let seq = 0, playing = false, saving = false, saved = false;
  let timer: number | undefined;
  // Commit exactly the last frame presented on screen, including a paused or
  // scrubbed intermediate position. Never use a newer unvalidated input value.
  let displayed: { driver: string; angle: number } | undefined;

  function stop() {
    ++seq;
    window.clearTimeout(timer);
    playing = false;
    play.textContent = "▶ 播放";
    ok.disabled = !displayed;
  }

  function clearFrame() {
    displayed = undefined;
    ok.disabled = true;
    amount.textContent = "";
    alert.textContent = "";
  }

  async function run(animate: boolean, fraction = 1) {
    stop();
    clearFrame();
    const key = seq;
    const target = degrees.valueAsNumber, source = driver.value;
    playing = animate;
    if (animate) play.textContent = "Ⅱ 暂停";
    try {
      if (!Number.isFinite(target) || target === 0) throw new Error("请输入非零转角");
      if (!source || driver.selectedOptions[0]?.disabled) throw new Error("请先解除输入端固定");
      if (!animate && fraction === 0) {
        handlers.restore();
        readout(m.drive!);
        return;
      }
      const start = performance.now();
      const duration = Math.min(8000, Math.max(950, Math.abs(target) * 6));
      while (key === seq && dialog.open) {
        const f = animate ? Math.min(1, Math.max(.001, fraction + (performance.now() - start) / duration)) : fraction;
        const frame = await handlers.preview(source, target * f);
        if (key !== seq || !dialog.open) return;
        const d = frame.assembly?.mates.find(x => x.id === m.id)?.drive;
        if (!d) throw new Error("配合已失效，请检查参考");
        handlers.present(frame);
        displayed = { driver: source, angle: target * f };
        readout(d);
        amount.textContent = source + " " + angle(displayed.angle);
        progress.valueAsNumber = f;
        if (!animate || f === 1) break;
        await new Promise<void>(resolve => requestAnimationFrame(() => resolve()));
      }
    } catch (e) {
      if (key !== seq) return;
      clearFrame();
      alert.textContent = message(e);
      progress.value = "0";
      handlers.restore();
      readout(m.drive!);
    } finally {
      if (key === seq) stop();
    }
  }

  form.oninput = e => {
    stop();
    clearFrame();
    const scrub = e.target === progress;
    if (!scrub) progress.value = "0";
    timer = window.setTimeout(() => void run(false, scrub ? progress.valueAsNumber : 1), scrub ? 20 : 90);
  };
  play.onclick = () => {
    if (playing) stop();
    else void run(true, progress.valueAsNumber < 1 ? progress.valueAsNumber : 0);
  };
  form.querySelectorAll<HTMLButtonElement>("[data-angle]").forEach(b => b.onclick = () => {
    degrees.value = b.dataset.angle!;
    void run(false);
  });
  form.onsubmit = async e => {
    e.preventDefault();
    if (saving || playing || ok.disabled || !displayed) return;
    saving = true;
    form.inert = true;
    try {
      await handlers.commit(displayed.driver, displayed.angle);
      saved = true;
      dialog.close();
    } catch (e) {
      clearFrame();
      alert.textContent = message(e);
      saving = false;
      form.inert = false;
      handlers.restore();
      readout(m.drive!);
    }
  };
  dialog.oncancel = e => { if (saving) e.preventDefault(); };
  dialog.onclose = () => { stop(); if (!saved) handlers.restore(); dialog.remove(); };
  dialog.querySelectorAll<HTMLButtonElement>("[data-close]").forEach(b => b.onclick = () => dialog.close());
  document.body.appendChild(dialog);
  dialog.showModal();
  readout(m.drive);
  degrees.select();
  void run(false);
}
