package cad

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

func TestSupportIndexAgainstExhaustive(t *testing.T) {
	var faces, queries []FaceSurface
	for i := range 80 {
		x := float64(i)
		n := V3(math.Cos(x), math.Sin(x), .5).Unit()
		origin := V3(x*1e4, -x*3, x)
		for _, kind := range []SurfaceKind{SurfacePlane, SurfaceCylinder, SurfaceCone, SurfaceSphere, SurfaceTorus} {
			f := FaceSurface{Kind: kind, Origin: origin, Normal: n, Planar: kind == SurfacePlane, Radius: 15, MajorRadius: 50, HalfAngle: .12}
			faces = append(faces, f)
			q := f
			switch kind {
			case SurfacePlane:
				q.Origin = origin.Add(n.Cross(V3(0, 0, 1)).Scale(1e5)).Add(n.Scale(9e-7))
			case SurfaceCylinder, SurfaceCone:
				q.Normal = n.Scale(-1)
				q.Origin = origin.Add(n.Scale(17))
				if kind == SurfaceCone {
					q.HalfAngle = -f.HalfAngle
					q.Radius -= 17 * math.Tan(f.HalfAngle)
				}
			case SurfaceSphere, SurfaceTorus:
				q.Origin.X += 9e-7
				q.Radius += 9e-7
			}
			if kind != SurfaceSphere {
				q.Normal = q.Normal.Add(n.Cross(V3(0, 0, 1)).Scale(9e-8)).Unit()
			}
			if !sameSupport(f, q) {
				t.Fatal(kind, i)
			}
			queries = append(queries, q)
			q.Origin.X += .01
			queries = append(queries, q)
		}
	}
	idx := indexSupports(faces)
	for _, q := range queries {
		var want, got []int
		for i, f := range faces {
			if sameSupport(f, q) {
				want = append(want, i)
			}
		}
		idx.matches(q, func(i int) { got = append(got, i) })
		slices.Sort(got)
		if !slices.Equal(want, got) {
			t.Fatal(q, want, got)
		}
	}
}

func TestLargeNativeSupportAmbiguity(t *testing.T) {
	src, native := NewMesh(), NewMesh()
	src.Faces = map[TopoID]FaceSurface{}
	native.Faces = map[TopoID]FaceSurface{}
	var groups []FaceGroup
	// The repeated group alone exceeds the former 65,536 candidate-pair
	// budget. It must neither acquire arbitrary IDs nor hide unique matches.
	for i := range 3000 {
		id := TopoID(fmt.Sprintf("s%d", i))
		k := TopoID(fmt.Sprintf("k%d", 2999-i))
		f := FaceSurface{ID: id, Kind: SurfaceCylinder, Origin: V3(float64(max(i, 300)), 0, 0), Normal: V3(0, 0, 1), Radius: 8}
		src.Faces[id] = f
		groups = append(groups, FaceGroup{ID: id, SurfaceKind: f.Kind})
		f.ID = k
		f.Origin.Z = 25
		f.Normal = f.Normal.Scale(-1)
		native.Faces[k] = f
	}
	names := nativeFaceNames(groups, src, &Tessellation{}, native, true)
	if len(names) != 2699 || names["k0"] != "s2999" || names["k2999"] != "" {
		t.Fatal(len(names), names["k0"], names["k2999"])
	}
}

func TestTrimReferenceIndexRejectsAmbiguity(t *testing.T) {
	for _, tc := range []string{"valid", "splitParent", "disconnected", "duplicateFace", "duplicateEdge", "ambiguousEdge", "wrongSupport", "missingWitness"} {
		t.Run(tc, func(t *testing.T) {
			faces := []FaceGroup{{ID: "a", kernelID: "import:face0", BRepArea: 20}, {ID: "b", kernelID: "import:face1", BRepArea: 55}}
			edge := EdgeGroup{ID: "e", FaceIDs: [2]TopoID{"a", "b"}}
			body := &Tessellation{FaceGroups: faces, EdgeGroups: []EdgeGroup{edge}}
			other := &Tessellation{}
			ref := TrimEdge{EdgeTopoID: "e", FaceTopoID: "b"}
			switch tc {
			case "splitParent":
				other.FaceGroups = []FaceGroup{{ID: "child", ParentID: "b"}}
			case "disconnected":
				faces[0].Disconnected = true
			case "duplicateFace":
				other.FaceGroups = faces[:1]
			case "duplicateEdge":
				other.EdgeGroups = []EdgeGroup{edge}
			case "ambiguousEdge":
				body.EdgeGroups[0].Ambiguous = true
			case "wrongSupport":
				ref.FaceTopoID = "c"
			case "missingWitness":
				body.EdgeGroups = append(body.EdgeGroups, EdgeGroup{ID: "e2", FaceIDs: [2]TopoID{"b", "a"}})
			}
			m := MeasurementModel{BRep: []byte{1}, Faces: 2, view: BuildResult{BodyTess: []*Tessellation{body, other}}}
			got, err := m.TrimReferences([]TrimEdge{ref})
			if tc != "valid" {
				if err == nil {
					t.Fatal(got)
				}
				return
			}
			if err != nil || got[0].Face != [2]uint32{2, 1} || got[0].Area != [2]float64{55, 20} {
				t.Fatal(got, err)
			}
		})
	}
}

func BenchmarkNativeSupportMatch(b *testing.B) {
	faces := make([]FaceSurface, 2050)
	for i := range faces {
		s, c := math.Sincos(2 * math.Pi * float64(i) / float64(len(faces)))
		faces[i] = FaceSurface{Kind: SurfaceCylinder, Normal: V3(0, 0, 1), Origin: V3(200*c, 200*s, 0), Radius: 8 + float64(i%2)*4}
	}
	b.Run("exhaustive", func(b *testing.B) {
		for b.Loop() {
			hits := 0
			for _, q := range faces {
				for _, f := range faces {
					if sameSupport(f, q) {
						hits++
					}
				}
			}
			if hits != len(faces) {
				b.Fatal(hits)
			}
		}
	})
	b.Run("indexed", func(b *testing.B) {
		for b.Loop() {
			hits := 0
			idx := indexSupports(faces)
			for _, q := range faces {
				idx.matches(q, func(int) { hits++ })
			}
			if hits != len(faces) {
				b.Fatal(hits)
			}
		}
	})
}
