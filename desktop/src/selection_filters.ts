import { t } from "./i18n";

/** Selection filters affect interactive selection only. Picking for a
 * command (fillet, shell, Convert Entities, etc.) uses its own target type. */
export const modelKinds = ["vertex", "edge", "face", "plane"] as const;
export const sketchKinds = ["sketchPoint", "sketchEntity", "dimension", "relation"] as const;
export type FilterKind = (typeof modelKinds | typeof sketchKinds)[number];

export const filterLabels: Record<FilterKind,string> = {
  vertex:"顶点", edge:"边线", face:"面", plane:"基准面",
  sketchPoint:"草图点", sketchEntity:"草图线段", dimension:"尺寸", relation:"几何关系",
};
export const filterKeys = { v:"vertex", e:"edge", x:"face" } as const;

export class SelectionFilters {
  private readonly selected = new Set<FilterKind>();
  enabled = false;

  constructor(readonly kinds: readonly FilterKind[]) {}

  get active() { return this.enabled && this.selected.size > 0; }
  get size() { return this.selected.size; }

  has(kind: FilterKind) { return this.selected.has(kind); }
  allows(kind: FilterKind) { return !this.active || this.has(kind); }

  toggle(kind: FilterKind) {
    if (!this.kinds.includes(kind)) return;
    if (!this.selected.delete(kind)) this.selected.add(kind);
    this.enabled = this.size > 0;
  }

  toggleEnabled() { this.enabled = !this.enabled && this.size > 0; }

  selectAll() {
    for (const kind of this.kinds) this.selected.add(kind);
    this.enabled = true;
  }

  clear() {
    this.selected.clear();
    this.enabled = false;
  }

  // Maintain deterministic priority regardless of the order of the clicks.
  get chosen() { return this.kinds.filter(k => this.has(k)); }
}

export function renderFilterBar(
  host: HTMLElement, filters: SelectionFilters | null, expanded: boolean,
  suspended: boolean, toggleBar: () => void, changed: () => void,
) {
  const signature = [host.ownerDocument.documentElement.lang, filters?.kinds[0],filters?.chosen.join(" "),filters?.active,expanded,suspended].join("|");
  if (host.dataset.state === signature) return;
  host.dataset.state = signature;
  host.hidden = !filters || !(expanded || filters.active);
  host.replaceChildren();
  if (!filters || host.hidden) return;

  const button = (id:string, label:string, title:string, action:()=>void, pressed?:boolean, disabled=false) => {
    const b = document.createElement("button");
    b.type = "button";
    b.dataset.filter = id;
    b.title = t(title);
    b.textContent = t(label);
    b.disabled = disabled;
    if (pressed !== undefined) b.setAttribute("aria-pressed",String(pressed));
    b.onpointerdown = e => e.preventDefault();
    b.onclick = () => {
      const focused = document.activeElement === b;
      action();
      changed();
      if (focused) (Array.from(host.querySelectorAll("button")).find(btn => btn.dataset.filter === id) ?? host.querySelector("button"))?.focus();
    };
    host.append(b);
  };
  if (!expanded) {
    const names = filters.chosen.map(k => t(filterLabels[k])).join("、");
    button("show", t(suspended ? "过滤已暂停 · " : "过滤 · ") + names + "   F5", "展开选择过滤器 (F5)",toggleBar);
    return;
  }
  const status = suspended ? "命令优先" : filters.active ? "启用" : filters.size ? "暂停" : "过滤";
  button("enable",t(status)+" F6","启用或暂停选择过滤器 (F6)",() => filters.toggleEnabled(),filters.active && !suspended,!filters.size);
  for (const kind of filters.kinds) {
    const key = Object.entries(filterKeys).find(([,k]) => k === kind)?.[0].toUpperCase();
    const label = t(filterLabels[kind]) + (key ? " " + key : "");
    button(kind,label,t("过滤")+" "+t(filterLabels[kind])+(key?" ("+key+")":""),() => filters.toggle(kind),filters.has(kind));
  }
  button("all","全开","选择所有过滤器",() => filters.selectAll());
  button("clear","清除","清除所有过滤器",() => filters.clear(),undefined,!filters.size);
  button("close","×","隐藏选择过滤工具栏 (F5)",toggleBar);
}
