package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSolidSurfaceRPCUndoRedoSaveLoad(t *testing.T) {
	s := newSolid()

	// Create a closed rectangle sketch on Front plane (40 x 20).
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatalf("BeginSketch: %v", err)
	}
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(40, 20)); err != nil {
		t.Fatalf("AddRectangle: %v", err)
	}
	snap, err := s.FinishSketch()
	if err != nil {
		t.Fatalf("FinishSketch: %v", err)
	}
	skID := snap.Sketches[0].ID

	// 1. PreviewSurfaceFeature (surface:extrude) -> translucent surface preview with open boundary edges!
	prev, err := s.PreviewSurfaceFeature(FeatureInput{
		Kind:     "surface:extrude",
		SketchID: skID,
		Depth:    25,
		CapEnds:  false,
	})
	if err != nil || prev.Error != "" {
		t.Fatalf("PreviewSurfaceFeature failed: err=%v prevErr=%q", err, prev.Error)
	}
	if prev.Op != "surface" || len(prev.Bodies) != 1 || !prev.Bodies[0].IsSurface || len(prev.Bodies[0].OpenEdges) == 0 {
		t.Fatalf("unexpected surface preview: op=%q bodies=%d", prev.Op, len(prev.Bodies))
	}

	// 2. AddSurfaceFeature (surface:extrude)
	snap, err = s.AddSurfaceFeature(FeatureInput{
		Kind:     "surface:extrude",
		SketchID: skID,
		Depth:    25,
		CapEnds:  false,
	})
	if err != nil {
		t.Fatalf("AddSurfaceFeature(extrude): %v", err)
	}
	if len(snap.SurfaceBodies) != 1 || len(snap.Bodies) != 0 {
		t.Fatalf("expected 1 surface body, 0 solids; got %d / %d", len(snap.SurfaceBodies), len(snap.Bodies))
	}
	surfID := snap.SurfaceBodies[0].ID
	featID := snap.Created
	wantArea := 2 * (40 + 20) * 25.0 // 3000 mm²
	if math.Abs(snap.SurfaceBodies[0].Area-wantArea) > 1.0 {
		t.Fatalf("extruded surface area = %.2f, want %.2f", snap.SurfaceBodies[0].Area, wantArea)
	}

	// 3. Toggle surface body visibility via SetSurfaceBodyVisible!
	snap = s.SetSurfaceBodyVisible(surfID, false)
	if !snap.SurfaceBodies[0].Hidden {
		t.Fatalf("expected surface body to be hidden")
	}
	snap = s.SetSurfaceBodyVisible(surfID, true)
	if snap.SurfaceBodies[0].Hidden {
		t.Fatalf("expected surface body to be visible again")
	}

	// 4. UpdateSurfaceFeature: change depth 25 -> 10 and CapEnds = true -> closed surface!
	snap, err = s.UpdateSurfaceFeature(featID, FeatureInput{
		Kind:     "surfaceExtrude",
		SketchID: skID,
		Depth:    10,
		CapEnds:  true,
	})
	if err != nil {
		t.Fatalf("UpdateSurfaceFeature: %v", err)
	}
	if !snap.SurfaceBodies[0].Closed {
		t.Fatalf("expected updated capped surface to be closed")
	}

	// 5. Knit with TryFormSolid=true -> watertight solid of volume 40*20*10 = 8000 mm³!
	snap, err = s.AddSurfaceFeature(FeatureInput{
		Kind:         "surface:knit",
		SurfaceIDs:   []string{surfID},
		TryFormSolid: true,
	})
	if err != nil {
		t.Fatalf("AddSurfaceFeature(knit): %v", err)
	}
	if len(snap.Bodies) != 1 || len(snap.SurfaceBodies) != 0 || math.Abs(snap.Volume-8000) > 1.0 {
		t.Fatalf("knit-to-solid unexpected result: solids=%d surfaces=%d vol=%.2f", len(snap.Bodies), len(snap.SurfaceBodies), snap.Volume)
	}

	// 6. Undo / Redo across knit-to-solid!
	snap = s.Undo()
	if len(snap.Bodies) != 0 || len(snap.SurfaceBodies) != 1 {
		t.Fatalf("undo knit should restore surface body: solids=%d surfaces=%d", len(snap.Bodies), len(snap.SurfaceBodies))
	}
	snap = s.Redo()
	if len(snap.Bodies) != 1 || len(snap.SurfaceBodies) != 0 || math.Abs(snap.Volume-8000) > 1.0 {
		t.Fatalf("redo knit should restore solid body: solids=%d surfaces=%d vol=%.2f", len(snap.Bodies), len(snap.SurfaceBodies), snap.Volume)
	}

	// 7. JSON SavePath / OpenPath round-trip!
	outPath := filepath.Join(t.TempDir(), "surface_part.osd")
	if err := s.SavePath(outPath); err != nil {
		t.Fatalf("SavePath: %v", err)
	}
	s2 := newSolid()
	loaded, err := s2.OpenPath(outPath)
	if err != nil {
		t.Fatalf("OpenPath: %v", err)
	}
	if len(loaded.Bodies) != 1 || math.Abs(loaded.Volume-8000) > 1.0 {
		t.Fatalf("reloaded part mismatch: solids=%d vol=%.2f", len(loaded.Bodies), loaded.Volume)
	}
}

