package exchange

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Construct a single display object independently of a sketch. Include
// both an inline class and a numeric reference in the fixtures.
func swTestDisplay(kind, slot int, value float64, p cad.Vec3, inline bool) swRecord {
	u := binary.LittleEndian
	put := func(b []byte, i int, x float64) { u.PutUint64(b[i:], math.Float64bits(x)) }
	name, prefix := "moSkDimHandleValG2_c", ""
	if kind == 20 || kind == 17 {
		name, prefix = "moSkDimHandleRadial_c", "R"
		if kind == 17 {
			prefix = "<MOD-DIAM>"
		}
	}
	k := 2 * len(prefix)
	j := 589
	if inline {
		j += 4 + len(name)
	}
	b := make(swRecord, 31+j+363+k)
	copy(b, []byte{255, 255, 0, 0, 3, 255, 255, 255, 255})
	e := b[31:]
	u.PutUint32(e, 19000)
	e[8], e[10] = 128, 8
	u.PutUint32(e[373:], 0xfffeff)
	put(e, 377, p.X/1000)
	put(e, 385, p.Y/1000)
	put(e, 393, p.Z/1000)
	e[401], e[505] = byte(kind), 1
	if inline {
		e[509], e[510], e[511], e[513] = 255, 255, 1, byte(len(name))
		copy(e[515:], name)
	} else {
		u.PutUint16(e[509:], 0x8018)
	}
	h := e[j:]
	u.PutUint32(h, 19000)
	u.PutUint32(h[19:], 0xffffffff)
	h[29], h[31], h[35], h[37] = 10, byte(slot), 1, 1
	for _, off := range []int{41, 45 + k, 49 + k, 53 + k} {
		u.PutUint32(h[off:], 0xfffeff)
	}
	h[44] = byte(len(prefix))
	for i := range len(prefix) {
		h[45+2*i] = prefix[i]
	}
	h[k+339], h[k+343], h[k+347], h[k+351] = 8, 16, 1, 1
	put(h, k+355, value)
	return b
}

func TestSWLabelRecovery(t *testing.T) {
	data := swCircleRecord()
	for _, i := range []int{49, 57} {
		binary.LittleEndian.PutUint32(data[6+i:], 19000)
	}
	p := cad.V3(-7, 13, 12.1)
	makeLabel := func() swRecord { return swTestDisplay(17, 1, .01, p, true) }
	reset := recoverCircle(swCircleIndex, data).Sketches[0].Constraints[0].Pos
	check := func(name string, b []byte, ok bool) {
		t.Helper()
		d := recoverCircle(swCircleIndex, append(data, b...))
		if len(d.Sketches) != 1 || len(d.Sketches[0].Constraints) != 1 {
			t.Fatal(name, "bad sketch")
		}
		sk := d.Sketches[0]
		c := sk.Constraints[0]
		if c.Value != 10 || !c.Driving || sk.Entities[0].Radius != 5 {
			t.Fatal(name, "geometry changed", c)
		}
		q, found := sk.SolidWorks.LabelPositions["D2"]
		if found != ok || ok && (q.Dist(cad.V2(-7, 13)) > 1e-8 || c.Pos != q) || !ok && c.Pos != reset {
			t.Fatal(name, found, q, c.Pos)
		}
		if ok {
			cp := sk.Clone()
			cp.SolidWorks.LabelPositions["D2"] = cad.Vec2{}
			if sk.SolidWorks.LabelPositions["D2"] != q {
				t.Fatal("clone shares source map")
			}
		}
	}
	check("definition", makeLabel(), true)
	check("reference", swTestDisplay(17, 1, .01, cad.V3(-7, 13, 12), false), true)
	check("old slot", swTestDisplay(17, 0, .01, p, false), false)
	check("radius", swTestDisplay(20, 1, .01, p, false), false)
	check("other value", swTestDisplay(17, 1, .0105, p, false), false)
	check("not finite", swTestDisplay(17, 1, .01, cad.V3(math.Inf(1), 0, 12), false), false)
	check("not on support", swTestDisplay(17, 1, .01, cad.V3(-7, 13, 13), false), false)
	check("ambiguous", append(makeLabel(), makeLabel()...), false)
	b := makeLabel()
	check("short", b[:len(b)-1], false)
	b[31+515] = '!'
	check("class", b, false)
	b = makeLabel()
	b[31+614+45] = '?'
	check("prefix", b, false)
	b = makeLabel()
	b[31+509] = 0
	b[31+510] = 0
	check("handle", b, false)
}

func TestSWLabelMatchingOnTiltedPlane(t *testing.T) {
	pl := cad.AxisAlignedPlane(cad.V3(-3, 2, 4), cad.V3(1, 3, 2).Unit())
	sk := &cad.Sketch{SolidWorks: &cad.SolidWorksSketch{}, Plane: pl}
	dims := map[string]swAttribute{}
	b := make(swRecord, 70)
	binary.LittleEndian.PutUint32(b[49:], 19000)
	for i, x := range []struct {
		name                string
		slot, kind, display int
		value               float64
		k                   cad.ConstraintKind
	}{
		{"D9", 3, 3, 20, .003, cad.Radius}, {"D2", 0, 3, 20, .003, cad.Radius},
		{"D1", 0, 1, 18, .003, cad.Distance}, {"D3", 1, 2, 13, math.Pi / 4, cad.AngleRel},
	} {
		sk.Constraints = append(sk.Constraints, &cad.Constraint{Kind: x.k, SourceDimension: x.name, Driving: true})
		dims[x.name] = swAttribute{kind: x.kind, name: x.name, slot: x.slot, value: x.value}
		world := pl.ToWorld(cad.V2(float64(i)-2, 4)).Add(pl.Normal().Scale(.1))
		// Use distinct MFC tags for radial and linear handles.
		record := swTestDisplay(x.display, x.slot, x.value, world, i%2 == 0)
		if i == 3 {
			record[31+509]++
		}
		b = append(b, record...)
	}
	restoreSWLabelPositions(sk, b, dims)
	for i, c := range sk.Constraints {
		if c.Pos.Dist(cad.V2(float64(i)-2, 4)) > 1e-8 {
			t.Fatal(c.SourceDimension, c.Pos)
		}
	}
}

func FuzzSWLabel(f *testing.F) {
	f.Add([]byte(swTestDisplay(17, 1, .01, cad.V3(1, -8, 12), true)))
	f.Add([]byte(swTestDisplay(13, 0, math.Pi/3, cad.Vec3{}, false)))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<16 {
			return
		}
		if len(b) >= 31 {
			swDisplayLabel(b[31:])
		}
		header := make(swRecord, 70)
		binary.LittleEndian.PutUint32(header[49:], 19000)
		sk := &cad.Sketch{SolidWorks: &cad.SolidWorksSketch{}, Plane: cad.PlaneXY(), Constraints: []*cad.Constraint{{Kind: cad.Diameter, SourceDimension: "D2", Driving: true, Value: 10}}}
		restoreSWLabelPositions(sk, append(header, b...), map[string]swAttribute{"D2": {name: "D2", slot: 1, kind: 15, value: .01}})
		if !cad.ValidLabelPosition(sk.Constraints[0].Pos) || sk.Constraints[0].Value != 10 {
			t.Fatal("invalid display restoration")
		}
	})
}
