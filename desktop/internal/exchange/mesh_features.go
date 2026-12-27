package exchange

import (
	"context"
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// InferAssemblyFeatures works exclusively on a private copy. Never detach a
// live reference or reassign machining/mate references to inferred topology.
func InferAssemblyFeatures(ctx context.Context, cp *cad.AssemblyCheckpoint, only bool) (*cad.AssemblyDoc, int, error) {
	if !Available() {
		return nil, 0, fmt.Errorf("推断特征需要本地 OCCT 验证")
	}
	doc, err := cp.Restore()
	if err != nil {
		return nil, 0, err
	}
	count, err := inferEmbeddedFeatures(ctx, doc, only)
	if err != nil {
		return nil, 0, err
	}
	if count == 0 {
		return nil, 0, fmt.Errorf("没有找到可重建并通过 OCCT 验证的零件")
	}
	return doc, count, nil
}

// Only mutate an unpublished import or a private checkpoint restore. The
// original occurrence metadata is shared with the report during import.
func inferEmbeddedFeatures(ctx context.Context, doc *cad.AssemblyDoc, only bool) (int, error) {
	type key struct{ digest, title string }
	type definition struct {
		model           *cad.Document
		cylinderOverlay bool
		bearingBalls    int
		turnedBodies    int
	}
	candidates := map[key]definition{}
	count := 0
	var walk func(*cad.AssemblyDoc) error
	walk = func(a *cad.AssemblyDoc) error {
		if len(a.Mates)+len(a.Features)+len(a.Patterns)+len(a.ExplodedViews) > 0 || a.Study != nil {
			return fmt.Errorf("请在添加配合、阵列、装配加工、爆炸视图或运动研究前推断特征")
		}
		kept := a.Components[:0]
		for _, c := range a.Components {
			if err := ctx.Err(); err != nil {
				return err
			}
			if c.SourceDocID != "" || c.SourcePath != "" || c.Flexible {
				return fmt.Errorf("仅支持独立的内嵌刚性装配，请使用导入副本")
			}
			if c.Suppressed {
				if !only {
					kept = append(kept, c)
				}
				continue
			}
			if c.EmbeddedAssembly != nil {
				if err := walk(c.EmbeddedAssembly); err != nil {
					return err
				}
				if !only || len(c.EmbeddedAssembly.Components) > 0 {
					kept = append(kept, c)
				}
				continue
			}
			d := c.EmbeddedPart
			// A normal open may already have reconstructed this part. Retain
			// its current parameters, including any edits, in a filtered copy.
			if d != nil && c.SolidWorks != nil && c.SolidWorks.Inferred &&
				(d.Imported == nil && len(d.Features) > 0 ||
					c.SolidWorks.BearingBalls > 0 && d.Imported != nil && !d.Imported.MeshOnly()) {
				count++
				kept = append(kept, c)
				continue
			}
			if d != nil && c.SolidWorks != nil && d.Imported.MeshOnly() && len(d.Features) == 0 && len(d.Sketches) == 0 && d.Design == nil && d.RollbackAfter == "" && c.ConfigurationID == "" {
				k := key{d.Imported.SHA256, d.Title}
				entry, seen := candidates[k]
				if !seen {
					if len(candidates) >= 256 {
						return fmt.Errorf("推断特征最多支持 256 个独立零件定义")
					}
					fit := d.Imported.InferDisplayFeatures()
					entry = definition{model: validateDisplayFit(ctx, fit), cylinderOverlay: fit.CylinderOverlay, turnedBodies: len(fit.Turns)}
					if fit.Bearing != nil {
						entry.bearingBalls = fit.Bearing.Balls
					}
					candidates[k] = entry
				}
				if candidate := entry.model; candidate != nil {
					// Each occurrence stays editable independently after opening a part.
					part := *d
					part.Imported = candidate.Imported
					if part.Imported != nil {
						body := *part.Imported
						body.Name = part.Title
						part.Imported = &body
					}
					part.Sketches = nil
					part.Features = nil
					part.NextID = max(part.NextID, candidate.NextID)
					for _, s := range candidate.Sketches {
						part.Sketches = append(part.Sketches, s.Clone())
					}
					for _, f := range candidate.Features {
						feature := *f
						part.Features = append(part.Features, &feature)
					}
					c.EmbeddedPart = &part
					c.SolidWorks.MeshOnly = false
					c.SolidWorks.Inferred = true
					c.SolidWorks.CylinderOverlay = entry.cylinderOverlay
					c.SolidWorks.BearingBalls = entry.bearingBalls
					c.SolidWorks.TurnedBodies = entry.turnedBodies
					count++
					kept = append(kept, c)
					continue
				}
			}
			if !only {
				kept = append(kept, c)
			}
		}
		a.Components = kept
		return nil
	}
	if err := walk(doc); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return count, doc.ValidateStructure()
}

func validatedFeatures(ctx context.Context, b *cad.ImportedBody) *cad.Document {
	return validateDisplayFit(ctx, b.InferDisplayFeatures())
}

func validateDisplayFit(ctx context.Context, fit cad.DisplayFit) *cad.Document {
	d, m := fit.Document, fit.Reference
	if fit.Bearing != nil {
		plan, err := fit.Bearing.ExactPlan()
		if err != nil {
			return nil
		}
		body, err := rebuildPartContext(ctx, plan)
		if err != nil {
			return nil
		}
		d = cad.NewDocument()
		d.Imported = body
	}
	if d == nil || m == nil || fit.Bearing == nil && len(d.Features) == 0 {
		return nil
	}
	count := 1
	if len(fit.Turns) > 0 {
		if len(fit.Turns) != 2 || fit.Bearing != nil || fit.CylinderOverlay {
			return nil
		}
		count = 2
	}
	build, _, tol := displayMassCheck(ctx, d, m, count)
	if build == nil {
		return nil
	}
	if count == 2 {
		if !checkTurnPair(ctx, fit.Turns, build.Bodies) {
			return nil
		}
		return d
	}
	if fit.Bearing != nil {
		// Even a small, misplaced ball must not disappear inside the
		// mass tolerance. Compare the actual OCCT mesh in both directions.
		mesh := build.Bodies[0]
		if !mesh.SingleDisplayShell() || !m.MatchesDisplaySurface(mesh, tol*.6) {
			return nil
		}
		return d
	}
	// Axial intervals alone are insufficient to certify a set of bosses or
	// pockets. Check both surfaces, including the interiors of the caps.
	// A tangent hexagonal socket can lose a flat in a faceted Boolean
	// even if the exact volume passes. Check the independently rebuilt
	// display in both directions before discarding the reference mesh.
	checkTurn := fit.CylinderOverlay || d.Features[0].Kind == cad.FeatRevolve && len(d.Features) > 1
	if checkTurn && !build.Bodies[0].SingleDisplayShell() {
		return nil
	}
	if (checkTurn || d.Features[0].Kind == cad.FeatExtrude || d.Features[0].Kind == cad.FeatSweep) && !m.MatchesDisplaySurface(build.Bodies[0], tol) {
		return nil
	}
	return d
}

// Check the complete part, then also each constituent when more than
// one body was inferred. Preserve the exact plans for intersection tests.
func displayMassCheck(ctx context.Context, d *cad.Document, m *cad.Mesh, count int) (*cad.BuildResult, *cad.ExactPlan, float64) {
	build, err := d.RebuildContext(ctx, nil, nil)
	if err != nil || d.CheckModel(build) != nil || len(build.Bodies) != count {
		return nil, nil, 0
	}
	plan, err := d.ExactHistory(build)
	if err != nil {
		return nil, nil, 0
	}
	report, err := evaluatePartContext(ctx, plan, "", nil, 0)
	model := report.Model
	// These thresholds bound disagreement with a faceted source. They are not
	// dimensional tolerances on the unknown original design.
	if err != nil || report.MassProperties == nil || model.Solids != uint32(count) || model.Shells != uint32(count) || int(model.Faces) != len(m.Faces) || model.Volume <= 0 || model.Area <= 0 {
		return nil, nil, 0
	}
	// Mass and area alone cannot distinguish a reversed partial revolution.
	lo, hi := m.Bounds()
	tol := .005 * hi.Sub(lo).Len()
	if report.MassProperties.CenterOfMass.Sub(m.CenterOfMass()).Len() > tol || math.Abs(m.Area()/model.Area-1) > 0.01 {
		return nil, nil, 0
	}
	ratio := m.SignedVolume() / model.Volume
	if math.Abs(ratio-1) > .01 && (d.Imported != nil || !regularSectorVolume(d, m, ratio)) {
		return nil, nil, 0
	}
	return build, plan, tol
}

// An incorrectly fitted insert in a much larger body could pass the
// aggregate mass check. Reject overlaps, including a small body entirely
// within another. Evaluate both differences on the exact solids.
func checkTurnPair(ctx context.Context, turns []cad.DisplayFit, bodies []*cad.Mesh) bool {
	var plans [2]*cad.ExactPlan
	for i, t := range turns {
		if t.Document == nil || t.Reference == nil || len(t.Turns) != 0 || !bodies[i].SingleDisplayShell() {
			return false
		}
		_, plan, tol := displayMassCheck(ctx, t.Document, t.Reference, 1)
		if plan == nil || !t.Reference.MatchesDisplaySurface(bodies[i], tol) {
			return false
		}
		plans[i] = plan
	}
	diff, err := comparePartsContext(ctx, plans[0], plans[1])
	if err != nil || !diff.VolumeConsistent {
		return false
	}
	tol := 1e-5 * math.Min(diff.Candidate.Volume, diff.Reference.Volume)
	return math.Abs(diff.Extra.Volume-diff.Candidate.Volume) <= tol && math.Abs(diff.Missing.Volume-diff.Reference.Volume) <= tol
}

// A polyhedral turn with n equally spaced radial planes has exactly
// sin(2π/n)/(2π/n) of the analytic volume for a straight-sided profile.
// Only apply that correction when the entire mesh lies on this angular
// grid. It must explain the measured deficit to within 0.001 percent.
func regularSectorVolume(d *cad.Document, m *cad.Mesh, ratio float64) bool {
	if len(d.Features) != 1 || d.Features[0].Kind != cad.FeatRevolve || d.Features[0].Angle != 360 {
		return false
	}
	sk := d.Sketches[0]
	for _, e := range sk.Entities {
		if e.Kind != cad.EntityLine {
			return false
		}
	}
	x, y := sk.Plane.XDir, sk.Plane.Normal()
	if d.Features[0].Axis == "x" {
		x = sk.Plane.YDir
	}
	// 18 is the minimum full ring. At 26 sectors the usual 1% check passes.
	for n := 18; n < 26; n++ {
		step := 2 * math.Pi / float64(n)
		if math.Abs(ratio-math.Sin(step)/step) > 1e-5 {
			continue
		}
		seen := map[int]bool{}
		var start float64
		for _, p := range m.Verts {
			v := p.Sub(sk.Plane.Origin)
			a, b := v.Dot(x), v.Dot(y)
			if math.Hypot(a, b) < 1e-5 {
				continue
			}
			theta := math.Atan2(b, a)
			if len(seen) == 0 {
				start = theta
			}
			i := math.Round((theta - start) / step)
			if math.Abs(theta-start-i*step) > 1e-5 {
				return false
			}
			seen[(int(i)+n)%n] = true
		}
		return len(seen) == n
	}
	return false
}
