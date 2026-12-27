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
	// HiddenSolids holds one-based ordinals only for an unmodified
	// imported solid sequence. A new construction history, boolean
	// operation or body selection invalidates these display references.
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
	if d.Imported != nil {
		_, _, _, raw, err := d.Imported.decode(false)
		if err != nil {
			return nil, err
		}
		plan.BRep = raw
	}
	hasBase := len(plan.BRep) > 0 && build.ImportedMetrics != nil && build.ImportedMetrics.Solids > 0
	sources := map[string]ExactStep{}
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
			if d.ExactNormalWall(f) {
				step, err = d.exactNormalWall(f, build)
				break
			}
			if fill, _, e := d.trimmedFill(f, build); e != nil {
				err = e
				break
			} else if fill != nil {
				step, err = d.exactPlanarWall(f, build, fill)
				break
			}
			var sweep *Feature
			var profile *Sketch
			sweep, profile, err = d.thickenProfile(f, build)
			if err == nil {
				step, err = exactSweep(sweep, profile)
			}
		case FeatExtrude, FeatRevolve:
			if f.Kind == FeatExtrude && f.EndCondition == "upToNext" {
				step, err = exactNext(f, d.Sketch(f.SketchID), build)
			} else {
				step, err = exactSweep(f, d.Sketch(f.SketchID))
			}
		case FeatHole:
			step, err = exactHoles(f, d.Sketch(f.SketchID))
		case FeatScale, FeatMirror, FeatMoveCopyBody, FeatCombine, FeatSplitBody, FeatDeleteKeepBody:
			step, err = d.exactBodies(f, build)
			if err != nil && f.Kind == FeatMirror && f.SourceFeature != "" && build.bodyInputs[f.ID] > 0 {
				if src, ok := sources[f.SourceFeature]; ok && canPatternExactly(d.Feature(f.SourceFeature).Kind) {
					var reflected []ExactStep
					reflected, err = d.exactReflectedFeature(f, src)
					if err == nil {
						plan.Steps = append(plan.Steps, reflected...)
						continue
					}
				}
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
			source := d.patternSeed(f)
			if f.Kind == FeatCurvePattern && f.SourceFeature == "" && build.bodyInputs[f.ID] == 1 {
				step, err = d.exactBodyPattern(f)
				break
			}
			if source == nil {
				return nil, &KernelError{FeatureID: f.ID, Reason: f.Name + " 需要可识别的阵列源"}
			}
			src, ok := sources[source.ID]
			if !ok || !canPatternExactly(source.Kind) {
				return nil, &KernelError{FeatureID: f.ID, Reason: f.Name + " 需要可精确重建的拉伸、旋转、扫描、管路、放样、边界或孔特征"}
			}
			// Boss instances remain independent even if the original merged.
			src = instanceMode(src, false)
			copies, e := d.exactPattern(f, src)
			if e != nil {
				return nil, &KernelError{FeatureID: f.ID, Reason: fmt.Sprintf("%s，%v", f.Name, e)}
			}
			plan.Steps = append(plan.Steps, copies...)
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
			switch step.Kind {
			case 0:
				step.Kind = exactNewExtrude
			case 1:
				step.Kind = exactNewRevolve
			}
		}
		step.ID = stepID(f.ID)
		step.Owner = f.ID
		for i := range cuts {
			cuts[i].Owner = f.ID
		}
		sources[f.ID] = step
		if f.Kind == FeatExtrude && f.EndCondition == "upToNext" {
			step = checkedNextStep(f, build, step)
		}
		plan.Steps = append(plan.Steps, step)
		plan.Steps = append(plan.Steps, cuts...)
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
		plan.Steps = append(plan.Steps, step)
	}
	if d.Imported != nil && d.Imported.Parasolid != nil && len(plan.Steps) == 0 {
		plan.HiddenSolids = slices.Clone(d.Imported.Parasolid.HiddenSolids)
		plan.retained = d.Imported.retained
	}
	plan.materials = d.exactMaterials(build)
	return plan, nil
}

func setExactFrame(p []float64, pl Plane) {
	p[20] = 1
	for i, v := range []Vec3{pl.Origin, pl.XDir, pl.YDir, pl.Normal()} {
		copy(p[21+3*i:], []float64{v.X, v.Y, v.Z})
	}
}

func exactSweep(f *Feature, s *Sketch) (ExactStep, error) {
	var step ExactStep
	if s == nil {
		return step, fmt.Errorf("缺少草图")
	}
	if f.Kind == FeatRevolve && (f.AxisEntityID != "" || f.Axis == "entity") {
		// Express any sketch axis as the local +X axis. Transform the analytically
		// defined entities, keeping the underlying document in its original frame.
		origin, u, err := revolveLine(s, f.AxisEntityID)
		if err != nil {
			return step, err
		}
		pl := s.Plane
		s = s.Clone()
		s.Plane.Origin = pl.ToWorld(origin)
		s.Plane.XDir = pl.XDir.Scale(u.X).Add(pl.YDir.Scale(u.Y))
		s.Plane.YDir = pl.Normal().Cross(s.Plane.XDir)
		for _, e := range s.Entities {
			for i, v := range e.Pts {
				v = v.Sub(origin)
				e.Pts[i] = V2(v.Dot(u), v.Dot(u.Perp()))
			}
			if e.Kind == EntityEllipse {
				e.Rotation -= u.Angle()
			}
		}
	}
	s, err := selectedExactSketch(f, s)
	if err != nil {
		return step, err
	}
	if f.Thin {
		if len(f.ContourIDs) > 0 {
			return step, fmt.Errorf("薄壁选区暂不支持精确交换")
		}
		s, err = analyticThin(s, f.ThinThickness, 0, f.ThinType)
		if err != nil {
			return step, err
		}
	}
	if f.needsRuledExtrusion(s) {
		return exactDraftExtrusion(f, s)
	}
	var p []float64
	if f.Kind == FeatExtrude {
		p, err = extrusionProfile(s, nil)
	} else {
		p, err = exactProfileParams(s)
	}
	if err != nil {
		return step, err
	}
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
		if isSpline {
			index := 5
			if p[13] == 1 {
				index = 4
			}
			if p[index] < -1e-7 && p[index+2] > 1e-7 {
				return ExactStep{}, fmt.Errorf("样条轮廓不能穿过旋转轴")
			}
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

func (d *Document) exactPattern(f *Feature, src ExactStep) ([]ExactStep, error) {
	items, err := d.patternPlacements(f)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 || len(items) > 2047 || len(src.Values) > 1<<20/len(items) {
		return nil, fmt.Errorf("阵列超出精确交换容量")
	}
	var steps []ExactStep
	stride := len(src.Values)
	if src.Kind == 4 {
		stride = 37
	}
	for _, item := range items {
		p := append([]float64(nil), src.Values...)
		switch src.Kind {
		case exactRuledSolid, exactCircularLoft, exactPipeBody:
			if err := placeProfileTool(src.Kind, p, item.mat); err != nil {
				return nil, err
			}
		default:
			for i := 0; i < len(p); i += stride {
				frame := p[i : i+stride]
				v := func(j int) Vec3 { return V3(frame[j], frame[j+1], frame[j+2]) }
				setExactFrame(frame, Plane{Origin: item.mat.Transform(v(21)), XDir: item.mat.TransformDir(v(24)), YDir: item.mat.TransformDir(v(27))})
			}
		}
		steps = append(steps, ExactStep{Owner: f.ID, ID: stepID(f.ID + "/" + item.key), Kind: src.Kind, Values: p})
	}
	return steps, nil
}
