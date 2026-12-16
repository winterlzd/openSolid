package exchange

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Synthetic part-local reference. The counted type and source token need
// not occur at a fixed offset. Never embed a customer's model in tests.
func swTestExternal(kind string, handles ...uint32) swRecord {
	u := binary.LittleEndian
	b := make(swRecord, 47)
	u.PutUint16(b[39:], 0x8123)
	for _, n := range handles {
		rec := make([]byte, 20)
		u.PutUint16(rec, 0x8690)
		u.PutUint16(rec[4:], 0x8542)
		u.PutUint16(rec[6:], 0x263)
		u.PutUint32(rec[8:], 33)
		u.PutUint32(rec[12:], 0xfeda1234)
		u.PutUint32(rec[16:], n)
		b = append(b, rec...)
	}
	b = append(b, 255, 254, 255, byte(len(kind)))
	for _, ch := range kind {
		b = append(b, byte(ch), 0)
	}
	tail := make([]byte, 65)
	tail[0] = 4
	u.PutUint64(tail[11:], math.Float64bits(1))
	u.PutUint16(tail[29:], 1)
	u.PutUint64(tail[35:], math.Float64bits(-1))
	u.PutUint16(tail[47:], 2)
	for n := 49; n < 65; n += 4 {
		u.PutUint32(tail[n:], 0xfffffffe)
	}
	return append(b, tail...)
}

func TestSWExternalCurveAndToken(t *testing.T) {
	u := binary.LittleEndian
	points := []swPoint{{p: cad.V2(5, 0), valid: true}, {p: cad.V2(0, 5), valid: true}, {valid: true}}
	b := swTestExternal("Edge", 1, 7)
	e, owner := swExternalCurve(b, points, true, "edge")
	if e == nil || !e.Construction || e.Kind != cad.EntityLine || owner.source != 33 || owner.cap != 1 || len(owner.handles) != 2 {
		t.Fatal(e, owner)
	}
	if _, o := swExternalTail(swTestExternal("Face", 0, 9, 1), "face"); o.cap != -2 {
		t.Fatal(o)
	}
	if _, o := swExternalTail(swTestExternal("Edge", 9), "edge"); o.cap != -1 {
		t.Fatal(o)
	}
	if _, o := swExternalTail(swTestExternal("Edge", 0xffffffff), "edge"); o.source != 0 {
		t.Fatal(o)
	}
	if x, _ := swExternalTail(append(bytes.Clone(b), b...), "edge"); x != nil {
		t.Fatal("duplicate type accepted")
	}
	if x, _ := swExternalTail(b, "face"); x != nil {
		t.Fatal("wrong type")
	}
	u.PutUint32(b[len(b)-65+43:], 0xffffffff)
	e, _ = swExternalCurve(b, points, false, "edge")
	if e == nil || e.Kind != cad.EntityArc || !e.CW || e.RadiusAt() != 5 {
		t.Fatal(e)
	}
	for i := 0; i < len(b); i++ {
		if e, _ = swExternalCurve(b[:i], points, false, "edge"); e != nil {
			t.Fatal("truncation", i)
		}
	}
	for _, at := range []int{39, 65 - 27, 65 - 47, 65 - 11, 65 - 49, 65 - 29} {
		bad := bytes.Clone(b)
		bad[len(b)-at] ^= 0x40
		if e, _ = swExternalCurve(bad, points, false, "edge"); e != nil {
			t.Fatal("bad edge", at, e)
		}
	}
	points[1].p.X = .1
	if e, _ = swExternalCurve(b, points, false, "edge"); e != nil {
		t.Fatal("inconsistent radii")
	}
	u.PutUint16(b[len(b)-65+29:], 0)
	if e, _ = swExternalCurve(b, points, false, "edge"); e == nil || e.Kind != cad.EntityCircle || e.Radius != 5 {
		t.Fatal(e)
	}
	points[0].ref.Entity = "local"
	if e, _ = swExternalCurve(b, points, false, "edge"); e != nil {
		t.Fatal("stole local endpoint")
	}
}

