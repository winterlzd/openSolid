package cad

// W2-E: Advanced 2D drawing views & detailing (SolidWorks style).
//
// Owns all W2-E domain types, view evaluation (auxiliary, break, crop,
// broken-out section, alternate-position overlay, offset/half/aligned section
// views, tangent-edge modes), detailing annotations (area hatch/fill, ordinate
// dimensions, chamfer dimensions, model-items import with deduplication), and
// unified SVG / ASCII DXF / Vector PDF export writers.

import (
	"bufio"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --- Persistent data types ---

// DrawingViewExt holds W2-E per-view modifiers (persisted inside .osdrw).
type DrawingViewExt struct {
	TangentEdges string             `json:"tangentEdges,omitempty"` // "visible"(default)|"phantom"|"removed"
	Auxiliary    *AuxiliarySpec     `json:"auxiliary,omitempty"`
	Break        *BreakSpec         `json:"break,omitempty"`
	Crop         *CropSpec          `json:"crop,omitempty"`
	BrokenOut    []*BrokenOutSpec   `json:"brokenOut,omitempty"`
	AltPositions []*AltPositionSpec `json:"altPositions,omitempty"`
}

// AuxiliarySpec defines a reference edge picked on a parent view to project an
// orthogonal auxiliary view, with viewing-direction arrow & label.
type AuxiliarySpec struct {
	Label string `json:"label"`          // e.g. "A" -> arrow label & "辅助视图 A"
	Start Vec2   `json:"start"`          // sheet mm on parent view
	End   Vec2   `json:"end"`            // sheet mm on parent view
	Flip  bool   `json:"flip,omitempty"` // reverse viewing direction
}

// BreakCut removes the model-space band [From, To] (unscaled mm relative to
// view centre) along Axis ("x" = vertical break lines shortening horizontally,
// "y" = horizontal break lines shortening vertically).
type BreakCut struct {
	Axis string  `json:"axis"` // "x" | "y"
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

// BreakSpec shortens a view visually while preserving true unshortened model dimensions.
type BreakSpec struct {
	Style string     `json:"style"` // "straight"|"zigzag"|"small_zigzag"|"curve"
	Gap   float64    `json:"gap"`   // paper mm between break lines (default 5)
	Cuts  []BreakCut `json:"cuts"`
}

// CropSpec clips an existing view to a closed circle or polygon (unscaled mm
// relative to view centre).
type CropSpec struct {
	Shape  string  `json:"shape"` // "circle" | "polygon"
	Center Vec2    `json:"center,omitempty"`
	Radius float64 `json:"radius,omitempty"`
	Points []Vec2  `json:"points,omitempty"`
}

// BrokenOutSpec locally cuts away foreground material down to Depth (model mm
// measured from the front of the model) inside a closed boundary and hatches
// the exposed interior. Points are unscaled view-local mm.
type BrokenOutSpec struct {
	ID     string  `json:"id"`
	Points []Vec2  `json:"points"`
	Spline bool    `json:"spline,omitempty"`
	Depth  float64 `json:"depth"`
}

// AltPositionSpec overlays a second pose/configuration of a part or assembly
// onto an existing view in phantom (long-dash-double-dot) line style.
type AltPositionSpec struct {
	ID            string   `json:"id"`
	Name          string   `json:"name,omitempty"`
	ComponentIDs  []string `json:"componentIds,omitempty"`
	Offset        Vec3     `json:"offset,omitempty"`
	RotAxis       Vec3     `json:"rotAxis,omitempty"`
	RotOrigin     Vec3     `json:"rotOrigin,omitempty"`
	RotDeg        float64  `json:"rotDeg,omitempty"`
	Exploded      bool     `json:"exploded,omitempty"`
	ExplodeViewID string   `json:"explodeViewId,omitempty"`
}

// DrawingSheetExt holds W2-E sheet-level annotations and deduplication state.
type DrawingSheetExt struct {
	Hatches       []*DrawingHatch       `json:"hatches,omitempty"`
	OrdinateDims  []*DrawingOrdinateDim `json:"ordinateDims,omitempty"`
	ChamferDims   []*DrawingChamferDim  `json:"chamferDims,omitempty"`
	ImportedItems map[string][]string   `json:"importedItems,omitempty"`
}

// DrawingHatch is an area hatch or solid fill inside closed boundary loops (sheet mm).
type DrawingHatch struct {
	ID       string   `json:"id"`
	ViewID   string   `json:"viewId,omitempty"`
	Boundary [][]Vec2 `json:"boundary"`
	Seed     *Vec2    `json:"seed,omitempty"`
	Pattern  string   `json:"pattern"` // "solid"|"steel"|"ansi31"|"aluminum"|"crosshatch"|"iso"
	Scale    float64  `json:"scale"`   // spacing multiplier (default 1.0 -> 2.5 mm)
	Angle    float64  `json:"angle"`   // degrees (default 45)
	Color    string   `json:"color,omitempty"`
}

// DrawingOrdinateDim is a horizontal or vertical running ordinate dimension set
// measured from a 0.00 datum origin with aligned leaders.
type DrawingOrdinateDim struct {
	ID        string    `json:"id"`
	ViewID    string    `json:"viewId"`
	Axis      string    `json:"axis"`   // "horizontal" | "vertical"
	Origin    Vec2      `json:"origin"` // sheet mm datum (0.00)
	Points    []Vec2    `json:"points"` // sheet mm measured points
	Baseline  float64   `json:"baseline,omitempty"`
	Precision int       `json:"precision,omitempty"`
	Values    []float64 `json:"values,omitempty"` // evaluated true model distances (origin=0 first)
}

// DrawingChamferDim is a chamfer callout (e.g. "2 × 45°", "C2", "2 × 2").
type DrawingChamferDim struct {
	ID       string  `json:"id"`
	ViewID   string  `json:"viewId"`
	P1       Vec2    `json:"p1"`
	P2       Vec2    `json:"p2"`
	TextPos  Vec2    `json:"textPos"`
	Distance float64 `json:"distance,omitempty"`
	Angle    float64 `json:"angle,omitempty"`
	Format   string  `json:"format,omitempty"` // "dxa" | "c" | "dxd"
	Text     string  `json:"text,omitempty"`
}

// DrawPrim is one evaluated vector primitive in sheet mm (origin bottom-left).
// Shared across DrawingCanvas, SVG, ASCII DXF and Vector PDF exporters.
type DrawPrim struct {
	Owner  string  `json:"owner,omitempty"`
	Kind   string  `json:"kind"`  // "line"|"poly"|"polygon"|"fill"|"circle"|"arrow"|"text"
	Style  string  `json:"style"` // "visible"|"thin"|"hidden"|"phantom"|"center"|"hatch"|"section"|"break"|"dim"
	Pts    []Vec2  `json:"pts"`
	R      float64 `json:"r,omitempty"`
	Text   string  `json:"text,omitempty"`
	Size   float64 `json:"size,omitempty"`
	Rot    float64 `json:"rot,omitempty"` // degrees CCW
	Anchor string  `json:"anchor,omitempty"`
	Fill   string  `json:"fill,omitempty"`
}

// ViewExtResult stores evaluated W2-E geometry and break mappings for one view.
type ViewExtResult struct {
	PhantomLines []Line2D   `json:"phantomLines,omitempty"`
	Prims        []DrawPrim `json:"prims,omitempty"`
	ctx          *viewEvalContext
	breaksX      []breakBand
	breaksY      []breakBand
	totalShiftX  float64
	totalShiftY  float64
}

type breakBand struct {
	rawFrom   float64 // unbroken sheet coord
	rawTo     float64 // unbroken sheet coord
	shift     float64 // rawWidth - gap
	gap       float64
	brokenMin float64 // broken sheet coord of left/bottom break line
	brokenMax float64 // broken sheet coord of right/top break line
}

// --- Style & normalization helpers ---

// DrawPrimStyle returns stroke width (mm), dash pattern (mm) and hex color.
func DrawPrimStyle(style string) (width float64, dash []float64, color string) {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "visible":
		return 0.35, nil, "#111111"
	case "thin", "break":
		return 0.18, nil, "#111111"
	case "hidden":
		return 0.18, []float64{2.5, 1.5}, "#666677"
	case "phantom":
		return 0.18, []float64{6.0, 1.0, 0.8, 1.0, 0.8, 1.0}, "#333344"
	case "center":
		return 0.18, []float64{6.0, 1.2, 1.2, 1.2}, "#225588"
	case "hatch":
		return 0.18, nil, "#444455"
	case "section":
		return 0.50, []float64{6.0, 1.5, 1.2, 1.5}, "#111111"
	case "section_thick":
		return 0.65, nil, "#111111"
	case "dim":
		return 0.22, nil, "#111111"
	default:
		return 0.25, nil, "#111111"
	}
}

// SectionLineIsStraight returns true for legacy straight section lines.
func SectionLineIsStraight(sl *SectionLineSpec) bool {
	if sl == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(sl.Mode)) {
	case "", "straight":
		return true
	default:
		return false
	}
}

// NormalizeTangentEdgeMode normalizes tangent edge mode to visible|phantom|removed.
func NormalizeTangentEdgeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "phantom", "font", "dashed":
		return "phantom"
	case "removed", "hidden", "none", "hide":
		return "removed"
	default:
		return "visible"
	}
}

func ensureSheetExtNonNil(sh *DrawingSheet) {
	if sh == nil || sh.Ext == nil {
		return
	}
	if sh.Ext.Hatches == nil {
		sh.Ext.Hatches = []*DrawingHatch{}
	}
	if sh.Ext.OrdinateDims == nil {
		sh.Ext.OrdinateDims = []*DrawingOrdinateDim{}
	}
	if sh.Ext.ChamferDims == nil {
		sh.Ext.ChamferDims = []*DrawingChamferDim{}
	}
}

func sheetExtHasNil(sh *DrawingSheet) bool {
	if sh == nil || sh.Ext == nil {
		return false
	}
	return containsNil(sh.Ext.Hatches) || containsNil(sh.Ext.OrdinateDims) || containsNil(sh.Ext.ChamferDims)
}

