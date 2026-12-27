package exchange

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// URDFMeshFormat selects the mesh file format referenced by URDF links.
type URDFMeshFormat string

const (
	URDFMeshSTL URDFMeshFormat = "stl"
	URDFMeshGLB URDFMeshFormat = "glb"
)

// URDFExportOptions configures URDF export from an openSolid assembly.
type URDFExportOptions struct {
	RobotName      string         // Defaults to sanitized assembly title or "opensolid_robot"
	MeshFormat     URDFMeshFormat // "stl" (default) or "glb"
	MeshPackageURI string         // Prefix in <mesh filename="...">, default "meshes/"
	UnitScale      float64        // mm -> m scale factor, default 0.001
	BoxCollision   bool           // Use a separate local bounding box for contact.
	IncludeHidden  bool           // Include Hidden components
}

// URDFBundle holds the generated URDF XML document and all referenced link mesh payloads.
type URDFBundle struct {
	RobotName string
	URDFXML   []byte
	Meshes    map[string][]byte // relative mesh path (e.g. "meshes/c2.stl") -> binary content
	Links     []string
	Joints    []string
	Warnings  []string
}

// --- URDF XML Schema ---

type urdfRobot struct {
	XMLName xml.Name    `xml:"robot"`
	Name    string      `xml:"name,attr"`
	Links   []urdfLink  `xml:"link"`
	Joints  []urdfJoint `xml:"joint,omitempty"`
}

type urdfOrigin struct {
	XYZ string `xml:"xyz,attr"`
	RPY string `xml:"rpy,attr"`
}

type urdfMass struct {
	Value string `xml:"value,attr"`
}

type urdfInertia struct {
	Ixx string `xml:"ixx,attr"`
	Ixy string `xml:"ixy,attr"`
	Ixz string `xml:"ixz,attr"`
	Iyy string `xml:"iyy,attr"`
	Iyz string `xml:"iyz,attr"`
	Izz string `xml:"izz,attr"`
}

type urdfInertial struct {
	Origin  urdfOrigin  `xml:"origin"`
	Mass    urdfMass    `xml:"mass"`
	Inertia urdfInertia `xml:"inertia"`
}

type urdfMeshRef struct {
	Filename string `xml:"filename,attr"`
	Scale    string `xml:"scale,attr,omitempty"`
}

type urdfGeometry struct {
	Mesh *urdfMeshRef `xml:"mesh,omitempty"`
	Box  *urdfBox     `xml:"box,omitempty"`
}

type urdfColor struct {
	RGBA string `xml:"rgba,attr"`
}

type urdfMaterial struct {
	Name  string     `xml:"name,attr"`
	Color *urdfColor `xml:"color,omitempty"`
}

type urdfVisual struct {
	Name     string        `xml:"name,attr,omitempty"`
	Origin   urdfOrigin    `xml:"origin"`
	Geometry urdfGeometry  `xml:"geometry"`
	Material *urdfMaterial `xml:"material,omitempty"`
}

type urdfCollision struct {
	Name     string       `xml:"name,attr,omitempty"`
	Origin   urdfOrigin   `xml:"origin"`
	Geometry urdfGeometry `xml:"geometry"`
}

type urdfLink struct {
	Name      string         `xml:"name,attr"`
	Inertial  *urdfInertial  `xml:"inertial,omitempty"`
	Visual    *urdfVisual    `xml:"visual,omitempty"`
	Collision *urdfCollision `xml:"collision,omitempty"`
}

type urdfLinkRef struct {
	Link string `xml:"link,attr"`
}

type urdfAxis struct {
	XYZ string `xml:"xyz,attr"`
}

type urdfLimit struct {
	Lower    string `xml:"lower,attr"`
	Upper    string `xml:"upper,attr"`
	Effort   string `xml:"effort,attr"`
	Velocity string `xml:"velocity,attr"`
}

type urdfJoint struct {
	Name   string      `xml:"name,attr"`
	Type   string      `xml:"type,attr"`
	Parent urdfLinkRef `xml:"parent"`
	Child  urdfLinkRef `xml:"child"`
	Origin urdfOrigin  `xml:"origin"`
	Axis   *urdfAxis   `xml:"axis,omitempty"`
	Limit  *urdfLimit  `xml:"limit,omitempty"`
}

