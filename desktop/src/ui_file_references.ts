import { t } from "./i18n";
import type { FileReference, ReferenceList } from "./mygo";

const headers = ["文件名","原文件名","引用配置","引用状态","零部件或视图","文件夹"];
const states: Record<string, string> = {
  open: "打开的文档",
  linked: "外部引用",
  embedded: "内嵌副本",
  snapshot: "保存的副本",
  unresolved: "未解析",
  suppressed: "已压缩",
  renamed: "已改名",
  imported: "已导入",
  virtual: "虚拟零部件",
  static: "静态视图",
  toolbox: "标准件",
  mesh: "缓存网格",
  inferred: "推断件",
  partition: "内嵌实体",
};

export function referenceCells(r: FileReference): string[] {
  let status = t(states[r.status] ?? r.status);
  if (r.suppressed && r.status !== "suppressed") status += " · " + t("已压缩");
  if (r.hidden) status += " · " + t("已隐藏");
  return [r.file, r.original ?? "", r.configuration ?? "", status, r.use, r.folder ?? ""];
}

function cleanField(value: string) {
  const text = value.replace(/[\t\r\n]+/g, " ");
  return /^\s*[=+@-]/.test(text) ? "'" + text : text;
}

// Browser companion to the native workspace's virtualized references table.
export function showFileReferences(report: ReferenceList) {
  const back = document.createElement("div");
  back.className = "modal-back";
  back.innerHTML = `
    <div class="modal file-refs" role="dialog" aria-labelledby="refs-title" aria-modal="true">
      <h3 id="refs-title"></h3>
      <div class="row">
        <input type="search">
        <label><input type="checkbox" id="flat-refs"></label>
        <label><input type="checkbox" id="renamed-refs"></label>
      </div>
      <div class="refs-scroll"><table><thead><tr></tr></thead><tbody></tbody></table></div>
      <div role="status"></div>
      <div class="row"><output></output><button></button><button class="primary"></button></div>
    </div>`;
  const search = back.querySelector<HTMLInputElement>("[type=search]")!;
  search.placeholder = t("按名称、配置或文件夹筛选");
  search.setAttribute("aria-label", search.placeholder);
  const flat = back.querySelector<HTMLInputElement>("#flat-refs")!;
  const renamed = back.querySelector<HTMLInputElement>("#renamed-refs")!;
  flat.parentElement!.append(t("平坦视图"));
  renamed.parentElement!.append(t("只看改名项"));
  back.querySelector("h3")!.textContent = t("查找参考引用") + " · " + report.title;
  const copy = back.querySelector("button")!;
  copy.textContent = t("复制列表");
  const done = back.querySelector<HTMLButtonElement>(".primary")!;
  done.textContent = t("关闭");
  const head = back.querySelector("thead tr")!;
  for (const label of headers) {
    const th = document.createElement("th");
    th.textContent = t(label);
    head.append(th);
  }
  const body = back.querySelector("tbody")!;
  const notice = back.querySelector("[role=status]")!;
  if (!report.truncated && report.archiveBytes && report.referencedBytes && report.archiveBytes < report.referencedBytes) {
    const totals = document.createElement("div");
    const mib = (bytes: number) => (bytes / (1 << 20)).toFixed(2) + " MiB";
    totals.textContent = t("内嵌归档") + " " + mib(report.archiveBytes) + " · " + t("按引用合计") + " " + mib(report.referencedBytes);
    notice.before(totals);
  }
  const items = (report.rows ?? []).map(row => {
    const cells = referenceCells(row);
    return { row, cells, text: cells.join("\t").toLowerCase() };
  });
  let filtered = items;
  const refresh = () => {
    const query = search.value.trim().toLowerCase();
    filtered = items.filter(r => (!renamed.checked || r.row.original) && r.text.includes(query));
    if (flat.checked) filtered.sort((a,b) => a.row.file < b.row.file ? -1 : a.row.file > b.row.file ? 1 : 0);
    body.replaceChildren();
    for (const {row,cells} of filtered.slice(0,500)) {
      const tr = body.insertRow();
      for (const [i,cell] of cells.entries()) {
        const td = tr.insertCell();
        td.textContent = cell;
        td.title = cell;
        if (i === 0 && !flat.checked) td.style.paddingLeft = (8 + row.depth * 16) + "px";
      }
    }
    back.querySelector("output")!.textContent = filtered.length + " / " + items.length;
    copy.disabled = filtered.length === 0;
    notice.textContent = report.truncated ? t("引用数量超出上限，仅显示前 16384 项") :
      !filtered.length ? t("没有匹配的引用") : filtered.length > 500 ? t("显示前 500 项，请筛选以缩小范围") :
      t("列表按实例显示，导入文件名仅供核对。");
  };
  copy.onclick = async () => {
    const data = [headers.map(h=>t(h)), ...filtered.map(r=>r.cells)];
    try {
      await navigator.clipboard.writeText(data.map(row=>row.map(cleanField).join("\t")).join("\n"));
      notice.textContent = t("列表已复制");
    } catch {
      notice.textContent = t("复制失败");
    }
  };
  search.oninput = flat.onchange = renamed.onchange = refresh;
  const previous = document.activeElement;
  const close = () => {
    back.remove();
    if (previous instanceof HTMLElement) previous.focus();
  };
  done.onclick = close;
  back.onpointerdown = e => { if (e.target === back) close() };
  back.onkeydown = e => {
    e.stopPropagation();
    if (e.key === "Escape") close();
    if (e.key === "Tab" && e.shiftKey && e.target === search) { e.preventDefault(); done.focus() }
    else if (e.key === "Tab" && !e.shiftKey && e.target === done) { e.preventDefault(); search.focus() }
  };
  document.body.append(back);
  refresh();
  search.focus();
}
