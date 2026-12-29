package cad

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// TopoID is a persistent topological identifier encoding creation lineage
// (e.g. "f1:cap_top", "f1:side:e2", "f1:cap_top#f3") so faces and edges track
// across parametric rebuilds instead of relying solely on coordinates.
type TopoID string

// SurfaceKind describes the exact analytic geometry behind a B-Rep face.
type SurfaceKind string

const (
	SurfacePlane    SurfaceKind = "plane"
	SurfaceCylinder SurfaceKind = "cylinder"
	SurfaceCone     SurfaceKind = "cone"
	SurfaceSphere   SurfaceKind = "sphere"
	SurfaceTorus    SurfaceKind = "torus"
	SurfaceGeneral  SurfaceKind = "general"
)

// FaceSurface carries analytic surface metadata and feature lineage for a FaceID.
type FaceSurface struct {
	Color string `json:"color,omitempty"`
	// Source markers on the generated mesh, retained through face splits.
	// A sampled spline is never proven circular by a chord fit alone.
	profileSource string
	supportNet    string // immutable ONS1/ONS2 world-space spline data, independent of trims
	nativeChart   bool   // require a full parameter lift on the OCCT tessellation
	replaces      TopoID
	// Only for a generated boss meeting its own support. The individual
	// walls keep their exact IDs for picks, mates, and later machining.
	footprint *supportBoundary

	splineWall  bool
	profileCap  bool
	ParentID    TopoID      `json:"parentTopoId,omitempty"`
	SplitBy     string      `json:"splitBy,omitempty"`
	ID          TopoID      `json:"id"`
	FeatureID   string      `json:"featureId"`
	Kind        SurfaceKind `json:"kind"`
	Origin      Vec3        `json:"origin"`
	Normal      Vec3        `json:"normal"` // Plane normal, or Cylinder/Cone axis direction
	Radius      float64     `json:"radius,omitempty"`
	HalfAngle   float64     `json:"halfAngle,omitempty"`   // R(z) = Radius - z*tan(HalfAngle) along Normal
	MajorRadius float64     `json:"majorRadius,omitempty"` // torus path radius, Radius is the tube radius
	Planar      bool        `json:"planar"`
}

// FaceGroup describes a contiguous range of triangles belonging to one logical B-Rep face.
type FaceGroup struct {
	Color        string      `json:"color,omitempty"`
	kernelMate   TopoID      // other patch on a certified periodic surface
	kernelID     TopoID      // ephemeral face occurrence in this exact checkpoint only
	PlanarRegion TopoID      `json:"planarRegion,omitempty"`
	Disconnected bool        `json:"disconnected,omitempty"`
	ParentID     TopoID      `json:"parentTopoId,omitempty"`
	SplitBy      string      `json:"splitBy,omitempty"`
	ID           TopoID      `json:"id"`
	FeatureID    string      `json:"featureId"`
	SurfaceKind  SurfaceKind `json:"surfaceKind"`
	Normal       Vec3        `json:"normal"`
	Origin       Vec3        `json:"origin"`
	Radius       float64     `json:"radius,omitempty"`
	HalfAngle    float64     `json:"halfAngle,omitempty"`
	MajorRadius  float64     `json:"majorRadius,omitempty"`
	BRepArea     float64     `json:"brepArea,omitempty"`
	Area         float64     `json:"area"`
	TriStart     int         `json:"triStart"`
	TriCount     int         `json:"triCount"`
	Planar       bool        `json:"planar"`
}

// EdgeGroup describes a logical CAD edge (straight segment, circular arc, full circle,
// or smooth spline chain) extracted from B-Rep face boundaries.
type EdgeGroup struct {
	// A split cylinder is never a usable face reference. For a unique
	// generator or rim arc on an intact plane, the branch and both end
	// supports are hashed into ID. This proof is rebuilt, never decoded.
	branchWall   TopoID
	planarBranch bool
	rimEnds      *[2]Vec3
	CylinderRoot bool      `json:"cylinderRoot,omitempty"`
	Ambiguous    bool      `json:"ambiguous,omitempty"`
	ID           TopoID    `json:"id"`
	FeatureID    string    `json:"featureId"`
	CurveKind    string    `json:"curveKind"` // "line", "circle", "arc", "polyline"
	Points       []Vec3    `json:"points"`
	Start        Vec3      `json:"start"`
	End          Vec3      `json:"end"`
	Center       Vec3      `json:"center,omitempty"`
	Normal       Vec3      `json:"normal,omitempty"`
	Radius       float64   `json:"radius,omitempty"`
	Length       float64   `json:"length"`
	Convex       bool      `json:"convex"`
	FaceIDs      [2]TopoID `json:"faceIds"`
	ChainID      string    `json:"chainId,omitempty"`
}

// Tessellation is the render-ready, provenance-tagged output for one solid Body.
type Tessellation struct {
	EdgeHealth EdgeHealth  `json:"-"`
	BodyID     string      `json:"bodyId"`
	Positions  []float64   `json:"positions"` // 9 floats per tri
	Normals    []float64   `json:"normals"`   // 9 floats per tri (crease-aware smooth normals)
	Edges      []float64   `json:"edges"`     // 6 floats per display line segment
	FaceGroups []FaceGroup `json:"faceGroups"`
	EdgeGroups []EdgeGroup `json:"edgeGroups"`
	Volume     float64     `json:"volume"`
	Area       float64     `json:"area"`
	Triangles  int         `json:"triangles"`
	Center     Vec3        `json:"center"`
}

