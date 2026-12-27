package main

import (
	"path/filepath"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// FileReference describes a saved occurrence or drawing view. A SOLIDWORKS
// basename documents provenance. It is never a live path to be followed.
type FileReference struct {
	Index         int    `json:"index"`
	Depth         int    `json:"depth"`
	Use           string `json:"use"`
	File          string `json:"file"`
	Original      string `json:"original,omitempty"`
	Folder        string `json:"folder,omitempty"`
	Configuration string `json:"configuration,omitempty"`
	Status        string `json:"status"`
	Suppressed    bool   `json:"suppressed,omitempty"`
	Hidden        bool   `json:"hidden,omitempty"`
}

type ReferenceList struct {
	// Immutable embedded archive bytes by storage allocation and by reference.
	ArchiveBytes    int64           `json:"archiveBytes,omitempty"`
	ReferencedBytes int64           `json:"referencedBytes,omitempty"`
	DocID           string          `json:"docId"`
	Revision        int             `json:"revision"`
	Title           string          `json:"title"`
	Rows            []FileReference `json:"rows"`
	Truncated       bool            `json:"truncated,omitempty"`
}

// DocumentReferences snapshots references already known to the document.
// No filesystem lookups, loading, or rebuilds are needed to open the list.
func (s *Solid) DocumentReferences() ReferenceList {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ws.references(s.ws.activeTab())
}

func referenceBase(s string) string {
	if s == "" {
		return ""
	}
	return filepath.Base(strings.ReplaceAll(s, "\\", "/"))
}

func (w *WorkspaceManager) references(t *docTab) ReferenceList {
	report := ReferenceList{DocID: t.id, Revision: t.rev, Title: t.title(), Rows: []FileReference{}}
	// Prevent a hierarchy shared by many drawing views from expanding into
	// an unbounded response. Never label a partial result as a complete list.
	add := func(r FileReference) bool {
		if len(report.Rows) >= 16384 {
			report.Truncated = true
			return false
		}
		r.Index = len(report.Rows) + 1
		report.Rows = append(report.Rows, r)
		return true
	}
	type storage struct {
		start  *byte
		length int
	}
	seen := map[storage]bool{}
	record := func(doc *cad.Document) {
		if doc == nil || doc.Imported == nil || len(doc.Imported.Archive) == 0 {
			return
		}
		data := doc.Imported.Archive
		key := storage{&data[0], len(data)}
		report.ReferencedBytes += int64(len(data))
		if !seen[key] {
			seen[key] = true
			report.ArchiveBytes += int64(len(data))
		}
	}
	link := func(name, id, path string, part *cad.Document, assembly *cad.AssemblyDoc) FileReference {
		r := FileReference{Use: name, Status: "embedded"}
		if part != nil {
			r.File = part.Title
		} else if assembly != nil {
			r.File = assembly.Title
		} else {
			r.Status = "unresolved"
		}
		if id != "" {
			if src := w.findTab(id); src != nil {
				r.Status = "open"
				r.File = src.title()
				path = src.path
			} else if path == "" && r.Status == "embedded" {
				r.Status = "snapshot"
			}
		}
		if path != "" {
			if r.Status != "open" {
				r.Status = "linked"
			}
			r.File = referenceBase(path)
			if i := strings.LastIndexAny(path, "/\\"); i >= 0 {
				r.Folder = path[:i+1]
			}
		}
		return r
	}

	var tree func(*cad.AssemblyDoc, int, bool, bool)
	tree = func(a *cad.AssemblyDoc, depth int, suppressed, hidden bool) {
		if a == nil || report.Truncated {
			return
		}
		if depth > 32 {
			report.Truncated = true
			return
		}
		for _, c := range a.Components {
			if c == nil {
				continue
			}
			row := link(c.Name, c.SourceDocID, c.SourcePath, c.EmbeddedPart, c.EmbeddedAssembly)
			row.Depth = depth
			row.Suppressed = suppressed || c.Suppressed
			row.Hidden = hidden || c.Hidden
			row.Configuration = c.ConfigurationID
			if c.EmbeddedPart != nil && c.ConfigurationID != "" {
				for _, cfg := range c.EmbeddedPart.ConfigurationChoices() {
					if cfg.ID == c.ConfigurationID {
						row.Configuration = cfg.Name
						break
					}
				}
			}
			if sw := c.SolidWorks; sw != nil && c.SourceDocID == "" && c.SourcePath == "" {
				row.Configuration = sw.Configuration
				row.File = referenceBase(sw.File)
				switch {
				case sw.Unavailable:
					row.Status = "unresolved"
				case sw.Inferred:
					row.Status = "inferred"
				case sw.MeshOnly:
					row.Status = "mesh"
				case sw.BodyPartition:
					row.Status = "partition"
				case sw.Virtual:
					row.Status = "virtual"
				case sw.ResolvedFile != "":
					row.Status = "renamed"
					row.Original, row.File = row.File, referenceBase(sw.ResolvedFile)
				case c.Suppressed && c.EmbeddedPart == nil && c.EmbeddedAssembly == nil:
					row.Status = "suppressed"
				default:
					row.Status = "imported"
				}
			} else if c.ToolboxSpec != nil {
				row.Status = "toolbox"
			}
			if !add(row) {
				return
			}
			record(c.EmbeddedPart)
			tree(c.EmbeddedAssembly, depth+1, row.Suppressed, row.Hidden)
			if report.Truncated {
				return
			}
		}
	}
	if t.asmDoc != nil {
		tree(t.asmDoc, 0, false, false)
	}
	if t.drwDoc != nil {
		for _, sh := range t.drwDoc.Sheets {
			if sh == nil {
				continue
			}
			if bg := sh.Background; bg != nil {
				for _, v := range bg.Views {
					if v.Model != "" && !add(FileReference{Use: sh.Name + " / " + v.Name, File: referenceBase(v.Model), Configuration: v.Configuration, Status: "static"}) {
						return report
					}
				}
			}
			for _, v := range sh.Views {
				if v == nil || (v.SourceDocID == "" && v.SourcePath == "" && v.EmbeddedPart == nil && v.EmbeddedAssembly == nil) {
					continue
				}
				if !add(link(sh.Name+" / "+v.Name, v.SourceDocID, v.SourcePath, v.EmbeddedPart, v.EmbeddedAssembly)) {
					return report
				}
				record(v.EmbeddedPart)
				tree(v.EmbeddedAssembly, 1, false, false)
				if report.Truncated {
					return report
				}
			}
		}
	}
	return report
}
