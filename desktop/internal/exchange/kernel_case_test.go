package exchange

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type kernelPartCase struct {
	name       string
	category   string
	wantSolids uint32
	wantVolume float64   // 0 if checked solely against OCCT self-consistency + round-trip
	wantCenter *cad.Vec3 // optional analytic centroid check
	build      func(t *testing.T) *cad.Document
}

type kernelAssemblyCase struct {
	name       string
	wantSolids uint32
	wantVolume float64
	wantMass   float64
	wantCenter *cad.Vec3
	build      func(t *testing.T) *cad.AssemblyDoc
}

func assertRelErrorUnder(t *testing.T, label string, got, want, maxRelErr float64) {
	t.Helper()
	scale := math.Max(1.0, math.Abs(want))
	rel := math.Abs(got-want) / scale
	if math.IsNaN(got) || math.IsInf(got, 0) || rel >= maxRelErr {
		t.Errorf("%s: got %.12g, want %.12g (relErr=%.3e >= %.1e)", label, got, want, rel, maxRelErr)
	}
}

func assertCentroidNear(t *testing.T, label string, got, want cad.Vec3, tol float64) {
	t.Helper()
	if d := got.Dist(want); math.IsNaN(d) || math.IsInf(d, 0) || d > tol {
		t.Errorf("%s centroid: got %v, want %v (dist=%.3e > %.1e)", label, got, want, d, tol)
	}
}

func addPolygonSketch(d *cad.Document, name string, pl cad.Plane, cx, cy, r float64, sides int) *cad.Sketch {
	ents, cons := cad.BuildPolygon(d.NewID, cad.V2(cx, cy), r, sides, false, false)
	sk := &cad.Sketch{
		ID:          d.NewID("sk"),
		Name:        name,
		Plane:       pl,
		Entities:    ents,
		Constraints: cons,
	}
	d.Sketches = append(d.Sketches, sk)
	return sk
}

func selectEdgesForDetail(t *testing.T, d *cad.Document, f *cad.Feature, n int, match func(cad.EdgeGroup) bool) {
	t.Helper()
	b := d.Rebuild()
	if err := d.CheckModel(b); err != nil {
		t.Fatalf("detail pre-build failed: %v", err)
	}
	for _, eg := range b.BodyTess[0].EdgeGroups {
		if match(eg) && len(f.Edges) < n {
			f.Edges = append(f.Edges, cad.EdgeRef{
				TopoID:    eg.ID,
				CurveKind: eg.CurveKind,
				A:         eg.Start,
				B:         eg.End,
			})
		}
	}
	if len(f.Edges) != n {
		t.Fatalf("wanted %d edges for %q, found %d", n, f.Name, len(f.Edges))
	}
	f.ID = d.NewID("f")
	d.Features = append(d.Features, f)
}

func selectShellFaces(t *testing.T, d *cad.Document, f *cad.Feature, match func(cad.FaceGroup) bool) {
	t.Helper()
	b := d.Rebuild()
	if err := d.CheckModel(b); err != nil {
		t.Fatalf("shell pre-build failed: %v", err)
	}
	for _, fg := range b.BodyTess[0].FaceGroups {
		if match(fg) {
			f.Faces = append(f.Faces, cad.FaceRef{TopoID: fg.ID})
		}
	}
	f.ID = d.NewID("f")
	d.Features = append(d.Features, f)
}

func sheetAnalyticVolume(spec cad.SheetSpec) float64 {
	totalLen := 0.0
	for _, l := range spec.Lengths {
		totalLen += l
	}
	rMid := spec.InsideRadius + spec.Thickness/2
	for _, a := range spec.Angles {
		totalLen += math.Abs(a) * (math.Pi / 180) * rMid
	}
	vol := spec.Width * spec.Thickness * totalLen
	for _, h := range spec.Holes {
		r := h.Diameter / 2
		vol -= math.Pi * r * r * spec.Thickness
	}
	return vol
}

