package cad

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Stock lengths are interchangeable only for the same series, profile
// and material. EndTrim applies at both ends of every purchased bar.
// One saw kerf is reserved per blank, including the last one.
type WeldmentStockOptions struct {
	Lengths   []float64 `json:"lengths"`
	Kerf      float64   `json:"kerf,omitempty"`
	EndTrim   float64   `json:"endTrim,omitempty"`
	Allowance float64   `json:"allowance,omitempty"`
}

type WeldmentCut struct {
	MemberID  string  `json:"memberId"`
	BodyIndex int     `json:"bodyIndex"`
	Finished  float64 `json:"finished"`
	Blank     float64 `json:"blank"`
	From      float64 `json:"from"`
	To        float64 `json:"to"`
	Angle1    float64 `json:"angle1"`
	Angle2    float64 `json:"angle2"`
}

type WeldmentBar struct {
	Number    int           `json:"number"`
	Profile   string        `json:"profile"`
	Material  string        `json:"material"`
	Length    float64       `json:"length"`
	Remainder float64       `json:"remainder"`
	Cuts      []WeldmentCut `json:"cuts"`
}

type WeldmentStockPlan struct {
	Options     WeldmentStockOptions `json:"options"`
	BarCount    int                  `json:"barCount"`
	CutCount    int                  `json:"cutCount"`
	Excluded    int                  `json:"excluded"`
	Purchased   float64              `json:"purchased"`
	Finished    float64              `json:"finished"`
	ProcessLoss float64              `json:"processLoss"`
	Remainder   float64              `json:"remainder"`
	Utilization float64              `json:"utilization"`
	Optimal     bool                 `json:"optimal"`
	Bars        []WeldmentBar        `json:"bars"`
}

type stockPiece struct {
	member WeldmentMemberRecord
	length int64
}
type stockBin struct {
	used  int64
	parts []int
}

func stockMM(u int64) float64  { return float64(u) / 1000 }
func stockUM(mm float64) int64 { return int64(math.Ceil(mm*1000 - 1e-6)) }

func (o WeldmentStockOptions) validate() ([]int64, error) {
	if len(o.Lengths) < 1 || len(o.Lengths) > 16 {
		return nil, fmt.Errorf("请指定 1 至 16 种采购长度")
	}
	for _, v := range []float64{o.EndTrim, o.Kerf, o.Allowance} {
		if !isFinite(v) || v < 0 || v > 1e6 {
			return nil, fmt.Errorf("锯缝、端部修整量和毛坯余量须为非负有限长度")
		}
	}
	lengths := make([]int64, 0, len(o.Lengths))
	for _, l := range o.Lengths {
		if !isFinite(l) || l <= 0 || l > 1e6 {
			return nil, fmt.Errorf("采购长度应大于零且不超过 1000000 mm")
		}
		n := int64(math.Floor(l*1000 + 1e-6))
		if n <= 2*stockUM(o.EndTrim)+stockUM(o.Kerf)+stockUM(o.Allowance) {
			return nil, fmt.Errorf("采购长度 %g mm 不足以覆盖工艺余量", l)
		}
		lengths = append(lengths, n)
	}
	slices.Sort(lengths)
	return slices.Compact(lengths), nil
}

