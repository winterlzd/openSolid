# openSolid Desktop

跨平台（macOS / Windows / Linux）原生桌面参数化 CAD 原型，支持 **零件（`.osd`）、3D 装配体（`.osa`）与 2D 工程图（`.osdrw`）** 多文档工作区。应用使用 **Go + mygo (`v0.11.0`)** 作为原生窗口、菜单、文件对话框与 IPC 服务层，**TypeScript (`^7`) + Three.js (`^0.180.0`)** 构建工作区、草图交互、3D 零件/装配视口与 2D 工程图画布，并由自研 Go 混合几何内核 (`internal/cad`) 提供建模、2D/3D 约束求解、HLR 消隐投影、评估与多格式导出。

> 仓库根目录保留原有的 macOS SwiftUI + Metal + OCCT 7.9.3 原生应用；`desktop/` 为独立的 Go + TypeScript + Three.js 跨平台桌面客户端（当前版本 `0.6.0`）。

## 目录结构

```text
desktop/
├── main.go                  # mygo 窗口启动、原生菜单、Dirty 状态、快捷键绑定与默认本地 MCP 生命周期
├── service.go               # Solid Go RPC 服务（零件建模/评估/导出、文件与对话框操作）
├── service_workspace.go     # 多文档工作区管理（.osd/.osa/.osdrw 标签页、独立撤销栈、关联刷新）
├── service_assembly.go      # 装配体 RPC 服务（插件、配合预览/求解、软拖动、阵列、爆炸、干涉、质量、剖面、导出）
├── service_drawing.go       # 工程图 RPC 服务（多图纸、视图、BOM、序号、中心符号线、尺寸/注释、PDF/SVG/DXF 导出）
├── mcp_server.go            # 本地 MCP Server 装配（默认 127.0.0.1:1206、11 个高杠杆工具、3 资源、1 提示词）
├── mcp_modeling.go          # 无草图 3D 基本体、内联轮廓/拓扑过滤特征与 build_part 原子批处理执行器
├── mcp_tools.go             # MCP 工作区、几何检查、特征管理、参考几何、草图、导出、装配体与工程图工具
├── mcp_test.go              # MCP HTTP E2E、端口释放、无草图建模与零网格泄漏回归测试
├── MCP.md                   # 本地 MCP 协议接入指南、客户端配置、工具参考与持续维护规范
├── service_test.go          # Go 零件服务层单测
├── service_multi_test.go    # 多文档工作区、装配体与工程图集成单测
├── e2e_bridge_test.go       # TestE2EServe HTTP/RPC 桥接（供无头浏览器端到端验证）
├── go.mod / go.sum          # Go 模块依赖（含 mygo v0.11.0）
├── package.json             # 前端依赖与脚本（vite ^8, three ^0.180.0, typescript ^7）
├── mygo.config.ts           # mygo 构建与原生应用配置
├── vite.config.ts           # Vite 构建配置
├── tsconfig.json            # TypeScript 配置
├── index.html               # 桌面端页面入口
├── resources/               # 应用图标等资源
├── internal/mcp/            # 纯 Go 标准库 MCP Streamable HTTP + JSON-RPC 2.0 传输层（无外部依赖）
│   ├── types.go             # JSON-RPC 2.0 与 MCP 协议类型、结果构造器
│   ├── security.go          # 回环地址强制校验与 Host/Origin DNS Rebinding 防护
│   ├── session.go           # Mcp-Session-Id 会话管理与 SSE 通知广播
│   ├── server.go            # /mcp、/health、Legacy /sse+/message 处理与优雅停机释放端口
│   └── server_test.go       # MCP 协议、并发、安全与端口释放单测
├── internal/cad/            # Go 几何内核、特征、约束求解、装配体、工程图与导出
│   ├── vec.go               # 向量与几何基础数学
│   ├── mesh.go              # 网格数据结构与拓扑辅助
│   ├── triangulate.go       # 多边形 / 带孔轮廓三角剖分
│   ├── csg.go               # 基础 CSG 与网格布尔辅助
│   ├── boolean.go           # 水密协同细化（co-refinement）布尔运算
│   ├── topo.go              # TopoID 持久拓扑标识与面/边分组（FaceGroup / EdgeGroup）
│   ├── refgeom.go           # 参考基准面（RefPlane）与参考轴（RefAxis）构建及 TopoID 解析
│   ├── sketch.go            # 草图轮廓、实体解析与法向/支撑坐标
│   ├── sketch_ops.go        # 草图修剪（PowerTrim）、延伸、等距、转换、镜像、阵列、圆角/倒角
│   ├── text.go              # 草图文字（EntityText）闭合字形轮廓环（textGlyphLoops）
│   ├── constraints.go       # 2D 约束与尺寸求解（QR 秩分析 + Levenberg-Marquardt + 软拖动）
│   ├── build.go             # 特征重建管线（拉伸、旋转、扫描、线性/圆周/镜像阵列、回退）
│   ├── shell.go             # 抽壳（支持内凹、外偏置、多面开放）
│   ├── loft.go              # 放样特征与平滑侧壁生成
│   ├── hole.go              # 异型孔向导（ISO / ANSI 标准、通孔/沉头/锥孔/螺纹底孔）
│   ├── detail.go            # 实体圆角 / 倒角（TopoID EdgeRef 与 StructuralEdges）
│   ├── features_ext.go      # 筋（Rib）、拔模（Draft）、组合（Combine）
│   ├── evaluate.go          # 测量、质量属性、几何检查、剖面切片（SectionSlice）
│   ├── export.go            # 零件导出 STL、STEP AP214、3MF、OBJ 与草图 DXF
│   ├── document.go          # .osd JSON 文档序列化（兼容读取 v1–v5，普通零件仍写 v3）
│   ├── assembly.go          # .osa 装配体文档模型、零部件解析、线性/圆周阵列、爆炸位姿与内置预设件
│   ├── assembly_solver.go   # SE(3) 刚体配合求解器（10 类配合、LM 迭代、QR 自由度分析与软拖动）
│   ├── assembly_eval.go     # 装配体干涉检查（含同轴柱面弦差过滤）、质量属性、剖面与多实体导出
│   ├── drawing.go           # .osdrw 工程图文档模型、图纸规格（A4–A0）、标题栏、标准三视图、BOM 与自动序号
│   ├── drawing_hlr.go       # 纯 Go 2D HLR/HLV 消隐与轮廓线投影、剖面线生成与局部视图裁剪
│   ├── drawing_export.go    # 完整工程图纸 SVG 与 ASCII DXF 导出
│   └── *_test.go            # 内核单测（constraints, detail, features, geometry, k1, k2, assembly, drawing）
└── src/                     # 前端工作区、草图交互、3D 视口、工程图画布与 IPC 绑定
    ├── main.ts              # 前端总控、多文档命令调度、撤销/重做、快捷键与生命周期
    ├── doc.ts               # 前端文档模型、视图状态与类型定义
    ├── sketch.ts            # 2D 草图画法、吸附、选择、就地尺寸与拖动
    ├── viewport.ts          # Three.js 零件视口、相机导航、框选、高亮、剖面与参考基准显示
    ├── viewport_assembly.ts # Three.js 装配体视口层（多件渲染、面/边/轴拾取、软拖动、爆炸三重轴、干涉高亮）
    ├── drawing_canvas.ts    # 2D SVG/Canvas 工程图纸渲染、视图拖拽、剖切线/局部圆、尺寸与标注交互
    ├── ui.ts                # CommandManager、5 标签管理器、Display Pane、任务窗格、弹出菜单
    ├── ui_tabs.ts           # 多文档顶部标签栏与 SolidWorks 风格新建文档弹窗（零件 / 装配体 / 工程图）
    ├── ui_assembly.ts       # 装配体特征树、快捷配合浮动栏与配合/插件/移动旋转/阵列/爆炸/干涉/质量属性面板
    ├── ui_drawing.ts        # 工程图特征树、图纸标签栏、视图调色板（Task Pane）与视图/BOM/标注属性面板
    ├── mygo.ts              # mygo generate 生成的 TypeScript RPC 绑定
    └── style.css            # SolidWorks 风格桌面工作区样式
```

