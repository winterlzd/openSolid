package cad

import (
	"errors"
	"slices"
)

// A display state is separate from the B-Rep and its digest. Only keep
// analytic supports here, never a mutable BuildResult or tessellation.
type solidVisibility struct {
	supports [][]FaceSurface
	hidden   []uint32
}

// SetSolidWorksVisibility captures one-based logical indices from the
// current display. Booleans, STEP translation and the Parasolid writer may
// enumerate the resulting solids in different orders. Only an unmodified
// import or a uniform state can use the indices directly.
func (p *ExactPlan) SetSolidWorksVisibility(b *BuildResult, hidden []uint32) error {
	var prev uint32
	for _, id := range hidden {
		if id <= prev || id > uint32(len(b.Bodies)) {
			return errors.New("隐藏实体序号无效")
		}
		prev = id
	}
	p.visibility = nil
	p.HiddenSolids = nil
	if len(hidden) == 0 {
		return nil
	}
	if m := b.Kernel.Metrics; m != nil && m.Solids != uint32(len(b.Bodies)) {
		return errVisibilityOrder
	}
	if (len(p.Steps) == 0 && len(p.BRep) > 0) || len(hidden) == len(b.Bodies) {
		p.HiddenSolids = slices.Clone(hidden)
		return nil
	}
	supports := logicalSupports(b.Bodies)
	if supports == nil {
		return errVisibilityOrder
	}
	p.visibility = &solidVisibility{supports: supports, hidden: slices.Clone(hidden)}
	return nil
}

var errVisibilityOrder = errors.New("无法唯一对应 SLDPRT 的隐藏实体，请显示所有实体后再导出")

func (p *ExactPlan) NeedsSolidWorksOrder() bool { return p.visibility != nil }

// SolidWorksHidden maps the logical display state to the actual order in
// the written file. Resolve again on the final readback before publishing.
func (p *ExactPlan) SolidWorksHidden(part *ImportedBody) ([]uint32, error) {
	if p.visibility == nil {
		return p.HiddenSolids, nil
	}
	if part == nil || part.Format != "sldprt" || part.Parasolid == nil {
		return nil, errVisibilityOrder
	}
	display, err := part.decodeDisplay()
	if err != nil {
		return nil, err
	}
	return p.visibility.hiddenIn(display.parts)
}

func (v *solidVisibility) hiddenIn(parts []displayPart) ([]uint32, error) {
	order := matchSupportOrder(v.supports, parts)
	if order == nil {
		return nil, errVisibilityOrder
	}
	// Boolean operations can leave extra plane fragments on the preview,
	// so some bodies have no complete support match. A display state
	// needs no identity among those bodies if ALL of them have the same
	// visibility. Never break a tie or infer any body's individual mass.
	const (
		unknown = iota
		shown
		concealed
	)
	states := make([]int, len(parts))
	other := unknown
	for i, j := range order {
		state := shown
		if _, found := slices.BinarySearch(v.hidden, uint32(i+1)); found {
			state = concealed
		}
		if j < 0 {
			if other != unknown && state != other {
				return nil, errVisibilityOrder
			}
			other = state
		} else {
			states[j] = state
		}
	}
	hidden := make([]uint32, 0, len(v.hidden))
	for i, state := range states {
		if state == unknown {
			state = other
		}
		if state == concealed {
			hidden = append(hidden, uint32(i+1))
		}
	}
	return hidden, nil
}
