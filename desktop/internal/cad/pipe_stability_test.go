package cad

import (
	"fmt"
	"math"
	"testing"
)

// assertPipeMeshGeometry checks watertightness, outward orientation, manifoldness,
// Pappus volume accuracy, and optional scale-aware cap-plane alignment.
func assertPipeMeshGeometry(t *testing.T, m *Mesh, sec surfaceSection, outerR, innerR float64, id string) {
	t.Helper()
	if m == nil || len(m.Tris) == 0 || len(m.Verts) == 0 {
		t.Fatalf("empty mesh")
	}
	for i, v := range m.Verts {
		if !isFiniteVec3(v) {
			t.Fatalf("non-finite vertex %d: %v", i, v)
		}
	}

	diag := m.Diagnose()
	if diag.OpenEdges != 0 {
		t.Fatalf("expected watertight mesh (0 open edges), got %d", diag.OpenEdges)
	}
	if diag.Inverted || m.SignedVolume() <= 0 {
		t.Fatalf("expected outward-oriented mesh, signedVolume=%g", m.SignedVolume())
	}

	type dirEdge struct{ a, b int }
	dirCounts := make(map[dirEdge]int, len(m.Tris)*3)
	for ti, tri := range m.Tris {
		if tri[0] == tri[1] || tri[1] == tri[2] || tri[0] == tri[2] {
			t.Fatalf("degenerate triangle %d: %v", ti, tri)
		}
		p, q, r := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
		if q.Sub(p).Cross(r.Sub(p)).Len() <= 0 {
			t.Fatalf("zero-area triangle %d", ti)
		}
		for k := range 3 {
			e := dirEdge{tri[k], tri[(k+1)%3]}
			dirCounts[e]++
			if dirCounts[e] > 1 {
				t.Fatalf("duplicate directed edge %v (inconsistent winding or non-manifold)", e)
			}
		}
	}
	for e := range dirCounts {
		if dirCounts[dirEdge{e.b, e.a}] != 1 {
			t.Fatalf("unmatched half-edge %v", e)
		}
	}

	expectedVol := pipePathLength(sec) * math.Pi * (outerR*outerR - innerR*innerR)
	relErr := math.Abs(m.Volume()-expectedVol) / expectedVol
	if relErr >= 0.005 {
		t.Fatalf("volume error too high: got %.6g, want %.6g (relErr=%.4f%%)", m.Volume(), expectedVol, relErr*100)
	}

	if !sec.closed {
		posTol := math.Max(1e-10, 1e-11*math.Max(outerR, pipePathLength(sec)))
		for _, role := range []string{"cap_start", "cap_end"} {
			capID := makeFaceID(id, role)
			sf, ok := m.Faces[capID]
			if !ok || !sf.Planar || sf.Kind != SurfacePlane {
				t.Fatalf("missing or non-planar %s metadata: %+v", role, sf)
			}
			for ti, fid := range m.FaceIDs {
				if fid != capID {
					continue
				}
				tri := m.Tris[ti]
				for _, vi := range tri {
					if dist := math.Abs(m.Verts[vi].Sub(sf.Origin).Dot(sf.Normal)); dist > posTol {
						t.Fatalf("%s vertex %d off cap plane by %g (tol %g)", role, vi, dist, posTol)
					}
				}
				p, q, r := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
				n := q.Sub(p).Cross(r.Sub(p)).Unit()
				if n.Dot(sf.Normal) < 1-1e-9 {
					t.Fatalf("%s tri %d normal %v mismatches cap normal %v", role, ti, n, sf.Normal)
				}
			}
		}
	}
}

