package cad

import (
	"fmt"
	"strings"
)

// ExactSupportTier classifies whether a feature participates in OCCT exact B-Rep
// export ("exact") or is currently evaluated only on the display-mesh track ("mesh_only").
type ExactSupportTier string

const (
	ExactSupportExact    ExactSupportTier = "exact"
	ExactSupportMeshOnly ExactSupportTier = "mesh_only"
)

// ExactFeatureCapability describes the exact B-Rep export capability of one
// part feature or assembly-level feature.
type ExactFeatureCapability struct {
	FeatureID string           `json:"featureId"`
	Name      string           `json:"name"`
	Kind      string           `json:"kind"`
	Tier      ExactSupportTier `json:"tier"`
	Reason    string           `json:"reason"`
	ReasonEN  string           `json:"reasonEn"`
}

// ExactReadinessSummary summarizes OCCT exact B-Rep export readiness across a
// part or assembly document.
type ExactReadinessSummary struct {
	Ready               bool                     `json:"ready"`
	ExactCount          int                      `json:"exactCount"`
	MeshOnlyCount       int                      `json:"meshOnlyCount"`
	SuppressedMeshCount int                      `json:"suppressedMeshCount,omitempty"`
	HasOpenSurface      bool                     `json:"hasOpenSurface,omitempty"`
	MeshOnlyFeatures    []ExactFeatureCapability `json:"meshOnlyFeatures,omitempty"`
	Summary             string                   `json:"summary"`
	SummaryEN           string                   `json:"summaryEn"`
	Warning             string                   `json:"warning,omitempty"`
	WarningEN           string                   `json:"warningEn,omitempty"`
}

