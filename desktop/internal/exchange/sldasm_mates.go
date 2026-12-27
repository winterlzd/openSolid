package exchange

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// SolidWorksMate links a verified source record to its editable native mate.
// Do not retain any source paths, object streams or component transforms here.
type SolidWorksMate struct {
	SourceID uint32       `json:"sourceId"`
	ID       string       `json:"id"`
	Kind     cad.MateKind `json:"kind"`
}

type swMateRecord struct {
	id          uint32
	name        string
	kind        cad.MateKind
	data        swRecord
	layout      uint32
	classTag    int // cached MFC class tag, zero for inline class definitions
	declaration string
	catalog     bool
}

// MatesList uses an MFC object table. Require the initial slot or a verified
// sequence of class definitions and references, never the displayed name.
func swMateRecords(b swRecord, version string) []swMateRecord {
	if len(b) < 12 || b.long(0) == 0 || b.long(0) >= 0x7fff || b.word(4) == 0 || b.word(4) > 256 {
		return nil
	}
	var layout uint32
	switch version {
	case "14000":
		layout = 14000
	case "15000":
		layout = 15000
	case "16000":
		layout = 16000
	case "17000":
		layout = 17000
	case "19000":
		layout = 19000
	default:
		return nil
	}
	classes := map[string]cad.MateKind{
		"moMateConcentric": cad.MateConcentric, "moMateCoincident": cad.MateCoincident,
		"moMateDistanceDim_c": cad.MateDistance, "moMateParallel": cad.MateParallel,
		"moMatePerpendicular": cad.MatePerpendicular,
	}
	if layout == 16000 {
		// Require independent identity and mode checks before using a width.
		classes["moMateWidth"] = ""
	}
	if layout == 17000 {
		// An InPlace group counts once. Its nested planar constraints are
		// not independent top-level mates.
		classes = map[string]cad.MateKind{"moMateInPlace": "", "moMateConcentric": cad.MateConcentric}
	}
	var records []swMateRecord
	seen := map[uint32]bool{}
	var headerClass int
	for at := 6; at+4 <= len(b); {
		i := bytes.Index(b[at:], []byte{0xff, 0xfe, 0xff})
		if i < 0 {
			break
		}
		i += at
		at = i + 3
		if i < 10 || i+4 > len(b) || b[i+3] == 0 || b[i+3] > 128 || b.word(i-2)&0x8000 == 0 {
			continue
		}
		end := i + 4 + 2*int(b[i+3])
		if end+53 > len(b) || b.long(end) != 256 {
			continue
		}
		if layout == 14000 || layout == 16000 {
			// The common header class slot belongs to the file's object
			// table. Both copies of the layout number must be present.
			if end+61 > len(b) || b.long(end+4) != 0x40000000 || b.long(end+49) != layout || b.long(end+57) != layout {
				continue
			}
			tag := b.word(i - 2)
			if tag == 0x8000 || tag == 0xffff || headerClass != 0 && headerClass != tag {
				return nil
			}
			headerClass = tag
		} else if layout == 17000 {
			if end+61 > len(b) || b.word(i-2) != 0x8008 || b.long(end+57) != layout ||
				!(b.long(end+4) == 0x40000000 && b.long(end+49) == layout || b.long(end+4) == 0xc0000000 && b.long(end+49) == 0) {
				continue
			}
		} else if b.long(end+4) != 0xc0000000 || b.long(end+49) != layout {
			continue
		}
		name, _ := swUnicode(b[i:])
		id := b.long(end + 8)
		if !validSWLabel(name) || strings.ContainsAny(name, "/\\\uFFFD") || id == 0 || id > math.MaxInt32 || seen[id] || len(records) >= b.word(4) {
			return nil
		}
		seen[id] = true
		var kind cad.MateKind
		var declaration string
		start := i - 4
		tag := b.word(start)
		if layout != 17000 && tag == 0x8000|int(b.long(0)) && len(records) > 0 {
			kind = records[0].kind
		} else {
			for class, k := range classes {
				j := i - 2 - len(class) - 6
				if j >= 6 && b[j:i-2].definesClass(class) {
					kind, start, tag, declaration = k, j, 0, class
					break
				}
			}
		}
		if len(records) == 0 && start != 6 {
			return nil
		}
		if n := len(records); n > 0 {
			prev := &records[n-1]
			length := start - (len(b) - len(prev.data))
			if length < 128 {
				return nil
			}
			prev.data = prev.data[:length]
		}
		records = append(records, swMateRecord{id: id, name: name, kind: kind, data: b[end:], layout: layout, classTag: tag, declaration: declaration})
		at = end + 53
	}
	if len(records) != b.word(4) || len(records[len(records)-1].data) < 128 {
		return nil
	}
	if layout == 16000 || layout == 17000 {
		verifySWCylinderClasses(records, 0x8000|int(b.long(0)))
	}
	return records
}

