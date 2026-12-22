package exchange

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const (
	glbMagic     uint32 = 0x46546C67 // "glTF"
	glbVersion   uint32 = 2
	glbChunkJSON uint32 = 0x4E4F534A // "JSON"
	glbChunkBIN  uint32 = 0x004E4942 // "BIN\0"

	gltfCompByte   = 5120
	gltfCompUByte  = 5121
	gltfCompShort  = 5122
	gltfCompUShort = 5123
	gltfCompUInt   = 5125
	gltfCompFloat  = 5126

	gltfTargetArrayBuffer   = 34962
	gltfTargetElementBuffer = 34963
	gltfModeTriangles       = 4
)

// GLTFExportOptions controls glTF 2.0 / GLB export behavior.
type GLTFExportOptions struct {
	// UnitScale scales document coordinates (which are in mm) into output glTF coordinates.
	// Default 0 uses 1.0 (preserving mm coordinates); set 0.001 for standard glTF meters.
	UnitScale float64
	// IncludeHidden includes components marked Hidden when exporting assemblies.
	IncludeHidden bool
	// Generator overrides asset.generator (defaults to "openSolid").
	Generator string
}

// GLTFImportOptions controls glTF 2.0 / GLB import behavior.
type GLTFImportOptions struct {
	// UnitScale scales imported glTF positions and translations (default 0 uses 1.0).
	UnitScale float64
}

// GLTFMaterial represents a decoded glTF 2.0 PBR metallic-roughness material.
type GLTFMaterial struct {
	Name               string
	BaseColorFactor    [4]float64
	ColorHex           string
	MetallicFactor     float64
	RoughnessFactor    float64
	Transmission       float64
	IOR                float64
	Clearcoat          float64
	ClearcoatRoughness float64
	AlphaMode          string
}

// GLTFMeshPrimitive holds one decoded triangle mesh primitive and its material.
type GLTFMeshPrimitive struct {
	Mesh        *cad.Mesh
	Normals     []cad.Vec3
	MaterialIdx int
	Material    *GLTFMaterial
}

// GLTFNode represents a node in an imported glTF scene hierarchy.
type GLTFNode struct {
	Name       string
	Pose       cad.Pose
	Scale      cad.Vec3
	Matrix     cad.Mat4
	WorldPose  cad.Pose
	WorldMat   cad.Mat4
	Primitives []GLTFMeshPrimitive
	Children   []*GLTFNode
}

// GLTFScene holds the decoded hierarchy, materials, and meshes of a GLB file.
type GLTFScene struct {
	Generator string
	Nodes     []*GLTFNode
	AllNodes  []*GLTFNode
	Materials []GLTFMaterial
}

// WorldMeshes returns all primitive meshes transformed into world coordinates.
func (s *GLTFScene) WorldMeshes() []*cad.Mesh {
	if s == nil {
		return nil
	}
	var out []*cad.Mesh
	for _, n := range s.AllNodes {
		for _, p := range n.Primitives {
			if p.Mesh == nil || len(p.Mesh.Tris) == 0 {
				continue
			}
			out = append(out, p.Mesh.Transform(n.WorldMat))
		}
	}
	return out
}

// --- glTF 2.0 JSON wire structures ---

type gltfAsset struct {
	Version   string `json:"version"`
	Generator string `json:"generator,omitempty"`
}

type gltfScene struct {
	Name  string `json:"name,omitempty"`
	Nodes []int  `json:"nodes,omitempty"`
}

type gltfNode struct {
	Name        string       `json:"name,omitempty"`
	Children    []int        `json:"children,omitempty"`
	Mesh        *int         `json:"mesh,omitempty"`
	Translation *[3]float64  `json:"translation,omitempty"`
	Rotation    *[4]float64  `json:"rotation,omitempty"`
	Scale       *[3]float64  `json:"scale,omitempty"`
	Matrix      *[16]float64 `json:"matrix,omitempty"`
}

type gltfPrimitive struct {
	Attributes map[string]int `json:"attributes"`
	Indices    *int           `json:"indices,omitempty"`
	Material   *int           `json:"material,omitempty"`
	Mode       *int           `json:"mode,omitempty"`
}

type gltfMesh struct {
	Name       string          `json:"name,omitempty"`
	Primitives []gltfPrimitive `json:"primitives"`
}

type gltfPBR struct {
	BaseColorFactor *[4]float64 `json:"baseColorFactor,omitempty"`
	MetallicFactor  *float64    `json:"metallicFactor,omitempty"`
	RoughnessFactor *float64    `json:"roughnessFactor,omitempty"`
}

type gltfMaterial struct {
	Name                 string                  `json:"name,omitempty"`
	PBRMetallicRoughness *gltfPBR                `json:"pbrMetallicRoughness,omitempty"`
	AlphaMode            string                  `json:"alphaMode,omitempty"`
	DoubleSided          bool                    `json:"doubleSided,omitempty"`
	Extensions           *gltfMaterialExtensions `json:"extensions,omitempty"`
}

// Keep the core opacity for viewers without the optional Khronos extensions.
type gltfMaterialExtensions struct {
	Transmission *gltfTransmission `json:"KHR_materials_transmission,omitempty"`
	IOR          *gltfIOR          `json:"KHR_materials_ior,omitempty"`
	Clearcoat    *gltfClearcoat    `json:"KHR_materials_clearcoat,omitempty"`
}

type gltfTransmission struct {
	Factor float64 `json:"transmissionFactor"`
}
type gltfIOR struct {
	IOR *float64 `json:"ior,omitempty"`
}
type gltfClearcoat struct {
	Factor    float64 `json:"clearcoatFactor"`
	Roughness float64 `json:"clearcoatRoughnessFactor"`
}

