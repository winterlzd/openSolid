package exchange

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// LinearTravelOptions describes a virtual translation from the assembled pose.
// The two IDs refer to physical leaves, including nested occurrences.
type LinearTravelOptions struct {
	ComponentID string   `json:"componentId"`
	AgainstID   string   `json:"againstId"`
	Direction   cad.Vec3 `json:"direction"`
	MinOffset   float64  `json:"minOffset"`
	MaxOffset   float64  `json:"maxOffset"`
	Intervals   int      `json:"intervals"`
	Tolerance   float64  `json:"tolerance"`
}

type TravelEndpoint struct {
	Offset       float64  `json:"offset"`
	Position     cad.Vec3 `json:"position"`
	CenterOfMass cad.Vec3 `json:"centerOfMass"`
	// Absent at a scan boundary. Zero can be an interfering sample.
	BlockedOffset *float64 `json:"blockedOffset,omitempty"`
}

type TravelRange struct {
	Start TravelEndpoint `json:"start"`
	End   TravelEndpoint `json:"end"`
	Span  float64        `json:"span"`
}

type LinearTravelResult struct {
	DocID       string        `json:"docId"`
	Revision    int           `json:"revision"`
	ComponentID string        `json:"componentId"`
	AgainstID   string        `json:"againstId"`
	Direction   cad.Vec3      `json:"direction"`
	Kernel      string        `json:"kernel"`
	Sampled     bool          `json:"sampled"`
	Step        float64       `json:"step"`
	Tolerance   float64       `json:"tolerance"`
	Checks      int           `json:"checks"`
	Mass        float64       `json:"mass"`
	Ranges      []TravelRange `json:"ranges"`
}

func (o *LinearTravelOptions) normalize() error {
	if o.Intervals == 0 {
		o.Intervals = 12
	}
	if o.Tolerance == 0 {
		o.Tolerance = 0.001
	}
	if o.ComponentID == "" || o.AgainstID == "" || o.ComponentID == o.AgainstID {
		return fmt.Errorf("请选择两个不同的零件实例")
	}
	if length := o.Direction.Len(); !isFiniteFloat64(length) || length < 1e-12 {
		return fmt.Errorf("行程方向应为非零有限向量")
	}
	o.Direction = o.Direction.Unit()
	if !(o.MinOffset >= -1e7 && o.MaxOffset <= 1e7 && o.MinOffset < o.MaxOffset) || o.Intervals < 2 || o.Intervals > 64 {
		return fmt.Errorf("请输入递增的偏移范围（±10⁷ mm）和 2–64 个采样区间")
	}
	if !(o.Tolerance >= 1e-5 && o.Tolerance <= 1 && o.Tolerance < (o.MaxOffset-o.MinOffset)/float64(o.Intervals)) {
		return fmt.Errorf("行程边界容差须在 0.00001–1 mm 之间并小于采样步长")
	}
	return nil
}

