package cad

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"time"
)

func makeTestTri(a, b, c Vec2, za, zb, zc float64, color string, shade float64) hlrTri {
	denom := b.Sub(a).Cross(c.Sub(a))
	return hlrTri{
		a: a, b: b, c: c,
		za: za, zb: zb, zc: zc,
		minX:  math.Min(a.X, math.Min(b.X, c.X)),
		maxX:  math.Max(a.X, math.Max(b.X, c.X)),
		minY:  math.Min(a.Y, math.Min(b.Y, c.Y)),
		maxY:  math.Max(a.Y, math.Max(b.Y, c.Y)),
		maxZ:  math.Max(za, math.Max(zb, zc)),
		denom: denom,
		color: color,
		shade: shade,
		avgZ:  (za + zb + zc) / 3.0,
	}
}

// projectBodiesToHLRTris mirrors projectBodiesHLR's front-facing triangle projection
// so tests can feed real CAD meshes directly into visibleFill without modifying drawing_hlr.go.
func projectBodiesToHLRTris(bodies []projectedBody, orientation string, scale float64) []hlrTri {
	right, up, viewDir := viewFrame(orientation, Vec3{}, Vec3{})
	center, _ := bodiesBoundsCenterDiag(bodies)
	viewPos := V2(200, 150)
	lightDir := viewDir.Scale(0.75).Add(up.Scale(0.45)).Add(right.Scale(-0.35)).Unit()

	projPt := func(p Vec3) (Vec2, float64) {
		rel := p.Sub(center)
		return V2(viewPos.X+scale*rel.Dot(right), viewPos.Y+scale*rel.Dot(up)), rel.Dot(viewDir)
	}

	var out []hlrTri
	meshCounter := 0
	for _, body := range bodies {
		for _, rawMesh := range body.meshes {
			if rawMesh == nil || len(rawMesh.Tris) == 0 {
				continue
			}
			m := rawMesh.Weld(1e-5)
			mIdx := meshCounter
			meshCounter++

			p2s := make([]Vec2, len(m.Verts))
			zs := make([]float64, len(m.Verts))
			for vi, v := range m.Verts {
				p2s[vi], zs[vi] = projPt(v)
			}
			fNorms := m.faceNormals()
			for ti, t := range m.Tris {
				fn := fNorms[ti]
				if fn.Dot(viewDir) <= 1e-6 {
					continue
				}
				a2, b2, c2 := p2s[t[0]], p2s[t[1]], p2s[t[2]]
				denom := b2.Sub(a2).Cross(c2.Sub(a2))
				if math.Abs(denom) <= 1e-8 {
					continue
				}
				za, zb, zc := zs[t[0]], zs[t[1]], zs[t[2]]
				shade := 0.35 + 0.65*math.Max(0, fn.Dot(lightDir))
				out = append(out, hlrTri{
					meshIdx: mIdx,
					triIdx:  ti,
					vIdx:    [3]int{t[0], t[1], t[2]},
					a:       a2, b: b2, c: c2,
					za: za, zb: zb, zc: zc,
					minX:  math.Min(a2.X, math.Min(b2.X, c2.X)),
					maxX:  math.Max(a2.X, math.Max(b2.X, c2.X)),
					minY:  math.Min(a2.Y, math.Min(b2.Y, c2.Y)),
					maxY:  math.Max(a2.Y, math.Max(b2.Y, c2.Y)),
					maxZ:  math.Max(za, math.Max(zb, zc)),
					denom: denom,
					color: body.color,
					shade: shade,
					avgZ:  (za + zb + zc) / 3.0,
				})
			}
		}
	}
	return out
}

func totalProjectedArea(tris []ProjectedTri) float64 {
	var sum float64
	for _, t := range tris {
		sum += 0.5 * math.Abs(t.B.Sub(t.A).Cross(t.C.Sub(t.A)))
	}
	return sum
}

