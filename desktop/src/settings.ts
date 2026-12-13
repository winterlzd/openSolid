// Application settings for openSolid Desktop.
// UI chrome always uses the system font (--font) and is intentionally not configurable.
// 3D viewport and engineering drawings default to the bundled FangSong font (openSolidFangSong)
// and can be switched to other fonts here.

export type FontPresetId =
  | "fangsong"
  | "system"
  | "songti"
  | "heiti"
  | "kaiti"
  | "mono"
  | "custom";

export interface FontPresetSpec {
  id: FontPresetId;
  label: string;
  cssFamily: string;
}

export const BUILTIN_FANGSONG_CSS =
  '"openSolidFangSong", "Zhuque Fangsong", "STFangsong", "FangSong", "仿宋", "FangSong_GB2312", serif';

export const FONT_PRESETS: FontPresetSpec[] = [
  {
    id: "fangsong",
    label: "仿宋（内置，默认）",
    cssFamily: BUILTIN_FANGSONG_CSS,
  },
  {
    id: "system",
    label: "系统无衬线 (PingFang / Segoe UI)",
    cssFamily: 'system-ui, -apple-system, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif',
  },
  {
    id: "songti",
    label: "宋体 (Songti / SimSun)",
    cssFamily: '"Songti SC", "SimSun", "NSimSun", "Noto Serif CJK SC", serif',
  },
  {
    id: "heiti",
    label: "黑体 (Heiti / Microsoft YaHei)",
    cssFamily: '"PingFang SC", "Hiragino Sans GB", "Heiti SC", "Microsoft YaHei", "SimHei", "Noto Sans CJK SC", sans-serif',
  },
  {
    id: "kaiti",
    label: "楷体 (Kaiti / KaiTi)",
    cssFamily: '"Kaiti SC", "STKaiti", "KaiTi", "FangSong", serif',
  },
  {
    id: "mono",
    label: "等宽字体 (Monospace)",
    cssFamily: 'ui-monospace, "SF Mono", "Menlo", "Consolas", "Liberation Mono", monospace',
  },
  {
    id: "custom",
    label: "自定义字体…",
    cssFamily: BUILTIN_FANGSONG_CSS,
  },
];

const CUSTOM_FONT_SUGGESTIONS = [
  "STFangsong",
  "FangSong",
  "LXGW WenKai",
  "PingFang SC",
  "Hiragino Sans GB",
  "Songti SC",
  "Kaiti SC",
  "Microsoft YaHei",
  "SimSun",
  "KaiTi",
  "Noto Sans CJK SC",
  "Noto Serif CJK SC",
  "Arial",
  "Helvetica Neue",
  "Times New Roman",
  "Consolas",
  "SF Mono",
];

export interface AppFontSetting {
  preset: FontPresetId;
  customFamily: string;
}

export interface AppSettings {
  viewportFont: AppFontSetting;
  drawingFont: AppFontSetting;
}

const STORAGE_KEY = "openSolid.settings.v1";

function defaultSettings(): AppSettings {
  return {
    viewportFont: { preset: "fangsong", customFamily: "" },
    drawingFont: { preset: "fangsong", customFamily: "" },
  };
}

function sanitizePreset(v: unknown): FontPresetId {
  if (
    v === "fangsong" ||
    v === "system" ||
    v === "songti" ||
    v === "heiti" ||
    v === "kaiti" ||
    v === "mono" ||
    v === "custom"
  ) {
    return v;
  }
  return "fangsong";
}

function sanitizeCustomFamily(raw: string): string {
  return raw.replace(/[\r\n;{}<>]/g, "").trim();
}

function quoteFontFamilyList(raw: string): string {
  const cleaned = sanitizeCustomFamily(raw);
  if (!cleaned) return BUILTIN_FANGSONG_CSS;
  const parts = cleaned
    .split(",")
    .map((p) => p.trim())
    .filter(Boolean)
    .map((p) => {
      if ((p.startsWith('"') && p.endsWith('"')) || (p.startsWith("'") && p.endsWith("'"))) {
        return p;
      }
      if (/^(serif|sans-serif|monospace|system-ui|-apple-system|ui-monospace|cursive|fantasy)$/i.test(p)) {
        return p;
      }
      return `"${p.replace(/"/g, "")}"`;
    });
  if (!parts.length) return BUILTIN_FANGSONG_CSS;
  return `${parts.join(", ")}, sans-serif`;
}

