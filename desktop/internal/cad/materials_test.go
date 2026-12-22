package cad

import (
	"bytes"
	"maps"
	"slices"
	"testing"
)

func TestMaterialCatalogAndFamilies(t *testing.T) {
	seen := map[string]bool{}
	families := map[string]int{}
	all := StandardMaterials()
	for _, m := range all {
		if seen[m.ID] || m.Density <= 0 || m.Opacity <= 0 || m.Opacity > 1 || m.Metalness < 0 || m.Metalness > 1 || m.Roughness < 0 || m.Roughness > 1 || m.Transmission > 1 {
			t.Fatal("invalid catalog record", m)
		}
		for _, name := range []string{m.ID, m.Name, m.NameZH} {
			if got, ok := ExactMaterial(name); !ok || got != m {
				t.Fatalf("ambiguous lookup %q", name)
			}
		}
		if m.Family == "glass" && (m.Transmission <= 0 || m.IOR <= 1 || m.Metalness != 0 || m.Opacity >= 1) {
			t.Fatal(m)
		}
		seen[m.ID] = true
		families[m.Family]++
	}
	if families["glass"] < 3 || families["metal"] < 2 || families["plastic"] < 2 {
		t.Fatal(families)
	}
	all[0].ID = "modified"
	if StandardMaterials()[0].ID == "modified" {
		t.Fatal("shared mutable catalog")
	}
	if _, ok := ExactMaterial("6061"); ok {
		t.Fatal("partial engineering data matched")
	}
	for grade, density := range map[string]float64{"AISI 304": 8000, "1060-H18": 2705, "1060 Alloy": 2700, "Aluminum Bronze": 7400} {
		if m, ok := ExactMaterial(grade); !ok || m.Family != "metal" || m.Density != density {
			t.Fatal(grade, m)
		}
		if _, ok := ExactMaterial(grade + " custom"); ok {
			t.Fatal("unexpected grade substitution", grade)
		}
	}
	if m, ok := LookupMaterial(" Polished-Aluminum "); !ok || m.ID != "polished_aluminum" {
		t.Fatal(m)
	}
}

