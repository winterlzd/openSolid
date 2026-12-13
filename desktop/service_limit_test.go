package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func mateBounds(in MateInput, low, high float64) MateInput {
	in.Min, in.Max = &low, &high
	return in
}

// Only topology IDs enter the mate editor. RefreshReferences must supply the
// actual axes and normals before validating either joint.
func limitFixture(t *testing.T, hinge bool) (*Solid, string, MateInput) {
	t.Helper()
	s := newSolid()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	partA, partB, nameA, nameB, z := "shaft", "collar", "导杆", "滑套", 20.
	if hinge {
		partA, partB, nameA, nameB, z = "plate", "plate", "定位板", "摆板", 12
	}
	a := insertTestComponent(t, s, InsertComponentInput{PresetKind: partA, Name: nameA, HasPos: true, Fixed: true}).Created
	snap := insertTestComponent(t, s, InsertComponentInput{PresetKind: partB, Name: nameB, Pos: cad.V3(0, 0, z), HasPos: true})
	b := snap.Created
	if !findComp(t, snap, a).Fixed || findComp(t, snap, b).Fixed {
		t.Fatal("wrong fixed state")
	}
	if hinge {
		if _, err := s.RotateComponentDelta(b, 0, 0, 35); err != nil {
			t.Fatal(err)
		}
	}
	ref := func(id string, normal cad.Vec3) cad.MateRef {
		f := findFaceGroup(t, findComp(t, snap, id).Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Dot(normal) > .99 })
		return cad.MateRef{ComponentID: id, RefKind: "face", TopoID: cad.TopoID(f.TopoID)}
	}
	axis := MateInput{Kind: "concentric", Alignment: "aligned", LockRotation: !hinge, RefA: cylinderFace(t, snap, a, 10), RefB: cylinderFace(t, snap, b, 10)}
	if _, err := s.AddMate(axis); err != nil {
		t.Fatal(err)
	}
	up, down, right := cad.V3(0, 0, 1), cad.V3(0, 0, -1), cad.V3(1, 0, 0)
	if hinge {
		_, err := s.AddMate(MateInput{Kind: "coincident", RefA: ref(a, up), RefB: ref(b, down), Alignment: "antiAligned"})
		if err != nil {
			t.Fatal(err)
		}
		return s, b, mateBounds(MateInput{Kind: "limitAngle", RefA: ref(a, right), RefB: ref(b, right), Alignment: "aligned"}, 15, 110)
	}
	return s, b, mateBounds(MateInput{Kind: "limitDistance", RefA: ref(a, down), RefB: ref(b, down), Flip: true, Alignment: "aligned"}, 5, 40)
}

func checkTravel(t *testing.T, snap Snapshot, value float64, status cad.LimitStatus) MateView {
	t.Helper()
	if snap.Assembly == nil || len(snap.Assembly.Mates) == 0 {
		t.Fatal("no mates")
	}
	m := snap.Assembly.Mates[len(snap.Assembly.Mates)-1]
	r := m.Limit
	if r == nil || m.Error != "" || r.Status != status || math.Abs(r.Value-value) > 1e-5 || math.Abs(r.ToLower+r.ToUpper-(m.Max-m.Min)) > 1e-8 {
		t.Fatalf("expected %s at %.7g, mate=%s, error=%s readout=%+v", status, value, m.Name, m.Error, r)
	}
	return m
}

