package cad

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestSketchScalarLayoutAndFreeCoordinates(t *testing.T) {
	s := sketchOnXY(
		&Entity{ID: "line", Kind: EntityLine, Pts: []Vec2{{1, 2}, {3, 4}}},
		&Entity{ID: "circle", Kind: EntityCircle, Pts: []Vec2{{5, 6}}, Radius: 7},
		&Entity{ID: "ellipse", Kind: EntityEllipse, Pts: []Vec2{{8, 9}}, Rx: 10, Ry: 11, Rotation: 12},
		&Entity{ID: "part", Kind: EntityPartialEllipse, Pts: []Vec2{{13, 14}}, Rx: 15, Ry: 16, Rotation: 17},
	)
	s.Constraints = []*Constraint{
		{Kind: Fixed, A: PointRef{"line", 1}},
		{Kind: Fixed, A: PointRef{"circle", -1}},
		{Kind: Fixed, Refs: []string{"ellipse"}},
	}
	sol := newSolver(s)
	sol.fixedVars()
	if got := sol.activeIndices(); !slices.Equal(got, []int{0, 1, 4, 5, 12, 13, 14, 15, 16}) {
		t.Fatalf("active coordinates %v", got)
	}
	values := sol.readAll()
	for i, x := range values {
		if x != float64(i+1) {
			t.Fatalf("unexpected scalar at %d in %v", i, values)
		}
		values[i] = x + 20
	}
	sol.writeAll(values)
	l, c, e, p := s.Entities[0], s.Entities[1], s.Entities[2], s.Entities[3]
	if l.Pts[0] != V2(21, 22) || l.Pts[1] != V2(23, 24) || c.Pts[0] != V2(25, 26) || c.Radius != 27 ||
		e.Pts[0] != V2(28, 29) || e.Rx != 30 || e.Ry != 31 || e.Rotation != 32 ||
		p.Pts[0] != V2(33, 34) || p.Rx != 35 || p.Ry != 36 || p.Rotation != 37 {
		t.Fatal("scalar update crossed entity boundaries")
	}
}

// The preflight QR pivots its input rows. Soft LM then adds two pull
// equations, and hard correction and redundancy analysis drop them again.
func TestSketchDragPreviewAndReleaseAgree(t *testing.T) {
	base := buildTangentArcChainSketch(6, false, false)
	base.Constraints = append(base.Constraints, &Constraint{ID: "repeat", Kind: Horizontal, Refs: []string{"l0"}})
	ref := PointRef{"a5", 2}
	for _, delta := range []Vec2{{.01, -.02}, {5, 3}, {-2, 1}} {
		opt := SolveOptions{Drag: &ref, Target: base.Entity(ref.Entity).Pts[ref.Point].Add(delta), SkipDiagnostics: true}
		preview, release := base.Clone(), base.Clone()
		a := Solve(preview, opt)
		opt.SkipDiagnostics = false
		b := Solve(release, opt)
		if !a.Solved || !b.Solved || a.Iterations != b.Iterations || a.Residual != b.Residual || !reflect.DeepEqual(preview, release) {
			t.Fatalf("preview and release disagree: %+v / %+v", a, b)
		}
		if b.DOF != 2 || !slices.Equal(b.Redundant, []string{"repeat"}) {
			t.Fatalf("lost degrees of freedom or chronological redundancy: %+v", b)
		}
		for i, e := range base.Entities {
			for k, p := range e.Pts {
				if q := release.Entities[i].Pts[k]; q.Dist(p.Add(delta)) > 1e-7 {
					t.Fatalf("%s.%d moved to %v", e.ID, k, q)
				}
			}
		}
	}
}

func sketchEditFixture(tb testing.TB, path, id string) *Sketch {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", path+".osd"))
	if err != nil {
		tb.Fatal(err)
	}
	doc, err := UnmarshalDocument(data)
	if err != nil {
		tb.Fatal(err)
	}
	s := doc.Sketch(id)
	if s == nil {
		tb.Fatalf("missing sketch %s", id)
	}
	return s
}

// Include the isolated trial clone used by the edit service. The short
// profiles refresh diagnostics, while a 72-entity drag previews the move.
func BenchmarkSketchEdit(b *testing.B) {
	run := func(b *testing.B, s *Sketch, opt SolveOptions) *Sketch {
		b.Helper()
		var trial *Sketch
		b.ReportAllocs()
		for b.Loop() {
			trial = s.Clone()
			r := Solve(trial, opt)
			if !r.Solved || r.Residual > sketchHardTolerance {
				b.Fatal(r)
			}
		}
		return trial
	}
	b.Run("corner-radius", func(b *testing.B) {
		s := sketchEditFixture(b, "r4/dimensioned-corners", "sk2")
		for _, c := range s.Constraints {
			if c.ID == "d29" {
				c.Value = 10
			}
		}
		moved := run(b, s, SolveOptions{})
		if math.Abs(moved.Entity("e22").RadiusAt()-10) > 1e-8 {
			b.Fatal("radius edit did not reach arc")
		}
	})
	b.Run("impeller-drag", func(b *testing.B) {
		s := sketchEditFixture(b, "advanced/impeller-window", "sk113")
		ref := PointRef{"e115", 1}
		start := s.Entity(ref.Entity).Pts[ref.Point]
		moved := run(b, s, SolveOptions{Drag: &ref, Target: start.Add(V2(.7, -.45))})
		if moved.Entity(ref.Entity).Pts[ref.Point].Dist(start) < .1 {
			b.Fatal("drag did not move profile")
		}
	})
	b.Run("arc-36-drag", func(b *testing.B) {
		s := buildTangentArcChainSketch(36, false, false)
		ref := PointRef{"a35", 2}
		target := s.Entity(ref.Entity).Pts[ref.Point].Add(V2(2.5, 1.5))
		moved := run(b, s, SolveOptions{Drag: &ref, Target: target, SkipDiagnostics: true})
		if moved.Entity(ref.Entity).Pts[ref.Point].Dist(target) > 1e-7 {
			b.Fatal("drag did not reach target")
		}
	})
}
