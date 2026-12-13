package cad

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestWeldmentProfileCatalogAndContours(t *testing.T) {
	cat := WeldmentProfileCatalog()
	if len(cat) < 57 { // 3 standards × 19 sizes
		t.Fatalf("expected >= 57 catalog entries across ISO/GB/ANSI, got %d", len(cat))
	}

	required := []struct {
		std, ptype, size string
		hollow           bool
		minArea          float64
	}{
		{"ISO", "square_tube", "20×20×2", true, 140},
		{"ISO", "square_tube", "30×30×2.5", true, 270},
		{"ISO", "square_tube", "40×40×3", true, 440},
		{"GB", "square_tube", "50×50×4", true, 730},
		{"ANSI", "square_tube", "80×80×5", true, 1490},
		{"ISO", "rect_tube", "40×20×2.5", true, 270},
		{"GB", "rect_tube", "60×40×3", true, 560},
		{"ANSI", "rect_tube", "80×40×4", true, 890},
		{"ISO", "round_pipe", "DN15 (21.3×2.8)", true, 155},
		{"ISO", "round_pipe", "DN25 (33.7×3.2)", true, 295},
		{"GB", "round_pipe", "DN40 (48.3×3.5)", true, 480},
		{"ANSI", "round_pipe", "DN50 (60.3×3.9)", true, 675},
		{"ISO", "angle_iron", "L30×30×3", false, 170},
		{"GB", "angle_iron", "L40×40×4", false, 300},
		{"ANSI", "angle_iron", "L50×50×5", false, 470},
		{"ISO", "c_channel", "C80×40×5", false, 900},
		{"GB", "c_channel", "C100×48×5.3", false, 1200},
		{"ISO", "i_beam", "I100×68×4.5", false, 1400},
		{"GB", "i_beam", "H100×100×6×8", false, 2000},
	}

	for _, tc := range required {
		spec, ok := LookupStructuralProfile(tc.std, tc.ptype, tc.size)
		if !ok {
			t.Fatalf("profile lookup failed: %s %s %s", tc.std, tc.ptype, tc.size)
		}
		if spec.Hollow != tc.hollow {
			t.Errorf("%s: hollow=%v want %v", tc.size, spec.Hollow, tc.hollow)
		}
		if spec.CrossSectionArea < tc.minArea {
			t.Errorf("%s: area=%.2f want >= %.2f", tc.size, spec.CrossSectionArea, tc.minArea)
		}
		ls := BuildProfileContours(spec, 30, true, "horizontal", V2(2, -1))
		if SignedArea(ls.Outer) <= 0 {
			t.Errorf("%s: outer loop not CCW", tc.size)
		}
		if tc.hollow && len(ls.Holes) != 1 {
			t.Errorf("%s: expected 1 inner hole, got %d", tc.size, len(ls.Holes))
		}
		for _, h := range ls.Holes {
			if SignedArea(h) >= 0 {
				t.Errorf("%s: inner hole not CW", tc.size)
			}
		}
	}
}

func make2DRectFrameSketch(doc *Document, w, h float64) *Sketch {
	sk := &Sketch{ID: doc.NewID("sk"), Name: "框架草图", Support: "Top", Plane: PlaneXZ()}
	p0 := V2(0, 0)
	p1 := V2(w, 0)
	p2 := V2(w, h)
	p3 := V2(0, h)
	sk.Entities = []*Entity{
		{ID: "e1", Kind: EntityLine, Pts: []Vec2{p0, p1}},
		{ID: "e2", Kind: EntityLine, Pts: []Vec2{p1, p2}},
		{ID: "e3", Kind: EntityLine, Pts: []Vec2{p2, p3}},
		{ID: "e4", Kind: EntityLine, Pts: []Vec2{p3, p0}},
	}
	doc.Sketches = append(doc.Sketches, sk)
	return sk
}

