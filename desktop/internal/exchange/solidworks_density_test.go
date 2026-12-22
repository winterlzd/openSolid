package exchange

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSWConfigurationDensity(t *testing.T) {
	const material = `<material name="Lab|合金" matid="26"><physicalproperties><DENS value="7123.4"/></physicalproperties></material>`
	const config = `<configuration name="Left" material="Lab|合金|26"/>`
	const tree = `<m:materials xmlns:m="http://www.solidworks.com/sldmaterials"><classification>` + material + `</classification><configurationslist>` + config + `</configurationslist></m:materials>`
	const keys = `<Keywords><Configuration id="0" Name="Left" Material="合金"/><Configuration id="1" Name="Right" Material="合金"/></Keywords>`
	read := func(k string, raw []byte) float64 {
		t.Helper()
		s := swContainer{"swXmlContents/KeyWords": func(int) swRecord { return swRecord(k) }, "swXmlContents/MATERIALTREE": func(int) swRecord { return raw }}
		rows, err := swPartConfigurations(s)
		if err != nil || len(rows) != 2 || rows[1].MaterialDensity != 0 {
			t.Fatal(rows, err)
		}
		return rows[0].MaterialDensity
	}
	wide, _ := binary.Append([]byte{255, 254}, binary.LittleEndian, utf16.Encode([]rune(tree)))
	if read(keys, wide) != 7123.4 || read(keys, []byte(tree)) != 7123.4 || read(keys, wide[:len(wide)-1]) != 0 {
		t.Fatal("material encoding")
	}
	const declared = `<?xml version="1.0" encoding="UTF-16"?>` + tree
	declaredWide, _ := binary.Append([]byte{255, 254}, binary.LittleEndian, utf16.Encode([]rune(declared)))
	if read(keys, declaredWide) != 7123.4 || read(keys, []byte(declared)) != 0 {
		t.Fatal("UTF-16 declaration without matching source encoding")
	}
	if read(strings.Replace(keys, "Right", "Left", 1), wide) != 0 || read(strings.Replace(keys, "合金", "铝", 1), wide) != 0 {
		t.Fatal("wrong keyword assignment")
	}
	corrupt := append([]byte(nil), wide...)
	// A malformed surrogate in an otherwise unused field is not a valid stream.
	binary.LittleEndian.PutUint16(corrupt[2+2*strings.Index(tree, "http"):], 0xd800)
	if read(keys, corrupt) != 0 {
		t.Fatal("bad UTF-16 sequence")
	}
	for _, bad := range []string{
		strings.Replace(tree, material, material+material, 1), strings.Replace(tree, config, config+config, 1),
		strings.Replace(tree, "|26", "|29", 1), strings.Replace(tree, "Lab", "Other", 1),
		strings.Replace(tree, "<DENS", `<DENS value="4"/><DENS`, 1), tree[:len(tree)-1],
		strings.Replace(tree, "<DENS", `<DENS value="4"`, 1), tree + tree, tree + "?", strings.Replace(tree, "/sldmaterials", "/other", 1),
		"?" + tree, strings.Replace(tree, "<DENS", `<other:DENS xmlns:other="urn:other"`, 1),
		strings.Replace(tree, "<DENS", `<DENS xmlns:other="urn:other" other:value="4"`, 1),
		strings.Replace(tree, "<DENS value=", `<DENS xmlns:value=`, 1),
		`<?xml version="1.0"?><?xml version="1.0"?>` + tree,
	} {
		if read(keys, []byte(bad)) != 0 {
			t.Fatal("ambiguous material", bad)
		}
	}
	for _, v := range []string{"NaN", "+Inf", "0", "-1", "1e99", "garbage", "1e-320"} {
		if read(keys, []byte(strings.Replace(tree, "7123.4", v, 1))) != 0 {
			t.Fatal(v)
		}
	}
}

func TestSWSourceDensityWithNativeRebuildAndAssembly(t *testing.T) {
	requireOCCT(t)
	const rho = 2765.0 // a deliberately different library density for 1060
	idx, source := swTrialIndex(t)
	ref := &cad.BuildResult{Bodies: []*cad.Mesh{cad.BoxMesh(cad.V3(-20, -12, 0), cad.V3(20, 12, 7.25))}}
	trial, _, err := idx.candidate(source, ref)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := trial.ExactHistory(trial.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	body, err := RebuildPart(plan)
	if err != nil {
		t.Fatal(err)
	}
	body.Format = "sldprt"
	body.Parasolid = &cad.ParasolidInfo{SketchesFound: 3, SketchesRecovered: 3, SketchStatus: "geometry", Material: "1060 Alloy", MaterialDensity: rho}
	source.Imported = body
	source.ApplySourceMaterial(body.Parasolid)
	doc, err := idx.reconstruct(source)
	if err != nil {
		t.Fatal(err)
	}
	data, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	doc, err = cad.UnmarshalDocument(data)
	if err != nil || doc.Reconstruction == nil || doc.Reconstruction.Source.MaterialDensity != rho || doc.SourceDensity != rho || doc.MaterialID != "aluminum_1060" {
		t.Fatal(err, doc)
	}
	doc.Features[0].Depth += 2
	plan, err = doc.ExactHistory(doc.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	r, err := InspectPart(plan, 0)
	if err != nil || r.MassProperties == nil || math.Abs(r.MassProperties.Mass-r.Model.Volume*rho*1e-9) > 1e-10 || r.Model.Volume <= doc.Reconstruction.Reference.Volume {
		t.Fatal(err, r)
	}
	if err := doc.AssignMaterial(nil, "", "abs"); err != nil || doc.SourceDensity != 0 || doc.Reconstruction.Source.MaterialDensity != rho {
		t.Fatal(err)
	}
	// Two instances of one embedded source. An independent occurrence
	// override must not contaminate the original part or the other instance.
	var nodes []cad.ImportedNode
	for i, density := range []float64{rho, 7400} {
		pose := cad.IdentityPose()
		pose.Pos.Z = float64(i) * 50
		nodes = append(nodes, cad.ImportedNode{Part: 0, Pose: pose, Style: cad.ProductStyle{Material: body.Parasolid.Material, Density: density}})
	}
	a, err := cad.NewImportedAssembly("source", []*cad.ImportedBody{body}, nodes)
	if err != nil {
		t.Fatal(err)
	}
	data, err = a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	a, err = cad.UnmarshalAssembly(data)
	if err != nil {
		t.Fatal(err)
	}
	for i, comp := range a.Components {
		if comp.Density != nodes[i].Style.Density || comp.EmbeddedPart.SourceDensity != rho || comp.EmbeddedPart.MaterialID != "aluminum_1060" || comp.EmbeddedPart.Imported.Parasolid.MaterialDensity != rho {
			t.Fatal("lost occurrence or source density", i)
		}
	}
	assembly, err := a.ExactAssembly(a.Rebuild(nil))
	if err != nil {
		t.Fatal(err)
	}
	result, err := EvaluateAssembly(assembly, "", nil)
	if err != nil || result.MassProperties == nil || math.Abs(result.MassProperties.Mass-result.Model.Volume*(rho+7400)*.5e-9) > 1e-10 {
		t.Fatal(err, result)
	}
}
