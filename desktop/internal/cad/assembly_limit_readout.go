package cad

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// LimitStatus classifies a limit mate's current value against its [Min, Max] interval.
type LimitStatus string

const (
	LimitStatusLower   LimitStatus = "lower"
	LimitStatusUpper   LimitStatus = "upper"
	LimitStatusInside  LimitStatus = "inside"
	LimitStatusLocked  LimitStatus = "locked"
	LimitStatusOutside LimitStatus = "outside"

	limitReadoutDistTol  = 1e-4 // mm
	limitReadoutAngleTol = 1e-4 // deg
)

// LimitReading is the read-only geometric readout of a MateLimitDistance or MateLimitAngle mate.
// Value, Min, Max, ToLower, and ToUpper share Unit ("mm" or "deg"), with:
//   - ToLower = Value - Min (>= 0 when on or above the lower bound; < 0 when below Min)
//   - ToUpper = Max - Value (>= 0 when on or below the upper bound; < 0 when above Max)
type LimitReading struct {
	Value   float64     `json:"value"`
	Min     float64     `json:"min"`
	Max     float64     `json:"max"`
	ToLower float64     `json:"toLower"`
	ToUpper float64     `json:"toUpper"`
	Unit    string      `json:"unit"`
	Status  LimitStatus `json:"status"`
}

// LimitReadout evaluates the current limit reading for the mate identified by mateID
// without rebuilding or mutating the assembly document.
func (a *AssemblyDoc) LimitReadout(mateID string) (LimitReading, error) {
	if a == nil {
		return LimitReading{}, fmt.Errorf("装配体为空")
	}
	m := a.Mate(mateID)
	if m == nil {
		return LimitReading{}, fmt.Errorf("未找到配合 %s", mateID)
	}
	return m.LimitReadout(a)
}

// LimitReadout evaluates the current geometric value, bounds, remaining travel to both
// ends, unit, and boundary status for a limit mate without rebuilding or mutating the
// assembly document. Its geometry and sign semantics strictly match the assembly solver.
func (m *Mate) LimitReadout(a *AssemblyDoc) (LimitReading, error) {
	if m == nil {
		return LimitReading{}, fmt.Errorf("配合为空")
	}
	if a == nil {
		return LimitReading{}, fmt.Errorf("装配体为空")
	}
	if !m.Kind.IsLimit() {
		return LimitReading{}, fmt.Errorf("配合 %s 不是限位配合", m.Kind)
	}
	if m.Suppressed {
		return LimitReading{}, fmt.Errorf("限位配合已压缩")
	}
	if len(m.BrokenRefs) > 0 {
		if m.Error != "" {
			return LimitReading{}, fmt.Errorf("%s", m.Error)
		}
		return LimitReading{}, fmt.Errorf("限位配合存在失效引用：%s", strings.Join(m.BrokenRefs, ","))
	}

	rA, rB, err := m.limitRefs(a.Component)
	if err != nil {
		return LimitReading{}, err
	}
	return measureLimitReading(m, rA, rB)
}

// Validate the persisted reference before the solver or a read-only report
// uses its directions. An invalid datum must never fall back to Front.
func (m *Mate) limitRefs(lookup func(string) *AssemblyComponent) (worldRef, worldRef, error) {
	a, err := evalLimitReadoutRef(lookup, "A", m.RefA)
	if err != nil {
		return worldRef{}, worldRef{}, err
	}
	b, err := evalLimitReadoutRef(lookup, "B", m.RefB)
	if err != nil {
		return worldRef{}, worldRef{}, err
	}
	return a, b, validateLimitMate(m, a, b)
}

