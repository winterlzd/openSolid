# openSolid 项目进展与缺陷记录

更新日期：2026-12-12。开发、构建、缓存和平台约定继续以 [AGENTS.md](AGENTS.md) 为准；本文件记录当前能力、实际验证和剩余问题，不将规划视为已实现功能。

## 2026-12-12 Desktop R3 父子关系、历史保护和增量重建

- **能力**　特征树可查直接父项及传递子项，删除和压缩先确认影响范围，重排检查间接依赖，修订号过期时拒绝提交。双面交线与指定拓扑边的基准轴跟随变化。Ctrl+B 复用未改前缀，Ctrl+Q 跳过缓存，保留 macOS 退出键。MCP 可查询依赖、执行历史操作和查看重建统计。
- **验证**　macOS arm64 生成绑定、类型检查、前端构建、含 OCCT 的全量 Go 竞态测试及 vet 通过。真实 Go 服务和 Chromium 联调验证「草图 → 拉伸 → 线性阵列」父子跳转、Esc 取消、级联压缩 / 删除及一次撤销恢复 96000 mm³，Ctrl+B 复用 2 个特征，Ctrl+Q 重新计算 2 个特征。Apple M2 上运行 `BenchmarkRebuildPlateHistory` 单次 500 ms 测量，四项历史完整重建约 1.95 ms，未变约 0.045 ms，改末项约 0.36 ms。此为内核小样本，不含渲染和精确交换。
- **平台**　[首轮 GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/48984268539) 对 `a3cb904` 的 Windows、Ubuntu 和 macOS 作业通过，均已上传产物。该轮包含支撑修复、几何交换及 PDF，后续配置与依赖变动另行验证。Windows 和 Linux 未在本机编译。

## 2026-12-12 Desktop R3 零件配置、变量与设计表

- **功能**　左侧配置管理器可从活动配置复制、编辑、重命名、删除和切换配置。共用一棵特征树，分别保留参数、驱动尺寸、变量和特征压缩状态。方程支持中文变量、单位换算和数学函数，拒绝循环和非有限结果。CSV 可读入、预览、编辑和导出。单次配置操作基于修订号试算，提交前校验。配置零件使用 v5，普通零件继续写 v3，单独导入基体写 v4。
- **证据**　macOS 上通过生成绑定、前端类型检查及前端构建，指定本机 OCCT 辅助程序通过 `go test -race -count=1 ./...` 及 `go vet ./...`。Go 服务连接浏览器验证矩形板 48000 → 115200 mm³、循环方程保留原值、切换、CSV 修改、删除与撤销。工程图回归验证厚度 12 → 24 → 12 mm。MCP 批处理原子性及 CSV 回读通过。新增 [配置样件](desktop/testdata/r3/plate-family.osd)、[设计表](desktop/testdata/r3/plate-family.csv)和[悬空端点样件](desktop/testdata/r4/loose-end.osd)，三种带孔板配置的 OCCT 体积均与解析式一致。
- **限制**　配置支持指定参数和驱动尺寸，未实现任意拓扑差异或量纲分析。CSV 采用项目自有列名，不能直接导入 SolidWorks 设计表。浏览器测试不能覆盖原生文件选择器和所有连续指针操作。

## 2026-12-12 Desktop 草图轮廓检查与批处理撤销

- **已实现**　草图命令区和树右键可检查区域、内孔、端点、重合、自交、短图元和分叉，点击问题进入编辑并定位。普通区域提取和精确轮廓均排除中心线。重开正在编辑的页面选中草图工具页。MCP 的 `inspect` 增加 `profile`，`sketch` 支持整组添加、切换构造线及批内严格检查。撤销保留原草图会话，取消还原后重新构建。
- **实际验证**　macOS 上重新生成绑定、类型检查、前端构建、带本机 OCCT 辅助进程的 `go test -race ./...` 和 `go vet ./...` 通过。浏览器连接真实 Go 测试服务，用矩形加独立线段复现两个悬空端点和混合轮廓，点击问题、切换构造线、再次检查无警告、退出编辑均通过。覆盖批量回滚、一次撤销多实体添加、恢复草图会话、无效输入和密集交叉上限。
- **边界**　曲线交叉按采样段诊断，文字只统计轮廓。截断会显式提示。尚未覆盖所有复杂曲线及三端原生鼠标验收。

