package cad

import (
	"fmt"
	"math"
)

// SolidWorksReconstruction is provenance, frozen at the time of conversion.
// It is never used to evaluate the part. Later edits, deletes and undo operate
// on regular native features. Reopening never executes a comparison or reads
// the source file. A comparison of the current revision must be run afresh.
type SolidWorksReconstruction struct {
	Source      ParasolidInfo       `json:"source"`
	Reference   ExactMetrics        `json:"reference"`
	Initial     ExactMetrics        `json:"initial"`
	ToleranceMM float64             `json:"toleranceMM"`
	Steps       []ReconstructedStep `json:"steps"`
}

type ReconstructedStep struct {
	ID             string `json:"id"`
	SourceID       uint32 `json:"sourceId"`
	SketchSourceID uint32 `json:"sketchSourceId,omitempty"`
	Rule           string `json:"rule"`
	FaceSupport    bool   `json:"faceSupport,omitempty"`
}

const MaxReconstructedSteps = 32

func (r *SolidWorksReconstruction) validate() error {
	if r == nil {
		return nil
	}
	bad := fmt.Errorf("SOLIDWORKS 重建来源记录无效")
	derived := r.Source.SketchStatus == "defeatured"
	if r.Source.MaterialDensity != 0 && !ValidSourceDensity(r.Source.MaterialDensity) || len(r.Steps) == 0 || len(r.Steps) > MaxReconstructedSteps || len(r.Source.Configuration) > 512 ||
		r.Source.SketchesFound > len(r.Steps) || r.Source.SketchesFound != r.Source.SketchesRecovered || r.ToleranceMM != 1e-6 {
		return bad
	}
	if derived {
		if r.Source.SketchesFound != 0 || len(r.Steps) > 2 || r.Steps[0].Rule != "inferredRevolve" ||
			len(r.Steps) == 2 && (r.Steps[1].Rule != "inferredCrossHole" || r.Steps[1].SourceID != r.Steps[0].SourceID) {
			return bad
		}
	} else if r.Source.SketchStatus != "geometry" || r.Source.SketchesFound < 1 {
		return bad
	}
	a, b := r.Reference, r.Initial
	if a.Solids != 1 || b.Solids != 1 || a.SurfaceFaces != 0 || b.SurfaceFaces != 0 || a.Shells != b.Shells || a.Shells < 1 ||
		a.Volume <= 0 || a.Area <= 0 || b.Volume <= 0 || b.Area <= 0 ||
		math.Abs(a.Volume-b.Volume) > math.Max(1e-6, math.Max(a.Volume, b.Volume)*1e-8) ||
		math.Abs(a.Area-b.Area) > math.Max(1e-6, math.Max(a.Area, b.Area)*1e-8) {
		return bad
	}
	seen := make(map[string]bool)
	ids := make(map[uint32]bool)
	for _, s := range r.Steps {
		if s.ID == "" || len(s.ID) > 64 || s.SourceID == 0 || seen[s.ID] || !derived && ids[s.SourceID] {
			return bad
		}
		seen[s.ID], ids[s.SourceID] = true, true
		switch s.Rule {
		case "inferredRevolve", "inferredCrossHole":
			if !derived || s.SketchSourceID != 0 || s.FaceSupport {
				return bad
			}
		case "rootFillet", "inwardShell":
			if s.SketchSourceID != 0 || s.FaceSupport {
				return bad
			}
		case "blind", "midplane", "twoDir", "through", "upToSurface", "revolve", "partialRevolve", "thinRing":
			if s.SketchSourceID == 0 {
				return bad
			}
		default:
			return bad
		}
	}
	return nil
}
