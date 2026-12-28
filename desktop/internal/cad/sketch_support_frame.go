package cad

import (
	"fmt"
	"math"
)

// SketchSupportFrame stores the placement before the support moved. Projecting
// the last X axis or a legacy origin on every rebuild accumulates drift.
// Output distinguishes a deliberate edit of the sketch placement from a
// support change. The stored key is the original reference, not a live alias.
type SketchSupportFrame struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Input  Plane  `json:"input"`
	Output Plane  `json:"output"`
}

func (ref *SupportRef) frameID() string {
	switch ref.Kind {
	case "face":
		if ref.Face != nil {
			return string(ref.Face.TopoID)
		}
	case "refPlane":
		return ref.ID
	}
	return ""
}

func validSketchFrame(p Plane) bool {
	return isFinite(p.Origin.Len()) && math.Abs(p.XDir.Len()-1) <= 1e-8 &&
		math.Abs(p.YDir.Len()-1) <= 1e-8 && math.Abs(p.XDir.Dot(p.YDir)) <= 1e-8
}

func (s *Sketch) validateSupportFrame(version int) error {
	ref := s.SupportRef
	if ref == nil || ref.Frame == nil {
		return nil
	}
	frame := ref.Frame
	if version < 53 || frame.ID == "" || frame.ID != ref.frameID() || frame.Kind != ref.Kind {
		return fmt.Errorf("草图 %s 的支撑坐标记录需要版本 53 和匹配的支撑引用", s.Name)
	}
	if !validSketchFrame(frame.Input) || !validSketchFrame(frame.Output) || frame.Output != s.Plane {
		return fmt.Errorf("草图 %s 的支撑坐标记录无效", s.Name)
	}
	return nil
}

// Retargeting or manually moving the sketch starts a new placement.
func (s *Sketch) supportPlacementChanged() bool {
	ref := s.SupportRef
	f := ref.Frame
	return f != nil && (f.Kind != ref.Kind || f.ID != ref.frameID() || f.Output != s.Plane)
}

func (s *Sketch) resetChangedSupportFrame() {
	if s.supportPlacementChanged() {
		s.SupportRef.Frame = nil
	}
}

func (s *Sketch) projectSupportPlane(origin, normal Vec3) error {
	ref := s.SupportRef
	s.resetChangedSupportFrame()
	input := s.Plane
	if ref.Frame != nil {
		input = ref.Frame.Input
	}
	output := projectSketchPlaneOnto(input, origin, normal)
	if !validSketchFrame(output) || ref.Frame != nil && !validSketchFrame(input) {
		return fmt.Errorf("草图支撑坐标无效")
	}
	ref.Frame = nil
	if id := ref.frameID(); id != "" && validSketchFrame(input) {
		n := input.Normal()
		// A projected world origin needs no history for parallel offsets.
		// A legacy in-plane offset uses the original world point for future
		// tilts, even when the first edit was a parallel translation.
		tilted := n.Dist(output.Normal()) > 1e-13
		if !tilted && math.Abs(origin.Sub(input.Origin).Dot(n)) <= 1e-12 {
			output = input
		} else if tilted || !usesProjectedSketchOrigin(input, n) {
			ref.Frame = &SketchSupportFrame{Kind: ref.Kind, ID: id, Input: input, Output: output}
		}
	}
	s.Plane = output
	return nil
}
