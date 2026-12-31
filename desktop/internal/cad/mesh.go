package cad

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"hash/maphash"
	"io"
	"math"
	"math/bits"
	"slices"
	"sort"
)

// Tri is a triangle of a mesh, indexing Mesh.Verts.
type Tri [3]int

// Mesh is a triangle mesh: the display form of a body, optionally carrying
// B-Rep face provenance (FaceIDs parallel to Tris and analytic FaceSurface metadata).
type Mesh struct {
	Verts   []Vec3
	Tris    []Tri
	FaceIDs []TopoID
	Faces   map[TopoID]FaceSurface
}

func NewMesh() *Mesh { return &Mesh{} }

// Clone returns a deep copy of the mesh and its topology metadata.
func (m *Mesh) Clone() *Mesh {
	if m == nil {
		return nil
	}
	o := &Mesh{
		Verts: append([]Vec3{}, m.Verts...),
		Tris:  append([]Tri{}, m.Tris...),
	}
	if len(m.FaceIDs) > 0 {
		o.FaceIDs = append([]TopoID{}, m.FaceIDs...)
	}
	if len(m.Faces) > 0 {
		o.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, v := range m.Faces {
			o.Faces[k] = v
		}
	}
	return o
}

// Append adds another mesh, offsetting its indices and preserving FaceIDs.
func (m *Mesh) Append(o *Mesh) {
	if o == nil || len(o.Tris) == 0 {
		return
	}
	hadFaces := len(m.FaceIDs) > 0 || len(o.FaceIDs) > 0
	if hadFaces && len(m.FaceIDs) < len(m.Tris) {
		for len(m.FaceIDs) < len(m.Tris) {
			m.FaceIDs = append(m.FaceIDs, "")
		}
	}
	off := len(m.Verts)
	m.Verts = append(m.Verts, o.Verts...)
	for i, t := range o.Tris {
		m.Tris = append(m.Tris, Tri{t[0] + off, t[1] + off, t[2] + off})
		if hadFaces {
			var fid TopoID
			if i < len(o.FaceIDs) {
				fid = o.FaceIDs[i]
			}
			m.FaceIDs = append(m.FaceIDs, fid)
		}
	}
	if len(o.Faces) > 0 {
		if m.Faces == nil {
			m.Faces = make(map[TopoID]FaceSurface, len(o.Faces))
		}
		for k, v := range o.Faces {
			if _, exists := m.Faces[k]; !exists {
				m.Faces[k] = v
			}
		}
	}
}

// Transform returns a copy of the mesh with every vertex and face surface transformed.
func (m *Mesh) Transform(mat Mat4) *Mesh {
	o := m.rigidInstance(mat)
	o.Tris = slices.Clone(m.Tris)
	o.FaceIDs = slices.Clone(m.FaceIDs)
	return o
}

// Rigid instances, like their local meshes, have read-only connectivity.
// Clip capacity so appending to a placed mesh never writes into the source.
// A modeling operation must use Transform or Clone for a writable copy.
func (m *Mesh) rigidInstance(mat Mat4) *Mesh {
	o := &Mesh{
		Verts:   make([]Vec3, len(m.Verts)),
		Tris:    slices.Clip(m.Tris),
		FaceIDs: slices.Clip(m.FaceIDs),
	}
	for i, v := range m.Verts {
		o.Verts[i] = mat.Transform(v)
	}
	if len(m.Faces) > 0 {
		o.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, sf := range m.Faces {
			sf.Origin = mat.Transform(sf.Origin)
			sf.Normal = mat.TransformDir(sf.Normal).Unit()
			o.Faces[k] = sf
		}
	}
	return o
}

func (m *Mesh) Translate(d Vec3) *Mesh { return m.Transform(Translate4(d)) }

