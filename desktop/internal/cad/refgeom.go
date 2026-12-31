package cad

import (
	"fmt"
	"math"
)

// BuildRefPlane evaluates and stores rp.Plane from its parametric definition.
func BuildRefPlane(d *Document, res *BuildResult, rp *RefPlane) error {
	if err := buildRefPlane(d, res, rp); err != nil {
		return err
	}
	pl := rp.Plane
	if !isFiniteVec3(pl.Origin) || !isFiniteVec3(pl.XDir) || !isFiniteVec3(pl.YDir) ||
		math.Abs(pl.XDir.Len()-1) > 1e-8 || math.Abs(pl.YDir.Len()-1) > 1e-8 || math.Abs(pl.XDir.Dot(pl.YDir)) > 1e-8 {
		return fmt.Errorf("基准面的位置或坐标方向无效")
	}
	return nil
}

func buildRefPlane(d *Document, res *BuildResult, rp *RefPlane) error {
	if rp == nil {
		return fmt.Errorf("参考基准面为空")
	}
	if len(rp.PointIDs) > 0 {
		return d.pointLinkedPlane(rp, res)
	}
	resolveBase := func() (Plane, error) {
		if rp.BaseFace != nil {
			if rp.BaseFace.TopoID != "" {
				if res == nil {
					return Plane{}, fmt.Errorf("缺少支撑实体")
				}
				id, err := res.liveFace(rp.BaseFace.TopoID)
				if err != nil {
					return Plane{}, err
				}
				sf, err := ResolvePlanarFace(res.ActiveFaceMeshes(), id)
				if err != nil {
					return Plane{}, err
				}
				return AxisAlignedPlane(ProjectWorldOriginOntoPlane(sf.Origin, sf.Normal), sf.Normal), nil
			}
			if rp.BaseFace.Normal.Len() > 0.5 {
				return AxisAlignedPlane(ProjectWorldOriginOntoPlane(rp.BaseFace.Point, rp.BaseFace.Normal), rp.BaseFace.Normal), nil
			}
		}
		if rp.BaseRef != "" {
			if bp := d.RefPlaneByID(rp.BaseRef); bp != nil && bp.ID != rp.ID {
				return bp.Plane, nil
			}
			if standard, ok := StandardPlane(rp.BaseRef); ok {
				return standard.Plane, nil
			}
		}
		return Plane{}, fmt.Errorf("找不到参考平面")
	}

	switch rp.Kind {
	case "", "offset":
		// Older fixed datums carry only a complete coordinate frame.
		// Never use a cached plane to hide a missing named support.
		p := rp.Plane
		if rp.BaseRef == "" && rp.BaseFace == nil && rp.Offset == 0 && rp.SecondID == "" && rp.AxisRef == nil &&
			isFiniteVec3(p.Origin) && math.Abs(p.XDir.Len()-1) < 1e-8 && math.Abs(p.YDir.Len()-1) < 1e-8 && math.Abs(p.XDir.Dot(p.YDir)) < 1e-8 {
			return nil
		}
		base, err := resolveBase()
		if err != nil {
			return err
		}
		off := rp.Offset
		if rp.Flip {
			off = -off
		}
		rp.Plane = Plane{
			Origin: base.Origin.Add(base.Normal().Scale(off)),
			XDir:   base.XDir,
			YDir:   base.YDir,
		}
		return nil

	case "angle":
		base, err := resolveBase()
		if err != nil {
			return err
		}
		var axOrigin, axDir Vec3
		if rp.AxisRef != nil && rp.AxisRef.Length() > 1e-6 {
			axOrigin = rp.AxisRef.A
			axDir = rp.AxisRef.Dir()
		} else if rp.SecondID != "" {
			for _, ax := range d.RefAxes {
				if ax.ID == rp.SecondID {
					axOrigin, axDir = ax.Origin, ax.Dir.Unit()
					break
				}
			}
		}
		if axDir.Len() < 0.5 {
			if rp.SecondID != "" || rp.AxisRef != nil {
				return fmt.Errorf("找不到有效的旋转轴")
			}
			// Default: rotate around base plane XDir through its origin.
			axOrigin, axDir = base.Origin, base.XDir
		}
		ang := rp.AngleDeg * math.Pi / 180.0
		if rp.Flip {
			ang = -ang
		}
		rot := RotateAxis4(axDir, ang)
		relOrigin := base.Origin.Sub(axOrigin)
		newOrigin := axOrigin.Add(rot.TransformDir(relOrigin))
		newX := rot.TransformDir(base.XDir).Unit()
		newY := rot.TransformDir(base.YDir).Unit()
		rp.Plane = Plane{Origin: newOrigin, XDir: newX, YDir: newY}.Orthonormalize()
		return nil

	case "midplane":
		p1, err := resolveBase()
		if err != nil {
			return err
		}
		var p2 Plane
		if bp := d.RefPlaneByID(rp.SecondID); bp != nil {
			p2 = bp.Plane
		} else if IsStandardPlaneID(rp.SecondID) {
			p2 = mirrorSupport(rp.SecondID)
		} else if len(rp.Points) >= 2 {
			p2 = PlaneFromNormal(rp.Points[0], rp.Points[1])
		} else {
			return fmt.Errorf("对称基准面需要第二个参考面")
		}
		n1, n2 := p1.Normal(), p2.Normal()
		if n1.Dot(n2) < 0 {
			n2 = n2.Scale(-1)
		}
		midN := n1.Add(n2).Unit()
		if midN.Len() < 0.5 {
			midN = n1
		}
		midO := p1.Origin.Add(p2.Origin).Scale(0.5)
		if rp.Bisect {
			// M generally misses the angle bisector if the supports'
			// coordinate origins are unrelated. Project M onto the plane
			// n1·(x-o1)+n2·(x-o2)=0. Preserve legacy placements on reopen.
			signed := midO.Sub(p1.Origin).Dot(n1) + midO.Sub(p2.Origin).Dot(n2)
			midO = midO.Sub(midN.Scale(signed / n1.Add(n2).Len()))
		}
		rp.Plane = PlaneFromNormalHint(midO, midN, p1.XDir)
		return nil

	case "threePoint":
		if len(rp.Points) < 3 {
			return fmt.Errorf("三点基准面需要三个点")
		}
		a, b, c := rp.Points[0], rp.Points[1], rp.Points[2]
		ab := b.Sub(a)
		ac := c.Sub(a)
		n := ab.Cross(ac).Unit()
		if n.Len() < 0.5 {
			return fmt.Errorf("三点共线，无法定义基准面")
		}
		if rp.Flip {
			n = n.Scale(-1)
		}
		rp.Plane = PlaneFromNormalHint(a, n, ab)
		return nil

	case "normal":
		if len(rp.Points) < 2 {
			return fmt.Errorf("点法向基准面需要原点与法向")
		}
		n := rp.Points[1].Unit()
		if n.Len() < 0.5 {
			return fmt.Errorf("法向向量无效")
		}
		if rp.Flip {
			n = n.Scale(-1)
		}
		rp.Plane = PlaneFromNormal(rp.Points[0], n)
		return nil
	}
	return fmt.Errorf("未知基准面类型: %s", rp.Kind)
}

