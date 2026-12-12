package cad

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestQuatAndPoseMathRoundTrip(t *testing.T) {
	// Small-angle Taylor branch + general rotation exp/log round-trip.
	vecs := []Vec3{
		V3(0, 0, 0),
		V3(1e-10, -2e-10, 3e-10),
		V3(0.3, -0.5, 0.7),
		V3(0, math.Pi/2, 0),
		V3(1.2, 0.4, -0.9),
	}
	for _, w := range vecs {
		q := QuatFromRotVec(w)
		w2 := QuatToRotVec(q)
		if w.Dist(w2) > 1e-10 {
			t.Fatalf("exp/log mismatch for %v: got %v (diff %.3e)", w, w2, w.Dist(w2))
		}
	}

	// Pose -> Mat4 -> Pose round-trip + Mul/Inverse identity.
	p1 := Pose{Pos: V3(12.5, -4.2, 33.1), Rot: QuatFromAxisAngle(V3(1, 2, -1), 1.13)}
	p2 := Pose{Pos: V3(-7.0, 18.0, 2.5), Rot: QuatFromAxisAngle(V3(0, 1, 1), -0.65)}

	m1 := p1.ToMat4()
	p1Back := PoseFromMat4(m1)
	if p1.Pos.Dist(p1Back.Pos) > 1e-10 {
		t.Fatalf("PoseFromMat4 pos mismatch: %v vs %v", p1.Pos, p1Back.Pos)
	}
	pt := V3(3, -5, 7)
	if p1.TransformPoint(pt).Dist(m1.Transform(pt)) > 1e-10 {
		t.Fatalf("Pose.TransformPoint != Mat4.Transform")
	}
	if p1.TransformPoint(pt).Dist(p1Back.TransformPoint(pt)) > 1e-10 {
		t.Fatalf("PoseFromMat4 rot mismatch")
	}

	id := p1.Mul(p1.Inverse())
	if id.Pos.Len() > 1e-10 || QuatToRotVec(id.Rot).Len() > 1e-10 {
		t.Fatalf("p * p^-1 != identity: %+v", id)
	}
	comp := p1.Mul(p2)
	if comp.TransformPoint(pt).Dist(p1.TransformPoint(p2.TransformPoint(pt))) > 1e-10 {
		t.Fatalf("Pose.Mul composition mismatch")
	}
}

func TestPresetPartsWatertight(t *testing.T) {
	kinds := []string{"plate", "block", "shaft", "collar", "bracket", "gear20", "gear40"}
	for _, k := range kinds {
		doc := NewPresetPart(k)
		res := doc.Rebuild()
		if res.Error != "" || len(res.Bodies) == 0 {
			t.Fatalf("preset %q failed rebuild: err=%q bodies=%d", k, res.Error, len(res.Bodies))
		}
		if res.Volume <= 0 {
			t.Fatalf("preset %q non-positive volume: %v", k, res.Volume)
		}
		for _, b := range res.Bodies {
			d := b.Diagnose()
			if d.OpenEdges != 0 || d.Inverted {
				t.Fatalf("preset %q mesh diagnose bad: %+v", k, d)
			}
		}
	}
}