func fmtExtNum(v float64, prec int) string {
	if prec > 0 {
		return strconv.FormatFloat(v, 'f', prec, 64)
	}
	r := math.Round(v*100) / 100
	if math.Abs(r) < 1e-9 {
		r = 0
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

func ensureViewExtResult(pv *ProjectedViewResult) *ViewExtResult {
	if pv.Ext == nil {
		pv.Ext = &ViewExtResult{}
	}
	return pv.Ext
}

// --- Coordinate mapping for Break Views (preserves true model dimensions) ---

// BreakSheetPoint maps an unbroken sheet point onto the visually shortened sheet coordinate.
func (p *ProjectedViewResult) BreakSheetPoint(pt Vec2) (Vec2, bool) {
	if p == nil || p.Ext == nil || (len(p.Ext.breaksX) == 0 && len(p.Ext.breaksY) == 0) {
		return pt, false
	}
	bx, inX := mapBreakCoord(pt.X, p.Ext.breaksX, p.Ext.totalShiftX)
	by, inY := mapBreakCoord(pt.Y, p.Ext.breaksY, p.Ext.totalShiftY)
	return V2(bx, by), inX || inY
}

// UnbreakSheetPoint recovers the true unbroken sheet coordinate from a visually broken point.
func (p *ProjectedViewResult) UnbreakSheetPoint(pt Vec2) Vec2 {
	if p == nil || p.Ext == nil || (len(p.Ext.breaksX) == 0 && len(p.Ext.breaksY) == 0) {
		return pt
	}
	ux := unmapBreakCoord(pt.X, p.Ext.breaksX, p.Ext.totalShiftX)
	uy := unmapBreakCoord(pt.Y, p.Ext.breaksY, p.Ext.totalShiftY)
	return V2(ux, uy)
}

func mapBreakCoord(v float64, bands []breakBand, totalShift float64) (float64, bool) {
	if len(bands) == 0 {
		return v, false
	}
	off := 0.5 * totalShift
	for _, b := range bands {
		if v < b.rawFrom-1e-6 {
			return v + off, false
		}
		if v <= b.rawTo+1e-6 {
			// Inside removed band: linearly interpolate inside the gap.
			t := 0.5
			if b.rawTo > b.rawFrom+1e-9 {
				t = (v - b.rawFrom) / (b.rawTo - b.rawFrom)
			}
			return b.brokenMin + t*b.gap, true
		}
		off -= b.shift
	}
	return v + off, false
}

func unmapBreakCoord(v float64, bands []breakBand, totalShift float64) float64 {
	if len(bands) == 0 {
		return v
	}
	off := 0.5 * totalShift
	for _, b := range bands {
		if v <= b.brokenMin+1e-6 {
			return v - off
		}
		if v < b.brokenMax-1e-6 {
			t := 0.5
			if b.gap > 1e-9 {
				t = (v - b.brokenMin) / b.gap
			}
			return b.rawFrom + t*(b.rawTo-b.rawFrom)
		}
		off -= b.shift
	}
	return v - off
}

// --- 1. Auxiliary View ---

// buildAuxiliaryView projects bodies orthogonal to the angled edge aux on parent view.
func buildAuxiliaryView(v *DrawingView, pCtx *viewEvalContext, bodies []projectedBody, scale float64) (*ProjectedViewResult, *viewEvalContext) {
	aux := v.Ext.Auxiliary
	pScale := pCtx.scale
	if pScale <= 0 {
		pScale = 1.0
	}
	unproj := func(sp Vec2) Vec3 {
		dx := (sp.X - pCtx.pos.X) / pScale
		dy := (sp.Y - pCtx.pos.Y) / pScale
		return pCtx.modelCenter.Add(pCtx.right.Scale(dx)).Add(pCtx.up.Scale(dy))
	}
	s3 := unproj(aux.Start)
	e3 := unproj(aux.End)
	edgeDir := e3.Sub(s3).Unit()
	if edgeDir.Len() < 0.5 {
		edgeDir = pCtx.right
	}

	// Viewing direction lies in parent's view plane, perpendicular to the reference edge.
	auxViewDir := edgeDir.Cross(pCtx.viewDir).Unit()
	if aux.Flip {
		auxViewDir = auxViewDir.Scale(-1)
	}
	// Auxiliary projection plane contains edgeDir and parent viewDir.
	auxRight := edgeDir
	if aux.Flip {
		auxRight = auxRight.Scale(-1)
	}
	auxUp := auxViewDir.Cross(auxRight).Unit()
	// Verify right-handed orthonormal frame: right × up = viewDir.
	if auxRight.Cross(auxUp).Dot(auxViewDir) < 0 {
		auxUp = auxUp.Scale(-1)
	}

	center, diag := bodiesBoundsCenterDiag(bodies)
	style := v.DisplayStyle
	if style == "" {
		style = "hlr"
	}
	pRes := projectBodiesHLR(v.ID, bodies, auxRight, auxUp, auxViewDir, center, diag, v.Pos, scale, style)
	ctx := &viewEvalContext{
		right: auxRight, up: auxUp, viewDir: auxViewDir,
		modelCenter: center, scale: scale, pos: v.Pos,
		bodies: bodies,
	}
	ensureViewExtResult(pRes).ctx = ctx
	return pRes, ctx
}

func emitAuxiliaryMarkerPrims(v *DrawingView) []DrawPrim {
	if v == nil || v.Kind != "auxiliary" || v.Ext == nil || v.Ext.Auxiliary == nil {
		return nil
	}
	aux := v.Ext.Auxiliary
	dir := aux.End.Sub(aux.Start).Unit()
	if dir.Len() < 0.5 {
		dir = V2(1, 0)
	}
	// Viewing arrow perpendicular to the reference edge (pointing in viewing direction).
	perp := dir.Perp()
	if aux.Flip {
		perp = perp.Scale(-1)
	}
	mid := aux.Start.Add(aux.End).Scale(0.5)
	arrowBase := mid.Add(perp.Scale(11.0))
	arrowTip := mid.Add(perp.Scale(3.0))
	lblPos := arrowBase.Add(perp.Scale(3.8))
	lbl := strings.TrimSpace(aux.Label)
	if lbl == "" {
		lbl = "A"
	}
	return []DrawPrim{
		{Owner: v.ID, Kind: "line", Style: "center", Pts: []Vec2{aux.Start, aux.End}},
		{Owner: v.ID, Kind: "line", Style: "section_thick", Pts: []Vec2{arrowBase, arrowTip}},
		{Owner: v.ID, Kind: "arrow", Style: "section_thick", Pts: []Vec2{arrowBase, arrowTip}},
		{Owner: v.ID, Kind: "text", Style: "visible", Pts: []Vec2{lblPos}, Text: lbl, Size: 4.0, Anchor: "middle"},
	}
}

// --- 2. Extended Section Views (Offset / Half / Aligned) ---

// buildSectionViewExt dispatches offset, half, and aligned section views.
// Straight section views continue to use buildSectionView.
func buildSectionViewExt(v *DrawingView, pCtx *viewEvalContext, bodies []projectedBody, scale float64) (*ProjectedViewResult, *viewEvalContext) {
	sl := v.SectionLine
	mode := strings.ToLower(strings.TrimSpace(sl.Mode))
	switch mode {
	case "offset":
		return buildOffsetSectionView(v, pCtx, bodies, scale)
	case "half":
		return buildHalfSectionView(v, pCtx, bodies, scale)
	case "aligned":
		return buildAlignedSectionView(v, pCtx, bodies, scale)
	default:
		pRes, ctx := buildSectionView(v, pCtx, bodies, scale)
		ensureViewExtResult(pRes).ctx = ctx
		return pRes, ctx
	}
}

func sectionPolylinePoints(sl *SectionLineSpec) []Vec2 {
	if len(sl.Points) >= 2 {
		return sl.Points
	}
	mode := strings.ToLower(strings.TrimSpace(sl.Mode))
	a, b := sl.Start, sl.End
	mid := a.Add(b).Scale(0.5)
	dir := b.Sub(a)
	l := dir.Len()
	if l < 1e-3 {
		dir = V2(0, 20)
		l = 20
	}
	u := dir.Scale(1.0 / l)
	n := u.Perp()
	switch mode {
	case "offset":
		// Synthesize a 4-point stepped line if only Start/End were given.
		step := math.Max(4.0, l*0.18)
		p1 := mid.Sub(n.Scale(step * 0.5))
		p2 := mid.Add(n.Scale(step * 0.5))
		p0 := a.Sub(n.Scale(step * 0.5))
		p3 := b.Add(n.Scale(step * 0.5))
		return []Vec2{p0, p1, p2, p3}
	case "half":
		// L-shaped half cut: start -> center -> perpendicular end.
		return []Vec2{a, mid, mid.Add(n.Scale(l * 0.5))}
	case "aligned":
		// 135-degree bent cut if only Start/End were provided.
		leg := l * 0.5
		ang := -45.0 * math.Pi / 180.0
		p2 := mid.Add(u.Rotate(ang).Scale(leg))
		return []Vec2{a, mid, p2}
	default:
		return []Vec2{a, b}
	}
}

func sectionBasisFromDir(lineDir Vec3, pCtx *viewEvalContext, flip bool) (secRight, secUp, secViewDir Vec3) {
	cutN := lineDir.Cross(pCtx.viewDir).Unit()
	if flip {
		cutN = cutN.Scale(-1)
	}
	secViewDir = cutN
	if math.Abs(lineDir.Dot(pCtx.up)) > 0.707 {
		secUp = lineDir
		if secUp.Dot(pCtx.up) < 0 {
			secUp = secUp.Scale(-1)
		}
		secRight = secUp.Cross(secViewDir).Unit()
	} else {
		secRight = lineDir
		if secRight.Dot(pCtx.right) < 0 {
			secRight = secRight.Scale(-1)
		}
		secUp = secViewDir.Cross(secRight).Unit()
	}
	return secRight, secUp, secViewDir
}

// clipCapPositionsHalfSpace clips flat 9-float cap triangles to n·(p - origin) <= 0.
func clipCapPositionsHalfSpace(capPos []float64, origin, normal Vec3) []float64 {
	n := normal.Unit()
	if n.Len() < 0.5 || len(capPos) < 9 {
		return capPos
	}
	dist := func(p Vec3) float64 { return p.Sub(origin).Dot(n) }
	out := make([]float64, 0, len(capPos))
	const eps = 1e-6
	for i := 0; i+8 < len(capPos); i += 9 {
		poly := []Vec3{
			V3(capPos[i], capPos[i+1], capPos[i+2]),
			V3(capPos[i+3], capPos[i+4], capPos[i+5]),
			V3(capPos[i+6], capPos[i+7], capPos[i+8]),
		}
		var clipped []Vec3
		for k := 0; k < len(poly); k++ {
			a := poly[k]
			b := poly[(k+1)%len(poly)]
			da, db := dist(a), dist(b)
			inA, inB := da <= eps, db <= eps
			if inA {
				clipped = append(clipped, a)
			}
			if inA != inB && math.Abs(da-db) > 1e-12 {
				t := da / (da - db)
				clipped = append(clipped, a.Add(b.Sub(a).Scale(t)))
			}
		}
		for k := 1; k+1 < len(clipped); k++ {
			a, b, c := clipped[0], clipped[k], clipped[k+1]
			if b.Sub(a).Cross(c.Sub(a)).Len() > 1e-8 {
				out = append(out, a.X, a.Y, a.Z, b.X, b.Y, b.Z, c.X, c.Y, c.Z)
			}
		}
	}
	return out
}

func rotateCapPositionsAround(capPos []float64, origin, axis Vec3, rad float64) []float64 {
	if len(capPos) < 9 {
		return capPos
	}
	rot := RotateAxis4(axis, rad)
	out := make([]float64, len(capPos))
	for i := 0; i+2 < len(capPos); i += 3 {
		p := V3(capPos[i], capPos[i+1], capPos[i+2])
		q := origin.Add(rot.Transform(p.Sub(origin)))
		out[i], out[i+1], out[i+2] = q.X, q.Y, q.Z
	}
	return out
}

type sectionCompCap struct {
	compID string
	capPos []float64
}

func finishSectionHLRAndHatch(
	v *DrawingView,
	clippedBodies []projectedBody,
	origBodies []projectedBody,
	capsList []sectionCompCap,
	secRight, secUp, secViewDir Vec3,
	scale float64,
) (*ProjectedViewResult, *viewEvalContext) {
	center, diag := bodiesBoundsCenterDiag(clippedBodies)
	if len(clippedBodies) == 0 {
		center, diag = bodiesBoundsCenterDiag(origBodies)
	}
	style := v.DisplayStyle
	if style == "" {
		style = "hlr"
	}
	pRes := projectBodiesHLR(v.ID, clippedBodies, secRight, secUp, secViewDir, center, diag, v.Pos, scale, style)

	proj2 := func(p Vec3) Vec2 {
		rel := p.Sub(center)
		return V2(v.Pos.X+scale*rel.Dot(secRight), v.Pos.Y+scale*rel.Dot(secUp))
	}
	// Group caps by compID so multi-slab offset/aligned sections hatch continuously per component.
	byComp := make(map[string][]float64)
	var compOrder []string
	for _, cc := range capsList {
		if len(cc.capPos) < 9 {
			continue
		}
		if _, ok := byComp[cc.compID]; !ok {
			compOrder = append(compOrder, cc.compID)
		}
		byComp[cc.compID] = append(byComp[cc.compID], cc.capPos...)
	}
	hatchLines := []Line2D{}
	for ci, cid := range compOrder {
		capPos := byComp[cid]
		angleDeg := 45.0
		if ci%2 == 1 {
			angleDeg = 135.0
		}
		spacing := 2.5
		if ci%4 >= 2 {
			spacing = 3.2
		}
		tris2D := make([][3]Vec2, 0, len(capPos)/9)
		for i := 0; i+8 < len(capPos); i += 9 {
			a := proj2(V3(capPos[i], capPos[i+1], capPos[i+2]))
			b := proj2(V3(capPos[i+3], capPos[i+4], capPos[i+5]))
			c := proj2(V3(capPos[i+6], capPos[i+7], capPos[i+8]))
			if math.Abs(b.Sub(a).Cross(c.Sub(a))) > 1e-6 {
				tris2D = append(tris2D, [3]Vec2{a, b, c})
			}
		}
		hatchLines = append(hatchLines, generateScanlineHatch(tris2D, angleDeg, spacing, cid)...)
	}
	pRes.HatchLines = hatchLines
	ctx := &viewEvalContext{
		right: secRight, up: secUp, viewDir: secViewDir,
		modelCenter: center, scale: scale, pos: v.Pos,
		bodies: clippedBodies,
	}
	ensureViewExtResult(pRes).ctx = ctx
	return pRes, ctx
}

// buildOffsetSectionView slices bodies along stepped parallel cutting planes.
func buildOffsetSectionView(v *DrawingView, pCtx *viewEvalContext, bodies []projectedBody, scale float64) (*ProjectedViewResult, *viewEvalContext) {
	sl := v.SectionLine
	pts := sectionPolylinePoints(sl)
	pScale := pCtx.scale
	if pScale <= 0 {
		pScale = 1.0
	}
	unproj := func(sp Vec2) Vec3 {
		dx := (sp.X - pCtx.pos.X) / pScale
		dy := (sp.Y - pCtx.pos.Y) / pScale
		return pCtx.modelCenter.Add(pCtx.right.Scale(dx)).Add(pCtx.up.Scale(dy))
	}

	pts3 := make([]Vec3, len(pts))
	for i, p := range pts {
		pts3[i] = unproj(p)
	}
	// Primary cutting direction from the first non-degenerate segment.
	mainDir := pts3[1].Sub(pts3[0]).Unit()
	if mainDir.Len() < 0.5 {
		mainDir = pCtx.up
	}
	secRight, secUp, secViewDir := sectionBasisFromDir(mainDir, pCtx, sl.FlipDir)

	// Collect cutting segments parallel to mainDir (ignoring perpendicular jog segments).
	type cutSeg struct {
		a, b Vec3
	}
	var segs []cutSeg
	for i := 0; i+1 < len(pts3); i++ {
		d := pts3[i+1].Sub(pts3[i])
		if d.Len() < 1e-4 {
			continue
		}
		if math.Abs(d.Unit().Dot(mainDir)) > 0.5 {
			a, b := pts3[i], pts3[i+1]
			if b.Sub(a).Dot(mainDir) < 0 {
				a, b = b, a
			}
			segs = append(segs, cutSeg{a: a, b: b})
		}
	}
	if len(segs) == 0 {
		return buildSectionView(v, pCtx, bodies, scale)
	}
	sort.Slice(segs, func(i, j int) bool {
		return segs[i].a.Dot(mainDir) < segs[j].a.Dot(mainDir)
	})

	var clippedBodies []projectedBody
	var capsList []sectionCompCap

	for si, seg := range segs {
		cutPlane := PlaneFromNormal(seg.a, secViewDir)
		for _, b := range bodies {
			sec := SectionSlice(b.meshes, cutPlane)
			if len(sec.Bodies) == 0 {
				continue
			}
			slabMeshes := sec.Bodies
			slabCaps := sec.CapPositions
			// Clip left wall for segments after the first.
			if si > 0 {
				// Keep (p - seg.a) · mainDir >= 0  <=>  (-mainDir) · (p - seg.a) <= 0
				leftPlane := PlaneFromNormal(seg.a, mainDir.Scale(-1))
				slLeft := SectionSlice(slabMeshes, leftPlane)
				slabMeshes = slLeft.Bodies
				slabCaps = clipCapPositionsHalfSpace(slabCaps, seg.a, mainDir.Scale(-1))
			}
			// Clip right wall for segments before the last.
			if si+1 < len(segs) {
				// Keep (p - seg.b) · mainDir <= 0
				rightPlane := PlaneFromNormal(seg.b, mainDir)
				slRight := SectionSlice(slabMeshes, rightPlane)
				slabMeshes = slRight.Bodies
				slabCaps = clipCapPositionsHalfSpace(slabCaps, seg.b, mainDir)
			}
			if len(slabMeshes) > 0 {
				tess := make([]*Tessellation, len(slabMeshes))
				for k, m := range slabMeshes {
					tess[k] = m.BuildTessellation(fmt.Sprintf("%s_off%d_%d", b.compID, si, k))
				}
				clippedBodies = append(clippedBodies, projectedBody{
					compID: b.compID, color: b.color, meshes: slabMeshes, tess: tess,
				})
			}
			if len(slabCaps) >= 9 {
				capsList = append(capsList, sectionCompCap{compID: b.compID, capPos: slabCaps})
			}
		}
	}

	return finishSectionHLRAndHatch(v, clippedBodies, bodies, capsList, secRight, secUp, secViewDir, scale)
}

// buildHalfSectionView cuts one half of the part and keeps the other half uncut.
func buildHalfSectionView(v *DrawingView, pCtx *viewEvalContext, bodies []projectedBody, scale float64) (*ProjectedViewResult, *viewEvalContext) {
	sl := v.SectionLine
	pts := sectionPolylinePoints(sl)
	pScale := pCtx.scale
	if pScale <= 0 {
		pScale = 1.0
	}
	unproj := func(sp Vec2) Vec3 {
		dx := (sp.X - pCtx.pos.X) / pScale
		dy := (sp.Y - pCtx.pos.Y) / pScale
		return pCtx.modelCenter.Add(pCtx.right.Scale(dx)).Add(pCtx.up.Scale(dy))
	}

	p0 := unproj(pts[0])
	corner := unproj(pts[1])
	if len(pts) == 2 {
		corner = p0.Add(corner).Scale(0.5)
	}
	lineDir := corner.Sub(p0).Unit()
	if lineDir.Len() < 0.5 {
		lineDir = pCtx.up
	}
	secRight, secUp, secViewDir := sectionBasisFromDir(lineDir, pCtx, sl.FlipDir)
	cutPlane := PlaneFromNormal(p0, secViewDir)

	// Split plane at corner perpendicular to lineDir:
	// cutSide: (p - corner)·lineDir <= 0 (the side containing p0)
	// uncutSide: (p - corner)·(-lineDir) <= 0 (the opposite half)
	cutSplitPlane := PlaneFromNormal(corner, lineDir)
	uncutSplitPlane := PlaneFromNormal(corner, lineDir.Scale(-1))

	var combinedBodies []projectedBody
	var capsList []sectionCompCap

	for _, b := range bodies {
		// Sectioned half
		sec := SectionSlice(b.meshes, cutPlane)
		if len(sec.Bodies) > 0 {
			halfCut := SectionSlice(sec.Bodies, cutSplitPlane)
			if len(halfCut.Bodies) > 0 {
				combinedBodies = append(combinedBodies, projectedBody{
					compID: b.compID, color: b.color, meshes: halfCut.Bodies, tess: halfCut.BodyTess,
				})
			}
			halfCaps := clipCapPositionsHalfSpace(sec.CapPositions, corner, lineDir)
			if len(halfCaps) >= 9 {
				capsList = append(capsList, sectionCompCap{compID: b.compID, capPos: halfCaps})
			}
		}
		// Uncut exterior half
		halfUncut := SectionSlice(b.meshes, uncutSplitPlane)
		if len(halfUncut.Bodies) > 0 {
			combinedBodies = append(combinedBodies, projectedBody{
				compID: b.compID, color: b.color, meshes: halfUncut.Bodies, tess: halfUncut.BodyTess,
			})
		}
	}

	pRes, ctx := finishSectionHLRAndHatch(v, combinedBodies, bodies, capsList, secRight, secUp, secViewDir, scale)
	// Emit separating centerline on the half-section view at the split plane.
	rel := corner.Sub(ctx.modelCenter)
	split2D := V2(v.Pos.X+scale*rel.Dot(secRight), v.Pos.Y+scale*rel.Dot(secUp))
	if math.Abs(lineDir.Dot(secUp)) > 0.5 {
		// Split is horizontal (separating top/bottom halves)
		ensureViewExtResult(pRes).Prims = append(ensureViewExtResult(pRes).Prims, DrawPrim{
			Owner: v.ID, Kind: "line", Style: "center",
			Pts: []Vec2{V2(pRes.BoundsMin.X-3, split2D.Y), V2(pRes.BoundsMax.X+3, split2D.Y)},
		})
	} else {
		// Split is vertical (separating left/right halves)
		ensureViewExtResult(pRes).Prims = append(ensureViewExtResult(pRes).Prims, DrawPrim{
			Owner: v.ID, Kind: "line", Style: "center",
			Pts: []Vec2{V2(split2D.X, pRes.BoundsMin.Y-3), V2(split2D.X, pRes.BoundsMax.Y+3)},
		})
	}
	return pRes, ctx
}

// buildAlignedSectionView slices along a two-leg bent cutting line and revolves
// the second leg into the primary section plane so true lengths appear unforeshortened.
func buildAlignedSectionView(v *DrawingView, pCtx *viewEvalContext, bodies []projectedBody, scale float64) (*ProjectedViewResult, *viewEvalContext) {
	sl := v.SectionLine
	pts := sectionPolylinePoints(sl)
	if len(pts) < 3 {
		return buildSectionView(v, pCtx, bodies, scale)
	}
	pScale := pCtx.scale
	if pScale <= 0 {
		pScale = 1.0
	}
	unproj := func(sp Vec2) Vec3 {
		dx := (sp.X - pCtx.pos.X) / pScale
		dy := (sp.Y - pCtx.pos.Y) / pScale
		return pCtx.modelCenter.Add(pCtx.right.Scale(dx)).Add(pCtx.up.Scale(dy))
	}

	p0 := unproj(pts[0])
	vertex := unproj(pts[1])
	p2 := unproj(pts[2])

	d1 := vertex.Sub(p0).Unit()
	d2 := p2.Sub(vertex).Unit()
	if d1.Len() < 0.5 || d2.Len() < 0.5 {
		return buildSectionView(v, pCtx, bodies, scale)
	}

	secRight, secUp, secViewDir := sectionBasisFromDir(d1, pCtx, sl.FlipDir)
	cutN1 := secViewDir
	cutN2 := d2.Cross(pCtx.viewDir).Unit()
	if sl.FlipDir {
		cutN2 = cutN2.Scale(-1)
	}

	// Signed angle from d1 to d2 around parent viewDir; revolving leg 2 by -theta aligns d2 onto d1.
	bendAxis := pCtx.viewDir.Unit()
	theta := math.Atan2(bendAxis.Dot(d1.Cross(d2)), d1.Dot(d2))

	cutPlane1 := PlaneFromNormal(vertex, cutN1)
	cutPlane2 := PlaneFromNormal(vertex, cutN2)
	split1 := PlaneFromNormal(vertex, d1)           // keeps (p-vertex)·d1 <= 0 (leg 1 side)
	split2 := PlaneFromNormal(vertex, d2.Scale(-1)) // keeps (p-vertex)·d2 >= 0 (leg 2 side)

	var combinedBodies []projectedBody
	var capsList []sectionCompCap

	for _, b := range bodies {
		// Leg 1 (stationary)
		sec1 := SectionSlice(b.meshes, cutPlane1)
		if len(sec1.Bodies) > 0 {
			leg1 := SectionSlice(sec1.Bodies, split1)
			if len(leg1.Bodies) > 0 {
				combinedBodies = append(combinedBodies, projectedBody{
					compID: b.compID, color: b.color, meshes: leg1.Bodies, tess: leg1.BodyTess,
				})
			}
			caps1 := clipCapPositionsHalfSpace(sec1.CapPositions, vertex, d1)
			if len(caps1) >= 9 {
				capsList = append(capsList, sectionCompCap{compID: b.compID, capPos: caps1})
			}
		}

		// Leg 2 (sliced along leg 2, then revolved into leg 1 plane by -theta)
		sec2 := SectionSlice(b.meshes, cutPlane2)
		if len(sec2.Bodies) > 0 {
			leg2 := SectionSlice(sec2.Bodies, split2)
			if len(leg2.Bodies) > 0 {
				rotMeshes := make([]*Mesh, 0, len(leg2.Bodies))
				rotTess := make([]*Tessellation, 0, len(leg2.Bodies))
				for k, m := range leg2.Bodies {
					rm := RotateMeshAround(m, vertex, bendAxis, -theta)
					rotMeshes = append(rotMeshes, rm)
					rotTess = append(rotTess, rm.BuildTessellation(fmt.Sprintf("%s_aln%d", b.compID, k)))
				}
				combinedBodies = append(combinedBodies, projectedBody{
					compID: b.compID, color: b.color, meshes: rotMeshes, tess: rotTess,
				})
			}
			caps2 := clipCapPositionsHalfSpace(sec2.CapPositions, vertex, d2.Scale(-1))
			if len(caps2) >= 9 {
				caps2 = rotateCapPositionsAround(caps2, vertex, bendAxis, -theta)
				capsList = append(capsList, sectionCompCap{compID: b.compID, capPos: caps2})
			}
		}
	}

	return finishSectionHLRAndHatch(v, combinedBodies, bodies, capsList, secRight, secUp, secViewDir, scale)
}

func emitExtendedSectionLinePrims(v *DrawingView) []DrawPrim {
	if v == nil || v.Kind != "section" || v.SectionLine == nil || SectionLineIsStraight(v.SectionLine) {
		return nil
	}
	sl := v.SectionLine
	pts := sectionPolylinePoints(sl)
	if len(pts) < 2 {
		return nil
	}
	lbl := strings.TrimSpace(sl.Label)
	if lbl == "" {
		lbl = "A"
	}
	mode := strings.ToLower(strings.TrimSpace(sl.Mode))
	prims := []DrawPrim{
		{Owner: v.ID, Kind: "poly", Style: "section", Pts: pts},
	}
	// Thickened corner bends at every interior vertex (GB/ISO standard).
	for i := 1; i+1 < len(pts); i++ {
		p := pts[i]
		dPrev := pts[i-1].Sub(p).Unit()
		dNext := pts[i+1].Sub(p).Unit()
		prims = append(prims,
			DrawPrim{Owner: v.ID, Kind: "line", Style: "section_thick", Pts: []Vec2{p, p.Add(dPrev.Scale(3.5))}},
			DrawPrim{Owner: v.ID, Kind: "line", Style: "section_thick", Pts: []Vec2{p, p.Add(dNext.Scale(3.5))}},
		)
	}
	// Viewing arrows & labels at start (and at end for offset/aligned).
	emitEnd := func(pt, neighbor Vec2, flipSign float64) {
		dir := neighbor.Sub(pt).Unit()
		if dir.Len() < 0.5 {
			dir = V2(0, 1)
		}
		perp := dir.Perp().Scale(flipSign)
		if sl.FlipDir {
			perp = perp.Scale(-1)
		}
		tip := pt.Add(perp.Scale(6.0))
		lblPos := tip.Add(perp.Scale(3.5))
		prims = append(prims,
			DrawPrim{Owner: v.ID, Kind: "line", Style: "section_thick", Pts: []Vec2{pt, pt.Add(dir.Scale(4.0))}},
			DrawPrim{Owner: v.ID, Kind: "line", Style: "section_thick", Pts: []Vec2{pt, tip}},
			DrawPrim{Owner: v.ID, Kind: "arrow", Style: "section_thick", Pts: []Vec2{pt, tip}},
			DrawPrim{Owner: v.ID, Kind: "text", Style: "visible", Pts: []Vec2{lblPos}, Text: lbl, Size: 4.0, Anchor: "middle"},
		)
	}
	emitEnd(pts[0], pts[1], 1.0)
	if mode != "half" {
		emitEnd(pts[len(pts)-1], pts[len(pts)-2], -1.0)
	}
	return prims
}

// --- 3. Per-view modifiers: Tangent Edges, Broken-out Section, Alternate Position, Crop, Break ---

// applyViewModifiers runs all W2-E post-HLR modifiers on pv in SolidWorks order:
// tangent edge filtering -> broken-out sections -> alternate position overlays -> crop -> break.
func applyViewModifiers(
	v *DrawingView,
	parent *DrawingView,
	pv *ProjectedViewResult,
	ctx *viewEvalContext,
	resolver PartResolver,
) {
	if v == nil || pv == nil || pv.Error != "" {
		return
	}
	ext := v.Ext
	if ctx != nil {
		ensureViewExtResult(pv).ctx = ctx
	}
	if ext == nil {
		return
	}

	// 1. Tangent edge display mode (visible | phantom | removed)
	applyTangentEdgeMode(pv, ext.TangentEdges)

	// 2. Broken-out sections (require 3D viewEvalContext)
	if len(ext.BrokenOut) > 0 && ctx != nil && len(ctx.bodies) > 0 {
		for _, bo := range ext.BrokenOut {
			if bo != nil && len(bo.Points) >= 3 {
				applyBrokenOutSection(v, pv, ctx, bo)
			}
		}
	}

	// 3. Alternate position overlays (phantom lines)
	if len(ext.AltPositions) > 0 && ctx != nil {
		for _, ap := range ext.AltPositions {
			if ap != nil {
				applyAlternatePosition(v, parent, pv, ctx, ap, resolver)
			}
		}
	}

	// 4. Crop view (clip to circle or polygon)
	if ext.Crop != nil {
		applyViewCrop(v, pv, ext.Crop)
	}

	// 5. Break view (visually shorten while keeping unbroken dimension coordinates)
	if ext.Break != nil && len(ext.Break.Cuts) > 0 {
		applyViewBreak(v, pv, ext.Break)
	}
}

func applyTangentEdgeMode(pv *ProjectedViewResult, mode string) {
	m := NormalizeTangentEdgeMode(mode)
	if m == "visible" {
		return
	}
	vis := make([]Line2D, 0, len(pv.VisibleLines))
	for _, ln := range pv.VisibleLines {
		if ln.EdgeKind == "tangent" {
			if m == "phantom" {
				ln.EdgeKind = "phantom"
				ensureViewExtResult(pv).PhantomLines = append(ensureViewExtResult(pv).PhantomLines, ln)
			}
			continue
		}
		vis = append(vis, ln)
	}
	pv.VisibleLines = vis

	hid := make([]Line2D, 0, len(pv.HiddenLines))
	for _, ln := range pv.HiddenLines {
		if ln.EdgeKind == "tangent" {
			continue
		}
		hid = append(hid, ln)
	}
	pv.HiddenLines = hid
}

// --- 3a. Broken-out Section ---

func evalClosedCatmullRom(pts []Vec2, samplesPerEdge int) []Vec2 {
	n := len(pts)
	if n < 3 {
		return pts
	}
	if samplesPerEdge < 2 {
		samplesPerEdge = 6
	}
	out := make([]Vec2, 0, n*samplesPerEdge)
	for i := 0; i < n; i++ {
		p0 := pts[(i-1+n)%n]
		p1 := pts[i]
		p2 := pts[(i+1)%n]
		p3 := pts[(i+2)%n]
		for s := 0; s < samplesPerEdge; s++ {
			t := float64(s) / float64(samplesPerEdge)
			t2 := t * t
			t3 := t2 * t
			x := 0.5 * ((2 * p1.X) +
				(-p0.X+p2.X)*t +
				(2*p0.X-5*p1.X+4*p2.X-p3.X)*t2 +
				(-p0.X+3*p1.X-3*p2.X+p3.X)*t3)
			y := 0.5 * ((2 * p1.Y) +
				(-p0.Y+p2.Y)*t +
				(2*p0.Y-5*p1.Y+4*p2.Y-p3.Y)*t2 +
				(-p0.Y+3*p1.Y-3*p2.Y+p3.Y)*t3)
			out = append(out, V2(x, y))
		}
	}
	return out
}

func pointInPolygon2D(p Vec2, poly []Vec2) bool {
	n := len(poly)
	if n < 3 {
		return false
	}
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		pi, pj := poly[i], poly[j]
		if (pi.Y > p.Y) != (pj.Y > p.Y) {
			xInt := (pj.X-pi.X)*(p.Y-pi.Y)/(pj.Y-pi.Y) + pi.X
			if p.X < xInt {
				inside = !inside
			}
		}
		j = i
	}
	return inside
}

// clipSegmentByPolygon splits segment (a, b) against polygon edges and keeps
// sub-segments strictly inside (keepInside=true) or outside (keepInside=false).
func clipSegmentByPolygon(a, b Vec2, poly []Vec2, keepInside bool) [][2]Vec2 {
	n := len(poly)
	if n < 3 || a.Dist(b) < 1e-6 {
		return nil
	}
	splits := []float64{0.0, 1.0}
	for i := 0; i < n; i++ {
		c, d := poly[i], poly[(i+1)%n]
		if t, ok := segIntersect2DParam(a, b, c, d); ok && t > 1e-6 && t < 1-1e-6 {
			splits = append(splits, t)
		}
	}
	sort.Float64s(splits)
	uniq := splits[:0]
	for _, s := range splits {
		if len(uniq) == 0 || s-uniq[len(uniq)-1] > 1e-5 {
			uniq = append(uniq, s)
		}
	}
	if uniq[len(uniq)-1] < 1.0 {
		uniq[len(uniq)-1] = 1.0
	}
	d := b.Sub(a)
	var out [][2]Vec2
	for k := 0; k+1 < len(uniq); k++ {
		t0, t1 := uniq[k], uniq[k+1]
		if t1-t0 < 1e-5 {
			continue
		}
		mid := a.Add(d.Scale(0.5 * (t0 + t1)))
		if pointInPolygon2D(mid, poly) == keepInside {
			p0 := a.Add(d.Scale(t0))
			p1 := a.Add(d.Scale(t1))
			if len(out) > 0 && out[len(out)-1][1].Dist(p0) < 1e-4 {
				out[len(out)-1][1] = p1
			} else {
				out = append(out, [2]Vec2{p0, p1})
			}
		}
	}
	return out
}

func clipLinesByPolygon(in []Line2D, poly []Vec2, keepInside bool) []Line2D {
	out := make([]Line2D, 0, len(in))
	for _, ln := range in {
		for _, seg := range clipSegmentByPolygon(ln.A, ln.B, poly, keepInside) {
			out = append(out, Line2D{A: seg[0], B: seg[1], CompID: ln.CompID, EdgeKind: ln.EdgeKind})
		}
	}
	return out
}

func applyBrokenOutSection(v *DrawingView, pv *ProjectedViewResult, ctx *viewEvalContext, bo *BrokenOutSpec) {
	scale := pv.Scale
	if scale <= 0 {
		scale = 1.0
	}
	sheetPts := make([]Vec2, len(bo.Points))
	for i, p := range bo.Points {
		sheetPts[i] = v.Pos.Add(p.Scale(scale))
	}
	poly := sheetPts
	if bo.Spline && len(sheetPts) >= 3 {
		poly = evalClosedCatmullRom(sheetPts, 6)
	}
	if len(poly) < 3 {
		return
	}

	// Determine front-to-back extent along ctx.viewDir.
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	for _, b := range ctx.bodies {
		for _, m := range b.meshes {
			if m == nil {
				continue
			}
			for _, vtx := range m.Verts {
				z := vtx.Sub(ctx.modelCenter).Dot(ctx.viewDir)
				if z < minZ {
					minZ = z
				}
				if z > maxZ {
					maxZ = z
				}
			}
		}
	}
	if math.IsInf(maxZ, 0) {
		return
	}
	depth := bo.Depth
	if depth <= 0 {
		depth = 0.5 * (maxZ - minZ)
	}
	cutZ := maxZ - depth
	if cutZ <= minZ+1e-3 {
		cutZ = minZ + 0.1*(maxZ-minZ)
	}
	cutOrigin := ctx.modelCenter.Add(ctx.viewDir.Scale(cutZ))
	cutPlane := PlaneFromNormal(cutOrigin, ctx.viewDir)

	var slicedBodies []projectedBody
	var capsList []sectionCompCap
	for _, b := range ctx.bodies {
		sec := SectionSlice(b.meshes, cutPlane)
		if len(sec.Bodies) > 0 {
			slicedBodies = append(slicedBodies, projectedBody{
				compID: b.compID, color: b.color, meshes: sec.Bodies, tess: sec.BodyTess,
			})
		}
		if len(sec.CapPositions) >= 9 {
			capsList = append(capsList, sectionCompCap{compID: b.compID, capPos: sec.CapPositions})
		}
	}
	if len(slicedBodies) == 0 {
		return
	}

	_, diag := bodiesBoundsCenterDiag(ctx.bodies)
	style := v.DisplayStyle
	if style == "" {
		style = "hlr"
	}
	slicedRes := projectBodiesHLR(v.ID, slicedBodies, ctx.right, ctx.up, ctx.viewDir, ctx.modelCenter, diag, v.Pos, scale, style)
	applyTangentEdgeMode(slicedRes, v.Ext.TangentEdges)

	// Composite: outside poly from original view + inside poly from sectioned interior.
	pv.VisibleLines = append(clipLinesByPolygon(pv.VisibleLines, poly, false), clipLinesByPolygon(slicedRes.VisibleLines, poly, true)...)
	pv.HiddenLines = append(clipLinesByPolygon(pv.HiddenLines, poly, false), clipLinesByPolygon(slicedRes.HiddenLines, poly, true)...)

	// Cross-hatch the exposed interior cap clipped strictly inside the broken-out boundary.
	proj2 := func(p Vec3) Vec2 {
		rel := p.Sub(ctx.modelCenter)
		return V2(v.Pos.X+scale*rel.Dot(ctx.right), v.Pos.Y+scale*rel.Dot(ctx.up))
	}
	for ci, cc := range capsList {
		angleDeg := 45.0
		if ci%2 == 1 {
			angleDeg = 135.0
		}
		tris2D := make([][3]Vec2, 0, len(cc.capPos)/9)
		for i := 0; i+8 < len(cc.capPos); i += 9 {
			a := proj2(V3(cc.capPos[i], cc.capPos[i+1], cc.capPos[i+2]))
			b := proj2(V3(cc.capPos[i+3], cc.capPos[i+4], cc.capPos[i+5]))
			c := proj2(V3(cc.capPos[i+6], cc.capPos[i+7], cc.capPos[i+8]))
			if math.Abs(b.Sub(a).Cross(c.Sub(a))) > 1e-6 {
				tris2D = append(tris2D, [3]Vec2{a, b, c})
			}
		}
		hl := generateScanlineHatch(tris2D, angleDeg, 2.5, cc.compID)
		pv.HatchLines = append(pv.HatchLines, clipLinesByPolygon(hl, poly, true)...)
	}

	// Render the jagged/spline broken-out boundary curve.
	ensureViewExtResult(pv).Prims = append(ensureViewExtResult(pv).Prims, DrawPrim{
		Owner: bo.ID, Kind: "polygon", Style: "break", Pts: poly,
	})
}

// --- 3b. Alternate Position View ---

func applyAlternatePosition(
	v *DrawingView,
	parent *DrawingView,
	pv *ProjectedViewResult,
	ctx *viewEvalContext,
	ap *AltPositionSpec,
	resolver PartResolver,
) {
	var altBodies []projectedBody
	if ap.Exploded && v.SourceKind == "assembly" {
		// Re-resolve assembly with the requested exploded view pose.
		tmpView := *v
		tmpView.Exploded = true
		tmpView.ExplodeViewID = ap.ExplodeViewID
		if bodies, _, _, err := resolveViewBodies(&tmpView, parent, resolver); err == nil {
			altBodies = bodies
		}
	} else {
		compFilter := make(map[string]bool, len(ap.ComponentIDs))
		for _, id := range ap.ComponentIDs {
			compFilter[id] = true
		}
		rad := ap.RotDeg * math.Pi / 180.0
		hasRot := math.Abs(rad) > 1e-7 && ap.RotAxis.Len() > 1e-7
		hasOff := ap.Offset.Len() > 1e-7
		if !hasRot && !hasOff {
			return
		}
		xf := Identity4()
		if hasRot {
			xf = Translate4(ap.RotOrigin).Mul(RotateAxis4(ap.RotAxis, rad)).Mul(Translate4(ap.RotOrigin.Scale(-1)))
		}
		if hasOff {
			xf = Translate4(ap.Offset).Mul(xf)
		}
		for _, b := range ctx.bodies {
			if len(compFilter) > 0 && !compFilter[b.compID] {
				continue
			}
			meshes := make([]*Mesh, 0, len(b.meshes))
			tess := make([]*Tessellation, 0, len(b.meshes))
			for i, m := range b.meshes {
				if m == nil || len(m.Tris) == 0 {
					continue
				}
				tm := m.Transform(xf)
				meshes = append(meshes, tm)
				tess = append(tess, tm.BuildTessellation(fmt.Sprintf("%s_alt%d", b.compID, i)))
			}
			if len(meshes) > 0 {
				altBodies = append(altBodies, projectedBody{
					compID: b.compID, color: b.color, meshes: meshes, tess: tess,
				})
			}
		}
	}
	if len(altBodies) == 0 {
		return
	}

	_, diag := bodiesBoundsCenterDiag(altBodies)
	altRes := projectBodiesHLR(v.ID, altBodies, ctx.right, ctx.up, ctx.viewDir, ctx.modelCenter, diag, v.Pos, pv.Scale, "hlr")
	applyTangentEdgeMode(altRes, v.Ext.TangentEdges)

	vext := ensureViewExtResult(pv)
	for _, ln := range altRes.VisibleLines {
		ln.EdgeKind = "phantom"
		vext.PhantomLines = append(vext.PhantomLines, ln)
		expandViewBounds(pv, ln.A)
		expandViewBounds(pv, ln.B)
	}
}

func expandViewBounds(pv *ProjectedViewResult, p Vec2) {
	if p.X < pv.BoundsMin.X {
		pv.BoundsMin.X = p.X
	}
	if p.Y < pv.BoundsMin.Y {
		pv.BoundsMin.Y = p.Y
	}
	if p.X > pv.BoundsMax.X {
		pv.BoundsMax.X = p.X
	}
	if p.Y > pv.BoundsMax.Y {
		pv.BoundsMax.Y = p.Y
	}
}

// --- 3c. Crop View ---

func applyViewCrop(v *DrawingView, pv *ProjectedViewResult, crop *CropSpec) {
	scale := pv.Scale
	if scale <= 0 {
		scale = 1.0
	}
	shape := strings.ToLower(strings.TrimSpace(crop.Shape))
	if shape == "" {
		if len(crop.Points) >= 3 {
			shape = "polygon"
		} else {
			shape = "circle"
		}
	}

	if shape == "circle" {
		if crop.Radius <= 1e-4 {
			return
		}
		center := v.Pos.Add(crop.Center.Scale(scale))
		rad := crop.Radius * scale
		clipLines := func(in []Line2D) []Line2D {
			out := make([]Line2D, 0, len(in))
			for _, ln := range in {
				if a, b, ok := clipSegmentToCircle(ln.A, ln.B, center, rad); ok {
					out = append(out, Line2D{A: a, B: b, CompID: ln.CompID, EdgeKind: ln.EdgeKind})
				}
			}
			return out
		}
		pv.VisibleLines = clipLines(pv.VisibleLines)
		pv.HiddenLines = clipLines(pv.HiddenLines)
		pv.HatchLines = clipLines(pv.HatchLines)
		if pv.Ext != nil {
			pv.Ext.PhantomLines = clipLines(pv.Ext.PhantomLines)
		}
		if len(pv.ShadedTris) > 0 {
			kept := pv.ShadedTris[:0]
			for _, t := range pv.ShadedTris {
				c := t.A.Add(t.B).Add(t.C).Scale(1.0 / 3.0)
				if c.Dist(center) <= rad {
					kept = append(kept, t)
				}
			}
			pv.ShadedTris = kept
		}
		if len(pv.Circles) > 0 {
			kept := pv.Circles[:0]
			for _, c := range pv.Circles {
				if c.Center.Dist(center) <= rad+c.Radius {
					kept = append(kept, c)
				}
			}
			pv.Circles = kept
		}
		for k, a := range pv.anchors {
			if a.pos.Dist(center) > rad+1e-3 {
				delete(pv.anchors, k)
			}
		}
		pv.BoundsMin = center.Sub(V2(rad, rad))
		pv.BoundsMax = center.Add(V2(rad, rad))
		ensureViewExtResult(pv).Prims = append(ensureViewExtResult(pv).Prims, DrawPrim{
			Owner: v.ID, Kind: "circle", Style: "thin", Pts: []Vec2{center}, R: rad,
		})
	} else {
		if len(crop.Points) < 3 {
			return
		}
		poly := make([]Vec2, len(crop.Points))
		minP := V2(math.Inf(1), math.Inf(1))
		maxP := V2(math.Inf(-1), math.Inf(-1))
		for i, p := range crop.Points {
			sp := v.Pos.Add(p.Scale(scale))
			poly[i] = sp
			minP.X, minP.Y = math.Min(minP.X, sp.X), math.Min(minP.Y, sp.Y)
			maxP.X, maxP.Y = math.Max(maxP.X, sp.X), math.Max(maxP.Y, sp.Y)
		}
		pv.VisibleLines = clipLinesByPolygon(pv.VisibleLines, poly, true)
		pv.HiddenLines = clipLinesByPolygon(pv.HiddenLines, poly, true)
		pv.HatchLines = clipLinesByPolygon(pv.HatchLines, poly, true)
		if pv.Ext != nil {
			pv.Ext.PhantomLines = clipLinesByPolygon(pv.Ext.PhantomLines, poly, true)
		}
		if len(pv.ShadedTris) > 0 {
			kept := pv.ShadedTris[:0]
			for _, t := range pv.ShadedTris {
				c := t.A.Add(t.B).Add(t.C).Scale(1.0 / 3.0)
				if pointInPolygon2D(c, poly) {
					kept = append(kept, t)
				}
			}
			pv.ShadedTris = kept
		}
		if len(pv.Circles) > 0 {
			kept := pv.Circles[:0]
			for _, c := range pv.Circles {
				if pointInPolygon2D(c.Center, poly) {
					kept = append(kept, c)
				}
			}
			pv.Circles = kept
		}
		for k, a := range pv.anchors {
			if !pointInPolygon2D(a.pos, poly) {
				delete(pv.anchors, k)
			}
		}
		pv.BoundsMin, pv.BoundsMax = minP, maxP
		ensureViewExtResult(pv).Prims = append(ensureViewExtResult(pv).Prims, DrawPrim{
			Owner: v.ID, Kind: "polygon", Style: "thin", Pts: poly,
		})
	}
	pv.SnapPoints = collectSnapPoints(pv.VisibleLines)
	populateCompAnchors(pv)
}

// --- 3d. Break View ---

func buildBreakBands(cuts []BreakCut, axisName string, viewCenter, scale, gap float64) ([]breakBand, float64) {
	if gap <= 0 {
		gap = 5.0
	}
	type rawCut struct{ a, b float64 }
	var raw []rawCut
	for _, c := range cuts {
		ax := strings.ToLower(strings.TrimSpace(c.Axis))
		if ax == "" {
			ax = "x"
		}
		if ax != axisName {
			continue
		}
		a, b := c.From, c.To
		if a > b {
			a, b = b, a
		}
		if b-a < 1e-3 {
			continue
		}
		raw = append(raw, rawCut{viewCenter + a*scale, viewCenter + b*scale})
	}
	if len(raw) == 0 {
		return nil, 0
	}
	sort.Slice(raw, func(i, j int) bool { return raw[i].a < raw[j].a })
	merged := []rawCut{raw[0]}
	for _, rc := range raw[1:] {
		last := &merged[len(merged)-1]
		if rc.a <= last.b+1e-3 {
			if rc.b > last.b {
				last.b = rc.b
			}
		} else {
			merged = append(merged, rc)
		}
	}

	bands := make([]breakBand, 0, len(merged))
	totalShift := 0.0
	for _, rc := range merged {
		w := rc.b - rc.a
		g := gap
		if g >= w*0.85 {
			g = w * 0.5
		}
		shift := w - g
		if shift <= 1e-4 {
			continue
		}
		bands = append(bands, breakBand{
			rawFrom: rc.a,
			rawTo:   rc.b,
			shift:   shift,
			gap:     g,
		})
		totalShift += shift
	}
	off := 0.5 * totalShift
	for i := range bands {
		bands[i].brokenMin = bands[i].rawFrom + off
		bands[i].brokenMax = bands[i].brokenMin + bands[i].gap
		off -= bands[i].shift
	}
	return bands, totalShift
}

func clipSegmentAlongAxisBreaks(a, b Vec2, axis int, bands []breakBand, totalShift float64) [][2]Vec2 {
	if len(bands) == 0 {
		return [][2]Vec2{{a, b}}
	}
	coord := func(p Vec2) float64 {
		if axis == 0 {
			return p.X
		}
		return p.Y
	}
	shiftPt := func(p Vec2, delta float64) Vec2 {
		if axis == 0 {
			return V2(p.X+delta, p.Y)
		}
		return V2(p.X, p.Y+delta)
	}

	ca, cb := coord(a), coord(b)
	splits := []float64{0.0, 1.0}
	if math.Abs(cb-ca) > 1e-9 {
		for _, bd := range bands {
			for _, cut := range []float64{bd.rawFrom, bd.rawTo} {
				t := (cut - ca) / (cb - ca)
				if t > 1e-6 && t < 1-1e-6 {
					splits = append(splits, t)
				}
			}
		}
	}
	sort.Float64s(splits)
	uniq := splits[:0]
	for _, s := range splits {
		if len(uniq) == 0 || s-uniq[len(uniq)-1] > 1e-6 {
			uniq = append(uniq, s)
		}
	}
	if uniq[len(uniq)-1] < 1.0 {
		uniq[len(uniq)-1] = 1.0
	}

	d := b.Sub(a)
	var out [][2]Vec2
	for k := 0; k+1 < len(uniq); k++ {
		t0, t1 := uniq[k], uniq[k+1]
		if t1-t0 < 1e-6 {
			continue
		}
		tm := 0.5 * (t0 + t1)
		cm := ca + (cb-ca)*tm
		// Determine if cm is inside any cut band, and compute its shift offset.
		off := 0.5 * totalShift
		removed := false
		for _, bd := range bands {
			if cm < bd.rawFrom-1e-6 {
				break
			}
			if cm <= bd.rawTo+1e-6 {
				removed = true
				break
			}
			off -= bd.shift
		}
		if removed {
			continue
		}
		p0 := shiftPt(a.Add(d.Scale(t0)), off)
		p1 := shiftPt(a.Add(d.Scale(t1)), off)
		if p0.Dist(p1) > 1e-5 {
			out = append(out, [2]Vec2{p0, p1})
		}
	}
	return out
}

func breakLines(in []Line2D, bx []breakBand, sx float64, by []breakBand, sy float64) []Line2D {
	out := make([]Line2D, 0, len(in))
	for _, ln := range in {
		segsX := clipSegmentAlongAxisBreaks(ln.A, ln.B, 0, bx, sx)
		for _, s1 := range segsX {
			segsY := clipSegmentAlongAxisBreaks(s1[0], s1[1], 1, by, sy)
			for _, s2 := range segsY {
				out = append(out, Line2D{A: s2[0], B: s2[1], CompID: ln.CompID, EdgeKind: ln.EdgeKind})
			}
		}
	}
	return out
}

func makeBreakLinePolyline(fixedCoord, spanMin, spanMax float64, vertical bool, style string) []Vec2 {
	span := spanMax - spanMin
	if span < 1e-3 {
		return nil
	}
	pt := func(along, offset float64) Vec2 {
		if vertical {
			return V2(fixedCoord+offset, along)
		}
		return V2(along, fixedCoord+offset)
	}
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "straight":
		return []Vec2{pt(spanMin, 0), pt(spanMax, 0)}
	case "curve":
		const n = 24
		amp := math.Min(1.6, span*0.06)
		pts := make([]Vec2, n+1)
		for i := 0; i <= n; i++ {
			t := float64(i) / float64(n)
			along := spanMin + t*span
			off := amp * math.Sin(t*2.0*math.Pi)
			pts[i] = pt(along, off)
		}
		return pts
	case "small_zigzag":
		step := 4.5
		count := int(math.Max(2, math.Round(span/step)))
		amp := 0.9
		pts := make([]Vec2, 0, count*4+2)
		pts = append(pts, pt(spanMin, 0))
		for i := 0; i < count; i++ {
			t0 := spanMin + float64(i)*span/float64(count)
			t1 := spanMin + float64(i+1)*span/float64(count)
			tm := 0.5 * (t0 + t1)
			q := 0.16 * (t1 - t0)
			pts = append(pts, pt(tm-q, 0), pt(tm-0.3*q, amp), pt(tm+0.3*q, -amp), pt(tm+q, 0))
		}
		pts = append(pts, pt(spanMax, 0))
		return pts
	default: // "zigzag"
		amp := math.Min(2.2, math.Max(1.0, span*0.07))
		mid := 0.5 * (spanMin + spanMax)
		zw := math.Min(3.5, span*0.14)
		return []Vec2{
			pt(spanMin, 0),
			pt(mid-zw, 0),
			pt(mid-zw*0.35, amp),
			pt(mid+zw*0.35, -amp),
			pt(mid+zw, 0),
			pt(spanMax, 0),
		}
	}
}

