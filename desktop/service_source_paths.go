package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Only an explicit ./filename is relative to its containing native file.
// Never search for missing absolute links by basename. Two projects can use
// identical part names, and both can be open in the same workspace.
func siblingSource(dir, source string) string {
	if source == "" || filepath.Dir(source) != dir {
		return source
	}
	name := filepath.Base(source)
	if !nativeSibling(name) {
		return source
	}
	return "./" + name
}

func nativeSibling(name string) bool {
	ext := filepath.Ext(name)
	return filepath.IsLocal(name) && !strings.ContainsAny(name, `/\:`) &&
		(strings.EqualFold(ext, ".osd") || strings.EqualFold(ext, ".osa"))
}

// The working document, undo stack and disk cache always use resolved paths.
// Copy only the records containing links, never the geometry archives.
type sourcePaths struct {
	dir     string
	saving  bool
	changed bool
}

func (p *sourcePaths) link(source, id *string) {
	path := *source
	if p.saving {
		path = siblingSource(p.dir, path)
	} else if name, ok := strings.CutPrefix(path, "./"); ok && nativeSibling(name) {
		path = filepath.Join(p.dir, name)
	}
	if path != *source {
		// A saved tab ID may still identify the original in this process.
		*source, *id = path, ""
		p.changed = true
	}
}

func (p *sourcePaths) assembly(a *cad.AssemblyDoc) *cad.AssemblyDoc {
	if a == nil {
		return nil
	}
	out := *a
	out.Components = slices.Clone(a.Components)
	for i, comp := range a.Components {
		if comp == nil {
			continue
		}
		c := *comp
		p.link(&c.SourcePath, &c.SourceDocID)
		c.EmbeddedAssembly = p.assembly(c.EmbeddedAssembly)
		out.Components[i] = &c
	}
	return &out
}

func (p *sourcePaths) drawing(d *cad.DrawingDoc, ws *WorkspaceManager) *cad.DrawingDoc {
	out := *d
	out.Sheets = slices.Clone(d.Sheets)
	for i, sheet := range d.Sheets {
		sh := *sheet
		sh.Views = slices.Clone(sheet.Views)
		for j, view := range sheet.Views {
			v := *view
			p.link(&v.SourcePath, &v.SourceDocID)
			v.EmbeddedAssembly = p.assembly(v.EmbeddedAssembly)
			sh.Views[j] = &v
		}
		out.Sheets[i] = &sh
	}
	if !p.changed {
		return d
	}
	for i, sh := range out.Sheets {
		// Resolve the live (absolute) side, including drawings opened alone.
		live := sh
		if p.saving {
			live = d.Sheets[i]
		}
		sh.BOMTables = slices.Clone(sh.BOMTables)
		for j, table := range sh.BOMTables {
			if table == nil || len(table.DescOverrides) == 0 {
				continue
			}
			if v := live.View(table.ViewID); v != nil {
				asm, build := v.BOMSource(ws)
				b := *table
				b.RebaseDescriptions(asm, build, func(path string) string { return siblingSource(p.dir, path) }, p.saving)
				sh.BOMTables[j] = &b
			}
		}
	}
	return &out
}

func (t *docTab) marshalRelativeSources(path string, ws *WorkspaceManager) ([]byte, error) {
	p := sourcePaths{dir: filepath.Dir(path), saving: true}
	if t.kind == DocKindDrawing {
		return p.drawing(t.drwDoc, ws).Marshal()
	}
	asm := p.assembly(t.asmDoc)
	asm.SavedExplodeFactor = t.explodeFactor
	return asm.Marshal()
}
