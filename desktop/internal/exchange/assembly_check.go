package exchange

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// ExactPair contains a closest-point witness, or the mass centre of the
// intersection when the two products overlap. All coordinates are world mm.
type ExactPair struct {
	CompA    string      `json:"compA"`
	CompB    string      `json:"compB"`
	NameA    string      `json:"nameA"`
	NameB    string      `json:"nameB"`
	Distance float64     `json:"distance"`
	Volume   float64     `json:"volume,omitempty"`
	PointA   [3]float64  `json:"pointA"`
	PointB   [3]float64  `json:"pointB"`
	Centroid *[3]float64 `json:"centroid,omitempty"`
	Status   string      `json:"status"`
}

type AssemblyCheck struct {
	Kernel            string      `json:"kernel"`
	DocID             string      `json:"docId,omitempty"`
	Revision          int         `json:"revision"`
	ComponentCount    int         `json:"componentCount"`
	Examined          int         `json:"examined"`
	ReusedPairs       int         `json:"reusedPairs,omitempty"`
	Threshold         float64     `json:"threshold"`
	MinDistance       float64     `json:"minDistance"`
	Nearest           ExactPair   `json:"nearest"`
	HasInterference   bool        `json:"hasInterference"`
	InterferenceCount int         `json:"interferenceCount"`
	ContactCount      int         `json:"contactCount"`
	ViolationCount    int         `json:"violationCount"`
	TotalVolume       float64     `json:"totalVolume"`
	Pairs             []ExactPair `json:"pairs"`
	Truncated         bool        `json:"truncated,omitempty"`
	Summary           string      `json:"summary"`
}

// CheckAssembly evaluates every distinct product definition only once. The
// native worker bounds result size independently of the number of collisions.
// A zero threshold requests intersections and optional touching pairs only.
func CheckAssembly(plan *cad.ExactAssemblyPlan, threshold float64, ignoreTouching bool, limit int) (AssemblyCheck, error) {
	return checkAssembly(context.Background(), plan, threshold, ignoreTouching, limit)
}

func checkAssembly(ctx context.Context, plan *cad.ExactAssemblyPlan, threshold float64, ignoreTouching bool, limit int) (AssemblyCheck, error) {
	var out AssemblyCheck
	if plan == nil || len(plan.Instances) < 2 {
		return out, fmt.Errorf("精确间隙检查至少需要两个未压缩的零件实例")
	}
	if !isFiniteFloat64(threshold) || threshold < 0 || threshold >= 1e10 || limit < 1 || limit > 256 {
		return out, fmt.Errorf("精确间隙阈值或返回数量无效")
	}
	var ignore uint32
	if ignoreTouching {
		ignore = 1
	}
	encode := func(w io.Writer) error {
		if err := binary.Write(w, binary.LittleEndian, threshold); err != nil {
			return err
		}
		if err := binary.Write(w, binary.LittleEndian, [2]uint32{ignore, uint32(limit)}); err != nil {
			return err
		}
		// Only the solved world placements are needed, no XDE hierarchy.
		flat := cad.ExactAssemblyPlan{Parts: plan.Parts, Instances: append([]cad.ExactInstance(nil), plan.Instances...)}
		for i := range flat.Instances {
			flat.Instances[i].Group = 0
		}
		return writeAssemblyRequest(w, &flat)
	}
	err := runContext(ctx, "check-assembly", prepareHistory(encode), func(_ string, data []byte) error {
		var err error
		out, err = readCheck(data, plan, threshold, ignore, limit)
		return err
	})
	if err != nil {
		return AssemblyCheck{}, err
	}
	return out, nil
}