// ExportAssemblyURDF exports a cad.AssemblyDoc to a self-contained URDF XML + mesh bundle.
func ExportAssemblyURDF(asm *cad.AssemblyDoc, res *cad.AssemblyBuildResult, opts ...URDFExportOptions) (*URDFBundle, error) {
	if asm == nil {
		return nil, fmt.Errorf("缺少装配体文档")
	}
	if res == nil {
		res = asm.Rebuild(nil)
	}
	var opt URDFExportOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	scale := opt.UnitScale
	if scale <= 0 || !isFiniteFloat64(scale) {
		scale = 0.001
	}
	meshFmt := opt.MeshFormat
	if meshFmt == "" {
		meshFmt = URDFMeshSTL
	}
	if meshFmt != URDFMeshSTL && meshFmt != URDFMeshGLB {
		return nil, fmt.Errorf("不支持的 URDF 网格格式 %q", meshFmt)
	}
	pkgURI := opt.MeshPackageURI
	if pkgURI == "" {
		pkgURI = "meshes/"
	}
	if !strings.HasSuffix(pkgURI, "/") {
		pkgURI += "/"
	}
	robotName := sanitizeURDFIdentifier(opt.RobotName, "")
	if robotName == "" {
		robotName = sanitizeURDFIdentifier(asm.Title, "opensolid_robot")
	}

	// Collect active leaf components.
	var leaves []*cad.ResolvedComponent
	leafByID := make(map[string]*cad.ResolvedComponent)
	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
			continue
		}
		if !opt.IncludeHidden && rc.Comp.Hidden {
			continue
		}
		leaves = append(leaves, rc)
		leafByID[rc.Comp.ID] = rc
	}
	if len(leaves) == 0 {
		return nil, fmt.Errorf("装配体没有可导出的零部件")
	}

	// Assign unique sanitized URDF link names.
	usedNames := map[string]bool{"base_link": true}
	linkNameOf := make(map[string]string, len(leaves))
	for _, rc := range leaves {
		base := sanitizeURDFIdentifier(rc.Comp.ID+"_"+rc.Comp.Name, rc.Comp.ID)
		if base == "" {
			base = "link"
		}
		name := base
		idx := 2
		for usedNames[name] {
			name = fmt.Sprintf("%s_%d", base, idx)
			idx++
		}
		usedNames[name] = true
		linkNameOf[rc.Comp.ID] = name
	}

	// Build semantic edge specifications from assembly mates and rigid sub-assemblies.
	type edgeKey struct{ a, b string }
	canonKey := func(a, b string) edgeKey {
		if a > b {
			return edgeKey{b, a}
		}
		return edgeKey{a, b}
	}
	groups := make(map[edgeKey]*urdfPairGroup)
	var groupOrder []edgeKey

	addMatePair := func(a, b string, m *cad.Mate, rigid bool) {
		if a == b {
			return
		}
		k := canonKey(a, b)
		g, ok := groups[k]
		if !ok {
			g = &urdfPairGroup{a: k.a, b: k.b}
			groups[k] = g
			groupOrder = append(groupOrder, k)
		}
		if m != nil {
			g.mates = append(g.mates, m)
		}
		if rigid {
			g.rigid = true
		}
	}

	// Implicit rigid edges connecting leaves inside the same rigid sub-assembly.
	subOwnerFirst := make(map[string]string)
	rigidRepOf := make(map[string]string, len(leaves))
	for _, rc := range leaves {
		if rc.OwnerID == "" {
			rigidRepOf[rc.Comp.ID] = rc.Comp.ID
			continue
		}
		if first, ok := subOwnerFirst[rc.OwnerID]; !ok {
			subOwnerFirst[rc.OwnerID] = rc.Comp.ID
			rigidRepOf[rc.Comp.ID] = rc.Comp.ID
		} else {
			rigidRepOf[rc.Comp.ID] = first
			addMatePair(first, rc.Comp.ID, nil, true)
		}
	}

	// Map explicit active mates to rigid-body representatives so mates targeting
	// different leaves of the same rigid sub-assembly combine into one joint.
	var warnings []string
	for _, m := range asm.Mates {
		if m == nil || m.Suppressed {
			continue
		}
		idA, worldA, okA := resolveMateEndpoint(m.RefA, leafByID, leaves)
		idB, worldB, okB := resolveMateEndpoint(m.RefB, leafByID, leaves)
		if !okA || !okB {
			warnings = append(warnings, fmt.Sprintf("配合 %s 引用的零部件未参与导出", m.Name))
			continue
		}
		if worldA && worldB {
			continue
		}
		if !worldA {
			if rep, ok := rigidRepOf[idA]; ok {
				idA = rep
			}
		}
		if !worldB {
			if rep, ok := rigidRepOf[idB]; ok {
				idB = rep
			}
		}
		addMatePair(idA, idB, m, false)
	}

	// Build spanning tree using BFS/priority order:
	// 1) Decide whether a virtual base_link is needed (mates to world or >1 disconnected/fixed root).
	adj := make(map[string][]edgeKey)
	for _, k := range groupOrder {
		g := groups[k]
		adj[g.a] = append(adj[g.a], k)
		adj[g.b] = append(adj[g.b], k)
	}

	const worldID = "__world__"
	hasWorldMate := len(adj[worldID]) > 0

	// Count connected components among leaves.
	ufParent := make(map[string]string, len(leaves))
	for _, rc := range leaves {
		ufParent[rc.Comp.ID] = rc.Comp.ID
	}
	var ufFind func(string) string
	ufFind = func(x string) string {
		for ufParent[x] != x {
			ufParent[x] = ufParent[ufParent[x]]
			x = ufParent[x]
		}
		return x
	}
	ufUnion := func(a, b string) bool {
		ra, rb := ufFind(a), ufFind(b)
		if ra == rb {
			return false
		}
		ufParent[rb] = ra
		return true
	}
	for _, k := range groupOrder {
		g := groups[k]
		if g.a != worldID && g.b != worldID {
			ufUnion(g.a, g.b)
		}
	}

	compRoots := make(map[string]string)
	for _, rc := range leaves {
		r := ufFind(rc.Comp.ID)
		if cur, exists := compRoots[r]; !exists || (!leafByID[cur].Comp.Fixed && rc.Comp.Fixed) {
			compRoots[r] = rc.Comp.ID
		}
	}

	needBaseLink := hasWorldMate || len(compRoots) > 1
	type treeEdge struct {
		parentID string
		childID  string
		group    *urdfPairGroup
	}
	var treeEdges []treeEdge
	visited := make(map[string]bool, len(leaves)+1)

	// Priority queue-like multi-pass BFS from root(s).
	var queue []string
	var rootLinkID string
	if needBaseLink {
		rootLinkID = worldID
		visited[worldID] = true
		queue = append(queue, worldID)
	} else {
		// Single connected component: start from its fixed (or first) root leaf.
		for _, rootLeaf := range compRoots {
			rootLinkID = rootLeaf
			break
		}
		visited[rootLinkID] = true
		queue = append(queue, rootLinkID)
	}

	bfsExpand := func() {
		for head := 0; head < len(queue); head++ {
			u := queue[head]
			// Expand rigid sub-assembly edges first, then mate edges.
			for pass := 0; pass < 2; pass++ {
				for _, k := range adj[u] {
					g := groups[k]
					if (pass == 0) != g.rigid {
						continue
					}
					v := g.b
					if v == u {
						v = g.a
					}
					if visited[v] {
						continue
					}
					visited[v] = true
					treeEdges = append(treeEdges, treeEdge{parentID: u, childID: v, group: g})
					queue = append(queue, v)
				}
			}
		}
	}
	bfsExpand()

	// Attach any disconnected components to base_link via fixed joints.
	if needBaseLink {
		// Deterministic order: follow leaves slice order.
		for _, rc := range leaves {
			if visited[rc.Comp.ID] {
				continue
			}
			// Prefer fixed representative of this component if available.
			rep := compRoots[ufFind(rc.Comp.ID)]
			if rep == "" || visited[rep] {
				rep = rc.Comp.ID
			}
			visited[rep] = true
			treeEdges = append(treeEdges, treeEdge{parentID: worldID, childID: rep, group: &urdfPairGroup{a: worldID, b: rep, rigid: true}})
			queue = append(queue, rep)
			bfsExpand()
		}
	}

	// Build joint specifications and compute optional child anchor offsets.
	childGeomOffset := make(map[string]cad.Vec3, len(leaves))
	var urdfJoints []urdfJoint
	usedJointNames := make(map[string]bool)
	var jointNames []string

	for i, te := range treeEdges {
		parentName := "base_link"
		parentPose := cad.IdentityPose()
		if te.parentID != worldID {
			parentName = linkNameOf[te.parentID]
			parentPose = leafByID[te.parentID].Comp.Pose
		}
		childRC := leafByID[te.childID]
		childName := linkNameOf[te.childID]
		childPose := childRC.Comp.Pose

		spec := classifyURDFJoint(te.group, te.parentID, te.childID, leafByID, scale)

		jointWorldPose := childPose
		var axisNode *urdfAxis
		if spec.jointType != "fixed" {
			axisLocalChild := childPose.Inverse().TransformDir(spec.axisWorld).Unit()
			if axisLocalChild.Len() < 0.5 {
				axisLocalChild = cad.V3(0, 0, 1)
			}
			anchorLocalChild := childPose.Inverse().TransformPoint(spec.anchorWorld)
			perpDist := anchorLocalChild.Sub(axisLocalChild.Scale(anchorLocalChild.Dot(axisLocalChild))).Len()
			if perpDist > 1e-4 {
				jointWorldPose = cad.Pose{Pos: spec.anchorWorld, Rot: childPose.Rot}
				childGeomOffset[te.childID] = anchorLocalChild.Scale(-1)
			}
			axisNode = &urdfAxis{XYZ: formatVec3(axisLocalChild)}
		}

		relPose := parentPose.Inverse().Mul(jointWorldPose)
		jNameBase := sanitizeURDFIdentifier(spec.name, fmt.Sprintf("joint_%d", i+1))
		jName := jNameBase
		idx := 2
		for usedJointNames[jName] {
			jName = fmt.Sprintf("%s_%d", jNameBase, idx)
			idx++
		}
		usedJointNames[jName] = true
		jointNames = append(jointNames, jName)

		urdfJoints = append(urdfJoints, urdfJoint{
			Name:   jName,
			Type:   spec.jointType,
			Parent: urdfLinkRef{Link: parentName},
			Child:  urdfLinkRef{Link: childName},
			Origin: urdfOriginFromPose(relPose, scale),
			Axis:   axisNode,
			Limit:  spec.limit,
		})
	}

	// Build links + mesh files.
	bundle := &URDFBundle{
		RobotName: robotName,
		Meshes:    make(map[string][]byte, len(leaves)),
		Joints:    jointNames,
		Warnings:  warnings,
	}
	var urdfLinks []urdfLink
	if needBaseLink {
		urdfLinks = append(urdfLinks, urdfLink{Name: "base_link"})
		bundle.Links = append(bundle.Links, "base_link")
	}

	for _, rc := range leaves {
		lName := linkNameOf[rc.Comp.ID]
		bundle.Links = append(bundle.Links, lName)

		offsetMM := childGeomOffset[rc.Comp.ID]
		combined := cad.NewMesh()
		for _, lm := range rc.LocalMeshes {
			if lm != nil && len(lm.Tris) > 0 {
				combined.Append(lm)
			}
		}

		var link urdfLink
		link.Name = lName
		geomOrigin := urdfOriginFromVec(offsetMM.Scale(scale))

		if len(combined.Tris) > 0 {
			dens := rc.Comp.Density
			if dens <= 0 {
				dens = 7850
			}
			mp := cad.ComputeMassProperties([]*cad.Mesh{combined}, dens)
			mass := mp.Mass
			if mass <= 0 {
				mass = 1e-6
			}
			com := mp.CenterOfMass.Add(offsetMM).Scale(scale)
			iScale := scale * scale
			ixx := math.Max(1e-12, mp.InertiaCOM.Ixx*iScale)
			iyy := math.Max(1e-12, mp.InertiaCOM.Iyy*iScale)
			izz := math.Max(1e-12, mp.InertiaCOM.Izz*iScale)
			ixy := mp.InertiaCOM.Ixy * iScale
			ixz := mp.InertiaCOM.Ixz * iScale
			iyz := mp.InertiaCOM.Iyz * iScale

			link.Inertial = &urdfInertial{
				Origin: urdfOriginFromVec(com),
				Mass:   urdfMass{Value: formatFloat(mass)},
				Inertia: urdfInertia{
					Ixx: formatFloat(ixx),
					Ixy: formatFloat(ixy),
					Ixz: formatFloat(ixz),
					Iyy: formatFloat(iyy),
					Iyz: formatFloat(iyz),
					Izz: formatFloat(izz),
				},
			}

			// Export link mesh in local coordinates (scaled to meters).
			exportMesh := combined.Transform(cad.Scale4(cad.V3(scale, scale, scale)))
			relMeshPath := fmt.Sprintf("meshes/%s.%s", lName, meshFmt)
			var meshBytes []byte
			var err error
			if meshFmt == URDFMeshGLB {
				meshBytes, err = exportSingleMeshGLB(lName, exportMesh, rc)
			} else {
				var buf bytes.Buffer
				err = exportMesh.WriteSTL(&buf)
				meshBytes = buf.Bytes()
			}
			if err != nil {
				return nil, fmt.Errorf("导出连杆 %s 网格失败: %w", lName, err)
			}
			bundle.Meshes[relMeshPath] = meshBytes

			meshURI := pkgURI + fmt.Sprintf("%s.%s", lName, meshFmt)
			matRGBA := urdfMaterialRGBA(rc)
			link.Visual = &urdfVisual{
				Name:   lName + "_visual",
				Origin: geomOrigin,
				Geometry: urdfGeometry{
					Mesh: &urdfMeshRef{Filename: meshURI},
				},
				Material: &urdfMaterial{
					Name:  lName + "_mat",
					Color: &urdfColor{RGBA: matRGBA},
				},
			}
			link.Collision = &urdfCollision{
				Name:   lName + "_collision",
				Origin: geomOrigin,
				Geometry: urdfGeometry{
					Mesh: &urdfMeshRef{Filename: meshURI},
				},
			}
			if opt.BoxCollision {
				lo, hi := exportMesh.Bounds()
				size := hi.Sub(lo)
				if !(size.X > 0 && size.Y > 0 && size.Z > 0) {
					return nil, fmt.Errorf("连杆 %s 无有效碰撞体积", lName)
				}
				link.Collision.Geometry = urdfGeometry{Box: &urdfBox{formatVec3(size)}}
				link.Collision.Origin = urdfOriginFromVec(lo.Add(hi).Scale(.5).Add(offsetMM.Scale(scale)))
			}
		} else {
			link.Inertial = &urdfInertial{
				Origin: geomOrigin,
				Mass:   urdfMass{Value: "0.001"},
				Inertia: urdfInertia{
					Ixx: "1e-6", Ixy: "0", Ixz: "0",
					Iyy: "1e-6", Iyz: "0", Izz: "1e-6",
				},
			}
		}
		urdfLinks = append(urdfLinks, link)
	}

	robot := urdfRobot{
		Name:   robotName,
		Links:  urdfLinks,
		Joints: urdfJoints,
	}
	xmlBody, err := xml.MarshalIndent(robot, "", "  ")
	if err != nil {
		return nil, err
	}
	var xmlOut bytes.Buffer
	xmlOut.WriteString(xml.Header)
	xmlOut.Write(xmlBody)
	xmlOut.WriteByte('\n')
	bundle.URDFXML = xmlOut.Bytes()

	if err := ValidateURDF(bundle.URDFXML); err != nil {
		return nil, fmt.Errorf("生成的 URDF 校验失败: %w", err)
	}
	return bundle, nil
}

