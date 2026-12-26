package studio

import (
	"bufio"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Store lighting maps in linear RGB. The fourth RGBE byte is a shared
// exponent, so preserve values above white until final tone mapping.
type texture struct {
	w, h   int
	pixels [][3]float32
}

func newTexture(w, h int) (*texture, error) {
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 || w*h > 34_000_000 {
		return nil, fmt.Errorf("环境或背板图片尺寸无效，最多 3400 万像素")
	}
	return &texture{w, h, make([][3]float32, w*h)}, nil
}

func loadImage(ctx context.Context, path string) (*texture, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("请选择本地图片文件")
	}
	b := bufio.NewReader(f)
	if sig, _ := b.Peek(2); string(sig) == "#?" {
		return loadHDR(ctx, b)
	}
	cfg, _, err := image.DecodeConfig(b)
	if err != nil {
		return nil, err
	}
	t, err := newTexture(cfg.Width, cfg.Height)
	if err != nil {
		return nil, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	var lut [256]float32
	for i := range lut {
		lut[i] = float32(linear(float64(i) / 255))
	}
	for y := range t.h {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for x := range t.w {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			t.pixels[y*t.w+x] = [3]float32{lut[c.R], lut[c.G], lut[c.B]}
		}
	}
	return t, nil
}

func loadHDR(ctx context.Context, b *bufio.Reader) (*texture, error) {
	valid := false
	for lines := 0; lines < 128; lines++ {
		line, err := b.ReadSlice('\n')
		if err != nil {
			return nil, err
		}
		text := strings.TrimSpace(string(line))
		if text == "" {
			break
		}
		if text == "FORMAT=32-bit_rle_rgbe" {
			valid = true
		}
	}
	line, err := b.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	var w, h int
	if _, err := fmt.Sscanf(string(line), "-Y %d +X %d", &h, &w); err != nil || !valid {
		return nil, fmt.Errorf("仅支持 -Y +X 排列的 Radiance RGBE 环境图")
	}
	t, err := newTexture(w, h)
	if err != nil {
		return nil, err
	}
	row := make([]byte, 4*w)
	for y := range h {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if _, err := io.ReadFull(b, row[:4]); err != nil {
			return nil, err
		}
		if w >= 8 && row[0] == 2 && row[1] == 2 && int(row[2])*256+int(row[3]) == w {
			for ch := range 4 {
				for x := 0; x < w; {
					code, err := b.ReadByte()
					if err != nil {
						return nil, err
					}
					n := int(code)
					if n > 128 {
						n -= 128
					}
					if n == 0 || x+n > w {
						return nil, fmt.Errorf("HDR 行程长度无效")
					}
					var value byte
					for i := range n {
						if code <= 128 || i == 0 {
							value, err = b.ReadByte()
							if err != nil {
								return nil, err
							}
						}
						row[4*x+ch] = value
						x++
					}
				}
			}
		} else if _, err := io.ReadFull(b, row[4:]); err != nil {
			return nil, err
		}
		for x := range w {
			i := x * 4
			if row[i+3] == 0 {
				continue
			}
			k := float32(math.Ldexp(1, int(row[i+3])-136))
			t.pixels[y*w+x] = [3]float32{float32(row[i]) * k, float32(row[i+1]) * k, float32(row[i+2]) * k}
		}
	}
	return t, nil
}

func (t *texture) at(u, v float64) vec {
	x := clamp(u) * float64(t.w-1)
	y := clamp(v) * float64(t.h-1)
	x0, y0 := int(x), int(y)
	x1, y1 := min(x0+1, t.w-1), min(y0+1, t.h-1)
	read := func(x, y int) vec { p := t.pixels[y*t.w+x]; return cad.V3(float64(p[0]), float64(p[1]), float64(p[2])) }
	return mix(mix(read(x0, y0), read(x1, y0), x-float64(x0)), mix(read(x0, y1), read(x1, y1), x-float64(x0)), y-float64(y0))
}

type sky struct{ zenith, horizon, floor vec }

var skies = map[string]sky{
	"studio":   {cad.V3(.45, .55, .71), cad.V3(1.35, 1.42, 1.52), cad.V3(.3, .33, .39)},
	"daylight": {cad.V3(.21, .55, 1.22), cad.V3(1.8, 1.92, 2.1), cad.V3(.5, .53, .44)},
	"sunset":   {cad.V3(.36, .4, .74), cad.V3(2, 1.08, .51), cad.V3(.36, .2, .13)},
	"night":    {cad.V3(.014, .026, .07), cad.V3(.1, .16, .27), cad.V3(.02, .026, .04)},
	"panorama": {cad.V3(.45, .55, .71), cad.V3(1.35, 1.42, 1.52), cad.V3(.3, .33, .39)},
}

func (s sky) gradient(y float64) vec {
	if y < 0 {
		return mix(s.horizon, s.floor, math.Sqrt(-y))
	}
	return mix(s.horizon, s.zenith, math.Sqrt(y))
}

func (r *renderer) environment(d vec, rough float64) vec {
	if r.panorama != nil {
		u := .5 + math.Atan2(d.X, d.Z)/(2*math.Pi) - r.Rotation/360
		v := .5 - math.Asin(max(-1, min(1, d.Y)))/math.Pi
		return r.panorama.at(u-math.Floor(u), v).Scale(r.Brightness)
	}
	// Three soft boxes give metals distinct broad bands and a narrow rim.
	c := r.sky.gradient(d.Y)
	for _, p := range r.boxes {
		n := d.Dot(p.dir)
		if n <= 0 {
			continue
		}
		x := math.Abs(d.Dot(p.side)) / n
		y := math.Abs(d.Dot(p.up)) / n
		blur := .035 + rough*rough
		k := clamp(.5+(p.width-x)/blur) * clamp(.5+(p.height-y)/blur)
		c = c.Add(p.color.Scale(k / (1 + 6*blur)))
	}
	return c.Scale(r.Brightness)
}

func (r *renderer) backdrop(d vec, u, v float64) vec {
	switch r.Background {
	case "solid":
		return r.background
	case "environment":
		if !r.lens.perspective {
			d = d.Add(r.lens.right.Scale(2*u - 1)).Add(r.lens.up.Scale(1 - 2*v)).Unit()
		}
		return r.environment(d, 0)
	case "backplate":
		// Cover the frame without stretching the photograph.
		aspect := float64(r.Width*r.plate.h) / float64(r.Height*r.plate.w)
		if aspect > 1 {
			v = (v-.5)/aspect + .5
		} else {
			u = (u-.5)*aspect + .5
		}
		return r.plate.at(u, v)
	}
	return r.sky.gradient(1.2 * (.65 - v)).Scale(r.Brightness)
}
