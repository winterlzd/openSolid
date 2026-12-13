package main

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func buildOffsetBoxInActivePart(t *testing.T, s *Solid, x0, y0, x1, y1, depth float64) (sketchID, featID string) {
	t.Helper()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	sketchID = skSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(x0, y0), cad.V2(x1, y1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	fSnap, err := s.AddFeature(FeatureInput{
		Kind:     "extrude",
		SketchID: sketchID,
		Op:       "boss",
		Depth:    depth,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sketchID, fSnap.Features[0].ID
}

func TestBeginSketchOnOffsetSolidFaceProjectsGlobalOrigin(t *testing.T) {
	s := newSolid()
	// Off-center box: X in [30, 80], Y in [20, 60], Z in [0, 25].
	// Global origin (0,0,0) lies strictly outside the box!
	baseSketchID, baseFeatID := buildOffsetBoxInActivePart(t, s, 30, 20, 80, 60, 25)
	st := s.State()

	// 1. Check all 6 planar faces of the offset box with arbitrary off-center click points.
	type faceCheck struct {
		name     string
		match    func(FaceGroupView) bool
		clickPt  cad.Vec3
		wantOrig cad.Vec3
		wantXDir cad.Vec3
		wantYDir cad.Vec3
		wantNorm cad.Vec3
	}
	checks := []faceCheck{
		{
			name:     "top +Z (Z=25)",
			match:    func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.99 },
			clickPt:  cad.V3(62, 47, 25),
			wantOrig: cad.V3(0, 0, 25),
			wantXDir: cad.V3(1, 0, 0),
			wantYDir: cad.V3(0, 1, 0),
			wantNorm: cad.V3(0, 0, 1),
		},
		{
			name:     "bottom -Z (Z=0)",
			match:    func(f FaceGroupView) bool { return f.Planar && f.Normal.Z < -0.99 },
			clickPt:  cad.V3(55, 40, 0),
			wantOrig: cad.V3(0, 0, 0),
			wantXDir: cad.V3(-1, 0, 0),
			wantYDir: cad.V3(0, 1, 0),
			wantNorm: cad.V3(0, 0, -1),
		},
		{
			name:     "right +X (X=80)",
			match:    func(f FaceGroupView) bool { return f.Planar && f.Normal.X > 0.99 },
			clickPt:  cad.V3(80, 45, 12),
			wantOrig: cad.V3(80, 0, 0),
			wantXDir: cad.V3(0, 0, -1),
			wantYDir: cad.V3(0, 1, 0),
			wantNorm: cad.V3(1, 0, 0),
		},
		{
			name:     "left -X (X=30)",
			match:    func(f FaceGroupView) bool { return f.Planar && f.Normal.X < -0.99 },
			clickPt:  cad.V3(30, 35, 10),
			wantOrig: cad.V3(30, 0, 0),
			wantXDir: cad.V3(0, 0, 1),
			wantYDir: cad.V3(0, 1, 0),
			wantNorm: cad.V3(-1, 0, 0),
		},
		{
			name:     "up +Y (Y=60)",
			match:    func(f FaceGroupView) bool { return f.Planar && f.Normal.Y > 0.99 },
			clickPt:  cad.V3(55, 60, 14),
			wantOrig: cad.V3(0, 60, 0),
			wantXDir: cad.V3(1, 0, 0),
			wantYDir: cad.V3(0, 0, -1),
			wantNorm: cad.V3(0, 1, 0),
		},
		{
			name:     "down -Y (Y=20)",
			match:    func(f FaceGroupView) bool { return f.Planar && f.Normal.Y < -0.99 },
			clickPt:  cad.V3(55, 20, 14),
			wantOrig: cad.V3(0, 20, 0),
			wantXDir: cad.V3(1, 0, 0),
			wantYDir: cad.V3(0, 0, 1),
			wantNorm: cad.V3(0, -1, 0),
		},
	}

	for _, tc := range checks {
		fg := findFaceGroup(t, st.Bodies, tc.match)
		snap, err := s.BeginSketchOnPlane(SketchSupportInput{
			Kind:   "face",
			TopoID: fg.TopoID,
			Origin: tc.clickPt,
			Normal: fg.Normal,
		})
		if err != nil {
			t.Fatalf("%s: BeginSketchOnPlane failed: %v", tc.name, err)
		}
		pl := snap.Sketch.Plane
		if pl.Origin.Dist(tc.wantOrig) > 1e-6 {
			t.Fatalf("%s: sketch origin = %v, want %v (click was %v)", tc.name, pl.Origin, tc.wantOrig, tc.clickPt)
		}
		if pl.XDir.Dist(tc.wantXDir) > 1e-6 || pl.YDir.Dist(tc.wantYDir) > 1e-6 {
			t.Fatalf("%s: axes = (%v, %v), want (%v, %v)", tc.name, pl.XDir, pl.YDir, tc.wantXDir, tc.wantYDir)
		}
		if pl.Normal().Dist(tc.wantNorm) > 1e-6 {
			t.Fatalf("%s: normal = %v, want %v", tc.name, pl.Normal(), tc.wantNorm)
		}
		// Local (0,0) must map directly to the global origin projection on the face.
		if pl.ToWorld(cad.V2(0, 0)).Dist(tc.wantOrig) > 1e-6 {
			t.Fatalf("%s: ToWorld(0,0) = %v, want %v", tc.name, pl.ToWorld(cad.V2(0, 0)), tc.wantOrig)
		}
		// Persistent FaceRef.Point must also record the projected origin.
		sk := s.ws.activeTab().partDoc.Sketch(snap.Sketch.ID)
		if sk.SupportRef == nil || sk.SupportRef.Face == nil || sk.SupportRef.Face.Point.Dist(tc.wantOrig) > 1e-6 {
			t.Fatalf("%s: SupportRef.Face.Point = %+v, want %v", tc.name, sk.SupportRef, tc.wantOrig)
		}
		s.CancelSketch()
	}

	// 2. Angled planar face without TopoID (BeginSketchOnFace): projects (0,0,0) onto the angled plane.
	angledSnap, err := s.BeginSketchOnFace(cad.V3(10, 25, 10), cad.V3(1, 0, 1))
	if err != nil {
		t.Fatalf("BeginSketchOnFace angled failed: %v", err)
	}
	if angledSnap.Sketch.Plane.Origin.Dist(cad.V3(10, 0, 10)) > 1e-6 {
		t.Fatalf("angled face sketch origin = %v, want (10,0,10)", angledSnap.Sketch.Plane.Origin)
	}
	s.CancelSketch()

	// 3. Sketch on top face: verify geometry at local (0,0) sits over global origin projection (0,0,25),
	//    and geometry at local (55,40) sits over the box center (55,40,25), and rebuild tracks depth edits.
	topFace := findFaceGroup(t, st.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.99 })
	rightFace := findFaceGroup(t, st.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.X > 0.99 })

	skTopSnap, err := s.BeginSketchOnPlane(SketchSupportInput{
		Kind:   "face",
		TopoID: topFace.TopoID,
		Origin: cad.V3(68, 51, 25),
		Normal: topFace.Normal,
	})
	if err != nil {
		t.Fatal(err)
	}
	skTopID := skTopSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(55, 40)}, Radius: 8}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	bossSnap, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skTopID, Op: "boss", Depth: 10, Merge: true})
	if err != nil {
		t.Fatal(err)
	}
	wantVol := 50.0*40.0*25.0 + math.Pi*64.0*10.0
	if math.Abs(bossSnap.Volume-wantVol)/wantVol > 0.02 {
		t.Fatalf("boss on offset face volume = %.2f, want ~%.2f", bossSnap.Volume, wantVol)
	}

	// Edit parent box depth 25 -> 45: top-face sketch origin must track to (0, 0, 45).
	if _, err := s.UpdateFeature(baseFeatID, FeatureInput{Kind: "extrude", SketchID: baseSketchID, Op: "boss", Depth: 45}); err != nil {
		t.Fatalf("UpdateFeature depth failed: %v", err)
	}
	skTop := s.ws.activeTab().partDoc.Sketch(skTopID)
	if skTop.Plane.Origin.Dist(cad.V3(0, 0, 45)) > 1e-6 {
		t.Fatalf("after depth edit, skTop.Plane.Origin = %v, want (0,0,45)", skTop.Plane.Origin)
	}
	wantVol2 := 50.0*40.0*45.0 + math.Pi*64.0*10.0
	if math.Abs(s.State().Volume-wantVol2)/wantVol2 > 0.02 {
		t.Fatalf("after depth edit, volume = %.2f, want ~%.2f", s.State().Volume, wantVol2)
	}

	// 4. ReattachSketchSupport (Edit Sketch Plane) onto a perpendicular face (+X at X=80):
	//    create an unconsumed sketch on top face, then reattach it to rightFace.
	skMoveSnap, err := s.BeginSketchOnPlane(SketchSupportInput{
		Kind:   "face",
		TopoID: topFace.TopoID,
		Origin: cad.V3(55, 40, 45),
		Normal: topFace.Normal,
	})
	if err != nil {
		t.Fatal(err)
	}
	skMoveID := skMoveSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReattachSketchSupport(skMoveID, SketchSupportInput{Kind: "face", TopoID: rightFace.TopoID}); err != nil {
		t.Fatalf("ReattachSketchSupport failed: %v", err)
	}
	skMoved := s.ws.activeTab().partDoc.Sketch(skMoveID)
	if skMoved.Plane.Origin.Dist(cad.V3(80, 0, 0)) > 1e-6 {
		t.Fatalf("reattached face sketch origin = %v, want (80,0,0)", skMoved.Plane.Origin)
	}
	if skMoved.Plane.XDir.Dist(cad.V3(0, 0, -1)) > 1e-6 || skMoved.Plane.YDir.Dist(cad.V3(0, 1, 0)) > 1e-6 {
		t.Fatalf("reattached face sketch axes = (%v, %v), want (-Z, +Y)", skMoved.Plane.XDir, skMoved.Plane.YDir)
	}

	// 5. Reference planes (offset from face & 3-point plane) also project global origin cleanly.
	rpOffSnap, err := s.AddRefPlane(RefPlaneInput{
		Name:     "面偏移基准面",
		Kind:     "offset",
		BaseFace: &cad.FaceRef{TopoID: cad.TopoID(topFace.TopoID), Point: cad.V3(60, 45, 45), Normal: cad.V3(0, 0, 1)},
		Offset:   10,
	})
	if err != nil {
		t.Fatalf("AddRefPlane offset from face failed: %v", err)
	}
	rpOffID := rpOffSnap.RefPlanes[len(rpOffSnap.RefPlanes)-1].ID
	skRpOff, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "refPlane", ID: rpOffID})
	if err != nil {
		t.Fatal(err)
	}
	if skRpOff.Sketch.Plane.Origin.Dist(cad.V3(0, 0, 55)) > 1e-6 {
		t.Fatalf("offset refPlane sketch origin = %v, want (0,0,55)", skRpOff.Sketch.Plane.Origin)
	}
	s.CancelSketch()

	rp3Snap, err := s.AddRefPlane(RefPlaneInput{
		Name:   "三点基准面",
		Kind:   "threePoint",
		Points: []cad.Vec3{cad.V3(10, 20, 15), cad.V3(30, 20, 15), cad.V3(10, 40, 15)},
	})
	if err != nil {
		t.Fatalf("AddRefPlane threePoint failed: %v", err)
	}
	rp3ID := rp3Snap.RefPlanes[len(rp3Snap.RefPlanes)-1].ID
	skRp3, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "refPlane", ID: rp3ID})
	if err != nil {
		t.Fatal(err)
	}
	if skRp3.Sketch.Plane.Origin.Dist(cad.V3(0, 0, 15)) > 1e-6 {
		t.Fatalf("3-point refPlane sketch origin = %v, want (0,0,15)", skRp3.Sketch.Plane.Origin)
	}
	s.CancelSketch()
}

