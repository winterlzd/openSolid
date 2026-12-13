import type {
  AssemblyMassResult,
  AssemblyView,
  ComponentPattern,
  ComponentView,
  DocTabSummary,
  InterferenceView,
  LimitReading,
  MateInferenceView,
  MateInput,
  MateRef,
  MateView,
  Vec3,
} from "./mygo";
import {
  escapeHTML,
  fromUserUnit,
  hideAllPopups,
  icon,
  planeName,
  showContextMenu,
  toUserUnit,
  unitLabel,
  type ContextMenuItem,
  type UnitSystem,
} from "./ui";

import { driveRatio, isMechanical } from "./ui_drive";
import { bindLimitFields, canFlipLimit, isLimit, limitDefaults, limitFields, mountMoveLimits, travelLabel } from "./ui_limit";
import { COMP_COLOR_SWATCHES } from "./ui_component";

// ---- Helpers & Labels -----------------------------------------------------

export const MATE_LABELS: Record<string, { label: string; glyph: string; hint?: string }> = {
  coincident: { label: "重合", glyph: "⌖", hint: "面/边/顶点贴合" },
  parallel: { label: "平行", glyph: "∥", hint: "保持方向平行" },
  perpendicular: { label: "垂直", glyph: "⊥", hint: "保持方向正交 (90°)" },
  tangent: { label: "相切", glyph: "⏊", hint: "圆柱面与平面/圆柱相切" },
  concentric: { label: "同轴心", glyph: "◎", hint: "圆柱/圆弧共轴" },
  lock: { label: "锁定", glyph: "🔒", hint: "锁定相对位姿 (6 DOF)" },
  distance: { label: "距离", glyph: "↔", hint: "指定平面/点间距" },
  limitDistance: { label: "限位距离", glyph: "↤", hint: "允许在上下限之间移动" },
  limitAngle: { label: "限位角度", glyph: "⦟", hint: "限制两法向或轴线的夹角" },
  angle: { label: "角度", glyph: "∠", hint: "指定平面/轴夹角" },
  symmetric: { label: "对称", glyph: "⇋", hint: "两实体关于对称面对称" },
  gear: { label: "齿轮", glyph: "⚙", hint: "两个平行旋转轴，齿数比 A/B" },
  rack: { label: "齿轮齿条", glyph: "⇆", hint: "A 为旋转轴，B 为直线或平面法向" },
  screw: { label: "螺旋", glyph: "↻", hint: "两根共轴的旋转参考，每圈行程为导程" },
  width: { label: "宽度", glyph: "⫿", hint: "将凸耳居中于凹槽两面" },
};

export const PRESET_PARTS: { kind: string; name: string; desc: string }[] = [
  { kind: "plate", name: "带孔底板 Plate", desc: "80×60×12 mm 带通孔底板" },
  { kind: "shaft", name: "圆柱轴 Shaft", desc: "Ø20×60 mm 标准轴" },
  { kind: "collar", name: "套筒 Collar", desc: "Ø36/Ø20×15 mm 轴套" },
  { kind: "bracket", name: "L型支架 Bracket", desc: "L型安装支架" },
  { kind: "block", name: "方块 Block", desc: "40×40×30 mm 基准块" },
  { kind: "gear20", name: "20 齿直齿轮", desc: "模数 2 · Ø12 轴孔 · 演示齿形" },
  { kind: "gear40", name: "40 齿直齿轮", desc: "模数 2 · Ø20 轴孔 · 演示齿形" },
];

export function assemblyStatusText(status: string, totalDof: number): { text: string; cls: string } {
  if (status === "fully_defined") return { text: "完全定义", cls: "fully" };
  if (status === "over_defined") return { text: "过定义", cls: "over" };
  if (status === "unsatisfied") return { text: "无法解出 / 冲突", cls: "warn" };
  return { text: `欠定义 (${totalDof} 自由度)`, cls: "under" };
}

export function formatMateRefLabel(ref: MateRef, comps: ComponentView[]): string {
  if (!ref.componentId) {
    if (ref.refKind === "origin") return "装配体原点";
    return planeName(ref.topoId || "Front");
  }
  const comp = comps.find((c) => c.id === ref.componentId);
  const cname = (comp?.name ?? ref.componentId) + (ref.subPath ? "/" + ref.subPath : "");
  const rk =
    ref.refKind === "face"
      ? (ref.radius && ref.radius > 0 ? "圆柱面" : "面")
      : ref.refKind === "edge"
        ? "边线"
        : ref.refKind === "axis"
          ? "轴线"
          : ref.refKind === "vertex"
            ? "顶点"
            : ref.refKind === "plane"
              ? "基准面"
              : "原点";
  return `${rk}@${cname}`;
}

function mateSummaryText(m: MateView, comps: ComponentView[], units: UnitSystem): string {
  const base = m.name || (MATE_LABELS[m.kind]?.label ?? m.kind);
  const compA = m.refA.componentId ? (comps.find((c) => c.id === m.refA.componentId)?.name ?? m.refA.componentId) : planeName(m.refA.topoId || "基准面");
  const compB = m.refB.componentId ? (comps.find((c) => c.id === m.refB.componentId)?.name ?? m.refB.componentId) : planeName(m.refB.topoId || "基准面");
  const targets = [compA + (m.refA.subPath ? "/" + m.refA.subPath : ""), compB + (m.refB.subPath ? "/" + m.refB.subPath : "")].join(", ");
  const extra =
    m.kind === "distance"
      ? ` [${m.value.toFixed(1)} mm]`
      : m.kind === "angle"
        ? ` [${m.value.toFixed(1)}°]`
        : m.kind === "concentric" && m.lockRotation
          ? " [锁转]"
          : "";
  if (isLimit(m.kind)) return `${base} · ${travelLabel(m, units)} (${targets})`;
  if (isMechanical(m.kind)) return `${base} [${driveRatio(m)}] (${targets})`;
  return `${base} (${targets})${extra}`;
}

// ---- Assembly FeatureManager Tree -----------------------------------------

export interface AssemblyTreeHandlers {
  select(id: string, kind: string, additive?: boolean): void;
  toggleExpand(key: string): void;
  toggleFixed(compId: string): void;
  toggleSuppress(compId: string): void;
  toggleVisibility(compId: string, currentlyHidden: boolean): void;
  toggleTransparent(compId: string, currentlyTransparent: boolean): void;
  cycleColor(compId: string, nextColor: string): void;
  isolateComponent(compId: string): void;
  openPart(compId: string): void;
  refreshSubassembly(compId: string): void;
  configure(comp: ComponentView): void;
  properties(comp: ComponentView): void;
  removeComponent(compId: string): void;
  renameItem(kind: string, id: string): void;
  editMate(mate: MateView): void;
  driveMate(mate: MateView): void;
  repairMate(mateId: string): void;
  flipMate(mateId: string): void;
  toggleMateSuppress(mateId: string): void;
  deleteMate(mateId: string): void;
  deletePattern(patId: string): void;
  toggleExplode(viewId: string, exploded: boolean): void;
  animateExplode(viewId: string): void;
  openExplodePM(viewId?: string): void;
  deleteExplodedView(viewId: string): void;
  openInsertPM(): void;
}

