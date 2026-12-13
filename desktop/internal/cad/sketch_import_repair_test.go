package cad

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestSketchImportRepairUnitScaling(t *testing.T) {
	cases := []struct {
		unit      SketchImportUnit
		wantScale float64
	}{
		{ImportUnitMM, 1.0},
		{ImportUnitCM, 10.0},
		{ImportUnitM, 1000.0},
		{ImportUnitIN, 25.4},
	}

	for _, tc := range cases {
		t.Run(string(tc.unit), func(t *testing.T) {
			sk := &Sketch{
				ID:   "sk1",
				Name: "unit-test",
				Entities: []*Entity{
					{ID: "e1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(2, 0)}},
					{ID: "e2", Kind: EntityLine, Pts: []Vec2{V2(2, 0), V2(2, 1)}},
					{ID: "e3", Kind: EntityLine, Pts: []Vec2{V2(2, 1), V2(0, 1)}},
					{ID: "e4", Kind: EntityLine, Pts: []Vec2{V2(0, 1), V2(0, 0)}},
					{ID: "e5", Kind: EntityCircle, Pts: []Vec2{V2(1, 0.5)}, Radius: 0.25},
				},
			}
			rep, report, err := RepairImportedSketch(sk, SketchImportRepairOptions{Unit: tc.unit})
			if err != nil {
				t.Fatalf("RepairImportedSketch(%s): %v", tc.unit, err)
			}
			if math.Abs(report.ScaleFactor-tc.wantScale) > 1e-9 {
				t.Fatalf("ScaleFactor = %v, want %v", report.ScaleFactor, tc.wantScale)
			}
			// Verify input sketch was not mutated.
			if sk.Entities[0].Pts[1].X != 2 {
				t.Fatal("input sketch mutated")
			}
			// Verify scaled coordinates and circle radius.
			if math.Abs(rep.Entities[0].Pts[1].X-2*tc.wantScale) > 1e-9 {
				t.Fatalf("scaled line X = %v, want %v", rep.Entities[0].Pts[1].X, 2*tc.wantScale)
			}
			if math.Abs(rep.Entities[4].Radius-0.25*tc.wantScale) > 1e-9 {
				t.Fatalf("scaled circle radius = %v, want %v", rep.Entities[4].Radius, 0.25*tc.wantScale)
			}
			regions, err := rep.Region()
			if err != nil || len(regions) != 1 || len(regions[0].Holes) != 1 {
				t.Fatalf("expected 1 region with 1 hole after repair, err=%v regions=%d", err, len(regions))
			}
		})
	}

	if _, err := UnitScaleToMM("furlong"); err == nil {
		t.Fatal("expected error for unsupported unit")
	}
}

func TestSketchImportRepairGapsDuplicatesAndWinding(t *testing.T) {
	// Outer rectangle with:
	// - CW winding (0,0)->(0,30)->(40,30)->(40,0)->(0,0)
	// - Corner gaps up to 0.06 mm (within GapTolerance=0.1 mm)
	// - Duplicate reversed segment & degenerate zero-length line
	// - Inner CW/CCW hole (10,10)->(20,10)->(20,20)->(10,20)->(10,10) (originally CCW -> must become CW)
	sk := &Sketch{
		ID:   "sk_repair",
		Name: "broken",
		Entities: []*Entity{
			{ID: "deg", Kind: EntityLine, Pts: []Vec2{V2(5, 5), V2(5, 5)}},
			// Outer loop (CW with corner gaps)
			{ID: "o1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(0.03, 30.02)}},
			{ID: "o2", Kind: EntityLine, Pts: []Vec2{V2(0.0, 30.0), V2(39.98, 30.03)}},
			{ID: "o3", Kind: EntityLine, Pts: []Vec2{V2(40.02, 29.99), V2(40.01, -0.02)}},
			{ID: "o4", Kind: EntityLine, Pts: []Vec2{V2(39.97, 0.02), V2(-0.04, 0.01)}},
			// Duplicate reversed of o2
			{ID: "dup_o2", Kind: EntityLine, Pts: []Vec2{V2(39.98, 30.03), V2(0.0, 30.0)}},
			// Inner hole loop (CCW originally -> should flip to CW)
			{ID: "h1", Kind: EntityLine, Pts: []Vec2{V2(10, 10), V2(20, 10)}},
			{ID: "h2", Kind: EntityLine, Pts: []Vec2{V2(20, 10), V2(20, 20)}},
			{ID: "h3", Kind: EntityLine, Pts: []Vec2{V2(20, 20), V2(10, 20)}},
			{ID: "h4", Kind: EntityLine, Pts: []Vec2{V2(10, 20), V2(10, 10)}},
			// Duplicate circle
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(30, 15)}, Radius: 3},
			{ID: "c2", Kind: EntityCircle, Pts: []Vec2{V2(30, 15)}, Radius: 3},
		},
	}

	rep, report, err := RepairImportedSketch(sk, SketchImportRepairOptions{
		Unit:         ImportUnitMM,
		GapTolerance: 0.1,
	})
	if err != nil {
		t.Fatalf("RepairImportedSketch: %v", err)
	}
	if report.DegenerateRemoved != 1 {
		t.Fatalf("DegenerateRemoved = %d, want 1", report.DegenerateRemoved)
	}
	if report.DuplicatesRemoved != 2 {
		t.Fatalf("DuplicatesRemoved = %d, want 2", report.DuplicatesRemoved)
	}
	if report.EndpointsSnapped < 4 {
		t.Fatalf("EndpointsSnapped = %d, want >= 4", report.EndpointsSnapped)
	}
	if report.LoopsClosed < 1 {
		t.Fatalf("LoopsClosed = %d, want >= 1", report.LoopsClosed)
	}
	if report.LoopsReversed != 2 {
		t.Fatalf("LoopsReversed = %d, want 2 (outer CW->CCW and inner CCW->CW)", report.LoopsReversed)
	}
	if report.OuterLoops != 1 || report.HoleLoops != 2 {
		t.Fatalf("OuterLoops=%d HoleLoops=%d, want 1 outer and 2 holes (rect hole + circle)", report.OuterLoops, report.HoleLoops)
	}

	// Verify outer loop entities are now oriented CCW (o1 points from (0,0) toward +X (40,0)).
	outerLoop := []Vec2{rep.Entities[0].Pts[0], rep.Entities[1].Pts[0], rep.Entities[2].Pts[0], rep.Entities[3].Pts[0]}
	if SignedArea(outerLoop) <= 0 {
		t.Fatalf("outer loop signed area = %v, want > 0 (CCW)", SignedArea(outerLoop))
	}
	// Verify inner hole entities are now oriented CW (SignedArea < 0).
	holeLoop := []Vec2{rep.Entities[4].Pts[0], rep.Entities[5].Pts[0], rep.Entities[6].Pts[0], rep.Entities[7].Pts[0]}
	if SignedArea(holeLoop) >= 0 {
		t.Fatalf("hole loop signed area = %v, want < 0 (CW)", SignedArea(holeLoop))
	}

	// Confirm profile extraction and extrusion succeed cleanly!
	mesh, err := ExtrudeSketch(rep, ExtrudeOptions{Depth: 10})
	if err != nil {
		t.Fatalf("ExtrudeSketch repaired profile failed: %v", err)
	}
	// Area = 40*30 - 10*10 - pi*9 ~= 1200 - 100 - 28.27 = 1071.73 -> vol ~= 10717.3
	if math.Abs(mesh.Volume()-10717.3) > 150 {
		t.Fatalf("extruded volume = %.2f, expected ~10717", mesh.Volume())
	}
}