// Minimize purchased length, then the number of bars. Start with a
// decreasing best-fit packing at each possible stock length, resizing
// each bar to the shortest purchasable length containing its cuts.
// For small sets enumerate distinct loads with a shared work budget.
func packStock(pieces []stockPiece, lengths []int64, trim int64, budget *int) ([]stockBin, bool) {
	slices.SortStableFunc(pieces, func(a, b stockPiece) int { return cmp.Compare(b.length, a.length) })
	price := func(used int64) int64 {
		i, _ := slices.BinarySearch(lengths, used+2*trim)
		return lengths[i]
	}
	var best []stockBin
	var bestCost int64
	save := func(bins []stockBin, cost int64) {
		if best != nil && (cost > bestCost || cost == bestCost && len(bins) >= len(best)) {
			return
		}
		bestCost = cost
		best = slices.Clone(bins)
		for i := range best {
			best[i].parts = slices.Clone(best[i].parts)
		}
	}
	capacity := lengths[len(lengths)-1] - 2*trim
	for _, length := range lengths {
		cap := length - 2*trim
		if cap < pieces[0].length {
			continue
		}
		var bins []stockBin
		for i, p := range pieces {
			j := -1
			for k, b := range bins {
				if b.used+p.length <= cap && (j < 0 || bins[j].used < b.used) {
					j = k
				}
			}
			if j < 0 {
				j = len(bins)
				bins = append(bins, stockBin{})
			}
			bins[j].used += p.length
			bins[j].parts = append(bins[j].parts, i)
		}
		var cost int64
		for _, b := range bins {
			cost += price(b.used)
		}
		save(bins, cost)
	}
	var total int64
	for _, p := range pieces {
		total += p.length
	}
	minBars := (total + capacity - 1) / capacity
	if len(lengths) == 1 && int64(len(best)) == minBars {
		return best, true
	}
	if len(pieces) > 24 || *budget <= 0 {
		return best, false
	}
	var search func(int, []stockBin, int64)
	complete := true
	search = func(i int, bins []stockBin, cost int64) {
		lower := max(cost, total+2*trim*max(minBars, int64(len(bins))))
		if lower > bestCost || lower == bestCost && len(bins) >= len(best) {
			return
		}
		if i == len(pieces) {
			save(bins, cost)
			return
		}
		if *budget <= 0 {
			complete = false
			return
		}
		*budget--
		l := pieces[i].length
		for j, b := range bins {
			if b.used+l > capacity {
				continue
			}
			// Adding to either of two equally loaded bars is symmetric.
			dup := false
			for k := 0; k < j; k++ {
				if bins[k].used == b.used {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			bins[j] = stockBin{used: b.used + l, parts: append(b.parts, i)}
			search(i+1, bins, cost+price(b.used+l)-price(b.used))
			bins[j] = b
			if !complete {
				return
			}
		}
		search(i+1, append(bins, stockBin{l, []int{i}}), cost+price(l))
	}
	search(0, nil, 0)
	return best, complete
}

func (d *Document) PlanWeldmentStock(build *BuildResult, o WeldmentStockOptions) (*WeldmentStockPlan, error) {
	if err := d.CheckGeometryHistory(build); err != nil {
		return nil, err
	}
	lengths, err := o.validate()
	if err != nil {
		return nil, err
	}
	if build.Weldment == nil || len(build.Weldment.Members) == 0 {
		return nil, fmt.Errorf("当前零件没有焊件")
	}
	if len(build.Weldment.Members) > 4096 {
		return nil, fmt.Errorf("单次排料最多支持 4096 个构件")
	}
	trim, kerf, extra := stockUM(o.EndTrim), stockUM(o.Kerf), stockUM(o.Allowance)
	plan := &WeldmentStockPlan{Optimal: true, Options: WeldmentStockOptions{EndTrim: stockMM(trim), Kerf: stockMM(kerf), Allowance: stockMM(extra)}}
	for _, l := range lengths {
		plan.Options.Lengths = append(plan.Options.Lengths, stockMM(l))
	}
	type stockKey struct{ profile, material, materialID string }
	groups := map[stockKey][]stockPiece{}
	var order []stockKey
	for _, m := range build.Weldment.Members {
		if m.Kind != "structural_member" || !m.Straight {
			plan.Excluded++
			continue
		}
		if err := m.verifyStock(build.Bodies); err != nil {
			return nil, err
		}
		if m.recipe.problem != "" {
			return nil, fmt.Errorf("构件 %s 无法排料，%s", m.ID, m.recipe.problem)
		}
		length := stockUM(m.recipe.length) + extra + kerf
		if length+2*trim > lengths[len(lengths)-1] {
			return nil, fmt.Errorf("构件 %s（%s）含余量至少需 %g mm，超过最长采购料", m.ID, m.Description, stockMM(length+2*trim))
		}
		key := stockKey{m.Description, d.weldmentMaterialName(m.Material, m.BodyID), m.Material}
		if len(groups[key]) == 0 {
			order = append(order, key)
		}
		groups[key] = append(groups[key], stockPiece{m, length})
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("没有可排料的直线构件")
	}
	budget := 200000
	var purchased, finished, rem int64
	for _, key := range order {
		pieces := groups[key]
		bins, complete := packStock(pieces, lengths, trim, &budget)
		plan.Optimal = plan.Optimal && complete
		for _, bin := range bins {
			idx, _ := slices.BinarySearch(lengths, bin.used+2*trim)
			length := lengths[idx]
			leftover := length - bin.used - 2*trim
			bar := WeldmentBar{Number: len(plan.Bars) + 1, Profile: key.profile, Material: key.material, Length: stockMM(length), Remainder: stockMM(leftover)}
			pos := trim
			for _, i := range bin.parts {
				p := pieces[i]
				m := p.member
				part := p.length - kerf - extra
				end := pos + part + extra
				bar.Cuts = append(bar.Cuts, WeldmentCut{m.ID, m.BodyIndex, stockMM(part), stockMM(part + extra), stockMM(pos), stockMM(end), m.Angle1Deg, m.Angle2Deg})
				pos = end + kerf
				finished += part
				plan.CutCount++
			}
			purchased += length
			rem += leftover
			plan.Bars = append(plan.Bars, bar)
		}
	}
	plan.BarCount = len(plan.Bars)
	plan.Finished, plan.Purchased, plan.Remainder = stockMM(finished), stockMM(purchased), stockMM(rem)
	plan.ProcessLoss = stockMM(purchased - finished - rem)
	plan.Utilization = float64(finished) / float64(purchased)
	return plan, nil
}

// WriteWeldmentCSV lists finished pieces, or the actual cuts in each
// purchased bar when stock options are supplied.
func (d *Document) WriteWeldmentCSV(w io.Writer, build *BuildResult, o *WeldmentStockOptions) error {
	if err := d.CheckGeometryHistory(build); err != nil {
		return err
	}
	if build.Weldment == nil || len(build.Weldment.CutList.Items) == 0 {
		return fmt.Errorf("当前零件没有可导出的焊件清单")
	}
	writer := csv.NewWriter(w)
	writer.UseCRLF = true
	write := func(cells ...string) error {
		for i, c := range cells {
			cells[i] = quoteCSVCell(strings.TrimSpace(c))
		}
		return writer.Write(cells)
	}
	decimal := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	if o == nil {
		if err := write("item", "kind", "profile", "material", "qty", "length_mm", "angle_min_deg", "angle_max_deg", "unit_kg", "total_kg", "member_ids"); err != nil {
			return err
		}
		for _, item := range build.Weldment.CutList.Items {
			if err := write(strconv.Itoa(item.ItemNo), item.Kind, item.Description, item.Material, strconv.Itoa(item.Quantity),
				decimal(item.LengthMM), decimal(item.Angle1Deg), decimal(item.Angle2Deg), decimal(item.UnitMassKg), decimal(item.TotalMassKg), strings.Join(item.MemberIDs, " ")); err != nil {
				return err
			}
		}
	} else {
		plan, err := d.PlanWeldmentStock(build, *o)
		if err != nil {
			return err
		}
		if err := write("bar", "profile", "material", "stock_mm", "member", "finished_mm", "blank_mm", "from_mm", "to_mm", "angle_1_deg", "angle_2_deg", "kerf_mm", "end_trim_mm", "remainder_mm"); err != nil {
			return err
		}
		for _, bar := range plan.Bars {
			for i, cut := range bar.Cuts {
				remainder := ""
				if i == len(bar.Cuts)-1 {
					remainder = decimal(bar.Remainder)
				}
				if err := write(strconv.Itoa(bar.Number), bar.Profile, bar.Material, decimal(bar.Length), cut.MemberID, decimal(cut.Finished), decimal(cut.Blank),
					decimal(cut.From), decimal(cut.To), decimal(cut.Angle1), decimal(cut.Angle2), decimal(plan.Options.Kerf), decimal(plan.Options.EndTrim), remainder); err != nil {
					return err
				}
			}
		}
	}
	writer.Flush()
	return writer.Error()
}