func TestAssemblyCoincidentAndConcentricShaftInHole(t *testing.T) {
	asm := NewAssemblyDoc("轴孔配合")
	plateDoc := NewPresetPart("plate") // 80x60x12, hole R=10 along Z at (0,0), top face Z=12
	shaftDoc := NewPresetPart("shaft") // R=10, length=60 along Z, bottom face Z=0

	c1 := &AssemblyComponent{
		ID: "c1", Name: "安装板<1>", PartName: "安装板", InstanceNum: 1,
		EmbeddedPart: plateDoc, Pose: IdentityPose(), Fixed: true, Density: 7850,
	}
	// Start shaft wildly displaced and tilted (including near-inverted test).
	c2 := &AssemblyComponent{
		ID: "c2", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1,
		EmbeddedPart: shaftDoc,
		Pose: Pose{
			Pos: V3(45, -30, 50),
			Rot: QuatFromAxisAngle(V3(1, 1, 0), 1.4),
		},
		Fixed: false, Density: 7850,
	}
	asm.Components = []*AssemblyComponent{c1, c2}

	// Concentric: plate hole axis (Z through origin) and shaft cylinder axis (Z through origin).
	mConc := &Mate{
		ID: "m1", Name: "同轴心1", Kind: MateConcentric,
		RefA:      MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 6), LocalAxis: V3(0, 0, 1), LocalNormal: V3(0, 0, 1), Radius: 10},
		RefB:      MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalAxis: V3(0, 0, 1), LocalNormal: V3(0, 0, 1), Radius: 10},
		Alignment: "aligned",
	}
	// Coincident: plate top face (Z=12, normal +Z) meets shaft bottom face (Z=0, normal -Z) anti-aligned.
	mCoinc := &Mate{
		ID: "m2", Name: "重合1", Kind: MateCoincident,
		RefA:      MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 12), LocalNormal: V3(0, 0, 1)},
		RefB:      MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(0, 0, -1)},
		Alignment: "antiAligned",
	}
	asm.Mates = []*Mate{mConc, mCoinc}

	res := asm.Rebuild(nil)
	if !res.Solve.Converged || res.Solve.MaxResid > 1e-6 {
		t.Fatalf("solve failed: converged=%v maxResid=%g msg=%s", res.Solve.Converged, res.Solve.MaxResid, res.Solve.Message)
	}
	// Verify shaft bottom origin sits at (0, 0, 12) and +Z axis aligns with +Z.
	if c2.Pose.Pos.Dist(V3(0, 0, 12)) > 1e-5 {
		t.Fatalf("shaft pos = %v, want (0, 0, 12)", c2.Pose.Pos)
	}
	shaftZ := c2.Pose.TransformDir(V3(0, 0, 1))
	if shaftZ.Dot(V3(0, 0, 1)) < 1-1e-6 {
		t.Fatalf("shaft axis = %v, want (0, 0, 1)", shaftZ)
	}

	// Verify DOF == 1 (pure spin around Z: TransDOF=0, RotDOF=1).
	dof2 := res.Solve.CompDOF["c2"]
	if dof2.RemainingDOF != 1 || dof2.TransDOF != 0 || dof2.RotDOF != 1 || dof2.Status != "under_defined" || dof2.Prefix != "(-)" {
		t.Fatalf("shaft DOF = %+v, want Remaining=1 Trans=0 Rot=1 under_defined (-)", dof2)
	}

	// Now enable LockRotation on concentric mate -> DOF must become 0 (fully_defined, "").
	mConc.LockRotation = true
	mConc.LockRelPose = nil
	resLocked := asm.Rebuild(nil)
	if !resLocked.Solve.Converged || resLocked.Solve.MaxResid > 1e-6 {
		t.Fatalf("locked solve failed: %+v", resLocked.Solve)
	}
	dofLocked := resLocked.Solve.CompDOF["c2"]
	if dofLocked.RemainingDOF != 0 || dofLocked.Status != "fully_defined" || dofLocked.Prefix != "" {
		t.Fatalf("locked shaft DOF = %+v, want Remaining=0 fully_defined", dofLocked)
	}
}

