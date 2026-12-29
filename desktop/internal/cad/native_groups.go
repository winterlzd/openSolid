package cad

// Match the OCCT group rule for a legacy pattern or disconnected profile.
// A solid must have exactly one owner. Checking coverage in the reverse
// direction also catches missing members after a Boolean operation.
func partitionNativeParts(bodies []*Mesh, parts []displayPart) []displayPart {
	want := logicalSupports(bodies)
	if len(want) < 2 || len(parts) <= len(want) || len(parts) > 4096 {
		return nil
	}
	out := make([]displayPart, len(want))
	for i := range out {
		out[i].mesh = &Mesh{}
	}
	comparisons := 0
	covered := make([][]bool, len(want))
	for i := range want {
		covered[i] = make([]bool, len(want[i]))
	}
	for _, part := range parts {
		if part.mesh == nil || part.metrics.Solids != 1 || part.metrics.SurfaceFaces != 0 {
			return nil
		}
		actual, err := collectBodySupports(part.mesh)
		if err != nil {
			return nil
		}
		owner := -1
		for j, supports := range want {
			comparisons += len(actual) * len(supports)
			if comparisons > 16000000 {
				return nil
			}
			if !containsSupports(actual, supports) {
				continue
			}
			if owner >= 0 {
				return nil
			}
			owner = j
		}
		if owner < 0 {
			return nil
		}
		for k, sf := range want[owner] {
			if !covered[owner][k] {
				covered[owner][k] = containsSupports([]FaceSurface{sf}, actual)
			}
		}
		dst := &out[owner]
		dst.mesh.Append(part.mesh)
		m := part.metrics
		dst.metrics.Volume += m.Volume
		dst.metrics.Area += m.Area
		dst.metrics.Solids += m.Solids
		dst.metrics.Shells += m.Shells
		dst.metrics.Faces += m.Faces
		dst.metrics.Edges += m.Edges
		dst.metrics.Vertices += m.Vertices
		dst.metrics.Planes += m.Planes
		dst.metrics.Cylinders += m.Cylinders
	}
	for _, row := range covered {
		for _, matched := range row {
			if !matched {
				return nil
			}
		}
	}
	return out
}
