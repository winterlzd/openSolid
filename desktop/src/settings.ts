import {nativeCanvas,syncNative} from "./native_workspace";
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

export interface SketchPreferences {
  snapping: boolean;
  relations: boolean;
  gridSnap: boolean;
  numericInput: boolean;
}

export function sketchPreferences(): Readonly<SketchPreferences> {
  return cachedSettings.sketch;
}

export function gbViewsEnabled() {
  return cachedSettings.gbViews;
}

export function adaptiveNavigationEnabled() {
  return cachedSettings.adaptiveNavigation;
}

export interface ViewControls {
  motionBlur: boolean;
  perspective: boolean;
  reverseWheel: boolean;
  zoomAboutCenter: boolean;
  arrowDegrees: number;
}

const angleSteps = [1, 5, 10, 15, 30, 45, 90];
function sanitizeControls(raw?: Partial<ViewControls>): ViewControls {
  return {
    motionBlur: raw?.motionBlur !== false,
    perspective: raw?.perspective === true,
    reverseWheel: raw?.reverseWheel === true,
    zoomAboutCenter: raw?.zoomAboutCenter === true,
    arrowDegrees: angleSteps.includes(raw?.arrowDegrees ?? -1) ? raw!.arrowDegrees! : 15,
  };
}

export function viewControls(): Readonly<ViewControls> {
  return cachedSettings.controls;
}

export interface AppSettings {
  adaptiveNavigation: boolean;
  controls: ViewControls;
  gbViews: boolean;
  sketch: SketchPreferences;
  viewportFont: AppFontSetting;
  drawingFont: AppFontSetting;
}

const STORAGE_KEY = "openSolid.settings.v1";