## 快速开始与验证

### 开发与构建命令

本机仅构建与打包 macOS。Windows 和 Linux 的编译、交叉编译和打包只在 [GitHub Actions](../.github/workflows/desktop.yml) 执行。

在 `desktop/` 目录下执行：

```bash
# 运行全部 Go 内核与服务测试
go test ./...

# TypeScript 类型检查 / 前端产物构建
bun run typecheck
bun run build:web        # 输出到 desktop/dist/

# 完整构建与测试（见 package.json scripts: dev / build / generate / test）
bun run generate         # 同步 Go RPC 到 src/mygo.ts（mygo generate）
bun run dev              # mygo 原生桌面开发模式
bun run build            # 打包桌面应用（mygo build）
```

### 支撑与配合修复

- 草图在历史中第一次使用时解析支撑。原面消失、分裂或不再平面时，保留原坐标系，标出失效草图，跳过依赖特征。在特征树右键草图，选「编辑草图平面」，选标准基准面、自建基准面或有效实体面。只有试算通过才提交一次撤销。早期未带拓扑标识的坐标平面保持原位。
- 装配体树内失效配合会标红并退出求解。右键「自动修复引用」只接受原组件上唯一符合几何条件的参考。也可编辑配合，点参考旁的 ↻ 再拾取。压缩和回退不删除原参考。
- 当前生效的特征或配合失败、工程图视图或尺寸失效时，相关模型或图纸停止导出。写入失败保留目标文件。拓扑身份仍依赖各特征的面标签，任意布尔分裂、复杂曲面和拓扑重命名不保证自动恢复。

