// Package exchange runs the optional OCCT helper out of process. The Go app
// stays independent of platform-specific C++ libraries and never looks for an
// executable next to an untrusted CAD document.
package exchange

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const fileLimit = 224 << 20

type Report struct {
	HiddenSolidCount       int               `json:"hiddenSolidCount,omitempty"`
	RevalidatedDefinitions int               `json:"revalidatedDefinitions,omitempty"`
	MassSource             string            `json:"massSource,omitempty"`
	BodyIndices            []int             `json:"bodyIndices,omitempty"`
	FrameID                string            `json:"frameId,omitempty"`
	MassProperties         *cad.ExactMass    `json:"massProperties,omitempty"`
	Parts                  int               `json:"parts,omitempty"`
	Instances              int               `json:"instances,omitempty"`
	Subassemblies          int               `json:"subassemblies,omitempty"`
	Kernel                 string            `json:"kernel"`
	Model                  cad.ExactMetrics  `json:"model,omitzero"`
	Readback               *cad.ExactMetrics `json:"readback,omitempty"`
}

func WorkerPath() (string, error) {
	path := os.Getenv("OPEN_SOLID_OCCT_WORKER")
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		dir := filepath.Dir(exe)
		if runtime.GOOS == "darwin" && filepath.Base(dir) == "MacOS" {
			dir = filepath.Join(filepath.Dir(dir), "Resources")
		}
		path = filepath.Join(dir, "occt", "opensolid-occt")
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
	} else if !filepath.IsAbs(path) {
		return "", fmt.Errorf("OPEN_SOLID_OCCT_WORKER 必须是绝对路径")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
		return "", fmt.Errorf("未找到 OCCT 7.9.3 精确几何组件，请安装含内核的 openSolid 或设置 OPEN_SOLID_OCCT_WORKER")
	}
	return path, nil
}

func Available() bool { _, err := WorkerPath(); return err == nil }

// The bridge writes its own bounded error string. Discard verbose transfer
// progress and bound any additional diagnostics emitted by native libraries.
type errorLog struct{ bytes.Buffer }

func (b *errorLog) Write(p []byte) (int, error) {
	n := min(len(p), 4096-b.Len())
	if n > 0 {
		b.Buffer.Write(p[:n])
	}
	return len(p), nil
}
func run(mode string, prepare func(dir string) error, consume func(dir string, data []byte) error) error {
	return runContext(context.Background(), mode, prepare, consume)
}

func runContext(ctx context.Context, mode string, prepare func(dir string) error, consume func(dir string, data []byte) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return withWorkerDir(func(exe, dir string) error {
		if err := prepare(dir); err != nil {
			return err
		}
		return runPreparedContext(ctx, exe, dir, mode, consume)
	})
}

func withWorkerDir(job func(exe, dir string) error) error {
	exe, err := WorkerPath()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "opensolid-exchange-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return job(exe, dir)
}

func workerContext(parent context.Context, mode string) (context.Context, context.CancelFunc) {
	timeout := 2 * time.Minute
	switch mode {
	case "compare", "inspect-assembly", "import-assembly", "import-step", "import-iges", "import-sldprt",
		"export-step", "export-iges", "export-assembly", "write-step", "write-iges", "write-assembly":
		// Reading a part with hundreds of spline trims may also take
		// several minutes, especially when importing an assembly.
		// Bidirectional Boolean cuts can exceed a single inspection on
		// large gear trains. Product trees require per-component checks.
		// Verified exports integrate the source and the reloaded shape.
		// A shorter request deadline or explicit cancellation still wins.
		timeout = 6 * time.Minute
	}
	return context.WithTimeout(parent, timeout)
}