type gltfAccessor struct {
	BufferView    *int      `json:"bufferView,omitempty"`
	ByteOffset    int       `json:"byteOffset,omitempty"`
	ComponentType int       `json:"componentType"`
	Count         int       `json:"count"`
	Type          string    `json:"type"`
	Min           []float64 `json:"min,omitempty"`
	Max           []float64 `json:"max,omitempty"`
}

type gltfBufferView struct {
	Buffer     int `json:"buffer"`
	ByteOffset int `json:"byteOffset,omitempty"`
	ByteLength int `json:"byteLength"`
	Target     int `json:"target,omitempty"`
}

type gltfBuffer struct {
	ByteLength int `json:"byteLength"`
}

type gltfRoot struct {
	ExtensionsUsed []string         `json:"extensionsUsed,omitempty"`
	Asset          gltfAsset        `json:"asset"`
	Scene          *int             `json:"scene,omitempty"`
	Scenes         []gltfScene      `json:"scenes,omitempty"`
	Nodes          []gltfNode       `json:"nodes,omitempty"`
	Meshes         []gltfMesh       `json:"meshes,omitempty"`
	Materials      []gltfMaterial   `json:"materials,omitempty"`
	Accessors      []gltfAccessor   `json:"accessors,omitempty"`
	BufferViews    []gltfBufferView `json:"bufferViews,omitempty"`
	Buffers        []gltfBuffer     `json:"buffers,omitempty"`
}

// --- GLB Builder ---

type primCacheKey struct {
	mesh   *cad.Mesh
	matIdx int
}

type glbBuilder struct {
	root      gltfRoot
	bin       bytes.Buffer
	matCache  map[cad.MaterialSpec]int
	primCache map[primCacheKey]gltfPrimitive
	unitScale float64
}

func newGLBBuilder(opts GLTFExportOptions) *glbBuilder {
	scale := opts.UnitScale
	if scale <= 0 || !isFiniteFloat64(scale) {
		scale = 1.0
	}
	gen := strings.TrimSpace(opts.Generator)
	if gen == "" {
		gen = "openSolid"
	}
	sceneZero := 0
	return &glbBuilder{
		root: gltfRoot{
			Asset:  gltfAsset{Version: "2.0", Generator: gen},
			Scene:  &sceneZero,
			Scenes: []gltfScene{{Name: "Scene"}},
		},
		matCache:  make(map[cad.MaterialSpec]int),
		primCache: make(map[primCacheKey]gltfPrimitive),
		unitScale: scale,
	}
}

func (b *glbBuilder) padBin4() {
	for b.bin.Len()%4 != 0 {
		b.bin.WriteByte(0)
	}
}

func (b *glbBuilder) addBufferView(data []byte, target int) int {
	b.padBin4()
	off := b.bin.Len()
	b.bin.Write(data)
	b.padBin4()
	idx := len(b.root.BufferViews)
	b.root.BufferViews = append(b.root.BufferViews, gltfBufferView{
		Buffer:     0,
		ByteOffset: off,
		ByteLength: len(data),
		Target:     target,
	})
	return idx
}

func (b *glbBuilder) addMaterial(m cad.MaterialSpec) int {
	if idx, ok := b.matCache[m]; ok {
		return idx
	}
	r, g, bl := hexToLinearRGB(m.Color)
	mat := gltfMaterial{
		Name: m.Name,
		PBRMetallicRoughness: &gltfPBR{
			BaseColorFactor: &[4]float64{r, g, bl, m.Opacity},
			MetallicFactor:  &m.Metalness,
			RoughnessFactor: &m.Roughness,
		},
	}
	if m.Opacity < 0.999 {
		mat.AlphaMode = "BLEND"
	}
	use := func(name string) *gltfMaterialExtensions {
		if !slices.Contains(b.root.ExtensionsUsed, name) {
			b.root.ExtensionsUsed = append(b.root.ExtensionsUsed, name)
		}
		if mat.Extensions == nil {
			mat.Extensions = &gltfMaterialExtensions{}
		}
		return mat.Extensions
	}
	if m.Transmission > 0 {
		use("KHR_materials_transmission").Transmission = &gltfTransmission{m.Transmission}
	}
	if m.IOR > 0 {
		use("KHR_materials_ior").IOR = &gltfIOR{&m.IOR}
	}
	if m.Clearcoat > 0 {
		use("KHR_materials_clearcoat").Clearcoat = &gltfClearcoat{m.Clearcoat, 0.6 * m.Roughness}
	}
	idx := len(b.root.Materials)
	b.root.Materials = append(b.root.Materials, mat)
	b.matCache[m] = idx
	return idx
}

