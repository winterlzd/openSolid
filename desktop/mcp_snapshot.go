package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

type snapshotRequest struct {
	SideView   string
	View       string
	Width      int
	Height     int
	Format     string
	Quality    int
	KeepCamera bool
	Source     string
	HasNormal  bool
	Normal     cad.Vec3
	HasOrigin  bool
	Origin     cad.Vec3
}

type liveCaptureResult struct {
	DataURL  string `json:"dataUrl"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	MimeType string `json:"mimeType"`
	Renderer string `json:"renderer"`
	View     string `json:"view"`
	Error    string `json:"error"`
}

func normalizeSnapshotRequest(args mcpInspectArgs) (snapshotRequest, error) {
	view := strings.ToLower(strings.TrimSpace(args.View))
	if view == "" {
		view = "iso"
	}
	switch view {
	case "iso", "isometric":
		view = "iso"
	case "current", "front", "back", "top", "bottom", "right", "left", "trimetric", "multi", "quad", "section":
		if view == "quad" {
			view = "multi"
		}
	default:
		return snapshotRequest{}, mcp.InvalidParamsError("unknown snapshot view %q (valid: iso, current, front, back, top, bottom, right, left, trimetric, multi, section)", view)
	}

	w, h := args.Width, args.Height
	if view == "multi" {
		if w <= 0 {
			w = 800
		}
		if h <= 0 {
			h = 600
		}
	} else {
		if w <= 0 {
			w = 640
		}
		if h <= 0 {
			h = 480
		}
	}
	w = max(160, min(w, 1280))
	h = max(120, min(h, 1280))

	format := strings.ToLower(strings.TrimSpace(args.Format))
	if format == "" || format == "jpg" {
		format = "jpeg"
	}
	switch format {
	case "jpeg", "png", "webp":
	default:
		return snapshotRequest{}, mcp.InvalidParamsError("unknown snapshot format %q (valid: jpeg, png, webp)", format)
	}

	quality := args.Quality
	if quality <= 0 {
		quality = 80
	}
	quality = max(30, min(quality, 95))

	source := strings.ToLower(strings.TrimSpace(args.Source))
	if source == "" {
		source = "auto"
	}
	switch source {
	case "auto", "live", "software":
	default:
		return snapshotRequest{}, mcp.InvalidParamsError("unknown snapshot source %q (valid: auto, live, software)", source)
	}

	req := snapshotRequest{
		View:       view,
		Width:      w,
		Height:     h,
		Format:     format,
		Quality:    quality,
		KeepCamera: args.KeepCamera,
		Source:     source,
	}
	if len(args.Normal) == 3 {
		n := parseVec3(args.Normal).Unit()
		if n.Len() > 0.5 {
			req.HasNormal = true
			req.Normal = n
		}
	}
	if len(args.Origin) == 3 {
		req.HasOrigin = true
		req.Origin = parseVec3(args.Origin)
	}
	return req, nil
}

func (a *mcpAdapter) handleInspectSnapshot(ctx context.Context, args mcpInspectArgs) (*mcp.ToolResult, error) {
	req, err := normalizeSnapshotRequest(args)
	if err != nil {
		return nil, err
	}
	includeMeta := true
	if args.IncludeMeta != nil {
		includeMeta = *args.IncludeMeta
	}

	// Capture compact document metadata under lock (never hold lock during page eval).
	a.svc.mu.Lock()
	req.SideView = strings.ToLower(a.svc.ws.sidePlane())
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return conflict, nil
	}
	docID := t.id
	docType := string(t.kind)
	rev := t.rev
	guard := mcpRevisionGuard{DocID: docID, IfRevision: &rev}
	var bodyCount int
	var vol float64
	var bounds *mcpBounds
	switch {
	case includeMeta && t.kind == DocKindPart && t.partBuild != nil:
		bodyCount = len(t.partBuild.Bodies)
		vol = round4(t.partBuild.ReportedVolume())
		bounds = computeBodiesBounds(t.partBuild.Bodies)
	case includeMeta && t.kind == DocKindAssembly && t.asmBuild != nil:
		bodyCount = assemblyActiveCount(t.asmBuild)
		vol = round4(assemblyTotalVolume(t.asmBuild))
		bounds = computeAssemblyBounds(t.asmBuild)
	}
	a.svc.mu.Unlock()

	var (
		mimeType string
		rawBytes []byte
		outW     = req.Width
		outH     = req.Height
		renderer string
		viewUsed = req.View
	)

	// 1. Try live WebGL / SVG viewport capture if GUI window is attached (except section or forced software).
	if req.Source != "software" && req.View != "section" {
		live, ok := a.captureLiveViewport(ctx, req, docID, rev)
		// Eval runs unlocked. Never label a newer material or a different
		// document with the revision captured before the GUI round trip.
		a.svc.mu.Lock()
		conflict := guard.conflictLocked(a.svc.ws.activeTab())
		a.svc.mu.Unlock()
		if conflict != nil {
			return conflict, nil
		}
		if ok {
			mimeType = live.MimeType
			rawBytes = live.Raw
			if live.Width > 0 {
				outW = live.Width
			}
			if live.Height > 0 {
				outH = live.Height
			}
			renderer = live.Renderer
			if live.View != "" {
				viewUsed = live.View
			}
		} else if req.Source == "live" {
			return mcp.ErrorResult("live GUI viewport capture unavailable (headless or viewport not ready)"), nil
		}
	}

	// 2. Fallback (or forced software / section view): fast pure-Go CAD rasterizer.
	if len(rawBytes) == 0 {
		var failure *mcp.ToolResult
		mimeType, rawBytes, renderer, failure = a.renderSoftwareSnapshot(req, guard)
		if failure != nil {
			return failure, nil
		}
	}

	b64 := base64.StdEncoding.EncodeToString(rawBytes)
	var meta map[string]any
	if includeMeta {
		meta = map[string]any{
			"docId":     docID,
			"docType":   docType,
			"revision":  rev,
			"view":      viewUsed,
			"width":     outW,
			"height":    outH,
			"mimeType":  mimeType,
			"bytes":     len(rawBytes),
			"renderer":  renderer,
			"bodyCount": bodyCount,
		}
		if viewUsed == "multi" {
			meta["sideView"] = req.SideView
		}
		if vol > 0 {
			meta["volume"] = vol
		}
		if bounds != nil {
			meta["bounds"] = bounds
		}
	}
	return mcp.ImageResult(mimeType, b64, meta), nil
}

type decodedLiveCapture struct {
	Raw      []byte
	MimeType string
	Width    int
	Height   int
	Renderer string
	View     string
}

func (a *mcpAdapter) captureLiveViewport(ctx context.Context, req snapshotRequest, expectedDocID string, expectedRev int) (decodedLiveCapture, bool) {
	appReg.mu.Lock()
	attached := appReg.svc == a.svc && len(appReg.windows) > 0
	appReg.mu.Unlock()
	if !attached {
		return decodedLiveCapture{}, false
	}
	w := activeWindow()
	if w == nil {
		return decodedLiveCapture{}, false
	}

	optsJSON, err := json.Marshal(map[string]any{
		"view":             req.View,
		"sideView":         req.SideView,
		"width":            req.Width,
		"height":           req.Height,
		"format":           req.Format,
		"quality":          float64(req.Quality) / 100.0,
		"keepCamera":       req.KeepCamera,
		"fit":              req.View != "current",
		"expectedDocId":    expectedDocID,
		"expectedRevision": expectedRev,
	})
	if err != nil {
		return decodedLiveCapture{}, false
	}

	evalCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	js := fmt.Sprintf(`(async () => {
		if (typeof window.__openSolidCapture !== "function") return null;
		try {
			return await window.__openSolidCapture(%s);
		} catch (e) {
			return { error: String(e) };
		}
	})()`, string(optsJSON))

	res, err := canvasPage(w).EvalContext(evalCtx, js)
	if err != nil || res == nil {
		return decodedLiveCapture{}, false
	}
	rawJSON, err := json.Marshal(res)
	if err != nil {
		return decodedLiveCapture{}, false
	}
	var capRes liveCaptureResult
	if err := json.Unmarshal(rawJSON, &capRes); err != nil || capRes.Error != "" || capRes.DataURL == "" {
		return decodedLiveCapture{}, false
	}

	mimeType, b64, ok := parseDataURL(capRes.DataURL)
	if !ok {
		return decodedLiveCapture{}, false
	}
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(decoded) < 128 {
		return decodedLiveCapture{}, false
	}
	if capRes.MimeType != "" {
		mimeType = capRes.MimeType
	}
	rend := capRes.Renderer
	if rend == "" {
		rend = "webgl"
	}
	return decodedLiveCapture{
		Raw:      decoded,
		MimeType: mimeType,
		Width:    capRes.Width,
		Height:   capRes.Height,
		Renderer: rend,
		View:     capRes.View,
	}, true
}

func parseDataURL(dataURL string) (mimeType, b64 string, ok bool) {
	if !strings.HasPrefix(dataURL, "data:") {
		return "", "", false
	}
	comma := strings.IndexByte(dataURL, ',')
	if comma <= 5 {
		return "", "", false
	}
	header := dataURL[5:comma]
	if !strings.HasSuffix(header, ";base64") {
		return "", "", false
	}
	mimeType = strings.TrimSuffix(header, ";base64")
	b64 = dataURL[comma+1:]
	return mimeType, b64, mimeType != "" && b64 != ""
}

func computeAssemblyBounds(ab *cad.AssemblyBuildResult) *mcpBounds {
	if ab == nil || len(ab.Components) == 0 {
		return nil
	}
	var mn, mx cad.Vec3
	has := false
	for _, c := range ab.Components {
		if c == nil || len(c.WorldMeshes) == 0 {
			continue
		}
		b := computeBodiesBounds(c.WorldMeshes)
		if b == nil {
			continue
		}
		bMin := cad.V3(b.Min[0], b.Min[1], b.Min[2])
		bMax := cad.V3(b.Max[0], b.Max[1], b.Max[2])
		if !has {
			mn, mx = bMin, bMax
			has = true
		} else {
			mn = cad.V3(math.Min(mn.X, bMin.X), math.Min(mn.Y, bMin.Y), math.Min(mn.Z, bMin.Z))
			mx = cad.V3(math.Max(mx.X, bMax.X), math.Max(mx.Y, bMax.Y), math.Max(mx.Z, bMax.Z))
		}
	}
	if !has {
		return nil
	}
	return &mcpBounds{Min: vec3Arr(mn), Max: vec3Arr(mx)}
}

// --- Pure-Go 3D/2D Software CAD Snapshot Renderer ---

type snapMesh struct {
	noEdges bool // Small document thumbnails omit the full adjacency map.
	mesh    *cad.Mesh
	edges   [][]cad.Vec3
	color   [3]float64
	finish  cad.MaterialSpec
}

// Copy just the two buffers used by software drawing. A full mesh clone
// would also duplicate the complete analytic support and lineage tables.
func snapshotMesh(m *cad.Mesh, fallback [3]float64, mat cad.MaterialSpec, override string) snapMesh {
	if rgb, ok := parseHexRGB(mat.Color); ok {
		fallback = rgb
	}
	if rgb, ok := parseHexRGB(override); ok {
		fallback = rgb
	}
	return snapMesh{mesh: &cad.Mesh{Verts: slices.Clone(m.Verts), Tris: slices.Clone(m.Tris)}, color: fallback, finish: mat}
}

func (a *mcpAdapter) renderSoftwareSnapshot(req snapshotRequest, guard mcpRevisionGuard) (mimeType string, raw []byte, renderer string, failure *mcp.ToolResult) {
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if conflict := guard.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return "", nil, "", conflict
	}

	var (
		kind   = t.kind
		meshes []snapMesh
		drw    *cad.DrawingBuildResult
	)

	switch kind {
	case DocKindPart:
		if t.partBuild != nil {
			baseCol := [3]float64{0.62, 0.72, 0.82}
			for i, m := range t.partBuild.Bodies {
				if m == nil || len(m.Tris) == 0 {
					continue
				}
				var edgePolys [][]cad.Vec3
				if i < len(t.partBuild.BodyTess) && t.partBuild.BodyTess[i] != nil {
					for _, eg := range t.partBuild.BodyTess[i].EdgeGroups {
						if len(eg.Points) >= 2 {
							edgePolys = append(edgePolys, append([]cad.Vec3(nil), eg.Points...))
						}
					}
				}
				mat, _ := t.partDoc.MaterialForBody(fmt.Sprintf("body%d", i+1))
				item := snapshotMesh(m, baseCol, mat, "")
				item.edges = edgePolys
				meshes = append(meshes, item)
			}
		}
	case DocKindAssembly:
		if t.asmBuild != nil {
			palette := [][3]float64{
				{0.62, 0.72, 0.82},
				{0.78, 0.67, 0.56},
				{0.58, 0.76, 0.66},
				{0.74, 0.64, 0.78},
				{0.80, 0.76, 0.54},
			}
			for idx, c := range t.asmBuild.Components {
				if c == nil || c.Comp == nil || c.Comp.Hidden || c.Comp.Suppressed || len(c.WorldMeshes) == 0 {
					continue
				}
				col := palette[idx%len(palette)]
				instance, assigned := cad.ExactMaterial(c.Comp.Material)
				for i, m := range c.WorldMeshes {
					if m != nil && len(m.Tris) > 0 {
						mat := instance
						if !assigned {
							mat, _ = c.BodyFinish(i)
						}
						if c.Comp.Transparent {
							mat.Opacity = 0.35
						}
						meshes = append(meshes, snapshotMesh(m, col, mat, c.Comp.Color))
					}
				}
			}
		}
	case DocKindDrawing:
		drw = t.drwBuild
	}
	a.svc.mu.Unlock()

	var img *image.RGBA
	if kind == DocKindDrawing {
		img = renderDrawingSoftware(drw, req.Width, req.Height)
		renderer = "software-2d"
	} else {
		img = render3DSoftware(meshes, req)
		renderer = "software-3d"
	}

	var buf bytes.Buffer
	switch req.Format {
	case "png":
		if err := png.Encode(&buf, img); err != nil {
			return "", nil, "", mcp.ErrorResult(err.Error())
		}
		mimeType = "image/png"
	default:
		// JPEG is default (and fallback for webp in pure-Go stdlib).
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: req.Quality}); err != nil {
			return "", nil, "", mcp.ErrorResult(err.Error())
		}
		mimeType = "image/jpeg"
	}
	return mimeType, buf.Bytes(), renderer, nil
}

func parseHexRGB(s string) ([3]float64, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return [3]float64{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return [3]float64{}, false
	}
	return [3]float64{
		float64((v>>16)&0xff) / 255.0,
		float64((v>>8)&0xff) / 255.0,
		float64(v&0xff) / 255.0,
	}, true
}

func snapViewBasis(view string) (right, up, viewDir cad.Vec3) {
	switch view {
	case "front":
		return cad.V3(1, 0, 0), cad.V3(0, 1, 0), cad.V3(0, 0, 1)
	case "back":
		return cad.V3(-1, 0, 0), cad.V3(0, 1, 0), cad.V3(0, 0, -1)
	case "top":
		return cad.V3(1, 0, 0), cad.V3(0, 0, -1), cad.V3(0, 1, 0)
	case "bottom":
		return cad.V3(1, 0, 0), cad.V3(0, 0, 1), cad.V3(0, -1, 0)
	case "right":
		return cad.V3(0, 0, -1), cad.V3(0, 1, 0), cad.V3(1, 0, 0)
	case "left":
		return cad.V3(0, 0, 1), cad.V3(0, 1, 0), cad.V3(-1, 0, 0)
	case "trimetric":
		vd := cad.V3(0.68, 0.45, 0.58).Unit()
		r := cad.V3(0, 1, 0).Cross(vd).Unit()
		u := vd.Cross(r).Unit()
		return r, u, vd
	default: // iso, current, section
		vd := cad.V3(1, 1, 1).Unit()
		r := cad.V3(0, 1, 0).Cross(vd).Unit()
		u := vd.Cross(r).Unit()
		return r, u, vd
	}
}

func render3DSoftware(meshes []snapMesh, req snapshotRequest) *image.RGBA {
	// Composite the nearest transparent surface over the opaque pass.
	// Keep depth testing independent of part order and triangle winding.
	slices.SortStableFunc(meshes, func(a, b snapMesh) int {
		transparent := func(m snapMesh) int {
			if m.finish.Opacity > 0 && m.finish.Opacity < 1 {
				return 1
			}
			return 0
		}
		return transparent(a) - transparent(b)
	})
	img := image.NewRGBA(image.Rect(0, 0, req.Width, req.Height))
	fillStudioGradient(img, image.Rect(0, 0, req.Width, req.Height))

	dimLabel := formatSnapshotDimensions(meshes)

	if req.View == "multi" {
		side := req.SideView
		if side == "" {
			side = "right"
		}
		hw := req.Width / 2
		hh := req.Height / 2
		quads := []struct {
			rect  image.Rectangle
			view  string
			label string
		}{
			{image.Rect(0, 0, hw, hh), "iso", "ISO"},
			{image.Rect(hw, 0, req.Width, hh), "front", "FRONT"},
			{image.Rect(0, hh, hw, req.Height), "top", "TOP"},
			{image.Rect(hw, hh, req.Width, req.Height), side, strings.ToUpper(side)},
		}
		for _, q := range quads {
			render3DViewport(img, q.rect, meshes, q.view, false, cad.Vec3{}, cad.Vec3{})
			drawBitmapLabel(img, q.rect.Min.X+8, q.rect.Min.Y+8, q.label, color.RGBA{45, 58, 74, 255})
			drawAxisTriad(img, q.rect, q.view)
		}
		if dimLabel != "" {
			// Place overall bounding dimensions top-right of the ISO quadrant.
			lblW := bitmapLabelWidth(dimLabel)
			lx := max(hw-lblW-8, 48)
			blendOverlayRect(img, image.Rect(lx-3, 5, lx+lblW+3, 18), color.RGBA{244, 247, 251, 255}, 0.8)
			drawBitmapLabel(img, lx, 8, dimLabel, color.RGBA{45, 58, 74, 255})
		}
		// Hairline dividers
		div := color.RGBA{185, 195, 208, 255}
		for x := 0; x < req.Width; x++ {
			img.SetRGBA(x, hh, div)
		}
		for y := 0; y < req.Height; y++ {
			img.SetRGBA(hw, y, div)
		}
		return img
	}

	section := req.View == "section"
	secOrigin := req.Origin
	secNormal := req.Normal
	if section {
		if !req.HasNormal {
			secNormal = cad.V3(0, 0, 1)
		}
		if !req.HasOrigin {
			mn, mx, ok := snapMeshesBounds(meshes)
			if ok {
				secOrigin = mn.Add(mx).Scale(0.5)
			}
		}
	}

	render3DViewport(img, img.Bounds(), meshes, req.View, section, secOrigin, secNormal)
	label := strings.ToUpper(req.View)
	if label == "CURRENT" {
		label = "ISO"
	}
	drawBitmapLabel(img, 10, 10, label, color.RGBA{45, 58, 74, 255})
	drawAxisTriad(img, img.Bounds(), req.View)
	if dimLabel != "" {
		lblW := bitmapLabelWidth(dimLabel)
		lx := max(req.Width-lblW-10, 60)
		blendOverlayRect(img, image.Rect(lx-3, 7, lx+lblW+3, 20), color.RGBA{244, 247, 251, 255}, 0.8)
		drawBitmapLabel(img, lx, 10, dimLabel, color.RGBA{45, 58, 74, 255})
	}
	return img
}

func formatSnapshotDimensions(meshes []snapMesh) string {
	mn, mx, ok := snapMeshesBounds(meshes)
	if !ok {
		return ""
	}
	fmtDim := func(v float64) string {
		if v < 0 {
			v = 0
		}
		r := math.Round(v*10) / 10
		if math.Abs(r-math.Round(r)) < 1e-6 {
			return fmt.Sprintf("%.0f", r)
		}
		return fmt.Sprintf("%.1f", r)
	}
	return fmt.Sprintf("%sX%sX%s MM", fmtDim(mx.X-mn.X), fmtDim(mx.Y-mn.Y), fmtDim(mx.Z-mn.Z))
}

func bitmapLabelWidth(text string) int {
	n := len([]rune(text))
	if n == 0 {
		return 0
	}
	return n*7 - 2
}

// drawAxisTriad renders a compact RGB +X/+Y/+Z orientation indicator in the bottom-left
// corner of rect using the viewport's orthographic basis.
func drawAxisTriad(img *image.RGBA, rect image.Rectangle, view string) {
	if rect.Dx() < 80 || rect.Dy() < 60 {
		return
	}
	right, up, _ := snapViewBasis(view)
	arm := 18.0
	if rect.Dx() < 260 || rect.Dy() < 200 {
		arm = 14.0
	}
	ox := float64(rect.Min.X) + arm + 10
	oy := float64(rect.Max.Y) - arm - 12

	// Subtle frosted backdrop keeps RGB axes legible even if geometry fills bottom-left.
	pad := int(math.Ceil(arm)) + 9
	pill := image.Rect(int(ox)-pad, int(oy)-pad, int(ox)+pad, int(oy)+pad).Intersect(rect)
	blendOverlayRect(img, pill, color.RGBA{244, 247, 251, 255}, 0.72)

	axes := []struct {
		dir   cad.Vec3
		label string
		col   color.RGBA
	}{
		{cad.V3(1, 0, 0), "X", color.RGBA{214, 48, 49, 255}},
		{cad.V3(0, 1, 0), "Y", color.RGBA{32, 152, 68, 255}},
		{cad.V3(0, 0, 1), "Z", color.RGBA{38, 102, 220, 255}},
	}

	var perpDots []color.RGBA
	// Pass 1: draw in-plane axis segments and tip labels.
	for _, ax := range axes {
		px := ax.dir.Dot(right) * arm
		py := -ax.dir.Dot(up) * arm
		if math.Hypot(px, py) < 2.5 {
			perpDots = append(perpDots, ax.col)
			continue
		}
		x0, y0 := int(math.Round(ox)), int(math.Round(oy))
		x1, y1 := int(math.Round(ox+px)), int(math.Round(oy+py))
		draw2DLine(img, x0, y0, x1, y1, ax.col)
		// Subtle 2px thickness for legibility under JPEG compression.
		if absInt(x1-x0) >= absInt(y1-y0) {
			draw2DLine(img, x0, y0+1, x1, y1+1, ax.col)
		} else {
			draw2DLine(img, x0+1, y0, x1+1, y1, ax.col)
		}
		// Place single-letter axis label slightly beyond the arrow tip.
		norm := math.Hypot(px, py)
		lx := int(math.Round(ox+px+(px/norm)*5)) - 2
		ly := int(math.Round(oy+py+(py/norm)*5)) - 3
		lx = max(rect.Min.X+2, min(lx, rect.Max.X-7))
		ly = max(rect.Min.Y+2, min(ly, rect.Max.Y-9))
		drawBitmapLabel(img, lx, ly, ax.label, ax.col)
	}
	// Pass 2: draw perpendicular-to-screen axis dots on top so in-plane lines never overwrite them.
	for _, col := range perpDots {
		ix, iy := int(math.Round(ox)), int(math.Round(oy))
		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				x, y := ix+dx, iy+dy
				if x >= rect.Min.X && x < rect.Max.X && y >= rect.Min.Y && y < rect.Max.Y {
					if absInt(dx) <= 1 && absInt(dy) <= 1 {
						img.SetRGBA(x, y, col)
					} else {
						img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
					}
				}
			}
		}
	}
}

func blendOverlayRect(img *image.RGBA, r image.Rectangle, col color.RGBA, alpha float64) {
	b := r.Intersect(img.Bounds())
	inv := 1.0 - alpha
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			cur := img.RGBAAt(x, y)
			img.SetRGBA(x, y, color.RGBA{
				R: clampByte(float64(cur.R)*inv + float64(col.R)*alpha),
				G: clampByte(float64(cur.G)*inv + float64(col.G)*alpha),
				B: clampByte(float64(cur.B)*inv + float64(col.B)*alpha),
				A: 255,
			})
		}
	}
}

func fillStudioGradient(img *image.RGBA, r image.Rectangle) {
	h := max(1, r.Dy()-1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		t := float64(y-r.Min.Y) / float64(h)
		cr := uint8(230 + 16*t)
		cg := uint8(236 + 13*t)
		cb := uint8(244 + 8*t)
		c := color.RGBA{cr, cg, cb, 255}
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func snapMeshesBounds(meshes []snapMesh) (cad.Vec3, cad.Vec3, bool) {
	var mn, mx cad.Vec3
	has := false
	for _, sm := range meshes {
		if sm.mesh == nil || len(sm.mesh.Verts) == 0 {
			continue
		}
		bMin, bMax := sm.mesh.Bounds()
		if !has {
			mn, mx = bMin, bMax
			has = true
		} else {
			mn = cad.V3(math.Min(mn.X, bMin.X), math.Min(mn.Y, bMin.Y), math.Min(mn.Z, bMin.Z))
			mx = cad.V3(math.Max(mx.X, bMax.X), math.Max(mx.Y, bMax.Y), math.Max(mx.Z, bMax.Z))
		}
	}
	return mn, mx, has
}

func render3DViewport(img *image.RGBA, rect image.Rectangle, meshes []snapMesh, view string, section bool, secOrigin, secNormal cad.Vec3) {
	if len(meshes) == 0 {
		drawBitmapLabel(img, rect.Min.X+rect.Dx()/2-24, rect.Min.Y+rect.Dy()/2-4, "EMPTY", color.RGBA{120, 132, 148, 255})
		return
	}

	right, up, viewDir := snapViewBasis(view)
	// Compute projected 2D bounds to auto-frame the model cleanly.
	minU, maxU := math.Inf(1), math.Inf(-1)
	minV, maxV := math.Inf(1), math.Inf(-1)
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	for _, sm := range meshes {
		for _, v := range sm.mesh.Verts {
			u := v.Dot(right)
			vv := v.Dot(up)
			z := v.Dot(viewDir)
			if u < minU {
				minU = u
			}
			if u > maxU {
				maxU = u
			}
			if vv < minV {
				minV = vv
			}
			if vv > maxV {
				maxV = vv
			}
			if z < minZ {
				minZ = z
			}
			if z > maxZ {
				maxZ = z
			}
		}
	}
	if math.IsInf(minU, 1) {
		return
	}

	spanU := math.Max(maxU-minU, 1e-3)
	spanV := math.Max(maxV-minV, 1e-3)
	spanZ := math.Max(maxZ-minZ, 1e-3)
	margin := 0.82
	scale := math.Min(float64(rect.Dx())*margin/spanU, float64(rect.Dy())*margin/spanV)
	cx := float64(rect.Min.X) + float64(rect.Dx())*0.5
	cy := float64(rect.Min.Y) + float64(rect.Dy())*0.5
	midU := (minU + maxU) * 0.5
	midV := (minV + maxV) * 0.5

	project := func(p cad.Vec3) (x, y, z float64) {
		x = cx + (p.Dot(right)-midU)*scale
		y = cy - (p.Dot(up)-midV)*scale
		z = p.Dot(viewDir)
		return
	}

	w, h := rect.Dx(), rect.Dy()
	zbuf := make([]float64, w*h)
	for i := range zbuf {
		zbuf[i] = math.Inf(-1)
	}

	// Two-light CAD studio rig in view space.
	keyLight := right.Scale(-0.45).Add(up.Scale(0.55)).Add(viewDir.Scale(0.70)).Unit()
	fillLight := right.Scale(0.60).Add(up.Scale(-0.20)).Add(viewDir.Scale(0.45)).Unit()
	halfV := keyLight.Add(viewDir).Unit()
	var opaque *image.RGBA
	secInteriorCol := [3]float64{0.84, 0.50, 0.42}

	type edgeKey struct{ a, b int }
	type edgeInfo struct {
		n0   cad.Vec3
		has1 bool
		n1   cad.Vec3
	}

	for _, sm := range meshes {
		m := sm.mesh
		var creaseEdges map[edgeKey]edgeInfo
		if len(sm.edges) == 0 && !sm.noEdges {
			creaseEdges = make(map[edgeKey]edgeInfo, len(m.Tris)*2)
		}
		shine, gloss, alpha := 24., 0.16, 1.
		if f := sm.finish; f.ID != "" {
			shine = 4 + 160*math.Pow(1-f.Roughness, 3)
			gloss = 0.08 + 0.55*f.Metalness + 0.2*f.Clearcoat + 0.2*f.Transmission
		}
		if sm.finish.Opacity > 0 && sm.finish.Opacity < 1 {
			alpha = sm.finish.Opacity
			if opaque == nil {
				opaque = image.NewRGBA(rect)
				for y := rect.Min.Y; y < rect.Max.Y; y++ {
					off := img.PixOffset(rect.Min.X, y)
					copy(opaque.Pix[opaque.PixOffset(rect.Min.X, y):], img.Pix[off:off+4*w])
				}
			}
		}
		for _, tri := range m.Tris {
			if tri[0] >= len(m.Verts) || tri[1] >= len(m.Verts) || tri[2] >= len(m.Verts) {
				continue
			}
			v0, v1, v2 := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
			n := v1.Sub(v0).Cross(v2.Sub(v0))
			nLen := n.Len()
			if nLen < 1e-12 {
				continue
			}
			n = n.Scale(1.0 / nLen)

			// Exact Sutherland-Hodgman plane clipping in section view (keeps (p-origin)·normal <= 0).
			var clipped [][3]cad.Vec3
			if section {
				clipped = clipTriToHalfSpace(v0, v1, v2, secOrigin, secNormal)
				if len(clipped) == 0 {
					continue
				}
			} else {
				clipped = [][3]cad.Vec3{{v0, v1, v2}}
			}

			facing := n.Dot(viewDir)
			col := sm.color
			shadeN := n
			if facing < 0 {
				if !section {
					// Keep double-sided shading for open sheets or slightly inverted winding.
					shadeN = n.Scale(-1)
				} else {
					col = secInteriorCol
					shadeN = n.Scale(-1)
				}
			}

			// Compute flat directional + ambient + subtle specular CAD shading.
			ndKey := math.Max(0, shadeN.Dot(keyLight))
			ndFill := math.Max(0, shadeN.Dot(fillLight))
			lit := 0.28 + 0.58*ndKey + 0.22*ndFill
			spec := math.Pow(math.Max(0, shadeN.Dot(halfV)), shine) * gloss
			if sm.finish.Metalness > 0 {
				// A broad reflected studio strip in view space.
				y := 2 * math.Abs(facing) * shadeN.Dot(up)
				lit += sm.finish.Metalness * (0.55*math.Exp(-math.Pow((y-0.45)/(0.1+sm.finish.Roughness), 2)) - 0.09)
			}

			r := clampByte((col[0]*lit + spec) * 255)
			g := clampByte((col[1]*lit + spec) * 255)
			b := clampByte((col[2]*lit + spec) * 255)
			triColor := color.RGBA{r, g, b, 255}

			for _, ct := range clipped {
				x0, y0, z0 := project(ct[0])
				x1, y1, z1 := project(ct[1])
				x2, y2, z2 := project(ct[2])
				rasterTri(img, rect, zbuf, x0, y0, z0, x1, y1, z1, x2, y2, z2, triColor, opaque, alpha)
			}

			// Record dihedral crease edges when no explicit EdgeGroups are provided.
			if len(sm.edges) == 0 && !sm.noEdges {
				pairs := [3][2]int{{tri[0], tri[1]}, {tri[1], tri[2]}, {tri[2], tri[0]}}
				for _, p := range pairs {
					a, b := p[0], p[1]
					if a > b {
						a, b = b, a
					}
					k := edgeKey{a, b}
					if ei, ok := creaseEdges[k]; !ok {
						creaseEdges[k] = edgeInfo{n0: n}
					} else if !ei.has1 {
						ei.n1 = n
						ei.has1 = true
						creaseEdges[k] = ei
					}
				}
			}
		}

		if sm.noEdges {
			continue
		}
		// Draw crisp dark feature edges with slight z-bias toward viewer.
		edgeCol := color.RGBA{34, 42, 54, 255}
		zBias := spanZ * 0.004
		if len(sm.edges) > 0 {
			for _, poly := range sm.edges {
				for i := 0; i+1 < len(poly); i++ {
					p0, p1 := poly[i], poly[i+1]
					if section {
						var ok bool
						p0, p1, ok = clipSegmentToHalfSpace(p0, p1, secOrigin, secNormal)
						if !ok {
							continue
						}
					}
					x0, y0, z0 := project(p0)
					x1, y1, z1 := project(p1)
					drawZLine(img, rect, zbuf, x0, y0, z0+zBias, x1, y1, z1+zBias, edgeCol)
				}
			}
		} else {
			const creaseCos = 0.88 // ~28 deg
			for k, ei := range creaseEdges {
				if !ei.has1 || ei.n0.Dot(ei.n1) < creaseCos {
					p0, p1 := m.Verts[k.a], m.Verts[k.b]
					if section {
						var ok bool
						p0, p1, ok = clipSegmentToHalfSpace(p0, p1, secOrigin, secNormal)
						if !ok {
							continue
						}
					}
					x0, y0, z0 := project(p0)
					x1, y1, z1 := project(p1)
					drawZLine(img, rect, zbuf, x0, y0, z0+zBias, x1, y1, z1+zBias, edgeCol)
				}
			}
		}
	}
}

func clipTriToHalfSpace(v0, v1, v2, origin, normal cad.Vec3) [][3]cad.Vec3 {
	// Keeps the half-space where signed distance d = (p - origin)·normal <= 0.
	in := [3]cad.Vec3{v0, v1, v2}
	var out [4]cad.Vec3
	nOut := 0
	const eps = 1e-9
	for i := 0; i < 3; i++ {
		a := in[i]
		b := in[(i+1)%3]
		da := a.Sub(origin).Dot(normal)
		db := b.Sub(origin).Dot(normal)
		aIn := da <= eps
		bIn := db <= eps
		if aIn {
			out[nOut] = a
			nOut++
		}
		if aIn != bIn {
			denom := da - db
			if math.Abs(denom) > 1e-12 {
				t := da / denom
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
				out[nOut] = a.Add(b.Sub(a).Scale(t))
				nOut++
			}
		}
	}
	if nOut < 3 {
		return nil
	}
	if nOut == 3 {
		return [][3]cad.Vec3{{out[0], out[1], out[2]}}
	}
	return [][3]cad.Vec3{
		{out[0], out[1], out[2]},
		{out[0], out[2], out[3]},
	}
}

func clipSegmentToHalfSpace(a, b, origin, normal cad.Vec3) (cad.Vec3, cad.Vec3, bool) {
	const eps = 1e-9
	da := a.Sub(origin).Dot(normal)
	db := b.Sub(origin).Dot(normal)
	if da > eps && db > eps {
		return cad.Vec3{}, cad.Vec3{}, false
	}
	if da <= eps && db <= eps {
		return a, b, true
	}
	denom := da - db
	if math.Abs(denom) <= 1e-12 {
		return a, b, da <= eps
	}
	t := da / denom
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	p := a.Add(b.Sub(a).Scale(t))
	if da > eps {
		return p, b, true
	}
	return a, p, true
}

func rasterTri(img *image.RGBA, rect image.Rectangle, zbuf []float64,
	x0, y0, z0, x1, y1, z1, x2, y2, z2 float64, col color.RGBA, opaque *image.RGBA, alpha float64) {
	minX := max(rect.Min.X, int(math.Floor(math.Min(x0, math.Min(x1, x2)))))
	maxX := min(rect.Max.X-1, int(math.Ceil(math.Max(x0, math.Max(x1, x2)))))
	minY := max(rect.Min.Y, int(math.Floor(math.Min(y0, math.Min(y1, y2)))))
	maxY := min(rect.Max.Y-1, int(math.Ceil(math.Max(y0, math.Max(y1, y2)))))
	if minX > maxX || minY > maxY {
		return
	}
	area := (x1-x0)*(y2-y0) - (y1-y0)*(x2-x0)
	if math.Abs(area) < 1e-6 {
		return
	}
	invArea := 1.0 / area
	w := rect.Dx()
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		rowOff := (y - rect.Min.Y) * w
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			w0 := ((x1-px)*(y2-py) - (y1-py)*(x2-px)) * invArea
			w1 := ((x2-px)*(y0-py) - (y2-py)*(x0-px)) * invArea
			w2 := 1.0 - w0 - w1
			if w0 < -1e-4 || w1 < -1e-4 || w2 < -1e-4 {
				continue
			}
			z := w0*z0 + w1*z1 + w2*z2
			idx := rowOff + (x - rect.Min.X)
			if z > zbuf[idx] {
				zbuf[idx] = z
				pixel := col
				if alpha < 1 {
					bg := opaque.RGBAAt(x, y)
					mix := func(f, b uint8) uint8 { return clampByte(float64(f)*alpha + float64(b)*(1-alpha)) }
					pixel = color.RGBA{mix(col.R, bg.R), mix(col.G, bg.G), mix(col.B, bg.B), 255}
				}
				img.SetRGBA(x, y, pixel)
			}
		}
	}
}

func drawZLine(img *image.RGBA, rect image.Rectangle, zbuf []float64,
	x0, y0, z0, x1, y1, z1 float64, col color.RGBA) {
	dx := x1 - x0
	dy := y1 - y0
	steps := int(math.Ceil(math.Max(math.Abs(dx), math.Abs(dy))))
	if steps <= 0 {
		return
	}
	w := rect.Dx()
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := int(math.Round(x0 + dx*t))
		y := int(math.Round(y0 + dy*t))
		if x < rect.Min.X || x >= rect.Max.X || y < rect.Min.Y || y >= rect.Max.Y {
			continue
		}
		z := z0 + (z1-z0)*t
		idx := (y-rect.Min.Y)*w + (x - rect.Min.X)
		if z >= zbuf[idx] {
			zbuf[idx] = z
			img.SetRGBA(x, y, col)
		}
	}
}

func renderDrawingSoftware(drw *cad.DrawingBuildResult, width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	white := color.RGBA{252, 253, 255, 255}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, white)
		}
	}
	if drw == nil || drw.SheetWidth <= 0 || drw.SheetHeight <= 0 {
		drawBitmapLabel(img, width/2-30, height/2-4, "DRAWING", color.RGBA{90, 100, 115, 255})
		return img
	}
	pad := 16.0
	scale := math.Min((float64(width)-2*pad)/drw.SheetWidth, (float64(height)-2*pad)/drw.SheetHeight)
	ox := (float64(width) - drw.SheetWidth*scale) * 0.5
	oy := (float64(height) - drw.SheetHeight*scale) * 0.5
	toPx := func(p cad.Vec2) (int, int) {
		return int(math.Round(ox + p.X*scale)), int(math.Round(float64(height) - (oy + p.Y*scale)))
	}

	// Sheet border
	x0, y0 := toPx(cad.V2(0, 0))
	x1, y1 := toPx(cad.V2(drw.SheetWidth, drw.SheetHeight))
	borderCol := color.RGBA{40, 48, 60, 255}
	draw2DLine(img, x0, y0, x1, y0, borderCol)
	draw2DLine(img, x1, y0, x1, y1, borderCol)
	draw2DLine(img, x1, y1, x0, y1, borderCol)
	draw2DLine(img, x0, y1, x0, y0, borderCol)

	visCol := color.RGBA{20, 26, 36, 255}
	hidCol := color.RGBA{130, 145, 165, 255}
	hatchCol := color.RGBA{110, 125, 145, 255}
	for _, v := range drw.Views {
		if v == nil {
			continue
		}
		for _, ln := range v.HiddenLines {
			ax, ay := toPx(ln.A)
			bx, by := toPx(ln.B)
			draw2DLine(img, ax, ay, bx, by, hidCol)
		}
		for _, ln := range v.HatchLines {
			ax, ay := toPx(ln.A)
			bx, by := toPx(ln.B)
			draw2DLine(img, ax, ay, bx, by, hatchCol)
		}
		for _, ln := range v.VisibleLines {
			ax, ay := toPx(ln.A)
			bx, by := toPx(ln.B)
			draw2DLine(img, ax, ay, bx, by, visCol)
		}
	}
	return img
}

func draw2DLine(img *image.RGBA, x0, y0, x1, y1 int, col color.RGBA) {
	b := img.Bounds()
	dx := x1 - x0
	dy := y1 - y0
	steps := max(absInt(dx), absInt(dy))
	if steps == 0 {
		if x0 >= b.Min.X && x0 < b.Max.X && y0 >= b.Min.Y && y0 < b.Max.Y {
			img.SetRGBA(x0, y0, col)
		}
		return
	}
	for i := 0; i <= steps; i++ {
		x := x0 + dx*i/steps
		y := y0 + dy*i/steps
		if x >= b.Min.X && x < b.Max.X && y >= b.Min.Y && y < b.Max.Y {
			img.SetRGBA(x, y, col)
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// Tiny 5x7 uppercase ASCII bitmap font for view labels (ISO, FRONT, TOP, RIGHT, SECTION).
var snapGlyphs = map[rune][7]uint8{
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0E},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x0E, 0x10, 0x1E, 0x11, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x01, 0x0E},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	'+': {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	':': {0x00, 0x0C, 0x0C, 0x00, 0x0C, 0x0C, 0x00},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
}

func drawBitmapLabel(img *image.RGBA, x, y int, text string, col color.RGBA) {
	b := img.Bounds()
	cx := x
	for _, ch := range strings.ToUpper(text) {
		g, ok := snapGlyphs[ch]
		if !ok {
			cx += 6
			continue
		}
		for row := 0; row < 7; row++ {
			bits := g[row]
			for bit := 0; bit < 5; bit++ {
				if (bits>>(4-bit))&1 != 0 {
					px, py := cx+bit, y+row
					if px >= b.Min.X && px < b.Max.X && py >= b.Min.Y && py < b.Max.Y {
						img.SetRGBA(px, py, col)
					}
				}
			}
		}
		cx += 7
	}
}
