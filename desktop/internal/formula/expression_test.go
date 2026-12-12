package formula

import (
	"errors"
	"math"
	"strings"
	"testing"
	"unicode"
)

func almostEqual(a, b, tol float64) bool {
	if math.IsNaN(a) || math.IsNaN(b) {
		return false
	}
	diff := math.Abs(a - b)
	if diff <= tol {
		return true
	}
	scale := math.Max(math.Abs(a), math.Abs(b))
	return diff <= scale*tol
}

func hasChinese(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestEvalArithmeticAndPrecedence(t *testing.T) {
	tests := []struct {
		expr string
		want float64
	}{
		{"42", 42},
		{"  1 + 2 * 3  ", 7},
		{"(1 + 2) * 3", 9},
		{"10 - 3 - 2", 5},
		{"20 / 4 / 2", 2.5},
		{"-2^2", -4},
		{"2^-2", 0.25},
		{"-2^-2", -0.25},
		{"(-2)^2", 4},
		{"2^3^2", 512},
		{"-2^3^2", -512},
		{"2^-3^2", math.Pow(2, -9)},
		{"+5", 5},
		{"--5", 5},
		{"+-5", -5},
		{"2 * -3", -6},
		{"0^0", 1},
		{"\t10\n + \r 20 ", 30},
		{".5 + 5.", 5.5},
		{"1e3 + 2.5E-2", 1000.025},
		{"1.5e+2 - .5e2", 100},
		{"-0", 0},
	}

	for _, tc := range tests {
		got, err := Eval(tc.expr, nil)
		if err != nil {
			t.Errorf("Eval(%q) 返回意外错误: %v", tc.expr, err)
			continue
		}
		if !almostEqual(got, tc.want, 1e-12) {
			t.Errorf("Eval(%q) = %.15g, 期望 %.15g", tc.expr, got, tc.want)
		}
	}
}

func TestEvalFunctionsAndConstants(t *testing.T) {
	tests := []struct {
		expr string
		want float64
	}{
		{"pi", math.Pi},
		{"PI * 2", math.Pi * 2},
		{"sin(30)", 0.5},
		{"sin(0)", 0},
		{"sin(90)", 1},
		{"sin(-30)", -0.5},
		{"cos(60)", 0.5},
		{"cos(0)", 1},
		{"cos(180)", -1},
		{"tan(45)", 1},
		{"tan(0)", 0},
		{"tan(-45)", -1},
		{"tan(180)", 0},
		{"sqrt(9)", 3},
		{"sqrt(0)", 0},
		{"abs(-12.5)", 12.5},
		{"abs(0)", 0},
		{"min(3, 5)", 3},
		{"min(3, -1, 5, 0)", -1},
		{"max(3, 5)", 5},
		{"max(3, -1, 5, 2.5)", 5},
		{"Sin(30) + Cos(60)", 1},
		{"sqrt(3^2 + 4^2)", 5},
	}

	for _, tc := range tests {
		got, err := Eval(tc.expr, nil)
		if err != nil {
			t.Errorf("Eval(%q) 返回意外错误: %v", tc.expr, err)
			continue
		}
		if !almostEqual(got, tc.want, 1e-12) {
			t.Errorf("Eval(%q) = %.15g, 期望 %.15g", tc.expr, got, tc.want)
		}
	}
}

func TestEvalUnits(t *testing.T) {
	tests := []struct {
		expr string
		want float64
	}{
		{"10mm", 10},
		{"2.5cm", 25},
		{"1m", 1000},
		{"1in", 25.4},
		{"10mm + 2cm + 0.1m + 1in", 155.4},
		{"1.5e-2m", 15},
		{"2e1cm", 200},
		{"0.5IN * 2", 25.4},
		{"10MM + 1CM + 0.01M", 30},
		{"-2in", -50.8},
	}

	for _, tc := range tests {
		got, err := Eval(tc.expr, nil)
		if err != nil {
			t.Errorf("Eval(%q) 返回意外错误: %v", tc.expr, err)
			continue
		}
		if !almostEqual(got, tc.want, 1e-12) {
			t.Errorf("Eval(%q) = %.15g, 期望 %.15g", tc.expr, got, tc.want)
		}
	}
}

func TestEvalVariables(t *testing.T) {
	vars := map[string]float64{
		"宽度":        100,
		"高度":        50,
		"偏移_1":      2.5,
		"_margin":   5,
		"板厚_mm":     3,
		"width2":    20,
		"m":         4, // 单独标识符 m 应作为变量而非单位
		"循环变量":      0,
		"nanVar":    math.NaN(),
		"infVar":    math.Inf(1),
		"negInfVar": math.Inf(-1),
	}

	lookup := func(name string) (float64, error) {
		if name == "循环变量" {
			return 0, errors.New("检测到环引用")
		}
		v, ok := vars[name]
		if !ok {
			return 0, errors.New("未找到该参数")
		}
		return v, nil
	}

	tests := []struct {
		expr string
		want float64
	}{
		{"宽度 * 高度 + 偏移_1", 5002.5},
		{"板厚_mm + width2 * 2 + _margin", 48},
		{"m * 10mm", 40},
		{"2 * pi * 宽度", 200 * math.Pi},
		{"min(宽度, 高度, 2in)", 50},
	}

	for _, tc := range tests {
		got, err := Eval(tc.expr, lookup)
		if err != nil {
			t.Errorf("Eval(%q) 返回意外错误: %v", tc.expr, err)
			continue
		}
		if !almostEqual(got, tc.want, 1e-12) {
			t.Errorf("Eval(%q) = %.15g, 期望 %.15g", tc.expr, got, tc.want)
		}
	}

	// lookup 错误传播与 NaN/Inf 校验
	errCases := []struct {
		expr string
		fn   func(string) (float64, error)
	}{
		{"未知参数", nil},
		{"未知参数", lookup},
		{"循环变量 + 1", lookup},
		{"nanVar + 1", lookup},
		{"infVar + 1", lookup},
		{"negInfVar", lookup},
	}
	for _, tc := range errCases {
		_, err := Eval(tc.expr, tc.fn)
		if err == nil {
			t.Errorf("Eval(%q) 期望返回错误，但成功了", tc.expr)
			continue
		}
		if !hasChinese(err.Error()) {
			t.Errorf("Eval(%q) 错误信息缺少中文提示: %q", tc.expr, err.Error())
		}
	}
}

func TestEvalErrors(t *testing.T) {
	tooLong := strings.Repeat("1+", maxInputLen/2+1) + "1"
	tooDeepParens := strings.Repeat("(", maxDepth+1) + "1" + strings.Repeat(")", maxDepth+1)
	tooDeepUnary := strings.Repeat("-", maxDepth+1) + "1"
	tooDeepPow := strings.Repeat("2^", maxDepth+1) + "1"
	tooDeepCall := strings.Repeat("abs(", maxDepth+1) + "1" + strings.Repeat(")", maxDepth+1)

	tests := []struct {
		name string
		expr string
	}{
		{"空字符串", ""},
		{"纯空白", "   \t\n  "},
		{"超长输入", tooLong},
		{"括号嵌套过深", tooDeepParens},
		{"一元符号嵌套过深", tooDeepUnary},
		{"幂运算嵌套过深", tooDeepPow},
		{"函数嵌套过深", tooDeepCall},
		{"除零", "1 / 0"},
		{"表达式除零", "10 / (2 - 2)"},
		{"零的负次幂", "0^-1"},
		{"负数非整数次幂", "(-2)^0.5"},
		{"sqrt 负数越域", "sqrt(-1)"},
		{"tan 90度越域", "tan(90)"},
		{"tan -90度越域", "tan(-90)"},
		{"tan 270度越域", "tan(270)"},
		{"乘法溢出", "1e308 * 10"},
		{"幂运算溢出", "2^1024"},
		{"字面量溢出", "1e500"},
		{"单位换算溢出", "1e308m"},
		{"缺少右括号", "(1 + 2"},
		{"多余右括号", "1 + 2)"},
		{"空括号", "()"},
		{"末尾多余内容", "1 + 2 3"},
		{"缺少操作数", "1 +"},
		{"未知字符", "1 + @"},
		{"无效科学记数法加号", "1e+"},
		{"无效科学记数法减号", "1e-"},
		{"多余小数点", "1.2.3"},
		{"单独小数点", "."},
		{"不支持的单位", "10km"},
		{"无效后缀", "10em"},
		{"不支持的函数", "foo(1)"},
		{"常量当作函数", "pi(1)"},
		{"函数空参数", "sin()"},
		{"函数多余逗号", "min(1, 2,)"},
		{"sqrt 参数过多", "sqrt(1, 2)"},
		{"min 参数不足", "min(1)"},
		{"max 参数不足", "max(1)"},
		{"sin 参数过多", "sin(30, 60)"},
		{"cos 参数过多", "cos(30, 60)"},
		{"tan 参数过多", "tan(30, 60)"},
		{"abs 参数过多", "abs(1, 2)"},
	}

	for _, tc := range tests {
		got, err := Eval(tc.expr, nil)
		if err == nil {
			t.Errorf("[%s] Eval(%q) = %v, 期望返回错误", tc.name, tc.expr, got)
			continue
		}
		if !hasChinese(err.Error()) {
			t.Errorf("[%s] 错误信息缺少中文友好提示: %q", tc.name, err.Error())
		}
	}
}

func TestNamedEquations(t *testing.T) {
	got, err := Variables(map[string]string{"板厚": "高度 / 2", "高度": "基准+25.4mm", "基准": "1in"})
	if err != nil || got["板厚"] != 25.4 {
		t.Fatalf("%v %v", got, err)
	}
	for _, defs := range []map[string]string{
		{"a": "b", "b": "c", "c": "a"}, {"d": "高度"}, {"a": "1/0"}, {"pi": "0"}, {"2bad": "0"}, {" x ": "1"},
	} {
		if _, err := Variables(defs); err == nil {
			t.Fatalf("accepted %v", defs)
		}
	}
}