func TestSketchImportRepairDXFAndSVG(t *testing.T) {
	// 1. Round-trip WriteDXF -> ImportDXFSketch
	orig := &Sketch{
		ID:   "sk_src",
		Name: "slot",
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(50, 0)}},
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(50, 10), V2(50, 0), V2(50, 20)}},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(50, 20), V2(0, 20)}},
			{ID: "a2", Kind: EntityArc, Pts: []Vec2{V2(0, 10), V2(0, 20), V2(0, 0)}},
		},
	}
	var dxfBuf bytes.Buffer
	if err := WriteDXF(&dxfBuf, orig); err != nil {
		t.Fatalf("WriteDXF: %v", err)
	}
	dxfSk, dxfRep, err := ImportDXFSketch(&dxfBuf, SketchImportRepairOptions{})
	if err != nil {
		t.Fatalf("ImportDXFSketch: %v", err)
	}
	if len(dxfSk.Entities) != 4 || dxfRep.ScaleFactor != 1.0 {
		t.Fatalf("DXF import entities=%d scale=%v", len(dxfSk.Entities), dxfRep.ScaleFactor)
	}
	if _, err := ExtrudeSketch(dxfSk, ExtrudeOptions{Depth: 5}); err != nil {
		t.Fatalf("Extrude DXF sketch: %v", err)
	}

	// 2. DXF in inches ($INSUNITS = 1) with LWPOLYLINE + gap
	dxfInches := `0
SECTION
2
HEADER
9
$INSUNITS
70
1
0
ENDSEC
0
SECTION
2
ENTITIES
0
LWPOLYLINE
8
0
70
1
10
0
20
0
10
2
20
0
10
2
20
1
10
0
20
1
0
EOF
`
	inSk, inRep, err := ImportDXFSketch(strings.NewReader(dxfInches), SketchImportRepairOptions{})
	if err != nil {
		t.Fatalf("ImportDXFSketch inches: %v", err)
	}
	if inRep.DetectedUnit != ImportUnitIN || math.Abs(inRep.ScaleFactor-25.4) > 1e-9 {
		t.Fatalf("expected detected inch unit scale 25.4, got %+v", inRep)
	}
	regs, err := inSk.Region()
	if err != nil || len(regs) != 1 {
		t.Fatalf("DXF inch region failed: %v", err)
	}
	// 2in x 1in = 50.8mm x 25.4mm = 1290.32 mm^2
	if math.Abs(SignedArea(regs[0].Outer)-50.8*25.4) > 1e-3 {
		t.Fatalf("DXF inch area = %v, want %v", SignedArea(regs[0].Outer), 50.8*25.4)
	}

	// 3. SVG import with cm units, viewBox, <rect>, <circle>, and <path>
	svg := `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="10cm" height="6cm" viewBox="0 0 100 60">
  <g transform="translate(10, 10)">
    <path d="M 0 0 L 80 0 L 80 40 L 0 40 Z"/>
    <circle cx="40" cy="20" r="10"/>
  </g>
</svg>`
	svgSk, svgRep, err := ImportSVGSketch(strings.NewReader(svg), SketchImportRepairOptions{})
	if err != nil {
		t.Fatalf("ImportSVGSketch: %v", err)
	}
	if svgRep.DetectedUnit != ImportUnitCM || math.Abs(svgRep.ScaleFactor-1.0) > 1e-9 {
		// 10cm = 100mm across viewBox width 100 => 1.0 mm/viewBox-unit
		t.Fatalf("unexpected SVG unit/scale: %+v", svgRep)
	}
	svgRegs, err := svgSk.Region()
	if err != nil || len(svgRegs) != 1 || len(svgRegs[0].Holes) != 1 {
		t.Fatalf("SVG region failed: err=%v regs=%d", err, len(svgRegs))
	}
	// Outer 80x40 mm = 3200 mm^2
	if math.Abs(SignedArea(svgRegs[0].Outer)-3200.0) > 1e-2 {
		t.Fatalf("SVG outer area = %v, want 3200", SignedArea(svgRegs[0].Outer))
	}
}