// makeFaceID builds a deterministic topological face identifier.
func makeFaceID(featureID, role string) TopoID {
	if featureID == "" {
		return TopoID(role)
	}
	return TopoID(featureID + ":" + role)
}

// splitFaceID derives a deterministic child FaceID when a boolean splits a face.
func splitFaceID(parent TopoID, toolFeature string) TopoID {
	if parent == "" {
		return TopoID(toolFeature)
	}
	if toolFeature == "" {
		return parent
	}
	return TopoID(fmt.Sprintf("%s#%s", parent, toolFeature))
}

// makeEdgeID builds a deterministic topological edge identifier from its two bounding faces.
func makeEdgeID(f1, f2 TopoID, idx int) TopoID {
	a, b := string(f1), string(f2)
	if a > b {
		a, b = b, a
	}
	return TopoID(fmt.Sprintf("edge:%s|%s#%d", a, b, idx))
}

// EnsureTopology populates FaceIDs and Faces metadata when a mesh was constructed
// without explicit B-Rep provenance (e.g. legacy meshes or primitives), clustering
// coplanar adjacent triangles into logical planar faces and smooth curved faces.
func (m *Mesh) EnsureTopology(featureID string) {
	if m == nil || len(m.Tris) == 0 {
		return
	}
	if len(m.FaceIDs) == len(m.Tris) && len(m.Faces) > 0 {
		return
	}
	m.FaceIDs = make([]TopoID, len(m.Tris))
	if m.Faces == nil {
		m.Faces = make(map[TopoID]FaceSurface)
	}

	normals := m.faceNormals()
	diag := m.diagonal()
	if diag < 1e-6 {
		diag = 1
	}
	distTol := 1e-3 * diag
	cosCoplanar := math.Cos(1.5 * math.Pi / 180)
	cosCrease := math.Cos(28.0 * math.Pi / 180)

	// Build triangle adjacency across shared mesh edges.
	type edgeKey struct{ a, b int }
	edgeTris := make(map[edgeKey][]int, len(m.Tris)*2)
	for ti, t := range m.Tris {
		for k := 0; k < 3; k++ {
			a, b := t[k], t[(k+1)%3]
			if a > b {
				a, b = b, a
			}
			edgeTris[edgeKey{a, b}] = append(edgeTris[edgeKey{a, b}], ti)
		}
	}

	// Step 1: Partition into strictly coplanar patches (dot > cosCoplanar && within distTol).
	patchOf := make([]int, len(m.Tris))
	for i := range patchOf {
		patchOf[i] = -1
	}
	var patches [][]int
	var patchNorm []Vec3
	for seed := 0; seed < len(m.Tris); seed++ {
		if patchOf[seed] >= 0 {
			continue
		}
		pid := len(patches)
		n0 := normals[seed]
		w0 := n0.Dot(m.Verts[m.Tris[seed][0]])
		q := []int{seed}
		patchOf[seed] = pid
		for head := 0; head < len(q); head++ {
			cur := q[head]
			t := m.Tris[cur]
			for k := 0; k < 3; k++ {
				a, b := t[k], t[(k+1)%3]
				if a > b {
					a, b = b, a
				}
				for _, nb := range edgeTris[edgeKey{a, b}] {
					if patchOf[nb] >= 0 {
						continue
					}
					nnb := normals[nb]
					if n0.Dot(nnb) > cosCoplanar && math.Abs(nnb.Dot(m.Verts[m.Tris[nb][0]])-w0) <= distTol {
						patchOf[nb] = pid
						q = append(q, nb)
					}
				}
			}
		}
		patches = append(patches, q)
		patchNorm = append(patchNorm, n0)
	}

	// Step 2: Classify each coplanar patch as curved-strip if it borders >= 2 distinct smooth
	// non-coplanar neighboring patches (e.g. a cylinder/fillet/torus quad strip curves on both
	// sides, whereas a flat planar wall meeting a tangent fillet curves on at most 1 side).
	isCurvedPatch := make([]bool, len(patches))
	for pid, tris := range patches {
		np := patchNorm[pid]
		var smoothNorms []Vec3
		for _, ti := range tris {
			t := m.Tris[ti]
			for k := 0; k < 3; k++ {
				a, b := t[k], t[(k+1)%3]
				if a > b {
					a, b = b, a
				}
				for _, nb := range edgeTris[edgeKey{a, b}] {
					npid := patchOf[nb]
					if npid == pid {
						continue
					}
					nnb := patchNorm[npid]
					dot := np.Dot(nnb)
					if dot >= cosCrease && dot < cosCoplanar {
						distinct := true
						for _, prev := range smoothNorms {
							if prev.Dot(nnb) > cosCoplanar {
								distinct = false
								break
							}
						}
						if distinct {
							smoothNorms = append(smoothNorms, nnb)
						}
					}
				}
			}
		}
		if len(smoothNorms) >= 2 {
			isCurvedPatch[pid] = true
		}
	}
	isCurvedTri := make([]bool, len(m.Tris))
	for pid, tris := range patches {
		if isCurvedPatch[pid] {
			for _, ti := range tris {
				isCurvedTri[ti] = true
			}
		}
	}

	visited := make([]bool, len(m.Tris))
	groupIdx := 0
	for seed := 0; seed < len(m.Tris); seed++ {
		if visited[seed] {
			continue
		}
		n0 := normals[seed]
		p0 := m.Verts[m.Tris[seed][0]]
		w0 := n0.Dot(p0)
		seedCurved := isCurvedTri[seed]

		// Flood fill across shared edges: planar seeds only merge coplanar planar triangles;
		// curved seeds merge smoothly across curved triangles up to cosCrease.
		queue := []int{seed}
		visited[seed] = true
		var members []int
		allCoplanar := !seedCurved

		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			members = append(members, cur)
			t := m.Tris[cur]
			ncur := normals[cur]
			for k := 0; k < 3; k++ {
				a, b := t[k], t[(k+1)%3]
				if a > b {
					a, b = b, a
				}
				for _, nb := range edgeTris[edgeKey{a, b}] {
					if visited[nb] {
						continue
					}
					if isCurvedTri[nb] != seedCurved {
						continue
					}
					nnb := normals[nb]
					dot := ncur.Dot(nnb)
					if dot < cosCrease {
						continue
					}
					nbCoplanar := n0.Dot(nnb) > cosCoplanar && math.Abs(nnb.Dot(m.Verts[m.Tris[nb][0]])-w0) <= distTol
					if !seedCurved && !nbCoplanar {
						continue
					}
					if !nbCoplanar {
						allCoplanar = false
					}
					visited[nb] = true
					queue = append(queue, nb)
				}
			}
		}

		groupIdx++
		fid := makeFaceID(featureID, fmt.Sprintf("f%d", groupIdx))
		var areaSum float64
		var centerSum, normSum Vec3
		for _, ti := range members {
			m.FaceIDs[ti] = fid
			t := m.Tris[ti]
			p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
			cr := q.Sub(p).Cross(r.Sub(p))
			a := cr.Len() * 0.5
			areaSum += a
			centerSum = centerSum.Add(p.Add(q).Add(r).Scale(a / 3.0))
			normSum = normSum.Add(cr)
		}
		origin := p0
		if areaSum > 1e-12 {
			origin = centerSum.Scale(1.0 / areaSum)
		}
		avgN := normSum.Unit()
		if avgN.Len() < 0.5 {
			avgN = n0
		}
		kind := SurfaceGeneral
		if allCoplanar {
			kind = SurfacePlane
		}
		m.Faces[fid] = FaceSurface{
			ID:        fid,
			FeatureID: featureID,
			Kind:      kind,
			Origin:    origin,
			Normal:    avgN,
			Planar:    allCoplanar,
		}
	}
}

