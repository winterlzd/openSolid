package cad

import (
	"fmt"
	"math"
)

// Keep the original full-stock construction whenever all its rings
// remain valid. If only a pilot would run out of material beyond the
// oblique cap, a finite cutter can stop just beyond its own far edge.
// OSG1 14/8/7 stores the two end sections of every ring independently.
func inclinedGeneratorRows(pl Plane, rings [][]exactSeg, opts ExtrudeOptions, stop extrusionLimit) ([][]surfaceSection, bool, error) {
	slope := math.Tan(opts.Draft * math.Pi / 180)
	if opts.DraftOutward {
		slope = math.Abs(slope)
	}
	depth, err := toPlaneDepth(pl, rings, opts.Reverse, slope, stop.point, stop.normal)
	if err != nil {
		return nil, false, err
	}
	opts.Depth = depth
	stations, err := opts.stations()
	if err != nil {
		return nil, false, err
	}
	rows, original := sectionRows(pl, rings, stations)
	if original == nil || len(rings) < 2 || opts.Draft == 0 || opts.Thin {
		return rows, false, original
	}
	holes, err := exactArcDraftBores(rings[1:])
	if err != nil {
		return nil, false, original
	}
	rows, err = sectionRows(pl, rings[:1], stations)
	if err != nil {
		return nil, false, err
	}
	d, err := inclinedDraftFrame(pl, rings[0][0].p0, opts, stop)
	if err != nil {
		return nil, false, err
	}
	if err = d.limitBoreOffsets(holes, depth); err != nil {
		return nil, false, err
	}
	if err = validateDraftBores(holes); err != nil {
		return nil, false, err
	}
	for i, h := range holes {
		if !generatorBoreInside(rings[0], h) {
			return nil, false, fmt.Errorf("倾斜拔模的圆孔与外壁相交或无法确认完整间隙")
		}
		opts.Depth = (h.hi - h.lo) / math.Abs(d.k)
		caps, err := opts.stations()
		if err != nil {
			return nil, false, err
		}
		bore, err := sectionRows(pl, rings[i+1:i+2], caps)
		if err != nil {
			return nil, false, err
		}
		rows = append(rows, bore[0])
	}
	return rows, true, nil
}

// The supporting line along each ordinary generator advances by the
// signed offset. Require the whole disk on its inner side even at the
// tightest common height. On a tangent arc, extremize the projection
// over its actual radial directions, including the interior of the arc.
func generatorBoreInside(outer []exactSeg, h arcDraftBore) bool {
	for _, e := range outer {
		gap := e.p0.Sub(h.center).Dot(profileRight(e, e.p0))
		if e.kind == 1 {
			gap = min(gap, e.p1.Sub(h.center).Dot(profileRight(e, e.p1)))
			v := h.center.Sub(e.center).Scale(math.Copysign(1, e.sweep))
			if angleOnArc(v.Angle(), e.startAngle(), e.sweep, 1e-9) {
				gap = min(gap, math.Copysign(e.radius, e.sweep)-v.Len())
			}
		}
		if !(gap > h.radius-2*h.lo+surfaceJoinTol) {
			return false
		}
	}
	return true
}

func ordinaryPilotRegion(r profileRegion) bool {
	if len(r) < 2 || multiArcDraft(r[0]) {
		return false
	}
	if _, err := checkDraftRings(r); err != nil {
		return false
	}
	if _, _, ok := arcDraftProfile(r[0]); ok {
		return false
	}
	_, err := exactArcDraftBores(r[1:])
	return err == nil
}

func (f *Feature) usesLocalPilots(pl Plane, r profileRegion) bool {
	if f.Draft == 0 || f.Thin {
		return false
	}
	// An up-to-next stop is resolved only during replay.
	if f.EndCondition == "upToNext" {
		return ordinaryPilotRegion(r)
	}
	if !f.inclinedStop(pl) || !ordinaryPilotRegion(r) {
		return false
	}
	axis := pl.Normal()
	if f.Reverse {
		axis = axis.Scale(-1)
	}
	stop, err := f.extrusionLimit(axis)
	if err != nil {
		return false
	}
	opts := f.draftOptions()
	rows, local, err := inclinedGeneratorRows(pl, r, opts, stop)
	if err != nil || local {
		return err == nil
	}
	// Before projection older readers built a fixed 1 mm ring. It can
	// collapse even when every section of a short part is valid.
	if rows[0][0].plane.Origin.Dist(rows[0][1].plane.Origin) >= 1 {
		return false
	}
	opts.Depth = 1
	stations, err := opts.stations()
	if err != nil {
		return false
	}
	_, err = sectionRows(pl, r, stations)
	return err != nil
}

// A circular pilot can intersect the outer wall or another pilot before
// the end of a blind draft. A triangulation of the caps does not prove
// clearance. Keep legacy display-only profiles on their existing path.
func (opts *ExtrudeOptions) pilotStations(s *Sketch, stations []extrusionStation) ([]extrusionStation, error) {
	if !s.hasProfileEntity(EntityCircle) {
		return stations, nil
	}
	regions, err := s.profileRegions()
	if err != nil {
		return stations, nil
	}
	depth := opts.Depth
	for _, r := range regions {
		if !ordinaryPilotRegion(r) {
			continue
		}
		if opts.inclined == nil {
			if _, err := sectionRows(s.Plane, r, stations); err != nil {
				return nil, err
			}
			continue
		}
		rows, _, err := inclinedGeneratorRows(s.Plane, r, *opts, *opts.inclined)
		if err != nil {
			return nil, err
		}
		// Shorten the construction section before a shallow bore closes.
		for _, row := range rows {
			depth = min(depth, row[1].plane.Origin.Dist(row[0].plane.Origin))
		}
	}
	if opts.Depth == depth {
		return stations, nil
	}
	opts.Depth = depth
	return opts.stations()
}
