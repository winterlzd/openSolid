package exchange

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Layouts are immutable local resources. Only literal document defaults and
// fragments of serialized classes are shared. Dynamic lists, references,
// geometry, and view data belong to the individual export.
type swLayout map[string][]byte

func loadSWLayout(data string) func() (swLayout, error) {
	return sync.OnceValues(func() (swLayout, error) {
		archive, err := zip.NewReader(strings.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		layout := make(swLayout)
		for _, file := range archive.File {
			r, err := file.Open()
			if err != nil {
				return nil, err
			}
			b, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				return nil, err
			}
			layout[file.Name] = b
		}
		return layout, nil
	})
}

func (a *swArchive) addDefaults(ctx context.Context, layout swLayout) error {
	for _, name := range slices.Sorted(maps.Keys(layout)) {
		if !strings.HasPrefix(name, "@/") {
			if err := a.addContext(ctx, name, layout[name]); err != nil {
				return err
			}
		}
	}
	return nil
}

type swBuffer struct{ bytes.Buffer }

func (s *swBuffer) u16(n int) { s.Write(binary.LittleEndian.AppendUint16(nil, uint16(n))) }
func (s *swBuffer) u32(n int) { s.Write(binary.LittleEndian.AppendUint32(nil, uint32(n))) }
func (s *swBuffer) number(x float64) {
	s.Write(binary.LittleEndian.AppendUint64(nil, math.Float64bits(x)))
}
func (s *swBuffer) text(t string) { s.Write(swString(t)) }

func swPut32(b []byte, at, n int) { binary.LittleEndian.PutUint32(b[at:], uint32(n)) }

// In these layouts an MFC class uses the same 15-bit object table as an
// instance, with the high bit set. Lists change subsequent reference IDs.
// Each offset below is relative to the corresponding fixed fragment.
func swShiftRefs(b []byte, delta int, offsets ...int) {
	for _, at := range offsets {
		n := binary.LittleEndian.Uint16(b[at:])
		binary.LittleEndian.PutUint16(b[at:], uint16(int(n)+delta))
	}
}

// swBounds uses metres, in the definition's own coordinate system.
type swBounds struct{ Min, Max [3]float64 }

func (b swBounds) valid() bool {
	for i := range b.Min {
		if !isFiniteFloat64(b.Min[i]) || !isFiniteFloat64(b.Max[i]) || b.Min[i] > b.Max[i] {
			return false
		}
	}
	return b.Min != b.Max
}

func (b swBounds) put(dst []byte) {
	var center [3]float64
	var r2 float64
	for i := range center {
		center[i] = (b.Min[i] + b.Max[i]) / 2
		r2 += math.Pow(b.Max[i]-center[i], 2)
	}
	var data swBuffer
	for _, v := range [][3]float64{center, b.Max, b.Min} {
		for _, x := range v {
			data.number(x)
		}
	}
	data.number(math.Sqrt(r2))
	copy(dst[:80], data.Bytes())
}

// camera returns an isometric view in model metres. The nine direction
// cosines are followed by a zero rotation origin and a uniform scale. Fit
// the projected bounds into the central portion of a normal document view
// (the viewport's scale-one height is about 216 mm).
func (b swBounds) camera() []byte {
	x, y, z := 1/math.Sqrt2, 1/math.Sqrt(6), 1/math.Sqrt(3)
	rot := [9]float64{x, -y, z, 0, 2 * y, z, -x, -y, z}
	var center, span [3]float64
	for i := range 3 {
		for j := range 3 {
			k := rot[3*i+j]
			center[j] += k * (b.Min[i] + b.Max[i]) / 2
			span[j] += math.Abs(k) * (b.Max[i] - b.Min[i])
		}
	}
	scale := .158 / max(span[0]/1.2, span[1])
	var v swBuffer
	v.Write(swDoubles(rot[:]...))
	v.Write(swDoubles(0, 0, 0, 1))
	v.u16(0)
	v.Write(swDoubles(-scale*center[0], -scale*center[1], -scale*center[2], scale))
	return v.Bytes()
}

func (l swLayout) modelView(box swBounds) swLayout {
	const key = "Contents/Definition"
	view := bytes.Clone(l[key])
	copy(view[40:], box.camera())
	out := maps.Clone(l)
	out[key] = view
	return out
}

func (b *swBounds) include(box swBounds, pose cad.Pose) {
	for mask := range 8 {
		corner := box.Min
		for j := range corner {
			if mask&(1<<j) != 0 {
				corner[j] = box.Max[j]
			}
		}
		p := pose.TransformPoint(cad.V3(corner[0], corner[1], corner[2]).Scale(1000)).Scale(.001)
		for i, v := range [3]float64{p.X, p.Y, p.Z} {
			b.Min[i] = min(b.Min[i], v)
			b.Max[i] = max(b.Max[i], v)
		}
	}
}
