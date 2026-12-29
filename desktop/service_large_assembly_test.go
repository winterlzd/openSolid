package main

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestEdgeOnDragAngle(t *testing.T) {
	pivot, axis := cad.V3(12, 3, 4), cad.V3(0, 0, 1)
	ptr := ComponentPointer{Grab: pivot.Add(cad.V3(10, 0, 2)), Delta: cad.V3(0, -5, 7), Ray: cad.V3(-1, 0, 0)}
	if angle, ok := ptr.angle(pivot, axis); !ok || math.Abs(angle+.5) > 1e-8 {
		t.Fatal(angle, ok)
	}
	ptr.Grab = pivot
	if _, ok := ptr.angle(pivot, axis); ok {
		t.Fatal("drag at pivot has no angular target")
	}
}

func TestPickedRotorDrag(t *testing.T) {
	s := newSolid()
	var id string
	if path := os.Getenv("OPEN_SOLID_ROTOR_FIXTURE"); path != "" {
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatal(err)
		}
		id = snap.Assembly.Components[1].ID
	} else {
		s, id, _ = limitFixture(t, true)
	}
	base := s.State()
	start := findComp(t, base, id).Pose
	original := s.ws.activeTab().asmBuild.ByID[id]
	local := original.LocalTess[0]
	world := original.WorldMeshes[0]
	pivot, axis, ok := s.ws.activeTab().dragAxis(id)
	if !ok {
		t.Fatal("missing grounded axis")
	}
	serial, err := s.StartComponentDrag(base.DocID, base.Revision, id)
	if err != nil {
		t.Fatal(err)
	}
	r := axis.Cross(cad.V3(0, 1, 0)).Unit().Scale(45)
	ray := cad.V3(1, 1, -1).Unit()
	var last cad.Pose
	for _, deg := range []float64{5, 25, 92, 166, 191, 270, 355, 390} {
		turn := cad.QuatFromAxisAngle(axis, deg*math.Pi/180)
		d := turn.Rotate(r).Sub(r)
		frame, err := s.DragPickedComponentFrame(serial, ComponentPointer{pivot.Add(r), d.Sub(ray.Scale(d.Dot(ray))), ray})
		if err != nil {
			t.Fatal(deg, err)
		}
		if frame.Snapshot != nil {
			last = findComp(t, *frame.Snapshot, id).Pose
		} else {
			last = frame.Placements[0].Pose
		}
		if last.Rot.Rotate(r).Sub(turn.Rotate(start.Rot.Rotate(r))).Len() > .02 || last.Pos.Sub(pivot.Add(turn.Rotate(start.Pos.Sub(pivot)))).Len() > .02 {
			t.Fatalf("%v° preview drift: %+v start %+v", deg, last, start)
		}
	}
	if s.State().Revision != base.Revision {
		t.Fatal("preview committed early")
	}
	result, err := s.FinishComponentDrag(serial, true)
	if err != nil || result == nil {
		t.Fatal(err)
	}
	if findComp(t, *result, id).Pose.Rot.Rotate(r).Sub(last.Rot.Rotate(r)).Len() > 1e-5 {
		t.Fatal("jump on release")
	}
	if result.BodyRev != base.BodyRev || !result.BodiesOmitted || !s.StateFor(base.BodyRev).BodiesOmitted {
		t.Fatalf("release invalidated viewport geometry: rev %d -> %d, omitted=%v", base.BodyRev, result.BodyRev, result.BodiesOmitted)
	}
	placed := s.ws.activeTab().asmBuild.ByID[id]
	if placed.LocalTess[0] != local || placed.WorldMeshes[0] == world {
		t.Fatal("expected unchanged local tessellation and updated world geometry")
	}
	if placed.WorldMeshes[0].Verts[0].Dist(last.TransformPoint(placed.LocalMeshes[0].Verts[0])) > 1e-5 {
		t.Fatal("world mesh disagrees with committed rotor placement")
	}
	if findComp(t, s.Undo(), id).Pose.Rot.Rotate(r).Sub(start.Rot.Rotate(r)).Len() > 1e-5 {
		t.Fatal("undo failed")
	}
	if findComp(t, s.Redo(), id).Pose.Rot.Rotate(r).Sub(last.Rot.Rotate(r)).Len() > 1e-5 {
		t.Fatal("redo failed")
	}
}

