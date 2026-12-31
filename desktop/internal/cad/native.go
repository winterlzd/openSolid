package cad

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// KernelStatus is safe to expose to the UI and MCP. Topology and B-Rep bytes
// never cross that boundary. Source "inspected" denotes an older helper that
// measured the exact model but did not return an editable checkpoint.
type KernelStatus struct {
	Source         string        `json:"source"`
	Required       bool          `json:"required,omitempty"`
	Metrics        *ExactMetrics `json:"metrics,omitempty"`
	NativeDisplay  bool          `json:"nativeDisplay,omitempty"`
	Steps          int           `json:"steps,omitempty"`
	ReusedSteps    int           `json:"reusedSteps,omitempty"`
	FirstEvaluated string        `json:"firstEvaluated,omitempty"`
	Retried        bool          `json:"retried,omitempty"`
	CachedHistory  int           `json:"cachedHistory,omitempty"`
	FeatureID      string        `json:"featureId,omitempty"`
	Reason         string        `json:"reason,omitempty"`
}

type KernelError struct {
	FeatureID string
	Reason    string
}

func (e *KernelError) Error() string {
	if e.FeatureID == "" {
		return e.Reason
	}
	return fmt.Sprintf("特征 %s 精确重建失败，%s", e.FeatureID, e.Reason)
}

// A checkpoint belongs solely to an in-memory build. No file can supply
// a pre-validated hash for an arbitrary feature tree or replace exact inputs.
type nativeCheckpoint struct {
	digest  [32]byte
	count   int
	body    *ImportedBody
	raw     []byte
	metrics ExactMetrics
}

// The current checkpoint is always available for exact measurement and
// export. Keep a bounded set of previous successful commits as well. They
// share immutable archives, never BuildResults or links to previous lists.
const (
	maxOlderCheckpoints     = 16
	maxOlderCheckpointBytes = 32 << 20
)

func (b *BuildResult) rememberNative(previous *BuildResult, rejected *nativeCheckpoint) {
	if previous == nil || previous.Retained {
		return
	}
	left := maxOlderCheckpointBytes
	keep := func(cp *nativeCheckpoint) {
		if cp == nil || cp == rejected || cp == b.checkpoint || cp.count == 0 ||
			len(b.olderCheckpoints) >= maxOlderCheckpoints || len(cp.body.Archive) > left {
			return
		}
		// The raw B-Rep is a slice of Archive, not a second allocation.
		left -= len(cp.body.Archive)
		b.olderCheckpoints = append(b.olderCheckpoints, cp)
	}
	keep(previous.checkpoint)
	for _, cp := range previous.olderCheckpoints {
		keep(cp)
	}
	b.Kernel.CachedHistory = len(b.olderCheckpoints)
}

// Only a full digest match can restore a finished sheet model. Free sheets
// have different ownership in the worker and are unsafe as a suffix input.
func (b *BuildResult) matchNative(plan *ExactPlan) ([32]byte, *nativeCheckpoint) {
	if b == nil || b.Retained || b.checkpoint == nil && len(b.olderCheckpoints) == 0 {
		return hashExactPlan(plan), nil
	}
	candidates := append([]*nativeCheckpoint{b.checkpoint}, b.olderCheckpoints...)
	wanted := make(map[int][32]byte, len(candidates))
	for _, cp := range candidates {
		if cp != nil && cp.count < len(plan.Steps) && cp.count > 0 && cp.metrics.SurfaceFaces == 0 {
			wanted[cp.count] = [32]byte{}
		}
	}
	digest := hashExactPrefixes(plan, wanted)
	var best *nativeCheckpoint
	for _, cp := range candidates {
		if cp == nil {
			continue
		}
		if cp.count == len(plan.Steps) && cp.digest == digest {
			return digest, cp
		}
		if hash, ok := wanted[cp.count]; ok && cp.metrics.SurfaceFaces == 0 && cp.digest == hash &&
			(best == nil || cp.count > best.count) {
			best = cp
		}
	}
	return digest, best
}

