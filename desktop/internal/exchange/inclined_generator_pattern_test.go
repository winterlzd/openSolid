package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNativeInclinedGeneratorPatterns(t *testing.T) {
	requireOCCT(t)
	const h, g = 5., .2
	for _, mode := range []string{"sketch", "nextSketch"} {
		t.Run(mode, func(t *testing.T) {
			d, _, _, _ := makeInclinedDraft(t, mode, h, g)
			s, f := d.Sketches[1], d.Features[1]
			s.Entities = []*cad.Entity{
				{ID: "outer", Kind: cad.EntityCircle, Pts: []cad.Vec2{{Y: 1}}, Radius: 4},
				{ID: "bore", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: .8, Y: 1}}, Radius: 1.4},
			}
			f.ContourIDs = nil
			bore := inclinedConeVolume(1.4, -.1, h-g, g)
			net := inclinedConeVolume(4, .1, h-g, g) - bore
			x := 15 - .8*bore/net
			total := 80*50*20 + 2*net
			b := checkBodyHistory(t, d, nil, 3, total, (x-12)*net/total)
			plan, err := d.ExactHistory(b)
			if err != nil || len(plan.Steps) != 3 {
				t.Fatal("missing pattern", err)
			}
			seed, instance := plan.Steps[1].Values, plan.Steps[2].Values
			if mode == "nextSketch" {
				if seed[0] != 10 {
					t.Fatal("lost up-to-next check")
				}
				seed = seed[10:]
			}
			if seed[0] != 8 || instance[0] != 8 || math.Abs(instance[4]-seed[4]-(-12-x)) > 1e-8 {
				t.Fatalf("missing shifted cap: %v", instance)
			}
		})
	}
}