// BuildRefAxis constructs a reference axis from two points, two planes' intersection,
// or an edge/cylinder reference.
func BuildRefAxis(kind string, p1, p2 Plane, a, b Vec3) (origin, dir Vec3, err error) {
	switch kind {
	case "twoPoint", "edge":
		d := b.Sub(a)
		if d.Len() < 1e-9 {
			return Vec3{}, Vec3{}, fmt.Errorf("两点重合，无法构造基准轴")
		}
		return a, d.Unit(), nil
	case "twoPlane":
		n1, n2 := p1.Normal(), p2.Normal()
		d := n1.Cross(n2)
		if !isFiniteVec3(d) || d.Len() < 1e-6 {
			return Vec3{}, Vec3{}, fmt.Errorf("两平面平行，无法求交线")
		}
		// Start on the first plane and travel perpendicular to the line.
		// A local displacement avoids subtracting nearly equal world
		// offsets and dividing by 1-dot² for almost parallel planes.
		d = d.Unit()
		travel := d.Cross(n1).Unit()
		step := n2.Dot(p2.Origin.Sub(p1.Origin)) / travel.Dot(n2)
		pt := p1.Origin.Add(travel.Scale(step))
		pt = pt.Sub(d.Scale(pt.Dot(d))) // closest point to the global origin
		if !isFiniteVec3(pt) {
			return Vec3{}, Vec3{}, fmt.Errorf("基准轴位置无效")
		}
		return pt, d, nil
	default:
		if b.Len() < 1e-9 {
			return Vec3{}, Vec3{}, fmt.Errorf("无效基准轴方向")
		}
		return a, b.Unit(), nil
	}
}