func TestAssemblyAllTenMateKinds(t *testing.T) {
	makeTwoBlockAsm := func(p2 Pose) (*AssemblyDoc, *AssemblyComponent, *AssemblyComponent) {
		asm := NewAssemblyDoc("mates")
		b := NewPresetPart("block")
		c1 := &AssemblyComponent{ID: "c1", Name: "B<1>", PartName: "B", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true}
		c2 := &AssemblyComponent{ID: "c2", Name: "B<2>", PartName: "B", InstanceNum: 2, EmbeddedPart: b, Pose: p2, Fixed: false}
		asm.Components = []*AssemblyComponent{c1, c2}
		return asm, c1, c2
	}

	// 1. Parallel (including 180-degree saddle escape!)
	t.Run("Parallel", func(t *testing.T) {
		asm, _, c2 := makeTwoBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateParallel, Alignment: "aligned",
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("parallel failed: %+v", r)
		}
		if c2.Pose.TransformDir(V3(0, 0, 1)).Dot(V3(0, 0, 1)) < 1-1e-6 {
			t.Fatalf("parallel normal not aligned: %v", c2.Pose.TransformDir(V3(0, 0, 1)))
		}
		if r.CompDOF["c2"].RemainingDOF != 4 {
			t.Fatalf("parallel DOF = %d, want 4", r.CompDOF["c2"].RemainingDOF)
		}
	})

	// 2. Perpendicular
	t.Run("Perpendicular", func(t *testing.T) {
		asm, _, c2 := makeTwoBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), 0.3)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MatePerpendicular,
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("perpendicular failed: %+v", r)
		}
		if math.Abs(c2.Pose.TransformDir(V3(0, 0, 1)).Dot(V3(0, 0, 1))) > 1e-6 {
			t.Fatalf("not perpendicular")
		}
		if r.CompDOF["c2"].RemainingDOF != 5 {
			t.Fatalf("perpendicular DOF = %d, want 5", r.CompDOF["c2"].RemainingDOF)
		}
	})

	// 3. Tangent (Cyl-Plane and Cyl-Cyl)
	t.Run("TangentCylPlane", func(t *testing.T) {
		asm, _, c2 := makeTwoBlockAsm(Pose{Pos: V3(5, 25, 10), Rot: QuatFromAxisAngle(V3(0, 1, 0), 0.4)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateTangent, Alignment: "aligned",
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalAxis: V3(1, 0, 0), LocalNormal: V3(1, 0, 0), Radius: 10},
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("tangent cyl-plane failed: %+v", r)
		}
		// Cylinder origin Z must be 30 + 10 = 40, and cylinder axis perpendicular to +Z.
		if math.Abs(c2.Pose.Pos.Z-40) > 1e-5 {
			t.Fatalf("tangent cyl-plane Z = %v, want 40", c2.Pose.Pos.Z)
		}
		if math.Abs(c2.Pose.TransformDir(V3(1, 0, 0)).Dot(V3(0, 0, 1))) > 1e-5 {
			t.Fatalf("tangent cyl axis not parallel to plane")
		}
	})

	t.Run("TangentCylCyl", func(t *testing.T) {
		asm, _, c2 := makeTwoBlockAsm(Pose{Pos: V3(35, 10, 5), Rot: QuatFromAxisAngle(V3(1, 0, 0), 0.3)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateTangent, Alignment: "aligned",
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalAxis: V3(0, 0, 1), LocalNormal: V3(0, 0, 1), Radius: 10},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalAxis: V3(0, 0, 1), LocalNormal: V3(0, 0, 1), Radius: 15},
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("tangent cyl-cyl failed: %+v", r)
		}
		radial := math.Hypot(c2.Pose.Pos.X, c2.Pose.Pos.Y)
		if math.Abs(radial-25.0) > 1e-5 {
			t.Fatalf("tangent cyl-cyl radial dist = %v, want 25", radial)
		}
	})

	// 4. Distance (Plane-Plane)
	t.Run("Distance", func(t *testing.T) {
		asm, _, c2 := makeTwoBlockAsm(Pose{Pos: V3(10, 0, 80), Rot: QuatFromAxisAngle(V3(0, 1, 0), 0.5)})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateDistance, Alignment: "aligned", Value: 25.0,
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(0, 0, 1)},
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("distance failed: %+v", r)
		}
		if math.Abs(c2.Pose.Pos.Z-55.0) > 1e-5 {
			t.Fatalf("distance Z = %v, want 55", c2.Pose.Pos.Z)
		}
	})

	// 5. Angle (including starting from exactly parallel where dot gradient vanishes!)
	t.Run("Angle", func(t *testing.T) {
		asm, _, c2 := makeTwoBlockAsm(Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()})
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateAngle, Value: 45.0,
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("angle failed: %+v", r)
		}
		cosAng := c2.Pose.TransformDir(V3(0, 0, 1)).Dot(V3(0, 0, 1))
		gotDeg := math.Acos(math.Max(-1, math.Min(1, cosAng))) * 180 / math.Pi
		if math.Abs(gotDeg-45.0) > 1e-4 {
			t.Fatalf("angle = %.4f deg, want 45", gotDeg)
		}
	})

	// 6. Lock (locks all 6 relative DOFs)
	t.Run("Lock", func(t *testing.T) {
		initPose := Pose{Pos: V3(20, 10, 5), Rot: QuatFromAxisAngle(V3(0, 0, 1), 0.7)}
		asm, c1, c2 := makeTwoBlockAsm(initPose)
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateLock,
			RefA: MateRef{ComponentID: "c1", RefKind: "origin"},
			RefB: MateRef{ComponentID: "c2", RefKind: "origin"},
		}}
		// Capture lock relative pose on first solve.
		r1 := SolveAssembly(asm, AssemblySolveOptions{})
		if !r1.Converged || r1.CompDOF["c2"].RemainingDOF != 0 {
			t.Fatalf("lock solve1 failed: %+v", r1)
		}
		// Move c1 and re-solve: c2 must follow rigidly!
		c1.Pose = Pose{Pos: V3(100, 0, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}
		r2 := SolveAssembly(asm, AssemblySolveOptions{})
		if !r2.Converged || r2.MaxResid > 1e-6 {
			t.Fatalf("lock follow solve failed: %+v", r2)
		}
		want := c1.Pose.Mul(initPose)
		if c2.Pose.Pos.Dist(want.Pos) > 1e-5 {
			t.Fatalf("lock pos = %v, want %v", c2.Pose.Pos, want.Pos)
		}
	})

	// 7. Width (centers tab faces B1/B2 inside groove faces A1/A2)
	t.Run("Width", func(t *testing.T) {
		asm, _, c2 := makeTwoBlockAsm(Pose{Pos: V3(37, 0, 0), Rot: QuatFromAxisAngle(V3(0, 1, 0), 0.25)})
		refC := MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(20, 0, 15), LocalNormal: V3(-1, 0, 0)}
		refD := MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(10, 0, 15), LocalNormal: V3(1, 0, 0)}
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateWidth, Alignment: "aligned",
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(-20, 0, 15), LocalNormal: V3(1, 0, 0)},
			RefC: &refC,
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(-10, 0, 15), LocalNormal: V3(1, 0, 0)},
			RefD: &refD,
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("width failed: %+v", r)
		}
		// Midpoint of c2 X must align with midpoint of c1 X (= 0).
		if math.Abs(c2.Pose.Pos.X) > 1e-5 {
			t.Fatalf("width centered X = %v, want 0", c2.Pose.Pos.X)
		}
	})

	// 8. Symmetric (plane-plane across YZ assembly plane x=0)
	t.Run("Symmetric", func(t *testing.T) {
		asm, c1, c2 := makeTwoBlockAsm(Pose{Pos: V3(-50, 0, 0), Rot: QuatFromAxisAngle(V3(0, 1, 0), 0.3)})
		c1.Pose = Pose{Pos: V3(30, 0, 0), Rot: IdentityQuat()}
		symPlane := MateRef{ComponentID: "", RefKind: "plane", TopoID: "Right", LocalPoint: V3(0, 0, 0), LocalNormal: V3(1, 0, 0)}
		asm.Mates = []*Mate{{
			ID: "m1", Kind: MateSymmetric,
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(1, 0, 0)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(-1, 0, 0)},
			RefC: &symPlane,
		}}
		r := SolveAssembly(asm, AssemblySolveOptions{})
		if !r.Converged || r.MaxResid > 1e-6 {
			t.Fatalf("symmetric failed: %+v", r)
		}
		if math.Abs(c2.Pose.Pos.X-(-30.0)) > 1e-5 {
			t.Fatalf("symmetric X = %v, want -30", c2.Pose.Pos.X)
		}
	})
}