export function renderAssemblyTree(
  root: HTMLElement,
  title: string,
  asm: AssemblyView,
  opts: {
    units: UnitSystem;
    filter: string;
    selectedKeys: string[];
    expandedKeys: Set<string>;
    displayPaneOpen: boolean;
  },
  handlers: AssemblyTreeHandlers,
) {
  root.replaceChildren();
  const filter = opts.filter.trim().toLowerCase();
  const selSet = new Set(opts.selectedKeys);
  const isSel = (key: string, id: string) => selSet.has(key) || selSet.has(id);

  const addRow = (cfg: {
    depth: number;
    key: string;
    kind: string;
    id: string;
    iconName: string;
    label: string;
    prefix?: string;
    prefixClass?: string;
    badge?: string;
    badgeClass?: string;
    expandable?: boolean;
    expanded?: boolean;
    suppressed?: boolean;
    error?: boolean;
    tooltip?: string;
    comp?: ComponentView;
    onClick?: (additive: boolean) => void;
    onDblClick?: () => void;
    onContext?: (x: number, y: number) => void;
  }) => {
    const row = document.createElement("div");
    row.className = [
      "node",
      isSel(cfg.key, cfg.id) ? "selected" : "",
      cfg.suppressed ? "suppressed" : "",
      cfg.error ? "error" : "",
    ].filter(Boolean).join(" ");
    row.style.setProperty("--depth", String(cfg.depth));
    row.dataset.key = cfg.key;
    row.dataset.kind = cfg.kind;
    row.dataset.id = cfg.id;
    if (cfg.tooltip) row.title = cfg.tooltip;

    if (cfg.expandable) {
      const exp = document.createElement("button");
      exp.type = "button";
      exp.className = "node-exp";
      exp.textContent = cfg.expanded ? "▾" : "▸";
      exp.addEventListener("click", (e) => {
        e.stopPropagation();
        handlers.toggleExpand(cfg.key);
      });
      row.appendChild(exp);
    } else {
      const sp = document.createElement("span");
      sp.className = "node-exp-spacer";
      row.appendChild(sp);
    }

    const ico = document.createElement("span");
    ico.className = "ico";
    ico.innerHTML = icon(cfg.iconName);

    const lbl = document.createElement("span");
    lbl.className = "label";
    if (cfg.prefix) {
      const pre = document.createElement("span");
      pre.className = `asm-prefix ${cfg.prefixClass ?? ""}`;
      pre.textContent = `${cfg.prefix} `;
      lbl.appendChild(pre);
    }
    lbl.appendChild(document.createTextNode(cfg.label));
    row.append(ico, lbl);

    if (cfg.badge) {
      const b = document.createElement("span");
      b.className = `badge ${cfg.badgeClass ?? ""}`;
      b.textContent = cfg.badge;
      row.appendChild(b);
    }

    if (opts.displayPaneOpen && cfg.comp) {
      const comp = cfg.comp;
      const cols = document.createElement("span");
      cols.className = "dp-row-cols";

      const eyeBtn = document.createElement("button");
      eyeBtn.type = "button";
      eyeBtn.className = `dp-cell ${comp.hidden ? "off" : ""}`;
      eyeBtn.title = comp.hidden ? "显示零部件" : "隐藏零部件";
      eyeBtn.innerHTML = icon("eye");
      eyeBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        handlers.toggleVisibility(comp.id, comp.hidden);
      });

      const styleBtn = document.createElement("button");
      styleBtn.type = "button";
      styleBtn.className = "dp-cell";
      styleBtn.title = "显示模式";
      styleBtn.textContent = "▣";

      const colorBtn = document.createElement("button");
      colorBtn.type = "button";
      colorBtn.className = "dp-cell";
      colorBtn.title = "切换实例颜色";
      const swatch = document.createElement("span");
      swatch.className = "dp-swatch";
      swatch.style.backgroundColor = comp.color || "#b7c3cf";
      colorBtn.appendChild(swatch);
      colorBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        const curIdx = COMP_COLOR_SWATCHES.indexOf((comp.color || "").toLowerCase());
        const next = COMP_COLOR_SWATCHES[(curIdx + 1) % COMP_COLOR_SWATCHES.length]!;
        handlers.cycleColor(comp.id, next);
      });

      const transBtn = document.createElement("button");
      transBtn.type = "button";
      transBtn.className = `dp-cell ${comp.transparent ? "active" : ""}`;
      transBtn.title = comp.transparent ? "取消透明" : "设为半透明 (35% 不透明度)";
      transBtn.textContent = comp.transparent ? "◨" : "◧";
      transBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        handlers.toggleTransparent(comp.id, comp.transparent);
      });

      cols.append(eyeBtn, styleBtn, colorBtn, transBtn);
      row.appendChild(cols);
    }

    row.addEventListener("click", (e) => {
      e.stopPropagation();
      const additive = e.ctrlKey || e.metaKey || e.shiftKey;
      if (cfg.onClick) cfg.onClick(additive);
      else handlers.select(cfg.id, cfg.kind, additive);
    });
    if (cfg.onDblClick) {
      row.addEventListener("dblclick", (e) => {
        e.stopPropagation();
        cfg.onDblClick!();
      });
    }
    if (cfg.onContext) {
      row.addEventListener("contextmenu", (e) => {
        e.preventDefault();
        e.stopPropagation();
        cfg.onContext!(e.clientX, e.clientY);
      });
    }
    root.appendChild(row);
  };

  // 1. Root Assembly Node
  const st = assemblyStatusText(asm.solverStatus, asm.totalDof);
  addRow({
    depth: 0,
    key: "assembly",
    kind: "assembly",
    id: "assembly",
    iconName: "assemblyDoc",
    label: `${title || "装配体1"} (默认)`,
    badge: st.text,
    badgeClass: st.cls === "warn" || st.cls === "over" ? "err" : st.cls === "fully" ? "ok" : "",
    onContext(x, y) {
      showContextMenu(
        [
          { id: "insert", label: "插入零部件…", icon: "insertComp" },
          { id: "rename", label: "重命名装配体", icon: "properties", shortcut: "F2" },
        ],
        x,
        y,
        (act) => {
          if (act === "insert") handlers.openInsertPM();
          if (act === "rename") handlers.renameItem("assembly", "assembly");
        },
      );
    },
  });

  // 2. Standard SolidWorks assembly top folders & planes
  if (!filter) {
    addRow({ depth: 1, key: "folder:sensors", kind: "folder", id: "sensors", iconName: "folder", label: "传感器" });
    addRow({ depth: 1, key: "folder:annotations", kind: "folder", id: "annotations", iconName: "folder", label: "注解" });
  }
  for (const p of ["Front", "Top", "Right"]) {
    const label = planeName(p);
    if (filter && !label.toLowerCase().includes(filter)) continue;
    addRow({ depth: 1, key: `plane:${p}`, kind: "plane", id: p, iconName: "plane", label });
  }
  if (!filter) {
    addRow({ depth: 1, key: "origin", kind: "origin", id: "origin", iconName: "origin", label: "原点" });
  }

  // Keep child paths available for inspection without making a leaf a
  // second editable instance in the parent document.
  const children = new Map<string, ComponentView[]>();
  for (const leaf of asm.leaves ?? []) {
    if (!leaf.ownerId) continue;
    if (!children.has(leaf.ownerId)) children.set(leaf.ownerId, []);
    children.get(leaf.ownerId)!.push(leaf);
  }
  const materialInfo = (c: ComponentView) => c.rigid ? "刚性快照" :
    [c.material || "未指定材料", `${Number((c.density || 7850).toPrecision(10))} kg/m³`, c.defaultColor ? "" : c.color, c.description].filter(Boolean).join(" · ");
  const showLeaves = (parent: ComponentView, depth: number) => {
    for (const leaf of children.get(parent.id) ?? []) {
      const name = leaf.name.startsWith(parent.name + " / ") ? leaf.name.slice(parent.name.length + 3) : leaf.name;
      addRow({
        depth, key: `leaf:${leaf.id}`, kind: "assemblyLeaf", id: leaf.id,
        iconName: "logo",
        label: name + (leaf.configurationName ? ` [${leaf.configurationName}]` : ""),
        badge: leaf.hidden ? "隐藏" : leaf.material,
        tooltip: `${leaf.name} · ${leaf.id} · ${materialInfo(leaf)} · ${leaf.volume.toFixed(1)} mm³ · 随子装配整体移动`,
        onClick: (additive) => handlers.select(parent.id, "component", additive),
      });
    }
  };
  // 3. Components (non-pattern top-level components first)
  const topComps = asm.components.filter((c) => !c.patternId);
  for (const comp of topComps) {
    const leaves = children.get(comp.id) ?? [];
    const leafMatch = !!filter && leaves.some(l => [l.name,l.id,l.material,l.description,l.configurationName].some(v => v?.toLowerCase().includes(filter)));
    if (filter && !leafMatch && ![comp.name,comp.partName,comp.material,comp.description,comp.configurationName]
      .some(v => v?.toLowerCase().includes(filter))) continue;
    const key = `component:${comp.id}`;
    const isExp = opts.expandedKeys.has(key) || leafMatch;
    const offline = comp.rigid && !comp.sourceDocId && !comp.sourcePath;
    const prefix = comp.dofPrefix || (comp.fixed ? "(f)" : comp.dofStatus === "under_defined" ? "(-)" : comp.dofStatus === "over_defined" ? "(+)" : comp.dofStatus === "unsatisfied" ? "(!)" : "");
    const prefixClass =
      prefix === "(f)"
        ? "fixed"
        : prefix === "(+)"
          ? "over"
          : prefix === "(!)" || prefix === "(?)"
            ? "err"
            : "under";

    addRow({
      depth: 1,
      key,
      kind: "component",
      id: comp.id,
      iconName: comp.rigid ? "assemblyDoc" : "logo",
      label: comp.name + (comp.configurationName ? "  [" + comp.configurationName + "]" : ""),
      prefix,
      prefixClass,
      badge: comp.configurationError ? (comp.rigid ? "重建失效" : "配置失效") : comp.suppressed ? "压缩" : comp.hidden ? "隐藏" : comp.transparent ? "透明" : comp.rigid ? `刚性 · ${leaves.length}` : "",
      expandable: true,
      expanded: isExp,
      suppressed: comp.suppressed,
      error: !!comp.configurationError || comp.dofStatus === "unsatisfied" || comp.dofStatus === "over_defined",
      tooltip: comp.configurationError || `${comp.name}${comp.configurationName ? ` · ${comp.configurationId ? "指定" : "跟随"} ${comp.configurationName}` : ""} · ${comp.fixed ? "固定" : `剩余 ${comp.remainingDof} 自由度`} · ${materialInfo(comp)} · 体积 ${comp.volume.toFixed(1)} mm³`,
      comp,
      onDblClick() {
        if (!offline) handlers.openPart(comp.id);
      },
      onContext(x, y) {
        const items: ContextMenuItem[] = [
          { id: "fix", label: comp.fixed ? "浮动 (-)" : "固定 (f)", icon: "mateLock" },
          { id: "vis", label: comp.hidden ? "显示零部件" : "隐藏零部件", icon: "eye" },
          { id: "trans", label: comp.transparent ? "恢复不透明" : "更改透明度", icon: "appearance" },
          { id: "suppress", label: comp.suppressed ? "解除压缩" : "压缩", icon: "cancel" },
          { id: "isolate", label: "孤立", icon: "hideShow" },
          { separator: true },
          { id: "openPart", label: comp.rigid ? "打开源装配体" : "打开零件", icon: comp.rigid ? "assemblyDoc" : "logo", disabled: offline, reason: "仅有内嵌快照" },
          comp.rigid ? { id: "refresh", label: "更新子装配", icon: "rebuild",
            disabled: comp.suppressed || offline, reason: comp.suppressed ? "请先解除压缩" : "仅有内嵌快照" } :
          { id: "configure", label: "引用配置…", icon: "properties",
            disabled: comp.suppressed || !(comp.configurationId || comp.configurations?.length),
            reason: comp.suppressed ? "请先解除压缩" : comp.configurationId || comp.configurations?.length ? "" : "在源零件的配置管理器中添加配置" },
          { id: "properties", label: "零部件属性…", icon: "material", disabled: comp.rigid,
            reason: "请在源装配中编辑零件属性后更新快照" },
          { id: "rename", label: "重命名", icon: "properties", shortcut: "F2" },
          { separator: true },
          { id: "delete", label: "删除零部件", icon: "trash", danger: true },
        ];
        showContextMenu(items, x, y, (act) => {
          if (act === "fix") handlers.toggleFixed(comp.id);
          else if (act === "vis") handlers.toggleVisibility(comp.id, comp.hidden);
          else if (act === "trans") handlers.toggleTransparent(comp.id, comp.transparent);
          else if (act === "suppress") handlers.toggleSuppress(comp.id);
          else if (act === "isolate") handlers.isolateComponent(comp.id);
          else if (act === "openPart") handlers.openPart(comp.id);
          else if (act === "refresh") handlers.refreshSubassembly(comp.id);
          else if (act === "configure") handlers.configure(comp);
          else if (act === "properties") handlers.properties(comp);
          else if (act === "rename") handlers.renameItem("component", comp.id);
          else if (act === "delete") handlers.removeComponent(comp.id);
        });
      },
    });

    if (isExp) {
      addRow({
        depth: 2,
        key: `component-meta:${comp.id}`,
        kind: "componentMeta",
        id: comp.id,
        iconName: "material",
        tooltip: materialInfo(comp),
        onDblClick() { if (!comp.rigid) handlers.properties(comp); },
        label: `${comp.rigid ? "刚性快照" : comp.material || "未指定材料"} · ${comp.volume.toFixed(1)} mm³`,
      });
      if (comp.rigid) {
        showLeaves(comp, 2);
        if (offline) continue;
        if (!comp.suppressed) addRow({
          depth: 2, key: `component-refresh:${comp.id}`, kind: "componentAction",
          id: comp.id, iconName: "rebuild", label: "更新子装配",
          tooltip: "重新读取源装配。配合失效时保留原快照，可撤销。",
          onClick: () => handlers.refreshSubassembly(comp.id),
        });
      }
      addRow({
        depth: 2,
        key: `component-open:${comp.id}`,
        kind: "componentAction",
        id: comp.id,
        iconName: "open",
        label: comp.rigid ? "打开源装配体…" : "打开源零件…",
        onClick() {
          handlers.openPart(comp.id);
        },
      });
    }
  }

  // 4. Mates Folder
  const matesKey = "folder:mates";
  const matesExp = opts.expandedKeys.has(matesKey) || asm.mates.length > 0 && !opts.expandedKeys.has("__mates_collapsed__");
  const visibleMates = asm.mates.filter((m) => !filter || mateSummaryText(m, asm.components, opts.units).toLowerCase().includes(filter));
  addRow({
    depth: 1,
    key: matesKey,
    kind: "folder",
    id: "mates",
    iconName: "mate",
    label: `配合 (${asm.mates.length})`,
    expandable: asm.mates.length > 0,
    expanded: matesExp,
  });
  if (matesExp) {
    for (const m of visibleMates) {
      const mKey = `mate:${m.id}`;
      const statusBadge =
        m.suppressed
          ? "压缩"
          : m.status === "dangling" ? "失效"
          : m.status === "unsatisfied"
            ? "!"
            : m.status === "redundant"
              ? "冗余"
              : "";
      addRow({
        depth: 2,
        key: mKey,
        kind: "mate",
        id: m.id,
        iconName: "mate",
        label: mateSummaryText(m, asm.components, opts.units),
        badge: statusBadge,
        badgeClass: m.status === "unsatisfied" || m.status === "dangling" ? "err" : "",
        suppressed: m.suppressed,
        error: m.status === "unsatisfied" || m.status === "dangling",
        tooltip: m.error || (isLimit(m.kind) ? mateSummaryText(m, asm.components, opts.units) : m.drive ? `${driveRatio(m)} · 右键驱动配合` : `${MATE_LABELS[m.kind]?.label ?? m.kind} · ${m.alignment || "auto"}`),
        onDblClick() {
          handlers.editMate(m);
        },
        onContext(x, y) {
          showContextMenu(
            [
              ...(m.drive ? [{ id: "drive", label: "驱动配合…", icon: "rotateComponent" }] : []),
              { id: "edit", label: "编辑配合", icon: "mate" },
              ...(m.status === "dangling" ? [{ id: "repair", label: "自动修复引用", icon: "rebuild" }] : []),
              ...(!isLimit(m.kind) || canFlipLimit(m.kind, [m.refA, m.refB]) ?
                [{ id: "flip", label: isMechanical(m.kind) ? "反转传动方向并重新计数" : isLimit(m.kind) ? "反转限位方向" : "反转配合对齐", icon: "normalTo" }] : []),
              { id: "suppress", label: m.suppressed ? "解除压缩" : "压缩", icon: "cancel" },
              { separator: true },
              { id: "delete", label: "删除配合", icon: "trash", danger: true },
            ],
            x,
            y,
            (act) => {
              if (act === "drive") handlers.driveMate(m);
              else if (act === "edit") handlers.editMate(m);
              else if (act === "repair") handlers.repairMate(m.id);
              else if (act === "flip") handlers.flipMate(m.id);
              else if (act === "suppress") handlers.toggleMateSuppress(m.id);
              else if (act === "delete") handlers.deleteMate(m.id);
            },
          );
        },
      });
    }
  }

  // 5. Component Patterns Folder
  if (asm.patterns.length > 0) {
    const patFolderKey = "folder:patterns";
    const patExp = opts.expandedKeys.has(patFolderKey) || !opts.expandedKeys.has("__pat_collapsed__");
    addRow({
      depth: 1,
      key: patFolderKey,
      kind: "folder",
      id: "patterns",
      iconName: "pattern",
      label: `零部件阵列 (${asm.patterns.length})`,
      expandable: true,
      expanded: patExp,
    });
    if (patExp) {
      for (const p of asm.patterns) {
        const insts = asm.components.filter((c) => c.patternId === p.id);
        addRow({
          depth: 2,
          key: `pattern:${p.id}`,
          kind: "pattern",
          id: p.id,
          iconName: p.kind === "circular" ? "circular" : "pattern",
          label: `${p.name} (${insts.length + p.sourceIds.length} 实例)`,
          expandable: insts.length > 0,
          expanded: opts.expandedKeys.has(`pattern:${p.id}`),
          suppressed: p.suppressed,
          onContext(x, y) {
            showContextMenu(
              [{ id: "delete", label: "删除阵列", icon: "trash", danger: true }],
              x,
              y,
              (act) => {
                if (act === "delete") handlers.deletePattern(p.id);
              },
            );
          },
        });
        if (opts.expandedKeys.has(`pattern:${p.id}`)) {
          for (const inst of insts) {
            const key = `component:${inst.id}`;
            addRow({
              depth: 3, key, kind: "component", id: inst.id,
              iconName: inst.rigid ? "assemblyDoc" : "logo",
              label: inst.name, badge: "阵列",
              expandable: !!inst.rigid, expanded: opts.expandedKeys.has(key),
              tooltip: inst.id + " · 由阵列源驱动",
            });
            if (inst.rigid && opts.expandedKeys.has(key)) showLeaves(inst, 4);
          }
        }
      }
    }
  }

  // 6. Exploded Views Folder
  const expFolderKey = "folder:exploded";
  const expOpen = opts.expandedKeys.has(expFolderKey) || asm.explodedViews.length > 0;
  addRow({
    depth: 1,
    key: expFolderKey,
    kind: "folder",
    id: "exploded",
    iconName: "explode",
    label: `爆炸视图 (${asm.explodedViews.length})`,
    badge: asm.explodeFactor > 0.01 ? `${Math.round(asm.explodeFactor * 100)}%` : "",
    badgeClass: asm.explodeFactor > 0.01 ? "edit" : "",
    expandable: asm.explodedViews.length > 0,
    expanded: expOpen,
    onDblClick() {
      handlers.openExplodePM();
    },
  });
  if (expOpen) {
    for (const ev of asm.explodedViews) {
      const isExploded = asm.activeExplodeId === ev.id && asm.explodeFactor > 0.01;
      addRow({
        depth: 2,
        key: `explode:${ev.id}`,
        kind: "explode",
        id: ev.id,
        iconName: "explode",
        label: `${ev.name} (${ev.steps.length} 步)`,
        badge: isExploded ? "已爆炸" : "已解除",
        badgeClass: isExploded ? "edit" : "",
        onDblClick() {
          handlers.toggleExplode(ev.id, !isExploded);
        },
        onContext(x, y) {
          showContextMenu(
            [
              { id: "toggle", label: isExploded ? "解除爆炸" : "爆炸", icon: "explode" },
              { id: "animate", label: isExploded ? "动画解除爆炸" : "动画爆炸", icon: "rebuild" },
              { id: "edit", label: "编辑爆炸视图…", icon: "properties" },
              { separator: true },
              { id: "delete", label: "删除爆炸视图", icon: "trash", danger: true },
            ],
            x,
            y,
            (act) => {
              if (act === "toggle") handlers.toggleExplode(ev.id, !isExploded);
              else if (act === "animate") handlers.animateExplode(ev.id);
              else if (act === "edit") handlers.openExplodePM(ev.id);
              else if (act === "delete") handlers.deleteExplodedView(ev.id);
            },
          );
        },
      });
    }
  }

  if (asm.components.length === 0 && !filter) {
    const hint = document.createElement("div");
    hint.className = "pm-note";
    hint.style.padding = "8px 12px";
    hint.textContent = "点击命令栏“插入零部件”添加已打开的零件或预设标准件；第一个零部件自动固定 (f)。";
    root.appendChild(hint);
  }
}

