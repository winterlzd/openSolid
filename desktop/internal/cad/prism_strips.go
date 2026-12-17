package cad

import (
	"fmt"
	"math"
)

// prismStrips builds all walls from indexed rings. A joint uses the same
// vertex indices in both strips, even between a flat wall and a curved wall.
type prismStrips struct {
	*Mesh
	p *smoothPrism
}

func (p *smoothPrism) strips() prismStrips {
	return prismStrips{&Mesh{Faces: map[TopoID]FaceSurface{}}, p}
}

func (s prismStrips) ring(z, shift float64) int {
	first := len(s.Verts)
	for _, pt := range s.p.points {
		q := pt.base.Add(pt.normal.Scale(shift)).Add(s.p.axis.Scale(z))
		s.Verts = append(s.Verts, q)
	}
	return first
}

func (s prismStrips) strip(a, b int, face func(rimPoint) FaceSurface) {
	for i, pt := range s.p.points {
		j := (i + 1) % len(s.p.points)
		sf := face(pt)
		s.Faces[sf.ID] = sf
		s.Tris = append(s.Tris, Tri{a + i, a + j, b + j}, Tri{a + i, b + j, b + i})
		s.FaceIDs = append(s.FaceIDs, sf.ID, sf.ID)
	}
}

func (s prismStrips) cap(ring int, face FaceSurface) {
	var c Vec3
	n := len(s.p.points)
	for i := 0; i < n; i++ {
		c = c.Add(s.Verts[ring+i])
	}
	c = c.Scale(1 / float64(n))
	face.Origin = c
	s.Faces[face.ID] = face
	center := len(s.Verts)
	s.Verts = append(s.Verts, c)
	for i := 0; i < n; i++ {
		a, b := ring+i, ring+(i+1)%n
		if face.Normal.Dot(s.p.axis) < 0 {
			a, b = b, a
		}
		s.Tris = append(s.Tris, Tri{center, a, b})
		s.FaceIDs = append(s.FaceIDs, face.ID)
	}
}

func (s prismStrips) check() error {
	if s.SignedVolume() < 1e-8 {
		return fmt.Errorf("封闭轮廓偏移发生翻转")
	}
	for _, edge := range s.edges() {
		if len(edge.Faces) != 2 {
			return fmt.Errorf("轮廓存在开边或相交面")
		}
	}
	return nil
}

func wallAt(shift float64, innerID string) func(rimPoint) FaceSurface {
	return func(pt rimPoint) FaceSurface {
		sf := pt.wall
		if sf.Planar {
			sf.Origin = sf.Origin.Add(sf.Normal.Scale(shift))
		} else {
			sf.Radius += shift
		}
		if innerID != "" {
			sf.ID = makeShellInnerFaceID(innerID, sf.ID)
			sf.FeatureID = innerID
			if sf.Planar {
				sf.Normal = sf.Normal.Scale(-1)
			}
		}
		return sf
	}
}

// Hollow a matched smooth prism while retaining all source wall IDs on
// the exterior, and one separate persistent ID for each inner wall.
func (p *smoothPrism) hollow(f *Feature, openTop, openBottom bool) (*Mesh, *Mesh, error) {
	t := f.Thickness
	if !isFinite(t) || t <= 0 {
		return nil, nil, fmt.Errorf("壁厚必须大于 0")
	}
	outer, inner := 0., -t
	if f.ShellOutward {
		outer, inner = t, 0
	}
	if err := p.checkInset(-inner); err != nil {
		return nil, nil, err
	}
	end := func(shift float64) (float64, float64) {
		low, high := -shift, p.height+shift
		if openBottom {
			low = 0
		}
		if openTop {
			high = p.height
		}
		return low, high
	}
	a, b := end(outer)
	c, d := end(inner)
	if d-c <= 1e-6 {
		return nil, nil, fmt.Errorf("壁厚 %.4g mm 过大，内腔已消失", t)
	}
	m := p.strips()
	bot, top := m.ring(a, outer), m.ring(b, outer)
	ib, it := m.ring(c, inner), m.ring(d, inner)
	m.strip(bot, top, wallAt(outer, ""))
	m.strip(it, ib, wallAt(inner, f.ID))
	closeEnd := func(o, i int, src FaceSurface, open, upper bool) {
		if open {
			if !upper {
				o, i = i, o
			}
			m.strip(o, i, func(rimPoint) FaceSurface { return src })
			return
		}
		m.cap(o, src)
		src.ID = makeShellInnerFaceID(f.ID, src.ID)
		src.FeatureID = f.ID
		src.Normal = src.Normal.Scale(-1)
		m.cap(i, src)
	}
	closeEnd(bot, ib, p.bottom, openBottom, false)
	closeEnd(top, it, p.top, openTop, true)
	if err := m.check(); err != nil {
		return nil, nil, err
	}
	removed := p.strips()
	if !f.ShellOutward {
		a, b := removed.ring(c, inner), removed.ring(d, inner)
		removed.strip(a, b, wallAt(inner, ""))
		removed.cap(a, p.bottom)
		removed.cap(b, p.top)
	}
	return m.Mesh, removed.Mesh, nil
}

