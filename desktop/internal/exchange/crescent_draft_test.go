package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Independent section integrals, centres (-6,0), (6,0), radii 10±.2z.
// For chord abscissa x=(144+R²-r²)/24 from the left centre, subtract
// circular caps C(R,x) and C(r,12-x) from the first disk, where
// C(r,x)=r² acos(x/r)-x sqrt(r²-x²). The matching transverse moments
// cancel. Integrate area and first moment from z=0 to 5 (or -5 to 0).
const (
	crescentVolume        = 1287.17416970164
	crescentCenter        = -8.26702827165522
	reverseCrescentVolume = 973.014904342661
	reverseCrescentCenter = -8.50067402485539
)

func nativeCrescent(t *testing.T, bore bool) *cad.Document {
	t.Helper()
	d := nativeLens(t, false)
	s, f := d.Sketches[0], d.Features[0]
	if bore {
		s.Entities = append(s.Entities, &cad.Entity{ID: "pilot", Kind: cad.EntityCircle, Radius: 2, Pts: []cad.Vec2{{X: -10, Y: 2}}})
	}
	ids, err := s.PickProfileCells([]cad.Vec2{{X: -13}})
	if err != nil || len(ids) != 1 {
		t.Fatal("select crescent", err, ids)
	}
	f.ContourIDs, f.Draft = ids, math.Atan(.2)*180/math.Pi
	return d
}

func TestNativeCrescentProtocol(t *testing.T) {
	requireOCCT(t)
	fraction, exponent := math.Frexp(crescentVolume)
	valid := []float64{18, 2, fraction, 0, float64(exponent), 0, 5, .2,
		0, 0, 0, 0, 0, 1, 1, 0, 0, 0, 0,
		-6, 0, 1, 0, 10, 6, 0, 1, 0, 10}
	plan := func(p []float64) *cad.ExactPlan {
		return &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: p}}}
	}
	var data bytes.Buffer
	r, err := Evaluate(plan(valid), "step", &data)
	if err != nil || r.Readback == nil || r.Readback.Solids != 1 || r.Readback.Planes != 2 || r.Readback.Faces != 4 || r.Readback.Cylinders != 0 || r.MassProperties == nil {
		t.Fatalf("crescent STEP %+v: %v", r, err)
	}
	checkSTEPConicEdges(t, data.Bytes(), 0, 2)
	assertRelNear(t, "crescent STEP", r.Readback.Volume, crescentVolume, 1e-7)
	assertRelNear(t, "crescent centroid", r.MassProperties.CenterOfMass.X, crescentCenter, 1e-7)
	reject := func(q []float64, reason string) {
		t.Helper()
		if _, err := Evaluate(plan(q), "", nil); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("invalid crescent, expected %q: %v (%v)", reason, err, q)
		}
	}
	for i, bad := range map[int]float64{1: 3, 2: fraction * .9, 3: 3, 4: 103, 5: -1, 6: -1, 7: 1, 11: .1, 15: 1, 17: -2, 18: .2, 21: -1, 23: -10, 24: -6, 26: -1, 28: 0} {
		p := slices.Clone(valid)
		p[i] = bad
		reject(p, "")
	}
	for _, n := range []int{17, 18, 19, 28} {
		reject(valid[:n], "")
	}
	// The cutter must keep breaking out of the stock throughout both
	// bands. An internally tangent cutter can fool only an end-volume test.
	for _, k := range []float64{.75, -.75, .8, -.8} {
		p := slices.Clone(valid)
		p[6], p[7] = 8, k
		reject(p, "相切")
		p[6], p[7], p[17], p[18] = 5, .2, 8, k
		reject(p, "相切")
	}
	// At 0.001 mm centre spacing a seemingly valid, nearly concentric
	// sliver previously failed the OCCT Boolean pcurve check after STEP.
	// Its independent volume is 0.023275194963446058 mm³. Use it to
	// ensure that the rejection is about root conditioning, not mass.
	p := slices.Clone(valid)
	m, e := math.Frexp(.023275194963446058)
	p[2], p[4], p[6], p[7], p[19], p[24] = m, float64(e), 1, .0001, -.0005, .0005
	reject(p, "交角")
	// On well separated axes OCCT can describe the same tiny taper's
	// intersections using B-splines. Preserve these verified cases.
	p = slices.Clone(valid)
	const shallow = 224.70336336448932
	m, e = math.Frexp(shallow)
	p[2], p[4], p[6], p[7] = m, float64(e), 1, .0001
	data.Reset()
	r, err = Evaluate(plan(p), "step", &data)
	if err != nil || r.Readback == nil || r.Readback.Faces != 4 || r.Readback.Solids != 1 || bytes.Count(data.Bytes(), []byte("CONICAL_SURFACE(")) != 2 {
		t.Fatalf("shallow crescent: %v %+v", err, r.Readback)
	}
	assertRelNear(t, "shallow crescent", r.Readback.Volume, shallow, 1e-7)
	p = slices.Clone(valid)
	p[24] = 14 - 1e-7
	reject(p, "相切")
	p = slices.Clone(valid)
	p[5], p[17], p[18] = 1, 2, .25
	for _, x := range []float64{-13, -7} {
		reject(append(p, x, 0, 1, 0, 2), "圆孔与外壁")
	}
}

