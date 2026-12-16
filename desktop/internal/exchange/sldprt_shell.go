package exchange

import (
	"bytes"
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// This v4700 feature layout has a length parameter in metres following
// the counted name, plus the driving value again after the display data.
// No inferred rounding of the XML value is allowed to alter a wall.
func swLegacyLength(b swRecord, mm float64, versionAt int) bool {
	if len(b) < 83 || len(b) > 1<<20 || b.long(versionAt) != 4700 || b.long(versionAt+8) != 4700 {
		return false
	}
	prefix := []byte{255, 254, 255, 2, 'D', 0, '1', 0}
	i := bytes.Index(b, prefix)
	if i < 0 || i+83 > len(b) || bytes.Contains(b[i+8:], prefix) {
		return false
	}
	d := b[i:]
	return d.real(8) == 2 && d.long(16) == 0xffffffff && d.word(20) == 0 && math.Abs(1000*d.real(22)-mm) < 1e-8 && math.Abs(1000*d.real(75)-mm) < 1e-8
}

func (r swFeatureRecord) addInwardShell(f *cad.Feature, prev, reference *cad.BuildResult) error {
	t, err := r.key.value("D1", "", "")
	if err != nil || len(r.key.Dims) != 1 || !swLegacyLength(r.data, t, 41) {
		return fmt.Errorf("无法核对抽壳厚度与原始长度参数")
	}
	ref, err := swShellOpening(prev, reference, t)
	if err != nil {
		return err
	}
	f.Kind, f.Op, f.Merge, f.Thickness = cad.FeatShell, "cut", false, t
	f.Faces = []cad.FaceRef{ref}
	return nil
}

// Match all the support planes of the previous solid to the imported
// final body. Non-opening faces retain their area and acquire exactly
// one inward offset of the opposite orientation. Only the opening loses
// area without acquiring that inner wall. The result is still subject
// to the independent exact two-way solid comparison.
func swShellOpening(prev, ref *cad.BuildResult, thickness float64) (cad.FaceRef, error) {
	var opening cad.FaceRef
	bad := fmt.Errorf("只能确认平面实体上唯一的等厚向内抽壳开口")
	valid := func(b *cad.BuildResult) bool {
		if b == nil || len(b.BodyTess) != 1 || b.BodyTess[0] == nil || len(b.BodyTess[0].FaceGroups) > 255 {
			return false
		}
		problems := cad.TopologyProblems(b.BodyTess)
		for _, g := range b.BodyTess[0].FaceGroups {
			if g.ID == "" || problems[g.ID] != "" || !g.Planar || g.Disconnected || g.SurfaceKind != cad.SurfacePlane || !(g.Area > 1e-9) || !(math.Abs(g.Normal.Len()-1) < 1e-8) {
				return false
			}
		}
		return true
	}
	if !(thickness > 1e-6 && thickness < 1e7) || !valid(prev) || !valid(ref) {
		return opening, bad
	}
	base, final := prev.BodyTess[0].FaceGroups, ref.BodyTess[0].FaceGroups
	if len(base) < 4 || len(final) != 2*len(base)-1 {
		return opening, bad
	}
	used := make([]bool, len(final))
	for _, g := range base {
		outer, inner := -1, -1
		for i, h := range final {
			d := h.Origin.Sub(g.Origin).Dot(g.Normal)
			switch {
			case h.Normal.Dist(g.Normal) < 1e-8 && math.Abs(d) < 1e-6:
				if outer >= 0 || used[i] {
					return cad.FaceRef{}, bad
				}
				outer = i
			case h.Normal.Add(g.Normal).Len() < 1e-8 && math.Abs(d+thickness) < 1e-6:
				if inner >= 0 || used[i] {
					return cad.FaceRef{}, bad
				}
				inner = i
			}
		}
		if outer < 0 {
			return cad.FaceRef{}, bad
		}
		used[outer] = true
		lost := g.Area - final[outer].Area
		tol := math.Max(1e-7, g.Area*1e-8)
		if inner >= 0 {
			if math.Abs(lost) > tol {
				return cad.FaceRef{}, bad
			}
			used[inner] = true
		} else {
			if opening.TopoID != "" || !(lost > tol) {
				return cad.FaceRef{}, bad
			}
			opening = cad.FaceRef{TopoID: g.ID, SurfaceKind: cad.SurfacePlane, Point: g.Origin, Normal: g.Normal}
		}
	}
	if opening.TopoID == "" {
		return opening, bad
	}
	return opening, nil
}
