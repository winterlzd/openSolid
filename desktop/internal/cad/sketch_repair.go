package cad

import (
	"fmt"
	"math"
	"strconv"
)

// ConstraintRepair is applied to a sketch copy together with all the other
// selected changes. An ID denotes the existing relation or dimension.
type ConstraintRepair struct {
	ID     string `json:"id"`
	Action string `json:"action"` // remove, reference, driving
}

func (c *Constraint) IsDimension() bool {
	switch c.Kind {
	case Radius, Diameter, Distance, AngleRel, ArcLength:
		return true
	}
	return false
}

// A non-driving dimension has no parameter column. Preserve user formulas and
// distinct configuration values until they are explicitly reconciled.
func (d *Document) checkDimensionRemoval(sketchID string, c *Constraint) error {
	if d.Design == nil || !c.Driving || !c.IsDimension() {
		return nil
	}
	key := sketchID + "." + c.ID
	for _, row := range d.Design.Rows {
		if row == nil {
			continue
		}
		expr, ok := row.Parameters[key]
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(expr, 64)
		if err != nil || !equalDesignValue(v, c.Value) {
			return fmt.Errorf("%s 在配置「%s」中有方程或不同的值，请先在配置管理器中处理", key, row.Name)
		}
	}
	return nil
}

// TrialConstraintRepair is shared by the editor and MCP. A preview may
// intentionally still contain conflicts. Only a solved trial is committable.
func (d *Document) TrialConstraintRepair(sk *Sketch, changes []ConstraintRepair) (*Sketch, SolveResult, error) {
	var empty SolveResult
	if sk == nil {
		return nil, empty, fmt.Errorf("请先选择草图")
	}
	if len(changes) > len(sk.Constraints) {
		return nil, empty, fmt.Errorf("指定的约束数量超过草图中的约束总数")
	}
	actions := make(map[string]string, len(changes))
	for _, c := range changes {
		if c.ID == "" || actions[c.ID] != "" {
			return nil, empty, fmt.Errorf("请指定不重复的约束 ID")
		}
		switch c.Action {
		case "remove", "reference", "driving":
			actions[c.ID] = c.Action
		default:
			return nil, empty, fmt.Errorf("无效的约束调整方式 %q", c.Action)
		}
	}
	trial := sk.Clone()
	// Read the actual current measurement, even for an older saved label
	// whose cached value predates the most recent rebuild.
	updateDrivenDimensions(trial, newSolver(trial))
	kept := trial.Constraints[:0]
	for _, c := range trial.Constraints {
		action := actions[c.ID]
		if action != "" {
			if sk.CornerConstraint(c.ID) {
				return nil, empty, fmt.Errorf("拐角内置关系和尺寸不能单独调整，请修改尺寸或还原尖角")
			}
			if action != "driving" {
				if err := d.checkDimensionRemoval(sk.ID, c); err != nil {
					return nil, empty, err
				}
			}
			delete(actions, c.ID)
			if action == "remove" {
				continue
			}
			if !c.IsDimension() {
				return nil, empty, fmt.Errorf("%s 是几何关系，不能转换为尺寸", c.ID)
			}
			driving := action == "driving"
			if driving == c.Driving {
				return nil, empty, fmt.Errorf("%s 的尺寸类型未改变", c.ID)
			}
			if driving && (!isFinite(c.Value) || c.Value <= 0) {
				return nil, empty, fmt.Errorf("无法用非正测量值驱动 %s", c.ID)
			}
			c.Driving = driving
		}
		kept = append(kept, c)
	}
	if len(actions) > 0 {
		return nil, empty, fmt.Errorf("找不到指定的草图约束")
	}
	trial.Constraints = kept
	res := Solve(trial, SolveOptions{})
	if res.Solved && len(changes) > 0 {
		if err := trial.checkDistancePairs(res.DOF); err != nil {
			return nil, empty, err
		}
		if err := sk.CheckCornerProfile(trial); err != nil {
			return nil, empty, err
		}
	}
	return trial, res, nil
}

// A distance between lines is the common perpendicular, not a point on a
// skew line. Removing a relation in the same plan must not free their angle.
// Probe all pairs together on a copy so implicit parallelism (two horizontals,
// two fixed lines, etc.) stays valid without adding any persistent relations.
func (s *Sketch) checkDistancePairs(dof int) error {
	var probe *Sketch
	for _, c := range s.Constraints {
		if !c.Driving || !c.LinePairDistance() {
			continue
		}
		direction := func(id string) Vec2 {
			e := s.Entity(id)
			if e == nil || len(e.Pts) != 2 || (e.Kind != EntityLine && e.Kind != EntityCenterline) {
				return Vec2{}
			}
			return e.Pts[1].Sub(e.Pts[0]).Unit()
		}
		u, v := direction(c.Refs[0]), direction(c.Refs[1])
		if u.Len() < .5 || v.Len() < .5 || math.Abs(u.Cross(v)) > sketchHardTolerance {
			return fmt.Errorf("%s 的两条直线已不平行，请重新建立平行关系或改为参考", c.ID)
		}
		if dof > 0 {
			if probe == nil {
				probe = s.Clone()
			}
			probe.Constraints = append(probe.Constraints, &Constraint{ID: "@direction/" + c.ID, Kind: Parallel, Refs: c.Refs, Driving: true})
		}
	}
	if probe != nil {
		if check := Solve(probe, SolveOptions{}); !check.Solved || check.DOF < dof {
			return fmt.Errorf("两线间的驱动距离需要保持平行，请保留或添加平行关系，或同时将距离改为参考")
		}
	}
	return nil
}
