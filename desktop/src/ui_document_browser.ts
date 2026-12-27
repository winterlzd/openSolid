import { t, displayTitle } from "./i18n";
import { Solid, type DocTabSummary } from "./mygo";
import { cycleDocTab, docKindIconSVG, docKindLabel } from "./ui_tabs";

let browser: { tabs: DocTabSummary[]; dismiss(): void } | undefined;

// An MCP client or another window can change the workspace under a held Ctrl.
export function checkDocumentBrowser(tabs: DocTabSummary[]) {
  if (!browser) return;
  if (tabs.length !== browser.tabs.length || browser.tabs.some((old, i) => {
    const next = tabs[i];
    return !next || next.id !== old.id || next.revision !== old.revision || next.active !== old.active;
  })) browser.dismiss();
}

// A quick Ctrl+Tab switches directly. Holding Ctrl or using the Window menu
// browses snapshots. Only the final choice loads a document into the viewport.
export function browseDocuments(tabs: DocTabSummary[], choose: (id: string) => void, key?: KeyboardEvent) {
  if (browser || !tabs.length || document.querySelector("dialog[open]")) return;
  const first = key ? cycleDocTab(tabs, key.shiftKey) : tabs.find(tab => tab.active)?.id;
  if (!first) return;
  const controls = new AbortController();
  const { signal } = controls;
  const dialog = document.createElement("dialog");
  dialog.className = "document-browser";
  dialog.setAttribute("aria-label", t("打开的文档"));
  const list = document.createElement("div");
  list.className = "document-grid";
  const path = document.createElement("div");
  path.className = "document-path";
  path.setAttribute("aria-live", "polite");
  const counter = document.createElement("span");
  let timer = 0;
  let selected = tabs.findIndex(tab => tab.id === first);
  const buttons: HTMLButtonElement[] = [];
  const pending = new Map<number, HTMLElement>();
  let loading = false;

  function finish(index?: number) {
    if (signal.aborted) return;
    controls.abort();
    clearTimeout(timer);
    browser = undefined;
    if (dialog.open) dialog.close();
    dialog.remove();
    const tab = index === undefined ? undefined : tabs[index];
    if (tab && !tab.active) choose(tab.id);
  }

  // Process visible tiles one at a time, starting at the chosen document.
  // Never do work for every model just because the user pressed a shortcut.
  async function previews() {
    if (loading || signal.aborted || !dialog.open) return;
    loading = true;
    try {
      while (!signal.aborted && pending.size) {
        const top = list.scrollTop, bottom = top + list.clientHeight;
        const index = pending.has(selected) ? selected : [...pending.keys()].find(i => {
          const item = buttons[i];
          return item && item.offsetTop < bottom && item.offsetTop + item.offsetHeight > top;
        });
        if (index === undefined) break;
        const slot = pending.get(index)!;
        pending.delete(index);
        const tab = tabs[index]!;
        const data = await Solid.documentThumbnail(tab.id, tab.revision).catch(() => "");
        if (data && !signal.aborted) {
          const image = document.createElement("img");
          image.alt = "";
          image.src = "data:image/png;base64," + data;
          slot.replaceChildren(image);
        }
      }
    } finally { loading = false; }
  }

  function highlight(index: number, keyboard = true) {
    selected = (index + tabs.length) % tabs.length;
    if (!dialog.open) return;
    const tab = tabs[selected]!;
    path.textContent = tab.path || displayTitle(tab.title);
    path.title = path.textContent;
    counter.textContent = (selected + 1) + " / " + tabs.length;
    buttons.forEach((button, i) => {
      button.tabIndex = i === selected ? 0 : -1;
      button.setAttribute("aria-pressed", String(i === selected));
    });
    const item = buttons[selected]!;
    item.focus({ preventScroll: true });
    if (keyboard) item.scrollIntoView({ block: "nearest", inline: "nearest" });
    void previews();
  }

  function show() {
    if (signal.aborted || dialog.open) return;
    if (document.querySelector("dialog[open]")) return finish();
    const header = document.createElement("header");
    const title = document.createElement("strong");
    title.textContent = t("打开的文档");
    header.append(title, path, counter);
    dialog.append(header, list);
    list.style.setProperty("--count", String(Math.min(4, tabs.length)));
    tabs.forEach((tab, i) => {
      const button = document.createElement("button");
      button.type = "button";
      button.dataset.docId = tab.id;
      const caption = displayTitle(tab.title) || docKindLabel(tab.kind);
      button.title = tab.path || caption;
      const preview = document.createElement("span");
      preview.className = "document-image";
      preview.innerHTML = docKindIconSVG(tab.kind, 46);
      const name = document.createElement("span");
      name.textContent = (tab.dirty && !caption.startsWith("*") ? "*" : "") + caption;
      const label = document.createElement("span");
      label.className = "document-caption";
      label.innerHTML = docKindIconSVG(tab.kind, 16);
      label.append(name);
      button.append(preview, label);
      button.addEventListener("pointermove", () => {
        if (i !== selected) highlight(i, false);
      });
      button.addEventListener("click", () => finish(i));
      button.tabIndex = i === selected ? 0 : -1;
      list.append(button);
      buttons.push(button);
      pending.set(i, preview);
    });
    document.body.append(dialog);
    dialog.showModal();
    highlight(selected);
    list.addEventListener("scroll", previews, { signal });
    window.addEventListener("resize", previews, { signal });
  }

  browser = { tabs, dismiss: () => finish() };
  dialog.addEventListener("cancel", e => { e.preventDefault(); finish(); });
  dialog.addEventListener("click", e => {
    if (e.target === dialog) finish();
  });
  window.addEventListener("blur", () => finish(), { signal });
  window.addEventListener("keydown", e => {
    if (e.isComposing) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    switch (e.key) {
      case "Escape": return finish();
      case "Enter": return finish(selected);
      case "Tab": return highlight(selected + (e.shiftKey ? -1 : 1));
      case "ArrowRight": return highlight(selected + 1);
      case "ArrowLeft": return highlight(selected - 1);
      case "ArrowUp":
      case "ArrowDown": {
        show();
        if (signal.aborted) return;
        const cols = buttons.filter(b => b.offsetTop === buttons[0]!.offsetTop).length;
        return highlight(selected + (e.key === "ArrowDown" ? cols : -cols));
      }
    }
  }, { capture: true, signal });
  if (key) {
    window.addEventListener("keyup", e => {
      if (e.key === "Control" && !e.ctrlKey) finish(selected);
    }, { capture: true, signal });
    timer = window.setTimeout(show, 140);
  } else show();
}
