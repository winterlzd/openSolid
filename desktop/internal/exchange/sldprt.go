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

func importSolidWorks(path, dir string) (*cad.ImportedBody, error) {
	reader, err := solidWorksReader()
	if err != nil {
		return nil, err
	}
	if err = createPartFile(filepath.Join(dir, "input.sldprt"), func(w io.Writer) error { return copyPartFile(w, path) }); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, reader)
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
		Solids uint32 `json:"solids"`
		Faces  uint32 `json:"faces"`
		cad.ParasolidInfo
	}
	data, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &expected) != nil || expected.Solids == 0 || expected.Faces == 0 || expected.DeviationMM < 0 || expected.DeviationMM > 0.001 {
		return nil, fmt.Errorf("SLDPRT 几何摘要无效")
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
	body.Name, body.Format, body.Parasolid = filepath.Base(path), "sldprt", &expected.ParasolidInfo
	return body, nil
}
