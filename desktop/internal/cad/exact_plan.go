package cad

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
)

const (
	exactBlindHoles    int32 = 6
	exactFillet        int32 = 7
	exactChamfer       int32 = 8
	exactShell         int32 = 9
	exactNewExtrude    int32 = 12
	exactNewRevolve    int32 = 13
	exactSplineBody    int32 = 16
	exactMultiShell    int32 = 21
	exactStationFillet int32 = 23
	exactNormalWall    int32 = 25
	exactRadialShell   int32 = 33
)

// ExactPlan is independent of tessellation. Kinds 0–5 use the Geometry ABI,
// later kinds are handled only by desktop. Neither triangles nor an approximation of an
// unsupported feature may enter an exact export.
type ExactPlan struct {
	retained *retainedSolid
	BRep     []byte
	Steps    []ExactStep
	// Direct file ordinals are valid for an unchanged imported sequence
	// or a uniform state. Otherwise resolve visibility on the output.
	visibility   *solidVisibility
	HiddenSolids []uint32        `json:"-"`
	materials    []exactMaterial // evaluated separately from construction history
}

// SolidWorksGeometry is available only while the base solid is unchanged.
// Check the final plan as selections, coordinate frames and assembly cuts
// can all be applied after initial history construction.
func (p *ExactPlan) unchangedSolidWorksBase() bool {
	return p != nil && p.retained != nil && len(p.Steps) == 0 && p.retained.brep == sha256.Sum256(p.BRep)
}

func (p *ExactPlan) SolidWorksGeometry() string {
	if p.unchangedSolidWorksBase() && !p.retained.fromFile {
		return p.retained.packet
	}
	return ""
}

type ExactStep struct {
	Owner  string // parent feature, including expanded holes and array instances
	ID     [16]byte
	Kind   int32
	Values []float64
}

func stepID(id string) [16]byte {
	sum := sha256.Sum256([]byte("openSolid/exchange/" + id))
	return [16]byte(sum[:16])
}