func TestSourceDensityOverridesAndPersistence(t *testing.T) {
	for _, name := range []string{"1060 Alloy", "Unknown alloy"} {
		d := NewPresetPart("block")
		d.ApplySourceMaterial(&ParasolidInfo{Material: name, MaterialDensity: 2765})
		if d.EffectiveDensity("") != 2765 || (d.MaterialID != "") != (name == "1060 Alloy") {
			t.Fatal(d.MaterialID, d.SourceDensity)
		}
		b := d.Rebuild()
		if err := d.AssignMaterial(b, "body1", "abs"); err != nil || d.EffectiveDensity("body1") != 1020 || d.SourceDensity != 2765 {
			t.Fatal(err)
		}
		if err := d.AssignMaterial(b, "body1", ""); err != nil || d.EffectiveDensity("body1") != 2765 {
			t.Fatal(err)
		}
		data, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		p, err := UnmarshalDocument(data)
		if err != nil || p.Version != 45 || p.EffectiveDensity("body1") != 2765 {
			t.Fatal(err, p)
		}
		if _, err := UnmarshalDocument(bytes.Replace(data, []byte(`"version": 45`), []byte(`"version": 44`), 1)); err == nil {
			t.Fatal("source density without version gate")
		}
		plan, err := p.ExactHistory(p.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		densities, _, err := plan.MassInputs(0)
		if err != nil || !slices.Equal(densities, []float64{2765}) {
			t.Fatal(err, densities)
		}
		if err := p.AssignMaterial(nil, "", "aluminum_1060"); err != nil || p.SourceDensity != 0 || p.EffectiveDensity("") != 2700 {
			t.Fatal(err)
		}
		d.AssignMaterial(nil, "", "")
		if d.EffectiveDensity("") != 7850 {
			t.Fatal("source remained after clear")
		}
	}
}

func TestBodyMaterialReorderReopenAndRestore(t *testing.T) {
	d := NewPresetPart("block")
	copyBody := func(id string, x float64) *Feature {
		return &Feature{ID: id, Kind: FeatMoveCopyBody, Copy: true, Count: 1, BodyIndices: []int{0}, Delta: V3(x, 0, 0)}
	}
	d.Features = append(d.Features, copyBody("source", 80))
	b := d.RebuildFrom(nil)
	if err := d.AssignMaterial(b, "", "abs"); err != nil {
		t.Fatal(err)
	}
	if err := d.AssignMaterial(b, "body2", "clear_glass"); err != nil {
		t.Fatal(err)
	}
	anchors := maps.Clone(d.MaterialAnchors)
	d.Features = slices.Insert(d.Features, 1, copyBody("earlier", -90))
	b = d.RebuildFrom(b)
	if len(b.Issues) > 0 || d.EffectiveDensity("body2") != 1020 || d.EffectiveDensity("body3") != 2500 || !maps.Equal(d.MaterialAnchors, anchors) {
		t.Fatal(b.Issues, d.BodyMaterials)
	}
	d.Feature("source").Suppressed = true
	b = d.RebuildFrom(b)
	if len(d.BodyMaterials) != 0 || d.UnresolvedMaterials() != 1 || len(b.Warnings) == 0 {
		t.Fatal(d.BodyMaterials, b.Warnings)
	}
	data, err := d.Marshal()
	if err != nil || bytes.Contains(data, []byte(`"bodyMaterials"`)) || !bytes.Contains(data, []byte(`"materialAnchors"`)) {
		t.Fatal(err, string(data))
	}
	loaded, err := UnmarshalDocument(data)
	if err != nil || loaded.Version != 44 {
		t.Fatal(err)
	}
	loaded.Feature("source").Suppressed = false
	loaded.Features[0].Depth += 3
	b = loaded.RebuildFrom(nil)
	if loaded.UnresolvedMaterials() != 0 || loaded.BodyMaterials["body3"] != "clear_glass" || len(b.Issues) != 0 {
		t.Fatal(b.Issues, loaded.BodyMaterials)
	}
	for _, bad := range []string{"body0", "body4", "not-a-body"} {
		if loaded.AssignMaterial(b, bad, "brass") == nil || !maps.Equal(anchors, loaded.MaterialAnchors) {
			t.Fatal(bad)
		}
	}
	if loaded.AssignMaterial(b, "body3", "") != nil || loaded.EffectiveDensity("body3") != 1020 || len(loaded.MaterialAnchors) != 0 {
		t.Fatal("clear must inherit part default")
	}
}

func TestBodyMaterialMigrationAndAmbiguity(t *testing.T) {
	d := NewPresetPart("block")
	d.BodyMaterials = map[string]string{"body1": "ABS", "body99": "brass"}
	b := d.Rebuild()
	if len(d.MaterialAnchors) != 1 || d.BodyMaterials["body1"] != "abs" || len(b.Warnings) == 0 {
		t.Fatal(d.MaterialAnchors, b.Warnings)
	}
	for anchor := range d.MaterialAnchors {
		duplicate := &Tessellation{BodyID: "body2", FaceGroups: []FaceGroup{{ID: anchor}}}
		two := &BuildResult{BodyTess: []*Tessellation{b.BodyTess[0], duplicate}}
		d.resolveBodyMaterials(two)
		if d.UnresolvedMaterials() != 1 || d.AssignMaterial(two, "body2", "brass") == nil {
			t.Fatal("ambiguous split matched")
		}
		duplicate.FaceGroups[0].Disconnected = true
		d.resolveBodyMaterials(&BuildResult{BodyTess: []*Tessellation{duplicate}})
		if len(d.BodyMaterials) != 0 {
			t.Fatal("disconnected anchor matched")
		}
		break
	}
	for _, face := range b.BodyTess[0].FaceGroups {
		if d.MaterialAnchors[face.ID] == "" {
			d.MaterialAnchors[face.ID] = "copper"
			break
		}
	}
	d.resolveBodyMaterials(b)
	if d.UnresolvedMaterials() != 2 || len(d.BodyMaterials) != 0 {
		t.Fatal("merged assignments must be suspended")
	}
	if err := d.AssignMaterial(b, "body1", "polycarbonate"); err != nil || d.UnresolvedMaterials() != 0 || len(d.MaterialAnchors) != 1 {
		t.Fatal(err, d.MaterialAnchors)
	}
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{bytes.Replace(raw, []byte(`"polycarbonate"`), []byte(`"unknown"`), 1), bytes.Replace(raw, []byte(`"materialAnchors"`), []byte(`"bodyMaterials":{"body1":"abs"},"materialAnchors"`), 1)} {
		if _, err := UnmarshalDocument(invalid); err == nil {
			t.Fatal("invalid references loaded")
		}
	}
}

func TestMaterialAfterAssemblyCuts(t *testing.T) {
	d := NewPresetPart("block")
	d.Features = append(d.Features, &Feature{ID: "copies", Kind: FeatMoveCopyBody, Copy: true, Count: 2, Delta: V3(80, 0, 0)})
	b := d.Rebuild()
	for i, id := range []string{"abs", "brass", "clear_glass"} {
		if err := d.AssignMaterial(b, []string{"body1", "body2", "body3"}[i], id); err != nil {
			t.Fatal(err)
		}
	}
	a := NewAssemblyDoc("装配加工")
	a.Components = []*AssemblyComponent{{ID: "c1", Fixed: true, Pose: IdentityPose(), EmbeddedPart: d}}
	for i, id := range []string{"cut1", "cut2"} {
		a.Features = append(a.Features, &AssemblyFeature{ID: id, Kind: AsmFeatExtrudeCut, Plane: PlaneXY(), Through: true, ProfileKind: "rect", Width: 50, Height: 50, Center: V2(float64(i)*80, 0)})
	}
	result := a.Rebuild(nil)
	comp := result.ByID["c1"]
	if comp == nil || len(comp.LocalMeshes) != 1 || len(result.Warnings) > 0 {
		t.Fatal(result.Warnings)
	}
	if m, ok := comp.BodyFinish(0); !ok || m.ID != "clear_glass" {
		t.Fatal("source ordinal lost", m)
	}
	if _, ok := comp.BodyFinish(1); ok {
		t.Fatal("out-of-bounds access")
	}
}

func BenchmarkMaterialLookup(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := LookupMaterial("aluminum_6061_t6"); !ok {
			b.Fatal("missing material")
		}
	}
}

