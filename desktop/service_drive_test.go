package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func pairAssembly(t *testing.T, first, second string, offset cad.Vec3) (*Solid, Snapshot, string, string) {
	t.Helper()
	s := newSolid()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	a, err := s.InsertComponent(InsertComponentInput{PresetKind: first})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ToggleComponentFixed(a.Created); err != nil {
		t.Fatal(err)
	}
	b, err := s.InsertComponent(InsertComponentInput{PresetKind: second, Pos: offset, HasPos: true})
	if err != nil {
		t.Fatal(err)
	}
	return s, b, a.Created, b.Created
}

func cylinderFace(t *testing.T, snap Snapshot, id string, r float64) cad.MateRef {
	t.Helper()
	for _, b := range findComp(t, snap, id).Bodies {
		for _, f := range b.FaceGroups {
			if f.TopoID != "" && !f.Planar && math.Abs(f.Radius-r) < .001 {
				return cad.MateRef{ComponentID: id, RefKind: "face", TopoID: cad.TopoID(f.TopoID)}
			}
		}
	}
	t.Fatalf("missing cylinder %s radius %g", id, r)
	return cad.MateRef{}
}

func driveFixture(t *testing.T) (*Solid, Snapshot, MateInput) {
	t.Helper()
	s, p, a, b := pairAssembly(t, "shaft", "collar", cad.V3(30, 0, 0))
	in := MateInput{Kind: "gear", Value: .5, RefA: cylinderFace(t, p, a, 10), RefB: cylinderFace(t, p, b, 18)}
	return s, p, in
}

func assertServiceDrive(t *testing.T, snap Snapshot, angA, angB, travel float64) {
	t.Helper()
	for _, m := range snap.Assembly.Mates {
		if m.Drive != nil {
			if math.Abs(m.Drive.AngleA-angA) > 1e-4 || math.Abs(m.Drive.AngleB-angB) > 1e-4 || math.Abs(m.Drive.Travel-travel) > 1e-5 {
				t.Fatalf("drive %s: %+v want %v %v %v", m.Name, m.Drive, angA, angB, travel)
			}
			return
		}
	}
	t.Fatalf("missing drive in mates %+v", snap.Assembly.Mates)
}

func TestDriveServiceTrialUndoAndRestore(t *testing.T) {
	s, initial, in := driveFixture(t)
	preview, err := s.PreviewMate(in)
	if err != nil || s.State().Revision != initial.Revision || len(s.State().Assembly.Mates) != 0 {
		t.Fatal("preview changed assembly", err)
	}
	assertServiceDrive(t, preview, 0, 0, 0)
	added, err := s.AddMate(in)
	if err != nil || added.Created == "" {
		t.Fatal("gear", err)
	}
	id := added.Created
	assertServiceDrive(t, added, 0, 0, 0)
	p, err := s.PreviewMateDrive(id, "A", 1170, added.DocID, added.Revision)
	if err != nil || s.State().Revision != added.Revision {
		t.Fatal("drive preview", err)
	}
	assertServiceDrive(t, p, 1170, -585, 0)
	assertServiceDrive(t, s.State(), 0, 0, 0)
	after, err := s.DriveMate(id, "A", 1170, added.DocID, added.Revision)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, after, 1170, -585, 0)
	if _, err = s.DriveMate(id, "B", 1, added.DocID, added.Revision); err == nil {
		t.Fatal("stale drive accepted")
	}
	assertServiceDrive(t, s.Undo(), 0, 0, 0)
	assertServiceDrive(t, s.Redo(), 1170, -585, 0)
	path := filepath.Join(t.TempDir(), "pair.osa")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	snap, err := other.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, snap, 1170, -585, 0)
	snap, err = other.DriveMate(id, "B", 45, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, snap, 1080, -540, 0)
	in.Value = 2
	snap, err = s.UpdateMate(id, in)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, snap, 0, 0, 0)
	if _, err = s.FlipMateAlignment(id); err != nil {
		t.Fatal(err)
	}
	snap, err = s.DriveMate(id, "A", -60, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, snap, -60, -120, 0)
}