## 2026-12-12 Desktop 支撑修复、精确交换与矢量图纸

- **代码范围**　普通零件的草图支撑按首次使用解析，失效或分裂不回退到附近平面。加入支撑重选试算、配合失效隔离及修复、阵列实例面标识、关联批处理隔离、残缺模型和视图导出保护。工程图支持活动页和多纸型整册 PDF，界面、SVG、DXF 和 PDF 共用视图标题与比例。MCP 保持 11 工具。
- **精确交换**　`desktop/geometry` 使用现有 Geometry 源码和 OCCT 7.9.3 构建独立辅助进程。支持限定历史的精确测量和 STEP/IGES 读写，回读检查实体数和体积，导入 B-Rep 随 v4 零件存储。建模视口与普通质量属性仍采用 Go 网格。支持范围、缓存及限制见 [Desktop README](desktop/README.md)。
- **本机已验证**　macOS arm64 上通过 `bun run generate`、`bun run typecheck`、`go test -race ./...`、`go vet ./...`、`bun install --frozen-lockfile`、`bun run build`、`codesign --verify --deep --strict` 和 `hdiutil verify`。包内进程通过圆柱精确量、带孔安装板 STEP 与 IGES 往返、离线重开、追加切除及撤销、损坏文件回归。Poppler 渲染及 pypdf 解析验证 A3 横向与 A4 纵向混合图册、装配明细表与中文。原生窗口连续交互、大模型、多 CAD 系统互操作、Windows 和 Linux 本轮 CI 验收待记录。

## 2026-12-12 Desktop R1 首批工程图尺寸关联与文档保护

**范围**　仅涉及 `desktop/` 跨平台版。按用户最新约定，本机仅编译和打包 macOS，Windows、Linux 编译和打包只在 GitHub Actions 执行。

- **已实现**　工程图 v2 读入 v1，保存视图局部坐标、标注偏移及可识别顶点和圆边的组件与拓扑引用。尺寸区分模型关联、仅视图、引用失效。失效时画布标红并阻止当前图纸 SVG/DXF 导出，支持从注解树右键重新关联及撤销。跨会话标签 ID 随机化，相关装配与图纸更新脏状态。
- **已实现**　文档和工程图导出在同目录暂存、同步后替换目标。另存失败恢复原标题。每分钟检查未保存标签，保留本机自动恢复副本及每个原路径上一份保存快照。「文件 → 恢复文档」打开独立副本。MCP 复用 `drawing`、`workspace`，保持 11 个工具。说明见 [Desktop README](desktop/README.md) 和 [MCP](desktop/MCP.md)。
- **复现和回归**　原始故障为视图右移 20 mm、标注位移 0 mm，板厚 12 → 24 mm 后图纸仍标 12 mm，另存失败改写原标题。回归已覆盖视图移动、2∶1 比例、零件及装配图厚度更新与撤销重做、孔径 20 → 28 mm、失效修复及禁止覆盖已有导出、旧版标注、保存重开、写入中断及 MCP 恢复。样例 [安装板](desktop/testdata/r1/plate.osdrw) 和 [孔径失效](desktop/testdata/r1/missing-hole.osdrw) 均通过打开与导出状态检查。
- **实际验证**　`bun run generate`、`bun run typecheck`、`go test -race ./...`、`go vet ./...`、`bun run build`、本地应用签名和 DMG 校验通过。通过临时 Go 测试服务、mygo RPC 适配与无头 Chromium 进行工作区联调，验证恢复工程图副本、右键修复、Esc 取消、重选顶点及保留标注编号。Vite 提示主 JS 包超过 500 kB。
- **待验收**　未做原生窗口全流程、真实异常断电恢复、三平台实机与本次 GitHub CI 验收。自由点和无来源旧标注只随视图移动缩放。任意拓扑重排、装配配合与草图支撑的通用修复、跨平台 OCCT 尚未完成。

## 2026-12-11 R1 草图圆角/约束、R2 拓扑历史与 R3 多格式数据交换

### 已实现能力

