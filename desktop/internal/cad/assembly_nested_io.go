package cad

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	maxSubAssemblyDepth   = 8
	maxAssemblyComponents = 4096
)

func (a *AssemblyDoc) hasNested() bool {
	if a == nil {
		return false
	}
	for _, c := range a.Components {
		if c != nil && c.EmbeddedAssembly != nil {
			return true
		}
	}
	for _, m := range a.Mates {
		if m == nil {
			continue
		}
		for _, ref := range m.references() {
			if ref != nil && ref.SubPath != "" {
				return true
			}
		}
	}
	return false
}

func (a *AssemblyDoc) hasSourceMetadata() bool {
	for _, c := range a.Components {
		if c != nil && (c.SolidWorks != nil || c.ExcludeFromBOM) {
			return true
		}
	}
	return false
}

func (a *AssemblyDoc) usesFlexible() bool {
	seen := map[*AssemblyDoc]bool{}
	var walk func(*AssemblyDoc) bool
	walk = func(d *AssemblyDoc) bool {
		if d == nil || seen[d] {
			return false
		}
		seen[d] = true
		for _, c := range d.Components {
			if c != nil && (c.Flexible || walk(c.EmbeddedAssembly)) {
				return true
			}
		}
		return false
	}
	return walk(a)
}

func (a *AssemblyDoc) assemblyMarshalVersion() int {
	if v := a.motionVersion(); v != 0 {
		return v
	}
	if a.usesFlexible() {
		return flexibleAssemblyVersion
	}
	if a.hasDrillMounts() {
		return drillMountAssemblyVersion
	}
	if a.hasSourceMetadata() {
		return sourceAssemblyVersion
	}
	v := 1
	if a.hasPins() {
		v = 2
	}
	if a.hasTransmission() {
		v = 3
	}
	if a.hasNested() {
		v = nestedAssemblyVersion
	}
	if a.hasLimits() {
		v = limitAssemblyVersion
	}
	for _, f := range a.Features {
		if f != nil && f.DrillPointAngle != nil {
			return drillAssemblyVersion
		}
	}
	return v
}

func prepareAssemblyForMarshal(a *AssemblyDoc) *AssemblyDoc {
	cp := *a
	cp.Version = a.assemblyMarshalVersion()
	cp.DocKind = "assembly"
	if cp.Units == "" {
		cp.Units = "mm"
	}
	if cp.Components == nil {
		cp.Components = []*AssemblyComponent{}
	} else {
		comps := make([]*AssemblyComponent, len(cp.Components))
		for i, c := range cp.Components {
			if c != nil && c.EmbeddedAssembly != nil {
				cc := *c
				cc.EmbeddedAssembly = prepareAssemblyForMarshal(c.EmbeddedAssembly)
				comps[i] = &cc
			} else if c != nil && c.EmbeddedPart != nil {
				cc := *c
				cc.EmbeddedPart = c.EmbeddedPart.forStorage()
				comps[i] = &cc
			} else {
				comps[i] = c
			}
		}
		cp.Components = comps
	}
	if cp.Mates == nil {
		cp.Mates = []*Mate{}
	}
	if cp.Patterns == nil {
		cp.Patterns = []*ComponentPattern{}
	}
	// port-assembly-ext
	if cp.Features == nil {
		cp.Features = []*AssemblyFeature{}
	}
	if cp.ExplodedViews == nil {
		cp.ExplodedViews = []*ExplodedView{}
	}
	return &cp
}

