package cad

import (
	"math"
	"testing"
)

func auditAlmost(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func auditArcPts(r, startDeg, endDeg float64) []Vec2 {
	s, e := startDeg*math.Pi/180, endDeg*math.Pi/180
	return []Vec2{V2(0, 0), V2(r*math.Cos(s), r*math.Sin(s)), V2(r*math.Cos(e), r*math.Sin(e))}
}

func TestDimensionRepairHorizontalVerticalOrderAndSign(t *testing.T) {
	doc := NewDocument()
	sk := &Sketch{
		ID: "sk1",
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(10, 20), V2(3, 8)}},
			{ID: "lv", Kind: EntityLine, Pts: []Vec2{V2(5, 0), V2(5, 10)}},
		},
		Constraints: []*Constraint{
			{ID: "f0", Kind: Fixed, A: PointRef{Entity: "l1", Point: 0}},
			{ID: "dh_neg", Kind: Distance, Dir: "horizontal", A: PointRef{Entity: "l1", Point: 1}, B: PointRef{Entity: "l1", Point: 0}, Value: -99},
			{ID: "dv_neg", Kind: Distance, Dir: "vertical", A: PointRef{Entity: "l1", Point: 1}, B: PointRef{Entity: "l1", Point: 0}},
			{ID: "dh_pos", Kind: Distance, Dir: "horizontal", A: PointRef{Entity: "l1", Point: 0}, B: PointRef{Entity: "l1", Point: 1}, Value: 1},
			{ID: "dh_zero", Kind: Distance, Dir: "horizontal", A: PointRef{Entity: "lv", Point: 0}, B: PointRef{Entity: "lv", Point: 1}, Value: 5},
		},
	}

	// Negative-order (a.X < b.X, a.Y < b.Y) reference -> driving must preserve side and refresh stale values.
	trial, res, err := doc.TrialConstraintRepair(sk, []ConstraintRepair{
		{ID: "dh_neg", Action: "driving"},
		{ID: "dv_neg", Action: "driving"},
	})
	if err != nil || !res.Solved {
		t.Fatalf("promote neg-order H/V failed: err=%v res=%+v", err, res)
	}
	if p1 := trial.Entity("l1").Pts[1]; !auditAlmost(p1.X, 3, 1e-6) || !auditAlmost(p1.Y, 8, 1e-6) {
		t.Fatalf("endpoint flipped on neg-order H/V promote: got %v, want (3,8)", p1)
	}
	if !trial.Constraints[1].Driving || !auditAlmost(trial.Constraints[1].Value, 7, 1e-6) ||
		!trial.Constraints[2].Driving || !auditAlmost(trial.Constraints[2].Value, 12, 1e-6) {
		t.Fatalf("unexpected H/V values: %+v %+v", trial.Constraints[1], trial.Constraints[2])
	}

	// Demote dh_neg and promote reversed-order dh_pos; endpoint order must still not flip geometry.
	trial2, res2, err := doc.TrialConstraintRepair(trial, []ConstraintRepair{
		{ID: "dh_neg", Action: "reference"},
		{ID: "dh_pos", Action: "driving"},
	})
	if err != nil || !res2.Solved || !auditAlmost(trial2.Entity("l1").Pts[1].X, 3, 1e-6) {
		t.Fatalf("swap to reversed-order dh_pos failed: err=%v res=%+v p1=%v", err, res2, trial2.Entity("l1").Pts[1])
	}
	// Zero projection must be rejected even with stale positive Value.
	if _, _, err := doc.TrialConstraintRepair(sk, []ConstraintRepair{{ID: "dh_zero", Action: "driving"}}); err == nil {
		t.Fatalf("expected error promoting zero horizontal distance, got nil")
	}
}

func TestDimensionRepairPointToLineOrderAndSide(t *testing.T) {
	doc := NewDocument()
	sk := &Sketch{
		ID: "sk2",
		Entities: []*Entity{
			// Reversed line direction (-1,0) puts p1=(4,6) on the negative cross-product side.
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(0, 0)}},
			{ID: "p1", Kind: EntityPoint, Pts: []Vec2{V2(4, 6)}},
			{ID: "p0", Kind: EntityPoint, Pts: []Vec2{V2(4, 0)}},
		},
		Constraints: []*Constraint{
			{ID: "fl", Kind: Fixed, Refs: []string{"l1"}},
			{ID: "d_neg", Kind: Distance, A: PointRef{Entity: "p1", Point: 0}, Refs: []string{"l1"}, Value: -1},
			{ID: "d_on", Kind: Distance, A: PointRef{Entity: "p0", Point: 0}, Refs: []string{"l1"}, Value: 9},
		},
	}

	trial, res, err := doc.TrialConstraintRepair(sk, []ConstraintRepair{{ID: "d_neg", Action: "driving"}})
	if err != nil || !res.Solved || !auditAlmost(trial.Entity("p1").Pts[0].Y, 6, 1e-6) {
		t.Fatalf("promote point-to-line failed: err=%v res=%+v p1=%v", err, res, trial.Entity("p1").Pts[0])
	}
	back, resBack, err := doc.TrialConstraintRepair(trial, []ConstraintRepair{{ID: "d_neg", Action: "reference"}})
	if err != nil || !resBack.Solved || back.Constraints[1].Driving || !auditAlmost(back.Constraints[1].Value, 6, 1e-6) {
		t.Fatalf("demote point-to-line failed: err=%v res=%+v c=%+v", err, resBack, back.Constraints[1])
	}
	sk.Constraints[1].B, sk.Constraints[1].A = sk.Constraints[1].A, PointRef{}
	fromB, second, err := doc.TrialConstraintRepair(sk, []ConstraintRepair{{ID: "d_neg", Action: "driving"}})
	if err != nil || !second.Solved || !auditAlmost(fromB.Constraints[1].Value, 6, 1e-6) {
		t.Fatalf("reference from second selector: %v, %v", second, err)
	}
	if _, _, err := doc.TrialConstraintRepair(sk, []ConstraintRepair{{ID: "d_on", Action: "driving"}}); err == nil {
		t.Fatalf("expected error promoting zero point-to-line distance, got nil")
	}
}

