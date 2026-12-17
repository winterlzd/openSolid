package cad

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

const exactAssemblyPrism int32 = 27

// One definition drives both the display cutter and the analytic OCCT
// operation. Mesh triangles are never the input to an exchange operation.
func assemblyTool(f *AssemblyFeature, boundsMin, boundsMax Vec3) (*Mesh, ExactStep, error) {
	var empty ExactStep
	pl := f.Plane
	if pl.XDir == (Vec3{}) && pl.YDir == (Vec3{}) {
		pl.XDir, pl.YDir = PlaneXY().XDir, PlaneXY().YDir
	}
	if !isFiniteVec3(pl.Origin) || !isFiniteVec3(pl.XDir) || !isFiniteVec3(pl.YDir) || pl.Normal().Len() < .99 || !isFinite(f.Depth) {
		return nil, empty, fmt.Errorf("装配切除的基准或深度无效")
	}
	pl = pl.Orthonormalize()
	sign := -1.
	if f.Reverse {
		sign = 1
	}
	axis := pl.Normal().Scale(sign)
	depth := f.Depth
	through := depth <= 0 || f.Through
	if through {
		// Project the enclosing box onto the tool axis. This also covers
		// remote datum planes without adding stock behind the entry face.
		centre := boundsMin.Add(boundsMax).Scale(.5)
		h := boundsMax.Sub(boundsMin).Scale(.5)
		half := math.Abs(h.X*axis.X) + math.Abs(h.Y*axis.Y) + math.Abs(h.Z*axis.Z)
		mid := centre.Sub(pl.Origin).Dot(axis)
		if !f.Midplane && math.Abs(mid+half) < 1e-7 && mid < 0 {
			// A through tool placed exactly on an exterior support enters
			// the material, independent of that support's orientation.
			sign, axis = -sign, axis.Scale(-1)
		}
		depth = math.Max(1, math.Abs(mid)+half+math.Max(1, h.Len()*.02))
		if f.Midplane {
			depth *= 2
		}
	}
	if f.Midplane {
		pl.Origin = pl.Origin.Sub(axis.Scale(depth * .5))
	}
	if !isFinite(depth) || depth < 1e-7 {
		return nil, empty, fmt.Errorf("装配切除深度无效")
	}
	profile := strings.ToLower(strings.TrimSpace(f.ProfileKind))
	if profile == "" {
		switch {
		case len(f.Polygon) > 0:
			profile = "polygon"
		case f.Radius > 0:
			profile = "circle"
		default:
			profile = "rect"
		}
	}
	if f.Kind != AsmFeatExtrudeCut && f.Kind != AsmFeatHoleSeries {
		return nil, empty, fmt.Errorf("不支持的装配特征 %q", f.Kind)
	}
	if f.Kind == AsmFeatHoleSeries || profile == "circle" {
		hole := &Feature{ID: f.ID, Kind: FeatHole, Op: "cut", Depth: depth, EndCondition: "blind", HoleType: f.HoleType, HoleStandard: f.HoleStandard, HoleSize: f.HoleSize, HoleDiameter: f.HoleDiameter, Counterbore: f.Counterbore, CounterboreDepth: f.CounterboreDepth, Countersink: f.Countersink, CountersinkAngle: f.CountersinkAngle}
		sites := f.HoleCenters
		if f.Kind == AsmFeatExtrudeCut {
			hole = &Feature{ID: f.ID, Kind: FeatHole, Op: "cut", Depth: depth, EndCondition: "blind", HoleDiameter: 2 * f.Radius}
			sites = nil
		}
		if len(sites) == 0 {
			sites = []Vec2{f.Center}
		}
		if len(sites) > 2048 {
			return nil, empty, fmt.Errorf("装配孔系列最多支持 2048 个孔位")
		}
		if hole.HoleType == "" {
			hole.HoleType = "hole"
		}
		switch hole.HoleType {
		case "hole", "counterbore", "countersink", "tap":
		default:
			return nil, empty, fmt.Errorf("不支持的装配孔类型 %q", hole.HoleType)
		}
		if f.DrillPointAngle != nil && (f.Kind != AsmFeatHoleSeries || through || f.Midplane) {
			return nil, empty, fmt.Errorf("钻尖夹角仅用于单向盲孔")
		}
		hole.DrillPointAngle = f.DrillPointAngle
		if through || f.Midplane || f.Kind == AsmFeatExtrudeCut {
			hole.DrillPointAngle = new(float64)
		}
		if hole.Countersink > 0 && hole.CountersinkAngle == 0 {
			hole.CountersinkAngle = 90
		}
		// The hole wizard always drills along negative sketch normal.
		// Reflect V in both the plane and its UV points to keep sites fixed.
		pl.YDir = pl.YDir.Scale(-sign)
		sk := &Sketch{Plane: pl}
		for i, site := range sites {
			sk.Entities = append(sk.Entities, &Entity{ID: fmt.Sprintf("p%d", i+1), Kind: EntityPoint, Pts: []Vec2{V2(site.X, site.Y*(-sign))}})
		}
		step, err := exactHoles(hole, sk)
		if err != nil {
			return nil, empty, err
		}
		cutter, err := BuildHoleWizardCutter(hole, sk, depth)
		return cutter, step, err
	}
	var corners []Vec2
	switch profile {
	case "polygon":
		corners = f.Polygon
		if len(corners) > 1 && corners[0].Sub(corners[len(corners)-1]).Len() < 1e-8 {
			corners = corners[:len(corners)-1]
		}
		if len(corners) < 3 || len(corners) > 2048 {
			return nil, empty, fmt.Errorf("装配切除轮廓需要 3 至 2048 个顶点")
		}
	case "rect":
		w, h, c := f.Width/2, f.Height/2, f.Center
		if w <= 0 || h <= 0 {
			return nil, empty, fmt.Errorf("矩形切除宽高必须大于 0")
		}
		corners = []Vec2{c.Add(V2(-w, -h)), c.Add(V2(w, -h)), c.Add(V2(w, h)), c.Add(V2(-w, h))}
	default:
		return nil, empty, fmt.Errorf("不支持的装配切除轮廓 %q", profile)
	}
	sk := &Sketch{Plane: pl}
	delta := axis.Scale(depth)
	values := []float64{delta.X, delta.Y, delta.Z}
	for i, c := range corners {
		if !isFiniteVec2(c) {
			return nil, empty, fmt.Errorf("装配切除坐标无效")
		}
		sk.Entities = append(sk.Entities, &Entity{ID: fmt.Sprintf("l%d", i+1), Kind: EntityLine, Pts: []Vec2{c, corners[(i+1)%len(corners)]}})
		v := pl.ToWorld(c)
		values = append(values, v.X, v.Y, v.Z)
	}
	if _, err := exactProfileParams(sk); err != nil {
		return nil, empty, err
	}
	cutter, err := ExtrudeSketchTagged(sk, ExtrudeOptions{Depth: depth, Reverse: sign < 0}, f.ID)
	return cutter, ExactStep{Kind: exactAssemblyPrism, Values: values}, err
}

