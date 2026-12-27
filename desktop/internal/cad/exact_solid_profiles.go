package cad

import (
	"fmt"
	"math"
	"slices"
)

// Keep up-to-next's interval proof per tool, even when one sketch creates
// multiple solids. The caller assigns the feature ownership and step IDs.
func (d *Document) exactSolidSweeps(f *Feature, b *BuildResult) ([]ExactStep, error) {
	sk := d.Sketch(f.SketchID)
	op := *f
	if len(f.ProfileSketchIDs) > 0 {
		if sk == nil || f.Kind != FeatExtrude || f.Thin {
			return nil, fmt.Errorf("多草图选择需要有效的普通拉伸截面")
		}
		var err error
		sk, err = d.selectedProfileSketch(f, sk)
		if err != nil {
			return nil, err
		}
		op.ContourIDs, op.ProfileSketchIDs = nil, nil
	}
	next := f.Kind == FeatExtrude && f.EndCondition == "upToNext"
	if next {
		face, ok := b.NextLimit(f.ID)
		if !ok || f.Through || f.Both || f.Midplane || f.Draft2 != 0 {
			return nil, fmt.Errorf("精确成形到下一面需要单向拉伸和可解析的下一平面")
		}
		op.EndCondition = "upToSurface"
		op.TargetFaces = []FaceRef{face}
	}
	return solidProfileSteps(&op, sk, next)
}

// TextLoop coordinates are the actual vertices of the built-in polygon
// font. A sampled baseline cannot define an exact placement.
func expandProfileText(s *Sketch) (*Sketch, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	var out *Sketch
	for i, e := range s.Entities {
		if e == nil || e.Construction || e.Kind != EntityText {
			if out != nil {
				out.Entities = append(out.Entities, e)
			}
			continue
		}
		if e.TextCurveID != "" {
			baseline := s.Entity(e.TextCurveID)
			if baseline == nil || baseline.Kind != EntityLine && baseline.Kind != EntityCenterline {
				return nil, fmt.Errorf("精确文字需要直线基线")
			}
		}
		if out == nil {
			out = &Sketch{ID: s.ID, Plane: s.Plane, Entities: append([]*Entity(nil), s.Entities[:i]...)}
		}
		loops := TextLoopsInSketch(s, e)
		if len(loops) == 0 {
			return nil, fmt.Errorf("文字没有可用轮廓")
		}
		for j, loop := range loops {
			if len(loop) < 3 || math.Abs(SignedArea(loop)) <= 1e-6 || len(loop) > exactMaxProfileSegs-len(out.Entities) {
				return nil, fmt.Errorf("文字轮廓退化或超出精确轮廓段数限制")
			}
			for k, p := range loop {
				out.Entities = append(out.Entities, &Entity{
					ID: fmt.Sprintf("%s/glyph/%d/%d", e.ID, j, k), Kind: EntityLine,
					Pts: []Vec2{p, loop[(k+1)%len(loop)]},
				})
			}
		}
	}
	if out != nil {
		return out, nil
	}
	return s, nil
}

// Transform the selected original supports to the base sketch plane. This
// allows the same exact intersection/containment tests across sketch frames.
func (d *Document) selectedProfileSketch(f *Feature, base *Sketch) (*Sketch, error) {
	if _, err := d.extrudeSelection(f, base); err != nil {
		return nil, err
	}
	result := &Sketch{ID: base.ID, Plane: base.Plane}
	seen := map[string]bool{}
	wanted := map[string]bool{}
	for _, id := range f.ContourIDs {
		wanted[id] = true
	}
	for _, id := range append([]string{base.ID}, f.ProfileSketchIDs...) {
		if seen[id] {
			continue
		}
		seen[id] = true
		s := d.Sketch(id)
		var local Feature
		for _, c := range s.ProfileCells() {
			if wanted[c.ID] {
				local.ContourIDs = append(local.ContourIDs, c.ID)
			}
		}
		if len(local.ContourIDs) == 0 {
			continue
		}
		sk, err := selectedExactSketch(&local, s)
		if err != nil {
			return nil, err
		}
		flip := s.Plane.Normal().Dot(base.Plane.Normal()) < 0
		angle := math.Atan2(s.Plane.XDir.Dot(base.Plane.YDir), s.Plane.XDir.Dot(base.Plane.XDir))
		for _, e := range sk.Entities {
			for i, p := range e.Pts {
				e.Pts[i] = base.Plane.ToLocal(s.Plane.ToWorld(p))
			}
			if flip {
				e.Rotation = -e.Rotation
				e.CW = !e.CW
				e.StartAngle, e.EndAngle = -e.StartAngle, -e.EndAngle
			}
			e.Rotation += angle
			if e.Kind == EntityCenterpointArcSlot {
				e.StartAngle += angle
				e.EndAngle += angle
			}
			e.ID = id + "/" + e.ID
			result.Entities = append(result.Entities, e)
		}
	}
	return result, nil
}

// Region identity follows the original outer wire. A change in hole size,
// wire traversal or sibling order must not swap the identities of two tools.
func (r profileRegion) toolID(owner string, ordinal int) [16]byte {
	ids := make([]string, 0, len(r[0]))
	for _, seg := range r[0] {
		if seg.sourceID == "" {
			return stepID(fmt.Sprintf("%s/region/%d", owner, ordinal))
		}
		ids = append(ids, seg.sourceID)
	}
	slices.Sort(ids)
	return stepID(fmt.Sprintf("%s/outer/%q", owner, slices.Compact(ids)))
}