// ---- Insert Component PropertyManager -------------------------------------

export interface InsertComponentDraft {
  mode: "openDoc" | "preset";
  sourceDocId: string;
  configurationId?: string;
  presetKind: string;
  pos: Vec3;
  useCustomPos: boolean;
  fixed: boolean;
  keepOpen: boolean;
}

export function renderInsertComponentPM(
  host: HTMLElement,
  openParts: DocTabSummary[],
  draft: InsertComponentDraft,
  units: UnitSystem,
  isFirstComponent: boolean,
  handlers: {
    update(patch: Partial<InsertComponentDraft>): void;
    insert(): void;
    browseFile(): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const source = draft.mode === "openDoc" ? openParts.find(p => p.id === draft.sourceDocId) : undefined;
  const available = source?.configurations;
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("insertComp")} 插入零部件</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ${draft.keepOpen ? "pinned" : ""}" id="pm-pin" title="钉住以连续插入零部件">${icon("pin")}</button>
          <button type="button" class="iconbtn ok" id="pm-ok" title="插入零部件 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button>
        </div>
      </div>
      <div class="pm-note">${isFirstComponent ? "首个插入的零部件将默认在原点固定 (f)。" : "选择零件或装配体，也可以从磁盘或预设件插入。"}</div>
    </div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">已打开的零件和装配体 (${openParts.length})</div>
        <div class="pm-group-body">
          ${openParts.length === 0
            ? `<div class="pm-note">未打开其他零件或装配体。</div>`
            : `<div class="asm-pick-list">${openParts.map((p) => `
                <button type="button" class="asm-pick-item ${draft.mode === "openDoc" && draft.sourceDocId === p.id ? "active" : ""}" data-doc-id="${escapeHTML(p.id)}">
                  ${icon(p.kind === "assembly" ? "assemblyDoc" : "logo")}<span>${escapeHTML(p.title)}${p.kind === "assembly" ? " [刚性装配]" : ""}</span>
                </button>`).join("")}</div>`}
          ${source?.kind === "assembly" ? `<div class="pm-note">子装配以刚性快照插入。源装配修改后，可在树中右键选择“更新子装配”。</div>` : ""}
          ${available?.length ? `<label class="component-config">引用配置<select id="ic-configuration">${configurationOptions(available,draft.configurationId)}</select></label>` : ""}
          <button type="button" class="relbtn" id="ic-browse" style="width:100%;justify-content:center;margin-top:4px">${icon("open")} 浏览 .osd / .osa 文件…</button>
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">快速插入参数化预设件</div>
        <div class="pm-group-body">
          <div class="asm-preset-list">
            ${PRESET_PARTS.map((p) => `
              <button type="button" class="asm-preset-btn ${draft.mode === "preset" && draft.presetKind === p.kind ? "active" : ""}" data-preset="${p.kind}">
                <strong>${escapeHTML(p.name)}</strong>
                <span>${escapeHTML(p.desc)}</span>
              </button>`).join("")}
          </div>
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">放置位置与选项</div>
        <div class="pm-group-body">
          <label class="pm-check"><input type="checkbox" id="ic-custom-pos" ${draft.useCustomPos ? "checked" : ""}/>指定放置坐标</label>
          ${draft.useCustomPos ? `
            <div class="pm-row"><label>X</label><input type="number" id="ic-x" step="5" value="${toUserUnit(draft.pos.x, units)}"/><span class="unit">${u}</span></div>
            <div class="pm-row"><label>Y</label><input type="number" id="ic-y" step="5" value="${toUserUnit(draft.pos.y, units)}"/><span class="unit">${u}</span></div>
            <div class="pm-row"><label>Z</label><input type="number" id="ic-z" step="5" value="${toUserUnit(draft.pos.z, units)}"/><span class="unit">${u}</span></div>
          ` : ""}
          <label class="pm-check"><input type="checkbox" id="ic-fixed" ${draft.fixed ? "checked" : ""}/>插入后固定 (f)</label>
        </div>
      </div>

      <button type="button" class="pm-primary-btn" id="ic-insert-btn">插入所选零部件</button>
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-pin")?.addEventListener("click", () => handlers.update({ keepOpen: !draft.keepOpen }));
  wrap.querySelector("#pm-ok")?.addEventListener("click", handlers.insert);
  wrap.querySelector("#ic-insert-btn")?.addEventListener("click", handlers.insert);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
  wrap.querySelector("#ic-browse")?.addEventListener("click", handlers.browseFile);
  wrap.querySelector<HTMLSelectElement>("#ic-configuration")?.addEventListener("change", e => {
    handlers.update({ configurationId: (e.target as HTMLSelectElement).value });
  });

  wrap.querySelectorAll<HTMLButtonElement>("[data-doc-id]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ mode: "openDoc", sourceDocId: b.dataset.docId! }));
    b.addEventListener("dblclick", () => {
      handlers.update({ mode: "openDoc", sourceDocId: b.dataset.docId! });
      handlers.insert();
    });
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-preset]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ mode: "preset", presetKind: b.dataset.preset! }));
    b.addEventListener("dblclick", () => {
      handlers.update({ mode: "preset", presetKind: b.dataset.preset! });
      handlers.insert();
    });
  });

  wrap.querySelector<HTMLInputElement>("#ic-custom-pos")?.addEventListener("change", (e) => {
    handlers.update({ useCustomPos: (e.target as HTMLInputElement).checked });
  });
  wrap.querySelector<HTMLInputElement>("#ic-fixed")?.addEventListener("change", (e) => {
    handlers.update({ fixed: (e.target as HTMLInputElement).checked });
  });

  const bindCoord = (sel: string, axis: "x" | "y" | "z") => {
    wrap.querySelector<HTMLInputElement>(sel)?.addEventListener("change", (e) => {
      const mm = fromUserUnit(Number((e.target as HTMLInputElement).value) || 0, units);
      handlers.update({ pos: { ...draft.pos, [axis]: mm } });
    });
  };
  bindCoord("#ic-x", "x");
  bindCoord("#ic-y", "y");
  bindCoord("#ic-z", "z");
}

