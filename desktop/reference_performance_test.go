package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Compare live vertex picks with named references on the same two bodies.
// Loading the strict part and finding the picks happen outside the timed loops.
func BenchmarkVertexAxisPreview(b *testing.B) {
	if !exchange.Available() {
		b.Skip("requires OCCT to open the strict fixture")
	}
	s := newSolid()
	st, err := s.OpenPath(filepath.Join("testdata", "advanced", "crescent-axis.osd"))
	if err != nil || len(st.Datums) != 4 {
		b.Fatal("open", err)
	}
	ids := []cad.TopoID{st.Datums[2].StartVertexID, st.Datums[3].StartVertexID}
	var picks []cad.EdgeRef
	for i, id := range ids {
		ts := s.ws.activeTab().partBuild.BodyTess[i]
		for _, edge := range ts.EdgeGroups {
			if edge.Start == edge.End {
				continue
			}
			endpoint := ""
			switch id {
			case ts.VertexID(edge.Start):
				endpoint = "start"
			case ts.VertexID(edge.End):
				endpoint = "end"
			default:
				continue
			}
			picks = append(picks, cad.EdgeRef{TopoID: edge.ID, A: edge.Start, B: edge.End, Endpoint: endpoint})
			break
		}
	}
	if len(picks) != 2 {
		b.Fatal("missing cap vertex")
	}
	for _, tc := range []struct {
		label string
		in    RefAxisInput
	}{
		{"names", RefAxisInput{Kind: "vertexPair", VertexIDs: ids}},
		{"picks", RefAxisInput{Kind: "vertexPair", VertexPicks: picks}},
	} {
		b.Run(tc.label, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				actual, err := s.PreviewRefAxis(tc.in, st.DocID, st.Revision)
				if err != nil || actual.Error != "" || actual.Dir.Len() < .99 || actual.ID != "" {
					b.Fatal("preview", err, actual)
				}
			}
		})
	}
}

// Flip the inspection axis between two stations or the actual pattern axis.
// Report exactly how much of the two-step Go history was reused.
func BenchmarkAxisPlacementCache(b *testing.B) {
	data, err := os.ReadFile(filepath.Join("testdata", "advanced", "crescent-axis.osd"))
	if err != nil {
		b.Fatal(err)
	}
	for i, label := range []string{"pattern", "stations"} {
		b.Run(label, func(b *testing.B) {
			doc, err := cad.UnmarshalDocument(data)
			if err != nil {
				b.Fatal(err)
			}
			prev := doc.RebuildFrom(nil)
			axis := doc.RefAxes[i]
			var reused int
			b.ReportAllocs()
			for b.Loop() {
				old := axis.Dir
				axis.Flip = !axis.Flip
				prev = doc.RebuildFrom(prev)
				if len(prev.Bodies) != 8 || len(prev.Issues) != 0 || old.Dot(axis.Dir) > -.9999999 {
					b.Fatalf("failed to reverse the axis: %v", prev.Issues)
				}
				reused += prev.Stats.Reused
			}
			b.ReportMetric(float64(reused)/float64(b.N), "features-reused/op")
		})
	}
}
