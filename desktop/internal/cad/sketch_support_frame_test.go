package cad

import (
	"context"
	"encoding/json"
	"math"
	"testing"
)

func TestSketchSupportFramePaths(t *testing.T) {
	for _, kind := range []string{"projected", "offset"} {
		t.Run(kind, func(t *testing.T) {
			d := NewDocument()
			input := Plane{Origin: V3(0, 0, 12), XDir: V3(.8, .6, 0), YDir: V3(-.6, .8, 0)}
			if kind == "offset" {
				input.Origin = V3(8, 9, 12)
			}
			d.Sketches = []*Sketch{{ID: "site", Plane: input, SupportRef: &SupportRef{Kind: "refPlane", ID: "plane"}}}
			d.RefPlanes = []*RefPlane{{ID: "plane", Kind: "normal", Points: []Vec3{input.Origin, input.Normal()}}}
			var b *BuildResult
			visit := func(p, n Vec3, saved bool) {
				t.Helper()
				d.RefPlanes[0].Points = []Vec3{p, n}
				b = d.RebuildFrom(b)
				s := d.Sketch("site")
				want := projectSketchPlaneOnto(input, p, n)
				if len(b.SupportErrors) > 0 || s.Plane.Origin.Dist(want.Origin) > 1e-9 || s.Plane.XDir.Dist(want.XDir) > 1e-9 || s.Plane.YDir.Dist(want.YDir) > 1e-9 {
					t.Fatalf("unexpected placement: %+v vs %+v, %v", s.Plane, want, b.SupportErrors)
				}
				if (s.SupportRef.Frame != nil) != saved {
					t.Fatalf("unexpected history: %+v", s.SupportRef)
				}
				raw, err := d.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				d, b, err = OpenDocument(raw)
				if err != nil {
					t.Fatal(err)
				}
				if (d.Version == 53) != saved || d.Sketch("site").Plane != s.Plane || len(b.SupportErrors) > 0 {
					t.Fatalf("unexpected reload: v%d %+v %v", d.Version, d.Sketch("site"), b.SupportErrors)
				}
			}
			visit(input.Origin, input.Normal(), false)
			visit(V3(0, 0, 17), input.Normal(), kind == "offset")
			visit(V3(2, 3, 14), V3(.6, 0, .8), true)
			first := d.Sketch("site").Plane
			cp, err := d.Checkpoint()
			if err != nil {
				t.Fatal(err)
			}
			visit(V3(5, 5, 7), V3(-.4, .7, .2), true)
			visit(V3(1, 0, 0), input.XDir, true)
			visit(V3(2, 3, 14), V3(.6, 0, .8), true)
			if d.Sketch("site").Plane != first {
				t.Fatal("path-dependent placement")
			}
			visit(input.Origin, input.Normal(), false)
			d, b, err = cp.RestoreAndRebuild(context.Background(), b, nil)
			if err != nil || d.Sketch("site").Plane != first {
				t.Fatal("undo lost support", err)
			}
			visit(input.Origin, input.Normal(), false)
			if d.Sketch("site").Plane != input {
				t.Fatal("changed legacy frame")
			}
		})
	}
}