- 指定拓扑标识的圆角、倒角、拔模和抽壳要求唯一的有效来源。按选择的面只对所属实体抽壳。明确的边面失效、分裂或类型改变须手动重选。旧的纯坐标选择继续按几何匹配。已有配合的拓扑标识仍存在但变成多个候选、分裂或类型变化时，自动修复会拒绝改绑。
- 新建及编辑零件特征先在副本中重建。编辑破坏后续特征时，撤销和重做栈、活动草图及关联图纸不变。仅保护当前重建范围，回退栏之后的特征需移回末尾才能重新检验。

### 精确交换与图纸交付

使用「文件 → 打开」导入 STEP/STP、IGES/IGS 闭合实体。源文件保持独立，保存新零件会把 OCCT B-Rep 和带校验的显示缓存写入 `.osd`，允许离线查看和追加特征。「评估 → 精确几何」可查看实际 B-Rep 的体积、面积与拓扑数量。普通编辑、实时视口、装配和质量属性仍使用 Go 网格内核。

「导出精确 STEP」与「导出精确 IGES」使用独立的 OCCT 7.9.3 进程，按历史重建，校验形状，写入后重新导入并比较实体数量与体积。交换组件复用 [Geometry](../Geometry) 源码。只支持可精确表达的零件历史，包括闭合线弧轮廓、圆形内孔、独立椭圆、常用拉伸与旋转、部分孔向导及切除阵列。独立追加实体、带钻尖的盲孔、复杂终止条件、薄壁、拔模、样条、文字、实体圆角等超出当前范围时会拒绝精确导出。已有「网格 STEP」保留用于网格零件和装配。最多导入 128 MiB 的单个文件，当前将同一文件中的实体作为一个导入基体处理，不恢复装配树或原始参数特征。

工程图的「导出 PDF」输出活动图纸，「全部图纸 PDF」按文档顺序保留每页纸型和方向。中文使用 STSong-Light 字体引用和 Unicode 映射，阅读器需要可用的中文字体。视图消隐基于显示网格。

macOS 开发时设置 `OPEN_SOLID_GEOMETRY_BUILD_DIR` 指向已有的 7.9.3 构建目录（包含 `install` 和 `source/OCCT-7_9_3`）。`bun run build:occt` 编译辅助进程并暂存同平台动态库和许可，`bun run build` 在检测到缓存时也会执行此步骤。本机不自动下载 OCCT。未安装组件时可继续使用普通建模、文档和网格导出。要在开发或测试进程使用本机已暂存的组件，可运行

