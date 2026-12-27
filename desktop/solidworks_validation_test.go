package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

type swExpectedState struct {
	Hidden, Excluded bool
}

type swExpectedInstance struct {
	Solids, SurfaceFaces      uint32
	VolumeMM3, SurfaceAreaMM2 float64
}

type swExpectedSheet struct {
	Name                     string
	WidthMM, HeightMM, Scale float64
}

func swWorldPose(p cad.Pose) []float64 {
	// SOLIDWORKS MathTransform.ArrayData uses metres and a uniform scale.
	x, y, z := p.TransformDir(cad.V3(1, 0, 0)), p.TransformDir(cad.V3(0, 1, 0)), p.TransformDir(cad.V3(0, 0, 1))
	return []float64{x.X, x.Y, x.Z, y.X, y.Y, y.Z, z.X, z.Y, z.Z, p.Pos.X / 1000, p.Pos.Y / 1000, p.Pos.Z / 1000, 1}
}

type swValidationCase struct {
	source, name, format string
	book                 bool
}

// Two occurrences must each retain the separate 20 x 20 mm sheet. It
// is outside the solid envelope, contributes area and has no mass.
func mixedAssemblyFixture(t *testing.T) string {
	t.Helper()
	part := cad.NewPresetPart("block")
	part.Title = "带片体的零件"
	sk := &cad.Sketch{ID: part.NewID("sk"), Name: "片体草图", Plane: cad.PlaneXY(), Support: "Front"}
	sk.Entities = []*cad.Entity{{ID: part.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-10, 100), cad.V2(10, 100)}}}
	part.Sketches = append(part.Sketches, sk)
	part.Features = append(part.Features, &cad.Feature{ID: part.NewID("f"), Name: "片体", Kind: cad.FeatSurfaceExtrude,
		Op: "surface", SketchID: sk.ID, Depth: 20})
	a := cad.NewAssemblyDoc("混合片体装配")
	for i := range 2 {
		p := cad.IdentityPose()
		p.Pos = cad.V3(200*float64(i), 0, 0)
		a.Components = append(a.Components, &cad.AssemblyComponent{ID: a.NewID("c"), Name: fmt.Sprintf("带片体的零件<%d>", i+1),
			PartName: part.Title, InstanceNum: i + 1, EmbeddedPart: part, Pose: p, Fixed: true})
	}
	data, err := cad.MarshalAssembly(a)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "混合片体装配.osa")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Use all four combinations on a shared definition. A hidden