func TestNativeCrescentDraftHistory(t *testing.T) {
	requireOCCT(t)
	for _, split := range []bool{false, true} {
		d := nativeCrescent(t, split)
		s, f := d.Sketches[0], d.Features[0]
		if split {
			f.Both, f.EndCondition, f.Depth2, f.Draft2 = true, "both", 3, 5
		}
		var prev *cad.BuildResult
		var old map[cad.TopoID]bool
		for i, angle := range []float64{10, -7, 0, 10} {
			if !split && angle == 0 {
				continue
			}
			f.Draft, f.Reverse = angle, i == 1
			s.Entity("L").Radius = []float64{10, 9, 10.8, 10}[i]
			slices.Reverse(s.Entities)
			b := d.RebuildFrom(prev)
			if err := ActivatePart(d, b, prev); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay || len(b.BodyTess) != 1 {
				t.Fatalf("split=%t i=%d: %v %+v %v", split, i, err, b.Kernel, b.Issues)
			}
			p, err := d.ExactHistory(b)
			if err != nil || len(p.Steps) != 1 || p.Steps[0].Values[0] != 18 {
				t.Fatal("crescent history", err)
			}
			q := p.Steps[0].Values
			v := math.Ldexp(q[2], int(q[4]))
			assertRelNear(t, "crescent B-Rep", b.ReportedVolume(), v, 1e-7)
			var out bytes.Buffer
			r, err := Evaluate(p, "step", &out)
			faces, cylinders, branches := uint32(4), uint32(0), 2
			if split {
				faces, branches = 8, 4
			}
			if angle == 0 {
				cylinders = 3
			}
			if err != nil || r.Readback == nil || r.MassProperties == nil || r.Readback.Solids != 1 || r.Readback.Planes != 2 || r.Readback.Faces != faces || r.Readback.Cylinders != cylinders || !bytes.Contains(out.Bytes(), []byte("CONICAL_SURFACE")) {
				t.Fatalf("split=%t angle=%g STEP %+v: %v", split, angle, r.Readback, err)
			}
			joints := branches
			if angle == 0 {
				joints -= 2 // the undrafted band has two straight generators
			}
			checkSTEPConicEdges(t, out.Bytes(), 0, joints)
			assertRelNear(t, "crescent STEP", r.Readback.Volume, v, 1e-7)
			y := 0.
			if split {
				k := math.Tan(angle * math.Pi / 180)
				if f.Reverse {
					k = -k
				}
				hole := pilotFrustum(2, k, 5) + pilotFrustum(2, math.Tan(5*math.Pi/180), 3)
				y = -2 * hole / v
			}
			assertRelNear(t, "crescent pilot", s.Plane.ToLocal(r.MassProperties.CenterOfMass).Y, y, 1e-7)
			live := map[cad.TopoID]bool{}
			ellipses := 0
			for _, edge := range b.BodyTess[0].EdgeGroups {
				if edge.Ambiguous {
					t.Fatal("ambiguous crescent edge", edge.ID)
				}
				if !strings.HasSuffix(string(edge.ID), "@j+") && !strings.HasSuffix(string(edge.ID), "@j-") {
					continue
				}
				a, b := s.Plane.ToLocal(edge.Start), s.Plane.ToLocal(edge.End)
				if a.Y*b.Y <= 0 {
					t.Fatal("crossed the centre line", edge.ID)
				}
				switch edge.CurveKind {
				case "ellipseArc":
					ellipses++
					if edge.Radius != 0 || !(edge.Length > edge.Start.Dist(edge.End)) {
						t.Fatal("lost analytical joint length", edge.ID)
					}
				case "line":
					if angle != 0 {
						t.Fatal("lost crescent joint", edge.ID)
					}
				default:
					t.Fatal("unverified crescent joint", edge.ID, edge.CurveKind)
				}
				live[edge.ID] = a.Y > 0
			}
			if ellipses != joints {
				t.Fatalf("got %d ellipses, expected %d", ellipses, joints)
			}
			if len(live) != branches || old != nil && !maps.Equal(old, live) {
				t.Fatalf("split=%t angle=%g changed roots %v -> %v", split, angle, old, live)
			}
			old, prev = live, b
		}
	}
}