// WriteAssemblyURDF exports the assembly URDF and writes robot.urdf and link meshes into outDir.
func WriteAssemblyURDF(outDir string, asm *cad.AssemblyDoc, res *cad.AssemblyBuildResult, opts ...URDFExportOptions) (*URDFBundle, error) {
	if strings.TrimSpace(outDir) == "" {
		return nil, fmt.Errorf("缺少 URDF 输出目录")
	}
	bundle, err := ExportAssemblyURDF(asm, res, opts...)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(outDir, "robot.urdf"), bundle.URDFXML, 0o644); err != nil {
		return nil, err
	}
	// Deterministic write order.
	paths := make([]string, 0, len(bundle.Meshes))
	for p := range bundle.Meshes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		dst := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, bundle.Meshes[rel], 0o644); err != nil {
			return nil, err
		}
	}
	return bundle, nil
}

// ValidateURDF parses raw URDF XML and verifies structural integrity, finite inertial/limit
// numbers, single-parent tree structure, connectivity, and link/joint graph acyclicity.
func ValidateURDF(xmlData []byte) error {
	if len(xmlData) == 0 {
		return fmt.Errorf("URDF XML 为空")
	}
	var robot urdfRobot
	if err := xml.Unmarshal(xmlData, &robot); err != nil {
		return fmt.Errorf("XML 解析失败: %w", err)
	}
	if strings.TrimSpace(robot.Name) == "" {
		return fmt.Errorf("robot 缺少 name 属性")
	}
	if len(robot.Links) == 0 {
		return fmt.Errorf("robot 至少需要一个 link")
	}

	links := make(map[string]bool, len(robot.Links))
	for _, l := range robot.Links {
		if strings.TrimSpace(l.Name) == "" {
			return fmt.Errorf("存在空名称的 link")
		}
		if links[l.Name] {
			return fmt.Errorf("重复的 link 名称 %q", l.Name)
		}
		links[l.Name] = true
		if l.Inertial != nil {
			m, err := strconv.ParseFloat(l.Inertial.Mass.Value, 64)
			if err != nil || !isFiniteFloat64(m) || m <= 0 {
				return fmt.Errorf("link %q 质量 %q 无效", l.Name, l.Inertial.Mass.Value)
			}
			for _, field := range []string{
				l.Inertial.Inertia.Ixx, l.Inertial.Inertia.Iyy, l.Inertial.Inertia.Izz,
				l.Inertial.Inertia.Ixy, l.Inertial.Inertia.Ixz, l.Inertial.Inertia.Iyz,
			} {
				v, err := strconv.ParseFloat(field, 64)
				if err != nil || !isFiniteFloat64(v) {
					return fmt.Errorf("link %q 惯量分量 %q 无效", l.Name, field)
				}
			}
		}
	}

	jointNames := make(map[string]bool, len(robot.Joints))
	parentCount := make(map[string]int, len(robot.Links))
	children := make(map[string][]string, len(robot.Links))

	for _, j := range robot.Joints {
		if strings.TrimSpace(j.Name) == "" {
			return fmt.Errorf("存在空名称的 joint")
		}
		if jointNames[j.Name] {
			return fmt.Errorf("重复的 joint 名称 %q", j.Name)
		}
		jointNames[j.Name] = true
		if !links[j.Parent.Link] {
			return fmt.Errorf("joint %q 引用不存在的 parent %q", j.Name, j.Parent.Link)
		}
		if !links[j.Child.Link] {
			return fmt.Errorf("joint %q 引用不存在的 child %q", j.Name, j.Child.Link)
		}
		if j.Parent.Link == j.Child.Link {
			return fmt.Errorf("joint %q 形成自环 (%s)", j.Name, j.Parent.Link)
		}
		parentCount[j.Child.Link]++
		if parentCount[j.Child.Link] > 1 {
			return fmt.Errorf("link %q 存在多个父 joint (非树形结构)", j.Child.Link)
		}
		children[j.Parent.Link] = append(children[j.Parent.Link], j.Child.Link)

		switch j.Type {
		case "fixed", "continuous":
			// No limit required.
		case "revolute", "prismatic":
			if j.Limit == nil {
				return fmt.Errorf("joint %q (%s) 缺少 <limit>", j.Name, j.Type)
			}
			lo, err1 := strconv.ParseFloat(j.Limit.Lower, 64)
			hi, err2 := strconv.ParseFloat(j.Limit.Upper, 64)
			eff, err3 := strconv.ParseFloat(j.Limit.Effort, 64)
			vel, err4 := strconv.ParseFloat(j.Limit.Velocity, 64)
			if err1 != nil || err2 != nil || err3 != nil || err4 != nil ||
				!isFiniteFloat64(lo) || !isFiniteFloat64(hi) || !isFiniteFloat64(eff) || !isFiniteFloat64(vel) ||
				lo > hi || eff <= 0 || vel <= 0 {
				return fmt.Errorf("joint %q limit 参数无效", j.Name)
			}
		default:
			return fmt.Errorf("joint %q 类型 %q 无效", j.Name, j.Type)
		}
	}

	// Verify single root and graph acyclicity + full connectivity.
	var roots []string
	for _, l := range robot.Links {
		if parentCount[l.Name] == 0 {
			roots = append(roots, l.Name)
		}
	}
	if len(roots) != 1 {
		return fmt.Errorf("URDF 必须有且仅有一个根节点，实际找到 %d 个 (%v)", len(roots), roots)
	}

	seen := make(map[string]bool, len(robot.Links))
	var dfs func(string) error
	dfs = func(cur string) error {
		if seen[cur] {
			return fmt.Errorf("URDF 运动学图存在环 (%s)", cur)
		}
		seen[cur] = true
		for _, ch := range children[cur] {
			if err := dfs(ch); err != nil {
				return err
			}
		}
		return nil
	}
	if err := dfs(roots[0]); err != nil {
		return err
	}
	if len(seen) != len(robot.Links) {
		return fmt.Errorf("URDF 存在未连通的 link (%d/%d 可达)", len(seen), len(robot.Links))
	}
	return nil
}

