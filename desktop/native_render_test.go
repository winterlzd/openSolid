package main

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/studio"
)

func TestNativeRenderPanel(t *testing.T) {
	s := newWorkspace()
	var sent string
	s.emit = func(raw string) { sent = raw }
	st := workspaceState{DocID: "p1", DocType: "part", Revision: 7, Title: "底板", Tab: "render", Manager: "tree", RenderItems: []treeItem{{ID: "body1", Label: "底板实体"}}, Tabs: []treeItem{{ID: "p1", Label: "底板", Selected: true}}}
	s.publish(st)
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"render": "渲染"}, Groups: map[string][]commandGroup{"render": {{Items: commands("render:camera", "相机", "render:output", "输出设置", "render:reset", "重置设置")}}}})
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	p := s.studios["p1"]
	for _, page := range []string{"environment", "library", "material", "light", "floor", "camera", "lens", "filter", "model", "output"} {
		s.run("render:" + page)
		tt.Frame()
		if p.page.Peek() != page || sent != "" {
			t.Fatalf("%s triggered %q", page, sent)
		}
		start, ok := tt.Find("开始渲染")
		if !ok || start.Y+start.H > 640 || start.X+start.W > 1020 {
			t.Fatal(page, start, tt.Texts())
		}
	}
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	click("4K")
	click("交换宽高")
	click("相机")
	click("保存当前视角")
	if !strings.Contains(sent, `"id":"capture"`) {
		t.Fatal(sent)
	}
	shot := renderCameraMessage{DocID: "p1", Revision: 7, Camera: studio.Camera{Target: cad.V3(4, 5, 6), Distance: 150}, Action: "capture"}
	s.handleCamera(nil, shot)
	tt.Frame()
	shot.Camera.Distance = 200
	req := p.setup.Peek().snapshot(shot)
	if req.Options.Camera.Distance != 150 || req.Options.Width != 2160 || req.Options.Height != 3840 {
		t.Fatal(req.Options)
	}
	click("开始渲染")
	if !strings.Contains(sent, `"kind":"renderCamera"`) || !strings.Contains(sent, `"id":"start"`) {
		t.Fatal(sent)
	}
	click("重置设置")
	if p.setup.Peek().snapshot(shot).Options.Camera.Distance != 200 {
		t.Fatal("reset kept saved camera")
	}
	s.publish(workspaceState{DocID: "a1", DocType: "assembly", Tab: "render", Tabs: []treeItem{{ID: "p1"}, {ID: "a1"}}})
	tt.Frame()
	if s.studios["a1"] == p || s.studios["p1"] != p {
		t.Fatal("settings shared or lost")
	}
	s.publish(workspaceState{DocType: "home"})
	tt.Frame()
	if len(s.studios) != 0 {
		t.Fatal("closed tabs retained")
	}
}

func TestNativeRenderSave(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 10)
	part := s.State()
	setup := defaultRenderSetup()
	setup.width.Set(128)
	setup.height.Set(96)
	setup.finishes[""] = &cad.MaterialSpec{ID: "test", Color: "#ed2200", Roughness: .7}
	shot := renderCameraMessage{DocID: part.DocID, Revision: part.Revision, Camera: studio.Camera{Target: cad.V3(0, 0, 5), Distance: 130}}
	req := setup.snapshot(shot)
	setup.finishes[""].Color = "#00ee11"
	path := filepath.Join(t.TempDir(), "output.png")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s.saveDialog = func(opt mygo.SaveDialogOptions) (string, error) {
		if opt.DefaultPath != "底板-渲染.png" {
			t.Fatal(opt.DefaultPath)
		}
		return "", nil
	}
	if file, err := s.saveRender(t.Context(), nil, "底板.osd", "png", req); err != nil || file != "" {
		t.Fatal(file, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.renderImage(ctx, path, req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "original" {
		t.Fatal("cancellation changed destination")
	}
	s.saveDialog = func(mygo.SaveDialogOptions) (string, error) { return strings.TrimSuffix(path, ".png"), nil }
	if file, err := s.saveRender(t.Context(), nil, "底板.osd", "png", req); err != nil || file != path {
		t.Fatal(file, err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	r, g, _, _ := img.At(38, 48).RGBA()
	if r < 2*g {
		t.Fatal("image did not retain captured appearance", r, g)
	}
	s.SetVisible("body", part.Bodies[0].ID, false)
	req.Revision = s.State().Revision
	if items, err := s.renderObjects(req); err != nil || len(items) != 0 {
		t.Fatal("hidden body rendered", err)
	}
}

func TestRenderRejectsChangedDocument(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 10)
	part := s.State()
	o := studio.DefaultOptions()
	o.Width, o.Height, o.Samples = 96, 64, 1
	req := renderRequest{DocID: part.DocID, Revision: part.Revision, Options: o}
	objects, err := s.renderObjects(req)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "previous.png")
	if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	img, err := studio.Render(t.Context(), objects, o, func(progress int) {
		if progress == 50 {
			s.SetVisible("body", part.Bodies[0].ID, false)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.writeRender(t.Context(), path, req, img); err == nil || !strings.Contains(err.Error(), "修订号") {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "previous" {
		t.Fatal("stale render replaced destination", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatal("left temporary output", entries, err)
	}
}
