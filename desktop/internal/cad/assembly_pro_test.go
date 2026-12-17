package cad

import (
	"math"
	"testing"
)

func makeBlockPart(title string, w, h, d float64) *Document {
	doc := NewDocument()
	doc.Title = title
	sk := &Sketch{ID: doc.NewID("sk"), Name: "草图1", Plane: PlaneXY()}
	hw, hh := w*0.5, h*0.5
	pts := []Vec2{{-hw, -hh}, {hw, -hh}, {hw, hh}, {-hw, hh}}
	for i := 0; i < 4; i++ {
		sk.Entities = append(sk.Entities, &Entity{
			ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{pts[i], pts[(i+1)%4]},
		})
	}
	doc.Sketches = append(doc.Sketches, sk)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "拉伸1", Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: d,
	})
	return doc
}

func makeAsymmetricLPart(title string) *Document {
	doc := NewDocument()
	doc.Title = title
	sk := &Sketch{ID: doc.NewID("sk"), Name: "草图1", Plane: PlaneXY()}
	// Asymmetric L-shape biased strongly to +X so mirroring across YZ flips X bounds.
	pts := []Vec2{{0, 0}, {40, 0}, {40, 10}, {10, 10}, {10, 30}, {0, 30}}
	for i := 0; i < len(pts); i++ {
		sk.Entities = append(sk.Entities, &Entity{
			ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{pts[i], pts[(i+1)%len(pts)]},
		})
	}
	doc.Sketches = append(doc.Sketches, sk)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "拉伸1", Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 10,
	})
	return doc
}

func makePlateWithHolesPart(title string, centers []Vec2, holeDia float64) *Document {
	doc := makeBlockPart(title, 100, 80, 10)
	topPlane := Plane{Origin: V3(0, 0, 10), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
	sk := &Sketch{ID: doc.NewID("sk"), Name: "孔草图", Plane: topPlane}
	for _, c := range centers {
		sk.Entities = append(sk.Entities, &Entity{
			ID: doc.NewID("e"), Kind: EntityPoint, Pts: []Vec2{c},
		})
	}
	doc.Sketches = append(doc.Sketches, sk)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "异型孔向导1", Kind: FeatHole, SketchID: sk.ID, Op: "cut",
		HoleType: "hole", HoleDiameter: holeDia, Through: true,
	})
	return doc
}

func newTwoBlockAsm(posA, posB Vec3) (*AssemblyDoc, *AssemblyComponent, *AssemblyComponent) {
	asm := NewAssemblyDoc("测试装配体")
	pA := makeBlockPart("块A", 20, 20, 20)
	pB := makeBlockPart("块B", 20, 20, 20)
	cA := &AssemblyComponent{
		ID: asm.NewID("c"), Name: "块A<1>", PartName: "块A", InstanceNum: 1,
		EmbeddedPart: pA, Pose: Pose{Pos: posA, Rot: IdentityQuat()}, Fixed: true, Density: 7850,
	}
	cB := &AssemblyComponent{
		ID: asm.NewID("c"), Name: "块B<1>", PartName: "块B", InstanceNum: 1,
		EmbeddedPart: pB, Pose: Pose{Pos: posB, Rot: IdentityQuat()}, Fixed: false, Density: 7850,
	}
	asm.Components = []*AssemblyComponent{cA, cB}
	return asm, cA, cB
}

func testAxisRotationAngle(initPose, curPose Pose, uLoc Vec3) float64 {
	u := uLoc.Unit()
	if u.Len() < 0.5 {
		u = V3(0, 0, 1)
	}
	refLoc := PlaneFromNormal(Vec3{}, u).XDir
	uCur := curPose.TransformDir(u).Unit()
	x0World := initPose.TransformDir(refLoc)
	x0 := x0World.Sub(uCur.Scale(x0World.Dot(uCur)))
	if x0.Len() < 1e-8 {
		return 0
	}
	x0 = x0.Unit()
	y0 := uCur.Cross(x0).Unit()
	xCur := curPose.TransformDir(refLoc)
	return math.Atan2(xCur.Dot(y0), xCur.Dot(x0))
}

