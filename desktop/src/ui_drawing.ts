import type {
  BOMTable,
  DocTabSummary,
  DrawingSheetInput,
  DrawingSheetView,
  DrawingViewInput,
  DrawingViewSummary,
  TitleBlock,
} from "./mygo";
import {
  escapeHTML,
  icon,
  showContextMenu,
  type ContextMenuItem,
} from "./ui";

// ---- Labels & Formatting --------------------------------------------------

export const VIEW_ORIENT_LABELS: Record<string, string> = {
  front: "前视",
  back: "后视",
  top: "上视",
  bottom: "下视",
  left: "左视",
  right: "右视",
  iso: "等轴测",
  dimetric: "正二测",
  trimetric: "三轴测",
};

export const VIEW_STYLE_LABELS: Record<string, string> = {
  hlr: "消除隐藏线 (HLR)",
  hlv: "隐藏线可见 (HLV)",
  shadedEdges: "带边线上色",
  shaded: "上色",
  wireframe: "线架图",
};

export function formatScaleRatio(scale: number): string {
  if (!Number.isFinite(scale) || scale <= 0) return "1:1";
  if (Math.abs(scale - 1) < 1e-4) return "1:1";
  if (scale < 1) {
    const inv = Math.round((1 / scale) * 10) / 10;
    return `1:${inv}`;
  }
  const s = Math.round(scale * 10) / 10;
  return `${s}:1`;
}

export function formatDrawingViewLabel(v: DrawingViewSummary["view"]): string {
  if (v.kind === "section" && v.sectionLine) {
    return `剖面视图 ${v.sectionLine.label}-${v.sectionLine.label}`;
  }
  if (v.kind === "detail" && v.detailCircle) {
    return `局部视图 ${v.detailCircle.label}`;
  }
  const orient = VIEW_ORIENT_LABELS[v.orientation] ?? v.orientation;
  const suffix = v.exploded ? " - 爆炸" : "";
  return `${v.name} (${orient}${suffix})`;
}

// ---- Drawing FeatureManager Tree ------------------------------------------

export interface DrawingTreeHandlers {
  select(kind: string, id: string): void;
  toggleExpand(key: string): void;
  switchSheet(sheetId: string): void;
  openSheetProps(): void;
  editView(viewId: string): void;
  deleteView(viewId: string): void;
  editBOM(bomId: string): void;
  deleteBOM(bomId: string): void;
  deleteBalloon(id: string): void;
  reattachDimension(id: string): void;
  deleteDimension(id: string): void;
  deleteNote(id: string): void;
  deleteCentermark(id: string): void;
  deleteGDT?(id: string): void;
  deleteDatum?(id: string): void;
  deleteSurfaceFinish?(id: string): void;
  deleteWeld?(id: string): void;
  deleteHoleCallout?(id: string): void;
  deleteCenterline?(id: string): void;
  deleteHoleTable?(id: string): void;
  deleteRevisionTable?(id: string): void;
  addSheet(): void;
  deleteSheet(sheetId: string): void;
  renameItem(kind: string, id: string): void;
}

