package cad

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func testLeafComp(id string) *AssemblyComponent {
	return &AssemblyComponent{
		ID:           id,
		Name:         "方块<" + id + ">",
		PartName:     "方块",
		InstanceNum:  1,
		EmbeddedPart: NewPresetPart("block"),
		Pose:         IdentityPose(),
	}
}

func testSubAsm(title string, comps ...*AssemblyComponent) *AssemblyDoc {
	a := NewAssemblyDoc(title)
	a.Components = comps
	return a
}

func testDrawingWithAssembly(asm *AssemblyDoc) *DrawingDoc {
	d := NewDrawingDoc("工程图", "A3", "landscape")
	sh := d.ActiveSheet()
	sh.Views = []*DrawingView{{
		ID:               "v1",
		Name:             "主视图",
		Kind:             "standard",
		SourceKind:       "assembly",
		EmbeddedAssembly: asm,
		Orientation:      "front",
		DisplayStyle:     "hlr",
	}}
	return d
}

func TestNestedAssemblyAndDrawingRoundTripAndVersions(t *testing.T) {
	// MateRef must remain comparable.
	r1 := MateRef{ComponentID: "s1", SubPath: "sub/p1", RefKind: "face"}
	r2 := MateRef{ComponentID: "s1", SubPath: "sub/p1", RefKind: "face"}
	r3 := MateRef{ComponentID: "s1", SubPath: "sub/p2", RefKind: "face"}
	if r1 != r2 || r1 == r3 {
		t.Fatalf("MateRef comparability mismatch")
	}

	// Shared rigid snapshot reused across sibling components + suppressed leaf without EmbeddedPart.
	shared := testSubAsm("子装",
		testLeafComp("p1"),
		&AssemblyComponent{ID: "p2", Name: "压缩件", Suppressed: true, Pose: IdentityPose()},
	)
	shared.Patterns = []*ComponentPattern{{
		ID: "pat1", Name: "阵列1", Kind: "linear", SourceIDs: []string{"p1"}, Count1: 2, Count2: 1,
	}}
	root := testSubAsm("总装",
		&AssemblyComponent{ID: "s1", Name: "子装<1>", EmbeddedAssembly: shared, Pose: IdentityPose()},
		&AssemblyComponent{ID: "s2", Name: "子装<2>", EmbeddedAssembly: shared, Pose: IdentityPose()},
	)
	root.Mates = []*Mate{
		{
			ID: "m1", Name: "配合1", Kind: MateCoincident,
			RefA: MateRef{ComponentID: "s1", SubPath: "p1", RefKind: "face"},
			RefB: MateRef{ComponentID: "s2", SubPath: "pat1:p1:1:0", RefKind: "face"},
		},
		// Repairable external missing component / leaf path is allowed at IO time.
		{
			ID: "m2", Name: "外部缺失", Kind: MateCoincident,
			RefA: MateRef{ComponentID: "missingComp", SubPath: "goneSub/goneLeaf", RefKind: "face"},
			RefB: MateRef{ComponentID: "s1", SubPath: "missingLeaf", RefKind: "face"},
		},
	}

	raw, err := MarshalAssembly(root)
	if err != nil {
		t.Fatalf("MarshalAssembly: %v", err)
	}
	got, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatalf("UnmarshalAssembly: %v", err)
	}
	if got.Version != 4 {
		t.Fatalf("nested .osa version = %d, want 4", got.Version)
	}
	if len(got.Components) != 2 || got.Components[0].EmbeddedAssembly == nil || got.Components[1].EmbeddedAssembly == nil {
		t.Fatalf("expected 2 sibling sub-assemblies after round-trip")
	}
	if got.Mates[0].RefB.SubPath != "pat1:p1:1:0" {
		t.Fatalf("SubPath round-trip = %q", got.Mates[0].RefB.SubPath)
	}

	// Drawing wrapping nested assembly must write v8 and round-trip.
	drw := testDrawingWithAssembly(root)
	drawRaw, err := MarshalDrawing(drw)
	if err != nil {
		t.Fatalf("MarshalDrawing: %v", err)
	}
	drw2, err := UnmarshalDrawing(drawRaw)
	if err != nil {
		t.Fatalf("UnmarshalDrawing: %v", err)
	}
	if drw2.Version != 8 {
		t.Fatalf("nested .osdrw version = %d, want 8", drw2.Version)
	}

	// Empty root assembly remains valid and stays v1.
	emptyRaw, err := MarshalAssembly(NewAssemblyDoc("空总装"))
	if err != nil {
		t.Fatalf("MarshalAssembly(empty): %v", err)
	}
	emptyGot, err := UnmarshalAssembly(emptyRaw)
	if err != nil || emptyGot.Version != 1 {
		t.Fatalf("empty root round-trip: ver=%d err=%v", emptyGot.Version, err)
	}

	// Old versions must not silently accept new fields; future versions rejected.
	for _, oldVer := range []int{1, 2, 3} {
		tampered := bytes.Replace(raw, []byte(`"version": 4`), []byte(fmt.Sprintf(`"version": %d`, oldVer)), 1)
		if _, err := UnmarshalAssembly(tampered); err == nil {
			t.Fatalf("expected .osa v%d with nested fields to be rejected", oldVer)
		}
	}
	if _, err := UnmarshalAssembly(bytes.Replace(raw, []byte(`"version": 4`), []byte(fmt.Sprintf(`"version": %d`, AssemblyVersion+1)), 1)); err == nil {
		t.Fatal("expected future .osa version to be rejected")
	}

	// Flat assembly carrying SubPath alone also requires .osa v4 and .osdrw v8.
	subPathOnly := testSubAsm("仅子路径", testLeafComp("c1"), testLeafComp("c2"))
	subPathOnly.Mates = []*Mate{{
		ID: "m1", Name: "m1", Kind: MateCoincident,
		RefA: MateRef{ComponentID: "c1", SubPath: "leaf", RefKind: "face"},
		RefB: MateRef{ComponentID: "c2", RefKind: "face"},
	}}
	spRaw, err := MarshalAssembly(subPathOnly)
	if err != nil {
		t.Fatalf("MarshalAssembly(subPathOnly): %v", err)
	}
	if spGot, err := UnmarshalAssembly(spRaw); err != nil || spGot.Version != 4 {
		t.Fatalf("subPathOnly round-trip: ver=%d err=%v", spGot.Version, err)
	}
	if _, err := UnmarshalAssembly(bytes.Replace(spRaw, []byte(`"version": 4`), []byte(`"version": 3`), 1)); err == nil {
		t.Fatalf("expected .osa v3 with subPath to be rejected")
	}

	for _, oldVer := range []int{2, 5, 7} {
		tampered := bytes.Replace(drawRaw, []byte(`"version": 8`), []byte(fmt.Sprintf(`"version": %d`, oldVer)), 1)
		if _, err := UnmarshalDrawing(tampered); err == nil {
			t.Fatalf("expected .osdrw v%d with nested assembly to be rejected", oldVer)
		}
	}
	if _, err := UnmarshalDrawing(bytes.Replace(drawRaw, []byte(`"version": 8`), []byte(fmt.Sprintf(`"version": %d`, DrawingVersion+1)), 1)); err == nil {
		t.Fatal("expected future .osdrw version to be rejected")
	}

	// Legacy flat drawing v2 with flat assembly stays v2 and loads cleanly.
	flatDrw := testDrawingWithAssembly(testSubAsm("平面", testLeafComp("c1")))
	flatRaw, err := MarshalDrawing(flatDrw)
	if err != nil {
		t.Fatalf("MarshalDrawing(flat): %v", err)
	}
	if gotFlat, err := UnmarshalDrawing(flatRaw); err != nil || gotFlat.Version != 2 {
		t.Fatalf("flat drawing round-trip: ver=%d err=%v", gotFlat.Version, err)
	}
}