// TestPipeStability_G1StraightBendAndCurvatureSignChange covers G1-tangent
// multi-segment straight pipes, 90-degree bends (CCW/CW), and multi-inflection S-bends.
func TestPipeStability_G1StraightBendAndCurvatureSignChange(t *testing.T) {
	cases := []struct {
		name   string
		sk     *Sketch
		outerR float64
		innerR float64
	}{
		{
			name: "collinear_straight_hollow",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(15, 0)),
				pipeLine("l2", V2(15, 0), V2(15.5, 0)),
				pipeLine("l3", V2(15.5, 0), V2(45, 0)),
			),
			outerR: 3.0, innerR: 2.0,
		},
		{
			name: "90deg_bend_CW_solid",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(20, 0)),
				pipeArc("a1", V2(20, -10), V2(20, 0), V2(30, -10), true),
				pipeLine("l2", V2(30, -10), V2(30, -35)),
			),
			outerR: 3.5, innerR: 0,
		},
		{
			name: "multi_inflection_wave_hollow",
			// +X -> 90° CCW -> 90° CW -> 90° CCW -> 90° CW -> +X (3 curvature sign flips)
			sk: pipeTestSketch(
				pipeLine("l0", V2(0, 0), V2(10, 0)),
				pipeArc("a1", V2(10, 10), V2(10, 0), V2(20, 10), false),
				pipeArc("a2", V2(30, 10), V2(20, 10), V2(30, 20), true),
				pipeArc("a3", V2(30, 30), V2(30, 20), V2(40, 30), false),
				pipeArc("a4", V2(50, 30), V2(40, 30), V2(50, 40), true),
				pipeLine("l1", V2(50, 40), V2(65, 40)),
			),
			outerR: 3.0, innerR: 1.8,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sec, err := validatedPipePath(tc.sk, tc.outerR)
			if err != nil {
				t.Fatalf("validatedPipePath failed: %v", err)
			}
			m, err := pipeMesh(sec, tc.outerR, tc.innerR, tc.name)
			if err != nil {
				t.Fatalf("pipeMesh failed: %v", err)
			}
			assertValidPipeMesh(t, m, sec, tc.outerR, tc.innerR, tc.name)
		})
	}
}

// TestPipeStability_SelfIntersectionOverlapAndCoincidentCaps verifies rejection of
// overlaps/crossings/touching caps and proper handling of coincident start-end loops.
func TestPipeStability_SelfIntersectionOverlapAndCoincidentCaps(t *testing.T) {
	t.Run("overlapping_concentric_arcs_over_360_rejected", func(t *testing.T) {
		r := 10.0
		a200 := 200 * math.Pi / 180
		a40 := 40 * math.Pi / 180
		sk := pipeTestSketch(
			pipeArc("a1", V2(0, 0), V2(r, 0), V2(r*math.Cos(a200), r*math.Sin(a200)), false),
			pipeArc("a2", V2(0, 0), V2(r*math.Cos(a200), r*math.Sin(a200)), V2(r*math.Cos(a40), r*math.Sin(a40)), false),
		)
		if _, err := validatedPipePath(sk, 2.0); err == nil {
			t.Fatalf("expected error for overlapping concentric arcs (>360°)")
		}
	})

	t.Run("kink_just_above_tangent_tol_rejected", func(t *testing.T) {
		ang := pipeTangentTol * 1.5
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeLine("l2", V2(20, 0), V2(20+20*math.Cos(ang), 20*math.Sin(ang))),
		)
		if _, err := validatedPipePath(sk, 2.0); err == nil {
			t.Fatalf("expected error for kink angle %.6g > pipeTangentTol", ang)
		}
	})

	t.Run("closed_loop_coincident_within_join_tol_valid", func(t *testing.T) {
		// Two semicircles with a 5e-7 (< surfaceJoinTol=1e-6) closure gap should weld into a closed loop.
		sk := pipeTestSketch(
			pipeArc("a1", V2(0, 0), V2(10, 0), V2(-10, 0), false),
			pipeArc("a2", V2(0, 0), V2(-10, 0), V2(10, -5e-7), false),
		)
		sec, err := validatedPipePath(sk, 3.0)
		if err != nil {
			t.Fatalf("expected closed loop within surfaceJoinTol to pass: %v", err)
		}
		if !sec.closed {
			t.Fatalf("expected sec.closed=true")
		}
		m, err := pipeMesh(sec, 3.0, 1.5, "closed_weld")
		if err != nil {
			t.Fatalf("pipeMesh failed: %v", err)
		}
		assertValidPipeMesh(t, m, sec, 3.0, 1.5, "closed_weld")
	})

	t.Run("open_C_arc_caps_separated_by_20tol_valid_vs_half_tol_rejected", func(t *testing.T) {
		r, outerR := 10.0, 3.0
		tol := pipeClearanceTol(outerR)
		// Inner offset radius is r - outerR = 7.
		gapOK := (20 * tol) / (r - outerR)
		skOK := pipeTestSketch(
			pipeArc("c_ok", V2(0, 0), V2(r, 0), V2(r*math.Cos(2*math.Pi-gapOK), r*math.Sin(2*math.Pi-gapOK)), false),
		)
		sec, err := validatedPipePath(skOK, outerR)
		if err != nil {
			t.Fatalf("open C-arc with 20*tol cap gap should pass: %v", err)
		}
		m, err := pipeMesh(sec, outerR, 1.5, "c_ok")
		if err != nil {
			t.Fatalf("pipeMesh failed: %v", err)
		}
		assertValidPipeMesh(t, m, sec, outerR, 1.5, "c_ok")

		gapBad := (0.5 * tol) / (r - outerR)
		skBad := pipeTestSketch(
			pipeArc("c_bad", V2(0, 0), V2(r, 0), V2(r*math.Cos(2*math.Pi-gapBad), r*math.Sin(2*math.Pi-gapBad)), false),
		)
		if _, err := validatedPipePath(skBad, outerR); err == nil {
			t.Fatalf("open C-arc with 0.5*tol cap gap should be rejected")
		}
	})
}

