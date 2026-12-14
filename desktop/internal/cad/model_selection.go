package cad

import (
	"fmt"
	"math"
)

// ModelSelection contains persistent IDs from one body in the current
// revision. The viewport can highlight them without copying any mesh data.
type ModelSelection struct {
	BodyIndex   int      `json:"bodyIndex"`
	TopoIDs     []TopoID `json:"topoIds"`
	FaceID      TopoID   `json:"faceTopoId,omitempty"`
	OtherFaceID TopoID   `json:"otherFaceTopoId,omitempty"`
	Closed      bool     `json:"closed"`
}

// SelectConnected follows logical CAD boundaries. It deliberately ignores
// triangle seams and visibility, including edges behind the solid.
func SelectConnected(bodies []*Tessellation, kind string, seed, face TopoID) (ModelSelection, error) {
	set := topologySet(bodies)
	if face != "" && kind != "loop" {
		return ModelSelection{}, fmt.Errorf("只有选择环时可指定相邻面")
	}
	var index int
	var edge EdgeGroup
	var err error
	switch kind {
	case "loop", "tangent_edges":
		edge, index, err = set.edge(seed)
	case "tangent_faces":
		_, index, err = set.face(seed)
	default:
		return ModelSelection{}, fmt.Errorf("选择方式应为 loop、tangent_edges 或 tangent_faces")
	}
	if err != nil {
		return ModelSelection{}, err
	}
	ts := set[index]
	result := ModelSelection{BodyIndex: index}
	switch kind {
	case "loop":
		candidates := edge.FaceIDs
		if face != "" && face != candidates[0] && face != candidates[1] {
			return ModelSelection{}, fmt.Errorf("边线 %s 不在所选面 %s 上", seed, face)
		}
		if face == "" {
			// Prefer a planar, larger support if the caller did not specify one.
			score := func(id TopoID) float64 {
				if f, _, e := set.face(id); e == nil {
					if f.Planar {
						return 1 + f.Area
					}
					return 0
				}
				return -1
			}
			if score(candidates[1]) > score(candidates[0]) {
				candidates[0], candidates[1] = candidates[1], candidates[0]
			}
		}
		var cause error
		for _, id := range candidates {
			if id == "" || id == result.FaceID {
				continue
			}
			if _, _, e := set.face(id); e != nil {
				cause = e
				continue
			}
			ids, e := selectBoundary(ts, edge, id)
			if e != nil {
				cause = e
				continue
			}
			if face == id || (face == "" && result.FaceID == "") {
				result.FaceID, result.TopoIDs, result.Closed = id, ids, true
			} else {
				result.OtherFaceID = id
			}
		}
		if len(result.TopoIDs) == 0 {
			if cause != nil {
				return ModelSelection{}, cause
			}
			return ModelSelection{}, fmt.Errorf("所选边线没有闭合的相邻面环")
		}
	case "tangent_edges":
		result.TopoIDs, result.Closed = tangentEdges(ts, edge)
	case "tangent_faces":
		result.TopoIDs = tangentFaces(ts, seed)
	}
	problems := TopologyProblems(bodies)
	for _, id := range result.TopoIDs {
		if reason := problems[id]; reason != "" {
			return ModelSelection{}, fmt.Errorf("引用 %s 无法唯一识别 (%s)，请重新选择", id, reason)
		}
	}
	return result, nil
}

// Logical edges from BuildTessellation share mesh endpoints. Use the
// coordinates themselves: near misses on adjacent loops must stay separate.
func edgeEnd(e EdgeGroup, end bool) Vec3 {
	if end {
		return e.End
	}
	return e.Start
}

func selectBoundary(ts *Tessellation, seed EdgeGroup, face TopoID) ([]TopoID, error) {
	ids := []TopoID{seed.ID}
	if seed.Start == seed.End || seed.CurveKind == "circle" {
		return ids, nil
	}
	incident := map[Vec3][]*EdgeGroup{}
	for i := range ts.EdgeGroups {
		e := &ts.EdgeGroups[i]
		if (e.FaceIDs[0] != face && e.FaceIDs[1] != face) || e.CurveKind == "circle" || e.Start == e.End {
			continue
		}
		incident[e.Start] = append(incident[e.Start], e)
		incident[e.End] = append(incident[e.End], e)
	}
	p, prev := seed.End, seed.ID
	for len(ids) <= len(ts.EdgeGroups) {
		near := incident[p]
		if len(near) != 2 {
			return nil, fmt.Errorf("面 %s 的边界在端点处开口或分叉", face)
		}
		next := near[0]
		if next.ID == prev {
			next = near[1]
		}
		if next.ID == seed.ID && p == seed.Start {
			return ids, nil
		}
		ids = append(ids, next.ID)
		p, prev = edgeEnd(*next, next.Start == p), next.ID
	}
	return nil, fmt.Errorf("面 %s 的边线未构成单一闭环", face)
}

