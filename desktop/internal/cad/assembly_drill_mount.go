package cad

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// DrillMount binds the fixed axis of a concentric mate to an assembly
// machining operation. RefA.TopoID identifies the individual cylindrical
// wall and ComponentID identifies the physical plate that must contain it.
type DrillMount struct {
	FeatureID   string `json:"featureId"`
	ComponentID string `json:"componentId"`
}

func (a *AssemblyDoc) hasDrillMounts() bool {
	for _, m := range a.Mates {
		if m != nil && m.DrillMount != nil {
			return true
		}
	}
	return false
}

// Assembly drilling runs after mate solving. Use the cutter's analytic axis
// before solving, then verify that drilling did create the required through
// hole in the solved position. Never use a cached previous shape as a datum.
func (a *AssemblyDoc) drillAxis(mount *DrillMount, wall TopoID, radius float64) (MateRef, error) {
	var ref MateRef
	f := a.AssemblyFeatureByID(mount.FeatureID)
	if f == nil || f.Suppressed || mount.ComponentID == "" {
		return ref, fmt.Errorf("装配孔 %s 不可用", mount.FeatureID)
	}
	key, ok := strings.CutPrefix(string(wall), f.ID+":hole:p")
	k, err := strconv.Atoi(strings.TrimSuffix(key, ":wall"))
	if !ok || err != nil || k < 1 || string(wall) != fmt.Sprintf("%s:hole:p%d:wall", f.ID, k) {
		return ref, fmt.Errorf("无效装配孔面 %s", wall)
	}
	point := f.Center
	dia := 2 * f.Radius
	switch f.Kind {
	case AsmFeatHoleSeries:
		if f.HoleType != "" && f.HoleType != "hole" {
			return ref, fmt.Errorf("装配孔 %s 不是普通间隙孔", wall)
		}
		if k > max(1, len(f.HoleCenters)) {
			return ref, fmt.Errorf("装配孔位 %s 已丢失", wall)
		}
		if len(f.HoleCenters) > 0 {
			point = f.HoleCenters[k-1]
		}
		dia, _, _, _, _ = holeDimensions(&Feature{HoleType: "hole", HoleStandard: f.HoleStandard, HoleSize: f.HoleSize, HoleDiameter: f.HoleDiameter})
	case AsmFeatExtrudeCut:
		if k != 1 || (f.ProfileKind != "" && !strings.EqualFold(f.ProfileKind, "circle")) {
			return ref, fmt.Errorf("装配切除 %s 已不是圆孔", wall)
		}
	default:
		return ref, fmt.Errorf("无效装配孔来源 %s", f.ID)
	}
	if radius <= 0 || !isFinite(dia) || math.Abs(dia-2*radius) > 1e-4 {
		return ref, fmt.Errorf("孔 %s 直径已变化，请重新选型", wall)
	}
	pl := f.Plane
	if pl.XDir == (Vec3{}) && pl.YDir == (Vec3{}) {
		pl.XDir, pl.YDir = PlaneXY().XDir, PlaneXY().YDir
	}
	pl = pl.Orthonormalize()
	if !isFiniteVec3(pl.ToWorld(point)) || !isFiniteVec3(pl.Normal()) || pl.Normal().Len() < .99 {
		return ref, fmt.Errorf("装配孔 %s 的基准无效", wall)
	}
	return MateRef{SourceClass: "assembly:drill", TopoID: wall, RefKind: "axis", LocalAxis: pl.Normal(), LocalPoint: pl.ToWorld(point), Radius: radius}, nil
}

func (a *AssemblyDoc) refreshDrillMount(m *Mate) error {
	if m.Suppressed || m.DrillMount == nil {
		return nil
	}
	ref, err := a.drillAxis(m.DrillMount, m.RefA.TopoID, m.RefA.Radius)
	if m.Kind != MateConcentric || m.RefA.ComponentID != "" || m.RefB.ComponentID == "" {
		err = fmt.Errorf("孔系列扣件需要装配孔与零件轴同心配合")
	}
	if err != nil {
		m.BrokenRefs = []string{"A"}
		m.Error = err.Error()
		return err
	}
	m.RefA = ref
	return nil
}

func (a *AssemblyDoc) verifyDrillMounts(b *AssemblyBuildResult) {
	cache := map[string][]fastenerHole{}
	for _, m := range a.Mates {
		if m.Suppressed || m.DrillMount == nil || m.Error != "" {
			continue
		}
		id := m.DrillMount.ComponentID
		if _, ok := cache[id]; !ok {
			if rc := b.ByID[id]; rc != nil && rc.Comp != nil {
				cache[id] = fastenerHoles(rc)
			}
		}
		hits := 0
		for _, h := range cache[id] {
			if h.BoreID != m.RefA.TopoID || math.Abs(h.Diameter-2*m.RefA.Radius) > 1e-4 {
				continue
			}
			off := h.ends[0].point.Sub(m.RefA.LocalPoint)
			if off.Cross(m.RefA.LocalAxis).Len() < 1e-4 && math.Abs(h.ends[0].normal.Dot(m.RefA.LocalAxis)) > 1-1e-7 {
				hits++
			}
		}
		if hits == 1 {
			continue
		}
		m.BrokenRefs = []string{"A"}
		m.Error = fmt.Sprintf("装配孔 %s 在 %s 上未形成唯一的完整通孔", m.RefA.TopoID, id)
		b.Warnings = append(b.Warnings, m.Name+"："+m.Error)
		b.Solve.MateStates[m.ID] = MateSolveInfo{MateID: m.ID, Status: "dangling", Error: m.Error}
		b.Solve.Converged = false
		b.Solve.setDefinition(true, false, false)
		if info, ok := b.Solve.CompDOF[m.RefB.ComponentID]; ok {
			info.Status, info.Prefix = "unsatisfied", "(!)"
			b.Solve.CompDOF[m.RefB.ComponentID] = info
		}
	}
}