// ---- Mate PropertyManager -------------------------------------------------

export interface MateDraft {
  min?: number;
  max?: number;
  limit?: LimitReading;
  docId?: string;
  revision?: number;
  replaceIndex?: number;
  editId?: string;
  refs: { ref: MateRef; label: string }[];
  kind: string;
  availableKinds: string[];
  alignment: "aligned" | "antiAligned";
  value: number;
  flip: boolean;
  lockRotation: boolean;
  previewError?: string;
}

export function renderMatePM(
  host: HTMLElement,
  draft: MateDraft,
  units: UnitSystem,
  handlers: {
    update(patch: Partial<MateDraft>): void;
    removeRef(index: number): void;
    clearRefs(): void;
    commitAndContinue(): void;
    commitAndClose(): void;
    cancel(): void;
  },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const stdKinds = ["coincident", "parallel", "perpendicular", "tangent", "concentric", "lock", "distance", "angle"];
  const advKinds = ["limitDistance", "limitAngle", "symmetric", "width"];
  const limited = isLimit(draft.kind);
  const mechanical = isMechanical(draft.kind);
  const availSet = new Set(draft.availableKinds.length ? draft.availableKinds : stdKinds);
  const ready =
    draft.kind === "symmetric"
      ? draft.refs.length >= 3
      : draft.kind === "width"
        ? draft.refs.length >= 3
        : draft.refs.length >= 2;

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("mate")} ${draft.editId ? "编辑配合" : "配合"}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="确定并关闭 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
      <div class="pm-note">在 3D 视口依次点击不同零部件的面、边、轴或顶点。按 <strong>Tab</strong> 翻转${mechanical ? "传动" : limited ? "测量" : "对齐"}方向。</div>
    </div>
    <div class="pm-body">
      <div class="pm-selbox ${draft.refs.length < 2 ? "active" : "populated"}">
        <div class="pm-selbox-hd">
          <span>配合选择 (${draft.refs.length})</span>
          ${draft.refs.length > 0 ? `<button type="button" class="pm-selbox-clear" id="mate-clear-refs">清除</button>` : ""}
        </div>
        <div class="pm-chips" id="mate-ref-list">
          ${draft.refs.length === 0
            ? `<span class="pm-note">等待拾取几何实体…</span>`
            : draft.refs.map((r, i) => `
                <span class="pm-chip">
                  <span>${"ABCD"[i] ?? i + 1}. ${escapeHTML(r.label)}</span>
                  <button type="button" class="pm-chip-x" data-rem="${i}" title="${draft.editId ? "重新选择此参考" : "移除"}">${draft.editId ? "↻" : "×"}</button>
                </span>`).join("")}
        </div>
      </div>

      ${draft.replaceIndex !== undefined ? `<div class="pm-msg-box">请在视口中重新选择参考 ${"ABCD"[draft.replaceIndex]}，其余参考将保留。</div>` : ""}
      ${ready && !draft.editId ? `
        <div class="mate-subconfirm">
          <button type="button" class="pm-primary-btn" id="mate-add-next">✓ 添加配合并继续</button>
        </div>
      ` : ""}

      <div class="pm-group">
        <div class="pm-group-hd">标准配合</div>
        <div class="pm-group-body">
          <div class="mate-kind-grid">
            ${stdKinds.map((k) => {
              const meta = MATE_LABELS[k]!;
              const enabled = draft.refs.length < 2 || availSet.has(k);
              return `<button type="button" class="mate-kind-btn ${draft.kind === k ? "active" : ""}" data-kind="${k}" ${enabled ? "" : "disabled"} title="${escapeHTML(meta.hint ?? meta.label)}">
                <span class="mate-glyph">${meta.glyph}</span>
                <span>${meta.label}</span>
              </button>`;
            }).join("")}
          </div>

          ${draft.kind === "distance" ? `
            <div class="pm-row" style="margin-top:6px">
              <label>距离</label>
              <input type="number" id="mate-val" step="1" value="${toUserUnit(draft.value, units)}"/>
              <span class="unit">${u}</span>
              <button type="button" class="pm-flip ${draft.flip ? "on" : ""}" id="mate-flip" title="反转尺寸">⇄</button>
            </div>` : ""}

          ${draft.kind === "angle" ? `
            <div class="pm-row" style="margin-top:6px">
              <label>角度</label>
              <input type="number" id="mate-val" step="5" min="0" max="180" value="${Number(draft.value.toFixed(2))}"/>
              <span class="unit">°</span>
              <button type="button" class="pm-flip ${draft.flip ? "on" : ""}" id="mate-flip" title="反转角度">⇄</button>
            </div>` : ""}

          ${draft.kind === "concentric" ? `
            <label class="pm-check" style="margin-top:6px"><input type="checkbox" id="mate-lockrot" ${draft.lockRotation ? "checked" : ""}/>锁定旋转</label>
          ` : ""}

          <div class="pm-row" style="margin-top:6px;${mechanical || draft.kind === "limitAngle" ? "display:none" : ""}">
            <label>配合对齐</label>
            <div class="pm-seg">
              <button type="button" data-align="aligned" class="${draft.alignment === "aligned" ? "on" : ""}" title="法向/轴向同向">同向对齐</button>
              <button type="button" data-align="antiAligned" class="${draft.alignment === "antiAligned" ? "on" : ""}" title="法向/轴向反向">反向对齐</button>
            </div>
          </div>
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">机械配合</div>
        <div class="pm-group-body">
          <div class="mate-kind-grid">
            ${["gear","rack","screw"].map(k => {
              const meta = MATE_LABELS[k]!;
              return `<button type="button" class="mate-kind-btn ${draft.kind===k ? "active" : ""}" data-kind="${k}" title="${meta.hint}">
                <span class="mate-glyph">${meta.glyph}</span><span>${meta.label}</span></button>`;
            }).join("")}
          </div>
          ${mechanical ? `
            <div class="pm-row drive-ratio"><label for="mate-val">${draft.kind==="gear" ? "齿数比 A/B" : "每转行程"}</label>
              <input type="number" id="mate-val" step="any" value="${draft.kind==="gear" ? draft.value : Number((draft.value/fromUserUnit(1,units)).toPrecision(10))}"/>
              ${draft.kind==="gear" ? "" : `<span class="unit">${u}</span>`}
            </div>
            <label class="pm-check"><input type="checkbox" id="mate-reverse" ${draft.flip ? "checked":""}/>反转传动方向</label>
            <div class="pm-note">${MATE_LABELS[draft.kind]!.hint}。轴向需保持不变。确定后可右键配合进行驱动。${draft.editId ? "修改后按当前姿态重新计数。" : ""}</div>` : ""}
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">高级配合</div>
        <div class="pm-group-body">
          <div class="mate-kind-grid">
            ${advKinds.map((k) => {
              const meta = MATE_LABELS[k]!;
              return `<button type="button" class="mate-kind-btn ${draft.kind === k ? "active" : ""}" data-kind="${k}" ${isLimit(k) && ready && !availSet.has(k) ? "disabled" : ""} title="${escapeHTML(meta.hint ?? meta.label)}">
                <span class="mate-glyph">${meta.glyph}</span>
                <span>${meta.label}</span>
              </button>`;
            }).join("")}
          </div>
          ${limitFields(draft, units)}
          ${draft.kind === "symmetric" ? `<div class="pm-note" style="margin-top:4px">依次选择 2 个对称实体 + 第 3 个对称平面。</div>` : ""}
          ${draft.kind === "width" ? `<div class="pm-note" style="margin-top:4px">依次选择凹槽 2 个边界平面 + 凸耳 1~2 个面。</div>` : ""}
        </div>
      </div>

      <div id="pm-error" class="pm-error" ${draft.previewError ? "" : "hidden"}>${escapeHTML(draft.previewError ?? "")}</div>
    </div>`;

  host.appendChild(wrap);
  if (limited) {
    bindLimitFields(wrap, draft, units, handlers.update);
    wrap.querySelector(".mate-limits")?.scrollIntoView({ block: "nearest" });
  }
  if (mechanical) wrap.querySelector(".drive-ratio")?.scrollIntoView({ block: "nearest" });
  wrap.querySelector("#pm-ok")?.addEventListener("click", handlers.commitAndClose);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.cancel);
  wrap.querySelector("#mate-add-next")?.addEventListener("click", handlers.commitAndContinue);
  wrap.querySelector("#mate-clear-refs")?.addEventListener("click", handlers.clearRefs);

  wrap.querySelectorAll<HTMLButtonElement>("[data-rem]").forEach((b) => {
    b.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.removeRef(Number(b.dataset.rem));
    });
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-kind]").forEach((b) => {
    b.addEventListener("click", () => {
      const nextKind = b.dataset.kind!;
      const nextVal =
        nextKind === "distance" && draft.value === 0
          ? 10
          : nextKind === "angle" && draft.value === 0
            ? 45
            : draft.value;
      if (nextKind === draft.kind) return;
      if (isLimit(nextKind)) {
        handlers.update({ kind: nextKind, ...limitDefaults(nextKind), limit: undefined,
          flip: false, lockRotation: false, refs: draft.refs.slice(0, 2) });
      } else if (isMechanical(nextKind)) {
        handlers.update({ kind: nextKind, value: nextKind === "gear" ? 1 : nextKind === "screw" ? 2 : 20,
          flip:false, lockRotation:false, refs:draft.refs.slice(0,2) });
      } else handlers.update({ kind: nextKind, value: nextVal, flip: false });
    });
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-align]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ alignment: b.dataset.align as "aligned" | "antiAligned" }));
  });
  wrap.querySelector<HTMLInputElement>("#mate-val")?.addEventListener("change", (e) => {
    const raw = Number((e.target as HTMLInputElement).value);
    if (!Number.isFinite(raw)) return;
    const val = draft.kind === "angle" || draft.kind === "gear" ? raw : fromUserUnit(raw, units);
    handlers.update({ value: val });
  });
  wrap.querySelector<HTMLInputElement>("#mate-reverse")?.addEventListener("change", e =>
    handlers.update({flip:(e.target as HTMLInputElement).checked}));
  wrap.querySelector("#mate-flip")?.addEventListener("click", () => handlers.update({ flip: !draft.flip }));
  wrap.querySelector<HTMLInputElement>("#mate-lockrot")?.addEventListener("change", (e) => {
    handlers.update({ lockRotation: (e.target as HTMLInputElement).checked });
  });
}

// ---- Quick Mates Floating Toolbar (Ctrl+Click 2 Entities) -----------------

let activeQuickMateEl: HTMLElement | null = null;

export function hideQuickMatesBar() {
  if (activeQuickMateEl) {
    activeQuickMateEl.remove();
    activeQuickMateEl = null;
  }
}

export function showQuickMatesBar(opts: {
  x: number;
  y: number;
  refA: MateRef;
  refB: MateRef;
  inference: MateInferenceView;
  units: UnitSystem;
  onPreview(input: MateInput): void;
  onCommit(input: MateInput): void;
  onOpenFullPM(kind: string, alignment: "aligned" | "antiAligned", value: number, flip: boolean, lockRotation: boolean): void;
  onCancel(): void;
}) {
  hideQuickMatesBar();
  hideAllPopups();

  let selectedKind = opts.inference.defaultKind || opts.inference.availableKinds[0] || "coincident";
  let alignment: "aligned" | "antiAligned" = selectedKind === "coincident" ? "antiAligned" : "aligned";
  let value = selectedKind === "angle" ? 45 : 10;
  let flip = false;
  let lockRotation = false;

  const bar = document.createElement("div");
  bar.className = "quick-mate-bar sw-popover";
  activeQuickMateEl = bar;

  const buildInput = (): MateInput => ({
    kind: selectedKind,
    refA: opts.refA,
    refB: opts.refB,
    alignment,
    value: selectedKind === "distance" || selectedKind === "angle" ? value : 0,
    flip,
    lockRotation: selectedKind === "concentric" ? lockRotation : false,
  });

  const renderBar = () => {
    const kinds = opts.inference.availableKinds.length
      ? opts.inference.availableKinds
      : ["coincident", "parallel", "perpendicular", "distance", "angle", "lock"];
    const needsVal = selectedKind === "distance" || selectedKind === "angle";
    const u = selectedKind === "angle" ? "°" : unitLabel(opts.units);
    const displayVal = selectedKind === "angle" ? value : toUserUnit(value, opts.units);

    bar.innerHTML = `
      <div class="qm-row">
        ${kinds.map((k) => {
          const meta = MATE_LABELS[k] ?? { label: k, glyph: "◇" };
          return `<button type="button" class="qm-btn ${k === selectedKind ? "active" : ""}" data-qm="${k}" title="${escapeHTML(meta.label)}">
            <span class="qm-glyph">${meta.glyph}</span><span>${meta.label}</span>
          </button>`;
        }).join("")}
        <span class="qm-sep"></span>
        ${needsVal ? `
          <input type="number" class="qm-input" id="qm-val" step="${selectedKind === "angle" ? "5" : "1"}" value="${displayVal}"/>
          <span class="qm-unit">${u}</span>
          <button type="button" class="qm-btn ${flip ? "active" : ""}" id="qm-flip" title="反转尺寸">⇄</button>
        ` : ""}
        ${selectedKind === "concentric" ? `
          <label class="qm-check" title="锁定旋转"><input type="checkbox" id="qm-lockrot" ${lockRotation ? "checked" : ""}/>锁转</label>
        ` : ""}
        <button type="button" class="qm-btn" id="qm-align" title="切换对齐方向 (${alignment === "aligned" ? "同向" : "反向"})">⇅</button>
        <button type="button" class="qm-btn ok" id="qm-ok" title="添加配合 (Enter)">✓</button>
        <button type="button" class="qm-btn" id="qm-full" title="打开完整配合属性管理器">${icon("mate")}</button>
        <button type="button" class="qm-btn cancel" id="qm-cancel" title="取消 (Esc)">✕</button>
      </div>`;

    bar.querySelectorAll<HTMLButtonElement>("[data-qm]").forEach((b) => {
      b.addEventListener("click", (e) => {
        e.stopPropagation();
        selectedKind = b.dataset.qm!;
        if (isLimit(selectedKind)) {
          hideQuickMatesBar();
          opts.onOpenFullPM(selectedKind, alignment, 0, false, false);
          return;
        }
        if (selectedKind === "angle" && value === 10) value = 45;
        renderBar();
        opts.onPreview(buildInput());
      });
    });

    const valInput = bar.querySelector<HTMLInputElement>("#qm-val");
    if (valInput) {
      valInput.addEventListener("input", () => {
        const raw = Number(valInput.value);
        if (Number.isFinite(raw)) {
          value = selectedKind === "angle" ? raw : fromUserUnit(raw, opts.units);
          opts.onPreview(buildInput());
        }
      });
      valInput.addEventListener("keydown", (e) => {
        e.stopPropagation();
        if (e.key === "Enter") {
          hideQuickMatesBar();
          opts.onCommit(buildInput());
        } else if (e.key === "Escape") {
          hideQuickMatesBar();
          opts.onCancel();
        }
      });
    }

    bar.querySelector("#qm-flip")?.addEventListener("click", (e) => {
      e.stopPropagation();
      flip = !flip;
      renderBar();
      opts.onPreview(buildInput());
    });
    bar.querySelector<HTMLInputElement>("#qm-lockrot")?.addEventListener("change", (e) => {
      lockRotation = (e.target as HTMLInputElement).checked;
      opts.onPreview(buildInput());
    });
    bar.querySelector("#qm-align")?.addEventListener("click", (e) => {
      e.stopPropagation();
      alignment = alignment === "aligned" ? "antiAligned" : "aligned";
      renderBar();
      opts.onPreview(buildInput());
    });
    bar.querySelector("#qm-ok")?.addEventListener("click", (e) => {
      e.stopPropagation();
      hideQuickMatesBar();
      opts.onCommit(buildInput());
    });
    bar.querySelector("#qm-full")?.addEventListener("click", (e) => {
      e.stopPropagation();
      hideQuickMatesBar();
      opts.onOpenFullPM(selectedKind, alignment, value, flip, lockRotation);
    });
    bar.querySelector("#qm-cancel")?.addEventListener("click", (e) => {
      e.stopPropagation();
      hideQuickMatesBar();
      opts.onCancel();
    });
  };

  renderBar();
  document.body.appendChild(bar);
  const r = bar.getBoundingClientRect();
  const left = Math.max(8, Math.min(window.innerWidth - r.width - 8, opts.x + 12));
  const top = Math.max(8, Math.min(window.innerHeight - r.height - 8, opts.y - 46));
  bar.style.left = `${left}px`;
  bar.style.top = `${top}px`;
  opts.onPreview(buildInput());
}

// ---- Move / Rotate Component PropertyManager ------------------------------

export interface MoveRotateDraft {
  compId: string;
  freeDrag: boolean;
  dx: number;
  dy: number;
  dz: number;
  rx: number;
  ry: number;
  rz: number;
}

export function renderMoveRotateComponentPM(
  host: HTMLElement,
  comps: ComponentView[],
  mates: MateView[],
  draft: MoveRotateDraft,
  units: UnitSystem,
  handlers: {
    update(patch: Partial<MoveRotateDraft>): void;
    position(id: string, target: number, preview: boolean): Promise<void>;
    applyMove(): void;
    applyRotate(): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const editableComps = comps.filter((c) => !c.patternId && !c.suppressed);
  const activeComp = editableComps.find((c) => c.id === draft.compId) ?? editableComps[0];
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("moveComp")} 移动 / 旋转零部件</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="完成">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭">✕</button>
        </div>
      </div>
      <div class="pm-note">自由拖动开启时，可在 3D 视口直接拖动未固定 (-) 零部件沿约束自由度运动。</div>
    </div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">目标零部件</div>
        <div class="pm-group-body">
          <div class="pm-row">
            <label>零部件</label>
            <select id="mr-comp">
              ${editableComps.map((c) => `<option value="${escapeHTML(c.id)}" ${c.id === activeComp?.id ? "selected" : ""}>${escapeHTML(`${c.dofPrefix ? `${c.dofPrefix} ` : ""}${c.name}`)}</option>`).join("")}
            </select>
          </div>
          <label class="pm-check"><input type="checkbox" id="mr-drag" ${draft.freeDrag ? "checked" : ""}/>启用视口约束下自由拖动</label>
          ${activeComp?.fixed ? `<div class="pm-note" style="color:var(--warn)">所选零部件已固定 (f)，请先设为浮动再移动。</div>` : ""}
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">增量平移 (Delta XYZ)</div>
        <div class="pm-group-body">
          <div class="pm-row"><label>ΔX</label><input type="number" id="mr-dx" step="5" value="${toUserUnit(draft.dx, units)}"/><span class="unit">${u}</span></div>
          <div class="pm-row"><label>ΔY</label><input type="number" id="mr-dy" step="5" value="${toUserUnit(draft.dy, units)}"/><span class="unit">${u}</span></div>
          <div class="pm-row"><label>ΔZ</label><input type="number" id="mr-dz" step="5" value="${toUserUnit(draft.dz, units)}"/><span class="unit">${u}</span></div>
          <button type="button" class="relbtn" id="mr-apply-move" style="width:100%;justify-content:center;margin-top:4px">应用平移</button>
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">增量旋转 (Delta RxRyRz)</div>
        <div class="pm-group-body">
          <div class="pm-row"><label>ΔRx</label><input type="number" id="mr-rx" step="15" value="${draft.rx}"/><span class="unit">°</span></div>
          <div class="pm-row"><label>ΔRy</label><input type="number" id="mr-ry" step="15" value="${draft.ry}"/><span class="unit">°</span></div>
          <div class="pm-row"><label>ΔRz</label><input type="number" id="mr-rz" step="15" value="${draft.rz}"/><span class="unit">°</span></div>
          <button type="button" class="relbtn" id="mr-apply-rot" style="width:100%;justify-content:center;margin-top:4px">应用旋转</button>
        </div>
      </div>
    </div>`;

  host.appendChild(wrap);
  if (activeComp && !activeComp.fixed) mountMoveLimits(wrap, mates, activeComp.id, units, handlers.position);
  wrap.querySelector("#pm-ok")?.addEventListener("click", handlers.close);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
  wrap.querySelector<HTMLSelectElement>("#mr-comp")?.addEventListener("change", (e) => {
    handlers.update({ compId: (e.target as HTMLSelectElement).value });
  });
  wrap.querySelector<HTMLInputElement>("#mr-drag")?.addEventListener("change", (e) => {
    handlers.update({ freeDrag: (e.target as HTMLInputElement).checked });
  });
  const bindNum = (sel: string, key: keyof MoveRotateDraft, isDist: boolean) => {
    wrap.querySelector<HTMLInputElement>(sel)?.addEventListener("change", (e) => {
      const v = Number((e.target as HTMLInputElement).value) || 0;
      handlers.update({ [key]: isDist ? fromUserUnit(v, units) : v } as Partial<MoveRotateDraft>);
    });
  };
  bindNum("#mr-dx", "dx", true);
  bindNum("#mr-dy", "dy", true);
  bindNum("#mr-dz", "dz", true);
  bindNum("#mr-rx", "rx", false);
  bindNum("#mr-ry", "ry", false);
  bindNum("#mr-rz", "rz", false);
  wrap.querySelector("#mr-apply-move")?.addEventListener("click", handlers.applyMove);
  wrap.querySelector("#mr-apply-rot")?.addEventListener("click", handlers.applyRotate);
}

