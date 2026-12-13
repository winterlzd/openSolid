package cad

import (
	"math"
	"slices"
	"testing"
)

func makeRectSketch(doc *Document, id, name string, pl Plane, x0, y0, x1, y1 float64) *Sketch {
	s := &Sketch{ID: id, Name: name, Support: "Front", Plane: pl}
	s.Entities = append(s.Entities,
		&Entity{ID: id + "_l1", Kind: EntityLine, Pts: []Vec2{{x0, y0}, {x1, y0}}},
		&Entity{ID: id + "_l2", Kind: EntityLine, Pts: []Vec2{{x1, y0}, {x1, y1}}},
		&Entity{ID: id + "_l3", Kind: EntityLine, Pts: []Vec2{{x1, y1}, {x0, y1}}},
		&Entity{ID: id + "_l4", Kind: EntityLine, Pts: []Vec2{{x0, y1}, {x0, y0}}},
	)
	doc.Sketches = append(doc.Sketches, s)
	return s
}

func makeOpenLineSketch(doc *Document, id, name string, pl Plane, a, b Vec2) *Sketch {
	s := &Sketch{ID: id, Name: name, Support: "Front", Plane: pl}
	s.Entities = append(s.Entities, &Entity{ID: id + "_l1", Kind: EntityLine, Pts: []Vec2{a, b}})
	doc.Sketches = append(doc.Sketches, s)
	return s
}

func makeCircleSketch(doc *Document, id, name string, pl Plane, cx, cy, r float64) *Sketch {
	s := &Sketch{ID: id, Name: name, Support: "Front", Plane: pl}
	s.Entities = append(s.Entities, &Entity{ID: id + "_c1", Kind: EntityCircle, Pts: []Vec2{{cx, cy}}, Radius: r})
	doc.Sketches = append(doc.Sketches, s)
	return s
}

func TestSurfaceExtrudeOpenClosedAndCapped(t *testing.T) {
	// 1. Open single-line extruded surface: 40mm line extruded 20mm -> area = 800 mm², open edges > 0.
	doc := NewDocument()
	makeOpenLineSketch(doc, "sk1", "草图1", PlaneXY(), V2(0, 0), V2(40, 0))
	doc.Features = append(doc.Features, &Feature{
		ID: "f1", Name: "曲面-拉伸1", Kind: FeatSurfaceExtrude, SketchID: "sk1", Depth: 20,
	})
	res := doc.Rebuild()
	if res.Error != "" {
		t.Fatalf("unexpected build error: %s", res.Error)
	}
	if len(res.Bodies) != 0 {
		t.Fatalf("expected 0 solid bodies, got %d", len(res.Bodies))
	}
	if len(res.SurfaceBodies) != 1 || len(res.SurfaceTess) != 1 {
		t.Fatalf("expected 1 surface body & tess, got %d / %d", len(res.SurfaceBodies), len(res.SurfaceTess))
	}
	sb := res.SurfaceBodies[0]
	if sb.Closed {
		t.Fatalf("open line extruded surface should not be closed")
	}
	if area := sb.Mesh.Area(); math.Abs(area-800) > 1e-2 {
		t.Fatalf("open extrude surface area = %.3f, want 800", area)
	}
	if len(res.SurfaceTess[0].OpenEdges) == 0 {
		t.Fatalf("expected non-empty open boundary edges on open surface tessellation")
	}

	// 2. Closed rectangle extruded midplane with CapEnds -> watertight closed surface body!
	doc2 := NewDocument()
	makeRectSketch(doc2, "sk1", "草图1", PlaneXY(), 0, 0, 20, 10)
	doc2.Features = append(doc2.Features, &Feature{
		ID: "f1", Name: "曲面-拉伸1", Kind: FeatSurfaceExtrude, SketchID: "sk1",
		Depth: 30, Midplane: true, CapEnds: true,
	})
	res2 := doc2.Rebuild()
	if res2.Error != "" || len(res2.SurfaceBodies) != 1 {
		t.Fatalf("capped extrude failed: err=%q surfaces=%d", res2.Error, len(res2.SurfaceBodies))
	}
	sb2 := res2.SurfaceBodies[0]
	if !sb2.Closed {
		t.Fatalf("capped closed rectangle extrude should be closed (0 open edges)")
	}
	wantArea := 2*(20*10) + 2*(20*30) + 2*(10*30) // 400 + 1200 + 600 = 2200
	if area := sb2.Mesh.Area(); math.Abs(area-float64(wantArea)) > 1.0 {
		t.Fatalf("capped extrude area = %.2f, want %d", area, wantArea)
	}
}

