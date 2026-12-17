# openSolid 项目进展与缺陷记录

更新日期：2026-12-17。开发、构建、缓存和平台约定继续以 [AGENTS.md](AGENTS.md) 为准；本文件记录当前能力、实际验证和剩余问题，不将规划视为已实现功能。

## 2026-12-17 Desktop 独立中性面拔模

- 中性面可用标准面、基准面或实体支撑面。直壁和同轴圆柱可按实体选取，角点由相邻平面约束共同求解，孔和凸台按材料外法向调整半径。OCCT 通过拔模算子和角度复核生成实体。矩形、圆柱、带孔板、六边形的预览已通过 MCP，原生待本次构建。
- 上一批的双板连接柱经 OCCT 回读 9265.114918 mm³。三根双弯型材 STEP 重新导入为三个独立实体，单独导出第三根后精确体积 9415.928947 mm³。修正旧空心管样件对单一合并网格的假设，并逐个检查拓扑和方向。已用 Linux 组件通过该组竞态检查。

## 2026-12-17 Desktop 多实体导入、原生三角化与分体测量

- ODB1 保留每个实体的体积、面积及面所属关系，避免对接触面跨实体焊接。分组缓存由 v31 零件携带。完整分体的原生结果经支撑面一一确认后用于测量和生产网格，交互替换另需全部面和边验证通过。保留无分组档案原有行为。
- 既有多实体交换样件改为核对实际实体数，原生读写待 Actions。前一版装配间隙实测 0.125 mm，阈值 0.1 和 0.15 mm 分别通过与报告不足。四方块有两对干涉、一对接触，交集体积之和为 47800 mm³。

## 2026-12-17 Desktop 成形到下一平面

- 拉伸采用当前特征位置处的平面标签确定终止面和倾角，缓存与重建同步更新。OCCT 在布尔操作前校验完整端面及扫掠区间，不把网格三角形的命中深度当成精确尺寸。
- MCP 显示模式可从下板顶面拉伸到上板底面，再从上板向下切至同一面，两个操作均正确定位 Z=15 mm。原生覆盖检查待 Actions。

## 2026-12-17 Desktop 解析特征复制与阵列实体

- 新阵列每个凸台副本作为一个可选择实体保留，等距复制、绕轴、曲线和点阵列可使用精确扫描、管路、放样、边界。点阵列可自定世界坐标定位点。v30 保存独立实例标志及定位点，保留旧分组。指定单个源的镜像可重放其解析操作。
- MCP 实测三根空间型材的编辑和 STEP 实体计数均为 3，总体积 28247.786842 mm³，可单独精确测量第三根。三个引导线边界块回读 118201.716081 mm³。只镜像切除的安装板回读 1 个实体、2 个柱面及 63798.938070 mm³。

## 2026-12-17 Desktop 精确装配干涉、间隙与分组质量

- 基于装配导出的 OSA1 产品表增加 OSC1 装配检查。使用世界坐标、加工后的精确叶实例、包围盒下界剪枝、布尔交集和 B-Rep 极值距离。可限定子树或离散实例，保持隐藏件和压缩规则，接触与干涉分别计数，结果按版本校验。
- 通过 MCP 实测两件相距 0.125 mm 的方块组合质心 Z 为 30.0625 mm。原生回读结果见多实体导入记录。当前不生成交叠区渲染网格，精确检查与原有视口高亮独立。

## 2026-12-17 Desktop 空间路径轮廓扫描

- 轮廓扫描复用二维管路的解析路径校验，开放三维直线链可逐角计算弯曲平面、切点和退距。MCP 支持 `pathPoints3d`，可保存内部路径草图供后续编辑。OCCT 使用直移与绕轴旋转，扣除内孔后校验净体积。
- 双弯空心型材的 MCP 显示结果为单实体，640 个三角面，无开放边。严格模式样件并入已有体积表。Actions 的 Linux OCCT 组件回读 STEP 得到一个闭壳、42 个面、9415.928947446213 mm³，符合中心线理论值。

## 2026-12-17 Desktop 精确边界凸台和切除

- v29 新增直纹或自然三次边界实体。自然三次边界可沿二维直线／样条或三维样条插值，支持不同节点数量和反向引导线。MCP 接受 `guidePoints3d` 并持久保存为三维草图。未实现任意引导线的 G1/G2 连续性约束。
- 空间引导过渡块从 MCP 建立并导出，OCCT 回读为一个闭合实体，10 个面，39400.572027 mm³。驱动阵列版使用新原生组件通过七包竞态检查，恢复缺失的点阵列孔壁 ID，显示几何与精确几何均为 18 个面。

## 2026-12-17 Desktop 驱动阵列和生产网格