func TestNativeCrescentOperations(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"boss", "cut", "mirror", "array", "sketchPattern", "right", "midplane"} {
		t.Run(mode, func(t *testing.T) {
			seed := nativeCrescent(t, false)
			s, f := seed.Sketches[0], seed.Features[0]
			s.Plane = cad.PlaneXY()
			d := cad.NewDocument()
			d.RequireExact = true
			n, vol, x := 1, crescentVolume, crescentCenter
			const plate = 60. * 40 * 18
			switch mode {
			case "boss":
				detailBlock(d, cad.PlaneXY())
				f.Merge, f.Reverse = true, true
				vol = plate + reverseCrescentVolume
				x = reverseCrescentCenter * reverseCrescentVolume / vol
			case "cut":
				detailBlock(d, cad.PlaneXY())
				f.Op = "cut"
				vol = plate - crescentVolume
				x = -crescentCenter * crescentVolume / vol
			case "mirror":
				s.Plane.Origin.X = 25
				n, vol, x = 2, 2*vol, 0
			case "array":
				n, vol, x = 2, 2*vol, x+20
			case "sketchPattern":
				n, vol, x = 2, 2*vol, (x+40)/2
			case "right":
				ids, err := s.PickProfileCells([]cad.Vec2{{X: 13}})
				if err != nil || len(ids) != 1 {
					t.Fatal(ids, err)
				}
				f.ContourIDs, x = ids, -x
			case "midplane":
				f.Midplane, f.Depth = true, 10
				vol += reverseCrescentVolume
				x = (x*crescentVolume + reverseCrescentCenter*reverseCrescentVolume) / vol
			}
			d.Sketches = append(d.Sketches, s)
			d.Features = append(d.Features, f)
			switch mode {
			case "mirror":
				d.Features = append(d.Features, &cad.Feature{ID: "mirror", Kind: cad.FeatMirror, SourceFeature: f.ID, MirrorPlane: "Right"})
			case "array":
				d.Features = append(d.Features, &cad.Feature{ID: "array", Kind: cad.FeatPattern, SourceFeature: f.ID, Count: 2, Spacing: cad.V3(40, 0, 0), IndividualBodies: true})
			case "sketchPattern":
				sites := &cad.Sketch{ID: "sites", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "site", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 40}}}}}
				d.Sketches = append(d.Sketches, sites)
				d.Features = append(d.Features, &cad.Feature{ID: "pattern", Kind: cad.FeatSketchPattern, SourceFeature: f.ID, SketchID: sites.ID, IndividualBodies: true})
			}
			checkBodyHistory(t, d, nil, n, vol, x)
		})
	}
}

// The checked-next envelope also wraps a parallel single-band crescent.
// A hand-crafted second band must still fail before any Boolean operation.
func TestNativeCrescentNext(t *testing.T) {
	requireOCCT(t)
	seed := nativeCrescent(t, false)
	s, f := seed.Sketches[0], seed.Features[0]
	s.Plane = cad.PlaneXY()
	f.EndCondition, f.Depth, f.Merge = "upToNext", 0, true
	d := cad.NewDocument()
	d.RequireExact = true
	face := cad.PlaneXY()
	face.Origin.Z = 5
	plate := addRectSketch(d, "plate", face, -30, -20, 30, 20)
	d.Sketches = append(d.Sketches, s)
	d.Features = []*cad.Feature{{ID: "plate", Kind: cad.FeatExtrude, Op: "boss", SketchID: plate.ID, Depth: 20}, f}
	const vol = 60*40*20 + crescentVolume
	b := checkBodyHistory(t, d, nil, 1, vol, crescentVolume*crescentCenter/vol)
	p, err := d.ExactHistory(b)
	if err != nil || len(p.Steps) != 2 {
		t.Fatal("missing checked operation", err)
	}
	q := p.Steps[1].Values
	if len(q) != 39 || q[0] != 10 || q[10] != 18 || q[27] != 0 || q[28] != 0 {
		t.Fatal("missing checked crescent", q)
	}
	q[27], q[28] = 1, .3
	if _, err = Evaluate(p, "", nil); err == nil || !strings.Contains(err.Error(), "需要先前实体和解析截面") {
		t.Fatalf("unchecked second band: %v", err)
	}
}