// ClassifyFeatureKind returns the baseline exact B-Rep support tier and
// bilingual reason for a part FeatureKind.
func ClassifyFeatureKind(kind FeatureKind) (ExactSupportTier, string, string) {
	switch kind {
	case FeatExtrude:
		return ExactSupportExact,
			"支持 OCCT 精确拉伸（常规与样条实体）",
			"Supports OCCT exact B-Rep extrude (analytic and spline solids)"
	case FeatRevolve:
		return ExactSupportExact,
			"支持 OCCT 精确旋转（常规与样条实体）",
			"Supports OCCT exact B-Rep revolve (analytic and spline solids)"
	case FeatHole:
		return ExactSupportExact,
			"支持 OCCT 精确异型孔（通孔/盲孔/沉头/锥孔）",
			"Supports OCCT exact B-Rep hole wizard features"
	case FeatFillet:
		return ExactSupportExact,
			"支持 OCCT 精确边线圆角",
			"Supports OCCT exact B-Rep edge fillet"
	case FeatChamfer:
		return ExactSupportExact,
			"支持 OCCT 精确边线倒角",
			"Supports OCCT exact B-Rep edge chamfer"
	case FeatShell:
		return ExactSupportExact,
			"支持 OCCT 精确抽壳（需平面开口）",
			"Supports OCCT exact B-Rep shell (planar openings)"
	case FeatPipe:
		return ExactSupportExact,
			"支持 OCCT 精确圆形扫描",
			"Supports OCCT exact B-Rep circular pipe sweep"
	case FeatLoft:
		return ExactSupportExact,
			"支持 OCCT 直纹、自然三次和双截面独立端部控制放样",
			"OCCT supports ruled, natural cubic and end-controlled lofts"
	case FeatPlastic:
		return ExactSupportExact, "支持 OCCT 精确塑料件截面和布尔运算", "Supports analytic plastic sections and booleans"
	case FeatSheet:
		return ExactSupportExact,
			"支持 OCCT 精确钣金基体与直段孔",
			"Supports OCCT exact B-Rep sheet metal base and holes"
	case FeatThicken:
		return ExactSupportExact,
			"支持 OCCT 精确曲面加厚实体",
			"Supports OCCT exact B-Rep surface thicken"
	case FeatPattern:
		return ExactSupportExact,
			"支持解析特征、平面直边修饰和嵌套实例的线性阵列",
			"Supports linear patterns of analytic features, planar edge details and nested instances"
	case FeatCircular:
		return ExactSupportExact,
			"支持解析特征、平面直边修饰和嵌套实例的圆周阵列",
			"Supports circular patterns of analytic features, planar edge details and nested instances"
	case FeatSurfaceNurbs, FeatSurfaceBoundary, FeatSurfaceBlend:
		return ExactSupportMeshOnly,
			"精确曲面需要有效的控制网或可解析截面",
			"Exact patches require a valid control net or analytic profiles"
	case FeatSurfaceFill, FeatSurfaceKnit:
		return ExactSupportMeshOnly,
			"精确填充与缝合需要可识别的解析片体输入",
			"Exact filling and knitting require identifiable analytic sheet inputs"
	case FeatSurfaceExtrude, FeatSurfaceLoft, FeatSurfaceTrim, FeatSurfaceExtend, FeatSurfaceOffset, FeatSurfaceUntrim:
		return ExactSupportExact,
			"解析截面开放曲面支持 OCCT 精确导出（装配体仅导出封闭实体）",
			"Analytic open surfaces support OCCT exact export (assemblies require closed solids)"
	case FeatSweep:
		return ExactSupportMeshOnly,
			"需校验解析扫描路径、引导线与截面",
			"Validate the analytic path, guide and section."
	case FeatBoundary:
		return ExactSupportMeshOnly,
			"需校验边界截面与插值条件",
			"Validate boundary sections and interpolation conditions"
	case FeatDome:
		return ExactSupportMeshOnly,
			"精确圆顶需要无孔的完整平面圆盘",
			"An exact dome requires an unperforated planar disk"
	case FeatWrap:
		return ExactSupportMeshOnly,
			"精确包覆需要平面或圆柱上的解析轮廓",
			"Exact wrapping requires a bounded planar or cylindrical profile"
	case FeatMirror:
		return ExactSupportExact, "支持实体和解析特征镜像", "Supports whole-body and analytic feature mirrors"
	case FeatScale:
		return ExactSupportExact, "支持以各实体质心为中心的等比或分轴缩放", "Supports uniform and axis-specific scaling about each solid centroid"
	case FeatRib:
		return ExactSupportMeshOnly,
			"精确筋需要有效的解析截面与终止条件",
			"An exact rib requires an analytic profile and a supported end condition"
	case FeatReplaceFace, FeatMoveFace, FeatDeleteFace:
		return ExactSupportMeshOnly, "直接编辑需唯一匹配解析面", "Direct editing needs uniquely matched analytic surfaces"
	case FeatDraft:
		return ExactSupportMeshOnly,
			"中性面拔模需校验所选平面或圆柱面",
			"Neutral-plane drafts require verified planar or cylindrical selections"
	case FeatCombine:
		return ExactSupportExact, "支持组合相加、相减和公共部分，局部选择需唯一匹配", "Supports union, ordered subtraction and intersection of identifiable bodies"
	case FeatSplitLine:
		return ExactSupportMeshOnly,
			"精确分割线需要可定位的投影平面",
			"Exact split lines require planar projection targets"
	case FeatThread:
		return ExactSupportMeshOnly,
			"精确螺纹需要可定位圆柱面及完整牙型参数",
			"Exact threads require an identifiable cylinder and thread form"
	case FeatSplitBody:
		return ExactSupportExact, "支持精确平面分割，平面两侧需各生成一个实体", "Supports a planar split into two solids per intersected body"
	case FeatMoveCopyBody:
		return ExactSupportExact, "支持全部或可唯一匹配实体的刚性移动和复制", "Supports rigid movement or copies of identifiable bodies"
	case FeatDeleteKeepBody:
		return ExactSupportExact, "支持删除或保留可唯一匹配的实体", "Supports removing or keeping identifiable bodies"
	case FeatCurvePattern:
		return ExactSupportExact, "支持解析路径和切向对齐的曲线阵列", "Supports analytic paths with optional tangent alignment"
	case FeatSketchPattern:
		return ExactSupportExact, "支持可解析源中心的点位草图阵列", "Supports point patterns anchored to an analytic seed center"
	case FeatStructuralMember, FeatWeldmentTrim, FeatEndCap, FeatGusset, FeatWeldBead:
		return ExactSupportMeshOnly,
			"精确焊件需要解析截面、可识别的构件和截断面",
			"Exact weldments require analytic profiles, identifiable members and planar cuts"
	default:
		return ExactSupportMeshOnly,
			fmt.Sprintf("特征类型 %q 当前仅支持网格建模，暂不支持 OCCT 精确导出", kind),
			fmt.Sprintf("Feature kind %q is currently mesh-only and not supported by OCCT exact export", kind)
	}
}

