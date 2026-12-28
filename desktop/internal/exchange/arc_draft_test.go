package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Integrate the exact circular segment area independently of the cone tool.
func arcDraftVolume(radius, chord, slope, z0, z1 float64) float64 {
	primitive := func(z float64) float64 {
		r, q := radius+slope*z, chord+slope*z
		h := math.Sqrt(r*r - q*q)
		area := r*r*(math.Pi/2+math.Asin(q/r)) + q*h
		return r*area/3 - 2*h*h*h/9
	}
	return (primitive(z1) - primitive(z0)) / slope
}

func TestNativeArcDraft(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []string{"direct", "selected"} {
		t.Run(kind, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			center, u := cad.V2(3, -7), cad.V2(.8, .6)
			r := 10.
			line := &cad.Entity{ID: "chord", Kind: cad.EntityLine}
			arc := &cad.Entity{ID: "circle", Kind: cad.EntityArc, Radius: r}
			s := &cad.Sketch{ID: "sk", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{line, arc}}
			if kind == "direct" {
				s.Support = ""
				s.Plane = cad.AxisAlignedPlane(cad.V3(8, -12, 30), cad.V3(-.4, 1, .3))
			}
			f := &cad.Feature{ID: "segment", Kind: cad.FeatExtrude, SketchID: s.ID, Op: "boss", Depth: 5, Draft: 11}
			d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
			var prior *cad.BuildResult
			var names map[string]cad.TopoID
			var edges map[cad.TopoID]string
			for i, k := range []float64{0, 3, -4, 6} {
				base := center.Sub(u.Perp().Scale(k))
				h := math.Sqrt(r*r - k*k)
				arc.Pts = []cad.Vec2{center, base.Add(u.Scale(h)), base.Sub(u.Scale(h))}
				if kind == "selected" {
					h = 15
					arc.Kind, arc.Pts = cad.EntityCircle, []cad.Vec2{center}
				}
				line.Pts = []cad.Vec2{base.Sub(u.Scale(h)), base.Add(u.Scale(h))}
				if i%2 == 1 {
					slices.Reverse(line.Pts)
				}
				if kind == "selected" && i == 0 {
					ids, err := s.PickProfileCells([]cad.Vec2{center.Add(u.Perp().Scale(6))})
					if err != nil {
						t.Fatal(err)
					}
					f.ContourIDs = ids
				}
				slices.Reverse(s.Entities)
				z0, z1 := 0., f.Depth
				f.Reverse, f.Midplane = i == 1, i == 2
				if f.Reverse {
					z0, z1 = -f.Depth, 0
				}
				if f.Midplane {
					z0, z1 = -f.Depth/2, f.Depth/2
					f.Draft = -8
				}
				if i == 3 {
					f.Both, f.Depth2, f.Draft = true, 3, 6
					z0 = -f.Depth2
				}
				b := d.RebuildFrom(prior)
				if err := ActivatePart(d, b, prior); err != nil || b.Kernel.Source != "occt" || !b.HasNativeSolid() || b.Kernel.Metrics == nil {
					t.Fatalf("k=%g source %+v: %v, build %q, feature %q", k, b.Kernel, err, b.Error, f.Error)
				}
				if len(f.ProfileNames) != 2 || i != 0 && !maps.Equal(names, f.ProfileNames) {
					t.Fatalf("k=%g wall names changed: %v -> %v", k, names, f.ProfileNames)
				}
				names = maps.Clone(f.ProfileNames)
				current := map[cad.TopoID]string{}
				counts := map[string]int{}
				for _, e := range b.BodyTess[0].EdgeGroups {
					if e.Ambiguous {
						t.Fatalf("ambiguous seam %s", e.ID)
					}
					current[e.ID] = e.CurveKind
					counts[e.CurveKind]++
				}
				if !b.Kernel.NativeDisplay || counts["line"] != 2 || counts["arc"] != 2 || counts["polyline"] != 2 ||
					len(current) != 6 || i != 0 && !maps.Equal(edges, current) {
					t.Fatalf("k=%g native=%t edge correspondence %v -> %v", k, b.Kernel.NativeDisplay, edges, current)
				}
				edges = current
				want := arcDraftVolume(r, k, math.Tan(f.Draft*math.Pi/180), z0, z1)
				m := b.Kernel.Metrics
				if m.Solids != 1 || m.Faces != 4 || m.Planes != 3 || m.Cylinders != 0 {
					t.Fatalf("k=%g split or missing analytic walls: %+v", k, m)
				}
				assertRelNear(t, "OCCT arc draft volume", m.Volume, want, 1e-7)
				plan, err := d.ExactHistory(b)
				if err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				report, err := Evaluate(plan, "step", &buf)
				if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Faces != 4 || report.Readback.Planes != 3 || !bytes.Contains(buf.Bytes(), []byte("CONICAL_SURFACE")) {
					t.Fatalf("k=%g STEP readback %+v: %v", k, report.Readback, err)
				}
				assertRelNear(t, "STEP arc draft volume", report.Readback.Volume, want, 2e-6)
				prior = b
			}
		})
	}
}

