package cad

import (
	"fmt"
	"math"
)

// DatumAxisOrientation preserves the first sense of an edge-backed datum
// when the displayed edge ends perpendicular or opposed to its input.
// Output distinguishes a deliberate reversal from an unchanged display.
type DatumAxisOrientation struct {
	EdgeID TopoID `json:"edgeId"`
	Input  Vec3   `json:"input"`
	Output Vec3   `json:"output"`
}

func (o *DatumAxisOrientation) validate(version int, edge TopoID) error {
	if o == nil {
		return nil
	}
	if version < 53 || edge == "" || o.EdgeID != edge {
		return fmt.Errorf("基准轴方向记录需要文档版本 53 和匹配的边线")
	}
	for _, v := range []Vec3{o.Input, o.Output} {
		if !isFiniteVec3(v) || math.Abs(v.Len()-1) > 1e-8 {
			return fmt.Errorf("基准轴方向记录需要有效的单位方向")
		}
	}
	if o.Input.Dot(o.Output) > datumAngleSinMin {
		return fmt.Errorf("基准轴方向记录与起止方向不符")
	}
	return nil
}

// Datums are resolved repeatedly while walking a part. Use the last
// direction within a pass, but never start the next pass at the end of
// that walk. Two consecutive 60-degree moves would otherwise reverse a
// partial circular pattern or angular reference plane on every rebuild.
func (b *BuildResult) datumEdgeAxis(owner string, id TopoID, kind string, previous Vec3, saved **DatumAxisOrientation) (Vec3, Vec3, string, error) {
	if saved != nil && *saved != nil && (*saved).EdgeID != id {
		*saved = nil
	}
	edge, _, err := b.resolveEdge(sourceTopology(b.Bodies), id)
	if err != nil {
		return Vec3{}, Vec3{}, "", err
	}
	if kind != "" && kind != edge.CurveKind {
		return Vec3{}, Vec3{}, "", fmt.Errorf("边线 %s 的几何类型已改变", id)
	}
	first, seen := b.axisStarts[owner]
	if !seen && saved != nil && *saved != nil {
		old := *saved
		alignment := previous.Unit().Dot(old.Output)
		if math.Abs(alignment) > 1-1e-8 {
			previous = old.Input
			if alignment < 0 {
				previous = previous.Scale(-1)
			}
		}
	}
	o, v, err := edgeAxis(edge, previous)
	if err != nil || owner == "" || saved == nil {
		return o, v, edge.CurveKind, err
	}
	if !seen {
		if b.axisStarts == nil {
			b.axisStarts = make(map[string]Vec3)
		}
		first = v
		b.axisStarts[owner] = first
	}
	*saved = nil
	if first.Dot(v) <= datumAngleSinMin {
		*saved = &DatumAxisOrientation{EdgeID: id, Input: first, Output: v}
	}
	return o, v, edge.CurveKind, nil
}
