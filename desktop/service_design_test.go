package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func designEdit(t *testing.T, s *Solid, change cad.DesignChange) Snapshot {
	t.Helper()
	state := s.State()
	next, err := s.Configure(change, state.DocID, state.Revision)
	if err != nil {
		t.Fatalf("edit %v failed: %v", change, err)
	}
	return next
}
func assertDesignRejected(t *testing.T, s *Solid, change cad.DesignChange) {
	t.Helper()
	tab := s.ws.activeTab()
	raw, _ := tab.partDoc.Marshal()
	undo, redo, rev, build := len(tab.undo), len(tab.redo), tab.rev, tab.partBuild
	if _, err := s.Configure(change, tab.id, tab.rev); err == nil {
		t.Fatalf("accepted %v", change)
	}
	after, _ := tab.partDoc.Marshal()
	if !bytes.Equal(raw, after) || undo != len(tab.undo) || redo != len(tab.redo) || rev != tab.rev || tab.partBuild != build {
		t.Fatalf("failed design edit changed document %v", change)
	}
}

func TestDesignFeatureSwitchPersistenceUndoAndCompatibility(t *testing.T) {
	s := newSolid()
	_, fid := buildPlateInActivePart(t, s, 10)
	start := s.State()
	original, _ := s.ws.activeTab().partDoc.Marshal()
	if start.Design.ActiveID != "default" || !bytes.Contains(original, []byte(`"version": 3`)) {
		t.Fatal("default changed format")
	}
	key := fid + ".depth"
	next := designEdit(t, s, cad.DesignChange{Action: "create", Name: "加厚版", Variables: map[string]string{"基本厚度": "1cm", "加厚": "基本厚度 * 2"}, Parameters: map[string]string{key: "加厚+4mm"}})
	thick := next.Design.ActiveID
	if thick == "default" || math.Abs(next.Volume/start.Volume-2.4) > 1e-6 {
		t.Fatalf("failed to rebuild %v", next.Design)
	}
	if got := s.Undo(); got.Design.ActiveID != "default" || len(got.Design.Configurations) != 1 || math.Abs(got.Volume-start.Volume) > 1e-5 {
		t.Fatal("undo failed")
	}
	if got := s.Redo(); got.Design.ActiveID != thick || len(got.Design.Variables) != 2 {
		t.Fatal("redo failed")
	}
	if _, err := s.Configure(cad.DesignChange{Action: "delete", ID: thick}, start.DocID, start.Revision); err == nil {
		t.Fatal("accepted stale form")
	}
	f, _ := s.GetFeature(fid)
	f.Depth = 27
	if _, err := s.UpdateFeature(fid, f); err == nil {
		t.Fatal("overrode equation")
	}
	designEdit(t, s, cad.DesignChange{Action: "set", Variables: map[string]string{"基本厚度": "13"}})
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: "default"})
	f, _ = s.GetFeature(fid)
	if f.Depth != 10 {
		t.Fatal("base edited by clone")
	}
	f.Depth = 15
	if _, err := s.UpdateFeature(fid, f); err != nil {
		t.Fatal(err)
	}
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: thick})
	path := filepath.Join(t.TempDir(), "配置.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !bytes.Contains(data, []byte(`"version": 5`)) {
		t.Fatal("configured document did not write v5")
	}
	other := newSolid()
	loaded, err := other.OpenPath(path)
	if err != nil || loaded.Design.ActiveID != thick || len(loaded.Design.Configurations) != 2 || math.Abs(loaded.Volume/start.Volume-3) > 1e-5 {
		t.Fatalf("open %v %v", loaded.Design, err)
	}
	got := designEdit(t, other, cad.DesignChange{Action: "activate", ID: "default"})
	if math.Abs(got.Volume/start.Volume-1.5) > 1e-6 {
		t.Fatal("ordinary edit did not persist in active configuration")
	}
	designEdit(t, other, cad.DesignChange{Action: "rename", Name: "常规"})
	designEdit(t, other, cad.DesignChange{Action: "delete", ID: thick})
	assertDesignRejected(t, other, cad.DesignChange{Action: "delete", ID: "default"})
	for _, bad := range []cad.DesignChange{
		{Action: "create", Name: "常规"}, {Action: "create", Name: "  "}, {Action: "set", Parameters: map[string]string{key: "1/0"}}, {Action: "set", Parameters: map[string]string{key: "-1"}},
		{Action: "set", Variables: map[string]string{"A": "B", "B": "A"}},
		{Action: "set", Parameters: map[string]string{"obsolete.depth": "2"}},
		{Action: "set", Suppressed: map[string]bool{"bad": true}},
		{Action: "activate", ID: "bad"},
	} {
		assertDesignRejected(t, other, bad)
	}
}

