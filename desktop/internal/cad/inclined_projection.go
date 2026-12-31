package cad

import (
	"fmt"
	"math"
)

// Orthogonal projection maps a section c + u*cos(t) + v*sin(t) to
// another conic. The projected semiaxis vectors need no longer be
// perpendicular. Diagonalize [u v][u v]^T in the sketch frame and recover
// the small singular value from the determinant to avoid cancellation.
func projectProfileEllipse(pl Plane, edge EdgeGroup) (*Entity, error) {
	rim := edge.profileEllipse
	if rim == nil || rim.closed != (edge.CurveKind == "ellipse") {
		return nil, fmt.Errorf("边线 %s 缺少可验证的椭圆截线", edge.ID)
	}
	project := func(axis Vec3) Vec2 { return V2(axis.Dot(pl.XDir), axis.Dot(pl.YDir)) }
	c := pl.ToLocal(rim.center)
	u, v := project(rim.u), project(rim.v)
	scale := max(u.Len(), v.Len())
	if !(scale > 1e-7) || !isFinite(scale) {
		return nil, fmt.Errorf("椭圆 %s 的投影退化为点", edge.ID)
	}
	u, v = u.Scale(1/scale), v.Scale(1/scale)
	xx, yy, xy := u.X*u.X+v.X*v.X, u.Y*u.Y+v.Y*v.Y, u.X*u.Y+v.X*v.Y
	delta := math.Hypot(xx-yy, 2*xy)
	major := math.Sqrt((xx + yy + delta) / 2)
	det := u.Cross(v)
	rx, ry := major*scale, math.Abs(det)/major*scale
	angle := math.Atan2(2*xy, xx-yy) / 2
	sin, cos := math.Sincos(angle)
	axis := V2(cos, sin)
	if !isFinite(rx) || !isFinite(ry) || rx < 1e-6 {
		return nil, fmt.Errorf("椭圆 %s 的投影参数无效", edge.ID)
	}
	if ry < 1e-6 {
		if !rim.closed {
			return nil, fmt.Errorf("椭圆弧 %s 侧向投影退化，请调整草图平面", edge.ID)
		}
		r := axis.Scale(rx)
		return &Entity{Kind: EntityLine, Pts: []Vec2{c.Sub(r), c.Add(r)}}, nil
	}
	// A cylinder cut by an oblique plane becomes exactly circular again
	// in the section normal to its axis. Avoid a noisy principal direction.
	circle := delta <= 1e-13
	cw := det*rim.sweep < 0
	if rim.closed {
		if circle {
			return &Entity{Kind: EntityCircle, Pts: []Vec2{c}, Radius: rx}, nil
		}
		return &Entity{Kind: EntityEllipse, Pts: []Vec2{c}, Rx: rx, Ry: ry, Rotation: angle}, nil
	}
	start, end := pl.ToLocal(rim.pointFromStart(0)), pl.ToLocal(rim.pointFromStart(rim.sweep))
	if start.Dist(end) < 1e-6 {
		return nil, fmt.Errorf("椭圆弧 %s 的投影端点重合", edge.ID)
	}
	if circle {
		return &Entity{Kind: EntityArc, Pts: []Vec2{c, start, end}, CW: cw}, nil
	}
	// In the principal frame let the major-axis row be (x,y). The
	// minor-axis row is proportional to sign(det)*(-y,x). This gives
	// the phase without subtracting nearly equal large components
	// and amplifying their rounding error by the aspect ratio.
	x, y := axis.Dot(u), axis.Dot(v)
	s, q := math.Sincos(rim.start)
	a, span := math.Atan2(x*s-y*q, x*q+y*s), rim.sweep
	if det < 0 {
		a, span = -a, -span
	}
	e := &Entity{Kind: EntityEllipse, Pts: []Vec2{c}, Rx: rx, Ry: ry, Rotation: angle, StartAngle: a, EndAngle: a + span, CW: cw}
	// The sketch sampler requires both represented angles to differ
	// by more than 1e-6, otherwise it draws the full ellipse.
	if math.Abs(span) <= 1e-6 || math.Abs(e.EndAngle-e.StartAngle) <= 1e-6 || e.IsClosed() {
		return nil, fmt.Errorf("椭圆弧 %s 投影退化", edge.ID)
	}
	// On an almost straight cone joint the ellipse centre can be far
	// outside the model. Check the actual sketch representation against
	// local increments to reject a trim that lost precision.
	if rim.anchored {
		points := e.Polyline()
		for i, p := range points {
			q := pl.ToLocal(rim.pointFromStart(rim.sweep * float64(i) / float64(len(points)-1)))
			if !(p.Dist(q) <= surfaceJoinTol) {
				return nil, fmt.Errorf("椭圆弧 %s 投影精度不足，请调整草图平面", edge.ID)
			}
		}
	}
	return e, nil
}