func applyViewBreak(v *DrawingView, pv *ProjectedViewResult, brk *BreakSpec) {
	scale := pv.Scale
	if scale <= 0 {
		scale = 1.0
	}
	bx, sx := buildBreakBands(brk.Cuts, "x", v.Pos.X, scale, brk.Gap)
	by, sy := buildBreakBands(brk.Cuts, "y", v.Pos.Y, scale, brk.Gap)
	if len(bx) == 0 && len(by) == 0 {
		return
	}
	vext := ensureViewExtResult(pv)
	vext.breaksX, vext.totalShiftX = bx, sx
	vext.breaksY, vext.totalShiftY = by, sy

	pv.VisibleLines = breakLines(pv.VisibleLines, bx, sx, by, sy)
	pv.HiddenLines = breakLines(pv.HiddenLines, bx, sx, by, sy)
	pv.HatchLines = breakLines(pv.HatchLines, bx, sx, by, sy)
	vext.PhantomLines = breakLines(vext.PhantomLines, bx, sx, by, sy)

	if len(pv.ShadedTris) > 0 {
		kept := make([]ProjectedTri, 0, len(pv.ShadedTris))
		for _, t := range pv.ShadedTris {
			a, inA := pv.BreakSheetPoint(t.A)
			b, inB := pv.BreakSheetPoint(t.B)
			c, inC := pv.BreakSheetPoint(t.C)
			if inA && inB && inC {
				continue
			}
			// Drop triangles that straddle a cut gap.
			ca, _ := pv.BreakSheetPoint(t.A.Add(t.B).Add(t.C).Scale(1.0 / 3.0))
			_ = ca
			if (inA || inB || inC) || (a.Dist(b) > t.A.Dist(t.B)*1.5+1) {
				continue
			}
			t.A, t.B, t.C = a, b, c
			kept = append(kept, t)
		}
		pv.ShadedTris = kept
	}

	if len(pv.Circles) > 0 {
		kept := pv.Circles[:0]
		for _, c := range pv.Circles {
			mp, inGap := pv.BreakSheetPoint(c.Center)
			if !inGap {
				c.Center = mp
				kept = append(kept, c)
			}
		}
		pv.Circles = kept
	}

	// Shift dimension anchors visually while keeping their unbroken coordinates recoverable via UnbreakSheetPoint.
	for k, a := range pv.anchors {
		mp, inGap := pv.BreakSheetPoint(a.pos)
		if inGap {
			delete(pv.anchors, k)
			continue
		}
		a.pos = mp
		pv.anchors[k] = a
	}

	// Recompute broken bounds.
	has := false
	var mn, mx Vec2
	addPt := func(p Vec2) {
		if !has {
			mn, mx = p, p
			has = true
			return
		}
		mn.X, mn.Y = math.Min(mn.X, p.X), math.Min(mn.Y, p.Y)
		mx.X, mx.Y = math.Max(mx.X, p.X), math.Max(mx.Y, p.Y)
	}
	for _, ln := range pv.VisibleLines {
		addPt(ln.A)
		addPt(ln.B)
	}
	for _, ln := range vext.PhantomLines {
		addPt(ln.A)
		addPt(ln.B)
	}
	if has {
		pv.BoundsMin, pv.BoundsMax = mn, mx
	} else {
		pMin, _ := pv.BreakSheetPoint(pv.BoundsMin)
		pMax, _ := pv.BreakSheetPoint(pv.BoundsMax)
		pv.BoundsMin, pv.BoundsMax = pMin, pMax
	}

	// Emit break line symbols across each gap.
	pad := 2.2
	for _, bd := range bx {
		p1 := makeBreakLinePolyline(bd.brokenMin, pv.BoundsMin.Y-pad, pv.BoundsMax.Y+pad, true, brk.Style)
		p2 := makeBreakLinePolyline(bd.brokenMax, pv.BoundsMin.Y-pad, pv.BoundsMax.Y+pad, true, brk.Style)
		if len(p1) >= 2 {
			vext.Prims = append(vext.Prims, DrawPrim{Owner: v.ID, Kind: "poly", Style: "break", Pts: p1})
		}
		if len(p2) >= 2 {
			vext.Prims = append(vext.Prims, DrawPrim{Owner: v.ID, Kind: "poly", Style: "break", Pts: p2})
		}
	}
	for _, bd := range by {
		p1 := makeBreakLinePolyline(bd.brokenMin, pv.BoundsMin.X-pad, pv.BoundsMax.X+pad, false, brk.Style)
		p2 := makeBreakLinePolyline(bd.brokenMax, pv.BoundsMin.X-pad, pv.BoundsMax.X+pad, false, brk.Style)
		if len(p1) >= 2 {
			vext.Prims = append(vext.Prims, DrawPrim{Owner: v.ID, Kind: "poly", Style: "break", Pts: p1})
		}
		if len(p2) >= 2 {
			vext.Prims = append(vext.Prims, DrawPrim{Owner: v.ID, Kind: "poly", Style: "break", Pts: p2})
		}
	}

	pv.SnapPoints = collectSnapPoints(pv.VisibleLines)
	populateCompAnchors(pv)
}

