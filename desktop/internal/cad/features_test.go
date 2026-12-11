package cad

import (
	"math"
	"testing"
)

func TestExtrudeDraftVolume(t *testing.T) {
	s := sketchOnXY(rect(40, 20)...)
	m, err := ExtrudeSketch(s, ExtrudeOptions{Depth: 10, Draft: 5})
	if err != nil {
		t.Fatal(err)
	}
	tan := math.Tan(5 * math.Pi / 180)
	offTop, offMid := 10*tan, 5*tan
	a0 := 40.0 * 20
	a1 := (40 + 2*offTop) * (20 + 2*offTop)
	am := (40 + 2*offMid) * (20 + 2*offMid)
	want := 10.0 / 6 * (a0 + 4*am + a1)
	if got := m.Volume(); math.Abs(got-want)/want > 0.01 {
		t.Fatalf("drafted volume = %.3f, want ~%.3f", got, want)
	}
	if d := m.Diagnose(); d.OpenEdges != 0 {
		t.Fatalf("drafted mesh has %d open edges", d.OpenEdges)
	}
}

func TestExtrudeDraftInwardShrinks(t *testing.T) {
	s := sketchOnXY(rect(40, 20)...)
	m, err := ExtrudeSketch(s, ExtrudeOptions{Depth: 10, Draft: -5})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Volume(); got >= 8000 {
		t.Fatalf("inward draft volume = %.3f, want less than 8000", got)
	}
}

func TestShellClosedBox(t *testing.T) {
	body, err := ExtrudeSketch(sketchOnXY(rect(20, 20)...), ExtrudeOptions{Depth: 20})
	if err != nil {
		t.Fatal(err)
	}
	shell, removed, err := ShellMesh(body, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 8000.0 - 16*16*16
	if got := shell.Volume(); math.Abs(got-want)/want > 0.01 {
		t.Fatalf("shell volume = %.3f, want ~%.3f", got, want)
	}
	if got := removed.Volume(); math.Abs(got-4096) > 60 {
		t.Fatalf("removed material = %.3f, want ~4096", got)
	}
}

func TestShellOpenTop(t *testing.T) {
	body, err := ExtrudeSketch(sketchOnXY(rect(20, 20)...), ExtrudeOptions{Depth: 20})
	if err != nil {
		t.Fatal(err)
	}
	removedFaces := []FaceRef{{Point: V3(10, 10, 20), Normal: V3(0, 0, 1)}}
	shell, _, err := ShellMesh(body, 2, removedFaces)
	if err != nil {
		t.Fatal(err)
	}
	want := 8000.0 - 16*16*18
	if got := shell.Volume(); math.Abs(got-want)/want > 0.01 {
		t.Fatalf("open shell volume = %.3f, want ~%.3f", got, want)
	}
}

func TestShellConcaveLBracket(t *testing.T) {
	outer := BoxMesh(V3(0, 0, 0), V3(20, 10, 10))
	inner := BoxMesh(V3(10, 5, 0), V3(20, 10, 10))
	l := Subtract(outer, inner)
	shell, _, err := ShellMesh(l, 1, nil)
	if err != nil {
		t.Fatalf("concave L-bracket shell failed: %v", err)
	}
	if shell.Volume() <= 10 || shell.Volume() >= l.Volume() {
		t.Fatalf("concave L-bracket shell volume = %.2f, orig = %.2f", shell.Volume(), l.Volume())
	}
	if d := shell.Diagnose(); d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("concave shell diagnose = %+v", d)
	}
}

func TestMirrorMergedVolume(t *testing.T) {
	body := BoxMesh(V3(0, 0, 0), V3(20, 10, 10))
	mirrored := MirrorMesh(body, PlaneYZ())
	if math.Abs(mirrored.Volume()-body.Volume()) > 1e-6 {
		t.Fatalf("mirror changed volume: %v vs %v", mirrored.Volume(), body.Volume())
	}
	merged := Union(body, mirrored)
	if got := merged.Volume(); math.Abs(got-4000) > 1 {
		t.Fatalf("mirrored union volume = %.3f, want 4000", got)
	}
}

func TestScaleVolume(t *testing.T) {
	body := BoxMesh(V3(0, 0, 0), V3(10, 10, 10))
	min, max := body.Bounds()
	scaled := ScaleMesh(body, 2, min.Add(max).Scale(0.5))
	if got := scaled.Volume(); math.Abs(got-8000) > 1e-6 {
		t.Fatalf("scaled volume = %.3f, want 8000", got)
	}
}