// --- Kinematic Classification & Coordinate Helpers ---

type urdfJointSpec struct {
	name        string
	jointType   string
	anchorWorld cad.Vec3
	axisWorld   cad.Vec3
	limit       *urdfLimit
}

func resolveMateEndpoint(ref cad.MateRef, byID map[string]*cad.ResolvedComponent, leaves []*cad.ResolvedComponent) (id string, isWorld bool, ok bool) {
	if ref.ComponentID == "" {
		return "__world__", true, true
	}
	full := ref.ComponentID
	if ref.SubPath != "" {
		full = ref.ComponentID + "/" + ref.SubPath
	}
	if rc, exists := byID[full]; exists && rc != nil {
		return full, false, true
	}
	// If ref points to a sub-assembly without SubPath, attach to its first active leaf.
	prefix := ref.ComponentID + "/"
	for _, rc := range leaves {
		if strings.HasPrefix(rc.Comp.ID, prefix) || rc.OwnerID == ref.ComponentID {
			return rc.Comp.ID, false, true
		}
	}
	return "", false, false
}

func mateRefWorldAnchorAndAxis(ref cad.MateRef, byID map[string]*cad.ResolvedComponent) (cad.Vec3, cad.Vec3) {
	var pose cad.Pose
	if ref.ComponentID == "" {
		pose = cad.IdentityPose()
	} else {
		full := ref.ComponentID
		if ref.SubPath != "" {
			full = ref.ComponentID + "/" + ref.SubPath
		}
		if rc := byID[full]; rc != nil && rc.Comp != nil {
			pose = rc.Comp.Pose
		} else {
			pose = cad.IdentityPose()
		}
	}
	pt := pose.TransformPoint(ref.LocalPoint)
	ax := ref.LocalAxis
	if ax.Len() < 0.5 {
		ax = ref.LocalNormal
	}
	if ax.Len() < 0.5 && ref.ComponentID == "" && ref.RefKind == "plane" {
		switch string(ref.TopoID) {
		case "Front":
			ax = cad.V3(0, 0, 1)
		case "Top":
			ax = cad.V3(0, 1, 0)
		case "Right":
			ax = cad.V3(1, 0, 0)
		}
	}
	if ax.Len() < 0.5 {
		ax = cad.V3(0, 0, 1)
	}
	return pt, pose.TransformDir(ax).Unit()
}

