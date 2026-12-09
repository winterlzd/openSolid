package cad

import (
	"math"
	"unicode"
)

// textGlyphLoops builds clean closed 2D outline loops (outer CCW + hole CW)
// for sketch EntityText so text renders and extrudes/cuts directly as solid geometry.
func textGlyphLoops(text string, pts []Vec2, height, rot float64) [][]Vec2 {
	if text == "" || len(pts) == 0 {
		return nil
	}
	if height <= 0 {
		height = 10
	}
	origin := pts[0]
	cursorX := 0.0
	var all [][]Vec2
	for _, r := range text {
		if r == ' ' || r == '\t' {
			cursorX += height * 0.45
			continue
		}
		scale := height
		if unicode.IsLower(r) {
			scale = height * 0.78
			r = unicode.ToUpper(r)
		}
		loops, adv := runeOutlineLoops(r)
		for _, lp := range loops {
			world := make([]Vec2, len(lp))
			for i, p := range lp {
				local := V2(cursorX+p.X*scale, p.Y*scale)
				if rot != 0 {
					local = local.Rotate(rot)
				}
				world[i] = origin.Add(local)
			}
			all = append(all, world)
		}
		cursorX += adv * scale
	}
	return all
}

// strokeToLoop thickens an open polyline into a closed simple polygon of width w.
func strokeToLoop(pts []Vec2, w float64) []Vec2 {
	if len(pts) < 2 {
		return nil
	}
	return thickenOpenChain(pts, w/2, w/2)
}

func rectLoop(x0, y0, x1, y1 float64) []Vec2 {
	return []Vec2{V2(x0, y0), V2(x1, y0), V2(x1, y1), V2(x0, y1)}
}

func polyLoop(coords ...float64) []Vec2 {
	out := make([]Vec2, 0, len(coords)/2)
	for i := 0; i+1 < len(coords); i += 2 {
		out = append(out, V2(coords[i], coords[i+1]))
	}
	return out
}

