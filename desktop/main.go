// openSolid is a parametric 3D CAD part modeler in Go, shown in the
// system's webview through mygo. The kernel (sketch solver, extrusions,
// revolutions, holes, patterns and mesh booleans) is in internal/cad; the
// page in src/ is the SolidWorks-style workspace.
//
//	bun run dev    # live reload, Vite frontend
//	bun run build  # a packaged app in build/
package main

import (
	"log"
	"os"
	"runtime"

	"github.com/egoist/mygo"
)

func main() {
	app := mygo.App
	app.SetName("openSolid")
	app.SetOpenFileExtensions("osd")

	// WebView2 draws the viewport through ANGLE. On machines without a
	// usable GPU (VMs, remote sessions) its D3D11 path fails and the page
	// gets no WebGL context at all, so the app asks for SwiftShader instead
	// unless the user chose their own browser arguments or openSolid's
	// hardware path (OPEN_SOLID_GPU=1). macOS and Linux need nothing here.
	if runtime.GOOS == "windows" &&
		os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") == "" &&
		os.Getenv("OPEN_SOLID_GPU") != "1" {
		os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS",
			"--use-gl=angle --use-angle=swiftshader --enable-unsafe-swiftshader --ignore-gpu-blocklist")
	}

	svc := newSolid()
	mygo.Bind(svc)

	app.WhenReady(func() {
		app.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{Label: "文件", Submenu: []*mygo.MenuItem{
				{Label: "新建", Accelerator: "CmdOrCtrl+N", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "new") }},
				{Label: "打开…", Accelerator: "CmdOrCtrl+O", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "open") }},
				{Label: "保存", Accelerator: "CmdOrCtrl+S", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "save") }},
				{Label: "另存为…", Accelerator: "CmdOrCtrl+Shift+S", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "saveAs") }},
				mygo.Separator(),
				{Label: "导出 STL…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "exportStl") }},
				mygo.Separator(),
				{Role: mygo.RoleClose},
			}},
			{Label: "编辑", Submenu: []*mygo.MenuItem{
				{Label: "撤销", Accelerator: "CmdOrCtrl+Z", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "undo") }},
				{Label: "重做", Accelerator: "CmdOrCtrl+Shift+Z", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "redo") }},
				mygo.Separator(),
				{Role: mygo.RoleCut},
				{Role: mygo.RoleCopy},
				{Role: mygo.RolePaste},
			}},
			{Label: "视图", Submenu: []*mygo.MenuItem{
				{Label: "等轴测", Accelerator: "CmdOrCtrl+7", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:iso") }},
				{Label: "前视", Accelerator: "CmdOrCtrl+1", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:front") }},
				{Label: "上视", Accelerator: "CmdOrCtrl+5", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:top") }},
				{Label: "右视", Accelerator: "CmdOrCtrl+3", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:right") }},
				mygo.Separator(),
				{Label: "适合窗口", Accelerator: "F", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:fit") }},
				mygo.Separator(),
				{Label: "带边线上色", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:shadedEdges") }},
				{Label: "上色", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:shaded") }},
				{Label: "消除隐藏线", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:hlv") }},
				{Label: "隐藏线可见", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:hidden") }},
				{Label: "线架图", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:wire") }},
			}},
			{Label: "草图", Submenu: []*mygo.MenuItem{
				{Label: "新建草图（前视）", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:Front") }},
				{Label: "新建草图（上视）", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:Top") }},
				{Label: "新建草图（右视）", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:Right") }},
				mygo.Separator(),
				{Label: "完成草图", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:finish") }},
			}},
			{Label: "插入", Submenu: []*mygo.MenuItem{
				{Label: "凸台/基体拉伸", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:extrude") }},
				{Label: "旋转凸台", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:revolve") }},
				{Label: "扫描凸台", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:sweep") }},
				{Label: "放样凸台", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:loft") }},
				{Label: "异型孔向导", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:hole") }},
				{Label: "线性阵列", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:pattern") }},
				{Label: "圆周阵列", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:circular") }},
				{Label: "镜像", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:mirror") }},
				{Label: "圆角", Accelerator: "CmdOrCtrl+Alt+F", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:fillet") }},
				{Label: "倒角", Accelerator: "CmdOrCtrl+Alt+C", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:chamfer") }},
				{Label: "抽壳", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:shell") }},
				{Label: "缩放", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:scale") }},
			}},
			{Role: mygo.RoleWindowMenu},
			{Label: "帮助", Submenu: []*mygo.MenuItem{
				{Label: "关于 openSolid", Click: func(_ *mygo.MenuItem, w *mygo.Window) {
					mygo.Dialog.Message(mygo.MessageOptions{
						Parent:  w,
						Type:    mygo.MessageInfo,
						Title:   "关于 openSolid",
						Message: "openSolid",
						Detail:  "跨平台参数化 CAD 原型 · Go + mygo · 内核 openSolid/cad",
					})
				}},
			}},
		}))
		openWindow(svc)
	})

	app.OnOpenFile(func(path string) {
		if _, err := svc.OpenPath(path); err != nil {
			return
		}
		if w := mygo.FocusedWindow(); w != nil {
			_ = Command.Emit(w, "refresh")
		}
	})

	// The macOS habit: the app stays alive with no windows, and clicking the
	// Dock icon reopens one.
	app.OnWindowAllClosed(func() {})
	app.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openWindow(svc)
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func openWindow(svc *Solid) {
	mygo.NewWindow(mygo.WindowOptions{
		Title:           "openSolid — 零件1",
		Width:           1440,
		Height:          840,
		MinWidth:        1020,
		MinHeight:       640,
		BackgroundColor: "#f4f5f7",
		URL:             "/",
		StateKey:        "main",
	})
}

func run(w *mygo.Window, command string) {
	if w == nil {
		w = mygo.FocusedWindow()
	}
	_ = Command.Emit(w, command)
}

func platformName() string { return runtime.GOOS }