func (b *glbBuilder) addPrimitiveFromMesh(mesh *cad.Mesh, matIdx int) (gltfPrimitive, error) {
	if mesh == nil || len(mesh.Tris) == 0 || len(mesh.Verts) == 0 {
		return gltfPrimitive{}, fmt.Errorf("网格为空")
	}
	ck := primCacheKey{mesh: mesh, matIdx: matIdx}
	if cached, ok := b.primCache[ck]; ok {
		return cached, nil
	}
	src := mesh
	if len(src.FaceIDs) != len(src.Tris) {
		src = mesh.Clone()
		src.EnsureTopology("gltf")
	}

	type vfKey struct {
		v   int
		fid cad.TopoID
	}
	// Area-weighted normal per (vertex, faceID) so curved faces shade smoothly
	// and sharp face boundaries retain crisp creases.
	vfNorm := make(map[vfKey]cad.Vec3, len(src.Tris)*2)
	for ti, t := range src.Tris {
		if t[0] < 0 || t[0] >= len(src.Verts) || t[1] < 0 || t[1] >= len(src.Verts) || t[2] < 0 || t[2] >= len(src.Verts) {
			return gltfPrimitive{}, fmt.Errorf("三角面 %d 顶点索引越界", ti)
		}
		fid := src.FaceIDs[ti]
		p, q, r := src.Verts[t[0]], src.Verts[t[1]], src.Verts[t[2]]
		wn := q.Sub(p).Cross(r.Sub(p))
		for k := 0; k < 3; k++ {
			key := vfKey{t[k], fid}
			vfNorm[key] = vfNorm[key].Add(wn)
		}
	}

	vertIndex := make(map[vfKey]int, len(vfNorm))
	var positions []float32
	var normals []float32
	var indices []uint32

	minPos := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	maxPos := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}

	for ti, t := range src.Tris {
		fid := src.FaceIDs[ti]
		for k := 0; k < 3; k++ {
			vi := t[k]
			key := vfKey{vi, fid}
			outIdx, exists := vertIndex[key]
			if !exists {
				outIdx = len(positions) / 3
				vertIndex[key] = outIdx

				v := src.Verts[vi].Scale(b.unitScale)
				px, py, pz := float32(v.X), float32(v.Y), float32(v.Z)
				positions = append(positions, px, py, pz)
				if float64(px) < minPos[0] {
					minPos[0] = float64(px)
				}
				if float64(py) < minPos[1] {
					minPos[1] = float64(py)
				}
				if float64(pz) < minPos[2] {
					minPos[2] = float64(pz)
				}
				if float64(px) > maxPos[0] {
					maxPos[0] = float64(px)
				}
				if float64(py) > maxPos[1] {
					maxPos[1] = float64(py)
				}
				if float64(pz) > maxPos[2] {
					maxPos[2] = float64(pz)
				}

				n := vfNorm[key].Unit()
				if n.Len() < 0.5 {
					n = cad.V3(0, 0, 1)
				}
				normals = append(normals, float32(n.X), float32(n.Y), float32(n.Z))
			}
			indices = append(indices, uint32(outIdx))
		}
	}

	vertCount := len(positions) / 3
	posBytes := make([]byte, len(positions)*4)
	for i, f := range positions {
		binary.LittleEndian.PutUint32(posBytes[i*4:], math.Float32bits(f))
	}
	normBytes := make([]byte, len(normals)*4)
	for i, f := range normals {
		binary.LittleEndian.PutUint32(normBytes[i*4:], math.Float32bits(f))
	}

	var idxBytes []byte
	idxComp := gltfCompUShort
	if vertCount >= 65535 {
		idxComp = gltfCompUInt
		idxBytes = make([]byte, len(indices)*4)
		for i, v := range indices {
			binary.LittleEndian.PutUint32(idxBytes[i*4:], v)
		}
	} else {
		idxBytes = make([]byte, len(indices)*2)
		for i, v := range indices {
			binary.LittleEndian.PutUint16(idxBytes[i*2:], uint16(v))
		}
	}

	posBV := b.addBufferView(posBytes, gltfTargetArrayBuffer)
	normBV := b.addBufferView(normBytes, gltfTargetArrayBuffer)
	idxBV := b.addBufferView(idxBytes, gltfTargetElementBuffer)

	posAcc := len(b.root.Accessors)
	b.root.Accessors = append(b.root.Accessors, gltfAccessor{
		BufferView:    &posBV,
		ComponentType: gltfCompFloat,
		Count:         vertCount,
		Type:          "VEC3",
		Min:           []float64{minPos[0], minPos[1], minPos[2]},
		Max:           []float64{maxPos[0], maxPos[1], maxPos[2]},
	})
	normAcc := len(b.root.Accessors)
	b.root.Accessors = append(b.root.Accessors, gltfAccessor{
		BufferView:    &normBV,
		ComponentType: gltfCompFloat,
		Count:         vertCount,
		Type:          "VEC3",
	})
	idxAcc := len(b.root.Accessors)
	b.root.Accessors = append(b.root.Accessors, gltfAccessor{
		BufferView:    &idxBV,
		ComponentType: idxComp,
		Count:         len(indices),
		Type:          "SCALAR",
	})

	mode := gltfModeTriangles
	prim := gltfPrimitive{
		Attributes: map[string]int{
			"POSITION": posAcc,
			"NORMAL":   normAcc,
		},
		Indices: &idxAcc,
		Mode:    &mode,
	}
	if matIdx >= 0 {
		m := matIdx
		prim.Material = &m
	}
	b.primCache[ck] = prim
	return prim, nil
}

func (b *glbBuilder) addMeshGroup(name string, meshes []*cad.Mesh, matIndices []int) (int, error) {
	if len(meshes) == 1 && meshes[0] != nil {
		// Cache single-body mesh only when material matches; multiple parts with same
		// mesh and different materials share geometry via a key or separate mesh wrapper.
		_ = name
	}
	var prims []gltfPrimitive
	for i, m := range meshes {
		if m == nil || len(m.Tris) == 0 {
			continue
		}
		matIdx := -1
		if i < len(matIndices) {
			matIdx = matIndices[i]
		}
		prim, err := b.addPrimitiveFromMesh(m, matIdx)
		if err != nil {
			return -1, err
		}
		prims = append(prims, prim)
	}
	if len(prims) == 0 {
		return -1, nil
	}
	idx := len(b.root.Meshes)
	b.root.Meshes = append(b.root.Meshes, gltfMesh{
		Name:       name,
		Primitives: prims,
	})
	return idx, nil
}