// ---- Exploded View PropertyManager ----------------------------------------

export interface ExplodeDraft {
  viewId: string;
  selectedCompIds: string[];
  axis: "+X" | "-X" | "+Y" | "-Y" | "+Z" | "-Z";
  distance: number;
  animating: boolean;
}

export function axisCodeToVec(axis: ExplodeDraft["axis"]): Vec3 {
  if (axis === "+X") return { x: 1, y: 0, z: 0 };
  if (axis === "-X") return { x: -1, y: 0, z: 0 };
  if (axis === "+Y") return { x: 0, y: 1, z: 0 };
  if (axis === "-Y") return { x: 0, y: -1, z: 0 };
  if (axis === "-Z") return { x: 0, y: 0, z: -1 };
  return { x: 0, y: 0, z: 1 };
}

export function renderExplodedViewPM(
  host: HTMLElement,
  asm: AssemblyView,
  draft: ExplodeDraft,
  units: UnitSystem,
  handlers: {
    update(patch: Partial<ExplodeDraft>): void;
    createView(): void;
    selectView(viewId: string): void;
    addStep(): void;
    deleteStep(viewId: string, stepId: string): void;
    setFactor(factor: number): void;
    toggleAnimate(): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const views = asm.explodedViews;
  const activeView = views.find((v) => v.id === (draft.viewId || asm.activeExplodeId)) ?? views[0] ?? null;
  const pct = Math.round((asm.explodeFactor ?? 0) * 100);
  const topComps = asm.components.filter((c) => !c.patternId && !c.suppressed);

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("explode")} 爆炸视图</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="完成">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭">✕</button>
        </div>
      </div>
      <div class="pm-note">选择零部件后，可拖动 3D 三重轴箭头或输入距离添加爆炸步骤。</div>
    </div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">爆炸控制与动画</div>
        <div class="pm-group-body">
          <div class="pm-row">
            <label>爆炸视图</label>
            <select id="exp-view">
              ${views.length === 0 ? `<option value="">（尚无爆炸视图）</option>` : views.map((v) => `<option value="${escapeHTML(v.id)}" ${v.id === activeView?.id ? "selected" : ""}>${escapeHTML(v.name)}</option>`).join("")}
            </select>
            <button type="button" class="relbtn" id="exp-new" title="新建爆炸视图">+ 新建</button>
          </div>
          <div class="explode-slider-row">
            <label>爆炸系数</label>
            <input type="range" id="exp-slider" min="0" max="100" step="1" value="${pct}" ${activeView ? "" : "disabled"}/>
            <span class="tabular" id="exp-pct">${pct}%</span>
          </div>
          <div class="pm-seg" style="margin-top:4px">
            <button type="button" id="exp-collapse" ${activeView ? "" : "disabled"}>解除爆炸</button>
            <button type="button" id="exp-full" ${activeView ? "" : "disabled"}>完全爆炸</button>
            <button type="button" id="exp-anim" class="${draft.animating ? "on" : ""}" ${activeView ? "" : "disabled"}>${draft.animating ? "⏹ 停止" : "▶ 动画爆炸"}</button>
          </div>
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">爆炸步骤 (${activeView?.steps.length ?? 0})</div>
        <div class="pm-group-body">
          ${!activeView || activeView.steps.length === 0
            ? `<div class="pm-note">尚无爆炸步骤，请在下方选择零部件并添加。</div>`
            : `<div class="asm-step-list">${activeView.steps.map((s) => `
                <div class="asm-step-row">
                  <span><strong>${escapeHTML(s.name)}</strong> · ${s.componentIds.length} 件 · ${toUserUnit(s.distance, units)} ${u}</span>
                  <button type="button" class="pm-selbox-clear" data-del-step="${escapeHTML(s.id)}" title="删除步骤">✕</button>
                </div>`).join("")}</div>`}
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">设定新爆炸步骤</div>
        <div class="pm-group-body">
          <div class="asm-check-list">
            ${topComps.map((c) => `
              <label class="pm-check">
                <input type="checkbox" data-exp-comp="${escapeHTML(c.id)}" ${draft.selectedCompIds.includes(c.id) ? "checked" : ""}/>
                <span>${escapeHTML(c.name)}</span>
              </label>`).join("")}
          </div>
          <div class="pm-row" style="margin-top:6px">
            <label>方向轴</label>
            <div class="pm-seg">
              ${(["+X", "-X", "+Y", "-Y", "+Z", "-Z"] as const).map((ax) => `<button type="button" data-ax="${ax}" class="${draft.axis === ax ? "on" : ""}">${ax}</button>`).join("")}
            </div>
          </div>
          <div class="pm-row" style="margin-top:6px">
            <label>爆炸距离</label>
            <input type="number" id="exp-dist" step="5" min="1" value="${toUserUnit(draft.distance, units)}"/>
            <span class="unit">${u}</span>
          </div>
          <button type="button" class="pm-primary-btn" id="exp-add-step" style="margin-top:6px" ${draft.selectedCompIds.length === 0 ? "disabled" : ""}>添加爆炸步骤</button>
        </div>
      </div>
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")?.addEventListener("click", handlers.close);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
  wrap.querySelector("#exp-new")?.addEventListener("click", handlers.createView);
  wrap.querySelector<HTMLSelectElement>("#exp-view")?.addEventListener("change", (e) => {
    const vid = (e.target as HTMLSelectElement).value;
    if (vid) handlers.selectView(vid);
  });

  const slider = wrap.querySelector<HTMLInputElement>("#exp-slider");
  const pctEl = wrap.querySelector<HTMLElement>("#exp-pct");
  slider?.addEventListener("input", () => {
    const v = Number(slider.value);
    if (pctEl) pctEl.textContent = `${v}%`;
    handlers.setFactor(v / 100);
  });
  wrap.querySelector("#exp-collapse")?.addEventListener("click", () => handlers.setFactor(0));
  wrap.querySelector("#exp-full")?.addEventListener("click", () => handlers.setFactor(1));
  wrap.querySelector("#exp-anim")?.addEventListener("click", handlers.toggleAnimate);

  wrap.querySelectorAll<HTMLButtonElement>("[data-del-step]").forEach((b) => {
    b.addEventListener("click", () => {
      if (activeView) handlers.deleteStep(activeView.id, b.dataset.delStep!);
    });
  });

  wrap.querySelectorAll<HTMLInputElement>("[data-exp-comp]").forEach((cb) => {
    cb.addEventListener("change", () => {
      const id = cb.dataset.expComp!;
      const next = cb.checked
        ? Array.from(new Set([...draft.selectedCompIds, id]))
        : draft.selectedCompIds.filter((x) => x !== id);
      handlers.update({ selectedCompIds: next });
    });
  });

  wrap.querySelectorAll<HTMLButtonElement>("[data-ax]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ axis: b.dataset.ax as ExplodeDraft["axis"] }));
  });

  wrap.querySelector<HTMLInputElement>("#exp-dist")?.addEventListener("change", (e) => {
    const mm = fromUserUnit(Number((e.target as HTMLInputElement).value) || 0, units);
    handlers.update({ distance: Math.max(1, mm) });
  });

  wrap.querySelector("#exp-add-step")?.addEventListener("click", handlers.addStep);
}

