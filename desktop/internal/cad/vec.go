package cad

import "math"

// Vec2 is a point or vector in a sketch's plane, in millimetres.
type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Vec3 is a point or vector in model space, in millimetres.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

func V2(x, y float64) Vec2    { return Vec2{x, y} }
func V3(x, y, z float64) Vec3 { return Vec3{x, y, z} }

func (a Vec2) Add(b Vec2) Vec2      { return Vec2{a.X + b.X, a.Y + b.Y} }
func (a Vec2) Sub(b Vec2) Vec2      { return Vec2{a.X - b.X, a.Y - b.Y} }
func (a Vec2) Scale(s float64) Vec2 { return Vec2{a.X * s, a.Y * s} }
func (a Vec2) Dot(b Vec2) float64   { return a.X*b.X + a.Y*b.Y }
func (a Vec2) Cross(b Vec2) float64 { return a.X*b.Y - a.Y*b.X }
func (a Vec2) Len() float64         { return math.Hypot(a.X, a.Y) }
func (a Vec2) Dist(b Vec2) float64  { return a.Sub(b).Len() }

// Unit returns the vector scaled to length 1, or zero for a zero vector.
func (a Vec2) Unit() Vec2 {
	l := a.Len()
	if l < 1e-12 {
		return Vec2{}
	}
	return Vec2{a.X / l, a.Y / l}
}

// Perp returns the vector rotated 90° counter-clockwise.
func (a Vec2) Perp() Vec2 { return Vec2{-a.Y, a.X} }

// Rotate returns the vector rotated by rad around the origin.
func (a Vec2) Rotate(rad float64) Vec2 {
	c, s := math.Cos(rad), math.Sin(rad)
	return Vec2{a.X*c - a.Y*s, a.X*s + a.Y*c}
}

// Angle returns the direction of the vector in radians, 0 along +X.
func (a Vec2) Angle() float64 { return math.Atan2(a.Y, a.X) }

func (a Vec3) Add(b Vec3) Vec3      { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a Vec3) Sub(b Vec3) Vec3      { return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a Vec3) Scale(s float64) Vec3 { return Vec3{a.X * s, a.Y * s, a.Z * s} }
func (a Vec3) Dot(b Vec3) float64   { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func (a Vec3) Len() float64         { return math.Sqrt(a.Dot(a)) }
func (a Vec3) Dist(b Vec3) float64  { return a.Sub(b).Len() }

func (a Vec3) Cross(b Vec3) Vec3 {
	return Vec3{a.Y*b.Z - a.Z*b.Y, a.Z*b.X - a.X*b.Z, a.X*b.Y - a.Y*b.X}
}

func (a Vec3) Unit() Vec3 {
	l := a.Len()
	if l < 1e-12 {
		return Vec3{}
	}
	return Vec3{a.X / l, a.Y / l, a.Z / l}
}

// Plane is a sketch support: an origin and two orthonormal in-plane axes.
// Its normal is XDir × YDir.
type Plane struct {
	Origin Vec3 `json:"origin"`
	XDir   Vec3 `json:"xdir"`
	YDir   Vec3 `json:"ydir"`
}

func (p Plane) Normal() Vec3 { return p.XDir.Cross(p.YDir).Unit() }

// ToWorld maps a sketch point onto the plane in model space.
func (p Plane) ToWorld(v Vec2) Vec3 {
	return p.Origin.Add(p.XDir.Scale(v.X)).Add(p.YDir.Scale(v.Y))
}

// ToLocal maps a model point into the plane's sketch coordinates, dropping
// the distance along the normal.
func (p Plane) ToLocal(w Vec3) Vec2 {
	d := w.Sub(p.Origin)
	return Vec2{d.Dot(p.XDir), d.Dot(p.YDir)}
}

// PlaneXY, PlaneYZ and PlaneXZ are the three standard planes, named as
// SolidWorks names them (Front, Top and Right), using Y-up right-handed axes:
//   - Front (PlaneXY): XDir=+X, YDir=+Y, Normal=+Z
//   - Top   (PlaneXZ): XDir=+X, YDir=-Z, Normal=+Y
//   - Right (PlaneYZ): XDir=-Z, YDir=+Y, Normal=+X
func PlaneXY() Plane { return Plane{V3(0, 0, 0), V3(1, 0, 0), V3(0, 1, 0)} }
func PlaneYZ() Plane { return Plane{V3(0, 0, 0), V3(0, 0, -1), V3(0, 1, 0)} }
func PlaneXZ() Plane { return Plane{V3(0, 0, 0), V3(1, 0, 0), V3(0, 0, -1)} }

// ProjectWorldOriginOntoPlane returns the orthogonal projection of the 3D part
// global origin (0,0,0) onto the plane passing through point with normal.
func ProjectWorldOriginOntoPlane(point, normal Vec3) Vec3 {
	n := normal.Unit()
	if n.Len() < 0.5 {
		return Vec3{}
	}
	return n.Scale(point.Dot(n))
}

// WithProjectedWorldOrigin returns a copy of p whose Origin is the orthogonal
// projection of the 3D part global origin (0,0,0) onto p.
func (p Plane) WithProjectedWorldOrigin() Plane {
	n := p.Normal()
	if n.Len() < 0.5 {
		return p
	}
	p.Origin = ProjectWorldOriginOntoPlane(p.Origin, n)
	return p
}

// AxisAlignedPlane builds a support from a model point and a normal.
// For non-axis-aligned normals it delegates to PlaneFromNormal so arbitrary
// angled planar faces are always supported cleanly.
func AxisAlignedPlane(origin Vec3, normal Vec3) Plane {
	n := normal.Unit()
	switch {
	case math.Abs(n.X) > 0.9999:
		if n.X > 0 {
			return Plane{origin, V3(0, 0, -1), V3(0, 1, 0)}
		}
		return Plane{origin, V3(0, 0, 1), V3(0, 1, 0)}
	case math.Abs(n.Y) > 0.9999:
		if n.Y > 0 {
			return Plane{origin, V3(1, 0, 0), V3(0, 0, -1)}
		}
		return Plane{origin, V3(1, 0, 0), V3(0, 0, 1)}
	case math.Abs(n.Z) > 0.9999:
		if n.Z > 0 {
			return Plane{origin, V3(1, 0, 0), V3(0, 1, 0)}
		}
		return Plane{origin, V3(-1, 0, 0), V3(0, 1, 0)}
	default:
		return PlaneFromNormal(origin, n)
	}
}

// PlaneFromNormal constructs an orthonormal right-handed Plane for any
// non-zero normal, choosing a deterministic reference X direction.
func PlaneFromNormal(origin, normal Vec3) Plane {
	n := normal.Unit()
	if n.Len() < 0.5 {
		return PlaneXY()
	}
	// Prefer a stable world axis perpendicular to n (world +X, else +Z, else +Y).
	ref := V3(1, 0, 0)
	if math.Abs(n.Dot(ref)) > 0.9 {
		ref = V3(0, 0, 1)
	}
	return PlaneFromNormalHint(origin, n, ref)
}

// PlaneFromNormalHint constructs an orthonormal right-handed Plane whose
// XDir is aligned as closely as possible to xHint.
func PlaneFromNormalHint(origin, normal, xHint Vec3) Plane {
	n := normal.Unit()
	if n.Len() < 0.5 {
		return PlaneXY()
	}
	x := xHint.Sub(n.Scale(xHint.Dot(n))).Unit()
	if x.Len() < 0.5 {
		ref := V3(1, 0, 0)
		if math.Abs(n.Dot(ref)) > 0.9 {
			ref = V3(0, 1, 0)
		}
		x = ref.Sub(n.Scale(ref.Dot(n))).Unit()
	}
	y := n.Cross(x).Unit()
	return Plane{Origin: origin, XDir: x, YDir: y}
}

// Orthonormalize returns a repaired copy of p with unit orthogonal XDir and YDir.
func (p Plane) Orthonormalize() Plane {
	// Undo, reload and dirty checks share a JSON snapshot. Even a signed zero
	// introduced by a cross product (notably on Left) changes those bytes.
	// Leave already orthonormal bases intact, including imported tilted ones.
	const eps = 1e-14
	if math.Abs(p.XDir.Dot(p.XDir)-1) <= eps && math.Abs(p.YDir.Dot(p.YDir)-1) <= eps && math.Abs(p.XDir.Dot(p.YDir)) <= eps {
		return p
	}
	n := p.Normal()
	if n.Len() < 0.5 {
		return PlaneXY()
	}
	return PlaneFromNormalHint(p.Origin, n, p.XDir)
}

// Mat4 is a column-major 4×4 matrix, as the renderer's convention writes it.
type Mat4 struct {
	M [16]float64
}

func Identity4() Mat4 {
	return Mat4{M: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}}
}

