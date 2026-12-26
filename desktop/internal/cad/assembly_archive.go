package cad

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

// Standalone .osa files can store each imported archive once at the root.
// Keep small assemblies on the oldest compatible version. Embedded drawings
// still use their existing inline assembly format.
const minAssemblyArchiveSavings = 64 << 10

type assemblyFile struct {
	*AssemblyDoc
	Archives map[string][]byte `json:"sharedArchives,omitempty"`
}

// Call only on a structurally checked tree. prepareAssemblyForMarshal makes a
// private Document for every occurrence, but ImportedBody itself is shared.
func (a *AssemblyDoc) importedParts(yield func(*Document) bool) bool {
	for _, c := range a.Components {
		if d := c.EmbeddedPart; d != nil && d.Imported != nil && !yield(d) {
			return false
		}
		if child := c.EmbeddedAssembly; child != nil && !child.importedParts(yield) {
			return false
		}
	}
	return true
}

// Cap expansion before handing any shared data to the display decoder. The
// OSM1 triangle count follows the 4-byte magic and 44-byte metrics record.
type archiveBudget struct{ count, bytes, triangles, meshTriangles int }

func (b *archiveBudget) add(data []byte, copies int) bool {
	if len(data) >= 12 && string(data[:4]) == "OSG1" {
		n := int(binary.LittleEndian.Uint32(data[8:]))
		if copies < 1 || copies > maxAssemblyComponents-b.count || len(data) > (maxImportedAssemblyArchiveBytes-b.bytes)/copies || n < 1 || n > (maxPlacedMeshTriangles-b.meshTriangles)/copies {
			return false
		}
		b.count += copies
		b.bytes += len(data) * copies
		b.meshTriangles += n * copies
		return true
	}
	if len(data) < 52 || string(data[:4]) != "OSM1" || copies < 1 || copies > maxAssemblyComponents-b.count || len(data) > (maxImportedAssemblyArchiveBytes-b.bytes)/copies {
		return false
	}
	n := int(binary.LittleEndian.Uint32(data[48:52]))
	if n <= 0 || n > (maxImportedAssemblyTriangles-b.triangles)/copies {
		return false
	}
	b.count += copies
	b.bytes += copies * len(data)
	b.triangles += copies * n
	return true
}

// The structural check has bounded linear and circular copies. Include each
// seed's descendants as many times as they will appear in the parent. A
// feature-driven pattern needs its live host to determine the multiplicity,
// so keep that document on the inline format.
func (b *archiveBudget) fits(a *AssemblyDoc, copies int) bool {
	extra := make(map[string]int)
	for _, p := range a.Patterns {
		if p.Suppressed || len(p.SourceIDs) == 0 {
			continue
		}
		n, ok := patternExtraCopies(p)
		if !ok || p.Kind == "pattern_driven" {
			return false
		}
		for _, id := range p.SourceIDs {
			extra[id] += n
		}
	}
	for _, c := range a.Components {
		n := copies
		if !c.Suppressed {
			n *= 1 + extra[c.ID]
		}
		if c.EmbeddedAssembly != nil && !b.fits(c.EmbeddedAssembly, n) {
			return false
		}
		if d := c.EmbeddedPart; d != nil && d.Imported != nil && !b.add(d.Imported.Archive, n) {
			return false
		}
	}
	return true
}

// Only compact files that can be opened under the expansion limits. A native
// assembly can also contain surface archives or larger independent imports.
func (a *AssemblyDoc) detachArchives(disk bool) (map[string][]byte, error) {
	var archives map[string][]byte
	var saved int
	var err error
	complete := a.importedParts(func(d *Document) bool {
		imp := d.Imported
		if archives == nil {
			archives = make(map[string][]byte)
		}
		if prior, ok := archives[imp.SHA256]; ok {
			if !bytes.Equal(prior, imp.Archive) {
				err = fmt.Errorf("零件 %s 的导入几何与相同校验值的归档不一致", d.Title)
				return false
			}
			saved += len(prior)
		} else {
			archives[imp.SHA256] = imp.Archive
		}
		return true
	})
	var budget archiveBudget
	if !complete || len(archives) == 0 || disk && (saved < minAssemblyArchiveSavings || !budget.fits(a, 1)) {
		return nil, err
	}
	a.importedParts(func(d *Document) bool {
		metadata := *d.Imported
		metadata.Archive = nil
		d.Imported = &metadata
		return true
	})
	return archives, nil
}