func pointInProjectedTri(p Vec2, t ProjectedTri) (inside bool, nearEdge bool) {
	a, b, c := t.A, t.B, t.C
	denom := b.Sub(a).Cross(c.Sub(a))
	if math.Abs(denom) <= 1e-14 {
		return false, false
	}
	if denom < 0 {
		b, c = c, b
		denom = -denom
	}
	w0 := b.Sub(p).Cross(c.Sub(p)) / denom
	w1 := c.Sub(p).Cross(a.Sub(p)) / denom
	w2 := 1.0 - w0 - w1
	const edgeMargin = 1e-5
	if w0 >= -edgeMargin && w1 >= -edgeMargin && w2 >= -edgeMargin {
		near := w0 < edgeMargin || w1 < edgeMargin || w2 < edgeMargin
		return w0 >= 0 && w1 >= 0 && w2 >= 0, near
	}
	return false, false
}

func pointInHLRTri(p Vec2, t hlrTri) (z float64, inside bool, nearEdge bool) {
	a, b, c := t.a, t.b, t.c
	za, zb, zc := t.za, t.zb, t.zc
	denom := b.Sub(a).Cross(c.Sub(a))
	if math.Abs(denom) <= 1e-14 {
		return 0, false, false
	}
	if denom < 0 {
		b, c = c, b
		zb, zc = zc, zb
		denom = -denom
	}
	w0 := b.Sub(p).Cross(c.Sub(p)) / denom
	w1 := c.Sub(p).Cross(a.Sub(p)) / denom
	w2 := 1.0 - w0 - w1
	const edgeMargin = 1e-5
	if w0 >= -edgeMargin && w1 >= -edgeMargin && w2 >= -edgeMargin {
		near := w0 < edgeMargin || w1 < edgeMargin || w2 < edgeMargin
		return w0*za + w1*zb + w2*zc, w0 >= 0 && w1 >= 0 && w2 >= 0, near
	}
	return 0, false, false
}

// verifyByRandomRays checks exact visibility, non-overlap, and zero holes against
// the analytical depth oracle over N deterministic random rays.
func verifyByRandomRays(t *testing.T, src []hlrTri, got []ProjectedTri, rays int, seed int64) {
	t.Helper()
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	for _, tr := range src {
		for _, p := range [3]Vec2{tr.a, tr.b, tr.c} {
			minX = math.Min(minX, p.X)
			maxX = math.Max(maxX, p.X)
			minY = math.Min(minY, p.Y)
			maxY = math.Max(maxY, p.Y)
		}
		for _, z := range [3]float64{tr.za, tr.zb, tr.zc} {
			minZ = math.Min(minZ, z)
			maxZ = math.Max(maxZ, z)
		}
	}
	if math.IsInf(minX, 1) {
		return
	}
	zScale := math.Max(maxZ-minZ, math.Max(math.Abs(minZ), math.Abs(maxZ)))
	epsZ := math.Max(1e-9, 1e-7*zScale)
	// Slightly larger ambiguity guard on rays near exact crossing lines.
	zAmbig := math.Max(1e-6, 10*epsZ)

	padX := 0.05 * math.Max(maxX-minX, 1)
	padY := 0.05 * math.Max(maxY-minY, 1)
	rng := rand.New(rand.NewSource(seed))

	checked, hits := 0, 0
	for r := 0; r < rays; r++ {
		p := V2(
			minX-padX+rng.Float64()*(maxX-minX+2*padX),
			minY-padY+rng.Float64()*(maxY-minY+2*padY),
		)

		// Ground truth from src.
		bestIdx := -1
		bestZ := math.Inf(-1)
		ambiguous := false
		for i, tr := range src {
			if p.X < tr.minX-1e-4 || p.X > tr.maxX+1e-4 || p.Y < tr.minY-1e-4 || p.Y > tr.maxY+1e-4 {
				continue
			}
			z, in, near := pointInHLRTri(p, tr)
			if near {
				ambiguous = true
				break
			}
			if !in {
				continue
			}
			if bestIdx < 0 {
				bestIdx = i
				bestZ = z
			} else if z > bestZ+epsZ {
				if z-bestZ < zAmbig {
					ambiguous = true
					break
				}
				bestIdx = i
				bestZ = z
			} else if math.Abs(z-bestZ) <= epsZ {
				// Coplanar tie-breaker: smaller original index wins.
				if i < bestIdx {
					bestIdx = i
					bestZ = z
				}
			} else if bestZ-z < zAmbig {
				ambiguous = true
				break
			}
		}
		if ambiguous {
			continue
		}

		// Actual hits in got.
		gotHits := 0
		var gotTri ProjectedTri
		gotNear := false
		for _, gt := range got {
			in, near := pointInProjectedTri(p, gt)
			if near {
				gotNear = true
				break
			}
			if in {
				gotHits++
				gotTri = gt
			}
		}
		if gotNear {
			continue
		}

		checked++
		if bestIdx < 0 {
			if gotHits != 0 {
				t.Fatalf("ray %d at (%.4f,%.4f): expected background (0 hits), got %d hits", r, p.X, p.Y, gotHits)
			}
			continue
		}
		hits++
		if gotHits != 1 {
			t.Fatalf("ray %d at (%.4f,%.4f): expected exactly 1 visible tri (src[%d] %s %.3f), got %d hits",
				r, p.X, p.Y, bestIdx, src[bestIdx].color, src[bestIdx].shade, gotHits)
		}
		want := src[bestIdx]
		if gotTri.Color != want.color || math.Abs(gotTri.Shade-want.shade) > 1e-9 {
			t.Fatalf("ray %d at (%.4f,%.4f): got (%s, %.4f), want src[%d] (%s, %.4f)",
				r, p.X, p.Y, gotTri.Color, gotTri.Shade, bestIdx, want.color, want.shade)
		}
	}
	if checked < rays/2 || hits == 0 {
		t.Fatalf("insufficient valid rays checked=%d hits=%d out of %d", checked, hits, rays)
	}
}

