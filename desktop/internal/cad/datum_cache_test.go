package cad

import (
	"math"
	"reflect"
	"testing"
)

// A changed datum can be created long after the sketch it controls. Check the
// restored triangles, topology and exact history against a fresh document.
func TestDatumPlacementCache(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{{ID: "base", Plane: PlaneXY(), Entities: rect(4, 4)}}
	plane := &RefPlane{ID: "mid", Kind: "offset", BaseRef: "Right", Offset: 10}
	axis := &RefAxis{ID: "spin", Kind: "dir", Origin: V3(0, 22, 0), Dir: V3(0, 0, 1)}
	d.RefPlanes = []*RefPlane{plane}
	d.RefAxes = []*RefAxis{axis}
	d.Features = []*Feature{
		{ID: "box", Kind: FeatExtrude, Op: "boss", SketchID: "base", Depth: 4},
		{ID: "mirror", Kind: FeatMirror, SourceFeature: "box", MirrorPlane: plane.ID},
		{ID: "pattern", Kind: FeatCircular, SourceFeature: "box", Axis: axis.ID, Count: 2, Angle: 180},
	}
	var prev *BuildResult
	check := func(reuse int) {
		t.Helper()
		r := d.RebuildFrom(prev)
		if r.Stats.Reused != reuse || r.Stats.Evaluated != 3-reuse || len(r.Issues) != 0 || len(r.Bodies) == 0 {
			t.Fatal("cache or evaluation", r.Stats, r.Issues, r.Warnings)
		}
		src, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := UnmarshalDocument(src)
		if err != nil {
			t.Fatal(err)
		}
		other := fresh.Rebuild()
		if !reflect.DeepEqual(r.Bodies, other.Bodies) || !reflect.DeepEqual(r.BodyTess, other.BodyTess) {
			t.Fatal("stale shape or named topology", r.Stats)
		}
		a, err := d.ExactHistory(r)
		if err != nil {
			t.Fatal(err)
		}
		b, err := fresh.ExactHistory(other)
		if err != nil {
			t.Fatal(err)
		}
		if hashExactPlan(a) != hashExactPlan(b) {
			t.Fatal("stale exact plan", r.Stats)
		}
		prev = r
	}
	check(0)
	check(3)
	axis.Name, plane.Name, axis.Hidden, plane.Hidden = "改名的轴", "改名的平面", true, true
	check(3)
	d.RefAxes = append(d.RefAxes, &RefAxis{ID: "unrelated", Kind: "dir", Dir: V3(1, 0, 0)})
	d.RefPlanes = append(d.RefPlanes, &RefPlane{ID: "other", Kind: "offset", BaseRef: "Front", Offset: 4})
	check(3)
	axis.Origin.Y = 32
	check(2)
	plane.Offset = 14
	check(1)
	axis.Dir = V3(0, 1, 0)
	check(2)
	d.RefPlanes = d.RefPlanes[:1]
	d.RefAxes = d.RefAxes[:1]
	check(3)
}

func TestDatumPlaneCacheSplitAndTrim(t *testing.T) {
	for _, trim := range []bool{false, true} {
		d := NewDocument()
		p := &RefPlane{ID: "level", Kind: "offset", BaseRef: "Front", Offset: 3}
		d.RefPlanes = []*RefPlane{p}
		if trim {
			d.Features = []*Feature{
				{ID: "sheet", Kind: FeatSurfaceNurbs, Op: "surface", Net: cylinderNet()},
				{ID: "cut", Kind: FeatSurfaceTrim, Op: "surface", SourceFeature: "sheet", TrimPlane: p.ID},
			}
		} else {
			d.Sketches = []*Sketch{{ID: "base", Plane: PlaneXY(), Entities: rect(4, 4)}}
			d.Features = []*Feature{
				{ID: "box", Kind: FeatExtrude, Op: "boss", SketchID: "base", Depth: 12},
				{ID: "cut", Kind: FeatSplitBody, MirrorPlane: p.ID},
			}
		}
		a := d.RebuildFrom(nil)
		if len(a.Issues) != 0 {
			t.Fatal(a.Issues)
		}
		p.Offset = 6
		b := d.RebuildFrom(a)
		if b.Stats.Reused != 1 || b.Stats.FirstChanged != "cut" || len(b.Issues) != 0 {
			t.Error("changed support", trim, b.Stats, b.Issues)
		}
		if trim {
			if b.Surface("cut") == nil || math.Abs(b.Surface("cut").Area-24*math.Pi) > .01 {
				t.Fatal("stale trim")
			}
		} else if len(b.Bodies) != 2 || math.Abs(math.Abs(b.Bodies[0].Volume())-96) > 1e-5 {
			t.Fatal("stale split", b.Issues)
		}
		// A failed support can retain its last valid pose for repair. A cached
		// feature must not accept that pose as a live plane.
		p.BaseRef = "missing"
		broken := d.RebuildFrom(b)
		if broken.PlaneErrors[p.ID] == "" || d.Features[1].Error == "" {
			t.Error("accepted broken support", trim, broken.Stats, broken.Issues)
		}
		p.BaseRef = "Front"
		valid := d.RebuildFrom(broken)
		if len(valid.Issues) > 0 || d.Features[1].Error != "" {
			t.Fatal("failed to recover", valid.Issues)
		}
	}
}

