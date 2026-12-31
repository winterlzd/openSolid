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
	Volume       float64 `json:"volume"`
	Area         float64 `json:"area"`
	Solids       uint32  `json:"solids"`
	Shells       uint32  `json:"shells"`
	Faces        uint32  `json:"faces"`
	Edges        uint32  `json:"edges"`
	Vertices     uint32  `json:"vertices"`
	Planes       uint32  `json:"planes"`
	Cylinders    uint32  `json:"cylinders"`
	SurfaceFaces uint32  `json:"surfaceFaces,omitempty"`
	SurfaceArea  float64 `json:"surfaceArea,omitempty"`
}

func ReadExactMetrics(r io.Reader) (ExactMetrics, error) {
	return ReadShapeMetrics(r, false)
}

// Legacy OSM1 results are 44 bytes. OSM2 adds a free-face count and
// standalone sheet area so display and mass calculations never conflate them.
func ReadShapeMetrics(r io.Reader, extended bool) (ExactMetrics, error) {
	var m ExactMetrics
	var buf [56]byte
	size := 44
	if extended {
		size = len(buf)
	}
	if _, err := io.ReadFull(r, buf[:size]); err != nil {
		return m, err
	}
	if err := binary.Read(bytes.NewReader(buf[:]), binary.LittleEndian, &m); err != nil {
		return m, err
	}
	if !isFinite(m.Volume) || !isFinite(m.Area) || !isFinite(m.SurfaceArea) || m.Volume < 0 || m.Area <= 0 || m.SurfaceArea < 0 || m.SurfaceArea > m.Area+1e-7 ||
		(m.Solids == 0) != (m.Volume == 0) || m.Faces < 1 || m.Faces > 200000 || m.Planes > m.Faces || m.Cylinders > m.Faces-m.Planes ||
		m.SurfaceFaces > m.Faces || (m.SurfaceFaces > 0) != extended || extended != (m.SurfaceArea > 0) || (m.SurfaceFaces == m.Faces) != (m.Solids == 0) ||
		m.Solids == 0 && math.Abs(m.SurfaceArea-m.Area) > 1e-7*math.Max(1, m.Area) {
		return m, fmt.Errorf("无效的精确实体测量结果")
	}
	return m, nil
}