// ---- Component Pattern PropertyManager (Linear / Circular) ----------------

export interface ComponentPatternDraft {
  kind: "linear" | "circular";
  sourceIds: string[];
  dir1Axis: "X" | "Y" | "Z";
  spacing1: number;
  count1: number;
  useDir2: boolean;
  dir2Axis: "X" | "Y" | "Z";
  spacing2: number;
  count2: number;
  axis: "X" | "Y" | "Z";
  axisOrigin: Vec3;
  angleDeg: number;
  equalSpacing: boolean;
}

export function patternDraftToInput(d: ComponentPatternDraft): ComponentPattern {
  const axisVec = (ax: "X" | "Y" | "Z"): Vec3 =>
    ax === "X" ? { x: 1, y: 0, z: 0 } : ax === "Y" ? { x: 0, y: 1, z: 0 } : { x: 0, y: 0, z: 1 };
  if (d.kind === "circular") {
    return {
      id: "",
      name: "",
      kind: "circular",
      sourceIds: d.sourceIds,
      count1: Math.max(2, Math.round(d.count1)),
      axisOrigin: d.axisOrigin,
      axisDir: axisVec(d.axis),
      angleDeg: d.equalSpacing ? 360 : d.angleDeg,
      equalSpacing: d.equalSpacing,
    };
  }
  return {
    id: "",
    name: "",
    kind: "linear",
    sourceIds: d.sourceIds,
    dir1: axisVec(d.dir1Axis),
    spacing1: d.spacing1,
    count1: Math.max(2, Math.round(d.count1)),
    dir2: d.useDir2 ? axisVec(d.dir2Axis) : undefined,
    spacing2: d.useDir2 ? d.spacing2 : 0,
    count2: d.useDir2 ? Math.max(1, Math.round(d.count2)) : 1,
  };
}

