package main

import (
	"context"
	"encoding/json"
	"image/png"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func smokeEnvWithOverrides(base []string, overrides map[string]string) []string {
	fold := runtime.GOOS == "windows"
	matchKey := func(k string) string {
		if fold {
			return strings.ToUpper(k)
		}
		return k
	}
	overrideKeys := make(map[string]struct{}, len(overrides))
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		overrideKeys[matchKey(k)] = struct{}{}
		keys = append(keys, k)
	}
	slices.Sort(keys)

	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, replaced := overrideKeys[matchKey(k)]; replaced {
				continue
			}
		}
		out = append(out, entry)
	}
	for _, k := range keys {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

func isOpenSolidTempName(name string) bool {
	return strings.HasPrefix(name, "opensolid-") || strings.HasPrefix(name, ".opensolid-")
}

func snapshotTempEntries(dir string) map[string]struct{} {
	seen := make(map[string]struct{})
	entries, err := os.ReadDir(dir)
	if err != nil {
		return seen
	}
	for _, entry := range entries {
		if isOpenSolidTempName(entry.Name()) {
			seen[entry.Name()] = struct{}{}
		}
	}
	return seen
}

func assertNoLeakedOpenSolidTempEntries(t *testing.T, work, appTmp, sysTmp string, preExisting map[string]struct{}) {
	t.Helper()
	for _, root := range []string{appTmp, work} {
		if root == "" {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if path == root {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, "opensolid-exchange-") || (strings.HasPrefix(name, ".opensolid-") && strings.HasSuffix(name, ".tmp")) {
				t.Errorf("leaked temporary entry after exit: %s", path)
				if d.IsDir() {
					return filepath.SkipDir
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("scan temp dir %s: %v", root, err)
		}
	}

	if sysTmp == "" {
		return
	}
	entries, err := os.ReadDir(sysTmp)
	if err != nil && !os.IsNotExist(err) {
		t.Errorf("scan system temp dir %s: %v", sysTmp, err)
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !isOpenSolidTempName(name) {
			continue
		}
		if _, existed := preExisting[name]; !existed {
			t.Errorf("leaked openSolid temp entry in %s after exit: %s", sysTmp, filepath.Join(sysTmp, name))
		}
	}
}

func cleanupSmokeWorkDir(t *testing.T, work, profile string) {
	t.Helper()
	removeWithRetry := func(target, label string, timeout time.Duration) {
		until := time.Now().Add(timeout)
		for {
			err := os.RemoveAll(target)
			if err == nil {
				if _, statErr := os.Stat(target); os.IsNotExist(statErr) {
					return
				}
			}
			if time.Now().After(until) {
				if err != nil {
					t.Errorf("%s cleanup: %v", label, err)
				} else {
					t.Errorf("%s still exists after host exit: %s", label, target)
				}
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
	}

	if runtime.GOOS == "windows" {
		// WebView2 subprocesses can flush the temporary profile after the host
		// exits. Retry this isolated directory before removing its parent.
		removeWithRetry(profile, "WebView2 profile", 10*time.Second)
		removeWithRetry(work, "smoke work dir", 5*time.Second)
		return
	}
	if err := os.RemoveAll(work); err != nil {
		t.Errorf("smoke work dir cleanup: %v", err)
		return
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Errorf("smoke work dir still exists after cleanup: %s (err=%v)", work, err)
	}
}

func assertPortReleased(t *testing.T, addr string) {
	t.Helper()
	if conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond); err == nil {
		_ = conn.Close()
		t.Errorf("MCP port %s still accepting connections after exit", addr)
		return
	}
	deadline := time.Now()
	if runtime.GOOS == "windows" {
		deadline = deadline.Add(2 * time.Second)
	}
	for {
		probe, err := net.Listen("tcp", addr)
		if err == nil {
			_ = probe.Close()
			return
		}
		if !time.Now().Before(deadline) {
			t.Errorf("MCP port not released: %v", err)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func assertJSONFileVersion(t *testing.T, path string, want int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var hdr struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &hdr); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	if hdr.Version != want {
		t.Fatalf("%s version = %d, want %d", filepath.Base(path), hdr.Version, want)
	}
}

func TestPackageSmokeHelpers(t *testing.T) {
	env := smokeEnvWithOverrides(
		[]string{"PATH=/usr/bin", "TMPDIR=/tmp/old", "OPEN_SOLID_OCCT_WORKER=/stale"},
		map[string]string{"TMPDIR": "/tmp/new", "OPEN_SOLID_OCCT_WORKER": ""},
	)
	var tmpCount, workerCount int
	for _, e := range env {
		if e == "TMPDIR=/tmp/new" {
			tmpCount++
		}
		if strings.HasPrefix(e, "TMPDIR=/tmp/old") {
			t.Fatalf("stale TMPDIR not replaced: %v", env)
		}
		if e == "OPEN_SOLID_OCCT_WORKER=" {
			workerCount++
		}
	}
	if tmpCount != 1 || workerCount != 1 {
		t.Fatalf("unexpected overridden env: %v", env)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	assertPortReleased(t, addr)

	root := t.TempDir()
	work := filepath.Join(root, "work")
	appTmp := filepath.Join(work, "tmp")
	profile := filepath.Join(work, "webview")
	if err := os.MkdirAll(appTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	sysTmp := filepath.Join(root, "systmp")
	if err := os.MkdirAll(filepath.Join(sysTmp, "opensolid-preexisting"), 0o700); err != nil {
		t.Fatal(err)
	}
	pre := snapshotTempEntries(sysTmp)
	assertNoLeakedOpenSolidTempEntries(t, work, appTmp, sysTmp, pre)
	cleanupSmokeWorkDir(t, work, profile)

	verPath := filepath.Join(root, "doc.osd")
	if err := os.WriteFile(verPath, []byte(`{"version":17}`), 0o600); err != nil {
		t.Fatal(err)
	}
	assertJSONFileVersion(t, verPath, 17)
}

// Opt in after packaging. Run from outside the tree without a worker override:
// this catches a missing/misplaced resource even if the CI build cache works.
func TestPackagedDesktopSmoke(t *testing.T) {
	testPackagedDesktop(t, "")
}

func testPackagedDesktop(t *testing.T, progressSource string) {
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
	lnClosed := false
	defer func() {
		if !lnClosed {
			_ = ln.Close()
		}
	}()
	addr := ln.Addr().String()
	work := t.TempDir()
	profile := filepath.Join(work, "webview")
	appTmp := filepath.Join(work, "tmp")
	if err := os.MkdirAll(appTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupSmokeWorkDir(t, work, profile) })

	software := runtime.GOOS == "windows" && os.Getenv("OPEN_SOLID_TEST_WINDOWS_SOFTWARE") == "1"
	var launchArgs []string
	if software {
		launchArgs = append(launchArgs, windowsSoftwareRenderingFlag)
	}
	cmd := exec.Command(filepath.Join(root, exe), launchArgs...)
	cmd.Dir = work
	cmd.Env = smokeEnvWithOverrides(os.Environ(), map[string]string{
		"OPEN_SOLID_TEST_PACKAGED":  "1",
		"OPEN_SOLID_MCP_DISABLED":   "0",
		"OPEN_SOLID_MCP_ADDR":       addr,
		"OPEN_SOLID_OCCT_WORKER":    "",
		"XDG_CONFIG_HOME":           work,
		"XDG_CACHE_HOME":            work,
		"WEBVIEW2_USER_DATA_FOLDER": profile,
		"TMPDIR":                    appTmp,
		"TMP":                       appTmp,
		"TEMP":                      appTmp,
	})
	cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
	sysTempDir := os.TempDir()
	preExistingTemp := snapshotTempEntries(sysTempDir)
	// With the HTTP port deliberately occupied, the packaged application
	// must be usable by a standard stdio client without creating a window.
	t.Run("stdio", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cli := exec.CommandContext(ctx, cmd.Path, "--mcp-stdio", "--profile=text", "--gb-views")
		cli.Dir, cli.Env = cmd.Dir, cmd.Env
		cli.Stdin, cli.Stderr = strings.NewReader(headlessScript), os.Stderr
		out, err := cli.Output()
		if err != nil {
			t.Fatalf("stdio: %v (%v)", err, ctx.Err())
		}
		assertHeadlessResponses(t, out, true)
	})
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	lnClosed = true
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: time.Second}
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
		client.CloseIdleConnections()
		http.DefaultClient.CloseIdleConnections()
		assertPortReleased(t, addr)
		assertNoLeakedOpenSolidTempEntries(t, work, appTmp, sysTempDir, preExistingTemp)
	}()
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
	awaitDisplay := func(kind, renderer string, counts map[string]int) {
		t.Helper()
		doc := c.mustTool("inspect", map[string]any{"what": "summary"})
		deadline := time.Now().Add(40 * time.Second)
		for {
			status := c.mustTool("inspect", map[string]any{"what": "runtime"})
			if status["occt"] != true {
				t.Fatalf("bundle does not include OCCT: %v", status)
			}
			match := true
			for key, n := range counts {
				if status[key] == nil || num(status, key) != float64(n) {
					match = false
				}
			}
			if match && status["workspaceUI"] == "mygo" && status["canvasOnly"] == true && status["boot"] == "ready" && status["docType"] == kind && status["viewport"] == renderer &&
				status["docId"] == doc["docId"] && status["revision"] == doc["revision"] &&
				num(status, "width") > 100 && num(status, "height") > 100 {
				t.Logf("native viewport %v", status)
				return
			}
			if time.Now().After(deadline) || status["viewport"] == "unavailable" || status["boot"] == "error" {
				t.Fatalf("native %s did not present revision %v with %v: %v", kind, doc["revision"], counts, status)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	awaitFrame := func(n int) { t.Helper(); awaitDisplay("part", "webgl2", map[string]int{"features": n}) }
	if start := c.mustTool("workspace", map[string]any{"action": "status"}); start["docType"] != "home" || start["activeDocId"] != "" {
		t.Fatalf("expected Home without a document: %v", start)
	}
	awaitHome := func() {
		t.Helper()
		deadline := time.Now().Add(40 * time.Second)
		for {
			status := c.mustTool("inspect", map[string]any{"what": "runtime"})
			if status["docType"] == "home" && status["workspaceUI"] == "mygo" && status["homeVisible"] == true && status["boot"] == "ready" {
				if runtime.GOOS == "darwin" && (status["homeUI"] != "appkit" || status["workspaceVisible"] != false) {
					t.Fatalf("expected only AppKit Home: %v", status)
				}
				t.Logf("native Home %v", status)
				return
			}
			if status["boot"] == "error" || time.Now().After(deadline) {
				t.Fatalf("native Home not ready: %v", status)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	awaitHome()
	if runtime.GOOS == "darwin" {
		c.mustTool("workspace", map[string]any{"action": "new", "docKind": "assembly"})
		awaitDisplay("assembly", "webgl2", nil)
		c.mustTool("workspace", map[string]any{"action": "close"})
		awaitHome()
	}
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	awaitFrame(0)
	if software {
		status := c.mustTool("inspect", map[string]any{"what": "runtime", "kind": "workspace"})
		if status["webglProfile"] != "software" {
			t.Fatalf("Windows software WebGL did not start: %v", status)
		}
		c.mustTool("create_primitive", map[string]any{"kind": "box", "width": 30, "height": 20, "depth": 10})
		awaitFrame(1)
		return
	}
	if progressSource != "" {
		checkPackagedProgress(t, c, newMCPTestClient(t, addr), progressSource, work, awaitDisplay)
		return
	}
	if source := os.Getenv("OPEN_SOLID_TEST_CANCEL_ASSEMBLY"); source != "" {
		args := map[string]any{"action": "open", "docKind": "assembly", "path": source}
		checkPackagedSTEPAbort(t, c, newMCPTestClient(t, addr), "workspace", args, "导入 STEP 装配体", "")
		awaitFrame(0)
		c.mustTool("create_primitive", map[string]any{"kind": "box", "width": 30, "height": 20, "depth": 10})
		awaitFrame(1)
		c.mustTool("workspace", map[string]any{"action": "undo"})
		awaitFrame(0)
		return
	}
	if source := os.Getenv("OPEN_SOLID_TEST_CANCEL_EXPORT"); source != "" {
		c.mustTool("workspace", map[string]any{"action": "open", "path": source})
		awaitDisplay("assembly", "webgl2", nil)
		dir := t.TempDir()
		out := filepath.Join(dir, "assembly.step")
		observer := newMCPTestClient(t, addr)
		for _, verify := range []bool{false, true} {
			if err := os.WriteFile(out, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			args := map[string]any{"format": "step-exact", "path": out}
			stage := "正在转换并回读校验几何…"
			if !verify {
				args["params"] = map[string]any{"skipReadback": true}
				stage = "正在写出精确几何…"
			}
			checkPackagedSTEPAbort(t, c, observer, "export", args, "导出精确模型", stage)
			if data, err := os.ReadFile(out); err != nil || string(data) != "original" {
				t.Fatal("destination changed on cancel", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Fatal("staging file left after cancel", files, err)
			}
			if result := c.mustTool("export", args); result["readbackVerified"] != verify {
				t.Fatal("wrong verification mode on retry", result)
			}
			if data, err := os.ReadFile(out); err != nil || !strings.HasPrefix(string(data), "ISO-10303-21") {
				t.Fatal("could not retry STEP export", err)
			}
		}
		return
	}
	if os.Getenv("OPEN_SOLID_NAV_MODEL") == "as1-array" {
		checkPackagedSTEPArray(t, c, work, awaitDisplay)
		return
	}
	if projection := c.mustTool("inspect", map[string]any{"what": "runtime"})["projection"]; projection != "orthographic" && projection != "perspective" {
		t.Fatalf("missing viewport projection: %v", projection)
	}
	result := c.mustTool("create_primitive", map[string]any{"kind": "cylinder", "radius": 10, "depth": 32})
	awaitFrame(1)
	imagePath := filepath.Join(work, "cylinder.png")
	c.mustTool("export", map[string]any{"format": "render", "path": imagePath, "params": map[string]any{"render": map[string]any{"width": 160, "height": 100, "background": "transparent"}}})
	f, err := os.Open(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil || img.Bounds().Dx() != 160 || img.Bounds().Dy() != 100 {
		t.Fatalf("invalid packaged render: %v", err)
	}
	if _, _, _, alpha := img.At(80, 50).RGBA(); alpha != 65535 {
		t.Fatal("missing cylinder at center of rendered image")
	}
	if runtime.GOOS == "darwin" {
		sampleWebKitPan(t, c, "native", 0)
	}
	// The native canvas must present appearance-only revisions without a
	// second copy of the mesh. Restore the cylinder's undo stack afterwards.
	for _, id := range []string{"brushed_steel", "polycarbonate", "clear_glass"} {
		c.mustTool("ref_geom", map[string]any{"action": "set_material", "params": map[string]any{"materialId": id, "bodyId": "body1"}})
		awaitFrame(1)
		m := c.mustTool("inspect", map[string]any{"what": "materials", "id": id})
		if materials, ok := m["bodyMaterials"].(map[string]any); !ok || materials["body1"] != id || num(m, "count") != 1 {
			t.Fatalf("missing body material: %v", m)
		}
		c.mustTool("workspace", map[string]any{"action": "undo"})
		awaitFrame(1)
	}
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": str(result, "createdId"), "params": map[string]any{"depth": 24}})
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

	// Drive actual embedded parts, switch to the SVG surface and back. Copy the
	// fixtures into the temporary workspace so the repo always stays untouched.
	open := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.FromSlash(name))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(work, filepath.Base(name))
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		r := c.mustTool("workspace", map[string]any{"action": "open", "path": path})
		return str(r, "docId")
	}
	// Use the installed translator and OCCT, with no developer paths or
	// vendor applications available on the runners.
	open("node_modules/sldprt/samples/sw2022/C04_cube_hole_5mm.SLDPRT")
	awaitFrame(0)
	offline := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if math.Abs(num(offline, "volume")-(1000-62.5*math.Pi)) > 1e-5 || num(offline, "solids") != 1 {
		t.Fatalf("offline SLDPRT import: %v", offline)
	}
	// Exercise the installed TKFillet/TKOffset libraries and the private
	// history operations used by desktop. Loading only a cylinder would not
	// catch an installation missing a transitive modeling dependency.
	open("testdata/r2/rounded-enclosure.osd")
	awaitFrame(3)
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": "f17", "params": map[string]any{"shellOutward": true, "thickness": 3}})
	awaitFrame(3)
	e := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if math.Abs(num(e, "volume")-(roundedArea(86, 66, 9)*33-roundedArea(80, 60, 6)*30)) > .001 {
		t.Fatalf("incorrect shell: %v", e)
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	awaitFrame(3)
	open("testdata/r2/countersunk-plate.osd")
	awaitFrame(2)
	plate := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if math.Abs(num(plate, "volume")-drillFixtureVolume(12, 135)) > .001 {
		t.Fatalf("incorrect drill: %v", plate)
	}
	open("testdata/r2/reducer-surface.osd")
	sheetFrame := func(n int) {
		t.Helper()
		awaitDisplay("part", "webgl2", map[string]int{"features": 2, "visibleSurfaces": n})
	}
	sheetFrame(1)
	sheet := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if num(sheet, "volume") != 0 || num(sheet, "solids") != 0 || math.Abs(num(sheet, "surfaceArea")-reducerSurfaceArea()) > 1e-4 {
		t.Fatalf("incorrect open sheet: %v", sheet)
	}
	c.mustTool("manage_feature", map[string]any{"action": "set_visible", "featureId": "f9", "visible": false})
	sheetFrame(0)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	sheetFrame(1)
	c.mustTool("create_feature", map[string]any{"kind": "thicken", "sourceFeature": "f9", "thickness": 2, "midplane": true})
	awaitDisplay("part", "webgl2", map[string]int{"features": 3, "visibleSurfaces": 0})
	wall := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if num(wall, "solids") != 1 || num(wall, "surfaceFaces") != 0 || math.Abs(num(wall, "volume")-8096.695861) > 1e-4 {
		t.Fatalf("incorrect thickened shell: %v", wall)
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	sheetFrame(1)
	open("testdata/advanced/knit-staged.osd")
	awaitDisplay("part", "webgl2", map[string]int{"features": 6, "visibleSurfaces": 0})
	for _, format := range []string{"step-exact", "iges"} {
		report := c.mustTool("export", map[string]any{"format": format, "path": filepath.Join(work, "缝合验证."+strings.TrimSuffix(format, "-exact"))})
		knit := report["exact"].(map[string]any)["readback"].(map[string]any)
		if math.Abs(num(knit, "volume")-550*math.Pi) > 1e-6 || num(knit, "solids") != 1 ||
			num(knit, "surfaceFaces") != 0 || num(knit, "cylinders") < 3 {
			t.Fatalf("installed %s lost staged knit or its through hole: %v", format, knit)
		}
	}
	open("testdata/r2/transition.osd")
	awaitFrame(2)
	coupler := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if num(coupler, "solids") != 1 || math.Abs(num(coupler, "volume")-36613.53946) > .02 {
		t.Fatalf("incorrect loft and cut: %v", coupler)
	}
	open("testdata/r2/return-tube.osd")
	checkPipe := func(volume float64) {
		t.Helper()
		awaitFrame(1)
		tube := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
		if num(tube, "solids") != 1 || math.Abs(num(tube, "volume")-volume) > .001 {
			t.Fatalf("incorrect return tube: %v", tube)
		}
	}
	checkPipe(18258.552079)
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": "f10", "params": map[string]any{"bendRadius": 13, "thickness": 1.5}})
	checkPipe(21490.557610)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkPipe(18258.552079)
	open("testdata/r2/cam_disc_spline.osd")
	awaitFrame(1)
	cam := c.mustTool("inspect", map[string]any{"what": "profile", "sketchId": "sk1"})["exact"].(map[string]any)
	if num(cam, "cubics") != 8 || num(cam, "loops") != 3 || math.Abs(num(cam, "area")-2634.63652796168) > .0001 {
		t.Fatal("lost closed spline profile", cam)
	}
	iges := c.mustTool("export", map[string]any{"format": "iges", "path": filepath.Join(work, "样条验证.iges")})["exact"].(map[string]any)
	if got := num(iges["readback"].(map[string]any), "volume"); math.Abs(got-31615.6383355402) > .001 {
		t.Fatal("installed IGES spline volume", got)
	}
	assertJSONFileVersion(t, filepath.FromSlash("testdata/r7/compensated-bracket.osd"), 17)
	bracketID := open("testdata/r7/compensated-bracket.osd")
	checkBends := func(length float64, count int) {
		t.Helper()
		awaitFrame(1)
		flat := c.mustTool("inspect", map[string]any{"what": "flat"})
		if math.Abs(num(flat, "length")-length) > 1e-7 || int(num(flat, "overrideCount")) != count || num(flat, "holeCount") != 4 {
			t.Fatal("bend compensation", flat)
		}
	}
	checkBends(101.8, 2)
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": "f2", "params": map[string]any{"sheet": map[string]any{"bendRules": []any{}}}})
	checkBends(90+3.8*math.Pi, 0)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkBends(101.8, 2)
	compatPartPath := filepath.Join(work, "compat-v17.osd")
	c.mustTool("workspace", map[string]any{"action": "save", "path": compatPartPath})
	assertJSONFileVersion(t, compatPartPath, 17)
	c.mustTool("workspace", map[string]any{"action": "close", "docId": bracketID})
	c.mustTool("workspace", map[string]any{"action": "open", "path": compatPartPath})
	checkBends(101.8, 2)
	open("testdata/r3/fixture-frame.osd")
	placed := func(depth float64) {
		t.Helper()
		awaitDisplay("part", "webgl2", map[string]int{"features": 2, "datumPoints": 2, "datumFrames": 1})
		local := c.mustTool("inspect", map[string]any{"what": "mass", "frameId": "cs19"})
		bounds := local["boundsMin"].([]any)
		if math.Abs(bounds[2].(float64)+depth) > 1e-5 || math.Abs(bounds[1].(float64)+40) > 1e-5 {
			t.Fatal("bad fixture orientation", bounds)
		}
	}
	placed(12)
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": "f16", "params": map[string]any{"depth": 19}})
	placed(19)
	check := c.mustTool("export", map[string]any{"format": "step-exact", "frameId": "cs19", "path": filepath.Join(work, "fixture.step")})
	inFixture := check["exact"].(map[string]any)["readback"].(map[string]any)
	if math.Abs(num(inFixture, "volume")-((80*60-math.Pi*100)*19-288)) > .001 {
		t.Fatal("fixture readback", inFixture)
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	placed(12)
	c.mustTool("manage_feature", map[string]any{"action": "pmi", "params": map[string]any{"action": "auto", "limits": map[string]any{"kind": "symmetric", "upper": .1}}})
	awaitDisplay("part", "webgl2", map[string]int{"modelDimensions": 4})
	c.mustTool("drawing", map[string]any{"action": "create_from_doc", "paperSize": "A3"})
	c.mustTool("drawing", map[string]any{"action": "import_pmi"})
	awaitDisplay("drawing", "svg", map[string]int{"dimensions": 4})
	c.mustTool("workspace", map[string]any{"action": "undo"})
	awaitDisplay("drawing", "svg", map[string]int{"dimensions": 0})
	open("testdata/r4/constraint-check.osd")
	awaitFrame(1)
	c.mustTool("sketch", map[string]any{"action": "edit", "sketchId": "sk2"})
	checkRepairs := func(issues, dimensions int) {
		t.Helper()
		awaitDisplay("part", "webgl2", map[string]int{"sketchIssues": issues, "sketchDimensions": dimensions})
	}
	checkRepairs(2, 5)
	edits := []map[string]any{{"id": "d24", "action": "reference"}, {"id": "d25", "action": "remove"}}
	plan := c.mustTool("sketch", map[string]any{"action": "diagnose", "repairs": edits})
	if plan["status"] != "fully" || plan["preview"] != true {
		t.Fatal("constraint preview", plan)
	}
	c.mustTool("sketch", map[string]any{"action": "repair", "repairs": edits})
	checkRepairs(0, 4)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkRepairs(2, 5)
	c.mustTool("workspace", map[string]any{"action": "redo"})
	checkRepairs(0, 4)
	c.mustTool("sketch", map[string]any{"action": "update_dimension", "dimensionId": "d23", "value": 7})
	c.mustTool("sketch", map[string]any{"action": "finish"})
	awaitFrame(1)
	bored := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if math.Abs(num(bored, "volume")-(4000-98*math.Pi)*8) > .001 {
		t.Fatal("incorrect adjusted holes", bored)
	}
	open("testdata/r4/dimensioned-corners.osd")
	awaitFrame(1)
	corners := c.mustTool("inspect", map[string]any{"what": "sketches"})["sketches"].([]any)[0].(map[string]any)
	first := corners["corners"].([]any)[0].(map[string]any)
	radiusID := first["dimensionIds"].([]any)[0]
	c.mustTool("sketch", map[string]any{"action": "edit", "sketchId": corners["id"]})
	cornerFrame := func() {
		t.Helper()
		awaitDisplay("part", "webgl2", map[string]int{"sketchCorners": 2, "cornerDimensions": 3})
	}
	cornerFrame()
	c.mustTool("sketch", map[string]any{"action": "update_dimension", "dimensionId": radiusID, "value": 12})
	cornerFrame()
	c.mustTool("sketch", map[string]any{"action": "finish"})
	awaitFrame(1)
	machined := c.mustTool("inspect", map[string]any{"what": "exact"})["model"].(map[string]any)
	if math.Abs(num(machined, "volume")-(80*50-14-144*(1-math.Pi/4)-25*math.Pi)*10) > .001 {
		t.Fatal("incorrect corner plate", machined)
	}
	open("testdata/r5/rigid-guide.osa")
	checkRigid := func(leaves int) {
		t.Helper()
		awaitDisplay("assembly", "webgl2", map[string]int{"components": 2, "assemblyLeaves": leaves, "mates": 2})
	}
	checkRigid(4)
	guide := c.mustTool("export", map[string]any{"format": "step-exact", "path": filepath.Join(work, "装配验证.step")})["exact"].(map[string]any)
	guideRead := guide["readback"].(map[string]any)
	guideMass := guide["massProperties"].(map[string]any)
	if math.Abs(num(guideMass, "mass")-1.3205181947475757) > 1e-9 || math.Abs(num(guideMass["centerOfMass"].(map[string]any), "z")-13.2131210582) > 1e-8 {
		t.Fatal("packaged exact mass", guideMass)
	}
	if num(guide, "parts") != 3 || num(guide, "instances") != 6 || num(guide, "subassemblies") != 2 || num(guideRead, "solids") != 6 || math.Abs(num(guideRead, "volume")-(115200+16320*math.Pi)) > 1e-5 {
		t.Fatal("packaged STEP assembly readback", guide)
	}
	checkRigid(4)
	axis := func(id string) map[string]any {
		return map[string]any{"componentId": id, "faceTopoId": "f3:side:0:0:0", "mode": "axis"}
	}
	spacing := c.mustTool("inspect", map[string]any{"what": "measure", "refs": []map[string]any{axis("c3/c2"), axis("pat6:c3:1:0/c2")}})
	if spacing["kind"] != "axis-axis" || num(spacing, "distance") != 105 || num(spacing, "angle") != 0 {
		t.Fatal("wrong spacing between assembly instances", spacing)
	}
	if n := num(c.mustTool("assembly", map[string]any{"action": "mass"}), "componentCount"); n != 6 {
		t.Fatalf("expected six physical parts, got %v", n)
	}
	meta := c.mustTool("assembly", map[string]any{"action": "inspect"})
	c.mustTool("assembly", map[string]any{"action": "properties", "componentId": "c2", "docId": meta["docId"], "revision": meta["revision"],
		"params": map[string]any{"material": "铝合金", "density": 2700, "color": "#4b8fd6", "transparent": true}})
	checkRigid(4)
	aluminum := c.mustTool("inspect", map[string]any{"what": "exact"})["massProperties"].(map[string]any)
	if math.Abs(num(aluminum, "mass")-.7660682799459446) > 1e-9 {
		t.Fatal("pattern material propagation", aluminum)
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkRigid(4)
	c.mustTool("assembly", map[string]any{"action": "suppress", "componentId": "c3"})
	checkRigid(0)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkRigid(4)
	reopenedGuide := c.mustTool("workspace", map[string]any{"action": "open", "docKind": "assembly", "path": filepath.Join(work, "装配验证.step")})
	if num(reopenedGuide, "rootCount") != 4 || num(reopenedGuide, "bodyCount") != 6 || reopenedGuide["fixed"] != true {
		t.Fatal("STEP assembly import", reopenedGuide)
	}
	awaitDisplay("assembly", "webgl2", map[string]int{"components": 4, "assemblyLeaves": 4, "mates": 0})
	reopenedMass := c.mustTool("assembly", map[string]any{"action": "mass", "params": map[string]any{"requireExact": true}})
	if reopenedMass["basis"] != "occt" || math.Abs(num(reopenedMass, "mass")-num(guideMass, "mass")) > 1e-9 ||
		math.Abs(reopenedMass["centerOfMass"].([]any)[2].(float64)-num(guideMass["centerOfMass"].(map[string]any), "z")) > 1e-8 {
		t.Fatal("STEP changed mass or center", reopenedMass, guideMass)
	}
	sleeve := c.mustTool("assembly", map[string]any{"action": "inspect", "componentId": "c3/c3", "limit": 1})
	if sleeve["material"] != "黄铜" || sleeve["color"] != "#d4a45f" || math.Abs(num(sleeve, "density")-8500) > 1e-5 {
		t.Fatal("STEP assembly material and color", sleeve)
	}
	assertJSONFileVersion(t, filepath.FromSlash("testdata/r5/finish-plates.osa"), 2)
	open("testdata/r5/finish-plates.osa")
	awaitDisplay("assembly", "webgl2", map[string]int{"components": 3, "mates": 0})
	for _, joint := range []struct {
		file, action      string
		mates             int
		start, delta, end float64
	}{
		{"limited-slide", "move", 2, 20, 100, 40},
		{"flanged-slide", "move", 2, 80, 100, 160},
		{"limited-hinge", "rotate", 3, 35, -100, 15},
	} {
		fixturePath := filepath.FromSlash("testdata/r5/" + joint.file + ".osa")
		assertJSONFileVersion(t, fixturePath, 5)
		jointID := open("testdata/r5/" + joint.file + ".osa")
		check := func(value float64) {
			t.Helper()
			awaitDisplay("assembly", "webgl2", map[string]int{"components": 2, "mates": joint.mates})
			meta := c.mustTool("assembly", map[string]any{"action": "inspect"})
			m := meta["mates"].([]any)[joint.mates-1].(map[string]any)
			if r := m["limit"].(map[string]any); math.Abs(num(r, "value")-value) > 1e-5 {
				t.Fatal(joint.file, r)
			}
		}
		check(joint.start)
		c.mustTool("assembly", map[string]any{"action": joint.action, "componentId": "c3", "delta": []float64{0, 0, joint.delta}})
		check(joint.end)
		c.mustTool("workspace", map[string]any{"action": "undo"})
		check(joint.start)
		if joint.file == "limited-slide" {
			compatAsmPath := filepath.Join(work, "compat-v5.osa")
			c.mustTool("workspace", map[string]any{"action": "save", "path": compatAsmPath})
			assertJSONFileVersion(t, compatAsmPath, 5)
			c.mustTool("workspace", map[string]any{"action": "close", "docId": jointID})
			c.mustTool("workspace", map[string]any{"action": "open", "path": compatAsmPath})
			check(joint.start)
		}
	}
	gearID := open("testdata/r5/gear-pair.osa")
	checkGears := func() { t.Helper(); awaitDisplay("assembly", "webgl2", map[string]int{"components": 2, "mates": 5}) }
	checkGears()
	drive := c.mustTool("assembly", map[string]any{"action": "drive_mate", "mateId": "m8", "value": 450})
	if d, ok := drive["drive"].(map[string]any); !ok || math.Abs(num(d, "angleB")+225) > 1e-5 {
		t.Fatalf("unexpected gear drive: %v", drive)
	}
	checkGears()
	assertJSONFileVersion(t, filepath.FromSlash("testdata/r1/plate.osdrw"), 2)
	open("testdata/r1/plate.osdrw")
	awaitDisplay("drawing", "svg", map[string]int{"views": 4, "dimensions": 2})
	open("testdata/r6/plate-tolerances.osdrw")
	awaitDisplay("drawing", "svg", map[string]int{"views": 4, "dimensions": 4})
	open("testdata/r6/geometric-controls.osdrw")
	checkControls := func(n int) {
		t.Helper()
		awaitDisplay("drawing", "svg", map[string]int{"views": 4, "dimensions": 6, "controls": n})
	}
	checkControls(6)
	c.mustTool("drawing", map[string]any{"action": "control", "control": map[string]any{"action": "delete", "id": "gdt17"}})
	checkControls(5)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkControls(6)
	assertJSONFileVersion(t, filepath.FromSlash("testdata/r6/surface-finish.osdrw"), 10)
	finishID := open("testdata/r6/surface-finish.osdrw")
	checkFinishes := func(n int) {
		t.Helper()
		awaitDisplay("drawing", "svg", map[string]int{"views": 4, "dimensions": 6, "controls": 6 + n, "finishes": n})
	}
	checkFinishes(4)
	c.mustTool("drawing", map[string]any{"action": "control", "control": map[string]any{"action": "delete", "id": "gdt19"}})
	checkFinishes(3)
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkFinishes(4)
	compatDrwPath := filepath.Join(work, "compat-v10.osdrw")
	c.mustTool("workspace", map[string]any{"action": "save", "path": compatDrwPath})
	assertJSONFileVersion(t, compatDrwPath, 10)
	c.mustTool("workspace", map[string]any{"action": "close", "docId": finishID})
	c.mustTool("workspace", map[string]any{"action": "open", "path": compatDrwPath})
	checkFinishes(4)
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": gearID})
	checkGears()
	c.mustTool("workspace", map[string]any{"action": "undo"})
	checkGears()
	var arrayID string
	copies := 64
	if os.Getenv("OPEN_SOLID_NAV_MODEL") == "gears" {
		arrayID = prepareGearNavigationAssembly(t, c)
		copies = 400
		awaitFrame(0)
	} else {
		arrayID = prepareNavigationAssembly(t, c)
		awaitFrame(1)
	}
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": arrayID})
	awaitDisplay("assembly", "webgl2", map[string]int{"instancedCopies": copies})
	if runtime.GOOS == "darwin" {
		// Simulate the same buffer workload on a virtual 1x display. Alternate
		// trial order, allowing a fresh full-size frame after every gesture.
		for _, mode := range []string{"fixed2x", "adaptive2x", "adaptive2x", "fixed2x", "fixed2x", "adaptive2x"} {
			if !sampleWebKitPan(t, c, mode, copies) {
				if copies == 400 {
					t.Fatal("requested gear benchmark did not collect a full gesture")
				}
				break
			}
			if os.Getenv("OPEN_SOLID_NAV_FENCES") == "1" && !sampleWebKitPan(t, c, mode+"-fence", copies) {
				t.Fatal("no WebGL completion timing for", mode)
			}
		}
		c.mustTool("inspect", map[string]any{"what": "runtime", "kind": "navigation_probe", "source": "reset"})
	}
}

// Exercise the same CLI and geometry references as a desktop client.
// Re-enter the tab to fit the entire array rather than just the source.
func prepareNavigationAssembly(t *testing.T, c *mcpTestClient) string {
	t.Helper()
	type obj = map[string]any
	c.mustTool("workspace", obj{"action": "new", "docKind": "part"})
	block := c.mustTool("create_primitive", obj{"kind": "cylinder", "radius": 10, "depth": 18})
	assembly := c.mustTool("assembly", obj{"action": "create_from_parts", "partDocIds": []string{str(block, "docId")}})
	info := c.mustTool("assembly", obj{"action": "inspect"})
	source := info["components"].([]any)[0].(obj)
	c.mustTool("assembly", obj{"action": "pattern", "pattern": obj{
		"kind": "linear", "sourceIds": []string{str(source, "id")},
		"count1": 8, "spacing1": 26, "dir1": obj{"x": 1},
		"count2": 8, "spacing2": 26, "dir2": obj{"z": 1},
	}})
	if count := num(c.mustTool("assembly", obj{"action": "mass"}), "componentCount"); count != 64 {
		t.Fatal("expected 64 instances", count)
	}
	c.mustTool("workspace", obj{"action": "switch", "docId": block["docId"]})
	return str(assembly, "docId")
}

// Use the same source and transforms as the browser navigation fixture.
// Source triangle counts exclude instance copies in the runtime estimate.
func prepareGearNavigationAssembly(t *testing.T, c *mcpTestClient) string {
	t.Helper()
	type obj = map[string]any
	assembly := c.mustTool("workspace", obj{"action": "new", "docKind": "assembly"})
	seed := c.mustTool("assembly", obj{"action": "insert", "presetKind": "gear40", "fixed": true})
	c.mustTool("assembly", obj{"action": "pattern", "pattern": obj{
		"kind": "linear", "sourceIds": []string{str(seed, "createdId")},
		"count1": 20, "spacing1": 90, "dir1": obj{"x": 1},
		"count2": 20, "spacing2": 90, "dir2": obj{"y": 1},
	}})
	estimate := c.mustTool("inspect", obj{"what": "runtime", "kind": "geometry"})["estimated"].(obj)
	count := num(c.mustTool("assembly", obj{"action": "mass"}), "componentCount")
	if count != 400 || num(estimate, "sources") != 1 || num(estimate, "triangles")*count < 1e6 {
		t.Fatal("wrong navigation assembly", count, estimate)
	}
	t.Logf("%.0f gears, %.0f triangles, shared source %v", count, num(estimate, "triangles")*count, estimate)
	c.mustTool("workspace", obj{"action": "new", "docKind": "part"})
	return str(assembly, "docId")
}

// Never gate on the refresh rate of a hosted runner. Assert only that
// the idle frame and actual draw dimensions agree with the requested mode.
func sampleWebKitPan(t *testing.T, c *mcpTestClient, mode string, copies int) bool {
	t.Helper()
	type obj = map[string]any
	base, fence := strings.CutSuffix(mode, "-fence")
	probe := c.mustTool("inspect", obj{"what": "runtime", "kind": "navigation_probe", "source": mode})
	if probe["started"] != true {
		t.Log("WKWebView was not visible, skipping frame timing")
		return false
	}
	until := time.Now().Add(7 * time.Second)
	for time.Now().Before(until) {
		time.Sleep(250 * time.Millisecond)
		status := c.mustTool("inspect", obj{"what": "runtime"})
		nav, ok := status["navigation"].(obj)
		if !ok || fence && nav["fenceFrames"] == nil {
			continue
		}
		t.Logf("WKWebView trackpad pan, %s, physical DPR %v, idle %vx%v, moving %v", mode, status["dpr"], status["width"], status["height"], nav)
		if fence && (num(nav, "fenceFrames") != 24 || num(nav, "fenceMedianMs") <= 0 || num(nav, "fenceP95Ms") < num(nav, "fenceMedianMs")) {
			t.Fatal("invalid WebGL completion timing", nav)
		}
		if nav["gesture"] != "pan" || num(nav, "idleWidth") != num(status, "width") || num(nav, "idleHeight") != num(status, "height") ||
			num(nav, "calls") < 1 || num(nav, "p95Ms") <= 0 || num(nav, "intervals") < 3 || num(nav, "width") > num(status, "width") || num(nav, "height") > num(status, "height") {
			t.Fatalf("invalid navigation samples %v", status)
		}
		if mode != "native" {
			if _, ok := nav["displayLink"].(bool); !ok || num(nav, "blurredFrames") < 1 {
				t.Fatalf("missing viewport clock or default pan blur: %v", nav)
			}
			reduced := num(nav, "width") < 2400 && num(nav, "height") < 1500
			if nav["adaptive"] != (base == "adaptive2x") || reduced != (base == "adaptive2x") ||
				num(status, "width") != 2400 || num(status, "height") != 1500 || num(status, "instancedCopies") != float64(copies) {
				t.Fatal("failed simulated 2x buffer restoration or missing instances", mode, status)
			}
			if copies == 400 && (num(nav, "calls") >= 50 || !fence && num(nav, "intervals") < 32) {
				t.Fatal("dense assembly lost batching or split one gesture", nav)
			}
		}
		return true
	}
	t.Log("WKWebView did not finish a continuous gesture before timeout. No frame interval result.")
	return false
}