// LinearTravel keeps all source poses, mates and fixed states intact. OCCT
// evaluates the common volume at each trial. Sliding contact is admissible.
func LinearTravel(ctx context.Context, plan *cad.ExactAssemblyPlan, opts LinearTravelOptions, hints []float64, guard func() error) (LinearTravelResult, error) {
	var empty LinearTravelResult
	if err := opts.normalize(); err != nil {
		return empty, err
	}
	if plan == nil || len(plan.Instances) != 2 {
		return empty, fmt.Errorf("行程检查仅支持两个活动零件实例")
	}
	trial := *plan
	trial.Instances = slices.Clone(plan.Instances)
	moving := 0
	if trial.Instances[1].ID == opts.ComponentID {
		moving = 1
	}
	if trial.Instances[moving].ID != opts.ComponentID || trial.Instances[1-moving].ID != opts.AgainstID {
		return empty, fmt.Errorf("请使用装配中两个具体零件的完整实例 ID")
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	// Integrate each definition only once. Rigid translation cannot change
	// its local moments, so all endpoint centres use the same mass basis.
	var moments []cad.SolidMoments
	err := runContext(ctx, "inspect-assembly", prepareHistory(func(w io.Writer) error {
		return writeAssemblyRequest(w, plan)
	}), func(_ string, data []byte) error {
		r := bytes.NewReader(data[4:])
		model, err := cad.ReadShapeMetrics(r, string(data[:4]) == "OSM2")
		if err != nil {
			return err
		}
		moments, err = readProductMoments(data[len(data)-r.Len():], model.Volume, plan)
		return err
	})
	if err != nil {
		return empty, err
	}
	mass, err := cad.CombineExactMass(moments, plan, 0)
	if err != nil {
		return empty, err
	}
	origin := plan.Instances[moving].Pose.Pos
	place := func(offset float64) {
		trial.Instances[moving].Pose.Pos = origin.Add(opts.Direction.Scale(offset))
	}
	result, err := sampleTravel(opts, hints, func(offset float64) (ExactPair, error) {
		if err := ctx.Err(); err != nil {
			return ExactPair{}, err
		}
		if guard != nil {
			if err := guard(); err != nil {
				return ExactPair{}, err
			}
		}
		place(offset)
		check, err := checkAssembly(ctx, &trial, 0, false, 1)
		return check.Nearest, err
	})
	if err != nil {
		return empty, err
	}
	result.Mass = mass.Mass
	for i := range result.Ranges {
		span := &result.Ranges[i]
		for _, endpoint := range []*TravelEndpoint{&span.Start, &span.End} {
			place(endpoint.Offset)
			props, err := cad.CombineExactMass(moments, &trial, 0)
			if err != nil {
				return empty, err
			}
			endpoint.Position = trial.Instances[moving].Pose.Pos
			endpoint.CenterOfMass = props.CenterOfMass
		}
	}
	return result, nil
}

// Refine only observed state changes. Both offsets in each bracket have
// witnesses. Sub-step obstructions can be missed, so never report a proof of
// continuous clearance, or treat the ends of the requested scan as hard stops.
func sampleTravel(o LinearTravelOptions, hints []float64, probe func(float64) (ExactPair, error)) (LinearTravelResult, error) {
	out := LinearTravelResult{ComponentID: o.ComponentID, AgainstID: o.AgainstID, Direction: o.Direction,
		Kernel: "OCCT 7.9.3", Sampled: true, Tolerance: o.Tolerance, Step: (o.MaxOffset - o.MinOffset) / float64(o.Intervals), Ranges: []TravelRange{}}
	check := func(x float64) (ExactPair, error) {
		if out.Checks >= 160 {
			return ExactPair{}, fmt.Errorf("行程检查超过 160 次，请缩小范围或增大容差")
		}
		out.Checks++
		p, err := probe(x)
		if err != nil {
			return ExactPair{}, fmt.Errorf("行程 %.9g mm 处的检查失败，%w", x, err)
		}
		return p, nil
	}
	refine := func(free, blocked float64) (TravelEndpoint, error) {
		// A planar stop often lies exactly on one of the proposed planes.
		// Only try the closest one. Retain any measured interference even
		// when the proposed plane is not the true boundary.
		candidate := blocked
		for _, h := range hints {
			if h >= min(free, blocked) && h <= max(free, blocked) && math.Abs(h-free) < math.Abs(candidate-free) {
				candidate = h
			}
		}
		if candidate != blocked && math.Abs(free-blocked) > o.Tolerance {
			hit := candidate + math.Copysign(o.Tolerance*0.75, blocked-free)
			if math.Abs(hit-free) > math.Abs(blocked-free) {
				hit = blocked
			}
			if candidate != free {
				p, err := check(candidate)
				if err != nil {
					return TravelEndpoint{}, err
				}
				if p.Volume > 0 {
					blocked = candidate
				} else {
					free = candidate
				}
			}
			if candidate == free && hit != blocked {
				q, err := check(hit)
				if err != nil {
					return TravelEndpoint{}, err
				}
				if q.Volume > 0 {
					return TravelEndpoint{Offset: candidate, BlockedOffset: &hit}, nil
				}
				free = hit
			}
		}
		for math.Abs(free-blocked) > o.Tolerance {
			mid := (free + blocked) / 2
			p, err := check(mid)
			if err != nil {
				return TravelEndpoint{}, err
			}
			if p.Volume > 0 {
				blocked = mid
			} else {
				free = mid
			}
		}
		return TravelEndpoint{Offset: free, BlockedOffset: &blocked}, nil
	}
	var start TravelEndpoint
	last := o.MinOffset
	prev, err := check(last)
	if err != nil {
		return LinearTravelResult{}, err
	}
	start.Offset = last
	for i := 1; i <= o.Intervals; i++ {
		x := o.MinOffset + float64(i)*out.Step
		if i == o.Intervals {
			x = o.MaxOffset
		}
		// Distance to the fixed solid decreases by at most the translation.
		// Keep a measured neighbour on either side of every potential change.
		if i < o.Intervals && prev.Distance > x-last+out.Step+1e-6 {
			continue
		}
		p, err := check(x)
		if err != nil {
			return LinearTravelResult{}, err
		}
		if prev.Volume > 0 && p.Volume == 0 {
			start, err = refine(x, last)
		} else if prev.Volume == 0 && p.Volume > 0 {
			var end TravelEndpoint
			end, err = refine(last, x)
			out.Ranges = append(out.Ranges, TravelRange{start, end, end.Offset - start.Offset})
		}
		if err != nil {
			return LinearTravelResult{}, err
		}
		last, prev = x, p
	}
	if prev.Volume == 0 {
		out.Ranges = append(out.Ranges, TravelRange{start, TravelEndpoint{Offset: last}, last - start.Offset})
	}
	return out, nil
}
