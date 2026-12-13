package cad

import (
	"math"
	"strings"
	"testing"
)

func limitBlockAsm(p2 Pose) (*AssemblyDoc, *AssemblyComponent, *AssemblyComponent) {
	asm := NewAssemblyDoc("limit_test")
	c1 := &AssemblyComponent{ID: "c1", Name: "Base<1>", PartName: "Base", InstanceNum: 1, Pose: IdentityPose(), Fixed: true}
	c2 := &AssemblyComponent{ID: "c2", Name: "Mover<1>", PartName: "Mover", InstanceNum: 1, Pose: p2.Normalized(), Fixed: false}
	asm.Components = []*AssemblyComponent{c1, c2}
	return asm, c1, c2
}

func planeRef(compID string, pt, n Vec3) MateRef {
	return MateRef{ComponentID: compID, RefKind: "face", LocalPoint: pt, LocalNormal: n}
}

func pointRef(compID string, pt Vec3) MateRef {
	return MateRef{ComponentID: compID, RefKind: "vertex", LocalPoint: pt}
}

func axisRef(compID string, pt, axis Vec3) MateRef {
	return MateRef{ComponentID: compID, RefKind: "axis", LocalPoint: pt, LocalAxis: axis}
}

func cylRef(compID string, pt, axis Vec3, r float64) MateRef {
	return MateRef{ComponentID: compID, RefKind: "face", LocalPoint: pt, LocalAxis: axis, LocalNormal: axis, Radius: r}
}

func angleDegBetween(uA, uB Vec3) float64 {
	c := math.Max(-1, math.Min(1, uA.Unit().Dot(uB.Unit())))
	return math.Acos(c) * 180.0 / math.Pi
}