func TestCheckAssemblyTreeReadOnly(t *testing.T) {
	sub := &AssemblyDoc{
		Title: "子装",
		Components: []*AssemblyComponent{{
			ID:           "p1",
			Name:         "p1",
			EmbeddedPart: NewPresetPart("block"),
			Pose:         Pose{Rot: Quat{X: 0, Y: 0, Z: 0, W: 2}}, // unnormalized
		}},
	}
	root := &AssemblyDoc{
		Title: "总装",
		Components: []*AssemblyComponent{{
			ID:               "s1",
			Name:             "s1",
			EmbeddedAssembly: sub,
			Pose:             Pose{Rot: Quat{X: 0, Y: 0, Z: 0, W: 3}}, // unnormalized
		}},
	}
	before, _ := json.Marshal(root)
	if err := checkAssemblyTree(root); err != nil {
		t.Fatalf("checkAssemblyTree: %v", err)
	}
	after, _ := json.Marshal(root)
	if !bytes.Equal(before, after) || root.Version != 0 || root.Mates != nil || sub.Units != "" || sub.Components[0].Density != 0 {
		t.Fatalf("checkAssemblyTree mutated input")
	}
}

func TestCheckAssemblyTreeCyclesAndDepth(t *testing.T) {
	// Self-cycle and indirect 2-cycle must fail in checkAssemblyTree, MarshalAssembly, and MarshalDrawing.
	self := NewAssemblyDoc("自环")
	self.Components = []*AssemblyComponent{{ID: "s1", Name: "s1", EmbeddedAssembly: self}}

	a := NewAssemblyDoc("A")
	b := NewAssemblyDoc("B")
	a.Components = []*AssemblyComponent{{ID: "sb", Name: "sb", EmbeddedAssembly: b}}
	b.Components = []*AssemblyComponent{{ID: "sa", Name: "sa", EmbeddedAssembly: a}}

	for name, doc := range map[string]*AssemblyDoc{"self": self, "two-cycle": a} {
		if err := checkAssemblyTree(doc); err == nil {
			t.Fatalf("%s: checkAssemblyTree should fail", name)
		}
		if _, err := MarshalAssembly(doc); err == nil {
			t.Fatalf("%s: MarshalAssembly should fail", name)
		}
		if _, err := MarshalDrawing(testDrawingWithAssembly(doc)); err == nil {
			t.Fatalf("%s: MarshalDrawing should fail", name)
		}
	}

	// Build depth chain: depth 8 allowed, depth 9 rejected.
	buildChain := func(levels int) *AssemblyDoc {
		cur := testSubAsm("leaf", testLeafComp("p1"))
		for i := levels; i >= 1; i-- {
			cur = testSubAsm(fmt.Sprintf("L%d", i), &AssemblyComponent{
				ID:               fmt.Sprintf("s%d", i),
				Name:             fmt.Sprintf("s%d", i),
				EmbeddedAssembly: cur,
				Pose:             IdentityPose(),
			})
		}
		return cur
	}
	ok8 := buildChain(maxSubAssemblyDepth)
	if err := checkAssemblyTree(ok8); err != nil {
		t.Fatalf("depth %d should pass: %v", maxSubAssemblyDepth, err)
	}
	if raw, err := MarshalAssembly(ok8); err != nil {
		t.Fatalf("MarshalAssembly depth %d: %v", maxSubAssemblyDepth, err)
	} else if _, err := UnmarshalAssembly(raw); err != nil {
		t.Fatalf("UnmarshalAssembly depth %d: %v", maxSubAssemblyDepth, err)
	}

	bad9 := buildChain(maxSubAssemblyDepth + 1)
	if err := checkAssemblyTree(bad9); err == nil {
		t.Fatalf("depth %d should fail", maxSubAssemblyDepth+1)
	}
	if _, err := MarshalAssembly(bad9); err == nil {
		t.Fatalf("MarshalAssembly depth %d should fail", maxSubAssemblyDepth+1)
	}
	if _, err := MarshalDrawing(testDrawingWithAssembly(bad9)); err == nil {
		t.Fatalf("MarshalDrawing depth %d should fail", maxSubAssemblyDepth+1)
	}
}