export function resolveFontFamily(setting: AppFontSetting): string {
  if (setting.preset === "custom") {
    return quoteFontFamilyList(setting.customFamily);
  }
  const spec = FONT_PRESETS.find((p) => p.id === setting.preset);
  return spec ? spec.cssFamily : BUILTIN_FANGSONG_CSS;
}

let cachedSettings: AppSettings = loadSettingsFromStorage();
const listeners = new Set<() => void>();

function loadSettingsFromStorage(): AppSettings {
  const def = defaultSettings();
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return def;
    const parsed = JSON.parse(raw) as Partial<AppSettings>;
    return {
      viewportFont: {
        preset: sanitizePreset(parsed.viewportFont?.preset),
        customFamily: typeof parsed.viewportFont?.customFamily === "string" ? parsed.viewportFont.customFamily : "",
      },
      drawingFont: {
        preset: sanitizePreset(parsed.drawingFont?.preset),
        customFamily: typeof parsed.drawingFont?.customFamily === "string" ? parsed.drawingFont.customFamily : "",
      },
    };
  } catch {
    return def;
  }
}

function saveSettingsToStorage(s: AppSettings): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(s));
  } catch {
    // ignore storage quota / private mode errors
  }
}

export function getAppSettings(): AppSettings {
  return {
    viewportFont: { ...cachedSettings.viewportFont },
    drawingFont: { ...cachedSettings.drawingFont },
  };
}

export function getViewportFontFamily(): string {
  return resolveFontFamily(cachedSettings.viewportFont);
}

export function getDrawingFontFamily(): string {
  return resolveFontFamily(cachedSettings.drawingFont);
}

export function applyFontSettings(next?: AppSettings): void {
  if (next) {
    cachedSettings = {
      viewportFont: {
        preset: sanitizePreset(next.viewportFont.preset),
        customFamily: sanitizeCustomFamily(next.viewportFont.customFamily),
      },
      drawingFont: {
        preset: sanitizePreset(next.drawingFont.preset),
        customFamily: sanitizeCustomFamily(next.drawingFont.customFamily),
      },
    };
    saveSettingsToStorage(cachedSettings);
  }
  const root = document.documentElement;
  // Only 3D viewport and engineering drawing font variables are updated;
  // --font (UI chrome) stays on the system font and cannot be changed.
  root.style.setProperty("--viewport-font", getViewportFontFamily());
  root.style.setProperty("--drawing-font", getDrawingFontFamily());
  for (const fn of listeners) {
    try {
      fn();
    } catch {
      // ignore listener errors
    }
  }
}

export function onFontSettingsChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

function escHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c] ?? c));
}

function ensureSettingsModalHost(): HTMLElement {
  let host = document.querySelector<HTMLElement>("#settings-modal");
  if (!host) {
    host = document.createElement("div");
    host.id = "settings-modal";
    host.className = "new-doc-modal-host";
    host.hidden = true;
    document.body.appendChild(host);
  }
  return host;
}

export function closeSettingsModal(): void {
  const host = document.querySelector<HTMLElement>("#settings-modal");
  if (host) {
    host.hidden = true;
    host.innerHTML = "";
  }
}

