package cad

import (
	"math"
	"strconv"
	"strings"
)

// StaticItemNames reads a two-column parts list from the saved format layer.
// Entry i has the literal item number i+1. These labels have no component IDs,
// quantities or dependencies and never participate in BOM updates or balloons.
func (bg *DrawingBackground) StaticItemNames() []string {
	first, centers := bg.itemTable()
	if len(centers) == 0 {
		return nil
	}
	names := make([]string, len(centers)-1)
	for i := range names {
		names[i] = bg.Primitives[first+3+2*i].Text
	}
	return names
}

// The observed FORMAT layout has row-major text, three vertical edges per
// row, then a pair of horizontal edges at every boundary. Require the whole
// grid and both labels in every cell pair before interpreting any of it.
func (bg *DrawingBackground) itemTable() (int, []float64) {
	if bg == nil || bg.VectorScope != "format" {
		return 0, nil
	}
	p := bg.Primitives
	first := -1
	for i := 0; i+1 < len(p); i++ {
		if p[i].Kind == "text" && p[i].Text == "Item #" && p[i+1].Kind == "text" && p[i+1].Text == "Name" {
			if first >= 0 {
				return 0, nil
			}
			first = i
		}
	}
	if first < 0 {
		return 0, nil
	}
	end := first + 2
	for end < len(p) && p[end].Kind == "text" {
		end++
	}
	n := (end - first) / 2
	if n < 2 || first+2*n != end || len(p)-end < 5*n+2 {
		return 0, nil
	}
	edges := p[end : end+5*n+2]
	for _, e := range edges {
		if e.Kind != "line" || len(e.Pts) != 2 || e.Style != "thin" {
			return 0, nil
		}
	}
	const eps = 1e-6 // mm, shared paper coordinates
	line := func(i int, a, b Vec2) bool {
		return edges[i].Pts[0].Dist(a) <= eps && edges[i].Pts[1].Dist(b) <= eps
	}
	x := [3]float64{edges[0].Pts[0].X, edges[1].Pts[0].X, edges[2*n].Pts[0].X}
	top := edges[0].Pts[0].Y
	if !(0 <= x[0] && x[0] < x[1] && x[1] < x[2] && x[2] <= bg.SourceWidthMM && top <= bg.SourceHeightMM) {
		return 0, nil
	}
	centers := make([]float64, n)
	for row := range n {
		bottom := edges[2*row].Pts[1].Y
		if !(bottom >= 0 && bottom < top) || !line(2*n+row, V2(x[2], top), V2(x[2], bottom)) {
			return 0, nil
		}
		cells := p[first+2*row : first+2*row+2]
		if row > 0 && (cells[0].Text != strconv.Itoa(row) || strings.TrimSpace(cells[1].Text) == "") {
			return 0, nil
		}
		for col, cell := range cells {
			if len(cell.Pts) != 1 || cell.Rot != 0 || cell.Size <= 0 || cell.Size > top-bottom || len(cell.Text) > 256 {
				return 0, nil
			}
			at := cell.Pts[0]
			if !(at.X > x[col] && at.X < x[col+1] && at.Y > bottom && at.Y < top) || math.Abs(at.Y-cells[0].Pts[0].Y) > eps {
				return 0, nil
			}
			// The header stores top and bottom together for each column.
			lower := 3*n + 2*(row+1) + col
			if row == 0 {
				lower = 3*n + 2*col + 1
				if !line(lower-1, V2(x[col], top), V2(x[col+1], top)) {
					return 0, nil
				}
			}
			if !line(2*row+col, V2(x[col], top), V2(x[col], bottom)) || !line(lower, V2(x[col], bottom), V2(x[col+1], bottom)) {
				return 0, nil
			}
		}
		centers[row] = (top + bottom) / 2
		top = bottom
	}
	return first, centers
}