func TestDriveServiceInvalidAndSuppressed(t *testing.T) {
	s, initial, in := driveFixture(t)
	for _, kind := range []string{"gear", "screw", "rack"} {
		bad := in
		bad.Kind = kind
		if kind == "gear" {
			bad.Value = 0
		}
		if _, err := s.PreviewMate(bad); err == nil {
			t.Fatal("invalid preview", kind)
		}
		if _, err := s.AddMate(bad); err == nil || s.State().Revision != initial.Revision {
			t.Fatal("invalid mate added", kind)
		}
	}
	added, err := s.AddMate(in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RotateComponentDelta(in.RefA.ComponentID, 45, 0, 0); err == nil || s.State().Revision != added.Revision {
		t.Fatal("accepted shaft tilt")
	}
	if _, err = s.ToggleComponentFixed(in.RefB.ComponentID); err != nil {
		t.Fatal(err)
	}
	before := s.State()
	if _, err = s.DriveMate(added.Created, "A", 45, "", 0); err == nil || before.Revision != s.State().Revision {
		t.Fatal("fixed follower")
	}
	s.Undo()
	if _, err = s.ToggleMateSuppress(added.Created); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DriveMate(added.Created, "A", 45, "", 0); err == nil {
		t.Fatal("suppressed drive")
	}
	assertServiceDrive(t, s.Undo(), 0, 0, 0)
}

func TestDriveScrewRackWithRealParts(t *testing.T) {
	for _, kind := range []string{"rack", "screw"} {
		offset := cad.V3(0, 0, 20)
		second := "collar"
		if kind == "rack" {
			offset = cad.V3(0, 35, 0)
			second = "block"
		}
		s, initial, a, b := pairAssembly(t, "shaft", second, offset)
		in := MateInput{Kind: kind, Value: 6, RefA: cylinderFace(t, initial, a, 10)}
		if kind == "rack" {
			in.RefB = cad.MateRef{ComponentID: b, RefKind: "axis", LocalAxis: cad.V3(1, 0, 0)}
		} else {
			in.RefB = cylinderFace(t, initial, b, 10)
		}
		added, err := s.AddMate(in)
		if err != nil {
			t.Fatal(kind, err)
		}
		moved, err := s.DriveMate(added.Created, "A", 450, "", 0)
		if err != nil {
			t.Fatal(kind, err)
		}
		if kind == "rack" {
			assertServiceDrive(t, moved, 450, 0, 7.5)
		} else {
			assertServiceDrive(t, moved, 450, 0, -7.5)
		}
	}
}

func TestPortableTransmission(t *testing.T) {
	s := newSolid()
	snap, err := s.OpenPath("testdata/r5/gear-pair.osa")
	if err != nil || snap.Assembly == nil || snap.Assembly.TotalDOF != 1 || len(snap.Assembly.Mates) != 5 {
		t.Fatal("预置齿轮装配应只剩一个转动自由度", err)
	}
	assertServiceDrive(t, snap, 0, 0, 0)
	id := snap.Assembly.Mates[4].ID
	preview, err := s.PreviewMateDrive(id, "A", 450, snap.DocID, snap.Revision)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, preview, 450, -225, 0)
	assertServiceDrive(t, s.State(), 0, 0, 0)
	for _, angle := range []float64{3, 6, 9, 120, 450} {
		prev := s.State().Assembly.Mates[4].Drive.AngleA
		next, err := s.DriveMate(id, "A", angle-prev, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		assertServiceDrive(t, next, angle, -.5*angle, 0)
		if next.Assembly.TotalDOF != 1 {
			t.Fatalf("转动 %g° 后自由度变化", angle)
		}
		check, err := s.DetectInterference(false)
		if err != nil || check.HasInterference {
			t.Fatalf("%g° 干涉检查失败 %v", angle, err)
		}
	}
	dir := t.TempDir()
	if err = s.ExportPath("stl", filepath.Join(dir, "pair.stl")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateDrawingFromDoc(snap.DocID, "A3", true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "齿轮传动.osdrw")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	drawing, err := cad.UnmarshalDrawing(raw)
	if err != nil || drawing.Version != 5 {
		t.Fatal("装配图版本", err)
	}
	asm := drawing.Sheets[0].Views[0].EmbeddedAssembly
	if asm == nil || asm.Mate(id) == nil || asm.Mate(id).Motion == nil || math.Abs(asm.Mate(id).Motion.AngleB+225*math.Pi/180) > 1e-6 {
		t.Fatal("图纸未携带最新的多圈传动位置")
	}
	if _, err = newSolid().OpenPath(path); err != nil {
		t.Fatal(err)
	}
}

func TestDriveDragRejectsTiltAndCancel(t *testing.T) {
	s, _, in := driveFixture(t)
	added, err := s.AddMate(in)
	if err != nil {
		t.Fatal(err)
	}
	id := in.RefA.ComponentID
	s.BeginComponentDrag(id)
	rot := cad.QuatFromAxisAngle(cad.V3(1, 0, 0), math.Pi/4)
	if _, err = s.DragComponent(id, cad.V3(0, 0, 0), &rot); err == nil || s.State().Revision != added.Revision {
		t.Fatal("倾斜旋转轴不应破坏装配")
	}
	assertServiceDrive(t, s.State(), 0, 0, 0)
	if _, err = s.PreviewMateDrive(added.Created, "A", 60, "", 0); err == nil {
		t.Fatal("拖动中不应同时开始驱动")
	}
	rot = cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi/4)
	next, err := s.DragComponent(id, cad.V3(0, 0, 0), &rot)
	if err != nil {
		t.Fatal(err)
	}
	if drive := next.Assembly.Mates[0].Drive; drive == nil || math.Abs(drive.AngleA) < 1 || math.Abs(drive.AngleA+2*drive.AngleB) > 1e-4 {
		t.Fatal("绕轴拖动", drive)
	}
	assertServiceDrive(t, s.EndComponentDrag(false), 0, 0, 0)
}
