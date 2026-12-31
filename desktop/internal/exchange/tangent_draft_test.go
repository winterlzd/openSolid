package exchange

import (
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Integrate horizontal sections independently of the tilted-draft
// encoder. The 12 by 10 filleted box retains a 2.4 by .4 rectangular
// core. Above the core each half-width contains a circular segment.
func tiltedFilletVolume(k float64) float64 {
	area := func(z float64) float64 {
		a, b, r := 6+k*z, 5+k*z, 4.8+k*z
		y := max(-b, min(b, (5-z)/.4))
		half := 2*a*b - (2-math.Pi/2)*r*r
		if math.Abs(y) <= .2 {
			return half + 2*a*y
		}
		d := min(r, math.Abs(y)-.2)
		slice := .4*a + 2.4*d + d*math.Sqrt(max(0, r*r-d*d)) + r*r*math.Asin(d/r)
		return half + math.Copysign(slice, y)
	}
	const n = 8192
	h := 7 / (1 - .4*k)
	v := area(0) + area(h)
	for i := 1; i < n; i++ {
		v += float64(2+2*(i%2)) * area(h*float64(i)/n)
	}
	return v * h / (3 * n)
}

func TestNativeTangentDraftPilot(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"offset", "reverse", "mirror", "nextSketch"} {
		t.Run(mode, func(t *testing.T) {
			d, count, _, _ := makeInclinedDraft(t, mode, 5, .4)
			s, f := d.Sketches[1], d.Features[1]
			f.Draft = math.Atan(.2) * 180 / math.Pi
			f.ContourIDs = nil
			lines, _ := cad.BuildCornerRectangle(d.NewID, cad.V2(-6, -5), cad.V2(6, 5), false)
			s.Entities = lines
			for i, e := range lines {
				if _, err := cad.SketchFillet(s, e.ID, lines[(i+1)%4].ID, 4.8, d.NewID); err != nil {
					t.Fatal(err)
				}
			}
			s.Entities = append(s.Entities, &cad.Entity{ID: "pilot", Kind: cad.EntityCircle, Radius: .95, Pts: []cad.Vec2{{X: .4, Y: 2}}})
			k := .2
			if f.Reverse {
				k = -k
			}
			pilot := inclinedConeVolume(.95, -k, 4.2, .4)
			net := tiltedFilletVolume(k) - pilot
			moment := s.Plane.Origin.X*net - .4*pilot
			if mode == "mirror" {
				moment = 0
			}
			if mode == "nextSketch" {
				moment -= 12 * net
			}
			v := 80000 + float64(count-1)*net
			b := checkBodyHistory(t, d, nil, count, v, moment/v)
			if !b.Kernel.NativeDisplay || len(b.BodyTess) != count {
				t.Fatalf("missing native fillets: %+v", b.Kernel)
			}
			seen := map[cad.TopoID]bool{}
			for _, body := range b.BodyTess[1:] {
				arcs, holes := 0, 0
				for _, e := range body.EdgeGroups {
					if e.Ambiguous || seen[e.ID] {
						t.Fatalf("ambiguous tangent edge %s", e.ID)
					}
					seen[e.ID] = true
					switch e.CurveKind {
					case "ellipseArc":
						arcs++
					case "ellipse":
						holes++
					}
				}
				if arcs != 4 || holes != 1 || len(body.EdgeGroups) != 26 {
					t.Fatalf("missing tangent rims on %s: %d open, %d closed, %d edges", body.BodyID, arcs, holes, len(body.EdgeGroups))
				}
			}
		})
	}
}

// A short slot looks nearly circular in tessellation. Each cap still has
// two distinct straight spans and two conic arcs. At every height the
// two ends together contribute one disk. The central strip is clipped
// from its full width to zero between z0 and z1.
func inclinedSlot(t *testing.T, mode string) (*cad.Document, float64) {
	t.Helper()
	const h, g, r, span = 5., .2, 4.8, .4
	d, _, _, _ := makeInclinedDraft(t, mode, h, g)
	s, f := d.Sketches[1], d.Features[1]
	f.Draft = math.Atan(.2) * 180 / math.Pi
	f.Merge = false
	f.ContourIDs = nil
	s.Entities, s.Constraints = cad.BuildStraightSlot(d.NewID, cad.V2(-span/2, 0), cad.V2(span/2, 0), 2*r, false)
	k := .2
	if f.Reverse {
		k = -k
	}
	z0, z1 := (h-g*r)/(1+g*k), (h+g*r)/(1-g*k)
	v := inclinedConeVolume(r, k, h, g) + span*(r*(z0+z1)+k*z0*z1)
	return d, v
}

