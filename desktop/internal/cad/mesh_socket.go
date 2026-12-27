package cad

import (
	"math"
	"sort"
)

// A regular hexagonal recess at the X=0 end of a turned part, followed by
// a conical drill point. All six flats and their floor sectors must be present.
type meshSocket struct {
	front                     int
	skip                      map[int]bool
	corners                   []Vec2
	head, apothem, depth, tip float64
}

func inferMeshSocket(m *Mesh, faces []map[int]bool, areas []float64) *meshSocket {
	if len(faces) < 16 {
		return nil
	}
	const tol = 0.00005
	s := &meshSocket{front: -1, skip: map[int]bool{}}
	for i, face := range faces {
		if len(face) < 24 {
			continue
		}
		var rim []ringSample
		for id := range face {
			p := m.Verts[id]
			if math.Abs(p.X) > tol {
				break
			}
			rim = append(rim, ringSample{math.Hypot(p.Y, p.Z), math.Atan2(p.Y, -p.Z)})
		}
		if len(rim) != len(face) {
			continue
		}
		sort.Slice(rim, func(i, j int) bool { return rim[i].r < rim[j].r })
		if rim[5].r-rim[0].r > tol || rim[6].r-rim[5].r < tol {
			continue
		}
		r, ok := meshRing(rim[6:])
		if !ok || s.front != -1 {
			return nil
		}
		s.head, s.front = r, i
		sort.Slice(rim[:6], func(i, j int) bool { return rim[i].angle < rim[j].angle })
		for _, v := range rim[:6] {
			s.corners = append(s.corners, V2(v.r, 0).Rotate(v.angle))
		}
		for j, p := range s.corners {
			if math.Abs(p.Dist(s.corners[(j+1)%6])-rim[0].r) > tol {
				return nil
			}
		}
		s.apothem = rim[0].r * math.Sqrt(3) / 2
		expected := math.Pi*r*r - 3*rim[0].r*s.apothem
		if math.Abs(areas[i]-expected) > 0.02*expected {
			return nil
		}
	}
	if s.front < 0 {
		return nil
	}
	// Find the point and full circular seat independently of face order.
	for i, face := range faces {
		var seat []ringSample
		tip, depth := 0.0, 0.0
		for id := range face {
			p := m.Verts[id]
			radius := math.Hypot(p.Y, p.Z)
			if radius < tol && tip == 0 {
				tip = p.X
				continue
			}
			if math.Abs(radius-s.apothem) > tol || len(seat) > 0 && math.Abs(p.X-depth) > tol {
				break
			}
			depth = p.X
			seat = append(seat, ringSample{radius, math.Atan2(p.Y, -p.Z)})
		}
		if len(seat)+1 != len(face) || depth <= 0 || tip <= depth {
			continue
		}
		if _, ok := meshRing(seat); !ok || s.tip != 0 {
			return nil
		}
		s.tip, s.depth = tip, depth
		s.skip[i] = true
	}
	if s.tip == 0 {
		return nil
	}
	walls, floors := map[int]bool{}, map[int]bool{}
	for i, face := range faces {
		if s.skip[i] || i == s.front {
			continue
		}
		end, base := 0, 0
		var pts []Vec2
		for id := range face {
			p := m.Verts[id]
			q := V2(-p.Z, p.Y)
			if q.Len() > s.corners[0].Len()+tol {
				break
			}
			if math.Abs(p.X) < tol {
				end++
			} else if math.Abs(p.X-s.depth) < tol {
				base++
			} else {
				break
			}
			pts = append(pts, q)
		}
		if len(pts) != len(face) {
			continue
		}
		for j, p := range s.corners {
			q := s.corners[(j+1)%6]
			if end == 2 && base >= 2 {
				n := p.Add(q).Unit()
				valid := true
				for _, v := range pts {
					if math.Abs(n.Dot(v)-s.apothem) > tol {
						valid = false
						break
					}
				}
				if valid && math.Abs(areas[i]-s.depth*p.Dist(q)) < 0.001 {
					walls[j] = true
					s.skip[i] = true
					break
				}
			} else if end == 0 {
				valid, corner := true, false
				for _, v := range pts {
					if v.Dist(p) < tol {
						corner = true
					} else if math.Abs(v.Len()-s.apothem) > tol || v.Dot(p.Unit()) < s.apothem*math.Sqrt(3)/2-tol {
						valid = false
						break
					}
				}
				if corner && valid {
					floors[j] = true
					s.skip[i] = true
					break
				}
			}
		}
	}
	if len(walls) != 6 || len(floors) != 6 || len(s.skip) != 13 {
		return nil
	}
	// The display stores float32 positions independently for the flats,
	// seat and cone. Fit one regular hexagon and one common tangent circle.
	// Otherwise minute gaps at the six tangencies can open the preview
	// when the extrusion is subtracted from a full revolution.
	var phase Vec2
	for j, p := range s.corners {
		phase = phase.Add(p.Rotate(-float64(j) * math.Pi / 3))
	}
	angle := math.Atan2(phase.Y, phase.X)
	s.apothem = math.Round(s.apothem*1e5) / 1e5
	s.depth = math.Round(s.depth*1e5) / 1e5
	if s.apothem <= tol || s.depth <= tol || s.tip <= s.depth {
		return nil
	}
	axis := math.Round(angle*6/math.Pi) * math.Pi / 6
	radius := 2 * s.apothem / math.Sqrt(3)
	if math.Abs(axis-angle)*radius <= 5e-6 {
		angle = axis
	}
	for j, p := range s.corners {
		corner := V2(radius, 0).Rotate(angle + float64(j)*math.Pi/3)
		if corner.Dist(p) > tol {
			return nil
		}
		s.corners[j] = corner
	}
	return s
}

func (s *meshSocket) cut(d *Document) {
	add := func(name, ref string, plane Plane, points []Vec2) *Feature {
		sk := &Sketch{ID: d.NewID("s"), Name: name + "截面", Support: ref, Plane: plane, Hidden: true, Constraints: []*Constraint{}}
		for j, p := range points {
			sk.Entities = append(sk.Entities, &Entity{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{p, points[(j+1)%len(points)]}})
		}
		f := &Feature{ID: d.NewID("f"), SketchID: sk.ID, Name: name, Op: "cut"}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, f)
		return f
	}
	hex := add("推断内六角孔", "Right", PlaneYZ(), s.corners)
	hex.Kind, hex.Depth = FeatExtrude, s.depth
	cone := add("推断钻尖", "Front", PlaneXY(), []Vec2{V2(s.depth, 0), V2(s.tip, 0), V2(s.depth, s.apothem)})
	cone.Kind, cone.Axis, cone.Angle = FeatRevolve, "x", 360
}
