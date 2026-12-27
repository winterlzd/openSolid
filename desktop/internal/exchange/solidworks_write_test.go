package exchange

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type cancelArchiveSink struct {
	cancel  context.CancelFunc
	written int
}

func (w *cancelArchiveSink) Write(p []byte) (int, error) {
	w.written += len(p)
	w.cancel()
	return len(p), nil
}

func TestCancelArchiveCompression(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sink := &cancelArchiveSink{cancel: cancel}
	// Stored DEFLATE blocks produce output during the first chunk even
	// when the input contains only zeros. No wall-clock assumptions.
	data := make([]byte, 1<<20)
	if err := deflateEntry(ctx, sink, data, flate.NoCompression); !errors.Is(err, context.Canceled) || sink.written == 0 || sink.written >= len(data) {
		t.Fatal("compression continued after cancel", err, sink.written)
	}
	copy(data, "PS\x00\x00")
	if _, err := swPartition(ctx, data); !errors.Is(err, context.Canceled) {
		t.Fatal("partition ignored cancellation", err)
	}
	var a swArchive
	if err := a.addContext(ctx, "VirtualComp/Part0", data); !errors.Is(err, context.Canceled) || a.count != 0 || a.data.Len() != 0 {
		t.Fatal("canceled archive entry published", err)
	}
}

func TestSWSheetManufacturingAnnotations(t *testing.T) {
	doc := cad.NewDrawingDoc("焊接件", "A3", "landscape")
	sh := doc.ActiveSheet()
	weld := &cad.DrawingWeld{ID: doc.NewID("w"), WeldType: "spot", Side: "both", Length: "24", Pitch: "48", TailNote: "TIG", Anchor: cad.V2(50, 50), Elbow: cad.V2(62, 62)}
	sh.Welds = []*cad.DrawingWeld{weld}
	sh.HoleTables = []*cad.DrawingHoleTable{{ID: doc.NewID("h"), Origin: cad.V2(90, 80), OriginLabel: "定位原点", Pos: cad.V2(180, 120), ShowHeader: true}}
	var buf bytes.Buffer
	if err := WriteSolidWorksDrawing(&buf, doc, func(id string) (*cad.DrawingBuildResult, error) { return doc.Rebuild(id, nil), nil }); err != nil {
		t.Fatal(err)
	}
	streams := swStreams(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	display := streams.read(swSheetPlot, partLimit)
	if bytes.Count(display, swString("24-48")) != 2 || !bytes.Contains(display, swString("TIG")) || !bytes.Contains(display, swString("定位原点")) {
		t.Fatal("lost weld length, pitch, tail note or hole table datum")
	}
	if !bytes.Contains(display, swDoubles(.062, .062, 0, .082, .062, 0)) || weld.Pos != (cad.Vec2{}) {
		t.Fatal("missing weld end must draw a horizontal reference without changing the document")
	}
	// Both sides of the spot weld must be circles, not fillet symbols.
	for _, y := range []float64{60.2, 63.8} {
		if !bytes.Contains(display, swDoubles(.072, y/1000, 0, 0, 0, 1)) {
			t.Fatal("missing spot weld at", y)
		}
	}
}

func TestSWNonAxialNested(t *testing.T) {
	requireOCCT(t)
	_, plan, want := buildNonAxialNestedCase(t)
	plan.Groups[1].Hidden = true
	plan.Groups[2].ExcludeFromBOM = true
	plan.Instances[0].ExcludeFromBOM = true
	plan.Instances[1].Hidden = true
	plan.Styles[0] = cad.ProductStyle{Material: `铝合金 A & "B"`, Density: 2712.5}
	plan.Styles[1] = cad.ProductStyle{Material: "aluminum_bronze", Density: 7400}
	var out bytes.Buffer
	r, err := EvaluateAssembly(plan, "sldasm", &out)
	if err != nil || r.Readback == nil {
		t.Fatal(err)
	}
	assertAssemblyMetrics(t, "readback", *r.Readback, want)
	path := filepath.Join(t.TempDir(), plan.Groups[0].Name+".sldasm")
	if err = os.WriteFile(path, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	doc, report, err := ImportSolidWorksAssembly(t.Context(), path, SolidWorksAssemblyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := doc.ExactAssembly(doc.Rebuild(nil))
	if err != nil {
		t.Fatal(err)
	}
	assertAssemblyPlanMatch(t, "SLDASM", loaded, plan)
	for i, g := range loaded.Groups {
		if g.Hidden != plan.Groups[i].Hidden || g.ExcludeFromBOM != plan.Groups[i].ExcludeFromBOM {
			t.Fatal("incorrect group flags", g)
		}
	}
	for i, c := range loaded.Instances {
		if c.Hidden != plan.Instances[i].Hidden || c.ExcludeFromBOM != plan.Instances[i].ExcludeFromBOM || loaded.Styles[c.Part] != plan.Styles[plan.Instances[i].Part] {
			t.Fatal("lost instance flags or material", c, loaded.Styles)
		}
	}
	// Validate the serialized local pose with the same check used at publication.
	report.Instances[0].World.Pos.X += .1
	if err = checkOfflineOccurrences(plan, report); err == nil {
		t.Fatal("failed to detect a displaced component")
	}
}

func TestSWPartEnclosedCavities(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	base := addRectSketch(d, "Housing", planeZ(0), 0, 0, 40, 20)
	d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 16}}
	for i, x := range []float64{3, 23} {
		s := addRectSketch(d, []string{"Left", "Right"}[i], planeZ(8), x, 3, x+10, 15)
		d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s.ID, Op: "cut", Depth: 4})
	}
	plan, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	rep, err := Evaluate(plan, "sldprt", &out)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Readback == nil || rep.Model.Shells != 3 || rep.Readback.Shells != 3 || rep.Readback.Solids != 1 ||
		math.Abs(rep.Readback.Volume-(40*20*16-2*10*12*4)) > 1e-5 {
		t.Fatalf("expected one solid with two voids: %v, read back %v", rep.Model, rep.Readback)
	}
}

