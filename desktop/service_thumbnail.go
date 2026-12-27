package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"slices"
	"strconv"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const thumbWidth, thumbHeight = 192, 120

// DocumentThumbnail renders a revision of an already open tab. Never switch
// documents, rebuild, read a referenced file or ask a worker to make a preview.
// An empty string asks the picker to keep its document icon.
func (s *Solid) DocumentThumbnail(docID string, revision int) (string, error) {
	s.mu.Lock()
	t := s.ws.findTab(docID)
	if t == nil || t.rev != revision {
		s.mu.Unlock()
		return "", fmt.Errorf("文档已关闭或发生更改")
	}
	meshes, drawing := tabGeometry(t)
	s.mu.Unlock()

	var img *image.RGBA
	switch {
	case drawing != nil:
		img = renderDrawingSoftware(drawing, thumbWidth, thumbHeight)
	case len(meshes) > 0:
		img = image.NewRGBA(image.Rect(0, 0, thumbWidth, thumbHeight))
		fillStudioGradient(img, img.Bounds())
		render3DViewport(img, img.Bounds(), meshes, "iso", false, cad.Vec3{}, cad.Vec3{})
	default:
		return "", nil
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

// Under the document lock, copy only bounded, already built display data.
// Always show a complete model or the icon. A truncated view could hide parts.
func tabGeometry(t *docTab) ([]snapMesh, *cad.DrawingBuildResult) {
	if t.kind == DocKindDrawing {
		return nil, thumbnailDrawing(t.drwBuild)
	}
	if t.isolation != nil {
		return nil, nil
	}
	var meshes []snapMesh
	triangles, vertices := 120000, 140000
	add := func(m *cad.Mesh, mat cad.MaterialSpec, override string) bool {
		if m == nil || len(m.Tris) == 0 {
			return true
		}
		triangles -= len(m.Tris)
		vertices -= len(m.Verts)
		if triangles < 0 || vertices < 0 || len(meshes) >= 1024 {
			return false
		}
		item := snapshotMesh(m, [3]float64{0.62, 0.72, 0.82}, mat, override)
		item.noEdges = true
		meshes = append(meshes, item)
		return true
	}
	switch {
	case t.kind == DocKindPart && t.partBuild != nil && !t.partBuild.Retained:
		for i, m := range t.partBuild.Bodies {
			id := "body" + strconv.Itoa(i+1)
			if t.hiddenIDs["body:"+id] {
				continue
			}
			mat, _ := t.partDoc.MaterialForBody(id)
			if !add(m, mat, "") {
				return nil, nil
			}
		}
		for _, s := range t.partBuild.Surfaces {
			if _, hidden := surfaceIdentity(t.partDoc, s.ID); hidden || s.ConsumedBy != "" {
				continue
			}
			if !add(t.partBuild.Effects[s.ID], cad.MaterialSpec{}, "#7bb7bd") {
				return nil, nil
			}
		}
	case t.kind == DocKindAssembly && t.asmBuild != nil:
		for _, c := range t.asmBuild.Components {
			if c == nil || c.Comp == nil || c.Comp.Hidden || c.Comp.Suppressed {
				continue
			}
			if root := t.asmBuild.ByID[c.OwnerID]; root != nil && root.Comp != nil && (root.Comp.Hidden || root.Comp.Suppressed) {
				continue
			}
			instance, assigned := cad.ExactMaterial(c.Comp.Material)
			for i, m := range c.WorldMeshes {
				mat := instance
				if !assigned {
					mat, _ = c.BodyFinish(i)
				}
				if !add(m, mat, c.Comp.Color) {
					return nil, nil
				}
			}
		}
	}
	return meshes, nil
}

func thumbnailDrawing(d *cad.DrawingBuildResult) *cad.DrawingBuildResult {
	if d == nil || len(d.Views) > 256 || !(d.SheetWidth > 0 && d.SheetHeight > 0) {
		return nil
	}
	// Reject outliers before the software line rasterizer. Keep line work
	// bounded even if an imported view is far beyond the sheet border.
	span := math.Max(d.SheetWidth, d.SheetHeight)
	if span < 1e-5 || span > 1e7 {
		return nil
	}
	inside := func(p cad.Vec2) bool { return math.Abs(p.X) <= 2*span && math.Abs(p.Y) <= 2*span }
	out := &cad.DrawingBuildResult{SheetWidth: d.SheetWidth, SheetHeight: d.SheetHeight, Views: map[string]*cad.ProjectedViewResult{}}
	lines := 0
	for id, v := range d.Views {
		if v == nil {
			continue
		}
		for _, set := range [][]cad.Line2D{v.VisibleLines, v.HiddenLines, v.HatchLines} {
			lines += len(set)
			if lines > 16000 {
				return nil
			}
			for _, line := range set {
				if !inside(line.A) || !inside(line.B) {
					return nil
				}
			}
		}
		out.Views[id] = &cad.ProjectedViewResult{VisibleLines: slices.Clone(v.VisibleLines), HiddenLines: slices.Clone(v.HiddenLines), HatchLines: slices.Clone(v.HatchLines)}
	}
	if lines == 0 {
		return nil
	}
	return out
}