func runPreparedContext(parent context.Context, exe, dir, mode string, consume func(string, []byte) error) error {
	ctx, cancel := workerContext(parent, mode)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, mode)
	configureWorker(cmd)
	cmd.Dir = dir
	var log errorLog
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		if parent.Err() != nil {
			return parent.Err()
		}
		if ctx.Err() != nil {
			return fmt.Errorf("精确几何处理超时")
		}
		msg := strings.TrimSpace(log.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("OCCT 处理失败：%s", msg)
	}
	if err := parent.Err(); err != nil {
		return err
	}
	path := filepath.Join(dir, "result.bin")
	st, err := os.Stat(path)
	writeOnly := mode == "write-step" || mode == "write-iges" || mode == "write-assembly"
	if err != nil || !st.Mode().IsRegular() || st.Size() > fileLimit || (writeOnly && st.Size() != 4) || (!writeOnly && st.Size() < 48) {
		return fmt.Errorf("精确建模结果为空或过大")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if writeOnly {
		if string(data) != "OSW1" {
			return fmt.Errorf("精确写出组件协议不匹配")
		}
		return consume(dir, data)
	}
	if len(data) < 48 {
		return fmt.Errorf("精确建模组件返回的数据过短")
	}
	header := string(data[:4])
	valid := header == "OSM1" || header == "OSM2"
	switch mode {
	case "import-assembly":
		valid = header == "OSI1"
	case "check-assembly":
		valid = header == "OSC1"
	case "measure":
		valid = header == "OMD1"
	}
	if !valid {
		return fmt.Errorf("精确建模组件协议不匹配")
	}
	return consume(dir, data)
}

func Import(path, format string) (*cad.ImportedBody, error) {
	body, _, err := ImportWithCache(path, format, nil)
	return body, err
}

// ImportCache keeps one immutable import or a bounded set of SLDPRT
// definitions per workspace. It never stores source paths, assemblies'
// external references, or document edits.
type ImportCache struct {
	mu      sync.Mutex
	entries []importSlot // most recently used first
}

type importSlot struct {
	key   importKey
	entry cachedImport
}

type importKey struct {
	worker, reader os.FileInfo
	mode           string
	sum            [sha256.Size]byte
}

type cachedImport struct {
	archive []byte
	rawSize int // original byte length when archive holds a zlib stream
	sw      swTranslation
}

