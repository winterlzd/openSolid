package cad

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func reducerPolyToSketch(poly []Vec2) *Sketch {
	ents := make([]*Entity, len(poly))
	for i := range poly {
		j := (i + 1) % len(poly)
		ents[i] = &Entity{
			ID:   fmt.Sprintf("rw_%d", i),
			Kind: EntityLine,
			Pts:  []Vec2{poly[i], poly[j]},
		}
	}
	return sketchOnXY(ents...)
}

// pappusRevolveVolume 返回 X>0 简单 CCW 多边形绕 Y 轴旋转 360° 所得旋转体的精确解析体积。
func pappusRevolveVolume(poly []Vec2) float64 {
	var sum float64
	for i := range poly {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		sum += (a.X + b.X) * a.Cross(b)
	}
	return (math.Pi / 3.0) * sum
}

func assertReducerPolyEqual(t *testing.T, got, want []Vec2, tol float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("顶点数不一致: got %d, want %d\ngot=%v\nwant=%v", len(got), len(want), got, want)
	}
	for i := range got {
		if got[i].Dist(want[i]) > tol {
			t.Fatalf("第 %d 个顶点偏差过大: got=%+v, want=%+v, dist=%g", i, got[i], want[i], got[i].Dist(want[i]))
		}
	}
}

func TestReducerWallCylinderAnalyticalVolume(t *testing.T) {
	const (
		r = 20.0
		h = 50.0
		w = 3.0
	)
	poly, err := reducerWall([]float64{0, h}, []float64{r, r}, w, false, false)
	if err != nil {
		t.Fatalf("reducerWall 失败: %v", err)
	}
	if len(poly) != 4 {
		t.Fatalf("圆柱壁面顶点数 = %d, want 4", len(poly))
	}
	wantArea := w * h
	if gotArea := SignedArea(poly); math.Abs(gotArea-wantArea) > 1e-9 {
		t.Fatalf("有向面积 = %.9f, want %.9f (CCW)", gotArea, wantArea)
	}

	wantVol := math.Pi * ((r+w)*(r+w) - r*r) * h
	if gotPappus := pappusRevolveVolume(poly); math.Abs(gotPappus-wantVol) > 1e-6 {
		t.Fatalf("解析旋转体积 = %.6f, want %.6f", gotPappus, wantVol)
	}

	// 共线多站圆柱应简化为完全一致的 4 顶点轮廓。
	polyCollinear, err := reducerWall([]float64{0, 12, 37, h}, []float64{r, r, r, r}, w, false, false)
	if err != nil {
		t.Fatalf("共线圆柱失败: %v", err)
	}
	assertReducerPolyEqual(t, polyCollinear, poly, 1e-11)

	sk := reducerPolyToSketch(poly)
	if _, err := exactProfileParams(sk); err != nil {
		t.Fatalf("exactProfileParams 验证失败: %v", err)
	}
	m, err := RevolveSketch(sk, RevolveOptions{AngleDeg: 360, Axis: "y"})
	if err != nil {
		t.Fatalf("RevolveSketch 失败: %v", err)
	}
	if d := m.Diagnose(); d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("旋转网格诊断失败: %+v", d)
	}
	if relErr := math.Abs(m.Volume()-wantVol) / wantVol; relErr > 0.01 {
		t.Fatalf("旋转网格体积 = %.3f, 解析体积 = %.3f, 相对误差 = %.4f", m.Volume(), wantVol, relErr)
	}
}