func localAssemblyTool(step ExactStep, f *AssemblyFeature, pose Pose) ExactStep {
	inv := pose.Inverse()
	p := slices.Clone(step.Values)
	v := func(i int) Vec3 { return V3(p[i], p[i+1], p[i+2]) }
	if step.Kind == exactAssemblyPrism {
		delta := inv.TransformDir(v(0))
		p[0], p[1], p[2] = delta.X, delta.Y, delta.Z
		for i := 3; i < len(p); i += 3 {
			c := inv.TransformPoint(v(i))
			p[i], p[i+1], p[i+2] = c.X, c.Y, c.Z
		}
	} else {
		setExactFrame(p, Plane{Origin: inv.TransformPoint(v(21)), XDir: inv.TransformDir(v(24)), YDir: inv.TransformDir(v(27))})
	}
	return ExactStep{Owner: f.ID, ID: stepID("assembly/" + f.ID), Kind: step.Kind, Values: p}
}

// A stale build cannot silently drop a newly inserted assembly tool.
func (a *AssemblyDoc) toolDigest() [32]byte {
	h := sha256.New()
	enc := json.NewEncoder(h)
	count := 0
	for _, f := range a.Features {
		if f == nil || f.Suppressed {
			continue
		}
		copy := *f
		copy.Error, copy.Name = "", ""
		_ = enc.Encode(copy)
		count++
	}
	if count == 0 {
		return [32]byte{}
	}
	return [32]byte(h.Sum(nil))
}
