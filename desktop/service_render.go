package main

import (
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/studio"
)

type renderRequest struct {
	DocID    string
	Revision int
	Colors   map[string]string
	Options  studio.Options
}

func (req renderRequest) check(t *docTab) error {
	if t.id == "" || t.id != req.DocID || t.rev != req.Revision {
		return fmt.Errorf("渲染文档或修订号已改变，请重新开始渲染")
	}
	if t.editID != "" || t.edit3DID != "" || t.asmDrag != nil {
		return fmt.Errorf("请先完成当前编辑")
	}
	return nil
}

// Capture only the render buffers and display transforms. No CAD lock is held
// while building acceleration structures, reading maps or tracing pixels.
func (s *Solid) renderObjects(req renderRequest) ([]studio.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	if err := req.check(t); err != nil {
		return nil, err
	}
	var objects []studio.Object
	geometry := map[*cad.Tessellation]*cad.Tessellation{}
	add := func(id string, tess *cad.Tessellation, pose cad.Pose, mat cad.MaterialSpec, useFaceColors bool) {
		if tess == nil || len(tess.Positions) == 0 || req.Options.Only != "" && req.Options.Only != id {
			return
		}
		g := geometry[tess]
		if g == nil {
			g = &cad.Tessellation{Positions: slices.Clone(tess.Positions), Normals: slices.Clone(tess.Normals)}
			for _, face := range tess.FaceGroups {
				if face.Color != "" {
					g.FaceGroups = append(g.FaceGroups, face)
				}
			}
			geometry[tess] = g
		}
		if color := req.Colors[id]; color != "" {
			mat.Color = color
			useFaceColors = false
		}
		objects = append(objects, studio.Object{ID: id, Geometry: g, Pose: pose, Material: mat, UseFaceColors: useFaceColors})
	}
	switch t.kind {
	case DocKindPart:
		if t.partBuild == nil {
			return nil, fmt.Errorf("请先重建零件")
		}
		for i, body := range t.partBuild.Bodies {
			var tess *cad.Tessellation
			if i < len(t.partBuild.BodyTess) {
				tess = t.partBuild.BodyTess[i]
			}
			if tess == nil && body != nil {
				tess = body.BuildTessellation(fmt.Sprintf("body%d", i+1))
			}
			if tess == nil || t.hiddenIDs["body:"+tess.BodyID] {
				continue
			}
			mat, _ := t.partDoc.MaterialForBody(tess.BodyID)
			add(tess.BodyID, tess, cad.Pose{}, mat, mat.ID == "")
		}
		for _, surface := range t.partBuild.Surfaces {
			if _, hidden := surfaceIdentity(t.partDoc, surface.ID); hidden || surface.ConsumedBy != "" {
				continue
			}
			tess := t.partBuild.SurfaceDisplay(surface.ID)
			if tess != nil {
				add(tess.BodyID, tess, cad.Pose{}, cad.MaterialSpec{Color: "#7bb7bd"}, true)
			}
		}
	case DocKindAssembly:
		// Reuse the viewport's resolved leaf poses, including exploded views,
		// nested assemblies and patterned instances. Omit its paged mesh data.
		view := s.assemblySnapshotLocked(t, true).Assembly
		byID := make(map[string]*ComponentView)
		for i := range view.Components {
			c := &view.Components[i]
			byID[c.ID] = c
		}
		for i := range view.Leaves {
			c := &view.Leaves[i]
			byID[c.ID] = c
		}
		for _, rc := range t.asmBuild.Components {
			if rc == nil || rc.Comp == nil {
				continue
			}
			c := byID[rc.Comp.ID]
			if c == nil || c.Hidden || c.Suppressed {
				continue
			}
			if root := byID[c.OwnerID]; root != nil && (root.Hidden || root.Suppressed) {
				continue
			}
			for i, tess := range rc.LocalTess {
				mat, _ := rc.BodyFinish(i)
				if c.Finish != nil {
					mat = *c.Finish
				}
				if !c.DefaultColor || mat.Color == "" {
					mat.Color = c.Color
				}
				if c.Transparent {
					mat.Opacity = .35
				}
				add(c.ID, tess, c.DisplayPose, mat, c.DefaultColor && mat.ID == "")
			}
		}
	default:
		return nil, fmt.Errorf("请先打开零件或装配体")
	}
	return objects, nil
}

func (s *Solid) renderImage(parent context.Context, path string, req renderRequest) error {
	if !s.renderLock.TryLock() {
		return fmt.Errorf("已有图片正在渲染")
	}
	defer s.renderLock.Unlock()
	o := req.Options
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		return fmt.Errorf("请选择 PNG 或 JPEG 图片文件名")
	}
	if ext != ".png" && o.Background == "transparent" {
		return fmt.Errorf("透明背景需要 PNG 格式")
	}
	if err := o.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	job := s.startProgress("渲染图片", "正在准备场景…")
	defer job.finish()
	job.allowCancel(cancel)
	objects, err := s.renderObjects(req)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	img, err := studio.Render(ctx, objects, o, func(percent int) {
		job.item(fmt.Sprintf(tr("正在渲染 %d × %d · %d%%"), o.Width, o.Height, percent), percent, 100)
	})
	if err != nil {
		return err
	}
	job.stage("正在写入图片…")
	return s.writeRender(ctx, path, req, img)
}

func (s *Solid) writeRender(ctx context.Context, path string, req renderRequest, img *image.NRGBA) error {
	return stageFile(path, func(f *os.File) error {
		if strings.EqualFold(filepath.Ext(path), ".png") {
			return png.Encode(f, img)
		}
		return jpeg.Encode(f, img, &jpeg.Options{Quality: req.Options.Quality})
	}, func(temp, dst string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := req.check(s.ws.activeTab()); err != nil {
			return err
		}
		return os.Rename(temp, dst)
	})
}