func TestReducerWallReverseAndMidplane(t *testing.T) {
	z := []float64{0, 20, 50, 70}
	r := []float64{25, 25, 15, 15}
	w := 4.0

	polyOut, err := reducerWall(z, r, w, false, false)
	if err != nil {
		t.Fatalf("外偏置失败: %v", err)
	}
	polyIn, err := reducerWall(z, r, w, true, false)
	if err != nil {
		t.Fatalf("反向内偏置失败: %v", err)
	}
	polyMid, err := reducerWall(z, r, w, false, true)
	if err != nil {
		t.Fatalf("中面偏置失败: %v", err)
	}
	polyMidRev, err := reducerWall(z, r, w, true, true)
	if err != nil {
		t.Fatalf("中面+reverse 偏置失败: %v", err)
	}
	assertReducerPolyEqual(t, polyMid, polyMidRev, 1e-12)

	// 检查半径包络关系：reverse 内侧半径最小、外侧贴合母线；outward 内侧贴合母线、外侧最大；midplane 居中。
	minMaxX := func(p []Vec2) (float64, float64) {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, v := range p {
			if v.X < lo {
				lo = v.X
			}
			if v.X > hi {
				hi = v.X
			}
		}
		return lo, hi
	}
	inLo, inHi := minMaxX(polyIn)
	midLo, midHi := minMaxX(polyMid)
	outLo, outHi := minMaxX(polyOut)

	if math.Abs(inLo-(15-w)) > 1e-9 || math.Abs(inHi-25) > 1e-9 {
		t.Fatalf("反向内偏置半径范围 = [%.6f, %.6f], want [%.6f, %.6f]", inLo, inHi, 15-w, 25.0)
	}
	if math.Abs(midLo-(15-w/2)) > 1e-9 || math.Abs(midHi-(25+w/2)) > 1e-9 {
		t.Fatalf("中面偏置半径范围 = [%.6f, %.6f], want [%.6f, %.6f]", midLo, midHi, 15-w/2, 25+w/2)
	}
	if math.Abs(outLo-15) > 1e-9 || math.Abs(outHi-(25+w)) > 1e-9 {
		t.Fatalf("外偏置半径范围 = [%.6f, %.6f], want [%.6f, %.6f]", outLo, outHi, 15.0, 25+w)
	}

	// 三种模式的圆柱段旋转体积检查：outward > midplane > reverse。
	vIn := pappusRevolveVolume(polyIn)
	vMid := pappusRevolveVolume(polyMid)
	vOut := pappusRevolveVolume(polyOut)
	if !(vIn > 0 && vIn < vMid && vMid < vOut) {
		t.Fatalf("三种偏置模式体积单调性异常: reverse=%.2f, midplane=%.2f, outward=%.2f", vIn, vMid, vOut)
	}

	for name, poly := range map[string][]Vec2{
		"outward":  polyOut,
		"reverse":  polyIn,
		"midplane": polyMid,
	} {
		if SignedArea(poly) <= 0 {
			t.Fatalf("%s 模式轮廓非 CCW", name)
		}
		m, err := RevolveSketch(reducerPolyToSketch(poly), RevolveOptions{AngleDeg: 360, Axis: "y"})
		if err != nil {
			t.Fatalf("%s 模式 RevolveSketch 失败: %v", name, err)
		}
		if d := m.Diagnose(); d.OpenEdges != 0 || d.Inverted {
			t.Fatalf("%s 模式旋转网格未闭合或法向翻转: %+v", name, d)
		}
	}
}

