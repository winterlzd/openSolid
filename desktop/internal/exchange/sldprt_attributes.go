package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A handle contains a file-local MFC class tag and a zero-based slot.
// The same slot number can designate a different point, line and arc.
// Learn the tags from typed records in this sketch, never from file offsets.
type swHandle struct{ tag, index int }
type swAttribute struct {
	kind    int
	slot    int
	a, b, c swHandle
	dir     string
	name    string
	value   float64
}

func (e swRecord) handle(at int) swHandle {
	if at+12 <= len(e) && e.word(at) >= 0x8000 && e.word(at) != 0xffff && e.long(at+4) == 0xffffffff && e.long(at+8) == 0 {
		return swHandle{e.word(at), e.word(at + 2)}
	}
	return swHandle{}
}

// Deleted dimensions often have the same name and even the same value as
// current ones. Require the active flag, the displayed value in the index,
// a unique local handle and agreement with the native geometry.
func swDimensionRecords(data swRecord, layout uint32) map[string]swAttribute {
	out := map[string]swAttribute{}
	// These records have one fewer byte before the dimension type. Select
	// the layout from the checked sketch header, never by probing handles.
	kindAt := 54
	if layout == 14000 || layout == 16000 {
		kindAt = 53
	}
	var slots [2]int
	knownSlots := true
	for pos := 0; pos+96 <= len(data); {
		i := bytes.Index(data[pos:], []byte{0xff, 0xfe, 0xff})
		if i < 0 || pos+i+4 > len(data) {
			break
		}
		pos += i + 3
		n := int(data[pos])
		pos++
		if n < 2 || n > 10 || pos+n*2+90 > len(data) || data.word(pos) != 'D' {
			continue
		}
		var label [10]byte
		label[0] = 'D'
		for j := 1; j < n; j++ {
			x := data.word(pos + 2*j)
			if x < '0' || x > '9' {
				label[0] = 0
				break
			}
			label[j] = byte(x)
		}
		if label[0] == 0 {
			continue
		}
		e := data[pos+n*2:]
		if e.real(0) != 2 || e.long(8) != 0xffffffff || e.long(16) != 0xfffeff || e.word(kindAt+4) != 2 || e.word(kindAt+10) != 0 {
			continue
		}
		a := swAttribute{kind: int(e.long(kindAt)), name: string(label[:n]), value: e.real(22), a: e.handle(kindAt + 12), b: e.handle(kindAt + 24)}
		// Display handles address two different arrays. Inactive entries
		// consume a slot but must never create a driving constraint.
		group := 0
		switch a.kind {
		case 1, 2:
		case 3, 15:
			group = 1
		default:
			knownSlots = false
		}
		a.slot = slots[group]
		slots[group]++
		if !knownSlots {
			a.slot = -1
		}
		if e.long(kindAt+6) != 0 {
			continue
		}
		if a.kind == 1 && pos >= 27 {
			switch string(data[pos-27 : pos-12]) {
			case "sgPntPntHorDist":
				a.dir = "horizontal"
			case "sgPntPntVerDist":
				a.dir = "vertical"
			}
		}
		if _, exists := out[a.name]; exists {
			out[a.name] = swAttribute{}
		} else {
			if len(out) >= 256 {
				return nil
			}
			out[a.name] = a
		}
	}
	return out
}

func swRelations(data swRecord) []swAttribute {
	var rels []swAttribute
	header := []byte{2, 0, 0, 0, 0, 0, 254, 255, 0, 0}
	for pos := 4; pos+22 <= len(data); {
		i := bytes.Index(data[pos:], header)
		if i < 0 {
			break
		}
		pos += i
		r := swAttribute{kind: int(data.long(pos - 4)), a: data.handle(pos + 10), b: data.handle(pos + 22), c: data.handle(pos + 34)}
		pos += len(header)
		if r.a.tag == 0 {
			continue
		}
		switch r.kind {
		case 4, 5: // horizontal / vertical
		case 6, 7, 8, 9, 10, 12, 13, 14, 27: // tangent, parallel, perpendicular, coincident, concentric, midpoint, virtual sharp, equal, collinear
			if r.b.tag == 0 {
				continue
			}
		default:
			continue
		}
		if len(rels) >= 512 {
			return nil
		}
		rels = append(rels, r)
	}
	return rels
}