func TestSurfaceRevolveSweepLoftPlanarOffset(t *testing.T) {
	// 1. Revolve open line around Y axis (x=10, y=0..20, 360°) -> cylinder surface area = 2*pi*10*20 ≈ 1256.64
	doc := NewDocument()
	makeOpenLineSketch(doc, "sk1", "草图1", PlaneXY(), V2(10, 0), V2(10, 20))
	doc.Features = append(doc.Features, &Feature{
		ID: "f1", Name: "曲面-旋转1", Kind: FeatSurfaceRevolve, SketchID: "sk1", Axis: "y", Angle: 360,
	})
	res := doc.Rebuild()
	if res.Error != "" || len(res.SurfaceBodies) != 1 {
		t.Fatalf("revolve surface failed: %s", res.Error)
	}
	wantRevArea := 2 * math.Pi * 10 * 20
	if got := res.SurfaceBodies[0].Mesh.Area(); math.Abs(got-wantRevArea) > 15 {
		t.Fatalf("revolve cylinder surface area = %.2f, want ~%.2f", got, wantRevArea)
	}

	// 2. Sweep open line along straight path (10mm line swept 40mm along Z -> area = 400)
	docSw := NewDocument()
	makeOpenLineSketch(docSw, "prof", "轮廓", PlaneXY(), V2(-5, 0), V2(5, 0))
	makeOpenLineSketch(docSw, "path", "路径", PlaneXZ(), V2(0, 0), V2(0, 40))
	docSw.Features = append(docSw.Features, &Feature{
		ID: "f1", Name: "曲面-扫描1", Kind: FeatSurfaceSweep, SketchID: "prof", PathSketchID: "path",
	})
	resSw := docSw.Rebuild()
	if resSw.Error != "" || len(resSw.SurfaceBodies) != 1 {
		t.Fatalf("sweep surface failed: %s", resSw.Error)
	}
	if got := resSw.SurfaceBodies[0].Mesh.Area(); math.Abs(got-400) > 2 {
		t.Fatalf("sweep surface area = %.2f, want 400", got)
	}

	// 3. Loft open curves across 3 planes -> smooth sheet body
	docLf := NewDocument()
	makeOpenLineSketch(docLf, "p1", "轮廓1", PlaneXY(), V2(0, 0), V2(20, 0))
	makeOpenLineSketch(docLf, "p2", "轮廓2", Plane{Origin: V3(0, 0, 15), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, V2(0, 5), V2(20, 5))
	makeOpenLineSketch(docLf, "p3", "轮廓3", Plane{Origin: V3(0, 0, 30), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, V2(0, 0), V2(20, 0))
	docLf.Features = append(docLf.Features, &Feature{
		ID: "f1", Name: "曲面-放样1", Kind: FeatSurfaceLoft, ProfileSketchIDs: []string{"p1", "p2", "p3"},
	})
	resLf := docLf.Rebuild()
	if resLf.Error != "" || len(resLf.SurfaceBodies) != 1 {
		t.Fatalf("loft surface failed: %s", resLf.Error)
	}
	if resLf.SurfaceBodies[0].Mesh.Area() < 600 {
		t.Fatalf("expected lofted curved sheet area > 600, got %.2f", resLf.SurfaceBodies[0].Mesh.Area())
	}

	// 4. Planar surface from closed sketch + Offset surface (distance=0 copy AND distance=5 offset)
	docPl := NewDocument()
	makeRectSketch(docPl, "sk1", "草图1", PlaneXY(), 0, 0, 30, 20)
	docPl.Features = append(docPl.Features, &Feature{
		ID: "f1", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "sk1",
	})
	resPl := docPl.Rebuild()
	if resPl.Error != "" || len(resPl.SurfaceBodies) != 1 {
		t.Fatalf("planar surface failed: %s", resPl.Error)
	}
	if got := resPl.SurfaceBodies[0].Mesh.Area(); math.Abs(got-600) > 1e-2 {
		t.Fatalf("planar surface area = %.2f, want 600", got)
	}
	topFaceID := resPl.SurfaceTess[0].FaceGroups[0].ID

	// Copy surface (distance = 0) + Offset surface (distance = 10)
	docPl.Features = append(docPl.Features,
		&Feature{
			ID: "f2", Name: "等距曲面1", Kind: FeatSurfaceOffset, Distance: 0,
			Faces: []FaceRef{{TopoID: topFaceID}},
		},
		&Feature{
			ID: "f3", Name: "等距曲面2", Kind: FeatSurfaceOffset, Distance: 10,
			Faces: []FaceRef{{TopoID: topFaceID}},
		},
	)
	resOff := docPl.Rebuild()
	if resOff.Error != "" || len(resOff.SurfaceBodies) != 3 {
		t.Fatalf("offset surface failed: err=%q count=%d", resOff.Error, len(resOff.SurfaceBodies))
	}
	_, maxZ := resOff.SurfaceBodies[2].Mesh.Bounds()
	if math.Abs(maxZ.Z-10) > 1e-3 {
		t.Fatalf("offset surface Z = %.3f, want 10", maxZ.Z)
	}
}

func TestSurfaceTrimPlaneSketchAndMutual(t *testing.T) {
	// 1. Plane trim: 40x20 planar surface centered at X in [-20, 20], trimmed by Right plane (X=0) -> area = 400!
	doc := NewDocument()
	makeRectSketch(doc, "sk1", "草图1", PlaneXY(), -20, 0, 20, 20)
	doc.Features = append(doc.Features,
		&Feature{ID: "f1", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "sk1"},
		&Feature{
			ID: "f2", Name: "剪裁曲面1", Kind: FeatSurfaceTrim,
			SurfaceID: "surf_f1", TrimMode: "standard", TrimToolKind: "plane", TrimToolID: "Right", TrimKeep: true,
		},
	)
	res := doc.Rebuild()
	if res.Error != "" || len(res.SurfaceBodies) != 1 {
		t.Fatalf("plane trim failed: err=%q surfaces=%d", res.Error, len(res.SurfaceBodies))
	}
	if area := res.SurfaceBodies[0].Mesh.Area(); math.Abs(area-400) > 1.0 {
		t.Fatalf("plane trimmed area = %.2f, want 400", area)
	}

	// 2. Sketch trim: cut a 10x10 square hole out of a 40x40 planar surface (remove inside -> 1600 - 100 = 1500)
	docSk := NewDocument()
	makeRectSketch(docSk, "sk1", "外板", PlaneXY(), -20, -20, 20, 20)
	makeRectSketch(docSk, "sk2", "切口", PlaneXY(), -5, -5, 5, 5)
	docSk.Features = append(docSk.Features,
		&Feature{ID: "f1", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "sk1"},
		&Feature{
			ID: "f2", Name: "剪裁曲面1", Kind: FeatSurfaceTrim,
			SurfaceID: "surf_f1", TrimMode: "standard", TrimToolKind: "sketch", TrimToolID: "sk2", TrimKeep: false,
		},
	)
	resSk := docSk.Rebuild()
	if resSk.Error != "" || len(resSk.SurfaceBodies) != 1 {
		t.Fatalf("sketch trim failed: err=%q surfaces=%d", resSk.Error, len(resSk.SurfaceBodies))
	}
	if area := resSk.SurfaceBodies[0].Mesh.Area(); math.Abs(area-1500) > 2.0 {
		t.Fatalf("sketch trimmed area = %.2f, want 1500", area)
	}

	// 3. Surface-by-surface standard trim AND mutual trim:
	// Surf A: XY plane [-20,20] x [-20,20] at Z=0 (area 1600)
	// Surf B: YZ plane at X=0, Y in [-20,20], Z in [-20,20] (area 1600)
	docStd := NewDocument()
	makeRectSketch(docStd, "skA", "草图A", PlaneXY(), -20, -20, 20, 20)
	makeOpenLineSketch(docStd, "skB", "草图B", PlaneXY(), V2(0, -20), V2(0, 20))
	docStd.Features = append(docStd.Features,
		&Feature{ID: "f1", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "skA"},
		&Feature{ID: "f2", Name: "曲面-拉伸1", Kind: FeatSurfaceExtrude, SketchID: "skB", Depth: 40, Midplane: true},
		&Feature{
			ID: "f3", Name: "剪裁曲面1", Kind: FeatSurfaceTrim,
			TrimMode: "standard", SurfaceID: "surf_f1", TrimToolKind: "surface", TrimToolID: "surf_f2", TrimKeep: true,
		},
	)
	resStd := docStd.Rebuild()
	if resStd.Error != "" || len(resStd.SurfaceBodies) != 2 {
		t.Fatalf("standard surface-by-surface trim failed: err=%q surfaces=%d", resStd.Error, len(resStd.SurfaceBodies))
	}
	if area := resStd.SurfaceBodies[0].Mesh.Area(); math.Abs(area-800) > 5.0 {
		t.Fatalf("standard surface trim area = %.2f, want ~800", area)
	}

	docMut := NewDocument()
	makeRectSketch(docMut, "skA", "草图A", PlaneXY(), -20, -20, 20, 20)
	makeOpenLineSketch(docMut, "skB", "草图B", PlaneXY(), V2(0, -20), V2(0, 20))
	docMut.Features = append(docMut.Features,
		&Feature{ID: "f1", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "skA"},
		&Feature{ID: "f2", Name: "曲面-拉伸1", Kind: FeatSurfaceExtrude, SketchID: "skB", Depth: 40, Midplane: true},
		&Feature{
			ID: "f3", Name: "相互剪裁1", Kind: FeatSurfaceTrim,
			TrimMode: "mutual", SurfaceIDs: []string{"surf_f1", "surf_f2"}, TrimKeep: true,
		},
	)
	resMut := docMut.Rebuild()
	if resMut.Error != "" || len(resMut.SurfaceBodies) != 1 {
		t.Fatalf("mutual trim failed: err=%q surfaces=%d warnings=%v", resMut.Error, len(resMut.SurfaceBodies), resMut.Warnings)
	}
	// Half of A (800) + half of B (800) = 1600
	if area := resMut.SurfaceBodies[0].Mesh.Area(); math.Abs(area-1600) > 5.0 {
		t.Fatalf("mutual trim area = %.2f, want ~1600", area)
	}
}

func TestSurfaceKnitToSolidVolume(t *testing.T) {
	// Build a 20x10x30 box purely from 3 separate open surface bodies:
	// 1. Open extruded rectangle walls (Z=0..30, no caps)
	// 2. Planar surface at Z=0
	// 3. Planar surface at Z=30
	// Knit them with TryFormSolid=true -> MUST produce a watertight solid of volume 6000 mm³!
	doc := NewDocument()
	makeRectSketch(doc, "skBot", "底面草图", PlaneXY(), 0, 0, 20, 10)
	topPlane := Plane{Origin: V3(0, 0, 30), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
	makeRectSketch(doc, "skTop", "顶面草图", topPlane, 0, 0, 20, 10)
	doc.Features = append(doc.Features,
		&Feature{ID: "f1", Name: "曲面-拉伸1", Kind: FeatSurfaceExtrude, SketchID: "skBot", Depth: 30, CapEnds: false},
		&Feature{ID: "f2", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "skBot"},
		&Feature{ID: "f3", Name: "平面区域2", Kind: FeatSurfacePlanar, SketchID: "skTop"},
		&Feature{
			ID: "f4", Name: "曲面-缝合1", Kind: FeatSurfaceKnit,
			SurfaceIDs: []string{"surf_f1", "surf_f2", "surf_f3"}, TryFormSolid: true, KnitTolerance: 0.05,
		},
	)
	res := doc.Rebuild()
	if res.Error != "" {
		t.Fatalf("knit-to-solid error: %s warnings=%v", res.Error, res.Warnings)
	}
	if len(res.SurfaceBodies) != 0 {
		t.Fatalf("expected 0 remaining surface bodies after knit-to-solid, got %d", len(res.SurfaceBodies))
	}
	if len(res.Bodies) != 1 {
		t.Fatalf("expected 1 solid body from knit-to-solid, got %d", len(res.Bodies))
	}
	if math.Abs(res.Volume-6000) > 1.0 {
		t.Fatalf("knit-to-solid volume = %.2f, want 6000", res.Volume)
	}
	if diag := res.Bodies[0].Diagnose(); diag.OpenEdges != 0 {
		t.Fatalf("knit-to-solid should be watertight, got %d open edges", diag.OpenEdges)
	}
}

func TestSurfaceThickenVolume(t *testing.T) {
	// Thicken a 40x25 planar surface by 4mm (side1, side2, both) -> exact volume 4000 mm³!
	for _, side := range []string{"side1", "side2", "both"} {
		doc := NewDocument()
		makeRectSketch(doc, "sk1", "草图1", PlaneXY(), 0, 0, 40, 25)
		doc.Features = append(doc.Features,
			&Feature{ID: "f1", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "sk1"},
			&Feature{
				ID: "f2", Name: "加厚1", Kind: FeatSurfaceThicken,
				SurfaceID: "surf_f1", Thickness: 4, ThickenSide: side,
			},
		)
		res := doc.Rebuild()
		if res.Error != "" || len(res.Bodies) != 1 || len(res.SurfaceBodies) != 0 {
			t.Fatalf("thicken(%s) failed: err=%q solids=%d surfaces=%d", side, res.Error, len(res.Bodies), len(res.SurfaceBodies))
		}
		if math.Abs(res.Volume-4000) > 1.0 {
			t.Fatalf("thicken(%s) volume = %.2f, want 4000", side, res.Volume)
		}
		lo, hi := res.Bodies[0].Bounds()
		switch side {
		case "side1":
			if math.Abs(lo.Z-0) > 1e-3 || math.Abs(hi.Z-4) > 1e-3 {
				t.Fatalf("side1 Z bounds = [%.2f, %.2f], want [0, 4]", lo.Z, hi.Z)
			}
		case "side2":
			if math.Abs(lo.Z-(-4)) > 1e-3 || math.Abs(hi.Z-0) > 1e-3 {
				t.Fatalf("side2 Z bounds = [%.2f, %.2f], want [-4, 0]", lo.Z, hi.Z)
			}
		case "both":
			if math.Abs(lo.Z-(-2)) > 1e-3 || math.Abs(hi.Z-2) > 1e-3 {
				t.Fatalf("both Z bounds = [%.2f, %.2f], want [-2, 2]", lo.Z, hi.Z)
			}
		}
	}
}

func TestSurfaceCutSolidVolume(t *testing.T) {
	// 1. Planar surface cutting a 40x20x20 solid box (vol=16000) at Z=15 -> remaining vol = 40*20*15 = 12000 (or flip -> 4000).
	for _, flip := range []bool{false, true} {
		doc := NewDocument()
		makeRectSketch(doc, "skBox", "实体草图", PlaneXY(), 0, 0, 40, 20)
		cutPlane := Plane{Origin: V3(0, 0, 15), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
		makeRectSketch(doc, "skSurf", "切面草图", cutPlane, -10, -10, 50, 30)
		doc.Features = append(doc.Features,
			&Feature{ID: "f1", Name: "凸台-拉伸1", Kind: FeatExtrude, SketchID: "skBox", Op: "boss", Depth: 20},
			&Feature{ID: "f2", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "skSurf"},
			&Feature{ID: "f3", Name: "使用曲面切除1", Kind: FeatSurfaceCut, SurfaceID: "surf_f2", FlipCut: flip},
		)
		res := doc.Rebuild()
		if res.Error != "" || len(res.Bodies) != 1 || len(res.SurfaceBodies) != 1 {
			t.Fatalf("surface cut(flip=%v) failed: err=%q solids=%d surfaces=%d", flip, res.Error, len(res.Bodies), len(res.SurfaceBodies))
		}
		wantVol := 12000.0
		if flip {
			wantVol = 4000.0
		}
		if math.Abs(res.Volume-wantVol) > 5.0 {
			t.Fatalf("surface cut(flip=%v) volume = %.2f, want %.2f", flip, res.Volume, wantVol)
		}
	}

	// 2. Curved/angled open surface (extruded V-arch at Z in [11.2, 16]) cutting a 40x20x20 box!
	docCurved := NewDocument()
	makeRectSketch(docCurved, "skBox", "实体草图", PlaneXY(), 0, 0, 40, 20)
	skArc := &Sketch{ID: "skArc", Name: "弧线草图", Support: "Front", Plane: Plane{Origin: V3(0, 0, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, 1)}}
	skArc.Entities = append(skArc.Entities,
		&Entity{ID: "a1", Kind: EntityLine, Pts: []Vec2{{-5, 10}, {20, 16}}},
		&Entity{ID: "a2", Kind: EntityLine, Pts: []Vec2{{20, 16}, {45, 10}}},
	)
	docCurved.Sketches = append(docCurved.Sketches, skArc)
	docCurved.Features = append(docCurved.Features,
		&Feature{ID: "f1", Name: "凸台-拉伸1", Kind: FeatExtrude, SketchID: "skBox", Op: "boss", Depth: 20},
		&Feature{ID: "f2", Name: "曲面-拉伸1", Kind: FeatSurfaceExtrude, SketchID: "skArc", Depth: 60, Midplane: true},
		&Feature{ID: "f3", Name: "使用曲面切除1", Kind: FeatSurfaceCut, SurfaceID: "surf_f2", FlipCut: false},
	)
	resC := docCurved.Rebuild()
	if resC.Error != "" || len(resC.Bodies) != 1 {
		t.Fatalf("curved surface cut failed: err=%q solids=%d", resC.Error, len(resC.Bodies))
	}
	// Exact analytical split of 16000 mm³: bottom = 10880, top = 5120.
	if math.Abs(resC.Volume-10880) > 10.0 && math.Abs(resC.Volume-5120) > 10.0 {
		t.Fatalf("curved surface cut volume = %.2f, want 10880 or 5120", resC.Volume)
	}
}

func TestSurfacePlanarFromEdgeLoop(t *testing.T) {
	// Extrude an open rectangle (4 walls, no caps), then close its top open edge loop with PlanarSurfaceFromEdges!
	doc := NewDocument()
	makeRectSketch(doc, "sk1", "草图1", PlaneXY(), 0, 0, 30, 20)
	doc.Features = append(doc.Features, &Feature{
		ID: "f1", Name: "曲面-拉伸1", Kind: FeatSurfaceExtrude, SketchID: "sk1", Depth: 15, CapEnds: false,
	})
	res := doc.Rebuild()
	if len(res.SurfaceTess) != 1 {
		t.Fatalf("expected 1 surface tess")
	}
	var topEdges []EdgeRef
	for _, eg := range res.SurfaceTess[0].EdgeGroups {
		if eg.Open && math.Abs(eg.Start.Z-15) < 1e-3 && math.Abs(eg.End.Z-15) < 1e-3 {
			topEdges = append(topEdges, EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End})
		}
	}
	if len(topEdges) < 4 {
		t.Fatalf("expected 4 top open edges, got %d", len(topEdges))
	}
	doc.Features = append(doc.Features, &Feature{
		ID: "f2", Name: "平面区域1", Kind: FeatSurfacePlanar, Edges: topEdges,
	})
	res2 := doc.Rebuild()
	if res2.Error != "" || len(res2.SurfaceBodies) != 2 {
		t.Fatalf("planar from edges failed: err=%q surfaces=%d", res2.Error, len(res2.SurfaceBodies))
	}
	if area := res2.SurfaceBodies[1].Mesh.Area(); math.Abs(area-600) > 1.0 {
		t.Fatalf("planar cap from edges area = %.2f, want 600", area)
	}
}

func TestSurfaceHistoryDependenciesRollbackSuppressAndJSON(t *testing.T) {
	doc := NewDocument()
	makeRectSketch(doc, "sk1", "草图1", PlaneXY(), 0, 0, 20, 20)
	doc.Features = append(doc.Features,
		&Feature{ID: "f1", Name: "平面区域1", Kind: FeatSurfacePlanar, SketchID: "sk1"},
		&Feature{ID: "f2", Name: "加厚1", Kind: FeatSurfaceThicken, SurfaceID: "surf_f1", Thickness: 5, ThickenSide: "side1"},
	)

	res := doc.Rebuild()
	if res.Error != "" || math.Abs(res.Volume-2000) > 1.0 {
		t.Fatalf("initial build failed: err=%q vol=%.2f", res.Error, res.Volume)
	}
	// Verify parent-child dependency: f2 depends on f1!
	imp, err := doc.Impact("f1", res)
	if err != nil {
		t.Fatalf("impact error: %v", err)
	}
	if !slices.ContainsFunc(imp.Dependents, func(n HistoryNode) bool { return n.ID == "f2" }) {
		t.Fatalf("expected f2 to depend on f1, got dependents=%+v", imp.Dependents)
	}

	// Suppress f2 -> surface body reappears, solid body disappears!
	doc.Features[1].Suppressed = true
	resSup := doc.RebuildFrom(res)
	if len(resSup.SurfaceBodies) != 1 || len(resSup.Bodies) != 0 {
		t.Fatalf("after suppressing thicken: solids=%d surfaces=%d", len(resSup.Bodies), len(resSup.SurfaceBodies))
	}

	// Unsuppress f2 + rollback after f1 -> surface body visible, f2 rolled back!
	doc.Features[1].Suppressed = false
	doc.RollbackAfter = "f1"
	resRB := doc.RebuildFrom(resSup)
	if !resRB.RolledBack["f2"] || len(resRB.SurfaceBodies) != 1 || len(resRB.Bodies) != 0 {
		t.Fatalf("rollback failed: rb=%v solids=%d surfaces=%d", resRB.RolledBack["f2"], len(resRB.Bodies), len(resRB.SurfaceBodies))
	}
	doc.RollbackAfter = ""

	// JSON Marshal / Unmarshal round-trip!
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	loaded, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	resLoaded := loaded.Rebuild()
	if resLoaded.Error != "" || math.Abs(resLoaded.Volume-2000) > 1.0 {
		t.Fatalf("reloaded rebuild failed: err=%q vol=%.2f", resLoaded.Error, resLoaded.Volume)
	}
}