func evalLimitReadoutRef(lookup func(string) *AssemblyComponent, slot string, ref MateRef) (worldRef, error) {
	if strings.TrimSpace(ref.RefKind) == "" {
		return worldRef{}, fmt.Errorf("限位配合参考 %s 缺失或缺少几何类型", slot)
	}
	if !isFiniteVec3(ref.LocalPoint) || !isFiniteVec3(ref.LocalNormal) || !isFiniteVec3(ref.LocalAxis) || !isFinite(ref.Radius) || ref.Radius < 0 {
		return worldRef{}, fmt.Errorf("限位配合参考 %s 几何参数无效", slot)
	}

	pose := IdentityPose()

	if ref.ComponentID == "" {
		if ref.SubPath != "" {
			return worldRef{}, fmt.Errorf("限位配合参考 %s 装配体基准不允许包含子路径", slot)
		}
		if ref.RefKind == "plane" {
			if ref.TopoID != "" && ref.TopoID != "Front" && ref.TopoID != "Top" && ref.TopoID != "Right" {
				return worldRef{}, fmt.Errorf("限位配合参考 %s 未知基准面 %s", slot, ref.TopoID)
			}
			if ref.TopoID == "" && ref.LocalNormal.Len() < 0.5 && ref.LocalAxis.Len() < 0.5 {
				return worldRef{}, fmt.Errorf("限位配合参考 %s 基准面缺少方向或标识", slot)
			}
		}
	} else {
		c := lookup(ref.ComponentID)
		if c == nil {
			return worldRef{}, fmt.Errorf("限位配合参考 %s 零部件 %s 不存在", slot, ref.ComponentID)
		}
		if c.Suppressed {
			return worldRef{}, fmt.Errorf("限位配合参考 %s 零部件 %s 已压缩", slot, c.Name)
		}
		if !isFiniteVec3(c.Pose.Pos) || !isFiniteQuat(c.Pose.Rot) {
			return worldRef{}, fmt.Errorf("限位配合参考 %s 零部件 %s 姿态无效", slot, c.Name)
		}
		if ref.SubPath != "" {
			if err := validateMateSubPath(ref, maxSubAssemblyDepth); err != nil {
				return worldRef{}, fmt.Errorf("限位配合参考 %s %w", slot, err)
			}
			if c.EmbeddedAssembly == nil {
				return worldRef{}, fmt.Errorf("限位配合参考 %s 零部件 %s 不是子装配，不能使用子路径 %s", slot, c.Name, ref.SubPath)
			}
			if ref.TopoID == "" {
				return worldRef{}, fmt.Errorf("限位配合参考 %s 子装配参考缺少拓扑标识", slot)
			}
			if err := checkLimitSubPathTarget(c.EmbeddedAssembly, ref.SubPath); err != nil {
				return worldRef{}, fmt.Errorf("限位配合参考 %s %w", slot, err)
			}
		} else if c.EmbeddedAssembly != nil && ref.TopoID != "" {
			return worldRef{}, fmt.Errorf("限位配合参考 %s 请在子装配中指定配合零件的路径", slot)
		}
		pose = c.Pose.Normalized()
	}
	return mateWorldRef(ref, pose, -1), nil
}

func checkLimitSubPathTarget(sub *AssemblyDoc, subPath string) error {
	segs := strings.Split(subPath, "/")
	cur := sub
	for i, seg := range segs {
		if cur == nil {
			return fmt.Errorf("子装配路径 %s 超出嵌套层级", subPath)
		}
		var comp *AssemblyComponent
		if strings.Contains(seg, ":") {
			parts := strings.Split(seg, ":")
			pat := cur.Pattern(parts[0])
			if pat == nil || pat.Suppressed {
				return fmt.Errorf("子装配未找到可用的阵列 %s", parts[0])
			}
			if !pat.hasInstance(parts) {
				return fmt.Errorf("子装配阵列实例 %s 不存在", seg)
			}
			comp = cur.Component(parts[1])
		} else {
			comp = cur.Component(seg)
		}
		if comp == nil || comp.Suppressed {
			return fmt.Errorf("子装配未找到可用的零件 %s", subPath)
		}
		if i == len(segs)-1 {
			if comp.EmbeddedAssembly != nil {
				return fmt.Errorf("子装配路径 %s 指向子装配节点而非零件", subPath)
			}
			return nil
		}
		cur = comp.EmbeddedAssembly
	}
	return fmt.Errorf("子装配路径 %s 无效", subPath)
}

// validateMateSubPath has already checked the segment shape. Match the
// source and indices produced by expandComponentPattern, excluding the seed.
func (pat *ComponentPattern) hasInstance(parts []string) bool {
	if !slices.Contains(pat.SourceIDs, parts[1]) {
		return false
	}
	i, err := strconv.Atoi(parts[2])
	if err != nil || strconv.Itoa(i) != parts[2] {
		return false
	}
	if pat.Kind == "circular" {
		return len(parts) == 3 && i > 0 && i < pat.Count1
	}
	if pat.Kind != "linear" || len(parts) != 4 {
		return false
	}
	j, err := strconv.Atoi(parts[3])
	return err == nil && strconv.Itoa(j) == parts[3] && (i > 0 || j > 0) &&
		i < max(1, pat.Count1) && j < max(1, pat.Count2)
}