// Translate4 returns a translation matrix.
func Translate4(d Vec3) Mat4 {
	m := Identity4()
	m.M[12], m.M[13], m.M[14] = d.X, d.Y, d.Z
	return m
}

// Scale4 returns a scaling matrix about the origin.
func Scale4(s Vec3) Mat4 {
	return Mat4{M: [16]float64{s.X, 0, 0, 0, 0, s.Y, 0, 0, 0, 0, s.Z, 0, 0, 0, 0, 1}}
}

// RotateAxis4 returns a rotation matrix of rad radians around axis through the origin.
func RotateAxis4(axis Vec3, rad float64) Mat4 {
	a := axis.Unit()
	if a.Len() < 0.5 {
		return Identity4()
	}
	c, s := math.Cos(rad), math.Sin(rad)
	t := 1 - c
	x, y, z := a.X, a.Y, a.Z
	return Mat4{M: [16]float64{
		t*x*x + c, t*x*y + s*z, t*x*z - s*y, 0,
		t*x*y - s*z, t*y*y + c, t*y*z + s*x, 0,
		t*x*z + s*y, t*y*z - s*x, t*z*z + c, 0,
		0, 0, 0, 1,
	}}
}

// Mul returns the matrix product m * o.
func (m Mat4) Mul(o Mat4) Mat4 {
	var out Mat4
	for col := 0; col < 4; col++ {
		for row := 0; row < 4; row++ {
			var sum float64
			for k := 0; k < 4; k++ {
				sum += m.M[k*4+row] * o.M[col*4+k]
			}
			out.M[col*4+row] = sum
		}
	}
	return out
}

// Transform returns the point transformed by m (w = 1, no projection).
func (m Mat4) Transform(p Vec3) Vec3 {
	return Vec3{
		m.M[0]*p.X + m.M[4]*p.Y + m.M[8]*p.Z + m.M[12],
		m.M[1]*p.X + m.M[5]*p.Y + m.M[9]*p.Z + m.M[13],
		m.M[2]*p.X + m.M[6]*p.Y + m.M[10]*p.Z + m.M[14],
	}
}

// TransformDir transforms a direction vector by the linear 3×3 part of m.
func (m Mat4) TransformDir(v Vec3) Vec3 {
	return Vec3{
		m.M[0]*v.X + m.M[4]*v.Y + m.M[8]*v.Z,
		m.M[1]*v.X + m.M[5]*v.Y + m.M[9]*v.Z,
		m.M[2]*v.X + m.M[6]*v.Y + m.M[10]*v.Z,
	}
}
