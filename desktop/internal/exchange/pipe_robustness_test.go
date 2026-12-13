package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// tiltedPlane constructs an orthonormal tilted plane with a rotated local X/Y basis
// so tests never rely on axis-aligned local frames.
func tiltedPlane(origin, normal cad.Vec3, spinDeg float64) cad.Plane {
	base := cad.AxisAlignedPlane(origin, normal)
	rad := spinDeg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	x := base.XDir.Scale(c).Add(base.YDir.Scale(s)).Unit()
	y := base.Normal().Cross(x).Unit()
	return cad.Plane{Origin: origin, XDir: x, YDir: y}
}

func polar2(center cad.Vec2, r, deg float64) cad.Vec2 {
	rad := deg * math.Pi / 180
	return center.Add(cad.V2(math.Cos(rad)*r, math.Sin(rad)*r))
}

func unitDir2(deg float64) cad.Vec2 {
	rad := deg * math.Pi / 180
	return cad.V2(math.Cos(rad), math.Sin(rad))
}

// meshWindingNumber computes the exact generalized winding number at p via
// Van Oosterom & Strackee's solid-angle formula. For a closed outward-oriented
// solid, W(p) == +1 inside the material and 0 outside (including inside a hollow cavity).
func meshWindingNumber(m *cad.Mesh, p cad.Vec3) float64 {
	var omega float64
	for _, tri := range m.Tris {
		a := m.Verts[tri[0]].Sub(p)
		b := m.Verts[tri[1]].Sub(p)
		c := m.Verts[tri[2]].Sub(p)
		la, lb, lc := a.Len(), b.Len(), c.Len()
		if la < 1e-12 || lb < 1e-12 || lc < 1e-12 {
			continue
		}
		num := a.Dot(b.Cross(c))
		den := la*lb*lc + a.Dot(b)*lc + b.Dot(c)*la + c.Dot(a)*lb
		omega += 2 * math.Atan2(num, den)
	}
	return omega / (4 * math.Pi)
}

func assertWinding(t *testing.T, label string, m *cad.Mesh, p cad.Vec3, wantInside bool) {
	t.Helper()
	w := meshWindingNumber(m, p)
	want := 0.0
	if wantInside {
		want = 1.0
	}
	if math.IsNaN(w) || math.Abs(w-want) > 0.08 {
		t.Errorf("%s at (%.3f, %.3f, %.3f): winding=%.4f, want %.1f (inside=%v)", label, p.X, p.Y, p.Z, w, want, wantInside)
	}
}

type pathSample struct {
	name string
	p2   cad.Vec2
	t2   cad.Vec2 // unit tangent in sketch plane
}

type pipeRobustCase struct {
	name           string
	plane          cad.Plane
	entities       []*cad.Entity
	radius         float64
	thickness      float64
	pathLen        float64
	closed         bool
	wantPlanes     uint32
	wantShells     uint32
	checkCylinders bool
	wantCylinders  uint32
	startCap       *pathSample // nil for closed
	endCap         *pathSample // nil for closed
	interiorPoints []pathSample
}

func assertBoundsAndCOM(t *testing.T, label string, goMesh, occtMesh *cad.Mesh, outerR float64) {
	t.Helper()
	gMin, gMax := goMesh.Bounds()
	oMin, oMax := occtMesh.Bounds()
	tol := math.Max(0.25, 0.04*outerR)
	if d := gMin.Sub(oMin).Len(); d > tol {
		t.Errorf("%s Bounds.Min mismatch: go=%v occt=%v (dist=%.4f > tol=%.4f)", label, gMin, oMin, d, tol)
	}
	if d := gMax.Sub(oMax).Len(); d > tol {
		t.Errorf("%s Bounds.Max mismatch: go=%v occt=%v (dist=%.4f > tol=%.4f)", label, gMax, oMax, d, tol)
	}
	gCOM, oCOM := goMesh.CenterOfMass(), occtMesh.CenterOfMass()
	if d := gCOM.Sub(oCOM).Len(); d > tol {
		t.Errorf("%s CenterOfMass mismatch: go=%v occt=%v (dist=%.4f > tol=%.4f)", label, gCOM, oCOM, d, tol)
	}
}