- **R1 草图圆角/倒角、智能尺寸角度与求解器诊断**：
  - `SketchEditing.swift` 修复角点圆角/倒角局部方向与半径几何，支持 L/T/X 拐点 `firstHint`/`secondHint` 消歧、`validateCornerConstraints`（清理拐点内部重合、保留远端关系、拒绝固定/驱动尺寸/相切附着等冲突）及 `updateFilletRadius` 半径联动重裁剪。
  - `ContentView.swift` 在 `SketchCanvas` 与 `PropertyManager` 中实现顺序选边提示（`cornerFirstClickPoint`）、`cornerFirstEntityID` 高亮与实时虚线预览、工具标题 `"草图圆角"`/`"草图倒角"`、数值 `TextField` + `Stepper`、仅退出圆角模式的红色 `✕` 按钮、参数编辑/智能尺寸修改圆角弧半径时同步重裁剪与候选实体重建校验（`validateSketchRebuild`），以及删除邻边时清理 `filletInfo`。
  - `SketchRelations.swift` / `SketchNonlinearSolver.swift` / `ContentView.swift` 补齐两直线角度约束（`.angle`）、圆弧端点（`.arcStart`/`.arcEnd`）求解与 `SketchRelationSolver.analyze` DOF/冲突诊断，并在关系管理面板与状态栏展示冲突高亮和自由度计数。
- **R2 普通视图选择与遮挡、持久面引用、有序特征历史及精确轮廓**：
  - 普通视图 `NormalSelectionCanvas` 与 `ViewportCamera` 接入遮挡裁剪叠加绘制（`visibleOverlaySegments`，`.hiddenLinesVisible` 绘制虚线遮挡段、`.wireframe` 绕过遮挡）、CJK 文本边界盒命中（`SketchTextLayout.boundingRect`）、`nearestVisibleVertex` 顶点拾取、右键上下文菜单（`SketchInputView.rightMouseDown` 弹出 `NSMenu` 且保留 `Control + 左键` 多选）以及特征树右键操作（编辑、压缩/解除压缩、上移/下移、删除、可见性切换）。
  - `FeatureHistory.swift` / `CADDocument.swift` / `GeometryService.swift` / `GeometryBridge.cpp` 实现 `PersistentFaceRef`、`FeatureStep` 有序特征历史（支持 `Boss -> Hole -> Boss -> Pattern -> Cut` 任意交错、抑制/解除抑制、依赖校验重排 `FeatureHistoryOrdering.canReorder`、上游尺寸变化传播草图/孔 `SketchSupport`，以及自裂面切除步骤继承前置有效支撑而下游/未用失效支撑显式报错），文档格式升级至 v6 并兼容读取 v1–v6。
  - OCCT 轮廓构建扩展至闭合 `.line + .arc` 圆角轮廓（精确 `BRepBuilderAPI_MakeEdge` 圆弧边）、旋转矩形、精确圆弧槽口、椭圆及内孔。
- **R3 多格式数据交换（STEP / IGES / STL / OBJ / 3MF / SolidWorks）**：
  - 新增 `GeometryDataExchange.cpp`（OCCT STEP/IGES 读写与 B-Rep 离散化）、`STLCodec.swift`（二进制与 ASCII）、`OBJCodec.swift`、`ThreeMFCodec.swift`（内置纯 Swift Store/Deflate ZIP 与 XML 解析/生成）、`SolidWorksCFBFImporter.swift`（CFBF v3/v4 解析及非原生流的显式诊断提示）及 `CADExchangeService.swift`（统一导入/导出协调器、沙盒 `UTType` 与安全作用域访问）。
  - `MyApp.swift` 与 `ContentView.swift` 新增 `导入…`（`⌘I`）、`导出` 子菜单（STEP、IGES、STL 二进制/ASCII、OBJ、3MF）、数据迁移功能区命令、导入实体列表树节点与渲染传递（`importedMeshes`）。

### 本轮实际验证与未完成环境项

