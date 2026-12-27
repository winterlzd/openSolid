package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Make a cylinder and an independent three-ring display band. The two
// partitions share a top rim. The other rim may use different chords.
func shankWithBand(steps int, offset float64) *cad.Mesh {
	m := cad.CylinderMesh(cad.V3(1, 0, 0), cad.V3(1, 0, 0), 5, 14, steps)
	base := len(m.Verts)
	for _, x := range []float64{1, 6} {
		for i := 0; i < steps; i++ {
			p := m.Verts[i]
			p.X = x
			if x == 1 && offset != 0 {
				p.Y, p.Z = p.Y*math.Cos(offset)-p.Z*math.Sin(offset), p.Y*math.Sin(offset)+p.Z*math.Cos(offset)
			}
			m.Verts = append(m.Verts, p)
		}
	}
	for _, pair := range [][2]int{{base, base + steps}, {base + steps, steps}} {
		a, b := pair[0], pair[1]
		for i := 0; i < steps; i++ {
			j := (i + 1) % steps
			m.Tris = append(m.Tris, cad.Tri{a + i, a + j, b + j}, cad.Tri{a + i, b + j, b + i})
			m.FaceIDs = append(m.FaceIDs, "band", "band")
		}
	}
	return m
}

func TestInferOverlaidCylinder(t *testing.T) {
	for _, offset := range []float64{0, .031} {
		m := shankWithBand(36, offset)
		b := groupedDisplay(t, m)
		before := bytes.Clone(b.Archive)
		d, ref := b.InferFeatures()
		if d == nil || len(d.Features) != 1 || d.Features[0].Kind != cad.FeatRevolve || len(ref.Faces) != 3 || !ref.SingleDisplayShell() || len(ref.Verts) != 74 {
			t.Fatal("expected one closed shaft after separating the extra display band")
		}
		if !bytes.Equal(b.Archive, before) {
			t.Fatal("modified the saved display")
		}
	}
}

func TestRejectInvalidCylinderOverlay(t *testing.T) {
	const n = 36
	for _, tc := range []struct {
		name string
		edit func(*cad.Mesh)
	}{
		{"raised section", func(m *cad.Mesh) { m.Verts[3*n+2].Z -= .015 }},
		{"extra length", func(m *cad.Mesh) {
			for i := 2*n + 2; i < 3*n+2; i++ {
				m.Verts[i].X -= .01
			}
		}},
		{"hole in real side", func(m *cad.Mesh) {
			m.Tris = append(m.Tris[:2], m.Tris[3:]...)
			m.FaceIDs = append(m.FaceIDs[:2], m.FaceIDs[3:]...)
		}},
		{"hole in cap", func(m *cad.Mesh) { m.Tris = m.Tris[1:]; m.FaceIDs = m.FaceIDs[1:] }},
		{"incomplete overlay", func(m *cad.Mesh) { m.Tris = m.Tris[:len(m.Tris)-1]; m.FaceIDs = m.FaceIDs[:len(m.FaceIDs)-1] }},
		{"reversed triangle", func(m *cad.Mesh) { t := &m.Tris[len(m.Tris)-2]; t[0], t[1] = t[1], t[0] }},
		{"folded overlay", func(m *cad.Mesh) { m.Verts[3*n+2], m.Verts[3*n+3] = m.Verts[3*n+3], m.Verts[3*n+2] }},
		{"third face", func(m *cad.Mesh) { m.FaceIDs[len(m.FaceIDs)-1] = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shankWithBand(n, .013)
			tc.edit(m)
			if d, _ := groupedDisplay(t, m).InferFeatures(); d != nil {
				t.Fatal("accepted an inconsistent display")
			}
		})
	}
}

func TestOverlaidCylinderExact(t *testing.T) {
	requireOCCT(t)
	b := groupedDisplay(t, shankWithBand(36, .031))
	d := validatedFeatures(t.Context(), b)
	if d == nil {
		t.Fatal("missing verified turn")
	}
	plan, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	r, err := Evaluate(plan, "", nil)
	if err != nil || r.Model.Faces != 3 || math.Abs(r.Model.Volume-350*math.Pi) > 1e-5 {
		t.Fatal(r.Model, err)
	}
}
