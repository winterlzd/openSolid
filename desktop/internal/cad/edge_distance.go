package cad

import (
	"fmt"
	"math"
)

// A signed wall intersection can be one of two different edges between
// the same pair of faces. The tessellator must have proved both the
// branch and its analytic support. A suffix on a persisted ID is not proof.
func measuredWallJoint(e *EdgeGroup) bool {
	if !e.profileBranch || (e.CurveKind != "line" && !(e.CurveKind == "ellipseArc" && e.profileEllipse != nil && !e.profileEllipse.closed)) {
		return false
	}
	if _, _, ok := cornerSupports(e); !ok {
		return false
	}
	tag := e.ID[len(e.ID)-3:]
	return tag == "@j+" || tag == "@j-"
}

func (p *RefPoint) followsWallTaper(edge *EdgeGroup) bool {
	if p.Kind != "edge" || p.StartVertexID == "" || p.EdgeID != edge.ID || !measuredWallJoint(edge) {
		return false
	}
	return p.EdgeKind == "line" && edge.CurveKind == "ellipseArc" || p.EdgeKind == "ellipseArc" && edge.CurveKind == "line"
}

// A point's absolute offset is measured on the analytic trim. Display
// chord sums depend on tessellation quality and are not a length constraint.
func (e EdgeGroup) referenceLength() (float64, bool) {
	var length float64
	switch e.CurveKind {
	case "line":
		length = e.Start.Dist(e.End)
	case "arc":
		if sweep, ok := rimSweep(e); ok {
			length = e.Radius * math.Abs(sweep)
		}
	case "ellipseArc":
		if r := e.profileEllipse; r != nil && !r.closed {
			length = r.length
		}
	}
	return length, isFinite(length) && length > surfaceJoinTol
}

// DisplayLength reports the same length as the datum editor on an open
// analytic trim. Unverified curves retain their existing display estimate.
func (e EdgeGroup) DisplayLength() float64 {
	if e.CurveKind == "arc" || e.CurveKind == "ellipseArc" {
		if length, ok := e.referenceLength(); ok {
			return length
		}
	}
	return e.Length
}

func edgeDistanceFraction(e EdgeGroup, distance float64) (float64, error) {
	length, ok := e.referenceLength()
	if !ok {
		return 0, fmt.Errorf("无法确认边线 %s 的解析长度", e.ID)
	}
	ratio := distance / length
	if !(distance > 0 && distance < length && ratio > 0 && ratio < 1 && 1-ratio < 1) {
		return 0, fmt.Errorf("沿边距离必须大于 0 且小于边长 %.9g mm，端点请用顶点参考", length)
	}
	return ratio, nil
}

// Keep the measured vertex authoritative after the curve reverses or a
// later feature consumes the edge. The side flag is only a choice at pick
// time. Changing it explicitly is the one operation that swaps the anchor.
func (p *RefPoint) retainEdgeOrigin(old *RefPoint) {
	p.AfterID, p.EdgeKind, p.Forward = old.AfterID, old.EdgeKind, old.Forward
	if old.FromEnd != p.FromEnd {
		if old.Forward != nil {
			opposite := old.Forward.Scale(-1)
			p.Forward = &opposite
		}
		return
	}
	p.StartVertexID = old.StartVertexID
	if p.Distance == 0 && old.Distance == 0 && p.Fraction == old.Fraction {
		p.VertexID = old.VertexID
	}
}

// The older reader rejected interior points on a double wall intersection.
// Mark even a straight span that can subsequently acquire a taper.
func (p *RefPoint) usesJointOrigin() bool {
	id := p.EdgeID
	if p.StartVertexID == "" || len(id) < 3 {
		return false
	}
	tag := id[len(id)-3:]
	return tag == "@j+" || tag == "@j-"
}

func (p *RefPoint) checkEdgeDistance(version int) error {
	if p.usesJointOrigin() && version < 55 {
		return fmt.Errorf("侧壁交线上的内部参考点需要文档版本 55 或更高")
	}
	if p.Distance == 0 && !p.FromEnd {
		return nil
	}
	if version < 55 || p.Kind != "edge" || p.VertexID != "" || p.StartVertexID == "" ||
		p.EdgeID == "" || p.Fraction != 0 || !isFinite(p.Distance) || p.Distance <= 0 || !hasFiniteEnds(p.EdgeKind) {
		return fmt.Errorf("定距参考点需要版本 55、唯一边线、命名端点和正距离")
	}
	return nil
}
