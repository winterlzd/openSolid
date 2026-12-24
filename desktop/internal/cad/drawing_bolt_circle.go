package cad

import (
	"fmt"
	"math"
)

// BoltCirclePick describes a diameter witnessed by a seed hole and its
// diametrically opposite occurrence. Ordinary two-point dimensions keep their
// original two references even when a pattern's instance count changes.
type BoltCirclePick struct {
	ComponentID   string  `json:"componentId"`
	FeatureID     string  `json:"featureId"`
	Count         int     `json:"count"`
	ModelDiameter float64 `json:"modelDiameter"`
	key           string
}

func (p *ProjectedViewResult) BoltCirclePicks() []BoltCirclePick { return p.boltCircles }

func (p *ProjectedViewResult) DimensionBoltCircle(d *DrawingDimension) string {
	if p == nil || d == nil || d.Link == nil || d.Status != "linked" {
		return ""
	}
	return p.anchors[d.Link.Ref1].boltCircle
}

func (p *ProjectedViewResult) indexBoltCircles(body projectedBody, project func(Vec3) (Vec2, float64), normal Vec3) {
	if body.partDoc == nil {
		return
	}
	var centers map[TopoID]dimensionAnchor
	for _, f := range body.partDoc.Features {
		if f == nil || f.Kind != FeatCircular || f.Suppressed || f.Count%2 != 0 {
			continue
		}
		sk, _, diameter := body.partDoc.PatternBoltCircle(f)
		if sk == nil || sk.Entities[0].ID == "" {
			continue
		}
		// Require real, face-on circular rims in this component. A feature
		// definition alone cannot prove that a later cut left both holes.
		if centers == nil {
			centers = make(map[TopoID]dimensionAnchor)
			for _, tess := range body.tess {
				if tess == nil {
					continue
				}
				for _, edge := range tess.EdgeGroups {
					if edge.CurveKind != "circle" || edge.Normal.Unit().Cross(normal).Len() > 1e-8 {
						continue
					}
					pos, z := project(edge.Center)
					for _, id := range edge.FaceIDs {
						old, seen := centers[id]
						if seen && (old.ambiguous || pos.Dist(old.pos) > 1e-6) {
							old.ambiguous = true
							centers[id] = old
						} else if !seen || z > old.depth {
							centers[id] = dimensionAnchor{component: body.compID, pos: pos, depth: z}
						}
					}
				}
			}
		}
		seed := TopoID(f.SourceFeature + ":hole:" + sk.Entities[0].ID + ":wall")
		opposite := TopoID(fmt.Sprintf("%s:instance_%d:%s", f.ID, f.Count/2, seed))
		a, okA := centers[seed]
		b, okB := centers[opposite]
		if !okA || !okB || a.ambiguous || b.ambiguous || math.Abs(a.pos.Dist(b.pos)/p.Scale-diameter) > 1e-5 {
			continue
		}
		key := fmt.Sprintf("%q/pcd/%q/%q/", body.compID, f.ID, seed)
		a.boltCircle, b.boltCircle = f.ID, f.ID
		p.addAnchor(key+"seed", a)
		p.addAnchor(key+"opposite", b)
		p.boltCircles = append(p.boltCircles, BoltCirclePick{body.compID, f.ID, f.Count, diameter, key})
	}
}

// BindBoltCircleDimension uses the named pattern instead of binding a fixed
// pair of holes. An odd, partial or suppressed pattern loses the witness pair
// and fails closed during rebuild, just like a deleted edge.
func (p *ProjectedViewResult) BindBoltCircleDimension(v *DrawingView, d *DrawingDimension, component, feature string) error {
	if v == nil || p == nil || p.Error != "" || p.Scale <= 0 || d.Kind != "linear" {
		return fmt.Errorf("节圆尺寸需要有效正投影视图和 linear 尺寸")
	}
	if component == "" {
		component = "part"
	}
	for _, pick := range p.boltCircles {
		if pick.FeatureID != feature || pick.ComponentID != component {
			continue
		}
		first, second := pick.key+"seed", pick.key+"opposite"
		d.P1, d.P2 = p.anchors[first].pos, p.anchors[second].pos
		d.Prefix = "Ø"
		if d.TextPos == (Vec2{}) {
			d.TextPos = d.labelBase().Add(V2(0, 8))
		}
		d.Link = d.localLink(v, p, p.Scale)
		d.Link.Ref1, d.Link.Ref2 = first, second
		d.update(v, p)
		if d.Status == "linked" && math.Abs(d.Value-pick.ModelDiameter) <= 1e-5 {
			return nil
		}
		break
	}
	return fmt.Errorf("未找到有效的对置孔，请读取 drawing inspect 的 boltCirclePicks，核对组件、完整偶数孔阵列及正视方向")
}