```bash
export OPEN_SOLID_OCCT_WORKER="$PWD/resources/darwin-arm64/occt/opensolid-occt"
go test -race ./...
```

CI 分平台缓存已校验的 OCCT 7.9.3 依赖，每次构建工作进程并执行交换回归。设置了组件路径但组件无效会使交换测试失败。未设置且无打包组件时相关集成测试会显式跳过。

直纹拉伸面的面积沿 B-Rep 参数域边界做自适应积分，保留裁剪范围。回归覆盖两种轴序及偏心率较高的旋转椭圆柱、半椭圆柱、双向凸台、槽口、任意草图轴旋转、沉孔及孔阵列。数值容差和样本见 [交换回归](internal/exchange/analytic_test.go)。

### 打包后的原生窗口检查

在已打包、具备图形桌面的对应系统测试，Windows 和 Linux 只由 GitHub Actions 执行。测试进程从独立目录启动，使用临时回环端口，清除开发组件路径，检查原生 WebGL 2 视口修订号、树节点、圆柱尺寸修改、精确 STEP 往返、撤销与退出释放端口。此项不覆盖人工鼠标交互、系统文件选择器或安装程序向导。

```bash
OPEN_SOLID_TEST_PACKAGED=1 go test -count=1 -timeout 240s -v -run '^TestPackagedDesktopSmoke$' .
```

### 本地 MCP 服务（AI Agent 实时无草图建模）

openSolid Desktop 启动时默认在 `http://127.0.0.1:1206/mcp` 开启标准 **MCP Streamable HTTP** 本地服务（健康检查 `http://127.0.0.1:1206/health`），退出应用时自动优雅关闭并立即释放 `1206` 端口。外部 AI Agent 可直接通过 **11 个精简高杠杆工具**进行**无草图（Sketchless）参数化 3D 建模**与原子批处理（`build_part`），变更实时刷新至当前打开的桌面视口。

- 环境变量：`OPEN_SOLID_MCP_ADDR`（覆盖回环监听地址，默认 `127.0.0.1:1206`）、`OPEN_SOLID_MCP_DISABLED=1`（禁用 MCP 服务）。
- 客户端接入配置（Antigravity / Cursor / Claude Code / `curl`）、完整工具/资源参考及维护规范详见 [MCP.md](MCP.md)。

### 无头浏览器 E2E 桥接服务（`TestE2EServe`）

无需图形环境即可启动 HTTP + `POST /rpc/Solid.<Method>` 桥接，配合 Playwright 等浏览器测试已构建的前端产物：

```bash
bun run build:web
OPEN_SOLID_E2E_PORT=0 go test -v -run TestE2EServe
```

- 服务启动后会在标准输出打印 `E2E_LISTEN=http://127.0.0.1:<port>`。
- 可选环境变量 `OPEN_SOLID_E2E_DIST` 指定静态资源目录（默认 `dist`），`OPEN_SOLID_E2E_PORT` 指定监听端口（`0` 表示自动分配空闲端口）。

## 已实现能力

