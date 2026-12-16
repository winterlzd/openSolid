package cad

import (
	"errors"
	"fmt"
	"math"
)

// KernelStatus is safe to expose to the UI and MCP. Topology and B-Rep bytes
// never cross that boundary. Source "inspected" denotes an older helper that
// measured the exact model but did not return an editable checkpoint.
type KernelStatus struct {
	Source        string        `json:"source"`
	Required      bool          `json:"required,omitempty"`
	Metrics       *ExactMetrics `json:"metrics,omitempty"`
	NativeDisplay bool          `json:"nativeDisplay,omitempty"`
	Steps         int           `json:"steps,omitempty"`
	ReusedSteps   int           `json:"reusedSteps,omitempty"`
	FeatureID     string        `json:"featureId,omitempty"`
	Reason        string        `json:"reason,omitempty"`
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

func (b *BuildResult) ReportedVolume() float64 {
	if b == nil {
		return 0
	}
	if b.Kernel.Metrics != nil {
		return b.Kernel.Metrics.Volume
	}
	return b.Volume
}

// Keep projected measurements and CAD export on the same shape, even when
// the render topology is too ambiguous to substitute a native tessellation.
func (b *BuildResult) ExportPlan(p *ExactPlan) *ExactPlan {
	if b != nil && b.checkpoint != nil && p != nil && b.checkpoint.count == len(p.Steps) && b.checkpoint.digest == hashExactPlan(p) {
		return &ExactPlan{BRep: b.checkpoint.raw}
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
	if !d.RequireExact {
		for _, f := range d.Features {
			if d.ExactNormalWall(f) && !f.Suppressed && !b.RolledBack[f.ID] {
				return &KernelError{f.ID, "有活动的 NURBS 法向加厚时不能退出严格 B-Rep"}
			}
			if f.KnitSolid() && !f.Suppressed && !b.RolledBack[f.ID] {
				return &KernelError{f.ID, "有活动的缝合实体时不能退出严格 B-Rep"}
			}
		}
	}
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
		return nil
	}
	if len(b.Bodies) == 0 && len(b.Surfaces) == 0 && b.Error == "" {
		for _, f := range d.Features {
			if !f.Suppressed && !b.RolledBack[f.ID] && f.Error != "" {
				return fail(&KernelError{f.ID, f.Error})
			}
		}
		return nil
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		return fail(err)
	}
	b.Kernel.Steps = len(plan.Steps)
	digest := hashExactPlan(plan)
	request := plan
	var match *nativeCheckpoint
	if previous != nil {
		prev := previous.checkpoint
		if prev != nil && prev.count <= len(plan.Steps) {
			prefix := &ExactPlan{BRep: plan.BRep, Steps: plan.Steps[:prev.count]}
			if hashExactPlan(prefix) == prev.digest {
				if prev.count == len(plan.Steps) {
					match = prev
					b.Kernel.ReusedSteps = prev.count
				} else if prev.metrics.SurfaceFaces == 0 && prev.count > 0 {
					// Free sheets have a separate ownership convention in the worker.
					request = &ExactPlan{BRep: prev.raw, Steps: plan.Steps[prev.count:]}
					b.Kernel.ReusedSteps = prev.count
				}
			}
		}
	}
	if match == nil {
		body, legacy, err := evaluate(request)
		if err != nil && request != plan {
			// A failed incremental job gets one clean replay, never stale output.
			b.Kernel.ReusedSteps = 0
			body, legacy, err = evaluate(plan)
		}
		if err != nil {
			return fail(err)
		}
		if body == nil {
			if legacy == nil || d.RequireExact {
				return fail(fmt.Errorf("未收到有效的 OCCT 实体，请更新精确几何组件"))
			}
			b.Kernel.Source, b.Kernel.Metrics = "inspected", legacy
			return nil
		}
		metrics, raw, err := body.ExchangeData()
		if err != nil {
			return fail(err)
		}
		if (metrics.Solids > 0) != (len(b.Bodies) > 0) || (metrics.SurfaceFaces > 0) != hasOpenSurface(b, plan) {
			return fail(fmt.Errorf("OCCT 结果的实体或曲面类型与特征历史不符"))
		}
		match = &nativeCheckpoint{digest, len(plan.Steps), body, raw, metrics}
	}
	b.checkpoint = match
	metrics := match.metrics
	b.Kernel.Source, b.Kernel.Metrics = "occt", &metrics
	b.Kernel.NativeDisplay = b.applyNativeDisplay(match)
	return nil
}

// A face index from an OCCT triangulation is never a persistent identifier.
// Accept a bijection only across equal oriented planes / coaxial cylinders
// and the same logical edge graph. Otherwise retain the tagged Go preview.
func (b *BuildResult) applyNativeDisplay(cp *nativeCheckpoint) bool {
	if cp.metrics.Solids != 1 || cp.metrics.SurfaceFaces != 0 || len(b.BodyTess) != 1 || len(b.Bodies) != 1 || cp.metrics.Faces > 2048 {
		return false
	}
	old := b.BodyTess[0]
	if old == nil || len(old.FaceGroups) != int(cp.metrics.Faces) {
		return false
	}
	_, native, _, _, err := cp.body.decode(true)
	if err != nil || native == nil {
		return false
	}
	byID := map[TopoID]TopoID{}
	faces := make(map[TopoID]FaceSurface)
	for id, n := range native.Faces {
		var found TopoID
		for _, f := range old.FaceGroups {
			if f.Disconnected || f.SurfaceKind != n.Kind || f.Normal.Unit().Cross(n.Normal).Len() > 1e-7 {
				continue
			}
			offset := n.Origin.Sub(f.Origin)
			switch n.Kind {
			case SurfacePlane:
				if !f.Planar || f.Normal.Dot(n.Normal) <= 0 || math.Abs(offset.Dot(n.Normal)) > 1e-6 {
					continue
				}
			case SurfaceCylinder:
				if math.Abs(n.Radius-f.Radius) > 1e-6 || offset.Cross(n.Normal).Len() > 1e-6 {
					continue
				}
			default:
				return false
			}
			if found != "" {
				return false
			}
			found = f.ID
		}
		sf, ok := b.Bodies[0].Faces[found]
		if !ok || found == "" || faces[found].ID != "" {
			return false
		}
		// A cylindrical support admits either axis sign in OCCT. Mates and
		// datum axes depend on the directed feature axis, so do not let a
		// different tessellator switch aligned and anti-aligned references.
		if n.Kind == SurfaceCylinder && n.Normal.Dot(sf.Normal) < 0 {
			n.Normal = n.Normal.Scale(-1)
		}
		n.ID, n.FeatureID = found, sf.FeatureID
		n.profileCap, n.profileSource, n.splineWall = sf.profileCap, sf.profileSource, sf.splineWall
		byID[id], faces[found] = found, n
	}
	for i, id := range native.FaceIDs {
		native.FaceIDs[i] = byID[id]
	}
	native.Faces = faces
	view := native.BuildTessellation(old.BodyID)
	if len(view.EdgeGroups) != len(old.EdgeGroups) || len(view.FaceGroups) != len(old.FaceGroups) {
		return false
	}
	for _, f := range view.FaceGroups {
		if f.Disconnected {
			return false
		}
	}
	edges := map[TopoID]string{}
	for _, e := range old.EdgeGroups {
		if e.Ambiguous {
			return false
		}
		edges[e.ID] = e.CurveKind
	}
	for _, e := range view.EdgeGroups {
		if e.Ambiguous || edges[e.ID] != e.CurveKind {
			return false
		}
		delete(edges, e.ID)
	}
	if len(edges) > 0 {
		return false
	}
	view.Volume, view.Area = cp.metrics.Volume, cp.metrics.Area
	b.BodyTess[0] = view
	return true
}
