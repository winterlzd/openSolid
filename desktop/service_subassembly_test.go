package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func insertTestComponent(t *testing.T, s *Solid, in InsertComponentInput) Snapshot {
	t.Helper()
	snap, err := s.InsertComponent(in)
	if err != nil || snap.Assembly == nil {
		t.Fatalf("insert: %v", err)
	}
	return snap
}

func shaftModule(t *testing.T, s *Solid) Snapshot {
	t.Helper()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	insertTestComponent(t, s, InsertComponentInput{PresetKind: "shaft", HasPos: true})
	return insertTestComponent(t, s, InsertComponentInput{PresetKind: "collar", Pos: cad.V3(0, 0, 12), Fixed: true})
}

func rigidPair(t *testing.T) (*Solid, Snapshot, Snapshot) {
	t.Helper()
	s := newSolid()
	src := shaftModule(t, s)
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	insertTestComponent(t, s, InsertComponentInput{PresetKind: "plate"})
	snap := insertTestComponent(t, s, InsertComponentInput{SourceDocID: src.DocID, Name: "导向销组件", Pos: cad.V3(100, 0, 8)})
	if len(snap.Assembly.Leaves) != 2 || len(snap.Assembly.Components) != 2 {
		t.Fatal("missing assembly hierarchy")
	}
	return s, src, snap
}

func shaftMates(t *testing.T, snap Snapshot) (MateInput, MateInput) {
	t.Helper()
	plate, shaft, collar := snap.Assembly.Components[0], snap.Assembly.Leaves[0], snap.Assembly.Leaves[1]
	ref := func(c ComponentView, match func(FaceGroupView) bool) cad.MateRef {
		f := findFaceGroup(t, c.Bodies, match)
		id := c.ID
		if c.OwnerID != "" {
			id = c.OwnerID
		}
		return cad.MateRef{ComponentID: id, SubPath: c.SubPath, RefKind: "face", TopoID: cad.TopoID(f.TopoID)}
	}
	cyl := func(f FaceGroupView) bool { return !f.Planar && f.Radius > 0 }
	top := func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.9 }
	bot := func(f FaceGroupView) bool { return f.Planar && f.Normal.Z < -0.9 }
	return MateInput{Kind: "concentric", RefA: ref(plate, cyl), RefB: ref(shaft, cyl), Alignment: "aligned"},
		MateInput{Kind: "coincident", RefA: ref(plate, top), RefB: ref(collar, bot), Alignment: "antiAligned"}
}