| 模块 | 当前已实现范围 |
|---|---|
| 多零件 / 多文档工作区 | 支持 `.osd`（零件）、`.osa`（装配体）、`.osdrw`（工程图）三类文档多标签切换、独立撤销/重做栈与脏状态提示；提供 SolidWorks 风格新建文档弹窗（`Ctrl/Cmd+N` / `Ctrl+Tab`）、多实体可见性控制，以及 `Part -> Assembly -> Drawing` 关联实时刷新。 |
| 文档与持久引用 | `.osd` 零件 JSON 兼容 v1–v5，导入基体使用 v4，配置使用 v5，`.osa` 装配体与 `.osdrw` 工程图 JSON 持久化；支持基准面、实体平面及参考基准面支撑；`TopoID` 跨重建面/边标识；特征树历史回退（`RollbackTo`）。 |
| 零件配置 | 配置创建、切换、重命名、删除，变量与方程、特征压缩、局部参数和驱动尺寸、CSV 设计表及试算回滚 |
| 2D 草图与约束 | 直线/中心线/中点线、多种矩形、圆/三点圆、圆心/三点/相切圆弧、槽口、正多边形、椭圆、样条、点、草图文字（闭合轮廓环）；智能尺寸、QR 秩分析 + LM + 软拖动约束求解；强力修剪（`PowerTrim`）、延伸、等距、转换实体、镜像、圆角/倒角、线性/圆周草图阵列。 |
| 3D 特征建模 | 拉伸凸台/切除（单向/双向/中面/薄壁/指定终止条件/合并）、旋转凸台/切除（单向/双向/薄壁）；异型孔向导（ISO `M2..M20`、ANSI `#6..1/2"`，支持直孔/柱形沉头/锥形沉头/螺纹底孔）；圆角/倒角（支持凸/凹/曲边及 `TopoID` 引用）；抽壳（多面移除/向外/内凹）；扫描、放样（平滑侧壁）；筋（`Rib`）、拔模（`Draft`）、组合（`Combine`）；线性/圆周/镜像特征阵列；参考基准面与参考轴。 |
| 3D 装配体（`.osa`） | 零部件插入（已打开零件 / `.osd` 文件 / 内置参数预设件：带孔底板、圆柱轴、套筒、L 型支架、方块）；SE(3) 刚体配合求解器（10 类标准/高级配合：重合、同轴心含锁定旋转、平行、垂直、相切、距离、角度、锁定、宽度、对称，支持 `PreviewMate` 实时预览与 `Tab` 对齐翻转）；`Ctrl/Cmd+点击` 快捷配合浮动栏；QR 自由度分析（`(f)`/`(-)`/`(+)`/`(!)`）；配合约束下实时软拖动与移动/旋转零部件；线性/圆周零部件阵列；爆炸视图（多步骤 + 3D 三重轴拖动 + 滑块与动画展开/解除）；干涉检查（体交集高亮与同轴柱面弦差过滤）；装配体质量属性/剖面视图，以及多实体二进制 STL / 3MF / OBJ / STEP AP214 导出。 |
| 2D 工程图 / 装配图（`.osdrw`） | 多图纸管理（A4–A0 横/纵向、GB/ISO 图框与分区、GB/T 10609 可编辑标题栏、第一视角/第三视角投影规则）；视图调色板（Task Pane）；标准三视图、模型视图、投影视图、剖面视图（自动交替角度剖面线）、局部视图与爆炸等轴测视图；纯 Go 2D HLR/HLV 消隐与轮廓线投影；自动材料明细表（BOM）；自动与手动零件序号（Balloon）；自动/手动中心符号线；2D 智能尺寸与注释，以及完整图纸 SVG / ASCII DXF 导出。 |
| 评估与导出 | 零件测量（`MeasureItems`）、体积/表面积/质量/质心/惯性张量质量属性（`ComputeMassProperties`）、几何检查（`CheckGeometry`）、实时剖面切片（`SectionSlice`）；实体与装配体导出二进制 STL / 3MF / OBJ / STEP AP214（`ExportPath`），草图导出 2D ASCII DXF（`ExportSketchDXFPath`），工程图导出 SVG / ASCII DXF（`ExportDrawingPath`）。 |
| 本地 MCP 服务 | 启动默认监听 `127.0.0.1:1206`（Streamable HTTP `POST`/`GET`/`DELETE /mcp` + `/health` + Legacy `/sse`），支持 `2025-06-18`/`2025-03-26`/`2024-11-05` 协商、`Mcp-Session-Id` 与本机 `Host`/`Origin` 防护；提供 11 个精简工具、3 个只读资源与 1 个提示词，支持无草图 3D 基本体、内联轮廓/贴面特征与单次调用原子批处理（`build_part`），实时同步 GUI 视口，退出应用即时释放 1206 端口，且严格禁止输出原始网格顶点数组。 |
| 工作区与状态同步 | 前后端统一走 Go 服务按标签页隔离的撤销/重做栈；新建/打开/保存/另存为及关闭前脏状态确认；Display Pane（显示/隐藏/线框/透明度）、Rollback Bar、5 个左侧管理器标签页、右侧任务窗格（含工程图视图调色板）与右下角单位切换。 |

