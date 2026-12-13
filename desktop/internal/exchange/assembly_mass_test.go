package exchange

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func encodeTestOMG1(magic string, count uint32, records []cad.SolidMoments) []byte {
	var buf bytes.Buffer
	buf.WriteString(magic)
	_ = binary.Write(&buf, binary.LittleEndian, count)
	for _, r := range records {
		vals := [momentsRecordFloats]float64{
			r.Volume,
			r.Center.X, r.Center.Y, r.Center.Z,
			r.Inertia.Ixx, r.Inertia.Iyy, r.Inertia.Izz,
			r.Inertia.Ixy, r.Inertia.Ixz, r.Inertia.Iyz,
		}
		for _, v := range vals {
			_ = binary.Write(&buf, binary.LittleEndian, math.Float64bits(v))
		}
	}
	return buf.Bytes()
}

func TestDecodeMoments(t *testing.T) {
	// Real unit-density moments for a 20x30x40 mm box centered at (10, 15, 20).
	box := cad.SolidMoments{
		Volume: 24000,
		Center: cad.Vec3{X: 10, Y: 15, Z: 20},
		Inertia: cad.InertiaTensor{
			Ixx: 24000 * (30*30 + 40*40) / 12,
			Iyy: 24000 * (20*20 + 40*40) / 12,
			Izz: 24000 * (20*20 + 30*30) / 12,
		},
	}
	// Asymmetric solid with negative coordinates and non-zero products of inertia.
	skew := cad.SolidMoments{
		Volume: 1250.5,
		Center: cad.Vec3{X: -5.25, Y: 12.5, Z: -3.75},
		Inertia: cad.InertiaTensor{
			Ixx: 84200.25,
			Iyy: 61500.5,
			Izz: 93100.75,
			Ixy: -1240.125,
			Ixz: 380.5,
			Iyz: -95.25,
		},
	}

	t.Run("ValidSingleWithExpectedVolume", func(t *testing.T) {
		raw := encodeTestOMG1("OMG1", 1, []cad.SolidMoments{box})
		got, err := decodeMoments(raw, 1, 24000)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 1 || got[0] != box {
			t.Fatalf("got %+v, want %+v", got, []cad.SolidMoments{box})
		}

		// Relative tolerance V*1e-6 = 0.024 for V = 24000.
		if _, err := decodeMoments(raw, 1, 24000+0.02); err != nil {
			t.Fatalf("expected volume within relative tolerance to pass: %v", err)
		}
	})

	t.Run("ValidSingleSmallVolumeAbsoluteTol", func(t *testing.T) {
		small := cad.SolidMoments{
			Volume:  0.5,
			Center:  cad.Vec3{X: 0.5, Y: 0.5, Z: 0.5},
			Inertia: cad.InertiaTensor{Ixx: 0.08, Iyy: 0.08, Izz: 0.08},
		}
		raw := encodeTestOMG1("OMG1", 1, []cad.SolidMoments{small})
		// Absolute floor 1e-5 dominates 0.5*1e-6 = 5e-7.
		if _, err := decodeMoments(raw, 1, 0.5+9e-6); err != nil {
			t.Fatalf("expected volume within 1e-5 floor to pass: %v", err)
		}
		if _, err := decodeMoments(raw, 1, 0.5+2e-5); err == nil {
			t.Fatalf("expected volume outside 1e-5 floor to fail")
		}
	})

	t.Run("ValidSingleSkipVolumeCheck", func(t *testing.T) {
		raw := encodeTestOMG1("OMG1", 1, []cad.SolidMoments{box})
		got, err := decodeMoments(raw, 1, 0)
		if err != nil {
			t.Fatalf("unexpected error when expectedVolume=0: %v", err)
		}
		if len(got) != 1 || got[0] != box {
			t.Fatalf("got %+v, want %+v", got, []cad.SolidMoments{box})
		}
	})

	t.Run("ValidMultipleDefinitions", func(t *testing.T) {
		zeroDiag := cad.SolidMoments{
			Volume:  1,
			Center:  cad.Vec3{},
			Inertia: cad.InertiaTensor{Ixx: 0, Iyy: 0, Izz: 0},
		}
		want := []cad.SolidMoments{box, skew, zeroDiag}
		raw := encodeTestOMG1("OMG1", 3, want)
		// expectedVolume is ignored when count > 1.
		got, err := decodeMoments(raw, 3, 999999)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != len(want) {
			t.Fatalf("len=%d, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("record[%d]=%+v, want %+v", i, got[i], want[i])
			}
		}
	})

	t.Run("RejectErrors", func(t *testing.T) {
		valid1 := encodeTestOMG1("OMG1", 1, []cad.SolidMoments{box})
		valid2 := encodeTestOMG1("OMG1", 2, []cad.SolidMoments{box, skew})

		withField := func(idx int, val float64) []byte {
			b := append([]byte(nil), valid1...)
			off := momentsHeaderBytes + idx*8
			binary.LittleEndian.PutUint64(b[off:off+8], math.Float64bits(val))
			return b
		}

		cases := []struct {
			name   string
			data   []byte
			count  int
			expVol float64
		}{
			{"empty", nil, 1, 0},
			{"short_header", []byte("OMG1\x01\x00"), 1, 0},
			{"bad_magic", encodeTestOMG1("OSM1", 1, []cad.SolidMoments{box}), 1, 0},
			{"wire_count_zero", encodeTestOMG1("OMG1", 0, nil), 1, 0},
			{"wire_count_too_large", encodeTestOMG1("OMG1", maxAssemblyParts+1, nil), 1, 0},
			{"expected_count_zero", valid1, 0, 0},
			{"expected_count_negative", valid1, -1, 0},
			{"expected_count_too_large", valid1, maxAssemblyParts + 1, 0},
			{"expected_volume_negative", valid1, 1, -1},
			{"expected_volume_nan", valid1, 1, math.NaN()},
			{"expected_volume_inf", valid1, 1, math.Inf(1)},
			{"count_mismatch_more", valid2, 1, 0},
			{"count_mismatch_fewer", valid1, 2, 0},
			{"truncated_1_byte", valid1[:len(valid1)-1], 1, 0},
			{"truncated_record", valid2[:len(valid2)-momentsRecordBytes], 2, 0},
			{"trailing_1_byte", append(append([]byte(nil), valid1...), 0x00), 1, 0},
			{"trailing_8_bytes", append(append([]byte(nil), valid1...), make([]byte, 8)...), 1, 0},
			{"volume_zero", withField(0, 0), 1, 0},
			{"volume_negative", withField(0, -1e-9), 1, 0},
			{"volume_nan", withField(0, math.NaN()), 1, 0},
			{"volume_inf", withField(0, math.Inf(1)), 1, 0},
			{"center_x_nan", withField(1, math.NaN()), 1, 0},
			{"center_y_inf", withField(2, math.Inf(-1)), 1, 0},
			{"center_z_inf", withField(3, math.Inf(1)), 1, 0},
			{"ixx_negative", withField(4, -1e-12), 1, 0},
			{"iyy_negative", withField(5, -0.5), 1, 0},
			{"izz_negative", withField(6, -10), 1, 0},
			{"ixx_nan", withField(4, math.NaN()), 1, 0},
			{"ixy_inf", withField(7, math.Inf(1)), 1, 0},
			{"ixz_nan", withField(8, math.NaN()), 1, 0},
			{"iyz_neg_inf", withField(9, math.Inf(-1)), 1, 0},
			{"volume_mismatch_relative", valid1, 1, 24000 + 0.03},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got, err := decodeMoments(tc.data, tc.count, tc.expVol); err == nil {
					t.Fatalf("expected error for %s, got %+v", tc.name, got)
				}
			})
		}
	})
}
