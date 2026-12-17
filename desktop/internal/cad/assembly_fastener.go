package cad

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// FastenerOptions selects the pilot component and optional cylindrical face
// IDs. HeadDirection is a world vector pointing to the desired head side.
type FastenerOptions struct {
	ComponentID   string      `json:"componentId"`
	BoreIDs       []TopoID    `json:"boreIds,omitempty"`
	HeadDirection Vec3        `json:"headDirection,omitempty"`
	Kind          ToolboxKind `json:"kind,omitempty"`
	Washers       string      `json:"washers,omitempty"`
	Size          string      `json:"size,omitempty"`
	Length        float64     `json:"length,omitempty"`
	ExtraThreads  int         `json:"extraThreads,omitempty"`
}

type FastenerBore struct {
	ComponentID string  `json:"componentId"`
	BoreID      TopoID  `json:"boreId"`
	Diameter    float64 `json:"diameter"`
	Thickness   float64 `json:"thickness"`
}
type FastenerItem struct {
	Role string      `json:"role"`
	Spec ToolboxSpec `json:"spec"`
	ID   string      `json:"id,omitempty"`
	seat fastenerSeat
	lift float64
}
type FastenerSet struct {
	BoreID         TopoID         `json:"boreId"`
	HeadPoint      Vec3           `json:"headPoint"`
	HeadDirection  Vec3           `json:"headDirection"`
	Stack          []FastenerBore `json:"stack"` // head to nut
	Grip           float64        `json:"grip"`
	RequiredLength float64        `json:"requiredLength"`
	Protrusion     float64        `json:"protrusion"`
	Parts          []FastenerItem `json:"parts"`
}
type FastenerSkip struct {
	BoreID TopoID `json:"boreId"`
	Reason string `json:"reason"`
}
type FastenerPlan struct {
	ComponentID string         `json:"componentId"`
	Sets        []FastenerSet  `json:"sets"`
	Skipped     []FastenerSkip `json:"skipped,omitempty"`
	PartCount   int            `json:"partCount"`
}

type fastenerSeat struct {
	mount         *DrillMount
	point, normal Vec3
	axis, plane   MateRef
	land          float64 // uninterrupted seat radius
}
type fastenerHole struct {
	FastenerBore
	ends [2]fastenerSeat
}

func fastenerFace(rc *ResolvedComponent, f FaceGroup) MateRef {
	r := mateFaceRef(rc.Comp.ID, f)
	if rc.OwnerID != "" {
		return inRigidFrame(r, rc.OwnerID, strings.TrimPrefix(rc.Comp.ID, rc.OwnerID+"/"), rc.RelativePose)
	}
	return r
}

// Account for outer edges, adjacent holes, slots and raised bosses. For
// non-circular chains the displayed chords give a conservative seat estimate.
func availableLand(t *Tessellation, rim EdgeGroup, plane TopoID) float64 {
	best := math.Inf(1)
	for _, e := range t.EdgeGroups {
		if e.ID == rim.ID || !slices.Contains(e.FaceIDs[:], plane) {
			continue
		}
		if e.CurveKind == "circle" {
			best = math.Min(best, math.Abs(e.Center.Dist(rim.Center)-e.Radius))
			continue
		}
		prev := e.Start
		for _, p := range e.Points {
			best = math.Min(best, closestPointOnSegment(prev, p, rim.Center).Dist(rim.Center))
			prev = p
		}
		best = math.Min(best, closestPointOnSegment(prev, e.End, rim.Center).Dist(rim.Center))
	}
	if !isFinite(best) {
		return 0
	}
	return best
}

