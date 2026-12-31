package main

import (
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestRefPlanePreviewBatchAndEdit(t *testing.T) {
	s := newSolid()
	point := datumCommit(t, s, cad.DatumInput{Kind: "xyz", Name: "支点", Pos: cad.V3(4, -3, 12)})
	state := s.State()
	tab := s.ws.activeTab()
	in := RefPlaneInput{Kind: "offset", Name: "节距", Base: "Front", PointIDs: []string{point.ID}, Offset: 2, Count: 3, Flip: true}
	unchangedSketch(t, s, func() {
		rows, err := s.PreviewRefPlane(in, state.DocID, state.Revision)
		if err != nil || len(rows) != 3 {
			t.Fatal(rows, err)
		}
		for i, p := range rows {
			if p.ID != "" || p.Origin != cad.V3(0, 0, float64(10-i*2)) || p.Input == nil || !p.Input.Flip || !slices.Equal(p.Input.PointIDs, in.PointIDs) {
				t.Fatal("preview should neither allocate IDs nor move the plane within its support", p)
			}
		}
		rows[1].Input.PointIDs[0] = "other"
		if in.PointIDs[0] != point.ID {
			t.Fatal("preview retained mutable references")
		}
		for _, bad := range []RefPlaneInput{
			{Count: -1}, {Count: 11}, {Count: 2}, {Kind: "angle", Angle: 15, Count: 2},
			{Kind: "angle", SecondID: "missing", Angle: 60}, {Kind: "angle", AxisRef: &cad.EdgeRef{TopoID: "no-edge", B: cad.V3(10, 0, 0)}},
			{Kind: "offset", Base: "Front", BaseFace: &cad.FaceRef{Normal: cad.V3(0, 1, 0)}},
			{Kind: "threePoint", PointIDs: []string{point.ID, "no", point.ID}},
			{Kind: "offset", Base: "missing"}, {Kind: "midplane", Base: "Top", SecondID: "Top"},
			{Kind: "normal", Normal: cad.V3(0, 0, 0)}, {Kind: "normal", Normal: cad.V3(0, 0, 1), Origin: cad.V3(math.NaN(), 0, 1)},
			{Kind: "threePoint", Points: []cad.Vec3{{}, cad.V3(1, 0, 0), cad.V3(2, 0, 0)}},
			{Kind: "threePoint", Points: []cad.Vec3{{}, cad.V3(1, 0, 0), cad.V3(0, 1, 0)}, PointIDs: []string{point.ID}},
			{Kind: "offset", Offset: math.MaxFloat64, Count: 3}, {Kind: "angle", Angle: math.Inf(1)},
		} {
			if _, err := s.PreviewRefPlane(bad, state.DocID, state.Revision); err == nil {
				t.Fatal("preview accepted", bad)
			}
			if _, err := s.ApplyRefPlane(bad, state.DocID, state.Revision); err == nil {
				t.Fatal("accepted", bad)
			}
		}
	})
	changes := len(tab.undo)
	result, err := s.ApplyRefPlane(in, state.DocID, state.Revision)
	if err != nil || len(result.RefPlanes) != 3 || len(tab.undo) != changes+1 || result.Created != result.RefPlanes[2].ID {
		t.Fatal(err, result.Created)
	}
	for i, p := range result.RefPlanes {
		if p.ID == "" || p.Input == nil || p.Input.ID != p.ID || p.Input.Offset != float64(2*i+2) || p.Origin.Z != float64(10-2*i) || p.Name != []string{"节距 1", "节距 2", "节距 3"}[i] {
			t.Fatal(p)
		}
	}
	in.PointIDs[0] = "leak"
	result.RefPlanes[0].Input.PointIDs[0] = "leak"
	if s.State().RefPlanes[0].Input.PointIDs[0] != point.ID {
		t.Fatal("mutable input or output leaked to document")
	}
	if got := s.Undo(); len(got.RefPlanes) != 0 || len(got.Datums) != 1 {
		t.Fatal("undo did not remove one set")
	}
	restored := s.Redo()
	p := restored.RefPlanes[1]
	if p.Origin.Z != 8 || p.ID != result.RefPlanes[1].ID {
		t.Fatal(p)
	}
	edit := *p.Input
	edit.Offset = 1
	unchangedSketch(t, s, func() {
		if _, err := s.ApplyRefPlane(edit, state.DocID, state.Revision); err == nil {
			t.Fatal("stale revision")
		}
		if _, err := s.PreviewRefPlane(edit, state.DocID+"x", restored.Revision); err == nil {
			t.Fatal("stale doc")
		}
		if _, err := s.AddRefPlane(edit); err == nil {
			t.Fatal("edit via creation binding")
		}
		rows, err := s.PreviewRefPlane(edit, restored.DocID, restored.Revision)
		if err != nil || len(rows) != 1 || rows[0].ID != p.ID || rows[0].Origin.Z != 11 {
			t.Fatal(rows, err)
		}
	})
	edited, err := s.ApplyRefPlane(edit, restored.DocID, restored.Revision)
	if err != nil || edited.RefPlanes[1].Origin.Z != 11 || len(edited.RefPlanes) != 3 || edited.RefPlanes[1].ID != p.ID {
		t.Fatal(err, edited.RefPlanes)
	}
	if s.Undo().RefPlanes[1].Origin.Z != 8 {
		t.Fatal("failed to undo plane edit")
	}
}

func TestRefPlaneDistanceBisectorAndLegacy(t *testing.T) {
	s := newSolid()
	p, err := s.AddRefPlane(RefPlaneInput{Kind: "normal", Origin: cad.V3(6, -100, 10), Normal: cad.V3(1, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.AddRefPlane(RefPlaneInput{Kind: "midplane", Base: "Front", SecondID: p.Created})
	if err != nil {
		t.Fatal(err)
	}
	pl := r.RefPlanes[1]
	for _, pt := range []cad.Vec3{pl.Origin, pl.Origin.Add(pl.XDir.Scale(15)), pl.Origin.Sub(pl.YDir.Scale(6))} {
		if math.Abs(pt.X-6+pt.Z) > 1e-9 {
			t.Fatalf("unequal signed distances at %v", pt)
		}
	}
	d := s.ws.activeTab().partDoc
	if !d.RefPlanes[1].Bisect {
		t.Fatal("missing bisector rule")
	}
	d.RefPlanes[1].Bisect = false
	if b := d.Rebuild(); len(b.PlaneErrors) != 0 || d.RefPlanes[1].Plane.Origin != cad.V3(3, -50, 5) {
		t.Fatal("legacy midplane moved", d.RefPlanes[1], b.PlaneErrors)
	}
}

func TestCollinearDatumEditFailsBeforePlanePreview(t *testing.T) {
	s := newSolid()
	var ids []string
	for _, p := range []cad.Vec3{{}, cad.V3(10, 0, 0), cad.V3(0, 10, 0)} {
		v := datumCommit(t, s, cad.DatumInput{Kind: "xyz", Pos: p})
		ids = append(ids, v.ID)
	}
	r, err := s.AddRefPlane(RefPlaneInput{PointIDs: ids, Kind: "threePoint"})
	if err != nil {
		t.Fatal(err)
	}
	unchangedSketch(t, s, func() {
		next := cad.DatumInput{ID: ids[2], Kind: "xyz", Pos: cad.V3(-5, 0, 0)}
		if _, err := s.PreviewDatum(next, r.DocID, r.Revision); err == nil {
			t.Fatal("accepted collinear preview")
		}
		if _, err := s.ApplyDatum(next, r.DocID, r.Revision); err == nil {
			t.Fatal("accepted collinear edit")
		}
	})
	v := datumCommit(t, s, cad.DatumInput{ID: ids[2], Kind: "xyz", Pos: cad.V3(-5, 0, 7)})
	if v.Pos.Z != 7 || s.State().RefPlanes[0].YDir != cad.V3(0, 0, 1) {
		t.Fatal("new plane direction missing")
	}
}

func TestRefPlaneStableLookupAndRename(t *testing.T) {
	s := newSolid()
	for i := 1; i <= 2; i++ {
		if _, err := s.AddRefPlane(RefPlaneInput{Kind: "offset", Name: "定位", Base: "Front", Offset: float64(i * 10)}); err != nil {
			t.Fatal(err)
		}
	}
	before := s.State()
	a, b := before.RefPlanes[0].ID, before.RefPlanes[1].ID
	for _, ambiguous := range []string{"定位", "no such plane"} {
		if _, err := s.BeginSketch(ambiguous); err == nil || s.State().Revision != before.Revision {
			t.Fatal("guessed sketch support", ambiguous)
		}
	}
	// The display name of another plane cannot steal a persistent ID.
	if _, err := s.RenameItem("refPlane", a, b); err != nil {
		t.Fatal(err)
	}
	st, err := s.BeginSketch(b)
	if err != nil || st.Sketch.SupportRef.ID != b || st.Sketch.Plane.Origin.Z != 20 {
		t.Fatal(err, st.Sketch)
	}
	if _, err = s.AddEntity(EntityInput{Kind: "circle", Radius: 4, Pts: []cad.Vec2{{}}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	st, err = s.RenameItem("refPlane", b, "Plate")
	if err != nil || st.Sketches[0].Support != "Plate" || st.Sketches[0].SupportRef.ID != b || st.RefPlanes[0].Name != b {
		t.Fatal(st.Sketches, st.RefPlanes, err)
	}
	params := *st.RefPlanes[1].Input
	params.Name, params.Offset = "Ceiling", 22
	st, err = s.ApplyRefPlane(params, st.DocID, st.Revision)
	if err != nil || st.Sketches[0].Support != "Ceiling" || st.Sketches[0].Plane.Origin.Z != 22 {
		t.Fatal(err, st.Sketches)
	}
	if undo := s.Undo(); undo.Sketches[0].Support != "Plate" || undo.Sketches[0].Plane.Origin.Z != 20 {
		t.Fatal(undo.Sketches)
	}
	if _, err = s.RenameItem("refPlane", a, "Front"); err != nil {
		t.Fatal(err)
	}
	st, err = s.BeginSketch("Front")
	if err != nil || st.Sketch.SupportRef.Kind != "standard" || st.Sketch.Plane.Origin.Z != 0 {
		t.Fatal(st.Sketch, err)
	}
	s.CancelSketch()
	st, err = s.BeginSketchOnPlane(SketchSupportInput{Kind: "refPlane", ID: a})
	if err != nil || st.Sketch.SupportRef.ID != a || st.Sketch.Plane.Origin.Z != 10 {
		t.Fatal(st.Sketch, err)
	}
}

func TestRefAxisStableLookup(t *testing.T) {
	s := newSolid()
	for range 2 {
		if _, err := s.AddRefAxis(RefAxisInput{Kind: "twoPlane", Name: "Datum", Plane1: "Front", Plane2: "Top"}); err != nil {
			t.Fatal(err)
		}
	}
	axes := s.State().RefAxes
	if _, err := s.RenameItem("refAxis", "Datum", "Ambiguous"); err == nil {
		t.Fatal("silently renamed first matching axis")
	}
	if _, err := s.RenameItem("refAxis", axes[0].ID, axes[1].ID); err != nil {
		t.Fatal(err)
	}
	st := s.SetVisible("refAxis", axes[1].ID, false)
	if st.RefAxes[0].Hidden || !st.RefAxes[1].Hidden {
		t.Fatal(st.RefAxes)
	}
	if undo := s.Undo(); undo.RefAxes[0].Hidden || undo.RefAxes[1].Hidden {
		t.Fatal(undo.RefAxes)
	}
}
