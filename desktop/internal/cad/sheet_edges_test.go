package cad

import (
	"bytes"
	"math"
	"reflect"
	"testing"
)

func edgeStock() SheetSpec {
	return SheetSpec{Lengths: []float64{80}, Width: 60, Thickness: 2, InsideRadius: 3, KFactor: .5}
}

func checkFormedStock(t *testing.T, p *SheetSpec, want float64) {
	t.Helper()
	sk, err := p.Profile("f1", PlaneXY())
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := p.foldedMesh("f1", sk)
	if err != nil {
		t.Fatal(err)
	}
	if d := mesh.Diagnose(); d.OpenEdges != 0 || d.Inverted || math.Abs(mesh.Volume()-want) > want*.00006 {
		t.Fatalf("folded mesh %+v volume %.8f, want %.8f", d, mesh.Volume(), want)
	}
	if _, err := p.exactPanelHoles("f1", sk); err != nil {
		t.Fatal(err)
	}
	if _, vol, err := p.ExactBlank(); err != nil || math.Abs(vol-want) > 1e-6 {
		t.Fatalf("exact blank %.8f, want %.8f: %v", vol, want, err)
	}
	flat, err := p.FlatPattern()
	if err != nil {
		t.Fatal(err)
	}
	blank, err := flat.BlankMesh()
	if err != nil || blank.Diagnose().OpenEdges != 0 || math.Abs(blank.Volume()-want) > want*.001 {
		t.Fatalf("flat mesh: %v", err)
	}
	var buf bytes.Buffer
	if err := p.WriteFlatDXF(&buf); err != nil || bytes.Count(buf.Bytes(), []byte("LINE\n8\nOUTLINE\n")) != len(flat.outerLoop()) {
		t.Fatal("wrong blank contour", err)
	}
}

