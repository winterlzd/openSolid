package exchange

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRobotBackends(t *testing.T) {
	a := loadAssemblyFixture(t, filepath.Join("r5", "limited-hinge.osa"))
	b := a.Rebuild(nil)
	dir := t.TempDir()
	for _, format := range []string{"mjcf", "sdf", "usda"} {
		bundle, e := ExportSimulation(a, b, format, nil)
		if e != nil {
			t.Fatal(e)
		}
		data := bundle.URDFXML
		if format == "usda" {
			if !bytes.Contains(data, []byte("PhysicsRevoluteJoint")) || len(bundle.Meshes) != 0 {
				t.Fatal(string(data))
			}
		} else {
			var root struct{ XMLName xml.Name }
			if e := xml.Unmarshal(data, &root); e != nil || !strings.Contains(string(data), "box") || len(bundle.Meshes) != 2 {
				t.Fatal(e, string(data))
			}
		}
		if _, e = bundle.WriteSimulation(filepath.Join(dir, "robot."+format), format, func(path string, fn func(*os.File) error) error {
			f, e := os.Create(path)
			if e != nil {
				return e
			}
			defer f.Close()
			return fn(f)
		}); e != nil {
			t.Fatal(e)
		}
	}
}
func TestNativeBRepRoundTrip(t *testing.T) {
	if !Available() {
		t.Skip("OCCT worker unavailable")
	}
	p := splinePlan(t, splinePart(t, "cam_disc", ""))
	for _, format := range []string{"brep", "fcstd"} {
		var out bytes.Buffer
		r, e := Evaluate(p, format, &out)
		if e != nil || r.Readback == nil || r.Readback.Solids == 0 || out.Len() == 0 {
			t.Fatal(format, e, r)
		}
	}
}

func TestSimulationDrives(t *testing.T) {
	a := loadAssemblyFixture(t, filepath.Join("r5", "limited-hinge.osa"))
	b := a.Rebuild(nil)
	base, err := ExportAssemblyURDF(a, b)
	if err != nil {
		t.Fatal(err)
	}
	name := base.Joints[0]
	for _, f := range []string{"mjcf", "sdf"} {
		bundle, err := ExportSimulation(a, b, f, map[string]JointDrive{name: {Damping: .125, Friction: .0625}})
		if err != nil || !bytes.Contains(bundle.URDFXML, []byte("0.125")) || !bytes.Contains(bundle.URDFXML, []byte("0.0625")) {
			t.Fatal(f, err)
		}
	}
	for _, d := range []JointDrive{{Damping: -1}, {Mimic: name, Ratio: 1}, {Mimic: "missing", Ratio: 2}} {
		if _, err := ExportSimulation(a, b, "mjcf", map[string]JointDrive{name: d}); err == nil {
			t.Fatal(d)
		}
	}
}
