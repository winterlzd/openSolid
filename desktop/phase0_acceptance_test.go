package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func phase0FixtureDir() string {
	return filepath.Join("testdata", "phase0")
}

func readJSONVersion(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var hdr struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &hdr); err != nil {
		t.Fatalf("parse version in %s: %v", path, err)
	}
	return hdr.Version
}

// buildPhase0Sketch3DPipeFixture constructs a part with a full 3D sketch
// (3d_line, 3d_centerline, 3d_arc, 3d_spline, 3d_point + 3D constraints)
// and a sweep along a 3D path so the document carries real 3D solid geometry.
func buildPhase0Sketch3DPipeFixture(t *testing.T) *Solid {
	t.Helper()
	s := newSolid()

	// Primary 3D path sketch used for a swept tube
	skPathSnap, err := s.BeginSketch3D()
	if err != nil {
		t.Fatalf("BeginSketch3D path: %v", err)
	}
	pathID := skPathSnap.Sketch3DID
	if _, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_line",
		Pts:  []cad.Vec3{cad.V3(0, 0, 0), cad.V3(40, 0, 0)},
	}, []Constraint3DInput{
		{Kind: string(cad.Coincident3D), A: cad.PointRef{Entity: "__new__", Point: 0}, B: cad.PointRef{Entity: "__origin__", Point: 0}},
		{Kind: string(cad.AlongX3D), Refs: []string{"__new__"}},
	}); err != nil {
		t.Fatalf("AddEntity3D path line 1: %v", err)
	}
	if _, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_line",
		Pts:  []cad.Vec3{cad.V3(40, 0, 0), cad.V3(40, 30, 20)},
	}, nil); err != nil {
		t.Fatalf("AddEntity3D path line 2: %v", err)
	}
	if _, err := s.FinishSketch3D(); err != nil {
		t.Fatalf("FinishSketch3D path: %v", err)
	}

	// Circular profile on Right plane (normal +X) centered at origin
	profSnap, err := s.BeginSketch("Right")
	if err != nil {
		t.Fatalf("BeginSketch Right: %v", err)
	}
	profID := profSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{
		Kind:   "circle",
		Pts:    []cad.Vec2{cad.V2(0, 0)},
		Radius: 4,
	}); err != nil {
		t.Fatalf("AddEntity circle profile: %v", err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatalf("FinishSketch profile: %v", err)
	}
	if _, err := s.AddFeature(FeatureInput{
		Kind:         "sweep",
		SketchID:     profID,
		PathSketchID: pathID,
		Op:           "boss",
	}); err != nil {
		t.Fatalf("AddFeature sweep along 3D sketch: %v", err)
	}

	// Reference 3D sketch exercising all 5 3D entity types and 3D constraints
	skRefSnap, err := s.BeginSketch3D()
	if err != nil {
		t.Fatalf("BeginSketch3D showcase: %v", err)
	}
	lSnap, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_line",
		Pts:  []cad.Vec3{cad.V3(0, 0, 10), cad.V3(50, 0, 10)},
	}, []Constraint3DInput{
		{Kind: string(cad.AlongX3D), Refs: []string{"__new__"}},
	})
	if err != nil {
		t.Fatalf("AddEntity3D showcase line: %v", err)
	}
	lineID := lSnap.Created
	if _, err := s.AddConstraint3D(Constraint3DInput{
		Kind:  string(cad.Distance3D),
		Refs:  []string{lineID},
		Value: 50,
	}); err != nil {
		t.Fatalf("AddConstraint3D distance: %v", err)
	}
	if _, err := s.AddEntity3D(Entity3DInput{
		Kind:         "3d_centerline",
		Pts:          []cad.Vec3{cad.V3(0, 0, 0), cad.V3(0, 40, 0)},
		Construction: true,
	}, nil); err != nil {
		t.Fatalf("AddEntity3D centerline: %v", err)
	}
	arcSnap, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_arc",
		Pts:  []cad.Vec3{cad.V3(50, 0, 10), cad.V3(60, 10, 15), cad.V3(50, 20, 20)},
	}, nil)
	if err != nil {
		t.Fatalf("AddEntity3D arc: %v", err)
	}
	if _, err := s.AddConstraint3D(Constraint3DInput{
		Kind:      string(cad.Radius3D),
		Refs:      []string{arcSnap.Created},
		Reference: true,
	}); err != nil {
		t.Fatalf("AddConstraint3D radius: %v", err)
	}
	if _, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_spline",
		Pts:  []cad.Vec3{cad.V3(50, 20, 20), cad.V3(30, 35, 30), cad.V3(10, 25, 40)},
	}, nil); err != nil {
		t.Fatalf("AddEntity3D spline: %v", err)
	}
	if _, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_point",
		Pts:  []cad.Vec3{cad.V3(10, 25, 40)},
	}, nil); err != nil {
		t.Fatalf("AddEntity3D point: %v", err)
	}
	if _, err := s.FinishSketch3D(); err != nil {
		t.Fatalf("FinishSketch3D showcase: %v", err)
	}
	_ = skRefSnap
	return s
}

