package cad

import (
	"fmt"
	"math"
	"slices"
)

// Resolve implicit material and cross-sketch picks once for every solid
// consumer, including downstream pattern anchors. The original feature
// continues to store the user's actual references, never the flattened copy.
func (d *Document) solidProfileInput(f *Feature) (Feature, *Sketch, error) {
	sk := d.Sketch(f.SketchID)
	op := *f
	if len(f.ProfileSketchIDs) > 0 {
		if sk == nil || f.Kind != FeatExtrude && f.Kind != FeatRevolve || f.Thin {
			return op, nil, fmt.Errorf("多草图选择需要有效的非薄壁拉伸或旋转截面")
		}
		var err error
		sk, err = d.selectedProfileSketch(f, sk)
		if err != nil {
			return op, nil, err
		}
		op.ContourIDs, op.ProfileSketchIDs = nil, nil
	} else if len(f.ContourIDs) == 0 && !f.Thin {
		if profile, _ := sk.automaticProfile(nil); profile != nil {
			if err := retainProfileAxis(f, sk, profile); err != nil {
				return op, nil, err
			}
			sk = profile
		}
	}

	return op, sk, nil
}

// Keep up-to-next's interval proof per tool, even when one sketch creates
// multiple solids. The caller assigns the feature ownership and step IDs.
func (d *Document) exactSolidSweeps(f *Feature, b *BuildResult) ([]ExactStep, error) {
	op, sk, err := d.solidProfileInput(f)
	if err != nil {
		return nil, err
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
	remaining := exactMaxProfileSegs
	for i, e := range s.Entities {
		if e == nil || e.Construction || e.Kind != EntityText {
			if out != nil {
				out.Entities = append(out.Entities, e)
			}
			continue
		}
		loops, err := sketchTextLoops(s, e, &remaining)
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = &Sketch{ID: s.ID, Plane: s.Plane, Entities: append([]*Entity(nil), s.Entities[:i]...)}
		}
		if len(loops) == 0 {
			return nil, fmt.Errorf("文字没有可用轮廓")
		}
		for j, loop := range loops {
			if len(loop) < 3 || math.Abs(SignedArea(loop)) <= 1e-6 {
				return nil, fmt.Errorf("文字轮廓退化")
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

func (d *Document) selectedProfileSketch(f *Feature, base *Sketch) (*Sketch, error) {
	selection, err := d.profileInputs(f, base, false)
	if err != nil {
		return nil, err
	}
	if selection.unsupported != nil {
		return nil, selection.unsupported
	}
	return selection.sketch, nil
}

// Transform cloned supports, including the arc sense, before testing
// intersections or containment across coplanar sketch frames.
func (s *Sketch) inProfilePlane(base Plane) {
	flip := s.Plane.Normal().Dot(base.Normal()) < 0
	angle := math.Atan2(s.Plane.XDir.Dot(base.YDir), s.Plane.XDir.Dot(base.XDir))
	for _, e := range s.Entities {
		for i, p := range e.Pts {
			e.Pts[i] = base.ToLocal(s.Plane.ToWorld(p))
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
		e.ID = s.ID + "/" + e.ID
	}
	s.Plane = base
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