- 新增解析曲线阵列、螺旋线和涡状线弧长反算、按解析投影质心放置的草图点阵列。支持 MCP 内联路径及按步骤引用。OCCT 闭合单实体通过三角网格检查后可用于 STL、OBJ、3MF、GLB 及几何检查，修复旧显示网格出错导致的误报。多实体和混合模型仍保留原网格。
- [Linux 组件](https://github.com/winterlzd/openSolid/actions/runs/50109314707) 回读七种拔模、倾斜终止、带孔薄壁及阵列 STEP，与解析体积最大绝对差小于 1e-9 mm³。用 MCP 严格模式创建 8 个分度孔和 4 个定位孔的安装板，STEP 回读 12 个圆柱面，62793.628421 mm³。二进制 STL 2508 个三角面、3762 条边，每条边恰有两个邻面。

## 2026-12-17 Desktop 拉伸拔模、双向角和倾斜终止

- 拉伸新增双向独立拔模角，修复显示几何对圆形、急角和倾斜壁法线的处理。OCCT 重建按解析轮廓保留内孔，支持同轴锥面、倾斜平面终止、反向和阵列副本。非相切圆弧拔模、样条拔模及无限拔模切除仍不支持。
- 上一版 Linux 组件完成矩形拔模与三件阵列 STEP 回读，体积分别为 53210.76178496、159632.28535489 mm³。普通圆截面回读与圆台解析体积相差约 0.000009 mm³。新增多环、三截面、斜面裁切和解析圆锥面需使用本轮 Actions 组件。

## 2026-12-17 Desktop 装配级精确加工

- 装配切除与孔系列共用参数化刀具。各实例按局部坐标和加工顺序生成独立 OCCT 历史。支持反手件、子装配范围、ISO/ANSI 孔和盲孔钻尖，源零件不变。MCP 可查询、增量修改和在提交前检查精确去料。
- 使用 [Linux 组件](https://github.com/winterlzd/openSolid/actions/runs/50105447047) 实测两块相叠板，仅上板开矩形槽，修改宽度后两板同钻 Ø4 mm 孔。STEP 回读保留两实例，体积为 `96000 − 8 × 5 × 30 − 240π` mm³。钻孔底径不建螺旋牙，未实现回写源件。

## 2026-12-17 Desktop 多实体加工与按实体交付

- v28 零件为分割、移动复制、删除保留及组合记录来源面和命名槽，几何编号变化后按来源重定位。组合按选中次序保留主实体和未选实体，分割给共享支撑上的两个子面分配不同名称。支持跨实体选边圆角、倒角、部分变半径圆角和按实体抽壳。
- 精确几何面板、MCP 和 Python SDK 支持选实体测量与 STEP/IGES 导出。按平面和圆柱面确定唯一对应，拒绝歧义、开放片体和错误的修订号。复合导入基体仍是一个逻辑组。
- [三平台构建](https://github.com/winterlzd/openSolid/actions/runs/50099314237)通过。该 Linux 组件已验证多实体重开、逆序相减、分割、修饰、局部交付与几何读回。前端 169 项、Python 13 项及实际 MCP 连接通过。Chrome 验证主实体重选、重编辑输入范围、选中件质量和整件质心。修复了连续编辑丢位移和重复选择编号的兼容问题。无 worker 模式 7 包竞态通过。新增反手镜像、分轴缩放和装配棱柱切除的原生运算交由本次 Actions 构建。

## 2026-12-17 Desktop 历史检查点与局部实体运算

- OCCT 在当前验证结果以外复用最多 16 个旧结果，旧归档总计不超过 32 MiB。校验导入体和全部步骤参数后从最长匹配前缀重算。增量归档验证失败时丢弃该检查点，从头复算一次。回退到树首和恢复配置可命中原结果。检查点不会随文件保存。
- MCP `inspect what=rebuild` 只读返回本次 Go 和 OCCT 计算范围、问题数和首批诊断。已用 v2.5.0 的 7.9.3 交换组件验证底板、凸台与通孔，改第二步后复用第一步，末两步算得的体积和解析值、强制重算相符。全量 Go 测试、无交换组件的七包竞态检查、169 项前端测试、类型检查通过。
- 新工作进程的局部实体操作按解析支撑匹配输入，拒绝不唯一的实体。新增工作进程协议测试，包括逆序选择、相减质心、平面分割与 STEP/IGES 回读。C++ 编译和实测由三平台工作流执行，接入建模历史及实际运行情况另记。

## 2026-12-16 Desktop v2.5.0 候选版和单片法向加厚

- 应用、安装器配置和 MCP 服务使用 2.5.0，仓库随附的 Python SDK 为 0.3.0。项目采用 MIT 许可，第三方组件按原许可分发。发布使用最终提交的三平台构建和独立附件校验工作流，已通过的内核工作流与正式发行包分开记录。
- v27 增加单张未剪裁 C² NURBS 沿法向、反向或对称加厚，支持修改源网格、厚度、合并、撤销和重开。在严格 B-Rep 下按节点区间检查局部折叠和独立体积积分，OCCT 检查自交和闭合。连接侧壁为样条近似。尚不支持多片联合偏移、任意修剪面或变壁厚。
- [双曲率曲板](desktop/testdata/advanced/normal-wall.osd)对称厚 1 mm 时体积约 334.307962 mm³，改成正向后约 346.086243 mm³，对称厚 30 mm 被拒绝。[非均匀有理曲板](desktop/testdata/advanced/normal-canopy.osd)的分段积分面积约 5049.864868 mm²，修复旧积分漏算的 4.76 mm²。已验证斜切、内孔、质心和六个惯量分量，STEP/IGES 回读通过。独立读回两件 STEP，各取 441 组位置复核偏移。
- 保留 11 个 MCP 工具。`build_part` 可原子试算，`inspect` 支持按参数坐标查询加厚前的源面、法向两侧位置及合并前的积分数据。8×8×1 板与 4×4×10 支柱重叠 0.5 mm 时板体积 64 mm³，合并后体积 216 mm³、面积 312 mm²。
- [内核工作流](https://github.com/winterlzd/openSolid/actions/runs/49745389843)三平台通过。对照该构建组件，本地完成 13 份 MCP 曲面样件试算和 STEP 读回、24 项界面交互、169 项前端测试、类型检查、Web 构建、12 项 Python SDK 测试与实连。再次核验 SW 2026 样件的 7 张草图、23 个标注、5 个关联投影、8 个原生特征及双向材料差集。原件和派生样件均未入库。
- 候选版 `go vet ./...`、7 包 `go test -race ./...` 及带 OCCT 的加厚专项通过。带 OCCT 的全量竞态首轮与浏览器并行时桌面包触及 10 分钟超时，单独设置 `GOFLAGS=-timeout=20m` 复跑 7 包通过，桌面包用时 405.584 秒。单步加厚的 MCP 帮助示例已改用真实源特征 ID。

## 2026-12-16 Desktop 指定闭合混接起点与内部分片验证

- [旧版导入工作流](https://github.com/winterlzd/openSolid/actions/runs/49738712639)的 Windows、macOS、Linux 三个任务均成功。
- v26 在闭合拉伸或放样边界上支持独立起点和反向，零起点仍按 v25 保存。界面和 MCP 均可编辑，边界查询返回源参数。整圆各站按相同转角变换，同时检查内部的四条分片边。一般多段边界保留原有转角。
- [错位变径接头](desktop/testdata/advanced/shifted-ring.osd)两端错开 45°，10 面，体积 10090.340266 mm³。独立读回 STEP，逐边取 1001 点，修复有理参数平移导致的内部法曲率跳变。16 种起点及方向组合均通过 OCCT、STEP 和 IGES 回读，越界和折回不提交。
- Go vet、带 OCCT 的 7 包竞态测试、前端类型检查、168 项前端测试、Web 构建、12 项 Python SDK 测试和实连、7 个相关界面场景通过。11 个严格样件通过实连试算及 STEP 独立回读。原始练习件与两种保存版本通过实连，23 个尺寸分别 ±0.1 的 46 次试改及材料双向差集均通过。

## 2026-12-16 Desktop 旧版复合文档与单开口抽壳

- [标注位置工作流](https://github.com/winterlzd/openSolid/actions/runs/49735426867)的 Windows、macOS、Linux 三个任务均成功。
- [复合文档读取](desktop/internal/exchange/sldprt_compound.go)限定目录、常规及小扇区分配链与压缩流。布局 4700 读取直线和已验证关系，可选重建单个盲拉伸及末端等厚内抽壳。仅在原平面、反向偏移面及尺寸记录支持唯一开口时尝试，仍须与独立实体双向差集核验。未覆盖任意旧布局与多开口抽壳。
- SOLIDWORKS 2011 公开样件 C10 还原 4 条线、10 个关系，保留 1 个自由度。原件 11 面、424 mm³、888 mm²，壁厚 1→2 mm 后 712 mm³，深度再改为 12 mm 得 840 mm³。验证了保存重开、STEP 及损坏记录拒绝提交。MCP 报告源布局、已核验标注数量与开口引用。
- 带 OCCT 的 Go vet、7 包竞态测试、前端类型检查、168 项前端测试、Web 构建、12 项 Python SDK 测试与实连、6 个相关界面场景通过。旧版元数据模糊测试 90 秒执行 704997 次。原 SW 2026 练习件和两种保存副本继续通过实连复核。修复展开重建记录后双击特征丢失的问题。

## 2026-12-16 Desktop 草图标注还原与调用

- [闭合混接工作流](https://github.com/winterlzd/openSolid/actions/runs/49732285090)的 Windows、macOS、Linux 三个任务均成功。本地完整浏览器回放覆盖 21 个场景，包括修改缝合前的混接与撤销。
- [显示记录读取](desktop/internal/exchange/sldprt_annotations.go)对布局 19000 的草图标注核对分类槽位、句柄、类型、数值与支撑平面，保留原始锚点。删除项占槽不参与驱动。同值半径仍按各自编号匹配。识别失败保留自动位置。字体、富文本、折线引线未还原。
- [属性栏](desktop/src/ui.ts)可恢复一个或全部位置，支持独立撤销。角度显示根据两线交点、方向和文字扇区绘弧。MCP 和 Python SDK 沿用 `sketch update_dimension`，`value`、`labelPos`、`restoreLabel` 互斥。`inspect sketches kind=dimensions` 按需给出当前位置和原位置。
- 两种导入方式在同一 SW 2026 样件中均定位 23/23 处，七张草图重开一致。实际界面回放拖动 D8、归位、撤销、全部归位后，图元和约束与原状态一致。随后改孔径、撤销、重做均复核精确体积。两份 STEP 重读有效，双向差集无残余实体。SDK 实际导入、改值、标注移到原点与恢复通过。重跑 46 次独立精确试算通过。
- 运行 `bun run generate`、类型检查、168 项前端测试、Web 构建、12 项 SDK 测试、`go vet ./...`、带交换组件的 `go test -race ./...` 七包均通过。标注读取随机输入 75 秒、11,333 次通过。私有文档及派生图形只在本地验证。

## 2026-12-16 Desktop 闭合混接、端部查询与接缝精度

- [精确试算](https://github.com/winterlzd/openSolid/actions/runs/49728772277)和[缝合组件](https://github.com/winterlzd/openSolid/actions/runs/49730038787)两次工作流三平台均通过。独立组件按 GitHub SHA-256 复核。原组件在两个圆筒与四片 NURBS 过渡面之间留下 12 条自由边。新组件单独提高面上参数曲线重算精度。两半圆与四段有理圆弧可以在原缝合上限内共边。有 10⁻⁵ mm 端部间隙的试件仍被拒绝。
- [v25 端部混接](desktop/internal/cad/surface_bridge_sections.go)支持拉伸、直纹、自然三次放样的完整首末截面。闭环按弧长加权计算间距与两侧速度均方根，独立增益设置 G1/G2。端部方向保持检查、控制点锥和齐次细分用于识别折回、局部塌缩。闭环起点仍跟随源截面，单张曲面的任意剪裁边和实体边链尚不支持。
- [MCP](desktop/MCP.md#截面边界与闭合混接)沿用 `surfaceBlend`。新增 `inspect what=surfaces params.boundary`，支持试算时按操作号查询单点和端部方向。实测握手指引 1595 字节，工具列表 8481 字节。Python SDK 示例已通过真实调用。
- [同轴](desktop/testdata/advanced/blend-ring.json)和[偏心](desktop/testdata/advanced/flared-nozzle.json)样件分别为 10 面、16 面实体。对应体积 10369.627092、16149.942254 mm³。解析或数值积分、保存重开、STEP 和 IGES 回读通过。独立 OCCT 进程复查 STEP 端部与内部接缝共 24 段，各取 1001 点，最大位置偏差小于 8×10⁻⁹ mm，不能据此断言整面公差。偏心件的浏览器回归覆盖已缝合特征重编辑、反向错误、强度修改与撤销。
- 实测 `go vet ./...`、含交换组件的七包 `go test -race ./...`、`bun run typecheck`、166 项前端测试、Web 构建、12 项 Python 单测、实时 SDK、10 个严格 MCP 曲面样件试算均通过。[差距与复算说明](docs/solidcraft-gap.md#v25-的闭合混接与接缝精度)。

## 2026-12-16 Desktop 试算精确几何与材料变化

- [三平台工作流](https://github.com/winterlzd/openSolid/actions/runs/49726264988)已通过自然放样版本。额外加入小角度回归，原来支撑法向只改变 0.1° 时可能保留旧坐标系。用修正后的投影逻辑验证斜面草图随动、撤销及重新打开，另用旧阈值复现了偏差。
- [MCP 精确试算](desktop/MCP.md#提交前检查精确几何)在隔离副本上运行。沿用 11 个工具，支持查询试算的 OCCT 统计、质量属性、相对原件或另一打开零件的双向布尔差。核对增减材料总量与净体积变化。参考文档过期、正在编辑或材料差不平衡时不签发提交条件。跨文档试算提交时同步检查两个修订号。Python SDK 支持读出差集并传回提交条件。
- 用户样件的 20 个线性尺寸与 3 个角度分别做 ±0.1 mm 或 ±0.1° 的 46 次独立试算，均通过差集体积平衡检查。其中 26 次同时有材料增加和去除。有一处角度由 30° 调到 30.1°，净体积不变，两个方向各有约 4.537856 mm³ 差异。原件及其派生文件仅留在私有工作区。双向布尔差受内核容差影响，不能证明原始设计意图或拓扑命名相同。
- 实测通过 `go vet ./...`、含 OCCT 组件的七包 `go test -race ./...`、`bun run typecheck`、12 项 Python 测试与真实 MCP 会话。覆盖试算不落盘、一次提交与撤销、参考件切换和过期、空差集与非空差集、几何失败。精确试算仍要求可用的 OCCT 交换组件和可重放的精确特征。

## 2026-12-16 Desktop 非等距自然三次放样

- [v24 自然放样](desktop/internal/cad/loft_interpolation.go)接入放样凸台、切除和曲面。三次插值使用首截面法向的投影间距。精确曲面保留直线、圆弧、圆、受支持三次样条和倾斜截面，实体从实际自由边封口。每张截面只取一条连续链，2–16 个截面，最多 256 片。微小倾角不再被吸附为正轴方向，支撑更新保留真实法向。原有文档沿用旧参数。
- [控制点检查](desktop/internal/cad/loft_guard.go)解决离散采样漏掉的局部塌缩，按齐次细分区间验证切向量。负半径和相切于轴的反例即使 25 个预览环均为正也会被拒绝，极小正值对照通过局部检查。仍可能保守拒绝高弯曲输入，全局干涉以 OCCT 为准，未支持引导线、手工指定接缝、内孔和一般曲面加厚。
- [MCP 用法](desktop/MCP.md#自然三次放样)沿用 `create_feature`、`build_part`、`manage_feature` 和 `inspect`，无新增工具。可在试算时按操作号查询片内点与曲率。实体明确返回封口前侧壁的作用阶段。Python SDK、属性管理器、重新编辑和撤销重做已接入。
- [封口交换组件的三平台工作流](https://github.com/winterlzd/openSolid/actions/runs/49723485851)全部通过。对该版 Linux 组件校验 SHA-256 后执行 [样件测试](desktop/service_nurbs_test.go)，非等距偏心圆样件为 8064.141093 mm³、10 面，开放样条过渡为 170.172277 mm²、6 面。两者保存重开、STEP 与 IGES 回读通过。另通过了方圆倾斜端面、带中间凸起的贯穿切除和合并凸台的 STEP 回读。
- 验证记录包括上面同版组件下 `go vet ./...` 与 `go test -race ./...` 七包通过、`bun run generate`、`bun run typecheck`、165 项前端测试、Web 构建、20 组浏览器回归、11 项 Python 单测及实际 SDK 会话。文档中的 MCP 试算与 Python 示例各自运行，精确结果一致。浏览器回归使用自动化交互，未代替各平台手动使用验收。

## 2026-12-16 Desktop 有理放样封口协议

- 为 OCCT 交换进程补充 OSG1 实体 14 的子类型 6，使用侧壁真实自由边构造两个平面封口，并核对多重边、闭合性、定向、面数、面积、干涉和正体积。此阶段为内部接口，后续接入放样编辑器与 MCP。
- 独立 OCCT Python 试验中，沿高度 12 mm 取半径 `6+9t(1−t)` 的四张有理曲面，封口得到 2137.53964149 mm³，预期值为 680.4π mm³。一个端口中间控制点偏离平面 0.02 mm 时拒绝封口。新增[交换协议回归](desktop/internal/exchange/loft_wire_test.go)，桌面交换进程由 Actions 编译验证。

## 2026-12-16 Desktop 独立端部和曲面边界混接

- [Actions 49718495048](https://github.com/winterlzd/openSolid/actions/runs/49718495048) 已在 Linux、macOS、Windows 通过 SLDPRT 关联投影、源尺寸、质量计算及打包回归。
- 文档 v23 可在两个平行截面之间分别设置 G0、G1 或 G2 及强度，也可直接混接两张 NURBS 或曲线网的自然边界。按沿边节点分段，使用相邻曲面的齐次导数建面。支持边界反向、控制点与点阵修改后重算、缝合后重编辑。彩色接缝与方向起点仅用于预览。
- MCP 沿用 11 个工具和精简文本配置。批处理试算支持按操作号读回中间曲面，按特征 ID 查询两端的采样间隙、法向夹角和横向法曲率差。处理输入错误时保留已提交历史。Python SDK 支持独立端部。
- [双端 G2 样件](desktop/testdata/advanced/surface-bridge.osd) 重建为 1 个开放壳、3 个面，面积约 409.589676 mm²。[三片顶盖](desktop/testdata/advanced/bridge-solid.osd) 得到 1 个实体、8 个面，体积约 5290.666667 mm³。均完成严格批处理、保存重开、STEP、IGES 回读。两端改为 G1 后顶盖体积约 5297.777778 mm³，撤销恢复。独立 OCCT 读取两个 STEP，在四条接缝各取 1001 点，结果见[差距分析](docs/solidcraft-gap.md)。
- 已验证两端全部 9 种连续性组合、异次异权、节点插入、双反向、端部交换、大坐标平移、非正外推权重拒绝和过期输入。前端重新生成绑定，类型检查与 164 项测试通过。Python SDK 11 项单元测试、真实文本 MCP 调用、文档中的试算及版本保护提交通过。19 个浏览器场景和高级建模交互回归通过，新增的双边界叠加显示另行复测。浏览器使用测试桥连接 Go 服务。单步 MCP 参数示例修正后，带 Actions 构建的 OCCT 组件运行 `go vet ./...` 和 `go test -race ./...` 全部通过。
- 尚无任意实体边链混接、局部接缝或跨剪裁面的连续性传播。采样值不代表整面误差上界，交付仍需检查精确重建和交换回读。

## 2026-12-16 Desktop SLDPRT 关联参考、原标注编辑和质量核对

- [Actions 49713411309](https://github.com/winterlzd/openSolid/actions/runs/49713411309) 已在三平台通过点阵和曲线网络回归与打包。
- 在同一配置中检查外部图元类型、特征戳记、凸台端面、投影朝向及候选唯一性。独立草图保留固定构造参考，重建时只将已核实的参考转为投影。对侧壁分裂但端面完整的圆弧，加入两端支撑识别。剪裁弦端点须能由圆柱和有效平面解析确定。分裂后的整张侧面仍不能自动重绑。支撑缺失或歧义不强行关联。
- 同一私有 SW 2026 样件重新导入得到 7 张闭合草图、43 个图元和 23 个驱动标注。独立草图 107 条约束，重建后 102 条和 5 处关联投影。第 1、4 张分别余 2 个自由度，其余 5 张完全定义。保留 2 个关联面支撑及 8 个可编辑特征。原件及其几何、屏幕截图均未放入仓库。
- 逐一增加或减少 0.1 mm 或 0.1°，MCP 的 46 次精确试算均成功。23 项一起增加后得到 1 体 1 壳，体积 50033.160643 mm³。用 Python SDK 实际将孔径 7 改为 7.5 mm，只减少 34.164820 mm³。单独把槽角从 30° 改至 30.1°，双向差集各 4.537856 mm³。两次分别撤销，双向差集恢复为空。两份 STEP 另用独立 OCCT 进程读回，形体验证通过。详见[复核范围](docs/solidcraft-gap.md)。
- 属性管理器显示来源参考和原始标注名。浏览器通过模拟选取路径调用真实 Go 服务，验证特征树、草图 5 修改、完成、撤销和重做。MCP 的 `sketch`、`build_part` 可用 `sketchId` 和 `sourceDimension` 或当前尺寸 ID 修改，已完成的草图按单次可撤销操作重建。独立命令和批处理的尺寸及关系图元序号解析一致。
- 重建摘要和截图优先报告内核体积。已完成的统一密度 OCCT 零件用实体积分计算质量属性。包围盒、异密度多实体及普通装配查询仍使用网格，界面与 MCP 标示来源。精确装配采用既有 `inspect what=exact`。
- 绑定、类型检查、前端构建、163 项前端测试、11 项 Python SDK 单测、在线协议联调和完整浏览器回归通过。首次并行浏览器回归在设置页重载超时，单独复跑通过。首轮竞态回归发现无效参数缺少拼写提示与示例，已修复并通过对应测试。外部参考和草图记录分别做了 40 秒模糊测试。已启用 OCCT 运行 `go vet ./...`、`go test -race ./...`，7 个包均通过。另关闭组件回归质量、参数守卫和草图编辑，修正单测的浮点严格相等判断后通过。
- 范围限已识别的二维记录、投影和特征类型。内部几何相符不代表原生面 ID、自由度、外部方程及设计意图完整。未支持任意装配引用或原生 SLDPRT 无依赖回写。

## 2026-12-16 Desktop 曲线网和点阵插值

- [Actions 49709800189](https://github.com/winterlzd/openSolid/actions/runs/49709800189) 三个平台均通过，已覆盖离线重建公开 SLDPRT 样件与打包应用启动。私有文件未进入仓库和 CI。
- `surfaceBoundary` 增加有序 U/V 草图和无草图点阵，文档 v22。每个网格单元生成一张有理 Bézier 面，使用与 NURBS 相同的 OCCT 通路。界面提供分组、顺序、点坐标、拖动、行列编辑。MCP 与 Python 支持直接创建、批处理、单点查询和修改、按片求值。
- 用已通过 Actions 的 OCCT 7.9.3 组件实测。六曲线网得到 4 个面、1 个开放壳，面积 372.496425 mm²。插值顶盖缝合为 1 个实体、9 个面，体积 4200 mm³。升高中点 4 mm 后体积 4700 mm³，偏离公共边 0.002 mm 时拒绝修改。两份文档的 STEP 与 IGES 回读、重开和适用的撤销重做通过。
- 本地通过绑定生成、TypeScript 类型检查、前端构建、163 项前端测试及启用 OCCT 的 `go vet ./...` 和 `go test -race ./...`。MCP 初始化说明 1503 字节，工具列表 8497 字节。Python SDK 10 项测试和文本 MCP 联调通过。Chromium 回归覆盖拖动、增删行列、数值、撤销重做和两种定义间切换时保留改动。完整浏览器回归与竞态测试并行时用时 266 秒，将浏览器测试总超时调整为 300 秒。各交互断言保持原有时限。
- 每向 2–8 个有序交点，草图须在交点处分段，不能自由裁剪、自动寻找所有空间交线，曲线网光顺性受输入条件限制。私有 SW 2026 实例的下游改尺寸压力测试还发现投影关系遗漏与圆角重建对接触带三角化敏感，另行处理。

## 2026-12-16 Desktop 离线重建受支持的 SLDPRT 特征

- [Actions 49707088459](https://github.com/winterlzd/openSolid/actions/runs/49707088459) 各平台已通过精确比较、MCP 组合筛选和打包验证。两侧差集均空、壳数及体积和面积符合容差才报告匹配。实测同体积的错位孔能够检出。
- 使用普通打开保留保存实体和独立草图。新增「文件 → 重建 SOLIDWORKS 零件特征…」及 `workspace.open` 的 `params.sketchMode=rebuild`。支持有限连续的拉伸、切除、整周旋转和柱根圆角。按记录中的草图 ID 配对，方向、终止条件、支撑等含推断值，重建时验证双向差集，失败保持原文档不变。另存为独立的原生历史。
- 本地使用上述 Actions 组件，通过 MCP 分别从私有 SW 2026 零件进行两种导入。重建件 7 张草图、8 个特征，2 个面支撑，1 体 54 面，体积 49920.187770 mm³。保存重开、第五张草图 Ø7 改 Ø7.5、撤销、重做与改后重开通过。源文件和重建各导出 STEP 后用独立 OCCT 读回比较，无双向剩余实体。已在 Chromium 通过实际工作区的特征树展开、草图 5 进入与完成。未进行原厂再生和系统文件选择框人工验收。
- 3 份 SW 2022 零件重建、移除临时源文件后重开、改孔径及 SW 2011 不支持重建时保留原状态通过。只覆盖特定记录布局，未恢复全部关系、草图自由度、原厂特征定义、配置、装配及工程图。详见 [桌面说明](desktop/README.md) 与[工作流对比](docs/solidcraft-gap.md)。

## 2026-12-16 Desktop 多条件选择与零件比较

- [Actions 49704141781](https://github.com/winterlzd/openSolid/actions/runs/49704141781) 的三平台已通过柱根圆角、回读、打包及应用回归。用该版本 Linux 组件对 R6、R4、偏转和斜端面样件复测通过。用私有样件恢复的七张草图按顺序构造两次凸台、五次切除、一次柱根圆角，独立 OCCT 对两个 STEP 做双向差集未发现剩余实体。此项是重建方案的可行性试验。
- 新增 MCP `inspect` 的 `select`，Python 提供 `client.select`。按轴、半径、方向、邻面、特征等组合筛选，唯一模式显式处理歧义与失效。修复圆柱闭合孔口从布尔裁剪弦中点开始时丢失解析半径。已测试双孔查询、下一页与修订号，Python 文本客户端已能选中 Ø8 孔口。面积和极值仍受预览离散化影响。
- 新增 `compare`，核对两个标签页的修订号，在同一世界坐标下分别重建精确单实体、求双向体积差及残余质心。已在 Go 层测试返回数据完整性、错误和修订冲突。新增 OCCT 组件的运行结果待本次 Actions 验证。

## 2026-12-16 Desktop 圆柱与板面过渡

- [Actions 49701362934](https://github.com/winterlzd/openSolid/actions/runs/49701362934) 已完成高阶曲面、草图恢复、MCP 和打包应用的 Windows、macOS、Linux 三平台检查。
- 新增外圆柱与平行于轴线的板面之间的固定半径凹边过渡。精确路径使用半径、轴线、平面与端点求交。接触带按实际板面裁剪，检查支撑、体积、面积和自交。视口预览独立生成。保留分裂面禁用，只给支撑、方向、端点均可追踪的唯一生成直线加上分支标识，旧标识不跨分裂自动重用。MCP 复用 `fillet`，支持 `edgeFilter:"cylinderRoot"` 与 `inspect what=edges`。
- 本地验证直板、斜端板及旋转布置下的网格闭合、体积积分、重新打开、选中单侧与两侧、跨槽拒绝和选择失效。独立 OCCT 7.9.3 脚本复核 R3、R4、R6 以及实际曲边平板上的接触面积和新增体积。已运行接口生成、前端类型检查、MCP 试算、Go 静态检查与无组件环境的 7 包竞态测试。新增原生组件需经 Actions 构建，带该组件的精确交换与三平台验证另记。
- 仅支持连续的接触带，暂不处理一般相交曲面间的变半径过渡、跨孔延伸及多种边混合修饰。

## 2026-12-16 Desktop 高阶曲面与精确重建

- [Actions 49695327925](https://github.com/winterlzd/openSolid/actions/runs/49695327925) 的三个平台已通过 OCCT 有理曲面组件与独立导入器回归。取该次 Linux x64 组件，在没有 SOLIDWORKS 的环境中重新从私有 SW 2026 原件打开、编辑并保存，核对了 7 张草图、23 个驱动尺寸、39 个面及 STEP 回读。原件与衍生文档均未入库。
- 文档 v21 支持夹持有理 B 样条控制网、插入节点和分片有理曲面。提供三种模板、视口选点和轴向拖动、属性修改与撤销重做。新混接和四边 Coons 从线、弧、三次样条直接构造曲面。旧文件沿用原有配对语义。MCP 和 Python 可创建、试算、修改控制点、按参数查询导数与曲率。详情见 [MCP](desktop/MCP.md) 和[差距分析](docs/solidcraft-gap.md)。
- [曲面顶盖](desktop/testdata/advanced/nurbs-solid.osd) 在 OCCT 中为一个六面实体，体积 3520 mm³，中心点升高 9 mm 后为 3840 mm³。0.002 mm 错缝被拒绝，已提交零件保持不变。[四边与混接](desktop/testdata/advanced/coons-blend.osd) 为一张四面开放壳。完成 STEP、IGES 回读、接口生成、前端构建和类型检查、161 项前端单测、WebGL 交互、Python 单测与 MCP 实连、Go 静态检查和 7 包竞态测试。此处为开发环境与预编译组件实测，打包验证另记。
- 仍要求控制网有可用的单值投影。任意邻面 G2、周期控制网、自由裁剪及一般 U/V 曲线网尚缺。网格质量检查不能代替精确拓扑检查。

## 2026-12-16 OCCT 有理曲面接口

- 交换组件扩充 OSG1 片体参数，接收两组夹持节点向量、次数、控制网和权重，校验缝合后连通性、面积、开放边界与自交。回归用四分之一圆柱的解析面积检查 STEP 和 IGES。此提交只增加交换组件的底层能力，建模接口和 MCP 尚待接入，原生组件验证在 Actions 执行。

## 2026-12-16 Desktop 独立草图恢复

- 三平台组件的首轮 [Actions 49691696315](https://github.com/winterlzd/openSolid/actions/runs/49691696315) 通过。新增同配置草图读取，按压缩区间、CRC、索引 ID、名称、局部句柄及坐标转换核对数据。直线、圆、圆弧、理论交点和部分关系可转为原生草图。无法验证的尺寸仅保留原标注。MCP 支持 `auto/skip/require` 及绑定文档修订的精确检查和草图分页。
- 使用 CI 编译的 OCCT 和本轮读取脚本测试。公开的 3 个 SW 2022 零件恢复 4 张草图。一个 SW 2011 零件仅恢复基体。私有 SW 2026 零件经 MCP 打开、保存重开，7 张独立草图各有一个可挤出轮廓，23 个驱动尺寸逐项修改、撤销和重做成功。精确 STEP 回读保持 1 个实体、39 个面，体积差小于 0.0001 mm³。合成记录涵盖截断、重复、失活标注、CRC 和非法坐标，模糊测试 35 秒通过。使用同一读取脚本的测试宿主与 CI 预编译 OCCT，通过 7 包竞态测试、静态检查、绑定生成、类型检查、158 项前端测试及 Chromium 文件打开、双击草图、属性提示和完成编辑回归。原始附件和衍生文件不提交。
- 仅覆盖已识别的记录布局和部分约束。5 张草图仍有自由度，不重建原零件的特征历史或曲面引用。导入件的保存实体和可编辑草图相互独立。标注布局由 openSolid 计算。没有原厂应用对照或全部版本兼容性结论。

## 2026-12-16 Desktop 离线 SLDPRT 读取

- 自有代码和文档采用 MIT，前端构建从根目录 LICENSE 生成随包声明。保留 OCCT、SLDPRT 读取库等第三方许可。
- 三平台导入统一走安装目录的独立读取组件和 OCCT。Windows 和 Linux 使用静态链接的 QuickJS-NG 核心运行内嵌脚本，macOS 沿用 JavaScriptCore。原厂导出保留 Windows COM。MCP 的 `workspace.status` 提供读取组件状态和按需参数指南。
- 本地使用前端打包的同一脚本、Bun 测试宿主及 v2.4.0 预编译 OCCT 7.9.3 组件，4 个公开样件和无效输入回归通过。三平台原生宿主、运行库随包部署由 Actions 的组件测试和打包后烟雾测试验证。无原厂应用联调。工作区私有模型不进入仓库和 CI。

## 2026-12-14 Desktop 零件命名、打开反馈与孔内阴影

- 新零件显示为 `*零件`，取消零件编号，星号不进入存储名。未命名时首次保存不预填名称。MCP 的 `workspace new` 与 `build_part` 可给出标题，首次保存指定含文件名的路径。回归覆盖反复新建关闭、空名称拒绝、显式命名、保存、撤销重做与重开。工具清单实测 8488 字节。
- 打开文件后直接应用返回的快照，合并同修订通知，移除重复适合窗口操作。零件解析、重建和导入检查在工作区锁外执行。导入件和恢复副本省去无用的保存基线编码。增加打开指示与减少动态效果适配，恢复默认设置按钮改用主题颜色。Chromium 通过模拟文件选择与修订通知、真实 Go 服务加载沉头孔板，验证单次快照、出错恢复、深色常态与悬停对比度。未实测大模型端到端耗时或人工验收原生文件对话框。
- 零件上色视图缓存主光阴影贴图，排除曲面、透明体、剖视及分析着色。俯视双孔板 WebGL 测试中，有下层实体的孔内亮区与暗区绿色通道分别为 164 和 124，另一孔与背景均为 18。视觉效果受光向和贴图精度影响，未改动几何和拾取。
- 已通过接口生成、类型检查、158 项前端测试、启用已暂存 OCCT 组件的 7 包 Go 竞态回归、浏览器交互与打包应用原生窗口及 stdio 冒烟。macOS arm64 构建、签名和 DMG 校验通过。当前工具链缺少 actool，构建跳过 AppIcon.icon 编译。

## 2026-12-14 Desktop 凸台合并与零厚度连接

- 凸台合并在包围盒初筛后使用布尔运算的三角面分类，只有实际重叠或共用面时才合并。对同一实体的共面三角形沿双邻面边追踪连通区域，跨特征一起悬停和选中高亮，仍按来源面保存引用。MCP 的 `faces` 和可解析的 `pick` 返回可选的 `planarRegion`。
- 桌面、CLI 和 MCP 几何检查区分开边和超过两个邻面的非流形边。MCP 报告数量与一个异常位置。严格模式检查单步及整批最终网格，阻止错误提交。回归用例覆盖合并、点棱接触、包围盒相交但实体分离、零厚度耳板、批处理回滚、浅斜面及同平面高亮。
- 实测 14 个特征的零件。原件一体一壳、0 开边，但耳板斜线闭合只在一条棱上接触立柱，左右合计 6 段非流形边。副本把闭合线延至基体内部后，四处厚度探针从 0 变为 18 mm，三处孔心仍贯通，0 开边、0 非流形边。精确 STEP 导出和回读均为 1 个实体、1 个壳、67 个面，体积分别为 518051.44769 和 518051.44784 mm³。隔离的浏览器 WebGL 右视点选已确认五个来源面连通高亮，孔内台阶保持未选中。
- 已运行接口生成、类型检查、158 项前端测试、启用 OCCT 的 7 包 Go 竞态测试及 macOS arm64 构建、签名校验、DMG 校验和打包应用冒烟。复用已暂存的 OCCT 7.9.3，因缺少 actool 跳过 AppIcon.icon 编译。网格检查无法识别所有符合拓扑规则的局部缺料，旧文档不自动补料。共面高亮不会改写历史面或合并 STEP 面。

## 2026-12-14 Desktop macOS 动态模糊与显示同步

- 在「设置 → 视图与投影」增加默认开启、可持久保存的动态模糊开关。旋转、滚转和平移通过相机矩阵和深度重投影做限幅采样。静止、缩放和截图走清晰绘制。高分屏导航加速独立控制。macOS 14 及以上通过窗口 CADisplayLink 合并视口请求，首选 120 Hz，无请求时暂停。macOS 本机开发与打包默认给窗口适配层开启 cgo，无原生时钟时回退到 WebKit。MCP 导航摘要增加 displayLink 和 blurredFrames。
- 本机 Apple M2、120 Hz 显示器、WKWebView 实际窗口，64 件装配在 1200×750 运动缓冲区平移，每轮连续提交 36 个带动态模糊的输入帧，三轮平均提交速率分别为 119.9、120.3、120.3 帧/秒，静止后恢复 2400×1500。测试由上一帧提交触发下一次模拟输入，排除停止后的清晰重绘。短样本受计时精度影响，不能据此保证物理呈现帧率、真实鼠标事件频率或大型模型持续性能。
- 接口生成、类型检查、157 项前端单测、7 包 Go 竞态回归、浏览器交互及打包应用冒烟通过。独立 WebGL 像素测试验证正反向平移时拖尾换边、停手及关闭后恢复清晰。macOS arm64 应用签名和 DMG 校验通过。复用已暂存的 OCCT 组件，因缺少 actool 跳过 AppIcon.icon 编译。多屏切换和不同刷新率屏幕仍待实测。

## 2026-12-14 Desktop 高级实体、曲面与 MCP 批处理

- 桌面零件编辑支持直边 2–16 点变半径圆角、按保留面指定抽壳壁厚、开放路径变截面扭转扫描，以及两个平行无孔截面的端部相切或零曲率放样。曲面页新增四边 Coons 曲面、单环平面填充、双截面 G0/G1/G2 混接和 2–16 张连通开放片体缝合。[五个可编辑样件及适用条件](desktop/README.md#高级实体和曲面样件)随仓库提供。新参数和新曲面写入 v19。
- [MCP 批处理](desktop/MCP.md#高级实体和曲面批处理)复用现有 11 个工具，支持通过 `$op1` 等引用同批先前步骤、整批试算与回滚、按需读取曲面面积和边界。无窗口调用跳过视口快照。工具列表紧凑 JSON 为 8480 字节，两次填充加缝合的试算及检查结果为 729 字节，未返回网格数组。
- 本机 macOS arm64 完成接口生成、类型检查、155 项前端单测、Go 静态检查和 7 个包的竞态回归。Chromium 交互测试覆盖视口选边创建四点变半径圆角和选面设置多厚度抽壳。应用打包、签名验证、DMG 校验、原生窗口及 stdio 冒烟测试通过。复用已暂存的 OCCT 组件，因缺少 actool 跳过 AppIcon.icon 编译。未在本机构建 Windows 或 Linux。
- 打包应用通过 MCP 试算、提交、保存五个样件，在新进程逐个重开后检查结果一致。四个实体样件均为单个封闭体，开边数为零。三片混接样件缝合后为一张开放曲面，面积约 764.42 mm²，保留一个边界环。新增几何采用 Go 网格，严格精确重建及精确 STEP / IGES 导出拒绝包含这些活动特征的历史。G2 以截面法向直拉延伸为参照。缝合要求共享边采样一致，尚无自动补缝、成实体或全局自交检测。

## 2026-12-14 Desktop macOS 视口与显示网格性能

- macOS 高分屏导航加速在大视口连续手势开始时直接使用 1 倍绘制，避免中途二次分配缓冲区。连续慢帧时，带边线上色可暂缓重算稠密曲面轮廓，保留结构边，结束或截图时恢复。MCP 的 `inspect {"what":"runtime","kind":"navigation"}` 支持单独读取提交间隔和降载状态。未采用动态模糊。
- 共享 Go 显示网格按曲面复用顶点法线，平面跳过平滑累加，逻辑边按首次出现顺序连续存储并复用三角形法线。在 Apple M2 上运行 `BenchmarkViewportTessellation`，4096 段圆柱、16384 个三角形，前后各三轮取中位数。每次 11.51 → 6.47 ms，25.34 → 18.70 MB，90799 → 16938 次分配。仅测显示网格，不含 OCCT、IPC 或绘制。
- 基于 main 的 03ee011 单独验证本轮补丁，排除同一工作区并行开发的曲面改动。接口生成、类型检查、150 项前端单测、7 包 Go 竞态回归、浏览器交互、macOS arm64 打包、签名与 DMG 校验及原生窗口回归通过。复用已暂存的 OCCT 组件，当前工具链缺少 actool，跳过 AppIcon.icon 编译。
- 原生 WKWebView 的 64 件装配平移，三轮自适应模式平均提交帧率中位数前后均约 60。软件渲染回放检查旋转降载及静止分辨率恢复。未实测大型真实模型的持续旋转或 5 万条候选边以上的曲面轮廓恢复，不能据此推断所有模型的实际显示帧率。

## 2026-12-14 Desktop 精确重建、拓扑引用、草图诊断与 macOS 零件导入

- 零件编辑增加 OCCT 形状校验、前缀复用、失败步骤定位和严格模式。精确测量及导出复用与当前历史匹配的 B-Rep。支持部分终止条件、解析薄壁、凸台阵列与整组实体操作。保留 Go 预览和不支持特征的自动回退，状态栏提示来源及原因。只在面与边可唯一对应时使用原生三角化。严格模式或需要持久化轮廓重排时写 v18。
- 可追踪的拉伸侧壁保留草图图元身份。重建区分根因和受阻节点，编辑、回退、撤销和重做先试算，拒绝过期任务。引用修复按历史位置筛选候选，支持同一引用方同时替换和预览。复杂拓扑分裂仍须用户选定。草图求解增加输入校验、失败恢复、成组冲突定位、部分冗余和图元活动度诊断。计算超限时标明诊断不完整。
- macOS 在本地读取可识别的 SLDPRT 保存实体，经中间 STEP 和 OCCT 验证后创建独立零件。支持另存及离线重开，不恢复原厂特征树或配合，不提供 macOS 原厂格式写回。无实体、配置歧义、边界不完整或不通过校验时明确拒绝。使用固定版本的 Apache-2.0 读取库，许可与 NOTICE 随包提供。MCP 继续保留 11 个工具，新增能力见 [MCP 说明](desktop/MCP.md#精确重建和持久引用)。
- 本机 macOS 已验证普通及启用旧版 OCCT 时 7 个包的全量竞态回归、Go 静态检查、接口生成、类型检查、145 项前端单测、浏览器交互及应用打包。修复了 macOS 的 Control 追加选择链手势，球面接缝修复通过 374 面零件的直接读取验证。使用 4 个 SW 2011 / 2022 公开样件检查导入、源文件保护、另存、重开及精确导出。旧组件只能提供精确测量，新增原生检查点与整组实体运算由新组件回归覆盖。未进行 Windows SOLIDWORKS 原厂联调。
- 首轮三平台 Actions 在同一装配关联测试中发现 OCCT 圆柱轴向与原特征相反。本机用 OCCT STEP 往返复现，保留特征轴向后通过原装配及正反向圆柱测试，未放宽容差。普通配合拖动改为先验证再提交，拒绝失效配合且允许修复后重试。
- macOS 导入新增闭合交线方向、直纹面圆截线和受限混接面拟合，缓存不可变样条的区间系数及投影搜索点。用本机打包应用对 18 个额外零件文件执行只读检查，16 个成功导入、另存、重开和精确量检查，另 2 个未检出实体面，均未改动源文件。该组非仓库样本不随安装包分发。公开立方体导入后断开源文件，重开、切孔、撤销、重做和 STEP 回读通过。前端单测增至 149 项。新增 MCP 按需查询示例，无额外工具。

## 2026-12-14 Desktop 零件交换

- 文件菜单、Go 服务和 MCP 的 `workspace.open` / `export` 接入 `fcstd`、`sldprt`、`f3d`。通过 OCCT 和临时精确 STEP 交换最终几何，导入产生独立零件，导出回读检查实体数量、体积、面积及独立曲面面积，原子替换前校验文档修订号。详见 [Desktop 说明](desktop/README.md#freecadsolidworks-与-autodesk-fusion-零件交换)。
- 已用 macOS arm64 安装包内的程序经 stdio 往返 FreeCAD 官方 PartDesignExample 和[偏置方块](desktop/testdata/exchange/placed-box.FCStd)。初版 ZIP 延后写入长度导致 FreeCAD 读到空形状，改写本地条目头并加入回归。FreeCAD 26.3 检查两例均为有效单实体，包围盒一致。前者体积约 531.732788 → 531.732819 mm³，方块保留 825 mm³，旋转 45° 和平移后重心回归通过。
- 已通过常规和启用 OCCT 的 `go test -race ./...`（7 包）、偏置方块定向往返测试、`go vet ./...`、`bun run generate`、`bun run typecheck`、141 项前端测试和 `bun run build`。调整了超出 MCP 预算的说明。签名与 DMG 校验通过。首次打包应用测试遇到并行 OCCT 测试创建的临时目录，隔离测试临时目录后原生窗口与 stdio 均通过。缺少 actool，沿用传统图标。
- 限制包括单个可见顶层 FreeCAD 结果，不恢复特征树、外链和约束。Fusion 仅通过加载项模拟接口与本地协议回归，Windows SOLIDWORKS 的 VBScript / COM 需实机验证。两项均为实验性集成，未实测原厂文件。未接入 SLDASM、SLDDRW 和 F3Z，装配继续使用精确 STEP。

## 2026-12-14 Desktop v2.4.0 选环、装配绘制和数值复核

- 桌面打包配置、前端包及 MCP 服务版本同步到 2.4.0。MCP 协议版本、Python SDK 版本及文档格式保持原值。上批 [050008a 三平台打包和启动验证通过](https://github.com/winterlzd/openSolid/actions/runs/49291938889)。
- 实现零件模型的选择环、切换相邻面、解析相切组和草图整组投影。修复快速切前视、适合窗口、右键取边时误用过渡姿态。世界射线、孔位与盲孔钻尖检查、成组投影可按需调用，支持试算查孔。参见 [MCP](desktop/MCP.md#从世界射线和孔位查找异常)。
- 重复装配件合并绘制，选中、临时隐藏单面和剖切回归均检查绘制次数及图像差异。高分屏平移和触控板缩放在低帧率下推迟静止帧恢复，减少缓冲区反复切换。见[实测数据和复现方法](docs/solidcraft-gap.md#可复测的性能结果)。
- Linux 已执行 `bun run generate`、`bun run typecheck`、`bun test ./tests`（141 项）、`OPEN_SOLID_ASSEMBLY_FRAMES=60 bun run test:interactions`、`go test -race -count=1 ./...`（7 包）、`go vet ./...`、Python SDK（9 项和真实 HTTP 工作区联调）及官方 MCP Python 1.29.0 的 stdio 和 HTTP 互操作检查。桌面包与本机视口在 Actions 验证。

## 2026-12-14 Desktop 连续圆弧、选择工具、正交导航与独立 MCP

- 在 [d664a41](https://github.com/winterlzd/openSolid/commit/d664a412a3d2669b68f35d26e7793814cd960aa4) 后修正 macOS arm64 剖面测试。逐段检查有料区间的数量、顺序和两端坐标，允许 10⁻⁹ mm 浮点误差。原回归中 −4 和 −3.9999999999999996 被判为不同。
- 草图相切弧可以从直线、弧、开放样条端点按意图续接切向或法向，保留重合和方向关系。手绘和 MCP 追加先在独立草图副本求解，失败保留原几何及 ID 序列。选择链共用轮廓端点容差。选择其他、F5 过滤、F6 暂停、Ctrl 框选追加已覆盖二维草图。模型过滤可选顶点、边线、面和基准面。未覆盖所有工程图标注过滤、选择闭合模型边线环或复杂曲率约束。
- 默认正交，可切换透视。装配快照对同一内核局部几何用 `geometryOf` 共享。实例姿态、材质、选中和临时隐藏独立。界面悬停按视口与实例变换缓存投影。高分屏回放测量提交间隔，见[基线、参数与官方操作参考](docs/solidcraft-gap.md)。Hosted WKWebView 与实体 Mac 的配对测量需分别解释。
- 桌面可执行文件新增 `--mcp-stdio` 和 `--mcp-http`，独立工作区不自动恢复。`--gb-views` 显式开启国标习惯。文本配置可按需读取草图点、线段、尺寸和关系，`select_chain` 返回有序 ID 及分支，投影拾取可返回多层面。默认仍为 11 工具，文本配置 7 工具。见[独立进程和按需查询](desktop/MCP.md#启动独立建模进程)。
- 本地 Linux 运行 `bun run generate`、`go test -race -count=1 ./...`、`go vet ./...`、`bun run typecheck`、Python SDK 单测及 HTTP 联调。原生可执行文件及应用包的验证由 GitHub Actions 执行，打包测试会先在监听端口被占用时通过标准输入输出完成建模。

## 2026-12-14 Desktop 草图输入、国标视图、高分屏导航与纯文本 MCP

- [SolidCraft 对照和官方操作依据](docs/solidcraft-gap.md)记录范围、测试步骤和剩余差距。复现连线时端点抖动误切弧，按离开、回到端点、再次移出的顺序切换。连续线、相切弧、闭合与拖放采用实际图元 ID，撤销或失焦清理未完成输入。增加快速捕捉、线方向与驱动尺寸输入、三点中心矩形、中点线、圆弧槽和共用的 `anchors`。单线方向角支持跨零、负角与转半圈。窄窗口约束命令栏宽度，关系图标避让尺寸。
- 偏好默认侧视为右、新图纸第三角法。国标习惯使用 −X 左视面、新图纸第一角法。显式支撑、旧图纸、已有引用继续按原方向。第三角法排版为标题栏预留高度，减少不必要的比例缩小。
- 导航复用显示数据，合并高频输入，对大网格用保留原面片序号的 BVH。新增高分屏导航开关，静止恢复清晰度。Linux 软件图形回放双倍像素比下开关各 34 个帧间隔，平均值分别 65.7 / 92.2 ms。该结果不能外推到用户的 Mac 或与 SolidCraft 的同机差距。
- MCP 默认仍为 11 个工具，`?profile=text` 提供 7 个工具。`inspect` 支持 `views`、`section_view`、`pick`、分页及可复用下一步参数。批量 `dryRun` 在隔离工作区求解，`sketch move` 支持预览和一次提交。Python SDK 保持真实版本号。试算、回读与拾取通过 HTTP 和 SDK 验证。截面与投影来自离散几何，开放截面不报告面积。
- Linux 已运行 `bun run generate`、`go vet ./...`、`go test -race -count=1 ./...`（7 包）、`bun run typecheck`、`bun test ./tests`（123 项）、`bun run test:interactions`（包含 Web 构建、浏览器与临时 Go 工作区）、Python SDK 单元测试（9 项）及 `TestPythonMCPInteractions`。Windows、Linux 和 macOS 原生打包由 Actions 执行。

## 2026-12-14 Desktop 建模改型、视口拾取与标注交互

- 修复按平面终止的拉伸：按当前历史重新定位目标拓扑，而不是沿用第一次点选的坐标。目标丢失、方向不成立或下一面未命中时不再生成兜底实体；并行平面直接定深，倾斜平面保留端盖标识。旧文件没有拓扑标识的平面仍按其存储坐标解释；本次没有实现通用曲面终止或扩展精确 STEP 的特征覆盖。
- 服务入口回归：目标高度从 10 改为 18 mm，变更前两实体总体积为 7290 mm³（小凸台仍是 10 mm）；回归断言改为 7362 mm³、撤销/重做及保存重开均正确。另一合成带孔安装板样件贯通配合和工程图：板厚增加 6 mm，应同时更新上方零件及剖视高度、支持撤销/重做和重开 PDF；可用 OCCT 时追加精确 STEP 回读。
- 静止视角下复用线框拾取的投影；相机或画布改变时重算，遮挡判断继续按当次结果。Linux、2 万条边和 2 万个顶点的合成场景，三组交替测量中位：边拾取 2.958 → 0.121 ms，点拾取 1.755 → 0.086 ms。这是拾取微基准，不是整机帧率，也不代表相机连续移动或高遮挡场景。
- Linux 工作区加强当前工具、选中节点和键盘焦点的显示；修复智能尺寸输入框误出现在工具栏、以及短尺寸换算后被误四舍五入为 0 的问题。原生 WebKitGTK 中点击放置并录入 60 mm 验证，不依赖仿真或新增渲染功能。

## 2026-12-14 Desktop Linux 原生交互、求解分配与打包基线

- 基线 `02678de`：从 Actions 解包 Linux amd64 产物，在 Debian 13（glibc 2.41）的 Xvfb / WebKitGTK 软件渲染窗口实际点击前视基准面、画线、自动水平、输入 60 mm 驱动尺寸，并用 Ctrl+Z / Ctrl+Shift+Z 检查尺寸撤销、重做。服务端草图读数与视口一致。
- 精确几何包在 Debian 13 复现动态加载失败：源码构建基线的两份 OCCT 库需要 `GLIBC_2.43`，应用窗口能打开但不能据此确认精确几何可用。Linux 打包固定到 Ubuntu 24.04，并按镜像区分 OCCT 缓存；产物名称不变。需用新 Actions 产物在 Debian 13 复测精确 STEP。
- 按 Phase 0 Linux 验收与求解性能边界继续推进：LM 的稠密雅可比与法方程矩阵在一次迭代流程内复用，填算之前清零，不改方程、容差或诊断。Linux 现有 256 变量矩形—梯形拖动基准（不重算诊断，3 次交替运行中位数）从 7.67 ms / 6.70 MB 降至 3.78 ms / 1.40 MB；240 变量相切弧链从 31.40 ms / 6.99 MB 降至 17.52 ms / 1.31 MB。数字是求解器微基准，不代表帧率，不推定真实 GPU 或其他发行版结果。
- 本地前端 70 项、TypeScript 和 Web 构建通过；变更后的全部 Go 包测试通过。软件渲染仅能代表本次 X11 环境，系统文件选择器、Wayland、真 GPU 和新打包产物仍待验证。

## 2026-12-13 Desktop 草图组合吸附和关系去重

- 已实现画线时方向和接触共同推断，交点同时关联两条直线，连续画线不继承上一段方向。首个自由起点在小角度与吸附范围内可跟随点目标微调。自动关系按位置优先逐项试算，重复手动关系复用已有定义，较强关系可以替代冗余自动关系。MCP 两个草图入口支持 inferred 数组及自动关系标识查询。
- 已验证投影边竖直、斜边水平、圆周、双线交点、转折连续画线、固定起点保护、同一关系反选去重、中点替代点在线上及撤销重做。go test -race ./...、bun run generate、bun run typecheck、70 项 Bun 测试通过，macOS arm64 构建完成，actool 不可用，保留传统图标。
- 边界包括真实窗口手感尚未人工验收，互斥候选不强行附加，旧文档已有冗余不批量清除。驱动尺寸仍由原有尺寸和修复工具处理。

## 2026-12-13 Desktop 拉伸与切除选区

- 已实现普通拉伸／切除的封闭区域点选、修饰键多选、属性管理器勾选及同平面独立草图合选。新建同心圆切除默认内圆，凸台默认外环。旧特征保留原填充。MCP 支持选区查询及批处理。
- 已验证内圆与外环切除体积、非破坏预览、选区编辑撤销重做、区域合并、跨草图坐标变换及非共面／重叠拒绝。Go 竞态测试、TypeScript 检查、66 项 Bun 测试通过。macOS arm64 构建、签名校验与 DMG 校验通过。本机缺少 actool，跳过新版 AppIcon.icon 编译，包内保留 icns。
- 真实窗口连续点选尚未人工验收。跨草图合选及组合线链显式选区暂限网格，复杂相交轮廓、线链拓扑变化后选择保持仍有边界，详见 desktop/README.md。

## 2026-12-13 Desktop 剪裁接点、基准面与实体面草图

- 剪裁保留仍存在的端点重合，切口处已有的点曲线关系复用原 ID 转为端点重合。手动重合会替换被端点连接涵盖的点曲线方程。用户 R120 恢复副本上验证两个切口连接仍在，重复添加不会新增关系或冗余。
- 空零件默认显示三基准面。有草图或实体后默认隐藏，选草图支撑时临时显示，视图菜单可按文档覆盖默认。圆和圆弧中心在悬停弧身后显示约 1.8 秒，选中之后持续可见。
- 修正正交相机比较模型边点遮挡时使用的深度。实体面草图可通过「转换实体引用」选取面、边、顶点，顶点由源边端口关联。绘图优先捕捉投影，圆可引用投影顶点或与支持的投影边相切。已验证箱体面上的投影、直线和圆约束、顶点保存重开，以及 64 项前端测试和 TypeScript 检查。
- 已通过 `go test -race ./...`、macOS arm64 打包应用冒烟与 DMG 校验。真实窗口的连续鼠标交互仍待人工复核。

## 2026-12-13 Desktop 草图圆弧剪裁

- 圆弧剪裁将保留端点的关系迁移到对应弧段，两个保留段共享圆心和半径。可点击或划过待删段。再次剪裁时可清理与其保留段完全重叠的无约束旧副本。求解后切口无法保持时回滚，未命中不写入撤销记录。
- 在用户草图恢复副本上复测 R120 圆弧，原有端点约束让旧版弧段回弹，并留下 9 段重叠副本。新版点击及划线剪裁均移除目标弧段和重叠副本，保留半径及外端连接。原文档未写入。MCP 单步和批处理有剪裁与撤销回归，并覆盖约束恢复切口时拒绝提交。
- 已通过 60 项前端测试、TypeScript 检查、`go test -race ./...`、macOS arm64 打包应用冒烟与 DMG 校验。恢复副本通过内核回归验证，真实窗口鼠标操作待人工复核。

## 2026-12-13 Desktop 圆弧吸附与混选重合

- 端点与弧身混选时，「重合」按点在圆弧上求解；两个显式点仍使用点点重合。拖动可吸附到实际弧段，放置时固定目标并在捕捉容差内求解已有约束。已由原约束确定的点曲线接触不会再写入。
- 在用户草图恢复副本上复测 R120 圆弧与两条带水平关系的直线。两端分别通过手动重合和模拟拖动求解，圆弧位置保持，诊断只保留原有的共线冗余。原文档未写入。前端交互和 MCP 另有合成样例回归，已通过 59 项前端测试、TypeScript 检查、`go test -race ./...`、macOS arm64 打包应用冒烟与 DMG 校验。真实窗口中的鼠标拖动仍待人工复核。

## 2026-12-13 Desktop 草图端点拖动吸附

- 拖动端点会排除端点所属图元，吸附到附近的其他线段。松开时验证端点确实落在线段范围内，保存「点在线上」关系，并与本次拖动合并为一次撤销。
- MCP 单步与批处理支持 `pointOnLine` 的 `requireTouch`。回归覆盖自身吸附干扰、松开前离开目标、线段延长线拒绝、重复关系，以及拖动和关系的一步撤销／重做。已通过 58 项前端测试、TypeScript 检查、`go test -race ./...`、macOS arm64 打包应用冒烟与 DMG 校验。真实窗口中的鼠标拖动仍待人工复核。

## 2026-12-13 Desktop 2D 草图标注、点选与轴向约束

- 智能尺寸选中圆弧后可在放置前右键切换半径、直径、弧长。半径线连接圆心和实际弧段，弧长标注使用偏移弧及两端延伸线。Command 点选在视口逐点高亮，重复点击可取消单个点。
- 水平和竖直关系使用所选直线的两个端点求解，并兼容旧文档中同时存有首端点和直线引用的关系。MCP 单步与批处理共用求解逻辑，草图摘要可读取尺寸对应的 `arcId`。
- 已通过 57 项前端回归、TypeScript 检查、`go test -race ./...`、macOS arm64 打包、应用签名、DMG 校验和独立临时目录中的打包应用冒烟测试。三项修复有自动回归，截图中的完整操作序列仍待人工复核。

## 2026-12-13 Desktop MCP 小模型调用与纠错

- 已实现常用字段别名、嵌套轮廓及孔阵列参数诊断、按需指南与错误示例、语义贴面、世界坐标基本体、圆角板和孔阵列。单步及整批可选严格检查，批处理失败报告此前的包围盒和成功步数。基本体、特征、批处理和撤销可核对文档及修订号。使用方法见 [MCP.md](desktop/MCP.md#小模型接入与参数纠错)。
- 已验证 `go test -race ./...`、`bun run generate`、`bun run typecheck`、`bun test tests/render_ai_panel.test.ts`（16 项）和 macOS arm64 `bun run build`。HTTP 回归直接执行 `model_part` 三步示例，检查单实体、体积、严格回滚、部分保留和过期撤销拒绝。实测 `tools/list` 默认 11 项 8307 B，part 9 项 9834 B。应用签名和 DMG 校验通过。
- 验收边界包括 AI 面板模块只做模拟 Provider 测试，未接入主界面，未测真实小模型成功率。几何告警依赖总体积和实体数量，无法逐孔判断命中。构建沿用暂存 OCCT，当前工具链缺少 actool，应用包保留 icns 图标。

## 2026-12-13 Phase 1/3/4 核心能力与生态建设（OSBM/OSW1/基准集、Command Registry/CLI/Python SDK、GLB/URDF/渲染/AI 面板）

- 已实现 —
  1. **Phase 1 Go 侧内核基建与 72 项基准集**：
     - [osbm.go](desktop/internal/exchange/osbm.go)（含 `osbm_test.go`）：实现 `OSBM` v1 小端二进制网格 + 去重 UTF-8 字符串表 + `FaceGroupRecord`/`EdgeGroupRecord` 编解码（支持 `f32` GPU 与 `f64` 精确坐标模式）。
     - [session.go](desktop/internal/exchange/session.go)（含 `session_test.go`）：实现 `OSW1`（`0x3157534F`）常驻会话客户端与 `SessionManager`（`OpenSession`/`CloseSession`/`SetBaseBRep`/`EvalHistory`/`CancelRevision`/`ExportSession`/`Shutdown`、进程崩溃自动重启、隔离临时工作目录清理，及对不支持 `--session` 的旧版 `opensolid-occt` 的单次调用平滑降级）。
     - [topo_history.go](desktop/internal/cad/topo_history.go)（含 `topo_history_test.go`）：实现 `TopoHistoryDelta`（`Modified`/`Generated`/`Deleted`）、`ComposeDeltas`、`Tessellation.RemapRefs` 与 `RemapSupportRefs`（1-to-1 自动重映射、1-to-N `support_split` 候选、删除 `support_missing`）。
     - [kernel_case_test.go](desktop/internal/exchange/kernel_case_test.go)：新增 72 项精确几何基准用例（66 个零件 + 6 个装配体，覆盖多实体、圆角、倒角、抽壳、管道、直纹放样、样条拉伸/旋转、钣金等），实连已暂存 OCCT 7.9.3 验证 STEP/IGES 往返体积相对误差 `< 1e-8` 及精确质量/质心一致。
  2. **Phase 3 统一命令体系、无头 CLI 与 Python SDK**：
     - [registry.go](desktop/internal/command/registry.go) 与 [builtin.go](desktop/internal/command/builtin.go)（含 `registry_test.go`）：实现统一 `CommandSpec` 注册表、参数校验、事务包装与 `ifRevision` 乐观并发检查，覆盖零件、草图、装配与工程图内置命令。
     - [main.go](desktop/cmd/opensolid-cli/main.go) 与 [commands.go](desktop/cmd/opensolid-cli/commands.go)（含 `main_test.go`）：实现无头 `opensolid-cli`（`build`、`inspect`、`export` 含单/全配置批量及 `glb`/`urdf`、`check`、`drawing`、`commands`）。
     - [sdk/python](sdk/python/opensolid/__init__.py)：零第三方依赖 Python SDK（`OpenSolidClient` 对接本地 `http://127.0.0.1:1206/mcp` 全 11 个工具并自动维护 `ifRevision`，`OpenSolidCLI` 封装无头 CLI 与配置变型批处理）。
  3. **Phase 4 现代交换格式、切片直连、渲染工作区与 AI 面板**：
     - [gltf.go](desktop/internal/exchange/gltf.go) 与 [urdf.go](desktop/internal/exchange/urdf.go)（含对应单测）：实现 glTF 2.0/GLB 二进制双向交换（保留节点层级、刚性变换与 PBR 材质）与 URDF 导出（`<link>` 质量/惯量/视觉/碰撞网格 + 树形拓扑无环 `<joint>` 映射），并接入 [service.go](desktop/service.go)、[service_exchange.go](desktop/service_exchange.go)（含 `SendToSlicer`/`ExportForSlicer` 3MF/STL 切片软件暂存与启动检测）、[ui.ts](desktop/src/ui.ts) 与 [main.ts](desktop/src/main.ts)。
     - [sketch_import_repair.go](desktop/internal/cad/sketch_import_repair.go)（含单测）：实现 2D DXF/SVG 草图导入单位换算（`mm`/`cm`/`m`/`in`）、端点吸附自动闭合、去重与绕向归一化。
     - [render_workspace.ts](desktop/src/render_workspace.ts)、[ai_panel.ts](desktop/src/ai_panel.ts)、[render_ai.css](desktop/src/render_ai.css)（含 [render_ai_panel.test.ts](desktop/tests/render_ai_panel.test.ts)）：实现独立 PBR 材质预设与工作室光照/地面接触阴影/1080p·4K 出图控制器，以及支持 OpenAI/Anthropic/Gemini/Ollama 并带 `ifRevision` MCP 桥接保护的内置 AI 助手面板原型。
- 已验证 — 在 `dd65cf6` 上完成全量验证：`bun run generate` 一致；`bun run typecheck` 通过；`bun test ./tests` 11 个文件 48 项测试（490 个断言）全通过；`bun run build:web` 通过（57 模块）；`go vet ./...` 通过；`OPEN_SOLID_OCCT_WORKER="$PWD/resources/darwin-arm64/occt/opensolid-occt" go test -race -count=1 ./...` 全 7 个 Go 包全部通过（`desktop` 71.501s、`cmd/opensolid-cli` 5.420s、`internal/cad` 29.993s、`internal/command` 1.442s、`internal/exchange` 142.948s、`internal/formula` 1.296s、`internal/mcp` 1.409s）；`python3 -B -m unittest discover -s sdk/python/tests -v` 8/8 通过；`bun run build` 生成 `openSolid.app`（78.1 MB）与 `opensolid-0.6.0-arm64.dmg`（25.1 MB），通过 `codesign --verify --deep --strict`、`hdiutil verify`（`VALID`）及 `OPEN_SOLID_TEST_PACKAGED=1 TestPackagedDesktopSmoke`（19.32s）。
- 边界与待办 — 本轮未修改 C++ `desktop/geometry/*.cpp`（本地 `/Volumes/Software2` OCCT 7.9.3 头文件盘未挂载），故 `opensolid-occt --session` 服务端、OCCT 精确 HLR（Phase 2）及 `BRepTools_History` C++ 端发射待挂载 OCCT 编译环境后实施；`render_workspace.ts` 与 `ai_panel.ts` 已作为独立模块完成实现与单测，待后续挂载主工作区入口并结合真实窗口人工验收；原有工作区未提交的前端文件（如 `viewport.ts` 等）保持原样未改动。

## 2026-12-13 Phase 0 基线固化、双轨透明化与 CI 门禁（附 Phase 1 架构设计）

- 已实现 —
  1. **六模块样件与回归**：在 [desktop/testdata/phase0](desktop/testdata/phase0) 新增 6 个端到端样件（`sketch3d-pipe-frame.osd`、`sketch2d-adv-plate.osd`、`weldment-frame.osd`、`.osa` v5 `assembly-cut-fasteners.osa`、`.osdrw` v10 `drawing-adv-views.osdrw` 与 `drawing-weldment-cutlist.osdrw`），并在 [phase0_acceptance_test.go](desktop/phase0_acceptance_test.go) 与 [phase0_ui.test.ts](desktop/tests/phase0_ui.test.ts) 补齐六模块创建/撤销/重做/错误回滚及 `.osd` v1–v17、`.osa` v1–v5、`.osdrw` v1–v10 向后兼容（含篡改低版本拒绝）自动化回归。
  2. **双轨特征提示与导出透明化**：新增 [exact_capability.go](desktop/internal/cad/exact_capability.go)（及 [exact_capability_test.go](desktop/internal/cad/exact_capability_test.go)）按真实 OCCT 能力将零件与装配特征分类为 `exact` / `mesh_only`，通过 [service.go](desktop/service.go) 与 [service_exchange.go](desktop/service_exchange.go) 透出 `ExactReadiness` 与特征级能力状态；前端 [ui.ts](desktop/src/ui.ts)、[main.ts](desktop/src/main.ts)、[style.css](desktop/src/style.css) 在特征树与状态栏 `#stat-exact` 显示“OCCT B-Rep 就绪 / 含 N 个仅网格特征”标识，并在存在仅网格特征时于 STEP/IGES 导出前弹出非静默确认与阻断提示。
  3. **跨平台 CI 与冒烟清理门禁**：升级 [.github/workflows/desktop.yml](.github/workflows/desktop.yml)（拆分 Windows/macOS/Linux 独立严格前端检查步骤、在 Linux 与 macOS 均开启 `CGO_ENABLED=1 go test -race -count=1 ./...`），并在 [package_smoke_test.go](desktop/package_smoke_test.go) 增加隔离临时目录泄漏检查、端口释放验证以及 `.osd` v17 / `.osa` v5 / `.osdrw` v10 往返校验。
  4. **Phase 1 架构设计完成**：已产出常驻 `opensolid-occt --session` 协议（`OSW1` 二进制帧、按 `docRevision` + `feature_uuid` + `inputDigest` 缓存 `TopoDS_Shape` 与前缀增量重建、`Message_ProgressIndicator` 过期取消）、`OSBM` v1 二进制网格/TopoID 流与 `BRepTools_History` 谱系回写 `internal/cad/topo.go` 规格。
- 已验证 — 合入 `main`（`aad2eb2`）后在 macOS arm64 完成全量验证：`YAML.load_file(".github/workflows/desktop.yml")` 通过；`bun run generate` 一致；`bun run typecheck` 通过；`bun test ./tests` 10 个文件 38 项测试（340 个断言）全通过；`bun run build:web` 通过；`go vet ./...` 通过；`TestMCPTokenEfficiencyAndBudgets` 通过（`tools/list=8005B <= 10240B`）；`OPEN_SOLID_OCCT_WORKER="$PWD/resources/darwin-arm64/occt/opensolid-occt" go test -race -count=1 ./...` 全 5 包（`desktop` 146.944s、`internal/cad` 65.747s、`internal/exchange` 149.372s、`internal/formula` 1.373s、`internal/mcp` 1.533s）全通过。
- 仍待验收 — 原生窗口 `OPEN_SOLID_TEST_PACKAGED=1 TestPackagedDesktopSmoke` 及连续人工交互验收、Windows/Linux GitHub Actions 跑批，以及 Phase 1 常驻 OCCT 编码实现待下一阶段推进。

## 2026-12-12 Desktop 移植合入：草图原点投影/MCP 压缩、3D 草图、高级零件、工程图详图、装配标准件与焊件

- 已实现 — 在保留 `version2`（`3e76760`）全部 OCCT 精确几何、制造、装配、工程图与交换能力的前提下，按序合入 6 个功能模块：`3c8d4b9`（实体与开放曲面平面草图全局原点投影及 `flattenMCPParams` 工具模式压缩）、`1257801`（3D 草图与 2D 草图抛物线/圆锥曲线/部分椭圆/中心点圆弧槽/文字/分割/动态镜像/变换/草图块/完全定义）、`57073a2`（螺旋/投影/组合 3D 曲线、边界/曲线阵列/草图阵列/分割线/螺纹/圆顶/包覆/多实体操作/非均匀缩放/变半径与完全圆角、12 种标准材质库、拔模/斑马纹/曲率评估，并统一 2D 草图、3D 草图与 3D 曲线作为扫描/放样路径与引导线）、`188cffe`（工程图辅助/断裂/剪裁/局部剖/交替位置视图、阶梯/半剖/旋转剖、切线模式、剖面线、纵坐标/倒角标注、模型项目导入、焊接/孔标注/中心线/孔表/修订表及 SVG/R2007 UTF-8 DXF/矢量 PDF 导出）、`c4433be`（ISO/GB 标准件库、装配体切除与孔系列、镜像/替换/随配合复制/特征驱动阵列、间隙与孔对齐检查及轮廓中心/槽口/铰链/线性耦合配合）、`c1c346c`（焊件结构构件型材库、修剪延伸、顶端盖、角撑板、切割清单与工程图切割清单表）。同时在服务快照与 MCP 检查路径补充锁内深拷贝，避免释放互斥锁后共享可变切片或指针。
- 已验证 — macOS arm64 复用 OCCT 7.9.3 缓存重建暂存 `opensolid-occt` 及 27 个运行库；`cd desktop && bun run generate`、`OPEN_SOLID_OCCT_WORKER="$PWD/resources/darwin-arm64/occt/opensolid-occt" go test -race -count=1 ./...` 全 5 包（`desktop` 174.99 s、`internal/cad` 101.45 s、`internal/exchange` 184.07 s、`internal/formula` 1.44 s、`internal/mcp` 1.58 s）、`go vet ./...`、`bun run typecheck`、`bun run build:web` 均通过。MCP `tools/list` 保持 11 项、8,135 字节（约 2,033 tokens，低于 10,240 字节上限，零原始网格数组）。`bun run build` 生成 `openSolid.app`（67.5 MB）与 `opensolid-0.6.0-arm64.dmg`（17.5 MB），通过 `codesign --verify --deep --strict`、`hdiutil verify` 及 `OPEN_SOLID_TEST_PACKAGED=1` 的 `TestPackagedDesktopSmoke`（24.57 s，确认 `occt:true` 与 67 项原生视口状态检查）。
- 仍待验收 — 六个新增移植模块的完整前端交互仍待真实桌面窗口人工逐项验收；新增网格类特征（如边界、圆顶、包覆、焊件结构构件、装配体切除）尚未接入 OCCT 精确 B-Rep 导出。Windows 与 Linux 仅在 GitHub Actions 验证。

## 2026-12-12 Desktop R6 表面粗糙度、图框与工程图 DXF

- 已实现 — [安装板表面要求](desktop/testdata/r6/surface-finish.osdrw)展示四个二维关联粗糙度符号、六个既有基准及公差框和六个尺寸。普通投影视图支持 Ra/Rz/Rq/Rt、上下限、纹理、全周、工艺与余量。添加、编辑、拖动、改挂、删除和撤销均经服务端校验。仅含粗糙度时才需要相应的 v10 格式。标题栏、投影符号及图框分区共用纸面布局。图纸 DXF 调整为 R2007 UTF-8，补充图层表、实体所有者、文字方向与对齐、单位和完整标题栏。MCP 沿用 `drawing.control`、`inspect`、`update_sheet`，支持预览、过期保护和标题字段局部编辑。
- 已验证 — macOS arm64 重新生成绑定、类型检查、26 项前端测试、带 OCCT 的全包竞态测试与 vet、打包、应用签名和 DMG 校验均通过。原生包窗口检查 19.58 s，4 个视图、6 个尺寸、10 → 9 → 10 个标注，其中粗糙度 4 → 3 → 4。Chromium 实连 Go 服务操作了标注、重挂、无效精度、输入焦点、撤销和标题栏投影视角切换。核对矢量 PDF、SVG，ezdxf 1.4.5 对四份图纸均报告 0 错误、0 修复，读回中文、10 个标注箭头和竖排尺寸角度。工具清单 11 项，10213 字节。
- 仍待验收 — 仅单参数二维符号，不验证实际工艺或表面质量。中文字体和长文本的外部 CAD 打印效果需在目标软件核对。Windows 与 Linux 仅在 GitHub Actions 构建。本批结果以新提交为准，[前批样条面积修复](https://github.com/winterlzd/openSolid/actions/runs/49049711666)已通过三个平台。

## 2026-12-12 Desktop R2 样条面积的远原点回归

- [三平台首轮验证](https://github.com/winterlzd/openSolid/actions/runs/49049193406) 在 Windows 与 Linux 上发现 `TestSplineBezierSignedArea` 改变积分原点后的差为 1.751×10⁻¹¹ mm²。将极点叉积分拆为相对首点的弯曲部分和相对原点的弦三角形，避免远坐标乘积相减。保留 10⁻¹¹ mm² 的原阈值，新增沿弦移动至 10¹⁸ 仍保持抛物线面积的反例。
- 本地 macOS arm64 原用例差值 8.527×10⁻¹³ mm²，与四点 Gauss 积分一致。类型检查、全包竞态测试和 go vet 通过。其他平台修复结果以重跑为准。

## 2026-12-12 Desktop R2 样条精确实体与双向旋转

- 已实现 — 草图闭合样条及开放样条、线弧、孔组合的精确截面。三次 Bézier 段按原有向心插值构造，单独计算包围极值、净面积、相交与包含。显示、拾取和预览使用同一向心插值规则。OCCT 负责拉伸、旋转、切除和导出回读。旋转面板可选直线或中心线、两侧对称、双向角度。MCP 复用 `create_feature`、`build_part`、`check_profile`、`inspect` 与 `export`。截面检查不替代整件重建。
- 已验证 — [凸轮盘](desktop/testdata/r2/cam_disc_spline.osd) 和[手柄](desktop/testdata/r2/handle_profile_spline.osd) 四个配置对照独立积分结果，含体积、质心、惯量与 STEP、IGES 回读。Chromium 接本机服务，实际点击闭合六点样条、双击结束开放样条、选择及切换自定义轴线、编辑 127° + 25° 为对称总角度 76° 后体积减半、撤销恢复，切换样件配置均通过。
- 独立回归 — Antigravity 在受限副本补充测试，修复旋转轴缺失／非有限值、完整旋转体回读积分与大坐标 IGES 精度。重跑 186 项旋转网格及失败恢复、2620 项相交／绕数检查、27 个样件 108 次交换进程均通过，后者体积最大相对误差 5.782×10⁻¹¹。此记录针对测试样本。
- 本地验证 — macOS arm64 使用已缓存 OCCT 7.9.3。绑定生成、类型检查、26 项前端测试、全包竞态测试、go vet、桌面安装包签名及 DMG 校验通过。包内应用 WebGL 启动与 IGES 凸轮盘回读通过。前版 `0110d71` 的 [GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/49046759566) 三平台通过。本轮其他平台以独立分支新工作流为准。
- 边界 — 视口和普通测量仍采样，精确截面限单外环与直接内孔，合计最多 2048 段。精确样条旋转不允许接触轴线。未实现自由 NURBS 编辑、通用样条倒圆、样条曲面加厚或文字精确建模。

## 2026-12-12 Desktop R5 装配限位与滑套、铰链定位

- 已实现 — 装配支持限位距离、限位角度。配合面板、树、移动滑块和 MCP `assembly.mate/update_mate/inspect/drive_mate` 共享上下限、几何读数、剩余行程与自由度。端点允许退回，区间收为一点时锁定。预览不提交，定位失败整次回滚。耦合的齿轮、齿条、螺旋按转角细分，处理可识别直线导向与偏心单轴铰链的禁区跨越。含限位的装配体至少为 v5，工程图至少为 v9。
- 已验证 — [滑套](desktop/testdata/r5/limited-slide.osa)起点 20 mm，行程 5–40 mm。[摆板](desktop/testdata/r5/limited-hinge.osa)起点 35°，范围 15°–110°。Chromium 与本机 Go 服务联调通过点选侧面建配合、英寸输入、滑块预览、拖到端点、取消、撤销、等值锁定。模拟 220 ms 响应延迟时连续定位不再丢失后一次输入。独立 2,200 组限位、2,718 组姿态、21 个多级传动子用例通过，包括齿条定位带动齿轮转过 200°、8∶1 增速和偏心铰链跨零拖动。
- 本地验证 — macOS arm64 复用 OCCT 7.9.3，绑定生成、类型检查、23 项前端测试、全包竞态测试、go vet、桌面打包、签名、DMG 校验及包内应用启动、WebGL 与限位操作回归通过。前一版 `5155d7d` 的 [GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/49043993444) 三平台通过。Windows 与 Linux 仅在 GitHub 构建。
- 边界 — 不提供通用空间机构的连续路径或碰撞保证，不计算力、接触和动力学。刚性子装配仍须在源文档中调整内部配合。

## 2026-12-12 Desktop R27 直角折弯跨架构一致性

- GitHub [首轮验证](https://github.com/winterlzd/openSolid/actions/runs/49043468140) 的 Windows、Linux 节点发现 90° 处的正切函数在 arm64 与 amd64 返回的末位不同，使折弯表的派生列未通过逐字节比对。精确直角时使用外半径作为退距，其他角度仍按原公式计算，保留 CSV 无损读写和逐字节测试。孔心累加值按 1e-10 mm 容差检查，避免把 77.80000000000001 与 77.8 当作不同孔位。
- 在 macOS arm64 上重新核对 653 组独立数值样本、直角与邻近角度、折弯表和 MCP 往返均通过。全包竞态、类型检查、go vet、前端 23 项、签名与 DMG 校验及 20.40 秒原生启动回归通过。修复版其他平台结果以新工作流为准。

## 2026-12-12 Desktop R27 逐弯补偿、折弯表与嵌入版本

- 已实现 — 钣金基体增加逐弯补偿，支持沿用全局 K、局部 K、直接余量和折弯扣除，切换局部方式时按同一中性层换算。按有效规则提供独立参数列，检查所有配置中的转角和板厚，保护已绑定的方程。新增折弯表 CSV 导入预览、整表校验与导出，展开图显示方式、有效 K、余量、扣除和孔位。MCP `create_feature`、`build_part`、`manage_feature.update`、`inspect.flat`、`export` 已适配，11 工具列表 10223 字节。
- 文件 — 具有逐弯规则的零件写为 v17，包括装配和工程图内嵌副本。全部沿用全局 K 时与无规则记录统一保存和 BOM 分组。原 v7 托架和 v16 圆管继续使用各自最低版本。展开 DXF 的外框与折弯坐标由六位小数改为九位，原托架样本最大变化 0.000000084 mm。
- 已验证 — [逐弯补偿托架](desktop/testdata/r7/compensated-bracket.osd) 的第一折余量 6.2 mm，第二折扣除 4.4 mm。展开长 101.8 mm，折弯中心 33.1、59 mm。U 形和加宽 Z 形分别为 8860.265422、11880.707873 mm³，均为 18 个面。Chromium 验证换算、读表、错误拒绝、撤销重做、1024×720 英寸显示与 K=0。独立 653 个数学样本、表格与嵌入文档回归通过。修复重复字段、旧值残留、折弯精度边界及 15 位有效数字的表格回存误差。
- 本地验证 — macOS arm64 保持 OCCT 7.9.3，生成绑定、类型检查、23 项前端测试、全包竞态测试、go vet、完整打包、签名和 DMG 校验通过。原生包启动验证 18.92 秒，含清除补偿后撤销。前一版 `a988ef3` [GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/49041663729) 三平台均通过。
- 边界 — 仅支持单一等厚、统一内半径、平行折弯的展开。补偿不改变折叠实体，也不预测材料回弹。CSV 只读入规则和数值，需核对实际工装。非平行翻边、避让和机床工艺校核仍未实现。

## 2026-12-12 Desktop R26 装配属性和关联材料明细表

- 已实现 — 装配树右键直接零件打开属性，材料、密度、颜色、透明与说明一次提交。阵列继承种子，图纸跟随重建。按零件、配置、版本、材料、密度、说明分行，保留旧整组覆盖，新增采购备注按具体说明跟随。清空备注恢复来源。画布、SVG、DXF、PDF 共用毫米排版，中文按短句换行，自动放置留出 5 mm 右侧净距。MCP 增加 `assembly.properties` 与 `drawing.edit_bom`，检查文档修订号。
- 样件与回归 — [表面处理](desktop/testdata/r5/finish-plates.osa) 三块铝板分为 2+1，精确总质量 0.436023719406 kg。独立测试复现并修复了压缩或版本合并后备注丢失、空覆盖误合并与极端密度数值问题。Chromium 操作验证改材质和颜色、撤销、保存重开、导出、图纸编辑、过期拒绝与恢复输入。A3 表格从 146×21 mm 增至 146×29 mm，PDF 检查三行中文完整，SVG、DXF 核对字号与位置。
- 已验证 — macOS arm64 复用 OCCT 7.9.3，重新生成绑定、类型检查、23 项前端测试、全包竞态测试、go vet、完整打包与签名和 DMG 校验通过。原生包启动回归 17.61 秒，双工位样件将板改为 2700 kg/m³，阵列继承后精确总质量 0.766068279946 kg，撤销通过。前一版 `407ec60` [GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/49039316891) 三平台均成功。
- 边界 — 单件预估及 BOM 质量仍由网格计算，预设密度可编辑。只改装配实例，刚性子装配需改源再刷新。越过图框会警告，未自动跨页拆表。

## 2026-12-12 Desktop R2 / R5 精确质量、质心与惯量

- 已实现 — 「评估 → 精确几何」与 MCP `inspect.what=exact` 使用 OCCT 闭合实体积分，报告单材质零件或多材质装配质量、质心、质心和原点惯量张量。可选零件试算密度及参考坐标系，视口用黄黑标记指示质心。装配按产品定义积分再依各实例姿态、材料和阵列次数组合。网格预估也改在各实体附近积分。桌面 STEP 输出采用 16 位有效数字。
- 已验证 — 夹具坐标系 `cs19` 试算 2700 kg/m³ 得到 0.14456364 kg，双工位样件为 1.32051819 kg。Chromium 联调通过试算、坐标转换、惯量切换、过期结果清理、装配与开放曲面。独立 73 个积分样本和 30 个 STEP 往返样本通过。原积分对 100∶1 椭圆柱的惯量偏差约 0.44%，改用非对称参考点上的分面积分后，压力样本最大质心惯量误差低于 1e-10（按参考张量最大分量归一）。远坐标 1e4 的细长椭圆和 1e6 的混合孔板原先回读拓扑失效，改进 STEP 数值精度后均通过。已将细长椭圆、通孔、椭圆环、远偏置、不同密度及混合曲面加入永久回归。
- 本地验证 — macOS arm64 复用 OCCT 7.9.3，生成绑定、类型检查、23 项前端测试、全包竞态测试、go vet、桌面打包、签名、DMG 校验及安装包内原生应用启动与交互回归通过。前一版 `81abcd2` 的 [GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/49036828922) 三平台成功。
- 边界 — 精确结果限可重建的 B-Rep，开放片体只计面积。装配取求解后姿态，隐藏件计入、压缩件跳过，重叠部分单独计入。密度缺失按 7850 kg/m³ 估算，常规属性和 BOM 单件质量仍使用网格。数值误差只反映给定样本。

## 2026-12-12 Desktop R2 / R5 装配交换的颜色、材料与密度

- 已实现 — 通过 XDE 传输零件统一色和材料名。按产品定义读取质量密度，处理 SI 词头及多实体，校正 OCCT 7.9.3 导出密度的量纲。同名异密度、异色定义单独保存。MCP assembly.inspect 及树提示显示零件属性，明细表与质量计算统一密度兜底，导入件未指定材料时不推断材质。修复 macOS 重复安装几何组件时重写库路径的诊断。
- 已验证 — 双工位 STEP 和离线 .osa 保留安装板、销轴及黄铜轴套的三种颜色和 7850/8500 kg/m³。对照 g/cm³、g/mm³、kg/m³，双实体铝板、同名不同密度、长中文、空白材料、异常单位、非有限密度、颜色及 BOM 分组回归通过。Chromium 实际菜单与产品树验证色彩、属性提示、隐藏、导出和重开。macOS 完成 5 包 go test -race、go vet、22 项 Bun、类型检查、绑定生成、连续两次安装 OCCT 工作进程、签名与 DMG 校验、打包应用 47 次窗口检查。上一提交 b56dcc8 的 [三平台任务](https://github.com/winterlzd/openSolid/actions/runs/49035237197) 全部成功。
- 边界 — 仅处理产品级统一色、材料名称及量纲明确的密度，不传递纹理、逐面材质、透明度或装配约束。缺密度按 7850 kg/m³ 估算。当前普通明细表仍采用显示网格单件质量。

## 2026-12-12 Desktop R2 / R5 按装配体打开 STEP 与离线回读

- 已实现 — 普通「打开」仍生成单零件。「文件 → 按装配体打开 STEP」或 MCP workspace.open 配合 docKind=assembly 使用 OCCT XDE 读取单文件产品树、名称、局部坐标与精确基体。按原位固定组件，生成未保存装配，另存为 .osa 后可离线使用。原生保存拒绝 STEP / IGES 后缀。装配导出按源树穿插顺序放置子组与直属零件。
- 已验证 — 双工位样例经 STEP → 装配 → .osa，移除临时源后重新打开，MCP 再测两销轴仍相距 105 mm，精确体积 166470.792107 mm³。Chromium 在文件选择环节提供测试路径，实际菜单、树展开、隐藏恢复和精确面板通过。已通过旋转阵列、斜轴两层子装配、重复定义、多实体产品、长中文含反斜线名称、开放片体拒绝和失效输入回归。macOS 通过 5 包 go test -race、go vet、22 项 Bun、类型检查、生成绑定、签名与 DMG 校验，原生窗口检查 47 次包含按装配体重开。上一提交 4650b4d 的 [三平台构建](https://github.com/winterlzd/openSolid/actions/runs/49034431945) 均通过并生成产物。
- 边界 — 自包含闭合实体 STEP，不跟随外部引用。保留设计位置，不恢复原生特征、配合、阵列规则、爆炸步骤。最多 8 层子装配、4096 个节点、展开实例累计 128 MiB 几何归档和 100 万三角面。此版本未处理装配颜色与材料。

## 2026-12-12 Desktop R2 / R5 装配精确 STEP 交付

- 已实现 — 复用精确零件历史和 OCCT 7.9.3 的 XDE 装配写入。保留中文产品与实例名、子装配、阵列下的刚性变换和未合并多实体。未压缩的零件按未爆炸的位姿统计，包括隐藏件。回读核对面积、体积、实体数及逐体质心和包围盒。提交前校验当前文档及修订号，避免后台任务覆盖旧文件。精确面板、文件菜单和 MCP inspect / export 返回一致的定义数、实例数与几何量。
- 已验证 — testdata/r5/rigid-guide.osa 的 3 个零件定义、6 个零件实例、2 个子装配实例导出后回读为 6 个实体、34 个面、166470.792107 mm³。Chromium 通过装配精确面板及回读为多实体零件。修复编写长 Unicode 转义时的断行后，Antigravity CLI 的独立 STEP 实体图解析与放置检查 6 组全部通过，含完全重合、斜轴多层变换、同名异形、特殊字符与多实体。macOS 绑定、类型、22 项 Bun、5 包竞态、go vet、编译、签名及 DMG 校验通过，已打包窗口 46 次状态检查包含装配 STEP。上轮测量 d32cb83 的 [三平台 CI](https://github.com/winterlzd/openSolid/actions/runs/49033282994) 和产物均已验证。
- 边界 — 仅含可精确重建的闭合实体。精确 STEP 不传递配合、爆炸步骤或参数化历史，重叠部分按独立实体计入。常规测量面积、质量与渲染仍取自网格。装配不提供精确 IGES 或局部输出坐标系。

## 2026-12-12 Desktop R5 装配实例、圆心与轴线测量

- 已实现 — 测量面板与 MCP inspect 的 refs 可按装配完整路径解算局部拓扑，含刚性子装配与阵列。可在实际边线、圆心及轴线之间切换。按未爆炸的位姿求距离、分量、最近点和无向夹角。修改模型清除过期选择，爆炸状态不显示误导性连线。修正偏置平面、近乎平行的轴线交点和极短线段的距离计算。
- 已验证 — testdata/r5/rigid-guide.osa 在 Chromium 的真实点选从销轴末端圆边间隙 85 mm，经单边切换圆心 95 mm，到双圆心 105 mm，选两圆柱面得到 105 mm、0°。MCP 验证爆炸位置、隐藏拒绝、撤销与恢复。Antigravity CLI 的独立测量测试 27 项含子项通过。macOS 已通过绑定生成、类型检查、22 项 Bun、5 包 go test -race、go vet、冻结依赖打包、签名与 DMG 校验，实际启动检查 45 次视口状态和装配轴距。上轮刚性子装配 e417b27 已通过 [三平台 Actions](https://github.com/winterlzd/openSolid/actions/runs/49031597048)。
- 边界 — 轴与面测量针对无限支撑平面，不代表实体净间隙。轴对圆周需改选圆心或法轴。面面积仍为网格值。Windows 和 Linux 验证仅在 Actions 运行。

## 2026-12-12 Desktop R5 刚性子装配、配合方向与分层图纸

- 已实现 — .osa v4 与 .osdrw v8 按需保存刚性子装配、内层配置快照和配合相对路径。插入或显式更新时检查文档身份、循环、展开数量、源编辑与父级重建。更新可撤销，源文件离线时保留快照。装配树、选择、移动、隐藏、阵列与爆炸作用于整组。质量、惯量、干涉、剖切、图纸投影和 BOM 按实际零件计算。同源同配置但不同几何的快照拆行。MCP assembly 支持 refresh、按路径查组与局部拓扑，runtime 增加 assemblyLeaves。
- 已验证 — 双工位样件 testdata/r5/rigid-guide.osa 两工位相距 105 mm，6 个零件、2 条父级配合、1 个转动自由度。Chromium 实际插入、更新、撤销与树上隐藏/显示、压缩/解压通过。修复右键隐藏漏更新子装配和阵列、偏离原点的剖切、180° 对齐与锁转误判、对调孔位与远轴定位。Antigravity CLI 提供的独立试验在修复后重跑 2,718 次，无姿态误报或意外不收敛。已将精简回归纳入测试。macOS 通过 5 包 go test -race、go vet、生成绑定、类型检查、21 项 Bun、打包签名和 DMG 校验。包内启动通过 45 次画面检查，实测子装配可见零件数 4 → 0 → 4。MCP tools/list 10,155 字节。
- 边界 — 非柔性装配，子装配内部不接收父级驱动。仅显式更新源快照，参考修复不跨零件路径。隐藏线、质量、干涉及剖切仍取自网格。Windows、Linux 仅在 GitHub Actions 上编译与检查。

## 2026-12-12 Desktop R4 两线距离的驱动转换检查

- 已实现 — 约束调整时检查所有保留的两线驱动距离。用试算比较夹角的自由度，允许两条水平线等已有约束，若间距改为驱动或移除关系会放开夹角则拒绝整组。旧数据将测量点存在第二个端点字段时也能读数。MCP 返回 parallelLines 和 requiresParallel。
- 已验证 — 负向尺寸、点到线、跨 360° 的弧长与半径、退化与不平行输入、MCP 混合修复回滚，以及 Chromium 实际对话框添加平行后才允许切换。macOS 竞态检查、vet、绑定、类型检查和包内回归、签名、DMG 校验通过。
- 边界 — 平行性校验使用当前几何和局部数值秩，不推断任意历史编辑后的全局状态。

## 2026-12-12 Desktop R4 草图约束诊断、求解与拖动

- 已实现 — 约束按互相依赖的图元分组，参考尺寸在求解后读数。数值求导按互不影响的变量分组，按几何尺度选取步长，平衡不同量纲的残差。修复固定圆与端点、相切奇异位置、完全定义镜像跳转及大位移拖动。属性管理器支持定位、筛选、预览、成组切换驱动或参考和删除，单次撤销。MCP 复用 sketch.diagnose、sketch.repair 与 build_part。
- 已验证 — [双孔板](desktop/testdata/r4/constraint-check.osd) 删除 d25、d24 改参考后变为完全定义，d23 改为 R7 后两孔 Ø14，精确 STEP 导出和回读体积为 (4000 − 98π) × 8 mm³。macOS 上 Go 全包竞态测试、vet、生成绑定、前端类型检查与 21 个 Bun 用例通过。另用独立副本的 23 个手势用例交叉检查。Chromium 接真实服务验证了筛选、悬停、移动面板、过期预览、取消、批量提交、撤销及重做。macOS ARM64 构建、签名和 DMG 校验通过，包内启动核对 42 次视口状态，待检查项随调整、撤销、重做为 2 → 0 → 2 → 0，最后核对 OCCT 体积。
- 性能记录 — Apple M2 同机前后各运行 BenchmarkSketchDrag 的 SkipDiag 子项，3 组 × 5 次，取各组均值的中位数。40 圆阵列 29.72 → 1.61 ms，20 层梯形 184.17 → 2.75 ms，24 个相切圆弧 206.01 → 8.15 ms。仅计拖动求解，不包含克隆、完整诊断、通信和渲染。
- CI 跟进 — [732855c](https://github.com/winterlzd/openSolid/actions/runs/49026296307) 三个平台作业与安装包均通过。
- 边界 — 局部数值秩与有限次冲突排查，尚未覆盖任意病态几何、多解切换、全部图元组合和长时间人工拖动。

## 2026-12-12 Desktop R6 工程图基准特征符号与形位公差

- 已实现 — 工程图 v7 可按直边或正对视图的整圆绑定基准和单行公差框，14 种形位符号，支持 M/L、直径、精度及按 ID 引用的有序基准。点选、预览、移动、改名、跨视图重新关联与删除通过同一试算入口。导出时校验遮挡、边线分裂、基准丢失等情况。MCP 复用 drawing.control 和 drawing.inspect，工具列表 10161 字节。
- 已验证 — [A3 检验板图纸](desktop/testdata/r6/geometric-controls.osdrw)内嵌 4 个视图、6 项模型尺寸、3 个基准和 3 个公差框。用实际服务检查重复字母、精度、放置、改名、取消拖动、跨视图修复、撤销及尺寸兼容。回归覆盖视图比例、孔径变化、删除支撑、同名基准替换、整圆遮挡和三种矢量输出的纸面坐标。检查单页 PDF 后移开重叠的尺寸线。macOS arm64 绑定、类型检查、19 项 Bun 测试、全量 Go 竞态及 vet、签名、DMG 检验通过。成品原生窗口检查 36 次显示更新，标注框从 6 变 5 后撤销回 6，退出释放端口。
- CI 跟进 — [b958a1f](https://github.com/winterlzd/openSolid/actions/runs/49024240404) 三个平台作业与安装包均通过。
- 边界 — 仅适用于普通投影视图，遮挡依赖网格 HLR。无复合框、标准符合性自动校核和三维语义公差交换。样例数值仅供交互验收。

## 2026-12-12 Desktop R2 圆形扫描、自动弯管与管路切除

- 已实现 — 零件 v16 增加 pipe 及路径草图引用。支持平面内的相切直线、圆弧与整圆，纯直线折线可统一弯曲半径。实心与空心截面支持独立、合并或切除。壁面 ID 绑定到路径源线，弯头由相邻源线命名，端盖跟随原始端点。属性面板显示解析中心线长、工具体积和面积。MCP 复用 create_feature、build_part、manage_feature、inspect 和配置参数，工具列表 10201 字节。
- 已验证 — [蛇形回弯管](desktop/testdata/r2/return-tube.osd) 中心线 531.371669 mm，体积 18258.552079 mm³。修改半径和壁厚后 21490.557610 mm³，撤销恢复。真实服务浏览器检查新建、编辑、无效值、切换、提交与撤销。19 组工况分别导出 STEP 与 IGES，回读核对开口、封闭空腔、倾斜路径、S 弯、环形槽、弯流道、合并与独立接触。回归覆盖短圆弧、缩放、折角、壁厚、相邻弯头占长、原线替换和路径反序。macOS 桌面端通过竞态检查、vet、前端类型检查、19 项 Bun 测试、打包签名、DMG 校验及成品窗口 33 次渲染检查。
- CI 跟进 — [adc2668](https://github.com/winterlzd/openSolid/actions/runs/49022461859) 三个平台作业和产物全部通过。
- 边界 — 当前限单一路径、等径、平面线弧，未实现三维样条、分支网络和可变截面管路。网格体积会有离散误差，布尔后精确体积以 OCCT 检查为准。

## 2026-12-12 Desktop R2 直纹放样凸台与切除

- 已实现 — v15 增加直纹方式，按有序平行闭合单环截面生成侧壁和首尾盖，共用封口顶点。可上移、下移、替换、增删截面，切换凸台、切除、合并和独立模式。旧平滑放样仍用原有网格插值。OCCT 复用解析轮廓，缝合后验证壳体并执行实体布尔。MCP 复用 create_feature、build_part、manage_feature 和 inspect，支持 ruled 与 profileSketchIds。
- 已验证 — [方圆过渡接头](desktop/testdata/r2/transition.osd) 四截面凸台后追加四截面切除，精确体积 36613.539463 mm³。移除内框肩部后为 44676.275191 mm³，撤销恢复。通过 12 组 STEP 与 IGES 回读，包括不同轮廓、斜置坐标系、相反法向、双向贯穿孔和多实体。修复斜边细分误报，保留真实浅角交叉的保护。浏览器连接实际服务验证属性面板排序与编辑，Darwin arm64 绑定生成、类型检查、19 个前端测试、Go 全量竞态及 vet、DMG 与签名校验、原生包 30 帧检查及退出释放端口通过。
- CI 跟进 — [fd1b0d2](https://github.com/winterlzd/openSolid/actions/runs/49021318731) 的 Windows、Linux 和 macOS 作业与产物全部通过。Windows 安装包窗口回归用时 19.38 秒，WebView2 临时目录清理完成。
- 边界 — 直纹实体模式限 2–16 个有序的直线、圆和圆弧截面。暂不含引导线、复杂嵌套内环和高阶连续性。需要内孔时可追加切除。

## 2026-12-12 Desktop R2 曲面加厚、独立实体与旋转方向

- 已实现 — v14 加厚沿原始截面法向偏置，支持直线与相切圆弧、整圆、同轴直纹过渡管及受限剪裁。第一侧、第二侧、对称、合并、厚度参数、撤销压缩、源片体消耗及缓存共用一条历史。精确拉伸与旋转保留独立实体的接触面。修正桌面坐标系映射后部分旋转的方向，补充重开位置回归。MCP 复用 create_feature、build_part、manage_feature 和 inspect。
- 已验证 — [2 mm 变径管半壳](desktop/testdata/r2/reducer-wall.osd) 保留 X ≤ 0，精确体积 8096.695861 mm³，视口估算 8083.695749 mm³。7 组加厚、7 组旋转方向和 6 组多实体分别验证 STEP 与 IGES。浏览器接真实服务确认切换三种方向、超厚拒绝、更改厚度、撤销和右键取消。Darwin arm64 绑定生成、类型检查、17 个前端测试、含 OCCT 的 Go 全量竞态检查、vet、签名及 DMG 校验、打包窗口 29 次更新与端口释放通过。
- CI 跟进 — [031fe4b](https://github.com/winterlzd/openSolid/actions/runs/49020177249) 的 Linux、macOS 成功。Windows 已通过建模和视口断言，退出后的 WebView2 配置目录仍有写入导致清理失败。本轮仅对测试创建的独立浏览器目录限时重试，先验证端口释放，保留清理失败诊断。
- 边界 — 不从导入片体或离散网格反推加厚。圆台可截短或沿轴纵切一次，非同轴或任意方向剪裁不支持。导入文件包含多个实体时显示为同一基体组。

## 2026-12-12 Desktop R2 开放曲面、直纹放样和精确剪裁

- 已实现 — 零件 v13 新增单链拉伸曲面、2–16 个平行截面直纹放样、基准面剪裁及曲面树。片体与实体分开记录，剪裁按历史消耗源片体。独立面组和实体混合模型可用 OCCT 7.9.3 进程导出、回读和追加剪裁。前端提供截面排序、方向和保留侧、实时近似面积和边界、撤销与显隐。MCP 复用 create_feature、build_part、inspect、manage_feature、export。
- 已验证 — [变径管半壳](desktop/testdata/r2/reducer-surface.osd) 精确面积 4048.683444 mm²，体积 0。STEP / IGES 重开后在 z=36 处再次剪去锥段，精确面积为 378π mm²。14 类样件分别做两种交换回归，覆盖方变圆、偏心过渡、双斜切、端点圆弧和多个片体混合实体。修复 OCCT 对保留全部、共面等 4 个无效剪裁仍返回成功的问题。1330×886 浏览器接真实服务验证点击、右键隐藏、双向改中面、多截面排序、失败保留、重复剪裁与撤销。Darwin arm64 完成绑定、类型检查、17 项前端测试、含 OCCT 的 Go 竞态全测、vet、打包和签名 / DMG 校验，原生窗口可见片体 1 → 0 → 1。上次提交 ea1eb96 的 [三平台 Actions](https://github.com/winterlzd/openSolid/actions/runs/49015620038) 已成功，本次的远端结果单独记录。
- 边界 — 曲面截面为一条连续开链或闭链，精确曲线限直线、整圆和圆弧。视口和面积预览依赖离散化。导入的独立面归一组，不重建原文件的特征树。剪裁仅沿基准面，未支持任意曲面相交。未封闭曲面不参与实体质量、装配和工程图。

## 2026-12-12 Desktop R6 三维尺寸、检验表和关联模型项目

- 已实现 — 零件 v12 持久化直边、半径／直径、面间距、中心距、孔轴定位和公差。支持视口点选、自动尺寸方案、试算、拖动／还原位置、隐显及检验表 CSV。图纸 v6 按真长和真圆布置模型尺寸，跟随源模型、视图和公差，失效不沿用旧数值。MCP 复用 manage_feature、build_part、inspect、drawing 和 export，响应不含显示网格。着色图在投影面按深度裁片、合并同色路径，画布、SVG、PDF 共用可见区域。
- 已验证 — testdata/r6/inspection-plate.osd 三种配置切换后，板厚 12／24／6 mm 和孔径 20／24／30 mm 在 CSV、六项源标注和图纸之间一致，孔上偏差 +0.021。检查源尺寸删除、撤销、失效阻止覆盖旧文件、回读、交叠片、共面、遮挡、预算回退及密集孔位排布。A3 PDF 经渲染与文本提取核对六项内容。1340×870 浏览器连真实 Go 服务验证径向和面间距拾取、预览取消、小数位检查、拖动、显隐、撤销、工程图导入过滤和重开。Darwin arm64 绑定生成、类型检查、14 项前端回归、含 OCCT 的 Go 竞态全测、vet、打包、签名和 DMG 校验通过。原生窗口回归首次发现 MCP 忽略标注计数，补入状态过滤测试后重打包，四项标注、导入图纸和撤销至零、WebGL2／SVG 与释放端口均通过。上一项 5ec181f 已通过 [GitHub 三端构建及打包启动](https://github.com/winterlzd/openSolid/actions/runs/49012057059)。
- 边界 — 当前为零件参考尺寸与尺寸公差，不含完整 GD&T、语义 PMI 交换和 3D PDF。每零件最多 512 项，每次图纸导入上限 64。投影视图不合要求时要改视图或手动放置。极密排布需复核，着色超过预算回退为按平均深度排序。

## 2026-12-12 Desktop R3 参考点、装夹坐标系与拓扑测量

- 已实现 — desktop 零件 v11 持久化边上比例点、圆弧中心、坐标与交点、右手坐标系。历史位置保留前序边，编辑、试算、重新指定 XY 草图平面、压缩／删除依赖、可见性、撤销及恢复共用同一条重建路径。测量、重心／惯量和三维导出可各选输出系。OCCT 在最终形体上应用刚体变换。圆边不再把离散节点当顶点。MCP 复用 ref_geom、build_part、inspect 和 export，仅给出摘要与最近点对。
- 已验证 — Darwin arm64 生成绑定、Go 竞态全测（含 OCCT）、vet、类型检查、10 项前端回归，打包、签名校验、DMG 校验、打包应用原生 WebGL2／SVG 窗口及退出释放端口通过。浏览器连接真实 Go 服务，在 1280×826 下验证直边中点、圆心、无效共线方向、编辑、取消、隐显、坐标切换、坐标系与标准面双向换支撑，以及鼠标测量 Ø20、周长 62.832、间隙 20 mm。修正叠放的平面标签命中。testdata/r3/fixture-frame.osd 的装夹系精确 STEP／IGES 回读体积约 53542.088816 mm³，范围 (0,−40,−12) 到 (60,40,0) mm。上轮草图拐角 c73fe53 已通过 [GitHub 三端构建和打包启动](https://github.com/winterlzd/openSolid/actions/runs/49008346826)。
- 边界 — 直边点和圆弧中心依赖可辨识的拓扑标签。平面距离使用支撑面，任意曲面与异面非平行圆弧对不提供通用最短距离，面积和质量属性仍按显示模型的网格计算。坐标系暂用于零件。Windows、Linux 仅由 GitHub Actions 编译和验证。

## 2026-12-12 Desktop R4 草图拐角、外形尺寸与虚拟交点

- **复现与实现**　普通矩形和中心矩形的旧重合关系会令圆角冲突、倒角退化。现在将端点尺寸、点固定和对角线关联转接至虚拟交点，增加相切、半径及双距离尺寸。支持单击拐点、依次选边、悬停预览、恢复尖角、配置表与 MCP 批处理。文档按需写 v10。修复原点到点尺寸被忽略、线间距误量端点对角线，以及浮动工具遮住尺寸的问题。可追溯的普通拉伸按原图元标识侧壁。
- **验证**　四角 R24.9 的 80 × 50 mm 板仍可区分 0.2 mm 直边，过大圆角、跨内孔倒角、约束冲突及过期预览被拒绝。[带孔圆角板](desktop/testdata/r4/dimensioned-corners.osd) 的两种配置均为完全定义，STEP / IGES 回读分别为 38900.774350 与 69110.354057 mm³。直接运行 MCP 文档中的 10 步示例得到一个无开边实体。浏览器 1280 × 830 验证单击、双边顺序、Esc、标注与属性面板编辑、还原、拒绝越界、撤销重做及拉伸。macOS 绑定、类型、7 个前端测试、Go 竞态和 vet、DMG、签名与原生包 19 次视图检查通过。MCP 工具清单 10172 字节。[43f5492](https://github.com/winterlzd/openSolid/actions/runs/49002182393) 与 [ae84dda](https://github.com/winterlzd/openSolid/actions/runs/49007431781) 三平台全通过。
- **边界**　当前限有限实线交点。固定整条线、分支、关联投影、整线等长与中点等关系需先处理。旧版退化拐角不自动修复。已创建的拐角需先还原才能直接剪裁相邻线。轮廓交叉检查采用有上限的采样，首次改变侧面分组可能需重选下游支撑。

## 2026-12-12 Desktop R2 实体圆角、倒角、抽壳和精确交换

- **实现**　零件 v9 支持相切链传播、双距离及距离与角度倒角、翻转和向外抽壳。预览高亮实际修改的面。重建时按加工前的边与开口面生成匹配数据。OCCT 在独立进程执行圆角、倒角、带开口或封闭的抽壳，遇到歧义、超限、无效拓扑时拒绝精确导出。修复圆角棱柱整圈加工留下开口及抽壳反转的问题。MCP 支持创建、调整、检查和批处理。
- **样件**　[圆角板](desktop/testdata/r2/rim-plate.osd) 由一条边传播到八条边，STEP 体积 142541.899423 mm³。[圆角壳体](desktop/testdata/r2/rounded-enclosure.osd) 内抽 2 mm，体积 24289.486557 mm³。[斜倒角](desktop/testdata/r2/inclined-bevel.osd) 为 5 mm × 30°，体积 143422.649731 mm³。样件的 STEP / IGES 回读通过。
- **已验证**　macOS 编译、DMG 与签名、绑定生成、Go 竞态和 vet、前端测试、类型检查及原生包 15 次视图刷新通过。浏览器验证单边与整链、错角拒绝、反向、双距离、壳厚越界、切换内外抽和撤销重做。Go 验证内底面支撑随厚度变化、设计表、旧版兼容和圆角板整圈斜倒角。
- **边界**　光滑整圈的直接建网限于可识别的单环凸棱柱。不能保证复杂相交圆角、任意曲面开口及多实体精确交换。预览体积是离散近似，精确值由 OCCT 单独给出。

## 2026-12-12 Desktop R2 孔向导的有效孔深、钻尖与精确盲孔

- **实现**　桌面版孔向导共用孔截面定义，支持平底、1° 到 179° 自定义钻尖和旧版自动模式，区分有效孔深与总深。修正旧锥沉头孔径与角度随场景尺寸漂移。孔壁按草图孔位实体分配标识，拒绝重复、相切或单孔未切到材料的整组操作。显式钻尖使用 `.osd` v8。配置表、MCP 和 `build_part` 已接入。OCCT 桌面进程支持盲孔旋转截面切除及后续特征，未改动 Swift 桥接 ABI。
- **样件与验证**　[四孔连接板](desktop/testdata/r2/countersunk-plate.osd) 的四个 Ø8 盲孔有效孔深 12 mm、锥沉头 Ø14 × 90°、钻尖 135°，总深 13.656854 mm。macOS 上 STEP / IGES 回读体积符合解析值 86627.541420 mm³，源形状 20 面。浏览器 1200×790 和 1024×720 复核截面、贯穿、平底、角度越界、撤销重做及 ISO M6 改自定义。全量 Go 竞态、vet、绑定生成、类型检查、前端测试、macOS 原生安装包启动、签名和 DMG 校验通过。[上次 b8dad1b](https://github.com/winterlzd/openSolid/actions/runs/49000463232) 三平台通过。
- **边界**　旧共享孔壁标识不能跨多孔自动匹配，失效引用需重选。底孔没有螺纹牙型。仍要由设计者检查盲孔总深余量。CI 组件缓存升级到 v2，加入 OCCT TKFillet 和 TKOffset，具体修饰特征按后续记录验收。

## 2026-12-12 Desktop 机械配合差分测试的跨平台精度

- [6b8a1a4](https://github.com/winterlzd/openSolid/actions/runs/48999978858) macOS 通过，Windows x64 与 Ubuntu x64 失败。两者均在齿轮雅可比第 10 列得到解析值 0.80922070164、差分值 0.809220601639。旧的 1e−7 步长经长度缩放后只剩 2e−9 rad，中心差分的相减舍入误差达到 1e−7。
- 回归改为以双精度间距的立方根为角扰动基准，再映射到缩放后的求解坐标。误差限由 1e−7 收紧到 1e−9，未改动求解算法。macOS 重复通过 10 次；排除正在开发的孔向导改动后，本提交的类型检查、Go 全量竞态和 vet 也已通过。

## 2026-12-12 Desktop 原生首帧与三类文档实装回归

- **现象与处理**　一次 macOS 启动时原生画布已分配但 40 秒内未提交首帧。相同包重试通过。浏览器人为暂停动画回调可复现同一表现，无法以此确定原生那次停顿的唯一原因。视口改为按需绘制，文档更新在动画回调未到时安排一次补绘。恢复可见和 WebGL 上下文恢复时也请求绘制，空闲时不再常驻动画循环。
- **诊断与测试**　`inspect.what=runtime` 只报告当前呈现面，区分 WebGL 帧和 SVG 图纸。原生包验证新增打开双齿轮、驱动 450°、切换公差图纸、切回装配与撤销。测试函数使用临时样件副本。GitHub 三平台共用同一脚本。
- **已验证**　macOS 桌面包、签名、DMG、前端 3 个调度测试、类型、生成、竞态与 vet 通过。原生窗口连续 5 次验证通过，每次检查 11 帧或图纸修订，其中装配树 2 件 5 配合、工程图 4 视图 4 尺寸。Chromium 禁用动画回调时从无首帧变为正确的 WebGL 修订，正常播放、暂停和手动进度继续通过。MCP 工具列表 10176 字节。

## 2026-12-12 Desktop R5 机械配合、装配传动与曲面拾取

- **能力**　齿轮、齿轮齿条、螺旋配合使用解析导数和多圈累计相位。右键配合可试转、播放、暂停、拖动进度条和反向驱动。仅确认写入并生成一步撤销。失效参考、固定输入、轴向改变或版本落后的预览不提交。含机械配合的装配体使用 v3，嵌入的图纸使用 v5。MCP 复用 `assembly.mate`、`drive_mate` 与 `inspect`。
- **回归**　[20 齿与 40 齿样件](desktop/testdata/r5/gear-pair.osa) 留一个自由度。A 端 450° 得到 B 端 −225°，再驱动 B −90° 得 630° / −315°。抽查 3°、6°、9°、120°、450° 无网格干涉。测试覆盖双级传动、解析导数有限差分、正反向多圈、拖动取消、固定及失效、落盘重开、装配图、STL 和 MCP。macOS 已通过生成、类型检查、全量 Go 竞态测试和 vet。原生打包与签名、DMG 校验通过。一次原生窗口在 40 秒内未提交首帧，同一个包重试通过。另行检查首帧可靠性。
- **交互**　 Chromium 连接实际 Go 服务，复现 1024×720 小孔自动吸附网格顶点，已改为轴向配合先取可见圆柱面。实测重建双齿轮配合、转动读数、暂停和继续、进度 30% 时确认、播放中取消、旧预览拒绝、撤销与重做。无阵列时试转复用只读几何，单机样件 60 次 Go 预览平均约 0.05 ms，不含 IPC 和绘制。
- **限制**　传动需要其他配合或人工保持轴向，不提供接触仿真。齿形为展示用折线。GitHub [11d09e1](https://github.com/winterlzd/openSolid/actions/runs/48995156684) 的 macOS、Windows 和 Linux 安装包与原生检查已通过，该记录只覆盖钣金及之前的改动。

## 2026-12-12 Desktop R6 工程图尺寸公差、精度与手动标注

- **能力**　新增结构化对称公差、上下偏差、极限尺寸与 0–6 位显示精度。双击标注、右键或调用 `drawing.set_tolerance` 编辑，拖动或 `move_dimension` 调整标注。保留旧版公差文字，保存新规则或手动放置时使用图纸 v4。Go 内核统一格式化及布置箭头、界线与文字，画布、SVG、DXF、单页及整册 PDF 共用。对负长度极限发出警告、阻止错误导出，仍可保存重开后修复。没有全图碰撞避让、配合公差表或 GD&T。
- **验证**　[安装板样图](desktop/testdata/r6/plate-tolerances.osdrw) 含四个关联尺寸及孔中心线。PDF 实际渲染为 A3 横向，提取结果和 SVG 包括 `Ø20.000 +0.021/0.000`、`80.0 ±0.1`、`60.0` 和 `11.99 - 12.02`。第一次渲染发现长标注穿过轮廓，外移后重新检查。模型由 12 变 24 mm 时极限重算，由 24 变 1 mm 时错误导出不会替换任何旧文件。浏览器接 Go 测试实际双击、右键、精度错误、取消、拖动、Esc、撤销与重做。macOS 绑定生成、类型检查、全量竞态测试与 vet 通过。本地 macOS 桌面安装包已通过签名、DMG 完整性和实装窗口测试。MCP 仍为 11 个工具，工具列表 10099 字节。

## 2026-12-12 Desktop R7 钣金基体、折弯展开与安装孔

- **能力**　零件 v7 支持等厚板与平行折弯，沿各直段法线打孔，配置驱动直长、转角、K 因子和孔尺寸。钣金页提供实体预览、修改、展开尺寸及折弯和孔位表。MCP 复用 `create_feature`、`build_part`、`manage_feature`、`inspect` 和 `export`。带后续未压缩特征时拒绝展开。尚无非平行折弯、工艺补偿或制造校核。
- **验证**　[四孔支架](desktop/testdata/r7/bent-bracket.osd) U 形配置展开 101.938052 × 45 mm，分层 [DXF](desktop/testdata/r7/bent-bracket.dxf) 对照回归包含四个圆。折叠件的精确 STEP 回读 18 个面、体积约 8860.2654 mm³，显示网格约 8860.3569 mm³。测试覆盖切换 Z 形、非直角折弯、自交与孔干涉、多孔闭合、失败回滚、保存恢复。macOS 通过绑定生成、类型检查、含 OCCT 的 Go 全量竞态测试、vet、桌面版构建、签名与 DMG 校验。打包应用实测 WebGL 2 视口 2798 × 1672、STEP 回读、撤销和端口释放。浏览器接 Go 服务验证修改、取消、预览开关和 1024 × 720 展开表格。
- **此前的三平台回归**　[第一次装配配置验证](https://github.com/winterlzd/openSolid/actions/runs/48992635554) 中 Windows 检出的 CRLF 使原始文件与重编码的快照不相等。用 CRLF 样本复现后，改为比较修改前后的模型快照并检查独立实例。包含关联投影和装配配置的 `b027bcd` 已在 [GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/48993103025) 通过 Windows、macOS、Linux 编译、测试、打包和启动。

## 2026-12-12 Desktop R5 装配实例配置、配合跟随与材料明细表

- **能力**　可在插入面板或装配树选择跟随源零件或固定配置。配置按标识解析，阵列沿用源实例。失效实例阻止工程交付并允许重选。明细表按零件、配置、材料和密度分组，按组件刷新序号。保存固定引用的装配为 v2，内嵌此类装配的图纸为 v3。暂无整套装配配置表。
- **验证**　macOS 通过重新生成绑定、类型检查、含 OCCT 的 Go 全量竞态测试及 vet。浏览器连接 Go 服务验证右键改加厚板、插入轻型板、恢复跟随、撤销和源配置隔离。自动回归覆盖重合配合移动 12 mm、阵列质量、配置删除及修复、材料分组、明细表合并/拆分、序号失效保护与重新生成、关闭装配标签后的图纸跟随和离线重开。MCP 覆盖实例配置、无效引用及图纸查询。[样件](desktop/testdata/r5/mixed-plates.osa) 随装配内嵌零件，三件单件网格质量约 0.423、0.819、0.193 kg。

## 2026-12-12 Desktop R4 关联转换实体及草图提交保护

- **能力**　v6 零件保存草图转换源边与面边界签名。可转换逻辑直线、圆及圆弧，提供重选与断开入口。求解器冻结来源几何并对其他图元求解，特征树依赖和 MCP 查询能追踪源特征。退出草图失败时保留会话。投影仍依赖逻辑边识别，任意折线、样条和跨零件引用未覆盖。
- **验证**　绑定生成、类型检查、含 OCCT 的 Go 全量竞态测试与 vet 通过。投影边在 12 → 28 mm 时随源面变化，重合点随动，源边失效或面边界变化能阻断下游，重开及撤销重做一致。[凸台样件](desktop/testdata/r4/converted-lip.osd) Go 和精确内核体积从 19584 变为 45696 mm³。真实 Go 服务接浏览器，验证单击面转换四条边、列表定位、Esc 取消重选、断开及撤销，另有重选与释放拖动的服务测试。MCP 仍为 11 个工具，批处理覆盖转换、检查、拉伸与失败回滚。
- **平台**　[第三轮 GitHub Actions](https://github.com/winterlzd/openSolid/actions/runs/48989902697) 对 `7aefa6a` 的三个作业通过。Windows 和 macOS 启动打包后的应用，Linux 从 Debian 包解压后在 Xvfb 下运行，均实际核验 WebGL 2 状态与修订号、特征树、STEP 回读和连续撤销、端口释放。该轮包含面积与引用修复，尚未包含本段新投影功能。

## 2026-12-12 Desktop 细节特征修复、精确面积与打包后窗口验证

- **引用与事务**　显式边面标识须唯一且连续，重建检查几何类型。选择抽壳开口时仅修改所属实体。自动配合修复拒绝原 ID 仍存在但分裂、重复或已改变类型的替代项。特征预览、编辑和批处理使用统一试算。矩形基体改为圆形丢失圆角源边的回归证明提交失败后保留原零件、重做栈与关联图纸。
- **精确几何**　新增解析体积、表面积和 STEP 回读的交叉校验。复现半轴 18、10 mm，高 25 mm 椭圆柱的面积误差（3396.299 mm²，独立积分 3375.202 mm²）。对线性拉伸曲面按参数域有向边界积分，完整、裁剪及高偏心椭圆柱回归通过。另验证槽口、旋转构造轴、双向拉伸、线性和圆周孔阵列、导入后追加切除。
- **本机验证**　macOS 上通过绑定生成、类型检查、含包内组件同源 OCCT 的 Go 竞态测试和 vet。完成 Desktop 重新打包、签名校验与 DMG 校验。启动打包后的原生应用，独立端口验证 2798 × 1672 像素 WebGL 2 视口、圆柱创建与改高、精确 STEP 读回、连续撤销、端口释放。测试不含全工作区人工验收。MCP 新增只读运行状态和边面问题提示。
- **GitHub**　[第二轮 Actions](https://github.com/winterlzd/openSolid/actions/runs/48988287373) 的 Windows、Linux 与 macOS 均已完成构建和打包，覆盖至 `f459be5` 的配置、轮廓和重建功能。原生打包窗口连通性测试随本次改动加入 CI。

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