func (a *AssemblyDoc) checkVersionLoaded() error {
	if a == nil {
		return fmt.Errorf("装配体为空")
	}
	if a.Version > AssemblyVersion {
		return fmt.Errorf("装配体版本 %d 高于本程序支持的 %d", a.Version, AssemblyVersion)
	}
	for _, f := range a.Features {
		if f != nil && f.DrillPointAngle != nil {
			if a.Version < drillAssemblyVersion {
				return fmt.Errorf("装配孔系列钻尖设置需要版本 %d", drillAssemblyVersion)
			}
			if err := validateDrillPoint(*f.DrillPointAngle); err != nil {
				return err
			}
		}
	}
	if required := a.motionVersion(); a.Version < required {
		if required == camLawAssemblyVersion {
			return fmt.Errorf("显式凸轮运动规律需要装配版本 %d", required)
		}
		if required == motorKeysAssemblyVersion {
			return fmt.Errorf("马达关键帧需要装配版本 %d", required)
		}
		return fmt.Errorf("皮带、链条、凸轮和运动研究需要装配版本 %d", transmissionAssemblyVersion)
	}
	if a.Version < flexibleAssemblyVersion && a.usesFlexible() {
		return fmt.Errorf("柔性子装配需要版本 %d", flexibleAssemblyVersion)
	}
	if a.Version < drillMountAssemblyVersion && a.hasDrillMounts() {
		return fmt.Errorf("装配孔系列配合需要版本 %d", drillMountAssemblyVersion)
	}
	if a.Version < sourceAssemblyVersion && a.hasSourceMetadata() {
		return fmt.Errorf("导入实例来源和 BOM 排除标记需要装配版本 %d", sourceAssemblyVersion)
	}
	if a.Version < nestedAssemblyVersion && a.hasNested() {
		return fmt.Errorf("装配体版本 %d 不支持子装配或子路径，需版本 %d", a.Version, nestedAssemblyVersion)
	}
	if a.Version < limitAssemblyVersion && a.hasLimits() {
		return fmt.Errorf("装配体版本 %d 不支持限位配合，需版本 %d", a.Version, limitAssemblyVersion)
	}
	return nil
}

func (a *AssemblyDoc) normalizeLoaded(checked map[string][]byte, load *AssemblyLoad) error {
	if err := a.checkVersionLoaded(); err != nil {
		return err
	}
	if a.Version < 1 {
		a.Version = AssemblyVersion
	}
	a.DocKind = "assembly"
	if a.Units == "" {
		a.Units = "mm"
	}
	if a.Components == nil {
		a.Components = []*AssemblyComponent{}
	}
	if a.Mates == nil {
		a.Mates = []*Mate{}
	}
	if a.Patterns == nil {
		a.Patterns = []*ComponentPattern{}
	}
	// port-assembly-ext
	if a.Features == nil {
		a.Features = []*AssemblyFeature{}
	}
	if a.ExplodedViews == nil {
		a.ExplodedViews = []*ExplodedView{}
	}
	for _, m := range a.Mates {
		if err := m.checkTransmission(); err != nil {
			return fmt.Errorf("%s：%w", m.Name, err)
		}
	}
	for _, c := range a.Components {
		if c.EmbeddedPart != nil {
			// An older .osa embeds a separate copy per occurrence. Intern
			// only byte-identical, already validated geometry, never metadata.
			if imp := c.EmbeddedPart.Imported; imp != nil {
				if prior := checked[imp.SHA256]; prior != nil && bytes.Equal(prior, imp.Archive) {
					imp.Archive = prior
				}
			}
			var initial *decodedImport
			if load != nil && !c.Suppressed && c.EmbeddedPart.Imported != nil && c.ConfigurationID == "" {
				initial = &decodedImport{}
			}
			if err := c.EmbeddedPart.validateWithArchives(checked, initial); err != nil {
				return fmt.Errorf("%s：%w", c.Name, err)
			}
			load.remember(c.EmbeddedPart.Imported, initial)
		}
		if c.EmbeddedAssembly != nil {
			if err := c.EmbeddedAssembly.normalizeLoaded(checked, load); err != nil {
				return fmt.Errorf("%s：%w", c.Name, err)
			}
		}
		c.Pose = c.Pose.Normalized()
		if c.Density <= 0 {
			c.Density = 7850
		}
	}
	return nil
}

// ValidateStructure checks a candidate edit before allocating generated
// instances or changing poses, revision counters or undo history.
func (a *AssemblyDoc) ValidateStructure() error {
	if err := checkAssemblyTree(a); err != nil {
		return err
	}
	return a.checkLimitSpecs()
}

func (a *AssemblyDoc) checkLimitSpecs() error {
	for _, m := range a.Mates {
		if err := m.checkLimitSpec(); err != nil {
			return fmt.Errorf("配合 %s：%w", m.ID, err)
		}
	}
	for _, c := range a.Components {
		if child := c.EmbeddedAssembly; child != nil {
			if err := child.checkLimitSpecs(); err != nil {
				return fmt.Errorf("子装配 %s：%w", c.ID, err)
			}
		}
	}
	return nil
}

// For compatibility flat files count only generated copies against the
// expansion budget. A nested tree counts roots and leaves at every level.
func checkAssemblyTree(a *AssemblyDoc) error {
	if a == nil {
		return fmt.Errorf("装配体为空")
	}
	nested := a.hasNested()
	ancestors := map[*AssemblyDoc]bool{}
	total := 0
	_, err := checkAssemblyNode(a, 0, nested, ancestors, &total)
	return err
}

