package cad

import (
	"math"
	"testing"
)

func cylinderNet() *SurfaceNet {
	n := &SurfaceNet{DegreeU: 2, DegreeV: 1}
	for _, z := range []float64{0, 12} {
		n.Points = append(n.Points, [][]float64{{8, 0, z}, {8, 8, z, math.Sqrt(.5)}, {0, 8, z}})
	}
	return n
}
func TestNurbsSurfaceDifferentials(t *testing.T) {
	n := cylinderNet()
	p, err := n.patch()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 100; i++ {
		u, v := float64(i)/100, float64(100-i)/100
		s, err := p.at(u, v)
		if err != nil {
			t.Fatal(err)
		}
		c := s.Point.Sub(V3(0, 0, 12*v))
		if math.Abs(c.Len()-8) > 1e-11 || c.Unit().Dist(s.Normal) > 1e-12 || math.Abs(s.Mean+1./16) > 1e-12 || math.Abs(s.Gaussian) > 1e-12 ||
			math.Abs(c.Dot(s.DU)) > 1e-10 || s.DV.Dist(V3(0, 0, 12)) > 1e-10 {
			t.Fatalf("u=%v %+v", u, s)
		}
	}
	m, err := p.mesh("q")
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(m.Area()-math.Pi*48) > .02 {
		t.Fatal(m.Area())
	}
	c := n.Clone()
	c.Points[0][1][3] = 1
	if n.Points[0][1][3] != math.Sqrt(.5) {
		t.Fatal("shared weights")
	}
	if _, err := p.at(math.NaN(), 0); err == nil {
		t.Fatal("NaN parameter accepted")
	}
}

func TestNurbsNonUniformKnotsAndCurvature(t *testing.T) {
	// A piecewise quadratic graph with a repeated knot has a right
	// derivative at the crease. All four outer corners remain interpolated.
	n := &SurfaceNet{DegreeU: 2, DegreeV: 1, KnotsU: []float64{0, 0, 0, .25, .25, 1, 1, 1}}
	for _, y := range []float64{0, 10} {
		n.Points = append(n.Points, [][]float64{{0, y, 0}, {2, y, 0}, {4, y, 0}, {7, y, 3}, {10, y, 3}})
	}
	p, err := n.patch()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ u, coord, dx, dz float64 }{{0, 0, 16, 0}, {.25, 4, 8, 8}, {1, 10, 8, 0}} {
		s, err := p.at(x.u, .2)
		if err != nil || s.DU.Dist(V3(x.dx, 0, x.dz)) > 1e-11 || math.Abs(s.Point.X-x.coord) > 1e-12 || s.Point.Y != 2 {
			t.Fatal(s, err)
		}
	}
	if _, err = p.mesh("span"); err != nil {
		t.Fatal(err)
	}
	// z=uv with unequal U,V scales has negative Gaussian curvature.
	p, err = (&SurfaceNet{DegreeU: 1, DegreeV: 1, Points: [][][]float64{{{0, 0, 0}, {8, 0, 0}}, {{0, 6, 0}, {8, 6, 4}}}}).patch()
	if err != nil {
		t.Fatal(err)
	}
	q, err := p.at(0, 0)
	if err != nil || math.Abs(q.Gaussian+1./144) > 1e-12 || q.Mean != 0 {
		t.Fatal(q, err)
	}
}

func TestNurbsRejectUnusableControlNets(t *testing.T) {
	for i, mutate := range []func(*SurfaceNet){
		func(n *SurfaceNet) { n.DegreeU = 0 }, func(n *SurfaceNet) { n.DegreeV = 2 },
		func(n *SurfaceNet) { n.KnotsU = []float64{0, 0, 1, 1} }, func(n *SurfaceNet) { n.KnotsV = []float64{0, 0, .5, 1} },
		func(n *SurfaceNet) { n.Points[1] = n.Points[1][:2] }, func(n *SurfaceNet) { n.Points[0][0] = []float64{0, 0} },
		func(n *SurfaceNet) { n.Points[0][1][3] = 0 }, func(n *SurfaceNet) { n.Points[0][1][3] = math.Inf(1) },
		func(n *SurfaceNet) { n.Points[1][0][2] = math.NaN() }, func(n *SurfaceNet) { n.Points[1] = n.Points[0] },
		func(n *SurfaceNet) { n.Points[1][0], n.Points[1][2] = n.Points[1][2], n.Points[1][0] },
	} {
		n := cylinderNet()
		mutate(n)
		p, err := n.patch()
		if err == nil {
			_, err = p.mesh("bad")
		}
		if err == nil {
			t.Errorf("bad control net %d accepted", i)
		}
	}
}

