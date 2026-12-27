package cad

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func patternSiteExample() (*Document, *Sketch, *Feature) {
	d := NewPresetPart("block")
	s := &Sketch{ID: "sites", Support: "Front", Plane: PlaneXY()}
	for i, id := range []string{"seed", "left", "right"} {
		s.Entities = append(s.Entities, &Entity{ID: id, Kind: EntityPoint, Pts: []Vec2{V2(float64(i)*100, 0)}})
	}
	pat := &Feature{ID: "array", SketchID: s.ID, Kind: FeatSketchPattern, IndividualBodies: true}
	d.Sketches = append(d.Sketches, s)
	d.Features = append(d.Features, pat)
	return d, s, pat
}

func TestPatternSiteIdentity(t *testing.T) {
	d, s, f := patternSiteExample()
	// A file without a site table must preserve old indices, even at the
	// skipped origin. An exact query must not bind them as a side effect.
	items, err := d.patternPlacements(f)
	if err != nil || len(items) != 2 || items[0].key != "sp_1" || items[1].key != "sp_2" || len(f.PatternSites) != 0 {
		t.Fatal(err, items, f.PatternSites)
	}
	keep := &Feature{ID: "keep", Kind: FeatDeleteKeepBody, KeepBodies: true, BodyIndices: []int{2}}
	d.Features = append(d.Features, keep)
	check := func(b *BuildResult, x float64) {
		t.Helper()
		if len(b.Issues) != 0 || len(b.Bodies) != 1 || math.Abs(b.Bodies[0].Center().X-x) > 1e-7 || len(keep.BodyRefs) != 1 || !strings.Contains(string(keep.BodyRefs[0].Anchor), ":instance_sp_2:") {
			t.Fatal(b.Issues, keep.BodyRefs, f.PatternSites)
		}
	}
	b := d.RebuildFrom(nil)
	check(b, 200)
	if again := d.RebuildFrom(b); again.Stats.Evaluated != 0 {
		t.Fatal("newly bound site table invalidated the first checkpoint", again.Stats)
	}
	sites := slices.Clone(f.PatternSites)
	if len(sites) != 3 {
		t.Fatal(sites)
	}
	target := s.Entities[2]
	slices.Reverse(s.Entities)
	target.Pts[0].X = 230
	b = d.RebuildFrom(b)
	check(b, 230)
	if !slices.Equal(f.PatternSites, sites) {
		t.Fatal("sites changed on reorder", f.PatternSites)
	}
	// Remove another site. The selected body's index changes but its
	// original identity must survive the prefix cache and a round trip.
	s.Entities = []*Entity{target, s.Entity("seed")}
	b = d.RebuildFrom(b)
	check(b, 230)
	if keep.BodyIndices[0] != 1 {
		t.Fatal(keep.BodyIndices)
	}
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	d, b, err = OpenDocument(data)
	if err != nil || d.Version != 52 {
		t.Fatal(err, string(data))
	}
	s, f, keep = d.Sketch("sites"), d.Feature("array"), d.Feature("keep")
	check(b, 230)
	target = s.Entity("right")
	replacement := target.Clone()
	replacement.ID = "other"
	s.Entities[0] = replacement
	b = d.RebuildFrom(b)
	if len(b.Issues) == 0 || keep.Error == "" || len(f.PatternSites) != 4 || f.PatternSites[3].PointID != "other" {
		t.Fatal("replacement captured a deleted site", b.Issues, f.PatternSites)
	}
	s.Entities[0] = target
	b = d.RebuildFrom(b)
	check(b, 230)
	// Reusing the point ID from an unrelated driver must also fail closed.
	s.ID, f.SketchID = "otherSketch", "otherSketch"
	b = d.RebuildFrom(b)
	if keep.Error == "" {
		t.Fatal("unrelated sketch captured a site", b.Issues)
	}
	s.ID, f.SketchID = "sites", "sites"
	b = d.RebuildFrom(b)
	check(b, 230)
	if cached := d.RebuildFrom(b); cached.Stats.Evaluated != 0 {
		t.Fatal("site recording destabilized the cache", cached.Stats)
	}
}

func TestPatternSiteValidation(t *testing.T) {
	d, s, f := patternSiteExample()
	b := d.Rebuild()
	if len(b.Issues) != 0 {
		t.Fatal(b.Issues)
	}
	sites := slices.Clone(f.PatternSites)
	for _, id := range []string{"", "right", "new"} {
		bad := s.Entities[1].Clone()
		bad.ID = id
		if id != "new" {
			bad.Pts[0].X = 500
		}
		s.Entities = append(s.Entities, bad)
		result := d.RebuildFrom(b)
		if f.Error == "" || len(result.Issues) == 0 || !slices.Equal(f.PatternSites, sites) {
			t.Fatal("committed invalid site bindings", result.Issues, f.PatternSites)
		}
		s.Entities = s.Entities[:3]
	}
	for _, test := range []struct {
		version int
		kind    FeatureKind
		sites   []PatternSite
	}{
		{51, FeatSketchPattern, sites},
		{52, FeatPattern, sites},
		{52, FeatSketchPattern, []PatternSite{{SketchID: s.ID}}},
		{52, FeatSketchPattern, []PatternSite{sites[0], sites[0]}},
	} {
		d.Version, f.Kind, f.PatternSites = test.version, test.kind, test.sites
		data, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = UnmarshalDocument(data); err == nil {
			t.Fatal("accepted invalid site table", test)
		}
	}
}