// SignedVolume returns the closed surface's volume, negative when the
// triangles face inward. Integrate near the mesh. For an open patch the
// residual oriented area gives the correction back to the origin cone.
// Compensated summation avoids allocating a second edge map on every call.
func (m *Mesh) SignedVolume() float64 {
	if m == nil || len(m.Tris) == 0 {
		return 0
	}
	ref := m.Verts[m.Tris[0][0]]
	var volume, volumeError, scale float64
	var area, areaError Vec3
	for _, t := range m.Tris {
		a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		n := b.Sub(a).Cross(c.Sub(a))
		delta := a.Sub(ref).Dot(n) - volumeError
		next := volume + delta
		volumeError = (next - volume) - delta
		volume = next

		net := n.Sub(areaError)
		total := area.Add(net)
		areaError = total.Sub(area).Sub(net)
		area = total
		scale += math.Abs(n.X) + math.Abs(n.Y) + math.Abs(n.Z)
	}
	// A closed surface has zero net area. Never amplify roundoff by a
	// potentially very large distance from the world origin.
	if math.Abs(area.X)+math.Abs(area.Y)+math.Abs(area.Z) > scale*1.5e-14 {
		volume += ref.Dot(area)
	}
	return volume / 6
}

// Orient flips every triangle when the surface faces inward, so that the
// kernel's booleans see a solid with outward normals.
func (m *Mesh) Orient() {
	if m.SignedVolume() >= 0 {
		return
	}
	for i := range m.Tris {
		m.Tris[i][1], m.Tris[i][2] = m.Tris[i][2], m.Tris[i][1]
	}
}

// Volume returns the volume, in mm³, of the closed surface.
func (m *Mesh) Volume() float64 {
	return math.Abs(m.SignedVolume())
}

// Area returns the total triangle area in mm².
func (m *Mesh) Area() float64 {
	var a float64
	for _, t := range m.Tris {
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		a += q.Sub(p).Cross(r.Sub(p)).Len() / 2
	}
	return a
}

// CenterOfMass returns the volume-weighted centroid of a closed solid mesh
// via exact tetrahedral decomposition, falling back to area-weighted centroid
// or vertex average when volume is near zero.
func (m *Mesh) CenterOfMass() Vec3 {
	if len(m.Verts) == 0 {
		return Vec3{}
	}
	bMin, bMax := m.Bounds()
	ref := bMin.Add(bMax).Scale(0.5)
	if len(m.Tris) == 0 {
		var c Vec3
		for _, v := range m.Verts {
			c = c.Add(v.Sub(ref))
		}
		return ref.Add(c.Scale(1 / float64(len(m.Verts))))
	}
	var vol6 float64
	var weighted Vec3
	var areaSum float64
	var areaWeighted Vec3
	for _, t := range m.Tris {
		a := m.Verts[t[0]].Sub(ref)
		b := m.Verts[t[1]].Sub(ref)
		c := m.Verts[t[2]].Sub(ref)
		v6 := a.Dot(b.Cross(c))
		vol6 += v6
		weighted = weighted.Add(a.Add(b).Add(c).Scale(v6 * 0.25))
		ar := b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
		areaSum += ar
		areaWeighted = areaWeighted.Add(a.Add(b).Add(c).Scale(ar / 3.0))
	}
	if math.Abs(vol6) > 1e-9 {
		return ref.Add(weighted.Scale(1.0 / vol6))
	}
	if areaSum > 1e-9 {
		return ref.Add(areaWeighted.Scale(1.0 / areaSum))
	}
	var c Vec3
	for _, v := range m.Verts {
		c = c.Add(v.Sub(ref))
	}
	return ref.Add(c.Scale(1 / float64(len(m.Verts))))
}

// Center returns the solid's volume-weighted center of mass.
func (m *Mesh) Center() Vec3 {
	return m.CenterOfMass()
}

// Bounds returns the axis-aligned box of the mesh.
func (m *Mesh) Bounds() (min, max Vec3) {
	if len(m.Verts) == 0 {
		return Vec3{}, Vec3{}
	}
	min, max = m.Verts[0], m.Verts[0]
	for _, v := range m.Verts[1:] {
		min.X, min.Y, min.Z = math.Min(min.X, v.X), math.Min(min.Y, v.Y), math.Min(min.Z, v.Z)
		max.X, max.Y, max.Z = math.Max(max.X, v.X), math.Max(max.Y, v.Y), math.Max(max.Z, v.Z)
	}
	return
}

