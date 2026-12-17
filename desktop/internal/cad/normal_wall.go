package cad

import (
	"fmt"
	"math"
)

// ExactNormalWall uses the untrimmed NURBS surface itself as the basis
// of the two offset faces. The old analytic section sweeps use a
// different convention and keep their original document format.
func (d *Document) ExactNormalWall(f *Feature) bool {
	if f == nil || f.Kind != FeatThicken {
		return false
	}
	id := f.SourceFeature
	for range len(d.Features) + 1 {
		src := d.Feature(id)
		if src == nil {
			return false
		}
		switch src.Kind {
		case FeatSurfaceExtend, FeatSurfaceOffset:
			id = src.SourceFeature
		case FeatSurfaceUntrim:
			prev, err := d.restoredSheet(src)
			if err != nil {
				return false
			}
			id = prev
		case FeatSurfaceNurbs, FeatSurfaceBlend, FeatSurfaceBoundary:
			return true
		case FeatSurfaceLoft:
			return src.naturalLoft()
		default:
			return false
		}
	}
	return false
}

// NormalWallReport describes the tool, before a possible Boolean merge.
// MinSampleScale is a diagnostic at the quadrature sites, not a bound.
type NormalWallReport struct {
	Start          float64 `json:"start"`
	End            float64 `json:"end"`
	SourceArea     float64 `json:"sourceArea"`
	IntegralVolume float64 `json:"integralVolume"`
	MinSampleScale float64 `json:"minSampleScale"`
}

func (d *Document) normalWallSource(f *Feature, b *BuildResult) (sheetDefinition, *SurfaceBody, error) {
	var empty sheetDefinition
	if !d.RequireExact {
		return empty, nil, fmt.Errorf("NURBS 法向加厚需要先启用严格 B-Rep")
	}
	if err := f.validateThicken(); err != nil {
		return empty, nil, err
	}
	src := b.Surface(f.SourceFeature)
	if src == nil || src.ApproxInput || src.ConsumedBy != "" && src.ConsumedBy != f.ID {
		return empty, nil, fmt.Errorf("请选择未剪裁且未被消耗的 NURBS 曲面")
	}
	def, err := d.changedSheet(f.SourceFeature)
	if err != nil || def.spline == nil {
		return empty, nil, fmt.Errorf("精确法向加厚要求未剪裁的单片样条曲面")
	}
	return def, src, nil
}

func (d *Document) normalWallMesh(f *Feature, b *BuildResult) (*Mesh, error) {
	def, src, err := d.normalWallSource(f, b)
	if err != nil {
		return nil, err
	}
	lo, hi := 0., f.Thickness
	if f.Midplane {
		lo, hi = -hi/2, hi/2
	} else if f.Reverse {
		lo, hi = -hi, 0
	}
	p := def.spline
	lo += def.offset
	hi += def.offset
	if math.Abs(lo) > 1e7 || math.Abs(hi) > 1e7 {
		return nil, fmt.Errorf("累计偏移与壁厚超出建模范围")
	}
	report, err := p.checkWallFrom(lo, hi, def.offset)
	if err != nil {
		return nil, err
	}
	m, err := p.normalWallPreview(f.ID, lo, hi)
	if err != nil {
		return nil, err
	}
	// Public distances refer to the selected sheet, not the original
	// control surface. UV inspection already includes the sheet offset.
	report.Start -= def.offset
	report.End -= def.offset
	src.NormalWall = &report
	return m, nil
}

func (d *Document) exactNormalWall(f *Feature, b *BuildResult) (ExactStep, error) {
	def, src, err := d.normalWallSource(f, b)
	if err != nil {
		return ExactStep{}, err
	}
	if src.NormalWall == nil || src.ConsumedBy != f.ID {
		return ExactStep{}, fmt.Errorf("缺少法向加厚验证结果")
	}
	data, err := encodeSplineSheet([]splinePatch{*def.spline}, 1, 0)
	if err != nil {
		return ExactStep{}, err
	}
	data[0], data[1], data[2], data[3] = f.solidMode(), f.Thickness, 0, src.NormalWall.IntegralVolume
	if f.Reverse {
		data[1] = -data[1]
	}
	if f.Midplane {
		data[2] = 1
	}
	if def.offset != 0 {
		// Mode 2 stores the absolute lower normal parameter after the
		// basis patch, so chained offsets are never approximated twice.
		data[1], data[2] = f.Thickness, 2
		data = append(data, src.NormalWall.Start+def.offset)
	}
	return ExactStep{Kind: exactNormalWall, Values: data}, nil
}

func (p splinePatch) checkNormalWall(lo, hi float64) (NormalWallReport, error) {
	return p.checkWallFrom(lo, hi, 0)
}

func (p splinePatch) checkWallFrom(lo, hi, source float64) (NormalWallReport, error) {
	out := NormalWallReport{Start: lo, End: hi, MinSampleScale: 1}
	u, err := wallKnots(p.u)
	if err != nil {
		return out, err
	}
	v, err := wallKnots(p.v)
	if err != nil {
		return out, err
	}
	if (len(u)-1)*(len(v)-1) > 64 {
		return out, fmt.Errorf("法向加厚最多支持 64 个节点区间组合")
	}
	budget, quadrature := 32768, 512
	for j, v1 := range v[1:] {
		for i, u1 := range u[1:] {
			box := wallRect{u[i], u1, v[j], v1}
			if err := p.integrateWall(&out, box, &quadrature, source); err != nil {
				return out, err
			}
			ps := p.wallBox(u[i], u1, v[j], v1)
			if !wallSubdivision(ps, p.u.degree+1, 0, &budget, lo, hi) {
				return out, fmt.Errorf("无法排除第 (%d,%d) 个参数区间内的法向折叠，请减小厚度或调整曲率", i+1, j+1)
			}
		}
	}
	if !isFinite(out.IntegralVolume) || !(out.IntegralVolume > 1e-9) {
		return out, fmt.Errorf("加厚体积积分无效")
	}
	return out, nil
}