func TestDimensionRepairArcRadiusAndLengthAcross360(t *testing.T) {
	doc := NewDocument()
	const r = 10.0
	wantLen := r * math.Pi / 3 // 60 deg sweep across 360/0 deg

	for _, tc := range []struct {
		name           string
		startDeg, endD float64
		cw             bool
	}{
		{"CCW_330_to_30", 330, 30, false},
		{"CW_30_to_330", 30, 330, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sk := &Sketch{
				ID:       "sk_arc",
				Entities: []*Entity{{ID: "a1", Kind: EntityArc, Pts: auditArcPts(r, tc.startDeg, tc.endD), CW: tc.cw}},
				Constraints: []*Constraint{
					{ID: "fc", Kind: Fixed, A: PointRef{Entity: "a1", Point: 0}},
					{ID: "dr", Kind: Radius, Refs: []string{"a1"}},
					{ID: "dl", Kind: ArcLength, Refs: []string{"a1"}},
				},
			}
			trial, res, err := doc.TrialConstraintRepair(sk, []ConstraintRepair{
				{ID: "dr", Action: "driving"},
				{ID: "dl", Action: "driving"},
			})
			if err != nil || !res.Solved {
				t.Fatalf("promote arc R/L failed: err=%v res=%+v", err, res)
			}
			a := trial.Entity("a1")
			st, en := a.ArcAngles()
			if !auditAlmost(a.RadiusAt(), r, 1e-6) || !auditAlmost(a.RadiusAt()*math.Abs(en-st), wantLen, 1e-5) {
				t.Fatalf("arc distorted across 360: R=%v L=%v", a.RadiusAt(), a.RadiusAt()*math.Abs(en-st))
			}
			back, resBack, err := doc.TrialConstraintRepair(trial, []ConstraintRepair{
				{ID: "dr", Action: "reference"},
				{ID: "dl", Action: "reference"},
			})
			if err != nil || !resBack.Solved || !auditAlmost(back.Constraints[1].Value, r, 1e-6) || !auditAlmost(back.Constraints[2].Value, wantLen, 1e-5) {
				t.Fatalf("demote arc R/L failed: err=%v res=%+v R=%v L=%v", err, resBack, back.Constraints[1].Value, back.Constraints[2].Value)
			}
		})
	}
}

func TestDimensionRepairParallelLinesLostParallelism(t *testing.T) {
	doc := NewDocument()

	// Positive case: genuinely parallel lines with reversed l1 direction (negative cross-product side).
	par := &Sketch{
		ID: "sk_par",
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(0, 0)}},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(0, 5), V2(10, 5)}},
		},
		Constraints: []*Constraint{
			{ID: "f1", Kind: Fixed, Refs: []string{"l1"}},
			{ID: "p12", Kind: Parallel, Refs: []string{"l1", "l2"}},
			{ID: "d12", Kind: Distance, Refs: []string{"l1", "l2"}},
		},
	}
	trial, res, err := doc.TrialConstraintRepair(par, []ConstraintRepair{{ID: "d12", Action: "driving"}})
	if err != nil || !res.Solved || !auditAlmost(trial.Entity("l2").Pts[0].Y, 5, 1e-6) {
		t.Fatalf("promote parallel-line distance failed: err=%v res=%+v y=%v", err, res, trial.Entity("l2").Pts[0].Y)
	}

	// Counterexample: lines lost parallelism; reference distance must NOT be blindly promoted to driving.
	skew := &Sketch{
		ID: "sk_skew",
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(0, 5), V2(10, 12)}},
		},
		Constraints: []*Constraint{
			{ID: "f1", Kind: Fixed, Refs: []string{"l1"}},
			{ID: "d12", Kind: Distance, Refs: []string{"l1", "l2"}},
		},
	}
	if _, resSkew, err := doc.TrialConstraintRepair(skew, []ConstraintRepair{{ID: "d12", Action: "driving"}}); err == nil {
		t.Fatalf("non-parallel lines distance was blindly promoted to driving (solved=%v); expected rejection", resSkew.Solved)
	}
}
