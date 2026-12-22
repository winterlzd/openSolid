package exchange

import (
	"encoding/binary"
	"encoding/xml"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Deliberately non-monotonic IDs and two waiting sketches. The first cut
// consumes the newer sketch, the second goes back to the earlier one.
func swTrialIndex(t *testing.T) (*swFeatureIndex, *cad.Document) {
	t.Helper()
	var index struct {
		Items []swKeyword `xml:",any"`
	}
	if err := xml.Unmarshal([]byte(`<Keywords>
 <Extrusion id="33" Name="Body" Type="Boss-Extrude"><Dimension Name="D1">7.25</Dimension></Extrusion>
 <Extrusion id="21" Name="Cut A" DissectableChildren="13"/>
 <Extrusion id="42" Name="Cut B" DissectableChildren="27"/>
 <Sketch id="24" Name="Base"/><Sketch id="27" Name="A"/><Sketch id="13" Name="B"/>
 </Keywords>`), &index); err != nil {
		t.Fatal(err)
	}
	idx := &swFeatureIndex{items: index.Items, hits: map[*swKeyword]int{}}
	for _, i := range []int{3, 0, 4, 5, 1, 2} {
		k := &idx.items[i]
		idx.records = append(idx.records, swFeatureRecord{key: k})
		idx.hits[k]++
	}
	d := cad.NewDocument()
	addRectSketch(d, "Base", cad.PlaneXY(), -20, -12, 20, 12)
	addCircleSketch(d, "A", cad.PlaneXY(), -8, 0, 2)
	addCircleSketch(d, "B", cad.PlaneXY(), 7, 2, 3)
	for i, sk := range d.Sketches {
		sk.SolidWorks = &cad.SolidWorksSketch{ID: uint32(index.Items[3+i].ID)}
		sk.SupportRef = &cad.SupportRef{Kind: "standard", ID: "Front"}
	}
	return idx, d
}

func TestSWFeatureAssociations(t *testing.T) {
	idx, d := swTrialIndex(t)
	ref := &cad.BuildResult{Bodies: []*cad.Mesh{cad.BoxMesh(cad.V3(-20, -12, 0), cad.V3(20, 12, 7.25))}}
	part, steps, err := idx.candidate(d, ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 || steps[1].SourceID != 21 || steps[1].SketchSourceID != 13 || steps[2].SketchSourceID != 27 || part.Features[2].SketchID != d.Sketches[1].ID ||
		part.Features[0].Depth != 7.25 || !part.Features[2].Through || len(d.Features) != 0 || part.Sketches[0] == d.Sketches[0] {
		t.Fatal(steps)
	}
	for _, mutate := range []func(*swFeatureIndex){
		func(idx *swFeatureIndex) { idx.items[1].Children = "27" },
		func(idx *swFeatureIndex) { idx.items[1].Children = "" },
		func(idx *swFeatureIndex) { idx.items[1].Children = "13,27" },
		func(idx *swFeatureIndex) { idx.items[2].Children = "99" },
		func(idx *swFeatureIndex) { idx.hits[&idx.items[1]] = 2 },
		func(idx *swFeatureIndex) { idx.records = idx.records[:5] },
		func(idx *swFeatureIndex) { idx.items[2].XMLName.Local = "Loft" },
		func(idx *swFeatureIndex) { idx.items[0].Dims[0].Value = "12 cm" },
		func(idx *swFeatureIndex) { idx.items[0].Dims[0].Value = "1.1+4" },
		func(idx *swFeatureIndex) { idx.items[0].Dims[0].Value = "NaN" },
		func(idx *swFeatureIndex) { idx.items[0].Dims[0].Value = "-4" },
		func(idx *swFeatureIndex) { idx.items[0].Dims = append(idx.items[0].Dims, idx.items[0].Dims[0]) },
	} {
		idx, d := swTrialIndex(t)
		mutate(idx)
		if partial, _, err := idx.candidate(d, ref); err == nil || partial != nil || len(d.Features) > 0 {
			t.Fatal("accepted an incomplete, ambiguous or invalid history")
		}
	}
}

func TestSWPlaneEvidence(t *testing.T) {
	z := cad.V3(0, 0, 1)
	face := cad.FaceGroup{ID: "top", SurfaceKind: cad.SurfacePlane, Planar: true, Normal: z, Origin: z.Scale(12)}
	tess := &cad.Tessellation{FaceGroups: []cad.FaceGroup{face}}
	b := &cad.BuildResult{BodyTess: []*cad.Tessellation{tess}, Bodies: []*cad.Mesh{cad.BoxMesh(cad.V3(0, 0, -1), cad.V3(12, 9, 12))}}
	pl := cad.PlaneXY()
	data := make(swRecord, 23)
	binary.LittleEndian.PutUint64(data[3:], math.Float64bits(math.Nextafter(.012, 1)))
	if ref, err := swSupportFace(b, pl, data); err != nil || ref.TopoID != "top" {
		t.Fatal(ref, err)
	}
	if _, err := swSupportFace(b, pl, data[:9]); err == nil {
		t.Fatal("bound a plane with no depth evidence")
	}
	if _, _, err := swOneSide(b, pl, false); err == nil {
		t.Fatal("guessed a direction")
	}
	pl.Origin = z.Scale(12)
	if ref, err := swSupportFace(b, pl, nil); err != nil || ref.TopoID != "top" {
		t.Fatal(ref, err)
	}
	if rev, _, err := swOneSide(b, pl, true); err != nil || !rev {
		t.Fatal("attached direction", rev, err)
	}
	other := face
	other.ID = "same-plane"
	tess.FaceGroups = append(tess.FaceGroups, other)
	if _, err := swSupportFace(b, pl, nil); err == nil {
		t.Fatal("ambiguous face")
	}
	tess.FaceGroups = []cad.FaceGroup{face}
	tess.FaceGroups[0].Disconnected = true
	if _, err := swSupportFace(b, pl, nil); err == nil {
		t.Fatal("split face")
	}
}

func TestSWRejectEqualMassWrongHole(t *testing.T) {
	requireOCCT(t)
	idx, d := swTrialIndex(t)
	ref := &cad.BuildResult{Bodies: []*cad.Mesh{cad.BoxMesh(cad.V3(-20, -12, 0), cad.V3(20, 12, 7.25))}}
	sample, _, err := idx.candidate(d, ref)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := sample.ExactHistory(sample.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	d.Imported, err = RebuildPart(plan)
	if err != nil {
		t.Fatal(err)
	}
	d.Imported.Parasolid = &cad.ParasolidInfo{SketchesFound: 3, SketchesRecovered: 3, SketchStatus: "geometry"}
	d.Imported.Format = "sldprt"
	if ok, err := idx.reconstruct(d); err != nil || ok.Reconstruction == nil || ok.Imported != nil || !ok.RequireExact {
		t.Fatal("matching control", err)
	}
	d.Sketches[1].Entities[0].Pts[0].X += .1
	if bad, err := idx.reconstruct(d); err == nil || bad != nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatal("failed to reject shifted hole", err)
	}
	if d.Imported == nil || len(d.Features) != 0 || d.Sketches[1].Entities[0].Pts[0].X != -7.9 {
		t.Fatal("source mutated")
	}
}

func TestSWDefeaturedRequiresUniqueActiveRecord(t *testing.T) {
	const index = `<Keywords><Feature id="42" Type="Defeatured" Name="S"/></Keywords>`
	data := swCircleRecord()[:18]
	if d := recoverCircle(index, data); d.Imported.Parasolid.SketchStatus != "defeatured" || len(d.Sketches) > 0 {
		t.Fatal(d.Imported.Parasolid)
	}
	for _, bad := range []string{strings.Replace(index, `"S"`, `"Q"`, 1), strings.Replace(index, "42", "13", 1), strings.Replace(index, "Defeatured", "Extrude", 1), strings.Replace(index, "</Keywords>", `<Sketch id="21" Name="A"/></Keywords>`, 1)} {
		if recoverCircle(bad, data).Imported.Parasolid.SketchStatus == "defeatured" {
			t.Fatal("unverified marker", bad)
		}
	}
	if recoverCircle(index, append(data, data...)).Imported.Parasolid.SketchStatus == "defeatured" {
		t.Fatal("ambiguous active record")
	}
}

func turnedFixture() *cad.BuildResult {
	z := cad.V3(0, 0, 1)
	view := &cad.Tessellation{BodyID: "body1", FaceGroups: []cad.FaceGroup{
		{ID: "base", Normal: z.Scale(-1), SurfaceKind: cad.SurfacePlane, BRepArea: 10},
		{ID: "wall", Normal: z, SurfaceKind: cad.SurfaceCylinder, Radius: 10, BRepArea: 10},
		{ID: "end", Normal: z, SurfaceKind: cad.SurfacePlane, Origin: z.Scale(30), BRepArea: 10},
		{ID: "hole", Normal: cad.V3(1, 0, 0), SurfaceKind: cad.SurfaceCylinder, Radius: 2, Origin: z.Scale(8), BRepArea: 10},
	}, EdgeGroups: []cad.EdgeGroup{{FaceIDs: [2]cad.TopoID{"wall", "base"}}, {FaceIDs: [2]cad.TopoID{"wall", "end"}}}}
	return &cad.BuildResult{BodyTess: []*cad.Tessellation{view}}
}

func TestSWInferredRevolveAndCrossHole(t *testing.T) {
	ref := turnedFixture()
	d, steps, err := swTurnedPart(ref, 42)
	if err != nil || len(steps) != 2 || steps[0].Rule != "inferredRevolve" || steps[1].Rule != "inferredCrossHole" || steps[1].SketchSourceID != 0 || d.Imported != nil {
		t.Fatal(err, steps)
	}
	b := d.Rebuild()
	if len(b.Issues) > 0 || len(b.Bodies) != 1 || b.Volume < 8800 || b.Volume > 9300 {
		t.Fatal(b.Issues, b.Volume)
	}
	d.Sketches[1].Entities[0].Radius = 3
	if changed := d.RebuildFrom(b); len(changed.Issues) > 0 || changed.Volume >= b.Volume-100 {
		t.Fatal(changed.Issues, changed.Volume)
	}
	ref.BodyTess[0].FaceGroups[3].Origin.Y = 1
	if out, _, err := swTurnedPart(ref, 42); err == nil || out != nil {
		t.Fatal("eccentric bore inferred as radial")
	}
	ref.BodyTess[0].FaceGroups = ref.BodyTess[0].FaceGroups[:3]
	if _, steps, err := swTurnedPart(ref, 42); err != nil || len(steps) != 1 {
		t.Fatal(steps, err)
	}
	ref.BodyTess[0].EdgeGroups = nil
	if _, _, err := swTurnedPart(ref, 42); err == nil {
		t.Fatal("disconnected profile accepted")
	}
}

func TestSWInferredSphericalEnd(t *testing.T) {
	// In the meridian, r + 0.75*z = 28.75 touches the circle centered
	// on the axis at z=30 at (4,33). Its polar end must be at z=35.
	ref := turnedFixture()
	v := ref.BodyTess[0]
	z := cad.V3(0, 0, 1)
	v.FaceGroups[2] = cad.FaceGroup{ID: "end", Normal: z, SurfaceKind: cad.SurfaceCone, Origin: z.Scale(25), Radius: 10, HalfAngle: math.Atan(.75), BRepArea: 10}
	v.FaceGroups[3] = cad.FaceGroup{ID: "cap", Normal: cad.V3(1, 0, 0), SurfaceKind: cad.SurfaceSphere, Origin: z.Scale(30), Radius: 5, BRepArea: 10}
	v.EdgeGroups = append(v.EdgeGroups, cad.EdgeGroup{FaceIDs: [2]cad.TopoID{"end", "cap"}})
	d, steps, err := swTurnedPart(ref, 42)
	if err != nil || len(steps) != 1 {
		t.Fatal(err, steps)
	}
	s := d.Sketches[0]
	arc := s.Entities[3]
	if arc.Kind != cad.EntityArc || arc.Pts[0] != cad.V2(0, 30) || arc.Pts[1].Dist(cad.V2(4, 33)) > 1e-9 || arc.Pts[2] != cad.V2(0, 35) {
		t.Fatal(arc)
	}
	params := map[string]string{}
	for _, c := range s.Constraints {
		if c.Kind == cad.Distance {
			params[s.ID+"."+c.ID] = "36"
		} else if c.Kind == cad.Radius {
			params[s.ID+"."+c.ID] = "5.2"
		}
	}
	edited, b, err := d.ApplyDesign(cad.DesignChange{Action: "set", Parameters: params})
	if err != nil || len(params) != 2 || len(b.Issues) != 0 || b.MeshEdgeHealth() != (cad.EdgeHealth{}) {
		t.Fatal(err, params)
	}
	if e := edited.Sketches[0].Entities[3]; math.Abs(e.RadiusAt()-5.2) > 1e-6 || e.Pts[2].Dist(cad.V2(0, 36)) > 1e-6 {
		t.Fatal(e)
	}
	for _, center := range []cad.Vec3{cad.V3(.1, 0, 30), z.Scale(30.1)} {
		v.FaceGroups[3].Origin = center
		if _, _, err := swTurnedPart(ref, 42); err == nil {
			t.Fatal("non-coaxial or secant cap accepted", center)
		}
	}
}

func TestSWInferredRoundTripExact(t *testing.T) {
	requireOCCT(t)
	part, _, err := swTurnedPart(turnedFixture(), 42)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := part.ExactHistory(part.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	src := cad.NewDocument()
	src.Imported, err = RebuildPart(plan)
	if err != nil {
		t.Fatal(err)
	}
	src.Imported.Format = "sldprt"
	src.Imported.Parasolid = &cad.ParasolidInfo{SketchStatus: "defeatured"}
	idx := &swFeatureIndex{items: []swKeyword{{ID: 42, Type: "Defeatured"}}}
	result, err := idx.reconstruct(src)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := result.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := cad.UnmarshalDocument(raw)
	if err != nil || reopened.Reconstruction == nil || reopened.Imported != nil || !reopened.RequireExact || len(reopened.Features) != 2 || reopened.Version != 44 {
		t.Fatal(err)
	}
	b := reopened.Rebuild()
	if err := ActivatePart(reopened, b, nil); err != nil || !b.HasNativeSolid() {
		t.Fatal(err, b.Kernel)
	}
	reopened.Sketches[1].Entities[0].Radius += .25
	edited := reopened.RebuildFrom(b)
	if err := ActivatePart(reopened, edited, b); err != nil || edited.ReportedVolume() >= b.ReportedVolume() {
		t.Fatal(err, edited.Kernel)
	}
}
