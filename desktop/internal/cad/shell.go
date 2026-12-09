package cad

import (
	"fmt"
	"math"
)

// FaceRef names a planar model face the way SolidWorks' Shell feature names
// the faces it removes: a point on the face and its outward normal. The
// kernel has no persistent face ids yet, so a rebuild matches the face by
// plane instead of by index, and a face that no longer exists fails the
// feature instead of hollowing the wrong side.
type FaceRef struct {
	TopoID TopoID `json:"topoId,omitempty"`
	Point  Vec3   `json:"point"`
	Normal Vec3   `json:"normal"`
}

// PlanarFace is one planar face of a mesh: its plane and how much surface it
// covers. Coplanar triangles are merged, so a box has six faces rather than
// twelve triangles.
type PlanarFace struct {
	Normal Vec3
	W      float64
	Area   float64
	Center Vec3
}

// PlanarFaces groups coplanar triangles into faces, using an angle and an
// offset tolerance scaled to the body so that a rebuilt or boolean-cut body
// still reports the same faces.
func (m *Mesh) PlanarFaces() []PlanarFace {
	if len(m.Tris) == 0 {
		return nil
	}
	diag := m.diagonal()
	cosTol := math.Cos(1.5 * math.Pi / 180)
	distTol := 1e-3 * math.Max(diag, 1)

	type group struct {
		n    Vec3
		w    float64
		area float64
		sum  Vec3 // area-weighted centroid
	}
	var groups []group
	for _, t := range m.Tris {
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		cr := q.Sub(p).Cross(r.Sub(p))
		area := cr.Len() / 2
		if area < 1e-12 {
			continue
		}
		n := cr.Unit()
		w := n.Dot(p)
		centroid := p.Add(q).Add(r).Scale(1.0 / 3.0)
		merged := false
		for i := range groups {
			g := &groups[i]
			if g.n.Dot(n) > cosTol && math.Abs(w-g.w) <= distTol {
				g.area += area
				g.sum = g.sum.Add(centroid.Scale(area))
				merged = true
				break
			}
		}
		if merged {
			continue
		}
		groups = append(groups, group{n: n, w: w, area: area, sum: centroid.Scale(area)})
	}
	out := make([]PlanarFace, 0, len(groups))
	for _, g := range groups {
		if g.area <= 0 {
			continue
		}
		out = append(out, PlanarFace{Normal: g.n, W: g.w, Area: g.area, Center: g.sum.Scale(1 / g.area)})
	}
	return out
}

func (m *Mesh) diagonal() float64 {
	if len(m.Verts) == 0 {
		return 0
	}
	min, max := m.Bounds()
	return max.Sub(min).Len()
}

// ShellMesh hollows a body to a uniform wall thickness, removing the picked
// faces as SolidWorks' Shell does. The current kernel offsets planes, not
// arbitrary surfaces, so the body must be convex; a concave body is refused
// with a reason instead of hollowed incorrectly.
func ShellMesh(body *Mesh, thickness float64, removed []FaceRef) (*Mesh, *Mesh, error) {
	if thickness <= 0 {
		return nil, nil, fmt.Errorf("壁厚必须大于 0")
	}
	if body == nil || len(body.Tris) == 0 {
		return nil, nil, fmt.Errorf("抽壳需要已有实体")
	}
	diag := body.diagonal()
	if diag < 1e-6 {
		return nil, nil, fmt.Errorf("实体尺寸过小，无法抽壳")
	}
	faces := body.PlanarFaces()
	if len(faces) == 0 {
		return nil, nil, fmt.Errorf("实体没有可识别的平面")
	}
	tol := 1e-3 * diag
	if !body.convexAgainst(faces, tol) {
		return nil, nil, fmt.Errorf("抽壳当前只支持凸实体（所选实体存在凹面）")
	}

	// Match every removed face before cutting anything, as detail features
	// do: a half-applied shell is worse than a failed one.
	skip := map[int]bool{}
	for _, ref := range removed {
		n := ref.Normal.Unit()
		if n.Len() < 0.5 {
			return nil, nil, fmt.Errorf("要移除的面没有有效法向")
		}
		matched := false
		for i, f := range faces {
			if !skip[i] && f.Normal.Dot(n) > 0.999 && math.Abs(f.W-n.Dot(ref.Point)) <= tol {
				skip[i] = true
				matched = true
				break
			}
		}
		if !matched {
			return nil, nil, fmt.Errorf("找不到要移除的面，模型可能已改变")
		}
	}

	extent := diag*3 + thickness*2 + 10
	var inner *Mesh
	for i, f := range faces {
		if skip[i] {
			continue
		}
		// Move the face plane inward by the wall thickness; the kept side
		// is the half-space behind it.
		hs := halfSpaceBox(f, f.W-thickness, extent)
		if inner == nil {
			inner = hs
		} else {
			inner = Intersect(inner, hs)
		}
		if inner == nil || len(inner.Tris) == 0 || inner.Volume() < 1e-9 {
			return nil, nil, fmt.Errorf("壁厚 %.2f mm 过大，无法生成抽壳", thickness)
		}
	}
	if inner == nil {
		return nil, nil, fmt.Errorf("没有可用的面可用于抽壳")
	}

	shell := Subtract(body, inner)
	if shell == nil || shell.Volume() < 1e-6 {
		return nil, nil, fmt.Errorf("抽壳后没有实体")
	}
	removedMat := Subtract(body, shell)
	if removedMat == nil {
		removedMat = &Mesh{}
	}
	return shell, removedMat, nil
}