func TestProfileCenterMate(t *testing.T) {
	asm, cA, cB := newTwoBlockAsm(V3(0, 0, 0), V3(35, -22, 60))
	asm.Mates = []*Mate{
		{
			ID: asm.NewID("m"), Name: "轮廓中心1", Kind: MateProfileCenter,
			RefA:         MateRef{ComponentID: cA.ID, RefKind: "face", LocalPoint: V3(0, 0, 20), LocalNormal: V3(0, 0, 1)},
			RefB:         MateRef{ComponentID: cB.ID, RefKind: "face", LocalPoint: V3(0, 0, 0), LocalNormal: V3(0, 0, -1)},
			Value:        5.0, // 5 mm offset
			LockRotation: true,
		},
	}
	res := SolveAssembly(asm, AssemblySolveOptions{})
	if !res.Converged {
		t.Fatalf("profile_center did not converge: resid=%g", res.MaxResid)
	}
	// cB face center (0,0,0) must land at (0,0,25) with 0 remaining DOF when LockRotation=true!
	got := cB.Pose.TransformPoint(V3(0, 0, 0))
	if got.Dist(V3(0, 0, 25)) > 1e-3 {
		t.Fatalf("expected centered point (0,0,25), got %+v", got)
	}
	if dof := res.CompDOF[cB.ID]; dof.RemainingDOF != 0 {
		t.Fatalf("expected 0 remaining DOF with LockRotation=true, got %+v", dof)
	}
}

func TestSlotMateBoundsAndModes(t *testing.T) {
	asm, plate, pin := newTwoBlockAsm(V3(0, 0, 0), V3(55, 18, 0))
	asm.Mates = []*Mate{
		{
			ID: asm.NewID("m"), Name: "槽口1", Kind: MateSlot,
			RefA:       MateRef{ComponentID: plate.ID, RefKind: "face", LocalPoint: V3(0, 0, 0), LocalAxis: V3(1, 0, 0), LocalNormal: V3(0, 0, 1)},
			RefB:       MateRef{ComponentID: pin.ID, RefKind: "axis", LocalPoint: V3(0, 0, 0), LocalAxis: V3(0, 0, 1)},
			SlotLength: 40.0, // bounds [-20, +20] along X
			SlotMode:   "free",
		},
	}
	// Pin started at (55, 18, 0) => must land on Y=0 and clamp X to +20!
	res := SolveAssembly(asm, AssemblySolveOptions{})
	if !res.Converged {
		t.Fatalf("slot mate did not converge: resid=%g", res.MaxResid)
	}
	if math.Abs(pin.Pose.Pos.Y) > 1e-3 || math.Abs(pin.Pose.Pos.X-20) > 1e-3 {
		t.Fatalf("expected pin clamped to (20, 0, *), got %+v", pin.Pose.Pos)
	}

	// Drag to -50 => clamps to -20!
	negTarget := V3(-50, 0, 0)
	SolveAssembly(asm, AssemblySolveOptions{DragCompID: pin.ID, DragTargetPos: &negTarget})
	if math.Abs(pin.Pose.Pos.X-(-20)) > 1e-2 {
		t.Fatalf("expected pin clamped to X=-20, got %.4f", pin.Pose.Pos.X)
	}

	// Switch to center mode => snaps to X=0!
	asm.Mates[0].SlotMode = "center"
	SolveAssembly(asm, AssemblySolveOptions{})
	if math.Abs(pin.Pose.Pos.X) > 1e-3 {
		t.Fatalf("expected center slot mode X=0, got %.4f", pin.Pose.Pos.X)
	}
}

