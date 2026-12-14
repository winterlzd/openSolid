package main

import (
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSidePlaneProjectionAndPersistence(t *testing.T) {
	for _, gb := range []bool{false, true} {
		s := newSolid()
		s.SetGBViews(gb)
		want, dir := "Right", 1.0
		if gb {
			want, dir = "Left", -1
		}
		if s.ws.sidePlane() != want {
			t.Fatalf("wrong preference, got %q", s.ws.sidePlane())
		}
		start, err := s.BeginSketch(s.ws.sidePlane())
		if err != nil {
			t.Fatal(err)
		}
		sk := s.ws.activeTab().partDoc.Sketch(start.Sketch.ID)
		if sk.SupportRef.ID != want || sk.Plane.Normal() != cad.V3(dir, 0, 0) || sk.Plane.ToWorld(cad.V2(3, 7)) != cad.V3(0, 7, -3*dir) {
			t.Fatal("wrong basis", sk.Plane, sk.SupportRef)
		}
		if _, err = s.AddRectangle(cad.V2(3, 7), cad.V2(8, 11)); err != nil {
			t.Fatal(err)
		}
		if _, err = s.FinishSketch(); err != nil {
			t.Fatal(err)
		}
		if _, err = s.AddFeature(FeatureInput{Kind: "extrude", Op: "boss", SketchID: sk.ID, Depth: 14}); err != nil {
			t.Fatal(err)
		}
		s.SetGBViews(!gb)
		tab := s.ws.activeTab()
		raw, _ := tab.partDoc.Marshal()
		clone, err := cad.UnmarshalDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		build := clone.Rebuild()
		if len(build.Bodies) != 1 || clone.Sketch(sk.ID).SupportRef.ID != want {
			t.Fatal("data changed on reload")
		}
		low, high := build.Bodies[0].Bounds()
		if low != cad.V3(min(0, dir*14), 7, min(-3*dir, -8*dir)) || high != cad.V3(max(0, dir*14), 11, max(-3*dir, -8*dir)) {
			t.Fatalf("wrong extrusion for %s: %v %v", want, low, high)
		}
	}
}

func TestNewSheetsFollowViewPreferenceWithoutChangingSavedSheets(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 13)
	id := s.State().DocID
	assertSheet := func(drw *DrawingSheetView, method, side string) {
		t.Helper()
		if drw.ProjectionMethod != method || drw.TitleBlock.ProjectionMethod != method || len(drw.Views) < 3 {
			t.Fatalf("sheet %s, title %s, views %d", drw.ProjectionMethod, drw.TitleBlock.ProjectionMethod, len(drw.Views))
		}
		front, top, lat := drw.Views[0].View, drw.Views[1].View, drw.Views[2].View
		if lat.Orientation != side || top.Orientation != "top" || front.Orientation != "front" || lat.Pos.X <= front.Pos.X ||
			(top.Pos.Y > front.Pos.Y) != (side == "right") {
			t.Fatalf("wrong %s layout: %s %v %v %v", method, lat.Orientation, front.Pos, top.Pos, lat.Pos)
		}
	}
	old, err := s.CreateDrawingFromDoc(id, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	assertSheet(old.Drawing, "thirdAngle", "right")
	s.SetGBViews(true)
	if s.State().Revision != old.Revision {
		t.Fatal("preference marked drawing dirty")
	}
	assertSheet(s.State().Drawing, "thirdAngle", "right")
	if _, err = s.AddDrawingSheet("", "A3", "", 1); err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateStandard3Views(id, false)
	if err != nil {
		t.Fatal(err)
	}
	assertSheet(second.Drawing, "firstAngle", "left")
	s.SetGBViews(false)
	assertSheet(s.State().Drawing, "firstAngle", "left")
	prev, err := s.SwitchDrawingSheet(old.Drawing.ActiveSheetID)
	if err != nil {
		t.Fatal(err)
	}
	assertSheet(prev.Drawing, "thirdAngle", "right")
}

func TestPlaneUndoRestoresSavedBytes(t *testing.T) {
	for _, side := range []string{"Front", "Top", "Right", "Left", "Tilted"} {
		t.Run(side, func(t *testing.T) {
			s := newSolid()
			var err error
			if side == "Tilted" {
				_, err = s.BeginSketchOnFace(cad.V3(2, 6, 7), cad.V3(1, -2, 4))
			} else {
				_, err = s.BeginSketch(side)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := s.SavePath(filepath.Join(t.TempDir(), "base.osd")); err != nil {
				t.Fatal(err)
			}
			tab := s.ws.activeTab()
			for i := 0; i < 3; i++ {
				if _, err := s.AddRectangle(cad.V2(-4, 2), cad.V2(3, 6)); err != nil || !tab.dirty {
					t.Fatalf("edit failed: %v", err)
				}
				s.Undo()
				cur, _ := tab.marshalDoc()
				if tab.dirty || string(cur) != tab.savedJSON {
					t.Fatalf("original sketch changed on undo #%d", i)
				}
			}
		})
	}
}
