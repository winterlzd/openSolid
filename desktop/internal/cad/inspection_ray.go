package cad

import (
	"context"
	"fmt"
	"math"
)

// RayInspection reports material intervals along a world-space half-line in
// millimetres. The origin may be inside a solid. Crossing depths are relative
// to the origin in the view looking along Direction, so distance = -Depth.
type RayInspection struct {
	Direction Vec3
	Hits      ProjectionHits
	Material  []Interval
	Ambiguous bool
}

func InspectRay(ctx context.Context, bodies []ProjectionBody, origin, direction Vec3, layers int) (RayInspection, error) {
	results, err := InspectParallelRays(ctx, bodies, []Vec3{origin}, direction, layers)
	if err != nil {
		return RayInspection{}, err
	}
	return results[0], nil
}

// InspectParallelRays shares a single projection for multiple holes or
// probes. Pair the two sides of each solid before clipping material to the
// half-line. Exclude faces behind each origin before limiting the hit list.
func InspectParallelRays(ctx context.Context, bodies []ProjectionBody, origins []Vec3, direction Vec3, layers int) ([]RayInspection, error) {
	if len(origins) < 1 || len(origins) > 24 {
		return nil, fmt.Errorf("use 1..24 origins")
	}
	if layers < 1 || layers > 8 {
		return nil, fmt.Errorf("use layers:1..8 for ray hits")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Scale first to avoid underflow or overflow in the sum of squares.
	scale := max(math.Abs(direction.X), math.Abs(direction.Y), math.Abs(direction.Z))
	if !(scale > 0) || math.IsInf(scale, 0) {
		return nil, fmt.Errorf("use a finite, nonzero ray direction")
	}
	u, v, n, err := inspectionFrame("custom", V3(-direction.X/scale, -direction.Y/scale, -direction.Z/scale))
	if err != nil {
		return nil, err
	}
	probes := make([]Vec3, len(origins))
	for i, p := range origins {
		if !isFinite(p.Len()) {
			return nil, fmt.Errorf("use a finite ray origin")
		}
		delta := p.Sub(origins[0])
		probes[i] = V3(delta.Dot(u), delta.Dot(v), delta.Dot(n))
	}
	type candidate struct {
		mesh   inspectionMesh
		lo, hi Vec3
	}
	var candidates []candidate
	for _, body := range bodies {
		if body.Mesh == nil || len(body.Mesh.Verts) == 0 || len(body.Mesh.Tris) == 0 {
			continue
		}
		m, lo, hi, err := projectInspectionBody(ctx, body, origins[0], u, v, n)
		if err != nil {
			return nil, err
		}
		if !isFinite(hi.Sub(lo).Len()) {
			return nil, fmt.Errorf("non-finite geometry")
		}
		candidates = append(candidates, candidate{m, lo, hi})
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no solid bodies to inspect")
	}
	results := make([]RayInspection, len(probes))
	var meshes []inspectionMesh
	for i, p := range probes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		meshes = meshes[:0]
		var size float64
		for _, c := range candidates {
			// Keep candidates within the maximum boundary tolerance.
			const margin = 1e-5
			if c.lo.Z > p.Z+margin || c.lo.X > p.X+margin || c.lo.Y > p.Y+margin || c.hi.X < p.X-margin || c.hi.Y < p.Y-margin {
				continue
			}
			meshes = append(meshes, c.mesh)
			size = max(size, c.hi.Sub(c.lo).Len())
		}
		eps := max(1e-8, min(1e-5, size*1e-10))
		ray := &results[i]
		ray.Direction = n.Scale(-1)
		depths, ambiguous, err := inspectionDepths(ctx, meshes, V2(p.X, p.Y), eps, &ray.Hits, layers, p.Z)
		if err != nil {
			return nil, err
		}
		ray.Ambiguous = ambiguous
		for j := range ray.Hits.Faces {
			ray.Hits.Faces[j].Depth -= p.Z
		}
		for j := len(depths) - 1; j >= 0; j-- {
			from, to := max(0, p.Z-depths[j][1]), p.Z-depths[j][0]
			if to > from+eps {
				ray.Material = append(ray.Material, Interval{from, to})
			}
		}
	}
	return results, nil
}