type wallRect struct{ u0, u1, v0, v1 float64 }

// Integrate the Jacobian through the thickness exactly in z and using
// adaptive tensor Gauss rules in (u,v). This independent volume both
// checks the worker and makes detached tool inspection meaningful.
func (p splinePatch) integrateWall(out *NormalWallReport, r wallRect, budget *int, source float64) error {
	if *budget <= 0 {
		return fmt.Errorf("法向加厚体积积分未收敛，请简化控制网或调整权重")
	}
	*budget--
	area, volume, err := p.wallRule(out, r, gauss16Positive[:], source)
	if err != nil {
		return err
	}
	a, b, err := p.wallRule(out, r, gauss8Positive[:], source)
	if err != nil {
		return err
	}
	if math.Abs(area-a) <= max(1e-10, area*1e-8) && math.Abs(volume-b) <= max(1e-10, volume*1e-8) {
		out.SourceArea += area
		out.IntegralVolume += volume
		return nil
	}
	u, v := (r.u0+r.u1)*.5, (r.v0+r.v1)*.5
	for _, q := range []wallRect{{r.u0, u, r.v0, v}, {u, r.u1, r.v0, v}, {r.u0, u, v, r.v1}, {u, r.u1, v, r.v1}} {
		if err := p.integrateWall(out, q, budget, source); err != nil {
			return err
		}
	}
	return nil
}

func (p splinePatch) wallRule(out *NormalWallReport, r wallRect, rule [][2]float64, source float64) (float64, float64, error) {
	lo, hi := out.Start, out.End
	c := (hi*hi + hi*lo + lo*lo) / 3
	var area, volume float64
	for _, i := range rule {
		for _, x := range [2]float64{-i[0], i[0]} {
			u := r.u0 + (r.u1-r.u0)*(1+x)*.5
			for _, j := range rule {
				for _, y := range [2]float64{-j[0], j[0]} {
					v := r.v0 + (r.v1-r.v0)*(1+y)*.5
					q, err := p.at(u, v)
					if err != nil {
						return 0, 0, err
					}
					h, k := q.Mean, q.Gaussian
					d := math.Sqrt(max(0, h*h-k))
					scale := 1 - max(hi*(h+d), lo*(h-d))
					if !(scale > 1e-7) {
						return 0, 0, fmt.Errorf("厚度超过局部曲率限制，法向偏移在 U=%.5g V=%.5g 附近折叠", u, v)
					}
					out.MinSampleScale = min(out.MinSampleScale, scale)
					da := q.DU.Cross(q.DV).Len() * i[1] * j[1] * (r.u1 - r.u0) * (r.v1 - r.v0) * .25
					area += da * (1 - 2*source*h + source*source*k)
					volume += da * (hi - lo) * (1 - (hi+lo)*h + c*k)
				}
			}
		}
	}
	return area, volume, nil
}

// The disposable preview evaluates the analytic normals at the parameter
// grid, even when the source had a different tessellation. Six faces
// have independent semantic keys. Never derive the B-Rep from this mesh.
func (p splinePatch) normalWallPreview(id string, lo, hi float64) (*Mesh, error) {
	us, vs := p.u.samples(), p.v.samples()
	n, m := len(us), len(vs)
	top := n * m
	mesh := NewMesh()
	mesh.Faces = make(map[TopoID]FaceSurface, 6)
	mesh.Verts = make([]Vec3, 2*top)
	for j, v := range vs {
		for i, u := range us {
			q, err := p.at(u, v)
			if err != nil {
				return nil, err
			}
			k := j*n + i
			mesh.Verts[k], mesh.Verts[top+k] = q.Point.Add(q.Normal.Scale(lo)), q.Point.Add(q.Normal.Scale(hi))
		}
	}
	face := func(key string, anchor int) TopoID {
		fid := makeFaceID(id, "wall-"+key)
		mesh.Faces[fid] = FaceSurface{ID: fid, FeatureID: id, Kind: SurfaceGeneral, Origin: mesh.Verts[anchor]}
		return fid
	}
	quad := func(fid TopoID, a, b, c, d int) {
		mesh.Tris = append(mesh.Tris, Tri{a, b, c}, Tri{a, c, d})
		mesh.FaceIDs = append(mesh.FaceIDs, fid, fid)
	}
	lower, upper := face("lower", 0), face("upper", top)
	for j := 0; j < m-1; j++ {
		for i := 0; i < n-1; i++ {
			k := j*n + i
			quad(lower, k, k+n, k+n+1, k+1)
			k += top
			quad(upper, k, k+1, k+n+1, k+n)
		}
	}
	side := func(key string, start, step, count int) {
		fid := face(key, start)
		for i := 0; i < count-1; i++ {
			a, b := start+i*step, start+(i+1)*step
			quad(fid, a, b, b+top, a+top)
		}
	}
	side("v0", 0, 1, n)
	side("u1", n-1, n, m)
	side("v1", top-1, -1, n)
	side("u0", top-n, -n, m)
	if !(mesh.SignedVolume() > 1e-9) {
		return nil, fmt.Errorf("法向加厚显示网格未形成正体积")
	}
	if check := CheckGeometry([]*Mesh{mesh}); !check.Valid {
		return nil, fmt.Errorf("法向加厚未能封闭，%s", check.Summary)
	}
	return mesh, nil
}
