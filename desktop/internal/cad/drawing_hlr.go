package cad

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Line2D is one projected 2D vector segment in sheet millimetres.
type Line2D struct {
	A        Vec2   `json:"a"`
	B        Vec2   `json:"b"`
	CompID   string `json:"compId,omitempty"`
	EdgeKind string `json:"edgeKind,omitempty"` // "sharp"|"silhouette"|"hatch"|"section"
}

// ProjectedCircle describes a projected circular edge/hole for centermarks and Ø/R snapping.
type ProjectedCircle struct {
	Center Vec2    `json:"center"`
	Radius float64 `json:"radius"` // sheet mm
	ModelR float64 `json:"modelR"` // unscaled model mm
	CompID string  `json:"compId,omitempty"`
}

// ProjectedTri is a Lambertian-shaded 2D triangle for shaded/shadedEdges drawing views.
type ProjectedTri struct {
	A     Vec2    `json:"a"`
	B     Vec2    `json:"b"`
	C     Vec2    `json:"c"`
	Color string  `json:"color"`
	Shade float64 `json:"shade"` // 0.3..1.0 lambertian shading factor
}

// ProjectedViewResult is the evaluated 2D vector + shaded geometry for one DrawingView.
type ProjectedViewResult struct {
	key           projectionKey
	modelDims     []projectedSize
	CaptionPos    *Vec2  `json:"captionPos,omitempty"`
	Caption       string `json:"caption,omitempty"`
	anchors       map[string]dimensionAnchor
	boltCircles   []BoltCirclePick
	controlEdges  map[string]controlEdge
	controlDepth  *controlDepthGrid
	ViewID        string            `json:"viewId"`
	Scale         float64           `json:"scale"`
	VisibleLines  []Line2D          `json:"visibleLines"`
	HiddenLines   []Line2D          `json:"hiddenLines"`
	HatchLines    []Line2D          `json:"hatchLines,omitempty"`
	ShadedTris    []ProjectedTri    `json:"-"`
	ShadedPaths   []ShadedPath      `json:"shadedPaths,omitempty"`
	ShadedPNG     string            `json:"shadedPng,omitempty"` // screen only, fitted to BoundsMin/Max
	ShadingApprox bool              `json:"shadingApprox,omitempty"`
	Circles       []ProjectedCircle `json:"circles,omitempty"`
	SnapPoints    []Vec2            `json:"snapPoints,omitempty"`
	BoundsMin     Vec2              `json:"boundsMin"`
	BoundsMax     Vec2              `json:"boundsMax"`
	CompAnchors   map[string]Vec2   `json:"compAnchors,omitempty"`
	Error         string            `json:"error,omitempty"`
	Ext           *ViewExtResult    `json:"ext,omitempty"` // port-drawing-ext
}

// DrawingBuildResult holds the evaluated sheet dimensions and projected views for one sheet.
type DrawingBuildResult struct {
	Controls    []ControlView                   `json:"-"`
	SheetWidth  float64                         `json:"sheetWidth"`
	SheetHeight float64                         `json:"sheetHeight"`
	Views       map[string]*ProjectedViewResult `json:"views"`
	Warnings    []string                        `json:"warnings,omitempty"`
	ExtPrims    []DrawPrim                      `json:"extPrims,omitempty"` // port-drawing-ext
}

// viewFrame constructs the right-handed orthonormal projection basis (right, up, viewDir)
// where viewDir points from the model toward the viewer (larger p·viewDir = closer).
func viewFrame(orientation string, customDir, customUp Vec3) (right, up, viewDir Vec3) {
	switch strings.ToLower(strings.TrimSpace(orientation)) {
	case "back":
		return V3(-1, 0, 0), V3(0, 1, 0), V3(0, 0, -1)
	case "top":
		return V3(1, 0, 0), V3(0, 0, -1), V3(0, 1, 0)
	case "bottom":
		return V3(1, 0, 0), V3(0, 0, 1), V3(0, -1, 0)
	case "right":
		return V3(0, 0, -1), V3(0, 1, 0), V3(1, 0, 0)
	case "left":
		return V3(0, 0, 1), V3(0, 1, 0), V3(-1, 0, 0)
	case "iso", "isometric":
		vd := V3(1, 1, 1).Unit()
		r := V3(0, 1, 0).Cross(vd).Unit()
		u := vd.Cross(r).Unit()
		return r, u, vd
	case "dimetric":
		vd := V3(1.0, 0.5, 1.0).Unit()
		r := V3(0, 1, 0).Cross(vd).Unit()
		u := vd.Cross(r).Unit()
		return r, u, vd
	case "trimetric":
		vd := V3(1.2, 0.7, 1.0).Unit()
		r := V3(0, 1, 0).Cross(vd).Unit()
		u := vd.Cross(r).Unit()
		return r, u, vd
	case "custom":
		vd := customDir.Unit()
		if vd.Len() < 0.5 {
			return V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)
		}
		uh := customUp.Unit()
		if uh.Len() < 0.5 || math.Abs(uh.Dot(vd)) > 0.99 {
			uh = V3(0, 1, 0)
			if math.Abs(uh.Dot(vd)) > 0.99 {
				uh = V3(0, 0, 1)
			}
		}
		r := uh.Cross(vd).Unit()
		u := vd.Cross(r).Unit()
		return r, u, vd
	default: // "front"
		return V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)
	}
}

type projectedBody struct {
	partDoc     *Document
	partBuild   *BuildResult
	sizes       []ModelMeasurement
	modelSource string
	compID      string
	color       string
	meshes      []*Mesh
	tess        []*Tessellation
}

type viewEvalContext struct {
	right       Vec3
	up          Vec3
	viewDir     Vec3
	modelCenter Vec3
	scale       float64
	pos         Vec2
	bodies      []projectedBody
}

func resolveDrawingPart(v *DrawingView, resolver PartResolver) (*Document, *BuildResult) {
	if resolver != nil && (v.SourceDocID != "" || v.SourcePath != "") {
		if d, b, err := resolver.ResolvePart(v.SourceDocID, v.SourcePath); err == nil && d != nil {
			if b == nil {
				b = d.Rebuild()
			}
			return d, b
		}
	}
	if v.EmbeddedPart != nil {
		return v.EmbeddedPart, v.EmbeddedPart.Rebuild()
	}
	return nil, nil
}

func resolveDrawingAssembly(v *DrawingView, resolver PartResolver) (*AssemblyDoc, *AssemblyBuildResult) {
	if resolver != nil && (v.SourceDocID != "" || v.SourcePath != "") {
		if a, b, err := resolver.ResolveAssembly(v.SourceDocID, v.SourcePath); err == nil && a != nil {
			if b == nil {
				b = a.Rebuild(resolver)
			}
			return a, b
		}
	}
	if v.EmbeddedAssembly != nil {
		return v.EmbeddedAssembly, v.EmbeddedAssembly.Rebuild(resolver)
	}
	return nil, nil
}

