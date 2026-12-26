import { displayTitle, t as translateLabel } from "./i18n";
import type { DocTabSummary } from "./mygo";
import { escapeHTML } from "./ui";

export type DocKind = "part" | "assembly" | "drawing";

export interface DocTabsHandlers {
  onSwitch(docId: string): void;
  onClose(docId: string): void;
  onNewDialog(): void;
}

export interface NewDocDialogOptions {
  currentDocType: DocKind;
  currentDocTitle: string;
  onCreate(kind: DocKind): void;
  onMakeAssemblyFromCurrent?(): void;
  onMakeDrawingFromCurrent?(): void;
}

export function docKindLabel(kind: string): string {
  if (kind === "assembly") return translateLabel("装配体");
  if (kind === "drawing") return translateLabel("工程图");
  return translateLabel("零件");
}

export function docKindExt(kind: string): string {
  if (kind === "assembly") return ".osa";
  if (kind === "drawing") return ".osdrw";
  return ".osd";
}

export function docKindIconSVG(kind: string, size = 15): string {
  if (kind === "assembly") {
    return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" aria-hidden="true">
      <polygon points="9,3 16,6.5 9,10 2,6.5" fill="#fae28c" stroke="#855b0c" stroke-width="1.15" stroke-linejoin="round"/>
      <polygon points="2,6.5 9,10 9,17 2,13.5" fill="#d9a838" stroke="#855b0c" stroke-width="1.15" stroke-linejoin="round"/>
      <polygon points="16,6.5 9,10 9,17 16,13.5" fill="#ecc352" stroke="#855b0c" stroke-width="1.15" stroke-linejoin="round"/>
      <polygon points="15,10 22,13.5 15,17 8,13.5" fill="#82c2f7" stroke="#1e538c" stroke-width="1.15" stroke-linejoin="round"/>
      <polygon points="8,13.5 15,17 15,22 8,18.5" fill="#2c7ad6" stroke="#1e538c" stroke-width="1.15" stroke-linejoin="round"/>
      <polygon points="22,13.5 15,17 15,22 22,18.5" fill="#529ee8" stroke="#1e538c" stroke-width="1.15" stroke-linejoin="round"/>
    </svg>`;
  }
  if (kind === "drawing") {
    return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" aria-hidden="true">
      <rect x="2.5" y="4" width="19" height="16" rx="1.2" fill="#ffffff" stroke="#47607a" stroke-width="1.3"/>
      <rect x="4.5" y="5.8" width="15" height="12.4" fill="none" stroke="#879db5" stroke-width="0.8"/>
      <rect x="6.5" y="7.5" width="5" height="4" fill="#dceafa" stroke="#2c6eb5" stroke-width="0.9"/>
      <rect x="6.5" y="13" width="5" height="3.2" fill="none" stroke="#2c6eb5" stroke-width="0.9"/>
      <rect x="13" y="7.5" width="4.5" height="4" fill="none" stroke="#2c6eb5" stroke-width="0.9"/>
      <rect x="13" y="14.5" width="6.2" height="3.4" fill="#eef3f8" stroke="#536b84" stroke-width="0.8"/>
    </svg>`;
  }
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" aria-hidden="true">
    <polygon points="12,3 20.5,7.5 12,12 3.5,7.5" fill="#fae28c" stroke="#8d6210" stroke-width="1.2" stroke-linejoin="round"/>
    <polygon points="3.5,7.5 12,12 12,21 3.5,16.5" fill="#d9a838" stroke="#8d6210" stroke-width="1.2" stroke-linejoin="round"/>
    <polygon points="20.5,7.5 12,12 12,21 20.5,16.5" fill="#6ab5f7" stroke="#215991" stroke-width="1.2" stroke-linejoin="round"/>
  </svg>`;
}

export function renderDocTabs(root: HTMLElement, tabs: DocTabSummary[], handlers: DocTabsHandlers) {
  root.replaceChildren();
  const list = document.createElement("div");
  list.className = "doc-tabs-strip";

  for (const t of tabs) {
    const tabEl = document.createElement("div");
    tabEl.className = `doc-tab ${t.active ? "active" : ""} kind-${t.kind}`;
    tabEl.setAttribute("role", "tab");
    tabEl.setAttribute("aria-selected", String(t.active));
    tabEl.dataset.docId = t.id;
    tabEl.dataset.docKind = t.kind;
    tabEl.title = t.path ? `${t.title} (${t.path})` : `${t.title}${docKindExt(t.kind)}`;

    const ico = document.createElement("span");
    ico.className = "doc-tab-ico";
    ico.innerHTML = docKindIconSVG(t.kind, 14);

    const title = document.createElement("span");
    title.className = "doc-tab-title";
    title.textContent = displayTitle(t.title) || docKindLabel(t.kind);

    tabEl.append(ico, title);

    if (t.dirty && t.title !== "*零件") {
      const dirty = document.createElement("span");
      dirty.className = "doc-tab-dirty";
      dirty.textContent = "*";
      dirty.title = translateLabel("有未保存更改");
      tabEl.appendChild(dirty);
    }

    if (t.modified) {
      const mod = document.createElement("span");
      mod.className = "doc-tab-mod";
      mod.title = translateLabel("引用的源模型已更新，切换标签将自动刷新");
      tabEl.appendChild(mod);
    }

    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "doc-tab-close";
    closeBtn.title = translateLabel("关闭文档");
    closeBtn.textContent = "×";
    closeBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.onClose(t.id);
    });
    tabEl.appendChild(closeBtn);

    tabEl.addEventListener("click", () => {
      if (!t.active) handlers.onSwitch(t.id);
    });
    tabEl.addEventListener("auxclick", (e) => {
      if (e.button === 1) {
        e.preventDefault();
        handlers.onClose(t.id);
      }
    });

    list.appendChild(tabEl);
  }

  const addBtn = document.createElement("button");
  addBtn.type = "button";
  addBtn.id = "doc-tab-add";
  addBtn.className = "doc-tab-add";
  addBtn.title = translateLabel("新建 openSolid 文件 (Ctrl+N)");
  addBtn.textContent = "+";
  addBtn.addEventListener("click", () => handlers.onNewDialog());

  root.append(list, addBtn);
}

export function cycleDocTab(tabs: DocTabSummary[], reverse = false): string | null {
  if (tabs.length < 2) return null;
  const idx = tabs.findIndex((t) => t.active);
  const nextIdx = idx < 0
    ? 0
    : reverse
      ? (idx - 1 + tabs.length) % tabs.length
      : (idx + 1) % tabs.length;
  return tabs[nextIdx]?.id ?? null;
}

// ---- SolidWorks 1:1 New Document Dialog ------------------------------------

let modalKeyHandler: ((e: KeyboardEvent) => void) | null = null;
let modalOpen = false;

export function isNewDocDialogOpen(): boolean {
  return modalOpen;
}

export function hideNewDocDialog() {
  modalOpen = false;
  if (modalKeyHandler) {
    window.removeEventListener("keydown", modalKeyHandler, true);
    modalKeyHandler = null;
  }
  const host = document.querySelector<HTMLElement>("#new-doc-modal");
  if (host) {
    host.hidden = true;
    host.replaceChildren();
  }
}

export function showNewDocDialog(opts: NewDocDialogOptions) {
  hideNewDocDialog();
  const host = document.querySelector<HTMLElement>("#new-doc-modal");
  if (!host) return;
  modalOpen = true;
  host.hidden = false;

  const cards: { kind: DocKind; title: string; ext: string; key: string; desc: string }[] = [
    {
      kind: "part",
      title: translateLabel("零件"),
      ext: ".osd",
      key: "1",
      desc: translateLabel("单个 3D 对象的 3D 表达。"),
    },
    {
      kind: "assembly",
      title: translateLabel("装配体"),
      ext: ".osa",
      key: "2",
      desc: translateLabel("零件和/或其他装配体的 3D 排列。"),
    },
    {
      kind: "drawing",
      title: translateLabel("工程图"),
      ext: ".osdrw",
      key: "3",
      desc: translateLabel("零件或装配体的 2D 工程图，通常包含多个视图、尺寸与明细表。"),
    },
  ];

  let selected: DocKind = "part";

  const quickButtons: string[] = [];
  if (opts.currentDocType === "part" && opts.onMakeAssemblyFromCurrent) {
    quickButtons.push(`<button type="button" class="nd-quick-btn" id="nd-make-asm">${docKindIconSVG("assembly", 15)}<span>${translateLabel("从当前零件生成装配体")} · ${escapeHTML(opts.currentDocTitle)}</span></button>`);
  }
  if ((opts.currentDocType === "part" || opts.currentDocType === "assembly") && opts.onMakeDrawingFromCurrent) {
    quickButtons.push(`<button type="button" class="nd-quick-btn" id="nd-make-drw">${docKindIconSVG("drawing", 15)}<span>${translateLabel("从当前文档生成工程图")} · ${escapeHTML(opts.currentDocTitle)}</span></button>`);
  }

  host.innerHTML = `
    <div class="nd-backdrop" id="nd-backdrop">
      <div class="nd-dialog" role="dialog" aria-modal="true" aria-labelledby="nd-title">
        <div class="nd-header">
          <div class="nd-title" id="nd-title">${translateLabel("新建 openSolid 文件")}</div>
          <button type="button" class="nd-close" id="nd-close" title="${translateLabel("取消 (Esc)")}">✕</button>
        </div>
        <div class="nd-body">
          <div class="nd-cards" role="radiogroup" aria-label="${translateLabel("文档类型")}">
            ${cards.map((c) => `
              <button type="button" class="nd-card ${c.kind === selected ? "selected" : ""}" data-kind="${c.kind}" role="radio" aria-checked="${c.kind === selected}">
                <span class="nd-card-key">${c.key}</span>
                <div class="nd-card-icon">${docKindIconSVG(c.kind, 46)}</div>
                <div class="nd-card-name">${c.title}</div>
                <div class="nd-card-ext">${c.ext}</div>
              </button>
            `).join("")}
          </div>
          <div class="nd-desc" id="nd-desc">${escapeHTML(cards[0]!.desc)}</div>
          ${quickButtons.length ? `<div class="nd-quick-section"><div class="nd-quick-label">${translateLabel("从当前文档快捷创建")}</div><div class="nd-quick-row">${quickButtons.join("")}</div></div>` : ""}
        </div>
        <div class="nd-footer">
          <span class="nd-hint">${translateLabel("按 1 / 2 / 3 切换 · Enter 确定 · Esc 取消")}</span>
          <div class="nd-footer-btns">
            <button type="button" class="nd-btn primary" id="nd-ok">${translateLabel("确定")}</button>
            <button type="button" class="nd-btn" id="nd-cancel">${translateLabel("取消")}</button>
          </div>
        </div>
      </div>
    </div>`;

  const syncSelected = () => {
    host.querySelectorAll<HTMLButtonElement>(".nd-card").forEach((el) => {
      const on = el.dataset.kind === selected;
      el.classList.toggle("selected", on);
      el.setAttribute("aria-checked", String(on));
    });
    const descEl = host.querySelector<HTMLElement>("#nd-desc");
    const hit = cards.find((c) => c.kind === selected);
    if (descEl && hit) descEl.textContent = hit.desc;
  };

  const confirm = () => {
    const kind = selected;
    hideNewDocDialog();
    opts.onCreate(kind);
  };

  host.querySelectorAll<HTMLButtonElement>(".nd-card").forEach((card) => {
    card.addEventListener("click", () => {
      selected = card.dataset.kind as DocKind;
      syncSelected();
    });
    card.addEventListener("dblclick", () => {
      selected = card.dataset.kind as DocKind;
      confirm();
    });
  });

  host.querySelector("#nd-ok")?.addEventListener("click", confirm);
  host.querySelector("#nd-cancel")?.addEventListener("click", hideNewDocDialog);
  host.querySelector("#nd-close")?.addEventListener("click", hideNewDocDialog);
  host.querySelector("#nd-backdrop")?.addEventListener("click", (e) => {
    if (e.target === e.currentTarget) hideNewDocDialog();
  });

  host.querySelector("#nd-make-asm")?.addEventListener("click", () => {
    hideNewDocDialog();
    opts.onMakeAssemblyFromCurrent?.();
  });
  host.querySelector("#nd-make-drw")?.addEventListener("click", () => {
    hideNewDocDialog();
    opts.onMakeDrawingFromCurrent?.();
  });

  modalKeyHandler = (e: KeyboardEvent) => {
    if (!modalOpen) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      hideNewDocDialog();
    } else if (e.key === "Enter") {
      e.preventDefault();
      e.stopPropagation();
      confirm();
    } else if (e.key === "1") {
      e.preventDefault();
      selected = "part";
      syncSelected();
    } else if (e.key === "2") {
      e.preventDefault();
      selected = "assembly";
      syncSelected();
    } else if (e.key === "3") {
      e.preventDefault();
      selected = "drawing";
      syncSelected();
    } else if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
      e.preventDefault();
      const order: DocKind[] = ["part", "assembly", "drawing"];
      const i = order.indexOf(selected);
      const next = e.key === "ArrowRight" ? (i + 1) % 3 : (i + 2) % 3;
      selected = order[next]!;
      syncSelected();
    }
  };
  window.addEventListener("keydown", modalKeyHandler, true);
}