type swTags struct{ line, arc int }

func swLearnTag(id *int, tag int) {
	if tag == 0 {
		return
	}
	if *id == 0 || *id == tag {
		*id = tag
	} else {
		*id = -1
	}
}
func (g swGeometry) attributes(doc *cad.Document, sk *cad.Sketch, objects []swRecord, known *swTags, external *[]swExternal, profile swRecord) {
	data := objects[len(objects)-1]
	var dims map[string]swAttribute
	var rels []swAttribute
	legacy := profile.long(49) == 4700
	if legacy {
		rels = swLegacyRelations(data)
	} else {
		dims, rels = swDimensionRecords(data, profile.long(49)), swRelations(data)
	}
	tags := *known
	for _, d := range dims {
		switch d.kind {
		case 3, 15:
			swLearnTag(&tags.arc, d.a.tag)
		case 2:
			if d.a.tag == d.b.tag {
				swLearnTag(&tags.line, d.a.tag)
			}
		}
	}
	for _, r := range rels {
		switch r.kind {
		case 4, 5, 7, 8:
			swLearnTag(&tags.line, r.a.tag)
		case 6:
			if r.a.tag == r.b.tag {
				swLearnTag(&tags.arc, r.a.tag)
			}
		}
	}
	if tags.line < 0 || tags.arc < 0 || tags.line == tags.arc {
		return
	}
	// Do not let a malformed component reference invalidate unrelated
	// local dimensions. Retry once without optional external geometry.
	startID := doc.NextID
	for _, include := range []bool{true, false} {
		trial := swGeometry{points: slices.Clone(g.points), lines: slices.Clone(g.lines), arcs: slices.Clone(g.arcs), faceAliases: map[int]bool{}}
		var refs []swExternal
		if include && !legacy {
			refs = trial.externalGeometry(doc, sk, objects, tags, rels)
		}
		if trial.applyAttributes(doc, sk, tags, rels, maps.Clone(dims), refs) {
			restoreSWLabelPositions(sk, profile, dims)
			*known = tags
			*external = usedSWReferences(sk, refs)
			for _, ref := range *external {
				sk.SolidWorks.ReferenceIDs = append(sk.SolidWorks.ReferenceIDs, ref.id)
			}
			return
		}
		doc.NextID = startID
		if len(refs) == 0 {
			return
		}
	}
}

