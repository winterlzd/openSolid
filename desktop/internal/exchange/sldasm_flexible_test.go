package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSWDisplayFrames(t *testing.T) {
	long := append([]byte{1}, swDoubles(0, 1, 0, -1, 0, 0, 0, 0, 1, .1, -.3, .4, 1)...)
	p, ok := swDisplayPose(long)
	if !ok || p.Pos != cad.V3(100, -300, 400) || p.TransformDir(cad.V3(1, 0, 0)).Sub(cad.V3(0, 1, 0)).Len() > 1e-12 {
		t.Fatal(p, ok)
	}
	for _, raw := range []swRecord{
		nil, long[:104], {0}, append([]byte{2}, long[1:]...),
		append([]byte{0}, swDoubles(.1, 0, 0, .99)...),
		append([]byte{0}, swDoubles(0, math.Inf(1), 0, 1)...),
		append([]byte{0}, swDoubles(math.NaN(), 0, 0, 1)...),
		append([]byte{1}, swDoubles(0, 1, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 1)...),
	} {
		if _, ok := swDisplayPose(raw); ok {
			t.Fatal("accepted invalid frame", raw)
		}
	}
}

func TestSWFlexiblePlacements(t *testing.T) {
	for _, mode := range []string{"complete", "stale", "rigid", "missing", "duplicate", "anchor", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			frame := func(mm float64) *cad.Pose { p := cad.IdentityPose(); p.Pos.X = mm; return &p }
			record := func(mm float64) swRecord { return append([]byte{0}, swDoubles(mm/1000, 0, 0, 1)...) }
			parent := &SolidWorksOccurrence{Kind: "assembly", World: frame(200), Flexible: mode != "rigid"}
			left := &SolidWorksOccurrence{Kind: "part", World: frame(210)}
			right := &SolidWorksOccurrence{Kind: "part", World: frame(220)}
			doc := &SolidWorksAssemblyReport{Flexible: true, Stale: mode == "stale", Instances: []*SolidWorksOccurrence{parent, left, right}}
			nodes := []cad.ImportedNode{{SolidWorks: &parent.Source, Pose: *parent.World, Children: []cad.ImportedNode{
				{SolidWorks: &left.Source, Pose: *frame(10)}, {SolidWorks: &right.Source, Pose: *frame(20)},
			}}}
			list := []swDisplayRecord{{parent, record(200)}, {left, record(225)}, {right, record(265)}}
			switch mode {
			case "missing":
				list = list[:2]
			case "duplicate":
				list = append(list, list[2])
			case "anchor":
				list[0].data = record(201)
			case "invalid":
				list[2].data = []byte{1}
			}
			n := swFlexiblePositions(doc, nodes, list)
			children := nodes[0].Children
			if mode == "complete" {
				if n != 2 || children[0].Pose.Pos.X != 25 || left.World.Pos.X != 225 || children[1].Pose.Pos.X != 65 || right.World.Pos.X != 265 {
					t.Fatalf("wrong saved positions: %d %+v", n, children)
				}
			} else if n != 0 || children[0].Pose.Pos.X != 10 || left.World.Pos.X != 210 || children[1].Pose.Pos.X != 20 || right.World.Pos.X != 220 {
				t.Fatal("partially changed a rigid or unverified subassembly")
			}
		})
	}
}