// --- 4. Detailing Annotations Evaluation (Hatch, Ordinate, Chamfer, View Markers) ---

// evaluateDrawingSheetExt evaluates all sheet-level W2-E primitives (auxiliary
// arrows, offset/half/aligned section lines, area hatches, ordinate dims,
// chamfer dims) into res.ExtPrims.
func evaluateDrawingSheetExt(sh *DrawingSheet, res *DrawingBuildResult) {
	if sh == nil || res == nil {
		return
	}
	prims := []DrawPrim{}

	// View markers on parent views (auxiliary arrows + extended section lines).
	for _, v := range sh.Views {
		if v == nil {
			continue
		}
		if v.Kind == "auxiliary" {
			prims = append(prims, emitAuxiliaryMarkerPrims(v)...)
		}
		if v.Kind == "section" && !SectionLineIsStraight(v.SectionLine) {
			prims = append(prims, emitExtendedSectionLinePrims(v)...)
		}
	}

	if sh.Ext == nil {
		res.ExtPrims = prims
		return
	}

	// Area hatches / fills
	for _, h := range sh.Ext.Hatches {
		if h == nil {
			continue
		}
		prims = append(prims, evalAreaHatchPrims(h, res)...)
	}

	// Ordinate dimension sets
	for _, od := range sh.Ext.OrdinateDims {
		if od == nil {
			continue
		}
		prims = append(prims, evalOrdinateDimPrims(od, sh, res)...)
	}

	// Chamfer dimensions
	for _, cd := range sh.Ext.ChamferDims {
		if cd == nil {
			continue
		}
		prims = append(prims, evalChamferDimPrims(cd, sh, res)...)
	}

	res.ExtPrims = prims
}