func TestRigidAssemblyMovePatternPreviewAndAppearance(t *testing.T) {
	s, src, snap := rigidPair(t)
	root := snap.Assembly.Components[1]
	leaf := snap.Assembly.Leaves[1]
	if !root.Rigid || len(root.Bodies) != 0 || len(leaf.Bodies) == 0 || leaf.SubPath != src.Assembly.Components[1].ID || leaf.ID != root.ID+"/"+leaf.SubPath || math.Abs(root.Volume-src.Volume) > 1e-6 || math.Abs(snap.Volume-src.Volume-snap.Assembly.Components[0].Volume) > 1e-6 {
		t.Fatal("container contributed duplicate geometry or incorrect path")
	}
	tab := s.ws.activeTab()
	n, rev, next := len(tab.undo), tab.rev, tab.asmDoc.NextID
	for _, p := range []cad.ComponentPattern{
		{Kind: "circular", Count1: 5000, SourceIDs: []string{root.ID}},
		{Kind: "linear", Count1: 64, Count2: 64, SourceIDs: []string{root.ID}},
		{Kind: "linear", Count1: 2, SourceIDs: []string{root.ID, root.ID}},
	} {
		if _, err := s.AddComponentPattern(p); err == nil {
			t.Fatal("invalid pattern accepted")
		}
	}
	if _, err := s.UpdateComponentMeta(root.ID, "塑料", 1200, ""); err == nil {
		t.Fatal("override of child materials accepted")
	}
	if _, err := s.SetComponentConfiguration(root.ID, "default", tab.id, tab.rev); err == nil {
		t.Fatal("rigid configuration accepted")
	}
	if len(tab.undo) != n || rev != tab.rev || tab.asmDoc.NextID != next {
		t.Fatal("rejected operation changed state")
	}
	pat, err := s.AddComponentPattern(cad.ComponentPattern{Kind: "linear", SourceIDs: []string{root.ID}, Dir1: cad.V3(1, 0, 0), Spacing1: 60, Count1: 2})
	if err != nil || len(pat.Assembly.Leaves) != 4 || len(pat.Assembly.Components) != 3 {
		t.Fatalf("pattern: %v", err)
	}
	s.BeginComponentDrag(root.ID)
	preview, err := s.DragComponent(root.ID, cad.V3(140, 45, 1), nil)
	if err != nil || !preview.BodiesOmitted {
		t.Fatalf("drag: %v", err)
	}
	p := preview.Assembly.Leaves[1].Pose.Pos
	q := preview.Assembly.Leaves[3].Pose.Pos
	// The drag target is soft. Child and pattern offsets must stay rigid.
	ownerPos := preview.Assembly.Components[1].Pose.Pos
	if ownerPos.Dist(cad.V3(140, 45, 1)) > .005 || p.Sub(ownerPos).Dist(cad.V3(0, 0, 12)) > 1e-9 || q.Sub(p).Dist(cad.V3(60, 0, 0)) > 1e-9 {
		t.Fatalf("drag stale %v %v", p, q)
	}
	if _, err = s.RefreshSubassembly(root.ID, tab.id, tab.rev); err == nil {
		t.Fatal("refresh during drag")
	}
	if got := s.EndComponentDrag(false).Assembly.Leaves[1].Pose; got != leaf.Pose {
		t.Fatal("cancelled drag changed pose")
	}
	moved, err := s.SetComponentTransform(root.ID, cad.V3(100, 0, 0), cad.QuatFromAxisAngle(cad.V3(0, 1, 0), math.Pi/2))
	if err != nil || moved.Assembly.Leaves[3].Pose.Pos.Dist(cad.V3(172, 0, 0)) > 1e-6 {
		t.Fatalf("rotation: %v", err)
	}
	fromTree := s.SetVisible("component", root.ID, false)
	for _, l := range fromTree.Assembly.Leaves {
		if !l.Hidden {
			t.Fatalf("tree hide left %s visible", l.ID)
		}
	}
	if restored := s.Undo(); restored.Assembly.Leaves[3].Hidden || len(restored.HiddenIDs) > 0 {
		t.Fatal("visibility undo")
	}
	hide, err := s.SetComponentAppearance(root.ID, "#118acd", true, true, "wire")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range hide.Assembly.Leaves {
		if !v.Hidden || !v.Transparent || v.Color != "#118acd" || v.DisplayStyle != "wire" {
			t.Fatalf("inherited appearance: %s", v.ID)
		}
	}
	mass, err := s.AssemblyMassProperties()
	if err != nil || mass.ComponentCount != 5 || math.Abs(mass.Volume-hide.Volume) > 1e-4 {
		t.Fatalf("hidden mass: %d %v", mass.ComponentCount, err)
	}
	suppressed, err := s.ToggleComponentSuppress(root.ID)
	if err != nil || len(suppressed.Assembly.Leaves) != 0 || len(suppressed.Assembly.Components) != 2 || suppressed.Volume != snap.Assembly.Components[0].Volume {
		t.Fatalf("suppression: %v", err)
	}
	if v := s.Undo(); len(v.Assembly.Leaves) != 4 || !v.Assembly.Leaves[0].Hidden {
		t.Fatal("suppression undo")
	}
}

func TestRigidAssemblyMateRefreshAtomic(t *testing.T) {
	s, src, snap := rigidPair(t)
	root := snap.Assembly.Components[1]
	axis, end := shaftMates(t, snap)
	tab := s.ws.activeTab()
	before := len(tab.undo)
	self := axis
	self.RefA = end.RefB
	if _, err := s.PreviewMate(self); err == nil {
		t.Fatal("self mate preview")
	}
	bad := axis
	bad.RefB.SubPath = "removed"
	if _, err := s.AddMate(bad); err == nil {
		t.Fatal("missing leaf")
	}
	preview, err := s.PreviewMate(axis)
	if err != nil || preview.Assembly.Leaves[0].Pose.Pos.X > 1e-4 || len(tab.undo) != before || tab.asmDoc.Component(root.ID).Pose != root.Pose {
		t.Fatalf("preview: %v", err)
	}
	if _, err = s.AddMate(axis); err != nil {
		t.Fatal(err)
	}
	mated, err := s.AddMate(end)
	if err != nil || mated.Assembly.Leaves[0].Pose.Pos.Len() > 1e-5 || mated.Assembly.TotalDOF != 1 {
		t.Fatalf("mating: %v", err)
	}
	source, err := s.OpenComponentPart(root.ID)
	if err != nil || source.DocID != src.DocID {
		t.Fatalf("open source %v", err)
	}
	if _, err = s.InsertComponent(InsertComponentInput{SourceDocID: snap.DocID}); err == nil {
		t.Fatal("circular insertion")
	}
	if _, err = s.InsertComponent(InsertComponentInput{SourceDocID: src.DocID}); err == nil {
		t.Fatal("self insertion")
	}
	if _, err = s.RemoveComponent(src.Assembly.Components[1].ID); err != nil {
		t.Fatal(err)
	}
	selectTestTab(t, s, snap.DocID)
	prev, rev, n := tab.asmDoc, tab.rev, len(tab.undo)
	if _, err = s.RefreshSubassembly(root.ID, tab.id, rev); err == nil || tab.asmDoc != prev || tab.rev != rev || len(tab.undo) != n {
		t.Fatal("missing mated leaf damaged the parent")
	}
	selectTestTab(t, s, src.DocID)
	s.Undo()
	if _, err = s.UpdateComponentMeta(src.Assembly.Components[1].ID, "黄铜", 8500, "定位套"); err != nil {
		t.Fatal(err)
	}
	stale := selectTestTab(t, s, snap.DocID)
	if stale.Assembly.Leaves[1].Material == "黄铜" {
		t.Fatal("snapshot changed implicitly")
	}
	if _, err = s.RefreshSubassembly(root.ID, tab.id, rev); err == nil {
		t.Fatal("accepted stale revision")
	}
	next, err := s.RefreshSubassembly(root.ID, tab.id, stale.Revision)
	if err != nil || next.Assembly.Leaves[1].Material != "黄铜" || len(tab.undo) != n+1 {
		t.Fatalf("refresh: %v", err)
	}
	if s.Undo().Assembly.Leaves[1].Material == "黄铜" || s.Redo().Assembly.Leaves[1].Density != 8500 {
		t.Fatal("refresh undo/redo")
	}
}