func TestCheckAssemblyTreeComponentLimitsAndFlatExemption(t *testing.T) {
	// Existing flat assembly with >4096 components must NOT be rejected.
	flat := NewAssemblyDoc("大型平面")
	flat.Components = make([]*AssemblyComponent, maxAssemblyComponents+5)
	for i := range flat.Components {
		flat.Components[i] = &AssemblyComponent{ID: fmt.Sprintf("c%d", i), Name: "p", Pose: IdentityPose()}
	}
	if err := checkAssemblyTree(flat); err != nil {
		t.Fatalf("flat assembly with %d components should pass: %v", len(flat.Components), err)
	}

	// Nested assembly hitting 4096 passes, 4097 fails (via internal pattern expansion).
	makeNestedWithPat := func(count1 int) *AssemblyDoc {
		sub := testSubAsm("子装", testLeafComp("p1"))
		sub.Patterns = []*ComponentPattern{{
			ID: "pat", Name: "阵列", Kind: "linear", SourceIDs: []string{"p1"}, Count1: count1, Count2: 1,
		}}
		return testSubAsm("总装", &AssemblyComponent{ID: "s1", Name: "s1", EmbeddedAssembly: sub, Pose: IdentityPose()})
	}
	// s1 (1) + p1 (1) + (4094 extra) = 4096
	if err := checkAssemblyTree(makeNestedWithPat(4095)); err != nil {
		t.Fatalf("4096 expanded nested components should pass: %v", err)
	}
	// s1 (1) + p1 (1) + (4095 extra) = 4097
	if err := checkAssemblyTree(makeNestedWithPat(4096)); err == nil {
		t.Fatalf("4097 expanded nested components should fail")
	}
	// Overflow-huge pattern count must fail cleanly.
	overflow := makeNestedWithPat(1 << 30)
	overflow.Components[0].EmbeddedAssembly.Patterns[0].Count2 = 1 << 30
	if err := checkAssemblyTree(overflow); err == nil {
		t.Fatalf("overflow pattern count should fail")
	}
}

