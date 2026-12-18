import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import { Solid, type Snapshot, type Vec3 } from "./mygo";

const geometryNames: Record<string, string> = {
  line:"直线", arc:"圆弧", circle:"圆", polyline:"复合边",
  plane:"平面", cylinder:"圆柱面", sphere:"球面", cone:"圆锥面", torus:"环面", general:"曲面",
};

function xyz(p: Vec3) {
  return [p.x, p.y, p.z].map(n => +n.toFixed(4)).join(", ");
}

// Never derive a replacement from proximity. Only the service knows which
// faces and edges were present before the first consuming feature.
export async function showReferenceRepair(apply: (state: Snapshot) => void) {
  if (document.querySelector(".reference-repair")) return;
  const { bindings = [], docId, revision } = await Solid.repairOptions("", "");
  if (!bindings.length) throw new Error("当前零件没有可替换的实体面或边引用");
  if(nativeCanvas){
    const choice=await nativeDialog("修复拓扑引用","选择原始引用",bindings.map((b,i)=>({id:String(i),label:b.name+" · "+b.role+" · "+b.from})));
    if(!choice.id)return;
    const b=bindings[+choice.id]!;
    const list=await Solid.repairOptions(b.owner,b.from);
    if(list.docId!==docId||list.revision!==revision)throw new Error("文档已更改，请重新打开修复窗口");
    const target=await nativeDialog("替换为",b.problem??"",list.targets?.map(t=>({id:t.id,label:t.geometry+" · "+t.id}))??[]);
    if(!target.id)return;
    const input={docId,revision,owner:b.owner,replacements:{[b.from]:target.id}};
    const report=await Solid.repairReference({...input,preview:true});
    if((await nativeDialog("试算结果",`影响 ${report.dependents} 个下游节点，剩余 ${report.remaining} 个问题`,[{id:"apply",label:"应用"}])).id){
      await Solid.repairReference({...input,preview:false});apply(await Solid.state())
    }
    return;
  }
  const dialog = document.createElement("dialog");
  dialog.className = "nd-dialog reference-repair";
  dialog.setAttribute("aria-label", "修复拓扑引用");
  dialog.innerHTML = `
    <div class="nd-header"><strong class="nd-title">修复拓扑引用</strong>
      <button class="nd-close" aria-label="关闭">×</button></div>
    <div class="repair-content">
      <label>历史节点<select aria-label="历史节点"></select></label>
      <div class="repair-problem"></div>
      <label>原始引用<select aria-label="原始引用"></select></label>
      <label>替换为<select aria-label="替换为"></select></label>
      <div class="repair-changes"></div>
      <output aria-live="polite"></output>
    </div>
    <div class="nd-footer"><span class="nd-hint">按特征历史查找候选，试算成功后方可应用</span>
      <div class="nd-footer-btns"><button class="nd-btn">试算</button>
      <button class="nd-btn primary" disabled>应用</button></div></div>`;
  const owner = dialog.querySelectorAll("select")[0]!;
  const from = dialog.querySelectorAll("select")[1]!;
  const to = dialog.querySelectorAll("select")[2]!;
  const problem = dialog.querySelector<HTMLElement>(".repair-problem")!;
  const changes = dialog.querySelector<HTMLElement>(".repair-changes")!;
  const message = dialog.querySelector("output")!;
  const preview = dialog.querySelector<HTMLButtonElement>(".nd-btn")!;
  const confirm = dialog.querySelector<HTMLButtonElement>(".primary")!;
  const replacements = new Map<string, string>();
  const nodes = new Set<string>();
  for (const b of bindings) {
    if (nodes.has(b.owner)) continue;
    nodes.add(b.owner);
    owner.add(new Option((b.problem ? "⚠ " : "") + b.name + "  (" + b.owner + ")", b.owner));
  }
  let request = 0;
  let committing = false;
  function update() {
    changes.innerText = Array.from(replacements, ([a,b]) => a + " → " + b).join("\n");
    preview.disabled = !replacements.size;
    confirm.disabled = true;
    message.textContent = "";
    message.classList.remove("error");
    request++;
  }
  function error(e: unknown) {
    message.textContent = e instanceof Error ? e.message : String(e);
    message.classList.add("error");
  }
  async function load() {
    update();
    const seq = request;
    to.disabled = true;
    to.replaceChildren(new Option("正在查找可用参考…", ""));
    try {
      const list = await Solid.repairOptions(owner.value, from.value);
      if (seq !== request) return;
      if (list.docId !== docId || list.revision !== revision) throw new Error("文档已更改，请重新打开修复窗口");
      to.replaceChildren(new Option("保留原引用", ""));
      for (const x of list.targets ?? []) {
        const g = geometryNames[x.geometry] ?? x.geometry;
        to.add(new Option(`${g}　点 (${xyz(x.point)})　方向 (${xyz(x.direction)})　${x.id}`, x.id));
      }
      to.disabled = false;
      to.value = replacements.get(from.value) ?? "";
      if (!list.targets?.length) error("此历史位置没有其他同类型的唯一参考。");
    } catch (e) {
      if (seq === request) {
        to.replaceChildren(new Option("无法获取候选", ""));
        error(e);
      }
    }
  }
  function changeOwner() {
    replacements.clear();
    from.replaceChildren();
    const refs = bindings.filter(b => b.owner === owner.value);
    problem.textContent = refs[0]?.problem ?? "";
    const seen = new Set<string>();
    for (const b of refs) {
      if (seen.has(b.from)) continue;
      seen.add(b.from);
      from.add(new Option(b.role + "　" + b.from, b.from));
    }
    void load();
  }
  async function run(dry: boolean) {
    const seq = ++request;
    committing = !dry;
    owner.disabled = from.disabled = to.disabled = preview.disabled = confirm.disabled = true;
    message.textContent = dry ? "正在试算…" : "正在应用…";
    message.classList.remove("error");
    try {
      const report = await Solid.repairReference({docId, revision, owner:owner.value,
        replacements:Object.fromEntries(replacements), preview:dry});
      if (seq !== request) return;
      if (!dry) {
        apply(await Solid.state());
        dialog.close();
        return;
      }
      const exact = report.kernel.source === "occt" || report.kernel.source === "inspected";
      message.textContent = `试算通过，影响 ${report.dependents} 个下游节点。\n${exact ? "精确" : "预览"}体积 ${+report.volume.toFixed(4)} mm³，仍有 ${report.remaining} 个问题。`;
      confirm.disabled = false;
    } catch (e) { error(e); }
    finally {
      committing = false;
      owner.disabled = from.disabled = to.disabled = preview.disabled = false;
    }
  }
  owner.onchange = changeOwner;
  from.onchange = load;
  to.onchange = () => {
    if (to.value) replacements.set(from.value, to.value);
    else replacements.delete(from.value);
    update();
  };
  preview.onclick = () => void run(true);
  confirm.onclick = () => void run(false);
  dialog.querySelector("button")!.onclick = () => { if (!committing) dialog.close(); };
  dialog.oncancel = e => { if (committing) e.preventDefault(); };
  dialog.onclose = () => { request++; dialog.remove(); };
  document.body.appendChild(dialog);
  dialog.showModal();
  changeOwner();
}
