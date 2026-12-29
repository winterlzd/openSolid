package cad

import (
	"context"
	"fmt"
	"math"
)

// EdgeRef names a model edge by its persistent TopoID and geometric endpoints.
type EdgeRef struct {
	Endpoint  string `json:"endpoint,omitempty"`
	CurveKind string `json:"curveKind,omitempty"`
	TopoID    TopoID `json:"topoId,omitempty"`
	A         Vec3   `json:"a"`
	B         Vec3   `json:"b"`
}

func (e EdgeRef) Mid() Vec3       { return e.A.Add(e.B).Scale(0.5) }
func (e EdgeRef) Dir() Vec3       { return e.B.Sub(e.A).Unit() }
func (e EdgeRef) Length() float64 { return e.A.Dist(e.B) }

// StructuralEdge is a mesh edge that a detail feature can round or chamfer.
type StructuralEdge struct {
	Ref    EdgeRef
	N1, N2 Vec3 // outward normals of the two adjacent faces
	O1, O2 Vec3 // opposite triangle vertices on face 1 and face 2 (used for exact dihedral orientation)
	Convex bool
	// Used to order the two setback distances deterministically.
	first, second TopoID
}

// StructuralEdges lists the mesh edges a chamfer or fillet can act on (both convex and concave).
func (m *Mesh) StructuralEdges(angleDeg float64) []StructuralEdge {
	edges := triangleEdges(m.Tris)
	normals := m.faceNormals()
	cosLimit := math.Cos(angleDeg * math.Pi / 180)
	// Filter in place before allocating the much larger detail records.
	sharp := edges[:0]
	for _, e := range edges {
		if e.second < 0 || normals[e.first].Dot(normals[e.second]) > cosLimit {
			continue
		}
		sharp = append(sharp, e)
	}
	if len(sharp) == 0 {
		return nil
	}
	out := make([]StructuralEdge, 0, len(sharp))
	for _, e := range sharp {
		// Detail selections use canonical vertex order, while setbacks
		// and convexity keep the first two incident triangles in mesh order.
		key := makeEdgeKey(e.a, e.b)
		a, b := m.Verts[key.a], m.Verts[key.b]
		n1, n2 := normals[e.first], normals[e.second]
		o1, o2 := m.oppositeVerts(key.a, key.b, e.first, e.second)
		convex := n1.Dot(o2.Sub(a)) < -1e-6 && n2.Dot(o1.Sub(a)) < -1e-6
		var first, second TopoID
		if len(m.FaceIDs) == len(m.Tris) {
			first, second = m.FaceIDs[e.first], m.FaceIDs[e.second]
		}
		out = append(out, StructuralEdge{
			first: first, second: second,
			Ref: EdgeRef{A: a, B: b},
			N1:  n1, N2: n2,
			O1: o1, O2: o2,
			Convex: convex,
		})
	}
	return out
}

func (m *Mesh) oppositeVerts(a, b, first, second int) (o1, o2 Vec3) {
	for i := range 3 {
		if v := m.Tris[first][i]; v != a && v != b {
			o1 = m.Verts[v]
		}
		if v := m.Tris[second][i]; v != a && v != b {
			o2 = m.Verts[v]
		}
	}
	return
}

// PrismMesh sweeps a cross-section along dir for length.
func PrismMesh(section []Vec3, dir Vec3, length float64) *Mesh {
	return prismMeshTagged(section, dir, length, "", "", nil, nil)
}

