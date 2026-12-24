package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

type testPanel struct {
	title, detail string
	closed        int
	action        *progressCancel
}

func (p *testPanel) setCancel(action *progressCancel) { p.action = action }
func (p *testPanel) update(title, detail string)      { p.title, p.detail = title, detail }
func (p *testPanel) close()                           { p.closed++ }

func TestProgressLifetime(t *testing.T) {
	synctest.Test(t, testProgressLifetime)
}

func testProgressLifetime(t *testing.T) {
	h := &newWorkspace().progress
	var panel testPanel
	shows := 0
	// Mirror Window.Update. Timer goroutines only enqueue work, and the
	// window thread drains it in order before inspecting panel state.
	queue := make(chan func(), 16)
	h.post = func(fn func()) { queue <- fn }
	flush := func() {
		synctest.Wait()
		for len(queue) > 0 {
			(<-queue)()
		}
	}
	advance := func(d time.Duration) {
		flush()
		time.Sleep(d)
		flush()
	}
	h.show = func() progressPanel { shows++; return &panel }
	defer h.shutdown()
	quick := h.begin("保存文档", "写入")
	advance(149 * time.Millisecond)
	quick.finish()
	advance(time.Second)
	if shows != 0 {
		t.Fatal("short job flashed")
	}
	open := h.begin("打开文档", "读取")
	advance(150 * time.Millisecond)
	open.complete("part", 4)
	flush()
	h.presented("other", 5)
	h.presented("part", 3)
	if panel.detail != "正在显示文档…" || panel.closed != 0 {
		t.Fatal(panel)
	}
	draw := h.begin("生成工程图", "准备")
	draw.view(2, 4)
	advance(150 * time.Millisecond)
	if shows != 1 || panel.detail != "正在投影视图 2 / 4" || !h.visible.Load().System {
		t.Fatal(panel)
	}
	failure := errors.New("failed")
	draw.finishFrame(&Snapshot{DocID: "drawing", Revision: 5}, &failure)
	flush()
	if panel.title != "打开文档" || panel.closed != 0 {
		t.Fatal(panel)
	}
	h.presented("part", 4)
	if panel.closed != 1 || h.visible.Load() != nil {
		t.Fatal(panel)
	}
	missing := h.begin("生成工程图", "准备")
	missing.complete("hidden", 6)
	advance(6 * time.Second)
	if panel.closed != 2 || h.visible.Load() != nil {
		t.Fatal("missing canvas stranded the panel")
	}
	canceled := 0
	job := h.begin("重建特征", "试算")
	job.allowCancel(func() { canceled++ })
	advance(150 * time.Millisecond)
	if !h.visible.Load().Cancelable || panel.action == nil {
		t.Fatal("missing native cancel action")
	}
	setProgressCancel(42, panel.action)
	requestProgressCancel(42)
	job.complete("part", 8)
	flush()
	setProgressCancel(42, panel.action)
	requestProgressCancel(42)
	if canceled != 1 || h.visible.Load().Cancelable || panel.action != nil {
		t.Fatal("cancel remained active after publication")
	}
	h.presented("part", 8)
	late := h.begin("导出模型", "准备")
	advance(150 * time.Millisecond)
	h.shutdown()
	late.stage("写入")
	late.finish()
	flush()
	late.reveal()
	if panel.closed != 4 || h.visible.Load() != nil || len(h.jobs) != 0 {
		t.Fatal(panel)
	}
}

func TestPackagedProgress(t *testing.T) {
	source := os.Getenv("OPEN_SOLID_BENCH_OSD")
	if source == "" {
		t.Skip("requires a large solid model for the native progress check")
	}
	testPackagedDesktop(t, source)
}

// The observer uses its own MCP session so
// progress remains observable while the CAD request holds the workspace lock.
func checkPackagedProgress(t *testing.T, c, observer *mcpTestClient, source, work string, awaitDisplay func(string, string, map[string]int)) {
	t.Helper()
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "sample.osd")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(tool string, args map[string]any, want string) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			t.Run(tool, func(sub *testing.T) {
				worker := *c
				worker.t = sub
				worker.mustTool(tool, args)
				c.nextID = worker.nextID
			})
		}()
		seen := false
		start := time.Now()
		prev := ""
		for {
			status := observer.mustTool("inspect", map[string]any{"what": "runtime", "kind": "progress"})
			if p, ok := status["progress"].(map[string]any); ok {
				if p["system"] != true {
					t.Errorf("expected system control: %v", p)
				}
				if p["operation"] != want {
					t.Errorf("unexpected operation during %s: %v", want, p)
				}
				seen = true
				key, _ := json.Marshal(p)
				if string(key) != prev {
					prev = string(key)
					t.Log(time.Since(start), prev)
				}
			} else {
				select {
				case <-done:
					if !seen {
						t.Errorf("did not observe %s", want)
					}
					t.Log(want, "closed", time.Since(start))
					return
				default:
				}
			}
			if time.Since(start) > 45*time.Second {
				t.Fatal("progress stuck", status)
			}
			time.Sleep(35 * time.Millisecond)
		}
	}
	run("workspace", map[string]any{"action": "open", "path": path}, "打开文档")
	awaitDisplay("part", "webgl2", nil)
	run("drawing", map[string]any{"action": "create_from_doc"}, "生成工程图")
	awaitDisplay("drawing", "svg", map[string]int{"views": 4})
	run("export", map[string]any{"format": "pdf-all", "path": filepath.Join(work, "sample.pdf")}, "导出工程图")
}