func TestLimitMateBoundsValidation(t *testing.T) {
	cases := []struct {
		name string
		mate *Mate
	}{
		{
			name: "dist_min_gt_max",
			mate: &Mate{
				ID: "m1", Kind: MateLimitDistance, Min: 30, Max: 10,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "dist_nan",
			mate: &Mate{
				ID: "m1", Kind: MateLimitDistance, Min: math.NaN(), Max: 10,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "dist_inf",
			mate: &Mate{
				ID: "m1", Kind: MateLimitDistance, Min: 0, Max: math.Inf(1),
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "dist_point_point_negative_min",
			mate: &Mate{
				ID: "m1", Kind: MateLimitDistance, Min: -5, Max: 20,
				RefA: pointRef("c1", Vec3{}),
				RefB: pointRef("c2", Vec3{}),
			},
		},
		{
			name: "dist_axis_axis_negative_min",
			mate: &Mate{
				ID: "m1", Kind: MateLimitDistance, Min: -1, Max: 20,
				RefA: axisRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: axisRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "dist_plane_zero_normal",
			mate: &Mate{
				ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20,
				RefA: planeRef("c1", Vec3{}, Vec3{}),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "angle_min_lt_0",
			mate: &Mate{
				ID: "m1", Kind: MateLimitAngle, Min: -10, Max: 90,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "angle_max_gt_180",
			mate: &Mate{
				ID: "m1", Kind: MateLimitAngle, Min: 10, Max: 185,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "angle_min_gt_max",
			mate: &Mate{
				ID: "m1", Kind: MateLimitAngle, Min: 90, Max: 45,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
		{
			name: "angle_point_ref_no_direction",
			mate: &Mate{
				ID: "m1", Kind: MateLimitAngle, Min: 10, Max: 60,
				RefA: pointRef("c1", Vec3{}),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asm, _, _ := limitBlockAsm(Pose{Pos: V3(0, 0, 15), Rot: IdentityQuat()})
			asm.Mates = []*Mate{tc.mate}
			res := SolveAssembly(asm, AssemblySolveOptions{})
			if res.Converged || res.Status != "unsatisfied" {
				t.Fatalf("expected unsatisfied, got conv=%v status=%s", res.Converged, res.Status)
			}
			ms := res.MateStates["m1"]
			if ms.Status != "unsatisfied" || ms.Error == "" {
				t.Fatalf("expected mate unsatisfied with error, got %+v", ms)
			}
		})
	}

	// Suppressed invalid mate is ignored.
	t.Run("suppressed_invalid_ignored", func(t *testing.T) {
		asm, _, _ := limitBlockAsm(Pose{Pos: V3(0, 0, 15), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitAngle, Min: 100, Max: 20, Suppressed: true,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || res.MateStates["m1"].Status != "suppressed" {
			t.Fatalf("expected suppressed converged, got conv=%v mate=%+v", res.Converged, res.MateStates["m1"])
		}
	})
}

func TestLimitDistancePlanePlane(t *testing.T) {
	// Inside range: preserves Z=25, aligns tilted/flipped normal, leaves 4 DOFs (3 trans + 1 rot).
	t.Run("inside_range_preserves_distance_and_dof", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(5, -3, 25), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 50,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || res.MaxResid > 1e-6 {
			t.Fatalf("solve failed: %+v", res)
		}
		if math.Abs(c2.Pose.Pos.Z-25) > 1e-5 {
			t.Fatalf("inside range distance moved: Z=%v want 25", c2.Pose.Pos.Z)
		}
		if c2.Pose.TransformDir(V3(0, 0, 1)).Dot(V3(0, 0, 1)) < 1-1e-6 {
			t.Fatalf("planes not aligned after 180° escape: %v", c2.Pose.TransformDir(V3(0, 0, 1)))
		}
		dof := res.CompDOF["c2"]
		if dof.RemainingDOF != 4 || dof.TransDOF != 3 || dof.RotDOF != 1 {
			t.Fatalf("plane-plane limit DOF = %+v, want rem=4 trans=3 rot=1", dof)
		}
	})

	// Below Min -> pushed only to Min (10); Above Max -> pushed only to Max (50).
	t.Run("outside_pushes_to_nearest_endpoint", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			startZ, want float64
		}{
			{"below_min", -20, 10},
			{"above_max", 95, 50},
		} {
			asm, _, c2 := limitBlockAsm(Pose{Pos: V3(0, 0, tc.startZ), Rot: IdentityQuat()})
			asm.Mates = []*Mate{{
				ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 50,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			}}
			res := SolveAssembly(asm, AssemblySolveOptions{})
			if !res.Converged || res.MaxResid > 1e-6 {
				t.Fatalf("%s solve failed: %+v", tc.name, res)
			}
			if math.Abs(c2.Pose.Pos.Z-tc.want) > 1e-5 {
				t.Fatalf("%s: Z=%v want %v", tc.name, c2.Pose.Pos.Z, tc.want)
			}
			if res.CompDOF["c2"].RemainingDOF != 4 {
				t.Fatalf("%s: boundary locked DOF=%d want 4", tc.name, res.CompDOF["c2"].RemainingDOF)
			}
		}
	})

	// Flip + antiAligned + negative signed range.
	t.Run("flip_and_antiAligned", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(0, 0, 5), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Alignment: "antiAligned", Min: 10, Max: 30, Flip: true,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || res.MaxResid > 1e-6 {
			t.Fatalf("solve failed: %+v", res)
		}
		// Flip means -(pB - pA)·nA in [10, 30] => Z in [-30, -10]; start Z=5 -> nearest is -10.
		if math.Abs(c2.Pose.Pos.Z-(-10)) > 1e-5 {
			t.Fatalf("flipped Z=%v want -10", c2.Pose.Pos.Z)
		}
		if c2.Pose.TransformDir(V3(0, 0, 1)).Dot(V3(0, 0, 1)) > -1+1e-6 {
			t.Fatalf("not antiAligned: %v", c2.Pose.TransformDir(V3(0, 0, 1)))
		}
	})

	// Negative signed bounds without Flip: [-30, -10].
	t.Run("negative_signed_bounds", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(0, 0, -50), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: -30, Max: -10,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || math.Abs(c2.Pose.Pos.Z-(-30)) > 1e-5 {
			t.Fatalf("conv=%v Z=%v want -30", res.Converged, c2.Pose.Pos.Z)
		}
	})

	// Degenerate Min == Max behaves as equality (3 DOFs remaining).
	t.Run("degenerate_equal_bounds", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(0, 0, 80), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: 25, Max: 25,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || math.Abs(c2.Pose.Pos.Z-25) > 1e-5 {
			t.Fatalf("conv=%v Z=%v want 25", res.Converged, c2.Pose.Pos.Z)
		}
		if res.CompDOF["c2"].RemainingDOF != 3 {
			t.Fatalf("degenerate Min==Max DOF=%d want 3", res.CompDOF["c2"].RemainingDOF)
		}
	})

	// Fixed-vs-fixed out of bounds reports unsatisfied.
	t.Run("fixed_out_of_bounds", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(0, 0, 5), Rot: IdentityQuat()})
		c2.Fixed = true
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 50,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if res.Converged || res.MateStates["m1"].Status != "unsatisfied" {
			t.Fatalf("expected unsatisfied, got conv=%v mate=%+v", res.Converged, res.MateStates["m1"])
		}
	})
}

func TestLimitDistancePointPoint(t *testing.T) {
	// Inside [10, 30] -> untouched, DOF=6.
	t.Run("inside", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(12, 16, 0), Rot: IdentityQuat()}) // dist = 20
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Min: 10, Max: 30,
			RefA: pointRef("c1", Vec3{}),
			RefB: pointRef("c2", Vec3{}),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || c2.Pose.Pos.Dist(V3(12, 16, 0)) > 1e-6 || res.CompDOF["c2"].RemainingDOF != 6 {
			t.Fatalf("conv=%v pos=%v dof=%+v", res.Converged, c2.Pose.Pos, res.CompDOF["c2"])
		}
	})

	// Above Max -> pushed along ray to Max=30.
	t.Run("above_max", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(30, 40, 0), Rot: IdentityQuat()}) // dist = 50
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Min: 10, Max: 30,
			RefA: pointRef("c1", Vec3{}),
			RefB: pointRef("c2", Vec3{}),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || math.Abs(c2.Pose.Pos.Len()-30) > 1e-5 {
			t.Fatalf("conv=%v dist=%v want 30", res.Converged, c2.Pose.Pos.Len())
		}
		if res.CompDOF["c2"].RemainingDOF != 6 {
			t.Fatalf("boundary locked DOF=%d want 6", res.CompDOF["c2"].RemainingDOF)
		}
	})

	// Degenerate coincident start (dist=0) with Min=10 -> separates to dist=10.
	t.Run("coincident_start_below_min", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(IdentityPose())
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Min: 10, Max: 30,
			RefA: pointRef("c1", Vec3{}),
			RefB: pointRef("c2", Vec3{}),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || math.Abs(c2.Pose.Pos.Len()-10) > 1e-5 {
			t.Fatalf("conv=%v dist=%v want 10", res.Converged, c2.Pose.Pos.Len())
		}
	})

	// Degenerate Min == Max == 0 -> point coincidence (DOF=3).
	t.Run("degenerate_zero_zero", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(10, -5, 8), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 0,
			RefA: pointRef("c1", Vec3{}),
			RefB: pointRef("c2", Vec3{}),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || c2.Pose.Pos.Len() > 1e-5 || res.CompDOF["c2"].RemainingDOF != 3 {
			t.Fatalf("conv=%v pos=%v dof=%+v", res.Converged, c2.Pose.Pos, res.CompDOF["c2"])
		}
	})
}