func fastenerHoles(rc *ResolvedComponent) []fastenerHole {
	var holes []fastenerHole
	if rc.Comp.Suppressed || rc.Comp.ToolboxSpec != nil || rc.IsPattern || rc.ConfigurationError != "" {
		return holes
	}
	for i, t := range rc.LocalTess {
		if t == nil || i >= len(rc.LocalMeshes) || rc.LocalMeshes[i] == nil {
			continue
		}
		m := rc.LocalMeshes[i]
		signs := computeSurfaceRadialSigns(m, m.faceNormals())
		planes := map[TopoID]FaceGroup{}
		rims := map[TopoID][]EdgeGroup{}
		for _, f := range t.FaceGroups {
			if f.Planar && !f.Disconnected {
				planes[f.ID] = f
			}
		}
		for _, e := range t.EdgeGroups {
			for _, id := range e.FaceIDs {
				if signs[id] < 0 {
					rims[id] = append(rims[id], e)
				}
			}
		}
		for _, f := range t.FaceGroups {
			if f.SurfaceKind != SurfaceCylinder || f.Disconnected || signs[f.ID] >= 0 || len(rims[f.ID]) != 2 || f.ID == "" {
				continue
			}
			if rc.PartDoc != nil {
				if src := rc.PartDoc.Feature(f.FeatureID); src != nil && src.HoleType == "tap" {
					continue
				}
			}
			var h fastenerHole
			h.ComponentID, h.BoreID, h.Diameter = rc.Comp.ID, f.ID, 2*f.Radius
			var mount *DrillMount
			for _, op := range rc.assemblyOps {
				if op.Owner == f.FeatureID {
					mount = &DrillMount{FeatureID: f.FeatureID, ComponentID: rc.Comp.ID}
					break
				}
			}
			pose := rc.Comp.Pose
			for j, e := range rims[f.ID] {
				if e.Ambiguous || e.CurveKind != "circle" || math.Abs(e.Radius-f.Radius) > 1e-4 {
					continue
				}
				id := e.FaceIDs[0]
				if id == f.ID {
					id = e.FaceIDs[1]
				}
				p, ok := planes[id]
				if !ok || id == "" || math.Abs(p.Normal.Dot(f.Normal)) < 1-1e-7 {
					continue
				}
				h.ends[j] = fastenerSeat{mount: mount, point: pose.TransformPoint(e.Center), normal: pose.TransformDir(p.Normal).Unit(), axis: fastenerFace(rc, f), plane: fastenerFace(rc, p), land: availableLand(t, e, id)}
			}
			// Both seats must face out of the stack. A blind bottom faces the opening.
			delta := h.ends[0].point.Sub(h.ends[1].point)
			if delta.Unit().Dot(h.ends[0].normal) < 1-1e-7 || delta.Unit().Dot(h.ends[1].normal) > -1+1e-7 {
				continue
			}
			h.Thickness = delta.Len()
			holes = append(holes, h)
		}
	}
	return holes
}

func (h fastenerHole) oriented(dir Vec3) fastenerHole {
	if h.ends[0].normal.Dot(dir) < 0 {
		h.ends[0], h.ends[1] = h.ends[1], h.ends[0]
	}
	return h
}

// Grow from each end only across contacting, coaxial clearance holes. Stop
// at gaps. Overlapping plates and branches have no unique stack order.
func fastenerStack(seed fastenerHole, holes []fastenerHole, r metricFastenerRow) ([]fastenerHole, error) {
	const tol = 1e-4
	stack := []fastenerHole{seed}
	axis := seed.ends[0].normal
	for side := range 2 {
		cur := seed
		for {
			seat := cur.ends[side]
			var next *fastenerHole
			for _, h := range holes {
				if h.ComponentID == cur.ComponentID && h.BoreID == cur.BoreID {
					continue
				}
				h = h.oriented(axis)
				if h.ends[0].normal.Dot(axis) < 1-1e-8 {
					continue
				}
				d := h.ends[1-side].point.Sub(seat.point)
				gap := d.Dot(seat.normal)
				if miss := d.Cross(axis).Len(); miss > tol {
					if math.Abs(gap) <= tol && miss < (h.Diameter+cur.Diameter)/2 {
						return nil, fmt.Errorf("%s 相邻孔错位 %.4f mm", h.ComponentID, miss)
					}
					continue
				}
				if gap > tol || gap+h.Thickness <= -cur.Thickness+tol {
					continue
				}
				if gap < -tol || next != nil {
					return nil, fmt.Errorf("同轴孔板重叠或存在多个相邻孔")
				}
				if math.Abs(h.Diameter-seed.Diameter) > .05 || h.Diameter <= r.nomDia {
					return nil, fmt.Errorf("%s 同轴孔直径 %g mm 不匹配", h.ComponentID, h.Diameter)
				}
				next = &h
			}
			if next == nil {
				break
			}
			if len(stack) >= len(holes) {
				return nil, fmt.Errorf("同轴叠层闭合")
			}
			if side == 0 {
				stack = slices.Insert(stack, 0, *next)
			} else {
				stack = append(stack, *next)
			}
			cur = *next
		}
	}
	return stack, nil
}