- **已验证（CommandLineTools `MacOSX26.5.sdk` + `/tmp/opensolid-occt-7.9.3/DummyTest.app/Contents/Frameworks`）**：
  - OCCT C++ 桥接回归 `GeometryBridgeTests` 通过（覆盖圆角闭环、自裂面状态、STEP/IGES 导入导出及持久面引用历史）。
  - `Tests/run-feature-validation.sh`（通过 `OPEN_SOLID_TEST_FRAMEWORKS_DIR` 与 `OPEN_SOLID_TEST_SDK_PATH`）全量通过：既有命令回归、R1 草图圆角/冲突拒绝/半径重裁剪重建/角度尺寸、R2 有序特征历史（`Boss -> Hole -> Boss -> Pattern -> Cut`）/支撑面传播/自裂面切除与下游失效保护/可见性撤销/v6 JSON、R3 `CADExchangeService` STEP/IGES/STL/OBJ/3MF 往返及 SolidWorks 错误处理、属性管理器 180/244/420 pt 渲染预览。
  - 11 项独立 Swift 领域与编解码单元测试全量通过：`SketchFilletTests`、`FeatureHistoryTests`、`FormatExchangeTests`、`SolidWorksImportTests`、`SketchRelationTests`、`SketchDocumentTests`、`FeatureParameterTests`、`ViewportProjectionTests`、`SketchArcTests`、`SketchEditingTests`、`SketchPickingTests`。
  - `xcrun swiftc -typecheck`（含 `-default-isolation MainActor -enable-upcoming-feature MemberImportVisibility`）及 `Tests/ViewportRefreshValidation.swift` 编译检查通过；独立捆绑检查验证了 `.wireframe` 遮挡绕过与 `(0, 2.0, 0)` 右键菜单返回。
- **受当前宿主机环境限制待完成的验证**：
  - 当前宿主机仅安装 CommandLineTools（未安装完整 `Xcode.app` 且未挂载 `/Volumes/Software2`），缺少 `metal`/`metallib` 工具链，因此 `./build-dmg.sh --configuration Debug` 完整打包以及 `Tests/run-viewport-refresh-validation.sh` 的运行时 Metal `default.metallib` 渲染检查尚待在完整 Xcode 环境执行并确认。

## 2026-09-28 圆心按需显示、关系识别与拖动自动关系

- 圆心不再作为所有圆的常驻拾取／吸附候选。鼠标先靠近圆周后，该圆进入待显示状态；指针随后跨入圆内部时显示圆心。显示后的圆心可吸附、点击、Control 多选和拖动；已选圆心在鼠标移出圆后仍保持显示。小圆也按跨过圆周立即显示，不再要求额外进入一个拾取容差距离。
- 两项草图选择的关系菜单改为按“所选对象语义”生成，而不再只按实体类型粗筛。点—点显示重合／水平／竖直／对称；点—有限直线显示重合与中点；点—圆显示重合；直线—直线显示平行／共线／垂直及有限线等长；圆／圆弧之间显示同心／等半径／相切／内切；直线—圆／圆弧只显示相切。不可应用的关系不显示。
- 多选关系面板只列出当前两项之间已有的关系。对于旧草图中几何已经满足但没有持久关系的组合，会显示“几何满足，未约束”，例如两个同心圆可识别为同心。新的圆／圆弧偏移会在复制实体的同时写入持久的同心关系。
- 点—直线和点—圆在界面中统一以“重合”显示；内部仍分别使用 pointOnLine / pointOnCircle 约束语义，以保持正确的求解方式。
- 拖动吸附新增自动关系并与几何移动放在同一个撤销事务：点／端点吸附到点自动重合，点／端点吸附到直线自动建立点在线上关系，点／端点吸附到圆周建立点在圆上关系；反向拖动整条直线经过已有点也会建立重合。圆／圆弧拖向直线以及直线拖向圆／圆弧均可自动建立相切关系。点关系优先于相切，避免端点吸附时被相切抢占。
- 自动相切对有限直线检查切点是否在线段范围内；圆弧还检查切点是否位于可见圆弧扫角内。带既有 tangentAttachment 的圆弧暂不自动追加第二套相切关系，避免附着重建覆盖新约束。
- SketchPickingTests 通过圆心默认隐藏／显式显示后的拾取回归；SketchRelationTests 通过直线—圆弧相切求解；Tests/run-feature-validation.sh 通过动态关系矩阵、偏移同心、旧几何同心识别、点—点／点—线双向自动重合和圆／线双向自动相切；Tests/run-viewport-refresh-validation.sh 继续通过 Control 多选、实体拓扑选择及 Metal 相机同步。

## 2026-09-28 Control 多选与交互式智能尺寸

