package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func assertExactMassNear(t *testing.T, label string, got *cad.ExactMass, want cad.ExactMass, relTol float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: MassProperties is nil", label)
	}
	check := func(name string, g, w, scale float64) {
		t.Helper()
		if math.IsNaN(g) || math.IsInf(g, 0) || math.Abs(g-w) > relTol*scale {
			t.Errorf("%s.%s: got %.12g, want %.12g (diff=%.3e)", label, name, g, w, g-w)
		}
	}
	check("Mass", got.Mass, want.Mass, math.Max(1e-9, math.Abs(want.Mass)))
	check("Density", got.Density, want.Density, math.Max(1.0, math.Abs(want.Density)))

	comScale := math.Max(1.0, want.CenterOfMass.Len())
	check("COM.X", got.CenterOfMass.X, want.CenterOfMass.X, comScale)
	check("COM.Y", got.CenterOfMass.Y, want.CenterOfMass.Y, comScale)
	check("COM.Z", got.CenterOfMass.Z, want.CenterOfMass.Z, comScale)

	checkTensor := func(pfx string, g, w cad.InertiaTensor) {
		s := math.Max(1e-9, math.Abs(w.Ixx)+math.Abs(w.Iyy)+math.Abs(w.Izz))
		names := [6]string{"Ixx", "Iyy", "Izz", "Ixy", "Ixz", "Iyz"}
		gv := [6]float64{g.Ixx, g.Iyy, g.Izz, g.Ixy, g.Ixz, g.Iyz}
		wv := [6]float64{w.Ixx, w.Iyy, w.Izz, w.Ixy, w.Ixz, w.Iyz}
		for i, n := range names {
			check(pfx+"."+n, gv[i], wv[i], s)
		}
	}
	checkTensor("InertiaCOM", got.InertiaCOM, want.InertiaCOM)
	checkTensor("InertiaOrig", got.InertiaOrig, want.InertiaOrig)
}