## 重建与父子关系

- 在特征树右键草图、特征、基准轴或基准面，打开「父子关系…」查看直接父项、全部下游引用和错误，可沿引用跳转。双基准面交线及指定拓扑边的基准轴跟随源几何变化，保存为 v5。无引用的手动两点轴保持固定。
- 删除有下游引用的节点、压缩有未压缩子特征的父特征时，先列出影响范围。确认后一次提交和撤销。删除作用于全部零件配置。解除父特征压缩后可按需分别恢复子特征。重排会检查通过草图和基准几何形成的间接依赖。无明确目标的切除和合并通过试算检测，图中只列出显式引用。
- 增量重建按顺序核对特征、依赖的草图、参考几何和导入实体，复用未变前缀的中间结果。首个差异之后重新计算。每个结果的中间缓存按约 32 MiB 预算取舍，回退时可从更早的可用节点重建。强制重建跳过缓存。此优化只针对 Go 零件历史，不会缓存 OCCT 精确导出。

## 零件配置与方程

打开 [带孔板样件](testdata/r3/plate-family.osd)，在左侧配置管理器切换标准板、加厚板、轻型板。外形均为 80 × 60 mm，三组厚度和孔径依次为 12/20、24/24、6/30 mm。精确体积应为 `(4800 − π × 孔径² / 4) × 厚度`。使用「编辑配置与方程」输入变量或普通数值，使用「编辑或导入」预览并应用[配套 CSV](testdata/r3/plate-family.csv)。

- 配置共享特征树、图元和关系。独立记录特征压缩状态、可配置参数和草图驱动尺寸。当前覆盖定深拉伸、旋转角、薄壁厚度、自定义孔、阵列数量和间距、圆角、倒角、缩放、抽壳和筋等有效字段。标准孔的表列尺寸、终止面和任意草图点坐标尚不能写入方程。
- 标量表达式支持中文变量、括号、四则运算、乘方、`pi`、`sqrt`、`abs`、`min`、`max`、`sin`、`cos`、`tan`。长度单位 `mm`、`cm`、`m`、`in` 换算为毫米，角度按度解释。暂不进行量纲分析。方程驱动的值须在配置中改成数值后才能直接修改。
- 创建或切换前先退出草图并结束回退。配置操作在副本中求解并重建，失败或文档已变化时保留原模型。普通数值编辑只更新活动配置。切换会重建当前关联的装配体和工程图。
- CSV 为 UTF-8，最多 4 MiB、128 个配置。导入会替换整张表并一次撤销，所有行均通过试算才提交。列定义见 [MCP 文档](MCP.md)。文件只包含配置数据，不包含实体模型。

## 草图、工程图与文档恢复

### 转换实体引用

编辑草图时使用「转换实体引用」拾取边线或面，左侧列表可定位转换图元、重选源边或断开引用。投影点与曲线由原边驱动，允许与其他几何建立关系。断开后可独立编辑。投影使用首次消费该草图的特征之前的几何。重建失败会保留最近有效的投影并报告错误。退出草图若导致新特征错误，编辑会话保持打开，便于修复或取消。

- [样件](testdata/r4/converted-lip.osd) 是一块 48 × 32 × 12 mm 的板。第二张草图转换侧面后反向拉伸 2 mm 并合并，体积为 19584 mm³。将拉伸1的深度设为 28 mm 后应为 45696 mm³。
- 支持可识别的直线和圆弧、圆，斜投影可生成椭圆或椭圆弧。侧视整圆可投影为直径线。拒绝退化线、侧向退化圆弧和任意折线。来源为 Go 内核的逻辑边分类，尚无任意 B 样条投影或跨零件投影。转换面边界时如增减内环，须重新转换。新关联投影使用 v6 文档，旧的纯坐标投影无从恢复原边。

### 检查草图轮廓

