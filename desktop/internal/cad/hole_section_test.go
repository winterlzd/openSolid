package cad

import (
	"fmt"
	"math"
	"testing"
)

// holeSectionStats summarizes the intersection of a mesh with the plane
// perpendicular to dir at axial coordinate depth: (p - origin)·dir == depth.
type holeSectionStats struct {
	maxRadius float64
	points    int
}

// measureHoleSection intersects every triangle of m with the plane
// (p - origin)·dir = depth and returns the maximum radial distance from the
// hole axis (origin + t*dir). It does not depend on mesh segment count or
// vertex ordering.
func measureHoleSection(m *Mesh, origin, dir Vec3, depth float64) (holeSectionStats, bool) {
	axis := dir.Unit()
	const eps = 1e-7

	var stats holeSectionStats
	record := func(p Vec3) {
		rel := p.Sub(origin)
		axial := rel.Dot(axis)
		radial := rel.Sub(axis.Scale(axial)).Len()
		if radial > stats.maxRadius {
			stats.maxRadius = radial
		}
		stats.points++
	}

	for _, tri := range m.Tris {
		verts := [3]Vec3{m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]}
		dist := [3]float64{
			verts[0].Sub(origin).Dot(axis) - depth,
			verts[1].Sub(origin).Dot(axis) - depth,
			verts[2].Sub(origin).Dot(axis) - depth,
		}
		for i := 0; i < 3; i++ {
			j := (i + 1) % 3
			di, dj := dist[i], dist[j]
			if math.Abs(di) <= eps {
				record(verts[i])
			}
			if (di < -eps && dj > eps) || (di > eps && dj < -eps) {
				t := -di / (dj - di)
				pt := verts[i].Add(verts[j].Sub(verts[i]).Scale(t))
				record(pt)
			}
		}
	}
	return stats, stats.points > 0
}

// axialExtent returns the minimum and maximum projection of mesh vertices along
// dir relative to origin.
func axialExtent(m *Mesh, origin, dir Vec3) (minT, maxT float64) {
	axis := dir.Unit()
	minT = math.Inf(1)
	maxT = math.Inf(-1)
	for _, v := range m.Verts {
		t := v.Sub(origin).Dot(axis)
		if t < minT {
			minT = t
		}
		if t > maxT {
			maxT = t
		}
	}
	return minT, maxT
}

// assertClosedWatertight checks mesh closedness, outward orientation, positive
// volume, and balanced directed half-edges.
func assertClosedWatertight(t *testing.T, label string, m *Mesh) {
	t.Helper()
	if m == nil {
		t.Fatalf("%s: mesh is nil", label)
	}
	d := m.Diagnose()
	if d.Triangles == 0 {
		t.Fatalf("%s: mesh has 0 triangles", label)
	}
	if d.Volume <= 1e-6 {
		t.Fatalf("%s: mesh volume %.6f is not positive", label, d.Volume)
	}
	if d.Inverted {
		t.Fatalf("%s: mesh is inverted (signed volume %.6f)", label, m.SignedVolume())
	}
	if d.OpenEdges != 0 {
		t.Fatalf("%s: mesh is not closed: %d open edges (triangles=%d vol=%.3f)", label, d.OpenEdges, d.Triangles, d.Volume)
	}

	type dirEdge struct{ a, b int }
	counts := make(map[dirEdge]int, len(m.Tris)*3)
	for _, tri := range m.Tris {
		counts[dirEdge{tri[0], tri[1]}]++
		counts[dirEdge{tri[1], tri[2]}]++
		counts[dirEdge{tri[2], tri[0]}]++
	}
	unmatched := 0
	nonManifold := 0
	for e, c := range counts {
		rev := counts[dirEdge{e.b, e.a}]
		if rev != c {
			unmatched++
		}
		if c > 1 || rev > 1 {
			nonManifold++
		}
	}
	if unmatched != 0 || nonManifold != 0 {
		t.Fatalf("%s: mesh topology invalid: %d unbalanced half-edges, %d non-manifold half-edges", label, unmatched, nonManifold)
	}
}