func evalAreaHatchPrims(h *DrawingHatch, res *DrawingBuildResult) []DrawPrim {
	loops := h.Boundary
	// If no explicit polygon was supplied, infer the bounding box of the target view (or seed region).
	if len(loops) == 0 && h.ViewID != "" {
		if pv := res.Views[h.ViewID]; pv != nil && pv.Error == "" {
			mn, mx := pv.BoundsMin, pv.BoundsMax
			if mx.X-mn.X > 1e-3 && mx.Y-mn.Y > 1e-3 {
				loops = [][]Vec2{{
					V2(mn.X, mn.Y), V2(mx.X, mn.Y), V2(mx.X, mx.Y), V2(mn.X, mx.Y),
				}}
			}
		}
	}
	if len(loops) == 0 || len(loops[0]) < 3 {
		return nil
	}

	pat := strings.ToLower(strings.TrimSpace(h.Pattern))
	if pat == "" {
		pat = "steel"
	}
	scale := h.Scale
	if scale <= 0 {
		scale = 1.0
	}
	angle := h.Angle
	if angle == 0 && pat != "solid" {
		angle = 45.0
	}
	col := strings.TrimSpace(h.Color)

	if pat == "solid" {
		if col == "" {
			col = "#cbd5e1"
		}
		out := make([]DrawPrim, 0, len(loops))
		for _, loop := range loops {
			if len(loop) >= 3 {
				out = append(out, DrawPrim{
					Owner: h.ID, Kind: "fill", Style: "hatch", Pts: loop, Fill: col,
				})
			}
		}
		return out
	}

	tris := triangulateLoops(loops)
	if len(tris) == 0 {
		return nil
	}
	spacing := 2.5 * scale
	if spacing < 0.4 {
		spacing = 0.4
	}
	var lines []Line2D
	switch pat {
	case "crosshatch":
		lines = append(lines, generateScanlineHatch(tris, angle, spacing, h.ID)...)
		lines = append(lines, generateScanlineHatch(tris, angle+90.0, spacing, h.ID)...)
	case "aluminum":
		// ANSI38-inspired aluminum hatch: paired close lines with alternating gap.
		l1 := generateScanlineHatch(tris, angle, spacing*1.6, h.ID)
		// Offset tris slightly perpendicular to hatch angle for the paired line.
		rad := angle * math.Pi / 180.0
		shift := V2(-math.Sin(rad), math.Cos(rad)).Scale(spacing * 0.42)
		shiftedTris := make([][3]Vec2, len(tris))
		for i, t := range tris {
			shiftedTris[i] = [3]Vec2{t[0].Sub(shift), t[1].Sub(shift), t[2].Sub(shift)}
		}
		l2 := generateScanlineHatch(shiftedTris, angle, spacing*1.6, h.ID)
		for i := range l2 {
			l2[i].A = l2[i].A.Add(shift)
			l2[i].B = l2[i].B.Add(shift)
		}
		lines = append(lines, l1...)
		lines = append(lines, l2...)
	default: // "steel" | "ansi31" | "iso"
		lines = generateScanlineHatch(tris, angle, spacing, h.ID)
	}

	out := make([]DrawPrim, 0, len(lines)+len(loops))
	for _, ln := range lines {
		out = append(out, DrawPrim{
			Owner: h.ID, Kind: "line", Style: "hatch", Pts: []Vec2{ln.A, ln.B}, Fill: col,
		})
	}
	return out
}

func evalOrdinateDimPrims(od *DrawingOrdinateDim, sh *DrawingSheet, res *DrawingBuildResult) []DrawPrim {
	axis := strings.ToLower(strings.TrimSpace(od.Axis))
	if axis != "vertical" {
		axis = "horizontal"
	}
	pv := res.Views[od.ViewID]
	scale := sh.Scale
	if pv != nil && pv.Scale > 0 {
		scale = pv.Scale
	}
	if scale <= 0 {
		scale = 1.0
	}

	// Compute true unshortened origin & point coordinates.
	origTrue := od.Origin
	if pv != nil {
		origTrue = pv.UnbreakSheetPoint(od.Origin)
	}
	prec := od.Precision
	if prec <= 0 {
		prec = 2
	}

	type ordItem struct {
		pt      Vec2
		val     float64
		sortKey float64
		isOrig  bool
	}
	items := make([]ordItem, 0, len(od.Points)+1)
	if axis == "horizontal" {
		items = append(items, ordItem{pt: od.Origin, val: 0, sortKey: od.Origin.X, isOrig: true})
	} else {
		items = append(items, ordItem{pt: od.Origin, val: 0, sortKey: od.Origin.Y, isOrig: true})
	}
	values := make([]float64, 0, len(od.Points)+1)
	values = append(values, 0)
	for _, p := range od.Points {
		pTrue := p
		if pv != nil {
			pTrue = pv.UnbreakSheetPoint(p)
		}
		var d float64
		var sk float64
		if axis == "horizontal" {
			d = math.Abs(pTrue.X-origTrue.X) / scale
			sk = p.X
		} else {
			d = math.Abs(pTrue.Y-origTrue.Y) / scale
			sk = p.Y
		}
		values = append(values, math.Round(d*1000)/1000)
		items = append(items, ordItem{pt: p, val: d, sortKey: sk})
	}
	od.Values = values

	// Determine baseline coordinate if unset.
	base := od.Baseline
	if base == 0 {
		if axis == "horizontal" {
			minY := od.Origin.Y
			if pv != nil {
				minY = math.Min(minY, pv.BoundsMin.Y)
			}
			for _, p := range od.Points {
				minY = math.Min(minY, p.Y)
			}
			base = minY - 12.0
		} else {
			minX := od.Origin.X
			if pv != nil {
				minX = math.Min(minX, pv.BoundsMin.X)
			}
			for _, p := range od.Points {
				minX = math.Min(minX, p.X)
			}
			base = minX - 14.0
		}
	}

	// Sort items along axis to detect tight spacing and apply automatic jogs.
	sort.Slice(items, func(i, j int) bool { return items[i].sortKey < items[j].sortKey })
	const minSpacing = 4.2
	placedPos := make([]float64, len(items))
	for i, it := range items {
		pos := it.sortKey
		if i > 0 && pos < placedPos[i-1]+minSpacing {
			pos = placedPos[i-1] + minSpacing
		}
		placedPos[i] = pos
	}

	var prims []DrawPrim
	for i, it := range items {
		label := fmtExtNum(it.val, prec)
		if axis == "horizontal" {
			dir := 1.0
			if base < it.pt.Y {
				dir = -1.0
			}
			startY := it.pt.Y + dir*1.5
			endY := base
			xText := placedPos[i]
			if math.Abs(xText-it.pt.X) < 0.2 {
				prims = append(prims, DrawPrim{
					Owner: od.ID, Kind: "line", Style: "dim",
					Pts: []Vec2{V2(it.pt.X, startY), V2(it.pt.X, endY)},
				})
			} else {
				jog1Y := endY - dir*4.5
				jog2Y := endY - dir*2.0
				prims = append(prims, DrawPrim{
					Owner: od.ID, Kind: "poly", Style: "dim",
					Pts: []Vec2{V2(it.pt.X, startY), V2(it.pt.X, jog1Y), V2(xText, jog2Y), V2(xText, endY)},
				})
			}
			prims = append(prims, DrawPrim{
				Owner: od.ID, Kind: "text", Style: "dim",
				Pts: []Vec2{V2(xText, endY+dir*2.4)}, Text: label, Size: 3.0, Anchor: "middle",
			})
		} else {
			dir := 1.0
			if base < it.pt.X {
				dir = -1.0
			}
			startX := it.pt.X + dir*1.5
			endX := base
			yText := placedPos[i]
			if math.Abs(yText-it.pt.Y) < 0.2 {
				prims = append(prims, DrawPrim{
					Owner: od.ID, Kind: "line", Style: "dim",
					Pts: []Vec2{V2(startX, it.pt.Y), V2(endX, it.pt.Y)},
				})
			} else {
				jog1X := endX - dir*4.5
				jog2X := endX - dir*2.0
				prims = append(prims, DrawPrim{
					Owner: od.ID, Kind: "poly", Style: "dim",
					Pts: []Vec2{V2(startX, it.pt.Y), V2(jog1X, it.pt.Y), V2(jog2X, yText), V2(endX, yText)},
				})
			}
			anchor := "end"
			if dir > 0 {
				anchor = "start"
			}
			prims = append(prims, DrawPrim{
				Owner: od.ID, Kind: "text", Style: "dim",
				Pts: []Vec2{V2(endX+dir*1.5, yText-1.0)}, Text: label, Size: 3.0, Anchor: anchor,
			})
		}
	}
	return prims
}

// FormatChamferDimText formats a chamfer callout string.
func FormatChamferDimText(cd *DrawingChamferDim, scale float64) string {
	if cd == nil {
		return ""
	}
	if scale <= 0 {
		scale = 1.0
	}
	dist := cd.Distance
	ang := cd.Angle
	if dist <= 0 {
		dx := math.Abs(cd.P2.X-cd.P1.X) / scale
		dy := math.Abs(cd.P2.Y-cd.P1.Y) / scale
		if dx > 1e-4 && dy > 1e-4 {
			dist = dx
			if ang <= 0 {
				ang = math.Atan2(dy, dx) * 180.0 / math.Pi
			}
		} else {
			dist = cd.P1.Dist(cd.P2) / scale / math.Sqrt2
		}
	}
	if ang <= 0 {
		ang = 45.0
	}
	dStr := fmtExtNum(dist, 0)
	aStr := fmtExtNum(ang, 0)
	switch strings.ToLower(strings.TrimSpace(cd.Format)) {
	case "c":
		if math.Abs(ang-45.0) < 0.5 {
			return "C" + dStr
		}
		return fmt.Sprintf("C%s × %s°", dStr, aStr)
	case "dxd":
		d2 := dist * math.Tan(ang*math.Pi/180.0)
		return fmt.Sprintf("%s × %s", dStr, fmtExtNum(d2, 0))
	default: // "dxa"
		return fmt.Sprintf("%s × %s°", dStr, aStr)
	}
}

func evalChamferDimPrims(cd *DrawingChamferDim, sh *DrawingSheet, res *DrawingBuildResult) []DrawPrim {
	pv := res.Views[cd.ViewID]
	scale := sh.Scale
	if pv != nil && pv.Scale > 0 {
		scale = pv.Scale
	}
	if scale <= 0 {
		scale = 1.0
	}

	// Use unbroken distance when chamfer edge lies on a broken view.
	tmp := *cd
	if pv != nil && tmp.Distance <= 0 {
		tmp.P1 = pv.UnbreakSheetPoint(cd.P1)
		tmp.P2 = pv.UnbreakSheetPoint(cd.P2)
	}
	text := FormatChamferDimText(&tmp, scale)
	cd.Text = text

	mid := cd.P1.Add(cd.P2).Scale(0.5)
	tp := cd.TextPos
	if tp == (Vec2{}) {
		tp = mid.Add(V2(12, 10))
	}
	dirX := 1.0
	if tp.X < mid.X {
		dirX = -1.0
	}
	tw := math.Max(10.0, estimateTextWidthMM(text, 3.2, false)+2.0)
	shoulderEnd := V2(tp.X+dirX*tw, tp.Y)
	anchor := "start"
	textX := tp.X + 1.0
	if dirX < 0 {
		anchor = "end"
		textX = tp.X - 1.0
	}
	return []DrawPrim{
		{Owner: cd.ID, Kind: "poly", Style: "dim", Pts: []Vec2{mid, tp, shoulderEnd}},
		{Owner: cd.ID, Kind: "arrow", Style: "dim", Pts: []Vec2{tp, mid}},
		{Owner: cd.ID, Kind: "text", Style: "dim", Pts: []Vec2{V2(textX, tp.Y+1.2)}, Text: text, Size: 3.2, Anchor: anchor},
	}
}

// --- 5. Model Items Import (with deduplication) ---