// TestPipeStability_ArcNear180AndWallBoundaries tests arcs crossing 180° (CCW/CW)
// and thin-wall / thick-wall / tight-bend radius boundaries.
func TestPipeStability_ArcNear180AndWallBoundaries(t *testing.T) {
	t.Run("arcs_near_180_CCW_and_CW", func(t *testing.T) {
		const r = 12.0
		const outerR = 3.0
		deltas := []float64{-1e-4, -1e-7, 0, 1e-7, 1e-4}
		for _, cw := range []bool{false, true} {
			for _, d := range deltas {
				ang := math.Pi + d
				if cw {
					ang = -ang
				}
				p0 := V2(r, 0)
				p1 := V2(r*math.Cos(ang), r*math.Sin(ang))
				sk := pipeTestSketch(pipeArc("a", V2(0, 0), p0, p1, cw))
				sec, err := validatedPipePath(sk, outerR)
				if err != nil {
					t.Fatalf("cw=%v delta=%g: validatedPipePath failed: %v", cw, d, err)
				}
				m, err := pipeMesh(sec, outerR, 1.5, fmt.Sprintf("arc180_%v_%g", cw, d))
				if err != nil {
					t.Fatalf("cw=%v delta=%g: pipeMesh failed: %v", cw, d, err)
				}
				assertValidPipeMesh(t, m, sec, outerR, 1.5, fmt.Sprintf("arc180_%v_%g", cw, d))
			}
		}
	})

	t.Run("thin_wall_thick_wall_and_tight_bend_boundaries", func(t *testing.T) {
		outerR := 5.0
		tol := pipeClearanceTol(outerR)
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(15, 0)),
			pipeArc("a1", V2(15, outerR+2*tol), V2(15, 0), V2(15+outerR+2*tol, outerR+2*tol), false),
			pipeLine("l2", V2(15+outerR+2*tol, outerR+2*tol), V2(15+outerR+2*tol, 20)),
		)
		sec, err := validatedPipePath(sk, outerR)
		if err != nil {
			t.Fatalf("tight bend r=outerR+2*tol should pass: %v", err)
		}

		// Thin-wall valid: innerR = outerR - 2*tol
		mThin, err := pipeMesh(sec, outerR, outerR-2*tol, "thin_ok")
		if err != nil {
			t.Fatalf("thin wall (2*tol) should pass: %v", err)
		}
		assertPipeMeshGeometry(t, mThin, sec, outerR, outerR-2*tol, "thin_ok")

		// Thin-wall rejected: innerR = outerR - 0.5*tol
		if _, err := pipeMesh(sec, outerR, outerR-0.5*tol, "thin_bad"); err == nil {
			t.Fatalf("thin wall (0.5*tol) should be rejected")
		}

		// Thick-wall (tiny bore) valid: innerR = 2*surfaceJoinTol
		mThick, err := pipeMesh(sec, outerR, 2*surfaceJoinTol, "thick_ok")
		if err != nil {
			t.Fatalf("tiny bore (2*surfaceJoinTol) should pass: %v", err)
		}
		assertPipeMeshGeometry(t, mThick, sec, outerR, 2*surfaceJoinTol, "thick_ok")

		// Tiny bore rejected: innerR = 0.5*surfaceJoinTol
		if _, err := pipeMesh(sec, outerR, 0.5*surfaceJoinTol, "thick_bad"); err == nil {
			t.Fatalf("tiny bore (0.5*surfaceJoinTol) should be rejected")
		}

		// Bend radius rejected: arcR = outerR + 0.5*tol
		skBadBend := pipeTestSketch(
			pipeArc("a1", V2(0, outerR+0.5*tol), V2(0, 0), V2(outerR+0.5*tol, outerR+0.5*tol), false),
		)
		if _, err := validatedPipePath(skBadBend, outerR); err == nil {
			t.Fatalf("bend radius outerR+0.5*tol should be rejected")
		}
	})
}