func runeOutlineLoops(r rune) ([][]Vec2, float64) {
	const sw = 0.14
	const adv = 0.78
	switch r {
	case 'A':
		outer := polyLoop(0, 0, sw, 0, 0.25, 0.85, 0.35, 0.85, 0.5, 0, 0.62, 0, 0.38, 1, 0.22, 1)
		// Actually clean solid A: outer triangle-arch + inner triangle hole!
		outer = polyLoop(0, 0, 0.14, 0, 0.20, 0.28, 0.40, 0.28, 0.46, 0, 0.60, 0, 0.37, 1, 0.23, 1)
		hole := polyLoop(0.24, 0.42, 0.36, 0.42, 0.30, 0.76)
		return [][]Vec2{outer, hole}, adv
	case 'B':
		outer := polyLoop(0, 0, 0.48, 0, 0.58, 0.12, 0.58, 0.42, 0.48, 0.50, 0.56, 0.58, 0.56, 0.88, 0.46, 1, 0, 1)
		h1 := rectLoop(0.14, 0.14, 0.44, 0.42)
		h2 := rectLoop(0.14, 0.58, 0.42, 0.86)
		return [][]Vec2{outer, h1, h2}, adv
	case 'C':
		return [][]Vec2{polyLoop(0.1, 0, 0.58, 0, 0.58, 0.14, 0.16, 0.14, 0.16, 0.86, 0.58, 0.86, 0.58, 1, 0.1, 1, 0, 0.9, 0, 0.1)}, adv
	case 'D':
		outer := polyLoop(0, 0, 0.46, 0, 0.60, 0.18, 0.60, 0.82, 0.46, 1, 0, 1)
		hole := polyLoop(0.14, 0.14, 0.40, 0.14, 0.46, 0.24, 0.46, 0.76, 0.40, 0.86, 0.14, 0.86)
		return [][]Vec2{outer, hole}, adv
	case 'E':
		return [][]Vec2{polyLoop(0, 0, 0.56, 0, 0.56, 0.14, 0.14, 0.14, 0.14, 0.43, 0.48, 0.43, 0.48, 0.57, 0.14, 0.57, 0.14, 0.86, 0.56, 0.86, 0.56, 1, 0, 1)}, adv
	case 'F':
		return [][]Vec2{polyLoop(0, 0, 0.14, 0, 0.14, 0.43, 0.48, 0.43, 0.48, 0.57, 0.14, 0.57, 0.14, 0.86, 0.56, 0.86, 0.56, 1, 0, 1)}, adv
	case 'G':
		return [][]Vec2{polyLoop(0.1, 0, 0.58, 0, 0.58, 0.52, 0.32, 0.52, 0.32, 0.38, 0.44, 0.38, 0.44, 0.14, 0.14, 0.14, 0.14, 0.86, 0.56, 0.86, 0.56, 1, 0.1, 1, 0, 0.9, 0, 0.1)}, adv
	case 'H':
		return [][]Vec2{polyLoop(0, 0, 0.14, 0, 0.14, 0.43, 0.44, 0.43, 0.44, 0, 0.58, 0, 0.58, 1, 0.44, 1, 0.44, 0.57, 0.14, 0.57, 0.14, 1, 0, 1)}, adv
	case 'I':
		return [][]Vec2{rectLoop(0.08, 0, 0.24, 1)}, 0.44
	case 'J':
		return [][]Vec2{polyLoop(0.04, 0.1, 0.14, 0, 0.46, 0, 0.56, 0.1, 0.56, 1, 0.42, 1, 0.42, 0.14, 0.16, 0.14, 0.16, 0.30, 0.04, 0.30)}, adv
	case 'K':
		return [][]Vec2{polyLoop(0, 0, 0.14, 0, 0.14, 0.42, 0.44, 0, 0.60, 0, 0.24, 0.50, 0.58, 1, 0.42, 1, 0.14, 0.58, 0.14, 1, 0, 1)}, adv
	case 'L':
		return [][]Vec2{polyLoop(0, 0, 0.54, 0, 0.54, 0.14, 0.14, 0.14, 0.14, 1, 0, 1)}, adv
	case 'M':
		return [][]Vec2{polyLoop(0, 0, 0.14, 0, 0.14, 0.72, 0.28, 0.28, 0.36, 0.28, 0.50, 0.72, 0.50, 0, 0.64, 0, 0.64, 1, 0.48, 1, 0.32, 0.50, 0.16, 1, 0, 1)}, 0.84
	case 'N':
		return [][]Vec2{polyLoop(0, 0, 0.14, 0, 0.14, 0.72, 0.44, 0, 0.58, 0, 0.58, 1, 0.44, 1, 0.44, 0.28, 0.14, 1, 0, 1)}, adv
	case 'O', '0':
		outer := polyLoop(0.12, 0, 0.48, 0, 0.60, 0.15, 0.60, 0.85, 0.48, 1, 0.12, 1, 0, 0.85, 0, 0.15)
		hole := polyLoop(0.18, 0.14, 0.42, 0.14, 0.46, 0.20, 0.46, 0.80, 0.42, 0.86, 0.18, 0.86, 0.14, 0.80, 0.14, 0.20)
		return [][]Vec2{outer, hole}, adv
	case 'P':
		outer := polyLoop(0, 0, 0.14, 0, 0.14, 0.44, 0.48, 0.44, 0.58, 0.56, 0.58, 0.88, 0.48, 1, 0, 1)
		hole := rectLoop(0.14, 0.58, 0.44, 0.86)
		return [][]Vec2{outer, hole}, adv
	case 'Q':
		outer := polyLoop(0.12, 0, 0.48, 0, 0.60, 0.14, 0.60, 0.85, 0.48, 1, 0.12, 1, 0, 0.85, 0, 0.15)
		hole := polyLoop(0.18, 0.14, 0.42, 0.14, 0.46, 0.20, 0.46, 0.80, 0.42, 0.86, 0.18, 0.86, 0.14, 0.80, 0.14, 0.20)
		tail := polyLoop(0.36, 0.22, 0.46, 0.22, 0.64, -0.06, 0.52, -0.06)
		return [][]Vec2{outer, hole, tail}, adv
	case 'R':
		outer := polyLoop(0, 0, 0.14, 0, 0.14, 0.44, 0.26, 0.44, 0.46, 0, 0.60, 0, 0.40, 0.45, 0.58, 0.56, 0.58, 0.88, 0.48, 1, 0, 1)
		hole := rectLoop(0.14, 0.58, 0.44, 0.86)
		return [][]Vec2{outer, hole}, adv
	case 'S':
		return [][]Vec2{polyLoop(0, 0, 0.56, 0, 0.56, 0.56, 0.14, 0.56, 0.14, 0.86, 0.56, 0.86, 0.56, 1, 0, 1, 0, 0.42, 0.42, 0.42, 0.42, 0.14, 0, 0.14)}, adv
	case 'T':
		return [][]Vec2{polyLoop(0.22, 0, 0.36, 0, 0.36, 0.86, 0.58, 0.86, 0.58, 1, 0, 1, 0, 0.86, 0.22, 0.86)}, adv
	case 'U':
		return [][]Vec2{polyLoop(0.08, 0, 0.50, 0, 0.58, 0.10, 0.58, 1, 0.44, 1, 0.44, 0.14, 0.14, 0.14, 0.14, 1, 0, 1, 0, 0.10)}, adv
	case 'V':
		return [][]Vec2{polyLoop(0.22, 0, 0.36, 0, 0.58, 1, 0.44, 1, 0.29, 0.24, 0.14, 1, 0, 1)}, adv
	case 'W':
		return [][]Vec2{polyLoop(0.12, 0, 0.24, 0, 0.32, 0.46, 0.40, 0, 0.52, 0, 0.64, 1, 0.50, 1, 0.44, 0.30, 0.36, 0.78, 0.28, 0.78, 0.20, 0.30, 0.14, 1, 0, 1)}, 0.84
	case 'X':
		return [][]Vec2{polyLoop(0, 0, 0.16, 0, 0.29, 0.36, 0.42, 0, 0.58, 0, 0.38, 0.50, 0.58, 1, 0.42, 1, 0.29, 0.64, 0.16, 1, 0, 1, 0.20, 0.50)}, adv
	case 'Y':
		return [][]Vec2{polyLoop(0.22, 0, 0.36, 0, 0.36, 0.46, 0.58, 1, 0.42, 1, 0.29, 0.62, 0.16, 1, 0, 1, 0.22, 0.46)}, adv
	case 'Z':
		return [][]Vec2{polyLoop(0, 0, 0.56, 0, 0.56, 0.14, 0.18, 0.14, 0.56, 0.86, 0.56, 1, 0, 1, 0, 0.86, 0.38, 0.86, 0, 0.14)}, adv
	case '1':
		return [][]Vec2{polyLoop(0.06, 0, 0.50, 0, 0.50, 0.14, 0.34, 0.14, 0.34, 1, 0.20, 1, 0.06, 0.82, 0.14, 0.72, 0.22, 0.80, 0.22, 0.14, 0.06, 0.14)}, adv
	case '2':
		return [][]Vec2{polyLoop(0, 0, 0.56, 0, 0.56, 0.14, 0.18, 0.14, 0.56, 0.54, 0.56, 0.88, 0.46, 1, 0.10, 1, 0, 0.88, 0, 0.72, 0.14, 0.72, 0.14, 0.86, 0.42, 0.86, 0.42, 0.58, 0, 0.16)}, adv
	case '3':
		return [][]Vec2{polyLoop(0, 0.14, 0.12, 0, 0.46, 0, 0.56, 0.12, 0.56, 0.42, 0.44, 0.50, 0.56, 0.58, 0.56, 0.88, 0.46, 1, 0.12, 1, 0, 0.86, 0.14, 0.86, 0.42, 0.86, 0.42, 0.57, 0.20, 0.57, 0.20, 0.43, 0.42, 0.43, 0.42, 0.14, 0.14, 0.14)}, adv
	case '4':
		return [][]Vec2{polyLoop(0.36, 0, 0.50, 0, 0.50, 0.28, 0.60, 0.28, 0.60, 0.42, 0.50, 0.42, 0.50, 1, 0.36, 1, 0, 0.42, 0, 0.28, 0.36, 0.28), polyLoop(0.15, 0.42, 0.36, 0.42, 0.36, 0.76)}, adv
	case '5':
		return [][]Vec2{polyLoop(0, 0, 0.46, 0, 0.56, 0.12, 0.56, 0.48, 0.46, 0.60, 0.14, 0.60, 0.14, 0.86, 0.54, 0.86, 0.54, 1, 0, 1, 0, 0.46, 0.42, 0.46, 0.42, 0.14, 0, 0.14)}, adv
	case '6':
		outer := polyLoop(0.1, 0, 0.48, 0, 0.58, 0.12, 0.58, 0.46, 0.48, 0.56, 0.14, 0.56, 0.14, 0.86, 0.52, 0.86, 0.52, 1, 0.10, 1, 0, 0.88, 0, 0.12)
		hole := rectLoop(0.14, 0.14, 0.44, 0.42)
		return [][]Vec2{outer, hole}, adv
	case '7':
		return [][]Vec2{polyLoop(0.18, 0, 0.34, 0, 0.56, 0.86, 0.56, 1, 0, 1, 0, 0.86, 0.40, 0.86)}, adv
	case '8':
		outer := polyLoop(0.10, 0, 0.48, 0, 0.58, 0.12, 0.58, 0.42, 0.48, 0.50, 0.58, 0.58, 0.58, 0.88, 0.48, 1, 0.10, 1, 0, 0.88, 0, 0.58, 0.10, 0.50, 0, 0.42, 0, 0.12)
		h1 := rectLoop(0.14, 0.14, 0.44, 0.42)
		h2 := rectLoop(0.14, 0.58, 0.44, 0.86)
		return [][]Vec2{outer, h1, h2}, adv
	case '9':
		outer := polyLoop(0.06, 0, 0.48, 0, 0.58, 0.12, 0.58, 0.88, 0.48, 1, 0.10, 1, 0, 0.88, 0, 0.54, 0.10, 0.44, 0.44, 0.44, 0.44, 0.14, 0.06, 0.14)
		hole := rectLoop(0.14, 0.58, 0.44, 0.86)
		return [][]Vec2{outer, hole}, adv
	case '-':
		return [][]Vec2{rectLoop(0.05, 0.43, 0.50, 0.57)}, 0.66
	case '+':
		return [][]Vec2{polyLoop(0.22, 0.22, 0.36, 0.22, 0.36, 0.43, 0.56, 0.43, 0.56, 0.57, 0.36, 0.57, 0.36, 0.78, 0.22, 0.78, 0.22, 0.57, 0.02, 0.57, 0.02, 0.43, 0.22, 0.43)}, 0.70
	case '.':
		return [][]Vec2{rectLoop(0.08, 0, 0.22, 0.16)}, 0.34
	case ':':
		return [][]Vec2{rectLoop(0.08, 0, 0.22, 0.16), rectLoop(0.08, 0.44, 0.22, 0.60)}, 0.34
	case '/':
		return [][]Vec2{polyLoop(0, 0, 0.14, 0, 0.52, 1, 0.38, 1)}, 0.64
	default:
		// Crisp stroked frame fallback for extended glyphs.
		outer := rectLoop(0.05, 0, 0.55, 0.9)
		hole := rectLoop(0.15, 0.10, 0.45, 0.80)
		_ = math.Abs(sw)
		return [][]Vec2{outer, hole}, adv
	}
}