export function renderComponentPatternPM(
  host: HTMLElement,
  comps: ComponentView[],
  draft: ComponentPatternDraft,
  units: UnitSystem,
  handlers: {
    update(patch: Partial<ComponentPatternDraft>): void;
    commit(): void;
    cancel(): void;
  },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const topComps = comps.filter((c) => !c.patternId && !c.suppressed);
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon(draft.kind === "circular" ? "circular" : "pattern")} ${draft.kind === "circular" ? "圆周零部件阵列" : "线性零部件阵列"}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="创建阵列 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-seg">
        <button type="button" data-pk="linear" class="${draft.kind === "linear" ? "on" : ""}">线性阵列</button>
        <button type="button" data-pk="circular" class="${draft.kind === "circular" ? "on" : ""}">圆周阵列</button>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">要阵列的零部件 (${draft.sourceIds.length})</div>
        <div class="pm-group-body">
          <div class="asm-check-list">
            ${topComps.map((c) => `
              <label class="pm-check">
                <input type="checkbox" data-pat-src="${escapeHTML(c.id)}" ${draft.sourceIds.includes(c.id) ? "checked" : ""}/>
                <span>${escapeHTML(c.name)}</span>
              </label>`).join("")}
          </div>
        </div>
      </div>

      ${draft.kind === "linear" ? `
        <div class="pm-group">
          <div class="pm-group-hd">方向 1</div>
          <div class="pm-group-body">
            <div class="pm-row"><label>方向轴</label>
              <div class="pm-seg">
                ${(["X", "Y", "Z"] as const).map((ax) => `<button type="button" data-d1="${ax}" class="${draft.dir1Axis === ax ? "on" : ""}">${ax}</button>`).join("")}
              </div>
            </div>
            <div class="pm-row"><label>间距</label><input type="number" id="pat-s1" step="5" value="${toUserUnit(draft.spacing1, units)}"/><span class="unit">${u}</span></div>
            <div class="pm-row"><label>实例数</label><input type="number" id="pat-c1" min="2" max="50" step="1" value="${draft.count1}"/></div>
          </div>
        </div>
        <div class="pm-group">
          <div class="pm-group-hd">方向 2</div>
          <div class="pm-group-body">
            <label class="pm-check"><input type="checkbox" id="pat-use-d2" ${draft.useDir2 ? "checked" : ""}/>启用第二方向</label>
            ${draft.useDir2 ? `
              <div class="pm-row"><label>方向轴</label>
                <div class="pm-seg">
                  ${(["X", "Y", "Z"] as const).map((ax) => `<button type="button" data-d2="${ax}" class="${draft.dir2Axis === ax ? "on" : ""}">${ax}</button>`).join("")}
                </div>
              </div>
              <div class="pm-row"><label>间距</label><input type="number" id="pat-s2" step="5" value="${toUserUnit(draft.spacing2, units)}"/><span class="unit">${u}</span></div>
              <div class="pm-row"><label>实例数</label><input type="number" id="pat-c2" min="2" max="50" step="1" value="${draft.count2}"/></div>
            ` : ""}
          </div>
        </div>
      ` : `
        <div class="pm-group">
          <div class="pm-group-hd">圆周阵列参数</div>
          <div class="pm-group-body">
            <div class="pm-row"><label>阵列轴</label>
              <div class="pm-seg">
                ${(["X", "Y", "Z"] as const).map((ax) => `<button type="button" data-cax="${ax}" class="${draft.axis === ax ? "on" : ""}">${ax}</button>`).join("")}
              </div>
            </div>
            <label class="pm-check"><input type="checkbox" id="pat-eq" ${draft.equalSpacing ? "checked" : ""}/>等间距 (360° 均分)</label>
            ${!draft.equalSpacing ? `<div class="pm-row"><label>步距角</label><input type="number" id="pat-ang" step="15" value="${draft.angleDeg}"/><span class="unit">°</span></div>` : ""}
            <div class="pm-row"><label>实例数</label><input type="number" id="pat-c1" min="2" max="50" step="1" value="${draft.count1}"/></div>
          </div>
        </div>
      `}
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")?.addEventListener("click", handlers.commit);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.cancel);
  wrap.querySelectorAll<HTMLButtonElement>("[data-pk]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ kind: b.dataset.pk as "linear" | "circular" }));
  });
  wrap.querySelectorAll<HTMLInputElement>("[data-pat-src]").forEach((cb) => {
    cb.addEventListener("change", () => {
      const id = cb.dataset.patSrc!;
      const next = cb.checked
        ? Array.from(new Set([...draft.sourceIds, id]))
        : draft.sourceIds.filter((x) => x !== id);
      handlers.update({ sourceIds: next });
    });
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-d1]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ dir1Axis: b.dataset.d1 as "X" | "Y" | "Z" }));
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-d2]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ dir2Axis: b.dataset.d2 as "X" | "Y" | "Z" }));
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-cax]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ axis: b.dataset.cax as "X" | "Y" | "Z" }));
  });
  wrap.querySelector<HTMLInputElement>("#pat-s1")?.addEventListener("change", (e) => {
    handlers.update({ spacing1: fromUserUnit(Number((e.target as HTMLInputElement).value) || 0, units) });
  });
  wrap.querySelector<HTMLInputElement>("#pat-c1")?.addEventListener("change", (e) => {
    handlers.update({ count1: Math.max(2, Number((e.target as HTMLInputElement).value) || 2) });
  });
  wrap.querySelector<HTMLInputElement>("#pat-use-d2")?.addEventListener("change", (e) => {
    handlers.update({ useDir2: (e.target as HTMLInputElement).checked });
  });
  wrap.querySelector<HTMLInputElement>("#pat-s2")?.addEventListener("change", (e) => {
    handlers.update({ spacing2: fromUserUnit(Number((e.target as HTMLInputElement).value) || 0, units) });
  });
  wrap.querySelector<HTMLInputElement>("#pat-c2")?.addEventListener("change", (e) => {
    handlers.update({ count2: Math.max(2, Number((e.target as HTMLInputElement).value) || 2) });
  });
  wrap.querySelector<HTMLInputElement>("#pat-eq")?.addEventListener("change", (e) => {
    handlers.update({ equalSpacing: (e.target as HTMLInputElement).checked });
  });
  wrap.querySelector<HTMLInputElement>("#pat-ang")?.addEventListener("change", (e) => {
    handlers.update({ angleDeg: Number((e.target as HTMLInputElement).value) || 60 });
  });
}

