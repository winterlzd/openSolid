package formula

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Variables evaluates a set of named scalar expressions without depending on
// declaration order. Each name is evaluated once. There is no host evaluation,
// ambient environment, I/O or recursion through user-defined functions.
func Variables(defs map[string]string) (map[string]float64, error) {
	if len(defs) > 256 {
		return nil, fmt.Errorf("每个配置最多允许 256 个变量")
	}
	values := make(map[string]float64, len(defs))
	var path []string
	var resolve func(string) (float64, error)
	resolve = func(name string) (float64, error) {
		if v, ok := values[name]; ok {
			return v, nil
		}
		expr, ok := defs[name]
		if !ok {
			return 0, fmt.Errorf("未定义变量 %q", name)
		}
		if i := slices.Index(path, name); i >= 0 {
			return 0, fmt.Errorf("循环引用 %s", strings.Join(append(path[i:], name), " → "))
		}
		if len(path) >= maxDepth {
			return 0, fmt.Errorf("变量依赖链超过 %d 层", maxDepth)
		}
		path = append(path, name)
		v, err := Eval(expr, resolve)
		path = path[:len(path)-1]
		if err != nil {
			return 0, err
		}
		values[name] = v
		return v, nil
	}
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		if !ValidName(name) {
			return nil, fmt.Errorf("变量名 %q 无效，请以中文、字母或下划线开头，不能使用常量 pi", name)
		}
		if _, err := resolve(name); err != nil {
			return nil, fmt.Errorf("变量 %s 计算失败，%w", name, err)
		}
	}
	return values, nil
}

func ValidName(name string) bool {
	if len(name) == 0 || len(name) > 128 || strings.EqualFold(name, "pi") {
		return false
	}
	for i, c := range name {
		if i == 0 && !isIdentStart(c) || !isIdentPart(c) {
			return false
		}
	}
	return true
}