func sameImportComponent(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// The summary is a value except for the optional sketch directory and
// the visibility list. Neither may alias an editable document.
func (sw swTranslation) clone() swTranslation {
	sw.HiddenSolids = slices.Clone(sw.HiddenSolids)
	if sw.Directory != nil {
		d := *sw.Directory
		sw.Directory = &d
	}
	return sw
}

func (c *ImportCache) find(key importKey) (cachedImport, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, slot := range c.entries {
		k := slot.key
		if k.worker == nil || k.mode != key.mode || k.sum != key.sum ||
			!sameImportComponent(k.worker, key.worker) || !sameImportComponent(k.reader, key.reader) {
			continue
		}
		if i != 0 {
			copy(c.entries[1:i+1], c.entries[:i])
			c.entries[0] = slot
		}
		return slot.entry, true
	}
	return cachedImport{}, false
}

func (c *ImportCache) lookup(key importKey) (cachedImport, bool) {
	if c == nil {
		return cachedImport{}, false
	}
	entry, ok := c.find(key)
	if !ok {
		return cachedImport{}, false
	}
	entry.sw = entry.sw.clone()
	if n := entry.rawSize; n != 0 {
		if n < 0 || n > maxAssemblyImportArchiveLen {
			return cachedImport{}, false
		}
		reader, err := zlib.NewReader(bytes.NewReader(entry.archive))
		if err != nil {
			return cachedImport{}, false
		}
		defer reader.Close()
		// Read one extra byte to check the exact length and stream checksum.
		data := make([]byte, n+1)
		if size, err := io.ReadFull(reader, data); size != n || err != io.ErrUnexpectedEOF {
			return cachedImport{}, false
		}
		entry.archive, entry.rawSize = data[:n:n], 0
	} else {
		entry.archive = bytes.Clone(entry.archive)
	}
	return entry, true
}

func (c *ImportCache) store(key importKey, entry cachedImport) {
	c.storeWithin(key, entry, 64<<20)
}

// Large SLDPRT definitions can otherwise evict each other during an
// assembly open. Bound both retained bytes and the decompressed working
// set. Keep small parts uncompressed for cheap independent opens.
func compressCachedArchive(src []byte, limit int) []byte {
	if limit <= 0 || len(src) == 0 || len(src) > maxAssemblyImportArchiveLen {
		return nil
	}
	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	if err != nil {
		return nil
	}
	for len(src) > 0 {
		n := min(len(src), 256<<10)
		if _, err := w.Write(src[:n]); err != nil || buf.Len() > limit {
			return nil
		}
		src = src[n:]
	}
	if w.Close() != nil || buf.Len() > limit {
		return nil
	}
	return buf.Bytes()
}

func (entry cachedImport) expandedSize() int {
	return max(len(entry.archive), entry.rawSize) + len(entry.sw.retained)
}

func (c *ImportCache) storeWithin(key importKey, entry cachedImport, limit int) {
	if c == nil || entry.rawSize != 0 || entry.expandedSize() > maxAssemblyImportArchiveLen {
		return
	}
	available := limit - len(entry.sw.retained)
	part := key.reader != nil && strings.HasPrefix(key.mode, "import-sldprt:")
	large := len(entry.archive) > available
	if large && key.mode != "import-assembly" && !part {
		return
	}
	if large || part && len(entry.archive) >= 8<<20 {
		// Only pay for decompression when it can keep a large import in
		// cache or yield a substantial saving.
		target := available
		if !large {
			target = len(entry.archive) * 7 / 8
		}
		if data := compressCachedArchive(entry.archive, target); data != nil {
			entry.rawSize, entry.archive = len(entry.archive), data
		} else if large {
			return
		}
	}
	entry.archive = bytes.Clone(entry.archive)
	entry.sw = entry.sw.clone()
	c.mu.Lock()
	defer c.mu.Unlock()
	// STEP and IGES occupy the whole slot. Keep multiple SOLIDWORKS
	// definitions only under the same reader and worker, sharing the
	// original byte budget across all parts and configurations.
	keep := c.entries[:0]
	if key.reader != nil && len(c.entries) != 0 &&
		sameImportComponent(key.worker, c.entries[0].key.worker) &&
		sameImportComponent(key.reader, c.entries[0].key.reader) {
		free := limit - len(entry.archive) - len(entry.sw.retained)
		expanded := maxAssemblyImportArchiveLen - entry.expandedSize()
		for _, slot := range c.entries {
			if slot.key.mode == key.mode && slot.key.sum == key.sum {
				continue
			}
			size := len(slot.entry.archive) + len(slot.entry.sw.retained)
			if size > free || slot.entry.expandedSize() > expanded || len(keep) == 255 {
				break
			}
			free -= size
			expanded -= slot.entry.expandedSize()
			keep = append(keep, slot)
		}
	}
	clear(c.entries[len(keep):])
	c.entries = append(keep, importSlot{})
	copy(c.entries[1:], keep)
	c.entries[0] = importSlot{key, entry}
}

func ImportWithCache(path, format string, cache *ImportCache) (*cad.ImportedBody, bool, error) {
	return importWithContext(context.Background(), path, format, cache)
}

func importWithContext(ctx context.Context, path, format string, cache *ImportCache) (*cad.ImportedBody, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if format == "sldprt" {
		doc, hit, err := readSolidWorksPart(ctx, filepath.Base(path), "skip", "", cache, func(w io.Writer) error { return copyPartFile(w, path) })
		if err != nil {
			return nil, false, err
		}
		return doc.Imported, hit, nil
	}
	if IsPartFormat(format) {
		body, err := importForeignPart(ctx, path, format)
		return body, false, err
	}
	if format != "step" && format != "iges" {
		return nil, false, fmt.Errorf("不支持的交换格式 %q", format)
	}
	var body *cad.ImportedBody
	hit, err := importFile(ctx, path, format, "import-"+format, cache, func(_ string, data []byte) error {
		var e error
		body, e = cad.NewImportedBody(filepath.Base(path), format, data)
		return e
	})
	return body, hit, err
}

// ImportAssembly preserves the STEP products and occurrences, with an
// embedded B-Rep per definition. Normal STEP import remains a single part.
func ImportAssembly(path string) (*cad.AssemblyDoc, error) {
	assembly, _, err := ImportAssemblyWithCache(context.Background(), path, nil, nil)
	return assembly, err
}

// Only the worker's immutable OSI1 output is cached. Each import gets a
// newly validated tree, including its own placements and editable metadata.
func ImportAssemblyWithCache(ctx context.Context, path string, cache *ImportCache, load *cad.AssemblyLoad) (*cad.AssemblyDoc, bool, error) {
	var assembly *cad.AssemblyDoc
	hit, err := importFile(ctx, path, "step", "import-assembly", cache, func(_ string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var e error
		assembly, e = decodeAssemblyForLoad(data, load)
		if e == nil {
			return ctx.Err()
		}
		return e
	})
	if err != nil {
		return nil, false, err
	}
	return assembly, hit, err
}

func importFile(ctx context.Context, path, format, mode string, c *ImportCache, consume func(string, []byte) error) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	src, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return false, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 128<<20 {
		return false, fmt.Errorf("请选择 128 MiB 以内的非空 STEP 或 IGES 文件")
	}
	hit := false
	err = withWorkerDir(func(exe, dir string) error {
		f, err := os.Create(filepath.Join(dir, "input."+format))
		if err != nil {
			return err
		}
		// Hash the exact bytes staged for OCCT, even when size and mtime match.
		h := sha256.New()
		var dst io.Writer = f
		if c != nil {
			dst = io.MultiWriter(f, h)
		}
		n, err := io.Copy(dst, io.LimitReader(src, st.Size()+1))
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if n != st.Size() {
			return fmt.Errorf("导入时源文件发生变化")
		}
		if closeErr != nil {
			return closeErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if c == nil {
			return runPreparedContext(ctx, exe, dir, mode, consume)
		}
		worker, err := os.Stat(exe)
		if err != nil {
			return err
		}
		key := importKey{worker: worker, mode: mode, sum: [sha256.Size]byte(h.Sum(nil))}
		if entry, ok := c.lookup(key); ok {
			hit = true
			return consume(dir, entry.archive)
		}
		return runPreparedContext(ctx, exe, dir, mode, func(dir string, data []byte) error {
			if err := consume(dir, data); err != nil {
				return err
			}
			c.store(key, cachedImport{archive: data})
			return nil
		})
	})
	return hit, err
}

// Evaluate reconstructs exact history. Export operations also read the written
// file back into a new shape and validate it before exposing a single byte.
func Evaluate(plan *cad.ExactPlan, format string, w io.Writer) (Report, error) {
	return EvaluateContext(context.Background(), plan, format, w)
}

// EvaluateContext carries cancellation through conversion and independent readback.
func EvaluateContext(ctx context.Context, plan *cad.ExactPlan, format string, w io.Writer) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if IsPartFormat(format) && w != nil {
		return exportForeignPart(ctx, plan, format, w, plan.UniformMaterial(), nil)
	}
	return evaluatePartContext(ctx, plan, format, w, 0)
}