func TestReducerWallTrueNormalThicknessAndEndCaps(t *testing.T) {
	z := []float64{0, 15, 35, 55}
	r := []float64{12, 27, 17, 22} // 45° 扩张 + 斜率收缩 + 斜率扩张
	w := 3.0

	for _, mode := range []struct {
		name     string
		reverse  bool
		midplane bool
	}{
		{"outward", false, false},
		{"reverse", true, false},
		{"midplane", false, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			poly, err := reducerWall(z, r, w, mode.reverse, mode.midplane)
			if err != nil {
				t.Fatalf("reducerWall 失败: %v", err)
			}
			m := len(z)
			if len(poly) != 2*m {
				t.Fatalf("顶点数 = %d, want %d", len(poly), 2*m)
			}
			outer := poly[:m]
			inner := make([]Vec2, m)
			for i := 0; i < m; i++ {
				inner[i] = poly[2*m-1-i]
			}

			for k := 0; k < m-1; k++ {
				p0 := V2(r[k], z[k])
				p1 := V2(r[k+1], z[k+1])
				tk := p1.Sub(p0).Unit()
				nk := V2(tk.Y, -tk.X)

				// 偏置段应与母线段严格平行。
				outDir := outer[k+1].Sub(outer[k]).Unit()
				inDir := inner[k+1].Sub(inner[k]).Unit()
				if math.Abs(outDir.Cross(tk)) > 1e-11 || outDir.Dot(tk) < 1-1e-11 {
					t.Fatalf("外侧第 %d 段与母线不平行: cross=%g, dot=%g", k+1, outDir.Cross(tk), outDir.Dot(tk))
				}
				if math.Abs(inDir.Cross(tk)) > 1e-11 || inDir.Dot(tk) < 1-1e-11 {
					t.Fatalf("内侧第 %d 段与母线不平行: cross=%g, dot=%g", k+1, inDir.Cross(tk), inDir.Dot(tk))
				}

				// 验证斜面真实法向厚度恒等于 w。
				d0 := outer[k].Sub(inner[k]).Dot(nk)
				d1 := outer[k+1].Sub(inner[k+1]).Dot(nk)
				if math.Abs(d0-w) > 1e-10 || math.Abs(d1-w) > 1e-10 {
					t.Fatalf("第 %d 段真实法向厚度错误: d0=%.12f, d1=%.12f, want=%.12f", k+1, d0, d1, w)
				}
			}

			// 验证两端开放端沿端段法向封口，长度严格等于 w。
			tStart := V2(r[1]-r[0], z[1]-z[0]).Unit()
			nStart := V2(tStart.Y, -tStart.X)
			capStart := outer[0].Sub(inner[0])
			if capStart.Dist(nStart.Scale(w)) > 1e-10 {
				t.Fatalf("起始端封口向量 = %+v, want %+v", capStart, nStart.Scale(w))
			}

			tEnd := V2(r[m-1]-r[m-2], z[m-1]-z[m-2]).Unit()
			nEnd := V2(tEnd.Y, -tEnd.X)
			capEnd := outer[m-1].Sub(inner[m-1])
			if capEnd.Dist(nEnd.Scale(w)) > 1e-10 {
				t.Fatalf("终止端封口向量 = %+v, want %+v", capEnd, nEnd.Scale(w))
			}
		})
	}
}

