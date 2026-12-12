package cad

import (
	"math"
	"math/rand"
	"testing"
)

func makeCirclePolyline(n int, radius, phase float64, ccw bool) []Vec2 {
	pts := make([]Vec2, n)
	dir := 1.0
	if !ccw {
		dir = -1.0
	}
	for i := 0; i < n; i++ {
		ang := phase + dir*2*math.Pi*float64(i)/float64(n)
		pts[i] = Vec2{radius * math.Cos(ang), radius * math.Sin(ang)}
	}
	return pts
}

func offsetPolyline(pts []Vec2, d Vec2) []Vec2 {
	out := make([]Vec2, len(pts))
	for i, p := range pts {
		out[i] = p.Add(d)
	}
	return out
}

func scalePolyline(pts []Vec2, s float64) []Vec2 {
	out := make([]Vec2, len(pts))
	for i, p := range pts {
		out[i] = p.Scale(s)
	}
	return out
}

func TestRuledStripValidTransformations(t *testing.T) {
	t.Run("开放折线平移与弯曲", func(t *testing.T) {
		a := []Vec2{{0, 0}, {1, 0}, {2, 0}, {3, 0}} // 允许相邻边共线同向
		b := []Vec2{{5, 2}, {6, 2.4}, {7, 3.2}, {8, 4.5}}
		if err := validateRuledStrip(a, b, false); err != nil {
			t.Fatalf("期望合法直纹放样通过，实际报错：%v", err)
		}
	})

	t.Run("闭合矩形细分边共线同向与平移", func(t *testing.T) {
		a := []Vec2{
			{0, 0}, {1, 0}, {2, 0},
			{2, 1}, {2, 2},
			{1, 2}, {0, 2},
			{0, 1},
		}
		b := offsetPolyline(scalePolyline(a, 1.5), Vec2{10, -4})
		if err := validateRuledStrip(a, b, true); err != nil {
			t.Fatalf("期望共线同向细分矩形通过，实际报错：%v", err)
		}
	})

	t.Run("两个同心圆", func(t *testing.T) {
		a := makeCirclePolyline(64, 10, 0, true)
		b := makeCirclePolyline(64, 2, 0, true)
		if err := validateRuledStrip(a, b, true); err != nil {
			t.Fatalf("期望同心圆通过，实际报错：%v", err)
		}
	})

	t.Run("上限2048顶点同心圆", func(t *testing.T) {
		a := makeCirclePolyline(ruledMaxVertices, 100, 0, true)
		b := makeCirclePolyline(ruledMaxVertices, 50, 0.05, true)
		if err := validateRuledStrip(a, b, true); err != nil {
			t.Fatalf("期望 2048 顶点同心圆通过，实际报错：%v", err)
		}
	})

	t.Run("小于180度的扭转", func(t *testing.T) {
		a := makeCirclePolyline(4, 5, 0, true)
		b := makeCirclePolyline(4, 5, math.Pi*0.75, true) // 135°
		if err := validateRuledStrip(a, b, true); err != nil {
			t.Fatalf("期望 135° 扭转正方形通过，实际报错：%v", err)
		}
	})
}

func TestRuledStripTwist180(t *testing.T) {
	t.Run("正方形180度扭转", func(t *testing.T) {
		a := makeCirclePolyline(4, 5, 0, true)
		b := makeCirclePolyline(4, 5, math.Pi, true)
		if err := validateRuledStrip(a, b, true); err == nil {
			t.Fatal("期望 180° 扭转正方形被拒绝，实际通过")
		}
	})

	t.Run("圆环180度扭转", func(t *testing.T) {
		a := makeCirclePolyline(32, 10, 0, true)
		b := makeCirclePolyline(32, 8, math.Pi, true)
		if err := validateRuledStrip(a, b, true); err == nil {
			t.Fatal("期望 180° 扭转圆被拒绝，实际通过")
		}
	})

	t.Run("反向绕序同心圆", func(t *testing.T) {
		a := makeCirclePolyline(24, 10, 0, true)
		b := makeCirclePolyline(24, 5, 0, false)
		if err := validateRuledStrip(a, b, true); err == nil {
			t.Fatal("期望反向绕序同心圆被拒绝，实际通过")
		}
	})

	t.Run("开放U形180度翻转交叉", func(t *testing.T) {
		a := []Vec2{{-2, 2}, {-1, 0}, {1, 0}, {2, 2}}
		b := []Vec2{{2, -2}, {1, 0}, {-1, 0}, {-2, -2}}
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望开放 U 形 180° 翻转被拒绝，实际通过")
		}
	})
}

