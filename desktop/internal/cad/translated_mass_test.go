package cad

import (
	"fmt"
	"math"
	"testing"
)

func analyticalRotatedBoxInertia(a, b, c, densityKgM3 float64, rot Quat) InertiaTensor {
	mass := a * b * c * densityKgM3 * 1e-9
	local := InertiaTensor{
		Ixx: mass * (b*b + c*c) / 12.0,
		Iyy: mass * (a*a + c*c) / 12.0,
		Izz: mass * (a*a + b*b) / 12.0,
	}
	return rotateInertia(Pose{Rot: rot}.ToMat4(), local)
}

func maxInertiaRelErr(got, want InertiaTensor) float64 {
	scale := math.Max(1.0, math.Abs(want.Ixx)+math.Abs(want.Iyy)+math.Abs(want.Izz))
	diffs := []float64{
		math.Abs(got.Ixx - want.Ixx),
		math.Abs(got.Iyy - want.Iyy),
		math.Abs(got.Izz - want.Izz),
		math.Abs(got.Ixy - want.Ixy),
		math.Abs(got.Ixz - want.Ixz),
		math.Abs(got.Iyz - want.Iyz),
	}
	maxDiff := 0.0
	for _, d := range diffs {
		if d > maxDiff {
			maxDiff = d
		}
	}
	return maxDiff / scale
}

