package exchange

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type rawStyleRecord struct {
	rgb      uint32
	material []byte
	matLen   *uint32
	density  float64
}

func buildRawStyleWire(magic string, count uint32, recs []rawStyleRecord) []byte {
	var buf bytes.Buffer
	buf.WriteString(magic)
	_ = binary.Write(&buf, binary.LittleEndian, count)
	for _, rec := range recs {
		_ = binary.Write(&buf, binary.LittleEndian, rec.rgb)
		matLen := uint32(len(rec.material))
		if rec.matLen != nil {
			matLen = *rec.matLen
		}
		_ = binary.Write(&buf, binary.LittleEndian, matLen)
		buf.Write(rec.material)
		_ = binary.Write(&buf, binary.LittleEndian, math.Float64bits(rec.density))
	}
	return buf.Bytes()
}

func TestAssemblyStylesEmpty(t *testing.T) {
	for _, in := range [][]cad.ProductStyle{nil, {}} {
		got, err := encodeStyles(in)
		if err != nil {
			t.Fatalf("encodeStyles(%v) unexpected error: %v", in, err)
		}
		if got != nil {
			t.Fatalf("encodeStyles(%v) = %x, want nil", in, got)
		}
	}

	for _, r := range []*osiReader{
		{data: nil, off: 0},
		{data: []byte("prefix"), off: 6},
	} {
		got, err := decodeStyles(r, 2)
		if err != nil {
			t.Fatalf("decodeStyles(empty) unexpected error: %v", err)
		}
		if got != nil {
			t.Fatalf("decodeStyles(empty) = %+v, want nil", got)
		}
	}
}

func TestAssemblyStylesRoundTripAndWireBytes(t *testing.T) {
	maxMat := strings.Repeat("a", 4096)
	wantStyles := []cad.ProductStyle{
		{Color: "#1a2b3c", Material: "Al 6061-T6", Density: 2700.5},
		{Color: "#000000", Material: "304不锈钢", Density: 7930},
		{Color: "#ffffff", Material: "Ti-6Al-4V (Grade 5) / ±0.01mm #A*B", Density: 4430.25},
		{Color: "", Material: "", Density: 0},
		{Color: "#0f80ff", Material: maxMat, Density: 0},
	}

	gotWire, err := encodeStyles(wantStyles)
	if err != nil {
		t.Fatalf("encodeStyles failed: %v", err)
	}

	wantWire := buildRawStyleWire("APP1", uint32(len(wantStyles)), []rawStyleRecord{
		{rgb: 0x001a2b3c, material: []byte("Al 6061-T6"), density: 2700.5},
		{rgb: 0x00000000, material: []byte("304不锈钢"), density: 7930},
		{rgb: 0x00ffffff, material: []byte("Ti-6Al-4V (Grade 5) / ±0.01mm #A*B"), density: 4430.25},
		{rgb: 0xffffffff, material: nil, density: 0},
		{rgb: 0x000f80ff, material: []byte(maxMat), density: 0},
	})
	if !bytes.Equal(gotWire, wantWire) {
		t.Fatalf("encoded bytes mismatch: got len %d, want len %d", len(gotWire), len(wantWire))
	}

	prefix := []byte("OSI1_PREFIX")
	r := &osiReader{data: append(prefix, gotWire...), off: len(prefix)}
	gotStyles, err := decodeStyles(r, len(wantStyles))
	if err != nil {
		t.Fatalf("decodeStyles failed: %v", err)
	}
	if r.remaining() != 0 {
		t.Fatalf("reader remaining = %d, want 0", r.remaining())
	}
	if len(gotStyles) != len(wantStyles) {
		t.Fatalf("decoded count = %d, want %d", len(gotStyles), len(wantStyles))
	}
	for i := range wantStyles {
		if gotStyles[i] != wantStyles[i] {
			t.Fatalf("style[%d] = %+v, want %+v", i, gotStyles[i], wantStyles[i])
		}
	}
}

