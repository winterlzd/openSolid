package studio

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Camera carries the viewport's target and orientation, independent of the
// near/far clipping planes used by the interactive renderer.
type Camera struct {
	Target      vec      `json:"target"`
	Rotation    cad.Quat `json:"rotation"`
	Distance    float64  `json:"distance"`
	Perspective bool     `json:"perspective"`
}

type Options struct {
	Width       int                         `json:"width"`
	Height      int                         `json:"height"`
	Samples     int                         `json:"samples"`
	Quality     int                         `json:"quality"`
	View        string                      `json:"view"`
	Camera      *Camera                     `json:"camera"`
	Projection  string                      `json:"projection"`
	FOV         float64                     `json:"fov"`
	Zoom        float64                     `json:"zoom"`
	Roll        float64                     `json:"roll"`
	Aperture    float64                     `json:"aperture"`
	Focus       float64                     `json:"focus"`
	Stereo      float64                     `json:"stereo"`
	Environment string                      `json:"environment"`
	Panorama    string                      `json:"panorama"`
	Brightness  float64                     `json:"brightness"`
	Rotation    float64                     `json:"rotation"`
	Background  string                      `json:"background"`
	Color       string                      `json:"color"`
	Backplate   string                      `json:"backplate"`
	Ground      bool                        `json:"ground"`
	Reflection  float64                     `json:"reflection"`
	Shadows     bool                        `json:"shadows"`
	Occlusion   float64                     `json:"occlusion"`
	Key         float64                     `json:"key"`
	Fill        float64                     `json:"fill"`
	Rim         float64                     `json:"rim"`
	LightColor  string                      `json:"lightColor"`
	Azimuth     float64                     `json:"azimuth"`
	Elevation   float64                     `json:"elevation"`
	Softness    float64                     `json:"softness"`
	Exposure    float64                     `json:"exposure"`
	Saturation  float64                     `json:"saturation"`
	Vignette    float64                     `json:"vignette"`
	Filter      string                      `json:"filter"`
	Only        string                      `json:"only"`
	Appearances map[string]cad.MaterialSpec `json:"-"`
}

func DefaultOptions() Options {
	return Options{Width: 1920, Height: 1080, Samples: 4, Quality: 95, View: "iso", Projection: "auto", FOV: 36, Zoom: 1,
		Environment: "studio", Brightness: 1, Background: "gradient", Color: "#eef1f6", Ground: true, Reflection: .13, Shadows: true, Occlusion: .58,
		Key: 2.5, Fill: .85, Rim: 1.7, LightColor: "#fff6eb", Azimuth: -38, Elevation: 50, Softness: .22, Saturation: 1, Filter: "natural"}
}

func (o Options) Validate() error {
	if o.Width < 64 || o.Height < 64 || o.Width > 8192 || o.Height > 8192 || o.Width*o.Height > 34_000_000 {
		return fmt.Errorf("图片边长须为 64–8192 像素，总像素数不超过 3400 万")
	}
	if !slices.Contains([]int{1, 4, 9, 16, 36, 64}, o.Samples) || o.Quality < 1 || o.Quality > 100 {
		return fmt.Errorf("采样数或 JPEG 质量无效")
	}
	if !slices.Contains([]string{"iso", "front", "back", "right", "left", "top", "bottom", "current"}, o.View) || o.View == "current" && (o.Camera == nil || !(o.Camera.Distance > 0)) {
		return fmt.Errorf("相机视图无效")
	}
	if !slices.Contains([]string{"auto", "perspective", "orthographic"}, o.Projection) || o.FOV < 5 || o.FOV > 120 || o.Zoom < .1 || o.Zoom > 10 || o.Aperture < 0 || o.Focus < 0 || o.Stereo < 0 {
		return fmt.Errorf("相机参数无效")
	}
	if !slices.Contains([]string{"studio", "daylight", "sunset", "night", "panorama"}, o.Environment) || o.Environment == "panorama" && o.Panorama == "" {
		return fmt.Errorf("请选择环境或添加全景图")
	}
	if !slices.Contains([]string{"gradient", "solid", "environment", "transparent", "backplate"}, o.Background) || o.Background == "backplate" && o.Backplate == "" {
		return fmt.Errorf("请选择背景类型或添加背板图片")
	}
	if !slices.Contains([]string{"natural", "warm", "cool", "mono", "film"}, o.Filter) {
		return fmt.Errorf("滤镜无效")
	}
	for _, v := range []float64{o.Key, o.Fill, o.Rim, o.Brightness} {
		if v < 0 || v > 20 {
			return fmt.Errorf("光照强度超出 0–20 的范围")
		}
	}
	for _, v := range []float64{o.Softness, o.Reflection, o.Occlusion, o.Vignette} {
		if v < 0 || v > 1 {
			return fmt.Errorf("渲染强度超出 0–1 的范围")
		}
	}
	if o.Elevation < -90 || o.Elevation > 90 || math.Abs(o.Exposure) > 10 || o.Saturation < 0 || o.Saturation > 3 {
		return fmt.Errorf("灯光或滤镜参数无效")
	}
	if _, ok := parseColor(o.Color); !ok {
		return fmt.Errorf("背景颜色应为 #RRGGBB")
	}
	if _, ok := parseColor(o.LightColor); !ok {
		return fmt.Errorf("光源颜色应为 #RRGGBB")
	}
	return nil
}

