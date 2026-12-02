package cad

import (
	"fmt"
	"math"
)

// PathPolyline assembles a sketch's open curves into one continuous chain,
// as a sweep path must be. Entities are joined end to end; a path that
// branches or has a gap is refused.
func (s *Sketch) PathPolyline() ([]Vec2, error) {
	var chains [][]Vec2
	for _, e := range s.Entities {
		if e.Construction || e.Kind == EntityPoint {
			continue
		}
		pl := e.Polyline()
		if len(pl) >= 2 {
			chains = append(chains, pl)
		}
	}
	if len(chains) == 0 {
		return nil, fmt.Errorf("路径草图中没有可用曲线")
	}
	used := make([]bool, len(chains))
	chain := append([]Vec2{}, chains[0]...)
	used[0] = true
	const tol = 1e-4
	for {
		last := chain[len(chain)-1]
		joined := false
		for i := range chains {
			if used[i] {
				continue
			}
			c := chains[i]
			if last.Dist(c[0]) < tol {
				chain = append(chain, c[1:]...)
			} else if last.Dist(c[len(c)-1]) < tol {
				chain = append(chain, reverse(c)[1:]...)
			} else {
				continue
			}
			used[i] = true
			joined = true
			break
		}
		if !joined {
			break
		}
	}
	// The first entity may have been a middle segment: prepend chains that
	// connect to its start.
	for {
		first := chain[0]
		joined := false
		for i := range chains {
			if used[i] {
				continue
			}
			c := chains[i]
			if first.Dist(c[len(c)-1]) < tol {
				chain = append(append([]Vec2{}, c...), chain[1:]...)
			} else if first.Dist(c[0]) < tol {
				chain = append(append([]Vec2{}, reverse(c)...), chain[1:]...)
			} else {
				continue
			}
			used[i] = true
			joined = true
			break
		}
		if !joined {
			break
		}
	}
	for i := range chains {
		if !used[i] {
			return nil, fmt.Errorf("扫描路径必须是单条连续曲线（有多余分支）")
		}
	}
	out := []Vec2{chain[0]}
	for _, p := range chain[1:] {
		if p.Dist(out[len(out)-1]) > 1e-6 {
			out = append(out, p)
		}
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("扫描路径太短")
	}
	return out, nil
}

// SweepSketch sweeps a sketch's closed profile along another sketch's path.
// The profile keeps its shape; the frame is carried along the path by the
// smallest rotation, which is how a constant-section sweep behaves.
func SweepSketch(profile, path *Sketch) (*Mesh, error) {
	if profile == nil || path == nil {
		return nil, fmt.Errorf("扫描需要轮廓草图和路径草图")
	}
	regions, err := profile.Region()
	if err != nil {
		return nil, fmt.Errorf("扫描轮廓：%w", err)
	}
	path2, err := path.PathPolyline()
	if err != nil {
		return nil, err
	}
	if path2[0].Dist(path2[len(path2)-1]) < 1e-4 {
		return nil, fmt.Errorf("扫描路径不能闭合（暂不支持环形扫描）")
	}
	world := make([]Vec3, len(path2))
	for i, p := range path2 {
		world[i] = path.Plane.ToWorld(p)
	}
	n := len(world)

	// Tangents on each segment; the last point reuses the final segment.
	tan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		var d Vec3
		if i+1 < n {
			d = world[i+1].Sub(world[i])
		} else {
			d = world[i].Sub(world[i-1])
		}
		d = d.Unit()
		if d.Len() < 0.5 {
			return nil, fmt.Errorf("扫描路径有重合点")
		}
		tan[i] = d
	}

	ref := profile.Plane.XDir
	if math.Abs(ref.Dot(tan[0])) > 0.95 {
		ref = profile.Plane.YDir
	}
	u := ref.Sub(tan[0].Scale(ref.Dot(tan[0]))).Unit()
	if u.Len() < 0.5 {
		return nil, fmt.Errorf("扫描轮廓平面与路径起点方向重合")
	}
	frames := make([][2]Vec3, n)
	frames[0] = [2]Vec3{u, tan[0].Cross(u).Unit()}
	for i := 1; i < n; i++ {
		axis := tan[i-1].Cross(tan[i])
		angle := math.Atan2(axis.Len(), tan[i-1].Dot(tan[i]))
		if axis.Len() > 1e-9 && math.Abs(angle) > 1e-9 {
			u = rotateVec(u, axis.Unit(), angle)
		}
		// Re-orthogonalise against drift.
		u = u.Sub(tan[i].Scale(u.Dot(tan[i]))).Unit()
		frames[i] = [2]Vec3{u, tan[i].Cross(u).Unit()}
	}

	m := &Mesh{}
	for _, reg := range regions {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for _, loop := range loops {
			for i := 0; i+1 < n; i++ {
				for k := range loop {
					kj := (k + 1) % len(loop)
					base := len(m.Verts)
					m.Verts = append(m.Verts,
						sweepPoint(world[i], frames[i], loop[k]),
						sweepPoint(world[i], frames[i], loop[kj]),
						sweepPoint(world[i+1], frames[i+1], loop[kj]),
						sweepPoint(world[i+1], frames[i+1], loop[k]),
					)
					m.Tris = append(m.Tris,
						Tri{base, base + 1, base + 2},
						Tri{base, base + 2, base + 3})
				}
			}
		}
		caps := triangulateLoops(loops)
		for _, t := range caps {
			b := len(m.Verts)
			m.Verts = append(m.Verts,
				sweepPoint(world[n-1], frames[n-1], t[0]),
				sweepPoint(world[n-1], frames[n-1], t[1]),
				sweepPoint(world[n-1], frames[n-1], t[2]))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			b = len(m.Verts)
			m.Verts = append(m.Verts,
				sweepPoint(world[0], frames[0], t[0]),
				sweepPoint(world[0], frames[0], t[2]),
				sweepPoint(world[0], frames[0], t[1]))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("扫描无法生成有效实体")
	}
	return out, nil
}

