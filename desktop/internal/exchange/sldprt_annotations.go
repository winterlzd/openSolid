package exchange

import (
	"bytes"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Sketch display objects are separate from the solver records. Only use
// a display anchor after its local handle, type, units, value and support
// all agree with a dimension already accepted by the geometry reader.
type swLabelKey struct {
	radial bool
	slot   int
}

type swLabel struct {
	key                swLabelKey
	kind, owner, class int
	value              float64
	world              cad.Vec3
}

func restoreSWLabelPositions(sk *cad.Sketch, b swRecord, dims map[string]swAttribute) {
	if len(b) < 53 || b.long(49) != 19000 || len(dims) == 0 || sk.SolidWorks == nil {
		return
	}
	marker := []byte{0x38, 0x4a, 0, 0, 0, 0, 0, 0, 0x80, 0, 8, 0}
	labels := map[swLabelKey]swLabel{}
	classes := map[bool]int{}
	owner := 0
	for at, count := 31, 0; at < len(b); count++ {
		next := bytes.Index(b[at:], marker)
		if next < 0 {
			break
		}
		if count >= 256 {
			return
		}
		i := at + next
		at = i + len(marker)
		if !bytes.Equal(b[i-31:i-22], []byte{0xff, 0xff, 0, 0, 3, 0xff, 0xff, 0xff, 0xff}) {
			continue
		}
		x, ok := swDisplayLabel(b[i:])
		if !ok {
			continue
		}
		if owner != 0 && owner != x.owner {
			return
		}
		owner = x.owner
		if x.class != 0xffff {
			if v := classes[x.key.radial]; v != 0 && v != x.class || classes[!x.key.radial] == x.class {
				return
			}
			classes[x.key.radial] = x.class
		}
		if _, dup := labels[x.key]; dup {
			labels[x.key] = swLabel{}
		} else {
			labels[x.key] = x
		}
	}
	for _, c := range sk.Constraints {
		d, ok := dims[c.SourceDimension]
		if !ok || d.kind == 0 || !c.IsDimension() || !c.Driving {
			continue
		}
		x := labels[swLabelKey{d.kind == 3 || d.kind == 15, d.slot}]
		if x.kind != d.kind || !(math.Abs(x.value-d.value) <= 1e-10) || !swCoordinate(x.world.Len()) {
			continue
		}
		p := sk.Plane.ToLocal(x.world)
		gap := x.world.Sub(sk.Plane.ToWorld(p)).Len()
		// This layout puts the text either on the plane or on its
		// 0.1 mm display layer. Never project an arbitrary 3D annotation.
		if !cad.ValidLabelPosition(p) || !(gap <= 1e-5 || math.Abs(gap-.1) <= 1e-5) {
			continue
		}
		if sk.SolidWorks.LabelPositions == nil {
			sk.SolidWorks.LabelPositions = map[string]cad.Vec2{}
		}
		sk.SolidWorks.LabelPositions[d.name] = p
		c.Pos, c.LabelPlaced = p, true
	}
}

// b is based at the version field of one moDisplay*Dim object. Both
// inline MFC class definitions and references to earlier definitions
// occur in the same feature. Ignore feature dimensions and rich text.
func swDisplayLabel(b swRecord) (swLabel, bool) {
	var x swLabel
	if len(b) < 511 || b.long(373) != 0xfffeff || b.long(505) != 1 {
		return x, false
	}
	prefix := ""
	switch b.long(401) {
	case 18:
		x.kind = 1
	case 13:
		x.kind = 2
	case 20:
		x.kind, prefix = 3, "R"
	case 17:
		x.kind, prefix = 15, "<MOD-DIAM>"
	default:
		return x, false
	}
	x.world = cad.Vec3{X: b.real(377) * 1000, Y: b.real(385) * 1000, Z: b.real(393) * 1000}
	x.key.radial = prefix != ""
	x.class = b.word(509)
	j := 511
	if x.class == 0xffff {
		name := "moSkDimHandleValG2_c"
		if x.key.radial {
			name = "moSkDimHandleRadial_c"
		}
		if len(b) < j+4+len(name) || b.word(j) != 1 || b.word(j+2) != len(name) || string(b[j+4:j+4+len(name)]) != name {
			return x, false
		}
		j += 4 + len(name)
	} else if x.class <= 0x8000 {
		return x, false
	}
	k := len(prefix) * 2
	if j+78+363+k > len(b) {
		return x, false
	}
	h := b[j+78:]
	x.owner, x.key.slot = h.word(29), int(h.long(31))
	if h.long(0) != 19000 || h.long(19) != 0xffffffff || x.owner == 0 || x.owner >= 0x8000 || x.key.slot > 65535 ||
		h.word(35) != 1 || h.long(37) != 1 || h.long(41) != 0xfffeff|uint32(len(prefix))<<24 {
		return x, false
	}
	for i := range len(prefix) {
		if h.word(45+2*i) != int(prefix[i]) {
			return x, false
		}
	}
	for _, offset := range []int{45, 49, 53} {
		if h.long(k+offset) != 0xfffeff {
			return x, false
		}
	}
	if h.long(k+339) != 8 || h.long(k+343) != 16 || h.long(k+347) != 1 || h.long(k+351) != 1 {
		return x, false
	}
	x.value = h.real(k + 355)
	return x, true
}