export function renderDrawingTree(
  root: HTMLElement,
  title: string,
  drw: DrawingSheetView,
  opts: {
    filter: string;
    selectedKind: string | null;
    selectedId: string | null;
    expandedKeys: Set<string>;
  },
  handlers: DrawingTreeHandlers,
) {
  root.replaceChildren();
  const filter = opts.filter.trim().toLowerCase();

  const addRow = (cfg: {
    depth: number;
    key: string;
    kind: string;
    id: string;
    iconName: string;
    label: string;
    badge?: string;
    badgeClass?: string;
    expandable?: boolean;
    expanded?: boolean;
    selected?: boolean;
    onClick?: () => void;
    onDblClick?: () => void;
    onContext?: (x: number, y: number) => void;
  }) => {
    const row = document.createElement("div");
    row.className = `node ${cfg.selected ? "selected" : ""}`;
    row.style.setProperty("--depth", String(cfg.depth));
    row.dataset.key = cfg.key;
    row.dataset.kind = cfg.kind;
    row.dataset.id = cfg.id;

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
    lbl.textContent = cfg.label;
    row.append(ico, lbl);

    if (cfg.badge) {
      const b = document.createElement("span");
      b.className = `badge ${cfg.badgeClass ?? ""}`;
      b.textContent = cfg.badge;
      row.appendChild(b);
    }

    row.addEventListener("click", (e) => {
      e.stopPropagation();
      if (cfg.onClick) cfg.onClick();
      else handlers.select(cfg.kind, cfg.id);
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

  // Root Drawing node
  addRow({
    depth: 0,
    key: "drawing",
    kind: "drawing",
    id: "drawing",
    iconName: "drawingDoc",
    label: title || "工程图1",
    badge: `${drw.paperSize} ${formatScaleRatio(drw.scale)}`,
    selected: opts.selectedKind === "drawing",
    onContext(x, y) {
      showContextMenu(
        [
          { id: "addSheet", label: "添加新图纸", icon: "sheetFormat" },
          { id: "rename", label: "重命名工程图", icon: "properties", shortcut: "F2" },
        ],
        x,
        y,
        (act) => {
          if (act === "addSheet") handlers.addSheet();
          else if (act === "rename") handlers.renameItem("drawing", "drawing");
        },
      );
    },
  });

  // Sheets
  for (const s of drw.sheets) {
    const sKey = `sheet:${s.id}`;
    const isActive = s.id === drw.activeSheetId;
    const isExp = isActive && !opts.expandedKeys.has(`__collapsed:${sKey}`);
    addRow({
      depth: 1,
      key: sKey,
      kind: "sheet",
      id: s.id,
      iconName: "sheetFormat",
      label: s.name,
      badge: isActive ? `${s.paperSize}` : "",
      badgeClass: isActive ? "edit" : "",
      expandable: isActive,
      expanded: isExp,
      selected: opts.selectedKind === "sheet" && opts.selectedId === s.id,
      onClick() {
        if (!isActive) handlers.switchSheet(s.id);
        else handlers.select("sheet", s.id);
      },
      onDblClick() {
        if (!isActive) handlers.switchSheet(s.id);
        handlers.openSheetProps();
      },
      onContext(x, y) {
        const items: ContextMenuItem[] = [
          { id: "props", label: "图纸格式属性…", icon: "sheetFormat" },
          { id: "rename", label: "重命名图纸", icon: "properties", shortcut: "F2" },
        ];
        if (drw.sheets.length > 1) {
          items.push({ separator: true }, { id: "delete", label: "删除图纸", icon: "trash", danger: true });
        }
        showContextMenu(items, x, y, (act) => {
          if (act === "props") {
            if (!isActive) handlers.switchSheet(s.id);
            handlers.openSheetProps();
          } else if (act === "rename") {
            handlers.renameItem("sheet", s.id);
          } else if (act === "delete") {
            handlers.deleteSheet(s.id);
          }
        });
      },
    });

    if (!isExp) continue;

    // Sheet Format node
    if (!filter || "图纸格式".includes(filter)) {
      addRow({
        depth: 2,
        key: `sheetFormat:${s.id}`,
        kind: "sheetFormat",
        id: s.id,
        iconName: "properties",
        label: `图纸格式 (${drw.paperSize} · ${drw.standard} · ${drw.projectionMethod === "thirdAngle" ? "第三视角" : "第一视角"})`,
        onClick() {
          handlers.openSheetProps();
        },
      });
    }

    // Views
    for (const vs of drw.views) {
      const v = vs.view;
      const lbl = formatDrawingViewLabel(v);
      if (filter && !lbl.toLowerCase().includes(filter)) continue;
      addRow({
        depth: 2,
        key: `view:${v.id}`,
        kind: "view",
        id: v.id,
        iconName: v.kind === "section" ? "section" : v.kind === "detail" ? "zoomArea" : "drawingView",
        label: lbl,
        badge: v.scale > 0 ? formatScaleRatio(v.scale) : "",
        selected: opts.selectedKind === "view" && opts.selectedId === v.id,
        onClick() {
          handlers.select("view", v.id);
        },
        onDblClick() {
          handlers.editView(v.id);
        },
        onContext(x, y) {
          showContextMenu(
            [
              { id: "edit", label: "编辑视图属性…", icon: "drawingView" },
              { separator: true },
              { id: "delete", label: "删除视图", icon: "trash", danger: true },
            ],
            x,
            y,
            (act) => {
              if (act === "edit") handlers.editView(v.id);
              else if (act === "delete") handlers.deleteView(v.id);
            },
          );
        },
      });
    }

    // BOM Tables
    for (const bom of drw.bomTables) {
      const lbl = `材料明细表 (${bom.rows.length} 项)`;
      if (filter && !lbl.toLowerCase().includes(filter)) continue;
      addRow({
        depth: 2,
        key: `bom:${bom.id}`,
        kind: "bom",
        id: bom.id,
        iconName: "bomTable",
        label: lbl,
        selected: opts.selectedKind === "bom" && opts.selectedId === bom.id,
        onClick() {
          handlers.editBOM(bom.id);
        },
        onContext(x, y) {
          showContextMenu(
            [
              { id: "edit", label: "编辑材料明细表…", icon: "bomTable" },
              { separator: true },
              { id: "delete", label: "删除材料明细表", icon: "trash", danger: true },
            ],
            x,
            y,
            (act) => {
              if (act === "edit") handlers.editBOM(bom.id);
              else if (act === "delete") handlers.deleteBOM(bom.id);
            },
          );
        },
      });
    }

    // Hole Tables & Revision Tables
    for (const ht of drw.holeTables ?? []) {
      const lbl = `孔表 (${ht.rows.length} 孔)`;
      if (filter && !lbl.toLowerCase().includes(filter)) continue;
      addRow({
        depth: 2,
        key: `holeTable:${ht.id}`,
        kind: "holeTable",
        id: ht.id,
        iconName: "holeTable",
        label: lbl,
        selected: opts.selectedKind === "holeTable" && opts.selectedId === ht.id,
        onContext(x, y) {
          showContextMenu([{ id: "delete", label: "删除孔表", icon: "trash", danger: true }], x, y, () => handlers.deleteHoleTable?.(ht.id));
        },
      });
    }
    for (const rt of drw.revisionTables ?? []) {
      const lbl = `修订表 (${rt.rows.length} 条)`;
      if (filter && !lbl.toLowerCase().includes(filter)) continue;
      addRow({
        depth: 2,
        key: `revisionTable:${rt.id}`,
        kind: "revisionTable",
        id: rt.id,
        iconName: "revisionTable",
        label: lbl,
        selected: opts.selectedKind === "revisionTable" && opts.selectedId === rt.id,
        onContext(x, y) {
          showContextMenu([{ id: "delete", label: "删除修订表", icon: "trash", danger: true }], x, y, () => handlers.deleteRevisionTable?.(rt.id));
        },
      });
    }

    // Annotations Folder
    const annCount =
      drw.balloons.length + drw.dimensions.length + drw.notes.length + drw.centermarks.length +
      (drw.gdts?.length ?? 0) + (drw.datums?.length ?? 0) + (drw.surfaceFinishes?.length ?? 0) +
      (drw.welds?.length ?? 0) + (drw.holeCallouts?.length ?? 0) + (drw.centerlines?.length ?? 0);
    const annKey = `folder:drw-ann:${s.id}`;
    const annExp = opts.expandedKeys.has(annKey);
    if (!filter || annCount > 0) {
      addRow({
        depth: 2,
        key: annKey,
        kind: "folder",
        id: "annotations",
        iconName: "folder",
        label: `注解 (${annCount})`,
        expandable: annCount > 0,
        expanded: annExp,
      });
      if (annExp) {
        for (const bl of drw.balloons) {
          addRow({
            depth: 3,
            key: `balloon:${bl.id}`,
            kind: "balloon",
            id: bl.id,
            iconName: "balloon",
            label: bl.error ? "零件序号 · 引用失效" : `零件序号 #${bl.itemNo}`,
            selected: opts.selectedKind === "balloon" && opts.selectedId === bl.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除零件序号", icon: "trash", danger: true }], x, y, () => handlers.deleteBalloon(bl.id));
            },
          });
        }
        for (const dm of drw.dimensions) {
          addRow({
            depth: 3,
            key: `dimension:${dm.id}`,
            kind: "dimension",
            id: dm.id,
            iconName: "dimension",
            label: `${dm.status === "dangling" ? "⚠ 引用失效" : dm.status === "local" ? "仅视图" : "尺寸"} ${dm.overrideText || `${dm.prefix ?? ""}${dm.value.toFixed(1)}`}`,
            selected: opts.selectedKind === "dimension" && opts.selectedId === dm.id,
            onContext(x, y) {
              showContextMenu([
                { id: "reattach", label: "重新关联尺寸…", icon: "dimension" },
                { id: "delete", label: "删除尺寸", icon: "trash", danger: true },
              ], x, y, (action) => action === "reattach" ? handlers.reattachDimension(dm.id) : handlers.deleteDimension(dm.id));
            },
          });
        }
        for (const nt of drw.notes) {
          addRow({
            depth: 3,
            key: `note:${nt.id}`,
            kind: "note",
            id: nt.id,
            iconName: "note",
            label: `注释: ${nt.text.slice(0, 18)}`,
            selected: opts.selectedKind === "note" && opts.selectedId === nt.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除注释", icon: "trash", danger: true }], x, y, () => handlers.deleteNote(nt.id));
            },
          });
        }
        for (const cm of drw.centermarks) {
          addRow({
            depth: 3,
            key: `centermark:${cm.id}`,
            kind: "centermark",
            id: cm.id,
            iconName: "centermark",
            label: `中心符号线 R${cm.radius.toFixed(1)}`,
            selected: opts.selectedKind === "centermark" && opts.selectedId === cm.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除中心符号线", icon: "trash", danger: true }], x, y, () => handlers.deleteCentermark(cm.id));
            },
          });
        }
        for (const cl of drw.centerlines ?? []) {
          addRow({
            depth: 3,
            key: `centerline:${cl.id}`,
            kind: "centerline",
            id: cl.id,
            iconName: "centerline",
            label: cl.auto ? "自动中心线" : "中心线",
            selected: opts.selectedKind === "centerline" && opts.selectedId === cl.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除中心线", icon: "trash", danger: true }], x, y, () => handlers.deleteCenterline?.(cl.id));
            },
          });
        }
        for (const g of drw.gdts ?? []) {
          addRow({
            depth: 3,
            key: `gdt:${g.id}`,
            kind: "gdt",
            id: g.id,
            iconName: "gdt",
            label: `形位公差 ${g.characteristic} ${g.tolerance}`,
            badge: g.datum1 || "",
            selected: opts.selectedKind === "gdt" && opts.selectedId === g.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除形位公差", icon: "trash", danger: true }], x, y, () => handlers.deleteGDT?.(g.id));
            },
          });
        }
        for (const dt of drw.datums ?? []) {
          addRow({
            depth: 3,
            key: `datum:${dt.id}`,
            kind: "datum",
            id: dt.id,
            iconName: "datumSym",
            label: `基准特征 ${dt.label}`,
            selected: opts.selectedKind === "datum" && opts.selectedId === dt.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除基准特征", icon: "trash", danger: true }], x, y, () => handlers.deleteDatum?.(dt.id));
            },
          });
        }
        for (const sf of drw.surfaceFinishes ?? []) {
          addRow({
            depth: 3,
            key: `surfaceFinish:${sf.id}`,
            kind: "surfaceFinish",
            id: sf.id,
            iconName: "surfaceFinish",
            label: `表面粗糙度 ${sf.ra ? `Ra ${sf.ra}` : sf.rz ? `Rz ${sf.rz}` : sf.kind}`,
            selected: opts.selectedKind === "surfaceFinish" && opts.selectedId === sf.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除表面粗糙度", icon: "trash", danger: true }], x, y, () => handlers.deleteSurfaceFinish?.(sf.id));
            },
          });
        }
        for (const w of drw.welds ?? []) {
          addRow({
            depth: 3,
            key: `weld:${w.id}`,
            kind: "weld",
            id: w.id,
            iconName: "weld",
            label: `焊接符号 (${w.weldType}${w.size ? ` ${w.size}` : ""})`,
            selected: opts.selectedKind === "weld" && opts.selectedId === w.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除焊接符号", icon: "trash", danger: true }], x, y, () => handlers.deleteWeld?.(w.id));
            },
          });
        }
        for (const hc of drw.holeCallouts ?? []) {
          addRow({
            depth: 3,
            key: `holeCallout:${hc.id}`,
            kind: "holeCallout",
            id: hc.id,
            iconName: "holeCallout",
            label: `孔标注: ${hc.overrideText || hc.text || `Ø${hc.diameter}`}`,
            selected: opts.selectedKind === "holeCallout" && opts.selectedId === hc.id,
            onContext(x, y) {
              showContextMenu([{ id: "delete", label: "删除孔标注", icon: "trash", danger: true }], x, y, () => handlers.deleteHoleCallout?.(hc.id));
            },
          });
        }
      }
    }
  }
}

