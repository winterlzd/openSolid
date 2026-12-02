package cad

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"
)

// DocumentVersion is the format this build reads and writes.
const DocumentVersion = 2

// FeatureKind names a history entry.
type FeatureKind string

// Feature kinds, as the feature manager lists them.
const (
	FeatExtrude  FeatureKind = "extrude"
	FeatRevolve  FeatureKind = "revolve"
	FeatHole     FeatureKind = "hole"
	FeatPattern  FeatureKind = "pattern"
	FeatChamfer  FeatureKind = "chamfer"
	FeatFillet   FeatureKind = "fillet"
	FeatCircular FeatureKind = "circularPattern"
	FeatSweep    FeatureKind = "sweep"
	FeatLoft     FeatureKind = "loft"
	FeatMirror   FeatureKind = "mirror"
	FeatScale    FeatureKind = "scale"
	FeatShell    FeatureKind = "shell"
)

// Feature is one entry of the part's ordered history.
type Feature struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	Kind             FeatureKind `json:"kind"`
	SketchID         string      `json:"sketchId"`
	Op               string      `json:"op"` // "boss" or "cut"
	Depth            float64     `json:"depth"`
	Reverse          bool        `json:"reverse"`
	Midplane         bool        `json:"midplane"`
	Both             bool        `json:"both"`
	Angle            float64     `json:"angle"`
	Axis             string      `json:"axis"`
	Through          bool        `json:"through"`
	HoleDiameter     float64     `json:"holeDiameter"`
	Counterbore      float64     `json:"counterbore"`
	CounterboreDepth float64     `json:"counterboreDepth"`
	Countersink      float64     `json:"countersink"`
	CountersinkAngle float64     `json:"countersinkAngle"`
	SourceFeature    string      `json:"sourceFeature"`
	Count            int         `json:"count"`
	Spacing          Vec3        `json:"spacing"`
	// Detail features: chamfer distance, fillet radius, and the edges the
	// user picked, stored as endpoints because the kernel has no persistent
	// topology ids yet.
	Distance float64   `json:"distance"`
	Radius   float64   `json:"radius"`
	Edges    []EdgeRef `json:"edges,omitempty"`
	// Advanced features: extrude draft, shell wall thickness and the faces
	// it removes, sweep path, loft's second profile, mirror support plane,
	// and uniform scale.
	Draft          float64   `json:"draft,omitempty"`
	Thickness      float64   `json:"thickness,omitempty"`
	Faces          []FaceRef `json:"faces,omitempty"`
	PathSketchID   string    `json:"pathSketchId,omitempty"`
	SecondSketchID string    `json:"secondSketchId,omitempty"`
	MirrorPlane    string    `json:"mirrorPlane,omitempty"`
	Merge          bool      `json:"merge,omitempty"`
	ScaleFactor    float64   `json:"scaleFactor,omitempty"`
	Suppressed     bool      `json:"suppressed"`
	Error          string    `json:"error,omitempty"`
}

// Document is a part: its sketches, its ordered feature history and nothing
// that belongs to a window (camera, selection).
type Document struct {
	Version  int        `json:"version"`
	Title    string     `json:"title"`
	Units    string     `json:"units"`
	Sketches []*Sketch  `json:"sketches"`
	Features []*Feature `json:"features"`
	NextID   int        `json:"nextId"`
	Created  time.Time  `json:"created"`
}

// NewDocument returns an empty part with a name.
func NewDocument() *Document {
	return &Document{
		Version: DocumentVersion,
		Title:   "零件1",
		Units:   "mm",
		Created: time.Now().UTC(),
		NextID:  1,
	}
}

// NewID returns the next stable identifier for sketches and features.
func (d *Document) NewID(prefix string) string {
	d.NextID++
	return fmt.Sprintf("%s%d", prefix, d.NextID)
}

