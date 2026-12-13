package cad

import (
	"strings"
	"testing"
)

func TestClassifyFeatureKindMatrix(t *testing.T) {
	exactKinds := []FeatureKind{
		FeatExtrude, FeatRevolve, FeatHole, FeatFillet, FeatChamfer,
		FeatShell, FeatPipe, FeatLoft, FeatSheet, FeatThicken,
		FeatPattern, FeatCircular,
		FeatSurfaceExtrude, FeatSurfaceLoft, FeatSurfaceTrim,
	}
	for _, k := range exactKinds {
		tier, zh, en := ClassifyFeatureKind(k)
		if tier != ExactSupportExact || zh == "" || en == "" {
			t.Fatalf("expected %q to classify as exact with bilingual reasons, got tier=%q zh=%q en=%q", k, tier, zh, en)
		}
	}

	meshOnlyKinds := []FeatureKind{
		FeatSweep, FeatBoundary, FeatDome, FeatWrap, FeatMirror, FeatScale,
		FeatRib, FeatDraft, FeatCombine, FeatSplitLine, FeatThread,
		FeatSplitBody, FeatMoveCopyBody, FeatDeleteKeepBody,
		FeatCurvePattern, FeatSketchPattern,
		FeatStructuralMember, FeatWeldmentTrim, FeatEndCap, FeatGusset,
		FeatureKind("customUnknown"),
	}
	for _, k := range meshOnlyKinds {
		tier, zh, en := ClassifyFeatureKind(k)
		if tier != ExactSupportMeshOnly || zh == "" || en == "" {
			t.Fatalf("expected %q to classify as mesh_only with bilingual reasons, got tier=%q zh=%q en=%q", k, tier, zh, en)
		}
	}

	for _, ak := range []AssemblyFeatureKind{AsmFeatExtrudeCut, AsmFeatHoleSeries, AssemblyFeatureKind("unknown")} {
		tier, zh, en := ClassifyAssemblyFeatureKind(ak)
		if tier != ExactSupportMeshOnly || zh == "" || en == "" {
			t.Fatalf("expected assembly feature %q to classify as mesh_only, got tier=%q", ak, tier)
		}
	}
}

func TestDocumentExactReadinessScenarios(t *testing.T) {
	t.Run("standard extrude and hole is ready", func(t *testing.T) {
		doc := NewPresetPart("plate")
		build := doc.Rebuild()
		summary, caps := doc.ExactReadiness(build)
		if !summary.Ready || summary.MeshOnlyCount != 0 || summary.ExactCount != len(doc.Features) {
			t.Fatalf("expected ready plate, got %+v", summary)
		}
		if len(caps) != len(doc.Features) {
			t.Fatalf("expected %d feature capabilities, got %d", len(doc.Features), len(caps))
		}
		for _, c := range caps {
			if c.Tier != ExactSupportExact {
				t.Fatalf("expected exact tier for %s, got %+v", c.Name, c)
			}
		}
	})

	t.Run("parameter and sketch edge cases downgrade to mesh_only", func(t *testing.T) {
		doc := NewPresetPart("block")
		doc.Features[0].Draft = 3 // drafted extrude -> mesh_only
		doc.Features = append(doc.Features,
			&Feature{ID: "f_loft_smooth", Name: "平滑放样1", Kind: FeatLoft, Ruled: false},
			&Feature{ID: "f_loft_ruled", Name: "直纹放样1", Kind: FeatLoft, Ruled: true},
			&Feature{ID: "f_boundary", Name: "边界凸台1", Kind: FeatBoundary},
			&Feature{ID: "f_pat_boss", Name: "凸台阵列1", Kind: FeatPattern, SourceFeature: doc.Features[0].ID, Count: 2},
		)
		textSketch := &Sketch{
			ID: "sk_text", Name: "文字草图", Support: "Front", Plane: PlaneXY(),
			Entities: []*Entity{{ID: "txt1", Kind: EntityText, Text: "CAD", Pts: []Vec2{V2(0, 0)}}},
		}
		doc.Sketches = append(doc.Sketches, textSketch)
		doc.Features = append(doc.Features, &Feature{ID: "f_text_ext", Name: "文字拉伸", Kind: FeatExtrude, SketchID: "sk_text", Op: "boss", Depth: 5})

		summary, caps := doc.ExactReadiness(nil)
		if summary.Ready {
			t.Fatalf("expected readiness false when mesh_only features exist: %+v", summary)
		}
		if summary.MeshOnlyCount != 5 || summary.ExactCount != 1 {
			t.Fatalf("got meshOnly=%d exact=%d, want 5 and 1: %+v", summary.MeshOnlyCount, summary.ExactCount, summary)
		}
		if !strings.Contains(summary.Warning, "边界凸台1") || !strings.Contains(summary.Warning, "平滑放样1") {
			t.Fatalf("warning missing mesh-only feature names: %q", summary.Warning)
		}
		if caps[2].Tier != ExactSupportExact {
			t.Fatalf("expected ruled loft to stay exact, got %+v", caps[2])
		}
	})

	t.Run("suppressed or rolled-back mesh_only features do not block exact export", func(t *testing.T) {
		doc := NewPresetPart("block")
		doc.Features = append(doc.Features,
			&Feature{ID: "f_dome", Name: "圆顶1", Kind: FeatDome, Suppressed: true},
			&Feature{ID: "f_wrap", Name: "包覆1", Kind: FeatWrap},
		)
		doc.RollbackAfter = doc.Features[0].ID
		build := doc.Rebuild()
		summary, caps := doc.ExactReadiness(build)
		if !summary.Ready || summary.MeshOnlyCount != 0 || summary.SuppressedMeshCount != 2 {
			t.Fatalf("expected ready=true when mesh_only features are suppressed/rolled back, got %+v", summary)
		}
		if caps[1].Tier != ExactSupportMeshOnly || caps[2].Tier != ExactSupportMeshOnly {
			t.Fatalf("feature tree capability should still identify suppressed/rolled-back features as mesh_only: %+v", caps)
		}
	})

	t.Run("pattern of exact cut is exact while pattern of boss is mesh_only", func(t *testing.T) {
		doc := NewPresetPart("block")
		cutSk := &Sketch{
			ID: "sk_cut", Name: "切孔草图", Support: "Front", Plane: PlaneXY(),
			Entities: []*Entity{{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 3}},
		}
		doc.Sketches = append(doc.Sketches, cutSk)
		doc.Features = append(doc.Features,
			&Feature{ID: "f_cut", Name: "拉伸切除1", Kind: FeatExtrude, SketchID: cutSk.ID, Op: "cut", Depth: 10},
			&Feature{ID: "f_pat_cut", Name: "切除阵列", Kind: FeatPattern, SourceFeature: "f_cut", Count: 2, Spacing: V3(15, 0, 0)},
			&Feature{ID: "f_pat_boss", Name: "凸台阵列", Kind: FeatCircular, SourceFeature: doc.Features[0].ID, Count: 2},
		)
		summary, caps := doc.ExactReadiness(nil)
		if caps[2].Tier != ExactSupportExact {
			t.Fatalf("expected pattern of cut to be exact, got %+v", caps[2])
		}
		if caps[3].Tier != ExactSupportMeshOnly {
			t.Fatalf("expected circular pattern of boss to be mesh_only, got %+v", caps[3])
		}
		if summary.Ready || summary.MeshOnlyCount != 1 {
			t.Fatalf("expected summary blocked by boss pattern, got %+v", summary)
		}
	})
}

