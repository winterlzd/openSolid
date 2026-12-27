package cad

import (
	"fmt"
	"math"
)

// For parallel radial vectors at both ends of two straight paths,
// |guide(t)-path(t)| is affine in the common arc-length fraction. Carry
// that law directly into the analytic sweep, including its twist and holes.
func (d *Document) exactGuidedSweep(f *Feature) (ExactStep, error) {
	if len(f.GuideSketchIDs) != 1 || f.PathCurveID != "" || f.BendRadius != 0 || f.Thin {
		return ExactStep{}, fmt.Errorf("精确引导扫描需要单条直线引导线与直线路径，暂不支持薄壁或弯曲半径")
	}
	id := f.GuideSketchIDs[0]
	if id == "" || id == f.SketchID || id == f.PathSketchID {
		return ExactStep{}, fmt.Errorf("引导线须独立于截面与路径")
	}
	path, err := d.sweepLineChain(f.PathSketchID, 1)
	if err != nil || len(path) != 2 {
		return ExactStep{}, fmt.Errorf("精确引导扫描需要单直线路径")
	}
	guide, err := d.sweepLineChain(id, 1)
	if err != nil || len(guide) != 2 {
		return ExactStep{}, fmt.Errorf("精确引导扫描需要单直线引导草图")
	}
	a, b := guide[0].Sub(path[0]), guide[1].Sub(path[1])
	if a.Len() <= 1e-5 || b.Len() <= 1e-5 || a.Unit().Dist(b.Unit()) > 1e-10 {
		return ExactStep{}, fmt.Errorf("引导线两端与路径的偏移需要非零且同向")
	}
	ratio := b.Len() / a.Len()
	end := f.EndScale
	if end == 0 {
		end = 1
	}
	if !isFinite(end) || end < .01 || end > 100 || (end != 1 && math.Abs(ratio-1) > 1e-12) {
		return ExactStep{}, fmt.Errorf("引导线变径与额外末端缩放不能同时变化")
	}
	plain := *f
	plain.GuideSketchIDs = nil
	plain.EndScale = end * ratio
	return d.exactProfileSweep(&plain)
}
