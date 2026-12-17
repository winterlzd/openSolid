package cad

import (
	"fmt"
	"math"
	"slices"
)

// A blank carries the actual projected section and the two saw planes.
// The polygonal rendering of a tube is never used as its circular profile.
const ruledMember = 11

type weldBlank struct {
	frame        Plane
	rings        [][]exactSeg
	start, end   Vec3
	startN, endN Vec3
}

// The end planes give affine parameter values along each generator.
// The volume between them is area times the span at the area centroid.
type weldEnd struct {
	origin, normal Vec3
	offset         float64
	slope          Vec2
}

func (b weldBlank) plane(origin, normal Vec3, side float64) (weldEnd, error) {
	n := normal.Unit()
	d := b.frame.Normal().Dot(n)
	if math.Abs(d) < 1e-4 {
		return weldEnd{}, fmt.Errorf("构件截断面与轴线平行")
	}
	if d*side < 0 {
		n, d = n.Scale(-1), -d
	}
	return weldEnd{origin, n, origin.Sub(b.frame.Origin).Dot(n) / d,
		V2(-n.Dot(b.frame.XDir)/d, -n.Dot(b.frame.YDir)/d)}, nil
}

func weldPolygon(points []Vec2) []exactSeg {
	ring := make([]exactSeg, len(points))
	for i, a := range points {
		ring[i] = exactSeg{p0: a, p1: points[(i+1)%len(points)]}
	}
	return ring
}

func weldCircle(center Vec2, r float64) []exactSeg {
	return circleToExactLoop(&Entity{Pts: []Vec2{center}, Radius: r}).segs
}

func (m *WeldmentMemberRecord) memberBlank(ls LoopSet) weldBlank {
	b := weldBlank{frame: Plane{Origin: m.StartPt, XDir: m.FrameU, YDir: m.FrameV},
		start: m.StartPlaneO, startN: m.StartPlaneN, end: m.EndPlaneO, endN: m.EndPlaneN}
	if m.OuterRadius > 0 {
		c := m.LocateOffset.Rotate(m.RotationDeg * math.Pi / 180)
		b.rings = [][]exactSeg{weldCircle(c, m.OuterRadius)}
		if m.InnerRadius > 0 {
			b.rings = append(b.rings, reverseExactLoop(weldCircle(c, m.InnerRadius)))
		}
	} else {
		b.rings = [][]exactSeg{weldPolygon(ls.Outer)}
		for _, hole := range ls.Holes {
			b.rings = append(b.rings, weldPolygon(hole))
		}
	}
	return b
}

func weldPlate(frame Plane, z0, z1 float64, ring []exactSeg) weldBlank {
	n := frame.Normal()
	return weldBlank{frame: frame, rings: [][]exactSeg{ring},
		start: frame.Origin.Add(n.Scale(z0)), startN: n.Scale(-1),
		end: frame.Origin.Add(n.Scale(z1)), endN: n}
}

func sectionMinimum(ring []exactSeg, slope Vec2) float64 {
	minValue := math.Inf(1)
	for _, edge := range ring {
		minValue = min(minValue, edge.p0.Dot(slope))
		if edge.kind == 1 && angleOnArc(slope.Scale(-1).Angle(), edge.startAngle(), edge.sweep, 1e-10) {
			minValue = min(minValue, edge.center.Dot(slope)-edge.radius*slope.Len())
		}
	}
	return minValue
}

// Geometry and stock length are calculated before adding any machining
// allowance. Clipping a tube must retain both analytic cylinders.
func (b weldBlank) step() (ExactStep, float64, float64, error) {
	var empty ExactStep
	a, err := b.plane(b.start, b.startN, -1)
	if err != nil {
		return empty, 0, 0, err
	}
	z, err := b.plane(b.end, b.endN, 1)
	if err != nil {
		return empty, 0, 0, err
	}
	if len(b.rings) == 0 || len(b.rings[0]) < 2 {
		return empty, 0, 0, fmt.Errorf("缺少可识别的构件截面")
	}
	var area float64
	var moment Vec2
	for _, ring := range b.rings {
		s, v := ringMoments(ring)
		area += s
		moment = moment.Add(v)
	}
	outer := b.rings[0]
	slope := z.slope.Sub(a.slope)
	volume := area*(z.offset-a.offset) + moment.Dot(slope)
	if !isFinite(volume) || area <= 1e-8 || volume <= 1e-8 || z.offset-a.offset+sectionMinimum(outer, slope) < 1e-5 {
		return empty, 0, 0, fmt.Errorf("构件两端截面相交或没有有效材料")
	}
	lo := a.offset + sectionMinimum(outer, a.slope)
	hi := z.offset - sectionMinimum(outer, z.slope.Scale(-1))
	length := hi - lo
	header := []float64{ruledMember, 0, volume, 0}
	for i, cut := range []weldEnd{a, z} {
		if cut.slope.Len() <= 1e-12 {
			continue
		}
		if i == 0 {
			lo -= 1
		} else {
			hi += 1
		}
		o, n := cut.origin, cut.normal
		header[1]++
		header = append(header, o.X, o.Y, o.Z, n.X, n.Y, n.Z)
	}
	rows, err := sectionRows(b.frame, b.rings, []extrusionStation{{z: lo}, {z: hi}})
	if err != nil {
		return empty, 0, 0, err
	}
	values, err := encodeRuledContours(rows, 0)
	if err != nil {
		return empty, 0, 0, err
	}
	return ExactStep{Kind: exactRuledSolid, Values: append(header, values...)}, volume, length, nil
}