func TestTranslatedRotatedBoxMassProperties(t *testing.T) {
	// 20 x 10 x 6 mm box, off-center in local frame so rotation also shifts COM.
	minPt, maxPt := V3(2, -3, 1), V3(22, 7, 7)
	a, b, c := 20.0, 10.0, 6.0
	density := 2700.0
	wantVol := a * b * c
	wantArea := 2 * (a*b + b*c + c*a)
	wantMass := wantVol * density * 1e-9

	rot := QuatFromAxisAngle(V3(1, 2, -3), 1.15)
	basePose := Pose{Pos: V3(0, 0, 0), Rot: rot}
	baseMesh := BoxMesh(minPt, maxPt).Transform(basePose.ToMat4())
	baseMP := ComputeMassProperties([]*Mesh{baseMesh}, density)

	localCenter := minPt.Add(maxPt).Scale(0.5)
	wantBaseCOM := rot.Rotate(localCenter)
	wantInertiaCOM := analyticalRotatedBoxInertia(a, b, c, density, rot)

	// Sanity check un-translated mesh against analytical values.
	assertExactFloatNear(t, "base.Volume", baseMP.Volume, wantVol, 1e-12)
	assertExactFloatNear(t, "base.Area", baseMP.Area, wantArea, 1e-12)
	assertExactVec3Near(t, "base.COM", baseMP.CenterOfMass, wantBaseCOM, 1e-12)
	assertExactInertiaNear(t, "base.InertiaCOM", baseMP.InertiaCOM, wantInertiaCOM, 1e-12)

	shifts := []struct {
		name   string
		offset Vec3
		relTol float64
		comTol float64
	}{
		{"+1e6", V3(1e6, -1e6, 1e6), 1e-8, 1e-7},
		{"-1e6", V3(-1e6, 1e6, -1e6), 1e-8, 1e-7},
		{"+1e8", V3(1e8, -2e8, 3e8), 1e-6, 1e-5},
		{"-1e8", V3(-1e8, 1e8, -1e8), 1e-6, 1e-5},
	}

	for _, tc := range shifts {
		t.Run(tc.name, func(t *testing.T) {
			shiftedMesh := baseMesh.Translate(tc.offset)
			got := ComputeMassProperties([]*Mesh{shiftedMesh}, density)

			wantCOM := wantBaseCOM.Add(tc.offset)
			wantOrig := shiftInertia(wantInertiaCOM, wantMass, wantCOM)

			t.Logf("%s err: volRel=%.3e areaRel=%.3e comDist=%.3e iComRel=%.3e iOrigRel=%.3e",
				tc.name,
				math.Abs(got.Volume-wantVol)/wantVol,
				math.Abs(got.Area-wantArea)/wantArea,
				got.CenterOfMass.Dist(wantCOM),
				maxInertiaRelErr(got.InertiaCOM, wantInertiaCOM),
				maxInertiaRelErr(got.InertiaOrig, wantOrig),
			)

			// Compare against analytical values.
			assertExactFloatNear(t, "Volume(analytic)", got.Volume, wantVol, tc.relTol)
			assertExactFloatNear(t, "Area(analytic)", got.Area, wantArea, tc.relTol)
			assertExactFloatNear(t, "Mass(analytic)", got.Mass, wantMass, tc.relTol)
			if d := got.CenterOfMass.Dist(wantCOM); d > tc.comTol {
				t.Fatalf("COM(analytic) dist=%.3e > %.3e (got=%v want=%v)", d, tc.comTol, got.CenterOfMass, wantCOM)
			}
			assertExactInertiaNear(t, "InertiaCOM(analytic)", got.InertiaCOM, wantInertiaCOM, tc.relTol)
			assertExactInertiaNear(t, "InertiaOrig(analytic)", got.InertiaOrig, wantOrig, tc.relTol)

			// Compare against un-translated baseline.
			assertExactFloatNear(t, "Volume(base)", got.Volume, baseMP.Volume, tc.relTol)
			assertExactFloatNear(t, "Area(base)", got.Area, baseMP.Area, tc.relTol)
			if d := got.CenterOfMass.Dist(baseMP.CenterOfMass.Add(tc.offset)); d > tc.comTol {
				t.Fatalf("COM(base) dist=%.3e > %.3e", d, tc.comTol)
			}
			assertExactInertiaNear(t, "InertiaCOM(base)", got.InertiaCOM, baseMP.InertiaCOM, tc.relTol)

			// Verify inverted mesh yields identical positive mass properties at large translation.
			invMesh := shiftedMesh.Clone()
			for i := range invMesh.Tris {
				invMesh.Tris[i][1], invMesh.Tris[i][2] = invMesh.Tris[i][2], invMesh.Tris[i][1]
			}
			gotInv := ComputeMassProperties([]*Mesh{invMesh}, density)
			assertExactFloatNear(t, "Inverted.Volume", gotInv.Volume, wantVol, tc.relTol)
			assertExactInertiaNear(t, "Inverted.InertiaCOM", gotInv.InertiaCOM, wantInertiaCOM, tc.relTol)
			assertExactInertiaNear(t, "Inverted.InertiaOrig", gotInv.InertiaOrig, wantOrig, tc.relTol)

			// Verify Mesh.CenterOfMass and Mesh.Diagnose at large translation.
			if d := shiftedMesh.CenterOfMass().Dist(wantCOM); d > tc.comTol {
				t.Fatalf("Mesh.CenterOfMass dist=%.3e > %.3e", d, tc.comTol)
			}
			diag := shiftedMesh.Diagnose()
			if diag.Inverted || diag.OpenEdges != 0 {
				t.Fatalf("Mesh.Diagnose unexpected: %+v", diag)
			}
			assertExactFloatNear(t, "Diagnose.Volume", diag.Volume, wantVol, tc.relTol)
		})
	}
}