func checkAssemblyNode(doc *AssemblyDoc, depth int, nested bool, ancestors map[*AssemblyDoc]bool, total *int) (int, error) {
	if doc == nil {
		return 0, fmt.Errorf("装配体为空")
	}
	if ancestors[doc] {
		return 0, fmt.Errorf("子装配体存在循环引用")
	}
	if depth > maxSubAssemblyDepth {
		return 0, fmt.Errorf("子装配体嵌套深度超过上限 %d", maxSubAssemblyDepth)
	}
	if doc.Study != nil {
		if _, err := doc.Study.Intervals(); err != nil {
			return 0, fmt.Errorf("运动研究参数无效，%w", err)
		}
	}
	ancestors[doc] = true
	defer delete(ancestors, doc)

	seen := make(map[string]bool, len(doc.Mates)+len(doc.Patterns)+len(doc.Components))
	for _, m := range doc.Mates {
		if m == nil || m.ID == "" || seen[m.ID] {
			return 0, fmt.Errorf("装配体包含空配合或重复标识")
		}
		seen[m.ID] = true
	}
	for _, p := range doc.Patterns {
		if p == nil || p.ID == "" || seen[p.ID] {
			return 0, fmt.Errorf("装配体包含空阵列或重复标识")
		}
		if nested && strings.ContainsAny(p.ID, "/:") {
			return 0, fmt.Errorf("阵列标识 %q 不能包含 / 或 :", p.ID)
		}
		seen[p.ID] = true
	}
	if !isFinite(doc.SavedExplodeFactor) || doc.SavedExplodeFactor < 0 || doc.SavedExplodeFactor > 1 {
		return 0, fmt.Errorf("爆炸比例必须在 0 至 1 之间")
	}
	for _, ev := range doc.ExplodedViews {
		if ev == nil {
			return 0, fmt.Errorf("装配体包含空爆炸视图")
		}
	}

	compByID := make(map[string]*AssemblyComponent, len(doc.Components))
	activeSize := make(map[string]int, len(doc.Components))
	nodeTotal := 0

	for _, c := range doc.Components {
		if c == nil || c.ID == "" || seen[c.ID] {
			return 0, fmt.Errorf("装配体包含空零部件或重复标识")
		}
		if nested && strings.ContainsAny(c.ID, "/:") {
			return 0, fmt.Errorf("零部件标识 %q 不能包含 / 或 :", c.ID)
		}
		seen[c.ID] = true
		compByID[c.ID] = c

		if nested {
			(*total)++
			if *total > maxAssemblyComponents {
				return 0, fmt.Errorf("装配体组件总数超过上限 %d", maxAssemblyComponents)
			}
		}
		if c.Flexible && c.EmbeddedAssembly == nil {
			return 0, fmt.Errorf("%s：只有子装配可以设为柔性", c.Name)
		}
		compSize := 1
		if c.EmbeddedAssembly != nil {
			if c.EmbeddedPart != nil {
				return 0, fmt.Errorf("%s：子装配体组件不能同时包含嵌入零件", c.Name)
			}
			if c.ConfigurationID != "" {
				return 0, fmt.Errorf("%s：子装配体组件不支持指定配置", c.Name)
			}
			if len(c.EmbeddedAssembly.Components) == 0 && !c.emptySWFrame() {
				return 0, fmt.Errorf("%s：子装配体不能为空", c.Name)
			}
			subSize, err := checkAssemblyNode(c.EmbeddedAssembly, depth+1, true, ancestors, total)
			if err != nil {
				return 0, fmt.Errorf("%s：%w", c.Name, err)
			}
			compSize = 1 + subSize
		} else {
			if depth > 0 && !c.Suppressed && c.EmbeddedPart == nil {
				return 0, fmt.Errorf("%s：子装配体零部件缺少嵌入零件快照", c.Name)
			}
		}
		nodeTotal += compSize
		if !c.Suppressed {
			activeSize[c.ID] = compSize
		}
	}

	for _, pat := range doc.Patterns {
		extra, ok := patternExtraCopies(pat)
		if ok && extra == 0 {
			continue
		}
		if !ok {
			return 0, fmt.Errorf("阵列展开数量超过上限 %d", maxAssemblyComponents)
		}
		sources := make(map[string]bool)
		for _, srcID := range pat.SourceIDs {
			if compByID[srcID] == nil || sources[srcID] {
				return 0, fmt.Errorf("阵列源 %q 重复或不是直接零部件", srcID)
			}
			sources[srcID] = true
			sz, active := activeSize[srcID]
			if !active || sz <= 0 {
				continue
			}
			rem := maxAssemblyComponents - *total
			if extra > rem/sz {
				return 0, fmt.Errorf("装配体组件总数（含阵列展开）超过上限 %d", maxAssemblyComponents)
			}
			add := extra * sz
			*total += add
			nodeTotal += add
		}
	}

	maxSegs := maxSubAssemblyDepth - depth
	for _, m := range doc.Mates {
		if err := checkNestedMate(m, compByID, maxSegs); err != nil {
			return 0, fmt.Errorf("%s：%w", m.Name, err)
		}
	}

	return nodeTotal, nil
}