func (b *BuildResult) ReportedVolume() float64 {
	if b == nil {
		return 0
	}
	if b.Kernel.Metrics != nil {
		return b.Kernel.Metrics.Volume
	}
	if metrics := b.pristineImport(); metrics != nil {
		return metrics.Volume
	}
	return b.Volume
}

// A pristine imported body already contains B-Rep integrals. Do not reuse
// these for edited stock, an unsuccessful rebuild or retained display data.
func (b *BuildResult) pristineImport() *ExactMetrics {
	if b != nil && b.Error == "" && !b.Retained && len(b.Ops) == 0 {
		return b.ImportedMetrics
	}
	return nil
}

// Keep projected measurements and CAD export on the same shape, even when
// the render topology is too ambiguous to substitute a native tessellation.
func (b *BuildResult) ExportPlan(p *ExactPlan) *ExactPlan {
	if b != nil && b.checkpoint != nil && p != nil && b.checkpoint.count == len(p.Steps) && b.checkpoint.digest == hashExactPlan(p) {
		result := &ExactPlan{BRep: b.checkpoint.raw, materials: p.materials, HiddenSolids: p.HiddenSolids, visibility: p.visibility}
		if len(p.Steps) == 0 {
			result.retained = p.retained
		}
		return result
	}
	return p
}

type NativeEvaluator func(*ExactPlan) (*ImportedBody, *ExactMetrics, error)

// ActivateNative runs only on an isolated, fully rebuilt part. A caller may
// commit a mesh-only result in automatic mode; strict documents reject it.
// The previous checkpoint is immutable, including on cancellation and errors.
func (b *BuildResult) ActivateNative(d *Document, previous *BuildResult, evaluate NativeEvaluator) error {
	b.Kernel = KernelStatus{Source: "empty", Required: d.RequireExact}
	b.checkpoint = nil
	b.nativeBodies, b.nativeMetrics = nil, nil
	b.olderCheckpoints = nil
	if !d.RequireExact {
		for _, f := range d.Features {
			if f.Kind == FeatReplaceFace && f.SourceFeature != "" && !f.Suppressed && !b.RolledBack[f.ID] {
				return &KernelError{f.ID, "有活动的曲面替换时不能退出严格 B-Rep"}
			}
			if d.ExactNormalWall(f) && !f.Suppressed && !b.RolledBack[f.ID] {
				return &KernelError{f.ID, "有活动的 NURBS 法向加厚时不能退出严格 B-Rep"}
			}
			if f.KnitSolid() && !f.Suppressed && !b.RolledBack[f.ID] {
				return &KernelError{f.ID, "有活动的缝合实体时不能退出严格 B-Rep"}
			}
		}
	}
	var rejected *nativeCheckpoint
	fail := func(err error) error {
		b.Kernel.Source = "mesh"
		b.Kernel.Reason = err.Error()
		var ke *KernelError
		if errors.As(err, &ke) {
			b.Kernel.FeatureID = ke.FeatureID
		}
		if d.RequireExact {
			return err
		}
		// A transient unsupported edit must not evict unrelated, verified
		// prefixes. Keep them as candidates only, never as the current result.
		b.rememberNative(previous, rejected)
		return nil
	}
	if len(b.Bodies) == 0 && len(b.Surfaces) == 0 && b.Error == "" {
		for _, f := range d.Features {
			if !f.Suppressed && !b.RolledBack[f.ID] && f.Error != "" {
				return fail(&KernelError{f.ID, f.Error})
			}
		}
		b.rememberNative(previous, nil)
		return nil
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		return fail(err)
	}
	b.Kernel.Steps = len(plan.Steps)
	digest, resume := previous.matchNative(plan)
	request := plan
	var match *nativeCheckpoint
	if resume != nil {
		b.Kernel.ReusedSteps = resume.count
		if resume.count == len(plan.Steps) {
			match = resume
		} else {
			request = &ExactPlan{BRep: resume.raw, Steps: plan.Steps[resume.count:]}
		}
	}
	if match == nil {
		run := func(p *ExactPlan) (*nativeCheckpoint, *ExactMetrics, error) {
			if len(p.Steps) > 0 {
				b.Kernel.FirstEvaluated = p.Steps[0].Owner
			}
			body, legacy, err := evaluate(p)
			if err != nil {
				return nil, nil, err
			}
			if body == nil {
				if legacy == nil || d.RequireExact {
					return nil, nil, fmt.Errorf("未收到有效的 OCCT 实体，请更新精确几何组件")
				}
				return nil, legacy, nil
			}
			metrics, raw, err := body.ExchangeData()
			if err != nil {
				return nil, nil, err
			}
			if (metrics.Solids > 0) != (len(b.Bodies) > 0) || (metrics.SurfaceFaces > 0) != hasOpenSurface(b, plan) {
				return nil, nil, fmt.Errorf("OCCT 结果的实体或曲面类型与特征历史不符")
			}
			return &nativeCheckpoint{digest, len(plan.Steps), body, raw, metrics}, nil, nil
		}
		var legacy *ExactMetrics
		match, legacy, err = run(request)
		if err != nil && request != plan && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			// A failed incremental job gets one clean replay, never stale output.
			rejected = resume
			b.Kernel.Retried = true
			b.Kernel.ReusedSteps = 0
			match, legacy, err = run(plan)
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if err != nil {
			return fail(err)
		}
		if legacy != nil {
			b.Kernel.Source, b.Kernel.Metrics = "inspected", legacy
			return nil
		}
	}
	b.checkpoint = match
	b.rememberNative(previous, rejected)
	metrics := match.metrics
	b.Kernel.Source, b.Kernel.Metrics = "occt", &metrics
	// A fresh import uses the very same worker archive as the logical bodies.
	// Its occurrence order and face IDs are already known, even for coincident
	// supports. Replaying a saved document returns a different archive.
	if match.body == d.Imported && match.count == 0 && len(d.Features) == 0 &&
		b.pristineImport() != nil && len(b.importedMeasures) == len(b.Bodies) &&
		int(metrics.Solids) == len(b.Bodies) && len(b.BodyTess) == len(b.Bodies) {
		if sheet := b.Effects["import"]; sheet != nil && len(sheet.Faces) == 1 {
			for id := range sheet.Faces {
				b.Surface("import").kernelID = id
			}
		}
		if len(b.Bodies) > 0 && CheckGeometry(b.Bodies).Valid {
			b.nativeBodies, b.nativeMetrics = b.Bodies, b.importedMeasures
			for i, view := range b.BodyTess {
				view.Volume, view.Area = b.nativeMetrics[i].Volume, b.nativeMetrics[i].Area
			}
			b.Kernel.NativeDisplay = true
		}
		return nil
	}
	b.Kernel.NativeDisplay = b.applyNativeDisplay(match)
	return nil
}

