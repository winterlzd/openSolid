package cad

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"unsafe"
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
	profilePivot scalePivot
	pendingScale string
	scaleProblem string
	nextLimit    *FaceRef
	edit         *bodyEdit
	pipe         PipeInfo
	surface      SurfaceBody
	normalWall   *NormalWallReport
	picks        []detailPick // immutable selectors resolved at the input of this feature
	walls        []wallPick
	hash         [32]byte
	effect       *Mesh
	bodies       []*Mesh
	op           string
	bytes        int64
	weldment     *WeldmentBuildState // port-weldments
}

type rebuildCache struct {
	imported string
	entries  []*featureCheckpoint
	display  []*Tessellation
	bytes    int64
	complete bool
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
		c.FaceGroups = slices.Clone(t.FaceGroups)
		c.EdgeGroups = slices.Clone(t.EdgeGroups)
		// One coordinate buffer per body. Clip every slice to its own
		// length so appending points cannot overwrite the next edge.
		n := 0
		for j := range t.EdgeGroups {
			n += len(t.EdgeGroups[j].Points)
		}
		points := make([]Vec3, n)
		for j := range c.EdgeGroups {
			edge := &c.EdgeGroups[j]
			if edge.Points != nil {
				count := copy(points, edge.Points)
				edge.Points = points[:count:count]
				points = points[count:]
			}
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
		Feature        Feature
		DatumStop      *FaceRef `json:",omitempty"`
		SolidKnitExact bool     `json:",omitempty"`
		Sketches       []Sketch
		Sketches3D     []Sketch3D // port-sketch3d
		MirrorPlane    *Plane     `json:",omitempty"`
		TrimPlane      *Plane     `json:",omitempty"`
		ToolPlane      *Plane     `json:",omitempty"`
		PatternAxis    *[2]Vec3   `json:",omitempty"`
		Curves3D       []*Curve3D // port-part-adv
	}{
		Feature: feature, DatumStop: f.datumStop,
		SolidKnitExact: (f.KnitSolid() || d.ExactNormalWall(f) || f.Kind == FeatReplaceFace && f.SourceFeature != "") && d.RequireExact,
		Curves3D:       d.Curves3D,
	}
	// Hash the placement actually consumed at this step. The reference
	// resolver has already checked the sources and refreshed any attached
	// sketches and extrusion stops. Later points or axes (and display-only
	// renames) must not invalidate the solid they were picked from.
	support := func(id string) *Plane {
		if id != "" {
			if p := d.RefPlaneByID(id); p != nil {
				return &p.Plane
			}
		}
		return nil
	}
	input.MirrorPlane = support(f.MirrorPlane)
	input.TrimPlane = support(f.TrimPlane)
	if f.Weldment != nil {
		input.ToolPlane = support(f.Weldment.ToolPlane)
	}
	if f.Kind == FeatCircular && f.Axis != "" {
		if a := d.RefAxisByID(f.Axis); a != nil {
			input.PatternAxis = &[2]Vec3{a.Origin, a.Dir}
		}
	}
	for _, id := range f.sketchIDs() {
		if id == "" {
			continue
		}
		if sk := d.Sketch(id); sk != nil {
			s := *sk
			s.Name, s.Hidden = "", false
			if s.SupportRef != nil {
				s.Support = "" // display label, separate from the resolved plane and reference ID
			}
			input.Sketches = append(input.Sketches, s)
		} else if sk3 := d.Sketch3D(id); sk3 != nil { // port-sketch3d
			s := *sk3
			s.Name, s.Hidden = "", false
			input.Sketches3D = append(input.Sketches3D, s)
		}
	}
	data, err := json.Marshal(&input)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(data), nil
}

func (cache *rebuildCache) remember(hash [32]byte, f *Feature, res *BuildResult, pivot scalePivot) {
	size := int64(unsafe.Sizeof(featureCheckpoint{})) + meshBytes(res.Effects[f.ID])
	size += int64(len(res.detailPicks[f.ID])) * int64(unsafe.Sizeof(detailPick{}))
	size += int64(len(res.wallPicks[f.ID])) * int64(unsafe.Sizeof(wallPick{}))
	for _, pick := range res.detailPicks[f.ID] {
		if pick.repeat != nil {
			size += 128
		} // analytic supports and edge name
	}
	for _, m := range res.Bodies {
		size += meshBytes(m)
	}
	if edit := res.bodyEdits[f.ID]; edit != nil {
		size += int64(64 + len(edit.problem) + cap(edit.values)*8)
		for _, step := range edit.additional {
			size += int64(64 + cap(step.Values)*8)
		}
	}
	if cache.bytes+size > maxRebuildCacheBytes {
		cache.complete = false
		return
	}
	cache.bytes += size
	var surface SurfaceBody
	if s := res.Surface(f.ID); s != nil {
		surface = *s
	}
	var wall *NormalWallReport
	if f.Kind == FeatThicken {
		wall = res.Surface(f.SourceFeature).NormalWall
	}
	cache.entries = append(cache.entries, &featureCheckpoint{
		profilePivot: pivot,
		edit:         res.bodyEdits[f.ID],
		pendingScale: res.pendingScale,
		scaleProblem: res.scaleProblem,
		nextLimit:    res.nextLimits[f.ID],
		normalWall:   wall,
		pipe:         res.pipes[f.ID],
		surface:      surface,
		walls:        res.wallPicks[f.ID],
		picks:        res.detailPicks[f.ID],
		hash:         hash,
		bodies:       copyBodies(res.Bodies),
		effect:       res.Effects[f.ID].Clone(),
		op:           res.Ops[f.ID],
		bytes:        size,
		weldment:     cloneWeldmentState(res.Weldment), // port-weldments
	})
}

