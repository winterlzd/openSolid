package cad

import (
	"fmt"
	"maps"
	"math"
	"strings"
)

func dominantProfileAxis(v Vec2) (string, float64) {
	if math.Abs(v.Y) > math.Abs(v.X) {
		return "y", v.Y
	}
	return "x", v.X
}

// An undirected line has two possible orientations. Before a profile is
// committed, choose the positive dominant coordinate to survive a reversal
// of the source points. Once bound, measure the dominant coordinate in the
// stored local frame, so a small edit across a global diagonal cannot rename
// the two sides. A large turn has a separate name to prevent a silent swap.
func (p *profileSupport) orientLine(reference Vec2) {
	dir := p.p1.Sub(p.p0)
	label, x := dominantProfileAxis(dir)
	if reference != (Vec2{}) {
		label, _ = dominantProfileAxis(reference)
		x = dir.Dot(reference)
		if y := reference.Cross(dir); math.Abs(y) > math.Abs(x) {
			label += "/orthogonal"
			x = y
		}
	}
	p.axis = label
	if x < 0 {
		p.p0, p.p1 = p.p1, p.p0
	}
}

func (f *Feature) usesTrimmedCells(sketchID string) bool {
	for _, id := range f.ContourIDs {
		if strings.HasPrefix(id, sketchID+"/trim/") {
			return true
		}
	}
	if len(f.ContourIDs) == 0 && f.SketchID == sketchID {
		// Automatic fill may also leave a trimmed exterior, even with no
		// user picks. Its downstream side names need the same provenance.
		for key := range f.ProfileNames {
			if strings.Contains(key, ":trim/") {
				return true
			}
		}
	}
	return false
}

// Keep old, unmodified parts readable in earlier builds. Curved text
// placement and swept conic sections can otherwise silently change shape
// on an older reader, even if the part needs no saved direction table.
func (s *Sketch) hasCurvedText() bool {
	for _, e := range s.Entities {
		if e != nil && e.Kind == EntityText && e.TextCurveID != "" {
			if g := s.Entity(e.TextCurveID); g != nil && g.Kind != EntityCenterline && g.Kind != EntityLine {
				return true
			}
		}
	}
	return false
}

// Guard features for which an earlier reader would reconstruct a
// different side wall or end face. Keep ordinary draft and parallel
// termination on the lowest compatible document version.
func (d *Document) limitVersion(f *Feature) int {
	// A driven pattern using a live stopping plane would be positioned
	// about a stale blind depth or display centre by an earlier reader.
	if f.Kind == FeatSketchPattern && f.PatternOrigin == nil {
		if seed := d.patternSeed(f); seed != nil && seed.Kind == FeatExtrude {
			if seed.EndCondition == "upToNext" {
				return 54
			}
			if sk := d.Sketch(seed.SketchID); sk != nil && seed.inclinedStop(sk.Plane) && (seed.Draft != 0 || !sk.hasCurvedLimitProfile()) {
				return 54
			}
		}
	}
	// Earlier readers assigned the same source to both bands and cannot
	// keep :dir2 on its physical side after a reversal. Dormant names on
	// a continuous taper do not change its reconstruction.
	split := false
	if f.Kind == FeatExtrude && f.Draft2 != 0 {
		stations, err := f.draftOptions().stations()
		split = err == nil && len(stations) == 3
		if split {
			for key := range f.ProfileNames {
				if strings.HasPrefix(key, draftAbove) || strings.HasPrefix(key, draftBelow) {
					if d.usesCrescentDraft(f) {
						return 55
					}
					return 54
				}
			}
		}
	}
	if f.Kind != FeatExtrude || f.Thin || f.Draft == 0 && f.Draft2 == 0 &&
		f.EndCondition != "upToSurface" && f.EndCondition != "offsetFromSurface" {
		return 0
	}
	op, sk, err := d.solidProfileInput(f)
	if err != nil || sk == nil || !op.needsRuledExtrusion(sk) {
		return 0
	}
	sk, err = prepareSolidProfile(&op, sk)
	if err != nil {
		return 0
	}
	if op.Draft == 0 && op.Draft2 == 0 {
		if sk.hasCurvedLimitProfile() {
			return 53
		}
		return 0
	}
	regions, err := sk.profileRegions()
	if err != nil {
		return 0
	}
	// Check all regions first. A selected convex region must not hide a
	// second, crescent-shaped region on the same extrusion.
	if hasCrescentRegion(regions) {
		return 55
	}
	version := 0
	for _, r := range regions {
		if len(r) != 0 {
			if op.needsAdaptiveDraft(sk.Plane, r) {
				return 54
			}
			if multiArcDraft(r[0]) {
				return 54
			}
			if _, _, ok := arcDraftProfile(r[0]); ok {
				if split || op.EndCondition == "upToNext" || op.inclinedStop(sk.Plane) {
					return 54
				}
				version = 53
			}
		}
	}
	if op.needsTangentDraftVersion(sk) {
		return 54
	}
	return version
}