func TestNativeArcDraftPattern(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	center := cad.V2(10, 0)
	disk := &cad.Entity{ID: "circle", Kind: cad.EntityCircle, Radius: 6, Pts: []cad.Vec2{center}}
	line := &cad.Entity{ID: "split", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(10, -12), cad.V2(10, 12)}}
	s := &cad.Sketch{ID: "sk", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{disk, line}}
	ids, err := s.PickProfileCells([]cad.Vec2{cad.V2(12, 0)})
	if err != nil {
		t.Fatal(err)
	}
	sites := &cad.Sketch{ID: "sites", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
		{ID: "target", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 45}}},
	}}
	f := &cad.Feature{ID: "seed", Kind: cad.FeatExtrude, SketchID: s.ID, ContourIDs: ids, Op: "boss", Depth: 4, Draft: 23}
	pattern := &cad.Feature{ID: "pattern", Kind: cad.FeatSketchPattern, SketchID: sites.ID, SourceFeature: f.ID, IndividualBodies: true}
	d.Sketches, d.Features = []*cad.Sketch{s, sites}, []*cad.Feature{f, pattern}
	var b *cad.BuildResult
	for _, angle := range []float64{23, -27} {
		f.Draft = angle
		r := disk.Radius
		slope := math.Tan(angle * math.Pi / 180)
		vol := arcDraftVolume(r, 0, slope, 0, f.Depth)
		h := math.Sqrt(r * (r + 2*slope*f.Depth))
		moment := 2 * (math.Pow(h, 5) - math.Pow(r, 5)) / (15 * r * slope)
		b = checkBodyHistory(t, d, b, 2, 2*vol, (center.X+moment/vol+45)/2)
	}
}

func TestNativeArcDraftBoolean(t *testing.T) {
	requireOCCT(t)
	for _, name := range []string{"cut", "boss", "upToNext"} {
		t.Run(name, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			op := name
			pl := cad.PlaneXY()
			if name == "upToNext" {
				pl.Origin.Z, op = 5, "boss"
			}
			detailBlock(d, pl)
			s := &cad.Sketch{ID: "sk", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
				{ID: "chord", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -8}, {X: 8}}},
				{ID: "rim", Kind: cad.EntityArc, Radius: 8, Pts: []cad.Vec2{{}, {X: 8}, {X: -8}}},
			}}
			feature := &cad.Feature{ID: "draft", Kind: cad.FeatExtrude, SketchID: s.ID, Op: op, Merge: op == "boss", Reverse: op == "boss", Depth: 5, Draft: 11}
			if name == "upToNext" {
				feature.Reverse, feature.EndCondition = false, "upToNext"
			} else if name == "cut" {
				feature.EndCondition = "offsetFromSurface"
				feature.TargetFaces = []cad.FaceRef{{Point: cad.V3(0, 0, 10), Normal: cad.V3(0, 0, 1)}}
			}
			d.Sketches = append(d.Sketches, s)
			d.Features = append(d.Features, feature)
			slope := math.Tan(feature.Draft * math.Pi / 180)
			total := 60. * 40 * 18
			if name == "upToNext" {
				total += arcDraftVolume(8, 0, slope, 0, 5)
			} else if op == "boss" {
				total += arcDraftVolume(8, 0, slope, -5, 0)
			} else {
				total -= arcDraftVolume(8, 0, slope, 0, 5)
			}
			checkBodyHistory(t, d, nil, 1, total, 0)
		})
	}
}
