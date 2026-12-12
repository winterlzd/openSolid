import type { HoleSection } from "./mygo";
import { formatUnitValue, type UnitSystem } from "./ui";

// Use the resolved kernel section, including dimensions from the standard
// library. Through bores have no intrinsic length and use a broken end mark.
export function refreshHolePreview(h: HoleSection | undefined, units: UnitSystem) {
  const host = document.querySelector<HTMLElement>("#hole-preview");
  if (!host) return;
  if (!h) {
    host.replaceChildren();
    return;
  }
  const mm = (x: number) => formatUnitValue(x, units);
  const r = h.diameter / 2, outer = (h.headDiameter ?? h.diameter) / 2;
  const shoulder = h.headDepth ?? 0;
  const depth = h.depth ?? shoulder + 2.5 * r;
  const end = h.totalDepth ?? depth;
  const scale = Math.min(29 / outer, 70 / end);
  const top = 10, cx = 37;
  const x = r * scale, head = outer * scale, y = top + shoulder * scale;
  const bottom = top + depth * scale, tip = top + end * scale;
  const side = (sign: number) => {
    const tipPath = h.pointDepth ? `L${cx} ${tip}` : h.through ? "" : `H${cx}`;
    const neck = h.headAngle ? `L${cx + sign * x} ${y}` : `V${y}H${cx + sign * x}`;
    return `M${cx + sign * head} ${top}${neck}V${bottom}${tipPath}`;
  };
  const rows = [
    "Ø" + mm(h.diameter),
    h.through ? "完全贯穿" : "有效孔深 " + mm(depth),
    ...(h.headDiameter ? ["沉头 Ø" + mm(h.headDiameter), "沉头深 " + mm(shoulder)] : []),
    ...(h.through ? [] : [h.pointAngle ? "钻尖 " + h.pointAngle + "°" : "平底", "总深 " + mm(end)]),
  ];
  host.innerHTML = `<svg viewBox="0 0 74 90" role="img" aria-label="孔截面">
    <path d="M${cx} 1V${tip + 9}" stroke="#8899ab" stroke-dasharray="8 3 1 3"/>
    <path d="M2 ${top}H${cx - head} M${cx + head} ${top}H72" stroke="#70859e"/>
    <path d="${side(-1)} ${side(1)}" fill="none" stroke="#1667b9" stroke-width="1.6"/>
    ${h.through ? `<path d="M${cx - x - 4} ${bottom}l${x} -2 6 4 ${x + 2} -2" stroke="#70859e" fill="none"/>` : ""}
  </svg><div>${rows.map(row => `<div>${row}</div>`).join("")}</div>`;
}
