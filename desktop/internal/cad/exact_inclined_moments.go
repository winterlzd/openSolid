package cad

import "fmt"

// Use the same local origin and orientation as firstMoments. Swapping
// the conic's axes changes the radial coordinate from y to -x.
func (s inclinedSection) secondMoments() (xx, xy, yy float64) {
	if s.conic != nil {
		m := s.conic.moments(false)
		return s.conic.moments(true).yy, m.xy, m.yy
	}
	m := s.rings.localMoments(false)
	return m.xx, m.xy, m.yy
}

// For a column of height h(p)=(gap-g·p)/speed above the section, the
// projected centroid is integral(p h)/integral(h). Affinity then gives
// integral(h²)/(2 integral(h)) = h(centroid)/2. Keep hole moments signed
// until each entire connected region's centre has been calculated.
func inclinedAnchor(f *Feature, s *Sketch) (Vec3, error) {
	limit, sections, err := f.inclinedTool(s)
	if err != nil {
		return Vec3{}, err
	}
	pl := s.Plane
	axis := pl.Normal()
	if f.Reverse {
		axis = axis.Scale(-1)
	}
	g := V2(limit.normal.Dot(pl.XDir), limit.normal.Dot(pl.YDir))
	var ref, sum Vec3
	var total float64
	for i, section := range sections {
		_, volume, err := section.stock(pl, limit)
		if err != nil {
			return Vec3{}, err
		}
		origin, area, m := section.firstMoments()
		xx, xy, yy := section.secondMoments()
		gap := limit.point.Sub(pl.ToWorld(origin)).Dot(limit.normal)
		gm := V2(xx*g.X+xy*g.Y, xy*g.X+yy*g.Y)
		center := m.Scale(gap).Sub(gm).Scale(1 / (area*gap - m.Dot(g)))
		z := (gap - g.Dot(center)) / (2 * limit.speed)
		point := pl.ToWorld(origin.Add(center)).Add(axis.Scale(z))
		if i == 0 {
			ref = point
		}
		sum = sum.Add(point.Sub(ref).Scale(volume))
		total += volume
	}
	point := ref.Add(sum.Scale(1 / total))
	if !isFinite(total) || total <= 0 || !isFiniteVec3(point) {
		return Vec3{}, fmt.Errorf("倾斜终止拉伸的质心无效")
	}
	return point, nil
}
