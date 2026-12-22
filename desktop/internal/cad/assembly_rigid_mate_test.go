package cad

import (
	"math"
	"strings"
	"testing"
)

func pickFaceID(t *testing.T, doc *Document, match func(FaceGroup) bool) TopoID {
	t.Helper()
	var got TopoID
	for _, f := range doc.Rebuild().BodyTess[0].FaceGroups {
		if match(f) {
			if got != "" {
				t.Fatalf("ambiguous face match: %q and %q", got, f.ID)
			}
			got = f.ID
		}
	}
	if got == "" {
		t.Fatal("no matching FaceGroup found")
	}
	return got
}

func plateFaceIDs(t *testing.T, plate *Document) (top, bottom, sideX, hole TopoID) {
	t.Helper()
	top = pickFaceID(t, plate, func(f FaceGroup) bool { return f.Planar && f.Normal.Z > 0.9 })
	bottom = pickFaceID(t, plate, func(f FaceGroup) bool { return f.Planar && f.Normal.Z < -0.9 })
	sideX = pickFaceID(t, plate, func(f FaceGroup) bool { return f.Planar && f.Normal.X > 0.9 })
	hole = pickFaceID(t, plate, func(f FaceGroup) bool { return !f.Planar && f.SurfaceKind == SurfaceCylinder })
	return
}

func plateRigidMates(baseID, compID, subPath string, topID, botID, sideXID, holeID TopoID) []*Mate {
	return []*Mate{
		{ID: "mConc", Name: "同轴", Kind: MateConcentric, Alignment: "aligned",
			RefA: MateRef{ComponentID: baseID, RefKind: "face", TopoID: holeID},
			RefB: MateRef{ComponentID: compID, SubPath: subPath, RefKind: "face", TopoID: holeID}},
		{ID: "mCoinc", Name: "端面重合", Kind: MateCoincident, Alignment: "antiAligned",
			RefA: MateRef{ComponentID: baseID, RefKind: "face", TopoID: topID},
			RefB: MateRef{ComponentID: compID, SubPath: subPath, RefKind: "face", TopoID: botID}},
		{ID: "mPar", Name: "侧面平行", Kind: MateParallel, Alignment: "aligned",
			RefA: MateRef{ComponentID: baseID, RefKind: "face", TopoID: sideXID},
			RefB: MateRef{ComponentID: compID, SubPath: subPath, RefKind: "face", TopoID: sideXID}},
	}
}

func TestNestedRigidTwoLevelEndFaceAndConcentricMates(t *testing.T) {
	plate := NewPresetPart("plate")
	topID, botID, sideXID, holeID := plateFaceIDs(t, plate)

	pBase := Pose{Pos: V3(15, -10, 5), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/6)}
	pMid := Pose{Pos: V3(30, -10, 5), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pP1 := IdentityPose()
	pP2 := Pose{Pos: V3(50, 20, -15), Rot: QuatFromAxisAngle(V3(0, 1, 0), math.Pi/3)}

	// Two leaves share the identical plate Document (same TopoIDs) at distinct poses.
	leafAsm := testSubAsm("leaf", nestedBlock("p1", "合金钢", 7850, pP1, plate), nestedBlock("p2", "铝合金", 2700, pP2, plate))
	midAsm := testSubAsm("mid", nestedSub("mid", leafAsm, pMid))
	base := nestedBlock("base", "合金钢", 7850, pBase, plate)
	top := nestedSub("top", midAsm, Pose{Pos: V3(-80, 90, 60), Rot: QuatFromAxisAngle(V3(1, 1, 0), 1.1)})
	top.Fixed = false
	root := NewAssemblyDoc("rigid-mate-root")
	root.Components, root.Mates = []*AssemblyComponent{base, top}, plateRigidMates("base", "top", "mid/p2", topID, botID, sideXID, holeID)

	res := root.Rebuild(nil)
	if err := root.CheckModel(res); err != nil {
		t.Fatalf("CheckModel failed: %v", err)
	}
	if !res.Solve.Converged || res.Solve.MaxResid > 1e-5 || res.Solve.CompDOF["top"].RemainingDOF != 0 {
		t.Fatalf("unexpected solve: converged=%v resid=%g dof=%+v", res.Solve.Converged, res.Solve.MaxResid, res.Solve.CompDOF["top"])
	}

	wantP2 := pBase.Mul(Pose{Pos: V3(0, 0, 12), Rot: IdentityQuat()})
	wantTop := wantP2.Mul(pMid.Mul(pP2).Inverse())
	assertPoseNear(t, "root top", top.Pose, wantTop)
	assertPoseNear(t, "ByID[top]", res.ByID["top"].Comp.Pose, wantTop)
	assertPoseNear(t, "leaf top/mid/p2", res.ByID["top/mid/p2"].Comp.Pose, wantP2)
	assertPoseNear(t, "leaf top/mid/p1", res.ByID["top/mid/p1"].Comp.Pose, wantTop.Mul(pMid).Mul(pP1))

	top.Pose = top.Pose.Perturb(V3(12, -8, 15), V3(0.2, -0.15, 0.25))
	if solved := SolveAssembly(root, AssemblySolveOptions{}); !solved.Converged || solved.MaxResid > 1e-5 {
		t.Fatalf("direct SolveAssembly failed: %+v", solved)
	}
	assertPoseNear(t, "re-solved top", top.Pose, wantTop)
}

