package cad

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// A connected boss footprint has two distinct boundaries. Adding radial
// webs changes the exterior walls but not the identity of the land around
// the outside or the island under the pilot. Do not extend this alias to
// a different support, or use area/coordinates to guess a successor.
type supportBoundary struct {
	support, loop TopoID
}

func (m *Mesh) boundaryNeighbour(land, wall TopoID) TopoID {
	if b := m.Faces[wall].footprint; b != nil && (land == b.support || strings.HasPrefix(string(land), string(b.support)+"#")) {
		return b.loop
	}
	return wall
}

// Assign branches immediately after the operation which separated them. A later
// hole or round must not participate in the names of an earlier pair of lands.
// Only adjacency to named faces is used, never vertex order, area or position.
func (b *BuildResult) namePlanarBranches(f *Feature, op string) {
	if op != "cut" && op != "merge" && !(op == "boss" && f.Merge) {
		switch f.Kind {
		case FeatCombine, FeatDome, FeatWrap, FeatSplitLine, FeatDeleteFace, FeatMoveFace:
		default:
			return
		}
	}
	for i, m := range b.Bodies {
		if m != nil && len(m.Tris) >= 4 && len(m.FaceIDs) == len(m.Tris) && len(m.Faces) > 1 {
			b.Bodies[i] = m.partitionPlanes(f.ID)
		}
	}
}

func (m *Mesh) partitionPlanes(tool string) *Mesh {
	// Welded edge incidence distinguishes shared vertices from actual material
	// connections. An open or multiply incident edge invalidates both sides.
	parent := make([]int, len(m.Tris))
	for i := range parent {
		parent[i] = i
	}
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	edges := triangleEdges(m.Tris)
	for _, e := range edges {
		if e.second < 0 || e.multiple {
			return m
		}
		if m.FaceIDs[e.first] == m.FaceIDs[e.second] {
			a, b := root(e.first), root(e.second)
			if a != b {
				parent[a] = b
			}
		}
	}
	type island struct {
		first      int
		neighbours faceSet
		id         TopoID
	}
	byFace := map[TopoID][]*island{}
	for i, id := range m.FaceIDs {
		if i == parent[i] && id != "" && m.Faces[id].Planar {
			byFace[id] = append(byFace[id], &island{first: i})
		}
	}
	byRoot := map[int]*island{}
	for id, group := range byFace {
		if len(group) < 2 || len(group) > 256 || len(id) > 768 {
			delete(byFace, id)
			continue
		}
		for _, c := range group {
			byRoot[c.first] = c
			c.neighbours = faceSet{}
		}
	}
	if len(byRoot) == 0 {
		return m
	}
	for _, e := range edges {
		a, b := m.FaceIDs[e.first], m.FaceIDs[e.second]
		if a == b {
			continue
		}
		if c := byRoot[root(e.first)]; c != nil {
			c.neighbours[m.boundaryNeighbour(a, b)] = true
		}
		if c := byRoot[root(e.second)]; c != nil {
			c.neighbours[m.boundaryNeighbour(b, a)] = true
		}
	}
	// Reject a provenance label reused for unrelated parallel or opposed faces.
	bad := faceSet{}
	for i, id := range m.FaceIDs {
		if len(byFace[id]) == 0 || bad[id] {
			continue
		}
		sf := m.Faces[id]
		tr := m.Tris[i]
		for _, v := range tr {
			if math.Abs(m.Verts[v].Sub(sf.Origin).Dot(sf.Normal)) > 1e-5 {
				bad[id] = true
			}
		}
	}
	var out *Mesh
	for id, group := range byFace {
		if bad[id] {
			continue
		}
		names := faceSet{}
		var normal Vec3
		for _, c := range group {
			t := m.Tris[c.first]
			v := m.Verts[t[0]]
			n := m.Verts[t[1]].Sub(v).Cross(m.Verts[t[2]].Sub(v)).Unit()
			if len(names) == 0 {
				normal = n
			}
			if n.Dot(normal) < 1-1e-6 || len(c.neighbours) == 0 || c.neighbours[""] {
				break
			}
			hash := sha256.New()
			for _, adj := range slices.Sorted(maps.Keys(c.neighbours)) {
				fmt.Fprintf(hash, "%d:%s", len(adj), adj)
			}
			name := splitFaceID(id, fmt.Sprintf("%s:p%x", tool, hash.Sum(nil)[:12]))
			if _, exists := m.Faces[name]; exists || names[name] {
				break
			}
			names[name] = true
			c.id = name
		}
		// Symmetric or indistinguishable branches remain a single unusable
		// selection. Never silently bind an existing reference to one fragment.
		if len(names) != len(group) {
			for _, c := range group {
				c.id = ""
			}
			continue
		}
		if out == nil {
			copy := *m
			copy.FaceIDs = slices.Clone(m.FaceIDs)
			copy.Faces = maps.Clone(m.Faces)
			out = &copy
		}
		delete(out.Faces, id)
		for _, c := range group {
			sf := m.Faces[id]
			sf.ID, sf.ParentID, sf.SplitBy = c.id, id, tool
			out.Faces[c.id] = sf
		}
	}
	if out == nil {
		return m
	}
	for i := range out.FaceIDs {
		if c := byRoot[root(i)]; c != nil && c.id != "" {
			out.FaceIDs[i] = c.id
		}
	}
	return out
}