func TestReplacementCarriesBodySketchAndMaterialReferences(t *testing.T) {
	d := NewPresetPart("block")
	b := d.RebuildFrom(nil)
	if err := d.AssignMaterial(b, "body1", "brass"); err != nil {
		t.Fatal(err)
	}
	var anchor TopoID
	for id := range d.MaterialAnchors {
		anchor = id
	}
	sf, err := ResolvePlanarFace(b.Bodies, anchor)
	if err != nil || sf.Normal.Z > -.99 {
		t.Fatal(anchor, sf, err)
	}
	s := &Sketch{ID: "supported", Name: "底面草图", Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: anchor}}}
	d.Sketches = append(d.Sketches, s)
	copyBody := &Feature{ID: "copy", Kind: FeatMoveCopyBody, Copy: true, Count: 1, BodyIndices: []int{0}, Delta: V3(80, 0, 0)}
	d.Features = append(d.Features, copyBody)
	b = d.RebuildFrom(b)
	if len(copyBody.BodyRefs) != 1 || copyBody.BodyRefs[0].Anchor != anchor {
		t.Fatal(copyBody.BodyRefs)
	}
	replace := &Feature{ID: "moveEnd", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: anchor}}, MirrorPlane: "Front", Distance: 2}
	d.Features = slices.Insert(d.Features, 1, replace)
	for _, v := range []float64{2, 5, 0, 3} {
		replace.Suppressed = v == 0
		replace.Distance = v
		b = d.RebuildFrom(b)
		if len(b.Issues) > 0 || len(b.Bodies) != 2 || len(b.SupportErrors) > 0 || s.Plane.Origin.Z != -v || s.SupportRef.Face.TopoID != anchor || d.BodyMaterials["body1"] != "brass" || d.UnresolvedMaterials() != 0 {
			t.Fatalf("distance %g: %v %v %v %v %v", v, b.Issues, b.SupportErrors, s.Plane, d.BodyMaterials, b.FaceHistory)
		}
		if v != 0 && b.FaceDescendants(anchor).Status != TopoRefRemapped {
			t.Fatal(b.FaceHistory)
		}
	}
	if err := d.AssignMaterial(b, "body1", "abs"); err != nil || d.MaterialAnchors[anchor] != "abs" {
		t.Fatal(err, d.MaterialAnchors)
	}
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	if full := loaded.Rebuild(); len(full.Issues) > 0 || loaded.BodyMaterials["body1"] != "abs" || loaded.Sketch(s.ID).Plane.Origin.Z != -3 {
		t.Fatal(full.Issues, loaded.BodyMaterials)
	}
}

