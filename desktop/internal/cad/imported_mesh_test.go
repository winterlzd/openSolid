package cad

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"testing"
)

func TestInferredRailSharedRim(t *testing.T) {
	// The line and arc meet at one vertex on the adjacent cylindrical wall.
	// Their float32 samples sit just outside its fitted radius.
	rim := &Entity{Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 10}
	p := V2(10.0000007, 0)
	points := []Vec2{p}
	for i := 1; i <= 6; i++ {
		points = append(points, V2(6, 0).Add(V2(4, 0).Rotate(.2*float64(i))))
	}
	arc := extrusionRail{start: 1, end: 7, points: points, topStart: 11, topEnd: 17, topPoints: append([]Vec2(nil), points...)}
	line := extrusionRail{start: 8, end: 1, points: []Vec2{V2(9, 0), p}, topStart: 18, topEnd: 11, topPoints: []Vec2{V2(9, 0), p}}
	if !arc.fitOpen(p, points[6]) || !line.fitOpen(line.points[0], p) {
		t.Fatal("source curves")
	}
	if !arc.joinRims(map[int]*Entity{99: rim}) || arc.entity.Pts[1] != p {
		t.Fatal("unrelated vertex moved")
	}
	for _, id := range []int{1, 11} {
		rims := map[int]*Entity{id: rim}
		if !line.joinRims(rims) || !arc.joinRims(rims) || arc.entity.Pts[1] != V2(10, 0) || line.entity.Pts[1] != arc.entity.Pts[1] {
			t.Fatal("lost shared endpoint", id)
		}
		c := arc.entity.Pts[0]
		if math.Abs(c.Dist(arc.entity.Pts[1])-c.Dist(arc.entity.Pts[2])) > 1e-10 || arc.points[0] != p {
			t.Fatal("arc no longer circular or display samples changed")
		}
	}
	other := *rim
	other.Radius -= .00001
	if arc.joinRims(map[int]*Entity{1: rim, 11: &other}) {
		t.Fatal("conflicting rims")
	}
	other.Radius -= .01
	if line.joinRims(map[int]*Entity{1: &other}) {
		t.Fatal("endpoint outside fit tolerance")
	}
	arc.topPoints[2].X += .001
	if arc.joinRims(map[int]*Entity{1: rim}) {
		t.Fatal("ignored inconsistent samples on opposite side")
	}
}

func TestInferCrossBore(t *testing.T) {
	// A rectangular plate centred on the origin, drilled along Y. Its two
	// annular walls have different normals but share the same projected rim.
	const n = 48
	m := NewMesh()
	for _, y := range []float64{-8, 8} {
		for _, p := range []Vec2{V2(5, 3), V2(-5, 3), V2(-5, -3), V2(5, -3)} {
			m.Verts = append(m.Verts, V3(p.X, y, p.Y))
		}
		for i := range n {
			angle := math.Pi/4 + 2*math.Pi*float64(i)/n
			m.Verts = append(m.Verts, V3(math.Cos(angle), y, math.Sin(angle)))
		}
	}
	add := func(face TopoID, a, b, c int) {
		m.Tris = append(m.Tris, Tri{a, b, c})
		m.FaceIDs = append(m.FaceIDs, face)
	}
	const stride = n + 4
	for side := range 2 {
		o := side * stride
		tri := func(a, b, c int) {
			if side == 1 {
				b, c = c, b
			}
			add(TopoID(fmt.Sprint("end", side)), a+o, b+o, c+o)
		}
		for i := range 4 {
			j := (i + 1) % 4
			tri(i, j, 4+j*n/4)
			for k := i * n / 4; k < (i+1)*n/4; k++ {
				tri(i, 4+(k+1)%n, 4+k)
			}
		}
	}
	for i := range 4 {
		j := (i + 1) % 4
		face := TopoID(fmt.Sprint("side", i))
		add(face, j, i, i+stride)
		add(face, j, i+stride, j+stride)
	}
	for i := range n {
		a, b := 4+i, 4+(i+1)%n
		add("bore", a, b, b+stride)
		add("bore", a, b+stride, a+stride)
	}
	infer := func() *Document {
		b, err := NewImportedMesh("plate", m)
		if err != nil {
			t.Fatal(err)
		}
		d, _ := b.InferFeatures()
		return d
	}
	d := infer()
	if d == nil || len(d.Features) != 2 || d.Features[0].Depth != 6 || d.Features[1].Op != "cut" || d.Sketches[1].Entities[0].Radius != 1 {
		t.Fatal("expected plate and independent circular cut")
	}
	if _, err := d.ExactHistory(d.Rebuild()); err != nil {
		t.Fatal(err)
	}
	m.Tris = m.Tris[:len(m.Tris)-1]
	m.FaceIDs = m.FaceIDs[:len(m.FaceIDs)-1]
	if infer() != nil {
		t.Fatal("open bore accepted")
	}
}

func TestCachedMeshArchive(t *testing.T) {
	body, err := NewImportedMesh("plate", &Mesh{
		Verts: []Vec3{V3(0, 0, 0), V3(10, 0, 0), V3(0, 10, 0), V3(10, 10, 0)},
		Tris:  []Tri{{0, 1, 2}, {2, 1, 3}}, FaceIDs: []TopoID{"a", "a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := NewDocument()
	d.Imported = body
	build := d.Rebuild()
	if build.ImportedMetrics != nil || len(build.Bodies) != 1 || len(build.BodyTess[0].FaceGroups) != 1 || build.Bodies[0].Area() != 100 {
		t.Fatal("open mesh lost or treated as exact")
	}
	if _, _, err := body.ExchangeData(); err == nil {
		t.Fatal("mesh provided exact exchange data")
	}
	cp, err := d.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	var backup bytes.Buffer
	if err = cp.WriteBackup(&backup); err != nil {
		t.Fatal(err)
	}
	restored, err := UnmarshalDocument(backup.Bytes())
	if err != nil || !restored.Imported.MeshOnly() || restored.Version != 51 {
		t.Fatal("backup", err)
	}
	for _, offset := range []int{4, 8, 12, 108, 112} {
		bad := *body
		bad.Archive = bytes.Clone(body.Archive)
		binary.LittleEndian.PutUint64(bad.Archive[offset:], math.Float64bits(math.NaN())|0xffffffff)
		bad.SHA256 = fmt.Sprintf("%x", sha256.Sum256(bad.Archive))
		if _, err := bad.decodeDisplay(); err == nil {
			t.Fatalf("invalid field at %d accepted", offset)
		}
	}
	budget := archiveBudget{meshTriangles: maxPlacedMeshTriangles - 4}
	if !budget.add(body.Archive, 2) || budget.add(body.Archive, 1) {
		t.Fatal("mesh placement budget")
	}
}