- 原生草图输入层现在传递 Control 修饰键。普通单击替换选择，按住 Control 单击会累加或取消选择；草图编辑支持实体和可识别端点，普通视图支持草图轮廓以及实体真实拓扑顶点、整条拓扑边和面。选中的实体顶点／边／面保持蓝色高亮。多选达到两项时自动打开关系管理器；草图关系仍只作用于同一活动草图的前两个兼容草图对象，实体拓扑多选尚无配合或实体关系求解能力。
- 智能尺寸改为可先启动工具再在视口选择对象。直线可由鼠标放置位置在直线距离、水平距离和竖直距离之间自动判断；圆和圆弧继续使用半径驱动。支持两个对象的点—点、点—直线以及平行直线—直线距离；点击空白处放置后显示小型数值输入框，可回车或确认提交。
- 新增草图级 `SketchDimensionConstraint`，保存对象引用、尺寸类型、目标值和标注位置。对象间尺寸参与非线性约束求解，删除实体时同步删除引用尺寸，关系面板可查看／删除驱动尺寸，撤销／重做及 JSON 保存／打开保持一致。文档写入版本 5 并读取版本 1–5；版本 4 及更早字段保持兼容。
- 原生视口回归通过 `NSWindow.sendEvent` 实际分发 Control 鼠标事件，验证同一草图两个轮廓累加选择及实体顶点→边→面连续 Control 多选；旧的待选特征绑定、选面直接建草图、五种显示样式和 Metal 相机同步回归继续通过。
- `Tests/run-feature-validation.sh` 验证交互式直线尺寸的鼠标方向判断、两条平行线距离、圆半径、圆弧半径、提交和撤销／重做；`SketchRelationTests` 验证点—点三类距离、点—直线、平行线—线距离和文档往返。`FeatureParameterTests` 与 `SketchDocumentTests` 继续通过。最终 `./build-dmg.sh --configuration Debug` 通过应用编译、GeometryBridgeTests、OCCT/许可证打包、ad-hoc 签名校验及 Debug DMG 生成。

## 2026-09-28 智能尺寸扩展、对称约束和关系管理入口

- 智能尺寸支持扩展至圆弧半径、椭圆主/次轴半径、槽口总长、多边形半径/尺寸；直线可切换长度/角度两种维度。角度维度修改直线方向而不改变长度，不设置驱动尺寸。属性面板按实体类型显示对应标签和选项。
- 新增对称约束关系，要求选择对称轴（直线）；对称约束确保两点中点在轴线上且连线垂直于轴。非线性求解器已处理对称残差。圆弧中心支持水平/竖直关系约束。
- 特征树筛选栏添加"管理关系"快捷按钮；特征标签页"关系"组添加"智能尺寸"按钮。属性管理器显示条件已包含 `isManagingRelations` 和 `isEditingHoleWizard`。
- 实体重建验证扩展至包含追加特征、切除、孔向导和阵列的文档；失败时提供更详细的错误提示。
- `Tests/run-feature-validation.sh` 通过现有特征命令与面板回归；`SketchRelationTests` 通过约束求解器回归（含新增对称约束代码路径）。
- 最终 `./build-dmg.sh --configuration Debug` 通过应用编译、OCCT 桥接测试、签名校验与 Debug DMG。

## 2026-09-28 槽口、旋转轴与旁侧特征树

- 直槽与圆弧槽可作为拉伸凸台／切除轮廓交给 OCCT 构建；新增槽口宽度、圆弧中心与扫角的桥接参数，并以体积和非法参数回归验证。当前槽口边界为高密度折线，圆弧仍非精确圆弧 B-Rep；薄壁槽口与旋转槽口尚未实现。
- 旋转属性面板可进入视口选轴，视口显示草图原点的水平／竖直橙色轴，点击后绑定相应轴。任意草图线、中心线及实体边作为旋转轴仍未实现。
- 属性管理器旁新增可展开的特征树，初始折叠，展开状态由各窗口的工作区状态保存；窗口关闭后不持久化。完整工作区鼠标交互仍待人工验收。
- `./build-dmg.sh --configuration Debug` 已通过应用编译、OCCT 测试、签名校验和 DMG 生成；`./Tests/run-feature-validation.sh` 通过现有特征命令与面板回归。新增的槽口体积测试通过；视口点轴和旁侧树真实鼠标操作尚未人工验收。