func TestTranslatedMultiBodyFarApart(t *testing.T) {
	density := 7850.0
	b1Dims := V3(20, 10, 6)
	b2Dims := V3(12, 16, 8)
	rot1 := QuatFromAxisAngle(V3(0, 1, 1), 0.8)
	rot2 := QuatFromAxisAngle(V3(2, -1, 1), -1.2)

	makeBox := func(dims Vec3, rot Quat, center Vec3) *Mesh {
		half := dims.Scale(0.5)
		m := BoxMesh(half.Scale(-1), half)
		pose := Pose{Pos: center, Rot: rot}
		return m.Transform(pose.ToMat4())
	}

	cases := []struct {
		name   string
		c1, c2 Vec3
		relTol float64
		comTol float64
	}{
		{
			name:   "clustered_at_1e8",
			c1:     V3(1e8-30, -1e8+15, 1e8-10),
			c2:     V3(1e8+50, -1e8-25, 1e8+40),
			relTol: 1e-6,
			comTol: 1e-5,
		},
		{
			name:   "far_apart_pm_1e6",
			c1:     V3(-1e6, 2e6, -1e6),
			c2:     V3(1e6, -1e6, 2e6),
			relTol: 1e-8,
			comTol: 1e-4, // ~volRel * separation (~1e-11 * 4.7e6)
		},
		{
			name:   "far_apart_pm_1e8",
			c1:     V3(-1e8, 0, 1e8),
			c2:     V3(1e8, 1e8, -1e8),
			relTol: 1e-6,
			comTol: 1.0, // ~volRel * separation (~3e-10 * 3e8 ≈ 0.1 mm, relErr ~ 2e-9)
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m1 := makeBox(b1Dims, rot1, tc.c1)
			m2 := makeBox(b2Dims, rot2, tc.c2)
			got := ComputeMassProperties([]*Mesh{m1, m2}, density)

			v1 := b1Dims.X * b1Dims.Y * b1Dims.Z
			v2 := b2Dims.X * b2Dims.Y * b2Dims.Z
			wantVol := v1 + v2
			wantArea := 2*(b1Dims.X*b1Dims.Y+b1Dims.Y*b1Dims.Z+b1Dims.Z*b1Dims.X) +
				2*(b2Dims.X*b2Dims.Y+b2Dims.Y*b2Dims.Z+b2Dims.Z*b2Dims.X)
			mass1 := v1 * density * 1e-9
			mass2 := v2 * density * 1e-9
			wantMass := mass1 + mass2

			wantCOM := tc.c1.Add(tc.c2.Sub(tc.c1).Scale(v2 / wantVol))
			i1 := analyticalRotatedBoxInertia(b1Dims.X, b1Dims.Y, b1Dims.Z, density, rot1)
			i2 := analyticalRotatedBoxInertia(b2Dims.X, b2Dims.Y, b2Dims.Z, density, rot2)
			wantICOM := addInertia(
				shiftInertia(i1, mass1, tc.c1.Sub(wantCOM)),
				shiftInertia(i2, mass2, tc.c2.Sub(wantCOM)),
			)
			wantIOrig := shiftInertia(wantICOM, wantMass, wantCOM)

			t.Logf("%s err: volRel=%.3e areaRel=%.3e comDist=%.3e iComRel=%.3e iOrigRel=%.3e",
				tc.name,
				math.Abs(got.Volume-wantVol)/wantVol,
				math.Abs(got.Area-wantArea)/wantArea,
				got.CenterOfMass.Dist(wantCOM),
				maxInertiaRelErr(got.InertiaCOM, wantICOM),
				maxInertiaRelErr(got.InertiaOrig, wantIOrig),
			)

			assertExactFloatNear(t, "Volume", got.Volume, wantVol, tc.relTol)
			assertExactFloatNear(t, "Area", got.Area, wantArea, tc.relTol)
			assertExactFloatNear(t, "Mass", got.Mass, wantMass, tc.relTol)
			if d := got.CenterOfMass.Dist(wantCOM); d > tc.comTol {
				t.Fatalf("COM dist=%.3e > %.3e (got=%v want=%v)", d, tc.comTol, got.CenterOfMass, wantCOM)
			}
			assertExactInertiaNear(t, "InertiaCOM", got.InertiaCOM, wantICOM, tc.relTol)
			assertExactInertiaNear(t, "InertiaOrig", got.InertiaOrig, wantIOrig, tc.relTol)
		})
	}
}

