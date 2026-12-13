package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

var (
	stepDerivedUnitRe = regexp.MustCompile(`DERIVED_UNIT\s*\(`)
	stepMassExpRe     = regexp.MustCompile(`DERIVED_UNIT_ELEMENT\s*\(\s*#\d+\s*,\s*1(?:\.0*)?\s*\)`)
	stepLengthExpRe   = regexp.MustCompile(`DERIVED_UNIT_ELEMENT\s*\(\s*#\d+\s*,\s*-3(?:\.0*)?\s*\)`)
)

func roundTripAssemblySTEP(t *testing.T, name string, plan *cad.ExactAssemblyPlan) *cad.AssemblyDoc {
	t.Helper()
	var buf bytes.Buffer
	if _, err := EvaluateAssembly(plan, "step", &buf); err != nil {
		t.Fatalf("EvaluateAssembly(%s): %v", name, err)
	}
	flat := strings.NewReplacer("\r", "", "\n", "").Replace(buf.String())
	if !stepDerivedUnitRe.MatchString(flat) || !stepMassExpRe.MatchString(flat) || !stepLengthExpRe.MatchString(flat) {
		t.Fatalf("%s STEP missing density derived unit (mass 1, length -3)", name)
	}
	if strings.Contains(strings.ToLower(flat), "opensolid_material_") {
		t.Fatalf("%s STEP leaked temporary material name", name)
	}
	path := filepath.Join(t.TempDir(), name+".step")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write %s step: %v", name, err)
	}
	imp, err := ImportAssembly(path)
	if err != nil {
		t.Fatalf("ImportAssembly(%s): %v", name, err)
	}
	return imp
}

func collectAssemblyLeaves(doc *cad.AssemblyDoc) (leaves []*cad.AssemblyComponent) {
	for _, c := range doc.Components {
		if c.EmbeddedAssembly != nil {
			leaves = append(leaves, collectAssemblyLeaves(c.EmbeddedAssembly)...)
		} else {
			leaves = append(leaves, c)
		}
	}
	return leaves
}

func assertLeafStyle(t *testing.T, got *cad.AssemblyComponent, want cad.ProductStyle) {
	t.Helper()
	if got.Color != want.Color || got.Material != want.Material || math.Abs(got.Density-want.Density) > 1e-6 {
		t.Errorf("%s style = {Color:%q Material:%q Density:%g}, want %+v",
			got.Name, got.Color, got.Material, got.Density, want)
	}
}

func TestSTEPProductStyle(t *testing.T) {
	requireOCCT(t)

	t.Run("rigid-guide", func(t *testing.T) {
		_, plan, _ := loadRigidGuideCase(t)
		imp := roundTripAssemblySTEP(t, "rigid-guide", plan)

		wantByPart := map[string]cad.ProductStyle{
			"安装板": {Color: "#829ab0", Material: "合金钢", Density: 7850},
			"销轴":  {Color: "#c9d3d8", Material: "合金钢", Density: 7850},
			"轴套":  {Color: "#d4a45f", Material: "黄铜", Density: 8500},
		}
		leaves := collectAssemblyLeaves(imp)
		if len(leaves) != 6 {
			t.Fatalf("leaf count = %d, want 6", len(leaves))
		}
		partDocs, counts := map[string]*cad.Document{}, map[string]int{}
		for _, leaf := range leaves {
			want, ok := wantByPart[leaf.PartName]
			if !ok {
				t.Fatalf("unexpected part %q", leaf.PartName)
			}
			assertLeafStyle(t, leaf, want)
			if prev, exists := partDocs[leaf.PartName]; exists && prev != leaf.EmbeddedPart {
				t.Errorf("part %q not shared across instances", leaf.PartName)
			}
			partDocs[leaf.PartName] = leaf.EmbeddedPart
			counts[leaf.PartName]++
		}
		for part := range wantByPart {
			if counts[part] != 2 {
				t.Errorf("part %q instance count = %d, want 2", part, counts[part])
			}
		}
	})

	t.Run("edge-styles", func(t *testing.T) {
		_, plan, _ := buildRotatedStatesCase(t)
		styles := []cad.ProductStyle{
			{Color: "#000000", Material: "特种钢", Density: 7850},
			{Color: "#ffffff", Material: "特种钢", Density: 8125.5},
			{Color: "#12ab34", Material: strings.Repeat("高强钛合金", 10) + `'A'"B"\C`, Density: 4430.25},
		}
		base := plan.Parts[0]
		plan.Parts, plan.PartNames, plan.Styles = []*cad.ExactPlan{base, base, base}, []string{"Block", "Block", "Block"}, styles
		wantByName := make(map[string]cad.ProductStyle, len(styles))
		for i := range plan.Instances {
			plan.Instances[i].Part = i
			wantByName[plan.Instances[i].Name] = styles[i]
		}

		leaves := collectAssemblyLeaves(roundTripAssemblySTEP(t, "edge-styles", plan))
		distinctDocs := map[*cad.Document]struct{}{}
		for _, leaf := range leaves {
			want, ok := wantByName[leaf.Name]
			if !ok {
				t.Fatalf("unexpected instance %q", leaf.Name)
			}
			assertLeafStyle(t, leaf, want)
			distinctDocs[leaf.EmbeddedPart] = struct{}{}
			delete(wantByName, leaf.Name)
		}
		if len(leaves) != len(styles) || len(wantByName) != 0 || len(distinctDocs) != len(styles) {
			t.Fatalf("leaves=%d unmatched=%d distinctDocs=%d want=%d", len(leaves), len(wantByName), len(distinctDocs), len(styles))
		}
	})
}
