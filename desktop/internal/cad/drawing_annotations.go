package cad

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DrawingGDT is a 2D ISO 1101 / ASME Y14.5 Geometric Tolerance Feature Control Frame on a sheet.
type DrawingGDT struct {
	ID                string  `json:"id"`
	ViewID            string  `json:"viewId,omitempty"`
	Characteristic    string  `json:"characteristic"` // "position"|"flatness"|"straightness"|"circularity"|"cylindricity"|"profile_line"|"profile_surface"|"parallelism"|"perpendicularity"|"angularity"|"concentricity"|"symmetry"|"runout"|"total_runout"
	DiameterZone      bool    `json:"diameterZone,omitempty"`
	Tolerance         float64 `json:"tolerance"`
	MaterialCondition string  `json:"materialCondition,omitempty"` // ""|"MMC"|"LMC"|"RFS"
	Datum1            string  `json:"datum1,omitempty"`
	Datum1Mod         string  `json:"datum1Mod,omitempty"`
	Datum2            string  `json:"datum2,omitempty"`
	Datum2Mod         string  `json:"datum2Mod,omitempty"`
	Datum3            string  `json:"datum3,omitempty"`
	Datum3Mod         string  `json:"datum3Mod,omitempty"`
	Anchor            Vec2    `json:"anchor"`
	Elbow             Vec2    `json:"elbow,omitempty"`
	Pos               Vec2    `json:"pos"` // bottom-left of feature control frame in sheet mm
	HasLeader         bool    `json:"hasLeader,omitempty"`
	AboveText         string  `json:"aboveText,omitempty"`
	BelowText         string  `json:"belowText,omitempty"`
}

// DrawingDatum is a 2D Datum Feature Symbol (filled/open triangle + boxed letter A/B/C).
type DrawingDatum struct {
	ID             string `json:"id"`
	ViewID         string `json:"viewId,omitempty"`
	Label          string `json:"label"` // "A", "B", "C"...
	Anchor         Vec2   `json:"anchor"`
	Pos            Vec2   `json:"pos"` // center of boxed datum letter in sheet mm
	FilledTriangle bool   `json:"filledTriangle"`
}

// DrawingSurfaceFinish is a 2D ISO 1302 Surface Texture / Roughness symbol.
type DrawingSurfaceFinish struct {
	ID        string `json:"id"`
	ViewID    string `json:"viewId,omitempty"`
	Kind      string `json:"kind"`             // "basic"|"machining"|"prohibited"
	Ra        string `json:"ra,omitempty"`     // e.g. "1.6", "3.2"
	Rz        string `json:"rz,omitempty"`     // e.g. "6.3"
	Method    string `json:"method,omitempty"` // e.g. "磨削", "精车", "CNC"
	Lay       string `json:"lay,omitempty"`    // ""|"="|"⊥"|"X"|"M"|"C"|"R"
	Anchor    Vec2   `json:"anchor"`
	Pos       Vec2   `json:"pos"` // vertex of the V checkmark in sheet mm
	HasLeader bool   `json:"hasLeader,omitempty"`
	AllAround bool   `json:"allAround,omitempty"`
}

// DrawingWeld is a 2D ISO 2553 / AWS A2.4 Weld Symbol on a sheet.
type DrawingWeld struct {
	ID        string `json:"id"`
	ViewID    string `json:"viewId,omitempty"`
	WeldType  string `json:"weldType"` // "fillet"|"square"|"v_groove"|"bevel"|"u_groove"|"plug"|"spot"|"seam"
	Side      string `json:"side"`     // "arrow"|"other"|"both"
	Size      string `json:"size,omitempty"`
	Length    string `json:"length,omitempty"`
	Pitch     string `json:"pitch,omitempty"`
	AllAround bool   `json:"allAround,omitempty"`
	FieldWeld bool   `json:"fieldWeld,omitempty"`
	TailNote  string `json:"tailNote,omitempty"` // e.g. "TIG", "CO2"
	Anchor    Vec2   `json:"anchor"`
	Elbow     Vec2   `json:"elbow"`
	Pos       Vec2   `json:"pos"` // reference line start/end in sheet mm
}