func sweepPoint(p Vec3, f [2]Vec3, local Vec2) Vec3 {
	return p.Add(f[0].Scale(local.X)).Add(f[1].Scale(local.Y))
}

func rotateVec(v, axis Vec3, angle float64) Vec3 {
	c, s := math.Cos(angle), math.Sin(angle)
	return v.Scale(c).Add(axis.Cross(v).Scale(s)).Add(axis.Scale(axis.Dot(v)).Scale(1 - c))
}

// LoftSketches lofts between closed profiles in order, as SolidWorks' Lofted
// Boss/Base does with two or more sketches. Contours are resampled to the
// same point count so consecutive rings pair up; holes are refused rather
// than lofted into an ambiguous wall.
func LoftSketches(profiles []*Sketch) (*Mesh, error) {
	if len(profiles) < 2 {
		return nil, fmt.Errorf("放样至少需要两个轮廓草图")
	}
	loops := make([][]Vec2, len(profiles))
	maxPoints := 0
	for i, s := range profiles {
		if s == nil {
			return nil, fmt.Errorf("放样缺少草图")
		}
		regions, err := s.Region()
		if err != nil {
			return nil, fmt.Errorf("%s：%w", s.Name, err)
		}
		if len(regions) != 1 {
			return nil, fmt.Errorf("%s 必须只有一个闭合轮廓", s.Name)
		}
		if len(regions[0].Holes) > 0 {
			return nil, fmt.Errorf("放样暂不支持带孔的轮廓（%s）", s.Name)
		}
		loops[i] = regions[0].Outer
		if len(loops[i]) > maxPoints {
			maxPoints = len(loops[i])
		}
	}
	if maxPoints < 3 {
		return nil, fmt.Errorf("放样轮廓点数不足")
	}
	for i := range loops {
		loops[i] = resampleLoop(loops[i], maxPoints)
	}

	m := &Mesh{}
	rings := make([][]Vec3, len(profiles))
	for i, s := range profiles {
		rings[i] = make([]Vec3, len(loops[i]))
		for k, p := range loops[i] {
			rings[i][k] = s.Plane.ToWorld(p)
		}
	}
	for i := 0; i+1 < len(rings); i++ {
		for k := range rings[i] {
			kj := (k + 1) % len(rings[i])
			base := len(m.Verts)
			m.Verts = append(m.Verts, rings[i][k], rings[i][kj], rings[i+1][kj], rings[i+1][k])
			m.Tris = append(m.Tris,
				Tri{base, base + 1, base + 2},
				Tri{base, base + 2, base + 3})
		}
	}
	// Caps: the last profile faces along its plane's normal, the first
	// faces opposite.
	capsLast := triangulateLoops([][]Vec2{loops[len(loops)-1]})
	for _, t := range capsLast {
		b := len(m.Verts)
		m.Verts = append(m.Verts,
			profiles[len(profiles)-1].Plane.ToWorld(t[0]),
			profiles[len(profiles)-1].Plane.ToWorld(t[1]),
			profiles[len(profiles)-1].Plane.ToWorld(t[2]))
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
	}
	capsFirst := triangulateLoops([][]Vec2{loops[0]})
	for _, t := range capsFirst {
		b := len(m.Verts)
		m.Verts = append(m.Verts,
			profiles[0].Plane.ToWorld(t[0]),
			profiles[0].Plane.ToWorld(t[2]),
			profiles[0].Plane.ToWorld(t[1]))
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
	}
	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("放样无法生成有效实体")
	}
	return out, nil
}

// resampleLoop redistributes a closed loop's vertices evenly by arc length
// without changing its shape, so two profiles with different entity counts
// can be lofted ring to ring.
func resampleLoop(loop []Vec2, count int) []Vec2 {
	if len(loop) == count || len(loop) < 3 {
		return loop
	}
	if count < 3 {
		return loop
	}
	perimeter := 0.0
	lengths := make([]float64, len(loop))
	for i := range loop {
		j := (i + 1) % len(loop)
		lengths[i] = loop[i].Dist(loop[j])
		perimeter += lengths[i]
	}
	if perimeter < 1e-9 {
		return loop
	}
	out := make([]Vec2, count)
	seg, travelled := 0, 0.0
	step := perimeter / float64(count)
	for i := 0; i < count; i++ {
		target := float64(i) * step
		for seg < len(loop) {
			if travelled+lengths[seg] >= target-1e-9 {
				break
			}
			travelled += lengths[seg]
			seg++
			if seg >= len(loop) {
				seg = 0
				travelled = 0
				break
			}
		}
		if seg >= len(loop) {
			seg = 0
			travelled = 0
		}
		frac := 1.0
		if lengths[seg] > 1e-12 {
			frac = (target - travelled) / lengths[seg]
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
		}
		a, b := loop[seg], loop[(seg+1)%len(loop)]
		out[i] = a.Add(b.Sub(a).Scale(frac))
	}
	return out
}