func TestAnalyticExactMass(t *testing.T) {
	requireOCCT(t)

	t.Run("RigidGuideMultiMaterial", func(t *testing.T) {
		_, plan, _ := loadRigidGuideCase(t)
		// Assign distinct densities to the 3 part definitions (plate, pin, bushing).
		const rhoPlate, rhoPin, rhoBush = 2700.0, 7850.0, 8500.0
		plan.Styles[0].Density, plan.Styles[1].Density, plan.Styles[2].Density = rhoPlate, rhoPin, rhoBush

		rep, err := EvaluateAssembly(plan, "", nil)
		if err != nil {
			t.Fatalf("EvaluateAssembly failed: %v", err)
		}

		// Independent analytical values from testdata/r5/rigid-guide.osa:
		// Plate: 80x60x12 with Ø20 through-hole (z∈[0,12]); Pin: Ø20x60 (z∈[0,60]);
		// Bushing: Ø36/Ø20x15 at z∈[12,27]; 2 identical stations at x=0 and x=105.
		const a, b, hp, r0, r1, h1, rOut, rIn, h2, zBush0, dx, k = 80.0, 60.0, 12.0, 10.0, 10.0, 60.0, 18.0, 10.0, 15.0, 12.0, 52.5, 1e-9
		vBox, vHole := a*b*hp, math.Pi*r0*r0*hp
		v0, v1, v2 := vBox-vHole, math.Pi*r1*r1*h1, math.Pi*(rOut*rOut-rIn*rIn)*h2
		m0, m1, m2 := v0*rhoPlate*k, v1*rhoPin*k, v2*rhoBush*k
		z0, z1, z2 := hp/2, h1/2, zBush0+h2/2
		stMass := m0 + m1 + m2
		totMass, eqDens, xc, zc := 2*stMass, stMass/((v0+v1+v2)*k), dx, (m0*z0+m1*z1+m2*z2)/stMass

		ixx0 := (vBox*(b*b+hp*hp)/12 - vHole*(r0*r0/4+hp*hp/12)) * rhoPlate * k
		iyy0 := (vBox*(a*a+hp*hp)/12 - vHole*(r0*r0/4+hp*hp/12)) * rhoPlate * k
		izz0 := (vBox*(a*a+b*b)/12 - vHole*(r0*r0/2)) * rhoPlate * k
		ixx1, izz1 := m1*(r1*r1/4+h1*h1/12), m1*(r1*r1/2)
		ixx2, izz2 := m2*((rOut*rOut+rIn*rIn)/4+h2*h2/12), m2*((rOut*rOut+rIn*rIn)/2)

		dz0, dz1, dz2 := z0-zc, z1-zc, z2-zc
		iCOM := cad.InertiaTensor{
			Ixx: 2 * (ixx0 + m0*dz0*dz0 + ixx1 + m1*dz1*dz1 + ixx2 + m2*dz2*dz2),
			Iyy: 2 * (iyy0 + m0*(dx*dx+dz0*dz0) + ixx1 + m1*(dx*dx+dz1*dz1) + ixx2 + m2*(dx*dx+dz2*dz2)),
			Izz: 2 * (izz0 + m0*dx*dx + izz1 + m1*dx*dx + izz2 + m2*dx*dx),
		}
		iOrig := cad.InertiaTensor{
			Ixx: iCOM.Ixx + totMass*zc*zc,
			Iyy: iCOM.Iyy + totMass*(xc*xc+zc*zc),
			Izz: iCOM.Izz + totMass*xc*xc,
			Ixz: -totMass * xc * zc,
		}
		assertExactMassNear(t, "rigid-guide", rep.MassProperties, cad.ExactMass{
			Mass: totMass, Density: eqDens, CenterOfMass: cad.V3(xc, 0, zc),
			InertiaCOM: iCOM, InertiaOrig: iOrig,
		}, 1e-6)
	})

	t.Run("NonAxialNestedMeshCrossCheck", func(t *testing.T) {
		build, plan, _ := buildNonAxialNestedCase(t)
		rep, err := EvaluateAssembly(plan, "", nil)
		if err != nil {
			t.Fatalf("EvaluateAssembly failed: %v", err)
		}
		mesh := cad.ComputeAssemblyMassProperties(nil, build)
		// Planar-only tilted boxes: polyhedral mesh integration is exact and verifies off-diagonal signs.
		ic := mesh.InertiaCOM
		if math.Abs(ic.Ixy) < 1e-6 || math.Abs(ic.Ixz) < 1e-6 || math.Abs(ic.Iyz) < 1e-6 {
			t.Fatalf("expected non-zero products of inertia, got %+v", ic)
		}
		assertExactMassNear(t, "non-axial-nested", rep.MassProperties, cad.ExactMass{
			Mass: mesh.Mass, Density: mesh.Density, CenterOfMass: mesh.CenterOfMass,
			InertiaCOM: mesh.InertiaCOM, InertiaOrig: mesh.InertiaOrig,
		}, 1e-6)
	})

	t.Run("HollowRevolvePart", func(t *testing.T) {
		const rIn, rOut, y0, length = 8.0, 20.0, 5.0, 30.0
		d := cad.NewDocument()
		sk := addRectSketch(d, "Ring", cad.PlaneXY(), rIn, y0, rOut, y0+length)
		d.Features = []*cad.Feature{{ID: d.NewID("f"), Name: "Sleeve", Kind: cad.FeatRevolve, SketchID: sk.ID, Op: "boss", Angle: 360, Axis: "y"}}
		build := d.Rebuild()
		if build.Error != "" || len(build.Warnings) > 0 {
			t.Fatalf("Rebuild failed: err=%q warnings=%v", build.Error, build.Warnings)
		}
		plan, err := d.ExactHistory(build)
		if err != nil {
			t.Fatalf("ExactHistory failed: %v", err)
		}
		wantFor := func(rho float64) cad.ExactMass {
			m := math.Pi * length * (rOut*rOut - rIn*rIn) * rho * 1e-9
			yc := y0 + length/2
			iAxial := 0.5 * m * (rOut*rOut + rIn*rIn)
			iTrans := m * ((rOut*rOut+rIn*rIn)/4 + length*length/12)
			return cad.ExactMass{
				Mass: m, Density: rho, CenterOfMass: cad.V3(0, yc, 0),
				InertiaCOM:  cad.InertiaTensor{Ixx: iTrans, Iyy: iAxial, Izz: iTrans},
				InertiaOrig: cad.InertiaTensor{Ixx: iTrans + m*yc*yc, Iyy: iAxial, Izz: iTrans + m*yc*yc},
			}
		}
		if rep, err := Evaluate(plan, "", nil); err != nil {
			t.Fatalf("Evaluate failed: %v", err)
		} else {
			assertExactMassNear(t, "revolve.default", rep.MassProperties, wantFor(7850), 1e-6)
		}
		if rep, err := InspectPart(plan, 2700); err != nil {
			t.Fatalf("InspectPart failed: %v", err)
		} else {
			assertExactMassNear(t, "revolve.al", rep.MassProperties, wantFor(2700), 1e-6)
		}
	})
}

func TestExactMassDistantPart(t *testing.T) {
	requireOCCT(t)
	for _, u := range []float64{0, 1e4, 1e7} {
		d := cad.NewDocument()
		sk := addRectSketch(d, "偏置长方体", planeZ(u), u+5, -u-10, u+45, -u+10)
		d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Depth: 10, Op: "boss"}}
		p, err := d.ExactHistory(d.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		report, err := InspectPart(p, 2700)
		if err != nil {
			t.Fatal(err)
		}
		m := report.MassProperties
		if m == nil || m.CenterOfMass.Dist(cad.V3(u+25, -u, u+5)) > 1e-7 || math.Abs(m.Mass-.0216) > 1e-9 {
			t.Fatalf("offset %.0f: %+v", u, m)
		}
		assertRelNear(t, "Ixx", m.InertiaCOM.Ixx, .9, 1e-7)
		assertRelNear(t, "Iyy", m.InertiaCOM.Iyy, 3.06, 1e-7)
		assertRelNear(t, "Izz", m.InertiaCOM.Izz, 3.6, 1e-7)
	}
}

