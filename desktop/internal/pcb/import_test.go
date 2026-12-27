package pcb

import (
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"math"
	"testing"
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
