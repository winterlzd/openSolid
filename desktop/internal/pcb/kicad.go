package pcb

import (
	"fmt"
	"strings"
	"text/scanner"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Only collect direct board graphics. Footprint coordinates are local.
func (b *board) kicad(data string) error {
	var s scanner.Scanner
	s.Init(strings.NewReader(data))
	s.Mode = scanner.ScanStrings | scanner.ScanIdents
	s.IsIdentRune = func(ch rune, i int) bool { return ch != '(' && ch != ')' && ch != '"' && ch > 32 }
	s.Error = func(_ *scanner.Scanner, _ string) { b.err = fmt.Errorf("KiCad 字符串错误") }
	depth := 0
	root := false
	var kind string
	var fields map[string][]string
	var key, word string
	for tok := s.Scan(); tok != scanner.EOF; tok = s.Scan() {
		if b.err != nil {
			return b.err
		}
		switch tok {
		case '(':
			depth++
			if depth > 128 {
				return fmt.Errorf("KiCad 嵌套过深")
			}
			word = ""
		case ')':
			if depth == 2 && fields != nil && len(fields["layer"]) == 1 && fields["layer"][0] == "Edge.Cuts" {
				point := func(name string) cad.Vec2 {
					v := fields[name]
					if len(v) != 2 {
						b.err = fmt.Errorf("缺少 %s", name)
						return cad.Vec2{}
					}
					return b.xy(v[0], v[1], 1)
				}
				var end cad.Vec2
				if kind != "gr_poly" {
					end = point("end")
				}
				switch kind {
				case "gr_poly":
					xy := fields["xy"]
					if len(xy) < 6 || len(xy)%2 != 0 {
						return fmt.Errorf("KiCad 板框多边形缺少顶点")
					}
					start := b.xy(xy[0], xy[1], 1)
					prev := start
					for i := 2; i < len(xy); i += 2 {
						v := b.xy(xy[i], xy[i+1], 1)
						b.line(prev, v)
						prev = v
					}
					if prev != start {
						b.line(prev, start)
					}
				case "gr_circle":
					c := point("center")
					b.circle(c, end.Dist(c))
				case "gr_line":
					b.line(point("start"), end)
				case "gr_rect":
					a := point("start")
					u, v := cad.V2(a.X, end.Y), cad.V2(end.X, a.Y)
					b.line(a, u)
					b.line(u, end)
					b.line(end, v)
					b.line(v, a)
				case "gr_arc":
					a := point("start")
					u, v := point("mid").Sub(a), end.Sub(a)
					det := 2 * u.Cross(v)
					if det == 0 {
						return fmt.Errorf("KiCad 圆弧三点共线")
					}
					uu, vv := u.Dot(u), v.Dot(v)
					c := a.Add(cad.V2((uu*v.Y-vv*u.Y)/det, (vv*u.X-uu*v.X)/det))
					b.add(cad.EntityArc, 0, det < 0, c, a, end)
				default:
					return fmt.Errorf("暂不支持板框 %s", kind)
				}
			}
			depth--
			if depth < 0 {
				return fmt.Errorf("KiCad 括号不匹配")
			}
			word = ")"
		default:
			if depth == 0 {
				return fmt.Errorf("KiCad 文件结构错误")
			}
			if word == "" {
				word = s.TokenText()
				if depth == 1 {
					if root || word != "kicad_pcb" {
						return fmt.Errorf("需要 kicad_pcb")
					}
					root = true
				}
				if depth == 2 {
					kind = word
					fields = nil
					if strings.HasPrefix(kind, "gr_") {
						fields = map[string][]string{}
					}
				}
				if depth == 3 || depth == 4 && kind == "gr_poly" {
					key = word
				}
			} else if (depth == 3 || depth == 4 && kind == "gr_poly" && key == "xy") && fields != nil {
				fields[key] = append(fields[key], strings.Trim(s.TokenText(), "\""))
			}
		}
	}
	if depth != 0 || !root {
		return fmt.Errorf("KiCad 板文件不完整")
	}
	return b.err
}
