package studio

import (
	"context"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

var white = cad.V3(1, 1, 1)

func clamp(x float64) float64     { return min(1, max(0, x)) }
func mul(a, b vec) vec            { return cad.V3(a.X*b.X, a.Y*b.Y, a.Z*b.Z) }
func mix(a, b vec, t float64) vec { return a.Add(b.Sub(a).Scale(t)) }
func linear(x float64) float64 {
	if x <= .04045 {
		return x / 12.92
	}
	return math.Pow((x+.055)/1.055, 2.4)
}
func parseColor(text string) (vec, bool) {
	hex := strings.TrimPrefix(text, "#")
	if len(hex) != 6 {
		return vec{}, false
	}
	u, err := strconv.ParseUint(hex, 16, 32)
	return cad.V3(linear(float64(u>>16)/255), linear(float64(u>>8&255)/255), linear(float64(u&255)/255)), err == nil
}

type finish struct {
	albedo                                vec
	metal, rough, transmission, ior, coat float64
}

func makeFinish(m cad.MaterialSpec) finish {
	c, ok := parseColor(m.Color)
	if !ok {
		c = cad.V3(.47, .56, .69)
	}
	if m.ID == "" && m.Roughness == 0 {
		m.Roughness = .32
		m.Metalness = .36
	}
	if m.IOR < 1 {
		m.IOR = 1.5
	}
	if m.Opacity > 0 && m.Opacity < 1 && m.Transmission == 0 {
		m.Transmission = 1 - m.Opacity
	}
	return finish{c, clamp(m.Metalness), max(.035, clamp(m.Roughness)), clamp(m.Transmission), m.IOR, clamp(m.Clearcoat)}
}

type light struct {
	dir, side, up, color vec
	width, height        float64
}

func axes(d vec) (vec, vec) {
	t := cad.V3(0, 1, 0)
	if math.Abs(d.Y) > .99 {
		t = cad.V3(1, 0, 0)
	}
	side := t.Cross(d).Unit()
	return side, d.Cross(side)
}

func lamp(az, el float64, c vec, width, height float64) light {
	sa, ca := math.Sincos(az * rad)
	se, ce := math.Sincos(el * rad)
	d := cad.V3(sa*ce, se, ca*ce)
	x, y := axes(d)
	return light{d, x, y, c, width, height}
}

type renderer struct {
	*scene
	Options
	lens              lens
	sky               sky
	boxes, lights     [3]light
	panorama, plate   *texture
	background        vec
	exposure, groundY float64
}

func (s *scene) renderer(ctx context.Context, o Options) (*renderer, error) {
	r := &renderer{scene: s, Options: o, lens: s.lens(o), sky: skies[o.Environment], exposure: math.Exp2(o.Exposure), groundY: s.root.lo.Y - s.epsilon*4}
	r.background, _ = parseColor(o.Color)
	key, _ := parseColor(o.LightColor)
	r.lights = [3]light{
		lamp(o.Azimuth, o.Elevation, key.Scale(o.Key), 0, 0),
		lamp(o.Azimuth+100, 24, cad.V3(.76, .86, 1).Scale(o.Fill), 0, 0),
		lamp(o.Azimuth+183, 41, cad.V3(1, .96, .91).Scale(o.Rim), 0, 0),
	}
	r.boxes = [3]light{
		lamp(o.Rotation-43, 29, cad.V3(7.2, 7, 6.7), .3, .82),
		lamp(o.Rotation+80, 18, cad.V3(3.9, 4.4, 5.1), .48, .64),
		lamp(o.Rotation+155, 64, white.Scale(6), 1.1, .2),
	}
	var err error
	if o.Environment == "panorama" {
		r.panorama, err = loadImage(ctx, o.Panorama)
		if err != nil {
			return nil, err
		}
	}
	if o.Background == "backplate" {
		r.plate, err = loadImage(ctx, o.Backplate)
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

func fresnel(f0 vec, cosine float64) vec {
	x := 1 - clamp(cosine)
	return mix(f0, white, x*x*x*x*x)
}

// GGX normal distribution and Smith visibility, evaluated in linear RGB.
func (m finish) direct(n, v, l vec, f0 vec) vec {
	nl := n.Dot(l)
	if nl <= 0 {
		return vec{}
	}
	nv := max(.001, n.Dot(v))
	h := v.Add(l).Unit()
	nh := max(0, n.Dot(h))
	f := fresnel(f0, v.Dot(h))
	a := max(.025, m.rough*m.rough)
	a2 := a * a
	denom := nh*nh*(a2-1) + 1
	d := a2 / (math.Pi * denom * denom)
	vis := .5 / (nl*math.Sqrt(nv*nv*(1-a2)+a2) + nv*math.Sqrt(nl*nl*(1-a2)+a2))
	diffuse := mul(m.albedo, white.Sub(f)).Scale((1 - m.metal) * (1 - m.transmission) / math.Pi)
	return diffuse.Add(f.Scale(d * vis)).Scale(nl)
}

func (r *renderer) visibility(p, n vec, rng *sequence) float64 {
	if r.Occlusion <= 0 {
		return 1
	}
	x, y := rng.disk()
	a, b := axes(n)
	d := a.Scale(x).Add(b.Scale(y)).Add(n.Scale(math.Sqrt(max(0, 1-x*x-y*y))))
	limit := r.size * .22
	h := r.intersect(newRay(p, d), limit, false)
	return 1 - r.Occlusion*(1-h.distance/limit)
}

func (r *renderer) shadow(p, d vec) float64 {
	if !r.Shadows {
		return 1
	}
	h := r.intersect(newRay(p, d), math.Inf(1), true)
	if h.obj == nil {
		return 1
	}
	return .7 * h.obj.surface.transmission
}

func (r *renderer) ground(ray ray, t float64, u, v float64, depth int, rng *sequence) vec {
	p := ray.origin.Add(ray.dir.Scale(t))
	var base vec
	if depth == 0 {
		base = r.backdrop(ray.dir, u, v)
	} else {
		// Finite studio lighting reflected by the ground. Give opposing
		// faces different highlights even with an orthographic camera.
		offset := p.Sub(r.lens.target).Scale(1 / r.size)
		x := offset.Dot(r.lights[0].dir)
		base = mix(r.sky.floor, r.sky.horizon, .15+.58*clamp(.5+x)).Scale(r.Brightness)
	}
	l := r.lights[0]
	x, y := rng.disk()
	d := l.dir.Add(l.side.Scale(r.Softness * x)).Add(l.up.Scale(r.Softness * y)).Unit()
	strength := .5 * min(1, r.Key/2) * max(0, d.Y)
	shade := 1 - strength*(1-r.shadow(p, d))
	shade *= r.visibility(p, cad.V3(0, 1, 0), rng)
	c := base.Scale(shade)
	if r.Reflection > 0 && depth == 0 {
		d := cad.V3(ray.dir.X, -ray.dir.Y, ray.dir.Z)
		h := r.intersect(newRay(p, d), math.Inf(1), false)
		if h.obj != nil {
			reflected := r.shade(newRay(p, d), h, 1, u, v, rng)
			c = mix(c, reflected, r.Reflection*math.Exp(-2*h.distance/r.size))
		}
	}
	return c
}

func (r *renderer) trace(ray ray, depth int, u, v, rough float64, rng *sequence) (vec, bool) {
	if depth >= 5 {
		return r.environment(ray.dir, rough), true
	}
	t := math.Inf(1)
	if r.Ground && r.Background != "transparent" && ray.dir.Y < -1e-8 && ray.origin.Y > r.groundY {
		t = (r.groundY - ray.origin.Y) / ray.dir.Y
	}
	h := r.intersect(ray, t, false)
	if h.obj != nil {
		return r.shade(ray, h, depth, u, v, rng), true
	}
	if t < math.Inf(1) {
		if depth == 0 && r.Background != "backplate" {
			rng.guide = 1
		}
		return r.ground(ray, t, u, v, depth, rng), true
	}
	if depth > 0 {
		return r.environment(ray.dir, rough), true
	}
	if r.Background == "transparent" {
		return vec{}, false
	}
	return r.backdrop(ray.dir, u, v), true
}

func (r *renderer) shade(ray ray, h hit, depth int, u, v float64, rng *sequence) vec {
	m := h.obj.surface
	group := h.obj.group
	if h.obj.faceColors {
		if id := h.obj.colors[h.index/9]; id > 0 {
			m.albedo = h.obj.palette[id-1]
			group += id * 7919
		}
	}
	view := ray.dir.Scale(-1)
	face, n := h.normals()
	if depth == 0 {
		// Filter only samples on the same instance and similarly oriented
		// surface. Keep silhouettes and thin, differently lit edges intact.
		rng.guide = group<<15 | uint32((n.X+1)*15.5)<<10 | uint32((n.Y+1)*15.5)<<5 | uint32((n.Z+1)*15.5)
	}
	inside := face.Dot(view) < 0
	if inside {
		face = face.Scale(-1)
		n = n.Scale(-1)
	}
	if view.Dot(n) < .001 {
		n = face
	}
	p := ray.origin.Add(ray.dir.Scale(h.distance))
	outside := p.Add(face.Scale(2 * r.epsilon))
	ior := (m.ior - 1) / (m.ior + 1)
	f0 := mix(white.Scale(ior*ior), m.albedo, m.metal)
	f := fresnel(f0, n.Dot(view))
	if m.coat > 0 {
		f = mix(f, white, .09*m.coat)
	}
	ambient := r.sky.gradient(n.Y).Scale(.62 * r.Brightness)
	if r.panorama != nil {
		ambient = r.environment(n, 1).Scale(.7)
	}
	if depth == 0 {
		ambient = ambient.Scale(r.visibility(outside, n, rng))
	}
	c := mul(mul(m.albedo, white.Sub(f)), ambient).Scale((1 - m.metal) * (1 - m.transmission))
	for i, l := range r.lights {
		d := l.dir
		if d.Dot(n) <= 0 {
			continue
		}
		strength := 1.0
		brdf := m
		if i == 0 {
			// Integrate the emitter width into the specular lobe. Only
			// visibility needs a random point on the source disk.
			brdf.rough = math.Sqrt(min(1, m.rough*m.rough+.33*r.Softness))
			x, y := rng.disk()
			shadowDir := d.Add(l.side.Scale(x * r.Softness)).Add(l.up.Scale(y * r.Softness)).Unit()
			strength = r.shadow(outside, shadowDir)
		}
		c = c.Add(mul(brdf.direct(n, view, d, f0), l.color).Scale(strength))
	}
	ref := ray.dir.Add(n.Scale(2 * n.Dot(view)))
	if m.rough > .08 && r.panorama != nil {
		x, y := rng.disk()
		a, b := axes(ref)
		spread := m.rough * m.rough * .58
		ref = ref.Add(a.Scale(spread * x)).Add(b.Scale(spread * y)).Unit()
	}
	var reflected vec
	if depth < 2 && ref.Dot(face) > 0 && (m.metal > .1 || m.rough < .35 || m.coat > 0 || m.transmission > 0) {
		reflected, _ = r.trace(newRay(outside, ref), depth+1, u, v, m.rough, rng)
	} else {
		reflected = r.environment(ref, m.rough)
	}
	c = c.Add(mul(f, reflected).Scale(1 - .58*m.rough))
	if m.transmission > 0 {
		eta := 1 / m.ior
		if inside {
			eta = m.ior
		}
		cos := view.Dot(n)
		k := 1 - eta*eta*(1-cos*cos)
		if k < 0 {
			return reflected
		}
		d := ray.dir.Scale(eta).Add(n.Scale(eta*cos - math.Sqrt(k))).Unit()
		through, _ := r.trace(newRay(p.Sub(face.Scale(2*r.epsilon)), d), depth+1, u, v, m.rough, rng)
		c = c.Add(mul(mul(through, white.Sub(f)), mix(white, m.albedo, .26)).Scale(m.transmission))
	}
	return c
}

func (r *renderer) process(c vec, alpha uint8) color.NRGBA {
	sat := r.Saturation
	switch r.Filter {
	case "mono":
		sat = 0
	case "warm":
		c = mul(c, cad.V3(1.14, 1, .82))
	case "cool":
		c = mul(c, cad.V3(.84, 1, 1.17))
	}
	c = mix(white.Scale(c.Dot(cad.V3(.2126, .7152, .0722))), c, sat)
	encode := func(x float64) uint8 {
		x = max(0, x)
		if r.Filter == "film" {
			x = x * (2.51*x + .03) / (x*(2.43*x+.59) + .14)
		} else if x > .8 && r.Background != "solid" && r.Background != "backplate" {
			x = 1 - .2/(1+5*(x-.8))
		}
		if x <= .0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - .055
		}
		return uint8(255*clamp(x) + .5)
	}
	return color.NRGBA{R: encode(c.X), G: encode(c.Y), B: encode(c.Z), A: alpha}
}