func MarshalAssembly(a *AssemblyDoc) ([]byte, error) {
	if err := a.ValidateStructure(); err != nil {
		return nil, err
	}
	file, err := assemblyForDisk(prepareAssemblyForMarshal(a))
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(file, "", "  ")
}

func assemblyForDisk(prepared *AssemblyDoc) (*assemblyFile, error) {
	archives, err := prepared.detachArchives(true)
	if err != nil {
		return nil, err
	}
	if len(archives) != 0 {
		prepared.Version = max(prepared.Version, sharedArchiveVersion)
	}
	return &assemblyFile{prepared, archives}, nil
}

func UnmarshalAssembly(data []byte) (*AssemblyDoc, error) {
	return (*AssemblyLoad)(nil).Unmarshal(data)
}

func (load *AssemblyLoad) Unmarshal(data []byte) (*AssemblyDoc, error) {
	var f assemblyFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("装配体格式无法识别: %w", err)
	}
	a := f.AssemblyDoc
	if err := checkAssemblyTree(a); err != nil {
		return nil, err
	}
	if f.Archives != nil {
		if a.Version < sharedArchiveVersion || a.Version > AssemblyVersion || len(f.Archives) == 0 || len(f.Archives) > maxAssemblyComponents {
			return nil, fmt.Errorf("共享几何归档数量或装配体版本无效")
		}
		if err := a.attachArchives(f.Archives, true); err != nil {
			return nil, err
		}
	}
	if err := a.normalizeLoaded(make(map[string][]byte), load); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *AssemblyDoc) attachArchives(archives map[string][]byte, disk bool) error {
	var budget archiveBudget
	used := make(map[string]bool, len(archives))
	if !a.importedParts(func(d *Document) bool {
		imp := d.Imported
		data := archives[imp.SHA256]
		if imp.Archive != nil || len(data) == 0 {
			return false
		}
		imp.Archive = data
		used[imp.SHA256] = true
		return true
	}) || len(used) != len(archives) || disk && !budget.fits(a, 1) {
		return fmt.Errorf("共享几何归档引用无效或实例展开超出限制")
	}
	return nil
}

// AssemblyCheckpoint keeps immutable bytes out of undo frames, trial copies
// and dirty comparisons. Every restore owns fresh editable component records.
type AssemblyCheckpoint struct {
	JSON     string
	archives map[string][]byte
}

func (a *AssemblyDoc) Checkpoint() (*AssemblyCheckpoint, error) {
	if err := a.ValidateStructure(); err != nil {
		return nil, err
	}
	state := prepareAssemblyForMarshal(a)
	archives, err := state.detachArchives(false)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return &AssemblyCheckpoint{string(raw), archives}, nil
}

func (cp *AssemblyCheckpoint) Restore() (*AssemblyDoc, error) {
	return (*AssemblyLoad)(nil).Restore(cp)
}

// Restore validates a history frame and optionally transfers its meshes to
// the immediate undo, redo or canceled-drag rebuild.
func (load *AssemblyLoad) Restore(cp *AssemblyCheckpoint) (*AssemblyDoc, error) {
	a, err := cp.document()
	if err != nil {
		return nil, err
	}
	if err := a.normalizeLoaded(make(map[string][]byte), load); err != nil {
		return nil, err
	}
	return a, nil
}

func (cp *AssemblyCheckpoint) document() (*AssemblyDoc, error) {
	if cp == nil {
		return nil, fmt.Errorf("缺少装配体历史记录")
	}
	var a AssemblyDoc
	if err := json.Unmarshal([]byte(cp.JSON), &a); err != nil {
		return nil, err
	}
	if err := checkAssemblyTree(&a); err != nil {
		return nil, err
	}
	if err := a.attachArchives(cp.archives, false); err != nil {
		return nil, err
	}
	return &a, nil
}

// The checkpoint is already in storage form. Verify each immutable archive
// once without building display meshes or changing saved poses.
func (cp *AssemblyCheckpoint) WriteBackup(w io.Writer) error {
	a, err := cp.document()
	if err != nil {
		return err
	}
	for digest, data := range cp.archives {
		body := ImportedBody{SHA256: digest, Archive: data}
		if err := body.validateArchive(); err != nil {
			return err
		}
	}
	file, err := assemblyForDisk(a)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(file)
}