func TestSketchSupportFrameRecovery(t *testing.T) {
	d := NewDocument()
	input := Plane{Origin: V3(8, 9, 12), XDir: V3(.8, .6, 0), YDir: V3(-.6, .8, 0)}
	s := &Sketch{ID: "site", Plane: input, SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "box:cap_top"}}}
	d.Sketches = []*Sketch{{ID: "profile", Plane: PlaneXY(), Entities: rect(40, 30)}, s}
	f := &Feature{ID: "box", Kind: FeatExtrude, SketchID: "profile", Depth: 12, Op: "boss"}
	d.Features = []*Feature{f}
	b := d.RebuildFrom(nil)
	d.Sketches[0].Plane = PlaneFromNormal(Vec3{}, V3(.2, .1, 1))
	b = d.RebuildFrom(b)
	if len(b.SupportErrors) > 0 || s.SupportRef.Frame == nil {
		t.Fatal("missing support frame", b.SupportErrors)
	}
	before := s.Plane
	f.Suppressed = true
	b = d.RebuildFrom(b)
	if b.SupportErrors["site"] == "" || s.Plane != before || s.SupportRef.Frame == nil {
		t.Fatal("lost missing support", b.SupportErrors)
	}
	f.Suppressed = false
	b = d.RebuildFrom(b)
	if len(b.SupportErrors) > 0 || s.Plane != before {
		t.Fatal("failed to recover", b.SupportErrors)
	}
	trial, res, err := d.TrialReferenceRepair("site", map[string]string{"box:cap_top": "box:cap_bot"}, b)
	if err != nil {
		t.Fatal(err)
	}
	repaired := trial.Sketch("site")
	if len(res.SupportErrors) > 0 || repaired.SupportRef.Frame != nil || repaired.Plane.Normal().Dot(d.Sketches[0].Plane.Normal()) > -.999 || s.SupportRef.Frame == nil {
		t.Fatal("repair kept old placement or changed the source", repaired, s)
	}
	// An explicit origin and axis edit supersedes the original placement.
	edited := Plane{Origin: before.Origin.Add(before.XDir.Scale(2)), XDir: before.YDir, YDir: before.XDir.Scale(-1)}
	s.Plane = edited
	cp, err := d.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := cp.Restore()
	if err != nil || reopened.Sketch("site").SupportRef.Frame != nil || reopened.Sketch("site").Plane != edited || s.SupportRef.Frame == nil {
		t.Fatal("checkpoint lost the new placement or changed the source", err)
	}
	b = d.RebuildFrom(b)
	if s.SupportRef.Frame != nil || s.Plane != edited {
		t.Fatal("manual placement reverted", s.Plane)
	}
	d.Sketches[0].Plane = PlaneXY()
	b = d.RebuildFrom(b)
	if len(b.SupportErrors) > 0 || s.SupportRef.Frame == nil || s.SupportRef.Frame.Input != edited {
		t.Fatal("manual placement not retained")
	}
}

func TestSketchSupportFrameValidation(t *testing.T) {
	d := NewDocument()
	d.Version = 53
	s := &Sketch{ID: "site", Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "cap"}}}
	d.Sketches = []*Sketch{s}
	if err := s.projectSupportPlane(V3(0, 0, 12), V3(1, 2, 3)); err != nil {
		t.Fatal(err)
	}
	frame := *s.SupportRef.Frame
	clone := s.Clone()
	clone.SupportRef.Frame.Input.XDir.X = math.NaN()
	if clone.validateSupportFrame(53) == nil || *s.SupportRef.Frame != frame {
		t.Fatal("invalid or shared sketch frame")
	}
	for _, change := range []func(*SketchSupportFrame){
		func(f *SketchSupportFrame) { d.Version = 52 },
		func(f *SketchSupportFrame) { f.ID = "other" },
		func(f *SketchSupportFrame) { f.Kind = "refPlane" },
		func(f *SketchSupportFrame) { f.Input.Origin.Z = math.MaxFloat64 },
		func(f *SketchSupportFrame) { f.Input.YDir = f.Input.XDir },
		func(f *SketchSupportFrame) { f.Output.XDir.X += 1 },
	} {
		d.Version = 53
		*s.SupportRef.Frame = frame
		change(s.SupportRef.Frame)
		data, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := UnmarshalDocument(data); err == nil {
			t.Fatalf("accepted invalid frame: %s", data)
		}
	}
}

func TestSketchSupportFrameRename(t *testing.T) {
	input := AxisAlignedPlane(V3(6, 8, 12), V3(0, 0, 1))
	s := &Sketch{ID: "site", Plane: input, SupportRef: &SupportRef{Kind: "face", ID: "old", Face: &FaceRef{TopoID: "old"}}}
	set := &Tessellation{FaceGroups: []FaceGroup{{ID: "new", Planar: true, Normal: V3(1, 2, 3).Unit(), Origin: V3(2, 3, 8)}}}
	delta := &TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "old", NewTopoIDs: []TopoID{"new"}}}}
	report, errs := set.RemapSupportRefs(delta, []*Sketch{s})
	if len(errs) > 0 || report.Remapped != 1 || s.SupportRef.ID != "new" || s.SupportRef.Frame == nil || s.SupportRef.Frame.ID != "new" {
		t.Fatal("lost rename", report, errs)
	}
	set.FaceGroups[0].Normal = input.Normal()
	set.FaceGroups[0].Origin = input.Origin
	_, errs = set.RemapSupportRefs(nil, []*Sketch{s})
	if len(errs) > 0 || s.SupportRef.Frame != nil || s.Plane != input {
		t.Fatal("drift after rename", s.Plane, errs)
	}
}
