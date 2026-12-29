package cad

import (
	"fmt"
	"math"
)

func isEllipseKind(kind string) bool {
	return kind == "ellipse" || kind == "ellipseArc"
}

func isRimArc(kind string) bool {
	return kind == "arc" || kind == "ellipseArc"
}

// A trimmed line and a conic arc both have a direction. Anchor that
// direction in topology whenever the two ends can be distinguished.
func hasFiniteEnds(kind string) bool {
	return kind == "line" || isRimArc(kind)
}

func namedEnds(t *Tessellation, names map[Vec3]TopoID, e EdgeGroup) (TopoID, TopoID) {
	if names == nil {
		names = t.VertexIDs([]Vec3{e.Start, e.End})
	}
	a, z := names[e.Start], names[e.End]
	if a == "" || z == "" || a == z {
		return "", ""
	}
	return a, z
}

// Only a persistent corner can certify that a changing end-plane tilt
// carried the same bounded trim across the circular section.
func followsRimTilt(from, to string, id TopoID) bool {
	v, ok := parseVertexName(id)
	return ok && v.rim != 0 && isRimArc(from) && isRimArc(to)
}

// A trimmed circle has two possible sweeps between the same endpoints.
// Check the sampled traversal on its exact support, including major arcs.
// Samples choose the sense only; the two verified radii determine the angle.
func rimSweep(e EdgeGroup) (float64, bool) {
	if e.CurveKind != "arc" || e.rimEnds != nil || !isFinite(e.Radius) || e.Radius <= surfaceJoinTol || len(e.Points) < 3 ||
		!vertexNear(e.Points[0], e.Start) || !vertexNear(e.Points[len(e.Points)-1], e.End) {
		return 0, false
	}
	n := e.Normal.Unit()
	if !(n.Len() > .99) {
		return 0, false
	}
	tol := max(surfaceJoinTol, e.Radius*1e-7)
	var sweep float64
	var last Vec3
	for i, p := range e.Points {
		v := p.Sub(e.Center)
		if !(math.Abs(n.Dot(v)) <= tol && math.Abs(v.Len()-e.Radius) <= tol) {
			return 0, false
		}
		if i != 0 {
			step := math.Atan2(n.Dot(last.Cross(v)), last.Dot(v))
			if math.Abs(step) >= math.Pi-1e-8 || step*sweep < -1e-10 {
				return 0, false
			}
			sweep += step
		}
		last = v
	}
	a, b := e.Start.Sub(e.Center), e.End.Sub(e.Center)
	span := math.Atan2(n.Dot(a.Cross(b)), a.Dot(b))
	if sweep > 0 && span < 0 {
		span += 2 * math.Pi
	}
	if sweep < 0 && span > 0 {
		span -= 2 * math.Pi
	}
	return span, math.Abs(span) > 1e-10 && math.Abs(span-sweep) <= 1e-7
}

func pointOnRim(e EdgeGroup, fraction float64) (Vec3, error) {
	if e.CurveKind == "ellipseArc" {
		if e.profileEllipse != nil {
			if point, ok := e.profileEllipse.atFraction(fraction); ok {
				return point, nil
			}
		}
		return Vec3{}, fmt.Errorf("椭圆弧 %s 的解析支撑或弧长无法确认", e.ID)
	}
	angle, ok := rimSweep(e)
	if !ok {
		return Vec3{}, fmt.Errorf("圆弧 %s 的解析支撑或方向无法确认", e.ID)
	}
	u := e.Start.Sub(e.Center).Unit()
	v := e.Normal.Unit().Cross(u)
	s, c := math.Sincos(fraction * angle)
	return e.Center.Add(u.Scale(c * e.Radius)).Add(v.Scale(s * e.Radius)), nil
}
