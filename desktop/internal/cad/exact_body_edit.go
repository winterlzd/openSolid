package cad

import (
	"fmt"
	"maps"
	"slices"
)

// Private worker operation 26. The role table names input bodies through
// their analytic supports. The worker verifies a bijection before editing.
const exactScopedBodies int32 = 26
const (
	scopeKeep = iota
	scopeMove
	scopeCopy
	scopeSubtract
	scopeJoin
	scopeCommon
	scopeSplit
	scopeDetail
	scopeScale
)

type bodyEdit struct {
	plasticFrame *Plane      // support before the join or cut, for the live height handle
	additional   []ExactStep // independent bodies created by the same feature
	kind         int32
	values       []float64
	problem      string
}

func (e *bodyEdit) step() (ExactStep, error) {
	if e == nil {
		return ExactStep{}, fmt.Errorf("缺少实体选择的历史记录，请重新构建")
	}
	if e.problem != "" {
		return ExactStep{}, fmt.Errorf("%s", e.problem)
	}
	// The plan is caller-owned. Never return a mutable alias of the cache.
	// Kind zero is a regular additive extrusion. Scoped edits set
	// their private operation number explicitly at capture time.
	return ExactStep{Kind: e.kind, Values: slices.Clone(e.values)}, nil
}

func (b *BuildResult) rememberEdit(id string, e *bodyEdit) {
	if e == nil {
		return
	}
	if b.bodyEdits == nil {
		b.bodyEdits = map[string]*bodyEdit{}
	}
	b.bodyEdits[id] = e
}

// The mesh identifies which named support surfaces survived a boolean,
// but no sampled point, triangle or renderer index defines exchange geometry.
func bodySupports(m *Mesh) ([]FaceSurface, error) {
	// The scoped body-edit wire format allows 256 supports. Native face
	// correspondence does not serialize this table.
	p, err := collectBodySupports(m)
	if len(p) > 256 {
		return nil, fmt.Errorf("单个实体的解析支撑超过 256 个")
	}
	return p, err
}

func collectBodySupports(m *Mesh) ([]FaceSurface, error) {
	live := map[TopoID]bool{}
	for _, id := range m.FaceIDs {
		if id != "" {
			live[id] = true
		}
	}
	var p []FaceSurface
	for _, id := range slices.Sorted(maps.Keys(live)) {
		sf := m.Faces[id]
		if code, _ := sf.analyticSupport(); code == 0 {
			continue
		}
		sf.Normal = sf.Normal.Unit()
		if sf.Planar {
			sf.Radius = 0
		}
		p = append(p, sf)
	}
	if len(p) == 0 {
		return nil, fmt.Errorf("缺少可识别的解析支撑面")
	}
	return p, nil
}

func (b *BuildResult) captureEdit(id string, input []*Mesh, op int, roles []int, arguments []float64) {
	e := &bodyEdit{kind: exactScopedBodies}
	b.rememberEdit(id, e)
	p, err := appendBodyTable([]float64{float64(op)}, input, roles)
	if err != nil {
		e.problem = err.Error()
		return
	}
	e.values = append(p, arguments...)
}

// A scoped edit and the centre probe use the same selector table.
// Preserve all supports, including duplicates, in the worker packet.
func appendBodyTable(dst []float64, input []*Mesh, roles []int) ([]float64, error) {
	if len(input) == 0 || len(input) > 256 || len(input) != len(roles) {
		return nil, fmt.Errorf("局部操作需要 1 至 256 个可识别的输入实体")
	}
	dst = append(dst, float64(len(input)))
	rows := make([][]FaceSurface, len(input))
	for i, m := range input {
		if len(input) > 1 {
			supports, err := bodySupports(m)
			if err != nil {
				return nil, fmt.Errorf("实体 %d，%w", i+1, err)
			}
			rows[i] = supports
		}
		dst = appendBodySupports(dst, roles[i], rows[i])
	}
	if err := checkBodySelectors(rows); err != nil {
		return nil, err
	}
	return dst, nil
}

