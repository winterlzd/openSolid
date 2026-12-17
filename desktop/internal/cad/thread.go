package cad

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const exactThreadBody int32 = 32

// StandardThreadPitch returns the nominal major diameter and pitch in mm.
// Explicit metric pitches and unified TPI designations remain exact in mm.
func StandardThreadPitch(standard, size string) (float64, float64, bool) {
	key := strings.ToUpper(strings.TrimSpace(size))
	key = strings.NewReplacer("×", "X", " ", "", `"`, "").Replace(key)
	if strings.HasPrefix(key, "M") {
		main, custom, hasPitch := strings.Cut(strings.TrimPrefix(key, "M"), "X")
		d, err := strconv.ParseFloat(main, 64)
		if err != nil || !isFinite(d) || d <= 0 || d > 1000 {
			return 0, 0, false
		}
		if hasPitch {
			pitch, err := strconv.ParseFloat(custom, 64)
			if err != nil || !isFinite(pitch) || pitch <= 0 || pitch >= d {
				return 0, 0, false
			}
			return d, pitch, true
		}
		if row, ok := lookupMetricRow(key); ok {
			return row.nomDia, row.pitch, true
		}
		metric := map[float64]float64{
			1: .25, 1.2: .25, 1.4: .3, 1.6: .35, 1.8: .35, 2: .4, 2.2: .45, 2.5: .45, 3: .5, 3.5: .6, 4: .7, 4.5: .75, 5: .8, 6: 1, 7: 1,
			8: 1.25, 9: 1.25, 10: 1.5, 11: 1.5, 12: 1.75, 14: 2, 16: 2, 18: 2.5, 20: 2.5, 22: 2.5, 24: 3, 27: 3, 30: 3.5, 33: 3.5, 36: 4,
			39: 4, 42: 4.5, 45: 4.5, 48: 5, 52: 5, 56: 5.5, 60: 5.5, 64: 6}
		if pitch, ok := metric[d]; ok {
			return d, pitch, true
		}
		return 0, 0, false
	}
	for _, suffix := range []string{"UNC", "UNF", "UNEF"} {
		if strings.HasSuffix(key, suffix) {
			key = strings.TrimSuffix(key, suffix)
			standard = suffix
			break
		}
	}
	main, tpiText, explicit := strings.Cut(key, "-")
	inch := map[string]float64{"#0": .060, "#1": .073, "#2": .086, "#3": .099, "#4": .112, "#5": .125, "#6": .138, "#8": .164, "#10": .190, "#12": .216, "1/4": .25, "5/16": .3125, "3/8": .375, "7/16": .4375, "1/2": .5, "9/16": .5625, "5/8": .625, "3/4": .75, "7/8": .875, "1": 1}
	nominal, ok := inch[main]
	if !ok {
		return 0, 0, false
	}
	var tpi int
	if explicit {
		tpi, _ = strconv.Atoi(tpiText)
	} else if strings.Contains(strings.ToUpper(standard), "UNEF") {
		return 0, 0, false
	} else if strings.Contains(strings.ToUpper(standard), "UNF") {
		tpi = map[string]int{"#0": 80, "#1": 72, "#2": 64, "#3": 56, "#4": 48, "#5": 44, "#6": 40, "#8": 36, "#10": 32, "#12": 28, "1/4": 28, "5/16": 24, "3/8": 24, "7/16": 20, "1/2": 20, "9/16": 18, "5/8": 18, "3/4": 16, "7/8": 14, "1": 12}[main]
	} else {
		tpi = map[string]int{"#1": 64, "#2": 56, "#3": 48, "#4": 40, "#5": 40, "#6": 32, "#8": 32, "#10": 24, "#12": 24, "1/4": 20, "5/16": 18, "3/8": 16, "7/16": 14, "1/2": 13, "9/16": 12, "5/8": 11, "3/4": 10, "7/8": 9, "1": 8}[main]
	}
	if tpi < 4 || tpi > 256 {
		return 0, 0, false
	}
	return nominal * 25.4, 25.4 / float64(tpi), true
}

type threadWall struct {
	index          int
	face           FaceRef
	center, axis   Vec3
	radius, height float64
	inward         bool
}