// ImportModelItems imports driving sketch dimensions and feature parameters
// from the referenced .osd part directly onto viewID (or all part views if
// viewID is empty), deduplicating items already imported.
func ImportModelItems(
	doc *DrawingDoc,
	sheet *DrawingSheet,
	viewID string,
	build *DrawingBuildResult,
	resolver PartResolver,
) (importedCount int, err error) {
	if doc == nil || sheet == nil {
		return 0, fmt.Errorf("工程图或图纸为空")
	}
	if build == nil {
		build = doc.Rebuild(sheet.ID, resolver)
	}
	if sheet.Ext == nil {
		sheet.Ext = &DrawingSheetExt{}
	}
	if sheet.Ext.ImportedItems == nil {
		sheet.Ext.ImportedItems = make(map[string][]string)
	}

	var targets []*DrawingView
	if strings.TrimSpace(viewID) != "" {
		v := sheet.View(viewID)
		if v == nil {
			return 0, fmt.Errorf("未找到工程视图：%s", viewID)
		}
		targets = []*DrawingView{v}
	} else {
		for _, v := range sheet.Views {
			if v != nil && v.SourceKind != "assembly" && v.Kind != "detail" {
				targets = append(targets, v)
			}
		}
	}
	if len(targets) == 0 {
		return 0, fmt.Errorf("图纸上没有可导入模型项目的零件视图")
	}

	// Build global & per-view dedup sets.
	importedGlobal := make(map[string]bool)
	for _, keys := range sheet.Ext.ImportedItems {
		for _, k := range keys {
			importedGlobal[k] = true
		}
	}
	markImported := func(vid, key string) {
		importedGlobal[key] = true
		sheet.Ext.ImportedItems[vid] = append(sheet.Ext.ImportedItems[vid], key)
		importedCount++
	}
	hasImported := func(vid, key string) bool {
		if viewID == "" {
			return importedGlobal[key]
		}
		for _, k := range sheet.Ext.ImportedItems[vid] {
			if k == key {
				return true
			}
		}
		return false
	}

	for _, v := range targets {
		pv := build.Views[v.ID]
		if pv == nil || pv.Error != "" || pv.Ext == nil || pv.Ext.ctx == nil {
			continue
		}
		ctx := pv.Ext.ctx
		partDoc, _ := resolveDrawingPart(v, resolver)
		if partDoc == nil {
			continue
		}
		scale := pv.Scale
		if scale <= 0 {
			scale = 1.0
		}
		proj3 := func(p Vec3) Vec2 {
			rel := p.Sub(ctx.modelCenter)
			sp := V2(v.Pos.X+scale*rel.Dot(ctx.right), v.Pos.Y+scale*rel.Dot(ctx.up))
			bp, _ := pv.BreakSheetPoint(sp)
			return bp
		}

		// Track stagger offsets per view side so dimensions don't collide.
		topOff, rightOff, botOff := 7.0, 9.0, 7.0
		nextTop := func() float64 { y := pv.BoundsMax.Y + topOff; topOff += 6.5; return y }
		nextRight := func() float64 { x := pv.BoundsMax.X + rightOff; rightOff += 8.0; return x }
		nextBot := func() float64 { y := pv.BoundsMin.Y - botOff; botOff += 6.5; return y }

		// 1) Import driving sketch dimensions whose sketch plane faces this view.
		for _, sk := range partDoc.Sketches {
			if sk == nil {
				continue
			}
			skNorm := sk.Plane.Normal().Unit()
			if math.Abs(skNorm.Dot(ctx.viewDir)) < 0.707 {
				continue
			}
			for _, c := range sk.Constraints {
				if c == nil || !c.Driving || c.Value <= 1e-6 {
					continue
				}
				key := fmt.Sprintf("sk:%s:con:%s", sk.ID, c.ID)
				if hasImported(v.ID, key) {
					continue
				}
				switch c.Kind {
				case Distance:
					var p1w, p2w Vec3
					var ok bool
					if c.A.Entity != "" && c.B.Entity != "" {
						ea, eb := sk.Entity(c.A.Entity), sk.Entity(c.B.Entity)
						if ea != nil && eb != nil {
							pa, okA := ea.PointAt(c.A.Point)
							pb, okB := eb.PointAt(c.B.Point)
							if okA && okB {
								p1w, p2w, ok = sk.Plane.ToWorld(pa), sk.Plane.ToWorld(pb), true
							}
						}
					} else if len(c.Refs) >= 1 {
						if e := sk.Entity(c.Refs[0]); e != nil && len(e.Pts) >= 2 {
							p1w, p2w, ok = sk.Plane.ToWorld(e.Pts[0]), sk.Plane.ToWorld(e.Pts[len(e.Pts)-1]), true
						}
					}
					if !ok {
						continue
					}
					p1, p2 := proj3(p1w), proj3(p2w)
					if p1.Dist(p2) < 0.2 {
						continue
					}
					dimKind := "linear"
					var tp Vec2
					if math.Abs(p1.Y-p2.Y) <= math.Abs(p1.X-p2.X)*0.25 || c.Dir == "horizontal" {
						dimKind = "horizontal"
						tp = V2(0.5*(p1.X+p2.X), nextTop())
					} else if math.Abs(p1.X-p2.X) <= math.Abs(p1.Y-p2.Y)*0.25 || c.Dir == "vertical" {
						dimKind = "vertical"
						tp = V2(nextRight(), 0.5*(p1.Y+p2.Y))
					} else {
						tp = p1.Add(p2).Scale(0.5).Add(V2(0, 8.0))
					}
					dim := &DrawingDimension{
						ID: doc.NewID("dim"), ViewID: v.ID, Kind: dimKind,
						P1: p1, P2: p2, TextPos: tp, Value: c.Value, Status: "local",
					}
					_ = pv.BindDimension(v, dim)
					dim.Value = c.Value
					sheet.Dimensions = append(sheet.Dimensions, dim)
					markImported(v.ID, key)

				case Radius, Diameter:
					if len(c.Refs) == 0 {
						continue
					}
					e := sk.Entity(c.Refs[0])
					if e == nil || len(e.Pts) == 0 {
						continue
					}
					cw := sk.Plane.ToWorld(e.Pts[0])
					c2 := proj3(cw)
					rModel := e.RadiusAt()
					if rModel <= 1e-4 {
						if c.Kind == Diameter {
							rModel = c.Value * 0.5
						} else {
							rModel = c.Value
						}
					}
					kind := "radius"
					if c.Kind == Diameter {
						kind = "diameter"
					}
					tp := V2(nextRight(), c2.Y+4.0)
					dim := &DrawingDimension{
						ID: doc.NewID("dim"), ViewID: v.ID, Kind: kind,
						P1: c2, P2: c2.Add(V2(rModel*scale, 0)),
						Center: c2, Radius: rModel * scale,
						TextPos: tp, Value: c.Value, Status: "local",
					}
					_ = pv.BindDimension(v, dim)
					dim.Value = c.Value
					sheet.Dimensions = append(sheet.Dimensions, dim)
					markImported(v.ID, key)
				}
			}
		}

		// 2) Import feature parameters (extrude depth, hole specs, fillet radius, chamfer distance, shell thickness).
		for _, f := range partDoc.Features {
			if f == nil || f.Suppressed {
				continue
			}
			switch f.Kind {
			case FeatExtrude:
				if f.Depth <= 1e-4 {
					continue
				}
				key := fmt.Sprintf("feat:%s:depth", f.ID)
				if hasImported(v.ID, key) {
					continue
				}
				sk := partDoc.Sketch(f.SketchID)
				if sk == nil {
					continue
				}
				norm := sk.Plane.Normal().Unit()
				// Extrude depth is visible in views perpendicular to the extrusion normal.
				if math.Abs(norm.Dot(ctx.viewDir)) > 0.35 {
					continue
				}
				dir := norm
				if f.Reverse {
					dir = dir.Scale(-1)
				}
				p0w := sk.Plane.Origin
				p1w := p0w.Add(dir.Scale(f.Depth))
				if f.Midplane {
					p0w = sk.Plane.Origin.Add(dir.Scale(-0.5 * f.Depth))
					p1w = sk.Plane.Origin.Add(dir.Scale(0.5 * f.Depth))
				}
				p1, p2 := proj3(p0w), proj3(p1w)
				if p1.Dist(p2) < 0.2 {
					continue
				}
				dimKind := "horizontal"
				var tp Vec2
				if math.Abs(p1.Y-p2.Y) > math.Abs(p1.X-p2.X) {
					dimKind = "vertical"
					tp = V2(nextRight(), 0.5*(p1.Y+p2.Y))
				} else {
					tp = V2(0.5*(p1.X+p2.X), nextBot())
				}
				dim := &DrawingDimension{
					ID: doc.NewID("dim"), ViewID: v.ID, Kind: dimKind,
					P1: p1, P2: p2, TextPos: tp, Value: f.Depth, Status: "local",
				}
				_ = pv.BindDimension(v, dim)
				dim.Value = f.Depth
				sheet.Dimensions = append(sheet.Dimensions, dim)
				markImported(v.ID, key)

			case FeatHole:
				if f.HoleDiameter <= 1e-4 {
					continue
				}
				key := fmt.Sprintf("feat:%s:hole", f.ID)
				if hasImported(v.ID, key) {
					continue
				}
				sk := partDoc.Sketch(f.SketchID)
				if sk == nil {
					continue
				}
				if math.Abs(sk.Plane.Normal().Unit().Dot(ctx.viewDir)) < 0.707 {
					continue
				}
				// Locate first hole circle center.
				center2 := v.Pos
				rad2 := f.HoleDiameter * 0.5 * scale
				anchor := v.Pos
				if len(pv.Circles) > 0 {
					bestDiff := math.Inf(1)
					for _, c := range pv.Circles {
						if diff := math.Abs(2*c.ModelR - f.HoleDiameter); diff < bestDiff {
							bestDiff = diff
							center2 = c.Center
							rad2 = c.Radius
							anchor = c.Center.Add(V2(c.Radius*0.707, c.Radius*0.707))
						}
					}
				} else if len(sk.Entities) > 0 && len(sk.Entities[0].Pts) > 0 {
					center2 = proj3(sk.Plane.ToWorld(sk.Entities[0].Pts[0]))
					anchor = center2.Add(V2(rad2*0.707, rad2*0.707))
				}
				tp := V2(nextRight(), anchor.Y+6.0)
				hc := &DrawingHoleCallout{
					ID:               doc.NewID("hc"),
					ViewID:           v.ID,
					Center:           center2,
					Radius:           rad2,
					Anchor:           anchor,
					Elbow:            V2(tp.X-4.0, tp.Y),
					TextPos:          tp,
					Diameter:         f.HoleDiameter,
					Depth:            f.Depth,
					Through:          f.Through,
					Counterbore:      f.Counterbore,
					CounterboreDepth: f.CounterboreDepth,
					Countersink:      f.Countersink,
					CountersinkAngle: f.CountersinkAngle,
					Count:            1,
				}
				hc.Text = FormatHoleCalloutText(hc)
				sheet.HoleCallouts = append(sheet.HoleCallouts, hc)
				markImported(v.ID, key)

			case FeatFillet:
				if f.Radius <= 1e-4 {
					continue
				}
				key := fmt.Sprintf("feat:%s:fillet", f.ID)
				if hasImported(v.ID, key) {
					continue
				}
				anchor := V2(pv.BoundsMax.X, pv.BoundsMax.Y)
				if len(f.Edges) > 0 && f.Edges[0].Mid() != (Vec3{}) {
					anchor = proj3(f.Edges[0].Mid())
				}
				dim := &DrawingDimension{
					ID: doc.NewID("dim"), ViewID: v.ID, Kind: "radius",
					P1: anchor, P2: anchor.Add(V2(f.Radius*scale, 0)),
					Center: anchor, Radius: f.Radius * scale,
					TextPos: V2(nextRight(), anchor.Y+5.0),
					Value:   f.Radius, Prefix: "R", Status: "local",
				}
				_ = pv.BindDimension(v, dim)
				dim.Value = f.Radius
				sheet.Dimensions = append(sheet.Dimensions, dim)
				markImported(v.ID, key)

			case FeatChamfer:
				if f.Distance <= 1e-4 {
					continue
				}
				key := fmt.Sprintf("feat:%s:chamfer", f.ID)
				if hasImported(v.ID, key) {
					continue
				}
				p1 := V2(pv.BoundsMax.X-f.Distance*scale, pv.BoundsMax.Y)
				p2 := V2(pv.BoundsMax.X, pv.BoundsMax.Y-f.Distance*scale)
				if len(f.Edges) > 0 && f.Edges[0].Mid() != (Vec3{}) {
					m2 := proj3(f.Edges[0].Mid())
					p1 = m2.Sub(V2(1.5, -1.5))
					p2 = m2.Add(V2(1.5, -1.5))
				}
				cd := &DrawingChamferDim{
					ID: doc.NewID("chm"), ViewID: v.ID,
					P1: p1, P2: p2, TextPos: V2(nextRight(), pv.BoundsMax.Y+4.0),
					Distance: f.Distance, Angle: 45.0, Format: "dxa",
				}
				cd.Text = FormatChamferDimText(cd, scale)
				sheet.Ext.ChamferDims = append(sheet.Ext.ChamferDims, cd)
				markImported(v.ID, key)

			case FeatShell:
				if f.Thickness <= 1e-4 {
					continue
				}
				key := fmt.Sprintf("feat:%s:shell", f.ID)
				if hasImported(v.ID, key) {
					continue
				}
				sheet.Notes = append(sheet.Notes, &DrawingNote{
					ID: doc.NewID("note"), ViewID: v.ID,
					Pos:      V2(pv.BoundsMin.X, nextBot()),
					Text:     fmt.Sprintf("壁厚 %s mm", fmtExtNum(f.Thickness, 0)),
					FontSize: 3.2,
				})
				markImported(v.ID, key)
			}
		}
	}

	return importedCount, nil
}

// --- 6. Export Parity: SVG, ASCII DXF, Vector PDF ---

func formatSVGDash(dash []float64) string {
	if len(dash) == 0 {
		return ""
	}
	parts := make([]string, len(dash))
	for i, d := range dash {
		parts[i] = strconv.FormatFloat(d, 'f', -1, 64)
	}
	return strings.Join(parts, " ")
}

func writeDrawPrimsSVG(bw *bufio.Writer, prims []DrawPrim, fy func(float64) float64) {
	for _, p := range prims {
		w, dash, col := DrawPrimStyle(p.Style)
		if p.Fill != "" && p.Kind != "fill" {
			col = p.Fill
		}
		dashAttr := ""
		if len(dash) > 0 {
			dashAttr = fmt.Sprintf(` stroke-dasharray="%s"`, formatSVGDash(dash))
		}
		switch p.Kind {
		case "line":
			if len(p.Pts) >= 2 {
				fmt.Fprintf(bw, `      <line x1="%.3f" y1="%.3f" x2="%.3f" y2="%.3f" stroke="%s" stroke-width="%.2f"%s fill="none"/>`+"\n",
					p.Pts[0].X, fy(p.Pts[0].Y), p.Pts[1].X, fy(p.Pts[1].Y), col, w, dashAttr)
			}
		case "poly":
			if len(p.Pts) >= 2 {
				var sb strings.Builder
				for i, pt := range p.Pts {
					if i > 0 {
						sb.WriteByte(' ')
					}
					fmt.Fprintf(&sb, "%.3f,%.3f", pt.X, fy(pt.Y))
				}
				fmt.Fprintf(bw, `      <polyline points="%s" stroke="%s" stroke-width="%.2f"%s fill="none"/>`+"\n",
					sb.String(), col, w, dashAttr)
			}
		case "polygon":
			if len(p.Pts) >= 3 {
				var sb strings.Builder
				for i, pt := range p.Pts {
					if i > 0 {
						sb.WriteByte(' ')
					}
					fmt.Fprintf(&sb, "%.3f,%.3f", pt.X, fy(pt.Y))
				}
				fmt.Fprintf(bw, `      <polygon points="%s" stroke="%s" stroke-width="%.2f"%s fill="none"/>`+"\n",
					sb.String(), col, w, dashAttr)
			}
		case "fill":
			if len(p.Pts) >= 3 {
				fillCol := p.Fill
				if fillCol == "" {
					fillCol = "#cbd5e1"
				}
				var sb strings.Builder
				for i, pt := range p.Pts {
					if i > 0 {
						sb.WriteByte(' ')
					}
					fmt.Fprintf(&sb, "%.3f,%.3f", pt.X, fy(pt.Y))
				}
				fmt.Fprintf(bw, `      <polygon points="%s" fill="%s" fill-opacity="0.65" stroke="none"/>`+"\n",
					sb.String(), fillCol)
			}
		case "circle":
			if len(p.Pts) >= 1 && p.R > 0 {
				fmt.Fprintf(bw, `      <circle cx="%.3f" cy="%.3f" r="%.3f" stroke="%s" stroke-width="%.2f"%s fill="none"/>`+"\n",
					p.Pts[0].X, fy(p.Pts[0].Y), p.R, col, w, dashAttr)
			}
		case "arrow":
			if len(p.Pts) >= 2 {
				writeSVGArrow(bw, p.Pts[0], p.Pts[1], fy, 2.8, 0.95)
			}
		case "text":
			if len(p.Pts) >= 1 && p.Text != "" {
				sz := p.Size
				if sz <= 0 {
					sz = 3.2
				}
				anc := p.Anchor
				if anc == "" {
					anc = "start"
				}
				transform := ""
				if p.Rot != 0 {
					transform = fmt.Sprintf(` transform="rotate(%.6f %.3f %.3f)"`, -p.Rot, p.Pts[0].X, fy(p.Pts[0].Y))
				}
				fmt.Fprintf(bw, `      <text x="%.3f" y="%.3f" fill="%s" stroke="none" font-size="%.2f" text-anchor="%s"%s>%s</text>`+"\n",
					p.Pts[0].X, fy(p.Pts[0].Y), col, sz, anc, transform, xmlEscapeText(p.Text))
			}
		}
	}
}

func writeDrawingViewExtSVG(bw *bufio.Writer, pv *ProjectedViewResult, fy func(float64) float64) {
	if pv == nil || pv.Ext == nil {
		return
	}
	if len(pv.Ext.PhantomLines) > 0 {
		fmt.Fprintln(bw, `      <g class="phantom" stroke="#333344" stroke-width="0.18" stroke-dasharray="6 1 0.8 1 0.8 1" fill="none">`)
		for _, ln := range pv.Ext.PhantomLines {
			fmt.Fprintf(bw, "        <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\"/>\n",
				ln.A.X, fy(ln.A.Y), ln.B.X, fy(ln.B.Y))
		}
		fmt.Fprintln(bw, "      </g>")
	}
	if len(pv.Ext.Prims) > 0 {
		fmt.Fprintln(bw, `      <g class="view-ext">`)
		writeDrawPrimsSVG(bw, pv.Ext.Prims, fy)
		fmt.Fprintln(bw, "      </g>")
	}
}

func writeDrawingSheetExtSVG(bw *bufio.Writer, build *DrawingBuildResult, fy func(float64) float64) {
	if build == nil || len(build.ExtPrims) == 0 {
		return
	}
	fmt.Fprintln(bw, `  <g id="drawing-views-ext">`)
	writeDrawPrimsSVG(bw, build.ExtPrims, fy)
	fmt.Fprintln(bw, "  </g>")
}

func dxfLayerForStyle(style string) string {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "phantom":
		return "PHANTOM"
	case "break":
		return "BREAK"
	case "hatch":
		return "HATCH"
	case "center":
		return "CENTER"
	case "section", "section_thick":
		return "SECTION"
	case "hidden":
		return "HIDDEN"
	case "dim":
		return "DIMENSION"
	default:
		return "VISIBLE"
	}
}

func writeDrawPrimsDXF(
	prims []DrawPrim,
	dxfLine func(string, Vec2, Vec2),
	dxfCircle func(string, Vec2, float64),
	dxfText func(string, Vec2, float64, string),
) {
	for _, p := range prims {
		layer := dxfLayerForStyle(p.Style)
		switch p.Kind {
		case "line":
			if len(p.Pts) >= 2 {
				dxfLine(layer, p.Pts[0], p.Pts[1])
			}
		case "poly":
			for i := 0; i+1 < len(p.Pts); i++ {
				dxfLine(layer, p.Pts[i], p.Pts[i+1])
			}
		case "polygon":
			for i := 0; i < len(p.Pts); i++ {
				dxfLine(layer, p.Pts[i], p.Pts[(i+1)%len(p.Pts)])
			}
		case "fill":
			// Export dense hatch fill lines + outline for ASCII R12 DXF solid fill parity.
			for i := 0; i < len(p.Pts); i++ {
				dxfLine("HATCH", p.Pts[i], p.Pts[(i+1)%len(p.Pts)])
			}
			if tris := triangulateLoops([][]Vec2{p.Pts}); len(tris) > 0 {
				for _, ln := range generateScanlineHatch(tris, 45.0, 0.8, "") {
					dxfLine("HATCH", ln.A, ln.B)
				}
			}
		case "circle":
			if len(p.Pts) >= 1 && p.R > 0 {
				dxfCircle(layer, p.Pts[0], p.R)
			}
		case "arrow":
			if len(p.Pts) >= 2 {
				from, tip := p.Pts[0], p.Pts[1]
				dir := tip.Sub(from).Unit()
				if dir.Len() >= 0.5 {
					base := tip.Sub(dir.Scale(2.8))
					perp := dir.Perp().Scale(0.95)
					dxfLine(layer, tip, base.Add(perp))
					dxfLine(layer, tip, base.Sub(perp))
					dxfLine(layer, base.Add(perp), base.Sub(perp))
				}
			}
		case "text":
			if len(p.Pts) >= 1 && p.Text != "" {
				sz := p.Size
				if sz <= 0 {
					sz = 3.2
				}
				dxfText(layer, p.Pts[0], sz, p.Text)
			}
		}
	}
}

func writeDrawingViewExtDXF(
	pv *ProjectedViewResult,
	dxfLine func(string, Vec2, Vec2),
	dxfCircle func(string, Vec2, float64),
	dxfText func(string, Vec2, float64, string),
) {
	if pv == nil || pv.Ext == nil {
		return
	}
	for _, ln := range pv.Ext.PhantomLines {
		dxfLine("PHANTOM", ln.A, ln.B)
	}
	writeDrawPrimsDXF(pv.Ext.Prims, dxfLine, dxfCircle, dxfText)
}

func writeDrawingSheetExtDXF(
	build *DrawingBuildResult,
	dxfLine func(string, Vec2, Vec2),
	dxfCircle func(string, Vec2, float64),
	dxfText func(string, Vec2, float64, string),
) {
	if build == nil || len(build.ExtPrims) == 0 {
		return
	}
	writeDrawPrimsDXF(build.ExtPrims, dxfLine, dxfCircle, dxfText)
}

