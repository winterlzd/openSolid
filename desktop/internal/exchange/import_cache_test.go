package exchange

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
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
	if cache.entries[0].entry.rawSize != len(data) || len(cache.entries[0].entry.archive) > limit {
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
	cache.entries[0].entry.rawSize--
	if _, hit := cache.lookup(key); hit {
		t.Fatal("accepted incorrect length")
	}
	cache.entries[0].entry.rawSize++
	cache.entries[0].entry.archive[len(cache.entries[0].entry.archive)-1]++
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

func TestSolidWorksDefinitionCache(t *testing.T) {
	worker, err := os.Stat(".")
	if err != nil {
		t.Fatal(err)
	}
	var cache ImportCache
	a := importKey{worker: worker, reader: worker, mode: "import-sldprt:0"}
	b, c := a, a
	b.mode = "import-sldprt:1"
	c.sum[0]++
	v := cachedImport{archive: []byte("abc"), sw: swTranslation{retained: "xyz", Directory: &sketchDirectory{}}}
	v.sw.HiddenSolids = []uint32{1}
	for _, k := range []importKey{a, b} {
		cache.storeWithin(k, v, 12)
	}
	v.sw.HiddenSolids[0] = 3
	v.sw.Directory.Features.Size = 1
	check := func(key importKey) {
		t.Helper()
		got, hit := cache.lookup(key)
		if !hit || got.sw.HiddenSolids[0] != 1 || got.sw.Directory.Features.Size != 0 || string(got.archive) != "abc" {
			t.Fatal("lost or shared a cached definition", hit)
		}
		got.sw.HiddenSolids[0] = 2
		got.sw.Directory.Features.Size = 42
		got.archive[0]++
	}
	check(a)
	// Each entry uses 3 bytes of archive and 3 of retained geometry.
	cache.storeWithin(c, v, 12)
	if _, hit := cache.lookup(b); hit {
		t.Fatal("did not evict the least recently used configuration")
	}
	check(a)
	cache.storeWithin(a, v, 12)
	if len(cache.entries) != 2 {
		t.Fatal("cached duplicate definition")
	}
	for i := 0; i < 300; i++ {
		a.sum[0], a.sum[1] = byte(i), byte(i>>8)
		cache.store(a, v)
	}
	if len(cache.entries) != 256 {
		t.Fatal("unbounded definition count", len(cache.entries))
	}
}

// Set OPEN_SOLID_BENCH_SLDASM to an assembly with all its references.
// Each iteration uses a new workspace, then reopens the same assembly.
func BenchmarkSolidWorksAssemblyOpen(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_SLDASM")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_SLDASM to a local .sldasm file")
	}
	var cold, warm time.Duration
	var hits, definitions int
	for b.Loop() {
		var cache ImportCache
		start := time.Now()
		_, first, err := ImportSolidWorksAssemblyWithCache(b.Context(), path, SolidWorksAssemblyOptions{}, &cache)
		if err != nil {
			b.Fatal(err)
		}
		opened := time.Now()
		_, second, err := ImportSolidWorksAssemblyWithCache(b.Context(), path, SolidWorksAssemblyOptions{}, &cache)
		if err != nil {
			b.Fatal(err)
		}
		cold += opened.Sub(start)
		warm += time.Since(opened)
		if first.Loaded != second.Loaded || first.Definitions != second.Definitions || first.CachedDefinitions != 0 {
			b.Fatal("inconsistent instance or source definition count")
		}
		hits += second.CachedDefinitions
		definitions += second.Definitions
	}
	b.ReportMetric(float64(cold)/float64(time.Millisecond)/float64(b.N), "ms/first")
	b.ReportMetric(float64(warm)/float64(time.Millisecond)/float64(b.N), "ms/reopen")
	if definitions > 0 {
		b.ReportMetric(100*float64(hits)/float64(definitions), "%hits")
	}
}

func TestSolidWorksLargeDefinitionCache(t *testing.T) {
	worker, err := os.Stat(".")
	if err != nil {
		t.Fatal(err)
	}
	a := importKey{worker: worker, reader: worker, mode: "import-sldprt:1"}
	b := a
	b.mode = "import-sldprt:2"
	src := bytes.Repeat([]byte("ABCD"), 2<<20)
	const overhead = 1024
	const budget = 9 << 20
	var cache ImportCache
	for _, k := range []importKey{a, b} {
		cache.storeWithin(k, cachedImport{archive: src, sw: swTranslation{retained: string(src[:overhead])}}, budget)
	}
	if len(cache.entries) != 2 || cache.entries[0].entry.rawSize != len(src) {
		t.Fatal("two compressed configurations should fit")
	}
	src[0]++
	for _, k := range []importKey{b, a} {
		item, hit := cache.lookup(k)
		if !hit || len(item.sw.retained) != overhead || len(item.archive) != len(src) || item.archive[0] != 'A' || !bytes.Equal(item.archive[1:], src[1:]) {
			t.Fatal("configuration changed")
		}
		item.archive[0]++
	}
	// No space for compressed data after counting the retained geometry.
	cache.storeWithin(a, cachedImport{archive: src[:1024], sw: swTranslation{retained: string(src[:overhead])}}, overhead)
	if got, hit := cache.lookup(a); !hit || got.archive[0] != 'A' {
		t.Fatal("failed insertion evicted a usable hit")
	}
	// Account for the decoded size of all entries without allocating 128 MiB.
	cache.entries[0].entry.rawSize = maxAssemblyImportArchiveLen - len(cache.entries[0].entry.sw.retained)
	c := a
	c.sum[0]++
	cache.storeWithin(c, cachedImport{archive: src[:1]}, budget)
	if len(cache.entries) != 1 || cache.entries[0].key.sum != c.sum {
		t.Fatal("oversized decoded set")
	}
}
