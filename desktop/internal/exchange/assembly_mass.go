package exchange

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const (
	assemblyMomentsMagic = "OMG1"
	momentsHeaderBytes   = 8
	momentsRecordFloats  = 10
	momentsRecordBytes   = momentsRecordFloats * 8
)

// decodeMoments decodes the compact little-endian OMG1 wire payload emitted by
// OCCT for unit-density solid geometric moments.
func decodeMoments(data []byte, count int, expectedVolume float64) ([]cad.SolidMoments, error) {
	if count < 1 || count > maxAssemblyParts {
		return nil, fmt.Errorf("期望产品定义数量 %d 超出范围 1..%d", count, maxAssemblyParts)
	}
	if math.IsNaN(expectedVolume) || math.IsInf(expectedVolume, 0) || expectedVolume < 0 {
		return nil, fmt.Errorf("期望体积无效：%v", expectedVolume)
	}
	if len(data) < momentsHeaderBytes {
		return nil, fmt.Errorf("几何矩数据头被截断")
	}
	if string(data[:4]) != assemblyMomentsMagic {
		return nil, fmt.Errorf("几何矩协议头不匹配")
	}
	wireCount := binary.LittleEndian.Uint32(data[4:8])
	if wireCount < 1 || wireCount > maxAssemblyParts {
		return nil, fmt.Errorf("几何矩产品定义数量 %d 超出范围 1..%d", wireCount, maxAssemblyParts)
	}
	if int(wireCount) != count {
		return nil, fmt.Errorf("几何矩产品定义数量 %d 与期望 %d 不匹配", wireCount, count)
	}
	wantLen := momentsHeaderBytes + count*momentsRecordBytes
	if len(data) < wantLen {
		return nil, fmt.Errorf("几何矩数据被截断：长度 %d 小于期望 %d", len(data), wantLen)
	}
	if len(data) > wantLen {
		return nil, fmt.Errorf("几何矩数据存在尾随字节：长度 %d 大于期望 %d", len(data), wantLen)
	}

	out := make([]cad.SolidMoments, count)
	off := momentsHeaderBytes
	for i := range out {
		var vals [momentsRecordFloats]float64
		for j := range vals {
			v := math.Float64frombits(binary.LittleEndian.Uint64(data[off : off+8]))
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, fmt.Errorf("产品定义 %d 几何矩包含非有限值", i+1)
			}
			vals[j] = v
			off += 8
		}
		if vals[0] <= 0 {
			return nil, fmt.Errorf("产品定义 %d 体积 %g 必须大于 0", i+1, vals[0])
		}
		if vals[4] < 0 || vals[5] < 0 || vals[6] < 0 {
			return nil, fmt.Errorf("产品定义 %d 惯量对角分量不能为负", i+1)
		}
		out[i] = cad.SolidMoments{
			Volume: vals[0],
			Center: cad.Vec3{X: vals[1], Y: vals[2], Z: vals[3]},
			Inertia: cad.InertiaTensor{
				Ixx: vals[4],
				Iyy: vals[5],
				Izz: vals[6],
				Ixy: vals[7],
				Ixz: vals[8],
				Iyz: vals[9],
			},
		}
	}

	if count == 1 && expectedVolume > 0 {
		tol := math.Max(1e-5, expectedVolume*1e-6)
		if math.Abs(out[0].Volume-expectedVolume) > tol {
			return nil, fmt.Errorf("产品定义 1 体积 %.12g 与期望 %.12g 偏差超过允许误差 %.6g", out[0].Volume, expectedVolume, tol)
		}
	}
	return out, nil
}

// Verify the aggregate against the separately integrated world shape
// before returning an inspection or publishing an exchange file.
func readExactMass(data []byte, volume float64, plan *cad.ExactAssemblyPlan, density float64) (cad.ExactMass, error) {
	moments, err := readProductMoments(data, volume, plan)
	if err != nil {
		return cad.ExactMass{}, err
	}
	return cad.CombineExactMass(moments, plan, density)
}

func readProductMoments(data []byte, volume float64, plan *cad.ExactAssemblyPlan) ([]cad.SolidMoments, error) {
	count, expect := 1, volume
	if plan != nil {
		count, expect = len(plan.Parts), 0
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("请更新与应用配套的 OCCT 组件以读取实体质量")
	}
	moments, err := decodeMoments(data, count, expect)
	if err != nil {
		return nil, err
	}
	if plan != nil {
		var sum float64
		for _, inst := range plan.Instances {
			if inst.Part < 0 || inst.Part >= len(moments) {
				return nil, fmt.Errorf("装配实例引用无效的零件定义")
			}
			sum += moments[inst.Part].Volume
		}
		if !isFiniteFloat64(sum) || math.Abs(sum-volume) > math.Max(1e-5, volume*1e-6) {
			return nil, fmt.Errorf("装配体积 %.12g 与零件合计 %.12g 不一致", volume, sum)
		}
	}
	return moments, nil
}

// A heterogeneous part is integrated once as a whole and independently
// per matched solid. A missing body or a disagreement invalidates the mass.
func readBodyMass(data []byte, model cad.ExactMetrics, densities []float64) (cad.ExactMass, error) {
	// One material row can name multiple solids after a verified partition.
	if len(densities) > int(model.Solids) {
		return cad.ExactMass{}, fmt.Errorf("精确实体和材料数量不一致")
	}
	parts, err := decodeMoments(data, len(densities), 0)
	if err != nil {
		return cad.ExactMass{}, err
	}
	var sum float64
	for _, part := range parts {
		sum += part.Volume
	}
	if !isFiniteFloat64(sum) || math.Abs(sum-model.Volume) > math.Max(1e-5, model.Volume*1e-6) {
		return cad.ExactMass{}, fmt.Errorf("零件体积 %.12g 与分体合计 %.12g 不一致", model.Volume, sum)
	}
	return cad.CombineBodyMass(parts, densities)
}