func TestHingeMateAndAngleLimits(t *testing.T) {
	asm, base, leaf := newTwoBlockAsm(V3(0, 0, 0), V3(15, 25, 35))
	asm.Mates = []*Mate{
		{
			ID: asm.NewID("m"), Name: "铰链1", Kind: MateHinge,
			RefA:           MateRef{ComponentID: base.ID, RefKind: "axis", LocalPoint: V3(0, 0, 0), LocalAxis: V3(0, 0, 1)},
			RefB:           MateRef{ComponentID: leaf.ID, RefKind: "axis", LocalPoint: V3(0, 0, 0), LocalAxis: V3(0, 0, 1)},
			UseAngleLimits: true,
			MinValue:       15,
			MaxValue:       60,
		},
	}
	// Initially 0° (< 15°) => should snap position to (0,0,0) and clamp angle to 15°!
	res := SolveAssembly(asm, AssemblySolveOptions{})
	if !res.Converged {
		t.Fatalf("hinge mate did not converge: resid=%g", res.MaxResid)
	}
	if leaf.Pose.Pos.Len() > 1e-3 {
		t.Fatalf("expected hinge origin (0,0,0), got %+v", leaf.Pose.Pos)
	}
	angDeg := testAxisRotationAngle(IdentityPose(), leaf.Pose, V3(0, 0, 1)) * 180 / math.Pi
	if math.Abs(angDeg-15) > 0.2 {
		t.Fatalf("expected hinge clamped to 15°, got %.3f°", angDeg)
	}

	// Rotate past 60° => clamps to 60°!
	q100 := QuatFromAxisAngle(V3(0, 0, 1), 100*math.Pi/180)
	SolveAssembly(asm, AssemblySolveOptions{DragCompID: leaf.ID, DragTargetRot: &q100})
	angDeg = testAxisRotationAngle(IdentityPose(), leaf.Pose, V3(0, 0, 1)) * 180 / math.Pi
	if math.Abs(angDeg-60) > 0.2 {
		t.Fatalf("expected hinge clamped to 60°, got %.3f°", angDeg)
	}
}