func prismMeshTagged(section []Vec3, dir Vec3, length float64, capBotID, capTopID TopoID, sideIDs []TopoID, faces map[TopoID]FaceSurface) *Mesh {
	if len(section) < 3 || length <= 0 {
		return &Mesh{}
	}
	d := dir.Unit()
	m := &Mesh{}
	tagged := len(faces) > 0 && len(sideIDs) == len(section)
	if tagged {
		m.Faces = faces
	}
	base := len(m.Verts)
	for _, p := range section {
		m.Verts = append(m.Verts, p)
	}
	top := len(m.Verts)
	for _, p := range section {
		m.Verts = append(m.Verts, p.Add(d.Scale(length)))
	}
	// Triangulate cap robustly (handles concave fillet sector wedges too!).
	pl := PlaneFromNormal(section[0], d)
	sec2 := make([]Vec2, len(section))
	for i, p := range section {
		sec2[i] = pl.ToLocal(p)
	}
	flipped := false
	if SignedArea(sec2) < 0 {
		flipped = true
		sec2 = reverse(sec2)
	}
	caps := earClip(sec2)
	for _, t := range caps {
		a, b, c := t[0], t[1], t[2]
		if flipped {
			a, b, c = len(section)-1-a, len(section)-1-b, len(section)-1-c
		}
		m.Tris = append(m.Tris,
			Tri{base + a, base + c, base + b},
			Tri{top + a, top + b, top + c},
		)
		if tagged {
			m.FaceIDs = append(m.FaceIDs, capBotID, capTopID)
		}
	}
	for i := range section {
		j := (i + 1) % len(section)
		bi, bj := base+i, base+j
		m.Tris = append(m.Tris,
			Tri{bi, bj, top + j},
			Tri{bi, top + j, top + i},
		)
		if tagged {
			m.FaceIDs = append(m.FaceIDs, sideIDs[i], sideIDs[i])
		}
	}
	m.Orient()
	return m
}

// edgeFaceTangents returns unit tangents lying ON face 1 (s1) and face 2 (s2)
// pointing away from the shared edge.
func edgeFaceTangents(e StructuralEdge) (s1, s2 Vec3) {
	dir := e.Ref.Dir()
	hasOpp := e.O1 != e.O2
	s1 = e.N1.Cross(dir).Unit()
	if (hasOpp || e.O1 != (Vec3{})) && s1.Dot(e.O1.Sub(e.Ref.A)) < 0 {
		s1 = s1.Scale(-1)
	}
	s2 = e.N2.Cross(dir).Unit()
	if (hasOpp || e.O2 != (Vec3{})) && s2.Dot(e.O2.Sub(e.Ref.A)) < 0 {
		s2 = s2.Scale(-1)
	}
	return s1, s2
}

// ChamferCutter builds the triangular wedge mesh for symmetric or asymmetric chamfer
// at ANY dihedral angle (acute, 90°, or obtuse), for both convex and concave edges.
func ChamferCutter(e StructuralEdge, d float64) *Mesh {
	return ChamferCutterAsym(e, d, d)
}

// ChamferCutterAsym builds an asymmetric chamfer wedge with distances d1 on face 1 and d2 on face 2.
func ChamferCutterAsym(e StructuralEdge, d1, d2 float64) *Mesh {
	if d1 <= 0 || d2 <= 0 {
		return &Mesh{}
	}
	dir := e.Ref.Dir()
	p := e.Ref.A
	s1, s2 := edgeFaceTangents(e)
	if s1.Len() < 0.5 || s2.Len() < 0.5 {
		return &Mesh{}
	}
	margin := 0.05 * e.Ref.Length()
	start := p.Sub(dir.Scale(margin))
	// Slight outward overhang along normals prevents coplanar boolean grazing.
	over := V3(0, 0, 0)
	if e.Convex {
		over = e.N1.Add(e.N2).Scale(0.01 * math.Min(d1, d2))
	} else {
		over = e.N1.Add(e.N2).Scale(-0.01 * math.Min(d1, d2))
	}
	section := []Vec3{
		start.Add(over),
		start.Add(s1.Scale(d1)),
		start.Add(s2.Scale(d2)),
	}
	totalLen := e.Ref.Length() + 2*margin
	d := dir.Unit()
	normal := section[2].Sub(section[1]).Cross(d).Unit()
	if normal.Dot(e.N1.Add(e.N2)) < 0 {
		normal = normal.Scale(-1)
	}
	bevelID := TopoID("chamfer:bevel")
	s1ID := TopoID("chamfer:s1")
	s2ID := TopoID("chamfer:s2")
	capBotID := TopoID("chamfer:cap_bot")
	capTopID := TopoID("chamfer:cap_top")
	faces := map[TopoID]FaceSurface{
		bevelID:  {ID: bevelID, Kind: SurfacePlane, Origin: section[1].Add(section[2]).Scale(0.5), Normal: normal, Planar: true},
		s1ID:     {ID: s1ID, Kind: SurfacePlane, Origin: section[1], Normal: e.N1, Planar: true},
		s2ID:     {ID: s2ID, Kind: SurfacePlane, Origin: section[2], Normal: e.N2, Planar: true},
		capBotID: {ID: capBotID, Kind: SurfacePlane, Origin: start, Normal: d.Scale(-1), Planar: true},
		capTopID: {ID: capTopID, Kind: SurfacePlane, Origin: start.Add(d.Scale(totalLen)), Normal: d, Planar: true},
	}
	return prismMeshTagged(section, dir, totalLen, capBotID, capTopID, []TopoID{s1ID, bevelID, s2ID}, faces)
}

