package cad

import (
	"math"
	"testing"
)

func TestLayoutDimensionReadability(t *testing.T) {
	sh := &DrawingSheet{PaperSize: "A3", Orientation: "landscape"}
	for _, tc := range []struct {
		kind           string
		p1, p2, anchor Vec2
		angle          float64
	}{
		{"horizontal", V2(110, 80), V2(100, 80), V2(105, 65), 0},
		{"vertical", V2(110, 80), V2(110, 68), V2(120, 74), 90},
		{"linear", V2(110, 80), V2(100, 70), V2(103, 77), 45},
	} {
		d := &DrawingDimension{Kind: tc.kind, Value: 12, P1: tc.p1, P2: tc.p2, TextPos: tc.anchor, Limits: &DimensionTolerance{Kind: "deviation", Upper: .021, Lower: -.015}}
		l := sh.LayoutDimension(d, nil)
		if len(l.Lines) != 3 || len(l.Arrows) != 2 || math.Abs(l.Angle-tc.angle) > 1e-8 || !l.LabelOnSheet(sh, d.DimensionLabel()) {
			t.Fatal("layout", tc, l)
		}
		dir := l.Arrows[1].B.Sub(l.Arrows[0].B).Unit()
		if l.TextPos.Sub(l.Arrows[1].B).Dot(dir) < estimateTextWidthMM(d.DimensionLabel(), dimensionFontMM, false)/2 {
			t.Fatal("text hits extension line", l)
		}
	}
	d := &DrawingDimension{Kind: "horizontal", Value: 3, P1: V2(397, 100), P2: V2(400, 100), TextPos: V2(398.5, 110), Limits: &DimensionTolerance{Kind: "limits", Upper: .025, Lower: -.01}}
	l := sh.LayoutDimension(d, nil)
	if l.TextPos.X > 397 || l.Arrows[0].A.X > 397 || l.Arrows[1].A.X < 400 {
		t.Fatal("narrow, right-margin span", l)
	}
	for _, r := range []float64{1, 10} {
		d := &DrawingDimension{Kind: "diameter", Value: r * 2, Center: V2(150, 200), Radius: r, TextPos: V2(170, 220)}
		l := sh.LayoutDimension(d, nil)
		if len(l.Arrows) != 2 {
			t.Fatal(l)
		}
		u, v := l.Arrows[0], l.Arrows[1]
		if u.B.Sub(u.A).Dot(v.B.Sub(v.A)) >= 0 || math.Abs(u.B.Dist(v.B)-r*2) > 1e-7 {
			t.Fatal("diameter arrows", l)
		}
	}
}
