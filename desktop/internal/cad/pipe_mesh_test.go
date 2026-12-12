package cad

import (
	"fmt"
	"math"
	"testing"
)

func pipeTestLine(p0, p1 Vec2) *Entity {
	return &Entity{Kind: EntityLine, Pts: []Vec2{p0, p1}}
}

func pipeTestArc(center, p0, p1 Vec2, cw bool) *Entity {
	return &Entity{Kind: EntityArc, Pts: []Vec2{center, p0, p1}, CW: cw}
}

func pipeTestCircle(center Vec2, r float64) *Entity {
	return &Entity{Kind: EntityCircle, Pts: []Vec2{center}, Radius: r}
}

func pipePathLength(sec surfaceSection) float64 {
	var total float64
	for _, s := range sec.segs {
		total += exactSegLength(s)
	}
	return total
}

func assertValidPipeMesh(t *testing.T, m *Mesh, sec surfaceSection, outerR, innerR float64, id string) {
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

	// Verify exact 2-manifold edge pairing with opposite half-edge directions
	// (guarantees consistent winding, no boundary edges, no T-junctions on shared rings).
	type dirEdge struct{ a, b int }
	dirCounts := make(map[dirEdge]int, len(m.Tris)*3)
	for ti, tri := range m.Tris {
		if tri[0] == tri[1] || tri[1] == tri[2] || tri[0] == tri[2] {
			t.Fatalf("degenerate triangle %d: %v", ti, tri)
		}
		p, q, r := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
		if q.Sub(p).Cross(r.Sub(p)).Len() <= 1e-12 {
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

	// By Pappus's centroid theorem, exact swept volume = pathLength * pi * (R_out^2 - R_in^2).
	expectedVol := pipePathLength(sec) * math.Pi * (outerR*outerR - innerR*innerR)
	relErr := math.Abs(m.Volume()-expectedVol) / expectedVol
	if relErr >= 0.005 {
		t.Fatalf("volume error too high: got %.6f, want %.6f (relErr=%.4f%%)", m.Volume(), expectedVol, relErr*100)
	}

	// Verify FaceIDs and Faces provenance consistency.
	if len(m.FaceIDs) != len(m.Tris) {
		t.Fatalf("FaceIDs len %d != Tris len %d", len(m.FaceIDs), len(m.Tris))
	}
	usedFaces := make(map[TopoID]int, len(m.Faces))
	for i, fid := range m.FaceIDs {
		if fid == "" {
			t.Fatalf("empty FaceID at tri %d", i)
		}
		if _, ok := m.Faces[fid]; !ok {
			t.Fatalf("FaceID %q missing from Mesh.Faces", fid)
		}
		usedFaces[fid]++
	}
	if len(usedFaces) != len(m.Faces) {
		t.Fatalf("used faces %d != registered faces %d", len(usedFaces), len(m.Faces))
	}

	// Verify exact end cap planes and outward normals for open paths.
	if !sec.closed {
		for _, role := range []string{"cap_start", "cap_end"} {
			capID := makeFaceID(id, role)
			sf, ok := m.Faces[capID]
			if !ok || !sf.Planar || sf.Kind != SurfacePlane {
				t.Fatalf("missing or non-planar %s metadata: %+v", role, sf)
			}
			trisChecked := 0
			for ti, fid := range m.FaceIDs {
				if fid != capID {
					continue
				}
				trisChecked++
				tri := m.Tris[ti]
				for _, vi := range tri {
					dist := math.Abs(m.Verts[vi].Sub(sf.Origin).Dot(sf.Normal))
					if dist > 1e-11 {
						t.Fatalf("%s vertex %d off cap plane by %g", role, vi, dist)
					}
				}
				p, q, r := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
				n := q.Sub(p).Cross(r.Sub(p)).Unit()
				if n.Dot(sf.Normal) < 1-1e-11 {
					t.Fatalf("%s tri %d normal %v mismatches cap normal %v", role, ti, n, sf.Normal)
				}
			}
			if trisChecked == 0 {
				t.Fatalf("no triangles tagged with %s", capID)
			}
		}
	}
}

func TestPipeMesh_OpenAndClosed_SolidAndHollow(t *testing.T) {
	// 1. Open L-bend: line (0,0)->(20,0), 90° CCW arc center(20,15) r=15 to (35,15), line (35,15)->(35,40)
	openSketch := &Sketch{
		Plane: PlaneXY(),
		Entities: []*Entity{
			pipeTestLine(V2(0, 0), V2(20, 0)),
			pipeTestArc(V2(20, 15), V2(20, 0), V2(35, 15), false),
			pipeTestLine(V2(35, 15), V2(35, 40)),
		},
	}

	// 2. Closed racetrack (stadium): 2 straight lines + 2 semicircles (r=12)
	racetrackSketch := &Sketch{
		Plane: PlaneXY(),
		Entities: []*Entity{
			pipeTestLine(V2(0, -12), V2(30, -12)),
			pipeTestArc(V2(30, 0), V2(30, -12), V2(30, 12), false),
			pipeTestLine(V2(30, 12), V2(0, 12)),
			pipeTestArc(V2(0, 0), V2(0, 12), V2(0, -12), false),
		},
	}

	// 3. Full circle (torus)
	circleSketch := &Sketch{
		Plane:    PlaneXY(),
		Entities: []*Entity{pipeTestCircle(V2(5, -3), 20)},
	}

	cases := []struct {
		name      string
		sketch    *Sketch
		outerR    float64
		innerR    float64
		wantFaces int
	}{
		{"open_solid", openSketch, 3.0, 0, 5},    // 3 outer + 2 caps
		{"open_hollow", openSketch, 3.0, 1.8, 8}, // 3 outer + 3 inner + 2 caps
		{"racetrack_solid", racetrackSketch, 2.5, 0, 4},
		{"racetrack_hollow", racetrackSketch, 2.5, 1.5, 8},
		{"circle_solid", circleSketch, 4.0, 0, 1},    // single smooth torus outer:0
		{"circle_hollow", circleSketch, 4.0, 2.5, 2}, // outer:0 + inner:0
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sec, err := validatedPipePath(tc.sketch, tc.outerR)
			if err != nil {
				t.Fatalf("validatedPipePath failed: %v", err)
			}
			m, err := pipeMesh(sec, tc.outerR, tc.innerR, tc.name)
			if err != nil {
				t.Fatalf("pipeMesh failed: %v", err)
			}
			assertValidPipeMesh(t, m, sec, tc.outerR, tc.innerR, tc.name)
			if len(m.Faces) != tc.wantFaces {
				t.Fatalf("face count = %d, want %d", len(m.Faces), tc.wantFaces)
			}
		})
	}
}