func selectBoltRow(d float64, size string) (metricFastenerRow, error) {
	for _, r := range isoMetricTable {
		if size != "" && size != r.size {
			continue
		}
		std, ok := LookupHoleStandard("ISO", r.size, "hole")
		if ok && math.Abs(d-std.Diameter) <= .05+1e-8 {
			return r, nil
		}
	}
	return metricFastenerRow{}, fmt.Errorf("孔径 %.3f mm 与 ISO 间隙孔不匹配", d)
}

// Existing manual and automatic Toolbox bolts both occupy their shank spans.
func boltPresent(build *AssemblyBuildResult, head, end Vec3) bool {
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
			continue
		}
		c := rc.Comp
		spec := c.ToolboxSpec
		if spec == nil || (spec.Kind != ToolboxHexBolt && spec.Kind != ToolboxSocketCapScrew) {
			continue
		}
		length := spec.Length
		if length == 0 {
			if r, ok := lookupMetricRow(spec.Size); ok {
				length = r.defLen
			}
		}
		tip := c.Pose.TransformPoint(V3(0, 0, -length))
		a, b := closestPointsSegments(head, end, c.Pose.Pos, tip)
		if a.Dist(b) < .01 {
			return true
		}
	}
	return false
}

// An unperforated backing plate must not turn a detected clearance bore
// into a false single-plate installation. Off-axis collisions are checked
// against the real B-Reps when requireExact is set.
func clearBoltAxis(build *AssemblyBuildResult, start, axis Vec3, length float64) error {
	end := start.Add(axis.Scale(length))
	lo := V3(min(start.X, end.X), min(start.Y, end.Y), min(start.Z, end.Z))
	hi := V3(max(start.X, end.X), max(start.Y, end.Y), max(start.Z, end.Z))
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || !boundsOverlapPad(lo, hi, rc.BoundsMin, rc.BoundsMax, 1e-5) {
			continue
		}
		for _, m := range rc.WorldMeshes {
			if m == nil {
				continue
			}
			for _, t := range m.Tris {
				if u, hit := rayTriangleIntersect(start, axis, m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]); hit && u < length-1e-6 {
					return fmt.Errorf("扣件轴线被 %s 阻挡", rc.Comp.Name)
				}
			}
		}
	}
	return nil
}