func TestBeginSketchOnPlanarSurfaceBodyProjectsGlobalOrigin(t *testing.T) {
	s := newSolid()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	// Open horizontal line at Y=35 from X=20 to X=70 -> extrude surface along +Z by 20 produces a planar sheet at Y=35.
	if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(20, 35), cad.V2(70, 35)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	st, err := s.AddFeature(FeatureInput{Kind: "surfaceExtrude", SketchID: skSnap.Sketch.ID, Op: "surface", Depth: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Surfaces) != 1 || len(st.Surfaces[0].FaceGroups) == 0 {
		t.Fatalf("expected planar surface body with face groups, got %+v", st.Surfaces)
	}
	sf := st.Surfaces[0].FaceGroups[0]
	if !sf.Planar {
		t.Fatalf("expected planar surface face, got %+v", sf)
	}

	// Sketch directly on the planar surface face using an off-center click point -> origin must project to (0, 35, 0).
	editSnap, err := s.BeginSketchOnPlane(SketchSupportInput{
		Kind:   "face",
		TopoID: sf.TopoID,
		Origin: cad.V3(45, 35, 10),
		Normal: sf.Normal,
	})
	if err != nil {
		t.Fatalf("BeginSketchOnPlane on planar surface failed: %v", err)
	}
	if editSnap.Sketch.Plane.Origin.Dist(cad.V3(0, 35, 0)) > 1e-6 {
		t.Fatalf("surface face sketch origin = %v, want (0,35,0)", editSnap.Sketch.Plane.Origin)
	}
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(45, 10)}, Radius: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	// Rebuild must keep the surface-face sketch valid without support errors.
	rebuilt := s.RebuildAll()
	if len(rebuilt.Warnings) != 0 {
		t.Fatalf("unexpected rebuild warnings for surface-face sketch: %v", rebuilt.Warnings)
	}
	for _, sk := range rebuilt.Sketches {
		if sk.SupportError != "" {
			t.Fatalf("unexpected support error on sketch %s: %s", sk.ID, sk.SupportError)
		}
	}
}

