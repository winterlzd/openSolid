package cad

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

func stripBOMInstanceSuffix(name string) string {
	s := strings.TrimSpace(name)
	if !strings.HasSuffix(s, ">") {
		return s
	}
	idx := strings.LastIndexByte(s, '<')
	if idx < 0 {
		return s
	}
	if idx == 0 {
		return ""
	}
	return strings.TrimSpace(s[:idx])
}

func normalizeBOMSourcePath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\\", "/")
	unc := strings.HasPrefix(s, "//")
	cleaned := path.Clean(s)
	if unc && !strings.HasPrefix(cleaned, "//") {
		cleaned = "/" + cleaned
	}
	if len(cleaned) >= 2 && cleaned[1] == ':' && cleaned[0] >= 'A' && cleaned[0] <= 'Z' {
		cleaned = strings.ToLower(cleaned[:1]) + cleaned[1:]
	}
	return cleaned
}

func cachedBOMDocumentFingerprint(doc *Document, cache map[*Document]string) string {
	if doc == nil {
		return ""
	}
	if cache != nil {
		if fp, ok := cache[doc]; ok {
			return fp
		}
	}
	fp := bomDocumentFingerprint(doc)
	if cache != nil {
		cache[doc] = fp
	}
	return fp
}

// Hash the resolved parameter definition, independent of the placement,
// display caches, annotation placement and inactive configuration rows.
// This compares definitions, not arbitrary geometric equivalence.
func bomDocumentFingerprint(doc *Document) string {
	if doc == nil {
		return ""
	}
	cp := Document{Units: doc.Units, RollbackAfter: doc.RollbackAfter}
	if imp := doc.Imported; imp != nil {
		brep := imp.Archive
		if _, _, _, raw, err := imp.decode(false); err == nil {
			brep = raw
		}
		cp.Imported = &ImportedBody{SHA256: fmt.Sprintf("%x", sha256.Sum256(brep))}
	}
	if last := len(doc.Features) - 1; last >= 0 && doc.Features[last] != nil && doc.Features[last].ID == cp.RollbackAfter {
		cp.RollbackAfter = ""
	}
	for _, s := range doc.Sketches {
		if s == nil {
			continue
		}
		sk := s.Clone()
		sk.Name, sk.Hidden = "", false
		sk.ProfileDirections = nil
		if sk.SolidWorks != nil {
			sk.SolidWorks.LabelPositions = nil
		}
		sk.Plane = bomNormPlane(sk.Plane)
		for _, e := range sk.Entities {
			for i, p := range e.Pts {
				e.Pts[i] = bomNormVec2(p)
			}
		}
		for _, c := range sk.Constraints {
			c.Pos = Vec2{}
			c.LabelPlaced = false
		}
		cp.Sketches = append(cp.Sketches, sk)
	}
	cp.Features = bomRecords(doc.Features, func(f *Feature) {
		f.ProfileNames, f.ReorderedProfile = nil, false
		f.PatternSites = nil
		f.Name, f.Error, f.Hidden = "", "", false
		f.Sheet = f.Sheet.forStorage()
	})
	cp.RefPlanes = bomRecords(doc.RefPlanes, func(p *RefPlane) { p.Name, p.Hidden = "", false })
	cp.RefPoints = bomRecords(doc.RefPoints, func(p *RefPoint) { p.Name, p.Hidden = "", false })
	cp.RefAxes = bomRecords(doc.RefAxes, func(p *RefAxis) { p.Name, p.Hidden = "", false })
	cp.RefFrames = bomRecords(doc.RefFrames, func(p *RefFrame) { p.Name, p.Hidden = "", false })
	raw, _ := json.Marshal(&cp)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func bomRecords[T any](src []*T, clean func(*T)) []*T {
	var out []*T
	for _, record := range src {
		if record != nil {
			cp := *record
			clean(&cp)
			out = append(out, &cp)
		}
	}
	return out
}

func bomNormFloat(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

func bomNormVec2(v Vec2) Vec2 {
	return Vec2{X: bomNormFloat(v.X), Y: bomNormFloat(v.Y)}
}

func bomNormVec3(v Vec3) Vec3 {
	return Vec3{X: bomNormFloat(v.X), Y: bomNormFloat(v.Y), Z: bomNormFloat(v.Z)}
}

func bomNormPlane(p Plane) Plane {
	return Plane{
		Origin: bomNormVec3(p.Origin),
		XDir:   bomNormVec3(p.XDir),
		YDir:   bomNormVec3(p.YDir),
	}
}

type bomRowIdentity struct {
	sourced    bool
	stableKey  string
	revKey     string
	definition string
}

func bomRowOrigin(c *AssemblyComponent, doc *Document, base string) (string, bool) {
	if p := normalizeBOMSourcePath(c.SourcePath); p != "" {
		return "file:" + p, true
	}
	if id := strings.TrimSpace(c.SourceDocID); id != "" {
		return "tab:" + id, true
	}
	if doc == nil {
		return "label:" + base, false
	}
	return "", false
}

func bomStableRowKey(origin, resolvedID, material string, density float64) string {
	raw, _ := json.Marshal([]any{origin, resolvedID, strings.TrimSpace(material), density})
	return fmt.Sprintf("row-%x", sha256.Sum256(raw))
}

func bomDefinitionRowKey(origin, definition, resolvedID, material string, density float64) string {
	raw, _ := json.Marshal([]any{origin, definition, resolvedID, strings.TrimSpace(material), density})
	return fmt.Sprintf("row-%x", sha256.Sum256(raw))
}

func resolveBOMRowIdentity(rc *ResolvedComponent, base, material string, density float64, cache map[*Document]string) bomRowIdentity {
	c := rc.Comp
	doc := rc.PartDoc
	if doc == nil {
		doc = c.EmbeddedPart
	}
	origin, sourced := bomRowOrigin(c, doc, base)
	// A saved assembly and a rigid snapshot can cite the same file at
	// different revisions. Their effective material may also differ.
	definition := cachedBOMDocumentFingerprint(doc, cache)
	revKey := bomDefinitionRowKey(origin, definition, rc.ResolvedID, material, density)
	stableKey := ""
	if sourced {
		stableKey = bomStableRowKey(origin, rc.ResolvedID, material, density)
	}
	return bomRowIdentity{
		sourced:    sourced,
		stableKey:  stableKey,
		revKey:     revKey,
		definition: definition,
	}
}

func bomDescriptionKey(key, description string) string {
	return fmt.Sprintf("row-%x", sha256.Sum256([]byte(key+"\x00"+description)))
}

// RebaseDescriptions translates the keys of visible manual descriptions when
// switching between absolute and sibling-relative paths. Keep the full grouping
// rules (configuration, revision, density and stock), including pattern copies.
func (b *BOMTable) RebaseDescriptions(asm *AssemblyDoc, build *AssemblyBuildResult, relative func(string) string, saving bool) {
	if build == nil || len(b.DescOverrides) == 0 {
		return
	}
	portable := *build
	portable.Components = slices.Clone(build.Components)
	for i, rc := range build.Components {
		if rc == nil || rc.Comp == nil {
			continue
		}
		copyRC, comp := *rc, *rc.Comp
		comp.SourcePath = relative(comp.SourcePath)
		copyRC.Comp = &comp
		portable.Components[i] = &copyRC
	}
	from, to := build, &portable
	if !saving {
		from, to = to, from
	}
	oldRows := ComputeBOMTable(asm, from, b.DescOverrides)
	newRows := ComputeBOMTable(asm, to, nil)
	if len(oldRows) != len(newRows) {
		return
	}
	overrides := maps.Clone(b.DescOverrides)
	for i, old := range oldRows {
		row := newRows[i]
		if value, ok := b.DescOverrides[old.editKey]; ok && old.editKey != row.editKey && slices.Equal(old.ComponentIDs, row.ComponentIDs) {
			delete(overrides, old.editKey)
			overrides[row.editKey] = value
		}
	}
	b.DescOverrides = overrides
}

// EditedDescriptions resolves a visible item (or a unique legacy name/key)
// before the caller starts an undo transaction. An empty edit restores the
// component's description. Never store an override under a mutable item number.
func (b *BOMTable) EditedDescriptions(item int, key, text string) (map[string]string, bool, error) {
	desc, err := normalizeProductText("明细表说明", text)
	if err != nil {
		return nil, false, err
	}
	var match *BOMRow
	for i := range b.Rows {
		row := &b.Rows[i]
		if item > 0 && row.ItemNo == item || item == 0 && key != "" && (row.RowKey == key || row.PartName == key) {
			if match != nil {
				return nil, false, fmt.Errorf("存在多条同名明细，请使用当前项目号")
			}
			match = row
		}
	}
	if match == nil || match.editKey == "" {
		return nil, false, fmt.Errorf("未找到当前明细，请重新读取工程图")
	}
	key = match.editKey
	if desc == match.Description || desc == "" && b.DescOverrides[key] == "" {
		return nil, false, nil
	}
	next := maps.Clone(b.DescOverrides)
	if desc == "" {
		delete(next, key)
	} else {
		if next == nil {
			next = map[string]string{}
		}
		next[key] = desc
	}
	return next, true, nil
}
