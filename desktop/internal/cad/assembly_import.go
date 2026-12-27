package cad

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

const (
	// Count triangles and displayed data on every occurrence. Only an
	// unchanged, verified SOLIDWORKS solid can share the exact B-Rep.
	maxImportedAssemblyArchiveBytes = 128 << 20
	maxImportedAssemblyTriangles    = 1000000
	minImportedQuatNorm             = 1e-12
)

// ImportedPlaceholder retains an unavailable or suppressed occurrence
// without inventing a shape or copying a path into persistent references.
const ImportedPlaceholder = -2

// ImportedNode describes one node in an imported assembly hierarchy.
// Part == -1 represents a rigid sub-assembly (with non-empty Children);
// ImportedPlaceholder is a suppressed leaf. Otherwise Part is a 0-based index into the parts slice (with empty Children).
// Pose is relative to the immediate parent group (or assembly root).
type ImportedNode struct {
	SolidWorks     *SolidWorksInstance
	Suppressed     bool
	Hidden         bool
	ExcludeFromBOM bool
	PartName       string
	Name           string
	Part           int
	Pose           Pose
	Style          ProductStyle
	Children       []ImportedNode
}

// NewImportedAssembly builds a self-contained AssemblyDoc from untrusted
// imported solid or mesh parts and a hierarchy of rigid placements.
func NewImportedAssembly(title string, parts []*ImportedBody, roots []ImportedNode) (*AssemblyDoc, error) {
	return (*AssemblyLoad)(nil).NewImportedAssembly(title, parts, roots)
}