func TestNurbsKnotInsertionPreservesGeometry(t *testing.T) {
	n := cylinderNet()
	before, _ := n.patch()
	next := n
	for _, op := range []struct {
		axis string
		t    float64
	}{{"U", .37}, {"v", .51}, {"u", .37}, {"V", .8}, {"U", .93}} {
		var err error
		next, err = next.InsertKnot(op.axis, op.t)
		if err != nil {
			t.Fatal(op, err)
		}
		p, err := next.patch()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i <= 100; i++ {
			u, v := float64(i)/100, float64(100-i)/100
			a, _ := before.at(u, v)
			b, err := p.at(u, v)
			if err != nil || a.Point.Dist(b.Point) > 1e-11 || a.DU.Dist(b.DU) > 1e-10 || a.DV.Dist(b.DV) > 1e-10 || a.Normal.Dist(b.Normal) > 1e-10 || math.Abs(b.Mean-a.Mean) > 1e-10 || math.Abs(b.Gaussian) > 1e-11 {
				t.Fatalf("insertion %v at %v: %v %v", op, u, b, err)
			}
		}
	}
	if len(next.Points) != 4 || len(next.Points[0]) != 6 || len(n.Points) != 2 || len(n.KnotsU) != 0 {
		t.Fatal("wrong dimensions or source changed")
	}
	for _, op := range []struct {
		axis string
		t    float64
	}{{"u", .37}, {"v", .51}, {"z", .6}, {"V", 0}, {"V", 1}, {"U", .37 + 1e-12}, {"U", math.NaN()}} {
		if _, err := next.InsertKnot(op.axis, op.t); err == nil {
			t.Fatal(op)
		}
	}
}

func TestNurbsProjectionRotatedSteepGraph(t *testing.T) {
	// This is a single-valued height over a rectangle, even though
	// its two extreme normals do not face the center normal.
	n := &SurfaceNet{DegreeU: 1, DegreeV: 1, Points: [][][]float64{{{0, 0, 0}, {4, 0, 0}, {8, 0, 0}}, {{0, 6, 0}, {4, 6, 8}, {8, 6, 4}}}}
	p, err := n.patch()
	if err != nil {
		t.Fatal(err)
	}
	center, _ := p.at(.5, .5)
	corner, _ := p.at(0, 1)
	if center.Normal.Dot(corner.Normal) > 1e-8 {
		t.Fatal("missing steep profile")
	}
	a, err := p.mesh("sheet")
	if err != nil {
		t.Fatal(err)
	}
	pl := PlaneFromNormal(V3(220, 418, -92), V3(-1, 3, 4))
	for _, row := range n.Points {
		for _, q := range row {
			v := pl.ToWorld(V2(q[0], q[1])).Add(pl.Normal().Scale(q[2]))
			q[0], q[1], q[2] = v.X, v.Y, v.Z
		}
	}
	p, err = n.patch()
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.mesh("rotated")
	if err != nil || math.Abs(a.Area()-b.Area()) > 1e-10 {
		t.Fatal("rigid transform changed validity", err)
	}
	folded := &SurfaceNet{DegreeU: 2, DegreeV: 1, Points: [][][]float64{{{0, 0, 0}, {3, 0, 0}, {1, 0, 0}}, {{0, 3, 0}, {3, 3, 0}, {1, 3, 0}}}}
	p, err = folded.patch()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.mesh("overlap"); err == nil {
		t.Fatal("accepted a true fold between samples")
	}
}
