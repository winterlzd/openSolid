package cad

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"strconv"
	"strings"
)

// A profile's traversal order is not an identity. Retain the original public
// face name for each uniquely traced sketch wall, including tombstones for
// deleted entities. New walls must never inherit a retired name. This also
// stabilizes all edge IDs derived from the two adjacent faces.
func (index spanIndex) wallSource(s *Sketch, loop []Vec2, segments []int, thin bool) string {
	if len(index) == 0 || len(segments) == 0 {
		return ""
	}
	var source *Entity
	for _, i := range segments {
		e := index.owner(loop[i], loop[(i+1)%len(loop)])
		if e == nil || e.ID == "" || source != nil && source != e {
			return ""
		}
		source = e
	}
	key := fmt.Sprintf("%d:%s:%s:%s", len(s.ID), s.ID, source.Kind, source.ID)
	if thin {
		return "thin:" + key
	}
	return key
}

func (f *Feature) validateProfileNames() error {
	if len(f.ProfileNames) == 0 {
		return nil
	}
	prefix := "side:"
	if f.Kind == FeatRevolve {
		prefix = "rev:"
	} else if f.Kind != FeatExtrude {
		return fmt.Errorf("非轮廓特征不能包含轮廓面标识")
	}
	used := map[TopoID]bool{}
	for key, id := range f.ProfileNames {
		if key == "" || !strings.HasPrefix(string(id), f.ID+":"+prefix) || strings.ContainsAny(string(id), "|#") || used[id] {
			return fmt.Errorf("特征 %s 的轮廓面标识无效或重复", f.ID)
		}
		used[id] = true
	}
	return nil
}

func profileSourceID(featureID, prefix, source string) TopoID {
	digest := sha256.Sum256([]byte(source))
	return makeFaceID(featureID, fmt.Sprintf("%s:src:%x", prefix, digest[:12]))
}

// A repaired tangent group had an ordinal but no unique source. Its
// old name therefore never made it into ProfileNames. A missing ordinal
// is not provably free after such a repair. Parse the length-prefixed
// sketch key so an entity ID containing ":arc:" cannot opt a line in.
func (f *Feature) hasArcAlias(key string, id TopoID) bool {
	if f.Kind != FeatExtrude || !strings.HasPrefix(string(id), f.ID+":side:src:") {
		return false
	}
	key = strings.TrimPrefix(strings.TrimPrefix(key, draftAbove), draftBelow)
	size, tail, ok := strings.Cut(key, ":")
	if !ok {
		return false
	}
	n, err := strconv.Atoi(size)
	return err == nil && n >= 0 && n < len(tail) && strings.HasPrefix(tail[n:], ":"+string(EntityArc)+":")
}

func (f *Feature) isWallOrdinal(id TopoID) bool {
	tail, ok := strings.CutPrefix(string(id), f.ID+":side:")
	return ok && len(tail) > 0 && tail[0] >= '0' && tail[0] <= '9'
}

func (f *Feature) bindProfileNames(m *Mesh) error {
	if m == nil || f.Kind != FeatExtrude && f.Kind != FeatRevolve {
		return nil
	}
	names := maps.Clone(f.ProfileNames)
	if names == nil {
		names = make(map[string]TopoID)
	}
	reserved := map[TopoID]bool{}
	protectOrdinals := false
	for key, id := range names {
		reserved[id] = true
		protectOrdinals = protectOrdinals || f.hasArcAlias(key, id)
	}
	// One entity split across multiple walls cannot be rebound by its ID.
	counts := map[string]int{}
	for _, sf := range m.Faces {
		counts[sf.profileSource]++
	}
	renames := make(map[TopoID]TopoID)
	for id, sf := range m.Faces {
		source := sf.profileSource
		if source == "" || counts[source] != 1 {
			if reserved[id] {
				return fmt.Errorf("轮廓面 %s 的源图元已分裂或无法唯一追踪，请重新选择", id)
			}
			continue
		}
		target, exists := names[source]
		if !exists {
			target = id
			if reserved[id] || protectOrdinals && f.isWallOrdinal(id) {
				prefix := "side"
				if f.Kind == FeatRevolve {
					prefix = "rev"
				}
				target = profileSourceID(f.ID, prefix, source)
				// A replacement for a retired secondary wall must keep the
				// secondary suffix as well. Existing stored names are final.
				if (strings.HasPrefix(source, draftBelow) || strings.HasPrefix(source, draftAbove)) && strings.HasSuffix(string(id), ":dir2") {
					target += ":dir2"
				}
				if reserved[target] {
					return fmt.Errorf("轮廓面 %s 标识冲突", target)
				}
			}
			names[source] = target
			reserved[target] = true
		}
		if target != id {
			renames[id] = target
		}
	}
	if len(renames) > 0 {
		// Apply permutations simultaneously: A->B and B->A must not overwrite
		// one another, including in the per-triangle provenance array.
		faces := make(map[TopoID]FaceSurface, len(m.Faces))
		for id, sf := range m.Faces {
			if target, ok := renames[id]; ok {
				id, sf.ID = target, target
			}
			if _, dup := faces[id]; dup {
				return fmt.Errorf("轮廓面 %s 匹配不唯一", id)
			}
			faces[id] = sf
		}
		for i, id := range m.FaceIDs {
			if target, ok := renames[id]; ok {
				m.FaceIDs[i] = target
			}
		}
		m.Faces = faces
		f.ReorderedProfile = true
	}
	if len(names) > 0 {
		f.ProfileNames = names
	}
	return nil
}