func TestLimitDistancePointPlane(t *testing.T) {
	// Plane-Point and Point-Plane signed distance.
	for _, swap := range []bool{false, true} {
		name := "plane_point"
		if swap {
			name = "point_plane"
		}
		t.Run(name, func(t *testing.T) {
			asm, _, c2 := limitBlockAsm(Pose{Pos: V3(7, -4, -25), Rot: IdentityQuat()})
			refA := planeRef("c1", Vec3{}, V3(0, 0, 1))
			refB := pointRef("c2", Vec3{})
			if swap {
				// Point on c2 at (0,0,0), plane on c1 at Z=0 normal +Z -> (pA - pB)·nB = (c2 - c1)·n1
				refA, refB = refB, refA
			}
			asm.Mates = []*Mate{{
				ID: "m1", Kind: MateLimitDistance, Min: -10, Max: 20,
				RefA: refA, RefB: refB,
			}}
			res := SolveAssembly(asm, AssemblySolveOptions{})
			if !res.Converged || math.Abs(c2.Pose.Pos.Z-(-10)) > 1e-5 {
				t.Fatalf("conv=%v Z=%v want -10", res.Converged, c2.Pose.Pos.Z)
			}
			if res.CompDOF["c2"].RemainingDOF != 6 {
				t.Fatalf("DOF=%d want 6", res.CompDOF["c2"].RemainingDOF)
			}
		})
	}
}

