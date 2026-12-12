package cad

import (
	"encoding/json"
	"math"
	"testing"
)

// boxSolidMoments returns exact geometric moments (mm³, mm, mm⁵ about local COM)
// for an axis-aligned box [min, max].
func boxSolidMoments(min, max Vec3) SolidMoments {
	a, b, c := max.X-min.X, max.Y-min.Y, max.Z-min.Z
	vol := a * b * c
	return SolidMoments{
		Volume: vol,
		Center: min.Add(max).Scale(0.5),
		Inertia: InertiaTensor{
			Ixx: vol * (b*b + c*c) / 12.0,
			Iyy: vol * (a*a + c*c) / 12.0,
			Izz: vol * (a*a + b*b) / 12.0,
		},
	}
}

func assertExactFloatNear(t *testing.T, name string, got, want, relTol float64) {
	t.Helper()
	scale := math.Max(1.0, math.Abs(want))
	if math.Abs(got-want) > relTol*scale {
		t.Fatalf("%s mismatch: got %.12g, want %.12g (diff=%.3e)", name, got, want, got-want)
	}
}

func assertExactVec3Near(t *testing.T, name string, got, want Vec3, relTol float64) {
	t.Helper()
	assertExactFloatNear(t, name+".X", got.X, want.X, relTol)
	assertExactFloatNear(t, name+".Y", got.Y, want.Y, relTol)
	assertExactFloatNear(t, name+".Z", got.Z, want.Z, relTol)
}

func assertExactInertiaNear(t *testing.T, name string, got, want InertiaTensor, relTol float64) {
	t.Helper()
	// Use trace as common scale so near-zero off-diagonals are compared against tensor magnitude.
	scale := math.Max(1.0, math.Abs(want.Ixx)+math.Abs(want.Iyy)+math.Abs(want.Izz))
	check := func(field string, g, w float64) {
		if math.Abs(g-w) > relTol*scale {
			t.Fatalf("%s.%s mismatch: got %.12g, want %.12g (diff=%.3e)", name, field, g, w, g-w)
		}
	}
	check("Ixx", got.Ixx, want.Ixx)
	check("Iyy", got.Iyy, want.Iyy)
	check("Izz", got.Izz, want.Izz)
	check("Ixy", got.Ixy, want.Ixy)
	check("Ixz", got.Ixz, want.Ixz)
	check("Iyz", got.Iyz, want.Iyz)
}

func TestExactMassSinglePartAndJSON(t *testing.T) {
	min, max := V3(10, -4, 2), V3(30, 6, 8) // 20 x 10 x 6 mm, center (20, 1, 5)
	sm := boxSolidMoments(min, max)
	mesh := BoxMesh(min, max)

	// Explicit density 2700 kg/m³ cross-checked against analytical & mesh kernel.
	got, err := CombineExactMass([]SolidMoments{sm}, nil, 2700)
	if err != nil {
		t.Fatalf("CombineExactMass single failed: %v", err)
	}
	wantMesh := ComputeMassProperties([]*Mesh{mesh}, 2700)
	wantMass := 20.0 * 10.0 * 6.0 * 2700.0 * 1e-9

	assertExactFloatNear(t, "Mass", got.Mass, wantMass, 1e-12)
	assertExactFloatNear(t, "Density", got.Density, 2700, 1e-12)
	assertExactVec3Near(t, "CenterOfMass", got.CenterOfMass, V3(20, 1, 5), 1e-12)
	assertExactFloatNear(t, "Mesh.Mass", got.Mass, wantMesh.Mass, 1e-11)
	assertExactVec3Near(t, "Mesh.COM", got.CenterOfMass, wantMesh.CenterOfMass, 1e-11)
	assertExactInertiaNear(t, "InertiaCOM", got.InertiaCOM, wantMesh.InertiaCOM, 1e-11)
	assertExactInertiaNear(t, "InertiaOrig", got.InertiaOrig, wantMesh.InertiaOrig, 1e-11)

	// Default density (0 -> 7850 kg/m³).
	def, err := CombineExactMass([]SolidMoments{sm}, nil, 0)
	if err != nil {
		t.Fatalf("CombineExactMass default density failed: %v", err)
	}
	assertExactFloatNear(t, "DefaultDensity", def.Density, 7850, 1e-12)
	assertExactFloatNear(t, "DefaultMass", def.Mass, 20.0*10.0*6.0*7850.0*1e-9, 1e-12)

	// Verify standard JSON field names.
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	for _, key := range []string{"mass", "density", "centerOfMass", "inertiaCom", "inertiaOrigin"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("missing JSON key %q in %s", key, string(raw))
		}
	}
}

