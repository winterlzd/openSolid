package cad

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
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
type assemblyParts struct {
	configurations map[selectionKey]configuredPart
	imports        map[*byte]*Document
	initial        map[*ImportedBody]*decodedImport
}

// AssemblyLoad transfers validated meshes to the first rebuild. Neither the
// document nor the workspace cache owns decoded meshes. Use one per open.
type AssemblyLoad struct {
	initial map[*ImportedBody]*decodedImport
	bytes   int
}

func (load *AssemblyLoad) remember(body *ImportedBody, display *decodedImport) {
	if load == nil || body == nil || display == nil || len(display.parts) == 0 || len(body.Archive) > maxImportedAssemblyArchiveBytes-load.bytes {
		return
	}
	if load.initial == nil {
		load.initial = make(map[*ImportedBody]*decodedImport)
	}
	load.initial[body] = display
	load.bytes += len(body.Archive)
}

// Reopened instances have independent editable documents. Use the shared
// archive address only to find a candidate. If variants have the same stock,
// fingerprint just their editable parameters (including the archive digest).
func (p assemblyParts) resolveEmbedded(doc *Document, pin string) (*Document, *BuildResult, error) {
	if imp := doc.Imported; imp != nil {
		if len(imp.Archive) == 0 {
			return nil, nil, fmt.Errorf("零件 %s 缺少导入几何归档", doc.Title)
		}
		key := &imp.Archive[0]
		if prior := p.imports[key]; prior == nil {
			p.imports[key] = doc
			return p.resolve(doc, nil, pin)
		} else if prior == doc || reflect.DeepEqual(prior, doc) {
			return p.resolve(prior, nil, pin)
		}
	}
	params := *doc
	if imp := doc.Imported; imp != nil {
		metadata := *imp
		metadata.Archive = nil
		params.Imported = &metadata
	}
	data, err := json.Marshal(&params)
	if err != nil {
		return nil, nil, err
	}
	key := selectionKey{embedded: sha256.Sum256(data), id: pin}
	if hit, ok := p.configurations[key]; ok {
		return hit.doc, hit.build, hit.err
	}
	resolved, build, err := p.resolve(doc, nil, pin)
	p.configurations[key] = configuredPart{resolved, build, err}
	return resolved, build, err
}

func (p assemblyParts) resolve(doc *Document, build *BuildResult, pin string) (*Document, *BuildResult, error) {
	cache := p.configurations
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
			initial := p.initial[doc.Imported]
			delete(p.initial, doc.Imported)
			// These private builds live for one assembly revision. Keeping an
			// incremental cache would duplicate every source's display buffers.
			doc, err = doc.trialCopy()
			if err != nil {
				return nil, nil, err
			}
			build = doc.rebuild(nil, false, initial, context.Background(), nil)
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

func (r *ResolvedComponent) resolvePart(resolver PartResolver, parts assemblyParts) error {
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
	live := build
	if doc != nil && doc == c.EmbeddedPart && (doc.Imported != nil || c.ToolboxSpec != nil || c.SolidWorks != nil && c.SolidWorks.Inferred) && build == nil {
		doc, build, err = parts.resolveEmbedded(doc, c.ConfigurationID)
	} else {
		doc, build, err = parts.resolve(doc, build, c.ConfigurationID)
	}
	if err != nil {
		if c.ConfigurationID != "" {
			r.ConfigurationError = err.Error()
		}
		return err
	}
	// Resolve embedded or configured parts before measuring their
	// supports. A resolver can also return a shared, published build,
	// which must remain immutable throughout the assembly revision.
	if probe, ok := resolver.(interface {
		ResolveScaleCenters(*Document, *BuildResult) error
	}); ok && build != nil && build.pendingScale != "" {
		if build == live {
			doc, build, err = doc.RebuildCopy(nil)
			if err != nil {
				return err
			}
		}
		if err = probe.ResolveScaleCenters(doc, build); err != nil {
			return err
		}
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