// ClassifyAssemblyFeatureKind returns the exact B-Rep support tier and
// bilingual reason for an AssemblyFeatureKind.
func ClassifyAssemblyFeatureKind(kind AssemblyFeatureKind) (ExactSupportTier, string, string) {
	switch kind {
	case AsmFeatExtrudeCut:
		return ExactSupportExact, "支持按实例切除圆形、矩形和多边形轮廓", "OCCT extruded assembly cuts in instance coordinates"
	case AsmFeatHoleSeries:
		return ExactSupportExact, "支持装配孔系列、标准孔及沉头截面", "OCCT assembly hole series including counterbores and countersinks"
	default:
		return ExactSupportMeshOnly,
			fmt.Sprintf("装配体特征 %q 当前仅支持网格建模，不支持 OCCT 精确 STEP 导出", kind),
			fmt.Sprintf("Assembly feature %q is currently mesh-only and not supported by OCCT exact STEP export", kind)
	}
}

// ClassifyFeature evaluates the exact B-Rep capability of a single part Feature
// in context of its Document and BuildResult.
func ClassifyFeature(d *Document, build *BuildResult, f *Feature, exactSourceEligible, hasPriorSolid bool) ExactFeatureCapability {
	if f == nil {
		return ExactFeatureCapability{
			Tier:     ExactSupportMeshOnly,
			Reason:   "无效特征",
			ReasonEN: "Invalid feature",
		}
	}
	tier, zh, en := ClassifyFeatureKind(f.Kind)
	switch f.Kind {
	case FeatExtrude, FeatRevolve:
		if d != nil {
			if steps, err := d.exactSolidSweeps(f, build); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Check the analytic section, selected regions and end conditions"
			} else if len(steps) > 1 {
				zh, en = "支持 OCCT 独立区域、嵌套岛及内孔", "Supports multiple OCCT regions, nested islands and holes"
			} else if f.EndCondition == "upToNext" {
				zh, en = "OCCT 校验整个终止端面和扫掠区间", "OCCT checks the entire stopping cap and swept volume"
			} else if f.needsRuledExtrusion(d.Sketch(f.SketchID)) {
				zh, en = "支持 OCCT 解析截面拔模及平面终止", "Supports exact tapered extrusions and planar limits"
			}
		}
	case FeatHole:
		if d != nil && build != nil {
			if _, err := exactHoles(f, d.Sketch(f.SketchID)); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Check the hole section and placement points"
			}
		}
	case FeatThicken:
		if d != nil && build != nil && !f.Suppressed && !build.RolledBack[f.ID] {
			if _, err := d.exactThickening(f, build); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Check the surface and analytic offset"
			}
		}
	case FeatPipe:
		if d != nil && build != nil {
			if _, err := d.exactPipe(f); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Check the pipe path, section and bend radius"
			}
		}
	case FeatStructuralMember, FeatWeldmentTrim, FeatEndCap, FeatGusset, FeatWeldBead:
		if build != nil {
			if _, err := build.bodyEdits[f.ID].step(); err != nil {
				zh = err.Error()
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 独立构件和焊件端部加工", "Supports exact structural members and planar end treatments"
			}
		}
	case FeatThread:
		if build != nil {
			if _, err := build.bodyEdits[f.ID].step(); err != nil {
				zh = err.Error()
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 多头螺纹实体", "Supports OCCT multi-start threads"
			}
		}
	case FeatWrap, FeatSplitLine:
		if build != nil {
			if _, err := build.bodyEdits[f.ID].step(); err != nil {
				zh = err.Error()
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 面上解析轮廓", "Supports OCCT surface imprint profiles"
			}
		}
	case FeatRib:
		if build != nil {
			if _, err := build.bodyEdits[f.ID].step(); err != nil {
				zh = err.Error()
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 解析截面筋", "Supports OCCT ribs with analytic sections"
			}
		}
	case FeatDome:
		if build != nil {
			if _, err := build.bodyEdits[f.ID].step(); err != nil {
				zh = err.Error()
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 球冠和椭球冠", "Supports OCCT spherical and ellipsoidal domes"
			}
		}
	case FeatReplaceFace, FeatMoveFace, FeatDeleteFace:
		if build != nil {
			if _, err := build.bodyEdits[f.ID].step(); err != nil {
				zh = err.Error()
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 替换端面、移动、圆柱编辑与补面", "OCCT end replacements, planar offsets and cylindrical feature editing or healing"
			}
		}
	case FeatDraft:
		if build != nil {
			if _, err := build.bodyEdits[f.ID].step(); err != nil {
				zh, en = err.Error(), "Neutral-plane draft needs vertical walls with unambiguous supports"
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 中性面拔模", "Supports OCCT neutral-plane drafts"
			}
		}
	case FeatScale, FeatMirror, FeatMoveCopyBody, FeatCombine, FeatSplitBody, FeatDeleteKeepBody:
		if build != nil && d != nil {
			if _, err := d.exactBodies(f, build); err != nil {
				if f.Kind == FeatMirror && exactSourceEligible && build.bodyInputs[f.ID] > 0 {
					zh, en = "支持解析特征及实例镜像", "Supports reflection of analytic features and their instances"
				} else {
					tier, zh, en = ExactSupportMeshOnly, err.Error(), "Body operation needs identifiable input bodies"
				}
			}
		}
	case FeatSweep:
		if d != nil {
			if _, err := d.exactProfileSweep(f); err != nil {
				zh, en = err.Error(), "Use a tangent path, rounded polyline or cylindrical helix with adequate clearance and compatible guides"
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 截面扫描、沿弧长扭转和变截面", "Supports OCCT sweeps with twist and taper along the spine"
			}
		}
	case FeatBoundary:
		if d != nil {
			if _, err := d.exactLoft(f); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Invalid analytic boundary sections or guides"
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 封口边界实体", "Supports closed OCCT boundary solids"
			}
		}
	case FeatLoft:
		if d == nil {
			break
		}
		if f.naturalLoft() {
			if _, err := d.exactLoft(f); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Invalid natural cubic loft sections"
			} else {
				zh, en = "支持 OCCT 精确自然三次放样", "Supports exact OCCT natural cubic lofts"
			}
		} else if f.Ruled && build != nil {
			if _, err := d.exactLoft(f); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Check the ruled loft sections"
			}
		} else if !f.Ruled {
			if _, err := d.exactLoft(f); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Check the loft sections, guides and continuity constraints"
			} else {
				tier, zh, en = ExactSupportExact, "支持 OCCT 平滑截面插值放样", "Supports OCCT loft interpolation"
			}
		}
	case FeatPattern, FeatCircular, FeatCurvePattern, FeatSketchPattern:
		if f.SourceFeature == "" && f.Op != "" && f.Op != "boss" {
			tier, zh, en = ExactSupportMeshOnly, "切除或合并阵列需要明确的源特征", "Cut or merged patterns need an explicit source feature"
			break
		}
		if d != nil && d.wholeBodyPattern(f, build) {
			if _, err := d.exactBodyPattern(f); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "A single-body pattern needs analytic placements and at most 500 copies"
			}
			break
		}
		if !exactSourceEligible {
			tier = ExactSupportMeshOnly
			zh = "精确阵列需要可精确重建的源特征或实例"
			en = "Exact patterns require a repeatable analytic source feature or instance"
		} else if d != nil {
			items, err := d.patternPlacementsAt(f, build)
			if err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Check the requested pattern, analytic positions and path"
			} else if len(items) > 2047 {
				tier, zh, en = ExactSupportMeshOnly, "阵列超出精确交换容量", "Too many copies for exact exchange"
			}
		}
	case FeatSheet:
		if f.Sheet == nil || hasPriorSolid {
			tier = ExactSupportMeshOnly
			zh = "钣金基体需位于实体特征首位才支持 OCCT 精确导出"
			en = "Sheet metal base must be the first active solid feature for OCCT exact export"
		}
	case FeatFillet:
		switch f.FilletType {
		case "full_round":
			if build == nil || build.FullRoundRadius(f.ID) == 0 {
				tier, zh, en = ExactSupportMeshOnly, "完整圆角需要三个相邻平面和对齐的凸直边", "Full rounds require three planes and aligned convex straight edges"
			} else {
				zh, en = "支持 OCCT 三面相切完整圆角", "Supports OCCT full rounds tangent to three planes"
			}
		case "variable":
			var picks []detailPick
			if build != nil {
				picks = build.detailPicks[f.ID]
			}
			if _, err := exactStationDetail(f, picks); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Exact variable fillets require a positive radius law on identifiable straight edges between planes"
			} else {
				zh, en = "支持 OCCT 平面之间凸、凹直边的变半径圆角", "Supports OCCT variable fillets on convex and concave straight edges between planes"
			}
		}
	case FeatShell:
		if len(f.FaceThickness) > 0 {
			if _, err := exactHollow(f, build); err != nil {
				tier, zh, en = ExactSupportMeshOnly, err.Error(), "Multi-thickness shells require plane or cylinder walls and planar openings"
			} else {
				zh, en = "支持 OCCT 平面和圆柱面多厚度抽壳", "Supports exact multi-thickness shells on plane and cylinder walls"
			}
			break
		}
		for _, face := range f.Faces {
			if face.SurfaceKind != "" && face.SurfaceKind != SurfacePlane {
				tier = ExactSupportMeshOnly
				zh = "抽壳包含非平面开口，当前仅支持网格建模"
				en = "Shell with non-planar opening face is currently mesh-only"
				break
			}
		}
	case FeatSurfaceNurbs, FeatSurfaceBoundary, FeatSurfaceBlend:
		if build != nil {
			if info := build.Surface(f.ID); info != nil && !info.ApproxInput {
				if info.PlanarArcTrim {
					tier, zh, en = ExactSupportExact, "支持 OCCT 平面片体及其圆弧边界", "Supports a planar OCCT sheet with a circular trim"
				} else {
					tier, zh, en = ExactSupportExact, "支持 OCCT 精确 B 样条片体", "Supports exact OCCT B-spline sheets"
				}
			}
		}
	case FeatSurfaceFill, FeatSurfaceKnit:
		if f.KnitSolid() {
			if build != nil && d != nil && d.RequireExact && build.Effects[f.ID] != nil && d.exactKnitSources(f, build) {
				tier, zh, en = ExactSupportExact, "支持 OCCT 严格验证解析闭壳成实体", "Supports closed analytic shell to solid, validated by OCCT"
			}
			break
		}
		if build != nil {
			if info := build.Surface(f.ID); info != nil && !info.ApproxInput {
				tier = ExactSupportExact
				if f.Kind == FeatSurfaceFill {
					zh, en = "支持 OCCT 精确解析闭环平面填充", "Supports exact OCCT filling of a closed planar analytic wire"
				} else {
					zh, en = "支持 OCCT 精确缝合解析开放片体（不生成实体）", "Supports exact OCCT knitting of analytic open sheets (no solid)"
				}
			}
		}
	case FeatSurfaceExtrude, FeatSurfaceLoft, FeatSurfaceTrim, FeatSurfaceExtend, FeatSurfaceOffset, FeatSurfaceUntrim:
		if build != nil {
			if info := build.Surface(f.ID); info != nil && info.ApproxInput {
				tier = ExactSupportMeshOnly
				zh = "曲面截面包含离散近似曲线，当前仅支持网格导出"
				en = "Surface with approximate curves is currently mesh-only"
			}
		}
	}
	if build != nil {
		if edit := build.bodyEdits[f.ID]; edit != nil && edit.problem != "" {
			tier, zh, en = ExactSupportMeshOnly, edit.problem, "Cannot identify the selected bodies for exact reconstruction"
		}
	}
	return ExactFeatureCapability{
		FeatureID: f.ID,
		Name:      f.Name,
		Kind:      string(f.Kind),
		Tier:      tier,
		Reason:    zh,
		ReasonEN:  en,
	}
}