func TestSketchAndRefPlaneOnPlanarSurfaceFace(t *testing.T) {
	s := newSolid()

	// Create a planar surface at Z=15 (on an offset RefPlane of Front).
	rpSnap, err := s.AddRefPlane(RefPlaneInput{
		Kind:   "offset",
		Base:   "Front",
		Offset: 15,
	})
	if err != nil {
		t.Fatalf("AddRefPlane(Front+15): %v", err)
	}
	rpID := rpSnap.RefPlanes[0].ID

	if _, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "refPlane", ID: rpID}); err != nil {
		t.Fatalf("BeginSketchOnPlane(refPlane): %v", err)
	}
	if _, err := s.AddRectangle(cad.V2(10, 10), cad.V2(50, 40)); err != nil {
		t.Fatalf("AddRectangle: %v", err)
	}
	snap, err := s.FinishSketch()
	if err != nil {
		t.Fatalf("FinishSketch: %v", err)
	}
	skID := snap.Sketches[0].ID

	snap, err = s.AddSurfaceFeature(FeatureInput{
		Kind:     "surface:planar",
		SketchID: skID,
	})
	if err != nil {
		t.Fatalf("AddSurfaceFeature(planar): %v", err)
	}
	if len(snap.SurfaceBodies) != 1 || len(snap.SurfaceBodies[0].FaceGroups) == 0 {
		t.Fatalf("expected 1 planar surface body with face groups")
	}
	surfFace := snap.SurfaceBodies[0].FaceGroups[0]
	if surfFace.TopoID == "" {
		t.Fatalf("surface face missing TopoID")
	}

	// 1. BeginSketchOnPlane directly on the planar surface face TopoID.
	skSnap, err := s.BeginSketchOnPlane(SketchSupportInput{
		Kind:   "face",
		TopoID: surfFace.TopoID,
		Origin: surfFace.Center,
		Normal: surfFace.Normal,
	})
	if err != nil {
		t.Fatalf("BeginSketchOnPlane on planar surface face failed: %v", err)
	}
	if len(skSnap.Sketches) < 2 {
		t.Fatalf("expected new sketch on planar surface face")
	}
	skOrigin := skSnap.Sketches[len(skSnap.Sketches)-1].Plane.Origin
	if math.Abs(skOrigin.X) > 1e-4 || math.Abs(skOrigin.Y) > 1e-4 || math.Abs(skOrigin.Z-15) > 1e-4 {
		t.Fatalf("expected projected world origin (0,0,15), got %+v", skOrigin)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatalf("FinishSketch on surface face: %v", err)
	}

	// 2. AddRefPlane offset from the planar surface face TopoID.
	offSnap, err := s.AddRefPlane(RefPlaneInput{
		Kind:     "offset",
		BaseFace: &cad.FaceRef{TopoID: cad.TopoID(surfFace.TopoID), Point: surfFace.Center, Normal: surfFace.Normal},
		Offset:   10,
	})
	if err != nil {
		t.Fatalf("AddRefPlane on planar surface face failed: %v", err)
	}
	if len(offSnap.RefPlanes) < 2 {
		t.Fatalf("expected 2 ref planes, got %d", len(offSnap.RefPlanes))
	}
	gotZ := offSnap.RefPlanes[len(offSnap.RefPlanes)-1].Origin.Z
	if math.Abs(gotZ-25) > 1e-3 && math.Abs(gotZ-5) > 1e-3 {
		t.Fatalf("expected offset RefPlane at Z=25 or Z=5, got Z=%.4f", gotZ)
	}
}
