package cad

import (
	"fmt"
	"math"
	"slices"
)

// Match the two contour roles of a plain boss. Record the role on each
// wall so subsequent booleans on the same land see the same boundary.
func (m *Mesh) markBossFootprint(id string, support TopoID, pilot float64) {
	outer := &supportBoundary{support, makeFaceID(id, "side:0:0:0")}
	inner := &supportBoundary{support, makeFaceID(id, "side:0:1:0")}
	for key, wall := range m.Faces {
		if wall.profileCap {
			continue
		}
		wall.footprint = outer
		if wall.Kind == SurfaceCylinder && math.Abs(wall.Radius-pilot) < 1e-7 {
			wall.footprint = inner
		}
		m.Faces[key] = wall
	}
}

// ribbedBoss makes one connected extrusion, not a stack of intersecting
// solids. A rib of constant width meets the cylinder on a chord. Its end
// is a plane normal to the radial centreline, so length is measured from
// the nominal outside radius to the middle of that plane.
func (p *PlasticSpec) ribbedBoss(id string, pl Plane) (*Sketch, ExtrudeOptions) {
	pilot := p.Bore / 2
	r := pilot + p.Thickness
	half := p.RibThickness / 2
	alpha := math.Asin(half / r)
	pitch := 2 * math.Pi / float64(p.RibCount)
	gap := pitch - 2*alpha
	direction := func(a float64) Vec2 {
		sn, cs := math.Sincos(a)
		return V2(cs, sn)
	}

	// Each flat or cylindrical wall keeps its own generating curve, even
	// for a short piece of cylinder between nearly adjacent ribs. Changes
	// in chord count must not shift downstream face references.
	s := &Sketch{ID: id, Plane: pl}
	spans := spanIndex{}
	var outer, inner []Vec2
	line := func(name string, a, b Vec2) {
		source := &Entity{ID: name, Kind: EntityLine, Pts: []Vec2{a, b}}
		s.Entities = append(s.Entities, source)
		outer = append(outer, a)
		spans.addChord(a, b, source)
	}
	// The inner and outer walls share angular stations over the exposed
	// arcs. This prevents chords crossing over on a thin, large-diameter
	// boss. The pilot continues under the roots and never cuts the plate.
	samples := func(sweep float64) int { return max(1, int(math.Ceil(72*sweep/(2*math.Pi)))) }
	under, between := samples(2*alpha), max(2, samples(gap))
	for i := 0; i < p.RibCount; i++ {
		key := fmt.Sprintf("%s/rib%d", id, i)
		angle := float64(i) * pitch
		rootA, rootB := direction(angle-alpha).Scale(r), direction(angle+alpha).Scale(r)
		u := direction(angle)
		end, side := u.Scale(r+p.RibLength), u.Perp().Scale(half)
		line(key+"/a", rootA, end.Sub(side))
		line(key+"/end", end.Sub(side), end.Add(side))
		line(key+"/b", end.Add(side), rootB)
		nextRoot := direction(float64((i+1)%p.RibCount)*pitch - alpha).Scale(r)
		arc := &Entity{ID: key + "/arc", Kind: EntityArc, Radius: r, Pts: []Vec2{{}, rootB, nextRoot}}
		s.Entities = append(s.Entities, arc)
		for j := 0; j < under; j++ {
			t := angle - alpha + 2*alpha*float64(j)/float64(under)
			inner = append(inner, direction(t).Scale(pilot))
		}
		prev := rootB
		for j := 1; j <= between; j++ {
			next := nextRoot
			if j < between {
				next = direction(angle + alpha + gap*float64(j)/float64(between)).Scale(r)
			}
			inner = append(inner, prev.Scale(pilot/r))
			outer = append(outer, prev)
			spans.addChord(prev, next, arc)
			prev = next
		}
	}
	bore := &Entity{ID: id + "/bore1", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: pilot}
	s.Entities = append(s.Entities, bore)
	slices.Reverse(inner)
	for i, a := range inner {
		spans.addChord(a, inner[(i+1)%len(inner)], bore)
	}
	return s, ExtrudeOptions{Depth: p.Height, selected: []LoopSet{{Outer: outer, Holes: [][]Vec2{inner}}}, sampledSpans: spans}
}