func TestInferDefaultMateRules(t *testing.T) {
	plane := MateRef{RefKind: "face", LocalNormal: V3(0, 0, 1)}
	cyl := MateRef{RefKind: "face", LocalAxis: V3(0, 0, 1), Radius: 10}
	pt := MateRef{RefKind: "vertex"}

	if def, _ := InferDefaultMate(plane, plane); def != MateCoincident {
		t.Fatalf("plane-plane default = %s, want coincident", def)
	}
	if def, _ := InferDefaultMate(cyl, cyl); def != MateConcentric {
		t.Fatalf("cyl-cyl default = %s, want concentric", def)
	}
	if def, _ := InferDefaultMate(plane, cyl); def != MateTangent {
		t.Fatalf("plane-cyl default = %s, want tangent", def)
	}
	if def, _ := InferDefaultMate(pt, plane); def != MateCoincident {
		t.Fatalf("pt-plane default = %s, want coincident", def)
	}
}

func TestInteractiveSoftDragPreservesMates(t *testing.T) {
	asm := NewAssemblyDoc("drag")
	plate := NewPresetPart("plate")
	shaft := NewPresetPart("shaft")
	c1 := &AssemblyComponent{ID: "c1", Name: "P<1>", PartName: "P", InstanceNum: 1, EmbeddedPart: plate, Pose: IdentityPose(), Fixed: true}
	c2 := &AssemblyComponent{ID: "c2", Name: "S<1>", PartName: "S", InstanceNum: 1, EmbeddedPart: shaft, Pose: Pose{Pos: V3(0, 0, 10), Rot: IdentityQuat()}, Fixed: false}
	asm.Components = []*AssemblyComponent{c1, c2}
	// Concentric only -> 2 DOFs: axial slide along Z + spin around Z.
	asm.Mates = []*Mate{{
		ID: "m1", Kind: MateConcentric, Alignment: "aligned",
		RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalAxis: V3(0, 0, 1), Radius: 10},
		RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalAxis: V3(0, 0, 1), Radius: 10},
	}}
	// Drag shaft toward (25, -15, 42) — off-axis X/Y must be rejected by concentric mate, Z must slide to 42!
	target := V3(25, -15, 42)
	r := SolveAssembly(asm, AssemblySolveOptions{
		DragCompID:    "c2",
		DragTargetPos: &target,
		SkipDOF:       true,
	})
	if !r.Converged || r.MaxResid > 1e-5 {
		t.Fatalf("soft drag broke concentric mate: maxResid=%g", r.MaxResid)
	}
	if math.Hypot(c2.Pose.Pos.X, c2.Pose.Pos.Y) > 1e-4 {
		t.Fatalf("shaft drifted off-axis during drag: %v", c2.Pose.Pos)
	}
	if math.Abs(c2.Pose.Pos.Z-42.0) > 0.5 {
		t.Fatalf("shaft did not slide along free Z DOF: Z=%v want ~42", c2.Pose.Pos.Z)
	}
}