func TestAssemblyStylesEncodeRejectsInvalid(t *testing.T) {
	tooMany := make([]cad.ProductStyle, 4097)
	cases := []struct {
		name   string
		styles []cad.ProductStyle
	}{
		{name: "too_many_records", styles: tooMany},
		{name: "bad_color_word", styles: []cad.ProductStyle{{Color: "red"}}},
		{name: "bad_color_short", styles: []cad.ProductStyle{{Color: "#12345"}}},
		{name: "bad_color_hex", styles: []cad.ProductStyle{{Color: "#gggggg"}}},
		{name: "material_too_long", styles: []cad.ProductStyle{{Material: strings.Repeat("x", 4097)}}},
		{name: "material_control_lf", styles: []cad.ProductStyle{{Material: "steel\n"}}},
		{name: "material_control_nul", styles: []cad.ProductStyle{{Material: "a\x00b"}}},
		{name: "material_bad_utf8", styles: []cad.ProductStyle{{Material: string([]byte{0xff, 0xfe})}}},
		{name: "density_negative", styles: []cad.ProductStyle{{Density: -1}}},
		{name: "density_nan", styles: []cad.ProductStyle{{Density: math.NaN()}}},
		{name: "density_pos_inf", styles: []cad.ProductStyle{{Density: math.Inf(1)}}},
		{name: "density_neg_inf", styles: []cad.ProductStyle{{Density: math.Inf(-1)}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := encodeStyles(tc.styles); err == nil {
				t.Fatalf("encodeStyles(%s) succeeded, want error", tc.name)
			}
		})
	}
}

func TestAssemblyStylesDecodeRejectsMalformed(t *testing.T) {
	validOne := buildRawStyleWire("APP1", 1, []rawStyleRecord{
		{rgb: 0x00112233, material: []byte("钢材"), density: 7850},
	})
	overLen := uint32(4097)

	cases := []struct {
		name  string
		data  []byte
		count int
	}{
		{
			name:  "wrong_magic",
			data:  buildRawStyleWire("APP2", 1, []rawStyleRecord{{rgb: 0xffffffff}}),
			count: 1,
		},
		{
			name:  "count_zero",
			data:  buildRawStyleWire("APP1", 0, nil),
			count: 0,
		},
		{
			name:  "count_over_limit",
			data:  buildRawStyleWire("APP1", 4097, nil),
			count: 4097,
		},
		{
			name:  "count_mismatch_more",
			data:  buildRawStyleWire("APP1", 2, []rawStyleRecord{{rgb: 0xffffffff}, {rgb: 0xffffffff}}),
			count: 1,
		},
		{
			name:  "count_mismatch_less",
			data:  validOne,
			count: 2,
		},
		{
			name:  "expected_count_zero_with_payload",
			data:  validOne,
			count: 0,
		},
		{
			name:  "rgb_high_byte_01",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0x01000000}}),
			count: 1,
		},
		{
			name:  "rgb_high_byte_fe",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xfeffffff}}),
			count: 1,
		},
		{
			name:  "rgb_high_byte_ff_nonzero_low",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xff000000}}),
			count: 1,
		},
		{
			name:  "material_len_over_4096",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xffffffff, matLen: &overLen, material: make([]byte, 4097)}}),
			count: 1,
		},
		{
			name:  "material_invalid_utf8",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xffffffff, material: []byte{0xff, 0xfe}}}),
			count: 1,
		},
		{
			name:  "material_control_char",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xffffffff, material: []byte("ab\x00c")}}),
			count: 1,
		},
		{
			name:  "density_negative",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xffffffff, density: -0.5}}),
			count: 1,
		},
		{
			name:  "density_nan",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xffffffff, density: math.NaN()}}),
			count: 1,
		},
		{
			name:  "density_pos_inf",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xffffffff, density: math.Inf(1)}}),
			count: 1,
		},
		{
			name:  "density_neg_inf",
			data:  buildRawStyleWire("APP1", 1, []rawStyleRecord{{rgb: 0xffffffff, density: math.Inf(-1)}}),
			count: 1,
		},
		{
			name:  "trailing_bytes",
			data:  append(append([]byte(nil), validOne...), 0x00),
			count: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &osiReader{data: tc.data}
			if _, err := decodeStyles(r, tc.count); err == nil {
				t.Fatalf("decodeStyles(%s) succeeded, want error", tc.name)
			}
		})
	}

	t.Run("nil_reader", func(t *testing.T) {
		if _, err := decodeStyles(nil, 1); err == nil {
			t.Fatal("decodeStyles(nil, 1) succeeded, want error")
		}
	})

	t.Run("truncation_every_offset", func(t *testing.T) {
		wire := buildRawStyleWire("APP1", 2, []rawStyleRecord{
			{rgb: 0x00112233, material: []byte("铝"), density: 2700},
			{rgb: 0xffffffff, material: []byte("ABS"), density: 1050},
		})
		for cut := 1; cut < len(wire); cut++ {
			r := &osiReader{data: wire[:cut]}
			if _, err := decodeStyles(r, 2); err == nil {
				t.Fatalf("decodeStyles(truncated at %d/%d) succeeded, want error", cut, len(wire))
			}
		}
	})
}