func (b *glbBuilder) addNode(name string, pose cad.Pose, meshIdx int, children []int) int {
	p := pose.Normalized()
	node := gltfNode{
		Name:     name,
		Children: children,
	}
	if meshIdx >= 0 {
		m := meshIdx
		node.Mesh = &m
	}
	t := [3]float64{p.Pos.X * b.unitScale, p.Pos.Y * b.unitScale, p.Pos.Z * b.unitScale}
	if math.Abs(t[0]) > 1e-12 || math.Abs(t[1]) > 1e-12 || math.Abs(t[2]) > 1e-12 {
		node.Translation = &t
	}
	q := p.Rot
	if math.Abs(q.X) > 1e-12 || math.Abs(q.Y) > 1e-12 || math.Abs(q.Z) > 1e-12 || math.Abs(q.W-1) > 1e-12 {
		rot := [4]float64{q.X, q.Y, q.Z, q.W}
		node.Rotation = &rot
	}
	idx := len(b.root.Nodes)
	b.root.Nodes = append(b.root.Nodes, node)
	return idx
}

func (b *glbBuilder) build() ([]byte, error) {
	b.padBin4()
	if b.bin.Len() > 0 {
		b.root.Buffers = []gltfBuffer{{ByteLength: b.bin.Len()}}
	}
	jsonBytes, err := json.Marshal(b.root)
	if err != nil {
		return nil, err
	}
	for len(jsonBytes)%4 != 0 {
		jsonBytes = append(jsonBytes, ' ')
	}

	totalLen := 12 + 8 + len(jsonBytes)
	hasBin := b.bin.Len() > 0
	if hasBin {
		totalLen += 8 + b.bin.Len()
	}

	var out bytes.Buffer
	out.Grow(totalLen)
	_ = binary.Write(&out, binary.LittleEndian, [3]uint32{glbMagic, glbVersion, uint32(totalLen)})
	_ = binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(len(jsonBytes)), glbChunkJSON})
	out.Write(jsonBytes)
	if hasBin {
		_ = binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(b.bin.Len()), glbChunkBIN})
		out.Write(b.bin.Bytes())
	}
	return out.Bytes(), nil
}

// ExportDocumentGLB exports a cad.Document (rebuilding if build is nil) as binary GLB v2.
func ExportDocumentGLB(doc *cad.Document, build *cad.BuildResult, opts ...GLTFExportOptions) ([]byte, error) {
	if doc == nil {
		return nil, fmt.Errorf("缺少零件文档")
	}
	if build == nil {
		build = doc.Rebuild()
	}
	if len(build.Bodies) == 0 {
		return nil, fmt.Errorf("零件没有可导出的实体几何")
	}
	var opt GLTFExportOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	b := newGLBBuilder(opt)

	var childNodes []int
	for i, body := range build.Bodies {
		if body == nil || len(body.Tris) == 0 {
			continue
		}
		bodyID := fmt.Sprintf("body%d", i+1)
		matIdx := b.materialForPartBody(doc, bodyID)
		meshIdx, err := b.addMeshGroup(bodyID, []*cad.Mesh{body}, []int{matIdx})
		if err != nil {
			return nil, err
		}
		if meshIdx >= 0 {
			nIdx := b.addNode(bodyID, cad.IdentityPose(), meshIdx, nil)
			childNodes = append(childNodes, nIdx)
		}
	}
	if len(childNodes) == 0 {
		return nil, fmt.Errorf("零件没有可导出的有效三角网格")
	}

	title := strings.TrimSpace(doc.Title)
	if title == "" {
		title = "Part"
	}
	rootIdx := b.addNode(title, cad.IdentityPose(), -1, childNodes)
	b.root.Scenes[0].Nodes = []int{rootIdx}
	return b.build()
}

// WriteDocumentGLB writes a cad.Document as binary GLB v2 to w.
func WriteDocumentGLB(w io.Writer, doc *cad.Document, build *cad.BuildResult, opts ...GLTFExportOptions) error {
	if w == nil {
		return fmt.Errorf("缺少输出写入目标")
	}
	data, err := ExportDocumentGLB(doc, build, opts...)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// ExportAssemblyGLB exports a cad.AssemblyDoc (rebuilding if res is nil) as binary GLB v2,
// preserving sub-assembly node hierarchy, rigid transforms, and PBR component materials/colors.
func ExportAssemblyGLB(asm *cad.AssemblyDoc, res *cad.AssemblyBuildResult, opts ...GLTFExportOptions) ([]byte, error) {
	if asm == nil {
		return nil, fmt.Errorf("缺少装配体文档")
	}
	if res == nil {
		res = asm.Rebuild(nil)
	}
	var opt GLTFExportOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	b := newGLBBuilder(opt)

	var buildSubtree func(rc *cad.ResolvedComponent, prefix string) (int, bool, error)
	buildSubtree = func(rc *cad.ResolvedComponent, prefix string) (int, bool, error) {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
			return -1, false, nil
		}
		if !opt.IncludeHidden && rc.Comp.Hidden {
			return -1, false, nil
		}
		fullID := prefix + rc.Comp.ID
		name := strings.TrimSpace(rc.Comp.Name)
		if name == "" {
			name = rc.Comp.ID
		}

		if rc.SubBuild != nil {
			var kids []int
			for _, child := range rc.SubBuild.Roots {
				kidIdx, ok, err := buildSubtree(child, fullID+"/")
				if err != nil {
					return -1, false, err
				}
				if ok {
					kids = append(kids, kidIdx)
				}
			}
			if len(kids) == 0 {
				return -1, false, nil
			}
			nIdx := b.addNode(name, rc.Comp.Pose, -1, kids)
			return nIdx, true, nil
		}

		// Leaf component: prefer resolved leaf from res.ByID (reflects assembly cuts & inherited styles).
		leaf := rc
		if res.ByID != nil {
			if found := res.ByID[fullID]; found != nil {
				leaf = found
			}
		}
		if !opt.IncludeHidden && leaf.Comp != nil && leaf.Comp.Hidden {
			return -1, false, nil
		}
		meshes := leaf.LocalMeshes
		if len(meshes) == 0 {
			return -1, false, nil
		}
		matIndices := make([]int, len(meshes))
		for bi := range meshes {
			matIndices[bi] = b.materialForAssemblyComp(leaf, bi)
		}
		meshIdx, err := b.addMeshGroup(name, meshes, matIndices)
		if err != nil {
			return -1, false, err
		}
		if meshIdx < 0 {
			return -1, false, nil
		}
		// Use rc.Comp.Pose (local to parent sub-assembly or assembly root).
		nIdx := b.addNode(name, rc.Comp.Pose, meshIdx, nil)
		return nIdx, true, nil
	}

	var topNodes []int
	for _, rc := range res.Roots {
		idx, ok, err := buildSubtree(rc, "")
		if err != nil {
			return nil, err
		}
		if ok {
			topNodes = append(topNodes, idx)
		}
	}
	if len(topNodes) == 0 {
		return nil, fmt.Errorf("装配体没有可导出的几何节点")
	}

	asmName := strings.TrimSpace(asm.Title)
	if asmName == "" {
		asmName = "Assembly"
	}
	rootIdx := b.addNode(asmName, cad.IdentityPose(), -1, topNodes)
	b.root.Scenes[0].Nodes = []int{rootIdx}
	return b.build()
}

