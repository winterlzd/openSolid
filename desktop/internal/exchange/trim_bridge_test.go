package exchange

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestExactTrimBranches(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	sk := &cad.Sketch{ID: "sk", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
		{ID: "base", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -10}, {X: 10}}},
		{ID: "arc", Kind: cad.EntityArc, Radius: 10, Pts: []cad.Vec2{{}, {X: 10}, {X: -10}}},
	}}
	f := &cad.Feature{ID: "segment", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 5, Draft: 11}
	d.Sketches, d.Features = []*cad.Sketch{sk}, []*cad.Feature{f}
	var ids []cad.TopoID
	for _, depth := range []float64{5, 7} {
		f.Depth = depth
		b := d.Rebuild()
		if err := ActivatePart(d, b, nil); err != nil {
			t.Fatal(err)
		}
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		m := b.MeasurementModel(b.ExportPlan(plan))
		if err = m.Prepare(RebuildPart); err != nil {
			t.Fatal(err)
		}
		var edges []cad.TrimEdge
		for _, e := range b.BodyTess[0].EdgeGroups {
			if strings.Contains(string(e.ID), "@p") {
				edges = append(edges, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[0]})
			}
		}
		if len(edges) != 2 {
			t.Fatal(edges)
		}
		var refs []cad.TrimmedReference
		for i, e := range edges {
			if depth == 5 {
				ids = append(ids, e.EdgeTopoID)
			} else if ids[i] != e.EdgeTopoID {
				t.Fatal("branch changed", ids, e)
			}
			r, err := m.Reference("edge", e.EdgeTopoID, -1, cad.Identity4())
			if err != nil || len(r.Witness) < 3 {
				t.Fatal(err, r.Witness)
			}
			refs = append(refs, r)
		}
		distance, err := MeasureTrimmed(refs)
		if err != nil || math.Abs(distance.Primary-20) > 1e-5 {
			t.Fatal(distance, err)
		}
		jets, err := sampleTrimEdges(m, edges)
		if err != nil {
			t.Fatal(err)
		}
		if jets[0][128].P.X*jets[1][128].P.X >= 0 {
			t.Fatal("wrong sides")
		}
		// The oblique plane/cone intersection is not a principal direction.
		// A cone's second form has zero determinant, and the signed mixed
		// coefficient must agree with the derivative of its normal along
		// the sampled curve even if the branch was traversed backwards.
		other := append([]cad.TrimEdge(nil), edges...)
		for i, e := range edges {
			for _, g := range b.BodyTess[0].EdgeGroups {
				if g.ID == e.EdgeTopoID {
					other[i].FaceTopoID = g.FaceIDs[1]
				}
			}
		}
		adjacent, err := sampleTrimEdges(m, other)
		if err != nil {
			t.Fatal(err)
		}
		for i, row := range jets {
			if math.Abs(row[128].Mixed) < 1e-6 {
				row = adjacent[i]
			}
			q := row[128]
			along := q.Normal.Cross(q.Across)
			signedLength := row[129].P.Sub(row[127].P).Dot(along)
			mixed := -row[129].Normal.Sub(row[127].Normal).Dot(q.Across) / signedLength
			if math.Abs(q.Mixed) < 1e-6 || math.Abs(q.K*q.Along-q.Mixed*q.Mixed) > 1e-11 || !(math.Abs(q.Mixed-mixed) < 1e-7) {
				t.Fatal(q, mixed)
			}
			t.Logf("cone mixed %.10g, normal difference %.10g", q.Mixed, mixed)
		}
		t.Logf("depth=%g independent branches %s %s, gap %.8f", depth, ids[0], ids[1], distance.Primary)
		refs[0].Witness[1] = refs[1].Witness[1]
		if _, err := MeasureTrimmed(refs); err == nil {
			t.Fatal("inconsistent interior witness accepted")
		}
	}
}

