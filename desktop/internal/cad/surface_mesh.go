package cad

import (
	"fmt"
	"math"
	"slices"
)

const maxSurfaceSamples = 2048

type surfaceLoft struct {
	interpolation  *loftInterpolation
	sections       []surfaceSection
	breaks         []float64 // exact piece boundaries, before any display subdivision
	closed, approx bool
}

func (d *Document) surfaceSections(f *Feature) (*surfaceLoft, error) {
	var sections []surfaceSection
	switch f.Kind {
	case FeatSurfaceExtrude:
		section, err := makePatchSection(d.Sketch(f.SketchID), true)
		if err != nil {
			return nil, err
		}
		start, end := 0., f.Depth
		if f.Midplane {
			start, end = -f.Depth/2, f.Depth/2
		} else if f.Both {
			start = -f.Depth2
		}
		if f.Reverse {
			start, end = -end, -start
		}
		lower, upper := section, section
		pl := section.plane
		lower.plane.Origin = pl.Origin.Add(pl.Normal().Scale(start))
		upper.plane.Origin = pl.Origin.Add(pl.Normal().Scale(end))
		sections = []surfaceSection{lower, upper}
	case FeatSurfaceLoft, FeatLoft, FeatBoundary, FeatSurfaceBlend:
		ids := f.ProfileSketchIDs
		if len(ids) == 0 {
			ids = []string{f.SketchID, f.SecondSketchID}
		}
		if len(ids) < 2 || len(ids) > maxSurfaceProfiles {
			return nil, fmt.Errorf("曲面放样需要 2 到 %d 个截面", maxSurfaceProfiles)
		}
		visited := map[string]bool{}
		for i, id := range ids {
			if visited[id] {
				return nil, fmt.Errorf("同一个草图不能作为两个截面")
			}
			visited[id] = true
			section, err := makePatchSection(d.Sketch(id), f.Kind != FeatSurfaceBlend || f.RationalPatch)
			if err != nil {
				return nil, fmt.Errorf("第 %d 个截面，%w", i+1, err)
			}
			sections = append(sections, section)
		}
	default:
		return nil, fmt.Errorf("未知截面类型")
	}
	return d.alignLoftSections(f, sections)
}

func (d *Document) alignLoftSections(f *Feature, sections []surfaceSection) (*surfaceLoft, error) {
	shape := &surfaceLoft{}
	first := sections[0]
	normal := first.plane.Normal()
	sameCount := true
	var direction float64
	for i, sec := range sections {
		shape.approx = shape.approx || sec.approx
		sameCount = sameCount && len(sec.segs) == len(first.segs)
		if i == 0 {
			continue
		}
		if first.closed != sec.closed {
			return nil, fmt.Errorf("放样截面需全部开放或全部闭合")
		}
		if f.naturalLoft() || f.controlledLoft() {
			if math.Abs(normal.Dot(sec.plane.Normal())) <= 1e-6 {
				return nil, fmt.Errorf("第 %d 个截面垂直于首截面，无法确定前进方向", i+1)
			}
		} else {
			if normal.Cross(sec.plane.Normal()).Len() > 1e-7 {
				return nil, fmt.Errorf("直纹放样的截面需位于平行平面")
			}
			step := sec.plane.Origin.Sub(sections[i-1].plane.Origin).Dot(normal)
			if !isFinite(step) || math.Abs(step) < 1e-6 || step*direction < 0 {
				return nil, fmt.Errorf("第 %d 个截面与前一截面重合或顺序折返", i+1)
			}
			direction = step
		}
		if sec.closed && sec.plane.Normal().Dot(normal) < 0 {
			sections[i].segs = reverseExactLoop(sec.segs)
		}
	}
	// When all sections have the same number of edges, match corners exactly.
	// Otherwise use relative arc length, inserting every true corner in all rows.
	for i := range sections {
		sections[i].parameterize(sameCount)
	}
	// An angular seam of a full circle is arbitrary. Seed the matching order
	// at a section with real corners whenever one is available.
	anchor := slices.IndexFunc(sections, func(s surfaceSection) bool { return !s.circle })
	if anchor < 0 {
		anchor = 0
	}
	align := func(i, prev int) { sections[i].align(&sections[prev]); sections[i].parameterize(sameCount) }
	for i := anchor + 1; i < len(sections); i++ {
		align(i, i-1)
	}
	for i := anchor - 1; i >= 0; i-- {
		align(i, i+1)
	}
	var knots []float64
	for _, s := range sections {
		knots = append(knots, s.knots...)
	}
	slices.Sort(knots)
	for _, u := range knots {
		if n := len(shape.breaks); n > 0 && u-shape.breaks[n-1] < 1e-12 {
			continue
		}
		shape.breaks = append(shape.breaks, u)
	}
	if f.Kind == FeatSurfaceBlend && f.RationalPatch && len(sections) == 2 && !shape.approx {
		ts := patchBreaks(sections[0], sections[1])
		if !equalSweeps(sections[0], sections[1], ts) {
			shape.breaks = ts
			for i := range sections {
				sections[i].rational = ts
			}
		}
	}
	shape.closed = first.closed
	shape.sections = sections
	if f.controlledLoft() {
		if err := shape.applyLoftEnds(f); err != nil {
			return nil, err
		}
	} else if f.naturalLoft() {
		if err := shape.interpolate(); err != nil {
			return nil, err
		}
		if f.Kind == FeatBoundary && len(f.GuideSketchIDs) > 0 {
			if err := d.guideBoundary(shape, f.GuideSketchIDs); err != nil {
				return nil, err
			}
		}
		if f.Kind == FeatLoft || f.Kind == FeatBoundary {
			if err := shape.checkEndPlanes(); err != nil {
				return nil, err
			}
		}
	} else if f.Kind != FeatSurfaceBlend && !shape.approx && shape.requiresLinearPatches() {
		if err := shape.linearPatches(false); err != nil {
			return nil, err
		}
	}
	return shape, nil
}

