package exchange

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func testZLB(t testing.TB, parts ...string) swRecord {
	t.Helper()
	b := swRecord{0x23, 0x1d, 0xd5, 0x71, 0xda, 0x81, 0x48, 0xa2, 0xa8, 0x58, 0x98, 0xb2, 0x1b, 0x89, 0xef, 0x99}
	for _, p := range parts {
		var buf bytes.Buffer
		z := zlib.NewWriter(&buf)
		if _, err := z.Write([]byte(p)); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(len(p)))
		b = binary.LittleEndian.AppendUint32(b, uint32(buf.Len()))
		b = append(b, buf.Bytes()...)
	}
	return append(b, make([]byte, 8)...)
}

func TestLegacyZLBBoundsAndChecksum(t *testing.T) {
	b := testZLB(t, "one", "two")
	if got := string(swZLB(b, 6)); got != "onetwo" {
		t.Fatal(got)
	}
	if swZLB(b, 5) != nil {
		t.Fatal("combined output exceeds the budget")
	}
	for _, i := range []int{0, 16, 19, 20, 23, 24, len(b) - 9, len(b) - 1} {
		bad := slices.Clone(b)
		bad[i] ^= 1
		if swZLB(bad, 24) != nil {
			t.Fatal("accepted invalid length, checksum or signature", i)
		}
	}
	for i := range len(b) {
		if swZLB(b[:i], 6) != nil {
			t.Fatal("truncated payload", i)
		}
	}
	if swZLB(append(b, 1), 6) != nil {
		t.Fatal("trailing bytes")
	}
}

func TestLegacySectorChains(t *testing.T) {
	table := func(fat ...uint32) *swSectorTable {
		return &swSectorTable{data: bytes.NewReader([]byte("ABCDabcd")), width: 4, count: 2, next: fat}
	}
	tab := table(swEnd, 0)
	if string(tab.chain(1, 6, 8)) != "abcdAB" || tab.chain(0, 4, 8) != nil {
		t.Fatal("reuse or chain order")
	}
	for _, bad := range []*swSectorTable{table(0, 1), table(1, 0), table(1, swFree), table(3, swEnd), table(swEnd), table(1)} {
		if bad.chain(0, 8, 8) != nil {
			t.Fatal("invalid chain")
		}
	}
	if table(1, swEnd).chain(0, 4, 8) != nil || table(1, swEnd).chain(0, 8, 4) != nil {
		t.Fatal("size mismatch")
	}
}

func TestLegacyMetadataIsScoped(t *testing.T) {
	b, err := os.ReadFile("../../node_modules/sldprt/samples/sw2011/C10_cube_shell_1mm.SLDPRT")
	if os.IsNotExist(err) {
		t.Skip("dependency fixtures not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	read := func(b []byte, cfg string) ([]byte, []byte) {
		return compoundMetadata(bytes.NewReader(b), int64(len(b)), cfg)
	}
	if a, c := read(b, "1"); a != nil || c != nil {
		t.Fatal("fallback to another configuration")
	}
	keys, features := read(b, "0")
	if !bytes.Contains(keys, []byte("Keywords")) || len(features) == 0 {
		t.Fatal("missing compound streams")
	}
	check := func(keys, features []byte, expect int) {
		t.Helper()
		d := cad.NewDocument()
		d.Imported = &cad.ImportedBody{Parasolid: &cad.ParasolidInfo{}}
		recoverSketches(d, keys, features)
		if len(d.Sketches) != expect {
			t.Fatal("wrong sketch count", len(d.Sketches))
		}
	}
	check(keys, features, 1)
	check(bytes.ReplaceAll(keys, []byte(`Name="Sketch1"`), []byte(`Name="bogus"`)), features, 0)
	check(keys, features[:len(features)/2], 0)
	// Damage a point, the class signature, FAT count, byte order or mini FAT.
	_, profile, ok := bytes.Cut(features, []byte("moProfileFeature_c"))
	if !ok {
		t.Fatal("missing sketch")
	}
	i := bytes.Index(profile, []byte{255, 255, 7, 0, 1, 255, 255, 255, 255})
	if i < 4 {
		t.Fatal("missing object header")
	}
	i += len(features) - len(profile)
	for _, pos := range []int{i + 2, i + 13, i + 31} {
		m := slices.Clone(features)
		m[pos] ^= 8
		check(keys, m, 0)
	}
	for _, pos := range []int{0, 28, 30, 32, 44, 48, 56, 60, 64, 68, 72, 76} {
		m := slices.Clone(b)
		m[pos] ^= 0x70
		if k, v := read(m, "0"); len(k) != 0 && len(v) != 0 {
			t.Fatal("accepted damaged directory", pos)
		}
	}
}

func TestSWOneOpeningPlaneEvidence(t *testing.T) {
	for _, pl := range []cad.Plane{cad.PlaneXY(), cad.AxisAlignedPlane(cad.V3(11, -3, 5), cad.V3(1, 2, 3))} {
		for _, n := range []int{0, 1, 2} {
			d := cad.NewDocument()
			detailBlock(d, pl)
			prev := d.Rebuild()
			f := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatShell, Thickness: 2}
			for _, g := range prev.BodyTess[0].FaceGroups {
				a := g.Normal.Dot(pl.Normal())
				if n >= 1 && a > .999 || n == 2 && a < -.999 {
					f.Faces = append(f.Faces, cad.FaceRef{TopoID: g.ID})
				}
			}
			d.Features = append(d.Features, f)
			final := d.Rebuild()
			if err := d.CheckModel(final); err != nil {
				t.Fatal(err)
			}
			ref, err := swShellOpening(prev, final, 2)
			if n != 1 {
				if err == nil {
					t.Fatal("ambiguous opening", n, ref)
				}
				continue
			}
			if err != nil || ref.TopoID != f.Faces[0].TopoID {
				t.Fatal("opening", ref, err)
			}
			for _, v := range []float64{1, 2.01, 3, math.NaN()} {
				if _, err = swShellOpening(prev, final, v); err == nil {
					t.Fatal("wrong thickness", v)
				}
			}
			groups := final.BodyTess[0].FaceGroups
			groups[0].Disconnected = true
			if _, err = swShellOpening(prev, final, 2); err == nil {
				t.Fatal("disconnected faces")
			}
			groups[0] = groups[1]
			if _, err = swShellOpening(prev, final, 2); err == nil {
				t.Fatal("ambiguous plane")
			}
		}
	}
}

func FuzzLegacyMetadata(f *testing.F) {
	f.Add([]byte(testZLB(f, "metadata")))
	if b, err := os.ReadFile("../../node_modules/sldprt/samples/sw2011/C10_cube_shell_1mm.SLDPRT"); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<20 {
			return
		}
		swZLB(b, 1<<16)
		k, v := compoundMetadata(bytes.NewReader(b), int64(len(b)), "0")
		if len(k) > 1<<20 || len(v) > 16<<20 {
			t.Fatal("metadata escaped size bound")
		}
		if len(k) > 0 && len(v) > 0 {
			d := cad.NewDocument()
			d.Imported = &cad.ImportedBody{Parasolid: &cad.ParasolidInfo{}}
			recoverSketches(d, k, v)
		}
	})
}
