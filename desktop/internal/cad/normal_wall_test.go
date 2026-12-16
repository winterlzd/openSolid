package cad

import (
	"bytes"
	"math"
	"testing"
)

func wallDome() *SurfaceNet {
	net := &SurfaceNet{DegreeU: 2, DegreeV: 2}
	for _, y := range []float64{-8, 0, 8} {
		net.Points = append(net.Points, [][]float64{{-10, y, 10}, {0, y, 10}, {10, y, 10}})
	}
	net.Points[1][1][2] = 19
	return net
}

func newWallDocument(net *SurfaceNet) (*Document, *Feature) {
	d := NewDocument()
	d.RequireExact = true
	f := &Feature{ID: "wall", Kind: FeatThicken, SourceFeature: "s", Op: "boss", Thickness: 1}
	d.Features = []*Feature{{ID: "s", Kind: FeatSurfaceNurbs, Net: net, Op: "surface"}, f}
	return d, f
}

func TestNormalWallGeometryAndCache(t *testing.T) {
	for _, tc := range []struct {
		name         string
		net          *SurfaceNet
		reverse, mid bool
		volume, area float64
	}{
		{"outer", cylinderNet(), false, false, 51 * math.Pi, 48 * math.Pi},
		{"inner", cylinderNet(), true, false, 45 * math.Pi, 48 * math.Pi},
		{"both", cylinderNet(), false, true, 48 * math.Pi, 48 * math.Pi},
		// z=10+36u(1-u)v(1-v). Integrate its fundamental forms
		// independently in (x,y) with 36-point Gauss-Legendre rules.
		{"dome", wallDome(), false, false, 346.0862430263008, 334.3079622709189},
		{"dome-inner", wallDome(), true, false, 322.5296815155368, 334.3079622709189},
		{"dome-mid", wallDome(), false, true, 334.3079622709189, 334.3079622709189},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, f := newWallDocument(tc.net)
			f.Reverse, f.Midplane = tc.reverse, tc.mid
			check := func(r *BuildResult) {
				t.Helper()
				if r.Error != "" || len(r.Warnings) != 0 || len(r.Bodies) != 1 || len(r.Bodies[0].Faces) != 6 || math.Abs(r.Volume-tc.volume) > .15 {
					t.Fatal(r.Error, r.Warnings, r.Volume)
				}
				src := r.Surface("s")
				if src == nil || src.ConsumedBy != "wall" || src.NormalWall == nil {
					t.Fatal("lost wall source", src)
				}
				q := src.NormalWall
				if math.Abs(q.IntegralVolume-tc.volume) > 1e-8 || math.Abs(q.SourceArea-tc.area) > 1e-8 || q.MinSampleScale < .85 || q.MinSampleScale > 1 {
					t.Fatal(*q)
				}
				plan, err := d.ExactHistory(r)
				if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Kind != 25 {
					t.Fatal(err, plan)
				}
				vals := plan.Steps[0].Values
				if vals[0] != 0 || vals[1] == -1 != tc.reverse || (vals[2] == 1) != tc.mid || vals[3] != q.IntegralVolume {
					t.Fatal(vals[:4])
				}
			}
			a := d.RebuildFrom(nil)
			check(a)
			b := d.RebuildFrom(a)
			if b.Stats.Reused != 2 {
				t.Fatal(b.Stats)
			}
			check(b)
			raw, err := d.Marshal()
			if err != nil || !bytes.Contains(raw, []byte(`"version": 27`)) {
				t.Fatal(err)
			}
			if _, err = UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 27`), []byte(`"version": 26`), 1)); err == nil {
				t.Fatal("accepted downgraded normal wall")
			}
			back, err := UnmarshalDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			check(back.Rebuild())
			f.Thickness = 2
			changed := d.RebuildFrom(b)
			if changed.Error != "" || changed.Stats.Reused != 1 || changed.Surface("s").NormalWall == nil || changed.Surface("s").NormalWall == b.Surface("s").NormalWall {
				t.Fatal(changed.Error, changed.Stats, changed.Warnings)
			}
			f.Thickness = 1
			check(b)
			d.RequireExact = false
			if err := b.ActivateNative(d, nil, nil); err == nil {
				t.Fatal("left strict mode with active wall")
			}
			denied := d.RebuildFrom(b)
			if len(denied.Bodies) != 0 || denied.Surface("s").ConsumedBy != "" || denied.Surface("s").NormalWall != nil || f.Error == "" {
				t.Fatal("strict cache leaked", denied.Stats)
			}
		})
	}
}

func TestNormalWallCurvatureAndKnots(t *testing.T) {
	d, f := newWallDocument(cylinderNet())
	f.Reverse = true
	for _, h := range []float64{8, 8.1, 16} {
		f.Thickness = h
		if r := d.Rebuild(); f.Error == "" || len(r.Bodies) > 0 || r.Surface("s").ConsumedBy != "" {
			t.Fatal("passed focal radius", h)
		}
	}
	d, f = newWallDocument(wallDome())
	// At a corner, positive curvature = 36/(20*16) per mm.
	// 8.89 mm is past this limit but no 16-point Gauss site sees it.
	for _, h := range []float64{8.89, 15} {
		f.Thickness = h
		if r := d.Rebuild(); f.Error == "" || len(r.Bodies) > 0 {
			t.Fatal("missed folding corner", h)
		}
	}
	a, _ := wallDome().InsertKnot("u", .25)
	if a == nil {
		t.Fatal("insertion")
	}
	d, f = newWallDocument(a)
	if r := d.Rebuild(); f.Error == "" || len(r.Bodies) > 0 {
		t.Fatal("accepted a C1 native knot")
	}
	net := &SurfaceNet{DegreeU: 3, DegreeV: 3}
	for j := range 4 {
		var row [][]float64
		for i := range 4 {
			row = append(row, []float64{1e4 + float64(i*10), -2e4 + float64(j*8), float64(i * j), .7 + .1*float64(i+j)})
		}
		net.Points = append(net.Points, row)
	}
	p, err := net.patch()
	if err != nil {
		t.Fatal(err)
	}
	q, err := p.checkNormalWall(-1, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []struct {
		a string
		t float64
	}{{"u", .13}, {"v", .72}, {"u", .77}} {
		net, err = net.InsertKnot(k.a, k.t)
		if err != nil {
			t.Fatal(err)
		}
	}
	p, err = net.patch()
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.checkNormalWall(-1, 1)
	if err != nil || math.Abs(q.IntegralVolume-v.IntegralVolume) > 1e-7 {
		t.Fatal(v, q, err)
	}
}

func TestNormalWallMissingSourceBeforeNullEntry(t *testing.T) {
	if _, err := UnmarshalDocument([]byte(`{"version":26,"features":[{"id":"w","kind":"thicken","sourceFeature":"missing","thickness":1},null]}`)); err == nil {
		t.Fatal("null feature accepted")
	}
}