func buildKernelPartCases() []kernelPartCase {
	const defaultDensity = 7850.0
	_ = defaultDensity

	var cases []kernelPartCase

	// --- 1. Multi-body (6 cases) ---
	cases = append(cases,
		kernelPartCase{
			name: "MB01_SeparatedExtrudes", category: "multi-body", wantSolids: 2, wantVolume: 10000,
			wantCenter: &cad.Vec3{X: 14, Y: 0, Z: 6.5},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s1 := addRectSketch(d, "B1", planeZ(0), -20, -10, 0, 10)
				s2 := addRectSketch(d, "B2", planeZ(0), 20, -10, 40, 10)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 15, Merge: false},
				}
				return d
			},
		},
		kernelPartCase{
			name: "MB02_TouchingNonMergedPlates", category: "multi-body", wantSolids: 2, wantVolume: 12000,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 10},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s1 := addRectSketch(d, "P1", planeZ(0), -15, -10, 15, 10)
				s2 := addRectSketch(d, "P2", planeZ(10), -15, -10, 15, 10)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 10, Merge: false},
				}
				return d
			},
		},
		kernelPartCase{
			name: "MB03_ExtrudeAndRevolveCollar", category: "multi-body", wantSolids: 2, wantVolume: 4800 + 1600*math.Pi,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sBox := addRectSketch(d, "Box", planeZ(0), 25, 0, 45, 20)
				sRev := addRectSketch(d, "Ring", planeZ(0), 6, 0, 14, 10)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sBox.ID, Op: "boss", Depth: 12},
					{ID: d.NewID("f"), Kind: cad.FeatRevolve, SketchID: sRev.ID, Op: "boss", Angle: 360, Axis: "y", Merge: false},
				}
				return d
			},
		},
		kernelPartCase{
			name: "MB04_SharedThroughCutTwoCylinders", category: "multi-body", wantSolids: 2, wantVolume: 4400 * math.Pi,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sBot := addCircleSketch(d, "Bot", planeZ(0), 0, 0, 15)
				sTop := addCircleSketch(d, "Top", planeZ(22), 0, 0, 15)
				sCut := addCircleSketch(d, "Bore", planeZ(-2), 0, 0, 5)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sBot.ID, Op: "boss", Depth: 10},
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sTop.ID, Op: "boss", Depth: 12, Merge: false},
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sCut.ID, Op: "cut", Through: true, EndCondition: "through"},
				}
				return d
			},
		},
		kernelPartCase{
			name: "MB05_ThreeBodyExtrudeLoftPipe", category: "multi-body", wantSolids: 3,
			wantVolume: 20*20*15 + (math.Pi*24/3*(225+120+64)) + rectFrustumVolume(20, 20, 10, 10, 12),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sBlock := addRectSketch(d, "Block", planeZ(0), 30, -10, 50, 10)
				sC0 := addCircleSketch(d, "ConeBot", planeZ(0), 0, 0, 15)
				sC1 := addCircleSketch(d, "ConeTop", planeZ(24), 0, 0, 8)
				sR0 := addRectSketch(d, "PyrBot", planeZ(0), -45, -10, -25, 10)
				sR1 := addRectSketch(d, "PyrTop", planeZ(12), -40, -5, -30, 5)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sBlock.ID, Op: "boss", Depth: 15})
				addRuledLoftFeature(t, d, "Cone", "boss", false, sC0.ID, sC1.ID)
				addRuledLoftFeature(t, d, "Pyr", "boss", false, sR0.ID, sR1.ID)
				return d
			},
		},
		kernelPartCase{
			name: "MB06_DualBlocksWithBlindHole", category: "multi-body", wantSolids: 2,
			wantVolume: 2*30*20*10 - math.Pi*9*10,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s1 := addRectSketch(d, "L", planeZ(0), -40, -10, -10, 10)
				s2 := addRectSketch(d, "R", planeZ(0), 10, -10, 40, 10)
				sH := &cad.Sketch{ID: d.NewID("sk"), Plane: planeZ(10), Entities: []*cad.Entity{
					{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(25, 0)}},
				}}
				d.Sketches = append(d.Sketches, sH)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 10, Merge: false},
					{ID: d.NewID("f"), Kind: cad.FeatHole, SketchID: sH.ID, Op: "cut", Through: true, EndCondition: "through", HoleDiameter: 6},
				}
				return d
			},
		},
	)

	// --- 2. Fillets (6 cases) ---
	cases = append(cases,
		kernelPartCase{
			name: "FIL01_SingleEdgeBlockFillet", category: "fillets", wantSolids: 1,
			wantVolume: (60*40 - 9*(1-math.Pi/4)) * 18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "F1", Kind: cad.FeatFillet, Radius: 3}, 1,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "FIL02_FourCornersFillet", category: "fillets", wantSolids: 1,
			wantVolume: (60*40 - 4*16*(1-math.Pi/4)) * 18,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 9},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "F4", Kind: cad.FeatFillet, Radius: 4}, 4,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "FIL03_TwoTopEdgesFillet", category: "fillets", wantSolids: 1,
			wantVolume: 60*40*18 - 2*40*4*(1-math.Pi/4),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "FTop2", Kind: cad.FeatFillet, Radius: 2}, 2,
					func(e cad.EdgeGroup) bool {
						return math.Abs(e.Start.Z-18) < 1e-6 && math.Abs(e.End.Z-18) < 1e-6 && math.Abs(e.Length-40) < 1e-6
					})
				return d
			},
		},
		kernelPartCase{
			name: "FIL04_CylinderRimFillet", category: "fillets", wantSolids: 1,
			wantVolume: math.Pi*16*16*18 - math.Pi*(2*16*16-2*14*14-14*math.Pi*2-16.0/3.0),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := addCircleSketch(d, "Cyl", cad.PlaneXY(), 0, 0, 16)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 18})
				selectEdgesForDetail(t, d, &cad.Feature{Name: "RimF", Kind: cad.FeatFillet, Radius: 2}, 1,
					func(e cad.EdgeGroup) bool { return e.CurveKind == "circle" && math.Abs(e.Center.Z-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "FIL05_TiltedBlockFillet", category: "fillets", wantSolids: 1,
			wantVolume: (60*40 - 6.25*(1-math.Pi/4)) * 18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.AxisAlignedPlane(cad.V3(-8, 11, 7), cad.V3(-2, 3, 1)))
				selectEdgesForDetail(t, d, &cad.Feature{Name: "TiltF", Kind: cad.FeatFillet, Radius: 2.5}, 1,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "FIL06_FilletWithCenterThroughHole", category: "fillets", wantSolids: 1,
			wantVolume: (60*40 - 4*9*(1-math.Pi/4) - math.Pi*36) * 18,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 9},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "F4", Kind: cad.FeatFillet, Radius: 3}, 4,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				sHole := addCircleSketch(d, "Hole", planeZ(-1), 0, 0, 6)
				d.Features = append(d.Features, &cad.Feature{
					ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sHole.ID, Op: "cut", Through: true, EndCondition: "through",
				})
				return d
			},
		},
	)

	// --- 3. Chamfers (6 cases) ---
	cases = append(cases,
		kernelPartCase{
			name: "CHM01_EqualChamferTwoEdges", category: "chamfers", wantSolids: 1,
			wantVolume: (60*40 - 2*4.5) * 18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "C2", Kind: cad.FeatChamfer, Distance: 3}, 2,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "CHM02_EqualChamferFourCorners", category: "chamfers", wantSolids: 1,
			wantVolume: (60*40 - 4*4.5) * 18,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 9},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "C4", Kind: cad.FeatChamfer, Distance: 3}, 4,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "CHM03_UnequalChamfer", category: "chamfers", wantSolids: 1,
			wantVolume: (60*40 - 0.5*3*5) * 18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "CUneq", Kind: cad.FeatChamfer, Distance: 3, Distance2: 5}, 1,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "CHM04_AngledChamfer30Deg", category: "chamfers", wantSolids: 1,
			wantVolume: (60*40 - 0.5*3*3*math.Tan(math.Pi/6)) * 18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "CAng30", Kind: cad.FeatChamfer, Distance: 3, ChamferAngle: 30}, 1,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "CHM05_ReversedTiltedChamfer60Deg", category: "chamfers", wantSolids: 1,
			wantVolume: (60*40 - 0.5*3*3*math.Tan(math.Pi/3)) * 18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.AxisAlignedPlane(cad.V3(-8, 11, 7), cad.V3(-2, 3, 1)))
				selectEdgesForDetail(t, d, &cad.Feature{Name: "CAng60Rev", Kind: cad.FeatChamfer, Distance: 3, ChamferAngle: 60, Reverse: true}, 1,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				return d
			},
		},
		kernelPartCase{
			name: "CHM06_CylinderRimChamfer", category: "chamfers", wantSolids: 1,
			wantVolume: math.Pi*16*16*18 - math.Pi*4*(16-2.0/3.0),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := addCircleSketch(d, "Cyl", cad.PlaneXY(), 0, 0, 16)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 18})
				selectEdgesForDetail(t, d, &cad.Feature{Name: "RimC", Kind: cad.FeatChamfer, Distance: 2}, 1,
					func(e cad.EdgeGroup) bool { return e.CurveKind == "circle" && math.Abs(e.Center.Z-18) < 1e-6 })
				return d
			},
		},
	)

	// --- 4. Shell (7 cases) ---
	cases = append(cases,
		kernelPartCase{
			name: "SHL01_InwardClosedBox", category: "shell", wantSolids: 1,
			wantVolume: 60*40*18 - 56*36*14,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 9},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatShell, Thickness: 2})
				return d
			},
		},
		kernelPartCase{
			name: "SHL02_InwardTopOpenBox", category: "shell", wantSolids: 1,
			wantVolume: 60*40*18 - 56*36*16,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectShellFaces(t, d, &cad.Feature{Kind: cad.FeatShell, Thickness: 2},
					func(fg cad.FaceGroup) bool { return fg.Normal.Z > 0.999 })
				return d
			},
		},
		kernelPartCase{
			name: "SHL03_InwardTwoOpeningsTilted", category: "shell", wantSolids: 1,
			wantVolume: 60*40*18 - 56*36*18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				pl := cad.AxisAlignedPlane(cad.V3(3, 5, -7), cad.V3(1, 1, -2))
				detailBlock(d, pl)
				selectShellFaces(t, d, &cad.Feature{Kind: cad.FeatShell, Thickness: 2},
					func(fg cad.FaceGroup) bool { return math.Abs(fg.Normal.Dot(pl.Normal())) > 0.999 })
				return d
			},
		},
		kernelPartCase{
			name: "SHL04_OutwardClosedBox", category: "shell", wantSolids: 1,
			wantVolume: 64*44*22 - 60*40*18,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 9},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatShell, Thickness: 2, ShellOutward: true})
				return d
			},
		},
		kernelPartCase{
			name: "SHL05_OutwardOneOpeningBox", category: "shell", wantSolids: 1,
			wantVolume: 64*44*20 - 60*40*18,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectShellFaces(t, d, &cad.Feature{Kind: cad.FeatShell, Thickness: 2, ShellOutward: true},
					func(fg cad.FaceGroup) bool { return fg.Normal.Z > 0.999 })
				return d
			},
		},
		kernelPartCase{
			name: "SHL06_OutwardTwoOpeningsBox", category: "shell", wantSolids: 1,
			wantVolume: 64*44*18 - 60*40*18,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 9},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectShellFaces(t, d, &cad.Feature{Kind: cad.FeatShell, Thickness: 2, ShellOutward: true},
					func(fg cad.FaceGroup) bool { return math.Abs(fg.Normal.Z) > 0.999 })
				return d
			},
		},
		kernelPartCase{
			name: "SHL07_CylinderCupShell", category: "shell", wantSolids: 1,
			wantVolume: math.Pi*20*20*30 - math.Pi*17*17*27,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := addCircleSketch(d, "Cyl", cad.PlaneXY(), 0, 0, 20)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 30})
				selectShellFaces(t, d, &cad.Feature{Kind: cad.FeatShell, Thickness: 3},
					func(fg cad.FaceGroup) bool { return fg.Planar && fg.Normal.Z > 0.999 })
				return d
			},
		},
	)

	// --- 5. Pipe (7 cases) ---
	cases = append(cases,
		kernelPartCase{
			name: "PIP01_StraightSolidPipe", category: "pipe", wantSolids: 1,
			wantVolume: math.Pi * 16 * 50,
			wantCenter: &cad.Vec3{X: 25, Y: 0, Z: 0},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				path := addPathSketch(d, "L", cad.PlaneXY(), &cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(50, 0)}})
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: 4, Merge: true}}
				return d
			},
		},
		kernelPartCase{
			name: "PIP02_TiltedHollowTube", category: "pipe", wantSolids: 1,
			wantVolume: math.Pi * (36 - 20.25) * 50,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				tilted := cad.AxisAlignedPlane(cad.V3(3, -5, 7), cad.V3(1, 2, -2))
				path := addPathSketch(d, "TL", tilted, &cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-10, 4), cad.V2(20, 44)}})
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: 6, Thickness: 1.5, Merge: true}}
				return d
			},
		},
		kernelPartCase{
			name: "PIP03_TangentElbowPipe", category: "pipe", wantSolids: 1,
			wantVolume: math.Pi * 16 * (20 + 0.5*math.Pi*15 + 25),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				path := addPathSketch(d, "Elbow", cad.PlaneXY(),
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(20, 0)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(20, 15), cad.V2(20, 0), cad.V2(35, 15)}},
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(35, 15), cad.V2(35, 40)}},
				)
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: 4, Merge: true}}
				return d
			},
		},
		kernelPartCase{
			name: "PIP04_ClosedTorusPipe", category: "pipe", wantSolids: 1,
			wantVolume: 2 * math.Pi * math.Pi * 20 * 25,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 0},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				path := addCircleSketch(d, "Torus", cad.PlaneXY(), 0, 0, 20)
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: 5, Merge: true}}
				return d
			},
		},
		kernelPartCase{
			name: "PIP05_TangentSBendPipe", category: "pipe", wantSolids: 1,
			wantVolume: math.Pi * 9 * (0.5 * math.Pi * (12 + 16)),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				path := addPathSketch(d, "SBend", cad.PlaneXY(),
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(0, 12), cad.V2(0, 0), cad.V2(12, 12)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(28, 12), cad.V2(12, 12), cad.V2(28, 28)}, CW: true},
				)
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: 3, Merge: true}}
				return d
			},
		},
		kernelPartCase{
			name: "PIP06_ClosedStadiumHollowTube", category: "pipe", wantSolids: 1,
			wantVolume: math.Pi * (16 - 2.8*2.8) * (60 + 2*math.Pi*12),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				path := addPathSketch(d, "Stadium", cad.PlaneXY(),
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(30, 0)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(30, 12), cad.V2(30, 0), cad.V2(30, 24)}},
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(30, 24), cad.V2(0, 24)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(0, 12), cad.V2(0, 24), cad.V2(0, 0)}},
				)
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: 4, Thickness: 1.2, Merge: true}}
				return d
			},
		},
		kernelPartCase{
			name: "PIP07_PipeThroughCutBlock", category: "pipe", wantSolids: 1,
			wantVolume: 40*30*20 - math.Pi*25*40,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 10},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				base := addRectSketch(d, "Block", cad.PlaneXY(), -20, -15, 20, 15)
				path := addPathSketch(d, "Bore", planeZ(10), &cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-25, 0), cad.V2(25, 0)}})
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 20},
					{ID: d.NewID("f"), Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "cut", Radius: 5},
				}
				return d
			},
		},
	)

	// --- 6. Ruled Loft (6 cases) ---
	v1, _ := circularFrustumMetrics(20, 10, 24)
	v2a, _ := circularFrustumMetrics(15, 8, 24)
	v2b, _ := circularFrustumMetrics(8, 15, 24)
	vCut, _ := circularFrustumMetrics(15, 5, 24)
	cases = append(cases,
		kernelPartCase{
			name: "LFT01_CoaxialCircularFrustum", category: "ruled_loft", wantSolids: 1, wantVolume: v1,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s0 := addCircleSketch(d, "P0", planeZ(0), 0, 0, 20)
				s1 := addCircleSketch(d, "P1", planeZ(24), 0, 0, 10)
				addRuledLoftFeature(t, d, "Frustum", "boss", true, s0.ID, s1.ID)
				return d
			},
		},
		kernelPartCase{
			name: "LFT02_TwoSegmentHourglassFrustum", category: "ruled_loft", wantSolids: 1, wantVolume: v2a + v2b,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 24},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s0 := addCircleSketch(d, "Bot", planeZ(0), 0, 0, 15)
				s1 := addCircleSketch(d, "Waist", planeZ(24), 0, 0, 8)
				s2 := addCircleSketch(d, "Top", planeZ(48), 0, 0, 15)
				addRuledLoftFeature(t, d, "Hourglass", "boss", true, s0.ID, s1.ID, s2.ID)
				return d
			},
		},
		kernelPartCase{
			name: "LFT03_MultiSegmentRectFrustum", category: "ruled_loft", wantSolids: 1,
			wantVolume: rectFrustumVolume(50, 40, 32, 30, 12) + rectFrustumVolume(32, 30, 18, 10, 24),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s0 := addRectSketch(d, "R0", planeZ(0), -25, -20, 25, 20)
				s1 := addRectSketch(d, "R1", planeZ(12), -16, -15, 16, 15)
				s2 := addRectSketch(d, "R2", planeZ(36), -9, -5, 9, 5)
				addRuledLoftFeature(t, d, "MultiRect", "boss", true, s0.ID, s1.ID, s2.ID)
				return d
			},
		},
		kernelPartCase{
			name: "LFT04_EccentricRightRectFrustum", category: "ruled_loft", wantSolids: 1,
			wantVolume: rectFrustumVolume(30, 20, 21, 15, 12),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s0 := addRectSketch(d, "Base", planeZ(0), 0, 0, 30, 20)
				s1 := addRectSketch(d, "Top", planeZ(12), 0, 0, 21, 15)
				addRuledLoftFeature(t, d, "Eccentric", "boss", true, s0.ID, s1.ID)
				return d
			},
		},
		kernelPartCase{
			name: "LFT05_ConicalThroughCut", category: "ruled_loft", wantSolids: 1,
			wantVolume: 50*50*24 - vCut,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sb := addRectSketch(d, "Block", planeZ(0), -25, -25, 25, 25)
				sc0 := addCircleSketch(d, "CutBot", planeZ(-6), 0, 0, 17.5)
				sc1 := addCircleSketch(d, "CutTop", planeZ(30), 0, 0, 2.5)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sb.ID, Op: "boss", Depth: 24})
				addRuledLoftFeature(t, d, "ConicalBore", "cut", false, sc0.ID, sc1.ID)
				return d
			},
		},
		kernelPartCase{
			name: "LFT06_PlaneXZCircularFrustum", category: "ruled_loft", wantSolids: 1,
			wantVolume: v1,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				pl0 := cad.PlaneXZ()
				pl1 := cad.PlaneXZ()
				pl1.Origin.Y = -24 // normal of PlaneXZ is (0,-1,0)
				s0 := addCircleSketch(d, "Base", pl0, 0, 0, 20)
				s1 := addCircleSketch(d, "Top", pl1, 0, 0, 10)
				addRuledLoftFeature(t, d, "XZFrustum", "boss", true, s0.ID, s1.ID)
				return d
			},
		},
	)

	// --- 7. Spline Extrude & Revolve (8 cases) ---
	cases = append(cases,
		kernelPartCase{
			name: "SPL01_CamDiscDefaultExtrude", category: "spline", wantSolids: 1,
			wantVolume: 31615.6383355402,
			wantCenter: &cad.Vec3{X: 4.47443454824895, Y: 2.27451746320034, Z: 6},
			build:      func(t *testing.T) *cad.Document { return splinePart(t, "cam_disc", "default") },
		},
		kernelPartCase{
			name: "SPL02_CamDiscConfig21Extrude", category: "spline", wantSolids: 1,
			wantVolume: 44581.8869481383,
			wantCenter: &cad.Vec3{X: 4.36197663710914, Y: 2.38334113917007, Z: 9},
			build:      func(t *testing.T) *cad.Document { return splinePart(t, "cam_disc", "cfg21") },
		},
		kernelPartCase{
			name: "SPL03_HandleProfileDefaultExtrude", category: "spline", wantSolids: 1,
			wantVolume: 27861.1622665096,
			wantCenter: &cad.Vec3{X: 57.0961851597683, Y: 0.786655770566437, Z: 5},
			build:      func(t *testing.T) *cad.Document { return splinePart(t, "handle_profile", "default") },
		},
		kernelPartCase{
			name: "SPL04_HandleProfileConfig31Extrude", category: "spline", wantSolids: 1,
			wantVolume: 39489.4105198487,
			wantCenter: &cad.Vec3{X: 58.8226133769747, Y: 0.774829845502242, Z: 7},
			build:      func(t *testing.T) *cad.Document { return splinePart(t, "handle_profile", "cfg31") },
		},
		kernelPartCase{
			name: "SPL05_SyntheticClosedSplineWithBore", category: "spline", wantSolids: 1,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 5},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := &cad.Sketch{
					ID:    d.NewID("sk"),
					Plane: cad.PlaneXY(),
					Entities: []*cad.Entity{
						{
							ID:     d.NewID("e"),
							Kind:   cad.EntitySpline,
							Closed: true,
							Pts:    []cad.Vec2{cad.V2(18, 0), cad.V2(0, 12), cad.V2(-18, 0), cad.V2(0, -12)},
						},
						{
							ID:     d.NewID("e"),
							Kind:   cad.EntityCircle,
							Pts:    []cad.Vec2{cad.V2(0, 0)},
							Radius: 4,
						},
					},
				}
				d.Sketches = append(d.Sketches, sk)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 10})
				return d
			},
		},
		kernelPartCase{
			name: "SPL06_SplinePartialRevolve120", category: "spline", wantSolids: 1,
			wantVolume: 275252.161498958 * (120.0 * math.Pi / 180.0),
			wantCenter: &cad.Vec3{X: 44.4854503498054, Y: 2.48934637962276, Z: -77.0510602034456},
			build: func(t *testing.T) *cad.Document {
				d := splinePart(t, "cam_disc", "")
				d.Design = nil
				for _, e := range d.Sketches[0].Entities {
					for i := range e.Pts {
						e.Pts[i].X += 100
					}
				}
				d.Features[0].Kind = cad.FeatRevolve
				d.Features[0].Axis = "y"
				d.Features[0].Angle = 120
				return d
			},
		},
		kernelPartCase{
			name: "SPL07_SplineFullRevolve360", category: "spline", wantSolids: 1,
			wantVolume: 275252.161498958 * 2 * math.Pi,
			wantCenter: &cad.Vec3{X: 0, Y: 2.48934637962276, Z: 0},
			build: func(t *testing.T) *cad.Document {
				d := splinePart(t, "cam_disc", "")
				d.Design = nil
				for _, e := range d.Sketches[0].Entities {
					for i := range e.Pts {
						e.Pts[i].X += 100
					}
				}
				d.Features[0].Kind = cad.FeatRevolve
				d.Features[0].Axis = "y"
				d.Features[0].Angle = 360
				return d
			},
		},
		kernelPartCase{
			name: "SPL08_SplineThroughCutPattern", category: "spline", wantSolids: 1,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := addRectSketch(d, "Plate", cad.PlaneXY(), -50, -30, 50, 30)
				base := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 8}
				s := &cad.Sketch{
					ID:    d.NewID("sk"),
					Plane: planeZ(8),
					Entities: []*cad.Entity{
						{ID: d.NewID("e"), Kind: cad.EntitySpline, Closed: true, Pts: []cad.Vec2{cad.V2(-30, 7), cad.V2(-21, 0), cad.V2(-30, -7), cad.V2(-39, 0)}},
					},
				}
				d.Sketches = append(d.Sketches, s)
				cut := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s.ID, Op: "cut", EndCondition: "through", Through: true, Reverse: true}
				pat := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatPattern, SourceFeature: cut.ID, Count: 3, Spacing: cad.V3(30, 0, 0)}
				d.Features = []*cad.Feature{base, cut, pat}
				return d
			},
		},
	)

	// --- 8. Sheet Metal (7 cases) ---
	sheetSpec1 := cad.SheetSpec{Width: 50, Thickness: 2, InsideRadius: 2, KFactor: 0.4, Lengths: []float64{100}}
	sheetSpec2 := cad.SheetSpec{Width: 40, Thickness: 2, InsideRadius: 3, KFactor: 0.4, Lengths: []float64{50, 40}, Angles: []float64{90}}
	sheetSpec3 := cad.SheetSpec{Width: 35, Thickness: 1.5, InsideRadius: 2.5, KFactor: 0.35, Lengths: []float64{30, 60, 30}, Angles: []float64{90, 90}}
	sheetSpec4 := cad.SheetSpec{Width: 45, Thickness: 2, InsideRadius: 2, KFactor: 0.4, Lengths: []float64{40, 30, 40}, Angles: []float64{90, -90}}
	sheetSpec5 := cad.SheetSpec{Width: 30, Thickness: 1.8, InsideRadius: 3, KFactor: 0.42, Lengths: []float64{35, 35, 35}, Angles: []float64{45, -120}}
	sheetSpec6 := cad.SheetSpec{
		Width: 40, Thickness: 2, InsideRadius: 2.5, KFactor: 0.4, Lengths: []float64{40, 30, 40, 25}, Angles: []float64{90, 90, -90},
		BendRules: []cad.BendRule{{Mode: "k", Value: 0.38}, {Mode: "allowance", Value: 5.2}, {Mode: "deduction", Value: 3.1}},
	}
	sheetSpec7 := cad.SheetSpec{
		Width: 50, Thickness: 2, InsideRadius: 3, KFactor: 0.4, Lengths: []float64{60, 50}, Angles: []float64{90},
		Holes: []cad.SheetHole{
			{Segment: 1, Offset: 20, Across: 25, Diameter: 8},
			{Segment: 1, Offset: 40, Across: 15, Diameter: 6},
			{Segment: 2, Offset: 25, Across: 25, Diameter: 10},
		},
	}

	makeSheetCase := func(name string, spec cad.SheetSpec) kernelPartCase {
		return kernelPartCase{
			name: name, category: "sheet_metal", wantSolids: 1, wantVolume: sheetAnalyticVolume(spec),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				cp := spec.Copy()
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Name: "Sheet", Kind: cad.FeatSheet, Op: "boss", Sheet: cp}}
				return d
			},
		}
	}
	cases = append(cases,
		makeSheetCase("SHM01_FlatPanel", sheetSpec1),
		makeSheetCase("SHM02_LBracket90", sheetSpec2),
		makeSheetCase("SHM03_UChannelTwo90", sheetSpec3),
		makeSheetCase("SHM04_ZBracketOpposite", sheetSpec4),
		makeSheetCase("SHM05_AcuteObtuseBends", sheetSpec5),
		makeSheetCase("SHM06_BendRuleOverrides", sheetSpec6),
		makeSheetCase("SHM07_LBracketWithHoles", sheetSpec7),
	)

	// --- 9. Analytic Extrude / Revolve / Slots / Patterns / Thicken (6 cases) ---
	cases = append(cases,
		kernelPartCase{
			name: "EXT01_MidplaneAndTwoDirBoss", category: "analytic", wantSolids: 1,
			wantVolume: 60*40*20 + 20*20*(6+4),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sb := addRectSketch(d, "Base", cad.PlaneXY(), -30, -20, 30, 20)
				st := addRectSketch(d, "Boss", cad.PlaneXY(), -10, -10, 10, 10)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sb.ID, Op: "boss", Depth: 20, Midplane: true, EndCondition: "midplane"},
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: st.ID, Op: "boss", Depth: 16, Depth2: 14, Both: true, EndCondition: "twoDir", Merge: true},
				}
				return d
			},
		},
		kernelPartCase{
			name: "EXT02_RotatedEllipseExtrude", category: "analytic", wantSolids: 1,
			wantVolume: math.Pi * 18 * 10 * 25,
			wantCenter: &cad.Vec3{X: 5, Y: -3, Z: 12.5},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := &cad.Sketch{ID: d.NewID("sk"), Plane: cad.PlaneXY(), Entities: []*cad.Entity{
					{ID: d.NewID("e"), Kind: cad.EntityEllipse, Pts: []cad.Vec2{cad.V2(5, -3)}, Rx: 18, Ry: 10, Rotation: math.Pi / 6},
				}}
				d.Sketches = append(d.Sketches, sk)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 25})
				return d
			},
		},
		kernelPartCase{
			name: "EXT03_StraightSlotExtrude", category: "analytic", wantSolids: 1,
			wantVolume: (30*12 + math.Pi*36) * 10,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 5},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				ents, cons := cad.BuildStraightSlot(d.NewID, cad.V2(-15, 0), cad.V2(15, 0), 12, false)
				sk := &cad.Sketch{ID: d.NewID("sk"), Plane: cad.PlaneXY(), Entities: ents, Constraints: cons}
				d.Sketches = append(d.Sketches, sk)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 10})
				return d
			},
		},
		kernelPartCase{
			name: "EXT04_HexagonWithCenterHole", category: "analytic", wantSolids: 1,
			wantVolume: (2*math.Sqrt(3)*20*20 - math.Pi*36) * 14,
			wantCenter: &cad.Vec3{X: 0, Y: 0, Z: 7},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := addPolygonSketch(d, "Hex", cad.PlaneXY(), 0, 0, 20, 6)
				sk.Entities = append(sk.Entities, &cad.Entity{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: 6})
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 14})
				return d
			},
		},
		kernelPartCase{
			name: "REV01_ConstructionAxisPartialRevolve", category: "analytic", wantSolids: 1,
			wantVolume: 0.5 * (210 * math.Pi / 180) * 20 * (18*18 - 10*10),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				origin := cad.V2(5, 3)
				alpha := 30.0 * math.Pi / 180.0
				u := cad.V2(math.Cos(alpha), math.Sin(alpha))
				v := u.Perp()
				toSk := func(s, r float64) cad.Vec2 { return origin.Add(u.Scale(s)).Add(v.Scale(r)) }
				axisEnt := &cad.Entity{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{origin, origin.Add(u.Scale(30))}, Construction: true}
				p0, p1, p2, p3 := toSk(0, 10), toSk(20, 10), toSk(20, 18), toSk(0, 18)
				sk := &cad.Sketch{ID: d.NewID("sk"), Plane: cad.PlaneXY(), Entities: []*cad.Entity{
					axisEnt,
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p0, p1}},
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p1, p2}},
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p2, p3}},
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p3, p0}},
				}}
				d.Sketches = append(d.Sketches, sk)
				d.Features = append(d.Features, &cad.Feature{
					ID: d.NewID("f"), Kind: cad.FeatRevolve, SketchID: sk.ID, Op: "boss", Angle: 210, AxisEntityID: axisEnt.ID,
				})
				return d
			},
		},
		kernelPartCase{
			name: "PAT01_CircularCountersinkFlange", category: "analytic", wantSolids: 1,
			wantVolume: math.Pi*45*45*12 - 4*((math.Pi*3/3)*(36+18+9)+math.Pi*9*9),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				skDisk := addCircleSketch(d, "Disk", cad.PlaneXY(), 0, 0, 45)
				skHole := &cad.Sketch{ID: d.NewID("sk"), Plane: planeZ(12), Entities: []*cad.Entity{
					{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(28, 0)}},
				}}
				d.Sketches = append(d.Sketches, skHole)
				hf := &cad.Feature{
					ID: d.NewID("f"), Kind: cad.FeatHole, SketchID: skHole.ID, Op: "cut",
					Through: true, EndCondition: "through", HoleDiameter: 6, Countersink: 12, CountersinkAngle: 90,
				}
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: skDisk.ID, Op: "boss", Depth: 12},
					hf,
					{ID: d.NewID("f"), Kind: cad.FeatCircular, SourceFeature: hf.ID, Count: 4, Angle: 360, Axis: "z"},
				}
				return d
			},
		},
	)

	// --- 10. Additional Thicken & Complex Hybrid Cases (7 more cases -> 60 part cases + 6 assembly cases = 66 total) ---
	cases = append(cases,
		kernelPartCase{
			name: "THK01_ConcentricCylinderThicken", category: "thicken", wantSolids: 1,
			wantVolume: math.Pi * (24*24 - 20*20) * 30,
			wantCenter: &cad.Vec3{X: 5, Y: -3, Z: 15},
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := addCircleSketch(d, "Ring", planeZ(0), 5, -3, 20)
				d.Features = []*cad.Feature{
					{ID: "cyl", Kind: cad.FeatSurfaceExtrude, SketchID: sk.ID, Op: "surface", Depth: 30},
					{ID: "th", Kind: cad.FeatThicken, SourceFeature: "cyl", Op: "boss", Thickness: 4},
				}
				return d
			},
		},
		kernelPartCase{
			name: "THK02_LProfileMidplaneThicken", category: "thicken", wantSolids: 1,
			wantVolume: (140 + 20*math.Pi) * 20,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sk := addLTangentArcSketch(d, "LProfile", planeZ(0))
				d.Features = []*cad.Feature{
					{ID: "sf", Kind: cad.FeatSurfaceExtrude, SketchID: sk.ID, Op: "surface", Depth: 20},
					{ID: "th", Kind: cad.FeatThicken, SourceFeature: "sf", Op: "boss", Thickness: 4, Midplane: true},
				}
				return d
			},
		},
		kernelPartCase{
			name: "THK03_TrimmedFrustumHalfShell", category: "thicken", wantSolids: 1,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				s0 := addCircleSketch(d, "S0", planeZ(0), 10, -5, 30)
				s1 := addCircleSketch(d, "S1", planeZ(20), 10, -5, 15)
				s2 := addCircleSketch(d, "S2", planeZ(40), 10, -5, 30)
				d.Features = []*cad.Feature{
					{ID: "loft", Kind: cad.FeatSurfaceLoft, ProfileSketchIDs: []string{s0.ID, s1.ID, s2.ID}, Op: "surface"},
					{ID: "tr", Kind: cad.FeatSurfaceTrim, SourceFeature: "loft", Op: "surface", TrimPlane: "Right", TrimOffset: 10},
					{ID: "th", Kind: cad.FeatThicken, SourceFeature: "tr", Op: "boss", Thickness: 5, Midplane: true},
				}
				return d
			},
		},
		kernelPartCase{
			name: "HYB01_ArcSlotExtrude", category: "analytic", wantSolids: 1,
			wantVolume: (25*8*(math.Pi/2) + math.Pi*16) * 10,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				ents, cons := cad.BuildArcSlot(d.NewID, cad.V2(0, 0), cad.V2(25, 0), cad.V2(0, 25), 8, false, false)
				sk := &cad.Sketch{ID: d.NewID("sk"), Plane: cad.PlaneXY(), Entities: ents, Constraints: cons}
				d.Sketches = append(d.Sketches, sk)
				d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 10})
				return d
			},
		},
		kernelPartCase{
			name: "HYB02_LinearPatternCounterbore", category: "analytic", wantSolids: 1,
			wantVolume: 120*80*12 - 6*(math.Pi*9*8+math.Pi*30.25*4),
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				sp := addRectSketch(d, "Plate", cad.PlaneXY(), -60, -40, 60, 40)
				sh := &cad.Sketch{ID: d.NewID("sk"), Plane: planeZ(12), Entities: []*cad.Entity{
					{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(-30, -15)}},
				}}
				d.Sketches = append(d.Sketches, sh)
				hf := &cad.Feature{
					ID: d.NewID("f"), Kind: cad.FeatHole, SketchID: sh.ID, Op: "cut",
					Through: true, EndCondition: "through", HoleDiameter: 6, Counterbore: 11, CounterboreDepth: 4,
				}
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sp.ID, Op: "boss", Depth: 12},
					hf,
					{ID: d.NewID("f"), Kind: cad.FeatPattern, SourceFeature: hf.ID, Count: 3, Count2: 2, Spacing: cad.V3(30, 0, 0), Spacing2: cad.V3(0, 30, 0)},
				}
				return d
			},
		},
		kernelPartCase{
			name: "HYB03_ExtrudeTrimmedEllipse", category: "analytic", wantSolids: 1,
			wantVolume: math.Pi * 18 * 10 * 25 / 2,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				el := &cad.Sketch{ID: "el", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "e", Kind: cad.EntityEllipse, Pts: []cad.Vec2{{}}, Rx: 18, Ry: 10}}}
				d.Sketches = append(d.Sketches, el)
				half := addRectSketch(d, "half", cad.PlaneXY(), -19, -11, 19, 0)
				d.Features = []*cad.Feature{
					{ID: "base", Kind: cad.FeatExtrude, SketchID: el.ID, Op: "boss", Depth: 25},
					{ID: "trim", Kind: cad.FeatExtrude, SketchID: half.ID, Op: "cut", Depth: 26},
				}
				return d
			},
		},
		kernelPartCase{
			name: "HYB04_FilletAndShellSequence", category: "fillets", wantSolids: 1,
			build: func(t *testing.T) *cad.Document {
				d := cad.NewDocument()
				detailBlock(d, cad.PlaneXY())
				selectEdgesForDetail(t, d, &cad.Feature{Name: "F4", Kind: cad.FeatFillet, Radius: 4}, 4,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
				selectShellFaces(t, d, &cad.Feature{Kind: cad.FeatShell, Thickness: 2},
					func(fg cad.FaceGroup) bool { return fg.Planar && fg.Normal.Z > 0.999 })
				return d
			},
		},
	)

	return cases
}