// TestPipeStability_TiltedPlanesAndModelScaling verifies arbitrary 3D support planes
// and uniform model scaling across several orders of magnitude.
func TestPipeStability_TiltedPlanesAndModelScaling(t *testing.T) {
	t.Run("arbitrary_tilted_planes", func(t *testing.T) {
		planes := []Plane{
			PlaneFromNormal(V3(-15, 22, -9), V3(3, -5, 7)),
			PlaneFromNormal(V3(100, -50, 30), V3(-1, -1, -1)),
			PlaneFromNormal(V3(0, 0, 5), V3(1e-3, 1, 1e-3)),
		}
		for idx, pl := range planes {
			sk := &Sketch{
				ID:    fmt.Sprintf("tilted-%d", idx),
				Plane: pl,
				Entities: []*Entity{
					pipeLine("b", V2(0, -10), V2(25, -10)),
					pipeArc("r", V2(25, 0), V2(25, -10), V2(25, 10), false),
					pipeLine("t", V2(25, 10), V2(0, 10)),
					pipeArc("l", V2(0, 0), V2(0, 10), V2(0, -10), false),
				},
			}
			sec, err := validatedPipePath(sk, 3.0)
			if err != nil {
				t.Fatalf("plane %d: validatedPipePath failed: %v", idx, err)
			}
			m, err := pipeMesh(sec, 3.0, 1.8, sk.ID)
			if err != nil {
				t.Fatalf("plane %d: pipeMesh failed: %v", idx, err)
			}
			assertValidPipeMesh(t, m, sec, 3.0, 1.8, sk.ID)
			// Verify first outer ring lies exactly on radius 3.0 around pl.ToWorld(sec.segs[0].p0).
			c0 := pl.ToWorld(sec.segs[0].p0)
			for j := range pipeRingSides {
				if d := m.Verts[j].Dist(c0); math.Abs(d-3.0) > 1e-10 {
					t.Fatalf("plane %d: ring0 vert %d dist=%.12f want 3.0", idx, j, d)
				}
			}
		}
	})

	t.Run("uniform_model_scaling", func(t *testing.T) {
		for _, s := range []float64{1e-3, 1.0, 1e3, 1e4} {
			outerR := 3.0 * s
			innerR := 1.8 * s
			sk := pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(20*s, 0)),
				pipeArc("a1", V2(20*s, 10*s), V2(20*s, 0), V2(30*s, 10*s), false),
				pipeLine("l2", V2(30*s, 10*s), V2(30*s, 35*s)),
			)
			sec, err := validatedPipePath(sk, outerR)
			if err != nil {
				t.Fatalf("scale=%g: validatedPipePath failed: %v", s, err)
			}
			m, err := pipeMesh(sec, outerR, innerR, fmt.Sprintf("scale_%g", s))
			if err != nil {
				t.Fatalf("scale=%g: pipeMesh failed: %v", s, err)
			}
			assertPipeMeshGeometry(t, m, sec, outerR, innerR, fmt.Sprintf("scale_%g", s))
		}
	})
}