func TestVisibleFillCoreCases(t *testing.T) {
	t.Run("PartialOverlapAndArea", func(t *testing.T) {
		// Back square split into 2 tris: [0,10]x[0,10] at z=0 (area=100).
		// Front square split into 2 tris: [5,15]x[0,10] at z=5 (area=100).
		// Overlap is [5,10]x[0,10] (area=50). Union visible area = 150.
		src := []hlrTri{
			makeTestTri(V2(0, 0), V2(10, 0), V2(10, 10), 0, 0, 0, "#back", 0.4),
			makeTestTri(V2(0, 0), V2(10, 10), V2(0, 10), 0, 0, 0, "#back", 0.4),
			makeTestTri(V2(5, 0), V2(15, 0), V2(15, 10), 5, 5, 5, "#front", 0.9),
			makeTestTri(V2(5, 0), V2(15, 10), V2(5, 10), 5, 5, 5, "#front", 0.9),
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill returned ok=false")
		}
		area := totalProjectedArea(got)
		if math.Abs(area-150.0) > 1e-6 {
			t.Fatalf("visible area = %.6f, want 150.0", area)
		}
		verifyByRandomRays(t, src, got, 4000, 1)
	})

	t.Run("FullOcclusion", func(t *testing.T) {
		src := []hlrTri{
			makeTestTri(V2(2, 2), V2(8, 2), V2(5, 8), 1, 1, 1, "#back", 0.3),
			makeTestTri(V2(0, 0), V2(12, 0), V2(6, 12), 10, 10, 10, "#front", 0.9),
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill returned ok=false")
		}
		if len(got) != 1 || got[0].Color != "#front" {
			t.Fatalf("expected only front triangle to survive, got %d tris: %+v", len(got), got)
		}
		verifyByRandomRays(t, src, got, 2000, 2)
	})

	t.Run("MultipleOccluders", func(t *testing.T) {
		// One large back triangle occluded by 5 front triangles at different depths.
		src := []hlrTri{
			makeTestTri(V2(0, 0), V2(20, 0), V2(10, 20), 0, 0, 0, "#base", 0.4),
			makeTestTri(V2(4, 2), V2(9, 2), V2(6.5, 8), 2, 2, 2, "#o1", 0.6),
			makeTestTri(V2(11, 2), V2(16, 2), V2(13.5, 8), 3, 3, 3, "#o2", 0.7),
			makeTestTri(V2(7, 5), V2(13, 5), V2(10, 12), 5, 5, 5, "#o3", 0.8),
			makeTestTri(V2(8, 11), V2(12, 11), V2(10, 16), 4, 4, 4, "#o4", 0.85),
			makeTestTri(V2(9, 1), V2(11, 1), V2(10, 14), 7, 7, 7, "#o5", 0.95),
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill returned ok=false")
		}
		// All occluders lie strictly inside the base triangle, so total visible area
		// must equal the base triangle's area (0.5 * 20 * 20 = 200).
		area := totalProjectedArea(got)
		if math.Abs(area-200.0) > 1e-5 {
			t.Fatalf("visible area = %.6f, want 200.0", area)
		}
		verifyByRandomRays(t, src, got, 6000, 3)
	})

	t.Run("CrossingPlanesAndNewellCycle", func(t *testing.T) {
		// Two triangles piercing each other in 3D:
		// T0 slopes up with X: z = x (from 0 to 10)
		// T1 slopes down with X: z = 10 - x (from 10 to 0)
		// They cross along x = 5.
		srcCross := []hlrTri{
			makeTestTri(V2(0, 0), V2(10, 0), V2(5, 10), 0, 10, 5, "#t0", 0.5),
			makeTestTri(V2(0, 10), V2(10, 10), V2(5, 0), 10, 0, 5, "#t1", 0.9),
		}
		gotCross, ok := visibleFill(srcCross)
		if !ok {
			t.Fatalf("visibleFill(crossing) returned ok=false")
		}
		verifyByRandomRays(t, srcCross, gotCross, 5000, 4)

		// 3-triangle cyclic occlusion (Newell cycle): A over B over C over A.
		// No painter's sort order can render this correctly!
		srcCycle := []hlrTri{
			makeTestTri(V2(0, 0), V2(10, 2), V2(2, 5), 0, 10, 2, "#A", 0.4),
			makeTestTri(V2(8, 0), V2(8, 10), V2(4, 3), 0, 10, 2, "#B", 0.7),
			makeTestTri(V2(10, 8), V2(0, 8), V2(6, 4), 0, 10, 2, "#C", 0.95),
		}
		gotCycle, ok := visibleFill(srcCycle)
		if !ok {
			t.Fatalf("visibleFill(cycle) returned ok=false")
		}
		verifyByRandomRays(t, srcCycle, gotCycle, 5000, 5)
	})

	t.Run("CoplanarOverlap", func(t *testing.T) {
		// Three coplanar triangles at z = 5 with partial & full overlap.
		// Union of [0,10]x[0,10] and [5,15]x[0,10] has exact area 150.
		src := []hlrTri{
			makeTestTri(V2(0, 0), V2(10, 0), V2(10, 10), 5, 5, 5, "#c0", 0.5),
			makeTestTri(V2(0, 0), V2(10, 10), V2(0, 10), 5, 5, 5, "#c1", 0.6),
			makeTestTri(V2(5, 0), V2(15, 0), V2(15, 10), 5, 5, 5, "#c2", 0.7),
			makeTestTri(V2(5, 0), V2(15, 10), V2(5, 10), 5, 5, 5, "#c3", 0.8),
			// Exact duplicate of c0 at same z: must be completely suppressed with no double-draw.
			makeTestTri(V2(0, 0), V2(10, 0), V2(10, 10), 5, 5, 5, "#dup", 0.9),
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(coplanar) returned ok=false")
		}
		area := totalProjectedArea(got)
		if math.Abs(area-150.0) > 1e-5 {
			t.Fatalf("coplanar union area = %.6f, want 150.0", area)
		}
		verifyByRandomRays(t, src, got, 5000, 6)
	})

	t.Run("SharedEdgesNoFragmentation", func(t *testing.T) {
		// 4x4 grid of adjacent triangles (32 tris) sharing edges on a folded surface.
		// None overlap in 2D, so every triangle must survive intact without splitting.
		var src []hlrTri
		for iy := 0; iy < 4; iy++ {
			for ix := 0; ix < 4; ix++ {
				x0, y0 := float64(ix*10), float64(iy*10)
				x1, y1 := x0+10, y0+10
				z00 := float64(ix+iy) * 2.0
				z10 := float64(ix+1+iy) * 2.0
				z11 := float64(ix+1+iy+1) * 2.0
				z01 := float64(ix+iy+1) * 2.0
				src = append(src,
					makeTestTri(V2(x0, y0), V2(x1, y0), V2(x1, y1), z00, z10, z11, "#g", 0.5+0.01*float64(ix+iy)),
					makeTestTri(V2(x0, y0), V2(x1, y1), V2(x0, y1), z00, z11, z01, "#g", 0.6+0.01*float64(ix+iy)),
				)
			}
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(shared edges) returned ok=false")
		}
		if len(got) != len(src) {
			t.Fatalf("shared-edge mesh fragmented: got %d tris, want %d", len(got), len(src))
		}
		area := totalProjectedArea(got)
		if math.Abs(area-1600.0) > 1e-6 {
			t.Fatalf("shared-edge mesh area = %.6f, want 1600.0", area)
		}
		verifyByRandomRays(t, src, got, 4000, 7)
	})

	t.Run("FineDetailDepthSeparation", func(t *testing.T) {
		// Two triangles on a 100mm sheet separated by only 0.002mm in Z.
		// Threshold must NOT swallow this fine detail.
		src := []hlrTri{
			makeTestTri(V2(0, 0), V2(100, 0), V2(50, 100), 0, 0, 0, "#back", 0.4),
			makeTestTri(V2(45, 45), V2(55, 45), V2(50, 55), 0.002, 0.002, 0.002, "#detail", 0.95),
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(fine detail) returned ok=false")
		}
		verifyByRandomRays(t, src, got, 5000, 8)
	})

	t.Run("ClockwiseAndDegenerate", func(t *testing.T) {
		src := []hlrTri{
			// CW winding (negative denom)
			makeTestTri(V2(0, 0), V2(0, 10), V2(10, 0), 0, 0, 0, "#cw", 0.5),
			// Degenerate zero-area sliver
			makeTestTri(V2(0, 0), V2(5, 5), V2(10, 10), 5, 5, 5, "#deg", 0.9),
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(cw+deg) returned ok=false")
		}
		if len(got) != 1 || math.Abs(totalProjectedArea(got)-50.0) > 1e-6 {
			t.Fatalf("unexpected cw+deg result: len=%d area=%.6f", len(got), totalProjectedArea(got))
		}
	})

	t.Run("Random3DTrianglesStress", func(t *testing.T) {
		rng := rand.New(rand.NewSource(99))
		src := make([]hlrTri, 0, 40)
		for i := 0; i < 40; i++ {
			cx := rng.Float64() * 80
			cy := rng.Float64() * 80
			a := V2(cx+(rng.Float64()-0.5)*35, cy+(rng.Float64()-0.5)*35)
			b := V2(cx+(rng.Float64()-0.5)*35, cy+(rng.Float64()-0.5)*35)
			c := V2(cx+(rng.Float64()-0.5)*35, cy+(rng.Float64()-0.5)*35)
			za := rng.Float64() * 50
			zb := rng.Float64() * 50
			zc := rng.Float64() * 50
			src = append(src, makeTestTri(a, b, c, za, zb, zc, fmt.Sprintf("#r%02d", i), 0.35+0.6*float64(i)/40.0))
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(random 3D) returned ok=false")
		}
		verifyByRandomRays(t, src, got, 10000, 9)
	})
}

