import type {
  BOMTable,
  DocTabSummary,
  DrawingSheetInput,
  DrawingSheetView,
  DrawingViewInput,
  DrawingViewSummary,
  TitleBlock,
  Vec2, // W2-E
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
    const modeTag = v.sectionLine.mode === "offset" ? "阶梯剖面" : v.sectionLine.mode === "half" ? "半剖视图" : v.sectionLine.mode === "aligned" ? "旋转剖视" : "剖面视图";
    return `${modeTag} ${v.sectionLine.label}-${v.sectionLine.label}`;
  }
  if (v.kind === "detail" && v.detailCircle) {
    return `局部视图 ${v.detailCircle.label}`;
  }
  if (v.kind === "auxiliary" && v.ext?.auxiliary) { // W2-E
    return `辅助视图 ${v.ext.auxiliary.label}`;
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
  deleteCutListTable?(id: string): void; // W3-A: Weldments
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
    // W3-A: Weldment Cut List Tables
    for (const ct of drw.cutListTables ?? []) {
      const lbl = `焊件切割清单 (${ct.rows.length} 项)`;
      if (filter && !lbl.toLowerCase().includes(filter)) continue;
      addRow({
        depth: 2,
        key: `cutListTable:${ct.id}`,
        kind: "cutListTable",
        id: ct.id,
        iconName: "cutListTable",
        label: lbl,
        selected: opts.selectedKind === "cutListTable" && opts.selectedId === ct.id,
        onContext(x, y) {
          showContextMenu([{ id: "delete", label: "删除切割清单", icon: "trash", danger: true }], x, y, () => handlers.deleteCutListTable?.(ct.id));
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

// --- W2-E: Advanced Drawing Views & Detailing PropertyManagers ---

export type DrawingViewsExtTool =
  | "auxiliary"
  | "sectionOffset"
  | "sectionHalf"
  | "sectionAligned"
  | "breakView"
  | "brokenOut"
  | "cropView"
  | "altPos"
  | "tangentEdges"
  | "areaHatch"
  | "ordinateDim"
  | "chamferDim"
  | "importModelItems";

export interface DrawingViewsExtHandlers {
  close(): void;
  addAuxiliary(parentViewId: string, label: string, start: Vec2, end: Vec2, flip: boolean, scale: number): void;
  addExtSection(parentViewId: string, mode: "offset" | "half" | "aligned", label: string, pts: Vec2[], flip: boolean): void;
  setBreak(viewId: string, style: string, gap: number, axis: string, from: number, to: number): void;
  clearBreak(viewId: string): void;
  addBrokenOut(viewId: string, depth: number, spline: boolean, pts: Vec2[]): void;
  removeBrokenOut(viewId: string): void;
  setCrop(viewId: string, shape: "circle" | "polygon", cx: number, cy: number, radius: number, pts: Vec2[]): void;
  clearCrop(viewId: string): void;
  addAltPos(viewId: string, name: string, dx: number, dy: number, dz: number, rotDeg: number, exploded: boolean): void;
  removeAltPos(viewId: string): void;
  setTangentEdges(viewId: string, mode: "visible" | "phantom" | "removed"): void;
  addHatch(viewId: string, pattern: string, scale: number, angle: number, color: string, pts: Vec2[]): void;
  deleteHatch(id: string): void;
  addOrdinate(viewId: string, axis: "horizontal" | "vertical", origin: Vec2, pts: Vec2[], precision: number): void;
  deleteOrdinate(id: string): void;
  addChamfer(viewId: string, p1: Vec2, p2: Vec2, textPos: Vec2, distance: number, angle: number, format: string): void;
  deleteChamfer(id: string): void;
  importModelItems(viewId: string): void;
}

function parsePointsList(raw: string): Vec2[] {
  const out: Vec2[] = [];
  for (const seg of raw.split(/[;\n]+/)) {
    const [x, y] = seg.trim().split(/[,\s]+/).map(Number);
    if (x !== undefined && y !== undefined && Number.isFinite(x) && Number.isFinite(y)) {
      out.push({ x, y });
    }
  }
  return out;
}

export function renderDrawingViewsExtPM(
  host: HTMLElement,
  drw: DrawingSheetView,
  tool: DrawingViewsExtTool,
  selectedViewId: string,
  handlers: DrawingViewsExtHandlers,
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const views = drw.views ?? [];
  const defaultVid = views.some((v) => v.view.id === selectedViewId) ? selectedViewId : (views[0]?.view.id ?? "");
  const curView = views.find((v) => v.view.id === defaultVid);
  const cx = Math.round(curView?.view.pos.x ?? 120);
  const cy = Math.round(curView?.view.pos.y ?? 160);

  const metaMap: Record<DrawingViewsExtTool, { title: string; ico: string; tip: string }> = {
    auxiliary: { title: "辅助视图", ico: "projectedView", tip: "在父视图上点击倾斜参考边的两个端点，或在下方输入端点坐标创建正交辅助视图。" },
    sectionOffset: { title: "阶梯剖视图", ico: "section", tip: "按多段折线（阶梯）剖切父视图并生成剖面线。" },
    sectionHalf: { title: "半剖视图", ico: "section", tip: "剖切零件一半并保留另一半外部轮廓，中间以中心线分隔。" },
    sectionAligned: { title: "旋转剖视图", ico: "section", tip: "沿两条相交剖切面剖切并将第二段旋转展开到同一投影面。" },
    breakView: { title: "断开视图", ico: "trim", tip: "对细长零件添加水平或竖直断开间隙，视觉缩短同时严格保持真实模型尺寸。" },
    brokenOut: { title: "局部剖视图", ico: "section", tip: "在视图上以闭合样条/多边形按指定深度切除前景材料并填充剖面线。" },
    cropView: { title: "剪裁视图", ico: "zoomArea", tip: "仅保留视图中圆形或多边形剪裁边界以内的区域，可随时移除剪裁。" },
    altPos: { title: "交替位置视图", ico: "drawingView", tip: "以细双点画线在现有视图上叠加零件或装配体的第二位置/姿态。" },
    tangentEdges: { title: "相切边显示", ico: "eye", tip: "设置所选视图中圆角等相切边的显示样式：实线、双点画线或隐藏。" },
    areaHatch: { title: "区域剖面线 / 填充", ico: "section", tip: "在视图区域或闭合多边形边界内填充 ANSI/ISO 剖面线或纯色。" },
    ordinateDim: { title: "坐标尺寸", ico: "dimension", tip: "在视图上点击 0.00 基准原点与测量点，或输入点列生成水平/竖直坐标尺寸。" },
    chamferDim: { title: "倒角尺寸", ico: "chamfer", tip: "点击倒角边两端点或输入尺寸生成 2 × 45° / C2 格式倒角标注。" },
    importModelItems: { title: "模型项目", ico: "dimension", tip: "一键从关联零件 (.osd) 导入草图驱动尺寸及拉伸/孔/圆角/倒角参数（自动去重）。" },
  };
  const meta = metaMap[tool];
  const viewOpts = views.map((v) =>
    `<option value="${escapeHTML(v.view.id)}" ${v.view.id === defaultVid ? "selected" : ""}>${escapeHTML(formatDrawingViewLabel(v.view))}</option>`
  ).join("");
  const curTangent = curView?.view.ext?.tangentEdges || "visible";

  let body = "";
  if (tool === "auxiliary") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">参考边设置</div><div class="pm-group-body">
        <label class="pm-row"><span>父视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>标签</span><input id="w2e-lbl" maxlength="2" placeholder="自动 (A/B)"/></label>
        <label class="pm-row"><span>起点 (mm)</span><div style="display:flex;gap:4px"><input id="w2e-x1" type="number" value="${cx - 15}" style="width:56px"/><input id="w2e-y1" type="number" value="${cy - 10}" style="width:56px"/></div></label>
        <label class="pm-row"><span>终点 (mm)</span><div style="display:flex;gap:4px"><input id="w2e-x2" type="number" value="${cx + 15}" style="width:56px"/><input id="w2e-y2" type="number" value="${cy + 15}" style="width:56px"/></div></label>
        <label class="pm-row"><span>反向观察</span><input id="w2e-flip" type="checkbox"/></label>
        <label class="pm-row"><span>比例 (0=继承)</span><input id="w2e-scale" type="number" step="0.1" value="0"/></label>
        <button type="button" class="pm-primary-btn" id="w2e-apply" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>生成辅助视图</button>
      </div></div>`;
  } else if (tool === "sectionOffset" || tool === "sectionHalf" || tool === "sectionAligned") {
    const defPts = tool === "sectionOffset"
      ? `${cx - 20},${cy - 22}; ${cx - 20},${cy}; ${cx + 15},${cy}; ${cx + 15},${cy + 22}`
      : tool === "sectionHalf"
        ? `${cx},${cy - 22}; ${cx},${cy}; ${cx + 22},${cy}`
        : `${cx},${cy - 22}; ${cx},${cy}; ${cx + 18},${cy + 18}`;
    body = `
      <div class="pm-group"><div class="pm-group-hd">剖切路径 (图纸 mm)</div><div class="pm-group-body">
        <label class="pm-row"><span>父视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>剖面代号</span><input id="w2e-lbl" maxlength="2" value="A"/></label>
        <label class="pm-row"><span>折线顶点</span><textarea id="w2e-pts" rows="3" style="width:100%;font-size:11px">${defPts}</textarea></label>
        <label class="pm-row"><span>反向观察</span><input id="w2e-flip" type="checkbox"/></label>
        <button type="button" class="pm-primary-btn" id="w2e-apply" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>生成${meta.title}</button>
      </div></div>`;
  } else if (tool === "breakView") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">断开参数</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>断开方向</span><select id="w2e-axis"><option value="x">竖直断开线（水平缩短）</option><option value="y">水平断开线（竖直缩短）</option></select></label>
        <label class="pm-row"><span>断开线样式</span><select id="w2e-style"><option value="zigzag">锯齿折线 (Zigzag)</option><option value="small_zigzag">小锯齿 (Small Zigzag)</option><option value="curve">曲线波浪 (Curve)</option><option value="straight">直线 (Straight)</option></select></label>
        <label class="pm-row"><span>间隙宽度 (mm)</span><input id="w2e-gap" type="number" step="0.5" value="5"/></label>
        <label class="pm-row"><span>断开范围 (模型mm)</span><div style="display:flex;gap:4px"><input id="w2e-from" type="number" value="-20" style="width:56px"/><input id="w2e-to" type="number" value="20" style="width:56px"/></div></label>
        <div style="display:flex;gap:6px;margin-top:6px">
          <button type="button" class="pm-primary-btn" id="w2e-apply" ${views.length === 0 ? "disabled" : ""}>应用断开</button>
          <button type="button" class="pm-btn" id="w2e-clear" ${views.length === 0 ? "disabled" : ""}>取消断开</button>
        </div>
      </div></div>`;
  } else if (tool === "brokenOut") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">局部剖视参数</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>剖切深度 (mm)</span><input id="w2e-depth" type="number" step="1" value="10"/></label>
        <label class="pm-row"><span>平滑样条边界</span><input id="w2e-spline" type="checkbox" checked/></label>
        <label class="pm-row"><span>局部边界 (视图相对mm)</span><textarea id="w2e-pts" rows="3" style="width:100%;font-size:11px">-15,-12; 15,-12; 15,12; -15,12</textarea></label>
        <div style="display:flex;gap:6px;margin-top:6px">
          <button type="button" class="pm-primary-btn" id="w2e-apply" ${views.length === 0 ? "disabled" : ""}>应用局部剖视</button>
          <button type="button" class="pm-btn" id="w2e-clear" ${views.length === 0 ? "disabled" : ""}>移除局部剖</button>
        </div>
      </div></div>`;
  } else if (tool === "cropView") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">剪裁边界设置</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>剪裁形状</span><select id="w2e-shape"><option value="circle">圆形边界</option><option value="polygon">多边形边界</option></select></label>
        <label class="pm-row"><span>圆心相对坐标</span><div style="display:flex;gap:4px"><input id="w2e-cx" type="number" value="0" style="width:56px"/><input id="w2e-cy" type="number" value="0" style="width:56px"/></div></label>
        <label class="pm-row"><span>圆形半径 (模型mm)</span><input id="w2e-r" type="number" step="1" value="25"/></label>
        <label class="pm-row"><span>多边形顶点</span><textarea id="w2e-pts" rows="2" style="width:100%;font-size:11px">-20,-15; 20,-15; 20,15; -20,15</textarea></label>
        <div style="display:flex;gap:6px;margin-top:6px">
          <button type="button" class="pm-primary-btn" id="w2e-apply" ${views.length === 0 ? "disabled" : ""}>应用剪裁</button>
          <button type="button" class="pm-btn" id="w2e-clear" ${views.length === 0 ? "disabled" : ""}>移除剪裁</button>
        </div>
      </div></div>`;
  } else if (tool === "altPos") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">交替位置姿态</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>名称</span><input id="w2e-name" value="极限位置"/></label>
        <label class="pm-row"><span>平移 X/Y/Z (mm)</span><div style="display:flex;gap:3px"><input id="w2e-dx" type="number" value="15" style="width:42px"/><input id="w2e-dy" type="number" value="0" style="width:42px"/><input id="w2e-dz" type="number" value="0" style="width:42px"/></div></label>
        <label class="pm-row"><span>绕 Z 旋转 (°)</span><input id="w2e-rot" type="number" value="0"/></label>
        <label class="pm-row"><span>使用装配体爆炸姿态</span><input id="w2e-exp" type="checkbox"/></label>
        <div style="display:flex;gap:6px;margin-top:6px">
          <button type="button" class="pm-primary-btn" id="w2e-apply" ${views.length === 0 ? "disabled" : ""}>叠加交替位置</button>
          <button type="button" class="pm-btn" id="w2e-clear" ${views.length === 0 ? "disabled" : ""}>移除交替位置</button>
        </div>
      </div></div>`;
  } else if (tool === "tangentEdges") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">相切边显示模式</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>显示样式</span><select id="w2e-tmode">
          <option value="visible" ${curTangent === "visible" ? "selected" : ""}>相切边可见（实线）</option>
          <option value="phantom" ${curTangent === "phantom" ? "selected" : ""}>带字体的相切边（细双点画线）</option>
          <option value="removed" ${curTangent === "removed" ? "selected" : ""}>移除相切边（隐藏）</option>
        </select></label>
        <button type="button" class="pm-primary-btn" id="w2e-apply" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>应用相切边设置</button>
      </div></div>`;
  } else if (tool === "areaHatch") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">剖面线 / 填充设置</div><div class="pm-group-body">
        <label class="pm-row"><span>关联视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>图案</span><select id="w2e-pat">
          <option value="steel">ANSI31 钢材斜线</option>
          <option value="aluminum">ANSI38 铝材双线</option>
          <option value="crosshatch">交叉剖面线 (Crosshatch)</option>
          <option value="iso">ISO 通用剖面线</option>
          <option value="solid">实体纯色填充 (Solid)</option>
        </select></label>
        <label class="pm-row"><span>比例</span><input id="w2e-scale" type="number" step="0.2" value="1"/></label>
        <label class="pm-row"><span>角度 (°)</span><input id="w2e-ang" type="number" value="45"/></label>
        <label class="pm-row"><span>颜色</span><input id="w2e-col" type="color" value="#64748b"/></label>
        <label class="pm-row"><span>多边形边界 (留空=视图范围)</span><textarea id="w2e-pts" rows="2" style="width:100%;font-size:11px" placeholder="${cx - 12},${cy - 10}; ${cx + 12},${cy - 10}; ${cx + 12},${cy + 10}; ${cx - 12},${cy + 10}"></textarea></label>
        <button type="button" class="pm-primary-btn" id="w2e-apply" style="margin-top:6px">添加区域剖面线</button>
        ${(drw.hatches?.length ?? 0) > 0 ? `<div style="margin-top:6px">${drw.hatches.map((h) => `<div style="display:flex;justify-content:space-between;font-size:11px;padding:2px 0"><span>${escapeHTML(h.id)} (${escapeHTML(h.pattern)})</span><button type="button" class="pm-btn" data-del-hat="${escapeHTML(h.id)}">删</button></div>`).join("")}</div>` : ""}
      </div></div>`;
  } else if (tool === "ordinateDim") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">坐标尺寸设置</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>方向</span><select id="w2e-axis"><option value="horizontal">水平坐标尺寸 (X)</option><option value="vertical">竖直坐标尺寸 (Y)</option></select></label>
        <label class="pm-row"><span>0.00 原点 (mm)</span><div style="display:flex;gap:4px"><input id="w2e-ox" type="number" value="${cx - 25}" style="width:56px"/><input id="w2e-oy" type="number" value="${cy - 15}" style="width:56px"/></div></label>
        <label class="pm-row"><span>测量点 (图纸 mm)</span><textarea id="w2e-pts" rows="2" style="width:100%;font-size:11px">${cx},${cy - 15}; ${cx + 25},${cy - 15}</textarea></label>
        <label class="pm-row"><span>小数位数</span><input id="w2e-prec" type="number" min="0" max="4" value="2"/></label>
        <button type="button" class="pm-primary-btn" id="w2e-apply" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>生成坐标尺寸</button>
        ${(drw.ordinateDims?.length ?? 0) > 0 ? `<div style="margin-top:6px">${drw.ordinateDims.map((od) => `<div style="display:flex;justify-content:space-between;font-size:11px;padding:2px 0"><span>${escapeHTML(od.id)} (${od.axis === "vertical" ? "Y" : "X"})</span><button type="button" class="pm-btn" data-del-ord="${escapeHTML(od.id)}">删</button></div>`).join("")}</div>` : ""}
      </div></div>`;
  } else if (tool === "chamferDim") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">倒角尺寸设置</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid">${viewOpts}</select></label>
        <label class="pm-row"><span>标注格式</span><select id="w2e-fmt"><option value="dxa">距离 × 角度 (2 × 45°)</option><option value="c">C 标注 (C2)</option><option value="dxd">距离 × 距离 (2 × 2)</option></select></label>
        <label class="pm-row"><span>倒角距离 (0=自动测量)</span><input id="w2e-dist" type="number" step="0.5" value="2"/></label>
        <label class="pm-row"><span>倒角角度 (°)</span><input id="w2e-ang" type="number" value="45"/></label>
        <label class="pm-row"><span>边起点 (mm)</span><div style="display:flex;gap:4px"><input id="w2e-x1" type="number" value="${cx + 18}" style="width:56px"/><input id="w2e-y1" type="number" value="${cy + 15}" style="width:56px"/></div></label>
        <label class="pm-row"><span>边终点 (mm)</span><div style="display:flex;gap:4px"><input id="w2e-x2" type="number" value="${cx + 20}" style="width:56px"/><input id="w2e-y2" type="number" value="${cy + 13}" style="width:56px"/></div></label>
        <button type="button" class="pm-primary-btn" id="w2e-apply" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>放置倒角尺寸</button>
        ${(drw.chamferDims?.length ?? 0) > 0 ? `<div style="margin-top:6px">${drw.chamferDims.map((cd) => `<div style="display:flex;justify-content:space-between;font-size:11px;padding:2px 0"><span>${escapeHTML(cd.text || cd.id)}</span><button type="button" class="pm-btn" data-del-chm="${escapeHTML(cd.id)}">删</button></div>`).join("")}</div>` : ""}
      </div></div>`;
  } else if (tool === "importModelItems") {
    body = `
      <div class="pm-group"><div class="pm-group-hd">导入范围</div><div class="pm-group-body">
        <label class="pm-row"><span>目标视图</span><select id="w2e-vid"><option value="">全部零件视图（推荐）</option>${viewOpts}</select></label>
        <button type="button" class="pm-primary-btn" id="w2e-apply" style="margin-top:6px" ${views.length === 0 ? "disabled" : ""}>一键导入模型项目</button>
      </div></div>`;
  }

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon(meta.ico)} ${meta.title}</strong>
        <div class="pm-actions"><button type="button" class="pm-cancel" id="w2e-close" title="关闭">✕</button></div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-note">${meta.tip}</div>
      ${body}
    </div>`;

  host.appendChild(wrap);
  const val = (sel: string) => wrap.querySelector<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>(sel)?.value ?? "";
  const num = (sel: string, fb = 0) => { const n = Number.parseFloat(val(sel)); return Number.isFinite(n) ? n : fb; };
  const chk = (sel: string) => wrap.querySelector<HTMLInputElement>(sel)?.checked ?? false;

  wrap.querySelector("#w2e-close")?.addEventListener("click", handlers.close);
  wrap.querySelector("#w2e-apply")?.addEventListener("click", () => {
    const vid = val("#w2e-vid") || defaultVid;
    if (tool === "auxiliary") {
      handlers.addAuxiliary(vid, val("#w2e-lbl").trim().toUpperCase(), { x: num("#w2e-x1"), y: num("#w2e-y1") }, { x: num("#w2e-x2"), y: num("#w2e-y2") }, chk("#w2e-flip"), num("#w2e-scale", 0));
    } else if (tool === "sectionOffset" || tool === "sectionHalf" || tool === "sectionAligned") {
      const mode = tool === "sectionOffset" ? "offset" : tool === "sectionHalf" ? "half" : "aligned";
      handlers.addExtSection(vid, mode, val("#w2e-lbl").trim().toUpperCase() || "A", parsePointsList(val("#w2e-pts")), chk("#w2e-flip"));
    } else if (tool === "breakView") {
      handlers.setBreak(vid, val("#w2e-style") || "zigzag", num("#w2e-gap", 5), val("#w2e-axis") || "x", num("#w2e-from", -20), num("#w2e-to", 20));
    } else if (tool === "brokenOut") {
      handlers.addBrokenOut(vid, num("#w2e-depth", 10), chk("#w2e-spline"), parsePointsList(val("#w2e-pts")));
    } else if (tool === "cropView") {
      const shape = val("#w2e-shape") === "polygon" ? "polygon" : "circle";
      handlers.setCrop(vid, shape, num("#w2e-cx", 0), num("#w2e-cy", 0), num("#w2e-r", 25), parsePointsList(val("#w2e-pts")));
    } else if (tool === "altPos") {
      handlers.addAltPos(vid, val("#w2e-name").trim() || "交替位置", num("#w2e-dx", 0), num("#w2e-dy", 0), num("#w2e-dz", 0), num("#w2e-rot", 0), chk("#w2e-exp"));
    } else if (tool === "tangentEdges") {
      const m = val("#w2e-tmode");
      handlers.setTangentEdges(vid, m === "phantom" ? "phantom" : m === "removed" ? "removed" : "visible");
    } else if (tool === "areaHatch") {
      handlers.addHatch(vid, val("#w2e-pat") || "steel", num("#w2e-scale", 1), num("#w2e-ang", 45), val("#w2e-col") || "#64748b", parsePointsList(val("#w2e-pts")));
    } else if (tool === "ordinateDim") {
      handlers.addOrdinate(vid, val("#w2e-axis") === "vertical" ? "vertical" : "horizontal", { x: num("#w2e-ox"), y: num("#w2e-oy") }, parsePointsList(val("#w2e-pts")), Math.max(0, Math.round(num("#w2e-prec", 2))));
    } else if (tool === "chamferDim") {
      const p1 = { x: num("#w2e-x1"), y: num("#w2e-y1") };
      const p2 = { x: num("#w2e-x2"), y: num("#w2e-y2") };
      handlers.addChamfer(vid, p1, p2, { x: Math.max(p1.x, p2.x) + 14, y: Math.max(p1.y, p2.y) + 10 }, num("#w2e-dist", 0), num("#w2e-ang", 45), val("#w2e-fmt") || "dxa");
    } else if (tool === "importModelItems") {
      handlers.importModelItems(val("#w2e-vid"));
    }
  });
  wrap.querySelector("#w2e-clear")?.addEventListener("click", () => {
    const vid = val("#w2e-vid") || defaultVid;
    if (tool === "breakView") handlers.clearBreak(vid);
    else if (tool === "brokenOut") handlers.removeBrokenOut(vid);
    else if (tool === "cropView") handlers.clearCrop(vid);
    else if (tool === "altPos") handlers.removeAltPos(vid);
  });
  wrap.querySelectorAll<HTMLButtonElement>("[data-del-hat]").forEach((btn) =>
    btn.addEventListener("click", () => handlers.deleteHatch(btn.dataset.delHat!)),
  );
  wrap.querySelectorAll<HTMLButtonElement>("[data-del-ord]").forEach((btn) =>
    btn.addEventListener("click", () => handlers.deleteOrdinate(btn.dataset.delOrd!)),
  );
  wrap.querySelectorAll<HTMLButtonElement>("[data-del-chm]").forEach((btn) =>
    btn.addEventListener("click", () => handlers.deleteChamfer(btn.dataset.delChm!)),
  );
}