// TestPipeStability_SufficientlySeparatedSections verifies that closely spaced
// but genuinely non-intersecting branches and waists are accepted, while grazing is rejected.
func TestPipeStability_SufficientlySeparatedSections(t *testing.T) {
	// Hairpin U-bend with 2 parallel legs separated by y = 2*outerR + gap.
	outerR := 4.0
	for _, gap := range []float64{0.05, 0.5} {
		arcR := outerR + 0.5*gap
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeArc("a1", V2(30, arcR), V2(30, 0), V2(30, 2*arcR), false),
			pipeLine("l2", V2(30, 2*arcR), V2(0, 2*arcR)),
		)
		sec, err := validatedPipePath(sk, outerR)
		if err != nil {
			t.Fatalf("hairpin with gap=%g should pass: %v", gap, err)
		}
		m, err := pipeMesh(sec, outerR, 2.5, fmt.Sprintf("hairpin_%g", gap))
		if err != nil {
			t.Fatalf("hairpin with gap=%g pipeMesh failed: %v", gap, err)
		}
		assertValidPipeMesh(t, m, sec, outerR, 2.5, fmt.Sprintf("hairpin_%g", gap))
	}

	// Closed racetrack with inner hole clearance = 0.05 (arcR = outerR + 0.025).
	arcR := outerR + 0.025
	skLoop := pipeTestSketch(
		pipeLine("b", V2(0, 0), V2(25, 0)),
		pipeArc("r", V2(25, arcR), V2(25, 0), V2(25, 2*arcR), false),
		pipeLine("t", V2(25, 2*arcR), V2(0, 2*arcR)),
		pipeArc("l", V2(0, arcR), V2(0, 2*arcR), V2(0, 0), false),
	)
	sec, err := validatedPipePath(skLoop, outerR)
	if err != nil {
		t.Fatalf("tight closed racetrack with 0.05 clearance should pass: %v", err)
	}
	m, err := pipeMesh(sec, outerR, 2.0, "tight_racetrack")
	if err != nil {
		t.Fatalf("tight closed racetrack pipeMesh failed: %v", err)
	}
	assertValidPipeMesh(t, m, sec, outerR, 2.0, "tight_racetrack")
}

