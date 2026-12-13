package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func staleSupportFixture(t *testing.T) (*Solid, string, string) {
	t.Helper()
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	top := findFaceGroup(t, s.State().Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.9 })
	next, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", TopoID: top.TopoID, Origin: cad.V3(25, 0, 12)})
	if err != nil {
		t.Fatal(err)
	}
	if next.Sketch.Plane.Origin.Dist(cad.V3(0, 0, 12)) > 1e-6 {
		t.Fatalf("face sketch origin = %v, want projected world origin (0,0,12)", next.Sketch.Plane.Origin)
	}
	id := next.Sketch.ID
	if _, err = s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(25, 0)}, Radius: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddFeature(FeatureInput{Kind: "extrude", SketchID: id, Op: "cut", Depth: 5, Reverse: true}); err != nil {
		t.Fatal(err)
	}
	s.ws.activeTab().partDoc.Sketch(id).SupportRef.Face.TopoID = "obsolete"
	sn := s.RebuildAll()
	if sn.Sketches[1].SupportError == "" || sn.Features[1].Error == "" {
		t.Fatalf("missing diagnostics: %+v", sn.Features[1])
	}
	return s, id, top.TopoID
}

func TestReattachSketchSupportIsTransactional(t *testing.T) {
	s, id, top := staleSupportFixture(t)
	tab := s.ws.activeTab()
	prev, rev, n := tab.partDoc, tab.rev, len(tab.undo)
	for _, in := range []SketchSupportInput{{Kind: "face", TopoID: "missing"}, {Kind: "face", TopoID: prev.Features[1].ID + ":cap_top"}, {Kind: "refPlane", ID: "missing"}, {Kind: "standard", ID: "missing"}} {
		if _, err := s.ReattachSketchSupport(id, in); err == nil {
			t.Fatalf("invalid support %+v accepted", in)
		}
		if tab.partDoc != prev || tab.rev != rev || len(tab.undo) != n {
			t.Fatal("failed reattachment mutated original document or history")
		}
	}
	repaired, err := s.ReattachSketchSupport(id, SketchSupportInput{Kind: "face", TopoID: top})
	if err != nil || repaired.Sketches[1].SupportError != "" || repaired.Features[1].Error != "" || len(tab.undo) != n+1 {
		t.Fatalf("repair failed: %v", err)
	}
	if s.Undo().Sketches[1].SupportError == "" || s.Redo().Sketches[1].SupportError != "" {
		t.Fatal("undo/redo lost sketch status")
	}
	path := filepath.Join(t.TempDir(), "repaired.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(path)
	if err != nil || reopened.Sketches[1].SupportError != "" || string(reopened.Sketches[1].SupportRef.Face.TopoID) != top {
		t.Fatalf("persistence: %v", err)
	}
}

func staleMateFixture(t *testing.T) (*Solid, string, cad.MateRef) {
	t.Helper()
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	first := s.State()
	top := findFaceGroup(t, first.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.9 })
	if _, err := s.NewDoc("part"); err != nil {
		t.Fatal(err)
	}
	buildShaftInActivePart(t, s, 20)
	second := s.State()
	bottom := findFaceGroup(t, second.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z < -0.9 })
	asm, err := s.CreateAssemblyFromOpenParts([]string{first.DocID, second.DocID})
	if err != nil {
		t.Fatal(err)
	}
	ref := func(i int, f FaceGroupView) cad.MateRef {
		return cad.MateRef{ComponentID: asm.Assembly.Components[i].ID, RefKind: "face", TopoID: cad.TopoID(f.TopoID), LocalPoint: f.Origin, LocalNormal: f.Normal}
	}
	a := ref(0, top)
	snap, err := s.AddMate(MateInput{Kind: "coincident", RefA: a, RefB: ref(1, bottom), Alignment: "antiAligned"})
	if err != nil {
		t.Fatal(err)
	}
	id := snap.Assembly.Mates[0].ID
	tab := s.ws.activeTab()
	tab.asmDoc.Mate(id).RefA.TopoID = "obsolete"
	m := s.RebuildAll().Assembly.Mates[0]
	if m.Status != "dangling" || len(m.BrokenRefs) != 1 || m.BrokenRefs[0] != "A" || m.Error == "" || tab.asmBuild.Solve.Converged {
		t.Fatalf("missing mate diagnostics: %+v", m)
	}
	return s, id, a
}