func TestTranslatedHeterogeneousAssemblyMassProperties(t *testing.T) {
	// Three components with distinct densities, dimensions, and rotations.
	type spec struct {
		id      string
		dims    Vec3
		density float64
		rot     Quat
		pos     Vec3
	}
	specs := []spec{
		{"steel", V3(24, 12, 8), 7850, QuatFromAxisAngle(V3(1, 0, 2), 0.7), V3(-30, 10, -5)},
		{"alum", V3(18, 14, 10), 2700, QuatFromAxisAngle(V3(0, 1, -1), 1.1), V3(25, -20, 15)},
		{"brass", V3(10, 10, 30), 8500, QuatFromAxisAngle(V3(-1, 2, 1), -0.9), V3(5, 35, -20)},
	}

	buildAssembly := func(shift Vec3) (*AssemblyBuildResult, float64, float64, float64, Vec3, InertiaTensor, InertiaTensor) {
		var comps []*ResolvedComponent
		var totalVol, totalArea, totalMass float64
		type analyticPart struct {
			mass float64
			com  Vec3
			iCOM InertiaTensor
		}
		var parts []analyticPart

		for _, sp := range specs {
			half := sp.dims.Scale(0.5)
			pos := sp.pos.Add(shift)
			mesh := BoxMesh(half.Scale(-1), half).Transform(Pose{Pos: pos, Rot: sp.rot}.ToMat4())
			comps = append(comps, &ResolvedComponent{
				Comp:        &AssemblyComponent{ID: sp.id, Name: sp.id, Density: sp.density},
				WorldMeshes: []*Mesh{mesh},
			})
			v := sp.dims.X * sp.dims.Y * sp.dims.Z
			ar := 2 * (sp.dims.X*sp.dims.Y + sp.dims.Y*sp.dims.Z + sp.dims.Z*sp.dims.X)
			m := v * sp.density * 1e-9
			totalVol += v
			totalArea += ar
			totalMass += m
			parts = append(parts, analyticPart{
				mass: m,
				com:  pos,
				iCOM: analyticalRotatedBoxInertia(sp.dims.X, sp.dims.Y, sp.dims.Z, sp.density, sp.rot),
			})
		}

		anchor := parts[0].com
		var comOffset Vec3
		for _, p := range parts {
			comOffset = comOffset.Add(p.com.Sub(anchor).Scale(p.mass / totalMass))
		}
		wantCOM := anchor.Add(comOffset)
		var wantICOM InertiaTensor
		for _, p := range parts {
			wantICOM = addInertia(wantICOM, shiftInertia(p.iCOM, p.mass, p.com.Sub(wantCOM)))
		}
		wantIOrig := shiftInertia(wantICOM, totalMass, wantCOM)
		return &AssemblyBuildResult{Components: comps}, totalVol, totalArea, totalMass, wantCOM, wantICOM, wantIOrig
	}

	baseBuild, _, _, _, _, _, _ := buildAssembly(Vec3{})
	baseRes := ComputeAssemblyMassProperties(nil, baseBuild)

	shifts := []struct {
		name   string
		offset Vec3
		relTol float64
		comTol float64
	}{
		{"+1e6", V3(1e6, -1e6, 1e6), 1e-8, 1e-7},
		{"-1e6", V3(-1e6, 1e6, -1e6), 1e-8, 1e-7},
		{"+1e8", V3(1e8, -2e8, 3e8), 1e-6, 1e-5},
		{"-1e8", V3(-1e8, 1e8, -1e8), 1e-6, 1e-5},
	}

	for _, tc := range shifts {
		t.Run(tc.name, func(t *testing.T) {
			build, wantVol, wantArea, wantMass, wantCOM, wantICOM, wantIOrig := buildAssembly(tc.offset)
			got := ComputeAssemblyMassProperties(nil, build)

			t.Logf("%s err: volRel=%.3e areaRel=%.3e massRel=%.3e comDist=%.3e iComRel=%.3e iOrigRel=%.3e",
				tc.name,
				math.Abs(got.Volume-wantVol)/wantVol,
				math.Abs(got.Area-wantArea)/wantArea,
				math.Abs(got.Mass-wantMass)/wantMass,
				got.CenterOfMass.Dist(wantCOM),
				maxInertiaRelErr(got.InertiaCOM, wantICOM),
				maxInertiaRelErr(got.InertiaOrig, wantIOrig),
			)

			assertExactFloatNear(t, "Volume", got.Volume, wantVol, tc.relTol)
			assertExactFloatNear(t, "Area", got.Area, wantArea, tc.relTol)
			assertExactFloatNear(t, "Mass", got.Mass, wantMass, tc.relTol)
			assertExactFloatNear(t, "Density", got.Density, wantMass/(wantVol*1e-9), tc.relTol)
			if d := got.CenterOfMass.Dist(wantCOM); d > tc.comTol {
				t.Fatalf("COM dist=%.3e > %.3e (got=%v want=%v)", d, tc.comTol, got.CenterOfMass, wantCOM)
			}
			assertExactInertiaNear(t, "InertiaCOM", got.InertiaCOM, wantICOM, tc.relTol)
			assertExactInertiaNear(t, "InertiaOrig", got.InertiaOrig, wantIOrig, tc.relTol)

			// Compare against un-translated assembly baseline.
			assertExactFloatNear(t, "Volume(base)", got.Volume, baseRes.Volume, tc.relTol)
			assertExactFloatNear(t, "Mass(base)", got.Mass, baseRes.Mass, tc.relTol)
			assertExactInertiaNear(t, "InertiaCOM(base)", got.InertiaCOM, baseRes.InertiaCOM, tc.relTol)
		})
	}
}