func TestExactMassRotationAndDirection(t *testing.T) {
	// Long bar along X: 40 x 4 x 2 mm centered at (0, 0, 0).
	bar := boxSolidMoments(V3(-20, -2, -1), V3(20, 2, 1))
	barMesh := BoxMesh(V3(-20, -2, -1), V3(20, 2, 1))
	density := 5000.0
	mass := bar.Volume * density * 1e-9
	ixx0 := mass * (4*4 + 2*2) / 12.0
	iyy0 := mass * (40*40 + 2*2) / 12.0
	izz0 := mass * (40*40 + 4*4) / 12.0

	// +45° about Z: bar lies along y = +x, so ∫xy > 0 => Ixy = -∫xy < 0.
	// -45° about Z: bar lies along y = -x, so ∫xy < 0 => Ixy = -∫xy > 0.
	for _, tc := range []struct {
		name    string
		angle   float64
		wantIxy float64
	}{
		{"+45deg", math.Pi / 4, -0.5 * (iyy0 - ixx0)},
		{"-45deg", -math.Pi / 4, +0.5 * (iyy0 - ixx0)},
		{"+90deg", math.Pi / 2, 0},
	} {
		pose := Pose{Pos: V3(0, 0, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), tc.angle)}
		plan := &ExactAssemblyPlan{
			Parts:     []*ExactPlan{{}},
			Styles:    []ProductStyle{{Density: density}},
			Instances: []ExactInstance{{Part: 0, Pose: pose}},
		}
		got, err := CombineExactMass([]SolidMoments{bar}, plan, 0)
		if err != nil {
			t.Fatalf("%s failed: %v", tc.name, err)
		}
		assertExactFloatNear(t, tc.name+".Ixy", got.InertiaCOM.Ixy, tc.wantIxy, 1e-12)
		assertExactFloatNear(t, tc.name+".Izz", got.InertiaCOM.Izz, izz0, 1e-12)
		if tc.name == "+90deg" {
			assertExactFloatNear(t, "+90deg.Ixx", got.InertiaCOM.Ixx, iyy0, 1e-12)
			assertExactFloatNear(t, "+90deg.Iyy", got.InertiaCOM.Iyy, ixx0, 1e-12)
		}

		// Cross-check with rotated mesh.
		rotMesh := barMesh.Transform(pose.ToMat4())
		mp := ComputeMassProperties([]*Mesh{rotMesh}, density)
		assertExactInertiaNear(t, tc.name+".Mesh", got.InertiaCOM, mp.InertiaCOM, 1e-11)
	}

	// General 3D rotation + off-center local COM + world translation.
	offMin, offMax := V3(5, -3, 2), V3(25, 7, 6)
	offSM := boxSolidMoments(offMin, offMax)
	offMesh := BoxMesh(offMin, offMax)
	pose := Pose{
		Pos: V3(-30, 45, 18),
		Rot: QuatFromAxisAngle(V3(1, 2, -3), 1.15),
	}
	plan := &ExactAssemblyPlan{
		Parts:     []*ExactPlan{{}},
		Styles:    []ProductStyle{{Density: 3200}},
		Instances: []ExactInstance{{Part: 0, Pose: pose}},
	}
	got, err := CombineExactMass([]SolidMoments{offSM}, plan, 9999)
	if err != nil {
		t.Fatalf("3D rotation failed: %v", err)
	}
	mp := ComputeMassProperties([]*Mesh{offMesh.Transform(pose.ToMat4())}, 3200)
	assertExactFloatNear(t, "3D.Mass", got.Mass, mp.Mass, 1e-11)
	assertExactVec3Near(t, "3D.COM", got.CenterOfMass, mp.CenterOfMass, 1e-11)
	assertExactInertiaNear(t, "3D.InertiaCOM", got.InertiaCOM, mp.InertiaCOM, 1e-11)
	assertExactInertiaNear(t, "3D.InertiaOrig", got.InertiaOrig, mp.InertiaOrig, 1e-11)
}