func TestStructuralMember2DFrameMiterAndButt(t *testing.T) {
	// 1. Mitered 400×200 rectangular frame using 40×40×3 square tube
	doc := NewDocument()
	sk := make2DRectFrameSketch(doc, 400, 200)
	f := &Feature{
		ID:       doc.NewID("f"),
		Name:     "结构构件1",
		Kind:     FeatStructuralMember,
		SketchID: sk.ID,
		Op:       "detail",
		Weldment: &WeldmentFeature{
			Standard:        "ISO",
			ProfileType:     "square_tube",
			ProfileSize:     "40×40×3",
			CornerTreatment: "end_miter",
		},
	}
	doc.Features = append(doc.Features, f)

	res := doc.Rebuild()
	if res.Error != "" || len(res.Warnings) > 0 {
		t.Fatalf("rebuild failed: err=%q warnings=%v", res.Error, res.Warnings)
	}
	if len(res.Bodies) != 4 {
		t.Fatalf("expected 4 separate structural member bodies, got %d", len(res.Bodies))
	}
	if res.Weldment == nil || len(res.Weldment.Members) != 4 {
		t.Fatalf("expected 4 weldment members, got %+v", res.Weldment)
	}
	for _, m := range res.Weldment.Members {
		if math.Abs(m.Angle1Deg-45) > 0.2 || math.Abs(m.Angle2Deg-45) > 0.2 {
			t.Errorf("member %s: expected 45°/45° miter, got %.1f°/%.1f°", m.ID, m.Angle1Deg, m.Angle2Deg)
		}
		if m.VolumeMM3 <= 0 {
			t.Errorf("member %s: invalid volume %f", m.ID, m.VolumeMM3)
		}
	}
	// Cut List must group the 4 members into 2 items: 2× 440mm and 2× 240mm
	cl := res.Weldment.CutList
	if len(cl.Items) != 2 {
		t.Fatalf("expected 2 cut list groups (2×440 + 2×240), got %d: %+v", len(cl.Items), cl.Items)
	}
	if cl.Items[0].Quantity != 2 || math.Abs(cl.Items[0].LengthMM-440) > 0.5 {
		t.Errorf("item 0: got qty=%d len=%.1f want qty=2 len=440", cl.Items[0].Quantity, cl.Items[0].LengthMM)
	}
	if cl.Items[1].Quantity != 2 || math.Abs(cl.Items[1].LengthMM-240) > 0.5 {
		t.Errorf("item 1: got qty=%d len=%.1f want qty=2 len=240", cl.Items[1].Quantity, cl.Items[1].LengthMM)
	}
	if cl.TotalBodies != 4 || cl.TotalMassKg <= 0 {
		t.Errorf("unexpected totals: bodies=%d mass=%.4f", cl.TotalBodies, cl.TotalMassKg)
	}

	// 2. Verify WeldGap shortens mitered lengths cleanly
	f.Weldment.WeldGap = 4.0
	resGap := doc.Rebuild()
	if resGap.Weldment.CutList.Items[0].LengthMM >= cl.Items[0].LengthMM {
		t.Errorf("expected weld gap to shorten cut length: withGap=%.2f vs noGap=%.2f",
			resGap.Weldment.CutList.Items[0].LengthMM, cl.Items[0].LengthMM)
	}

	// 3. Verify end_butt1 produces 0° square ends with running vs butted lengths
	f.Weldment.WeldGap = 0
	f.Weldment.CornerTreatment = "end_butt1"
	resButt := doc.Rebuild()
	if resButt.Error != "" {
		t.Fatalf("end_butt1 rebuild error: %s", resButt.Error)
	}
	for _, m := range resButt.Weldment.Members {
		if m.Angle1Deg != 0 || m.Angle2Deg != 0 {
			t.Errorf("end_butt1 member %s: expected 0°/0° square ends, got %.1f°/%.1f°", m.ID, m.Angle1Deg, m.Angle2Deg)
		}
	}

	// 4. Verify all 6 structural profile families sweep cleanly with accurate volumes
	for _, tc := range []struct {
		pt, sz string
	}{
		{"rect_tube", "60×40×3"},
		{"round_pipe", "DN25 (33.7×3.2)"},
		{"angle_iron", "L40×40×4"},
		{"c_channel", "C80×40×5"},
		{"i_beam", "H100×100×6×8"},
	} {
		f.Weldment.ProfileType = tc.pt
		f.Weldment.ProfileSize = tc.sz
		f.Weldment.CornerTreatment = "none"
		r := doc.Rebuild()
		if r.Error != "" || len(r.Bodies) != 4 {
			t.Fatalf("profile %s/%s failed: err=%q bodies=%d", tc.pt, tc.sz, r.Error, len(r.Bodies))
		}
		spec, _ := LookupStructuralProfile("ISO", tc.pt, tc.sz)
		wantVol := spec.CrossSectionArea * 400.0
		gotVol := r.Bodies[0].Volume()
		if math.Abs(gotVol-wantVol)/wantVol > 0.03 {
			t.Errorf("profile %s/%s volume mismatch: got=%.1f want=%.1f", tc.pt, tc.sz, gotVol, wantVol)
		}
	}
}