// InspectPart uses document and body materials unless density overrides them.
func InspectPart(plan *cad.ExactPlan, density float64) (Report, error) {
	return evaluatePart(plan, "", nil, density)
}

func evaluatePart(plan *cad.ExactPlan, format string, w io.Writer, density float64) (Report, error) {
	return evaluatePartContext(context.Background(), plan, format, w, density)
}

func evaluatePartContext(ctx context.Context, plan *cad.ExactPlan, format string, w io.Writer, density float64) (Report, error) {
	var report Report
	if plan == nil {
		return report, fmt.Errorf("缺少精确特征历史")
	}
	mode := "inspect"
	if format != "" {
		if (format != "step" && format != "iges") || w == nil {
			return report, fmt.Errorf("无效的精确导出参数")
		}
		mode = "export-" + format
	}
	densities, supports, err := plan.MassInputs(density)
	if err != nil {
		return Report{}, err
	}
	return evaluateRequest(ctx, mode, format, w, nil, densities, nil, partRequest(plan, supports))
}

func partRequest(plan *cad.ExactPlan, supports []float64) func(io.Writer) error {
	return func(f io.Writer) error {
		if err := writeRequest(f, plan); err != nil || len(supports) == 0 {
			return err
		}
		if err := binary.Write(f, binary.LittleEndian, [2]uint32{0x31424d4f, uint32(len(supports))}); err != nil {
			return err
		}
		return binary.Write(f, binary.LittleEndian, supports)
	}
}

// EvaluateAssembly reconstructs each part once. The OCCT job applies rigid
// placements without fusing solids and verifies the exported STEP assembly.
func EvaluateAssembly(plan *cad.ExactAssemblyPlan, format string, w io.Writer) (Report, error) {
	return EvaluateAssemblyContext(context.Background(), plan, format, w)
}

// EvaluateAssemblyContext applies one cancellation scope to all components.
func EvaluateAssemblyContext(ctx context.Context, plan *cad.ExactAssemblyPlan, format string, w io.Writer) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if plan == nil {
		return Report{}, fmt.Errorf("缺少精确装配计划")
	}
	mode := "inspect-assembly"
	if format == "sldasm" && w != nil {
		return exportSWAssembly(ctx, plan, w)
	}
	if format != "" {
		if format != "step" || w == nil {
			return Report{}, fmt.Errorf("精确装配导出支持 STEP 和实验性 SLDASM")
		}
		mode = "export-assembly"
	}
	report, err := evaluateRequest(ctx, mode, format, w, plan, nil, nil, func(f io.Writer) error { return writeAssemblyRequest(f, plan) })
	if err != nil {
		return Report{}, err
	}
	report.setAssemblyCounts(plan)
	return report, nil
}

