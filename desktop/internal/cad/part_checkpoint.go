package cad

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
)

// PartCheckpoint is local to the workspace. Only the immutable import archive
// is shared. JSON carries its digest, all editable fields and the same version
// as a standalone save. Files and recovery copies always include the archive.
type PartCheckpoint struct {
	JSON     string
	archive  []byte
	geometry *retainedSolid
}

func (d *Document) Checkpoint() (*PartCheckpoint, error) {
	// Version selection needs the original archive header.
	state := d.forStorage()
	cp := &PartCheckpoint{}
	if state.Imported != nil {
		base := *state.Imported
		cp.geometry = base.retained
		cp.archive, base.Archive = base.Archive, nil
		state.Imported = &base
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	cp.JSON = string(raw)
	return cp, nil
}

func (cp *PartCheckpoint) document() (*Document, error) {
	if cp == nil {
		return nil, fmt.Errorf("缺少零件历史记录")
	}
	var d Document
	if err := json.Unmarshal([]byte(cp.JSON), &d); err != nil {
		return nil, err
	}
	if d.Imported != nil {
		d.Imported.Archive = cp.archive
		d.Imported.retained = cp.geometry
	}
	return &d, nil
}

// WriteBackup reconstructs the previous save without building a second set of
// display meshes or retaining a base64 copy for the life of the open tab.
func (cp *PartCheckpoint) WriteBackup(w io.Writer) error {
	d, err := cp.document()
	if err != nil {
		return err
	}
	if d.Imported != nil {
		if err := d.Imported.validateArchive(); err != nil {
			return err
		}
	}
	return json.NewEncoder(w).Encode(partForDisk(d))
}

func (cp *PartCheckpoint) Restore() (*Document, error) {
	return cp.restore(nil)
}

func (cp *PartCheckpoint) restore(initial *decodedImport) (*Document, error) {
	d, err := cp.document()
	if err != nil {
		return nil, err
	}
	if err := d.validateWithArchives(nil, initial); err != nil {
		return nil, err
	}
	return d, nil
}

// RestoreAndRebuild hands the freshly validated display meshes to one private
// rebuild. prepare may restore an active sketch or title before evaluation.
func (cp *PartCheckpoint) RestoreAndRebuild(ctx context.Context, previous *BuildResult, prepare func(*Document)) (*Document, *BuildResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var initial decodedImport
	d, err := cp.restore(&initial)
	if err != nil {
		return nil, nil, err
	}
	if prepare != nil {
		prepare(d)
	}
	build, err := d.rebuildContext(ctx, previous, nil, &initial, nil)
	if err != nil {
		return nil, nil, err
	}
	return d, build, nil
}