func (m *Mesh) convexAgainst(faces []PlanarFace, tol float64) bool {
	for _, f := range faces {
		for _, v := range m.Verts {
			if f.Normal.Dot(v)-f.W > tol {
				return false
			}
		}
	}
	return true
}

// halfSpaceBox builds a closed box that covers the region behind
// plane (Normal·x ≤ w). CSG intersection needs a closed operand, and the box
// is deliberately larger than the body so the neighbouring face planes are
// the only thing that bound the eroded region.
func halfSpaceBox(f PlanarFace, w, extent float64) *Mesh {
	n := f.Normal.Unit()
	// Perpendicular frame: u × v = n, so (u, v, −n) is left-handed and the
	// box's triangles start inward; Orient() flips them.
	ref := Vec3{1, 0, 0}
	if math.Abs(n.Dot(ref)) > 0.9 {
		ref = Vec3{0, 1, 0}
	}
	u := ref.Sub(n.Scale(ref.Dot(n))).Unit()
	v := n.Cross(u).Unit()
	centre := q5(f.Center, n, w).Sub(n.Scale(extent / 2))
	pt := func(su, sv, sn float64) Vec3 {
		return centre.
			Add(u.Scale(su * extent / 2)).
			Add(v.Scale(sv * extent / 2)).
			Add(n.Scale(sn * extent / 2))
	}
	// Corner order and face winding follow BoxMesh exactly: 0..3 on the
	// lower n face, 4..7 on the upper one, counter-clockwise seen from +n.
	corners := []Vec3{
		pt(-1, -1, -1), pt(1, -1, -1), pt(1, 1, -1), pt(-1, 1, -1),
		pt(-1, -1, 1), pt(1, -1, 1), pt(1, 1, 1), pt(-1, 1, 1),
	}
	m := &Mesh{Verts: corners}
	add := func(a, b, c int) { m.Tris = append(m.Tris, Tri{a, b, c}) }
	// Same corner numbering and topology as BoxMesh: bottom −n², top +n².
	add(0, 2, 1)
	add(0, 3, 2)
	add(4, 5, 6)
	add(4, 6, 7)
	add(0, 1, 5)
	add(0, 5, 4)
	add(1, 2, 6)
	add(1, 6, 5)
	add(2, 3, 7)
	add(2, 7, 6)
	add(3, 0, 4)
	add(3, 4, 7)
	m.Orient()
	return m
}

// q5 returns the point of the plane closest to f.Center after the plane has
// moved so that Normal·x = w.
func q5(centre, n Vec3, w float64) Vec3 {
	return centre.Add(n.Scale(w - n.Dot(centre)))
}

// MirrorMesh reflects a body in a sketch support plane. Reflection flips
// every winding, so the copy is re-oriented before it joins the model.
func MirrorMesh(m *Mesh, plane Plane) *Mesh {
	n := plane.Normal()
	w := n.Dot(plane.Origin)
	out := &Mesh{Verts: make([]Vec3, len(m.Verts)), Tris: make([]Tri, len(m.Tris))}
	for i, p := range m.Verts {
		d := p.Dot(n) - w
		out.Verts[i] = p.Sub(n.Scale(2 * d))
	}
	for i, t := range m.Tris {
		out.Tris[i] = Tri{t[0], t[2], t[1]}
	}
	out.Orient()
	return out
}

// ScaleMesh returns a copy scaled uniformly about a point, as SolidWorks'
// Scale feature scales a body about its centroid or the coordinate origin.
func ScaleMesh(m *Mesh, factor float64, about Vec3) *Mesh {
	out := &Mesh{Verts: make([]Vec3, len(m.Verts)), Tris: make([]Tri, len(m.Tris))}
	for i, p := range m.Verts {
		out.Verts[i] = about.Add(p.Sub(about).Scale(factor))
	}
	copy(out.Tris, m.Tris)
	if factor < 0 {
		out.Orient()
	}
	return out
}