// Each interval lies entirely on a single analytic edge in every section.
func (loft *surfaceLoft) samples() ([]float64, []int, error) {
	var samples []float64
	var strips []int
	for k := 1; k < len(loft.breaks); k++ {
		u, v := loft.breaks[k-1], loft.breaks[k]
		count := 1
		for j, s := range loft.sections {
			i := s.segment((u + v) / 2)
			sweep := math.Abs(s.segs[i].sweep) * (v - u) / (s.knots[i+1] - s.knots[i])
			count = max(count, int(math.Ceil(sweep*64/math.Pi-1e-10)))
			if s.segs[i].kind == 2 {
				count = max(count, 16)
			}
			if j > 0 {
				prev := loft.sections[j-1]
				a, b := s.point(v).Sub(s.point(u)), prev.point(v).Sub(prev.point(u))
				// Split a nonplanar ruled quad along both parametric directions.
				if a.Cross(b).Len() > 1e-8*a.Len()*b.Len() {
					count = max(count, min(32, int(math.Ceil(math.Sqrt(a.Sub(b).Len()/.16)))))
				}
			}
		}
		if len(samples)+count > maxSurfaceSamples {
			return nil, nil, fmt.Errorf("截面过于复杂，请减少曲线段或拆分曲面")
		}
		for j := range count {
			samples = append(samples, u+(v-u)*float64(j)/float64(count))
			strips = append(strips, k-1)
		}
	}
	if !loft.closed {
		samples = append(samples, 1)
	}
	return samples, strips, nil
}

func surfaceBlend(a, b Vec3, t float64) Vec3 { return a.Add(b.Sub(a).Scale(t)) }

func (loft *surfaceLoft) mesh(id string) (*Mesh, error) {
	if loft.interpolation != nil && !loft.interpolation.linear {
		if law := loft.interpolation.control; law != nil {
			return loft.meshWithLaw(id, *law)
		}
		return loft.interpolatedMesh(id)
	}
	return loft.meshWithLaw(id, blendLaw{degree: 1, legacy: "G0"})
}

