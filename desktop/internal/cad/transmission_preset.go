package cad

import (
	"fmt"
	"math"
)

// The demonstration uses an eccentric circular cam and a flat follower.
// With the eccentricity e along -Y at zero, actual support height is
// R-e*cos(theta), exactly the 2e simple harmonic lift in the joint.
func transmissionPreset(kind string) *Document {
	d := NewDocument()
	circle := func(x, y, r float64) *Entity {
		return &Entity{ID: d.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(x, y)}, Radius: r}
	}
	extrude := func(name string, depth float64, entities ...*Entity) {
		sk := &Sketch{ID: d.NewID("sk"), Name: name + "轮廓", Support: "Front", Plane: PlaneXY(), Entities: entities, Constraints: []*Constraint{}}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Name: name, Kind: FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: math.Abs(depth), Reverse: depth < 0})
	}
	outline := func(pts ...Vec2) (lines []*Entity) {
		for i, v := range pts {
			lines = append(lines, &Entity{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{v, pts[(i+1)%len(pts)]}})
		}
		return
	}
	rear := func(teeth int) {
		r := 6.35 / (2 * math.Sin(math.Pi/float64(teeth)))
		var pts []Vec2
		for i := 0; i < teeth; i++ {
			for _, s := range []struct{ phase, delta float64 }{{-.34, -1.65}, {-.17, .42}, {.17, .42}, {.34, -1.65}} {
				sn, cs := math.Sincos((float64(i) + s.phase) * 2 * math.Pi / float64(teeth))
				pts = append(pts, V2((r+s.delta)*cs, (r+s.delta)*sn))
			}
		}
		extrude(fmt.Sprintf("%d 齿链轮示意", teeth), -8, append(outline(pts...), circle(0, 0, 4))...)
	}
	switch kind {
	case "pulley28":
		d.Title = "主动带轮"
		extrude("带轮", 8, circle(0, 0, 14), circle(0, 0, 4), circle(0, 9, 1.8))
	case "compound56":
		d.Title = "双联轮"
		extrude("从动带轮", 8, circle(0, 0, 28), circle(0, 0, 4), circle(0, 18, 3.5), circle(15, -9, 3.5), circle(-15, -9, 3.5))
		rear(24)
	case "cam10":
		d.Title = "偏心凸轮"
		extrude("偏心盘", 8, circle(0, -5, 16), circle(0, 0, 4), circle(0, -14, 2.4))
		rear(12)
	case "follower10":
		d.Title = "平底推杆"
		extrude("推杆", 8, append(outline(V2(-14, 0), V2(14, 0), V2(14, 4), V2(12, 6), V2(6, 6), V2(6, 31), V2(4, 33), V2(-4, 33), V2(-6, 31), V2(-6, 6), V2(-12, 6), V2(-14, 4)), circle(0, 26, 2.8))...)
	case "driveFrame":
		d.Title = "安装背板"
		rect := outline(V2(-109, -36), V2(107, -36), V2(112, -31), V2(112, 35), V2(107, 40), V2(-109, 40), V2(-114, 35), V2(-114, -31))
		for _, x := range []float64{-105, 103} {
			for _, y := range []float64{-27, 31} {
				rect = append(rect, circle(x, y, 3.5))
			}
		}
		for _, x := range []float64{-80, 0, 76} {
			rect = append(rect, circle(x, 0, 4))
		}
		extrude("背板", 5, rect...)
	}
	return d
}

// NewTransmissionAssembly creates a self-contained editable, one-DOF
// example. Rotary axes are restrained explicitly by the frame. The belt
// and chain run in different planes. The rear sprockets are schematic.
func NewTransmissionAssembly() (*AssemblyDoc, error) {
	doc := NewAssemblyDoc("带链传动与凸轮")
	add := func(part string, pos Vec3, color string) *AssemblyComponent {
		d := transmissionPreset(part)
		c := &AssemblyComponent{ID: doc.NewID("c"), Name: d.Title + "<1>", PartName: d.Title, InstanceNum: 1, EmbeddedPart: d, Pose: Pose{Pos: pos, Rot: IdentityQuat()}, Color: color, Density: 7850}
		doc.Components = append(doc.Components, c)
		return c
	}
	base := add("driveFrame", V3(0, 0, -15), "#bbc7d3")
	base.Fixed = true
	first := add("pulley28", V3(-80, 0, 0), "#4d89bb")
	second := add("compound56", V3(0, 0, 0), "#679cba")
	third := add("cam10", V3(76, 0, 0), "#d69849")
	follower := add("follower10", V3(76, 11, 0), "#5d968b")
	joint := func(kind MateKind, name string, a, b MateRef) *Mate {
		m := &Mate{ID: doc.NewID("m"), Kind: kind, Name: name, RefA: a, RefB: b, Alignment: "aligned"}
		doc.Mates = append(doc.Mates, m)
		return m
	}
	x, y, z := V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)
	axis := func(c *AssemblyComponent, p, dir Vec3) MateRef {
		return MateRef{ComponentID: c.ID, RefKind: "axis", LocalPoint: p, LocalAxis: dir}
	}
	plane := func(c *AssemblyComponent, p, dir Vec3) MateRef {
		return MateRef{ComponentID: c.ID, RefKind: "plane", LocalPoint: p, LocalNormal: dir}
	}
	for _, c := range []*AssemblyComponent{first, second, third} {
		joint(MateConcentric, c.PartName+"轴", axis(base, c.Pose.Pos.Sub(base.Pose.Pos), z), axis(c, Vec3{}, z))
		joint(MateCoincident, c.PartName+"轴向定位", plane(base, V3(0, 0, 15), z), plane(c, Vec3{}, z))
	}
	for _, dir := range []Vec3{x, z} {
		joint(MateCoincident, "推杆导向"+fmt.Sprint(len(doc.Mates)-5), plane(base, follower.Pose.Pos.Sub(base.Pose.Pos), dir), plane(follower, Vec3{}, dir))
	}
	belt := joint(MateBelt, "皮带1", axis(first, V3(0, 0, 4), z), axis(second, V3(0, 0, 4), z))
	belt.Transmission = &TransmissionSpec{DiameterA: 28, DiameterB: 56}
	chain := joint(MateChain, "链条1", axis(second, V3(0, 0, -4), z), axis(third, V3(0, 0, -4), z))
	chain.Transmission = &TransmissionSpec{TeethA: 24, TeethB: 12, Pitch: 6.35}
	cam := joint(MateCam, "凸轮1", axis(third, Vec3{}, z), axis(follower, Vec3{}, y))
	cam.Transmission = &TransmissionSpec{Lift: 10, Lobes: 1, RiseDeg: 180, ReturnDeg: 180}
	for _, m := range []*Mate{belt, chain, cam} {
		if err := m.ResetTransmission(doc); err != nil {
			return nil, err
		}
	}
	doc.Study = &MotionStudy{MateID: belt.ID, Driver: "A", Profile: "constant", RPM: 30, Duration: 2, FPS: 30}
	return doc, nil
}