// OutputBodies is for production meshes that need no semantic face IDs.
// Never weld two touching solids together. Keep the tagged input meshes
// intact for history replay, selectors and downstream edits.
func (b *BuildResult) OutputBodies() []*Mesh {
	if b == nil {
		return nil
	}
	if b.HasNativeSolid() {
		return b.nativeBodies
	}
	return b.Bodies
}

func (b *BuildResult) HasNativeSolid() bool {
	return b != nil && len(b.nativeBodies) != 0 && b.checkpoint != nil && !b.Retained
}

// BodyMeasures returns exact solid-only measures in logical (selection)
// order. A failed body assignment must never expose another body's mass.
func (b *BuildResult) BodyMeasures(index int) (volume, area float64, ok bool) {
	if b == nil || b.Retained || index < 0 || index >= len(b.Bodies) {
		return
	}
	if b.HasNativeSolid() && index < len(b.nativeMetrics) {
		m := b.nativeMetrics[index]
		return m.Volume, m.Area - m.SurfaceArea, true
	}
	if m := b.Kernel.Metrics; m != nil && len(b.Bodies) == 1 && m.Solids > 0 {
		return m.Volume, m.Area - m.SurfaceArea, true
	}
	return
}

// SolidCheck tests edge incidence on the actual output tessellation, even
// when its face graph could not be mapped to the interactive preview.
// A verified B-Rep supplies volume, never an inferred watertight flag.
func (b *BuildResult) SolidCheck() CheckGeometryResult {
	c := CheckGeometry(b.OutputBodies())
	if b.HasNativeSolid() {
		c.TotalVolume = b.checkpoint.metrics.Volume
		c.MinVolume = b.nativeMetrics[0].Volume
		for _, m := range b.nativeMetrics[1:] {
			c.MinVolume = min(c.MinVolume, m.Volume)
		}
		c.Source = "occt"
		if c.Valid {
			c.Summary = fmt.Sprintf("OCCT 检查通过，%d 个实体，%d 个三角面，0 开放边，体积 %.3f mm³", c.BodyCount, c.TriangleCount, c.TotalVolume)
		}
	}
	return c
}