func buildKernelAssemblyCases() []kernelAssemblyCase {
	mkBox := func(title string, w, h, depth float64) *cad.Document {
		p := cad.NewDocument()
		p.Title = title
		sk := addRectSketch(p, "Base", planeZ(0), 0, 0, w, h)
		p.Features = []*cad.Feature{{ID: p.NewID("f"), Name: "Box", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: depth}}
		return p
	}
	mkCylinder := func(title string, r, depth float64) *cad.Document {
		p := cad.NewDocument()
		p.Title = title
		sk := addCircleSketch(p, "Cyl", planeZ(0), 0, 0, r)
		p.Features = []*cad.Feature{{ID: p.NewID("f"), Name: "Cyl", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: depth}}
		return p
	}

	return []kernelAssemblyCase{
		{
			name:       "ASM01_LinearBlockArray",
			wantSolids: 4,
			wantVolume: 4 * 20 * 10 * 5,
			wantMass:   4 * 1000 * 7850e-9,
			wantCenter: &cad.Vec3{X: 55, Y: 5, Z: 2.5},
			build: func(t *testing.T) *cad.AssemblyDoc {
				part := mkBox("Block", 20, 10, 5)
				a := cad.NewAssemblyDoc("LinearBlocks")
				for i := 0; i < 4; i++ {
					a.Components = append(a.Components, &cad.AssemblyComponent{
						ID:           fmt.Sprintf("c%d", i+1),
						Name:         "Block",
						PartName:     "Block",
						InstanceNum:  i + 1,
						EmbeddedPart: part,
						Fixed:        true,
						Pose:         cad.Pose{Pos: cad.V3(float64(i)*30, 0, 0), Rot: cad.IdentityQuat()},
					})
				}
				return a
			},
		},
		{
			name:       "ASM02_RigidGuideStation",
			wantSolids: 6,
			wantVolume: 115200 + 16320*math.Pi,
			// 2 stations: plates + pins (115200 + 9600*pi mm^3) @ 7850 kg/m^3 + bushings (6720*pi mm^3) @ 8500 kg/m^3
			wantMass: (115200+9600*math.Pi)*7850e-9 + (6720*math.Pi)*8500e-9,
			build: func(t *testing.T) *cad.AssemblyDoc {
				raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "r5", "rigid-guide.osa"))
				if err != nil {
					t.Fatalf("read rigid-guide.osa: %v", err)
				}
				doc, err := cad.UnmarshalAssembly(raw)
				if err != nil {
					t.Fatal(err)
				}
				return doc
			},
		},
		{
			name:       "ASM03_RotatedPatternStates",
			wantSolids: 3,
			wantVolume: 3 * (6000 - 180*math.Pi),
			wantMass:   3 * (6000 - 180*math.Pi) * 7850e-9,
			build: func(t *testing.T) *cad.AssemblyDoc {
				part := cad.NewDocument()
				sk := addRectSketch(part, "Base", planeZ(0), 0, 0, 30, 10)
				sk.Entities = append(sk.Entities, &cad.Entity{ID: part.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(15, 5)}, Radius: 3})
				part.Features = []*cad.Feature{{ID: part.NewID("f"), Name: "Block", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 20}}
				qZ90 := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi/2)
				qX90 := cad.QuatFromAxisAngle(cad.V3(1, 0, 0), math.Pi/2)
				doc := cad.NewAssemblyDoc("RotatedPatternStates")
				doc.Components = []*cad.AssemblyComponent{
					{ID: "c1", Name: "Block<1>", PartName: "Block", InstanceNum: 1, EmbeddedPart: part, Pose: cad.Pose{Rot: qZ90}, Fixed: true},
					{ID: "c2", Name: "Hidden<2>", PartName: "Block", InstanceNum: 2, EmbeddedPart: part, Pose: cad.Pose{Pos: cad.V3(40, 0, 0), Rot: qX90}, Fixed: true, Hidden: true},
					{ID: "c3", Name: "Suppressed<3>", PartName: "Block", InstanceNum: 3, EmbeddedPart: part, Pose: cad.Pose{Pos: cad.V3(200, 0, 0), Rot: cad.IdentityQuat()}, Fixed: true, Suppressed: true},
				}
				doc.Patterns = []*cad.ComponentPattern{{ID: "pat1", Name: "Circ90", Kind: "circular", SourceIDs: []string{"c1"}, AxisDir: cad.V3(0, 0, 1), AngleDeg: 90, Count1: 2}}
				return doc
			},
		},
		{
			name:       "ASM04_NonAxialNestedSubassemblies",
			wantSolids: 3,
			wantVolume: 2*1920 + 840,
			wantMass:   (2*1920 + 840) * 7850e-9,
			build: func(t *testing.T) *cad.AssemblyDoc {
				pose := func(x, y, z, ax, ay, az, rad float64) cad.Pose {
					return cad.Pose{Pos: cad.V3(x, y, z), Rot: cad.QuatFromAxisAngle(cad.V3(ax, ay, az), rad)}
				}
				base, link := mkBox("斜向基座", 20, 12, 8), mkBox("偏置连杆", 10, 6, 14)
				sub2 := cad.NewAssemblyDoc("二级腕")
				sub2.Components = []*cad.AssemblyComponent{
					{ID: "c1", Name: "偏置连杆<1>", PartName: "偏置连杆", InstanceNum: 1, EmbeddedPart: link, Fixed: true, Pose: pose(4, -6, 9, 1, -3, -2, 1.4)},
					{ID: "c2", Name: "斜向基座<2>", PartName: "斜向基座", InstanceNum: 2, EmbeddedPart: base, Fixed: true, Pose: pose(-10, 5, 2, 2, 2, -3, 0.55)},
				}
				sub1 := cad.NewAssemblyDoc("一级臂")
				sub1.Components = []*cad.AssemblyComponent{
					{ID: "c1", Name: "斜向基座<1>", PartName: "斜向基座", InstanceNum: 1, EmbeddedPart: base, Fixed: true, Pose: pose(5, 7, -3, -2, 1, 3, 1.1)},
					{ID: "c2", Name: "二级腕<1>", PartName: "二级腕", InstanceNum: 1, EmbeddedAssembly: sub2, Fixed: true, Pose: pose(-8, 12, 6, 3, -1, 2, -0.85)},
				}
				doc := cad.NewAssemblyDoc("斜向多级装配")
				doc.Components = []*cad.AssemblyComponent{
					{ID: "c1", Name: "一级臂<1>", PartName: "一级臂", InstanceNum: 1, EmbeddedAssembly: sub1, Fixed: true, Pose: pose(15, -20, 10, 1, 2, -1, 0.73)},
				}
				return doc
			},
		},
		{
			name:       "ASM05_MultiMaterialMassAndCentroid",
			wantSolids: 3,
			wantVolume: 20*10*10 + math.Pi*100*20 + 15*15*10,
			wantMass:   (2000*7850 + math.Pi*2000*2700 + 2250*8500) * 1e-9,
			wantCenter: func() *cad.Vec3 {
				m1 := 2000.0 * 7850e-9
				c1 := cad.V3(10, 5, 5) // box [0,20]x[0,10]x[0,10]
				m2 := math.Pi * 2000.0 * 2700e-9
				c2 := cad.V3(40, 0, 10) // cyl centered (40,0,0) depth 20
				m3 := 2250.0 * 8500e-9
				c3 := cad.V3(7.5, 47.5, 5) // box [0,15]x[0,15]x[0,10] shifted (0,40,0)
				tot := m1 + m2 + m3
				com := c1.Scale(m1).Add(c2.Scale(m2)).Add(c3.Scale(m3)).Scale(1 / tot)
				return &com
			}(),
			build: func(t *testing.T) *cad.AssemblyDoc {
				steelBox := mkBox("SteelPlate", 20, 10, 10)
				alCyl := mkCylinder("AlPin", 10, 20)
				brassBlock := mkBox("BrassPad", 15, 15, 10)
				a := cad.NewAssemblyDoc("MultiMat")
				a.Components = []*cad.AssemblyComponent{
					{ID: "c1", Name: "Steel<1>", PartName: "SteelPlate", InstanceNum: 1, EmbeddedPart: steelBox, Material: "Steel", Density: 7850, Fixed: true, Pose: cad.IdentityPose()},
					{ID: "c2", Name: "Al<1>", PartName: "AlPin", InstanceNum: 1, EmbeddedPart: alCyl, Material: "Al6061", Density: 2700, Fixed: true, Pose: cad.Pose{Pos: cad.V3(40, 0, 0), Rot: cad.IdentityQuat()}},
					{ID: "c3", Name: "Brass<1>", PartName: "BrassPad", InstanceNum: 1, EmbeddedPart: brassBlock, Material: "Brass", Density: 8500, Fixed: true, Pose: cad.Pose{Pos: cad.V3(0, 40, 0), Rot: cad.IdentityQuat()}},
				}
				return a
			},
		},
		{
			name:       "ASM06_MultibodyAndFilletParts",
			wantSolids: 3,
			wantVolume: 12000 + (60*40-9*(1-math.Pi/4))*18,
			wantMass:   (12000 + (60*40-9*(1-math.Pi/4))*18) * 7850e-9,
			build: func(t *testing.T) *cad.AssemblyDoc {
				mb := cad.NewDocument()
				mb.Title = "DualPlate"
				s1 := addRectSketch(mb, "A", planeZ(0), -15, -10, 15, 10)
				s2 := addRectSketch(mb, "B", planeZ(10), -15, -10, 15, 10)
				mb.Features = []*cad.Feature{
					{ID: mb.NewID("f"), Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
					{ID: mb.NewID("f"), Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 10, Merge: false},
				}

				filPart := cad.NewDocument()
				filPart.Title = "FilletedBlock"
				detailBlock(filPart, cad.PlaneXY())
				selectEdgesForDetail(t, filPart, &cad.Feature{Name: "F1", Kind: cad.FeatFillet, Radius: 3}, 1,
					func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })

				a := cad.NewAssemblyDoc("HybridAsm")
				a.Components = []*cad.AssemblyComponent{
					{ID: "c1", Name: "Dual<1>", PartName: "DualPlate", InstanceNum: 1, EmbeddedPart: mb, Fixed: true, Pose: cad.IdentityPose()},
					{ID: "c2", Name: "Fil<1>", PartName: "FilletedBlock", InstanceNum: 1, EmbeddedPart: filPart, Fixed: true, Pose: cad.Pose{Pos: cad.V3(100, 0, 0), Rot: cad.IdentityQuat()}},
				}
				return a
			},
		},
	}
}

