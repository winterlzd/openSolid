package exchange

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The offline translator is installed beside the trusted OCCT worker. Never
// search PATH, a user document or its parent folder for a converter.
func solidWorksReader() (string, error) {
	worker, err := WorkerPath()
	if err != nil {
		return "", err
	}
	reader := filepath.Join(filepath.Dir(worker), "opensolid-sldprt")
	if runtime.GOOS == "windows" {
		reader += ".exe"
	}
	st, err := os.Stat(reader)
	if err != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode()&0111 == 0 {
		return "", fmt.Errorf("找不到本地 SLDPRT 读取组件，请安装包含此组件的 openSolid")
	}
	return reader, nil
}

func CanReadSolidWorksLocally() bool {
	_, err := solidWorksReader()
	return err == nil
}

// ImportSolidWorks stages one immutable copy for both translators. The default
// preserves the saved solid. Only explicit rebuild may return a native history.
func ImportSolidWorks(path, mode string) (*cad.Document, error) {
	return ImportSolidWorksConfiguration(path, mode, "")
}

// ImportSolidWorksConfiguration reads a saved configuration by its numeric
// SW ID. An empty ID keeps the original active-configuration selection.
func ImportSolidWorksConfiguration(path, mode, config string) (*cad.Document, error) {
	doc, _, err := ImportSolidWorksWithCache(path, mode, config, nil)
	return doc, err
}

// ImportSolidWorksWithCache reuses only verified geometry and reader metadata.
// Each open evaluates its own sketch policy against the freshly staged file.
func ImportSolidWorksWithCache(path, mode, config string, cache *ImportCache) (*cad.Document, bool, error) {
	return readSolidWorksPart(context.Background(), filepath.Base(path), mode, config, cache, func(w io.Writer) error { return copyPartFile(w, path) })
}

type swTranslation struct {
	retained     string
	SheetBodies  uint32           `json:"sheetBodies"`
	SurfaceFaces uint32           `json:"surfaceFaces"`
	Solids       uint32           `json:"solids"`
	Faces        uint32           `json:"faces"`
	Directory    *sketchDirectory `json:"sketchDirectory"`
	cad.ParasolidInfo
}

func readSolidWorksPart(ctx context.Context, name, mode, config string, cache *ImportCache, stage func(io.Writer) error) (*cad.Document, bool, error) {
	if config != "" && !swConfigID(config) {
		return nil, false, fmt.Errorf("SLDPRT 配置编号必须是非负整数的十进制字符串")
	}
	switch mode {
	case "", "auto", "skip", "require", "rebuild":
	default:
		return nil, false, fmt.Errorf("sketchMode 仅支持 auto、skip、require 或 rebuild")
	}
	dir, err := os.MkdirTemp("", "opensolid-import-*")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(dir)
	reader, err := solidWorksReader()
	if err != nil {
		return nil, false, err
	}
	input := filepath.Join(dir, "input.sldprt")
	h := sha256.New()
	if err = createPartFile(input, func(w io.Writer) error {
		if cache != nil {
			w = io.MultiWriter(w, h)
		}
		return stage(contextWriter{ctx, w})
	}); err != nil {
		return nil, false, err
	}
	var key importKey
	if cache != nil {
		worker, err := WorkerPath()
		if err != nil {
			return nil, false, err
		}
		key = importKey{mode: "import-sldprt:" + config, sum: [sha256.Size]byte(h.Sum(nil))}
		if key.worker, err = os.Stat(worker); err != nil {
			return nil, false, err
		}
		if key.reader, err = os.Stat(reader); err != nil {
			return nil, false, err
		}
	}
	entry, hit := cache.lookup(key)
	var body *cad.ImportedBody
	if hit {
		body, err = cad.NewImportedBody(name, "sldprt", entry.archive)
	} else {
		body, err = translateSolidWorksPart(ctx, dir, reader, config, &entry.sw)
	}
	if err != nil {
		return nil, false, err
	}
	if !hit {
		cache.store(key, cachedImport{archive: body.Archive, sw: entry.sw})
	}
	body.Name, body.Format, body.Parasolid = name, "sldprt", &entry.sw.ParasolidInfo
	body.RetainSolidWorksGeometry(entry.sw.retained)
	doc, err := recoverSolidWorksPart(body, input, mode, entry.sw.Directory)
	return doc, hit, err
}