// A saved selector must never silently jump to a different shaft or bore.
func findThreadWall(bodies []*Mesh, refs []FaceRef) (threadWall, error) {
	var wall threadWall
	if len(refs) > 1 {
		return wall, fmt.Errorf("螺纹只接受一个圆柱面")
	}
	var target TopoID
	if len(refs) == 1 {
		target = refs[0].TopoID
	}
	found := false
	for i, body := range bodies {
		if body == nil {
			continue
		}
		t := body.BuildTessellation("thread")
		for _, face := range t.FaceGroups {
			if target != "" && target != face.ID || face.SurfaceKind != SurfaceCylinder || face.Radius <= 1e-5 {
				continue
			}
			if found || face.Disconnected || face.ID == "" {
				return wall, fmt.Errorf("螺纹支撑面不唯一，请指定连通圆柱的面 ID")
			}
			n := face.Normal.Unit()
			if n.Len() < .99 {
				return wall, fmt.Errorf("螺纹的圆柱轴线无效")
			}
			lo, hi := math.Inf(1), math.Inf(-1)
			for k := 9 * face.TriStart; k < 9*(face.TriStart+face.TriCount); k += 3 {
				p := V3(t.Positions[k], t.Positions[k+1], t.Positions[k+2])
				z := p.Sub(face.Origin).Dot(n)
				lo, hi = min(lo, z), max(hi, z)
			}
			wall.index, wall.axis, wall.radius, wall.height = i, n, face.Radius, hi-lo
			wall.center = face.Origin.Add(n.Scale(.5 * (lo + hi)))
			wall.face = FaceRef{TopoID: face.ID, Point: face.Origin, Normal: n, SurfaceKind: SurfaceCylinder}
			inward, err := inwardCylinder(t, face, AxisAlignedPlane(wall.center, n))
			if err != nil {
				return wall, err
			}
			wall.inward = inward
			found = true
		}
	}
	if !found {
		return wall, fmt.Errorf("螺纹圆柱面已丢失、被分割或不再是圆柱面")
	}
	return wall, nil
}

// Tooth dimensions are in an axial section. 'land' is the half-width
// at nominal radius. The extension into stock follows the same 60° flanks.
type threadForm struct {
	frame                              Plane
	radius, length, pitch, lead, phase float64
	height, land, tip, overlap         float64
	starts                             int
	inward, cut, left                  bool
}

func threadGeometry(w threadWall, f *Feature) (threadForm, error) {
	g := threadForm{radius: w.radius, starts: f.ThreadStarts, inward: w.inward, left: f.ThreadLeftHand,
		cut: f.ThreadOp == "cut" || f.ThreadOp == "" && f.Op == "cut", pitch: f.ThreadPitch, length: f.Depth}
	if g.starts < 1 || g.starts > 8 || !isFinite(f.ThreadPhase) || !isFinite(f.ThreadStartOffset) || f.ThreadStartOffset < 0 {
		return g, fmt.Errorf("螺纹需 1 至 8 头、有限相位和非负起始偏移")
	}
	if f.ThreadOp != "" && f.ThreadOp != "cut" && f.ThreadOp != "extrude" {
		return g, fmt.Errorf("螺纹方式应为 cut 或 extrude")
	}
	if g.pitch == 0 && strings.TrimSpace(f.ThreadSize) != "" {
		var ok bool
		_, g.pitch, ok = StandardThreadPitch(f.ThreadStandard, f.ThreadSize)
		if !ok {
			return g, fmt.Errorf("无法识别螺纹规格 %q，请指定螺距", f.ThreadSize)
		}
	}
	if !isFinite(g.pitch) || g.pitch < .01 || g.pitch > w.radius {
		return g, fmt.Errorf("螺距需在 0.01 mm 至支撑半径之间")
	}
	available := w.height - f.ThreadStartOffset
	if g.length == 0 {
		g.length = .75 * available
	}
	if !isFinite(g.length) || g.length < .5*g.pitch || g.length > available+1e-6 {
		return g, fmt.Errorf("螺纹长度至少为半个螺距，且加上偏移不能超过圆柱长 %.6g mm", w.height)
	}
	if g.length/g.pitch > 128+1e-8 {
		return g, fmt.Errorf("单个实体螺纹最多支持 128 个螺距，请缩短螺纹长度")
	}
	g.lead = g.pitch * float64(g.starts)
	g.phase = math.Remainder(f.ThreadPhase, 360) * math.Pi / 180
	// ISO basic profile: fundamental triangle height sqrt(3)P/2,
	// truncated P/8 crest and P/4 root, radial engagement 5H/8.
	g.height = 5 * math.Sqrt(3) * g.pitch / 16
	g.land, g.tip = 3*g.pitch/8, g.pitch/16
	if g.cut != g.inward {
		g.height = -g.height
		g.land, g.tip = 7*g.pitch/16, g.pitch/8
	}
	g.overlap = math.Copysign(.06*g.pitch, g.height)
	axis := w.axis
	if !f.Reverse {
		axis = axis.Scale(-1)
	}
	start := w.center.Add(axis.Scale(f.ThreadStartOffset - w.height/2))
	g.frame = PlaneFromNormalHint(start, axis, AxisAlignedPlane(w.center, w.axis).XDir)
	return g, nil
}

