package cad

import (
	"fmt"
	"math"
	"testing"
)

func nestedBlock(id, mat string, density float64, pose Pose, block *Document) *AssemblyComponent {
	return &AssemblyComponent{ID: id, Name: id, PartName: "方块", InstanceNum: 1, EmbeddedPart: block, Pose: pose, Fixed: true, Material: mat, Density: density}
}

func nestedSub(id string, sub *AssemblyDoc, pose Pose) *AssemblyComponent {
	return &AssemblyComponent{ID: id, Name: id, PartName: id, InstanceNum: 1, EmbeddedAssembly: sub, Pose: pose, Fixed: true}
}

func assertPoseNear(t *testing.T, label string, got, want Pose) {
	t.Helper()
	if got.Pos.Dist(want.Pos) > 1e-4 {
		t.Fatalf("%s pos = %v, want %v", label, got.Pos, want.Pos)
	}
	if err := QuatToRotVec(want.Rot.Normalize().Conj().Mul(got.Rot.Normalize())).Len(); err > 1e-4 {
		t.Fatalf("%s rot err = %g rad", label, err)
	}
}

func assertMassNear(t *testing.T, got, want AssemblyMassResult) {
	t.Helper()
	if got.ComponentCount != want.ComponentCount {
		t.Fatalf("ComponentCount = %d, want %d", got.ComponentCount, want.ComponentCount)
	}
	if got.CenterOfMass.Dist(want.CenterOfMass) > 1e-3 {
		t.Fatalf("CenterOfMass = %v, want %v", got.CenterOfMass, want.CenterOfMass)
	}
	vals := [][2]float64{
		{got.Volume, want.Volume}, {got.Mass, want.Mass},
		{got.InertiaCOM.Ixx, want.InertiaCOM.Ixx}, {got.InertiaCOM.Iyy, want.InertiaCOM.Iyy},
		{got.InertiaCOM.Izz, want.InertiaCOM.Izz}, {got.InertiaCOM.Ixy, want.InertiaCOM.Ixy},
		{got.InertiaCOM.Ixz, want.InertiaCOM.Ixz}, {got.InertiaCOM.Iyz, want.InertiaCOM.Iyz},
	}
	for i, v := range vals {
		if tol := math.Max(1e-3, math.Abs(v[1])*1e-3); math.Abs(v[0]-v[1]) > tol {
			t.Fatalf("mass/inertia[%d] = %.6f, want %.6f", i, v[0], v[1])
		}
	}
}

func collectLeaves(t *testing.T, res *AssemblyBuildResult, wantCount int) map[string]*ResolvedComponent {
	t.Helper()
	if res == nil {
		t.Fatal("Rebuild returned nil")
	}
	if len(res.Components) != wantCount {
		t.Fatalf("leaf count = %d, want %d", len(res.Components), wantCount)
	}
	seen := make(map[string]*ResolvedComponent, wantCount)
	for i, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.ID == "" {
			t.Fatalf("leaf[%d] nil or empty ID", i)
		}
		if _, dup := seen[rc.Comp.ID]; dup {
			t.Fatalf("duplicate leaf ID %q", rc.Comp.ID)
		}
		if res.ByID[rc.Comp.ID] == nil {
			t.Fatalf("leaf %q missing from ByID", rc.Comp.ID)
		}
		seen[rc.Comp.ID] = rc
	}
	return seen
}