func TestTiltedTrimRingsSTEP(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	for i := range 2 {
		pl := planeZ(float64(i) * 90)
		if i == 1 {
			pl.XDir = cad.V3(math.Cos(.1), 0, math.Sin(.1))
		}
		sk := &cad.Sketch{ID: fmt.Sprintf("s%d", i), Plane: pl, Entities: []*cad.Entity{{ID: fmt.Sprintf("e%d", i), Kind: cad.EntityCircle, Radius: 200 + float64(i)*6, Pts: []cad.Vec2{{}}}}}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{ID: fmt.Sprintf("solid%d", i), SketchID: sk.ID, Kind: cad.FeatExtrude, Op: "boss", Depth: 10})
	}
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err)
	}
	chains := make([]cad.TrimChain, 2)
	for i, body := range b.BodyTess {
		for _, e := range body.EdgeGroups {
			if e.CurveKind != "circle" || math.Abs(e.Center.Z-[]float64{10, 90}[i]) > 1e-5 {
				continue
			}
			for _, face := range e.FaceIDs {
				if strings.Contains(string(face), "side:") {
					chains[i] = cad.TrimChain{Continuity: "G2", Edges: []cad.TrimEdge{{EdgeTopoID: e.ID, FaceTopoID: face}}}
				}
			}
		}
	}
	f := &cad.Feature{ID: "tilted", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	d.Features = append(d.Features, f)
	b = d.Rebuild()
	s := b.Surface(f.ID)
	if s == nil || s.InternalSeams == nil || s.PatchCount < 2 || s.TrimCorners != 0 {
		t.Fatal(f.Error, b.Error, s, chains)
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	out, err := Evaluate(plan, "step", &buf)
	if err != nil {
		t.Fatal(err)
	}
	if out.Readback == nil || int(out.Readback.SurfaceFaces) != s.PatchCount || math.Abs(out.Model.SurfaceArea-out.Readback.SurfaceArea) > 1e-5 {
		t.Fatal(out)
	}
	t.Logf("tilted rims, %d patches, joins %+v, STEP %.9f", s.PatchCount, s.InternalSeams, out.Readback.SurfaceArea)
}

func TestLongTrimChainSTEP(t *testing.T) {
	checkLongTrim(t, 72, false)
}

func TestBlockedTrimChainSTEP(t *testing.T) {
	checkLongTrim(t, 260, true)
}

func TestIndexedTrimChainSTEP(t *testing.T) {
	checkLongTrim(t, 2050, true)
}

func checkLongTrim(t *testing.T, n int, curved bool) {
	t.Parallel()
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	angle := 2 * math.Pi / float64(n)
	base := 20.
	if n > 2048 {
		base = 200
	}
	patches := (n + 62) / 63
	if curved {
		patches = (n + 6) / 7
	}
	for i := range 2 {
		sk := &cad.Sketch{ID: fmt.Sprintf("s%d", i), Plane: planeZ(float64(i * 20))}
		pt := func(k int) cad.Vec2 {
			a := angle * float64(k%n)
			r := 20 + float64(k%2)
			if curved {
				r = base
			}
			return cad.V2(r*math.Cos(a), r*math.Sin(a))
		}
		for k := range n {
			a, b := pt(k), pt(k+1)
			e := &cad.Entity{ID: fmt.Sprintf("e%d_%d", i, k), Kind: cad.EntityLine, Pts: []cad.Vec2{a, b}}
			if curved {
				r := 8 + float64(k%2)*4
				center := a.Add(b).Scale(.5).Add(b.Sub(a).Perp().Unit().Scale(math.Sqrt(r*r - a.Dist(b)*a.Dist(b)/4)))
				e.Kind, e.Radius, e.Pts = cad.EntityArc, r, []cad.Vec2{center, a, b}
			}
			sk.Entities = append(sk.Entities, e)
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{ID: fmt.Sprintf("ex%d", i), Kind: cad.FeatExtrude, SketchID: sk.ID, Depth: 10, Op: "boss"})
	}
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err)
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	m := b.MeasurementModel(b.ExportPlan(plan))
	var refs []cad.TrimEdge
	for i, body := range b.BodyTess {
		if n > 2048 && len(body.FaceGroups) != n+2 {
			t.Fatal(i, len(body.FaceGroups))
		}
		for _, e := range body.EdgeGroups {
			if math.Abs(e.Start.Z-float64(10+i*10)) > 1e-6 || e.End.Z != e.Start.Z {
				continue
			}
			face := e.FaceIDs[0]
			if strings.Contains(string(face), "cap") {
				face = e.FaceIDs[1]
			}
			refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: face})
		}
	}
	if len(refs) != 2*n {
		t.Fatal(len(refs))
	}
	jets, err := sampleTrimEdges(m, refs)
	if err != nil {
		t.Fatal(err)
	}
	chains := make([]cad.TrimChain, 2)
	for i := range 2 {
		chains[i].Continuity = "G2"
		p := cad.V3(base, 0, float64(10+i*10))
		for k := range n {
			a := angle * float64(k+1)
			radius := 20 + float64((k+1)%2)
			if curved {
				radius = base
			}
			end := cad.V3(radius*math.Cos(a), radius*math.Sin(a), p.Z)
			for j, row := range jets {
				r := refs[j]
				r.Reverse = row[0].P.Dist(end) < 1e-6
				if r.Reverse && row[256].P.Dist(p) < 1e-6 || row[0].P.Dist(p) < 1e-6 && row[256].P.Dist(end) < 1e-6 {
					chains[i].Edges = append(chains[i].Edges, r)
					break
				}
			}
			p = end
		}
		if len(chains[i].Edges) != n {
			t.Fatal(i, len(chains[i].Edges))
		}
	}
	f := &cad.Feature{ID: "bridge", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	d.Features = append(d.Features, f)
	for _, depth := range []float64{10, 8} {
		d.Features[0].Depth = depth
		b = d.Rebuild()
		if f.Error != "" || b.Surface(f.ID) == nil {
			t.Fatal(f.Error, b.Error)
		}
		for cut := range patches {
			for j := range 33 {
				v := float64(j) / 32
				a, _, ea := d.EvaluateSurface(f.ID, cut, 1, v)
				z, _, ez := d.EvaluateSurface(f.ID, (cut+1)%patches, 0, v)
				if ea != nil || ez != nil || a.Point.Dist(z.Point) > 1e-9 || a.DV.Dist(z.DV) > 1e-9 {
					t.Fatal("patch boundary mismatch", cut, v, a, z, ea, ez)
				}
			}
		}
		plan, err = d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		out, err := Evaluate(plan, "step", &buf)
		if err != nil {
			t.Fatal(err)
		}
		want := float64(n) * math.Sqrt(20*20+21*21-2*20*21*math.Cos(angle)) * (20 - depth)
		if curved {
			want = 0
			for _, r := range []float64{8, 12} {
				want += float64(n) * r * math.Asin(base*math.Sin(angle/2)/r) * (20 - depth)
			}
			s := b.Surface(f.ID)
			if s.TrimBlocks != (n+cad.TrimBlockSpans-1)/cad.TrimBlockSpans || s.MeshCheck != "periodicChartsBVH" || s.TrimCorners != n || s.BoundaryLoops != 2 || s.Seams[0].Samples != 65*n || s.Seams[1].Samples != 65*n {
				t.Fatal(s.MeshCheck, s.TrimCorners, s.BoundaryLoops, s.Seams)
			}
		}
		if b.Surface(f.ID).PatchCount != patches || out.Readback == nil || int(out.Readback.SurfaceFaces) != patches || math.Abs(out.Readback.SurfaceArea-want) > 1e-5 {
			t.Fatal(out.Readback, want)
		}
		t.Logf("%d edges per side, depth %g, STEP faces %d, area %.8f", n, depth, out.Readback.SurfaceFaces, out.Readback.SurfaceArea)
		if !curved {
			// Two separate solids and two open sheet faces in one STEP file.
			// The two groups of spans share end seams with one another, but
			// their rails are not sewn to the solids.
			path := filepath.Join(t.TempDir(), "bridge.step")
			if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			cp := cad.NewDocument()
			cp.Imported, err = Import(path, "step")
			if err != nil {
				t.Fatal("reimport faceted bridge", err)
			}
			reloaded := cp.Rebuild()
			if err := cp.CheckGeometryHistory(reloaded); err != nil {
				t.Fatal(err)
			}
			sheet := reloaded.SurfaceDisplay("import")
			if len(reloaded.Bodies) != 2 || sheet == nil || len(sheet.FaceGroups) != patches || sheet.Triangles != 2*n ||
				len(reloaded.Surfaces) != 1 || reloaded.Surfaces[0].BoundaryLoops != 2 {
				t.Fatalf("lost bridge or solid topology, bodies %d, surfaces %d", len(reloaded.Bodies), len(reloaded.Surfaces))
			}
			assertRelNear(t, "imported strip area", sheet.Area, want, 1e-8)
			assertRelNear(t, "imported solid volumes", reloaded.Volume, out.Readback.Volume, 1e-8)
		}
		if depth == 10 {
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, b, err = cad.OpenDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = d.Feature("bridge")
			if f == nil || f.Net == nil || len(f.Net.TrimChains) != 2 || b.Surface(f.ID) == nil || b.Surface(f.ID).PatchCount != patches {
				t.Fatal("lost driven patches after reopen", b.Error)
			}
		}
	}
}