func TestExactMassHugeTranslationStability(t *testing.T) {
	box := boxSolidMoments(V3(-5, -5, -5), V3(5, 5, 5))
	basePlan := &ExactAssemblyPlan{
		Parts:  []*ExactPlan{{}},
		Styles: []ProductStyle{{Density: 7850}},
		Instances: []ExactInstance{
			{Part: 0, Pose: Pose{Pos: V3(-10, 0, 0), Rot: IdentityQuat()}},
			{Part: 0, Pose: Pose{Pos: V3(10, 0, 0), Rot: QuatFromAxisAngle(V3(1, 1, 1), 0.7)}},
		},
	}
	base, err := CombineExactMass([]SolidMoments{box}, basePlan, 0)
	if err != nil {
		t.Fatalf("base CombineExactMass failed: %v", err)
	}

	// Shift entire assembly by 1e8 mm: naive origin-frame subtraction would lose
	// all 16 digits of float64 precision (shift² = 1e16 vs local inertia ~ 10).
	shift := V3(1e8, -2e8, 3e8)
	shiftedPlan := &ExactAssemblyPlan{
		Parts:  []*ExactPlan{{}},
		Styles: []ProductStyle{{Density: 7850}},
		Instances: []ExactInstance{
			{Part: 0, Pose: Pose{Pos: V3(-10, 0, 0).Add(shift), Rot: IdentityQuat()}},
			{Part: 0, Pose: Pose{Pos: V3(10, 0, 0).Add(shift), Rot: QuatFromAxisAngle(V3(1, 1, 1), 0.7)}},
		},
	}
	shifted, err := CombineExactMass([]SolidMoments{box}, shiftedPlan, 0)
	if err != nil {
		t.Fatalf("shifted CombineExactMass failed: %v", err)
	}

	assertExactFloatNear(t, "HugeShift.Mass", shifted.Mass, base.Mass, 1e-12)
	assertExactVec3Near(t, "HugeShift.COM", shifted.CenterOfMass, base.CenterOfMass.Add(shift), 1e-12)
	assertExactInertiaNear(t, "HugeShift.InertiaCOM", shifted.InertiaCOM, base.InertiaCOM, 1e-10)

	wantOrig := shiftInertia(shifted.InertiaCOM, shifted.Mass, shifted.CenterOfMass)
	assertExactInertiaNear(t, "HugeShift.InertiaOrig", shifted.InertiaOrig, wantOrig, 1e-12)
}

