// Package studio renders still images from a frozen CAD display scene. It has
// no window, GPU or document dependencies beyond the read-only geometry types.
package studio

import (
	"context"
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type vec = cad.Vec3

// Object instances may share one immutable geometry buffer across many poses.
type Object struct {
	ID            string
	Geometry      *cad.Tessellation
	Pose          cad.Pose
	Material      cad.MaterialSpec
	UseFaceColors bool
}

type ray struct{ origin, dir, inv vec }

func newRay(origin, d vec) ray {
	// Keep a ray parallel to a slab on its boundary, even for a flat surface.
	inv := func(x float64) float64 {
		if x == 0 {
			return 1e100
		}
		return 1 / x
	}
	return ray{origin, d, cad.V3(inv(d.X), inv(d.Y), inv(d.Z))}
}

type box struct{ lo, hi vec }

func emptyBox() box {
	p := cad.V3(1e100, 1e100, 1e100)
	return box{p, p.Scale(-1)}
}

func (b *box) add(p vec) {
	b.lo = cad.V3(min(b.lo.X, p.X), min(b.lo.Y, p.Y), min(b.lo.Z, p.Z))
	b.hi = cad.V3(max(b.hi.X, p.X), max(b.hi.Y, p.Y), max(b.hi.Z, p.Z))
}

func (b box) corner(i int) vec {
	p := b.lo
	if i&1 != 0 {
		p.X = b.hi.X
	}
	if i&2 != 0 {
		p.Y = b.hi.Y
	}
	if i&4 != 0 {
		p.Z = b.hi.Z
	}
	return p
}

func (b box) intersects(r ray, limit float64) bool {
	a, bx := (b.lo.X-r.origin.X)*r.inv.X, (b.hi.X-r.origin.X)*r.inv.X
	c, d := (b.lo.Y-r.origin.Y)*r.inv.Y, (b.hi.Y-r.origin.Y)*r.inv.Y
	e, f := (b.lo.Z-r.origin.Z)*r.inv.Z, (b.hi.Z-r.origin.Z)*r.inv.Z
	return max(0, min(a, bx), min(c, d), min(e, f)) <= min(limit, max(a, bx), max(c, d), max(e, f))
}

type node struct {
	box
	start, end  int
	left, right *node
	axis        int
}

type hierarchy struct {
	root  *node
	order []int
}

func axis(v vec, i int) float64 {
	if i == 0 {
		return v.X
	}
	if i == 1 {
		return v.Y
	}
	return v.Z
}

// Split spatially, with a balanced fallback for coincident centroids. The
// scene and each unique local mesh have their own acceleration structure.
func buildTree(ctx context.Context, bounds []box, leaf int) (hierarchy, error) {
	order := make([]int, len(bounds))
	for i := range order {
		order[i] = i
	}
	var split func(int, int, int) *node
	split = func(start, end, depth int) *node {
		if ctx.Err() != nil {
			return nil
		}
		n := &node{box: emptyBox(), start: start, end: end}
		for _, i := range order[start:end] {
			n.add(bounds[i].lo)
			n.add(bounds[i].hi)
		}
		if end-start <= leaf {
			return n
		}
		size := n.hi.Sub(n.lo)
		if size.Y > size.X {
			n.axis = 1
		}
		if size.Z > axis(size, n.axis) {
			n.axis = 2
		}
		pivot := axis(n.lo.Add(n.hi), n.axis)
		mid := start
		for j := start; j < end; j++ {
			b := bounds[order[j]]
			if axis(b.lo.Add(b.hi), n.axis) < pivot {
				order[mid], order[j] = order[j], order[mid]
				mid++
			}
		}
		if mid == start || mid == end || depth > 32 {
			mid = (start + end) / 2
		}
		n.left = split(start, mid, depth+1)
		n.right = split(mid, end, depth+1)
		return n
	}
	root := split(0, len(order), 0)
	return hierarchy{root, order}, ctx.Err()
}

func vector(data []float64, i int) vec { return cad.V3(data[i], data[i+1], data[i+2]) }

type mesh struct {
	hierarchy
	geometry *cad.Tessellation
	colors   []uint32
	palette  []vec
}

// Face ranges are in the original triangle order, independent of the tree's
// traversal permutation. Keep the color table shared across part instances.
func (m *mesh) collectColors() {
	for _, f := range m.geometry.FaceGroups {
		if f.Color == "" || f.TriStart < 0 || f.TriCount <= 0 || f.TriStart > len(m.order)-f.TriCount {
			continue
		}
		c, ok := parseColor(f.Color)
		if !ok {
			continue
		}
		if m.colors == nil {
			m.colors = make([]uint32, len(m.order))
		}
		m.palette = append(m.palette, c)
		for i := range f.TriCount {
			m.colors[f.TriStart+i] = uint32(len(m.palette))
		}
	}
}

type instance struct {
	*mesh
	pose, inverse cad.Pose
	surface       finish
	group         uint32
	faceColors    bool
}
type scene struct {
	hierarchy
	objects       []instance
	epsilon, size float64
}

func makeScene(ctx context.Context, objects []Object, o Options) (*scene, error) {
	s := &scene{}
	cache := map[*cad.Tessellation]*mesh{}
	var bounds []box
	for _, obj := range objects {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if obj.Geometry == nil || o.Only != "" && obj.ID != o.Only {
			continue
		}
		g := obj.Geometry
		if len(g.Positions) == 0 || len(g.Positions)%9 != 0 {
			continue
		}
		m := cache[g]
		if m == nil {
			triangles := make([]box, len(g.Positions)/9)
			for i := range triangles {
				if i%4096 == 0 && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				b := emptyBox()
				for j := 0; j < 9; j += 3 {
					b.add(vector(g.Positions, i*9+j))
				}
				triangles[i] = b
			}
			tree, err := buildTree(ctx, triangles, 6)
			if err != nil {
				return nil, err
			}
			m = &mesh{hierarchy: tree, geometry: g}
			m.collectColors()
			cache[g] = m
		}
		pose := obj.Pose.Normalized()
		b := emptyBox()
		for i := range 8 {
			b.add(pose.TransformPoint(m.root.corner(i)))
		}
		bounds = append(bounds, b)
		material := obj.Material
		faceColors := obj.UseFaceColors && m.colors != nil
		if override, ok := o.Appearances[obj.ID]; ok {
			material = override
			faceColors = false
		} else if all, ok := o.Appearances[""]; ok {
			material = all
			faceColors = false
		}
		s.objects = append(s.objects, instance{mesh: m, pose: pose, inverse: pose.Inverse(), surface: makeFinish(material), group: uint32(len(s.objects) + 1), faceColors: faceColors})
	}
	if len(bounds) == 0 {
		return nil, fmt.Errorf("没有可渲染的可见实体或曲面")
	}
	tree, err := buildTree(ctx, bounds, 2)
	if err != nil {
		return nil, err
	}
	s.hierarchy = tree
	s.size = s.root.hi.Sub(s.root.lo).Len()
	if s.size < 1e-9 || math.IsNaN(s.size) || math.IsInf(s.size, 0) {
		return nil, fmt.Errorf("渲染范围无效")
	}
	s.epsilon = s.size * 1e-7
	return s, nil
}

type hit struct {
	distance, u, v float64
	index          int
	obj            *instance
}

func (h hit) normals() (vec, vec) {
	g, i := h.obj.geometry, h.index
	a := vector(g.Positions, i)
	face := h.obj.pose.TransformDir(vector(g.Positions, i+3).Sub(a).Cross(vector(g.Positions, i+6).Sub(a)).Unit())
	if len(g.Normals) == len(g.Positions) {
		n := vector(g.Normals, i).Scale(1 - h.u - h.v).Add(vector(g.Normals, i+3).Scale(h.u)).Add(vector(g.Normals, i+6).Scale(h.v))
		n = h.obj.pose.TransformDir(n.Unit())
		if n.Dot(face) > .3 {
			return face, n
		}
	}
	return face, face
}

func (s *scene) intersect(r ray, limit float64, anyHit bool) hit {
	h := hit{distance: limit}
	s.walk(s.root, r, nil, &h, anyHit)
	return h
}

func (s *scene) walk(n *node, r ray, obj *instance, best *hit, anyHit bool) {
	if !n.intersects(r, best.distance) {
		return
	}
	if n.left != nil {
		a, b := n.left, n.right
		if axis(r.dir, n.axis) < 0 {
			a, b = b, a
		}
		s.walk(a, r, obj, best, anyHit)
		if !anyHit || best.obj == nil {
			s.walk(b, r, obj, best, anyHit)
		}
		return
	}
	if obj == nil {
		for _, i := range s.order[n.start:n.end] {
			inst := &s.objects[i]
			local := newRay(inst.inverse.TransformPoint(r.origin), inst.inverse.TransformDir(r.dir))
			s.walk(inst.root, local, inst, best, anyHit)
			if anyHit && best.obj != nil {
				return
			}
		}
		return
	}
	p := obj.geometry.Positions
	for _, id := range obj.order[n.start:n.end] {
		i := id * 9
		a := vector(p, i)
		e1, e2 := vector(p, i+3).Sub(a), vector(p, i+6).Sub(a)
		q := r.dir.Cross(e2)
		det := e1.Dot(q)
		if math.Abs(det) < 1e-16 {
			continue
		}
		v0 := r.origin.Sub(a)
		u := v0.Dot(q) / det
		if u < 0 || u > 1 {
			continue
		}
		cross := v0.Cross(e1)
		v := r.dir.Dot(cross) / det
		if v < 0 || u+v > 1 {
			continue
		}
		d := e2.Dot(cross) / det
		if d > s.epsilon && d < best.distance {
			*best = hit{d, u, v, i, obj}
			if anyHit {
				return
			}
		}
	}
}