func TestStructuralMember3DSketchFrame(t *testing.T) {
	// 3D Sketch table frame: 4 top rails (600×400 at Y=500) + 4 vertical legs (height 500)
	doc := NewDocument()
	s3 := &Sketch3D{ID: doc.NewID("sk3d"), Name: "3D机架草图"}
	// Top rectangle at Y = 500
	t0, t1, t2, t3 := V3(0, 500, 0), V3(600, 500, 0), V3(600, 500, 400), V3(0, 500, 400)
	b0, b1, b2, b3 := V3(0, 0, 0), V3(600, 0, 0), V3(600, 0, 400), V3(0, 0, 400)
	s3.Entities = []*Entity3D{
		{ID: "r1", Kind: Entity3DLine, Pts: []Vec3{t0, t1}},
		{ID: "r2", Kind: Entity3DLine, Pts: []Vec3{t1, t2}},
		{ID: "r3", Kind: Entity3DLine, Pts: []Vec3{t2, t3}},
		{ID: "r4", Kind: Entity3DLine, Pts: []Vec3{t3, t0}},
		{ID: "l1", Kind: Entity3DLine, Pts: []Vec3{t0, b0}},
		{ID: "l2", Kind: Entity3DLine, Pts: []Vec3{t1, b1}},
		{ID: "l3", Kind: Entity3DLine, Pts: []Vec3{t2, b2}},
		{ID: "l4", Kind: Entity3DLine, Pts: []Vec3{t3, b3}},
	}
	doc.Sketches3D = append(doc.Sketches3D, s3)

	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "3D结构构件",
		Kind:     FeatStructuralMember,
		SketchID: s3.ID,
		Op:       "detail",
		Weldment: &WeldmentFeature{
			Standard:        "GB",
			ProfileType:     "square_tube",
			ProfileSize:     "50×50×4",
			CornerTreatment: "end_miter",
		},
	})

	res := doc.Rebuild()
	if res.Error != "" {
		t.Fatalf("3D sketch structural member failed: %s", res.Error)
	}
	if len(res.Bodies) != 8 {
		t.Fatalf("expected 8 separate structural bodies, got %d", len(res.Bodies))
	}
	cl := res.Weldment.CutList
	// Should group into 3 items: 2× 650mm rails (45°/45°), 2× 450mm rails (45°/45°), 4× 475mm legs (0°/0°)
	if len(cl.Items) != 3 {
		t.Fatalf("expected 3 cut list groups for 3D table frame, got %d: %+v", len(cl.Items), cl.Items)
	}
	found4Legs := false
	for _, it := range cl.Items {
		if it.Quantity == 4 && math.Abs(it.LengthMM-475) < 1.0 && it.Angle1Deg == 0 && it.Angle2Deg == 0 {
			found4Legs = true
		}
	}
	if !found4Legs {
		t.Errorf("expected 4 vertical legs of 475mm (butted under 50mm top rails), got items: %+v", cl.Items)
	}
}

func TestWeldmentTrimExtendPlaneAndBody(t *testing.T) {
	doc := NewDocument()
	// Two separate 3D lines forming a T-joint (beam1 along X from -200 to 200; beam2 along Z from 0 to 150)
	s3 := &Sketch3D{ID: doc.NewID("sk3d"), Name: "T型架", Entities: []*Entity3D{
		{ID: "main", Kind: Entity3DLine, Pts: []Vec3{V3(-200, 0, 0), V3(200, 0, 0)}},
		{ID: "branch", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(0, 0, 150)}},
	}}
	doc.Sketches3D = append(doc.Sketches3D, s3)

	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "结构构件1",
		Kind:     FeatStructuralMember,
		SketchID: s3.ID,
		Op:       "detail",
		Weldment: &WeldmentFeature{
			Standard:        "ISO",
			ProfileType:     "square_tube",
			ProfileSize:     "40×40×3",
			CornerTreatment: "none",
		},
	})

	// 1. Trim branch (wm2) against main (wm1): branch should trim from 150mm to 130mm (stopping at main's Z=+20 side face)
	doc.Features = append(doc.Features, &Feature{
		ID:   doc.NewID("f"),
		Name: "剪裁/延伸1",
		Kind: FeatWeldmentTrim,
		Op:   "detail",
		Weldment: &WeldmentFeature{
			TrimType:      "end_trim",
			TargetBodyIDs: []string{"wm2"},
			ToolBodyIDs:   []string{"wm1"},
		},
	})

	res := doc.Rebuild()
	if res.Error != "" {
		t.Fatalf("body trim failed: %s", res.Error)
	}
	branch := res.Weldment.Members[1]
	if math.Abs(branch.CutLength-130) > 0.5 {
		t.Errorf("expected trimmed branch length 130mm, got %.2f", branch.CutLength)
	}

	// 2. Extend branch (wm2) up to an offset reference plane at Z = 250mm
	rp := &RefPlane{
		ID:    doc.NewID("rp"),
		Name:  "基准面1",
		Kind:  "offset",
		Plane: PlaneFromNormal(V3(0, 0, 250), V3(0, 0, 1)),
	}
	doc.RefPlanes = append(doc.RefPlanes, rp)
	doc.Features = append(doc.Features, &Feature{
		ID:   doc.NewID("f"),
		Name: "剪裁/延伸2",
		Kind: FeatWeldmentTrim,
		Op:   "detail",
		Weldment: &WeldmentFeature{
			TrimType:       "end_trim",
			TargetBodyIDs:  []string{"wm2"},
			ToolPlane:      rp.ID,
			AllowExtension: true,
		},
	})

	res2 := doc.Rebuild()
	if res2.Error != "" {
		t.Fatalf("plane extend failed: %s", res2.Error)
	}
	branch2 := res2.Weldment.Members[1]
	if math.Abs(branch2.CutLength-230) > 0.5 { // from Z=20 to Z=250 = 230mm
		t.Errorf("expected extended branch length 230mm, got %.2f", branch2.CutLength)
	}
}