// Arc gaps must use distances in the model, not a fixed angular epsilon.
func TestPipeStability_ScaleAndSubdivision(t *testing.T) {
	t.Run("concentric_split_arc_false_positive_due_to_fixed_angTol", func(t *testing.T) {
		// Smooth single-circle arc (R=200, outerR=5, tol=1e-5) split into 3 tangent arcs;
		// middle arc has sweep=8e-6 rad -> arc length 1.6e-3 (160x > tol), inner offset length 1.56e-3.
		// arcArcIntersect's fixed angTol=max(1e-5, ...) falsely reports a0 and a2 as intersecting.
		const r = 200.0
		const outerR = 5.0
		a0, a1, a2, a3 := 0.0, 0.5, 0.5+8e-6, 1.0
		pt := func(a float64) Vec2 { return V2(r*math.Cos(a), r*math.Sin(a)) }
		sk := pipeTestSketch(
			pipeArc("s0", V2(0, 0), pt(a0), pt(a1), false),
			pipeArc("s1", V2(0, 0), pt(a1), pt(a2), false),
			pipeArc("s2", V2(0, 0), pt(a2), pt(a3), false),
		)
		if _, err := validatedPipePath(sk, outerR); err != nil {
			t.Errorf("valid 3-piece concentric arc (gap=1.6e-3 >> tol=1e-5) falsely rejected: %v", err)
		}
	})

	t.Run("small_scale_closed_torus_false_positive_due_to_fixed_exactAreaTol", func(t *testing.T) {
		// Valid small-scale closed circular pipe (e.g. meter units): R=5e-4, outerR=3.5e-4.
		// Inner offset radius = 1.5e-4 (15x > tol=1e-5), centerline length = 3.14e-3 >> surfaceJoinTol.
		// Falsely rejected because exactLoopSignedArea(leftSegs) = 7.07e-8 <= fixed exactAreaTol (1e-7).
		sk := pipeTestSketch(pipeCircle("c1", V2(0, 0), 5e-4))
		if _, err := validatedPipePath(sk, 3.5e-4); err != nil {
			t.Errorf("valid small-scale closed torus (r_in=1.5e-4 = 15*tol) falsely rejected: %v", err)
		}
	})

	t.Run("subdivision_non_invariance_at_near_tangent_joint", func(t *testing.T) {
		// A 9e-5 rad kink gives a 0.009 mm gap at the outer wall.
		// Reject both versions even when collinear segments are split.
		const outerR = 100.0
		const ang = 9e-5
		pEnd := V2(100*math.Cos(ang), 100*math.Sin(ang))

		skBase := pipeTestSketch(
			pipeLine("l0", V2(-100, 0), V2(0, 0)),
			pipeLine("l1", V2(0, 0), pEnd),
		)
		if _, err := validatedPipePath(skBase, outerR); err == nil {
			t.Fatalf("accepted a gap between end rings")
		}

		skSplit := pipeTestSketch(
			pipeLine("l0a", V2(-100, 0), V2(-0.005, 0)),
			pipeLine("l0b", V2(-0.005, 0), V2(0, 0)),
			pipeLine("l1", V2(0, 0), pEnd),
		)
		if _, err := validatedPipePath(skSplit, outerR); err == nil {
			t.Errorf("accepted a gap after line subdivision")
		}
	})

	t.Run("large_scale_line_arc_line_false_positive_due_to_fixed_lineArc_angTol", func(t *testing.T) {
		// Large-radius tangent line -> short arc -> line: R=10000, outerR=50, sweep=5e-7 rad.
		// Arc length = 5e-3 mm (500x > tol=1e-5), yet lineArcIntersect uses angTol=max(1e-6, ...),
		// causing non-adjacent line and arc (or offset) checks to falsely report intersection.
		const r = 10000.0
		const outerR = 50.0
		const sweep = 5e-7
		c := V2(100, r)
		p0 := V2(100, 0)
		p1 := c.Add(V2(math.Sin(sweep), -math.Cos(sweep)).Scale(r))
		p1b := c.Add(V2(math.Sin(2*sweep), -math.Cos(2*sweep)).Scale(r))
		t1b := V2(math.Cos(2*sweep), math.Sin(2*sweep))
		p2b := p1b.Add(t1b.Scale(500))
		sk := pipeTestSketch(
			pipeLine("l0", V2(0, 0), p0),
			pipeArc("a1", c, p0, p1, false),
			pipeArc("a2", c, p1, p1b, false),
			pipeLine("l1", p1b, p2b),
		)
		if _, err := validatedPipePath(sk, outerR); err != nil {
			t.Errorf("valid large-scale tangent line-arc-arc-line (sep=5e-3 >> tol=1e-5) falsely rejected: %v", err)
		}
	})
}