// retagMeshFeature namespaces all FaceIDs on m under featureID + optional subPrefix
// so repeated tools (e.g. multiple fillets in one feature) keep unique, feature-attributed FaceIDs.
func retagMeshFeature(m *Mesh, featureID, subPrefix string) {
	if m == nil || len(m.FaceIDs) == 0 || featureID == "" {
		return
	}
	remap := make(map[TopoID]TopoID, len(m.Faces))
	newFaces := make(map[TopoID]FaceSurface, len(m.Faces))
	for oldID, sf := range m.Faces {
		role := string(oldID)
		if subPrefix != "" {
			role = subPrefix + ":" + role
		}
		newID := makeFaceID(featureID, role)
		remap[oldID] = newID
		sf.ID = newID
		sf.FeatureID = featureID
		sf.ParentID, sf.SplitBy, sf.replaces = "", "", ""
		newFaces[newID] = sf
	}
	for i, oldID := range m.FaceIDs {
		if newID, ok := remap[oldID]; ok {
			m.FaceIDs[i] = newID
		} else {
			role := string(oldID)
			if subPrefix != "" {
				role = subPrefix + ":" + role
			}
			m.FaceIDs[i] = makeFaceID(featureID, role)
		}
	}
	m.Faces = newFaces
}

// StampFeature assigns deterministic FaceIDs to an un-tagged mesh produced by featureID.
func (m *Mesh) StampFeature(featureID string) {
	if m == nil || len(m.Tris) == 0 {
		return
	}
	if len(m.FaceIDs) != len(m.Tris) {
		m.EnsureTopology(featureID)
		return
	}
	if m.Faces == nil {
		m.Faces = make(map[TopoID]FaceSurface)
	}
	for id, sf := range m.Faces {
		if sf.FeatureID == "" {
			sf.FeatureID = featureID
			m.Faces[id] = sf
		}
	}
}