func TestVisibleFillRealGeometry(t *testing.T) {
	t.Run("PlateWithHoleIso", func(t *testing.T) {
		part := NewPresetPart("plate") // 80x60x12 with central through-hole
		build := part.Rebuild()
		if len(build.Bodies) == 0 {
			t.Fatalf("plate rebuild produced no bodies")
		}
		bodies := []projectedBody{{compID: "plate", color: "#b7c3cf", meshes: build.Bodies}}
		src := projectBodiesToHLRTris(bodies, "iso", 1.5)
		if len(src) == 0 {
			t.Fatalf("plate iso projection produced 0 tris")
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(plate iso) returned ok=false")
		}
		t.Logf("plate iso: src=%d -> visible=%d tris, area=%.2f", len(src), len(got), totalProjectedArea(got))
		verifyByRandomRays(t, src, got, 8000, 101)
	})

	t.Run("SteppedShaftIso", func(t *testing.T) {
		part := NewPresetPart("shaft")
		build := part.Rebuild()
		if len(build.Bodies) == 0 {
			t.Fatalf("shaft rebuild produced no bodies")
		}
		bodies := []projectedBody{{compID: "shaft", color: "#9ab0c4", meshes: build.Bodies}}
		src := projectBodiesToHLRTris(bodies, "dimetric", 1.2)
		if len(src) == 0 {
			t.Fatalf("shaft dimetric projection produced 0 tris")
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(shaft dimetric) returned ok=false")
		}
		t.Logf("shaft dimetric: src=%d -> visible=%d tris, area=%.2f", len(src), len(got), totalProjectedArea(got))
		verifyByRandomRays(t, src, got, 8000, 102)
	})

	t.Run("MultiPartAssemblyIso", func(t *testing.T) {
		plate := NewPresetPart("plate")
		blk := NewPresetPart("block")
		asm := NewAssemblyDoc("多零件装配")
		asm.Components = []*AssemblyComponent{
			{ID: "p1", Name: "板<1>", PartName: "板", InstanceNum: 1, Color: "#8fa8c8", EmbeddedPart: plate, Pose: Pose{Pos: V3(0, 0, 0), Rot: IdentityQuat()}, Fixed: true},
			{ID: "b1", Name: "块<1>", PartName: "块", InstanceNum: 1, Color: "#d49a6a", EmbeddedPart: blk, Pose: Pose{Pos: V3(25, 10, 12), Rot: IdentityQuat()}, Fixed: true},
			{ID: "b2", Name: "块<2>", PartName: "块", InstanceNum: 2, Color: "#7ab88c", EmbeddedPart: blk, Pose: Pose{Pos: V3(-20, -10, -25), Rot: IdentityQuat()}, Fixed: true},
		}
		asmBuild := asm.Rebuild(nil)
		var bodies []projectedBody
		for _, rc := range asmBuild.Components {
			bodies = append(bodies, projectedBody{
				compID: rc.Comp.ID,
				color:  rc.Comp.Color,
				meshes: rc.WorldMeshes,
			})
		}
		src := projectBodiesToHLRTris(bodies, "iso", 1.0)
		if len(src) == 0 {
			t.Fatalf("assembly iso projection produced 0 tris")
		}
		got, ok := visibleFill(src)
		if !ok {
			t.Fatalf("visibleFill(assembly iso) returned ok=false")
		}
		t.Logf("assembly iso: src=%d -> visible=%d tris, area=%.2f", len(src), len(got), totalProjectedArea(got))
		verifyByRandomRays(t, src, got, 10000, 103)
	})
}