func (cache *rebuildCache) restore(previous *rebuildCache, hash [32]byte, f *Feature, res *BuildResult, measuring bool) *featureCheckpoint {
	if previous == nil || previous.imported != cache.imported || len(cache.entries) >= len(previous.entries) {
		return nil
	}
	entry := previous.entries[len(cache.entries)]
	if entry.hash != hash || measuring && entry.pendingScale != "" {
		return nil
	}
	cache.entries = append(cache.entries, entry)
	cache.bytes += entry.bytes
	// Before the first miss, only reference refresh and face recording read
	// these meshes. A legacy mesh may need EnsureTopology during a lookup.
	// Keep those writes off the shared checkpoint even on a cache hit.
	res.Bodies = entry.bodies
	for _, m := range entry.bodies {
		if m != nil && len(m.Tris) > 0 && (len(m.FaceIDs) != len(m.Tris) || len(m.Faces) == 0) {
			res.Bodies = copyBodies(entry.bodies)
			break
		}
	}
	res.pendingScale = entry.pendingScale
	res.scaleProblem = entry.scaleProblem
	res.Effects[f.ID] = entry.effect.Clone()
	res.Ops[f.ID] = entry.op
	if f.Kind == FeatPipe {
		res.pipes[f.ID] = entry.pipe
	}
	if entry.op == "surface" {
		res.registerSurface(f, entry.surface)
	} else if f.KnitSolid() {
		res.consumeKnitSources(f)
	} else if f.Kind == FeatReplaceFace && f.SourceFeature != "" {
		res.Surface(f.SourceFeature).ConsumedBy = f.ID
	} else if f.Kind == FeatThicken {
		src := res.Surface(f.SourceFeature)
		src.ConsumedBy, src.NormalWall = f.ID, entry.normalWall
	}
	if len(entry.picks) != 0 {
		res.detailPicks[f.ID] = entry.picks
	}
	res.rememberWalls(f.ID, entry.walls)
	res.rememberEdit(f.ID, entry.edit)
	if entry.nextLimit != nil {
		if res.nextLimits == nil {
			res.nextLimits = map[string]*FaceRef{}
		}
		res.nextLimits[f.ID] = entry.nextLimit
	}
	res.Weldment = cloneWeldmentState(entry.weldment) // port-weldments
	res.Stats.Reused++
	return entry
}

func (cache *rebuildCache) rememberDisplay(src []*Tessellation) {
	// Sizeof counts the slice headers and pointers in each record. Charge
	// their coordinate data and immutable analytic trims separately.
	size := cache.bytes
	for _, t := range src {
		size += int64(unsafe.Sizeof(t) + unsafe.Sizeof(*t))
		size += int64(len(t.Positions)+len(t.Edges)+len(t.Normals)) * 8
		size += int64(len(t.FaceGroups)) * int64(unsafe.Sizeof(FaceGroup{}))
		size += int64(len(t.EdgeGroups)) * int64(unsafe.Sizeof(EdgeGroup{}))
		for j := range t.EdgeGroups {
			e := &t.EdgeGroups[j]
			size += int64(len(e.Points)) * int64(unsafe.Sizeof(Vec3{}))
			if e.profileEllipse != nil {
				size += int64(unsafe.Sizeof(*e.profileEllipse))
			}
			if e.rimEnds != nil {
				size += int64(unsafe.Sizeof(*e.rimEnds))
			}
		}
	}
	if size <= maxRebuildCacheBytes {
		cache.display = copyDisplay(src)
	}
}

// RebuildFrom uses only a matching, uninterrupted prefix of a previous
// build. A cache miss, a failure or a memory limit falls back to evaluation.
// Passing nil forces evaluation and seeds a new cache for the next edit.
func (d *Document) RebuildFrom(previous *BuildResult) *BuildResult {
	result, _ := d.RebuildContext(context.Background(), previous, nil)
	return result
}

// RebuildContext is for a private document. Never publish a partial prefix.
func (d *Document) RebuildContext(ctx context.Context, previous *BuildResult, progress func(int, int)) (*BuildResult, error) {
	return d.RebuildWithProbe(ctx, previous, progress, nil)
}

// RebuildWithProbe resolves unknown centres at the input of the scale.
// This lets an editor check downstream references on their actual planes
// before deciding whether to accept or roll back the trial.
func (d *Document) RebuildWithProbe(ctx context.Context, previous *BuildResult, progress func(int, int), probe ScaleProbe) (*BuildResult, error) {
	return d.rebuildContext(ctx, previous, progress, nil, probe)
}

func (d *Document) rebuildContext(ctx context.Context, previous *BuildResult, progress func(int, int), initial *decodedImport, probe ScaleProbe) (*BuildResult, error) {
	var old *rebuildCache
	if previous != nil {
		old = previous.cache
	}
	result := d.rebuildWithScale(old, true, initial, ctx, progress, probe)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result.recordMerges(previous)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
