package cad

import (
	"fmt"
	"math"
)

const exactFaceImprint int32 = 31

// For projection the frame belongs to the source sketch. For embossing it
// is a locator on the target surface. In the cylindrical case X is the
// zero-angle radial direction and the sketch abscissa is arc length in mm.
const (
	imprintClosed = iota
	imprintOpen
	planeEmboss
	planeDeboss
	cylinderScribe
	cylinderEmboss
	cylinderDeboss
)

func imprintStep(sk *Sketch, frame Plane, mode int, thickness, radius float64, faces []FaceRef) (ExactStep, error) {
	var empty ExactStep
	if len(faces) == 0 || len(faces) > 256 {
		return empty, fmt.Errorf("面上特征需要 1 至 256 个可定位的支撑面")
	}
	var paths [][]exactSeg
	var area float64
	if mode == imprintOpen {
		sec, err := makeSurfaceSection(sk)
		if err != nil || sec.closed || sec.approx || len(sec.segs) == 0 || sec.segs[0].kind != 0 || sec.segs[len(sec.segs)-1].kind != 0 {
			return empty, fmt.Errorf("开放分割线需要两端为直线的连续直线或圆弧链")
		}
		paths = [][]exactSeg{sec.segs}
	} else {
		var err error
		paths, err = extrusionRings(sk)
		if err != nil {
			return empty, fmt.Errorf("面上轮廓应由直线、圆和圆弧组成，%w", err)
		}
		for i, path := range paths {
			a := math.Abs(exactLoopSignedArea(path))
			if i == 0 {
				area = a
			} else {
				area -= a
			}
		}
		if !(area > 1e-8) {
			return empty, fmt.Errorf("面上轮廓面积过小")
		}
		if radius > 0 {
			x0, _, x1, _ := exactLoopBounds(paths[0])
			if x1-x0 >= 2*math.Pi*radius-1e-6 {
				return empty, fmt.Errorf("包覆轮廓不能跨越整个圆周")
			}
		}
	}
	p := []float64{float64(mode), thickness, radius, area}
	add := func(q Vec3) { p = append(p, q.X, q.Y, q.Z) }
	add(frame.Origin)
	add(frame.XDir)
	add(frame.YDir)
	p = append(p, float64(len(faces)))
	for _, face := range faces {
		if face.TopoID == "" || face.Normal.Len() < .99 {
			return empty, fmt.Errorf("需要可追踪的支撑面")
		}
		add(face.Point)
		add(face.Normal.Unit())
	}
	p = append(p, float64(len(paths)))
	for _, path := range paths {
		p = append(p, float64(len(path)))
		for _, edge := range path {
			if edge.kind > 1 {
				return empty, fmt.Errorf("精确分割线需要直线或圆弧")
			}
			p = append(p, edge.p0.X, edge.p0.Y, edge.p1.X, edge.p1.Y, edge.center.X, edge.center.Y, edge.sweep)
		}
	}
	return ExactStep{Kind: exactFaceImprint, Values: p}, nil
}

func (b *BuildResult) captureSplitLines(id string, input []*Mesh, sk *Sketch, split [][]TopoID, open bool) {
	mode := imprintClosed
	if open {
		mode = imprintOpen
	}
	b.captureDetails(id, input, func(i int) (ExactStep, error) {
		if len(split[i]) == 0 {
			return ExactStep{}, nil
		}
		var faces []FaceRef
		for _, fid := range split[i] {
			sf, ok := input[i].Faces[fid]
			if !ok || !sf.Planar || sf.Kind != SurfacePlane || math.Abs(sf.Normal.Dot(sk.Plane.Normal())) < 1e-8 {
				return ExactStep{}, fmt.Errorf("精确投影分割线需要与投影方向相交的平面")
			}
			faces = append(faces, FaceRef{TopoID: fid, Point: sf.Origin, Normal: sf.Normal})
		}
		return imprintStep(sk, sk.Plane, mode, 0, 0, faces)
	})
}

func (b *BuildResult) captureWrap(input []*Mesh, index int, f *Feature, sk *Sketch, frame Plane, face FaceGroup, mode int, depth float64) {
	if b == nil {
		return
	}
	b.captureDetails(f.ID, input, func(i int) (ExactStep, error) {
		if i != index {
			return ExactStep{}, nil
		}
		if face.Disconnected || len(f.TargetFaces) != 1 || f.TargetFaces[0].TopoID == "" {
			return ExactStep{}, fmt.Errorf("精确包覆需要一个连通的支撑面")
		}
		pick := FaceRef{TopoID: face.ID, Point: frame.Origin, Normal: face.Normal}
		return imprintStep(sk, frame, mode, depth, face.Radius, []FaceRef{pick})
	})
}