// BuildTessellation sorts triangles into contiguous FaceGroup spans, computes
// crease-aware smooth vertex normals, and extracts logical EdgeGroups (merging
// smooth chains into curves and collinear segments into edges).
func (m *Mesh) BuildTessellation(bodyID string) *Tessellation {
	out := &Tessellation{BodyID: bodyID}
	if m == nil || len(m.Tris) == 0 {
		return out
	}
	m.EnsureTopology(bodyID)

	out.Volume = m.Volume()
	out.Area = m.Area()
	out.Triangles = len(m.Tris)
	out.Center = m.CenterOfMass()

	// Group triangle indices by FaceID in deterministic order.
	order := make([]TopoID, 0, len(m.Faces))
	seen := make(map[TopoID]bool, len(m.Faces))
	byFace := make(map[TopoID][]int)
	for ti, fid := range m.FaceIDs {
		if !seen[fid] {
			seen[fid] = true
			order = append(order, fid)
		}
		byFace[fid] = append(byFace[fid], ti)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })

	// Faces are emitted contiguously. Reuse vertex accumulators across curved
	// faces, resetting only touched entries. Planar faces need no smoothing.
	var smooth []Vec3
	var touched []int
	var used []bool
	normals := make([]Vec3, 0, len(m.Tris))

	out.Positions = make([]float64, 0, len(m.Tris)*9)
	out.Normals = make([]float64, 0, len(m.Tris)*9)
	out.FaceGroups = make([]FaceGroup, 0, len(order))

	sortedTris := make([]Tri, 0, len(m.Tris))
	sortedFaceIDs := make([]TopoID, 0, len(m.Tris))

	for _, fid := range order {
		indices := byFace[fid]
		if len(indices) == 0 {
			continue
		}
		sf, ok := m.Faces[fid]
		if !ok {
			sf = FaceSurface{ID: fid, Kind: SurfaceGeneral}
		}
		if !sf.Planar {
			if smooth == nil {
				smooth = make([]Vec3, len(m.Verts))
				used = make([]bool, len(m.Verts))
			}
			for _, ti := range indices {
				t := m.Tris[ti]
				p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
				wn := q.Sub(p).Cross(r.Sub(p))
				for _, v := range t {
					if !used[v] {
						touched = append(touched, v)
						used[v] = true
					}
					smooth[v] = smooth[v].Add(wn)
				}
			}
			for _, v := range touched {
				u := smooth[v].Unit()
				if u.Len() < 0.5 {
					u = V3(0, 0, 1)
				}
				smooth[v] = u
			}
		}
		triStart := len(sortedTris)
		var areaSum float64
		var centerSum, normSum Vec3
		for _, ti := range indices {
			t := m.Tris[ti]
			sortedTris = append(sortedTris, t)
			sortedFaceIDs = append(sortedFaceIDs, fid)
			p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
			cr := q.Sub(p).Cross(r.Sub(p))
			a := cr.Len() * 0.5
			areaSum += a
			centerSum = centerSum.Add(p.Add(q).Add(r).Scale(a / 3.0))
			normSum = normSum.Add(cr)

			out.Positions = append(out.Positions, p.X, p.Y, p.Z, q.X, q.Y, q.Z, r.X, r.Y, r.Z)
			fn := cr.Unit()
			normals = append(normals, fn)
			if sf.Planar {
				out.Normals = append(out.Normals, fn.X, fn.Y, fn.Z, fn.X, fn.Y, fn.Z, fn.X, fn.Y, fn.Z)
			} else {
				for k := 0; k < 3; k++ {
					vn := smooth[t[k]]
					out.Normals = append(out.Normals, vn.X, vn.Y, vn.Z)
				}
			}
		}
		for _, v := range touched {
			smooth[v] = Vec3{}
			used[v] = false
		}
		touched = touched[:0]
		origin := sf.Origin
		if areaSum > 1e-12 {
			origin = centerSum.Scale(1.0 / areaSum)
		}
		normal := sf.Normal
		if sf.Planar && normSum.Len() > 1e-12 {
			normal = normSum.Unit()
		}
		radius := sf.Radius
		switch sf.Kind {
		case SurfaceCylinder, SurfaceCone:
			axis := sf.Normal.Unit()
			z := origin.Sub(sf.Origin).Dot(axis)
			origin = sf.Origin.Add(axis.Scale(z))
			if sf.Kind == SurfaceCone && sf.HalfAngle != 0 {
				radius = sf.Radius - z*math.Tan(sf.HalfAngle)
			}
		case SurfaceSphere, SurfaceTorus:
			origin = sf.Origin
		}
		out.FaceGroups = append(out.FaceGroups, FaceGroup{
			Color:        sf.Color,
			Disconnected: !connectedFace(m, indices),
			ParentID:     sf.ParentID, SplitBy: sf.SplitBy,
			ID:          fid,
			FeatureID:   sf.FeatureID,
			SurfaceKind: sf.Kind,
			Normal:      normal,
			Origin:      origin,
			Radius:      radius, HalfAngle: sf.HalfAngle, MajorRadius: sf.MajorRadius,
			Area:     areaSum,
			TriStart: triStart,
			TriCount: len(indices),
			Planar:   sf.Planar,
		})
	}

	// Build Structural B-Rep edges between distinct faces (or sharp creases > 22°).
	out.EdgeGroups, out.Edges = extractLogicalEdges(out, m, sortedTris, sortedFaceIDs, normals)
	return out
}

type rawSeg struct {
	a, b   int
	f1, f2 TopoID
	convex bool
}