export function openSettingsModal(): void {
  const host = ensureSettingsModalHost();
  const s = getAppSettings();

  const optionsHTML = (selected: FontPresetId) =>
    FONT_PRESETS.map(
      (p) => `<option value="${p.id}" ${p.id === selected ? "selected" : ""}>${escHTML(p.label)}</option>`,
    ).join("");

  const datalistHTML = CUSTOM_FONT_SUGGESTIONS.map((f) => `<option value="${escHTML(f)}"></option>`).join("");

  host.innerHTML = `
    <div class="nd-backdrop" data-settings-backdrop>
      <div class="nd-dialog settings-dialog" role="dialog" aria-modal="true" aria-labelledby="settings-title">
        <div class="nd-header">
          <span class="nd-title" id="settings-title">设置</span>
          <button type="button" class="nd-close" data-settings-close title="关闭 (Esc)">✕</button>
        </div>
        <div class="nd-body settings-body">
          <div class="settings-section">
            <div class="settings-section-title">字体设置</div>
            <p class="settings-note">
              3D 视图与工程图默认启用内置「朱雀仿宋」字体；界面（UI）始终使用系统字体且不可更改。
            </p>

            <div class="settings-field">
              <label for="set-vp-preset">3D 视图字体</label>
              <select id="set-vp-preset">${optionsHTML(s.viewportFont.preset)}</select>
            </div>
            <div class="settings-field" id="set-vp-custom-row" ${s.viewportFont.preset === "custom" ? "" : "hidden"}>
              <label for="set-vp-custom">自定义字体名</label>
              <input id="set-vp-custom" type="text" list="os-font-suggestions" value="${escHTML(s.viewportFont.customFamily)}" placeholder="输入系统字体名称，如 Arial, LXGW WenKai" />
            </div>
            <div class="settings-preview" id="set-vp-preview" style="font-family: ${escHTML(resolveFontFamily(s.viewportFont))}">
              3D 视图预览：前视基准面 · Ø28.00 ±0.05 · R10 · *等轴测
            </div>

            <div class="settings-divider"></div>

            <div class="settings-field">
              <label for="set-drw-preset">工程图字体</label>
              <select id="set-drw-preset">${optionsHTML(s.drawingFont.preset)}</select>
            </div>
            <div class="settings-field" id="set-drw-custom-row" ${s.drawingFont.preset === "custom" ? "" : "hidden"}>
              <label for="set-drw-custom">自定义字体名</label>
              <input id="set-drw-custom" type="text" list="os-font-suggestions" value="${escHTML(s.drawingFont.customFamily)}" placeholder="输入系统字体名称，如 FangSong, Noto Serif CJK SC" />
            </div>
            <div class="settings-preview" id="set-drw-preview" style="font-family: ${escHTML(resolveFontFamily(s.drawingFont))}">
              工程图预览：法兰座 比例 1:2 · 剖面 A-A · 4×Ø9 沉头孔
            </div>

            <datalist id="os-font-suggestions">${datalistHTML}</datalist>
          </div>
        </div>
        <div class="nd-footer settings-footer">
          <button type="button" class="settings-btn-secondary" id="set-reset-btn">恢复默认（仿宋）</button>
          <button type="button" class="settings-btn-primary" data-settings-close>完成</button>
        </div>
      </div>
    </div>
  `;
  host.hidden = false;

  const vpPresetEl = host.querySelector<HTMLSelectElement>("#set-vp-preset")!;
  const vpCustomRow = host.querySelector<HTMLElement>("#set-vp-custom-row")!;
  const vpCustomEl = host.querySelector<HTMLInputElement>("#set-vp-custom")!;
  const vpPreviewEl = host.querySelector<HTMLElement>("#set-vp-preview")!;

  const drwPresetEl = host.querySelector<HTMLSelectElement>("#set-drw-preset")!;
  const drwCustomRow = host.querySelector<HTMLElement>("#set-drw-custom-row")!;
  const drwCustomEl = host.querySelector<HTMLInputElement>("#set-drw-custom")!;
  const drwPreviewEl = host.querySelector<HTMLElement>("#set-drw-preview")!;

  const syncFromUI = () => {
    const next: AppSettings = {
      viewportFont: {
        preset: sanitizePreset(vpPresetEl.value),
        customFamily: vpCustomEl.value,
      },
      drawingFont: {
        preset: sanitizePreset(drwPresetEl.value),
        customFamily: drwCustomEl.value,
      },
    };
    vpCustomRow.hidden = next.viewportFont.preset !== "custom";
    drwCustomRow.hidden = next.drawingFont.preset !== "custom";
    vpPreviewEl.style.fontFamily = resolveFontFamily(next.viewportFont);
    drwPreviewEl.style.fontFamily = resolveFontFamily(next.drawingFont);
    applyFontSettings(next);
  };

  vpPresetEl.addEventListener("change", syncFromUI);
  vpCustomEl.addEventListener("input", syncFromUI);
  drwPresetEl.addEventListener("change", syncFromUI);
  drwCustomEl.addEventListener("input", syncFromUI);

  host.querySelector("#set-reset-btn")?.addEventListener("click", () => {
    const def = defaultSettings();
    vpPresetEl.value = def.viewportFont.preset;
    vpCustomEl.value = "";
    drwPresetEl.value = def.drawingFont.preset;
    drwCustomEl.value = "";
    syncFromUI();
  });

  host.querySelectorAll("[data-settings-close]").forEach((btn) => {
    btn.addEventListener("click", closeSettingsModal);
  });
  host.querySelector("[data-settings-backdrop]")?.addEventListener("click", (e) => {
    if (e.target === e.currentTarget) closeSettingsModal();
  });

  const onKey = (e: KeyboardEvent) => {
    if (host.hidden) {
      window.removeEventListener("keydown", onKey, true);
      return;
    }
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeSettingsModal();
      window.removeEventListener("keydown", onKey, true);
    }
  };
  window.addEventListener("keydown", onKey, true);
}