// FilletCutter builds the exact circular-arc sector wedge mesh for a rolling-ball
// fillet of radius r at ANY dihedral angle, supporting both convex (subtract) and
// concave (union) edges without a secondary box-cylinder boolean.
func FilletCutter(e StructuralEdge, r float64) *Mesh {
	if r <= 0 {
		return &Mesh{}
	}
	dir := e.Ref.Dir()
	p := e.Ref.A
	s1, s2 := edgeFaceTangents(e)
	if s1.Len() < 0.5 || s2.Len() < 0.5 {
		return &Mesh{}
	}

	cosTheta := math.Max(-0.999, math.Min(0.999, s1.Dot(s2)))
	sinHalf := math.Sqrt(math.Max(1e-6, (1-cosTheta)/2))
	cosHalf := math.Sqrt(math.Max(1e-6, (1+cosTheta)/2))
	cotHalf := cosHalf / sinHalf
	tangentLen := r * cotHalf

	margin := 0.05 * e.Ref.Length()
	start := p.Sub(dir.Scale(margin))

	t1 := start.Add(s1.Scale(tangentLen))
	t2 := start.Add(s2.Scale(tangentLen))

	// Rolling cylinder center lies at distance r from both faces along inward normals (convex)
	// or outward normals (concave).
	var center Vec3
	if e.Convex {
		center = t1.Sub(e.N1.Scale(r))
	} else {
		center = t1.Add(e.N1.Scale(r))
	}

	// Sample circular arc from t1 to t2 around center in the plane perpendicular to dir.
	u1 := t1.Sub(center).Unit()
	u2 := t2.Sub(center).Unit()
	arcAng := math.Acos(math.Max(-1, math.Min(1, u1.Dot(u2))))
	steps := int(math.Ceil(arcAng/(math.Pi/48) - 1e-7))
	if steps < 12 {
		steps = 12
	}
	arcAxis := u1.Cross(u2).Unit()
	if arcAxis.Len() < 0.5 {
		return &Mesh{}
	}

	over := V3(0, 0, 0)
	if e.Convex {
		over = e.N1.Add(e.N2).Scale(0.01 * r)
	} else {
		over = e.N1.Add(e.N2).Scale(-0.01 * r)
	}

	section := make([]Vec3, 0, steps+2)
	section = append(section, start.Add(over))
	section = append(section, t1)
	for i := 1; i < steps; i++ {
		ang := arcAng * float64(i) / float64(steps)
		pt := center.Add(rotateVec(u1, arcAxis, ang).Scale(r))
		section = append(section, pt)
	}
	section = append(section, t2)

	// Tag all circular-arc strips with ONE smooth SurfaceCylinder FaceID so the fillet
	// shades smoothly with zero facet stripes in both 3D viewport and 2D drawings.
	totalLen := e.Ref.Length() + 2*margin
	d := dir.Unit()
	arcID := TopoID("fillet:arc")
	s1ID := TopoID("fillet:s1")
	s2ID := TopoID("fillet:s2")
	capBotID := TopoID("fillet:cap_bot")
	capTopID := TopoID("fillet:cap_top")
	sideIDs := make([]TopoID, len(section))
	sideIDs[0] = s1ID
	for i := 1; i <= steps; i++ {
		sideIDs[i] = arcID
	}
	sideIDs[len(section)-1] = s2ID

	faces := map[TopoID]FaceSurface{
		arcID: {
			ID:     arcID,
			Kind:   SurfaceCylinder,
			Origin: center.Add(d.Scale(totalLen * 0.5)),
			Normal: d,
			Radius: r,
			Planar: false,
		},
		s1ID:     {ID: s1ID, Kind: SurfacePlane, Origin: t1, Normal: e.N1, Planar: true},
		s2ID:     {ID: s2ID, Kind: SurfacePlane, Origin: t2, Normal: e.N2, Planar: true},
		capBotID: {ID: capBotID, Kind: SurfacePlane, Origin: start, Normal: d.Scale(-1), Planar: true},
		capTopID: {ID: capTopID, Kind: SurfacePlane, Origin: start.Add(d.Scale(totalLen)), Normal: d, Planar: true},
	}
	return prismMeshTagged(section, dir, totalLen, capBotID, capTopID, sideIDs, faces)
}

