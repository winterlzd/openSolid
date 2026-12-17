package exchange

import (
	"bytes"
	"compress/zlib"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Older parts store the same configuration streams in an OLE compound
// file. Read just the two metadata streams from the immutable staged copy.
// An unsupported layout is a missing sketch source, never a geometry error.
func recoverCompoundSketches(doc *cad.Document, path, config string) *swFeatureIndex {
	n, err := strconv.ParseUint(config, 10, 31)
	if err != nil || strconv.FormatUint(n, 10) != config {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || stat.Size() > partLimit {
		return nil
	}
	keys, features := compoundMetadata(f, stat.Size(), config)
	if len(keys) == 0 || len(features) == 0 {
		return nil
	}
	return recoverSketches(doc, keys, features)
}

const (
	swEnd  uint32 = 0xfffffffe
	swFree uint32 = 0xffffffff
)

type swSectorTable struct {
	data  io.ReaderAt
	base  int64
	width int
	count uint32
	next  []uint32
}

func (t *swSectorTable) sector(id uint32) swRecord {
	if id >= t.count {
		return nil
	}
	p := make(swRecord, t.width)
	if _, err := t.data.ReadAt(p, t.base+int64(id)*int64(t.width)); err != nil {
		return nil
	}
	return p
}

// A sector belongs to at most one stream. Consume its link on first use,
// rejecting cycles, overlapping chains, reserved sectors and short reads.
// Only the version 3 directory has an unknown byte length (-1).
func (t *swSectorTable) chain(id uint32, size, limit int) swRecord {
	if size == 0 || size > limit || size < -1 {
		return nil
	}
	var out swRecord
	for id != swEnd {
		if id >= t.count || int(id) >= len(t.next) || len(out) >= limit || (size > 0 && len(out) >= size) {
			return nil
		}
		next := t.next[id]
		if next != swEnd && next >= t.count {
			return nil
		}
		part := t.sector(id)
		if len(part) != t.width {
			return nil
		}
		t.next[id] = swFree
		out = append(out, part...)
		id = next
	}
	if size < 0 {
		return out
	}
	if len(out) < size {
		return nil
	}
	return out[:size]
}

func swFAT(b swRecord) []uint32 {
	out := make([]uint32, len(b)/4)
	for i := range out {
		out[i] = b.long(4 * i)
	}
	return out
}

func swCompoundTable(f io.ReaderAt, size int64, h swRecord) *swSectorTable {
	if len(h) != 512 || !bytes.Equal(h[:8], []byte{208, 207, 17, 224, 161, 177, 26, 225}) ||
		h.word(28) != 0xfffe || h.word(32) != 6 || h.long(56) != 4096 || size > partLimit {
		return nil
	}
	version, shift := h.word(26), h.word(30)
	if !(version == 3 && shift == 9 || version == 4 && shift == 12) {
		return nil
	}
	width := int64(1 << shift)
	if size < width*2 || size%width != 0 {
		return nil
	}
	t := &swSectorTable{data: f, width: int(width), base: width, count: uint32(size/width - 1)}
	want, ext := h.long(44), h.long(72)
	// Resaved assemblies may retain many preallocated FAT sectors after
	// shrinking. Validate all reservations but only load links for sectors
	// actually present, bounded by the physical file length.
	if want == 0 || want > t.count || ext > t.count-want {
		return nil
	}
	fatIDs := make([]uint32, 0, want)
	used := map[uint32]bool{}
	ids, next := h[76:], h.long(68)
	for i := uint32(0); ; i++ {
		for _, j := range swFAT(ids) {
			if j == swFree {
				continue
			}
			if j >= t.count || used[j] || len(fatIDs) >= int(want) {
				return nil
			}
			used[j] = true
			fatIDs = append(fatIDs, j)
		}
		if i == ext {
			break
		}
		if used[next] {
			return nil
		}
		used[next] = true
		p := t.sector(next)
		if len(p) == 0 {
			return nil
		}
		ids, next = p[:t.width-4], p.long(t.width-4)
	}
	if next != swEnd || len(fatIDs) != int(want) {
		return nil
	}
	for _, id := range fatIDs {
		if len(t.next) >= int(t.count) {
			break
		}
		b := t.sector(id)
		if b == nil {
			return nil
		}
		t.next = append(t.next, swFAT(b)...)
	}
	if len(t.next) < int(t.count) {
		return nil
	}
	for id := range used {
		if t.next[id] != 0xfffffffd && t.next[id] != 0xfffffffc {
			return nil
		}
	}
	return t
}

// Walk only the immediate children of a storage using the directory's
// sibling tree. An identically named stream under another storage cannot
// impersonate the saved configuration. No recursion on document data.
func swChildren(dir swRecord, parent swRecord, seen map[uint32]bool) map[string]swRecord {
	out := map[string]swRecord{}
	q := []uint32{parent.long(76)}
	for len(q) > 0 {
		id := q[len(q)-1]
		q = q[:len(q)-1]
		if id == swFree {
			continue
		}
		if id == 0 || id >= uint32(len(dir)/128) || seen[id] {
			return nil
		}
		seen[id] = true
		e := dir[int(id)*128:][:128]
		n := e.word(64)
		if n < 4 || n > 64 || n%2 != 0 || e.word(n-2) != 0 || (e[66] != 1 && e[66] != 2) {
			return nil
		}
		var name [31]uint16
		for i := range n/2 - 1 {
			name[i] = uint16(e.word(i * 2))
		}
		s := string(utf16.Decode(name[:n/2-1]))
		if out[s] != nil {
			return nil
		}
		out[s] = e
		q = append(q, e.long(68), e.long(72))
	}
	return out
}

func swStreamSize(e swRecord) int {
	if len(e) != 128 || e.long(124) != 0 || e.long(120) > partLimit {
		return 0
	}
	return int(e.long(120))
}

func compoundMetadata(f io.ReaderAt, size int64, config string) ([]byte, []byte) {
	c := swCompoundStreams(f, size)
	name := "Contents/Config-" + config + "-"
	if c[name+"Partition"] == nil {
		return nil, nil
	}
	keys := c.read("swXmlContents/KeyWords", 1<<20)
	if len(keys) == 0 {
		return nil, nil
	}
	return keys, c.read(name+"ResolvedFeatures", 16<<20)
}

// Stream data is loaded on demand. Only named document stores are exposed,
// never arbitrary nested OLE objects or third-party application storage.
func swCompoundStreams(f io.ReaderAt, size int64) swContainer {
	h := make(swRecord, 512)
	if _, err := f.ReadAt(h, 0); err != nil {
		return nil
	}
	t := swCompoundTable(f, size, h)
	if t == nil {
		return nil
	}
	dirSize := -1
	if h.word(26) == 4 {
		dirSize = int(h.long(40)) * t.width
	}
	dir := t.chain(h.long(48), dirSize, 8<<20)
	if len(dir) < 128 || dir[66] != 5 {
		return nil
	}
	root := dir[:128]
	seen := map[uint32]bool{}
	top := swChildren(dir, root, seen)
	children := func(name string) map[string]swRecord {
		if e := top[name]; e != nil && e[66] == 1 {
			return swChildren(dir, e, seen)
		}
		return nil
	}
	var mini *swSectorTable
	read := func(e swRecord, compressed bool, limit int) swRecord {
		n := swStreamSize(e)
		if n == 0 || n > limit || e[66] != 2 {
			return nil
		}
		table := t
		if n < 4096 {
			if mini == nil {
				m := t.chain(h.long(60), int(h.long(64))*t.width, 2<<20)
				data := t.chain(root.long(116), swStreamSize(root), 16<<20)
				if len(m) == 0 || len(data) == 0 || len(data)%64 != 0 {
					return nil
				}
				mini = &swSectorTable{data: bytes.NewReader(data), width: 64, count: uint32(len(data) / 64), next: swFAT(m)}
			}
			table = mini
		}
		raw := table.chain(e.long(116), n, limit)
		if compressed {
			return swZLB(raw, limit)
		}
		return raw
	}
	out := swContainer{}
	for _, name := range []string{"", "Contents", "swXmlContents", "VirtualComp", "SheetPreviews", "Images", "docProps"} {
		prefix, entries := "", top
		if name != "" {
			prefix, entries = name+"/", children(name)
		}
		for key, e := range entries {
			if e[66] != 2 || swStreamSize(e) == 0 {
				continue
			}
			stem, compressed := strings.CutSuffix(key, "__ZLB")
			if strings.ContainsAny(stem, "/\\") {
				continue
			}
			full := prefix + stem
			if _, found := out[full]; found {
				out[full] = nil
				continue
			}
			out[full] = func(limit int) swRecord { return read(e, compressed, limit) }
		}
	}
	return out
}

// __ZLB has a format GUID, one or more length-prefixed zlib members and
// a zero-length terminator. Verify each Adler-32 and bound the total.
func swZLB(b swRecord, limit int) swRecord {
	guid := []byte{0x23, 0x1d, 0xd5, 0x71, 0xda, 0x81, 0x48, 0xa2, 0xa8, 0x58, 0x98, 0xb2, 0x1b, 0x89, 0xef, 0x99}
	if !bytes.HasPrefix(b, guid) {
		return nil
	}
	var out swRecord
	b = b[len(guid):]
	for chunks := 0; len(b) >= 8 && chunks <= 512; chunks++ {
		n, m := int(b.long(0)), int(b.long(4))
		b = b[8:]
		if n == 0 && m == 0 && len(b) == 0 {
			return out
		}
		if n <= 0 || n > limit-len(out) || m <= 0 || m > len(b) {
			return nil
		}
		src := bytes.NewReader(b[:m])
		r, err := zlib.NewReader(src)
		if err != nil {
			return nil
		}
		p, err := io.ReadAll(io.LimitReader(r, int64(n)+1))
		if r.Close() != nil || err != nil || len(p) != n || src.Len() != 0 {
			return nil
		}
		out = append(out, p...)
		b = b[m:]
	}
	return nil
}
