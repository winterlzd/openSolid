package cad

import (
	"math"
	"testing"
)

func alignComp(id string, fixed bool, pose Pose) *AssemblyComponent {
	return &AssemblyComponent{ID: id, Name: id, PartName: id, InstanceNum: 1, Pose: pose.Normalized(), Fixed: fixed}
}

func alignCyl(id string, pt, axis Vec3) MateRef {
	return MateRef{ComponentID: id, RefKind: "face", LocalPoint: pt, LocalAxis: axis, LocalNormal: axis, Radius: 10}
}

func alignPlane(id string, pt, n Vec3) MateRef {
	return MateRef{ComponentID: id, RefKind: "face", LocalPoint: pt, LocalNormal: n}
}

func alignSignFor(a string) float64 {
	if a == "antiAligned" {
		return -1
	}
	return 1
}

func alignRotErr(got, want Quat) float64 {
	return QuatToRotVec(want.Normalize().Conj().Mul(got.Normalize())).Len()
}

func alignRadialErr(pA, uA, pB Vec3) float64 {
	d := pB.Sub(pA)
	return d.Sub(uA.Scale(d.Dot(uA))).Len()
}

func alignSwap(rev bool, a, b MateRef) (MateRef, MateRef) {
	if rev {
		return b, a
	}
	return a, b
}

func alignSolve(comps []*AssemblyComponent, mates ...*Mate) AssemblySolveResult {
	doc := NewAssemblyDoc("align")
	doc.Components, doc.Mates = comps, mates
	return SolveAssembly(doc, AssemblySolveOptions{})
}

func TestAssemblyAlignment_FixedOppositeUnsatisfied(t *testing.T) {
	pBase := Pose{Pos: V3(12, -8, 5), Rot: QuatFromAxisAngle(V3(1, -2, 1), 0.9)}
	cases := []struct {
		name string
		kind MateKind
		a, b MateRef
	}{
		{"parallel", MateParallel, alignPlane("a", V3(0, 0, 50), V3(0, 0, 1)), alignPlane("b", V3(0, 0, 50), V3(0, 0, 1))},
		{"coincident_plane", MateCoincident, alignPlane("a", Vec3{}, V3(0, 0, 1)), alignPlane("b", Vec3{}, V3(0, 0, 1))},
		{"concentric", MateConcentric, alignCyl("a", V3(0, 0, 50), V3(0, 0, 1)), alignCyl("b", V3(0, 0, -50), V3(0, 0, 1))},
		{"distance_plane", MateDistance, alignPlane("a", Vec3{}, V3(0, 0, 1)), alignPlane("b", Vec3{}, V3(0, 0, 1))},
		{"distance_axis", MateDistance, MateRef{ComponentID: "a", RefKind: "axis", LocalAxis: V3(0, 0, 1)}, MateRef{ComponentID: "b", RefKind: "axis", LocalAxis: V3(0, 0, 1)}},
	}
	for _, tc := range cases {
		for _, align := range []string{"aligned", "antiAligned"} {
			badRot := IdentityQuat()
			if align == "aligned" {
				badRot = QuatFromAxisAngle(V3(1, 0, 0), math.Pi)
			}
			res := alignSolve([]*AssemblyComponent{alignComp("a", true, pBase), alignComp("b", true, pBase.Mul(Pose{Rot: badRot}))}, &Mate{ID: "m", Kind: tc.kind, Alignment: align, RefA: tc.a, RefB: tc.b})
			if res.Converged || res.Status != "unsatisfied" || res.MateStates["m"].Status != "unsatisfied" {
				t.Fatalf("%s/%s: want unsatisfied, got conv=%v status=%s mate=%+v", tc.name, align, res.Converged, res.Status, res.MateStates["m"])
			}
		}
	}
}

