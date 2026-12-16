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