// ExactReadiness classifies every feature in a part Document and returns a
// document-level OCCT exact export readiness summary plus per-feature capabilities.
func (d *Document) ExactReadiness(build *BuildResult) (ExactReadinessSummary, []ExactFeatureCapability) {
	if d == nil {
		return ExactReadinessSummary{
			Summary:   "无活动零件文档",
			SummaryEN: "No active part document",
		}, nil
	}
	caps := make([]ExactFeatureCapability, 0, len(d.Features))
	var meshOnly []ExactFeatureCapability
	hasPriorSolid := d.Imported != nil && (build == nil || build.ImportedMetrics == nil || build.ImportedMetrics.Solids > 0)
	exactSources := make(map[string]bool)
	var exactCount, meshOnlyCount, suppressedMesh int
	hasFeatureError := false
	if d.Imported.MeshOnly() {
		cap := ExactFeatureCapability{FeatureID: "import", Name: d.Imported.Name, Kind: "mesh", Tier: ExactSupportMeshOnly, Reason: "装配缓存网格没有精确 B-Rep", ReasonEN: "Saved assembly mesh without a B-Rep"}
		caps = append(caps, cap)
		meshOnly = append(meshOnly, cap)
		meshOnlyCount++
		hasPriorSolid = false
	}

	for _, f := range d.Features {
		if f == nil {
			continue
		}
		active := !f.Suppressed && (build == nil || !build.RolledBack[f.ID])
		seedID := f.SourceFeature
		if seedID == "" && (f.Kind == FeatCurvePattern || f.Kind == FeatSketchPattern || f.Kind == FeatMirror) {
			if seed := d.patternSeed(f); seed != nil {
				seedID = seed.ID
			}
		}
		cap := ClassifyFeature(d, build, f, exactSources[seedID], hasPriorSolid)
		caps = append(caps, cap)
		if !active {
			if cap.Tier == ExactSupportMeshOnly {
				suppressedMesh++
			}
			continue
		}
		if f.Error != "" {
			hasFeatureError = true
		}
		if cap.Tier == ExactSupportMeshOnly {
			meshOnlyCount++
			meshOnly = append(meshOnly, cap)
		} else {
			exactCount++
			if !f.IsOpenSurface() {
				hasPriorSolid = true
			}
			if d.repeatableFeature(f, build, exactSources[seedID]) {
				exactSources[f.ID] = true
			}
		}
	}

	openSurface := hasOpenSurface(build, nil)
	if build == nil {
		for _, f := range d.Features {
			if f == nil || f.Suppressed {
				continue
			}
			if f.IsOpenSurface() {
				openSurface = true
				break
			}
		}
	}

	hasBuildErr := build != nil && build.Error != ""
	hasModel := exactCount > 0 || d.Imported != nil
	ready := meshOnlyCount == 0 && hasModel && !hasBuildErr && !hasFeatureError

	summary := ExactReadinessSummary{
		Ready:               ready,
		ExactCount:          exactCount,
		MeshOnlyCount:       meshOnlyCount,
		SuppressedMeshCount: suppressedMesh,
		HasOpenSurface:      openSurface,
		MeshOnlyFeatures:    meshOnly,
	}
	populateReadinessMessages(&summary, false, hasModel, hasBuildErr || hasFeatureError)
	if ready && build != nil && build.Kernel.Source == "mesh" {
		// Static eligibility does not turn a failed worker evaluation into a
		// usable solid. A subsequent exact request may retry the same plan.
		summary.Ready = false
		summary.Summary = "仅网格预览 · 尚无已验证的 B-Rep"
		summary.SummaryEN = "Mesh preview only · no verified B-Rep"
		summary.Warning = build.Kernel.Reason
		summary.WarningEN = "OCCT verification failed or is unavailable"
	}
	if ready && build != nil && build.Kernel.Source == "archive" {
		// The original B-Rep is available for an exact request. No worker has
		// validated it in this session, so do not advertise an OCCT checkpoint.
		summary.Summary = "存档预览 · 精确几何按需验证"
		summary.SummaryEN = "Saved preview · B-Rep verification on demand"
	}
	return summary, caps
}