type edgeIncidence struct {
	a, b, first, second int
	multiple            bool
}

func triangleEdges(tris []Tri) []edgeIncidence {
	return indexTriangleEdges(len(tris), func(i int) Tri { return tris[i] })
}

// One-based offsets need at most three entries per triangle. Use narrow
// slots when possible without limiting the number of input vertices.
func indexTriangleEdges(count int, triangle func(int) Tri) []edgeIncidence {
	if count == 0 {
		return []edgeIncidence{}
	}
	if count <= math.MaxUint32/3 {
		return collectTriangleEdges[uint32](count, triangle)
	}
	return collectTriangleEdges[uint](count, triangle)
}

func collectTriangleEdges[I uint32 | uint](count int, triangle func(int) Tri) []edgeIncidence {
	// Even triangle soup leaves at least a quarter of the slots empty.
	seed := maphash.MakeSeed()
	slots := make([]I, 1<<bits.Len(uint(4*count-1)))
	mask := uint64(len(slots) - 1)
	edges := make([]edgeIncidence, 0, count*3/2)
	for ti := range count {
		t := triangle(ti)
		for k, a := range t {
			b := t[(k+1)%3]
			// Adjacent triangles usually have nearby vertex indices. Start
			// near the sum of the endpoints, using the smaller endpoint to
			// distinguish local edges with the same sum.
			key := makeEdgeKey(a, b)
			slot := (((uint64(a) + uint64(b)) << 2) | (uint64(key.a) & 3)) & mask
			step := uint64(1)
			for probe := 0; ; probe++ {
				if probe == 4 {
					// Bound local probing for irregular numbering. An odd stride
					// visits every slot in a power-of-two table.
					h := maphash.Comparable(seed, key)
					slot, step = h&mask, (h>>32)|1
				}
				idx := slots[slot]
				if idx == 0 {
					edges = append(edges, edgeIncidence{a, b, ti, -1, false})
					slots[slot] = I(len(edges))
					break
				}
				e := &edges[idx-1]
				if e.a == a && e.b == b || e.a == b && e.b == a {
					if e.second < 0 {
						e.second = ti
					} else {
						e.multiple = true
					}
					break
				}
				slot = (slot + step) & mask
			}
		}
	}
	return edges
}

// EdgeHealth distinguishes an open boundary from zero-thickness contact.
// Keep a single midpoint for diagnostics without exporting any mesh data.
type EdgeHealth struct {
	OpenEdges        int  `json:"openEdges"`
	NonManifoldEdges int  `json:"nonManifoldEdges"`
	FirstNonManifold Vec3 `json:"-"`
}

func (h *EdgeHealth) add(d EdgeHealth) {
	if h.NonManifoldEdges == 0 {
		h.FirstNonManifold = d.FirstNonManifold
	}
	h.OpenEdges += d.OpenEdges
	h.NonManifoldEdges += d.NonManifoldEdges
}

// MeshEdgeHealth reuses the incidence pass from tessellation for each
// intermediate feature in an MCP batch.
func (b *BuildResult) MeshEdgeHealth() (h EdgeHealth) {
	if b.HasNativeSolid() {
		return h
	} // accepted only after a complete incidence check
	if b != nil {
		for _, t := range b.BodyTess {
			if t != nil {
				h.add(t.EdgeHealth)
			}
		}
	}
	return h
}

func edgeHealth(verts []Vec3, edges []edgeIncidence) EdgeHealth {
	var h EdgeHealth
	for _, e := range edges {
		if e.second < 0 {
			h.OpenEdges++
		}
		if e.multiple {
			if h.NonManifoldEdges == 0 {
				h.FirstNonManifold = verts[e.a].Add(verts[e.b]).Scale(.5)
			}
			h.NonManifoldEdges++
		}
	}
	return h
}