// applyCurvedChainDetail sweeps a chamfer or rolling-ball fillet smoothly along a
// curved EdgeGroup (circle/arc/polyline) and applies it to body.
func applyCurvedChainDetail(body *Mesh, eg EdgeGroup, isFillet bool, d1, d2 float64, featureID string) (*Mesh, *Mesh, error) {
	return applyCurvedChainDetailContext(context.Background(), body, eg, isFillet, d1, d2, featureID)
}

func applyCurvedChainDetailContext(ctx context.Context, body *Mesh, eg EdgeGroup, isFillet bool, d1, d2 float64, featureID string) (*Mesh, *Mesh, error) {
	if len(eg.Points) < 2 {
		return body, nil, fmt.Errorf("曲线边线点数不足")
	}
	allEdges := body.StructuralEdges(15)
	if len(allEdges) == 0 {
		return body, nil, fmt.Errorf("实体没有可倒角/圆角的边线")
	}

	// Build local structural segments matching points in eg.Points.
	closed := eg.CurveKind == "circle" || eg.Start.Dist(eg.End) < 1e-4
	pts := eg.Points
	if closed && len(pts) > 2 && pts[0].Dist(pts[len(pts)-1]) < 1e-4 {
		pts = pts[:len(pts)-1]
	}
	n := len(pts)
	if n < 2 {
		return body, nil, fmt.Errorf("边线过短")
	}

	// Match each segment (pts[i] -> pts[(i+1)%n]) to a mesh StructuralEdge for face normals & convexity.
	segCount := n - 1
	if closed {
		segCount = n
	}
	const filletSteps = 12
	var rings [][]Vec3
	convexCount := 0
	concaveCount := 0
	var prevS1, prevS2 Vec3
	hasPrev := false
	var lastSE StructuralEdge
	var lastS1, lastS2 Vec3
	hasLast := false

	buildRing := func(pt Vec3, se StructuralEdge, s1, s2 Vec3) []Vec3 {
		over := V3(0, 0, 0)
		if se.Convex {
			over = se.N1.Add(se.N2).Scale(0.01 * math.Min(d1, d2))
		} else {
			over = se.N1.Add(se.N2).Scale(-0.01 * math.Min(d1, d2))
		}
		if !isFillet {
			return []Vec3{pt.Add(over), pt.Add(s1.Scale(d1)), pt.Add(s2.Scale(d2))}
		}
		cosT := math.Max(-0.999, math.Min(0.999, s1.Dot(s2)))
		sinH := math.Sqrt(math.Max(1e-6, (1-cosT)/2))
		cosH := math.Sqrt(math.Max(1e-6, (1+cosT)/2))
		tLen := d1 * (cosH / sinH)
		t1 := pt.Add(s1.Scale(tLen))
		t2 := pt.Add(s2.Scale(tLen))
		var center Vec3
		if se.Convex {
			center = t1.Sub(se.N1.Scale(d1))
		} else {
			center = t1.Add(se.N1.Scale(d1))
		}
		u1 := t1.Sub(center).Unit()
		u2 := t2.Sub(center).Unit()
		arcAng := math.Acos(math.Max(-1, math.Min(1, u1.Dot(u2))))
		arcAx := u1.Cross(u2).Unit()
		ring := make([]Vec3, 0, filletSteps+2)
		ring = append(ring, pt.Add(over))
		for k := 0; k <= filletSteps; k++ {
			if arcAx.Len() < 0.5 {
				ring = append(ring, t1)
			} else {
				ring = append(ring, center.Add(rotateVec(u1, arcAx, arcAng*float64(k)/float64(filletSteps)).Scale(d1)))
			}
		}
		return ring
	}

	for i := 0; i < segCount; i++ {
		a, b := pts[i], pts[(i+1)%n]
		se, ok := matchAnyEdge(allEdges, EdgeRef{A: a, B: b}, math.Max(0.2, a.Dist(b)*0.2))
		if !ok {
			continue
		}
		if se.Convex {
			convexCount++
		} else {
			concaveCount++
		}
		s1, s2 := edgeFaceTangents(se)
		// Keep (s1, s2) consistently oriented along the chain so lofted quads never twist.
		if hasPrev && (s1.Dot(prevS1)+s2.Dot(prevS2) < s1.Dot(prevS2)+s2.Dot(prevS1)) {
			s1, s2 = s2, s1
			se.N1, se.N2 = se.N2, se.N1
		}
		prevS1, prevS2, hasPrev = s1, s2, true
		lastSE, lastS1, lastS2, hasLast = se, s1, s2, true
		rings = append(rings, buildRing(a, se, s1, s2))
	}
	// For open chains (arcs/polylines), include the final endpoint ring so the fillet spans the full arc.
	if !closed && hasLast {
		rings = append(rings, buildRing(pts[n-1], lastSE, lastS1, lastS2))
	}
	if len(rings) < 2 {
		return body, nil, fmt.Errorf("无法沿曲线边线构造截面")
	}

	// Loft consecutive rings into a closed tube (or open-capped tube) with explicit B-Rep
	// FaceSurface metadata so smooth curved fillet faces NEVER get shattered by EnsureTopology.
	surfKind := SurfaceCone
	surfRole := "chamfer:" + string(eg.ID)
	if isFillet {
		surfKind = SurfaceTorus
		surfRole = "fillet:" + string(eg.ID)
	}
	smoothID := makeFaceID(featureID, surfRole)
	side1ID := makeFaceID(featureID, surfRole+":s1")
	side2ID := makeFaceID(featureID, surfRole+":s2")
	cap0ID := makeFaceID(featureID, surfRole+":cap0")
	cap1ID := makeFaceID(featureID, surfRole+":cap1")
	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			smoothID: {
				ID:        smoothID,
				FeatureID: featureID,
				Kind:      surfKind,
				Origin:    eg.Center,
				Normal:    eg.Normal,
				Radius:    d1,
				Planar:    false,
			},
			side1ID: {ID: side1ID, FeatureID: featureID, Kind: SurfacePlane, Planar: true},
			side2ID: {ID: side2ID, FeatureID: featureID, Kind: SurfacePlane, Planar: true},
			cap0ID:  {ID: cap0ID, FeatureID: featureID, Kind: SurfacePlane, Planar: true},
			cap1ID:  {ID: cap1ID, FeatureID: featureID, Kind: SurfacePlane, Planar: true},
		},
	}
	ringLen := len(rings[0])
	loopMax := len(rings) - 1
	if closed {
		loopMax = len(rings)
	}
	for i := 0; i < loopMax; i++ {
		r0 := rings[i]
		r1 := rings[(i+1)%len(rings)]
		if len(r0) != ringLen || len(r1) != ringLen {
			continue
		}
		for k := 0; k < ringLen; k++ {
			kj := (k + 1) % ringLen
			fid := smoothID
			if k == 0 {
				fid = side1ID
			} else if k == ringLen-1 {
				fid = side2ID
			}
			base := len(m.Verts)
			m.Verts = append(m.Verts, r0[k], r0[kj], r1[kj], r1[k])
			m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}
	if !closed {
		capRing := func(ring []Vec3, normal Vec3, capID TopoID, rev bool) {
			pl := PlaneFromNormal(ring[0], normal)
			r2 := make([]Vec2, len(ring))
			for i, p := range ring {
				r2[i] = pl.ToLocal(p)
			}
			flipped := false
			if SignedArea(r2) < 0 {
				flipped = true
				r2 = reverse(r2)
			}
			for _, t := range earClip(r2) {
				i0, i1, i2 := t[0], t[1], t[2]
				if flipped {
					i0, i1, i2 = len(ring)-1-i0, len(ring)-1-i1, len(ring)-1-i2
				}
				b := len(m.Verts)
				if rev {
					m.Verts = append(m.Verts, ring[i0], ring[i2], ring[i1])
				} else {
					m.Verts = append(m.Verts, ring[i0], ring[i1], ring[i2])
				}
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, capID)
			}
		}
		startNorm := pts[1].Sub(pts[0]).Unit()
		endNorm := pts[n-1].Sub(pts[n-2]).Unit()
		capRing(rings[0], startNorm, cap0ID, true)
		capRing(rings[len(rings)-1], endNorm, cap1ID, false)
	}
	tool := m.Weld(1e-6)
	tool.Orient()
	if tool.Volume() < 1e-9 {
		return body, nil, fmt.Errorf("曲线边线圆角/倒角几何退化")
	}
	isConvex := convexCount >= concaveCount
	var updated *Mesh
	if isConvex {
		updated, _ = refineBooleanContext(ctx, body, tool, boolSubtract)
	} else {
		updated, _ = refineBooleanContext(ctx, body, tool, boolUnion)
	}
	return updated, tool, ctx.Err()
}