// Use analytic endpoint tangents. A sampled chord of a circular arc would
// incorrectly stop a chain at every line/fillet transition.
func inwardTangent(e EdgeGroup, p Vec3) Vec3 {
	switch e.CurveKind {
	case "line":
		return edgeEnd(e, e.Start == p).Sub(p).Unit()
	case "arc":
		t := e.Normal.Cross(p.Sub(e.Center)).Unit()
		// The cylinder axis may point either way. Use an adjacent
		// sample only to orient the analytic tangent, never to fit it.
		adjacent := edgeEnd(e, p == e.Start)
		if n := len(e.Points); n > 2 {
			adjacent = e.Points[1]
			if p == e.End {
				adjacent = e.Points[n-2]
			}
		}
		if t.Dot(adjacent.Sub(p)) < 0 {
			t = t.Scale(-1)
		}
		return t
	}
	return Vec3{}
}

func tangentEdges(ts *Tessellation, seed EdgeGroup) ([]TopoID, bool) {
	if seed.Start == seed.End || seed.CurveKind == "circle" {
		return []TopoID{seed.ID}, true
	}
	incident := map[Vec3][]*EdgeGroup{}
	for i := range ts.EdgeGroups {
		e := &ts.EdgeGroups[i]
		if e.CurveKind != "line" && e.CurveKind != "arc" {
			continue
		}
		incident[e.Start] = append(incident[e.Start], e)
		incident[e.End] = append(incident[e.End], e)
	}
	seen := map[TopoID]bool{seed.ID: true}
	queue := []*EdgeGroup{&seed}
	degrees := map[Vec3]int{}
	var ids []TopoID
	for len(queue) > 0 {
		e := queue[0]
		queue = queue[1:]
		ids = append(ids, e.ID)
		for _, p := range []Vec3{e.Start, e.End} {
			degrees[p]++
			d := inwardTangent(*e, p)
			for _, candidate := range incident[p] {
				if seen[candidate.ID] || d.Dot(inwardTangent(*candidate, p)) > -1+1e-8 {
					continue
				}
				seen[candidate.ID] = true
				queue = append(queue, candidate)
			}
		}
	}
	for _, n := range degrees {
		if n != 2 {
			return ids, false
		}
	}
	return ids, true
}

func supportNormal(f FaceGroup, p Vec3) Vec3 {
	if f.Planar {
		return f.Normal.Unit()
	}
	if f.SurfaceKind == SurfaceCylinder && f.Radius > 0 {
		axis := f.Normal.Unit()
		d := p.Sub(f.Origin)
		radial := d.Sub(axis.Scale(axis.Dot(d)))
		if axis.Len() > .5 && math.Abs(radial.Len()-f.Radius) < max(1e-6, f.Radius*1e-6) {
			return radial.Unit()
		}
	}
	return Vec3{}
}

// Along a straight generator both the plane and cylinder have constant
// tangent planes. Don't infer G1 continuity from a pair of mesh normals.
func tangentFaces(ts *Tessellation, seed TopoID) []TopoID {
	faces := map[TopoID]FaceGroup{}
	for _, f := range ts.FaceGroups {
		faces[f.ID] = f
	}
	adjacency := map[TopoID][]TopoID{}
	for _, edge := range ts.EdgeGroups {
		a, b := edge.FaceIDs[0], edge.FaceIDs[1]
		if a == "" || b == "" || a == b || edge.CurveKind != "line" {
			continue
		}
		same := true
		for _, pt := range []Vec3{edge.Start, edge.End} {
			if math.Abs(supportNormal(faces[a], pt).Dot(supportNormal(faces[b], pt))) < 1-1e-8 {
				same = false
				break
			}
		}
		if same {
			adjacency[a] = append(adjacency[a], b)
			adjacency[b] = append(adjacency[b], a)
		}
	}
	ids := []TopoID{seed}
	seen := map[TopoID]bool{seed: true}
	for i := 0; i < len(ids); i++ {
		for _, id := range adjacency[ids[i]] {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// ProjectConnected resolves a seed again against the source history of the
// destination sketch. A single conversion, including all projected IDs,
// is committed only when every member has a valid projection.
func (d *Document) ProjectConnected(sk *Sketch, bodies []*Mesh, kind string, seed, face TopoID) ([]string, error) {
	if sk == nil {
		return nil, fmt.Errorf("请先编辑草图")
	}
	if kind != "loop" && kind != "tangent_edges" {
		return nil, fmt.Errorf("请选择边线环或相切边线")
	}
	set, err := d.projectionSource(sk.ID, bodies)
	if err != nil {
		return nil, err
	}
	selection, err := SelectConnected(set, kind, seed, face)
	if err != nil {
		return nil, err
	}
	if len(selection.TopoIDs) > 2048 {
		return nil, fmt.Errorf("一次最多转换 2048 条边线")
	}
	edges := make([]EdgeRef, len(selection.TopoIDs))
	for i, id := range selection.TopoIDs {
		edges[i].TopoID = id
	}
	return convertSelection(sk, set, edges, nil, d.NewID)
}
