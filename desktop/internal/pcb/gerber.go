package pcb

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

var fs = regexp.MustCompile(`^FS([LT])AX([0-6])([0-7])Y([0-6])([0-7])$`)
var command = regexp.MustCompile(`^([GDIJXY])([+-]?[0-9]+)`)
var aperture = regexp.MustCompile(`^ADD([0-9]+)C,([0-9.]+)$`)

// RS-274X absolute coordinates. Import path centerlines, not copper fills.
func (b *board) gerber(data string) error {
	var pos cad.Vec2
	var unit float64
	var spec []string
	var tool, op int
	mode := 1
	have := false
	tools := map[int]float64{}
	for _, raw := range strings.Split(data, "*") {
		cmd := strings.Trim(raw, " \r\n\t%")
		if cmd == "" || strings.HasPrefix(cmd, "G04") || strings.HasPrefix(cmd, "TF.") || strings.HasPrefix(cmd, "TA.") || strings.HasPrefix(cmd, "TO.") || strings.HasPrefix(cmd, "TD") {
			continue
		}
		switch cmd {
		case "M02", "M2":
			return b.err
		case "MOMM":
			unit = 1
			continue
		case "MOIN":
			unit = 25.4
			continue
		case "G75", "G90", "LPD", "G36", "G37":
			continue
		}
		if m := fs.FindStringSubmatch(cmd); m != nil {
			spec = m
			continue
		}
		if strings.HasPrefix(cmd, "ADD") {
			if m := aperture.FindStringSubmatch(cmd); m != nil {
				n, _ := strconv.Atoi(m[1])
				tools[n] = b.num(m[2]) / 2
			}
			continue
		}
		end, offset := pos, cad.Vec2{}
		move := false
		for cmd != "" {
			m := command.FindStringSubmatch(cmd)
			if m == nil {
				return fmt.Errorf("不支持的 Gerber 指令 %.32s", cmd)
			}
			cmd = cmd[len(m[0]):]
			n, e := strconv.Atoi(m[2])
			if e != nil {
				return e
			}
			switch m[1] {
			case "G":
				if n == 54 {
					continue
				}
				if n < 1 || n > 3 {
					return fmt.Errorf("不支持 G%d", n)
				}
				mode = n
			case "D":
				if n >= 10 {
					tool = n
				} else {
					op = n
					move = true
				}
			default:
				if spec == nil || unit == 0 {
					return fmt.Errorf("Gerber 缺少 FS 或 MO")
				}
				idx := 2
				if m[1] == "Y" || m[1] == "J" {
					idx = 4
				}
				digits, frac := int(spec[idx][0]-'0'), int(spec[idx+1][0]-'0')
				length := len(strings.TrimLeft(m[2], "+-"))
				if length > digits+frac {
					return fmt.Errorf("Gerber 坐标溢出")
				}
				if spec[1] == "T" {
					frac = length - digits
				}
				v := float64(n) * unit * math.Pow10(-frac)
				switch m[1] {
				case "X":
					end.X = v
				case "Y":
					end.Y = v
				case "I":
					offset.X = v
				case "J":
					offset.Y = v
				}
				move = true
			}
		}
		if !move {
			continue
		}
		switch op {
		case 1:
			if !have {
				return fmt.Errorf("缺少 Gerber 起点")
			}
			if mode == 1 {
				b.line(pos, end)
			} else {
				c := pos.Add(offset)
				r := offset.Len()
				if r == 0 || math.Abs(c.Dist(end)-r) > 0.001 {
					return fmt.Errorf("Gerber 弧半径不一致")
				}
				if end == pos {
					b.circle(c, r)
				} else {
					b.add(cad.EntityArc, 0, mode == 2, c, pos, end)
				}
			}
		case 2:
		case 3:
			if tools[tool] <= 0 {
				return fmt.Errorf("仅支持圆形闪光孔径")
			}
			b.circle(end, tools[tool]*unit)
		default:
			return fmt.Errorf("无效 Gerber 绘制操作")
		}
		pos = end
		have = true
		if b.err != nil {
			return b.err
		}
	}
	return fmt.Errorf("Gerber 缺少 M02")
}