func TestVisibleFillBudgetFallback(t *testing.T) {
	// Build a stack of partially overlapping triangles to trigger each budget limit.
	var src []hlrTri
	for i := 0; i < 120; i++ {
		off := float64(i) * 0.25
		src = append(src, makeTestTri(
			V2(off, 0), V2(off+40, 0), V2(off+20, 40),
			float64(i), float64(i), float64(i),
			fmt.Sprintf("#c%d", i), 0.5,
		))
	}

	if got, ok := visibleFillWithBudget(src, fillBudget{maxInputTris: 10}); ok || got != nil {
		t.Fatalf("expected input-limit fallback, got ok=%v len=%d", ok, len(got))
	}
	if got, ok := visibleFillWithBudget(src, fillBudget{maxOutputTris: 5}); ok || got != nil {
		t.Fatalf("expected output-limit fallback, got ok=%v len=%d", ok, len(got))
	}
	if got, ok := visibleFillWithBudget(src, fillBudget{maxOps: 10}); ok || got != nil {
		t.Fatalf("expected op-limit fallback, got ok=%v len=%d", ok, len(got))
	}

	// One small triangle strictly inside a larger triangle splits it into 3 fragments.
	holeSrc := []hlrTri{
		makeTestTri(V2(0, 0), V2(20, 0), V2(10, 20), 0, 0, 0, "#big", 0.4),
		makeTestTri(V2(8, 4), V2(12, 4), V2(10, 8), 5, 5, 5, "#small", 0.9),
	}
	if got, ok := visibleFillWithBudget(holeSrc, fillBudget{maxFragsPerTri: 2}); ok || got != nil {
		t.Fatalf("expected frag-limit fallback, got ok=%v len=%d", ok, len(got))
	}
}