const rad = math.Pi / 180

type lens struct {
	target, back, up, right                vec
	distance, halfWidth, halfHeight, focus float64
	perspective                            bool
}

func (s *scene) lens(o Options) lens {
	l := lens{target: s.root.lo.Add(s.root.hi).Scale(.5), up: cad.V3(0, 1, 0)}
	switch o.View {
	case "current":
		cam := o.Camera
		l.target, l.distance, l.perspective = cam.Target, cam.Distance, cam.Perspective
		l.up = cam.Rotation.Rotate(l.up)
		l.back = cam.Rotation.Rotate(cad.V3(0, 0, 1))
	case "front":
		l.back = cad.V3(0, 0, 1)
	case "back":
		l.back = cad.V3(0, 0, -1)
	case "left":
		l.back = cad.V3(-1, 0, 0)
	case "right":
		l.back = cad.V3(1, 0, 0)
	case "top":
		l.back = cad.V3(0, 1, 0)
		l.up = cad.V3(0, 0, -1)
	case "bottom":
		l.back = cad.V3(0, -1, 0)
		l.up = cad.V3(0, 0, 1)
	default:
		l.back = cad.V3(1, 1, 1).Unit()
	}
	if o.Projection != "auto" {
		l.perspective = o.Projection == "perspective"
	}
	if o.Stereo > 0 || o.Aperture > 0 {
		l.perspective = true
	}
	l.right = l.up.Cross(l.back).Unit()
	l.right = cad.QuatFromAxisAngle(l.back, o.Roll*rad).Rotate(l.right)
	l.up = l.back.Cross(l.right)
	aspect := float64(o.Width) / float64(o.Height)
	if o.Stereo > 0 {
		aspect *= .5
	}
	tan := math.Tan(o.FOV * rad * .5)
	if o.View != "current" {
		// Account for the depth of each corner instead of clipping the near edge.
		for i := range 8 {
			v := s.root.corner(i).Sub(l.target)
			d := 1.15 * max(math.Abs(v.Dot(l.right))/aspect, math.Abs(v.Dot(l.up))) / tan
			if l.perspective {
				d += v.Dot(l.back)
			}
			l.distance = max(l.distance, d)
		}
	}
	l.halfHeight = l.distance * tan / o.Zoom
	l.halfWidth = l.halfHeight * aspect
	if !l.perspective {
		l.distance = max(l.distance, s.size+l.target.Dist(s.root.lo))
	}
	l.focus = o.Focus
	if l.focus == 0 {
		l.focus = l.distance
	}
	return l
}

func (l lens) primary(x, y, eye, aperture float64, rng *sequence) ray {
	offset := l.right.Scale(x * l.halfWidth).Add(l.up.Scale(y * l.halfHeight))
	origin := l.target.Add(l.back.Scale(l.distance))
	if !l.perspective {
		return newRay(origin.Add(offset), l.back.Scale(-1))
	}
	d := offset.Sub(l.back.Scale(l.distance)).Scale(l.focus / l.distance)
	shift := l.right.Scale(eye)
	if aperture > 0 {
		a, b := rng.disk()
		shift = shift.Add(l.right.Scale(a * aperture * .5)).Add(l.up.Scale(b * aperture * .5))
	}
	return newRay(origin.Add(shift), d.Sub(shift).Unit())
}

// Each pixel has an independent deterministic sequence, so worker scheduling
// cannot change an image or move grain between repeated renders.
type sequence struct {
	state uint64
	guide uint32
}

func (s *sequence) next() float64 {
	s.state = s.state*6364136223846793005 + 1442695040888963407
	return float64(s.state>>32) * (1.0 / (1 << 32))
}
func (s *sequence) disk() (float64, float64) {
	sn, cs := math.Sincos(2 * math.Pi * s.next())
	r := math.Sqrt(s.next())
	return cs * r, sn * r
}