func measureLimitReading(m *Mate, rA, rB worldRef) (LimitReading, error) {
	var (
		val  float64
		unit string
		tol  float64
	)

	switch m.Kind {
	case MateLimitDistance:
		unit = "mm"
		// The signed projection or radial separation alone is not a valid
		// reading when the two directions violate the mate's other rows.
		const directionTol = 1e-5
		if limitDistanceNeedsParallel(rA.kind, rB.kind) {
			dot := rA.u.Dot(rB.u)
			if rA.u.Cross(rB.u).Len() > directionTol ||
				m.Alignment == "aligned" && dot < 0 || m.Alignment == "antiAligned" && dot > 0 {
				return LimitReading{}, fmt.Errorf("限位距离的两个参考未按指定方向平行")
			}
		} else if rA.kind != "point" && rB.kind != "point" && math.Abs(rA.u.Dot(rB.u)) > directionTol {
			return LimitReading{}, fmt.Errorf("限位距离的轴线与平面不平行")
		}
		tol = limitReadoutDistTol

		signedDist := func(a, b worldRef, nA Vec3) float64 {
			d := b.p.Sub(a.p).Dot(nA)
			if m.Flip {
				d = -d
			}
			return d
		}
		radialDist := func(a, b worldRef) float64 {
			d := b.p.Sub(a.p)
			dPerp := d.Sub(a.u.Scale(d.Dot(a.u)))
			return dPerp.Len()
		}

		switch {
		case rA.kind == "plane":
			val = signedDist(rA, rB, rA.u)
		case rB.kind == "plane":
			val = signedDist(rB, rA, rB.u)
		case rA.kind == "axis" || rA.kind == "cyl":
			val = radialDist(rA, rB)
		case rB.kind == "axis" || rB.kind == "cyl":
			val = radialDist(rB, rA)
		default:
			val = rB.p.Sub(rA.p).Len()
		}
	case MateLimitAngle:
		unit = "deg"
		tol = limitReadoutAngleTol

		theta, _, _ := limitAngleMeasured(rA.u, rB.u, m.Flip)
		val = theta * 180.0 / math.Pi

	default:
		return LimitReading{}, fmt.Errorf("配合 %s 不是限位配合", m.Kind)
	}

	if !isFinite(val) {
		return LimitReading{}, fmt.Errorf("限位读数计算结果无效")
	}

	// Avoid reporting tiny negative travel caused by solver roundoff at
	// a stop. Do not round interior values or collapse a narrow interval.
	if val < m.Min && m.Min-val < 1e-7 {
		val = m.Min
	} else if val > m.Max && val-m.Max < 1e-7 {
		val = m.Max
	}
	val = normalizeZero(val)
	minVal := normalizeZero(m.Min)
	maxVal := normalizeZero(m.Max)
	toLower := normalizeZero(val - minVal)
	toUpper := normalizeZero(maxVal - val)

	return LimitReading{
		Value:   val,
		Min:     minVal,
		Max:     maxVal,
		ToLower: toLower,
		ToUpper: toUpper,
		Unit:    unit,
		Status:  classifyLimitStatus(val, minVal, maxVal, tol, m.limitLocked()),
	}, nil
}

func classifyLimitStatus(val, minVal, maxVal, tol float64, isEq bool) LimitStatus {
	if val < minVal-tol || val > maxVal+tol {
		return LimitStatusOutside
	}
	if isEq {
		return LimitStatusLocked
	}
	atLower := val <= minVal+tol
	atUpper := val >= maxVal-tol
	switch {
	case atLower && atUpper:
		if math.Abs(val-minVal) <= math.Abs(val-maxVal) {
			return LimitStatusLower
		}
		return LimitStatusUpper
	case atLower:
		return LimitStatusLower
	case atUpper:
		return LimitStatusUpper
	default:
		return LimitStatusInside
	}
}

func normalizeZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}
