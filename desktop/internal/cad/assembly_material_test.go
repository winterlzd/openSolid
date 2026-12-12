package cad

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func loadMaterialAssembly(t *testing.T, name string) *AssemblyDoc {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "r5", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	asm, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatalf("unmarshal %s: %v", name, err)
	}
	return asm
}

func assertRelNear(t *testing.T, label string, got, want, relTol float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > math.Max(1e-12, math.Abs(want)*relTol) {
		t.Fatalf("%s = %.9g, want %.9g (tol=%.3g)", label, got, want, relTol)
	}
}

func sumBOMMass(rows []BOMRow) (mass float64, qty int) {
	for _, r := range rows {
		mass += r.MassKg * float64(r.Quantity)
		qty += r.Quantity
	}
	return mass, qty
}

func TestAssemblyMaterialRigidGuide(t *testing.T) {
	asm := loadMaterialAssembly(t, "rigid-guide.osa")
	build := asm.Rebuild(nil)
	if err := asm.CheckModel(build); err != nil {
		t.Fatalf("CheckModel: %v", err)
	}
	mp := ComputeAssemblyMassProperties(asm, build)
	rows := ComputeBOMTable(asm, build, nil)
	if mp.ComponentCount != 6 || len(rows) != 3 {
		t.Fatalf("leaves=%d rows=%d, want 6/3", mp.ComponentCount, len(rows))
	}
	for _, it := range mp.Components {
		assertRelNear(t, it.Name+" rho*V", it.Mass, it.Volume*it.Density*1e-9, 1e-12)
	}
	bomMass, bomQty := sumBOMMass(rows)
	if bomQty != 6 {
		t.Fatalf("bomQty=%d, want 6", bomQty)
	}
	assertRelNear(t, "BOM vs assembly mass", bomMass, mp.Mass, 1e-9)
	if mp.Density <= 7850 || mp.Density >= 8500 {
		t.Fatalf("effective density=%.2f, want in (7850, 8500)", mp.Density)
	}
	exactMass := 2 * (((4800-math.Pi*100)*12+math.Pi*100*60)*7850 + math.Pi*(324-100)*15*8500) * 1e-9
	assertRelNear(t, "mesh vs BRep mass", mp.Mass, exactMass, 0.002)
	t.Logf("rigid-guide: meshMass=%.6f exactMass=%.6f effDens=%.2f", mp.Mass, exactMass, mp.Density)
}

func TestAssemblyMaterialMixedPlatesMutations(t *testing.T) {
	asm := loadMaterialAssembly(t, "mixed-plates.osa")
	build := asm.Rebuild(nil)
	mp := ComputeAssemblyMassProperties(asm, build)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 3 || mp.ComponentCount != 3 {
		t.Fatalf("baseline rows=%d comps=%d, want 3/3", len(rows), mp.ComponentCount)
	}
	exactVols := []float64{(4800 - math.Pi*100) * 12, (4800 - math.Pi*144) * 24, (4800 - math.Pi*225) * 6}
	for i, it := range mp.Components {
		assertRelNear(t, it.Name+" rho*V", it.Mass, it.Volume*it.Density*1e-9, 1e-12)
		assertRelNear(t, it.Name+" mesh vs BRep", it.Volume, exactVols[i], 0.002)
	}
	bomMass, _ := sumBOMMass(rows)
	assertRelNear(t, "mixed-plates BOM vs assembly", bomMass, mp.Mass, 1e-9)

	c2, c3 := asm.Components[0], asm.Components[1]
	c3.ConfigurationID, c3.Color = "default", "#112233" // color-only difference merges
	bColor := asm.Rebuild(nil)
	rColor := ComputeBOMTable(asm, bColor, nil)
	if len(rColor) != 2 || rColor[0].Quantity != 2 {
		t.Fatalf("color-only merge failed: %+v", rColor)
	}
	c2.Description, c3.Description = "基础板", "兄弟描述"
	rDesc := ComputeBOMTable(asm, bColor, map[string]string{rColor[0].RowKey: "自定义说明"})
	if len(rDesc) != 2 || rDesc[0].Description != "自定义说明" || rDesc[0].RowKey != rColor[0].RowKey {
		t.Fatalf("description override mismatch: %+v", rDesc)
	}
	if split := ComputeBOMTable(asm, bColor, nil); len(split) != 3 || split[0].Description != "基础板" || split[1].Description != "兄弟描述" {
		t.Fatalf("missing per-instance descriptions: %+v", split)
	}
	c2.Description, c3.Description = "", "" // isolate the material and density grouping checks below
	c3.Material, c3.Density = "合金钢", 2700   // same material, different density -> split
	rSameMat := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rSameMat) != 3 {
		t.Fatalf("same-material diff-density should split: %+v", rSameMat)
	}
	assertRelNear(t, "density ratio", rSameMat[1].MassKg/rSameMat[0].MassKg, 2700.0/7850.0, 1e-9)
	c3.Material, c3.Density = "不锈钢", 7850 // different material, same density -> split
	rDiffMat := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rDiffMat) != 3 {
		t.Fatalf("diff-material same-density should split: %+v", rDiffMat)
	}
	assertRelNear(t, "same-density mass eq", rDiffMat[1].MassKg, rDiffMat[0].MassKg, 1e-12)
	c3.Material, c3.Density = "", 0 // missing material + zero density -> default 合金钢/7850
	rDef := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rDef) != 2 || rDef[0].Quantity != 2 || rDef[0].Material != "合金钢" {
		t.Fatalf("default material/density merge failed: %+v", rDef)
	}
}

