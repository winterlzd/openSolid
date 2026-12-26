package cad

import (
	"fmt"
	"math"
)

const (
	kgM3ToKgMM3       = 1e-9
	unitQuatNormSqTol = 1e-6
	inertiaPSDTol     = 1e-12
)

// SolidMoments holds OCCT-evaluated geometric moments of one product
// definition's closed solids in its local frame: Volume in mm³, Center in mm,
// and Inertia in mm⁵ about Center with off-diagonals equal to -∫xy dV.
type SolidMoments struct {
	Volume  float64
	Center  Vec3
	Inertia InertiaTensor
}

// ExactMass holds combined rigid-body mass properties in kg, kg/m³, mm, and kg·mm².
type ExactMass struct {
	Mass         float64       `json:"mass"`
	Density      float64       `json:"density"`
	CenterOfMass Vec3          `json:"centerOfMass"`
	InertiaCOM   InertiaTensor `json:"inertiaCom"`
	InertiaOrig  InertiaTensor `json:"inertiaOrigin"`
}

// CombineExactMass combines per-product geometric moments into rigid-body mass
// properties. When plan is nil, parts must contain exactly one product and
// density (kg/m³, 0 defaults to 7850) is applied. When plan is non-nil,
// per-product densities come strictly from plan.Styles[part].Density (defaulting
// to 7850 when unspecified) and the density argument is not applied.
func CombineExactMass(parts []SolidMoments, plan *ExactAssemblyPlan, density float64) (ExactMass, error) {
	if len(parts) == 0 {
		return ExactMass{}, fmt.Errorf("缺少产品定义")
	}
	instances := []ExactInstance{{Part: 0, Pose: IdentityPose()}}
	if plan == nil {
		if len(parts) != 1 {
			return ExactMass{}, fmt.Errorf("单零件质量计算需要一个产品定义")
		}
	} else {
		if len(parts) != len(plan.Parts) || len(plan.Instances) == 0 || len(plan.Styles) > 0 && len(plan.Styles) != len(parts) {
			return ExactMass{}, fmt.Errorf("装配零件、属性或实例数量不匹配")
		}
		instances = plan.Instances
	}

	densities := make([]float64, len(parts))
	for i := range parts {
		rho := density
		if plan != nil {
			rho = 0
			if len(plan.Styles) > 0 {
				rho = plan.Styles[i].Density
			}
		}
		densities[i] = rho
	}
	return combineMoments(parts, instances, densities)
}

// CombineBodyMass scales each OCCT solid in a common frame using its own
// material before applying the parallel-axis theorem to the whole part.
func CombineBodyMass(parts []SolidMoments, densities []float64) (ExactMass, error) {
	if len(parts) == 0 || len(parts) != len(densities) {
		return ExactMass{}, fmt.Errorf("实体与材料密度数量不匹配")
	}
	instances := make([]ExactInstance, len(parts))
	for i := range instances {
		instances[i] = ExactInstance{Part: i, Pose: IdentityPose()}
	}
	return combineMoments(parts, instances, densities)
}