// WriteAssemblyGLB writes a cad.AssemblyDoc as binary GLB v2 to w.
func WriteAssemblyGLB(w io.Writer, asm *cad.AssemblyDoc, res *cad.AssemblyBuildResult, opts ...GLTFExportOptions) error {
	if w == nil {
		return fmt.Errorf("缺少输出写入目标")
	}
	data, err := ExportAssemblyGLB(asm, res, opts...)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func (b *glbBuilder) materialForPartBody(doc *cad.Document, bodyID string) int {
	if spec, ok := doc.MaterialForBody(bodyID); ok {
		return b.addMaterial(spec)
	}
	return b.addMaterial(defaultGLBMaterial("default"))
}

func defaultGLBMaterial(name string) cad.MaterialSpec {
	return cad.MaterialSpec{Name: name, Color: "#b7c3cf", Metalness: 0.35, Roughness: 0.45, Opacity: 1}
}

func (b *glbBuilder) materialForAssemblyComp(rc *cad.ResolvedComponent, index int) int {
	c := rc.Comp
	m, ok := cad.ExactMaterial(strings.TrimSpace(c.Material))
	if !ok {
		m, ok = rc.BodyFinish(index)
	}
	if !ok {
		m = defaultGLBMaterial(strings.TrimSpace(c.Material))
		if m.Name == "" {
			m.Name = c.PartName
		}
	}
	if color := strings.TrimSpace(c.Color); color != "" {
		m.Color = color
	}
	if c.Transparent {
		m.Opacity = min(m.Opacity, 0.35)
	}
	return b.addMaterial(m)
}

// --- GLB Importer ---

// ReadGLB reads binary GLB v2 from r and decodes it into a GLTFScene.
func ReadGLB(r io.Reader, opts ...GLTFImportOptions) (*GLTFScene, error) {
	if r == nil {
		return nil, fmt.Errorf("缺少输入读取器")
	}
	data, err := io.ReadAll(io.LimitReader(r, fileLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > fileLimit {
		return nil, fmt.Errorf("GLB 文件超过 %d MiB 限制", fileLimit>>20)
	}
	return ImportGLB(data, opts...)
}

// ImportGLB decodes a binary GLB v2 payload into nodes, rigid transforms, materials, and meshes.
func ImportGLB(data []byte, opts ...GLTFImportOptions) (*GLTFScene, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("GLB 数据长度不足")
	}
	magic := binary.LittleEndian.Uint32(data[0:4])
	if magic != glbMagic {
		return nil, fmt.Errorf("无效的 GLB 魔数 0x%08x", magic)
	}
	version := binary.LittleEndian.Uint32(data[4:8])
	if version != glbVersion {
		return nil, fmt.Errorf("不支持的 GLB 版本 %d", version)
	}
	totalLen := binary.LittleEndian.Uint32(data[8:12])
	if int(totalLen) > len(data) || totalLen < 12 {
		return nil, fmt.Errorf("GLB 声明长度 %d 与实际数据长度 %d 不匹配", totalLen, len(data))
	}

	var jsonChunk, binChunk []byte
	off := 12
	for off < int(totalLen) {
		if off+8 > int(totalLen) {
			return nil, fmt.Errorf("GLB 块头被截断")
		}
		chunkLen := int(binary.LittleEndian.Uint32(data[off : off+4]))
		chunkType := binary.LittleEndian.Uint32(data[off+4 : off+8])
		off += 8
		if chunkLen < 0 || off+chunkLen > int(totalLen) {
			return nil, fmt.Errorf("GLB 块长度越界")
		}
		payload := data[off : off+chunkLen]
		off += chunkLen
		switch chunkType {
		case glbChunkJSON:
			if jsonChunk == nil {
				jsonChunk = payload
			}
		case glbChunkBIN:
			if binChunk == nil {
				binChunk = payload
			}
		}
	}
	if len(jsonChunk) == 0 {
		return nil, fmt.Errorf("GLB 缺少 JSON 块")
	}

	var root gltfRoot
	if err := json.Unmarshal(jsonChunk, &root); err != nil {
		return nil, fmt.Errorf("解析 GLB JSON 失败: %w", err)
	}
	if !strings.HasPrefix(root.Asset.Version, "2.") {
		return nil, fmt.Errorf("不支持的 glTF 资产版本 %q", root.Asset.Version)
	}

	var opt GLTFImportOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	scale := opt.UnitScale
	if scale <= 0 || !isFiniteFloat64(scale) {
		scale = 1.0
	}

	scene := &GLTFScene{
		Generator: root.Asset.Generator,
		Materials: make([]GLTFMaterial, len(root.Materials)),
	}
	for i, gm := range root.Materials {
		mat := GLTFMaterial{
			Name:            gm.Name,
			BaseColorFactor: [4]float64{1, 1, 1, 1},
			MetallicFactor:  1.0,
			RoughnessFactor: 1.0,
			AlphaMode:       gm.AlphaMode,
			IOR:             1.5,
		}
		if ext := gm.Extensions; ext != nil {
			if ext.Transmission != nil {
				mat.Transmission = ext.Transmission.Factor
			}
			if ext.IOR != nil && ext.IOR.IOR != nil {
				mat.IOR = *ext.IOR.IOR
			}
			if ext.Clearcoat != nil {
				mat.Clearcoat, mat.ClearcoatRoughness = ext.Clearcoat.Factor, ext.Clearcoat.Roughness
			}
		}
		if mat.AlphaMode == "" {
			mat.AlphaMode = "OPAQUE"
		}
		if gm.PBRMetallicRoughness != nil {
			pbr := gm.PBRMetallicRoughness
			if pbr.BaseColorFactor != nil {
				mat.BaseColorFactor = *pbr.BaseColorFactor
			}
			if pbr.MetallicFactor != nil {
				mat.MetallicFactor = *pbr.MetallicFactor
			}
			if pbr.RoughnessFactor != nil {
				mat.RoughnessFactor = *pbr.RoughnessFactor
			}
		}
		mat.ColorHex = linearRGBToHex(mat.BaseColorFactor[0], mat.BaseColorFactor[1], mat.BaseColorFactor[2])
		scene.Materials[i] = mat
	}

	// Decode all glTF meshes once.
	decodedMeshes := make([][]GLTFMeshPrimitive, len(root.Meshes))
	for mi, gm := range root.Meshes {
		prims := make([]GLTFMeshPrimitive, 0, len(gm.Primitives))
		for pi, gp := range gm.Primitives {
			prim, err := decodeGLTFPrimitive(&root, binChunk, gp, scene.Materials, scale)
			if err != nil {
				return nil, fmt.Errorf("网格 %d 图元 %d 解码失败: %w", mi, pi, err)
			}
			prims = append(prims, prim)
		}
		decodedMeshes[mi] = prims
	}

	// Build scene node hierarchy with cycle detection.
	var rootNodeIndices []int
	if len(root.Scenes) > 0 {
		sIdx := 0
		if root.Scene != nil {
			sIdx = *root.Scene
		}
		if sIdx < 0 || sIdx >= len(root.Scenes) {
			return nil, fmt.Errorf("无效的场景索引 %d", sIdx)
		}
		rootNodeIndices = root.Scenes[sIdx].Nodes
	} else if len(root.Nodes) > 0 {
		hasParent := make([]bool, len(root.Nodes))
		for _, n := range root.Nodes {
			for _, c := range n.Children {
				if c >= 0 && c < len(root.Nodes) {
					hasParent[c] = true
				}
			}
		}
		for i, hp := range hasParent {
			if !hp {
				rootNodeIndices = append(rootNodeIndices, i)
			}
		}
	}

	visiting := make([]bool, len(root.Nodes))
	visited := make([]bool, len(root.Nodes))
	var visitNode func(idx int, parentPose cad.Pose, parentMat cad.Mat4) (*GLTFNode, error)
	visitNode = func(idx int, parentPose cad.Pose, parentMat cad.Mat4) (*GLTFNode, error) {
		if idx < 0 || idx >= len(root.Nodes) {
			return nil, fmt.Errorf("节点索引 %d 越界", idx)
		}
		if visiting[idx] {
			return nil, fmt.Errorf("glTF 节点层级存在循环引用 (节点 %d)", idx)
		}
		if visited[idx] {
			return nil, fmt.Errorf("glTF 节点 %d 被多个父节点引用", idx)
		}
		visiting[idx] = true
		defer func() {
			visiting[idx] = false
			visited[idx] = true
		}()

		gn := root.Nodes[idx]
		pose, nodeScale, localMat, err := parseGLTFNodeTransform(gn, scale)
		if err != nil {
			return nil, fmt.Errorf("节点 %q 变换无效: %w", gn.Name, err)
		}
		worldPose := parentPose.Mul(pose)
		worldMat := parentMat.Mul(localMat)

		node := &GLTFNode{
			Name:      gn.Name,
			Pose:      pose,
			Scale:     nodeScale,
			Matrix:    localMat,
			WorldPose: worldPose,
			WorldMat:  worldMat,
		}
		if gn.Mesh != nil {
			mIdx := *gn.Mesh
			if mIdx < 0 || mIdx >= len(decodedMeshes) {
				return nil, fmt.Errorf("节点 %q 引用不存在的网格 %d", gn.Name, mIdx)
			}
			for _, p := range decodedMeshes[mIdx] {
				cp := GLTFMeshPrimitive{
					Mesh:        p.Mesh.Clone(),
					Normals:     append([]cad.Vec3{}, p.Normals...),
					MaterialIdx: p.MaterialIdx,
					Material:    p.Material,
				}
				node.Primitives = append(node.Primitives, cp)
			}
		}
		scene.AllNodes = append(scene.AllNodes, node)
		for _, ci := range gn.Children {
			child, err := visitNode(ci, worldPose, worldMat)
			if err != nil {
				return nil, err
			}
			node.Children = append(node.Children, child)
		}
		return node, nil
	}

	for _, ri := range rootNodeIndices {
		n, err := visitNode(ri, cad.IdentityPose(), cad.Identity4())
		if err != nil {
			return nil, err
		}
		scene.Nodes = append(scene.Nodes, n)
	}
	return scene, nil
}

func parseGLTFNodeTransform(gn gltfNode, scale float64) (cad.Pose, cad.Vec3, cad.Mat4, error) {
	if gn.Matrix != nil {
		var m cad.Mat4
		m.M = *gn.Matrix
		for i, v := range m.M {
			if !isFiniteFloat64(v) {
				return cad.Pose{}, cad.Vec3{}, cad.Mat4{}, fmt.Errorf("矩阵元素 %d 非有限值", i)
			}
		}
		m.M[12] *= scale
		m.M[13] *= scale
		m.M[14] *= scale
		sx := cad.V3(m.M[0], m.M[1], m.M[2]).Len()
		sy := cad.V3(m.M[4], m.M[5], m.M[6]).Len()
		sz := cad.V3(m.M[8], m.M[9], m.M[10]).Len()
		var rotMat cad.Mat4 = m
		if sx > 1e-12 && sy > 1e-12 && sz > 1e-12 {
			for r := 0; r < 3; r++ {
				rotMat.M[r] /= sx
				rotMat.M[4+r] /= sy
				rotMat.M[8+r] /= sz
			}
		}
		pose := cad.PoseFromMat4(rotMat)
		return pose, cad.V3(sx, sy, sz), m, nil
	}

	pos := cad.Vec3{}
	if gn.Translation != nil {
		pos = cad.V3(gn.Translation[0]*scale, gn.Translation[1]*scale, gn.Translation[2]*scale)
		if !isFiniteFloat64(pos.X) || !isFiniteFloat64(pos.Y) || !isFiniteFloat64(pos.Z) {
			return cad.Pose{}, cad.Vec3{}, cad.Mat4{}, fmt.Errorf("平移包含非有限值")
		}
	}
	rot := cad.IdentityQuat()
	if gn.Rotation != nil {
		rot = cad.Quat{X: gn.Rotation[0], Y: gn.Rotation[1], Z: gn.Rotation[2], W: gn.Rotation[3]}
		if !isFiniteFloat64(rot.X) || !isFiniteFloat64(rot.Y) || !isFiniteFloat64(rot.Z) || !isFiniteFloat64(rot.W) {
			return cad.Pose{}, cad.Vec3{}, cad.Mat4{}, fmt.Errorf("旋转四元数包含非有限值")
		}
		rot = rot.Normalize()
	}
	nodeScale := cad.V3(1, 1, 1)
	if gn.Scale != nil {
		nodeScale = cad.V3(gn.Scale[0], gn.Scale[1], gn.Scale[2])
		if !isFiniteFloat64(nodeScale.X) || !isFiniteFloat64(nodeScale.Y) || !isFiniteFloat64(nodeScale.Z) {
			return cad.Pose{}, cad.Vec3{}, cad.Mat4{}, fmt.Errorf("缩放包含非有限值")
		}
	}
	pose := cad.Pose{Pos: pos, Rot: rot}
	localMat := pose.ToMat4().Mul(cad.Scale4(nodeScale))
	return pose, nodeScale, localMat, nil
}

func decodeGLTFPrimitive(root *gltfRoot, bin []byte, gp gltfPrimitive, mats []GLTFMaterial, scale float64) (GLTFMeshPrimitive, error) {
	if gp.Mode != nil && *gp.Mode != gltfModeTriangles {
		return GLTFMeshPrimitive{}, fmt.Errorf("仅支持 TRIANGLES 图元模式 (got %d)", *gp.Mode)
	}
	posAccIdx, ok := gp.Attributes["POSITION"]
	if !ok {
		return GLTFMeshPrimitive{}, fmt.Errorf("图元缺少 POSITION 属性")
	}
	verts, err := readAccessorVec3(root, bin, posAccIdx, scale)
	if err != nil {
		return GLTFMeshPrimitive{}, fmt.Errorf("POSITION: %w", err)
	}

	var normals []cad.Vec3
	if normAccIdx, hasNorm := gp.Attributes["NORMAL"]; hasNorm {
		normals, err = readAccessorVec3(root, bin, normAccIdx, 1.0)
		if err != nil {
			return GLTFMeshPrimitive{}, fmt.Errorf("NORMAL: %w", err)
		}
		if len(normals) != len(verts) {
			return GLTFMeshPrimitive{}, fmt.Errorf("NORMAL 数量 %d 与 POSITION 数量 %d 不匹配", len(normals), len(verts))
		}
	}

	var indices []int
	if gp.Indices != nil {
		indices, err = readAccessorIndices(root, bin, *gp.Indices)
		if err != nil {
			return GLTFMeshPrimitive{}, fmt.Errorf("INDICES: %w", err)
		}
	} else {
		indices = make([]int, len(verts))
		for i := range indices {
			indices[i] = i
		}
	}
	if len(indices)%3 != 0 || len(indices) == 0 {
		return GLTFMeshPrimitive{}, fmt.Errorf("三角面索引数量 %d 无效", len(indices))
	}

	tris := make([]cad.Tri, 0, len(indices)/3)
	for i := 0; i < len(indices); i += 3 {
		a, b, c := indices[i], indices[i+1], indices[i+2]
		if a < 0 || a >= len(verts) || b < 0 || b >= len(verts) || c < 0 || c >= len(verts) {
			return GLTFMeshPrimitive{}, fmt.Errorf("三角面索引 (%d,%d,%d) 超出顶点数 %d", a, b, c, len(verts))
		}
		tris = append(tris, cad.Tri{a, b, c})
	}

	mesh := &cad.Mesh{Verts: verts, Tris: tris}
	if len(normals) == 0 {
		normals = mesh.SmoothNormals()
	}

	matIdx := -1
	var matPtr *GLTFMaterial
	if gp.Material != nil {
		matIdx = *gp.Material
		if matIdx < 0 || matIdx >= len(mats) {
			return GLTFMeshPrimitive{}, fmt.Errorf("材质索引 %d 越界", matIdx)
		}
		m := mats[matIdx]
		matPtr = &m
	}

	return GLTFMeshPrimitive{
		Mesh:        mesh,
		Normals:     normals,
		MaterialIdx: matIdx,
		Material:    matPtr,
	}, nil
}

func accessorBytes(root *gltfRoot, bin []byte, accIdx int, wantType string, elemSize int) (gltfAccessor, []byte, error) {
	if accIdx < 0 || accIdx >= len(root.Accessors) {
		return gltfAccessor{}, nil, fmt.Errorf("accessor 索引 %d 越界", accIdx)
	}
	acc := root.Accessors[accIdx]
	if acc.Type != wantType {
		return gltfAccessor{}, nil, fmt.Errorf("期望 accessor 类型 %s，实际为 %s", wantType, acc.Type)
	}
	if acc.BufferView == nil {
		return gltfAccessor{}, nil, fmt.Errorf("缺少 bufferView")
	}
	bvIdx := *acc.BufferView
	if bvIdx < 0 || bvIdx >= len(root.BufferViews) {
		return gltfAccessor{}, nil, fmt.Errorf("bufferView 索引 %d 越界", bvIdx)
	}
	bv := root.BufferViews[bvIdx]
	start := bv.ByteOffset + acc.ByteOffset
	need := acc.Count * elemSize
	if start < 0 || need < 0 || start+need > len(bin) || acc.ByteOffset+need > bv.ByteLength {
		return gltfAccessor{}, nil, fmt.Errorf("accessor 数据范围越界")
	}
	return acc, bin[start : start+need], nil
}

func readAccessorVec3(root *gltfRoot, bin []byte, accIdx int, scale float64) ([]cad.Vec3, error) {
	if accIdx < 0 || accIdx >= len(root.Accessors) {
		return nil, fmt.Errorf("accessor 索引 %d 越界", accIdx)
	}
	if root.Accessors[accIdx].ComponentType != gltfCompFloat {
		return nil, fmt.Errorf("VEC3 属性必须为 FLOAT (5126)，实际为 %d", root.Accessors[accIdx].ComponentType)
	}
	acc, raw, err := accessorBytes(root, bin, accIdx, "VEC3", 12)
	if err != nil {
		return nil, err
	}
	out := make([]cad.Vec3, acc.Count)
	for i := 0; i < acc.Count; i++ {
		off := i * 12
		x := float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[off:]))) * scale
		y := float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[off+4:]))) * scale
		z := float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[off+8:]))) * scale
		if !isFiniteFloat64(x) || !isFiniteFloat64(y) || !isFiniteFloat64(z) {
			return nil, fmt.Errorf("VEC3 顶点 %d 包含非有限值", i)
		}
		out[i] = cad.V3(x, y, z)
	}
	return out, nil
}