func TestVisibleFillPerformanceLargeAssembly(t *testing.T) {
	// Build a large assembly-like scene: 5x4 grid of 3D plates with holes / blocks
	// stacked in 2 depth layers (~3,000+ projected triangles).
	plate := NewPresetPart("plate")
	plateBuild := plate.Rebuild()
	if len(plateBuild.Bodies) == 0 {
		t.Fatalf("plate build empty")
	}
	baseMesh := plateBuild.Bodies[0]

	var bodies []projectedBody
	for layer := 0; layer < 2; layer++ {
		for gx := 0; gx < 5; gx++ {
			for gy := 0; gy < 4; gy++ {
				pose := Pose{
					Pos: V3(float64(gx)*90+float64(layer)*35, float64(gy)*70+float64(layer)*25, float64(layer)*40),
					Rot: IdentityQuat(),
				}
				bodies = append(bodies, projectedBody{
					compID: fmt.Sprintf("p_%d_%d_%d", layer, gx, gy),
					color:  fmt.Sprintf("#%02x%02x%02x", 120+layer*40, 140+gx*15, 160+gy*15),
					meshes: []*Mesh{baseMesh.Transform(pose.ToMat4())},
				})
			}
		}
	}

	src := projectBodiesToHLRTris(bodies, "iso", 0.5)
	if len(src) < 1500 {
		t.Fatalf("expected >= 1500 tris in large assembly test, got %d", len(src))
	}

	start := time.Now()
	got, ok := visibleFill(src)
	elapsed := time.Since(start)
	if !ok {
		t.Fatalf("visibleFill(large assembly %d tris) unexpectedly degraded after %v", len(src), elapsed)
	}
	t.Logf("large assembly: src=%d -> visible=%d tris in %v", len(src), len(got), elapsed)
	verifyByRandomRays(t, src, got, 4000, 202)
}