func TestWeldmentEndCapDirectionsAndCorners(t *testing.T) {
	for _, dir := range []string{"outward", "inward", "internal"} {
		t.Run(dir, func(t *testing.T) {
			doc := NewDocument()
			s3 := &Sketch3D{ID: doc.NewID("sk3d"), Name: "单管", Entities: []*Entity3D{
				{ID: "l1", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(200, 0, 0)}},
			}}
			doc.Sketches3D = append(doc.Sketches3D, s3)

			doc.Features = append(doc.Features, &Feature{
				ID:       doc.NewID("f"),
				Name:     "结构构件1",
				Kind:     FeatStructuralMember,
				SketchID: s3.ID,
				Op:       "detail",
				Weldment: &WeldmentFeature{
					Standard:        "ISO",
					ProfileType:     "square_tube",
					ProfileSize:     "40×40×3",
					CornerTreatment: "none",
				},
			})

			corner := "chamfer"
			if dir == "internal" {
				corner = "fillet"
			}
			doc.Features = append(doc.Features, &Feature{
				ID:   doc.NewID("f"),
				Name: "顶端盖1",
				Kind: FeatEndCap,
				Op:   "detail",
				Weldment: &WeldmentFeature{
					CapBodyIdx:         0,
					CapEnd:             "end",
					CapDirection:       dir,
					CapThickness:       6.0,
					UseThicknessRatio:  true,
					ThicknessRatio:     0.5,
					CornerTreatmentCap: corner,
					CornerSize:         3.0,
				},
			})

			res := doc.Rebuild()
			if res.Error != "" || len(res.Warnings) > 0 {
				t.Fatalf("end cap %s failed: err=%q warnings=%v", dir, res.Error, res.Warnings)
			}
			if len(res.Bodies) != 2 {
				t.Fatalf("expected 2 bodies (tube + end cap), got %d", len(res.Bodies))
			}
			tube := res.Weldment.Members[0]
			capRec := res.Weldment.Members[1]
			if capRec.Kind != "end_cap" || capRec.VolumeMM3 <= 0 {
				t.Errorf("invalid end cap record: %+v", capRec)
			}
			if dir == "inward" && math.Abs(tube.CutLength-194) > 0.5 {
				t.Errorf("inward cap should shorten tube from 200 to 194mm, got %.2f", tube.CutLength)
			}
			if dir == "outward" && math.Abs(tube.CutLength-200) > 0.5 {
				t.Errorf("outward cap should keep tube length 200mm, got %.2f", tube.CutLength)
			}
			if len(res.Weldment.CutList.Items) != 2 {
				t.Errorf("expected 2 cut list items (tube + cap), got %d", len(res.Weldment.CutList.Items))
			}
		})
	}
}

