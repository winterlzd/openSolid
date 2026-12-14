package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// DecodeOptions controls alias normalization and unknown-field diagnostics
// during DecodeArgsWithReport.
type DecodeOptions struct {
	// Aliases maps accepted synonym keys (case-insensitive) to canonical JSON field names.
	Aliases map[string]string
	// IgnoreKeys lists envelope/metadata keys (case-insensitive) that should not
	// be flagged as unknown fields even if absent from the target struct.
	IgnoreKeys []string
	// NormalizeNested runs after parent aliases resolve, in the same object pass.
	// Return true if any values changed and need re-encoding.
	NormalizeNested func(map[string]json.RawMessage) ([]string, bool)
}

// DecodeReport describes alias remappings and unknown-field diagnostics
// encountered while decoding tool arguments.
type DecodeReport struct {
	MappedAliases map[string]string
	UnknownFields []string
	Warnings      []string
}

// DecodeArgsWithReport decodes raw JSON tool arguments into T while applying
// alias normalization and detecting unknown fields with edit-distance suggestions.
func DecodeArgsWithReport[T any](raw json.RawMessage, opts DecodeOptions) (T, DecodeReport, error) {
	var out T
	var report DecodeReport
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return out, report, nil
	}
	if trimmed[0] != '{' {
		if err := json.Unmarshal(trimmed, &out); err != nil {
			return out, report, InvalidParamsError("invalid arguments: %v", err)
		}
		return out, report, nil
	}

	normalized, rep := NormalizeArgs[T](trimmed, opts)
	report = rep
	if err := json.Unmarshal(normalized, &out); err != nil {
		return out, report, InvalidParamsError("invalid arguments: %v", err)
	}
	return out, report, nil
}

// NormalizeArgs keeps raw argument objects for tools that defer type checking.
func NormalizeArgs[T any](raw json.RawMessage, opts DecodeOptions) (json.RawMessage, DecodeReport) {
	return NormalizeAndCheckObject(raw, structJSONFields(reflect.TypeOf((*T)(nil)).Elem()), opts)
}

// NormalizeAndCheckObject normalizes synonym keys in a raw JSON object against
// validFields and records unknown keys with edit-distance suggestions.
func NormalizeAndCheckObject(raw json.RawMessage, validFields []string, opts DecodeOptions) (json.RawMessage, DecodeReport) {
	var report DecodeReport
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return raw, report
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil || len(obj) == 0 {
		return raw, report
	}

	exactValid := make(map[string]bool, len(validFields))
	lowerValid := make(map[string]string, len(validFields))
	for _, f := range validFields {
		exactValid[f] = true
		lowerValid[strings.ToLower(f)] = f
	}

	ignoreSet := make(map[string]bool, len(opts.IgnoreKeys))
	for _, k := range opts.IgnoreKeys {
		ignoreSet[strings.ToLower(strings.TrimSpace(k))] = true
	}

	aliasMap := make(map[string]string, len(opts.Aliases))
	for k, v := range opts.Aliases {
		aliasMap[strings.ToLower(strings.TrimSpace(k))] = v
	}

	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	hasKeyCI := func(target string) bool {
		if _, ok := obj[target]; ok {
			return true
		}
		tl := strings.ToLower(target)
		for k := range obj {
			if strings.ToLower(k) == tl {
				return true
			}
		}
		return false
	}

	mutated := false
	for _, k := range keys {
		if exactValid[k] {
			continue
		}
		kl := strings.ToLower(k)
		if ignoreSet[kl] {
			continue
		}
		if _, ok := lowerValid[kl]; ok {
			// encoding/json matches case-insensitively; treat as valid.
			continue
		}
		// Try exact alias map first, then underscore-stripped camelCase match.
		target, ok := aliasMap[kl]
		if !ok {
			collapsed := strings.ReplaceAll(kl, "_", "")
			if canonical, found := lowerValid[collapsed]; found {
				target = canonical
				ok = true
			} else if aliasTarget, found := aliasMap[collapsed]; found {
				target = aliasTarget
				ok = true
			}
		}
		if ok && exactValid[target] {
			if !hasKeyCI(target) {
				obj[target] = obj[k]
			} else if existing, found := obj[target]; found && !bytes.Equal(existing, obj[k]) {
				report.Warnings = append(report.Warnings, fmt.Sprintf("ignored conflicting alias %q; using %q", k, target))
			}
			delete(obj, k)
			mutated = true
			if report.MappedAliases == nil {
				report.MappedAliases = make(map[string]string)
			}
			report.MappedAliases[k] = target
			continue
		}

		report.UnknownFields = append(report.UnknownFields, k)
		if suggestion := SuggestClosestField(k, validFields); suggestion != "" {
			report.Warnings = append(report.Warnings, fmt.Sprintf("unknown field %q (did you mean %q?)", k, suggestion))
		} else {
			report.Warnings = append(report.Warnings, fmt.Sprintf("unknown field %q (ignored)", k))
		}
	}

	if opts.NormalizeNested != nil {
		warnings, changed := opts.NormalizeNested(obj)
		report.Warnings = append(report.Warnings, warnings...)
		mutated = mutated || changed
	}
	if !mutated {
		return raw, report
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw, report
	}
	return out, report
}