func TestMeshSignedVolumeClosedAndOpenAtDistance(t *testing.T) {
	// Closed rotated box at ±1e6 and ±1e8 mm (both outward and inverted).
	rot := QuatFromAxisAngle(V3(1, 2, 3), 0.9)
	baseBox := BoxMesh(V3(-10, -5, -3), V3(10, 5, 3)).Transform(Pose{Rot: rot}.ToMat4())
	wantVol := 20.0 * 10.0 * 6.0

	for _, tc := range []struct {
		name   string
		offset Vec3
		relTol float64
	}{
		{"+1e6", V3(1e6, -1e6, 1e6), 1e-8},
		{"-1e6", V3(-1e6, 1e6, -1e6), 1e-8},
		{"+1e8", V3(1e8, -2e8, 3e8), 1e-6},
		{"-1e8", V3(-1e8, 1e8, -1e8), 1e-6},
	} {
		t.Run("closed_"+tc.name, func(t *testing.T) {
			m := baseBox.Translate(tc.offset)
			got := m.SignedVolume()
			t.Logf("closed %s: got=%.12g want=%.12g relErr=%.3e", tc.name, got, wantVol, math.Abs(got-wantVol)/wantVol)
			assertExactFloatNear(t, fmt.Sprintf("SignedVolume(%s)", tc.name), got, wantVol, tc.relTol)

			// Inverted closed box must report -wantVol.
			inv := m.Clone()
			for i := range inv.Tris {
				inv.Tris[i][1], inv.Tris[i][2] = inv.Tris[i][2], inv.Tris[i][1]
			}
			gotInv := inv.SignedVolume()
			assertExactFloatNear(t, fmt.Sprintf("InvertedSignedVolume(%s)", tc.name), gotInv, -wantVol, tc.relTol)
		})
	}

	// Open mesh 1: single triangle in plane z = h; origin-cone signed volume = w * d * h / 6.
	t.Run("open_single_triangle", func(t *testing.T) {
		w, d, h := 10.0, 20.0, 15.0
		tri := &Mesh{
			Verts: []Vec3{
				V3(1e6, -1e6, h),
				V3(1e6+w, -1e6, h),
				V3(1e6, -1e6+d, h),
			},
			Tris: []Tri{{0, 1, 2}},
		}
		want := w * d * h / 6.0
		got := tri.SignedVolume()
		t.Logf("open single tri: got=%.12g want=%.12g relErr=%.3e", got, want, math.Abs(got-want)/want)
		assertExactFloatNear(t, "openTri.SignedVolume", got, want, 1e-8)
	})

	// Open mesh 2: box missing its top face (z = z0 + c).
	// Exact origin-cone signed volume = a*b*c - a*b*(z0+c)/3.
	t.Run("open_box_missing_top", func(t *testing.T) {
		a, b, c := 20.0, 10.0, 6.0
		x0, y0, z0 := 1e6, -1e6, 30.0
		full := BoxMesh(V3(x0, y0, z0), V3(x0+a, y0+b, z0+c))
		open := &Mesh{Verts: append([]Vec3{}, full.Verts...)}
		for i, tri := range full.Tris {
			if full.FaceIDs[i] == "box:top" {
				continue
			}
			open.Tris = append(open.Tris, tri)
		}
		want := a*b*c - a*b*(z0+c)/3.0
		got := open.SignedVolume()
		t.Logf("open box (no top): got=%.12g want=%.12g relErr=%.3e", got, want, math.Abs(got-want)/math.Abs(want))
		assertExactFloatNear(t, "openBox.SignedVolume", got, want, 1e-8)
	})
}