func TestSketchImportRepairClosedSplineAndBulge(t *testing.T) {
	// Closed spline with CW points -> repaired to CCW.
	sk := &Sketch{
		ID:   "sk_sp",
		Name: "spline",
		Entities: []*Entity{
			{
				ID:     "sp1",
				Kind:   EntitySpline,
				Closed: false,
				Pts:    []Vec2{V2(0, 0), V2(0, 20), V2(20, 20), V2(20, 0), V2(0.05, 0.02)},
			},
		},
	}
	rep, report, err := RepairImportedSketch(sk, SketchImportRepairOptions{GapTolerance: 0.1})
	if err != nil {
		t.Fatalf("RepairImportedSketch spline: %v", err)
	}
	if !rep.Entities[0].Closed || report.LoopsClosed != 1 || report.LoopsReversed != 1 {
		t.Fatalf("expected closed & reversed spline, closed=%v report=%+v", rep.Entities[0].Closed, report)
	}
	if SignedArea(rep.Entities[0].Polyline()) <= 0 {
		t.Fatalf("repaired spline should be CCW")
	}

	// DXF LWPOLYLINE with bulge=1 (semicircle)
	dxfBulge := `0
SECTION
2
ENTITIES
0
LWPOLYLINE
8
0
70
1
10
0
20
0
42
0
10
20
20
0
42
1
10
20
20
20
42
0
10
0
20
20
42
1
0
EOF
`
	bSk, _, err := ImportDXFSketch(strings.NewReader(dxfBulge), SketchImportRepairOptions{})
	if err != nil {
		t.Fatalf("ImportDXFSketch bulge: %v", err)
	}
	if _, err := ExtrudeSketch(bSk, ExtrudeOptions{Depth: 5}); err != nil {
		t.Fatalf("Extrude DXF bulge stadium failed: %v", err)
	}
}