func finiteLength(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// ParasolidInfo is provenance only. The stored, validated B-Rep remains
// self-contained and reopening a part never runs the SLDPRT translator.
type ParasolidInfo struct {
	// One-based solid ordinals in the saved display state. All solids
	// remain part of the exact geometry, independent of visibility.
	HiddenSolids      []uint32 `json:"hiddenSolids,omitempty"`
	ConfigurationName string   `json:"configurationName,omitempty"`
	Material          string   `json:"material,omitempty"`
	MaterialDensity   float64  `json:"materialDensity,omitempty"`
	// SketchLayout is the binary record version, not a product year.
	SketchLayout      uint32  `json:"sketchLayout,omitempty"`
	LabelPositions    int     `json:"labelPositions,omitempty"`
	SketchDimensions  int     `json:"sketchDimensions,omitempty"`
	DrivingDimensions int     `json:"drivingDimensions,omitempty"`
	SketchStatus      string  `json:"sketchStatus,omitempty"`
	SketchesFound     int     `json:"sketchesFound,omitempty"`
	SketchesRecovered int     `json:"sketchesRecovered,omitempty"`
	Configuration     string  `json:"configuration,omitempty"`
	Fitted            int     `json:"fitted"`
	DeviationMM       float64 `json:"deviationMM"`
}

// Only accept physically plausible, positive SI densities for solid parts.
func ValidSourceDensity(rho float64) bool {
	return rho > 0 && rho <= 1e5 && isFinite(1/(rho*kgM3ToKgMM3))
}

// ImportedBody is a read-only base feature. Archive carries the original OCCT
// B-Rep plus a disposable display cache so a .osd remains viewable offline.
// No path is followed and no native program is executed on document open.
type ImportedBody struct {
	retained      *retainedSolid
	Parasolid     *ParasolidInfo `json:"parasolid,omitempty"`
	SurfaceHidden bool           `json:"surfaceHidden,omitempty"`
	Name          string         `json:"name"`
	Format        string         `json:"format"`
	Archive       []byte         `json:"archive"`
	SHA256        string         `json:"sha256"`
}

// A fresh reader packet is private and immutable. The optional geometry
// stored by a project is marked fromFile and requires an independent
// round trip before use. Neither packet is exposed to the viewport.
type retainedSolid struct {
	fromFile bool
	brep     [sha256.Size]byte
	packet   string
}

// RetainSolidWorksGeometry binds an optional analytic representation to
// this exact B-Rep. The exchange reader calls this only after validation.
func (b *ImportedBody) RetainSolidWorksGeometry(packet string) {
	b.retained = nil
	// Bound aggregate memory by the existing import and assembly budgets.
	if packet == "" || len(packet) > len(b.Archive) || b.Format != "sldprt" {
		return
	}
	_, raw, err := b.ExchangeData()
	if err == nil && len(raw) != 0 {
		b.retained = &retainedSolid{brep: sha256.Sum256(raw), packet: packet}
	}
}

func NewImportedBody(name, format string, data []byte) (*ImportedBody, error) {
	b := &ImportedBody{Name: name, Format: format, Archive: data, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	if _, _, _, _, err := b.decode(false); err != nil {
		return nil, err
	}
	return b, nil
}

// decode checks sizes before allocating, including when an archive came from
// a nested part in an assembly or drawing. The service only exposes metrics.
func (b *ImportedBody) hasSurfaces() bool {
	return b != nil && len(b.Archive) >= 4 && string(b.Archive[:4]) == "OSM2"
}

// Optional extensions follow the triangle count, before any face data.
// OAF1 uses 76-byte descriptors with a second shape parameter and the
// exact trimmed face area. ODB1 maps each occurrence to its owning solid.
// An old archive can omit either table without changing its topology IDs.
func (b *ImportedBody) displayMarker(offset int, marker string) bool {
	if b == nil || b.MeshOnly() {
		return false
	}
	if b.hasSurfaces() {
		offset += 12
	}
	return len(b.Archive) >= offset+4 && string(b.Archive[offset:offset+4]) == marker
}
func (b *ImportedBody) hasFaceMetrics() bool { return b.displayMarker(52, "OAF1") }
func (b *ImportedBody) hasBodyMap() bool {
	if b.hasFaceMetrics() {
		return b.displayMarker(56, "ODB1")
	}
	return b.displayMarker(52, "ODB1")
}

type displayPart struct {
	mesh    *Mesh
	metrics ExactMetrics
}

// The first rebuild can take ownership of the display meshes just validated
// during open. Never store mutable meshes on the document or the archive.
type decodedImport struct {
	metrics ExactMetrics
	parts   []displayPart
	sheet   *Mesh
	areas   map[TopoID]float64
}

func (b *ImportedBody) decodeDisplay() (*decodedImport, error) {
	if b.MeshOnly() {
		return b.decodeMesh()
	}
	m, parts, sheet, _, areas, err := b.decodeParts(true)
	if err != nil {
		return nil, err
	}
	return &decodedImport{m, parts, sheet, areas}, nil
}

func (b *ImportedBody) decode(display bool) (ExactMetrics, *Mesh, *Mesh, []byte, error) {
	if b.MeshOnly() {
		return ExactMetrics{}, nil, nil, nil, fmt.Errorf("装配缓存网格没有精确 B-Rep，请补齐原始零件或导入 STEP")
	}
	m, parts, sheet, raw, _, err := b.decodeParts(display)
	var combined *Mesh
	for i, p := range parts {
		if i == 0 {
			combined = p.mesh
		} else {
			combined.Append(p.mesh)
		}
	}
	return m, combined, sheet, raw, err
}

func (b *ImportedBody) decodeParts(display bool) (ExactMetrics, []displayPart, *Mesh, []byte, map[TopoID]float64, error) {
	invalid := func() (ExactMetrics, []displayPart, *Mesh, []byte, map[TopoID]float64, error) {
		return ExactMetrics{}, nil, nil, nil, nil, fmt.Errorf("导入的 B-Rep 几何或显示缓存损坏，请重新导入源文件")
	}
	data := b.Archive
	if len(data) < 56 || len(data) > 224<<20 || (string(data[:4]) != "OSM1" && !b.hasSurfaces()) || b.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return invalid()
	}
	m, err := ReadShapeMetrics(bytes.NewReader(data[4:]), b.hasSurfaces())
	if err != nil {
		return invalid()
	}
	le := binary.LittleEndian
	header := 48
	if b.hasSurfaces() {
		header += 12
	}
	if len(data) < header+8 {
		return invalid()
	}
	n := int(le.Uint32(data[header:]))
	if n == 0 || n > 1000000 {
		return invalid()
	}
	split := b.hasBodyMap()
	extra := 0
	if split {
		if m.Solids < 2 || m.Solids > m.Faces-m.SurfaceFaces {
			return invalid()
		}
		extra = 4 + int(m.Solids)*16 + int(m.Faces)*4
	}
	stride := 60
	measured := b.hasFaceMetrics()
	if measured {
		extra += 4
		stride = 76
	}
	// Optional OSC1 table follows the body map in face occurrence order.
	colorOffset := header + 4 + extra
	colored := measured && colorOffset+4 <= len(data) && string(data[colorOffset:colorOffset+4]) == "OSC1"
	if colored {
		extra += 4 + int(m.Faces)*4
	}
	netOffset := header + 4 + extra
	nets := map[int]string{}
	multi := measured && netOffset+8 <= len(data) && string(data[netOffset:netOffset+4]) == "ONS2"
	if multi || measured && netOffset+8 <= len(data) && string(data[netOffset:netOffset+4]) == "ONS1" {
		size := int(le.Uint32(data[netOffset+4:]))
		extra += 8 + size
		stop := netOffset + 8 + size
		if stop > len(data) || size == 0 || size > 16<<20 {
			return invalid()
		}
		for at := netOffset + 8; at < stop; {
			if at+12 > stop {
				return invalid()
			}
			id, u, v := int(le.Uint32(data[at:])), int(le.Uint32(data[at+4:])), int(le.Uint32(data[at+8:]))
			extended := multi && u >= 1<<31
			if extended {
				u -= 1 << 31
			}
			if id >= int(m.Faces) || u < 2 || u > 16 || v < 2 || v > 16 || nets[id] != "" || at+12+32*u*v > stop {
				return invalid()
			}
			next := at + 12 + 32*u*v
			for pos := at + 12; pos < next; pos += 8 {
				x := math.Float64frombits(le.Uint64(data[pos:]))
				if !isFinite(x) || (pos-at-12)%32 == 24 && x <= 0 {
					return invalid()
				}
			}
			if extended {
				if next+8 > stop {
					return invalid()
				}
				du, dv := int(le.Uint32(data[next:])), int(le.Uint32(data[next+4:]))
				next += 8
				for axis, n := range []int{u, v} {
					degree := []int{du, dv}[axis]
					if degree < 1 || degree >= n || next+8*(n+degree+1) > stop {
						return invalid()
					}
					var first, last float64
					repeat := 0
					for j := range n + degree + 1 {
						k := math.Float64frombits(le.Uint64(data[next:]))
						next += 8
						if j == 0 {
							first = k
						}
						if j == 0 || k != last {
							repeat = 0
						}
						repeat++
						badEnd := j <= degree && k != first || j > n && k != last || j == n && k == last
						if !isFinite(k) || j > 0 && k < last || badEnd || j > degree && j < n && repeat > degree {
							return invalid()
						}
						last = k
					}
				}
			}
			nets[id] = string(data[at+4 : next])
			at = next
		}
	}
	end := header + 4 + extra + int(m.Faces)*stride + n*76
	if end+4 > len(data) {
		return invalid()
	}
	size := int(le.Uint32(data[end:]))
	if size <= 0 || size > 128<<20 || size != len(data)-end-4 {
		return invalid()
	}
	brep := data[end+4:]
	if !display {
		return m, nil, nil, brep, nil, nil
	}
	cursor := header + 4
	var areas map[TopoID]float64
	if measured {
		areas = make(map[TopoID]float64, m.Faces)
		cursor += 4
	}
	u32 := func() uint32 { v := le.Uint32(data[cursor:]); cursor += 4; return v }
	real := func() float64 { v := math.Float64frombits(le.Uint64(data[cursor:])); cursor += 8; return v }
	vec := func() Vec3 { return V3(real(), real(), real()) }
	valid := func(v Vec3) bool { return math.Abs(v.X) < 1e10 && math.Abs(v.Y) < 1e10 && math.Abs(v.Z) < 1e10 }
	var parts []displayPart
	var bodyIDs []uint32
	if split {
		// A valid display needs at least one triangle per solid, and
		// one more if the archive also carries an independent sheet.
		if int(m.Solids) > n || int(m.Solids) == n && m.SurfaceFaces > 0 {
			return invalid()
		}
		cursor += 4
		parts = make([]displayPart, m.Solids)
		var volume, area float64
		for i := range parts {
			v, a := real(), real()
			if !isFinite(v) || v <= 0 || !isFinite(a) || a <= 0 {
				return invalid()
			}
			parts[i] = displayPart{&Mesh{Faces: map[TopoID]FaceSurface{}}, ExactMetrics{Solids: 1, Volume: v, Area: a}}
			volume += v
			area += a
		}
		if math.Abs(volume-m.Volume) > math.Max(1e-6, 1e-5*m.Volume) || math.Abs(area+m.SurfaceArea-m.Area) > math.Max(1e-6, 1e-7*m.Area) {
			return invalid()
		}
		bodyIDs = make([]uint32, m.Faces)
		for i := range bodyIDs {
			bodyIDs[i] = u32()
			if bodyIDs[i] > m.Solids {
				return invalid()
			}
		}
	} else if m.Solids > 0 {
		solid := m
		if m.SurfaceFaces > 0 {
			solid.Faces -= m.SurfaceFaces
			solid.Area -= m.SurfaceArea
			solid.SurfaceFaces, solid.SurfaceArea = 0, 0
		}
		parts = []displayPart{{mesh: &Mesh{Faces: map[TopoID]FaceSurface{}}, metrics: solid}}
	}
	cursor = header + 4 + extra
	sheet := &Mesh{Faces: map[TopoID]FaceSurface{}}
	ids := make([]TopoID, m.Faces)
	owners := make([]*Mesh, m.Faces)
	var sum, sheetArea float64
	for i := range ids {
		id := TopoID(fmt.Sprintf("import:face%d", i))
		ids[i] = id
		k, p, axis, r := u32(), vec(), vec(), real()
		detail := 0.
		if measured {
			detail = real()
			area := real()
			if !isFinite(detail) || !isFinite(area) || area < 0 || area > m.Area+1e-6 {
				return invalid()
			}
			areas[id] = area
			sum += area
		}
		if k&256 != 0 {
			sheetArea += areas[id]
			if split && bodyIDs[i] != 0 {
				return invalid()
			}
			owners[i] = sheet
			k &^= 256
		} else {
			if len(parts) == 0 {
				return invalid()
			}
			var body uint32
			if split {
				if bodyIDs[i] == 0 {
					return invalid()
				}
				body = bodyIDs[i] - 1
				parts[body].metrics.Faces++
			}
			owners[i] = parts[body].mesh
		}
		if k > 5 || k > 2 && !measured || !valid(p) || !valid(axis) || axis.Len() < 0.5 || !finiteLength(r) || r < 0 {
			return invalid()
		}
		sf := FaceSurface{ID: id, FeatureID: "import", Origin: p, Kind: SurfaceGeneral}
		if k == 0 {
			sf.supportNet = nets[i]
		}
		if colored {
			rgb := le.Uint32(data[colorOffset+4+i*4:])
			if rgb <= 0xffffff {
				sf.Color = fmt.Sprintf("#%06x", rgb)
			} else if rgb != 0xffffffff {
				return invalid()
			}
		}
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
		if k >= 3 {
			sf.Normal, sf.Radius = axis.Unit(), r
			switch k {
			case 3:
				if !(r > 0) || detail != 0 {
					return invalid()
				}
				sf.Kind = SurfaceSphere
			case 4:
				if math.Abs(detail) >= math.Pi/2 || detail == 0 {
					return invalid()
				}
				sf.Kind, sf.HalfAngle = SurfaceCone, detail
			case 5:
				if !(r > 0) || detail < 0 {
					return invalid()
				}
				sf.Kind, sf.MajorRadius = SurfaceTorus, detail
			}
		}
		owners[i].Faces[id] = sf
	}
	if measured && (math.Abs(sum-m.Area) > math.Max(1e-7, 1e-9*m.Area) || math.Abs(sheetArea-m.SurfaceArea) > math.Max(1e-7, 1e-9*m.SurfaceArea)) {
		return invalid()
	}
	if len(sheet.Faces) != int(m.SurfaceFaces) {
		return invalid()
	}
	reserveTriangles := func(mesh *Mesh, count int) {
		mesh.Verts = make([]Vec3, 0, count*3)
		mesh.Tris = make([]Tri, 0, count)
		mesh.FaceIDs = make([]TopoID, 0, count)
	}
	if len(parts) == 1 && m.SurfaceFaces == 0 {
		reserveTriangles(parts[0].mesh, n)
	} else {
		// Validate before reserving per-body storage. Slot 0 is the
		// independent sheet, and body IDs are one-based. Each triangle
		// contributes to one count, bounded by the archive limit on n.
		start := cursor
		counts := make([]int, len(parts)+1)
		for range n {
			id := u32()
			if id >= m.Faces || !valid(vec()) || !valid(vec()) || !valid(vec()) {
				return invalid()
			}
			switch {
			case split:
				counts[bodyIDs[id]]++
			case owners[id] == sheet:
				counts[0]++
			default:
				counts[1]++
			}
		}
		cursor = start
		for _, count := range counts[1:] {
			if count == 0 {
				return invalid()
			}
		}
		if m.SurfaceFaces > 0 {
			if counts[0] == 0 {
				return invalid()
			}
			reserveTriangles(sheet, counts[0])
		}
		for i, part := range parts {
			reserveTriangles(part.mesh, counts[i+1])
		}
	}
	for i := 0; i < n; i++ {
		id := u32()
		a, b, c := vec(), vec(), vec()
		if id >= m.Faces || !valid(a) || !valid(b) || !valid(c) {
			return invalid()
		}
		mesh := owners[id]
		start := len(mesh.Verts)
		mesh.Verts = append(mesh.Verts, a, b, c)
		mesh.Tris = append(mesh.Tris, Tri{start, start + 1, start + 2})
		mesh.FaceIDs = append(mesh.FaceIDs, ids[id])
	}
	for i := range parts {
		solid := parts[i].mesh.Weld(1e-7)
		// OCCT can emit unequal subdivisions of a straight generatrix
		// at a pole. Only subdivide existing edges of this solid. Sheets
		// are intentionally open and the analytic archive is immutable.
		solid.conformSeams()
		if len(solid.Tris) == 0 || solid.Volume() <= 1e-9 {
			return invalid()
		}
		parts[i].mesh = solid
	}
	if m.SurfaceFaces > 0 {
		sheet = sheet.Weld(1e-7)
		if len(sheet.Tris) == 0 || sheet.Area() <= 1e-9 {
			return invalid()
		}
	} else {
		sheet = nil
	}
	return m, parts, sheet, brep, areas, nil
}

// ExchangeData returns the validated analytic geometry without allocating its
// display mesh. The returned B-Rep aliases the read-only document archive.
func (b *ImportedBody) ExchangeData() (ExactMetrics, []byte, error) {
	m, _, _, raw, err := b.decode(false)
	return m, raw, err
}
