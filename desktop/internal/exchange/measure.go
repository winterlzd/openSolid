package exchange

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The two input models may be identical or two different placed instances.
// Carry the located subshapes, never tessellated samples or guessed contacts.
type TrimmedMeasurement struct {
	Primary, Secondary float64
	A, B               cad.Vec3
}

func writeWitness(w io.Writer, r cad.TrimmedReference) error {
	if err := binary.Write(w, binary.LittleEndian, uint32(len(r.Witness))); err != nil {
		return err
	}
	for _, p := range r.Witness {
		if err := binary.Write(w, binary.LittleEndian, [3]float64{p.X, p.Y, p.Z}); err != nil {
			return err
		}
	}
	return nil
}

func MeasureTrimmed(refs []cad.TrimmedReference) (TrimmedMeasurement, error) {
	var result TrimmedMeasurement
	if len(refs) < 1 || len(refs) > 2 {
		return result, fmt.Errorf("精确测量需要一或两个选择")
	}
	var models []*cad.MeasurementModel
	indices := map[*cad.MeasurementModel]uint32{}
	size := 0
	for _, r := range refs {
		if r.Model == nil {
			if r.Kind != 0 {
				return result, fmt.Errorf("测量对象缺少精确模型")
			}
			continue
		}
		if indices[r.Model] == 0 {
			models = append(models, r.Model)
			indices[r.Model] = uint32(len(models))
			size += len(r.Model.BRep)
		}
	}
	if len(models) == 0 || size == 0 || size+512 > 224<<20 {
		return result, fmt.Errorf("缺少精确模型或测量模型过大")
	}
	err := run("measure", prepareHistory(func(w io.Writer) error {
		write := func(v any) error { return binary.Write(w, binary.LittleEndian, v) }
		magic := uint32(0x31534d4f)
		for _, r := range refs {
			if len(r.Witness) > 0 {
				magic = 0x32534d4f
			}
		}
		if err := write([3]uint32{magic, uint32(len(models)), uint32(len(refs))}); err != nil {
			return err
		}
		for _, m := range models {
			if err := write(m.Faces); err != nil {
				return err
			}
			if err := writeRequest(w, &cad.ExactPlan{BRep: m.BRep}); err != nil {
				return err
			}
		}
		for _, r := range refs {
			if err := write([4]uint32{r.Kind, indices[r.Model], r.Face[0], r.Face[1]}); err != nil {
				return err
			}
			if err := write(r.Mate); err != nil {
				return err
			}
			if err := write(r.Area); err != nil {
				return err
			}
			m := r.Frame.M
			if magic == 0x32534d4f {
				if err := writeWitness(w, r); err != nil {
					return err
				}
			}
			if err := write([12]float64{m[0], m[4], m[8], m[12], m[1], m[5], m[9], m[13], m[2], m[6], m[10], m[14]}); err != nil {
				return err
			}
		}
		return nil
	}), func(_ string, data []byte) error {
		invalid := fmt.Errorf("OCCT 精确测量结果无效")
		kind := refs[0].Kind
		if len(refs) == 2 {
			kind = 4
		}
		if len(data) != 72 || binary.LittleEndian.Uint32(data[4:]) != kind {
			return invalid
		}
		var values [8]float64
		if err := binary.Read(bytes.NewReader(data[8:]), binary.LittleEndian, &values); err != nil {
			return err
		}
		for _, x := range values {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return invalid
			}
		}
		result = TrimmedMeasurement{values[0], values[1], cad.V3(values[2], values[3], values[4]), cad.V3(values[5], values[6], values[7])}
		if result.Primary < 0 || result.Secondary < 0 || kind != 4 && result.Primary == 0 || kind == 4 && math.Abs(result.A.Dist(result.B)-result.Primary) > math.Max(1e-6, 1e-8*result.Primary) {
			return invalid
		}
		return nil
	})
	return result, err
}