// Diagnostics reports closedness and outward orientation of the mesh.
type Diagnostics struct {
	EdgeHealth
	Triangles int     `json:"triangles"`
	Volume    float64 `json:"volume"`
	Area      float64 `json:"area"`
	Inverted  bool    `json:"inverted"`
}

// Diagnose reports the mesh's health: open edges mean the surface is not
// closed, which the kernel refuses to boolean against.
func (m *Mesh) Diagnose() Diagnostics {
	d := Diagnostics{Triangles: len(m.Tris), Area: m.Area()}
	v := m.SignedVolume()
	d.Volume = math.Abs(v)
	d.Inverted = v < -1e-9
	d.EdgeHealth = edgeHealth(m.Verts, triangleEdges(m.Tris))
	return d
}

// Edge is a unique undirected mesh edge with the faces that use it.
type Edge struct {
	A, B   int
	Faces  []int
	Shared bool
}

// Contact-band checks count all users of non-manifold edges. Materialize
// the complete lists only for callers that need more than two neighbours.
func (m *Mesh) edges() []Edge {
	if len(m.Tris) == 0 {
		return nil
	}
	fans := indexTriangleFans(len(m.Tris), func(i int) Tri { return m.Tris[i] }, nil, nil)
	out := make([]Edge, 0, len(m.Tris)*3/2)
	users := make([]int, 0, len(fans))
	for i, t := range m.Tris {
		for k, a := range t {
			if fans[3*i+k].first != 3*i+k+1 {
				continue
			}
			start := len(users)
			for face := range fans.triangles(i, k) {
				users = append(users, face)
			}
			key := makeEdgeKey(a, t[(k+1)%3])
			ids := slices.Clip(users[start:])
			out = append(out, Edge{A: key.a, B: key.b, Faces: ids, Shared: len(ids) > 1})
		}
	}
	return out
}

// Edges returns the line segments worth drawing: those on the boundary of
// the surface and those where two faces meet at more than angleDeg.
func (m *Mesh) Edges(angleDeg float64) []Vec3 {
	edges := triangleEdges(m.Tris)
	normals := m.faceNormals()
	cosLimit := math.Cos(angleDeg * math.Pi / 180)
	out := make([]Vec3, 0, len(edges)*2)
	for _, e := range edges {
		if e.second < 0 || normals[e.first].Dot(normals[e.second]) < cosLimit {
			key := makeEdgeKey(e.a, e.b)
			out = append(out, m.Verts[key.a], m.Verts[key.b])
		}
	}
	return out
}

func (m *Mesh) faceNormals() []Vec3 {
	out := make([]Vec3, len(m.Tris))
	for i, t := range m.Tris {
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		out[i] = q.Sub(p).Cross(r.Sub(p)).Unit()
	}
	return out
}

// SmoothNormals returns area-weighted per-vertex normals for indexed rendering.
func (m *Mesh) SmoothNormals() []Vec3 {
	out := make([]Vec3, len(m.Verts))
	for _, t := range m.Tris {
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		n := q.Sub(p).Cross(r.Sub(p))
		out[t[0]] = out[t[0]].Add(n)
		out[t[1]] = out[t[1]].Add(n)
		out[t[2]] = out[t[2]].Add(n)
	}
	for i := range out {
		out[i] = out[i].Unit()
	}
	return out
}

// With a cell two tolerances wide, a search ball reaches at most one of
// the neighboring cells along each axis, except near the midpoint. Allow
// for rounding the scaled coordinate, especially on translated models.
func weldOffsets(value float64, cell int64) (int64, int64) {
	fraction := value - float64(cell)
	guard := 1e-15 * (1 + math.Abs(value))
	if fraction < .5-guard {
		return -1, 0
	}
	if fraction > .5+guard {
		return 0, 1
	}
	return -1, 1
}

