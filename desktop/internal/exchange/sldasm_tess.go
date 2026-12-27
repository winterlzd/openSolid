package exchange

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type swSplitPart struct {
	mesh  *cad.Mesh
	faces map[string]swFaceRange
}

type swFaceRange struct {
	start, end    int
	vertex, limit int
	normals       swRecord
}

// Layouts 16000–18000 can keep several generations of tessellations beside a display
// list containing only face references. Accept only an indexed v2 directory
// of a flat, current configuration. Never scan older streams for missing data.
func swSplitDisplay(scene *swScene, report *SolidWorksAssemblyReport, records []swDisplayRecord) map[*SolidWorksOccurrence]*swSplitPart {
	root, _, err := scene.tree.selectModel(report.ConfigurationID, "")
	stamp := scene.streams.read("_DL_VERSION_"+scene.tree.Version+"/DLUpdateStamp", 6)
	if err != nil || report.Stale || report.HasAssemblyFeatures || report.Flexible || len(stamp) != 6 ||
		stamp.word(4) != 0 || !swStampMatches(root.Modified, stamp.long(0)) || len(records) != len(report.Instances) {
		return nil
	}
	dir := scene.streams.read("FaceTessellations/Directory", 4<<20)
	if len(dir) < 12 || dir.long(0) != 2 || dir.long(4) == 0 || dir.long(4) > 999 || int(dir.long(8)) != len(records) {
		return nil
	}
	// The directory is authoritative. Definitions may span consecutive
	// streams and restart at slot zero. Read only explicitly referenced
	// data in ascending order and cap the sum across all streams.
	lastStream := int(dir.long(4))
	var stream string
	var data swRecord
	slotCount := 0
	remaining := 64 << 20
	dir = dir[12:]
	parts := make(map[*SolidWorksOccurrence]*swSplitPart)
	definitions := make(map[[8]byte]*SolidWorksOccurrence)
	seen := make(map[[8]byte]bool)
	var zero [8]byte
	for i, r := range records {
		item := r.item
		if len(dir) < 4 || int(dir.long(0)) != i+1 || item == nil || parts[item] != nil || item.Kind != "part" || item.Parent != "" || item.displayModel == nil || item.World == nil {
			return nil
		}
		path, n := swUnicode(dir[4:])
		if n == 0 || path != item.displayPath || len(dir) < 4+n+32 {
			return nil
		}
		dir = dir[4+n:]
		model := item.displayModel
		if !swStampMatches(model.Modified, dir.long(0)) || dir.long(4) != 0 || dir.long(8) != 0 ||
			!r.matchesSplitModel(scene.tree.files[model.FileID], dir.long(0), root.Name) {
			return nil
		}
		parent, key := [8]byte(dir[12:20]), [8]byte(dir[20:28])
		if key == zero || seen[key] {
			return nil
		}
		seen[key] = true
		dir = dir[28:]
		if parent == zero {
			name, size := swUnicode(dir)
			if len(definitions) >= 256 || name == "" {
				return nil
			}
			if name != stream {
				if remaining <= 0 || len(data) != 0 || name <= stream || len(name) != 11 || !strings.HasPrefix(name, "000-000-") {
					return nil
				}
				id, err := strconv.Atoi(name[8:])
				if err != nil || id < 1 || id > lastStream || name != fmt.Sprintf("000-000-%03d", id) {
					return nil
				}
				stream = name
				data = scene.streams.read("FaceTessellations/"+stream, remaining)
				if len(data) == 0 || len(data) > remaining {
					return nil
				}
				remaining -= len(data)
				slotCount = 0
			}
			dir = dir[size:]
		} else if dir.long(0) == 0xfffeff { // empty stream name, explicit reference to an earlier definition
			dir = dir[4:]
		} else {
			return nil
		}
		if len(dir) < 20 || dir.long(4) != 1 || !bytes.Contains(r.data, dir[4:20]) {
			return nil
		}
		slot, version := dir.long(0), dir.long(8)
		dir = dir[20:]
		labels := r.splitFaceLabels()
		if parent != zero {
			origin := definitions[parent]
			if origin == nil || origin.displayKey() != item.displayKey() || slot != 0xffffffff || len(labels) != 0 {
				return nil
			}
			parts[item] = parts[origin]
			continue
		}
		if int(slot) != slotCount || len(data) < 16 || data.long(0) != slot || [8]byte(data[4:12]) != key ||
			len(labels) == 0 || int(data.long(12)) != len(labels) {
			return nil
		}
		slotCount++
		definitions[key] = item
		part := &swSplitPart{mesh: cad.NewMesh(), faces: make(map[string]swFaceRange)}
		data = data[16:]
		for face, label := range labels {
			span := swFaceRange{start: len(part.mesh.Tris), vertex: len(part.mesh.Verts)}
			used := swSplitFace(part.mesh, face, data, version, label, &span)
			if used == 0 {
				return nil
			}
			span.end, span.limit = len(part.mesh.Tris), len(part.mesh.Verts)
			if _, exists := part.faces[label]; exists {
				span = swFaceRange{} // repeated identifiers cannot disambiguate a support
			}
			part.faces[label] = span
			data = data[used:]
		}
		parts[item] = part
	}
	if len(dir) != 0 || len(data) != 0 || stream != fmt.Sprintf("000-000-%03d", lastStream) {
		return nil
	}
	return parts
}

func swStampMatches(saved string, value uint32) bool {
	return value != 0 && strconv.FormatUint(uint64(value), 10) == saved
}

