package cad

import (
	"fmt"
	"math"
)

// The exact solid is a prism of the *trimmed* face. Projecting the cuts
// onto the support before extrusion keeps the rim walls normal to the
// sheet even if a trimming plane was oblique.
func (d *Document) trimmedFill(f *Feature, b *BuildResult) (*planarFill, []SurfaceBody, error) {
	var cuts []SurfaceBody
	id := f.SourceFeature
	for range len(d.Features) + 1 {
		src := d.Feature(id)
		if src == nil {
			break
		}
		switch src.Kind {
		case FeatSurfaceTrim:
			info := b.Surface(id)
			if info == nil || info.ApproxInput || len(cuts) >= 64 {
				return nil, nil, nil
			}
			cuts = append(cuts, *info)
			id = src.SourceFeature
		case FeatSurfaceUntrim:
			restored, err := d.restoredSheet(src)
			if err != nil {
				return nil, nil, err
			}
			id = restored
		case FeatSurfaceFill, FeatSurfaceOffset:
			if len(cuts) == 0 {
				return nil, nil, nil
			}
			def, err := d.changedSheet(id)
			if err != nil {
				return nil, nil, err
			}
			if def.filled == nil {
				return nil, nil, nil
			}
			info := b.Surface(f.SourceFeature)
			if info == nil || info.ConsumedBy != "" && info.ConsumedBy != f.ID || b.Effects[f.SourceFeature] == nil {
				return nil, nil, fmt.Errorf("填充源曲面不可用或已被消耗")
			}
			return def.filled, cuts, f.validateThicken()
		default:
			return nil, nil, nil
		}
	}
	return nil, nil, nil
}

func wallStart(f *Feature) float64 {
	if f.Midplane {
		return -f.Thickness / 2
	}
	if f.Reverse {
		return -f.Thickness
	}
	return 0
}

func (d *Document) exactPlanarWall(f *Feature, b *BuildResult, fill *planarFill) (ExactStep, error) {
	face, err := d.surfaceStep(b, f.SourceFeature)
	if err != nil {
		return ExactStep{}, err
	}
	n := fill.sketch.Plane.Normal()
	data := []float64{f.solidMode(), f.Thickness, 3, wallStart(f), n.X, n.Y, n.Z, float64(b.Surface(f.SourceFeature).BoundaryLoops)}
	return ExactStep{Kind: exactNormalWall, Values: append(data, face.Values...)}, nil
}

// Each boundary edge is either a new cut or a (possibly shortened) part
// of an old display chord. Only the original support can certify a rod
// or bore as cylindrical. Never fit arcs to samples of splines.
type fillRim struct {
	a, b   Vec3
	source exactSeg
}

func (def *planarFill) rims() ([]fillRim, error) {
	var edges []fillRim
	for _, s := range def.sections {
		row := surfaceLoft{sections: []surfaceSection{s}, breaks: s.knots, closed: true}
		u, spans, err := row.samples()
		if err != nil {
			return nil, err
		}
		for i, t := range u {
			curve := s.segs[spans[i]]
			if s.approx {
				curve.kind = 2
			}
			edges = append(edges, fillRim{s.point(t), s.point(u[(i+1)%len(u)]), curve})
		}
	}
	return edges, nil
}