type urdfPairGroup struct {
	a, b  string
	mates []*cad.Mate
	rigid bool
}

func classifyURDFJoint(g *urdfPairGroup, parentID, childID string, byID map[string]*cad.ResolvedComponent, scale float64) urdfJointSpec {
	if g == nil || len(g.mates) == 0 {
		return urdfJointSpec{
			name:      fmt.Sprintf("joint_%s_to_%s", parentID, childID),
			jointType: "fixed",
		}
	}

	var (
		hasLock       bool
		hasConcentric bool
		lockRotation  bool
		hasCoincident bool
		hasHinge      bool
		hasLimitAngle bool
		hasLimitDist  bool
		hasSlot       bool
		hasStatic     bool

		minDeg, maxDeg float64
		minMM, maxMM   float64
		slotHalfLenMM  float64
		slotLocked     bool

		anchorWorld  cad.Vec3
		axisWorld    cad.Vec3
		hasAxis      bool
		slideAnchor  cad.Vec3
		slideAxis    cad.Vec3
		hasSlideAxis bool
		primaryName  string
	)

	pickRefForChild := func(m *cad.Mate) cad.MateRef {
		idB, _, okB := resolveMateEndpoint(m.RefB, byID, nil)
		if okB && idB == childID {
			return m.RefB
		}
		return m.RefA
	}

	for _, m := range g.mates {
		if m == nil {
			continue
		}
		if primaryName == "" && m.Name != "" {
			primaryName = m.Name
		}
		ref := pickRefForChild(m)
		pt, ax := mateRefWorldAnchorAndAxis(ref, byID)

		switch m.Kind {
		case cad.MateLock:
			hasLock = true
		case cad.MateConcentric:
			hasConcentric = true
			if m.LockRotation {
				lockRotation = true
			}
			anchorWorld, axisWorld, hasAxis = pt, ax, true
			primaryName = m.Name
		case cad.MateCoincident:
			hasCoincident = true
		case cad.MateHinge:
			hasHinge = true
			anchorWorld, axisWorld, hasAxis = pt, ax, true
			primaryName = m.Name
			if m.UseAngleLimits {
				hasLimitAngle = true
				minDeg, maxDeg = orderedLimits(m.MinValue, m.MaxValue)
			}
		case cad.MateLimitAngle:
			hasLimitAngle = true
			minDeg, maxDeg = orderedLimits(m.Min, m.Max)
			if !hasAxis {
				// Rotation axis is perpendicular to the two face normals if they are non-collinear.
				_, nA := mateRefWorldAnchorAndAxis(m.RefA, byID)
				_, nB := mateRefWorldAnchorAndAxis(m.RefB, byID)
				cr := nA.Cross(nB)
				if cr.Len() > 1e-4 {
					ax = cr.Unit()
				}
				anchorWorld, axisWorld, hasAxis = pt, ax, true
			}
		case cad.MateLimitDistance:
			hasLimitDist = true
			minMM, maxMM = orderedLimits(m.Min, m.Max)
			slideAnchor, slideAxis, hasSlideAxis = pt, ax, true
			if m.Flip {
				slideAxis = slideAxis.Scale(-1)
			}
		case cad.MateSlot:
			hasSlot = true
			// RefA carries slot axis/center in assembly_mates_ext.go.
			sPt, sAx := mateRefWorldAnchorAndAxis(m.RefA, byID)
			slideAnchor, slideAxis, hasSlideAxis = sPt, sAx, true
			slotLen := m.SlotLength
			if slotLen <= 0 {
				slotLen = 40.0
			}
			slotHalfLenMM = 0.5 * slotLen
			if m.SlotMode == "center" || m.SlotMode == "distance" || m.SlotMode == "percent" {
				slotLocked = true
			}
		case cad.MateAngle, cad.MateDistance, cad.MateParallel, cad.MatePerpendicular,
			cad.MateTangent, cad.MateWidth, cad.MateSymmetric, cad.MateProfileCenter,
			cad.MateLinearCoupler:
			hasStatic = true
		}
	}

	if primaryName == "" {
		primaryName = fmt.Sprintf("joint_%s_to_%s", parentID, childID)
	}
	const defaultEffort = "100"
	const defaultVelocity = "1.0"

	makeRevLimit := func(loDeg, hiDeg float64) *urdfLimit {
		lo := loDeg * math.Pi / 180.0
		hi := hiDeg * math.Pi / 180.0
		if lo > hi {
			lo, hi = hi, lo
		}
		return &urdfLimit{
			Lower:    formatFloat(lo),
			Upper:    formatFloat(hi),
			Effort:   defaultEffort,
			Velocity: defaultVelocity,
		}
	}
	makePrisLimit := func(loMM, hiMM float64) *urdfLimit {
		lo := loMM * scale
		hi := hiMM * scale
		if lo > hi {
			lo, hi = hi, lo
		}
		return &urdfLimit{
			Lower:    formatFloat(lo),
			Upper:    formatFloat(hi),
			Effort:   defaultEffort,
			Velocity: defaultVelocity,
		}
	}

	switch {
	case hasLock:
		return urdfJointSpec{name: primaryName, jointType: "fixed"}
	case hasHinge:
		if hasLimitAngle {
			return urdfJointSpec{
				name:        primaryName,
				jointType:   "revolute",
				anchorWorld: anchorWorld,
				axisWorld:   axisWorld,
				limit:       makeRevLimit(minDeg, maxDeg),
			}
		}
		return urdfJointSpec{
			name:        primaryName,
			jointType:   "continuous",
			anchorWorld: anchorWorld,
			axisWorld:   axisWorld,
		}
	case hasConcentric:
		if lockRotation {
			if hasLimitDist {
				ax := axisWorld
				anc := anchorWorld
				if hasSlideAxis {
					ax, anc = slideAxis, slideAnchor
				}
				return urdfJointSpec{
					name:        primaryName,
					jointType:   "prismatic",
					anchorWorld: anc,
					axisWorld:   ax,
					limit:       makePrisLimit(minMM, maxMM),
				}
			}
			if hasCoincident || hasStatic {
				return urdfJointSpec{name: primaryName, jointType: "fixed"}
			}
			return urdfJointSpec{
				name:        primaryName,
				jointType:   "prismatic",
				anchorWorld: anchorWorld,
				axisWorld:   axisWorld,
				limit:       makePrisLimit(-1000.0, 1000.0),
			}
		}
		if hasLimitAngle {
			return urdfJointSpec{
				name:        primaryName,
				jointType:   "revolute",
				anchorWorld: anchorWorld,
				axisWorld:   axisWorld,
				limit:       makeRevLimit(minDeg, maxDeg),
			}
		}
		if hasLimitDist && !hasCoincident {
			ax := axisWorld
			anc := anchorWorld
			if hasSlideAxis {
				ax, anc = slideAxis, slideAnchor
			}
			return urdfJointSpec{
				name:        primaryName,
				jointType:   "prismatic",
				anchorWorld: anc,
				axisWorld:   ax,
				limit:       makePrisLimit(minMM, maxMM),
			}
		}
		return urdfJointSpec{
			name:        primaryName,
			jointType:   "continuous",
			anchorWorld: anchorWorld,
			axisWorld:   axisWorld,
		}
	case hasLimitAngle:
		return urdfJointSpec{
			name:        primaryName,
			jointType:   "revolute",
			anchorWorld: anchorWorld,
			axisWorld:   axisWorld,
			limit:       makeRevLimit(minDeg, maxDeg),
		}
	case hasLimitDist:
		return urdfJointSpec{
			name:        primaryName,
			jointType:   "prismatic",
			anchorWorld: slideAnchor,
			axisWorld:   slideAxis,
			limit:       makePrisLimit(minMM, maxMM),
		}
	case hasSlot:
		if slotLocked {
			return urdfJointSpec{name: primaryName, jointType: "fixed"}
		}
		return urdfJointSpec{
			name:        primaryName,
			jointType:   "prismatic",
			anchorWorld: slideAnchor,
			axisWorld:   slideAxis,
			limit:       makePrisLimit(-slotHalfLenMM, slotHalfLenMM),
		}
	default:
		return urdfJointSpec{name: primaryName, jointType: "fixed"}
	}
}