// buildPhase0Sketch2DAdvFixture constructs a part exercising all Module 2 tools:
// parabola, conic, partial_ellipse, centerpoint_arc_slot, curve-aligned sketch text,
// dynamic mirror, and reusable sketch blocks (make + insert).
func buildPhase0Sketch2DAdvFixture(t *testing.T) *Solid {
	t.Helper()
	s := newSolid()

	// Base plate 120x80x8
	baseSk, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRectangle(cad.V2(-60, -40), cad.V2(60, 40)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: baseSk.Sketch.ID, Op: "boss", Depth: 8}); err != nil {
		t.Fatal(err)
	}

	// Parabola + closing chord boss on Front Z=8 plane (p=10, dx=±20 => y=5+400/40=15)
	skParab, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind: "parabola",
		Pts:  []cad.Vec2{cad.V2(-30, 15), cad.V2(-30, 5), cad.V2(-50, 15), cad.V2(-10, 15)},
	}); err != nil {
		t.Fatalf("AddEntity parabola: %v", err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind: "line",
		Pts:  []cad.Vec2{cad.V2(-10, 15), cad.V2(-50, 15)},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skParab.Sketch.ID, Op: "boss", Depth: 12}); err != nil {
		t.Fatalf("extrude parabola: %v", err)
	}

	// Conic + closing chord boss
	skConic, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind: "conic",
		Pts:  []cad.Vec2{cad.V2(5, 5), cad.V2(45, 5), cad.V2(25, 30)},
		Rho:  0.65,
	}); err != nil {
		t.Fatalf("AddEntity conic: %v", err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind: "line",
		Pts:  []cad.Vec2{cad.V2(45, 5), cad.V2(5, 5)},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skConic.Sketch.ID, Op: "boss", Depth: 12}); err != nil {
		t.Fatalf("extrude conic: %v", err)
	}

	// Partial ellipse + closing chord boss
	skPE, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind:       "partial_ellipse",
		Pts:        []cad.Vec2{cad.V2(-30, -15)},
		Rx:         18,
		Ry:         10,
		StartAngle: 0,
		EndAngle:   math.Pi,
	}); err != nil {
		t.Fatalf("AddEntity partial_ellipse: %v", err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind: "line",
		Pts:  []cad.Vec2{cad.V2(-48, -15), cad.V2(-12, -15)},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skPE.Sketch.ID, Op: "boss", Depth: 12}); err != nil {
		t.Fatalf("extrude partial_ellipse: %v", err)
	}

	// Centerpoint arc slot cut
	skCAS, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind:       "centerpoint_arc_slot",
		Pts:        []cad.Vec2{cad.V2(25, -20)},
		Radius:     16,
		StartAngle: 0,
		EndAngle:   math.Pi * 0.65,
		Width:      6,
	}); err != nil {
		t.Fatalf("AddEntity centerpoint_arc_slot: %v", err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skCAS.Sketch.ID, Op: "cut", Depth: 10, Through: true}); err != nil {
		t.Fatalf("cut centerpoint_arc_slot: %v", err)
	}

	// Layout sketch with curve-aligned text, dynamic mirror, and reusable sketch blocks
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	guideSnap, err := s.AddEntity(EntityInput{
		Kind:         "arc",
		Pts:          []cad.Vec2{cad.V2(0, -10), cad.V2(-20, 30), cad.V2(20, 30)},
		CW:           true,
		Construction: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddOrUpdateSketchText(SketchTextInput{
		Text:    "OS-P0",
		Pos:     cad.V2(-18, 25),
		Height:  7,
		Spacing: 1.15,
		Bold:    true,
		Italic:  true,
		CurveID: guideSnap.Created,
	}); err != nil {
		t.Fatalf("AddOrUpdateSketchText: %v", err)
	}
	c1Snap, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(-50, 30)}, Radius: 3.5})
	if err != nil {
		t.Fatal(err)
	}
	mkSnap, err := s.SketchBlockOp(SketchBlockInput{
		Action:    "make",
		Name:      "MountHoleBlock",
		EntityIDs: []string{c1Snap.Created},
		Insertion: cad.V2(-50, 30),
	})
	if err != nil {
		t.Fatalf("SketchBlockOp make: %v", err)
	}
	blkID := mkSnap.SketchBlocks[0].ID
	if _, err := s.SketchBlockOp(SketchBlockInput{
		Action:    "insert",
		BlockID:   blkID,
		Insertion: cad.V2(50, 30),
		Scale:     1.0,
	}); err != nil {
		t.Fatalf("SketchBlockOp insert: %v", err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	return s
}

// buildPhase0WeldmentFixture constructs a v17 weldment frame with 2D+3D structural
// members, end cap, and auto-grouped cut list.
func buildPhase0WeldmentFixture(t *testing.T) *Solid {
	t.Helper()
	s := newSolid()
	skSnap, err := s.BeginSketch("Top")
	if err != nil {
		t.Fatal(err)
	}
	skID := skSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(300, 200)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddStructuralMember(StructuralMemberInput{
		SketchID:        skID,
		Standard:        "ISO",
		ProfileType:     "square_tube",
		ProfileSize:     "40×40×3",
		CornerTreatment: "end_miter",
		WeldGap:         1.0,
		Material:        "Q235B",
	}); err != nil {
		t.Fatalf("AddStructuralMember 2D frame: %v", err)
	}

	// Vertical 3D structural leg
	sk3Snap, err := s.BeginSketch3D()
	if err != nil {
		t.Fatal(err)
	}
	sk3ID := sk3Snap.Sketch3DID
	if _, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_line",
		Pts:  []cad.Vec3{cad.V3(0, 0, 0), cad.V3(0, -160, 0)},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch3D(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddStructuralMember(StructuralMemberInput{
		SketchID:    sk3ID,
		Standard:    "ISO",
		ProfileType: "square_tube",
		ProfileSize: "40×40×3",
		Material:    "Q235B",
	}); err != nil {
		t.Fatalf("AddStructuralMember 3D leg: %v", err)
	}
	if _, err := s.AddEndCap(EndCapInput{
		CapBodyIdx:         4,
		CapEnd:             "end",
		CapDirection:       "outward",
		Thickness:          5,
		CornerTreatmentCap: "chamfer",
		CornerSize:         3,
	}); err != nil {
		t.Fatalf("AddEndCap: %v", err)
	}
	return s
}

// buildPhase0AssemblyFixture constructs a v5 assembly combining:
// - Module 4: stacked plates + limitDistance mate (v5) + hole_series + extrude_cut
// - Module 5: ISO/GB standard fasteners (hex_bolt, socket_cap_screw, hex_nut, plain_washer, ball_bearing)
func buildPhase0AssemblyFixture(t *testing.T) *Solid {
	t.Helper()
	s := newSolid()
	_, _ = buildPlateInActivePart(t, s, 12)
	plateDocID := s.State().DocID

	if _, err := s.CreateAssemblyFromOpenParts([]string{plateDocID}); err != nil {
		t.Fatalf("CreateAssemblyFromOpenParts: %v", err)
	}
	// Rename plate 1 & insert stacked plate 2 at Z=12
	snap, err := s.InsertComponent(InsertComponentInput{
		SourceDocID: plateDocID,
		Name:        "上盖板",
		Pos:         cad.V3(0, 0, 12),
		HasPos:      true,
	})
	if err != nil {
		t.Fatalf("InsertComponent plate 2: %v", err)
	}
	plate1ID := snap.Assembly.Components[0].ID
	plate2ID := snap.Created

	// Add a limitDistance mate between plate1 and plate2 so .osa writes at Version 5
	faceRef := func(compID string, normal cad.Vec3) cad.MateRef {
		f := findFaceGroup(t, findComp(t, snap, compID).Bodies, func(fg FaceGroupView) bool {
			return fg.Planar && fg.Normal.Dot(normal) > 0.99
		})
		return cad.MateRef{ComponentID: compID, RefKind: "face", TopoID: cad.TopoID(f.TopoID)}
	}
	minD, maxD := 5.0, 30.0
	if _, err := s.AddMate(MateInput{
		Kind:      "limitDistance",
		Alignment: "aligned",
		Flip:      true,
		Min:       &minD,
		Max:       &maxD,
		RefA:      faceRef(plate1ID, cad.V3(0, 0, -1)),
		RefB:      faceRef(plate2ID, cad.V3(0, 0, -1)),
	}); err != nil {
		t.Fatalf("AddMate limitDistance: %v", err)
	}

	// Module 4: Assembly Hole Series + Assembly Extruded Cut
	if _, err := s.AddAssemblyFeature(AssemblyFeatureInput{
		Kind:          "hole_series",
		Name:          "装配体联接孔系",
		StandardPlane: "Front",
		PlaneOrigin:   cad.V3(0, 0, 24),
		HoleCenters:   []cad.Vec2{cad.V2(25, 0), cad.V2(-25, 0)},
		HoleDiameter:  9,
		Depth:         30,
		Through:       true,
		Reverse:       true,
		AutoSelect:    true,
	}); err != nil {
		t.Fatalf("AddAssemblyFeature hole_series: %v", err)
	}
	if _, err := s.AddAssemblyFeature(AssemblyFeatureInput{
		Kind:          "extrude_cut",
		Name:          "装配体定位槽切除",
		StandardPlane: "Front",
		PlaneOrigin:   cad.V3(0, 0, 24),
		ProfileKind:   "rect",
		Center:        cad.V2(0, 22),
		Width:         24,
		Height:        10,
		Depth:         30,
		Through:       true,
		Reverse:       true,
		ScopeCompIDs:  []string{plate1ID, plate2ID},
	}); err != nil {
		t.Fatalf("AddAssemblyFeature extrude_cut: %v", err)
	}

	// Module 5: ISO/GB Toolbox Standard Fasteners & Bearing
	toolboxSpecs := []InsertToolboxInput{
		{Spec: cad.ToolboxSpec{Kind: cad.ToolboxHexBolt, Standard: "GB/T 5782 / ISO 4014", Size: "M8", Length: 30}, Pos: cad.V3(25, 0, 24), HasPos: true},
		{Spec: cad.ToolboxSpec{Kind: cad.ToolboxSocketCapScrew, Standard: "ISO 4762 / GB/T 70.1", Size: "M6", Length: 25}, Pos: cad.V3(-25, 0, 24), HasPos: true},
		{Spec: cad.ToolboxSpec{Kind: cad.ToolboxHexNut, Standard: "ISO 4032 / GB/T 6170", Size: "M8"}, Pos: cad.V3(25, 0, -6), HasPos: true},
		{Spec: cad.ToolboxSpec{Kind: cad.ToolboxPlainWasher, Standard: "ISO 7089 / GB/T 97.1", Size: "M8"}, Pos: cad.V3(25, 0, 24), HasPos: true},
		{Spec: cad.ToolboxSpec{Kind: cad.ToolboxBallBearing, Standard: "ISO 15 / GB/T 276", Size: "6204"}, Pos: cad.V3(80, 0, 6), HasPos: true},
	}
	for _, tb := range toolboxSpecs {
		if _, err := s.InsertToolboxComponent(tb); err != nil {
			t.Fatalf("InsertToolboxComponent %s: %v", tb.Spec.Kind, err)
		}
	}
	return s
}

// findBindableControlPoint probes projected lines and circles across standard views
// to locate a valid sheet coordinate for attaching a surface finish control.
func findBindableControlPoint(t *testing.T, s *Solid, snap Snapshot, preferViewID string) (string, cad.Vec2) {
	t.Helper()
	views := make([]DrawingViewSummary, 0, len(snap.Drawing.Views))
	for _, dv := range snap.Drawing.Views {
		if dv.View.ID == preferViewID {
			views = append([]DrawingViewSummary{dv}, views...)
		} else if dv.View.Kind != "section" && dv.View.Kind != "detail" && dv.View.Kind != "auxiliary" {
			views = append(views, dv)
		}
	}
	for _, dv := range views {
		var cands []cad.Vec2
		for _, c := range dv.Projected.Circles {
			cands = append(cands, c.Center.Add(cad.V2(c.Radius, 0)))
		}
		for _, l := range dv.Projected.VisibleLines {
			mid := l.A.Add(l.B).Scale(0.5)
			cands = append(cands, mid, dv.View.Pos.Add(mid))
		}
		for _, pt := range cands {
			ptCopy := pt
			if _, err := s.PreviewDrawingControl(cad.ControlEdit{
				Action: "probe",
				ViewID: dv.View.ID,
				Anchor: &ptCopy,
			}, snap.DocID, snap.Revision); err == nil {
				return dv.View.ID, ptCopy
			}
		}
	}
	t.Fatalf("no bindable control edge found in drawing")
	return "", cad.Vec2{}
}

// buildPhase0DrawingAdvViewsFixture constructs a v10 .osdrw covering auxiliary,
// break, crop, broken-out section, alternate position, tangent edges, hatches,
// ordinate/chamfer dims, welds, hole callouts, centerlines, hole/revision tables,
// and a surface finish control (which bumps .osdrw to v10).
func buildPhase0DrawingAdvViewsFixture(t *testing.T) *Solid {
	t.Helper()
	s, _, drwSnap, frontViewID := buildDrilledPlateForDrawing(t)

	var topViewID, rightViewID string
	for _, v := range drwSnap.Drawing.Views {
		switch v.View.Orientation {
		case "top":
			topViewID = v.View.ID
		case "right":
			rightViewID = v.View.ID
		}
	}
	if topViewID == "" {
		topViewID = frontViewID
	}
	if rightViewID == "" {
		rightViewID = frontViewID
	}

	if _, err := s.AddAuxiliaryView(frontViewID, cad.AuxiliarySpec{
		Start: cad.V2(70, 140),
		End:   cad.V2(110, 175),
		Label: "A",
	}, cad.V2(310, 210), 1.0); err != nil {
		t.Fatalf("AddAuxiliaryView: %v", err)
	}
	if _, err := s.SetDrawingViewBreak(topViewID, cad.BreakSpec{
		Style: "zigzag",
		Gap:   5,
		Cuts:  []cad.BreakCut{{Axis: "x", From: -12, To: 12}},
	}); err != nil {
		t.Fatalf("SetDrawingViewBreak: %v", err)
	}
	if _, err := s.SetDrawingViewCrop(rightViewID, cad.CropSpec{
		Shape:  "circle",
		Center: cad.V2(0, 0),
		Radius: 18,
	}); err != nil {
		t.Fatalf("SetDrawingViewCrop: %v", err)
	}
	if _, err := s.AddBrokenOutSection(frontViewID, cad.BrokenOutSpec{
		Depth:  8,
		Spline: true,
		Points: []cad.Vec2{cad.V2(-14, -14), cad.V2(14, -14), cad.V2(14, 14), cad.V2(-14, 14)},
	}); err != nil {
		t.Fatalf("AddBrokenOutSection: %v", err)
	}
	if _, err := s.AddAlternatePositionView(frontViewID, cad.AltPositionSpec{
		Name:   "工作行程位置",
		Offset: cad.V3(20, 0, 0),
	}); err != nil {
		t.Fatalf("AddAlternatePositionView: %v", err)
	}
	if _, err := s.SetDrawingViewTangentEdges(frontViewID, "phantom"); err != nil {
		t.Fatalf("SetDrawingViewTangentEdges: %v", err)
	}
	if _, err := s.AddDrawingHatch(cad.DrawingHatch{
		ViewID:   frontViewID,
		Pattern:  "steel",
		Boundary: [][]cad.Vec2{{cad.V2(20, 20), cad.V2(45, 20), cad.V2(45, 38), cad.V2(20, 38)}},
	}); err != nil {
		t.Fatalf("AddDrawingHatch: %v", err)
	}
	if _, err := s.AddDrawingOrdinateDim(cad.DrawingOrdinateDim{
		ViewID: frontViewID,
		Axis:   "horizontal",
		Origin: cad.V2(40, 40),
		Points: []cad.Vec2{cad.V2(60, 40), cad.V2(90, 40)},
	}); err != nil {
		t.Fatalf("AddDrawingOrdinateDim: %v", err)
	}
	if _, err := s.AddDrawingChamferDim(cad.DrawingChamferDim{
		ViewID: frontViewID, Distance: 2, Angle: 45,
		P1: cad.V2(80, 80), P2: cad.V2(82, 82), TextPos: cad.V2(95, 95),
	}); err != nil {
		t.Fatalf("AddDrawingChamferDim: %v", err)
	}
	if _, err := s.AddDrawingWeld(cad.DrawingWeld{
		WeldType: "fillet", Size: "5", Anchor: cad.V2(115, 110),
	}); err != nil {
		t.Fatalf("AddDrawingWeld: %v", err)
	}
	if _, err := s.AddDrawingHoleCallout(cad.DrawingHoleCallout{
		ViewID: frontViewID, Diameter: 10, Through: true, Count: 1,
		Anchor: cad.V2(120, 120), TextPos: cad.V2(150, 145),
	}); err != nil {
		t.Fatalf("AddDrawingHoleCallout: %v", err)
	}
	if _, err := s.AddDrawingCenterline(cad.DrawingCenterline{
		ViewID: frontViewID, P1: cad.V2(100, 80), P2: cad.V2(100, 140),
	}); err != nil {
		t.Fatalf("AddDrawingCenterline: %v", err)
	}
	if _, err := s.AutoDrawingCenterlines(frontViewID); err != nil {
		t.Fatalf("AutoDrawingCenterlines: %v", err)
	}
	if _, err := s.AddDrawingHoleTable(frontViewID, cad.V2(0, 0), cad.V2(260, 195), "A"); err != nil {
		t.Fatalf("AddDrawingHoleTable: %v", err)
	}
	rtSnap, err := s.AddDrawingRevisionTable(cad.V2(260, 270))
	if err != nil {
		t.Fatalf("AddDrawingRevisionTable: %v", err)
	}
	if _, err := s.AddDrawingRevisionRow(rtSnap.Created, cad.RevisionTableRow{
		Description: "Phase 0 初始发布",
		Approved:    "QA",
	}); err != nil {
		t.Fatalf("AddDrawingRevisionRow: %v", err)
	}

	// Add surface finish control so .osdrw serializes at its minimum version 10
	cur := s.State()
	ctrlViewID, pt := findBindableControlPoint(t, s, cur, frontViewID)
	pos := pt.Add(cad.V2(25, 25))
	lo := 0.8
	if _, err := s.ApplyDrawingControl(cad.ControlEdit{
		Action: "set",
		ViewID: ctrlViewID,
		Anchor: &pt,
		Pos:    &pos,
		Finish: &cad.FinishSpec{
			Removal:   "required",
			Value:     1.6,
			Lower:     &lo,
			Parameter: "Ra",
			Precision: 1,
		},
	}, cur.DocID, cur.Revision); err != nil {
		t.Fatalf("ApplyDrawingControl finish: %v", err)
	}
	return s
}

// buildPhase0DrawingWeldmentCutListFixture constructs a v10 weldment engineering
// drawing with a CutListTable, AuxiliaryView, Weld symbol, RevisionTable, and FinishSpec.
func buildPhase0DrawingWeldmentCutListFixture(t *testing.T) *Solid {
	t.Helper()
	s := buildPhase0WeldmentFixture(t)
	partID := s.State().DocID
	drwSnap, err := s.CreateDrawingFromDoc(partID, "A3", true)
	if err != nil {
		t.Fatalf("CreateDrawingFromDoc weldment: %v", err)
	}
	viewID := drwSnap.Drawing.Views[0].View.ID
	if _, err := s.AddDrawingCutListTable(viewID, cad.V2(235, 220)); err != nil {
		t.Fatalf("AddDrawingCutListTable: %v", err)
	}
	if _, err := s.AddAuxiliaryView(viewID, cad.AuxiliarySpec{
		Start: cad.V2(70, 120),
		End:   cad.V2(120, 150),
		Label: "A",
	}, cad.V2(310, 190), 1.0); err != nil {
		t.Fatalf("AddAuxiliaryView weldment: %v", err)
	}
	if _, err := s.AddDrawingWeld(cad.DrawingWeld{
		WeldType: "fillet", Size: "4", AllAround: true, Anchor: cad.V2(110, 120),
	}); err != nil {
		t.Fatalf("AddDrawingWeld: %v", err)
	}
	rtSnap, err := s.AddDrawingRevisionTable(cad.V2(235, 270))
	if err != nil {
		t.Fatalf("AddDrawingRevisionTable: %v", err)
	}
	if _, err := s.AddDrawingRevisionRow(rtSnap.Created, cad.RevisionTableRow{
		Description: "焊件结构与切割清单发布",
		Approved:    "QA",
	}); err != nil {
		t.Fatalf("AddDrawingRevisionRow: %v", err)
	}

	cur := s.State()
	ctrlViewID, pt := findBindableControlPoint(t, s, cur, viewID)
	pos := pt.Add(cad.V2(20, 20))
	if _, err := s.ApplyDrawingControl(cad.ControlEdit{
		Action: "set",
		ViewID: ctrlViewID,
		Anchor: &pt,
		Pos:    &pos,
		Finish: &cad.FinishSpec{
			Removal:   "required",
			Value:     3.2,
			Parameter: "Ra",
			Precision: 1,
		},
	}, cur.DocID, cur.Revision); err != nil {
		t.Fatalf("ApplyDrawingControl finish on weldment drawing: %v", err)
	}
	return s
}

func TestPhase0GenerateFixturesWhenRequested(t *testing.T) {
	if os.Getenv("OPEN_SOLID_WRITE_PHASE0_FIXTURES") != "1" {
		t.Skip("set OPEN_SOLID_WRITE_PHASE0_FIXTURES=1 to regenerate testdata/phase0 fixtures")
	}
	dir := phase0FixtureDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtures := []struct {
		name  string
		build func(*testing.T) *Solid
	}{
		{"sketch3d-pipe-frame.osd", buildPhase0Sketch3DPipeFixture},
		{"sketch2d-adv-plate.osd", buildPhase0Sketch2DAdvFixture},
		{"weldment-frame.osd", buildPhase0WeldmentFixture},
		{"assembly-cut-fasteners.osa", buildPhase0AssemblyFixture},
		{"drawing-adv-views.osdrw", buildPhase0DrawingAdvViewsFixture},
		{"drawing-weldment-cutlist.osdrw", buildPhase0DrawingWeldmentCutListFixture},
	}
	for _, fx := range fixtures {
		s := fx.build(t)
		dst := filepath.Join(dir, fx.name)
		if err := s.SavePath(dst); err != nil {
			t.Fatalf("SavePath %s: %v", dst, err)
		}
	}
}

func TestPhase0LoadFixturesAndVerifyAllSixModules(t *testing.T) {
	dir := phase0FixtureDir()

	// 1) Module 1: 3D Sketch fixture
	{
		path := filepath.Join(dir, "sketch3d-pipe-frame.osd")
		s := newSolid()
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatalf("OpenPath %s: %v", path, err)
		}
		if len(snap.Sketches3D) < 2 {
			t.Fatalf("expected >=2 3D sketches, got %d", len(snap.Sketches3D))
		}
		seenKinds := map[cad.Entity3DKind]bool{}
		totalCons := 0
		for _, sk3 := range snap.Sketches3D {
			for _, e := range sk3.Entities {
				seenKinds[e.Kind] = true
			}
			totalCons += len(sk3.Constraints)
		}
		for _, want := range []cad.Entity3DKind{
			cad.Entity3DLine, cad.Entity3DCenterline, cad.Entity3DArc, cad.Entity3DSpline, cad.Entity3DPoint,
		} {
			if !seenKinds[want] {
				t.Fatalf("missing 3D entity kind %q in %s", want, path)
			}
		}
		if totalCons < 3 {
			t.Fatalf("expected >=3 3D constraints, got %d", totalCons)
		}
		if snap.Volume <= 100 {
			t.Fatalf("expected positive swept solid volume from 3D path, got %v", snap.Volume)
		}
	}

	// 2) Module 2: 2D Conic / Parabola / Partial Ellipse / Text / Sketch Blocks fixture
	{
		path := filepath.Join(dir, "sketch2d-adv-plate.osd")
		s := newSolid()
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatalf("OpenPath %s: %v", path, err)
		}
		seenKinds := map[cad.EntityKind]bool{}
		var totalBlockInsts int
		var sawCurvedText bool
		for _, sk := range snap.Sketches {
			for _, e := range sk.Entities {
				seenKinds[e.Kind] = true
				if e.Kind == cad.EntityText && e.TextCurveID != "" && e.TextBold && e.TextItalic {
					sawCurvedText = true
				}
			}
			totalBlockInsts += len(sk.BlockInstances)
		}
		for _, want := range []cad.EntityKind{
			cad.EntityParabola, cad.EntityConic, cad.EntityPartialEllipse, cad.EntityCenterpointArcSlot, cad.EntityText,
		} {
			if !seenKinds[want] {
				t.Fatalf("missing 2D advanced entity kind %q in %s", want, path)
			}
		}
		if !sawCurvedText {
			t.Fatalf("expected curve-aligned bold/italic sketch text in %s", path)
		}
		if len(snap.SketchBlocks) < 1 || totalBlockInsts < 2 {
			t.Fatalf("expected >=1 block def and >=2 instances, got defs=%d insts=%d", len(snap.SketchBlocks), totalBlockInsts)
		}
		if snap.Volume <= 1000 {
			t.Fatalf("expected positive solid volume in %s, got %v", path, snap.Volume)
		}
	}

	// 3) Module 3: Weldment Structural Members + Cut List (.osd v17)
	{
		path := filepath.Join(dir, "weldment-frame.osd")
		if v := readJSONVersion(t, path); v != 17 {
			t.Fatalf("%s version = %d, want 17", path, v)
		}
		s := newSolid()
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatalf("OpenPath %s: %v", path, err)
		}
		if snap.Weldment == nil || len(snap.Weldment.Members) < 5 {
			t.Fatalf("expected >=5 weldment members, got %+v", snap.Weldment)
		}
		if len(snap.Weldment.CutList.Items) < 3 {
			t.Fatalf("expected >=3 grouped cut list items, got %d", len(snap.Weldment.CutList.Items))
		}
		if len(snap.Bodies) < 6 || snap.Volume <= 1000 {
			t.Fatalf("expected >=6 weldment bodies and positive volume, got bodies=%d vol=%v", len(snap.Bodies), snap.Volume)
		}
	}

	// 4 & 5) Modules 4 & 5: Assembly Cut & Hole Series + ISO/GB Fasteners (.osa v5)
	{
		path := filepath.Join(dir, "assembly-cut-fasteners.osa")
		const fixtureVersion = 5 // limit mates, no custom drill points
		if v := readJSONVersion(t, path); v != fixtureVersion {
			t.Fatalf("%s version = %d, want %d", path, v, fixtureVersion)
		}
		s := newSolid()
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatalf("OpenPath %s: %v", path, err)
		}
		if snap.Assembly == nil || len(snap.Assembly.Components) < 7 {
			t.Fatalf("expected >=7 assembly components (2 plates + 5 toolbox), got %+v", snap.Assembly)
		}
		if len(snap.Assembly.Features) < 2 {
			t.Fatalf("expected >=2 assembly features (hole_series + extrude_cut), got %d", len(snap.Assembly.Features))
		}
		hasCut, hasHoleSeries := false, false
		for _, af := range snap.Assembly.Features {
			if af.Kind == cad.AsmFeatExtrudeCut && af.Error == "" {
				hasCut = true
			}
			if af.Kind == cad.AsmFeatHoleSeries && af.Error == "" {
				hasHoleSeries = true
			}
		}
		if !hasCut || !hasHoleSeries {
			t.Fatalf("expected valid extrude_cut (%v) and hole_series (%v)", hasCut, hasHoleSeries)
		}
		seenToolbox := map[cad.ToolboxKind]bool{}
		for _, c := range snap.Assembly.Components {
			if c.ToolboxSpec != nil {
				seenToolbox[c.ToolboxSpec.Kind] = true
			}
		}
		for _, want := range []cad.ToolboxKind{
			cad.ToolboxHexBolt, cad.ToolboxSocketCapScrew, cad.ToolboxHexNut, cad.ToolboxPlainWasher, cad.ToolboxBallBearing,
		} {
			if !seenToolbox[want] {
				t.Fatalf("missing toolbox fastener kind %q in %s", want, path)
			}
		}
	}

	// The original fixtures use surface finishes but no cached sheet imagery.
	const fixtureDrawingVersion = 10
	// 6a) Module 6: Advanced Drawing Views & Detailing (.osdrw v10)
	{
		path := filepath.Join(dir, "drawing-adv-views.osdrw")
		if v := readJSONVersion(t, path); v != fixtureDrawingVersion {
			t.Fatalf("%s version = %d, want %d", path, v, fixtureDrawingVersion)
		}
		s := newSolid()
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatalf("OpenPath %s: %v", path, err)
		}
		drw := snap.Drawing
		if drw == nil {
			t.Fatalf("expected drawing snapshot for %s", path)
		}
		var hasAux, hasBreak, hasCrop, hasBrokenOut, hasAltPos, hasPhantom bool
		for _, dv := range drw.Views {
			if dv.View.Kind == "auxiliary" {
				hasAux = true
			}
			if dv.View.Ext != nil {
				if dv.View.Ext.Break != nil {
					hasBreak = true
				}
				if dv.View.Ext.Crop != nil {
					hasCrop = true
				}
				if len(dv.View.Ext.BrokenOut) > 0 {
					hasBrokenOut = true
				}
				if len(dv.View.Ext.AltPositions) > 0 {
					hasAltPos = true
				}
				if dv.View.Ext.TangentEdges == "phantom" {
					hasPhantom = true
				}
			}
		}
		if !hasAux || !hasBreak || !hasCrop || !hasBrokenOut || !hasAltPos || !hasPhantom {
			t.Fatalf("missing advanced view features in %s: aux=%v break=%v crop=%v bos=%v alt=%v phantom=%v",
				path, hasAux, hasBreak, hasCrop, hasBrokenOut, hasAltPos, hasPhantom)
		}
		if len(drw.Welds) == 0 || len(drw.HoleCallouts) == 0 || len(drw.HoleTables) == 0 || len(drw.RevisionTables) == 0 ||
			len(drw.Hatches) == 0 || len(drw.OrdinateDims) == 0 || len(drw.ChamferDims) == 0 || len(drw.Controls) == 0 {
			t.Fatalf("missing detailing annotations/tables in %s", path)
		}
	}

	// 6b) Module 6+3: Weldment Drawing Cut List Table (.osdrw v10)
	{
		path := filepath.Join(dir, "drawing-weldment-cutlist.osdrw")
		if v := readJSONVersion(t, path); v != fixtureDrawingVersion {
			t.Fatalf("%s version = %d, want %d", path, v, fixtureDrawingVersion)
		}
		s := newSolid()
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatalf("OpenPath %s: %v", path, err)
		}
		if snap.Drawing == nil || len(snap.Drawing.CutListTables) != 1 || len(snap.Drawing.CutListTables[0].Rows) < 3 {
			t.Fatalf("expected cut list table with >=3 rows in %s, got %+v", path, snap.Drawing)
		}
	}
}