func TestRuledStripTransientIntersection(t *testing.T) {
	// 构造解析短瞬间交叉：
	// 边0: P=(0,0) -> Q(t)=(1, 2t-1)
	// 边3: S(t)=(t, d-0.5) -> R(t)=(t, d)
	// (Q(t)-P(t)) × (R(t)-P(t)) = -2(t-0.25)^2 + (d + 0.125)
	// 当 d = -0.125 + 2e-12 时，仅在 t ∈ (0.25 - 1e-6, 0.25 + 1e-6) 内相交，常规固定步长采样极易漏检。
	build := func(d float64) ([]Vec2, []Vec2) {
		a := []Vec2{
			{0, 0},
			{1, -1},
			{2, -2},
			{0, d - 0.5},
			{0, d},
		}
		b := []Vec2{
			{0, 0},
			{1, 1},
			{2, -2},
			{1, d - 0.5},
			{1, d},
		}
		return a, b
	}

	t.Run("短瞬间穿越交叉", func(t *testing.T) {
		a, b := build(-0.125 + 2e-12)
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望短瞬间交叉被检出并拒绝，实际通过")
		}
	})

	t.Run("单点擦碰接触", func(t *testing.T) {
		a, b := build(-0.125)
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望单点擦碰被检出并拒绝，实际通过")
		}
	})

	t.Run("安全间隙不误报", func(t *testing.T) {
		a, b := build(-0.125 - 1e-4)
		if err := validateRuledStrip(a, b, false); err != nil {
			t.Fatalf("期望安全间隙通过，实际报错：%v", err)
		}
	})
}

func TestRuledStripEndpointTouchAndFoldBack(t *testing.T) {
	t.Run("开放折线首尾端点在t=0接触", func(t *testing.T) {
		a := []Vec2{{0, 0}, {1, 0}, {1, 1}, {0, 0}}
		b := []Vec2{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望首尾端点接触被拒绝，实际通过")
		}
	})

	t.Run("非邻接端点在t=0.5瞬间接触", func(t *testing.T) {
		a := []Vec2{{0, 1}, {0, 0}, {2, 0}, {1, 1}}
		b := []Vec2{{1, 1}, {0, 0}, {2, 0}, {0, 1}}
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望非邻接端点在 t=0.5 接触被拒绝，实际通过")
		}
	})

	t.Run("非邻接端点在容差内擦过", func(t *testing.T) {
		a := []Vec2{{0, 1}, {0, 0}, {2, 0}, {1, 1 + 1e-11}}
		b := []Vec2{{1, 1}, {0, 0}, {2, 0}, {0, 1 + 1e-11}}
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望容差内端点擦过被拒绝，实际通过")
		}
	})

	t.Run("邻接边在t=0.5回折重叠", func(t *testing.T) {
		a := []Vec2{{0, 0}, {1, 0}, {0, 1}}
		b := []Vec2{{0, 0}, {1, 0}, {0, -1}}
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望邻接边在 t=0.5 回折重叠被拒绝，实际通过")
		}
	})

	t.Run("边在t=0.5退化为零长度", func(t *testing.T) {
		a := []Vec2{{0, 0}, {1, 0}, {2, 1}}
		b := []Vec2{{1, 0}, {0, 0}, {2, 1}}
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望边在 t=0.5 退化被拒绝，实际通过")
		}
	})

	t.Run("共线非邻接边在t=0.5滑过重叠", func(t *testing.T) {
		a := []Vec2{{0, 0}, {1, 0}, {1.5, 2}, {2, 0}, {3, 0}}
		b := []Vec2{{2, 0}, {3, 0}, {1.5, 2}, {0, 0}, {1, 0}}
		if err := validateRuledStrip(a, b, false); err == nil {
			t.Fatal("期望共线非邻接边滑过重叠被拒绝，实际通过")
		}
	})
}

