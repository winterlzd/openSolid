import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import type { HistoryImpact, HistoryNode } from "./mygo";
import { escapeHTML, icon } from "./ui";

const names: Record<string, string> = { sketch: "草图", feature: "特征", refAxis: "基准轴", refPlane: "基准面", refPoint: "参考点", refFrame: "坐标系", import: "导入实体" };

export function showHistory(impact: HistoryImpact, action: "inspect" | "delete" | "suppress"): Promise<string | null> {
  const inspect = action === "inspect";
  const title = inspect ? "父子关系" : action === "delete" ? "确认一并删除" : "确认一并压缩";
  const { node, parents, dependents } = impact;
  const dynamic = [node.rebuildParents?.length && `当前替换来源　${node.rebuildParents.join("、")}`,
    node.rebuildChildren?.length && `随本次替换更新　${node.rebuildChildren.join("、")}`].filter(Boolean).join("\n");
  const targets = action === "suppress" ? dependents.filter(d => d.kind === "feature" && !d.suppressed) : dependents;
  if(nativeCanvas)return nativeDialog(title+" · "+node.name,inspect?[node.problem,dynamic].filter(Boolean).join("\n"):targets.map(x=>x.name).join("、"),
    inspect?[...parents,...targets].map(x=>({id:x.id,label:(parents.includes(x)?"父项 · ":"子项 · ")+x.name})):[{id:"confirm",label:title}]).then(r=>r.id||null);
  const group = (heading: string, list: HistoryNode[]) => `
    <div class="design-subtitle"><strong>${heading}（${list.length}）</strong></div>
    ${list.length ? list.map(item => `<button type="button" class="history-row" data-id="${escapeHTML(item.id)}" ${inspect ? "" : "disabled"}>
      ${icon(item.kind === "feature" ? "extrude" : item.kind)}
      <span>${escapeHTML(item.name)}${item.suppressed ? "（已压缩）" : ""}
        ${item.problem ? `<small>${escapeHTML(item.problem)}</small>` : ""}</span>
      <span>${names[item.kind] ?? ""} · ${escapeHTML(item.id)}</span>
    </button>`).join("") : "<p>无</p>"}`;
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog history-dialog";
  dialog.setAttribute("aria-label", title);
  dialog.innerHTML = `
    <form method="dialog">
      <header><strong>${title} · ${escapeHTML(node.name)}</strong><button type="button" data-close aria-label="关闭">✕</button></header>
      <section>
      ${node.problem ? `<div class="pm-msg-box">${escapeHTML(node.problem)}</div>` : ""}
      ${inspect && dynamic ? `<div class="pm-msg-box info">${escapeHTML(dynamic)}</div>` : ""}
      ${inspect ? group("直接父项", parents) : ""}
      ${group(inspect ? "全部关联子项" : "受影响的子项", targets)}
      <p>${inspect ? "单击条目可查看它的父子关系。列表按显式引用生成，未指定目标的布尔运算另行试算。" :
        action === "delete" ? "将从所有零件配置中删除所选节点和上述子项。此操作可一次撤销。" : "将同时压缩上述子特征。解除压缩时，各子特征可分别恢复。"}</p>
      </section>
      <footer><span></span><button type="button" data-close autofocus>${inspect ? "关闭" : "取消"}</button>
      ${inspect ? "" : `<button type="button" data-confirm class="design-primary">${title}</button>`}</footer>
    </form>`;
  return new Promise(resolve => {
    dialog.querySelectorAll<HTMLButtonElement>("[data-close]").forEach(b => b.onclick = () => dialog.close());
    dialog.querySelectorAll<HTMLButtonElement>("[data-id]").forEach(b => b.onclick = () => dialog.close(b.dataset.id));
    const commit = dialog.querySelector<HTMLButtonElement>("[data-confirm]");
    if (commit) commit.onclick = () => dialog.close("confirm");
    dialog.onclose = () => { dialog.remove(); resolve(dialog.returnValue || null); };
    document.body.appendChild(dialog);
    dialog.showModal();
  });
}