// occurrence can still belong in the BOM and vice versa.
func componentFlagsFixture(t *testing.T) string {
	t.Helper()
	part := cad.NewPresetPart("block")
	grp := cad.NewAssemblyDoc("紧固件组")
	for i := range 4 {
		pose := cad.IdentityPose()
		pose.Pos.X = 100 * float64(i)
		grp.Components = append(grp.Components, &cad.AssemblyComponent{ID: grp.NewID("c"), Name: fmt.Sprintf("定位块<%d>", i+1), PartName: "定位块", InstanceNum: i + 1,
			EmbeddedPart: part, Pose: pose, Fixed: true, Hidden: i&1 != 0, ExcludeFromBOM: i&2 != 0})
	}
	a := cad.NewAssemblyDoc("明细表与显示")
	for i := range 2 {
		p := cad.IdentityPose()
		p.Pos.Y = 200 * float64(i)
		a.Components = append(a.Components, &cad.AssemblyComponent{ID: a.NewID("c"), Name: fmt.Sprintf("紧固件组<%d>", i+1), PartName: grp.Title, InstanceNum: i + 1,
			EmbeddedAssembly: grp, Pose: p, Fixed: true, Hidden: i == 1, ExcludeFromBOM: i == 0})
	}
	data, err := cad.MarshalAssembly(a)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), a.Title+".osa")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSolidWorksMixedAssemblyPlan(t *testing.T) {
	s := newSolid()
	if _, err := s.OpenPath(mixedAssemblyFixture(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.exactPlan(exportTarget{}); err == nil {
		t.Fatal("STEP must not drop the sheets")
	}
	job, err := s.exactPlan(exportTarget{allowAssemblySheets: true})
	if err != nil {
		t.Fatal(err)
	}
	p := job.assembly
	if p == nil || len(p.Parts) != 1 || len(p.Instances) != 2 || p.Instances[1].Pose.Pos.X != 200 {
		t.Fatal("incorrect mixed assembly plan", p)
	}
	if exchange.Available() {
		def, err := exchange.InspectPart(p.Parts[0], 0)
		if err != nil || def.Model.Solids != 1 || def.Model.SurfaceFaces != 1 || math.Abs(def.Model.SurfaceArea-400) > 1e-6 {
			t.Fatal("missing separate sheet", def, err)
		}
	}
}

// An optional local manifest lets the same checks run on third-party
// models without committing them, or the user's paths, to the repository.
func swValidationCases(t *testing.T) []swValidationCase {
	t.Helper()
	files := []string{
		"testdata/r2/countersunk-plate.osd",
		"testdata/r2/cam_disc_spline.osd",
		"testdata/r2/handle_profile_spline.osd",
		"testdata/advanced/loft.osd",
		"testdata/advanced/knit-analytic.osd",
		"testdata/advanced/knit.osd",
		"testdata/advanced/curve-network.osd",
		"testdata/advanced/normal-canopy.osd",
		"testdata/r2/reducer-wall.osd",
		"testdata/r2/return-tube.osd",
		"testdata/advanced/ring-array.osd",
		"testdata/phase0/sketch2d-adv-plate.osd",
		"testdata/phase0/sketch3d-pipe-frame.osd",
		"testdata/mechanical/drive-train.osa",
		"testdata/advanced/flexible-pair.osa",
		"testdata/r5/flanged-slide.osa",
		"testdata/r6/inspection-plate.osdrw",
		"testdata/r6/geometric-controls.osdrw",
		"testdata/phase0/drawing-adv-views.osdrw",
		"testdata/phase0/drawing-weldment-cutlist.osdrw",
	}
	list := os.Getenv("OPEN_SOLID_SW_VERIFY_LIST")
	if list == "" {
		files = append(files, machinedAssemblyFixture(t), emptyFrameFixture(t), mixedAssemblyFixture(t), componentFlagsFixture(t))
	} else {
		data, err := os.ReadFile(list)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &files); err != nil || len(files) == 0 {
			t.Fatal("expected a nonempty JSON array of paths", err)
		}
	}
	var cases []swValidationCase
	for i, source := range files {
		if list != "" && !filepath.IsAbs(source) {
			source = filepath.Join(filepath.Dir(list), source)
		}
		ext := filepath.Ext(source)
		c := swValidationCase{source: source, name: strings.TrimSuffix(filepath.Base(source), ext)}
		switch strings.ToLower(ext) {
		case ".osd", ".sldprt":
			c.format = "sldprt"
		case ".osa", ".sldasm":
			c.format = "sldasm"
		case ".osdrw", ".slddrw":
			c.format = "slddrw"
		default:
			t.Fatalf("unsupported validation input %q", source)
		}
		if list != "" {
			c.name = fmt.Sprintf("%03d-%s", i+1, c.name)
		}
		cases = append(cases, c)
		if list == "" && c.name == "drawing-weldment-cutlist" {
			c.name += "-book"
			c.book = true
			cases = append(cases, c)
		}
	}
	return cases
}

// This opt-in test stages real files for an independent application to
// inspect. It runs without SOLIDWORKS, including on Linux and macOS. Each
// run gets a fresh directory so it never overwrites a source or a fixture.
func TestSolidWorksInteropFiles(t *testing.T) {
	root := os.Getenv("OPEN_SOLID_SW_VERIFY_DIR")
	if root == "" {
		t.Skip("set OPEN_SOLID_SW_VERIFY_DIR to a temporary directory")
	}
	dst, err := os.MkdirTemp(root, "openSolid-check-")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("Output", dst)
	for _, tc := range swValidationCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			var snap Snapshot
			var err error
			if roots := filepath.SplitList(os.Getenv("OPEN_SOLID_SW_VERIFY_ROOTS")); len(roots) != 0 && strings.EqualFold(filepath.Ext(tc.source), ".sldasm") {
				snap, err = s.OpenAssemblyWithReferences(tc.source, roots)
				if err == nil {
					t.Log(snap.Message)
				}
			} else {
				snap, err = s.OpenPath(tc.source)
			}
			if err != nil {
				t.Fatal(err)
			}
			if snap.Imported != nil && snap.Imported.Parasolid != nil {
				for _, id := range snap.Imported.Parasolid.HiddenSolids {
					if id == 0 || int(id) > len(snap.Bodies) || !snap.Bodies[id-1].Hidden {
						t.Fatalf("missing hidden solid %d", id)
					}
					t.Logf("Retained hidden solid %d of %d (display volume %.6g mm³)", id, len(snap.Bodies), snap.Bodies[id-1].Volume)
				}
			}
			if tc.book {
				// Keep the original oversized auxiliary view in the first
				// test. Also check an in-frame copy and a second, active
				// portrait sheet with a different scale and Chinese notes.
				if _, err = s.UpdateDrawingView("dv7", DrawingViewInput{Scale: .125, Pos: cad.V2(343, 134)}); err != nil {
					t.Fatal(err)
				}
				if _, err = s.MoveDrawingView("dv4", cad.V2(198, 242.68)); err != nil {
					t.Fatal(err)
				}
				if _, err = s.AddDrawingSheet("检验", "A4", "portrait", .5); err != nil {
					t.Fatal(err)
				}
				snap, err = s.AddDrawingNote(cad.DrawingNote{Pos: cad.V2(35, 198), Text: "检查焊缝与端盖"})
				if err != nil {
					t.Fatal(err)
				}
			}
			name := tc.name + "." + strings.ToUpper(tc.format)
			path := filepath.Join(dst, name)
			// Capture the source before writing. A stable rebuild of a
			// partially populated file is not sufficient for interoperability.
			var expected struct {
				Solids                  uint32
				SurfaceFaces            uint32
				SurfaceAreaMM2          float64
				HiddenSolids            []uint32
				Components              int
				VolumeMM3               float64
				Sheets                  []swExpectedSheet
				Active                  string
				Placements              [][]float64
				InstanceGeometry        []swExpectedInstance
				PartStates, GroupStates []swExpectedState
				GroupPlacements         [][]float64
			}
			tab := s.ws.activeTab()
			if d := tab.drwDoc; d != nil {
				for _, sh := range d.Sheets {
					w, h := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
					expected.Sheets = append(expected.Sheets, swExpectedSheet{sh.Name, w, h, sh.Scale})
				}
				expected.Active = d.ActiveSheet().Name
			} else {
				report, err := s.InspectExact()
				if err != nil {
					t.Fatal(err)
				}
				expected.VolumeMM3 = report.Model.Volume
				expected.SurfaceFaces = report.Model.SurfaceFaces
				expected.SurfaceAreaMM2 = report.Model.SurfaceArea
				if tc.format == "sldasm" {
					expected.Components = report.Instances + report.Subassemblies
					if tc.name == "混合片体装配" && os.Getenv("OPEN_SOLID_SW_VERIFY_LIST") == "" &&
						(report.Instances != 2 || report.Model.Solids != 2 || report.Model.SurfaceFaces != 2 || math.Abs(report.Model.SurfaceArea-800) > 1e-6) {
						t.Fatalf("expected two solids plus two 400 mm² sheets: %+v", report.Model)
					}
					plan, err := tab.asmDoc.SolidWorksAssembly(tab.asmBuild, tab.explodeFactor)
					if err != nil {
						t.Fatal(err)
					}
					expected.Components += len(plan.EmptyGroups)
					world := make([]cad.Pose, len(plan.Groups))
					for i, group := range plan.Groups {
						if i == 0 {
							world[i] = cad.IdentityPose()
							continue
						}
						world[i] = world[group.Parent].Mul(group.Pose)
						expected.GroupPlacements = append(expected.GroupPlacements, swWorldPose(world[i]))
						expected.GroupStates = append(expected.GroupStates, swExpectedState{group.Hidden, group.ExcludeFromBOM})
					}
					for _, frame := range plan.EmptyGroups {
						expected.GroupPlacements = append(expected.GroupPlacements, swWorldPose(world[frame.Parent].Mul(frame.Pose)))
						expected.GroupStates = append(expected.GroupStates, swExpectedState{frame.Hidden, frame.ExcludeFromBOM})
					}
					// Compare each pose with the exact geometry that belongs
					// there. Equal totals can hide swapped machined parts.
					defs := make([]swExpectedInstance, len(plan.Parts))
					for i, def := range plan.Parts {
						metrics, err := exchange.InspectPart(def, 0)
						if err != nil {
							t.Fatalf("cannot inspect assembly definition %d: %v", i, err)
						}
						defs[i] = swExpectedInstance{Solids: metrics.Model.Solids, VolumeMM3: metrics.Model.Volume,
							SurfaceFaces: metrics.Model.SurfaceFaces, SurfaceAreaMM2: metrics.Model.SurfaceArea}
					}
					for _, part := range plan.Instances {
						expected.Placements = append(expected.Placements, swWorldPose(part.Pose))
						expected.InstanceGeometry = append(expected.InstanceGeometry, defs[part.Part])
						expected.PartStates = append(expected.PartStates, swExpectedState{part.Hidden, part.ExcludeFromBOM})
					}
				} else {
					expected.Solids = report.Model.Solids
					expected.HiddenSolids = []uint32{}
					for i, b := range snap.Bodies {
						if b.Hidden {
							expected.HiddenSolids = append(expected.HiddenSolids, uint32(i+1))
						}
					}
				}
			}
			if err = s.ExportPath(tc.format, path); err != nil {
				t.Fatal(err)
			}
			loaded, err := newSolid().OpenPath(path)
			if err != nil || loaded.DocType != snap.DocType {
				t.Fatalf("%s did not reopen as %s: %v", path, snap.DocType, err)
			}
			if tc.format == "sldprt" {
				var hidden []uint32
				for i, b := range loaded.Bodies {
					if b.Hidden {
						hidden = append(hidden, uint32(i+1))
					}
				}
				if !slices.Equal(hidden, expected.HiddenSolids) {
					t.Fatalf("hidden solids after reopen: %v, expected %v", hidden, expected.HiddenSolids)
				}
			}
			data, err := json.Marshal(expected)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path+".expected.json", data, 0600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Compare the actual kernel result with independent geometric quantities
// before staging the files. The SW reader also checks each body separately.
func TestSolidWorksAdvancedProfiles(t *testing.T) {
	requireOCCT(t)
	// 120x80 plate with a 117-degree round-ended slot and three
	// independent 12 mm extrusions. The conic area is the numerical
	// integral of its original rational quadratic with rho = 0.65.
	plate := 8 * (120*80 - math.Pi*(16*6*.65+9))
	conics := 12 * (800./3 + 406.0894196517056 + 90*math.Pi)
	// For a circular section at a right-angle bend, each straight
	// ruling interpolates between perpendicular and 45-degree section
	// planes. Projected area varies linearly along each leg.
	frame := 16 * math.Pi * (40 + math.Hypot(30, 20)) * (1 + math.Sqrt(.5)) / 2
	for _, tc := range []struct {
		name   string
		bodies int
		volume float64
	}{
		{"sketch2d-adv-plate", 4, plate + conics},
		{"sketch3d-pipe-frame", 1, frame},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			snap, err := s.OpenPath(filepath.Join("testdata", "phase0", tc.name+".osd"))
			if err != nil {
				t.Fatal(err)
			}
			if !snap.ExactReadiness.Ready || len(snap.Bodies) != tc.bodies {
				t.Fatal(snap.ExactReadiness, snap.Warnings)
			}
			report, err := s.InspectExact()
			if err != nil {
				t.Fatal(err)
			}
			if int(report.Model.Solids) != tc.bodies || math.Abs(report.Model.Volume-tc.volume) > 1e-7*tc.volume {
				t.Fatalf("want %d solids and %.9f mm³, got %+v", tc.bodies, tc.volume, report.Model)
			}
		})
	}
}
