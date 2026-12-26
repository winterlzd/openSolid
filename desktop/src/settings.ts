import { applyLanguage, languages, translate, t, type Language } from "./i18n";
import { nativeCanvas, syncNative } from "./native_workspace";
import type { DisplayStyle } from "./viewport";
// Application settings for openSolid Desktop.
// UI chrome always uses the system font (--font) and is intentionally not configurable.
// The built-in preset uses the GB lettering face on drawings and FangSong in the 3D viewport.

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
const BUILTIN_DRAWING_CSS = '"openSolid Drawing GB", ' + BUILTIN_FANGSONG_CSS;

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

export interface AppFontSetting {
  preset: FontPresetId;
  customFamily: string;
}

export interface SketchPreferences {
  normalTo: boolean;
  showGrid: boolean;
  gridStep: number;
  snapRadius: number;
  midpoint: boolean;
  quadrant: boolean;
  intersection: boolean;
  tangent: boolean;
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

export function softwareSampling() {
  return cachedSettings.softwareSampling;
}

export interface ViewControls {
  fitStandard: boolean;
  rotationSpeed: number;
  animate: boolean;
  triad: boolean;
  pivot: boolean;
  highlight: boolean;
  pickRadius: number;
  motionBlur: boolean;
  perspective: boolean;
  reverseWheel: boolean;
  zoomAboutCenter: boolean;
  arrowDegrees: number;
}

export function viewControls(): Readonly<ViewControls> {
  return cachedSettings.controls;
}

export interface AppSettings {
  language: Language;
  windowBlur: boolean;
  displayStyle: DisplayStyle;
  recoveryMinutes: number;
  backup: boolean;
  defaultSolidWorks: boolean;
  verifyExactExport: boolean;
  viewLabels: boolean;
  adaptiveNavigation: boolean;
  softwareSampling: "auto" | "quality" | "speed";
  lightweight: boolean;
  memoryMiB: number;
  gpuMiB: number;
  controls: ViewControls;
  gbViews: boolean;
  sketch: SketchPreferences;
  viewportFont: AppFontSetting;
  drawingFont: AppFontSetting;
}

const STORAGE_KEY = "openSolid.settings.v1";

export function defaultSettings(): AppSettings {
  return {
    language: "zh-CN",
    defaultSolidWorks: false,
    verifyExactExport: false,
    adaptiveNavigation: true, softwareSampling: "auto",
    lightweight: false, memoryMiB: 512, gpuMiB: 256,
    windowBlur: true, displayStyle: "shadedEdges", recoveryMinutes: 1, backup: true, viewLabels: true,
    controls: {
      motionBlur: true, perspective: false, reverseWheel: false, zoomAboutCenter: false, arrowDegrees: 15,
      fitStandard: false, rotationSpeed: 100, animate: true, triad: true, pivot: true, highlight: true, pickRadius: 100,
    },
    gbViews: false,
    sketch: {
      snapping: true, relations: true, gridSnap: false, numericInput: false, normalTo: true,
      showGrid: true, gridStep: 0, snapRadius: 100, midpoint: true, quadrant: true, intersection: true, tangent: true,
    },
    viewportFont: { preset: "fangsong", customFamily: "" },
    drawingFont: { preset: "fangsong", customFamily: "" },
  };
}

function sanitizeCustomFamily(raw: string): string {
  return raw.replace(/[\0\r\n;{}<>]/g, "").trim().slice(0, 500);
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

// Only declared paths can cross the native dialog boundary. Values travel as
// strings so system checkboxes, popup menus and text fields share one contract.
type SettingKey = { [K in keyof AppSettings]: AppSettings[K] extends object
  ? `${K}.${keyof AppSettings[K] & string}` : K }[keyof AppSettings];
const defaults = defaultSettings();
function readOption(settings: Partial<AppSettings>, key: SettingKey): unknown {
  const [group, field] = key.split(".");
  const value = settings?.[group as keyof AppSettings];
  if (!field) return value;
  return typeof value === "object" && value ? Reflect.get(value, field) : undefined;
}
function option(key: SettingKey, label: string, ids: (number | string)[] = [], labels = ids.map(String), requires = "", when = "true") {
  const reset = readOption(defaults, key);
  const kind = ids.length ? "select" : typeof reset === "boolean" ? "check" : "text";
  return { key, label, kind, ids: ids.map(String), labels, reset: String(reset), requires, when };
}
const scales = [50, 75, 100, 125, 150, 200];
const degrees = [1, 5, 10, 15, 30, 45, 90];
const percent = scales.map(n => `${n}%`);
function fonts(group: "viewportFont" | "drawingFont", label: string) {
  const builtin = group === "drawingFont" ? "国标制图字体（内置）" : "仿宋（内置）";
  return [option(`${group}.preset`, label, FONT_PRESETS.map(f => f.id), [builtin, "系统字体", "宋体", "黑体", "楷体", "等宽字体", "自定义字体"]),
    option(`${group}.customFamily`, "自定义字体名称", [], [], `${group}.preset`, "custom")];
}
const pages = [
  { title: "外观", icon: "paintpalette", note: "窗口背景效果取决于系统支持。开启减少透明度或高对比度时，工作区自动使用不透明背景。", rows: [
    option("language", "语言", [...languages], ["简体中文", "English", "日本語"]),
    option("windowBlur", "模糊窗口背景"), option("controls.triad", "显示视图坐标轴"), option("controls.pivot", "旋转时显示中心点"),
    option("displayStyle", "模型显示样式", ["shadedEdges", "shaded", "hlv", "hidden", "wire"], ["带边线上色", "上色", "消除隐藏线", "隐藏线可见", "线架图"]),
  ] },
  { title: "视图", icon: "rotate.3d", note: "滚轮方向和缩放中心也适用于工程图。旋转速度控制拖动鼠标时模型转过的角度。", rows: [
    option("controls.perspective", "使用透视投影"), option("controls.fitStandard", "切换到标准视图时适合窗口"),
    option("controls.reverseWheel", "反转滚轮缩放方向"), option("controls.zoomAboutCenter", "以屏幕中心缩放"),
    option("controls.arrowDegrees", "方向键旋转角度", degrees, degrees.map(n => `${n}°`)),
    option("controls.rotationSpeed", "鼠标旋转速度", scales, percent),
  ] },
  { title: "选择", icon: "cursorarrow", note: "增大选择范围更容易选中细小的边和顶点。缩小范围便于在密集的几何体中精确选择。", rows: [
    option("controls.highlight", "指针经过模型时动态高亮"), option("controls.pickRadius", "零件边和顶点的选择范围", scales, percent),
  ] },
  { title: "草图", icon: "pencil.and.ruler", note: "绘制时输入线长、角度或直径。按 Tab 切换输入框，按 Enter 确认。仅输入的数值生成驱动尺寸。", rows: [
    option("sketch.normalTo", "进入草图时自动正视草图平面"), option("sketch.numericInput", "绘制时在屏幕上输入尺寸"),
    option("sketch.showGrid", "显示草图网格"), option("sketch.snapping", "启用草图捕捉"),
    option("sketch.relations", "自动添加几何关系", [], [], "sketch.snapping"),
  ] },
  { title: "关系与捕捉", icon: "point.3.connected.trianglepath.dotted", note: "在“草图”中启用捕捉后生效。按住 Ctrl 或 ⌘ 可临时暂停捕捉，快速捕捉命令可单独指定目标。", rows: [
    option("sketch.midpoint", "中点"), option("sketch.quadrant", "象限点"), option("sketch.intersection", "交点"), option("sketch.tangent", "相切"),
    option("sketch.snapRadius", "几何捕捉范围", scales, percent), option("sketch.gridSnap", "捕捉到网格"),
    option("sketch.gridStep", "网格捕捉间距", [0, 0.1, 0.5, 1, 2, 5, 10], ["随缩放调整", "0.1 mm", "0.5 mm", "1 mm", "2 mm", "5 mm", "10 mm"]),
  ] },
  { title: "工程图", icon: "doc.richtext", note: "第一角法在主视图下方放俯视图，右侧放左视图。投影习惯也用于标准侧视、基准面和 MCP 多视图，已有图纸和草图保持原方向。", rows: [
    option("gbViews", "使用国标习惯（第一角法）"), option("viewLabels", "从视图调色板插入单个视图时显示标签"),
  ] },
  { title: "字体", icon: "textformat", note: "工程图默认使用长仿宋汉字和 B 型直体字母数字。3D 视图默认使用朱雀仿宋，自定义字体需已安装。", rows: [
    ...fonts("viewportFont", "3D 视图字体"), ...fonts("drawingFont", "工程图字体"),
  ] },
  { title: "性能", icon: "speedometer", note: "导航停止后恢复完整分辨率。轻量化时在树中选择组件以加载几何。预算按视口几何估算，超出时显示包围盒。", rows: [
    option("adaptiveNavigation", "高分屏导航加速"), option("controls.animate", "切换视图时播放过渡动画"), option("controls.motionBlur", "旋转和平移时启用动态模糊"),
    option("softwareSampling", "软件渲染抗锯齿（重启生效）", ["auto","quality","speed"], ["自动（2× 屏单采样）","质量优先（多重采样）","速度优先（单采样）"]),
    option("lightweight", "轻量化打开装配体"),
    option("memoryMiB", "几何内存预算（MiB）", [64,128,256,512,1024,2048,4096]),
    option("gpuMiB", "几何显存预算（MiB）", [32,64,128,256,512,1024,2048]),
  ] },
  { title: "保存", icon: "square.and.arrow.down", note: "首次保存和另存为时按文档类型推荐 SLDPRT、SLDASM 或 SLDDRW，同时保留可编辑的 openSolid 副本。由 openSolid 离线写入和回读，支持实体、固定组件和静态图纸。请用副本继续编辑特征、配合和关联视图。", rows: [
    option("defaultSolidWorks", "默认保存为 SOLIDWORKS 文件（实验性）"),
    option("verifyExactExport", "导出精确 STEP 或 IGES 后回读校验（较慢）"),
  ] },
  { title: "备份与恢复", icon: "clock.arrow.circlepath", note: "自动恢复定期保存已修改文档的副本。通过“文件 → 恢复文档”找回副本或上次保存的版本。关闭备份会保留已有副本。", rows: [
    option("recoveryMinutes", "自动恢复间隔", [1, 3, 5, 10, 15, 30], [1, 3, 5, 10, 15, 30].map(n => `${n} 分钟`)),
    option("backup", "覆盖保存前备份上一版本"),
  ] },
];

export function normalizeSettings(raw: Partial<AppSettings>, edits: Record<string, string> = {}): AppSettings {
  const result = defaultSettings();
  for (const {rows} of pages) for (const {key, ids, reset} of rows) {
    const type = typeof readOption(defaults, key);
    const stored = readOption(raw, key);
    const value = edits[key] ?? (typeof stored === type ? String(stored) : reset);
    if (ids.length && !ids.includes(value)) continue;
    if (type === "boolean" && !["true", "false"].includes(value)) continue;
    const [group, field] = key.split(".");
    const target = field ? result[group as keyof AppSettings] : result;
    Object.assign(target, { [field ?? key]: type === "boolean" ? value === "true" : type === "number" ? Number(value) : sanitizeCustomFamily(value) });
  }
  return result;
}

export function settingsPages(settings = cachedSettings, platform = typeof document === "undefined" ? undefined : document.documentElement.dataset.platform) {
  const localize = (text: string) => translate(text, settings.language);
  return pages.map(page => ({ ...page, title: localize(page.title), note: localize(page.note), rows: page.rows
    .filter(row=>row.key!=="softwareSampling" || !platform || platform==="linux" || platform==="win32")
    .map(row => ({ ...row, label: localize(row.label), labels: row.labels.map(localize), value: String(readOption(settings, row.key)) })) }));
}

export function windowBlurEnabled() { return cachedSettings.windowBlur; }

let cachedSettings: AppSettings = loadSettingsFromStorage();
const listeners = new Set<() => void>();

function loadSettingsFromStorage(): AppSettings {
  const def = defaultSettings();
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return def;
    const parsed = JSON.parse(raw) as Partial<AppSettings>;
    return normalizeSettings(parsed);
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
  return structuredClone(cachedSettings);
}

export function getViewportFontFamily(): string {
  return resolveFontFamily(cachedSettings.viewportFont);
}

export function getDrawingFontFamily(): string {
  return resolveDrawingFontFamily(cachedSettings.drawingFont);
}

function resolveDrawingFontFamily(setting: AppFontSetting): string {
  if (setting.preset === "fangsong" || (setting.preset === "custom" && !sanitizeCustomFamily(setting.customFamily))) {
    return BUILTIN_DRAWING_CSS;
  }
  return resolveFontFamily(setting);
}

export function applyAppSettings(next?: AppSettings): void {
  if (next) {
    cachedSettings = normalizeSettings(next);
    saveSettingsToStorage(cachedSettings);
  }
  if (typeof document === "undefined") return;
  const root = document.documentElement;
  applyLanguage(cachedSettings.language);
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

export function applySettingsEdits(edits: Record<string, string>) {
  applyAppSettings(normalizeSettings(cachedSettings, edits));
}

// Standalone browser development uses the same pages as the OS dialogs.
export function openSettingsModal() {
  if (nativeCanvas) { void syncNative("openSettings"); return; }
  if (document.querySelector("#settings-modal[open]")) return;
  const dialog = document.createElement("dialog");
  dialog.id = "settings-modal";
  dialog.setAttribute("aria-label", t("设置"));
  dialog.innerHTML = `<main><nav aria-label="${t("设置分类")}"></nav><section></section></main>
    <footer><button>${t("重置本页")}</button><button>${t("全部重置")}</button><button>${t("取消")}</button><button class="primary">${t("确定")}</button></footer>`;
  const nav = dialog.querySelector("nav")!, panel = dialog.querySelector("section")!;
  const draft = settingsPages();
  let current = 0;
  function showPage(index: number) {
    current = index;
    const page = draft[index]!;
    Array.from(nav.children).forEach((b,i) => b.setAttribute("aria-pressed", String(i === index)));
    panel.replaceChildren();
    const heading = document.createElement("h2");
    heading.textContent = page.title;
    panel.append(heading);
    const fields = new Map<string, HTMLInputElement | HTMLSelectElement>();
    const update = () => {
      for (const row of page.rows) {
        const field = fields.get(row.key)!;
        field.disabled = !!row.requires && page.rows.find(r => r.key === row.requires)?.value !== row.when;
      }
      for (const node of panel.querySelectorAll<HTMLElement>("[data-preview]")) {
        const settings = normalizeSettings(cachedSettings, Object.fromEntries(page.rows.map(r => [r.key, r.value])));
        node.style.fontFamily = node.dataset.preview === "viewportFont"
          ? resolveFontFamily(settings.viewportFont) : resolveDrawingFontFamily(settings.drawingFont);
      }
    };
    for (const row of page.rows) {
      const label = document.createElement("label");
      label.textContent = row.label;
      const field = row.kind === "select" ? document.createElement("select") : document.createElement("input");
      if (field instanceof HTMLSelectElement) {
        row.ids.forEach((id,i) => field.add(new Option(row.labels[i], id)));
      } else if (row.kind === "check") {
        field.type = "checkbox";
        field.checked = row.value === "true";
      }
      field.value = row.value;
      field.id = `set-${row.key.replaceAll(".", "-")}`;
      fields.set(row.key, field);
      field.oninput = () => {
        row.value = field instanceof HTMLInputElement && field.type === "checkbox" ? String(field.checked) : field.value;
        update();
      };
      label.append(field);
      panel.append(label);
      if (row.kind === "text") {
        const example = document.createElement("output");
        example.dataset.preview = row.key.split(".")[0]!;
        example.textContent = t("前视基准面  ·  Ø28.00 ±0.05  ·  剖面 A-A");
        panel.append(example);
      }
    }
    const note = document.createElement("p");
    note.textContent = page.note;
    panel.append(note);
    panel.scrollTop = 0;
    update();
  }
  draft.forEach((page,i) => {
    const b = document.createElement("button");
    b.textContent = page.title;
    b.onclick = () => showPage(i);
    nav.append(b);
  });
  const buttons = dialog.querySelectorAll("footer button");
  for (const i of [0,1]) buttons[i]!.addEventListener("click", () => {
    for (const page of i ? draft : [draft[current]!]) for (const row of page.rows) row.value = row.reset;
    showPage(current);
  });
  buttons[2]!.addEventListener("click", () => dialog.close());
  buttons[3]!.addEventListener("click", () => {
    applySettingsEdits(Object.fromEntries(draft.flatMap(page => page.rows.map(r => [r.key, r.value]))));
    dialog.close();
  });
  dialog.onclose = () => dialog.remove();
  document.body.append(dialog);
  showPage(0);
  dialog.showModal();
}

if (typeof window !== "undefined") {
  window.addEventListener("storage", (event) => {
    if (event.key !== STORAGE_KEY && event.key !== null) return;
    cachedSettings = loadSettingsFromStorage();
    applyAppSettings();
  });
}
