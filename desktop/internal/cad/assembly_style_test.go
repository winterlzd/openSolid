package cad

import (
	"math"
	"strings"
	"testing"
)

func TestProductStyleNormalized(t *testing.T) {
	negZero := math.Copysign(0, -1)
	maxMat := strings.Repeat("a", maxProductMaterialBytes)
	overMat := strings.Repeat("a", maxProductMaterialBytes+1)

	cases := []struct {
		name    string
		in      ProductStyle
		want    ProductStyle
		wantErr bool
	}{
		{
			name: "empty defaults",
			in:   ProductStyle{},
			want: ProductStyle{},
		},
		{
			name: "canonical lowercase color utf8 material and density",
			in:   ProductStyle{Color: "#8fa8c8", Material: "合金钢", Density: 7850},
			want: ProductStyle{Color: "#8fa8c8", Material: "合金钢", Density: 7850},
		},
		{
			name: "uppercase hex trimmed material and negative zero density",
			in:   ProductStyle{Color: "#C4873D", Material: "  6061-T6 铝合金  ", Density: negZero},
			want: ProductStyle{Color: "#c4873d", Material: "6061-T6 铝合金", Density: 0},
		},
		{
			name: "max 4096 byte material allowed",
			in:   ProductStyle{Material: maxMat},
			want: ProductStyle{Material: maxMat},
		},
		{
			name:    "material over 4096 bytes",
			in:      ProductStyle{Material: overMat},
			wantErr: true,
		},
		{
			name:    "short 3-digit hex color",
			in:      ProductStyle{Color: "#abc"},
			wantErr: true,
		},
		{
			name:    "missing hash prefix",
			in:      ProductStyle{Color: "aabbcc"},
			wantErr: true,
		},
		{
			name:    "rgba 8-digit hex",
			in:      ProductStyle{Color: "#11223344"},
			wantErr: true,
		},
		{
			name:    "non-hex color",
			in:      ProductStyle{Color: "#12345g"},
			wantErr: true,
		},
		{
			name:    "padded color rejected",
			in:      ProductStyle{Color: " #112233"},
			wantErr: true,
		},
		{
			name:    "named color rejected",
			in:      ProductStyle{Color: "red"},
			wantErr: true,
		},
		{
			name:    "invalid utf8 material",
			in:      ProductStyle{Material: string([]byte{0xff, 0xfe})},
			wantErr: true,
		},
		{
			name:    "material with newline",
			in:      ProductStyle{Material: "steel\n"},
			wantErr: true,
		},
		{
			name:    "material with tab",
			in:      ProductStyle{Material: "\tsteel"},
			wantErr: true,
		},
		{
			name:    "material with NUL",
			in:      ProductStyle{Material: "steel\x00"},
			wantErr: true,
		},
		{
			name:    "material with C1 control",
			in:      ProductStyle{Material: "steel\u0085"},
			wantErr: true,
		},
		{
			name:    "negative density",
			in:      ProductStyle{Density: -1},
			wantErr: true,
		},
		{
			name:    "NaN density",
			in:      ProductStyle{Density: math.NaN()},
			wantErr: true,
		},
		{
			name:    "Inf density",
			in:      ProductStyle{Density: math.Inf(1)},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.in.Normalized()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Normalized(%+v) = %+v, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Normalized(%+v) unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("Normalized(%+v) = %+v, want %+v", tc.in, got, tc.want)
			}
			if got.Density == 0 && math.Signbit(got.Density) {
				t.Fatalf("Normalized(%+v) left negative zero density", tc.in)
			}
		})
	}
}