## 本轮已完成

| 范围 | 当前结果 |
| --- | --- |
| 多草图与普通视图 | 多个独立草图按各自支撑坐标系显示；未使用的草图默认可见。普通视图单击选择草图轮廓、双击进入编辑，特征树草图可单击选择；Control 可累加／取消草图及实体顶点／边／面选择。 |
| 特征入口与轮廓选择 | 拉伸／旋转凸台和切除不因未选草图而禁用；未选时先打开属性管理器提示选择，随后从普通视图或树中选择并绑定源轮廓。 |
| 追加轮廓特征 | 基体后可按顺序追加拉伸／旋转凸台或切除。追加凸台使用 OCCT 布尔融合，切除作用于当前结果；前序参数修改后按序重建。追加特征有稳定 ID，可从树中打开参数编辑，无效结果不提交。 |
| 普通视图实体选择 | 实体真实拓扑顶点与整条拓扑边可橙色悬停并点击选择；平面和曲面可点击选择。Control 可在顶点、边、面之间连续多选并保持蓝色高亮。当前网格提供临时面／边标识，曲线离散点不充当实体顶点，选择 ID 也不作为持久拓扑引用。 |
| 普通视图遮挡拾取 | 草图轮廓命中及实体边点悬停按当前显示网格的前方三角面深度过滤；实体表面的参考允许命中。草图叠加绘制尚未按遮挡裁剪。 |
| 所选面直接建草图 | 选中可识别的实体平面后，新建草图直接采用该面坐标系并正视平面。未选面时仍进入支撑选择；曲面不支持直接创建平面草图。 |
| 显示／隐藏、普通选择与文本 | 文档与工作区提供草图可见性查询／设置和当前建模结果整体显示／隐藏接口，支持保存恢复、撤销重做。普通视图空白点击会统一清除草图、实体与面选择，但不会取消正在编辑的草图或特征会话。普通视图已按草图支撑平面投影显示文本内容，而不再只显示放置点；实体可见性当前仍是整体建模结果级别，右键菜单另行设计后再接入。 |
| 相机与渲染同步 | 修复草图编辑和选面时 Canvas 已移动、Metal 实体仍停在旧帧的问题；相机值快照触发按需重绘，覆盖平移、缩放、旋转及旋转锚点。 |
| 支撑坐标系 | 修复接近竖直法线时单精度计算丢失倾角、导致“草图支撑坐标轴无效”的生成问题；使用双精度和叉积构造正交坐标轴，内核容差不变。 |
| 实体显示 | 默认统一灰蓝材质与连续曲面光照，移除按三角形序号交替明暗。支持带边线上色、上色、消除隐藏线、隐藏线可见、线框五种样式，补充曲面轮廓线。 |
| 文档格式 | 写入版本 5，读取版本 1–5；包含多个草图、追加轮廓特征、可见性及对象间草图驱动尺寸。旧特征和版本 4 以前的尺寸字段继续兼容。 |

## 已修复的问题与证据

| 问题 | 验证情况 |
| --- | --- |
| 第二草图／选面时实体不随相机移动 | 原生 Metal 回归检查新帧产生且使用最新相机状态，三个编辑状态通过。 |
| 实体面草图支撑坐标轴无效 | 新增按内核容差检查单位轴与正交性的回归，旧代码实际失败、修复后通过；拾取支撑经 Swift ABI 传入 OCCT 的拉伸和切除体积测试通过。 |
| 实体显示出现三角形色块 | 真实 GPU 输出预览已核对，圆柱侧面明暗连续；五种显示样式与曲面法线回归通过。 |
| 新草图不显示、不可选择及后续建模受限 | 普通视图轮廓命中、待选特征绑定、基体加追加凸台加两次切除的体积、前序参数重建、可见性和文档往返通过。 |
| 普通视图选面及直接建草图 | 原生窗口命中测试确认事件到达 SketchInputView；通过 NSWindow.sendEvent 分发点击，选面后直接创建草图通过。此验证未绕过窗口分发直接调用选择函数。 |
| 追加特征预览使缓存失效 | 预览使用会话内稳定 ID，相同参数连续读取 renderDocument 得到相等快照，集成回归通过。 |

## 当前缺陷、边界及待验收项

