package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// Filter directly on a single revision of body topology. This query never
// returns render buffers or changes the application's visible selection.
type selectionRange struct {
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

func (r *selectionRange) UnmarshalJSON(b []byte) error {
	type bounds selectionRange
	if len(b) > 0 && b[0] == '{' {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode((*bounds)(r)); err != nil {
			return err
		}
	} else {
		var n float64
		if err := json.Unmarshal(b, &n); err != nil {
			return err
		}
		r.Min, r.Max = &n, &n
	}
	if r.Min == nil && r.Max == nil || r.Min != nil && *r.Min < 0 || r.Max != nil && *r.Max < 0 || r.Min != nil && r.Max != nil && *r.Min > *r.Max {
		return fmt.Errorf("use a nonnegative measure or inclusive {min,max} range")
	}
	return nil
}
func (r *selectionRange) includes(x, tol float64) bool {
	return r == nil || (r.Min == nil || x >= *r.Min-tol) && (r.Max == nil || x <= *r.Max+tol)
}

type topologyQuery struct {
	ParentID cad.TopoID `json:"parentTopoId,omitempty"`
	SplitBy  string     `json:"splitBy,omitempty"`
	mcpRevisionGuard
	What           string          `json:"what,omitempty"`
	Kind           string          `json:"kind"`
	Mode           string          `json:"mode,omitempty"`
	Geometry       string          `json:"geometry,omitempty"`
	FeatureID      string          `json:"featureId,omitempty"`
	BodyIndex      *int            `json:"bodyIndex,omitempty"`
	Radius         *selectionRange `json:"radius,omitempty"`
	MajorRadius    *selectionRange `json:"majorRadius,omitempty"`
	ConeAngle      *selectionRange `json:"coneAngleDeg,omitempty"`
	Length         *selectionRange `json:"length,omitempty"`
	Area           *selectionRange `json:"area,omitempty"`
	Normal         []float64       `json:"normal,omitempty"`
	Axis           []float64       `json:"axis,omitempty"`
	AxisPoint      []float64       `json:"axisPoint,omitempty"`
	Center         []float64       `json:"center,omitempty"`
	Furthest       []float64       `json:"furthest,omitempty"`
	AdjacentTo     []string        `json:"adjacentTo,omitempty"`
	AngleTolerance *float64        `json:"angleTolerance,omitempty"`
	Tolerance      *float64        `json:"tolerance,omitempty"`
	Convex         *bool           `json:"convex,omitempty"`
	CylinderRoot   *bool           `json:"cylinderRoot,omitempty"`
	Start          int             `json:"start,omitempty"`
	Limit          int             `json:"limit,omitempty"`
}

type topologyFilter struct {
	topologyQuery
	cos, tol               float64
	normal, axis, furthest cad.Vec3
	adjacent               map[cad.TopoID]uint16
}

// Silently dropping a misspelled geometric filter could select the wrong
// support. Only accept the selection vocabulary, even under params.
func readTopologyFilter(raw json.RawMessage) (topologyFilter, error) {
	var f topologyFilter
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return f, err
	}
	if b, ok := fields["params"]; ok {
		var opts map[string]json.RawMessage
		if json.Unmarshal(b, &opts) != nil || opts == nil {
			return f, fmt.Errorf("params must be a selection object")
		}
		delete(fields, "params")
		for k, v := range opts {
			if _, dup := fields[k]; dup {
				return f, fmt.Errorf("duplicate selection field %q", k)
			}
			fields[k] = v
		}
	}
	for name, v := range fields {
		switch name {
		case "what", "kind", "mode", "geometry", "parentTopoId", "splitBy", "docId", "ifRevision", "featureId", "bodyIndex", "adjacentTo", "start", "limit":
		case "normal", "axis", "axisPoint", "center", "furthest", "radius", "length", "area", "majorRadius", "coneAngleDeg", "angleTolerance", "tolerance", "convex", "cylinderRoot":
			if bytes.Contains(v, []byte("null")) {
				return f, fmt.Errorf("null in geometric filter %q", name)
			}
		default:
			return f, fmt.Errorf("unknown selection filter %q", name)
		}
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return f, fmt.Errorf("omit null filter %q", name)
		}
	}
	flat, err := json.Marshal(fields)
	if err != nil {
		return f, err
	}
	dec := json.NewDecoder(bytes.NewReader(flat))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f.topologyQuery); err != nil {
		return f, err
	}
	canon := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	f.What, f.Mode, f.Geometry, f.Kind = "select", canon(f.Mode), canon(f.Geometry), canon(f.Kind)
	if f.Mode == "" {
		f.Mode = "all"
	}
	if f.Mode != "one" && f.Mode != "all" {
		return f, fmt.Errorf("mode must be one or all")
	}
	if f.Limit == 0 {
		f.Limit = 8
	}
	if f.Start < 0 || f.Limit < 1 || f.Limit > 24 || f.Mode == "one" && f.Start != 0 {
		return f, fmt.Errorf("use start>=0 and limit 1..24, mode=one always starts at zero")
	}
	if _, ok := fields["parentTopoId"]; ok && strings.TrimSpace(string(f.ParentID)) == "" {
		return f, fmt.Errorf("parentTopoId requires a face ID")
	}
	if _, ok := fields["splitBy"]; ok && strings.TrimSpace(f.SplitBy) == "" {
		return f, fmt.Errorf("splitBy requires a feature ID")
	}
	switch f.Kind {
	case "face":
		if f.Length != nil || f.Convex != nil || f.CylinderRoot != nil {
			return f, fmt.Errorf("length, convex and cylinderRoot apply to edges")
		}
		switch f.Geometry {
		case "", "plane", "cylinder", "cone", "sphere", "torus", "general":
		default:
			return f, fmt.Errorf("unsupported face geometry %q", f.Geometry)
		}
	case "edge":
		if f.ParentID != "" || f.SplitBy != "" {
			return f, fmt.Errorf("parentTopoId and splitBy apply to faces")
		}
		if f.Area != nil || f.Normal != nil || f.MajorRadius != nil || f.ConeAngle != nil {
			return f, fmt.Errorf("area, normal, majorRadius and coneAngleDeg apply to faces")
		}
		switch f.Geometry {
		case "ellipsearc":
			f.Geometry = "ellipseArc"
		case "", "line", "circle", "arc", "circular", "ellipse", "polyline":
		default:
			return f, fmt.Errorf("unsupported edge geometry %q", f.Geometry)
		}
	default:
		return f, fmt.Errorf("kind must be face or edge")
	}
	f.tol = 1e-6
	if f.Tolerance != nil {
		f.tol = *f.Tolerance
	}
	degrees := .5
	if f.AngleTolerance != nil {
		degrees = *f.AngleTolerance
	}
	if f.tol < 0 || degrees < 0 || degrees > 45 {
		return f, fmt.Errorf("use nonnegative tolerance and angleTolerance in 0..45 degrees")
	}
	f.cos = math.Cos(degrees * math.Pi / 180)
	for _, v := range [][]float64{f.Normal, f.Axis, f.Furthest, f.AxisPoint, f.Center} {
		if v != nil && (len(v) != 3 || math.IsInf(parseVec3(v).Len(), 0)) {
			return f, fmt.Errorf("vectors and points require three finite numbers")
		}
	}
	f.normal, f.axis, f.furthest = parseVec3(f.Normal).Unit(), parseVec3(f.Axis).Unit(), parseVec3(f.Furthest).Unit()
	if f.Normal != nil && f.normal.Len() < .5 || f.Axis != nil && f.axis.Len() < .5 || f.Furthest != nil && f.furthest.Len() < .5 {
		return f, fmt.Errorf("directions must be nonzero")
	}
	if f.AdjacentTo != nil {
		if len(f.AdjacentTo) < 1 || len(f.AdjacentTo) > 16 || f.Kind == "edge" && len(f.AdjacentTo) > 2 {
			return f, fmt.Errorf("adjacentTo takes 1..16 face IDs, at most 2 for edges")
		}
		f.adjacent = map[cad.TopoID]uint16{}
		for i, s := range f.AdjacentTo {
			id := cad.TopoID(strings.TrimSpace(s))
			if id == "" || f.adjacent[id] != 0 {
				return f, fmt.Errorf("adjacentTo requires distinct face IDs")
			}
			f.adjacent[id] = 1 << i
		}
	}
	return f, nil
}