func assertSectionRadius(t *testing.T, label string, m *Mesh, origin, dir Vec3, depth, wantR float64) float64 {
	t.Helper()
	sec, ok := measureHoleSection(m, origin, dir, depth)
	if !ok {
		t.Fatalf("%s: no cross-section found at depth %.3f (want radius %.3f)", label, depth, wantR)
	}
	tol := math.Max(0.05, wantR*0.02)
	if math.Abs(sec.maxRadius-wantR) > tol {
		t.Errorf("%s: radius at depth %.3f = %.4f, want %.4f (diff %.4f, tol %.4f)",
			label, depth, sec.maxRadius, wantR, sec.maxRadius-wantR, tol)
	}
	return sec.maxRadius
}

func assertNoSection(t *testing.T, label string, m *Mesh, origin, dir Vec3, depth float64) {
	t.Helper()
	if sec, ok := measureHoleSection(m, origin, dir, depth); ok {
		t.Errorf("%s: expected no geometry at depth %.3f, found section with maxRadius %.4f", label, depth, sec.maxRadius)
	}
}

func assertConeIncludedAngle(t *testing.T, label string, m *Mesh, origin, dir Vec3, t1, t2, wantAngleDeg float64) {
	t.Helper()
	s1, ok1 := measureHoleSection(m, origin, dir, t1)
	s2, ok2 := measureHoleSection(m, origin, dir, t2)
	if !ok1 || !ok2 {
		t.Fatalf("%s: missing section for cone angle measurement (t1=%.3f ok=%v, t2=%.3f ok=%v)", label, t1, ok1, t2, ok2)
	}
	dr := s1.maxRadius - s2.maxRadius
	dt := t2 - t1
	if dr <= 0 || dt <= 0 {
		t.Errorf("%s: cone does not taper between t=%.3f (r=%.4f) and t=%.3f (r=%.4f)", label, t1, s1.maxRadius, t2, s2.maxRadius)
		return
	}
	gotAngle := 2 * math.Atan2(dr, dt) * 180 / math.Pi
	if math.Abs(gotAngle-wantAngleDeg) > 2.0 {
		t.Errorf("%s: cone included angle between t=%.3f and t=%.3f = %.2f deg, want %.2f deg (r1=%.4f, r2=%.4f)",
			label, t1, t2, gotAngle, wantAngleDeg, s1.maxRadius, s2.maxRadius)
	}
}

func drillTipHeight(dia float64) float64 {
	return (dia / 2) / math.Tan(59.0*math.Pi/180.0)
}

func holeSketch(plane Plane, center Vec2, useCircle bool) *Sketch {
	ent := &Entity{ID: "h1", Kind: EntityPoint, Pts: []Vec2{center}}
	if useCircle {
		ent = &Entity{ID: "h1", Kind: EntityCircle, Pts: []Vec2{center}, Radius: 1.0}
	}
	return &Sketch{
		ID:       "sk_hole",
		Plane:    plane,
		Entities: []*Entity{ent},
	}
}