// Weld merges vertices within tolerance across grid boundaries, removes
// degenerate and duplicate triangles and preserves face provenance.
func (m *Mesh) Weld(tol float64) *Mesh {
	if m == nil {
		return &Mesh{}
	}
	if tol <= 0 {
		tol = 1e-6
	}
	inv := 1 / (tol * 2)
	if weldFitsInt32(m, inv) {
		return weldMesh[int32](m, tol, inv)
	}
	return weldMesh[int64](m, tol, inv)
}

// A welded mesh has at most three vertices per input triangle. Narrow
// both cell keys and one-based links only when all grid coordinates,
// including one neighbouring cell in either direction, fit. Skip the
// scan for sparse inputs with more vertices than triangle corners.
func weldFitsInt32(m *Mesh, inv float64) bool {
	if len(m.Tris) > math.MaxInt32/3 || len(m.Verts) > 3*len(m.Tris) {
		return false
	}
	const limit = math.MaxInt32 - 1
	for _, v := range m.Verts {
		if !(math.Abs(v.X*inv) <= limit && math.Abs(v.Y*inv) <= limit && math.Abs(v.Z*inv) <= limit) {
			return false
		}
	}
	return true
}

func weldMesh[I int32 | int64](m *Mesh, tol, inv float64) *Mesh {
	// A triangle soup repeats most vertices six times. Use one-based links
	// into the output instead of allocating a slice for every occupied cell.
	capacity := min(len(m.Verts), len(m.Tris)/2+8)
	buckets := make(map[[3]I]I, capacity)
	var older []I
	out := &Mesh{Verts: make([]Vec3, 0, capacity), Tris: make([]Tri, 0, len(m.Tris))}
	if len(m.Faces) > 0 {
		out.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, v := range m.Faces {
			out.Faces[k] = v
		}
	}
	hasFaces := len(m.FaceIDs) == len(m.Tris) && len(m.Tris) > 0
	if hasFaces {
		out.FaceIDs = make([]TopoID, 0, len(m.Tris))
	}
	tol2 := tol * tol

	// Display archives repeat exact coordinates across adjacent triangles.
	// Cache only cell heads. Verify all coordinates on a hit and refresh
	// the slot on every insertion. A nearby point must still search all
	// cells because a later insertion may now be closer.
	const cacheBits = 6
	var recent [1 << cacheBits]I
	mapVert := func(v Vec3) int {
		p := v.Scale(inv)
		c := [3]I{I(math.Floor(p.X)), I(math.Floor(p.Y)), I(math.Floor(p.Z))}
		// Use the high bits of a Fibonacci hash: rounded grid coordinates
		// often have many trailing zeroes.
		cell := uint64(c[0]) + 3*uint64(c[1]) + 7*uint64(c[2])
		slot := (cell * 0x9e3779b97f4a7c15) >> (64 - cacheBits)
		if saved := recent[slot]; saved != 0 && out.Verts[saved-1] == v {
			return int(saved - 1)
		}
		head := int(buckets[c])
		if head != 0 && out.Verts[head-1] == v {
			recent[slot] = I(head)
			return head - 1
		}
		x0, x1 := weldOffsets(p.X, int64(c[0]))
		y0, y1 := weldOffsets(p.Y, int64(c[1]))
		z0, z1 := weldOffsets(p.Z, int64(c[2]))
		bestID := -1
		bestD2 := tol2
		for dx := x0; dx <= x1; dx++ {
			for dy := y0; dy <= y1; dy++ {
				for dz := z0; dz <= z1; dz++ {
					nc := [3]I{c[0] + I(dx), c[1] + I(dy), c[2] + I(dz)}
					// Prefer the last cell, then the newest equal-distance
					// candidate within it, as in the original forward scan.
					matched := false
					for link := int(buckets[nc]); link != 0; {
						id := link - 1
						d := out.Verts[id].Sub(v)
						d2 := d.Dot(d)
						if d2 < bestD2 || !matched && d2 == bestD2 {
							bestD2 = d2
							bestID = id
							matched = true
						}
						if older == nil {
							break
						}
						link = int(older[id])
					}
				}
			}
		}
		if bestID >= 0 {
			return bestID
		}
		id := len(out.Verts)
		out.Verts = append(out.Verts, v)
		// Most cells contain at most one welded point. Until the first
		// collision all predecessor links are implicitly zero.
		if head != 0 && older == nil {
			older = make([]I, id, max(capacity, id+1))
		}
		if older != nil {
			older = append(older, I(head))
		}
		buckets[c] = I(id + 1)
		recent[slot] = I(id + 1)
		return id
	}

	// A cyclic permutation represents the same oriented triangle, but
	// the opposite winding can belong to another surface.
	canonTri := func(t Tri) Tri {
		a, b, c := t[0], t[1], t[2]
		if b < a && b < c {
			return Tri{b, c, a}
		}
		if c < a && c < b {
			return Tri{c, a, b}
		}
		return Tri{a, b, c}
	}

	// Store one-based offsets into the result instead of duplicating full
	// triangle keys. At most two thirds of the slots can become occupied.
	seed := maphash.MakeSeed()
	seen := make([]I, len(m.Tris)+(len(m.Tris)+1)/2)
	firstTriangle := func(t Tri) bool {
		key := canonTri(t)
		slot, _ := bits.Mul64(maphash.Comparable(seed, key), uint64(len(seen)))
		for {
			index := seen[slot]
			if index == 0 {
				seen[slot] = I(len(out.Tris) + 1)
				return true
			}
			if canonTri(out.Tris[index-1]) == key {
				return false
			}
			slot++
			if slot == uint64(len(seen)) {
				slot = 0
			}
		}
	}

	for ti, t := range m.Tris {
		nt := Tri{mapVert(m.Verts[t[0]]), mapVert(m.Verts[t[1]]), mapVert(m.Verts[t[2]])}
		if nt[0] == nt[1] || nt[1] == nt[2] || nt[0] == nt[2] {
			continue
		}
		// Reject zero-area degenerate slivers.
		p, q, r := out.Verts[nt[0]], out.Verts[nt[1]], out.Verts[nt[2]]
		if q.Sub(p).Cross(r.Sub(p)).Len() < 1e-14 {
			continue
		}
		if !firstTriangle(nt) {
			continue
		}
		out.Tris = append(out.Tris, nt)
		if hasFaces {
			out.FaceIDs = append(out.FaceIDs, m.FaceIDs[ti])
		}
	}
	return out
}