func TestSWPartMaterial(t *testing.T) {
	requireOCCT(t)
	p := cad.NewDocument()
	p.MaterialID = "aluminum_6061_t6"
	sk := addRectSketch(p, "Base", planeZ(0), 0, 0, 50, 20)
	p.Features = []*cad.Feature{{ID: p.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 8}}
	plan, err := p.ExactHistory(p.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err = Evaluate(plan, "sldprt", &out); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "铝件.sldprt")
	if err = os.WriteFile(path, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := ImportSolidWorks(path, "auto")
	if err != nil || doc.MaterialID != p.MaterialID || doc.SourceDensity != 2700 || doc.EffectiveDensity("") != 2700 {
		t.Fatal("configuration material lost", err)
	}
}

func BenchmarkSWAssemblyStreams(b *testing.B) {
	layout, err := assemblyLayout()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		var a swArchive
		if err := a.addDefaults(b.Context(), layout); err != nil {
			b.Fatal(err)
		}
		if err := a.write(io.Discard); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSWStoredPartMustMatchBRep(t *testing.T) {
	requireOCCT(t)
	dir := t.TempDir()
	// Translated blocks have identical area and volume. A second, perfectly
	// valid analytic packet must not substitute one for the other.
	native := func(n string, x float64) []byte {
		t.Helper()
		doc := cad.NewDocument()
		sketch := addRectSketch(doc, "base", planeZ(0), x, 0, x+10, 15)
		doc.Features = []*cad.Feature{{ID: doc.NewID("f"), Kind: cad.FeatExtrude, SketchID: sketch.ID, Op: "boss", Depth: 12}}
		plan, err := doc.ExactHistory(doc.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err = Evaluate(plan, "sldprt", &buf); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, n+".sldprt")
		if err = os.WriteFile(file, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		imp, err := ImportSolidWorks(file, "skip")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := imp.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	first := native("base", 0)
	second := native("shifted", 75)
	check := func(data []byte, want int) {
		t.Helper()
		doc, err := cad.UnmarshalDocument(data)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := doc.ExactHistory(doc.Rebuild())
		if err != nil || plan.PendingSolidWorksGeometry() == "" || plan.SolidWorksGeometry() != "" {
			t.Fatal("invalid pending geometry", err)
		}
		var out bytes.Buffer
		report, err := Evaluate(plan, "sldprt", &out)
		if err != nil || report.RevalidatedDefinitions != want || report.Readback == nil {
			t.Fatal("revalidation", report, err)
		}
		path := filepath.Join(dir, "result.sldprt")
		if err = os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		built, err := ImportSolidWorks(path, "skip")
		if err != nil {
			t.Fatal(err)
		}
		result, err := built.ExactHistory(built.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		r, err := evaluatePartContext(t.Context(), result, "", nil, 1000)
		if err != nil || r.MassProperties == nil || math.Abs(r.MassProperties.CenterOfMass.X-5) > 1e-6 {
			t.Fatal("wrong geometry after export", err)
		}
	}
	check(first, 1)
	packet := func(data []byte) []byte {
		t.Helper()
		var d struct {
			Geometry map[string]string `json:"solidWorksGeometry"`
		}
		if err := json.Unmarshal(data, &d); err != nil || len(d.Geometry) != 1 {
			t.Fatal("missing geometry", err)
		}
		for _, v := range d.Geometry {
			return []byte(v)
		}
		panic("empty")
	}
	a, b := packet(first), packet(second)
	if bytes.Equal(a, b) {
		t.Fatal("expected distinct packets")
	}
	check(bytes.Replace(first, a, b, 1), 0)
}

func TestSWWritePair(t *testing.T) {
	small := &cad.ExactPlan{BRep: []byte{1, 2}}
	if !swSmallDefinition(small) || swSmallDefinition(nil) || swSmallDefinition(&cad.ExactPlan{}) || swSmallDefinition(&cad.ExactPlan{BRep: make([]byte, 1<<20+1)}) || swSmallDefinition(&cad.ExactPlan{BRep: small.BRep, Steps: []cad.ExactStep{{}}}) {
		t.Fatal("incorrect parallel definition selection")
	}
	for _, fail := range []int{-1, 0, 1} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		first, second := make(chan struct{}), make(chan struct{})
		stopped := make(chan struct{})
		var results [2]int
		want := errors.New("part failure")
		err := swWritePair(ctx, 4, func(ctx context.Context, i int) error {
			if i == 4 {
				close(first)
				select {
				case <-second:
				case <-ctx.Done():
					return ctx.Err()
				}
			} else {
				defer close(stopped)
				close(second)
				select {
				case <-first:
				case <-ctx.Done():
					return ctx.Err()
				}
				if fail == 0 {
					<-ctx.Done()
					return ctx.Err()
				}
			}
			results[i-4] = i
			if i-4 == fail {
				return want
			}
			return nil
		})
		cancel()
		select {
		case <-stopped:
		default:
			t.Fatal("left an active child")
		}
		if fail < 0 && (err != nil || results != [2]int{4, 5}) || fail >= 0 && !errors.Is(err, want) {
			t.Fatal(fail, err, results)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := swWritePair(ctx, 0, func(context.Context, int) error { t.Error("started after cancellation"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func BenchmarkSolidWorksAssemblyExport(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_SLDASM")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_SLDASM to a complete assembly")
	}
	doc, _, err := ImportSolidWorksAssembly(b.Context(), path, SolidWorksAssemblyOptions{})
	if err != nil {
		b.Fatal(err)
	}
	plan, err := doc.ExactAssemblyWithSheets(doc.Rebuild(nil))
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		r, err := exportSWAssembly(b.Context(), plan, io.Discard)
		if err != nil || r.Readback == nil || r.Parts != len(plan.Parts) {
			b.Fatal("failed assembly round trip", err)
		}
	}
}
