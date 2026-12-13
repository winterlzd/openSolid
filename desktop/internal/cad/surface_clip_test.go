package cad

import (
	"math"
	"reflect"
	"testing"
	"unicode"
)

func buildOpenGridMesh(nx, ny int, w, h float64, fidLeft, fidRight TopoID) *Mesh {
	m := &Mesh{
		Verts:   make([]Vec3, 0, (nx+1)*(ny+1)),
		Tris:    make([]Tri, 0, nx*ny*2),
		FaceIDs: make([]TopoID, 0, nx*ny*2),
		Faces:   make(map[TopoID]FaceSurface),
	}
	for j := 0; j <= ny; j++ {
		y := float64(j) * h / float64(ny)
		for i := 0; i <= nx; i++ {
			x := float64(i) * w / float64(nx)
			m.Verts = append(m.Verts, V3(x, y, 0))
		}
	}
	idx := func(i, j int) int { return j*(nx+1) + i }
	for j := 0; j < ny; j++ {
		for i := 0; i < nx; i++ {
			v00 := idx(i, j)
			v10 := idx(i+1, j)
			v11 := idx(i+1, j+1)
			v01 := idx(i, j+1)
			fid := fidLeft
			if i >= nx/2 {
				fid = fidRight
			}
			m.Tris = append(m.Tris, Tri{v00, v10, v11}, Tri{v00, v11, v01})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}
	if fidLeft != "" {
		m.Faces[fidLeft] = FaceSurface{ID: fidLeft, Kind: SurfacePlane, Origin: V3(0, 0, 0), Normal: V3(0, 0, 1), Planar: true}
	}
	if fidRight != "" {
		m.Faces[fidRight] = FaceSurface{ID: fidRight, Kind: SurfacePlane, Origin: V3(w, 0, 0), Normal: V3(0, 0, 1), Planar: true}
	}
	return m
}

func buildOpenTubeMesh(radius, height float64, segs, rings int, fid TopoID) *Mesh {
	m := &Mesh{
		Verts:   make([]Vec3, 0, segs*(rings+1)),
		Tris:    make([]Tri, 0, segs*rings*2),
		FaceIDs: make([]TopoID, 0, segs*rings*2),
		Faces: map[TopoID]FaceSurface{
			fid: {
				ID:     fid,
				Kind:   SurfaceCylinder,
				Origin: V3(0, 0, 0),
				Normal: V3(0, 0, 1),
				Radius: radius,
			},
		},
	}
	for r := 0; r <= rings; r++ {
		z := float64(r) * height / float64(rings)
		for s := 0; s < segs; s++ {
			ang := 2 * math.Pi * float64(s) / float64(segs)
			m.Verts = append(m.Verts, V3(radius*math.Cos(ang), radius*math.Sin(ang), z))
		}
	}
	idx := func(r, s int) int { return r*segs + (s % segs) }
	for r := 0; r < rings; r++ {
		for s := 0; s < segs; s++ {
			v00 := idx(r, s)
			v10 := idx(r, s+1)
			v11 := idx(r+1, s+1)
			v01 := idx(r+1, s)
			// 外法向径向朝外：(+theta) x (+Z) = +radial
			m.Tris = append(m.Tris, Tri{v00, v10, v11}, Tri{v00, v11, v01})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}
	return m
}

func buildClosedBoxMesh(w, h, d float64) *Mesh {
	verts := []Vec3{
		V3(0, 0, 0), V3(w, 0, 0), V3(w, h, 0), V3(0, h, 0),
		V3(0, 0, d), V3(w, 0, d), V3(w, h, d), V3(0, h, d),
	}
	tris := []Tri{
		{0, 2, 1}, {0, 3, 2}, // -Z
		{4, 5, 6}, {4, 6, 7}, // +Z
		{0, 1, 5}, {0, 5, 4}, // -Y
		{3, 7, 6}, {3, 6, 2}, // +Y
		{0, 4, 7}, {0, 7, 3}, // -X
		{1, 2, 6}, {1, 6, 5}, // +X
	}
	return &Mesh{Verts: verts, Tris: tris}
}

func assertNoIsolatedVerts(t *testing.T, m *Mesh) {
	t.Helper()
	used := make([]bool, len(m.Verts))
	for _, tri := range m.Tris {
		used[tri[0]] = true
		used[tri[1]] = true
		used[tri[2]] = true
	}
	for i, u := range used {
		if !u {
			t.Fatalf("输出网格存在未被引用的孤立顶点 %d", i)
		}
	}
}

func assertHasChinese(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("期望返回错误，但得到 nil")
	}
	for _, r := range err.Error() {
		if unicode.Is(unicode.Han, r) {
			return
		}
	}
	t.Fatalf("错误信息非简体中文: %q", err.Error())
}

func TestSurfaceBoundary(t *testing.T) {
	t.Run("SingleOpenSheet", func(t *testing.T) {
		m := buildOpenGridMesh(3, 2, 10, 6, "f:l", "f:r")
		loops, length, err := surfaceBoundary(m)
		if err != nil {
			t.Fatalf("surfaceBoundary failed: %v", err)
		}
		if loops != 1 {
			t.Fatalf("loops = %d, want 1", loops)
		}
		if math.Abs(length-32.0) > 1e-9 {
			t.Fatalf("length = %.12f, want 32", length)
		}
	})

	t.Run("OpenTubeTwoLoops", func(t *testing.T) {
		segs := 36
		r := 10.0
		m := buildOpenTubeMesh(r, 25, segs, 4, "tube:side")
		loops, length, err := surfaceBoundary(m)
		if err != nil {
			t.Fatalf("surfaceBoundary failed: %v", err)
		}
		if loops != 2 {
			t.Fatalf("loops = %d, want 2", loops)
		}
		wantLen := 2 * float64(segs) * 2 * r * math.Sin(math.Pi/float64(segs))
		if math.Abs(length-wantLen) > 1e-9 {
			t.Fatalf("length = %.12f, want %.12f", length, wantLen)
		}
	})

	t.Run("MultipleIndependentPatches", func(t *testing.T) {
		p1 := buildOpenGridMesh(2, 2, 10, 5, "p1", "p1")
		p2 := buildOpenGridMesh(2, 2, 4, 6, "p2", "p2").Translate(V3(30, 0, 0))
		combined := p1.Clone()
		combined.Append(p2)

		loops, length, err := surfaceBoundary(combined)
		if err != nil {
			t.Fatalf("多独立片块不应误报: %v", err)
		}
		if loops != 2 {
			t.Fatalf("loops = %d, want 2", loops)
		}
		wantLen := 2*(10+5) + 2*(4+6)
		if math.Abs(length-float64(wantLen)) > 1e-9 {
			t.Fatalf("length = %.12f, want %d", length, wantLen)
		}
	})

	t.Run("ClosedBoxZeroLoops", func(t *testing.T) {
		box := buildClosedBoxMesh(10, 10, 10)
		loops, length, err := surfaceBoundary(box)
		if err != nil {
			t.Fatalf("封闭流形网格不应报错: %v", err)
		}
		if loops != 0 || length != 0 {
			t.Fatalf("got loops=%d length=%v, want 0, 0", loops, length)
		}
	})

	t.Run("InvalidAndNonManifoldCases", func(t *testing.T) {
		cases := []struct {
			name string
			mesh *Mesh
		}{
			{"NilMesh", nil},
			{"EmptyMesh", &Mesh{}},
			{"NaNVertex", &Mesh{
				Verts: []Vec3{V3(math.NaN(), 0, 0), V3(1, 0, 0), V3(0, 1, 0)},
				Tris:  []Tri{{0, 1, 2}},
			}},
			{"OutOfRangeIndex", &Mesh{
				Verts: []Vec3{V3(0, 0, 0), V3(1, 0, 0), V3(0, 1, 0)},
				Tris:  []Tri{{0, 1, 3}},
			}},
			{"DuplicateTriIndex", &Mesh{
				Verts: []Vec3{V3(0, 0, 0), V3(1, 0, 0), V3(0, 1, 0)},
				Tris:  []Tri{{0, 1, 1}},
			}},
			{"CollinearDegenerate", &Mesh{
				Verts: []Vec3{V3(0, 0, 0), V3(1, 0, 0), V3(2, 0, 0)},
				Tris:  []Tri{{0, 1, 2}},
			}},
			{"NonManifoldEdge3Tris", &Mesh{
				Verts: []Vec3{V3(0, 0, 0), V3(1, 0, 0), V3(0, 1, 0), V3(0, -1, 0), V3(0, 0, 1)},
				Tris:  []Tri{{0, 1, 2}, {1, 0, 3}, {0, 1, 4}},
			}},
			{"InconsistentOrientation", &Mesh{
				Verts: []Vec3{V3(0, 0, 0), V3(1, 0, 0), V3(0, 1, 0), V3(1, 1, 0)},
				Tris:  []Tri{{0, 1, 3}, {0, 2, 3}}, // 共边 3->0 方向相同
			}},
			{"BowtiePinchVertex", &Mesh{
				Verts: []Vec3{V3(0, 0, 0), V3(1, 0, 0), V3(0, 1, 0), V3(-1, 0, 0), V3(0, -1, 0)},
				Tris:  []Tri{{0, 1, 2}, {0, 3, 4}},
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := surfaceBoundary(tc.mesh)
				assertHasChinese(t, err)
			})
		}
	})
}

func TestClipSurfaceObliqueOpenTube(t *testing.T) {
	src := buildOpenTubeMesh(10, 40, 48, 8, "tube:wall")
	snapshot := src.Clone()
	srcArea := src.Area()

	origin := V3(0, 0, 20)
	normal := V3(0.3, -0.4, 1.0)

	pos, err := clipSurfaceMesh(src, origin, normal, true)
	if err != nil {
		t.Fatalf("keepPositive=true failed: %v", err)
	}
	neg, err := clipSurfaceMesh(src, origin, normal, false)
	if err != nil {
		t.Fatalf("keepPositive=false failed: %v", err)
	}

	// 源对象不可变性检查
	if !reflect.DeepEqual(src, snapshot) {
		t.Fatal("源片体网格在裁剪后被修改")
	}

	for name, m := range map[string]*Mesh{"pos": pos, "neg": neg} {
		loops, length, err := surfaceBoundary(m)
		if err != nil {
			t.Fatalf("%s surfaceBoundary failed: %v", name, err)
		}
		if loops != 2 {
			t.Fatalf("%s loops = %d, want 2（无盖斜切圆管应保持 2 个开放边界环）", name, loops)
		}
		if length <= 4*math.Pi*10*0.99 {
			t.Fatalf("%s boundary length = %.6f 过小", name, length)
		}
		assertNoIsolatedVerts(t, m)
		if len(m.FaceIDs) != len(m.Tris) {
			t.Fatalf("%s FaceIDs len=%d, tris=%d", name, len(m.FaceIDs), len(m.Tris))
		}
		if _, ok := m.Faces["tube:wall"]; !ok || len(m.Faces) != 1 {
			t.Fatalf("%s Faces metadata not preserved: %+v", name, m.Faces)
		}
		// 保持三角面外法向 winding
		for ti, tri := range m.Tris {
			p0, p1, p2 := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
			n := p1.Sub(p0).Cross(p2.Sub(p0)).Unit()
			c := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
			radial := V3(c.X, c.Y, 0).Unit()
			if n.Dot(radial) <= 0.9 {
				t.Fatalf("%s tri %d winding flipped or distorted: dot=%.6f", name, ti, n.Dot(radial))
			}
		}
	}

	// 互补裁剪面积守恒
	sumArea := pos.Area() + neg.Area()
	if math.Abs(sumArea-srcArea) > 1e-9*srcArea {
		t.Fatalf("面积不守恒: pos(%.9f) + neg(%.9f) = %.9f, src = %.9f", pos.Area(), neg.Area(), sumArea, srcArea)
	}
}

func TestClipSurfacePlaneContainsSharedEdge(t *testing.T) {
	// 2x2 网格，x=5 为共享内边，左右分属不同 FaceID
	src := buildOpenGridMesh(2, 2, 10, 10, "face:left", "face:right")
	snapshot := src.Clone()

	pos, err := clipSurfaceMesh(src, V3(5, 0, 0), V3(1, 0, 0), true)
	if err != nil {
		t.Fatalf("keepPositive=true failed: %v", err)
	}
	neg, err := clipSurfaceMesh(src, V3(5, 0, 0), V3(1, 0, 0), false)
	if err != nil {
		t.Fatalf("keepPositive=false failed: %v", err)
	}
	if !reflect.DeepEqual(src, snapshot) {
		t.Fatal("源对象被修改")
	}

	if math.Abs(pos.Area()-50) > 1e-9 || math.Abs(neg.Area()-50) > 1e-9 {
		t.Fatalf("areas = (%.9f, %.9f), want (50, 50)", pos.Area(), neg.Area())
	}
	for _, m := range []*Mesh{pos, neg} {
		loops, length, err := surfaceBoundary(m)
		if err != nil {
			t.Fatalf("surfaceBoundary failed: %v", err)
		}
		if loops != 1 || math.Abs(length-30) > 1e-9 {
			t.Fatalf("loops=%d length=%.9f, want 1, 30", loops, length)
		}
		assertNoIsolatedVerts(t, m)
		for _, tri := range m.Tris {
			n := m.Verts[tri[1]].Sub(m.Verts[tri[0]]).Cross(m.Verts[tri[2]].Sub(m.Verts[tri[0]])).Unit()
			if n.Z < 0.999999 {
				t.Fatalf("winding 未保持 +Z: %+v", n)
			}
		}
	}
	// 仅保留有效 Faces
	if len(pos.Faces) != 1 || pos.Faces["face:right"].ID != "face:right" {
		t.Fatalf("pos.Faces = %+v, want only face:right", pos.Faces)
	}
	if len(neg.Faces) != 1 || neg.Faces["face:left"].ID != "face:left" {
		t.Fatalf("neg.Faces = %+v, want only face:left", neg.Faces)
	}
}

func TestClipSurfacePlaneContainsVertex(t *testing.T) {
	// 2x2 网格顶点包含中心点 (5, 5, 0)；平面过中心点并斜切各边
	src := buildOpenGridMesh(2, 2, 10, 10, "f1", "f2")
	origin := V3(5, 5, 0)
	normal := V3(1, 2, 0) // 过 (5,5,0)，与水平/垂直边均斜交

	pos, err := clipSurfaceMesh(src, origin, normal, true)
	if err != nil {
		t.Fatalf("keepPositive=true failed: %v", err)
	}
	neg, err := clipSurfaceMesh(src, origin, normal, false)
	if err != nil {
		t.Fatalf("keepPositive=false failed: %v", err)
	}

	for name, m := range map[string]*Mesh{"pos": pos, "neg": neg} {
		loops, _, err := surfaceBoundary(m)
		if err != nil {
			t.Fatalf("%s surfaceBoundary failed: %v", name, err)
		}
		if loops != 1 {
			t.Fatalf("%s loops = %d, want 1", name, loops)
		}
		assertNoIsolatedVerts(t, m)
	}

	if math.Abs(pos.Area()+neg.Area()-src.Area()) > 1e-9 {
		t.Fatalf("面积不守恒: pos=%.9f neg=%.9f src=%.9f", pos.Area(), neg.Area(), src.Area())
	}
	// 中心对称斜切面积应各为 50
	if math.Abs(pos.Area()-50) > 1e-9 || math.Abs(neg.Area()-50) > 1e-9 {
		t.Fatalf("对称斜切面积应各为 50: pos=%.9f neg=%.9f", pos.Area(), neg.Area())
	}
}

func TestClipSurfaceLargeCoordinateTranslation(t *testing.T) {
	offset := V3(1.25e6, -2.5e6, 3.75e6)
	baseTube := buildOpenTubeMesh(12, 30, 36, 6, "tube:shifted")
	shifted := baseTube.Translate(offset)
	snapshot := shifted.Clone()

	origin := V3(0, 0, 15).Add(offset)
	normal := V3(0.25, 0.35, 1.0)

	pos, err := clipSurfaceMesh(shifted, origin, normal, true)
	if err != nil {
		t.Fatalf("大坐标平移裁剪失败 (pos): %v", err)
	}
	neg, err := clipSurfaceMesh(shifted, origin, normal, false)
	if err != nil {
		t.Fatalf("大坐标平移裁剪失败 (neg): %v", err)
	}
	if !reflect.DeepEqual(shifted, snapshot) {
		t.Fatal("大坐标源对象被修改")
	}

	posLoops, posLen, err := surfaceBoundary(pos)
	if err != nil || posLoops != 2 {
		t.Fatalf("pos surfaceBoundary: loops=%d err=%v", posLoops, err)
	}
	negLoops, negLen, err := surfaceBoundary(neg)
	if err != nil || negLoops != 2 {
		t.Fatalf("neg surfaceBoundary: loops=%d err=%v", negLoops, err)
	}
	assertNoIsolatedVerts(t, pos)
	assertNoIsolatedVerts(t, neg)

	// 与未平移基准比较面积与边界长度
	basePos, err := clipSurfaceMesh(baseTube, V3(0, 0, 15), normal, true)
	if err != nil {
		t.Fatalf("基准裁剪失败: %v", err)
	}
	_, basePosLen, _ := surfaceBoundary(basePos)
	if math.Abs(pos.Area()-basePos.Area()) > 1e-6 {
		t.Fatalf("大坐标面积偏差过大: shifted=%.9f base=%.9f", pos.Area(), basePos.Area())
	}
	if math.Abs(posLen-basePosLen) > 1e-6 {
		t.Fatalf("大坐标边界长度偏差过大: shifted=%.9f base=%.9f", posLen, basePosLen)
	}
	if math.Abs(pos.Area()+neg.Area()-shifted.Area()) > 1e-6 {
		t.Fatalf("大坐标互补面积不守恒: %.9f + %.9f != %.9f", pos.Area(), neg.Area(), shifted.Area())
	}
	_ = negLen

	// 大坐标下的平面含共享边情形
	grid := buildOpenGridMesh(2, 2, 10, 10, "g:l", "g:r").Translate(offset)
	gPos, err := clipSurfaceMesh(grid, V3(5, 0, 0).Add(offset), V3(1, 0, 0), true)
	if err != nil {
		t.Fatalf("大坐标同边裁剪失败: %v", err)
	}
	if math.Abs(gPos.Area()-50) > 1e-6 {
		t.Fatalf("大坐标同边面积 = %.9f, want 50", gPos.Area())
	}
}

func TestClipSurfaceMultiPatchAndFaceFiltering(t *testing.T) {
	p1 := buildOpenGridMesh(2, 2, 10, 10, "patch:1", "patch:1")
	p2 := buildOpenGridMesh(2, 2, 10, 10, "patch:2", "patch:2").Translate(V3(20, 0, 0))
	combined := p1.Clone()
	combined.Append(p2)

	// 平面位于两片块之间：仅保留 patch:2
	rightOnly, err := clipSurfaceMesh(combined, V3(15, 0, 0), V3(1, 0, 0), true)
	if err != nil {
		t.Fatalf("片块间裁剪失败: %v", err)
	}
	loops, length, err := surfaceBoundary(rightOnly)
	if err != nil || loops != 1 || math.Abs(length-40) > 1e-9 {
		t.Fatalf("rightOnly boundary: loops=%d len=%.9f err=%v", loops, length, err)
	}
	assertNoIsolatedVerts(t, rightOnly)
	if len(rightOnly.Faces) != 1 || rightOnly.Faces["patch:2"].ID != "patch:2" {
		t.Fatalf("rightOnly.Faces = %+v, want only patch:2", rightOnly.Faces)
	}

	// 平面同时横切两片块
	bothSplit, err := clipSurfaceMesh(combined, V3(0, 5, 0), V3(0, 1, 0), true)
	if err != nil {
		t.Fatalf("双片块同时裁剪失败: %v", err)
	}
	loops, _, err = surfaceBoundary(bothSplit)
	if err != nil || loops != 2 {
		t.Fatalf("bothSplit boundary: loops=%d err=%v", loops, err)
	}
	if len(bothSplit.Faces) != 2 {
		t.Fatalf("bothSplit.Faces len = %d, want 2", len(bothSplit.Faces))
	}
	if math.Abs(bothSplit.Area()-100) > 1e-9 {
		t.Fatalf("bothSplit.Area() = %.9f, want 100", bothSplit.Area())
	}
}

func TestClipSurfaceRejections(t *testing.T) {
	sheet := buildOpenGridMesh(2, 2, 10, 10, "f1", "f2")
	box := buildClosedBoxMesh(10, 10, 10)
	mixed := box.Clone()
	mixed.Append(sheet.Translate(V3(30, 0, 0)))

	mismatchedFaceIDs := sheet.Clone()
	mismatchedFaceIDs.FaceIDs = mismatchedFaceIDs.FaceIDs[:1]

	cases := []struct {
		name         string
		mesh         *Mesh
		origin       Vec3
		normal       Vec3
		keepPositive bool
	}{
		{"NilMesh", nil, V3(5, 0, 0), V3(1, 0, 0), true},
		{"EmptyMesh", &Mesh{}, V3(5, 0, 0), V3(1, 0, 0), true},
		{"MismatchedFaceIDs", mismatchedFaceIDs, V3(5, 0, 0), V3(1, 0, 0), true},
		{"ClosedSolid", box, V3(5, 0, 0), V3(1, 0, 0), true},
		{"MixedClosedAndOpen", mixed, V3(5, 0, 0), V3(1, 0, 0), true},
		{"NaNOrigin", sheet, V3(math.NaN(), 0, 0), V3(1, 0, 0), true},
		{"InfNormal", sheet, V3(5, 0, 0), V3(math.Inf(1), 0, 0), true},
		{"ZeroNormal", sheet, V3(5, 0, 0), V3(0, 0, 0), true},
		{"NoSplitAllKept", sheet, V3(-1, 0, 0), V3(1, 0, 0), true},
		{"NoSplitAllDiscarded", sheet, V3(11, 0, 0), V3(1, 0, 0), true},
		{"NoSplitTangentBoundaryEdge", sheet, V3(0, 0, 0), V3(1, 0, 0), true},
		{"CoplanarAmbiguity", sheet, V3(5, 5, 0), V3(0, 0, 1), true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := clipSurfaceMesh(tc.mesh, tc.origin, tc.normal, tc.keepPositive)
			if out != nil {
				t.Fatalf("错误情形应返回 nil 网格，got %+v", out)
			}
			assertHasChinese(t, err)
		})
	}
}
