package exchange

import (
	"context"
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// PartBounds measures six extremal points on the closed B-Rep in one OCCT
// distance query. The existing worker supports distances between solids, so
// use the inside faces of six disjoint cubes as finite support planes. Mesh
// bounds only place those planes. Never report a mesh vertex as a witness.
func PartBounds(ctx context.Context, part *cad.ExactPlan, lo, hi [3]float64) ([3]float64, [3]float64, error) {
	var center [3]float64
	half := 1.0
	for i := range center {
		center[i] = (lo[i] + hi[i]) / 2
		half = math.Max(half, hi[i]-lo[i])
	}
	invalid := fmt.Errorf("无法验证实体的六个精确包络极值")
	if !isFiniteFloat64(half) || half >= 1e9 {
		return lo, hi, invalid
	}
	doc := cad.NewDocument()
	lines, _ := cad.BuildCornerRectangle(doc.NewID, cad.V2(-half, -half), cad.V2(half, half), false)
	doc.Sketches = []*cad.Sketch{{ID: "sk", Plane: cad.PlaneXY(), Entities: lines}}
	doc.Features = []*cad.Feature{{ID: "f", Kind: cad.FeatExtrude, SketchID: "sk", Op: "boss", Depth: 2 * half, Midplane: true}}
	box, err := doc.ExactHistory(doc.Rebuild())
	if err != nil {
		return lo, hi, err
	}
	plan := &cad.ExactAssemblyPlan{Parts: []*cad.ExactPlan{part, box}, Instances: []cad.ExactInstance{{ID: "part", Name: "part", Pose: cad.IdentityPose()}}}
	for i, name := range []string{"-X", "+X", "-Y", "+Y", "-Z", "+Z"} {
		pos := center
		pos[i/2] += float64(2*(i%2)-1) * 2.5 * half
		pose := cad.IdentityPose()
		pose.Pos = cad.V3(pos[0], pos[1], pos[2])
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: name, Name: name, Part: 1, Pose: pose})
	}
	result, err := checkAssembly(ctx, plan, 3*half, false, 21)
	if err != nil {
		return lo, hi, err
	}
	var extrema [6]float64
	var seen [6]bool
	for _, pair := range result.Pairs {
		if pair.CompA != "part" {
			continue
		}
		for i, instance := range plan.Instances[1:] {
			if instance.ID != pair.CompB {
				continue
			}
			axis, sign := i/2, float64(2*(i%2)-1)
			// Reject contact, a witness at the edge of a support, or a
			// separation vector which is not normal to its plane.
			if pair.Distance <= 0 || math.Abs(pair.PointB[axis]-center[axis]-sign*1.5*half) > 1e-6 {
				return lo, hi, invalid
			}
			for k, x := range pair.PointA {
				if math.Abs(x-center[k]) >= half || k != axis && math.Abs(x-pair.PointB[k]) > 1e-6 {
					return lo, hi, invalid
				}
			}
			extrema[i], seen[i] = pair.PointA[axis], true
		}
	}
	for i := range center {
		if !seen[2*i] || !seen[2*i+1] || extrema[2*i] >= extrema[2*i+1] {
			return lo, hi, invalid
		}
		lo[i], hi[i] = extrema[2*i], extrema[2*i+1]
	}
	return lo, hi, nil
}
