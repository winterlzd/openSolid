package cad

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func diskDesignPart(t *testing.T, crescent bool) *Document {
	t.Helper()
	d := NewDocument()
	d.NextID = 8 // e9 must remain A even when sorted after e10 lexically
	profile := BuildLens
	if crescent {
		profile = BuildCrescent
	}
	entities, cons, err := profile(d.NewID, V2(4, -3), V2(11.2, 6.6), 10, 9, false)
	if err != nil {
		t.Fatal(err)
	}
	s := &Sketch{ID: "pair", Name: "Pair", Plane: PlaneXY(), Entities: entities, Constraints: cons}
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{{ID: "boss", Kind: FeatExtrude, Name: "Boss", Op: "boss", SketchID: "pair", Depth: 4}}
	return d
}

func TestDesignDiskPair(t *testing.T) {
	for _, crescent := range []bool{false, true} {
		d := diskDesignPart(t, crescent)
		s := d.Sketches[0]
		s.Entities[0], s.Entities[1] = s.Entities[1], s.Entities[0]
		s.Constraints[0].A, s.Constraints[0].B = s.Constraints[0].B, s.Constraints[0].A
		// Neither changing radius A alone, nor changing the distance
		// first could produce this valid profile.
		trial, build := referenceConfiguration(t, d, DesignChange{Action: "create", Name: "Big", Variables: map[string]string{"L": "2mm"},
			Parameters: map[string]string{"boss.radiusA": "15*L", "boss.radiusB": "11*L", "boss.centerDistance": "13*L"}})
		big := trial.Design.ActiveID
		check := func(a, b, distance float64) {
			t.Helper()
			profile := trial.Sketches[0]
			left, right := profile.Entity("e9"), profile.Entity("e10")
			if left.Pts[0] != V2(4, -3) || right.Pts[0].Dist(V2(4+.6*distance, -3+.8*distance)) > 1e-10 ||
				left.CW || right.CW != crescent || math.Abs(left.RadiusAt()-a) > 1e-10 || math.Abs(right.RadiusAt()-b) > 1e-10 ||
				left.Pts[1] != right.Pts[2] || left.Pts[2] != right.Pts[1] || profile.Constraints[1].ID != "k12" {
				t.Fatal(left, right, profile.Constraints)
			}
			// Independent sector areas minus twice the area of the triangle.
			alpha := math.Acos((a*a + distance*distance - b*b) / (2 * distance * a))
			beta := math.Acos((b*b + distance*distance - a*a) / (2 * distance * b))
			area := a*a*alpha + b*b*beta - distance*a*math.Sin(alpha)
			if crescent {
				area = math.Pi*a*a - area
			}
			if info := profile.ExactProfile(); !info.Eligible || math.Abs(info.Area-area) > 1e-7 || info.Arcs != 2 || info.MaxJoinGap != 0 {
				t.Fatal(crescent, info, area)
			}
			if _, err := trial.ExactHistory(build); err != nil {
				t.Fatal(err)
			}
		}
		check(30, 22, 26)
		if d.Design != nil || d.Sketches[0].Entity("e9").Pts[1] == trial.Sketches[0].Entity("e9").Pts[1] {
			t.Fatal("leaked edit")
		}
		csv, err := trial.DesignCSV()
		if err != nil || !strings.Contains(csv, "param:boss.centerDistance") {
			t.Fatal(csv, err)
		}
		trial, build = referenceConfiguration(t, trial, DesignChange{Action: "import_csv", CSV: csv})
		check(30, 22, 26)
		trial, build = referenceConfiguration(t, trial, DesignChange{Action: "activate", ID: "default"})
		check(10, 9, 12)
		data, err := trial.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		trial, err = UnmarshalDocument(data)
		if err != nil || trial.Version != 55 {
			t.Fatal(err)
		}
		trial, build = referenceConfiguration(t, trial, DesignChange{Action: "activate", ID: big})
		check(30, 22, 26)
		trial, build = referenceConfiguration(t, trial, DesignChange{Action: "set", Parameters: map[string]string{"boss.radiusA": "14", "boss.radiusB": "8", "boss.centerDistance": "7"}})
		check(14, 8, 7) // overlap includes the centre of the smaller disk
		for _, v := range []string{"0", "6", "6.00001", "22", "23"} {
			rejectReferenceConfiguration(t, trial, DesignChange{Action: "set", Parameters: map[string]string{"boss.centerDistance": v}})
		}
	}
}