func translateSolidWorksPart(parent context.Context, dir, reader, config string, expected *swTranslation) (*cad.ImportedBody, error) {
	var args []string
	if config == "" {
		config = swLegacyPartConfiguration(filepath.Join(dir, "input.sldprt"))
	}
	if config != "" {
		args = []string{config}
	}
	ctx, cancel := workerContext(parent, "import-sldprt")
	defer cancel()
	cmd := exec.CommandContext(ctx, reader, args...)
	configureWorker(cmd)
	cmd.Dir = dir
	var log errorLog
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		if parent.Err() != nil {
			return nil, parent.Err()
		}
		if ctx.Err() != nil || strings.Contains(err.Error(), "cputime limit") {
			return nil, fmt.Errorf("SLDPRT 读取超时，请关闭其他高负载任务后重试")
		}
		msg := strings.TrimSpace(log.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("SLDPRT 实体读取失败：%s", msg)
	}
	data, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, expected) != nil || expected.Faces == 0 || expected.SheetBodies > expected.SurfaceFaces || expected.SurfaceFaces > expected.Faces || (expected.Solids == 0) != (expected.Faces == expected.SurfaceFaces) || expected.Fitted < 0 || expected.DeviationMM < 0 || expected.DeviationMM > 0.001 {
		return nil, fmt.Errorf("SLDPRT 几何摘要无效")
	}
	var prev uint32
	for _, id := range expected.HiddenSolids {
		if id <= prev || id > expected.Solids {
			return nil, fmt.Errorf("SLDPRT 隐藏实体序号无效")
		}
		prev = id
	}
	if config != "" && expected.Configuration != config {
		return nil, fmt.Errorf("SLDPRT 读取组件未返回所选配置 %s，请更新组件或检查源文件", config)
	}
	var body *cad.ImportedBody
	// Geometry validation is a separate worker with its own bounded
	// lifetime. Large blends can spend most of the reader budget before
	// OCCT starts. Both operations still honor the caller's cancellation.
	_, err = importFile(parent, filepath.Join(dir, "model.step"), "step", "import-step", nil, func(_ string, data []byte) error {
		var e error
		body, e = cad.NewImportedBody("model.step", "step", data)
		return e
	})
	if err != nil {
		return nil, fmt.Errorf("SLDPRT 实体校验失败：%w", err)
	}
	metrics, _, err := body.ExchangeData()
	if err != nil {
		return nil, err
	}
	if expected.Configuration == "0" && len(expected.HiddenSolids) == 0 {
		// This writer stores all of its final solids in LocalBodies.
		// These records have no lightweight-partition visibility flags.
		if f, c, e := openSWFile(filepath.Join(dir, "input.sldprt")); e == nil {
			if c["Config-0-FeatureBodies/LocalBodies"] != nil {
				hidden := swImportedVisibility(c.read("Contents/CMgr", 128<<10), int(expected.Solids)+int(expected.SheetBodies))
				if len(hidden) > 0 && hidden[len(hidden)-1] <= expected.Solids {
					expected.HiddenSolids = hidden
				}
			}
			f.Close()
		}
	}
	if metrics.Solids != expected.Solids || metrics.SurfaceFaces != expected.SurfaceFaces || metrics.Faces != expected.Faces {
		return nil, fmt.Errorf("SLDPRT 几何不完整：预期 %d 个实体、%d 个面（含 %d 个独立曲面），实际 %d 个实体、%d 个面（含 %d 个独立曲面）。请使用源软件导出 STEP", expected.Solids, expected.Faces, expected.SurfaceFaces, metrics.Solids, metrics.Faces, metrics.SurfaceFaces)
	}
	// The reader can optionally re-encode small analytic bodies
	// alongside its STEP transfer. No source path or original archive
	// is retained. This job directory is private and freshly created.
	if metrics.Solids+expected.SheetBodies <= swBodyLimit {
		const limit = 8<<20 + 56
		if f, e := os.Open(filepath.Join(dir, "bodies.bin")); e == nil {
			data, e := io.ReadAll(io.LimitReader(f, limit+1))
			f.Close()
			if e == nil && len(data) > 56 && len(data) <= limit {
				expected.retained = string(data)
			}
		}
	}
	return body, nil
}

func recoverSolidWorksPart(body *cad.ImportedBody, input, mode string, directory *sketchDirectory) (*cad.Document, error) {
	doc := cad.NewDocument()
	doc.Imported = body
	swApplyConfiguration(doc, input)
	p := body.Parasolid
	p.SketchStatus = "skipped"
	if mode != "skip" {
		p.SketchStatus = "unavailable"
		var index *swFeatureIndex
		if directory != nil {
			index = directory.recover(doc, input)
		} else if p.Configuration != "" {
			index = recoverCompoundSketches(doc, input, p.Configuration)
		}
		if mode == "require" && p.SketchStatus == "defeatured" {
			return nil, fmt.Errorf("SLDPRT 已移除特征，没有原始草图。可用 auto 打开实体或 rebuild 尝试识别回转件")
		}
		if (mode == "require" || mode == "rebuild") && p.SketchStatus != "geometry" && p.SketchStatus != "defeatured" {
			return nil, fmt.Errorf("SLDPRT 草图还原不完整（%d/%d），未打开文档。可用 sketchMode=auto 保留实体及可识别草图", p.SketchesRecovered, p.SketchesFound)
		}
		if mode == "rebuild" {
			candidate, err := index.reconstruct(doc)
			if err != nil {
				return nil, fmt.Errorf("SOLIDWORKS 特征重建未通过：%w。可用普通打开保留导入实体及独立草图", err)
			}
			return candidate, nil
		}
	}
	return doc, nil
}