以下区分已确认的代码边界与尚未人工验收的表现，不把潜在风险描述为已发生的故障。

| 优先级 | 问题／边界 | 当前影响及后续工作 |
| --- | --- | --- |
| P1 | 实体面支撑没有持久拓扑引用 | 草图保存的是世界坐标系快照，前序特征改变后不会自动追踪移动或替换的面。当前面／边 ID 只用于网格拾取，不能作为稳定依赖。需要稳定实体引用、失效状态和依赖重建。 |
| P1 | 孔向导／阵列尚未纳入通用历史 | 兼容字段先于追加轮廓列表重建，不能保证这些特征与轮廓特征按用户创建顺序任意交错；尚无任意多次孔向导／阵列历史。不能称为完整参数化历史。 |
| P1 | 可建模轮廓有限 | 当前支持独立闭合矩形、圆、多边形；组合轮廓、旋转矩形／平行四边形、槽口、椭圆、样条和文字轮廓需进一步接入精确内核与有效性校验。 |
| P1 | 草图约束系统仍不完整 | 已实现部分关系及对象间驱动尺寸求解，尚无完整自由度分析、通用求解器及完整冲突诊断；当前直线—直线距离要求两线近似平行，实体拓扑多选也尚无配合／实体关系求解。修剪、复制、删除和尺寸修改后的关系一致性仍需持续回归。 |
| P2 | 普通视图遮挡过滤尚不完整 | 草图与边点的命中候选已按显示网格深度过滤，但草图叠加绘制未裁剪，曲线与文本仍用离散参考；复杂模型的真实鼠标遮挡验收尚未完成。 |
| P2 | 普通视图文本仍是显示注记 | 普通视图已显示文本内容，但未实现字形轮廓、精确文本边界拾取或遮挡过滤；文字也尚不能生成实体轮廓。 |
| P2 | 显示隐藏尚无菜单入口 | 已有接口和持久状态，尚未接入右键菜单；实体接口控制当前建模结果整体，尚无逐个独立实体的可见性管理。 |
| P2 | 旧文档中的无效支撑未自动迁移 | 正交坐标系修复作用于新生成的支撑；旧文档已存储的无效坐标系尚无自动修复迁移。 |
| P2 | 显示与拾取仍存在离散近似 | 曲线交点、隐藏线及曲面轮廓基于显示网格或边段，尚无精确矢量隐藏线导出；无地面投影阴影、环境遮蔽或 RealView。 |
| P2 | 完整工作区人工验收未完成 | 侧栏 180–420 pt 连续往返拖动、焦点、滚动、闪烁，1920×1160 与较小窗口布局，以及全部真实鼠标手势仍待人工验收。自动原生事件测试不能替代这些验收。 |
| 后续 | 多项建模功能尚未实现 | 实体圆角／倒角、扫描、放样、抽壳等仍未开放；运动研究仅布局与时间指针，不含仿真。 |

## 实际验证与交付

本次记录引用已经实际执行的结果；更新本文件不重新运行应用构建。

- 完整构建：2026-09-28 实际执行 `./build-dmg.sh --configuration Debug` 成功，复用 `/Volumes/Software2/openSolid/.openSolid-cache`，包含应用编译、OCCT 桥接测试、内核与许可打包、ad-hoc 签名校验和 Debug DMG。
- 特征集成：`Tests/run-feature-validation.sh` 的编译内回归覆盖创建／编辑／取消、未选轮廓提示与绑定、追加凸台／连续切除、前序重建、稳定预览、显示隐藏、撤销重做及 JSON 往返；交互式智能尺寸新增覆盖直线放置与方向判断、两条平行线距离、圆半径和圆弧半径。属性管理器在 180、244、420 pt 渲染预览通过。
- 原生视口：`Tests/run-viewport-refresh-validation.sh` 通过窗口事件分发下的 Control 草图累加选择、实体拓扑顶点／边／面连续 Control 多选、草图选择与选面直接建草图、五种显示样式、曲面法线、OCCT 支撑切除和 Metal 重绘同步。
- 遮挡数学回归：`ViewportProjectionTests` 检查前方实体面遮挡背后参考、实体表面及前方参考可见；原生视口回归继续通过。真实复杂模型的遮挡交互尚未人工验收。
- 文档与参数：`FeatureParameterTests`、`SketchDocumentTests` 通过版本 5 往返和旧文档兼容回归。
- 约束求解器：`SketchRelationTests` 通过点链、固定锚点、平行/共线/垂直、等长/等半径、相切、中点、点在线上/圆上、单实体驱动尺寸，以及点—点三类距离、点—直线、平行线—线对象间驱动尺寸、冲突和持久化回归；含对称约束代码路径验证。