// Build a full tangent rim by moving a common cross-section around its
// axis. Build the removed ring from the same stations for history patterns.
func (p *smoothPrism) roundRim(f *Feature, inset, drop float64) (*Mesh, *Mesh, error) {
	if err := p.checkInset(inset); err != nil {
		return nil, nil, err
	}
	if drop >= p.height-1e-6 {
		return nil, nil, fmt.Errorf("修饰尺寸超过相邻侧壁高度")
	}
	s, tool := p.strips(), p.strips()
	bottom, low := s.ring(0, 0), s.ring(p.height-drop, 0)
	s.cap(bottom, p.bottom)
	s.strip(bottom, low, wallAt(0, ""))
	first, outer := tool.ring(p.height-drop, 0), tool.ring(p.height, 0)
	tool.strip(first, outer, wallAt(0, ""))
	steps := 1
	if f.Kind == FeatFillet {
		steps = 16
	}
	face := func(pt rimPoint) FaceSurface {
		sf := FaceSurface{ID: makeFaceID(f.ID, "rim:"+string(pt.edge)), FeatureID: f.ID}
		origin := pt.base.Add(p.axis.Scale(p.height - drop))
		if f.Kind == FeatFillet {
			sf.Radius = inset
			if pt.wall.Planar {
				sf.Kind = SurfaceCylinder
				sf.Normal = p.axis.Cross(pt.normal).Unit()
				sf.Origin = origin.Sub(pt.normal.Scale(inset))
			} else {
				sf.Kind = SurfaceTorus
				sf.Normal = p.axis
				sf.Origin = pt.wall.Origin.Add(p.axis.Scale(origin.Sub(pt.wall.Origin).Dot(p.axis)))
				sf.MajorRadius = origin.Sub(pt.normal.Scale(inset)).Dist(sf.Origin)
			}
		} else if pt.wall.Planar {
			sf.Kind, sf.Planar = SurfacePlane, true
			sf.Origin = origin
			sf.Normal = pt.normal.Scale(drop).Add(p.axis.Scale(inset)).Unit()
		} else {
			sf.Kind = SurfaceCone
			sf.Normal = p.axis
			sf.HalfAngle = math.Copysign(math.Atan2(inset, drop), pt.normal.Dot(origin.Sub(pt.wall.Origin)))
			sf.Radius = pt.wall.Radius
			sf.Origin = pt.wall.Origin.Add(p.axis.Scale(origin.Sub(pt.wall.Origin).Dot(p.axis)))
		}
		return sf
	}
	for k := 1; k <= steps; k++ {
		t := math.Pi * .5 * float64(k) / float64(steps)
		z, x := p.height-drop+drop*math.Sin(t), inset*(math.Cos(t)-1)
		next, tNext := s.ring(z, x), tool.ring(z, x)
		s.strip(low, next, face)
		tool.strip(tNext, first, face)
		low, first = next, tNext
	}
	s.cap(low, p.top)
	tool.strip(outer, first, func(rimPoint) FaceSurface { return p.top })
	if err := s.check(); err != nil {
		return nil, nil, err
	}
	if err := tool.check(); err != nil {
		return nil, nil, err
	}
	return s.Mesh, tool.Mesh, nil
}
