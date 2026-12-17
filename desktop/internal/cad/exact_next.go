package cad

import (
	"fmt"
	"math"
)

const nextPlaneOp = 10

func nearestStopFace(probe, axis Vec3, bodies []*Mesh) (float64, *FaceRef) {
	best := math.Inf(1)
	var hit *FaceRef
	for _, b := range bodies {
		for i, tr := range b.Tris {
			t, ok := rayTriangleIntersect(probe, axis, b.Verts[tr[0]], b.Verts[tr[1]], b.Verts[tr[2]])
			if !ok || t >= best {
				continue
			}
			best, hit = t, nil
			if i >= len(b.FaceIDs) {
				continue
			}
			id := b.FaceIDs[i]
			sf, ok := b.Faces[id]
			if !ok || sf.Kind != SurfacePlane || !sf.Planar || sf.Normal.Len() < 1e-9 {
				continue
			}
			n := sf.Normal.Unit()
			if n.Dot(axis) < 0 {
				n = n.Scale(-1)
			}
			if n.Dot(axis) < 1e-9 || math.Abs(probe.Add(axis.Scale(t)).Sub(sf.Origin).Dot(n)) > 1e-6 {
				continue
			}
			hit = &FaceRef{TopoID: id, Point: sf.Origin, Normal: n, SurfaceKind: SurfacePlane}
		}
	}
	return best, hit
}

// The display ray locates a candidate, never the depth of an exact tool.
// Probe inside each region's material, away from holes. Each connected
// region must stop on the same plane, which may be inclined. The native
// worker then checks the entire swept volume and the entire stopping cap.
func nextExtrusionLimit(pl Plane, axis Vec3, regions []LoopSet, bodies []*Mesh) (float64, *FaceRef, error) {
	var first *FaceRef
	var depth float64
	allPlanar, constant := true, true
	for index, reg := range regions {
		tris := triangulateLoops(append([][]Vec2{reg.Outer}, reg.Holes...))
		if len(tris) == 0 {
			return 0, nil, fmt.Errorf("无法确定拉伸轮廓内部点")
		}
		largest, area := tris[0], 0.
		for _, tri := range tris {
			if a := math.Abs(tri[1].Sub(tri[0]).Cross(tri[2].Sub(tri[0]))); a > area {
				largest, area = tri, a
			}
		}
		probe := pl.ToWorld(largest[0].Add(largest[1]).Add(largest[2]).Scale(1. / 3))
		best, hit := nearestStopFace(probe, axis, bodies)
		if !isFinite(best) {
			return 0, nil, fmt.Errorf("拉伸方向未找到下一个目标面")
		}
		if index == 0 {
			first, depth = hit, best
		}
		if math.Abs(depth-best) > 1e-6 {
			constant = false
		}
		if first == nil || hit == nil || first.Normal.Cross(hit.Normal).Len() > 1e-10 ||
			math.Abs(first.Normal.Dot(hit.Point.Sub(first.Point))) > 1e-7 {
			allPlanar = false
		}
	}
	if !allPlanar {
		first = nil
		if !constant {
			return 0, nil, fmt.Errorf("多个轮廓的终止面不同，请分别拉伸")
		}
	}
	return depth, first, nil
}

// NextLimit returns the last automatically resolved candidate. It is
// transient: the next face is selected anew on each upstream revision.
func (b *BuildResult) NextLimit(id string) (FaceRef, bool) {
	if b != nil && b.nextLimits[id] != nil {
		return *b.nextLimits[id], true
	}
	return FaceRef{}, false
}

func exactNext(f *Feature, s *Sketch, b *BuildResult) (ExactStep, error) {
	var empty ExactStep
	face, ok := b.NextLimit(f.ID)
	if !ok || s == nil || f.Through || f.Both || f.Midplane || f.Draft2 != 0 {
		return empty, fmt.Errorf("精确成形到下一面需要单向拉伸和可解析的下一平面")
	}
	sk, err := selectedExactSketch(f, s)
	if err != nil {
		return empty, err
	}
	if f.Thin {
		if len(f.ContourIDs) > 0 {
			return empty, fmt.Errorf("薄壁选区暂不支持精确交换")
		}
		sk, err = analyticThin(sk, f.ThinThickness, 0, f.ThinType)
		if err != nil {
			return empty, err
		}
	}
	resolved := *f
	resolved.EndCondition = "upToSurface"
	resolved.TargetFaces = []FaceRef{face}
	return exactDraftExtrusion(&resolved, sk)
}

// Patterned tools reuse the resolved shape. Only the seed has to prove
// that its target really is the first stopping surface.
func checkedNextStep(f *Feature, b *BuildResult, step ExactStep) ExactStep {
	face := b.nextLimits[f.ID]
	p, n := face.Point, face.Normal
	step.Values = append([]float64{nextPlaneOp, 0, 0, f.solidMode(), p.X, p.Y, p.Z, n.X, n.Y, n.Z}, step.Values...)
	return step
}
