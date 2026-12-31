package cad

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
)

func (f *Feature) thicknessFaceIDs() []string {
	if len(f.FaceThickness) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(f.FaceThickness))
}

func (f *Feature) validateAdvancedSolidOptions() error {
	if f.TargetDatumID != "" {
		if err := f.validateDatumStop(); err != nil {
			return err
		}
	}
	if len(f.LoftContours) > 0 {
		if err := f.validateLoftContours(); err != nil {
			return err
		}
	}
	if len(f.FaceThickness) != 0 {
		if f.Kind != FeatShell || len(f.FaceThickness) > 2048 {
			return fmt.Errorf("自定义面壁厚仅适用于抽壳，最多 2048 个面")
		}
		for _, id := range f.thicknessFaceIDs() {
			if t := f.FaceThickness[id]; id == "" || !isFinite(t) || t <= 0 {
				return fmt.Errorf("请指定保留面标识和大于 0 的自定义壁厚")
			}
		}
	}
	if n := len(f.RadiusStations); n != 0 {
		if f.Kind != FeatFillet || f.FilletType != "variable" || n < 2 || n > 16 {
			return fmt.Errorf("多点半径仅适用于变量圆角，需指定 2 至 16 个半径（含两端）")
		}
		for i, r := range f.RadiusStations {
			if !isFinite(r) || r <= 0 {
				return fmt.Errorf("变量圆角第 %d 个半径必须大于 0", i+1)
			}
		}
	}
	if f.EndScale != 0 && f.Kind != FeatSweep {
		return fmt.Errorf("末端比例仅适用于轮廓扫描")
	}
	if f.controlledLoft() {
		return f.validateLoftEnds()
	}
	if f.naturalLoft() {
		if f.Ruled || f.PathSketchID != "" || f.PathCurveID != "" || (f.Kind != FeatBoundary && len(f.GuideSketchIDs) > 0) || f.TwistDeg != 0 || f.Thin || f.Through || f.Draft != 0 || f.Draft2 != 0 || f.Reverse || f.TrimPlane != "" || f.TrimOffset != 0 {
			return fmt.Errorf("自然三次放样不支持引导线、直纹、扭转、反向、拔模、剪裁或薄壁")
		}
		if f.Kind == FeatLoft || f.Kind == FeatBoundary {
			return f.validateRuled()
		}
		return nil
	}
	if f.LoftContinuity != "" {
		return fmt.Errorf("端部条件仅支持无引导线平滑放样的法向或零曲率模式")
	}
	return nil
}

// wallPick is a transient analytic support on the feature's input.
// Its radius is rebuilt, never persisted as a stale dimension on FaceRef.
type wallPick struct {
	FaceRef
	radius float64
}

func shellWall(g FaceGroup) wallPick {
	p := wallPick{FaceRef: FaceRef{TopoID: g.ID, SurfaceKind: g.SurfaceKind, Point: g.Origin, Normal: g.Normal}}
	if g.SurfaceKind == SurfaceCylinder {
		p.radius = g.Radius
	}
	return p
}

func shellSupports(t *Tessellation) bool {
	if t == nil {
		return false
	}
	for _, g := range t.FaceGroups {
		if g.Planar && g.SurfaceKind == SurfacePlane || g.SurfaceKind == SurfaceCylinder && g.Radius > 1e-6 {
			continue
		}
		return false
	}
	return true
}