// Match the compact rigid transform, configuration, modification and creation
// stamps against the XML tree. The stored source path is never opened here.
func (r swDisplayRecord) matchesSplitModel(file *swSourceFile, modified uint32, rootName string) bool {
	b, model := r.data, r.item.displayModel
	want := *r.item.World
	want.Pos = want.Pos.Add(r.item.displayOffset)
	if file == nil || model.ConfigID != r.item.Source.ConfigurationID || model.Config != r.item.Source.Configuration || !swMatchesCompactPose(b, want) {
		return false
	}
	b = b[1+int(b[0])*72:]
	if len(b) < 115 {
		return false
	}
	off := 115
	// An appearance with a material and a .p2m texture precedes the
	// configuration in some older display records. Read only bounded
	// counted strings and the trailer. Never open the texture path.
	if len(b) >= 231 && b.long(off) == 0xff && b.long(127) == 0xfffeff && b.long(131) == 0xfffeff {
		material, n := swUnicode(b[227:])
		tex := 227 + n + 81
		if material == "" || tex+4 > len(b) {
			return false
		}
		name, size := swUnicode(b[tex:])
		off = tex + size + 252
		if !strings.HasSuffix(strings.ToLower(name), ".p2m") || off+4 > len(b) || b.long(off-12) != 0xffffffff || b.long(off-8) != 0 || b.long(off-4) != 0 {
			return false
		}
	}
	config, n := swUnicode(b[off:])
	if n == 0 || config != model.Config || len(b) < off+n+12 {
		return false
	}
	b = b[off+n:]
	name, _ := swUnicode(b[12:])
	// Some writers repeat the assembly title in every swModel. In
	// this layout require the independently recorded part filename
	// and occurrence label in addition to the two source stamps.
	byFile := rootName != "" && model.Name == rootName && name != "" && strings.EqualFold(swFileBase(file.Path), name+".SLDPRT") && strings.HasPrefix(r.item.Name, name+"<")
	return name != "" && (name == model.Name || byFile) && b.long(4) == modified && swStampMatches(file.Created, b.long(8))
}

func swMatchesCompactPose(b swRecord, pose cad.Pose) bool {
	saved, ok := swCompactPose(b)
	if !ok || !(pose.Pos.Dist(saved.Pos) <= 1e-6) {
		return false
	}
	m, actual := pose.ToMat4().M, saved.ToMat4().M
	for i, x := range actual[:12] {
		if !(math.Abs(m[i]-x) <= 1e-8) {
			return false
		}
	}
	return true
}

func swCompactPose(b swRecord) (cad.Pose, bool) {
	if len(b) == 0 || b[0] > 1 {
		return cad.Pose{}, false
	}
	rotation := int(b[0]) * 72
	if len(b) < 33+rotation || b.real(25+rotation) != 1 {
		return cad.Pose{}, false
	}
	mat := cad.Identity4()
	if rotation != 0 {
		for i := range 9 {
			mat.M[i+i/3] = b.real(1 + 8*i)
		}
	}
	b = b[1+rotation:]
	for i := range 3 {
		mat.M[12+i] = 1000 * b.real(i*8)
	}
	p := cad.PoseFromMat4(mat)
	// Reject reflection, scale and shear before using an inverse transform.
	for i, x := range p.ToMat4().M {
		if !(math.Abs(x-mat.M[i]) <= 1e-9) {
			return cad.Pose{}, false
		}
	}
	return p, p.Pos.Len() <= 1e9
}

func (r swDisplayRecord) splitFaceLabels() []string {
	var labels []string
	for b := r.data; len(b) > 0; {
		i := bytes.Index(b, []byte{0xff, 0xfe, 0xff})
		if i < 0 {
			break
		}
		label, n := swUnicode(b[i:])
		if strings.HasPrefix(label, "mo") && strings.Contains(label, "SurfIdRep_c,") {
			labels = append(labels, label)
		}
		b = b[i+max(3, n):]
	}
	return labels
}

// The strip arrays are followed by edge annotations, the same counted face
// label as in DisplayLists, a table of vertex IDs and XYZ doubles, and a footer.
func swSplitFace(part *cad.Mesh, face int, b swRecord, version uint32, label string, span *swFaceRange) int {
	if len(b) < 8 || b.long(0) == 0 || b.long(0) > 1_000_000 {
		return 0
	}
	before := len(part.Tris)
	header := 8
	// Faces tessellated by later writers carry a versioned 32-byte
	// descriptor before the two counted strip arrays.
	if len(b) >= 40 && b.long(8) == 1 {
		if b.long(20)>>16 != 0x20 {
			return 0
		}
		if b.long(12) != 0 || b.long(16) != 0 || b.long(24) != 0 || b.long(28) != 0 || b.long(32) != 0 || b.long(36) != 0 {
			return 0
		}
		header = 40
	}
	end := swAppendDisplayFace(part, face, b[header:], int(b.long(4)))
	if end == 0 || len(part.Tris)-before != int(b.long(0)) {
		return 0
	}
	end += header
	// The validated strip ends in one float32 XYZ normal per vertex.
	span.normals = b[end-12*(len(part.Verts)-span.vertex) : end]
	attrs := b[end:]
	i := bytes.Index(attrs, []byte{0xff, 0xfe, 0xff})
	if i < 12 || !bytes.HasPrefix(attrs, swStripHeader) || attrs.long(i-12) != 1 || attrs.long(i-8) != version || attrs.long(i-4) != 0 {
		return 0
	}
	name, n := swUnicode(attrs[i:])
	if name != label || len(attrs) < i+n+10 {
		return 0
	}
	tail := attrs[i+n:]
	footer := 10 + 28*int(tail.long(2))
	if tail.word(0) != 0 || tail.long(6) != 0 || len(tail) < footer+16 || tail.long(footer) != 0 {
		return 0
	}
	return end + i + n + footer + 16
}
