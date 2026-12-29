import messages from "./translations.json";

export const languages = ["zh-CN", "en", "ja"] as const;
export type Language = typeof languages[number];

// Chinese is the source text. Both the MyGo shell and the web UI read the
// same [English, Japanese] pairs. Never translate command IDs or input values.
const translations: Record<string, string[]> = messages;

export function translate(source: string, language: string): string {
  if (language !== "en" && language !== "ja") return source;
  return translations[source]?.[language === "en" ? 0 : 1] ?? source;
}

export function t(source: string): string {
  return translate(source, typeof document === "undefined" ? "zh-CN" : document.documentElement.lang);
}

// Capture only the initial shell attributes, before documents or editors
// have been mounted. Keep their source strings across language changes.
let shellLabels: { element: Element; attr: string; source: string }[] | undefined;

export function applyLanguage(language: Language) {
  document.documentElement.lang = language;
  if (!shellLabels) {
    shellLabels = [];
    for (const attr of ["title", "placeholder", "aria-label"]) {
      for (const element of document.querySelectorAll(`[${attr}]`)) {
        const source = element.getAttribute(attr)!;
        if (Object.hasOwn(translations, source)) shellLabels.push({ element, attr, source });
      }
    }
  }
  for (const { element, attr, source } of shellLabels) element.setAttribute(attr, t(source));
}

// Only localize the application's unsaved part placeholder. A saved name
// or a title supplied by the user must remain verbatim.
export function displayTitle(title: string): string {
  return title === "*零件" ? t(title) : title;
}

// Sketch supports can be user-named planes or frames. Only translate built-in
// labels, including the numeric offset in older free-standing sketches.
export function displaySupport(
  sketch: {support: string; supportRef?: {kind: string}},
  language = typeof document === "undefined" ? "zh-CN" : document.documentElement.lang,
): string {
  const { support, supportRef } = sketch;
  if (supportRef?.kind === "refPlane" || supportRef?.kind === "refFrame") return support;
  if (support === "实体平面") return translate(support, language);
  const match = /^(前视基准面|上视基准面|左视基准面|右视基准面)( [+-]?\d+(?:\.\d+)?mm)?$/.exec(support);
  return match ? translate(match[1]!, language) + (match[2] ?? "") : support;
}

// Prefer the kernel's English summary. Japanese uses the same counts, so
// feature names and numerical values never need to be parsed from prose.
export function readinessText(report: import("./mygo").ExactReadinessSummary, showWarning = false): string {
  const language = document.documentElement.lang;
  if (language === "en") {
    if (showWarning && report.warningEn) return report.warningEn;
    if (report.summaryEn) return report.summaryEn;
  }
  if (language === "ja") {
    if (report.meshOnlyCount) {
      const reason = `メッシュのみ ${report.meshOnlyCount} 件、厳密形状 ${report.exactCount} 件。厳密 B-Rep は出力できません。`;
      return showWarning ? reason + "対象フィーチャーを抑制するか、メッシュ形式で出力してください。" : reason;
    }
    if (report.ready && report.exactCount) return `OCCT B-Rep 準備完了（厳密形状 ${report.exactCount} 件）`;
  }
  return t(showWarning && report.warning || report.summary);
}