func orderedLimits(a, b float64) (float64, float64) {
	if b < a {
		return b, a
	}
	return a, b
}

func quatToRPY(q cad.Quat) (roll, pitch, yaw float64) {
	u := q.Normalize()
	x, y, z, w := u.X, u.Y, u.Z, u.W
	r01 := 2 * (x*y - w*z)
	r11 := 1 - 2*(x*x+z*z)
	r10 := 2 * (x*y + w*z)
	r00 := 1 - 2*(y*y+z*z)
	r20 := 2 * (x*z - w*y)
	r21 := 2 * (y*z + w*x)
	r22 := 1 - 2*(x*x+y*y)

	if math.Abs(r20) >= 1.0-1e-9 {
		if r20 < 0 {
			pitch = math.Pi * 0.5
		} else {
			pitch = -math.Pi * 0.5
		}
		roll = 0
		yaw = math.Atan2(-r01, r11)
		return roll, pitch, yaw
	}
	pitch = math.Asin(-r20)
	roll = math.Atan2(r21, r22)
	yaw = math.Atan2(r10, r00)
	return roll, pitch, yaw
}

func urdfOriginFromPose(p cad.Pose, scale float64) urdfOrigin {
	r, pt, y := quatToRPY(p.Rot)
	return urdfOrigin{
		XYZ: formatVec3(p.Pos.Scale(scale)),
		RPY: fmt.Sprintf("%s %s %s", formatFloat(r), formatFloat(pt), formatFloat(y)),
	}
}