func (loft *surfaceLoft) meshWithLaw(id string, law blendLaw) (*Mesh, error) {
	u, strips, err := loft.samples()
	if err != nil {
		return nil, err
	}
	cols := len(u)
	if cols < 2 || loft.closed && cols < 3 {
		return nil, fmt.Errorf("截面采样退化")
	}
	mesh := &Mesh{Faces: map[TopoID]FaceSurface{}}
	controlled := loft.interpolation != nil && loft.interpolation.control != nil
	base := loft.sections[0].plane
	var a []Vec3
	var old []Vec2
	for r, s := range loft.sections {
		b := make([]Vec3, cols)
		row := make([]Vec2, cols)
		for i, t := range u {
			b[i] = s.point(t)
			if !isFiniteVec3(b[i]) {
				return nil, fmt.Errorf("截面包含非有限点")
			}
			row[i] = base.ToLocal(b[i])
		}
		if r == 0 {
			mesh.Verts = append(mesh.Verts, b...)
			a, old = b, row
			continue
		}
		if err := validateRuledStrip(old, row, loft.closed); err != nil {
			return nil, fmt.Errorf("截面 %d 到 %d，%w", r, r+1, err)
		}
		prev := loft.sections[r-1]
		faces := make([]TopoID, len(strips))
		divisions := 1
		if law.degree > 1 {
			divisions = 32
		}
		for j, strip := range strips {
			k := (j + 1) % cols
			x, y := a[k].Sub(a[j]), b[k].Sub(b[j])
			if x.Cross(y).Len() > 1e-8*x.Len()*y.Len() {
				divisions = max(divisions, min(32, int(math.Ceil(x.Sub(y).Len()/.16))))
			}
			if prev.smooth && s.smooth {
				strip = 0
			}
			fid := TopoID(fmt.Sprintf("%s:skin:%d:%d", id, r-1, strip))
			if controlled {
				fid = makeFaceID(id, fmt.Sprintf("loft_out:%d:0", strip))
			}
			faces[j] = fid
			if _, exists := mesh.Faces[fid]; exists {
				continue
			}
			sf := FaceSurface{ID: fid, FeatureID: id, Kind: SurfaceGeneral, Origin: a[j]}
			// Ruled-strip plane or cylinder metadata would misrepresent
			// the intermediate rows of a cubic or quintic blend.
			if law.degree > 1 {
				mesh.Faces[fid] = sf
				continue
			}
			mid := (loft.breaks[strip] + loft.breaks[strip+1]) / 2
			p, q := prev.segs[prev.segment(mid)], s.segs[s.segment(mid)]
			if !prev.smooth && !s.smooth && p.kind == 0 && q.kind == 0 && x.Cross(y).Len() <= 1e-8*x.Len()*y.Len() {
				sf.Planar, sf.Kind = true, SurfacePlane
				sf.Normal = x.Cross(b[j].Sub(a[j])).Unit()
			} else if p.kind == 1 && q.kind == 1 && math.Abs(p.radius-q.radius) < 1e-7 {
				center := prev.plane.ToWorld(p.center)
				delta := s.plane.ToWorld(q.center).Sub(center)
				if delta.Cross(base.Normal()).Len() < 1e-7 {
					sf.Kind, sf.Radius, sf.Origin, sf.Normal = SurfaceCylinder, p.radius, center, base.Normal()
				}
			}
			mesh.Faces[fid] = sf
		}
		if len(mesh.Tris)+2*divisions*len(strips) > 120000 {
			return nil, fmt.Errorf("放样细分过多，请分段创建")
		}
		normal := base.Normal()
		axial := normal.Scale(b[0].Sub(a[0]).Dot(normal))
		for j := 1; j <= divisions; j++ {
			off := len(mesh.Verts) - cols
			t := float64(j) / float64(divisions)
			h, progress := law.parameters(t)
			var start, end float64
			if controlled {
				start, end = law.offsets(t)
			}
			for i := range u {
				p := surfaceBlend(a[i], b[i], h)
				if controlled {
					da, db := endDirections(a[i], b[i], normal, s.plane.Normal())
					p = p.Add(da.Scale(start)).Add(db.Scale(end))
				} else {
					p = p.Add(axial.Scale(progress - h))
				}
				mesh.Verts = append(mesh.Verts, p)
			}
			for i, fid := range faces {
				n, m := off+i, off+(i+1)%cols
				mesh.Tris = append(mesh.Tris, Tri{n, m, m + cols}, Tri{n, m + cols, n + cols})
				mesh.FaceIDs = append(mesh.FaceIDs, fid, fid)
			}
		}
		a, old = b, row
	}
	return mesh, nil
}
