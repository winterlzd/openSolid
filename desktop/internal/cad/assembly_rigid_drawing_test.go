package cad

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
)

func rigidPartComp(id, partName, srcPath, mat string, density float64, pose Pose, doc *Document) *AssemblyComponent {
	return &AssemblyComponent{ID: id, Name: id, PartName: partName, SourcePath: srcPath, InstanceNum: 1, EmbeddedPart: doc, Pose: pose, Fixed: true, Material: mat, Density: density}
}

func rigidSubComp(id string, sub *AssemblyDoc, pose Pose) *AssemblyComponent {
	return &AssemblyComponent{ID: id, Name: id, PartName: id, InstanceNum: 1, EmbeddedAssembly: sub, Pose: pose, Fixed: true}
}

func makeTwoLevelRigidDrawingAsm() (*AssemblyDoc, *AssemblyDoc, *AssemblyComponent, *AssemblyComponent) {
	block, shaft, collar := NewPresetPart("block"), NewPresetPart("shaft"), NewPresetPart("collar")
	pTop := Pose{Pos: V3(40, 10, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}
	pSub := Pose{Pos: V3(20, 0, 5), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pB1, pS1, pAux := IdentityPose(), Pose{Pos: V3(55, 0, 0), Rot: IdentityQuat()}, Pose{Pos: V3(-70, 0, 0), Rot: IdentityQuat()}
	leaf, mid, aux, root := NewAssemblyDoc("leaf"), NewAssemblyDoc("mid"), NewAssemblyDoc("aux"), NewAssemblyDoc("root")
	leaf.Components = []*AssemblyComponent{
		rigidPartComp("b1", "滑块", "parts/block.ospart", "铝合金", 2700, pB1, block),
		rigidPartComp("s1", "销轴", "parts/shaft.ospart", "40Cr", 7850, pS1, shaft),
	}
	mid.Components = []*AssemblyComponent{rigidSubComp("sub", leaf, pSub)}
	aux.Components = []*AssemblyComponent{rigidPartComp("c1", "轴套", "parts/collar.ospart", "黄铜", 8500, IdentityPose(), collar)}
	cTop, cAux := rigidSubComp("top", mid, pTop), rigidSubComp("aux", aux, pAux)
	root.Components = []*AssemblyComponent{cTop, cAux}
	root.ExplodedViews = []*ExplodedView{{ID: "ev1", Name: "爆炸1", Steps: []ExplodeStep{{ID: "s1", ComponentIDs: []string{"top"}, Direction: V3(1, 0, 0), Distance: 80}}}}
	root.ActiveExplodeID = "ev1"
	flat := NewAssemblyDoc("flat")
	flat.Components = []*AssemblyComponent{
		rigidPartComp("top/sub/b1", "滑块", "parts/block.ospart", "铝合金", 2700, pTop.Mul(pSub).Mul(pB1), block),
		rigidPartComp("top/sub/s1", "销轴", "parts/shaft.ospart", "40Cr", 7850, pTop.Mul(pSub).Mul(pS1), shaft),
		rigidPartComp("aux/c1", "轴套", "parts/collar.ospart", "黄铜", 8500, pAux, collar),
	}
	return root, flat, cTop, cAux
}

func assertValidSVGAndPDF(t *testing.T, doc *DrawingDoc, shID string, build *DrawingBuildResult, wantTexts ...string) {
	t.Helper()
	var svgBuf, pdfBuf, bookBuf bytes.Buffer
	if err := WriteDrawingSVG(&svgBuf, doc, shID, build); err != nil {
		t.Fatalf("WriteDrawingSVG: %v", err)
	}
	svg := svgBuf.String()
	for dec := xml.NewDecoder(strings.NewReader(svg)); ; {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("invalid SVG XML: %v", err)
		}
	}
	for _, tok := range append([]string{`id="views"`, `id="bom-tables"`, `id="balloons"`}, wantTexts...) {
		if !strings.Contains(svg, tok) {
			t.Fatalf("SVG missing %q", tok)
		}
	}
	if err := WriteDrawingPDF(&pdfBuf, doc, shID, build); err != nil {
		t.Fatalf("WriteDrawingPDF: %v", err)
	} else if err := WriteDrawingBookPDF(&bookBuf, doc, nil); err != nil {
		t.Fatalf("WriteDrawingBookPDF: %v", err)
	}
	for name, b := range map[string][]byte{"PDF": pdfBuf.Bytes(), "BookPDF": bookBuf.Bytes()} {
		if !bytes.HasPrefix(b, []byte("%PDF-1.4")) || !bytes.Contains(b, []byte("%%EOF")) || len(b) < 512 {
			t.Fatalf("invalid %s output (len=%d)", name, len(b))
		}
	}
}

func TestNestedRigidDrawingHLRProjectionAndExport(t *testing.T) {
	root, flat, _, _ := makeTwoLevelRigidDrawingAsm()
	doc, flatDoc := NewDrawingDoc("多层刚性装配图", "A3", "landscape"), NewDrawingDoc("平铺对照图", "A3", "landscape")
	sh, flatSh := doc.ActiveSheet(), flatDoc.ActiveSheet()
	views := CreateStandard3Views(doc, sh, "assembly", "", "", nil, root, true)
	flatViews := CreateStandard3Views(flatDoc, flatSh, "assembly", "", "", nil, flat, true)
	views[3].DisplayStyle, flatViews[3].DisplayStyle = "hlv", "hlv"
	sh.BOMTables = []*BOMTable{{ID: "bom1", ViewID: views[0].ID, Pos: V2(250, 280), ShowHeader: true}}
	build, flatBuild := doc.Rebuild(sh.ID, nil), flatDoc.Rebuild(flatSh.ID, nil)
	wantLeaves := map[string]bool{"top/sub/b1": true, "top/sub/s1": true, "aux/c1": true}
	for i, v := range views {
		pv, fv := build.Views[v.ID], flatBuild.Views[flatViews[i].ID]
		if pv == nil || pv.Error != "" || len(pv.VisibleLines) == 0 ||
			pv.BoundsMin.Dist(fv.BoundsMin) > 1e-3 || pv.BoundsMax.Dist(fv.BoundsMax) > 1e-3 ||
			len(pv.VisibleLines) != len(fv.VisibleLines) || len(pv.HiddenLines) != len(fv.HiddenLines) {
			t.Fatalf("view %s HLR mismatch vs flat ref", v.Name)
		}
		for id := range wantLeaves {
			if _, ok := pv.CompAnchors[id]; !ok {
				t.Fatalf("view %s missing CompAnchor %q", v.Name, id)
			}
		}
	}
	if len(build.Views[views[3].ID].HiddenLines) == 0 {
		t.Fatal("expected hidden lines in hlv iso view")
	}
	rowByComp := map[string]int{}
	for _, r := range sh.BOMTables[0].Rows {
		if r.Quantity != 1 || r.MassKg <= 0 || len(r.ComponentIDs) != 1 || !wantLeaves[r.ComponentIDs[0]] {
			t.Fatalf("unexpected BOM row: %+v", r)
		}
		rowByComp[r.ComponentIDs[0]] = r.ItemNo
	}
	balloons := GenerateAutoBalloons(doc, sh, views[0].ID, build, nil)
	if len(rowByComp) != 3 || len(balloons) != 3 {
		t.Fatalf("BOM/balloons = %d/%d, want 3/3", len(rowByComp), len(balloons))
	}
	for _, b := range balloons {
		if b.Error != "" || rowByComp[b.ComponentID] != b.ItemNo {
			t.Fatalf("balloon mismatch: %+v (want item %d)", b, rowByComp[b.ComponentID])
		}
	}
	assertValidSVGAndPDF(t, doc, sh.ID, build, "滑块", "销轴", "轴套")
}

func TestNestedRigidDrawingInnerOuterPatternUniquePaths(t *testing.T) {
	block, shaft := NewPresetPart("block"), NewPresetPart("shaft")
	subAsm, root := NewAssemblyDoc("inner"), NewAssemblyDoc("outer")
	subAsm.Components = []*AssemblyComponent{rigidPartComp("b1", "阵列块", "parts/block.ospart", "合金钢", 7850, Pose{Pos: V3(45, 0, 0), Rot: IdentityQuat()}, block)}
	subAsm.Patterns = []*ComponentPattern{{ID: "pLin", Name: "内阵列", Kind: "linear", SourceIDs: []string{"b1"}, Dir1: V3(1, 0, 0), Spacing1: 55, Count1: 2, Count2: 1}}
	root.Components = []*AssemblyComponent{
		rigidSubComp("sub", subAsm, Pose{Pos: V3(10, 0, 0), Rot: IdentityQuat()}),
		rigidPartComp("pin", "中心轴", "parts/shaft.ospart", "40Cr", 7850, IdentityPose(), shaft),
	}
	root.Patterns = []*ComponentPattern{{ID: "pCirc", Name: "外圆周", Kind: "circular", SourceIDs: []string{"sub"}, AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 3, EqualSpacing: true}}
	root.ExplodedViews = []*ExplodedView{{ID: "ev", Name: "炸开", Steps: []ExplodeStep{{ID: "s1", ComponentIDs: []string{"sub"}, Direction: V3(0, 0, 1), Distance: 70}}}}
	root.ActiveExplodeID = "ev"

	doc := NewDrawingDoc("阵列路径图", "A3", "landscape")
	sh := doc.ActiveSheet()
	vFront := &DrawingView{ID: "vFront", Name: "主视图", Kind: "standard", SourceKind: "assembly", EmbeddedAssembly: root, Orientation: "front", Scale: 0.5, DisplayStyle: "hlr", Pos: V2(120, 170), ShowLabel: true}
	vExp := &DrawingView{ID: "vExp", Name: "等轴测", Kind: "iso", SourceKind: "assembly", EmbeddedAssembly: root, Orientation: "iso", Scale: 0.5, DisplayStyle: "hlr", Pos: V2(270, 170), ShowLabel: true}
	sh.Views, sh.BOMTables = []*DrawingView{vFront, vExp}, []*BOMTable{{ID: "bom1", ViewID: "vFront", Pos: V2(240, 280), ShowHeader: true}}
	b0 := doc.Rebuild(sh.ID, nil)
	want := map[string]bool{"pin": true, "sub/b1": true, "sub/pLin:b1:1:0": true}
	for ci := 1; ci < 3; ci++ {
		pre := fmt.Sprintf("pCirc:sub:%d", ci)
		want[pre+"/b1"], want[pre+"/pLin:b1:1:0"] = true, true
	}
	if pv := b0.Views["vFront"]; pv == nil || pv.Error != "" || len(pv.CompAnchors) != len(want) {
		t.Fatalf("vFront anchors = %d, want %d (err=%q)", len(pv.CompAnchors), len(want), pv.Error)
	}
	seen := map[string]bool{}
	for _, r := range sh.BOMTables[0].Rows {
		for _, cid := range r.ComponentIDs {
			if !want[cid] || seen[cid] {
				t.Fatalf("unexpected or duplicate BOM ComponentID %q", cid)
			}
			seen[cid] = true
		}
	}
	if len(seen) != len(want) || len(sh.BOMTables[0].Rows) != 2 || len(GenerateAutoBalloons(doc, sh, "vFront", b0, nil)) != 2 {
		t.Fatalf("pattern BOM/balloons mismatch: rows=%d ids=%d", len(sh.BOMTables[0].Rows), len(seen))
	}
	d0 := b0.Views["vExp"].CompAnchors["pCirc:sub:1/b1"].Sub(b0.Views["vExp"].CompAnchors["pin"])
	vExp.Exploded = true
	b1 := doc.Rebuild(sh.ID, nil)
	if d1 := b1.Views["vExp"].CompAnchors["pCirc:sub:1/b1"].Sub(b1.Views["vExp"].CompAnchors["pin"]); d1.Dist(d0) < 20.0 {
		t.Fatalf("outer-patterned rigid subassembly did not explode relative to pin: delta=%.2f", d1.Dist(d0))
	}
}

func TestNestedRigidDrawingRotateExplodeEditAndRoundTrip(t *testing.T) {
	root, _, cTop, cAux := makeTwoLevelRigidDrawingAsm()
	doc := NewDrawingDoc("编辑重开图", "A3", "landscape")
	sh := doc.ActiveSheet()
	vMain := &DrawingView{ID: "vMain", Name: "主视图", Kind: "standard", SourceKind: "assembly", EmbeddedAssembly: root, Orientation: "front", Scale: 0.5, DisplayStyle: "hlr", Pos: V2(120, 180), ShowLabel: true}
	vProj := &DrawingView{ID: "vProj", Name: "投影视图", Kind: "projected", ParentViewID: "vMain", ProjectedDir: "right", SourceKind: "assembly", EmbeddedAssembly: root, Scale: 0.5, DisplayStyle: "hlr", Pos: V2(250, 180), ShowLabel: true}
	sh.Views, sh.BOMTables = []*DrawingView{vMain, vProj}, []*BOMTable{{ID: "bom1", ViewID: "vMain", Pos: V2(240, 280), ShowHeader: true}}
	b0 := doc.Rebuild(sh.ID, nil)
	GenerateAutoBalloons(doc, sh, "vMain", b0, nil)
	gap0 := b0.Views["vMain"].CompAnchors["top/sub/b1"].X - b0.Views["vMain"].CompAnchors["aux/c1"].X
	vMain.Exploded = true
	bExp := doc.Rebuild(sh.ID, nil)
	if d := (bExp.Views["vMain"].CompAnchors["top/sub/b1"].X - bExp.Views["vMain"].CompAnchors["aux/c1"].X) - gap0; math.Abs(d-40.0) > 1.0 {
		t.Fatalf("exploded X delta = %.2f, want ~40.0", d)
	}
	vMain.Exploded, vMain.Orientation = false, "right"
	if bRot := doc.Rebuild(sh.ID, nil); vProj.Orientation != "front" || bRot.Views["vMain"].Error != "" || len(bRot.Views["vProj"].VisibleLines) == 0 {
		t.Fatalf("rotated view failed: projOrient=%q", vProj.Orientation)
	}
	vMain.Orientation, vMain.CustomDir, vMain.CustomUp = "custom", V3(1, 0.5, 1), V3(0, 1, 0)
	if pv := doc.Rebuild(sh.ID, nil).Views["vMain"]; pv == nil || pv.Error != "" || len(pv.VisibleLines) == 0 {
		t.Fatalf("custom rotated view failed: %+v", pv)
	}

	vMain.Orientation, cTop.Pose.Pos.X, cAux.Suppressed = "front", cTop.Pose.Pos.X+40, true
	bEdit := doc.Rebuild(sh.ID, nil)
	if _, exists := bEdit.Views["vMain"].CompAnchors["aux/c1"]; exists || len(sh.BOMTables[0].Rows) != 2 || sh.CheckExport(bEdit) == nil || len(GenerateAutoBalloons(doc, sh, "vMain", bEdit, nil)) != 2 {
		t.Fatalf("suppressed edit rebuild failed: bomRows=%d", len(sh.BOMTables[0].Rows))
	}
	raw, err := MarshalDrawing(doc)
	var hdr struct {
		Version int `json:"version"`
	}
	if err != nil || json.Unmarshal(raw, &hdr) != nil || hdr.Version != nestedDrawingVersion {
		t.Fatalf("MarshalDrawing err=%v version=%d want=%d", err, hdr.Version, nestedDrawingVersion)
	}
	reopened, err := UnmarshalDrawing(raw)
	if err != nil {
		t.Fatalf("UnmarshalDrawing: %v", err)
	}
	rSh, rBuild := reopened.ActiveSheet(), reopened.Rebuild(reopened.ActiveSheet().ID, nil)
	pBefore, pAfter := bEdit.Views["vMain"], rBuild.Views["vMain"]
	if len(rSh.BOMTables[0].Rows) != 2 || len(rSh.Balloons) != 2 || len(pAfter.VisibleLines) != len(pBefore.VisibleLines) ||
		pAfter.BoundsMin.Dist(pBefore.BoundsMin) > 1e-4 || pAfter.BoundsMax.Dist(pBefore.BoundsMax) > 1e-4 {
		t.Fatalf("reopened drawing mismatch: bom=%d bal=%d vis=%d/%d", len(rSh.BOMTables[0].Rows), len(rSh.Balloons), len(pAfter.VisibleLines), len(pBefore.VisibleLines))
	}
	assertValidSVGAndPDF(t, reopened, rSh.ID, rBuild, "滑块", "销轴")
}