func renderPDFDrawPrims(c *pdfCanvas, prims []DrawPrim) {
	for _, p := range prims {
		w, dash, col := DrawPrimStyle(p.Style)
		if p.Fill != "" && p.Kind != "fill" {
			col = p.Fill
		}
		c.save()
		c.setStrokeHex(col)
		c.setLineWidth(w)
		if len(dash) > 0 {
			c.setDash(dash...)
		} else {
			c.clearDash()
		}
		switch p.Kind {
		case "line":
			if len(p.Pts) >= 2 {
				c.line(p.Pts[0].X, p.Pts[0].Y, p.Pts[1].X, p.Pts[1].Y)
			}
		case "poly":
			if len(p.Pts) >= 2 {
				c.polylineStroke(p.Pts)
			}
		case "polygon":
			if len(p.Pts) >= 3 {
				c.polygonStroke(p.Pts)
			}
		case "fill":
			if len(p.Pts) >= 3 {
				fillCol := p.Fill
				if fillCol == "" {
					fillCol = "#cbd5e1"
				}
				c.setFillHex(fillCol)
				c.polygonFill(p.Pts)
			}
		case "circle":
			if len(p.Pts) >= 1 && p.R > 0 {
				c.circleStroke(p.Pts[0].X, p.Pts[0].Y, p.R)
			}
		case "arrow":
			if len(p.Pts) >= 2 {
				c.arrow(p.Pts[0], p.Pts[1], 2.8, 0.95)
			}
		case "text":
			if len(p.Pts) >= 1 && p.Text != "" {
				sz := p.Size
				if sz <= 0 {
					sz = 3.2
				}
				anc := p.Anchor
				if anc == "" {
					anc = "start"
				}
				c.setFillHex(col)
				at := p.Pts[0]
				if p.Rot != 0 {
					sn, cs := math.Sincos(p.Rot * math.Pi / 180)
					fmt.Fprintf(&c.buf, "%.9f %.9f %.9f %.9f %s %s cm\n", cs, sn, -sn, cs, pdfNum(at.X*pdfMMToPt), pdfNum(at.Y*pdfMMToPt))
					at = Vec2{}
				}
				c.text(at.X, at.Y, sz, p.Style == "section" || p.Style == "visible", anc, p.Text)
			}
		}
		c.restore()
	}
}

func renderPDFViewExt(c *pdfCanvas, pv *ProjectedViewResult) {
	if pv == nil || pv.Ext == nil {
		return
	}
	if len(pv.Ext.PhantomLines) > 0 {
		c.save()
		c.setStrokeHex("#333344")
		c.setLineWidth(0.18)
		c.setDash(6.0, 1.0, 0.8, 1.0, 0.8, 1.0)
		for _, ln := range pv.Ext.PhantomLines {
			c.line(ln.A.X, ln.A.Y, ln.B.X, ln.B.Y)
		}
		c.restore()
	}
	if len(pv.Ext.Prims) > 0 {
		renderPDFDrawPrims(c, pv.Ext.Prims)
	}
}

func renderPDFSheetExt(c *pdfCanvas, build *DrawingBuildResult) {
	if build == nil || len(build.ExtPrims) == 0 {
		return
	}
	renderPDFDrawPrims(c, build.ExtPrims)
}

// --- port-drawing-ext: Missing Manufacturing Annotations & Tables (Weld, Hole Callout, Centerline, Hole Table, Revision Table) ---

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
	Pos       Vec2   `json:"pos"` // reference line end in sheet mm
}

// Older sheets can have an elbow and no reference end. Draw the default
// horizontal line without modifying the saved annotation.
func (w *DrawingWeld) referenceLine() (Vec2, Vec2) {
	elbow, end := w.Elbow, w.Pos
	if elbow.Len() < 1e-6 {
		elbow = V2(end.X-18, end.Y)
		if end == (Vec2{}) {
			elbow = w.Anchor.Add(V2(12, 12))
		}
	}
	if end == (Vec2{}) || end.Dist(elbow) < 10 {
		end = elbow.Add(V2(20, 0))
	}
	return elbow, end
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

func roundExtDimVal(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1000) / 1000
}

func extFaceGroupBoundsAndCentroid(tess *Tessellation, fg FaceGroup) (centroid, lo, hi Vec3) {
	if tess == nil || fg.TriCount <= 0 || len(tess.Positions) < (fg.TriStart+fg.TriCount)*9 {
		return fg.Origin, fg.Origin, fg.Origin
	}
	var sum Vec3
	totalA := 0.0
	first := true
	for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount; ti++ {
		base := ti * 9
		a := V3(tess.Positions[base], tess.Positions[base+1], tess.Positions[base+2])
		b := V3(tess.Positions[base+3], tess.Positions[base+4], tess.Positions[base+5])
		c := V3(tess.Positions[base+6], tess.Positions[base+7], tess.Positions[base+8])
		for _, p := range []Vec3{a, b, c} {
			if first {
				lo, hi = p, p
				first = false
			} else {
				lo = V3(math.Min(lo.X, p.X), math.Min(lo.Y, p.Y), math.Min(lo.Z, p.Z))
				hi = V3(math.Max(hi.X, p.X), math.Max(hi.Y, p.Y), math.Max(hi.Z, p.Z))
			}
		}
		area := b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
		if area > 1e-12 {
			sum = sum.Add(a.Add(b).Add(c).Scale(area / 3.0))
			totalA += area
		}
	}
	if totalA > 1e-12 {
		return sum.Scale(1.0 / totalA), lo, hi
	}
	return lo.Add(hi).Scale(0.5), lo, hi
}

func extSplitFaceGroupComponents(tess *Tessellation, fg FaceGroup, singleCentroid Vec3) []Vec3 {
	if !fg.Disconnected || tess == nil || fg.TriCount <= 1 || len(tess.Positions) < (fg.TriStart+fg.TriCount)*9 {
		return []Vec3{singleCentroid}
	}
	type vKey struct{ x, y, z int64 }
	q := func(v float64) int64 { return int64(math.Round(v * 1000)) }
	n := fg.TriCount
	vertToTris := make(map[vKey][]int, n*2)
	triVerts := make([][3]vKey, n)
	triCenter := make([]Vec3, n)
	triArea := make([]float64, n)
	for i := 0; i < n; i++ {
		base := (fg.TriStart + i) * 9
		a := V3(tess.Positions[base], tess.Positions[base+1], tess.Positions[base+2])
		b := V3(tess.Positions[base+3], tess.Positions[base+4], tess.Positions[base+5])
		c := V3(tess.Positions[base+6], tess.Positions[base+7], tess.Positions[base+8])
		ka := vKey{q(a.X), q(a.Y), q(a.Z)}
		kb := vKey{q(b.X), q(b.Y), q(b.Z)}
		kc := vKey{q(c.X), q(c.Y), q(c.Z)}
		triVerts[i] = [3]vKey{ka, kb, kc}
		vertToTris[ka] = append(vertToTris[ka], i)
		vertToTris[kb] = append(vertToTris[kb], i)
		vertToTris[kc] = append(vertToTris[kc], i)
		triCenter[i] = a.Add(b).Add(c).Scale(1.0 / 3.0)
		triArea[i] = b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
	}
	visited := make([]bool, n)
	var centers []Vec3
	for seed := 0; seed < n; seed++ {
		if visited[seed] {
			continue
		}
		visited[seed] = true
		queue := []int{seed}
		var sum Vec3
		areaSum := 0.0
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			a := triArea[cur]
			if a < 1e-12 {
				a = 1e-12
			}
			sum = sum.Add(triCenter[cur].Scale(a))
			areaSum += a
			for _, vk := range triVerts[cur] {
				for _, nb := range vertToTris[vk] {
					if !visited[nb] {
						visited[nb] = true
						queue = append(queue, nb)
					}
				}
			}
		}
		if areaSum > 0 {
			centers = append(centers, sum.Scale(1.0/areaSum))
		}
	}
	if len(centers) == 0 {
		return []Vec3{singleCentroid}
	}
	return centers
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

func matchPartHoleSpec(view *DrawingView, diam float64, resolver PartResolver) (depth float64, through bool, cbore, cboreD, csink, csinkAng float64) {
	part, build := resolveDrawingPart(view, resolver)
	if part == nil {
		return 0, true, 0, 0, 0, 0
	}
	for _, f := range part.Features {
		if f == nil || f.Suppressed || f.Kind != FeatHole {
			continue
		}
		if math.Abs(f.HoleDiameter-diam) < 0.25 || (f.Counterbore > 0 && math.Abs(f.Counterbore-diam) < 0.25) || (f.Countersink > 0 && math.Abs(f.Countersink-diam) < 0.25) {
			return f.Depth, f.Through, f.Counterbore, f.CounterboreDepth, f.Countersink, f.CountersinkAngle
		}
	}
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
	if build != nil && len(build.Bodies) > 0 {
		bMin, bMax := build.Bodies[0].Bounds()
		if bMax.Sub(bMin).Len() > 0 {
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
		Diameter:         roundExtDimVal(diam),
		Depth:            roundExtDimVal(depth),
		Through:          through,
		Counterbore:      roundExtDimVal(cbore),
		CounterboreDepth: roundExtDimVal(cboreD),
		Countersink:      roundExtDimVal(csink),
		CountersinkAngle: roundExtDimVal(csinkAng),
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
		if b.X < a.X-1e-4 || (math.Abs(b.X-a.X) < 1e-4 && b.Y < a.Y) {
			a, b = b, a
		}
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
		type seg struct {
			a, b Vec2
			dir  Vec2
			len  float64
			mid  Vec2
		}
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

		w := proj.BoundsMax.X - proj.BoundsMin.X
		h := proj.BoundsMax.Y - proj.BoundsMin.Y
		if len(proj.Circles) > 0 {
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
			Diameter:         roundExtDimVal(holes[i].diam),
			Depth:            roundExtDimVal(depth),
			Through:          through,
			Counterbore:      roundExtDimVal(cbore),
			CounterboreDepth: roundExtDimVal(cboreD),
			Countersink:      roundExtDimVal(csink),
			CountersinkAngle: roundExtDimVal(csinkAng),
		}
		holes[i].spec = FormatHoleCalloutText(hc)
	}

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

	uOrigin := proj.UnbreakSheetPoint(origin)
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
		uCenter := proj.UnbreakSheetPoint(h.center)
		mx := roundExtDimVal((uCenter.X - uOrigin.X) / scale)
		my := roundExtDimVal((uCenter.Y - uOrigin.Y) / scale)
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

// --- Export parity for Weld, Hole Callout, Centerline, Hole Table, Revision Table ---

func holeTableColWidths() []float64 { return []float64{16, 20, 20, 48} }
func holeTableHeaders() []string    { return []string{"标签", "X", "Y", "尺寸"} }
func revTableColWidths() []float64  { return []float64{14, 14, 52, 24, 22} }
func revTableHeaders() []string     { return []string{"区域", "版本", "说明", "日期", "批准"} }
func fmtHoleCoord(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

func sanitizePDFExtAnnotationText(s string) string {
	r := strings.NewReplacer(
		"Ⓜ", "(M)",
		"Ⓛ", "(L)",
		"↧", "DP ",
		"⌴", "CBORE ",
		"⌵", "CSINK ",
	)
	return r.Replace(s)
}

func writeDrawingExtAnnotationsSVG(bw *bufio.Writer, sh *DrawingSheet, fy func(float64) float64) {
	if sh == nil {
		return
	}
	// Centerlines
	if len(sh.Centerlines) > 0 {
		fmt.Fprintln(bw, `  <g id="centerlines" stroke="#225588" stroke-width="0.18" stroke-dasharray="5 1.2 1 1.2" fill="none">`)
		for _, cl := range sh.Centerlines {
			if cl == nil {
				continue
			}
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\"/>\n",
				cl.P1.X, fy(cl.P1.Y), cl.P2.X, fy(cl.P2.Y))
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Weld Symbols (ISO 2553 / AWS)
	if len(sh.Welds) > 0 {
		fmt.Fprintln(bw, `  <g id="welds" stroke="#111111" fill="none">`)
		for _, w := range sh.Welds {
			if w == nil {
				continue
			}
			elbow, refEnd := w.referenceLine()
			fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.28\"/>\n",
				w.Anchor.X, fy(w.Anchor.Y), elbow.X, fy(elbow.Y), refEnd.X, fy(refEnd.Y))
			writeSVGArrow(bw, elbow, w.Anchor, fy, 2.8, 0.9)
			if w.AllAround {
				fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"1.5\" stroke-width=\"0.25\"/>\n",
					elbow.X, fy(elbow.Y))
			}
			if w.FieldWeld {
				fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.28\"/>\n",
					elbow.X, fy(elbow.Y), elbow.X, fy(elbow.Y+5.5))
				fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"#111111\" stroke=\"none\"/>\n",
					elbow.X, fy(elbow.Y+5.5), elbow.X+4.0, fy(elbow.Y+4.3), elbow.X, fy(elbow.Y+3.0))
			}
			midX := (elbow.X + refEnd.X) * 0.5
			drawSide := func(below bool) {
				sign := 1.0
				if below {
					sign = -1.0
				}
				y0 := elbow.Y
				switch w.WeldType {
				case "v_groove":
					fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.3\"/>\n",
						midX-2.5, fy(y0+sign*3.5), midX, fy(y0), midX+2.5, fy(y0+sign*3.5))
				case "bevel":
					fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.3\"/>\n",
						midX-1.5, fy(y0+sign*3.5), midX-1.5, fy(y0), midX+2.2, fy(y0+sign*3.5))
				case "square":
					fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n",
						midX-1.2, fy(y0), midX-1.2, fy(y0+sign*3.5))
					fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n",
						midX+1.2, fy(y0), midX+1.2, fy(y0+sign*3.5))
				case "plug":
					yBot := y0
					if below {
						yBot = y0 - 3.0
					}
					fmt.Fprintf(bw, "    <rect x=\"%.3f\" y=\"%.3f\" width=\"4.4\" height=\"3.0\" stroke-width=\"0.3\"/>\n",
						midX-2.2, fy(yBot+3.0))
				case "spot":
					fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"1.6\" stroke-width=\"0.3\"/>\n",
						midX, fy(y0+sign*1.8))
				default:
					fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"none\" stroke-width=\"0.3\"/>\n",
						midX-2.0, fy(y0), midX-2.0, fy(y0+sign*3.6), midX+2.0, fy(y0))
				}
				if w.Size != "" {
					fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" text-anchor=\"end\">%s</text>\n",
						midX-3.0, fy(y0+sign*1.2)+1.0, xmlEscapeText(w.Size))
				}
				if w.Length != "" {
					lp := w.Length
					if w.Pitch != "" {
						lp += "-" + w.Pitch
					}
					fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\">%s</text>\n",
						midX+3.2, fy(y0+sign*1.2)+1.0, xmlEscapeText(lp))
				}
			}
			if w.Side == "other" {
				drawSide(false)
			} else if w.Side == "both" {
				drawSide(true)
				drawSide(false)
			} else {
				drawSide(true)
			}
			if w.TailNote != "" {
				dirX := 1.0
				if refEnd.X < elbow.X {
					dirX = -1.0
				}
				fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.28\"/>\n",
					refEnd.X+dirX*3.0, fy(refEnd.Y+2.5), refEnd.X, fy(refEnd.Y), refEnd.X+dirX*3.0, fy(refEnd.Y-2.5))
				anchor := "start"
				if dirX < 0 {
					anchor = "end"
				}
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" text-anchor=\"%s\">%s</text>\n",
					refEnd.X+dirX*3.6, fy(refEnd.Y)+1.0, anchor, xmlEscapeText(w.TailNote))
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Hole Callouts
	if len(sh.HoleCallouts) > 0 {
		fmt.Fprintln(bw, `  <g id="hole-callouts" stroke="#111111" fill="none">`)
		for _, hc := range sh.HoleCallouts {
			if hc == nil {
				continue
			}
			txt := FormatHoleCalloutText(hc)
			fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.22\"/>\n",
				hc.Anchor.X, fy(hc.Anchor.Y), hc.Elbow.X, fy(hc.Elbow.Y), hc.TextPos.X, fy(hc.TextPos.Y))
			writeSVGArrow(bw, hc.Elbow, hc.Anchor, fy, 2.8, 0.9)
			anchor := "start"
			tx := hc.TextPos.X + 1.0
			if hc.TextPos.X < hc.Elbow.X {
				anchor = "end"
				tx = hc.TextPos.X - 1.0
			}
			fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.2\" text-anchor=\"%s\">%s</text>\n",
				tx, fy(hc.TextPos.Y)-0.8, anchor, xmlEscapeText(txt))
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Hole Tables
	if len(sh.HoleTables) > 0 {
		fmt.Fprintln(bw, `  <g id="hole-tables" stroke="#111111" fill="none">`)
		colW := holeTableColWidths()
		headers := holeTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		for _, ht := range sh.HoleTables {
			if ht == nil {
				continue
			}
			o := ht.Origin
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n", o.X, fy(o.Y), o.X+10, fy(o.Y))
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n", o.X, fy(o.Y), o.X, fy(o.Y+10))
			writeSVGArrow(bw, o, V2(o.X+10, o.Y), fy, 2.5, 0.8)
			writeSVGArrow(bw, o, V2(o.X, o.Y+10), fy, 2.5, 0.8)
			fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.6\">%s</text>\n",
				o.X-2.0, fy(o.Y)+3.2, xmlEscapeText(ht.OriginLabel))

			for _, row := range ht.Rows {
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#1d4ed8\" stroke=\"none\" font-size=\"2.8\" font-weight=\"bold\">%s</text>\n",
					row.CenterSheet.X+2.0, fy(row.CenterSheet.Y)-2.0, xmlEscapeText(row.Tag))
			}

			nRows := len(ht.Rows)
			if ht.ShowHeader {
				nRows++
			}
			topSVG := fy(ht.Pos.Y)
			leftX := ht.Pos.X
			fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.5\"/>\n",
				leftX, topSVG, totalW, float64(nRows)*rowH)
			curRow := 0
			if ht.ShowHeader {
				cx := leftX
				for i, h := range headers {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, topSVG+rowH*0.7, xmlEscapeText(h))
					cx += colW[i]
				}
				curRow++
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.4\"/>\n",
					leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
			}
			for _, row := range ht.Rows {
				vals := []string{row.Tag, fmtHoleCoord(row.X), fmtHoleCoord(row.Y), row.Size}
				yText := topSVG + float64(curRow)*rowH + rowH*0.7
				cx := leftX
				for i, v := range vals {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.6\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, yText, xmlEscapeText(v))
					cx += colW[i]
				}
				curRow++
				if curRow < nRows {
					fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
						leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
				}
			}
			cx := leftX
			for i := 0; i+1 < len(colW); i++ {
				cx += colW[i]
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
					cx, topSVG, cx, topSVG+float64(nRows)*rowH)
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Revision Tables
	if len(sh.RevisionTables) > 0 {
		fmt.Fprintln(bw, `  <g id="revision-tables" stroke="#111111" fill="none">`)
		colW := revTableColWidths()
		headers := revTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		for _, rt := range sh.RevisionTables {
			if rt == nil {
				continue
			}
			nRows := len(rt.Rows)
			if rt.ShowHeader {
				nRows++
			}
			topSVG := fy(rt.Pos.Y)
			leftX := rt.Pos.X
			fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.5\"/>\n",
				leftX, topSVG, totalW, float64(nRows)*rowH)
			curRow := 0
			if rt.ShowHeader {
				cx := leftX
				for i, h := range headers {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, topSVG+rowH*0.7, xmlEscapeText(h))
					cx += colW[i]
				}
				curRow++
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.4\"/>\n",
					leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
			}
			for _, row := range rt.Rows {
				vals := []string{row.Zone, row.Rev, row.Description, row.Date, row.Approved}
				yText := topSVG + float64(curRow)*rowH + rowH*0.7
				cx := leftX
				for i, v := range vals {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.6\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, yText, xmlEscapeText(v))
					cx += colW[i]
				}
				curRow++
				if curRow < nRows {
					fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
						leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
				}
			}
			cx := leftX
			for i := 0; i+1 < len(colW); i++ {
				cx += colW[i]
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
					cx, topSVG, cx, topSVG+float64(nRows)*rowH)
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}
	writeCutListTablesSVG(bw, sh, fy) // port-weldments
}

