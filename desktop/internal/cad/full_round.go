package cad

import (
	"context"
	"fmt"
	"math"
)

// For the two common edges at the centre face, each side uses a setback
// of r*tan(angle/2). Solve both simultaneously so the middle flat really
// disappears, including when the flanks have different draft angles.
func fullRoundPick(body *Mesh, faces []FaceRef) (detailPick, error) {
	var p detailPick
	tess := body.BuildTessellation("fullround")
	var ids [3]TopoID
	var n [3]Vec3
	for i, ref := range faces {
		g := matchFaceGroupByRef(tess, ref)
		if g == nil || g.Disconnected || !g.Planar {
			return p, fmt.Errorf("完整圆角需要连通平面，第 %d 个面无效", i+1)
		}
		ids[i], n[i] = g.ID, g.Normal.Unit()
	}
	edges := body.StructuralEdges(15)
	var mid [2]Vec3
	var dir [2]Vec3
	for i, side := range [2]TopoID{ids[0], ids[2]} {
		for _, edge := range tess.EdgeGroups {
			if edge.FaceIDs != [2]TopoID{side, ids[1]} && edge.FaceIDs != [2]TopoID{ids[1], side} {
				continue
			}
			if dir[i].Len() > 0 {
				return p, fmt.Errorf("完整圆角侧面与中心面必须只共用一条直边")
			}
			line, ok := structuralLine(edges, edge)
			if !ok || edge.CurveKind != "line" || !line.Convex {
				return p, fmt.Errorf("完整圆角需要中心面两侧的凸直边")
			}
			mid[i] = edge.Start.Add(edge.End).Scale(.5)
			dir[i] = edge.End.Sub(edge.Start)
		}
		if dir[i].Len() < 1e-6 {
			return p, fmt.Errorf("完整圆角的中心面与两个侧面必须相邻")
		}
	}
	width := mid[1].Dist(mid[0])
	x, y := mid[1].Sub(mid[0]).Unit(), n[1]
	z := x.Cross(y).Unit()
	if width < 1e-5 || math.Abs(x.Dot(y)) > 1e-7 || n[0].Dot(x) >= -1e-5 || n[2].Dot(x) <= 1e-5 {
		return p, fmt.Errorf("完整圆角中心面宽度或侧面方向无效")
	}
	length := dir[0].Len()
	for _, delta := range dir {
		if z.Cross(delta).Len() > 1e-6 || math.Abs(math.Abs(delta.Dot(z))-length) > 1e-6 {
			return p, fmt.Errorf("完整圆角需要两条平行等长、端点对齐的直边")
		}
	}
	p.kind = "fullRound"
	p.axis = z.Scale(length)
	p.a, p.b = mid[0].Sub(p.axis.Scale(.5)), mid[1].Sub(p.axis.Scale(.5))
	p.inside, p.normal = n[0], n[2]
	p.d1 = math.Atan2(-n[0].Dot(x), n[0].Dot(y))
	p.d2 = math.Atan2(n[2].Dot(x), n[2].Dot(y))
	t1, t2 := math.Tan(p.d1/2), math.Tan(p.d2/2)
	p.radius = width / (t1 + t2)
	p.center = p.a.Add(x.Scale(p.radius * t1)).Sub(y.Scale(p.radius))
	if !isFinite(p.radius) || p.radius < 1e-5 || math.Max(p.d1, p.d2) >= math.Pi-1e-4 {
		return p, fmt.Errorf("完整圆角截面退化")
	}
	return p, nil
}

func (p detailPick) roundCutter(id string) (*Mesh, float64) {
	r, z := p.radius, p.axis.Unit()
	x := p.b.Sub(p.a).Unit()
	y := z.Cross(x)
	margin := math.Max(1e-4, math.Min(p.axis.Len(), r)*.02)
	back := z.Scale(-margin)
	center := p.center.Add(back)
	var section []Vec3
	area := 0.
	// Include the exact point of tangency with the disappearing face.
	for i, angle := range [2]float64{p.d1, p.d2} {
		n := max(12, int(math.Ceil(angle*64/math.Pi)))
		step := angle / float64(n)
		area += r * r * (math.Tan(angle/2) - .5*float64(n)*math.Sin(step))
		for j := i; j <= n; j++ {
			a := float64(j) * step
			if i == 0 {
				a -= angle
			}
			q := center.Add(x.Scale(r * math.Sin(a))).Add(y.Scale(r * math.Cos(a)))
			section = append(section, q)
		}
	}
	count := len(section) - 1
	section = append(section,
		section[count].Add(p.normal.Scale(margin)),
		p.b.Add(back).Add(p.normal.Add(y).Scale(margin)),
		p.a.Add(back).Add(p.inside.Add(y).Scale(margin)),
		section[0].Add(p.inside.Scale(margin)))
	skin := makeFaceID(id, "fullround")
	faces := map[TopoID]FaceSurface{skin: {ID: skin, Kind: SurfaceCylinder, FeatureID: id, Origin: p.center, Normal: z, Radius: r}}
	names := make([]TopoID, len(section))
	for i := range count {
		names[i] = skin
	}
	tool := prismMeshTagged(section, z, p.axis.Len()+2*margin, "", "", names, faces)
	return tool, area * p.axis.Len()
}

// BuildFullRoundFillet resolves the side, centre and opposite side on
// the unmodified input, then removes a single circular-section cutter.
func (d *Document) buildFullRoundFillet(ctx context.Context, f *Feature, res *BuildResult) (*Mesh, error) {
	refs := f.Faces
	if len(refs) == 0 {
		refs = f.TargetFaces
	}
	if len(refs) != 3 {
		return nil, fmt.Errorf("完整圆角应按侧面、中心面、另一侧面选择 3 个相邻面")
	}
	selected, updated, err := res.resolvePickedFaces(res.Bodies, refs, true)
	if err != nil {
		return nil, err
	}
	for i, row := range selected {
		if len(row) != 3 {
			continue
		}
		body := res.Bodies[i]
		p, err := fullRoundPick(body, row)
		if err != nil {
			return nil, err
		}
		p.body = i
		cutter, want := p.roundCutter(f.ID)
		if cutter == nil || cutter.Volume() <= 1e-9 {
			return nil, fmt.Errorf("完整圆角切削体退化")
		}
		result, _ := refineBooleanContext(ctx, body, cutter, boolSubtract)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if result == nil || result.Volume() < 1e-9 || math.Abs(body.Volume()-result.Volume()-want) > math.Max(1e-5, want*1e-4) {
			return nil, fmt.Errorf("完整圆角切削超出邻面或受到孔、凹槽干涉")
		}
		if res.detailPicks == nil {
			res.detailPicks = make(map[string][]detailPick)
		}
		res.detailPicks[f.ID] = []detailPick{p}
		res.Bodies[i] = result
		f.Faces, f.TargetFaces = updated, nil
		return cutter, nil
	}
	return nil, fmt.Errorf("完整圆角必须选择同一实体上的三个面")
}

// FullRoundRadius reports the radius solved at the feature's own input.
func (b *BuildResult) FullRoundRadius(id string) float64 {
	if b != nil {
		if picks := b.detailPicks[id]; len(picks) == 1 && picks[0].kind == "fullRound" {
			return picks[0].radius
		}
	}
	return 0
}
