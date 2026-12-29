package cad

import (
	"math"
	"testing"
)

func TestConicExtentRespectsTrim(t *testing.T) {
	center := V3(2, -4, 1)
	for _, span := range []float64{.2, 1.41, -3.4, 5.95, -6.01} {
		for _, kind := range []string{"ellipseArc", "arc"} {
			r := &profileEllipseRim{center: center, u: V3(4, 0, 0), v: V3(0, .6, .8), start: 2.8, sweep: span}
			e := EdgeGroup{Center: center, CurveKind: kind, Normal: r.u.Cross(r.v).Unit()}
			if kind == "arc" {
				r.u = r.u.Unit()
				e.Radius = 1
			} else {
				e.profileEllipse = r
			}
			e.Start, e.End = r.point(r.start), r.point(r.start+span)
			// Interior extrema fall between these sparse samples.
			for i := range 9 {
				e.Points = append(e.Points, r.point(r.start+span*float64(i)/8))
			}
			for _, dir := range []Vec3{V3(1, 0, 0), V3(-1, .14, -.56), V3(.1, -.8, 1), e.Normal} {
				lo, hi, ok := e.ConicExtent(dir)
				if !ok || lo > hi {
					t.Fatal(kind, lo, hi, ok)
				}
				from, to := math.Inf(1), math.Inf(-1)
				for i := range 20001 {
					x := dir.Dot(r.point(r.start + r.sweep*float64(i)/20000))
					from, to = min(from, x), max(to, x)
				}
				if from < lo-1e-10 || to > hi+1e-10 || from-lo > 1e-7 || hi-to > 1e-7 {
					t.Fatal(kind, span, dir, lo, hi, from, to)
				}
			}
		}
	}
	edge := EdgeGroup{CurveKind: "ellipseArc"}
	if _, _, ok := edge.ConicExtent(V3(1, 0, 0)); ok {
		t.Fatal("extent from an unverified curve")
	}
}
