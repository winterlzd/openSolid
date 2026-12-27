package cad

import (
	"fmt"
	"maps"
	"strings"
)

// Use the logical face table: a tessellation has one row per live face,
// whereas a mesh repeats each ID for every triangle and can retain stale
// surfaces. A duplicate or disconnected face cannot identify an owner.
func materialOwners(build *BuildResult) map[TopoID]string {
	if build.HistoryLimited || build.Retained {
		return nil
	}
	owners := make(map[TopoID]string)
	for _, b := range build.BodyTess {
		if b == nil {
			continue
		}
		for _, g := range b.FaceGroups {
			if _, seen := owners[g.ID]; seen || g.Disconnected || g.ID == "" {
				owners[g.ID] = ""
			} else {
				owners[g.ID] = b.BodyID
			}
		}
	}
	// Simultaneous A→B and B→C must read both original owners.
	if aliases := faceAliases(build.FaceHistory); len(aliases) > 0 {
		current := maps.Clone(owners)
		for anchor, live := range aliases {
			owners[anchor] = current[live]
		}
	}
	return owners
}

func materialAnchor(b *Tessellation, owners map[TopoID]string) TopoID {
	var anchor TopoID
	for _, g := range b.FaceGroups {
		if owners[g.ID] == b.BodyID && (anchor == "" || g.ID < anchor) {
			anchor = g.ID
		}
	}
	return anchor
}

func (d *Document) resolveBodyMaterials(build *BuildResult) {
	if len(d.MaterialAnchors) == 0 && len(d.BodyMaterials) == 0 {
		return
	}
	owners := materialOwners(build)
	if len(d.MaterialAnchors) == 0 {
		// Legacy files stored just the body ordinal. Bind once to the first
		// available matching result. Never promote a nonexistent ordinal.
		anchors := map[TopoID]string{}
		for _, b := range build.BodyTess {
			if b == nil || d.BodyMaterials[b.BodyID] == "" {
				continue
			}
			if m, ok := LookupMaterial(d.BodyMaterials[b.BodyID]); ok {
				if id := materialAnchor(b, owners); id != "" {
					anchors[id] = m.ID
				}
			}
		}
		if len(anchors) != len(d.BodyMaterials) {
			build.Warnings = append(build.Warnings, "旧文档中无法匹配的实体材料已忽略")
		}
		d.MaterialAnchors = anchors
	}
	d.bindAnchoredMaterials(owners)
	if n := d.UnresolvedMaterials(); n > 0 {
		build.Warnings = append(build.Warnings, fmt.Sprintf("%d 个实体材料引用丢失、分裂或合并，已暂停应用，保留源引用", n))
	}
}

func (d *Document) bindAnchoredMaterials(owners map[TopoID]string) {
	resolved := make(map[string]string, len(d.MaterialAnchors))
	seen := make(map[string]bool, len(d.MaterialAnchors))
	for anchor, id := range d.MaterialAnchors {
		target := owners[anchor]
		if target == "" {
			continue
		}
		if seen[target] {
			delete(resolved, target)
			continue
		}
		seen[target] = true
		resolved[target] = id
	}
	d.BodyMaterials = resolved
}

func (d *Document) UnresolvedMaterials() int {
	return max(0, len(d.MaterialAnchors)-len(d.BodyMaterials))
}

// AssignMaterial uses a canonical catalog ID, or an empty string to clear.
// Validate before modifying the document, including for batch operations.
func (d *Document) AssignMaterial(build *BuildResult, bodyID, id string) error {
	if id != "" {
		if m, ok := ExactMaterial(id); !ok || m.ID != id {
			return fmt.Errorf("无效材料编号 %q", id)
		}
	}
	bodyID = strings.TrimSpace(bodyID)
	if bodyID == "" {
		d.MaterialID = id
		d.SourceDensity = 0
		return nil
	}
	if build != nil && build.Retained {
		return fmt.Errorf("请先修复重建错误再指定实体材质")
	}
	if build != nil && build.HistoryLimited {
		return fmt.Errorf("面历史超出记录上限，无法验证实体材质引用")
	}
	var target *Tessellation
	if build != nil {
		for _, b := range build.BodyTess {
			if b != nil && b.BodyID == bodyID {
				target = b
				break
			}
		}
	}
	if target == nil {
		return fmt.Errorf("当前零件没有实体 %q", bodyID)
	}
	owners := materialOwners(build)
	anchor := materialAnchor(target, owners)
	if id != "" && anchor == "" {
		return fmt.Errorf("实体 %s 没有可唯一识别的来源面", bodyID)
	}
	anchors := maps.Clone(d.MaterialAnchors)
	var prior TopoID
	count := 0
	for key := range anchors {
		if owners[key] == bodyID {
			prior = key
			count++
			delete(anchors, key)
		}
	}
	if id != "" {
		if count == 1 {
			anchor = prior
		}
		if anchors == nil {
			anchors = map[TopoID]string{}
		}
		anchors[anchor] = id
	}
	d.MaterialAnchors = anchors
	d.bindAnchoredMaterials(owners)
	return nil
}