func patternExtraCopies(pat *ComponentPattern) (int, bool) {
	if pat == nil || pat.Suppressed || len(pat.SourceIDs) == 0 {
		return 0, true
	}
	// port-assembly-ext
	if pat.Kind == "pattern_driven" {
		return 0, true
	}
	if pat.Kind == "circular" {
		if pat.Count1 < 2 {
			return 0, true
		}
		if pat.Count1-1 > maxAssemblyComponents {
			return 0, false
		}
		return pat.Count1 - 1, true
	}
	c1, c2 := pat.Count1, pat.Count2
	if c1 < 1 {
		c1 = 1
	}
	if c2 < 1 {
		c2 = 1
	}
	if c1 == 1 && c2 == 1 {
		return 0, true
	}
	if c1 > maxAssemblyComponents+1 || c2 > maxAssemblyComponents+1 || c1 > (maxAssemblyComponents+1)/c2 {
		return 0, false
	}
	return c1*c2 - 1, true
}

func checkNestedMate(m *Mate, compByID map[string]*AssemblyComponent, maxSegs int) error {
	id := m.RefA.ComponentID
	sameBody := id != ""
	nested := compByID[id] != nil && compByID[id].EmbeddedAssembly != nil
	for _, ref := range m.references() {
		if ref == nil {
			continue
		}
		if err := validateMateSubPath(*ref, maxSegs); err != nil {
			return err
		}
		nested = nested || ref.SubPath != ""
		sameBody = sameBody && ref.ComponentID == id
	}
	if nested && sameBody {
		if c := compByID[id]; c != nil && c.Flexible && m.RefA.SubPath != m.RefB.SubPath {
			return nil
		}
		return fmt.Errorf("子装配体不能与自身刚体建立配合")
	}
	return nil
}

func validateMateSubPath(ref MateRef, maxSegs int) error {
	if ref.SubPath == "" {
		return nil
	}
	if ref.ComponentID == "" {
		return fmt.Errorf("装配体基准参考不能包含子路径 %q", ref.SubPath)
	}
	if maxSegs <= 0 {
		return fmt.Errorf("子路径 %q 超过最大嵌套深度 %d", ref.SubPath, maxSubAssemblyDepth)
	}
	segs := strings.Split(ref.SubPath, "/")
	if len(segs) > maxSegs {
		return fmt.Errorf("子路径 %q 超过最大嵌套深度 %d", ref.SubPath, maxSubAssemblyDepth)
	}
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || strings.TrimSpace(seg) != seg {
			return fmt.Errorf("子路径 %q 格式无效", ref.SubPath)
		}
		for _, r := range seg {
			if r <= 0x20 || r == 0x7f {
				return fmt.Errorf("子路径 %q 包含非法空白或控制字符", ref.SubPath)
			}
		}
		if strings.Contains(seg, ":") {
			parts := strings.Split(seg, ":")
			if len(parts) != 3 && len(parts) != 4 {
				return fmt.Errorf("子路径 %q 中的阵列实例段格式无效", ref.SubPath)
			}
			for _, p := range parts {
				if p == "" {
					return fmt.Errorf("子路径 %q 中的阵列实例段格式无效", ref.SubPath)
				}
			}
			if !isNonNegDigits(parts[2]) || (len(parts) == 4 && !isNonNegDigits(parts[3])) {
				return fmt.Errorf("子路径 %q 中的阵列索引无效", ref.SubPath)
			}
		}
	}
	return nil
}

func isNonNegDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