func (d *Document) ExactHistory(build *BuildResult) (*ExactPlan, error) {
	if err := d.CheckGeometryHistory(build); err != nil {
		return nil, err
	}
	plan := &ExactPlan{}
	// Apply the worker request limits to the *expanded* history, including
	// region tools, mirror frame changes and nested pattern copies.
	remaining := 1 << 20
	emit := func(steps ...ExactStep) error {
		for _, step := range steps {
			if len(plan.Steps) >= 2048 || len(step.Values) > remaining {
				return &KernelError{FeatureID: step.Owner, Reason: "展开后的精确历史超过 2048 步或 1048576 个参数"}
			}
			remaining -= len(step.Values)
			plan.Steps = append(plan.Steps, step)
		}
		return nil
	}
	if d.Imported != nil {
		_, _, _, raw, err := d.Imported.decode(false)
		if err != nil {
			return nil, err
		}
		plan.BRep = raw
	}
	hasBase := len(plan.BRep) > 0 && build.ImportedMetrics != nil && build.ImportedMetrics.Solids > 0
	sources := map[string][]ExactStep{}
	for _, f := range d.Features {
		if build.RolledBack[f.ID] || f.Suppressed {
			continue
		}
		var step ExactStep
		var cuts []ExactStep
		var err error
		switch f.Kind {
		case FeatSurfaceKnit:
			if !f.KnitSolid() {
				continue
			}
			step, err = d.exactSolidKnit(f, build)
		case FeatSurfaceExtrude, FeatSurfaceLoft, FeatSurfaceTrim, FeatSurfaceExtend, FeatSurfaceOffset, FeatSurfaceUntrim, FeatSurfaceFill, FeatSurfaceNurbs, FeatSurfaceBlend, FeatSurfaceBoundary:
			// Package surviving open shells after the solid tree.
			continue
		case FeatStructuralMember, FeatWeldmentTrim, FeatEndCap, FeatGusset, FeatWeldBead:
			edit := build.bodyEdits[f.ID]
			step, err = edit.step()
			if err == nil {
				cuts = edit.following()
			}
		case FeatSheet:
			if f.Sheet == nil || len(plan.BRep)+len(plan.Steps) > 0 {
				return nil, fmt.Errorf("钣金基体必须位于特征树首位")
			}
			var profile *Sketch
			profile, err = f.Sheet.Profile(f.ID, PlaneXY())
			if err == nil {
				step, err = exactSweep(&Feature{Kind: FeatExtrude, Depth: f.Sheet.Width, Op: "boss"}, profile)
				if err == nil {
					cuts, err = f.Sheet.exactPanelHoles(f.ID, profile)
				}
			}
		case FeatPipe:
			step, err = d.exactPipe(f)
		case FeatSweep:
			step, err = d.exactProfileSweep(f)
		case FeatLoft, FeatBoundary:
			step, err = d.exactLoft(f)
		case FeatThicken:
			step, err = d.exactThickening(f, build)
		case FeatExtrude, FeatRevolve:
			steps, e := d.exactSolidSweeps(f, build)
			if e != nil {
				err = e
				break
			}
			for i := range steps {
				tool := &steps[i]
				if !f.Merge && (hasBase || len(plan.Steps) > 0) {
					tool.independentBoss()
				}
				tool.Owner = f.ID
				if len(steps) == 1 {
					tool.ID = stepID(f.ID)
				}
				applied := *tool
				if f.Kind == FeatExtrude && f.EndCondition == "upToNext" {
					applied = checkedNextStep(f, build, applied)
				}
				if err := emit(applied); err != nil {
					return nil, err
				}
			}
			sources[f.ID] = steps
			continue
		case FeatHole:
			step, err = exactHoles(f, d.Sketch(f.SketchID))
		case FeatScale, FeatMirror, FeatMoveCopyBody, FeatCombine, FeatSplitBody, FeatDeleteKeepBody:
			step, err = d.exactBodies(f, build)
			if f.Kind != FeatMirror || build.bodyInputs[f.ID] == 0 {
				break
			}
			source := d.patternSeed(f)
			if source == nil {
				break
			}
			src := d.instanceTools(f, build, sources[source.ID])
			if len(src) == 0 {
				break
			}
			reflected, e := build.exactReflectedFeature(f, src)
			if e == nil {
				// A direct whole-body mirror is cheaper. Keep the tool
				// sequence for a later instance of only this effect.
				sources[f.ID] = reflected
			}
			if err != nil {
				if e != nil {
					err = e
					break
				}
				if err := emit(reflected...); err != nil {
					return nil, err
				}
				continue
			}
		case FeatPlastic, FeatReplaceFace, FeatMoveFace, FeatDeleteFace, FeatDraft, FeatDome, FeatRib, FeatWrap, FeatSplitLine, FeatThread:
			step, err = build.bodyEdits[f.ID].step()
		case FeatShell:
			step, err = exactHollow(f, build)
		case FeatFillet, FeatChamfer:
			if build.bodyInputs[f.ID] > 1 {
				step, err = build.bodyEdits[f.ID].step()
			} else {
				step, err = exactDetail(f, build.detailPicks[f.ID])
			}
		case FeatPattern, FeatCircular, FeatCurvePattern, FeatSketchPattern:
			// The native array operator duplicates a complete part. Desktop arrays
			// repeat only the original feature, so copy its analytic input frame.
			if f.SourceFeature == "" && f.Op != "" && f.Op != "boss" {
				return nil, &KernelError{FeatureID: f.ID, Reason: "切除或合并阵列需要明确的源特征"}
			}
			source := d.patternSeed(f)
			if d.wholeBodyPattern(f, build) {
				step, err = d.exactBodyPattern(f)
				if err == nil && source != nil && len(sources[source.ID]) != 0 {
					// A later array needs only the generated copies, not
					// the prior part duplicated by the fast body operator.
					if copies, e := d.exactPattern(f, sources[source.ID], false, build); e == nil {
						sources[f.ID] = copies
					}
				}
				break
			}
			if source == nil {
				return nil, &KernelError{FeatureID: f.ID, Reason: f.Name + " 需要可识别的阵列源"}
			}
			src := d.instanceTools(f, build, sources[source.ID])
			if len(src) == 0 {
				return nil, &KernelError{FeatureID: f.ID, Reason: f.Name + " 需要可精确重建的源特征或实例"}
			}
			copies, e := d.exactPattern(f, src, build.Ops[source.ID] == "merge", build)
			if e != nil {
				return nil, &KernelError{FeatureID: f.ID, Reason: fmt.Sprintf("%s，%v", f.Name, e)}
			}
			sources[f.ID] = copies
			if err := emit(copies...); err != nil {
				return nil, err
			}
			continue
		default:
			return nil, &KernelError{FeatureID: f.ID, Reason: fmt.Sprintf("%s（%s）尚不支持精确交换，请使用网格导出", f.Name, f.Kind)}
		}
		if err != nil {
			return nil, &KernelError{FeatureID: f.ID, Reason: fmt.Sprintf("%s，%v", f.Name, err)}
		}
		// Preserve independent bodies even when their faces are coincident.
		// Only extrusion and revolution bosses use shared kinds 0 and 1.
		if !f.Merge && (hasBase || len(plan.Steps) > 0) {
			step.independentBoss()
		}
		step.ID = stepID(f.ID)
		step.Owner = f.ID
		for i := range cuts {
			cuts[i].Owner = f.ID
		}
		if canPatternExactly(f.Kind) || f.KnitSolid() {
			sources[f.ID] = []ExactStep{step}
		}
		if err := emit(step); err != nil {
			return nil, err
		}
		if err := emit(cuts...); err != nil {
			return nil, err
		}
	}
	for _, info := range build.Surfaces {
		if info.ConsumedBy != "" || info.ID == "import" {
			continue
		}
		// Restoring every trim on imported sheets leaves the original
		// open shape active without an extra worker command.
		if f := d.Feature(info.ID); f != nil && f.Kind == FeatSurfaceUntrim {
			if id, e := d.restoredSheet(f); e == nil && id == "import" {
				continue
			}
		}
		step, err := d.surfaceStep(build, info.ID)
		if err != nil {
			return nil, &KernelError{FeatureID: info.ID, Reason: fmt.Sprintf("曲面 %s，%v", info.ID, err)}
		}
		step.Owner = info.ID
		if err := emit(step); err != nil {
			return nil, err
		}
	}
	if d.Imported != nil && d.Imported.Parasolid != nil && len(plan.Steps) == 0 {
		plan.HiddenSolids = slices.Clone(d.Imported.Parasolid.HiddenSolids)
		plan.retained = d.Imported.retained
	}
	plan.materials = d.exactMaterials(build)
	return plan, nil
}