func extractLogicalEdges(out *Tessellation, m *Mesh, tris []Tri, faceIDs []TopoID, normals []Vec3) ([]EdgeGroup, []float64) {
	incidences := triangleEdges(tris)
	out.EdgeHealth = edgeHealth(m.Verts, incidences)
	regions := make([]int, len(tris))
	for i := range regions {
		regions[i] = i
	}
	root := func(i int) int {
		for regions[i] != i {
			regions[i] = regions[regions[i]]
			i = regions[i]
		}
		return i
	}
	cosSharp := math.Cos(22.0 * math.Pi / 180)
	cosSmoothInternal := math.Cos(40.0 * math.Pi / 180)

	var segs []rawSeg
	var flatEdges []float64

	for _, inc := range incidences {
		include := false
		var f1, f2 TopoID
		convex := true
		if inc.second < 0 {
			include = true
			f1 = faceIDs[inc.first]
		} else {
			t0, t1 := inc.first, inc.second
			f1, f2 = faceIDs[t0], faceIDs[t1]
			n0, n1 := normals[t0], normals[t1]
			dot := n0.Dot(n1)
			thresh := cosSharp
			if f1 == f2 {
				if sf, ok := m.Faces[f1]; ok && !sf.Planar {
					thresh = cosSmoothInternal
				}
			}
			// Join only through an actual manifold edge. A shallow bevel is
			// still a real boundary, even for angles smaller than one degree.
			if !inc.multiple && dot > 0 && n0.Cross(n1).Len() < 1e-7 && m.Faces[f1].Planar && m.Faces[f2].Planar {
				regions[root(t1)] = root(t0)
				continue
			}
			if f1 != f2 || dot < thresh {
				include = true
				convex = segmentConvex(m, tris, inc.a, inc.b, t0, t1, n0, n1)
			}
		}
		if include {
			pa, pb := m.Verts[inc.a], m.Verts[inc.b]
			flatEdges = append(flatEdges, pa.X, pa.Y, pa.Z, pb.X, pb.Y, pb.Z)
			if f1 > f2 && f2 != "" {
				f1, f2 = f2, f1
			}
			segs = append(segs, rawSeg{a: inc.a, b: inc.b, f1: f1, f2: f2, convex: convex})
		}
	}

	// One feature ID can cover disconnected islands. Assign a shared
	// highlight only if all triangles of that ID belong to one connected
	// plane, including paths through other features. Keep all support IDs.
	representatives := map[int]*FaceGroup{}
	for i := range out.FaceGroups {
		f := &out.FaceGroups[i]
		if !f.Planar {
			continue
		}
		r := root(f.TriStart)
		if slices.ContainsFunc(regions[f.TriStart:f.TriStart+f.TriCount], func(p int) bool { return root(p) != r }) {
			continue
		}
		if first := representatives[r]; first != nil {
			first.PlanarRegion = first.ID
			f.PlanarRegion = first.ID
		} else {
			representatives[r] = f
		}
	}

	// Group raw segments sharing the same (f1, f2) pair into contiguous EdgeGroup polylines!
	type pairKey struct{ f1, f2 TopoID }
	byPair := make(map[pairKey][]rawSeg)
	var pairOrder []pairKey
	for _, s := range segs {
		pk := pairKey{s.f1, s.f2}
		if _, ok := byPair[pk]; !ok {
			pairOrder = append(pairOrder, pk)
		}
		byPair[pk] = append(byPair[pk], s)
	}

	// For multiple disconnected chains on one pair of faces use the other
	// incident faces at each end. A traversal index can silently switch sides
	// when a cut splits an edge or when the tessellator reorders triangles.
	var incident map[int][]TopoID
	incidentAt := func(v int) []TopoID {
		if incident == nil {
			incident = map[int][]TopoID{}
			for i, t := range tris {
				for _, vertex := range t {
					incident[vertex] = append(incident[vertex], faceIDs[i])
				}
			}
		}
		return incident[v]
	}
	endpoint := func(v int) string {
		ids := slices.Clone(incidentAt(v))
		slices.Sort(ids)
		var b strings.Builder
		for _, id := range slices.Compact(ids) {
			fmt.Fprintf(&b, "%d:%s", len(id), id)
		}
		return b.String()
	}
	branchID := func(base TopoID, start, end int) TopoID {
		a, b := endpoint(start), endpoint(end)
		if a > b {
			a, b = b, a
		}
		hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s%s", len(a), a, b)))
		return TopoID(fmt.Sprintf("%s@%x", base, hash[:12]))
	}
	planeAtEnd := func(v int, dir Vec3) bool {
		return slices.ContainsFunc(incidentAt(v), func(id TopoID) bool {
			f := m.Faces[id]
			return f.Planar && math.Abs(f.Normal.Unit().Dot(dir)) > 1e-6
		})
	}
	var split map[TopoID]bool
	for _, f := range out.FaceGroups {
		if f.Disconnected {
			if split == nil {
				split = map[TopoID]bool{}
			}
			split[f.ID] = true
		}
	}
	var groups []EdgeGroup
	for _, pk := range pairOrder {
		psegs := byPair[pk]
		// Chain segments at shared vertices with same face pair and smooth direction (or circular loop).
		chains := chainSegments(m.Verts, psegs)
		first, second := m.Faces[pk.f1], m.Faces[pk.f2]
		var keys, branches []TopoID
		if first.Kind == SurfaceCone || second.Kind == SurfaceCone {
			branches = arcDraftBranches(first, second, m.Verts, chains)
		}
		generators := false
		if branches == nil && (first.Kind == SurfaceCone && second.Kind == SurfaceCone ||
			len(chains) == 2 && (first.Kind == SurfaceCylinder || second.Kind == SurfaceCylinder)) {
			branches = profileJunctions(first, second, m.Verts, chains)
			generators = branches != nil && (first.Kind == SurfaceCylinder || second.Kind == SurfaceCylinder)
			// Preserve legacy generator IDs if their end faces already
			// distinguished the two branches before signed junctions.
			if generators {
				a, b := chains[0].verts, chains[1].verts
				if branchID("", a[0], a[len(a)-1]) != branchID("", b[0], b[len(b)-1]) {
					branches = nil
				}
			}
		}
		// Opposite rims of a through cut can have identical endpoint
		// incidence. Require all chain vertices on opposite sides of the
		// torus equator or the untrimmed spline's directed V divider.
		if len(chains) == 2 && (first.Kind == SurfaceTorus || second.Kind == SurfaceTorus || first.supportNet != "" || second.supportNet != "") {
			wall, tool := first, second
			if wall.Kind != SurfaceTorus && wall.supportNet == "" {
				wall, tool = tool, wall
			}
			if tool.Planar || tool.Kind == SurfaceCylinder {
				origin, axis := wall.Origin, wall.Normal
				if wall.supportNet != "" {
					origin, axis = netDivider(wall.supportNet)
				}
				var signs [2]int
				for ci, ch := range chains {
					lo, hi := math.Inf(1), math.Inf(-1)
					for _, vi := range ch.verts {
						h := m.Verts[vi].Sub(origin).Dot(axis)
						lo = min(lo, h)
						hi = max(hi, h)
					}
					if lo > 1e-6 {
						signs[ci] = 1
					} else if hi < -1e-6 {
						signs[ci] = -1
					}
				}
				if signs[0]*signs[1] == -1 {
					branches = []TopoID{".axial+", ".axial-"}
					if signs[0] < 0 {
						branches[0], branches[1] = branches[1], branches[0]
					}
				}
			}
		}
		if len(chains) >= 2 {
			wall, tool := first, second
			if wall.supportNet == "" {
				wall, tool = tool, wall
			}
			if wall.supportNet != "" && tool.Kind == SurfaceCylinder {
				if chart, ok := closedChart(wall.supportNet); ok {
					// Tessellation chords can turn sharply near a stationary
					// phase. Only accept the unsplit candidate after chart lift.
					paths := chainByIncidence(m.Verts, psegs, true)
					if len(paths) >= 2 {
						branches = chart.periodicBranches(m.Verts, paths, wall.nativeChart)
						if branches != nil {
							chains = paths
						}
					}
				} else if len(chains) > 2 {
					branches = orderedNetBranches(wall.supportNet, m.Verts, chains)
				}
			}
		}
		var counts map[TopoID]int
		if len(chains) > 1 {
			counts = map[TopoID]int{}
			for ci, ch := range chains {
				key := branchID(makeEdgeID(pk.f1, pk.f2, 0), ch.verts[0], ch.verts[len(ch.verts)-1])
				if branches != nil {
					// Spiral endpoints lie on the two transverse chart limits.
					// Caps can split into differently named native occurrences.
					if windingID(branches[ci]) {
						net := first.supportNet
						if net == "" {
							net = second.supportNet
						}
						key = makeEdgeID(pk.f1, pk.f2, 0) + "@" + TopoID(netFrame(net))
					}
					key += branches[ci]
				}
				counts[key]++
				keys = append(keys, key)
			}
		}
		for ci, ch := range chains {
			id, ambiguous := makeEdgeID(pk.f1, pk.f2, 0), false
			if len(keys) > 0 {
				id = keys[ci]
				if counts[id] > 1 {
					ambiguous = true
					id += TopoID(fmt.Sprintf("~%d", ci))
				}
			}
			pts := make([]Vec3, len(ch.verts))
			var length float64
			for i, vi := range ch.verts {
				pts[i] = m.Verts[vi]
				if i > 0 {
					length += pts[i].Dist(pts[i-1])
				}
			}
			kind, center, norm, radius := classifyCurve(pts)
			var rimEnds *[2]Vec3
			exactArc := false
			if branches != nil && !generators || first.splineWall && second.profileCap || second.splineWall && first.profileCap {
				kind, center, norm, radius = "polyline", Vec3{}, Vec3{}, 0
			} else if c, axis, r, ok := sectionRing(pts, first, second); ok {
				kind, center, norm, radius, length = "circle", c, axis, r, 2*math.Pi*r
			} else if c, axis, r, span, ok := arcDraftRim(pts, first, second); ok {
				kind, center, norm, radius, length = "arc", c, axis, r, span
			} else if k, c, axis, r, ok := cylinderRim(pts, first, second); ok {
				kind, center, norm, radius = k, c, axis, r
				exactArc = k == "arc"
			} else if ends, c, axis, r := clippedCylinderRim(pts, first, second, func(i int) []TopoID { return incidentAt(ch.verts[i]) }, m.Faces); ends != nil {
				kind, center, norm, radius, rimEnds = "arc", c, axis, r, ends
				exactArc = true
			}
			var featID string
			if sf, ok := m.Faces[pk.f1]; ok {
				featID = sf.FeatureID
			}
			var branchWall TopoID
			planarBranch := false
			cylinderRoot := false
			if kind == "line" && !ambiguous && first.Planar && second.Planar && (split[pk.f1] || split[pk.f2]) {
				// A transverse plane fixes each end of the intersection, even if either side covers several regions.
				start, end := ch.verts[0], ch.verts[len(ch.verts)-1]
				dir := first.Normal.Cross(second.Normal).Unit()
				planarBranch = pk.f1 != pk.f2 && planeAtEnd(start, dir) && planeAtEnd(end, dir)
				if planarBranch && len(chains) == 1 {
					id = branchID(id, start, end)
				}
			} else if kind == "line" && !ch.convex && !ambiguous {
				wall, sign := cylinderGenerator(first, second, pts, split)
				cylinderRoot = wall != "" && (!split[wall] || len(chains) == 1)
				if cylinderRoot && split[wall] {
					a, b := endpoint(ch.verts[0]), endpoint(ch.verts[len(ch.verts)-1])
					if a > b {
						a, b = b, a
					}
					h := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s%s", sign, len(a), a, b)))
					id += TopoID(fmt.Sprintf("@g%x", h[:12]))
					branchWall = wall
				}
			} else if exactArc && len(chains) == 1 && !ambiguous && (split[pk.f1] || split[pk.f2]) {
				// A later pocket can disconnect a curved side without
				// changing either original cap rim. Require one exact
				// arc, its own unsplit cap and distinct end supports.
				cap, wall := first, second
				if cap.Kind == SurfaceCylinder {
					cap, wall = wall, cap
				}
				if cap.Kind == SurfacePlane && cap.Planar && cap.FeatureID != "" && cap.FeatureID == wall.FeatureID && !split[cap.ID] && split[wall.ID] && !wall.splineWall {
					a, b := endpoint(ch.verts[0]), endpoint(ch.verts[len(ch.verts)-1])
					if a != b && a != "" && b != "" {
						if a > b {
							a, b = b, a
						}
						h := sha256.Sum256([]byte(fmt.Sprintf("%d:%s%s", len(a), a, b)))
						id += TopoID(fmt.Sprintf("@r%x", h[:12]))
						branchWall = wall.ID
					}
				}
			}
			groups = append(groups, EdgeGroup{
				ID: id, Ambiguous: ambiguous, branchWall: branchWall, planarBranch: planarBranch, CylinderRoot: cylinderRoot, rimEnds: rimEnds,
				FeatureID: featID,
				CurveKind: kind,
				Points:    pts,
				Start:     pts[0],
				End:       pts[len(pts)-1],
				Center:    center,
				Normal:    norm,
				Radius:    radius,
				Length:    length,
				Convex:    ch.convex,
				FaceIDs:   [2]TopoID{pk.f1, pk.f2},
			})
		}
	}
	return groups, flatEdges
}