func planFastenerSet(build *AssemblyBuildResult, seed fastenerHole, all []fastenerHole, opts FastenerOptions) (FastenerSet, error) {
	var set FastenerSet
	r, err := selectBoltRow(seed.Diameter, opts.Size)
	if err != nil {
		return set, err
	}
	dir := opts.HeadDirection.Unit()
	if dir.Len() < .5 {
		n := seed.ends[0].normal
		dir = V3(1, 0, 0)
		if math.Abs(n.Y) > math.Abs(n.X) {
			dir = V3(0, 1, 0)
		}
		if math.Abs(n.Z) > math.Abs(n.Dot(dir)) {
			dir = V3(0, 0, 1)
		}
	}
	if math.Abs(dir.Dot(seed.ends[0].normal)) < 1e-6 {
		return set, fmt.Errorf("头部方向与孔轴垂直")
	}
	stack, err := fastenerStack(seed.oriented(dir), all, r)
	if err != nil {
		return set, err
	}
	head, tail := stack[0].ends[0], stack[len(stack)-1].ends[1]
	if boltPresent(build, head.point, tail.point) {
		return set, fmt.Errorf("孔内已有标准件螺杆")
	}
	set.BoreID, set.HeadPoint, set.HeadDirection = seed.BoreID, head.point, head.normal
	for _, h := range stack {
		set.Stack = append(set.Stack, h.FastenerBore)
	}
	set.Grip = head.point.Dist(tail.point)
	headLand, nutLand := r.hexAF/math.Sqrt(3), r.hexAF/math.Sqrt(3)
	if opts.Kind == ToolboxSocketCapScrew {
		headLand = r.shcsHeadD / 2
	}
	var headOffset, nutOffset float64
	if opts.Washers == "both" || opts.Washers == "head" {
		headOffset = r.washH
		headLand = r.washOD / 2
	}
	if opts.Washers == "both" || opts.Washers == "nut" {
		nutOffset = r.washH
		nutLand = r.washOD / 2
	}
	if head.land+1e-6 < headLand || tail.land+1e-6 < nutLand {
		return set, fmt.Errorf("头部或螺母支承面不足，需半径 %.3f / %.3f mm，可用 %.3f / %.3f mm", headLand, nutLand, head.land, tail.land)
	}
	clamped := set.Grip + headOffset + nutOffset + r.nutH
	set.RequiredLength = clamped + float64(opts.ExtraThreads)*r.pitch
	length := opts.Length
	if length == 0 {
		for _, v := range preferredBoltLengths {
			if v+1e-6 >= set.RequiredLength && v >= r.nomDia {
				length = v
				break
			}
		}
	}
	if length+1e-6 < set.RequiredLength || length < r.nomDia {
		return set, fmt.Errorf("螺杆长度不足，至少需要 %.3f mm", set.RequiredLength)
	}
	height := r.boltHeadH
	if opts.Kind == ToolboxSocketCapScrew {
		height = r.shcsHeadH
	}
	if err := clearBoltAxis(build, head.point.Add(head.normal.Scale(headOffset+height)), head.normal.Scale(-1), height+length); err != nil {
		return set, err
	}
	set.Protrusion = length - clamped
	washer := ToolboxSpec{Kind: ToolboxPlainWasher, Size: r.size}
	set.Parts = append(set.Parts, FastenerItem{Role: "bolt", Spec: ToolboxSpec{Kind: opts.Kind, Size: r.size, Length: length}, seat: head, lift: headOffset})
	if headOffset > 0 {
		set.Parts = append(set.Parts, FastenerItem{Role: "headWasher", Spec: washer, seat: head})
	}
	if nutOffset > 0 {
		set.Parts = append(set.Parts, FastenerItem{Role: "nutWasher", Spec: washer, seat: tail})
	}
	set.Parts = append(set.Parts, FastenerItem{Role: "nut", Spec: ToolboxSpec{Kind: ToolboxHexNut, Size: r.size, NominalBore: true}, seat: tail, lift: nutOffset})
	return set, nil
}

// PlanFasteners is read-only. An explicit bore selection is all-or-nothing.
// Automatic recognition returns skipped bore diagnostics alongside valid sets.
func (build *AssemblyBuildResult) PlanFasteners(o FastenerOptions) (FastenerPlan, error) {
	plan := FastenerPlan{ComponentID: o.ComponentID, Sets: []FastenerSet{}}
	if build == nil || build.ByID[o.ComponentID] == nil {
		return plan, fmt.Errorf("请指定要装配的零件 componentId")
	}
	pilot := build.ByID[o.ComponentID]
	if pilot.Comp == nil || pilot.Comp.Suppressed || pilot.Comp.ToolboxSpec != nil || pilot.IsPattern || pilot.SubBuild != nil {
		return plan, fmt.Errorf("请选择未压缩的零件或子装配零件路径")
	}
	if o.Kind == "" {
		o.Kind = ToolboxHexBolt
	}
	if o.Kind != ToolboxHexBolt && o.Kind != ToolboxSocketCapScrew {
		return plan, fmt.Errorf("智能扣件仅支持 hex_bolt 或 socket_cap_screw")
	}
	if o.Washers == "" {
		o.Washers = "both"
	}
	switch o.Washers {
	case "both", "none", "head", "nut":
	default:
		return plan, fmt.Errorf("垫圈位置应为 both、none、head 或 nut")
	}
	if o.ExtraThreads == 0 {
		o.ExtraThreads = 2
	}
	if !isFiniteVec3(o.HeadDirection) || !isFinite(o.HeadDirection.Len()) || !isFinite(o.Length) || o.Length < 0 || o.Length > 1e5 || o.ExtraThreads < 1 || o.ExtraThreads > 50 {
		return plan, fmt.Errorf("扣件方向、长度或伸出牙数无效")
	}
	o.Size = strings.ToUpper(strings.TrimSpace(o.Size))
	if _, ok := lookupMetricRow(o.Size); o.Size != "" && !ok {
		return plan, fmt.Errorf("不支持的螺纹规格 %s", o.Size)
	}
	var holes []fastenerHole
	for _, rc := range build.Components {
		if rc != nil && rc.Comp != nil {
			holes = append(holes, fastenerHoles(rc)...)
		}
	}
	requested := map[TopoID]bool{}
	for _, id := range o.BoreIDs {
		if id == "" || requested[id] {
			return plan, fmt.Errorf("请使用非空且不重复的孔面编号")
		}
		requested[id] = true
	}
	seen := map[FastenerBore]bool{}
	for _, h := range holes {
		if h.ComponentID != o.ComponentID || len(o.BoreIDs) > 0 && !requested[h.BoreID] {
			continue
		}
		delete(requested, h.BoreID)
		set, err := planFastenerSet(build, h, holes, o)
		if seen[h.FastenerBore] {
			err = fmt.Errorf("同一叠层已选中")
		}
		if err != nil {
			if len(o.BoreIDs) > 0 {
				return plan, fmt.Errorf("%s：%w", h.BoreID, err)
			}
			plan.Skipped = append(plan.Skipped, FastenerSkip{h.BoreID, err.Error()})
			continue
		}
		for _, b := range set.Stack {
			seen[b] = true
		}
		plan.Sets = append(plan.Sets, set)
		plan.PartCount += len(set.Parts)
	}
	for _, id := range o.BoreIDs {
		if requested[id] {
			return plan, fmt.Errorf("未找到两侧平面支承的完整圆通孔 %s", id)
		}
	}
	return plan, nil
}

