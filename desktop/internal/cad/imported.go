package cad

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math"
)

// ExactMetrics is measured on the analytic B-Rep by OCCT. Counts describe the
// source shape, independent of the deflection used to draw it.
type ExactMetrics struct {
	Volume    float64 `json:"volume"`
	Area      float64 `json:"area"`
	Solids    uint32  `json:"solids"`
	Shells    uint32  `json:"shells"`
	Faces     uint32  `json:"faces"`
	Edges     uint32  `json:"edges"`
	Vertices  uint32  `json:"vertices"`
	Planes    uint32  `json:"planes"`
	Cylinders uint32  `json:"cylinders"`
}

func ReadExactMetrics(r io.Reader) (ExactMetrics, error) {
	var m ExactMetrics
	if err := binary.Read(r, binary.LittleEndian, &m); err != nil {
		return m, err
	}
	if !finiteLength(m.Volume) || !finiteLength(m.Area) || m.Volume <= 0 || m.Area <= 0 || m.Solids < 1 || m.Faces < 1 || m.Faces > 200000 || m.Planes > m.Faces || m.Cylinders > m.Faces-m.Planes {
		return m, fmt.Errorf("无效的精确实体测量结果")
	}
	return m, nil
}

func finiteLength(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// ImportedBody is a read-only base feature. Archive carries the original OCCT
// B-Rep plus a disposable display cache so a .osd remains viewable offline.
// No path is followed and no native program is executed on document open.
type ImportedBody struct {
	Name    string `json:"name"`
	Format  string `json:"format"`
	Archive []byte `json:"archive"`
	SHA256  string `json:"sha256"`
}

func NewImportedBody(name, format string, data []byte) (*ImportedBody, error) {
	b := &ImportedBody{Name: name, Format: format, Archive: data, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	if _, _, _, err := b.decode(false); err != nil {
		return nil, err
	}
	return b, nil
}

// decode checks sizes before allocating, including when an archive came from
// a nested part in an assembly or drawing. The service only exposes metrics.
func (b *ImportedBody) decode(display bool) (ExactMetrics, *Mesh, []byte, error) {
	invalid := func() (ExactMetrics, *Mesh, []byte, error) {
		return ExactMetrics{}, nil, nil, fmt.Errorf("导入的 B-Rep 实体或显示缓存损坏，请重新导入源文件")
	}
	data := b.Archive
	if len(data) < 56 || len(data) > 224<<20 || string(data[:4]) != "OSM1" || b.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return invalid()
	}
	m, err := ReadExactMetrics(bytes.NewReader(data[4:]))
	if err != nil {
		return invalid()
	}
	le := binary.LittleEndian
	n := int(le.Uint32(data[48:]))
	if n == 0 || n > 1000000 {
		return invalid()
	}
	end := 52 + int(m.Faces)*60 + n*76
	if end+4 > len(data) {
		return invalid()
	}
	size := int(le.Uint32(data[end:]))
	if size <= 0 || size > 128<<20 || size != len(data)-end-4 {
		return invalid()
	}
	brep := data[end+4:]
	if !display {
		return m, nil, brep, nil
	}
	cursor := 52
	u32 := func() uint32 { v := le.Uint32(data[cursor:]); cursor += 4; return v }
	real := func() float64 { v := math.Float64frombits(le.Uint64(data[cursor:])); cursor += 8; return v }
	vec := func() Vec3 { return V3(real(), real(), real()) }
	valid := func(v Vec3) bool { return math.Abs(v.X) < 1e10 && math.Abs(v.Y) < 1e10 && math.Abs(v.Z) < 1e10 }
	mesh := &Mesh{Faces: make(map[TopoID]FaceSurface, m.Faces), Verts: make([]Vec3, 0, 3*n), Tris: make([]Tri, 0, n), FaceIDs: make([]TopoID, 0, n)}
	ids := make([]TopoID, m.Faces)
	for i := range ids {
		id := TopoID(fmt.Sprintf("import:face%d", i))
		ids[i] = id
		k, p, axis, r := u32(), vec(), vec(), real()
		if k > 2 || !valid(p) || !valid(axis) || axis.Len() < 0.5 || !finiteLength(r) || r < 0 {
			return invalid()
		}
		sf := FaceSurface{ID: id, FeatureID: "import", Origin: p, Kind: SurfaceGeneral}
		if k == 1 {
			sf.Planar = true
			sf.Kind = SurfacePlane
			sf.Normal = axis.Unit()
		}
		if k == 2 {
			sf.Kind = SurfaceCylinder
			sf.Normal = axis.Unit()
			sf.Radius = r
		}
		mesh.Faces[id] = sf
	}
	for i := 0; i < n; i++ {
		id := u32()
		a, b, c := vec(), vec(), vec()
		if id >= m.Faces || !valid(a) || !valid(b) || !valid(c) {
			return invalid()
		}
		mesh.Verts = append(mesh.Verts, a, b, c)
		mesh.Tris = append(mesh.Tris, Tri{i * 3, i*3 + 1, i*3 + 2})
		mesh.FaceIDs = append(mesh.FaceIDs, ids[id])
	}
	mesh = mesh.Weld(1e-7)
	if len(mesh.Tris) == 0 || mesh.Volume() <= 1e-9 {
		return invalid()
	}
	return m, mesh, brep, nil
}
