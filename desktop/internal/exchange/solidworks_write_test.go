package exchange

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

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

func TestSWSheetHostInput(t *testing.T) {
	doc := cad.NewDrawingDoc("安装图", "A3", "landscape")
	sh := cad.NewDrawingDoc("右视图", "A4", "portrait").ActiveSheet()
	sh.ID, sh.Name, sh.ProjectionMethod = doc.NewID("sh"), "图纸二 Ø20", "thirdAngle"
	doc.Sheets = append(doc.Sheets, sh)
	doc.ActiveSheetID = sh.ID
	build := func(id string) (*cad.DrawingBuildResult, error) { return doc.Rebuild(id, nil), nil }
	path, err := stageHostSheets(t.TempDir(), doc, build)
	if err != nil {
		t.Fatal(err)
	}
	want := "\ufeff2\r\n图纸二 Ø20\r\n图纸1\r\n420\r\n297\r\ntrue\r\n图纸二 Ø20\r\n210\r\n297\r\nfalse\r\n"
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(b)/2)
	if err = binary.Read(bytes.NewReader(b), binary.LittleEndian, u); err != nil || string(utf16.Decode(u)) != want {
		t.Fatal(string(utf16.Decode(u)), err)
	}
	for _, suffix := range []string{"-0.dxf", "-1.dxf"} {
		b, err := os.ReadFile(path + suffix)
		if err != nil || !bytes.Contains(b, []byte("ENTITIES")) || !bytes.Contains(b, []byte("TITLEBLOCK")) {
			t.Fatal(suffix, err)
		}
	}
	sh.Name = doc.Sheets[0].Name
	if err := WriteSolidWorksDrawing(&bytes.Buffer{}, doc, build); err == nil {
		t.Fatal("duplicate sheet names")
	}
}

func TestSWSheetManufacturingAnnotations(t *testing.T) {
	if useSolidWorksHost() {
		t.Skip("offline display records")
	}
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
	display := streams.read("Contents/DisplayLists", partLimit)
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
	if !useSolidWorksHost() {
		plan.Groups[1].Hidden = true
		plan.Groups[2].ExcludeFromBOM = true
		plan.Instances[0].ExcludeFromBOM = true
		plan.Instances[1].Hidden = true
		plan.Styles[0] = cad.ProductStyle{Material: `铝合金 A & "B"`, Density: 2712.5}
		plan.Styles[1] = cad.ProductStyle{Material: "aluminum_bronze", Density: 7400}
	}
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
	doc, _, err := ImportSolidWorksAssembly(t.Context(), path, SolidWorksAssemblyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := doc.ExactAssembly(doc.Rebuild(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !useSolidWorksHost() {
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
	}
	if err = checkHostOccurrences(t.Context(), plan, loaded); err != nil {
		t.Fatal(err)
	}
	loaded.Instances[0].Pose.Pos.X += 0.1
	if err = checkHostOccurrences(t.Context(), plan, loaded); err == nil {
		t.Fatal("failed to detect a displaced component")
	}
}

func TestSWPartMaterial(t *testing.T) {
	requireOCCT(t)
	if useSolidWorksHost() {
		t.Skip("offline configuration writer")
	}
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