func (def *planarFill) side(f *Feature, a, b Vec3, cuts []SurfaceBody, edges []fillRim) (FaceSurface, error) {
	pl := def.sketch.Plane
	n := pl.Normal()
	wall := FaceSurface{FeatureID: f.ID, Planar: true, Kind: SurfacePlane, Normal: b.Sub(a).Cross(n).Unit(), Origin: a}
	for _, cut := range cuts {
		if math.Abs(cut.CutNormal.Dot(a.Sub(cut.CutOrigin))) < 1e-7 && math.Abs(cut.CutNormal.Dot(b.Sub(cut.CutOrigin))) < 1e-7 {
			wall.ID = makeFaceID(f.ID, "rim:trim:"+cut.ID)
			return wall, nil
		}
	}
	for _, edge := range edges {
		d := edge.b.Sub(edge.a)
		if math.Abs(d.Unit().Dot(b.Sub(a).Unit())) < 1-1e-8 {
			continue
		}
		inside := func(p Vec3) bool {
			t := p.Sub(edge.a).Dot(d) / d.Dot(d)
			return t >= -1e-6 && t <= 1+1e-6 && edge.a.Add(d.Scale(t)).Dist(p) < 1e-7
		}
		if !inside(a) || !inside(b) {
			continue
		}
		curve := edge.source
		wall.ID = makeFaceID(f.ID, "rim:entity:"+curve.sourceID)
		wall.profileSource = curve.sourceID
		switch curve.kind {
		case 1:
			wall.Planar, wall.Kind = false, SurfaceCylinder
			wall.Origin, wall.Normal, wall.Radius = pl.ToWorld(curve.center), n, curve.radius
		case 2, exactEllipse:
			wall.Planar, wall.Kind, wall.splineWall, wall.Normal = false, SurfaceGeneral, true, n
		}
		return wall, nil
	}
	return wall, fmt.Errorf("无法定位加厚边界的草图或剪裁来源")
}

func (def *planarFill) trimmedWallMesh(f *Feature, sheet *Mesh, cuts []SurfaceBody) (*Mesh, error) {
	edges, err := def.rims()
	if err != nil {
		return nil, err
	}
	pl := def.sketch.Plane
	n := pl.Normal()
	start := n.Scale(wallStart(f))
	end := start.Add(n.Scale(f.Thickness))
	m := NewMesh()
	length := len(sheet.Verts)
	for _, shift := range []Vec3{start, end} {
		for _, p := range sheet.Verts {
			m.Verts = append(m.Verts, p.Add(shift))
		}
	}
	bot, top := makeFaceID(f.ID, "cap_bot"), makeFaceID(f.ID, "cap_top")
	m.Faces = map[TopoID]FaceSurface{
		bot: {ID: bot, FeatureID: f.ID, Planar: true, Kind: SurfacePlane, Origin: pl.Origin.Add(start), Normal: n.Scale(-1), profileCap: true},
		top: {ID: top, FeatureID: f.ID, Planar: true, Kind: SurfacePlane, Origin: pl.Origin.Add(end), Normal: n, profileCap: true},
	}
	uses := map[surfaceEdgeKey]int{}
	for _, tri := range sheet.Tris {
		m.Tris = append(m.Tris, Tri{tri[0], tri[2], tri[1]}, Tri{tri[0] + length, tri[1] + length, tri[2] + length})
		m.FaceIDs = append(m.FaceIDs, bot, top)
		for j, a := range tri {
			uses[makeSurfaceEdgeKey(a, tri[(j+1)%3])]++
		}
	}
	next := map[int]int{}
	for _, tri := range sheet.Tris {
		for j, a := range tri {
			b := tri[(j+1)%3]
			if uses[makeSurfaceEdgeKey(a, b)] != 1 {
				continue
			}
			side, err := def.side(f, sheet.Verts[a], sheet.Verts[b], cuts, edges)
			if err != nil {
				return nil, err
			}
			m.Faces[side.ID] = side
			m.Tris = append(m.Tris, Tri{a, b, b + length}, Tri{a, b + length, a + length})
			m.FaceIDs = append(m.FaceIDs, side.ID, side.ID)
			next[a] = b
		}
	}
	outer := 0
	for i := 0; i < length; i++ {
		if _, ok := next[i]; !ok {
			continue
		}
		var rim []Vec2
		for j := i; ; {
			k, ok := next[j]
			if !ok {
				return nil, fmt.Errorf("剪裁边界未闭合")
			}
			rim = append(rim, pl.ToLocal(sheet.Verts[j]))
			delete(next, j)
			if k == i {
				break
			}
			j = k
		}
		if SignedArea(rim) > 0 {
			outer++
		}
	}
	if outer != 1 {
		return nil, fmt.Errorf("剪裁后需保留一个连通平面区域")
	}
	if check := CheckGeometry([]*Mesh{m}); !check.Valid {
		return nil, fmt.Errorf("平面加厚未闭合，%s", check.Summary)
	}
	return m, nil
}