// ExactReadiness classifies assembly-level features and active component parts
// to summarize OCCT exact STEP export readiness for an AssemblyDoc.
func (a *AssemblyDoc) ExactReadiness(build *AssemblyBuildResult) (ExactReadinessSummary, []ExactFeatureCapability) {
	if a == nil {
		return ExactReadinessSummary{
			Summary:   "无活动装配体文档",
			SummaryEN: "No active assembly document",
		}, nil
	}
	caps := make([]ExactFeatureCapability, 0, len(a.Features))
	var meshOnly []ExactFeatureCapability
	var exactCount, meshOnlyCount, suppressedMesh, activeComps int
	hasOpenSurface := false
	hasMissingPart := false

	for _, af := range a.Features {
		if af == nil {
			continue
		}
		tier, zh, en := ClassifyAssemblyFeatureKind(af.Kind)
		cap := ExactFeatureCapability{
			FeatureID: af.ID,
			Name:      af.Name,
			Kind:      string(af.Kind),
			Tier:      tier,
			Reason:    zh,
			ReasonEN:  en,
		}
		if !af.Suppressed && af.Error != "" {
			cap.Tier, cap.Reason, cap.ReasonEN = ExactSupportMeshOnly, af.Error, "Assembly operation failed to rebuild"
		}
		caps = append(caps, cap)
		if af.Suppressed {
			if cap.Tier == ExactSupportMeshOnly {
				suppressedMesh++
			}
			continue
		}
		if cap.Tier == ExactSupportExact {
			exactCount++
			continue
		}
		meshOnlyCount++
		meshOnly = append(meshOnly, cap)
	}

	if build != nil {
		for _, rc := range build.Components {
			if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
				continue
			}
			activeComps++
			if rc.PartDoc == nil || rc.PartBuild == nil {
				hasMissingPart = true
				continue
			}
			partSummary, _ := rc.PartDoc.ExactReadiness(rc.PartBuild)
			exactCount += partSummary.ExactCount
			if partSummary.HasOpenSurface {
				hasOpenSurface = true
			}
			if partSummary.MeshOnlyCount > 0 {
				compName := rc.Comp.Name
				if compName == "" {
					compName = rc.Comp.PartName
				}
				if compName == "" {
					compName = rc.Comp.ID
				}
				for _, mf := range partSummary.MeshOnlyFeatures {
					mf.Name = compName + " / " + mf.Name
					meshOnlyCount++
					meshOnly = append(meshOnly, mf)
				}
			}
		}
	}

	hasBuildErr := build != nil && (build.TreeError != "" || build.CheckConfigurations() != nil || build.toolDigest != a.toolDigest())
	hasModel := activeComps > 0
	ready := meshOnlyCount == 0 && !hasOpenSurface && !hasMissingPart && !hasBuildErr && hasModel

	summary := ExactReadinessSummary{
		Ready:               ready,
		ExactCount:          exactCount,
		MeshOnlyCount:       meshOnlyCount,
		SuppressedMeshCount: suppressedMesh,
		HasOpenSurface:      hasOpenSurface,
		MeshOnlyFeatures:    meshOnly,
	}
	populateReadinessMessages(&summary, true, hasModel, hasBuildErr || hasMissingPart)
	return summary, caps
}

