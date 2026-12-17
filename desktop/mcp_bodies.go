package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

func mcpBodySchema() map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 0}, "uniqueItems": true, "minItems": 1, "maxItems": 256}
}

// Go normally decodes a null array element into zero. That would select the
// first body and could accidentally export, delete or cut the wrong one.
type mcpBodyIndices []int

func (b *mcpBodyIndices) UnmarshalJSON(data []byte) error {
	var raw []*int
	if err := json.Unmarshal(data, &raw); err != nil || len(raw) < 1 || len(raw) > 256 {
		return fmt.Errorf("provide 1..256 zero-based body indices or omit the field")
	}
	seen := map[int]bool{}
	out := make(mcpBodyIndices, len(raw))
	for i, value := range raw {
		if value == nil || *value < 0 || seen[*value] {
			return fmt.Errorf("expected distinct nonnegative body indices")
		}
		seen[*value] = true
		out[i] = *value
	}
	*b = out
	return nil
}

func exactBodySelection(raw json.RawMessage, single *int, group mcpBodyIndices) ([]int, error) {
	if single != nil {
		if group != nil || *single < 0 {
			return nil, mcp.InvalidParamsError("use a nonnegative bodyIndex or bodyIndices, not both")
		}
		return []int{*single}, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) == nil {
		for key := range fields {
			if strings.EqualFold(key, "bodyIndex") {
				return nil, mcp.InvalidParamsError("omit bodyIndex to use the whole part")
			}
		}
	}
	return group, nil
}

func describeBodySelection(item map[string]any, build *cad.BuildResult, f *cad.Feature) {
	switch f.Kind {
	case cad.FeatCombine:
		item["combineOp"] = f.CombineOp
	case cad.FeatSplitBody:
		item["mirrorPlane"], item["consumeCut"] = f.MirrorPlane, f.ConsumeCut
		if n := len(f.ConsumeBodies); n > 0 {
			item["consumeBodies"] = f.ConsumeBodies[:min(n, 16)]
			item["consumeCount"] = n
		}
	case cad.FeatMoveCopyBody:
		item["copy"], item["count"], item["delta"] = f.Copy, f.Count, f.Delta
		item["rotationDeg"] = []float64{f.RotX, f.RotY, f.RotZ}
	case cad.FeatDeleteKeepBody:
		item["keepBodies"] = f.KeepBodies
	default:
		return
	}
	item["inputBodyCount"] = build.InputBodyCount(f.ID)
	if n := len(f.BodyIndices); n > 0 {
		item["bodyIndices"] = f.BodyIndices[:min(16, n)]
		item["selectedCount"] = n
		item["bodyRefs"] = f.BodyRefs[:min(16, len(f.BodyRefs))]
		if n > 16 {
			item["bodySelectionTruncated"] = true
		}
	}
}
