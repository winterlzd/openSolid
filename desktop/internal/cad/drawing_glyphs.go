package cad

import "math"

// controlGlyph returns pure-vector polylines for feature control frame symbols
// and modifiers, normalized to [-0.5, 0.5] x [-0.5, 0.5] with the origin at
// the center, +X right and +Y up. Closed loops repeat their first point.
// Stroke width is controlled by the caller (SVG, PDF, DXF). Unknown kinds
// return nil.
func controlGlyph(kind string) [][]Vec2 {
	switch kind {
	case "straightness":
		return [][]Vec2{
			{V2(-0.40, 0), V2(0.40, 0)},
		}

	case "flatness":
		return [][]Vec2{
			{
				V2(-0.40, -0.24),
				V2(0.16, -0.24),
				V2(0.40, 0.24),
				V2(-0.16, 0.24),
				V2(-0.40, -0.24),
			},
		}

	case "circularity":
		return [][]Vec2{
			glyphCircle(0, 0, 0.36, 32),
		}

	case "cylindricity":
		return [][]Vec2{
			glyphCircle(0, 0, 0.19, 32),
			{V2(-0.41, -0.32), V2(-0.09, 0.32)},
			{V2(0.09, -0.32), V2(0.41, 0.32)},
		}

	case "lineProfile":
		return [][]Vec2{
			glyphArc(0, -0.18, 0.36, 0, math.Pi, 16),
		}

	case "surfaceProfile":
		arc := glyphArc(0, -0.18, 0.36, 0, math.Pi, 16)
		arc = append(arc, arc[0])
		return [][]Vec2{arc}

	case "angularity":
		return [][]Vec2{
			{
				V2(0.30, 0.26),
				V2(-0.38, -0.26),
				V2(0.38, -0.26),
			},
		}

	case "perpendicularity":
		return [][]Vec2{
			{V2(-0.36, -0.32), V2(0.36, -0.32)},
			{V2(0, -0.32), V2(0, 0.32)},
		}

	case "parallelism":
		return [][]Vec2{
			{V2(-0.29, -0.32), V2(0.03, 0.32)},
			{V2(-0.03, -0.32), V2(0.29, 0.32)},
		}

	case "position":
		return [][]Vec2{
			glyphCircle(0, 0, 0.24, 32),
			{V2(-0.38, 0), V2(0.38, 0)},
			{V2(0, -0.38), V2(0, 0.38)},
		}

	case "concentricity":
		return [][]Vec2{
			glyphCircle(0, 0, 0.36, 32),
			glyphCircle(0, 0, 0.18, 24),
		}

	case "symmetry":
		return [][]Vec2{
			{V2(-0.22, 0.22), V2(0.22, 0.22)},
			{V2(-0.38, 0), V2(0.38, 0)},
			{V2(-0.22, -0.22), V2(0.22, -0.22)},
		}

	case "runout":
		tail := V2(-0.18, -0.34)
		tip := V2(0.18, 0.34)
		return [][]Vec2{
			{tail, tip},
			glyphArrowhead(tip, tip.Sub(tail), 0.20, 0.09),
		}

	case "totalRunout":
		tail1, tip1 := V2(-0.32, -0.34), V2(0.00, 0.34)
		tail2, tip2 := V2(0.00, -0.34), V2(0.32, 0.34)
		dir := tip1.Sub(tail1)
		return [][]Vec2{
			{tail1, tail2},
			{tail1, tip1},
			{tail2, tip2},
			glyphArrowhead(tip1, dir, 0.18, 0.08),
			glyphArrowhead(tip2, dir, 0.18, 0.08),
		}

	case "diameter":
		return [][]Vec2{
			glyphCircle(0, 0, 0.26, 32),
			{V2(-0.22, -0.38), V2(0.22, 0.38)},
		}

	case "M":
		return [][]Vec2{
			glyphCircle(0, 0, 0.38, 32),
			{
				V2(-0.18, -0.19),
				V2(-0.18, 0.19),
				V2(0, -0.05),
				V2(0.18, 0.19),
				V2(0.18, -0.19),
			},
		}

	case "L":
		return [][]Vec2{
			glyphCircle(0, 0, 0.38, 32),
			{
				V2(-0.14, 0.19),
				V2(-0.14, -0.19),
				V2(0.16, -0.19),
			},
		}

	default:
		return nil
	}
}

func glyphArc(cx, cy, r, startAngle, endAngle float64, segments int) []Vec2 {
	pts := make([]Vec2, segments+1)
	step := (endAngle - startAngle) / float64(segments)
	for i := 0; i <= segments; i++ {
		a := startAngle + float64(i)*step
		pts[i] = V2(cx+r*math.Cos(a), cy+r*math.Sin(a))
	}
	return pts
}

func glyphCircle(cx, cy, r float64, segments int) []Vec2 {
	pts := make([]Vec2, segments+1)
	step := 2 * math.Pi / float64(segments)
	for i := 0; i < segments; i++ {
		a := float64(i) * step
		pts[i] = V2(cx+r*math.Cos(a), cy+r*math.Sin(a))
	}
	pts[segments] = pts[0]
	return pts
}

func glyphArrowhead(tip, dir Vec2, length, halfWidth float64) []Vec2 {
	u := dir.Unit()
	n := u.Perp()
	base := tip.Sub(u.Scale(length))
	return []Vec2{
		base.Add(n.Scale(halfWidth)),
		tip,
		base.Sub(n.Scale(halfWidth)),
	}
}
