import type { DesignParameter } from "./mygo";
import { t } from "./i18n";

// Translate the dimension, never the tree name or persistent parameter ID.
export function dimensionLabel(label: string, translate = t) {
  const separator = " · ";
  const index = label.lastIndexOf(separator);
  if (index < 0) return label;
  const start = index + separator.length;
  return label.slice(0, start) + translate(label.slice(start));
}

export function parameterFilter(query: string, drivenOnly: boolean) {
  const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return (p: DesignParameter, value: string) => {
    if (drivenOnly && !p.driven) return false;
    if (!words.length) return true;
    const text = [p.key, p.label, dimensionLabel(p.label), value].join(" ").toLowerCase();
    return words.every(word => text.includes(word));
  };
}