func TestDatumCacheAttachedSketchAndSplitAlias(t *testing.T) {
	d := NewDocument()
	p := &RefPlane{ID: "base-plane", Name: "基准面", Kind: "offset", BaseRef: "Front", Offset: -1}
	d.RefPlanes = []*RefPlane{p}
	sk := &Sketch{ID: "profile", Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "refPlane", ID: p.ID}, Entities: rect(7, 4)}
	d.Sketches = []*Sketch{sk}
	d.Features = []*Feature{
		{ID: "box", Kind: FeatExtrude, Op: "boss", SketchID: "profile", Depth: 8},
		{ID: "split", Kind: FeatSplitBody, MirrorPlane: "xy"},
	}
	var prev *BuildResult
	check := func(reused int) {
		t.Helper()
		r := d.RebuildFrom(prev)
		if len(r.Issues) != 0 || len(r.Bodies) != 2 || r.Stats.Reused != reused || sk.Support != p.Name {
			t.Fatal(r.Stats, r.Issues, len(r.Bodies), sk.Support)
		}
		var volume float64
		for _, body := range r.Bodies {
			lo, hi := body.Bounds()
			if hi.Z <= 1e-7 {
				if math.Abs(lo.Z-p.Offset) > 1e-7 {
					t.Fatal("old sketch plane", lo)
				}
				volume = body.Volume()
			}
		}
		if math.Abs(volume+28*p.Offset) > 1e-6 {
			t.Fatal("stale split", volume, p.Offset)
		}
		prev = r
	}
	check(0)
	p.Hidden, p.Name = true, "基准面改名"
	check(2)
	p.Offset = -5
	check(0)
	check(2)
}

func TestDatumSplitAliases(t *testing.T) {
	// Saved split definitions can use the original standard plane names.
	// Distinguish a real YZ or XZ cut from the default XY fallback.
	d := NewDocument()
	base := PlaneXY()
	base.Origin = V3(-2, -2, -2)
	d.Sketches = []*Sketch{{ID: "base", Plane: base, Entities: rect(4, 4)}}
	d.Features = []*Feature{
		{ID: "box", Kind: FeatExtrude, Op: "boss", SketchID: "base", Depth: 4},
		{ID: "split", Kind: FeatSplitBody},
	}
	var prev *BuildResult
	for _, tc := range []struct {
		name   string
		normal Vec3
	}{{"xy", V3(0, 0, 1)}, {"YZ", V3(1, 0, 0)}, {"xz", V3(0, 1, 0)}} {
		d.Features[1].MirrorPlane = tc.name
		for pass := 0; pass < 2; pass++ {
			r := d.RebuildFrom(prev)
			if len(r.Bodies) != 2 || len(r.Issues) != 0 || pass == 1 && r.Stats.Reused != 2 {
				t.Fatal(tc.name, r.Stats, r.Issues)
			}
			var sides int
			for _, body := range r.Bodies {
				lo, hi := body.Bounds()
				switch {
				case math.Abs(lo.Dot(tc.normal)) < 1e-7:
					sides |= 1
				case math.Abs(hi.Dot(tc.normal)) < 1e-7:
					sides |= 2
				}
				if math.Abs(body.Volume()-32) > 1e-6 {
					t.Fatal(tc.name, body.Volume())
				}
			}
			if sides != 3 {
				t.Fatal(tc.name, "wrong split plane")
			}
			prev = r
		}
	}
}