func (r *renderer) pixel(x, y int) (color.NRGBA, uint32) {
	n := int(math.Sqrt(float64(r.Samples)))
	// Decorrelate adjacent pixels before advancing their sample sequences.
	seed := uint64(y*r.Width+x+1) * 0x9e3779b97f4a7c15
	seed = (seed ^ (seed >> 30)) * 0xbf58476d1ce4e5b9
	seq := sequence{state: seed ^ (seed >> 27)}
	var guide uint32
	var sum vec
	var coverage int
	for j := range n {
		for i := range n {
			dx, dy := .5, .5
			if n > 1 {
				dx = .17 + .66*seq.next()
				dy = .17 + .66*seq.next()
			}
			u := (float64(x) + (float64(i)+dx)/float64(n)) / float64(r.Width)
			v := (float64(y) + (float64(j)+dy)/float64(n)) / float64(r.Height)
			eye := 0.0
			if r.Stereo > 0 {
				eye = -r.Stereo * .5
				u *= 2
				if u >= 1 {
					u--
					eye = -eye
				}
			}
			ray := r.lens.primary(2*u-1, 1-2*v, eye, r.Aperture, &seq)
			seq.guide = 0
			c, visible := r.trace(ray, 0, u, v, 0, &seq)
			if j == 0 && i == 0 {
				guide = seq.guide
			} else if guide != seq.guide {
				guide = 0
			}
			if !visible {
				continue
			}
			coverage++
			falloff := 1 - r.Vignette*min(1, 2*((u-.5)*(u-.5)+(v-.5)*(v-.5)))
			sum = sum.Add(c.Scale(falloff))
		}
	}
	if coverage == 0 {
		return color.NRGBA{}, 0
	}
	return r.process(sum.Scale(r.exposure/float64(coverage)), uint8((255*coverage+r.Samples/2)/r.Samples)), guide
}

// A small cross-bilateral filter suppresses Monte Carlo noise. A zero guide
// marks antialiased boundaries, the backplate and untouched background.
func denoise(ctx context.Context, img *image.NRGBA, guide []uint32) error {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	// Buffer five original scanlines, independent of the output resolution.
	rows := make([]byte, 5*img.Stride)
	for y := range h {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		copy(rows[y%5*img.Stride:], img.Pix[y*img.Stride:(y+1)*img.Stride])
		if y < 4 {
			continue
		}
		for x := 2; x < w-2; x++ {
			idx := (y-2)*w + x
			group := guide[idx]
			if group == 0 {
				continue
			}
			p := img.Pix[4*idx : 4*idx+3]
			var r, g, b, total int
			for dy := -2; dy <= 2; dy++ {
				row := ((y - 2 + dy) % 5) * img.Stride
				for dx := -2; dx <= 2; dx++ {
					if guide[idx+dy*w+dx] != group {
						continue
					}
					i := row + 4*(x+dx)
					q := rows[i : i+3]
					dr, dg, db := int(q[0])-int(p[0]), int(q[1])-int(p[1]), int(q[2])-int(p[2])
					weight := (6 - dx*dx) * (6 - dy*dy) * 4096 / (4096 + dr*dr + dg*dg + db*db)
					r += weight * int(q[0])
					g += weight * int(q[1])
					b += weight * int(q[2])
					total += weight
				}
			}
			p[0], p[1], p[2] = uint8((r+total/2)/total), uint8((g+total/2)/total), uint8((b+total/2)/total)
		}
	}
	return nil
}

// Render only starts work on explicit export. Progress callbacks are serialized.
func Render(ctx context.Context, objects []Object, o Options, progress func(int)) (*image.NRGBA, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	s, err := makeScene(ctx, objects, o)
	if err != nil {
		return nil, err
	}
	r, err := s.renderer(ctx, o)
	if err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, o.Width, o.Height))
	guide := make([]uint32, o.Width*o.Height)
	var next atomic.Int64
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for range max(1, runtime.GOMAXPROCS(0)-1) {
		wg.Go(func() {
			for {
				y := int(next.Add(1)) - 1
				if y >= o.Height {
					return
				}
				for x := range o.Width {
					if x%32 == 0 && ctx.Err() != nil {
						return
					}
					pixel, group := r.pixel(x, y)
					guide[y*o.Width+x] = group
					img.SetNRGBA(x, y, pixel)
				}
				if progress != nil {
					mu.Lock()
					done++
					if done*100/o.Height != (done-1)*100/o.Height {
						progress(done * 100 / o.Height)
					}
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	if err := denoise(ctx, img, guide); err != nil {
		return nil, err
	}
	return img, nil
}
