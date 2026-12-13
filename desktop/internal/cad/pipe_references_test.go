package cad

import (
	"math"
	"slices"
	"testing"
)

func TestPipeLineageAndEndpoints(t *testing.T) {
	path := pipeTestSketch(pipeLine("a", V2(0, 0), V2(50, 0)), pipeLine("b", V2(50, 0), V2(50, 30)), pipeLine("c", V2(50, 30), V2(10, 30)))
	doc := NewDocument()
	doc.Sketches = []*Sketch{path}
	f := &Feature{ID: "f7", Kind: FeatPipe, PathSketchID: path.ID, Radius: 4, BendRadius: 12, Thickness: 1, Op: "boss"}
	doc.Features = []*Feature{f}
	initial := doc.Rebuild()
	if err := doc.CheckModel(initial); err != nil {
		t.Fatal(err)
	}
	capID := TopoID("f7:cap:sk-pipe:c:1")
	face, err := ResolvePlanarFace(initial.Bodies, capID)
	if err != nil || math.Abs(face.Origin.X-10) > 1e-7 || face.Normal.X > -.999 || initial.Bodies[0].Faces[capID].Origin.Dist(V3(10, 30, 0)) > 1e-7 {
		t.Fatal(err, face)
	}
	wall := initial.Bodies[0].Faces["f7:outer:sk-pipe:c"]
	if wall.Kind != SurfaceCylinder {
		t.Fatal(wall)
	}
	mount := &Sketch{ID: "mount", SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: capID}}, Plane: AxisAlignedPlane(face.Origin, face.Normal)}
	doc.Sketches = append(doc.Sketches, mount)
	// Collapse the middle straight and reverse traversal. The opposite cap
	// must not take over the support of the downstream sketch.
	f.BendRadius = 15
	path.Entities[2].Pts[1] = V2(3, 30)
	slices.Reverse(path.Entities)
	after := doc.RebuildFrom(initial)
	if err := doc.CheckModel(after); err != nil || len(after.SupportErrors) != 0 || math.Abs(mount.Plane.Origin.X-3) > 1e-8 {
		t.Fatal(err, after.SupportErrors, mount.Plane)
	}
	if _, ok := after.Bodies[0].Faces["f7:outer:sk-pipe:b"]; ok {
		t.Fatal("collapsed segment retained a wall")
	}
	if side := after.Bodies[0].Faces[wall.ID]; side.Kind != SurfaceCylinder || math.Abs(side.Origin.Y-30) > 1e-8 {
		t.Fatal("wrong surviving wall", side)
	}
	path.Entities[0].ID = "new"
	res := doc.RebuildFrom(after)
	if res.SupportErrors[mount.ID] == "" {
		t.Fatal("replacement endpoint silently rebound")
	}
}