func (d *Document) exactThickening(f *Feature, b *BuildResult) (ExactStep, error) {
	if d.ExactNormalWall(f) {
		return d.exactNormalWall(f, b)
	}
	fill, _, err := d.trimmedFill(f, b)
	if err != nil {
		return ExactStep{}, err
	}
	if fill != nil {
		return d.exactPlanarWall(f, b, fill)
	}
	sweep, profile, err := d.thickenProfile(f, b)
	if err != nil {
		return ExactStep{}, err
	}
	return exactSweep(sweep, profile)
}

func setExactFrame(p []float64, pl Plane) {
	p[20] = 1
	for i, v := range []Vec3{pl.Origin, pl.XDir, pl.YDir, pl.Normal()} {
		copy(p[21+3*i:], []float64{v.X, v.Y, v.Z})
	}
}

func (step *ExactStep) independentBoss() {
	switch step.Kind {
	case 0:
		step.Kind = exactNewExtrude
	case 1:
		step.Kind = exactNewRevolve
	}
}

func exactSweep(f *Feature, s *Sketch) (ExactStep, error) {
	steps, err := solidProfileSteps(f, s, false)
	if err != nil {
		return ExactStep{}, err
	}
	if len(steps) != 1 {
		return ExactStep{}, fmt.Errorf("该操作需要单一连通截面")
	}
	return steps[0], nil
}

