package cad

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
)

// RebuildStats counts active features only. A suppressed or rolled-back
// feature does not contribute to either count.
type RebuildStats struct {
	Reused        int    `json:"reused"`
	Evaluated     int    `json:"evaluated"`
	FirstChanged  string `json:"firstChanged,omitempty"`
	ReusedDisplay bool   `json:"reusedDisplay"`
	Forced        bool   `json:"forced"`
}

const maxRebuildCacheBytes = 32 << 20

// Keep private copies. Preview, undo, another document and a failed MCP
// transaction must not be able to mutate an earlier checkpoint.
type featureCheckpoint struct {
	hash       [32]byte
	effect     *Mesh
	bodies     []*Mesh
	surfaces   []*SurfaceBody
	op         string
	bytes      int64
	sheetMetal *SheetMetalBuildState // Sheet Metal
	weldment   *WeldmentBuildState   // W3-A: Weldments
}

type rebuildCache struct {
	imported       string
	flattened      bool // Sheet Metal
	entries        []*featureCheckpoint
	display        []*Tessellation
	surfaceDisplay []*Tessellation
	bytes          int64
	complete       bool
}

func meshBytes(m *Mesh) int64 {
	if m == nil {
		return 0
	}
	return 128 + int64(len(m.Verts))*24 + int64(len(m.Tris))*24 + int64(len(m.FaceIDs))*16 + int64(len(m.Faces))*256
}
func copyBodies(ms []*Mesh) []*Mesh {
	if ms == nil {
		return nil
	}
	out := make([]*Mesh, len(ms))
	for i, m := range ms {
		out[i] = m.Clone()
	}
	return out
}
func copyDisplay(src []*Tessellation) []*Tessellation {
	out := make([]*Tessellation, len(src))
	for i, t := range src {
		c := *t
		c.Positions = slices.Clone(t.Positions)
		c.Normals = slices.Clone(t.Normals)
		c.Edges = slices.Clone(t.Edges)
		c.OpenEdges = slices.Clone(t.OpenEdges)
		c.FaceGroups = slices.Clone(t.FaceGroups)
		c.EdgeGroups = slices.Clone(t.EdgeGroups)
		for j, e := range t.EdgeGroups {
			c.EdgeGroups[j].Points = slices.Clone(e.Points)
		}
		out[i] = &c
	}
	return out
}

// Call after resolving the support at this position in the history. The
// ordered prefix accounts for all preceding boolean and body operations.
// Remaining inputs are the feature, its own sketches and reference geometry.
func (d *Document) featureDigest(f *Feature) ([32]byte, error) {
	feature := *f
	feature.Name, feature.Error, feature.Hidden = "", "", false
	input := struct {
		Feature    Feature
		Sketches   []Sketch
		Sketches3D []Sketch3D // W2-C
		Planes     []*RefPlane
		Axes       []*RefAxis
		SheetMetal *SheetMetalParams // Sheet Metal
		Curves3D   []*Curve3D        // W2-B
	}{Feature: feature, Planes: d.RefPlanes, Axes: d.RefAxes, SheetMetal: d.SheetMetal, Curves3D: d.Curves3D}
	for _, id := range f.sketchIDs() {
		if id == "" {
			continue
		}
		if sk := d.Sketch(id); sk != nil {
			s := *sk
			s.Name, s.Hidden = "", false
			input.Sketches = append(input.Sketches, s)
		} else if sk3 := d.Sketch3D(id); sk3 != nil { // W2-C
			s := *sk3
			s.Name, s.Hidden = "", false
			input.Sketches3D = append(input.Sketches3D, s)
		}
	}
	data, err := json.Marshal(input)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(data), nil
}

func (cache *rebuildCache) remember(hash [32]byte, f *Feature, res *BuildResult) {
	size := int64(192) + meshBytes(res.Effects[f.ID])
	for _, m := range res.Bodies {
		size += meshBytes(m)
	}
	for _, sb := range res.SurfaceBodies {
		if sb != nil {
			size += 128 + meshBytes(sb.Mesh)
		}
	}
	if cache.bytes+size > maxRebuildCacheBytes {
		cache.complete = false
		return
	}
	cache.bytes += size
	cache.entries = append(cache.entries, &featureCheckpoint{
		hash: hash, bodies: copyBodies(res.Bodies), surfaces: copySurfaceBodies(res.SurfaceBodies), effect: res.Effects[f.ID].Clone(), op: res.Ops[f.ID], bytes: size,
		sheetMetal: cloneSheetMetalState(res.SheetMetal), // Sheet Metal
		weldment:   cloneWeldmentState(res.Weldment),     // W3-A: Weldments
	})
}

func (cache *rebuildCache) restore(previous *rebuildCache, hash [32]byte, f *Feature, res *BuildResult) bool {
	if previous == nil || previous.imported != cache.imported || len(cache.entries) >= len(previous.entries) {
		return false
	}
	entry := previous.entries[len(cache.entries)]
	if entry.hash != hash {
		return false
	}
	cache.entries = append(cache.entries, entry)
	cache.bytes += entry.bytes
	res.Bodies = copyBodies(entry.bodies)
	res.SurfaceBodies = copySurfaceBodies(entry.surfaces)
	res.Effects[f.ID] = entry.effect.Clone()
	res.Ops[f.ID] = entry.op
	res.SheetMetal = cloneSheetMetalState(entry.sheetMetal) // Sheet Metal
	res.Weldment = cloneWeldmentState(entry.weldment)       // W3-A: Weldments
	res.Stats.Reused++
	return true
}

func (cache *rebuildCache) rememberDisplay(src, surfSrc []*Tessellation) {
	size := cache.bytes
	calc := func(list []*Tessellation) {
		for _, t := range list {
			size += 256 + int64(len(t.Positions)+len(t.Edges)+len(t.OpenEdges)+len(t.Normals))*8 + int64(len(t.FaceGroups))*176 + int64(len(t.EdgeGroups))*240
			for _, e := range t.EdgeGroups {
				size += int64(len(e.Points)) * 24
			}
		}
	}
	calc(src)
	calc(surfSrc)
	if size <= maxRebuildCacheBytes {
		cache.display = copyDisplay(src)
		cache.surfaceDisplay = copyDisplay(surfSrc)
	}
}

// RebuildFrom uses only a matching, uninterrupted prefix of a previous
// build. A cache miss, a failure or a memory limit falls back to evaluation.
// Passing nil forces evaluation and seeds a new cache for the next edit.
func (d *Document) RebuildFrom(previous *BuildResult) *BuildResult {
	var old *rebuildCache
	if previous != nil {
		old = previous.cache
	}
	return d.rebuild(old, true)
}