func (load *AssemblyLoad) NewImportedAssembly(title string, parts []*ImportedBody, roots []ImportedNode) (*AssemblyDoc, error) {
	if len(roots) == 0 {
		return nil, fmt.Errorf("导入的装配体不能为空")
	}

	partUseCount := make([]int, len(parts))
	var totalNodes int
	var totalArchiveBytes int
	var shared sharedArchiveUsage

	var checkNodes func(nodes []ImportedNode, depth int) error
	checkNodes = func(nodes []ImportedNode, depth int) error {
		for i := range nodes {
			node := &nodes[i]
			totalNodes++
			if totalNodes > maxAssemblyComponents {
				return fmt.Errorf("装配体组件总数超过上限 %d", maxAssemblyComponents)
			}
			nodeName := cleanImportName(node.Name, fmt.Sprintf("#%d", i+1))
			if _, err := validateImportedPose(node.Pose); err != nil {
				return fmt.Errorf("节点 %q：%w", nodeName, err)
			}
			style, err := node.Style.Normalized()
			if err != nil {
				return fmt.Errorf("节点 %q：%w", nodeName, err)
			}

			switch {
			case node.Part == ImportedPlaceholder:
				if !node.Suppressed || len(node.Children) != 0 || node.SolidWorks == nil {
					return fmt.Errorf("无效的压缩占位组件 %q", nodeName)
				}
			case node.Part == -1:
				if style.Material != "" || style.Density != 0 {
					return fmt.Errorf("子装配体 %q 仅支持颜色，不支持材料或密度", nodeName)
				}
				if len(node.Children) == 0 && (node.SolidWorks == nil || !node.SolidWorks.EmptyAssembly || node.SolidWorks.Unavailable) {
					return fmt.Errorf("子装配体 %q 不能为空", nodeName)
				}
				if depth+1 > maxSubAssemblyDepth {
					return fmt.Errorf("子装配体嵌套深度超过上限 %d", maxSubAssemblyDepth)
				}
				if err := checkNodes(node.Children, depth+1); err != nil {
					return err
				}

			case node.Part >= 0:
				if len(node.Children) > 0 {
					return fmt.Errorf("零件节点 %q 不能同时包含子节点", cleanImportName(node.Name, fmt.Sprintf("#%d", i+1)))
				}
				if node.Part >= len(parts) {
					return fmt.Errorf("零件索引 %d 越界（共 %d 个零件）", node.Part, len(parts))
				}
				part := parts[node.Part]
				if part == nil {
					return fmt.Errorf("零件索引 %d 为空", node.Part)
				}
				archLen, ok := shared.charge(part, 1, node.SolidWorks.sharesSolid() && !node.Suppressed)
				if !ok {
					return fmt.Errorf("节点 %q 的归档无效，或全部实例展开后的归档总大小超过上限 %d MiB", nodeName, maxExpandedArchiveBytes>>20)
				}
				if archLen > maxImportedAssemblyArchiveBytes-totalArchiveBytes {
					return fmt.Errorf("导入装配体的几何归档与显示缓存合计超过上限 %d MiB", maxImportedAssemblyArchiveBytes>>20)
				}
				totalArchiveBytes += archLen
				partUseCount[node.Part]++

			default:
				return fmt.Errorf("无效的零件索引 %d", node.Part)
			}
		}
		return nil
	}

	if err := checkNodes(roots, 0); err != nil {
		return nil, err
	}

	partDocs := make([]*Document, len(parts))
	partNames := make([]string, len(parts))
	var totalTris, meshTris, placedMeshTris int

	for idx, count := range partUseCount {
		if count == 0 {
			continue
		}
		part := parts[idx]
		partName := cleanImportName(part.Name, fmt.Sprintf("零件%d", idx+1))
		display, err := part.decodeDisplay()
		if err != nil {
			return nil, fmt.Errorf("零件 %d（%s）：%w", idx, partName, err)
		}
		// A verified SLDPRT can include construction sheets alongside its
		// solids. Retain the entire part for open_part. Assembly display and
		// mass use the solids, and ExactAssembly still refuses open sheets.
		mixed := part.Format == "sldprt" && part.Parasolid != nil && display.metrics.Solids > 0 && display.sheet != nil
		if len(display.parts) == 0 || !part.MeshOnly() && display.metrics.Solids == 0 || part.hasSurfaces() && !mixed {
			return nil, fmt.Errorf("零件 %d（%s）仅支持封闭实体，不能包含开放曲面或非实体几何", idx, partName)
		}
		var triangles int
		for _, solid := range display.parts {
			triangles += len(solid.mesh.Tris)
		}
		if part.MeshOnly() {
			meshTris += triangles
			placedMeshTris += triangles * count
			if meshTris > maxImportedAssemblyTriangles || placedMeshTris > maxPlacedMeshTriangles {
				return nil, fmt.Errorf("导入装配体缓存网格超出三角面上限")
			}
		} else {
			offset := 48
			if mixed {
				offset += 12
				triangles += len(display.sheet.Tris)
			}
			triCount := max(int(binary.LittleEndian.Uint32(part.Archive[offset:])), triangles)
			if triCount <= 0 {
				return nil, fmt.Errorf("零件 %d（%s）缺少有效的实体显示网格", idx, partName)
			}
			if triCount > (maxImportedAssemblyTriangles-totalTris)/count {
				return nil, fmt.Errorf("导入装配体实例展开后的三角面总数超过上限 %d", maxImportedAssemblyTriangles)
			}
			totalTris += count * triCount
		}

		format := strings.TrimSpace(part.Format)
		if format == "" {
			format = "step"
		}
		// Reuse the read-only Archive backing slice without duplicating bytes.
		sharedBody := &ImportedBody{
			retained:  part.retained,
			Parasolid: part.Parasolid,
			Name:      partName,
			Format:    format,
			Archive:   part.Archive,
			SHA256:    part.SHA256,
		}
		doc := NewDocument()
		doc.Title = partName
		doc.Sketches = []*Sketch{}
		doc.Features = []*Feature{}
		doc.Imported = sharedBody
		load.remember(sharedBody, display)
		if format == "sldprt" {
			doc.ApplySourceMaterial(part.Parasolid)
		}

		partDocs[idx] = doc
		partNames[idx] = partName
	}

	root := NewAssemblyDoc(cleanImportName(title, "装配体1"))
	var buildLevel func(doc *AssemblyDoc, nodes []ImportedNode) error
	buildLevel = func(doc *AssemblyDoc, nodes []ImportedNode) error {
		// Each level is new. Number names in document order without searching
		// an ever growing list of siblings for each occurrence.
		numbers := make(map[string]int)
		doc.Components = make([]*AssemblyComponent, 0, len(nodes))
		for i := range nodes {
			node := &nodes[i]
			pose, err := validateImportedPose(node.Pose)
			if err != nil {
				return err
			}
			style, err := node.Style.Normalized()
			if err != nil {
				return err
			}
			baseName := cleanImportName(node.PartName, "")
			if baseName == "" {
				if node.Part >= 0 {
					baseName = partNames[node.Part]
				} else {
					baseName = cleanImportName(node.Name, "子装配")
				}
			}
			numbers[baseName]++
			instNum := numbers[baseName]
			instName := cleanImportName(node.Name, "")
			if instName == "" {
				instName = fmt.Sprintf("%s<%d>", baseName, instNum)
			}
			comp := &AssemblyComponent{
				ID: doc.NewID("c"), Name: instName, PartName: baseName, InstanceNum: instNum,
				Pose: pose, Fixed: true, Color: style.Color, Material: style.Material,
				Density: effectiveDensity(style.Density), SolidWorks: node.SolidWorks,
				Hidden: node.Hidden, Suppressed: node.Suppressed, ExcludeFromBOM: node.ExcludeFromBOM,
			}
			switch node.Part {
			case -1:
				comp.EmbeddedAssembly = NewAssemblyDoc(instName)
				if err := buildLevel(comp.EmbeddedAssembly, node.Children); err != nil {
					return err
				}
			case ImportedPlaceholder:
				// Suppression is required and checked before constructing the tree.
			default:
				comp.EmbeddedPart = partDocs[node.Part]
			}
			doc.Components = append(doc.Components, comp)
		}
		return nil
	}

	if err := buildLevel(root, roots); err != nil {
		return nil, err
	}
	if err := root.ValidateStructure(); err != nil {
		return nil, err
	}
	return root, nil
}

func validateImportedPose(p Pose) (Pose, error) {
	if !isFiniteVec3(p.Pos) || !isFiniteQuat(p.Rot) {
		return Pose{}, fmt.Errorf("姿态包含非有限数值")
	}
	rotSq := p.Rot.X*p.Rot.X + p.Rot.Y*p.Rot.Y + p.Rot.Z*p.Rot.Z + p.Rot.W*p.Rot.W
	if !isFinite(rotSq) {
		return Pose{}, fmt.Errorf("姿态旋转四元数溢出")
	}
	rotLen := math.Sqrt(rotSq)
	if !isFinite(rotLen) || rotLen < minImportedQuatNorm {
		return Pose{}, fmt.Errorf("姿态包含退化旋转四元数")
	}
	inv := 1.0 / rotLen
	q := Quat{
		X: p.Rot.X * inv,
		Y: p.Rot.Y * inv,
		Z: p.Rot.Z * inv,
		W: p.Rot.W * inv,
	}
	if !isFiniteQuat(q) {
		return Pose{}, fmt.Errorf("姿态旋转四元数归一化失败")
	}
	return Pose{Pos: p.Pos, Rot: q}, nil
}

func cleanImportName(raw, fallback string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	s := strings.TrimSpace(b.String())
	if s == "" {
		return fallback
	}
	return s
}