可用[悬空端点样件](testdata/r4/loose-end.osd)复现两个端点和一条混合轮廓警告。在草图工具栏选择「检查草图」，也可右键树中的草图。面板显示普通拉伸可提取的区域数、内孔数和问题位置。单击问题可进入编辑并选中图元。悬空端点带草图局部坐标，检查还覆盖重复或重合、极短图元、交叉、分叉及开放与闭合轮廓混用。可以把辅助线切换为构造几何后再次检查。中心线不参与构面。

检查沿用 Go 的普通轮廓提取，曲线交叉按离散段判断。文字统计轮廓，未逐段诊断。达到分段、相交或报告条数上限会明示截断。存在可用区域时仍可能有警告，精确交换需另行通过 OCCT 检查。

### 检查尺寸关联

工程图写入 `.osdrw` v2，可读取 v1。点选同一视图的两个可识别顶点，或选择正对视图的可识别圆边，再放置尺寸文字。关联尺寸通过组件与相邻面的拓扑标识追踪几何。视图移动、比例调整和模型重建会更新投影与标注，文字偏移保持纸面毫米。图纸比例变化不会改变模型尺寸。

- **仅视图** 表示自由点、旧版标注或无法唯一识别的拾取。标注跟随视图移动和缩放，名义数值不随模型变化。旧版数据不会自动猜测模型引用。
- **引用失效** 表示已有引用丢失、发生歧义或无法投影。画布标红，当前图纸的 PDF/SVG/DXF 导出暂停。展开工程图树的「注解」，右键尺寸选择「重新关联尺寸…」，重新选取几何并放置文字。修复保留标注编号、公差和覆盖文本，支持撤销与重做。覆盖文本仍由用户维护。
- 当前未覆盖任意轮廓点、角度的模型关联、任意拓扑变化后的稳定命名，以及从图纸反向驱动模型。尺寸修复不处理装配配合或草图支撑。

[安装板样例](testdata/r1/plate.osdrw) 内嵌 80 × 60 × 12 mm 零件，主视图孔径为 Ø20 mm，侧视图板厚为 12 mm。[引用失效样例](testdata/r1/missing-hole.osdrw) 人为断开了孔径引用，可重新选择主视图圆边修复。执行 `go test -run TestR1PortableDrawingSamples .` 可验证两个样例及其导出状态。

### 恢复未保存的工作

桌面程序每分钟为有未保存修改的标签写入本地恢复副本，正在拖动草图或装配组件的标签跳过本轮。成功保存或关闭标签时清理该标签的自动副本。原路径再次保存时，按路径保留一份上次保存的文档快照。打开「文件 → 恢复文档…」选择副本，恢复结果会作为未保存的独立文档打开。恢复数据位于系统用户配置目录下的 `openSolid/Recovery`。首次定时写入前和两次写入之间的修改仍可能丢失。

零件、装配体、工程图保存和工程图 PDF/SVG/DXF 导出都先写同目录临时文件，刷新并关闭后再替换目标文件。文件替换的原子性取决于操作系统和文件系统。跨会话解析源文档使用文件路径或内嵌副本，移动源文件后仍需核对来源。

## SolidWorks 风格快捷键与视口交互

### 视口导航与选择

- **鼠标/触控板**：中键（`MMB`，非草图模式下亦支持 `Alt + 左键`）旋转、`Ctrl/Cmd + MMB` 平移、`Shift + MMB` 缩放、`Alt + MMB` 滚转；双击中键执行整屏适应；滚轮以光标为中心缩放；支持触控板双指平移与捏合缩放。
- **框选与装配体选择**：从左向右拖动为**窗选**（仅完全包含在框内的对象），从右向左拖动为**交叉选**（相交即选中）；装配体视口中按住 `Ctrl/Cmd + 左键` 依次点选两个不同零部件的几何实体可唤出快捷配合浮动栏。
- **右键交互**：鼠标笔势轮（Mouse Gesture Wheel）与上下文菜单（草图/特征/面/零部件/图纸视图右键操作）。

### 常用键盘快捷键