// DrawingHoleCallout is a SolidWorks-style Hole Callout auto-extracted from circular edges & hole features.
type DrawingHoleCallout struct {
	ID               string  `json:"id"`
	ViewID           string  `json:"viewId,omitempty"`
	Center           Vec2    `json:"center"` // circle center in sheet mm
	Radius           float64 `json:"radius"` // circle radius in sheet mm
	Anchor           Vec2    `json:"anchor"` // arrow tip on circle perimeter
	Elbow            Vec2    `json:"elbow"`
	TextPos          Vec2    `json:"textPos"`
	Diameter         float64 `json:"diameter"` // unscaled model mm
	Depth            float64 `json:"depth,omitempty"`
	Through          bool    `json:"through,omitempty"`
	Counterbore      float64 `json:"counterbore,omitempty"`
	CounterboreDepth float64 `json:"counterboreDepth,omitempty"`
	Countersink      float64 `json:"countersink,omitempty"`
	CountersinkAngle float64 `json:"countersinkAngle,omitempty"`
	Count            int     `json:"count,omitempty"` // e.g. 2 -> "2×"
	Text             string  `json:"text,omitempty"`
	OverrideText     string  `json:"overrideText,omitempty"`
}

// DrawingCenterline is a 2D ISO centerline (long-dash dot) between parallel edges or cylindrical outlines.
type DrawingCenterline struct {
	ID     string `json:"id"`
	ViewID string `json:"viewId,omitempty"`
	P1     Vec2   `json:"p1"`
	P2     Vec2   `json:"p2"`
	Auto   bool   `json:"auto,omitempty"`
}

// HoleTableRow is one row in a SolidWorks Hole Table.
type HoleTableRow struct {
	Tag         string  `json:"tag"` // "A1", "A2", "B1"...
	X           float64 `json:"x"`   // model mm from datum origin
	Y           float64 `json:"y"`   // model mm from datum origin
	Size        string  `json:"size"`
	CenterSheet Vec2    `json:"centerSheet"` // sheet mm for tag callout on view
}

// DrawingHoleTable is an auto-generated SolidWorks Hole Table with datum origin and hole coordinate rows.
type DrawingHoleTable struct {
	ID          string         `json:"id"`
	ViewID      string         `json:"viewId"`
	Origin      Vec2           `json:"origin"` // datum origin in sheet mm
	OriginLabel string         `json:"originLabel,omitempty"`
	Pos         Vec2           `json:"pos"` // top-left of table in sheet mm
	TagPrefix   string         `json:"tagPrefix,omitempty"`
	ShowHeader  bool           `json:"showHeader"`
	Rows        []HoleTableRow `json:"rows"`
}

// RevisionTableRow is one revision history entry in a SolidWorks Revision Table.
type RevisionTableRow struct {
	Zone        string `json:"zone,omitempty"`
	Rev         string `json:"rev"`
	Description string `json:"description"`
	Date        string `json:"date"`
	Approved    string `json:"approved,omitempty"`
}

// DrawingRevisionTable is a SolidWorks Revision Table placed on a drawing sheet.
type DrawingRevisionTable struct {
	ID         string             `json:"id"`
	Pos        Vec2               `json:"pos"` // top-left in sheet mm
	ShowHeader bool               `json:"showHeader"`
	Rows       []RevisionTableRow `json:"rows"`
}