func (r *Report) setAssemblyCounts(plan *cad.ExactAssemblyPlan) {
	r.Parts = len(plan.Parts)
	r.Instances = len(plan.Instances)
	r.Subassemblies = max(0, len(plan.Groups)-1)
}

// WriteExactContext validates and transfers a single part or assembly without
// requesting mass properties or importing the generated file. Only the job
// scope and kernel are known here. Never synthesize measurements for it.
func WriteExactContext(ctx context.Context, part *cad.ExactPlan, assembly *cad.ExactAssemblyPlan, format string, w io.Writer) (Report, error) {
	if (part == nil) == (assembly == nil) || w == nil || (format != "step" && format != "iges") {
		return Report{}, fmt.Errorf("无效的精确导出参数")
	}
	mode := "write-" + format
	encode := func(f io.Writer) error { return writeRequest(f, part) }
	report := Report{Kernel: "OCCT 7.9.3"}
	if assembly != nil {
		if format != "step" {
			return Report{}, fmt.Errorf("装配精确交换请选择 STEP")
		}
		mode = "write-assembly"
		encode = func(f io.Writer) error { return writeAssemblyRequest(f, assembly) }
		report.setAssemblyCounts(assembly)
	}
	err := runContext(ctx, mode, prepareHistoryContext(ctx, encode), func(dir string, _ []byte) error {
		return copyExactOutput(ctx, dir, format, w)
	})
	if err != nil {
		if strings.HasSuffix(err.Error(), "Invalid command") {
			return Report{}, fmt.Errorf("当前 OCCT 组件不支持快速导出，请更新组件或开启回读校验")
		}
		return Report{}, err
	}
	return report, nil
}

func prepareHistory(encode func(io.Writer) error) func(string) error {
	return prepareHistoryContext(context.Background(), encode)
}

func prepareHistoryContext(ctx context.Context, encode func(io.Writer) error) func(string) error {
	return func(dir string) error {
		f, err := os.Create(filepath.Join(dir, "request.bin"))
		if err != nil {
			return err
		}
		// Check cancellation at each buffer flush, not for every encoded scalar.
		bw := bufio.NewWriter(contextWriter{ctx, f})
		err = encode(bw)
		if err == nil {
			err = bw.Flush()
		}
		if ce := f.Close(); err == nil {
			err = ce
		}
		return err
	}
}

// RebuildPart returns a validated B-Rep and tessellation of one native shape.
// Older optional helpers may still inspect a model but cannot create checkpoints.
func RebuildPart(plan *cad.ExactPlan) (*cad.ImportedBody, error) {
	return rebuildPartContext(context.Background(), plan)
}

func rebuildPartContext(ctx context.Context, plan *cad.ExactPlan) (*cad.ImportedBody, error) {
	if plan == nil {
		return nil, fmt.Errorf("缺少精确特征历史")
	}
	var body *cad.ImportedBody
	err := runContext(ctx, "rebuild-part", prepareHistoryContext(ctx, func(w io.Writer) error { return writeRequest(w, plan) }), func(_ string, data []byte) error {
		var err error
		body, err = cad.NewImportedBody("rebuild", "brep", data)
		return err
	})
	if err != nil {
		if strings.HasSuffix(err.Error(), "Invalid command") {
			return nil, ErrLegacyWorker
		}
		if _, rest, ok := strings.Cut(err.Error(), "[step="); ok {
			idx, reason, found := strings.Cut(rest, "] ")
			if i, parseErr := strconv.Atoi(idx); found && parseErr == nil && i >= 0 && i < len(plan.Steps) {
				return nil, &cad.KernelError{FeatureID: plan.Steps[i].Owner, Reason: reason}
			}
		}
		return nil, err
	}
	return body, nil
}

var ErrLegacyWorker = errors.New("当前 OCCT 组件仅支持检查，请更新精确几何组件")

// MeasureBOM integrates each distinct product once, including any assembly
// cuts. Reuse the aggregate volume and inertia checks from exact STEP export.
func MeasureBOM(ctx context.Context, plan *cad.ExactAssemblyPlan) (cad.BOMVolumes, error) {
	if plan == nil {
		return nil, fmt.Errorf("缺少精确装配计划")
	}
	var volumes cad.BOMVolumes
	_, err := evaluateRequest(ctx, "inspect-assembly", "", nil, plan, nil, &volumes, func(w io.Writer) error { return writeAssemblyRequest(w, plan) })
	if err == nil && len(volumes) == 0 {
		err = fmt.Errorf("OCCT 未返回零件体积")
	}
	return volumes, err
}

type contextWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w contextWriter) Write(data []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.w.Write(data)
}

func evaluateRequest(ctx context.Context, mode, format string, w io.Writer, assembly *cad.ExactAssemblyPlan, densities []float64, volumes *cad.BOMVolumes, encode func(io.Writer) error) (Report, error) {
	var report Report
	err := runContext(ctx, mode, prepareHistoryContext(ctx, encode), func(dir string, data []byte) error {
		r := bytes.NewReader(data[4:])
		var err error
		report.Kernel = "OCCT 7.9.3"
		extended := string(data[:4]) == "OSM2"
		report.Model, err = cad.ReadShapeMetrics(r, extended)
		if err != nil {
			return err
		}
		if format != "" {
			check, e := cad.ReadShapeMetrics(r, extended)
			if e != nil {
				return e
			}
			report.Readback = &check
		}
		if report.Model.Solids > 0 {
			payload := data[len(data)-r.Len():]
			var mass cad.ExactMass
			switch {
			case assembly != nil:
				var products []cad.SolidMoments
				products, err = readProductMoments(payload, report.Model.Volume, assembly)
				if err == nil {
					mass, err = cad.CombineExactMass(products, assembly, 0)
				}
				if err == nil && volumes != nil {
					*volumes = assembly.BOMVolumes(products)
				}
				report.MassSource = "occt_per_component"
			case len(densities) > 1:
				mass, err = readBodyMass(payload, report.Model, densities)
				report.MassSource = "occt_per_body"
			default:
				mass, err = readExactMass(payload, report.Model.Volume, nil, densities[0])
				report.MassSource = "occt"
			}
			if err != nil {
				return err
			}
			report.MassProperties = &mass
		} else if r.Len() != 0 {
			return fmt.Errorf("独立曲面不应包含实体质量")
		}
		if format == "" {
			return nil
		}
		return copyExactOutput(ctx, dir, format, w)
	})
	return report, err
}

func copyExactOutput(ctx context.Context, dir, format string, w io.Writer) error {
	f, err := os.Open(filepath.Join(dir, "output."+format))
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() > 128<<20 {
		return fmt.Errorf("精确导出超过可回读的 128 MiB 限制")
	}
	if !st.Mode().IsRegular() || st.Size() < 128 {
		return fmt.Errorf("精确导出文件为空或不完整")
	}
	// Check the writer's termination record without parsing the geometry.
	var tail [128]byte
	if _, err = f.ReadAt(tail[:], st.Size()-int64(len(tail))); err != nil {
		return err
	}
	end := bytes.TrimRight(tail[:], "\r\n")
	if format == "step" && !bytes.HasSuffix(end, []byte("END-ISO-10303-21;")) ||
		format == "iges" && (len(end) < 80 || !bytes.HasSuffix(end, []byte("T0000001"))) {
		return fmt.Errorf("精确导出文件缺少结束记录")
	}
	n, err := io.Copy(contextWriter{ctx, w}, f)
	if err == nil && n != st.Size() {
		return fmt.Errorf("精确导出文件长度发生变化")
	}
	return err
}

func writeRequest(w io.Writer, p *cad.ExactPlan) error {
	if len(p.Steps) > 2048 || len(p.BRep) > 128<<20 {
		return fmt.Errorf("超出精确建模容量")
	}
	write := func(v any) error { return binary.Write(w, binary.LittleEndian, v) }
	if err := write([3]uint32{0x3147534f, uint32(len(p.Steps)), uint32(len(p.BRep))}); err != nil {
		return err
	}
	if _, err := w.Write(p.BRep); err != nil {
		return err
	}
	var budget cad.HistoryBudget
	for _, s := range p.Steps {
		if !budget.Add(s) {
			return fmt.Errorf("精确特征参数过多")
		}
		if err := write(s.ID); err != nil {
			return err
		}
		n := uint32(len(s.Values))
		if s.StreamSheet() {
			n |= 1 << 31
		}
		if err := write([2]uint32{uint32(s.Kind), n}); err != nil {
			return err
		}
		for start := 0; start < len(s.Values); start += 8192 {
			if err := write(s.Values[start:min(start+8192, len(s.Values))]); err != nil {
				return err
			}
		}
	}
	return nil
}