func TestReducerWallTooThickAndInvalidInputs(t *testing.T) {
	// 短段塌陷临界厚度：两处 45° 拐角向内偏置使长度 1 的直段缩短 2*t*tan(22.5°)。
	collapseThick := 1.0 / (2.0 * math.Tan(math.Pi/8.0))

	cases := []struct {
		name     string
		z        []float64
		r        []float64
		t        float64
		reverse  bool
		midplane bool
		wantSub  string
	}{
		{
			name:    "内偏置穿透旋转轴_刚好到零",
			z:       []float64{0, 20},
			r:       []float64{5, 5},
			t:       5,
			reverse: true,
			wantSub: "穿透旋转轴",
		},
		{
			name:    "内偏置穿透旋转轴_负半径",
			z:       []float64{0, 10},
			r:       []float64{5, 15},
			t:       8,
			reverse: true,
			wantSub: "穿透旋转轴",
		},
		{
			name:     "中面偏置过厚穿透旋转轴",
			z:        []float64{0, 20},
			r:        []float64{5, 5},
			t:        10,
			midplane: true,
			wantSub:  "穿透旋转轴",
		},
		{
			name:    "短段塌陷",
			z:       []float64{0, 10, 11, 21},
			r:       []float64{10, 20, 20, 10},
			t:       collapseThick,
			reverse: true,
			wantSub: "塌陷",
		},
		{
			name:    "壁厚过大导致段折返",
			z:       []float64{0, 10, 11, 21},
			r:       []float64{10, 20, 20, 10},
			t:       4.0,
			reverse: true,
			wantSub: "折返",
		},
		{
			name:    "深窄凹槽外偏置自交或折返",
			z:       []float64{0, 10, 11, 13, 14, 24},
			r:       []float64{30, 30, 15, 15, 30, 30},
			t:       4.0,
			reverse: false,
			wantSub: "壁厚过大",
		},
		{
			name:    "NaN半径",
			z:       []float64{0, 10},
			r:       []float64{10, math.NaN()},
			t:       1,
			wantSub: "非有限",
		},
		{
			name:    "Inf壁厚",
			z:       []float64{0, 10},
			r:       []float64{10, 10},
			t:       math.Inf(1),
			wantSub: "壁厚",
		},
		{
			name:    "负半径输入",
			z:       []float64{0, 10},
			r:       []float64{10, -2},
			t:       1,
			wantSub: "半径必须大于 0",
		},
		{
			name:    "Z轴折返",
			z:       []float64{0, 15, 10},
			r:       []float64{10, 15, 12},
			t:       1,
			wantSub: "折返",
		},
		{
			name:    "Z轴重合",
			z:       []float64{0, 10, 10},
			r:       []float64{10, 15, 12},
			t:       1,
			wantSub: "重合",
		},
		{
			name:    "截面数不足",
			z:       []float64{0},
			r:       []float64{10},
			t:       1,
			wantSub: "截面数量",
		},
		{
			name:    "截面数超限",
			z:       make([]float64, 17),
			r:       make([]float64, 17),
			t:       1,
			wantSub: "截面数量",
		},
		{
			name:    "长度不匹配",
			z:       []float64{0, 10, 20},
			r:       []float64{10, 10},
			t:       1,
			wantSub: "不一致",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			poly, err := reducerWall(tc.z, tc.r, tc.t, tc.reverse, tc.midplane)
			if err == nil {
				t.Fatalf("期望返回错误，但成功得到 %d 个顶点: %v", len(poly), poly)
			}
			if tc.wantSub != "" && !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("错误诊断 = %q, 期望包含 %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestReducerWallReversedOrderCollinearAndScale(t *testing.T) {
	// 1. 截面倒序与正序生成一致轮廓，且不修改调用方切片。
	zAsc := []float64{0, 20, 50, 80}
	rAsc := []float64{28, 28, 18, 12}
	zDesc := []float64{80, 50, 20, 0}
	rDesc := []float64{12, 18, 28, 28}

	pAsc, err := reducerWall(zAsc, rAsc, 2.5, false, true)
	if err != nil {
		t.Fatalf("正序失败: %v", err)
	}
	pDesc, err := reducerWall(zDesc, rDesc, 2.5, false, true)
	if err != nil {
		t.Fatalf("倒序失败: %v", err)
	}
	assertReducerPolyEqual(t, pDesc, pAsc, 1e-11)
	if zDesc[0] != 80 || rDesc[0] != 12 {
		t.Fatalf("输入切片被意外修改: zDesc=%v, rDesc=%v", zDesc, rDesc)
	}

	// 2. 斜面共线多站简化。
	pSlopeCollinear, err := reducerWall([]float64{0, 10, 20, 40}, []float64{30, 25, 20, 10}, 2.0, false, false)
	if err != nil {
		t.Fatalf("斜面共线失败: %v", err)
	}
	if len(pSlopeCollinear) != 4 {
		t.Fatalf("斜面共线简化后顶点数 = %d, want 4", len(pSlopeCollinear))
	}

	// 3. 长直细壁管尺度测试（高纵横比 200000:1）。
	pLong, err := reducerWall([]float64{0, 1e5}, []float64{10, 10}, 0.5, false, false)
	if err != nil {
		t.Fatalf("长直细壁管失败: %v", err)
	}
	if math.Abs(SignedArea(pLong)-0.5*1e5) > 1e-5 {
		t.Fatalf("长直细壁管面积异常: %.6f", SignedArea(pLong))
	}

	// 4. 微尺度测试（1e-3 mm 级）。
	pMicro, err := reducerWall([]float64{0, 1e-3}, []float64{5e-4, 3e-4}, 5e-5, false, true)
	if err != nil {
		t.Fatalf("微尺度变径管失败: %v", err)
	}
	if SignedArea(pMicro) <= 0 {
		t.Fatalf("微尺度轮廓非 CCW")
	}

	// 5. 大 Z 坐标平移测试（验证去中心化精度）。
	const shift = 1e6
	pBase, err := reducerWall([]float64{0, 20, 50}, []float64{20, 20, 12}, 2.0, false, false)
	if err != nil {
		t.Fatalf("基准失败: %v", err)
	}
	pShift, err := reducerWall([]float64{shift, shift + 20, shift + 50}, []float64{20, 20, 12}, 2.0, false, false)
	if err != nil {
		t.Fatalf("大坐标平移失败: %v", err)
	}
	wantShift := make([]Vec2, len(pBase))
	for i, v := range pBase {
		wantShift[i] = V2(v.X, v.Y+shift)
	}
	assertReducerPolyEqual(t, pShift, wantShift, 1e-8)
}

func TestReducerWallRuledReducerAndRevolveWatertight(t *testing.T) {
	// 6 截面工业变径管（入口直段 -> 收缩段 -> 喉部直段 -> 扩张段 -> 出口直段）。
	z := []float64{0, 15, 40, 55, 80, 100}
	r := []float64{30, 30, 18, 18, 24, 24}

	for _, tc := range []struct {
		name     string
		reverse  bool
		midplane bool
	}{
		{"outward", false, false},
		{"reverse", true, false},
		{"midplane", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			poly, err := reducerWall(z, r, 2.5, tc.reverse, tc.midplane)
			if err != nil {
				t.Fatalf("reducerWall(%s) 失败: %v", tc.name, err)
			}
			sk := reducerPolyToSketch(poly)
			if _, err := exactProfileParams(sk); err != nil {
				t.Fatalf("exactProfileParams(%s) 失败: %v", tc.name, err)
			}
			m, err := RevolveSketch(sk, RevolveOptions{AngleDeg: 360, Axis: "y"})
			if err != nil {
				t.Fatalf("RevolveSketch(%s) 失败: %v", tc.name, err)
			}
			d := m.Diagnose()
			if d.OpenEdges != 0 || d.Inverted || d.Triangles == 0 {
				t.Fatalf("旋转网格(%s)诊断异常: %+v", tc.name, d)
			}
			wantVol := pappusRevolveVolume(poly)
			if relErr := math.Abs(m.Volume()-wantVol) / wantVol; relErr > 0.01 {
				t.Fatalf("旋转网格(%s)体积偏差过大: mesh=%.2f, pappus=%.2f, relErr=%.4f", tc.name, m.Volume(), wantVol, relErr)
			}
		})
	}

	// 16 截面（上限边界）多斜率波纹变径管旋转闭合验证。
	z16 := make([]float64, 16)
	r16 := make([]float64, 16)
	for i := 0; i < 16; i++ {
		z16[i] = float64(i) * 10.0
		r16[i] = 22.0 + 4.0*math.Sin(float64(i)*0.7)
	}
	poly16, err := reducerWall(z16, r16, 1.5, false, true)
	if err != nil {
		t.Fatalf("16 截面变径管失败: %v", err)
	}
	m16, err := RevolveSketch(reducerPolyToSketch(poly16), RevolveOptions{AngleDeg: 360, Axis: "y"})
	if err != nil {
		t.Fatalf("16 截面旋转失败: %v", err)
	}
	if d := m16.Diagnose(); d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("16 截面旋转网格未闭合: %+v", d)
	}
}

func TestReducerWallValidateLoopSelfIntersection(t *testing.T) {
	// 正有向面积但存在非邻接边交叉的 8 字形轮廓，验证自交检测兜底有效。
	selfCross := []Vec2{
		V2(10, 0),
		V2(20, 0),
		V2(20, 12),
		V2(12, 6),
		V2(12, 10),
		V2(18, 6),
		V2(10, 12),
	}
	err := validateReducerLoop(selfCross, 20, 2)
	if err == nil || !strings.Contains(err.Error(), "自交") {
		t.Fatalf("validateReducerLoop 期望检出自交，got err=%v", err)
	}
}
