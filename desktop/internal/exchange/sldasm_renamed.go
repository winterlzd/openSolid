package exchange

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

var errSWReferenceMissing = errors.New("找不到引用文件")

// A creation timestamp alone is not a file ID. Require the saved revision,
// original filename, selected configuration and a saved body partition too.
// These fields are metadata, not a guarantee of geometric equivalence.
type swPartIdentity struct {
	created, modified uint32
	name, id, config  string
}

func swRecordedPart(file *swSourceFile, model *swAssemblyModel) swPartIdentity {
	created, e1 := strconv.ParseUint(file.Created, 10, 32)
	modified, e2 := strconv.ParseUint(model.Modified, 10, 32)
	base := swFileBase(file.Path)
	if e1 != nil || e2 != nil || created == 0 || modified == 0 ||
		!strings.EqualFold(model.Name, strings.TrimSuffix(base, filepath.Ext(base))) ||
		!validSWLabel(model.Config) || !swConfigID(model.ConfigID) {
		return swPartIdentity{}
	}
	return swPartIdentity{uint32(created), uint32(modified), strings.ToLower(model.Name), model.ConfigID, model.Config}
}

func swSavedPartIDs(c swContainer) []swPartIdentity {
	stamp := c.read("ModelStamps", 12)
	if len(stamp) != 12 || stamp.long(0) == 0 || stamp.long(4) == 0 {
		return nil
	}
	keys, ok := swPartKeywords(c)
	if !ok || !swStampMatches(keys.Created, stamp.long(0)) || !validSWLabel(keys.Name) || len(keys.Items) > 512 {
		return nil
	}
	ids, names := map[string]bool{}, map[string]bool{}
	var out []swPartIdentity
	for _, cfg := range keys.Items {
		name := strings.ToLower(cfg.Name)
		if !swConfigID(cfg.ID) || !validSWLabel(cfg.Name) || ids[cfg.ID] || names[name] {
			return nil
		}
		ids[cfg.ID], names[name] = true, true
		if c["Contents/Config-"+cfg.ID+"-Partition"] != nil {
			out = append(out, swPartIdentity{stamp.long(0), stamp.long(4), strings.ToLower(keys.Name), cfg.ID, cfg.Name})
		}
	}
	return out
}

// Search is opt-in and non-recursive. Only do this after ordinary lookup
// reports a missing file. No scanning for ambiguous, unsafe or virtual paths.
// Build the index once and never use a partial index, even for report-only.
func (s *swSearch) renamedPart(ctx context.Context, want swPartIdentity) (swLocation, error) {
	if len(s.extra) == 0 || want.created == 0 {
		return swLocation{}, errSWReferenceMissing
	}
	if s.byIdentity == nil && s.indexErr == nil {
		s.byIdentity = make(map[swPartIdentity]swLocation)
		s.indexErr = s.indexRenamed(ctx)
	}
	if s.indexErr != nil {
		return swLocation{}, s.indexErr
	}
	found, ok := s.byIdentity[want]
	if !ok {
		return swLocation{}, errSWReferenceMissing
	}
	if found.root == nil {
		return swLocation{}, fmt.Errorf("多个改名零件与引用标识和配置匹配，请缩小搜索范围")
	}
	return found, nil
}

func (s *swSearch) indexRenamed(ctx context.Context) error {
	remaining, budget := 256, int64(256<<20)
	for _, root := range s.roots {
		if !s.extra[root] {
			continue
		}
		table, err := s.names(swLocation{root, "."})
		if err != nil {
			return err
		}
		for lower, name := range table {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !strings.HasSuffix(lower, ".sldprt") || strings.HasPrefix(lower, "~$") {
				continue
			}
			if name == "" {
				return fmt.Errorf("搜索目录中有大小写不同的同名零件")
			}
			if !filepath.IsLocal(name) || swFileBase(name) != name {
				continue
			}
			info, err := root.Lstat(name)
			if err != nil {
				return fmt.Errorf("无法检查搜索目录中的零件")
			}
			if !info.Mode().IsRegular() || info.Size() < 512 || info.Size() > partLimit {
				continue
			}
			if remaining == 0 || info.Size() > budget {
				return fmt.Errorf("查找改名零件最多检查 256 个文件、共 256 MiB，请缩小搜索范围")
			}
			loc := swLocation{root, name}
			f, size, err := loc.open()
			if err != nil {
				return err
			}
			if size != info.Size() {
				f.Close()
				return fmt.Errorf("搜索目录中的零件已改变")
			}
			remaining--
			budget -= size
			keys := swSavedPartIDs(swStreams(f, size))
			f.Close()
			for _, key := range keys {
				if old, ok := s.byIdentity[key]; ok {
					// A second physical file with the same metadata cannot
					// be distinguished by insertion order, size or proximity.
					if old.root != nil {
						first, err := old.root.Lstat(old.rel)
						if err == nil && os.SameFile(first, info) {
							continue
						}
					}
					s.byIdentity[key] = swLocation{}
				} else {
					s.byIdentity[key] = loc
				}
			}
		}
	}
	return nil
}

func (k swPartKey) checkRenamed(c swContainer) error {
	if k.renamed.created != 0 && !slices.Contains(swSavedPartIDs(c), k.renamed) {
		return fmt.Errorf("改名零件的引用标识或配置已改变")
	}
	return nil
}