func segmentConvex(m *Mesh, tris []Tri, va, vb, t0, t1 int, n0, n1 Vec3) bool {
	a := m.Verts[va]
	var o0, o1 Vec3
	for k := 0; k < 3; k++ {
		if v := tris[t0][k]; v != va && v != vb {
			o0 = m.Verts[v]
		}
		if v := tris[t1][k]; v != va && v != vb {
			o1 = m.Verts[v]
		}
	}
	return n0.Dot(o1.Sub(a)) < -1e-6 && n1.Dot(o0.Sub(a)) < -1e-6
}

type chainedSegs struct {
	verts  []int
	convex bool
}

// Use the directed V boundary pole centroids of the untrimmed support.
// A collapsed divider cannot certify distinct branches.
func netDivider(net string) (Vec3, Vec3) {
	b := []byte(net)
	le := binary.LittleEndian
	u, v := int(le.Uint32(b)&0x7fffffff), int(le.Uint32(b[4:]))
	var ends [2]Vec3
	for j := range ends {
		for i := range u {
			p := b[8+32*(j*(v-1)*u+i):]
			value := func(k int) float64 { return math.Float64frombits(le.Uint64(p[k:])) }
			ends[j] = ends[j].Add(V3(value(0), value(8), value(16)).Scale(1 / float64(u)))
		}
	}
	return ends[0].Add(ends[1]).Scale(.5), ends[1].Sub(ends[0]).Unit()
}