func combineMoments(parts []SolidMoments, instances []ExactInstance, densities []float64) (ExactMass, error) {
	// Scale once per definition, before transforming repeated occurrences.
	type product struct {
		density, mass float64
		inertia       InertiaTensor
	}
	products := make([]product, len(parts))
	for i, p := range parts {
		if err := validateSolidMoments(p, i); err != nil {
			return ExactMass{}, err
		}
		rho := densities[i]
		if !isFinite(rho) || rho < 0 {
			return ExactMass{}, fmt.Errorf("产品 %d 密度无效", i+1)
		}
		rho = effectiveDensity(rho)
		factor := rho * kgM3ToKgMM3
		mass := p.Volume * factor
		inertia := scaleInertia(p.Inertia, factor)
		if !isFinite(mass) || mass <= 0 || !isFiniteInertia(inertia) {
			return ExactMass{}, fmt.Errorf("产品 %d 质量或惯量无效", i+1)
		}
		products[i] = product{rho, mass, inertia}
	}

	// Evaluate positions relative to the first placement. Keep this offset
	// until the final world COM so distant translations do not affect Icom.
	anchor := instances[0].Pose.Pos
	centers := make([]Vec3, len(instances))
	var result ExactMass
	var volume float64
	for i, inst := range instances {
		k := inst.Part
		if k < 0 || k >= len(parts) {
			return ExactMass{}, fmt.Errorf("实例 %d 零件索引越界", i+1)
		}
		q := inst.Pose.Rot
		if !isFiniteVec3(inst.Pose.Pos) || !isFiniteQuat(q) || math.Abs(q.X*q.X+q.Y*q.Y+q.Z*q.Z+q.W*q.W-1) > unitQuatNormSqTol {
			return ExactMass{}, fmt.Errorf("实例 %d 姿态无效", i+1)
		}
		centers[i] = inst.Pose.Pos.Sub(anchor).Add(inst.Pose.TransformDir(parts[k].Center))
		result.Mass += products[k].mass
		volume += parts[k].Volume
	}
	if !isFinite(volume) || !isFinite(result.Mass) {
		return ExactMass{}, fmt.Errorf("装配总体积或质量溢出")
	}
	var offset Vec3
	for i, inst := range instances {
		k := inst.Part
		offset = offset.Add(centers[i].Scale(products[k].mass / result.Mass))
		result.Density += parts[k].Volume / volume * products[k].density
	}
	result.CenterOfMass = anchor.Add(offset)
	if !isFiniteVec3(result.CenterOfMass) || !isFinite(result.Density) || result.Density <= 0 {
		return ExactMass{}, fmt.Errorf("质心或等效密度无效")
	}

	// Sum about the common COM, then shift once to the requested origin.
	for i, inst := range instances {
		p := products[inst.Part]
		rotated := rotateInertia(inst.Pose.ToMat4(), p.inertia)
		result.InertiaCOM = addInertia(result.InertiaCOM, shiftInertia(rotated, p.mass, centers[i].Sub(offset)))
	}
	result.InertiaOrig = shiftInertia(result.InertiaCOM, result.Mass, result.CenterOfMass)
	if !isFiniteInertia(result.InertiaCOM) || !isFiniteInertia(result.InertiaOrig) || !hasNonNegativeDiag(result.InertiaCOM) {
		return ExactMass{}, fmt.Errorf("质心或原点惯量无效")
	}
	return result, nil
}

func validateSolidMoments(m SolidMoments, idx int) error {
	if !isFinite(m.Volume) || m.Volume <= 0 {
		return fmt.Errorf("产品 %d 体积 %v 无效，必须为有限正数", idx, m.Volume)
	}
	if !isFiniteVec3(m.Center) {
		return fmt.Errorf("产品 %d 局部质心包含非有限值", idx)
	}
	if !isFiniteInertia(m.Inertia) {
		return fmt.Errorf("产品 %d 惯量张量包含非有限值", idx)
	}
	if err := validatePSDInertia(m.Inertia); err != nil {
		return fmt.Errorf("产品 %d %w", idx, err)
	}
	return nil
}

func validatePSDInertia(t InertiaTensor) error {
	if t.Ixx < 0 || t.Iyy < 0 || t.Izz < 0 {
		return fmt.Errorf("惯量张量对角分量不能为负")
	}
	scale := math.Max(t.Ixx, math.Max(t.Iyy, t.Izz))
	if scale == 0 {
		if t.Ixy != 0 || t.Ixz != 0 || t.Iyz != 0 {
			return fmt.Errorf("惯量张量非半正定")
		}
		return nil
	}
	ixx, iyy, izz := t.Ixx/scale, t.Iyy/scale, t.Izz/scale
	ixy, ixz, iyz := t.Ixy/scale, t.Ixz/scale, t.Iyz/scale
	if math.Abs(ixy) > 1+inertiaPSDTol || math.Abs(ixz) > 1+inertiaPSDTol || math.Abs(iyz) > 1+inertiaPSDTol {
		return fmt.Errorf("惯量张量非半正定")
	}
	mxy := ixx*iyy - ixy*ixy
	mxz := ixx*izz - ixz*ixz
	myz := iyy*izz - iyz*iyz
	det := ixx*myz - ixy*(ixy*izz-iyz*ixz) + ixz*(ixy*iyz-iyy*ixz)
	if !isFinite(det) || mxy < -inertiaPSDTol || mxz < -inertiaPSDTol || myz < -inertiaPSDTol || det < -inertiaPSDTol {
		return fmt.Errorf("惯量张量非半正定（存在负主惯量）")
	}
	return nil
}