func TestNestedMateTracksUniqueReplacementAndRejectsSplit(t *testing.T) {
	base, leaf := NewPresetPart("block"), NewPresetPart("block")
	top := pickFaceID(t, base, func(f FaceGroup) bool { return f.Planar && f.Normal.Z > .99 })
	bottom := pickFaceID(t, leaf, func(f FaceGroup) bool { return f.Planar && f.Normal.Z < -.99 })
	part := nestedBlock("member", "", 7850, Pose{Pos: V3(0, 0, 4), Rot: IdentityQuat()}, leaf)
	group := nestedSub("group", testSubAsm("nested", part), IdentityPose())
	group.Fixed = false
	root := NewAssemblyDoc("face-history")
	root.Components = []*AssemblyComponent{nestedBlock("base", "", 7850, IdentityPose(), base), group}
	m := &Mate{ID: "end", Name: "端面", Kind: MateCoincident, Alignment: "antiAligned",
		RefA: MateRef{ComponentID: "base", RefKind: "face", TopoID: top},
		RefB: MateRef{ComponentID: "group", SubPath: "member", RefKind: "face", TopoID: bottom}}
	root.Mates = []*Mate{m}
	check := func(offset float64) {
		t.Helper()
		result := root.Rebuild(nil)
		if err := root.CheckModel(result); err != nil || !result.Solve.Converged || m.RefB.TopoID != bottom || m.RefB.SubPath != "member" ||
			math.Abs(m.RefB.LocalPoint.Z-(4-offset)) > 1e-7 || math.Abs(group.Pose.Pos.Z-(26+offset)) > 1e-5 {
			t.Fatal(err, result.Warnings, group.Pose, m.RefB)
		}
	}
	check(0)
	move := &Feature{ID: "replace", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: bottom}}, MirrorPlane: "Front", Distance: 2}
	leaf.Features = append(leaf.Features, move)
	check(2)
	data, err := root.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := UnmarshalAssembly(data)
	if err != nil {
		t.Fatal(err)
	}
	if result := loaded.Rebuild(nil); loaded.CheckModel(result) != nil || loaded.Mates[0].RefB.TopoID != bottom || loaded.Mates[0].RefB.LocalPoint.Z != 2 {
		t.Fatal(result.Warnings, loaded.Mates[0].RefB)
	}
	move.Suppressed = true
	check(0)
	line := &Sketch{ID: "divider", Plane: PlaneXY(), Entities: []*Entity{{ID: "l", Kind: EntityLine, Pts: []Vec2{V2(-24, 0), V2(24, 0)}}}}
	leaf.Sketches = append(leaf.Sketches, line)
	split := &Feature{ID: "divide", Kind: FeatSplitLine, SketchID: line.ID, TargetFaces: []FaceRef{{TopoID: bottom}}}
	leaf.Features = append(leaf.Features, split)
	result := root.Rebuild(nil)
	if split.Error != "" || result.Solve.MateStates[m.ID].Status != "dangling" || m.RepairReferences(result.ByID) == nil || m.RefB.TopoID != bottom {
		t.Fatal(result.Warnings, m.RefB, m.Error)
	}
	split.Suppressed = true
	check(0)
	move.Suppressed, move.Distance = false, 5
	check(5)
}

