package cad

import (
	"fmt"
	"slices"
	"strings"
)

// Before the sketch direction table, a line ending on a circle used the
// authored endpoint instead of the secant root in its interval name. Recover
// the former key only at the same original endpoint. Never use region order,
// proximity to another edge or a guessed pick inside the old profile.
func (e profileInterval) oldSecant() profileInterval {
	if e.oldBegin != nil {
		e.begin = *e.oldBegin
	}
	if e.oldEnd != nil {
		e.end = *e.oldEnd
	}
	return e
}

type secantUpgrade struct {
	cells   []ProfileCell
	aliases map[string]string
}

func (s *Sketch) secantUpgrade() secantUpgrade {
	up := secantUpgrade{}
	if len(s.ProfileDirections) != 0 || !s.hasProfileEntity(EntityCircle) || !s.hasProfileEntity(EntityLine) {
		return up
	}
	up.cells = s.ProfileReferences()
	up.aliases = make(map[string]string)
	for _, c := range up.cells {
		if len(c.intervals) < 2 || c.ellipticCap() {
			continue
		}
		edges := mergeProfileIntervals(c.intervals)
		changed := false
		for i, e := range edges {
			edges[i] = e.oldSecant()
			changed = changed || e.begin != edges[i].begin || e.end != edges[i].end
		}
		if changed {
			old, _ := s.intervalIdentity(edges)
			if _, exists := up.aliases[old]; exists {
				up.aliases[old] = "" // no unique correspondence
			} else {
				up.aliases[old] = c.ID
			}
		}
	}
	for _, c := range up.cells {
		delete(up.aliases, c.ID)
	}
	return up
}

// Carry over the recorded public wall names as well as the selected cells.
// Derive them after cancelling internal edges, just like a real rebuild.
// If an old and a new key already reserve different names, fail closed.
func (up secantUpgrade) apply(s *Sketch, f *Feature) {
	var updated []string
	for i, id := range f.ContourIDs {
		if name := up.aliases[id]; name != "" {
			if updated == nil {
				updated = slices.Clone(f.ContourIDs)
			}
			updated[i] = name
		}
	}
	if updated == nil {
		return
	}
	ids := make(map[string]bool, len(updated))
	for _, id := range updated {
		if ids[id] {
			return
		}
		ids[id] = true
	}
	bounds, _ := boundaryCells(up.cells, ids)
	_, edges, err := profileBoundarySources(bounds)
	if err != nil {
		return
	}
	prefix := fmt.Sprintf("%d:%s:line:", len(f.SketchID), f.SketchID)
	if len(f.ProfileSketchIDs) > 0 {
		prefix += s.ID + "/"
	}
	changes := make(map[string]string)
	for _, edge := range edges {
		if edge.kind != 0 {
			continue
		}
		from, to := prefix+edge.oldSecant().name(), prefix+edge.name()
		if from == to || f.ProfileNames[from] == "" {
			continue
		}
		if f.ProfileNames[to] != "" || changes[from] != "" {
			return
		}
		changes[from] = to
	}
	for from, to := range changes {
		f.ProfileNames[to] = f.ProfileNames[from]
		delete(f.ProfileNames, from)
	}
	f.ContourIDs = updated
}

func (d *Document) upgradeSecantIDs() {
	cache := map[string]secantUpgrade{}
	for _, f := range d.Features {
		if len(f.ContourIDs) == 0 || f.Kind != FeatExtrude && f.Kind != FeatRevolve {
			continue
		}
		for _, id := range append([]string{f.SketchID}, f.ProfileSketchIDs...) {
			if !slices.ContainsFunc(f.ContourIDs, func(name string) bool {
				return strings.HasPrefix(name, id+"/trim/") || strings.HasPrefix(name, id+"/wire/")
			}) {
				continue
			}
			s := d.Sketch(id)
			if s == nil {
				continue
			}
			up, ok := cache[id]
			if !ok {
				up = s.secantUpgrade()
				cache[id] = up
			}
			if len(up.aliases) != 0 {
				up.apply(s, f)
			}
		}
	}
}