func assertCapSampling(t *testing.T, label string, m *cad.Mesh, pl cad.Plane, capSample pathSample, outerR, innerR float64, isStart, checkPlanarFace bool) {
	t.Helper()
	origin := pl.ToWorld(capSample.p2)
	t3 := pl.XDir.Scale(capSample.t2.X).Add(pl.YDir.Scale(capSample.t2.Y)).Unit()
	nOut := t3
	if isStart {
		nOut = t3.Scale(-1)
	}
	u := pl.Normal()
	v := nOut.Cross(u).Unit()
	eps := math.Min(0.25, 0.1*outerR)
	rMid := 0.5 * (outerR + innerR)

	// Just outside the cap: centerline and wall ring must all be outside solid.
	assertWinding(t, label+".outside.center", m, origin.Add(nOut.Scale(eps)), false)
	for i, dir := range []cad.Vec3{u, v, u.Scale(-1), v.Scale(-1)} {
		pt := origin.Add(nOut.Scale(eps)).Add(dir.Scale(rMid))
		assertWinding(t, label+".outside.ring"+string(rune('0'+i)), m, pt, false)
	}

	// Just inside the cap: wall ring must be inside; centerline is outside if hollow else inside.
	innerBase := origin.Sub(nOut.Scale(eps))
	assertWinding(t, label+".inside.center", m, innerBase, innerR == 0)
	if innerR > 0 {
		assertWinding(t, label+".inside.bore", m, innerBase.Add(u.Scale(0.45*innerR)), false)
	}
	for i, dir := range []cad.Vec3{u, v, u.Scale(-1), v.Scale(-1)} {
		pt := innerBase.Add(dir.Scale(rMid))
		assertWinding(t, label+".inside.wall"+string(rune('0'+i)), m, pt, true)
	}
	assertWinding(t, label+".inside.outerAir", m, innerBase.Add(u.Scale(outerR+0.5)), false)

	if checkPlanarFace {
		found := false
		for _, sf := range m.Faces {
			if !sf.Planar || sf.Kind != cad.SurfacePlane {
				continue
			}
			if math.Abs(sf.Normal.Dot(nOut)) > 1-1e-3 && math.Abs(sf.Origin.Sub(origin).Dot(nOut)) < 1e-2 {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: missing planar cap face at origin=%v normal=%v", label, origin, nOut)
		}
	}
}

func assertInteriorCavityAndWall(t *testing.T, label string, m *cad.Mesh, pl cad.Plane, samples []pathSample, outerR, innerR float64) {
	t.Helper()
	up := pl.Normal()
	rMid := 0.5 * (outerR + innerR)
	for _, s := range samples {
		center := pl.ToWorld(s.p2)
		left2 := s.t2.Perp()
		left := pl.XDir.Scale(left2.X).Add(pl.YDir.Scale(left2.Y)).Unit()
		prefix := label + "." + s.name
		if innerR > 0 {
			assertWinding(t, prefix+".cavityCenter", m, center, false)
			assertWinding(t, prefix+".cavityInner", m, center.Add(up.Scale(0.45*innerR)), false)
			for i, dir := range []cad.Vec3{left, up, left.Scale(-1), up.Scale(-1)} {
				assertWinding(t, prefix+".wall"+string(rune('0'+i)), m, center.Add(dir.Scale(rMid)), true)
			}
		} else {
			assertWinding(t, prefix+".solidCenter", m, center, true)
		}
		assertWinding(t, prefix+".outsideAir", m, center.Add(left.Scale(outerR+0.5)), false)
		assertWinding(t, prefix+".outsideUp", m, center.Add(up.Scale(outerR+0.5)), false)
	}
}

func verifyPipeRobustCase(t *testing.T, tc pipeRobustCase) {
	t.Helper()
	d := cad.NewDocument()
	sk := addPathSketch(d, tc.name+"_Path", tc.plane, tc.entities...)
	feat := &cad.Feature{
		ID:           d.NewID("f"),
		Name:         tc.name + "_Pipe",
		Kind:         cad.FeatPipe,
		PathSketchID: sk.ID,
		Op:           "boss",
		Radius:       tc.radius,
		Thickness:    tc.thickness,
		BendRadius:   0,
		Merge:        true,
	}
	d.Features = []*cad.Feature{feat}

	innerR := 0.0
	if tc.thickness > 0 {
		innerR = tc.radius - tc.thickness
	}
	wantVol, wantArea := pipeAnalytic(tc.radius, tc.thickness, tc.pathLen, tc.closed)
	want := multibodyExpect{solids: 1, volume: wantVol, area: wantArea, tol: 8e-3}

	build := verifyGoBuild(t, d, want)
	goMesh := build.Bodies[0]
	if diag := goMesh.Diagnose(); diag.OpenEdges != 0 || diag.Inverted {
		t.Fatalf("go mesh bad diagnostics: %+v", diag)
	}
	assertRelNear(t, "go.Area", goMesh.Area(), wantArea, 1e-2)
	if info := build.Pipe(feat.ID); info == nil {
		t.Fatalf("missing PipeInfo for feature %s", feat.ID)
	} else {
		assertRelNear(t, "pipeInfo.Length", info.Length, tc.pathLen, 1e-6)
		assertRelNear(t, "pipeInfo.Volume", info.Volume, wantVol, 1e-6)
		assertRelNear(t, "pipeInfo.Area", info.Area, wantArea, 1e-6)
		if info.Closed != tc.closed {
			t.Errorf("pipeInfo.Closed=%v, want %v", info.Closed, tc.closed)
		}
	}

	// Verify Go mesh cavity, wall, and end caps independently.
	assertInteriorCavityAndWall(t, "go", goMesh, tc.plane, tc.interiorPoints, tc.radius, innerR)
	if tc.startCap != nil {
		assertCapSampling(t, "go.startCap", goMesh, tc.plane, *tc.startCap, tc.radius, innerR, true, true)
	}
	if tc.endCap != nil {
		assertCapSampling(t, "go.endCap", goMesh, tc.plane, *tc.endCap, tc.radius, innerR, false, true)
	}

	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			requireOCCT(t)
			plan, err := d.ExactHistory(build)
			if err != nil {
				t.Fatalf("ExactHistory(%s): %v", format, err)
			}
			var buf bytes.Buffer
			rep, err := Evaluate(plan, format, &buf)
			if err != nil || buf.Len() == 0 || rep.Readback == nil {
				t.Fatalf("Evaluate(%s) failed: err=%v len=%d readback=%v", format, err, buf.Len(), rep.Readback)
			}
			assertMultibodyMetrics(t, format+".model", rep.Model, want)
			assertMultibodyMetrics(t, format+".readback", *rep.Readback, want)

			if tc.wantPlanes != 0 || tc.closed {
				if rep.Model.Planes != tc.wantPlanes {
					t.Errorf("%s.model.Planes: got %d, want %d", format, rep.Model.Planes, tc.wantPlanes)
				}
				if rep.Readback.Planes != tc.wantPlanes {
					t.Errorf("%s.readback.Planes: got %d, want %d", format, rep.Readback.Planes, tc.wantPlanes)
				}
			}
			if tc.wantShells > 0 {
				if rep.Model.Shells != tc.wantShells {
					t.Errorf("%s.model.Shells: got %d, want %d", format, rep.Model.Shells, tc.wantShells)
				}
				if rep.Readback.Shells != tc.wantShells {
					t.Errorf("%s.readback.Shells: got %d, want %d", format, rep.Readback.Shells, tc.wantShells)
				}
			}
			if tc.checkCylinders {
				if rep.Model.Cylinders != tc.wantCylinders {
					t.Errorf("%s.model.Cylinders: got %d, want %d", format, rep.Model.Cylinders, tc.wantCylinders)
				}
				if rep.Readback.Cylinders != tc.wantCylinders {
					t.Errorf("%s.readback.Cylinders: got %d, want %d", format, rep.Readback.Cylinders, tc.wantCylinders)
				}
			}

			path := filepath.Join(t.TempDir(), tc.name+"."+format)
			if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
				t.Fatalf("write %s: %v", format, err)
			}
			imp, err := Import(path, format)
			if err != nil {
				t.Fatalf("Import(%s) failed: %v", format, err)
			}
			re := cad.NewDocument()
			re.Imported = imp
			rb := re.Rebuild()
			if rb.Error != "" || len(rb.Warnings) > 0 {
				t.Fatalf("Reimport Rebuild(%s) failed: err=%q warnings=%v", format, rb.Error, rb.Warnings)
			}
			if len(rb.Bodies) != 1 || rb.ImportedMetrics == nil {
				t.Fatalf("Reimport(%s): bodies=%d metrics=%v", format, len(rb.Bodies), rb.ImportedMetrics)
			}
			assertMultibodyMetrics(t, format+".imported", *rb.ImportedMetrics, want)
			if tc.wantShells > 0 && rb.ImportedMetrics.Shells != tc.wantShells {
				t.Errorf("%s.imported.Shells: got %d, want %d", format, rb.ImportedMetrics.Shells, tc.wantShells)
			}

			occtMesh := rb.Bodies[0]
			if diag := occtMesh.Diagnose(); diag.OpenEdges != 0 || diag.Inverted || occtMesh.SignedVolume() <= 0 {
				t.Errorf("%s.occtMesh bad diagnostics: %+v signedVol=%g", format, diag, occtMesh.SignedVolume())
			}
			assertRelNear(t, format+".occtMesh.Volume", occtMesh.Volume(), wantVol, 2e-2)
			assertRelNear(t, format+".occtMesh.Area", occtMesh.Area(), wantArea, 2e-2)
			assertBoundsAndCOM(t, format, goMesh, occtMesh, tc.radius)
			assertInteriorCavityAndWall(t, format+".occt", occtMesh, tc.plane, tc.interiorPoints, tc.radius, innerR)
			if tc.startCap != nil {
				assertCapSampling(t, format+".occt.startCap", occtMesh, tc.plane, *tc.startCap, tc.radius, innerR, true, true)
			}
			if tc.endCap != nil {
				assertCapSampling(t, format+".occt.endCap", occtMesh, tc.plane, *tc.endCap, tc.radius, innerR, false, true)
			}
		})
	}
}