// WriteSTL writes the mesh as binary STL, which every 3D printer slicer and
// most CAD packages read.
func (m *Mesh) WriteSTL(w io.Writer) error {
	bw := bufio.NewWriter(w)
	header := make([]byte, 80)
	copy(header, "openSolid (Go, mygo) binary STL")
	bw.Write(header)
	count := make([]byte, 4)
	binary.LittleEndian.PutUint32(count, uint32(len(m.Tris)))
	bw.Write(count)
	for _, t := range m.Tris {
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		n := q.Sub(p).Cross(r.Sub(p)).Unit()
		var buf [50]byte
		vals := []float32{
			float32(n.X), float32(n.Y), float32(n.Z),
			float32(p.X), float32(p.Y), float32(p.Z),
			float32(q.X), float32(q.Y), float32(q.Z),
			float32(r.X), float32(r.Y), float32(r.Z),
		}
		for i, f := range vals {
			binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
		}
		buf[48], buf[49] = 0, 0
		bw.Write(buf[:])
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return nil
}

// Description is a one-line summary for the status bar.
func (m *Mesh) Description() string {
	d := m.Diagnose()
	return fmt.Sprintf("%d 个三角面 · %d 条开边 · 体积 %.2f mm³", d.Triangles, d.OpenEdges, d.Volume)
}

// SortByZ orders triangles for a stable render order, mostly for tests.
func (m *Mesh) SortByZ() {
	sort.SliceStable(m.Tris, func(i, j int) bool {
		return m.Verts[m.Tris[i][0]].Z < m.Verts[m.Tris[j][0]].Z
	})
}