func TestNativeTangentDraftSlot(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"next", "reverse"} {
		t.Run(mode, func(t *testing.T) {
			d, v := inclinedSlot(t, mode)
			b := checkBodyHistory(t, d, nil, 2, 80000+v, 0)
			if !b.Kernel.NativeDisplay || len(b.BodyTess) != 2 || len(b.BodyTess[1].EdgeGroups) != 12 {
				t.Fatalf("missing native slot faces: %+v", b.Kernel)
			}
			faces := map[cad.SurfaceKind]int{}
			for _, face := range b.BodyTess[1].FaceGroups {
				faces[face.SurfaceKind]++
			}
			if len(faces) != 2 || faces[cad.SurfacePlane] != 4 || faces[cad.SurfaceCone] != 2 {
				t.Fatalf("slot faces: %v", faces)
			}
			arcs := 0
			for _, e := range b.BodyTess[1].EdgeGroups {
				if e.CurveKind == "ellipseArc" && !e.Ambiguous {
					arcs++
				}
			}
			if arcs != 2 {
				t.Fatalf("expected two ellipse arcs, got %d", arcs)
			}
		})
	}
}

// Each of the four supports has two walls and a neutral edge. A zero
// angle on one band converts two cones into cylinders without retiring
// the tangent edges or moving the neutral section.
func TestNativeTangentDraftSplit(t *testing.T) {
	requireOCCT(t)
	const r, span, secondary = 4.8, .4, .1
	d := cad.NewDocument()
	d.RequireExact = true
	s := &cad.Sketch{ID: "s", Plane: cad.PlaneXY()}
	s.Entities, s.Constraints = cad.BuildStraightSlot(d.NewID, cad.V2(-span/2, 0), cad.V2(span/2, 0), 2*r, false)
	f := &cad.Feature{ID: "slot", Kind: cad.FeatExtrude, SketchID: s.ID, Op: "boss", Both: true, Depth: 3, Depth2: 2, Draft2: math.Atan(secondary) * 180 / math.Pi}
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	volume := func(h, k float64) float64 {
		dr := h * k
		return h * (math.Pi*(r*r+r*dr+dr*dr/3) + span*(2*r+dr))
	}
	var prior *cad.BuildResult
	var names map[cad.TopoID]string
	for i, k := range []float64{.2, 0, -.2, .2} {
		f.Reverse = i == 2
		f.Draft = math.Atan(k) * 180 / math.Pi
		if f.Reverse {
			k = -k
		}
		slices.Reverse(s.Entities)
		want := volume(f.Depth, k) + volume(f.Depth2, secondary)
		b := checkBodyHistory(t, d, prior, 1, want, 0)
		if !b.Kernel.NativeDisplay || len(b.BodyTess) != 1 || len(b.BodyTess[0].FaceGroups) != 10 {
			t.Fatalf("i=%d missing native split slot: %+v", i, b.Kernel)
		}
		current := map[cad.TopoID]string{}
		lines, arcs := 0, 0
		for _, e := range b.BodyTess[0].EdgeGroups {
			if e.Ambiguous || current[e.ID] != "" {
				t.Fatalf("i=%d uncertain slot edge %s", i, e.ID)
			}
			current[e.ID] = e.CurveKind
			if math.Abs(e.Start.Z)+math.Abs(e.End.Z) > 1e-7 {
				continue
			}
			switch e.CurveKind {
			case "line":
				assertRelNear(t, "neutral slot span", e.Length, span, 1e-7)
				lines++
			case "arc":
				assertRelNear(t, "neutral semicircle", e.Length, math.Pi*r, 1e-7)
				arcs++
			}
		}
		if lines != 2 || arcs != 2 || len(current) != 20 || prior != nil && !maps.Equal(current, names) {
			t.Fatalf("i=%d neutral lines=%d arcs=%d edges %v -> %v", i, lines, arcs, names, current)
		}
		names, prior = current, b
	}
}