func TestMCPSketchAndFeatureOnOffsetFaceProjectsGlobalOrigin(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// Create an off-center box: X in [30, 80], Y in [20, 60], Z in [0, 25] on Front plane.
	c.mustTool("create_feature", map[string]any{
		"kind":  "extrude",
		"op":    "boss",
		"plane": "front",
		"depth": 25,
		"profile": map[string]any{
			"kind":   "rectangle",
			"center": []float64{55, 40},
			"width":  50,
			"height": 40,
		},
	})

	// Discover top (+Z at Z=25) and right (+X at X=80) planar faces.
	topFaces := c.mustTool("inspect", map[string]any{
		"what":       "faces",
		"planarOnly": true,
		"normal":     []float64{0, 0, 1},
	})
	topList := topFaces["faces"].([]any)
	if len(topList) == 0 {
		t.Fatal("expected +Z planar face")
	}
	topFaceID := str(topList[0].(map[string]any), "topoId")

	rightFaces := c.mustTool("inspect", map[string]any{
		"what":       "faces",
		"planarOnly": true,
		"normal":     []float64{1, 0, 0},
	})
	rightList := rightFaces["faces"].([]any)
	if len(rightList) == 0 {
		t.Fatal("expected +X planar face")
	}
	rightFaceID := str(rightList[0].(map[string]any), "topoId")

	assertOrigin := func(got []any, want [3]float64, label string) {
		t.Helper()
		if len(got) != 3 {
			t.Fatalf("%s: expected 3-element planeOrigin, got %v", label, got)
		}
		for i := 0; i < 3; i++ {
			if math.Abs(got[i].(float64)-want[i]) > 1e-6 {
				t.Fatalf("%s: planeOrigin = %v, want %v", label, got, want)
			}
		}
	}

	findSketchByID := func(id string) map[string]any {
		t.Helper()
		list := c.mustTool("inspect", map[string]any{"what": "sketches"})["sketches"].([]any)
		for _, item := range list {
			m := item.(map[string]any)
			if str(m, "id") == id {
				return m
			}
		}
		t.Fatalf("sketch %q not found in inspect(what=sketches)", id)
		return nil
	}

	// 1. MCP sketch(action="begin", faceTopoId=topFaceID) -> origin must be [0, 0, 25], not centroid [55, 40, 25].
	skBegin := c.mustTool("sketch", map[string]any{"action": "begin", "faceTopoId": topFaceID})
	skBeginID := str(skBegin, "createdId")
	c.mustTool("sketch", map[string]any{"action": "finish"})

	sk0 := findSketchByID(skBeginID)
	assertOrigin(sk0["planeOrigin"].([]any), [3]float64{0, 0, 25}, "mcp sketch begin on top face")

	// 2. MCP create_feature on topFaceID with circle centered at [55, 40] (box center in global-origin frame).
	bossRes := c.mustTool("create_feature", map[string]any{
		"kind":       "extrude",
		"op":         "boss",
		"faceTopoId": topFaceID,
		"depth":      10,
		"merge":      true,
		"profile":    map[string]any{"kind": "circle", "center": []float64{55, 40}, "radius": 8},
	})
	wantVol := 50.0*40.0*25.0 + math.Pi*64.0*10.0
	if math.Abs(num(bossRes, "volume")-wantVol)/wantVol > 0.02 {
		t.Fatalf("MCP boss on offset face volume = %.2f, want ~%.2f", num(bossRes, "volume"), wantVol)
	}
	allSketches := c.mustTool("inspect", map[string]any{"what": "sketches"})["sketches"].([]any)
	lastSk := allSketches[len(allSketches)-1].(map[string]any)
	assertOrigin(lastSk["planeOrigin"].([]any), [3]float64{0, 0, 25}, "mcp create_feature sketch on top face")

	// 3. MCP build_part batch sketch begin on right (+X) face -> origin must be [80, 0, 0].
	c.mustTool("build_part", map[string]any{
		"ops": []any{
			map[string]any{"type": "sketch", "params": map[string]any{"action": "begin", "faceTopoId": rightFaceID}},
			map[string]any{"type": "sketch", "params": map[string]any{"action": "finish"}},
		},
	})
	allSketches = c.mustTool("inspect", map[string]any{"what": "sketches"})["sketches"].([]any)
	rightSk := allSketches[len(allSketches)-1].(map[string]any)
	assertOrigin(rightSk["planeOrigin"].([]any), [3]float64{80, 0, 0}, "mcp batch sketch on right face")

	// 4. Verify flattenMCPParams allows passing compacted options inside "params" (while top-level remains supported).
	c.mustTool("create_primitive", map[string]any{
		"kind":   "box",
		"plane":  "front",
		"width":  10,
		"height": 10,
		"depth":  10,
		"params": map[string]any{"midplane": true, "merge": false},
	})
	c.mustTool("ref_geom", map[string]any{
		"action": "add_plane",
		"base":   "front",
		"params": map[string]any{"offset": 12.5},
	})
}