type topologyMatch struct {
	body            int
	id              cad.TopoID
	kind            string
	center          cad.Vec3
	axis            cad.Vec3
	radius, measure float64
	lo, hi          float64
	face            *cad.FaceGroup
	edge            *cad.EdgeGroup
}

func (f *topologyFilter) matches(m topologyMatch) bool {
	if f.Geometry != "" && f.Geometry != m.kind && !(f.Geometry == "circular" && (m.kind == "circle" || m.kind == "arc")) {
		return false
	}
	if f.Radius != nil && (m.radius <= 0 || !f.Radius.includes(m.radius, f.tol)) {
		return false
	}
	if f.Center != nil && m.center.Dist(parseVec3(f.Center)) > f.tol {
		return false
	}
	if f.Normal != nil && (m.face == nil || !m.face.Planar || m.face.Normal.Unit().Dot(f.normal)+1e-13 < f.cos) {
		return false
	}
	if f.Axis != nil && math.Abs(m.axis.Dot(f.axis))+1e-13 < f.cos {
		return false
	}
	if f.AxisPoint != nil && (m.axis.Len() < .5 || parseVec3(f.AxisPoint).Sub(m.center).Cross(m.axis).Len() > f.tol) {
		return false
	}
	if e := m.edge; e != nil {
		if f.Convex != nil && *f.Convex != e.Convex || f.CylinderRoot != nil && *f.CylinderRoot != e.CylinderRoot {
			return false
		}
		return f.Length.includes(m.measure, f.tol)
	}
	if f.MajorRadius != nil && (m.face.MajorRadius <= 0 || !f.MajorRadius.includes(m.face.MajorRadius, f.tol)) {
		return false
	}
	if f.ConeAngle != nil && (m.face.HalfAngle == 0 || !f.ConeAngle.includes(math.Abs(m.face.HalfAngle)*360/math.Pi, 1e-6)) {
		return false
	}
	return f.Area.includes(m.measure, f.tol)
}

