package cad

import (
	"fmt"
	"math"
)

// Open sheets share the ordered feature history and sketch references with
// solids. They never enter Bodies, booleans, mass properties or solid exports.
const (
	FeatSurfaceExtrude  FeatureKind = "surfaceExtrude"
	FeatSurfaceLoft     FeatureKind = "surfaceLoft"
	FeatSurfaceTrim     FeatureKind = "surfaceTrim"
	FeatSurfaceOffset   FeatureKind = "surfaceOffset"
	FeatSurfaceExtend   FeatureKind = "surfaceExtend"
	FeatSurfaceUntrim   FeatureKind = "surfaceUntrim"
	FeatSurfaceBoundary FeatureKind = "surfaceBoundary"
	FeatSurfaceFill     FeatureKind = "surfaceFill"
	FeatSurfaceKnit     FeatureKind = "surfaceKnit"
	FeatSurfaceBlend    FeatureKind = "surfaceBlend"
	FeatSurfaceNurbs    FeatureKind = "surfaceNurbs"
)

func (k FeatureKind) advancedSurface() bool {
	return k == FeatSurfaceNurbs || k == FeatSurfaceBoundary || k == FeatSurfaceBlend || k == FeatSurfaceFill || k == FeatSurfaceKnit
}

func (k FeatureKind) IsSurface() bool {
	return k == FeatSurfaceExtrude || k == FeatSurfaceLoft || k == FeatSurfaceTrim || k.advancedSurface() || k.changesSheet()
}

// An explicit solid knit shares the edit command and source identifiers
// with ordinary knitting, but its result is a separate solid body.
func (f *Feature) KnitSolid() bool {
	return f.Kind == FeatSurfaceKnit && f.Op == "boss"
}

func (f *Feature) IsOpenSurface() bool {
	return f.Kind.IsSurface() && !f.KnitSolid()
}

// Mesh data lives once in Effects[ID]. A trim consumes its input without
// mutating the original, so rollback and preview can still use that input.
type SurfaceBody struct {
	kernelID             TopoID
	PatchCount           int
	Seams                []SurfaceSeamCheck
	InternalSeams        *SurfaceSeamCheck
	TrimCorners          int
	TrimBlocks           int
	TrimKnots            [2]int
	TrimFragments        [2]int
	TrimTurns            [2]int
	TrimAxialTurns       [2]int
	TrimNativeGaps       [2]float64
	TrimRemapped         bool
	MeshCheck            string
	NormalWall           *NormalWallReport
	ID                   string
	ConsumedBy           string
	BoundaryLoops        int
	BoundaryLength       float64
	Area                 float64
	BRepArea             float64
	ApproxInput          bool
	PlanarArcTrim        bool // One trimmed plane, possibly multiple evaluation spans.
	CutOrigin, CutNormal Vec3
}

// OnlySurfaces distinguishes valid open geometry from a blank part.
func (b *BuildResult) OnlySurfaces() bool {
	return b != nil && len(b.Surfaces) > 0 && len(b.Bodies) == 0
}

func (b *BuildResult) Surface(id string) *SurfaceBody {
	if b != nil {
		for i := range b.Surfaces {
			if b.Surfaces[i].ID == id {
				return &b.Surfaces[i]
			}
		}
	}
	return nil
}

// ActiveFaceMeshes returns all solid body meshes followed by active (unconsumed)
// surface body meshes so planar face supports work on both solids and surfaces.
func (b *BuildResult) ActiveFaceMeshes() []*Mesh {
	if b == nil {
		return nil
	}
	if len(b.Surfaces) == 0 {
		return b.Bodies
	}
	out := make([]*Mesh, 0, len(b.Bodies)+len(b.Surfaces))
	out = append(out, b.Bodies...)
	for _, s := range b.Surfaces {
		if s.ConsumedBy != "" {
			continue
		}
		if m := b.Effects[s.ID]; m != nil {
			out = append(out, m)
		}
	}
	return out
}

func (b *BuildResult) registerSurface(f *Feature, s SurfaceBody) {
	if f.Kind == FeatSurfaceTrim || f.Kind.changesSheet() {
		if source := b.Surface(f.SourceFeature); source != nil {
			source.ConsumedBy = f.ID
		}
	}
	if f.Kind == FeatSurfaceKnit {
		b.consumeKnitSources(f)
	}
	b.Surfaces = append(b.Surfaces, s)
}

