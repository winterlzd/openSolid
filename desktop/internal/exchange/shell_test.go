package exchange

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestAnalyticHollowBlock(t *testing.T) {
	requireOCCT(t)
	for _, multi := range []bool{false, true} {
		t.Run(fmt.Sprintf("Multi%v", multi), func(t *testing.T) { checkHollowBlock(t, multi) })
	}
}

func checkHollowBlock(t *testing.T, multi bool) {
	t.Helper()
	for _, outward := range []bool{false, true} {
		for n := 0; n <= 2; n++ {
			t.Run(fmt.Sprintf("Outward%v_Opening%d", outward, n), func(t *testing.T) {
				d := cad.NewDocument()
				plane := cad.PlaneXY()
				if n == 2 {
					plane = cad.AxisAlignedPlane(cad.V3(3, 5, -7), cad.V3(1, 1, -2))
				}
				detailBlock(d, plane)
				base := d.Rebuild()
				f := &cad.Feature{ID: d.NewID("f"), Name: "抽壳", Kind: cad.FeatShell, Thickness: 2, ShellOutward: outward}
				if multi {
					f.FaceThickness = make(map[string]float64)
				}
				for _, g := range base.BodyTess[0].FaceGroups {
					if multi {
						if x := g.Normal.Dot(plane.XDir); x > .999 {
							f.FaceThickness[string(g.ID)] = 4
						} else if x < -.999 {
							f.FaceThickness[string(g.ID)] = 3
						}
					}
					dir := g.Normal.Dot(plane.Normal())
					if (n >= 1 && dir > .999) || (n == 2 && dir < -.999) {
						f.Faces = append(f.Faces, cad.FaceRef{TopoID: g.ID})
					}
				}
				if len(f.Faces) != n {
					t.Fatal("missing plane")
				}
				d.Features = append(d.Features, f)
				b := d.Rebuild()
				plan, err := d.ExactHistory(b)
				if err != nil {
					t.Fatal(err)
				}
				// Outer and inner end caps coincide only at openings. Each
				// opening adds the annular rim to the side wall area once.
				x, y, z := 60., 40., 18.
				dx := 4.
				if multi {
					dx = 3 + 4
				}
				k := float64(2 - n)
				if outward {
					x += dx
					y += 4
					z += k * 2
				}
				u, v, w := x-dx, y-4, z-k*2
				vol := x*y*z - u*v*w
				area := 2*((x+y)*z+(u+v)*w) + k*(x*y+u*v) + float64(n)*(x*y-u*v)
				assertRelNear(t, "display volume", b.Volume, vol, 1e-6)
				if g := b.Bodies[0].Diagnose(); g.OpenEdges != 0 || g.Inverted {
					t.Fatal("bad mesh", g)
				}
				var data bytes.Buffer
				rep, err := Evaluate(plan, "step", &data)
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range []cad.ExactMetrics{rep.Model, *rep.Readback} {
					assertRelNear(t, "volume", m.Volume, vol, 1e-7)
					assertRelNear(t, "area", m.Area, area, 1e-7)
					if m.Solids != 1 || m.Shells != 1 && n > 0 || m.Shells != 2 && n == 0 || m.Planes != uint32(12-n) || m.Planes != m.Faces {
						t.Fatal("shell topology", m)
					}
				}
				// Swapping left and right thicknesses preserves area and volume.
				// The centre of mass must move towards the thicker (+X) wall.
				if multi {
					inspected, err := InspectPart(plan, 7850)
					if err != nil || inspected.MassProperties == nil {
						t.Fatal("missing mass properties", err)
					}
					shiftedVolume := u * v * w
					if outward {
						shiftedVolume = x * y * z
					}
					localX := plane.ToLocal(inspected.MassProperties.CenterOfMass).X
					assertRelNear(t, "mass offset", localX, 0.5*shiftedVolume/vol, 1e-7)
				}
				for i := range f.Faces {
					if math.Abs(f.Faces[i].Normal.Dot(plane.Normal())) < .99 {
						t.Fatal("lost input supports")
					}
				}
			})
		}
	}
}

func TestMultiShellInvalidSelectorsWriteNothing(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	detailBlock(d, cad.PlaneXY())
	id := d.Features[0].ID
	d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatShell, Thickness: 2,
		Faces: []cad.FaceRef{{TopoID: cad.TopoID(id + ":cap_top")}}, FaceThickness: map[string]float64{id + ":cap_bot": 4}})
	plan, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	// A count, 6-value opening and 7-value custom wall after the default.
	original := plan.Steps[1].Values
	for _, tc := range []struct {
		name    string
		corrupt func([]float64) []float64
	}{
		{"truncated", func(v []float64) []float64 { return v[:len(v)-1] }},
		{"fractional", func(v []float64) []float64 { v[1] = .5; return v }},
		{"oversized", func(v []float64) []float64 { v[1] = 2049; return v }},
		{"missing", func(v []float64) []float64 { v[10] += .01; return v }},
		{"duplicate", func(v []float64) []float64 { return append(v, v[8:]...) }},
		{"opening", func(v []float64) []float64 { copy(v[8:], v[2:8]); return v }},
		{"negative", func(v []float64) []float64 { v[14] = -1; return v }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan.Steps[1].Values = tc.corrupt(append([]float64(nil), original...))
			var data bytes.Buffer
			if _, err := Evaluate(plan, "step", &data); err == nil || data.Len() != 0 {
				t.Fatalf("invalid wall produced STEP: %v (%d bytes)", err, data.Len())
			}
		})
	}
}
