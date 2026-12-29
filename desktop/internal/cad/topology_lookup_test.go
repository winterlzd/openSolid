package cad

import (
	"fmt"
	"testing"
)

// Use the same labelled tessellation for a page of picks, all repair
// candidates and a sketch with one projected endpoint per occurrence.
func topologyFixture(n int) *Mesh {
	mesh := NewMesh()
	for i := range n {
		p := V3(4*float64(i%32), 4*float64(i/32), 0)
		box := BoxMesh(p, p.Add(V3(2, 2, 2)))
		retagMeshFeature(box, fmt.Sprintf("plate%d", i), "")
		mesh.Append(box)
	}
	return mesh
}

func BenchmarkTopologyLookup(b *testing.B) {
	const copies = 512
	mesh := topologyFixture(copies)
	body := mesh.BuildTessellation("body1")
	if len(body.EdgeGroups) != copies*12 {
		b.Fatal("unexpected edge count", len(body.EdgeGroups))
	}
	for _, n := range []int{1, 64, len(body.EdgeGroups)} {
		b.Run(fmt.Sprintf("edges%d", n), func(b *testing.B) {
			points := make([]Vec3, 0, 2*n)
			for _, e := range body.EdgeGroups[:n] {
				points = append(points, e.Start, e.End)
			}
			b.ReportAllocs()
			for b.Loop() {
				ids := body.VertexIDs(points)
				if ids[points[0]] == "" || ids[points[len(points)-1]] == "" {
					b.Fatal("lost corner names")
				}
			}
		})
	}
	b.Run("projected512", func(b *testing.B) {
		var refs []EdgeRef
		for i := 0; i < len(body.EdgeGroups); i += 12 {
			refs = append(refs, EdgeRef{TopoID: body.EdgeGroups[i].ID, Endpoint: "start"})
		}
		d := NewDocument()
		s := &Sketch{ID: "sk", Plane: PlaneXY()}
		set := topologySet{body}
		if _, err := convertSelection(s, set, refs, nil, d.NewID); err != nil {
			b.Fatal(err)
		}
		if len(s.Entities) != copies || s.Entities[0].Projection.VertexID == "" {
			b.Fatal("missing projections")
		}
		b.ReportAllocs()
		for b.Loop() {
			if err := s.refreshProjections(set); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkProjectedFaceLoops(b *testing.B) {
	tess := topologyFixture(512).BuildTessellation("body1")
	var refs []FaceRef
	for _, f := range tess.FaceGroups {
		if f.Planar && f.Normal.Z > .99 {
			refs = append(refs, FaceRef{TopoID: f.ID})
		}
	}
	set := topologySet{tess}
	convert := func(b *testing.B) *Sketch {
		s := &Sketch{ID: "sk", Plane: PlaneXY()}
		if ids, err := convertSelection(s, set, nil, refs, NewDocument().NewID); err != nil || len(ids) != 2048 {
			b.Fatal(len(ids), err)
		}
		return s
	}
	b.Run("convert", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			convert(b)
		}
	})
	b.Run("refresh", func(b *testing.B) {
		s := convert(b)
		b.ReportAllocs()
		for b.Loop() {
			if err := s.refreshProjections(set); err != nil {
				b.Fatal(err)
			}
		}
	})
}