export function defaultSettings(): AppSettings {
  return {
    adaptiveNavigation: true,
    controls: sanitizeControls(),
    gbViews: false,
    sketch: { snapping: true, relations: true, gridSnap: false, numericInput: false },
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
      adaptiveNavigation: parsed.adaptiveNavigation !== false,
      controls: sanitizeControls(parsed.controls),
      gbViews: parsed.gbViews === true,
      sketch: {
        snapping: parsed.sketch?.snapping !== false,
        relations: parsed.sketch?.relations !== false,
        gridSnap: parsed.sketch?.gridSnap === true,
        numericInput: parsed.sketch?.numericInput === true,
      },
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
    adaptiveNavigation: cachedSettings.adaptiveNavigation,
    controls: { ...cachedSettings.controls },
    gbViews: cachedSettings.gbViews,
    sketch: { ...cachedSettings.sketch },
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

export function applyAppSettings(next?: AppSettings): void {
  if (next) {
    cachedSettings = {
      adaptiveNavigation: next.adaptiveNavigation !== false,
      controls: sanitizeControls(next.controls),
      gbViews: next.gbViews === true,
      sketch: { ...next.sketch },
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
  if (typeof document === "undefined") return;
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

export function onAppSettingsChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

if (typeof window !== "undefined") {
  window.addEventListener("storage", (event) => {
    if (event.key !== STORAGE_KEY && event.key !== null) return;
    cachedSettings = loadSettingsFromStorage();
    applyAppSettings();
  });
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
    window.removeEventListener("keydown", onSettingsKey, true);
  }
}

export function openSettingsModal(): void {
  if(nativeCanvas){void syncNative("openSettings");return}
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
            <div class="settings-section-title">视图与投影</div>
            <label class="settings-check"><input id="set-gb-views" type="checkbox" ${s.gbViews ? "checked" : ""}/>国标习惯（左视图 · 第一角法）</label>
            <p class="settings-note" id="set-projection-note"></p>
            <label class="settings-check"><input id="set-perspective" type="checkbox" ${s.controls.perspective ? "checked" : ""}/>透视图（默认使用正交投影）</label>
            <div class="settings-checks">
              <label class="settings-check"><input id="set-reverse-wheel" type="checkbox" ${s.controls.reverseWheel ? "checked" : ""}/>反转滚轮缩放方向</label>
              <label class="settings-check"><input id="set-zoom-center" type="checkbox" ${s.controls.zoomAboutCenter ? "checked" : ""}/>以屏幕中心缩放</label>
            </div>
            <div class="settings-field">
              <label for="set-arrow-degrees">方向键旋转角度</label>
              <select id="set-arrow-degrees">${angleSteps.map(step => `<option value="${step}" ${step===s.controls.arrowDegrees ? "selected" : ""}>${step}°</option>`).join("")}</select>
            </div>
            <label class="settings-check" ${document.documentElement.dataset.platform === "darwin" ? "" : "hidden"}><input id="set-motion-blur" type="checkbox" ${s.controls.motionBlur ? "checked" : ""}/>旋转和平移时启用动态模糊</label>
            <label class="settings-check"><input id="set-adaptive-navigation" type="checkbox" ${s.adaptiveNavigation ? "checked" : ""}/>高分屏导航加速</label>
            <p class="settings-note">连续旋转、平移或缩放时暂时降低三维视口分辨率。停止操作后恢复，捕捉精度和截图不受影响。</p>
          </div>
          <div class="settings-section">
            <div class="settings-section-title">草图</div>
            <div class="settings-checks">
              <label class="settings-check"><input id="set-sketch-snaps" type="checkbox" ${s.sketch.snapping ? "checked" : ""}/>草图捕捉</label>
              <label class="settings-check"><input id="set-sketch-relations" type="checkbox" ${s.sketch.relations ? "checked" : ""}/>自动几何关系</label>
              <label class="settings-check"><input id="set-sketch-grid" type="checkbox" ${s.sketch.gridSnap ? "checked" : ""}/>捕捉到网格</label>
            </div>
            <label class="settings-check"><input id="set-sketch-numeric" type="checkbox" ${s.sketch.numericInput ? "checked" : ""}/>绘制时在屏幕上输入尺寸</label>
            <p class="settings-note">放置起点后输入线长与角度、圆直径、圆弧半径或矩形宽高。Tab 切换，Enter 确认。只为输入的数值添加驱动尺寸。</p>
            <p class="settings-note">绘制时按住 Ctrl（Mac 上也可用 ⌘）临时关闭捕捉。按住 Shift 可画正方形或按增量捕捉线长。</p>
          </div>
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
          <button type="button" class="settings-btn-secondary" id="set-reset-btn">恢复默认设置</button>
          <button type="button" class="settings-btn-primary" data-settings-close>完成</button>
        </div>
      </div>
    </div>
  `;
  host.hidden = false;

  const gb = host.querySelector<HTMLInputElement>("#set-gb-views")!;
  const perspective = host.querySelector<HTMLInputElement>("#set-perspective")!;
  const reverse = host.querySelector<HTMLInputElement>("#set-reverse-wheel")!;
  const center = host.querySelector<HTMLInputElement>("#set-zoom-center")!;
  const angle = host.querySelector<HTMLSelectElement>("#set-arrow-degrees")!;
  const blur = host.querySelector<HTMLInputElement>("#set-motion-blur")!;
  const adaptive = host.querySelector<HTMLInputElement>("#set-adaptive-navigation")!;
  const snaps = host.querySelector<HTMLInputElement>("#set-sketch-snaps")!;
  const relations = host.querySelector<HTMLInputElement>("#set-sketch-relations")!;
  const grid = host.querySelector<HTMLInputElement>("#set-sketch-grid")!;
  const numeric = host.querySelector<HTMLInputElement>("#set-sketch-numeric")!;
  const updateOptions = () => {
    host.querySelector("#set-projection-note")!.textContent = (gb.checked
      ? "主视图下方放俯视图，右侧放左视图。"
      : "默认在主视图上方放俯视图，右侧放右视图（第三角法）。") +
      "适用于新图纸、标准侧视命令、基准面和 MCP 多视图。已有图纸和草图保持原方向。";
    relations.disabled = grid.disabled = !snaps.checked;
  };
  updateOptions();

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
      adaptiveNavigation: adaptive.checked,
      controls: { motionBlur: blur.checked, perspective: perspective.checked, reverseWheel: reverse.checked, zoomAboutCenter: center.checked, arrowDegrees: Number(angle.value) },
      gbViews: gb.checked,
      sketch: { snapping: snaps.checked, relations: relations.checked, gridSnap: grid.checked, numericInput: numeric.checked },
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
    updateOptions();
    applyAppSettings(next);
  };

  for (const input of [gb, adaptive, blur, perspective, reverse, center, angle, snaps, relations, grid, numeric]) input.addEventListener("change", syncFromUI);
  vpPresetEl.addEventListener("change", syncFromUI);
  vpCustomEl.addEventListener("input", syncFromUI);
  drwPresetEl.addEventListener("change", syncFromUI);
  drwCustomEl.addEventListener("input", syncFromUI);

  host.querySelector("#set-reset-btn")?.addEventListener("click", () => {
    const def = defaultSettings();
    gb.checked = def.gbViews;
    adaptive.checked = def.adaptiveNavigation;
    blur.checked = def.controls.motionBlur;
    perspective.checked = def.controls.perspective;
    reverse.checked = def.controls.reverseWheel;
    center.checked = def.controls.zoomAboutCenter;
    angle.value = String(def.controls.arrowDegrees);
    snaps.checked = def.sketch.snapping;
    relations.checked = def.sketch.relations;
    grid.checked = def.sketch.gridSnap;
    numeric.checked = def.sketch.numericInput;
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

  window.addEventListener("keydown", onSettingsKey, true);
  gb.focus();
}

function onSettingsKey(e: KeyboardEvent) {
  if (e.key === "Escape") {
    e.preventDefault();
    e.stopPropagation();
    closeSettingsModal();
  }
}
