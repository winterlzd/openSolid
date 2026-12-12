package main

import (
	"math"
	"testing"
)

func TestComponentStyleValidationIsAtomic(t *testing.T) {
	s := newSolid()
	before, err := s.OpenPath("testdata/r5/rigid-guide.osa")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		material string
		density  float64
	}{
		{"Al\n6061", 2700}, {"steel", -5}, {"steel", math.NaN()}, {"steel", math.Inf(1)},
	} {
		if _, err := s.UpdateComponentMeta("c2", test.material, test.density, "invalid"); err == nil {
			t.Fatal("unusable material accepted", test)
		}
	}
	if _, err := s.SetComponentAppearance("c2", "#z23456", true, true, ""); err == nil {
		t.Fatal("invalid color accepted")
	}
	unchanged := s.State()
	if unchanged.Revision != before.Revision || unchanged.Dirty || unchanged.Assembly.Components[0].Color != "#829ab0" {
		t.Fatal("rejected property changed the document")
	}
	changed, err := s.SetComponentAppearance("c2", " #aBa277 ", false, false, "")
	if err != nil || changed.Assembly.Components[0].Color != "#aba277" {
		t.Fatal("sRGB normalization", err)
	}
}
