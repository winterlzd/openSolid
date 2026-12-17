package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Exercise the scoped worker independently of history selection and preview.
// List the second block FIRST, so a kernel enumeration index would produce
// the wrong centroid even when the volume and count happen to be identical.
func TestScopedBodyWorker(t *testing.T) {
	requireOCCT(t)
	d := cad.NewPresetPart("block")
	d.Features = append(d.Features, &cad.Feature{ID: "copy", Kind: cad.FeatMoveCopyBody, Copy: true, Count: 1, Delta: cad.V3(10, 0, 0)})
	p, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	operation := func(op, second, first int, extra ...float64) *cad.ExactPlan {
		values := []float64{float64(op), 2,
			float64(second), 1, 30, 0, 0, 1, 0, 0, 0,
			float64(first), 1, -20, 0, 0, -1, 0, 0, 0}
		return &cad.ExactPlan{Steps: append(p.Steps, cad.ExactStep{Kind: 26, Owner: "scope", Values: append(values, extra...)})}
	}
	check := func(name string, plan *cad.ExactPlan, count uint32, volume, x float64) {
		t.Helper()
		r, err := InspectPart(plan, 0)
		if err != nil || r.Model.Solids != count || r.MassProperties == nil || math.Abs(r.Model.Volume-volume) > 1e-5 || math.Abs(r.MassProperties.CenterOfMass.X-x) > 1e-6 {
			t.Fatalf("%s: %v %+v %+v", name, err, r.Model, r.MassProperties)
		}
	}
	check("keep", operation(0, 1, 0), 1, 48000, 10)
	check("subtract original", operation(3, 1, 2), 1, 12000, 25)
	check("subtract copy", operation(3, 2, 1), 1, 12000, -15)
	check("join", operation(4, 1, 2), 1, 60000, 5)
	check("intersect", operation(5, 1, 2), 1, 36000, 5)
	check("move", operation(1, 0, 1, 1, 1, 0, 0, -60, 0, 1, 0, 0, 0, 0, 1, 0), 2, 96000, -25)
	check("copy", operation(2, 1, 0, 1, 1, 0, 0, 70, 0, 1, 0, 0, 0, 0, 1, 0), 3, 144000, 30)
	split := func(role int) *cad.ExactPlan {
		return &cad.ExactPlan{Steps: []cad.ExactStep{p.Steps[0], {Kind: 26, Owner: "split", Values: []float64{6, 1, float64(role), 0, 5, 5000, 0, 1, 0, 0}}}}
	}
	check("positive", split(3), 1, 18000, 12.5)
	check("negative", split(4), 1, 30000, -7.5)
	check("both", split(5), 2, 48000, 0)
	shell := &cad.ExactPlan{Steps: []cad.ExactStep{p.Steps[0], {Kind: 26, Owner: "shell", Values: []float64{7, 1, 9, 0, 7, -2, 0, 0, 30, 0, 0, 1}}}}
	check("shell", shell, 1, 48000-36*36*28, 0)
	for _, format := range []string{"step", "iges"} {
		var buf bytes.Buffer
		r, err := Evaluate(operation(3, 1, 2), format, &buf)
		if err != nil || r.Readback == nil || r.Readback.Solids != 1 || math.Abs(r.Readback.Volume-12000) > 1e-5 || buf.Len() == 0 {
			t.Fatal(format, err, r)
		}
	}

	ambiguous := operation(0, 1, 0)
	copy(ambiguous.Steps[2].Values[4:], []float64{0, 0, 30, 0, 0, 1, 0})
	for name, plan := range map[string]*cad.ExactPlan{
		"coplanar": ambiguous, "missing role": operation(3, 2, 2), "duplicate main": operation(3, 1, 1),
		"empty": operation(0, 0, 0), "trailing": operation(0, 1, 0, 5), "truncated": operation(2, 0, 1, 2),
		"recursive": operation(7, 26, 0, 1, 0), "unexpected split": split(6),
		"nonrigid": operation(1, 0, 1, 1, 2, 0, 0, -60, 0, 1, 0, 0, 0, 0, 1, 0),
	} {
		if _, err := InspectPart(plan, 0); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
