package exchange

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAssemblyCacheCompressedEntry(t *testing.T) {
	worker, err := os.Stat(".")
	if err != nil {
		t.Fatal(err)
	}
	var cache ImportCache
	key := importKey{worker: worker, mode: "import-assembly"}
	data := bytes.Repeat([]byte("OSI1-assembly"), 10000)
	const limit = 1024
	cache.storeWithin(key, cachedImport{archive: data}, limit)
	if cache.entry.rawSize != len(data) || len(cache.entry.archive) > limit {
		t.Fatal("assembly cache budget")
	}
	part := key
	part.mode = "import-step"
	if _, hit := cache.lookup(part); hit {
		t.Fatal("reused assembly as part")
	}
	cache.storeWithin(part, cachedImport{archive: data}, limit)
	other := key
	other.sum[0]++
	cache.storeWithin(other, cachedImport{archive: data}, 8)
	for range 2 {
		entry, ok := cache.lookup(key)
		if !ok || !bytes.Equal(entry.archive, data) {
			t.Fatal("cache lost or shared mutable data")
		}
		entry.archive[0]++
	}
	cache.entry.rawSize--
	if _, hit := cache.lookup(key); hit {
		t.Fatal("accepted incorrect length")
	}
	cache.entry.rawSize++
	cache.entry.archive[len(cache.entry.archive)-1]++
	if _, hit := cache.lookup(key); hit {
		t.Fatal("accepted damaged archive")
	}
}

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
