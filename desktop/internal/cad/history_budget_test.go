package cad

import "testing"

func TestStreamSheetBudget(t *testing.T) {
	net := SurfaceNet{DegreeU: 7, DegreeV: 7}
	for y := range 8 {
		var row [][]float64
		for x := range 8 {
			row = append(row, []float64{float64(x), float64(y), 0})
		}
		net.Points = append(net.Points, row)
	}
	patch, err := net.patch()
	if err != nil {
		t.Fatal(err)
	}
	patches := make([]splinePatch, 4097)
	for i := range patches {
		patches[i] = patch
	}
	v, err := encodeSplineSheet(patches, 1, 0)
	if err != nil || len(v) != 1196328 {
		t.Fatal(err, len(v))
	}
	step := ExactStep{Kind: exactSurface, Values: v}
	var budget HistoryBudget
	if !step.StreamSheet() || !budget.Add(step) || budget.ordinary != 0 {
		t.Fatal(budget)
	}
	for range SheetParameterLimit/len(v) - 1 {
		if !budget.Add(step) {
			t.Fatal(budget)
		}
	}
	if budget.Add(step) {
		t.Fatal("cumulative sheet budget ignored")
	}
	step.Kind = exactSplineBody
	if budget.Add(step) {
		t.Fatal("solid bypassed history limit")
	}
	if _, err := encodeSplineSheet(make([]splinePatch, SheetPatchLimit+1), 1, 0); err == nil {
		t.Fatal("oversized sheet accepted")
	}
}