// A face index from an OCCT triangulation is never a persistent identifier.
// Keep the export mesh even if the surface/edge bijection fails. Display
// it only if all analytical supports are unambiguous.
func (b *BuildResult) applyNativeDisplay(cp *nativeCheckpoint) bool {
	return b.bindNativeDisplay(cp, nil)
}

func (b *BuildResult) bindNativeDisplay(cp *nativeCheckpoint, occurrenceAreas *map[TopoID]float64) bool {
	// The aggregate sheet area is safe for one active open body only.
	active := -1
	if cp.metrics.SurfaceFaces > 0 {
		for i, s := range b.Surfaces {
			if s.ConsumedBy != "" {
				continue
			}
			if active != -1 {
				active = -1
				break
			}
			active = i
		}
		if active >= 0 {
			b.Surfaces[active].BRepArea = cp.metrics.SurfaceArea
			if cp.metrics.Faces == 1 {
				b.Surfaces[active].kernelID = "import:face0"
			}
		}
	}
	// One logical feature body may contain several disjoint OCCT
	// solids. Multiple groups require a verified support partition.
	aggregate := int(cp.metrics.Solids) > len(b.Bodies)
	if len(b.Bodies) == 0 || int(cp.metrics.Solids) < len(b.Bodies) || aggregate && cp.metrics.SurfaceFaces != 0 {
		return false
	}
	_, parts, sheet, _, areas, err := cp.body.decodeParts(true)
	if err != nil || len(parts) != int(cp.metrics.Solids) {
		return false
	}
	if aggregate && len(b.Bodies) == 1 {
		joined := &Mesh{}
		for _, part := range parts {
			joined.Append(part.mesh)
		}
		parts = []displayPart{{mesh: joined, metrics: cp.metrics}}
	}
	if active >= 0 && sheet != nil && len(sheet.Faces) == 1 {
		for id := range sheet.Faces {
			b.Surfaces[active].kernelID = id
		}
	}
	if len(parts) > 1 {
		if aggregate {
			parts = partitionNativeParts(b.Bodies, parts)
		} else {
			parts = matchNativeParts(b.Bodies, parts)
		}
		if len(parts) == 0 {
			return false
		}
	}
	bodies := make([]*Mesh, len(parts))
	metrics := make([]ExactMetrics, len(parts))
	for i, p := range parts {
		bodies[i], metrics[i] = p.mesh, p.metrics
	}
	if !CheckGeometry(bodies).Valid {
		return false
	}
	b.nativeBodies, b.nativeMetrics = bodies, metrics
	if occurrenceAreas != nil {
		*occurrenceAreas = areas
	}
	if len(b.BodyTess) != len(bodies) {
		return false
	}
	// Measurements also apply to bodies whose spline face names could
	// not be mapped. Only a confirmed body assignment reaches this point.
	for i, view := range b.BodyTess {
		if view != nil {
			view.Volume, view.Area = metrics[i].Volume, metrics[i].Area
		}
	}
	// Stage the entire replacement. No partially remapped selection graph
	// is published when even one body has ambiguous topology.
	views := make([]*Tessellation, len(bodies))
	logical := make([]*Mesh, len(bodies))
	var volume float64
	complete := true
	for i, p := range parts {
		unit := BuildResult{Bodies: []*Mesh{b.Bodies[i]}, BodyTess: []*Tessellation{b.BodyTess[i]}, Ops: b.Ops, Effects: b.Effects}
		if !unit.mapNativeFaces(p.mesh, p.metrics, areas) {
			// Continue gathering proven face measurements on the other bodies.
			complete = false
			continue
		}
		views[i], logical[i] = unit.BodyTess[0], unit.Bodies[0]
		volume += logical[i].Volume()
	}
	if !complete {
		return false
	}
	b.BodyTess, b.Bodies, b.Volume = views, logical, volume
	return true
}