// A row contained in another row cannot identify a unique solid. For
// groups, every solid owned by the smaller row also fits the larger one.
// OCCT still verifies the full partition against the actual B-Rep.
func checkBodySelectors(rows [][]FaceSurface) error {
	comparisons := 0
	for i, row := range rows {
	next:
		for j, other := range rows {
			if i == j {
				continue
			}
			for _, face := range row {
				found := false
				for _, candidate := range other {
					comparisons++
					// Leave larger searches to the native matcher and its own
					// limit. Work on preview rows can differ from actual solids.
					if comparisons > 16_000_000 {
						return nil
					}
					// Display mapping distinguishes face orientation. The
					// worker compares infinite, unoriented supporting planes.
					if face.Kind == SurfacePlane && face.Normal.Dot(candidate.Normal) < 0 {
						candidate.Normal = candidate.Normal.Scale(-1)
					}
					if sameSupport(face, candidate) {
						found = true
						break
					}
				}
				if !found {
					continue next
				}
			}
			return fmt.Errorf("实体 %d 与实体 %d 的解析支撑有歧义，无法唯一匹配", i+1, j+1)
		}
	}
	return nil
}

// Shared by scoped edits and per-body mass integration. The C++ side
// resolves the complete table before performing any operation.
func appendBodySupports(p []float64, role int, supports []FaceSurface) []float64 {
	// Preserve the seven-value encoding for plane/cylinder-only bodies.
	count := len(supports)
	if slices.ContainsFunc(supports, func(f FaceSurface) bool { k, _ := f.analyticSupport(); return k > 2 }) {
		count += 256
	}
	p = append(p, float64(role), float64(count))
	for _, sf := range supports {
		c, n := sf.Origin, sf.Normal
		p = append(p, c.X, c.Y, c.Z, n.X, n.Y, n.Z, sf.Radius)
		if count > 256 {
			k, detail := sf.analyticSupport()
			p = append(p, float64(k), detail)
		}
	}
	return p
}

func (b *BuildResult) captureSelection(f *Feature) {
	n := len(b.Bodies)
	roles := make([]int, n)
	for _, index := range f.BodyIndices {
		roles[index] = 1
	}
	switch f.Kind {
	case FeatDeleteKeepBody:
		if !f.KeepBodies {
			for i := range roles {
				roles[i] = 1 - roles[i]
			}
		}
		b.captureEdit(f.ID, b.Bodies, scopeKeep, roles, nil)
	case FeatMoveCopyBody:
		if len(f.BodyIndices) == 0 || len(f.BodyIndices) == n {
			return
		}
		op, count := scopeMove, 1
		if f.Copy {
			op, count = scopeCopy, max(1, f.Count)
		}
		b.captureEdit(f.ID, b.Bodies, op, roles, append([]float64{float64(count)}, bodyMatrices(f, count)...))
	case FeatCombine:
		if len(f.BodyIndices) == 0 {
			return
		}
		for _, i := range f.BodyIndices[1:] {
			roles[i] = 2
		}
		op := scopeJoin
		if f.CombineOp == "subtract" {
			op = scopeSubtract
		} else if f.CombineOp == "common" {
			op = scopeCommon
		}
		b.captureEdit(f.ID, b.Bodies, op, roles, nil)
	}
}

func bodyMatrices(f *Feature, count int) []float64 {
	out := make([]float64, 0, count*12)
	for i := 1; i <= count; i++ {
		m := bodyPlacement(f, float64(i)).M
		for r := range 3 {
			out = append(out, m[r], m[4+r], m[8+r], m[12+r])
		}
	}
	return out
}

func (b *BuildResult) captureSplit(id string, input []*Mesh, starts []int, targeted []bool, consumed map[int]bool, plane Plane) {
	roles := make([]int, len(input))
	for i := range roles {
		j := starts[i]
		if starts[i+1]-j == 2 {
			// 2 consumes both, add 1 to keep positive and 2 for negative.
			roles[i] = 2
			if !consumed[j] {
				roles[i]++
			}
			if !consumed[j+1] {
				roles[i] += 2
			}
		} else {
			if targeted[i] {
				roles[i] = 6
			}
			if consumed[j] {
				roles[i]++
			}
		}
	}
	p, n := plane.Origin, plane.Normal()
	b.captureEdit(id, input, scopeSplit, roles, []float64{p.X, p.Y, p.Z, n.X, n.Y, n.Z})
}