func (b *BuildResult) consumeKnitSources(f *Feature) {
	for _, id := range f.SurfaceIDs {
		b.Surface(id).ConsumedBy = f.ID
	}
}

// SurfaceDisplay deliberately does not expose the signed volume of an
// unclosed mesh, which depends on the arbitrary location of the origin.
func (b *BuildResult) SurfaceDisplay(id string) *Tessellation {
	if b.Surface(id) == nil {
		return nil
	}
	m := b.Effects[id]
	t := m.BuildTessellation("surface:" + id)
	t.Volume = 0
	if id == "import" {
		t.applyFaceAreas(b.importedAreas)
		if b.pristineImport() == nil {
			for i := range t.FaceGroups {
				t.FaceGroups[i].kernelID = ""
			}
		}
	}
	if a := b.Surface(id).BRepArea; a > 0 {
		t.Area = a
		if len(t.FaceGroups) == 1 {
			t.FaceGroups[0].BRepArea = a
			if src := b.Surface(id); src.kernelID != "" {
				t.FaceGroups[0].kernelID = src.kernelID
			}
		}
	}
	t.Center = m.Center()
	return t
}

func (f *Feature) validateFeatureOptions() error {
	if f.Kind == FeatPlastic || f.Plastic != nil {
		if err := f.ValidatePlastic(); err != nil {
			return err
		}
	}
	if f.ExtendSide != "" && f.Kind != FeatSurfaceExtend {
		return fmt.Errorf("延伸边界只能用于延伸曲面")
	}
	if f.PatternOrigin != nil && (f.Kind != FeatSketchPattern || !isFiniteVec3(*f.PatternOrigin)) {
		return fmt.Errorf("自定义定位点仅用于草图驱动阵列")
	}
	if f.IndividualBodies && f.Kind != FeatPattern && f.Kind != FeatCircular && f.Kind != FeatCurvePattern && f.Kind != FeatSketchPattern {
		return fmt.Errorf("仅阵列可生成独立的实例实体")
	}
	if err := f.validateAdvancedSolidOptions(); err != nil {
		return err
	}
	if f.Network != nil && f.Kind != FeatSurfaceBoundary {
		return fmt.Errorf("点阵和曲线网仅适用于边界曲面")
	}
	if f.Net != nil && f.Kind != FeatSurfaceNurbs || f.RationalPatch && f.Kind != FeatSurfaceBlend && f.Kind != FeatSurfaceBoundary {
		return fmt.Errorf("控制网或曲面参数化方式与特征类型不匹配")
	}
	if f.Kind != FeatSurfaceBlend && (f.Continuity != "" || len(f.BlendEnds) > 0 && !f.controlledLoft() || f.Kind != FeatSurfaceKnit && len(f.SurfaceIDs) > 0) {
		return fmt.Errorf("源曲面列表用于缝合或混接，连续性仅用于混接曲面")
	}
	if len(f.ContourIDs) > 0 && (f.Kind != FeatExtrude && f.Kind != FeatRevolve || f.Thin) {
		return fmt.Errorf("封闭区域选择仅适用于非薄壁拉伸和旋转")
	}
	if f.Kind == FeatPipe {
		return f.validatePipe()
	}
	if f.BendRadius != 0 && (f.Kind != FeatSweep || !isFinite(f.BendRadius) || f.BendRadius <= 0) {
		return fmt.Errorf("弯曲半径须为正数，适用于管路或定截面轮廓扫描")
	}
	if f.Ruled {
		return f.validateRuled()
	}
	if f.Kind == FeatThicken {
		return f.validateThicken()
	}
	if !f.Kind.IsSurface() {
		if f.Op == "surface" || f.TrimPlane != "" || f.TrimOffset != 0 {
			return fmt.Errorf("曲面参数仅适用于曲面特征")
		}
		return nil
	}
	if f.Op != "" && f.Op != "surface" && !f.KnitSolid() || f.Thin || f.Merge || f.Through || f.Draft != 0 || f.Draft2 != 0 || f.TwistDeg != 0 || f.PathSketchID != "" || len(f.GuideSketchIDs) > 0 {
		return fmt.Errorf("开放曲面不支持实体布尔、薄壁、拔模、扭转或引导线")
	}
	if f.Kind != FeatSurfaceTrim && !f.Kind.changesSheet() && (f.SourceFeature != "" || f.TrimPlane != "" || f.TrimOffset != 0) {
		return fmt.Errorf("曲面剪裁参数只能用于剪裁")
	}
	if f.Kind != FeatSurfaceExtrude && (f.Depth != 0 || f.Both || f.Midplane || f.Depth2 != 0 || f.EndCondition != "") {
		return fmt.Errorf("仅拉伸曲面支持指定深度")
	}
	if f.Kind.advancedSurface() {
		return f.validateAdvancedSurface()
	}
	if f.Kind != FeatSurfaceLoft && (len(f.ProfileSketchIDs) != 0 || f.SecondSketchID != "") {
		return fmt.Errorf("只有放样曲面可以使用多截面")
	}
	switch f.Kind {
	case FeatSurfaceExtrude:
		if f.SketchID == "" {
			return fmt.Errorf("请选择截面草图")
		}
		if !isFinite(f.Depth) || f.Depth <= 1e-6 || f.Depth > 1e7 || f.Both && (!isFinite(f.Depth2) || f.Depth2 <= 1e-6 || f.Depth2 > 1e7) {
			return fmt.Errorf("拉伸曲面每个方向的深度需大于 0 且不超过 10⁷ mm")
		}
		if !f.Both && f.Depth2 != 0 || f.EndCondition == "midplane" && !f.Midplane || (f.EndCondition == "both" || f.EndCondition == "twoDir") && !f.Both {
			return fmt.Errorf("拉伸方向与深度选项不匹配")
		}
		if f.Both && f.Midplane {
			return fmt.Errorf("中面与双向拉伸不能同时使用")
		}
		switch f.EndCondition {
		case "", "blind", "midplane", "both", "twoDir":
		default:
			return fmt.Errorf("拉伸曲面仅支持给定深度、中面和双向")
		}
	case FeatSurfaceLoft:
		if f.Reverse {
			return fmt.Errorf("请通过调整截面顺序改变放样方向")
		}
		if len(f.ProfileSketchIDs) == 0 && f.SketchID != "" && f.SecondSketchID != "" {
			return nil
		}
		if len(f.ProfileSketchIDs) < 2 || len(f.ProfileSketchIDs) > maxSurfaceProfiles {
			return fmt.Errorf("放样曲面需要 2 到 %d 个截面", maxSurfaceProfiles)
		}
		if f.SketchID != "" && f.SketchID != f.ProfileSketchIDs[0] || f.SecondSketchID != "" && f.SecondSketchID != f.ProfileSketchIDs[1] {
			return fmt.Errorf("放样截面顺序与草图引用不一致")
		}
	case FeatSurfaceOffset, FeatSurfaceExtend, FeatSurfaceUntrim:
		return f.validateSheetChange()
	case FeatSurfaceTrim:
		if f.SketchID != "" || f.SourceFeature == "" || f.TrimPlane == "" || !isFinite(f.TrimOffset) || math.Abs(f.TrimOffset) > 1e7 {
			return fmt.Errorf("剪裁曲面需指定源曲面、基准面和有效偏移")
		}
	}
	return nil
}