// OCCT booleans can reorder solids. A display-body match must have one
// unambiguous set of surviving analytic supports. Never break a tie
// by nearest centre or position in the B-Rep traversal.
func matchNativeParts(bodies []*Mesh, parts []displayPart) []displayPart {
	if len(bodies) != len(parts) {
		return nil
	}
	order := matchSupportOrder(logicalSupports(bodies), parts)
	if order == nil {
		return nil
	}
	ordered := make([]displayPart, len(parts))
	for i, j := range order {
		if j < 0 {
			return nil
		}
		ordered[i] = parts[j]
	}
	return ordered
}

func logicalSupports(bodies []*Mesh) [][]FaceSurface {
	if len(bodies) == 0 || len(bodies) > 256 {
		return nil
	}
	all := make([][]FaceSurface, len(bodies))
	for i, body := range bodies {
		if body == nil {
			return nil
		}
		faces, err := collectBodySupports(body)
		if err != nil {
			return nil
		}
		all[i] = faces
	}
	return all
}

// Return -1 for a body whose support surfaces did not all survive
// translation. Ambiguous candidates and duplicate matches invalidate
// the whole correspondence. Native measurements need every index.
func matchSupportOrder(want [][]FaceSurface, parts []displayPart) []int {
	if len(want) == 0 || len(want) != len(parts) || len(parts) > 256 {
		return nil
	}
	supports := make([][]FaceSurface, len(parts))
	for i, part := range parts {
		if part.mesh == nil {
			return nil
		}
		faces, err := collectBodySupports(part.mesh)
		if err != nil {
			return nil
		}
		supports[i] = faces
	}
	order := make([]int, len(parts))
	used := make([]bool, len(parts))
	for i, wanted := range want {
		found := -1
		idx := indexSupports(wanted)
		for j, have := range supports {
			seen := make([]bool, len(wanted))
			remaining := len(wanted)
			for _, sf := range have {
				idx.matches(sf, func(k int) {
					if !seen[k] {
						seen[k] = true
						remaining--
					}
				})
				if remaining == 0 {
					break
				}
			}
			if remaining != 0 {
				continue
			}
			if found >= 0 {
				return nil
			}
			found = j
		}
		if found >= 0 {
			if used[found] {
				return nil
			}
			used[found] = true
		}
		order[i] = found
	}
	return order
}

func containsSupports(want, have []FaceSurface) bool {
	for _, s := range want {
		if !slices.ContainsFunc(have, func(other FaceSurface) bool { return sameSupport(s, other) }) {
			return false
		}
	}
	return true
}