func TestNestedRigidTwoLevelPoseMassAndInertia(t *testing.T) {
	block := NewPresetPart("block") // 40x40x30, local COM (0,0,15), vol 48000 mm^3
	pTop := Pose{Pos: V3(100, 20, 10), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}
	pSub := Pose{Pos: V3(30, -10, 5), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pB1, pB2 := IdentityPose(), Pose{Pos: V3(60, 0, 0), Rot: QuatFromAxisAngle(V3(0, 1, 0), math.Pi/4)}

	leafAsm, midAsm, root := NewAssemblyDoc("leaf"), NewAssemblyDoc("mid"), NewAssemblyDoc("root")
	leafAsm.Components = []*AssemblyComponent{nestedBlock("b1", "铝合金", 2700, pB1, block), nestedBlock("b2", "合金钢", 7850, pB2, block)}
	midAsm.Components = []*AssemblyComponent{nestedSub("sub", leafAsm, pSub)}
	root.Components = []*AssemblyComponent{nestedSub("top", midAsm, pTop)}

	res := root.Rebuild(nil)
	if topRC := res.ByID["top"]; topRC == nil || topRC.Comp == nil {
		t.Fatal("ByID[top] missing")
	} else {
		assertPoseNear(t, "ByID[top]", topRC.Comp.Pose, pTop)
	}

	leaves := collectLeaves(t, res, 2)
	want := []struct {
		id, mat string
		density float64
		pose    Pose
	}{
		{"top/sub/b1", "铝合金", 2700, pTop.Mul(pSub).Mul(pB1)},
		{"top/sub/b2", "合金钢", 7850, pTop.Mul(pSub).Mul(pB2)},
	}
	flat := NewAssemblyDoc("flat-ref")
	for _, w := range want {
		rc := leaves[w.id]
		if rc == nil {
			t.Fatalf("missing leaf %q", w.id)
		}
		assertPoseNear(t, w.id, rc.Comp.Pose, w.pose)
		if rc.Comp.Material != w.mat || math.Abs(rc.Comp.Density-w.density) > 1e-6 {
			t.Fatalf("%s material/density = (%q,%g), want (%q,%g)", w.id, rc.Comp.Material, rc.Comp.Density, w.mat, w.density)
		}
		if len(rc.LocalMeshes) == 0 || rc.LocalMeshes[0] == nil || len(rc.WorldMeshes) == 0 || rc.WorldMeshes[0] == nil {
			t.Fatalf("%s missing LocalMeshes or WorldMeshes", w.id)
		}
		if d := rc.LocalMeshes[0].CenterOfMass().Dist(V3(0, 0, 15)); d > 1e-3 {
			t.Fatalf("%s LocalMeshes not in local coords (dist=%g)", w.id, d)
		}
		if d := rc.WorldMeshes[0].CenterOfMass().Dist(w.pose.TransformPoint(V3(0, 0, 15))); d > 1e-3 {
			t.Fatalf("%s WorldMeshes COM mismatch (dist=%g)", w.id, d)
		}
		flat.Components = append(flat.Components, nestedBlock(w.id, w.mat, w.density, w.pose, block))
	}
	assertMassNear(t, ComputeAssemblyMassProperties(root, res), ComputeAssemblyMassProperties(flat, flat.Rebuild(nil)))
}

func TestNestedRigidInnerLinearOuterCircularPattern(t *testing.T) {
	block := NewPresetPart("block")
	subAsm, root := NewAssemblyDoc("inner-lin"), NewAssemblyDoc("outer-circ")
	subAsm.Components = []*AssemblyComponent{nestedBlock("b1", "合金钢", 7850, Pose{Pos: V3(40, 0, 0), Rot: IdentityQuat()}, block)}
	subAsm.Patterns = []*ComponentPattern{{ID: "pLin", Name: "线性", Kind: "linear", SourceIDs: []string{"b1"}, Dir1: V3(1, 0, 0), Spacing1: 50, Count1: 2, Count2: 1}}
	pSub := Pose{Pos: V3(10, 0, 0), Rot: IdentityQuat()}
	root.Components = []*AssemblyComponent{nestedSub("sub", subAsm, pSub)}
	root.Patterns = []*ComponentPattern{{ID: "pCirc", Name: "圆周", Kind: "circular", SourceIDs: []string{"sub"}, AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 3, EqualSpacing: true}}

	res := root.Rebuild(nil)
	if res.ByID["sub"] == nil || res.ByID["pCirc:sub:1"] == nil {
		t.Fatal("expected top-level rigid body and circular copy in ByID")
	}
	leaves := collectLeaves(t, res, 6)
	flat := NewAssemblyDoc("flat-pat-ref")
	for ci := 0; ci < 3; ci++ {
		q := QuatFromAxisAngle(V3(0, 0, 1), float64(ci)*2*math.Pi/3)
		outerPose := Pose{Pos: q.Rotate(pSub.Pos), Rot: q.Mul(pSub.Rot).Normalize()}
		outerPrefix := "sub"
		if ci > 0 {
			outerPrefix = fmt.Sprintf("pCirc:sub:%d", ci)
		}
		for li := 0; li < 2; li++ {
			leafSuffix := "b1"
			if li > 0 {
				leafSuffix = "pLin:b1:1:0"
			}
			pathID := outerPrefix + "/" + leafSuffix
			rc := leaves[pathID]
			if rc == nil {
				t.Fatalf("missing patterned leaf %q", pathID)
			}
			wantPose := outerPose.Mul(Pose{Pos: V3(40+float64(li)*50, 0, 0), Rot: IdentityQuat()})
			assertPoseNear(t, pathID, rc.Comp.Pose, wantPose)
			flat.Components = append(flat.Components, nestedBlock(pathID, "合金钢", 7850, wantPose, block))
		}
	}
	assertMassNear(t, ComputeAssemblyMassProperties(root, res), ComputeAssemblyMassProperties(flat, flat.Rebuild(nil)))
}

func TestNestedRigidAncestorSuppressHideAndExplode(t *testing.T) {
	block := NewPresetPart("block")
	subA, subB, root := NewAssemblyDoc("subA"), NewAssemblyDoc("subB"), NewAssemblyDoc("state")
	subA.Components = []*AssemblyComponent{nestedBlock("b1", "合金钢", 7850, IdentityPose(), block), nestedBlock("b2", "合金钢", 7850, Pose{Pos: V3(0, 60, 0), Rot: IdentityQuat()}, block)}
	subB.Components = []*AssemblyComponent{nestedBlock("b3", "合金钢", 7850, IdentityPose(), block)}
	cA := nestedSub("subA", subA, Pose{Pos: V3(0, 0, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/6)})
	cB := nestedSub("subB", subB, Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()})
	root.Components = []*AssemblyComponent{cA, cB}
	root.ExplodedViews = []*ExplodedView{{ID: "ev1", Name: "爆炸1", Steps: []ExplodeStep{{ID: "s1", ComponentIDs: []string{"subA"}, Direction: V3(0, 0, 1), Distance: 50}}}}
	root.ActiveExplodeID = "ev1"

	res := root.Rebuild(nil)
	leaves := collectLeaves(t, res, 3)
	for _, id := range []string{"subA/b1", "subA/b2"} {
		rc := leaves[id]
		if rc == nil {
			t.Fatalf("missing %q", id)
		}
		assertPoseNear(t, id+" explode 1.0", root.ExplodedPoseWithView(rc, "ev1", 1.0), Pose{Pos: rc.Comp.Pose.Pos.Add(V3(0, 0, 50)), Rot: rc.Comp.Pose.Rot})
		assertPoseNear(t, id+" explode 0.5", root.ExplodedPoseWithView(rc, "ev1", 0.5), Pose{Pos: rc.Comp.Pose.Pos.Add(V3(0, 0, 25)), Rot: rc.Comp.Pose.Rot})
	}
	if rcB := leaves["subB/b3"]; rcB == nil {
		t.Fatal("missing subB/b3")
	} else {
		assertPoseNear(t, "subB/b3 unaffected", root.ExplodedPoseWithView(rcB, "ev1", 1.0), rcB.Comp.Pose)
	}

	planeZ15 := Plane{Origin: V3(0, 0, 15), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}

	// Ancestor Hidden: stays in mass properties, excluded from section slice.
	cA.Hidden = true
	resHid := root.Rebuild(nil)
	for _, id := range []string{"subA/b1", "subA/b2"} {
		if rc := resHid.ByID[id]; rc == nil || rc.Comp == nil || !rc.Comp.Hidden {
			t.Fatalf("expected Hidden=true propagated to %q", id)
		}
	}
	if mp := ComputeAssemblyMassProperties(root, resHid); mp.ComponentCount != 3 || math.Abs(mp.Volume-144000) > 10 {
		t.Fatalf("hidden mass = %d comps / %.1f, want 3 / 144000", mp.ComponentCount, mp.Volume)
	}
	if sec := AssemblySectionSlice(root, resHid, planeZ15); len(sec.Components) != 1 || math.Abs(sec.TotalArea-1600) > 5 {
		t.Fatalf("hidden section = %d comps / %.1f, want 1 / 1600", len(sec.Components), sec.TotalArea)
	}

	// Ancestor Suppressed: excluded from both mass properties and section slice.
	cA.Hidden, cA.Suppressed = false, true
	resSup := root.Rebuild(nil)
	for _, id := range []string{"subA/b1", "subA/b2"} {
		if rc := resSup.ByID[id]; rc != nil && rc.Comp != nil && (!rc.Comp.Suppressed || len(rc.WorldMeshes) > 0) {
			t.Fatalf("suppressed leaf %q should be absent or suppressed with no WorldMeshes", id)
		}
	}
	if mp := ComputeAssemblyMassProperties(root, resSup); mp.ComponentCount != 1 || math.Abs(mp.Volume-48000) > 10 {
		t.Fatalf("suppressed mass = %d comps / %.1f, want 1 / 48000", mp.ComponentCount, mp.Volume)
	}
	if sec := AssemblySectionSlice(root, resSup, planeZ15); len(sec.Components) != 1 || math.Abs(sec.TotalArea-1600) > 5 {
		t.Fatalf("suppressed section = %d comps / %.1f, want 1 / 1600", len(sec.Components), sec.TotalArea)
	}
}