func TestSplitLineSuspendsAndRestoresSourceReferences(t *testing.T) {
	d := NewPresetPart("block")
	b := d.RebuildFrom(nil)
	if err := d.AssignMaterial(b, "body1", "clear_glass"); err != nil {
		t.Fatal(err)
	}
	var anchor TopoID
	for id := range d.MaterialAnchors {
		anchor = id
	}
	line := &Sketch{ID: "divider", Plane: PlaneXY(), Entities: []*Entity{{ID: "l", Kind: EntityLine, Pts: []Vec2{V2(-24, 0), V2(24, 0)}}}}
	s := &Sketch{ID: "supported", Name: "底面草图", Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: anchor}}}
	d.Sketches = append(d.Sketches, line, s)
	copyBody := &Feature{ID: "copy", Kind: FeatMoveCopyBody, Copy: true, Count: 1, BodyIndices: []int{0}, Delta: V3(80, 0, 0)}
	d.Features = append(d.Features, copyBody)
	b = d.RebuildFrom(b)
	if len(copyBody.BodyRefs) != 1 || copyBody.BodyRefs[0].Anchor != anchor {
		t.Fatal(copyBody.BodyRefs)
	}
	split := &Feature{ID: "divide", Kind: FeatSplitLine, SketchID: line.ID, TargetFaces: []FaceRef{{TopoID: anchor}}}
	d.Features = slices.Insert(d.Features, 1, split)
	for _, suppressed := range []bool{false, false, true, false, true} {
		split.Suppressed = suppressed
		b = d.RebuildFrom(b)
		if split.Error != "" || s.SupportRef.Face.TopoID != anchor || d.MaterialAnchors[anchor] != "clear_glass" {
			t.Fatal(split.Error, s.SupportRef, d.MaterialAnchors)
		}
		if suppressed {
			if len(b.Bodies) != 2 || len(b.Issues) != 0 || d.BodyMaterials["body1"] != "clear_glass" {
				t.Fatal(b.Issues, d.BodyMaterials)
			}
		} else if b.FaceDescendants(anchor).Status != TopoRefSplit || copyBody.Error == "" || b.SupportErrors[s.ID] == "" || d.UnresolvedMaterials() != 1 || len(d.BodyMaterials) != 0 {
			t.Fatal(b.FaceHistory, b.Issues, d.BodyMaterials)
		}
	}
}

func TestIncompleteFaceHistoryRejectsBindings(t *testing.T) {
	d := NewPresetPart("block")
	b := d.Rebuild()
	if err := d.AssignMaterial(b, "body1", "brass"); err != nil {
		t.Fatal(err)
	}
	f := &Feature{Kind: FeatMoveCopyBody, BodyIndices: []int{0}}
	if err := f.resolveBodyReferences(b); err != nil {
		t.Fatal(err)
	}
	anchor := f.BodyRefs[0].Anchor
	s := &Sketch{Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: anchor}}}
	b.HistoryLimited = true
	d.resolveBodyMaterials(b)
	if d.UnresolvedMaterials() != 1 || d.MaterialAnchors[anchor] != "brass" || d.AssignMaterial(b, "body1", "") == nil || f.resolveBodyReferences(b) == nil || d.refreshSupport(b, s) == nil {
		t.Fatal("partial history treated as proof of identity")
	}
	b.HistoryLimited = false
	d.resolveBodyMaterials(b)
	if d.BodyMaterials["body1"] != "brass" || f.resolveBodyReferences(b) != nil || d.refreshSupport(b, s) != nil {
		t.Fatal("unresolved bindings lost")
	}
}

func TestFaceAliasesRejectRetiredAndSplitNames(t *testing.T) {
	history := []FaceStep{
		{FeatureID: "r1", TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "a", NewTopoIDs: []TopoID{"b"}}}}},
		{FeatureID: "r2", TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "b", NewTopoIDs: []TopoID{"c"}}}}},
		{FeatureID: "split", TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "c", NewTopoIDs: []TopoID{"c", "side"}, WasSplit: true}}}},
		{FeatureID: "remove", TopoHistoryDelta: TopoHistoryDelta{Deleted: []TopoID{"side", "gone"}}},
		{FeatureID: "again", TopoHistoryDelta: TopoHistoryDelta{Generated: []TopoID{"gone"}}},
	}
	if aliases := faceAliases(history[:2]); aliases["a"] != "c" || aliases["b"] != "c" {
		t.Fatal(aliases)
	}
	b := &BuildResult{FaceHistory: history, BodyTess: []*Tessellation{{BodyID: "body1", FaceGroups: []FaceGroup{{ID: "c"}, {ID: "gone"}, {ID: "safe"}}}}}
	for _, id := range []TopoID{"a", "b", "c", "gone"} {
		d := NewDocument()
		d.MaterialAnchors = map[TopoID]string{id: "brass"}
		d.resolveBodyMaterials(b)
		if d.UnresolvedMaterials() != 1 || len(d.BodyMaterials) != 0 {
			t.Fatal("retired name matched", id)
		}
	}
	if a := materialAnchor(b.BodyTess[0], materialOwners(b)); a != "safe" {
		t.Fatal(a)
	}
}