// Only inspect the old chord grouping when the active name table may
// contain a repaired wall. A hashed name from a previous edit alone does
// not require a newer reader when all spans are distinct again.
func (f *Feature) needsTangentDraftVersion(s *Sketch) bool {
	if len(f.ProfileNames) == 0 || !s.hasProfileEntity(EntityArc) {
		return false
	}
	renamed := f.ReorderedProfile
	for _, id := range f.ProfileNames {
		if strings.HasPrefix(string(id), f.ID+":side:src:") {
			renamed = true
			break
		}
	}
	if !renamed {
		return false
	}
	opts := f.draftOptions()
	switch {
	case f.EndCondition == "upToNext" || f.inclinedStop(s.Plane):
		opts.Depth = 1 // fixed trial section in earlier readers
	case f.EndCondition == "upToSurface" || f.EndCondition == "offsetFromSurface" || f.EndCondition == "upToVertex":
		depth, err := targetDepth(s, f)
		if err != nil {
			return false
		}
		opts.Depth = depth
	}
	stations, err := opts.stations()
	if err != nil {
		return false
	}
	regions, err := s.Region()
	if err != nil {
		return false
	}
	spans := s.cornerSpans()
	for _, reg := range regions {
		for _, loop := range append([][]Vec2{reg.Outer}, reg.Holes...) {
			lower, err := draftDisplayLoop(loop, spans, stations[0].offset)
			if err != nil {
				continue
			}
			groups, walls, err := spans.tangentDraftGroups(loop, groupSmoothLoopSegments(lower))
			if err != nil {
				continue
			}
			for i, wall := range walls {
				if wall.ordinal < 0 && f.ProfileNames[spans.wallSource(s, loop, groups[i], false)] != "" {
					return true
				}
			}
		}
	}
	return false
}

func (d *Document) needsProfileVersion(f *Feature) bool {
	if f.Kind == FeatRevolve && len(f.ContourIDs) > 0 {
		return true
	}
	if f.Kind != FeatRevolve && f.Kind != FeatExtrude {
		return false
	}
	usesNewProfile := func(id string) bool {
		if f.usesTrimmedCells(id) {
			return true
		}
		if f.Kind == FeatRevolve {
			if s := d.Sketch(id); s != nil {
				for _, e := range s.Entities {
					if e != nil && !e.Construction {
						switch e.Kind {
						case EntityConic, EntityParabola, EntityPartialEllipse, EntityCenterpointArcSlot:
							return true
						}
					}
				}
			}
		}
		return false
	}
	if usesNewProfile(f.SketchID) {
		return true
	}
	for _, id := range f.ProfileSketchIDs {
		if usesNewProfile(id) {
			return true
		}
	}
	return false
}

// Bind after a successful build only. Directions are immutable, including
// those of temporarily deleted supports. Cold replays, previews and edits
// in another document must not alter this sketch's original frame.
func (d *Document) bindProfileDirections(f *Feature) {
	if f.Kind != FeatExtrude && f.Kind != FeatRevolve || f.Thin {
		return
	}
	for _, id := range append([]string{f.SketchID}, f.ProfileSketchIDs...) {
		if !f.usesTrimmedCells(id) {
			continue
		}
		s := d.Sketch(id)
		if s == nil {
			continue
		}
		var dirs map[string]Vec2
		for _, e := range s.Entities {
			if e == nil || e.Kind != EntityLine || e.Construction || e.ID == "" || len(e.Pts) < 2 {
				continue
			}
			if _, bound := s.ProfileDirections[e.ID]; bound {
				continue
			}
			v := e.Pts[1].Sub(e.Pts[0])
			if !isFiniteVec2(v) || !isFinite(v.Len()) || v.Len() <= profileVertexTol {
				continue
			}
			if _, sign := dominantProfileAxis(v); sign < 0 {
				v = v.Scale(-1)
			}
			if dirs == nil {
				dirs = maps.Clone(s.ProfileDirections)
				if dirs == nil {
					dirs = map[string]Vec2{}
				}
			}
			dirs[e.ID] = v
		}
		if dirs != nil {
			s.ProfileDirections = dirs
		}
	}
}

func (s *Sketch) validateProfileDirections(version int) error {
	for id, v := range s.ProfileDirections {
		_, dir := dominantProfileAxis(v)
		if version < 52 || id == "" || !isFiniteVec2(v) || !isFinite(v.Len()) || v.Len() <= profileVertexTol || dir <= 0 {
			return fmt.Errorf("草图 %s 的轮廓方向无效或文档版本低于 52", s.Name)
		}
	}
	return nil
}