func TestPhase0CreateUndoRedoAndErrorRollbackAllModules(t *testing.T) {
	// --- Module 1: 3D Sketch ---
	t.Run("Sketch3D_UndoRedoRollback", func(t *testing.T) {
		s := newSolid()
		if _, err := s.BeginSketch3D(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddEntity3D(Entity3DInput{Kind: "3d_line", Pts: []cad.Vec3{cad.V3(0, 0, 0), cad.V3(25, 0, 0)}}, nil); err != nil {
			t.Fatal(err)
		}
		// Invalid inputs must fail without polluting undo or entities
		undoBefore := len(s.ws.activeTab().undo)
		entBefore := len(s.State().Sketch3D.Entities)
		if _, err := s.AddEntity3D(Entity3DInput{Kind: "unknown_3d", Pts: []cad.Vec3{cad.V3(0, 0, 0)}}, nil); err == nil {
			t.Fatalf("expected error for unknown 3D entity kind")
		}
		if _, err := s.AddEntity3D(Entity3DInput{Kind: "3d_arc", Pts: []cad.Vec3{cad.V3(0, 0, 0)}}, nil); err == nil {
			t.Fatalf("expected error for 3d_arc with 1 pt")
		}
		if _, err := s.AddConstraint3D(Constraint3DInput{Kind: string(cad.Distance3D), Refs: []string{s.State().Sketch3D.Entities[0].ID}, Value: -10}); err == nil {
			t.Fatalf("expected error for negative 3D distance")
		}
		if len(s.ws.activeTab().undo) != undoBefore || len(s.State().Sketch3D.Entities) != entBefore {
			t.Fatalf("invalid 3D sketch input mutated state/undo")
		}
		if _, err := s.FinishSketch3D(); err != nil {
			t.Fatal(err)
		}
		if len(s.Undo().Sketches3D) != 0 {
			t.Fatalf("Undo FinishSketch3D failed")
		}
		if len(s.Redo().Sketches3D) != 1 {
			t.Fatalf("Redo FinishSketch3D failed")
		}
	})

	// --- Module 2: 2D Conic / Parabola / Partial Ellipse / Text / Sketch Blocks ---
	t.Run("Sketch2DAdv_UndoRedoRollback", func(t *testing.T) {
		s := newSolid()
		if _, err := s.BeginSketch("Front"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddEntity(EntityInput{Kind: "parabola", Pts: []cad.Vec2{cad.V2(0, 10), cad.V2(0, 0), cad.V2(-15, 10), cad.V2(15, 10)}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddEntity(EntityInput{Kind: "conic", Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(30, 0), cad.V2(15, 20)}, Rho: 0.6}); err != nil {
			t.Fatal(err)
		}
		peSnap, err := s.AddEntity(EntityInput{Kind: "partial_ellipse", Pts: []cad.Vec2{cad.V2(40, 0)}, Rx: 20, Ry: 10, StartAngle: 0, EndAngle: math.Pi})
		if err != nil {
			t.Fatal(err)
		}
		undoBefore := len(s.ws.activeTab().undo)
		entBefore := len(s.State().Sketch.Entities)
		// Invalid inputs must fail without mutating sketch or pushing undo
		if _, err := s.AddEntity(EntityInput{Kind: "parabola", Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(1, 1)}}); err == nil {
			t.Fatalf("expected error for 2-pt parabola")
		}
		if _, err := s.AddEntity(EntityInput{Kind: "conic", Pts: []cad.Vec2{cad.V2(0, 0)}}); err == nil {
			t.Fatalf("expected error for 1-pt conic")
		}
		if _, err := s.AddEntity(EntityInput{Kind: "partial_ellipse", Pts: []cad.Vec2{cad.V2(0, 0)}, Rx: 0, Ry: 10}); err == nil {
			t.Fatalf("expected error for zero Rx partial_ellipse")
		}
		if _, err := s.AddOrUpdateSketchText(SketchTextInput{Text: "   "}); err == nil {
			t.Fatalf("expected error for blank sketch text")
		}
		if _, err := s.SketchBlockOp(SketchBlockInput{Action: "make", Name: "Empty", EntityIDs: nil}); err == nil {
			t.Fatalf("expected error for empty block make")
		}
		if len(s.ws.activeTab().undo) != undoBefore || len(s.State().Sketch.Entities) != entBefore {
			t.Fatalf("invalid 2D adv sketch input polluted state/undo")
		}
		// Make block -> Undo -> Redo
		mkSnap, err := s.SketchBlockOp(SketchBlockInput{
			Action: "make", Name: "EllipBlock", EntityIDs: []string{peSnap.Created}, Insertion: cad.V2(40, 0),
		})
		if err != nil || len(mkSnap.SketchBlocks) != 1 {
			t.Fatalf("SketchBlockOp make: err=%v blocks=%d", err, len(mkSnap.SketchBlocks))
		}
		if len(s.Undo().SketchBlocks) != 0 {
			t.Fatalf("Undo SketchBlockOp make failed")
		}
		if len(s.Redo().SketchBlocks) != 1 {
			t.Fatalf("Redo SketchBlockOp make failed")
		}
	})

	// --- Module 3: Weldment Structural Members + Cut List ---
	t.Run("Weldment_UndoRedoRollback", func(t *testing.T) {
		s := newSolid()
		skSnap, err := s.BeginSketch("Top")
		if err != nil {
			t.Fatal(err)
		}
		skID := skSnap.Sketch.ID
		if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(200, 120)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FinishSketch(); err != nil {
			t.Fatal(err)
		}
		undoBefore := len(s.ws.activeTab().undo)
		if _, err := s.AddStructuralMember(StructuralMemberInput{SketchID: skID, Standard: "ISO", ProfileType: "square_tube", ProfileSize: "999×999×9"}); err == nil {
			t.Fatalf("expected error for unsupported structural profile")
		}
		if _, err := s.AddWeldmentTrim(WeldmentTrimInput{TrimType: "end_trim", TargetBodyIdxs: []int{0}}); err == nil {
			t.Fatalf("expected error for weldment trim missing tool boundary")
		}
		if len(s.ws.activeTab().undo) != undoBefore || len(s.State().Bodies) != 0 {
			t.Fatalf("invalid weldment input polluted undo/bodies")
		}
		smSnap, err := s.AddStructuralMember(StructuralMemberInput{
			SketchID: skID, Standard: "ISO", ProfileType: "square_tube", ProfileSize: "40×40×3", CornerTreatment: "end_miter",
		})
		if err != nil || len(smSnap.Bodies) != 4 || smSnap.Weldment == nil || len(smSnap.Weldment.CutList.Items) != 2 {
			t.Fatalf("AddStructuralMember failed: err=%v bodies=%d weldment=%+v", err, len(smSnap.Bodies), smSnap.Weldment)
		}
		uSnap := s.Undo()
		if len(uSnap.Bodies) != 0 {
			t.Fatalf("Undo AddStructuralMember expected 0 bodies, got %d", len(uSnap.Bodies))
		}
		rSnap := s.Redo()
		if len(rSnap.Bodies) != 4 || len(rSnap.Weldment.CutList.Items) != 2 {
			t.Fatalf("Redo AddStructuralMember failed")
		}
	})

	// --- Modules 4 & 5: Assembly Cut / Hole Series & ISO/GB Fasteners ---
	t.Run("AssemblyFeaturesAndToolbox_UndoRedoRollback", func(t *testing.T) {
		s := newSolid()
		_, _ = buildPlateInActivePart(t, s, 12)
		plateDocID := s.State().DocID
		asmSnap, err := s.CreateAssemblyFromOpenParts([]string{plateDocID})
		if err != nil {
			t.Fatal(err)
		}
		vol0 := asmSnap.Volume
		undoBefore := len(s.ws.activeTab().undo)

		// Invalid toolbox + invalid assembly feature must roll back cleanly
		if _, err := s.InsertToolboxComponent(InsertToolboxInput{Spec: cad.ToolboxSpec{Kind: "bad_fastener", Size: "M99"}}); err == nil {
			t.Fatalf("expected error for invalid toolbox spec")
		}
		if _, err := s.AddAssemblyFeature(AssemblyFeatureInput{Kind: "bad_asm_feat"}); err == nil {
			t.Fatalf("expected error for invalid assembly feature kind")
		}
		if _, err := s.AddAssemblyFeature(AssemblyFeatureInput{
			Kind: "hole_series", StandardPlane: "Front", HoleCenters: []cad.Vec2{cad.V2(0, 0)}, HoleDiameter: 0, Depth: 20,
		}); err == nil {
			t.Fatalf("expected error for zero diameter hole_series")
		}
		if len(s.ws.activeTab().undo) != undoBefore || len(s.State().Assembly.Components) != 1 || len(s.State().Assembly.Features) != 0 {
			t.Fatalf("invalid assembly op polluted state/undo")
		}

		// Valid assembly cut -> Undo -> Redo (offset from center Ø20 hole so full rect material is removed)
		cutSnap, err := s.AddAssemblyFeature(AssemblyFeatureInput{
			Kind: "extrude_cut", StandardPlane: "Front", PlaneOrigin: cad.V3(0, 0, 12),
			ProfileKind: "rect", Center: cad.V2(25, 0), Width: 20, Height: 10, Depth: 20, Through: true, Reverse: true, AutoSelect: true,
		})
		if err != nil || cutSnap.Volume >= vol0-500 {
			t.Fatalf("AddAssemblyFeature extrude_cut failed: err=%v vol=%v vs %v", err, cutSnap.Volume, vol0)
		}
		if math.Abs(s.Undo().Volume-vol0) > 5 {
			t.Fatalf("Undo extrude_cut did not restore volume")
		}
		if s.Redo().Volume >= vol0-500 {
			t.Fatalf("Redo extrude_cut did not restore cut")
		}

		// Valid ISO/GB Toolbox fastener insertion -> Undo -> Redo
		boltSnap, err := s.InsertToolboxComponent(InsertToolboxInput{
			Spec: cad.ToolboxSpec{Kind: cad.ToolboxHexBolt, Standard: "GB/T 5782 / ISO 4014", Size: "M8", Length: 30},
			Pos:  cad.V3(0, 0, 20), HasPos: true,
		})
		if err != nil || len(boltSnap.Assembly.Components) != 2 {
			t.Fatalf("InsertToolboxComponent failed: err=%v comps=%d", err, len(boltSnap.Assembly.Components))
		}
		if len(s.Undo().Assembly.Components) != 1 {
			t.Fatalf("Undo InsertToolboxComponent failed")
		}
		if len(s.Redo().Assembly.Components) != 2 {
			t.Fatalf("Redo InsertToolboxComponent failed")
		}
	})

	// --- Module 6: Advanced Drawing Views & Cut List Table ---
	t.Run("DrawingExtAndCutListTable_UndoRedoRollback", func(t *testing.T) {
		s := buildPhase0WeldmentFixture(t)
		drwSnap, err := s.CreateDrawingFromDoc(s.State().DocID, "A3", true)
		if err != nil {
			t.Fatal(err)
		}
		viewID := drwSnap.Drawing.Views[0].View.ID
		undoBefore := len(s.ws.activeTab().undo)
		viewsBefore := len(drwSnap.Drawing.Views)

		// Invalid inputs must fail without pushing undo or mutating views
		if _, err := s.AddAuxiliaryView("missing_v", cad.AuxiliarySpec{Start: cad.V2(0, 0), End: cad.V2(20, 0)}, cad.Vec2{}, 1); err == nil {
			t.Fatalf("expected error for missing parent view")
		}
		if _, err := s.SetDrawingViewBreak(viewID, cad.BreakSpec{}); err == nil {
			t.Fatalf("expected error for empty BreakSpec.Cuts")
		}
		if _, err := s.SetDrawingViewCrop(viewID, cad.CropSpec{Shape: "circle", Radius: 0}); err == nil {
			t.Fatalf("expected error for zero crop radius")
		}
		if _, err := s.AddBrokenOutSection(viewID, cad.BrokenOutSpec{Points: []cad.Vec2{cad.V2(0, 0), cad.V2(1, 0)}}); err == nil {
			t.Fatalf("expected error for 2-pt broken-out section")
		}
		if _, err := s.DeleteDrawingCutListTable("missing_ct"); err == nil {
			t.Fatalf("expected error deleting missing cut list table")
		}
		if len(s.ws.activeTab().undo) != undoBefore || len(s.State().Drawing.Views) != viewsBefore {
			t.Fatalf("invalid drawing op polluted state/undo")
		}

		// Add Cut List Table -> Undo -> Redo
		ctSnap, err := s.AddDrawingCutListTable(viewID, cad.V2(240, 220))
		if err != nil || len(ctSnap.Drawing.CutListTables) != 1 {
			t.Fatalf("AddDrawingCutListTable failed: err=%v count=%d", err, len(ctSnap.Drawing.CutListTables))
		}
		if len(s.Undo().Drawing.CutListTables) != 0 {
			t.Fatalf("Undo AddDrawingCutListTable failed")
		}
		if len(s.Redo().Drawing.CutListTables) != 1 {
			t.Fatalf("Redo AddDrawingCutListTable failed")
		}

		// Add Auxiliary View -> Undo -> Redo
		auxSnap, err := s.AddAuxiliaryView(viewID, cad.AuxiliarySpec{Start: cad.V2(50, 50), End: cad.V2(90, 80)}, cad.V2(280, 180), 1.0)
		if err != nil || len(auxSnap.Drawing.Views) != viewsBefore+1 {
			t.Fatalf("AddAuxiliaryView failed: err=%v", err)
		}
		if len(s.Undo().Drawing.Views) != viewsBefore {
			t.Fatalf("Undo AddAuxiliaryView failed")
		}
		if len(s.Redo().Drawing.Views) != viewsBefore+1 {
			t.Fatalf("Redo AddAuxiliaryView failed")
		}
	})
}

func TestPhase0VersionBackwardCompatibility(t *testing.T) {
	// 1. .osd v1..v17 backward compatibility & v18 rejection
	t.Run("PartOSD_v17_Compat", func(t *testing.T) {
		// Verify existing legacy fixtures load cleanly
		legacyParts := []string{
			filepath.Join("testdata", "r2", "rounded-enclosure.osd"),
			filepath.Join("testdata", "r2", "cam_disc_spline.osd"),
			filepath.Join("testdata", "r3", "plate-family.osd"),
			filepath.Join("testdata", "r4", "dimensioned-corners.osd"),
			filepath.Join("testdata", "r7", "compensated-bracket.osd"),
		}
		for _, p := range legacyParts {
			if _, err := newSolid().OpenPath(p); err != nil {
				t.Fatalf("legacy part OpenPath(%s) failed: %v", p, err)
			}
		}

		// Verify all version numbers 1..17 load on a clean part JSON
		baseDoc := cad.NewDocument()
		rawBase, err := baseDoc.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		for v := 1; v <= cad.DocumentVersion; v++ {
			var m map[string]any
			if err := json.Unmarshal(rawBase, &m); err != nil {
				t.Fatal(err)
			}
			m["version"] = v
			b, _ := json.Marshal(m)
			doc, err := cad.UnmarshalDocument(b)
			if err != nil {
				t.Fatalf("UnmarshalDocument version %d failed: %v", v, err)
			}
			if doc.Version != v {
				t.Fatalf("loaded version = %d, want %d", doc.Version, v)
			}
		}

		// Versions newer than this reader must be rejected
		var tooNew map[string]any
		_ = json.Unmarshal(rawBase, &tooNew)
		tooNew["version"] = cad.DocumentVersion + 1
		tooNewRaw, _ := json.Marshal(tooNew)
		if _, err := cad.UnmarshalDocument(tooNewRaw); err == nil {
			t.Fatalf("expected error for .osd version %d > %d", cad.DocumentVersion+1, cad.DocumentVersion)
		}

		// v17 bend rules in forged v16 document must be rejected
		bendRaw, err := os.ReadFile(filepath.Join("testdata", "r7", "compensated-bracket.osd"))
		if err != nil {
			t.Fatal(err)
		}
		var bendMap map[string]any
		if err := json.Unmarshal(bendRaw, &bendMap); err != nil {
			t.Fatal(err)
		}
		if v, _ := bendMap["version"].(float64); int(v) < 17 {
			t.Fatalf("expected compensated-bracket.osd to be >= v17, got %v", v)
		}
		bendMap["version"] = 16
		forgedV16, _ := json.Marshal(bendMap)
		if _, err := cad.UnmarshalDocument(forgedV16); err == nil {
			t.Fatalf("expected error loading bendRules in forged v16 .osd")
		}
	})

	// 2. .osa backward compatibility & future version rejection
	t.Run("AssemblyOSA_v5_Compat", func(t *testing.T) {
		legacyAsms := []string{
			filepath.Join("testdata", "r5", "rigid-guide.osa"),
			filepath.Join("testdata", "r5", "mixed-plates.osa"),
			filepath.Join("testdata", "r5", "limited-hinge.osa"),
			filepath.Join("testdata", "r5", "gear-pair.osa"),
		}
		for _, p := range legacyAsms {
			if _, err := newSolid().OpenPath(p); err != nil {
				t.Fatalf("legacy assembly OpenPath(%s) failed: %v", p, err)
			}
		}

		baseAsm := cad.NewAssemblyDoc("CompatAsm")
		rawBase, err := cad.MarshalAssembly(baseAsm)
		if err != nil {
			t.Fatal(err)
		}
		for v := 1; v <= cad.AssemblyVersion; v++ {
			var m map[string]any
			_ = json.Unmarshal(rawBase, &m)
			m["version"] = v
			b, _ := json.Marshal(m)
			got, err := cad.UnmarshalAssembly(b)
			if err != nil {
				t.Fatalf("UnmarshalAssembly version %d failed: %v", v, err)
			}
			if got.Version != v {
				t.Fatalf("loaded assembly version = %d, want %d", got.Version, v)
			}
		}

		// An unknown future version must be rejected
		var tooNew map[string]any
		_ = json.Unmarshal(rawBase, &tooNew)
		tooNew["version"] = cad.AssemblyVersion + 1
		tooNewRaw, _ := json.Marshal(tooNew)
		if _, err := cad.UnmarshalAssembly(tooNewRaw); err == nil {
			t.Fatalf("expected error for .osa version %d > %d", cad.AssemblyVersion+1, cad.AssemblyVersion)
		}

		// Forged v4 assembly containing v5 limit mate must be rejected
		v5Raw, err := os.ReadFile(filepath.Join(phase0FixtureDir(), "assembly-cut-fasteners.osa"))
		if err != nil {
			t.Fatal(err)
		}
		var v5Map map[string]any
		if err := json.Unmarshal(v5Raw, &v5Map); err != nil {
			t.Fatal(err)
		}
		v5Map["version"] = 4
		forgedV4, _ := json.Marshal(v5Map)
		if _, err := cad.UnmarshalAssembly(forgedV4); err == nil {
			t.Fatalf("expected error loading limit mates in forged v4 .osa")
		}
	})

	// 3. .osdrw v1..v10 backward compatibility & v11 rejection
	t.Run("DrawingOSDRW_v10_Compat", func(t *testing.T) {
		legacyDrws := []string{
			filepath.Join("testdata", "r1", "plate.osdrw"),
			filepath.Join("testdata", "r6", "inspection-plate.osdrw"),
			filepath.Join("testdata", "r6", "geometric-controls.osdrw"),
			filepath.Join("testdata", "r6", "surface-finish.osdrw"),
		}
		for _, p := range legacyDrws {
			if _, err := newSolid().OpenPath(p); err != nil {
				t.Fatalf("legacy drawing OpenPath(%s) failed: %v", p, err)
			}
		}

		baseDrw := cad.NewDrawingDoc("CompatDrw", "A3", "landscape")
		rawBase, err := cad.MarshalDrawing(baseDrw)
		if err != nil {
			t.Fatal(err)
		}
		for v := 1; v <= cad.DrawingVersion; v++ {
			var m map[string]any
			_ = json.Unmarshal(rawBase, &m)
			m["version"] = v
			b, _ := json.Marshal(m)
			got, err := cad.UnmarshalDrawing(b)
			if err != nil {
				t.Fatalf("UnmarshalDrawing version %d failed: %v", v, err)
			}
			if got.Version != v {
				t.Fatalf("loaded drawing version = %d, want %d", got.Version, v)
			}
		}

		// A version newer than DrawingVersion must be rejected
		var tooNew map[string]any
		_ = json.Unmarshal(rawBase, &tooNew)
		tooNew["version"] = cad.DrawingVersion + 1
		tooNewRaw, _ := json.Marshal(tooNew)
		if _, err := cad.UnmarshalDrawing(tooNewRaw); err == nil {
			t.Fatalf("expected error for .osdrw version %d > %d", cad.DrawingVersion+1, cad.DrawingVersion)
		}

		// Forged v9 drawing containing v10 surface finish control must be rejected
		v10Raw, err := os.ReadFile(filepath.Join(phase0FixtureDir(), "drawing-adv-views.osdrw"))
		if err != nil {
			t.Fatal(err)
		}
		var v10Map map[string]any
		if err := json.Unmarshal(v10Raw, &v10Map); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(v10Raw), `"finish"`) {
			t.Fatalf("expected finish control in drawing-adv-views.osdrw")
		}
		v10Map["version"] = 9
		forgedV9, _ := json.Marshal(v10Map)
		if _, err := cad.UnmarshalDrawing(forgedV9); err == nil {
			t.Fatalf("expected error loading surface finish control in forged v9 .osdrw")
		}
	})
}