func TestSheetMiterRipDevelopedStock(t *testing.T) {
	for _, edge := range []string{"start", "end"} {
		for _, side := range []string{"near", "far", "both"} {
			q := edgeStock()
			p, err := q.WithForms([]SheetForm{
				{Kind: "miter", Edge: edge, Length: 16, Angle: 90, MiterAngle: 45, Side: side},
				{Kind: "rip", Edge: edge, Length: 6, At: 28, Gap: 2},
				{Kind: "rip", Edge: edge, Length: 9, At: 21, Gap: 3},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(q.Lengths) != 1 || len(q.EndCuts) != 0 {
				t.Fatal("changed input")
			}
			segment := 2
			if edge == "start" {
				segment = 1
			}
			p.Holes = []SheetHole{{Segment: segment, Offset: 5, Across: 38, Diameter: 4}}
			n := 1.
			if side == "both" {
				n = 2
			}
			f, err := p.FlatPattern()
			length := 80 + 16 + 2*math.Pi
			trim := n*16*16/2 + 6*2 + 9*3
			if err != nil || math.Abs(f.CutLength-(2*(60+length)+n*16*(math.Sqrt2-2)+2*(6+9)+4*math.Pi)) > 1e-7 || math.Abs(f.BlankArea-60*length) > 1e-7 {
				t.Fatalf("cut length %+v %v", f, err)
			}
			checkFormedStock(t, p, 2*(60*length-trim-4*math.Pi))
			copy := p.Copy()
			copy.EndCuts[0].Angle = 80
			if _, err := copy.FlatPattern(); err == nil || p.EndCuts[0].Angle != 45 {
				t.Fatal("invalid or leaking miter")
			}
		}
	}
	q := edgeStock()
	p, err := q.WithForms([]SheetForm{{Kind: "rip", Edge: "start", At: 10, Gap: 1, Length: 60}, {Kind: "rip", At: 16, Gap: 8, Length: 35}})
	if err != nil {
		t.Fatal(err)
	}
	checkFormedStock(t, p, 2*(80*60-60-35*8))
}

func TestSheetEndCutConflicts(t *testing.T) {
	q := edgeStock()
	q.Holes = []SheetHole{{Segment: 1, Offset: 15, Across: 20, Diameter: 4}}
	q.Cutouts = []SheetCutout{{Segment: 1, Kind: "rect", Offset: 66, Across: 41, Angle: 35, Length: 12, Width: 4, Radius: 1}}
	for _, op := range []SheetForm{
		{Kind: "miter", Length: 20, Angle: 80, MiterAngle: 80},
		{Kind: "miter", Length: 20, Angle: 80, MiterAngle: -5},
		{Kind: "rip", Edge: "start", Gap: 2, At: 20, Length: 13},
		{Kind: "rip", Edge: "end", Gap: 2, At: 44, Length: 10},
		{Kind: "rip", Gap: 2, At: 1, Length: 10},
		{Kind: "rip", Gap: 2, At: 15, Length: 80},
		{Kind: "closedCorner", Gap: 1},
	} {
		if _, err := q.Form(op); err == nil {
			t.Fatalf("accepted %+v", op)
		}
	}
	p, err := q.Form(SheetForm{Kind: "miter", Angle: 90, Length: 25, MiterAngle: 45})
	if err != nil {
		t.Fatal(err)
	}
	saved := p.Copy()
	for _, op := range []SheetForm{
		{Kind: "flange", Length: 5, Angle: 45}, {Kind: "rip", At: 24, Length: 3, Gap: 3}, {Kind: "bend", Segment: 2, At: 10, Angle: 30},
	} {
		if _, err := p.Form(op); err == nil || !reflect.DeepEqual(saved, p) {
			t.Fatal("invalid operation committed", op, err)
		}
	}
	p.Holes = append(p.Holes, SheetHole{Segment: 2, Offset: 20, Across: 22, Diameter: 3})
	if _, err := p.FlatPattern(); err == nil {
		t.Fatal("hole too near slope")
	}
}

func TestSheetClosedCornerCoverage(t *testing.T) {
	p := edgeStock()
	p.Lengths = []float64{30, 40, 60, 30}
	p.Angles = []float64{90, 90, 90}
	p.FixedPanel = 2
	p.Holes = []SheetHole{{Segment: 1, Offset: 20, Across: 25, Diameter: 4}}
	for _, edge := range []string{"start", "end"} {
		q, err := p.Form(SheetForm{Kind: "closedCorner", Edge: edge, Gap: .8})
		if err != nil {
			t.Fatal(err)
		}
		sk, err := q.Profile("corner", PlaneXY())
		if err != nil {
			t.Fatal(err)
		}
		start, end := sk.Entities[len(sk.Entities)-1].Pts, sk.Entities[len(sk.Entities)/2-1].Pts
		a, b := start[0].Add(start[1]).Scale(.5), end[0].Add(end[1]).Scale(.5)
		d := a.Sub(b)
		x, y := 1.8, 1.
		if edge == "end" {
			x, y = y, x
		}
		if math.Abs(math.Abs(d.X)-x) > 1e-7 || math.Abs(math.Abs(d.Y)-y) > 1e-7 || math.Abs(q.Lengths[0]-q.Holes[0].Offset-10) > 1e-7 {
			t.Fatalf("corner %s, d=%v hole=%+v", edge, d, q.Holes[0])
		}
		f, _ := q.FlatPattern()
		checkFormedStock(t, q, f.NetArea*q.Thickness)
	}
	p.Angles[1] = 80
	if _, err := p.Form(SheetForm{Kind: "closedCorner", Gap: .5}); err == nil {
		t.Fatal("non-normal ends")
	}
}

func TestSheetFormHemJogAndFold(t *testing.T) {
	q := edgeStock()
	p, err := q.WithForms([]SheetForm{
		{Kind: "bend", Segment: 1, At: 42, Angle: -55},
		{Kind: "jog", Edge: "start", Length: 22, Angle: 50, Height: 10},
		{Kind: "hem", Length: 14, Gap: 2, Angle: 180},
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := p.FlatPattern()
	if err != nil || len(f.Bends) != 4 || f.Bends[3].Kind != "hem" || !f.Bends[3].NoDeduction || p.FixedPanel != 3 {
		t.Fatal(f, err)
	}
	checkFormedStock(t, p, f.NetArea*p.Thickness)
	if _, err := p.ChangeBendMode(3, "deduction"); err == nil {
		t.Fatal("hem accepted deduction")
	}
}

func TestSheetCurlMajorArcAndAllowance(t *testing.T) {
	for _, edge := range []string{"start", "end"} {
		for _, a := range []float64{-270, 225, 270, 300} {
			p, err := edgeStock().Form(SheetForm{Kind: "curl", Edge: edge, Angle: a, Radius: 5, Length: 1.5})
			if err != nil {
				t.Fatalf("%s %g: %v", edge, a, err)
			}
			rad := math.Abs(a) * math.Pi / 180
			checkFormedStock(t, p, (81.5+6*rad)*60*2)
			p.KFactor = .25
			f, err := p.FlatPattern()
			if err != nil || len(f.Bends) != 1 || f.Bends[0].Kind != "curl" || !f.Bends[0].NoDeduction ||
				math.Abs(f.Bends[0].Allowance-5.5*rad) > 1e-8 {
				t.Fatalf("%+v %v", f, err)
			}
			ba, err := p.ChangeBendMode(0, "allowance")
			if err != nil || math.Abs(ba.Value-5.5*rad) > 1e-8 {
				t.Fatal(ba, err)
			}
			if _, err := p.ChangeBendMode(0, "deduction"); err == nil {
				t.Fatal("deduction accepted for curl")
			}
			if _, err := p.Form(SheetForm{Kind: "flange", Edge: edge, Angle: 15, Length: 1}); err == nil {
				t.Fatal("flange extended rolled end")
			}
			other := "end"
			if edge == "end" {
				other = "start"
			}
			if _, err := p.Form(SheetForm{Kind: "flange", Edge: other, Angle: 90, Length: 20}); err != nil {
				t.Fatal("opposite edge blocked", err)
			}
		}
	}
}
func TestSheetCurlRejectContact(t *testing.T) {
	p := edgeStock()
	for _, edge := range []string{"start", "end"} {
		for _, a := range []float64{90, 180, -180, 270, -270, 310, -310, 359, 360, -360, 720} {
			tail := 1.
			if math.Abs(a) == 270 {
				tail = 5
			} else if math.Abs(a) == 310 {
				// Clearance at the outer tangent = 5-7*cos(50°) < 1.5*sin(50°).
				tail = 1.5
			}
			if _, err := p.Form(SheetForm{Kind: "curl", Edge: edge, Angle: a, Radius: 5, Length: tail}); err == nil {
				t.Errorf("accepted invalid roll %s %g length %g", edge, a, tail)
			}
		}
	}
}