func TestAssemblyMaterialImportedReuse(t *testing.T) {
	part := makeSolidOSM1ImportedBody(t, "导入安装板", 20, 10, 5, []byte("plate-brep"))
	impAsm, err := NewImportedAssembly("导入复用", []*ImportedBody{part}, []ImportedNode{
		{Name: "顶层默认", Part: 0, Pose: IdentityPose(), Style: ProductStyle{Color: "#111111"}},
		{Name: "子组", Part: -1, Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Style: ProductStyle{Color: "#445566"}, Children: []ImportedNode{
			{Name: "组内钢件", Part: 0, Pose: IdentityPose(), Style: ProductStyle{Material: "合金钢", Density: 7850}},
			{Name: "组内铝件", Part: 0, Pose: Pose{Pos: V3(0, 80, 0), Rot: IdentityQuat()}, Style: ProductStyle{Material: "铝合金", Density: 2700}},
		}},
	})
	if err != nil {
		t.Fatalf("NewImportedAssembly: %v", err)
	}
	impAsm.Patterns = append(impAsm.Patterns, &ComponentPattern{
		ID: "pat1", Name: "阵列", Kind: "linear", SourceIDs: []string{impAsm.Components[1].ID},
		Dir1: V3(0, 0, 1), Spacing1: 50, Count1: 2, Count2: 1,
	})
	build := impAsm.Rebuild(nil)
	mp, rows := ComputeAssemblyMassProperties(impAsm, build), ComputeBOMTable(impAsm, build, nil)
	if mp.ComponentCount != 5 || len(rows) != 3 || rows[0].Material != "未指定材料" || rows[0].Quantity != 1 || rows[1].Quantity != 2 || rows[2].Quantity != 2 {
		t.Fatalf("imported reuse leaves=%d rows=%+v, want 5 leaves / 3 rows (1,2,2)", mp.ComponentCount, rows)
	}
	bomMass, _ := sumBOMMass(rows)
	assertRelNear(t, "imported BOM vs assembly", bomMass, mp.Mass, 1e-9)
	assertRelNear(t, "imported plate mass vs source", rows[0].MassKg, 20*10*5*7850*1e-9, 1e-12)

}

func TestAssemblyMaterialMissingAndNonFinite(t *testing.T) {
	a := loadMaterialAssembly(t, "mixed-plates.osa")
	x, y := a.Components[0], a.Components[1]
	x.Material, y.Material, y.ConfigurationID = "", "   ", "default"
	if rows := ComputeBOMTable(a, a.Rebuild(nil), nil); len(rows) != 2 || rows[0].Quantity != 2 || rows[0].Material != "合金钢" {
		t.Fatal("blank material split one part", rows)
	}
	y.ConfigurationID = "cfg18"
	for _, density := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		x.Density, y.Density = density, density
		build := a.Rebuild(nil)
		rows := ComputeBOMTable(a, build, nil)
		mass := ComputeAssemblyMassProperties(a, build)
		if len(rows) != 3 || rows[0].RowKey == rows[1].RowKey || !isFinite(mass.Mass) || mass.Mass <= 0 {
			t.Fatal("invalid density conflated configurations", rows, mass.Mass)
		}
		total, _ := sumBOMMass(rows)
		assertRelNear(t, "fallback mass", total, mass.Mass, 1e-9)
	}
}

func TestComponentDensityNumericRange(t *testing.T) {
	a := loadMaterialAssembly(t, "finish-plates.osa")
	a.Components = a.Components[:1]
	c := a.Components[0]
	c.Pose.Pos = V3(120, 40, 20)
	for _, v := range []float64{math.MaxFloat64, math.SmallestNonzeroFloat64, 1e-320, 0, math.NaN(), math.Inf(1)} {
		if ok, err := a.SetComponentProperties(c.ID, ComponentPropertyPatch{Density: &v}); ok || err == nil || c.Density != 2700 {
			t.Fatalf("accepted %v", v)
		}
	}
	want := ComputeAssemblyMassProperties(a, a.Rebuild(nil)).CenterOfMass
	v := 1e-20
	if _, err := a.SetComponentProperties(c.ID, ComponentPropertyPatch{Density: &v}); err != nil {
		t.Fatal(err)
	}
	mp := ComputeAssemblyMassProperties(a, a.Rebuild(nil))
	if mp.Mass <= 0 || !isFinite(mp.Mass) || mp.CenterOfMass.Sub(want).Len() > 1e-9 {
		t.Fatalf("invalid mass %g, center %v, want %v", mp.Mass, mp.CenterOfMass, want)
	}
}
