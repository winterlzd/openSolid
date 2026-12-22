package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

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
	return readSolidWorksPart(filepath.Base(path), mode, config, func(w io.Writer) error { return copyPartFile(w, path) })
}

func readSolidWorksPart(name, mode, config string, stage func(io.Writer) error) (*cad.Document, error) {
	var args []string
	if config != "" {
		if !swConfigID(config) {
			return nil, fmt.Errorf("SLDPRT 配置编号必须是非负整数的十进制字符串")
		}
		args = []string{config}
	}
	switch mode {
	case "", "auto", "skip", "require", "rebuild":
	default:
		return nil, fmt.Errorf("sketchMode 仅支持 auto、skip、require 或 rebuild")
	}
	dir, err := os.MkdirTemp("", "opensolid-import-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	reader, err := solidWorksReader()
	if err != nil {
		return nil, err
	}
	if err = createPartFile(filepath.Join(dir, "input.sldprt"), stage); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, reader, args...)
	configureWorker(cmd)
	cmd.Dir = dir
	var log errorLog
	cmd.Stderr = &log
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil || strings.Contains(err.Error(), "cputime limit") {
			return nil, fmt.Errorf("SLDPRT 读取超时，请尝试从源软件导出 STEP")
		}
		msg := strings.TrimSpace(log.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("SLDPRT 实体读取失败：%s", msg)
	}
	var expected struct {
		Solids    uint32           `json:"solids"`
		Faces     uint32           `json:"faces"`
		Directory *sketchDirectory `json:"sketchDirectory"`
		cad.ParasolidInfo
	}
	data, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &expected) != nil || expected.Solids == 0 || expected.Faces == 0 || expected.Fitted < 0 || expected.DeviationMM < 0 || expected.DeviationMM > 0.001 {
		return nil, fmt.Errorf("SLDPRT 几何摘要无效")
	}
	if config != "" && expected.Configuration != config {
		return nil, fmt.Errorf("SLDPRT 读取组件未返回所选配置 %s，请更新组件或检查源文件", config)
	}
	body, err := Import(filepath.Join(dir, "model.step"), "step")
	if err != nil {
		return nil, fmt.Errorf("SLDPRT 实体校验失败：%w", err)
	}
	metrics, _, err := body.ExchangeData()
	if err != nil {
		return nil, err
	}
	if metrics.Solids != expected.Solids || metrics.SurfaceFaces != 0 || metrics.Faces != expected.Faces {
		return nil, fmt.Errorf("SLDPRT 实体不完整：预期 %d 个实体、%d 个面，实际 %d 个实体、%d 个面、%d 个独立曲面。请使用源软件导出 STEP", expected.Solids, expected.Faces, metrics.Solids, metrics.Faces, metrics.SurfaceFaces)
	}
	body.Name, body.Format, body.Parasolid = name, "sldprt", &expected.ParasolidInfo
	doc := cad.NewDocument()
	doc.Imported = body
	swApplyConfiguration(doc, filepath.Join(dir, "input.sldprt"))
	p := body.Parasolid
	p.SketchStatus = "skipped"
	if mode != "skip" {
		p.SketchStatus = "unavailable"
		var index *swFeatureIndex
		if expected.Directory != nil {
			index = expected.Directory.recover(doc, filepath.Join(dir, "input.sldprt"))
		} else if p.Configuration != "" {
			index = recoverCompoundSketches(doc, filepath.Join(dir, "input.sldprt"), p.Configuration)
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
			candidate.MaterialID = doc.MaterialID
			return candidate, nil
		}
	}
	return doc, nil
}