// Every candidate external reference initially contributes one entity
// and one fixed constraint. A failure restores the unmodified local data.
func (g swGeometry) applyAttributes(doc *cad.Document, sk *cad.Sketch, tags swTags, rels []swAttribute, dims map[string]swAttribute, refs []swExternal) bool {
	original, n := len(sk.Constraints)-len(refs), len(sk.Entities)-len(refs)
	for _, r := range rels {
		if r.kind == 12 {
			g.addMidpoint(doc, sk, tags, r)
		}
	}
	for _, r := range rels {
		if r.kind == 13 {
			g.sharp(doc, sk, tags, r)
		}
	}
	// Keep both coordinates of coincident points and midpoints together.
	// A single incidence equation may already follow from a centred
	// rectangle, a construction line and two midpoint relationships.
	var incidence []*cad.Constraint
	for _, r := range rels {
		if c := g.relation(tags, r); c != nil {
			c.ID = doc.NewID("k")
			if c.Kind == cad.PointOnLine || c.Kind == cad.PointOnCircle || c.Kind == cad.Parallel && len(g.faceAliases) > 0 {
				incidence = append(incidence, c)
				continue
			}
			sk.Constraints = append(sk.Constraints, c)
		}
	}
	for _, label := range sk.SolidWorks.Dimensions {
		key, text, ok := strings.Cut(label, "=")
		if !ok {
			continue
		}
		d := dims[key]
		delete(dims, key)
		if d.a.tag == 0 {
			continue
		}
		if c := g.dimension(tags, d, text); c != nil {
			c.ID, c.SourceDimension, c.Driving = doc.NewID("d"), key, true
			sk.Constraints = append(sk.Constraints, c)
		}
	}
	sk.Constraints = append(sk.Constraints, incidence...)
	// A source sketch can contain dependent equations (e.g. both parallel
	// and two perpendiculars). Keep only an independent set, and fall back
	// to shared endpoints if the solver cannot validate the translation.
	if len(sk.Constraints) > original {
		res := cad.Solve(sk.Clone(), cad.SolveOptions{MaxIter: 2})
		if res.Solved && len(res.Redundant) > 0 {
			extra := slices.DeleteFunc(sk.Constraints[original:], func(c *cad.Constraint) bool { return slices.Contains(res.Redundant, c.ID) })
			sk.Constraints = sk.Constraints[:original+len(extra)]
			res = cad.Solve(sk.Clone(), cad.SolveOptions{MaxIter: 2})
		}
		if !res.Solved || res.Status == "over" {
			sk.Constraints = sk.Constraints[:original]
			sk.Entities = sk.Entities[:n]
			return false
		}
	}
	return true
}

func (g swGeometry) curve(t swTags, h swHandle) *cad.Entity {
	if h.tag == 0 {
		return nil
	}
	if h.tag == t.line && h.index < len(g.lines) {
		return g.lines[h.index]
	}
	if h.tag == t.arc && h.index < len(g.arcs) {
		return g.arcs[h.index]
	}
	return nil
}
func (g swGeometry) point(t swTags, h swHandle) (swPoint, bool) {
	if h.tag == 0 || h.tag == t.line || h.tag == t.arc || h.index >= len(g.points) {
		return swPoint{}, false
	}
	p := g.points[h.index]
	return p, p.origin || p.valid && p.ref.Entity != ""
}
func swDir(e *cad.Entity) cad.Vec2 { return e.Pts[1].Sub(e.Pts[0]).Unit() }

