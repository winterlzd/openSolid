package cad

import (
	"fmt"
	"math"
)

const (
	datumDirMinLen     = 1e-12
	datumAngleSinMin   = 1e-6
	datumDetMin        = 1e-6
	datumSkewAbsTol    = 1e-6
	datumSkewRelFactor = 64 * 0x1p-52 // roundoff bound for translated models
)

func datumVec3MaxAbs(v Vec3) float64 {
	return math.Max(math.Abs(v.X), math.Max(math.Abs(v.Y), math.Abs(v.Z)))
}

// datumSafeUnit scales by the largest component before normalizing to avoid overflow
// or underflow on extreme magnitudes while rejecting near-zero vectors.
func datumSafeUnit(v Vec3) (Vec3, bool) {
	if !isFiniteVec3(v) {
		return Vec3{}, false
	}
	scale := datumVec3MaxAbs(v)
	if scale < datumDirMinLen {
		return Vec3{}, false
	}
	sx, sy, sz := v.X/scale, v.Y/scale, v.Z/scale
	l := math.Sqrt(sx*sx + sy*sy + sz*sz)
	if !isFinite(l) || l == 0 {
		return Vec3{}, false
	}
	u := Vec3{X: sx / l, Y: sy / l, Z: sz / l}
	if !isFiniteVec3(u) {
		return Vec3{}, false
	}
	return u, true
}

func datumPlaneNormal(pl Plane, label string) (Vec3, error) {
	if !isFiniteVec3(pl.Origin) || !isFiniteVec3(pl.XDir) || !isFiniteVec3(pl.YDir) {
		return Vec3{}, fmt.Errorf("%s包含非有限数", label)
	}
	ux, ok := datumSafeUnit(pl.XDir)
	if !ok {
		return Vec3{}, fmt.Errorf("%s的 X 方向无效或为零向量", label)
	}
	uy, ok := datumSafeUnit(pl.YDir)
	if !ok {
		return Vec3{}, fmt.Errorf("%s的 Y 方向无效或为零向量", label)
	}
	nRaw := ux.Cross(uy)
	if !isFiniteVec3(nRaw) || nRaw.Len() < datumAngleSinMin {
		return Vec3{}, fmt.Errorf("%s已退化，无法确定有效法向", label)
	}
	n, ok := datumSafeUnit(nRaw)
	if !ok {
		return Vec3{}, fmt.Errorf("%s法向无效", label)
	}
	return n, nil
}

// ThreePlanePoint computes the unique intersection point of three planes.
// It shifts the coordinate origin to the planes' centroid and applies one step
// of iterative refinement to preserve accuracy at large coordinates.
func ThreePlanePoint(a, b, c Plane) (Vec3, error) {
	na, err := datumPlaneNormal(a, "第一基准面")
	if err != nil {
		return Vec3{}, err
	}
	nb, err := datumPlaneNormal(b, "第二基准面")
	if err != nil {
		return Vec3{}, err
	}
	nc, err := datumPlaneNormal(c, "第三基准面")
	if err != nil {
		return Vec3{}, err
	}

	c0 := nb.Cross(nc)
	c1 := nc.Cross(na)
	c2 := na.Cross(nb)
	det := na.Dot(c0)
	if !isFinite(det) || math.Abs(det) < datumDetMin {
		return Vec3{}, fmt.Errorf("三基准面平行、共线或接近病态，无法确定唯一交点")
	}

	solve := func(ra, rb, rc float64) Vec3 {
		return c0.Scale(ra).Add(c1.Scale(rb)).Add(c2.Scale(rc)).Scale(1.0 / det)
	}

	// Shift to the average origin so large common translations cancel before solving.
	p0 := a.Origin.Scale(1.0 / 3.0).Add(b.Origin.Scale(1.0 / 3.0)).Add(c.Origin.Scale(1.0 / 3.0))
	if !isFiniteVec3(p0) {
		return Vec3{}, fmt.Errorf("基准面原点坐标超出有限数值范围")
	}
	ra := na.Dot(a.Origin.Sub(p0))
	rb := nb.Dot(b.Origin.Sub(p0))
	rc := nc.Dot(c.Origin.Sub(p0))
	dp := solve(ra, rb, rc)
	p := p0.Add(dp)
	if !isFiniteVec3(p) {
		return Vec3{}, fmt.Errorf("三基准面交点坐标超出有限数值范围")
	}

	// One step of iterative refinement removes residual cancellation error.
	ea := na.Dot(a.Origin.Sub(p))
	eb := nb.Dot(b.Origin.Sub(p))
	ec := nc.Dot(c.Origin.Sub(p))
	corr := solve(ea, eb, ec)
	if isFiniteVec3(corr) {
		refined := p.Add(corr)
		if isFiniteVec3(refined) {
			p = refined
		}
	}
	return p, nil
}

