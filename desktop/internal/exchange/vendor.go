package exchange

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed solidworks.vbs
var solidWorksScript []byte

//go:embed solidworks_drawing.vbs
var solidWorksDrawingScript []byte

// CheckPartHost runs before the save dialog and again for each conversion.
func CheckPartHost(format string) error {
	if _, err := WorkerPath(); err != nil {
		return err
	}
	_, err := vendorRoot(format)
	return err
}

func vendorRoot(format string) (string, error) {
	var root string
	switch format {
	case "fcstd":
		return "", nil
	case "sldprt":
		_, err := solidWorksReader()
		return "", err
	case "f3d":
		if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
			return "", fmt.Errorf("F3D 需要 macOS 或 Windows 上的 Autodesk Fusion，请使用精确 STEP 交换")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, ".opensolid-fusion")
		st, err := os.Stat(filepath.Join(root, "heartbeat"))
		if err != nil || time.Since(st.ModTime()) > 10*time.Second {
			return "", fmt.Errorf("请在 Autodesk Fusion 中运行 OpenSolidExchange 加载项，或使用精确 STEP 交换")
		}
	default:
		return "", fmt.Errorf("不支持的零件格式 %q", format)
	}
	return root, nil
}

// Only private copies with fixed extensions cross the application boundary.
// The document, UI and MCP cannot supply a command, script, or plugin path.
func convertVendor(parent context.Context, format, src, dst string) error {
	if err := parent.Err(); err != nil {
		return err
	}
	if format == "sldprt" && !strings.EqualFold(filepath.Ext(src), ".step") {
		return fmt.Errorf("仅导出 SLDPRT 时可调用 SOLIDWORKS")
	}
	root, err := vendorRoot(format)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "job-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	from, to := format, "step"
	if strings.EqualFold(filepath.Ext(src), ".step") {
		from, to = to, from
	}
	// SOLIDWORKS identifies open documents by title, including across directories.
	base := filepath.Base(dir)
	input := filepath.Join(dir, base+"-in."+from)
	output := filepath.Join(dir, base+"-out."+to)
	if err = createPartFile(input, func(w io.Writer) error { return copyPartFile(contextWriter{parent, w}, src) }); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	if format == "f3d" {
		err = runFusion(ctx, dir, from)
	} else {
		err = runSolidWorks(ctx, dir, solidWorksScript, input, output)
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	if err != nil {
		return err
	}
	return createPartFile(dst, func(w io.Writer) error { return copyPartFile(contextWriter{parent, w}, output) })
}

func runFusion(ctx context.Context, dir, from string) error {
	request := filepath.Join(dir, "request")
	if err := os.WriteFile(request, []byte(from), 0600); err != nil {
		return err
	}
	if err := os.Rename(request, filepath.Join(dir, "ready")); err != nil {
		return err
	}
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("Fusion 转换超时，请确认加载项运行且没有待处理的对话框")
		case <-tick.C:
			f, err := os.Open(filepath.Join(dir, "done"))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			defer f.Close()
			msg, err := io.ReadAll(io.LimitReader(f, 1024))
			if err != nil {
				return err
			}
			if string(msg) != "ok" {
				return fmt.Errorf("Fusion 转换失败：%s", msg)
			}
			return nil
		}
	}
}

func runSolidWorks(ctx context.Context, dir string, program []byte, input, output string) error {
	script := filepath.Join(dir, "convert.vbs")
	if err := os.WriteFile(script, program, 0600); err != nil {
		return err
	}
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "cscript.exe")
	if !filepath.IsAbs(exe) {
		return fmt.Errorf("无法定位 Windows Script Host")
	}
	cmd := exec.CommandContext(ctx, exe, "//Nologo", "//B", script, input, output)
	cmd.Dir = dir
	configureWorker(cmd)
	var log errorLog
	cmd.Stdout = &log
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("SOLIDWORKS 转换超时")
		}
		return fmt.Errorf("SOLIDWORKS 转换失败，请检查安装、VBScript 和导入选项：%v %s", err, strings.TrimSpace(log.String()))
	}
	return nil
}