func TestPipeMesh_TiltedPlane_And_SBend(t *testing.T) {
	// Tilted arbitrary plane with S-bend (convex CCW arc + concave CW arc + tangent lines).
	tilted := PlaneFromNormal(V3(12, -7, 5), V3(1, 2, 3))
	// Line (0,0)->(10,0), CCW 90° arc center(10,10) r=10 to (20,10),
	// tangent CW 90° arc center(30,10) r=10 to (30,20), line (30,20)->(45,20).
	sBend := &Sketch{
		Plane: tilted,
		Entities: []*Entity{
			pipeTestLine(V2(0, 0), V2(10, 0)),
			pipeTestArc(V2(10, 10), V2(10, 0), V2(20, 10), false),
			pipeTestArc(V2(30, 10), V2(20, 10), V2(30, 20), true),
			pipeTestLine(V2(30, 20), V2(45, 20)),
		},
	}

	for _, innerR := range []float64{0, 1.5} {
		name := fmt.Sprintf("sbend_inner_%g", innerR)
		t.Run(name, func(t *testing.T) {
			outerR := 2.5
			sec, err := validatedPipePath(sBend, outerR)
			if err != nil {
				t.Fatalf("validatedPipePath failed: %v", err)
			}
			m, err := pipeMesh(sec, outerR, innerR, name)
			if err != nil {
				t.Fatalf("pipeMesh failed: %v", err)
			}
			assertValidPipeMesh(t, m, sec, outerR, innerR, name)

			// Verify analytic surface kinds per segment: line->Cylinder, arc->Torus.
			wantKinds := []SurfaceKind{SurfaceCylinder, SurfaceTorus, SurfaceTorus, SurfaceCylinder}
			for i, wk := range wantKinds {
				fid := makeFaceID(name, fmt.Sprintf("outer:%d", i))
				sf, ok := m.Faces[fid]
				if !ok || sf.Kind != wk || math.Abs(sf.Radius-outerR) > 1e-12 {
					t.Fatalf("segment %d outer face = %+v, want kind=%s r=%g", i, sf, wk, outerR)
				}
			}

			// Verify cross-section coordinate consistency on the start cap:
			// every outer ring vertex must be exactly outerR from start center and orthogonal to start tangent.
			startOrigin := tilted.ToWorld(sec.segs[0].p0)
			for j := range pipeRingSides {
				d := m.Verts[j].Dist(startOrigin)
				if math.Abs(d-outerR) > 1e-11 {
					t.Fatalf("start outer ring vertex %d radius = %.12f, want %.12f", j, d, outerR)
				}
			}
			if innerR > 0 {
				for j := range pipeRingSides {
					d := m.Verts[pipeRingSides+j].Dist(startOrigin)
					if math.Abs(d-innerR) > 1e-11 {
						t.Fatalf("start inner ring vertex %d radius = %.12f, want %.12f", j, d, innerR)
					}
				}
			}
		})
	}
}

func TestPipeMesh_InvalidInputsAndMeshLimit(t *testing.T) {
	sk := &Sketch{
		Plane:    PlaneXY(),
		Entities: []*Entity{pipeTestLine(V2(0, 0), V2(20, 0))},
	}
	sec, err := validatedPipePath(sk, 2.0)
	if err != nil {
		t.Fatalf("validatedPipePath failed: %v", err)
	}

	if _, err := pipeMesh(sec, 0, 0, "bad"); err == nil {
		t.Fatalf("expected error for zero outerRadius")
	}
	if _, err := pipeMesh(sec, 2.0, -0.5, "bad"); err == nil {
		t.Fatalf("expected error for negative innerRadius")
	}
	if _, err := pipeMesh(sec, 2.0, 2.0, "bad"); err == nil {
		t.Fatalf("expected error for innerRadius == outerRadius")
	}
	if _, err := pipeMesh(sec, 2.0, 2.5, "bad"); err == nil {
		t.Fatalf("expected error for innerRadius > outerRadius")
	}
	if _, err := pipeMesh(sec, math.NaN(), 0, "bad"); err == nil {
		t.Fatalf("expected error for NaN outerRadius")
	}

	// Synthetic huge path with many collinear segments should trigger maxPipeMeshTris limit before OOM.
	hugeSegs := make([]exactSeg, 2000)
	for i := range hugeSegs {
		hugeSegs[i] = exactSeg{kind: 0, p0: V2(float64(i)*10, 0), p1: V2(float64(i+1)*10, 0)}
	}
	hugeSec := surfaceSection{plane: PlaneXY(), segs: hugeSegs}
	if _, err := pipeMesh(hugeSec, 2.0, 1.0, "huge"); err == nil {
		t.Fatalf("expected mesh limit error for oversized path")
	}
}