func TestPipeRobustnessExactConsistency(t *testing.T) {
	cases := []pipeRobustCase{
		// 1. Arbitrary tilted plane, 270 deg CCW arc starting at 37 deg, open thin-wall tube.
		func() pipeRobustCase {
			pl := tiltedPlane(cad.V3(12, -18, 25), cad.V3(2, -3, 6), 31)
			c := cad.V2(5, -4)
			const arcR, pipeR, wall = 18.0, 5.0, 0.4
			const startDeg, sweepDeg = 37.0, 270.0
			p0 := polar2(c, arcR, startDeg)
			p1 := polar2(c, arcR, startDeg+sweepDeg)
			return pipeRobustCase{
				name:       "TiltedArc270CCW_ThinWallOpen",
				plane:      pl,
				entities:   []*cad.Entity{{Kind: cad.EntityArc, Pts: []cad.Vec2{c, p0, p1}}},
				radius:     pipeR,
				thickness:  wall,
				pathLen:    arcR * (sweepDeg * math.Pi / 180),
				closed:     false,
				wantPlanes: 2,
				wantShells: 1,
				startCap:   &pathSample{name: "start", p2: p0, t2: unitDir2(startDeg + 90)},
				endCap:     &pathSample{name: "end", p2: p1, t2: unitDir2(startDeg + sweepDeg + 90)},
				interiorPoints: []pathSample{
					{name: "arc90", p2: polar2(c, arcR, startDeg+90), t2: unitDir2(startDeg + 180)},
					{name: "arc180", p2: polar2(c, arcR, startDeg+180), t2: unitDir2(startDeg + 270)},
					{name: "arc225", p2: polar2(c, arcR, startDeg+225), t2: unitDir2(startDeg + 315)},
				},
			}
		}(),

		// 2. Arbitrary tilted plane, 270 deg CW arc -> tangent inflection into 210 deg CCW arc -> tangent line,
		// with shuffled/reversed entity order in sketch.
		func() pipeRobustCase {
			pl := tiltedPlane(cad.V3(-9, 14, -11), cad.V3(-3, 5, 4), -47)
			const r1, r2, lineLen, pipeR = 16.0, 14.0, 22.0, 3.5
			c1 := cad.V2(-3, 6)
			const a0Deg = 143.0
			// Arc1: 270 deg CW from a0Deg to a0Deg - 270.
			p0 := polar2(c1, r1, a0Deg)
			a1Deg := a0Deg - 270.0
			p1 := polar2(c1, r1, a1Deg)
			// At p1, radial from c1 is unitDir2(a1Deg); CW tangent is unitDir2(a1Deg - 90).
			// Inflection into CCW arc2 of radius r2: c2 lies along +radial from p1!
			c2 := p1.Add(unitDir2(a1Deg).Scale(r2))
			// Start angle of arc2 around c2 is a1Deg + 180; CCW sweep 210 deg.
			b0Deg := a1Deg + 180.0
			b1Deg := b0Deg + 210.0
			p2 := polar2(c2, r2, b1Deg)
			// End tangent of CCW arc2 at b1Deg is unitDir2(b1Deg + 90).
			tEnd := unitDir2(b1Deg + 90)
			p3 := p2.Add(tEnd.Scale(lineLen))
			return pipeRobustCase{
				name:  "TiltedArc270CW_Inflection210CCW_Shuffled",
				plane: pl,
				// Intentionally reverse line endpoints and shuffle entity order.
				entities: []*cad.Entity{
					{Kind: cad.EntityLine, Pts: []cad.Vec2{p3, p2}},
					{Kind: cad.EntityArc, Pts: []cad.Vec2{c1, p0, p1}, CW: true},
					{Kind: cad.EntityArc, Pts: []cad.Vec2{c2, p1, p2}, CW: false},
				},
				radius:     pipeR,
				thickness:  0,
				pathLen:    r1*(270.0*math.Pi/180) + r2*(210.0*math.Pi/180) + lineLen,
				closed:     false,
				wantPlanes: 2,
				wantShells: 1,
				startCap:   &pathSample{name: "start", p2: p0, t2: unitDir2(a0Deg - 90)},
				endCap:     &pathSample{name: "end", p2: p3, t2: tEnd},
				interiorPoints: []pathSample{
					{name: "cwMid", p2: polar2(c1, r1, a0Deg-135), t2: unitDir2(a0Deg - 225)},
					{name: "inflection", p2: p1, t2: unitDir2(a1Deg - 90)},
					{name: "ccwMid", p2: polar2(c2, r2, b0Deg+105), t2: unitDir2(b0Deg + 195)},
					{name: "lineMid", p2: p2.Add(tEnd.Scale(0.5 * lineLen)), t2: tEnd},
				},
			}
		}(),

		// 3. Arbitrary tilted plane, off-origin closed hollow torus (internal void cavity).
		func() pipeRobustCase {
			pl := tiltedPlane(cad.V3(7, 11, -15), cad.V3(4, 1, -5), 62)
			c := cad.V2(-6, 9)
			const majorR, pipeR, wall = 22.0, 5.5, 1.2
			return pipeRobustCase{
				name:       "TiltedHollowTorus_OffOrigin",
				plane:      pl,
				entities:   []*cad.Entity{{Kind: cad.EntityCircle, Pts: []cad.Vec2{c}, Radius: majorR}},
				radius:     pipeR,
				thickness:  wall,
				pathLen:    2 * math.Pi * majorR,
				closed:     true,
				wantPlanes: 0,
				wantShells: 2,
				interiorPoints: []pathSample{
					{name: "deg20", p2: polar2(c, majorR, 20), t2: unitDir2(110)},
					{name: "deg155", p2: polar2(c, majorR, 155), t2: unitDir2(245)},
					{name: "deg290", p2: polar2(c, majorR, 290), t2: unitDir2(20)},
				},
			}
		}(),

		// 4. Arbitrary tilted plane, closed non-convex G1 kidney loop with 180 deg caps
		// and CCW/CW curvature sign reversal, hollow (internal void cavity).
		func() pipeRobustCase {
			pl := tiltedPlane(cad.V3(-15, -8, 19), cad.V3(-2, -5, 3), 19)
			const rOut, rIn, pipeR, wall = 40.0, 16.0, 3.0, 0.8
			const rCap = 0.5 * (rOut - rIn) // 12
			const rMid = 0.5 * (rOut + rIn) // 28
			const rot = 29.0
			origin := cad.V2(4, -7)
			aBot, aTop := rot-60.0, rot+60.0
			pOutBot := polar2(origin, rOut, aBot)
			pOutTop := polar2(origin, rOut, aTop)
			pInTop := polar2(origin, rIn, aTop)
			pInBot := polar2(origin, rIn, aBot)
			cTop := polar2(origin, rMid, aTop)
			cBot := polar2(origin, rMid, aBot)
			return pipeRobustCase{
				name:  "TiltedClosedKidneyLoop_Hollow",
				plane: pl,
				entities: []*cad.Entity{
					// Outer 120 deg CCW arc
					{Kind: cad.EntityArc, Pts: []cad.Vec2{origin, pOutBot, pOutTop}, CW: false},
					// Top 180 deg CCW cap
					{Kind: cad.EntityArc, Pts: []cad.Vec2{cTop, pOutTop, pInTop}, CW: false},
					// Inner 120 deg CW concave arc (curvature sign reversal)
					{Kind: cad.EntityArc, Pts: []cad.Vec2{origin, pInTop, pInBot}, CW: true},
					// Bottom 180 deg CCW cap
					{Kind: cad.EntityArc, Pts: []cad.Vec2{cBot, pInBot, pOutBot}, CW: false},
				},
				radius:     pipeR,
				thickness:  wall,
				pathLen:    (120.0*math.Pi/180)*(rOut+rIn) + 2*math.Pi*rCap,
				closed:     true,
				wantPlanes: 0,
				wantShells: 2,
				interiorPoints: []pathSample{
					{name: "outerMid", p2: polar2(origin, rOut, rot), t2: unitDir2(rot + 90)},
					{name: "innerConcaveMid", p2: polar2(origin, rIn, rot), t2: unitDir2(rot - 90)},
					{name: "topCapApex", p2: polar2(cTop, rCap, aTop+90), t2: unitDir2(aTop + 180)},
					{name: "botCapApex", p2: polar2(cBot, rCap, aBot-90), t2: unitDir2(aBot)},
				},
			}
		}(),

		// 5. Arbitrary tilted plane, exact 180 deg CW U-turn arc + tangent lines, solid, reversed input order.
		func() pipeRobustCase {
			pl := tiltedPlane(cad.V3(5, 22, 8), cad.V3(1, -4, -3), -73)
			const rArc, l1, l2, pipeR = 12.0, 25.0, 18.0, 3.2
			const dirDeg = 63.0
			d0 := unitDir2(dirDeg)
			// CW 180 deg turn: center is to the right of d0.
			right := d0.Perp().Scale(-1)
			p0 := cad.V2(-8, 3)
			p1 := p0.Add(d0.Scale(l1))
			c := p1.Add(right.Scale(rArc))
			p2 := c.Add(right.Scale(rArc))
			p3 := p2.Sub(d0.Scale(l2))
			return pipeRobustCase{
				name:  "TiltedArc180CW_UTurnSolid_Reversed",
				plane: pl,
				entities: []*cad.Entity{
					{Kind: cad.EntityLine, Pts: []cad.Vec2{p3, p2}},
					{Kind: cad.EntityArc, Pts: []cad.Vec2{c, p2, p1}, CW: false}, // reversed CCW == CW from p1->p2
					{Kind: cad.EntityLine, Pts: []cad.Vec2{p1, p0}},
				},
				radius:         pipeR,
				thickness:      0,
				pathLen:        l1 + math.Pi*rArc + l2,
				closed:         false,
				wantPlanes:     2,
				wantShells:     1,
				checkCylinders: true,
				wantCylinders:  2,
				startCap:       &pathSample{name: "start", p2: p0, t2: d0},
				endCap:         &pathSample{name: "end", p2: p3, t2: d0.Scale(-1)},
				interiorPoints: []pathSample{
					{name: "leg1", p2: p0.Add(d0.Scale(0.5 * l1)), t2: d0},
					{name: "uApex", p2: c.Add(d0.Scale(rArc)), t2: right},
					{name: "leg2", p2: p2.Sub(d0.Scale(0.5 * l2)), t2: d0.Scale(-1)},
				},
			}
		}(),

		// 6. Flipped -Z plane normal, near-full 345 deg CW arc (tests >270 deg & -Z normal singularity),
		// thin wall (5% of radius), large origin offset.
		func() pipeRobustCase {
			pl := cad.Plane{
				Origin: cad.V3(100, -80, 50),
				XDir:   cad.V3(1, 0, 0),
				YDir:   cad.V3(0, -1, 0), // Normal = (0, 0, -1)
			}
			c := cad.V2(-10, 15)
			const arcR, pipeR, wall = 25.0, 2.0, 0.1
			const startDeg, sweepDeg = 12.0, -345.0
			p0 := polar2(c, arcR, startDeg)
			p1 := polar2(c, arcR, startDeg+sweepDeg)
			return pipeRobustCase{
				name:           "FlippedNegZPlane_Arc345CW_ThinWallOpen",
				plane:          pl,
				entities:       []*cad.Entity{{Kind: cad.EntityArc, Pts: []cad.Vec2{c, p0, p1}, CW: true}},
				radius:         pipeR,
				thickness:      wall,
				pathLen:        arcR * (math.Abs(sweepDeg) * math.Pi / 180),
				closed:         false,
				wantPlanes:     2,
				wantShells:     1,
				checkCylinders: true,
				wantCylinders:  0,
				startCap:       &pathSample{name: "start", p2: p0, t2: unitDir2(startDeg - 90)},
				endCap:         &pathSample{name: "end", p2: p1, t2: unitDir2(startDeg + sweepDeg - 90)},
				interiorPoints: []pathSample{
					{name: "cw90", p2: polar2(c, arcR, startDeg-90), t2: unitDir2(startDeg - 180)},
					{name: "cw180", p2: polar2(c, arcR, startDeg-180), t2: unitDir2(startDeg - 270)},
					{name: "cw270", p2: polar2(c, arcR, startDeg-270), t2: unitDir2(startDeg - 360)},
				},
			}
		}(),

		// 7. Vertical PlaneXZ starting along -Z axis with tight bend (arcR/pipeR = 1.12) and thin hollow wall.
		func() pipeRobustCase {
			pl := cad.PlaneXZ() // XDir=(1,0,0), YDir=(0,0,-1), Normal=(0,1,0)
			const l1, l2, arcR, pipeR, wall = 20.0, 24.0, 5.6, 5.0, 0.25
			p0 := cad.V2(0, 0)
			p1 := cad.V2(0, l1) // along +YDir = -Z in world
			c := cad.V2(-arcR, l1)
			p2 := cad.V2(-2*arcR, l1)
			p3 := cad.V2(-2*arcR, l1-l2)
			return pipeRobustCase{
				name:  "PlaneXZ_NegZStart_TightBendThinHollow",
				plane: pl,
				entities: []*cad.Entity{
					{Kind: cad.EntityLine, Pts: []cad.Vec2{p0, p1}},
					{Kind: cad.EntityArc, Pts: []cad.Vec2{c, p1, p2}, CW: false},
					{Kind: cad.EntityLine, Pts: []cad.Vec2{p2, p3}},
				},
				radius:         pipeR,
				thickness:      wall,
				pathLen:        l1 + math.Pi*arcR + l2,
				closed:         false,
				wantPlanes:     2,
				wantShells:     1,
				checkCylinders: true,
				wantCylinders:  4,
				startCap:       &pathSample{name: "start", p2: p0, t2: cad.V2(0, 1)},
				endCap:         &pathSample{name: "end", p2: p3, t2: cad.V2(0, -1)},
				interiorPoints: []pathSample{
					{name: "leg1", p2: cad.V2(0, 0.5*l1), t2: cad.V2(0, 1)},
					{name: "tightApex", p2: cad.V2(-arcR, l1+arcR), t2: cad.V2(-1, 0)},
					{name: "leg2", p2: cad.V2(-2*arcR, l1-0.5*l2), t2: cad.V2(0, -1)},
				},
			}
		}(),

		// 8. Arbitrary tilted plane, CW-ordered closed hollow loop (tests CW->CCW loop normalization + cavity).
		func() pipeRobustCase {
			pl := tiltedPlane(cad.V3(-20, 30, -10), cad.V3(5, -2, -3), 118)
			const straight, arcR, pipeR, wall = 26.0, 11.0, 4.0, 0.5
			p0 := cad.V2(-13, 11)
			p1 := cad.V2(13, 11)
			cRight := cad.V2(13, 0)
			p2 := cad.V2(13, -11)
			p3 := cad.V2(-13, -11)
			cLeft := cad.V2(-13, 0)
			return pipeRobustCase{
				name:  "TiltedClosedCWInput_HollowStadium",
				plane: pl,
				// Supplied in clockwise order so makeSurfaceSection reverses it to CCW.
				entities: []*cad.Entity{
					{Kind: cad.EntityLine, Pts: []cad.Vec2{p0, p1}},
					{Kind: cad.EntityArc, Pts: []cad.Vec2{cRight, p1, p2}, CW: true},
					{Kind: cad.EntityLine, Pts: []cad.Vec2{p2, p3}},
					{Kind: cad.EntityArc, Pts: []cad.Vec2{cLeft, p3, p0}, CW: true},
				},
				radius:         pipeR,
				thickness:      wall,
				pathLen:        2*straight + 2*math.Pi*arcR,
				closed:         true,
				wantPlanes:     0,
				wantShells:     2,
				checkCylinders: true,
				wantCylinders:  4,
				interiorPoints: []pathSample{
					{name: "topLine", p2: cad.V2(0, 11), t2: cad.V2(1, 0)},
					{name: "rightArc", p2: cad.V2(13+arcR, 0), t2: cad.V2(0, -1)},
					{name: "botLine", p2: cad.V2(0, -11), t2: cad.V2(-1, 0)},
					{name: "leftArc", p2: cad.V2(-13-arcR, 0), t2: cad.V2(0, 1)},
				},
			}
		}(),
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verifyPipeRobustCase(t, tc)
		})
	}
}