func TestOverDefinedAndUnsatisfiedStatus(t *testing.T) {
	// Over-defined (+): Lock + redundant Coincident on a fully constrained component.
	asmOver := NewAssemblyDoc("over")
	b := NewPresetPart("block")
	c1 := &AssemblyComponent{ID: "c1", Name: "B<1>", PartName: "B", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true}
	c2 := &AssemblyComponent{ID: "c2", Name: "B<2>", PartName: "B", InstanceNum: 2, EmbeddedPart: b, Pose: Pose{Pos: V3(0, 0, 30), Rot: IdentityQuat()}, Fixed: false}
	asmOver.Components = []*AssemblyComponent{c1, c2}
	asmOver.Mates = []*Mate{
		{
			ID: "m1", Kind: MateLock,
			RefA: MateRef{ComponentID: "c1", RefKind: "origin"},
			RefB: MateRef{ComponentID: "c2", RefKind: "origin"},
		},
		{
			ID: "m2", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(0, 0, 1)},
		},
	}
	rOver := SolveAssembly(asmOver, AssemblySolveOptions{})
	if rOver.CompDOF["c2"].Status != "over_defined" || rOver.CompDOF["c2"].Prefix != "(+)" {
		t.Fatalf("expected over_defined (+), got %+v", rOver.CompDOF["c2"])
	}

	// Unsatisfied (!): contradictory distances (10 mm and 40 mm between same faces).
	asmBad := NewAssemblyDoc("bad")
	c3 := &AssemblyComponent{ID: "c1", Name: "B<1>", PartName: "B", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true}
	c4 := &AssemblyComponent{ID: "c2", Name: "B<2>", PartName: "B", InstanceNum: 2, EmbeddedPart: b, Pose: Pose{Pos: V3(0, 0, 40), Rot: IdentityQuat()}, Fixed: false}
	asmBad.Components = []*AssemblyComponent{c3, c4}
	asmBad.Mates = []*Mate{
		{
			ID: "m1", Kind: MateDistance, Alignment: "aligned", Value: 10,
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(0, 0, 1)},
		},
		{
			ID: "m2", Kind: MateDistance, Alignment: "aligned", Value: 40,
			RefA: MateRef{ComponentID: "c1", RefKind: "face", LocalPoint: V3(0, 0, 30), LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "c2", RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(0, 0, 1)},
		},
	}
	rBad := SolveAssembly(asmBad, AssemblySolveOptions{})
	if rBad.Converged || rBad.CompDOF["c2"].Status != "unsatisfied" || rBad.CompDOF["c2"].Prefix != "(!)" {
		t.Fatalf("expected unsatisfied (!), got converged=%v comp=%+v", rBad.Converged, rBad.CompDOF["c2"])
	}
}

