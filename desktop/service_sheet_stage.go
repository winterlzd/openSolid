package main

import (
	"context"
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

type SheetStagePreview struct {
	Stage  *cad.SheetStage `json:"stage"`
	Bodies []BodyView      `json:"bodies"`
}

// Copy only the sheet definition under the workspace lock. Never attach
// provisional faces to the part build or let them become sketch supports.
func (s *Solid) sheetStage(ctx context.Context, in cad.SheetStageInput, target exportTarget) (*cad.SheetStage, *cad.Mesh, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	stock, err := s.sheetStock(target)
	if err != nil {
		return nil, nil, err
	}
	stage, m, err := stock.BendStage(in)
	if err != nil {
		return nil, nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, nil, err
	}
	return stage, m, nil
}

// PreviewSheetStage opens selected bends in a copy of the current part.
// The identifiers are one-based bend-table rows, local to this revision.
func (s *Solid) PreviewSheetStage(ctx context.Context, in cad.SheetStageInput, docID string, revision int) (*SheetStagePreview, error) {
	if docID == "" || revision <= 0 {
		return nil, fmt.Errorf("请重新打开逐弯预览")
	}
	target := exportTarget{id: docID, rev: revision}
	stage, m, err := s.sheetStage(ctx, in, target)
	if err != nil {
		return nil, err
	}
	// Staging allows face/strip selection only. Do not send the second
	// copy of the edge chains or their persistent reference metadata.
	tess := m.BuildTessellation("body1")
	tess.EdgeGroups = nil
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The same lossless transport as viewport paging preserves triangle
	// order. Never cache transient meshes by the design's body revision.
	var packed []byte
	if tess.Triangles >= 512 {
		packed = exchange.ViewportTrianglesContext(ctx, tess)
		if len(packed) > 0 {
			tess.Positions, tess.Normals = []float64{}, []float64{}
		}
	}
	out := &SheetStagePreview{Stage: stage, Bodies: tessellationsToBodyViews([]*cad.Tessellation{tess})}
	out.Bodies[0].IndexedTriangles = packed
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return nil, err
	}
	if err := target.validate(t); err != nil {
		return nil, err
	}
	return out, ctx.Err()
}
