package cad

import (
	"reflect"
	"testing"
)

func TestCachedDisplayEdgesAreIndependent(t *testing.T) {
	original := []*Tessellation{{EdgeGroups: []EdgeGroup{
		{Points: nil}, {Points: []Vec3{}},
		{Points: []Vec3{V3(1, 0, 0), V3(2, 0, 0)}},
		{Points: []Vec3{V3(3, 0, 0), V3(4, 0, 0)}},
	}}}
	result := copyDisplay(original)
	if !reflect.DeepEqual(result, original) {
		t.Fatal("changed a cached edge or nil point list")
	}
	edges := result[0].EdgeGroups
	edges[2].Points[0].X = 17
	edges[2].Points = append(edges[2].Points, V3(25, 0, 0))
	if original[0].EdgeGroups[2].Points[0].X != 1 || edges[3].Points[0].X != 3 {
		t.Fatal("cached coordinates alias a result or the next edge")
	}
}

func TestCachedDisplayBudget(t *testing.T) {
	ts := &Tessellation{
		FaceGroups: make([]FaceGroup, 16),
		EdgeGroups: make([]EdgeGroup, 32),
	}
	items := []*Tessellation{ts}
	fixed := reflect.TypeFor[*Tessellation]().Size() + reflect.TypeFor[Tessellation]().Size() + 16*reflect.TypeFor[FaceGroup]().Size() + 32*reflect.TypeFor[EdgeGroup]().Size()
	check := func(want uintptr) {
		t.Helper()
		c := rebuildCache{bytes: maxRebuildCacheBytes - int64(want) + 1}
		c.rememberDisplay(items)
		if c.display != nil {
			t.Fatal("accepted an oversized display checkpoint")
		}
		c.bytes--
		c.rememberDisplay(items)
		if len(c.display) != 1 {
			t.Fatal("rejected a display checkpoint within the budget")
		}
	}
	check(fixed)
	ts.EdgeGroups[1].profileEllipse = &profileEllipseRim{}
	ts.EdgeGroups[2].rimEnds = &[2]Vec3{}
	ts.EdgeGroups[3].Points = make([]Vec3, 4)
	check(fixed + reflect.TypeFor[profileEllipseRim]().Size() + 6*reflect.TypeFor[Vec3]().Size())
}

func BenchmarkCachedPatternDisplay(b *testing.B) {
	display := []*Tessellation{topologyFixture(512).BuildTessellation("part")}
	b.ReportAllocs()
	for b.Loop() {
		if got := copyDisplay(display); len(got[0].EdgeGroups) != 512*12 {
			b.Fatal("lost pattern edges")
		}
	}
}