// ---- Bottom Sheet Tab Bar -------------------------------------------------

export function renderSheetTabs(
  root: HTMLElement,
  drw: DrawingSheetView,
  handlers: {
    switchSheet(sheetId: string): void;
    addSheet(): void;
    openSheetProps(): void;
    deleteSheet(sheetId: string): void;
  },
) {
  root.replaceChildren();
  const strip = document.createElement("div");
  strip.className = "sheet-tabs-strip";

  for (const s of drw.sheets) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `sheet-tab ${s.active ? "active" : ""}`;
    btn.dataset.sheetId = s.id;
    btn.textContent = s.name;
    btn.title = `${s.name} (${s.paperSize} ${s.orientation === "portrait" ? "纵向" : "横向"})`;
    btn.addEventListener("click", () => {
      if (!s.active) handlers.switchSheet(s.id);
    });
    btn.addEventListener("contextmenu", (e) => {
      e.preventDefault();
      e.stopPropagation();
      const items: ContextMenuItem[] = [
        { id: "props", label: "图纸属性…", icon: "sheetFormat" },
      ];
      if (drw.sheets.length > 1) {
        items.push({ separator: true }, { id: "delete", label: "删除图纸", icon: "trash", danger: true });
      }
      showContextMenu(items, e.clientX, e.clientY, (act) => {
        if (act === "props") {
          if (!s.active) handlers.switchSheet(s.id);
          handlers.openSheetProps();
        } else if (act === "delete") {
          handlers.deleteSheet(s.id);
        }
      });
    });
    strip.appendChild(btn);
  }

  const add = document.createElement("button");
  add.type = "button";
  add.className = "sheet-tab-add";
  add.title = "添加图纸";
  add.textContent = "+";
  add.addEventListener("click", handlers.addSheet);

  const meta = document.createElement("div");
  meta.className = "sheet-tabs-meta";
  meta.textContent = `${drw.paperSize} (${drw.width}×${drw.height} mm) · 比例 ${formatScaleRatio(drw.scale)} · ${drw.projectionMethod === "thirdAngle" ? "第三视角" : "第一视角 (GB/ISO)"}`;

  root.append(strip, add, meta);
}

// ---- Right Task Pane: View Palette (视图调色板) ---------------------------

export function renderViewPalette(
  body: HTMLElement,
  openModels: DocTabSummary[],
  selectedSourceId: string,
  handlers: {
    selectSource(docId: string): void;
    refresh(): void;
    placeView(orientation: string, exploded: boolean): void;
    placeStandard3Views(): void;
  },
) {
  body.replaceChildren();
  const models = openModels.filter((d) => d.kind === "part" || d.kind === "assembly");
  const activeModel = models.find((m) => m.id === selectedSourceId) ?? models[0] ?? null;

  const cards: { orient: string; label: string; exploded: boolean; glyph: string }[] = [
    { orient: "front", label: "*前视", exploded: false, glyph: "▭" },
    { orient: "back", label: "*后视", exploded: false, glyph: "▭" },
    { orient: "top", label: "*上视", exploded: false, glyph: "▬" },
    { orient: "bottom", label: "*下视", exploded: false, glyph: "▬" },
    { orient: "left", label: "*左视", exploded: false, glyph: "▮" },
    { orient: "right", label: "*右视", exploded: false, glyph: "▮" },
    { orient: "iso", label: "*等轴测", exploded: false, glyph: "⬡" },
  ];
  if (activeModel?.kind === "assembly") {
    cards.push({ orient: "iso", label: "等轴测爆炸视图", exploded: true, glyph: "✦" });
  }

  const wrap = document.createElement("div");
  wrap.className = "vp-palette";
  wrap.innerHTML = `
    <div class="tp-card">
      <h4>源模型 (零件 / 装配体)</h4>
      <div class="vp-pal-row">
        <select id="vp-pal-src">
          ${models.length === 0
            ? `<option value="">（无已打开零件或装配体）</option>`
            : models.map((m) => `<option value="${escapeHTML(m.id)}" ${m.id === activeModel?.id ? "selected" : ""}>[${m.kind === "assembly" ? "装配" : "零件"}] ${escapeHTML(m.title)}</option>`).join("")}
        </select>
        <button type="button" class="relbtn" id="vp-pal-ref" title="刷新打开的模型列表">↻</button>
      </div>
      <button type="button" class="pm-primary-btn" id="vp-pal-std3" ${activeModel ? "" : "disabled"}>一键放置标准三视图 + 等轴测</button>
    </div>

    <div class="tp-card">
      <h4>单击放置工程视图</h4>
      <div class="vp-pal-grid">
        ${cards.map((c, idx) => `
          <button type="button" class="vp-pal-card ${c.exploded ? "exploded" : ""}" data-pal-idx="${idx}" ${activeModel ? "" : "disabled"}>
            <span class="vp-pal-glyph">${c.glyph}</span>
            <span>${escapeHTML(c.label)}</span>
          </button>`).join("")}
      </div>
      <div class="pm-note">提示：放置视图后可在图纸上直接拖动位置，或使用“投影视图”拉出对齐视图。</div>
    </div>`;

  body.appendChild(wrap);
  wrap.querySelector<HTMLSelectElement>("#vp-pal-src")?.addEventListener("change", (e) => {
    handlers.selectSource((e.target as HTMLSelectElement).value);
  });
  wrap.querySelector("#vp-pal-ref")?.addEventListener("click", handlers.refresh);
  wrap.querySelector("#vp-pal-std3")?.addEventListener("click", handlers.placeStandard3Views);
  wrap.querySelectorAll<HTMLButtonElement>("[data-pal-idx]").forEach((b) => {
    b.addEventListener("click", () => {
      const c = cards[Number(b.dataset.palIdx)]!;
      handlers.placeView(c.orient, c.exploded);
    });
  });
}

// ---- Sheet Format & Title Block PropertyManager ---------------------------

