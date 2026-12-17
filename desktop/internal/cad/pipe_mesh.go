package cad

import (
	"fmt"
	"math"
)

const (
	pipeRingSides     = 64
	pipeArcStepsPerPi = 36
	maxPipeMeshTris   = 200000
)

// pipeMesh sweeps a solid rod (innerRadius == 0) or hollow tube (0 < innerRadius < outerRadius)
// along a validated planar G1 path in sec.plane, producing a watertight, outward-oriented
// triangle mesh with stable per-segment face IDs and analytic FaceSurface metadata.
func pipeMesh(sec surfaceSection, outerRadius, innerRadius float64, id string) (*Mesh, error) {
	if !isFinite(outerRadius) || outerRadius <= surfaceJoinTol {
		return nil, fmt.Errorf("管路外半径必须为有限正数")
	}
	if !isFinite(innerRadius) || innerRadius < 0 {
		return nil, fmt.Errorf("管路内半径不能为负数或非有限值")
	}
	hollow := innerRadius > 0
	tol := pipeClearanceTol(outerRadius)
	if hollow {
		if innerRadius <= surfaceJoinTol {
			return nil, fmt.Errorf("管路内半径过小")
		}
		if innerRadius >= outerRadius-tol {
			return nil, fmt.Errorf("管路内半径 %.6g 必须严格小于外半径 %.6g", innerRadius, outerRadius)
		}
	}

	if sec.approx || len(sec.segs) == 0 {
		return nil, fmt.Errorf("管路路径无效或为空")
	}
	pl := sec.plane
	if !isFiniteVec3(pl.Origin) || !isFiniteVec3(pl.XDir) || !isFiniteVec3(pl.YDir) ||
		math.Abs(pl.XDir.Len()-1) > 1e-7 || math.Abs(pl.YDir.Len()-1) > 1e-7 ||
		math.Abs(pl.XDir.Dot(pl.YDir)) > 1e-7 {
		return nil, fmt.Errorf("管路支撑平面坐标系无效")
	}
	planeNormal := pl.Normal()
	if planeNormal.Len() < 0.5 {
		return nil, fmt.Errorf("管路支撑平面法向退化")
	}

	steps := make([]int, len(sec.segs))
	totalSteps := 0
	for i, seg := range sec.segs {
		if !isFiniteVec2(seg.p0) || !isFiniteVec2(seg.p1) {
			return nil, fmt.Errorf("管路路径第 %d 段端点坐标无效", i)
		}
		switch seg.kind {
		case 0:
			if seg.p0.Dist(seg.p1) <= surfaceJoinTol {
				return nil, fmt.Errorf("管路路径第 %d 段直线长度退化", i)
			}
			steps[i] = 1
		case 1:
			if !isFiniteVec2(seg.center) || !isFinite(seg.radius) || !isFinite(seg.sweep) {
				return nil, fmt.Errorf("管路路径第 %d 段圆弧参数无效", i)
			}
			if seg.radius <= outerRadius+tol {
				return nil, fmt.Errorf("管路路径第 %d 段圆弧半径 %.6g 必须严格大于外半径 %.6g", i, seg.radius, outerRadius)
			}
			absSweep := math.Abs(seg.sweep)
			if absSweep <= 1e-9 {
				return nil, fmt.Errorf("管路路径第 %d 段圆弧扫掠角退化", i)
			}
			n := int(math.Ceil(absSweep*pipeArcStepsPerPi/math.Pi - 1e-10))
			if n < 1 {
				n = 1
			}
			if n > maxPipeMeshTris {
				return nil, fmt.Errorf("管路扫描网格数量超过上限 %d，请简化路径", maxPipeMeshTris)
			}
			steps[i] = n
		default:
			return nil, fmt.Errorf("管路路径第 %d 段包含不支持的曲线类型", i)
		}
		totalSteps += steps[i]
		if totalSteps > maxPipeMeshTris {
			return nil, fmt.Errorf("管路扫描网格数量超过上限 %d，请简化路径", maxPipeMeshTris)
		}
	}

	if err := validatePipeTangency(sec.segs, sec.closed, outerRadius); err != nil {
		return nil, err
	}
	if sec.closed && totalSteps < 3 {
		return nil, fmt.Errorf("闭合管路路径采样不足")
	}

	// Precompute exact triangle and vertex counts to enforce memory limit before allocation.
	wallFactor := 2
	if hollow {
		wallFactor = 4
	}
	capTris := 0
	if !sec.closed {
		if hollow {
			capTris = 4 * pipeRingSides
		} else {
			capTris = 2 * pipeRingSides
		}
	}
	if totalSteps > (maxPipeMeshTris-capTris)/(wallFactor*pipeRingSides) {
		return nil, fmt.Errorf("管路扫描网格数量超过上限 %d，请简化路径", maxPipeMeshTris)
	}
	triCount := totalSteps*wallFactor*pipeRingSides + capTris

	ringCount := totalSteps
	if !sec.closed {
		ringCount = totalSteps + 1
	}
	vertCount := ringCount * pipeRingSides
	if hollow {
		vertCount *= 2
	} else if !sec.closed {
		vertCount += 2
	}

	m := &Mesh{
		Verts:   make([]Vec3, 0, vertCount),
		Tris:    make([]Tri, 0, triCount),
		FaceIDs: make([]TopoID, 0, triCount),
		Faces:   make(map[TopoID]FaceSurface, len(sec.segs)*2+2),
	}

	var cosTab, sinTab [pipeRingSides]float64
	for j := range pipeRingSides {
		ang := 2 * math.Pi * float64(j) / float64(pipeRingSides)
		cosTab[j] = math.Cos(ang)
		sinTab[j] = math.Sin(ang)
	}

	dirToWorld := func(v Vec2) Vec3 {
		return pl.XDir.Scale(v.X).Add(pl.YDir.Scale(v.Y)).Unit()
	}
	avgTangent := func(a, b Vec2) Vec2 {
		s := a.Add(b)
		if s.Len() <= 1e-12 {
			return a.Unit()
		}
		return s.Unit()
	}

	// addRing appends a circular cross-section (outer, plus inner if hollow)
	// orthogonal to tangent t2 in sec.plane, returning the starting vertex indices.
	addRing := func(p2, t2 Vec2) (outerOff, innerOff int) {
		center := pl.ToWorld(p2)
		left := dirToWorld(t2.Perp())
		outerOff = len(m.Verts)
		for j := range pipeRingSides {
			radial := left.Scale(cosTab[j]).Add(planeNormal.Scale(sinTab[j]))
			m.Verts = append(m.Verts, center.Add(radial.Scale(outerRadius)))
		}
		if hollow {
			innerOff = len(m.Verts)
			for j := range pipeRingSides {
				radial := left.Scale(cosTab[j]).Add(planeNormal.Scale(sinTab[j]))
				m.Verts = append(m.Verts, center.Add(radial.Scale(innerRadius)))
			}
		}
		return outerOff, innerOff
	}

	addWallFace := func(prefix string, segIdx int, seg exactSeg, radius float64) TopoID {
		key := seg.sourceID
		if key == "" {
			if sec.circle {
				segIdx = 0
			}
			key = fmt.Sprint(segIdx)
		}
		fid := makeFaceID(id, prefix+":"+key)
		if _, exists := m.Faces[fid]; exists {
			return fid
		}
		sf := FaceSurface{
			ID:        fid,
			FeatureID: id,
			Radius:    radius,
			Planar:    false,
		}
		if seg.kind == 0 {
			t2, _ := exactSegStartTangent(seg)
			sf.Kind = SurfaceCylinder
			sf.Origin = pl.ToWorld(seg.p0)
			sf.Normal = dirToWorld(t2)
		} else {
			sf.Kind = SurfaceTorus
			sf.MajorRadius = seg.radius
			sf.Origin = pl.ToWorld(seg.center)
			sf.Normal = planeNormal
		}
		m.Faces[fid] = sf
		return fid
	}

	connectOuter := func(r0, r1 int, fid TopoID) {
		for j := range pipeRingSides {
			j1 := (j + 1) % pipeRingSides
			a, b := r0+j, r0+j1
			c, d := r1+j1, r1+j
			m.Tris = append(m.Tris, Tri{a, b, c}, Tri{a, c, d})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}
	connectInner := func(r0, r1 int, fid TopoID) {
		for j := range pipeRingSides {
			j1 := (j + 1) % pipeRingSides
			a, b := r0+j, r0+j1
			c, d := r1+j1, r1+j
			m.Tris = append(m.Tris, Tri{a, c, b}, Tri{a, d, c})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}

	nSegs := len(sec.segs)
	startT2, _ := exactSegStartTangent(sec.segs[0])
	ring0T2 := startT2
	if sec.closed {
		endLastT2, _ := exactSegEndTangent(sec.segs[nSegs-1])
		ring0T2 = avgTangent(endLastT2, startT2)
	}

	firstOuter, firstInner := addRing(sec.segs[0].p0, ring0T2)
	prevOuter, prevInner := firstOuter, firstInner

	for k, seg := range sec.segs {
		outerFID := addWallFace("outer", k, seg, outerRadius)
		var innerFID TopoID
		if hollow {
			innerFID = addWallFace("inner", k, seg, innerRadius)
		}

		segSteps := steps[k]
		var startAng float64
		if seg.kind == 1 {
			startAng = seg.startAngle()
		}
		for s := 1; s <= segSteps; s++ {
			var curOuter, curInner int
			if sec.closed && k == nSegs-1 && s == segSteps {
				curOuter, curInner = firstOuter, firstInner
			} else {
				var p2, t2 Vec2
				if s < segSteps {
					ang := startAng + seg.sweep*float64(s)/float64(segSteps)
					rad := V2(math.Cos(ang), math.Sin(ang))
					p2 = seg.center.Add(rad.Scale(seg.radius))
					if seg.sweep > 0 {
						t2 = rad.Perp()
					} else {
						t2 = rad.Perp().Scale(-1)
					}
				} else {
					p2 = seg.p1
					endT2, _ := exactSegEndTangent(seg)
					if !sec.closed && k == nSegs-1 {
						t2 = endT2
					} else {
						nextT2, _ := exactSegStartTangent(sec.segs[(k+1)%nSegs])
						t2 = avgTangent(endT2, nextT2)
					}
				}
				curOuter, curInner = addRing(p2, t2)
			}

			connectOuter(prevOuter, curOuter, outerFID)
			if hollow {
				connectInner(prevInner, curInner, innerFID)
			}
			prevOuter, prevInner = curOuter, curInner
		}
	}

	if !sec.closed {
		startOrigin := pl.ToWorld(sec.segs[0].p0)
		startNormal := dirToWorld(startT2).Scale(-1)
		if sec.endRefs[0] == "" {
			sec.endRefs = [2]string{"cap_start", "cap_end"}
		}
		startCapID := makeFaceID(id, sec.endRefs[0])
		m.Faces[startCapID] = FaceSurface{
			ID:        startCapID,
			FeatureID: id,
			Kind:      SurfacePlane,
			Origin:    startOrigin,
			Normal:    startNormal,
			Planar:    true,
		}

		endT2, _ := exactSegEndTangent(sec.segs[nSegs-1])
		endOrigin := pl.ToWorld(sec.segs[nSegs-1].p1)
		endNormal := dirToWorld(endT2)
		endCapID := makeFaceID(id, sec.endRefs[1])
		m.Faces[endCapID] = FaceSurface{
			ID:        endCapID,
			FeatureID: id,
			Kind:      SurfacePlane,
			Origin:    endOrigin,
			Normal:    endNormal,
			Planar:    true,
		}

		if hollow {
			for j := range pipeRingSides {
				j1 := (j + 1) % pipeRingSides
				oa, ob := firstOuter+j, firstOuter+j1
				ia, ib := firstInner+j, firstInner+j1
				m.Tris = append(m.Tris, Tri{ob, oa, ia}, Tri{ob, ia, ib})
				m.FaceIDs = append(m.FaceIDs, startCapID, startCapID)

				oa, ob = prevOuter+j, prevOuter+j1
				ia, ib = prevInner+j, prevInner+j1
				m.Tris = append(m.Tris, Tri{oa, ob, ib}, Tri{oa, ib, ia})
				m.FaceIDs = append(m.FaceIDs, endCapID, endCapID)
			}
		} else {
			cStart := len(m.Verts)
			m.Verts = append(m.Verts, startOrigin)
			cEnd := len(m.Verts)
			m.Verts = append(m.Verts, endOrigin)
			for j := range pipeRingSides {
				j1 := (j + 1) % pipeRingSides
				m.Tris = append(m.Tris, Tri{cStart, firstOuter + j1, firstOuter + j})
				m.FaceIDs = append(m.FaceIDs, startCapID)

				m.Tris = append(m.Tris, Tri{cEnd, prevOuter + j, prevOuter + j1})
				m.FaceIDs = append(m.FaceIDs, endCapID)
			}
		}
	}

	return m, nil
}