func readAccessorIndices(root *gltfRoot, bin []byte, accIdx int) ([]int, error) {
	if accIdx < 0 || accIdx >= len(root.Accessors) {
		return nil, fmt.Errorf("accessor 索引 %d 越界", accIdx)
	}
	comp := root.Accessors[accIdx].ComponentType
	var elemSize int
	switch comp {
	case gltfCompUByte:
		elemSize = 1
	case gltfCompUShort:
		elemSize = 2
	case gltfCompUInt:
		elemSize = 4
	default:
		return nil, fmt.Errorf("不支持的索引分量类型 %d", comp)
	}
	acc, raw, err := accessorBytes(root, bin, accIdx, "SCALAR", elemSize)
	if err != nil {
		return nil, err
	}
	out := make([]int, acc.Count)
	for i := 0; i < acc.Count; i++ {
		switch comp {
		case gltfCompUByte:
			out[i] = int(raw[i])
		case gltfCompUShort:
			out[i] = int(binary.LittleEndian.Uint16(raw[i*2:]))
		case gltfCompUInt:
			out[i] = int(binary.LittleEndian.Uint32(raw[i*4:]))
		}
	}
	return out, nil
}

// --- Color conversion helpers ---

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func srgbToLinear(c float64) float64 {
	c = clamp01(c)
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func linearToSRGB(c float64) float64 {
	c = clamp01(c)
	if c <= 0.0031308 {
		return c * 12.92
	}
	return 1.055*math.Pow(c, 1.0/2.4) - 0.055
}

func hexToLinearRGB(hex string) (float64, float64, float64) {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(s) != 6 {
		return srgbToLinear(0.72), srgbToLinear(0.76), srgbToLinear(0.81)
	}
	v, err := strconv.ParseUint(s, 16, 24)
	if err != nil {
		return srgbToLinear(0.72), srgbToLinear(0.76), srgbToLinear(0.81)
	}
	r := float64((v>>16)&0xff) / 255.0
	g := float64((v>>8)&0xff) / 255.0
	b := float64(v&0xff) / 255.0
	return srgbToLinear(r), srgbToLinear(g), srgbToLinear(b)
}

func linearRGBToHex(r, g, b float64) string {
	ri := uint8(math.Round(linearToSRGB(r) * 255.0))
	gi := uint8(math.Round(linearToSRGB(g) * 255.0))
	bi := uint8(math.Round(linearToSRGB(b) * 255.0))
	return fmt.Sprintf("#%02x%02x%02x", ri, gi, bi)
}