func chainSegments(verts []Vec3, segs []rawSeg) []chainedSegs {
	return chainByIncidence(verts, segs, false)
}

func chainByIncidence(verts []Vec3, segs []rawSeg, periodic bool) []chainedSegs {
	if len(segs) == 0 {
		return nil
	}
	// Build adjacency by vertex index.
	adj := make(map[int][]int)
	for i, s := range segs {
		adj[s.a] = append(adj[s.a], i)
		adj[s.b] = append(adj[s.b], i)
	}
	used := make([]bool, len(segs))
	if periodic {
		for _, incident := range adj {
			if len(incident) > 2 {
				return nil
			}
		}
	}
	var out []chainedSegs

	// Helper to check whether extending across shared vertex keeps collinear/smooth tangent
	// (we break at sharp >35 deg corners unless it's a smooth circle/arc!).
	canContinue := func(prevDir, nextDir Vec3) bool {
		return periodic || prevDir.Dot(nextDir) > 0.78
	}

	// Start from degree-1 endpoints first, then closed loops.
	for pass := 0; pass < 2; pass++ {
		for i := range segs {
			if used[i] {
				continue
			}
			if pass == 0 && len(adj[segs[i].a]) == 2 && len(adj[segs[i].b]) == 2 {
				continue
			}
			used[i] = true
			chain := []int{segs[i].a, segs[i].b}
			convex := segs[i].convex

			// Extend forward.
			for {
				tail := chain[len(chain)-1]
				prev := chain[len(chain)-2]
				prevDir := verts[tail].Sub(verts[prev]).Unit()
				picked := -1
				nextV := -1
				for _, si := range adj[tail] {
					if used[si] {
						continue
					}
					cand := segs[si].a
					if cand == tail {
						cand = segs[si].b
					}
					nextDir := verts[cand].Sub(verts[tail]).Unit()
					if canContinue(prevDir, nextDir) {
						picked = si
						nextV = cand
						break
					}
				}
				if picked < 0 {
					break
				}
				used[picked] = true
				convex = convex && segs[picked].convex
				chain = append(chain, nextV)
				if nextV == chain[0] {
					break
				}
			}
			// Extend backward if not closed.
			if chain[0] != chain[len(chain)-1] {
				for {
					head := chain[0]
					next := chain[1]
					headDir := verts[next].Sub(verts[head]).Unit()
					picked := -1
					prevV := -1
					for _, si := range adj[head] {
						if used[si] {
							continue
						}
						cand := segs[si].a
						if cand == head {
							cand = segs[si].b
						}
						prevDir := verts[head].Sub(verts[cand]).Unit()
						if canContinue(prevDir, headDir) {
							picked = si
							prevV = cand
							break
						}
					}
					if picked < 0 {
						break
					}
					used[picked] = true
					convex = convex && segs[picked].convex
					chain = append([]int{prevV}, chain...)
				}
			}
			out = append(out, chainedSegs{verts: chain, convex: convex})
		}
	}
	return out
}

