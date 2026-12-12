package exchange

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func addRuledLoftFeature(t *testing.T, d *cad.Document, name, op string, merge bool, profileIDs ...string) *cad.Feature {
	t.Helper()
	if len(profileIDs) < 2 {
		t.Fatalf("ruled loft %q requires at least 2 profiles", name)
	}
	raw, err := json.Marshal(map[string]any{
		"id":               d.NewID("f"),
		"name":             name,
		"kind":             cad.FeatLoft,
		"op":               op,
		"merge":            merge,
		"sketchId":         profileIDs[0],
		"secondSketchId":   profileIDs[1],
		"profileSketchIds": profileIDs,
		"ruled":            true,
	})
	if err != nil {
		t.Fatalf("marshal ruled loft %q: %v", name, err)
	}
	var f cad.Feature
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("unmarshal ruled loft %q: %v", name, err)
	}
	d.Features = append(d.Features, &f)
	return &f
}

func circularFrustumMetrics(r0, r1, h float64) (vol, latArea float64) {
	vol = math.Pi * h / 3 * (r0*r0 + r0*r1 + r1*r1)
	latArea = math.Pi * (r0 + r1) * math.Hypot(h, r0-r1)
	return vol, latArea
}

func rectFrustumVolume(a0, b0, a1, b1, h float64) float64 {
	return h / 6 * (2*a0*b0 + a0*b1 + a1*b0 + 2*a1*b1)
}

func centeredRectFrustumLatArea(a0, b0, a1, b1, h float64) float64 {
	sx := math.Hypot(h, (a0-a1)/2)
	sy := math.Hypot(h, (b0-b1)/2)
	return (a0+a1)*sy + (b0+b1)*sx
}

