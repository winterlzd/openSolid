package exchange

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestReadPartDifference(t *testing.T) {
	var buf bytes.Buffer
	put := func(v any) {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	buf.WriteString("OSM1")
	for range 2 {
		put([2]float64{1000, 600})
		put([7]uint32{1, 1, 6, 12, 8, 6, 0})
	}
	buf.WriteString("ODF1")
	put([2]uint32{})
	raw := bytes.Clone(buf.Bytes())
	if d, err := readDifference(raw); err != nil || !d.Match || !d.VolumeConsistent || d.VolumeResidual != 0 || d.VolumeTolerance != 1e-5 {
		t.Fatal(d, err)
	}
	for i := range raw {
		if _, err := readDifference(raw[:i]); err == nil {
			t.Errorf("accepted incomplete reply %d", i)
		}
	}
	buf.Truncate(len(raw) - 4)
	put(uint32(1))
	put([4]float64{1, 2, 3, 4})
	if d, err := readDifference(buf.Bytes()); err != nil || d.Match || d.VolumeConsistent || d.VolumeResidual != -1 || d.Extra.Volume != 1 || d.Extra.Center == nil || d.Extra.Center.Z != 4 {
		t.Fatal(d, err)
	}
	buf.Truncate(buf.Len() - 8)
	put(math.NaN())
	if _, err := readDifference(buf.Bytes()); err == nil {
		t.Fatal("accepted NaN")
	}
	for _, volume := range []float64{250, 1000, 1001} {
		buf.Reset()
		buf.Write(raw[:len(raw)-8])
		for range 2 {
			put(uint32(1))
			put([4]float64{volume, 1, 2, 3})
		}
		if d, err := readDifference(buf.Bytes()); err != nil || d.Match || d.VolumeResidual != 0 || d.VolumeConsistent != (volume <= 1000) {
			t.Fatal("equal opposing differences", d, err)
		}
	}
	binary.LittleEndian.PutUint64(raw[48:], math.Float64bits(500))
	if d, err := readDifference(raw); err != nil || d.Match || d.VolumeConsistent || math.Abs(d.VolumeResidual) != 500 {
		t.Fatal("inconsistent volumes", d, err)
	}
}

func TestCompareExactParts(t *testing.T) {
	requireOCCT(t)
	box := func(x, width float64) *cad.ExactPlan {
		d := cad.NewDocument()
		sk := addRectSketch(d, "box", cad.PlaneXY(), x, 0, x+width, 10)
		d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Name: "box", Kind: cad.FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 10})
		p, err := d.ExactHistory(d.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	reference := box(0, 10)
	for _, tc := range []struct{ x, width, missing, extra float64 }{{0, 10, 0, 0}, {1, 10, 100, 100}, {0, 7, 300, 0}, {0, 10.002, 0, .2}, {15, 10, 1000, 1000}} {
		d, err := CompareParts(box(tc.x, tc.width), reference)
		if err != nil {
			t.Fatal(err)
		}
		if d.Match != (tc.extra+tc.missing == 0) {
			t.Fatal(tc, d)
		}
		assertRelNear(t, "missing", d.Missing.Volume, tc.missing, 1e-7)
		assertRelNear(t, "extra", d.Extra.Volume, tc.extra, 1e-7)
		if tc.x == 1 && (d.Missing.Center == nil || d.Extra.Center == nil || math.Abs(d.Missing.Center.X-.5) > 1e-6 || math.Abs(d.Extra.Center.X-10.5) > 1e-6) {
			t.Fatal("wrong residual location", d)
		}
	}
}