func TestLimitDistanceAxisAxis(t *testing.T) {
	// Coaxial start (radial=0) with [15, 40] + 180° inverted axis -> aligns & pushes to radial=15.
	asm, _, c2 := limitBlockAsm(Pose{Pos: Vec3{}, Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi)})
	asm.Mates = []*Mate{{
		ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: 15, Max: 40,
		RefA: axisRef("c1", Vec3{}, V3(0, 0, 1)),
		RefB: axisRef("c2", Vec3{}, V3(0, 0, 1)),
	}}
	res := SolveAssembly(asm, AssemblySolveOptions{})
	if !res.Converged || res.MaxResid > 1e-6 {
		t.Fatalf("solve failed: %+v", res)
	}
	radial := math.Hypot(c2.Pose.Pos.X, c2.Pose.Pos.Y)
	if math.Abs(radial-15) > 1e-5 {
		t.Fatalf("radial=%v want 15", radial)
	}
	if c2.Pose.TransformDir(V3(0, 0, 1)).Dot(V3(0, 0, 1)) < 1-1e-6 {
		t.Fatalf("axes not aligned")
	}
	if res.CompDOF["c2"].RemainingDOF != 4 {
		t.Fatalf("DOF=%d want 4", res.CompDOF["c2"].RemainingDOF)
	}
}

func TestLimitAngle(t *testing.T) {
	// Inside [20, 120] at 60° -> untouched, DOF=6.
	t.Run("inside_range", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), 60*math.Pi/180)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitAngle, Min: 20, Max: 120,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		got := angleDegBetween(V3(0, 0, 1), c2.Pose.TransformDir(V3(0, 0, 1)))
		if !res.Converged || math.Abs(got-60) > 1e-4 || res.CompDOF["c2"].RemainingDOF != 6 {
			t.Fatalf("conv=%v ang=%.4f dof=%+v", res.Converged, got, res.CompDOF["c2"])
		}
	})

	// Initial 0° (exact parallel saddle) with [20, 120] -> pushes to 20°.
	t.Run("initial_0_pushes_to_min", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitAngle, Min: 20, Max: 120,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		got := angleDegBetween(V3(0, 0, 1), c2.Pose.TransformDir(V3(0, 0, 1)))
		if !res.Converged || math.Abs(got-20) > 1e-4 || res.CompDOF["c2"].RemainingDOF != 6 {
			t.Fatalf("conv=%v ang=%.4f want 20 dof=%+v", res.Converged, got, res.CompDOF["c2"])
		}
	})

	// Initial 180° (exact anti-parallel saddle) with [20, 120] -> pushes to 120°.
	t.Run("initial_180_pushes_to_max", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitAngle, Min: 20, Max: 120,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		got := angleDegBetween(V3(0, 0, 1), c2.Pose.TransformDir(V3(0, 0, 1)))
		if !res.Converged || math.Abs(got-120) > 1e-4 || res.CompDOF["c2"].RemainingDOF != 6 {
			t.Fatalf("conv=%v ang=%.4f want 120 dof=%+v", res.Converged, got, res.CompDOF["c2"])
		}
	})

	// Flip: supplementary angle 180 - theta in [20, 60] => theta in [120, 160]; start at 10° -> pushes to 120°.
	t.Run("flip_supplementary", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), 10*math.Pi/180)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitAngle, Min: 20, Max: 60, Flip: true,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		got := angleDegBetween(V3(0, 0, 1), c2.Pose.TransformDir(V3(0, 0, 1)))
		if !res.Converged || math.Abs(got-120) > 1e-4 {
			t.Fatalf("conv=%v ang=%.4f want 120", res.Converged, got)
		}
	})

	// Near-pole fixed-vs-fixed violation: [0, 179] at 180° MUST be unsatisfied.
	t.Run("near_pole_fixed_unsatisfied", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi)})
		c2.Fixed = true
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitAngle, Min: 0, Max: 179,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if res.Converged || res.MateStates["m1"].Status != "unsatisfied" {
			t.Fatalf("expected unsatisfied for 180° vs [0,179], got conv=%v mate=%+v", res.Converged, res.MateStates["m1"])
		}
	})

	// Degenerate 0°, 180°, and 45° equal bounds.
	t.Run("degenerate_equal_bounds", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			startDeg float64
			target   float64
			wantDOF  int
		}{
			{"eq_0_from_180", 180, 0, 4},
			{"eq_180_from_0", 0, 180, 4},
			{"eq_45_from_0", 0, 45, 5},
			{"eq_45_from_180", 180, 45, 5},
		} {
			asm, _, c2 := limitBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), tc.startDeg*math.Pi/180)})
			asm.Mates = []*Mate{{
				ID: "m1", Kind: MateLimitAngle, Min: tc.target, Max: tc.target,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			}}
			res := SolveAssembly(asm, AssemblySolveOptions{})
			got := angleDegBetween(V3(0, 0, 1), c2.Pose.TransformDir(V3(0, 0, 1)))
			if !res.Converged || math.Abs(got-tc.target) > 1e-3 || res.CompDOF["c2"].RemainingDOF != tc.wantDOF {
				t.Fatalf("%s: conv=%v ang=%.4f want %.1f dof=%+v want %d", tc.name, res.Converged, got, tc.target, res.CompDOF["c2"], tc.wantDOF)
			}
		}
	})
}

