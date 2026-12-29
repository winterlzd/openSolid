package cad

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Keep the boundary frame and spline basis in the persistent name. Interior
// poles and weights may change. The complete current net is still required
// to match each OCCT occurrence, never compared by nearest distance.
func (p splinePatch) supportKey() string {
	if p.u.count > 16 || p.v.count > 16 {
		return ""
	}
	le := binary.LittleEndian
	u := uint32(p.u.count)
	multi := p.u.count > p.u.degree+1 || p.v.count > p.v.degree+1
	if multi {
		u |= 1 << 31
	}
	b := le.AppendUint32(nil, u)
	b = le.AppendUint32(b, uint32(p.v.count))
	for _, pole := range p.poles {
		for _, x := range []float64{pole.p.X, pole.p.Y, pole.p.Z, pole.w} {
			b = le.AppendUint64(b, math.Float64bits(x))
		}
	}
	if multi {
		b = le.AppendUint32(b, uint32(p.u.degree))
		b = le.AppendUint32(b, uint32(p.v.degree))
		for _, axis := range []splineAxis{p.u, p.v} {
			for _, x := range axis.knots {
				b = le.AppendUint64(b, math.Float64bits(x))
			}
		}
	}
	return string(b)
}

func netFrame(net string) string {
	b := []byte(net)
	le := binary.LittleEndian
	u, v := int(le.Uint32(b)&0x7fffffff), int(le.Uint32(b[4:]))
	h := sha256.New()
	h.Write(b[:8])
	h.Write(b[8+32*u*v:])
	for _, i := range []int{0, u - 1, (v - 1) * u, u*v - 1} {
		h.Write(b[8+32*i : 8+32*i+24])
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:12])
}

func orderedNetBranches(net string, verts []Vec3, chains []chainedSegs) []TopoID {
	origin, axis := netDivider(net)
	type span struct {
		lo, hi float64
		i      int
	}
	spans := make([]span, len(chains))
	for i, c := range chains {
		s := span{math.Inf(1), math.Inf(-1), i}
		for _, k := range c.verts {
			x := verts[k].Sub(origin).Dot(axis)
			s.lo = min(s.lo, x)
			s.hi = max(s.hi, x)
		}
		spans[i] = s
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })
	ids := make([]TopoID, len(chains))
	frame := netFrame(net)
	for i, s := range spans {
		if i > 0 && !(s.lo > spans[i-1].hi+1e-6) {
			return nil
		}
		ids[s.i] = TopoID(fmt.Sprintf(".axial%dof%d.%s", i+1, len(chains), frame))
	}
	return ids
}

