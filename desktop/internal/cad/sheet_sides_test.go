package cad

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func sideForm(t *testing.T, p SheetSpec, ops ...SheetForm) *SheetSpec {
	t.Helper()
	q := &p
	for _, op := range ops {
		var err error
		q, err = q.Form(op)
		if err != nil {
			t.Fatalf("%+v: %v", op, err)
		}
	}
	return q
}

func TestSheetPerpendicularTray(t *testing.T) {
	// Add the near bend BEFORE the prepend and the far one after it.
	p := sideForm(t, edgeStock(),
		SheetForm{Kind: "flange", Edge: "near", Length: 12, Angle: 90},
		SheetForm{Kind: "flange", Edge: "start", Length: 12, Angle: 90},
		SheetForm{Kind: "flange", Edge: "far", Length: 12, Angle: 90},
		SheetForm{Kind: "flange", Edge: "end", Length: 12, Angle: 90})
	if p.FixedPanel != 2 || p.SideFlanges[0].PanelKey != 1 || p.SideFlanges[1].PanelKey != 1 {
		t.Fatalf("stale panel: %+v", p)
	}
	a := 12 + 2*math.Pi
	checkFormedStock(t, p, 2*(80*60+280*a))
	f, err := p.FlatPattern()
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Bends) != 4 || len(f.Outline) != 12 || math.Abs(f.Length-80-2*a) > 1e-8 || math.Abs(f.Width-60-2*a) > 1e-8 || math.Abs(f.CutLength-280-8*a) > 1e-8 {
		t.Fatalf("wrong tray %+v", f)
	}
	var buf bytes.Buffer
	if err = p.WriteFlatDXF(&buf); err != nil {
		t.Fatal(err)
	}
	for i, b := range f.Bends {
		x, y := b.Center, a
		x1, y1 := x, y+60
		if i >= 2 {
			x, y = a, b.Center
			x1, y1 = x+80, y
		}
		if b.From == nil || b.To == nil || b.From.Dist(V2(x, y)) > 1e-9 || b.To.Dist(V2(x1, y1)) > 1e-9 {
			t.Fatalf("bend %d extends into corner scrap: %+v", i, b)
		}
		if !strings.Contains(buf.String(), fmt.Sprintf("BEND_UP\n10\n%.9f\n20\n%.9f\n11\n%.9f\n21\n%.9f\n", x, y, x1, y1)) {
			t.Fatal("missing bounded bend", i)
		}
	}
	sk, _ := p.Profile("tray", PlaneXY())
	mesh, err := p.foldedMesh("tray", sk)
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range []string{"start", "end", "near", "far"} {
		tip, ok := mesh.Faces[makeFaceID("tray", edge)]
		if !ok || tip.Normal.Dist(V3(0, 1, 0)) > 1e-8 || math.Abs(tip.Origin.Y-16) > 1e-8 {
			t.Fatalf("expected all four free edges up at y=16, got %s: %+v", edge, tip)
		}
	}
}

func TestSheetPerpendicularMiterAndHoleRegistration(t *testing.T) {
	for _, edge := range []string{"near", "far"} {
		for _, angle := range []float64{90, -36} {
			p := edgeStock()
			p.Holes = []SheetHole{{Segment: 1, Offset: 30, Across: 20, Diameter: 6}}
			p.Cutouts = []SheetCutout{{Segment: 1, Kind: "rect", Offset: 50, Across: 40, Length: 8, Width: 4}}
			q := sideForm(t, p, SheetForm{Kind: "miter", Edge: edge, Angle: angle, Radius: 4, Length: 10, Side: "near", MiterAngle: 45})
			added := 10 + 5*math.Abs(angle)*math.Pi/180
			checkFormedStock(t, q, 2*(4800+80*added-50-32-9*math.Pi))
			f, _ := q.FlatPattern()
			offset := 0.
			if edge == "near" {
				offset = added
			}
			if math.Abs(f.Holes[0].Y-offset-20) > 1e-9 || math.Abs(f.Cutouts[0].Y-offset-40) > 1e-9 {
				t.Fatal("hole/cutout shifted off panel")
			}
			sk, _ := q.Profile("s", PlaneXY())
			m, _ := q.foldedMesh("s", sk)
			low, high := 100., -1.
			for i, fid := range m.FaceIDs {
				if fid != makeFaceID("s", edge) {
					continue
				}
				tri := m.Tris[i]
				for _, j := range tri {
					low = min(low, m.Verts[j].X)
					high = max(high, m.Verts[j].X)
				}
			}
			if math.Abs(low-10) > 1e-8 || math.Abs(high-80) > 1e-8 {
				t.Fatal("wrong miter side", edge, low, high)
			}
		}
	}
}

func TestSheetSideRulesAndValidation(t *testing.T) {
	p := sideForm(t, edgeStock(), SheetForm{Kind: "flange", Edge: "far", Angle: -90, Length: 13})
	p.BendRules = []BendRule{{Mode: "k", Value: .35}}
	q := sideForm(t, *p, SheetForm{Kind: "flange", Edge: "end", Angle: 90, Length: 12}, SheetForm{Kind: "miter", Edge: "near", Angle: 70, Length: 8, MiterAngle: 45})
	if q.BendRules[1].Value != .35 || len(q.BendRules) != 3 {
		t.Fatalf("rule shifted %+v", q.BendRules)
	}
	r, err := q.ChangeBendMode(1, "allowance")
	if err != nil || math.Abs(r.Value-math.Pi*1.85) > 1e-10 {
		t.Fatalf("side BA %+v %v", r, err)
	}
	var csv bytes.Buffer
	if err = q.WriteBendCSV(&csv); err != nil {
		t.Fatal(err)
	}
	got, err := q.ReadBendRulesCSV(&csv)
	if err != nil || !reflect.DeepEqual(got, q.BendRules) {
		t.Fatal(got, err)
	}
	csv.Reset()
	_ = q.WriteBendCSV(&csv)
	if _, err = q.ReadBendRulesCSV(strings.NewReader(strings.Replace(csv.String(), ",far,", ",near,", 1))); err == nil {
		t.Fatal("accepted different edge")
	}
	before := p.Copy()
	for _, op := range []SheetForm{
		{Kind: "flange", Edge: "far", Angle: 40, Length: 10},
		{Kind: "bend", Segment: 1, Angle: 45, At: 30},
		{Kind: "miter", Edge: "near", Length: 41, Angle: 90, MiterAngle: 45},
		{Kind: "flange", Edge: "near", Angle: 91, Length: 10},
		{Kind: "hem", Edge: "near", Gap: 2, Length: 10},
		{Kind: "flange", Edge: "near", Segment: 2, Angle: 60, Length: 8},
		{Kind: "rip", Edge: "end", Gap: 2, At: 20, Length: 5},
	} {
		if _, err := p.Form(op); err == nil || !reflect.DeepEqual(p, before) {
			t.Fatalf("accepted invalid operation or mutated source: %+v", op)
		}
	}
}