func urdfOriginFromVec(v cad.Vec3) urdfOrigin {
	return urdfOrigin{
		XYZ: formatVec3(v),
		RPY: "0 0 0",
	}
}

func formatVec3(v cad.Vec3) string {
	return fmt.Sprintf("%s %s %s", formatFloat(v.X), formatFloat(v.Y), formatFloat(v.Z))
}

func formatFloat(v float64) string {
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	return strconv.FormatFloat(v, 'g', 9, 64)
}

func urdfMaterialRGBA(rc *cad.ResolvedComponent) string {
	hex := strings.TrimSpace(rc.Comp.Color)
	opacity := 1.0
	if rc.Comp.Material != "" {
		if spec, ok := cad.LookupMaterial(rc.Comp.Material); ok {
			if hex == "" {
				hex = spec.Color
			}
			if spec.Opacity > 0 && spec.Opacity <= 1 {
				opacity = spec.Opacity
			}
		}
	}
	if rc.Comp.Transparent && opacity >= 0.999 {
		opacity = 0.45
	}
	r, g, b := 0.72, 0.76, 0.81
	s := strings.TrimPrefix(hex, "#")
	if len(s) == 6 {
		if v, err := strconv.ParseUint(s, 16, 24); err == nil {
			r = float64((v>>16)&0xff) / 255.0
			g = float64((v>>8)&0xff) / 255.0
			b = float64(v&0xff) / 255.0
		}
	}
	return fmt.Sprintf("%.4f %.4f %.4f %.4f", r, g, b, opacity)
}

