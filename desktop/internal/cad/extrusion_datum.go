package cad

import "fmt"

// Body selections carry persistent topology names. Reference geometry is a
// separate namespace: only its ID belongs in the file. Resolve its position
// before hashing the rebuilt feature, at the same input as the profile.
func (f *Feature) validateDatumStop() error {
	if f.Kind != FeatExtrude || len(f.TargetFaces) != 0 || f.Both || f.Midplane || f.Through || f.Depth2 != 0 || f.Draft2 != 0 {
		return fmt.Errorf("参考几何只能作为单向拉伸的唯一终止目标")
	}
	switch f.EndCondition {
	case "upToVertex", "upToSurface", "offsetFromSurface":
		return nil
	}
	return fmt.Errorf("参考几何终止需要到点、到面或距面等距")
}

func (d *Document) refreshDatumStop(f *Feature, res *BuildResult) error {
	id := f.TargetDatumID
	if f.EndCondition == "upToVertex" {
		p := d.RefPointByID(id)
		if p == nil || res.PointErrors == nil {
			return fmt.Errorf("找不到终止参考点 %q", id)
		}
		if msg := res.PointErrors[id]; msg != "" {
			return fmt.Errorf("终止参考点 %s 失效，%s", p.Name, msg)
		}
		if !isFiniteVec3(p.Pos) {
			return fmt.Errorf("终止参考点坐标无效")
		}
		f.datumStop = &FaceRef{Point: p.Pos}
		return nil
	}
	var pl Plane
	rp := d.RefPlaneByID(id)
	switch {
	case IsStandardPlaneID(id):
		named, _ := StandardPlane(id)
		pl = named.Plane
	case rp != nil:
		if msg := res.PlaneErrors[id]; msg != "" {
			return fmt.Errorf("终止基准面 %s 失效，%s", id, msg)
		}
		pl = rp.Plane
	case d.RefFrameByID(id) != nil:
		var err error
		pl, err = d.ResolveFrame(res, id)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("找不到终止基准面或坐标系 %q", id)
	}
	f.datumStop = &FaceRef{Point: pl.Origin, Normal: pl.Normal(), SurfaceKind: SurfacePlane}
	return nil
}

func (f *Feature) extrusionTarget() *FaceRef {
	if f.TargetDatumID != "" {
		return f.datumStop
	}
	if len(f.TargetFaces) == 1 {
		return &f.TargetFaces[0]
	}
	return nil
}

// ExtrusionTarget returns the active point or unoffset plane. In particular
// a suppressed feature must not report the pose from an earlier rebuild.
func (b *BuildResult) ExtrusionTarget(f *Feature) (FaceRef, bool) {
	if b == nil || b.Retained || f == nil || f.Kind != FeatExtrude || f.Suppressed || f.Error != "" ||
		b.RolledBack[f.ID] || f.Both || f.Through || f.Midplane || f.Draft2 != 0 {
		return FaceRef{}, false
	}
	switch f.EndCondition {
	case "upToNext":
		return b.NextLimit(f.ID)
	case "upToVertex", "upToSurface", "offsetFromSurface":
		if target := f.extrusionTarget(); target != nil {
			return *target, true
		}
	}
	return FaceRef{}, false
}