// Sketch returns a sketch by id.
func (d *Document) Sketch(id string) *Sketch {
	for _, s := range d.Sketches {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// Feature returns a feature by id.
func (d *Document) Feature(id string) *Feature {
	for _, f := range d.Features {
		if f.ID == id {
			return f
		}
	}
	return nil
}

// RemoveSketch deletes a sketch and the features that use it.
func (d *Document) RemoveSketch(id string) {
	out := d.Sketches[:0]
	for _, s := range d.Sketches {
		if s.ID != id {
			out = append(out, s)
		}
	}
	d.Sketches = out
	kept := d.Features[:0]
	for _, f := range d.Features {
		if f.SketchID != id {
			kept = append(kept, f)
		}
	}
	d.Features = kept
}

// RemoveFeature deletes a feature and every pattern that depends on it.
func (d *Document) RemoveFeature(id string) {
	out := d.Features[:0]
	for _, f := range d.Features {
		if f.ID == id || f.SourceFeature == id {
			continue
		}
		out = append(out, f)
	}
	d.Features = out
}

// BuildResult is the rebuilt geometry of a document.
type BuildResult struct {
	Bodies   []*Mesh
	Effects  map[string]*Mesh
	Ops      map[string]string
	Warnings []string
	Volume   float64
	Error    string
}

// Rebuild evaluates the history in order: every feature sees the bodies left
// by the ones before it, and a failure marks the feature without discarding
// the geometry built so far.
func (d *Document) Rebuild() *BuildResult {
	res := &BuildResult{Effects: map[string]*Mesh{}, Ops: map[string]string{}}
	for _, f := range d.Features {
		f.Error = ""
		if f.Suppressed {
			continue
		}
		mesh, err := d.featureMesh(f, res)
		if err != nil {
			f.Error = err.Error()
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s：%s", f.Name, err))
			continue
		}
		res.Effects[f.ID] = mesh
		ops := f.Op
		switch f.Kind {
		case FeatPattern:
			ops = res.Ops[f.SourceFeature]
		case FeatChamfer, FeatFillet, FeatShell:
			// Detail features cut the bodies while they build; there is no
			// separate cutter to apply here.
			ops = "detail"
		case FeatMirror:
			if f.Merge {
				ops = "merge"
			} else {
				ops = "boss"
			}
		case FeatScale:
			ops = "replace"
		}
		res.Ops[f.ID] = ops
		switch ops {
		case "cut":
			for i := range res.Bodies {
				res.Bodies[i] = Subtract(res.Bodies[i], mesh)
			}
		case "detail":
			// already applied
		case "merge":
			// Mirror with merge: the mirrored copies join the part as one
			// solid. Bodies are unioned pairwise because the CSG kernel has
			// no n-ary union. A pattern of a mirror keeps the copies as
			// bodies instead of merging them a second time.
			if f.Kind != FeatMirror {
				res.Bodies = append(res.Bodies, mesh)
				break
			}
			if len(res.Bodies) == 0 {
				res.Bodies = append(res.Bodies, mesh)
				break
			}
			merged := mesh
			for _, b := range res.Bodies {
				merged = Union(b, merged)
			}
			res.Bodies = []*Mesh{merged}
		case "replace":
			// Scale transforms the bodies built so far in place; the effect
			// mesh is only the scaled picture the feature manager reports.
			// A pattern of a scale cannot scale anything again, so its
			// copies stay ordinary bodies.
			if f.Kind != FeatScale {
				res.Bodies = append(res.Bodies, mesh)
				break
			}
			for i := range res.Bodies {
				res.Bodies[i] = ScaleMesh(res.Bodies[i], f.ScaleFactor, res.Bodies[i].Center())
			}
		default:
			res.Bodies = append(res.Bodies, mesh)
		}
	}
	// Drop bodies a cut removed entirely.
	kept := res.Bodies[:0]
	for _, b := range res.Bodies {
		if b != nil && b.Volume() > 1e-6 && len(b.Tris) > 0 {
			kept = append(kept, b)
		}
	}
	res.Bodies = kept
	for _, b := range res.Bodies {
		res.Volume += b.Volume()
	}
	if len(res.Bodies) == 0 && len(d.Features) > 0 {
		res.Error = "重建后没有实体"
	}
	return res
}

func (d *Document) featureMesh(f *Feature, res *BuildResult) (*Mesh, error) {
	switch f.Kind {
	case FeatExtrude, FeatRevolve:
		s := d.Sketch(f.SketchID)
		if s == nil {
			return nil, fmt.Errorf("缺少草图")
		}
		if f.Kind == FeatExtrude {
			return ExtrudeSketch(s, ExtrudeOptions{
				Depth: f.Depth, Reverse: f.Reverse, Midplane: f.Midplane, Both: f.Both,
				Draft: f.Draft,
			})
		}
		return RevolveSketch(s, RevolveOptions{AngleDeg: f.Angle, Axis: f.Axis, Reverse: f.Reverse})
	case FeatHole:
		s := d.Sketch(f.SketchID)
		if s == nil {
			return nil, fmt.Errorf("缺少孔位草图")
		}
		return d.holeMesh(f, s, res)
	case FeatPattern:
		src := res.Effects[f.SourceFeature]
		if src == nil {
			return nil, fmt.Errorf("阵列源特征没有生成实体")
		}
		count := f.Count
		if count < 2 {
			return nil, fmt.Errorf("阵列数量至少为 2")
		}
		out := &Mesh{}
		for i := 1; i < count; i++ {
			d := f.Spacing.Scale(float64(i))
			out.Append(src.Translate(d))
		}
		return out, nil
	case FeatCircular:
		src := res.Effects[f.SourceFeature]
		if src == nil {
			return nil, fmt.Errorf("圆周阵列的源特征没有生成实体")
		}
		count := f.Count
		if count < 2 {
			return nil, fmt.Errorf("圆周阵列数量至少为 2")
		}
		angle := f.Angle
		if angle <= 0 || angle > 360 {
			angle = 360
		}
		var axis Vec3
		switch f.Axis {
		case "x":
			axis = V3(1, 0, 0)
		case "y":
			axis = V3(0, 1, 0)
		default:
			axis = V3(0, 0, 1)
		}
		step := angle * math.Pi / 180 / float64(count)
		out := &Mesh{}
		for i := 1; i < count; i++ {
			out.Append(RotateMesh(src, axis, step*float64(i)))
		}
		return out, nil
	case FeatChamfer, FeatFillet:
		return d.detailMesh(f, res)
	case FeatShell:
		return d.shellFeature(f, res)
	case FeatSweep:
		return SweepSketch(d.Sketch(f.SketchID), d.Sketch(f.PathSketchID))
	case FeatLoft:
		return LoftSketches([]*Sketch{d.Sketch(f.SketchID), d.Sketch(f.SecondSketchID)})
	case FeatMirror:
		if len(res.Bodies) == 0 {
			return nil, fmt.Errorf("镜像需要已有实体")
		}
		plane := mirrorSupport(f.MirrorPlane)
		out := &Mesh{}
		for _, b := range res.Bodies {
			out.Append(MirrorMesh(b, plane))
		}
		return out, nil
	case FeatScale:
		if f.ScaleFactor <= 0 {
			return nil, fmt.Errorf("缩放比例必须大于 0")
		}
		if len(res.Bodies) == 0 {
			return nil, fmt.Errorf("缩放需要已有实体")
		}
		out := &Mesh{}
		for _, b := range res.Bodies {
			out.Append(ScaleMesh(b, f.ScaleFactor, b.Center()))
		}
		return out, nil
	}
	return nil, fmt.Errorf("未知特征类型")
}

// mirrorSupport maps the mirror feature's named plane to a sketch support.
func mirrorSupport(name string) Plane {
	switch name {
	case "Top":
		return PlaneXZ()
	case "Right":
		return PlaneYZ()
	default:
		return PlaneXY()
	}
}

// shellFeature hollows every body built so far. It computes all shells
// before replacing any body, so a body that cannot be shelled fails the
// whole feature instead of leaving the part half-hollowed.
func (d *Document) shellFeature(f *Feature, res *BuildResult) (*Mesh, error) {
	if len(res.Bodies) == 0 {
		return nil, fmt.Errorf("抽壳需要已有实体")
	}
	shells := make([]*Mesh, len(res.Bodies))
	removed := &Mesh{}
	for i, b := range res.Bodies {
		shell, rem, err := ShellMesh(b, f.Thickness, f.Faces)
		if err != nil {
			return nil, err
		}
		shells[i] = shell
		removed.Append(rem)
	}
	for i := range shells {
		res.Bodies[i] = shells[i]
	}
	return removed, nil
}

// detailMesh applies a chamfer or fillet to the picked edges. It matches every
// edge before cutting anything, so a model whose edges changed fails the whole
// feature instead of rounding half of it.
func (d *Document) detailMesh(f *Feature, res *BuildResult) (*Mesh, error) {
	if len(f.Edges) == 0 {
		return nil, fmt.Errorf("未选择边线")
	}
	if f.Kind == FeatChamfer && f.Distance <= 0 {
		return nil, fmt.Errorf("倒角距离必须大于 0")
	}
	if f.Kind == FeatFillet && f.Radius <= 0 {
		return nil, fmt.Errorf("圆角半径必须大于 0")
	}
	type hit struct {
		body int
		edge StructuralEdge
	}
	var hits []hit
	for _, ref := range f.Edges {
		matched := false
		for bi, body := range res.Bodies {
			min, max := body.Bounds()
			tol := max.Sub(min).Len() * 0.01
			if tol < 0.2 {
				tol = 0.2
			}
			if se, ok := MatchEdge(body.StructuralEdges(20), ref, tol); ok {
				hits = append(hits, hit{body: bi, edge: se})
				matched = true
				break
			}
		}
		if !matched {
			return nil, fmt.Errorf("找不到所选的边线，模型可能已改变")
		}
	}
	removed := &Mesh{}
	for _, h := range hits {
		var cutter *Mesh
		if f.Kind == FeatChamfer {
			cutter = ChamferCutter(h.edge, f.Distance)
		} else {
			cutter = FilletCutter(h.edge, f.Radius)
		}
		if cutter == nil || cutter.Volume() < 1e-9 {
			continue
		}
		res.Bodies[h.body] = Subtract(res.Bodies[h.body], cutter)
		removed.Append(cutter)
	}
	if removed.Volume() < 1e-9 {
		return nil, fmt.Errorf("所选边线无法生成圆角/倒角（可能不是凸边）")
	}
	return removed, nil
}

// holeMesh builds the cutter for a hole wizard feature: one cutter per point
// or circle centre of the sketch.
func (d *Document) holeMesh(f *Feature, s *Sketch, res *BuildResult) (*Mesh, error) {
	if f.HoleDiameter <= 0 {
		return nil, fmt.Errorf("孔径必须大于 0")
	}
	// Depth: through all unless a blind depth is given.
	depth := f.Depth
	if f.Through || depth <= 0 {
		depth = d.throughDepth(res)
	}
	start := -d.throughDepth(res) * 0.05
	cutter := &Mesh{}
	centres := []Vec2{}
	for _, e := range s.Entities {
		switch e.Kind {
		case EntityPoint:
			if len(e.Pts) > 0 {
				centres = append(centres, e.Pts[0])
			}
		case EntityCircle:
			centres = append(centres, e.Pts[0])
		}
	}
	if len(centres) == 0 {
		return nil, fmt.Errorf("孔位草图中没有点或圆")
	}
	n := s.Plane.Normal()
	dir := n.Scale(-1)
	origin := s.Plane.ToWorld(V2(0, 0)).Add(n.Scale(start))
	for _, c := range centres {
		base := s.Plane.ToWorld(c).Add(n.Scale(start))
		_ = origin
		body := CylinderMesh(base, dir, f.HoleDiameter/2, depth, 32)
		if f.Countersink > 0 {
			angle := f.CountersinkAngle
			if angle <= 0 || angle >= 180 {
				angle = 82
			}
			coneDepth := (f.Countersink/2 - f.HoleDiameter/2) / math.Tan((angle/2)*math.Pi/180)
			if coneDepth > 0 {
				body.Append(ConeMesh(base, dir, f.Countersink/2, f.HoleDiameter/2, coneDepth, 32))
			}
		} else if f.Counterbore > 0 && f.CounterboreDepth > 0 {
			body.Append(CylinderMesh(base, dir, f.Counterbore/2, f.CounterboreDepth, 32))
		}
		cutter.Append(body)
	}
	out := cutter.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-6 {
		return nil, fmt.Errorf("孔切割体无效")
	}
	return out, nil
}

func (d *Document) throughDepth(res *BuildResult) float64 {
	var min, max Vec3
	if len(res.Bodies) == 0 {
		return 200
	}
	min, max = res.Bodies[0].Bounds()
	for _, b := range res.Bodies[1:] {
		bmin, bmax := b.Bounds()
		min.X, min.Y, min.Z = math.Min(min.X, bmin.X), math.Min(min.Y, bmin.Y), math.Min(min.Z, bmin.Z)
		max.X, max.Y, max.Z = math.Max(max.X, bmax.X), math.Max(max.Y, bmax.Y), math.Max(max.Z, bmax.Z)
	}
	diag := max.Sub(min).Len()
	if diag < 1 {
		diag = 100
	}
	return diag * 1.2
}

// Marshal renders the document as the JSON this build reads.
func (d *Document) Marshal() ([]byte, error) {
	cp := *d
	return json.MarshalIndent(&cp, "", "  ")
}

// UnmarshalDocument reads a saved part, migrating older version numbers.
func UnmarshalDocument(data []byte) (*Document, error) {
	var d Document
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("文档格式无法识别: %w", err)
	}
	if d.Version > DocumentVersion {
		return nil, fmt.Errorf("文档版本 %d 高于本程序支持的 %d", d.Version, DocumentVersion)
	}
	if d.Version < 1 {
		d.Version = 1
	}
	if d.Units == "" {
		d.Units = "mm"
	}
	for _, s := range d.Sketches {
		if s.Plane.Normal().Len() < 0.5 {
			s.Plane = PlaneXY()
		}
	}
	return &d, nil
}

// FeatureSummary is what the feature manager shows for one entry.
type FeatureSummary struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	Op         string  `json:"op"`
	SketchID   string  `json:"sketchId"`
	Suppressed bool    `json:"suppressed"`
	Error      string  `json:"error,omitempty"`
	Volume     float64 `json:"volume"`
}

// Summary lists features in history order.
func (d *Document) Summary(res *BuildResult) []FeatureSummary {
	out := make([]FeatureSummary, 0, len(d.Features))
	for _, f := range d.Features {
		v := 0.0
		if m := res.Effects[f.ID]; m != nil {
			v = m.Volume()
		}
		out = append(out, FeatureSummary{
			ID: f.ID, Name: f.Name, Kind: string(f.Kind), Op: f.Op,
			SketchID: f.SketchID, Suppressed: f.Suppressed, Error: f.Error, Volume: v,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return false })
	return out
}