// AxisPlanePoint computes the unique intersection point of an axis (line) and a plane.
func AxisPlanePoint(origin, dir Vec3, pl Plane) (Vec3, error) {
	if !isFiniteVec3(origin) {
		return Vec3{}, fmt.Errorf("基准轴原点包含非有限数")
	}
	if !isFiniteVec3(dir) {
		return Vec3{}, fmt.Errorf("基准轴方向包含非有限数")
	}
	u, ok := datumSafeUnit(dir)
	if !ok {
		return Vec3{}, fmt.Errorf("基准轴方向为零向量或长度过小")
	}
	n, err := datumPlaneNormal(pl, "基准面")
	if err != nil {
		return Vec3{}, err
	}

	denom := n.Dot(u)
	if !isFinite(denom) || math.Abs(denom) < datumAngleSinMin {
		return Vec3{}, fmt.Errorf("基准轴与基准面平行或接近平行，无法确定唯一交点")
	}

	t := n.Dot(pl.Origin.Sub(origin)) / denom
	if !isFinite(t) {
		return Vec3{}, fmt.Errorf("基准轴与基准面交点参数超出有限数值范围")
	}
	p := origin.Add(u.Scale(t))
	if !isFiniteVec3(p) {
		return Vec3{}, fmt.Errorf("基准轴与基准面交点坐标超出有限数值范围")
	}

	// One step of iterative refinement along the axis direction.
	dt := n.Dot(pl.Origin.Sub(p)) / denom
	if isFinite(dt) {
		refined := p.Add(u.Scale(dt))
		if isFiniteVec3(refined) {
			p = refined
		}
	}
	return p, nil
}

// IntersectAxes computes the unique intersection point of two 3D axes (lines).
// Parallel, coincident, nearly parallel, or skew lines are rejected.
func IntersectAxes(o1, d1, o2, d2 Vec3) (Vec3, error) {
	if !isFiniteVec3(o1) || !isFiniteVec3(o2) {
		return Vec3{}, fmt.Errorf("基准轴原点包含非有限数")
	}
	if !isFiniteVec3(d1) || !isFiniteVec3(d2) {
		return Vec3{}, fmt.Errorf("基准轴方向包含非有限数")
	}
	u1, ok := datumSafeUnit(d1)
	if !ok {
		return Vec3{}, fmt.Errorf("第一基准轴方向为零向量或长度过小")
	}
	u2, ok := datumSafeUnit(d2)
	if !ok {
		return Vec3{}, fmt.Errorf("第二基准轴方向为零向量或长度过小")
	}

	cross := u1.Cross(u2)
	sinAngle := cross.Len()
	if !isFinite(sinAngle) || sinAngle < datumAngleSinMin {
		return Vec3{}, fmt.Errorf("两基准轴平行、重合或接近平行，无法确定唯一交点")
	}
	// Using |u1 × u2|^2 avoids catastrophic cancellation from 1 - (u1·u2)^2 at small angles.
	denom := cross.Dot(cross)
	// Cross-product numerators keep the small component of the separation
	// even when the lines make a very acute angle.
	separation := o2.Sub(o1)
	s := separation.Cross(u2).Dot(cross) / denom
	t := separation.Cross(u1).Dot(cross) / denom
	if !isFinite(s) || !isFinite(t) {
		return Vec3{}, fmt.Errorf("两基准轴交点参数超出有限数值范围")
	}

	p1 := o1.Add(u1.Scale(s))
	p2 := o2.Add(u2.Scale(t))
	if !isFiniteVec3(p1) || !isFiniteVec3(p2) {
		return Vec3{}, fmt.Errorf("两基准轴交点坐标超出有限数值范围")
	}

	gap := p1.Dist(p2)
	scale := math.Max(1.0, math.Max(
		math.Max(datumVec3MaxAbs(o1), datumVec3MaxAbs(o2)),
		math.Max(datumVec3MaxAbs(p1), datumVec3MaxAbs(p2)),
	))
	skewTol := math.Max(datumSkewAbsTol, datumSkewRelFactor*scale)
	if !isFinite(gap) || gap > skewTol {
		return Vec3{}, fmt.Errorf("两基准轴异面歪斜，不相交（最小间距 %.6g mm）", gap)
	}

	mid := p1.Add(p2.Sub(p1).Scale(0.5))
	if !isFiniteVec3(mid) {
		return Vec3{}, fmt.Errorf("两基准轴交点坐标超出有限数值范围")
	}
	return mid, nil
}