func TestLimitedSlideCommandsAndUndo(t *testing.T) {
	s, id, in := limitFixture(t, false)
	before := s.State()
	prev, err := s.PreviewMate(mateBounds(in, 0, 15))
	if err != nil {
		t.Fatal(err)
	}
	checkTravel(t, prev, 15, cad.LimitStatusUpper)
	if s.State().Revision != before.Revision || len(s.State().Assembly.Mates) != 1 {
		t.Fatal("preview mutated")
	}
	snap, err := s.AddMate(in)
	if err != nil {
		t.Fatal(err)
	}
	m := checkTravel(t, snap, 20, cad.LimitStatusInside)
	if m.Limit.Unit != "mm" || m.Limit.ToLower != 15 || m.Limit.ToUpper != 20 || findComp(t, snap, id).RemainingDOF != 1 {
		t.Fatal(m)
	}
	for _, move := range []struct {
		delta, value float64
		status       cad.LimitStatus
	}{{-60, 5, cad.LimitStatusLower}, {15, 20, cad.LimitStatusInside}, {40, 40, cad.LimitStatusUpper}} {
		snap, err = s.MoveComponentDelta(id, 0, 0, move.delta)
		if err != nil {
			t.Fatal(err)
		}
		checkTravel(t, snap, move.value, move.status)
		if findComp(t, snap, id).RemainingDOF != 1 {
			t.Fatal("boundary locked")
		}
	}
	checkTravel(t, s.Undo(), 20, cad.LimitStatusInside)
	checkTravel(t, s.Redo(), 40, cad.LimitStatusUpper)
	s.BeginComponentDrag(id)
	if _, err = s.UpdateMate(m.ID, in); err == nil {
		t.Fatal("edited during drag")
	}
	for _, z := range []float64{10, 0, -50} {
		snap, err = s.DragComponent(id, cad.V3(0, 0, z), nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	checkTravel(t, snap, 5, cad.LimitStatusLower)
	checkTravel(t, s.EndComponentDrag(false), 40, cad.LimitStatusUpper)
	s.BeginComponentDrag(id)
	if _, err = s.DragComponent(id, cad.V3(0, 0, -10), nil); err != nil {
		t.Fatal(err)
	}
	checkTravel(t, s.EndComponentDrag(true), 5, cad.LimitStatusLower)
	checkTravel(t, s.Undo(), 40, cad.LimitStatusUpper)
	snap, err = s.UpdateMate(m.ID, mateBounds(in, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	checkTravel(t, snap, 0, cad.LimitStatusLocked)
	if findComp(t, snap, id).RemainingDOF != 0 {
		t.Fatal("zero lock did not consume DOF")
	}
	snap, err = s.ToggleMateSuppress(m.ID)
	if err != nil || snap.Assembly.Mates[1].Limit != nil {
		t.Fatal(err)
	}
	if _, err = s.MoveComponentDelta(id, 0, 0, 24); err != nil {
		t.Fatal(err)
	}
	snap, err = s.ToggleMateSuppress(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkTravel(t, snap, 0, cad.LimitStatusLocked)
	snap, err = s.UpdateMate(m.ID, MateInput{Kind: "distance", Value: 14, Flip: true, Alignment: "aligned"})
	if err != nil || snap.Assembly.Mates[1].Limit != nil || math.Abs(findComp(t, snap, id).Pose.Pos.Z-14) > 1e-5 {
		t.Fatal("change kind", err)
	}
	checkTravel(t, s.Undo(), 0, cad.LimitStatusLocked)
}

func TestLimitedHingeMotionConflictAndStorage(t *testing.T) {
	s, id, in := limitFixture(t, true)
	snap, err := s.AddMate(in)
	if err != nil {
		t.Fatal(err)
	}
	m := checkTravel(t, snap, 35, cad.LimitStatusInside)
	if m.Limit.Unit != "deg" {
		t.Fatal(m)
	}
	for _, rot := range []struct {
		delta, value float64
		status       cad.LimitStatus
	}{{-90, 15, cad.LimitStatusLower}, {270, 110, cad.LimitStatusUpper}, {-20, 90, cad.LimitStatusInside}} {
		snap, err = s.RotateComponentDelta(id, 0, 0, rot.delta)
		if err != nil {
			t.Fatal(err)
		}
		checkTravel(t, snap, rot.value, rot.status)
		if findComp(t, snap, id).Pose.TransformDir(cad.V3(1, 0, 0)).Y <= 0 {
			t.Fatal("crossed forbidden branch")
		}
	}
	rev := snap.Revision
	badRef := in
	badRef.RefB.TopoID = "no-face"
	same := in
	same.RefB = same.RefA
	missing := in
	missing.Min = nil
	stale := in
	stale.DocID = snap.DocID
	stale.Revision = rev - 1
	for _, bad := range []MateInput{badRef, same, missing, stale, mateBounds(in, -1, 12), mateBounds(in, 0, 181), mateBounds(in, 60, 45)} {
		bad.EditID = m.ID
		if _, err := s.PreviewMate(bad); err == nil {
			t.Fatal("bad preview", bad)
		}
		if _, err := s.UpdateMate(m.ID, bad); err == nil {
			t.Fatal("bad update", bad)
		}
		if s.State().Revision != rev {
			t.Fatal("failed edit committed")
		}
	}
	if _, err = s.AddMate(mateBounds(in, 130, 150)); err == nil || s.State().Revision != rev {
		t.Fatal("conflicting limits committed")
	}
	checkTravel(t, s.Undo(), 110, cad.LimitStatusUpper)
	checkTravel(t, s.Redo(), 90, cad.LimitStatusInside)
	path := filepath.Join(t.TempDir(), "hinge.osa")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	snap, err = newSolid().OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	checkTravel(t, snap, 90, cad.LimitStatusInside)
}

func TestPositionLimitPreviewAndRelease(t *testing.T) {
	for _, hinge := range []bool{false, true} {
		s, id, in := limitFixture(t, hinge)
		before, err := s.AddMate(in)
		if err != nil {
			t.Fatal(err)
		}
		mid := before.Created
		rev := before.Revision
		initial := before.Assembly.Mates[len(before.Assembly.Mates)-1].Limit.Value
		for _, target := range []float64{*in.Max, *in.Min, initial, *in.Max} {
			snap, err := s.PreviewMateDrive(mid, "position", target, before.DocID, rev)
			if err != nil {
				t.Fatal(err)
			}
			r := snap.Assembly.Mates[len(snap.Assembly.Mates)-1].Limit
			if r == nil || math.Abs(r.Value-target) > 1e-5 || r.Min != *in.Min || r.Max != *in.Max || s.State().Revision != rev {
				t.Fatalf("preview at %g: %+v", target, r)
			}
			checkTravel(t, s.State(), initial, cad.LimitStatusInside)
		}
		snap, err := s.DriveMate(mid, "position", *in.Max, before.DocID, rev)
		if err != nil {
			t.Fatal(err)
		}
		checkTravel(t, snap, *in.Max, cad.LimitStatusUpper)
		if findComp(t, snap, id).RemainingDOF != 1 {
			t.Fatal("locked by position")
		}
		if _, err = s.DriveMate(mid, "position", initial, before.DocID, rev); err == nil {
			t.Fatal("stale position accepted")
		}
		if _, err = s.DriveMate(mid, "position", *in.Max+1, before.DocID, snap.Revision); err == nil {
			t.Fatal("out of range accepted")
		}
		if _, err = s.DriveMate(mid, "position", *in.Max, before.DocID, snap.Revision); err != nil || s.State().Revision != snap.Revision {
			t.Fatal("no-op added to undo", err)
		}
		checkTravel(t, s.Undo(), initial, cad.LimitStatusInside)
		checkTravel(t, s.Redo(), *in.Max, cad.LimitStatusUpper)
	}
}
