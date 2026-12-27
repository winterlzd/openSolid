package pcb

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestBoardSketch(t *testing.T) {
	for _, c := range []struct {
		path, data string
		count      int
		radius     float64
	}{
		{"part.kicad_pcb", `(kicad_pcb (gr_rect (start -1 0)(end 5 4)(layer "Edge.Cuts"))(gr_circle (center 1 2)(end 2 2)(layer "Edge.Cuts"))(gr_line(start 0 0)(end 1 1)(layer "F.SilkS")))`, 5, 1},
		{"board.json", `{"head":{"docType":"3"},"shape":["TRACK~1~10~~0 0 20 0 20 20","HOLE~1~2~5~id"]}`, 3, 1.27},
		{"profile.gko", "%FSLAX24Y24*%%MOIN*%%ADD10C,0.1*%D10*X0Y0D02*X10000Y0D01*X0Y0D03*M02*", 2, 1.27},
	} {
		data := []byte(c.data)
		d, e := Import(c.path, Format(c.path, data), data)
		if e != nil {
			t.Fatal(c.path, e)
		}
		raw, e := d.Marshal()
		if e != nil {
			t.Fatal(e)
		}
		d, e = cad.UnmarshalDocument(raw)
		if e != nil {
			t.Fatal(e)
		}
		ent := d.Sketches[0].Entities
		if len(ent) != c.count || math.Abs(ent[len(ent)-1].Radius-c.radius) > 1e-8 {
			t.Fatal(c.path, ent)
		}
		if c.path == "part.kicad_pcb" {
			if _, e := d.Sketches[0].Region(); e != nil {
				t.Fatal(e)
			}
		}
	}
}

func TestRejectUnsupported(t *testing.T) {
	for _, bad := range []string{"X10Y1D01*M02*", "%FSLAX24Y24*%%MOMM*%G74*X0Y0D02*X1D01*M02*"} {
		if _, e := Import("x.gbr", "Gerber", []byte(bad)); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestAnalyticBoardArcs(t *testing.T) {
	for _, item := range []struct {
		file, data string
		count      int
	}{
		{"a.kicad_pcb", `(kicad_pcb(gr_poly(pts(xy 0 0)(xy 1 0)(xy 1 1))(layer "Edge.Cuts"))(gr_arc(start 1 0)(mid 0 1)(end -1 0)(layer "Edge.Cuts")))`, 4},
		{"a.json", `{"head":{"docType":3},"shape":["ARC~1~10~~M1,0 A1,1 0 0 1 0,1~id"]}`, 1},
		{"a.gbr", "%FSLAX24Y24*%%MOMM*%G75*X10000Y0D02*G02X0Y-10000I-10000J0D01*M02*", 1},
	} {
		raw := []byte(item.data)
		d, err := Import(item.file, Format(item.file, raw), raw)
		if err != nil {
			t.Fatal(err)
		}
		es := d.Sketches[0].Entities
		if len(es) != item.count {
			t.Fatal(item.file, len(es))
		}
		e := es[len(es)-1]
		if e.Kind != cad.EntityArc || !e.CW || e.Pts[0].Len() > 1e-9 {
			t.Fatal(item.file, e)
		}
	}
}