// Recipes are immutable and survive incremental rebuild checkpoints. A
// changed beam receives a new recipe, leaving earlier history untouched.
type weldRecipe struct {
	step                          ExactStep
	volume, previewVolume, length float64
	problem                       string
	owner                         string
	ends, normals                 [2]Vec3
}

func (m *WeldmentMemberRecord) recordBlank(blank weldBlank, mesh *Mesh, owner string) {
	step, volume, length, err := blank.step()
	r := &weldRecipe{step: step, volume: volume, length: length, previewVolume: mesh.Volume(), owner: owner}
	if m.Kind == "structural_member" {
		for i, suffix := range []string{":cap_start", ":cap_end"} {
			sf := mesh.Faces[makeFaceID(owner, m.ID+suffix)]
			r.ends[i], r.normals[i] = sf.Origin, sf.Normal
		}
	}
	if err != nil {
		r.problem = err.Error()
	} else if m.Kind == "structural_member" {
		m.CutLength = math.Round(length*100) / 100
	}
	m.recipe = r
}

func (m *WeldmentMemberRecord) exactBody() (ExactStep, error) {
	if m == nil || m.recipe == nil {
		return ExactStep{}, fmt.Errorf("精确焊件需要直线构件、解析端盖或平面角撑板")
	}
	if m.recipe.problem != "" {
		return ExactStep{}, fmt.Errorf("%s", m.recipe.problem)
	}
	return m.recipe.step, nil
}

// A trim can re-create several stock lengths and also append caps.
// First replace the affected members using the same support matching
// as other local edits, then append each new body independently.
func (b *BuildResult) captureWeldment(id string, before []*Mesh) {
	var edit *bodyEdit
	for i, m := range before {
		if m == b.Bodies[i] {
			continue
		}
		b.captureDetails(id, before, func(j int) (ExactStep, error) {
			if before[j] == b.Bodies[j] {
				return ExactStep{}, nil
			}
			member := findMemberByBodyIdx(b.Weldment, j)
			if member == nil || member.recipe == nil || member.recipe.owner != id {
				return ExactStep{}, fmt.Errorf("无法由截断面还原构件的切口")
			}
			return member.exactBody()
		})
		edit = b.bodyEdits[id]
		break
	}
	for i := len(before); i < len(b.Bodies); i++ {
		step, err := findMemberByBodyIdx(b.Weldment, i).exactBody()
		if err != nil {
			edit = &bodyEdit{problem: err.Error()}
			break
		}
		if edit == nil {
			edit = &bodyEdit{kind: step.Kind, values: step.Values}
		} else {
			edit.additional = append(edit.additional, step)
		}
	}
	b.rememberEdit(id, edit)
}

func (e *bodyEdit) following() []ExactStep {
	steps := slices.Clone(e.additional)
	for i := range steps {
		steps[i].Values = slices.Clone(steps[i].Values)
	}
	return steps
}

// Normal cuts yield circles. For an oblique cut the major axis of
// the ellipse lies along the projection of the tube axis onto the cap.
func (m *WeldmentMemberRecord) recordTubeCap(parent *WeldmentMemberRecord, frame Plane, z0, z1, radius, inset float64, mesh *Mesh, owner string) {
	n, d := frame.Normal(), parent.AxisDir.Unit()
	cosine := n.Dot(d)
	offset := parent.LocateOffset.Rotate(parent.RotationDeg * math.Pi / 180)
	p := parent.StartPt.Add(parent.FrameU.Scale(offset.X)).Add(parent.FrameV.Scale(offset.Y))
	center := frame.ToLocal(p.Add(d.Scale(frame.Origin.Sub(p).Dot(n) / cosine)))
	if radius-inset <= .2 {
		return
	}
	if n.Cross(d).Len() < 1e-8 {
		m.recordBlank(weldPlate(frame, z0, z1, weldCircle(center, radius-inset)), mesh, owner)
		m.CutLength = math.Round(200*(radius-inset)) / 100
		return
	}
	if math.Abs(inset) > 1e-7 {
		return
	} // The parallel curve of an ellipse is not an ellipse.
	major := radius / math.Abs(cosine)
	angle := V2(frame.XDir.Dot(d), frame.YDir.Dot(d)).Angle()
	frame.Origin = frame.Origin.Add(n.Scale(z0))
	profile := &Sketch{Plane: frame, Entities: []*Entity{{Kind: EntityEllipse, Pts: []Vec2{center}, Rx: major, Ry: radius, Rotation: angle, EndAngle: 2 * math.Pi}}}
	step, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "boss", Depth: z1 - z0}, profile)
	if err != nil {
		return
	}
	step.Kind = exactNewExtrude
	m.recipe = &weldRecipe{step: step, volume: math.Pi * major * radius * (z1 - z0), previewVolume: mesh.Volume(), owner: owner}
	m.CutLength = math.Round(200*major) / 100
}