func classifyCurve(pts []Vec3) (kind string, center, normal Vec3, radius float64) {
	if len(pts) == 2 {
		return "line", Vec3{}, Vec3{}, 0
	}
	// Check if collinear -> simplify or classify as line.
	if len(pts) > 2 {
		dir := pts[len(pts)-1].Sub(pts[0]).Unit()
		collinear := dir.Len() > 0.5
		if collinear {
			for _, p := range pts[1 : len(pts)-1] {
				d := p.Sub(pts[0])
				if d.Cross(dir).Len() > 1e-4 {
					collinear = false
					break
				}
			}
			if collinear {
				return "line", Vec3{}, Vec3{}, 0
			}
		}
	}
	// Check if planar circle or arc using 3 well-spaced points.
	closed := pts[0].Dist(pts[len(pts)-1]) < 1e-4
	i1 := len(pts) / 3
	i2 := (2 * len(pts)) / 3
	if closed && len(pts) >= 6 {
		i1 = len(pts) / 3
		i2 = (2 * len(pts)) / 3
	}
	if i1 > 0 && i2 > i1 && i2 < len(pts) {
		if c, n, r, ok := circleFrom3Points(pts[0], pts[i1], pts[i2]); ok {
			isCirc := true
			tol := math.Max(1e-3, r*1e-3)
			for _, p := range pts {
				if math.Abs(p.Sub(c).Dot(n)) > tol || math.Abs(p.Sub(c).Len()-r) > tol {
					isCirc = false
					break
				}
			}
			if isCirc {
				if closed {
					return "circle", c, n, r
				}
				return "arc", c, n, r
			}
		}
	}
	return "polyline", Vec3{}, Vec3{}, 0
}

func circleFrom3Points(a, b, c Vec3) (center, normal Vec3, radius float64, ok bool) {
	ab := b.Sub(a)
	ac := c.Sub(a)
	cr := ab.Cross(ac)
	denom := 2 * cr.Dot(cr)
	if denom < 1e-18 {
		return Vec3{}, Vec3{}, 0, false
	}
	ab2 := ab.Dot(ab)
	ac2 := ac.Dot(ac)
	// Circumcenter in 3D:
	// c = a + ((ac×ab)*ab2 + (ab×ac)*ac2)? Specifically:
	// offset = (ab2 * (cr × ac) + ac2 * (ab × cr)) / denom
	// Let's verify: (ab·offset) = ac2 * ab·(ab×cr) / denom ... wait: cr×ac is perpendicular to ac and cr -> lies in plane, perpendicular to ac!
	// Specifically: |ab|^2 * (cr × ac) ... wait (cr × ac)·ab = (ab×ac)·(ac...):
	// Standard formula: r_vec = (|ab|^2 * (ac × cr) + |ac|^2 * (cr × ab)) / (2 |cr|^2)
	// Let's check dot with ab: |ab|^2 * ab·(ac×cr) = |ab|^2 * (ab×ac)·cr = |ab|^2 |cr|^2; ab·(cr×ab)=0!
	//Wait: (ab×ac)·cr = |cr|^2, so ab·(ac×cr) = cr·(ab×ac)? Wait: u·(v×w) = (u×v)·w = w·(u×v)!
	// Check: ab·(ac×cr) = (ab×ac)·cr = +|cr|^2! Wait: then 2*ab·r_vec = |ab|^2 * |cr|^2 / |cr|^2 = |ab|^2!
	// And ac·(cr×ab) = (ac×cr)·ab = +|cr|^2!Wait: ac·(cr×ab) = (ac×cr)·ab = ab·(ac×cr)... wait no:
	// Cyclic: (ab × ac) = cr => ac·(cr × ab) = cr·(ab × ac)? Wait: u·(v×w) = v·(w×u) = w·(u×v).
	// ac·(cr×ab) = cr·(ab×ac) = +|cr|^2? Wait: u=ac, v=cr, w=ab -> u·(v×w) = v·(w×u) = cr·(ab×ac) = +|cr|^2! YES!
	// Wait: check ac·(ac×cr) = 0, ab·(cr×ab) = 0!
	// So 2*ab·r_vec = |ab|^2 and 2*ac·r_vec = |ac|^2! Both perpendicular bisector equations hold!
	offset := ac.Cross(cr).Scale(ab2).Add(cr.Cross(ab).Scale(ac2)).Scale(1.0 / denom)
	center = a.Add(offset)
	normal = cr.Unit()
	radius = offset.Len()
	return center, normal, radius, radius > 1e-9
}

// Copies must not reuse the seed ID. Otherwise a selection of one hole in a
// pattern would silently include all the other instances with the same ID.
func (m *Mesh) renamePatternFaces(featureID, key string) {
	prefix := TopoID(featureID + ":instance_" + key + ":")
	faces := make(map[TopoID]FaceSurface, len(m.Faces))
	for id, sf := range m.Faces {
		sf.ID, sf.FeatureID = prefix+id, featureID
		sf.ParentID, sf.SplitBy, sf.replaces = "", "", ""
		faces[sf.ID] = sf
	}
	m.Faces = faces
	for i, id := range m.FaceIDs {
		if id != "" {
			m.FaceIDs[i] = prefix + id
		}
	}
}