// DatumFrame builds a right-handed orthonormal coordinate frame from an origin
// and two directions. X is preserved with priority; Y is orthogonalized against X
// while preserving its half-plane; Z is implicitly X × Y.
func DatumFrame(origin, x, y Vec3, flipX, flipY bool) (Plane, error) {
	if !isFiniteVec3(origin) {
		return Plane{}, fmt.Errorf("坐标系原点包含非有限数")
	}
	if !isFiniteVec3(x) {
		return Plane{}, fmt.Errorf("坐标系 X 轴方向包含非有限数")
	}
	if !isFiniteVec3(y) {
		return Plane{}, fmt.Errorf("坐标系 Y 轴方向包含非有限数")
	}
	ux, ok := datumSafeUnit(x)
	if !ok {
		return Plane{}, fmt.Errorf("坐标系 X 轴方向为零向量或长度过小")
	}
	uyRaw, ok := datumSafeUnit(y)
	if !ok {
		return Plane{}, fmt.Errorf("坐标系 Y 轴方向为零向量或长度过小")
	}
	if flipX {
		ux = ux.Scale(-1)
	}
	if flipY {
		uyRaw = uyRaw.Scale(-1)
	}

	zRaw := ux.Cross(uyRaw)
	if !isFiniteVec3(zRaw) || zRaw.Len() < datumAngleSinMin {
		return Plane{}, fmt.Errorf("坐标系 X 与 Y 轴方向共线或接近平行，无法构造正交坐标系")
	}
	uz, ok := datumSafeUnit(zRaw)
	if !ok {
		return Plane{}, fmt.Errorf("坐标系 Z 轴方向无效")
	}
	// uy = uz × ux is strictly orthogonal to ux and lies in the same half-plane as uyRaw.
	uy, ok := datumSafeUnit(uz.Cross(ux))
	if !ok {
		return Plane{}, fmt.Errorf("坐标系 Y 轴正交化失败")
	}
	return Plane{Origin: origin, XDir: ux, YDir: uy}, nil
}

func datumFrameBasis(frame Plane) (ux, uy, uz Vec3) {
	if f, err := DatumFrame(frame.Origin, frame.XDir, frame.YDir, false, false); err == nil {
		ux, uy = f.XDir, f.YDir
		uz = ux.Cross(uy)
		return ux, uy, uz
	}
	return frame.XDir, frame.YDir, frame.Normal()
}

// PointInFrame converts a world-space point into the local coordinates of frame.
func PointInFrame(frame Plane, p Vec3) Vec3 {
	ux, uy, uz := datumFrameBasis(frame)
	d := p.Sub(frame.Origin)
	return Vec3{
		X: d.Dot(ux),
		Y: d.Dot(uy),
		Z: d.Dot(uz),
	}
}

// PointFromFrame converts a local-space point of frame back into world coordinates.
func PointFromFrame(frame Plane, p Vec3) Vec3 {
	ux, uy, uz := datumFrameBasis(frame)
	offset := ux.Scale(p.X).Add(uy.Scale(p.Y)).Add(uz.Scale(p.Z))
	return frame.Origin.Add(offset)
}
