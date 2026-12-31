package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The two lower cap arcs of this lens meet at (0,±800,0). A 45 degree
// roll of the sketch sends a large major-axis component into both
// coordinates. The trim must still end at those two vertices.
func TestNativeLensArcProjection(t *testing.T) {
	requireOCCT(t)
	d := nativeLens(t, false)
	s := d.Sketches[0]
	s.Plane = cad.PlaneXY()
	s.Entity("L").Radius, s.Entity("L").Pts[0].X = 1000, -600
	s.Entity("R").Radius, s.Entity("R").Pts[0].X = 1000, 600
	d.Features[0].Draft = 0
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay || len(b.BodyTess) != 1 {
		t.Fatalf("native lens: %v %+v", err, b.Kernel)
	}
	body := b.BodyTess[0]
	var refs []cad.EdgeRef
	sources := map[cad.TopoID]cad.EdgeGroup{}
	for _, e := range body.EdgeGroups {
		if e.CurveKind == "arc" && math.Abs(e.Center.Z) < 1e-6 {
			refs = append(refs, cad.EdgeRef{TopoID: e.ID, CurveKind: e.CurveKind})
			sources[e.ID] = e
		}
	}
	if len(refs) != 2 {
		t.Fatal("lower cap arcs", refs)
	}
	const tilt = 1.1e-9
	u, v := cad.V3(0, 1, 0), cad.V3(-tilt, 0, math.Sqrt(1-tilt*tilt))
	plane := cad.Plane{XDir: u.Add(v).Unit(), YDir: v.Sub(u).Unit(), Origin: cad.V3(0, 0, -10000*math.Sqrt2)}
	links := &cad.Sketch{ID: "caps", Plane: plane}
	d.Sketches = append(d.Sketches, links)
	ids, err := d.ProjectEntities(links, b.Bodies, refs, nil)
	if err != nil || len(ids) != 2 {
		t.Fatal("project native cap arcs", ids, err)
	}
	for _, id := range ids {
		arc := links.Entity(id)
		if arc == nil || arc.Kind != cad.EntityEllipse || arc.IsClosed() || arc.Projection == nil || !(math.Abs(arc.Ry-1.1e-6) < 1e-10) {
			t.Fatal("lost finite ellipse", id)
		}
		ref := arc.Projection
		source := sources[ref.EdgeID]
		a, z := source.Start, source.End
		if body.VertexID(a) != ref.StartVertexID {
			a, z = z, a
		}
		points := arc.Polyline()
		if ref.StartVertexID == "" || body.VertexID(a) != ref.StartVertexID || len(points) < 3 || !(points[0].Dist(plane.ToLocal(a)) < 1e-6) || !(points[len(points)-1].Dist(plane.ToLocal(z)) < 1e-6) {
			t.Fatal("displaced native endpoints", id)
		}
		half := math.Copysign(math.Acos(.6), a.Y)
		for i, p := range points {
			sin, cos := math.Sincos(half * (1 - 2*float64(i)/float64(len(points)-1)))
			want := plane.ToLocal(cad.V3(math.Copysign(1, source.Center.X)*(600-1000*cos), 1000*sin, 0))
			if !(p.Dist(want) < 1e-6) {
				t.Fatalf("cap %s sample %d gap %.10g", id, i, p.Dist(want))
			}
		}
	}
}