func TestRigidAssemblyDiskSnapshotReplacementAndOffline(t *testing.T) {
	dir := t.TempDir()
	child, parent := filepath.Join(dir, "source.osa"), filepath.Join(dir, "parent.osa")
	writer := newSolid()
	shaftModule(t, writer)
	if err := writer.SavePath(child); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	insertTestComponent(t, s, InsertComponentInput{PresetKind: "plate"})
	snap := insertTestComponent(t, s, InsertComponentInput{SourcePath: child, HasPos: true})
	id := snap.Assembly.Components[1].ID
	axis, _ := shaftMates(t, snap)
	if _, err := s.AddMate(axis); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePath(parent); err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	rev, n, doc := tab.rev, len(tab.undo), tab.asmDoc
	orig := writer.ws.activeTab().asmDoc
	for _, mode := range []string{"leaf", "root", "offline"} {
		cp := cloneAssemblyDoc(orig)
		switch mode {
		case "root":
			cp.Created = cad.NewAssemblyDoc("").Created
		case "leaf":
			cp.Components[0].EmbeddedPart = cad.NewPresetPart("shaft")
		}
		if mode == "offline" {
			if err := os.Remove(child); err != nil {
				t.Fatal(err)
			}
		} else {
			raw, err := cp.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(child, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.RefreshSubassembly(id, tab.id, rev); err == nil || (mode != "offline" && !strings.Contains(err.Error(), "替换") && !strings.Contains(err.Error(), "更换")) {
			t.Fatalf("%s: %v", mode, err)
		}
		if tab.rev != rev || len(tab.undo) != n || tab.asmDoc != doc {
			t.Fatal("failed refresh changed parent")
		}
	}
	offline := newSolid()
	got, err := offline.OpenPath(parent)
	if err != nil || len(got.Assembly.Leaves) != 2 || got.Assembly.Mates[0].RefB.SubPath != axis.RefB.SubPath || got.Assembly.Mates[0].Error != "" || math.Abs(got.Volume-snap.Volume) > 1e-5 {
		t.Fatalf("offline: %v", err)
	}
	if _, err := offline.OpenComponentPart(id); err == nil {
		t.Fatal("absent source was silently recreated")
	}
}

func TestRigidAssemblyConfigPinAndLiveEdits(t *testing.T) {
	s, part, src, heavy := configuredAssembly(t)
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	parent := insertTestComponent(t, s, InsertComponentInput{SourceDocID: src.DocID})
	root := parent.Assembly.Components[0].ID
	selectTestTab(t, s, part.DocID)
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	selectTestTab(t, s, parent.DocID)
	if _, err := s.RefreshSubassembly(root, parent.DocID, s.State().Revision); err == nil {
		t.Fatal("edit in progress accepted")
	}
	selectTestTab(t, s, part.DocID)
	s.CancelSketch()
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: heavy})
	got := selectTestTab(t, s, parent.DocID)
	if got.Assembly.Leaves[0].ResolvedID != "default" || got.Assembly.Leaves[1].ConfigurationID != heavy {
		t.Fatal("frozen source rows changed")
	}
	refreshed, err := s.RefreshSubassembly(root, parent.DocID, got.Revision)
	if err != nil || refreshed.Assembly.Leaves[0].ResolvedID != heavy || refreshed.Assembly.Leaves[1].ConfigurationID != heavy || math.Abs(refreshed.Volume-4*part.Volume) > 1e-5 {
		t.Fatalf("configuration snapshot: %v", err)
	}
}
