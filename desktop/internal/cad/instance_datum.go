package cad

import "fmt"

// A named axis or plane can move again later in the same history. A mirror
// or circular pattern uses the resolved definition at its own input. Keep
// these values separate from the final datums shown in the document.
type instanceDatum struct {
	origin, direction Vec3
	increment         float64 // radians per circular instance
	count             int     // zero for a mirror
}

// Resolve after refreshing references but before checking the prefix cache.
// This also records a fresh value on a cache hit. No document pointers or
// placements reconstructed from tessellated copies enter the exact plan.
func (d *Document) captureInstanceDatum(f *Feature, b *BuildResult) error {
	var datum instanceDatum
	switch f.Kind {
	case FeatMirror:
		plane := d.resolveMirrorPlane(f)
		datum.origin, datum.direction = plane.Origin, plane.Normal()
	case FeatCircular:
		datum.count = f.Count
		var err error
		datum.origin, datum.direction, datum.increment, err = d.circularStep(f)
		if err != nil {
			return err
		}
	default:
		return nil
	}
	if !isFiniteVec3(datum.origin) || !isFiniteVec3(datum.direction) || datum.direction.Len() < .99 || !isFinite(datum.increment) {
		return fmt.Errorf("镜像或阵列基准无效")
	}
	if b.instanceDatums == nil {
		b.instanceDatums = make(map[string]instanceDatum)
	}
	b.instanceDatums[f.ID] = datum
	return nil
}

func (b *BuildResult) mirrorDatum(f *Feature) (instanceDatum, error) {
	m, ok := b.instanceDatums[f.ID]
	if !ok || m.count != 0 {
		return instanceDatum{}, fmt.Errorf("缺少有效的镜像平面")
	}
	return m, nil
}