| 快捷键 | 功能 |
|---|---|
| `Space` | 打开视图定向（View Orientation）弹出面板 |
| `S` | 在光标旁打开上下文快捷工具栏（Shortcut Bar） |
| `W` | 打开命令搜索（Command Search） |
| `D` | 将确认角（Confirmation Corner）移动到当前光标位置 |
| `F` | 整屏显示全图（Zoom to Fit） |
| `F2` | 重命名当前选中特征/草图节点 |
| `Ctrl/Cmd + 1..8` | 标准视图切换（前/后/左/右/上/下/等轴测/正视于） |
| `Ctrl/Cmd + B` | 增量重建 |
| `Ctrl + Q` | 强制重建，macOS 保留 `Cmd + Q` 退出 |
| `Ctrl/Cmd + Alt + F / C / R` | 快速启动圆角 / 倒角 / 圆周阵列 |
| `L / R / C / A / T` | 草图模式快速切换直线 / 矩形 / 圆 / 圆弧 / 剪裁实体；画直线时按 `A` 切换相切圆弧 |
| `Tab` | 装配体配合属性面板中实时翻转配合对齐方向（`aligned` / `antiAligned`） |
| `Ctrl + Tab` | 循环切换已打开的文档标签（`Ctrl + Shift + Tab` 反向切换） |
| `Esc / Enter / Delete` | 取消工具或退出预览 / 确认特征或参考基准面与弹窗 / 删除选中对象 |
| `Ctrl/Cmd + N` | 打开新建文档弹窗（选择新建零件 / 装配体 / 工程图） |
| `Ctrl/Cmd + O / S / Shift+S` | 打开 / 保存 / 另存为 |
| `Ctrl/Cmd + Z / Y / Shift+Z` | 撤销 / 重做（`Ctrl/Cmd + Y` 与 `Ctrl/Cmd + Shift+Z` 均支持重做） |

## 已知边界与当前限制

1. **混合几何内核而非完整 NURBS B-Rep 内核**：`internal/cad` 基于三角网格 + 解析面/拓扑标签（`FaceSurface`、`TopoID`）实现布尔运算与细节特征，适合轻量级零件与装配体建模原型，不等同于工业级精确 NURBS 曲面内核。
2. **原有网格 STEP 导出范围**：`WriteSTEP` / `WriteAssemblySTEP` 输出 AP214 文件时，仅在识别到圆柱面（`SurfaceCylinder`）时写入 `CYLINDRICAL_SURFACE`，其余面以平面（`PLANE`）或三角网格面片（faceted `ADVANCED_FACE`）回退导出，不是通用 NURBS B-Rep STEP 交换。
3. **草图曲线离散近似**：`internal/cad` 与草图轮廓中的椭圆、样条（`sampleSpline` 向心 Catmull-Rom 采样）在参与建模时采用离散折线逼近，而非精确 NURBS 曲线。
4. **未实现 / 禁用命令**：CommandManager 中 **参考点**（`ref:point`）、**参考坐标系**（`ref:csys`）、**DimXpert**（`dimxpert:size`、`dimxpert:auto`）与 **曲面**（`surface:extrude`、`surface:loft`、`surface:trim`）当前处于禁用占位状态（`disabled: true`）。
5. **装配体求解与功能边界**：网格混合内核下的配合约束仍以解析面/边组与网格几何为主，尚无子装配体柔性求解（Flexible Subassembly）、碰撞接触/运动仿真（Motion Simulation）、齿轮/凸轮等机械配合，亦不支持原生 SolidWorks `.sldprt` / `.sldasm` / `.slddrw` 二进制文件读写。
6. **2D 工程图导出与标注边界**：工程图纸支持基于网格边线的 2D HLR/HLV 投影及完整图纸 SVG / ASCII DXF 导出，支持单页及整册矢量 PDF 导出。未包含完整形位公差（GD&T）、表面粗糙度或焊接符号编辑器。

## MCP 适配维护约定

后续对 `desktop/internal/cad/` 或 `desktop/service*.go` 新增或变更建模特征、装配、工程图、评估、导出或工作区能力时，**必须同步适配** `desktop/mcp_*.go`（保持无草图调用路径与零原始网格顶点输出的 Token 效率约定），补充 `desktop/mcp_test.go` 回归测试并更新 [MCP.md](MCP.md)，提交前确保 `go test -race ./...` 全部通过。
