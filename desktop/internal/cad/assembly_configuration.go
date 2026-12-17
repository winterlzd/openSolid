package cad

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// ConfigurationChoice is a compact source row for a component or view picker.
type ConfigurationChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (d *Document) ConfigurationChoices() []ConfigurationChoice {
	choices := []ConfigurationChoice{}
	if d != nil && d.Design != nil {
		for _, row := range d.Design.Rows {
			if row != nil {
				choices = append(choices, ConfigurationChoice{ID: row.ID, Name: row.Name})
			}
		}
	}
	return choices
}

type selectionKey struct {
	embedded [32]byte
	doc      *Document
	id       string
}

type configuredPart struct {
	doc   *Document
	build *BuildResult
	err   error
}

// A cache lives for one rebuild. An embedded fallback with stale bytes must
// never substitute for a missing row in a successfully resolved live source.
type configurationCache map[selectionKey]configuredPart

func (cache configurationCache) resolve(doc *Document, build *BuildResult, pin string) (*Document, *BuildResult, error) {
	if doc == nil {
		return nil, nil, fmt.Errorf("未找到引用的零件")
	}
	key := selectionKey{doc: doc, id: pin}
	if item, ok := cache[key]; ok {
		return item.doc, item.build, item.err
	}
	if pin == "" {
		if build == nil {
			var err error
			doc, build, err = doc.RebuildCopy(nil)
			if err != nil {
				return nil, nil, err
			}
			cache[key] = configuredPart{doc, build, nil}
		}
		return doc, build, nil
	}
	if doc.Design == nil || doc.Design.row(pin) == nil {
		return nil, nil, fmt.Errorf("引用的配置 %q 不存在，请重新指定配置", pin)
	}
	var err error
	if pin != doc.Design.ActiveID {
		doc, build, err = doc.ApplyDesign(DesignChange{Action: "activate", ID: pin})
	} else if build == nil {
		doc, build, err = doc.RebuildCopy(nil)
	}
	if err == nil {
		err = doc.CheckModel(build)
	}
	if err != nil {
		err = fmt.Errorf("无法使用配置 %q：%w", pin, err)
		doc, build = nil, nil
	}
	cache[key] = configuredPart{doc, build, err}
	return doc, build, err
}

func (r *ResolvedComponent) resolvePart(resolver PartResolver, cache configurationCache) error {
	c := r.Comp
	var doc *Document
	var build *BuildResult
	var err error
	if resolver != nil && (c.SourceDocID != "" || c.SourcePath != "") {
		doc, build, err = resolver.ResolvePart(c.SourceDocID, c.SourcePath)
	}
	if doc == nil {
		doc, build = c.EmbeddedPart, nil
		if doc == nil && err != nil {
			if c.ConfigurationID != "" {
				r.ConfigurationError = err.Error()
			}
			return err
		}
	}
	r.SourcePart = doc
	// Repeated embedded Toolbox parts survive a save/reopen as distinct
	// pointers. Share only identical serialized definitions for this rebuild,
	// not just matching sizes, as an individual occurrence may have been edited.
	if doc != nil && doc == c.EmbeddedPart && c.ToolboxSpec != nil && build == nil {
		data, e := json.Marshal(doc)
		if e != nil {
			return e
		}
		key := selectionKey{embedded: sha256.Sum256(data), id: c.ConfigurationID}
		if hit, ok := cache[key]; ok {
			doc, build, err = hit.doc, hit.build, hit.err
		} else {
			doc, build, err = cache.resolve(doc, build, c.ConfigurationID)
			cache[key] = configuredPart{doc, build, err}
		}
	} else {
		doc, build, err = cache.resolve(doc, build, c.ConfigurationID)
	}
	if err != nil {
		if c.ConfigurationID != "" {
			r.ConfigurationError = err.Error()
		}
		return err
	}
	if build.OnlySurfaces() {
		err := fmt.Errorf("零件 %q 仅含开放曲面，装配需要封闭实体", doc.Title)
		r.ConfigurationError = err.Error()
		return err
	}
	if doc.Design != nil {
		row := doc.Design.active()
		r.ResolvedID, r.ConfigurationName = row.ID, row.Name
	}
	r.PartDoc, r.PartBuild = doc, build
	// port-assembly-ext
	if c.Mirrored {
		mirMeshes := make([]*Mesh, len(build.Bodies))
		mirTess := make([]*Tessellation, len(build.Bodies))
		for i, m := range build.Bodies {
			mm := MirrorMeshX(m)
			mirMeshes[i] = mm
			if mm != nil {
				mirTess[i] = mm.BuildTessellation(fmt.Sprintf("%s_b%d", c.ID, i+1))
			}
		}
		r.LocalMeshes = mirMeshes
		r.LocalTess = mirTess
	} else {
		r.LocalMeshes = build.Bodies
		r.LocalTess = build.BodyTess
		if len(r.LocalTess) != len(r.LocalMeshes) {
			r.LocalTess = make([]*Tessellation, len(r.LocalMeshes))
			for i, m := range r.LocalMeshes {
				r.LocalTess[i] = m.BuildTessellation(fmt.Sprintf("%s_b%d", c.ID, i+1))
			}
		}
	}
	return nil
}

// CheckConfigurations guards engineering queries against partial results.
func (b *AssemblyBuildResult) CheckConfigurations() error {
	if b == nil {
		return fmt.Errorf("装配体尚未重建")
	}
	if b.TreeError != "" {
		return fmt.Errorf("%s", b.TreeError)
	}
	instances := b.Roots
	if instances == nil {
		instances = b.Components
	}
	for _, rc := range instances {
		if rc != nil && rc.Comp != nil && !rc.Comp.Suppressed && rc.ConfigurationError != "" {
			return fmt.Errorf("%s：%s", rc.Comp.Name, rc.ConfigurationError)
		}
	}
	return nil
}

func (a *AssemblyDoc) hasPins() bool {
	for _, c := range a.Components {
		if c != nil && c.ConfigurationID != "" {
			return true
		}
	}
	return false
}
