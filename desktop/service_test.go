package main

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// TestExtrudeThenShell walks the whole service path a user takes: sketch on
// a plane, draw, extrude, shell with a removed face, then undo. It proves the
// property-manager input reaches the kernel and that the snapshot the page
// draws carries the rebuilt volume.
func TestExtrudeThenShell(t *testing.T) {
	s := newSolid()
	sketchSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	sk := sketchSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk, Op: "boss", Depth: 20}); err != nil {
		t.Fatal(err)
	}
	if got := s.State().Volume; math.Abs(got-8000) > 1 {
		t.Fatalf("extruded volume = %.3f, want 8000", got)
	}

	faces := []cad.FaceRef{{Point: cad.V3(10, 10, 20), Normal: cad.V3(0, 0, 1)}}
	if _, err := s.AddFeature(FeatureInput{Kind: "shell", Thickness: 2, Faces: faces}); err != nil {
		t.Fatal(err)
	}
	if got := s.State().Volume; math.Abs(got-3392) > 50 {
		t.Fatalf("shelled volume = %.3f, want ~3392", got)
	}

	s.Undo()
	if got := s.State().Volume; math.Abs(got-8000) > 1 {
		t.Fatalf("undo did not restore the solid: %.3f", got)
	}
}

// TestSweepThroughService covers the two-sketch property manager: a circle
// profile swept along a line gives a cylinder.
func TestSweepThroughService(t *testing.T) {
	s := newSolid()
	profileSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	profile := profileSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	pathSnap, err := s.BeginSketch("Top")
	if err != nil {
		t.Fatal(err)
	}
	path := pathSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(50, 0)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "sweep", SketchID: profile, PathSketchID: path, Op: "boss"}); err != nil {
		t.Fatal(err)
	}
	want := math.Pi * 25 * 50
	if got := s.State().Volume; math.Abs(got-want)/want > 0.01 {
		t.Fatalf("swept volume = %.3f, want ~%.3f", got, want)
	}
}

// TestMirrorThroughService covers a mirror that merges into the part.
func TestMirrorThroughService(t *testing.T) {
	s := newSolid()
	sketchSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	sk := sketchSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk, Op: "boss", Depth: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "mirror", MirrorPlane: "Right", Merge: true}); err != nil {
		t.Fatal(err)
	}
	snap := s.State()
	if got := snap.Volume; math.Abs(got-8000) > 2 {
		t.Fatalf("mirrored volume = %.3f, want 8000", got)
	}
	if len(snap.Bodies) != 1 {
		t.Fatalf("merged mirror left %d bodies, want 1", len(snap.Bodies))
	}
}