func TestNestedRigidPatternLeafPathMate(t *testing.T) {
	plate := NewPresetPart("plate")
	topID, botID, sideXID, holeID := plateFaceIDs(t, plate)

	pSub := Pose{Pos: V3(10, 5, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}
	subAsm := testSubAsm("sub", nestedBlock("p1", "合金钢", 7850, IdentityPose(), plate))
	subAsm.Patterns = []*ComponentPattern{{ID: "pLin", Name: "线性阵列", Kind: "linear", SourceIDs: []string{"p1"}, Dir1: V3(1, 0, 0), Spacing1: 100, Count1: 2, Count2: 1}}
	midAsm := testSubAsm("mid", nestedSub("sub", subAsm, pSub))
	base := nestedBlock("base", "合金钢", 7850, IdentityPose(), plate)
	top := nestedSub("top", midAsm, Pose{Pos: V3(40, -50, 30), Rot: QuatFromAxisAngle(V3(0, 1, 0), 0.7)})
	top.Fixed = false
	const patSubPath = "sub/pLin:p1:1:0"
	root := NewAssemblyDoc("pattern-mate")
	root.Components, root.Mates = []*AssemblyComponent{base, top}, plateRigidMates("base", "top", patSubPath, topID, botID, sideXID, holeID)

	res := root.Rebuild(nil)
	if err := root.CheckModel(res); err != nil {
		t.Fatalf("CheckModel failed: %v", err)
	}
	wantPatLeaf := Pose{Pos: V3(0, 0, 12), Rot: IdentityQuat()}
	relPat := pSub.Mul(Pose{Pos: V3(100, 0, 0), Rot: IdentityQuat()})
	assertPoseNear(t, "top", top.Pose, wantPatLeaf.Mul(relPat.Inverse()))
	assertPoseNear(t, "patterned leaf", res.ByID["top/"+patSubPath].Comp.Pose, wantPatLeaf)
}

func TestNestedRigidMateErrorsAndSameBodyRejection(t *testing.T) {
	plate := NewPresetPart("plate")
	topID, botID, _, _ := plateFaceIDs(t, plate)

	p1 := nestedBlock("p1", "合金钢", 7850, IdentityPose(), plate)
	p2 := nestedBlock("p2", "合金钢", 7850, Pose{Pos: V3(100, 0, 0), Rot: IdentityQuat()}, plate)
	midAsm := testSubAsm("mid", nestedSub("mid", testSubAsm("leaf", p1, p2), IdentityPose()))
	base := nestedBlock("base", "合金钢", 7850, IdentityPose(), plate)
	top := nestedSub("top", midAsm, Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()})
	top.Fixed = false

	root := NewAssemblyDoc("err-cases")
	root.Components = []*AssemblyComponent{base, top}

	// 1) Missing SubPath on a subassembly component with TopoID.
	m := &Mate{ID: "m1", Name: "缺路径", Kind: MateCoincident,
		RefA: MateRef{ComponentID: "base", RefKind: "face", TopoID: topID},
		RefB: MateRef{ComponentID: "top", SubPath: "", RefKind: "face", TopoID: botID}}
	root.Mates = []*Mate{m}
	res := root.Rebuild(nil)
	if res.Solve.Converged || res.Solve.MateStates["m1"].Status != "dangling" || root.CheckModel(res) == nil {
		t.Fatalf("empty SubPath should be dangling: state=%+v err=%q", res.Solve.MateStates["m1"], m.Error)
	}

	// 2) Non-existent leaf path -> dangling.
	m.RefB.SubPath = "mid/missing"
	res = root.Rebuild(nil)
	if res.Solve.Converged || res.Solve.MateStates["m1"].Status != "dangling" || len(m.BrokenRefs) != 1 || root.CheckModel(res) == nil {
		t.Fatalf("missing path should be dangling: broken=%v state=%+v", m.BrokenRefs, res.Solve.MateStates["m1"])
	}

	// 3) Suppress target leaf p2 while sibling p1 shares the exact same TopoID: never fall back.
	m.RefB.SubPath = "mid/p2"
	if res = root.Rebuild(nil); root.CheckModel(res) != nil {
		t.Fatalf("baseline valid mate failed: %v", root.CheckModel(res))
	}
	p2.Suppressed = true
	res = root.Rebuild(nil)
	if res.Solve.Converged || res.Solve.MateStates["m1"].Status != "dangling" || root.CheckModel(res) == nil || m.RepairReferences(res.ByID) == nil {
		t.Fatalf("suppressed leaf should stay dangling and resist repair: %+v", res.Solve.MateStates["m1"])
	}
	p2.Suppressed = false

	// 4) Same rigid body mating with itself across two leaf paths -> rejected by tree check.
	root.Mates = []*Mate{{ID: "mSelf", Name: "同刚体配合", Kind: MateCoincident,
		RefA: MateRef{ComponentID: "top", SubPath: "mid/p1", RefKind: "face", TopoID: topID},
		RefB: MateRef{ComponentID: "top", SubPath: "mid/p2", RefKind: "face", TopoID: botID}}}
	res = root.Rebuild(nil)
	if res.TreeError == "" || !strings.Contains(res.TreeError, "自身刚体") || root.CheckModel(res) == nil {
		t.Fatalf("same rigid body mate should be rejected: treeErr=%q checkErr=%v", res.TreeError, root.CheckModel(res))
	}
}

