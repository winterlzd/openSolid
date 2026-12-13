package cad

import (
	"math"
	"testing"
)

func TestLimitDistanceZeroDistFeasibleNudge(t *testing.T) {
	t.Run("AxisAxisOrthogonalRail", func(t *testing.T) {
		base := &AssemblyComponent{ID: "base", Name: "基座", Pose: IdentityPose(), Fixed: true}
		slider := &AssemblyComponent{ID: "slider", Name: "滑块", Pose: IdentityPose(), Fixed: false}
		doc := NewAssemblyDoc("轴轴零距正交导轨")
		doc.Components = []*AssemblyComponent{base, slider}
		doc.Mates = []*Mate{
			{ID: "mLockX", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
				RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: V3(1, 0, 0)}},
			{ID: "mLockZ", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: V3(0, 0, 1)}},
			{ID: "mRadLim", Kind: MateLimitDistance, Alignment: "aligned", Min: 5, Max: 20,
				RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "slider", RefKind: "axis", LocalAxis: V3(0, 0, 1)}},
		}
		sr := SolveAssembly(doc, AssemblySolveOptions{})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("axis-axis dist=0 orthogonal rail failed: conv=%v resid=%g pos=%+v", sr.Converged, sr.MaxResid, slider.Pose.Pos)
		}
		if math.Abs(slider.Pose.Pos.X) > 1e-5 || math.Abs(slider.Pose.Pos.Z) > 1e-5 || math.Abs(math.Abs(slider.Pose.Pos.Y)-5) > 1e-4 {
			t.Fatalf("expected (0, ±5, 0), got %+v", slider.Pose.Pos)
		}
		if dof := sr.CompDOF["slider"]; dof.RemainingDOF != 1 || dof.TransDOF != 1 {
			t.Fatalf("expected 1T DOF, got %+v", dof)
		}
	})

	t.Run("AxisAxisTiltedRailOrthogonalToFallback", func(t *testing.T) {
		// Rail direction orthogonal to a.t1 + 0.618*a.t2 = (1, 0.618, 0).
		nLock := V3(1, 0.618, 0).Unit()
		railDir := V3(-0.618, 1, 0).Unit()
		base := &AssemblyComponent{ID: "base", Name: "基座", Pose: IdentityPose(), Fixed: true}
		slider := &AssemblyComponent{ID: "slider", Name: "滑块", Pose: IdentityPose(), Fixed: false}
		doc := NewAssemblyDoc("轴轴零距斜导轨")
		doc.Components = []*AssemblyComponent{base, slider}
		doc.Mates = []*Mate{
			{ID: "mLockN", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: nLock},
				RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: nLock}},
			{ID: "mLockZ", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: V3(0, 0, 1)}},
			{ID: "mRadLim", Kind: MateLimitDistance, Alignment: "aligned", Min: 5, Max: 20,
				RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "slider", RefKind: "axis", LocalAxis: V3(0, 0, 1)}},
		}
		sr := SolveAssembly(doc, AssemblySolveOptions{})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("axis-axis tilted rail failed: conv=%v resid=%g pos=%+v", sr.Converged, sr.MaxResid, slider.Pose.Pos)
		}
		if off := math.Abs(slider.Pose.Pos.Dot(nLock)); off > 1e-5 {
			t.Fatalf("slider drifted off tilted rail: off=%g pos=%+v", off, slider.Pose.Pos)
		}
		if along := math.Abs(slider.Pose.Pos.Dot(railDir)); math.Abs(along-5) > 1e-4 {
			t.Fatalf("expected distance 5 along rail, got %g (pos=%+v)", along, slider.Pose.Pos)
		}
	})

	t.Run("AxisAxisDegenerateEqualOnRail", func(t *testing.T) {
		base := &AssemblyComponent{ID: "base", Name: "基座", Pose: IdentityPose(), Fixed: true}
		slider := &AssemblyComponent{ID: "slider", Name: "滑块", Pose: IdentityPose(), Fixed: false}
		doc := NewAssemblyDoc("轴轴零距等值限位")
		doc.Components = []*AssemblyComponent{base, slider}
		doc.Mates = []*Mate{
			{ID: "mLockX", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
				RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: V3(1, 0, 0)}},
			{ID: "mLockZ", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: V3(0, 0, 1)}},
			{ID: "mRadEq", Kind: MateLimitDistance, Alignment: "aligned", Min: 7, Max: 7,
				RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "slider", RefKind: "axis", LocalAxis: V3(0, 0, 1)}},
		}
		sr := SolveAssembly(doc, AssemblySolveOptions{})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("axis-axis equal dist=0 failed: conv=%v resid=%g pos=%+v", sr.Converged, sr.MaxResid, slider.Pose.Pos)
		}
		if math.Abs(math.Abs(slider.Pose.Pos.Y)-7) > 1e-4 {
			t.Fatalf("expected (0, ±7, 0), got %+v", slider.Pose.Pos)
		}
		if dof := sr.CompDOF["slider"]; dof.RemainingDOF != 0 || dof.Status != "fully_defined" {
			t.Fatalf("expected 0 DOF fully_defined, got %+v", dof)
		}
	})

	t.Run("PointPointRailOrthogonalToFallback", func(t *testing.T) {
		// Rail direction strictly orthogonal to emitPointDist fallback V3(1, 0.618, 0.382).
		n1 := V3(1, 0.618, 0.382).Unit()
		railDir := V3(-0.618, 1, 0).Unit()
		n2 := n1.Cross(railDir).Unit()

		for _, swapFree := range []bool{false, true} {
			base := &AssemblyComponent{ID: "base", Name: "基座", Pose: IdentityPose(), Fixed: true}
			slider := &AssemblyComponent{ID: "slider", Name: "滑块", Pose: IdentityPose(), Fixed: false}
			refA := MateRef{ComponentID: "base", RefKind: "vertex"}
			refB := MateRef{ComponentID: "slider", RefKind: "vertex"}
			if swapFree {
				refA, refB = refB, refA
			}
			doc := NewAssemblyDoc("点点零距正交导轨")
			doc.Components = []*AssemblyComponent{base, slider}
			doc.Mates = []*Mate{
				{ID: "mLock1", Kind: MateCoincident, Alignment: "aligned",
					RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: n1},
					RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: n1}},
				{ID: "mLock2", Kind: MateCoincident, Alignment: "aligned",
					RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: n2},
					RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: n2}},
				{ID: "mPtLim", Kind: MateLimitDistance, Min: 6, Max: 18, RefA: refA, RefB: refB},
			}
			sr := SolveAssembly(doc, AssemblySolveOptions{})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("point-point (swapFree=%v) failed: conv=%v resid=%g pos=%+v", swapFree, sr.Converged, sr.MaxResid, slider.Pose.Pos)
			}
			if dist := slider.Pose.Pos.Len(); math.Abs(dist-6) > 1e-4 {
				t.Fatalf("point-point (swapFree=%v) expected dist=6, got %.6f (pos=%+v)", swapFree, dist, slider.Pose.Pos)
			}
			if off := math.Hypot(slider.Pose.Pos.Dot(n1), slider.Pose.Pos.Dot(n2)); off > 1e-5 {
				t.Fatalf("point-point (swapFree=%v) drifted off rail: off=%g", swapFree, off)
			}
		}
	})
}