func TestSWExternalAliasMidpointAndOrphans(t *testing.T) {
	tags := swTags{line: 0x8534, arc: 0x8555}
	ref := func(i int) swHandle { return swHandle{tags.line, i} }
	p := swHandle{0x8509, 2}
	mid := swAttribute{kind: 12, a: p, b: ref(2)}
	onFace := swAttribute{kind: 27, a: ref(1), b: ref(2)}
	for _, bad := range []bool{false, true} {
		doc := cad.NewDocument()
		line := &cad.Entity{ID: "segment", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-1, 2), cad.V2(3, 2)}}
		sk := &cad.Sketch{Entities: []*cad.Entity{line}}
		g := swGeometry{points: []swPoint{{p: cad.V2(0, 2), valid: true}, {p: cad.V2(2, 2), valid: true}, {p: cad.V2(1, 2), valid: true}}, lines: []*cad.Entity{nil, nil, line}, faceAliases: map[int]bool{}}
		face := swTestExternal("Face", 0, 6, 1)
		if bad {
			face = swTestExternal("Face", 0, 7, 1)
		}
		tail, _ := swExternalTail(face, "face")
		tail[27], tail[29] = 1, 0 // opposite traversal
		objects := []swRecord{make([]byte, 90), make([]byte, 90), make([]byte, 90), swTestExternal("Edge", 0, 6), face, make([]byte, 92)}
		refs := g.externalGeometry(doc, sk, objects, tags, []swAttribute{{kind: 7, a: ref(0), b: ref(2)}, onFace, mid})
		if len(refs) != 1 || !sk.Entity(refs[0].id).Construction || len(sk.Constraints) != 1 || sk.Constraints[0].Kind != cad.Fixed {
			t.Fatal(refs)
		}
		c := g.relation(tags, onFace)
		if bad {
			if c != nil || len(usedSWReferences(sk, refs)) != 0 || len(sk.Entities) != 1 || len(sk.Constraints) != 0 {
				t.Fatal("unverified face or orphan retained")
			}
			continue
		}
		if c == nil || c.Kind != cad.Colinear || g.lines[0] != g.lines[1] {
			t.Fatal("failed to reuse projection")
		}
		sk.Constraints = append(sk.Constraints, c)
		if len(usedSWReferences(sk, refs)) != 1 {
			t.Fatal("lost a constraint source")
		}
		g.points[2].p.X += .01
		g.addMidpoint(doc, sk, tags, mid)
		if g.points[2].ref.Entity != "" {
			t.Fatal("invented midpoint")
		}
		g.points[2].p.X = 1
		g.addMidpoint(doc, sk, tags, mid)
		m := g.relation(tags, mid)
		if m == nil || m.Kind != cad.Midpoint || m.A.Entity == "" || !sk.Entity(m.A.Entity).Construction {
			t.Fatal(m)
		}
	}
}

func TestSWExternalBindingNeedsCapStampAndUniqueGeometry(t *testing.T) {
	for _, mode := range []string{"edge", "vertex", "shifted", "stamp", "ambiguous", "missing", "after", "wrongCap", "nonce"} {
		t.Run(mode, func(t *testing.T) {
			idx, d := swTrialIndex(t)
			f := &cad.Feature{ID: "plate", Kind: cad.FeatExtrude, Op: "boss", Depth: 9, SketchID: d.Sketches[0].ID}
			d.Features = []*cad.Feature{f}
			base := d.RebuildFrom(nil)
			s := d.Sketches[1]
			e := &cad.Entity{ID: "ref", Kind: cad.EntityLine, Construction: true, Pts: []cad.Vec2{cad.V2(20, -12), cad.V2(-20, -12)}}
			if mode == "vertex" || mode == "wrongCap" {
				e.Kind = cad.EntityPoint
				e.Pts = e.Pts[:1]
			}
			if mode == "shifted" {
				e.Pts[0].X += .001
			}
			s.SolidWorks.ReferenceIDs = []string{e.ID}
			s.Entities = append(s.Entities, e)
			s.Constraints = append(s.Constraints, &cad.Constraint{Kind: cad.Fixed, ID: "lock", Refs: []string{e.ID}})
			_, token := swExternalTail(swTestExternal("Edge", 0, 7), "edge")
			idx.records[1].data = bytes.Clone(token.stamp[:])
			switch mode {
			case "stamp":
				idx.records[1].data = nil
			case "nonce":
				idx.records[1].data[9] ^= 8
			case "wrongCap":
				token.cap = 1
			case "missing":
				token.cap = -1
			case "ambiguous":
				base.BodyTess[0].EdgeGroups = append(base.BodyTess[0].EdgeGroups, slices.Clone(base.BodyTess[0].EdgeGroups)...)
			}
			idx.records[2].external = []swExternal{{e.ID, token}}
			steps := []cad.ReconstructedStep{{ID: f.ID, SourceID: 33}}
			if mode == "after" {
				steps = nil
			}
			idx.linkReferences(d, s, base, steps)
			if mode == "edge" || mode == "vertex" {
				if e.Projection == nil || len(s.Constraints) != 0 || (mode == "vertex") != (e.Projection.Endpoint != "") {
					t.Fatal("failed to link", e.Projection, s.Constraints)
				}
			} else if e.Projection != nil || len(s.Constraints) != 1 {
				t.Fatal("unverified reference replaced lock", e.Projection)
			}
		})
	}
}

func FuzzSWExternal(f *testing.F) {
	f.Add([]byte(swTestExternal("Edge", 1, 12)))
	f.Add([]byte(swTestExternal("Face", 0, 11, 1)))
	f.Add([]byte(swTestExternal("Vertex", 0, 12)))
	f.Fuzz(func(t *testing.T, data []byte) {
		points := []swPoint{{p: cad.V2(1, 0), valid: true}, {p: cad.V2(0, 1), valid: true}, {valid: true}}
		for _, kind := range []string{"edge", "face", "vertex"} {
			b, owner := swExternalTail(data, kind)
			if b != nil && (len(b) < 45 || owner.cap > 1 || owner.source != 0 && len(owner.handles) == 0) {
				t.Fatal("invalid source")
			}
			for _, line := range []bool{true, false} {
				if e, _ := swExternalCurve(data, points, line, kind); e != nil && (!e.Construction || len(e.Pts) == 0 || (e.Kind == cad.EntityLine) != line) {
					t.Fatal("invalid construction geometry")
				}
			}
		}
	})
}
