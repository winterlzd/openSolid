// openSolid is a parametric 3D CAD part modeler in Go, with native MyGo controls
// around an embedded drawing and 3D canvas. The kernel (sketch solver, extrusions,
// revolutions, holes, patterns and mesh booleans) is in internal/cad; src/ provides the command controllers and canvas renderers.
//
//	bun run dev    # live reload, Vite frontend
//	bun run build  # a packaged app in build/
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type windowRegistry struct {
	mu         sync.Mutex
	windows    []*mygo.Window
	menu       *mygo.Menu
	menuLabels map[*mygo.MenuItem]menuLabel
	svc        *Solid
}

var (
	appReg                   windowRegistry
	forceQuit                atomic.Bool
	windowsSoftwareRendering bool
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--mcp-stdio" || os.Args[1] == "--mcp-http") {
		ctx := context.Background()
		if os.Args[1] == "--mcp-http" {
			var stop context.CancelFunc
			ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
			defer stop()
		}
		if err := runHeadlessMCP(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	app := mygo.App
	app.SetName("openSolid")
	app.SetLanguages("zh-CN", "en", "ja")
	formats := []string{"osd", "osa", "osdrw", "step", "stp", "iges", "igs", "fcstd", "sldprt", "sldasm", "slddrw"}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		formats = append(formats, "f3d")
	}
	app.SetOpenFileExtensions(formats...)

	if runtime.GOOS == "windows" {
		if args := windowsBrowserArguments(os.Getenv, slices.Contains(os.Args[1:], windowsSoftwareRenderingFlag)); args != "" {
			if err := os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", args); err != nil {
				log.Printf("openSolid: WebView2 software rendering: %v", err)
			} else {
				windowsSoftwareRendering = true
			}
		}
	}

	svc := newDesktopSolid()
	stopRecovery := svc.startRecovery()
	defer stopRecovery()
	appReg.svc = svc
	mygo.Bind(svc)

	// Start the local MCP server by default (127.0.0.1:1206) so external AI
	// agents can model directly in openSolid. Always release port 1206 cleanly
	// on app quit, return, or OS signals.
	_, stopMCP := startMCPServer(svc)
	defer stopMCP()

	app.OnWillQuit(func(_ *mygo.QuitEvent) {
		stopMCP()
	})
	app.OnQuit(func() {
		stopMCP()
	})

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		forceQuit.Store(true)
		stopMCP()
		app.Quit()
		// Guarantee clean exit if the GUI event loop does not unwind promptly.
		time.AfterFunc(1500*time.Millisecond, func() {
			os.Exit(0)
		})
	}()

	app.WhenReady(func() {
		menu := buildAppMenu(svc)
		appReg.mu.Lock()
		appReg.menu = menu
		appReg.menuLabels = menuSources(menu.Items())
		appReg.mu.Unlock()
		app.SetMenu(menu)

		svc.enableGUI(func(snap Snapshot) {
			syncUI(snap, true)
		})
		openWindow(svc, "")
	})

	app.OnOpenFile(func(path string) {
		go func() {
			w := activeWindow()
			if !svc.confirmDiscardWithParent(w) {
				return
			}
			if w == nil {
				w = openWindow(svc, "")
			}
			finish := beginFileOpen(w)
			_, err := svc.OpenPath(path)
			finish()
			if err != nil {
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Type: mygo.MessageWarning, Title: tr("打开零件"), Message: tr("无法打开所选文档"), Detail: err.Error(), Buttons: []string{tr("好")}})
				return
			}
		}()
	})

	// Registering OnWindowAllClosed suppresses MyGo's default quit.
	// Only macOS can reactivate the workspace from the Dock. Elsewhere
	// closing the last window must release the worker and the MCP port.
	if runtime.GOOS == "darwin" {
		app.OnWindowAllClosed(func() {})
		app.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				if w := activeWindow(); w != nil {
					if value, ok := workspaces.Load(w); ok {
						s := value.(*nativeWorkspace)
						w.Update(func() {
							if s.state.Peek().DocType == "home" {
								s.showHome()
							} else if s.state.Peek().DocID != "" {
								w.Show()
							}
						})
					}
					return
				}
				openWindow(svc, "")
			}
		})
	}

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// SetGBViews synchronizes the desktop preference with native commands, new
// sheets and MCP. It does not open, modify, or rebuild a document.
func (s *Solid) SetGBViews(enabled bool) {
	s.mu.Lock()
	if s.ws.gbViews == enabled {
		s.mu.Unlock()
		return
	}
	s.ws.gbViews = enabled
	side, _ := cad.StandardPlane(s.ws.sidePlane())
	s.mu.Unlock()

	appReg.mu.Lock()
	menu := appReg.menu
	appReg.mu.Unlock()
	if menu != nil {
		label := strings.TrimSuffix(side.Label, "基准面")
		menu.ItemByID("view.left").SetVisible(!enabled)
		setMenuLabel(menu.ItemByID("view.side"), label, "")
		setMenuLabel(menu.ItemByID("sketch.side"), "新建草图（"+label+"）", "")
	}
}