// ApplyFasteners uses the original analytic face IDs. The point on each
// fastener is offset behind its bearing datum by the optional washer thickness.
// A point/plane mate adds just the remaining axial degree of freedom.
func (trial *AssemblyDoc) ApplyFasteners(plan *FastenerPlan) error {
	if plan == nil || len(plan.Sets) == 0 {
		return fmt.Errorf("未识别到可用的 ISO 间隙通孔，请先预览选型结果")
	}
	for _, set := range plan.Sets {
		for j := range set.Parts {
			item := &set.Parts[j]
			seat := item.seat
			if seat.axis.TopoID == "" || seat.plane.TopoID == "" {
				return fmt.Errorf("缺少支承面或孔轴引用，请重新选型")
			}
			z := V3(0, 0, 1)
			cross := z.Cross(seat.normal)
			rot := QuatFromAxisAngle(cross, math.Atan2(cross.Len(), seat.normal.Z))
			if cross.Len() < 1e-12 && seat.normal.Z < 0 {
				rot = Quat{X: 1}
			}
			pose := Pose{Pos: seat.point.Add(seat.normal.Scale(item.lift)), Rot: rot}
			c, err := trial.AddToolboxComponent(item.Spec, "", pose, false)
			if err != nil {
				return err
			}
			item.ID = c.ID
			alignment := "aligned"
			normal := seat.plane.LocalNormal
			if seat.mount != nil {
				if trial.AssemblyFeatureByID(seat.mount.FeatureID) != nil {
					seat.axis, err = trial.drillAxis(seat.mount, seat.axis.TopoID, seat.axis.Radius)
					if err != nil {
						return err
					}
					normal = seat.normal
				} else {
					seat.mount = nil
				} // hole already resolved in the nested assembly
			}
			if seat.axis.LocalAxis.Dot(normal) < 0 {
				alignment = "antiAligned"
			}
			trial.Mates = append(trial.Mates,
				&Mate{ID: trial.NewID("m"), Name: c.Name + " 同心", Kind: MateConcentric, Alignment: alignment, LockRotation: true, DrillMount: seat.mount, RefA: seat.axis,
					RefB: MateRef{ComponentID: c.ID, RefKind: "axis", LocalAxis: z}},
				&Mate{ID: trial.NewID("m"), Name: c.Name + " 贴合", Kind: MateCoincident, RefA: seat.plane,
					RefB: MateRef{ComponentID: c.ID, RefKind: "vertex", LocalPoint: V3(0, 0, -item.lift)}},
			)
		}
	}
	return nil
}