func (b *BuildResult) mapNativeFaces(native *Mesh, metrics ExactMetrics, areas map[TopoID]float64) bool {
	if len(b.BodyTess) != 1 {
		return false
	}
	old := b.BodyTess[0]
	if old == nil {
		return false
	}
	repair := old.EdgeHealth.OpenEdges > 0
	supports := old.FaceGroups
	if len(supports) < int(metrics.Faces) && repair {
		// BSP subtraction can lose a complete bore while its analytic
		// cylinder remains on the cutter. Only recover names still present
		// on that exact feature's effect and on the current body.
		supports = append([]FaceGroup(nil), old.FaceGroups...)
		seen := map[TopoID]bool{}
		for _, f := range supports {
			seen[f.ID] = true
		}
		for id, sf := range b.Bodies[0].Faces {
			if seen[id] || sf.Kind != SurfaceCylinder || b.Ops[sf.FeatureID] != "cut" {
				continue
			}
			effect := b.Effects[sf.FeatureID]
			if effect == nil {
				continue
			}
			cutter, ok := effect.Faces[id]
			if !ok || cutter.Kind != SurfaceCylinder || cutter.ID != id || cutter.FeatureID != sf.FeatureID {
				continue
			}
			supports = append(supports, FaceGroup{ID: id, FeatureID: sf.FeatureID, SurfaceKind: SurfaceCylinder, Origin: cutter.Origin, Normal: cutter.Normal, Radius: cutter.Radius})
		}
	}
	names := nativeFaceNames(supports, b.Bodies[0], old, native, repair)
	old.useNativeAreas(names, areas)
	if !repair && len(native.Faces) == len(supports) {
		matchReplacement(supports, b.Bodies[0], native, names)
	}
	if !repair && len(native.Faces) > len(supports) {
		names = matchPairedPatches(supports, b.Bodies[0], old, native, names)
	}
	if len(names) != len(native.Faces) {
		return false
	}
	faces := make(map[TopoID]FaceSurface, len(names))
	for id, n := range native.Faces {
		found := names[id]
		sf, ok := b.Bodies[0].Faces[found]
		if !ok || found == "" {
			return false
		}
		if prior, exists := faces[found]; exists {
			if n.Kind == SurfacePlane || !sameSupport(n, prior) {
				return false
			}
			continue
		}
		// Preserve directed datum, mate and measurement axes even if OCCT
		// chose an equivalent but oppositely oriented parameter system.
		switch n.Kind {
		case SurfaceCylinder, SurfaceCone, SurfaceTorus:
			if n.Normal.Dot(sf.Normal) < 0 {
				n.Normal = n.Normal.Scale(-1)
				n.HalfAngle = -n.HalfAngle
			}
		case SurfaceSphere:
			n.Normal = sf.Normal
		}
		n.ID, n.FeatureID = found, sf.FeatureID
		n.ParentID, n.SplitBy, n.replaces = sf.ParentID, sf.SplitBy, sf.replaces
		n.profileCap, n.profileSource, n.splineWall = sf.profileCap, sf.profileSource, sf.splineWall
		faces[found] = n
	}
	for _, oldFace := range old.FaceGroups {
		if _, ok := faces[oldFace.ID]; !ok {
			return false
		}
	}
	// The exported mesh keeps its kernel occurrence IDs. Stage a separate
	// reference graph so a later failed check cannot publish half a rename.
	candidate := *native
	candidate.FaceIDs = make([]TopoID, len(native.FaceIDs))
	for i, id := range native.FaceIDs {
		candidate.FaceIDs[i] = names[id]
	}
	candidate.Faces = faces
	view := candidate.BuildTessellation(old.BodyID)
	view.useNativeAreas(names, areas)
	if !repair && len(view.EdgeGroups) != len(old.EdgeGroups) || len(view.FaceGroups) != len(faces) {
		return false
	}
	for _, f := range view.FaceGroups {
		if f.Disconnected {
			return false
		}
	}
	// An open preview can contain spurious boundary segments. All new
	// edges must still have unique support-derived names. Never infer
	// correspondence by the order or proximity of vertices.
	if repair {
		for _, e := range view.EdgeGroups {
			if e.Ambiguous {
				return false
			}
		}
	} else {
		edges := map[TopoID]string{}
		for _, e := range old.EdgeGroups {
			if e.Ambiguous {
				return false
			}
			edges[e.ID] = e.CurveKind
		}
		for i := range view.EdgeGroups {
			e := &view.EdgeGroups[i]
			if e.Ambiguous {
				return false
			}
			if kind := edges[e.ID]; kind != e.CurveKind {
				if kind != "ellipseArc" || !bindNativeCrescentRim(e, b.Bodies[0].Faces, faces) {
					return false
				}
			}
			delete(edges, e.ID)
		}
		if len(edges) > 0 {
			return false
		}
	}
	view.Volume, view.Area = metrics.Volume, metrics.Area
	old.useNativeAreas(names, areas)
	if repair {
		// The raw mesh can lack whole faces. Keep analytic picking and
		// ray queries on the same named surface as the repaired display.
		// Rebuild caches have private copies and are not modified here.
		b.Bodies = []*Mesh{&candidate}
		b.Volume = candidate.Volume()
	}
	b.BodyTess[0] = view
	return true
}
