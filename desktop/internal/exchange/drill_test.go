package exchange

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Expected volume and area are independent of both the CAD section generator
// and the mesh. Every example also checks the STEP shapes after reimport.
func TestAnalyticBlindDrills(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name  string
		point float64 // negative for legacy automatic selection
		head  string
		count int
	}{
		{"Flat", 0, "", 1}, {"Legacy118", -1, "", 1}, {"Custom135", 135, "", 1},
		{"Counterbore", 118, "step", 1}, {"TwoCountersinks", 90, "cone", 2},
		{"FourBlindPattern", 135, "cone", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cad.NewDocument()
			const w, l, h, r, depth = 100., 60., 25., 4., 12.
			plane := cad.PlaneXY()
			if tc.count == 2 {
				plane = cad.AxisAlignedPlane(cad.V3(-3, 4, 11), cad.V3(1, -2, 3))
			}
			base := addRectSketch(d, "Plate", plane, -w/2, -l/2, w/2, l/2)
			d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, Op: "boss", Depth: h, SketchID: base.ID})
			plane.Origin = plane.Origin.Add(plane.Normal().Scale(h))
			holes := &cad.Sketch{ID: d.NewID("sk"), Name: "Sites", Plane: plane}
			for j := 0; j < min(tc.count, 2); j++ {
				holes.Entities = append(holes.Entities, &cad.Entity{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(-20, -12+float64(j)*24)}})
			}
			d.Sketches = append(d.Sketches, holes)
			f := &cad.Feature{ID: d.NewID("f"), Name: "Drills", Kind: cad.FeatHole, Op: "cut", SketchID: holes.ID, HoleDiameter: 2 * r, Depth: depth}
			if tc.point >= 0 {
				f.DrillPointAngle = &tc.point
			}
			d.Features = append(d.Features, f)
			if tc.count == 4 {
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatPattern, SourceFeature: f.ID, Count: 2, Spacing: cad.V3(40, 0, 0)})
			}
			// Replacing a flat disk by a drill cone changes both lateral area
			// and volume. A counterbore adds a shelf and a second cylinder.
			vol := math.Pi * r * r * depth
			extraArea := 2 * math.Pi * r * depth
			faces, planes, cylinders := 2, 1, 1
			if tc.point != 0 {
				angle := tc.point
				if angle < 0 {
					angle = 118
				}
				tip := r / math.Tan(angle*math.Pi/360)
				vol += math.Pi * r * r * tip / 3
				extraArea += math.Pi * r * (math.Hypot(r, tip) - r)
				planes--
			}
			const R = 7.
			switch tc.head {
			case "step":
				f.Counterbore, f.CounterboreDepth = 2*R, 5
				vol += math.Pi * (R*R - r*r) * 5
				extraArea += 2 * math.Pi * (R - r) * 5
				planes++
				cylinders++
				faces += 2
			case "cone":
				f.Countersink, f.CountersinkAngle = 2*R, 90
				t := R - r
				vol += math.Pi * t * ((R*R+R*r+r*r)/3 - r*r)
				extraArea += math.Pi * ((R+r)*math.Hypot(R-r, t) - 2*r*t - R*R + r*r)
				faces++
			}
			n := float64(tc.count)
			step := evaluateAndRoundTripSTEP(t, d, analyticExpect{
				volume: w*l*h - n*vol, area: 2*(w*l+l*h+h*w) + n*extraArea,
				faces: uint32(6 + tc.count*faces), planes: uint32(6 + tc.count*planes), cylinders: uint32(tc.count * cylinders),
			})
			if tc.point != 0 && !bytes.Contains(step, []byte("CONICAL_SURFACE")) {
				t.Fatal("missing exact drill point")
			}
		})
	}
}

func TestBlindDrillFollowedByExtrudeCut(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	base := addRectSketch(d, "Base", cad.PlaneXY(), -30, -30, 30, 30)
	d.Features = append(d.Features, &cad.Feature{ID: "base", Kind: cad.FeatExtrude, Op: "boss", SketchID: base.ID, Depth: 20})
	pl := cad.PlaneXY()
	pl.Origin = cad.V3(0, 0, 20)
	pts := &cad.Sketch{ID: "sites", Plane: pl, Entities: []*cad.Entity{{ID: "p", Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(8, 0)}}}}
	d.Sketches = append(d.Sketches, pts)
	angle := 90.
	d.Features = append(d.Features, &cad.Feature{ID: "pilot", Kind: cad.FeatHole, Op: "cut", SketchID: pts.ID, HoleDiameter: 8, Depth: 10, DrillPointAngle: &angle})
	slot := addRectSketch(d, "Side", pl, -18, -6, -12, 6)
	d.Features = append(d.Features, &cad.Feature{ID: "side", Kind: cad.FeatExtrude, Op: "cut", SketchID: slot.ID, Depth: 7, Reverse: true})
	wantVol := 60.*60*20 - math.Pi*16*(10+4./3) - 6*12*7
	wantArea := 2.*(60*60+2*60*20) + math.Pi*4*(20+math.Sqrt(32)-4) + 2*(6+12)*7
	data := evaluateAndRoundTripSTEP(t, d, analyticExpect{volume: wantVol, area: wantArea, faces: 13, planes: 11, cylinders: 1})
	if !strings.Contains(string(data), "CYLINDRICAL_SURFACE") {
		t.Fatal("lost bore during history transition")
	}
}