// Resolve overrides against the same prefix as the removed faces. Never
// silently use the default thickness when an ID has been lost or split.
func (f *Feature) shellOverrides(set topologySet, selected [][]FaceRef, aliases map[TopoID]TopoID) ([]map[TopoID]float64, []wallPick, error) {
	overrides := make([]map[TopoID]float64, len(selected))
	if len(f.FaceThickness) == 0 {
		return overrides, nil, nil
	}
	// Multiple inputs are grouped by captureShell before calling hollowStep.
	var walls []wallPick
	if len(set) == 1 && shellSupports(set[0]) {
		walls = make([]wallPick, 0, len(f.FaceThickness))
	}
	for _, id := range f.thicknessFaceIDs() {
		live := TopoID(id)
		if next, changed := aliases[live]; changed {
			if next == "" {
				return nil, nil, fmt.Errorf("自定义壁厚面 %s 已删除或分裂", id)
			}
			live = next
		}
		fg, i, err := set.face(live)
		if err != nil {
			return nil, nil, fmt.Errorf("自定义壁厚：%w", err)
		}
		if !f.shellTarget(i, selected) {
			return nil, nil, fmt.Errorf("面 %s 所属实体未参与抽壳", id)
		}
		if overrides[i] == nil {
			overrides[i] = make(map[TopoID]float64)
		}
		if _, duplicate := overrides[i][fg.ID]; duplicate || slices.ContainsFunc(selected[i], func(open FaceRef) bool { return open.TopoID == fg.ID }) {
			return nil, nil, fmt.Errorf("自定义壁厚面 %s 重复或与开口重叠", id)
		}
		overrides[i][fg.ID] = f.FaceThickness[id]
		if walls != nil {
			wall := shellWall(fg)
			wall.TopoID = TopoID(id) // hollowStep reads the thickness by its stored key
			walls = append(walls, wall)
		}
	}
	return overrides, walls, nil
}

func (res *BuildResult) rememberWalls(id string, walls []wallPick) {
	if len(walls) == 0 {
		return
	}
	if res.wallPicks == nil {
		res.wallPicks = make(map[string][]wallPick)
	}
	res.wallPicks[id] = walls
}

// The shared cubic Hermite slopes are in units of one station interval.
// On each interval the radius stays between its endpoint values; local
// extrema have zero slope.
func stationSlopes(stations []float64) []float64 {
	slopes := make([]float64, len(stations))
	last := len(stations) - 1
	slopes[0] = stations[1] - stations[0]
	slopes[last] = stations[last] - stations[last-1]
	for i := 1; i < last; i++ {
		a, b := stations[i]-stations[i-1], stations[i+1]-stations[i]
		if a > 0 && b > 0 || a < 0 && b < 0 {
			if math.Abs(a) > math.Abs(b) {
				a, b = b, a
			}
			slopes[i] = a / (0.5 + 0.5*a/b)
		}
	}
	return slopes
}

// Old three-radius features use a quadratic passing through the value
// at t=.5. Convert it exactly to the same cubic basis as station fillets,
// including its derivatives. Subdivision can keep all the poles positive
// when the middle control point of a positive quadratic is negative.
func (f *Feature) filletLaw() (stations, slopes []float64, maxRadius float64) {
	if len(f.RadiusStations) >= 2 {
		return f.RadiusStations, stationSlopes(f.RadiusStations), slices.Max(f.RadiusStations)
	}
	a, m, b := f.RadiusStart, f.RadiusMid, f.RadiusEnd
	if a == 0 {
		a = b
	}
	if b == 0 {
		b = a
	}
	if m == 0 {
		m = (a + b) / 2
	}
	if !(a > 0 && b > 0 && m > 0) || !isFinite(a+m+b) {
		return nil, nil, 0
	}
	c := 2*m - (a+b)*.5
	radius := func(t float64) float64 { return a*(1-t)*(1-t) + 2*c*t*(1-t) + b*t*t }
	lo, hi := min(a, b), max(a, b)
	if k := a + b - 2*c; k != 0 {
		if t := (a - c) / k; t > 0 && t < 1 {
			lo, hi = min(lo, radius(t)), max(hi, radius(t))
		}
	}
	if lo < 1e-3 { // Old files clamp this part of the curve in the mesh.
		return nil, nil, 0
	}
	for _, segments := range []int{2, 4, 8, 15} {
		stations, slopes = make([]float64, segments+1), make([]float64, segments+1)
		ok := true
		for i := range stations {
			t := float64(i) / float64(segments)
			stations[i] = radius(t)
			slopes[i] = 2 * ((1-t)*(c-a) + t*(b-c)) / float64(segments)
			if i > 0 && stations[i]-slopes[i]/3 <= 1e-6 || i < segments && stations[i]+slopes[i]/3 <= 1e-6 {
				ok = false
				break
			}
		}
		if ok {
			return stations, slopes, hi
		}
	}
	return nil, nil, 0
}