func TestCheckAssemblyTreeStructuralAndMateRules(t *testing.T) {
	part := NewPresetPart("block")
	validSub := func() *AssemblyDoc { return testSubAsm("子装", testLeafComp("p1")) }

	cases := []struct {
		name string
		doc  *AssemblyDoc
		want bool // true = expect error
	}{
		{
			name: "sub with EmbeddedPart",
			doc: testSubAsm("r", &AssemblyComponent{
				ID: "s1", Name: "s1", EmbeddedAssembly: validSub(), EmbeddedPart: part,
			}),
			want: true,
		},
		{
			name: "sub with ConfigurationID",
			doc: testSubAsm("r", &AssemblyComponent{
				ID: "s1", Name: "s1", EmbeddedAssembly: validSub(), ConfigurationID: "cfg1",
			}),
			want: true,
		},
		{
			name: "empty sub layer",
			doc: testSubAsm("r", &AssemblyComponent{
				ID: "s1", Name: "s1", EmbeddedAssembly: NewAssemblyDoc("空子装"),
			}),
			want: true,
		},
		{
			name: "unsuppressed leaf without EmbeddedPart in sub (even with SourcePath)",
			doc: testSubAsm("r", &AssemblyComponent{
				ID: "s1", Name: "s1",
				EmbeddedAssembly: testSubAsm("子装", &AssemblyComponent{
					ID: "p1", Name: "p1", SourcePath: "external.osd", SourceDocID: "tab1",
				}),
			}),
			want: true,
		},
		{
			name: "slash in component ID",
			doc: testSubAsm("r", &AssemblyComponent{
				ID: "a/b", Name: "s1", EmbeddedAssembly: validSub(),
			}),
			want: true,
		},
		{
			name: "slash in sub pattern ID",
			doc: func() *AssemblyDoc {
				sub := validSub()
				sub.Patterns = []*ComponentPattern{{ID: "p/1", Name: "pat", Kind: "linear", SourceIDs: []string{"p1"}, Count1: 2}}
				return testSubAsm("r", &AssemblyComponent{ID: "s1", Name: "s1", EmbeddedAssembly: sub})
			}(),
			want: true,
		},
		{
			name: "self-mate on same rigid sub-assembly",
			doc: func() *AssemblyDoc {
				a := testSubAsm("r", &AssemblyComponent{ID: "s1", Name: "s1", EmbeddedAssembly: validSub()})
				a.Mates = []*Mate{{
					ID: "m1", Name: "m1", Kind: MateCoincident,
					RefA: MateRef{ComponentID: "s1", SubPath: "p1", RefKind: "face"},
					RefB: MateRef{ComponentID: "s1", SubPath: "p2", RefKind: "face"},
				}}
				return a
			}(),
			want: true,
		},
		{
			name: "symmetric self-mate all on same sub-assembly",
			doc: func() *AssemblyDoc {
				a := testSubAsm("r", &AssemblyComponent{ID: "s1", Name: "s1", EmbeddedAssembly: validSub()})
				a.Mates = []*Mate{{
					ID: "m1", Name: "m1", Kind: MateSymmetric,
					RefA: MateRef{ComponentID: "s1", SubPath: "p1", RefKind: "face"},
					RefB: MateRef{ComponentID: "s1", SubPath: "p2", RefKind: "face"},
					RefC: &MateRef{ComponentID: "s1", SubPath: "p3", RefKind: "plane"},
				}}
				return a
			}(),
			want: true,
		},
		{
			name: "symmetric sub-assembly about assembly plane is valid",
			doc: func() *AssemblyDoc {
				a := testSubAsm("r", &AssemblyComponent{ID: "s1", Name: "s1", EmbeddedAssembly: validSub()})
				a.Mates = []*Mate{{
					ID: "m1", Name: "m1", Kind: MateSymmetric,
					RefA: MateRef{ComponentID: "s1", SubPath: "p1", RefKind: "face"},
					RefB: MateRef{ComponentID: "s1", SubPath: "p2", RefKind: "face"},
					RefC: &MateRef{ComponentID: "", RefKind: "plane"},
				}}
				return a
			}(),
			want: false,
		},
	}

	for _, tc := range cases {
		err := checkAssemblyTree(tc.doc)
		if (err != nil) != tc.want {
			t.Errorf("%s: err=%v, wantErr=%v", tc.name, err, tc.want)
		}
	}

	// Malformed SubPath cases.
	badSubPaths := []MateRef{
		{ComponentID: "", SubPath: "p1"},
		{ComponentID: "s1", SubPath: "/p1"},
		{ComponentID: "s1", SubPath: "p1/"},
		{ComponentID: "s1", SubPath: "a//b"},
		{ComponentID: "s1", SubPath: "."},
		{ComponentID: "s1", SubPath: "a/../b"},
		{ComponentID: "s1", SubPath: "a/ b"},
		{ComponentID: "s1", SubPath: ":p1:1"},
		{ComponentID: "s1", SubPath: "pat::1"},
		{ComponentID: "s1", SubPath: "pat:p1:x"},
		{ComponentID: "s1", SubPath: "pat:p1:1:2:3"},
		{ComponentID: "s1", SubPath: strings.Repeat("a/", maxSubAssemblyDepth) + "b"}, // 9 segments
	}
	for _, badRef := range badSubPaths {
		a := testSubAsm("r", &AssemblyComponent{ID: "s1", Name: "s1", EmbeddedAssembly: validSub()}, testLeafComp("c2"))
		a.Mates = []*Mate{{
			ID: "m1", Name: "m1", Kind: MateCoincident,
			RefA: badRef,
			RefB: MateRef{ComponentID: "c2", RefKind: "face"},
		}}
		if err := checkAssemblyTree(a); err == nil {
			t.Errorf("expected malformed SubPath %+v to be rejected", badRef)
		}
	}
}