// A disconnected support cannot be selected as a face. A particular
// intersection can still be identified by its two source supports, the
// neighbouring supports at both ends and its side of the V divider.
// Fold only for naming. The actual request uses one child occurrence.
func (m *MeasurementModel) netBranches() map[TrimEdge]TrimmedReference {
	// Exclude free sheets but retain occurrence indices in the full B-Rep.
	if m.nativeAreas == nil && m.loopArchive != nil && len(m.view.Bodies) == 1 {
		_, parts, _, _, areas, err := m.loopArchive.decodeParts(true)
		if err != nil || len(parts) != int(m.solids) {
			return nil
		}
		graph := *m
		joined := NewMesh()
		for _, part := range parts {
			joined.Append(part.mesh)
		}
		graph.view.nativeBodies = []*Mesh{joined}
		graph.nativeAreas = areas
		m = &graph
	}
	out := map[TrimEdge]TrimmedReference{}
	seen := map[TrimEdge]bool{}
	for i, native := range m.view.nativeBodies {
		if i >= len(m.view.Bodies) || i >= len(m.view.BodyTess) || m.view.BodyTess[i] == nil {
			continue
		}
		src := m.view.Bodies[i]
		nets := map[string][]TopoID{}
		var cylinders []FaceSurface
		for _, g := range m.view.BodyTess[i].FaceGroups {
			if sf := src.Faces[g.ID]; sf.Kind == SurfaceCylinder && sf.ParentID == "" {
				cylinders = append(cylinders, sf)
			}
			if key := src.Faces[g.ID].supportNet; key != "" {
				nets[key] = append(nets[key], g.ID)
			}
		}
		if len(nets) == 0 {
			continue
		}
		names := nativeFaceNames(m.view.BodyTess[i].FaceGroups, src, m.view.BodyTess[i], native, true)
		idx := indexSupports(cylinders)
		folded := *native
		folded.Faces = map[TopoID]FaceSurface{}
		for id, s := range native.Faces {
			if s.Kind == SurfaceCylinder {
				var match TopoID
				hits := 0
				idx.matches(s, func(k int) { hits++; match = cylinders[k].ID })
				if hits == 1 {
					names[id] = match
				}
			}
			if list := nets[s.supportNet]; len(list) == 1 {
				names[id] = list[0]
			}
			if name := names[id]; name != "" {
				logical := src.Faces[name]
				logical.nativeChart = true
				folded.Faces[name] = logical
			} else {
				// Anonymous neighbours cannot reproduce an authored endpoint.
				name = TopoID("unknown/" + string(id))
				names[id] = name
				s.ID = name
				folded.Faces[name] = s
			}
		}
		folded.FaceIDs = make([]TopoID, len(native.FaceIDs))
		for j, id := range native.FaceIDs {
			folded.FaceIDs[j] = names[id]
		}
		type path struct{ a, b Vec3 }
		// Closed edges have an arbitrary tessellation origin. A canonical
		// vertex indexes candidates only. OCCT checks the seam and interior.
		loopKey := func(e EdgeGroup) path {
			p := e.Start
			for _, q := range e.Points {
				if q.X < p.X || q.X == p.X && (q.Y < p.Y || q.Y == p.Y && q.Z < p.Z) {
					p = q
				}
			}
			return path{p, p}
		}
		paths := map[path][]EdgeGroup{}
		for _, e := range native.BuildTessellation("").EdgeGroups {
			if e.Start == e.End {
				k := loopKey(e)
				paths[k] = append(paths[k], e)
				continue
			}
			for _, k := range []path{{e.Start, e.End}, {e.End, e.Start}} {
				paths[k] = append(paths[k], e)
			}
		}
		for _, e := range folded.BuildTessellation("").EdgeGroups {
			if e.Ambiguous || !(strings.Contains(string(e.ID), ".axial") || periodicID(e.ID)) {
				continue
			}
			a, b := e.FaceIDs[0], e.FaceIDs[1]
			if src.Faces[a].supportNet == "" {
				a, b = b, a
			}
			if src.Faces[a].supportNet == "" || src.Faces[b].Kind != SurfaceCylinder {
				continue
			}
			key := TrimEdge{EdgeTopoID: e.ID, FaceTopoID: a}
			if seen[key] {
				delete(out, key)
				continue
			}
			seen[key] = true
			list := paths[path{e.Start, e.End}]
			if windingID(e.ID) {
				list = nil
				for k, edges := range paths {
					if k.a != e.Start {
						continue
					}
					for _, edge := range edges {
						x, y := names[edge.FaceIDs[0]], names[edge.FaceIDs[1]]
						if x == a && y == b || x == b && y == a {
							list = append(list, edge)
						}
					}
				}
			}
			if e.Start == e.End && len(e.Points) > 1 {
				list = paths[loopKey(e)]
			}
			if len(list) != 1 {
				continue
			}
			x, y := list[0].FaceIDs[0], list[0].FaceIDs[1]
			if names[x] != a {
				x, y = y, x
			}
			if names[x] != a || names[y] != b {
				continue
			}
			r := TrimmedReference{Model: m, Kind: 2, Frame: Identity4(), MultiSpan: src.Faces[a].supportNet[3]&128 != 0}
			r.Winding = windingID(e.ID)
			if r.bindFace(0, FaceGroup{kernelID: x, BRepArea: m.nativeAreas[x]}) != nil || r.bindFace(1, FaceGroup{kernelID: y, BRepArea: m.nativeAreas[y]}) != nil || r.addWitness(e) != nil {
				continue
			}
			out[key] = r
		}
	}
	return out
}