func exportSingleMeshGLB(name string, mesh *cad.Mesh, rc *cad.ResolvedComponent) ([]byte, error) {
	b := newGLBBuilder(GLTFExportOptions{UnitScale: 1.0})
	matIdx := b.materialForAssemblyComp(rc, 0)
	meshIdx, err := b.addMeshGroup(name, []*cad.Mesh{mesh}, []int{matIdx})
	if err != nil {
		return nil, err
	}
	nIdx := b.addNode(name, cad.IdentityPose(), meshIdx, nil)
	b.root.Scenes[0].Nodes = []int{nIdx}
	return b.build()
}

func sanitizeURDFIdentifier(raw, fallback string) string {
	var b strings.Builder
	prevUnderscore := false
	hasAlpha := false
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			hasAlpha = true
			b.WriteRune(r)
			prevUnderscore = false
		case (r >= '0' && r <= '9') || r == '-':
			b.WriteRune(r)
			prevUnderscore = false
		case r == '_' || r == '<' || r == '>' || r == '/' || r == ':' || unicode.IsSpace(r):
			if !prevUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" || !hasAlpha {
		if fallback != "" && fallback != raw {
			return sanitizeURDFIdentifier(fallback, "item")
		}
		return fallback
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "l_" + out
	}
	return out
}
