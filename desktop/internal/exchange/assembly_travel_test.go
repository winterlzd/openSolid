package exchange

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSampleTravelIntervalsAndLimits(t *testing.T) {
	o := LinearTravelOptions{ComponentID: "slide", AgainstID: "guide", Direction: cad.V3(0, 0, -7), MinOffset: -20, MaxOffset: 20, Intervals: 8}
	if err := o.normalize(); err != nil || o.Direction.Z != -1 {
		t.Fatal(err, o)
	}
	probe := func(x float64) (ExactPair, error) {
		if x < -12 || x > -4 && x < 3 || x > 13 {
			return ExactPair{Volume: 1}, nil
		}
		return ExactPair{Status: "contact"}, nil
	}
	for _, hints := range [][]float64{nil, {-12, -4, 3, 13}, {-10.5, -2, 3.5, 14}} {
		r, err := sampleTravel(o, hints, probe)
		if err != nil || len(r.Ranges) != 2 || !r.Sampled || r.Step != 5 {
			t.Fatal(err, r)
		}
		for i, interval := range r.Ranges {
			for j, e := range []TravelEndpoint{interval.Start, interval.End} {
				want := []float64{-12, -4, 3, 13}[2*i+j]
				if e.BlockedOffset == nil || math.Abs(*e.BlockedOffset-e.Offset) > o.Tolerance || math.Abs(e.Offset-want) > o.Tolerance {
					t.Fatal(e)
				}
				clear, _ := probe(e.Offset)
				blocked, _ := probe(*e.BlockedOffset)
				if clear.Volume > 0 || blocked.Volume == 0 {
					t.Fatal("invalid bracket", e)
				}
			}
		}
		if len(hints) > 0 && hints[0] == -12 && r.Checks > 17 {
			t.Fatal("failed to use verified planes", r)
		}
	}
	far, err := sampleTravel(o, nil, func(x float64) (ExactPair, error) { return ExactPair{Distance: 100 - x}, nil })
	if err != nil || far.Checks != 2 || len(far.Ranges) != 1 || far.Ranges[0].Span != 40 || far.Ranges[0].Start.BlockedOffset != nil || far.Ranges[0].End.BlockedOffset != nil {
		t.Fatal(err, far)
	}
	blocked, err := sampleTravel(o, nil, func(float64) (ExactPair, error) { return ExactPair{Volume: 0.1}, nil })
	if err != nil || len(blocked.Ranges) != 0 {
		t.Fatal(err, blocked)
	}
	partial, err := sampleTravel(o, nil, func(x float64) (ExactPair, error) {
		if x >= 10 {
			return ExactPair{}, context.Canceled
		}
		return probe(x)
	})
	if !errors.Is(err, context.Canceled) || len(partial.Ranges) > 0 {
		t.Fatal(err, partial)
	}
	// A single free position is a zero-length range with a witness on each side.
	point, err := sampleTravel(o, nil, func(x float64) (ExactPair, error) {
		return ExactPair{Volume: math.Abs(x)}, nil
	})
	if err != nil || len(point.Ranges) != 1 || point.Ranges[0].Span != 0 || point.Ranges[0].Start.Offset != 0 || point.Ranges[0].Start.BlockedOffset == nil || point.Ranges[0].End.BlockedOffset == nil {
		t.Fatal(err, point)
	}
	// A probe at an imperfect stop hint finds a narrow rib. The next
	// binary search must not skip over that already observed interference.
	o.MinOffset, o.MaxOffset, o.Intervals = -10, 10, 2
	rib, err := sampleTravel(o, []float64{-2, 2}, func(x float64) (ExactPair, error) {
		x = math.Abs(x)
		if x >= 9 || (x > 1.8 && x < 2.1) {
			return ExactPair{Volume: 1}, nil
		}
		return ExactPair{}, nil
	})
	if err != nil || len(rib.Ranges) != 1 || math.Abs(rib.Ranges[0].Span-3.6) > 2*o.Tolerance {
		t.Fatal(err, rib)
	}
	o.MinOffset, o.MaxOffset, o.Intervals = 0, 64, 64
	checks := 0
	partial, err = sampleTravel(o, nil, func(x float64) (ExactPair, error) {
		checks++
		return ExactPair{Volume: math.Mod(math.Floor(x), 2)}, nil
	})
	if err == nil || checks != 160 || len(partial.Ranges) > 0 {
		t.Fatal("unbounded study or misleading partial result", err, checks, partial)
	}
}

func TestTravelOptionsAndCancellation(t *testing.T) {
	o := LinearTravelOptions{ComponentID: "a", AgainstID: "b", Direction: cad.V3(1, 0, 0), MinOffset: -1, MaxOffset: 2}
	for _, change := range []func(*LinearTravelOptions){
		func(p *LinearTravelOptions) { p.AgainstID = p.ComponentID }, func(p *LinearTravelOptions) { p.Direction = cad.Vec3{} },
		func(p *LinearTravelOptions) { p.Direction.X = math.NaN() }, func(p *LinearTravelOptions) { p.MinOffset = 2 },
		func(p *LinearTravelOptions) { p.Intervals = 65 }, func(p *LinearTravelOptions) { p.Tolerance = 1e-7 },
		func(p *LinearTravelOptions) { p.MaxOffset = math.Inf(1) }, func(p *LinearTravelOptions) { p.Tolerance = 0.5 },
	} {
		other := o
		change(&other)
		if other.normalize() == nil {
			t.Fatal(other)
		}
	}
	plan := &cad.ExactAssemblyPlan{Instances: []cad.ExactInstance{{ID: "a"}, {ID: "b"}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := LinearTravel(ctx, plan, o, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