func TestPatternsExplodeInterferenceMassSectionAndExports(t *testing.T) {
	asm := NewAssemblyDoc("综合测试装配体")
	blockDoc := NewPresetPart("block") // 40 x 40 x 30, vol = 48000 mm^3

	c1 := &AssemblyComponent{
		ID: "c1", Name: "方块<1>", PartName: "方块", InstanceNum: 1,
		EmbeddedPart: blockDoc, Pose: IdentityPose(), Fixed: true, Density: 7850, Material: "合金钢",
	}
	// Overlapping component: shifted +20 along X so overlap box is 20 x 40 x 30 = 24000 mm^3!
	c2 := &AssemblyComponent{
		ID: "c2", Name: "方块<2>", PartName: "方块", InstanceNum: 2,
		EmbeddedPart: blockDoc, Pose: Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()}, Fixed: true, Density: 7850, Material: "合金钢",
	}
	asm.Components = []*AssemblyComponent{c1, c2}

	// Test Interference: overlapping.
	res := asm.Rebuild(nil)
	inter := DetectInterference(asm, res, InterferenceOptions{})
	if !inter.HasInterference || len(inter.Pairs) != 1 {
		t.Fatalf("expected 1 interference pair, got %+v", inter)
	}
	if math.Abs(inter.Pairs[0].Volume-24000.0) > 100.0 {
		t.Fatalf("overlap volume = %.2f, want ~24000", inter.Pairs[0].Volume)
	}
	if inter.Pairs[0].Mesh == nil || inter.Pairs[0].Mesh.Triangles == 0 {
		t.Fatalf("interference visual overlap tessellation missing")
	}

	// Touching (X=40): no volume interference, but detected when IncludeCoincidence=true!
	c2.Pose.Pos = V3(40, 0, 0)
	resTouch := asm.Rebuild(nil)
	interTouchOff := DetectInterference(asm, resTouch, InterferenceOptions{IncludeCoincidence: false})
	if interTouchOff.HasInterference {
		t.Fatalf("touching faces should not report interference when IncludeCoincidence=false: %+v", interTouchOff)
	}
	interTouchOn := DetectInterference(asm, resTouch, InterferenceOptions{IncludeCoincidence: true})
	if !interTouchOn.HasInterference || len(interTouchOn.Pairs) != 1 || interTouchOn.Pairs[0].Severity != "coincident" {
		t.Fatalf("expected coincident pair when IncludeCoincidence=true, got %+v", interTouchOn)
	}

	// Non-overlapping (X=60): zero interference even with IncludeCoincidence=true.
	c2.Pose.Pos = V3(60, 0, 0)
	resSep := asm.Rebuild(nil)
	if interSep := DetectInterference(asm, resSep, InterferenceOptions{IncludeCoincidence: true}); interSep.HasInterference {
		t.Fatalf("separated components reported interference: %+v", interSep)
	}

	// Assembly Mass Properties (2 identical blocks at X=0 and X=60 -> COM at (30, 0, 15)).
	mp := ComputeAssemblyMassProperties(asm, resSep)
	if mp.ComponentCount != 2 {
		t.Fatalf("mass ComponentCount = %d, want 2", mp.ComponentCount)
	}
	if math.Abs(mp.Volume-96000.0) > 1.0 {
		t.Fatalf("mass total volume = %.2f, want 96000", mp.Volume)
	}
	if mp.CenterOfMass.Dist(V3(30, 0, 15)) > 1e-4 {
		t.Fatalf("assembly COM = %v, want (30, 0, 15)", mp.CenterOfMass)
	}
	// Verify parallel-axis theorem on Izz: each block Izz_self = m*(40^2+40^2)/12, shifted by d=30 along X => Izz_total = 2*(m*3200/12 + m*30^2).
	mSingle := 48000.0 * 7850.0 * 1e-9
	wantIzz := 2.0 * (mSingle*(1600.0+1600.0)/12.0 + mSingle*900.0)
	if math.Abs(mp.InertiaCOM.Izz-wantIzz)/wantIzz > 1e-3 {
		t.Fatalf("assembly InertiaCOM.Izz = %.6f, want %.6f", mp.InertiaCOM.Izz, wantIzz)
	}

	// Assembly Section Slice across Z=15.
	sec := AssemblySectionSlice(asm, resSep, Plane{Origin: V3(0, 0, 15), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)})
	if len(sec.Components) != 2 || math.Abs(sec.TotalArea-3200.0) > 5.0 {
		t.Fatalf("section slice comps=%d area=%.2f, want 2 comps & area ~3200", len(sec.Components), sec.TotalArea)
	}

	// Linear & Circular Component Patterns.
	asm.Patterns = []*ComponentPattern{
		{ID: "p1", Name: "线性阵列1", Kind: "linear", SourceIDs: []string{"c1"}, Dir1: V3(0, 1, 0), Spacing1: 60, Count1: 2, Count2: 1},
		{ID: "p2", Name: "圆周阵列1", Kind: "circular", SourceIDs: []string{"c2"}, AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 3, EqualSpacing: true},
	}
	resPat := asm.Rebuild(nil)
	// 2 direct + 1 linear copy + 2 circular copies = 5 total resolved components!
	if len(resPat.Components) != 5 {
		t.Fatalf("patterned component count = %d, want 5", len(resPat.Components))
	}

	// ExplodedView pose calculation.
	asm.ExplodedViews = []*ExplodedView{{
		ID: "ev1", Name: "爆炸视图1",
		Steps: []ExplodeStep{{
			ID: "st1", Name: "步骤1", ComponentIDs: []string{"c2"}, Direction: V3(1, 0, 0), Distance: 50,
		}},
	}}
	asm.ActiveExplodeID = "ev1"
	expPose := asm.ExplodedPose("c2", 1.0)
	if expPose.Pos.Dist(V3(110, 0, 0)) > 1e-6 {
		t.Fatalf("exploded pose = %v, want (110, 0, 0)", expPose.Pos)
	}
	halfPose := asm.ExplodedPose("c2", 0.5)
	if halfPose.Pos.Dist(V3(85, 0, 0)) > 1e-6 {
		t.Fatalf("half exploded pose = %v, want (85, 0, 0)", halfPose.Pos)
	}

	// Exports: STL, OBJ, 3MF, STEP.
	var stlBuf bytes.Buffer
	if err := WriteAssemblySTL(&stlBuf, asm, resSep, false); err != nil {
		t.Fatal(err)
	}
	if stlBuf.Len() < 84 {
		t.Fatalf("STL too short: %d", stlBuf.Len())
	}
	triCount := binary.LittleEndian.Uint32(stlBuf.Bytes()[80:84])
	if triCount != 24 { // 2 boxes * 12 tris
		t.Fatalf("STL tri count = %d, want 24", triCount)
	}

	var objBuf bytes.Buffer
	if err := WriteAssemblyOBJ(&objBuf, asm, resSep, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(objBuf.String(), "o 方块<1>") || !strings.Contains(objBuf.String(), "o 方块<2>") {
		t.Fatalf("OBJ missing named component groups")
	}

	var tmfBuf bytes.Buffer
	if err := WriteAssembly3MF(&tmfBuf, asm, resSep, false); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(tmfBuf.Bytes()), int64(tmfBuf.Len()))
	if err != nil || len(zr.File) < 3 {
		t.Fatalf("3MF invalid zip: err=%v files=%d", err, len(zr.File))
	}

	var stepBuf bytes.Buffer
	if err := WriteAssemblySTEP(&stepBuf, asm, resSep, true); err != nil {
		t.Fatal(err)
	}
	stepStr := stepBuf.String()
	if !strings.Contains(stepStr, "ISO-10303-21;") || !strings.Contains(stepStr, "MANIFOLD_SOLID_BREP('方块<1>'") || !strings.Contains(stepStr, "MANIFOLD_SOLID_BREP('方块<2>'") {
		t.Fatalf("STEP missing expected MANIFOLD_SOLID_BREP entries")
	}

	// JSON Marshal/Unmarshal round-trip.
	raw, err := MarshalAssembly(asm)
	if err != nil {
		t.Fatal(err)
	}
	asm2, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatal(err)
	}
	if asm2.Title != asm.Title || len(asm2.Components) != len(asm.Components) || len(asm2.Patterns) != len(asm.Patterns) || len(asm2.ExplodedViews) != 1 {
		t.Fatalf("assembly JSON round-trip mismatch: %+v", asm2)
	}
}

