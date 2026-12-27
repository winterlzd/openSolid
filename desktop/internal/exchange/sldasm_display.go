package exchange

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A saved occurrence can disagree with the model's configuration ID. Reuse
// its geometry only for references with the same saved configuration.
type swDisplayKey struct {
	model    *swAssemblyModel
	id, name string
}

func (item *SolidWorksOccurrence) displayKey() swDisplayKey {
	return swDisplayKey{item.displayModel, item.Source.ConfigurationID, item.Source.Configuration}
}

// Substitute only unresolved leaves. The saved hierarchy, local frames,
// hidden state and any exact parts already translated remain untouched.
func (s *swImport) restoreMeshes(scene *swScene, nodes []cad.ImportedNode) error {
	meshes := swCachedAssembly(scene, s.report)
	bySource := map[*cad.SolidWorksInstance]*SolidWorksOccurrence{}
	for _, item := range s.report.Instances {
		if item.World == nil || item.Status == "suppressed" || meshes[item] == nil {
			continue
		}
		s.report.CachedInstances++
		if item.Issue != "" {
			bySource[&item.Source] = item
		}
	}
	if s.report.CachedInstances > 0 {
		s.report.CacheSource = "displayLists"
		if scene.hasSplitDisplay() {
			s.report.CacheSource = "faceTessellations"
		}
	}
	if s.options.ReportOnly {
		return nil
	}
	partitions := s.matchBodyPartitions(scene, meshes)
	indices := map[*cad.Mesh]int{}
	var visit func([]cad.ImportedNode) (bool, error)
	visit = func(level []cad.ImportedNode) (bool, error) {
		active := false
		for i := range level {
			if err := s.ctx.Err(); err != nil {
				return false, err
			}
			node := &level[i]
			if len(node.Children) > 0 {
				ok, err := visit(node.Children)
				if err != nil {
					return false, err
				}
				if !ok {
					node.Part, node.Suppressed, node.Children = cad.ImportedPlaceholder, true, nil
				}
			} else if item := bySource[node.SolidWorks]; partitions[item] != nil {
				node.Part, node.Suppressed = len(s.parts), false
				s.parts = append(s.parts, partitions[item])
				item.Status, item.Source.BodyPartition = "partition", true
				s.report.PartitionInstances++
			} else if item != nil {
				mesh := meshes[item]
				index, ok := indices[mesh]
				if !ok {
					if len(s.parts) >= 256 {
						return false, fmt.Errorf("独立零件配置超过 256 个")
					}
					body, err := cad.NewImportedMesh(item.displayModel.Name, mesh)
					if err != nil {
						return false, fmt.Errorf("%s：%w", item.displayModel.Name, err)
					}
					index = len(s.parts)
					indices[mesh] = index
					s.parts = append(s.parts, body)
				}
				node.Part, node.Suppressed = index, false
				item.Status, item.Source.MeshOnly = "mesh", true
				s.report.MeshInstances++
			}
			active = active || !node.Suppressed
		}
		return active, nil
	}
	_, err := visit(nodes)
	return err
}

type swDisplayRecord struct {
	item *SolidWorksOccurrence
	data swRecord
}

func (scene *swScene) hasSplitDisplay() bool {
	return (scene.tree.Version == "16000" || scene.tree.Version == "18000" || scene.tree.Version == "17000") && scene.streams["FaceTessellations/Directory"] != nil
}

// Saved part records are keyed by the full occurrence name, including the
// containing assembly at each level. Repeated instances can omit their mesh.
// Assembly cuts may give two occurrences of the same configuration different
// geometry. A direct path always wins. Only an unambiguous definition can
// supply the omitted data for a pattern or another repeated occurrence.
func swDisplayRecords(scene *swScene, report *SolidWorksAssemblyReport) ([]swDisplayRecord, map[string]*SolidWorksOccurrence) {
	b := scene.streams.read("Contents/DisplayLists", 64<<20)
	if len(b) == 0 {
		return nil, nil
	}
	byPath := map[string]*SolidWorksOccurrence{}
	for _, item := range report.Instances {
		if _, duplicate := byPath[item.displayPath]; duplicate {
			byPath[item.displayPath] = nil
			continue
		}
		byPath[item.displayPath] = item
	}
	var records []swDisplayRecord
	var paths [3]string
	marker := []byte{0xff, 0xfe, 0xff}
	for off := 0; off < len(b); {
		next := bytes.Index(b[off:], marker)
		if next < 0 {
			break
		}
		off += next
		name, n := swUnicode(b[off:])
		off += max(n, 3)
		if !strings.Contains(name, "@") {
			continue
		}
		if len(records) >= 4096 {
			return nil, nil
		}
		// An unrecognized component is still a boundary. Never append its
		// triangles to the preceding definition.
		if len(records) > 0 {
			prev := &records[len(records)-1]
			prev.data = prev.data[:len(prev.data)-len(b[off-n:])]
			if len(records) >= 3 && paths[0]+"_COMPPATEND" == name &&
				records[len(records)-3].item == nil && swDisplayPatternSeed(records[len(records)-2], *prev) {
				// A seed link is a boundary, not a second placement.
				prev.item = nil
			}
		}
		paths = [3]string{paths[1], paths[2], name}
		records = append(records, swDisplayRecord{byPath[name], b[off:]})
	}
	return records, byPath
}

