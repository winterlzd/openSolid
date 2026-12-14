package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func trimSketchGeometry(sk *cad.Sketch, newID func(string) string, trail []cad.Vec2, entity string, point cad.Vec2) (int, error) {
	trial := sk.Clone()
	count := 0
	if entity != "" {
		if cad.TrimEntityAt(trial, entity, point, newID) {
			count = 1
		}
	} else {
		count = cad.PowerTrim(trial, trail, newID)
	}
	if count == 0 {
		return 0, fmt.Errorf("未命中可剪裁的线段或弧段")
	}

	changed := make([]*cad.Entity, 0, count)
	for _, e := range trial.Entities {
		if !trimGeometryMatches(e, sk.Entity(e.ID), 0) {
			changed = append(changed, e.Clone())
		}
	}
	res := cad.Solve(trial, cad.SolveOptions{})
	if !res.Solved {
		return 0, fmt.Errorf("剪裁与现有约束冲突")
	}
	for _, expected := range changed {
		tolerance := 1e-6
		for _, p := range expected.Pts {
			tolerance = max(tolerance, 1e-6*p.Dist(expected.Pts[0]))
		}
		if !trimGeometryMatches(expected, trial.Entity(expected.ID), tolerance) {
			return 0, fmt.Errorf("现有约束使剪裁后的实体无法保持所选切口")
		}
	}
	*sk = *trial
	return count, nil
}

func trimGeometryMatches(a, b *cad.Entity, tolerance float64) bool {
	if b == nil || a.Kind != b.Kind || a.CW != b.CW || len(a.Pts) != len(b.Pts) {
		return false
	}
	for i, p := range a.Pts {
		if p.Dist(b.Pts[i]) > tolerance {
			return false
		}
	}
	return true
}