func TestAssemblyAlignment_LockedSpinAntipode(t *testing.T) {
	pBase := Pose{Pos: V3(-20, 35, 10), Rot: QuatFromAxisAngle(V3(-1, 1, 2), 1.05)}
	for _, align := range []string{"aligned", "antiAligned"} {
		wantRel := Pose{Pos: V3(0, 0, 25), Rot: QuatFromAxisAngle(V3(0, 0, 1), 0.7)}
		if align == "antiAligned" {
			wantRel.Rot = QuatFromAxisAngle(V3(1, 0, 0), math.Pi).Mul(wantRel.Rot).Normalize()
		}
		wantMove := pBase.Mul(wantRel)
		initMove := Pose{Pos: wantMove.Pos.Add(pBase.TransformDir(V3(30, -20, 40))), Rot: wantMove.Rot.Mul(QuatFromAxisAngle(V3(0, 0, 1), math.Pi)).Normalize()}
		for _, rev := range []bool{false, true} {
			mov := alignComp("mov", false, initMove)
			refA, refB := alignSwap(rev, alignCyl("fix", V3(0, 0, 10), V3(0, 0, 1)), alignCyl("mov", V3(0, 0, 10), V3(0, 0, 1)))
			lockRel := wantRel
			if rev {
				lockRel = wantRel.Inverse()
			}
			res := alignSolve([]*AssemblyComponent{alignComp("fix", true, pBase), mov}, &Mate{ID: "m", Kind: MateConcentric, Alignment: align, LockRotation: true, LockRelPose: &lockRel, RefA: refA, RefB: refB})
			uA, uB := pBase.TransformDir(V3(0, 0, 1)).Unit(), mov.Pose.TransformDir(V3(0, 0, 1)).Unit()
			radErr := alignRadialErr(pBase.TransformPoint(V3(0, 0, 10)), uA, mov.Pose.TransformPoint(V3(0, 0, 10)))
			dof := res.CompDOF["mov"]
			if !res.Converged || alignRotErr(mov.Pose.Rot, wantMove.Rot) > 1e-4 || radErr > 1e-4 || alignSignFor(align)*uA.Dot(uB) < 1-1e-6 || dof.RemainingDOF != 1 || dof.TransDOF != 1 || dof.RotDOF != 0 {
				t.Fatalf("%s rev=%v: conv=%v resid=%g rotErr=%g radErr=%g dof=%+v", align, rev, res.Converged, res.MaxResid, alignRotErr(mov.Pose.Rot, wantMove.Rot), radErr, dof)
			}
		}
	}
}

func TestAssemblyAlignment_SwappedParallelHoles(t *testing.T) {
	const d = 100.0
	pBase := Pose{Pos: V3(-25, 35, -10), Rot: QuatFromAxisAngle(V3(0.4, 0.7, -0.5), 1.12)}
	for _, align := range []string{"aligned", "antiAligned"} {
		wantRot := IdentityQuat()
		if align == "antiAligned" {
			wantRot = QuatFromAxisAngle(V3(1, 0, 0), math.Pi)
		}
		wantMove := pBase.Mul(Pose{Pos: V3(0, 0, 20), Rot: wantRot})
		initMove := Pose{Pos: wantMove.Pos, Rot: wantMove.Rot.Mul(QuatFromAxisAngle(V3(0, 0, 1), math.Pi)).Normalize()}
		for _, rev := range []bool{false, true} {
			mov := alignComp("mov", false, initMove)
			a1, b1 := alignSwap(rev, alignCyl("fix", V3(-0.5*d, 0, 0), V3(0, 0, 1)), alignCyl("mov", V3(-0.5*d, 0, 0), V3(0, 0, 1)))
			a2, b2 := alignSwap(rev, alignCyl("fix", V3(0.5*d, 0, 0), V3(0, 0, 1)), alignCyl("mov", V3(0.5*d, 0, 0), V3(0, 0, 1)))
			res := alignSolve([]*AssemblyComponent{alignComp("fix", true, pBase), mov}, &Mate{ID: "m1", Kind: MateConcentric, Alignment: align, RefA: a1, RefB: b1}, &Mate{ID: "m2", Kind: MateConcentric, Alignment: align, RefA: a2, RefB: b2})
			uA, uB := pBase.TransformDir(V3(0, 0, 1)).Unit(), mov.Pose.TransformDir(V3(0, 0, 1)).Unit()
			r1 := alignRadialErr(pBase.TransformPoint(V3(-0.5*d, 0, 0)), uA, mov.Pose.TransformPoint(V3(-0.5*d, 0, 0)))
			r2 := alignRadialErr(pBase.TransformPoint(V3(0.5*d, 0, 0)), uA, mov.Pose.TransformPoint(V3(0.5*d, 0, 0)))
			dof := res.CompDOF["mov"]
			if !res.Converged || alignRotErr(mov.Pose.Rot, wantMove.Rot) > 1e-4 || r1 > 1e-4 || r2 > 1e-4 || alignSignFor(align)*uA.Dot(uB) < 1-1e-6 || dof.RemainingDOF != 1 || dof.TransDOF != 1 || dof.RotDOF != 0 {
				t.Fatalf("%s rev=%v: conv=%v resid=%g rotErr=%g r=(%g,%g) dof=%+v", align, rev, res.Converged, res.MaxResid, alignRotErr(mov.Pose.Rot, wantMove.Rot), r1, r2, dof)
			}
		}
	}
}