本轮验证记录：

- [Control 多选与交互式智能尺寸验证摘要](dist/validation/control-multiselect-smart-dimension-validation-2026-09-28.md)
- 前一轮日志继续保留：[智能尺寸完整构建](dist/validation/smart-dimension-build-debug-2026-09-28.log)、[智能尺寸特征集成](dist/validation/smart-dimension-feature-test-2026-09-28.log)。

安装包：[openSolid-1.0-macos-arm64-Debug.dmg](dist/openSolid-1.0-macos-arm64-Debug.dmg)。当前为本地 ad-hoc 签名测试包，正式签名与公证仍未建立。

## 2026-09-28 草图尺寸、关系入口和已用草图重建增量

- 特征和草图标签页均可打开“管理关系”；属性管理器列出所选实体与当前草图关系，可添加已有求解器支持的关系、删除关系及驱动尺寸。尚无自动完全定义、自由度计数或关系故障诊断。
- 智能尺寸对旋转矩形按真实边长读取和修改宽高，切换方向时同步输入值；矩形宽高现可分别作为驱动尺寸保存并在草图拖动求解时保持。已有参数框再次修改宽高会更新对应驱动值；复制偏移轮廓时同步新边长。独立矩形的驱动尺寸已接入，不代表通用轮廓尺寸系统完成。
- 增加有限直线间的共线关系，求解方向和平面内偏移；与固定实体冲突时拒绝添加。关系管理器从现有类型列表自动提供该关系。
- 草图实体参数、关系添加和拖动完成时，如文档已有实体特征，会先通过 OCCT 重建整份候选文档；失败则拒绝提交或恢复拖动前快照并显示原因。已用草图的修改因此可推动后续实体重建，尚未解决支撑面的持久引用和任意交错特征历史。
- `Tests/run-feature-validation.sh` 已验证已用矩形草图宽度修改后的实体体积、JSON 保存恢复、撤销／重做、旋转矩形智能尺寸及关系添加／删除／撤销／重做；新增回归继续验证驱动宽度改变与参数框再编辑后的实体体积。`SketchRelationTests` 覆盖轴向／旋转矩形驱动宽高、共线及固定冲突；真实鼠标交互未验收。
- 最终 `./build-dmg.sh --configuration Debug` 通过应用编译、OCCT 桥接测试、签名校验与 Debug DMG；日志见 [构建记录](dist/validation/relations-build-debug-2026-09-28.log) 和 [特征回归](dist/validation/relations-feature-test-2026-09-28.log)。
- 矩形驱动宽高及共线关系修改后再次运行完整 Debug 构建与特征回归，均通过；领域测试覆盖轴向／旋转矩形拖动、驱动值修改、JSON 往返及固定冲突。日志：[完整构建](dist/validation/driven-rectangle-build-debug-2026-09-28.log)、[特征回归](dist/validation/driven-rectangle-feature-2026-09-28.log)、[领域关系](dist/validation/driven-rectangle-domain-2026-09-28.log)。

## 后续优先顺序


1. 人工验收普通视图选择／选面建草图、草图文本显示与连续特征操作，补齐草图叠加绘制的遮挡裁剪；右键菜单单独完成交互设计后再接入。
2. 建立持久实体面引用和支撑依赖，处理前序参数改变后的支撑更新、失效和重建错误。
3. 将孔向导和阵列统一到有序历史，完善多特征编辑、失败定位和撤销一致性。
4. 扩大精确闭合轮廓与草图关系能力，再实现实体圆角／倒角等功能。
5. 完成侧栏连续拖动和多尺寸工作区人工验收，并继续拆分大型工作区状态与视图。

详细记录：[草图扩展](docs/sketch-expansion.md)、[特征参数](docs/features-expansion.md)、[视口显示](docs/viewport-display.md)、[普通选择与特征历史](docs/sketch-selection.md)。