func TestDesignDimensionAndSuppression(t *testing.T) {
	s := newSolid()
	sk, _ := s.BeginSketch("Front")
	ent, _ := s.AddEntity(EntityInput{Kind: "circle", Radius: 6, Pts: []cad.Vec2{{}}})
	dim, err := s.AddDimension(DimensionInput{Kind: "radius", Refs: []string{ent.Created}, Value: 6})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	f, err := s.AddFeature(FeatureInput{Kind: "extrude", Op: "boss", SketchID: sk.Sketch.ID, Depth: 10})
	if err != nil {
		t.Fatal(err)
	}
	key := sk.Sketch.ID + "." + dim.Created
	v := designEdit(t, s, cad.DesignChange{Action: "create", Name: "粗轴", Variables: map[string]string{"直径": "24mm"}, Parameters: map[string]string{key: "直径/2"}})
	if math.Abs(v.Volume/(math.Pi*12*12*10)-1) > 0.01 {
		t.Errorf("actual volume %v", v.Volume)
	}
	if _, err := s.EditSketch(sk.Sketch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateDimension(dim.Created, 8); err == nil {
		t.Fatal("modified controlled dimension")
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "activate", ID: "default"})
	s.CancelSketch()
	off := designEdit(t, s, cad.DesignChange{Action: "create", Name: "无凸台", Suppressed: map[string]bool{f.Created: true}})
	if off.Volume != 0 || !off.Features[0].Suppressed {
		t.Fatal("suppression ignored")
	}
	base := designEdit(t, s, cad.DesignChange{Action: "activate", ID: "default"})
	if math.Abs(base.Volume-f.Volume) > 1e-5 || base.Features[0].Suppressed {
		t.Fatal("base not restored")
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "scale", ScaleFactor: 2}); err != nil {
		t.Fatal(err)
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "activate", ID: off.Design.ActiveID})
}

func TestDesignCSVImportValidatesEveryRowAndRoundTrips(t *testing.T) {
	s := newSolid()
	_, fid := buildPlateInActivePart(t, s, 12)
	vol := s.State().Volume
	head := "name,active,var:板厚,param:" + fid + ".depth,suppress:" + fid + "\n"
	input := head + "标准,false,12,板厚,false\n加厚,true,12,板厚*2,false\n"
	state := designEdit(t, s, cad.DesignChange{Action: "import_csv", CSV: input})
	if len(state.Design.Configurations) != 2 || math.Abs(state.Volume/vol-2) > 1e-6 {
		t.Fatal("bad table")
	}
	designEdit(t, s, cad.DesignChange{Action: "rename", Name: "=危险,带逗号"})
	file := filepath.Join(t.TempDir(), "明细表.csv")
	if err := s.ExportPath("design-csv", file); err != nil {
		t.Fatal(err)
	}
	data, err := readDesignFile(file)
	if err != nil || !strings.Contains(data, "'=危险,带逗号") {
		t.Fatalf("missing CSV escaping %q %v", data, err)
	}
	designEdit(t, s, cad.DesignChange{Action: "import_csv", CSV: data})
	after, _ := s.DesignTableCSV()
	if data != after {
		t.Fatalf("round-trip mismatch %s %s", data, after)
	}
	for _, bad := range []string{
		"", "bad\nX", "name,name\nA,B", input + "另一个,true,2,2,false\n",
		strings.Replace(input, "12,板厚,false", "0,1/板厚,false", 1),
		strings.Replace(input, "12,板厚,false", "12,0,false", 1),
		strings.Replace(input, "板厚*2", "missing", 1),
		strings.Replace(input, "true", "false", 1),
		strings.Replace(input, "加厚", "标准", 1), strings.Repeat(" ", cad.MaxDesignCSVBytes+1),
	} {
		if len(bad) > cad.MaxDesignCSVBytes {
			if _, err := s.Configure(cad.DesignChange{Action: "import_csv", CSV: bad}, "", 0); err == nil {
				t.Fatal("oversize")
			}
			continue
		}
		assertDesignRejected(t, s, cad.DesignChange{Action: "import_csv", CSV: bad})
	}
	raw, _ := s.ws.activeTab().partDoc.Marshal()
	var doc cad.Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc.Features[0].Depth = 71
	corrupt, _ := json.Marshal(doc)
	if _, err := cad.UnmarshalDocument(corrupt); err == nil {
		t.Fatal("accepted document with inconsistent active formula")
	}
	for _, raw := range []string{`{"features":[null]}`, `{"sketches":[{"entities":[null]}]}`, `{"design":{"rows":[null]}}`} {
		if _, err := cad.UnmarshalDocument([]byte(raw)); err == nil {
			t.Fatal("accepted malformed document")
		}
	}
}