func edgeMatch(bi int, e *cad.EdgeGroup) topologyMatch {
	m := topologyMatch{body: bi, id: e.ID, kind: e.CurveKind, center: e.Start.Add(e.End).Scale(.5), radius: e.Radius, edge: e, measure: e.Length}
	switch e.CurveKind {
	case "line":
		m.axis = e.End.Sub(e.Start).Unit()
	case "ellipse", "ellipseArc":
		m.center, m.axis = e.Center, e.Normal.Unit()
	case "circle", "arc":
		m.center, m.axis = e.Center, e.Normal.Unit()
		if length, err := cad.CircularLength(*e); err == nil {
			m.measure = length
		}
	}
	return m
}

func (m *topologyMatch) extent(t *cad.Tessellation, dir cad.Vec3) {
	m.lo, m.hi = math.Inf(1), math.Inf(-1)
	visit := func(p cad.Vec3) { x := p.Dot(dir); m.lo = math.Min(m.lo, x); m.hi = math.Max(m.hi, x) }
	if e := m.edge; e != nil {
		if lo, hi, ok := e.ConicExtent(dir); ok {
			m.lo, m.hi = lo, hi
			return
		}
		visit(e.Start)
		visit(e.End)
		for _, p := range e.Points {
			visit(p)
		}
		return
	}
	face := m.face
	for i := face.TriStart * 9; i < (face.TriStart+face.TriCount)*9 && i+2 < len(t.Positions); i += 3 {
		visit(cad.V3(t.Positions[i], t.Positions[i+1], t.Positions[i+2]))
	}
	if math.IsInf(m.hi, 0) {
		visit(m.center)
	}
}

