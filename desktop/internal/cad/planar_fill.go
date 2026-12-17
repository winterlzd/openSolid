package cad

import (
	"fmt"
	"math"
	"slices"
)

// A planar face owns its entire sketch. The sections below only sample
// boundaries for display. The worker receives validated analytic loops.
type planarFill struct {
	sketch   Sketch
	sections []surfaceSection
	encoded  []float64
	approx   bool
}

func makePlanarFill(s *Sketch) (*planarFill, error) {
	if s == nil {
		return nil, fmt.Errorf("未找到填充曲面的草图")
	}
	def := &planarFill{sketch: *s}
	// Preserve the single-wire parameterization of existing line/arc
	// documents, in particular when the fill shares an edge with a loft.
	single, singleErr := makePatchSection(s, true)
	if singleErr == nil && !single.closed {
		return nil, fmt.Errorf("填充曲面需要闭合草图")
	}
	var rings [][]exactSeg
	params, err := collectExactProfile(s, nil, &rings)
	if err != nil {
		// Existing partial ellipse chains are still available for preview.
		if singleErr != nil || !single.approx {
			return nil, err
		}
		def.sections, def.approx = []surfaceSection{single}, true
		return def, nil
	}
	if len(rings) <= 1 {
		if singleErr != nil {
			return nil, singleErr
		}
		def.sections = []surfaceSection{single}
		switch params[2] {
		case osProfileEllipse, osProfileSplineLoop:
			def.encoded = params
		}
		return def, nil
	}
	if len(rings) > 65 {
		return nil, fmt.Errorf("填充曲面最多支持 64 个内孔")
	}
	pl := s.Plane
	if !isFiniteVec3(pl.Origin) || !isFiniteVec3(pl.XDir) || !isFiniteVec3(pl.YDir) ||
		math.Abs(pl.XDir.Len()-1) > 1e-8 || math.Abs(pl.YDir.Len()-1) > 1e-8 || math.Abs(pl.XDir.Dot(pl.YDir)) > 1e-8 {
		return nil, fmt.Errorf("填充曲面支撑坐标系无效")
	}
	for i, segments := range rings {
		if e := segments[0]; e.kind == exactEllipse {
			// Sample with the same seam as a standalone elliptical sketch.
			ellipse := &Entity{ID: e.sourceID, Kind: EntityEllipse, Pts: []Vec2{e.center}, Rx: e.ctrl1.Len(), Ry: e.ctrl2.Len(), Rotation: e.ctrl1.Angle()}
			sec, err := makePatchSection(&Sketch{Plane: pl, Entities: []*Entity{ellipse}}, true)
			if err != nil {
				return nil, err
			}
			def.sections = append(def.sections, sec)
			continue
		}
		if i > 0 {
			segments = reverseExactLoop(segments)
		}
		sec := surfaceSection{plane: pl, segs: segments, closed: true}
		sec.parameterize(false)
		def.sections = append(def.sections, sec)
	}
	def.encoded = encodeSplineLoops(rings)
	return def, nil
}

func (def *planarFill) offset(distance float64) {
	pl := &def.sketch.Plane
	pl.Origin = pl.Origin.Add(pl.Normal().Scale(distance))
	for i := range def.sections {
		def.sections[i].plane = *pl
	}
}

func (def *planarFill) step(cuts int) ([]float64, error) {
	if def.approx {
		return nil, fmt.Errorf("精确填充要求完整解析轮廓")
	}
	if len(def.encoded) == 0 {
		s := def.sections[0]
		flat := surfaceLoft{sections: []surfaceSection{s}, breaks: s.knots, closed: true}
		return flat.exactSections(3, float64(cuts))
	}
	p := []float64{8, float64(len(def.sections)), 1, float64(cuts)}
	p = append(p, def.encoded...)
	setExactFrame(p[4:], def.sketch.Plane)
	return p, nil
}

func (def *planarFill) mesh(id string) (*Mesh, error) {
	m := NewMesh()
	pl := def.sketch.Plane
	loops := make([][]Vec2, len(def.sections))
	offsets := make([]int, len(def.sections))
	for i, sec := range def.sections {
		row := surfaceLoft{sections: []surfaceSection{sec}, breaks: sec.knots, closed: true}
		u, _, err := row.samples()
		if err != nil {
			return nil, err
		}
		if len(u)+len(m.Verts) > 8192 {
			return nil, fmt.Errorf("填充曲面边界采样超过 8192 点")
		}
		offsets[i] = len(m.Verts)
		for _, t := range u {
			p := sec.point(t)
			loops[i] = append(loops[i], pl.ToLocal(p))
			m.Verts = append(m.Verts, p)
		}
	}
	var err error
	m.Tris, err = portCap(loops, offsets, true)
	if err != nil {
		return nil, fmt.Errorf("未能完整填充闭环，%w", err)
	}
	fid := makeFaceID(id, "fill")
	m.Faces = map[TopoID]FaceSurface{fid: {ID: fid, FeatureID: id, Kind: SurfacePlane, Planar: true, Normal: pl.Normal(), Origin: pl.Origin}}
	m.FaceIDs = slices.Repeat([]TopoID{fid}, len(m.Tris))
	return m, nil
}