func plotDrawingAnnotations(sh *DrawingSheet, dw DrawingPlotter) {
	if sh == nil {
		return
	}
	dxfLine, dxfRect, dxfCircle, dxfText := dw.Line, dw.Rect, dw.Circle, dw.Text
	arrow := func(layer string, from, tip Vec2, length, halfWidth float64) {
		if tip.Dist(from) > 1e-6 {
			pts := glyphArrowhead(tip, tip.Sub(from), length, halfWidth)
			dw.Triangle(layer, pts[0], pts[1], pts[2])
		}
	}
	columns := func(at Vec2, bottom float64, widths []float64) {
		for i := 0; i+1 < len(widths); i++ {
			at.X += widths[i]
			dxfLine("TABLE", at, V2(at.X, bottom))
		}
	}
	for _, cl := range sh.Centerlines {
		if cl != nil {
			dxfLine("CENTER", cl.P1, cl.P2)
		}
	}
	for _, w := range sh.Welds {
		if w == nil {
			continue
		}
		elbow, refEnd := w.referenceLine()
		dxfLine("SYMBOL", w.Anchor, elbow)
		dxfLine("SYMBOL", elbow, refEnd)
		arrow("SYMBOL", elbow, w.Anchor, 2.8, .9)
		if w.AllAround {
			dxfCircle("SYMBOL", elbow, 1.5)
		}
		if w.FieldWeld {
			dxfLine("SYMBOL", elbow, V2(elbow.X, elbow.Y+5.5))
			dw.Triangle("SYMBOL", elbow.Add(V2(0, 5.5)), elbow.Add(V2(4, 4.3)), elbow.Add(V2(0, 3)))
		}
		mid := V2((elbow.X+refEnd.X)*.5, elbow.Y)
		side := func(sign float64) {
			at := func(x, y float64) Vec2 { return mid.Add(V2(x, sign*y)) }
			switch w.WeldType {
			case "spot":
				dxfCircle("SYMBOL", at(0, 1.8), 1.6)
			case "plug":
				dxfRect("SYMBOL", mid.X-2.2, mid.Y, mid.X+2.2, mid.Y+sign*3)
			case "square":
				dxfLine("SYMBOL", at(-1.2, 0), at(-1.2, 3.5))
				dxfLine("SYMBOL", at(1.2, 0), at(1.2, 3.5))
			case "v_groove":
				dxfLine("SYMBOL", at(-2.5, 3.5), mid)
				dxfLine("SYMBOL", mid, at(2.5, 3.5))
			case "bevel":
				dxfLine("SYMBOL", at(-1.5, 3.5), at(-1.5, 0))
				dxfLine("SYMBOL", at(-1.5, 0), at(2.2, 3.5))
			default:
				dxfLine("SYMBOL", at(-2, 0), at(-2, 3.6))
				dxfLine("SYMBOL", at(-2, 3.6), at(2, 0))
			}
			if w.Size != "" {
				dw.TextAligned("SYMBOL", at(-3, 1.8), 2.8, w.Size, 0, 2, 2)
			}
			if w.Length != "" {
				length := w.Length
				if w.Pitch != "" {
					length += "-" + w.Pitch
				}
				dw.TextAligned("SYMBOL", at(3.2, 1.8), 2.8, length, 0, 0, 2)
			}
		}
		if w.Side != "other" {
			side(-1)
		}
		if w.Side == "other" || w.Side == "both" {
			side(1)
		}
		if w.TailNote != "" {
			dir, align := 1., 0
			if refEnd.X < elbow.X {
				dir, align = -1, 2
			}
			dxfLine("SYMBOL", refEnd, refEnd.Add(V2(dir*3, 2.5)))
			dxfLine("SYMBOL", refEnd, refEnd.Add(V2(dir*3, -2.5)))
			dw.TextAligned("SYMBOL", refEnd.Add(V2(dir*3.6, 0)), 2.8, w.TailNote, 0, align, 2)
		}
	}
	for _, hc := range sh.HoleCallouts {
		if hc == nil {
			continue
		}
		dxfLine("DIMENSION", hc.Anchor, hc.Elbow)
		dxfLine("DIMENSION", hc.Elbow, hc.TextPos)
		arrow("DIMENSION", hc.Elbow, hc.Anchor, 2.8, .9)
		dir, align := 1., 0
		if hc.TextPos.X < hc.Elbow.X {
			dir, align = -1, 2
		}
		dw.TextAligned("DIMENSION", hc.TextPos.Add(V2(dir, .8)), 3.2, FormatHoleCalloutText(hc), 0, align, 0)
	}
	for _, ht := range sh.HoleTables {
		if ht == nil {
			continue
		}
		colW := holeTableColWidths()
		headers := holeTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		rowH := 6.5
		nRows := len(ht.Rows)
		if ht.ShowHeader {
			nRows++
		}
		topY := ht.Pos.Y
		botY := topY - float64(nRows)*rowH
		dxfLine("TABLE", ht.Origin, V2(ht.Origin.X+10, ht.Origin.Y))
		dxfLine("TABLE", ht.Origin, V2(ht.Origin.X, ht.Origin.Y+10))
		arrow("TABLE", ht.Origin, ht.Origin.Add(V2(10, 0)), 2.5, .8)
		arrow("TABLE", ht.Origin, ht.Origin.Add(V2(0, 10)), 2.5, .8)
		if ht.OriginLabel != "" {
			dxfText("TABLE", ht.Origin.Sub(V2(2, 3.2)), 2.6, ht.OriginLabel)
		}
		dxfRect("TABLE", ht.Pos.X, botY, ht.Pos.X+totalW, topY)
		columns(ht.Pos, botY, colW)
		curRow := 0
		if ht.ShowHeader {
			cx := ht.Pos.X
			for i, h := range headers {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.6, h)
				cx += colW[i]
			}
			curRow++
			dxfLine("TABLE", V2(ht.Pos.X, topY-float64(curRow)*rowH), V2(ht.Pos.X+totalW, topY-float64(curRow)*rowH))
		}
		for _, row := range ht.Rows {
			dxfText("TABLE", row.CenterSheet.Add(V2(2, 2)), 2.6, row.Tag)
			vals := []string{row.Tag, fmtHoleCoord(row.X), fmtHoleCoord(row.Y), row.Size}
			cx := ht.Pos.X
			for i, v := range vals {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.4, v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				dxfLine("TABLE", V2(ht.Pos.X, topY-float64(curRow)*rowH), V2(ht.Pos.X+totalW, topY-float64(curRow)*rowH))
			}
		}
	}
	for _, rt := range sh.RevisionTables {
		if rt == nil {
			continue
		}
		colW := revTableColWidths()
		headers := revTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		rowH := 6.5
		nRows := len(rt.Rows)
		if rt.ShowHeader {
			nRows++
		}
		topY := rt.Pos.Y
		botY := topY - float64(nRows)*rowH
		dxfRect("TABLE", rt.Pos.X, botY, rt.Pos.X+totalW, topY)
		columns(rt.Pos, botY, colW)
		curRow := 0
		if rt.ShowHeader {
			cx := rt.Pos.X
			for i, h := range headers {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.6, h)
				cx += colW[i]
			}
			curRow++
			dxfLine("TABLE", V2(rt.Pos.X, topY-float64(curRow)*rowH), V2(rt.Pos.X+totalW, topY-float64(curRow)*rowH))
		}
		for _, row := range rt.Rows {
			vals := []string{row.Zone, row.Rev, row.Description, row.Date, row.Approved}
			cx := rt.Pos.X
			for i, v := range vals {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.4, v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				dxfLine("TABLE", V2(rt.Pos.X, topY-float64(curRow)*rowH), V2(rt.Pos.X+totalW, topY-float64(curRow)*rowH))
			}
		}
	}
	writeCutListTablesDXF(sh, dxfLine, dxfRect, dxfText) // port-weldments
}

func renderPDFExtAnnotations(c *pdfCanvas, sh *DrawingSheet) {
	if sh == nil {
		return
	}
	if len(sh.Centerlines) > 0 {
		c.save()
		c.setStrokeHex("#225588")
		c.setLineWidth(0.18)
		c.setDash(5, 1.2, 1, 1.2)
		for _, cl := range sh.Centerlines {
			if cl != nil {
				c.line(cl.P1.X, cl.P1.Y, cl.P2.X, cl.P2.Y)
			}
		}
		c.restore()
	}

	for _, w := range sh.Welds {
		if w == nil {
			continue
		}
		elbow, refEnd := w.referenceLine()
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(0.28)
		c.polylineStroke([]Vec2{w.Anchor, elbow, refEnd})
		c.arrow(elbow, w.Anchor, 2.8, 0.9)
		if w.AllAround {
			c.circleStroke(elbow.X, elbow.Y, 1.5)
		}
		if w.FieldWeld {
			c.line(elbow.X, elbow.Y, elbow.X, elbow.Y+5.5)
			c.polygonFill([]Vec2{V2(elbow.X, elbow.Y+5.5), V2(elbow.X+4.0, elbow.Y+4.3), V2(elbow.X, elbow.Y+3.0)})
		}
		midX := (elbow.X + refEnd.X) * 0.5
		drawSide := func(below bool) {
			sign := 1.0
			if below {
				sign = -1.0
			}
			y0 := elbow.Y
			switch w.WeldType {
			case "v_groove":
				c.polylineStroke([]Vec2{V2(midX-2.5, y0+sign*3.5), V2(midX, y0), V2(midX+2.5, y0+sign*3.5)})
			case "bevel":
				c.polylineStroke([]Vec2{V2(midX-1.5, y0+sign*3.5), V2(midX-1.5, y0), V2(midX+2.2, y0+sign*3.5)})
			case "square":
				c.line(midX-1.2, y0, midX-1.2, y0+sign*3.5)
				c.line(midX+1.2, y0, midX+1.2, y0+sign*3.5)
			case "plug":
				yb := y0
				if below {
					yb = y0 - 3.0
				}
				c.rectStroke(midX-2.2, yb, 4.4, 3.0)
			case "spot":
				c.circleStroke(midX, y0+sign*1.8, 1.6)
			default:
				c.polygonStroke([]Vec2{V2(midX-2.0, y0), V2(midX-2.0, y0+sign*3.6), V2(midX+2.0, y0)})
			}
			if w.Size != "" {
				c.text(midX-3.0, y0+sign*1.8-0.9, 2.8, false, "end", w.Size)
			}
			if w.Length != "" {
				lp := w.Length
				if w.Pitch != "" {
					lp += "-" + w.Pitch
				}
				c.text(midX+3.2, y0+sign*1.8-0.9, 2.8, false, "start", lp)
			}
		}
		if w.Side == "other" {
			drawSide(false)
		} else if w.Side == "both" {
			drawSide(true)
			drawSide(false)
		} else {
			drawSide(true)
		}
		if w.TailNote != "" {
			dirX := 1.0
			if refEnd.X < elbow.X {
				dirX = -1.0
			}
			c.polylineStroke([]Vec2{V2(refEnd.X+dirX*3.0, refEnd.Y+2.5), refEnd, V2(refEnd.X+dirX*3.0, refEnd.Y-2.5)})
			anchor := "start"
			if dirX < 0 {
				anchor = "end"
			}
			c.text(refEnd.X+dirX*3.6, refEnd.Y-0.9, 2.8, false, anchor, w.TailNote)
		}
		c.restore()
	}

	for _, hc := range sh.HoleCallouts {
		if hc == nil {
			continue
		}
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(0.22)
		c.polylineStroke([]Vec2{hc.Anchor, hc.Elbow, hc.TextPos})
		c.arrow(hc.Elbow, hc.Anchor, 2.8, 0.9)
		anchor := "start"
		tx := hc.TextPos.X + 1.0
		if hc.TextPos.X < hc.Elbow.X {
			anchor = "end"
			tx = hc.TextPos.X - 1.0
		}
		c.text(tx, hc.TextPos.Y+0.8, 3.2, false, anchor, sanitizePDFExtAnnotationText(FormatHoleCalloutText(hc)))
		c.restore()
	}

	for _, ht := range sh.HoleTables {
		if ht == nil {
			continue
		}
		colW := holeTableColWidths()
		headers := holeTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		nRows := len(ht.Rows)
		if ht.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(0.3)
		o := ht.Origin
		c.line(o.X, o.Y, o.X+10, o.Y)
		c.line(o.X, o.Y, o.X, o.Y+10)
		c.arrow(o, V2(o.X+10, o.Y), 2.5, 0.8)
		c.arrow(o, V2(o.X, o.Y+10), 2.5, 0.8)
		c.text(o.X-2.0, o.Y-3.2, 2.6, false, "start", ht.OriginLabel)

		c.setFillHex("#1d4ed8")
		for _, row := range ht.Rows {
			c.text(row.CenterSheet.X+2.0, row.CenterSheet.Y+2.0, 2.8, true, "start", row.Tag)
		}

		topY := ht.Pos.Y
		leftX := ht.Pos.X
		totalH := float64(nRows) * rowH
		botY := topY - totalH
		c.setFillHex("#ffffff")
		c.setStrokeHex("#111111")
		c.setLineWidth(0.5)
		c.rectFillStroke(leftX, botY, totalW, totalH)
		c.setFillHex("#111111")
		curRow := 0
		if ht.ShowHeader {
			cx := leftX
			for i, h := range headers {
				c.cell(colW[i]-2, cx+colW[i]*0.5, topY-rowH*0.7, 2.8, true, "middle", h)
				cx += colW[i]
			}
			curRow++
			c.setLineWidth(0.4)
			ry := topY - float64(curRow)*rowH
			c.line(leftX, ry, leftX+totalW, ry)
		}
		c.setLineWidth(0.25)
		for _, row := range ht.Rows {
			vals := []string{row.Tag, fmtHoleCoord(row.X), fmtHoleCoord(row.Y), sanitizePDFExtAnnotationText(row.Size)}
			yText := topY - float64(curRow)*rowH - rowH*0.7
			cx := leftX
			for i, v := range vals {
				c.cell(colW[i]-2, cx+colW[i]*0.5, yText, 2.6, false, "middle", v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				ry := topY - float64(curRow)*rowH
				c.line(leftX, ry, leftX+totalW, ry)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(colW); i++ {
			cx += colW[i]
			c.line(cx, botY, cx, topY)
		}
		c.restore()
	}

	for _, rt := range sh.RevisionTables {
		if rt == nil {
			continue
		}
		colW := revTableColWidths()
		headers := revTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		nRows := len(rt.Rows)
		if rt.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		topY := rt.Pos.Y
		leftX := rt.Pos.X
		totalH := float64(nRows) * rowH
		botY := topY - totalH
		c.save()
		c.setFillHex("#ffffff")
		c.setStrokeHex("#111111")
		c.setLineWidth(0.5)
		c.rectFillStroke(leftX, botY, totalW, totalH)
		c.setFillHex("#111111")
		curRow := 0
		if rt.ShowHeader {
			cx := leftX
			for i, h := range headers {
				c.cell(colW[i]-2, cx+colW[i]*0.5, topY-rowH*0.7, 2.8, true, "middle", h)
				cx += colW[i]
			}
			curRow++
			c.setLineWidth(0.4)
			ry := topY - float64(curRow)*rowH
			c.line(leftX, ry, leftX+totalW, ry)
		}
		c.setLineWidth(0.25)
		for _, row := range rt.Rows {
			vals := []string{row.Zone, row.Rev, row.Description, row.Date, row.Approved}
			yText := topY - float64(curRow)*rowH - rowH*0.7
			cx := leftX
			for i, v := range vals {
				c.cell(colW[i]-2, cx+colW[i]*0.5, yText, 2.6, false, "middle", v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				ry := topY - float64(curRow)*rowH
				c.line(leftX, ry, leftX+totalW, ry)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(colW); i++ {
			cx += colW[i]
			c.line(cx, botY, cx, topY)
		}
		c.restore()
	}
	writeCutListTablesPDF(c, sh) // port-weldments
}
