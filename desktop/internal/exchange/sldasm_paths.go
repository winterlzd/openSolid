package exchange

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// No source-supplied absolute path, drive, UNC share or parent traversal is
// ever opened. Rebase relative paths onto roots supplied by the caller.
// Case folding lets a Windows assembly travel to a case-sensitive filesystem.
// Collisions remain unresolved rather than selecting an arbitrary part.
type swSearch struct {
	roots      []*os.Root
	extra      map[*os.Root]bool
	byIdentity map[swPartIdentity]swLocation
	indexErr   error
	dirs       map[swLocation]map[string]string
	entries    int
}

type swLocation struct {
	root *os.Root
	rel  string
}

func newSWSearch(assembly string, extra []string) (*swSearch, error) {
	if len(extra) > 8 {
		return nil, fmt.Errorf("装配搜索目录最多 8 个")
	}
	s := &swSearch{extra: map[*os.Root]bool{}, dirs: map[swLocation]map[string]string{}}
	seen := map[string]*os.Root{}
	for i, base := range append([]string{filepath.Dir(assembly)}, extra...) {
		if i != 0 && !filepath.IsAbs(base) {
			s.close()
			return nil, fmt.Errorf("附加搜索目录需要绝对路径")
		}
		dir, err := filepath.Abs(base)
		if err != nil {
			s.close()
			return nil, err
		}
		if root := seen[dir]; root != nil {
			s.extra[root] = true
			continue
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			s.close()
			return nil, err
		}
		seen[dir] = root
		if i > 0 {
			s.extra[root] = true
		}
		s.roots = append(s.roots, root)
	}
	return s, nil
}
func (s *swSearch) close() {
	for _, r := range s.roots {
		r.Close()
	}
}

func (s *swSearch) names(loc swLocation) (map[string]string, error) {
	if table, ok := s.dirs[loc]; ok {
		return table, nil
	}
	if len(s.dirs) >= 512 || s.entries >= 65536 {
		return nil, fmt.Errorf("装配引用搜索范围过大")
	}
	f, err := loc.root.Open(loc.rel)
	if err != nil {
		return nil, fmt.Errorf("无法读取引用目录")
	}
	defer f.Close()
	batch, err := f.ReadDir(65537 - s.entries)
	if err != nil && err != io.EOF {
		return nil, fmt.Errorf("无法读取引用目录")
	}
	s.entries += len(batch)
	if s.entries > 65536 {
		return nil, fmt.Errorf("装配引用搜索范围过大")
	}
	table := map[string]string{}
	for _, entry := range batch {
		key := strings.ToLower(entry.Name())
		if _, ok := table[key]; ok {
			table[key] = ""
		} else {
			table[key] = entry.Name()
		}
	}
	s.dirs[loc] = table
	return table, nil
}

func (s *swSearch) lookup(root *os.Root, rel string) (swLocation, error) {
	loc := swLocation{root: root, rel: "."}
	items := strings.Split(rel, "/")
	for i, part := range items {
		table, err := s.names(loc)
		if err != nil {
			return swLocation{}, err
		}
		actual, ok := table[strings.ToLower(part)]
		if !ok {
			return swLocation{}, nil
		}
		if actual == "" {
			return swLocation{}, fmt.Errorf("大小写不同的同名引用有歧义")
		}
		loc.rel = filepath.Join(loc.rel, actual)
		st, err := root.Lstat(loc.rel)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return swLocation{}, fmt.Errorf("引用不可读或包含符号链接")
		}
		if i < len(items)-1 {
			if !st.IsDir() {
				return swLocation{}, nil
			}
		} else if !st.Mode().IsRegular() || st.Size() < 512 || st.Size() > partLimit {
			return swLocation{}, fmt.Errorf("引用不是有效大小的普通文件")
		}
	}
	return loc, nil
}

func swRelativePath(source, recorded string) string {
	rel := strings.ReplaceAll(recorded, "\\", "/")
	base := path.Dir(strings.ReplaceAll(source, "\\", "/")) + "/"
	if len(rel) > len(base) && strings.EqualFold(rel[:len(base)], base) {
		rel = rel[len(base):]
	}
	rel = strings.TrimPrefix(rel, "./")
	if strings.ContainsAny(rel, ":\\") || !filepath.IsLocal(filepath.FromSlash(rel)) || strings.HasPrefix(rel, "/") {
		return ""
	}
	items := strings.Split(rel, "/")
	if len(items) > 16 {
		return ""
	}
	for _, item := range items {
		if item == "." || item == ".." || !validSWLabel(item) {
			return ""
		}
	}
	return rel
}

func (s *swSearch) resolve(source, recorded, ext string) (swLocation, error) {
	base := swFileBase(recorded)
	if base == "" || !filepath.IsLocal(base) || !strings.EqualFold(filepath.Ext(base), ext) {
		return swLocation{}, fmt.Errorf("引用名称或扩展名无效")
	}
	rel := swRelativePath(source, recorded)
	paths := []string{base}
	if rel != "" && rel != base {
		paths = []string{rel, base}
	}
	for _, name := range paths {
		var found swLocation
		for _, root := range s.roots {
			loc, err := s.lookup(root, name)
			if err != nil {
				return swLocation{}, err
			}
			if loc.root == nil {
				continue
			}
			if found.root != nil {
				one, e1 := found.root.Lstat(found.rel)
				two, e2 := loc.root.Lstat(loc.rel)
				if e1 != nil || e2 != nil || !os.SameFile(one, two) {
					return swLocation{}, fmt.Errorf("搜索目录中存在多个同名引用")
				}
			}
			found = loc
		}
		if found.root != nil {
			return found, nil
		}
	}
	return swLocation{}, errSWReferenceMissing
}

func (loc swLocation) open() (*os.File, int64, error) {
	expected, err := loc.root.Lstat(loc.rel)
	if err != nil || !expected.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("引用文件已改变")
	}
	f, err := loc.root.Open(loc.rel)
	if err != nil {
		return nil, 0, fmt.Errorf("无法打开引用文件")
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 512 || st.Size() > partLimit || !os.SameFile(expected, st) {
		f.Close()
		return nil, 0, fmt.Errorf("引用文件已改变或超出大小限制")
	}
	return f, st.Size(), nil
}