// Volume convergence alone does not guarantee convergence of odd moments
// or products of inertia for periodic faces. Check the full tensor both on
// the constructed B-Rep and after reconstructing it from an actual STEP file.
func TestExactEllipseMass(t *testing.T) {
	requireOCCT(t)
	const rho = 7850.
	for _, name := range []string{"Slender", "DistantSlender", "ThroughCut", "Revolved"} {
		t.Run(name, func(t *testing.T) {
			d := cad.NewDocument()
			h, x, y := 8., 57., 41.
			a, b, theta := 100., 1., -37*math.Pi/180
			sk := &cad.Sketch{ID: d.NewID("sk"), Name: "Ellipse", Plane: cad.PlaneXY()}
			op := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, Op: "boss", Depth: h, SketchID: sk.ID}
			center := cad.V2(x, y)
			if name == "DistantSlender" {
				// At the default STEP precision the seam no longer closes
				// after importing this translated, rotated ellipse.
				sk.Plane.Origin = cad.V3(1e4, -1e4, 1e4)
				center, theta = cad.V2(5, -3), -22*math.Pi/180
				h, op.Depth = 10, 10
				x, y = 1e4+5, -1e4-3
			} else if name == "Revolved" {
				center = cad.V2(28, 0)
				a, b, theta = 8, 14, 0
				op.Kind, op.Axis, op.Angle = cad.FeatRevolve, "y", 360
			} else if name == "ThroughCut" {
				a, b = 12, 5
				plate := addRectSketch(d, "Outer", cad.PlaneXY(), x-20, y-20, x+20, y+20)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, Op: "boss", Depth: h, SketchID: plate.ID})
				op.Op, op.EndCondition, op.Through = "cut", "through", true
			}
			sk.Entities = []*cad.Entity{{ID: d.NewID("e"), Kind: cad.EntityEllipse, Pts: []cad.Vec2{center}, Rx: a, Ry: b, Rotation: theta}}
			d.Sketches = append(d.Sketches, sk)
			d.Features = append(d.Features, op)

			var want cad.ExactMass
			want.Density = rho
			if name == "Revolved" {
				r := center.X
				want.Mass = 2 * math.Pi * r * math.Pi * a * b * rho * 1e-9
				// The section is weighted by its distance from the Y axis.
				axial := want.Mass * (r*r + 3*a*a/4)
				trans := axial/2 + want.Mass*b*b/4
				want.InertiaCOM = cad.InertiaTensor{Ixx: trans, Iyy: axial, Izz: trans}
				want.InertiaOrig = want.InertiaCOM
			} else {
				z := sk.Plane.Origin.Z + h/2
				want.CenterOfMass = cad.V3(x, y, z)
				s, c := math.Sincos(theta)
				em := math.Pi * a * b * h * rho * 1e-9
				box := 0.
				if name == "ThroughCut" {
					box, em = 40*40*h*rho*1e-9, -em
				}
				m := box + em
				want.Mass = m
				xx := box*40*40/12 + em*(c*c*a*a+s*s*b*b)/4
				yy := box*40*40/12 + em*(s*s*a*a+c*c*b*b)/4
				zz := m * h * h / 12
				xy := em * s * c * (a*a - b*b) / 4
				want.InertiaCOM = cad.InertiaTensor{Ixx: yy + zz, Iyy: xx + zz, Izz: xx + yy, Ixy: -xy}
				want.InertiaOrig = cad.InertiaTensor{
					Ixx: yy + zz + m*(y*y+z*z), Iyy: xx + zz + m*(x*x+z*z), Izz: xx + yy + m*(x*x+y*y),
					Ixy: -xy - m*x*y, Ixz: -m * x * z, Iyz: -m * y * z,
				}
			}
			plan, err := d.ExactHistory(d.Rebuild())
			if err != nil {
				t.Fatal(err)
			}
			var step bytes.Buffer
			report, err := Evaluate(plan, "step", &step)
			if err != nil {
				t.Fatal(err)
			}
			assertExactMassNear(t, "BRep", report.MassProperties, want, 1e-8)
			path := filepath.Join(t.TempDir(), "ellipse.step")
			if err = os.WriteFile(path, step.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			imported := cad.NewDocument()
			imported.Imported, err = Import(path, "step")
			if err != nil {
				t.Fatal(err)
			}
			plan, err = imported.ExactHistory(imported.Rebuild())
			if err != nil {
				t.Fatal(err)
			}
			report, err = InspectPart(plan, rho)
			if err != nil {
				t.Fatal(err)
			}
			assertExactMassNear(t, "STEP", report.MassProperties, want, 1e-7)
			if report.MassProperties.CenterOfMass.Dist(want.CenterOfMass) > 1e-6 {
				t.Fatal("center shifted on STEP import")
			}
		})
	}
}
