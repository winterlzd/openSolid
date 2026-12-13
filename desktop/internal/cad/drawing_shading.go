package cad

import (
	"fmt"
	"sort"
	"strings"
)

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