// R I Rᵀ using the column-major rigid transform already used for meshes.
func rotateInertia(transform Mat4, t InertiaTensor) InertiaTensor {
	var r [3][3]float64
	for row := range r {
		for col := range r[row] {
			r[row][col] = transform.M[4*col+row]
		}
	}
	m := [3][3]float64{
		{t.Ixx, t.Ixy, t.Ixz},
		{t.Ixy, t.Iyy, t.Iyz},
		{t.Ixz, t.Iyz, t.Izz},
	}
	var tmp [3][3]float64
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			tmp[i][j] = r[i][0]*m[0][j] + r[i][1]*m[1][j] + r[i][2]*m[2][j]
		}
	}
	dotRow := func(i, j int) float64 {
		return tmp[i][0]*r[j][0] + tmp[i][1]*r[j][1] + tmp[i][2]*r[j][2]
	}
	return InertiaTensor{
		Ixx: dotRow(0, 0),
		Iyy: dotRow(1, 1),
		Izz: dotRow(2, 2),
		Ixy: dotRow(0, 1),
		Ixz: dotRow(0, 2),
		Iyz: dotRow(1, 2),
	}
}

func scaleInertia(t InertiaTensor, s float64) InertiaTensor {
	return InertiaTensor{
		Ixx: t.Ixx * s,
		Iyy: t.Iyy * s,
		Izz: t.Izz * s,
		Ixy: t.Ixy * s,
		Ixz: t.Ixz * s,
		Iyz: t.Iyz * s,
	}
}

func addInertia(a, b InertiaTensor) InertiaTensor {
	return InertiaTensor{
		Ixx: a.Ixx + b.Ixx,
		Iyy: a.Iyy + b.Iyy,
		Izz: a.Izz + b.Izz,
		Ixy: a.Ixy + b.Ixy,
		Ixz: a.Ixz + b.Ixz,
		Iyz: a.Iyz + b.Iyz,
	}
}

func shiftInertia(base InertiaTensor, mass float64, d Vec3) InertiaTensor {
	dx2, dy2, dz2 := d.X*d.X, d.Y*d.Y, d.Z*d.Z
	return InertiaTensor{
		Ixx: base.Ixx + mass*(dy2+dz2),
		Iyy: base.Iyy + mass*(dx2+dz2),
		Izz: base.Izz + mass*(dx2+dy2),
		Ixy: base.Ixy - mass*d.X*d.Y,
		Ixz: base.Ixz - mass*d.X*d.Z,
		Iyz: base.Iyz - mass*d.Y*d.Z,
	}
}

func isFiniteInertia(t InertiaTensor) bool {
	return isFinite(t.Ixx) && isFinite(t.Iyy) && isFinite(t.Izz) &&
		isFinite(t.Ixy) && isFinite(t.Ixz) && isFinite(t.Iyz)
}

func hasNonNegativeDiag(t InertiaTensor) bool {
	return t.Ixx >= 0 && t.Iyy >= 0 && t.Izz >= 0
}

// PrincipalAxes returns moments in descending order and the corresponding
// orthonormal principal directions of a symmetric inertia tensor.
func (m InertiaTensor) PrincipalAxes() ([3]float64, [3]Vec3) {
	return symEigen3x3([3][3]float64{
		{m.Ixx, m.Ixy, m.Ixz},
		{m.Ixy, m.Iyy, m.Iyz},
		{m.Ixz, m.Iyz, m.Izz},
	})
}
