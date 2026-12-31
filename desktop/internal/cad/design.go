package cad

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/winterlzd/openSolid/desktop/internal/formula"
)

const maxConfigurations = 128

// Only the numeric and suppression cells vary. Sketch topology, feature IDs,
// tree order and names remain shared by every configuration in the part.
type DesignTable struct {
	ActiveID string       `json:"activeId"`
	Rows     []*DesignRow `json:"rows"`
}

type DesignRow struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Variables  map[string]string `json:"variables"`
	Parameters map[string]string `json:"parameters"`
	Suppressed map[string]bool   `json:"suppressed"`
}

type DesignChange struct {
	Action     string            `json:"action"`
	ID         string            `json:"id,omitempty"`
	Name       string            `json:"name,omitempty"`
	Variables  map[string]string `json:"variables,omitempty"`
	Parameters map[string]string `json:"parameters,omitempty"`
	Suppressed map[string]bool   `json:"suppressed,omitempty"`
	CSV        string            `json:"csv,omitempty"`
}

type ConfigurationInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	SuppressedCount int    `json:"suppressedCount"`
}

type DesignVariable struct {
	Name       string  `json:"name"`
	Expression string  `json:"expression"`
	Value      float64 `json:"value"`
}

type DesignState struct {
	ActiveID       string              `json:"activeId"`
	Configurations []ConfigurationInfo `json:"configurations"`
	Variables      []DesignVariable    `json:"variables"`
	Parameters     []DesignParameter   `json:"parameters"`
}

func (table *DesignTable) row(id string) *DesignRow {
	for _, r := range table.Rows {
		if r != nil && r.ID == id {
			return r
		}
	}
	return nil
}

func (table *DesignTable) active() *DesignRow { return table.row(table.ActiveID) }

// Capture ordinary edits in the active row. A newly added parameter starts at
// its current value in all rows. Removing topology removes its columns.
func (d *Document) designCopy(bindings []parameterBinding) *DesignTable {
	source := d.Design
	if source == nil {
		source = &DesignTable{ActiveID: "default", Rows: []*DesignRow{{ID: "default", Name: "默认"}}}
	}
	table := &DesignTable{ActiveID: source.ActiveID}
	for _, r := range source.Rows {
		row := &DesignRow{ID: r.ID, Name: r.Name, Variables: map[string]string{}, Parameters: map[string]string{}, Suppressed: map[string]bool{}}
		maps.Copy(row.Variables, r.Variables)
		for _, p := range bindings {
			expr := r.Parameters[p.Key]
			if expr == "" || (r.ID == source.ActiveID && !isFormula(expr)) {
				expr = formatScalar(p.Value)
			}
			row.Parameters[p.Key] = expr
		}
		for _, f := range d.Features {
			suppressed, ok := r.Suppressed[f.ID]
			if !ok || r.ID == source.ActiveID {
				suppressed = f.Suppressed
			}
			row.Suppressed[f.ID] = suppressed
		}
		table.Rows = append(table.Rows, row)
	}
	return table
}

// SyncDesign is used when a normal command commits. Keep inactive rows
// independent from later edits, including edits made before the next switch.
func (d *Document) SyncDesign() {
	if d.Design != nil {
		d.Design = d.designCopy(d.designBindings())
	}
}

func (d *Document) DesignState() DesignState {
	bindings := d.designBindings()
	table := d.designCopy(bindings)
	active := table.active()
	state := DesignState{ActiveID: table.ActiveID, Variables: []DesignVariable{}, Parameters: []DesignParameter{}}
	for _, r := range table.Rows {
		item := ConfigurationInfo{ID: r.ID, Name: r.Name}
		for _, suppressed := range r.Suppressed {
			if suppressed {
				item.SuppressedCount++
			}
		}
		state.Configurations = append(state.Configurations, item)
	}
	values, _ := formula.Variables(active.Variables)
	for _, name := range slices.Sorted(maps.Keys(active.Variables)) {
		state.Variables = append(state.Variables, DesignVariable{name, active.Variables[name], values[name]})
	}
	for _, b := range bindings {
		p := b.DesignParameter
		p.Expression = active.Parameters[p.Key]
		p.Driven = isFormula(p.Expression)
		state.Parameters = append(state.Parameters, p)
	}
	return state
}