func TestExactMassMultiDensityAndMultiInstance(t *testing.T) {
	// Two distinct products:
	// Part 0: 20 x 10 x 10 box, style density 0 -> must default to 7850 (NOT density arg!).
	// Part 1: 10 x 10 x 30 box, style density 2700.
	p0Min, p0Max := V3(0, 0, 0), V3(20, 10, 10)
	p1Min, p1Max := V3(-5, -5, 0), V3(5, 5, 30)
	sm0 := boxSolidMoments(p0Min, p0Max)
	sm1 := boxSolidMoments(p1Min, p1Max)
	m0 := BoxMesh(p0Min, p0Max)
	m1 := BoxMesh(p1Min, p1Max)

	pose0a := Pose{Pos: V3(0, 0, 0), Rot: IdentityQuat()}
	pose0b := Pose{Pos: V3(40, 15, -5), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/3)}
	pose1a := Pose{Pos: V3(-15, 25, 10), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}

	plan := &ExactAssemblyPlan{
		Parts: []*ExactPlan{{}, {}},
		Styles: []ProductStyle{
			{Density: 0},    // unspecified -> 7850
			{Density: 2700}, // aluminum
		},
		Instances: []ExactInstance{
			{ID: "i0a", Part: 0, Pose: pose0a},
			{ID: "i0b", Part: 0, Pose: pose0b},
			{ID: "i1a", Part: 1, Pose: pose1a},
		},
	}

	// Pass density=1234 to verify it is NOT applied to assembly mode.
	got, err := CombineExactMass([]SolidMoments{sm0, sm1}, plan, 1234)
	if err != nil {
		t.Fatalf("CombineExactMass assembly failed: %v", err)
	}

	// Cross-check against ComputeAssemblyMassProperties using transformed meshes.
	build := &AssemblyBuildResult{
		Components: []*ResolvedComponent{
			{Comp: &AssemblyComponent{ID: "i0a", Density: 0}, WorldMeshes: []*Mesh{m0.Transform(pose0a.ToMat4())}},
			{Comp: &AssemblyComponent{ID: "i0b", Density: 0}, WorldMeshes: []*Mesh{m0.Transform(pose0b.ToMat4())}},
			{Comp: &AssemblyComponent{ID: "i1a", Density: 2700}, WorldMeshes: []*Mesh{m1.Transform(pose1a.ToMat4())}},
		},
	}
	meshAsm := ComputeAssemblyMassProperties(nil, build)

	wantVol := 2*sm0.Volume + sm1.Volume
	wantMass := (2*sm0.Volume*7850.0 + sm1.Volume*2700.0) * 1e-9
	wantEqDensity := (2*sm0.Volume*7850.0 + sm1.Volume*2700.0) / wantVol

	assertExactFloatNear(t, "Asm.Mass", got.Mass, wantMass, 1e-12)
	assertExactFloatNear(t, "Asm.Density", got.Density, wantEqDensity, 1e-12)
	assertExactFloatNear(t, "Asm.MeshMass", got.Mass, meshAsm.Mass, 1e-11)
	assertExactFloatNear(t, "Asm.MeshDensity", got.Density, meshAsm.Density, 1e-11)
	assertExactVec3Near(t, "Asm.COM", got.CenterOfMass, meshAsm.CenterOfMass, 1e-11)
	assertExactInertiaNear(t, "Asm.InertiaCOM", got.InertiaCOM, meshAsm.InertiaCOM, 1e-11)
	assertExactInertiaNear(t, "Asm.InertiaOrig", got.InertiaOrig, meshAsm.InertiaOrig, 1e-11)

	// Also verify omitted Styles slice defaults all parts to 7850 (ignoring density arg).
	noStylesPlan := &ExactAssemblyPlan{
		Parts:     []*ExactPlan{{}},
		Instances: []ExactInstance{{Part: 0, Pose: pose0a}},
	}
	noStylesRes, err := CombineExactMass([]SolidMoments{sm0}, noStylesPlan, 1234)
	if err != nil {
		t.Fatalf("CombineExactMass omitted styles failed: %v", err)
	}
	assertExactFloatNear(t, "OmittedStyles.Density", noStylesRes.Density, 7850, 1e-12)
}