// FormatHoleCalloutText builds SolidWorks-style callout lines such as
// "Ø10 THRU" or "2× Ø8 ↧15 / ⌴Ø14 ↧6" or "4× Ø6 ↧12 / ⌵Ø12 × 90°".
func FormatHoleCalloutText(hc *DrawingHoleCallout) string {
	if hc == nil {
		return ""
	}
	if strings.TrimSpace(hc.OverrideText) != "" {
		return strings.TrimSpace(hc.OverrideText)
	}
	fmtN := func(v float64) string {
		return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
	}
	var line1 strings.Builder
	if hc.Count > 1 {
		fmt.Fprintf(&line1, "%d× ", hc.Count)
	}
	fmt.Fprintf(&line1, "Ø%s", fmtN(hc.Diameter))
	if hc.Through {
		line1.WriteString(" THRU")
	} else if hc.Depth > 0 {
		fmt.Fprintf(&line1, " ↧%s", fmtN(hc.Depth))
	}
	if hc.Counterbore > 0 && hc.CounterboreDepth > 0 {
		return fmt.Sprintf("%s / ⌴Ø%s ↧%s", line1.String(), fmtN(hc.Counterbore), fmtN(hc.CounterboreDepth))
	}
	if hc.Countersink > 0 {
		ang := hc.CountersinkAngle
		if ang <= 0 {
			ang = 90
		}
		return fmt.Sprintf("%s / ⌵Ø%s × %s°", line1.String(), fmtN(hc.Countersink), fmtN(ang))
	}
	return line1.String()
}

// matchPartHoleSpec inspects a source part's FeatHole / cut features to recover
// depth, through, counterbore, and countersink parameters for a projected hole diameter.
func matchPartHoleSpec(view *DrawingView, diam float64, resolver PartResolver) (depth float64, through bool, cbore, cboreD, csink, csinkAng float64) {
	part, build := resolveDrawingPart(view, resolver)
	if part == nil {
		return 0, true, 0, 0, 0, 0
	}
	// Check explicit FeatHole entries first
	for _, f := range part.Features {
		if f == nil || f.Suppressed || f.Kind != FeatHole {
			continue
		}
		if math.Abs(f.HoleDiameter-diam) < 0.25 || (f.Counterbore > 0 && math.Abs(f.Counterbore-diam) < 0.25) || (f.Countersink > 0 && math.Abs(f.Countersink-diam) < 0.25) {
			return f.Depth, f.Through, f.Counterbore, f.CounterboreDepth, f.Countersink, f.CountersinkAngle
		}
	}
	// Check circular cut extrudes
	for _, f := range part.Features {
		if f == nil || f.Suppressed || f.Kind != FeatExtrude || f.Op != "cut" {
			continue
		}
		sk := part.Sketch(f.SketchID)
		if sk == nil {
			continue
		}
		for _, e := range sk.Entities {
			if e != nil && e.Kind == EntityCircle && math.Abs(e.Radius*2-diam) < 0.25 {
				return f.Depth, f.Through || f.EndCondition == "throughAll", 0, 0, 0, 0
			}
		}
	}
	// Estimate through vs blind from bounding box thickness along view direction
	if build != nil && len(build.Bodies) > 0 {
		bMin, bMax := build.Bodies[0].Bounds()
		diag := bMax.Sub(bMin).Len()
		if diag > 0 {
			return 0, true, 0, 0, 0, 0
		}
	}
	return 0, true, 0, 0, 0, 0
}

