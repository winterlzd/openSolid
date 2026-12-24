package exchange

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const (
	assemblyImportMagic         uint32 = 0x3149534f // "OSI1" in little-endian
	maxAssemblyImportDepth             = 8
	maxAssemblyImportArchiveLen        = 128 << 20
	minPartDefWireBytes                = 10 // u32 nameLen + >=1B name + u32 archLen + >=1B archive
	minNodeWireBytes                   = 69 // u32 parent + u32 part + u32 nameLen + >=1B name + 7*f64 pose
)

type osiReader struct {
	data []byte
	off  int
}

func (r *osiReader) remaining() int {
	return len(r.data) - r.off
}

func (r *osiReader) readUint32() (uint32, error) {
	if r.remaining() < 4 {
		return 0, fmt.Errorf("装配体导入数据被截断")
	}
	v := binary.LittleEndian.Uint32(r.data[r.off : r.off+4])
	r.off += 4
	return v, nil
}

func (r *osiReader) readBytes(n uint32) ([]byte, error) {
	if uint64(n) > uint64(r.remaining()) {
		return nil, fmt.Errorf("装配体导入数据被截断")
	}
	end := r.off + int(n)
	b := r.data[r.off:end:end]
	r.off = end
	return b, nil
}

func (r *osiReader) readString(field string) (string, error) {
	n, err := r.readUint32()
	if err != nil {
		return "", fmt.Errorf("读取%s长度失败：%w", field, err)
	}
	if n == 0 {
		return "", fmt.Errorf("%s 不能为空", field)
	}
	if n > maxAssemblyStringBytes {
		return "", fmt.Errorf("%s 长度 %d 超过 %d 字节上限", field, n, maxAssemblyStringBytes)
	}
	raw, err := r.readBytes(n)
	if err != nil {
		return "", fmt.Errorf("读取%s失败：%w", field, err)
	}
	s := string(raw)
	if err := validateAssemblyString(field, s); err != nil {
		return "", err
	}
	return s, nil
}

func (r *osiReader) readPose() (cad.Pose, error) {
	if r.remaining() < 56 {
		return cad.Pose{}, fmt.Errorf("装配体导入数据被截断")
	}
	var vals [7]float64
	for i := range vals {
		vals[i] = math.Float64frombits(binary.LittleEndian.Uint64(r.data[r.off : r.off+8]))
		r.off += 8
	}
	pose := cad.Pose{
		Pos: cad.Vec3{X: vals[0], Y: vals[1], Z: vals[2]},
		Rot: cad.Quat{X: vals[3], Y: vals[4], Z: vals[5], W: vals[6]},
	}
	if err := validateRigidPose(pose); err != nil {
		return cad.Pose{}, err
	}
	return pose, nil
}

type osiPartDef struct {
	name string
	raw  []byte
}

type osiNode struct {
	parent uint32
	part   uint32
	name   string
	pose   cad.Pose
	depth  int
}

func decodeAssembly(data []byte) (*cad.AssemblyDoc, error) {
	return decodeAssemblyForLoad(data, nil)
}

