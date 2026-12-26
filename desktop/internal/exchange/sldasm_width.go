package exchange

import (
	"bytes"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type swMateSide struct {
	component     string
	first, second cad.TopoID
}

type swMateKey struct {
	kind cad.MateKind
	a, b swMateSide
}

func swMateIdentity(m *cad.Mate) swMateKey {
	side := func(ref cad.MateRef, other *cad.MateRef) swMateSide {
		s := swMateSide{component: ref.ComponentID, first: ref.TopoID}
		if other != nil {
			s.first, s.second = min(ref.TopoID, other.TopoID), max(ref.TopoID, other.TopoID)
		}
		return s
	}
	a, b := side(m.RefA, m.RefC), side(m.RefB, m.RefD)
	if a.component > b.component {
		a, b = b, a
	}
	return swMateKey{m.Kind, a, b}
}

// Limit recovery to the observed all-zero width trailer after two empty
// strings. The two actual midplanes must also coincide at the saved poses.
func (r swMateRecord) centeredWidth(names map[string]*cad.ResolvedComponent, build *cad.AssemblyBuildResult, display map[*cad.ResolvedComponent]*swSplitPart) *cad.Mate {
	b := r.data
	trailer := [26]byte{255, 254, 255, 0, 255, 254, 255, 0}
	if !r.catalog || r.layout != 16000 || len(b) < 176+len(trailer) || b.long(168) != 4 || b.long(172) != 0 || !bytes.HasSuffix(b, trailer[:]) {
		return nil
	}
	b = b[176 : len(b)-len(trailer)]
	var refs [4]cad.MateRef
	var slots [4]int
	var order [4]uint32
	for i := range refs {
		// Four cached plane wrappers, each with one component path. Advance
		// by the counted fields and ordinal, never scan for another plane.
		if len(b) < 105 || b.long(6) != 2 {
			return nil
		}
		tags := [4]int{b.word(0), b.word(2), b.word(4)}
		label, n := swUnicode(b[105:])
		if !strings.HasPrefix(label, "mo") || !strings.Contains(label, "SurfIdRep_c,") || len(b) < 109+n || b.long(105+n) != 1 {
			return nil
		}
		b = b[109+n:]
		name, n := swUnicode(b)
		rc := names[name]
		if rc == nil || n == 0 {
			return nil
		}
		b = b[n:]
		start := swSupportStart(b)
		if start == 0 || start != 359+72*int(b[8]) || len(b) < start+51 {
			return nil
		}
		tags[3] = b.word(start)
		for j, tag := range tags {
			if tag <= 0x8000 || tag == 0xffff || i > 0 && tag != slots[j] {
				return nil
			}
		}
		slots = tags
		s, ok := r.support(b, rc.Comp.Pose)
		if !ok {
			return nil
		}
		s.display, s.label = display[rc], label
		if refs[i], ok = s.bind(rc); !ok {
			return nil
		}
		second := start + 2 + 241 + int(b[start+50])*72
		ordinal := second + 106
		if i == 3 {
			ordinal += 2
		}
		if len(b) < ordinal+4 || b[second+48] != 0 || !swMatchesCompactPose(b[second+48:second+81], cad.IdentityPose()) || !bytes.Equal(b[second+81:ordinal], make([]byte, ordinal-second-81)) {
			return nil
		}
		order[i] = b.long(ordinal)
		b = b[ordinal+4:]
	}
	if len(b) < 2 || b.word(0) != slots[0] {
		return nil
	}
	// Both observed serialization orders have an independent check in
	// the component identities. Native width pairs are A/C and B/D.
	switch order {
	case [4]uint32{1, 2, 3, 4}:
		refs[1], refs[2] = refs[2], refs[1]
	case [4]uint32{2, 1, 3, 4}:
	default:
		return nil
	}
	m := &cad.Mate{Name: r.name, Kind: cad.MateWidth, Alignment: "aligned", RefA: refs[0], RefB: refs[1], RefC: &refs[2], RefD: &refs[3]}
	if m.RefA.ComponentID == m.RefB.ComponentID || m.RefA.ComponentID != m.RefC.ComponentID || m.RefB.ComponentID != m.RefD.ComponentID || m.RefreshReferences(build.ByID) != nil {
		return nil
	}
	if m.RefA.LocalNormal.Dot(m.RefC.LocalNormal) >= 0 || m.RefB.LocalNormal.Dot(m.RefD.LocalNormal) >= 0 {
		return nil
	}
	var normal cad.Vec3
	var station [4]float64
	for i, ref := range []*cad.MateRef{&m.RefA, &m.RefB, m.RefC, m.RefD} {
		pose := build.ByID[ref.ComponentID].Comp.Pose
		n := pose.TransformDir(ref.LocalNormal)
		if i == 0 {
			normal = n
		} else if !(n.Cross(normal).Len() <= 1e-8) {
			return nil
		}
		if i == 1 && normal.Dot(n) < 0 {
			m.Alignment = "antiAligned"
		}
		station[i] = pose.TransformPoint(ref.LocalPoint).Dot(normal)
	}
	if !(math.Abs(station[0]-station[2]) > 1e-6 && math.Abs(station[1]-station[3]) > 1e-6 &&
		math.Abs((station[0]+station[2])-(station[1]+station[3])) <= 2e-6) {
		return nil
	}
	return m
}
