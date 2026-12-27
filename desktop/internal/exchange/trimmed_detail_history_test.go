package exchange

import (
	"bytes"
	"maps"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The ends of both source curves lie outside the selected cap. The vertical
// splitter, when present, is also the revolution axis.
func trimmedCap(t *testing.T, kind cad.FeatureKind, split bool) (*cad.Document, *cad.Entity, *cad.Entity) {
	t.Helper()
	d := cad.NewDocument()
	d.RequireExact = true
	arc := &cad.Entity{ID: "arc", Kind: cad.EntityArc, Pts: []cad.Vec2{{}, {X: 12}, {X: -12}}}
	chord := &cad.Entity{ID: "chord", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -30, Y: 2}, {X: 30, Y: 2}}}
	s := &cad.Sketch{ID: "section", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{arc, chord}}
	if split {
		s.Entities = append(s.Entities, &cad.Entity{ID: "axis", Kind: cad.EntityLine, Pts: []cad.Vec2{{Y: -30}, {Y: 30}}})
	}
	ids, err := s.PickProfileCells([]cad.Vec2{cad.V2(3, 5)})
	if err != nil {
		t.Fatal(err)
	}
	f := &cad.Feature{ID: "base", Name: "Cap", Kind: kind, SketchID: s.ID, ContourIDs: ids, Op: "boss", Depth: 10}
	if kind == cad.FeatRevolve {
		f.Depth, f.Angle, f.Axis, f.AxisEntityID = 0, 360, "entity", "axis"
	}
	d.Sketches = []*cad.Sketch{s}
	d.Features = []*cad.Feature{f}
	return d, arc, chord
}

func editTrimmedCap(s *cad.Sketch, arc, chord *cad.Entity, r, q float64, reorder bool) {
	if reorder {
		slices.Reverse(s.Entities)
		slices.Reverse(chord.Pts)
		arc.CW = !arc.CW
	}
	if arc.CW {
		r = -r
	}
	arc.Pts[1].X, arc.Pts[2].X = r, -r
	chord.Pts[0].Y, chord.Pts[1].Y = q, q
}

// Dropping the chord out of the circular boundary must invalidate both
// features. Undo by restoring the saved document against that failed build.
func invalidateTrimmedCap(t *testing.T, d *cad.Document, chord *cad.Entity, prev *cad.BuildResult, vol, x float64) {
	t.Helper()
	saved, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	q := chord.Pts[0].Y
	chord.Pts[0].Y, chord.Pts[1].Y = 40, 40
	broken := d.RebuildFrom(prev)
	if err := ActivatePart(d, broken, prev); err == nil || broken.HasNativeSolid() {
		t.Fatal("vanished contour retained a native result", err)
	}
	// Reselect a geometrically identical cap built from a replacement line.
	// The old reference to its wall or corner must remain unresolved.
	chord.ID = "replacement"
	chord.Pts[0].Y, chord.Pts[1].Y = q, q
	ids, err := d.Sketches[0].PickProfileCells([]cad.Vec2{cad.V2(3, 5)})
	if err != nil {
		t.Fatal(err)
	}
	d.Features[0].ContourIDs = ids
	lost := d.RebuildFrom(broken)
	if d.Features[0].Error != "" || len(lost.Issues) == 0 {
		t.Fatalf("expected a valid cap and unresolved detail, got %v / %v", d.Features[0].Error, lost.Issues)
	}
	if err := ActivatePart(d, lost, broken); err == nil || lost.HasNativeSolid() {
		t.Fatal("orphaned detail accepted a replacement wall", err)
	}
	restored, err := cad.UnmarshalDocument(saved)
	if err != nil {
		t.Fatal(err)
	}
	checkBodyHistory(t, restored, lost, 1, vol, x)
}

func TestNativeTrimmedDetailDrill(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []cad.FeatureKind{cad.FeatExtrude, cad.FeatRevolve} {
		t.Run(string(kind), func(t *testing.T) {
			d, arc, chord := trimmedCap(t, kind, kind == cad.FeatRevolve)
			base := d.Features[0]
			initial := d.Rebuild()
			if len(initial.Issues) > 0 || len(initial.BodyTess) != 1 {
				t.Fatal(initial.Issues)
			}
			var face cad.TopoID
			for _, fg := range initial.BodyTess[0].FaceGroups {
				if fg.Planar && fg.Normal.Y < -.999 {
					face = fg.ID
				}
			}
			if face == "" {
				t.Fatal("missing wall from trimmed chord", initial.BodyTess[0].FaceGroups)
			}
			normal := cad.V3(0, -1, 0)
			sk := &cad.Sketch{ID: "site", Plane: cad.AxisAlignedPlane(cad.V3(0, 2, 4), normal),
				SupportRef: &cad.SupportRef{Kind: "face", Face: &cad.FaceRef{TopoID: face}},
				Entities:   []*cad.Entity{{ID: "center", Kind: cad.EntityPoint, Pts: []cad.Vec2{{}}}}}
			flat := 0.
			drill := &cad.Feature{ID: "bore", Name: "Blind hole", Kind: cad.FeatHole, Op: "cut", SketchID: sk.ID, HoleDiameter: 2, Depth: 2, DrillPointAngle: &flat}
			d.Sketches = append(d.Sketches, sk)
			d.Features = append(d.Features, drill)
			names := maps.Clone(base.ProfileNames)
			if len(names) < 2 {
				t.Fatal("missing wall provenance", names)
			}
			var prev *cad.BuildResult
			var volume float64
			for i, r := range []float64{12, 15, 15, 12} {
				q := 2.
				if r == 15 {
					q = 3
				}
				editTrimmedCap(d.Sketches[0], arc, chord, r, q, i == 1)
				drill.Suppressed = i == 2
				volume = (r*r*math.Acos(q/r) - q*math.Sqrt(r*r-q*q)) * base.Depth
				if kind == cad.FeatRevolve {
					volume = math.Pi / 3 * (r - q) * (r - q) * (2*r + q)
				}
				if !drill.Suppressed {
					volume -= math.Pi * drill.Depth
				}
				prev = checkBodyHistory(t, d, prev, 1, volume, 0)
				want := cad.V3(0, q, 4)
				ref := sk.SupportRef.Face
				if ref.TopoID != face || !maps.Equal(base.ProfileNames, names) || sk.Plane.Origin.Dist(want) > 1e-8 || ref.Point.Dist(want) > 1e-8 || ref.Normal.Dist(normal) > 1e-8 {
					t.Fatalf("support drift at R=%g: %+v, %+v, %v => %v", r, sk.Plane, ref, names, base.ProfileNames)
				}
			}
			invalidateTrimmedCap(t, d, chord, prev, volume, 0)
		})
	}
}