func stationRadii(stations, slopes []float64) []float64 {
	last := len(stations) - 1
	const steps = 8
	radii := make([]float64, 0, last*steps+1)
	for i := 0; i < last; i++ {
		for j := 0; j < steps; j++ {
			t := float64(j) / steps
			s := t * t * (3 - 2*t)
			radii = append(radii, (1-s)*stations[i]+s*stations[i+1]+t*(1-t)*((1-t)*slopes[i]-t*slopes[i+1]))
		}
	}
	return append(radii, stations[last])
}

// The selected logical edge runs Start to End. Structural edges may be
// reversed to keep adjacent face normals in winding order.
func applyStationFillet(ctx context.Context, f *Feature, res *BuildResult, hits []detailEdge, refs []EdgeRef) (*Mesh, error) {
	picks := make([]detailPick, len(hits))
	exactable := true
	stations, slopes, maxR := f.filletLaw()
	if stations == nil {
		return nil, fmt.Errorf("请使用正半径，起中止半径生成的曲线不能接近或穿过零")
	}
	legacy := len(f.RadiusStations) == 0
	for i, h := range hits {
		if h.curve != nil {
			return nil, fmt.Errorf("多点变量圆角仅支持直边")
		}
		e := h.straight
		picks[i] = detailPick{body: h.body, kind: "line", a: refs[i].A, b: refs[i].B, d1: maxR}
		if legacy { // Preserve the original structural winding for old files.
			picks[i].a, picks[i].b = e.Ref.A, e.Ref.B
		}
		if exactable {
			a, b := res.Bodies[h.body].Faces[e.first], res.Bodies[h.body].Faces[e.second]
			exactable = refs[i].TopoID != "" && a.Planar && b.Planar && math.Abs(e.N1.Dot(e.N2)) < .999
		}
	}
	if err := checkSetbacks(res.Bodies, hits, picks, true); err != nil {
		return nil, err
	}
	bodies := slices.Clone(res.Bodies)
	effect := &Mesh{}
	for i, h := range hits {
		radii := stationRadii(stations, slopes)
		if !legacy && refs[i].Dir().Dot(h.straight.Ref.Dir()) < 0 {
			slices.Reverse(radii)
		}
		// A fill must stop at the actual ends, or it leaves two protrusions.
		if h.straight.Convex {
			radii = append(append([]float64{radii[0]}, radii...), radii[len(radii)-1])
		}
		tool := variableFilletMesh(h.straight, radii, f.ID, true)
		if !CheckGeometry([]*Mesh{tool}).Valid {
			return nil, fmt.Errorf("第 %d 条边线无法生成变量圆角", i+1)
		}
		retagMeshFeature(tool, f.ID, fmt.Sprintf("e%d", i))
		body := bodies[h.body]
		var result *Mesh
		if h.straight.Convex {
			result, _ = refineBooleanContext(ctx, body, tool, boolSubtract)
		} else {
			result, _ = refineBooleanContext(ctx, body, tool, boolUnion)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		delta := body.Volume() - result.Volume()
		if !h.straight.Convex {
			delta = -delta
		}
		if check := CheckGeometry([]*Mesh{result}); !check.Valid || delta <= 1e-7 || delta > tool.Volume()+1e-6 {
			return nil, fmt.Errorf("第 %d 条边线的变量圆角无效，请调整半径或选边", i+1)
		}
		bodies[h.body] = result
		effect.Append(tool)
	}
	res.Bodies, f.Edges = bodies, refs
	if exactable {
		if res.detailPicks == nil {
			res.detailPicks = make(map[string][]detailPick)
		}
		res.detailPicks[f.ID] = picks
	}
	return effect, nil
}

// Sampling only the original path vertices turns a 360° twist along a
// straight line into no twist at all. Keep each original vertex and limit
// the twist between consecutive sections, including the closing interval.
func sampledSweepPath(world []Vec3, closed bool, opts SweepOptions, regions []LoopSet) ([]Vec3, error) {
	if len(world) < 2 {
		return nil, fmt.Errorf("扫描路径太短")
	}
	if opts.EndScale != 0 && (!isFinite(opts.EndScale) || opts.EndScale < 0.01 || opts.EndScale > 100) {
		return nil, fmt.Errorf("扫描末端比例需在 0.01 至 100 范围内")
	}
	if closed && opts.EndScale != 0 && opts.EndScale != 1 {
		return nil, fmt.Errorf("变截面扫描需要开放路径")
	}
	twist := math.Abs(opts.TwistDeg)
	if !isFinite(twist) || twist > 3600 {
		return nil, fmt.Errorf("扫描扭转角需在 ±3600° 范围内")
	}
	if closed && math.Abs(math.Remainder(twist, 360)) > 1e-6 {
		return nil, fmt.Errorf("闭合路径的扭转角必须为 360° 的整数倍")
	}
	profileSize := 0
	for _, region := range regions {
		profileSize += len(region.Outer)
		for _, hole := range region.Holes {
			profileSize += len(hole)
		}
	}
	const angleStep = 3.
	if profileSize == 0 || len(world)+int(math.Ceil(twist/angleStep)) > 500000/profileSize {
		return nil, fmt.Errorf("扫描网格过大，请简化轮廓或路径")
	}
	if twist <= 1e-6 && opts.EndScale == 0 {
		return world, nil
	}
	n := len(world) - 1
	if closed {
		n++
	}
	total := 0.
	for i := 0; i < n; i++ {
		d := world[i].Dist(world[(i+1)%len(world)])
		if !isFinite(d) || d < 1e-7 {
			return nil, fmt.Errorf("扫描路径含无效线段")
		}
		total += d
	}
	if twist <= angleStep {
		return world, nil
	}
	out := make([]Vec3, 0, len(world)+int(math.Ceil(twist/angleStep)))
	for i := 0; i < n; i++ {
		a, b := world[i], world[(i+1)%len(world)]
		steps := max(1, int(math.Ceil(twist/angleStep*a.Dist(b)/total)))
		for j := 0; j < steps; j++ {
			out = append(out, a.Add(b.Sub(a).Scale(float64(j)/float64(steps))))
		}
	}
	if !closed {
		out = append(out, world[n])
	}
	return out, nil
}

// Interpolate transverse offsets while advancing linearly along the section
// normal. A cubic smoothstep gives zero transverse speed at both ends. Its
// quintic counterpart also has zero acceleration, matching straight tangent
// extensions with zero curvature. This is a sampled mesh, not an OCCT patch.
func controlledLoftRings(a, b []Vec3, plane Plane, mode string) ([][]Vec3, error) {
	lo, hi := make([]Vec2, len(a)), make([]Vec2, len(b))
	for i := range a {
		lo[i], hi[i] = plane.ToLocal(a[i]), plane.ToLocal(b[i])
	}
	// Smoothstep spans [0,1] monotonically, so the same strip guard
	// detects intermediate transverse crossings for both modes.
	if err := validateRuledStrip(lo, hi, true); err != nil {
		return nil, fmt.Errorf("端部控制放样：%w", err)
	}
	const steps = 32
	rings := make([][]Vec3, steps+1)
	rings[0], rings[steps] = a, b
	normal := plane.Normal()
	axial := normal.Scale(b[0].Sub(a[0]).Dot(normal))
	for j := 1; j < steps; j++ {
		t := float64(j) / steps
		s := t * t * (3 - 2*t)
		if mode == "curvature" {
			s = t * t * t * (10 + t*(-15+6*t))
		}
		rings[j] = make([]Vec3, len(a))
		for i := range a {
			rings[j][i] = a[i].Add(axial.Scale(t)).Add(b[i].Sub(a[i]).Sub(axial).Scale(s))
		}
	}
	return rings, nil
}