func TestLinearCouplerMate(t *testing.T) {
	asm, sA, sB := newTwoBlockAsm(V3(0, 0, 0), V3(0, 50, 0))
	sA.Fixed = false
	sB.Fixed = false
	// Constrain both sliders to slide along X only.
	asm.Mates = []*Mate{
		{
			ID: asm.NewID("m"), Name: "A导轨Y", Kind: MateCoincident,
			RefA: MateRef{ComponentID: "", RefKind: "plane", LocalNormal: V3(0, 1, 0)},
			RefB: MateRef{ComponentID: sA.ID, RefKind: "plane", LocalNormal: V3(0, 1, 0)},
			Alignment: "aligned",
		},
		{
			ID: asm.NewID("m"), Name: "A导轨Z", Kind: MateCoincident,
			RefA: MateRef{ComponentID: "", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: sA.ID, RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			Alignment: "aligned",
		},
		{
			ID: asm.NewID("m"), Name: "B导轨Y", Kind: MateCoincident,
			RefA: MateRef{ComponentID: "", RefKind: "plane", LocalPoint: V3(0, 50, 0), LocalNormal: V3(0, 1, 0)},
			RefB: MateRef{ComponentID: sB.ID, RefKind: "plane", LocalNormal: V3(0, 1, 0)},
			Alignment: "aligned",
		},
		{
			ID: asm.NewID("m"), Name: "B导轨Z", Kind: MateCoincident,
			RefA: MateRef{ComponentID: "", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: sB.ID, RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			Alignment: "aligned",
		},
		{
			ID: asm.NewID("m"), Name: "线性耦合1", Kind: MateLinearCoupler,
			RefA:  MateRef{ComponentID: sA.ID, RefKind: "axis", LocalAxis: V3(1, 0, 0)},
			RefB:  MateRef{ComponentID: sB.ID, RefKind: "axis", LocalAxis: V3(1, 0, 0)},
			Ratio: 2.0, // dispB = 2 * dispA
		},
	}
	SolveAssembly(asm, AssemblySolveOptions{})
	dragA := V3(12, 0, 0)
	res := SolveAssembly(asm, AssemblySolveOptions{DragCompID: sA.ID, DragTargetPos: &dragA})
	if !res.Converged {
		t.Fatalf("linear_coupler did not converge: resid=%g", res.MaxResid)
	}
	if math.Abs(sB.Pose.Pos.X-2.0*sA.Pose.Pos.X) > 1e-2 {
		t.Fatalf("expected dispB = 2*dispA (A=%.3f, B=%.3f)", sA.Pose.Pos.X, sB.Pose.Pos.X)
	}
}

func TestMirrorReplaceCopyWithMatesAndPatternDriven(t *testing.T) {
	// 1. Mirror Component (opposite-hand copy across Right YZ plane).
	asm := NewAssemblyDoc("组件操作测试")
	lPart := makeAsymmetricLPart("L支架")
	c1 := &AssemblyComponent{
		ID: asm.NewID("c"), Name: "L支架<1>", PartName: "L支架", InstanceNum: 1,
		EmbeddedPart: lPart, Pose: Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()}, Fixed: true, Density: 7850,
	}
	asm.Components = append(asm.Components, c1)
	b0 := asm.Rebuild(nil)
	origVol := b0.ByID[c1.ID].Volume

	mirRes, err := MirrorComponent(asm, MirrorComponentOptions{
		SourceCompIDs:      []string{c1.ID},
		StandardPlane:      "Right", // YZ plane X=0
		CreateOppositeHand: true,
	})
	if err != nil || len(mirRes.CreatedCompIDs) != 1 {
		t.Fatalf("MirrorComponent failed: %v %+v", err, mirRes)
	}
	bMir := asm.Rebuild(nil)
	rcOrig := bMir.ByID[c1.ID]
	rcMir := bMir.ByID[mirRes.CreatedCompIDs[0]]
	if math.Abs(rcMir.Volume-origVol) > 1e-2 {
		t.Fatalf("mirrored volume mismatch: orig=%.2f mir=%.2f", origVol, rcMir.Volume)
	}
	// Original X spans [20, 60] => mirrored opposite-hand X must span [-60, -20]!
	if math.Abs(rcMir.BoundsMin.X-(-rcOrig.BoundsMax.X)) > 1e-2 || math.Abs(rcMir.BoundsMax.X-(-rcOrig.BoundsMin.X)) > 1e-2 {
		t.Fatalf("expected mirrored X bounds [%.1f, %.1f], got [%.1f, %.1f]",
			-rcOrig.BoundsMax.X, -rcOrig.BoundsMin.X, rcMir.BoundsMin.X, rcMir.BoundsMax.X)
	}

	// 2. ReplaceComponent preserving compatible mates & flagging broken ones.
	asmRep, rA, rB := newTwoBlockAsm(V3(0, 0, 0), V3(0, 0, 30))
	bRep0 := asmRep.Rebuild(nil)
	var topA, botB MateRef
	for _, fg := range bRep0.ByID[rA.ID].LocalTess[0].FaceGroups {
		if fg.Planar && fg.Normal.Z > 0.9 {
			topA = mateFaceRef(rA.ID, fg)
		}
	}
	for _, fg := range bRep0.ByID[rB.ID].LocalTess[0].FaceGroups {
		if fg.Planar && fg.Normal.Z < -0.9 {
			botB = mateFaceRef(rB.ID, fg)
		}
	}
	mCoinc := &Mate{ID: asmRep.NewID("m"), Name: "重合1", Kind: MateCoincident, RefA: topA, RefB: botB}
	asmRep.Mates = append(asmRep.Mates, mCoinc)
	asmRep.Rebuild(nil)

	// Replace rB with a taller block (same bottom face geometry) => mate preserved/repaired!
	repOut, err := ReplaceComponent(asmRep, nil, ReplaceComponentOptions{
		CompID:          rB.ID,
		NewEmbeddedPart: makeBlockPart("高块B", 20, 20, 50),
		NewPartName:     "高块B",
		ReattachMates:   true,
	})
	if err != nil {
		t.Fatalf("ReplaceComponent failed: %v", err)
	}
	if len(repOut.PreservedMateIDs)+len(repOut.RepairedMateIDs) != 1 || len(repOut.BrokenMateIDs) != 0 {
		t.Fatalf("expected mate preserved/repaired on compatible block replacement, got %+v", repOut)
	}

	// 3. CopyWithMates: duplicate rB and rebind mate to Front plane at Z=50!
	cwmOut, err := CopyWithMates(asmRep, CopyWithMatesOptions{
		SourceCompID: rB.ID,
		Rebindings: map[string]MateRef{
			mCoinc.ID: {ComponentID: "", RefKind: "plane", LocalPoint: V3(0, 0, 50), LocalNormal: V3(0, 0, 1)},
		},
		Offset: V3(40, 0, 0),
	})
	if err != nil || len(cwmOut.NewMateIDs) != 1 {
		t.Fatalf("CopyWithMates failed: %v %+v", err, cwmOut)
	}
	asmRep.Rebuild(nil)
	copiedComp := asmRep.Component(cwmOut.NewCompID)
	if math.Abs(copiedComp.Pose.Pos.Z-50) > 1e-2 {
		t.Fatalf("expected CopyWithMates instance snapped to Z=50, got %.3f", copiedComp.Pose.Pos.Z)
	}

	// 4. Pattern-Driven Component Pattern from 4-hole plate!
	asmPat := NewAssemblyDoc("特征驱动阵列测试")
	holeCenters := []Vec2{{-30, -20}, {30, -20}, {30, 20}, {-30, 20}}
	hostPlate := makePlateWithHolesPart("四孔底板", holeCenters, 8.0)
	boltDoc, _, err := BuildToolboxPart(ToolboxSpec{Kind: ToolboxHexBolt, Size: "M6", Length: 20})
	if err != nil {
		t.Fatalf("BuildToolboxPart failed: %v", err)
	}
	cHost := &AssemblyComponent{
		ID: asmPat.NewID("c"), Name: "四孔底板<1>", PartName: "四孔底板", InstanceNum: 1,
		EmbeddedPart: hostPlate, Pose: IdentityPose(), Fixed: true, Density: 7850,
	}
	cBolt := &AssemblyComponent{
		ID: asmPat.NewID("c"), Name: "六角螺栓<1>", PartName: "六角螺栓", InstanceNum: 1,
		EmbeddedPart: boltDoc, Pose: Pose{Pos: V3(-30, -20, 10), Rot: IdentityQuat()}, Fixed: true, Density: 7850,
	}
	asmPat.Components = []*AssemblyComponent{cHost, cBolt}
	asmPat.Patterns = []*ComponentPattern{
		{
			ID: asmPat.NewID("pat"), Name: "特征驱动阵列1", Kind: "pattern_driven",
			SourceIDs: []string{cBolt.ID}, HostCompID: cHost.ID,
		},
	}
	bPat := asmPat.Rebuild(nil)
	// 1 host + 1 seed bolt + 3 patterned bolts = 5 resolved components!
	if len(bPat.Components) != 5 {
		t.Fatalf("expected 5 resolved components (1 plate + 4 bolts), got %d", len(bPat.Components))
	}
}

func TestAssemblyExtrudedCutAndHoleSeries(t *testing.T) {
	// Two stacked 40x40x10 plates: plate1 Z=[0..10], plate2 Z=[10..20].
	asm := NewAssemblyDoc("装配体特征测试")
	p1 := makeBlockPart("上板", 40, 40, 10)
	p2 := makeBlockPart("下板", 40, 40, 10)
	c1 := &AssemblyComponent{
		ID: asm.NewID("c"), Name: "上板<1>", PartName: "上板", InstanceNum: 1,
		EmbeddedPart: p1, Pose: IdentityPose(), Fixed: true, Density: 7850,
	}
	c2 := &AssemblyComponent{
		ID: asm.NewID("c"), Name: "下板<1>", PartName: "下板", InstanceNum: 1,
		EmbeddedPart: p2, Pose: Pose{Pos: V3(0, 0, 10), Rot: IdentityQuat()}, Fixed: true, Density: 7850,
	}
	asm.Components = []*AssemblyComponent{c1, c2}
	origPartVol := p1.Rebuild().Volume

	// Add 10x10 through Assembly Extruded Cut across both plates!
	asm.Features = append(asm.Features, &AssemblyFeature{
		ID: asm.NewID("af"), Name: "装配体拉伸切除1", Kind: AsmFeatExtrudeCut,
		Plane: Plane{Origin: V3(0, 0, 20), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
		ProfileKind: "rect", Width: 10, Height: 10, Through: true, AutoSelect: true,
	})
	bCut := asm.Rebuild(nil)
	// Each plate loses 10*10*10 = 1000 mm^3 => 16000 - 1000 = 15000 mm^3!
	if math.Abs(bCut.ByID[c1.ID].Volume-15000) > 2.0 || math.Abs(bCut.ByID[c2.ID].Volume-15000) > 2.0 {
		t.Fatalf("expected both plates cut to 15000 mm^3, got c1=%.2f c2=%.2f",
			bCut.ByID[c1.ID].Volume, bCut.ByID[c2.ID].Volume)
	}
	// Source part document MUST remain completely unmutated!
	if math.Abs(p1.Rebuild().Volume-origPartVol) > 1e-3 {
		t.Fatalf("source part was mutated by assembly cut!")
	}

	// Move c2 far away (X=100) and rebuild => c2 is no longer intersected by the cut and regains full 16000 mm^3!
	c2.Pose.Pos = V3(100, 0, 10)
	bMoved := asm.Rebuild(nil)
	if math.Abs(bMoved.ByID[c2.ID].Volume-16000) > 2.0 {
		t.Fatalf("expected moved c2 to rebuild cleanly to 16000 mm^3, got %.2f", bMoved.ByID[c2.ID].Volume)
	}

	// Test Assembly Hole Series (ISO M8 through hole at X=12, Y=0 on c1).
	asm.Features = append(asm.Features, &AssemblyFeature{
		ID: asm.NewID("af"), Name: "孔系列1", Kind: AsmFeatHoleSeries,
		Plane:        Plane{Origin: V3(0, 0, 10), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
		HoleCenters:  []Vec2{{12, 0}},
		HoleStandard: "ISO", HoleSize: "M8", HoleType: "hole", Through: true,
		ScopeCompIDs: []string{c1.ID},
	})
	bHS := asm.Rebuild(nil)
	if bHS.ByID[c1.ID].Volume >= 14600 || bHS.ByID[c1.ID].Volume <= 14000 {
		t.Fatalf("unexpected c1 volume after hole series: %.2f", bHS.ByID[c1.ID].Volume)
	}
}

func TestClearanceAndHoleAlignment(t *testing.T) {
	// Clearance: two 20x20x20 blocks separated by exact 1.5 mm gap along X (cA X=[-10,10], cB X=[11.5,31.5]).
	asmClr, _, _ := newTwoBlockAsm(V3(0, 0, 0), V3(21.5, 0, 0))
	bClr := asmClr.Rebuild(nil)
	clr := CheckAssemblyClearance(asmClr, bClr, ClearanceOptions{MinClearance: 3.0})
	if clr.ViolationCount != 1 || math.Abs(clr.Pairs[0].Distance-1.5) > 1e-2 {
		t.Fatalf("expected 1 clearance violation at 1.5 mm, got %+v", clr)
	}
	clrPass := CheckAssemblyClearance(asmClr, bClr, ClearanceOptions{MinClearance: 1.0})
	if clrPass.ViolationCount != 0 {
		t.Fatalf("expected 0 violations with threshold 1.0 mm, got %+v", clrPass)
	}

	// Hole Alignment: two plates with Ø10 holes, offset by 1.2 mm in X!
	asmHA := NewAssemblyDoc("孔对齐测试")
	pA := makePlateWithHolesPart("板A", []Vec2{{0, 0}}, 10.0)
	pB := makePlateWithHolesPart("板B", []Vec2{{0, 0}}, 10.0)
	asmHA.Components = []*AssemblyComponent{
		{
			ID: asmHA.NewID("c"), Name: "板A<1>", PartName: "板A", InstanceNum: 1,
			EmbeddedPart: pA, Pose: IdentityPose(), Fixed: true,
		},
		{
			ID: asmHA.NewID("c"), Name: "板B<1>", PartName: "板B", InstanceNum: 1,
			EmbeddedPart: pB, Pose: Pose{Pos: V3(1.2, 0, 12), Rot: IdentityQuat()}, Fixed: true,
		},
	}
	bHA := asmHA.Rebuild(nil)
	haRes := CheckHoleAlignment(asmHA, bHA, HoleAlignmentOptions{MaxDeviation: 5.0, AlignedTol: 0.05})
	if haRes.MisalignedCount != 1 || math.Abs(haRes.Pairs[0].Misalignment-1.2) > 1e-2 {
		t.Fatalf("expected 1 misaligned hole pair with 1.2 mm offset, got %+v", haRes)
	}

	// Align plate B to X=0 => aligned!
	asmHA.Components[1].Pose.Pos = V3(0, 0, 12)
	bHA2 := asmHA.Rebuild(nil)
	haRes2 := CheckHoleAlignment(asmHA, bHA2, HoleAlignmentOptions{MaxDeviation: 5.0, AlignedTol: 0.05})
	if haRes2.AlignedCount != 1 || haRes2.MisalignedCount != 0 {
		t.Fatalf("expected 1 aligned hole pair, got %+v", haRes2)
	}
}

func TestToolboxGeneratorsAllFamilies(t *testing.T) {
	catalog := ToolboxCatalog()
	if len(catalog) != 5 {
		t.Fatalf("expected 5 Toolbox families, got %d", len(catalog))
	}
	specs := []ToolboxSpec{
		{Kind: ToolboxHexBolt, Size: "M3", Length: 12},
		{Kind: ToolboxHexBolt, Size: "M8", Length: 30},
		{Kind: ToolboxHexBolt, Size: "M20", Length: 60},
		{Kind: ToolboxSocketCapScrew, Size: "M6", Length: 25},
		{Kind: ToolboxSocketCapScrew, Size: "M12", Length: 40},
		{Kind: ToolboxHexNut, Size: "M8", NominalBore: true},
		{Kind: ToolboxHexNut, Size: "M16"},
		{Kind: ToolboxPlainWasher, Size: "M8"},
		{Kind: ToolboxPlainWasher, Size: "M20"},
		{Kind: ToolboxBallBearing, Size: "608"},
		{Kind: ToolboxBallBearing, Size: "6004"},
		{Kind: ToolboxBallBearing, Size: "6206"},
	}
	for _, sp := range specs {
		doc, desc, err := BuildToolboxPart(sp)
		if err != nil {
			t.Fatalf("BuildToolboxPart(%+v) error: %v", sp, err)
		}
		if desc == "" || doc.Title == "" {
			t.Fatalf("empty title/desc for %+v", sp)
		}
		build := doc.Rebuild()
		if len(build.Bodies) != 1 {
			t.Fatalf("expected one connected part for %+v (warnings=%v)", sp, build.Warnings)
		}
		vol := build.Volume
		if vol <= 1.0 {
			t.Fatalf("invalid volume %.4f for %+v", vol, sp)
		}
		if diag := build.Bodies[0].Diagnose(); diag.OpenEdges != 0 || diag.Inverted {
			t.Fatalf("non-watertight toolbox part %+v: %+v", sp, diag)
		}
	}
}