func TestRuledHistoryLoftExchange(t *testing.T) {
	requireOCCT(t)

	cases := []struct {
		name  string
		build func(t *testing.T) (*cad.Document, multibodyExpect)
	}{
		{
			name: "CoaxialCircularFrustum",
			build: func(t *testing.T) (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				s0 := addCircleSketch(d, "Base", planeZ(0), 0, 0, 20)
				s1 := addCircleSketch(d, "Top", planeZ(24), 0, 0, 10)
				addRuledLoftFeature(t, d, "Frustum", "boss", true, s0.ID, s1.ID)
				vol, lat := circularFrustumMetrics(20, 10, 24)
				area := math.Pi*(20*20+10*10) + lat
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: 2e-2}
			},
		},
		{
			name: "TwoCoaxialCircularFrustums",
			build: func(t *testing.T) (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				s0 := addCircleSketch(d, "Bot", planeZ(0), 0, 0, 15)
				s1 := addCircleSketch(d, "Waist", planeZ(24), 0, 0, 8)
				s2 := addCircleSketch(d, "Top", planeZ(48), 0, 0, 15)
				addRuledLoftFeature(t, d, "DoubleFrustum", "boss", true, s0.ID, s1.ID, s2.ID)
				v1, lat1 := circularFrustumMetrics(15, 8, 24)
				v2, lat2 := circularFrustumMetrics(8, 15, 24)
				area := math.Pi*(15*15+15*15) + lat1 + lat2
				return d, multibodyExpect{solids: 1, volume: v1 + v2, area: area, tol: 2e-2}
			},
		},
		{
			name: "MultiSegmentRectFrustum",
			build: func(t *testing.T) (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				s0 := addRectSketch(d, "R0", planeZ(0), -25, -20, 25, 20)
				s1 := addRectSketch(d, "R1", planeZ(12), -16, -15, 16, 15)
				s2 := addRectSketch(d, "R2", planeZ(36), -9, -5, 9, 5)
				addRuledLoftFeature(t, d, "MultiRect", "boss", true, s0.ID, s1.ID, s2.ID)
				vol := rectFrustumVolume(50, 40, 32, 30, 12) + rectFrustumVolume(32, 30, 18, 10, 24)
				area := 50*40 + 18*10 +
					centeredRectFrustumLatArea(50, 40, 32, 30, 12) +
					centeredRectFrustumLatArea(32, 30, 18, 10, 24)
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: 2e-2}
			},
		},
		{
			name: "EccentricRightRectFrustum",
			build: func(t *testing.T) (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				s0 := addRectSketch(d, "Base", planeZ(0), 0, 0, 30, 20)
				s1 := addRectSketch(d, "Top", planeZ(12), 0, 0, 21, 15)
				addRuledLoftFeature(t, d, "EccentricFrustum", "boss", true, s0.ID, s1.ID)
				vol := rectFrustumVolume(30, 20, 21, 15, 12)
				sx := math.Hypot(12, 30-21)
				sy := math.Hypot(12, 20-15)
				area := 30*20 + 21*15 +
					0.5*(20+15)*(12+sx) +
					0.5*(30+21)*(12+sy)
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: 2e-2}
			},
		},
		{
			name: "CircularFrustumThroughCut",
			build: func(t *testing.T) (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				sBlock := addRectSketch(d, "Block", planeZ(0), -25, -25, 25, 25)
				sCut0 := addCircleSketch(d, "CutBot", planeZ(-6), 0, 0, 17.5)
				sCut1 := addCircleSketch(d, "CutTop", planeZ(30), 0, 0, 2.5)
				d.Features = append(d.Features, &cad.Feature{
					ID: d.NewID("f"), Name: "BaseBlock", Kind: cad.FeatExtrude, SketchID: sBlock.ID, Op: "boss", Depth: 24,
				})
				addRuledLoftFeature(t, d, "ConicalBore", "cut", false, sCut0.ID, sCut1.ID)
				// Inside z=[0,24], R(z) = 15 - (10/24)*z => R(0)=15, R(24)=5.
				cutVol, cutLat := circularFrustumMetrics(15, 5, 24)
				vol := 50*50*24 - cutVol
				area := 2*50*50 + 4*50*24 - math.Pi*(15*15+5*5) + cutLat
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: 2e-2}
			},
		},
		{
			name: "MixedMultibody",
			build: func(t *testing.T) (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				sBlock := addRectSketch(d, "MountBlock", planeZ(0), 30, -10, 50, 10)
				sC0 := addCircleSketch(d, "ConeBot", planeZ(0), 0, 0, 15)
				sC1 := addCircleSketch(d, "ConeTop", planeZ(24), 0, 0, 8)
				sR0 := addRectSketch(d, "PyrBot", planeZ(0), -45, -10, -25, 10)
				sR1 := addRectSketch(d, "PyrTop", planeZ(12), -40, -5, -30, 5)

				d.Features = append(d.Features, &cad.Feature{
					ID: d.NewID("f"), Name: "MountBlock", Kind: cad.FeatExtrude, SketchID: sBlock.ID, Op: "boss", Depth: 15,
				})
				addRuledLoftFeature(t, d, "CenterCone", "boss", false, sC0.ID, sC1.ID)
				addRuledLoftFeature(t, d, "SideFrustum", "boss", false, sR0.ID, sR1.ID)

				coneVol, coneLat := circularFrustumMetrics(15, 8, 24)
				coneArea := math.Pi*(15*15+8*8) + coneLat
				pyrVol := rectFrustumVolume(20, 20, 10, 10, 12)
				pyrArea := 20*20 + 10*10 + centeredRectFrustumLatArea(20, 20, 10, 10, 12)

				return d, multibodyExpect{
					solids: 3,
					volume: 20*20*15 + coneVol + pyrVol,
					area:   2*20*20 + 4*20*15 + coneArea + pyrArea,
					tol:    2e-2,
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, want := tc.build(t)
			build := verifyGoBuild(t, d, want)
			for _, format := range []string{"step", "iges"} {
				t.Run(format, func(t *testing.T) {
					roundTripAndReimport(t, d, build, format, want)
				})
			}
		})
	}
}