func TestHoleSectionSimpleThroughAndBlind(t *testing.T) {
	plane := Plane{Origin: V3(0, 0, 20), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
	center2D := V2(6, -4)
	sk := holeSketch(plane, center2D, false)
	surfPt := plane.ToWorld(center2D)
	dir := plane.Normal().Scale(-1)

	t.Run("ThroughDifferentSceneScales", func(t *testing.T) {
		dia := 8.0
		for _, throughDepth := range []float64{20, 120} {
			label := fmt.Sprintf("simple-through-td%.0f", throughDepth)
			cutter, err := BuildHoleWizardCutter(&Feature{
				ID: "f_st", Kind: FeatHole, HoleType: "hole",
				HoleDiameter: dia, Through: true,
			}, sk, throughDepth)
			if err != nil {
				t.Fatalf("%s: BuildHoleWizardCutter error: %v", label, err)
			}
			assertClosedWatertight(t, label, cutter)

			minT, maxT := axialExtent(cutter, surfPt, dir)
			if math.Abs(minT) > 1e-7 {
				t.Errorf("%s: cutter must start at the support (minT = 0), got %.4f", label, minT)
			}
			if math.Abs(maxT-throughDepth) > 0.05 {
				t.Errorf("%s: effective depth maxT = %.4f, want %.4f", label, maxT, throughDepth)
			}

			for _, d := range []float64{0, throughDepth * 0.25, throughDepth * 0.5, throughDepth - 0.1} {
				assertSectionRadius(t, label, cutter, surfPt, dir, d, dia/2)
			}
			assertNoSection(t, label, cutter, surfPt, dir, throughDepth+0.1)
		}
	})

	t.Run("ShallowBlindWithoutDrillTip", func(t *testing.T) {
		dia := 10.0
		depth := 2.5 // <= dia*0.3 (3.0), no drill point
		label := "simple-shallow-blind"
		cutter, err := BuildHoleWizardCutter(&Feature{
			ID: "f_sb", Kind: FeatHole, HoleType: "hole",
			HoleDiameter: dia, Depth: depth,
		}, sk, 40)
		if err != nil {
			t.Fatalf("%s: BuildHoleWizardCutter error: %v", label, err)
		}
		assertClosedWatertight(t, label, cutter)

		_, maxT := axialExtent(cutter, surfPt, dir)
		if math.Abs(maxT-depth) > 0.05 {
			t.Errorf("%s: effective depth maxT = %.4f, want %.4f", label, maxT, depth)
		}
		assertSectionRadius(t, label, cutter, surfPt, dir, 0, dia/2)
		assertSectionRadius(t, label, cutter, surfPt, dir, depth*0.5, dia/2)
		assertNoSection(t, label, cutter, surfPt, dir, depth+0.1)
	})

	t.Run("DeepBlindWith118DegDrillTip", func(t *testing.T) {
		dia := 8.0
		depth := 12.0
		tipH := drillTipHeight(dia)
		for _, throughDepth := range []float64{30, 180} {
			label := fmt.Sprintf("simple-blind-tip-td%.0f", throughDepth)
			cutter, err := BuildHoleWizardCutter(&Feature{
				ID: "f_db", Kind: FeatHole, HoleType: "hole",
				HoleDiameter: dia, Depth: depth,
			}, sk, throughDepth)
			if err != nil {
				t.Fatalf("%s: BuildHoleWizardCutter error: %v", label, err)
			}
			assertClosedWatertight(t, label, cutter)

			minT, maxT := axialExtent(cutter, surfPt, dir)
			if math.Abs(minT) > 1e-7 {
				t.Errorf("%s: cutter must start at the support, got minT=%.4f", label, minT)
			}
			wantTotal := depth + tipH
			if math.Abs(maxT-wantTotal) > 0.05 {
				t.Errorf("%s: effective depth maxT = %.4f, want %.4f (depth %.2f + tipH %.4f)", label, maxT, wantTotal, depth, tipH)
			}

			// Cylindrical shank
			assertSectionRadius(t, label, cutter, surfPt, dir, 0, dia/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, depth*0.5, dia/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, depth-0.1, dia/2)

			// 118-degree drill tip taper
			for _, frac := range []float64{0.2, 0.5, 0.8} {
				z := depth + tipH*frac
				wantR := (dia / 2) * (1 - frac)
				assertSectionRadius(t, label, cutter, surfPt, dir, z, wantR)
			}
			assertConeIncludedAngle(t, label, cutter, surfPt, dir, depth+tipH*0.15, depth+tipH*0.85, 118.0)
			assertNoSection(t, label, cutter, surfPt, dir, wantTotal+0.1)
		}
	})
}

func TestHoleSectionCounterbore(t *testing.T) {
	plane := Plane{Origin: V3(0, 0, 25), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
	center2D := V2(-5, 8)
	sk := holeSketch(plane, center2D, false)
	surfPt := plane.ToWorld(center2D)
	dir := plane.Normal().Scale(-1)

	// ISO M6 counterbore: dia=6.6, cb=11.0, cbd=6.0
	const (
		dia = 6.6
		cb  = 11.0
		cbd = 6.0
	)

	t.Run("BlindCounterboreScaleIndependence", func(t *testing.T) {
		depth := 14.0
		tipH := drillTipHeight(dia)
		for _, throughDepth := range []float64{30, 160} {
			label := fmt.Sprintf("cb-blind-td%.0f", throughDepth)
			cutter, err := BuildHoleWizardCutter(&Feature{
				ID: "f_cb_b", Kind: FeatHole,
				HoleStandard: "ISO", HoleSize: "M6", HoleType: "counterbore",
				Depth: depth,
			}, sk, throughDepth)
			if err != nil {
				t.Fatalf("%s: BuildHoleWizardCutter error: %v", label, err)
			}
			assertClosedWatertight(t, label, cutter)

			// Entry and counterbore zone
			assertSectionRadius(t, label, cutter, surfPt, dir, 0, cb/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, cbd*0.5, cb/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, cbd-0.1, cb/2)

			// Bore shank below counterbore step
			assertSectionRadius(t, label, cutter, surfPt, dir, cbd+0.2, dia/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, depth-0.1, dia/2)

			// 118-degree blind drill tip
			assertSectionRadius(t, label, cutter, surfPt, dir, depth+tipH*0.5, dia/4)
			assertConeIncludedAngle(t, label, cutter, surfPt, dir, depth+tipH*0.15, depth+tipH*0.85, 118.0)

			_, maxT := axialExtent(cutter, surfPt, dir)
			if math.Abs(maxT-(depth+tipH)) > 0.05 {
				t.Errorf("%s: effective depth maxT = %.4f, want %.4f", label, maxT, depth+tipH)
			}
			assertNoSection(t, label, cutter, surfPt, dir, depth+tipH+0.1)
		}
	})

	t.Run("ThroughCounterbore", func(t *testing.T) {
		for _, throughDepth := range []float64{25, 120} {
			label := fmt.Sprintf("cb-through-td%.0f", throughDepth)
			cutter, err := BuildHoleWizardCutter(&Feature{
				ID: "f_cb_t", Kind: FeatHole,
				HoleStandard: "ISO", HoleSize: "M6", HoleType: "counterbore",
				Through: true,
			}, sk, throughDepth)
			if err != nil {
				t.Fatalf("%s: BuildHoleWizardCutter error: %v", label, err)
			}
			assertClosedWatertight(t, label, cutter)

			assertSectionRadius(t, label, cutter, surfPt, dir, 0, cb/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, cbd-0.1, cb/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, cbd+0.2, dia/2)
			assertSectionRadius(t, label, cutter, surfPt, dir, throughDepth-0.1, dia/2)
			assertNoSection(t, label, cutter, surfPt, dir, throughDepth+0.1)

			_, maxT := axialExtent(cutter, surfPt, dir)
			if math.Abs(maxT-throughDepth) > 0.05 {
				t.Errorf("%s: effective depth maxT = %.4f, want %.4f", label, maxT, throughDepth)
			}
		}
	})
}

func TestHoleSectionCountersinkEntryAndAngleScaleIndependence(t *testing.T) {
	plane := Plane{Origin: V3(0, 0, 30), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
	center2D := V2(3, 5)
	sk := holeSketch(plane, center2D, false)
	surfPt := plane.ToWorld(center2D)
	dir := plane.Normal().Scale(-1)

	cases := []struct {
		name      string
		feat      Feature
		dia       float64
		cs        float64
		angleDeg  float64
		blind     bool
		depth     float64
		throughDs []float64
	}{
		{
			name: "ISO_M6_90deg_Blind",
			feat: Feature{
				ID: "cs_iso_b", Kind: FeatHole,
				HoleStandard: "ISO", HoleSize: "M6", HoleType: "countersink",
				Depth: 14,
			},
			dia: 6.6, cs: 13.2, angleDeg: 90.0, blind: true, depth: 14,
			throughDs: []float64{25, 80, 200},
		},
		{
			name: "ANSI_10_82deg_Through",
			feat: Feature{
				ID: "cs_ansi_t", Kind: FeatHole,
				HoleStandard: "ANSI", HoleSize: "#10", HoleType: "countersink",
				Through: true,
			},
			dia: 5.10, cs: 10.5, angleDeg: 82.0, blind: false,
			throughDs: []float64{20, 100, 240},
		},
		{
			name: "Custom_100deg_Blind",
			feat: Feature{
				ID: "cs_cust_b", Kind: FeatHole, HoleType: "countersink",
				HoleDiameter: 8.0, Countersink: 16.0, CountersinkAngle: 100.0,
				Depth: 15,
			},
			dia: 8.0, cs: 16.0, angleDeg: 100.0, blind: true, depth: 15,
			throughDs: []float64{30, 150},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			halfRad := (tc.angleDeg / 2) * math.Pi / 180
			coneDepth := (tc.cs/2 - tc.dia/2) / math.Tan(halfRad)

			var entryRadii []float64
			for _, td := range tc.throughDs {
				label := fmt.Sprintf("%s-td%.0f", tc.name, td)
				f := tc.feat
				cutter, err := BuildHoleWizardCutter(&f, sk, td)
				if err != nil {
					t.Fatalf("%s: BuildHoleWizardCutter error: %v", label, err)
				}
				assertClosedWatertight(t, label, cutter)

				// 1. Entry radius at workpiece surface (t = 0) must equal cs/2 regardless of throughDepth.
				r0 := assertSectionRadius(t, label, cutter, surfPt, dir, 0, tc.cs/2)
				entryRadii = append(entryRadii, r0)

				// 2. Interior conical sections must follow r(t) = cs/2 - t*tan(angle/2).
				for _, frac := range []float64{0.2, 0.5, 0.8} {
					z := coneDepth * frac
					wantR := tc.cs/2 - z*math.Tan(halfRad)
					assertSectionRadius(t, label, cutter, surfPt, dir, z, wantR)
				}

				// 3. Included cone angle measured from two sections must match angleDeg.
				assertConeIncludedAngle(t, label, cutter, surfPt, dir, coneDepth*0.15, coneDepth*0.85, tc.angleDeg)

				// 4. Cylindrical shank below countersink.
				assertSectionRadius(t, label, cutter, surfPt, dir, coneDepth+0.25, tc.dia/2)

				// 5. Effective depth and blind drill tip.
				_, maxT := axialExtent(cutter, surfPt, dir)
				if tc.blind {
					tipH := drillTipHeight(tc.dia)
					wantTotal := tc.depth + tipH
					if math.Abs(maxT-wantTotal) > 0.05 {
						t.Errorf("%s: effective depth maxT = %.4f, want %.4f", label, maxT, wantTotal)
					}
					assertSectionRadius(t, label, cutter, surfPt, dir, tc.depth+tipH*0.5, tc.dia/4)
					assertConeIncludedAngle(t, label, cutter, surfPt, dir, tc.depth+tipH*0.15, tc.depth+tipH*0.85, 118.0)
					assertNoSection(t, label, cutter, surfPt, dir, wantTotal+0.1)
				} else {
					if math.Abs(maxT-td) > 0.05 {
						t.Errorf("%s: effective depth maxT = %.4f, want %.4f", label, maxT, td)
					}
					assertSectionRadius(t, label, cutter, surfPt, dir, td-0.1, tc.dia/2)
					assertNoSection(t, label, cutter, surfPt, dir, td+0.1)
				}
			}

			// Cross-check scale invariance directly across all throughDepth values.
			for i := 1; i < len(entryRadii); i++ {
				if math.Abs(entryRadii[i]-entryRadii[0]) > 0.05 {
					t.Errorf("%s: entry radius varies with throughDepth: td=%.0f gave %.4f, td=%.0f gave %.4f",
						tc.name, tc.throughDs[0], entryRadii[0], tc.throughDs[i], entryRadii[i])
				}
			}
		})
	}
}

func TestHoleSectionSupportPlanesAndReversedNormals(t *testing.T) {
	planes := []struct {
		name      string
		plane     Plane
		useCircle bool
	}{
		{"XY_PlusZ", Plane{Origin: V3(2, -3, 15), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, false},
		{"XY_Reversed_MinusZ", AxisAlignedPlane(V3(2, -3, -15), V3(0, 0, -1)), true},
		{"XZ_PlusY", Plane{Origin: V3(0, 12, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)}, false},
		{"XZ_Reversed_MinusY", AxisAlignedPlane(V3(0, -12, 0), V3(0, -1, 0)), false},
		{"YZ_PlusX", Plane{Origin: V3(18, 0, 0), XDir: V3(0, 0, -1), YDir: V3(0, 1, 0)}, true},
		{"YZ_Reversed_MinusX", AxisAlignedPlane(V3(-18, 0, 0), V3(-1, 0, 0)), false},
		{"Oblique_Forward", PlaneFromNormal(V3(10, 5, -8), V3(1, 2, -2)), false},
		{"Oblique_Reversed", PlaneFromNormal(V3(10, 5, -8), V3(-1, -2, 2)), true},
	}

	center2D := V2(4.5, -3.2)
	const (
		dia      = 6.0
		cb       = 11.0
		cbd      = 4.0
		depth    = 12.0
		throughD = 45.0
	)
	tipH := drillTipHeight(dia)

	for _, tc := range planes {
		t.Run(tc.name, func(t *testing.T) {
			sk := holeSketch(tc.plane, center2D, tc.useCircle)
			surfPt := tc.plane.ToWorld(center2D)
			dir := tc.plane.Normal().Scale(-1)

			// 1. Blind counterbore with drill tip on this support plane.
			t.Run("BlindCounterbore", func(t *testing.T) {
				cbCutter, err := BuildHoleWizardCutter(&Feature{
					ID: "f_pl_cb", Kind: FeatHole, HoleType: "counterbore",
					HoleDiameter: dia, Counterbore: cb, CounterboreDepth: cbd,
					Depth: depth,
				}, sk, throughD)
				if err != nil {
					t.Fatalf("%s blind counterbore error: %v", tc.name, err)
				}
				assertClosedWatertight(t, tc.name+"-cb", cbCutter)

				minT, maxT := axialExtent(cbCutter, surfPt, dir)
				if math.Abs(minT) > 1e-7 {
					t.Errorf("%s-cb: cutter must start at the support (minT = 0), got %.4f", tc.name, minT)
				}
				if math.Abs(maxT-(depth+tipH)) > 0.05 {
					t.Errorf("%s-cb: effective depth maxT = %.4f, want %.4f", tc.name, maxT, depth+tipH)
				}

				assertSectionRadius(t, tc.name+"-cb", cbCutter, surfPt, dir, 0, cb/2)
				assertSectionRadius(t, tc.name+"-cb", cbCutter, surfPt, dir, cbd*0.5, cb/2)
				assertSectionRadius(t, tc.name+"-cb", cbCutter, surfPt, dir, cbd+0.25, dia/2)
				assertSectionRadius(t, tc.name+"-cb", cbCutter, surfPt, dir, depth-0.1, dia/2)
				assertSectionRadius(t, tc.name+"-cb", cbCutter, surfPt, dir, depth+tipH*0.5, dia/4)
				assertConeIncludedAngle(t, tc.name+"-cb", cbCutter, surfPt, dir, depth+tipH*0.15, depth+tipH*0.85, 118.0)
				assertNoSection(t, tc.name+"-cb", cbCutter, surfPt, dir, depth+tipH+0.1)
			})

			// 2. Through countersink on this support plane.
			t.Run("ThroughCountersink", func(t *testing.T) {
				const (
					csDia   = 12.0
					csAngle = 90.0
				)
				halfRad := (csAngle / 2) * math.Pi / 180
				coneDepth := (csDia/2 - dia/2) / math.Tan(halfRad)
				csCutter, err := BuildHoleWizardCutter(&Feature{
					ID: "f_pl_cs", Kind: FeatHole, HoleType: "countersink",
					HoleDiameter: dia, Countersink: csDia, CountersinkAngle: csAngle,
					Through: true,
				}, sk, throughD)
				if err != nil {
					t.Fatalf("%s through countersink error: %v", tc.name, err)
				}
				assertClosedWatertight(t, tc.name+"-cs", csCutter)
				assertSectionRadius(t, tc.name+"-cs", csCutter, surfPt, dir, 0, csDia/2)
				assertConeIncludedAngle(t, tc.name+"-cs", csCutter, surfPt, dir, coneDepth*0.15, coneDepth*0.85, csAngle)
				assertSectionRadius(t, tc.name+"-cs", csCutter, surfPt, dir, throughD-0.1, dia/2)
				assertNoSection(t, tc.name+"-cs", csCutter, surfPt, dir, throughD+0.1)
			})
		})
	}
}