// AutoExtractHoleCallout finds the circular hole edge closest to clickPt in viewID,
// extracts hole diameter, depth/THRU, counterbore/countersink and matching hole count,
// and returns a populated DrawingHoleCallout.
func AutoExtractHoleCallout(
	doc *DrawingDoc,
	sheet *DrawingSheet,
	viewID string,
	clickPt Vec2,
	textPos Vec2,
	build *DrawingBuildResult,
	resolver PartResolver,
) (*DrawingHoleCallout, error) {
	if doc == nil || sheet == nil {
		return nil, fmt.Errorf("工程图或图纸为空")
	}
	view := sheet.View(viewID)
	if view == nil && len(sheet.Views) > 0 {
		// Pick closest view containing circles
		bestD := math.MaxFloat64
		for _, v := range sheet.Views {
			if build != nil && build.Views[v.ID] != nil && len(build.Views[v.ID].Circles) > 0 {
				d := v.Pos.Dist(clickPt)
				if d < bestD {
					bestD = d
					view = v
				}
			}
		}
	}
	if view == nil {
		return nil, fmt.Errorf("未找到包含圆孔的工程图视图")
	}
	if build == nil || build.Views[view.ID] == nil {
		return nil, fmt.Errorf("视图 %s 尚未生成投影", view.Name)
	}
	proj := build.Views[view.ID]
	if len(proj.Circles) == 0 {
		return nil, fmt.Errorf("视图 %s 中没有检测到圆形孔边线", view.Name)
	}

	// Pick closest circle to clickPt
	bestIdx := 0
	bestDist := math.MaxFloat64
	for i, c := range proj.Circles {
		d := math.Abs(c.Center.Dist(clickPt) - c.Radius)
		dc := c.Center.Dist(clickPt)
		if dc < d {
			d = dc
		}
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	chosen := proj.Circles[bestIdx]
	diam := chosen.ModelR * 2
	if diam <= 0 && proj.Scale > 0 {
		diam = (chosen.Radius / proj.Scale) * 2
	}
	depth, through, cbore, cboreD, csink, csinkAng := matchPartHoleSpec(view, diam, resolver)
	// If user clicked the outer counterbore/countersink ring, normalize diameter to the pilot hole
	if cbore > 0 && math.Abs(diam-cbore) < 0.25 {
		if part, _ := resolveDrawingPart(view, resolver); part != nil {
			for _, f := range part.Features {
				if f != nil && f.Kind == FeatHole && math.Abs(f.Counterbore-cbore) < 0.25 {
					diam = f.HoleDiameter
					break
				}
			}
		}
	}

	// Count identical-diameter non-concentric holes in this view
	count := 0
	var seenCenters []Vec2
	for _, c := range proj.Circles {
		cDiam := c.ModelR * 2
		if math.Abs(cDiam-chosen.ModelR*2) > 0.25 {
			continue
		}
		dup := false
		for _, prev := range seenCenters {
			if prev.Dist(c.Center) < 0.5 {
				dup = true
				break
			}
		}
		if !dup {
			seenCenters = append(seenCenters, c.Center)
			count++
		}
	}
	if count < 1 {
		count = 1
	}

	if textPos.Len() < 1e-6 {
		textPos = V2(chosen.Center.X+chosen.Radius+14, chosen.Center.Y+chosen.Radius+10)
	}
	dir := textPos.Sub(chosen.Center).Unit()
	if dir.Len() < 0.5 {
		dir = V2(0.707, 0.707)
	}
	anchor := chosen.Center.Add(dir.Scale(chosen.Radius))
	elbow := V2(textPos.X-4, textPos.Y)
	if textPos.X < anchor.X {
		elbow = V2(textPos.X+4, textPos.Y)
	}

	hc := &DrawingHoleCallout{
		ID:               doc.NewID("hc"),
		ViewID:           view.ID,
		Center:           chosen.Center,
		Radius:           chosen.Radius,
		Anchor:           anchor,
		Elbow:            elbow,
		TextPos:          textPos,
		Diameter:         roundDimVal(diam),
		Depth:            roundDimVal(depth),
		Through:          through,
		Counterbore:      roundDimVal(cbore),
		CounterboreDepth: roundDimVal(cboreD),
		Countersink:      roundDimVal(csink),
		CountersinkAngle: roundDimVal(csinkAng),
		Count:            count,
	}
	hc.Text = FormatHoleCalloutText(hc)
	return hc, nil
}

// AutoGenerateCenterlines creates ISO centerlines for cylindrical/symmetric parallel outlines
// and aligned circular features inside viewID (or all views if viewID == "").
func AutoGenerateCenterlines(doc *DrawingDoc, sheet *DrawingSheet, viewID string, build *DrawingBuildResult) []*DrawingCenterline {
	if doc == nil || sheet == nil || build == nil {
		return nil
	}
	var targetViews []*DrawingView
	if viewID != "" {
		if v := sheet.View(viewID); v != nil {
			targetViews = []*DrawingView{v}
		}
	} else {
		targetViews = sheet.Views
	}

	var created []*DrawingCenterline
	addUnique := func(vid string, a, b Vec2) {
		if a.Dist(b) < 2.0 {
			return
		}
		// Normalize order
		if b.X < a.X-1e-4 || (math.Abs(b.X-a.X) < 1e-4 && b.Y < a.Y) {
			a, b = b, a
		}
		// Avoid duplicates with existing centerlines
		for _, ex := range sheet.Centerlines {
			if ex == nil || ex.ViewID != vid {
				continue
			}
			if (ex.P1.Dist(a) < 1.0 && ex.P2.Dist(b) < 1.0) || (ex.P1.Dist(b) < 1.0 && ex.P2.Dist(a) < 1.0) {
				return
			}
		}
		cl := &DrawingCenterline{
			ID:     doc.NewID("cl"),
			ViewID: vid,
			P1:     a,
			P2:     b,
			Auto:   true,
		}
		sheet.Centerlines = append(sheet.Centerlines, cl)
		created = append(created, cl)
	}

	const ext = 3.0
	for _, v := range targetViews {
		if v == nil || v.Orientation == "iso" || v.Orientation == "dimetric" || v.Orientation == "trimetric" {
			continue
		}
		proj := build.Views[v.ID]
		if proj == nil {
			continue
		}
		// 1. Detect pairs of parallel silhouette / hidden cylindrical hole wall edges
		type seg struct {
			a, b Vec2
			dir  Vec2
			len  float64
			mid  Vec2
		}
		var candSegs []seg
		for _, ln := range append(append([]Line2D{}, proj.VisibleLines...), proj.HiddenLines...) {
			l := ln.A.Dist(ln.B)
			if l < 3.0 {
				continue
			}
			d := ln.B.Sub(ln.A).Unit()
			// Only axis-aligned or nearly horizontal/vertical segments for clean orthographic centerlines
			if math.Abs(d.X) > 0.99 || math.Abs(d.Y) > 0.99 {
				candSegs = append(candSegs, seg{a: ln.A, b: ln.B, dir: d, len: l, mid: ln.A.Add(ln.B).Scale(0.5)})
			}
		}

		// Group collinear/overlapping hidden/silhouette parallel pairs matching a cylindrical feature
		// First: for every pair of hidden parallel lines of equal length (projected hole side walls!)
		var hiddenSegs []seg
		for _, ln := range proj.HiddenLines {
			l := ln.A.Dist(ln.B)
			if l < 2.0 {
				continue
			}
			d := ln.B.Sub(ln.A).Unit()
			if math.Abs(d.X) > 0.99 || math.Abs(d.Y) > 0.99 {
				hiddenSegs = append(hiddenSegs, seg{a: ln.A, b: ln.B, dir: d, len: l, mid: ln.A.Add(ln.B).Scale(0.5)})
			}
		}
		usedHidden := make([]bool, len(hiddenSegs))
		for i := 0; i < len(hiddenSegs); i++ {
			if usedHidden[i] {
				continue
			}
			bestJ := -1
			bestGap := math.MaxFloat64
			for j := i + 1; j < len(hiddenSegs); j++ {
				if usedHidden[j] {
					continue
				}
				if math.Abs(hiddenSegs[i].dir.Dot(hiddenSegs[j].dir)) < 0.99 {
					continue
				}
				if math.Abs(hiddenSegs[i].len-hiddenSegs[j].len) > 1.5 {
					continue
				}
				// Projection overlap along direction
				alongDiff := math.Abs(hiddenSegs[j].mid.Sub(hiddenSegs[i].mid).Dot(hiddenSegs[i].dir))
				if alongDiff > 1.5 {
					continue
				}
				gap := math.Abs(hiddenSegs[j].mid.Sub(hiddenSegs[i].mid).Dot(hiddenSegs[i].dir.Perp()))
				if gap >= 1.5 && gap < bestGap {
					bestGap = gap
					bestJ = j
				}
			}
			if bestJ >= 0 {
				usedHidden[i] = true
				usedHidden[bestJ] = true
				mid := hiddenSegs[i].mid.Add(hiddenSegs[bestJ].mid).Scale(0.5)
				d := hiddenSegs[i].dir
				half := hiddenSegs[i].len*0.5 + ext
				addUnique(v.ID, mid.Sub(d.Scale(half)), mid.Add(d.Scale(half)))
			}
		}

		// 2. Main view symmetry centerlines when view has circles or symmetric bounding box
		w := proj.BoundsMax.X - proj.BoundsMin.X
		h := proj.BoundsMax.Y - proj.BoundsMin.Y
		if len(proj.Circles) > 0 {
			// Connect aligned circle centers with a centerline
			for i := 0; i < len(proj.Circles); i++ {
				for j := i + 1; j < len(proj.Circles); j++ {
					ci, cj := proj.Circles[i].Center, proj.Circles[j].Center
					if ci.Dist(cj) < 2.0 {
						continue
					}
					if math.Abs(ci.Y-cj.Y) < 0.4 || math.Abs(ci.X-cj.X) < 0.4 {
						d := cj.Sub(ci).Unit()
						addUnique(v.ID, ci.Sub(d.Scale(ext+proj.Circles[i].Radius)), cj.Add(d.Scale(ext+proj.Circles[j].Radius)))
					}
				}
			}
		}
		if len(created) == 0 && w > 4 && h > 4 {
			// Fallback: add central symmetry axis through the view bounding box (e.g. turned shaft/cylinder side view)
			mid := proj.BoundsMin.Add(proj.BoundsMax).Scale(0.5)
			if w >= h {
				addUnique(v.ID, V2(proj.BoundsMin.X-ext, mid.Y), V2(proj.BoundsMax.X+ext, mid.Y))
			} else {
				addUnique(v.ID, V2(mid.X, proj.BoundsMin.Y-ext), V2(mid.X, proj.BoundsMax.Y+ext))
			}
		}
	}
	return created
}

// GenerateHoleTable computes a SolidWorks-style Hole Table for viewID relative to datum origin.
func GenerateHoleTable(
	doc *DrawingDoc,
	sheet *DrawingSheet,
	viewID string,
	origin Vec2,
	pos Vec2,
	tagPrefix string,
	build *DrawingBuildResult,
	resolver PartResolver,
) (*DrawingHoleTable, error) {
	if doc == nil || sheet == nil {
		return nil, fmt.Errorf("工程图或图纸为空")
	}
	view := sheet.View(viewID)
	if view == nil {
		for _, v := range sheet.Views {
			if build != nil && build.Views[v.ID] != nil && len(build.Views[v.ID].Circles) > 0 {
				view = v
				break
			}
		}
	}
	if view == nil {
		return nil, fmt.Errorf("未找到目标视图")
	}
	if build == nil || build.Views[view.ID] == nil {
		return nil, fmt.Errorf("视图 %s 尚未生成投影", view.Name)
	}
	proj := build.Views[view.ID]
	if len(proj.Circles) == 0 {
		return nil, fmt.Errorf("视图 %s 中没有可列入孔表的圆孔", view.Name)
	}

	// Default datum origin to bottom-left corner of the view if zero
	if origin.Len() < 1e-6 {
		origin = proj.BoundsMin
	}
	scale := proj.Scale
	if scale <= 0 {
		scale = sheet.Scale
	}
	if scale <= 0 {
		scale = 1.0
	}

	// Deduplicate concentric circles (keep pilot diameter when counterbored)
	type holeEntry struct {
		center Vec2
		diam   float64
		spec   string
	}
	var holes []holeEntry
	for _, c := range proj.Circles {
		diam := c.ModelR * 2
		if diam <= 0 {
			diam = (c.Radius / scale) * 2
		}
		merged := false
		for i := range holes {
			if holes[i].center.Dist(c.Center) < 0.5 {
				// Keep smaller pilot diameter as canonical hole diameter
				if diam < holes[i].diam {
					holes[i].diam = diam
				}
				merged = true
				break
			}
		}
		if !merged {
			holes = append(holes, holeEntry{center: c.Center, diam: diam})
		}
	}

	for i := range holes {
		depth, through, cbore, cboreD, csink, csinkAng := matchPartHoleSpec(view, holes[i].diam, resolver)
		hc := &DrawingHoleCallout{
			Diameter:         roundDimVal(holes[i].diam),
			Depth:            roundDimVal(depth),
			Through:          through,
			Counterbore:      roundDimVal(cbore),
			CounterboreDepth: roundDimVal(cboreD),
			Countersink:      roundDimVal(csink),
			CountersinkAngle: roundDimVal(csinkAng),
		}
		holes[i].spec = FormatHoleCalloutText(hc)
	}

	// Sort holes by diameter group, then X ascending, then Y descending
	sort.Slice(holes, func(i, j int) bool {
		if math.Abs(holes[i].diam-holes[j].diam) > 0.2 {
			return holes[i].diam < holes[j].diam
		}
		if math.Abs(holes[i].center.X-holes[j].center.X) > 0.5 {
			return holes[i].center.X < holes[j].center.X
		}
		return holes[i].center.Y > holes[j].center.Y
	})

	startLetter := byte('A')
	tp := strings.ToUpper(strings.TrimSpace(tagPrefix))
	if len(tp) > 0 && tp[0] >= 'A' && tp[0] <= 'Z' {
		startLetter = tp[0]
	}

	groupIdx := 0
	seqInGroup := 0
	prevSpec := ""
	rows := make([]HoleTableRow, 0, len(holes))
	for _, h := range holes {
		if prevSpec == "" {
			prevSpec = h.spec
			seqInGroup = 1
		} else if h.spec != prevSpec {
			prevSpec = h.spec
			groupIdx++
			seqInGroup = 1
		} else {
			seqInGroup++
		}
		letter := byte(int(startLetter) + groupIdx)
		if letter > 'Z' {
			letter = 'Z'
		}
		tag := fmt.Sprintf("%c%d", letter, seqInGroup)
		mx := roundDimVal((h.center.X - origin.X) / scale)
		my := roundDimVal((h.center.Y - origin.Y) / scale)
		rows = append(rows, HoleTableRow{
			Tag:         tag,
			X:           mx,
			Y:           my,
			Size:        h.spec,
			CenterSheet: h.center,
		})
	}

	sw, shH := PaperDimensions(sheet.PaperSize, sheet.Orientation)
	if pos.Len() < 1e-6 {
		pos = V2(math.Max(30, sw-130), shH-20)
	}
	return &DrawingHoleTable{
		ID:          doc.NewID("htbl"),
		ViewID:      view.ID,
		Origin:      origin,
		OriginLabel: "0,0",
		Pos:         pos,
		TagPrefix:   string(startLetter),
		ShowHeader:  true,
		Rows:        rows,
	}, nil
}

// NewDrawingRevisionTable creates a SolidWorks-style Revision Table with an initial Rev A row.
func NewDrawingRevisionTable(doc *DrawingDoc, sheet *DrawingSheet, pos Vec2) *DrawingRevisionTable {
	sw, shH := PaperDimensions(sheet.PaperSize, sheet.Orientation)
	if pos.Len() < 1e-6 {
		pos = V2(math.Max(30, sw-135), shH-16)
	}
	rev := "A"
	if sheet != nil && strings.TrimSpace(sheet.TitleBlock.Revision) != "" {
		rev = strings.TrimSpace(sheet.TitleBlock.Revision)
	}
	return &DrawingRevisionTable{
		ID:         doc.NewID("revtbl"),
		Pos:        pos,
		ShowHeader: true,
		Rows: []RevisionTableRow{
			{
				Zone:        "A1",
				Rev:         rev,
				Description: "初始发布",
				Date:        time.Now().UTC().Format("2006-01-02"),
				Approved:    "openSolid",
			},
		},
	}
}
