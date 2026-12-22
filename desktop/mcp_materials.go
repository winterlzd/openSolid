package main

import (
	"maps"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Capture only catalog records and assignments under the workspace lock.
// Previews default to the materials used by the trial.
func materialReport(t *docTab, args mcpInspectArgs, preview bool) map[string]any {
	out := map[string]any{}
	if !preview {
		out["docId"], out["revision"] = t.id, t.rev
	}
	used := map[string]bool{}
	if d := t.partDoc; d != nil && t.kind == DocKindPart {
		if d.SourceDensity > 0 {
			out["sourceDensity"] = d.SourceDensity
		}
		if d.MaterialID != "" {
			out["activeMaterialId"] = d.MaterialID
			used[d.MaterialID] = true
		}
		if len(d.BodyMaterials) > 0 {
			out["bodyMaterials"] = maps.Clone(d.BodyMaterials)
			for _, id := range d.BodyMaterials {
				used[id] = true
			}
		}
		if n := d.UnresolvedMaterials(); n > 0 {
			out["unresolvedCount"] = n
		}
	}
	filter := strings.ToLower(strings.TrimSpace(args.Category))
	catalog := []cad.MaterialSpec{}
	for _, m := range cad.StandardMaterials() {
		if args.ID != "" && args.ID != m.ID || preview && args.ID == "" && filter == "" && !used[m.ID] {
			continue
		}
		if filter != "" && filter != m.Family && !strings.Contains(m.Category, filter) && !strings.Contains(m.ID, filter) {
			continue
		}
		if args.Limit > 0 && len(catalog) >= args.Limit {
			out["truncated"] = true
			break
		}
		catalog = append(catalog, m)
	}
	out["materials"], out["count"] = catalog, len(catalog)
	return out
}