func (b *BuildResult) captureDetails(id string, input []*Mesh, makeStep func(int) (ExactStep, error)) {
	roles := make([]int, len(input))
	var args []float64
	for i := range input {
		step, err := makeStep(i)
		if err != nil {
			b.rememberEdit(id, &bodyEdit{problem: fmt.Sprintf("实体 %d，%v", i+1, err)})
			return
		}
		if step.Kind == 0 {
			continue
		}
		roles[i] = int(step.Kind)
		args = append(args, float64(len(step.Values)))
		args = append(args, step.Values...)
	}
	if len(args) == 0 {
		b.rememberEdit(id, &bodyEdit{problem: "没有可用于精确修饰的边线或面"})
		return
	}
	b.captureEdit(id, input, scopeDetail, roles, args)
}

func (b *BuildResult) captureEdges(f *Feature, input []*Mesh) {
	grouped := make([][]detailPick, len(input))
	for _, pick := range b.detailPicks[f.ID] {
		grouped[pick.body] = append(grouped[pick.body], pick)
	}
	b.captureDetails(f.ID, input, func(i int) (ExactStep, error) {
		if len(grouped[i]) == 0 {
			return ExactStep{}, nil
		}
		return exactDetail(f, grouped[i])
	})
}

func (b *BuildResult) captureShell(f *Feature, selected [][]FaceRef, overrides []map[TopoID]float64, set topologySet) {
	b.captureDetails(f.ID, b.Bodies, func(i int) (ExactStep, error) {
		if !f.shellTarget(i, selected) {
			return ExactStep{}, nil
		}
		local := *f
		local.Faces = selected[i]
		local.FaceThickness = nil
		var walls []wallPick
		if len(overrides[i]) > 0 {
			if !shellSupports(set[i]) {
				return ExactStep{}, fmt.Errorf("多厚度抽壳需要由平面和圆柱面组成的实体")
			}
			local.FaceThickness = map[string]float64{}
			for _, id := range slices.Sorted(maps.Keys(overrides[i])) {
				fg, idx, err := set.face(id)
				if err != nil || idx != i {
					return ExactStep{}, fmt.Errorf("无法定位自定义壁厚面 %s", id)
				}
				local.FaceThickness[string(id)] = overrides[i][id]
				walls = append(walls, shellWall(fg))
			}
		}
		return hollowStep(&local, walls)
	})
}

// SelectExactBodies adds a read-only terminal selection to a private copy
// of the plan. Body indices refer to the same logical groups as the feature
// editor, never to the enumeration order of solids in an OCCT compound.
func (b *BuildResult) SelectExactBodies(p *ExactPlan, indices []int) (*ExactPlan, error) {
	if b == nil || p == nil || b.Retained || len(b.Bodies) == 0 || hasOpenSurface(b, p) {
		return nil, fmt.Errorf("按实体处理需要已成功重建且不含开放曲面的实体零件")
	}
	if len(indices) == 0 || len(indices) > 256 {
		return nil, fmt.Errorf("请选择 1 至 256 个实体")
	}
	roles := make([]int, len(b.Bodies))
	for _, i := range indices {
		if i < 0 || i >= len(roles) || roles[i] != 0 {
			return nil, fmt.Errorf("实体索引 %d 超出范围或重复", i)
		}
		roles[i] = 1
	}
	out := &ExactPlan{BRep: p.BRep, Steps: slices.Clone(p.Steps)}
	if len(p.materials) > 0 {
		if len(p.materials) != len(roles) {
			return nil, fmt.Errorf("精确计划中的材料与实体数量不符")
		}
		for i, role := range roles {
			if role == 1 {
				out.materials = append(out.materials, p.materials[i])
			}
		}
	}
	if len(indices) == len(roles) {
		return out, nil
	}
	const id = "selected-bodies"
	var local BuildResult
	local.captureEdit(id, b.Bodies, scopeKeep, roles, nil)
	step, err := local.bodyEdits[id].step()
	if err != nil {
		return nil, err
	}
	step.ID, step.Owner = stepID(id), id
	out.Steps = append(out.Steps, step)
	return out, nil
}
