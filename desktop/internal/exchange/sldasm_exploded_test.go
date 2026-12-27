package exchange

import (
	"bytes"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Build a compact, synthetic two-component configuration. Neither the
// transforms nor the display paths come from a sample file.
func swExplodeFixture(active bool) swContainer {
	var manager, cfg, catalog swBuffer
	key := func(b *swBuffer) {
		b.Write(swExplodeClass("moExplId_c"))
		b.text("分解")
		b.u32(73)
	}
	key(&manager)
	catalog.Write(swExplodeClass("moBCModeInfo_c"))
	catalog.u32(0xfffeff)
	catalog.u32(123)
	catalog.text("FirstName")
	cfg.Write(swExplodeClass("moAssembly_c"))
	cfg.Write(make([]byte, 12))
	cfg.Write(swExplodeClass("moNodeName_c"))
	cfg.text("FirstName")
	// A feature occurrence ID, its name and a reference to the source
	// object. The first reference declares the external feature class.
	for i, name := range []string{"cap-1", "cap-2"} {
		cfg.u32(5 + i)
		cfg.u16(0x8010)
		cfg.text(name)
		cfg.u16(12 + 8*i)
		cfg.u32(0xffffffff)
		cfg.u32(0)
	}
	cfg.Write(swExplodeClass("moVisualProperties_c"))
	cfg.Write(swExplodeClass("moExplViewManager_c"))
	cfg.Write(swExplodeClass("moAsmExploder_c"))
	cfg.text("分解")
	cfg.number(2)
	cfg.u32(73)
	cfg.Write(make([]byte, 157-12))
	cfg.u16(0x805a)
	cfg.u16(2)
	for i, object := range []int{22, 15} {
		class := func(t int, name string) {
			if i == 0 {
				cfg.Write(swExplodeClass(name))
			} else {
				cfg.u16(t)
			}
		}
		class(0x805c, "moCompXform_c")
		cfg.WriteByte(0)
		cfg.number(0)
		cfg.number([]float64{-.02, .01}[i])
		cfg.number(0)
		cfg.number(1)
		cfg.WriteByte(0)
		class(0x805e, "moChainComponent_c")
		cfg.u16(2)
		class(0x8060, "moReferenceChain_c")
		cfg.u16(0)
		class(0x8062, "moExtFeatureList_c")
		cfg.u32(1)
		cfg.u16(object)
		cfg.u32(i + 3)
		cfg.u32(0xfffeff)
		cfg.u32(0xffffffff)
		cfg.u32(i + 19)
	}
	if active {
		key(&cfg)
	} else {
		cfg.u16(0)
	}
	cfg.Write(make([]byte, 18))
	cfg.Write(swExplodeClass("moAssemblyTimings_c"))
	return swContainer{
		"Contents/CMgr":                       func(int) swRecord { return manager.Bytes() },
		"Contents/Config-3":                   func(int) swRecord { return cfg.Bytes() },
		"SwDocContentMgr/SwDocContentMgrInfo": func(int) swRecord { return catalog.Bytes() },
	}
}

func TestSWExplodedView(t *testing.T) {
	for _, active := range []bool{false, true} {
		streams := swExplodeFixture(active)
		view := swSavedExplosion(streams, "3", &swSourceFile{Created: "123"})
		if view == nil || view.name != "分解" || view.original != "FirstName" || view.active != active || len(view.offsets) != 2 {
			t.Fatal(view)
		}
		if swSavedExplosion(streams, "3", &swSourceFile{Created: "124"}).original != "" {
			t.Fatal("alias leaked across files")
		}
		if swSavedExplosion(streams, "2", nil) != nil {
			t.Fatal("read a different configuration")
		}
		report := &SolidWorksAssemblyReport{}
		doc := cad.NewAssemblyDoc("stored")
		var records []swDisplayRecord
		for i, name := range []string{"cap-1", "cap-2"} {
			id := []string{"5", "6"}[i]
			pose := cad.IdentityPose()
			pose.Pos.X = float64(2 * i)
			item := &SolidWorksOccurrence{ID: id, displayPath: name + "@FirstName", Kind: "part", World: &pose}
			item.Source.InstanceID = id
			report.Instances = append(report.Instances, item)
			doc.Components = append(doc.Components, &cad.AssemblyComponent{ID: id, Name: name, SolidWorks: &item.Source, Pose: pose})
			var b swBuffer
			b.WriteByte(0)
			b.number(pose.Pos.X / 1000)
			if active {
				b.number([]float64{.01, -.02}[i])
			} else {
				b.number(0)
			}
			b.number(0)
			b.number(1)
			records = append(records, swDisplayRecord{item, b.Bytes()})
		}
		steps := view.match(report, records)
		if !view.attach(doc, steps) || (doc.SavedExplodeFactor == 1) != active {
			t.Fatalf("active %v steps %v view %+v", active, steps, view)
		}
		for i, c := range doc.Components {
			if c.Pose.Pos.Y != 0 || doc.ExplodedPose(c.ID, 1).Pos.Y != []float64{10, -20}[i] || doc.ExplodedPose(c.ID, .5).Pos.X != c.Pose.Pos.X {
				t.Fatal("wrong offset", doc.ExplodedViews)
			}
		}
		if view.match(report, records[:1]) != nil || view.match(report, append(records, records[0])) != nil {
			t.Fatal("accepted partial or ambiguous paths")
		}
		report.Stale = true
		if view.match(report, records) != nil {
			t.Fatal("accepted stale display")
		}
		report.Stale = false
		report.Instances[0].World.Pos.X++
		if view.match(report, records) != nil {
			t.Fatal("accepted conflicting translation")
		}
	}
}

func TestSWExplodedViewRejectsBadTables(t *testing.T) {
	streams := swExplodeFixture(true)
	cfg := swRecord(bytes.Clone(streams["Contents/Config-3"](1 << 20)))
	tag := swExplodeClass("moCompXform_c")
	start := bytes.Index(cfg, tag) - 4
	end := bytes.LastIndex(cfg, swExplodeClass("moExplId_c"))
	for i := start; i < end; i++ {
		if swExplodeOffsets(cfg[start:i]) != nil {
			t.Fatalf("accepted truncated table at %d", i)
		}
	}
	for _, at := range []int{start + 2, start + 4, start + 4 + len(tag), start + 4 + len(tag) + 31} {
		b := bytes.Clone(cfg)
		b[at] ^= 255
		if swExplodeOffsets(b[start:end]) != nil {
			t.Fatalf("accepted invalid field at %d", at)
		}
	}
	cfg[end+len(swExplodeClass("moExplId_c"))+len(swString("分解"))]++
	streams["Contents/Config-3"] = func(int) swRecord { return cfg }
	if swSavedExplosion(streams, "3", nil) != nil {
		t.Fatal("accepted a different view ID")
	}
}

func TestSWDisplayMirrorSeed(t *testing.T) {
	model := &swAssemblyModel{}
	seed := &SolidWorksOccurrence{displayModel: model, displayPath: "base-1@plate", Kind: "part"}
	other := &SolidWorksOccurrence{displayModel: model, displayPath: "base-2@plate", Kind: "part"}
	report := &SolidWorksAssemblyReport{Instances: []*SolidWorksOccurrence{seed, other}}
	for _, tc := range []struct {
		name, closing         string
		broken, different, ok bool
	}{
		{"seed link", "pair-3@plate_COMPPATEND", false, false, true},
		{"unmatched group", "other-3@plate_COMPPATEND", false, false, false},
		{"malformed link", "pair-3@plate_COMPPATEND", true, false, false},
		{"another configuration", "pair-3@plate_COMPPATEND", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b swBuffer
			record := func(path string, x float64) {
				b.text(path)
				b.WriteByte(0)
				b.number(x)
				b.number(0)
				b.number(0)
				b.number(1)
				b.u16(0x802a)
			}
			other.Source.ConfigurationID = ""
			if tc.different {
				other.Source.ConfigurationID = "5"
			}
			record(seed.displayPath, .02)
			record("pair-3@plate", 0)
			record(other.displayPath, -.04)
			b.text(seed.displayPath)
			b.u32(0)
			b.u32(0)
			b.u16(17)
			b.u32(0xffffffff)
			b.u32(0)
			b.u32(0)
			b.u32(0)
			if tc.broken {
				b.u32(2)
			} else {
				b.u32(1)
			}
			b.u32(0)
			b.u16(0x802a)
			record(tc.closing, 0)
			scene := &swScene{streams: swContainer{"Contents/DisplayLists": func(int) swRecord { return b.Bytes() }}}
			records, _ := swDisplayRecords(scene, report)
			frames := swDisplayFrames(records)
			if len(records) != 5 || frames[other] == nil || frames[other].Pos.X != -40 || (frames[seed] != nil) != tc.ok || tc.ok && frames[seed].Pos.X != 20 {
				t.Fatal("ambiguous pattern placement", frames)
			}
		})
	}
}
