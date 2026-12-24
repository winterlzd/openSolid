package cad

import (
	"math"
	"reflect"
	"testing"
)

func stageStock(t *testing.T) *SheetSpec {
	t.Helper()
	return sideForm(t, edgeStock(),
		SheetForm{Kind: "flange", Edge: "near", Length: 12, Angle: 90},
		SheetForm{Kind: "flange", Edge: "start", Length: 12, Angle: 90},
		SheetForm{Kind: "miter", Edge: "far", Length: 12, Angle: 90, MiterAngle: 30, Side: "both"},
		SheetForm{Kind: "flange", Edge: "end", Length: 12, Angle: 90})
}

func TestSheetStageSelectedAndFixed(t *testing.T) {
	p := stageStock(t)
	initial := p.Copy()
	f, err := p.FlatPattern()
	if err != nil {
		t.Fatal(err)
	}
	orig, err := p.Profile("test", PlaneXY())
	if err != nil {
		t.Fatal(err)
	}
	for fixed := 1; fixed <= 3; fixed++ {
		for _, percent := range []int{0, 30, 50, 99, 100} {
			for _, sel := range [][]int{{1}, {2, 3}, {1, 3, 4}, {1, 2, 3, 4}} {
				s, m, err := p.BendStage(SheetStageInput{FixedPanel: fixed, Percent: &percent, Unfold: sel})
				if err != nil {
					t.Fatal(fixed, percent, sel, err)
				}
				if len(s.PanelFaces) != 6 || len(s.BendFaces) != 8 {
					t.Fatal("missing pick targets")
				}
				for id, panel := range s.PanelFaces {
					if face, ok := m.Faces[TopoID(id)]; !ok || !face.Planar || panel < 1 || panel > 3 {
						t.Fatal("panel picking", id, panel)
					}
				}
				for id, bend := range s.BendFaces {
					if face, ok := m.Faces[TopoID(id)]; !ok || face.Planar != (s.Bends[bend-1].Angle == 0) {
						t.Fatal("bend picking", id, bend, percent, sel)
					}
				}
				if d := m.Diagnose(); d.Inverted || d.OpenEdges != 0 {
					t.Fatal("invalid", fixed, percent, sel, d)
				}
				if math.Abs(m.Volume()-f.NetArea*p.Thickness) > 1.5 {
					t.Fatalf("volume %g want %g", m.Volume(), f.NetArea*p.Thickness)
				}
				if s.FixedPanel != fixed || s.PanelCount != 3 || len(s.Bends) != 4 {
					t.Fatal(s)
				}
				for i, b := range s.Bends {
					span := 60.
					if i >= 2 {
						span = 80
					}
					if b.Index != i+1 || math.Abs(b.Allowance-2*math.Pi) > 1e-10 || math.Abs(b.From.Dist(b.To)-span) > 1e-6 || math.Abs(b.BackFrom.Dist(b.BackTo)-span) > 1e-6 || math.Abs(b.From.Dist(b.BackFrom)-2) > 1e-6 {
						t.Fatal(b)
					}
					want := b.Original
					if b.Selected {
						want *= float64(100-percent) / 100
					}
					if want != b.Angle {
						t.Fatal("angle", b)
					}
					if want != 0 && math.Abs((b.Radius+1)*math.Abs(want)*math.Pi/180-b.Allowance) > 1e-9 {
						t.Fatal("neutral", b)
					}
				}
				// The original four corners of the fixed panel stay in place on both skins.
				for _, e := range []*Entity{orig.Entities[2*fixed-2], orig.Entities[len(orig.Entities)-2*fixed]} {
					for _, pt := range e.Pts {
						for _, z := range []float64{0, p.Width} {
							found := false
							for _, v := range m.Verts {
								if v.Dist(V3(pt.X, pt.Y, z)) < 1e-7 {
									found = true
									break
								}
							}
							if !found {
								t.Fatal("panel moved", fixed, percent, sel, pt, z)
							}
						}
					}
				}
			}
		}
	}
	s, m, err := p.BendStage(SheetStageInput{Unfold: []int{4, 2, 1, 3}})
	if err != nil || s.FixedPanel != p.FixedPanel || s.Percent != 100 {
		t.Fatal(err)
	}
	lo, hi := m.Bounds()
	if hi.Sub(lo).Dist(V3(f.Length, p.Thickness, f.Width)) > 1e-7 {
		t.Fatal("blank", lo, hi)
	}
	if !reflect.DeepEqual(p, initial) {
		t.Fatal("stage mutated design")
	}
	for _, i := range []int{-1, 101} {
		if _, _, err := p.BendStage(SheetStageInput{Percent: &i}); err == nil {
			t.Fatal("percent", i)
		}
	}
	for _, bad := range []SheetStageInput{{FixedPanel: -1}, {FixedPanel: 4}, {Unfold: []int{0}}, {Unfold: []int{5}}, {Unfold: []int{1, 1}}} {
		if _, _, err := p.BendStage(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestSheetStageNeutralAxisAndOpenings(t *testing.T) {
	p := edgeStock()
	p.Holes = []SheetHole{{Segment: 1, Offset: 30, Across: 20, Diameter: 6}}
	p.Cutouts = []SheetCutout{{Kind: "slot", Segment: 1, Offset: 53, Across: 40, Length: 16, Width: 4}}
	q := sideForm(t, p,
		SheetForm{Kind: "miter", Edge: "start", Length: 16, Angle: 90, MiterAngle: 45, Side: "near"},
		SheetForm{Kind: "flange", Edge: "end", Length: 14, Angle: -90},
		SheetForm{Kind: "miter", Edge: "near", Length: 8, Angle: -45, Radius: 4, MiterAngle: 20, Side: "far"},
		SheetForm{Kind: "rip", Edge: "start", Length: 6, At: 30, Gap: 2})
	q.BendRules = []BendRule{{Mode: "k", Value: .25}, {Mode: "allowance", Value: 2.25 * math.Pi}, {Mode: "deduction", Value: 12*math.Tan(math.Pi/8) - 1.25*math.Pi}}
	f, err := q.FlatPattern()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []int{0, 1, 25, 40, 66, 90, 99, 100} {
		s, m, err := q.BendStage(SheetStageInput{Percent: &v, Unfold: []int{1, 2, 3}})
		if err != nil {
			t.Fatal(v, err)
		}
		if diag := m.Diagnose(); diag.OpenEdges > 0 || diag.Inverted {
			t.Fatal(v, diag)
		}
		for i, b := range s.Bends {
			ref := f.Bends[i]
			if b.Allowance != ref.Allowance {
				t.Fatal("allowance drift")
			}
			if b.Angle != 0 {
				got := (b.Radius + ref.EffectiveK*p.Thickness) * math.Abs(b.Angle) * math.Pi / 180
				if math.Abs(got-ref.Allowance) > 1e-9 {
					t.Fatalf("K override lost %g %g", got, ref.Allowance)
				}
			}
		}
		// The bore is on the fixed original panel. Both rings must stay put.
		for _, y := range []float64{-1, 1} {
			count := 0
			for _, v := range m.Verts {
				if math.Abs(v.Y-y) < 1e-8 && math.Abs(math.Hypot(v.X-30, v.Z-20)-3) < 1e-7 {
					count++
				}
			}
			if count < 24 {
				t.Fatal("hole moved", v, count)
			}
		}
		if v == 100 {
			a, z := m.Bounds()
			if z.Sub(a).Dist(V3(f.Length, p.Thickness, f.Width)) > 1e-6 || math.Abs(m.Volume()-f.NetArea*p.Thickness) > 1 {
				t.Fatal("cutout or miter lost", a, z, m.Volume(), f.NetArea*p.Thickness)
			}
		}
	}
}

func TestSheetStageRollsAndJog(t *testing.T) {
	for _, p := range []*SheetSpec{
		sideForm(t, edgeStock(), SheetForm{Kind: "curl", Edge: "start", Angle: -270, Radius: 5, Length: 1.5}),
		sideForm(t, edgeStock(), SheetForm{Kind: "curl", Edge: "end", Angle: 270, Radius: 5, Length: 1.5}),
		sideForm(t, edgeStock(), SheetForm{Kind: "jog", Edge: "start", Length: 22, Angle: 50, Height: 10}, SheetForm{Kind: "hem", Length: 14, Gap: 2, Angle: 180}),
	} {
		f, err := p.FlatPattern()
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]int, len(f.Bends))
		for i := range ids {
			ids[i] = i + 1
		}
		for _, v := range []int{0, 20, 60, 100} {
			s, m, err := p.BendStage(SheetStageInput{Percent: &v, Unfold: ids})
			if err != nil {
				t.Fatal(v, err)
			}
			for i, b := range s.Bends {
				if math.Abs(b.From.Dist(b.BackFrom)-p.Thickness) > 1e-8 {
					t.Fatal("guides do not share station", i, b)
				}
			}
			if v == 100 {
				lo, hi := m.Bounds()
				if hi.Sub(lo).Dist(V3(f.Length, p.Thickness, f.Width)) > 1e-6 {
					t.Fatal("wrong flattened length", lo, hi)
				}
			}
		}
	}
}
