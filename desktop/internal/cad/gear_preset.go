package cad

import (
	"fmt"
	"math"
)

// gearPreset provides two demonstrators at module 2 and a 20° pressure angle.
// The involute sides are chords, the root transitions radial. No cutter fillets,
// load rating or contact simulation are implied by these editable sketch parts.
func gearPreset(teeth int) *Document {
	d := NewDocument()
	d.Title = fmt.Sprintf("直齿轮 %d 齿", teeth)
	sk := &Sketch{ID: d.NewID("sk"), Name: "齿形与轴孔", Support: "Front", Plane: PlaneXY(), Constraints: []*Constraint{}}
	const module = 2.0
	const pressure = 20 * math.Pi / 180
	pitch := module * float64(teeth) / 2
	base := pitch * math.Cos(pressure)
	root, tip := pitch-1.25*module, pitch+module
	step := 2 * math.Pi / float64(teeth)
	// Half tooth thickness at pitch, plus the involute function at pitch.
	// Each flank is relieved by 0.025 mm at the pitch circle.
	halfBase := step/4 + math.Tan(pressure) - pressure - .025/pitch
	tMax := math.Sqrt(tip*tip/(base*base) - 1)
	var points []Vec2
	add := func(r, angle float64) {
		sn, cs := math.Sincos(angle)
		points = append(points, V2(r*cs, r*sn))
	}
	const samples = 4
	for i := range teeth {
		centre := float64(i) * step
		add(root, centre-step/2)
		add(root, centre-halfBase)
		for j := 0; j <= samples; j++ {
			t := tMax * float64(j) / samples
			add(base*math.Hypot(1, t), centre-halfBase+t-math.Atan(t))
		}
		add(tip, centre)
		for j := samples; j >= 0; j-- {
			t := tMax * float64(j) / samples
			add(base*math.Hypot(1, t), centre+halfBase-t+math.Atan(t))
		}
		add(root, centre+halfBase)
	}
	for i, p := range points {
		sk.Entities = append(sk.Entities, &Entity{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{p, points[(i+1)%len(points)]}})
	}
	bore := 6.0
	if teeth == 40 {
		bore = 10
	}
	// The small index hole makes the actual rotation observable even for
	// increments that span a whole number of teeth.
	sk.Entities = append(sk.Entities,
		&Entity{ID: d.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: bore},
		&Entity{ID: d.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(0, -.65*pitch)}, Radius: 2})
	d.Sketches = []*Sketch{sk}
	d.Features = []*Feature{{ID: d.NewID("f"), Name: "齿轮拉伸", Kind: FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 8}}
	return d
}
