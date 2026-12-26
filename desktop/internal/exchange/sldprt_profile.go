package exchange

import (
	"bytes"
	"encoding/binary"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Supported ResolvedFeatures layout. Every offset below is relative to a
// checked object, never to the file. MFC class definitions and embedded
// external references are variable length, so do not stride over them.
type swRecord []byte

func (b swRecord) word(at int) int    { return int(binary.LittleEndian.Uint16(b[at:])) }
func (b swRecord) long(at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }
func (b swRecord) real(at int) float64 {
	return math.Float64frombits(binary.LittleEndian.Uint64(b[at:]))
}

func swCoordinate(x float64) bool { return math.Abs(x) <= 1e7 }

// A class definition includes the schema version and a counted ASCII name.
// A cached type number by itself is not a definition.
func (b swRecord) definesClass(name string) bool {
	return len(b) >= 6+len(name) && b.long(0) == 0x0001ffff && b.word(4) == len(name) && string(b[6:6+len(name)]) == name
}

const swContourClass = "moContourChooser_c"

func swProfileTrailer(b swRecord, layout uint32) bool {
	if len(b) < 12 || b.long(4) != 0xffffffff || b.long(8) != 0 {
		return false
	}
	if b.long(0) == 4 {
		return true
	}
	// Selected regions follow the sketch plane in this layout. The original
	// sketch can be edited independently of the downstream region choice.
	return layout == 17000 && b.long(0) == 3 && len(b) >= 18 && b.long(12) > 0 && b.word(16) > 0 && b[18:].definesClass(swContourClass)
}

// The last transform can be a separate sketch-display alignment. Select
// the model-to-sketch transform preceding it, including its translation.
// Compact forms omit an identity rotation, not an arbitrary support.
func swPlane(b swRecord) (cad.Plane, bool) {
	var pl cad.Plane
	n := len(b)
	if n < 256 || b[n-1] != 0 {
		return pl, false
	}
	switch {
	case b.word(n-2) == 0 && b.real(n-11) == 1:
		n -= 2
	case b.real(n-9) == 1 && b.word(n-36) == 1 && b[n-34] == 0 && b.real(n-45) == 1:
		n -= 36
	case b.real(n-9) == 1 && b.word(n-108) == 1 && b[n-106] == 1 && b.real(n-117) == 1:
		n -= 108
	default:
		return pl, false
	}
	if b[n-1] != 0 || b.real(n-9) != 1 {
		return pl, false
	}
	pl = cad.PlaneXY()
	// Layout 14000 can store a reference to the standard top plane
	// (plane ID, creation stamp, reserved word, type) before its matrix.
	// Require the resulting transform to agree with that specific datum.
	top := b.long(49) == 14000 && b.long(n-120) == 3 && b.long(n-116) != 0 && b.word(n-112) == 0 && b.long(n-110) == 2
	switch {
	case b[n-106] == 1 && (top || b.long(n-122) == 1 && b.long(n-118) == 0 && b.long(n-114) == 0 && b.long(n-110) == 0):
		col := func(k int) cad.Vec3 {
			j := n - 105 + 8*k
			return cad.V3(b.real(j), b.real(j+24), b.real(j+48))
		}
		pl.XDir, pl.YDir = col(0), col(1)
		if !(math.Abs(pl.XDir.Len()-1) < 1e-10 && math.Abs(pl.YDir.Len()-1) < 1e-10 &&
			math.Abs(pl.XDir.Dot(pl.YDir)) < 1e-10 && pl.Normal().Dist(col(2)) < 1e-10) {
			return pl, false
		}
	case b[n-34] == 0 && (b.long(n-50) == 1 && b.long(n-46) == 0 && b.long(n-42) == 0 && b.long(n-38) == 0 ||
		b.long(n-38) == 3 && b.long(n-48) > 0):
		// Identity rotation on a datum plane or translated face.
	default:
		return pl, false
	}
	// SolidWorks stores metres, with the world-to-local axes in columns.
	// Apply the inverse rigid transform once and preserve the local points.
	pl.Origin = pl.XDir.Scale(-1000 * b.real(n-33)).
		Add(pl.YDir.Scale(-1000 * b.real(n-25))).Add(pl.Normal().Scale(-1000 * b.real(n-17)))
	if top && pl != cad.PlaneXZ() {
		return cad.Plane{}, false
	}
	return pl, swCoordinate(pl.Origin.Len())
}

func swProfileData(b swRecord) (swRecord, cad.Plane) {
	if len(b) < 153+256 {
		return nil, cad.Plane{}
	}
	headerSize := 169
	layout := b.long(49)
	if layout == 4700 && b.long(41) == 4700 {
		headerSize = 153
	} else if (layout != 14000 && layout < 15000) || layout > 19000 || b.long(57) != layout {
		return nil, cad.Plane{}
	}
	if len(b) < headerSize+256 || b.word(headerSize-12)&0x8000 == 0 {
		return nil, cad.Plane{}
	}
	// This trailer follows the sketch support. Requiring exactly one
	// recognized trailer prevents a missing matrix binding to another feature.
	tail := []byte{255, 255, 255, 255, 0, 0, 0, 0}
	var result swRecord
	var plane cad.Plane
	for at := headerSize + 256 + 4; at < len(b); {
		p := bytes.Index(b[at:], tail)
		if p < 0 {
			break
		}
		end := at + p - 4
		at += p + len(tail)
		if !swProfileTrailer(b[end:], b.long(49)) {
			continue
		}
		if pl, ok := swPlane(b[:end]); ok {
			if result != nil {
				return nil, cad.Plane{}
			}
			result, plane = b[headerSize:end], pl
		}
	}
	return result, plane
}

func swObjects(data swRecord, legacy bool) []swRecord {
	var starts []int
	prefix := []byte{255, 255, 31, 0, 3, 255, 255, 255, 255}
	if legacy {
		prefix[2], prefix[4] = 7, 1
	}
	for at := 4; at < len(data); {
		match := bytes.Index(data[at:], prefix)
		if match < 0 {
			break
		}
		start := at + match - 4
		at = start + 4 + len(prefix)
		e := data[start:]
		if len(e) >= 41 && e.long(17) == 0xbf800000 && e.long(35) == 0xbf800000 {
			if len(starts) >= 2048 {
				return nil
			}
			starts = append(starts, start)
		}
	}
	if len(starts) == 0 || starts[0] != 0 {
		return nil
	}
	objects := make([]swRecord, len(starts))
	starts = append(starts, len(data))
	for i := range objects {
		if starts[i+1]-starts[i] < 41 {
			return nil
		}
		e := data[starts[i]:starts[i+1]]
		if legacy && e.word(39) == 0 {
			// v4700 local objects omit the zero field after the scale.
			// Normalize just their headers to the common point/line layout.
			if len(e) < 60 {
				return nil
			}
			v := make(swRecord, len(e)+8)
			copy(v, e[:60])
			copy(v[68:], e[60:])
			e = v
		}
		objects[i] = e
	}
	return objects
}

type swPoint struct {
	p      cad.Vec2
	valid  bool
	origin bool
	ref    cad.PointRef
}

func swPointTable(objects []swRecord, origin []byte, legacy bool) []swPoint {
	points := make([]swPoint, len(objects))
	for i, e := range objects {
		if len(e) < 86 || e.word(31) != 1 || e.word(33) != 0 {
			return nil
		}
		if e.word(39) != 0 && e.word(39) < 0x8000 {
			return nil
		}
		if e.long(0) == 0xffffffff {
			continue
		}
		if e.word(39) != 0 {
			// Handle the model origin here. Other vertices require a typed
			// external reference and a matching relation in the next pass.
			if len(origin) > 0 {
				if j := bytes.Index(e, origin); j >= 0 {
					v := e[j+len(origin):]
					at := 27
					if legacy {
						at = 19
					}
					points[i].origin = len(v) >= at+18 && v.long(0) == 4 && v.real(11) == 1 && (legacy || v.real(19) == 0) && v.word(at) == 30 && v.real(at+2) == 0 && v.real(at+10) == 0
				}
			}
			continue
		}
		if e.real(52) != 1 || e.real(60) != 0 {
			return nil
		}
		p := cad.V2(e.real(70)*1000, e.real(78)*1000)
		if !swCoordinate(p.Len()) {
			return nil
		}
		points[i] = swPoint{p: p, valid: true}
	}
	return points
}

// The segment tables have separate handle spaces. Keep the original
// slot for every deleted/external record. A missing middle segment would
// otherwise silently change the target of every subsequent dimension.
type swGeometry struct {
	points      []swPoint
	lines, arcs []*cad.Entity
	faceAliases map[int]bool
}

func swSegments(objects []swRecord, n int) (int, bool) {
	length := func(previous swRecord) int { return int(previous.long(len(previous) - 10)) }
	count := length(objects[n-1])
	segments := objects[n:]
	if count <= 0 || count > len(segments) {
		return 0, false
	}
	lines := count
	if count != len(segments) {
		if length(segments[count-1]) != len(segments)-count {
			return 0, false
		}
	} else {
		// With an empty line table the arc table comes first.
		for _, e := range segments {
			if e.word(39) == 0 && e.long(0) != 0xffffffff {
				if len(e) < 92 {
					return 0, false
				}
				if e.long(84) == 1 || e.long(84) == 0xffffffff {
					lines = 0
				}
				break
			}
		}
	}
	for i, e := range segments {
		if tag := e.word(39); tag != 0 {
			if tag < 0x8000 {
				return 0, false
			}
			continue
		}
		size := 92
		if i >= lines {
			size = 112
		}
		switch {
		case i == len(segments)-1:
			// Other non-empty geometry tables (e.g. splines) are unsupported.
			if len(e) < size+24 || !bytes.Equal(e[size:size+24], make([]byte, 24)) {
				return 0, false
			}
		case i+1 == lines:
			if len(e) != size+12 {
				return 0, false
			}
		case len(e) != size:
			return 0, false
		}
	}
	return lines, true
}

// The segment tables reference zero-based point slots, not creation IDs.
// Every real arc has a signed orientation, a centre and four unused handles.
// Equal endpoints encode a full circle. Reject an incomplete sketch as a
// unit rather than publishing a plausible but broken contour.
func decodeSWProfile(doc *cad.Document, key *swKeyword, b swRecord, origin []byte, tags *swTags, external *[]swExternal) *cad.Sketch {
	data, plane := swProfileData(b)
	if data == nil {
		return nil
	}
	legacy := b.long(49) == 4700
	objects := swObjects(data, legacy)
	countAt := 159
	if legacy {
		countAt = 143
	}
	n := int(b.long(countAt))
	if n <= 0 || n >= len(objects) || len(objects)-n > 512 {
		return nil
	}
	if plane.Origin.Len() > 1e-9 {
		origin = nil
	}
	points := swPointTable(objects[:n], origin, legacy)
	if points == nil {
		return nil
	}
	sk := &cad.Sketch{ID: doc.NewID("sk"), Name: key.Name, Hidden: true, Support: "SOLIDWORKS 独立平面", Plane: plane, SolidWorks: key.source()}
	for _, name := range []string{"Front", "Top", "Right"} {
		std, _ := cad.StandardPlane(name)
		if plane.Origin.Len() < 1e-10 && plane.XDir.Dist(std.Plane.XDir) < 1e-12 && plane.YDir.Dist(std.Plane.YDir) < 1e-12 {
			sk.Support, sk.SupportRef = std.Label, &cad.SupportRef{Kind: "standard", ID: std.ID}
			break
		}
	}
	lines, ok := swSegments(objects, n)
	if !ok || legacy && lines != len(objects)-n {
		return nil
	}
	g := swGeometry{points: points, lines: make([]*cad.Entity, lines), arcs: make([]*cad.Entity, len(objects)-n-lines)}
	for slot, e := range objects[n:] {
		if legacy && e.word(39) != 0 {
			return nil
		}
		if e.word(39) != 0 || e.long(0) == 0xffffffff {
			continue // external edge or deleted entity
		}
		if len(e) < 92 || e.real(52) != 1 || e.real(60) != 0 || e.real(76) != -1 {
			return nil
		}
		a, b := e.word(68), e.word(70)
		if a >= n || b >= n || !points[a].valid || !points[b].valid {
			return nil
		}
		ent := &cad.Entity{ID: doc.NewID("e"), Construction: e.word(41)&9 != 0}
		refs := []int{a, b}
		switch e.long(84) {
		case 0, 1 << 16, 2 << 16:
			if slot >= lines || a == b || points[a].p.Dist(points[b].p) < 1e-6 {
				return nil
			}
			ent.Kind, g.lines[slot] = cad.EntityLine, ent
		case 1, 0xffffffff:
			if slot < lines || len(e) < 112 || e.long(90) != 0xfffffffe || e.long(94) != 0xfffffffe ||
				e.long(98) != 0xfffffffe || e.long(102) != 0xfffffffe {
				return nil
			}
			g.arcs[slot-lines] = ent
			c := e.word(88)
			if c >= n || !points[c].valid {
				return nil
			}
			r := points[c].p.Dist(points[a].p)
			if r < 1e-6 || math.Abs(points[c].p.Dist(points[b].p)-r) > 1e-7 {
				return nil
			}
			if a == b {
				ent.Kind, ent.Radius = cad.EntityCircle, r
				refs = []int{c}
			} else {
				ent.Kind, ent.CW = cad.EntityArc, e.long(84) == 0xffffffff
				refs = []int{c, a, b}
			}
		default:
			return nil
		}
		for i, id := range refs {
			p := &points[id]
			ent.Pts = append(ent.Pts, p.p)
			ref := cad.PointRef{Entity: ent.ID, Point: i}
			if p.ref.Entity == "" {
				p.ref = ref
			} else {
				sk.Constraints = append(sk.Constraints, &cad.Constraint{ID: doc.NewID("k"), Kind: cad.Coincident, A: p.ref, B: ref})
			}
		}
		sk.Entities = append(sk.Entities, ent)
	}
	if len(sk.Entities) == 0 {
		return nil
	}
	// The attribute region follows the last segment, inside the same
	// support record. Its recovery never changes the original coordinates.
	g.attributes(doc, sk, objects, tags, external, b)
	return sk
}