func prepareSolidProfile(f *Feature, s *Sketch) (*Sketch, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	s, err := selectedExactSketch(f, s)
	if err != nil {
		return nil, err
	}
	s, err = expandProfileText(s)
	if err != nil {
		return nil, err
	}
	if f.Kind == FeatRevolve && (f.AxisEntityID != "" || f.Axis == "entity") {
		// Express any sketch axis as the local +X axis. Transform the analytically
		// defined entities, keeping the underlying document in its original frame.
		origin, u, err := revolveLine(s, f.AxisEntityID)
		if err != nil {
			return nil, err
		}
		pl := s.Plane
		s = s.Clone()
		s.Plane.Origin = pl.ToWorld(origin)
		s.Plane.XDir = pl.XDir.Scale(u.X).Add(pl.YDir.Scale(u.Y))
		s.Plane.YDir = pl.Normal().Cross(s.Plane.XDir)
		for _, e := range s.Entities {
			if e == nil {
				continue
			}
			for i, v := range e.Pts {
				v = v.Sub(origin)
				e.Pts[i] = V2(v.Dot(u), v.Dot(u.Perp()))
			}
			switch e.Kind {
			case EntityEllipse, EntityPartialEllipse:
				e.Rotation -= u.Angle()
			case EntityCenterpointArcSlot:
				e.StartAngle -= u.Angle()
				e.EndAngle -= u.Angle()
			}
		}
	}
	if f.Kind == FeatRevolve && !f.Thin && s.hasProfileEntity(EntityCenterpointArcSlot) {
		for _, e := range s.Entities {
			if e != nil && !e.Construction && e.Kind == EntityCenterpointArcSlot {
				if err := checkArcSlotAxis(e, Vec2{}, f.meridianNormal()); err != nil {
					return nil, err
				}
			}
		}
		s, err = expandArcSlots(s)
		if err != nil {
			return nil, err
		}
	}
	if f.Thin {
		if len(f.ContourIDs) > 0 {
			return nil, fmt.Errorf("薄壁选区暂不支持精确交换")
		}
		s, err = analyticThin(s, f.ThinThickness, 0, f.ThinType)
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func solidProfileSteps(f *Feature, s *Sketch, forceRuled bool) ([]ExactStep, error) {
	s, err := prepareSolidProfile(f, s)
	if err != nil {
		return nil, err
	}
	var p []float64
	var rings [][]exactSeg
	var regions []profileRegion
	ruled := forceRuled || f.needsRuledExtrusion(s)
	if ruled && !forceRuled && f.Kind == FeatExtrude && !f.Thin && f.Draft == 0 && f.Draft2 == 0 && s.hasCurvedLimitProfile() {
		return exactInclinedSteps(f, s)
	}
	if f.Kind == FeatRevolve {
		if ruled {
			return nil, fmt.Errorf("旋转不支持拉伸拔模")
		}
		profile, err := s.chordSection()
		if err != nil {
			return nil, err
		}
		if profile != nil {
			params, err := profile.revolutionParams(f.meridianNormal())
			if err != nil {
				return nil, err
			}
			step, err := encodeSolidSweep(f, s, params)
			if err != nil {
				return nil, err
			}
			return []ExactStep{step}, nil
		}
	}
	if ruled || f.Kind != FeatExtrude {
		p, err = collectExactRegions(s, nil, &rings, &regions)
	} else {
		p, err = extrusionRegions(s, nil, &regions)
	}
	if err != nil {
		return nil, err
	}
	if len(regions) == 0 {
		regions = []profileRegion{rings}
	}
	steps := make([]ExactStep, len(regions))
	for i, r := range regions {
		if f.Kind == FeatRevolve && f.crossesRevolveAxis(r) {
			return nil, fmt.Errorf("旋转轮廓不能穿过旋转轴")
		}
		if ruled {
			if _, err = checkDraftRings(r); err == nil {
				steps[i], err = exactDraftRings(f, s, r)
			}
		} else {
			params := p
			if params == nil {
				params, err = r.sweepParams(f, s)
				if err != nil {
					return nil, err
				}
			}
			steps[i], err = encodeSolidSweep(f, s, params)
		}
		if err != nil {
			return nil, err
		}
		if len(regions) > 1 {
			steps[i].ID = r.toolID(f.ID, i)
		}
	}
	return steps, nil
}

func encodeSolidSweep(f *Feature, s *Sketch, p []float64) (ExactStep, error) {
	var step ExactStep
	var err error
	isSpline := p[2] == osProfileSplineLoop
	setExactFrame(p, s.Plane)
	if f.Reverse {
		p[11] = 1
	}
	if isSpline {
		step.Kind = exactSplineBody
		p[1] = f.solidMode()
	} else if f.Op == "cut" {
		step.Kind = 2
	}
	if f.Kind == FeatExtrude {
		p[8] = f.Depth
		switch f.EndCondition {
		case "", "blind", "twoDir", "midplane", "through":
		case "upToSurface", "offsetFromSurface", "upToVertex":
			p[8], err = targetDepth(s, f)
			if err != nil {
				return step, err
			}
		default:
			return step, fmt.Errorf("不支持终止条件 %q 的精确交换", f.EndCondition)
		}
		if f.Through || f.EndCondition == "through" {
			if f.Op != "cut" || f.Midplane || f.Both {
				return step, fmt.Errorf("完全贯穿仅支持单向切除")
			}
			p[18] = 1
			p[8] = math.Max(1, p[8])
		} else if f.Midplane || f.EndCondition == "midplane" {
			p[12] = 1
		} else if f.Both || f.EndCondition == "twoDir" {
			p[9] = f.Depth2
			if p[9] <= 0 {
				p[9] = p[8]
			}
		}
	} else {
		if !isSpline {
			step.Kind++
			// GeometryBridge builds in local (u, n, v) order, then maps that
			// left-handed frame onto desktop's right-handed (u, v, n). Under
			// that reflection an axial rotation changes sign, for either axis.
			// Keep the two angular spans in place; only the direction flips.
			p[11] = 1 - p[11]
		}
		p[0] = 1
		if f.AxisEntityID == "" && f.Axis != "x" {
			p[13] = 1
		}
		p[14] = f.Angle
		if p[14] == 0 {
			p[14] = 360
		}
		if f.Midplane {
			p[14] /= 2
			p[15] = p[14]
		} else if f.Both && f.Angle2 > 0 {
			p[15] = math.Min(360-p[14], f.Angle2)
		}
	}
	step.Values = p
	return step, nil
}

func exactHoles(f *Feature, s *Sketch) (ExactStep, error) {
	var step ExactStep
	h, err := f.HoleSection()
	if err != nil {
		return step, err
	}
	sites, err := HoleLocations(s, h)
	if err != nil {
		return step, err
	}
	if len(sites) > 2048 {
		return step, fmt.Errorf("精确交换最多支持单个特征 2048 个孔位")
	}
	if !h.Through {
		// Desktop step 6: one workplane, a section shared by all holes and
		// local UV points. A rectangular pattern can transform the whole frame.
		p := make([]float64, osBaseParamCount)
		setExactFrame(p, s.Plane)
		nodes := h.stations(h.Depth)
		p = append(p, float64(len(nodes)))
		for _, n := range nodes {
			p = append(p, n.X, n.Y)
		}
		for _, site := range sites {
			p = append(p, site.UV.X, site.UV.Y)
		}
		return ExactStep{Kind: exactBlindHoles, Values: p}, nil
	}
	step.Kind = 4
	for _, site := range sites {
		c := site.UV
		hp := make([]float64, 37)
		setExactFrame(hp, s.Plane)
		hp[2], hp[4], hp[5], hp[6], hp[7] = osProfileCircle, c.X, c.Y, c.X+h.Diameter/2, c.Y
		hp[8], hp[11], hp[18] = 1, 1, 1
		if h.HeadAngle > 0 {
			hp[33], hp[34], hp[36] = 2, h.HeadDiameter, h.HeadAngle
		} else if h.HeadDiameter > 0 {
			hp[33], hp[34], hp[35] = 1, h.HeadDiameter, h.HeadDepth
		}
		step.Values = append(step.Values, hp...)
	}
	return step, nil
}
