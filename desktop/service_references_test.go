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
	id := next.Sketch.ID
	if _, err = s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: 3}); err != nil {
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