func TestAssemblyAlignment_OrthogonalFarAxes(t *testing.T) {
	const L = 500.0
	pBase := Pose{Pos: V3(200, -150, 100), Rot: QuatFromAxisAngle(V3(1, -2, 1), 0.87)}
	combos := []struct {
		a1, a2  string
		wantRel Pose
	}{
		{"aligned", "aligned", Pose{Rot: IdentityQuat()}},
		{"aligned", "antiAligned", Pose{Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi)}},
		{"antiAligned", "aligned", Pose{Pos: V3(0, 0, 2*L), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi)}},
		{"antiAligned", "antiAligned", Pose{Pos: V3(0, 0, 2*L), Rot: QuatFromAxisAngle(V3(0, 1, 0), math.Pi)}},
	}
	for _, c := range combos {
		wantMove := pBase.Mul(c.wantRel)
		initMove := Pose{Pos: wantMove.Pos.Add(V3(L, -L, L)), Rot: QuatFromAxisAngle(V3(1, 1, 1), math.Pi).Mul(wantMove.Rot).Normalize()}
		for _, rev := range []bool{false, true} {
			mov := alignComp("mov", false, initMove)
			a1, b1 := alignSwap(rev, alignCyl("fix", Vec3{}, V3(0, 0, 1)), alignCyl("mov", Vec3{}, V3(0, 0, 1)))
			a2, b2 := alignSwap(rev, alignCyl("fix", V3(0, 0, L), V3(1, 0, 0)), alignCyl("mov", V3(0, 0, L), V3(1, 0, 0)))
			res := alignSolve([]*AssemblyComponent{alignComp("fix", true, pBase), mov}, &Mate{ID: "m1", Kind: MateConcentric, Alignment: c.a1, RefA: a1, RefB: b1}, &Mate{ID: "m2", Kind: MateConcentric, Alignment: c.a2, RefA: a2, RefB: b2})
			d1 := alignSignFor(c.a1) * pBase.TransformDir(V3(0, 0, 1)).Unit().Dot(mov.Pose.TransformDir(V3(0, 0, 1)).Unit())
			d2 := alignSignFor(c.a2) * pBase.TransformDir(V3(1, 0, 0)).Unit().Dot(mov.Pose.TransformDir(V3(1, 0, 0)).Unit())
			dof := res.CompDOF["mov"]
			if !res.Converged || res.Status != "fully_defined" || mov.Pose.Pos.Dist(wantMove.Pos) > 1e-3 || alignRotErr(mov.Pose.Rot, wantMove.Rot) > 1e-4 || d1 < 1-1e-6 || d2 < 1-1e-6 || dof.RemainingDOF != 0 {
				t.Fatalf("%s/%s rev=%v: conv=%v status=%s posErr=%g rotErr=%g dots=(%.6f,%.6f) dof=%+v", c.a1, c.a2, rev, res.Converged, res.Status, mov.Pose.Pos.Dist(wantMove.Pos), alignRotErr(mov.Pose.Rot, wantMove.Rot), d1, d2, dof)
			}
		}
	}
}
