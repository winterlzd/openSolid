package cad

import (
	"maps"
	"slices"
)

// A part rebuild publishes a new BuildResult. Never key on a path or tab ID
// alone: either can refer to changed geometry. Assembly poses and modifiers
// have additional inputs, so they use the full evaluation path.
type projectionKey struct {
	build             *BuildResult
	right, up, normal Vec3
	scale             float64
	style             string
}

func projectionKeyFor(v *DrawingView, bodies []projectedBody, right, up, normal Vec3, scale float64, style string) projectionKey {
	if len(bodies) != 1 || v.Ext != nil {
		return projectionKey{}
	}
	return projectionKey{bodies[0].partBuild, right, up, normal, scale, style}
}

// Translation leaves visibility, depth and shading unchanged. Copy modified
// coordinates so outstanding snapshots and previews stay immutable.
func (prev *DrawingBuildResult) reuseProjection(id string, key projectionKey, pos Vec2, height float64) *ProjectedViewResult {
	if prev == nil || key.build == nil {
		return nil
	}
	old := prev.Views[id]
	if old == nil || old.key != key || old.Error != "" || old.Ext == nil || old.Ext.ctx == nil {
		return nil
	}
	p := *old
	p.Caption, p.CaptionPos, p.modelDims = "", nil, nil
	delta := pos.Sub(old.Ext.ctx.pos)
	if delta != (Vec2{}) {
		shift := func(lines []Line2D) []Line2D {
			out := slices.Clone(lines)
			for i, l := range out {
				out[i].A, out[i].B = l.A.Add(delta), l.B.Add(delta)
			}
			return out
		}
		p.BoundsMin, p.BoundsMax = p.BoundsMin.Add(delta), p.BoundsMax.Add(delta)
		p.VisibleLines, p.HiddenLines = shift(p.VisibleLines), shift(p.HiddenLines)
		p.SnapPoints = slices.Clone(p.SnapPoints)
		for i, pt := range p.SnapPoints {
			p.SnapPoints[i] = pt.Add(delta)
		}
		p.Circles = slices.Clone(p.Circles)
		for i, c := range p.Circles {
			p.Circles[i].Center = c.Center.Add(delta)
		}
		p.ShadedTris = slices.Clone(p.ShadedTris)
		for i, t := range p.ShadedTris {
			p.ShadedTris[i].A, p.ShadedTris[i].B, p.ShadedTris[i].C = t.A.Add(delta), t.B.Add(delta), t.C.Add(delta)
		}
		p.CompAnchors = maps.Clone(p.CompAnchors)
		for k, a := range p.CompAnchors {
			p.CompAnchors[k] = a.Add(delta)
		}
		p.anchors = maps.Clone(p.anchors)
		for k, a := range p.anchors {
			a.pos = a.pos.Add(delta)
			p.anchors[k] = a
		}
		p.controlEdges = maps.Clone(p.controlEdges)
		for k, e := range p.controlEdges {
			e.a = e.a.Add(delta)
			if e.kind == "line" {
				e.b = e.b.Add(delta)
			}
			p.controlEdges[k] = e
		}
		if p.controlDepth != nil {
			grid := *p.controlDepth
			grid.offset = grid.offset.Add(delta)
			p.controlDepth = &grid
		}
	}
	if len(p.ShadedPaths) > 0 && (delta != (Vec2{}) || prev.SheetHeight != height) {
		p.ShadedPaths = p.shadePaths(height)
	}
	return &p
}