func (g swGeometry) dimension(t swTags, d swAttribute, text string) *cad.Constraint {
	want := d.value * 1000
	if d.kind == 2 {
		want = d.value * 180 / math.Pi
	}
	if !(want > 1e-6 && want < 1e7) {
		return nil
	}
	switch d.kind {
	case 15:
		text = strings.TrimPrefix(text, "Ø")
	case 3:
		text = strings.TrimPrefix(text, "R")
	case 2:
		text = strings.TrimSuffix(text, "°")
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil || !(math.Abs(v-want) < 1e-7) {
		return nil
	}
	c := &cad.Constraint{Value: want}
	a, b := g.curve(t, d.a), g.curve(t, d.b)
	var measured float64
	switch d.kind {
	case 15, 3:
		if a == nil || d.a.tag != t.arc {
			return nil
		}
		r := a.RadiusAt()
		c.Refs, c.Kind, measured = []string{a.ID}, cad.Radius, r
		if d.kind == 15 {
			c.Kind, measured = cad.Diameter, 2*r
		}
		dir := cad.V2(1, 1).Unit()
		if a.Kind == cad.EntityArc {
			start, end := a.ArcAngles()
			dir = cad.V2(1, 0).Rotate((start + end) / 2)
		}
		c.Pos = a.Pts[0].Add(dir.Scale(r + 5))
	case 2:
		if a == nil || b == nil || a == b || d.a.tag != t.line || d.b.tag != t.line {
			return nil
		}
		u, v := swDir(a), swDir(b)
		measured = math.Atan2(math.Abs(u.Cross(v)), u.Dot(v)) * 180 / math.Pi
		c.Kind, c.Refs = cad.AngleRel, []string{a.ID, b.ID}
		c.Pos = a.Pts[0].Add(u.Add(v).Unit().Scale(8))
	case 1:
		p, ok := g.point(t, d.a)
		if !ok {
			return nil
		}
		c.Kind, c.A = cad.Distance, p.ref
		var q cad.Vec2
		if d.a.tag == d.b.tag {
			other, ok := g.point(t, d.b)
			if !ok {
				return nil
			}
			q, c.B = other.p, other.ref
		} else if b != nil && d.b.tag == t.line {
			dir := swDir(b)
			q = b.Pts[0].Add(dir.Scale(p.p.Sub(b.Pts[0]).Dot(dir)))
			c.Refs = []string{b.ID}
		} else {
			return nil
		}
		measured = p.p.Dist(q)
		c.Dir = d.dir
		if c.Dir == "horizontal" {
			measured = math.Abs(p.p.X - q.X)
		}
		if c.Dir == "vertical" {
			measured = math.Abs(p.p.Y - q.Y)
		}
		c.Pos = p.p.Add(q).Scale(.5).Add(q.Sub(p.p).Perp().Unit().Scale(5))
	default:
		return nil
	}
	if !(math.Abs(measured-want) < 1e-7) {
		return nil
	}
	return c
}

// Validate every equation against the file coordinates. In particular,
// tangency refers to the underlying curves and may use an extension.
func (g swGeometry) relation(t swTags, r swAttribute) *cad.Constraint {
	a, b := g.curve(t, r.a), g.curve(t, r.b)
	if r.kind == 9 && r.a.tag == r.b.tag {
		p, ok := g.point(t, r.a)
		q, ok2 := g.point(t, r.b)
		if ok && ok2 && p.ref != q.ref && p.p.Dist(q.p) < 1e-8 {
			return &cad.Constraint{Kind: cad.Coincident, A: p.ref, B: q.ref}
		}
		return nil
	}
	if r.kind == 9 {
		if a == nil {
			a, r.a, r.b = b, r.b, r.a
		}
		p, ok := g.point(t, r.b)
		if a == nil || !ok || p.ref.Entity == a.ID {
			return nil
		}
		c := &cad.Constraint{A: p.ref, Refs: []string{a.ID}}
		if a.Kind == cad.EntityLine && math.Abs(swDir(a).Cross(p.p.Sub(a.Pts[0]))) <= 1e-8 {
			c.Kind = cad.PointOnLine
			return c
		}
		if (a.Kind == cad.EntityCircle || a.Kind == cad.EntityArc) && math.Abs(p.p.Dist(a.Pts[0])-a.RadiusAt()) <= 1e-8 {
			c.Kind = cad.PointOnCircle
			return c
		}
		return nil
	}
	if r.kind == 12 {
		if a == nil {
			a, r.a, r.b = b, r.b, r.a
		}
		p, ok := g.point(t, r.b)
		if !ok || a == nil || r.a.tag != t.line || a.Pts[0].Add(a.Pts[1]).Scale(.5).Dist(p.p) > 1e-8 {
			return nil
		}
		return &cad.Constraint{Kind: cad.Midpoint, A: p.ref, Refs: []string{a.ID}}
	}
	if a == nil {
		return nil
	}
	c := &cad.Constraint{Refs: []string{a.ID}}
	if r.kind == 4 || r.kind == 5 {
		if a.Kind != cad.EntityLine {
			return nil
		}
		v := a.Pts[1].Sub(a.Pts[0])
		if r.kind == 4 && math.Abs(v.Y) < 1e-8 {
			c.Kind = cad.Horizontal
			return c
		}
		if r.kind == 5 && math.Abs(v.X) < 1e-8 {
			c.Kind = cad.Vertical
			return c
		}
		return nil
	}
	if b == nil || a == b {
		return nil
	}
	c.Refs = append(c.Refs, b.ID)
	lines := r.a.tag == t.line && r.b.tag == t.line
	var delta float64
	switch {
	case r.kind == 10 && r.a.tag == t.arc && r.b.tag == t.arc:
		c.Kind, delta = cad.Concentric, a.Pts[0].Dist(b.Pts[0])
	case r.kind == 27 && lines && (g.faceAliases[r.a.index] || g.faceAliases[r.b.index]):
		c.Kind, delta = cad.Colinear, math.Max(math.Abs(swDir(a).Cross(swDir(b))), math.Abs(swDir(a).Cross(b.Pts[0].Sub(a.Pts[0]))))
	case r.kind == 7 && lines:
		c.Kind, delta = cad.Parallel, swDir(a).Cross(swDir(b))
	case r.kind == 8 && lines:
		c.Kind, delta = cad.Perpendicular, swDir(a).Dot(swDir(b))
	case r.kind == 14 && lines:
		c.Kind, delta = cad.Equal, a.Pts[0].Dist(a.Pts[1])-b.Pts[0].Dist(b.Pts[1])
	case r.kind == 14 && r.a.tag == t.arc && r.b.tag == t.arc:
		c.Kind, delta = cad.EqualRadius, a.RadiusAt()-b.RadiusAt()
	case r.kind == 6 && !lines:
		c.Kind = cad.Tangent
		if a.Kind == cad.EntityLine {
			a, b = b, a
		}
		if b.Kind == cad.EntityLine {
			delta = math.Abs(swDir(b).Cross(a.Pts[0].Sub(b.Pts[0]))) - a.RadiusAt()
		} else {
			d, x, y := a.Pts[0].Dist(b.Pts[0]), a.RadiusAt(), b.RadiusAt()
			if d < 1e-8 {
				return nil
			}
			delta = math.Min(math.Abs(d-x-y), math.Abs(d-math.Abs(x-y)))
		}
	default:
		return nil
	}
	if math.Abs(delta) < 1e-8 {
		return c
	}
	return nil
}

// Virtual sharps preserve the original theoretical intersections even
// after a fillet has shortened the actual segments. Require both source
// handles, the point slot and the two analytic incidence checks. A new
// point is construction geometry and cannot change the closed profile.
func (g swGeometry) sharp(doc *cad.Document, sk *cad.Sketch, t swTags, r swAttribute) {
	if r.c.tag == 0 || r.c.tag == t.line || r.c.tag == t.arc || r.c.index >= len(g.points) {
		return
	}
	p := &g.points[r.c.index]
	a, b := g.curve(t, r.a), g.curve(t, r.b)
	if !p.valid || a == nil || b == nil || a == b {
		return
	}
	kind := func(e *cad.Entity) cad.ConstraintKind {
		if e.Kind == cad.EntityLine {
			if math.Abs(swDir(e).Cross(p.p.Sub(e.Pts[0]))) < 1e-8 {
				return cad.PointOnLine
			}
		} else if math.Abs(e.Pts[0].Dist(p.p)-e.RadiusAt()) < 1e-8 {
			return cad.PointOnCircle
		}
		return ""
	}
	ka, kb := kind(a), kind(b)
	if ka == "" || kb == "" {
		return
	}
	if p.ref.Entity == "" {
		e := &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityPoint, Construction: true, Pts: []cad.Vec2{p.p}}
		sk.Entities = append(sk.Entities, e)
		p.ref = cad.PointRef{Entity: e.ID}
	}
	sk.Constraints = append(sk.Constraints,
		&cad.Constraint{ID: doc.NewID("k"), Kind: ka, A: p.ref, Refs: []string{a.ID}},
		&cad.Constraint{ID: doc.NewID("k"), Kind: kb, A: p.ref, Refs: []string{b.ID}})
}
