package main

import (
	"encoding/json"

	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// Only normalize named MCP inputs. Persistent CAD documents and unrelated
// nested arrays (including sketch profiles) keep their original encodings.
func normalizeNestedVectors(raw json.RawMessage, n int, groups map[string][]string) (json.RawMessage, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return raw, nil // the tool's argument decoder supplies the diagnostic
	}
	changed := false
	for group, fields := range groups {
		var nested map[string]json.RawMessage
		if len(top[group]) == 0 || json.Unmarshal(top[group], &nested) != nil {
			continue
		}
		dirty := false
		for _, key := range fields {
			v, ok := nested[key]
			if !ok || len(v) > 0 && v[0] == '{' {
				continue
			}
			var values []*float64
			if json.Unmarshal(v, &values) != nil || len(values) != n {
				return nil, mcp.InvalidParamsError("%s.%s requires %d numbers in an array or coordinate object", group, key, n)
			}
			coords := map[string]float64{}
			for i, value := range values {
				if value == nil {
					return nil, mcp.InvalidParamsError("%s.%s[%d] must be a number", group, key, i)
				}
				coords["xyz"[i:i+1]] = *value
			}
			nested[key], _ = json.Marshal(coords)
			dirty = true
		}
		if dirty {
			top[group], _ = json.Marshal(nested)
			changed = true
		}
	}
	if !changed {
		return raw, nil
	}
	return json.Marshal(top)
}