func TestMateRepairKeepsReferencesAndUndo(t *testing.T) {
	s, id, a := staleMateFixture(t)
	tab := s.ws.activeTab()
	n, rev, doc := len(tab.undo), tab.rev, tab.asmDoc
	invalid := a
	invalid.TopoID = "invalid"
	if _, err := s.UpdateMate(id, MateInput{RefA: invalid}); err == nil || doc != tab.asmDoc || len(tab.undo) != n || tab.rev != rev {
		t.Fatal("invalid replacement was committed")
	}
	next, err := s.RepairMate(id)
	if err != nil {
		t.Fatal(err)
	}
	if next.Assembly.Mates[0].RefA.TopoID != a.TopoID || next.Assembly.Mates[0].Status != "satisfied" {
		t.Fatalf("unexpected repair: %+v", next.Assembly.Mates[0])
	}
	if s.Undo().Assembly.Mates[0].Status != "dangling" || s.Redo().Assembly.Mates[0].Status != "satisfied" {
		t.Fatal("repair history is not reversible")
	}
	s.Undo()
	tab.asmDoc.Mate(id).RefA.LocalPoint.Z += 1
	if _, err := s.RepairMate(id); err == nil {
		t.Fatal("silently attached to a parallel plane at another elevation")
	}
	if _, err := s.UpdateMate(id, MateInput{RefA: a}); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidGeometryExportKeepsPreviousFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "delivery.stl")
	if err := os.WriteFile(p, []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	part, _, _ := staleSupportFixture(t)
	asm, _, _ := staleMateFixture(t)
	for _, s := range []*Solid{part, asm} {
		if err := s.ExportPath("stl", p); err == nil {
			t.Fatal("exported a partially rebuilt model")
		}
		if b, _ := os.ReadFile(p); string(b) != "prior" {
			t.Fatal("overwrote existing file")
		}
	}
}

func downstreamFixture(t *testing.T) (*Solid, string, string, string) {
	t.Helper()
	s := newSolid()
	begin, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddRectangle(cad.V2(0, 0), cad.V2(40, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	snap, err := s.AddFeature(FeatureInput{Kind: "extrude", Op: "boss", SketchID: begin.Sketch.ID, Depth: 12})
	if err != nil {
		t.Fatal(err)
	}
	fid := snap.Created
	var picked cad.EdgeRef
	for _, e := range snap.Bodies[0].EdgeGroups {
		if e.CurveKind == "line" && e.A.Z != e.B.Z {
			picked = cad.EdgeRef{TopoID: cad.TopoID(e.TopoID), A: e.A, B: e.B}
			break
		}
	}
	_, err = s.AddFeature(FeatureInput{Kind: "fillet", Radius: 2, Edges: []cad.EdgeRef{picked}})
	if err != nil {
		t.Fatal(err)
	}
	spare, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{{}}, Radius: 9}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	drw, err := s.CreateDrawingFromDoc(snap.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SwitchTab(snap.DocID); err != nil {
		t.Fatal(err)
	}
	return s, fid, spare.Sketch.ID, drw.DocID
}

func TestFeatureEditValidatesDownstreamAndPreservesLinkedDrawing(t *testing.T) {
	s, base, sketch, drw := downstreamFixture(t)
	part, drawing := s.ws.activeTab(), s.ws.findTab(drw)
	unchanged := func() func() {
		prev, err := part.marshalDoc()
		if err != nil {
			t.Fatal(err)
		}
		partRev, drwRev, before, undo, redo := part.rev, drawing.rev, part.partBuild, len(part.undo), len(part.redo)
		return func() {
			cur, err := part.marshalDoc()
			if err != nil || string(cur) != string(prev) || part.rev != partRev || drawing.rev != drwRev || part.partBuild != before || len(part.undo) != undo || len(part.redo) != redo {
				t.Fatal("failed feature edit leaked into the model, undo history or drawing")
			}
		}
	}
	before := s.State()
	in, err := s.GetFeature(base)
	if err != nil {
		t.Fatal(err)
	}
	in.Depth = 17
	if _, err = s.UpdateFeature(base, in); err != nil {
		t.Fatal(err)
	}
	s.Undo()
	check := unchanged()
	in.EditID = base
	in.SketchID = sketch
	if p, err := s.PreviewFeature(in); err != nil || p.Error == "" {
		t.Fatalf("preview missed downstream error: %q %v", p.Error, err)
	}
	check()
	if _, err = s.UpdateFeature(base, in); err == nil {
		t.Fatal("removed active fillet source")
	}
	check()
	if _, err = s.AddFeature(FeatureInput{Kind: "shell", Thickness: 1, Faces: []cad.FaceRef{{TopoID: "missing", Normal: cad.V3(0, 0, 1)}}}); err == nil {
		t.Fatal("accepted missing shell selector")
	}
	check()
	if got := s.Redo(); got.Volume <= before.Volume || drawing.rev == 0 {
		t.Fatal("lost redo")
	}
	start, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	check = unchanged()
	if _, err = s.AddFeature(FeatureInput{Kind: "extrude", SketchID: start.Sketch.ID, Depth: 10}); err == nil {
		t.Fatal("accepted empty sketch")
	}
	check()
	if s.State().Sketch == nil || part.editID != start.Sketch.ID {
		t.Fatal("empty contour closed the active sketch")
	}
}
