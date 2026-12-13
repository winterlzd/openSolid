package main

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSolidRefPointAndRefCSYSServiceRPC(t *testing.T) {
	s := newSolid()
	// Create a 40x20x10 box on Front plane.
	snap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatalf("BeginSketch: %v", err)
	}
	skID := snap.SketchID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(40, 20)); err != nil {
		t.Fatalf("AddRectangle: %v", err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatalf("FinishSketch: %v", err)
	}
	snap, err = s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skID, Op: "boss", Depth: 10})
	if err != nil {
		t.Fatalf("AddFeature: %v", err)
	}
	featID := snap.Features[0].ID
	topFaceID := featID + ":cap_top"

	// 1. Preview & Create RefPoint (face_center)
	prevPt := s.PreviewRefPoint(RefPointInput{Kind: "face_center", FaceID: topFaceID})
	if !prevPt.Valid || math.Abs(prevPt.Pos.X-20) > 1e-3 || math.Abs(prevPt.Pos.Y-10) > 1e-3 || math.Abs(prevPt.Pos.Z-10) > 1e-3 {
		t.Fatalf("PreviewRefPoint unexpected: %+v", prevPt)
	}
	snap, err = s.AddRefPoint(RefPointInput{Name: "顶面中心", Kind: "face_center", FaceID: topFaceID})
	if err != nil || len(snap.RefPoints) != 1 {
		t.Fatalf("AddRefPoint failed: err=%v pts=%+v", err, snap.RefPoints)
	}
	ptID := snap.Created

	// 2. Preview & Create RefCSYS anchored at ptID with 90° Z rotation
	prevCS := s.PreviewRefCSYS(RefCSYSInput{
		OriginKind:  "refPoint",
		OriginRefID: ptID,
		XAxisKind:   "vector",
		XAxisVec:    cad.V3(0, 1, 0),
		YAxisKind:   "vector",
		YAxisVec:    cad.V3(-1, 0, 0),
	})
	if !prevCS.Valid || math.Abs(prevCS.Origin.Z-10) > 1e-3 || math.Abs(prevCS.ZAxis.Z-1) > 1e-6 {
		t.Fatalf("PreviewRefCSYS unexpected: %+v", prevCS)
	}
	snap, err = s.AddRefCSYS(RefCSYSInput{
		Name:        "装配坐标系",
		OriginKind:  "refPoint",
		OriginRefID: ptID,
		XAxisKind:   "vector",
		XAxisVec:    cad.V3(0, 1, 0),
		YAxisKind:   "vector",
		YAxisVec:    cad.V3(-1, 0, 0),
	})
	if err != nil || len(snap.RefCSYS) != 1 {
		t.Fatalf("AddRefCSYS failed: err=%v csys=%+v", err, snap.RefCSYS)
	}
	csID := snap.Created

	// 3. MassPropertiesInCSYS & MeasureInCSYS
	mp := s.MassPropertiesInCSYS(1000, csID)
	if mp.Error != "" || mp.CSYSID != csID {
		t.Fatalf("MassPropertiesInCSYS failed: %+v", mp)
	}
	// Box COM is (20, 10, 5), csID origin is (20, 10, 10) -> local COM Z = -5!
	if math.Abs(mp.CenterOfMass.X) > 1e-3 || math.Abs(mp.CenterOfMass.Y) > 1e-3 || math.Abs(mp.CenterOfMass.Z+5) > 1e-3 {
		t.Fatalf("local COM unexpected: %+v", mp.CenterOfMass)
	}
	mRes, err := s.MeasureInCSYS([]MeasureRef{{Kind: "point", Point: cad.V3(20, 16, 10)}}, csID)
	if err != nil || math.Abs(mRes.Dx-6) > 1e-6 || math.Abs(mRes.Dy) > 1e-6 || math.Abs(mRes.Dz) > 1e-6 {
		t.Fatalf("MeasureInCSYS unexpected: %+v err=%v", mRes, err)
	}

	// 4. Visibility toggle & Rename
	snap = s.SetVisible("refPoint", ptID, false)
	if !snap.RefPoints[0].Hidden {
		t.Fatalf("SetVisible hide refPoint failed: %+v", snap.RefPoints[0])
	}
	snap = s.SetVisible("refCsys", csID, false)
	if !snap.RefCSYS[0].Hidden {
		t.Fatalf("SetVisible hide refCsys failed: %+v", snap.RefCSYS[0])
	}
	snap, err = s.RenameItem("refPoint", ptID, "新中心点")
	if err != nil || snap.RefPoints[0].Name != "新中心点" {
		t.Fatalf("RenameItem refPoint failed: err=%v %+v", err, snap.RefPoints)
	}
	snap, err = s.RenameItem("refCsys", csID, "新坐标系")
	if err != nil || snap.RefCSYS[0].Name != "新坐标系" {
		t.Fatalf("RenameItem refCsys failed: err=%v %+v", err, snap.RefCSYS)
	}

	// 5. UpdateRefPoint & UpdateRefCSYS
	snap, err = s.UpdateRefPoint(ptID, RefPointInput{Kind: "coords", Pos: cad.V3(1, 2, 3)})
	if err != nil || math.Abs(snap.RefPoints[0].Pos.X-1) > 1e-6 || math.Abs(snap.RefCSYS[0].Origin.X-1) > 1e-6 {
		t.Fatalf("UpdateRefPoint did not propagate to RefCSYS: err=%v pt=%+v cs=%+v", err, snap.RefPoints[0], snap.RefCSYS[0])
	}
	snap, err = s.UpdateRefCSYS(csID, RefCSYSInput{OriginKind: "coords", OriginPoint: cad.V3(9, 8, 7), FlipZ: true})
	if err != nil || math.Abs(snap.RefCSYS[0].Origin.X-9) > 1e-6 || math.Abs(snap.RefCSYS[0].ZAxis.Z+1) > 1e-6 {
		t.Fatalf("UpdateRefCSYS failed: err=%v cs=%+v", err, snap.RefCSYS[0])
	}

	// 6. Delete + Undo/Redo
	snap = s.DeleteRefCSYS(csID)
	if len(snap.RefCSYS) != 0 {
		t.Fatalf("DeleteRefCSYS failed: %+v", snap.RefCSYS)
	}
	snap = s.Undo()
	if len(snap.RefCSYS) != 1 {
		t.Fatalf("Undo DeleteRefCSYS failed: %+v", snap.RefCSYS)
	}
	snap = s.DeleteRefPoint(ptID)
	if len(snap.RefPoints) != 0 {
		t.Fatalf("DeleteRefPoint failed: %+v", snap.RefPoints)
	}
}