func TestAssemblySTEPHistoryAndCache(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	step, path := filepath.Join(dir, "repeat.step"), filepath.Join(dir, "repeat.osa")
	if err := s.ExportPath("step-exact", step); err != nil {
		t.Fatal(err)
	}
	first, err := s.OpenStepAssemblyPath(step)
	if err != nil || first.ImportCacheHit {
		t.Fatal(err)
	}
	firstTab := s.ws.activeTab()
	id := first.Assembly.Components[0].ID
	if _, err := s.ToggleComponentFixed(id); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.openStepAssembly(ctx, step); !errors.Is(err, context.Canceled) || s.ws.activeTab() != firstTab {
		t.Fatal("canceled import changed the workspace", err)
	}
	again, err := s.OpenStepAssemblyPath(step)
	if err != nil || !again.ImportCacheHit || again.DocID == first.DocID || !again.Assembly.Components[0].Fixed || firstTab.asmDoc.Component(id).Fixed {
		t.Fatal("repeat import reused mutable state", err)
	}
	st, err := os.Stat(step)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(step, make([]byte, st.Size()), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(step, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenStepAssemblyPath(step); err == nil || s.State().DocID != again.DocID {
		t.Fatal("same length and timestamp reused stale STEP geometry")
	}
	s.recoveryDir = t.TempDir()
	if _, err := s.ToggleComponentFixed(id); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	before := tab.asmDoc.Component(id).Pose
	archive := tab.asmDoc.Component(id).EmbeddedPart.Imported.Archive
	if tab.savedAssembly == nil || tab.savedJSON != "" || len(tab.savedAssembly.JSON) >= len(archive) {
		t.Fatal("saved state still contains geometry")
	}
	undo := len(tab.undo)
	target := before.Pos.Add(cad.V3(25, -7, 0))
	for _, commit := range []bool{false, true} {
		s.BeginComponentDrag(id)
		for i := 1; i <= 3; i++ {
			p := before.Pos.Add(target.Sub(before.Pos).Scale(float64(i) / 3))
			if snap, err := s.DragComponent(id, p, nil); err != nil || !snap.BodiesOmitted || !snap.Dirty {
				t.Fatal("drag", err)
			}
		}
		state := s.EndComponentDrag(commit)
		if !commit && (state.Dirty || tab.asmDoc.Component(id).Pose != before || len(tab.undo) != undo) {
			t.Fatal("canceled drag changed saved state")
		}
	}
	committed := tab.asmDoc.Component(id).Pose
	// A pointer target has a small stay bias. Undo and redo must preserve
	// the exact solver output, not round the position to the pointer target.
	if len(tab.undo) != undo+1 || committed.Pos.Dist(target) > .001 {
		t.Fatal("expected one committed drag", len(tab.undo)-undo, before, committed, target)
	}
	if state := s.Undo(); state.Dirty || tab.asmDoc.Component(id).Pose != before || &tab.asmDoc.Component(id).EmbeddedPart.Imported.Archive[0] != &archive[0] {
		t.Fatal("undo failed to recover baseline or cloned archive")
	}
	if state := s.Redo(); !state.Dirty || tab.asmDoc.Component(id).Pose != committed {
		t.Fatal("redo failed to restore placement")
	}
	color := "#abcdef"
	if _, err := s.SetComponentProperties(id, cad.ComponentPropertyPatch{Color: &color}, tab.id, tab.rev); err != nil {
		t.Fatal(err)
	}
	for _, frame := range tab.undo {
		if frame.assembly == nil || frame.docJSON != "" || len(frame.assembly.JSON) >= len(archive) {
			t.Fatal("inline history geometry", frame.label)
		}
	}
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ListRecovery()
	if err != nil || len(entries) != 1 || !entries[0].Backup {
		t.Fatal(entries, err)
	}
	other := newSolid()
	if opened, err := other.OpenPath(path); err != nil || opened.Dirty || opened.Assembly.Components[0].Color != color || assemblySize(other.ws.activeTab().asmBuild.Components).Sources != 3 {
		t.Fatal("updated assembly lost", err)
	}
	other.recoveryDir = s.recoveryDir
	state, err := other.RecoverDocument(entries[0].ID)
	if err != nil || !state.Dirty || state.Path != "" || state.Assembly.Components[0].Pose != before || state.Assembly.Components[0].Color == color || state.Volume != again.Volume {
		t.Fatal("backup lost original assembly", err)
	}
}

func TestAssemblyReleasesUnusedSlots(t *testing.T) {
	s := newSolid()
	original := s.State()
	opened, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := s.InsertComponent(InsertComponentInput{PresetKind: "block"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveComponent(inserted.Assembly.Components[0].ID); err != nil {
		t.Fatal(err)
	}
	components := s.ws.activeTab().asmDoc.Components
	for _, c := range components[len(components):cap(components)] {
		if c != nil {
			t.Fatal("deleted component retained its embedded document")
		}
	}
	if restored := s.Undo(); len(restored.Assembly.Components) != 1 {
		t.Fatal("deletion was not reversible")
	}
	if active, err := s.CloseTab(opened.DocID); err != nil || active.DocID != original.DocID {
		t.Fatal("closing the assembly changed the remaining document", err)
	}
	tabs := s.ws.tabs
	for _, tab := range tabs[len(tabs):cap(tabs)] {
		if tab != nil {
			t.Fatal("workspace retained the closed assembly in the tab buffer")
		}
	}
}

func TestAssemblyDragFrames(t *testing.T) {
	s, _, base := rigidPair(t)
	root := base.Assembly.Components[1]
	target := root.Pose.Pos.Add(cad.V3(-20, 9, 6))
	for _, change := range []struct {
		doc, id string
		rev     int
	}{{"other", root.ID, base.Revision}, {base.DocID, root.ID, base.Revision + 1}, {base.DocID, base.Assembly.Components[0].ID, base.Revision}} {
		if _, err := s.StartComponentDrag(change.doc, change.rev, change.id); err == nil || s.State().Revision != base.Revision {
			t.Fatal("accepted stale drag", change)
		}
	}
	serial, err := s.StartComponentDrag(base.DocID, base.Revision, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := s.DragComponentFrame(serial, target)
	if err != nil || frame.Snapshot != nil || len(frame.Placements) != 3 || frame.Revision != base.Revision || frame.BodyRev != base.BodyRev {
		t.Fatal("expected only rigid placements", err)
	}
	if current := s.State(); current.Revision != base.Revision || current.Assembly.Components[1].Pose != root.Pose {
		t.Fatal("preview changed committed document")
	}
	committed, err := s.FinishComponentDrag(serial, true)
	if err != nil || committed == nil {
		t.Fatal("commit", err)
	}
	full := committed.Assembly
	if !committed.BodiesOmitted || committed.BodyRev != base.BodyRev {
		t.Fatal("rigid subassembly drag discarded local body data")
	}
	if full.Components[1].Pose.Pos.Dist(target) > .005 || full.Components[0].Pose != base.Assembly.Components[0].Pose {
		t.Fatal("wrong root moved")
	}
	for i, c := range append([]ComponentView{full.Components[1]}, full.Leaves...) {
		if frame.Placements[i] != (ComponentPlacement{c.ID, c.Pose, c.DisplayPose, c.WorldMat4}) {
			t.Fatal("preview differs from full state", c.ID)
		}
	}
	if after := s.Undo(); after.Assembly.Leaves[1].Pose != base.Assembly.Leaves[1].Pose || after.Assembly.Components[1].Pose != root.Pose {
		t.Fatal("undo did not restore root and leaves")
	}
	if _, err := s.DragComponentFrame(serial, target); err == nil {
		t.Fatal("accepted frame after commit")
	}
	s, id, in := limitFixture(t, false)
	mated, err := s.AddMate(in)
	if err != nil {
		t.Fatal(err)
	}
	serial, err = s.StartComponentDrag(mated.DocID, mated.Revision, id)
	if err != nil {
		t.Fatal(err)
	}
	frame, err = s.DragComponentFrame(serial, cad.V3(0, 0, -10))
	if err != nil || len(frame.Placements) != 0 || frame.Snapshot == nil || !frame.Snapshot.BodiesOmitted {
		t.Fatal("limit readings missing from drag preview", err)
	}
	checkTravel(t, *frame.Snapshot, 5, cad.LimitStatusLower)
	committed, err = s.FinishComponentDrag(serial, true)
	if err != nil || committed == nil {
		t.Fatal(err)
	}
	checkTravel(t, *committed, 5, cad.LimitStatusLower)
}

func TestPatternSourceDragCommit(t *testing.T) {
	for _, kind := range []string{"linear", "circular"} {
		t.Run(kind, func(t *testing.T) {
			s, _, base := rigidPair(t)
			id := base.Assembly.Components[1].ID
			base, err := s.AddComponentPattern(cad.ComponentPattern{Kind: kind, SourceIDs: []string{id}, Count1: 3, Dir1: cad.V3(1, 0, 0), Spacing1: 90, AxisDir: cad.V3(0, 0, 1), AngleDeg: 75})
			if err != nil {
				t.Fatal(err)
			}
			serial, err := s.StartComponentDrag(base.DocID, base.Revision, id)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := s.DragComponentFrame(serial, cad.V3(140, 45, 1))
			if err != nil || preview.Snapshot == nil {
				t.Fatal("missing pattern preview", err)
			}
			end, err := s.FinishComponentDrag(serial, true)
			if err != nil || end == nil || !end.BodiesOmitted || end.BodyRev != base.BodyRev {
				t.Fatal("pattern drag reloaded geometry", err)
			}
			if len(end.Assembly.Leaves) != 6 {
				t.Fatal("missing leaves")
			}
			for i, leaf := range end.Assembly.Leaves {
				want := preview.Snapshot.Assembly.Leaves[i].Pose
				rc := s.ws.activeTab().asmBuild.ByID[leaf.ID]
				if leaf.Pose.Pos.Dist(want.Pos) > 1e-6 || rc.WorldMeshes[0].Verts[0].Dist(want.TransformPoint(rc.LocalMeshes[0].Verts[0])) > 1e-6 {
					t.Fatal("stale patterned leaf", leaf.ID)
				}
			}
			restored := s.Undo()
			if restored.Assembly.Leaves[5].Pose.Pos.Dist(base.Assembly.Leaves[5].Pose.Pos) > 1e-6 {
				t.Fatal("pattern undo")
			}
		})
	}
}

func TestStationaryDragPreservesHistory(t *testing.T) {
	s, _, base := rigidPair(t)
	c := base.Assembly.Components[1]
	serial, err := s.StartComponentDrag(base.DocID, base.Revision, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DragComponentFrame(serial, c.Pose.Pos); err != nil {
		t.Fatal(err)
	}
	end, err := s.FinishComponentDrag(serial, true)
	after := s.State()
	if err != nil || end != nil || after.Revision != base.Revision || after.UndoLabel != base.UndoLabel || after.Dirty != base.Dirty {
		t.Fatal("stationary drag changed history", err)
	}
}

func TestAssemblyDragSessionInvalidation(t *testing.T) {
	s, other, base := rigidPair(t)
	root := base.Assembly.Components[1]
	start := func() int {
		t.Helper()
		serial, err := s.StartComponentDrag(base.DocID, base.Revision, root.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.DragComponentFrame(serial, cad.V3(42, 12, 3)); err != nil {
			t.Fatal(err)
		}
		return serial
	}
	ignored := func(serial int, commit bool) {
		t.Helper()
		if got, err := s.FinishComponentDrag(serial, commit); got != nil || err != nil {
			t.Fatal("stale or canceled drag published state", err)
		}
		if _, err := s.DragComponentFrame(serial, cad.Vec3{}); err == nil {
			t.Fatal("stale frame accepted")
		}
	}
	old := start()
	ignored(old, false)
	current := start()
	ignored(old, true)
	if _, err := s.DragComponentFrame(current, cad.V3(1, 2, 3)); err != nil {
		t.Fatal("stale end canceled newer gesture", err)
	}
	second, err := s.SwitchTab(other.DocID)
	if err != nil {
		t.Fatal(err)
	}
	ignored(current, true)
	if got := s.State(); got.DocID != second.DocID || got.Revision != second.Revision {
		t.Fatal("drag ended on unrelated document")
	}
	base, err = s.SwitchTab(base.DocID)
	if err != nil || base.Assembly.Components[1].Pose != root.Pose || s.dragPreview != nil {
		t.Fatal("switch did not discard motion preview", err)
	}
	current = start()
	edited, err := s.ToggleComponentFixed(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	ignored(current, true)
	if got := s.State(); got.Revision != edited.Revision || !got.Assembly.Components[1].Fixed || got.Assembly.Components[1].Pose != root.Pose {
		t.Fatal("late pointer result changed a newer edit")
	}
}

// Run with -benchtime=1x -v. Keep third-party STEP data outside the repo.
// Use the desktop paging thresholds, without starting a WebView or drawing.
func BenchmarkOpenSTEPAssembly(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_ASSEMBLY")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_ASSEMBLY to a self-contained STEP assembly")
	}
	dst := filepath.Join(b.TempDir(), "assembly.osa")
	for b.Loop() {
		s := newSolid()
		if err := s.ConfigureViewport(s.viewportPolicy()); err != nil {
			b.Fatal(err)
		}
		var volume float64
		var leaves, triangles int
		for _, phase := range []string{"first", "repeat", "native"} {
			start := time.Now()
			var snap Snapshot
			var err error
			if phase == "native" {
				snap, err = s.OpenPath(dst)
			} else {
				snap, err = s.OpenStepAssemblyPath(path)
			}
			elapsed := time.Since(start)
			if err != nil || snap.Assembly == nil || len(snap.Warnings) != 0 {
				b.Fatalf("%s: %v %v", phase, err, snap.Warnings)
			}
			build := s.ws.activeTab().asmBuild
			size := assemblySize(build.Components)
			expanded := displaySize{}
			for _, leaf := range build.Components {
				expanded.add(leaf.LocalTess)
			}
			if phase == "first" {
				volume, leaves, triangles = snap.Volume, len(build.Components), expanded.Triangles
			}
			if volume <= 0 || math.Abs(snap.Volume-volume) > volume*1e-9 || len(build.Components) != leaves || expanded.Triangles != triangles {
				b.Fatalf("%s: inconsistent assembly after reopen", phase)
			}
			data, err := json.Marshal(snap)
			if err != nil {
				b.Fatal(err)
			}
			b.Logf("%s %s open=%v cache=%t leaves=%d triangles=%d sources=%d sourceTriangles=%d snapshot=%d B volume=%.6f mm³", filepath.Base(path), phase, elapsed, snap.ImportCacheHit, leaves, triangles, size.Sources, size.Triangles, len(data), volume)
			if phase == "first" {
				start = time.Now()
				if err := s.SavePath(dst); err != nil {
					b.Fatal(err)
				}
				saved := time.Since(start)
				info, err := os.Stat(dst)
				if err != nil {
					b.Fatal(err)
				}
				b.Logf("save=%v size=%d B", saved, info.Size())
			}
			if _, err := s.CloseTab(snap.DocID); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// Measure live Go heap, including the single-entry import cache. Keep another
// tab open so closing the assembly cannot replace its slot with a blank part.
func TestLargeSTEPAssemblyClose(t *testing.T) {
	path := os.Getenv("OPEN_SOLID_BENCH_ASSEMBLY")
	if path == "" {
		t.Skip("set OPEN_SOLID_BENCH_ASSEMBLY to a self-contained STEP assembly")
	}
	heap := func() float64 {
		runtime.GC()
		runtime.GC() // Drop temporary encoder buffers held for a GC cycle.
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return float64(stats.HeapAlloc) / (1 << 20)
	}
	s := newSolid()
	other, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	before := heap()
	opened, err := s.OpenStepAssemblyPath(path)
	if err != nil {
		t.Fatal(err)
	}
	id := opened.DocID
	opened = Snapshot{}
	active := heap()
	if snap, err := s.CloseTab(id); err != nil || snap.DocID != other.DocID {
		t.Fatal("failed to return to the previous tab", err)
	}
	closed := heap()
	runtime.KeepAlive(s)
	t.Logf("%s Go heap MiB before=%.3f open=%.3f closed=%.3f", filepath.Base(path), before, active, closed)
}

// Keep the extra checks outside the timed path, including BOM fingerprinting.
func TestLargeSTEPAssemblyRoundTrip(t *testing.T) {
	path := os.Getenv("OPEN_SOLID_BENCH_ASSEMBLY")
	if path == "" {
		t.Skip("set OPEN_SOLID_BENCH_ASSEMBLY to a self-contained STEP assembly")
	}
	s := newSolid()
	if _, err := s.OpenStepAssemblyPath(path); err != nil {
		t.Fatal(err)
	}
	first := s.ws.activeTab()
	bom := cad.ComputeBOMTable(first.asmDoc, first.asmBuild, nil)
	dst := filepath.Join(t.TempDir(), "test.osa")
	if err := s.SavePath(dst); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{path, dst} {
		if file == path {
			if _, err := s.OpenStepAssemblyPath(file); err != nil {
				t.Fatal(err)
			}
		} else if _, err := s.OpenPath(file); err != nil {
			t.Fatal(err)
		}
		other := s.ws.activeTab()
		if !reflect.DeepEqual(bom, cad.ComputeBOMTable(other.asmDoc, other.asmBuild, nil)) || len(first.asmBuild.Components) != len(other.asmBuild.Components) || assemblySize(first.asmBuild.Components) != assemblySize(other.asmBuild.Components) {
			t.Fatalf("%s: BOM or geometry cost changed", file)
		}
		for i, left := range first.asmBuild.Components {
			right := other.asmBuild.Components[i]
			a, b := left.Comp, right.Comp
			if a.ID != b.ID || a.Name != b.Name || a.PartName != b.PartName || a.Color != b.Color || a.Material != b.Material || a.Density != b.Density || a.Hidden != b.Hidden || a.Pose.Pos.Dist(b.Pose.Pos) > 1e-8 || cad.QuatToRotVec(a.Pose.Rot.Mul(b.Pose.Rot.Conj())).Len() > 1e-9 || left.Volume != right.Volume || left.BoundsMin.Dist(right.BoundsMin) > 1e-8 || left.BoundsMax.Dist(right.BoundsMax) > 1e-8 {
				t.Fatalf("%s: occurrence %s changed", file, a.ID)
			}
		}
	}
}

// Cancel a real HTTP request after the packaged app has shown the native
// progress sheet. Use a model large enough to outlast the reveal delay.
func checkPackagedSTEPAbort(t *testing.T, c, observer *mcpTestClient, tool string, args map[string]any, operation, stage string) {
	t.Helper()
	type obj = map[string]any
	before := observer.mustTool("workspace", obj{"action": "status"})
	body, err := json.Marshal(obj{"jsonrpc": "2.0", "id": c.nextID, "method": "tools/call", "params": obj{"name": tool, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	c.nextID++
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Mcp-Session-Id", c.sessionID)
	done := make(chan error, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if res != nil {
			res.Body.Close()
		}
		done <- err
	}()
	progress := func() obj {
		info := observer.mustTool("inspect", obj{"what": "runtime", "kind": "progress"})
		p, _ := info["progress"].(obj)
		return p
	}
	for {
		if p := progress(); p["operation"] == operation && (stage == "" || p["stage"] == stage) && p["cancelable"] == true && p["system"] == true {
			t.Log("native sheet", p)
			break
		}
		select {
		case err := <-done:
			t.Fatal(operation, "ended before cancellable progress appeared", err)
		case <-time.After(30 * time.Millisecond):
		}
	}
	start := time.Now()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(operation, "HTTP request was not canceled", err)
	}
	for progress() != nil {
		if time.Since(start) > 5*time.Second {
			t.Fatal("worker did not stop after request cancellation")
		}
		time.Sleep(30 * time.Millisecond)
	}
	after := observer.mustTool("workspace", obj{"action": "status"})
	if before["activeDocId"] != after["activeDocId"] || before["revision"] != after["revision"] || !reflect.DeepEqual(before["tabs"], after["tabs"]) {
		t.Fatal(operation, "changed workspace after cancellation", before, after)
	}
	t.Logf("%s canceled, progress closed and original workspace confirmed in %v", operation, time.Since(start))
}

// Use the pinned AS1 array to exercise import, persistence, native workspace,
// WebView geometry transfer and actual batching together. The readiness probe
// includes MCP and polling latency and is not a GPU frame timer.
func checkPackagedSTEPArray(t *testing.T, c *mcpTestClient, work string, awaitDisplay func(string, string, map[string]int)) {
	t.Helper()
	type obj = map[string]any
	path := os.Getenv("OPEN_SOLID_BENCH_ASSEMBLY")
	if !filepath.IsAbs(path) {
		t.Fatal("set OPEN_SOLID_BENCH_ASSEMBLY to the absolute path of the generated AS1 array")
	}
	native := filepath.Join(work, "array.osa")
	for _, phase := range []string{"first", "repeat", "native"} {
		args := obj{"action": "open", "path": path, "docKind": "assembly"}
		if phase == "native" {
			args = obj{"action": "open", "path": native}
		}
		start := time.Now()
		opened := c.mustTool("workspace", args)
		if (opened["importCacheHit"] == true) != (phase == "repeat") {
			t.Fatal("unexpected STEP cache state", phase, opened)
		}
		awaitDisplay("assembly", "webgl2", map[string]int{"components": 64, "assemblyLeaves": 1152, "mates": 0, "instancedCopies": 1152})
		t.Logf("AS1 %s request to confirmed viewport %v", phase, time.Since(start))
		// A live capture refuses an incomplete page set. This also works as a
		// readiness check when comparing with older paged viewport versions.
		for {
			_, failed, msg := c.callTool("inspect", obj{"what": "snapshot", "source": "live", "view": "iso", "width": 640, "height": 480})
			if !failed {
				break
			}
			if time.Since(start) > 45*time.Second {
				t.Fatal("visible geometry unavailable", msg)
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Logf("AS1 %s request to complete live capture %v", phase, time.Since(start))
		info := c.mustTool("assembly", obj{"action": "inspect", "params": obj{"limit": 1}})
		if num(info, "activeInstances") != 1152 || num(info, "geometrySources") != 5 || num(info, "sourceTriangles") != 3520 {
			t.Fatal("unexpected geometry after", phase, info)
		}
		if phase == "first" {
			c.mustTool("workspace", obj{"action": "save", "path": native})
		}
		if phase != "native" {
			c.mustTool("workspace", obj{"action": "close", "docId": info["docId"]})
		}
	}
	if runtime.GOOS == "darwin" && os.Getenv("OPEN_SOLID_NAV_FENCES") == "1" {
		for range 3 {
			for _, mode := range []string{"adaptive2x", "adaptive2x-fence"} {
				if !sampleWebKitPan(t, c, mode, 1152) {
					t.Fatal("no navigation samples", mode)
				}
			}
		}
		c.mustTool("inspect", obj{"what": "runtime", "kind": "navigation_probe", "source": "reset"})
	}
}

// Compare the bridge payloads including JSON encoding but excluding WebView
// dispatch, parsing, rasterization, mouse-down and mouse-up.
func BenchmarkSTEPAssemblyDragJSON(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_ASSEMBLY")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_ASSEMBLY to a self-contained STEP assembly")
	}
	s := newSolid()
	opened, err := s.OpenStepAssemblyPath(path)
	if err != nil {
		b.Fatal(err)
	}
	root := opened.Assembly.Components[0]
	if _, err := s.ToggleComponentFixed(root.ID); err != nil {
		b.Fatal(err)
	}
	for _, mode := range []string{"snapshot", "frame"} {
		b.Run(mode, func(b *testing.B) {
			base := s.State()
			var serial int
			if mode == "snapshot" {
				s.BeginComponentDrag(root.ID)
			} else {
				var err error
				serial, err = s.StartComponentDrag(base.DocID, base.Revision, root.ID)
				if err != nil {
					b.Fatal(err)
				}
			}
			var size, step int
			for b.Loop() {
				step++
				target := root.Pose.Pos.Add(cad.V3(float64(step%80), 2, 3))
				var payload any
				var err error
				if mode == "snapshot" {
					payload, err = s.DragComponent(root.ID, target, nil)
				} else {
					payload, err = s.DragComponentFrame(serial, target)
				}
				if err != nil {
					b.Fatal(err)
				}
				data, err := jsonv2.Marshal(payload, e2eJSONOpts)
				if err != nil {
					b.Fatal(err)
				}
				size += len(data)
			}
			b.ReportMetric(float64(size)/float64(step), "bytes/frame")
			if mode == "snapshot" {
				s.EndComponentDrag(false)
			} else if _, err := s.FinishComponentDrag(serial, false); err != nil {
				b.Fatal(err)
			}
			if restored := s.State(); restored.Assembly.Components[0].Pose != root.Pose {
				b.Fatal("canceled drag changed pose")
			}
		})
	}
}

// Measure a saved assembly's pointer updates, excluding import, mouse-down,
// mouse-up, transport and rendering. Keep the same active drag for all steps.
func BenchmarkSTEPAssemblyDrag(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_ASSEMBLY")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_ASSEMBLY to a self-contained STEP assembly")
	}
	s := newSolid()
	opened, err := s.OpenStepAssemblyPath(path)
	if err != nil {
		b.Fatal(err)
	}
	id := opened.Assembly.Components[0].ID
	if _, err := s.ToggleComponentFixed(id); err != nil {
		b.Fatal(err)
	}
	if err := s.SavePath(filepath.Join(b.TempDir(), "drag.osa")); err != nil {
		b.Fatal(err)
	}
	start := s.ws.activeTab().asmDoc.Component(id).Pose
	s.BeginComponentDrag(id)
	step := 0
	for b.Loop() {
		step++
		target := start.Pos.Add(cad.V3(float64(step%100), 2, 3))
		state, err := s.DragComponent(id, target, nil)
		if err != nil || !state.BodiesOmitted || state.Assembly.Components[0].Pose.Pos.Dist(target) > .001 {
			b.Fatal("incorrect drag", err)
		}
	}
	if reverted := s.EndComponentDrag(false); reverted.Dirty || reverted.Assembly.Components[0].Pose != start {
		b.Fatal("cancel did not restore the saved assembly")
	}
}