func TestNestedRigidInterferenceAndSection(t *testing.T) {
	block := NewPresetPart("block")
	rigA, rigB, root := NewAssemblyDoc("rigA"), NewAssemblyDoc("rigB"), NewAssemblyDoc("inter-sec")
	rigA.Components = []*AssemblyComponent{nestedBlock("a1", "合金钢", 7850, IdentityPose(), block), nestedBlock("a2", "合金钢", 7850, Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, block)}
	rigB.Components = []*AssemblyComponent{nestedBlock("b1", "铝合金", 2700, IdentityPose(), block)}
	cA, cB := nestedSub("rigA", rigA, IdentityPose()), nestedSub("rigB", rigB, Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()})
	root.Components = []*AssemblyComponent{cA, cB}

	// Overlapping top-level rigid bodies: rigB/b1 overlaps rigA/a1 by 20x40x30 = 24000 mm^3.
	resOver := root.Rebuild(nil)
	collectLeaves(t, resOver, 3)
	inter := DetectInterference(root, resOver, InterferenceOptions{})
	if !inter.HasInterference || len(inter.Pairs) != 1 || math.Abs(inter.Pairs[0].Volume-24000) > 100 {
		t.Fatalf("expected 1 interference pair (~24000 mm^3), got %+v", inter)
	}
	if p := inter.Pairs[0]; !((p.CompA == "rigA/a1" && p.CompB == "rigB/b1") || (p.CompA == "rigB/b1" && p.CompB == "rigA/a1")) {
		t.Fatalf("unexpected interference pair: %q vs %q", p.CompA, p.CompB)
	}

	// Separated rigid bodies: zero interference + 3 distinct leaf sections (4800 mm^2).
	cB.Pose.Pos = V3(120, 0, 0)
	resSep := root.Rebuild(nil)
	if interSep := DetectInterference(root, resSep, InterferenceOptions{}); interSep.HasInterference {
		t.Fatalf("separated rigid bodies reported interference: %+v", interSep)
	}
	sec := AssemblySectionSlice(root, resSep, Plane{Origin: V3(0, 0, 15), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)})
	if len(sec.Components) != 3 || math.Abs(sec.TotalArea-4800) > 10 {
		t.Fatalf("section = %d comps / %.1f, want 3 / 4800", len(sec.Components), sec.TotalArea)
	}
	secIDs := map[string]bool{}
	for _, sc := range sec.Components {
		if sc.ComponentID == "" || secIDs[sc.ComponentID] {
			t.Fatalf("invalid or duplicate section ComponentID %q", sc.ComponentID)
		}
		secIDs[sc.ComponentID] = true
	}
}

func TestSectionSliceIndependentOfPlaneOrigin(t *testing.T) {
	m := NewPresetPart("block").Rebuild().Bodies[0]
	for _, tc := range []struct{ z, area, volume float64 }{{15, 1600, 24000}, {100000, 0, 48000}, {-100000, 0, 0}} {
		pl := PlaneXY()
		pl.Origin = V3(27000, -44000, tc.z)
		sec := SectionSlice([]*Mesh{m}, pl)
		vol := 0.
		for _, clip := range sec.Bodies {
			vol += clip.Volume()
		}
		if math.Abs(sec.SectionArea-tc.area) > 1e-6 || math.Abs(vol-tc.volume) > 1e-6 {
			t.Fatalf("z=%g: area %g volume %g", tc.z, sec.SectionArea, vol)
		}
	}
}