func TestAssemblyExactReadiness(t *testing.T) {
	t.Run("assembly cut and hole series block exact STEP readiness", func(t *testing.T) {
		asm := NewAssemblyDoc("测试装配体")
		part := NewPresetPart("block")
		asm.Components = append(asm.Components, &AssemblyComponent{
			ID: "c1", Name: "基座", PartName: "基座", EmbeddedPart: part, Pose: IdentityPose(), Fixed: true,
		})
		asm.Features = append(asm.Features,
			&AssemblyFeature{ID: "af1", Name: "装配切除1", Kind: AsmFeatExtrudeCut, Plane: PlaneXY(), ProfileKind: "circle", Radius: 5, Depth: 10},
			&AssemblyFeature{ID: "af2", Name: "孔系列1", Kind: AsmFeatHoleSeries, Plane: PlaneXY(), HoleDiameter: 6, Depth: 10, Suppressed: true},
		)
		build := asm.Rebuild(nil)
		summary, caps := asm.ExactReadiness(build)
		if summary.Ready || summary.MeshOnlyCount != 1 || summary.SuppressedMeshCount != 1 {
			t.Fatalf("expected assembly blocked by active assembly cut, got %+v", summary)
		}
		if len(caps) != 2 || caps[0].Tier != ExactSupportMeshOnly || caps[1].Tier != ExactSupportMeshOnly {
			t.Fatalf("expected both assembly features classified as mesh_only, got %+v", caps)
		}
		if !strings.Contains(summary.Warning, "装配切除1") {
			t.Fatalf("expected assembly warning to mention 装配切除1, got %q", summary.Warning)
		}

		// Suppress the active assembly cut -> assembly becomes exact-ready
		asm.Features[0].Suppressed = true
		summary, _ = asm.ExactReadiness(asm.Rebuild(nil))
		if !summary.Ready || summary.MeshOnlyCount != 0 || summary.SuppressedMeshCount != 2 {
			t.Fatalf("expected ready=true when assembly mesh-only features are suppressed, got %+v", summary)
		}
	})

	t.Run("component mesh-only feature surfaces in assembly readiness", func(t *testing.T) {
		asm := NewAssemblyDoc("测试装配体")
		part := makeDraftUnsupportedPart("带拔模件")
		asm.Components = append(asm.Components, &AssemblyComponent{
			ID: "c1", Name: "支架", PartName: "支架", EmbeddedPart: part, Pose: IdentityPose(), Fixed: true,
		})
		build := asm.Rebuild(nil)
		summary, _ := asm.ExactReadiness(build)
		if summary.Ready || summary.MeshOnlyCount != 1 || len(summary.MeshOnlyFeatures) != 1 {
			t.Fatalf("expected assembly readiness to catch component mesh-only feature, got %+v", summary)
		}
		if !strings.Contains(summary.MeshOnlyFeatures[0].Name, "支架") {
			t.Fatalf("expected component prefix in meshOnlyFeatures, got %+v", summary.MeshOnlyFeatures[0])
		}
	})

	t.Run("open surface component blocks exact assembly readiness", func(t *testing.T) {
		asm := NewAssemblyDoc("测试装配体")
		part := makeSolidPlusOpenSurfacePart("含曲面件")
		asm.Components = append(asm.Components, &AssemblyComponent{
			ID: "c1", Name: "壳体", PartName: "壳体", EmbeddedPart: part, Pose: IdentityPose(), Fixed: true,
		})
		build := asm.Rebuild(nil)
		summary, _ := asm.ExactReadiness(build)
		if summary.Ready || !summary.HasOpenSurface {
			t.Fatalf("expected HasOpenSurface=true and Ready=false, got %+v", summary)
		}
	})
}
