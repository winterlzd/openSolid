package exchange

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"unicode"
	"unicode/utf8"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const (
	assemblyRequestMagic   uint32 = 0x3141534f // "OSA1" in little-endian
	maxAssemblyParts              = 4096
	maxAssemblyInstances          = 4096
	maxAssemblyStringBytes        = 4096
	maxUnitQuatNormSqError        = 1e-6
)

type limitedWriter struct {
	w         io.Writer
	remaining int64
}

func (lw *limitedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > lw.remaining {
		return 0, fmt.Errorf("装配精确请求超出大小限制")
	}
	n, err := lw.w.Write(p)
	lw.remaining -= int64(n)
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	return n, err
}

func writeAssemblyRequest(w io.Writer, plan *cad.ExactAssemblyPlan) error {
	if w == nil {
		return fmt.Errorf("缺少装配请求写入目标")
	}
	if plan == nil {
		return fmt.Errorf("缺少精确装配计划")
	}
	partCount := len(plan.Parts)
	instCount := len(plan.Instances)
	if partCount < 1 || partCount > maxAssemblyParts {
		return fmt.Errorf("装配零件定义数量 %d 超出范围 1..%d", partCount, maxAssemblyParts)
	}
	if instCount < partCount || instCount > maxAssemblyInstances {
		return fmt.Errorf("装配实例数量 %d 超出范围 %d..%d", instCount, partCount, maxAssemblyInstances)
	}

	totalSize := int64(12) // "OSA1" + partCount + instCount
	for i, part := range plan.Parts {
		sz, err := exactPlanWireSize(part)
		if err != nil {
			return fmt.Errorf("装配零件定义 %d 无效：%w", i, err)
		}
		totalSize += sz
		if totalSize > fileLimit {
			return fmt.Errorf("装配精确请求超出大小限制")
		}
	}

	usedParts := make([]bool, partCount)
	usedCount := 0
	seenIDs := make(map[string]struct{}, instCount)
	for i, inst := range plan.Instances {
		if inst.Part < 0 || inst.Part >= partCount {
			return fmt.Errorf("装配实例 %d 引用不存在的零件定义 %d", i, inst.Part)
		}
		if err := validateAssemblyString("ID", inst.ID); err != nil {
			return fmt.Errorf("装配实例 %d %w", i, err)
		}
		if _, dup := seenIDs[inst.ID]; dup {
			return fmt.Errorf("装配实例 ID %q 重复", inst.ID)
		}
		seenIDs[inst.ID] = struct{}{}
		if err := validateAssemblyString("Name", inst.Name); err != nil {
			return fmt.Errorf("装配实例 %d %w", i, err)
		}
		if err := validateRigidPose(inst.Pose); err != nil {
			return fmt.Errorf("装配实例 %q 位姿无效：%w", inst.ID, err)
		}
		if !usedParts[inst.Part] {
			usedParts[inst.Part] = true
			usedCount++
		}
		totalSize += 68 + int64(len(inst.ID)) + int64(len(inst.Name))
		if totalSize > fileLimit {
			return fmt.Errorf("装配精确请求超出大小限制")
		}
	}
	if usedCount != partCount {
		for i, used := range usedParts {
			if !used {
				return fmt.Errorf("装配零件定义 %d 未被任何实例引用", i)
			}
		}
	}

	metadata, err := assemblyLabels(plan)
	if err != nil {
		return err
	}
	if int64(len(metadata))+totalSize > fileLimit {
		return fmt.Errorf("装配精确请求超出大小限制")
	}
	lw := &limitedWriter{w: w, remaining: fileLimit}
	writeLE := func(v any) error { return binary.Write(lw, binary.LittleEndian, v) }
	if err := writeLE([3]uint32{assemblyRequestMagic, uint32(partCount), uint32(instCount)}); err != nil {
		return err
	}
	for _, part := range plan.Parts {
		if err := writeRequest(lw, part); err != nil {
			return err
		}
	}
	for _, inst := range plan.Instances {
		if err := writeLE([2]uint32{uint32(inst.Part), uint32(len(inst.ID))}); err != nil {
			return err
		}
		if _, err := lw.Write([]byte(inst.ID)); err != nil {
			return err
		}
		if err := writeLE(uint32(len(inst.Name))); err != nil {
			return err
		}
		if _, err := lw.Write([]byte(inst.Name)); err != nil {
			return err
		}
		pose := [7]float64{
			inst.Pose.Pos.X, inst.Pose.Pos.Y, inst.Pose.Pos.Z,
			inst.Pose.Rot.X, inst.Pose.Rot.Y, inst.Pose.Rot.Z, inst.Pose.Rot.W,
		}
		if err := writeLE(pose); err != nil {
			return err
		}
	}
	if len(metadata) > 0 {
		_, err = lw.Write(metadata)
	}
	return err
}