func TestDetectInterferenceCoaxialShaftInCollarRotated30Deg(t *testing.T) {
	collar := NewPresetPart("collar") // Ø36 outer, Ø20 (R=10) inner bore, length 15
	shaft := NewPresetPart("shaft")   // Ø20 (R=10), length 60

	// 1. Coaxial Ø20 shaft rotated 30° inside Ø20 collar bore -> no spurious faceted interference!
	asm := NewAssemblyDoc("轴套旋转测试")
	cCollar := &AssemblyComponent{
		ID: "c1", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1,
		EmbeddedPart: collar, Pose: IdentityPose(), Fixed: true,
	}
	cShaft := &AssemblyComponent{
		ID: "c2", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1,
		EmbeddedPart: shaft,
		Pose: Pose{
			Pos: V3(0, 0, -10),
			Rot: QuatFromAxisAngle(V3(0, 0, 1), 30.0*math.Pi/180.0),
		},
		Fixed: true,
	}
	asm.Components = []*AssemblyComponent{cCollar, cShaft}
	res := asm.Rebuild(nil)

	interOff := DetectInterference(asm, res, InterferenceOptions{IncludeCoincidence: false})
	if interOff.HasInterference {
		t.Fatalf("coaxial rotated Ø20 shaft in Ø20 collar should NOT report spurious faceted interference, got: %+v", interOff)
	}

	// With IncludeCoincidence=true, the shared cylindrical contact should still be detected as coincident.
	interOn := DetectInterference(asm, res, InterferenceOptions{IncludeCoincidence: true})
	if !interOn.HasInterference || len(interOn.Pairs) != 1 || interOn.Pairs[0].Severity != "coincident" {
		t.Fatalf("expected coincident contact when IncludeCoincidence=true, got: %+v", interOn)
	}

	// 2. Genuine interference: offset shaft off-axis by 2 mm -> MUST report real interference!
	cShaft.Pose.Pos = V3(2.0, 0, -10)
	resOffset := asm.Rebuild(nil)
	interOffset := DetectInterference(asm, resOffset, InterferenceOptions{IncludeCoincidence: false})
	if !interOffset.HasInterference || interOffset.TotalVolume <= 10.0 {
		t.Fatalf("offset shaft inside collar must report real interference, got: %+v", interOffset)
	}

	// 3. Genuine interference: oversized Ø22 (R=11) shaft coaxial inside Ø20 (R=10) collar -> MUST report real interference!
	bigShaft := NewDocument()
	bigShaft.Title = "粗销轴"
	sk := &Sketch{
		ID:      bigShaft.NewID("sk"),
		Name:    "草图1",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: "e1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 11},
		},
		Constraints: []*Constraint{},
	}
	bigShaft.Sketches = append(bigShaft.Sketches, sk)
	bigShaft.Features = append(bigShaft.Features, &Feature{
		ID: bigShaft.NewID("f"), Name: "凸台-拉伸1", Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 60,
	})
	cShaft.EmbeddedPart = bigShaft
	cShaft.Pose.Pos = V3(0, 0, -10)
	resBig := asm.Rebuild(nil)
	interBig := DetectInterference(asm, resBig, InterferenceOptions{IncludeCoincidence: false})
	// Expected overlap ring volume: pi*(11^2 - 10^2)*15 = pi*21*15 ≈ 989.6 mm^3.
	if !interBig.HasInterference || interBig.TotalVolume < 500.0 {
		t.Fatalf("oversized Ø22 shaft in Ø20 collar must report real interference (~990 mm³), got: %+v", interBig)
	}
}
