import type { InertiaTensor, Report, Snapshot } from "./mygo";
import { escapeHTML } from "./ui";
import { addFrameSelector } from "./ui_datum";

interface Actions {
  close(): void;
  export(format: string, indices?: number[]): void;
  inspect(density: number, frameId: string, indices?: number[]): Promise<void>;
}

function number(value: number, decimals = 4) {
  if (value === 0) return "0";
  if (Math.abs(value) < 10 ** -decimals || Math.abs(value) >= 1e7) return value.toExponential(4);
  return String(Number(value.toFixed(decimals)));
}

function tensorRows(t: InertiaTensor) {
  const roundoff = Number.EPSILON * Math.max(t.ixx, t.iyy, t.izz) * 32;
  return (["ixx", "iyy", "izz", "ixy", "ixz", "iyz"] as const)
    .map(k => `<span>I<sub>${k.slice(1)}</sub></span><span title="${t[k]}">${t[k] && Math.abs(t[k]) < roundoff ? "≈ 0" : number(t[k], 6)}</span>`).join("");
}

// Inspecting a material or frame is a read-only query. The export command
// keeps its own frame chooser and does not inherit a trial density.
export function renderExactPanel(host: HTMLElement, snapshot: Snapshot, report: Report, actions: Actions) {
  const m = report.model, assembly = !!report.instances;
  if (!m) throw new Error("缺少精确几何测量结果");
  const mass = report.massProperties;
  const frame = report.frameId || "";
  const center = mass?.centerOfMass;
  const density = mass?.density ?? 0;
  const indices = report.bodyIndices;
  const selectable = !assembly && !m.surfaceFaces && snapshot.bodies.length > 1 && snapshot.bodies.length <= 256;
  const scope = selectable ? `<section class="exact-scope">
      <div class="pm-row">
        <strong>测量与导出范围</strong>
        <button type="button" class="iconbtn" id="exact-all" ${indices ? "" : "disabled"}>全部</button>
      </div>
      <div class="exact-bodies">${snapshot.bodies.map((b, i) => `<label class="pm-check">
        <input type="checkbox" data-exact-body="${i}" ${!indices || indices.includes(i) ? "checked" : ""}/>
        ${escapeHTML(b.name || `实体 ${i + 1}`)}
      </label>`).join("")}</div>
      <div class="pm-note">已选 ${indices?.length ?? snapshot.bodies.length} / ${snapshot.bodies.length} 个实体，重叠体积分别计入。</div>
    </section>` : "";
  const shape = m.surfaceFaces ? m.solids ? "实体和开放曲面" : "开放曲面" : "闭合实体";
  const densityInput = mass && !assembly ? `<form class="pm-row exact-density">
      <label for="exact-density">密度 kg/m³</label>
      <input type="number" required min="0" step="any" value="${density}" id="exact-density" title="仅本次查询使用，不改变文档"/>
      <button class="iconbtn" type="submit" title="按输入密度重算">重算</button>
    </form>` : "";
  host.innerHTML = `<div class="property exact-panel">
    <div class="pm-head"><div class="pm-title-row"><strong>精确几何</strong>
      <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button>
    </div></div>
    <div class="pm-body">
      <div class="pm-msg-box info">OCCT 7.9.3 已验证${shape}</div>
      ${scope}
      <div class="pm-dims">
        ${assembly ? `<span>零件定义 / 实例</span><span>${report.parts} / ${report.instances}</span>
        <span>子装配实例</span><span>${report.subassemblies ?? 0}</span>` : ""}
        <span>体积</span><span>${m.volume.toFixed(4)} mm³</span>
        <span>总面积</span><span>${m.area.toFixed(4)} mm²</span>
        ${m.surfaceFaces ? `<span>独立曲面面数</span><span>${m.surfaceFaces}</span>
        <span>曲面面积</span><span>${m.surfaceArea?.toFixed(4)} mm²</span>` : ""}
        <span>实体 / 壳</span><span>${m.solids} / ${m.shells}</span>
        <span>面 / 边 / 顶点</span><span>${m.faces} / ${m.edges} / ${m.vertices}</span>
        <span>平面 / 圆柱面</span><span>${m.planes} / ${m.cylinders}</span>
      </div>
      ${mass && center ? `<section class="exact-mass">
        <strong>实体质量属性</strong>
        ${densityInput}
        <div class="pm-dims">
          <span>${assembly ? "等效密度" : "计算密度"}</span><span>${number(density)} kg/m³</span>
          <span>质量</span><span data-mass title="${mass.mass} kg">${number(mass.mass, 8)} kg</span>
          ${(["x","y","z"] as const).map(k => `<span>质心 ${k.toUpperCase()}</span><span data-center="${k}" title="${center[k]} mm">${Math.abs(center[k]) < 1e-10 ? 0 : number(center[k], 5)} mm</span>`).join("")}
        </div>
        <details><summary>惯量张量 · kg·mm²</summary>
          <div class="pm-row"><label for="exact-pole">参考点</label>
            <select id="exact-pole"><option value="com">质心</option><option value="origin">坐标原点</option></select>
          </div>
          <div class="pm-dims" data-inertia>${tensorRows(mass.inertiaCom)}</div>
        </details>
      </section>` : ""}
      <div class="pm-note">${assembly ? "按各零件密度和装配位置计算。包含隐藏件，跳过压缩件，重叠部分分别计入。" :
          mass ? "仅计入封闭实体。试算密度不保存到文档。导出时另选坐标系。" : "开放曲面仅计算面积。"}</div>
      <div class="pm-quick-planes"><button data-exact="step-exact">导出 STEP…</button>${assembly ? "" : '<button data-exact="iges">导出 IGES…</button>'}</div>
    </div></div>`;
  host.querySelector("#pm-cancel")!.addEventListener("click", actions.close);
  host.querySelectorAll<HTMLButtonElement>("[data-exact]").forEach(b =>
    b.addEventListener("click", () => actions.export(b.dataset.exact!, indices)));
  if (selectable) {
    const checks = Array.from(host.querySelectorAll<HTMLInputElement>("[data-exact-body]"));
    const select = (next?: number[]) => {
      // A pending selection must never export the preceding report.
      host.querySelectorAll<HTMLInputElement | HTMLButtonElement | HTMLSelectElement>("input,select,button:not(#pm-cancel)")
        .forEach(el => { el.disabled = true; });
      void actions.inspect(density, frame, next);
    };
    checks.forEach(cb => {
      cb.disabled = cb.checked && indices?.length === 1;
      cb.onchange = () => {
        const next = checks.filter(el => el.checked).map(el => Number(el.dataset.exactBody));
        if (next.length) select(next.length === checks.length ? undefined : next);
        else cb.checked = true;
      };
    });
    host.querySelector<HTMLButtonElement>("#exact-all")!.onclick = () => select();
  }
  if (!mass) return;
  const pole = host.querySelector<HTMLSelectElement>("#exact-pole")!;
  pole.onchange = () => {
    host.querySelector("[data-inertia]")!.innerHTML = tensorRows(pole.value === "com" ? mass.inertiaCom : mass.inertiaOrigin);
  };
  if (assembly) return;
  const input = host.querySelector<HTMLInputElement>("#exact-density")!;
  const form = input.form!;
  input.oninput = () => input.setCustomValidity(input.valueAsNumber > 0 ? "" : "请输入正密度");
  form.onsubmit = e => {
    e.preventDefault();
    if (input.valueAsNumber > 0) void actions.inspect(input.valueAsNumber, frame, indices);
  };
  addFrameSelector(host, snapshot, frame, id => {
    const select = host.querySelector<HTMLSelectElement>("#datum-measureFrame")!;
    select.value = frame;
    if (form.reportValidity() && input.valueAsNumber > 0) void actions.inspect(input.valueAsNumber, id, indices);
  });
}
