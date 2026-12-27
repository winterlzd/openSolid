package exchange

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"math"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type swErrorWriter struct{}

func (swErrorWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestSWIndependentCompressedStreams(t *testing.T) {
	for _, level := range []int{flate.BestCompression, flate.DefaultCompression} {
		for i := range 4 {
			t.Run(string(rune('A'+i)), func(t *testing.T) {
				t.Parallel()
				data := bytes.Repeat([]byte{1, 2, byte(i), byte(level)}, 100000)
				if err := deflateEntry(t.Context(), swErrorWriter{}, data, level); !errors.Is(err, io.ErrClosedPipe) {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if err := deflateEntry(ctx, &cancelArchiveSink{cancel: cancel}, data, level); !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				for _, want := range [][]byte{nil, data, []byte("end of stream")} {
					var buf bytes.Buffer
					if err := deflateEntry(t.Context(), &buf, want, level); err != nil {
						t.Fatal(err)
					}
					in := flate.NewReader(&buf)
					got, err := io.ReadAll(in)
					if closeErr := in.Close(); err != nil || closeErr != nil || !bytes.Equal(got, want) || buf.Len() != 0 {
						t.Fatal("stream was not independently readable", err, closeErr)
					}
				}
			})
		}
	}
}

func TestSWBodyProtocol(t *testing.T) {
	var msg swBuffer
	msg.u32(2)
	for range 2 {
		msg.u32(6)
		msg.WriteString("PS\x00\x00ab")
	}
	raw := msg.Bytes()
	out, count, err := swLocalBodies(t.Context(), bytes.NewReader(raw))
	if err != nil || count != 2 || !bytes.Contains(out, swString("Imported1")) || !bytes.Contains(out, swString("Imported2")) {
		t.Fatal("lost separate body records", count, err)
	}
	for _, bad := range [][]byte{nil, make([]byte, 4), binary.LittleEndian.AppendUint32(nil, swBodyLimit+1), raw[:len(raw)-1], append(bytes.Clone(raw), 0), bytes.Replace(raw, []byte("PS"), []byte("XT"), 1)} {
		if got, n, err := swLocalBodies(t.Context(), bytes.NewReader(bad)); err == nil || n != 0 || got != nil {
			t.Fatal("accepted corrupt body table")
		}
	}
}

func TestSWModelView(t *testing.T) {
	for _, get := range []func() (swLayout, error){partLayout, assemblyLayout} {
		l, err := get()
		if err != nil {
			t.Fatal(err)
		}
		const key = "Contents/Definition"
		orig := bytes.Clone(l[key])
		for _, b := range []swBounds{
			{Max: [3]float64{.003, .002, .001}},
			{Min: [3]float64{-7, 11, 3}, Max: [3]float64{50, 68, 102}},
		} {
			v := l.modelView(b)[key]
			at := func(i int) float64 { return math.Float64frombits(binary.LittleEndian.Uint64(v[i:])) }
			if !bytes.Equal(orig, l[key]) || !bytes.Equal(v[178:], orig[178:]) {
				t.Fatal("view changed defaults")
			}
			for j := range 2 {
				width, offset := 0., at(146+8*j)
				for i := range 3 {
					scale := at(40+8*(3*i+j)) * at(170)
					width += math.Abs(scale) * (b.Max[i] - b.Min[i])
					offset += scale * (b.Min[i] + b.Max[i]) / 2
				}
				if !(width > .01 && width < .2 && math.Abs(offset) < 1e-12) {
					t.Fatal("model out of view", width, offset)
				}
			}
		}
	}
}

// Exercise both kinds of child plus a repeated instance. A native reader
// checks five stamps in two different streams before accepting the cached
// transforms without requesting a rebuild (swFileLoadWarning_NeedsRegen).
func TestSWNativeAssemblyRefs(t *testing.T) {
	l, err := assemblyLayout()
	if err != nil {
		t.Fatal(err)
	}
	part, err := partLayout()
	if err != nil {
		t.Fatal(err)
	}
	box := swBounds{Max: [3]float64{.1, .2, .3}}
	g := swGroup{
		swVirtual: swVirtual{name: "Top", box: box},
		docs:      []*swVirtual{{name: "Shaft", box: box}, {name: "Group", box: box, group: true}},
		refs:      []swPlacement{{child: 0, number: 1}, {child: 1, number: 1}, {child: 0, number: 2}},
	}
	var a swArchive
	if err = g.addModel(context.Background(), &a); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err = a.write(&data); err != nil {
		t.Fatal(err)
	}
	streams := swStreams(bytes.NewReader(data.Bytes()), int64(data.Len()))
	h := streams.read("Header2", partLimit)
	if !bytes.Equal(h, streams.read("Contents/Config-0-ModelHeader", partLimit)) {
		t.Fatal("header mismatch")
	}
	cfg := streams.read("Contents/Config-0", partLimit)
	// Extract the child's values independently of the parent's revision().
	type expected struct {
		layout swLayout
		offset int
	}
	stamps := []expected{{part, 180}, {l, 174}}
	same := func(got []byte, offset int, want []byte) {
		t.Helper()
		if offset < 0 || offset+4 > len(got) || !bytes.Equal(got[offset:offset+4], want[:4]) {
			t.Fatalf("wrong child revision at byte %d, expected %x", offset, want[:4])
		}
	}
	for i, child := range stamps {
		title := swString(g.title(i))
		at := bytes.Index(h, title)
		if at < 0 {
			t.Fatal("missing external document", i)
		}
		same(h, at+len(title)+3, child.layout["ModelStamps"])
		same(h, at+len(title)+21, child.layout["Contents/CMgrHdr2"][129:])
	}
	for _, r := range g.refs {
		child := stamps[r.child]
		hdr := child.layout["@/headerEnd"]
		c := child.layout["Contents/CMgrHdr2"]
		name := swString(g.instance(r))
		if bytes.Count(cfg, name) != 2 {
			t.Fatal("bad occurrence", g.instance(r))
		}
		// Name, placement, transform flag, 12 doubles, scale and bounds.
		at := bytes.Index(cfg, name) + len(name) + len(l["@/placement"]) + 1 + 12*8 + len(l["@/scale"]) + 80
		same(cfg, at+6, c[75:])
		same(cfg, at+88, hdr[len(hdr)-child.offset:])
		same(cfg, bytes.LastIndex(cfg, name)+len(name)+2+32, c[121:])
	}
}

func TestSWManagerOccurrenceFlags(t *testing.T) {
	l, err := assemblyLayout()
	if err != nil {
		t.Fatal(err)
	}
	// Repeat the same part with independent display/BOM choices. The first
	// link carries the root reference, all following records are shorter.
	g := swGroup{swVirtual: swVirtual{name: "Parent_A0", group: true}, docs: []*swVirtual{{name: "Ring_P0"}}}
	for i := range 4 {
		g.refs = append(g.refs, swPlacement{number: i + 1, hidden: i&1 != 0, excluded: i&2 != 0})
	}
	data := g.manager(l)
	at := len(l["@/manager"]) + 4 + len(l["@/objects"])
	for i := len(g.refs) - 1; i >= 0; i-- {
		r := g.refs[i]
		id := swString(g.instance(r))
		pos := bytes.Index(data, id)
		if pos < at+20 {
			t.Fatalf("missing record for %s", g.instance(r))
		}
		word := func(offset int) uint32 { return binary.LittleEndian.Uint32(data[at+offset:]) }
		visible, bom := uint32(1), uint32(0)
		if r.hidden {
			visible = 0
		}
		if r.excluded {
			bom = 1
		}
		if word(4) != 1+visible || word(12) != visible || word(16) != bom {
			t.Fatalf("%s got display %d/%d and exclusion %d", g.instance(r), word(4), word(12), word(16))
		}
		link := "@/nextLink"
		if i == len(g.refs)-1 {
			link = "@/link"
		}
		at = pos + len(id) + len(l[link])
	}
}

func TestSWNativeNoteSpacing(t *testing.T) {
	sh := cad.NewDrawingDoc("A3", "A3", "landscape").ActiveSheet()
	at := cad.V2(80, 120)
	// The preview clamps tiny glyphs to 4 px. This must not scale up
	// native note advances on large paper or low resolution sheets.
	for _, budget := range []int{1 << 15, 2 << 20} {
		p, err := newSWPlot(&bytes.Buffer{}, sh, nil, budget)
		if err != nil {
			t.Fatal(err)
		}
		for align, deg := range []float64{0, 90, -30} {
			const h = 3.
			p.TextAligned("TEXT", at, h, "检Ａ𠀀8\n焊缝", deg, align, 2)
			if p.err != nil || len(p.geometry.notes) != (align+1)*2 {
				t.Fatalf("layout: %v, %d notes", p.err, len(p.geometry.notes))
			}
			for i, n := range p.geometry.notes[align*2:] {
				a := n.advances
				if i == 0 && (len(a) != 5 || a[3] != 0 || a[4] < .5*h || a[4] > h) ||
					i == 1 && len(a) != 2 {
					t.Fatalf("bad UTF-16 advances: %v", a)
				}
				span := 0.
				for j, mm := range a {
					if j < 3 && math.Abs(mm-1.1*h) > 1e-6 {
						t.Fatalf("incorrect full-width spacing: %v", a)
					}
					span += mm
				}
				want := at.Add(cad.V2(-float64(align)*span/2, -h*(.35+1.25*float64(i))).Rotate(deg * math.Pi / 180))
				if want.Dist(n.at) > 1e-6 {
					t.Fatalf("note at %v, want %v", n.at, want)
				}
			}
		}
	}
}

func TestSWDrawingNativeSheetRecords(t *testing.T) {
	var a swArchive
	d, err := newSWDrawing(&a, "详图", 2)
	if err != nil {
		t.Fatal(err)
	}
	src := image.NewNRGBA(image.Rect(0, 0, 7, 5)).SubImage(image.Rect(2, 3, 4, 5)).(*image.NRGBA)
	src.Set(2, 3, color.NRGBA{R: 255, A: 255})
	src.Set(2, 4, color.NRGBA{G: 216, A: 128})
	src.Set(3, 4, color.NRGBA{B: 255, A: 255})
	opaque := image.NewRGBA(image.Rect(0, 0, 1, 1))
	opaque.SetRGBA(0, 0, color.RGBA{R: 100, G: 101, B: 102, A: 255})
	plot := &swPlot{}
	plot.segment(cad.V2(1, 2), cad.V2(3, 4))
	plot.segment(cad.V2(3, 4), cad.V2(5, 6))
	if len(plot.geometry.points) != 3 {
		t.Fatal("unshared endpoints")
	}
	plot.geometry.pictures = []swSheetPicture{
		{image: src, x: 10, y: 20, w: 60, h: 60},
		{image: opaque, x: 80, y: 20, w: 10, h: 10},
	}
	plot.geometry.notes = []swSheetNote{
		{at: cad.V2(20, 10), text: "垂直", size: 3, angle: math.Pi / 2, advances: []float64{2, 2}},
		{at: cad.V2(30, 20), text: "横向", size: 5, advances: []float64{4, 4}},
	}
	first := cad.NewDrawingDoc("first", "A3", "landscape").ActiveSheet()
	second := cad.NewDrawingDoc("second", "A4", "portrait").ActiveSheet()
	first.Name, second.Name = "详图", "明细"
	first.Scale = 0.25
	if err = d.sheet(&a, first, 0, false, &plot.geometry); err != nil {
		t.Fatal(err)
	}
	if err = d.sheet(&a, second, 1, true, &swSheetGeometry{}); err != nil {
		t.Fatal(err)
	}
	if err = d.finish(&a); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err = a.write(&data); err != nil {
		t.Fatal(err)
	}
	streams := swStreams(bytes.NewReader(data.Bytes()), int64(data.Len()))
	b := streams.read("Contents/Definition", partLimit)
	for _, v := range []string{"moDrawing_c", "moDrSheet", "moSketchBitmapData_c", "sgSketch", "moDisplayNote_c", "utCharFormat_c"} {
		if bytes.Count(b, []byte(v)) != 1 {
			t.Fatal("missing or duplicate native class", v)
		}
	}
	for _, s := range []string{"详图", "明细", "垂直", "横向", "SketchBitmap1"} {
		if !bytes.Contains(b, swString(s)) {
			t.Fatal("missing", s)
		}
	}
	// A scaled sheet with linework in the first (sheet) sketch will
	// reopen as 1:1. Paper-space linework belongs in the format sketch.
	at := bytes.Index(b, []byte("sgSketch"))
	if at < 0 || binary.LittleEndian.Uint32(b[at+len("sgSketch"):]) != 0 || bytes.Count(b, swDoubles(1, 4)) < 2 {
		t.Fatal("scaled sheet sketch or format scale")
	}
	if pos := bytes.Index(b, []byte("moBomInfoMgr_c")); pos < 35 || b[pos-35] != 0 {
		t.Fatal("drawing is marked as a template")
	}
	if !bytes.Contains(b, swDoubles(math.Pi/2)) || !bytes.Contains(b, swDoubles(.003)) || !bytes.Contains(b, swDoubles(.005)) || bytes.Count(b, d.camera) != 2 {
		t.Fatal("missing note formatting or active sheet camera")
	}
	for _, id := range []uint32{20001, 20002} {
		if !bytes.Contains(b, binary.LittleEndian.AppendUint32(nil, id)) {
			t.Fatal("missing display id", id)
		}
	}
	for i, want := range [][]byte{
		{255, 255, 16, 0, 0, 0, 255, 0, 0, 255, 0, 0, 0, 0, 0, 216, 0, 128, 0, 0, 255, 255},
		{255, 255, 3, 0, 0, 0, 100, 101, 102},
	} {
		label := plot.geometry.pictures[i].name()
		marker := swString(label)
		off := bytes.Index(b, marker)
		if off < 0 || binary.LittleEndian.Uint32(b[off+len(marker)+8:]) != uint32(1-i) {
			t.Fatalf("wrong transparency mode for %s", label)
		}
		if got := streams.read("Contents/"+label, partLimit); !bytes.Equal(got, want) {
			t.Fatalf("wrong bitmap rows or pixel format %s: %x", label, got)
		}
	}
}

func TestSWImportedVisibility(t *testing.T) {
	l, err := partLayout()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 4, 11, swBodyLimit} {
		if ids := swImportedVisibility(l.partManager(n, nil), n); len(ids) != 0 {
			t.Fatal("false hidden bodies", n, ids)
		}
		var ids []uint32
		for i := 0; i < n; i += 2 {
			ids = append(ids, uint32(i+1))
		}
		b := l.partManager(n, ids)
		if !slices.Equal(ids, swImportedVisibility(b, n)) {
			t.Fatal(n, "lost hidden bodies")
		}
		for _, bad := range [][]byte{nil, b[:1200], b[:len(b)-2]} {
			if len(swImportedVisibility(bad, n)) != 0 {
				t.Fatal("accepted partial display state")
			}
		}
		record := bytes.Index(b, []byte("moUnitComponent_c"))
		if record < 0 {
			t.Fatal("missing body reference")
		}
		b[record+len("moUnitComponent_c")+11] ^= 1
		if len(swImportedVisibility(b, n)) != 0 {
			t.Fatal("accepted mismatched atom IDs")
		}
	}
}

func TestSWLayoutObjectLimits(t *testing.T) {
	for _, n := range []int{1, 2, 11, 50, swBodyLimit} {
		l, err := partLayout()
		if err != nil {
			t.Fatal(err)
		}
		h := l.partHeader(n)
		if int(binary.LittleEndian.Uint16(h[87:])) != 29+n || !bytes.Contains(h, swString(swImportedName(n-1))) {
			t.Fatal(n)
		}
		f := l.partFeatures(n)
		if bytes.Count(f, swString(swImportedName(n-1))) != 2 || int(binary.LittleEndian.Uint16(f[4:])) != 17+n {
			t.Fatal("feature count", n)
		}
	}
	d := swDrawing{next: 0x7ff0}
	if err := d.sheet(&swArchive{}, &cad.DrawingSheet{Name: "too many"}, 0, true, &swSheetGeometry{}); err == nil {
		t.Fatal("wrapped object reference")
	}
	if name := swVirtualName("1.Piston.SLDPRT<2>", 0, false); !strings.Contains(name, "Piston") {
		t.Fatal(name)
	}
}

func TestSWVerifiedPartReadback(t *testing.T) {
	original := &cad.ImportedBody{Name: "part.sldprt", Parasolid: &cad.ParasolidInfo{Configuration: "0"}}
	part := swVerifiedPart{body: original}
	part.sum[0] = 1
	body, err := part.readback("wheel", "0", part.sum)
	if err != nil || body.Name != "wheel" || original.Name != "part.sldprt" {
		t.Fatal("readback mutated the shared definition", err)
	}
	wrong := part.sum
	wrong[31] ^= 1
	if _, err = part.readback("wheel", "0", wrong); err == nil {
		t.Fatal("accepted a different embedded file")
	}
	if _, err = part.readback("wheel", "1", part.sum); err == nil {
		t.Fatal("accepted a different configuration")
	}
	if _, err = (swVerifiedPart{}).readback("wheel", "0", part.sum); err == nil {
		t.Fatal("accepted an unknown definition")
	}
}

func TestSWPaperDimensions(t *testing.T) {
	for _, name := range cad.PaperSizes() {
		for _, orientation := range []string{"landscape", "portrait"} {
			w, h := cad.PaperDimensions(name, orientation)
			actual, rot := swPreviewSheetSize(&SolidWorksDrawingSheet{WidthMM: w, HeightMM: h})
			if actual != name || rot != orientation {
				t.Errorf("%s %s returned %s %s", name, orientation, actual, rot)
			}
		}
	}
	// An ANSI A drawing must keep the Letter frame even when the cache
	// has a different pixel aspect ratio (e.g. 640 x 480).
	name, rot := swPreviewSheetSize(&SolidWorksDrawingSheet{WidthMM: 279.4, HeightMM: 215.9, PixelWidth: 640, PixelHeight: 480})
	if name != "ANSI A" || rot != "landscape" {
		t.Fatal(name, rot)
	}
	name, rot = swPreviewSheetSize(&SolidWorksDrawingSheet{WidthMM: 170, HeightMM: 383})
	if name != "A3" || rot != "portrait" {
		t.Fatal(name, rot)
	}
}

func TestSWSurfaceMassCache(t *testing.T) {
	manager := bytes.Repeat([]byte{0xff}, 1212)
	swMassCache(manager, Report{Model: cad.ExactMetrics{SurfaceFaces: 2, Area: 500, SurfaceArea: 500}}, 7800)
	for _, offset := range []int{964, 1116} {
		for i := offset; i < offset+96; i += 8 {
			var want float64
			switch i {
			case 996:
				want = 0.0005
			case 1140, 1172, 1204:
				want = 1 // orthonormal axes even for zero moment of inertia
			}
			if got := math.Float64frombits(binary.LittleEndian.Uint64(manager[i:])); got != want {
				t.Fatalf("surface cache at %d: got %g, want %g", i, got, want)
			}
		}
	}
}

func TestVirtualComponentNames(t *testing.T) {
	for _, tc := range []struct {
		in    string
		id    int
		group bool
		want  string
	}{
		{"angular contact ball bearing_68_iso.SLDPRT<5>", 8, false, "angularcontactballbearing_68_P8"},
		{strings.Repeat("齿", 33), 17, false, strings.Repeat("齿", 27) + "_P17"},
		{strings.Repeat("𠀀", 16), 8, true, strings.Repeat("𠀀", 14) + "_A8"},
		{strings.Repeat("𠀀", 16), 10, true, strings.Repeat("𠀀", 13) + "_A10"},
		{"...<1>", 0, false, "Model_P0"},
	} {
		got := swVirtualName(tc.in, tc.id, tc.group)
		if got != tc.want || len(utf16.Encode([]rune(got))) > 31 {
			t.Errorf("virtual key %q, want %q", got, tc.want)
		}
	}
	common := strings.Repeat("part", 9)
	if swVirtualName(common, 10, false) == swVirtualName(common, 11, false) {
		t.Fatal("lost unique suffix")
	}
}
