package cad

import (
	"encoding/json"
	"fmt"
)

// RebuildCopy isolates all mutable parameters, including nested sketch
// projections, resolved datums and topology names. The potentially large
// imported B-Rep archive is immutable, so only copy its metadata.
func (d *Document) RebuildCopy(previous *BuildResult) (*Document, *BuildResult, error) {
	cp, err := d.trialCopy()
	if err != nil {
		return nil, nil, err
	}
	return cp, cp.RebuildFrom(previous), nil
}

// RebuildInput captures mutable inputs while the workspace owns the document.
// The caller may then run RebuildContext without holding the workspace lock.
func (d *Document) RebuildInput() (*Document, error) { return d.trialCopy() }

func (d *Document) trialCopy() (*Document, error) {
	if d == nil {
		return nil, fmt.Errorf("未找到零件文档")
	}
	source := *d
	source.Imported = nil
	data, err := json.Marshal(&source)
	if err != nil {
		return nil, fmt.Errorf("无法复制重建参数：%w", err)
	}
	var cp Document
	if err = json.Unmarshal(data, &cp); err != nil {
		return nil, err
	}
	if d.Imported != nil {
		base := *d.Imported
		if p := base.Parasolid; p != nil {
			info := *p
			base.Parasolid = &info
		}
		cp.Imported = &base
	}
	return &cp, nil
}
