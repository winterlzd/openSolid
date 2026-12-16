package exchange

import (
	"bytes"
	"math"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A native external entity stores both the last projected geometry and a
// variable-length reference to its source. Keep these separate. A detached
// sketch gets fixed construction geometry. A reconstruction can replace
// the lock with a native projection, after verifying the source.
type swExternal struct {
	id    string
	owner swOwner
}

// The part-local ID alone is insufficient. The reference and preceding
// feature must also have the same typed feature stamp in this configuration.
// These binary keys are only used while reading the file, never persisted.
type swOwner struct {
	source  uint32
	stamp   [12]byte
	cap     int
	handles []swHandle
}

func swSourceOwner(b swRecord) swOwner {
	for i := 0; i+20 <= len(b); i++ {
		if b.word(i) < 0x8000 || b.word(i) == 0xffff || b.word(i+2) != 0 || b.word(i+4) < 0x8000 || b.word(i+4) == 0xffff || b.word(i+6) != 0x263 {
			continue
		}
		if b.long(i+8) == 0 || b.long(i+12) == 0 {
			continue
		}
		result := swOwner{source: b.long(i + 8), stamp: [12]byte(b[i+4 : i+16]), cap: -1}
		// Look only inside this owner's run. The reference can continue
		// with adjacent faces from a different feature.
		for j := i + 4; j+16 <= len(b) && j < i+256; j++ {
			if b.word(j-4) < 0x8000 || b.word(j-4) == 0xffff || b.word(j-2) != 0 || !bytes.Equal(b[j:j+12], result.stamp[:]) {
				continue
			}
			n := b.long(j + 12)
			if n > 0x7fffffff {
				return swOwner{}
			}
			result.handles = append(result.handles, swHandle{b.word(j - 4), int(n)})
			if n <= 1 && result.cap != -2 {
				if result.cap >= 0 && result.cap != int(n) {
					result.cap = -2 // multiple caps, never bind as a single edge
				} else {
					result.cap = int(n)
				}
			}
		}
		return result
	}
	return swOwner{}
}

// Support compact component references with an explicit counted MFC
// Unicode type. The tail after the type has the same scale and coordinate
// framing as the corresponding local record. No stored paths are opened.
func swExternalTail(b swRecord, kind string) (swRecord, swOwner) {
	if len(b) < 41 || b.word(39) < 0x8000 || b.long(0) == 0xffffffff {
		return nil, swOwner{}
	}
	name := []byte{255, 254, 255, 4, 'E', 0, 'd', 0, 'g', 0, 'e', 0}
	if kind == "vertex" {
		name = []byte{255, 254, 255, 6, 'V', 0, 'e', 0, 'r', 0, 't', 0, 'e', 0, 'x', 0}
	} else if kind == "face" {
		name = []byte{255, 254, 255, 4, 'F', 0, 'a', 0, 'c', 0, 'e', 0}
	}
	part := b[41:min(len(b), 41+8192)]
	at := bytes.Index(part, name)
	if at < 0 || bytes.Index(part[at+len(name):], name) >= 0 {
		return nil, swOwner{}
	}
	t := part[at+len(name):]
	if len(t) < 45 || t.long(0) != 4 || t.real(11) != 1 || t.real(19) != 0 {
		return nil, swOwner{}
	}
	return t, swSourceOwner(part[:at])
}

func swExternalCurve(b swRecord, points []swPoint, line bool, kind string) (*cad.Entity, swOwner) {
	t, owner := swExternalTail(b, kind)
	if len(t) < 47 || t.real(35) != -1 {
		return nil, swOwner{}
	}
	point := func(i int) (cad.Vec2, bool) {
		k := t.word(i)
		if k >= len(points) || !points[k].valid || points[k].ref.Entity != "" {
			return cad.Vec2{}, false
		}
		return points[k].p, true
	}
	a, ok := point(27)
	z, ok2 := point(29)
	if !ok || !ok2 {
		return nil, swOwner{}
	}
	e := &cad.Entity{Construction: true}
	switch t.long(43) {
	case 0, 1 << 16, 2 << 16:
		if !line || a.Dist(z) < 1e-6 {
			return nil, swOwner{}
		}
		e.Kind, e.Pts = cad.EntityLine, []cad.Vec2{a, z}
	case 1, 0xffffffff:
		if line || len(t) < 65 || t.long(49) != 0xfffffffe || t.long(53) != 0xfffffffe || t.long(57) != 0xfffffffe || t.long(61) != 0xfffffffe {
			return nil, swOwner{}
		}
		c, ok := point(47)
		if !ok || c.Dist(a) < 1e-6 || math.Abs(c.Dist(a)-c.Dist(z)) > 1e-7 {
			return nil, swOwner{}
		}
		if t.word(27) == t.word(29) {
			e.Kind, e.Pts, e.Radius = cad.EntityCircle, []cad.Vec2{c}, c.Dist(a)
		} else {
			if a.Dist(z) < 1e-6 {
				return nil, swOwner{}
			}
			e.Kind, e.Pts, e.CW = cad.EntityArc, []cad.Vec2{c, a, z}, t.long(43) == 0xffffffff
		}
	default:
		return nil, swOwner{}
	}
	return e, owner
}

// An explicit midpoint can have its own point slot with no incident
// sketch segment. Recover it only when both the typed line and its native
// midpoint agree, without constraining any nearby point by proximity.
func (g swGeometry) addMidpoint(doc *cad.Document, sk *cad.Sketch, t swTags, r swAttribute) {
	h, p := r.a, r.b
	if h.tag != t.line {
		h, p = p, h
	}
	if h.tag != t.line || p.tag == t.line || p.tag == t.arc || p.tag == 0 || p.index >= len(g.points) {
		return
	}
	e := g.curve(t, h)
	q := &g.points[p.index]
	if e == nil || e.Kind != cad.EntityLine || !q.valid || q.ref.Entity != "" || e.Pts[0].Add(e.Pts[1]).Scale(.5).Dist(q.p) > 1e-8 {
		return
	}
	id := doc.NewID("e")
	sk.Entities = append(sk.Entities, &cad.Entity{ID: id, Kind: cad.EntityPoint, Construction: true, Pts: []cad.Vec2{q.p}})
	q.ref = cad.PointRef{Entity: id}
}

func (g swGeometry) externalGeometry(doc *cad.Document, sk *cad.Sketch, objects []swRecord, t swTags, rels []swAttribute) []swExternal {
	var result []swExternal
	attach := func(e *cad.Entity, owner swOwner) {
		e.ID = doc.NewID("e")
		sk.Entities = append(sk.Entities, e)
		sk.Constraints = append(sk.Constraints, &cad.Constraint{ID: doc.NewID("k"), Kind: cad.Fixed, Refs: []string{e.ID}, Driving: true})
		result = append(result, swExternal{e.ID, owner})
	}
	used := map[swHandle]bool{}
	for _, r := range rels {
		used[r.a] = true
		if r.kind != 4 && r.kind != 5 {
			used[r.b] = true
		}
	}
	count := len(g.points)
	for i, b := range objects[:count] {
		if len(result) >= 64 {
			break
		}
		if g.points[i].valid || g.points[i].origin || b.word(39) == 0 {
			continue
		}
		v, owner := swExternalTail(b, "vertex")
		if v == nil || v.word(27) != 30 {
			continue
		}
		point := cad.V2(v.real(29)*1000, v.real(37)*1000)
		if !swCoordinate(point.Len()) {
			continue
		}
		if !slices.ContainsFunc(rels, func(r swAttribute) bool {
			return r.kind == 9 && r.a.tag == r.b.tag && r.a.tag != t.line && r.a.tag != t.arc && (r.a.index == i || r.b.index == i)
		}) {
			continue
		}
		e := &cad.Entity{Kind: cad.EntityPoint, Construction: true, Pts: []cad.Vec2{point}}
		attach(e, owner)
		g.points[i] = swPoint{p: point, valid: true, ref: cad.PointRef{Entity: e.ID}}
	}
	for i, b := range objects[count:] {
		if len(result) >= 64 {
			break
		}
		if b.word(39) == 0 {
			continue
		}
		line := i < len(g.lines)
		h := swHandle{t.line, i}
		if !line {
			h = swHandle{t.arc, i - len(g.lines)}
		}
		if h.tag <= 0 || !used[h] {
			continue
		}
		e, owner := swExternalCurve(b, g.points, line, "edge")
		if e == nil {
			continue
		}
		attach(e, owner)
		if line {
			g.lines[h.index] = e
		} else {
			g.arcs[h.index] = e
		}
	}
	// A line may carry both a parallel-to-edge relation and an
	// on-face relation. Reuse the first projection only when the
	// typed side references and the entire projected segment agree.
	for i, b := range objects[count : count+len(g.lines)] {
		if b.word(39) == 0 || g.lines[i] != nil {
			continue
		}
		h := swHandle{t.line, i}
		if !slices.ContainsFunc(rels, func(r swAttribute) bool { return r.kind == 27 && (r.a == h || r.b == h) }) {
			continue
		}
		e, face := swExternalCurve(b, g.points, true, "face")
		if e == nil || face.cap != -2 {
			continue
		}
		var matched *cad.Entity
		for _, ref := range result {
			edge := ref.owner
			if edge.cap < 0 || edge.source != face.source || edge.stamp != face.stamp || len(edge.handles) < 2 || slices.ContainsFunc(edge.handles, func(k swHandle) bool { return !slices.Contains(face.handles, k) }) {
				continue
			}
			a := sk.Entity(ref.id)
			if a == nil || a.Kind != cad.EntityLine {
				continue
			}
			if math.Min(a.Pts[0].Dist(e.Pts[0])+a.Pts[1].Dist(e.Pts[1]), a.Pts[0].Dist(e.Pts[1])+a.Pts[1].Dist(e.Pts[0])) > 1e-8 {
				continue
			}
			if matched != nil {
				matched = nil
				break
			}
			matched = a
		}
		if matched != nil {
			g.lines[i] = matched
			g.faceAliases[i] = true
		}
	}
	return result
}

// A recognised handle with an unsupported or redundant relation must
// not leave an orphan fixed construction object in the recovered sketch.
func usedSWReferences(sk *cad.Sketch, refs []swExternal) []swExternal {
	return slices.DeleteFunc(refs, func(r swExternal) bool {
		if slices.ContainsFunc(sk.Constraints, func(c *cad.Constraint) bool {
			return c.Kind != cad.Fixed && (c.A.Entity == r.id || c.B.Entity == r.id || slices.Contains(c.Refs, r.id))
		}) {
			return false
		}
		sk.RemoveEntity(r.id)
		return true
	})
}

// Bind only to an already reconstructed extrusion. A part-scoped feature
// stamp and the start/end cap distinguish two identical projections. On
// uncertainty the recorded construction geometry stays fixed.
func (idx *swFeatureIndex) linkReferences(doc *cad.Document, sk *cad.Sketch, build *cad.BuildResult, steps []cad.ReconstructedStep) {
	if build == nil || len(build.BodyTess) != 1 || build.BodyTess[0] == nil || len(build.Bodies) != 1 || build.Bodies[0] == nil || sk.SolidWorks == nil || len(sk.SolidWorks.ReferenceIDs) == 0 {
		return
	}
	var refs []swExternal
	for _, rec := range idx.records {
		if rec.key.isSketch() && uint32(rec.key.ID) == sk.SolidWorks.ID {
			refs = rec.external
			break
		}
	}
	for _, r := range refs {
		parent := slices.IndexFunc(steps, func(s cad.ReconstructedStep) bool { return s.SourceID == r.owner.source })
		if r.owner.source == 0 || parent < 0 || r.owner.cap < 0 || r.owner.cap > 1 {
			continue
		}
		f := doc.Feature(steps[parent].ID)
		if f == nil || f.Kind != cad.FeatExtrude || f.Op != "boss" || doc.Sketch(f.SketchID) == nil {
			continue
		}
		verified := slices.ContainsFunc(idx.records, func(rec swFeatureRecord) bool {
			return uint32(rec.key.ID) == r.owner.source && rec.key.XMLName.Local == "Extrusion" && idx.hits[rec.key] == 1 && bytes.Contains(rec.data, r.owner.stamp[:])
		})
		if !verified {
			continue
		}
		old := sk.Entity(r.id)
		if old == nil || old.Projection != nil {
			continue
		}
		lock := slices.IndexFunc(sk.Constraints, func(c *cad.Constraint) bool { return c.Kind == cad.Fixed && len(c.Refs) == 1 && c.Refs[0] == old.ID })
		if lock < 0 {
			continue
		}
		pl := doc.Sketch(f.SketchID).Plane
		normal := pl.Normal()
		offset := float64(r.owner.cap) * f.Depth
		if f.Midplane {
			offset -= f.Depth / 2
		}
		if f.Reverse {
			offset = -offset
		}
		onCap := func(p cad.Vec3) bool { return math.Abs(p.Sub(pl.Origin).Dot(normal)-offset) <= 1e-7 }
		tess := build.BodyTess[0]
		faces := build.Bodies[0].Faces
		var match *cad.ProjectionRef
		for _, edge := range tess.EdgeGroups {
			if edge.Ambiguous || faces[edge.FaceIDs[0]].FeatureID != f.ID || faces[edge.FaceIDs[1]].FeatureID != f.ID {
				continue
			}
			endpoint := ""
			if old.Kind == cad.EntityPoint {
				if edge.CurveKind != "line" || math.Abs(normal.Dot(edge.End.Sub(edge.Start).Unit())) < 1-1e-10 {
					continue
				}
				// A source vertex is the intersection of the recorded cap and
				// a generator. Multiple incident edges must not count as guesses.
				var point cad.Vec3
				switch {
				case onCap(edge.Start) && !onCap(edge.End):
					endpoint, point = "start", edge.Start
				case onCap(edge.End) && !onCap(edge.Start):
					endpoint, point = "end", edge.End
				default:
					continue
				}
				if sk.Plane.ToWorld(old.Pts[0]).Dist(point) > 1e-7 {
					continue
				}
			} else {
				if !onCap(edge.Start) || !onCap(edge.End) || edge.CurveKind != string(old.Kind) {
					continue
				}
				if old.Kind == cad.EntityLine && math.Min(old.Pts[0].Dist(sk.Plane.ToLocal(edge.Start)), old.Pts[0].Dist(sk.Plane.ToLocal(edge.End))) > 1e-7 {
					continue
				}
				if (old.Kind == cad.EntityArc || old.Kind == cad.EntityCircle) && old.Pts[0].Dist(sk.Plane.ToLocal(edge.Center)) > 1e-7 {
					continue
				}
			}
			p := tess.MatchProjection(sk.Plane, old, edge.ID, endpoint)
			if p == nil {
				continue
			}
			if match != nil {
				match = nil
				break
			}
			match = p
		}
		if match != nil {
			old.Projection = match
			sk.Constraints = slices.Delete(sk.Constraints, lock, lock+1)
		}
	}
}