// BuildThread keeps the original public mesh API for callers without a
// live native history.
func BuildThread(bodies []*Mesh, f *Feature) ([]*Mesh, *Mesh, error) {
	return buildThread(bodies, f, nil)
}

func buildThread(bodies []*Mesh, f *Feature, res *BuildResult) ([]*Mesh, *Mesh, error) {
	wall, err := findThreadWall(bodies, f.TargetFaces)
	if err != nil {
		return nil, nil, err
	}
	if f.ThreadStarts == 0 {
		if res != nil {
			res.rememberEdit(f.ID, &bodyEdit{problem: "旧版螺纹保留原有方向和牙型，指定头数后可精确重建"})
		}
		return legacyThread(bodies, f, wall)
	}
	g, err := threadGeometry(wall, f)
	if err != nil {
		return nil, nil, err
	}
	f.TargetFaces = []FaceRef{wall.face}
	if res != nil {
		res.captureDetails(f.ID, bodies, func(i int) (ExactStep, error) {
			if i != wall.index {
				return ExactStep{}, nil
			}
			dir, x, c := g.frame.Normal(), g.frame.XDir, wall.center
			p := []float64{c.X, c.Y, c.Z, dir.X, dir.Y, dir.Z, x.X, x.Y, x.Z, g.radius, wall.height, f.ThreadStartOffset,
				g.length, g.pitch, float64(g.starts), g.phase, 0, 0, 0}
			if g.left {
				p[16] = 1
			}
			if g.cut {
				p[17] = 1
			}
			if g.inward {
				p[18] = 1
			}
			return ExactStep{Kind: exactThreadBody, Values: p}, nil
		})
	}
	out := slices.Clone(bodies)
	tool := &Mesh{}
	for i := 0; i < g.starts; i++ {
		tooth, err := g.mesh(f.ID, i)
		if err != nil {
			return nil, nil, err
		}
		tool.Append(tooth)
	}
	if g.cut {
		out[wall.index] = Subtract(out[wall.index], tool)
	} else {
		out[wall.index] = Union(out[wall.index], tool)
	}
	return out, tool, nil
}