func TestExactMassValidationErrors(t *testing.T) {
	valid := boxSolidMoments(V3(0, 0, 0), V3(10, 10, 10))
	onePlan := func(pose Pose, styleDensity float64) *ExactAssemblyPlan {
		return &ExactAssemblyPlan{
			Parts:     []*ExactPlan{{}},
			Styles:    []ProductStyle{{Density: styleDensity}},
			Instances: []ExactInstance{{Part: 0, Pose: pose}},
		}
	}

	cases := []struct {
		name    string
		parts   []SolidMoments
		plan    *ExactAssemblyPlan
		density float64
	}{
		{"single empty parts", nil, nil, 7850},
		{"single two parts", []SolidMoments{valid, valid}, nil, 7850},
		{"single negative density", []SolidMoments{valid}, nil, -100},
		{"single NaN density", []SolidMoments{valid}, nil, math.NaN()},
		{"single Inf density", []SolidMoments{valid}, nil, math.Inf(1)},
		{"zero volume", []SolidMoments{{Volume: 0, Inertia: valid.Inertia}}, nil, 7850},
		{"negative volume", []SolidMoments{{Volume: -5, Inertia: valid.Inertia}}, nil, 7850},
		{"NaN volume", []SolidMoments{{Volume: math.NaN(), Inertia: valid.Inertia}}, nil, 7850},
		{"Inf center", []SolidMoments{{Volume: 100, Center: V3(math.Inf(1), 0, 0), Inertia: valid.Inertia}}, nil, 7850},
		{"NaN inertia", []SolidMoments{{Volume: 100, Inertia: InertiaTensor{Ixx: math.NaN(), Iyy: 1, Izz: 1}}}, nil, 7850},
		{"negative diag inertia", []SolidMoments{{Volume: 100, Inertia: InertiaTensor{Ixx: -1, Iyy: 10, Izz: 10}}}, nil, 7850},
		{"non-PSD off-diag inertia", []SolidMoments{{Volume: 100, Inertia: InertiaTensor{Ixx: 10, Iyy: 10, Izz: 10, Ixy: 20}}}, nil, 7850},
		{"single mass overflow", []SolidMoments{{Volume: 1e308, Inertia: valid.Inertia}}, nil, 1e15},
		{"single inertia orig overflow", []SolidMoments{{Volume: 100, Center: V3(1e160, 0, 0), Inertia: valid.Inertia}}, nil, 7850},
		{"asm empty parts", nil, &ExactAssemblyPlan{}, 0},
		{"asm part count mismatch", []SolidMoments{valid}, &ExactAssemblyPlan{Parts: []*ExactPlan{{}, {}}, Instances: []ExactInstance{{Part: 0, Pose: IdentityPose()}}}, 0},
		{"asm style count mismatch", []SolidMoments{valid}, &ExactAssemblyPlan{Parts: []*ExactPlan{{}}, Styles: []ProductStyle{{}, {}}, Instances: []ExactInstance{{Part: 0, Pose: IdentityPose()}}}, 0},
		{"asm empty instances", []SolidMoments{valid}, &ExactAssemblyPlan{Parts: []*ExactPlan{{}}}, 0},
		{"asm negative part index", []SolidMoments{valid}, &ExactAssemblyPlan{Parts: []*ExactPlan{{}}, Instances: []ExactInstance{{Part: -1, Pose: IdentityPose()}}}, 0},
		{"asm out-of-range part index", []SolidMoments{valid}, &ExactAssemblyPlan{Parts: []*ExactPlan{{}}, Instances: []ExactInstance{{Part: 1, Pose: IdentityPose()}}}, 0},
		{"asm negative style density", []SolidMoments{valid}, onePlan(IdentityPose(), -50), 0},
		{"asm NaN style density", []SolidMoments{valid}, onePlan(IdentityPose(), math.NaN()), 0},
		{"asm NaN pos", []SolidMoments{valid}, onePlan(Pose{Pos: V3(math.NaN(), 0, 0), Rot: IdentityQuat()}, 7850), 0},
		{"asm Inf pos", []SolidMoments{valid}, onePlan(Pose{Pos: V3(0, math.Inf(-1), 0), Rot: IdentityQuat()}, 7850), 0},
		{"asm zero quat", []SolidMoments{valid}, onePlan(Pose{Rot: Quat{}}, 7850), 0},
		{"asm non-unit quat", []SolidMoments{valid}, onePlan(Pose{Rot: Quat{0, 0, 0, 2}}, 7850), 0},
		{"asm NaN quat", []SolidMoments{valid}, onePlan(Pose{Rot: Quat{0, 0, math.NaN(), 1}}, 7850), 0},
		{"asm overflow quat", []SolidMoments{valid}, onePlan(Pose{Rot: Quat{1e200, 0, 0, 1}}, 7850), 0},
		{"asm orig inertia overflow", []SolidMoments{valid}, onePlan(Pose{Pos: V3(1e160, 0, 0), Rot: IdentityQuat()}, 7850), 0},
		{"asm inertia sum overflow", []SolidMoments{{Volume: 100, Inertia: InertiaTensor{Ixx: 1e308, Iyy: 1e308, Izz: 1e308}}}, &ExactAssemblyPlan{
			Parts:  []*ExactPlan{{}},
			Styles: []ProductStyle{{Density: 1e12}},
			Instances: []ExactInstance{
				{Part: 0, Pose: IdentityPose()},
				{Part: 0, Pose: IdentityPose()},
			},
		}, 0},
	}

	for _, tc := range cases {
		if _, err := CombineExactMass(tc.parts, tc.plan, tc.density); err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
}