// On this 1 m part the radius changes by 2e-7 mm. OCCT may represent
// the short conic trims as splines. Each must keep its two proved
// supports and a distinct branch, including on the native display.
func TestNativeCrescentShallowJoints(t *testing.T) {
	requireOCCT(t)
	const h, k = 1000., 2e-10
	d := nativeCrescent(t, false)
	d.Sketches[0].Plane = cad.PlaneXY()
	f := d.Features[0]
	f.Depth, f.Draft = h, math.Atan(k)*180/math.Pi
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay || len(b.BodyTess) != 1 {
		t.Fatalf("shallow native crescent: %v %+v %v", err, b.Kernel, b.Issues)
	}
	p, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	rep, err := Evaluate(p, "step", &out)
	if err != nil || rep.Readback == nil || rep.Readback.Solids != 1 || rep.Readback.Faces != 4 || rep.Readback.Planes != 2 || bytes.Count(out.Bytes(), []byte("CONICAL_SURFACE(")) != 2 {
		t.Fatalf("shallow STEP: %v %+v", err, rep.Readback)
	}
	// Independent circular-cap integral, as in crescentVolume.
	assertRelNear(t, "shallow STEP volume", rep.Readback.Volume, 224700.22804184223, 1e-8)
	roots := map[string]bool{}
	for _, edge := range b.BodyTess[0].EdgeGroups {
		id := string(edge.ID)
		if !strings.HasSuffix(id, "@j+") && !strings.HasSuffix(id, "@j-") {
			continue
		}
		lo, hi, ok := edge.ConicExtent(cad.V3(0, 0, 1))
		if edge.Ambiguous || edge.CurveKind != "ellipseArc" || !ok || !(math.Abs(lo) <= 1e-9 && math.Abs(hi-h) <= 1e-9 && math.Abs(edge.Length-h) <= 1e-9) {
			t.Fatalf("lost native trim %s %s %.12g: %.12g..%.12g", id, edge.CurveKind, edge.Length, lo, hi)
		}
		sign := id[len(id)-1:]
		if _, exists := roots[sign]; exists || !(edge.Start.Y*edge.End.Y > 0) {
			t.Fatalf("ambiguous shallow joint %s", id)
		}
		roots[sign] = edge.Start.Y > 0
		item, err := (cad.MeasureTarget{Kind: "edge", Edge: cad.EdgeRef{TopoID: edge.ID}}).Resolve(b, cad.Identity4())
		if err != nil {
			t.Fatal(err)
		}
		// The joint lies in x=5*k*z/3. Offset a probe 2 mm normal to
		// that plane and recover the point at axial travel 500 mm.
		const z = h / 2
		mid := cad.V3(5*k*z/3, math.Copysign(8*math.Sqrt(1-math.Pow(k*z/6, 2)), edge.Start.Y), z)
		probe := cad.MeasureTarget{Kind: "point", Point: mid.Add(cad.V3(1, 0, -5*k/3).Unit().Scale(2))}
		pair, err := cad.MeasureItems(item, &probe)
		if err != nil || len(pair.Closest) != 2 || !(math.Abs(pair.Distance-2) <= 1e-9 && pair.Closest[0].Dist(mid) <= 1e-9) {
			t.Fatalf("midpoint of %s: %+v %v", id, pair, err)
		}
	}
	if len(roots) != 2 || roots["+"] == roots["-"] {
		t.Fatalf("lost shallow roots %v", roots)
	}
}

// R=10 and r=7 differ in binary spacing. With a 2e-7 mm radial change,
// deriving each angle independently can lose the native display despite
// both end circles being identical to their authored supports.
func TestNativeCrescentRoundedSupports(t *testing.T) {
	requireOCCT(t)
	d := nativeCrescent(t, false)
	s, f := d.Sketches[0], d.Features[0]
	s.Plane = cad.PlaneXY()
	s.Entity("R").Radius = 7
	f.Depth, f.Draft = 1000, math.Atan(2e-10)*180/math.Pi
	var roots map[cad.TopoID]bool
	var prev *cad.BuildResult
	for _, rev := range []bool{false, true} {
		f.Reverse = rev
		slices.Reverse(s.Entities)
		b := d.RebuildFrom(prev)
		if err := ActivatePart(d, b, prev); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay || len(b.BodyTess) != 1 {
			t.Fatalf("reverse=%t: %v %+v", rev, err, b.Kernel)
		}
		live := map[cad.TopoID]bool{}
		for _, edge := range b.BodyTess[0].EdgeGroups {
			if !strings.HasSuffix(string(edge.ID), "@j+") && !strings.HasSuffix(string(edge.ID), "@j-") {
				continue
			}
			if edge.Ambiguous || edge.CurveKind != "ellipseArc" || !(math.Abs(edge.Length-1000) < 1e-9) {
				t.Fatalf("native joint %s %s %.12g", edge.ID, edge.CurveKind, edge.Length)
			}
			live[edge.ID] = edge.Start.Y > 0
		}
		if len(live) != 2 || roots != nil && !maps.Equal(roots, live) {
			t.Fatalf("joint roots %v -> %v", roots, live)
		}
		roots, prev = live, b
	}
}