func populateReadinessMessages(s *ExactReadinessSummary, isAssembly, hasModel, hasErrors bool) {
	if s.MeshOnlyCount > 0 {
		names := make([]string, 0, len(s.MeshOnlyFeatures))
		for _, mf := range s.MeshOnlyFeatures {
			label := mf.Name
			if label == "" {
				label = mf.Kind
			}
			names = append(names, label)
		}
		joined := strings.Join(names, "、")
		joinedEN := strings.Join(names, ", ")
		s.Summary = fmt.Sprintf("含 %d 个仅网格特征（%d 个精确特征），不可精确 B-Rep 导出", s.MeshOnlyCount, s.ExactCount)
		s.SummaryEN = fmt.Sprintf("%d mesh-only feature(s) (%d exact); exact B-Rep export blocked", s.MeshOnlyCount, s.ExactCount)
		if isAssembly {
			s.Warning = fmt.Sprintf("当前装配体包含仅网格特征：%s。OCCT 精确 STEP 导出不支持上述特征且不会静默忽略，请改用网格 STEP (AP214)/STL，或先压缩相关特征。", joined)
			s.WarningEN = fmt.Sprintf("Assembly contains mesh-only feature(s): %s. OCCT exact STEP export does not support these features and will not silently omit them; use mesh STEP (AP214)/STL or suppress them.", joinedEN)
		} else if s.HasOpenSurface {
			s.Warning = fmt.Sprintf("当前零件包含仅网格特征：%s。网格 STEP/STL 不能保留开放片体；请压缩或替换不支持的特征，再导出精确 STEP/IGES。", joined)
			s.WarningEN = fmt.Sprintf("Part contains mesh-only feature(s): %s. Mesh STEP/STL does not preserve open sheets; suppress or replace the unsupported features before exact STEP/IGES export.", joinedEN)
		} else {
			s.Warning = fmt.Sprintf("当前零件包含仅网格特征：%s。OCCT 精确 STEP/IGES 导出不支持上述特征，请改用网格 STEP (AP214)/STL，或压缩/替换相关特征。", joined)
			s.WarningEN = fmt.Sprintf("Part contains mesh-only feature(s): %s. OCCT exact STEP/IGES export does not support these features; use mesh STEP (AP214)/STL or suppress/replace them.", joinedEN)
		}
		return
	}
	if isAssembly && s.HasOpenSurface {
		s.Summary = "含开放曲面，装配体的精确 STEP 导出要求封闭实体"
		s.SummaryEN = "Open surfaces prevent exact STEP assembly export"
		s.Warning = "装配体的精确 STEP 导出要求封闭实体。SLDASM 可保留同时含实体和开放曲面的零件。"
		s.WarningEN = "Exact STEP assembly export requires closed solids. SLDASM can retain separate sheets in components that also have solids."
		return
	}
	if !hasModel {
		s.Summary = "尚无精确建模特征"
		s.SummaryEN = "No exact model features yet"
		return
	}
	if hasErrors {
		s.Summary = "存在重建错误或缺失零件数据，请先修复后再精确导出"
		s.SummaryEN = "Model has rebuild errors or missing part data; repair before exact export"
		return
	}
	if s.ExactCount > 0 {
		s.Summary = fmt.Sprintf("OCCT 精确 B-Rep 就绪（%d 个精确特征）", s.ExactCount)
		s.SummaryEN = fmt.Sprintf("OCCT exact B-Rep ready (%d exact feature(s))", s.ExactCount)
	} else {
		s.Summary = "OCCT 精确 B-Rep 就绪（导入实体）"
		s.SummaryEN = "OCCT exact B-Rep ready (imported body)"
	}
}