type swMateSupport struct {
	point, normal cad.Vec3 // saved world coordinates, mm
	radius        float64
	trimmedAxis   bool
	display       *swSplitPart
	label         string
}

func swSupportStart(b swRecord) int {
	if len(b) < 320 || b.long(0) != 0 || b.long(4) != 1 || b[8] > 1 {
		return 0
	}
	marker := []byte{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	i := bytes.Index(b[320:min(len(b), 512)], marker)
	if i < 0 {
		return 0
	}
	return i + 320 + len(marker)
}

// The selected support is stored twice, separated by display attributes.
// Read both copies relative to the reference, never by searching for a
// plausible radius, plane or distance somewhere else in the assembly.
func (r swMateRecord) support(b swRecord, current cad.Pose) (swMateSupport, bool) {
	var s swMateSupport
	i := swSupportStart(b)
	if i == 0 {
		return s, false
	}
	stride, size := 144, 56
	if r.kind != cad.MateConcentric {
		stride, size = 237, 48
		if i+6 > len(b) {
			return s, false
		}
		const pl = "moAbsoluteRefPlnData_c"
		if b[i:].definesClass(pl) {
			i += 6 + len(pl)
		} else if b.word(i)&0x8000 != 0 && b.word(i) != 0xffff {
			i += 2
		} else {
			return s, false
		}
	}
	if r.layout == 19000 || r.layout == 17000 || r.layout == 16000 {
		stride += 4
	}
	if i+stride+size > len(b) {
		return s, false
	}
	s.point = cad.V3(b.real(i), b.real(i+8), b.real(i+16)).Scale(1000)
	s.normal = cad.V3(b.real(i+24), b.real(i+32), b.real(i+40))
	if (r.layout == 14000 || r.layout == 16000) && r.kind != cad.MateConcentric && (b[i+48] != 0 || r.catalog) {
		if !s.matchesTransformedPlane(b[i:], stride) {
			return s, false
		}
		if r.catalog && !swMatchesCompactPose(b[8:], current) {
			// When the component itself has since moved, both stored changes
			// must agree on the saved position of the entire directed plane.
			prior, ok := swCompactPose(b[8:])
			if !ok || r.layout != 16000 {
				return s, false
			}
			change := current.Mul(prior.Inverse())
			j := i + stride + int(b[i+48])*72
			point := cad.V3(b.real(j), b.real(j+8), b.real(j+16)).Scale(1000)
			normal := cad.V3(b.real(j+24), b.real(j+32), b.real(j+40))
			if !(change.TransformPoint(s.point).Dist(point) <= 1e-7 && change.TransformDir(s.normal).Dist(normal) <= 1e-9) {
				return s, false
			}
			s.point, s.normal = point, normal
		}
	} else if r.layout == 14000 && r.catalog && r.kind == cad.MateConcentric {
		// A few arithmetic ulps can differ in the two copies. Do not
		// accept a displaced axis or infer its old placement from a gap.
		if !swMatchesCompactPose(b[8:], current) {
			return s, false
		}
		for k := 0; k < size; k += 8 {
			if !(math.Abs(b.real(i+k)-b.real(i+stride+k)) <= 1e-12) {
				return s, false
			}
		}
	} else if r.layout == 16000 && r.kind == cad.MateConcentric {
		// The first copy uses the component placement in the reference.
		// Transform through part coordinates into the saved instance pose.
		// The second copy must match the entire point, directed axis and radius.
		prior, ok := swCompactPose(b[8:])
		j := i + stride
		if !ok || !bytes.Equal(b[i+48:i+size], b[j+48:j+size]) {
			return s, false
		}
		change := current.Mul(prior.Inverse())
		point := cad.V3(b.real(j), b.real(j+8), b.real(j+16)).Scale(1000)
		normal := cad.V3(b.real(j+24), b.real(j+32), b.real(j+40))
		if !(change.TransformPoint(s.point).Dist(point) <= 1e-7 && change.TransformDir(s.normal).Dist(normal) <= 1e-9) {
			return s, false
		}
		s.point, s.normal = point, normal
	} else if r.layout == 17000 && r.kind == cad.MateConcentric {
		// This layout can use a different station on the same directed line.
		j := i + stride
		other := cad.V3(b.real(j), b.real(j+8), b.real(j+16)).Scale(1000)
		if !bytes.Equal(b[i+24:i+size], b[j+24:j+size]) || !(other.Len() <= 1e7 && other.Sub(s.point).Cross(s.normal).Len() <= 1e-8) {
			return s, false
		}
		s.trimmedAxis = true
	} else if !bytes.Equal(b[i:i+size], b[i+stride:i+stride+size]) {
		return s, false
	}
	if r.kind == cad.MateConcentric {
		s.radius = b.real(i+48) * 1000
		if !(s.radius > 1e-6 && s.radius < 1e6) || b.long(i+56) != 1 {
			return s, false
		}
	}
	return s, s.point.Len() <= 1e7 && math.Abs(s.normal.Len()-1) < 1e-9
}

// The compact transform maps the second plane into the first one's frame.
// Pure translations omit the entire rotation matrix.
func (s swMateSupport) matchesTransformedPlane(b swRecord, stride int) bool {
	change, ok := swCompactPose(b[48:])
	old := stride + 72*int(b[48])
	if !ok || change.Pos.Len() > 1e7 || len(b) < old+48 {
		return false
	}
	vec := func(i int) cad.Vec3 { return cad.V3(b.real(i), b.real(i+8), b.real(i+16)) }
	point := change.TransformPoint(vec(old).Scale(1000))
	return point.Dist(s.point) <= 1e-7 && change.TransformDir(vec(old+24)).Dist(s.normal) <= 1e-9
}

// Both halves of a periodic wall may have independent face IDs. Only
// collapse them for an axis reference when two opposite generators join
// those exact faces. Two separate coaxial bores are ambiguous.
func swSharedCylinder(t *cad.Tessellation, a, b cad.FaceGroup) bool {
	if a.ID == b.ID {
		return false
	}
	var offsets []cad.Vec3
	for _, e := range t.EdgeGroups {
		if e.FaceIDs != [2]cad.TopoID{a.ID, b.ID} && e.FaceIDs != [2]cad.TopoID{b.ID, a.ID} {
			continue
		}
		v := e.End.Sub(e.Start)
		// The two seams often share a topological edge key. We need both
		// generators as a set and never persist either ambiguous edge ID.
		if e.CurveKind != "line" || !(v.Len() >= 1e-7 && v.Unit().Cross(a.Normal).Len() <= 1e-8) {
			return false
		}
		u := e.Start.Sub(a.Origin)
		u = u.Sub(a.Normal.Scale(u.Dot(a.Normal)))
		if len(offsets) >= 2 || !(math.Abs(u.Len()-a.Radius) <= 1e-6) {
			return false
		}
		offsets = append(offsets, u)
	}
	return len(offsets) == 2 && offsets[0].Add(offsets[1]).Len() < 1e-6
}

func (s swMateSupport) bind(rc *cad.ResolvedComponent) (cad.MateRef, bool) {
	var ref cad.MateRef
	if rc == nil || rc.Comp == nil || len(rc.LocalTess) != 1 || rc.LocalTess[0] == nil || rc.Comp.Suppressed || rc.ConfigurationError != "" {
		return ref, false
	}
	if rc.PartBuild != nil && rc.PartBuild.ImportedMetrics != nil {
		if m := rc.PartBuild.ImportedMetrics; m.Solids != 1 || m.SurfaceFaces != 0 {
			return ref, false
		}
	}
	t := rc.LocalTess[0]
	var hits []cad.FaceGroup
	for _, f := range t.FaceGroups {
		if s.radius > 0 && f.SurfaceKind != cad.SurfaceCylinder || s.radius == 0 && (!f.Planar || f.SurfaceKind != cad.SurfacePlane) {
			continue
		}
		delta := rc.Comp.Pose.TransformPoint(f.Origin).Sub(s.point)
		n := rc.Comp.Pose.TransformDir(f.Normal)
		if !isFiniteFloat64(delta.Len()) || !isFiniteFloat64(f.Radius) || !isFiniteFloat64(f.BRepArea) {
			return ref, false
		}
		if n.Cross(s.normal).Len() > 1e-8 || math.Abs(f.Radius-s.radius) > 1e-6 {
			continue
		}
		if s.radius > 0 && delta.Cross(s.normal).Len() > 1e-6 || s.radius == 0 && math.Abs(delta.Dot(s.normal)) > 1e-6 {
			continue
		}
		if f.Disconnected || f.ID == "" || !(f.BRepArea > 0 && math.Abs(n.Len()-1) < 1e-8) || len(hits) >= 32 {
			return ref, false
		}
		hits = append(hits, f)
	}
	if len(hits) == 0 {
		return ref, false
	}
	if len(hits) > 1 {
		seam := s.radius > 0 && len(hits) == 2 && swSharedCylinder(t, hits[0], hits[1])
		if !seam && !(s.trimmedAxis && swCommonCylinderCaps(t, hits)) {
			hits = s.display.matchFace(s.label, t, hits)
			if len(hits) == 0 {
				return ref, false
			}
		}
	}
	ref = cad.MateRef{ComponentID: rc.Comp.ID, RefKind: "face", TopoID: hits[0].ID}
	if s.radius > 0 {
		ref.RefKind = "axis"
		for _, hit := range hits[1:] {
			ref.TopoID = min(ref.TopoID, hit.ID)
		}
	}
	return ref, true
}

// The driving value occurs twice (in metres). A truncated second copy
// must not turn a saved position into a new driving dimension.
func (r swMateRecord) distanceMM() (float64, bool) {
	dim := []byte{255, 254, 255, 2, 'D', 0, '1', 0}
	b := r.data
	i := bytes.Index(b, dim)
	if i < 0 || i+85 > len(b) || bytes.Contains(b[i+8:], dim) || b.real(i+8) != 2 || b.long(i+16) != 0xffffffff {
		return 0, false
	}
	d := 1000 * b.real(i+30)
	return d, d > 0 && math.Abs(d-1000*b.real(i+77)) < 1e-6
}

func (r swMateRecord) match(names map[string]*cad.ResolvedComponent, build *cad.AssemblyBuildResult, display map[*cad.ResolvedComponent]*swSplitPart) *cad.Mate {
	if r.kind == "" {
		return nil
	}
	if r.kind == cad.MateWidth {
		return r.centeredWidth(names, build, display)
	}
	m := &cad.Mate{Name: r.name, Kind: r.kind, Alignment: "aligned"}
	refs := []*cad.MateRef{&m.RefA, &m.RefB}
	var points, normals [2]cad.Vec3
	var count int
	b := r.data
	var previous string
	for at := 0; at+4 <= len(b); {
		i := bytes.Index(b[at:], []byte{0xff, 0xfe, 0xff})
		if i < 0 {
			break
		}
		i += at
		text, n := swUnicode(b[i:])
		// The surface identifier must immediately precede this one-component
		// reference. Never search elsewhere in the mate for a usable label.
		label := ""
		if i == at+4 {
			label = previous
		}
		previous = text
		at = i + max(n, 4)
		if !strings.Contains(text, "@") {
			continue
		}
		rc := names[text]
		if count == 2 || rc == nil || i < 4 || b.long(i-4) != 1 {
			return nil
		}
		s, ok := r.support(b[at:], rc.Comp.Pose)
		if !ok {
			return nil
		}
		if display[rc] != nil && (s.radius > 0 || r.catalog || swMatchesCompactPose(b[at+8:], rc.Comp.Pose)) {
			s.display, s.label = display[rc], label
		}
		ref, ok := s.bind(rc)
		if !ok {
			return nil
		}
		*refs[count] = ref
		count++
	}
	if count != 2 || m.RefA.ComponentID == m.RefB.ComponentID || m.RefreshReferences(build.ByID) != nil {
		return nil
	}
	for i, ref := range refs {
		pose := build.ByID[ref.ComponentID].Comp.Pose
		points[i], normals[i] = pose.TransformPoint(ref.LocalPoint), pose.TransformDir(ref.LocalNormal)
	}
	// Orientation mates constrain the plane normals only. A nonzero offset
	// is admissible, but both saved planes must still have unique face IDs.
	if r.kind == cad.MatePerpendicular {
		if !(math.Abs(normals[0].Dot(normals[1])) <= 1e-8) {
			return nil
		}
		return m
	}
	if !(normals[0].Cross(normals[1]).Len() <= 1e-8) {
		return nil
	}
	if normals[0].Dot(normals[1]) < 0 {
		m.Alignment = "antiAligned"
	}
	if r.kind == cad.MateParallel {
		return m
	}
	delta := points[1].Sub(points[0])
	if r.kind == cad.MateConcentric {
		if delta.Cross(normals[0]).Len() > 1e-6 {
			return nil
		}
	} else {
		gap := delta.Dot(normals[0])
		if r.kind == cad.MateDistance {
			d, ok := r.distanceMM()
			if !ok {
				return nil
			}
			m.Value, m.Flip = d, gap < 0
		}
		if math.Abs(math.Abs(gap)-m.Value) > 1e-6 {
			return nil
		}
	}
	return m
}

// A renamed assembly may still use its creation name in component references.
// Match the XML root path, current model name and both creation stamps in the
// configuration manager. Never strip the @assembly qualifier from a reference.
func swMateRootAlias(b swRecord, root *swSourceFile, name string) string {
	const class = "moExtObject_c"
	if root == nil || root.Path == "" || root.Created == "" || root.Created == "0" {
		return ""
	}
	path := swString(root.Path)
	i := bytes.Index(b, path)
	if i < 0 || bytes.Count(b, path) != 1 || i+len(path)+2 > len(b) {
		return ""
	}
	b = b[i+len(path):]
	tag := b.word(0)
	current, n := swUnicode(b[2:])
	if tag <= 0x8000 || tag == 0xffff || n == 0 || current != name || 2+n+7 > len(b) {
		return ""
	}
	b = b[2+n:]
	if b.word(0) != 3 || b[2] != 0 || strconv.FormatUint(uint64(b.long(3)), 10) != root.Created {
		return ""
	}
	i = bytes.Index(b, []byte(class))
	if i < 13 || i > 512 || bytes.Count(b, []byte(class)) != 1 || !b[i-6:].definesClass(class) {
		return ""
	}
	old := b[i+len(class):]
	if len(old) < 8 || old.word(0) != tag || old.long(2) != 0xfffeff || old.word(6) != tag {
		return ""
	}
	alias, n := swUnicode(old[8:])
	if !validSWLabel(alias) || alias == name || strings.ContainsAny(alias, "@/\\\uFFFD") || 8+n+7 > len(old) || !bytes.Equal(old[8+n:8+n+7], b[:7]) {
		return ""
	}
	return alias
}

func recoverSWMates(doc *cad.AssemblyDoc, model *swAssemblyModel, report *SolidWorksAssemblyReport, records []swMateRecord, alias string, split map[*SolidWorksOccurrence]*swSplitPart, load *cad.AssemblyLoad) error {
	if len(records) == 0 || report.Stale || report.Flexible || report.HasAssemblyFeatures || report.Missing+report.Unsupported > 0 || len(model.Refs) != len(doc.Components) {
		return fmt.Errorf("缺少可核对的配合记录，或装配配置不完整、过期、包含柔性或加工。可普通打开保留固定姿态")
	}
	build := load.Rebuild(doc, nil)
	names := map[string]*cad.ResolvedComponent{}
	display := map[*cad.ResolvedComponent]*swSplitPart{}
	for i, r := range model.Refs {
		c := doc.Components[i]
		if len(split) == len(model.Refs) && len(report.Instances) == len(model.Refs) {
			display[build.ByID[c.ID]] = split[report.Instances[i]]
		}
		for _, root := range []string{model.Name, alias} {
			if root == "" {
				continue
			}
			key := r.Name + "-" + r.Number + "@" + root
			if _, found := names[key]; found || !swConfigID(r.Number) || c.Suppressed || c.EmbeddedPart == nil || strings.Count(key, "@") != 1 || strings.ContainsAny(key, "/\\") {
				names[key] = nil
			} else {
				names[key] = build.ByID[c.ID]
			}
		}
	}
	// A saved list can contain the same constraint twice, including with the
	// selection order reversed. Keep one editable mate for the verified pair.
	seen := make(map[swMateKey]bool)
	for _, r := range records {
		if m := r.match(names, build, display); m != nil {
			key := swMateIdentity(m)
			if seen[key] {
				continue
			}
			seen[key] = true
			m.ID = doc.NewID("m")
			doc.Mates = append(doc.Mates, m)
			report.RecoveredMates = append(report.RecoveredMates, SolidWorksMate{r.id, m.ID, m.Kind})
		}
	}
	if len(doc.Mates) == 0 {
		return fmt.Errorf("没有能与两个活动零件的解析面及保存位置核对的配合。可普通打开保留固定姿态")
	}
	// All imported components stay fixed. Reject a solution which would
	// require moving even one of them to satisfy a recovered mate.
	result := cad.SolveAssembly(doc, cad.AssemblySolveOptions{})
	if !result.Converged || !(result.MaxResid <= 1e-6) {
		return fmt.Errorf("配合求解与装配的原始位置不一致")
	}
	return doc.ValidateStructure()
}
