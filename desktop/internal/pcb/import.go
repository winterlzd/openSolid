// Package pcb imports mechanical outlines and drill references as analytic sketches.
package pcb

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type board struct {
	doc    *cad.Document
	sketch *cad.Sketch
	err    error
}

func Format(path string, data []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".kicad_pcb":
		return "KiCad"
	case ".gbr", ".ger", ".gko", ".gm1", ".gtl", ".gbl":
		return "Gerber"
	case ".json":
		var header struct {
			Shape json.RawMessage
			Head  struct{ DocType any }
		}
		if json.Unmarshal(data, &header) == nil && len(header.Shape) > 0 && fmt.Sprint(header.Head.DocType) == "3" {
			return "EasyEDA"
		}
	}
	return ""
}

func Import(path, format string, data []byte) (*cad.Document, error) {
	if len(data) > 32<<20 {
		return nil, fmt.Errorf("PCB 文件超过 32 MiB")
	}
	d := cad.NewDocument()
	d.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	sk := &cad.Sketch{ID: d.NewID("sk"), Name: format + " · PCB", Support: "Front", Plane: cad.PlaneXY()}
	d.Sketches = []*cad.Sketch{sk}
	b := board{doc: d, sketch: sk}
	var err error
	switch format {
	case "KiCad":
		err = b.kicad(string(data))
	case "EasyEDA":
		err = b.easy(data)
	case "Gerber":
		err = b.gerber(string(data))
	}
	if err != nil {
		return nil, err
	}
	if b.err != nil {
		return nil, b.err
	}
	if len(sk.Entities) == 0 {
		return nil, fmt.Errorf("没有可导入的 PCB 轮廓或孔位")
	}
	return d, nil
}

func (b *board) add(k cad.EntityKind, r float64, cw bool, p ...cad.Vec2) {
	if b.err != nil {
		return
	}
	if len(b.sketch.Entities) >= 10000 {
		b.err = fmt.Errorf("PCB 草图超过 10000 个图元")
		return
	}
	for _, v := range p {
		if !(v.Len() < 1e7) {
			b.err = fmt.Errorf("PCB 坐标无效")
			return
		}
	}
	if k == cad.EntityCircle && !(r > 0 && r < 1e7) || k == cad.EntityLine && p[0] == p[1] {
		b.err = fmt.Errorf("退化 PCB 几何")
		return
	}
	b.sketch.Entities = append(b.sketch.Entities, &cad.Entity{ID: b.doc.NewID("e"), Kind: k, Pts: p, CW: cw, Radius: r})
}

func (b *board) line(a, c cad.Vec2) { b.add(cad.EntityLine, 0, false, a, c) }

func (b *board) circle(a cad.Vec2, r float64) { b.add(cad.EntityCircle, r, false, a) }

func (b *board) num(s string) float64 {
	v, e := strconv.ParseFloat(s, 64)
	if e != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		b.err = fmt.Errorf("无效 PCB 数值")
	}
	return v
}

func (b *board) xy(x, y string, scale float64) cad.Vec2 {
	return cad.V2(b.num(x)*scale, -b.num(y)*scale)
}

func (b *board) easy(data []byte) error {
	var file struct{ Shape []string }
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	// EasyEDA Standard uses 10 mil drawing units and layer 10 for BoardOutline.
	const u = .254
	for _, shape := range file.Shape {
		f := strings.Split(shape, "~")
		switch f[0] {
		case "TRACK":
			if len(f) < 5 {
				return fmt.Errorf("TRACK 字段不足")
			}
			if f[2] != "10" {
				continue
			}
			xy := strings.Fields(f[4])
			if len(xy) < 4 || len(xy)%2 != 0 {
				return fmt.Errorf("TRACK 坐标无效")
			}
			prev := b.xy(xy[0], xy[1], u)
			for i := 2; i < len(xy); i += 2 {
				p := b.xy(xy[i], xy[i+1], u)
				b.line(prev, p)
				prev = p
			}
		case "HOLE", "VIA":
			idx := 3
			if f[0] == "VIA" {
				idx = 5
			}
			if len(f) <= idx {
				return fmt.Errorf("孔数据不完整")
			}
			b.circle(b.xy(f[1], f[2], u), b.num(f[idx])*u)
		case "CIRCLE":
			if len(f) > 5 && f[5] == "10" {
				b.circle(b.xy(f[1], f[2], u), b.num(f[3])*u)
			}
		case "ARC":
			if len(f) > 2 && f[2] == "10" {
				if len(f) < 5 {
					return fmt.Errorf("缺少嘉立创圆弧路径")
				}
				if err := b.easyArc(f[4], u); err != nil {
					return err
				}
			}
		}
	}
	return b.err
}

// EasyEDA stores an SVG endpoint arc in screen coordinates. Reflect Y
// once, then choose the center from the large-arc and sweep flags.
func (b *board) easyArc(path string, u float64) error {
	parts := strings.Fields(strings.NewReplacer("M", " M ", "A", " A ", ",", " ").Replace(path))
	if len(parts) != 11 || parts[0] != "M" || parts[3] != "A" || parts[7] != "0" && parts[7] != "1" || parts[8] != "0" && parts[8] != "1" {
		return fmt.Errorf("仅支持单段 M A 圆弧")
	}
	a, c := b.xy(parts[1], parts[2], u), b.xy(parts[9], parts[10], u)
	r := b.num(parts[4]) * u
	if r <= 0 || r != b.num(parts[5])*u || a == c {
		return fmt.Errorf("无效或非圆形 ARC")
	}
	d := c.Sub(a)
	half := d.Len() / 2
	if half > r+1e-5 {
		return fmt.Errorf("ARC 半径小于半弦长")
	}
	h := math.Sqrt(math.Max(0, r*r-half*half))
	if parts[7] != parts[8] {
		h = -h
	}
	center := a.Add(c).Scale(.5).Add(cad.V2(-d.Y, d.X).Scale(h / (2 * half)))
	b.add(cad.EntityArc, 0, parts[8] == "1", center, a, c)
	return b.err
}
