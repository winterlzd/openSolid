package cad

import (
	"context"
	"math"
)

// NearestRayHit tests either side of the display mesh without building a
// projected copy. Direction is a unit vector in the mesh's local frame.
// Reuse an earlier hit as the distance limit to break ties in model order.
func (m *Mesh) NearestRayHit(ctx context.Context, origin, direction Vec3, limit float64) (float64, bool, error) {
	best := limit
	if m == nil || !(limit > 0) {
		return best, false, nil
	}
	for i, t := range m.Tris {
		if i&2047 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
		}
		if d, ok := rayTriangleIntersect(origin, direction, m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]); ok && d < best {
			best = d
		}
	}
	return best, best < limit && !math.IsInf(best, 0), nil
}