// A saved mirror can include its seed's full display path again inside
// the pattern. Require the same definition and configuration, a complete
// seed-link trailer and matching group delimiters. A second transform or
// an ambiguous duplicate must still invalidate the placement.
func swDisplayPatternSeed(copy, seed swDisplayRecord) bool {
	c, s, b := copy.item, seed.item, seed.data
	if c == nil || s == nil || c == s || c.displayModel == nil || c.displayKey() != s.displayKey() ||
		c.Parent != s.Parent || len(b) != 36 || len(copy.data) < 33 {
		return false
	}
	tag := b.word(34)
	return b.long(0) == 0 && b.long(4) == 0 && b.word(8) > 0 && b.word(8) < 0x8000 &&
		b.long(10) == 0xffffffff && b.long(14) == 0 && b.long(18) == 0 && b.long(22) == 0 &&
		b.long(26) == 1 && b.long(30) == 0 && tag > 0x8000 && tag < 0xffff
}

func swCachedAssembly(scene *swScene, report *SolidWorksAssemblyReport) map[*SolidWorksOccurrence]*cad.Mesh {
	records, byPath := swDisplayRecords(scene, report)
	parts := map[*SolidWorksOccurrence]*cad.Mesh{}
	if scene.hasSplitDisplay() {
		for item, part := range swSplitDisplay(scene, report, records) {
			parts[item] = part.mesh
		}
		return parts
	}
	shared := map[swDisplayKey]*cad.Mesh{}
	for _, r := range records {
		if r.item == nil || r.item.Kind != "part" || r.item.displayModel == nil {
			continue
		}
		part, ok := swDisplayMesh(r.data)
		model := r.item.displayKey()
		if !ok {
			parts[r.item], shared[model] = nil, nil
			continue
		}
		if len(part.Tris) == 0 {
			continue
		}
		// Some writers repeat the entire strip table for every placement.
		// Equivalent copies must not make a third, empty placement ambiguous.
		if prior := shared[model]; prior != nil && sameDisplayMesh(prior, part) {
			part = prior
		}
		if prior, dup := parts[r.item]; dup {
			if prior != nil && sameDisplayMesh(prior, part) {
				continue
			}
			parts[r.item], shared[model] = nil, nil
			continue
		}
		parts[r.item] = part
		if prior, dup := shared[model]; dup && prior != part {
			shared[model] = nil
		} else {
			shared[model] = part
		}
	}
	for _, item := range report.Instances {
		if _, direct := parts[item]; !direct && byPath[item.displayPath] == item && item.Kind == "part" {
			parts[item] = shared[item.displayKey()]
		}
	}
	return parts
}

func sameDisplayMesh(a, b *cad.Mesh) bool {
	return a == b || slices.Equal(a.Tris, b.Tris) && slices.Equal(a.Verts, b.Verts) && slices.Equal(a.FaceIDs, b.FaceIDs)
}

// A face is a strip-length table followed by paired position and normal
// arrays. Other [4,8,2] arrays carry edge annotations, not triangles.
var swStripHeader = []byte{4, 0, 0, 0, 8, 0, 0, 0, 2, 0, 0, 0}
var swVectorHeader = []byte{12, 0, 0, 0, 100, 0, 0, 0, 2, 0, 0, 0}

func swDisplayMesh(b swRecord) (*cad.Mesh, bool) {
	part := cad.NewMesh()
	face := 0
	for len(b) >= 16 {
		off := bytes.Index(b, swStripHeader)
		if off < 0 || len(b)-off < 16 {
			break
		}
		b = b[off:]
		n := int(b.long(12))
		pos := 16 + 4*n
		if n == 0 || pos+16 > len(b) || !bytes.HasPrefix(b[pos:], swVectorHeader) {
			b = b[12:]
			continue
		}
		end := swAppendDisplayFace(part, face, b, n)
		if end == 0 {
			return nil, false
		}
		face++
		b = b[end:]
	}
	return part, true
}

// Both display layouts use the same position and normal arrays. Return the
// exact number of consumed bytes. Discard the whole mesh on a malformed face.
func swAppendDisplayFace(part *cad.Mesh, face int, b swRecord, n int) int {
	pos := 16 + 4*n
	if n <= 0 || pos+16 > len(b) || !bytes.HasPrefix(b, swStripHeader) || int(b.long(12)) != n || !bytes.HasPrefix(b[pos:], swVectorHeader) {
		return 0
	}
	count := int(b.long(pos + 12))
	norm := pos + 16 + 12*count
	end := norm + 16 + 12*count
	if count < 3*n || end > len(b) || !bytes.HasPrefix(b[norm:], swVectorHeader) || int(b.long(norm+12)) != count {
		return 0
	}
	base := len(part.Verts)
	for j := 0; j < count; j++ {
		var point [3]float64
		length := 0.0
		for k := 0; k < 3; k++ {
			offset := 16 + 12*j + 4*k
			v := math.Float32frombits(b.long(pos + offset))
			point[k] = float64(v) * 1000
			if !(v >= -1e6 && v <= 1e6) {
				return 0
			}
			a := float64(math.Float32frombits(b.long(norm + offset)))
			length += a * a
		}
		if !(math.Abs(length-1) < 0.003) {
			return 0
		}
		part.Verts = append(part.Verts, cad.V3(point[0], point[1], point[2]))
	}
	id := cad.TopoID(fmt.Sprintf("mesh%d", face))
	used := 0
	for i := 0; i < n; i++ {
		size := int(b.long(16 + 4*i))
		if size < 3 || size > count-used {
			return 0
		}
		for j := 2; j < size; j++ {
			c := base + used + j
			a, d := c-2, c-1
			if j%2 != 0 {
				a, d = d, a
			}
			part.Tris = append(part.Tris, cad.Tri{a, d, c})
			part.FaceIDs = append(part.FaceIDs, id)
		}
		used += size
	}
	if used != count {
		return 0
	}
	return end
}