func resolveViewBodies(v *DrawingView, parent *DrawingView, resolver PartResolver) ([]projectedBody, *AssemblyDoc, *AssemblyBuildResult, error) {
	src := v
	if src.SourceKind == "" && parent != nil {
		src = parent
	}
	if src.SourceKind == "assembly" {
		asmDoc, asmBuild := resolveDrawingAssembly(src, resolver)
		if asmBuild == nil {
			return nil, nil, nil, fmt.Errorf("无法解析源装配体")
		}
		if err := asmDoc.CheckModel(asmBuild); err != nil {
			return nil, nil, nil, err
		}
		var bodies []projectedBody
		for _, rc := range asmBuild.Components {
			if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.Comp.Hidden {
				continue
			}
			col := rc.Comp.Color
			if col == "" {
				col = "#b7c3cf"
			}
			var meshes []*Mesh
			var tess []*Tessellation
			if v.Exploded && asmDoc != nil {
				evID := v.ExplodeViewID
				if evID == "" {
					evID = asmDoc.ActiveExplodeID
				}
				if evID == "" && len(asmDoc.ExplodedViews) > 0 {
					evID = asmDoc.ExplodedViews[0].ID
				}
				pose := asmDoc.ExplodedPoseWithView(rc, evID, 1.0)
				mat := pose.ToMat4()
				for i, lm := range rc.LocalMeshes {
					if lm == nil || len(lm.Tris) == 0 {
						continue
					}
					wm := lm.Transform(mat)
					meshes = append(meshes, wm)
					tess = append(tess, wm.BuildTessellation(fmt.Sprintf("%s_exp%d", rc.Comp.ID, i)))
				}
			} else {
				meshes = rc.WorldMeshes
				for i, wm := range meshes {
					if wm != nil && len(wm.Tris) > 0 {
						tess = append(tess, wm.BuildTessellation(fmt.Sprintf("%s_w%d", rc.Comp.ID, i)))
					}
				}
			}
			if len(meshes) > 0 {
				bodies = append(bodies, projectedBody{
					partDoc: rc.PartDoc,
					compID:  rc.Comp.ID,
					color:   col,
					meshes:  meshes,
					tess:    tess,
				})
			}
		}
		return bodies, asmDoc, asmBuild, nil
	}

	// Default: part view.
	partDoc, partBuild := resolveDrawingPart(src, resolver)
	if partBuild == nil || len(partBuild.Bodies) == 0 {
		return nil, nil, nil, fmt.Errorf("无法解析源零件或零件无实体")
	}
	if err := partDoc.CheckModel(partBuild); err != nil {
		return nil, nil, nil, err
	}
	tess := partBuild.BodyTess
	if len(tess) != len(partBuild.Bodies) {
		tess = make([]*Tessellation, len(partBuild.Bodies))
		for i, b := range partBuild.Bodies {
			tess[i] = b.BuildTessellation(fmt.Sprintf("p%d", i+1))
		}
	}
	return []projectedBody{{
		partDoc:   partDoc,
		partBuild: partBuild,
		compID:    "part",
		sizes:     partDoc.Measurements(partBuild), modelSource: dimensionSourceKey(partDoc, src),
		color:  "#b7c3cf",
		meshes: partBuild.Bodies,
		tess:   tess,
	}}, nil, nil, nil
}

// Rebuild evaluates all views and refreshes all BOM tables on sheetID (or the active sheet if empty).
func (doc *DrawingDoc) Rebuild(sheetID string, resolver PartResolver) *DrawingBuildResult {
	return doc.RebuildFrom(sheetID, resolver, nil)
}

// RebuildFrom may reuse an evaluated part projection from the last sheet
// snapshot. The resolver is still consulted before considering any reuse.
func (doc *DrawingDoc) RebuildFrom(sheetID string, resolver PartResolver, previous *DrawingBuildResult) *DrawingBuildResult {
	return doc.RebuildWithProgress(sheetID, resolver, previous, nil)
}

