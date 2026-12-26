package cad

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"sort"
	"strings"
)

// Retain the triangles for PDF/SVG. Dense, depth-sorted scenes can have
// hundreds of thousands of consecutive colour changes (one DOM node each).
func (p *ProjectedViewResult) prepareShading(height float64) {
	if len(p.ShadedTris) == 0 {
		return
	}
	if len(p.ShadedTris) > 8192 {
		p.ShadedPNG = p.shadePreview()
		if p.ShadedPNG != "" {
			return
		}
	}
	p.ShadedPaths = p.shadePaths(height)
}

// Scan convert in the same painter order as vector export. Pixel centres
// and half-open spans give neighbouring triangles a common edge without gaps.
func (p *ProjectedViewResult) shadePreview() string {
	img := p.ShadedImage()
	if img == nil {
		return ""
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// ShadedImage renders the view at its paper-space bounds, with transparent margins.
func (p *ProjectedViewResult) ShadedImage() *image.NRGBA {
	span := p.BoundsMax.Sub(p.BoundsMin)
	if len(p.ShadedTris) == 0 || !isFiniteVec2(span) || span.X <= 0 || span.Y <= 0 {
		return nil
	}
	scale := min(32.0, 2048/max(span.X, span.Y))
	w, h := max(1, int(math.Ceil(span.X*scale))), max(1, int(math.Ceil(span.Y*scale)))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	project := func(pt Vec2) Vec2 {
		return V2((pt.X-p.BoundsMin.X)/span.X*float64(w), (p.BoundsMax.Y-pt.Y)/span.Y*float64(h))
	}
	for _, tri := range p.ShadedTris {
		a, b, c := project(tri.A), project(tri.B), project(tri.C)
		if a.Y > b.Y {
			a, b = b, a
		}
		if b.Y > c.Y {
			b, c = c, b
		}
		if a.Y > b.Y {
			a, b = b, a
		}
		y0, y1 := max(0, int(math.Ceil(a.Y-.5))), min(h, int(math.Ceil(c.Y-.5)))
		if y0 >= y1 {
			continue
		}
		r, g, blue := shadeRGB(tri.Color, tri.Shade)
		for y := y0; y < y1; y++ {
			yc := float64(y) + .5
			xAt := func(u, v Vec2) float64 { return u.X + (yc-u.Y)*(v.X-u.X)/(v.Y-u.Y) }
			left := xAt(a, c)
			var right float64
			if yc < b.Y {
				right = xAt(a, b)
			} else {
				right = xAt(b, c)
			}
			if left > right {
				left, right = right, left
			}
			x0, x1 := max(0, int(math.Ceil(left-.5))), min(w, int(math.Ceil(right-.5)))
			for x := x0; x < x1; x++ {
				i := y*img.Stride + x*4
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, blue, 255
			}
		}
	}
	return img
}

// A single non-zero winding path for all coplanar same-colour triangles
// suppresses hairline cracks caused by independent antialiasing at each edge.
// All paths are in SVG paper coordinates and contain only numeric commands.
type ShadedPath struct {
	Fill string `json:"fill"`
	Path string `json:"path"`
}

func (out *ProjectedViewResult) shadeProjection(input []hlrTri) {
	out.ShadingApprox = false
	visible, ok := visibleFill(input)
	if ok {
		// Visible fragments have disjoint interiors, so grouping by colour here
		// cannot hide a nearer surface. Preserve the order within a group.
		type group struct {
			color string
			shade float64
		}
		colors := map[group]string{}
		batches := map[string][]ProjectedTri{}
		var order []string
		for _, tri := range visible {
			k := group{tri.Color, tri.Shade}
			fill, exists := colors[k]
			if !exists {
				fill = shadeHexColor(k.color, k.shade)
				colors[k] = fill
			}
			if _, found := batches[fill]; !found {
				order = append(order, fill)
			}
			batches[fill] = append(batches[fill], tri)
		}
		out.ShadedTris = make([]ProjectedTri, 0, len(visible))
		for _, fill := range order {
			out.ShadedTris = append(out.ShadedTris, batches[fill]...)
		}
		return
	}
	out.ShadingApprox = true
	order := make([]int, 0, len(input))
	for i, t := range input {
		if isFiniteVec2(t.a) && isFiniteVec2(t.b) && isFiniteVec2(t.c) && isFinite(t.avgZ) && isFinite(t.za) && isFinite(t.zb) && isFinite(t.zc) {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return input[order[i]].avgZ < input[order[j]].avgZ })
	out.ShadedTris = make([]ProjectedTri, len(order))
	for i, j := range order {
		t := input[j]
		out.ShadedTris[i] = ProjectedTri{A: t.a, B: t.b, C: t.c, Color: t.color, Shade: t.shade}
	}
}

// Paint consecutive fragments together in vector outputs. Average-depth
// fallback must retain painter order. Split large paths for PDF viewers.
func (p *ProjectedViewResult) forShades(emit func(string, []ProjectedTri)) {
	rows := p.ShadedTris
	for len(rows) > 0 {
		fill := shadeHexColor(rows[0].Color, rows[0].Shade)
		n := 1
		for n < len(rows) && n < 1200 {
			if (rows[n].Color != rows[0].Color || rows[n].Shade != rows[0].Shade) && shadeHexColor(rows[n].Color, rows[n].Shade) != fill {
				break
			}
			n++
		}
		emit(fill, rows[:n])
		rows = rows[n:]
	}
}

func (p *ProjectedViewResult) shadePaths(height float64) []ShadedPath {
	var paths []ShadedPath
	p.forShades(func(fill string, triangles []ProjectedTri) {
		var sb strings.Builder
		for _, t := range triangles {
			fmt.Fprintf(&sb, "M%.4f %.4fL%.4f %.4fL%.4f %.4fZ", t.A.X, height-t.A.Y, t.B.X, height-t.B.Y, t.C.X, height-t.C.Y)
		}
		paths = append(paths, ShadedPath{Fill: fill, Path: sb.String()})
	})
	return paths
}