func TestLimitMateRedundancyAndRank(t *testing.T) {
	// 1. Piston-cylinder: Concentric + plane-plane LimitDistance [10, 50].
	// Must NOT flag redundant/over_defined; RemainingDOF must be 2 (slide + spin).
	t.Run("piston_cylinder_not_redundant", func(t *testing.T) {
		for _, startZ := range []float64{5, 25, 80} {
			asm, _, c2 := limitBlockAsm(Pose{Pos: V3(12, -8, startZ), Rot: QuatFromAxisAngle(V3(1, 1, 0), 0.3)})
			asm.Mates = []*Mate{
				{
					ID: "mConc", Kind: MateConcentric, Alignment: "aligned",
					RefA: cylRef("c1", Vec3{}, V3(0, 0, 1), 10),
					RefB: cylRef("c2", Vec3{}, V3(0, 0, 1), 10),
				},
				{
					ID: "mLim", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 50,
					RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
					RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
				},
			}
			res := SolveAssembly(asm, AssemblySolveOptions{})
			if !res.Converged || res.Status != "under_defined" {
				t.Fatalf("startZ=%v: conv=%v status=%s msg=%s", startZ, res.Converged, res.Status, res.Message)
			}
			if res.MateStates["mConc"].Status != "satisfied" || res.MateStates["mLim"].Status != "satisfied" {
				t.Fatalf("startZ=%v: unexpected mate states: %+v", startZ, res.MateStates)
			}
			dof := res.CompDOF["c2"]
			if dof.RemainingDOF != 2 || dof.TransDOF != 1 || dof.RotDOF != 1 {
				t.Fatalf("startZ=%v: dof=%+v want rem=2 trans=1 rot=1", startZ, dof)
			}
			wantZ := math.Max(10, math.Min(50, startZ))
			if math.Abs(c2.Pose.Pos.Z-wantZ) > 1e-4 {
				t.Fatalf("startZ=%v: Z=%v want %v", startZ, c2.Pose.Pos.Z, wantZ)
			}
		}
	})

	// 2. Hinge on arbitrary tilted axis: Concentric + Coincident + LimitAngle [15, 120] from 0° and 180°.
	t.Run("hinge_arbitrary_axis_0_and_180", func(t *testing.T) {
		hingeAxis := V3(1, 2, -1).Unit()
		pl := PlaneFromNormal(Vec3{}, hingeAxis)
		faceNormal := pl.XDir
		for _, tc := range []struct {
			name     string
			startDeg float64
			wantDeg  float64
		}{
			{"from_0", 0, 15},
			{"from_180", 180, 120},
			{"inside_60", 60, 60},
		} {
			asm, _, c2 := limitBlockAsm(Pose{Pos: Vec3{}, Rot: QuatFromAxisAngle(hingeAxis, tc.startDeg*math.Pi/180)})
			asm.Mates = []*Mate{
				{
					ID: "mConc", Kind: MateConcentric, Alignment: "aligned",
					RefA: cylRef("c1", Vec3{}, hingeAxis, 10),
					RefB: cylRef("c2", Vec3{}, hingeAxis, 10),
				},
				{
					ID: "mCoinc", Kind: MateCoincident, Alignment: "aligned",
					RefA: planeRef("c1", Vec3{}, hingeAxis),
					RefB: planeRef("c2", Vec3{}, hingeAxis),
				},
				{
					ID: "mAng", Kind: MateLimitAngle, Min: 15, Max: 120,
					RefA: planeRef("c1", Vec3{}, faceNormal),
					RefB: planeRef("c2", Vec3{}, faceNormal),
				},
			}
			res := SolveAssembly(asm, AssemblySolveOptions{})
			got := angleDegBetween(faceNormal, c2.Pose.TransformDir(faceNormal))
			if !res.Converged || math.Abs(got-tc.wantDeg) > 1e-3 {
				t.Fatalf("%s: conv=%v ang=%.4f want %.1f resid=%g", tc.name, res.Converged, got, tc.wantDeg, res.MaxResid)
			}
			dof := res.CompDOF["c2"]
			if dof.RemainingDOF != 1 || dof.TransDOF != 0 || dof.RotDOF != 1 || res.Status != "under_defined" {
				t.Fatalf("%s: dof=%+v status=%s", tc.name, dof, res.Status)
			}
		}
	})

	// 3. Disjoint limit intervals -> unsatisfied.
	t.Run("disjoint_limits_unsatisfied", func(t *testing.T) {
		asm, _, _ := limitBlockAsm(Pose{Pos: V3(0, 0, 25), Rot: IdentityQuat()})
		asm.Mates = []*Mate{
			{
				ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 20,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
			{
				ID: "m2", Kind: MateLimitDistance, Alignment: "aligned", Min: 30, Max: 40,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if res.Converged || res.Status != "unsatisfied" {
			t.Fatalf("expected unsatisfied for disjoint limits, got conv=%v status=%s", res.Converged, res.Status)
		}
	})

	// 4. Equality mate on boundary of limit mate is satisfied and not falsely redundant.
	t.Run("equality_on_limit_boundary", func(t *testing.T) {
		asm, _, _ := limitBlockAsm(Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()})
		asm.Mates = []*Mate{
			{
				ID: "mEq", Kind: MateDistance, Alignment: "aligned", Value: 20,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
			{
				ID: "mLim", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 20,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		if !res.Converged || res.MateStates["mEq"].Status != "satisfied" || res.MateStates["mLim"].Status != "satisfied" {
			t.Fatalf("conv=%v states=%+v", res.Converged, res.MateStates)
		}
	})
}

func TestLimitMateDragAndMechanicalLinkage(t *testing.T) {
	// 1. Piston drag: free inside [10, 50], clamps hard at 10 and 50 even for far targets, then returns inside.
	t.Run("drag_piston_distance_limit", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(0, 0, 25), Rot: IdentityQuat()})
		asm.Mates = []*Mate{
			{
				ID: "mConc", Kind: MateConcentric, Alignment: "aligned",
				RefA: cylRef("c1", Vec3{}, V3(0, 0, 1), 10),
				RefB: cylRef("c2", Vec3{}, V3(0, 0, 1), 10),
			},
			{
				ID: "mLim", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 50,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		}
		steps := []struct {
			target Vec3
			wantZ  float64
			tol    float64
		}{
			{V3(15, -10, 35), 35, 0.5},
			{V3(0, 0, 120), 50, 1e-4},
			{V3(0, 0, 1000), 50, 1e-4},
			{V3(0, 0, -80), 10, 1e-4},
			{V3(0, 0, 28), 28, 0.5},
		}
		for i, st := range steps {
			tgt := st.target
			res := SolveAssembly(asm, AssemblySolveOptions{
				DragCompID:    "c2",
				DragTargetPos: &tgt,
				SkipDOF:       true,
			})
			if !res.Converged || res.MaxResid > 1e-5 {
				t.Fatalf("step %d: conv=%v resid=%g", i, res.Converged, res.MaxResid)
			}
			if math.Hypot(c2.Pose.Pos.X, c2.Pose.Pos.Y) > 1e-4 {
				t.Fatalf("step %d: drifted off axis %v", i, c2.Pose.Pos)
			}
			if math.Abs(c2.Pose.Pos.Z-st.wantZ) > st.tol {
				t.Fatalf("step %d: Z=%.4f want %.4f (tol %.4f)", i, c2.Pose.Pos.Z, st.wantZ, st.tol)
			}
		}
	})

	// 2. Hinge rotational drag with LimitAngle [15, 120].
	t.Run("drag_hinge_angle_limit", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: Vec3{}, Rot: QuatFromAxisAngle(V3(1, 0, 0), 45*math.Pi/180)})
		asm.Mates = []*Mate{
			{
				ID: "mConc", Kind: MateConcentric, Alignment: "aligned",
				RefA: cylRef("c1", Vec3{}, V3(1, 0, 0), 10),
				RefB: cylRef("c2", Vec3{}, V3(1, 0, 0), 10),
			},
			{
				ID: "mCoinc", Kind: MateCoincident, Alignment: "aligned",
				RefA: planeRef("c1", Vec3{}, V3(1, 0, 0)),
				RefB: planeRef("c2", Vec3{}, V3(1, 0, 0)),
			},
			{
				ID: "mAng", Kind: MateLimitAngle, Min: 15, Max: 120,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
		}
		steps := []struct {
			deg  float64
			want float64
			tol  float64
		}{
			{75, 75, 1.0},
			{155, 120, 0.05},
			{2, 15, 0.05},
			{50, 50, 1.0},
		}
		for i, st := range steps {
			q := QuatFromAxisAngle(V3(1, 0, 0), st.deg*math.Pi/180)
			res := SolveAssembly(asm, AssemblySolveOptions{
				DragCompID:    "c2",
				DragTargetRot: &q,
				SkipDOF:       true,
			})
			got := angleDegBetween(V3(0, 0, 1), c2.Pose.TransformDir(V3(0, 0, 1)))
			if !res.Converged || res.MaxResid > 1e-4 {
				t.Fatalf("step %d: conv=%v resid=%g ang=%.3f", i, res.Converged, res.MaxResid, got)
			}
			if math.Abs(got-st.want) > st.tol {
				t.Fatalf("step %d: ang=%.4f want %.4f (tol %.4f)", i, got, st.want, st.tol)
			}
		}
	})

	// 3. Mechanical Screw + LimitDistance linkage: DriveMate succeeds inside [0, 10] and stops/rolls back past 10.
	t.Run("screw_drive_stopped_by_limit_distance", func(t *testing.T) {
		doc := NewAssemblyDoc("screw_limit")
		nut := &AssemblyComponent{ID: "nut", Name: "Nut<1>", PartName: "Nut", InstanceNum: 1, Pose: IdentityPose(), Fixed: true}
		bolt := &AssemblyComponent{ID: "bolt", Name: "Bolt<1>", PartName: "Bolt", InstanceNum: 1, Pose: IdentityPose(), Fixed: false}
		doc.Components = []*AssemblyComponent{nut, bolt}
		mConc := &Mate{
			ID: "mConc", Name: "同轴", Kind: MateConcentric, Alignment: "aligned",
			RefA: cylRef("nut", Vec3{}, V3(0, 0, 1), 5),
			RefB: cylRef("bolt", Vec3{}, V3(0, 0, 1), 5),
		}
		mScrew := &Mate{
			ID: "mScrew", Name: "螺旋", Kind: MateScrew, Value: 4.0, // 4 mm/rev
			RefA: axisRef("bolt", Vec3{}, V3(0, 0, 1)),
			RefB: axisRef("nut", Vec3{}, V3(0, 0, 1)),
		}
		mLim := &Mate{
			ID: "mLim", Name: "行程限位", Kind: MateLimitDistance, Alignment: "aligned", Min: 0, Max: 10,
			RefA: planeRef("nut", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("bolt", Vec3{}, V3(0, 0, 1)),
		}
		doc.Mates = []*Mate{mConc, mScrew, mLim}
		if err := mScrew.ResetTransmission(doc); err != nil {
			t.Fatalf("ResetTransmission: %v", err)
		}
		// 2 revolutions -> 8 mm travel (inside [0, 10]) -> succeeds!
		if err := doc.DriveMate("mScrew", "A", 720); err != nil {
			t.Fatalf("expected 8mm drive to succeed, got %v", err)
		}
		if math.Abs(bolt.Pose.Pos.Z-8.0) > 1e-4 {
			t.Fatalf("bolt Z=%v want 8", bolt.Pose.Pos.Z)
		}
		// Another 1 revolution -> 12 mm > 10 mm -> must fail and preserve Z=8!
		err := doc.DriveMate("mScrew", "A", 360)
		if err == nil || !strings.Contains(err.Error(), "行程限位") {
			t.Fatalf("expected drive blocked by 行程限位, got err=%v", err)
		}
		if math.Abs(bolt.Pose.Pos.Z-8.0) > 1e-4 {
			t.Fatalf("failed drive mutated bolt Z=%v want 8", bolt.Pose.Pos.Z)
		}
	})

	// 4. JSON round-trip for Min/Max and MateKind.
	t.Run("json_roundtrip", func(t *testing.T) {
		asm, _, _ := limitBlockAsm(Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()})
		asm.Mates = []*Mate{
			{
				ID: "m1", Name: "限位距离1", Kind: MateLimitDistance, Alignment: "aligned", Min: 5.5, Max: 42.25,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
			{
				ID: "m2", Name: "限位角度1", Kind: MateLimitAngle, Min: 15, Max: 135, Flip: true,
				RefA: planeRef("c1", Vec3{}, V3(1, 0, 0)),
				RefB: planeRef("c2", Vec3{}, V3(1, 0, 0)),
			},
		}
		data, err := MarshalAssembly(asm)
		if err != nil {
			t.Fatalf("MarshalAssembly: %v", err)
		}
		raw := string(data)
		if !strings.Contains(raw, `"limitDistance"`) || !strings.Contains(raw, `"limitAngle"`) ||
			!strings.Contains(raw, `"min": 5.5`) || !strings.Contains(raw, `"max": 42.25`) {
			t.Fatalf("unexpected JSON output:\n%s", raw)
		}
		loaded, err := UnmarshalAssembly(data)
		if err != nil {
			t.Fatalf("UnmarshalAssembly: %v", err)
		}
		if len(loaded.Mates) != 2 || loaded.Mates[0].Kind != MateLimitDistance ||
			loaded.Mates[0].Min != 5.5 || loaded.Mates[0].Max != 42.25 ||
			loaded.Mates[1].Kind != MateLimitAngle || loaded.Mates[1].Min != 15 || loaded.Mates[1].Max != 135 {
			t.Fatalf("roundtrip mismatch: %+v, %+v", loaded.Mates[0], loaded.Mates[1])
		}
	})
}

func TestLimitMateAdditionalPairsAndChains(t *testing.T) {
	// Axis-point radial limit distance.
	t.Run("axis_point_radial", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(50, 0, 12), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitDistance, Min: 10, Max: 30,
			RefA: axisRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: pointRef("c2", Vec3{}),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		radial := math.Hypot(c2.Pose.Pos.X, c2.Pose.Pos.Y)
		if !res.Converged || math.Abs(radial-30) > 1e-5 || math.Abs(c2.Pose.Pos.Z-12) > 1e-5 {
			t.Fatalf("conv=%v pos=%v want radial=30 Z=12", res.Converged, c2.Pose.Pos)
		}
		if res.CompDOF["c2"].RemainingDOF != 6 {
			t.Fatalf("DOF=%d want 6", res.CompDOF["c2"].RemainingDOF)
		}
	})

	// Plane-axis limit angle.
	t.Run("plane_axis_angle", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLimitAngle, Min: 30, Max: 60,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: axisRef("c2", Vec3{}, V3(0, 0, 1)),
		}}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		got := angleDegBetween(V3(0, 0, 1), c2.Pose.TransformDir(V3(0, 0, 1)))
		if !res.Converged || math.Abs(got-30) > 1e-3 {
			t.Fatalf("conv=%v ang=%.4f want 30", res.Converged, got)
		}
	})

	// Chained two free bodies with limit distance.
	t.Run("chained_free_bodies", func(t *testing.T) {
		asm := NewAssemblyDoc("chain")
		c1 := &AssemblyComponent{ID: "c1", Name: "C1", PartName: "C", InstanceNum: 1, Pose: IdentityPose(), Fixed: true}
		c2 := &AssemblyComponent{ID: "c2", Name: "C2", PartName: "C", InstanceNum: 2, Pose: Pose{Pos: V3(0, 0, 5), Rot: IdentityQuat()}, Fixed: false}
		c3 := &AssemblyComponent{ID: "c3", Name: "C3", PartName: "C", InstanceNum: 3, Pose: Pose{Pos: V3(0, 0, 80), Rot: IdentityQuat()}, Fixed: false}
		asm.Components = []*AssemblyComponent{c1, c2, c3}
		asm.Mates = []*Mate{
			{
				ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 20,
				RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			},
			{
				ID: "m2", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 20,
				RefA: planeRef("c2", Vec3{}, V3(0, 0, 1)),
				RefB: planeRef("c3", Vec3{}, V3(0, 0, 1)),
			},
		}
		res := SolveAssembly(asm, AssemblySolveOptions{})
		d12 := c2.Pose.Pos.Z - c1.Pose.Pos.Z
		d23 := c3.Pose.Pos.Z - c2.Pose.Pos.Z
		if !res.Converged || d12 < 10-1e-4 || d12 > 20+1e-4 || d23 < 10-1e-4 || d23 > 20+1e-4 {
			t.Fatalf("conv=%v d12=%.4f d23=%.4f", res.Converged, d12, d23)
		}
		if res.TotalDOF != 8 { // 2 free bodies * 4 DOF each
			t.Fatalf("TotalDOF=%d want 8", res.TotalDOF)
		}
	})
}
