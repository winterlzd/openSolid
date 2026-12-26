package cad

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
)

// OSG1 stores indexed mesh stock, never a B-Rep or exact mass properties.
// A definition is decoded once per assembly rebuild. Only the transformed
// vertices scale with the occurrence count, not the local triangles or edges.
const maxPlacedMeshTriangles = 3_000_000

func (b *ImportedBody) MeshOnly() bool {
	return b != nil && len(b.Archive) >= 4 && string(b.Archive[:4]) == "OSG1"
}

func (a *AssemblyDoc) HasMeshImports() bool {
	return !a.importedParts(func(d *Document) bool { return !d.Imported.MeshOnly() })
}

// NewImportedMesh folds coincident strip vertices and preserves the saved
// face partitions for picking. Coordinates in the archive are mm.
func NewImportedMesh(name string, m *Mesh) (*ImportedBody, error) {
	m = m.Weld(1e-5)
	if len(m.Tris) == 0 || len(m.Tris) > maxImportedAssemblyTriangles || len(m.Verts) > 3*maxImportedAssemblyTriangles || len(m.FaceIDs) != len(m.Tris) {
		return nil, fmt.Errorf("无效的导入网格或三角面过多")
	}
	data := make([]byte, 0, 12+24*len(m.Verts)+16*len(m.Tris))
	data = append(data, "OSG1"...)
	le := binary.LittleEndian
	data = le.AppendUint32(data, uint32(len(m.Verts)))
	data = le.AppendUint32(data, uint32(len(m.Tris)))
	for _, v := range m.Verts {
		for _, x := range [...]float64{v.X, v.Y, v.Z} {
			data = le.AppendUint64(data, math.Float64bits(x))
		}
	}
	var face uint32
	for i, tr := range m.Tris {
		if i > 0 && m.FaceIDs[i] != m.FaceIDs[i-1] {
			face++
		}
		data = le.AppendUint32(data, face)
		for _, id := range tr {
			data = le.AppendUint32(data, uint32(id))
		}
	}
	return &ImportedBody{Name: name, Format: "sldasm-mesh", Archive: data, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}, nil
}

func (b *ImportedBody) decodeMesh() (*decodedImport, error) {
	invalid := fmt.Errorf("导入网格归档损坏或超出限制")
	data := b.Archive
	if len(data) < 12 || len(data) > maxImportedAssemblyArchiveBytes || fmt.Sprintf("%x", sha256.Sum256(data)) != b.SHA256 {
		return nil, invalid
	}
	le := binary.LittleEndian
	nv, nt := int(le.Uint32(data[4:])), int(le.Uint32(data[8:]))
	if nv < 3 || nt < 1 || nt > maxImportedAssemblyTriangles || nv > 3*nt || len(data) != 12+nv*24+nt*16 {
		return nil, invalid
	}
	m := &Mesh{Verts: make([]Vec3, nv), Tris: make([]Tri, nt), FaceIDs: make([]TopoID, nt), Faces: map[TopoID]FaceSurface{}}
	data = data[12:]
	for i := range m.Verts {
		var v [3]float64
		for j := range v {
			v[j] = math.Float64frombits(le.Uint64(data))
			data = data[8:]
			if !(math.Abs(v[j]) <= 1e9) {
				return nil, invalid
			}
		}
		m.Verts[i] = V3(v[0], v[1], v[2])
	}
	prev := -1
	var id TopoID
	var sf FaceSurface
	for i := range m.Tris {
		face := int(le.Uint32(data))
		data = data[4:]
		var tri Tri
		for j := range tri {
			tri[j] = int(le.Uint32(data))
			data = data[4:]
			if tri[j] >= nv {
				return nil, invalid
			}
		}
		p, q, r := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
		cross := q.Sub(p).Cross(r.Sub(p))
		if cross.Len() == 0 {
			return nil, invalid
		}
		if face != prev {
			if face != prev+1 || face >= 100000 {
				return nil, invalid
			}
			prev = face
			id = TopoID(fmt.Sprintf("import:mesh%d", face))
			sf = FaceSurface{ID: id, FeatureID: "import", Kind: SurfacePlane, Planar: true, Origin: p, Normal: cross.Unit()}
			m.Faces[id] = sf
		} else if sf.Planar {
			for _, v := range [...]Vec3{p, q, r} {
				if math.Abs(v.Sub(sf.Origin).Dot(sf.Normal)) > 1e-5 {
					sf.Kind, sf.Planar, sf.Normal = SurfaceGeneral, false, Vec3{}
					m.Faces[id] = sf
					break
				}
			}
		}
		m.Tris[i], m.FaceIDs[i] = tri, id
	}
	return &decodedImport{parts: []displayPart{{mesh: m}}}, nil
}

func (b *ImportedBody) validateArchive() error {
	if b.MeshOnly() {
		_, err := b.decodeMesh()
		return err
	}
	_, _, _, _, err := b.decode(false)
	return err
}