func TestWeldmentGussetTriangularAndPolygonal(t *testing.T) {
	doc := NewDocument()
	s3 := &Sketch3D{ID: doc.NewID("sk3d"), Name: "L型支架", Entities: []*Entity3D{
		{ID: "h", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(250, 0, 0)}},
		{ID: "v", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(0, 250, 0)}},
	}}
	doc.Sketches3D = append(doc.Sketches3D, s3)

	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "结构构件1",
		Kind:     FeatStructuralMember,
		SketchID: s3.ID,
		Op:       "detail",
		Weldment: &WeldmentFeature{
			Standard:        "ISO",
			ProfileType:     "square_tube",
			ProfileSize:     "50×50×4",
			CornerTreatment: "end_miter",
		},
	})
	baseRes := doc.Rebuild()
	if baseRes.Error != "" || len(baseRes.Bodies) != 2 {
		t.Fatalf("base L-frame failed: err=%q bodies=%d", baseRes.Error, len(baseRes.Bodies))
	}

	// Find top face (+Y) of horizontal beam (body 0) and right face (+X) of vertical beam (body 1)
	var face1, face2 FaceRef
	for _, fg := range baseRes.BodyTess[0].FaceGroups {
		if fg.Planar && fg.Normal.Y > 0.95 {
			face1 = FaceRef{TopoID: fg.ID, Normal: fg.Normal, Point: fg.Origin}
			break
		}
	}
	for _, fg := range baseRes.BodyTess[1].FaceGroups {
		if fg.Planar && fg.Normal.X > 0.95 {
			face2 = FaceRef{TopoID: fg.ID, Normal: fg.Normal, Point: fg.Origin}
			break
		}
	}
	if face1.TopoID == "" || face2.TopoID == "" {
		t.Fatalf("could not locate inner faces for gusset: f1=%+v f2=%+v", face1, face2)
	}

	// Add triangular gusset at mid
	doc.Features = append(doc.Features, &Feature{
		ID:    doc.NewID("f"),
		Name:  "角撑板1",
		Kind:  FeatGusset,
		Op:    "detail",
		Faces: []FaceRef{face1, face2},
		Weldment: &WeldmentFeature{
			GussetFaces:     []FaceRef{face1, face2},
			GussetProfile:   "triangular",
			D1:              60,
			D2:              60,
			GussetThickness: 8,
			ThicknessSide:   "both",
			Location:        "mid",
		},
	})
	// Add polygonal gusset at start + offset
	doc.Features = append(doc.Features, &Feature{
		ID:    doc.NewID("f"),
		Name:  "角撑板2",
		Kind:  FeatGusset,
		Op:    "detail",
		Faces: []FaceRef{face1, face2},
		Weldment: &WeldmentFeature{
			GussetFaces:     []FaceRef{face1, face2},
			GussetProfile:   "polygonal",
			D1:              50,
			D2:              50,
			D3:              15,
			D4:              15,
			GussetThickness: 6,
			ThicknessSide:   "both",
			Location:        "start",
			LocationOffset:  5,
		},
	})

	res := doc.Rebuild()
	if res.Error != "" || len(res.Warnings) > 0 {
		t.Fatalf("gusset rebuild failed: err=%q warnings=%v", res.Error, res.Warnings)
	}
	if len(res.Bodies) != 4 {
		t.Fatalf("expected 4 bodies (2 tubes + 2 gussets), got %d", len(res.Bodies))
	}
	// Triangular gusset expected volume = 0.5 * 60 * 60 * 8 = 14400 mm³
	triVol := res.Bodies[2].Volume()
	if math.Abs(triVol-14400) > 200 {
		t.Errorf("triangular gusset volume=%.1f want ~14400", triVol)
	}
	if res.Bodies[3].Volume() <= 0 {
		t.Errorf("polygonal gusset volume should be positive")
	}
}

type staticWeldPartResolver struct {
	part  *Document
	build *BuildResult
}

func (r staticWeldPartResolver) ResolvePart(_, _ string) (*Document, *BuildResult, error) {
	return r.part, r.build, nil
}

func (r staticWeldPartResolver) ResolveAssembly(_, _ string) (*AssemblyDoc, *AssemblyBuildResult, error) {
	return nil, nil, nil
}

