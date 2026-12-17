package exchange

import (
	"bytes"
	"fmt"
	"io"
	"math/bits"
	"os"
)

// swContainer exposes bounded, verified streams from a single file. Keys are
// source document identifiers, never filesystem paths. Callers own the file.
type swContainer map[string]func(int) swRecord

func (c swContainer) read(name string, limit int) swRecord {
	if read := c[name]; read != nil && limit > 0 && limit <= partLimit {
		return read(limit)
	}
	return nil
}

func openSWFile(path string) (*os.File, swContainer, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() || st.Size() < 512 || st.Size() > partLimit {
		return nil, nil, fmt.Errorf("SOLIDWORKS 输入须为 128 MiB 以内的普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	dir := swStreams(f, st.Size())
	if len(dir) == 0 {
		f.Close()
		return nil, nil, fmt.Errorf("SOLIDWORKS 文件目录无效或不受支持")
	}
	return f, dir, nil
}

func swStreams(f io.ReaderAt, size int64) swContainer {
	if size < 512 || size > partLimit {
		return nil
	}
	var header [8]byte
	if _, err := f.ReadAt(header[:], 0); err != nil {
		return nil
	}
	if bytes.Equal(header[:4], []byte{0xd0, 0xcf, 0x11, 0xe0}) {
		return swCompoundStreams(f, size)
	}
	// Modern files have ZIP field layouts with per-file signatures and
	// relative offsets. Filler includes fake end records. Accept a single
	// disk only, with a complete directory exactly ending at this record.
	tail := make(swRecord, min(size, 1<<20))
	at := size - int64(len(tail))
	if _, err := f.ReadAt(tail, at); err != nil {
		return nil
	}
	var attempts int
	for i := len(tail) - 22; i >= 0; i-- {
		end := tail[i:]
		if end.long(4) != 0 || end.word(20) != 0 {
			continue
		}
		n, length, start := end.word(8), int64(end.long(12)), 8+int64(end.long(16))
		if n == 0 || n != end.word(10) || length < int64(n)*47 || length > 8<<20 || start+length != at+int64(i) {
			continue
		}
		if attempts++; attempts > 4 {
			return nil
		}
		dir := make(swRecord, length)
		if _, err := f.ReadAt(dir, start); err != nil {
			return nil
		}
		if c := swModernDirectory(f, dir, start, n, int(header[7]&7)); c != nil {
			return c
		}
	}
	return nil
}

func swModernDirectory(f io.ReaderAt, dir swRecord, end int64, count, shift int) swContainer {
	var central, local uint32
	c := make(swContainer, count)
	for i := 0; i < count; i++ {
		if len(dir) < 46 || dir.word(6) != 20 || dir.word(10) != 8 {
			return nil
		}
		n := dir.word(28)
		next := 46 + n + dir.word(30) + dir.word(32)
		pos := int64(dir.long(42)) + 8
		if n < 1 || n > 1024 || next > len(dir) || pos+int64(30+n) > end {
			return nil
		}
		h := make(swRecord, 30+n)
		if _, err := f.ReadAt(h, pos); err != nil {
			return nil
		}
		if i == 0 {
			central, local = dir.long(0), h.long(0)
		}
		if central != dir.long(0) || local != h.long(0) || !bytes.Equal(dir[6:12], h[4:10]) ||
			!bytes.Equal(dir[16:30], h[14:28]) || !bytes.Equal(dir[46:46+n], h[30:]) {
			return nil
		}
		s := sketchStream{CRC: h.long(14), CompSize: int64(h.long(18)), Size: int64(h.long(22)), DataStart: pos + int64(len(h)+h.word(28))}
		if s.DataStart+s.CompSize > end {
			return nil
		}
		name := h[30:]
		for j := range name {
			name[j] = bits.RotateLeft8(name[j], shift)
		}
		key := string(name)
		if _, exists := c[key]; exists {
			return nil
		}
		c[key] = func(limit int) swRecord { return s.read(f, int64(limit)) }
		dir = dir[next:]
	}
	// The directory length includes filler before the end marker. A real
	// additional central record indicates a conflicting entry count.
	if len(dir) >= 46 && dir.long(0) == central && dir.word(6) == 20 && dir.word(10) == 8 {
		return nil
	}
	return c
}
