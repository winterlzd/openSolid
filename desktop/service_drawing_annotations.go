package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// AddDrawingGDT adds a 2D ISO/ASME Geometric Tolerance Feature Control Frame to the active drawing sheet.
func (s *Solid) AddDrawingGDT(in cad.DrawingGDT) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加形位公差")
	g := in
	g.ID = t.drwDoc.NewID("gdt")
	g.Characteristic = cad.NormalizeGDTCharacteristic(g.Characteristic)
	if g.Tolerance <= 0 {
		g.Tolerance = 0.05
	}
	g.MaterialCondition = strings.ToUpper(strings.TrimSpace(g.MaterialCondition))
	g.Datum1 = strings.ToUpper(strings.TrimSpace(g.Datum1))
	g.Datum1Mod = strings.ToUpper(strings.TrimSpace(g.Datum1Mod))
	g.Datum2 = strings.ToUpper(strings.TrimSpace(g.Datum2))
	g.Datum2Mod = strings.ToUpper(strings.TrimSpace(g.Datum2Mod))
	g.Datum3 = strings.ToUpper(strings.TrimSpace(g.Datum3))
	g.Datum3Mod = strings.ToUpper(strings.TrimSpace(g.Datum3Mod))
	sh.GDTs = append(sh.GDTs, &g)
	t.created = g.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加形位公差 " + cad.GDTNameZH(g.Characteristic)
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingGDT removes a GD&T feature control frame by ID.
func (s *Solid) DeleteDrawingGDT(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, g := range sh.GDTs {
		if g != nil && g.ID == id {
			t.pushUndo("删除形位公差")
			sh.GDTs = append(sh.GDTs[:i], sh.GDTs[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除形位公差"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到形位公差：%s", id)
}

// AddDrawingDatum adds a 2D Datum Feature Symbol (filled/open triangle + boxed letter) to the sheet.
func (s *Solid) AddDrawingDatum(in cad.DrawingDatum) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加基准特征符号")
	dt := in
	dt.ID = t.drwDoc.NewID("dtm")
	dt.Label = strings.ToUpper(strings.TrimSpace(dt.Label))
	if dt.Label == "" {
		// Auto-pick next available letter A, B, C...
		used := map[string]bool{}
		for _, ex := range sh.Datums {
			if ex != nil {
				used[strings.ToUpper(ex.Label)] = true
			}
		}
		const letters = "ABCDEFGHJKLMNPRSTUVWXYZ"
		dt.Label = "A"
		for i := 0; i < len(letters); i++ {
			cand := string(letters[i])
			if !used[cand] {
				dt.Label = cand
				break
			}
		}
	}
	if dt.Pos.Dist(dt.Anchor) < 4 {
		dt.Pos = dt.Anchor.Add(cad.V2(0, 12))
	}
	sh.Datums = append(sh.Datums, &dt)
	t.created = dt.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加基准特征 " + dt.Label
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingDatum removes a 2D Datum Feature Symbol by ID.
func (s *Solid) DeleteDrawingDatum(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, dt := range sh.Datums {
		if dt != nil && dt.ID == id {
			t.pushUndo("删除基准特征符号")
			sh.Datums = append(sh.Datums[:i], sh.Datums[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除基准特征 " + dt.Label
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到基准特征：%s", id)
}

// AddDrawingSurfaceFinish adds an ISO 1302 Surface Finish / Roughness symbol to the sheet.
func (s *Solid) AddDrawingSurfaceFinish(in cad.DrawingSurfaceFinish) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加表面粗糙度符号")
	sf := in
	sf.ID = t.drwDoc.NewID("sf")
	switch strings.ToLower(strings.TrimSpace(sf.Kind)) {
	case "machining", "prohibited", "basic":
		sf.Kind = strings.ToLower(strings.TrimSpace(sf.Kind))
	default:
		sf.Kind = "machining"
	}
	if sf.Ra == "" && sf.Rz == "" {
		sf.Ra = "1.6"
	}
	sh.SurfaceFinishes = append(sh.SurfaceFinishes, &sf)
	t.created = sf.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加表面粗糙度符号"
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingSurfaceFinish removes a Surface Finish symbol by ID.
func (s *Solid) DeleteDrawingSurfaceFinish(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, sf := range sh.SurfaceFinishes {
		if sf != nil && sf.ID == id {
			t.pushUndo("删除表面粗糙度符号")
			sh.SurfaceFinishes = append(sh.SurfaceFinishes[:i], sh.SurfaceFinishes[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除表面粗糙度符号"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到表面粗糙度符号：%s", id)
}

// AddDrawingWeld adds an ISO 2553 / AWS Weld Symbol to the sheet.
func (s *Solid) AddDrawingWeld(in cad.DrawingWeld) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加焊接符号")
	w := in
	w.ID = t.drwDoc.NewID("wld")
	if strings.TrimSpace(w.WeldType) == "" {
		w.WeldType = "fillet"
	}
	if strings.TrimSpace(w.Side) == "" {
		w.Side = "arrow"
	}
	if w.Elbow.Len() < 1e-6 {
		w.Elbow = w.Anchor.Add(cad.V2(12, 12))
	}
	if w.Pos.Dist(w.Elbow) < 10 {
		w.Pos = w.Elbow.Add(cad.V2(22, 0))
	}
	sh.Welds = append(sh.Welds, &w)
	t.created = w.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加焊接符号"
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingWeld removes a Weld Symbol by ID.
func (s *Solid) DeleteDrawingWeld(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, w := range sh.Welds {
		if w != nil && w.ID == id {
			t.pushUndo("删除焊接符号")
			sh.Welds = append(sh.Welds[:i], sh.Welds[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除焊接符号"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到焊接符号：%s", id)
}

// AddDrawingHoleCallout creates a SolidWorks Hole Callout. If Diameter <= 0 and OverrideText == "",
// it automatically snaps to the circular hole near in.Anchor (or in.Center) and extracts hole specs from the source part.
func (s *Solid) AddDrawingHoleCallout(in cad.DrawingHoleCallout) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	var hc *cad.DrawingHoleCallout
	if in.Diameter <= 0 && strings.TrimSpace(in.OverrideText) == "" {
		click := in.Anchor
		if click.Len() < 1e-6 {
			click = in.Center
		}
		extracted, xerr := cad.AutoExtractHoleCallout(t.drwDoc, sh, in.ViewID, click, in.TextPos, t.drwBuild, s.ws)
		if xerr != nil {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, xerr
		}
		hc = extracted
	} else {
		cp := in
		cp.ID = t.drwDoc.NewID("hc")
		if cp.Elbow.Len() < 1e-6 {
			cp.Elbow = cad.V2(cp.TextPos.X-4, cp.TextPos.Y)
		}
		cp.Text = cad.FormatHoleCalloutText(&cp)
		hc = &cp
	}
	t.pushUndo("添加孔标注")
	sh.HoleCallouts = append(sh.HoleCallouts, hc)
	t.created = hc.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加孔标注 " + hc.Text
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingHoleCallout removes a Hole Callout by ID.
func (s *Solid) DeleteDrawingHoleCallout(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, hc := range sh.HoleCallouts {
		if hc != nil && hc.ID == id {
			t.pushUndo("删除孔标注")
			sh.HoleCallouts = append(sh.HoleCallouts[:i], sh.HoleCallouts[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除孔标注"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到孔标注：%s", id)
}

// AddDrawingCenterline adds a manual 2D centerline segment to the sheet.
func (s *Solid) AddDrawingCenterline(in cad.DrawingCenterline) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if in.P1.Dist(in.P2) < 1e-3 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("中心线长度过短")
	}
	t.pushUndo("添加中心线")
	cl := in
	cl.ID = t.drwDoc.NewID("cl")
	sh.Centerlines = append(sh.Centerlines, &cl)
	t.created = cl.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加中心线"
	return s.unlockAndNotify(false), nil
}

// AutoDrawingCenterlines automatically detects cylindrical/symmetric parallel outlines and inserts centerlines.
func (s *Solid) AutoDrawingCenterlines(viewID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	t.pushUndo("自动添加中心线")
	created := cad.AutoGenerateCenterlines(t.drwDoc, sh, viewID, t.drwBuild)
	t.created = ""
	if len(created) > 0 {
		t.created = created[0].ID
	}
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已自动生成 %d 条中心线", len(created))
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingCenterline removes a centerline by ID.
func (s *Solid) DeleteDrawingCenterline(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, cl := range sh.Centerlines {
		if cl != nil && cl.ID == id {
			t.pushUndo("删除中心线")
			sh.Centerlines = append(sh.Centerlines[:i], sh.Centerlines[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除中心线"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到中心线：%s", id)
}

// AddDrawingHoleTable generates a SolidWorks Hole Table for viewID relative to datum origin.
func (s *Solid) AddDrawingHoleTable(viewID string, origin, pos cad.Vec2, tagPrefix string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	ht, herr := cad.GenerateHoleTable(t.drwDoc, sh, viewID, origin, pos, tagPrefix, t.drwBuild, s.ws)
	if herr != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, herr
	}
	t.pushUndo("插入孔表")
	sh.HoleTables = append(sh.HoleTables, ht)
	t.created = ht.ID
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已插入孔表（%d 个孔）", len(ht.Rows))
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingHoleTable removes a Hole Table by ID.
func (s *Solid) DeleteDrawingHoleTable(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, ht := range sh.HoleTables {
		if ht != nil && ht.ID == id {
			t.pushUndo("删除孔表")
			sh.HoleTables = append(sh.HoleTables[:i], sh.HoleTables[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除孔表"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到孔表：%s", id)
}

// AddDrawingRevisionTable inserts a SolidWorks Revision Table on the active sheet.
func (s *Solid) AddDrawingRevisionTable(pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("插入修订表")
	rt := cad.NewDrawingRevisionTable(t.drwDoc, sh, pos)
	sh.RevisionTables = append(sh.RevisionTables, rt)
	t.created = rt.ID
	t.syncDirty()
	t.rev++
	t.last = "已插入修订表"
	return s.unlockAndNotify(false), nil
}

// AddDrawingRevisionRow appends a new revision row to tableID (or the first revision table on the sheet).
func (s *Solid) AddDrawingRevisionRow(tableID string, row cad.RevisionTableRow) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	var target *cad.DrawingRevisionTable
	for _, rt := range sh.RevisionTables {
		if rt != nil && (tableID == "" || rt.ID == tableID) {
			target = rt
			break
		}
	}
	if target == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到修订表")
	}
	t.pushUndo("添加修订行")
	if strings.TrimSpace(row.Rev) == "" {
		// Increment revision letter (A -> B -> C...)
		next := "A"
		if len(target.Rows) > 0 {
			lastRev := strings.ToUpper(strings.TrimSpace(target.Rows[len(target.Rows)-1].Rev))
			if len(lastRev) == 1 && lastRev[0] >= 'A' && lastRev[0] < 'Z' {
				next = string(lastRev[0] + 1)
			} else {
				next = fmt.Sprintf("%d", len(target.Rows)+1)
			}
		}
		row.Rev = next
	}
	if strings.TrimSpace(row.Date) == "" {
		row.Date = time.Now().UTC().Format("2006-01-02")
	}
	target.Rows = append(target.Rows, row)
	sh.TitleBlock.Revision = row.Rev
	t.syncDirty()
	t.rev++
	t.last = "已添加修订 " + row.Rev
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingRevisionTable removes a Revision Table by ID.
func (s *Solid) DeleteDrawingRevisionTable(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, rt := range sh.RevisionTables {
		if rt != nil && rt.ID == id {
			t.pushUndo("删除修订表")
			sh.RevisionTables = append(sh.RevisionTables[:i], sh.RevisionTables[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除修订表"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到修订表：%s", id)
}

// MoveDrawingAnnotation moves a 2D annotation or table to a new sheet coordinate.
func (s *Solid) MoveDrawingAnnotation(kind, id string, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	moved := false
	switch kind {
	case "gdt":
		for _, g := range sh.GDTs {
			if g != nil && g.ID == id {
				t.pushUndo("移动形位公差")
				d := pos.Sub(g.Pos)
				g.Pos = pos
				if g.Elbow.Len() > 1e-6 {
					g.Elbow = g.Elbow.Add(d)
				}
				moved = true
				break
			}
		}
	case "datum":
		for _, dt := range sh.Datums {
			if dt != nil && dt.ID == id {
				t.pushUndo("移动基准特征")
				dt.Pos = pos
				moved = true
				break
			}
		}
	case "surfaceFinish":
		for _, sf := range sh.SurfaceFinishes {
			if sf != nil && sf.ID == id {
				t.pushUndo("移动表面粗糙度")
				sf.Pos = pos
				moved = true
				break
			}
		}
	case "weld":
		for _, w := range sh.Welds {
			if w != nil && w.ID == id {
				t.pushUndo("移动焊接符号")
				d := pos.Sub(w.Pos)
				w.Pos = pos
				w.Elbow = w.Elbow.Add(d)
				moved = true
				break
			}
		}
	case "holeCallout":
		for _, hc := range sh.HoleCallouts {
			if hc != nil && hc.ID == id {
				t.pushUndo("移动孔标注")
				hc.TextPos = pos
				hc.Elbow = cad.V2(pos.X-4, pos.Y)
				if pos.X < hc.Anchor.X {
					hc.Elbow = cad.V2(pos.X+4, pos.Y)
				}
				moved = true
				break
			}
		}
	case "holeTable":
		for _, ht := range sh.HoleTables {
			if ht != nil && ht.ID == id {
				t.pushUndo("移动孔表")
				ht.Pos = pos
				moved = true
				break
			}
		}
	case "revisionTable":
		for _, rt := range sh.RevisionTables {
			if rt != nil && rt.ID == id {
				t.pushUndo("移动修订表")
				rt.Pos = pos
				moved = true
				break
			}
		}
	case "cutListTable": // W3-A: Weldments
		for _, ct := range sh.CutListTables {
			if ct != nil && ct.ID == id {
				t.pushUndo("移动焊件切割清单")
				ct.Pos = pos
				moved = true
				break
			}
		}
	}
	if !moved {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到标注：%s/%s", kind, id)
	}
	t.syncDirty()
	t.rev++
	t.last = "已移动标注"
	return s.unlockAndNotify(false), nil
}