// RebuildWithProgress reports the one-based view being evaluated in dependency order.
func (doc *DrawingDoc) RebuildWithProgress(sheetID string, resolver PartResolver, previous *DrawingBuildResult, progress func(current, total int)) *DrawingBuildResult {
	res := &DrawingBuildResult{
		Views:    make(map[string]*ProjectedViewResult),
		Warnings: []string{},
	}
	if doc == nil {
		return res
	}
	sh := doc.Sheet(sheetID)
	if sh == nil {
		sh = doc.ActiveSheet()
	}
	if sh == nil {
		return res
	}
	ensureSheetNonNil(sh)
	res.SheetWidth, res.SheetHeight = PaperDimensions(sh.PaperSize, sh.Orientation)

	// Evaluate base views first, then derived views (projected -> auxiliary -> section -> detail).
	evalOrder := make([]*DrawingView, 0, len(sh.Views))
	for _, v := range sh.Views {
		if v.Kind != "section" && v.Kind != "detail" && v.Kind != "projected" && v.Kind != "auxiliary" {
			evalOrder = append(evalOrder, v)
		}
	}
	for _, v := range sh.Views {
		if v.Kind == "projected" || v.Kind == "auxiliary" {
			evalOrder = append(evalOrder, v)
		}
	}
	for _, v := range sh.Views {
		if v.Kind == "section" {
			evalOrder = append(evalOrder, v)
		}
	}
	for _, v := range sh.Views {
		if v.Kind == "detail" {
			evalOrder = append(evalOrder, v)
		}
	}

	ctxByView := make(map[string]*viewEvalContext)
	meshes := make(projectionMeshes)
	asmCache := make(map[string]struct {
		doc   *AssemblyDoc
		build *AssemblyBuildResult
	})

	for i, v := range evalOrder {
		if progress != nil {
			progress(i+1, len(evalOrder))
		}
		scale := v.Scale
		if scale <= 0 {
			scale = sh.Scale
		}
		if scale <= 0 {
			scale = 1.0
		}

		var parent *DrawingView
		if v.ParentViewID != "" {
			parent = sh.View(v.ParentViewID)
		}

		// Detail view clips and rescales its parent's projected result.
		if v.Kind == "detail" {
			if parent == nil || v.DetailCircle == nil {
				res.Views[v.ID] = &ProjectedViewResult{
					ViewID: v.ID, Scale: scale,
					VisibleLines: []Line2D{}, HiddenLines: []Line2D{},
					Error: "局部视图缺少父视图或边界圆",
				}
				continue
			}
			pRes := res.Views[parent.ID]
			if pRes == nil {
				res.Views[v.ID] = &ProjectedViewResult{
					ViewID: v.ID, Scale: scale,
					VisibleLines: []Line2D{}, HiddenLines: []Line2D{},
					Error: "父视图未生成",
				}
				continue
			}
			pScale := pRes.Scale
			if pScale <= 0 {
				pScale = sh.Scale
			}
			res.Views[v.ID] = buildDetailView(v, pRes, pScale, scale)
			continue
		}

		bodies, asmDoc, asmBuild, err := resolveViewBodies(v, parent, resolver)
		if err != nil {
			res.Views[v.ID] = &ProjectedViewResult{
				ViewID: v.ID, Scale: scale,
				VisibleLines: []Line2D{}, HiddenLines: []Line2D{},
				Error: err.Error(),
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %v", v.Name, err))
			continue
		}
		if asmBuild != nil {
			asmCache[v.ID] = struct {
				doc   *AssemblyDoc
				build *AssemblyBuildResult
			}{asmDoc, asmBuild}
		}

		// port-drawing-ext: Auxiliary view projects orthogonal to a selected angled edge on parent view.
		if v.Kind == "auxiliary" {
			pCtx := ctxByView[v.ParentViewID]
			if pCtx == nil || v.Ext == nil || v.Ext.Auxiliary == nil {
				res.Views[v.ID] = &ProjectedViewResult{
					ViewID: v.ID, Scale: scale,
					VisibleLines: []Line2D{}, HiddenLines: []Line2D{},
					Error: "辅助视图缺少父视图或参考边",
				}
				continue
			}
			pRes, aCtx := buildAuxiliaryView(v, pCtx, bodies, scale)
			applyViewModifiers(v, parent, pRes, aCtx, resolver)
			res.Views[v.ID] = pRes
			ctxByView[v.ID] = aCtx
			continue
		}

		// Section view cuts bodies along parent's SectionLine and generates cross-hatching.
		if v.Kind == "section" {
			pCtx := ctxByView[v.ParentViewID]
			if pCtx == nil || v.SectionLine == nil {
				res.Views[v.ID] = &ProjectedViewResult{
					ViewID: v.ID, Scale: scale,
					VisibleLines: []Line2D{}, HiddenLines: []Line2D{},
					Error: "剖面视图缺少父视图或剖切线",
				}
				continue
			}
			pRes, sCtx := buildSectionViewExt(v, pCtx, bodies, scale) // port-drawing-ext
			applyViewModifiers(v, parent, pRes, sCtx, resolver)       // port-drawing-ext
			res.Views[v.ID] = pRes
			ctxByView[v.ID] = sCtx
			continue
		}

		// Standard, model, iso, or projected orthographic view.
		orient := v.Orientation
		if v.Kind == "projected" && parent != nil && v.ProjectedDir != "" {
			orient = ProjectedViewOrientation(parent.Orientation, v.ProjectedDir, sh.ProjectionMethod)
			v.Orientation = orient
		}
		right, up, vd := viewFrame(orient, v.CustomDir, v.CustomUp)
		center, diag := bodiesBoundsCenterDiag(bodies)
		style := v.DisplayStyle
		if style == "" {
			style = "hlr"
		}
		key := projectionKeyFor(v, bodies, right, up, vd, scale, style)
		pRes := previous.reuseProjection(v.ID, key, v.Pos, res.SheetHeight)
		reused := pRes != nil
		if !reused {
			pRes = meshes.project(v.ID, bodies, right, up, vd, center, diag, v.Pos, scale, style)
			pRes.key = key
		}
		if len(bodies) == 1 {
			pRes.projectSizes(bodies[0], right, up, vd, center, v.Pos)
		}
		if pRes.ShadingApprox {
			res.Warnings = append(res.Warnings, v.Name+"：着色超出可见片段计算上限，使用平均深度近似")
		}
		vCtx := &viewEvalContext{
			right: right, up: up, viewDir: vd,
			modelCenter: center, scale: scale, pos: v.Pos,
			bodies: bodies,
		}
		if reused {
			pRes.Ext = &ViewExtResult{ctx: vCtx}
		} else {
			applyViewModifiers(v, parent, pRes, vCtx, resolver)
			pRes.prepareShading(res.SheetHeight)
		}
		res.Views[v.ID] = pRes
		ctxByView[v.ID] = vCtx
	}

	res.refreshDimensions(sh)
	res.refreshControls(sh)
	// Refresh all BOMTables on this sheet.
	for _, bom := range sh.BOMTables {
		if len(bom.MeasuredVolumes) > 0 {
			bom.MassError = "找不到精确明细表的装配视图"
		}
		if entry, ok := asmCache[bom.ViewID]; ok && entry.build != nil {
			bom.refreshRows(entry.doc, entry.build)
			continue
		}
		// Fallback: resolve directly from linked view or first assembly view on sheet.
		targetView := sh.View(bom.ViewID)
		if targetView == nil && len(bom.MeasuredVolumes) == 0 {
			for _, v := range sh.Views {
				if v.SourceKind == "assembly" {
					targetView = v
					break
				}
			}
		}
		if targetView != nil && targetView.SourceKind == "assembly" {
			asmDoc, asmBuild := resolveDrawingAssembly(targetView, resolver)
			if asmBuild != nil {
				bom.refreshRows(asmDoc, asmBuild)
			}
		}
	}

	res.refreshBalloons(sh)
	evaluateDrawingSheetExt(sh, res) // port-drawing-ext
	for _, v := range sh.Views {
		if pv := res.Views[v.ID]; pv != nil && v.ShowLabel && pv.Error == "" {
			pv.Caption = projectionCaption(v, pv)
			pos := projectionCaptionPosition(sh, v, pv)
			pv.CaptionPos = &pos
		}
	}

	return res
}

func bodiesBoundsCenterDiag(bodies []projectedBody) (Vec3, float64) {
	has := false
	var bMin, bMax Vec3
	for _, b := range bodies {
		for _, m := range b.meshes {
			if m == nil || len(m.Verts) == 0 {
				continue
			}
			mn, mx := m.Bounds()
			if !has {
				bMin, bMax = mn, mx
				has = true
			} else {
				bMin = V3(math.Min(bMin.X, mn.X), math.Min(bMin.Y, mn.Y), math.Min(bMin.Z, mn.Z))
				bMax = V3(math.Max(bMax.X, mx.X), math.Max(bMax.Y, mx.Y), math.Max(bMax.Z, mx.Z))
			}
		}
	}
	if !has {
		return Vec3{}, 100.0
	}
	center := bMin.Add(bMax).Scale(0.5)
	diag := bMax.Sub(bMin).Len()
	if diag < 1e-3 {
		diag = 100.0
	}
	return center, diag
}

// buildSectionView slices bodies along the 3D cutting plane defined by v.SectionLine on parent view,
// runs HLR on the clipped bodies, and generates alternating-angle scanline cross-hatching across caps.
func buildSectionView(v *DrawingView, pCtx *viewEvalContext, bodies []projectedBody, scale float64) (*ProjectedViewResult, *viewEvalContext) {
	sl := v.SectionLine
	pScale := pCtx.scale
	if pScale <= 0 {
		pScale = 1.0
	}
	unproject := func(sp Vec2) Vec3 {
		dx := (sp.X - pCtx.pos.X) / pScale
		dy := (sp.Y - pCtx.pos.Y) / pScale
		return pCtx.modelCenter.Add(pCtx.right.Scale(dx)).Add(pCtx.up.Scale(dy))
	}
	s3 := unproject(sl.Start)
	e3 := unproject(sl.End)
	lineDir := e3.Sub(s3).Unit()
	if lineDir.Len() < 0.5 {
		lineDir = pCtx.up
	}

	// Cutting plane normal perpendicular to both lineDir and parent viewDir.
	cutN := lineDir.Cross(pCtx.viewDir).Unit()
	if sl.FlipDir {
		cutN = cutN.Scale(-1)
	}
	cutPlane := PlaneFromNormal(s3, cutN)

	// Section view frame looking directly at the cut face (+cutN -> viewer).
	secViewDir := cutN
	var secRight, secUp Vec3
	if math.Abs(lineDir.Dot(pCtx.up)) > 0.707 {
		// Vertical-ish section line: keep section Up aligned with parent Up.
		secUp = lineDir
		if secUp.Dot(pCtx.up) < 0 {
			secUp = secUp.Scale(-1)
		}
		secRight = secUp.Cross(secViewDir).Unit()
	} else {
		// Horizontal/angled section line: keep section Right aligned with parent Right.
		secRight = lineDir
		if secRight.Dot(pCtx.right) < 0 {
			secRight = secRight.Scale(-1)
		}
		secUp = secViewDir.Cross(secRight).Unit()
	}

	type compCaps struct {
		compID string
		capPos []float64
	}
	var clippedBodies []projectedBody
	var capsList []compCaps

	for _, b := range bodies {
		sec := SectionSlice(b.meshes, cutPlane)
		if len(sec.Bodies) > 0 {
			clippedBodies = append(clippedBodies, projectedBody{
				compID: b.compID,
				color:  b.color,
				meshes: sec.Bodies,
				tess:   sec.BodyTess,
			})
		}
		if len(sec.CapPositions) >= 9 {
			capsList = append(capsList, compCaps{
				compID: b.compID,
				capPos: sec.CapPositions,
			})
		}
	}

	center, diag := bodiesBoundsCenterDiag(clippedBodies)
	if len(clippedBodies) == 0 {
		center, diag = bodiesBoundsCenterDiag(bodies)
	}
	style := v.DisplayStyle
	if style == "" {
		style = "hlr"
	}
	pRes := projectBodiesHLR(v.ID, clippedBodies, secRight, secUp, secViewDir, center, diag, v.Pos, scale, style)

	// Generate scanline cross-hatching per component with alternating +45/-45 angles & spacings.
	proj2 := func(p Vec3) Vec2 {
		rel := p.Sub(center)
		return V2(v.Pos.X+scale*rel.Dot(secRight), v.Pos.Y+scale*rel.Dot(secUp))
	}

	hatchLines := []Line2D{}
	for ci, cc := range capsList {
		angleDeg := 45.0
		if ci%2 == 1 {
			angleDeg = 135.0
		}
		spacing := 2.5
		if ci%4 >= 2 {
			spacing = 3.2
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
		hl := generateScanlineHatch(tris2D, angleDeg, spacing, cc.compID)
		hatchLines = append(hatchLines, hl...)
	}
	pRes.HatchLines = hatchLines

	ctx := &viewEvalContext{
		right: secRight, up: secUp, viewDir: secViewDir,
		modelCenter: center, scale: scale, pos: v.Pos,
		bodies: clippedBodies,
	}
	return pRes, ctx
}

// generateScanlineHatch sweeps parallel lines across projected cap triangles and merges
// contiguous scanline spans, automatically respecting all internal holes and cavities.
func generateScanlineHatch(tris [][3]Vec2, angleDeg, spacing float64, compID string) []Line2D {
	if len(tris) == 0 || spacing <= 0 {
		return nil
	}
	rad := angleDeg * math.Pi / 180.0
	rotNeg := func(p Vec2) Vec2 { return p.Rotate(-rad) }
	rotPos := func(p Vec2) Vec2 { return p.Rotate(rad) }

	rotTris := make([][3]Vec2, len(tris))
	minY, maxY := math.Inf(1), math.Inf(-1)
	for i, t := range tris {
		a, b, c := rotNeg(t[0]), rotNeg(t[1]), rotNeg(t[2])
		rotTris[i] = [3]Vec2{a, b, c}
		for _, p := range rotTris[i] {
			if p.Y < minY {
				minY = p.Y
			}
			if p.Y > maxY {
				maxY = p.Y
			}
		}
	}
	if !math.IsInf(minY, 0) && maxY-minY < 1e-4 {
		return nil
	}

	type span struct{ x0, x1 float64 }
	var out []Line2D
	startY := math.Floor(minY/spacing)*spacing + 0.5*spacing
	for y := startY; y <= maxY; y += spacing {
		var spans []span
		for _, t := range rotTris {
			var xs [3]float64
			nx := 0
			for k := 0; k < 3; k++ {
				p0, p1 := t[k], t[(k+1)%3]
				if (p0.Y <= y && p1.Y > y) || (p1.Y <= y && p0.Y > y) {
					frac := (y - p0.Y) / (p1.Y - p0.Y)
					xs[nx] = p0.X + frac*(p1.X-p0.X)
					nx++
				}
			}
			if nx >= 2 {
				x0, x1 := xs[0], xs[1]
				if x0 > x1 {
					x0, x1 = x1, x0
				}
				if x1-x0 > 1e-4 {
					spans = append(spans, span{x0, x1})
				}
			}
		}
		if len(spans) == 0 {
			continue
		}
		sort.Slice(spans, func(i, j int) bool { return spans[i].x0 < spans[j].x0 })
		merged := []span{spans[0]}
		for _, sp := range spans[1:] {
			last := &merged[len(merged)-1]
			if sp.x0 <= last.x1+1e-3 {
				if sp.x1 > last.x1 {
					last.x1 = sp.x1
				}
			} else {
				merged = append(merged, sp)
			}
		}
		for _, sp := range merged {
			if sp.x1-sp.x0 < 0.08 {
				continue
			}
			out = append(out, Line2D{
				A:        rotPos(V2(sp.x0, y)),
				B:        rotPos(V2(sp.x1, y)),
				CompID:   compID,
				EdgeKind: "hatch",
			})
		}
	}
	return out
}

// buildDetailView clips parent view lines to DetailCircle and rescales around view.Pos.
func buildDetailView(v *DrawingView, parent *ProjectedViewResult, parentScale, scale float64) *ProjectedViewResult {
	dc := v.DetailCircle
	ratio := scale / parentScale
	if ratio <= 0 {
		ratio = 2.0
	}
	mapPt := func(p Vec2) Vec2 {
		return v.Pos.Add(p.Sub(dc.Center).Scale(ratio))
	}
	clipList := func(in []Line2D) []Line2D {
		out := make([]Line2D, 0)
		for _, ln := range in {
			a, b, ok := clipSegmentToCircle(ln.A, ln.B, dc.Center, dc.Radius)
			if !ok {
				continue
			}
			out = append(out, Line2D{
				A:        mapPt(a),
				B:        mapPt(b),
				CompID:   ln.CompID,
				EdgeKind: ln.EdgeKind,
			})
		}
		return out
	}

	vis := clipList(parent.VisibleLines)
	hid := clipList(parent.HiddenLines)
	hat := clipList(parent.HatchLines)

	var circles []ProjectedCircle
	for _, c := range parent.Circles {
		if c.Center.Dist(dc.Center) <= dc.Radius+c.Radius {
			circles = append(circles, ProjectedCircle{
				Center: mapPt(c.Center),
				Radius: c.Radius * ratio,
				ModelR: c.ModelR,
				CompID: c.CompID,
			})
		}
	}

	rSheet := dc.Radius * ratio
	res := &ProjectedViewResult{
		ViewID:       v.ID,
		Scale:        scale,
		VisibleLines: vis,
		HiddenLines:  hid,
		HatchLines:   hat,
		Circles:      circles,
		BoundsMin:    v.Pos.Sub(V2(rSheet, rSheet)),
		BoundsMax:    v.Pos.Add(V2(rSheet, rSheet)),
		CompAnchors:  make(map[string]Vec2),
	}
	for id, a := range parent.anchors {
		if a.pos.Dist(dc.Center) <= dc.Radius+a.radius*parentScale {
			a.pos = mapPt(a.pos)
			res.addAnchor(id, a)
		}
	}
	res.SnapPoints = collectSnapPoints(vis)
	populateCompAnchors(res)
	return res
}

// clipSegmentToCircle clips line segment (a, b) to the closed disk (center, radius).
func clipSegmentToCircle(a, b, center Vec2, radius float64) (Vec2, Vec2, bool) {
	if radius <= 1e-6 {
		return Vec2{}, Vec2{}, false
	}
	d := b.Sub(a)
	f := a.Sub(center)
	A := d.Dot(d)
	r2 := radius * radius
	if A < 1e-12 {
		if f.Dot(f) <= r2 {
			return a, b, true
		}
		return Vec2{}, Vec2{}, false
	}
	B := 2.0 * f.Dot(d)
	C := f.Dot(f) - r2
	disc := B*B - 4*A*C
	if disc < 0 {
		return Vec2{}, Vec2{}, false
	}
	sq := math.Sqrt(disc)
	t0 := (-B - sq) / (2 * A)
	t1 := (-B + sq) / (2 * A)
	if t1 < 0 || t0 > 1 {
		return Vec2{}, Vec2{}, false
	}
	tStart := math.Max(0, t0)
	tEnd := math.Min(1, t1)
	if tEnd-tStart < 1e-6 {
		return Vec2{}, Vec2{}, false
	}
	return a.Add(d.Scale(tStart)), a.Add(d.Scale(tEnd)), true
}

// --- Core 2D HLR / HLV Vector Projection Engine ---

type hlrTri struct {
	meshIdx    int
	triIdx     int
	vIdx       [3]int
	a, b, c    Vec2
	za, zb, zc float64
	minX, maxX float64
	minY, maxY float64
	maxZ       float64
	denom      float64 // 2D signed area * 2
	color      string
	shade      float64
	avgZ       float64
}

type candEdge struct {
	meshIdx int
	va, vb  int
	a2, b2  Vec2
	za, zb  float64
	compID  string
	kind    string // "sharp" | "silhouette"
}

func projectBodiesHLR(
	viewID string,
	bodies []projectedBody,
	right, up, viewDir Vec3,
	modelCenter Vec3,
	modelDiag float64,
	viewPos Vec2,
	scale float64,
	displayStyle string,
) *ProjectedViewResult {
	return projectionMeshes(nil).project(viewID, bodies, right, up, viewDir, modelCenter, modelDiag, viewPos, scale, displayStyle)
}

type projectionEdge struct{ a, b, first, second int }
type projectionMesh struct {
	mesh    *Mesh
	normals []Vec3
	edges   []projectionEdge
}
type projectionMeshKey struct {
	mesh      *Mesh
	component string
}
type projectionMeshes map[projectionMeshKey]*projectionMesh

// Welding, normals and edge adjacency do not depend on view orientation.
// The cache lives only for the current sheet evaluation.
func (cache projectionMeshes) prepare(raw *Mesh, component string) *projectionMesh {
	key := projectionMeshKey{raw, component}
	if ready := cache[key]; ready != nil {
		return ready
	}
	m := raw.Weld(1e-5)
	m.EnsureTopology(component)
	edges := make([]projectionEdge, 0, len(m.Tris)*3/2)
	adj := make(map[[2]int]int, cap(edges))
	for ti, t := range m.Tris {
		for k := 0; k < 3; k++ {
			a, b := t[k], t[(k+1)%3]
			if a > b {
				a, b = b, a
			}
			pair := [2]int{a, b}
			if i, ok := adj[pair]; !ok {
				adj[pair] = len(edges)
				edges = append(edges, projectionEdge{a, b, ti, -1})
			} else if edges[i].second < 0 {
				edges[i].second = ti
			}
		}
	}
	prepared := &projectionMesh{m, m.faceNormals(), edges}
	if cache != nil {
		cache[key] = prepared
	}
	return prepared
}

func (cache projectionMeshes) project(viewID string, bodies []projectedBody, right, up, viewDir, modelCenter Vec3, modelDiag float64, viewPos Vec2, scale float64, displayStyle string) *ProjectedViewResult {
	out := &ProjectedViewResult{
		ViewID:       viewID,
		Scale:        scale,
		VisibleLines: []Line2D{},
		HiddenLines:  []Line2D{},
		HatchLines:   []Line2D{},
		Circles:      []ProjectedCircle{},
		SnapPoints:   []Vec2{},
		CompAnchors:  make(map[string]Vec2),
	}
	if len(bodies) == 0 {
		out.BoundsMin = viewPos
		out.BoundsMax = viewPos
		return out
	}

	projPt := func(p Vec3) (Vec2, float64) {
		rel := p.Sub(modelCenter)
		return V2(viewPos.X+scale*rel.Dot(right), viewPos.Y+scale*rel.Dot(up)), rel.Dot(viewDir)
	}

	lightDir := viewDir.Scale(0.75).Add(up.Scale(0.45)).Add(right.Scale(-0.35)).Unit()
	cosSharp := math.Cos(22.0 * math.Pi / 180.0)
	cosCoplanar := math.Cos(1.0 * math.Pi / 180.0)
	const silEps = 1e-6

	var triangleCount int
	for _, body := range bodies {
		for _, m := range body.meshes {
			if m != nil {
				triangleCount += len(m.Tris)
			}
		}
	}
	occTris := make([]hlrTri, 0, triangleCount/2)
	var edges []candEdge
	hasBounds := false
	var bMin, bMax Vec2
	expandBounds := func(p Vec2) {
		if !hasBounds {
			bMin, bMax = p, p
			hasBounds = true
		} else {
			if p.X < bMin.X {
				bMin.X = p.X
			}
			if p.Y < bMin.Y {
				bMin.Y = p.Y
			}
			if p.X > bMax.X {
				bMax.X = p.X
			}
			if p.Y > bMax.Y {
				bMax.Y = p.Y
			}
		}
	}

	meshCounter := 0
	for _, body := range bodies {
		out.indexBoltCircles(body, projPt, viewDir)
		// Extract projected circles from EdgeGroups whose plane normal aligns with viewDir.
		for _, tess := range body.tess {
			if tess == nil {
				continue
			}
			out.indexDimensionAnchors(body.compID, tess, projPt, viewDir)
			out.indexControlEdges(body.compID, tess, projPt, viewDir)
			for _, eg := range tess.EdgeGroups {
				if (eg.CurveKind == "circle" || eg.CurveKind == "arc") && eg.Radius > 1e-4 {
					if math.Abs(eg.Normal.Unit().Dot(viewDir)) > 0.995 {
						c2, _ := projPt(eg.Center)
						out.Circles = append(out.Circles, ProjectedCircle{
							Center: c2,
							Radius: eg.Radius * scale,
							ModelR: eg.Radius,
							CompID: body.compID,
						})
					}
				}
			}
			// port-drawing-ext: also project cylindrical FaceGroups aligned with viewDir
			for _, fg := range tess.FaceGroups {
				if fg.SurfaceKind == SurfaceCylinder && fg.Radius > 1e-4 && math.Abs(fg.Normal.Unit().Dot(viewDir)) > 0.995 {
					baseC, _, _ := extFaceGroupBoundsAndCentroid(tess, fg)
					for _, compC := range extSplitFaceGroupComponents(tess, fg, baseC) {
						c2, _ := projPt(compC)
						out.Circles = append(out.Circles, ProjectedCircle{
							Center: c2,
							Radius: fg.Radius * scale,
							ModelR: fg.Radius,
							CompID: body.compID,
						})
					}
				}
			}
		}

		for _, rawMesh := range body.meshes {
			if rawMesh == nil || len(rawMesh.Tris) == 0 {
				continue
			}
			prepared := cache.prepare(rawMesh, body.compID)
			m := prepared.mesh
			mIdx := meshCounter
			meshCounter++

			p2s := make([]Vec2, len(m.Verts))
			zs := make([]float64, len(m.Verts))
			for vi, v := range m.Verts {
				p2s[vi], zs[vi] = projPt(v)
				expandBounds(p2s[vi])
			}

			fNorms := prepared.normals

			for ti, t := range m.Tris {
				fn := fNorms[ti]
				nd := fn.Dot(viewDir)

				// Add front-facing non-degenerate triangles to occluder list.
				if nd > 1e-6 {
					a2, b2, c2 := p2s[t[0]], p2s[t[1]], p2s[t[2]]
					denom := b2.Sub(a2).Cross(c2.Sub(a2))
					if math.Abs(denom) > 1e-8 {
						za, zb, zc := zs[t[0]], zs[t[1]], zs[t[2]]
						shade := 0.35 + 0.65*math.Max(0, fn.Dot(lightDir))
						occTris = append(occTris, hlrTri{
							meshIdx: mIdx,
							triIdx:  ti,
							vIdx:    [3]int{t[0], t[1], t[2]},
							a:       a2, b: b2, c: c2,
							za: za, zb: zb, zc: zc,
							minX:  math.Min(a2.X, math.Min(b2.X, c2.X)),
							maxX:  math.Max(a2.X, math.Max(b2.X, c2.X)),
							minY:  math.Min(a2.Y, math.Min(b2.Y, c2.Y)),
							maxY:  math.Max(a2.Y, math.Max(b2.Y, c2.Y)),
							maxZ:  math.Max(za, math.Max(zb, zc)),
							denom: denom,
							color: body.color,
							shade: shade,
							avgZ:  (za + zb + zc) / 3.0,
						})
					}
				}
			}

			// Extract sharp structural edges and curved surface silhouette edges.
			hasFaceIDs := len(m.FaceIDs) == len(m.Tris)
			for _, ek := range prepared.edges {
				a2, b2 := p2s[ek.a], p2s[ek.b]
				if a2.Dist(b2) < 1e-4 {
					continue
				}
				kind := ""
				if ek.second < 0 {
					kind = "sharp"
				} else {
					t0, t1 := ek.first, ek.second
					n0, n1 := fNorms[t0], fNorms[t1]
					dotN := n0.Dot(n1)
					d0, d1 := n0.Dot(viewDir), n1.Dot(viewDir)

					// Sharp structural edge: dihedral > 22 deg (or > 40 deg inside a smooth curved face)
					// OR distinct FaceIDs with non-coplanar normals.
					sharpThresh := cosSharp
					if hasFaceIDs && m.FaceIDs[t0] == m.FaceIDs[t1] {
						if sf, ok := m.Faces[m.FaceIDs[t0]]; ok && !sf.Planar {
							sharpThresh = math.Cos(40.0 * math.Pi / 180.0)
						}
					}
					if dotN < sharpThresh {
						kind = "sharp"
					} else if hasFaceIDs && m.FaceIDs[t0] != m.FaceIDs[t1] {
						// port-drawing-ext: smooth seam between distinct faces where at least one is curved is a tangent edge.
						sf0, ok0 := m.Faces[m.FaceIDs[t0]]
						sf1, ok1 := m.Faces[m.FaceIDs[t1]]
						if (ok0 && !sf0.Planar) || (ok1 && !sf1.Planar) {
							kind = "tangent"
						} else if dotN < cosCoplanar {
							kind = "sharp"
						}
					} else if (d0 > silEps && d1 <= silEps) || (d1 > silEps && d0 <= silEps) {
						// Silhouette edge on curved surface (skip edges where both tris are back-facing).
						kind = "silhouette"
					}
				}
				if kind != "" {
					edges = append(edges, candEdge{
						meshIdx: mIdx,
						va:      ek.a,
						vb:      ek.b,
						a2:      a2,
						b2:      b2,
						za:      zs[ek.a],
						zb:      zs[ek.b],
						compID:  body.compID,
						kind:    kind,
					})
				}
			}
		}
	}

	if !hasBounds {
		out.BoundsMin = viewPos
		out.BoundsMax = viewPos
		return out
	}
	out.BoundsMin = bMin
	out.BoundsMax = bMax

	// Deduplicate projected circles.
	out.Circles = dedupProjectedCircles(out.Circles)

	styleLower := strings.ToLower(strings.TrimSpace(displayStyle))
	if styleLower == "shaded" || styleLower == "shadededges" {
		out.shadeProjection(occTris)
	}

	// Wireframe skips occlusion testing.
	if styleLower == "wireframe" || styleLower == "wire" {
		for _, e := range edges {
			out.VisibleLines = append(out.VisibleLines, Line2D{
				A: e.a2, B: e.b2, CompID: e.compID, EdgeKind: e.kind,
			})
		}
		out.VisibleLines, out.HiddenLines = dedupAndMergeLines(out.VisibleLines, nil)
		out.SnapPoints = collectSnapPoints(out.VisibleLines)
		populateCompAnchors(out)
		return out
	}

	// Build 32 x 32 uniform 2D acceleration grid over occluding triangles.
	const gridN = hlrGridSize
	spanX := math.Max(bMax.X-bMin.X, 1e-3)
	spanY := math.Max(bMax.Y-bMin.Y, 1e-3)
	invCellX := float64(gridN) / spanX
	invCellY := float64(gridN) / spanY
	clampCell := func(c int) int {
		if c < 0 {
			return 0
		}
		if c >= gridN {
			return gridN - 1
		}
		return c
	}
	grid := make([][]int, gridN*gridN)
	for ti, t := range occTris {
		x0 := clampCell(int((t.minX - bMin.X) * invCellX))
		x1 := clampCell(int((t.maxX - bMin.X) * invCellX))
		y0 := clampCell(int((t.minY - bMin.Y) * invCellY))
		y1 := clampCell(int((t.maxY - bMin.Y) * invCellY))
		for cy := y0; cy <= y1; cy++ {
			rowOff := cy * gridN
			for cx := x0; cx <= x1; cx++ {
				grid[rowOff+cx] = append(grid[rowOff+cx], ti)
			}
		}
	}

	epsZ := math.Max(1e-3, 1e-4*modelDiag)
	// Hidden lines are intentionally pickable only if they are drawn. Keep
	// the HLR index on the backend for exact leader-point depth queries.
	if styleLower != "hlv" && len(out.controlEdges) > 0 && len(occTris) > 0 {
		out.controlDepth = &controlDepthGrid{cells: grid, tris: occTris, min: bMin, invX: invCellX, invY: invCellY, epsZ: epsZ}
	}
	stamp := make([]int, len(occTris))
	curStamp := 0

	var rawVis, rawHid []Line2D

	var cands []int
	for _, e := range edges {
		curStamp++
		eMinX := math.Min(e.a2.X, e.b2.X)
		eMaxX := math.Max(e.a2.X, e.b2.X)
		eMinY := math.Min(e.a2.Y, e.b2.Y)
		eMaxY := math.Max(e.a2.Y, e.b2.Y)
		eMinZ := math.Min(e.za, e.zb)

		cx0 := clampCell(int((eMinX - bMin.X) * invCellX))
		cx1 := clampCell(int((eMaxX - bMin.X) * invCellX))
		cy0 := clampCell(int((eMinY - bMin.Y) * invCellY))
		cy1 := clampCell(int((eMaxY - bMin.Y) * invCellY))

		cands = cands[:0]
		for cy := cy0; cy <= cy1; cy++ {
			rowOff := cy * gridN
			for cx := cx0; cx <= cx1; cx++ {
				for _, ti := range grid[rowOff+cx] {
					if stamp[ti] == curStamp {
						continue
					}
					stamp[ti] = curStamp
					t := &occTris[ti]
					// Fast depth & 2D AABB cull.
					if t.maxZ <= eMinZ+epsZ {
						continue
					}
					if t.maxX < eMinX-1e-5 || t.minX > eMaxX+1e-5 || t.maxY < eMinY-1e-5 || t.minY > eMaxY+1e-5 {
						continue
					}
					// Self-occlusion immunity for triangles adjacent to this edge.
					if t.meshIdx == e.meshIdx && triIsAdjacentToEdge(*t, e) {
						continue
					}
					cands = append(cands, ti)
				}
			}
		}

		if len(cands) == 0 {
			rawVis = append(rawVis, Line2D{A: e.a2, B: e.b2, CompID: e.compID, EdgeKind: e.kind})
			continue
		}

		// Collect all 2D edge-triangle boundary intersection parameters & 3D plane-crossing splits.
		splits := []float64{0.0, 1.0}
		for _, ti := range cands {
			t := occTris[ti]
			if s, ok := segIntersect2DParam(e.a2, e.b2, t.a, t.b); ok && s > 1e-5 && s < 1-1e-5 {
				splits = append(splits, s)
			}
			if s, ok := segIntersect2DParam(e.a2, e.b2, t.b, t.c); ok && s > 1e-5 && s < 1-1e-5 {
				splits = append(splits, s)
			}
			if s, ok := segIntersect2DParam(e.a2, e.b2, t.c, t.a); ok && s > 1e-5 && s < 1-1e-5 {
				splits = append(splits, s)
			}
			// 3D depth plane crossing split (for intersecting assembly components).
			if s, ok := edgeTriDepthCrossParam(e.a2, e.za, e.b2, e.zb, t); ok && s > 1e-5 && s < 1-1e-5 {
				splits = append(splits, s)
			}
		}

		sort.Float64s(splits)
		uniq := splits[:0]
		for _, s := range splits {
			if len(uniq) == 0 || s-uniq[len(uniq)-1] > 1e-4 {
				uniq = append(uniq, s)
			}
		}
		if uniq[len(uniq)-1] < 1.0 {
			uniq[len(uniq)-1] = 1.0
		}

		// Classify each atomic sub-segment by midpoint barycentric depth test and merge adjacent matches.
		type subSeg struct {
			t0, t1  float64
			visible bool
		}
		var subs []subSeg
		for k := 0; k+1 < len(uniq); k++ {
			t0, t1 := uniq[k], uniq[k+1]
			if t1-t0 < 1e-5 {
				continue
			}
			tm := 0.5 * (t0 + t1)
			pm := e.a2.Add(e.b2.Sub(e.a2).Scale(tm))
			zm := e.za + (e.zb-e.za)*tm

			occluded := false
			for _, ti := range cands {
				t := occTris[ti]
				if pm.X < t.minX-1e-5 || pm.X > t.maxX+1e-5 || pm.Y < t.minY-1e-5 || pm.Y > t.maxY+1e-5 {
					continue
				}
				if zT, inside := triBaryDepth(pm, t); inside && zT > zm+epsZ {
					occluded = true
					break
				}
			}
			vis := !occluded
			if len(subs) > 0 && subs[len(subs)-1].visible == vis {
				subs[len(subs)-1].t1 = t1
			} else {
				subs = append(subs, subSeg{t0: t0, t1: t1, visible: vis})
			}
		}

		d2 := e.b2.Sub(e.a2)
		for _, ss := range subs {
			p0 := e.a2.Add(d2.Scale(ss.t0))
			p1 := e.a2.Add(d2.Scale(ss.t1))
			if p0.Dist(p1) < 1e-4 {
				continue
			}
			ln := Line2D{A: p0, B: p1, CompID: e.compID, EdgeKind: e.kind}
			if ss.visible {
				rawVis = append(rawVis, ln)
			} else if styleLower == "hlv" {
				rawHid = append(rawHid, ln)
			}
		}
	}

	vis, hid := dedupAndMergeLines(rawVis, rawHid)
	if styleLower == "shaded" {
		// Pure shaded view omits hidden lines (visible outline kept minimal or empty; keep visible edges empty only if pure shaded).
		out.VisibleLines = []Line2D{}
		out.HiddenLines = []Line2D{}
	} else if styleLower == "hlv" {
		out.VisibleLines = vis
		out.HiddenLines = hid
	} else {
		// "hlr" or "shadedEdges": visible edges only, hidden lines omitted.
		out.VisibleLines = vis
		out.HiddenLines = []Line2D{}
	}

	out.SnapPoints = collectSnapPoints(vis)
	populateCompAnchors(out)
	return out
}

func triIsAdjacentToEdge(t hlrTri, e candEdge) bool {
	// An incident triangle contains both endpoints, regardless of winding.
	hasA, hasB := false, false
	for _, v := range t.vIdx {
		if v == e.va {
			hasA = true
		}
		if v == e.vb {
			hasB = true
		}
	}
	return hasA && hasB
}

// segIntersect2DParam computes parameter t in (0, 1) along segment (a, b) where it crosses (c, d).
func segIntersect2DParam(a, b, c, d Vec2) (float64, bool) {
	ab := b.Sub(a)
	cd := d.Sub(c)
	denom := ab.Cross(cd)
	if math.Abs(denom) < 1e-12 {
		return 0, false
	}
	ac := c.Sub(a)
	t := ac.Cross(cd) / denom
	u := ac.Cross(ab) / denom
	if t > 0 && t < 1 && u >= -1e-6 && u <= 1+1e-6 {
		return t, true
	}
	return 0, false
}

// triBaryDepth tests if 2D point p lies inside triangle t and returns the barycentrically interpolated Z.
func triBaryDepth(p Vec2, t hlrTri) (float64, bool) {
	invD := 1.0 / t.denom
	w0 := t.b.Sub(p).Cross(t.c.Sub(p)) * invD
	w1 := t.c.Sub(p).Cross(t.a.Sub(p)) * invD
	w2 := 1.0 - w0 - w1
	const eps = -1e-5
	if w0 >= eps && w1 >= eps && w2 >= eps {
		return w0*t.za + w1*t.zb + w2*t.zc, true
	}
	return 0, false
}

// edgeTriDepthCrossParam finds t in (0, 1) where the 3D edge crosses the plane of triangle t inside t.
func edgeTriDepthCrossParam(a2 Vec2, za float64, b2 Vec2, zb float64, t hlrTri) (float64, bool) {
	invD := 1.0 / t.denom
	evalZ := func(p Vec2) float64 {
		w0 := t.b.Sub(p).Cross(t.c.Sub(p)) * invD
		w1 := t.c.Sub(p).Cross(t.a.Sub(p)) * invD
		w2 := 1.0 - w0 - w1
		return w0*t.za + w1*t.zb + w2*t.zc
	}
	d0 := za - evalZ(a2)
	d1 := zb - evalZ(b2)
	if (d0 > 1e-6 && d1 < -1e-6) || (d0 < -1e-6 && d1 > 1e-6) {
		s := d0 / (d0 - d1)
		pm := a2.Add(b2.Sub(a2).Scale(s))
		if _, inside := triBaryDepth(pm, t); inside {
			return s, true
		}
	}
	return 0, false
}

type segKey2D struct {
	ax, ay, bx, by int64
}

func quantSegKey(a, b Vec2) segKey2D {
	q := func(v float64) int64 { return int64(math.Round(v * 500.0)) } // 0.002 mm grid
	ax, ay, bx, by := q(a.X), q(a.Y), q(b.X), q(b.Y)
	if ax > bx || (ax == bx && ay > by) {
		ax, ay, bx, by = bx, by, ax, ay
	}
	return segKey2D{ax, ay, bx, by}
}

// dedupAndMergeLines removes duplicate 2D projections and ensures visible lines
// strictly suppress overlapping hidden lines.
func dedupAndMergeLines(rawVis, rawHid []Line2D) ([]Line2D, []Line2D) {
	seenVis := make(map[segKey2D]bool, len(rawVis))
	vis := make([]Line2D, 0, len(rawVis))
	for _, ln := range rawVis {
		if ln.A.Dist(ln.B) < 1e-4 {
			continue
		}
		k := quantSegKey(ln.A, ln.B)
		if seenVis[k] {
			continue
		}
		seenVis[k] = true
		vis = append(vis, ln)
	}

	seenHid := make(map[segKey2D]bool, len(rawHid))
	hid := make([]Line2D, 0, len(rawHid))
	for _, ln := range rawHid {
		if ln.A.Dist(ln.B) < 1e-4 {
			continue
		}
		k := quantSegKey(ln.A, ln.B)
		if seenVis[k] || seenHid[k] {
			continue
		}
		if hiddenCoveredByVisible(ln, vis) {
			continue
		}
		seenHid[k] = true
		hid = append(hid, ln)
	}
	return vis, hid
}

// hiddenCoveredByVisible returns true if segment h lies collinearly inside any visible segment.
func hiddenCoveredByVisible(h Line2D, vis []Line2D) bool {
	hd := h.B.Sub(h.A)
	hLen := hd.Len()
	if hLen < 1e-5 {
		return true
	}
	hUnit := hd.Scale(1.0 / hLen)
	for _, v := range vis {
		vd := v.B.Sub(v.A)
		vLen := vd.Len()
		if vLen+1e-3 < hLen {
			continue
		}
		vUnit := vd.Scale(1.0 / vLen)
		if math.Abs(hUnit.Cross(vUnit)) > 1e-3 {
			continue
		}
		// Distance of h.A from line of v.
		if math.Abs(h.A.Sub(v.A).Cross(vUnit)) > 1e-2 {
			continue
		}
		t0 := h.A.Sub(v.A).Dot(vUnit)
		t1 := h.B.Sub(v.A).Dot(vUnit)
		if t0 > t1 {
			t0, t1 = t1, t0
		}
		if t0 >= -1e-2 && t1 <= vLen+1e-2 {
			return true
		}
	}
	return false
}

func dedupProjectedCircles(in []ProjectedCircle) []ProjectedCircle {
	type cKey struct{ x, y, r int64 }
	seen := make(map[cKey]bool, len(in))
	out := make([]ProjectedCircle, 0, len(in))
	q := func(v float64) int64 { return int64(math.Round(v * 200.0)) }
	for _, c := range in {
		k := cKey{q(c.Center.X), q(c.Center.Y), q(c.Radius)}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, c)
	}
	return out
}

func collectSnapPoints(lines []Line2D) []Vec2 {
	type ptKey struct{ x, y int64 }
	seen := make(map[ptKey]bool, len(lines))
	out := make([]Vec2, 0, len(lines))
	q := func(v float64) int64 { return int64(math.Round(v * 100.0)) }
	add := func(p Vec2) {
		k := ptKey{q(p.X), q(p.Y)}
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	for _, ln := range lines {
		add(ln.A)
		add(ln.B)
	}
	return out
}

func populateCompAnchors(res *ProjectedViewResult) {
	if res.CompAnchors == nil {
		res.CompAnchors = make(map[string]Vec2)
	}
	// Pick the highest-Y (topmost) visible midpoint per component so leaders attach cleanly to outer edges.
	bestY := make(map[string]float64)
	for _, ln := range res.VisibleLines {
		if ln.CompID == "" {
			continue
		}
		mid := ln.A.Add(ln.B).Scale(0.5)
		if prevY, ok := bestY[ln.CompID]; !ok || mid.Y > prevY {
			bestY[ln.CompID] = mid.Y
			res.CompAnchors[ln.CompID] = mid
		}
	}
}

// The canvas and all vector exporters share the evaluated caption. Reserve
// the arrow and letter at the ends of cutting planes on the parent view.
func projectionCaption(v *DrawingView, pv *ProjectedViewResult) string {
	label := v.Name
	if v.Kind == "section" && v.SectionLine != nil && v.SectionLine.Label != "" {
		label = fmt.Sprintf("剖面 %s-%s", v.SectionLine.Label, v.SectionLine.Label)
	} else if v.Kind == "detail" && v.DetailCircle != nil && v.DetailCircle.Label != "" {
		label = "局部视图 " + v.DetailCircle.Label
	} else if v.Kind == "auxiliary" && v.Ext != nil && v.Ext.Auxiliary != nil && v.Ext.Auxiliary.Label != "" { // port-drawing-ext
		label = "辅助视图 " + v.Ext.Auxiliary.Label
	}
	if v.Exploded && !strings.Contains(label, "爆炸") {
		label += " (爆炸)"
	}
	return label + "  " + FormatScaleLabel(pv.Scale)
}

func projectionCaptionPosition(sh *DrawingSheet, v *DrawingView, pv *ProjectedViewResult) Vec2 {
	pos := V2((pv.BoundsMin.X+pv.BoundsMax.X)/2, pv.BoundsMin.Y-6)
	half := estimateTextWidthMM(pv.Caption, 3.5, false)/2 + 2
	var markers []Vec2
	for _, child := range sh.Views {
		if child.ParentViewID != v.ID || child.SectionLine == nil {
			continue
		}
		l := child.SectionLine
		offset := l.End.Sub(l.Start).Unit().Perp().Scale(9.5)
		if l.FlipDir {
			offset = offset.Scale(-1)
		}
		for _, pt := range []Vec2{l.Start, l.End} {
			markers = append(markers, pt, pt.Add(offset))
		}
	}
	fits := func(x float64) bool {
		for _, p := range markers {
			if math.Abs(p.Y-pos.Y) < 5 && math.Abs(p.X-x) < half+2 {
				return false
			}
		}
		return true
	}
	if !fits(pos.X) {
		width, _ := PaperDimensions(sh.PaperSize, sh.Orientation)
		for dx := 2.0; dx <= half+18; dx += 2 {
			for _, x := range []float64{pos.X + dx, pos.X - dx} {
				if x-half > 25 && x+half < width-10 && fits(x) {
					return V2(x, pos.Y)
				}
			}
		}
		pos.Y -= 7
	}
	return pos
}
