package cad

import (
	"context"
	"fmt"
	"math"
	"slices"
)

// Each ID must identify exactly one live source. Only pre-topology files
// (no ID) may fall back to the original coordinate-based match.
func (b *BuildResult) resolvePickedFaces(bodies []*Mesh, refs []FaceRef, planar bool) ([][]FaceRef, []FaceRef, error) {
	var aliases map[TopoID]TopoID
	if b != nil && len(refs) != 0 {
		if b.HistoryLimited || b.Retained {
			for _, ref := range refs {
				if ref.TopoID != "" {
					return nil, nil, fmt.Errorf("无法验证面 %s 的重建历史", ref.TopoID)
				}
			}
		}
		aliases = faceAliases(b.FaceHistory)
	}
	return resolveFacesOn(bodies, refs, planar, nil, aliases)
}

func (b *BuildResult) resolvePlanarFace(bodies []*Mesh, id TopoID) (FaceSurface, error) {
	if b != nil {
		live, err := b.liveFace(id)
		if err != nil {
			return FaceSurface{}, err
		}
		id = live
	}
	return ResolvePlanarFace(bodies, id)
}

// Openings and custom wall selectors must see the same input topology. Do not
// tessellate a second time for per-face overrides.
func resolveFacesOn(bodies []*Mesh, refs []FaceRef, planar bool, set topologySet, aliases map[TopoID]TopoID) ([][]FaceRef, []FaceRef, error) {
	byBody := make([][]FaceRef, len(bodies))
	updated := slices.Clone(refs)
	seen := map[TopoID]bool{}
	for i, ref := range refs {
		if ref.TopoID == "" {
			for j := range bodies {
				byBody[j] = append(byBody[j], ref)
			}
			continue
		}
		if set == nil {
			set = sourceTopology(bodies)
		}
		// Model with the live support, but persist the authoring name and
		// the refreshed analytic geometry for rollback and exact replay.
		if live, changed := aliases[ref.TopoID]; changed {
			if live == "" {
				return nil, nil, fmt.Errorf("面 %s 已删除或分裂，请重新选择参考", ref.TopoID)
			}
			ref.TopoID = live
		}
		if seen[ref.TopoID] {
			return nil, nil, fmt.Errorf("面 %s 被重复选择", ref.TopoID)
		}
		seen[ref.TopoID] = true
		fg, j, err := set.face(ref.TopoID)
		if err != nil {
			return nil, nil, err
		}
		if planar && !fg.Planar || ref.SurfaceKind != "" && fg.SurfaceKind != ref.SurfaceKind {
			return nil, nil, fmt.Errorf("所选面 %s 的几何类型不适用或已改变", fg.ID)
		}
		ref.Point, ref.Normal, ref.SurfaceKind = fg.Origin, fg.Normal, fg.SurfaceKind
		updated[i] = ref
		updated[i].TopoID = refs[i].TopoID
		byBody[j] = append(byBody[j], ref)
	}
	return byBody, updated, nil
}

// Open shells are located by face provenance. A closed shell may have a
// separate body selection, or use the historical whole-part default.
func (f *Feature) shellTarget(i int, selected [][]FaceRef) bool {
	if len(f.Faces) > 0 {
		return len(selected[i]) > 0
	}
	return len(f.BodyIndices) == 0 || slices.Contains(f.BodyIndices, i)
}

func (d *Document) shellFeature(f *Feature, res *BuildResult) (*Mesh, error) {
	if len(res.Bodies) == 0 {
		return nil, fmt.Errorf("抽壳需要已有实体")
	}
	if len(f.Faces) > 0 && len(f.BodyIndices) > 0 {
		return nil, fmt.Errorf("开口抽壳按面选择目标，封闭抽壳可指定实体列表")
	}
	var set topologySet
	if len(f.FaceThickness) > 0 {
		set = sourceTopology(res.Bodies)
	}
	if res.HistoryLimited && len(f.Faces)+len(f.FaceThickness) != 0 {
		return nil, fmt.Errorf("面历史超出记录上限，无法验证抽壳参考")
	}
	aliases := faceAliases(res.FaceHistory)
	selected, refs, err := resolveFacesOn(res.Bodies, f.Faces, false, set, aliases)
	if err != nil {
		return nil, err
	}
	overrides, walls, err := f.shellOverrides(set, selected, aliases)
	if err != nil {
		return nil, err
	}
	shells := slices.Clone(res.Bodies)
	removed := &Mesh{}
	for i, b := range res.Bodies {
		if !f.shellTarget(i, selected) {
			continue
		}
		var shell, rem *Mesh
		if len(overrides[i]) == 0 {
			shell, rem, err = smoothHollow(b, f, selected[i])
		}
		if err == nil && shell == nil {
			shell, rem, err = ShellMeshEx(b, ShellOptions{
				FeatureID: f.ID, Thickness: f.Thickness, Outward: f.ShellOutward, RemovedFaces: selected[i], FaceThickness: overrides[i],
			})
		}
		if err != nil {
			return nil, err
		}
		if len(overrides[i]) != 0 {
			if check := CheckGeometry([]*Mesh{shell}); !check.Valid {
				return nil, fmt.Errorf("多厚度抽壳无效：%s", check.Summary)
			}
		}
		shells[i] = shell
		removed.Append(rem)
	}
	res.rememberWalls(f.ID, walls)
	if len(res.Bodies) > 1 {
		res.captureShell(f, selected, overrides, set)
	}
	res.Bodies, f.Faces = shells, refs
	return removed, nil
}