// ---- Interference Detection PropertyManager -------------------------------

export function renderInterferencePM(
  host: HTMLElement,
  result: InterferenceView | null,
  opts: {
    includeCoincidence: boolean;
    selectedPairIndex: number | null;
    running?: boolean;
  },
  handlers: {
    setIncludeCoincidence(v: boolean): void;
    calculate(): void;
    selectPair(index: number | null): void;
    clear(): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("interference")} 干涉检查</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">检查选项</div>
        <div class="pm-group-body">
          <label class="pm-check"><input type="checkbox" id="int-coinc" ${opts.includeCoincidence ? "checked" : ""}/>视重合为干涉</label>
          <div style="display:flex;gap:6px;margin-top:6px">
            <button type="button" class="pm-primary-btn" id="int-calc" style="flex:1" ${opts.running ? "disabled" : ""}>${opts.running ? "计算中…" : "计算"}</button>
            <button type="button" class="relbtn" id="int-clear">清除高亮</button>
          </div>
        </div>
      </div>

      ${result ? `
        <div class="int-banner ${result.hasInterference ? "has-err" : "ok"}">
          <strong>${escapeHTML(result.summary || (result.hasInterference ? `检测到 ${result.pairs.length} 处干涉` : "无干涉"))}</strong>
          ${result.hasInterference ? `<div class="tabular">总干涉体积：${result.totalVolume.toFixed(2)} mm³</div>` : ""}
        </div>

        <div class="pm-group">
          <div class="pm-group-hd">结果 (${result.pairs.length})</div>
          <div class="pm-group-body">
            ${result.pairs.length === 0
              ? `<div class="pm-note">所有激活零部件之间无干涉。</div>`
              : `<div class="int-list">${result.pairs.map((p, idx) => `
                  <button type="button" class="int-item ${opts.selectedPairIndex === idx ? "active" : ""}" data-pair="${idx}">
                    <span class="int-item-title">${p.severity === "coincident" ? "重合" : `干涉${idx + 1}`} — ${p.volume.toFixed(2)} mm³</span>
                    <span class="int-item-sub">${escapeHTML(p.nameA)} ↔ ${escapeHTML(p.nameB)}</span>
                  </button>`).join("")}</div>`}
          </div>
        </div>
      ` : `<div class="pm-note">点击“计算”执行全装配体三维实体干涉检测，点击结果行将在视口红色高亮交集区域。</div>`}
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
  wrap.querySelector<HTMLInputElement>("#int-coinc")?.addEventListener("change", (e) => {
    handlers.setIncludeCoincidence((e.target as HTMLInputElement).checked);
  });
  wrap.querySelector("#int-calc")?.addEventListener("click", handlers.calculate);
  wrap.querySelector("#int-clear")?.addEventListener("click", handlers.clear);
  wrap.querySelectorAll<HTMLButtonElement>("[data-pair]").forEach((b) => {
    b.addEventListener("click", () => {
      const idx = Number(b.dataset.pair);
      handlers.selectPair(opts.selectedPairIndex === idx ? null : idx);
    });
  });
}

// ---- Assembly Mass Properties PropertyManager -----------------------------

export function renderAssemblyMassPM(
  host: HTMLElement,
  res: AssemblyMassResult,
  units: UnitSystem,
  onClose: () => void,
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("mass")} 装配体质量属性</strong>
        <div class="pm-actions"><button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button></div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-dims">
        <span>零部件数</span><span>${res.componentCount}</span>
        <span>总质量</span><span>${res.mass.toFixed(4)} kg (${(res.mass * 1000).toFixed(1)} g)</span>
        <span>总体积</span><span>${res.volume.toFixed(2)} mm³</span>
        <span>总表面积</span><span>${res.area.toFixed(2)} mm²</span>
        <span>质心 X</span><span>${toUserUnit(res.centerOfMass.x, units)} ${u}</span>
        <span>质心 Y</span><span>${toUserUnit(res.centerOfMass.y, units)} ${u}</span>
        <span>质心 Z</span><span>${toUserUnit(res.centerOfMass.z, units)} ${u}</span>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd">各零部件明细 (${res.components.length})</div>
        <div class="pm-group-body">
          ${res.components.map((c) => `
            <div class="asm-step-row">
              <span>${escapeHTML(c.name)}</span>
              <span class="tabular">${(c.mass * 1000).toFixed(1)} g</span>
            </div>`).join("") || `<div class="pm-note">无实体</div>`}
        </div>
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", onClose);
}

function configurationOptions(choices: ComponentView["configurations"], current = "") {
  const options = [{ id: "", name: "跟随源零件" }, ...choices ?? []];
  return options.map(opt => `<option value="${escapeHTML(opt.id)}"${opt.id === current ? " selected" : ""}>${escapeHTML(opt.name)}</option>`).join("");
}

export function showComponentConfiguration(comp: ComponentView, submit: (id:string) => Promise<void>) {
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog component-config-dialog";
  dialog.setAttribute("aria-label", "引用配置");
  const missing = comp.configurationId && !comp.configurations?.some(opt => opt.id === comp.configurationId);
  dialog.innerHTML = `<form>
    <header><strong>引用配置</strong><button type="button" aria-label="关闭">×</button></header>
    <section>
      <strong>${escapeHTML(comp.name)}</strong>
      <label class="component-config">配置
        <select name="configuration" autofocus>
          ${missing ? '<option selected disabled>请选择有效配置</option>' : ""}
          ${configurationOptions(comp.configurations, comp.configurationId)}
        </select>
      </label>
      <p>跟随源零件时，切换源配置会更新此实例。指定配置后，只有该配置的修改会影响此实例。阵列副本继承源实例的配置。</p>
    </section>
    <footer><span role="alert">${escapeHTML(comp.configurationError ?? "")}</span>
      <button type="submit" class="primary" ${missing ? "disabled" : ""}>确定</button><button type="button">取消</button></footer>
  </form>`;
  const form = dialog.querySelector("form")!;
  const select = form.querySelector("select")!;
  const ok = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
  const alert = form.querySelector<HTMLElement>("[role=alert]")!;
  form.querySelectorAll<HTMLButtonElement>("button[type=button]").forEach(b => b.onclick = () => dialog.close());
  select.onchange = () => { ok.disabled = false; alert.textContent = ""; };
  form.onsubmit = async e => {
    e.preventDefault();
    if (ok.disabled) return;
    ok.disabled = true;
    try {
      await submit(select.value);
      dialog.close();
    } catch (err) {
      alert.textContent = err instanceof Error ? err.message : String(err);
      ok.disabled = false;
    }
  };
  dialog.onclose = () => dialog.remove();
  document.body.appendChild(dialog);
  dialog.showModal();
}