func (d *Document) evaluateSurface(f *Feature, res *BuildResult) (*Mesh, SurfaceBody, error) {
	info := SurfaceBody{ID: f.ID}
	if err := f.validateFeatureOptions(); err != nil {
		return nil, info, err
	}
	var mesh *Mesh
	var err error
	if f.Kind == FeatSurfaceNurbs && f.Net.TrimChains != nil {
		prefix := *d
		for i, feature := range d.Features {
			if feature == f {
				prefix.Features = d.Features[:i]
				break
			}
		}
		plan, e := prefix.ExactHistory(res)
		if e != nil {
			return nil, info, e
		}
		view := *res
		if len(view.BodyTess) == 0 {
			view.BodyTess = sourceTopology(view.Bodies)
			if view.pristineImport() != nil {
				for _, t := range view.BodyTess {
					t.applyFaceAreas(view.importedAreas)
				}
			}
		}
		net, seams, e := buildTrimBridge(view.MeasurementModel(plan), f.Net.TrimChains)
		if e != nil {
			return nil, info, e
		}
		f.Net, info.Seams = net, seams
		info.InternalSeams, info.TrimCorners = net.trimChecks, net.trimCorners
		info.TrimBlocks = net.trimBlocks
		info.TrimKnots = net.trimKnots
		info.TrimFragments = net.periodicFragments
		info.TrimTurns = net.phaseTurns
		info.TrimAxialTurns = net.axialTurns
		info.TrimNativeGaps = net.nativeGaps
		info.TrimRemapped = net.trimRemapped
	}
	if f.Kind == FeatSurfaceFill {
		fill, e := makePlanarFill(d.Sketch(f.SketchID))
		if e != nil {
			return nil, info, e
		}
		info.ApproxInput = fill.approx
		mesh, err = fill.mesh(f.ID)
	} else if f.Kind.advancedSurface() {
		if f.surfaceBridge() {
			for _, id := range f.SurfaceIDs {
				src := res.Surface(id)
				if src == nil || src.ConsumedBy != "" || src.ApproxInput {
					return nil, info, fmt.Errorf("混接源曲面 %q 必须位于当前特征之前且未被消耗", id)
				}
			}
			bridge, e := d.buildBridge(f)
			if e != nil {
				return nil, info, e
			}
			info.PatchCount = len(bridge.patches)
			info.Seams, e = bridge.checkSeams()
			if e != nil {
				return nil, info, e
			}
			info.InternalSeams, e = bridge.checkCircularMeridians()
			if e != nil {
				return nil, info, e
			}
			mesh, err = bridge.mesh(f.ID)
		} else if f.Kind == FeatSurfaceKnit {
			info.ApproxInput = !d.exactKnitSources(f, res)
			mesh, err = knitSurface(f, res)
		} else {
			mesh, info.ApproxInput, err = d.advancedSurfaceMesh(f, &info)
		}
	} else if f.Kind.changesSheet() {
		src := res.Surface(f.SourceFeature)
		if src == nil || src.ConsumedBy != "" {
			return nil, info, fmt.Errorf("源曲面 %q 不存在、被消耗或位于当前特征之后", f.SourceFeature)
		}
		if f.Kind == FeatSurfaceUntrim {
			id, e := d.restoredSheet(f)
			if e != nil {
				return nil, info, e
			}
			prior := res.Surface(id)
			if prior == nil || res.Effects[id] == nil {
				return nil, info, fmt.Errorf("找不到剪裁前的原始片体")
			}
			info = *prior
			info.ID, info.ConsumedBy, info.NormalWall = f.ID, "", nil
			mesh = res.Effects[id].Clone()
		} else {
			if src.ApproxInput {
				return nil, info, fmt.Errorf("等距与延伸要求解析曲面")
			}
			def, e := d.changedSheet(f.SourceFeature)
			if e != nil {
				return nil, info, e
			}
			if e = def.apply(f); e != nil {
				return nil, info, e
			}
			if def.spline != nil {
				info.PatchCount = 1
			} else if def.extruded != nil && def.extruded.interpolation != nil {
				info.PatchCount = len(def.extruded.interpolation.patches)
			}
			mesh, err = def.mesh(f.ID)
		}
	} else if f.Kind == FeatSurfaceTrim {
		src := res.Surface(f.SourceFeature)
		if src == nil || src.ConsumedBy != "" {
			return nil, info, fmt.Errorf("源曲面 %q 已失效、被消耗或位于剪裁之后", f.SourceFeature)
		}
		pl, e := d.datumPlane(res, f.TrimPlane)
		if e != nil {
			return nil, info, e
		}
		info.ApproxInput = src.ApproxInput
		info.CutNormal = pl.Normal()
		info.CutOrigin = pl.Origin.Add(info.CutNormal.Scale(f.TrimOffset))
		if f.Reverse {
			info.CutNormal = info.CutNormal.Scale(-1)
		}
		mesh, err = clipSurfaceMesh(res.Effects[f.SourceFeature], info.CutOrigin, info.CutNormal, true)
	} else {
		loft, e := d.surfaceSections(f)
		if e != nil {
			return nil, info, e
		}
		info.ApproxInput = loft.approx
		if loft.interpolation != nil {
			info.PatchCount = len(loft.interpolation.patches)
		}
		mesh, err = loft.mesh(f.ID)
	}
	if err != nil {
		return nil, info, err
	}
	info.BoundaryLoops, info.BoundaryLength, err = surfaceBoundary(mesh)
	if err != nil {
		return nil, info, fmt.Errorf("片体拓扑失败，%w", err)
	}
	info.Area = mesh.Area()
	if info.BoundaryLoops < 1 || !isFinite(info.Area) || info.Area <= 1e-8 {
		return nil, info, fmt.Errorf("无有效曲面边界或面积过小")
	}
	return mesh, info, nil
}