func TestShadingVisibilityLimits(t *testing.T) {
	// 1,100 wide triangles span 33×33 cells each, exceeding the total
	// reference budget. A depth-sorted pass must keep every fragment.
	tris := make([]hlrTri, 1100)
	for i := range tris {
		z := float64(len(tris) - i)
		tris[i] = makeTestTri(V2(z/1e5, 0), V2(100, 0), V2(0, 100), z, z, z, "#00ff00", 1)
	}
	var p ProjectedViewResult
	p.shadeProjection(tris)
	if !p.ShadingApprox || len(p.ShadedTris) != len(tris) {
		t.Fatal("expected bounded fallback", len(p.ShadedTris))
	}
	for i, tri := range p.ShadedTris {
		if tri.A != tris[len(tris)-1-i].a {
			t.Fatal("depth order lost at", i)
		}
	}
	tris[1].a.Y = math.NaN()
	tris[2].zb = math.Inf(1)
	p.shadeProjection(tris[:3])
	if !p.ShadingApprox || len(p.ShadedTris) != 1 || p.ShadedTris[0].A != tris[0].a {
		t.Fatal("nonfinite output")
	}
	p.shadeProjection(tris[:1])
	if p.ShadingApprox || len(p.ShadedTris) != 1 {
		t.Fatal("stale fallback")
	}
}