// The mesh can subdivide a straight logical edge at triangle boundaries.
// Recover the adjacent normals from its own segment, never from a nearby
// parallel edge, and span the full logical length with the cutter.
func structuralLine(edges []StructuralEdge, eg EdgeGroup) (StructuralEdge, bool) {
	line := EdgeRef{TopoID: eg.ID, CurveKind: eg.CurveKind, A: eg.Start, B: eg.End}
	dir, length := line.Dir(), line.Length()
	tol := math.Max(1e-7, length*1e-8)
	if length < tol {
		return StructuralEdge{}, false
	}
	onLine := func(p Vec3) bool {
		v := p.Sub(eg.Start)
		return v.Cross(dir).Len() <= tol && v.Dot(dir) >= -tol && v.Dot(dir) <= length+tol
	}
	for _, se := range edges {
		if onLine(se.Ref.A) && onLine(se.Ref.B) && se.Ref.Length() > tol {
			if se.Ref.Dir().Dot(dir) < 0 {
				line.A, line.B = line.B, line.A
			}
			se.Ref = line
			return se, true
		}
	}
	return StructuralEdge{}, false
}

type detailEdge struct {
	rimNormal Vec3 // for a complete perpendicular rim, side 1 is the cap
	index     int
	body      int
	straight  StructuralEdge
	curve     *EdgeGroup
}

func resolveDetailEdges(ctx context.Context, res *BuildResult, refs []EdgeRef, set topologySet) ([]detailEdge, []EdgeRef, error) {
	bodies := res.Bodies
	structural := make(map[int][]StructuralEdge)
	edges := func(i int) []StructuralEdge {
		if _, ok := structural[i]; !ok {
			structural[i] = bodies[i].StructuralEdges(20)
		}
		return structural[i]
	}
	updated := slices.Clone(refs)
	var hits []detailEdge
	seen := map[TopoID]bool{}
	for i, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if ref.TopoID != "" {
			eg, bi, err := res.resolveEdge(set, ref.TopoID)
			if err != nil {
				return nil, nil, err
			}
			if seen[eg.ID] {
				return nil, nil, fmt.Errorf("边线 %s 被重复选择", eg.ID)
			}
			seen[eg.ID] = true
			if ref.CurveKind != "" && eg.CurveKind != ref.CurveKind {
				return nil, nil, fmt.Errorf("边线 %s 的几何类型已改变", eg.ID)
			}
			updated[i] = EdgeRef{TopoID: ref.TopoID, CurveKind: eg.CurveKind, A: eg.Start, B: eg.End}
			if eg.CurveKind != "line" {
				hits = append(hits, detailEdge{index: i, body: bi, curve: &eg})
				continue
			}
			se, ok := structuralLine(edges(bi), eg)
			if !ok {
				return nil, nil, fmt.Errorf("边线 %s 无法生成圆角或倒角", eg.ID)
			}
			hits = append(hits, detailEdge{index: i, body: bi, straight: se})
			continue
		}
		for bi, body := range bodies {
			if se, ok := MatchEdge(edges(bi), ref, math.Max(0.2, body.diagonal()*0.01)); ok {
				hits = append(hits, detailEdge{index: i, body: bi, straight: se})
				break
			}
		}
		if len(hits) != i+1 {
			return nil, nil, fmt.Errorf("找不到所选的边线，模型可能已改变")
		}
	}
	return hits, updated, nil
}