func TestRuledStripNumericalRobustness(t *testing.T) {
	baseA := makeCirclePolyline(16, 1.0, 0, true)
	baseB := makeCirclePolyline(16, 1.5, 0.1, true)

	t.Run("大坐标整体平移", func(t *testing.T) {
		off := Vec2{1e9, -1e9}
		if err := validateRuledStrip(offsetPolyline(baseA, off), offsetPolyline(baseB, off), true); err != nil {
			t.Fatalf("期望大坐标平移后合法截面通过，实际报错：%v", err)
		}
	})

	t.Run("两截面间超大平移", func(t *testing.T) {
		if err := validateRuledStrip(baseA, offsetPolyline(baseB, Vec2{1e9, 1e9}), true); err != nil {
			t.Fatalf("期望两截面间大平移通过，实际报错：%v", err)
		}
	})

	t.Run("极小尺寸", func(t *testing.T) {
		if err := validateRuledStrip(scalePolyline(baseA, 1e-9), scalePolyline(baseB, 1e-9), true); err != nil {
			t.Fatalf("期望极小尺寸合法截面通过，实际报错：%v", err)
		}
		if err := validateRuledStrip(scalePolyline(baseA, 1e-310), scalePolyline(baseB, 1e-310), true); err != nil {
			t.Fatalf("期望次正规极小尺寸合法截面通过，实际报错：%v", err)
		}
		badB := makeCirclePolyline(16, 1.0, math.Pi, true)
		if err := validateRuledStrip(scalePolyline(baseA, 1e-9), scalePolyline(badB, 1e-9), true); err == nil {
			t.Fatal("期望极小尺寸 180° 扭转被拒绝，实际通过")
		}
	})

	t.Run("极大尺寸", func(t *testing.T) {
		if err := validateRuledStrip(scalePolyline(baseA, 1e9), scalePolyline(baseB, 1e9), true); err != nil {
			t.Fatalf("期望极大尺寸合法截面通过，实际报错：%v", err)
		}
		badB := makeCirclePolyline(16, 1.0, math.Pi, true)
		if err := validateRuledStrip(scalePolyline(baseA, 1e9), scalePolyline(badB, 1e9), true); err == nil {
			t.Fatal("期望极大尺寸 180° 扭转被拒绝，实际通过")
		}
	})

	t.Run("非法输入校验", func(t *testing.T) {
		cases := []struct {
			name   string
			a, b   []Vec2
			closed bool
		}{
			{"长度不一致", baseA[:4], baseB[:5], true},
			{"闭合少于3点", baseA[:2], baseB[:2], true},
			{"开放少于2点", baseA[:1], baseB[:1], false},
			{"超过2048上限", makeCirclePolyline(2049, 1, 0, true), makeCirclePolyline(2049, 2, 0, true), true},
			{"含NaN", []Vec2{{math.NaN(), 0}, {1, 0}}, []Vec2{{0, 1}, {1, 1}}, false},
			{"含Inf", []Vec2{{0, 0}, {1, 0}}, []Vec2{{0, math.Inf(1)}, {1, 1}}, false},
			{"全部重合单点", []Vec2{{3, 4}, {3, 4}, {3, 4}}, []Vec2{{3, 4}, {3, 4}, {3, 4}}, true},
		}
		for _, tc := range cases {
			if err := validateRuledStrip(tc.a, tc.b, tc.closed); err == nil {
				t.Errorf("%s：期望返回错误，实际通过", tc.name)
			}
		}
	})
}