func TestDesignDiskPairBore(t *testing.T) {
	d := diskDesignPart(t, true)
	s := d.Sketches[0]
	s.Entities = append(s.Entities, &Entity{ID: "pilot", Kind: EntityCircle, Pts: []Vec2{V2(4, -3)}, Radius: 1.5})
	trial, _ := referenceConfiguration(t, d, DesignChange{Action: "set", Parameters: map[string]string{"boss.radiusB": "10"}})
	if h := trial.Sketches[0].Entity("pilot"); h.Pts[0] != V2(4, -3) || h.Radius != 1.5 {
		t.Fatal(h)
	}
	// The bore touching or crossing the internal arc must never change
	// the loop nesting, even in an inactive or suppressed configuration.
	for _, b := range []string{"10.5", "12", "14"} {
		rejectReferenceConfiguration(t, trial, DesignChange{Action: "set", Parameters: map[string]string{"boss.radiusB": b}, Suppressed: map[string]bool{"boss": true}})
	}
}

func TestDesignDiskPairEligibility(t *testing.T) {
	for name, edit := range map[string]func(*Document, *Sketch){
		"two consumers": func(d *Document, s *Sketch) {
			f := *d.Features[0]
			f.ID = "another"
			d.Features = append(d.Features, &f)
		},
		"projected":    func(_ *Document, s *Sketch) { s.Entities[0].Projection = &ProjectionRef{} },
		"construction": func(_ *Document, s *Sketch) { s.Entities[1].Construction = true },
		"driven": func(_ *Document, s *Sketch) {
			s.Constraints = append(s.Constraints, &Constraint{Kind: Radius, ID: "k13", Driving: true, Value: 9, Refs: []string{"e10"}})
		},
		"extra": func(_ *Document, s *Sketch) {
			s.Entities = append(s.Entities, &Entity{ID: "e20", Kind: EntityLine, Pts: []Vec2{V2(1, 2), V2(3, 4)}})
		},
		"missing joint":   func(_ *Document, s *Sketch) { s.Constraints = s.Constraints[1:] },
		"duplicate joint": func(_ *Document, s *Sketch) { s.Constraints[1] = s.Constraints[0] },
		"exterior":        func(_ *Document, s *Sketch) { s.Entities[1].CW = true },
		"unrelated circle": func(_ *Document, s *Sketch) {
			s.Entities = append(s.Entities, &Entity{ID: "e20", Kind: EntityCircle, Pts: []Vec2{V2(100, 0)}, Radius: 3})
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := diskDesignPart(t, false)
			edit(d, d.Sketches[0])
			data, _ := json.Marshal(d.DesignState())
			for _, key := range []string{".radiusA", ".radiusB", ".centerDistance"} {
				if strings.Contains(string(data), key) {
					t.Fatal(string(data))
				}
			}
		})
	}
}

func TestDesignDiskLegacySchema(t *testing.T) {
	d := diskDesignPart(t, false)
	d.Version = 5
	d.Design = d.designCopy(d.modelBindings())
	old, err := json.Marshal(d)
	if err != nil || strings.Contains(string(old), "radiusA") {
		t.Fatal(string(old), err)
	}
	loaded, err := UnmarshalDocument(old)
	if err != nil {
		t.Fatal(err)
	}
	migrated, err := loaded.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err = UnmarshalDocument(migrated)
	if err != nil || loaded.Version != 55 {
		t.Fatal(string(migrated), err)
	}
	row := loaded.Design.active()
	if row.Parameters["boss.radiusA"] == "" || row.Parameters["boss.radiusB"] == "" || row.Parameters["boss.centerDistance"] == "" {
		t.Fatal(row)
	}
	delete(row.Parameters, "boss.centerDistance")
	broken, _ := json.Marshal(loaded)
	if _, err = UnmarshalDocument(broken); err == nil {
		t.Fatal("accepted partial v55 cells")
	}
}

func TestDesignDiskPairReuse(t *testing.T) {
	for _, value := range []string{"10mm", "11"} {
		d, _ := referenceConfiguration(t, diskDesignPart(t, true), DesignChange{
			Action: "create", Name: "B", Parameters: map[string]string{"boss.radiusA": value},
		})
		d, b := referenceConfiguration(t, d, DesignChange{Action: "activate", ID: "default"})
		reuse := &Feature{ID: "second", Kind: FeatExtrude, Op: "boss", SketchID: "pair", Depth: 5, Reverse: true}
		if _, err := d.StageFeature(reuse, false, b); err == nil || !strings.Contains(err.Error(), "配置 B") || len(d.Features) != 1 {
			t.Fatal("a shared sketch would erase an independent setting", value, err)
		}
		cp, err := d.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		s := d.Sketches[0]
		s.Entities = append(s.Entities, &Entity{ID: "helper", Kind: EntityPoint, Pts: []Vec2{V2(20, 4)}})
		if err = cp.CheckSketchDesign(d, s.ID); err == nil || !strings.Contains(err.Error(), "配置 B") {
			t.Fatal("sketch edit lost inactive setting", err)
		}
	}
}