// Resolve all selectors against the same prefix. Do not publish any new
// body or update any stored selector if a later cutter fails.
func (d *Document) detailMesh(ctx context.Context, f *Feature, res *BuildResult) (*Mesh, error) {
	// port-part-adv: Full-Round Fillet across 3 adjacent faces.
	if f.Kind == FeatFillet && f.FilletType == "full_round" {
		return d.buildFullRoundFillet(ctx, f, res)
	}
	if len(f.Edges) == 0 {
		return nil, fmt.Errorf("未选择边线")
	}
	fillet := f.Kind == FeatFillet
	isVarFillet := fillet && f.FilletType == "variable" // port-part-adv
	var set topologySet
	if slices.ContainsFunc(f.Edges, func(ref EdgeRef) bool { return ref.TopoID != "" }) {
		set = sourceTopology(res.Bodies)
	}
	hits, refs, err := resolveDetailEdges(ctx, res, f.Edges, set)
	if err != nil {
		return nil, err
	}
	if isVarFillet { // port-part-adv: Variable-Radius Fillet
		// Curved legacy selections and legacy laws that clamp to a
		// minimum radius retain the previous preview-only behavior.
		stations, _, _ := f.filletLaw()
		if len(f.RadiusStations) > 0 || stations != nil && !slices.ContainsFunc(hits, func(h detailEdge) bool { return h.curve != nil }) {
			return applyStationFillet(ctx, f, res, hits, refs)
		}
		if f.RadiusStart <= 0 && f.RadiusEnd <= 0 {
			return nil, fmt.Errorf("变量圆角起始或结束半径必须大于 0")
		}
		bodies := slices.Clone(res.Bodies)
		effect := &Mesh{}
		straightIndex := 0
		for _, hit := range hits {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if hit.curve != nil {
				r := math.Max(f.RadiusStart, f.RadiusEnd)
				if f.RadiusMid > r {
					r = f.RadiusMid
				}
				b, tool, cerr := applyCurvedChainDetailContext(ctx, bodies[hit.body], *hit.curve, true, r, r, f.ID)
				if cerr != nil {
					return nil, fmt.Errorf("边线 %s，%w", hit.curve.ID, cerr)
				}
				if tool == nil || tool.Volume() < 1e-9 {
					return nil, fmt.Errorf("曲边 %s 无法生成圆角", hit.curve.ID)
				}
				bodies[hit.body] = b
				effect.Append(tool)
				continue
			}
			tool := VariableFilletCutter(hit.straight, f.RadiusStart, f.RadiusMid, f.RadiusEnd, f.ID)
			if tool == nil || tool.Volume() < 1e-9 {
				return nil, fmt.Errorf("第 %d 条边线无法生成变量圆角", hit.index+1)
			}
			retagMeshFeature(tool, f.ID, fmt.Sprintf("e%d", straightIndex))
			straightIndex++
			if hit.straight.Convex {
				bodies[hit.body], _ = refineBooleanContext(ctx, bodies[hit.body], tool, boolSubtract)
			} else {
				bodies[hit.body], _ = refineBooleanContext(ctx, bodies[hit.body], tool, boolUnion)
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			effect.Append(tool)
		}
		if effect.Volume() < 1e-9 {
			return nil, fmt.Errorf("所选边线无法生成变量圆角")
		}
		res.Bodies, f.Edges = bodies, refs
		return effect, nil
	}
	if effect, handled, e := trySmoothRim(f, res, hits, refs, set); handled {
		return effect, e
	}
	picks := make([]detailPick, len(hits))
	ends := detailEndSupports(res.Bodies, hits)
	rolls := make(map[int]rootRoll)
	for i := range hits {
		if !fillet {
			orientChamfer(&hits[i].straight)
		}
		pick, err := f.detailDimensions(hits[i])
		if err != nil {
			return nil, fmt.Errorf("第 %d 条边线，%w", i+1, err)
		}
		hit := hits[i]
		if hit.curve == nil {
			if c, ok := cylinderIntersection(res.Bodies[hit.body], hit.straight); ok {
				pick.a, pick.b = c.a, c.b
				if fillet && !hit.straight.Convex && c.extern && c.d > 1e-6 {
					rolls[i] = c.roll(pick.d1)
					pick.kind, pick.normal = "cylinderPlane", c.flat.Normal.Unit()
					pick.radius, pick.center, pick.axis = c.wall.Radius, c.wall.Origin, c.wall.Normal.Unit()
				}
			} else {
				pick.repeat = detailSupportPlanes(res.Bodies[hit.body].Faces, ends[hit.body], hit.straight, refs[i].TopoID)
			}
		}
		picks[i] = pick
	}
	if len(rolls) > 0 && len(rolls) != len(hits) {
		return nil, fmt.Errorf("平面与外圆柱相接的柱根圆角需与普通圆角分开创建")
	}
	if err := checkSetbacks(res.Bodies, hits, picks, fillet); err != nil {
		return nil, err
	}
	bodies := slices.Clone(res.Bodies)
	effect := &Mesh{}
	for _, hit := range hits {
		if hit.curve == nil {
			continue
		}
		b, tool, err := applyCurvedChainDetailContext(ctx, bodies[hit.body], *hit.curve, fillet, picks[hit.index].d1, picks[hit.index].d2, f.ID)
		if err != nil {
			return nil, fmt.Errorf("边线 %s，%w", hit.curve.ID, err)
		}
		if tool == nil || tool.Volume() < 1e-9 {
			return nil, fmt.Errorf("曲边 %s 无法生成圆角或倒角", hit.curve.ID)
		}
		bodies[hit.body] = b
		effect.Append(tool)
	}
	straightIndex := 0
	for _, hit := range hits {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if hit.curve != nil {
			continue
		}
		d1, d2 := picks[hit.index].d1, picks[hit.index].d2
		var tool *Mesh
		if roll, ok := rolls[hit.index]; ok {
			tool, err = roll.preview(res.Bodies[hit.body], hit.straight)
			if err != nil {
				return nil, fmt.Errorf("第 %d 条边线，%w", hit.index+1, err)
			}
		} else if fillet {
			tool = FilletCutter(hit.straight, d1)
		} else {
			tool = ChamferCutterAsym(hit.straight, d1, d2)
		}
		if tool == nil || tool.Volume() < 1e-9 {
			return nil, fmt.Errorf("第 %d 条边线无法生成圆角或倒角", hit.index+1)
		}
		retagMeshFeature(tool, f.ID, fmt.Sprintf("e%d", straightIndex))
		straightIndex++
		if hit.straight.Convex {
			bodies[hit.body], _ = refineBooleanContext(ctx, bodies[hit.body], tool, boolSubtract)
		} else if roll, ok := rolls[hit.index]; ok {
			bodies[hit.body] = roll.mergePreview(ctx, bodies[hit.body], tool)
			if bodies[hit.body] == nil {
				return nil, fmt.Errorf("第 %d 条边线的柱根圆角未形成封闭的单一接触区域", hit.index+1)
			}
		} else {
			bodies[hit.body], _ = refineBooleanContext(ctx, bodies[hit.body], tool, boolUnion)
		}
		effect.Append(tool)
	}
	for i, b := range bodies {
		if b == res.Bodies[i] {
			continue
		}
		if b == nil || b.SignedVolume() < 1e-9 || b.Diagnose().OpenEdges > 0 {
			return nil, fmt.Errorf("圆角或倒角使实体消失、翻转或产生开边，请减小尺寸或选择完整的边线链")
		}
	}
	if effect.Volume() < 1e-9 {
		return nil, fmt.Errorf("所选边线无法生成圆角或倒角")
	}
	if res.detailPicks == nil {
		res.detailPicks = make(map[string][]detailPick)
	}
	res.detailPicks[f.ID] = picks
	res.Bodies, f.Edges = bodies, refs
	return effect, nil
}

// TopologyProblems marks selectors that cannot identify one continuous
// source. The result contains only failed IDs for compact inspection.
func TopologyProblems(set []*Tessellation) map[TopoID]string {
	bad := make(map[TopoID]string)
	seen := make(map[TopoID]bool)
	visit := func(id TopoID) {
		if id == "" {
			bad[id] = "missing"
		} else if seen[id] {
			bad[id] = "ambiguous"
		}
		seen[id] = true
	}
	for _, tess := range set {
		if tess == nil {
			continue
		}
		disconnected := map[TopoID]bool{}
		for _, f := range tess.FaceGroups {
			visit(f.ID)
			if f.Disconnected {
				bad[f.ID] = "split"
				disconnected[f.ID] = true
			}
		}
		for _, e := range tess.EdgeGroups {
			visit(e.ID)
			if e.Ambiguous {
				bad[e.ID] = "ambiguous"
			} else if e.hasSplitSupport(disconnected) {
				bad[e.ID] = "split"
			}
		}
	}
	return bad
}