func decodeAssemblyForLoad(data []byte, load *cad.AssemblyLoad) (*cad.AssemblyDoc, error) {
	r := osiReader{data: data}
	magic, err := r.readUint32()
	if err != nil {
		return nil, fmt.Errorf("读取装配体导入协议头失败：%w", err)
	}
	if magic != assemblyImportMagic {
		return nil, fmt.Errorf("装配体导入协议不匹配")
	}
	partCount, err := r.readUint32()
	if err != nil {
		return nil, fmt.Errorf("读取装配零件定义数量失败：%w", err)
	}
	if partCount < 1 || partCount > maxAssemblyParts {
		return nil, fmt.Errorf("装配零件定义数量 %d 超出范围 1..%d", partCount, maxAssemblyParts)
	}
	nodeCount, err := r.readUint32()
	if err != nil {
		return nil, fmt.Errorf("读取装配节点数量失败：%w", err)
	}
	if nodeCount < partCount || nodeCount > maxAssemblyInstances {
		return nil, fmt.Errorf("装配节点数量 %d 超出范围 %d..%d", nodeCount, partCount, maxAssemblyInstances)
	}
	title, err := r.readString("装配体标题")
	if err != nil {
		return nil, err
	}

	minNeed := uint64(partCount)*minPartDefWireBytes + uint64(nodeCount)*minNodeWireBytes
	if minNeed > uint64(r.remaining()) {
		return nil, fmt.Errorf("装配体导入数据被截断")
	}

	defs := make([]osiPartDef, partCount)
	var totalArchiveBytes int
	for i := range defs {
		name, err := r.readString(fmt.Sprintf("零件定义 %d 名称", i+1))
		if err != nil {
			return nil, err
		}
		archLen, err := r.readUint32()
		if err != nil {
			return nil, fmt.Errorf("读取零件定义 %d 归档长度失败：%w", i+1, err)
		}
		if archLen < 1 || archLen > maxAssemblyImportArchiveLen {
			return nil, fmt.Errorf("零件定义 %d 归档长度 %d 超出范围 1..%d", i+1, archLen, maxAssemblyImportArchiveLen)
		}
		if int(archLen) > maxAssemblyImportArchiveLen-totalArchiveBytes {
			return nil, fmt.Errorf("装配体零件归档总大小超过上限 %d MiB", maxAssemblyImportArchiveLen>>20)
		}
		raw, err := r.readBytes(archLen)
		if err != nil {
			return nil, fmt.Errorf("读取零件定义 %d 归档失败：%w", i+1, err)
		}
		if len(raw) < 4 || string(raw[:4]) != "OSM1" {
			return nil, fmt.Errorf("零件定义 %d 归档协议不是有效的 OSM1", i+1)
		}
		totalArchiveBytes += int(archLen)
		defs[i] = osiPartDef{name: name, raw: raw}
	}

	rawNodes := make([]osiNode, nodeCount)
	childCount := make([]int, nodeCount)
	partUsed := make([]bool, partCount)
	usedPartCount := 0
	rootCount := 0

	for i := range rawNodes {
		parent, err := r.readUint32()
		if err != nil {
			return nil, fmt.Errorf("读取节点 %d 父索引失败：%w", i+1, err)
		}
		part, err := r.readUint32()
		if err != nil {
			return nil, fmt.Errorf("读取节点 %d 零件索引失败：%w", i+1, err)
		}
		name, err := r.readString(fmt.Sprintf("节点 %d 名称", i+1))
		if err != nil {
			return nil, err
		}
		pose, err := r.readPose()
		if err != nil {
			return nil, fmt.Errorf("节点 %d 位姿无效：%w", i+1, err)
		}

		var parentDepth int
		if parent == 0 {
			rootCount++
		} else {
			if parent > uint32(i) {
				return nil, fmt.Errorf("节点 %d 父索引 %d 无效（必须指向前置节点）", i+1, parent)
			}
			pIdx := int(parent - 1)
			if rawNodes[pIdx].part != 0 {
				return nil, fmt.Errorf("节点 %d 父节点 %d 是零件而非子装配", i+1, parent)
			}
			parentDepth = rawNodes[pIdx].depth
			childCount[pIdx]++
		}

		var depth int
		if part == 0 {
			depth = parentDepth + 1
			if depth > maxAssemblyImportDepth {
				return nil, fmt.Errorf("子装配节点 %d 嵌套深度 %d 超过上限 %d", i+1, depth, maxAssemblyImportDepth)
			}
		} else {
			if part > partCount {
				return nil, fmt.Errorf("节点 %d 零件索引 %d 超出范围 1..%d", i+1, part, partCount)
			}
			if !partUsed[part-1] {
				partUsed[part-1] = true
				usedPartCount++
			}
		}

		rawNodes[i] = osiNode{
			parent: parent,
			part:   part,
			name:   name,
			pose:   pose,
			depth:  depth,
		}
	}

	styles, err := decodeStyles(&r, int(nodeCount))
	if err != nil {
		return nil, fmt.Errorf("装配体导入属性或尾随数据无效：%w", err)
	}
	if usedPartCount != int(partCount) {
		for i, used := range partUsed {
			if !used {
				return nil, fmt.Errorf("零件定义 %d 未被任何节点引用", i+1)
			}
		}
	}
	for i := range rawNodes {
		if rawNodes[i].part == 0 && childCount[i] == 0 {
			return nil, fmt.Errorf("子装配节点 %d（%s）不能为空", i+1, rawNodes[i].name)
		}
	}

	parts := make([]*cad.ImportedBody, partCount)
	for i, def := range defs {
		body, err := cad.NewImportedBody(def.name, "step", def.raw)
		if err != nil {
			return nil, fmt.Errorf("零件定义 %d（%s）无效：%w", i+1, def.name, err)
		}
		parts[i] = body
	}

	children := make([][]cad.ImportedNode, nodeCount)
	for i, c := range childCount {
		if c > 0 {
			children[i] = make([]cad.ImportedNode, c)
		}
	}
	roots := make([]cad.ImportedNode, rootCount)
	rootSlot := rootCount
	childSlot := childCount
	for i := int(nodeCount) - 1; i >= 0; i-- {
		n := &rawNodes[i]
		node := cad.ImportedNode{
			Name:     n.name,
			Part:     int(n.part) - 1,
			Pose:     n.pose,
			Children: children[i],
		}
		if len(styles) > 0 {
			node.Style = styles[i]
		}
		if n.parent == 0 {
			rootSlot--
			roots[rootSlot] = node
		} else {
			p := int(n.parent - 1)
			childSlot[p]--
			children[p][childSlot[p]] = node
		}
	}

	return load.NewImportedAssembly(title, parts, roots)
}