func TestPipeRobustnessRebuildSaveLoadExchange(t *testing.T) {
	pl := tiltedPlane(cad.V3(-11, 7, 13), cad.V3(3, 2, -4), 41)
	const r1, lMid, r2, pipeR, wall = 15.0, 20.0, 13.0, 4.5, 0.6
	const a0Deg = -115.0
	c1 := cad.V2(2, -5)
	// 225 deg CCW arc
	p0 := polar2(c1, r1, a0Deg)
	a1Deg := a0Deg + 225.0
	p1 := polar2(c1, r1, a1Deg)
	tMid := unitDir2(a1Deg + 90)
	p2 := p1.Add(tMid.Scale(lMid))
	// Tangent 135 deg CW arc (center to the right of tMid)
	right := tMid.Perp().Scale(-1)
	c2 := p2.Add(right.Scale(r2))
	b0Deg := p2.Sub(c2).Angle() * 180 / math.Pi
	b1Deg := b0Deg - 135.0
	p3 := polar2(c2, r2, b1Deg)
	tEnd := unitDir2(b1Deg - 90)

	d := cad.NewDocument()
	sk := addPathSketch(d, "SaveLoadPath", pl,
		&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{c1, p0, p1}, CW: false},
		&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{p1, p2}},
		&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{c2, p2, p3}, CW: true},
	)
	feat := &cad.Feature{
		ID:           d.NewID("f"),
		Name:         "SaveLoadPipe",
		Kind:         cad.FeatPipe,
		PathSketchID: sk.ID,
		Op:           "boss",
		Radius:       pipeR,
		Thickness:    wall,
		BendRadius:   0,
		Merge:        true,
	}
	d.Features = []*cad.Feature{feat}

	pathLen := r1*(225.0*math.Pi/180) + lMid + r2*(135.0*math.Pi/180)
	wantVol, wantArea := pipeAnalytic(pipeR, wall, pathLen, false)
	want := multibodyExpect{solids: 1, volume: wantVol, area: wantArea, tol: 8e-3}

	// 1. Initial rebuild before save.
	build1 := verifyGoBuild(t, d, want)
	info1 := build1.Pipe(feat.ID)
	if info1 == nil {
		t.Fatalf("missing initial PipeInfo")
	}

	// 2. Marshal (.osd JSON) and UnmarshalDocument, then rebuild again.
	raw, err := d.Marshal()
	if err != nil {
		t.Fatalf("Document.Marshal failed: %v", err)
	}
	loaded, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("UnmarshalDocument failed: %v", err)
	}
	// Pipe-only parts must stay readable by the first release with pipe support.
	if loaded.Version != 16 {
		t.Errorf("loaded pipe document version=%d, want 16", loaded.Version)
	}

	build2 := verifyGoBuild(t, loaded, want)
	info2 := build2.Pipe(feat.ID)
	if info2 == nil {
		t.Fatalf("missing reloaded PipeInfo")
	}
	if *info1 != *info2 {
		t.Errorf("PipeInfo changed across save/load: before=%+v after=%+v", *info1, *info2)
	}
	assertBoundsAndCOM(t, "saveLoad.go", build1.Bodies[0], build2.Bodies[0], pipeR)

	// 3. Exact OCCT export/readback/reimport from the reloaded document.
	innerR := pipeR - wall
	samples := []pathSample{
		{name: "arc1Mid", p2: polar2(c1, r1, a0Deg+112.5), t2: unitDir2(a0Deg + 202.5)},
		{name: "lineMid", p2: p1.Add(tMid.Scale(0.5 * lMid)), t2: tMid},
		{name: "arc2Mid", p2: polar2(c2, r2, b0Deg-67.5), t2: unitDir2(b0Deg - 157.5)},
	}
	startCap := pathSample{name: "start", p2: p0, t2: unitDir2(a0Deg + 90)}
	endCap := pathSample{name: "end", p2: p3, t2: tEnd}

	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			requireOCCT(t)
			imp := roundTripAndReimport(t, loaded, build2, format, want)
			re := cad.NewDocument()
			re.Imported = imp
			rb := re.Rebuild()
			if rb.Error != "" || len(rb.Warnings) > 0 || len(rb.Bodies) != 1 {
				t.Fatalf("reloaded %s reimport failed: err=%q warnings=%v bodies=%d", format, rb.Error, rb.Warnings, len(rb.Bodies))
			}
			occtMesh := rb.Bodies[0]
			assertBoundsAndCOM(t, "reloaded."+format, build2.Bodies[0], occtMesh, pipeR)
			assertInteriorCavityAndWall(t, "reloaded."+format, occtMesh, pl, samples, pipeR, innerR)
			assertCapSampling(t, "reloaded."+format+".startCap", occtMesh, pl, startCap, pipeR, innerR, true, true)
			assertCapSampling(t, "reloaded."+format+".endCap", occtMesh, pl, endCap, pipeR, innerR, false, true)
		})
	}
}
