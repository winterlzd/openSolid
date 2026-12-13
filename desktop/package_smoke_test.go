package main

import (
	"encoding/base64"
	"encoding/json"
	"image/jpeg"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

func TestNativeAppMenuByPlatform(t *testing.T) {
	if buildAppMenu("windows") != nil {
		t.Fatal("Windows should only display the workspace menu")
	}
	for _, platform := range []string{"darwin", "linux"} {
		if menu := buildAppMenu(platform); menu == nil || menu.ItemByID("edit.undo") == nil {
			t.Errorf("%s should retain the native application menu", platform)
		}
	}
}

// Opt in after packaging. Run from outside the tree without a worker override:
// this catches a missing/misplaced resource even if the CI build cache works.
func TestPackagedDesktopSmoke(t *testing.T) {
	if os.Getenv("OPEN_SOLID_TEST_PACKAGED") != "1" {
		t.Skip("requires a packaged desktop and a window server")
	}
	exe := map[string]string{"windows": "openSolid.exe", "darwin": "openSolid.app/Contents/MacOS/openSolid", "linux": "opensolid"}[runtime.GOOS]
	location := os.Getenv("OPEN_SOLID_TEST_ROOT")
	if location == "" {
		location = filepath.Join("build", runtime.GOOS+"-"+runtime.GOARCH)
	}
	root, err := filepath.Abs(location)
	if err != nil || exe == "" {
		t.Fatalf("unsupported package path: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	work := t.TempDir()
	cmd := exec.Command(filepath.Join(root, exe))
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "OPEN_SOLID_MCP_DISABLED=0", "OPEN_SOLID_MCP_ADDR="+addr, "OPEN_SOLID_OCCT_WORKER=",
		"XDG_CONFIG_HOME="+work, "XDG_CACHE_HOME="+work, "WEBVIEW2_USER_DATA_FOLDER="+filepath.Join(work, "webview"))
	cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	defer func() {
		if runtime.GOOS == "windows" {
			_ = cmd.Process.Kill()
		} else {
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Error("application did not quit")
		}
		probe, err := net.Listen("tcp", addr)
		if err != nil {
			t.Errorf("MCP port not released: %v", err)
		} else {
			_ = probe.Close()
		}
	}()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for {
		resp, err := client.Get("http://" + addr + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		select {
		case err := <-done:
			t.Fatalf("app exited before starting: %v", err)
		case <-time.After(120 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("packaged app failed to serve MCP")
		}
	}
	c := newMCPTestClient(t, addr)
	awaitFrame := func(count int) {
		t.Helper()
		doc := c.mustTool("inspect", map[string]any{"what": "summary"})
		deadline := time.Now().Add(40 * time.Second)
		for {
			status := c.mustTool("inspect", map[string]any{"what": "runtime", "frameStats": true})
			if status["occt"] != true {
				t.Fatalf("bundle does not include OCCT: %v", status)
			}
			if status["viewport"] == "webgl2" && status["docId"] == doc["docId"] && status["revision"] == doc["revision"] &&
				num(status, "features") == float64(count) && num(status, "width") > 100 && num(status, "height") > 100 {
				frame, _ := status["frame"].(map[string]any)
				if len(frame) != 3 || num(frame, "frames") < 1 || num(frame, "drawCalls") < 0 || num(frame, "cpuMs") < 0 {
					t.Fatalf("invalid frame counters: %v", status)
				}
				t.Logf("native viewport %v", status)
				return
			}
			if time.Now().After(deadline) || status["viewport"] == "unavailable" {
				t.Fatalf("native view did not present revision %v with %d features: %v", doc["revision"], count, status)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	awaitFrame(0)
	capture := func(revision any) string {
		t.Helper()
		r := c.rpc("tools/call", map[string]any{"name": "inspect", "arguments": map[string]any{"what": "state", "image": true}})
		var res mcp.ToolResult
		if json.Unmarshal(r.Result, &res) != nil || len(res.Content) != 2 || res.StructuredContent != nil {
			t.Fatalf("expected state + JPEG: %.500s", r.Result)
		}
		text, img := res.Content[0], res.Content[1]
		var state map[string]any
		if json.Unmarshal([]byte(text.Text), &state) != nil || state["revision"] != revision || state["imageStatus"] != "ready" || img.Type != "image" || img.MimeType != "image/jpeg" {
			t.Fatal(text.Text)
		}
		preview, err := jpeg.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(img.Data)))
		if err != nil || preview.Bounds().Dx() > 640 || preview.Bounds().Dy() > 640 {
			t.Fatalf("invalid preview: %v", err)
		}
		return img.Data
	}
	result := c.mustTool("create_primitive", map[string]any{"kind": "cylinder", "radius": 10, "depth": 32})
	awaitFrame(1)
	initialImage := capture(result["revision"])
	updated := c.mustTool("manage_feature", map[string]any{"action": "update", "ifRevision": result["revision"], "featureId": str(result, "createdId"), "params": map[string]any{"depth": 24}})
	if capture(updated["revision"]) == initialImage {
		t.Fatal("unchanged viewport after depth edit")
	}
	awaitFrame(1)
	exact := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if math.Abs(num(exact, "volume")-2400*math.Pi) > 1e-6 || num(exact, "cylinders") != 1 {
		t.Fatalf("bad cylinder: %v", exact)
	}
	out := c.mustTool("export", map[string]any{"format": "step-exact", "path": filepath.Join(work, "安装验证.step")})
	readback := out["exact"].(map[string]any)["readback"].(map[string]any)
	if math.Abs(num(readback, "volume")-num(exact, "volume")) > 1e-6 {
		t.Fatalf("bad STEP readback: %v", readback)
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	awaitFrame(1)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	awaitFrame(0)
	live := c.mustTool("build_part", map[string]any{"mode": "live", "ops": []any{
		map[string]any{"type": "primitive", "kind": "box", "width": 80, "height": 60, "depth": 12},
		map[string]any{"type": "primitive", "kind": "cylinder", "radius": 22, "depth": 18, "offset": 12},
		map[string]any{"type": "primitive", "kind": "cylinder", "op": "cut", "radius": 12, "depth": 32},
	}})
	if num(live, "executed") != 3 || num(live, "rendered") != 3 {
		t.Fatal(live)
	}
	awaitFrame(3)
	capture(live["summary"].(map[string]any)["revision"])
	c.mustTool("workspace", map[string]any{"action": "undo"})
	awaitFrame(2)
}