func TestWeldmentCutListDrawingTableAndExports(t *testing.T) {
	// Build a weldment part with frame + end cap + JSON round-trip
	doc := NewDocument()
	doc.Title = "焊件机架"
	sk := make2DRectFrameSketch(doc, 300, 150)
	doc.Features = append(doc.Features,
		&Feature{
			ID:       doc.NewID("f"),
			Name:     "结构构件1",
			Kind:     FeatStructuralMember,
			SketchID: sk.ID,
			Op:       "detail",
			Weldment: &WeldmentFeature{
				Standard:        "ISO",
				ProfileType:     "square_tube",
				ProfileSize:     "40×40×3",
				CornerTreatment: "end_miter",
			},
		},
		&Feature{
			ID:   doc.NewID("f"),
			Name: "顶端盖1",
			Kind: FeatEndCap,
			Op:   "detail",
			Weldment: &WeldmentFeature{
				CapBodyIdx:   0,
				CapEnd:       "end",
				CapDirection: "outward",
				CapThickness: 5,
			},
		},
	)

	// JSON round-trip of weldment part
	rawPart, err := doc.Marshal()
	if err != nil {
		t.Fatalf("marshal weldment doc: %v", err)
	}
	loadedPart, err := UnmarshalDocument(rawPart)
	if err != nil {
		t.Fatalf("unmarshal weldment doc: %v", err)
	}
	partBuild := loadedPart.Rebuild()
	if partBuild.Error != "" || partBuild.Weldment == nil || len(partBuild.Weldment.CutList.Items) < 3 {
		t.Fatalf("reloaded weldment part build failed: err=%q cl=%+v", partBuild.Error, partBuild.Weldment)
	}

	// Create 2D drawing & insert DrawingCutListTable
	drw := NewDrawingDoc("焊件工程图", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID:           drw.NewID("v"),
		Name:         "主视图",
		Kind:         "standard",
		SourceKind:   "part",
		EmbeddedPart: loadedPart,
		Orientation:  "front",
		Scale:        0.5,
		DisplayStyle: "hlr",
		Pos:          V2(120, 150),
		ShowLabel:    true,
	}
	sh.Views = append(sh.Views, v)

	resolver := staticWeldPartResolver{part: loadedPart, build: partBuild}
	drwBuild := drw.Rebuild(sh.ID, resolver)

	tbl, err := GenerateCutListTable(drw, sh, v.ID, V2(230, 275), resolver)
	if err != nil {
		t.Fatalf("GenerateCutListTable failed: %v", err)
	}
	sh.CutListTables = append(sh.CutListTables, tbl)
	if len(tbl.Rows) != len(partBuild.Weldment.CutList.Items) {
		t.Fatalf("table rows=%d want %d", len(tbl.Rows), len(partBuild.Weldment.CutList.Items))
	}

	// Verify .osdrw JSON round-trip
	rawDrw, err := json.Marshal(drw)
	if err != nil {
		t.Fatalf("marshal drawing: %v", err)
	}
	loadedDrw, err := UnmarshalDrawing(rawDrw)
	if err != nil {
		t.Fatalf("unmarshal drawing: %v", err)
	}
	if len(loadedDrw.ActiveSheet().CutListTables) != 1 {
		t.Fatalf("expected 1 cut list table after JSON round-trip")
	}

	// Verify SVG export contains cut-list-tables group and headers/data
	var svgBuf bytes.Buffer
	if err := WriteDrawingSVG(&svgBuf, loadedDrw, loadedDrw.ActiveSheet().ID, drwBuild); err != nil {
		t.Fatalf("WriteDrawingSVG: %v", err)
	}
	svgStr := svgBuf.String()
	if !strings.Contains(svgStr, `id="cut-list-tables"`) || !strings.Contains(svgStr, "长度(mm)") || !strings.Contains(svgStr, "40×40×3") {
		t.Errorf("SVG export missing cut list table content")
	}

	// Verify ASCII DXF export contains TABLE entities and cut list description
	var dxfBuf bytes.Buffer
	if err := WriteDrawingDXF(&dxfBuf, loadedDrw, loadedDrw.ActiveSheet().ID, drwBuild); err != nil {
		t.Fatalf("WriteDrawingDXF: %v", err)
	}
	dxfStr := dxfBuf.String()
	if !strings.Contains(dxfStr, "TABLE") || !strings.Contains(dxfStr, "40×40×3") {
		t.Errorf("DXF export missing cut list table content")
	}

	// Verify Vector PDF export succeeds with valid PDF bytes
	var pdfBuf bytes.Buffer
	if err := WriteDrawingPDF(&pdfBuf, loadedDrw, loadedDrw.ActiveSheet().ID, drwBuild); err != nil {
		t.Fatalf("WriteDrawingPDF: %v", err)
	}
	if !bytes.HasPrefix(pdfBuf.Bytes(), []byte("%PDF-1.4")) || pdfBuf.Len() < 1000 {
		t.Errorf("PDF export invalid: len=%d", pdfBuf.Len())
	}
}