// Clip the helical strip in the (axial travel, profile offset) domain.
// The start and end cuts use the same intersections as the four flanks.
// No tooth runs outside the requested machining interval.
func (g threadForm) mesh(id string, start int) (*Mesh, error) {
	phase := g.phase + 2*math.Pi*float64(start)/float64(g.starts)
	sign := 1.
	if g.left {
		sign = -1
	}
	outer := g.land + math.Abs(g.overlap)/math.Sqrt(3)
	base, tip := g.radius-g.overlap, g.radius+g.height
	profile := [4]Vec2{{base, -outer}, {tip, -g.tip}, {tip, g.tip}, {base, outer}}
	// Limit the chord sag relative to engagement at the root.
	n := int(math.Ceil((g.length + 2*outer) / g.lead * max(48, math.Pi*math.Sqrt(g.radius/math.Abs(g.overlap)))))
	if n < 6 {
		n = 6
	}
	if n*g.starts > 20000 {
		return nil, fmt.Errorf("螺纹半径与螺距之比过大，无法稳定离散")
	}
	at := func(travel, r float64) Vec2 {
		sin, cos := math.Sincos(phase + sign*2*math.Pi*travel/g.lead)
		return V2(r*cos, r*sin)
	}
	step := (g.length + 2*outer) / float64(n)
	mesh := &Mesh{Faces: map[TopoID]FaceSurface{}}
	axis := g.frame.Normal()
	name := func(label string) TopoID { return makeFaceID(id, fmt.Sprintf("thread_%d_%s", start, label)) }
	// Each corner stores travel (X), radius (Y), and axial coordinate (Z).
	world := func(q Vec3) Vec3 { return g.frame.ToWorld(at(q.X, q.Y)).Add(axis.Scale(q.Z)) }
	clip := func(poly []Vec3, z, side float64) []Vec3 {
		out := make([]Vec3, 0, 6)
		for k, p := range poly {
			q := poly[(k+1)%len(poly)]
			a, b := side*(p.Z-z), side*(q.Z-z)
			if a >= -1e-9 {
				out = append(out, p)
			}
			if a > 1e-9 && b < -1e-9 || b > 1e-9 && a < -1e-9 {
				v := p.Add(q.Sub(p).Scale(a / (a - b)))
				v.Z = z
				out = append(out, v)
			}
		}
		return out
	}
	add := func(a, b, c Vec3, fid TopoID) {
		if b.Sub(a).Cross(c.Sub(a)).Len() < 1e-12 {
			return
		}
		k := len(mesh.Verts)
		mesh.Verts = append(mesh.Verts, a, b, c)
		mesh.Tris = append(mesh.Tris, Tri{k, k + 1, k + 2})
		mesh.FaceIDs = append(mesh.FaceIDs, fid)
	}
	for k, a := range profile {
		b := profile[(k+1)%4]
		fid := name(fmt.Sprintf("side%d", k))
		sf := FaceSurface{ID: fid, FeatureID: id, Kind: SurfaceGeneral}
		if a.X == b.X {
			sf.Kind, sf.Origin, sf.Normal, sf.Radius = SurfaceCylinder, g.frame.Origin, axis, a.X
		}
		mesh.Faces[fid] = sf
		for i := 0; i < n; i++ {
			t := -outer + step*float64(i)
			poly := []Vec3{{t, a.X, t + a.Y}, {t, b.X, t + b.Y}, {t + step, b.X, t + step + b.Y}, {t + step, a.X, t + step + a.Y}}
			if t < outer {
				poly = clip(poly, 0, 1)
			}
			if t+step > g.length-outer {
				poly = clip(poly, g.length, -1)
			}
			for j := 2; j < len(poly); j++ {
				add(world(poly[0]), world(poly[j-1]), world(poly[j]), fid)
			}
		}
	}
	for k, z := range []float64{0, g.length} {
		fid := name(fmt.Sprintf("cap%d", k))
		pl := g.frame
		pl.Origin = pl.Origin.Add(axis.Scale(z))
		mesh.Faces[fid] = FaceSurface{ID: fid, FeatureID: id, Origin: pl.Origin, Kind: SurfacePlane, Planar: true, Normal: axis.Scale(float64(2*k - 1))}
		var loop []Vec2
		for j, a := range profile {
			b := profile[(j+1)%4]
			t0, t1 := z-a.Y, z-b.Y
			loop = append(loop, at(t0, a.X))
			for i := 0; i <= n; i++ {
				u := i
				if t1 < t0 {
					u = n - i
				}
				t := step*float64(u) - outer
				if t <= min(t0, t1)+1e-9 || t >= max(t0, t1)-1e-9 {
					continue
				}
				loop = append(loop, at(t, a.X+(b.X-a.X)*(t-t0)/(t1-t0)))
			}
		}
		// The low cap traverses the profile backwards, the high cap
		// forwards. Its angular winding also depends on cut side and hand.
		flip := (SignedArea(loop) > 0) == (k == 0)
		for _, tri := range triangulateLoops([][]Vec2{loop}) {
			if flip {
				tri[1], tri[2] = tri[2], tri[1]
			}
			add(pl.ToWorld(tri[0]), pl.ToWorld(tri[1]), pl.ToWorld(tri[2]), fid)
		}
	}
	mesh = mesh.Weld(1e-7)
	mesh.Orient()
	if d := mesh.Diagnose(); d.OpenEdges != 0 || d.NonManifoldEdges != 0 || d.Volume <= 1e-9 {
		return nil, fmt.Errorf("螺纹工具未闭合，请检查螺距和端部")
	}
	return mesh, nil
}