func TestKernelCaseBenchmarkSuite(t *testing.T) {
	requireOCCT(t)

	partCases := buildKernelPartCases()
	assemblyCases := buildKernelAssemblyCases()
	totalCases := len(partCases) + len(assemblyCases)
	if totalCases < 50 {
		t.Fatalf("expected >= 50 distinct kernel cases, got %d", totalCases)
	}
	t.Logf("Running Kernel Case 基准集: %d part cases + %d assembly cases = %d total cases", len(partCases), len(assemblyCases), totalCases)

	const volumeRelTol = 1e-8
	const defaultDensity = 7850.0

	for _, tc := range partCases {
		tc := tc
		t.Run("Part/"+tc.name, func(t *testing.T) {
			d := tc.build(t)
			b := d.Rebuild()
			if b.Error != "" || len(b.Warnings) > 0 {
				t.Fatalf("Go Rebuild failed: err=%q warnings=%v", b.Error, b.Warnings)
			}
			plan, err := d.ExactHistory(b)
			if err != nil {
				t.Fatalf("ExactHistory failed: %v", err)
			}

			inspectRep, err := Evaluate(plan, "", nil)
			if err != nil {
				t.Fatalf("Evaluate(inspect) failed: %v", err)
			}
			if inspectRep.Model.Solids != tc.wantSolids {
				t.Fatalf("Solids: got %d want %d", inspectRep.Model.Solids, tc.wantSolids)
			}
			if tc.wantVolume > 0 {
				assertRelErrorUnder(t, "inspect.Volume", inspectRep.Model.Volume, tc.wantVolume, volumeRelTol)
			}
			if inspectRep.MassProperties == nil {
				t.Fatalf("expected MassProperties on solid model")
			}
			assertRelErrorUnder(t, "inspect.Mass", inspectRep.MassProperties.Mass, inspectRep.Model.Volume*defaultDensity*1e-9, 1e-9)
			if tc.wantCenter != nil {
				assertCentroidNear(t, "inspect", inspectRep.MassProperties.CenterOfMass, *tc.wantCenter, 1e-6)
			}

			for _, format := range []string{"step", "iges"} {
				t.Run(format, func(t *testing.T) {
					var buf bytes.Buffer
					rep, err := Evaluate(plan, format, &buf)
					if err != nil || buf.Len() == 0 || rep.Readback == nil {
						t.Fatalf("Evaluate(%s) failed: err=%v len=%d readback=%v", format, err, buf.Len(), rep.Readback)
					}
					if rep.Readback.Solids != rep.Model.Solids || rep.Readback.Shells != rep.Model.Shells {
						t.Fatalf("%s topology mismatch: model=%+v readback=%+v", format, rep.Model, *rep.Readback)
					}
					assertRelErrorUnder(t, format+".roundtrip.Volume", rep.Readback.Volume, rep.Model.Volume, volumeRelTol)
					if rep.MassProperties == nil {
						t.Fatalf("%s missing MassProperties", format)
					}
					assertRelErrorUnder(t, format+".Mass", rep.MassProperties.Mass, rep.Model.Volume*defaultDensity*1e-9, 1e-9)

					// Re-import exported file and verify mass & centroid consistency across B-Rep round-trip.
					path := filepath.Join(t.TempDir(), tc.name+"."+format)
					if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
						t.Fatalf("write %s: %v", format, err)
					}
					imp, err := Import(path, format)
					if err != nil {
						t.Fatalf("Import(%s): %v", format, err)
					}
					reDoc := cad.NewDocument()
					reDoc.Imported = imp
					reBuild := reDoc.Rebuild()
					if reBuild.Error != "" {
						t.Fatalf("Reimport Rebuild(%s): %s", format, reBuild.Error)
					}
					rePlan, err := reDoc.ExactHistory(reBuild)
					if err != nil {
						t.Fatalf("Reimport ExactHistory(%s): %v", format, err)
					}
					reRep, err := Evaluate(rePlan, "", nil)
					if err != nil || reRep.MassProperties == nil {
						t.Fatalf("Reimport Evaluate(%s): err=%v mass=%v", format, err, reRep.MassProperties)
					}
					assertRelErrorUnder(t, format+".reimport.Volume", reRep.Model.Volume, rep.Model.Volume, volumeRelTol)
					assertRelErrorUnder(t, format+".reimport.Mass", reRep.MassProperties.Mass, rep.MassProperties.Mass, volumeRelTol)
					centroidScale := math.Max(1.0, inspectRep.MassProperties.CenterOfMass.Len())
					assertCentroidNear(t, format+".reimport", reRep.MassProperties.CenterOfMass, inspectRep.MassProperties.CenterOfMass, 1e-6*centroidScale)
				})
			}
		})
	}

	for _, tc := range assemblyCases {
		tc := tc
		t.Run("Assembly/"+tc.name, func(t *testing.T) {
			doc := tc.build(t)
			build := doc.Rebuild(nil)
			if build.TreeError != "" || len(build.Warnings) > 0 {
				t.Fatalf("Assembly Rebuild failed: treeErr=%q warnings=%v", build.TreeError, build.Warnings)
			}
			plan, err := doc.ExactAssembly(build)
			if err != nil {
				t.Fatalf("ExactAssembly failed: %v", err)
			}

			var stepBuf bytes.Buffer
			rep, err := EvaluateAssembly(plan, "step", &stepBuf)
			if err != nil || stepBuf.Len() == 0 || rep.Readback == nil {
				t.Fatalf("EvaluateAssembly(step) failed: err=%v len=%d readback=%v", err, stepBuf.Len(), rep.Readback)
			}
			if rep.Model.Solids != tc.wantSolids || rep.Readback.Solids != tc.wantSolids {
				t.Fatalf("Assembly solids mismatch: model=%d readback=%d want=%d", rep.Model.Solids, rep.Readback.Solids, tc.wantSolids)
			}
			assertRelErrorUnder(t, "asm.model.Volume", rep.Model.Volume, tc.wantVolume, volumeRelTol)
			assertRelErrorUnder(t, "asm.roundtrip.Volume", rep.Readback.Volume, rep.Model.Volume, volumeRelTol)

			if rep.MassProperties == nil {
				t.Fatalf("Assembly missing MassProperties")
			}
			assertRelErrorUnder(t, "asm.Mass", rep.MassProperties.Mass, tc.wantMass, volumeRelTol)
			if tc.wantCenter != nil {
				assertCentroidNear(t, "asm.COM", rep.MassProperties.CenterOfMass, *tc.wantCenter, 1e-6)
			}

			// Re-import STEP assembly and verify mass/centroid consistency when styles/materials are uniform
			// or preserved through ImportAssembly.
			stepPath := filepath.Join(t.TempDir(), tc.name+".step")
			if err := os.WriteFile(stepPath, stepBuf.Bytes(), 0o600); err != nil {
				t.Fatalf("write step: %v", err)
			}
			impDoc, err := ImportAssembly(stepPath)
			if err != nil {
				t.Fatalf("ImportAssembly: %v", err)
			}
			impBuild := impDoc.Rebuild(nil)
			if impBuild.TreeError != "" {
				t.Fatalf("ImportAssembly Rebuild: %s", impBuild.TreeError)
			}
			impPlan, err := impDoc.ExactAssembly(impBuild)
			if err != nil {
				t.Fatalf("ImportAssembly ExactAssembly: %v", err)
			}
			impRep, err := EvaluateAssembly(impPlan, "", nil)
			if err != nil || impRep.MassProperties == nil {
				t.Fatalf("ImportAssembly Evaluate: err=%v mass=%v", err, impRep.MassProperties)
			}
			assertRelErrorUnder(t, "asm.reimport.Volume", impRep.Model.Volume, rep.Model.Volume, volumeRelTol)
			assertRelErrorUnder(t, "asm.reimport.Mass", impRep.MassProperties.Mass, rep.MassProperties.Mass, volumeRelTol)
			centroidScale := math.Max(1.0, rep.MassProperties.CenterOfMass.Len())
			assertCentroidNear(t, "asm.reimport", impRep.MassProperties.CenterOfMass, rep.MassProperties.CenterOfMass, 1e-6*centroidScale)
		})
	}
}