// Cutting the corner next to the two straight walls of a half-cap changes
// its volume and first moment about the Y axis by known amounts.
func TestNativeTrimmedDetailCorner(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []cad.FeatureKind{cad.FeatFillet, cad.FeatChamfer} {
		t.Run(string(kind), func(t *testing.T) {
			d, arc, chord := trimmedCap(t, cad.FeatExtrude, true)
			base := d.Features[0]
			const a = 2.
			detail := &cad.Feature{Kind: kind}
			if kind == cad.FeatFillet {
				detail.Radius = a
			} else {
				detail.Distance = a
			}
			addDetail(t, d, detail, 1, func(e cad.EdgeGroup) bool {
				return math.Abs(e.Start.Z-e.End.Z) > base.Depth-.001 && math.Hypot(e.Start.X, e.Start.Y-2) < 1e-7
			})
			edge := detail.Edges[0].TopoID
			var prev *cad.BuildResult
			var volume, x float64
			for i, r := range []float64{12, 15, 12} {
				q := 2.
				base.Depth = 10
				if i == 1 {
					q, base.Depth = 3, 14
				}
				editTrimmedCap(d.Sketches[0], arc, chord, r, q, i == 1)
				area := (r*r*math.Acos(q/r) - q*math.Sqrt(r*r-q*q)) / 2
				moment := r*r*r/3 - r*r*q/2 + q*q*q/6
				if kind == cad.FeatFillet {
					area -= (1 - math.Pi/4) * a * a
					moment -= (5./6 - math.Pi/4) * a * a * a
				} else {
					area -= a * a / 2
					moment -= a * a * a / 6
				}
				volume, x = area*base.Depth, moment/area
				prev = checkBodyHistory(t, d, prev, 1, volume, x)
				if len(detail.Edges) != 1 || detail.Edges[0].TopoID != edge {
					t.Fatalf("corner selection changed from %s to %v", edge, detail.Edges)
				}
			}
			invalidateTrimmedCap(t, d, chord, prev, volume, x)
		})
	}
}

// Keep the original v8 document, including the old contour key, the
// secondary sketch's wall name and a downstream face-supported blind hole.
func TestNativeTrimmedLegacySecantHole(t *testing.T) {
	requireOCCT(t)
	raw, err := os.ReadFile("../../testdata/advanced/legacy-secant-hole.osd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	d.RequireExact = true
	s := d.Sketch("sk")
	var prev *cad.BuildResult
	for i, r := range []float64{5, 6, 4.7} {
		if i > 0 {
			s.Entity("cut").Pts = []cad.Vec2{{X: 8, Y: 3}, {X: -8, Y: 3}}
			s.Entity("rim").Radius = r
			slices.Reverse(s.Entities)
		}
		b := d.RebuildFrom(prev)
		if err := ActivatePart(d, b, prev); err != nil || len(b.Issues) != 0 || b.Kernel.Source != "occt" || b.Kernel.Metrics.Solids != 2 {
			t.Fatal(r, err, b.Issues, b.Kernel)
		}
		volume := 3*(r*r*math.Acos(3/r)-3*math.Sqrt(r*r-9)+4*math.Pi) - math.Pi/32
		assertRelNear(t, "drilled cap and disk", b.ReportedVolume(), volume, 1e-7)
		data, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		reopened, rb, err := cad.OpenDocument(data)
		if err != nil || len(rb.Issues) != 0 {
			t.Fatal("reopen", err)
		}
		plan, err := reopened.ExactHistory(rb)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		report, err := Evaluate(plan, "step", &out)
		if err != nil || report.Readback == nil || report.Readback.Solids != 2 || report.MassProperties == nil || out.Len() == 0 {
			t.Fatal("STEP after migration", err)
		}
		assertRelNear(t, "STEP volume", report.Readback.Volume, volume, 1e-7)
		// Only the disk at x=-12 and the removed cylinder at x=1
		// contribute to the first moment about the YZ plane.
		x := (-144*math.Pi - math.Pi/32) / volume
		assertRelNear(t, "blind hole support", report.MassProperties.CenterOfMass.X, x, 1e-7)
		prev = b
	}
}