func exactPlanWireSize(p *cad.ExactPlan) (int64, error) {
	if p == nil {
		return 0, fmt.Errorf("缺少精确零件定义")
	}
	if len(p.Steps) == 0 && len(p.BRep) == 0 {
		return 0, fmt.Errorf("空零件定义")
	}
	if len(p.Steps) > 2048 || len(p.BRep) > 128<<20 {
		return 0, fmt.Errorf("超出精确建模容量")
	}
	size := int64(12) + int64(len(p.BRep))
	remaining := 1 << 20
	for _, s := range p.Steps {
		remaining -= len(s.Values)
		if remaining < 0 {
			return 0, fmt.Errorf("精确特征参数过多")
		}
		size += 24 + int64(len(s.Values))*8
	}
	return size, nil
}

func validateAssemblyString(field, s string) error {
	if len(s) == 0 {
		return fmt.Errorf("%s 不能为空", field)
	}
	if len(s) > maxAssemblyStringBytes {
		return fmt.Errorf("%s 长度 %d 超过 %d 字节上限", field, len(s), maxAssemblyStringBytes)
	}
	if !utf8.ValidString(s) {
		return fmt.Errorf("%s 包含非法 UTF-8 字节", field)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s 包含控制字符 U+%04X", field, r)
		}
	}
	return nil
}

func validateRigidPose(p cad.Pose) error {
	if !isFiniteFloat64(p.Pos.X) || !isFiniteFloat64(p.Pos.Y) || !isFiniteFloat64(p.Pos.Z) {
		return fmt.Errorf("平移包含非有限数值")
	}
	q := p.Rot
	if !isFiniteFloat64(q.X) || !isFiniteFloat64(q.Y) || !isFiniteFloat64(q.Z) || !isFiniteFloat64(q.W) {
		return fmt.Errorf("旋转四元数包含非有限数值")
	}
	normSq := q.X*q.X + q.Y*q.Y + q.Z*q.Z + q.W*q.W
	if !(math.Abs(normSq-1) <= maxUnitQuatNormSqError) {
		return fmt.Errorf("旋转四元数不是单位四元数")
	}
	return nil
}

func isFiniteFloat64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// XDE1 follows the physical occurrences. Product names and parent links are
// independent of display names (which can repeat and may contain slashes).
func assemblyLabels(p *cad.ExactAssemblyPlan) ([]byte, error) {
	if len(p.Groups) == 0 && len(p.PartNames) == 0 && len(p.Styles) == 0 {
		for _, i := range p.Instances {
			if i.Group != 0 {
				return nil, fmt.Errorf("缺少装配层级")
			}
		}
		return nil, nil
	}
	if len(p.Groups) == 0 || len(p.Groups) > maxAssemblyInstances+1 || len(p.PartNames) != len(p.Parts) {
		return nil, fmt.Errorf("装配层级或零件名称的数量无效")
	}
	var buf bytes.Buffer
	buf.WriteString("XDE1")
	writeInt := func(i int) { buf.Write(binary.LittleEndian.AppendUint32(nil, uint32(i))) }
	writeName := func(s string) error {
		if err := validateAssemblyString("名称", s); err != nil {
			return err
		}
		writeInt(len(s))
		buf.WriteString(s)
		return nil
	}
	writeInt(len(p.Groups))
	for _, name := range p.PartNames {
		if err := writeName(name); err != nil {
			return nil, err
		}
	}
	depth := make([]int, len(p.Groups))
	used := make([]bool, len(p.Groups))
	for i, g := range p.Groups {
		if err := writeName(g.Name); err != nil {
			return nil, err
		}
		if i == 0 {
			if g.Parent != 0 || g.Pose != cad.IdentityPose() {
				return nil, fmt.Errorf("装配原点必须为单位变换")
			}
			continue
		}
		if g.Parent < 0 || g.Parent >= i || depth[g.Parent] >= 8 {
			return nil, fmt.Errorf("无效的装配父级或嵌套过深")
		}
		used[g.Parent] = true
		depth[i] = depth[g.Parent] + 1
		if err := validateRigidPose(g.Pose); err != nil {
			return nil, err
		}
		writeInt(g.Parent)
		q, x := g.Pose.Rot, g.Pose.Pos
		if err := binary.Write(&buf, binary.LittleEndian, [7]float64{x.X, x.Y, x.Z, q.X, q.Y, q.Z, q.W}); err != nil {
			return nil, err
		}
	}
	for _, inst := range p.Instances {
		if inst.Group < 0 || inst.Group >= len(p.Groups) {
			return nil, fmt.Errorf("装配实例 %s 的父级无效", inst.ID)
		}
		used[inst.Group] = true
		writeInt(inst.Group)
	}
	for i, ok := range used {
		if !ok {
			return nil, fmt.Errorf("子装配 %s 为空", p.Groups[i].Name)
		}
	}
	if len(p.Styles) > 0 && len(p.Styles) != len(p.Parts) {
		return nil, fmt.Errorf("装配属性与零件定义数量不一致")
	}
	styles, err := encodeStyles(p.Styles)
	if err != nil {
		return nil, err
	}
	buf.Write(styles)
	return buf.Bytes(), nil
}