func TestNestedRigidGeometryClassChangeAndRepair(t *testing.T) {
	plate, shaft := NewPresetPart("plate"), NewPresetPart("shaft")
	plateTop, _, _, plateHole := plateFaceIDs(t, plate)
	shaftBot := pickFaceID(t, shaft, func(f FaceGroup) bool { return f.Planar && f.Normal.Z < -0.9 })
	shaftCyl := pickFaceID(t, shaft, func(f FaceGroup) bool { return !f.Planar && f.SurfaceKind == SurfaceCylinder })

	pMid := Pose{Pos: V3(20, -15, 10), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pPin := Pose{Pos: V3(0, 25, -5), Rot: QuatFromAxisAngle(V3(0, 1, 0), math.Pi/4)}
	midAsm := testSubAsm("mid", nestedSub("mid", testSubAsm("leaf", nestedBlock("pin", "合金钢", 7850, pPin, shaft)), pMid))
	base := nestedBlock("base", "合金钢", 7850, IdentityPose(), plate)
	top := nestedSub("top", midAsm, Pose{Pos: V3(30, 40, 20), Rot: QuatFromAxisAngle(V3(0, 0, 1), 0.5)})
	top.Fixed = false
	mConc := &Mate{ID: "mConc", Name: "同轴", Kind: MateConcentric, Alignment: "aligned", RefA: MateRef{ComponentID: "base", RefKind: "axis", TopoID: plateHole}, RefB: MateRef{ComponentID: "top", SubPath: "mid/pin", RefKind: "axis", TopoID: shaftCyl}}
	mCoinc := &Mate{ID: "mCoinc", Name: "端面", Kind: MateCoincident, Alignment: "antiAligned", RefA: MateRef{ComponentID: "base", RefKind: "face", TopoID: plateTop}, RefB: MateRef{ComponentID: "top", SubPath: "mid/pin", RefKind: "face", TopoID: shaftBot}}
	root := NewAssemblyDoc("repair-case")
	root.Components, root.Mates = []*AssemblyComponent{base, top}, []*Mate{mConc, mCoinc}

	res := root.Rebuild(nil)
	if err := root.CheckModel(res); err != nil {
		t.Fatalf("initial Rebuild/CheckModel failed: %v", err)
	}

	// TopoID rename + cylindrical radius change on rotated two-level leaf -> RepairReferences succeeds.
	mConc.RefB.TopoID, mConc.RefB.Radius, mCoinc.RefB.TopoID = "renamed_cyl", 6, "renamed_cap"
	if mConc.RefreshReferences(res.ByID) == nil || mCoinc.RefreshReferences(res.ByID) == nil {
		t.Fatal("expected RefreshReferences to fail for renamed TopoIDs")
	}
	if err := mConc.RepairReferences(res.ByID); err != nil || mConc.RefB.TopoID != shaftCyl || mConc.RefB.SubPath != "mid/pin" || math.Abs(mConc.RefB.Radius-10) > 1e-6 {
		t.Fatalf("axis RepairReferences failed: err=%v ref=%+v", err, mConc.RefB)
	}
	if err := mCoinc.RepairReferences(res.ByID); err != nil || mCoinc.RefB.TopoID != shaftBot || mCoinc.RefB.SubPath != "mid/pin" {
		t.Fatalf("plane RepairReferences failed: err=%v ref=%+v", err, mCoinc.RefB)
	}
	res2 := root.Rebuild(nil)
	if err := root.CheckModel(res2); err != nil || !res2.Solve.Converged {
		t.Fatalf("post-repair Rebuild/CheckModel failed: err=%v solve=%+v", err, res2.Solve)
	}

	// Geometry type change: planar cap becomes cylinder with same TopoID -> Refresh & Repair both reject.
	for i := range res2.ByID["top"].SubBuild.ByID["mid/pin"].LocalTess[0].FaceGroups {
		if f := &res2.ByID["top"].SubBuild.ByID["mid/pin"].LocalTess[0].FaceGroups[i]; f.ID == shaftBot {
			f.Planar, f.SurfaceKind, f.Radius = false, SurfaceCylinder, 10
		}
	}
	if err := mCoinc.RefreshReferences(res2.ByID); err == nil || !strings.Contains(err.Error(), "类型") {
		t.Fatalf("expected geometry class change error, got %v", err)
	}
	if err := mCoinc.RepairReferences(res2.ByID); err == nil || mCoinc.RefB.TopoID != shaftBot {
		t.Fatalf("RepairReferences should reject class change: err=%v topo=%q", err, mCoinc.RefB.TopoID)
	}
}