export function renderSheetFormatPM(
  host: HTMLElement,
  drw: DrawingSheetView,
  handlers: {
    apply(input: DrawingSheetInput): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const tb: TitleBlock = { ...drw.titleBlock };
  let paperSize = drw.paperSize || "A3";
  let orientation = drw.orientation || "landscape";
  let scale = drw.scale || 1;
  let standard = drw.standard || "GB";
  let projectionMethod = drw.projectionMethod || "firstAngle";

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("sheetFormat")} 图纸格式 / 标题栏属性</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="应用并关闭">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">图纸大小与投影标准</div>
        <div class="pm-group-body">
          <div class="pm-row">
            <label>图幅大小</label>
            <select id="sf-size">
              ${["A4", "A3", "A2", "A1", "A0"].map((sz) => `<option value="${sz}" ${sz === paperSize ? "selected" : ""}>${sz} (ISO/GB)</option>`).join("")}
            </select>
          </div>
          <div class="pm-row">
            <label>纸张方向</label>
            <div class="pm-seg">
              <button type="button" data-ori="landscape" class="${orientation === "landscape" ? "on" : ""}">横向</button>
              <button type="button" data-ori="portrait" class="${orientation === "portrait" ? "on" : ""}">纵向</button>
            </div>
          </div>
          <div class="pm-row">
            <label>图纸比例</label>
            <select id="sf-scale">
              ${[
                [1, "1:1"],
                [0.5, "1:2"],
                [0.2, "1:5"],
                [0.1, "1:10"],
                [2, "2:1"],
                [5, "5:1"],
              ].map(([val, lbl]) => `<option value="${val}" ${Math.abs(Number(val) - scale) < 1e-4 ? "selected" : ""}>${lbl}</option>`).join("")}
            </select>
          </div>
          <div class="pm-row">
            <label>制图标准</label>
            <div class="pm-seg">
              <button type="button" data-std="GB" class="${standard === "GB" ? "on" : ""}">GB 国标</button>
              <button type="button" data-std="ISO" class="${standard === "ISO" ? "on" : ""}">ISO</button>
            </div>
          </div>
          <div class="pm-row">
            <label>投影视角</label>
            <div class="pm-seg">
              <button type="button" data-proj="firstAngle" class="${projectionMethod === "firstAngle" ? "on" : ""}">第一视角 (GB/ISO)</button>
              <button type="button" data-proj="thirdAngle" class="${projectionMethod === "thirdAngle" ? "on" : ""}">第三视角 (ANSI)</button>
            </div>
          </div>
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">GB/T 10609 标题栏字段</div>
        <div class="pm-group-body">
          <div class="pm-row"><label>图样名称</label><input type="text" id="tb-title" value="${escapeHTML(tb.title || "")}"/></div>
          <div class="pm-row"><label>图样代号</label><input type="text" id="tb-dno" value="${escapeHTML(tb.drawingNo || "")}"/></div>
          <div class="pm-row"><label>零件号</label><input type="text" id="tb-pno" value="${escapeHTML(tb.partNo || "")}"/></div>
          <div class="pm-row"><label>材料</label><input type="text" id="tb-mat" value="${escapeHTML(tb.material || "")}"/></div>
          <div class="pm-row"><label>设计</label><input type="text" id="tb-drawn" value="${escapeHTML(tb.drawnBy || "")}"/></div>
          <div class="pm-row"><label>审核</label><input type="text" id="tb-checked" value="${escapeHTML(tb.checkedBy || "")}"/></div>
          <div class="pm-row"><label>日期</label><input type="text" id="tb-date" value="${escapeHTML(tb.date || "")}"/></div>
          <div class="pm-row"><label>单位/公司</label><input type="text" id="tb-comp" value="${escapeHTML(tb.company || "")}"/></div>
          <div class="pm-row"><label>版本</label><input type="text" id="tb-rev" value="${escapeHTML(tb.revision || "")}"/></div>
        </div>
      </div>

      <button type="button" class="pm-primary-btn" id="sf-apply">应用图纸设置</button>
    </div>`;

  host.appendChild(wrap);

  const commit = () => {
    const nextTb: TitleBlock = {
      title: wrap.querySelector<HTMLInputElement>("#tb-title")?.value ?? tb.title,
      drawingNo: wrap.querySelector<HTMLInputElement>("#tb-dno")?.value ?? tb.drawingNo,
      partNo: wrap.querySelector<HTMLInputElement>("#tb-pno")?.value ?? tb.partNo,
      material: wrap.querySelector<HTMLInputElement>("#tb-mat")?.value ?? tb.material,
      scale: formatScaleRatio(scale),
      drawnBy: wrap.querySelector<HTMLInputElement>("#tb-drawn")?.value ?? tb.drawnBy,
      checkedBy: wrap.querySelector<HTMLInputElement>("#tb-checked")?.value ?? tb.checkedBy,
      date: wrap.querySelector<HTMLInputElement>("#tb-date")?.value ?? tb.date,
      company: wrap.querySelector<HTMLInputElement>("#tb-comp")?.value ?? tb.company,
      revision: wrap.querySelector<HTMLInputElement>("#tb-rev")?.value ?? tb.revision,
      standard,
      projectionMethod,
    };
    handlers.apply({
      sheetId: drw.activeSheetId,
      paperSize,
      orientation,
      scale,
      standard,
      projectionMethod,
      titleBlock: nextTb,
    });
  };

  wrap.querySelector<HTMLSelectElement>("#sf-size")?.addEventListener("change", (e) => {
    paperSize = (e.target as HTMLSelectElement).value;
  });
  wrap.querySelector<HTMLSelectElement>("#sf-scale")?.addEventListener("change", (e) => {
    scale = Number((e.target as HTMLSelectElement).value) || 1;
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-ori]").forEach((b) => {
    b.addEventListener("click", () => {
      orientation = b.dataset.ori!;
      wrap.querySelectorAll<HTMLButtonElement>("[data-ori]").forEach((x) => x.classList.toggle("on", x === b));
    });
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-std]").forEach((b) => {
    b.addEventListener("click", () => {
      standard = b.dataset.std!;
      wrap.querySelectorAll<HTMLButtonElement>("[data-std]").forEach((x) => x.classList.toggle("on", x === b));
    });
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-proj]").forEach((b) => {
    b.addEventListener("click", () => {
      projectionMethod = b.dataset.proj!;
      wrap.querySelectorAll<HTMLButtonElement>("[data-proj]").forEach((x) => x.classList.toggle("on", x === b));
    });
  });

  wrap.querySelector("#pm-ok")?.addEventListener("click", commit);
  wrap.querySelector("#sf-apply")?.addEventListener("click", commit);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
}

// ---- Standard 3 Views / Model View / Edit Drawing View PM -----------------

export interface ModelViewDraft {
  mode: "standard3" | "create" | "edit";
  editViewId?: string;
  sourceDocId: string;
  orientation: string;
  scale: number;
  displayStyle: string;
  exploded: boolean;
  includeIso: boolean;
  showLabel: boolean;
  posX: number;
  posY: number;
}

export function renderDrawingViewPM(
  host: HTMLElement,
  openModels: DocTabSummary[],
  draft: ModelViewDraft,
  handlers: {
    update(patch: Partial<ModelViewDraft>): void;
    commit(): void;
    deleteView?(viewId: string): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const models = openModels.filter((d) => d.kind === "part" || d.kind === "assembly");
  const title =
    draft.mode === "standard3"
      ? "标准三视图"
      : draft.mode === "edit"
        ? "工程视图属性"
        : "模型视图";

  const styles: { id: string; label: string; icon: string }[] = [
    { id: "hlr", label: "消除隐藏线", icon: "hlv" },
    { id: "hlv", label: "隐藏线可见", icon: "hidden" },
    { id: "shadedEdges", label: "带边线上色", icon: "shadedEdges" },
    { id: "shaded", label: "上色", icon: "shaded" },
    { id: "wireframe", label: "线架图", icon: "wire" },
  ];

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("drawingView")} ${title}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      ${draft.mode !== "edit" ? `
        <div class="pm-group">
          <div class="pm-group-hd">要插入的零件 / 装配体</div>
          <div class="pm-group-body">
            <div class="pm-row">
              <label>源模型</label>
              <select id="dv-src">
                ${models.length === 0
                  ? `<option value="">（无已打开模型）</option>`
                  : models.map((m) => `<option value="${escapeHTML(m.id)}" ${m.id === draft.sourceDocId ? "selected" : ""}>[${m.kind === "assembly" ? "装配体" : "零件"}] ${escapeHTML(m.title)}</option>`).join("")}
              </select>
            </div>
            ${draft.mode === "standard3" ? `<label class="pm-check"><input type="checkbox" id="dv-inc-iso" ${draft.includeIso ? "checked" : ""}/>同时添加等轴测视图</label>` : ""}
          </div>
        </div>
      ` : ""}

      ${draft.mode !== "standard3" ? `
        <div class="pm-group">
          <div class="pm-group-hd">方向与状态</div>
          <div class="pm-group-body">
            <div class="pm-row">
              <label>方向</label>
              <select id="dv-ori">
                ${Object.entries(VIEW_ORIENT_LABELS).map(([k, lbl]) => `<option value="${k}" ${k === draft.orientation ? "selected" : ""}>${lbl}</option>`).join("")}
              </select>
            </div>
            <label class="pm-check"><input type="checkbox" id="dv-exploded" ${draft.exploded ? "checked" : ""}/>以爆炸状态显示</label>
            <label class="pm-check"><input type="checkbox" id="dv-label" ${draft.showLabel ? "checked" : ""}/>显示视图标签与比例</label>
          </div>
        </div>

        <div class="pm-group">
          <div class="pm-group-hd">显示样式</div>
          <div class="pm-group-body">
            <div class="mate-kind-grid">
              ${styles.map((s) => `
                <button type="button" class="mate-kind-btn ${draft.displayStyle === s.id ? "active" : ""}" data-dstyle="${s.id}">
                  <span class="ico-sm">${icon(s.icon)}</span>
                  <span>${s.label}</span>
                </button>`).join("")}
            </div>
          </div>
        </div>

        <div class="pm-group">
          <div class="pm-group-hd">比例与位置</div>
          <div class="pm-group-body">
            <div class="pm-row">
              <label>视图比例</label>
              <select id="dv-scale">
                <option value="0" ${draft.scale === 0 ? "selected" : ""}>使用图纸比例</option>
                ${[
                  [1, "1:1"],
                  [0.5, "1:2"],
                  [0.25, "1:4"],
                  [0.2, "1:5"],
                  [2, "2:1"],
                ].map(([v, l]) => `<option value="${v}" ${Math.abs(Number(v) - draft.scale) < 1e-4 ? "selected" : ""}>${l}</option>`).join("")}
              </select>
            </div>
            <div class="pm-row"><label>中心 X</label><input type="number" id="dv-px" step="10" value="${Math.round(draft.posX)}"/><span class="unit">mm</span></div>
            <div class="pm-row"><label>中心 Y</label><input type="number" id="dv-py" step="10" value="${Math.round(draft.posY)}"/><span class="unit">mm</span></div>
          </div>
        </div>
      ` : ""}

      <div style="display:flex;gap:6px">
        <button type="button" class="pm-primary-btn" id="dv-commit" style="flex:1">${draft.mode === "standard3" ? "生成标准三视图" : draft.mode === "edit" ? "应用更改" : "放置模型视图"}</button>
        ${draft.mode === "edit" && draft.editViewId && handlers.deleteView ? `<button type="button" class="relbtn danger" id="dv-del">删除视图</button>` : ""}
      </div>
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")?.addEventListener("click", handlers.commit);
  wrap.querySelector("#dv-commit")?.addEventListener("click", handlers.commit);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
  wrap.querySelector("#dv-del")?.addEventListener("click", () => {
    if (draft.editViewId) handlers.deleteView?.(draft.editViewId);
  });

  wrap.querySelector<HTMLSelectElement>("#dv-src")?.addEventListener("change", (e) => {
    handlers.update({ sourceDocId: (e.target as HTMLSelectElement).value });
  });
  wrap.querySelector<HTMLInputElement>("#dv-inc-iso")?.addEventListener("change", (e) => {
    handlers.update({ includeIso: (e.target as HTMLInputElement).checked });
  });
  wrap.querySelector<HTMLSelectElement>("#dv-ori")?.addEventListener("change", (e) => {
    handlers.update({ orientation: (e.target as HTMLSelectElement).value });
  });
  wrap.querySelector<HTMLInputElement>("#dv-exploded")?.addEventListener("change", (e) => {
    handlers.update({ exploded: (e.target as HTMLInputElement).checked });
  });
  wrap.querySelector<HTMLInputElement>("#dv-label")?.addEventListener("change", (e) => {
    handlers.update({ showLabel: (e.target as HTMLInputElement).checked });
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-dstyle]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ displayStyle: b.dataset.dstyle! }));
  });
  wrap.querySelector<HTMLSelectElement>("#dv-scale")?.addEventListener("change", (e) => {
    handlers.update({ scale: Number((e.target as HTMLSelectElement).value) || 0 });
  });
  wrap.querySelector<HTMLInputElement>("#dv-px")?.addEventListener("change", (e) => {
    handlers.update({ posX: Number((e.target as HTMLInputElement).value) || 120 });
  });
  wrap.querySelector<HTMLInputElement>("#dv-py")?.addEventListener("change", (e) => {
    handlers.update({ posY: Number((e.target as HTMLInputElement).value) || 160 });
  });
}

// ---- BOM PropertyManager --------------------------------------------------

export function renderBOMPM(
  host: HTMLElement,
  drw: DrawingSheetView,
  selectedViewId: string,
  handlers: {
    insertBOM(viewId: string): void;
    updateCell(bomId: string, partName: string, description: string): void;
    deleteBOM(bomId: string): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const asmViews = drw.views.filter((v) => v.view.sourceKind === "assembly");
  const allViews = asmViews.length > 0 ? asmViews : drw.views;
  let targetViewId = selectedViewId || allViews[0]?.view.id || "";

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("bomTable")} 材料明细表 (BOM)</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">插入材料明细表</div>
        <div class="pm-group-body">
          <div class="pm-row">
            <label>关联视图</label>
            <select id="bom-view">
              ${allViews.length === 0
                ? `<option value="">（图纸上暂无视图）</option>`
                : allViews.map((vs) => `<option value="${escapeHTML(vs.view.id)}" ${vs.view.id === targetViewId ? "selected" : ""}>${escapeHTML(formatDrawingViewLabel(vs.view))}</option>`).join("")}
            </select>
          </div>
          <button type="button" class="pm-primary-btn" id="bom-insert" style="margin-top:6px" ${allViews.length === 0 ? "disabled" : ""}>插入材料明细表</button>
        </div>
      </div>

      ${drw.bomTables.map((bom: BOMTable, idx: number) => `
        <div class="pm-group">
          <div class="pm-group-hd">
            <span>材料明细表 ${idx + 1} (${bom.rows.length} 项)</span>
            <button type="button" class="pm-selbox-clear" data-del-bom="${escapeHTML(bom.id)}" title="删除明细表">删除</button>
          </div>
          <div class="pm-group-body">
            <table class="bom-mini-table">
              <thead><tr><th>序号</th><th>零件号</th><th>数量</th><th>说明 (可编辑)</th></tr></thead>
              <tbody>
                ${bom.rows.map((r) => `
                  <tr>
                    <td>${r.itemNo}</td>
                    <td title="${escapeHTML(r.material || "")} · ${r.massKg.toFixed(3)} kg">${escapeHTML(r.partName)}</td>
                    <td class="tabular">${r.quantity}</td>
                    <td><input type="text" class="bom-desc-in" data-bom-id="${escapeHTML(bom.id)}" data-part="${escapeHTML(r.rowKey || r.partName)}" value="${escapeHTML(r.description || "")}" placeholder="输入规格说明…"/></td>
                  </tr>`).join("")}
              </tbody>
            </table>
          </div>
        </div>`).join("")}
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
  wrap.querySelector<HTMLSelectElement>("#bom-view")?.addEventListener("change", (e) => {
    targetViewId = (e.target as HTMLSelectElement).value;
  });
  wrap.querySelector("#bom-insert")?.addEventListener("click", () => {
    if (targetViewId) handlers.insertBOM(targetViewId);
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-del-bom]").forEach((b) => {
    b.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.deleteBOM(b.dataset.delBom!);
    });
  });
  wrap.querySelectorAll<HTMLInputElement>(".bom-desc-in").forEach((inp) => {
    inp.addEventListener("change", () => {
      handlers.updateCell(inp.dataset.bomId!, inp.dataset.part!, inp.value);
    });
  });
}

// ---- Interactive Drawing Tool PropertyManager -----------------------------

export interface DrawingToolPMOptions {
  repairId?: string;
  tool: "projectedView" | "sectionLine" | "detailCircle" | "dimension" | "balloon" | "autoBalloon" | "note" | "centermark";
  sectionLabel: string;
  sectionFlip: boolean;
  detailLabel: string;
  detailScale: number;
  noteText: string;
  noteFontSize: number;
  targetViewId: string;
}

export function renderDrawingToolPM(
  host: HTMLElement,
  drw: DrawingSheetView,
  opts: DrawingToolPMOptions,
  handlers: {
    update(patch: Partial<DrawingToolPMOptions>): void;
    runAutoBalloon(viewId: string): void;
    runAutoCentermarks(viewId: string): void;
    addQuickNote(text: string, fontSize: number): void;
    close(): void;
  },
) {
  host.replaceChildren();
  const meta: Record<DrawingToolPMOptions["tool"], { title: string; icon: string; tip: string }> = {
    projectedView: {
      title: "投影视图",
      icon: "projectedView",
      tip: "在图纸上单击一个父视图并向上/下/左/右或对角方向拖动放置投影视图（遵循当前第一/第三视角标准）。",
    },
    sectionLine: {
      title: "剖面视图",
      icon: "section",
      tip: "在父视图上单击剖切线起点与终点，系统将自动计算三维剖切并生成带剖面线的剖面视图。",
    },
    detailCircle: {
      title: "局部视图",
      icon: "zoomArea",
      tip: "在父视图上单击局部放大圆心并拖动半径，自动生成局部放大视图。",
    },
    dimension: {
      title: opts.repairId ? "重新关联尺寸" : "智能尺寸 (2D)",
      icon: "dimension",
      tip: opts.repairId
        ? "在同一视图中重新捕捉两个顶点或一条圆边，再放置文字。按 Esc 保留原尺寸。"
        : "选择两个顶点或一条圆边，再放置尺寸。仅视图尺寸会随视图移动，数值不随模型更新。",
    },
    balloon: {
      title: "零件序号",
      icon: "balloon",
      tip: "在装配体工程视图上单击零件边线/内部锚点，再拖动放置圆圈序号，自动关联材料明细表项目号。",
    },
    autoBalloon: {
      title: "自动零件序号",
      icon: "autoBalloon",
      tip: "选择一个装配体工程视图，自动沿视图外围无交叉排布全部零部件序号（并自动补全材料明细表）。",
    },
    note: {
      title: "注释",
      icon: "note",
      tip: "输入注释内容后，在图纸任意位置单击放置，或点击下方“立即放置注释”。",
    },
    centermark: {
      title: "中心符号线",
      icon: "centermark",
      tip: "在视图上单击投影圆添加十字中心符号线，或一键为整个视图自动生成全部中心符号线。",
    },
  };

  const info = meta[opts.tool];
  const views = drw.views;
  const activeVid = opts.targetViewId || views[0]?.view.id || "";

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon(info.icon)} ${info.title}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="退出工具 (Esc)">✕</button>
        </div>
      </div>
      <div class="pm-note">${info.tip}</div>
    </div>
    <div class="pm-body">
      ${opts.tool === "sectionLine" ? `
        <div class="pm-group">
          <div class="pm-group-hd">剖切线设定</div>
          <div class="pm-group-body">
            <div class="pm-row"><label>剖面标签</label><input type="text" id="dt-sec-lbl" maxlength="4" value="${escapeHTML(opts.sectionLabel || "A")}"/></div>
            <label class="pm-check"><input type="checkbox" id="dt-sec-flip" ${opts.sectionFlip ? "checked" : ""}/>反转剖视方向</label>
          </div>
        </div>
      ` : ""}

      ${opts.tool === "detailCircle" ? `
        <div class="pm-group">
          <div class="pm-group-hd">局部视图设定</div>
          <div class="pm-group-body">
            <div class="pm-row"><label>局部标签</label><input type="text" id="dt-det-lbl" maxlength="4" value="${escapeHTML(opts.detailLabel || "B")}"/></div>
            <div class="pm-row"><label>放大比例</label><input type="number" id="dt-det-sc" step="0.5" min="1" max="10" value="${opts.detailScale || 2}"/></div>
          </div>
        </div>
      ` : ""}

      ${opts.tool === "autoBalloon" ? `
        <div class="pm-group">
          <div class="pm-group-hd">目标装配体视图</div>
          <div class="pm-group-body">
            <div class="pm-row">
              <label>视图</label>
              <select id="dt-vid">
                ${views.map((vs) => `<option value="${escapeHTML(vs.view.id)}" ${vs.view.id === activeVid ? "selected" : ""}>${escapeHTML(formatDrawingViewLabel(vs.view))}</option>`).join("")}
              </select>
            </div>
            <button type="button" class="pm-primary-btn" id="dt-run-ab" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>生成自动零件序号</button>
          </div>
        </div>
      ` : ""}

      ${opts.tool === "centermark" ? `
        <div class="pm-group">
          <div class="pm-group-hd">自动中心符号线</div>
          <div class="pm-group-body">
            <div class="pm-row">
              <label>目标视图</label>
              <select id="dt-vid">
                <option value="" ${!opts.targetViewId ? "selected" : ""}>当前图纸全部视图</option>
                ${views.map((vs) => `<option value="${escapeHTML(vs.view.id)}" ${vs.view.id === opts.targetViewId ? "selected" : ""}>${escapeHTML(formatDrawingViewLabel(vs.view))}</option>`).join("")}
              </select>
            </div>
            <button type="button" class="pm-primary-btn" id="dt-run-acm" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>自动添加全部中心符号线</button>
          </div>
        </div>
      ` : ""}

      ${opts.tool === "note" ? `
        <div class="pm-group">
          <div class="pm-group-hd">注释内容</div>
          <div class="pm-group-body">
            <textarea id="dt-note-txt" rows="3" style="width:100%;font-size:11.5px;border:1px solid #c5ccd5;border-radius:3px;padding:4px">${escapeHTML(opts.noteText || "技术要求：未注倒角 C1")}</textarea>
            <div class="pm-row" style="margin-top:6px"><label>字高</label><input type="number" id="dt-note-fs" step="0.5" min="2" max="14" value="${opts.noteFontSize || 3.5}"/><span class="unit">mm</span></div>
            <button type="button" class="pm-primary-btn" id="dt-add-note" style="margin-top:6px">在图纸放置注释</button>
          </div>
        </div>
      ` : ""}
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")?.addEventListener("click", handlers.close);
  wrap.querySelector<HTMLInputElement>("#dt-sec-lbl")?.addEventListener("change", (e) => {
    handlers.update({ sectionLabel: (e.target as HTMLInputElement).value.trim() || "A" });
  });
  wrap.querySelector<HTMLInputElement>("#dt-sec-flip")?.addEventListener("change", (e) => {
    handlers.update({ sectionFlip: (e.target as HTMLInputElement).checked });
  });
  wrap.querySelector<HTMLInputElement>("#dt-det-lbl")?.addEventListener("change", (e) => {
    handlers.update({ detailLabel: (e.target as HTMLInputElement).value.trim() || "B" });
  });
  wrap.querySelector<HTMLInputElement>("#dt-det-sc")?.addEventListener("change", (e) => {
    handlers.update({ detailScale: Math.max(1, Number((e.target as HTMLInputElement).value) || 2) });
  });
  wrap.querySelector<HTMLSelectElement>("#dt-vid")?.addEventListener("change", (e) => {
    handlers.update({ targetViewId: (e.target as HTMLSelectElement).value });
  });
  wrap.querySelector("#dt-run-ab")?.addEventListener("click", () => {
    if (activeVid) handlers.runAutoBalloon(activeVid);
  });
  wrap.querySelector("#dt-run-acm")?.addEventListener("click", () => {
    handlers.runAutoCentermarks(opts.targetViewId);
  });
  wrap.querySelector<HTMLTextAreaElement>("#dt-note-txt")?.addEventListener("input", (e) => {
    handlers.update({ noteText: (e.target as HTMLTextAreaElement).value });
  });
  wrap.querySelector<HTMLInputElement>("#dt-note-fs")?.addEventListener("change", (e) => {
    handlers.update({ noteFontSize: Number((e.target as HTMLInputElement).value) || 3.5 });
  });
  wrap.querySelector("#dt-add-note")?.addEventListener("click", () => {
    const txt = wrap.querySelector<HTMLTextAreaElement>("#dt-note-txt")?.value.trim() || "技术要求";
    const fs = Number(wrap.querySelector<HTMLInputElement>("#dt-note-fs")?.value) || 3.5;
    handlers.addQuickNote(txt, fs);
  });
}

// Re-export DrawingViewInput helper to keep callers clean
export function makeDrawingViewInput(draft: ModelViewDraft, sourceKind: "part" | "assembly"): DrawingViewInput {
  return {
    kind: draft.orientation === "iso" ? "iso" : "model",
    sourceKind,
    sourceDocId: draft.sourceDocId,
    orientation: draft.orientation,
    scale: draft.scale,
    displayStyle: draft.displayStyle,
    exploded: draft.exploded,
    pos: { x: draft.posX, y: draft.posY },
    showLabel: draft.showLabel,
  };
}

// ---- Drawing GD&T / Manufacturing Symbols / Hole & Revision Table Props ----

export interface DrawingExtraToolDraft {
  gdtChar: string;
  gdtTol: number;
  gdtDia: boolean;
  gdtMod: string;
  gdtD1: string;
  gdtD2: string;
  gdtD3: string;
  datumLabel: string;
  datumFilled: boolean;
  sfKind: string;
  sfRa: string;
  sfMethod: string;
  sfLay: string;
  weldType: string;
  weldSide: string;
  weldSize: string;
  weldLength: string;
  weldAllAround: boolean;
  weldField: boolean;
  weldTail: string;
  holeTablePrefix: string;
  revZone: string;
  revCode: string;
  revDesc: string;
  revApproved: string;
}

export function defaultDrawingExtraToolDraft(): DrawingExtraToolDraft {
  return {
    gdtChar: "position",
    gdtTol: 0.05,
    gdtDia: true,
    gdtMod: "MMC",
    gdtD1: "A",
    gdtD2: "B",
    gdtD3: "",
    datumLabel: "",
    datumFilled: true,
    sfKind: "machining",
    sfRa: "1.6",
    sfMethod: "",
    sfLay: "",
    weldType: "fillet",
    weldSide: "arrow",
    weldSize: "5",
    weldLength: "",
    weldAllAround: false,
    weldField: false,
    weldTail: "TIG",
    holeTablePrefix: "A",
    revZone: "A1",
    revCode: "",
    revDesc: "设计更新",
    revApproved: "openSolid",
  };
}

export function renderDrawingExtraToolProps(
  host: HTMLElement,
  drw: DrawingSheetView,
  tool: "gdt" | "datum" | "surfaceFinish" | "weld" | "holeCallout" | "centerline" | "holeTable" | "revisionTable",
  draft: DrawingExtraToolDraft,
  handlers: {
    update(patch: Partial<DrawingExtraToolDraft>): void;
    close(): void;
    runAutoCenterlines(viewId: string): void;
    quickInsertHoleTable(viewId: string): void;
    quickInsertRevisionTable(): void;
    addRevisionRow(tableId: string, zone: string, rev: string, desc: string, approved: string): void;
  },
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const titles: Record<typeof tool, { label: string; ico: string; tip: string }> = {
    gdt: { label: "形位公差框格 (GD&T)", ico: "gdt", tip: "在图纸视图上先点击引线箭头锚点，再点击放置公差框格位置。" },
    datum: { label: "基准特征符号", ico: "datumSym", tip: "先点击基准依附边线，再点击放置基准方框位置。" },
    surfaceFinish: { label: "表面粗糙度符号", ico: "surfaceFinish", tip: "先点击目标表面锚点，再点击放置粗糙度符号。" },
    weld: { label: "焊接符号", ico: "weld", tip: "先点击焊缝锚点，再点击放置焊接基准线。" },
    holeCallout: { label: "孔标注", ico: "holeCallout", tip: "先点击视图中的圆孔边线（自动识别直径/贯通/深度/沉头），再点击放置引出文字。" },
    centerline: { label: "中心线", ico: "centerline", tip: "在视图上点击两点绘制中心线，或使用下方一键自动生成中心线。" },
    holeTable: { label: "孔表", ico: "holeTable", tip: "在视图上先点击基准原点 (0,0)，再点击表格左上角位置；或直接一键插入。" },
    revisionTable: { label: "修订表", ico: "revisionTable", tip: "点击图纸放置新修订表，或向现有修订表追加修订行。" },
  };
  const meta = titles[tool];
  const views = drw.views ?? [];
  const firstVid = views[0]?.view.id ?? "";

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon(meta.ico)} ${meta.label}</strong>
        <div class="pm-actions"><button type="button" class="pm-cancel" id="dxt-close" title="关闭">✕</button></div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-note">${meta.tip}</div>
      ${tool === "gdt" ? `
        <div class="pm-group"><div class="pm-group-hd">公差框格设置</div><div class="pm-group-body">
          <label class="pm-row"><span>几何符号</span>
            <select id="dxt-gchar">
              <option value="position" ${draft.gdtChar === "position" ? "selected" : ""}>⌖ 位置度</option>
              <option value="flatness" ${draft.gdtChar === "flatness" ? "selected" : ""}>⏥ 平面度</option>
              <option value="straightness" ${draft.gdtChar === "straightness" ? "selected" : ""}>⏤ 直线度</option>
              <option value="circularity" ${draft.gdtChar === "circularity" ? "selected" : ""}>○ 圆度</option>
              <option value="cylindricity" ${draft.gdtChar === "cylindricity" ? "selected" : ""}>⌭ 圆柱度</option>
              <option value="profile_line" ${draft.gdtChar === "profile_line" ? "selected" : ""}>⌒ 线轮廓度</option>
              <option value="profile_surface" ${draft.gdtChar === "profile_surface" ? "selected" : ""}>⌓ 面轮廓度</option>
              <option value="parallelism" ${draft.gdtChar === "parallelism" ? "selected" : ""}>∥ 平行度</option>
              <option value="perpendicularity" ${draft.gdtChar === "perpendicularity" ? "selected" : ""}>⊥ 垂直度</option>
              <option value="angularity" ${draft.gdtChar === "angularity" ? "selected" : ""}>∠ 倾斜度</option>
              <option value="concentricity" ${draft.gdtChar === "concentricity" ? "selected" : ""}>◎ 同心度</option>
              <option value="symmetry" ${draft.gdtChar === "symmetry" ? "selected" : ""}>⌯ 对称度</option>
              <option value="runout" ${draft.gdtChar === "runout" ? "selected" : ""}>↗ 圆跳动</option>
              <option value="total_runout" ${draft.gdtChar === "total_runout" ? "selected" : ""}>⌰ 全跳动</option>
            </select>
          </label>
          <label class="pm-row"><span>公差值</span><input id="dxt-gtol" type="number" step="0.01" value="${draft.gdtTol}"/></label>
          <label class="pm-row"><span>直径 Ø</span><input id="dxt-gdia" type="checkbox" ${draft.gdtDia ? "checked" : ""}/></label>
          <label class="pm-row"><span>实体状态</span>
            <select id="dxt-gmod">
              <option value="" ${!draft.gdtMod ? "selected" : ""}>无 (RFS)</option>
              <option value="MMC" ${draft.gdtMod === "MMC" ? "selected" : ""}>Ⓜ MMC</option>
              <option value="LMC" ${draft.gdtMod === "LMC" ? "selected" : ""}>Ⓛ LMC</option>
            </select>
          </label>
          <label class="pm-row"><span>基准 1 / 2 / 3</span>
            <div style="display:flex;gap:4px">
              <input id="dxt-gd1" style="width:36px" maxlength="2" value="${escapeHTML(draft.gdtD1)}" placeholder="A"/>
              <input id="dxt-gd2" style="width:36px" maxlength="2" value="${escapeHTML(draft.gdtD2)}" placeholder="B"/>
              <input id="dxt-gd3" style="width:36px" maxlength="2" value="${escapeHTML(draft.gdtD3)}" placeholder="C"/>
            </div>
          </label>
        </div></div>` : ""}

      ${tool === "datum" ? `
        <div class="pm-group"><div class="pm-group-hd">基准符号设置</div><div class="pm-group-body">
          <label class="pm-row"><span>基准字母</span><input id="dxt-dlbl" maxlength="2" value="${escapeHTML(draft.datumLabel)}" placeholder="自动 (A/B/C)"/></label>
          <label class="pm-row"><span>实心三角形</span><input id="dxt-dfill" type="checkbox" ${draft.datumFilled ? "checked" : ""}/></label>
        </div></div>` : ""}

      ${tool === "surfaceFinish" ? `
        <div class="pm-group"><div class="pm-group-hd">表面粗糙度设置</div><div class="pm-group-body">
          <label class="pm-row"><span>符号类型</span>
            <select id="dxt-sfk">
              <option value="machining" ${draft.sfKind === "machining" ? "selected" : ""}>必须去除材料 (三角)</option>
              <option value="prohibited" ${draft.sfKind === "prohibited" ? "selected" : ""}>禁止去除材料 (圆圈)</option>
              <option value="basic" ${draft.sfKind === "basic" ? "selected" : ""}>基本符号 (任意方法)</option>
            </select>
          </label>
          <label class="pm-row"><span>Ra 值 (μm)</span><input id="dxt-sfra" value="${escapeHTML(draft.sfRa)}"/></label>
          <label class="pm-row"><span>加工方法</span><input id="dxt-sfm" value="${escapeHTML(draft.sfMethod)}" placeholder="如 磨削 / CNC"/></label>
          <label class="pm-row"><span>纹理方向</span>
            <select id="dxt-sflay">
              <option value="" ${!draft.sfLay ? "selected" : ""}>无</option>
              <option value="=" ${draft.sfLay === "=" ? "selected" : ""}>= 平行</option>
              <option value="⊥" ${draft.sfLay === "⊥" ? "selected" : ""}>⊥ 垂直</option>
              <option value="X" ${draft.sfLay === "X" ? "selected" : ""}>X 交叉</option>
              <option value="M" ${draft.sfLay === "M" ? "selected" : ""}>M 多方向</option>
              <option value="C" ${draft.sfLay === "C" ? "selected" : ""}>C 同心圆</option>
              <option value="R" ${draft.sfLay === "R" ? "selected" : ""}>R 放射状</option>
            </select>
          </label>
        </div></div>` : ""}

      ${tool === "weld" ? `
        <div class="pm-group"><div class="pm-group-hd">焊接符号设置</div><div class="pm-group-body">
          <label class="pm-row"><span>焊缝类型</span>
            <select id="dxt-wt">
              <option value="fillet" ${draft.weldType === "fillet" ? "selected" : ""}>角焊缝 (Fillet)</option>
              <option value="v_groove" ${draft.weldType === "v_groove" ? "selected" : ""}>V 形坡口</option>
              <option value="bevel" ${draft.weldType === "bevel" ? "selected" : ""}>单边 V 形坡口</option>
              <option value="square" ${draft.weldType === "square" ? "selected" : ""}>I 形对接</option>
              <option value="plug" ${draft.weldType === "plug" ? "selected" : ""}>塞焊 / 槽焊</option>
              <option value="spot" ${draft.weldType === "spot" ? "selected" : ""}>点焊</option>
            </select>
          </label>
          <label class="pm-row"><span>焊接侧</span>
            <select id="dxt-ws">
              <option value="arrow" ${draft.weldSide === "arrow" ? "selected" : ""}>箭头侧</option>
              <option value="other" ${draft.weldSide === "other" ? "selected" : ""}>非箭头侧</option>
              <option value="both" ${draft.weldSide === "both" ? "selected" : ""}>双侧</option>
            </select>
          </label>
          <label class="pm-row"><span>焊脚尺寸</span><input id="dxt-wsz" value="${escapeHTML(draft.weldSize)}"/></label>
          <label class="pm-row"><span>长度</span><input id="dxt-wlen" value="${escapeHTML(draft.weldLength)}" placeholder="可选"/></label>
          <label class="pm-row"><span>周边焊 (○)</span><input id="dxt-waa" type="checkbox" ${draft.weldAllAround ? "checked" : ""}/></label>
          <label class="pm-row"><span>现场焊 (⚑)</span><input id="dxt-wfl" type="checkbox" ${draft.weldField ? "checked" : ""}/></label>
          <label class="pm-row"><span>尾部说明</span><input id="dxt-wtail" value="${escapeHTML(draft.weldTail)}" placeholder="如 TIG / CO2"/></label>
        </div></div>` : ""}

      ${tool === "centerline" ? `
        <div class="pm-group"><div class="pm-group-hd">自动中心线</div><div class="pm-group-body">
          <button type="button" class="pm-primary-btn" id="dxt-auto-cl">自动生成视图中心线</button>
        </div></div>` : ""}

      ${tool === "holeTable" ? `
        <div class="pm-group"><div class="pm-group-hd">孔表选项</div><div class="pm-group-body">
          <label class="pm-row"><span>目标视图</span>
            <select id="dxt-ht-vid">${views.map((v) => `<option value="${escapeHTML(v.view.id)}">${escapeHTML(formatDrawingViewLabel(v.view))}</option>`).join("")}</select>
          </label>
          <label class="pm-row"><span>标签前缀</span><input id="dxt-ht-pfx" maxlength="1" value="${escapeHTML(draft.holeTablePrefix)}"/></label>
          <button type="button" class="pm-primary-btn" id="dxt-quick-ht" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>按视图左下角原点一键生成孔表</button>
        </div></div>` : ""}

      ${tool === "revisionTable" ? `
        <div class="pm-group"><div class="pm-group-hd">修订表</div><div class="pm-group-body">
          <button type="button" class="pm-primary-btn" id="dxt-quick-rt">在图纸右上角插入修订表</button>
          ${(drw.revisionTables?.length ?? 0) > 0 ? `
            <div style="margin-top:8px;border-top:1px solid #d5dbe3;padding-top:6px">
              <label class="pm-row"><span>区域</span><input id="dxt-rv-z" value="${escapeHTML(draft.revZone)}"/></label>
              <label class="pm-row"><span>版本号</span><input id="dxt-rv-c" value="${escapeHTML(draft.revCode)}" placeholder="自动递增 (B/C...)"/></label>
              <label class="pm-row"><span>修订说明</span><input id="dxt-rv-d" value="${escapeHTML(draft.revDesc)}"/></label>
              <label class="pm-row"><span>批准人</span><input id="dxt-rv-a" value="${escapeHTML(draft.revApproved)}"/></label>
              <button type="button" class="pm-primary-btn" id="dxt-add-rvrow" style="margin-top:6px">追加修订行</button>
            </div>` : ""}
        </div></div>` : ""}
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#dxt-close")?.addEventListener("click", handlers.close);
  wrap.querySelector<HTMLSelectElement>("#dxt-gchar")?.addEventListener("change", (e) => handlers.update({ gdtChar: (e.target as HTMLSelectElement).value }));
  wrap.querySelector<HTMLInputElement>("#dxt-gtol")?.addEventListener("change", (e) => handlers.update({ gdtTol: parseFloat((e.target as HTMLInputElement).value) || 0.05 }));
  wrap.querySelector<HTMLInputElement>("#dxt-gdia")?.addEventListener("change", (e) => handlers.update({ gdtDia: (e.target as HTMLInputElement).checked }));
  wrap.querySelector<HTMLSelectElement>("#dxt-gmod")?.addEventListener("change", (e) => handlers.update({ gdtMod: (e.target as HTMLSelectElement).value }));
  wrap.querySelector<HTMLInputElement>("#dxt-gd1")?.addEventListener("input", (e) => handlers.update({ gdtD1: (e.target as HTMLInputElement).value.trim().toUpperCase() }));
  wrap.querySelector<HTMLInputElement>("#dxt-gd2")?.addEventListener("input", (e) => handlers.update({ gdtD2: (e.target as HTMLInputElement).value.trim().toUpperCase() }));
  wrap.querySelector<HTMLInputElement>("#dxt-gd3")?.addEventListener("input", (e) => handlers.update({ gdtD3: (e.target as HTMLInputElement).value.trim().toUpperCase() }));
  wrap.querySelector<HTMLInputElement>("#dxt-dlbl")?.addEventListener("input", (e) => handlers.update({ datumLabel: (e.target as HTMLInputElement).value.trim().toUpperCase() }));
  wrap.querySelector<HTMLInputElement>("#dxt-dfill")?.addEventListener("change", (e) => handlers.update({ datumFilled: (e.target as HTMLInputElement).checked }));
  wrap.querySelector<HTMLSelectElement>("#dxt-sfk")?.addEventListener("change", (e) => handlers.update({ sfKind: (e.target as HTMLSelectElement).value }));
  wrap.querySelector<HTMLInputElement>("#dxt-sfra")?.addEventListener("input", (e) => handlers.update({ sfRa: (e.target as HTMLInputElement).value.trim() }));
  wrap.querySelector<HTMLInputElement>("#dxt-sfm")?.addEventListener("input", (e) => handlers.update({ sfMethod: (e.target as HTMLInputElement).value.trim() }));
  wrap.querySelector<HTMLSelectElement>("#dxt-sflay")?.addEventListener("change", (e) => handlers.update({ sfLay: (e.target as HTMLSelectElement).value }));
  wrap.querySelector<HTMLSelectElement>("#dxt-wt")?.addEventListener("change", (e) => handlers.update({ weldType: (e.target as HTMLSelectElement).value }));
  wrap.querySelector<HTMLSelectElement>("#dxt-ws")?.addEventListener("change", (e) => handlers.update({ weldSide: (e.target as HTMLSelectElement).value }));
  wrap.querySelector<HTMLInputElement>("#dxt-wsz")?.addEventListener("input", (e) => handlers.update({ weldSize: (e.target as HTMLInputElement).value.trim() }));
  wrap.querySelector<HTMLInputElement>("#dxt-wlen")?.addEventListener("input", (e) => handlers.update({ weldLength: (e.target as HTMLInputElement).value.trim() }));
  wrap.querySelector<HTMLInputElement>("#dxt-waa")?.addEventListener("change", (e) => handlers.update({ weldAllAround: (e.target as HTMLInputElement).checked }));
  wrap.querySelector<HTMLInputElement>("#dxt-wfl")?.addEventListener("change", (e) => handlers.update({ weldField: (e.target as HTMLInputElement).checked }));
  wrap.querySelector<HTMLInputElement>("#dxt-wtail")?.addEventListener("input", (e) => handlers.update({ weldTail: (e.target as HTMLInputElement).value.trim() }));
  wrap.querySelector<HTMLInputElement>("#dxt-ht-pfx")?.addEventListener("input", (e) => handlers.update({ holeTablePrefix: (e.target as HTMLInputElement).value.trim().toUpperCase() || "A" }));
  wrap.querySelector("#dxt-auto-cl")?.addEventListener("click", () => handlers.runAutoCenterlines(""));
  wrap.querySelector("#dxt-quick-ht")?.addEventListener("click", () => {
    const vid = wrap.querySelector<HTMLSelectElement>("#dxt-ht-vid")?.value || firstVid;
    if (vid) handlers.quickInsertHoleTable(vid);
  });
  wrap.querySelector("#dxt-quick-rt")?.addEventListener("click", () => handlers.quickInsertRevisionTable());
  wrap.querySelector("#dxt-add-rvrow")?.addEventListener("click", () => {
    const tid = drw.revisionTables?.[0]?.id ?? "";
    handlers.addRevisionRow(
      tid,
      wrap.querySelector<HTMLInputElement>("#dxt-rv-z")?.value.trim() || "A1",
      wrap.querySelector<HTMLInputElement>("#dxt-rv-c")?.value.trim() || "",
      wrap.querySelector<HTMLInputElement>("#dxt-rv-d")?.value.trim() || "设计更新",
      wrap.querySelector<HTMLInputElement>("#dxt-rv-a")?.value.trim() || "openSolid",
    );
  });
}
