package exchange

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The same mass density may arrive in kg/m³, g/cm³ or g/mm³. Exercise the
// STEP model reader independently of the unit emitted by our own writer.
func TestSTEPDensityUnits(t *testing.T) {
	requireOCCT(t)
	_, p, _ := loadRigidGuideCase(t)
	var buf bytes.Buffer
	if _, err := EvaluateAssembly(p, "step", &buf); err != nil {
		t.Fatal(err)
	}
	orig := buf.String()
	bad := filepath.Join(t.TempDir(), "bad-units.step")
	broken := stepLengthExpRe.ReplaceAllStringFunc(orig, func(s string) string {
		return s[:strings.IndexByte(s, ',')+1] + "2.)"
	})
	if broken == orig {
		t.Fatal("no density exponent")
	}
	if err := os.WriteFile(bad, []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportAssembly(bad); err == nil || !strings.Contains(err.Error(), "密度") {
		t.Fatalf("invalid unit: %v", err)
	}
	for _, tc := range []struct{ name, mass, length, steel, brass string }{
		{"SI", ".KILO.", "$", "7850.", "8500."},
		{"millimetres", "$", ".MILLI.", "0.00785", "0.0085"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.NewReplacer("SI_UNIT($,.GRAM.)", "SI_UNIT("+tc.mass+",.GRAM.)", "SI_UNIT(.CENTI.,.METRE.)", "SI_UNIT("+tc.length+",.METRE.)").Replace(orig)
			// The STEP writer may wrap the numeric value or keep trailing zeros.
			src = regexp.MustCompile(`NUMERIC_MEASURE\(\s*7\.850*\s*\)`).ReplaceAllString(src, "NUMERIC_MEASURE("+tc.steel+")")
			src = regexp.MustCompile(`NUMERIC_MEASURE\(\s*8\.50*\s*\)`).ReplaceAllString(src, "NUMERIC_MEASURE("+tc.brass+")")
			if !strings.Contains(src, "NUMERIC_MEASURE("+tc.brass+")") {
				t.Fatal("missing STEP density fixture")
			}
			path := filepath.Join(t.TempDir(), "part.step")
			if err := os.WriteFile(path, []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			a, err := ImportAssembly(path)
			if err != nil {
				t.Fatal(err)
			}
			build := a.Rebuild(nil)
			rows := cad.ComputeBOMTable(a, build, nil)
			if len(rows) != 3 {
				t.Fatalf("expected three BOM rows, got %d", len(rows))
			}
			for _, row := range rows {
				if row.Quantity != 2 || row.MassKg <= 0 {
					t.Fatal(row)
				}
			}
			for _, rc := range build.Components {
				c := rc.Comp
				want := map[string]float64{"合金钢": 7850, "黄铜": 8500}[c.Material]
				if want == 0 || c.Density != want {
					t.Errorf("%s %s: got %v kg/m³, want %v", c.Name, c.Material, c.Density, want)
				}
			}
		})
	}
}