// Adjacent faces must share a real edge. At a corner a common vertex does
// not count. A face must touch every requested support on its own body.
func (f *topologyFilter) find(ctx context.Context, bodies []*cad.Tessellation, problems map[cad.TopoID]string) ([]topologyMatch, error) {
	if f.BodyIndex != nil && (*f.BodyIndex < 0 || *f.BodyIndex >= len(bodies)) {
		return nil, fmt.Errorf("bodyIndex is zero based, got %d for %d bodies", *f.BodyIndex, len(bodies))
	}
	var hits []topologyMatch
	full := uint16((1 << len(f.adjacent)) - 1)
	var known uint16
	best := math.Inf(-1)
	for bi, t := range bodies {
		if t == nil || f.BodyIndex != nil && bi != *f.BodyIndex {
			continue
		}
		var onBody uint16
		var creators map[cad.TopoID]string
		if f.Kind == "edge" && f.FeatureID != "" {
			creators = map[cad.TopoID]string{}
		}
		for _, face := range t.FaceGroups {
			if mask := f.adjacent[face.ID]; mask != 0 {
				if reason := problems[face.ID]; reason != "" {
					return nil, fmt.Errorf("adjacent face %q is %s", face.ID, reason)
				}
				onBody |= mask
			}
			if creators != nil {
				creators[face.ID] = face.FeatureID
			}
		}
		known |= onBody
		if onBody != full {
			continue
		}
		add := func(m topologyMatch) {
			if !f.matches(m) {
				return
			}
			if f.Furthest != nil {
				m.extent(t, f.furthest)
				if m.hi < best-f.tol {
					return
				}
				if m.hi > best+f.tol {
					hits = hits[:0]
				}
				best = math.Max(best, m.hi)
			}
			hits = append(hits, m)
		}
		if f.Kind == "edge" {
			for i := range t.EdgeGroups {
				if i%2048 == 0 && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				e := &t.EdgeGroups[i]
				a, b := e.FaceIDs[0], e.FaceIDs[1]
				if f.adjacent[a]|f.adjacent[b] != full {
					continue
				}
				if f.FeatureID != "" && e.FeatureID != f.FeatureID && creators[a] != f.FeatureID && creators[b] != f.FeatureID {
					continue
				}
				add(edgeMatch(bi, e))
			}
			continue
		}
		var neighbors map[cad.TopoID]uint16
		if full != 0 {
			neighbors = map[cad.TopoID]uint16{}
			for _, e := range t.EdgeGroups {
				a, b := e.FaceIDs[0], e.FaceIDs[1]
				if a == b || a == "" || b == "" {
					continue
				}
				if bit := f.adjacent[a]; bit != 0 {
					neighbors[b] |= bit
				}
				if bit := f.adjacent[b]; bit != 0 {
					neighbors[a] |= bit
				}
			}
		}
		for i := range t.FaceGroups {
			if i%2048 == 0 && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			g := &t.FaceGroups[i]
			if f.ParentID != "" && g.ParentID != f.ParentID || f.SplitBy != "" && g.SplitBy != f.SplitBy {
				continue
			}
			if neighbors[g.ID] != full || f.FeatureID != "" && g.FeatureID != f.FeatureID {
				continue
			}
			m := topologyMatch{body: bi, id: g.ID, kind: string(g.SurfaceKind), center: g.Origin, radius: g.Radius, face: g, measure: g.Area}
			if g.BRepArea > 0 {
				m.measure = g.BRepArea
			}
			if g.SurfaceKind == cad.SurfaceCylinder || g.SurfaceKind == cad.SurfaceCone || g.SurfaceKind == cad.SurfaceTorus && g.MajorRadius > 0 {
				m.axis = g.Normal.Unit()
			}
			add(m)
		}
	}
	if known != full {
		return nil, fmt.Errorf("adjacentTo includes an unknown face in this scope, inspect faces again")
	}
	if f.Furthest == nil {
		return hits, nil
	}
	// Ties are not broken by enumeration order. Prefer the outward cap
	// over side walls incident to it, or an entire edge at that height.
	preferPlane := false
	low := math.Inf(-1)
	outward := func(m topologyMatch) bool {
		return m.face != nil && m.face.Planar && m.face.Normal.Unit().Dot(f.furthest)+1e-13 >= f.cos
	}
	for _, m := range hits {
		if m.hi < best-f.tol {
			continue
		}
		low = math.Max(low, m.lo)
		preferPlane = preferPlane || outward(m)
	}
	out := hits[:0]
	for _, m := range hits {
		if m.hi < best-f.tol || preferPlane && !outward(m) || m.edge != nil && m.lo < low-f.tol {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

func (m topologyMatch) row(problem string, projected bool) map[string]any {
	// Coordinates may be fed back as an axisPoint or center with sub-micron
	// tolerance. Avoid the coarser formatting used for display summaries.
	xyz := func(v cad.Vec3) [3]float64 { return [3]float64{v.X, v.Y, v.Z} }
	row := map[string]any{"bodyIndex": m.body, "topoId": m.id, "geometry": m.kind, "center": xyz(m.center)}
	if e := m.edge; e != nil {
		row["length"], row["convex"], row["faceTopoIds"] = m.measure, e.Convex, e.FaceIDs
		if major, minor, ok := e.EllipseAxes(); ok {
			row["majorRadius"], row["minorRadius"], row["majorAxis"] = major.Len(), minor.Len(), xyz(major.Unit())
		}
		if e.CylinderRoot {
			row["cylinderRoot"] = true
		}
		if e.FeatureID != "" {
			row["featureId"] = e.FeatureID
		}
	} else {
		row["area"] = m.measure
		faceProperties(row, m.face)
		if m.face.Planar {
			row["normal"] = xyz(m.face.Normal)
		}
		if m.face.FeatureID != "" {
			row["featureId"] = m.face.FeatureID
		}
	}
	if m.radius > 0 {
		row["radius"] = m.radius
	}
	if m.axis.Len() > .5 {
		row["axis"] = xyz(m.axis)
	}
	if projected {
		row["reach"] = m.hi
	}
	if problem != "" {
		row["problem"] = problem
	}
	return row
}

func (a *mcpAdapter) inspectSelection(ctx context.Context, raw json.RawMessage) *mcp.ToolResult {
	f, err := readTopologyFilter(raw)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if conflict := f.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return conflict
	}
	if t.kind != DocKindPart || t.partBuild == nil || t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult("Select on a finished part outside sketch editing and dragging.")
	}
	id, rev, bodies := t.id, t.rev, t.partBuild.BodyTess
	a.svc.mu.Unlock()
	problems := cad.TopologyProblems(bodies)
	hits, err := f.find(ctx, bodies, problems)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	if a.svc.ws.activeTab() != t || t.rev != rev || t.dragSession != nil {
		return mcp.JSONErrorResult("revision_conflict", "Part changed while selecting. Read summary again.")
	}
	n := len(hits)
	first := min(n, f.Start)
	end := min(n, first+f.Limit)
	rows := make([]map[string]any, 0, end-first)
	for _, m := range hits[first:end] {
		rows = append(rows, m.row(problems[m.id], f.Furthest != nil))
	}
	reply := map[string]any{"docId": id, "revision": rev, "kind": f.Kind, "source": "previewTopology", "total": n, "start": first, "matches": rows, "count": len(rows)}
	if end < n {
		next := f.topologyQuery
		next.DocID, next.IfRevision, next.Start, next.Mode = id, &rev, end, "all"
		next.What = ""
		reply["nextInspect"] = map[string]any{"what": "select", "params": next}
	}
	if f.Mode == "one" {
		if n == 0 {
			return mcp.JSONErrorResult("no_match", "No candidate satisfies every filter.", reply)
		}
		if n > 1 {
			return mcp.JSONErrorResult("ambiguous_selection", "More than one candidate. Refine the filters or inspect all matches.", reply)
		}
		if problems[hits[0].id] != "" {
			return mcp.JSONErrorResult("unstable_reference", "This topology ID cannot safely be reused.", reply)
		}
		reply["topoId"] = hits[0].id
	}
	return mcp.JSONResult(reply)
}