func TestDesignPropagationAndFailedTableAreAtomic(t *testing.T) {
	s, part, f, drawing, view := plateDrawing(t)
	if _, err := s.AddDrawingDimension(thicknessDim(view)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SwitchTab(part); err != nil {
		t.Fatal(err)
	}
	linked := s.ws.findTab(drawing.DocID)
	rev := linked.rev
	designEdit(t, s, cad.DesignChange{Action: "create", Name: "双倍", Parameters: map[string]string{f + ".depth": "12*2"}})
	if linked.rev != rev+1 {
		t.Fatal("drawing did not update exactly once")
	}
	d, err := s.SwitchTab(drawing.DocID)
	if err != nil || math.Abs(d.Drawing.Dimensions[0].Value-24) > 1e-5 {
		t.Fatalf("stale dimension %v", err)
	}
	s.SwitchTab(part)
	rev = linked.rev
	assertDesignRejected(t, s, cad.DesignChange{Action: "import_csv", CSV: "name,active,param:" + f + ".depth\n新配置,true,35\n错误行,false,-100\n"})
	if linked.rev != rev {
		t.Fatal("failed table propagated")
	}
	s.Undo()
	d, err = s.SwitchTab(drawing.DocID)
	if err != nil || math.Abs(d.Drawing.Dimensions[0].Value-12) > 1e-5 {
		t.Fatal("undo did not reach drawing")
	}
}

func TestPortableDesignAndProfileFixtures(t *testing.T) {
	s := newSolid()
	tab, err := s.OpenPath(filepath.Join("testdata", "r3", "plate-family.osd"))
	if err != nil || len(tab.Design.Configurations) != 3 {
		t.Fatalf("plate %v", err)
	}
	csv, err := s.DesignTableCSV()
	source, _ := os.ReadFile(filepath.Join("testdata", "r3", "plate-family.csv"))
	if err != nil || strings.ReplaceAll(string(source), "\r\n", "\n") != csv {
		t.Fatal("CSV does not match model")
	}
	for i, want := range []float64{(4800 - 100*math.Pi) * 12, (4800 - 144*math.Pi) * 24, (4800 - 225*math.Pi) * 6} {
		got := designEdit(t, s, cad.DesignChange{Action: "activate", ID: tab.Design.Configurations[i].ID})
		if math.Abs(got.Volume/want-1) > 0.002 {
			t.Fatalf("row %d mesh %g != %g", i, got.Volume, want)
		}
		if os.Getenv("OPEN_SOLID_OCCT_WORKER") != "" {
			report, err := s.InspectExact()
			if err != nil {
				t.Fatal(err)
			}
			checkExactVolume(t, report.Model, want)
		}
	}
	open, err := s.OpenPath(filepath.Join("testdata", "r4", "loose-end.osd"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.CheckSketchProfile(open.Sketches[0].ID)
	if err != nil || r.WarningCount != 3 || !r.Extrudable || r.HoleCount != 0 {
		t.Fatalf("loose line %+v %v", r, err)
	}
}

func TestConfigurationPreviewDoesNotCommit(t *testing.T) {
	s := newSolid()
	_, fid := buildPlateInActivePart(t, s, 10)
	key := fid + ".depth"
	// Keep a redo entry across both successful trials and failures.
	designEdit(t, s, cad.DesignChange{Action: "create", Name: "新配置"})
	start := s.Undo()
	tab := s.ws.activeTab()
	raw, _ := tab.partDoc.Marshal()
	doc, build, undo, redo := tab.partDoc, tab.partBuild, len(tab.undo), len(tab.redo)
	dirty, bodyRev, sketchRev := tab.dirty, tab.bodyRev, tab.sketchRev
	notifications := 0
	s.setChangeObserver(func(Snapshot) { notifications++ })
	check := func() {
		t.Helper()
		now, _ := tab.partDoc.Marshal()
		if tab.partDoc != doc || tab.partBuild != build || !bytes.Equal(raw, now) || len(tab.undo) != undo || len(tab.redo) != redo || tab.rev != start.Revision || tab.dirty != dirty || tab.bodyRev != bodyRev || tab.sketchRev != sketchRev || notifications != 0 || len(s.rebuilds) != 0 {
			t.Fatalf("trial altered active document or history (%d notifications)", notifications)
		}
	}
	change := cad.DesignChange{Action: "create", Name: "加厚", Variables: map[string]string{"h": "5mm"}, Parameters: map[string]string{key: "3*h"}}
	want := start.reportedVolume() * 1.5
	got, err := s.PreviewConfiguration(change, start.DocID, start.Revision)
	if err != nil || got.DocID != start.DocID || got.Revision != start.Revision || got.ConfigurationCount != 2 || got.Name != "加厚" || got.BodyCount != 1 || math.Abs(got.Volume-want) > 1e-6 || math.Abs(got.DeltaVolume-want/3) > 1e-6 || len(got.Variables) != 1 || got.Variables[0].Value != 5 || got.Source == "" {
		t.Fatalf("preview %+v, %v", got, err)
	}
	found := false
	for _, p := range got.Parameters {
		if p.Key == key && p.Value == 15 && p.Driven && p.Expression == "3*h" {
			found = true
		}
	}
	if !found {
		t.Fatal(got.Parameters)
	}
	check()
	// An inactive CSV row must pass the same rebuild as in Configure.
	head := "name,active,var:h,param:" + key + ",suppress:" + fid + "\n"
	data := head + "基准,false,10,h,false\n加厚,true,5,3*h,false\n"
	csv, err := s.PreviewConfiguration(cad.DesignChange{Action: "import_csv", CSV: data}, start.DocID, start.Revision)
	if err != nil || csv.Name != "加厚" || csv.Volume != got.Volume || csv.ConfigurationCount != 2 {
		t.Fatal(csv, err)
	}
	check()
	for _, bad := range []cad.DesignChange{
		{Action: "import_csv", CSV: strings.Replace(data, "10,h", "10,h/0", 1)},
		{Action: "set", Parameters: map[string]string{key: "h+"}},
		{Action: "set", Parameters: map[string]string{key: "-1"}},
		{Action: "delete", ID: "default"},
	} {
		if _, err := s.PreviewConfiguration(bad, start.DocID, start.Revision); err == nil {
			t.Fatal("accepted", bad)
		}
		check()
	}
	for _, bad := range []struct {
		id       string
		revision int
	}{{"other", tab.rev}, {tab.id, tab.rev + 1}, {tab.id, -1}} {
		if _, err := s.PreviewConfiguration(change, bad.id, bad.revision); err == nil {
			t.Fatal("unguarded preview", bad)
		}
	}
	tab.edit3DID = "editing"
	if _, err := s.PreviewConfiguration(change, tab.id, tab.rev); err == nil {
		t.Fatal("preview in 3D sketch")
	}
	if _, err := s.Configure(change, tab.id, tab.rev); err == nil {
		t.Fatal("commit in 3D sketch")
	}
	tab.edit3DID = ""
	check()
	actual := designEdit(t, s, change)
	if math.Abs(actual.reportedVolume()-got.Volume) > 1e-6 || len(tab.undo) != undo+1 || len(tab.redo) != 0 || actual.Revision != start.Revision+1 {
		t.Fatal("commit differs from trial")
	}
	if s.Undo().Design.ActiveID != start.Design.ActiveID {
		t.Fatal("preview created extra history")
	}
}

func TestConfigurationPreviewStaleAndCancelled(t *testing.T) {
	for _, mode := range []string{"cancel", "switch", "replace"} {
		t.Run(mode, func(t *testing.T) {
			s := newSolid()
			_, id := buildPlateInActivePart(t, s, 10)
			tab := s.ws.activeTab()
			start := s.State()
			change := cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".depth": "20"}}
			entered, release := make(chan struct{}), make(chan struct{})
			s.activatePart = func(ctx context.Context, _ *cad.Document, _, _ *cad.BuildResult) error {
				close(entered)
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			done := make(chan error, 1)
			go func() { _, err := s.PreviewConfiguration(change, start.DocID, start.Revision); done <- err }()
			select {
			case <-entered:
			case err := <-done:
				t.Fatal("preview did not enter kernel", err)
			case <-time.After(10 * time.Second):
				t.Fatal("preview timeout")
			}
			if _, err := s.Configure(change, start.DocID, start.Revision); err == nil {
				t.Fatal("parallel commit accepted")
			}
			fragment := "过期"
			want := start
			switch mode {
			case "switch":
				if next, err := s.NewDoc("part"); err != nil || next.DocID == start.DocID {
					t.Fatal("failed to switch tabs", err)
				}
			case "replace":
				want = s.New()
			default:
				if s.CancelRebuild(start.DocID, start.Revision+1) || !s.CancelRebuild(start.DocID, start.Revision) {
					t.Fatal("wrong cancel guard")
				}
				fragment = "取消"
			}
			close(release)
			if err := <-done; err == nil || !strings.Contains(err.Error(), fragment) {
				t.Fatal(err)
			}
			if len(s.rebuilds) != 0 || tab.rev != want.Revision || math.Abs(tab.partBuild.ReportedVolume()-want.reportedVolume()) > 1e-6 {
				t.Fatal("late preview mutated model")
			}
		})
	}
}