// Keep the platform's standard window actions. Ctrl+Tab is handled by
// the canvas so releasing Ctrl can commit just one switch.
func documentWindowMenu() *mygo.MenuItem {
	browse := &mygo.MenuItem{Label: "浏览打开的文档… (Ctrl+Tab)", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "browseDocuments") }}
	if runtime.GOOS == "darwin" {
		return &mygo.MenuItem{Role: mygo.RoleWindowMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleMinimize}, {Role: mygo.RoleZoom}, mygo.Separator(), browse, mygo.Separator(), {Role: mygo.RoleFront},
		}}
	}
	return &mygo.MenuItem{Label: "窗口", Submenu: []*mygo.MenuItem{
		browse, mygo.Separator(), {Role: mygo.RoleMinimize}, {Role: mygo.RoleClose},
	}}
}

func buildAppMenu(svc *Solid) *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{Label: "主页…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "home") }},
			{Label: "新建…", Accelerator: "CmdOrCtrl+N", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "new") }},
			{Label: "新建零件", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "new:part") }},
			{Label: "新建装配体", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "new:assembly") }},
			{Label: "新建工程图", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "new:drawing") }},
			mygo.Separator(),
			{Label: "打开…", Accelerator: "CmdOrCtrl+O", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "open") }},
			{Label: "恢复文档…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "recover") }},
			{Label: "保存", Accelerator: "CmdOrCtrl+S", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "save") }},
			{Label: "另存为…", Accelerator: "CmdOrCtrl+Shift+S", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "saveAs") }},
			mygo.Separator(),
			{Label: "导出精确 STEP…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "export:step-exact") }},
			{Label: "导出精确 IGES…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "export:iges") }},
			{Label: "导出 FreeCAD 零件…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "export:fcstd") }},
			{Label: "导出 Autodesk Fusion（需加载项）…", Disabled: runtime.GOOS == "linux", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "export:f3d") }},
			{Label: "导出 SOLIDWORKS 文件（实验性）…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "export:solidworks") }},
			{Label: "导出网格 STEP…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "exportStep") }},
			{Label: "导出 STL…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "exportStl") }},
			{Label: "导出 3MF…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "export3mf") }},
			{Label: "导出 OBJ…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "exportObj") }},
			{Label: "导出草图 DXF…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "exportDxf") }},
			{Label: "导出工程图 PDF…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "drw:exportPdf") }},
			{Label: "导出全部图纸 PDF…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "drw:exportBook") }},
			{Label: "导出工程图 SVG…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "drw:exportSvg") }},
			{Label: "导出工程图 DXF…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "drw:exportDxf") }},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Label: "编辑", Submenu: []*mygo.MenuItem{
			{ID: "edit.undo", Label: "撤销", Accelerator: "CmdOrCtrl+Z", Disabled: true, Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "undo") }},
			{ID: "edit.redo", Label: "重做", Accelerator: "CmdOrCtrl+Shift+Z", Disabled: true, Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "redo") }},
			mygo.Separator(),
			{Label: "重建模型", Accelerator: "CmdOrCtrl+B", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "rebuild") }},
			{Label: "强制重建", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "forceRebuild") }},
			{ID: "edit.repairReference", Label: "修复拓扑引用…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "repairReference") }},
			{ID: "edit.requireExact", Label: "开启严格精确重建", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "requireExact") }},
			mygo.Separator(),
			{Role: mygo.RoleCut},
			{Role: mygo.RoleCopy},
			{Role: mygo.RolePaste},
		}},
		{Label: "视图", Submenu: []*mygo.MenuItem{
			{Label: "前视", Accelerator: "CmdOrCtrl+1", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:front") }},
			{Label: "后视", Accelerator: "CmdOrCtrl+2", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:back") }},
			{ID: "view.left", Label: "左视", Accelerator: "CmdOrCtrl+3", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:left") }},
			{ID: "view.side", Label: "右视", Accelerator: "CmdOrCtrl+4", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:side") }},
			{Label: "上视", Accelerator: "CmdOrCtrl+5", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:top") }},
			{Label: "下视", Accelerator: "CmdOrCtrl+6", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:bottom") }},
			{Label: "等轴测", Accelerator: "CmdOrCtrl+7", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:iso") }},
			{Label: "正视于", Accelerator: "CmdOrCtrl+8", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:normalTo") }},
			mygo.Separator(),
			{Label: "适合窗口", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:fit") }},
			{Label: "剖面视图", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:section") }},
			mygo.Separator(),
			{Label: "设计树区域 (F9)", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:tree") }},
			{Label: "工具栏 (F10)", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:toolbars") }},
			{Label: "全屏视图 (F11)", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "view:fullscreen") }},
			mygo.Separator(),
			{ID: "style.shadedEdges", Type: mygo.MenuItemRadio, Checked: true, Label: "带边线上色", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:shadedEdges") }},
			{ID: "style.shaded", Type: mygo.MenuItemRadio, Label: "上色", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:shaded") }},
			{ID: "style.hlv", Type: mygo.MenuItemRadio, Label: "消除隐藏线", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:hlv") }},
			{ID: "style.hidden", Type: mygo.MenuItemRadio, Label: "隐藏线可见", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:hidden") }},
			{ID: "style.wire", Type: mygo.MenuItemRadio, Label: "线架图", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "style:wire") }},
		}},
		{Label: "草图", Submenu: []*mygo.MenuItem{
			{Label: "草图绘制", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:new") }},
			{Label: "新建草图（前视）", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:Front") }},
			{Label: "新建草图（上视）", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:Top") }},
			{ID: "sketch.side", Label: "新建草图（右视）", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:Side") }},
			mygo.Separator(),
			{Label: "完成草图", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:finish") }},
			{Label: "放弃草图修改", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "sketch:cancel") }},
		}},
		{Label: "插入", Submenu: []*mygo.MenuItem{
			{Label: "凸台/基体", Submenu: []*mygo.MenuItem{
				{Label: "拉伸凸台/基体", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:extrude") }},
				{Label: "旋转凸台/基体", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:revolve") }},
				{Label: "扫描凸台/基体", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:sweep") }},
				{Label: "放样凸台/基体", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:loft") }},
			}},
			{Label: "切除", Submenu: []*mygo.MenuItem{
				{Label: "拉伸切除", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:extrudeCut") }},
				{Label: "旋转切除", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:revolveCut") }},
				{Label: "异型孔向导", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:hole") }},
			}},
			{Label: "特征", Submenu: []*mygo.MenuItem{
				{Label: "圆角", Accelerator: "CmdOrCtrl+Alt+F", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:fillet") }},
				{Label: "倒角", Accelerator: "CmdOrCtrl+Alt+C", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:chamfer") }},
				{Label: "抽壳", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:shell") }},
				{Label: "拔模", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:draft") }},
				{Label: "筋", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:rib") }},
				{Label: "组合", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:combine") }},
				{Label: "缩放", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:scale") }},
			}},
			{Label: "阵列/镜像", Submenu: []*mygo.MenuItem{
				{Label: "线性阵列", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:pattern") }},
				{Label: "圆周阵列", Accelerator: "CmdOrCtrl+Alt+R", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:circular") }},
				{Label: "镜像", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "feature:mirror") }},
			}},
			{Label: "参考几何体", Submenu: []*mygo.MenuItem{
				{Label: "基准面", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "ref:plane") }},
				{Label: "基准轴", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "ref:axis") }},
			}},
		}},
		{Label: "工具", Submenu: []*mygo.MenuItem{
			{Label: "测量", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "evaluate:measure") }},
			{Label: "质量属性", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "evaluate:mass") }},
			mygo.Separator(),
			{Label: "设置…", Accelerator: "CmdOrCtrl+,", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "app:settings") }},
		}},
		documentWindowMenu(),
		{Label: "帮助", Submenu: []*mygo.MenuItem{
			{Label: "快捷键参考", Click: func(_ *mygo.MenuItem, w *mygo.Window) { run(w, "help:shortcuts") }},
			{Label: "关于 openSolid", Click: func(_ *mygo.MenuItem, w *mygo.Window) {
				mygo.Dialog.Message(mygo.MessageOptions{
					Parent:  w,
					Type:    mygo.MessageInfo,
					Title:   tr("关于 openSolid"),
					Message: "openSolid",
					Detail:  tr("跨平台参数化 CAD 原型 · Go + mygo · 内核 openSolid/cad"),
				})
			}},
		}},
	})
}

func defaultWindowOptions(title string) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:           title,
		Width:           1440,
		Height:          840,
		MinWidth:        1020,
		MinHeight:       640,
		BackgroundColor: "#f4f5f7",
		URL:             "/",
		StateKey:        "main",
	}
}

// WebView2 queues DevTools evaluations while its controller is being
// created. Do not enqueue runtime probes alongside the first navigation:
// they can address the temporary about:blank execution context instead.
var openingPages sync.Map // *mygo.Window -> time.Time

func observeInitialPage(w *mygo.Window) {
	openingPages.Store(w, time.Now())
	page := canvasPage(w)
	retried := false // all navigation callbacks run on the main thread
	retry := func() {
		if _, loading := openingPages.Load(w); !loading || retried || w.IsDestroyed() {
			return
		}
		retried = true
		// The first document never loaded. Re-enter only our own app
		// route and leave the Go workspace and its MCP session intact.
		if err := page.LoadURL(workspaceCanvasURL()); err != nil {
			log.Printf("openSolid: loading startup page: %v", err)
		}
	}
	page.OnDidFailLoad(func(err *mygo.LoadError) {
		log.Printf("openSolid: page load failed (code %d)", err.Code)
		retry()
	})
	page.OnRenderProcessGone(func(reason string) {
		log.Printf("openSolid: renderer %s", reason)
		if reason == "crashed" {
			retry()
		}
	})
	page.OnDidFinishLoad(func() { openingPages.Delete(w) })
	w.OnClosed(func() { openingPages.Delete(w) })
}

func openWindow(svc *Solid, initialCommand string) *mygo.Window {
	snap := svc.State()
	title := windowTitle(snap)
	w := newWorkspaceWindow(platformWindowOptions(title), snap)
	configurePlatformWindow(w)
	if runtime.GOOS == "windows" {
		observeInitialPage(w)
	}
	w.SetDocumentEdited(snap.Dirty)
	if snap.Path != "" {
		w.SetRepresentedFile(snap.Path)
	}

	appReg.mu.Lock()
	appReg.windows = append(appReg.windows, w)
	appReg.mu.Unlock()

	w.OnClose(func(e *mygo.CloseEvent) {
		if forceQuit.Load() || !svc.IsDirty() {
			return
		}
		e.PreventDefault()
		go func() {
			if svc.confirmDiscardWithParent(w) {
				w.Destroy()
			}
		}()
	})

	w.OnClosed(func() {
		appReg.mu.Lock()
		defer appReg.mu.Unlock()
		kept := appReg.windows[:0]
		for _, item := range appReg.windows {
			if item != w {
				kept = append(kept, item)
			}
		}
		appReg.windows = kept
	})

	if initialCommand != "" {
		_ = Command.EmitPage(canvasPage(w), initialCommand)
	}
	return w
}

func activeWindow() *mygo.Window {
	if w := mygo.FocusedWindow(); w != nil {
		return w
	}
	appReg.mu.Lock()
	defer appReg.mu.Unlock()
	for _, w := range appReg.windows {
		if w != nil && !w.IsDestroyed() {
			return w
		}
	}
	return nil
}

func windowTitle(snap Snapshot) string {
	if snap.DocType == "home" {
		return "openSolid"
	}
	name := snap.Title
	if name == "" {
		name = "*零件"
	}
	return "openSolid — " + name
}

func syncUI(snap Snapshot, emitChanged bool) {
	appReg.mu.Lock()
	menu := appReg.menu
	wins := append([]*mygo.Window(nil), appReg.windows...)
	appReg.mu.Unlock()

	if menu != nil {
		partReady := snap.DocType == "part" && snap.Sketch == nil && snap.Sketch3D == nil
		if it := menu.ItemByID("edit.repairReference"); it != nil {
			it.SetEnabled(partReady)
		}
		if it := menu.ItemByID("edit.requireExact"); it != nil {
			required := snap.Kernel != nil && snap.Kernel.Required
			it.SetEnabled(partReady && (snap.ExactAvailable || required))
			if required {
				setMenuLabel(it, "关闭严格精确重建", "")
			} else {
				setMenuLabel(it, "开启严格精确重建", "")
			}
		}
		if it := menu.ItemByID("edit.undo"); it != nil {
			it.SetEnabled(snap.CanUndo)
			setMenuLabel(it, "撤销", snap.UndoLabel)
		}
		if it := menu.ItemByID("edit.redo"); it != nil {
			it.SetEnabled(snap.CanRedo)
			setMenuLabel(it, "重做", snap.RedoLabel)
		}
	}

	title := windowTitle(snap)
	for _, w := range wins {
		if w == nil || w.IsDestroyed() {
			continue
		}
		w.SetTitle(title)
		w.SetDocumentEdited(snap.Dirty)
		w.SetRepresentedFile(snap.Path)
		if emitChanged {
			_ = Changed.EmitPage(canvasPage(w), snap.Revision)
		}
	}
}

func run(w *mygo.Window, command string) {
	if w == nil {
		w = activeWindow()
	}
	if w == nil {
		if appReg.svc != nil {
			openWindow(appReg.svc, command)
		}
		return
	}
	if value, ok := workspaces.Load(w); ok {
		s := value.(*nativeWorkspace)
		switch command {
		case "view:fullscreen", "view:tree", "view:toolbars", "app:settings", "newDialog", "home", "new", "open", "recover":
			w.Update(func() { s.run(command) })
			return
		}
		if strings.HasPrefix(command, "new:") {
			w.Update(func() { s.run(command) })
			return
		}
	}
	_ = Command.EmitPage(canvasPage(w), command)
}

func platformName() string { return runtime.GOOS }
