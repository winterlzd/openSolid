package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/studio"
)

// Render settings belong to the open tab. Editing a finish here does not
// change the part's engineering material, mass properties or undo stack.
type renderPanel struct {
	page, status *ui.Signal[string]
	setup        *ui.Signal[*renderSetup]
}

type renderSetup struct {
	options        studio.Options
	format, target *ui.Signal[string]
	width, height  *ui.Signal[float64]
	samples        *ui.Signal[string]
	finishes       map[string]*cad.MaterialSpec
}

func defaultRenderSetup() *renderSetup {
	o := studio.DefaultOptions()
	o.View = "current"
	return &renderSetup{options: o, format: ui.NewSignal("png"), target: ui.NewSignal(""),
		width: ui.NewSignal(float64(o.Width)), height: ui.NewSignal(float64(o.Height)), samples: ui.NewSignal(fmt.Sprint(o.Samples)), finishes: map[string]*cad.MaterialSpec{}}
}

func (s *nativeWorkspace) renderSettings(id string) *renderPanel {
	if s.studios[id] == nil {
		s.studios[id] = &renderPanel{page: ui.NewSignal("environment"), status: ui.NewSignal(""), setup: ui.NewSignal(defaultRenderSetup())}
	}
	return s.studios[id]
}

func (s *nativeWorkspace) renderCommand(action string) {
	st := s.state.Peek()
	if st.DocID == "" || st.DocType == "drawing" || st.Disabled["render:"+action] != "" {
		return
	}
	p := s.renderSettings(st.DocID)
	if st.Tab != "render" {
		s.send("tab", "render", nil)
	}
	switch action {
	case "start", "capture":
		if !s.renderBusy.Peek() {
			s.send("renderCamera", action, nil)
		}
	case "reset":
		p.setup.Set(defaultRenderSetup())
		p.status.Set(tr("已恢复默认渲染设置"))
	default:
		p.page.Set(action)
	}
}

type renderCameraMessage struct {
	Action, DocID string
	Revision      int
	Camera        studio.Camera
	Colors        map[string]string
}

func (a *renderSetup) snapshot(shot renderCameraMessage) renderRequest {
	o := a.options
	o.Width, o.Height = int(a.width.Peek()), int(a.height.Peek())
	fmt.Sscan(a.samples.Peek(), &o.Samples)
	if o.View == "current" {
		o.Camera = &shot.Camera
	}
	if o.View == "saved" {
		o.View = "current"
	}
	o.Appearances = map[string]cad.MaterialSpec{}
	for id, m := range a.finishes {
		o.Appearances[id] = *m
	}
	return renderRequest{DocID: shot.DocID, Revision: shot.Revision, Colors: shot.Colors, Options: o}
}

func (s *nativeWorkspace) handleCamera(svc *Solid, shot renderCameraMessage) {
	st := s.state.Peek()
	p := s.studios[shot.DocID]
	if p == nil || st.DocID != shot.DocID || s.renderBusy.Peek() {
		return
	}
	if st.Revision != shot.Revision {
		p.status.Set(tr("视图已改变，请重试"))
		return
	}
	a := p.setup.Peek()
	if shot.Action == "capture" {
		updated := *a
		updated.options.Camera = &shot.Camera
		updated.options.View = "saved"
		p.setup.Set(&updated)
		p.status.Set(tr("已保存当前视角"))
		return
	}
	if shot.Action != "start" || st.Disabled["render:start"] != "" {
		return
	}
	req := a.snapshot(shot)
	if err := req.Options.Validate(); err != nil {
		p.status.Set(err.Error())
		return
	}
	format := a.format.Peek()
	if format != "png" && req.Options.Background == "transparent" {
		p.status.Set(tr("透明背景需要 PNG 格式"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.renderCancel = cancel
	s.renderBusy.Set(true)
	p.status.Set("")
	w := s.window
	go func() {
		defer cancel()
		path, err := svc.saveRender(ctx, w, st.Title, format, req)
		w.Update(func() {
			s.renderCancel = nil
			s.renderBusy.Set(false)
			switch {
			case errors.Is(err, context.Canceled):
				p.status.Set(tr("渲染已取消"))
			case err != nil:
				p.status.Set(err.Error())
			case path != "":
				p.status.Set(tr("已保存 · ") + path)
			}
		})
	}()
}

func (s *Solid) saveRender(ctx context.Context, w *mygo.Window, title, format string, req renderRequest) (string, error) {
	save := saveDialogFunc
	if s.saveDialog != nil {
		save = s.saveDialog
	}
	name := strings.TrimPrefix(filepath.Base(title), "*")
	name = strings.TrimSuffix(name, filepath.Ext(name))
	filter := mygo.FileFilter{Name: tr("PNG 图片"), Extensions: []string{"png"}}
	if format == "jpg" {
		filter = mygo.FileFilter{Name: tr("JPEG 图片"), Extensions: []string{"jpg", "jpeg"}}
	}
	path, err := save(mygo.SaveDialogOptions{Parent: w, Title: tr("渲染到图片"), ButtonLabel: tr("开始渲染"), DefaultPath: name + "-渲染." + format, Filters: []mygo.FileFilter{filter}, CreateDirectories: true})
	if err != nil || path == "" {
		return "", err
	}
	if filepath.Ext(path) == "" {
		path += "." + format
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	return path, s.renderImage(ctx, path, req)
}

func (s *nativeWorkspace) chooseStudioImage(p *renderPanel, dest *ui.Signal[string], hdr bool) {
	w := s.window
	ext := []string{"png", "jpg", "jpeg"}
	title := tr("选择背板图片")
	if hdr {
		ext = append(ext, "hdr")
		title = tr("选择全景环境图")
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: title, Filters: []mygo.FileFilter{{Name: tr("图片"), Extensions: ext}}})
		w.Update(func() {
			if err != nil {
				p.status.Set(err.Error())
				return
			}
			if len(paths) > 0 {
				dest.Set(paths[0])
				p.status.Set("")
			}
		})
	}()
}