func TestExactAssemblyStyleDiffReuseAndOverride(t *testing.T) {
	cases := []struct {
		name       string
		setup      func() *AssemblyDoc
		wantParts  int
		wantNames  []string
		wantStyles []ProductStyle
		wantInst   []int
	}{
		{
			name: "identical style and case-folded hex reuse same definition",
			setup: func() *AssemblyDoc {
				b1 := NewPresetPart("block")
				b2 := NewPresetPart("block")
				asm := NewAssemblyDoc("复用")
				asm.Components = []*AssemblyComponent{
					{ID: "c1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: b1, Pose: IdentityPose(), Fixed: true, Color: "#AABBCC", Material: "铝合金", Density: 2700},
					{ID: "c2", Name: "块<2>", PartName: "方块", InstanceNum: 2, EmbeddedPart: b1, Pose: Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Color: "#aabbcc", Material: "铝合金", Density: 2700},
					{ID: "c3", Name: "块<3>", PartName: "方块", InstanceNum: 3, EmbeddedPart: b2, Pose: Pose{Pos: V3(100, 0, 0), Rot: IdentityQuat()}, Fixed: true, Color: "#aabbcc", Material: " 铝合金 ", Density: 2700},
				}
				return asm
			},
			wantParts:  1,
			wantNames:  []string{"方块"},
			wantStyles: []ProductStyle{{Color: "#aabbcc", Material: "铝合金", Density: 2700}},
			wantInst:   []int{0, 0, 0},
		},
		{
			name: "same part different color splits definition and keeps name",
			setup: func() *AssemblyDoc {
				b := NewPresetPart("block")
				asm := NewAssemblyDoc("颜色差异")
				asm.Components = []*AssemblyComponent{
					{ID: "c1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true, Color: "#112233", Material: "钢", Density: 7850},
					{ID: "c2", Name: "块<2>", PartName: "方块", InstanceNum: 2, EmbeddedPart: b, Pose: Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Color: "#445566", Material: "钢", Density: 7850},
				}
				return asm
			},
			wantParts: 2,
			wantNames: []string{"方块", "方块"},
			wantStyles: []ProductStyle{
				{Color: "#112233", Material: "钢", Density: 7850},
				{Color: "#445566", Material: "钢", Density: 7850},
			},
			wantInst: []int{0, 1},
		},
		{
			name: "same part different material splits definition and keeps name",
			setup: func() *AssemblyDoc {
				b := NewPresetPart("block")
				asm := NewAssemblyDoc("材料差异")
				asm.Components = []*AssemblyComponent{
					{ID: "c1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true, Color: "#112233", Material: "304", Density: 7850},
					{ID: "c2", Name: "块<2>", PartName: "方块", InstanceNum: 2, EmbeddedPart: b, Pose: Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Color: "#112233", Material: "316L", Density: 7850},
				}
				return asm
			},
			wantParts: 2,
			wantNames: []string{"方块", "方块"},
			wantStyles: []ProductStyle{
				{Color: "#112233", Material: "304", Density: 7850},
				{Color: "#112233", Material: "316L", Density: 7850},
			},
			wantInst: []int{0, 1},
		},
		{
			name: "same part different density splits definition and keeps name",
			setup: func() *AssemblyDoc {
				b := NewPresetPart("block")
				asm := NewAssemblyDoc("密度差异")
				asm.Components = []*AssemblyComponent{
					{ID: "c1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true, Color: "#112233", Material: "合金", Density: 2700},
					{ID: "c2", Name: "块<2>", PartName: "方块", InstanceNum: 2, EmbeddedPart: b, Pose: Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Color: "#112233", Material: "合金", Density: 7850},
				}
				return asm
			},
			wantParts: 2,
			wantNames: []string{"方块", "方块"},
			wantStyles: []ProductStyle{
				{Color: "#112233", Material: "合金", Density: 2700},
				{Color: "#112233", Material: "合金", Density: 7850},
			},
			wantInst: []int{0, 1},
		},
		{
			name: "parent sub-assembly color override propagates to leaf style",
			setup: func() *AssemblyDoc {
				b := NewPresetPart("block")
				sub1 := NewAssemblyDoc("子装配")
				sub1.Components = []*AssemblyComponent{
					{ID: "b1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true, Color: "#111111", Material: "铝合金", Density: 2700},
				}
				sub2 := NewAssemblyDoc("子装配")
				sub2.Components = []*AssemblyComponent{
					{ID: "b1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: b, Pose: IdentityPose(), Fixed: true, Color: "#111111", Material: "铝合金", Density: 2700},
				}
				asm := NewAssemblyDoc("上层覆盖")
				asm.Components = []*AssemblyComponent{
					{ID: "s1", Name: "子装<1>", PartName: "子装配", InstanceNum: 1, EmbeddedAssembly: sub1, Pose: IdentityPose(), Fixed: true, Color: "#FF8800"},
					{ID: "s2", Name: "子装<2>", PartName: "子装配", InstanceNum: 2, EmbeddedAssembly: sub2, Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true},
				}
				return asm
			},
			wantParts: 2,
			wantNames: []string{"方块", "方块"},
			wantStyles: []ProductStyle{
				{Color: "#ff8800", Material: "铝合金", Density: 2700},
				{Color: "#111111", Material: "铝合金", Density: 2700},
			},
			wantInst: []int{0, 1},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asm := tc.setup()
			build := asm.Rebuild(nil)
			plan, err := asm.ExactAssembly(build)
			if err != nil {
				t.Fatalf("ExactAssembly failed: %v", err)
			}
			if len(plan.Parts) != tc.wantParts || len(plan.PartNames) != tc.wantParts || len(plan.Styles) != tc.wantParts {
				t.Fatalf("counts Parts=%d Names=%d Styles=%d, want %d", len(plan.Parts), len(plan.PartNames), len(plan.Styles), tc.wantParts)
			}
			for i := range tc.wantNames {
				if plan.PartNames[i] != tc.wantNames[i] {
					t.Fatalf("PartNames[%d] = %q, want %q", i, plan.PartNames[i], tc.wantNames[i])
				}
				if plan.Styles[i] != tc.wantStyles[i] {
					t.Fatalf("Styles[%d] = %+v, want %+v", i, plan.Styles[i], tc.wantStyles[i])
				}
			}
			if len(plan.Instances) != len(tc.wantInst) {
				t.Fatalf("len(Instances) = %d, want %d", len(plan.Instances), len(tc.wantInst))
			}
			for i, wp := range tc.wantInst {
				if plan.Instances[i].Part != wp {
					t.Fatalf("Instances[%d].Part = %d, want %d", i, plan.Instances[i].Part, wp)
				}
			}
		})
	}
}

func TestImportedAssemblyStyleRoundTrip(t *testing.T) {
	part := makeSolidOSM1ImportedBody(t, "Bracket", 20, 15, 10, []byte("BREP-BRACKET-STYLE"))

	roots := []ImportedNode{
		{
			Name:  "Bracket_Al",
			Part:  0,
			Pose:  IdentityPose(),
			Style: ProductStyle{Color: "#C4873D", Material: "6061-T6 铝合金", Density: 2700},
		},
		{
			Name:  "Bracket_Default",
			Part:  0,
			Pose:  Pose{Pos: V3(40, 0, 0), Rot: IdentityQuat()},
			Style: ProductStyle{}, // unspecified -> keep defaults
		},
		{
			Name:  "Painted_Group",
			Part:  -1,
			Pose:  Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()},
			Style: ProductStyle{Color: "#1234AB"}, // group color overrides child color
			Children: []ImportedNode{
				{
					Name:  "Bracket_In_Group",
					Part:  0,
					Pose:  IdentityPose(),
					Style: ProductStyle{Color: "#fedcba", Material: "304 不锈钢", Density: 7930},
				},
			},
		},
	}

	asm, err := NewImportedAssembly("样式导入装配", []*ImportedBody{part}, roots)
	if err != nil {
		t.Fatalf("NewImportedAssembly failed: %v", err)
	}

	// Verify restored component fields before save.
	if got := asm.Components[0]; got.Color != "#c4873d" || got.Material != "6061-T6 铝合金" || got.Density != 2700 {
		t.Fatalf("comp[0] style = (%q, %q, %g), want (#c4873d, 6061-T6 铝合金, 2700)", got.Color, got.Material, got.Density)
	}
	if got := asm.Components[1]; got.Color != "" || got.Material != "" || got.Density != 7850 {
		t.Fatalf("comp[1] default style = (%q, %q, %g), want (\"\", \"\", 7850)", got.Color, got.Material, got.Density)
	}
	if got := asm.Components[2]; got.Color != "#1234ab" || got.Material != "" || got.Density != 7850 {
		t.Fatalf("group comp[2] style = (%q, %q, %g), want (#1234ab, \"\", 7850)", got.Color, got.Material, got.Density)
	}

	// Save -> reopen -> rebuild -> exact plan.
	raw, err := MarshalAssembly(asm)
	if err != nil {
		t.Fatalf("MarshalAssembly failed: %v", err)
	}
	reopened, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatalf("UnmarshalAssembly failed: %v", err)
	}
	build := reopened.Rebuild(nil)
	if err := reopened.CheckModel(build); err != nil {
		t.Fatalf("CheckModel failed: %v", err)
	}
	plan, err := reopened.ExactAssembly(build)
	if err != nil {
		t.Fatalf("ExactAssembly failed: %v", err)
	}

	wantStyles := []ProductStyle{
		{Color: "#c4873d", Material: "6061-T6 铝合金", Density: 2700},
		{Color: "", Material: "", Density: 7850},
		{Color: "#1234ab", Material: "304 不锈钢", Density: 7930},
	}
	if len(plan.Parts) != 3 || len(plan.Styles) != 3 {
		t.Fatalf("len(Parts)/len(Styles) = %d/%d, want 3/3", len(plan.Parts), len(plan.Styles))
	}
	for i, ws := range wantStyles {
		if plan.PartNames[i] != "Bracket" {
			t.Fatalf("PartNames[%d] = %q, want Bracket", i, plan.PartNames[i])
		}
		if plan.Styles[i] != ws {
			t.Fatalf("Styles[%d] = %+v, want %+v", i, plan.Styles[i], ws)
		}
		if plan.Instances[i].Part != i {
			t.Fatalf("Instances[%d].Part = %d, want %d", i, plan.Instances[i].Part, i)
		}
	}
}

func TestAssemblyStyleInvalidMetadata(t *testing.T) {
	t.Run("ExactAssembly rejects invalid leaf metadata with component label", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*AssemblyComponent)
		}{
			{"bad color", func(c *AssemblyComponent) { c.Color = "rgb(1,2,3)" }},
			{"short color", func(c *AssemblyComponent) { c.Color = "#fff" }},
			{"control char material", func(c *AssemblyComponent) { c.Material = "钢\r\n" }},
			{"invalid utf8 material", func(c *AssemblyComponent) { c.Material = string([]byte{0xc3, 0x28}) }},
			{"oversized material", func(c *AssemblyComponent) { c.Material = strings.Repeat("x", maxProductMaterialBytes+1) }},
			{"negative density", func(c *AssemblyComponent) { c.Density = -5 }},
			{"NaN density", func(c *AssemblyComponent) { c.Density = math.NaN() }},
			{"Inf density", func(c *AssemblyComponent) { c.Density = math.Inf(-1) }},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				asm := NewAssemblyDoc("失效元数据")
				asm.Components = []*AssemblyComponent{
					{ID: "badMetaID", Name: "异常件<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: NewPresetPart("block"), Pose: IdentityPose(), Fixed: true},
				}
				build := asm.Rebuild(nil)
				tc.mutate(build.Components[0].Comp)
				_, err := asm.ExactAssembly(build)
				if err == nil {
					t.Fatalf("expected ExactAssembly error for %s", tc.name)
				}
				if !strings.Contains(err.Error(), "异常件<1>") || !strings.Contains(err.Error(), "badMetaID") {
					t.Fatalf("error %q should identify failing component", err.Error())
				}
			})
		}

		// Suppressed component with invalid metadata must not block export.
		asm := NewAssemblyDoc("压缩失效件")
		asm.Components = []*AssemblyComponent{
			{ID: "ok1", Name: "正常件<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: NewPresetPart("block"), Pose: IdentityPose(), Fixed: true, Color: "#aabbcc"},
			{ID: "supBad", Name: "压缩异常件<1>", PartName: "方块", InstanceNum: 2, EmbeddedPart: NewPresetPart("block"), Pose: Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Suppressed: true, Color: "invalid"},
		}
		if _, err := asm.ExactAssembly(asm.Rebuild(nil)); err != nil {
			t.Fatalf("suppressed invalid metadata should be ignored, got: %v", err)
		}
	})

	t.Run("NewImportedAssembly rejects invalid node style and group material/density", func(t *testing.T) {
		part := makeSolidOSM1ImportedBody(t, "Pin", 10, 10, 10, []byte("BREP-PIN"))
		cases := []struct {
			name  string
			roots []ImportedNode
		}{
			{
				name: "leaf invalid color",
				roots: []ImportedNode{
					{Name: "BadLeaf", Part: 0, Pose: IdentityPose(), Style: ProductStyle{Color: "#12345"}},
				},
			},
			{
				name: "leaf control char material",
				roots: []ImportedNode{
					{Name: "BadMat", Part: 0, Pose: IdentityPose(), Style: ProductStyle{Material: "A\x00B"}},
				},
			},
			{
				name: "leaf negative density",
				roots: []ImportedNode{
					{Name: "BadDens", Part: 0, Pose: IdentityPose(), Style: ProductStyle{Density: -10}},
				},
			},
			{
				name: "group invalid color",
				roots: []ImportedNode{
					{
						Name:     "BadGroupColor",
						Part:     -1,
						Pose:     IdentityPose(),
						Style:    ProductStyle{Color: "blue"},
						Children: []ImportedNode{{Name: "P1", Part: 0, Pose: IdentityPose()}},
					},
				},
			},
			{
				name: "group material forbidden",
				roots: []ImportedNode{
					{
						Name:     "BadGroupMat",
						Part:     -1,
						Pose:     IdentityPose(),
						Style:    ProductStyle{Color: "#112233", Material: "合金钢"},
						Children: []ImportedNode{{Name: "P1", Part: 0, Pose: IdentityPose()}},
					},
				},
			},
			{
				name: "group density forbidden",
				roots: []ImportedNode{
					{
						Name:     "BadGroupDens",
						Part:     -1,
						Pose:     IdentityPose(),
						Style:    ProductStyle{Color: "#112233", Density: 7850},
						Children: []ImportedNode{{Name: "P1", Part: 0, Pose: IdentityPose()}},
					},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := NewImportedAssembly("非法导入", []*ImportedBody{part}, tc.roots); err == nil {
					t.Fatalf("expected NewImportedAssembly error for %s", tc.name)
				}
			})
		}
	})
}