// MatchEdge finds any structural edge (convex OR concave) matching ref by TopoID or proximity.
func MatchEdge(edges []StructuralEdge, ref EdgeRef, tol float64) (StructuralEdge, bool) {
	return matchAnyEdge(edges, ref, tol)
}

func matchAnyEdge(edges []StructuralEdge, ref EdgeRef, tol float64) (StructuralEdge, bool) {
	dir := ref.Dir()
	mid := ref.Mid()
	length := ref.Length()
	var best StructuralEdge
	bestScore := math.Inf(1)
	found := false
	for _, e := range edges {
		if ref.TopoID != "" {
			if e.Ref.TopoID == ref.TopoID {
				if found {
					return StructuralEdge{}, false
				}
				best, found = e, true
			}
			continue
		}
		if math.Abs(e.Ref.Dir().Dot(dir)) < 0.96 {
			continue
		}
		if math.Abs(e.Ref.Length()-length) > math.Max(tol, 0.05*length) {
			continue
		}
		d := e.Ref.Mid().Dist(mid)
		if d > tol {
			continue
		}
		if d < bestScore {
			best, bestScore, found = e, d, true
		}
	}
	return best, found
}

// RotateMesh returns a copy rotated by rad about an axis through the origin.
func RotateMesh(m *Mesh, axis Vec3, rad float64) *Mesh {
	return RotateMeshAround(m, Vec3{}, axis, rad)
}

// RotateMeshAround rotates m by rad radians around an axis through origin.
func RotateMeshAround(m *Mesh, origin, axis Vec3, rad float64) *Mesh {
	a := axis.Unit()
	c, s := math.Cos(rad), math.Sin(rad)
	rotDir := func(v Vec3) Vec3 {
		return v.Scale(c).Add(a.Cross(v).Scale(s)).Add(a.Scale(a.Dot(v)).Scale(1 - c))
	}
	rotPt := func(p Vec3) Vec3 {
		return origin.Add(rotDir(p.Sub(origin)))
	}
	o := &Mesh{
		Verts:   make([]Vec3, len(m.Verts)),
		Tris:    make([]Tri, len(m.Tris)),
		FaceIDs: append([]TopoID{}, m.FaceIDs...),
	}
	for i, v := range m.Verts {
		o.Verts[i] = rotPt(v)
	}
	copy(o.Tris, m.Tris)
	if len(m.Faces) > 0 {
		o.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, sf := range m.Faces {
			sf.Origin = rotPt(sf.Origin)
			sf.Normal = rotDir(sf.Normal).Unit()
			o.Faces[k] = sf
		}
	}
	return o
}