// denseSampleRuledInvalid 作为弱验证对照：在固定密集 t 网格上检测退化、回折和非邻接相交。
func denseSampleRuledInvalid(a, b []Vec2, closed bool, steps int) bool {
	n := len(a)
	m := n - 1
	if closed {
		m = n
	}
	pts := make([]Vec2, n)
	const eps = 1e-7
	for s := 0; s <= steps; s++ {
		t := float64(s) / float64(steps)
		for i := 0; i < n; i++ {
			pts[i] = Vec2{a[i].X + t*(b[i].X-a[i].X), a[i].Y + t*(b[i].Y-a[i].Y)}
		}
		// 退化边
		for i := 0; i < m; i++ {
			j := (i + 1) % n
			if pts[j].Sub(pts[i]).Len() <= eps {
				return true
			}
		}
		// 邻接回折
		adjCount := m - 1
		if closed {
			adjCount = m
		}
		for i := 0; i < adjCount; i++ {
			u := i
			v := (i + 1) % n
			w := (i + 2) % n
			d1 := pts[v].Sub(pts[u])
			d2 := pts[w].Sub(pts[v])
			if d1.Dot(d2) < 0 && math.Abs(d1.Cross(d2)) <= eps*d1.Len()*d2.Len() {
				return true
			}
		}
		// 非邻接相交
		for i := 0; i < m; i++ {
			p, q := pts[i], pts[(i+1)%n]
			for j := i + 1; j < m; j++ {
				if ruledEdgesAdjacent(i, j, m, closed) {
					continue
				}
				r, sPt := pts[j], pts[(j+1)%n]
				if ruledSegSegDistSq(p, q, r, sPt) <= eps*eps {
					return true
				}
			}
		}
	}
	return false
}

func TestRuledStripRandomVsDenseSampling(t *testing.T) {
	rng := rand.New(rand.NewSource(20261212))
	const trials = 160
	const denseSteps = 500

	passCount := 0
	failCount := 0
	for trial := 0; trial < trials; trial++ {
		closed := trial%2 == 0
		n := 4 + rng.Intn(5)
		a := make([]Vec2, n)
		b := make([]Vec2, n)
		if trial%4 < 2 {
			// 星形/扰动圆：既有合法样本也有轻微扭转或自交样本
			rA := 2.0 + rng.Float64()*3.0
			rB := 2.0 + rng.Float64()*3.0
			phaseB := (rng.Float64()*2 - 1) * 1.4
			for i := 0; i < n; i++ {
				ang := 2 * math.Pi * float64(i) / float64(n)
				ra := rA * (0.7 + 0.6*rng.Float64())
				rb := rB * (0.7 + 0.6*rng.Float64())
				a[i] = Vec2{ra * math.Cos(ang), ra * math.Sin(ang)}
				b[i] = Vec2{rb * math.Cos(ang+phaseB), rb * math.Sin(ang+phaseB)}
			}
		} else {
			// 完全随机小样本
			for i := 0; i < n; i++ {
				a[i] = Vec2{rng.Float64()*10 - 5, rng.Float64()*10 - 5}
				b[i] = Vec2{rng.Float64()*10 - 5, rng.Float64()*10 - 5}
			}
		}

		err := validateRuledStrip(a, b, closed)
		denseBad := denseSampleRuledInvalid(a, b, closed, denseSteps)

		if err == nil {
			passCount++
			if denseBad {
				t.Fatalf("随机样本 %d (closed=%v, n=%d)：连续保护通过但密集采样检测到非法状态", trial, closed, n)
			}
		} else {
			failCount++
		}
	}
	if passCount == 0 || failCount == 0 {
		t.Fatalf("随机样本分布退化：pass=%d fail=%d", passCount, failCount)
	}
}

func TestRuledStripZeroPerPairAllocs(t *testing.T) {
	ei := ruledEdge{
		idx: 0, p0: Vec2{0, 0}, p1: Vec2{0, 0}, q0: Vec2{1, -1}, q1: Vec2{1, 1},
		dp: Vec2{0, 0}, dq: Vec2{0, 2},
	}
	ej := ruledEdge{
		idx: 3, p0: Vec2{0, -0.7}, p1: Vec2{1, -0.7}, q0: Vec2{0, -0.2}, q1: Vec2{1, -0.2},
		dp: Vec2{1, 0}, dq: Vec2{1, 0},
	}
	allocs := testing.AllocsPerRun(100, func() {
		_, _ = ruledNonAdjacentIntersect(ei, ej, ruledRelEps)
	})
	if allocs != 0 {
		t.Fatalf("期望每对非邻接检测 0 次堆分配，实际 %.1f", allocs)
	}
}