func validDesignLabel(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && utf8.RuneCountInString(name) <= 96 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func evalDesignExpression(expr string, vars map[string]float64) (float64, error) {
	return formula.Eval(expr, func(name string) (float64, error) {
		val, ok := vars[name]
		if !ok {
			return 0, fmt.Errorf("未定义变量 %q", name)
		}
		return val, nil
	})
}

// Radius and diameter address the same sketch circle. Store the formula on
// just one side and recompute its numeric counterpart on every variable edit.
func (r *DesignRow) syncCircleParameters(edits map[string]string) error {
	var vars map[string]float64
	for radius := range r.Parameters {
		prefix, ok := strings.CutSuffix(radius, ".radius")
		diameter := prefix + ".diameter"
		if _, paired := r.Parameters[diameter]; !ok || !paired {
			continue
		}
		_, setR := edits[radius]
		_, setD := edits[diameter]
		if setR && setD {
			return fmt.Errorf("同一圆只需指定 %s 或 %s，不能同时驱动半径和直径", radius, diameter)
		}
		if !setR && !setD && !isFormula(r.Parameters[radius]) && !isFormula(r.Parameters[diameter]) {
			continue
		}
		source, other, factor := radius, diameter, 2.0
		if setD || !setR && isFormula(r.Parameters[diameter]) {
			source, other, factor = diameter, radius, 0.5
		}
		if vars == nil {
			var err error
			vars, err = formula.Variables(r.Variables)
			if err != nil {
				return err
			}
		}
		value, err := evalDesignExpression(r.Parameters[source], vars)
		if err != nil {
			return fmt.Errorf("%s 的表达式无效，%w", source, err)
		}
		r.Parameters[other] = formatScalar(value * factor)
	}
	return nil
}

func (r *DesignRow) evaluate(bindings []parameterBinding) (map[string]float64, error) {
	vars, err := formula.Variables(r.Variables)
	if err != nil {
		return nil, err
	}
	values := map[string]float64{}
	for _, p := range bindings {
		expr := r.Parameters[p.Key]
		v, err := evalDesignExpression(expr, vars)
		if err != nil {
			return nil, fmt.Errorf("%s 的表达式无效，%w", p.Label, err)
		}
		if err := p.validate(v); err != nil {
			return nil, err
		}
		values[p.Key] = v
	}
	for radius, value := range values {
		if prefix, ok := strings.CutSuffix(radius, ".innerDiameter"); ok {
			if outer, paired := values[prefix+".outerDiameter"]; paired && outer-value <= 2e-7 {
				return nil, fmt.Errorf("%s 内径必须小于外径", prefix)
			}
		}
		if prefix, ok := strings.CutSuffix(radius, ".radius"); ok {
			diameter := prefix + ".diameter"
			if d, paired := values[diameter]; paired && (!equalDesignValue(d, 2*value) || isFormula(r.Parameters[radius]) && isFormula(r.Parameters[diameter])) {
				return nil, fmt.Errorf("%s 的半径和直径不一致或重复驱动", prefix)
			}
		}
	}
	return values, nil
}

func (d *Document) validateDesign(bindings []parameterBinding, checkLive bool) error {
	table := d.Design
	if table == nil {
		return nil
	}
	if len(table.Rows) < 1 || len(table.Rows) > maxConfigurations || table.active() == nil {
		return fmt.Errorf("配置数量应为 1 至 %d，且必须存在活动配置", maxConfigurations)
	}
	names, ids := map[string]bool{}, map[string]bool{}
	for _, r := range table.Rows {
		if r == nil || !validDesignLabel(r.Name) || !validDesignLabel(r.ID) || names[strings.ToLower(r.Name)] || ids[r.ID] {
			return fmt.Errorf("配置名称和标识必须有效且唯一")
		}
		names[strings.ToLower(r.Name)] = true
		ids[r.ID] = true
		if len(r.Parameters) != len(bindings) || len(r.Suppressed) != len(d.Features) {
			return fmt.Errorf("配置 %s 的参数列或特征列与当前模型不一致", r.Name)
		}
		for _, f := range d.Features {
			suppressed, ok := r.Suppressed[f.ID]
			if !ok || (checkLive && r == table.active() && suppressed != f.Suppressed) {
				return fmt.Errorf("配置 %s 的特征 %s 压缩状态不一致", r.Name, f.Name)
			}
		}
		values, err := r.evaluate(bindings)
		if err != nil {
			return fmt.Errorf("配置 %s，%w", r.Name, err)
		}
		// A new override column starts at the same value in every row.
		// Validate it against each row's own angle, stock and bend radius.
		if len(d.Features) > 0 && d.Features[0].Sheet != nil && len(d.Features[0].Sheet.BendRules) > 0 {
			base := *d.Features[0]
			base.Sheet = base.Sheet.Copy()
			one := Document{Features: []*Feature{&base}}
			for _, cell := range one.designBindings() {
				cell.set(values[cell.Key])
			}
			if _, err := base.Sheet.FlatLength(); err != nil {
				return fmt.Errorf("配置 %s，%w", r.Name, err)
			}
		}
		if checkLive && r == table.active() {
			for _, p := range bindings {
				if !equalDesignValue(p.Value, values[p.Key]) {
					return fmt.Errorf("活动配置与 %s 的值不一致", p.Label)
				}
			}
		}
	}
	return nil
}

// ApplyDesign returns an independent document and a matching build, or nothing.
// A failing solver, a missing support or even a failure in another imported
// CSV row must not change the current document or any linked drawing.
func (d *Document) ApplyDesign(change DesignChange) (*Document, *BuildResult, error) {
	if d.RollbackAfter != "" {
		return nil, nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	state, err := d.Checkpoint()
	if err != nil {
		return nil, nil, err
	}
	return state.ApplyDesign(change)
}

// ApplyDesignSnapshot accepts an independent serialized document.
func ApplyDesignSnapshot(raw []byte, change DesignChange) (*Document, *BuildResult, error) {
	return applyDesign(func() (*Document, error) { return UnmarshalDocument(raw) }, change, nil)
}

// ApplyDesign keeps the same immutable archive for all CSV row trials.
func (cp *PartCheckpoint) ApplyDesign(change DesignChange) (*Document, *BuildResult, error) {
	return applyDesign(cp.Restore, change, nil)
}

// ApplyDesignCheckingImports lets the host validate inactive CSV rows before
// their trial builds are discarded. The active row is returned as usual for
// final evaluation. No row is installed if any of the checks fails.
func (cp *PartCheckpoint) ApplyDesignCheckingImports(change DesignChange, checkInactive func(*Document, *BuildResult) error) (*Document, *BuildResult, error) {
	return applyDesign(cp.Restore, change, checkInactive)
}

func applyDesign(restore func() (*Document, error), change DesignChange, checkInactive func(*Document, *BuildResult) error) (*Document, *BuildResult, error) {
	trial, err := restore()
	if err != nil {
		return nil, nil, err
	}
	if trial.RollbackAfter != "" {
		return nil, nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	bindings := trial.designBindings()
	table := trial.designCopy(bindings)
	trial.Design = table
	row := table.active()
	action := strings.ToLower(strings.TrimSpace(change.Action))
	switch action {
	case "create":
		row = &DesignRow{ID: trial.NewID("cfg"), Name: strings.TrimSpace(change.Name), Parameters: maps.Clone(row.Parameters), Variables: maps.Clone(row.Variables), Suppressed: maps.Clone(row.Suppressed)}
		table.Rows = append(table.Rows, row)
		table.ActiveID = row.ID
	case "set", "rename":
		if change.ID != "" && change.ID != row.ID {
			return nil, nil, fmt.Errorf("活动配置已更改，请重新选择")
		}
		if action == "rename" || change.Name != "" {
			row.Name = strings.TrimSpace(change.Name)
		}
	case "activate", "delete":
		row = table.row(change.ID)
		if row == nil {
			return nil, nil, fmt.Errorf("找不到指定配置")
		}
		if action == "activate" {
			table.ActiveID = row.ID
		} else {
			if len(table.Rows) == 1 {
				return nil, nil, fmt.Errorf("零件至少保留一个配置")
			}
			table.Rows = slices.DeleteFunc(table.Rows, func(r *DesignRow) bool { return r == row })
			if row.ID == table.ActiveID {
				table.ActiveID = table.Rows[0].ID
			}
		}
	case "import_csv":
		table, err = trial.parseDesignCSV(change.CSV, bindings)
		if err != nil {
			return nil, nil, err
		}
		trial.Design = table
	default:
		return nil, nil, fmt.Errorf("未知配置操作 %q", change.Action)
	}
	if action == "set" || action == "create" {
		for k, v := range change.Variables {
			if strings.TrimSpace(v) == "" {
				delete(row.Variables, k)
			} else {
				row.Variables[k] = strings.TrimSpace(v)
			}
		}
		for k, v := range change.Parameters {
			if _, ok := row.Parameters[k]; !ok {
				return nil, nil, fmt.Errorf("未知参数 %s", k)
			}
			row.Parameters[k] = strings.TrimSpace(v)
		}
		if err := row.syncCircleParameters(change.Parameters); err != nil {
			return nil, nil, err
		}
		for k, v := range change.Suppressed {
			if _, ok := row.Suppressed[k]; !ok {
				return nil, nil, fmt.Errorf("未知特征 %s", k)
			}
			row.Suppressed[k] = v
		}
	} else if len(change.Variables)+len(change.Parameters)+len(change.Suppressed) > 0 {
		return nil, nil, fmt.Errorf("请通过 create 或 set 修改配置参数")
	}
	if err := trial.validateDesign(bindings, false); err != nil {
		return nil, nil, err
	}
	if action == "import_csv" {
		for _, other := range table.Rows {
			if other.ID == table.ActiveID {
				continue
			}
			cp, err := restore()
			if err != nil {
				return nil, nil, err
			}
			build, err := cp.applyDesignRow(other)
			if err == nil && checkInactive != nil {
				err = checkInactive(cp, build)
			}
			if err != nil {
				return nil, nil, fmt.Errorf("配置 %s，%w", other.Name, err)
			}
		}
	}
	build, err := trial.applyDesignRow(table.active())
	if err != nil {
		return nil, nil, fmt.Errorf("配置 %s，%w", table.active().Name, err)
	}
	return trial, build, nil
}

func (d *Document) applyDesignRow(row *DesignRow) (*BuildResult, error) {
	bindings := d.designBindings()
	values, err := row.evaluate(bindings)
	if err != nil {
		return nil, err
	}
	changed := map[*Sketch]*Sketch{}
	for _, p := range bindings {
		v := values[p.Key]
		if v != p.Value {
			if p.sketch != nil {
				if _, exists := changed[p.sketch]; !exists {
					changed[p.sketch] = nil
					if len(p.sketch.Corners) > 0 {
						changed[p.sketch] = p.sketch.Clone()
					}
				}
			}
			p.set(v)
		}
	}
	for _, p := range bindings {
		if p.finish == nil {
			continue
		}
		if _, ok := changed[p.sketch]; ok {
			if err := p.finish(); err != nil {
				return nil, err
			}
		}
	}
	for _, f := range d.Features {
		f.Suppressed = row.Suppressed[f.ID]
		// Suppressed entries are skipped by Rebuild. Validate the persisted
		// profile as well so it remains readable and can be unsuppressed.
		if err := f.validateFeatureOptions(); err != nil {
			return nil, err
		}
		if f.Kind == FeatSheet && f.Suppressed {
			if _, err := f.Sheet.Profile(f.ID, PlaneXY()); err != nil {
				return nil, err
			}
		}
		if f.Kind == FeatRevolve && f.Both && f.Angle+f.Angle2 > 360+1e-8 {
			return nil, fmt.Errorf("%s 双向旋转总角度超过 360°", f.Name)
		}
		if f.Kind == FeatHole {
			if _, err := f.HoleSection(); err != nil {
				return nil, fmt.Errorf("%s：%w", f.Name, err)
			}
		}
	}
	for _, s := range d.Sketches {
		if before, ok := changed[s]; ok {
			result := Solve(s, SolveOptions{})
			if !result.Solved {
				return nil, fmt.Errorf("%s 尺寸求解失败，%s", s.Name, result.Message)
			}
			if before != nil {
				if err := before.CheckCornerProfile(s); err != nil {
					return nil, fmt.Errorf("%s %w", s.Name, err)
				}
			}
		}
	}
	build := d.RebuildFrom(nil)
	for _, f := range d.Features {
		if !f.Suppressed && f.Error != "" {
			return nil, fmt.Errorf("%s 重建失败，%s", f.Name, f.Error)
		}
	}
	for _, s := range d.Sketches {
		if msg := build.SupportErrors[s.ID]; msg != "" {
			return nil, fmt.Errorf("%s 支撑失效，%s", s.Name, msg)
		}
	}
	if err := d.CheckDatumChanges(nil, build); err != nil {
		return nil, err
	}
	if build.Error != "" || math.IsNaN(build.Volume) || math.IsInf(build.Volume, 0) {
		return nil, fmt.Errorf("重建失败，%s", build.Error)
	}
	return build, nil
}