func TestThreeBodyHingeLimitAngleSaddleEscape(t *testing.T) {
	plate := NewPresetPart("plate")
	topZ := pickFaceID(t, plate, func(f FaceGroup) bool { return f.Planar && f.Normal.Z > 0.9 })
	botZ := pickFaceID(t, plate, func(f FaceGroup) bool { return f.Planar && f.Normal.Z < -0.9 })
	posX := pickFaceID(t, plate, func(f FaceGroup) bool { return f.Planar && f.Normal.X > 0.9 })
	hole := pickFaceID(t, plate, func(f FaceGroup) bool { return f.SurfaceKind == SurfaceCylinder })
	angle := func(leaf *AssemblyComponent) float64 {
		n := leaf.Pose.TransformDir(V3(1, 0, 0))
		return math.Abs(math.Atan2(n.Y, n.X)) * 180 / math.Pi
	}

	build := func(minDeg, maxDeg, initDeg float64, swapRefs bool) (*AssemblyDoc, *AssemblyComponent, *Mate) {
		base := &AssemblyComponent{ID: "base", Name: "底座<1>", PartName: "安装板", InstanceNum: 1, EmbeddedPart: plate, Pose: IdentityPose(), Fixed: true}
		pin := &AssemblyComponent{ID: "pin", Name: "销座<1>", PartName: "安装板", InstanceNum: 2, EmbeddedPart: plate, Pose: IdentityPose(), Fixed: true}
		leaf := &AssemblyComponent{ID: "leaf", Name: "动页<1>", PartName: "安装板", InstanceNum: 3, EmbeddedPart: plate, Pose: Pose{
			Pos: V3(0, 0, 12),
			Rot: QuatFromAxisAngle(V3(0, 0, 1), initDeg*math.Pi/180),
		}}
		refA := MateRef{ComponentID: "base", RefKind: "face", TopoID: posX}
		refB := MateRef{ComponentID: "leaf", RefKind: "face", TopoID: posX}
		if swapRefs {
			refA, refB = refB, refA
		}
		lim := &Mate{ID: "mLimAng3", Name: "跨件角限位", Kind: MateLimitAngle, Min: minDeg, Max: maxDeg, RefA: refA, RefB: refB}
		doc := NewAssemblyDoc("三件铰链限位")
		doc.Components = []*AssemblyComponent{base, pin, leaf}
		doc.Mates = []*Mate{
			{ID: "mConcPin", Name: "销同心", Kind: MateConcentric, Alignment: "aligned",
				RefA: MateRef{ComponentID: "pin", RefKind: "face", TopoID: hole},
				RefB: MateRef{ComponentID: "leaf", RefKind: "face", TopoID: hole}},
			{ID: "mFacePin", Name: "端面贴合", Kind: MateCoincident, Alignment: "antiAligned",
				RefA: MateRef{ComponentID: "pin", RefKind: "face", TopoID: topZ},
				RefB: MateRef{ComponentID: "leaf", RefKind: "face", TopoID: botZ}},
			lim,
		}
		return doc, leaf, lim
	}

	cases := []struct {
		name     string
		minDeg   float64
		maxDeg   float64
		initDeg  float64
		swapRefs bool
		wantDeg  float64
	}{
		{"ZeroParallelToLowerBound", 30, 90, 0, false, 30},
		{"Antipodal180ToUpperBound", 30, 90, 180, false, 90},
		{"NarrowIntervalNoOvershoot", 44.5, 45.5, 0, false, 44.5},
		{"FreeRefASwappedOrder", 30, 90, 0, true, 30},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, leaf, _ := build(tc.minDeg, tc.maxDeg, tc.initDeg, tc.swapRefs)
			res := doc.Rebuild(nil)
			if err := doc.CheckModel(res); err != nil {
				t.Fatalf("CheckModel failed: %v", err)
			}
			ang := angle(leaf)
			if math.Abs(ang-tc.wantDeg) > 1e-3 {
				t.Fatalf("expected nearest endpoint %.4f deg, got %.6f deg", tc.wantDeg, ang)
			}
			if z := leaf.Pose.TransformDir(V3(0, 0, 1)); z.Dist(V3(0, 0, 1)) > 1e-5 {
				t.Fatalf("hinge axis tilted off Z: %+v", z)
			}
		})
	}

	t.Run("OffCenterPivotHinge", func(t *testing.T) {
		base := &AssemblyComponent{ID: "base", Name: "底座", Pose: IdentityPose(), Fixed: true}
		pin := &AssemblyComponent{ID: "pin", Name: "销座", Pose: IdentityPose(), Fixed: true}
		// Leaf origin is offset from the concentric pivot (25, 0, 0) in local coords.
		leaf := &AssemblyComponent{ID: "leaf", Name: "动页", Pose: Pose{Pos: V3(-25, 0, 0), Rot: IdentityQuat()}}
		lim := &Mate{
			ID: "mLimOff", Kind: MateLimitAngle, Min: 30, Max: 90,
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
			RefB: MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
		}
		doc := NewAssemblyDoc("偏心三件铰链")
		doc.Components = []*AssemblyComponent{base, pin, leaf}
		doc.Mates = []*Mate{
			{ID: "mConc", Kind: MateConcentric, Alignment: "aligned",
				RefA: MateRef{ComponentID: "pin", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "leaf", RefKind: "axis", LocalPoint: V3(25, 0, 0), LocalAxis: V3(0, 0, 1)}},
			{ID: "mZ", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "pin", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: V3(0, 0, 1)}},
			lim,
		}
		sr := SolveAssembly(doc, AssemblySolveOptions{})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("off-center 3-body hinge failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		if ang := angle(leaf); math.Abs(ang-30) > 1e-3 {
			t.Fatalf("off-center 3-body hinge expected 30 deg, got %.6f deg", ang)
		}
	})
}