// SuggestClosestField returns the closest matching valid field name using
// normalized Levenshtein distance and token suffix/substring affinity, or ""
// if no candidate is reasonably close.
func SuggestClosestField(unknown string, validFields []string) string {
	normU := normalizeFieldToken(unknown)
	if normU == "" || len(validFields) == 0 {
		return ""
	}
	bestField := ""
	bestScore := 1 << 20

	// Split unknown by '_' to inspect suffix/parts (e.g. "z_height" -> "height").
	parts := strings.Split(strings.ToLower(unknown), "_")
	lastPart := ""
	if len(parts) > 1 {
		lastPart = parts[len(parts)-1]
	}

	for _, f := range validFields {
		normF := normalizeFieldToken(f)
		if normF == "" {
			continue
		}
		d := levenshtein(normU, normF)
		maxLen := max(len(normU), len(normF))
		// Reward exact part match (e.g., "z_height" -> "height").
		score := 1 << 20
		if d < maxLen {
			score = d * 10
		}
		if lastPart != "" && normF == lastPart {
			score = min(score, 15)
		} else if len(normF) >= 4 && strings.Contains(normU, normF) {
			score = min(score, (len(normU)-len(normF))*5+10)
		} else if len(normU) >= 4 && strings.Contains(normF, normU) {
			score = min(score, (len(normF)-len(normU))*5+10)
		}
		if score < bestScore || (score == bestScore && f < bestField) {
			bestScore = score
			bestField = f
		}
	}

	maxAllowed := (len(normU)/2 + 1) * 10
	if len(normU) <= 2 {
		maxAllowed = 10
	} else if maxAllowed < 20 {
		maxAllowed = 20
	}
	if bestField != "" && bestScore <= maxAllowed && bestScore <= 40 {
		return bestField
	}
	// Semantic fallback when a height-like key (e.g. "z_height") is passed to a
	// struct that uses "depth" instead of "height".
	if lastPart == "height" || normU == "height" || normU == "zheight" {
		for _, f := range validFields {
			if f == "depth" {
				return "depth"
			}
		}
	}
	return ""
}

func normalizeFieldToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "-", "")
	return s
}

func levenshtein(a, b string) int {
	if a == b {
		return 0
	}
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		ca := a[i-1]
		for j := 1; j <= lb; j++ {
			cost := 1
			if ca == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func structJSONFields(t reflect.Type) []string {
	if t == nil {
		return nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	var walk func(rt reflect.Type)
	walk = func(rt reflect.Type) {
		for i := 0; i < rt.NumField(); i++ {
			sf := rt.Field(i)
			if sf.PkgPath != "" && !sf.Anonymous {
				continue
			}
			tag := sf.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name := ""
			if tag != "" {
				parts := strings.Split(tag, ",")
				name = parts[0]
			}
			if sf.Anonymous && name == "" {
				ft := sf.Type
				for ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					walk(ft)
					continue
				}
			}
			if name == "" {
				name = sf.Name
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	walk(t)
	sort.Strings(out)
	return out
}