func readCheck(data []byte, plan *cad.ExactAssemblyPlan, threshold float64, ignore uint32, limit int) (AssemblyCheck, error) {
	var out AssemblyCheck
	bad := fmt.Errorf("OCCT 装配检查数据无效")
	if len(data) < 120 || string(data[:4]) != "OSC1" {
		return out, bad
	}
	r := bytes.NewReader(data[4:])
	read := func(v any) bool { return binary.Read(r, binary.LittleEndian, v) == nil }
	var counts [7]uint32
	var totals [2]float64
	if !read(&counts) || !read(&totals) {
		return out, bad
	}
	n, examined, overlaps, touch, violations, size := int(counts[0]), int(counts[1]), int(counts[2]), int(counts[3]), int(counts[4]), int(counts[5])
	var reused int
	if r.Len() == (size+1)*72+4 {
		reused = int(binary.LittleEndian.Uint32(data[len(data)-4:]))
		if reused <= 0 || reused >= examined {
			return out, bad
		}
		r = bytes.NewReader(data[48 : len(data)-4])
	}
	required := overlaps
	if ignore == 0 {
		required += touch
	}
	if n != len(plan.Instances) || examined < 1 || examined > n*(n-1)/2 || overlaps+touch > examined ||
		counts[6] != ignore || violations < required || violations > examined-(overlaps+touch-required) ||
		threshold == 0 && violations != required || size != min(violations, limit) || r.Len() != (size+1)*72 ||
		!isFiniteFloat64(totals[0]) || totals[0] < 0 || !isFiniteFloat64(totals[1]) || totals[1] < 0 ||
		(totals[1] > 0) != (overlaps > 0) || (totals[0] == 0) != (overlaps+touch > 0) {
		return out, bad
	}
	out = AssemblyCheck{Kernel: "OCCT 7.9.3", ComponentCount: n, Examined: examined, ReusedPairs: reused, Threshold: threshold, MinDistance: totals[0],
		HasInterference: overlaps > 0, InterferenceCount: overlaps, ContactCount: touch,
		ViolationCount: violations, TotalVolume: totals[1], Truncated: size < violations, Pairs: make([]ExactPair, 0, size)}
	seen := map[[2]uint32]bool{}
	for row := -1; row < size; row++ {
		var ids [2]uint32
		var v [8]float64
		if !read(&ids) || !read(&v) || ids[0] >= ids[1] || ids[1] >= uint32(n) || seen[ids] {
			return out, bad
		}
		for _, value := range v {
			if !isFiniteFloat64(value) {
				return out, bad
			}
		}
		if v[0] < totals[0] || v[1] < 0 || v[1] > totals[1] || v[1] > 0 && v[0] != 0 {
			return out, bad
		}
		a, b := plan.Instances[ids[0]], plan.Instances[ids[1]]
		p := ExactPair{CompA: a.ID, CompB: b.ID, NameA: a.Name, NameB: b.Name, Distance: v[0], Volume: v[1],
			PointA: [3]float64(v[2:5]), PointB: [3]float64(v[5:8])}
		delta := math.Hypot(math.Hypot(v[2]-v[5], v[3]-v[6]), v[4]-v[7])
		if math.Abs(delta-p.Distance) > math.Max(1e-6, 1e-8*p.Distance) {
			return out, bad
		}
		switch {
		case p.Volume > 0:
			p.Status = "interference"
			p.Centroid = &p.PointA
		case p.Distance == 0:
			p.Status = "contact"
		case p.Distance < threshold:
			p.Status = "clearance_violation"
		default:
			p.Status = "clear"
		}
		if row < 0 {
			if p.Distance != out.MinDistance {
				return out, bad
			}
			out.Nearest = p
			continue
		}
		if p.Status == "clear" || ignore != 0 && p.Status == "contact" {
			return out, bad
		}
		seen[ids] = true
		out.Pairs = append(out.Pairs, p)
	}
	out.Summary = fmt.Sprintf("OCCT 检查 %d 个实例，最小间隙 %.8g mm，干涉 %d 对，接触 %d 对，命中 %d 对", n, out.MinDistance, overlaps, touch, violations)
	return out, nil
}