func TestSweepCylinder(t *testing.T) {
	profile := sketchOnXY(circle(V2(0, 0), 5))
	path := &Sketch{
		ID: "p1", Name: "路径", Plane: PlaneXZ(),
		Entities: []*Entity{{ID: "pl", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(0, -50)}}},
	}
	m, err := SweepSketch(profile, path)
	if err != nil {
		t.Fatal(err)
	}
	want := math.Pi * 25 * 50
	if got := m.Volume(); math.Abs(got-want)/want > 0.01 {
		t.Fatalf("sweep volume = %.3f, want ~%.3f", got, want)
	}
}

func TestLoftFrustum(t *testing.T) {
	a := sketchOnXY(rect(10, 10)...)
	b := &Sketch{ID: "s2", Name: "草图2", Entities: rect(20, 20)}
	// The second profile sits on a plane 10 mm along +Z.
	b.Plane = Plane{Origin: V3(0, 0, 10), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
	m, err := LoftSketches([]*Sketch{a, b})
	if err != nil {
		t.Fatal(err)
	}
	want := 10.0 / 6 * (100 + 4*225 + 400)
	if got := m.Volume(); math.Abs(got-want)/want > 0.01 {
		t.Fatalf("loft volume = %.3f, want ~%.3f", got, want)
	}
}

func TestMirrorFeatureRebuild(t *testing.T) {
	d := NewDocument()
	d.Sketches = append(d.Sketches, &Sketch{ID: "sk1", Plane: PlaneXY(), Entities: rect(20, 20)})
	d.Features = append(d.Features, &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 10})
	d.Features = append(d.Features, &Feature{ID: "f2", Name: "镜像1", Kind: FeatMirror, MirrorPlane: "Right", Merge: true})
	res := d.Rebuild()
	if len(res.Bodies) != 1 {
		t.Fatalf("merged mirror should leave one body, got %d", len(res.Bodies))
	}
	if got := res.Volume; math.Abs(got-8000) > 2 {
		t.Fatalf("mirrored part volume = %.3f, want 8000", got)
	}
	if d.Features[1].Error != "" {
		t.Fatalf("mirror error: %s", d.Features[1].Error)
	}
}

func TestShellFeatureRebuild(t *testing.T) {
	d := NewDocument()
	d.Sketches = append(d.Sketches, &Sketch{ID: "sk1", Plane: PlaneXY(), Entities: rect(20, 20)})
	d.Features = append(d.Features, &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 20})
	d.Features = append(d.Features, &Feature{
		ID: "f2", Name: "抽壳1", Kind: FeatShell, Thickness: 2,
		Faces: []FaceRef{{Point: V3(10, 10, 20), Normal: V3(0, 0, 1)}},
	})
	res := d.Rebuild()
	if d.Features[1].Error != "" {
		t.Fatalf("shell error: %s", d.Features[1].Error)
	}
	if got := res.Volume; math.Abs(got-3392) > 50 {
		t.Fatalf("shelled part volume = %.3f, want ~3392", got)
	}
}

func TestScaleFeatureRebuild(t *testing.T) {
	d := NewDocument()
	d.Sketches = append(d.Sketches, &Sketch{ID: "sk1", Plane: PlaneXY(), Entities: rect(10, 10)})
	d.Features = append(d.Features, &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 10})
	d.Features = append(d.Features, &Feature{ID: "f2", Name: "缩放1", Kind: FeatScale, ScaleFactor: 2})
	res := d.Rebuild()
	if got := res.Volume; math.Abs(got-8000)/8000 > 0.001 {
		t.Fatalf("scaled part volume = %.3f, want 8000", got)
	}
}

func TestLoftFeatureRebuild(t *testing.T) {
	d := NewDocument()
	d.Sketches = append(d.Sketches,
		&Sketch{ID: "sk1", Plane: PlaneXY(), Entities: rect(10, 10)},
		&Sketch{ID: "sk3", Plane: Plane{Origin: V3(0, 0, 10), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, Entities: rect(20, 20)},
	)
	d.Features = append(d.Features, &Feature{ID: "f1", Name: "放样1", Kind: FeatLoft, SketchID: "sk1", SecondSketchID: "sk3", Op: "boss"})
	res := d.Rebuild()
	if d.Features[0].Error != "" {
		t.Fatalf("loft error: %s", d.Features[0].Error)
	}
	if got := res.Volume; math.Abs(got-2333.33)/2333.33 > 0.02 {
		t.Fatalf("lofted part volume = %.3f, want ~2333", got)
	}
}
