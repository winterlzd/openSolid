package exchange

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportCacheComponentsAndIsolation(t *testing.T) {
	dir := t.TempDir()
	component := func(name, contents string) os.FileInfo {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	var cache ImportCache
	key := importKey{worker: component("worker", "w"), reader: component("reader", "r"), mode: "import-sldprt:0"}
	source := cachedImport{archive: []byte{1, 2}, sw: swTranslation{Faces: 6}}
	cache.store(key, source)
	source.archive[0] = 9
	for range 2 {
		got, hit := cache.lookup(key)
		if !hit || got.archive[0] != 1 || got.sw.Faces != 6 {
			t.Fatal("cache shares mutable data with a document")
		}
		got.archive[0] = 3
		got.sw.Faces = 7
	}
	other := key
	other.reader = component("new-reader", "r")
	if _, hit := cache.lookup(other); hit {
		t.Fatal("reader replacement reused the previous archive")
	}
	other = key
	other.worker = component("worker", "updated")
	if _, hit := cache.lookup(other); hit {
		t.Fatal("worker modification reused the previous archive")
	}
	other.mode, other.reader = "import-step", nil
	cache.store(other, cachedImport{archive: []byte{4}})
	if _, hit := cache.lookup(key); hit {
		t.Fatal("a different format must displace the one cached import")
	}
	if got, hit := cache.lookup(other); !hit || got.sw.Faces != 0 || got.archive[0] != 4 {
		t.Fatal("STEP entry retained SLDPRT metadata")
	}
}
