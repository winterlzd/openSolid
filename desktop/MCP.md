# openSolid Desktop Local MCP Server

openSolid Desktop 内置默认开启的本地 **Model Context Protocol (MCP)** 服务，允许外部 AI Agent 直接连接正在运行的 openSolid 桌面应用进行**无草图（Sketchless）参数化 3D 建模**、装配体管理、工程图生成、几何检查与多格式导出，并实时同步刷新桌面端 3D 视口与特征树。

## 多个客户端同时编辑特征

先用 `inspect what="summary"` 读取活动文档的 `docId` 和 `revision`。直接调用 `manage_feature` 时，把它们分别放在请求顶层的 `docId` 和 `ifRevision`。文档或修订号过期时会收到 `revision_conflict`。请重新读取特征后决定如何合并，避免原样重发参数。单独的 `repair` 和 `isolate` 仍需提供各自在 `params` 内要求的字段。使用 `build_part` 时只在批次顶层传保护字段。

```json
{"action":"update","featureId":"f1","docId":"p1","ifRevision":6,"params":{"depth":7}}
```

将示例标识和修订号替换为当前值。修改参数时，服务会检查读取特征与开始重建之间是否发生切换或编辑。Python SDK 的默认修订跟踪会为 `manage_feature` 写操作补上两个保护字段。

## 检查装配转动

`assembly(action="inspect")` 对支持绕固定轴拖动的组件返回 `rotation` 四元数。指定 `componentId` 可读取 `dragAxis.point`（世界坐标，mm）和 `dragAxis.direction`（单位向量）。转轴通过零件原点时，旋转前后 `pos` 可保持不变，比较姿态时应考虑四元数 `q` 和 `-q` 表示同一旋转。

普通刚性装配拖动提交后，文档 `revision` 更新，视口局部网格的 `bodyRev` 可保持不变。拖动直线或圆周阵列源件后，可按副本的 `componentId` 查询 `patternSourceId` 和更新后的 `pos`。取消拖动和返回原抓取点不会增加 `revision`。后续编辑仍需读取最新 `revision`。

## 新建和保存零件

桌面应用无文档时，`workspace action=status` 和 `inspect what=summary` 返回 `docType: "home"`，活动文档 ID 为空。`inspect what=runtime` 及其 `kind=workspace` 简版提供 `homeUI`、`homeVisible` 和 `workspaceVisible`。macOS 标准构建启动后独立主页为 `appkit`，主页可见，MyGo 建模窗口隐藏。其他平台的主页为 `mygo`。先用 `workspace` 的 `new`、`open` 或 `recover` 进入文档，也可直接用 `build_part newPart:true` 预演并提交。关闭最后一个桌面标签会回到主页。独立 `--mcp-stdio` 和 `--mcp-http` 会话仍从空零件开始。

`workspace` 传入 `{"action":"recent"}` 可只读获取最近十条文件和恢复记录。普通文件带 `path`，有 `recoveryId` 的项目可用 `{"action":"recover","recoveryId":"…"}` 作为未保存副本打开，`backup:true` 表示上次保存的版本。完整恢复列表仍用 `list_recovery`。

`workspace(action="thumbnail",docId="p1",ifRevision=3)` 可预览非活动标签。先用 `workspace(action="status")` 取得 `tabs[].id` 和 `tabs[].revision`。响应包含一个 192 × 120 PNG 和简短说明。返回标识使用 `tabId`、`tabRevision`，以免覆盖活动文档的编辑保护字段。`text` 和 `no_vision` 会话不提供此操作。没有可用的显示几何、正在孤立显示或数据超过[预览上限](GUIDE.md#命令管理器和特征树)时，仅返回 `available:false` 等元数据。标签关闭或版本改变时返回 `revision_conflict`。不会激活标签、加载引用、重建、保存或修改历史。

`workspace.save` 与桌面保存共用写入流程。已有写入任务时会返回忙碌错误。如果写入期间切换标签或文档版本改变，会放弃临时文件。重新读取 `workspace.status` 核对文档和修订号后再保存。

未命名零件在工作区和摘要中统一显示为 `*零件`，请按 `docId` 区分同名标签。`dirty` 独立表示是否有未保存的编辑。可以通过 `workspace` 传入 `{"action":"new","docKind":"part","title":"支板"}`，或在 `build_part` 中同时指定 `newPart:true` 和 `title`。省略标题时不自动编号。

首次保存必须提供带文件名的目标路径，例如 `{"action":"save","path":"/work/支板.osd"}`。标题可为桌面另存为对话框提供建议，保存后的标题以文件名为准。首次保存会拒绝空白名称、仅扩展名以及 `*零件` 占位名。后续保存可省略路径。

使用 `workspace` 的 `{"action":"settings"}` 只读查询当前会话的界面语言 `language`（`zh-CN`、`en` 或 `ja`，独立进程默认 `zh-CN`）、投影习惯 `gbViews`、恢复目录可用状态 `recoveryAvailable`、自动恢复间隔 `recoveryMinutes` 和覆盖保存前备份 `backup`。独立进程未启动恢复服务时，`recoveryAvailable` 为 `false`。查询不修改偏好或文档，不返回本机字体和路径。

## 渲染图片

`inspect` 传入 `{"what":"schema","kind":"render"}` 查看可用设置。对活动零件或装配体调用 `export`，将示例路径和文档保护字段替换为实际值。

```json
{
  "format": "render",
  "path": "/work/支板.png",
  "params": {
    "docId": "p1",
    "ifRevision": 6,
    "render": {
      "width": 1280, "height": 720, "samples": 9,
      "view": "iso", "environment": "studio", "background": "gradient",
      "appearances": {"body1": "brass"}
    }
  }
}
```

每次调用使用独立设置，默认从等轴测视角自动取景。`only` 指定实体、曲面或装配零部件 ID。`appearances` 将对象 ID 映射到材料库 ID，空键代表整体外观，只作用于图片。尺寸每边 64–8192 像素，总计不超过 3400 万像素，`samples` 可选 1、4、9、16、36 或 64。文件名支持 `.png`、`.jpg` 和 `.jpeg`，`background:"transparent"` 需要 PNG。成功后返回路径、尺寸、采样数、文档 ID、修订号与 `renderer:"cpu-raytrace"`。取消或文档变动时保留原目标文件。需要普通视口截图时使用 `inspect what=snapshot`。

## 1. 服务概览与生命周期

- **默认监听地址**：`http://127.0.0.1:1206/mcp`（应用启动时默认自动开启）
- **健康检查**：`GET http://127.0.0.1:1206/health`
- **协议实现**：标准 MCP Streamable HTTP（`POST` / `GET` / `DELETE` / `OPTIONS /mcp`，JSON-RPC 2.0），并附带兼容旧客户端的 Legacy SSE 回退端点（`GET /sse` + `POST /message`）
- **协议版本协商**：支持 `2025-06-18`（默认）、`2025-03-26`、`2024-11-05`，支持 `Mcp-Session-Id` 会话管理与 `MCP-Protocol-Version`
- **服务标识**：`name: "openSolid"`，`version: "3.6.0"`
- **实时 GUI 同步**：所有通过 MCP 执行的变更均写入参数化 `cad.Document`、进入标准撤销/重做栈，并经单调递增工作区修订号触发 `document:changed` 事件，打开的 openSolid 窗口会实时刷新 3D 模型与特征树，同时向已连接的 SSE 客户端推送 `notifications/resources/updated`。

### 启动独立建模进程

要让桌面与模型共用同一文档，请连接已打开窗口的 HTTP 服务。希望客户端按需启动一份独立工作区时，可以直接调用桌面包中的可执行文件。两种独立模式均不打开窗口、不自动恢复上一次会话。每次启动都有新工作区。需要保留结果时，请先用 `workspace` 的 `save` 操作显式保存再退出。进程仍有当前用户权限，建议只接入可信客户端。

| 客户端 | 启动方式 | 生命周期 |
|---|---|---|
| 支持本地命令的 MCP 客户端 | `--mcp-stdio --profile=text` | [标准输入输出传输](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports)。不监听端口，按顺序处理请求。每行一个 UTF-8 JSON-RPC 对象，每个请求至多 4 MiB。关闭输入流后退出 |
| 浏览器外的 HTTP 客户端或 Python SDK | `--mcp-http` | 复用回环地址和协议协商，各客户端用 URL 查询串选择工具集。绑定失败会退出。发送中断信号或 SIGTERM 关闭服务 |
| 需要控制已打开的桌面 | 正常启动应用，连接 `/mcp` | 同步到活动文档。退出应用时释放监听端口 |

macOS 上可以使用以下客户端配置。Windows 改为安装目录里的 `openSolid.exe`，Linux 用安装的 `opensolid` 路径。省略 `--profile` 时列出完整的 11 个工具。两个独立模式都支持追加 `--gb-views`，采用左视图与第一角法。省略该参数时默认用右视图与第三角法，不读取桌面偏好。`OPEN_SOLID_MCP_DISABLED=1` 同样会禁用这两种模式。

```json
{
  "mcpServers": {
    "openSolid": {
      "command": "/Applications/openSolid.app/Contents/MacOS/openSolid",
      "args": ["--mcp-stdio", "--profile=text", "--gb-views"]
    }
  }
}
```

独立进程的 `inspect` 查询 `{"what":"runtime"}` 会返回 `"viewport":"headless"`。数值投影可直接使用。需要图片时选择软件快照。

### 小模型接入与参数纠错

默认端点提供 11 个工具。零件建模建议连接 `http://127.0.0.1:1206/mcp?profile=part`，省略装配和工程图，并展开基本体、特征的常用参数。只需六个工具时用 `?profile=part_lite`，保留 `workspace`、`inspect`、`create_primitive`、`create_feature`、`build_part`、`manage_feature`。会话记住所选配置。配置仅裁剪 `tools/list`，不限制工具调用权限。

- 用 `inspect({"what":"schema"})` 查看已有指南索引，加 `"kind":"hole"` 获取单项说明与示例，也可读 `opensolid://schema/hole`。指南覆盖常用种类，未列出的高级特征见下文工具参考。
- 基本体、特征及草图支持顶层与 `params` 传参。可识别 `pos`、`dia`、`r`、`filletRadius` 等常见别名及下划线写法。未知字段可能被忽略，请检查 `warnings`。出错时优先参考对应的 `Example`。草图原生 `pts:[{x,y}]` 与轮廓 `points:[[u,v]]` 格式不同。
- 世界坐标按 X、Y、Z 排列，Y 向上。长方体用 `worldCenter` 加 `size3` 或 `min` 加 `max`。圆柱、管、圆锥可用 `from` 和 `to`。局部 `center` 只传两项，默认上视面对应 X、−Z。
- `attach` 支持 top、bottom、front、back、left、right，也可传 `{"face":"top","featureId":"$last"}`。按给定方向选择外侧平面，同位置优先大面。坐标原点为世界原点在平面上的投影。贴面切除默认朝内。多实体或复杂阶梯面建议指定 `bodyIndex` 或查面后用 `faceTopoId`。
- `box.cornerRadius` 小于短边的一半。孔阵列用 `boltCircle` 或 `rectGrid`，例如 `{"center":[0,0],"nx":2,"ny":2,"dx":80,"dy":50}`。每个阵列最多 256 个孔，圆周起始角 `startAngleDeg` 以度为单位。

以下是 `model_part` 提示词中的可执行 `build_part` 参数。在新零件上依次生成圆角底板、凸台和六个通孔。

```json
{"newPart":true,"strict":true,"ops":[
  {"type":"primitive","params":{"kind":"box","width":100,"height":80,"depth":12,"cornerRadius":8}},
  {"type":"primitive","params":{"kind":"cylinder","attach":"top","radius":22,"depth":18}},
  {"type":"feature","params":{"kind":"hole","attach":"top","diameter":6,"boltCircle":{"diameter":66,"count":6},"through":true}}
]}
```

成功后检查 `summary.deltaVolume`（整批体积变化）、`summary.size`（世界轴尺寸）和 `summary.warnings`。单步创建时直接读同名字段。切除体积变化绝对值小于 0.0001、合并凸台后实体数增加，或实体网格的开边、非流形边数量增加时，默认返回警告。单步或整批设置 `strict:true` 会让异常步骤失败。体积差只能反映整体变化。孔向导的原始孔位可用 `inspect` 的 `holes` 复核，后续阵列生成的副本请单独用探针检查。默认整批回滚，`detail.opIndex` 从 0 开始，`succeededOps` 表示回滚前成功数，`boundsBeforeFailure` 为失败步骤之前的实体范围。仅在明确接受部分成功时用 `rollbackOnError:false`，并检查 `ok` 和 `errors`。

**合并与缺料检查**。凸台的 `merge:true` 需要材料相交或共用一片接触面。仅包围盒相交、点接触或棱接触的独立凸台会保留为不同实体。有意创建独立实体时用 `merge:false`。

- `inspect({"what":"check"})` 和批处理的 `check` 对实体网格分别统计 `openEdges`（只有一个邻面的边段）和 `nonManifoldEdges`（超过两个邻面的边段）。后者非零时，`valid` 和 `watertight` 均为 false，`nonManifoldNear` 给出一个异常边段的中点，按世界 XYZ 排列，单位为 mm。边段数量随网格划分变化。即使 `bodyCount` 为 1 且没有开边，也可能存在零厚度连接。
- 例如耳板底部已经并入底板，轮廓闭合线却只在一条棱上接触立柱。用 `views` 的 `probes` 查看接缝两侧的材料厚度，按设计修改闭合线，使耳板与立柱共面贴合或有体积重叠。顶层 `strict:true` 还会拒绝最终仍有开边或非流形边的实体网格。检查无法推断所有设计意图，合法的孔槽或没有接触的局部缺口仍需核对。
- `inspect` 的 `faces` 和可解析的 `pick` 命中项可带 `planarRegion`。同一实体内、同一次重建中共享该值的来源面在视口中一起高亮。建立支撑引用继续使用实际命中的 `topoId` 或 `faceTopoId`。

复杂零件可分为基体、切除与孔、圆角与倒角三个小批。在主形体完成和交付时调用 `inspect`，传入 `{"what":"snapshot","source":"software","view":"multi","width":640,"height":480,"quality":70}` 查看带方向轴和尺寸的快照。需要防止覆盖并发修改时，对 `create_primitive`、`create_feature`、`build_part` 或 `workspace(action=undo)` 传入最近摘要里的 `docId` 及 `ifRevision`（取 `revision`）。出现 `revision_conflict` 时先重新读取摘要。

### AI 自主设计闭环：意图、验收、修正与交付

以下 7 项能力复用现有 11 个工具。用 `inspect {"what":"schema","kind":"index"}` 找到能力，再按 `kind` 查询参数与示例，包括 `workspace`、`design`、`configure`、`assembly`、`drawing` 和 `export`。读写和导出时，`docId` 与 `ifRevision` 保护活动文档。跨文档先执行 `workspace action=switch`，读取新修订号。`workspace action=save` 也会增加修订号，下一次调用使用保存结果顶层的 `docId`、`revision`。遇到 `revision_conflict` 时先确认当前文档和修订号，再决定是否重试。完整案例见[法兰轴套总成](scripts/ai-flange/README.md)。

| 能力 | 调用入口 | 主要结果 |
|---|---|---|
| 保存设计意图与参数关系 `design_intent` | `workspace {"action":"design_intent","params":{"action":"set","goal":...,"requirements":[...],"assumptions":[...],"openQuestions":[...],"variables":{...},"parameters":{...},"acceptance":[...]}}` | 目标、需求、假设、待确认问题、验收项随零件存入 `.osd` v47；同一调用可原子写入变量/公式；`get` 或 `inspect what=design` 读回，`clear` 只清除意图 |
| 综合检查零件 `validate_part` | `inspect {"what":"validate_part"}` | 合并重建错误、网格完整性、可选的 OCCT 精确评估和验收项；`ok=false` 时 `issues` 给出结构化失败原因 |
| 可制造性 `check_manufacturability` | `inspect {"what":"manufacturability","params":{"minHoleDiameter":3,"requireThroughHoles":true,"maxBlindHoleDepthDiameterRatio":6,"requiredDraftAngleDeg":1,"pullDirection":[0,1,0],"allowMultipleBodies":false}}` | 仅评估明确提供的规则和实体有效性；`notChecked` 明确列出未检查的壁厚、刀具可达性、内角、公差等，不等同于生产认证 |
| 比较修改前后 `compare_revision` | `inspect {"what":"compare","params":{"undoSteps":1}}` | 将当前提交模型与对应撤销记录的历史模型精确双向差集，返回 `missing`/`extra`、`volumeDelta`、`changed`；不改动文档或撤销栈。也可继续用 `referenceDocId` 比较另一打开零件 |
| 修复失效引用 `repair_references` | `manage_feature {"action":"repair_references","featureId":"...","params":{"docId":"...","ifRevision":7}}` | 无 `replacements` 时只列出失败绑定；加 `source` 查历史前缀兼容候选。给出显式替换时**默认试算**，`preview:false` 才提交，绝不猜测分裂或合并候选 |
| 自动生成 BOM `generate_bom` | `assembly {"action":"generate_bom","docId":"...","revision":7,"params":{"requireExact":true}}` | 按零件、配置、材料、密度和说明聚合，返回每行数量、`kgEach`、`totalKg`、`componentIds`、总数量和总质量。`massBasis` 标明 `occt` 或 `mesh` |
| 检查工程图 `validate_drawing` | `drawing {"action":"validate_drawing","params":{"requireBom":true,"requireLinkedDimensions":true,"requireInsideFrame":true,"requireExact":true}}` | 活动图纸检查视图投影与导出状态，各页检查来源、尺寸关联、公差、图框、明细表和序号。`requireExact` 重新用 OCCT 核对明细表质量 |

`validate_part` 默认使用设计意图中的 `acceptance`。显式 `checks` 临时替换，`checks:[]` 跳过自定义验收。未解决的 `openQuestions` 会产生警告。

- `size`、`boundsMin`、`boundsMax` 期望 `[X,Y,Z]`（mm），另有 `volume`（mm³）、`bodyCount` 和布尔值 `watertight`。长度默认容差 0.001 mm，体积默认 `max(0.01, |expected|×10⁻⁶)` mm³，可逐项指定 `tolerance`。`requireExact:true` 使用 OCCT 积分体积，并在请求包络验收时测量封闭实体的六个极值。核对 `volumeBasis`、`boundsBasis` 及 `checks[].basis`。独立开放曲面不支持精确实体包络验收。
- `holeCount` 默认统计活动孔向导原始孔位。对单个孔位绕垂直于草图的轴整圈均布、含种子至少三孔的阵列，传入**阵列** `featureId` 统计种子和副本。`holeDiameter`、`holeThrough`（布尔）、`holePitch`（两孔中心距）、`boltCircleDiameter`（节圆直径）均需指定相应的特征。孔验收依据特征定义，切除后的实际孔壁可用 `inspect what=measure` 单独核对。
- `inspect what=compare_revision` 和 `what=check_manufacturability` 分别是 `compare`、`manufacturability` 的别名。制造规则只检查显式参数，拔模检查按离散面法线估算。

```json
{"action":"design_intent","params":{
  "action":"set","goal":"80×50×8 安装板，两个 Ø10 通孔，孔中心距 50 mm",
  "requirements":["两孔对称布置"],"assumptions":["材料 Q235，未注公差 ±0.1 mm"],"openQuestions":["表面处理？"],
  "variables":{"W":"80mm","H":"50mm","t":"8mm","span":"50mm","bore":"10mm"},
  "parameters":{"<基体特征ID>.width":"W","<基体特征ID>.height":"H","<基体特征ID>.depth":"t","<孔特征ID>.diameter":"bore","<孔特征ID>.pitch":"span"},
  "acceptance":[{"name":"外形","kind":"size","expected":[80,8,50],"tolerance":0.001},{"name":"两孔","kind":"holeCount","expected":2}]
}}
```

```json
{"what":"validate_part","params":{"requireExact":true,"checks":[{"name":"孔距","kind":"holePitch","expected":50,"featureId":"<孔特征ID>"},{"name":"孔径","kind":"holeDiameter","expected":10,"featureId":"<孔特征ID>"}]}}
```

#### 先验收批次，再按修订号提交

`build_part` 的 `$opN` 按操作位置从 1 计数，可用于 `attach.featureId`、`plane`、`sourceFeature`、草图引用、配置参数键和验收项 `featureId`。`$last` 在参数键和验收项中指当前特征树最后一个特征。下面用基体顶面支撑一个孔，完整圆周阵列含种子共六孔。

```json
{"newPart":true,"strict":true,"dryRun":true,
 "ops":[
   {"type":"primitive","params":{"kind":"cylinder","plane":"top","diameter":120,"depth":12}},
   {"type":"feature","params":{"kind":"hole","attach":{"face":"top","featureId":"$op1"},"points":[[46,0]],"diameter":8.5,"through":true}},
   {"type":"feature","params":{"kind":"circularPattern","sourceFeature":"$op2","axis":"y","angle":360,"count":6}},
   {"type":"design_intent","params":{"goal":"等角六孔法兰盘","variables":{"D":"120mm","N":"6"},
     "parameters":{"$op1.diameter":"D","$op3.boltCircleDiameter":"D-28mm","$op3.count":"N"},
     "acceptance":[{"name":"外形","kind":"size","expected":[120,12,120]},
       {"name":"孔数","kind":"holeCount","featureId":"$op3","expected":6},
       {"name":"节圆","kind":"boltCircleDiameter","featureId":"$op3","expected":92},
       {"name":"贯穿","kind":"holeThrough","featureId":"$op3","expected":true}]}}],
 "inspect":{"what":"validate_part","params":{"requireExact":true}}}
```

验收失败会返回 `ok:false` 和 `inspection.issues`，不发放 `commitGuard`。通过后去掉 `dryRun`、`inspect`，把 `commitGuard` 中所有字段合并到请求顶层并重放相同 `ops`。后续使用正式结果的 `createdIds`。改参后再运行 `validate_part`，用 `compare_revision` 和 `params.undoSteps:1` 核对材料变化。

#### 让装配、工程图和 BOM 随零件更新

1. `assembly action=pattern` 的 `params.pattern` 可传 `{"kind":"pattern_driven","hostCompId":"c2","hostFeatureId":"f14","sourceIds":["c9"]}`。先将种子零件与种子孔配合，后续副本跟随孔阵列。独立圆周阵列可用 `{"kind":"circular","sourceIds":["c9"],"count1":6,"axisOrigin":[0,0,0],"axisDir":[0,1,0],"angleDeg":360,"equalSpacing":true}`。轴和方向可用三元素数组或 `{x,y,z}`。
2. `inspect what=ray` 返回 `basis:"mesh"`，用于查看穿透顺序和近似厚度。挡肩贴合时两个组件最短距离可为零。要测同轴径向间隙，给 `inspect` 传 `{"what":"measure","params":{"requireExact":true,"refs":[{"componentId":"c9","faceTopoId":"f7:side:0:0:0"},{"componentId":"c2","faceTopoId":"f13:hole:e12:wall"}]}}`，确认 `basis:"occt"`。示例中的 ID 取自法兰轴套总成。
3. `assembly action=generate_bom` 优先使用可用的 OCCT，强制精确时传 `requireExact:true`。`start` 从 0 起，`limit` 默认 24、上限 64。合计覆盖全部页，每行最多列出 32 个实例 ID，超出时返回 `truncatedComponentIds`。压缩或排除在 BOM 外的组件不计入。
4. `drawing action=auto_balloon` 或 `add_bom` 传 `requireExact:true`，按产品精确体积和装配密度计算单件质量。保存精确体积或圆柱轮廓端点引用时使用 `.osdrw` v13。源几何改变后，失效质量标为 `unavailable`，省略质量值并阻止导出。用 `drawing action=inspect` 读取表 ID、当前文档 ID 和修订号，再发 `{"action":"refresh_bom","id":"bom6","docId":"…","revision":7}`。只重算指定表，保留位置、说明覆盖和已有序号引线。
5. `drawing action=inspect` 加 `viewId` 读取 `circlePicks`、`rimPicks` 和可用的 `boltCirclePicks`，加 `includeAnnotations:true` 查看内框、注释和序号位置。拾取与注释支持 `start` 和 `limit`。创建尺寸时用 `dimension.componentId` 区分重合投影，读回 `dimensions[].componentIds` 和 `status`。`requireLinkedDimensions:true` 会拒绝无法建立关联的线性尺寸。按 `dimensionId` 查询可读到 `labelBounds`，顺序为 `[左,下,右,上]`，单位为纸面毫米。`requireInsideFrame:true` 核对排版和旋转后的整段尺寸文字。字体宽度为估算值，重叠与引线位置仍需目视确认。
6. 轴向剖面可用 `drawing {"action":"add_view","viewKind":"section","parentViewId":"dv4","scale":1,"pos":[335,159],"sectionLine":{"mode":"straight","label":"A","start":[232.9,99.9271],"end":[232.9,136.9271],"flipDir":true}}`。示例从右视图中心引出 A-A，剖切线起止点和 `detailCircle.center` 都接受 `[x,y]` 或 `{x,y}`。通过 `inspect` 读取剖面视图的 `scale`、`bounds` 和 `hatchLineCount`，再对照导出的图纸检查剖切位置。交付前和重开后均核对 `validate_drawing` 的 `ok`、`exportReady` 和 `warnings`。

#### 区分两孔距离与节圆直径

两孔间尺寸跟踪选中的两个孔。六孔改为八孔后，原来相对的两孔可能只隔 135°。即使 `status` 仍为 `linked`，它们的水平距离也只有 81.94 mm，不能代表 Ø96 节圆。

在正视孔口的视图读取 `boltCirclePicks.patterns`。单孔向导绕垂直轴整圈均布、孔数为偶数且至少四孔、种子和对置孔有可识别整圆时，可以按阵列标注节圆。下面的 ID 来自示例。创建时用 `add_dimension`，修复已有尺寸时用 `reattach_dimension` 并带原 `dimensionId`。省略 `p1` 和 `p2`。

```json
{"action":"add_dimension","viewId":"dv3","params":{"dimension":{"kind":"linear","componentId":"c2","boltCircleFeatureId":"f14","textPos":[117.4,174]}}}
```

- 该尺寸随孔数重选对置孔，随节圆直径更新读数。改为奇数孔、局部阵列或丢失对置孔时会进入 `dangling`，修复前不能导出。保存节圆引用使用 `.osdrw` v13。
- `drawing {"action":"validate_drawing","params":{"expectedDimensions":{"ddim20":96}}}` 按当前图纸尺寸 ID 验收最多 64 个正公称值。要求模型关联，数值允许偏差 0.001 mm。缺少尺寸返回 `dimension_missing`，未关联或偏离目标返回 `dimension_mismatch`。即使模型数值正确，指定尺寸的显示文字被覆盖时也会报告 `dimension_text_override`。`inspect` 在这类尺寸上返回 `textOverridden:true`。`ok` 包含这些额外要求，`exportReady` 只表示图纸本身能否导出。交付应同时满足两者。
- 自由文本说明需要显式更新。用 `includeAnnotations:true` 获取 ID 和位置，再调用 `drawing {"action":"update_note","id":"note24","docId":"…","revision":7,"params":{"note":{"text":"8 × Ø8.5 通孔均布在 Ø96 节圆上，相邻孔夹角为 45°。"}}}`。只改文字会保留原位置、字号和引线。覆盖尺寸文字也需单独复核。

#### 保存可移动的原生文件夹

先保存各零件，再依次保存装配体和工程图。两次 `workspace` 保存均传 `params.relativeSources:true`，例如 `{"action":"save","path":"/path/to/法兰轴套总成.osa","docId":"…","ifRevision":7,"params":{"relativeSources":true}}`。同目录的 `.osd` 和 `.osa` 引用写成 `./文件名`，重新打开时按包含该引用的文件所在目录解析。普通重存保留已读取的相对链接，传 `false` 可改回绝对链接。其他目录的外部来源保持原路径，保存不会复制这些文件。交付时将整组文件一起移动，保留文件名。嵌入快照可能在源文件缺失时仍能显示几何，建议在副本中实际改参检查联动。

### 纯文本建模与验证

没有视觉能力或上下文较短的助手可连接 `http://127.0.0.1:1206/mcp?profile=text`（别名 `no_vision`）。工具列表保留 `workspace`、`inspect`、`create_primitive`、`create_feature`、`build_part`、`manage_feature` 和 `sketch`。同一个 `inspect` 也可用于默认端点。`profile` 只精简工具声明，不是权限控制。

**先读摘要，再按需取数。** 先发 `{"what":"summary"}`，从 `nextInspect` 中取一个对象原样传给 `inspect`。后续调用带 `docId` 和 `ifRevision`，人工改模后要重读摘要。新建空件可先查 `{"what":"schema","kind":"box"}`。已有零件可查三视图，随后按圆边中心探测厚度，或取穿过该点的剖面。`features`、`faces`、`edges`、`sketches` 默认分页。指定 `sketchId` 可分页查看图元和约束。其他配置在查询时传 `"start":0` 可启用精简结果。`start` 从 0 起，`limit` 默认 8、最大 24。收到 `truncated` 时不能把返回项数当作总数。

**先试算。** 以下是一次 `build_part` 调用的参数。预期得到 40 × 30 × 8 mm 的板，中间有直径 8 mm 的通孔。俯视探针分别落在孔中心和距孔中心 10 mm 的实料处，`totalThickness` 应为 0 和 8 mm。

<!-- text-workflow -->
```json
{
  "newPart": true, "strict": true, "dryRun": true,
  "ops": [
    {"type":"primitive","params":{"kind":"box","width":40,"height":30,"depth":8}},
    {"type":"feature","params":{"kind":"hole","attach":"top","diameter":8,"through":true}}
  ],
  "inspect":{"what":"views","view":"top","probes":[[0,0],[10,0]],"mapWidth":0}
}
```

`dryRun` 在隔离工作区重放，不改变当前模型、修订号或撤销栈。先看 `ok`、`check.valid`、`summary.warnings` 和 `inspection.views[0].probes`。试算支持内嵌 `views`、`section_view`、`holes`、`surfaces`、`exact`、`validate_part` 或 `compare`，不能和 `live` 一起使用。存在失败步骤时先修正操作。确认结果并取得 `commitGuard` 后，把其中的全部字段放回顶层，保留原 `ops`、`newPart`、`strict`，删掉 `dryRun` 和 `inspect`，再调用 `build_part`。提交时会重新构建，试算期间出现的临时标识不能用于后续编辑。

**按问题选择 `inspect` 参数。** 查询在零件或装配体的世界坐标进行，`bodyIndex` 从 0 起，省略时检查全部实体。方向用 `front/top/side/left/right/back/bottom` 之一或非零 `normal:[x,y,z]`。`side` 跟随设置，明确的左右方向始终保持原义。

| 要确认的内容 | 传给 `inspect` 的 JSON |
|---|---|
| 主视、俯视和侧视，含抽样字符图 | `{"what":"views"}` |
| 俯视图中横穿孔心的一行和两处材料厚度 | `{"what":"views","view":"top","at":[0],"probes":[[0,0],[10,0]],"mapWidth":0}` |
| 中厚度剖面的闭合环、孔、面积、周长和形心 | `{"what":"section_view","view":"top","at":[0]}` |
| 穿过给定世界点的斜剖面 | `{"what":"section_view","normal":[1,0,1],"origin":[0,4,0]}` |
| 离原点 4 mm、法向 +Y 的剖面 | `{"what":"section_view","view":"top","offset":4}` |
| 查找俯视可见面和附着坐标 | `{"what":"pick","view":"top","probes":[[10,0]]}` |

- `axes` 的三行依次为屏幕向右 U、向上 V、朝观察者的深度 N。坐标均相对世界原点，单位 mm。`modelMin/modelMax/size` 给出模型沿三轴的范围，`at` 指定 V 值，`rows[].materialU` 给出横向有料区间。`probes` 输入 [u,v] 对。`materialDepth` 是沿 N 合并的有料区间，`totalThickness` 累计这些区间的长度。`at` 和 `probes` 需指定单个视图，各至多 16 项。
- `mapWidth` 默认 20，0 仅返回数字，最大 64。字符图上方为 +V，`#` 为材料，`.` 为空。小孔可能落在采样点之间，`circles` 也可能是凸台。用探针、截面环和特征记录交叉验证。边界上出现 `warning` 时将探针稍移至面内。
- `section_view` 默认切在模型沿 N 的中间。`offset` 是沿 N 的有符号坐标，`origin` 指切面经过的世界点，两者只能选一个。`loops[].hole` 区分内外环，`sectionArea` 为扣孔后的总面积（mm²）。不同实体重叠区按各实体分别计算。遇到开口或分叉会给出 `openContours` 并省略面积。数值来自离散几何，最多保留四位小数，不代表制造公差或精确 B-rep 测量。
- `pick` 返回 `views[0].probes[i].hit`。未命中时为 `null`。命中零件平面时，可将 `hit.primitiveParams` 原样合入 `create_primitive`，再补 `kind` 和尺寸。其中的 `center` 已换算到该面的局部坐标，不要直接套用屏幕 UV。装配体返回零部件标识，曲面和装配面不给出可直接建模的参数。每次改模后重新拾取。
- 图像客户端可另用 `{"what":"snapshot","view":"multi"}`。数值三视图和剖面不依赖截图或可见窗口，也不把网格数组发给模型。

### 从世界射线和孔位查找异常

对上面的带孔板，`inspect` 可直接接收下列参数。也可通过 `{"what":"schema","kind":"ray"}` 或 `kind:"holes"` 读取参数说明。

| 要验证的结果 | 参数 | 预期 |
|---|---|---|
| 从世界点向下测厚 | `{"what":"ray","origin":[10,20,0],"direction":[0,-1,0],"layers":2}` | `materialDistance:[[12,20]]`，总厚度 8 mm。前后面分别距起点 12、20 mm |
| 定位隐藏的实体或组件 | `{"what":"ray","kind":"hidden","origin":[15,5,40],"direction":[0,0,-1]}` | 返回最近的隐藏项，可见实体不会挡住这次查询 |
| 穿过中心通孔 | `{"what":"ray","origin":[0,20,0],"direction":[0,-1,0]}` | `hit:null`，没有有料区间 |
| 孔向导设计与最终实体核对 | `{"what":"holes","limit":8}` | 第一个孔位 `axisCheck:"clear"`，`sourceWall:true` |

工作区能力 `isolate` 表示支持视口孤立。在多实体零件或装配体中调用 `manage_feature {"action":"isolate","params":{"docId":"p1","ifRevision":5,"ids":["body1","body3"],"mode":"hidden"}}`，使用当前文档 ID 和版本。选择 1 至 1024 个可见实体或顶层零部件，至少留下一个未选的可见项。其余项支持隐藏 `hidden`、透明 `transparent`，装配另支持线架图 `wire`。切换模式可省略 `ids`，退出时用 `exit` 并省略 `ids`。每次使用响应中的新 `revision` 作为下一次的 `ifRevision`。响应的 `isolation` 给出模式、总数、最多 32 个 ID 与截断标志，退出时为 `null`。孤立不会写入文件或撤销记录，导出仍采用文档原有的显隐状态。

工作区能力 `visibilityRay` 表示支持 `kind:"visible"` 与 `kind:"hidden"` 两种只读定位方式。仅给射线起点和方向，可带 `docId`、`ifRevision` 防止误读其他文档。依据当前显示姿态（包括爆炸比例）和显示网格判断，范围含未加载的视口页。命中时 `hit` 含 `kind`（`body`、`surface` 或 `component`）、`id` 与 `distance`（mm），没命中为 `null`。子装配返回顶层拥有者。带 `pattern:true` 的生成实例无法独立切换。对可编辑项可用 `manage_feature(action="set_visible",kind=…,featureId=…,visible=true)`。显示射线不测厚，不支持 `bodyIndex`、`layers`、`limit` 或 `requireExact:true`。

不指定 `kind` 的 `ray` 采用世界坐标 XYZ，方向会归一化，距离沿正向从起点算起。射线从实体内部出发时，第一个有料区间从 0 开始。命中平面时可复用 `hit.primitiveParams`。需要穿过多层时，按 `moreHits` 与 `nextInspect` 继续查询。恰好擦边或共面的结果可能不唯一。

`holes` 只查当前零件中有效的孔向导孔位。可传 `featureId` 限定特征，`start` 从 0 开始，`limit` 默认 8，最大 24。每一行含孔在特征内的编号 `site`（从 1 开始）、`entry`、`axis`、`design`、原始孔壁是否保留 `sourceWall` 及沿轴线的剩余材料总厚度 `remainingThickness`。

- 通孔的 `clear` 表示轴线上没有材料。`material_ahead` 表示前方仍有材料，可能来自另一个实体。
- 盲孔比较 `firstMaterial` 和包含钻尖的 `design.totalDepth`。`at_tip` 表示差值在 0.0001 mm 内，`before_tip`、`past_tip`、`no_bottom` 分别表示提前、延后遇到材料和未找到孔底。`ambiguous` 表示区间不可靠。
- `reviewIndices` 给出本页需复核的孔在本次查询中的零基序号。`nextInspect` 包含下一页（若有）、首个可疑孔或本页首孔的轴向射线与过轴剖面。直接复用参数即可保留版本保护。将 `build_part` 试算中的 `inspect` 改为 `{"what":"holes"}` 可在提交前检查，试算只返回位置与数值，不生成依赖临时标识的后续调用。
- 结果基于离散几何。孔轴通畅不能证明孔径正确。阵列副本、导入件和其他切除请另用 `views`、`ray` 和 `section_view` 检查。

### 选择单个环或相切组

1. 在零件上用 `{"what":"edges"}` 获取边线的 `topoId`。将它填入 `{"what":"edges","kind":"loop","id":"<topoId>"}`，可加 `params.faceTopoId` 指定相邻面。
2. `topoIds` 给出该闭环中的边，`nextInspect` 继续同一环，`otherLoop` 切换到另一侧的面。查相切链用 `kind:"tangent"`。相切面用 `what:"faces"` 和面的 `topoId`。每页最多 24 项。边链支持直线和圆弧，面组支持共享直母线的平面与圆柱面。
3. 编辑草图时可把返回的 `convertParams` 直接传给 `sketch`。其中 `action:"convert"`、`params.selection` 和种子边指定整组投影，分页不会截短选择。超过 2,048 条边时不提供整组转换。文档发生变动后请重新取边和检查投影。

### 按深度与草图对象查询

在带孔板例子里，按下表选取参数。数值投影保持正交，独立于界面已启用的透视效果和选择过滤器。

| 目的 | 工具 | 参数 |
|---|---|---|
| 从同一位置获取前后面 | `inspect` | `{"what":"pick","view":"top","probes":[[10,0],[0,0]],"layers":2}` |
| 查询当前草图第一条线的可寻址点 | `inspect` | `{"what":"sketches","kind":"points","id":"$1"}` |
| 查看已转换图元的来源边、端点和方向 | `inspect` | `{"what":"sketches","kind":"projections","limit":8}` |
| 查最后一个图元的驱动和参考尺寸 | `inspect` | `{"what":"sketches","kind":"dimensions","id":"$last"}` |
| 从第一段向两端追踪线链 | `sketch` | `{"action":"select_chain","params":{"entityId":"$1"}}` |

- `pick` 默认只给最近的 `hit`。`layers` 为 2 至 8 时，`behind` 依次给出射线穿过的其他表面。总层数包含首个命中，每次探针数乘层数不得超过 32。`depth` 是点沿观察轴的有符号坐标，越大越靠近观察者。`moreHits:true` 表示仍有未列出的更深命中。装配的 `componentId` 区分同一零件的不同实例。附着前请看命中本身的 `warning` 和 `primitiveParams`。
- `sketches` 传 `kind` 或 `id` 时默认查询正在编辑的草图。已退出编辑时传 `sketchId`。可选 `entities`、`segments`、`points`、`projections`、`dimensions`、`relations`，结果在 `sketches[0]` 的同名字段。`id` 支持实际图元 ID、`$1` 或 `$last`。尺寸和关系也可按其自身 ID 查。点记录里的 `entityId`、从零开始的 `pointIndex` 与 `point` 可用于构造 `sketch` 的 `move` 试算。`nextInspect` 延续原筛选和版本。用 `inspect` 的 `{"what":"schema","kind":"sketches"}` 查看示例。
- `select_chain` 是只读查询。`entityIds` 是有序 ID，`ends` 给出开口位置，`branches` 标明停止扩展的分支点。`closed` 为真也可能含构造线，拉伸前可执行 `check_profile`。默认每次 64 段，`params.limit` 最大 256。若有 `nextSketch`，原样交给 `sketch` 读取下一页。
- 编辑草图时，`add_entities` 可附 `docId`、`ifRevision`、`sketchId`。同一批任一段或约束无效，整批回滚。下例可在空草图试用，第二段接上一段终点，第三段指定第一段起点。`tangentArc` 与 `normalArc` 各传一个终点，可从直线、圆弧和开放样条的端点起弧。`reverse` 选择相反起弧方向。保存为普通圆弧及其重合、相切或垂直关系。

```json
{"action":"add_entities","entities":[
  {"kind":"line","pts":[{"x":-40,"y":0},{"x":0,"y":0}]},
  {"kind":"tangentArc","pts":[{"x":20,"y":20}]},
  {"kind":"normalArc","from":{"entity":"$1","point":0},"reverse":true,"pts":[{"x":-50,"y":-10}]}
]}
```

### 读出界面性能

只查窗口和画布类型可调用 `inspect {"what":"runtime","kind":"workspace"}`。桌面窗口收到文档和命令状态后，`workspaceUI` 为 `"mygo"`。画布页带有 `data-native-canvas` 标记且未检测到旧工作区根节点时，`canvasOnly` 为 `true`。无窗口时这两个字段为 `null`，`viewport` 为 `"headless"`。诊断不包含控件树、输入值或网格。快照继续来自嵌入的画布页。

在桌面版「视图定向」面板或立方体上选好方向后，可用 `inspect {"what":"snapshot","source":"live","view":"current"}` 读取当前模型画面。方向选择属于相机状态，快照只包含模型视口的渲染画面。

完整运行状态及 `kind:"workspace"` 在 WebGL 视口创建后可返回 `webglProfile`。`standard` 使用标准上下文请求，`compatibility` 使用关闭多重采样和默认适配器偏好的重试请求，`software` 表示应用以 WebView2 软件模式启动。该字段记录启动配置。若上下文无法创建，`viewport` 为 `"unavailable"`，工作区仍可到达 `boot:"ready"` 并提供软件快照。显式请求 `source:"live"` 的三维视觉快照会返回不可用。

`inspect {"what":"runtime","kind":"progress"}` 只读取当前窗口的进度条状态，无需等待模型锁或画布响应。显示时返回 `visible:true` 和 `progress`，其中 `operation` 为操作名，`stage` 为当前阶段，`system` 表示是否使用系统控件。处理视图或整册 PDF 时，`current` 与 `total` 给出当前项序号（从 1 开始）与总数。无窗口、空闲或仍处于 150 毫秒显示延迟内时返回 `{"visible":false}`。操作结果以原请求的返回值为准。

桌面模式中，`inspect` 的 `{"what":"runtime"}` 可读 `projection`、物理缓冲区 `width/height`、像素比 `dpr` 和生效中的 `selectionFilters`。装配体的 `instancedCopies` 表示参与合并绘制的实例数。连续中键或滚轮操作结束后，静止帧提交时才发布 `navigation`。它给出手势 `gesture`、运动中和静止时的宽高、`adaptive`、最后一帧场景绘制调用数 `calls`、帧间隔数量、均值、中位数及 P95（毫秒）。`fps` 来自平均提交间隔，`submitP95Ms` 是视口向 WebGL 提交绘制所花时间的 P95，包含可能的驱动等待。二者均不能直接测得 GPU 完成时间。至多保留 180 个间隔，少于 3 个时跳过。切换文档、修订号或视口投影后会清除上一次结果。

只查导航可用 `inspect {"what":"runtime","kind":"navigation"}`，仅返回 `viewport` 与 `navigation`，无样本时后者为 `null`。`over24Ms` 统计最近至多 180 个提交间隔中超过 24 ms 的次数，包含输入停顿，不能直接换算成丢帧数。`fallback` 表示本次手势有帧进入 macOS 持续慢帧处理模式，允许延后稠密曲面轮廓重算。该标志与导航开始时的缓冲区降采样独立。`displayLink` 表示最后一个移动帧是否由 macOS 原生显示时钟触发，`blurredFrames` 是该手势实际提交动态模糊绘制的帧数。停手后的清晰重绘不计入移动帧。macOS 可请求 120 Hz，`fps` 只统计视口提交节奏，无法证明显示器实际呈现了每一帧。诊断不返回原始采样序列或网格。

装配导航的最后一个移动帧会报告 `deferredAssemblyEdges` 和 `culledAssemblyCopies`。前者表示该帧暂缓绘制高密度普通着色边线，后者统计因整批位于画面外而跳过的重复实例数量。选中轮廓仍可见。停止导航后及实时截图时恢复原显示精度。

连续调整视口大小时，`width` 和 `height` 可能反映临时降采样后的绘图缓冲区。`dpr` 仍为设备像素比。实时快照会按常规分辨率绘制。

仅在打包测试显式启用 `OPEN_SOLID_TEST_PACKAGED=1` 和 `OPEN_SOLID_NAV_FENCES=1` 时，另一次逐帧回放会在 `navigation` 中报告 `fenceFrames`、`fenceMedianMs`、`fenceP95Ms`。它们分别是预热后的样本数、输入到 GPU 完成绘制的中位数和 P95。计时包含 WebView 调度和轮询开销。日常查询不会触发测试或等待 GPU。测量条件与复测命令见[高分屏硬件实测](GUIDE.md#高分屏硬件实测)。

### 环境变量配置

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `OPEN_SOLID_MCP_ADDR` | `127.0.0.1:1206` | 覆盖监听地址（强制仅允许回环地址 `127.0.0.1` / `localhost` / `[::1]`，拒绝非回环绑定） |
| `OPEN_SOLID_MCP_DISABLED` | 未设置（默认启用） | 设为 `1`、`true` 或 `yes` 时禁用 MCP 服务启动 |

### 端口占用、安全与退出释放

- **安全边界**：仅绑定回环网卡；校验请求 `Host` 与 `Origin` 头，拒绝非本机浏览器来源（返回 `403 Forbidden`）以防 DNS Rebinding，同时允许无 `Origin` 头的 CLI / SDK 客户端接入。
- **端口冲突降级**：若 `1206` 端口已被占用（例如启动第二个实例），应用记录日志 `mcp: disabled (...)` 后继续正常启动桌面窗口，不会崩溃。
- **退出即时释放端口**：应用退出时通过幂等 `stopMCP`（挂接 `defer`、`app.OnWillQuit`、`app.OnQuit` 及 `SIGINT`/`SIGTERM` 信号处理）立即关闭所有活跃 SSE 连接与 TCP Listener 并释放 `1206` 端口。收到 `SIGINT`/`SIGTERM` 时即使当前文档存在未保存修改也不会阻塞在确认弹窗，确保干净退出并释放端口。

---

## 2. 客户端接入配置

下面的 HTTP 示例可连接正常窗口或 `--mcp-http`。先启动服务，确认 `http://127.0.0.1:1206/health` 返回 `{"status":"ok",...}`。

### Antigravity / 通用 Streamable HTTP MCP 客户端

```json
{
  "mcpServers": {
    "openSolid": {
      "url": "http://127.0.0.1:1206/mcp"
    }
  }
}
```

### Cursor (`~/.cursor/mcp.json` 或 `.cursor/mcp.json`)

```json
{
  "mcpServers": {
    "openSolid": {
      "url": "http://127.0.0.1:1206/mcp"
    }
  }
}
```

### Claude Code / Claude Desktop

使用 Claude Code CLI 直接添加远程（本地回环）HTTP MCP 服务：

```bash
claude mcp add --transport http openSolid http://127.0.0.1:1206/mcp
```

独立建模可用[原生 stdio 配置](#启动独立建模进程)。若仅支持 stdio 的客户端需要共享桌面窗口的工作区，可用 `mcp-remote` 转发到该窗口的 HTTP 端点。

```json
{
  "mcpServers": {
    "openSolid": {
      "command": "npx",
      "args": ["-y", "mcp-remote", "http://127.0.0.1:1206/mcp"]
    }
  }
}
```

### `curl` 快速验证

```bash
# 1. 健康检查
curl -s http://127.0.0.1:1206/health

# 2. 初始化会话并获取 Mcp-Session-Id
SESSION_ID=$(curl -si -X POST http://127.0.0.1:1206/mcp \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}' \
  | awk -F': ' 'tolower($1)=="mcp-session-id"{gsub(/\r/,"",$2); print $2}')

# 3. 发送 initialized 通知
curl -s -X POST http://127.0.0.1:1206/mcp \
  -H 'Content-Type: application/json' \
  -H "Mcp-Session-Id: $SESSION_ID" \
  -d '{"jsonrpc":"2.0","method":"notifications/initialized"}'

# 4. 列出工具
curl -s -X POST http://127.0.0.1:1206/mcp \
  -H 'Content-Type: application/json' \
  -H "Mcp-Session-Id: $SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'

# 5. 无草图一次调用构建带孔法兰盘（build_part）
curl -s -X POST http://127.0.0.1:1206/mcp \
  -H 'Content-Type: application/json' \
  -H "Mcp-Session-Id: $SESSION_ID" \
  -d '{
    "jsonrpc":"2.0","id":3,"method":"tools/call",
    "params":{
      "name":"build_part",
      "arguments":{
        "newPart":true,"title":"Flange",
        "ops":[
          {"type":"primitive","params":{"kind":"box","plane":"front","width":100,"height":80,"depth":12}},
          {"type":"primitive","params":{"kind":"cylinder","plane":"front","offset":12,"diameter":44,"depth":24}},
          {"type":"feature","params":{"kind":"hole","plane":"front","offset":12,"standard":"ISO","size":"M6","holeType":"counterbore","through":true,"points":[[-35,-25],[35,-25],[35,25],[-35,25]]}},
          {"type":"feature","params":{"kind":"chamfer","distance":1.5,"edgeFilter":"top"}}
        ]
      }
    }
  }'

# 6. 关闭会话
curl -s -X DELETE http://127.0.0.1:1206/mcp -H "Mcp-Session-Id: $SESSION_ID"
```

---

## 3. 核心设计原则：无草图建模与 Token 效率

1. **无草图直建（Sketchless-First）**：外部 Agent 无需按 GUI 方式逐步“新建草图 → 画边 → 添加约束 → 退出草图 → 拉伸”。使用 `build_part`、`create_primitive` 与 `create_feature` 可直接声明 3D 基本体或内联 2D 轮廓（`rect`、`circle`、`polygon`、`slot`、`ellipse`、`polyline` + 可选 `holes` 内孔），适配器自动在 `cad.Document` 中生成结构化隐藏草图与参数化特征，保持完整特征历史、可撤销、可保存为 `.osd` 并可导出 STEP/STL/3MF/OBJ。
2. **原子批处理（`build_part`）**：可在单次工具调用中顺序执行多步建模操作，默认 `rollbackOnError: true`（失败时完整回滚文档或清理新建的空白标签页，不留残留），并仅产生 1 条撤销记录，显著降低 Agent 往返轮次。
3. **精简工具集与零原始网格泄漏**：仅暴露 **11 个高杠杆工具**、**3 个只读资源**与 **1 个建模提示词**；所有工具和资源输出严格禁止返回 `positions`、`normals`、`edges`、`regionTris`、`capPositions` 等原始网格顶点/三角数组，只返回体积、表面积、包围盒、特征列表与按需过滤的 `topoId` 面/边摘要。

### 坐标与基准面约定

- 默认单位：`mm`（Y 轴朝上的右手坐标系，与 SolidWorks / 工程图视图基一致）
- `front` / `Front`：XY 平面，2D 局部轴 `(u, v) = (+X, +Y)`，拉伸法向 `+Z`
- `top` / `Top`：XZ 平面，2D 局部轴 `(u, v) = (+X, -Z)`，拉伸法向 `+Y`
- `right` / `Right`：YZ 平面，2D 局部轴 `(u, v) = (-Z, +Y)`，拉伸法向 `+X`
- `left` / `Left` 采用 YZ 平面，局部轴 `(u, v) = (+Z, +Y)`，拉伸法向 `-X`。设置中的「国标习惯」默认关闭。开启后标准侧视方向为左、新图纸使用第一角法。已有支撑、已保存的图纸和显式的 `right` 不会被改写。
- `create_primitive(kind="box")` 尺寸映射：`width` 沿平面局部轴 `u`、`height` 沿平面局部轴 `v`、`depth` 沿平面法向拉伸（例如在 `top` 面上：`width = X`，`height = Z`，`depth = Y`）；`cylinder` / `cone` / `prism` / `tube` 均支持以 `depth` 或 `height` 指定沿法向拉伸长度。
- 除标准基准面外，`plane` / `faceTopoId` 支持引用已有参考基准面 ID、已有实体平面 `topoId`（通过 `inspect(what="faces")` 查询），以及沿法向偏移 `offset`（mm）或自定义 `origin` + `normal`。

---

## 4. 工具、资源与提示词参考

### 11 个 MCP 工具

| 工具名 | 作用 | 核心参数 |
|---|---|---|
| `workspace` | 系统设置查询、多文档标签、文件读写、单位、撤销/重做、配置、设计意图与重建 | `action` 支持 `status` \| `settings` \| `references` \| `recent` \| `new` \| `open` \| `save` \| `list_recovery` \| `recover` \| `switch` \| `close` \| `set_units` \| `undo` \| `redo` \| `rebuild` \| `force_rebuild` \| `cancel_rebuild` \| `set_kernel` \| `configure` \| `design_intent`。可选 `docKind` (`part`\|`assembly`\|`drawing`\|`driveTrain`)、`docId`、`title`、`path`、`units` (`mm`\|`cm`\|`m`\|`in`)、`replace`、`params`。保存装配或工程图可传 `params.relativeSources`。取消重建需 `docId` 和 `ifRevision` |
| `inspect` | 只读查询几何、拓扑、设计验收与工程评估（零顶点数组） | `what`: `summary` \| `views` \| `section_view` \| `pick` \| `ray` \| `holes` \| `schema` \| `snapshot` \| `runtime` \| `dependencies` \| `references` \| `pmi` \| `surfaces` \| `design` \| `validate_part` \| `manufacturability` \| `profile` \| `flat` \| `wall` \| `cut_list` \| `exact` \| `faces` \| `edges` \| `features` \| `sketches` \| `sketches3d` \| `mass` \| `check` \| `measure` \| `section` \| `hole_standards` \| `compare`；可选过滤 `bodyIndex`、`planarOnly`、`normal`、`origin`、`direction`、`featureId`、`id`、`frameId`、`density`、`refs`、`standard`、`size`、`limit`（默认 50）；`compare` 支持 `params.undoSteps` |
| `create_primitive` | 无草图 3D 基本体（凸台或切除） | `kind`: `box` \| `cylinder` \| `cone` \| `sphere` \| `torus` \| `prism` \| `tube`；`op`: `boss`(默认) \| `cut`；支撑 `plane` / `faceTopoId` / `offset` / `center`；尺寸 `width`/`height`/`depth`/`radius`/`diameter`/`radius1`/`radius2`/`majorRadius`/`outerRadius`/`innerRadius`/`wall`/`sides`/`inscribed`/`midplane`/`reverse`/`merge`/`name` |
| `create_feature` | 无草图内联轮廓特征与二次实体特征 | `kind`: `sheet` \| `plastic` \| `weldBead` \| `surfaceExtrude` \| `surfaceLoft` \| `surfaceTrim` \| `surfaceBoundary` \| `surfaceFill` \| `surfaceBlend` \| `surfaceKnit` \| `thicken` \| `extrude` \| `revolve` \| `sweep` \| `pipe` \| `loft` \| `hole` \| `fillet` \| `chamfer` \| `shell` \| `draft` \| `rib` \| `pattern` \| `circularPattern` \| `mirror` \| `scale` \| `combine`；支持 `sketchId` 或内联 `plane`+`offset`+`profile`(+`holes`)、`profiles` / `profileSketchIds` 和 `ruled`（放样）、`pathPlane`+`pathProfile`(扫描)、`depth`/`endCondition`/`through`/`midplane`/`reverse`/`angle`/`axis`；孔向导 `points`/`standard`/`size`/`holeType`/`diameter`/`counterbore`/`countersink`/`drillPointAngle`；细节特征 `radius`/`distance`/`distance2`/`chamferAngle`/`tangentProp`/`thickness`/`shellOutward`/`edgeTopoIds`/`edgeFilter`/`faceTopoIds`/`faceFilter`/`neutralPlane`；阵列与修改 `sourceFeature`/`count`/`spacing`/`mirrorPlane`/`merge`/`scaleFactor`/`combineOp` |
| `build_part` | 原子多步无草图建件（单次调用、单步撤销） | `ops` 中每项有 `type` 和 `params`。类型为 `primitive` \| `feature` \| `ref_geom` \| `manage_feature` \| `sketch` \| `configure` \| `design_intent` \| `pmi`。可选 `dryRun`、`inspect`、`newPart`、`title`、`units`、`rollbackOnError`（默认 `true`） |
| `manage_feature` | 编辑、查询、删除或回退特征历史，以及修复失效拓扑引用 | `action`: `get` \| `update` \| `delete` \| `suppress` \| `reorder` \| `rollback` \| `repair` \| `repair_references` \| `rename` \| `set_visible` \| `isolate` \| `pmi`；`featureId`、`beforeId`、`name`、`visible`、`kind`、`params` |
| `ref_geom` | 基准面、参考轴、点与坐标系 | `action`: `add_plane` \| `edit_plane` \| `add_axis` \| `edit_axis` \| `delete_plane` \| `delete_axis` \| `point` \| `frame` \| `delete_datum`；平面类型 `offset`\|`angle`\|`midplane`\|`threePoint`\|`normal`；轴类型 `pointPair`\|`vertexPair`\|`pointNormal`\|`twoPoint`\|`twoPlane`\|`edge`\|`dir` |
| `sketch` | 显式 2D/3D 参数化草图与高级工具 | `action` 支持 `begin` \| `move` \| `reattach` \| `convert` \| `rebind` \| `detach` \| `check_profile` \| `repair_profile` \| `select_chain` \| `toggle_construction` \| `edit` \| `finish` \| `cancel` \| `delete` \| `add_entities`（含 `parabola`/`conic`/`partial_ellipse`/`centerpoint_arc_slot`） \| `add_relation` \| `add_dimension` \| `update_dimension` \| `diagnose` \| `repair` \| `fillet` \| `chamfer` \| `offset` \| `mirror` \| `trim` \| `pattern` \| `delete_entities` \| `add_text` \| `split` \| `dynamic_mirror` \| `transform` \| `block` \| `fully_define` \| `sketch3d`（通过 `params.op` 指定 `begin`/`edit`/`finish`/`cancel`/`delete`/`add_entities`/`add_constraint`/`update_dimension`/`delete_entities`/`delete_constraint`） |
| `export` | 导出活动零件、装配体、草图或工程图到磁盘 | `format`: `render` \| `design-csv` \| `pmi-csv` \| `flat-dxf` \| `bend-csv` \| `motion-csv` \| `step-exact` \| `iges` \| `fcstd` \| `sldprt` \| `sldasm` \| `slddrw` \| `f3d` \| `pdf` \| `pdf-all` \| `step` \| `stl` \| `3mf` \| `obj` \| `glb` \| `svg` \| `dxf`；`path`；渲染设置使用 `params.render`；三维零件可选 `frameId`；导出草图 DXF 时可选 `sketchId`；可用顶层或 `params` 内 `docId`/`ifRevision` 保护活动页，不选择其他标签 |

工程图 `pdf`、`pdf-all` 和 `svg` 嵌入 GB 制图字库。工程图 `dxf` 的可编辑文字样式引用 [OpenSolidDrawingGB.ttf](src/assets/fonts/OpenSolidDrawingGB.ttf)，接收端 CAD 可通过安装该字体或设置字体搜索路径读取。
| `assembly` | 3D 装配体创建、配合、阵列、爆炸、装配体特征、标准件库、干涉/行程/间隙/孔对齐、质量评估与 BOM | `action`: `create_from_parts` \| `insert`（`pos` 或 `position:[x,y,z]` 绝对位置；未知字段报错，平移用 `move`） \| `insert_toolbox` \| `toolbox_catalog` \| `refresh` \| `set_configuration` \| `properties` \| `remove` \| `transform` \| `move` \| `rotate` \| `fix` \| `suppress` \| `mirror` \| `replace` \| `copy_with_mates` \| `mate` \| `drive_mate` \| `motion_study` \| `repair_mate` \| `update_mate` \| `delete_mate` \| `pattern` \| `explode` \| `assembly_cut` \| `assembly_hole_series` \| `delete_assembly_feature` \| `suppress_assembly_feature` \| `interference` \| `linear_travel` \| `clearance` \| `hole_alignment` \| `mass` \| `inspect` \| `generate_bom`；`docId`/`revision`（或 `ifRevision`）保护活动装配 |
| `drawing` | 2D 工程图创建、高级视图、BOM、序号、GD&T/粗糙度、焊接/孔标/中心线/详图、表格与交付校验 | `action` 支持 `create_from_doc` \| `add_sheet` \| `switch_sheet` \| `update_sheet` \| `standard_3views` \| `add_view`（支持 `sectionLine.mode=straight\|offset\|half\|aligned`） \| `move_view` \| `delete_view` \| `auxiliary` \| `break` \| `crop` \| `broken_out` \| `alt_pos` \| `tangent` \| `hatch` \| `ordinate` \| `chamfer` \| `import_items` \| `import_pmi` \| `control` \| `add_dimension` \| `reattach_dimension` \| `move_dimension` \| `set_tolerance` \| `delete_dimension` \| `add_note` \| `update_note` \| `add_bom` \| `edit_bom` \| `refresh_bom` \| `auto_balloon` \| `auto_centermarks` \| `add_weld` \| `add_hole_callout` \| `add_centerline` \| `auto_centerlines` \| `add_hole_table` \| `add_revision_table` \| `add_revision_row` \| `cut_list_table` \| `delete_annotation` \| `inspect` \| `validate_drawing`（支持顶层或 `params` 传参） |

#### 高级实体和曲面批处理

用 `inspect {"what":"schema","kind":"surfaceBlend"}` 按需查看参数和示例。单步使用 `create_feature`，客户端要求严格遵循工具字段时，将额外参数放在 `params`。多步使用 `build_part`，可直接传入[三片混接曲面](testdata/advanced/knit.json) 的完整 JSON。无窗口模式下，提交批次、创建基本体或特征、撤销及重做只发布修订通知，避免生成视口显示快照。连接桌面应用时仍刷新视口。

#### 曲面建模、微分测量与单点修改

`inspect {"what":"schema","kind":"surfaceNurbs"}` 和 `kind:"surfaces"` 按需提供示例。下例可以直接传给 `build_part`，不修改当前文档。

```json
{
  "dryRun":true, "newPart":true, "requireExact":true,
  "ops":[{"type":"feature","kind":"surfaceNurbs","net":{
    "degreeU":2, "degreeV":1,
    "points":[
      [[8,0,0],[8,8,0,0.7071067811865476],[0,8,0]],
      [[8,0,12],[8,8,12,0.7071067811865476],[0,8,12]]
    ]
  }}],
  "inspect":{"what":"surfaces","uv":[0.5,0.5]}
}
```

- 每行固定 V，行内沿 U 递增。每点为世界坐标 `[x,y,z]`，单位 mm，可加第 4 项正权重 10⁻⁶–10⁶。U、V 各 1–8 次，每向 2–64 个点且多于次数，合计最多 1024 点。`knotsU` 和 `knotsV` 省略时使用夹持均匀节点。指定时完整列出 0 到 1 的非降序向量，长度为点数加次数再加一，两端各重复次数加一遍，内部重复度不超过次数。
- 这是半径 8、高 12 的四分之一圆柱，精确面积为 48π mm²。中点约为 (5.656854, 5.656854, 6)，高斯曲率 0，按 U 叉 V 方向的平均曲率为 −0.0625 mm⁻¹。曲面列表用 `areaBasis` 标明面积来源，边界长度来自预览。多片同时存在时，合计可使用 OCCT 积分，逐片仍可能显示网格面积。
- 提交后用 `inspect {"what":"surfaces","id":"f1","params":{"uv":[0.5,0.5],"patch":0}}` 查询片内归一化参数的点、法向、两向导数及曲率。将 f1 换为返回的特征 ID。对 NURBS、混接、四边 Coons 及曲线网有效，片号从 0 开始，U 方向先递增，内部节点用右侧导数。试算只能查询唯一的活动片体。
- `inspect {"what":"surfaces","id":"f1","params":{"pole":[1,0]}}` 仅返回一个控制点及摘要。`manage_feature {"action":"update","featureId":"f1","params":{"pole":{"u":1,"v":0,"point":[8,8,1]}}}` 省略权重会保留原值。整网替换用 `params.net`，保持形状的细分用 `params.insertKnot={"axis":"U","knot":0.5}`。单点或细分各自单独提交，可用 `build_part` 组合操作、试算并检查 `commitGuard`。错误或过期修订不能覆盖已有文档。
- 新版边界与混接将直线、圆弧、圆及受支持的三次样条段构造成最多 256 片 B 样条。需要匹配任意实体邻面、周期面或非平行草图截面时请先拆分或另建控制网。精确导出仍须通过 OCCT 拓扑校验。

#### 实体边链与剪裁面

`inspect {"what":"surfaces","id":"bridge"}` 和 `manage_feature {"action":"get","featureId":"bridge"}` 的 `trimSupportCounts` 按两侧分别统计不同的 `faceTopoId`，同一面上的多条边只计一次。后者的 `params.supportMatching` 为 `indexedAnalytic`。原生解析面索引按类型和几何参数筛选，再校验支撑几何及双向唯一性。面分裂、重复的边标识或缺少分支见证仍可导致失败。`TestIndexedTrimChainSTEP` 的两侧各有 2,050 个支撑面，`fitBlocks` 为 37，`patchCount` 为 293。

打开 [260 段圆弧闭环](testdata/advanced/trim-260.osd)，执行 `inspect {"what":"surfaces","id":"bridge"}` 可复核 `fitBlocks:5`、`patchCount:38` 和 `trimCorners:260`。`manage_feature get` 返回 `initialSpansPerBlock:56`。拟合块数与最终 NURBS 片数分别统计。控制网和支撑采样仍随链长增长。

打开 [变曲率光滑闭环](testdata/advanced/trim-smooth.osd)，执行 `inspect {"what":"surfaces","id":"smooth"}` 可检查 63 对支撑面、2 个拟合块、9 片及 `internalSeams` 的 2,079 个采样点。`sheetBatches` 按当前片数估算独立片体的交换批数。`manage_feature get` 返回 `sheetBatchSize`（128）、`sheetPatchLimit`（16,384）和 `streamParameterLimit`（每份零件历史合计 16,777,216 个数值）。这三个字段描述编码容量，最终结果以精确重建和 STEP 回读为准。

打开[空间圆柱边链](testdata/advanced/trim-spatial.osd)或 [270° 开放圆弧](testdata/advanced/trim-open270.osd)，用 `inspect {"what":"surfaces","id":"spatial"}` 查看 `meshCheck`。`simpleProjection` 表示单次投影和边界校验通过，`localChartsBVH` 表示局部投影通过且包围盒树筛选的非相邻网格三角形未检测到接触或穿透。

打开[扭转闭环](testdata/advanced/trim-periodic.osd)，用 `inspect {"what":"surfaces","id":"periodic"}` 查看 `meshCheck:"periodicChartsBVH"`、`weldedSeam:true`、`boundaryLoops:2`。`manage_feature get` 返回的 `closure:"auto"` 表示根据两侧边链自动识别闭合。网格共享首尾顶点，局部投影同时检查接缝两侧法向。折角仍计入 `trimCorners`，网格闭合不保证接缝光滑。需要精确结果时使用 `requireExact:true` 并检查 `step-exact` 回读。

`manage_feature {"action":"get","featureId":"spatial"}` 的 `params.curvatureBasis` 为 `secondFundamentalForm`。G2 斜向混接使用沿边、横向和混合曲率项，转角处同时满足相邻支撑面的法向加速度约束。无公共横向或曲率冲突时请检查选择及方向。新客户端要求支持 OMT3 的 OCCT 工作进程，随包版本同时可读旧 OMT1 和 OMT2 请求。

可直接用 `build_part` 运行[完整圆柱样例](testdata/advanced/trim-rings.json)，或打开[已保存零件](testdata/advanced/trim-rings.osd)。该配方依赖新建空白零件时的拓扑 ID。

调用 `inspect {"what":"edges"}`，用 `topoId` 和 `supportFaces` 中的一个面指定每段。以下为 `create_feature` 参数，ID 需换成当前零件的查询值。也可在 `build_part` 的 `feature` 步骤中使用。

```json
{"kind":"surfaceNurbs","requireExact":true,"params":{"net":{"trimChains":[
  {"continuity":"G2","edges":[{"edgeTopoId":"edge:f4:cap_top|f4:side:0:0:0#0","faceTopoId":"f4:side:0:0:0"}]},
  {"continuity":"G2","edges":[{"edgeTopoId":"edge:f7:cap_bot|f7:side:0:0:0#0","faceTopoId":"f7:side:0:0:0"}]}
]}}}
```

两组各至少一段，每段可用 `reverse` 反转遍历方向。同一对面有多个公共边时，请原样传入 `inspect edges` 返回的完整 `topoId`，包括 `#0@…` 和可能的 `@p+` 或 `@p-` 后缀。分支方向从当前拓扑的起点开始。OCCT 核对两端点及最多三个内点，容差 10⁻⁶ mm，要求唯一匹配。单独的片体自由边不适用。

每组独立指定 `continuity`、`gain`（默认 1，最大 4）和 `flip`。每条边占相同参数长度，两侧分段点取并集。先尝试线性拟合，曲线采用八次纵向多项式，仅对超差区间二分，各块最多 8 轮（`manage_feature get` 返回 `maxRefinements`）。OCCT 每次采样 2–512 条引用，每块最多 56 个初始区间。分块使用全链参数和相邻区间的单侧导数，跨块及闭环接缝沿用光滑内缝校验，折角单独统计。按完整区间拆成每片最多 64 列的 NURBS。`inspect surfaces` 指定 ID 后返回 `fitBlocks`（拟合块数）、`patchCount`（输出片数）、`trimContinuity`，每片用独立的归一化 UV。修改时整体替换 `params.net.trimChains`，不支持直接修改派生控制点。见 [72 段双边链样件](testdata/advanced/trim-72.osd)。

打开[圆弧斜切样件](testdata/advanced/trim-boolean.osd)，用 `inspect {"what":"surfaces","id":"bool"}` 查看 `axialBranchCounts`。两组分别选用 8 和 9 条带 `.axial+` 或 `.axial-` 后缀的边，后缀按圆环面有向轴区分两侧。完整保留后缀，`reverse` 仅改变遍历方向。两条边链各自位于一个逻辑圆环面上。`trimCorners` 的 16 个折角只验位置，光滑内缝另验法向和曲率。

打开 [V 周期双环](testdata/advanced/trim-wave-v.osd)或[螺旋壁](testdata/advanced/trim-wind.osd)，分别以 `wave` 或 `spiral` 为 `id` 查询 `inspect surfaces`。`periodicBranchCounts` 统计两侧的周期分支，`periodicVBranchCounts` 仅统计 V 周期分支，`windingBranchCounts` 仅统计开放多圈交线。螺旋壁的三个计数均为 `[1,1]`，`periodicFragmentCounts` 为 `[5,5]`，`supportKnotCounts` 为 `[37,37]`。`manage_feature get` 对 V 周期返回 `periodicVChart`、`unwrappedV`。保持 `.vWind1of2.+2` 等标识完整，最后一个数字表示有向跨缝次数。使用 `requireExact=true` 测量可得到整条路径长度。

打开[错缝样件](testdata/advanced/trim-wave-offset.osd)，运行 `inspect {"what":"surfaces","id":"wave"}`。`periodicBranchCounts` 为 `[1,1]`，`periodicFragmentCounts` 为 `[2,2]`，分别统计每侧的逻辑闭环数与原生边数。`manage_feature get` 还返回 `fragmentOrder="unwrappedU"`。`OMT5` 从当前 B-Rep 读取碎边数，重建时重新计算。编辑时保持原 `.uLoop` 引用，无需拆成两次选边。用 `inspect` 的 `what="measure"`、`requireExact=true` 和 `refs` 中的 `edgeTopoId` 可测量完整闭环长度。原始 `.uLoop2of4` 约为 124.910383 mm。

打开[原生周期波形双环](testdata/advanced/trim-wave.osd)，用 `inspect {"what":"surfaces","id":"wave"}` 检查 `periodicBranchCounts` 与 `splitSupportCounts` 均为 `[1,1]`。两条边分别落在同一周期外壁的两张子面上。`supportKnotCounts` 为 `[11,11]`，插入 U 节点后为 `[12,12]`。`manage_feature {"action":"get","featureId":"wave"}` 返回 `splineSupportMatching` 为 `periodicUChart`。保留完整 `.uLoop` 分支标识。分支次序按 V 参数带计算，与世界坐标高度无关。当前要求每条边沿 U 单调绕行一周，端点位于周期缝，且刀具为圆柱。

打开[四分支多跨样件](testdata/advanced/trim-multi.osd)，用 `inspect {"what":"surfaces","id":"multi"}` 检查 `trimSupportCounts`、`splitSupportCounts`、`axialBranchCounts` 均为 `[4,4]`。`supportKnotCounts` 为 `[12,12]`，只统计本次拟合在原边内部检测到的节点穿越，两侧均为零时省略。`manage_feature {"action":"get","featureId":"multi"}` 返回 `multiSpanControlNet` 及穿越计数。可用 `inspect {"what":"surfaces","id":"wall0_0","params":{"pole":[3,2]}}` 查看源控制点。修改内部坐标或权重后重新检查接缝，分支数变化时重新选边。旧版 worker 不支持 `OMT4`。

打开[多曲面斜切闭环](testdata/advanced/trim-barrel.osd)或[横槽分裂样件](testdata/advanced/trim-barrel-split.osd)，运行 `inspect {"what":"surfaces","id":"barrel"}`。两组 `trimSupportCounts` 和 `axialBranchCounts` 均为 `[12,13]`。横槽样件的 `splitSupportCounts` 为 `[2,0]`，统计当前实体显示拓扑中已断开的不同支撑面，零时省略。整面匹配仍有歧义时，混接可按原交线的支撑、端点邻面和分支核对唯一子面。切断目标边后需重新选边。`manage_feature get` 的 `splineSupportMatching` 为 `singleSpanControlNet`。分支正负取决于未剪裁控制网两条 V 端边的控制点重心方向。不要自行拼接或删减分支后缀。

打开[倾斜圆柱样件](testdata/advanced/trim-tilted.osd)后用 `inspect {"what":"surfaces","id":"tilted"}`。`internalSeams` 汇总每个光滑区间交界的 33 个采样点，含闭合处和片内节点。间隙上限 10⁻⁷ mm，法向夹角上限 10⁻⁴°，法曲率差上限 10⁻⁶/mm。`trimCorners` 统计单独保留的源折角，零时省略。没有光滑交界时省略 `internalSeams`。八次拟合按区间宽度缩放一阶、二阶导数，两端参数速度同比改变时按速度比及其平方换算。直接对比各片的局部 UV 导数前需先统一参数尺度。`manage_feature get` 对边链混接返回 `fit=adaptive`。

打开[回折螺旋](testdata/advanced/trim-fold.osd)，用 `inspect {"what":"surfaces","id":"spiral"}` 查看 `phaseTurnCounts`。`[2,2]` 表示两侧各有两个周向反向驻点，`supportKnotCounts` 返回的 `[33,33]` 包含这些分段点。`manage_feature get` 的 `stationOrder` 为 `transverseParameter`，表示按非周期参数前进。跨驻点时保持边链方向。

打开[轴向回折件](testdata/advanced/trim-axial.osd)查询同一特征。`axialTurnCounts` 为 `[2,0]`，`periodicFragmentCounts` 为 `[5,5]`，`supportKnotCounts` 为 `[41,37]`。两侧各一条螺旋且有轴向反向时，`inspect surfaces` 和 `manage_feature get` 的 `stationOrder` 为 `arcLength`，以分段数值弧长配对。`fragmentOrder` 仍描述周期图表方向。

[交替回折件](testdata/advanced/trim-alternating.osd)及[改参件](testdata/advanced/trim-alternating-edit.osd)的 `axialTurnCounts` 为 `[2,0]`，`phaseTurnCounts` 为 `[2,2]`，第一侧在同一条逻辑边上有四处反向。`periodicFragmentCounts` 为 `[4,5]`，`supportKnotCounts` 为 `[38,34]`。保持原 `edgeTopoId`，驻点由内核拆分。反转整对选边时同步切换两侧 `reverse`。

对螺旋混接调用 `inspect {"what":"surfaces","id":"spiral"}` 或 `manage_feature {"action":"get","featureId":"spiral"}`，`nativeEdgeGapsMM` 按链顺序返回支撑交线采样点到对应原生三维碎边的最大局部投影距离，单位为 mm。`manage_feature get` 另给出 `nativeEdgeGapLimitMM`，值为 `0.000001`。该项用于检查原生布尔交线，混接曲面自身的误差见 `seams`。值随重建重新计算。读取旧文档或旧快照时，字段缺失表示没有采样结果。

用 `inspect {"what":"surfaces","id":"混接特征ID"}` 检查 `trimChainLengths` 和 `seams`。每个拟合区间每侧通常取 65 点，G0 间隙上限 10⁻⁶ mm，G1 另限法向夹角 10⁻⁴°，G2 再限支撑面曲率差 10⁻⁶/mm。含多圈螺旋交线的混接每侧取 129 点，G2 拟合按 9.5×10⁻⁷/mm 细分，给采样点之间的误差留余量。精确重建验证生成的 NURBS 片体，这些采样值不提供全域误差证明。`inspect` 的 `references` / `repair` 可列出边和面引用。

实体边链的 `inspect surfaces` 和 `manage_feature get` 返回 `supportCurvatureCheck` 和 `internalCurvatureCheck`，均为 `secondFormSpectralRadius`。`maxCurvatureJump` 在每个采样点统一法向与切向基，计算两个第二基本形式之差的特征值绝对值最大值，再取全部采样点的最大值。它覆盖沿边、横向和混合项。`seams` 仅在支撑要求为 G2 时用该值判定合格。`internalSeams` 对每条光滑内缝取 33 点，含跨块与周期接缝，曲率差上限 10⁻⁶/mm。打开[双曲率闭环](testdata/advanced/trim-double.osd)或[含鞍形面的闭环](testdata/advanced/trim-saddle.osd)，用 `inspect {"what":"surfaces","id":"smooth"}` 检查两组 `seams`、`internalSeams` 和 `weldedSeam`。

打开[异分段空间闭环](testdata/advanced/trim-space.osd)或[有理参数空间闭环](testdata/advanced/trim-space-rational.osd)，运行 `inspect {"what":"surfaces","id":"space"}`。两侧 `trimSupportCounts` 为 `[61,67]`，`fitBlocks` 为 3。`speedRemapped:true` 表示原拟合未通过，在光滑连接处调整了边内参数速度后通过。所有源节点的参数位置保持不变。参数映射无法确认单调或重试仍超差时，重建失败。

#### 两侧曲面边界混接

[四边曲面与样条曲面 G2 混接](testdata/advanced/coons-edge-bridge.json)从四条轮廓生成四边曲面，取 `u1` 连接 NURBS 的 `u0`。试算时添加 `dryRun:true` 和 `inspect:{"what":"surfaces","id":"$op3"}`，核对两端 `seams`。多段边界的 `t` 为各分片均分区间的参数。旧版平面圆弧剪裁和近似输入不提供混接边界。

使用 `surfaceBlend` 的 `surfaceIds` 指定两张未剪裁、未消耗的 NURBS、四边 Coons、曲线网、拉伸或放样曲面。下例可作为 `build_part` 的参数直接试算。最后一步已经缝合，仍可用操作号检查第三步的混接。

```json
{
  "dryRun":true, "newPart":true, "requireExact":true,
  "ops":[
    {"type":"feature","kind":"surfaceNurbs","net":{"degreeU":1,"degreeV":1,
      "points":[[[0,0,0],[8,0,0]],[[0,6,0],[8,6,4]]]}},
    {"type":"feature","kind":"surfaceBoundary","network":{
      "points":[[[16,0,1],[24,0,1]],[[16,6,8],[24,6,8]]]}},
    {"type":"feature","kind":"surfaceBlend","surfaceIds":["$op1","$op2"],
      "blendEnds":[{"side":"u1","continuity":"G2"},{"side":"u0","continuity":"G1","gain":1.2}]},
    {"type":"feature","kind":"surfaceKnit","surfaceIds":["$op1","$op3","$op2"]}
  ],
  "inspect":{"what":"surfaces","id":"$op3","params":{"uv":[0.5,0.5]}}
}
```

- `u0`、`u1` 固定 U，沿 V 增大方向遍历。`v0`、`v1` 固定 V，沿 U 遍历。`reverse:true` 反转对应边的遍历顺序。第一个参数沿接缝，第二个参数从起端指向末端。片号按两端沿边界合并后的非零节点区间排列。
- `G0` 只要求位置，`G1` 再匹配切平面，`G2` 再匹配法曲率。强度 `gain` 仅用于 G1、G2，默认 1，范围 0.1–4。换用两个平行草图时可保留 `blendEnds`，去掉 `side` 和 `reverse`，或改用统一 `continuity`。不能同时指定 `continuity` 和 `blendEnds`。
- `inspect` 的 `what:"surfaces"` 加特征 `id`，或试算的 `id:"$op3"`，会在 `surfaces[0].seams` 返回两组 `samples`、`maxGap`（mm）、`maxNormalAngleDeg`（度）和 `maxCurvatureJump`（1/mm）。每个节点区间取 9 个内部点，另加全边两个端点。比较横向法曲率时先统一法线方向。最大值仅限采样点，G0 和 G1 不要求曲率差为零。
- 试算只接受本批次的操作号，响应不含临时特征 ID。提交时去掉 `dryRun` 与 `inspect`，可带上试算返回的 `commitGuard` 字段。提交后使用 `createdIds` 中实际的 ID。修改端部时用 `manage_feature` 的 `action:"update"` 一次替换完整一对 `params.blendEnds`。不写入或返回原始显示网格。
- 另见[不等权重双曲面](testdata/advanced/surface-bridge.json)和[混接成实体](testdata/advanced/bridge-solid.json)。当前只支持整条自然边界，不支持实体边链。源面或过渡面退化、交叉、权重越界以及无效缝合会中止严格批次。

#### 截面边界与闭合混接

先用 `inspect` 的 `what:"surfaces"` 读取每张曲面的 `blendSides`。控制网、四边曲面或曲线网提供四个参数边界，拉伸与放样的 `v0` 和 `v1` 分别为首截面与末截面。反向拉伸时按实际截面顺序选择。已被缝合的源面仍可以按 ID 检查，但不能再次用作新特征的输入。

以下查询首张源曲面末截面的一个点。实际调用请换成该文档的特征 ID。批处理试算可将 `id` 换为 `$op1`。

```json
{"what":"surfaces","id":"f4","params":{"boundary":{"side":"v1","t":0.25,"reverse":false}}}
```

返回的 `boundary` 含 `closed`、世界坐标 `point`、遍历切向 `tangent`、曲面法向 `normal`、切平面内垂直接缝的外向单位向量 `outward` 和该方向的法曲率 `normalCurvature`（1/mm）。`t` 为 [0,1] 参数，分片时各片等分参数区间，不保证等弧长。起点为零时，反向后的 `t` 与正向的 `1-t` 对应，遍历切向取反。折角处取单侧导数。查询时请勿同时传 `uv`、`patch`、`pole` 或 `throughPoint`。

下例连接两个圆柱侧壁。最后一张曲面有两个边界环，`inspection.surfaces[0].seams` 分别汇总两端的接缝检查。要得到闭合实体，请使用[带封口和缝合的完整调用](testdata/advanced/blend-ring.json)。另见[自然放样与偏心圆筒](testdata/advanced/flared-nozzle.json)。

```json
{
  "newPart":true, "requireExact":true, "dryRun":true,
  "ops":[
    {"type":"feature","kind":"surfaceExtrude","plane":"front","depth":8,"profile":{"kind":"circle","radius":8}},
    {"type":"feature","kind":"surfaceExtrude","plane":"front","offset":24,"depth":8,"profile":{"kind":"circle","radius":12}},
    {"type":"feature","kind":"surfaceBlend","surfaceIds":["$op1","$op2"],
      "blendEnds":[{"side":"v1","continuity":"G2"},{"side":"v0","continuity":"G2"}]}
  ],
  "inspect":{"what":"surfaces","id":"$op3","params":{"patch":3,"uv":[0.4,0.5]}}
}
```

两端须同时开放或闭合。拉伸和直纹端部取完整解析截面，直纹相邻截面在每段上的圆弧角度须相同。自然三次放样使用真实的端部曲面片。控制点外推折回、起止接缝不闭合、局部奇点、公共次数超过 8、总片数超过 256 都会被拒绝。闭合混接默认沿用源截面起点。检查任意修改时请以 `requireExact:true` 试算，确认缝合、端盖和体积均有效。


#### 独立指定闭合截面的起点

`blendEnds` 的每端和 `inspect` 的 `params.boundary` 都可使用 `seam`。非零值限闭合截面，范围为 [0,1)，含义与未移动时在源边界上查询 `t` 相同。`reverse` 保持所选点，改变遍历方向。查询返回实际的 `sourceT`，可在不传 `seam` 和 `reverse` 时重查原位置。

```json
{"what":"surfaces","id":"f4","params":{"boundary":{"side":"v1","seam":0.125,"reverse":true,"t":0.875}}}
```

- `circular:true` 表示各站都是整圆。参数从当前起点按有理圆弧对应的转角前进，示例回到源参数 0.25。整圆每个象限占 0.25，象限内并非等角速度。其余闭合截面按 `seam ± t` 循环。角点取出发方向的单侧导数，`t=1` 取到达方向。
- [错位接头](testdata/advanced/shifted-ring.json)在第二端设置 `"seam":0.125`，形成 45° 相位差。通过 `manage_feature` 的 `action:"update"` 提交完整的 `params.blendEnds` 修改两端。起点越界或混接折回会拒绝更新。
- 整圆之间的混接在 `surfaces[0].internalSeams` 汇总沿四条内部分片边的 68 次采样，单位和含义同 `seams`。两端 G2 只约束端部。通用多段轮廓原有的拐角可能延续到过渡面中。

#### 曲线网曲面

`surfaceBoundary` 有三种互斥输入。省略 `network` 仍用原四边 Coons 模式。下例直接用 `build_part` 试算点阵曲面。将返回的 `commitGuard` 合并到顶层并去掉 `dryRun` 与 `inspect` 后可提交。

```json
{
  "dryRun": true,
  "requireExact": true,
  "ops": [
    {"type":"feature","kind":"surfaceBoundary","network":{"points":[
      [[0,0,0],[10,0,0],[20,0,0]],
      [[0,8,0],[10,8,8],[20,8,0]],
      [[0,16,0],[10,16,0],[20,16,0]]
    ]}}
  ],
  "inspect": {"what":"surfaces","params":{"patch":3,"uv":[0,0]}}
}
```

- `network.points[v][u]` 是世界坐标插值点，每向 2–8 点，每点仅含 `[x,y,z]`，单位 mm。使用自然三次插值。上例片号 3 的局部原点即 (10, 8, 8)。`countU` 为列数，`countV` 为行数。片号为 `v*(countU-1)+u`，行列与片号从 0 开始。用 `inspect {"what":"surfaces","id":"f1","params":{"throughPoint":[1,1]}}` 查原始插值点。单点修改用 `manage_feature {"action":"update","featureId":"f1","params":{"throughPoint":{"u":1,"v":1,"point":[10,8,10]}}}`。用实际 ID 替换 f1。查询只返回摘要和指定点。
- 4×4 点阵生成 9 个分片。可在 `build_part` 试算中用 `inspect: {"what":"surfaces","params":{"patch":8,"uv":[0,0]}}` 核对末片起点与 `points[2][2]` 是否一致。`uv` 是该片内的局部坐标。
- `create_feature` 将 `network` 放在 `params` 中。使用 Gordon 曲面时指定 `params.network.uCount` 和有序的 `profiles` 或 `profileSketchIds`。前 `uCount` 条为横向 U 曲线，剩余为纵向 V 曲线。两向各 2–8 条，首对共端点，曲线方向可逆。每个交点都是分段点，世界坐标差不得超过 10⁻⁸ mm。支持直线、三次插值样条和圆弧。每格每向的圆弧角度最多 90°，不同中间权重最多两种。输入冲突、误差过大、折叠或退化会报错。
- [六条样条](testdata/advanced/curve-network.json) 直接交给 `build_part`，得到一个开放壳、四个面，面积约 372.496425 mm²。[点阵顶盖](testdata/advanced/network-solid.json) 与底、壁缝合为 4200 mm³ 的实体。两者均验证了严格重建与 STEP、IGES 回读。曲面面积精确值用 `inspect what=exact`。

#### 开放缝合与闭壳

下面的试算用一次调用生成两张相邻片体并缝合，同时核对面积和外边界。预期为一张 300 mm² 的开放片体，边界长 80 mm。

```json
{
  "newPart":true, "dryRun":true, "inspect":{"what":"surfaces","limit":1},
  "ops":[
    {"type":"feature","kind":"surfaceFill","profile":{"kind":"rect","a":[0,0],"b":[20,10]}},
    {"type":"feature","kind":"surfaceFill","profile":{"kind":"rect","a":[20,0],"b":[30,10]}},
    {"type":"feature","kind":"surfaceKnit","surfaceIds":["$op1","$op2"]}
  ]
}
```

- `$op1` 表示当前批次第 1 步返回的 ID，按原始步骤从 1 编号。可用于特征的 `surfaceIds`、`sourceFeature`、`sketchId`、`secondSketchId`、`profileSketchIds`、`guideSketchIds`、`pathSketchId`、`pathCurveId`，以及 `manage_feature` 的 `featureId` 和 `beforeId`。只允许引用已成功且有返回 ID 的先前步骤；`rollbackOnError:false` 也不重新编号。默认整批失败回滚。
- 试算的 `inspection` 省略临时 ID，活动曲面默认最多 16 项，上限 128。纯曲面文档的 `check.scope` 为 `surfaceBoundaries`，`valid` 反映边界检查，`watertight:false` 表示片体开放。混合文档的 `check` 检查实体，另读 `summary.surfaceArea` 和 `surfaceCount`。提交时保留原操作，用返回的 `commitGuard` 字段并移除 `dryRun` 和 `inspect`。提交后用 `inspect {"what":"surfaces"}` 取得持久 ID。
- `build_part` 顶层设 `requireExact:true` 可对 [fillet](testdata/advanced/fillet.json)、[shell](testdata/advanced/shell.json)、[loft](testdata/advanced/loft.json)、[sweep-linear](testdata/advanced/sweep-linear.json) 和 [knit-analytic](testdata/advanced/knit-analytic.json) 样件要求 OCCT 重建。精确变量圆角支持两相邻平面间的凸直边和凹直边，可用 `bodyIndex` 限定实体；多厚度抽壳支持平面及圆柱面组成的实体，开口需要平面；法向或零曲率放样使用两个无孔闭合截面且无引导线。前四个样件体积依次为 23949.9126、9024、4696.2390 和 1120 mm³；折角缝合是开放片体，面积 500 mm²、体积 0，不参与质量计算。[knit](testdata/advanced/knit.json) 在新版支持严格模式，精确开放壳面积约 764.4874 mm²。打开旧版 [knit.osd](testdata/advanced/knit.osd) 时仍保留原圆弧配对。若单条向外凸出的劣弧与另外三条直线构成共面矩形的弓形扩展，精确导出使用一个带圆弧边界的平面。此时 `inspect what=surfaces id=f10` 返回 `planarArcTrim:true`，`uvBasis:rationalSpans` 与 `patchCount` 描述局部求值区间。缝合后 `inspect what=check` 在精确重建成功时返回 `areaBasis:occt` 与 `surfaceFaces:3`，仍是一个开放片体。示例均为 mm，[样件和校验值](GUIDE.md#高级实体和曲面样件) 可供回读比对。
- [圆筒闭壳样件](testdata/advanced/knit-solid.json) 用 `requireExact:true` 与 `surfaceKnit op:"boss"` 将两张圆盖和一张圆柱壁围成一个实体：体积约 2010.6193 mm³，质心 (0, 0, 5) mm。[分组样例](testdata/advanced/knit-staged.json) 先用默认缝合得到开放组，再让最后一步引用开放组 ID 和盖面 ID。支持一级未裁剪的解析缝合组，合计最多 16 个原始片体。`create_feature` 可对已有源片体同时指定 `requireExact:true`。缺面、多壳、自交或网格来源会拒绝提交，不会回退到网格实体。原生零件保存为 v20。

| 特征 | 参数和边界 |
| --- | --- |
| [三面完整圆角](testdata/advanced/full-round.json) | `kind:"fillet",filletType:"full_round",faceTopoIds:["left","top","right"]`。依次为侧面、中心面和另一侧面。可用三个平面拓扑 ID 或唯一朝向名，多实体可用 `bodyIndex`。省略半径和选边参数。两条共用凸直边需要等长、平行且端点对齐。用 `inspect {"what":"features"}` 查看 `computedRadius`。 |
| [fillet](testdata/advanced/fillet.json) | `filletType:"variable"` 搭配 `radiusStations:[1,2,1,3]`，沿每条选中直边等距指定 2–16 个正半径，含两端。 |
| [斜壁圆角](testdata/advanced/variable-flank.json) | `filletType:"variable",radiusStart:4,radiusMid:1,radiusEnd:4`。二次曲线穿过中点，省略 `radiusMid` 时在两端间线性变化。旧参数按原始结构边方向排列。`edgeFilter:"concave"` 仅选择内凹边。`manage_feature` 修改时在起中止参数和 `radiusStations` 之间任选一种，新参数会替换另一种。 |
| [shell](testdata/advanced/shell.json) | `thickness:2,faceFilter:"top",faceThickness:{"bottom":4}`。创建时可用保留面拓扑 ID 或能唯一定位的 top、bottom、front、back、left、right。编辑用 `manage_feature` 的 `get` 读取真实 ID，再用 `update` 提交完整覆盖表，`{}` 清空。 |
| [圆柱多厚度抽壳](testdata/advanced/radial-shell.json) | `faceFilter:"top",thickness:2,faceThickness:{"bottom":5,"cylindrical":3}`。圆柱侧壁必须唯一，也可给出精确拓扑 ID。无开口时指定 `bodyIndex:1` 或 `bodyIndices:[0,2]` 仅对选定实体封闭抽壳，省略则处理全部实体。修改目标用 `params.bodyIndices`。开口抽壳只处理开口所属实体。 |
| [sweep](testdata/advanced/sweep.json) | `endScale:2,twistDeg:180`。倍率按弧长插值，变截面用开放路径，倍率 0.01–100，省略或 0 表示原比例。扭转角限 ±3600°。OCCT 路径支持相切的直线与圆弧、三维自动弯头或圆柱螺旋线。带引导线缩放仍限网格。 |
| [loft](testdata/advanced/loft.json) | `loftContinuity:"normal"` 或 `"curvature"`。两个闭合截面可偏心或倾斜，不与直纹或引导线并用。也可独立指定两端，见 [loft-ends](testdata/advanced/loft-ends.json)。 |
| [surfaceNurbs](testdata/advanced/nurbs-solid.json) | `net` 直接给出世界坐标控制网，无需草图。独立片体可剪裁或参与缝合。 |
| `surfaceBoundary` | `profiles` 或 `profileSketchIds`，默认按周向排列四个开放截面。指定 `params.network` 时使用点阵或有序的 U/V 草图网，见[曲线网](#曲线网曲面)。 |
| `surfaceFill` | `profile` 或 `sketchId`，一个平面外环，最多 64 个直接内孔。孔用 `profile.holes` 或同一草图中的闭环。 |
| `surfaceBlend` | 两个平行截面用 `profiles` 或 `profileSketchIds` 加 `continuity` 或独立 `blendEnds`。两张曲面用 `surfaceIds` 加含边界和方向的 `blendEnds`，拉伸、放样端部可选 `v0` 或 `v1`。 |
| `surfaceKnit` | `surfaceIds` 指向 2–16 个相邻活动片体。曲边采样点和边段须匹配，共线直边支持从公共端点起细分。默认 `op:"surface"` 生成连通开放片体；显式 `op:"boss"` 在严格 B-Rep 下生成单个独立实体，不支持 `merge:true`。精确输入支持解析填充、拉伸、直纹放样、精确 NURBS、混接、边界片体和这些片体的平面剪裁结果。闭壳模式还接受由它们缝出的一级开放组。 |

#### 带孔填充与剪裁后加厚

可直接将[双孔偏置安装板](testdata/advanced/trimmed-flange.json)交给 `build_part`。带孔平面可先 `surfaceOffset` 后 `surfaceTrim`，按草图法向加厚。正向保留剪裁基准法向一侧，`reverse:true` 保留另一侧。下例生成半圆环，厚度对称分布。理论体积为 450π mm³。

```json
{
  "newPart":true, "strict":true, "requireExact":true,
  "ops":[
    {"type":"feature","kind":"surfaceFill","plane":"front","profile":{"kind":"circle","radius":20,"holes":[{"kind":"circle","radius":10}]}},
    {"type":"feature","kind":"surfaceTrim","sourceFeature":"$last","plane":"right"},
    {"type":"feature","kind":"thicken","sourceFeature":"$last","thickness":3,"midplane":true}
  ]
}
```

原始轮廓可用直线、圆弧、圆、三次样条和完整椭圆。孔之间及孔与外环不能接触。剪裁允许穿过内孔。保留区域分离或相切造成边界分叉时无法加厚。闭壳缝合时仍须使用严格模式和匹配的边界。

#### 自然三次放样

[实体配方](testdata/advanced/natural-loft.json) 和 [曲面配方](testdata/advanced/natural-skin.json) 可直接传给 `build_part`。也可用下例在空白零件中先检查第 2 个截面。

```json
{
  "dryRun":true, "requireExact":true,
  "ops":[{"type":"feature","kind":"loft","op":"boss","params":{"loftContinuity":"natural"},
    "profiles":[
      {"plane":"front","offset":-5,"profile":{"kind":"circle","radius":6}},
      {"plane":"front","offset":2,"profile":{"kind":"circle","center":[3,1],"radius":10}},
      {"plane":"front","offset":23,"profile":{"kind":"circle","center":[-1,-2],"radius":7}}
    ]}],
  "inspect":{"what":"surfaces","id":"$op1","params":{"patch":4,"uv":[0.35,0]}}
}
```

- 试算返回 `inspection.patchCount=8`。第 4 片的局部 V=0 位于圆心 (3,1,2)、半径 10 mm 的中间截面。移除 `dryRun` 和 `inspect`，将 `commitGuard` 中的 `docId`、`ifRevision` 放到同一批次顶层后提交。改用 `kind:"surfaceLoft"`，省略 `op`，即可保留无端盖侧壁。
- 对 `create_feature` 或 `manage_feature` 的 `action:"update"`，传 `params.loftContinuity:"natural"` 与有序截面。截面来源二选一，创建时给 `profiles` 或引用现有的 `profileSketchIds`，编辑顺序用后者。实体切回直纹可设 `params.ruled:true`，片体切回直纹用 `params.loftContinuity:""`。实体合并用 `merge:true`，切除用 `op:"cut"`。
- U 沿轮廓，V 沿截面顺序。片号从 0 开始，先遍历第一个截面区间的全部 U 段，再进入下一区间。导数相对于各片的局部 [0,1] 参数。比较相邻两片的纵向导数时须除以对应区间长度，二阶导数除以长度平方。实体需显式传 `id`，`loftSkin.stage="beforeCapsAndBoolean"` 表示封口与布尔运算前的侧壁，不增加开放片体数量，也不能作为运算后的拓扑引用。
- 直线、圆弧、圆、可解析三次样条可混用。实体截面可带配对内孔，片体每个截面一条链，支持一致开放或闭合。2–16 张截面在首截面法向上单调排列。倾斜时传 `origin`、`normal` 三元组，按沿轮廓等参数间隔的 32 个位置计算平均投影。每条轮廓至多 256 片、公共有理次数 ≤ 8。自然三次放样不支持端部附加条件、反向或直接加厚。引导线仅适用于 `boundary` 的外壁。

#### 开放曲面

`create_feature` 可直接创建曲面，也可用 `build_part` 一次创建三个平行截面的直纹过渡管并纵向剪半。单位为 mm。下面的模型与 [变径管样件](testdata/r2/reducer-surface.osd) 形状相同。

```json
{"ops":[
  {"type":"feature","params":{"kind":"surfaceLoft","profiles":[
    {"plane":"Front","profile":{"kind":"circle","radius":30}},
    {"plane":"Front","offset":36,"profile":{"kind":"circle","radius":18}},
    {"plane":"Front","offset":57,"profile":{"kind":"circle","radius":18}}
  ]}},
  {"type":"feature","params":{"kind":"surfaceTrim","sourceFeature":"$last","plane":"Right","reverse":true}}
]}
```

- `surfaceExtrude` 传 `sketchId` 或内联 `plane`、`profile` 与 `depth`。例如 `{"kind":"surfaceExtrude","plane":"Front","profile":{"kind":"polyline","closed":false,"points":[[-20,-10],[10,-10],[10,20]]},"depth":24,"depth2":6}` 生成双向开放片体。`depth2` 为另一侧长度，`midplane:true` 按总深度居中，两者互斥。省略 `plane` 时默认上视面。
- `surfaceLoft` 传 `profiles` 或按顺序排列的 `profileSketchIds`，默认直纹方式需要 2–16 个平行截面，必须单调排列且开闭一致。每个截面仅一条连续曲线，不能有内孔或分支。精确交换支持直线、圆弧、整圆、完整椭圆和三次样条。`approxInput:true` 表示源曲线采用离散近似，不能输出精确 STEP / IGES。
- `surfaceExtrude` 和直纹 `surfaceLoft` 支持未剪裁片体的 `inspect` 微分查询。指定 `what:"surfaces"`、`id` 和 `params:{"patch":0,"uv":[0.5,0.5]}`。曲线方向分片在前，截面间隔在后。某些旧版直纹面在同一段中使用不等角度的圆弧，无法按同一参数求导时会给出提示。
- 实体 `loft` 和 `boundary` 也支持上述曲线，可用 `ruled:true`、`loftContinuity` 或 `blendEnds` 指定精确路径。用 `build_part` 运行[三截面椭圆风管](testdata/advanced/elliptic-loft.json)，再查询放样特征的 `what:"surfaces"`。`loftSkin.patchesPerContour` 为 `[8,8]`，第 0 至 7 片在外壁，第 8 至 15 片在内壁。查询基于封盖和布尔之前的侧面。
- `surfaceTrim` 传 `sourceFeature`、`plane`、可选 `offset`。默认保留法向正侧，`reverse:true` 反向。仅允许活动片体，每次剪裁必须去除一部分且仍留下有效开放面。导入自由面组的源 ID 为 `import`。修改时使用 `manage_feature` 的 `action:"update"`、`featureId` 和 `params:{"trimPlane":"Front","trimOffset":36,"reverse":false}`。
- `inspect` 的 `what:"surfaces"` 返回活动片体数量、近似面积、边界总长与环数。传 `id` 可查看已消耗片体的 `consumedBy`。`summary` 分开统计 `surfaceCount` 与 `surfaceArea`，片体不贡献实体体积。上例仅有一个片体，`what:"exact"` 的 `model.surfaceArea` 应为 4048.6834 mm²，`model.volume` 为 0。受支持的解析曲面可用 `step-exact` 与 `iges`。

#### 加厚与独立实体

给上例 `ops` 数组追加以下一步，即得到 [加厚半壳](testdata/r2/reducer-wall.osd)。`inspect` 取 `what:"exact"` 时得到 1 个实体，精确体积 8096.695861 mm³。

```json
{"type":"feature","params":{"kind":"thicken","sourceFeature":"$last","thickness":2,"midplane":true}}
```

- 单步 `create_feature` 也使用上述 `params` 中的字段，`sourceFeature` 改为实际的活动曲面 ID。`thickness` 为总厚度，单位 mm。解析截面默认沿闭合轮廓外侧或开放链右侧加厚。`reverse:true` 改为另一侧，`midplane:true` 向两侧各加一半，两者互斥。加厚默认 `merge:false`。
- `inspect` 的 `what:"features"` 返回厚度、方向、源特征和合并选项。加厚后源片体可通过 `what:"surfaces",id:"f9"` 追溯。在 `manage_feature` 中用 `action:"update"` 和 `params:{"thickness":4}` 改厚，配置键为 `特征ID.thickness`。抑制加厚会恢复源片体。
- 解析截面支持由直线与相切圆弧或整圆拉伸的解析面、同轴整圆过渡面及其横截。圆管允许一次过轴纵切。导入面组、近似截面、偏心放样或偏移自交会失败。普通拉伸、旋转与加厚可用 `merge:false` 生成独立体并精确导出。导入后 `inspect.what=exact` 的 `solids` 为文件实体数，显示层仍按一个导入基体处理。

#### 单张 NURBS 法向加厚

可将[双曲率曲板](testdata/advanced/normal-wall.json)或[非均匀曲板](testdata/advanced/normal-canopy.json)交给 `build_part`。必须启用 `requireExact:true`。先用下例在一次调用内试算厚度和位置，提交时移除 `dryRun` 与 `inspect`，将试算返回的 `commitGuard` 内所有字段放回顶层。

```json
{
  "newPart":true, "requireExact":true, "dryRun":true,
  "ops":[
    {"type":"feature","kind":"surfaceNurbs","net":{"degreeU":2,"degreeV":2,
      "points":[[[-10,-8,10],[0,-8,10],[10,-8,10]],
                [[-10,0,10],[0,0,19],[10,0,10]],
                [[-10,8,10],[0,8,10],[10,8,10]]]}},
    {"type":"feature","kind":"thicken","sourceFeature":"$op1","thickness":1,"midplane":true}
  ],
  "inspect":{"what":"surfaces","id":"$op2","params":{"uv":[0.5,0.5]}}
}
```

- `thickness` 始终为正，单位 mm。正法向由 U 切向叉乘 V 切向确定。`reverse` 取反向，`midplane` 为对称总厚度，不能同时启用。源须为独立、未剪裁的 `surfaceNurbs`，内部节点需至少 C² 连续，最多 64 个节点区间组合。曲率过大、区间检查无法排除局部折叠、内核自交或体积不符均拒绝提交。
- 对加厚特征使用 `inspect` 的 `what:"surfaces"`。`stage:"beforeBoolean"` 表示加厚体合并前的数据，`count:0` 表示没有返回自由片体。`evaluation` 为源面点和导数，`wallPoints.start/end` 是两侧理论位置。上例中心 Z 分别为 11.75、12.75 mm。用源特征 ID 也可追溯已消耗的控制网。
- `normalWall` 包括距离 `start/end`、源面积 `sourceArea`、法向体积积分 `integralVolume` 和采样位置的最小伸缩系数 `minSampleScale`。最后一项仅供诊断。合并后体积、外表面积、质心和惯量用 `what:"exact"` 查询。连接侧壁为内核样条近似，最终体积可与法向积分有微小差异。

#### 直纹实体放样

`create_feature` 设置 `kind:"loft",ruled:true`。`op:"boss"` 可选 `merge:false` 创建独立实体，`op:"cut"` 用于切除。`profiles` 和 `profileSketchIds` 二选一。下例为 `build_part` 的参数，依次建立双圆台和同轴通孔。

```json
{"ops":[
  {"type":"feature","params":{"kind":"loft","ruled":true,"profiles":[
    {"plane":"Front","profile":{"kind":"circle","radius":15}},
    {"plane":"Front","offset":24,"profile":{"kind":"circle","radius":8}},
    {"plane":"Front","offset":48,"profile":{"kind":"circle","radius":15}}
  ]}},
  {"type":"feature","params":{"kind":"loft","op":"cut","ruled":true,"profiles":[
    {"plane":"Front","offset":-2,"profile":{"kind":"circle","radius":3}},
    {"plane":"Front","offset":50,"profile":{"kind":"circle","radius":3}}
  ]}}
]}
```

- 2–16 个平行截面须按轴向严格递增或递减。单一闭合边界可用直线、整圆与圆弧。顺序折返、开放轮廓、切除未接触材料或移除整个实体时拒绝提交。
- `inspect` 的 `what:"features"` 返回 `ruled` 和 `profileSketchIds`。通过 `manage_feature` 的 `action:"update"` 和 `params.profileSketchIds` 传整组新顺序。`ruled:false` 或创建时省略此字段沿用平滑网格方式，不能精确导出。
- [方圆过渡接头](testdata/r2/transition.osd) 的 `f32` 和 `f63` 为外形和流道，`inspect.what=exact` 精确体积 36613.539463 mm³。

#### 圆形扫描

`create_feature` 和 `build_part` 复用 `pipe`。以下批处理生成[蛇形回弯管](testdata/r2/return-tube.osd)。所有长度使用 mm。输入使用外**半径**，界面显示外径。

```json
{"ops":[{"type":"feature","params":{
  "kind":"pipe","radius":5,"thickness":1.25,"bendRadius":15,
  "pathProfile":{"kind":"polyline","points":[[-60,-45],[60,-45],[60,-15],[-60,-15],[-60,15],[60,15],[60,45],[-60,45]]}
}}]}
```

- 已有草图使用 `pathSketchId`，批处理中可传 `"$last"` 指向最近草图。内联 `pathProfile` 支持 `pathPlane`（默认 Front）和 `pathOffset`。折线默认开放，`closed:true` 可闭合。无需额外的截面草图。
- `thickness` 为零或省略时是实心圆棒，正值须小于 `radius`。纯折线用 `bendRadius` 自动画相切弯头。其余路径使用相切线弧链或整圆，省略 `bendRadius`。`op:"cut"` 沿路径移除材料，`op:"boss"` 可指定 `merge:false` 保留独立实体。
- `inspect.what=features` 返回 `pathSketchId` 与已生效的 `pipe`，包括 `length`、`innerRadius`、`bends`、`closed`、`area`、`volume`。面积和体积指布尔运算前的扫描工具。用 `manage_feature` 的 `update` 修改尺寸，`inspect.what=exact` 检查布尔运算后的零件。支持 `step-exact`、`iges`。

#### 三维尺寸、检验与工程图模型项目

以下 `build_part` 参数一次建立长方体和三项外形公差。每一项由零件最终拓扑计算，批处理中无效的引用或无法表达的偏差会令默认事务整体回滚。

```json
{"ops":[
  {"type":"primitive","params":{"kind":"box","width":80,"height":60,"depth":12}},
  {"type":"pmi","params":{"action":"auto","limits":{"kind":"symmetric","upper":0.1}}}
]}
```

- 在已有零件上使用 `manage_feature`，例如 `{"action":"pmi","params":{"action":"auto","bodyIndex":0,"locations":true}}`。实体编号从 0 起，省略则处理全部实体。自动方案选择可识别的外形面和整圆柱，可选孔轴到平面的定位尺寸。已存在的相同引用会跳过。
- 查询 `inspect` 的 `what:"pmi"`，按需传 `id`、`bodyIndex`、`limit`。检查 `count`、`truncated`，逐项看 `id`、`refs`、`kind`、`value`、`label`、`limits` 或 `error`。查失效项时省略实体过滤。原生窗口的 `what:"runtime"` 提供可见的已提交标注数 `modelDimensions`。
- 手工添加使用 `params.action="set"`，传 `refs` 数组（同一实体的一到两个面或边的 `topoId`，从 `inspect` 的 `faces` 或 `edges` 获取）。类型自动推断为 `length`、`width`、`radius`、`diameter`、`location` 或 `center`，可显式选择圆的半径或直径。改已有项传 `id`，省略引用保留原拓扑，省略 `limits` 清除公差。公差与图纸相同。例见[检验安装板](testdata/r6/inspection-plate.osd)的 `{"action":"pmi","params":{"action":"set","id":"md23","limits":{"kind":"deviation","upper":0.021,"precision":3}}}`。
- 同一 `params` 下的 `hide`、`show`、`delete` 需 `id`。`move` 另传 `offset:{"x":12,"y":-5}`（面向视口的标注平面，mm 向右、向上为正），省略偏移还原自动排布。`export` 的 `format:"pmi-csv"` 写出含隐藏项的[检验表](testdata/r6/inspection-plate.csv)，无效尺寸会中止写入。STEP 交换不含这些标注。
- 切到由该零件生成的工程图，用 `drawing` 的 `{"action":"import_pmi"}` 导入保持实际尺寸的项目。可选 `viewId` 与 `dimensionId`，后者在导入时为模型标注 ID。不指定 ID 时忽略隐藏项。同一张纸上同源同 ID 不重复，每次最多 64 项。装配、剖面、局部视图和不完整圆弧不参与自动导入。`drawing.inspect` 的 `dimensions[].modelId` 指回零件，导入后在零件上改公差。图纸移动和删除用图纸尺寸 ID。[图纸样本](testdata/r6/inspection-plate.osdrw)含六个关联尺寸。
- `drawing.inspect` 中的 `views[].shading` 表示着色计算方式。`clipped` 表示按投影深度裁剪，`average-depth` 表示超出计算或片段预算后的近似。复杂视图使用位图显示填色时，额外返回 `shadingPreview: "raster"`。工程图修改摘要的 `rasterViews` 表示这类视图的数量，数量为零时省略。`inspect` 的 `runtime` 返回画布上实际存在的 `rasterViews` 数量。响应不含预览图、着色路径或网格。PDF 和 SVG 继续导出矢量着色。

#### 工程图公差与标注位置

使用 `drawing(action="inspect")` 查询当前图纸的 `dimensions`，可按 `viewId`、`dimensionId` 过滤。有效尺寸返回 `value`、格式化的 `label` 与纸面锚点 `pos`，设定过公差的尺寸带 `limits`。检查 `status`、`error` 和 `dimensionError`。以下为 `drawing` 调用的参数，示例编号取自[公差样图](testdata/r6/plate-tolerances.osdrw)。

```json
{"action":"set_tolerance","dimensionId":"ddim7","limits":{"kind":"deviation","upper":0.021,"lower":0,"precision":3}}
```

- `add_dimension` 可在 `dimension.limits` 中给出相同规则。已有尺寸使用 `set_tolerance`。旧版 `dimension.tolerance` 为自由文字，不能与结构化公差同时提供。重选几何保留原尺寸的公差。
- `kind` 支持 `symmetric`（非负 `upper`）、`deviation` 和 `limits`（相对公称尺寸的有符号上下偏差）、`precision`（仅小数位数）。`precision` 为 0 至 6 的整数，省略时自动显示。`{"kind":"none"}` 清除规则。偏差单位为 mm 或度，显示精度不足、偏差颠倒或导致负长度时拒绝修改。
- `{"action":"move_dimension","dimensionId":"ddim6","pos":[270,190]}` 移动尺寸线上的文字锚点，圆尺寸移动引线转折点。单位为纸面 mm。移动与公差修改分别支持撤销和重做。

#### 基准特征符号与形位公差

用 `drawing` 的 `action:"control"` 在当前图纸操作。以下三次调用的坐标取自[检验板](testdata/r6/geometric-controls.osdrw)，单位为纸面 mm，原点在左下角。第一条只试选，第二条创建基准。第三条的 `gdt18` 应换成上一条实际返回的 `createdId`。

```json
{"action":"control","control":{"action":"probe","viewId":"dv2","anchor":{"x":157.2,"y":255}}}
```

```json
{"action":"control","control":{"action":"set","viewId":"dv2","anchor":{"x":157.4,"y":255},"pos":{"x":184,"y":256},"label":"D"}}
```

```json
{"action":"control","control":{"action":"set","viewId":"dv2","anchor":{"x":127.4,"y":242.68},"pos":{"x":199,"y":220},"spec":{"kind":"position","value":0.025,"precision":3,"diameter":true,"modifier":"M","datums":["gdt18","gdt12"]}}}
```

- `drawing.inspect` 返回全页 `controlCount` 与最多 64 条 `controls`，可用 `viewId` 限定视图。读取 `id`、`viewId`、`anchor`、`pos` 及 `label`、`spec` 或 `finish`，留意 `error`。返回坐标为二元数组，写入时传 `{x,y}`。`anchor` 在 1.5 mm 内吸附普通投影视图中的直线或正对的整圆。重合边优先前方，同深度歧义时拒绝。`pos` 是标注框中心。
- `set` 不给 `id` 时新建。更改已有项需带 `id` 和完整的 `label`（同页唯一 A–Z）、`spec` 或 `finish`，不能改变标注类型。`move` 只需 `id` 和 `pos`。`reattach` 传 `id`、`anchor` 及可选的 `viewId`、`pos`。`delete` 只传 `id`。引用中的基准需先从公差框移除。每次提交可单独撤销。
- `spec.kind` 支持 `straightness`、`flatness`、`circularity`、`cylindricity`、`lineProfile`、`surfaceProfile`、`angularity`、`perpendicularity`、`parallelism`、`position`、`concentricity`、`symmetry`、`runout`、`totalRunout`。`value` 为正值，必须能由 `precision`（0 至 6）准确表达。`datums` 按主次顺序给出本页基准 ID，最多三个。可按类型传 `diameter:true`、`modifier:"M"` 或 `"L"`。仅做参数和引用检查，不能据此断定图纸符合某一标准。

#### 表面粗糙度和标题栏

对新打开的[检验板](testdata/r6/geometric-controls.osdrw)调用 `drawing` 预览精磨要求。去掉 `preview` 后用相同参数提交。已有标注样图见[安装板表面要求](testdata/r6/surface-finish.osdrw)。

```json
{"action":"control","control":{"action":"set","preview":true,"viewId":"dv3","anchor":{"x":126,"y":110.18},"pos":{"x":136,"y":142},"finish":{"removal":"required","parameter":"Ra","lower":0.8,"value":1.6,"precision":1,"process":"精磨","lay":"perpendicular","allowance":0.3}}}
```

- `removal` 取 `any`、`required`、`prohibited`，`parameter` 取 `Ra`、`Rz`、`Rq`、`Rt`。上限 `value` 和可选下限 `lower` 单位为 µm，必须能用 `precision` 的 0–4 位小数准确表达。可选 `process` 最多 20 个常用汉字、英文或支持的工程字符，`allAround` 表示全周。仅 `required` 可有 `allowance`，单位 mm，最多四位小数。可选 `lay` 取 `parallel`、`perpendicular`、`crossed`、`multi`、`circular`、`radial` 或 `particulate`。
- 所有 `control` 编辑都可附 `docId`、`revision` 校验操作上下文。传 `preview:true` 时不改文档也不占用 ID，成功时非删除操作返回 `control` 及 `min`、`max` 纸面范围。检查 `drawing.inspect` 的全页 `finishCount`、`controls[].finish`、`caption` 或 `error`。原生窗口 `inspect.what=runtime` 另有 `finishes` 计数。粗糙度仅用于二维图纸，未关联的标注阻止导出。
- `drawing.inspect` 返回当前图纸的 `titleBlock`。`update_sheet` 可以按字段更新标题栏，未提供的内容保持不变，传空字符串可清空。可用 `title`、`drawingNo`、`partNo`、`material`、`drawnBy`、`checkedBy`、`date`、`company`、`revision`。外层 `docId` 和数字 `revision` 是可选文档保护条件，标题栏内的字符串 `revision` 是图样版本。图纸比例、制图标准和投影视角用外层 `scale`、`standard`、`projectionMethod`。图纸 `export.format=dxf` 使用毫米和 UTF-8 R2007，保留中文及标题栏投影符号。
- **高级视图、详图与制造注释/表格**：`drawing` 支持 `auxiliary`（辅助视图）、`add_view` 剖面模式 `sectionLine.mode`（`offset` 阶梯剖 / `half` 半剖 / `aligned` 旋转剖）、`break`（水平/竖直断开视图，视觉缩短同时保持真实未缩短模型尺寸；`annotation.clear=true` 取消）、`crop`（圆形/多边形剪裁视图；`annotation.clear=true` 移除）、`broken_out`（局部剖视图）、`alt_pos`（交替位置细双点画线叠加）、`tangent`（相切边 `visible`/`phantom`/`removed`）、`hatch`（区域剖面线/纯色填充）、`ordinate`（水平/竖直坐标尺寸）、`chamfer`（`2 × 45°`/`C2`/`2 × 2` 倒角尺寸）、`import_items`（从关联 `.osd` 零件导入驱动草图尺寸与特征参数并去重），以及 `add_weld`（ISO 2553 焊接符号）、`add_hole_callout`（自动孔标注）、`add_centerline`/`auto_centerlines`（手动/自动中心线）、`add_hole_table`（孔表）、`add_revision_table`/`add_revision_row`（修订表与行追加）和 `delete_annotation`（按前缀删除上述注释/表格）；以上全部支持 SVG、UTF-8 R2007 DXF 与矢量 PDF 完整导出。

```json
{"action":"update_sheet","titleBlock":{"material":"45 钢","partNo":"P-017","revision":"C"}}
```

#### 圆角、倒角、切线延伸与抽壳

[两侧柱根圆角](testdata/advanced/root-fillet.json) 在同一个批处理中生成板、横向圆柱和固定半径过渡。可先把 `dryRun` 设为 `true` 试算，严格交付时保留 `requireExact:true`。

```json
{"newPart":true,"requireExact":true,"ops":[
  {"type":"primitive","kind":"box","min":[0,-17,-5],"max":[31,0,5]},
  {"type":"primitive","kind":"cylinder","from":[0,-17,0],"to":[0,0,0],"radius":12,"merge":true},
  {"type":"feature","kind":"fillet","edgeFilter":"cylinderRoot","radius":6}
]}
```

- `edgeFilter:"cylinderRoot"` 选取目标实体上符合几何条件的外圆柱与板面间凹直边，板面须平行于轴线，且从轴线向外偏置。使用 `bodyIndex` 限定一个实体。只处理部分边时，先用 `inspect what=edges` 查找 `cylinderRoot:true`，再单独传入 `edgeTopoIds`。每组使用同一半径。与其他类型的圆角分步创建。
- 选择结果仅指可能的接触边。端部可随板面边界转折，接触带必须连续。跨孔、越界、相交及失去支撑的圆角在检查失败时不提交。不要沿用分裂前的旧标识。

以下 `build_part` 参数创建[圆角外壳](testdata/r2/rounded-enclosure.osd)。`vertical` 沿世界 Y 轴，`top` 取正 Y 顶部。两者与 `plane:"top"` 搭配使用。

```json
{"newPart":true,"ops":[
  {"type":"primitive","params":{"kind":"box","plane":"top","width":80,"height":60,"depth":30}},
  {"type":"feature","params":{"kind":"fillet","edgeFilter":"vertical","radius":6}},
  {"type":"feature","params":{"kind":"shell","faceFilter":"top","thickness":2}}
]}
```

- `inspect` 的 `what:"exact"` 应得约 24289.4866 mm³。用 `manage_feature` 的 `action:"update"`、`featureId` 和 `params:{"shellOutward":true,"thickness":3}` 向外抽壳，体积变为约 41940.5571 mm³。省略移除面可做封闭空心件。同一开口不可重复引用。
- 在前两步生成的圆角块上，可用 `inspect` 的 `what:"edges"` 获取一条上沿 `topoId`，再用 `create_feature` 传 `{"kind":"chamfer","edgeTopoIds":["实际边线标识"],"distance":2,"tangentProp":true}`。这里 `inspect.what=features` 显示 `selectedEdges=1`、`detailEdges=8`。也可直接使用 `edgeFilter:"top"`。自动延伸适用范围见 [README](GUIDE.md#圆角倒角与抽壳)。
- 直边倒角 `distance` 为第一侧距离。省略第二参数表示等距，指定 `distance2` 为双距离，指定 `chamferAngle` 为距离-角度（0° 到 90°，不含端点），`reverse:true` 交换两侧。更新时用 `{"chamferAngle":0,"distance2":4}` 从角度切至双距离。不允许同时指定两个正值。可识别的完整相切外圈以端面为第一侧，其他曲边用等距方式。
- 无效选边或壁厚导致整次操作回滚。精确 STEP/IGES 需要能在对应历史位置找到唯一解析边或开口面。不能确认时返回错误，不会自动导出网格替代。

#### 孔向导与钻尖

以下 `build_part` 参数创建有两个锥沉头盲孔的零件。也可将第二个 `params` 传给 `create_feature`。孔沿支撑面法线的反方向切入。

```json
{"newPart":true,"ops":[
  {"type":"primitive","params":{"kind":"box","width":60,"height":40,"depth":24}},
  {"type":"feature","params":{"kind":"hole","plane":"front","offset":24,"points":[[-12,0],[12,0]],
    "depth":12,"diameter":8,"countersink":14,"countersinkAngle":90,"drillPointAngle":135}}
]}
```

- `depth` 从支撑面量到直孔末端，包含沉头深度。显式盲孔要设正深度。钻尖夹角 `drillPointAngle` 为 1–179°，0 表示平底。旧文档及省略角度的请求沿用深度超过孔径 0.3 倍时为 118°、其余平底的规则。贯穿使用 `through:true`，无钻尖。
- `inspect` 用 `what:"features"` 和可选 `featureId` 查询 `hole`。示例返回 `headDepth` 3 mm、`pointAngle` 135°、`totalDepth` 约 13.657 mm。零值字段可省略。用 `manage_feature` 的 `action:"update"`、`params:{"drillPointAngle":0}` 改平底，此时总深为 12 mm。配置表可按 `特征ID.drillPointAngle` 驱动已显式设置的角度。
- 柱沉头用 `counterbore` 与 `counterboreDepth`。标准孔可用 `standard:"ISO",size:"M6",holeType:"counterbore"`。同组孔口不得相切或重叠，任一孔位未切到实体时整组失败。可用 `step-exact` 或 `iges` 检查导出与回读。

#### 钣金折弯、圆孔与展开

[折回边快装孔板](testdata/advanced/sheet-cutouts.json) 使用 `sheet.cutouts` 创建可旋转的开孔。以下两项可与 `sheet.holes` 同时使用。总长和总宽分别为 `length`、`width`，中心为所在直段的 `offset` 和宽向的 `across`，`angle` 是展开平面内逆时针角度。槽孔端半径自动取半宽，矩形窗口的 `radius` 省略时为直角。

```json
[
  {"kind":"slot","segment":1,"offset":18,"across":20,"length":24,"width":8,"angle":28},
  {"kind":"rect","segment":1,"offset":72,"across":23,"length":29,"width":16,"radius":3,"angle":-15}
]
```

`inspect {"what":"flat"}` 的 `blankArea` 和 `netArea` 为外框面积和扣孔后的净面积，单位 mm²。`contourCount` 和 `cutLength` 统计外框及全部内孔轮廓，不含进退刀和折弯标记。导出 `flat-dxf` 时，`HOLES` 层包含直线、圆与圆弧。导出 `flat-step` 或 `flat-iges` 时，原点与展开 DXF 一致，厚度沿 +Z，使用整个板件，不传 `frameId` 或实体筛选。用 `step-exact` 导出折叠状态。

[错台褶边安装板](testdata/advanced/sheet-forms.json) 在创建 `sheet` 基体时同时传 `sheetOps`。也可通过 `manage_feature` 的 `action:"update"` 单独传 `params.sheetOps`，按数组顺序处理 1–64 个操作。一处失败会放弃整组。每步的段号按当时的直段顺序从 1 开始计数。结果写回基体，`manage_feature` 的 `get` 可读回直段、折弯及其标识。

| `sheetOps` 中的一步 | 几何含义 |
| --- | --- |
| `{"kind":"flange","angle":90,"length":25,"radius":3}` | 全板宽边线法兰。`length` 是新增直段的切线长度。端部操作的 `edge` 省略时用 `end`，也可用 `start`。 |
| `{"kind":"flange","edge":"near","segment":2,"length":12,"angle":90}` | 横向法兰。近边 `near` 在 Z = 0，远边 `far` 在 Z = 板宽。`segment` 默认固定直段，角度绝对值不超过 90°。每侧最多一个，支撑直段不能有端部裁剪。 |
| `{"kind":"miter","edge":"far","segment":2,"length":12,"angle":90,"miterAngle":30,"side":"near"}` | 对远边法兰斜切直段起点。此处 `side` 的 `near` / `far` 指展开的低 X / 高 X 端，`both` 裁剪两端。 |
| `{"kind":"miter","angle":90,"length":15,"miterAngle":30,"side":"both"}` | 斜接法兰。两侧从折弯切点开始斜切，每侧缩进 `length × tan(miterAngle)`。可改用 `near` 或 `far` 只切一侧，斜接角必须在 0° 与 90° 之间。 |
| `{"kind":"rip","edge":"end","at":27,"gap":2,"length":8}` | 从自由边向直段内撕裂。槽中心距板宽起点 27 mm，净宽 2 mm，深 8 mm。可在已斜接的端部追加。 |
| `{"kind":"closedCorner","edge":"start","gap":0.5}` | 两端互相垂直、至少三处平行折弯、自由边均未裁剪时，起边覆盖末边，留 0.5 mm 净距。保存调整后的首末段长度，不建立随动配合。 |
| `{"kind":"jog","edge":"start","height":20,"angle":60,"length":24,"radius":2}` | 两次反向等角折弯成转折。角度绝对值不超过 90°。高度为平行板中面间距，必须容得下两段圆弧和中间直段。 |
| `{"kind":"hem","length":10,"gap":2,"angle":-180}` | 开口褶边，`gap` 为两内侧的净距。默认向上折 180°，负角向下。`noDeduction:true` 表示折弯扣除不适用。 |
| `{"kind":"curl","edge":"start","length":1.5,"radius":5,"angle":270}` | 圆卷边。180° < 角度绝对值 < 360°，末端直长不能引起自交。仅支持 K 因子和余量。起边卷曲时 `sheet.bendDetails[i].atStart=true`，切换固定面不改变自由端。 |
| `{"kind":"bend","segment":1,"at":36,"angle":60,"radius":4}` | 横贯指定直段，在距起点 36 mm 的展开中心线折弯。保持展开总长和孔心位置，孔不得进入折弯区。 |

复用「同时折弯」流程时，把各边的操作一起传入 `sheetOps` 即可。先传横向法兰，再传起边法兰，保证 `segment` 指向插入前的直段。一组操作只有一次提交和一次撤销。

[四边托盘](testdata/mechanical/tray.osd) 的横向法兰保存在 `sheet.sideFlanges`。`panelKey` 标记所在直段，新增起边折弯改变段号时该标记保持不变。方程键如 `$last.lengthNear`、`$last.sideAngleFar` 和 `$last.miterAngleFar`。补偿数组 `bendRules` 先按 `angles` 排列，再按 `sideFlanges` 顺序追加。`inspect` 的 `flat` 结果中，带横向法兰的零件每道折弯均有 `from`、`to` 端点，横向弯另有 `edge`。主轮廓折弯的 `center` 为 X，横向折弯为 Y。此类零件的[折弯表](testdata/mechanical/tray.csv)另有 `axis`、`edge`、`panel_key` 和端点坐标列，`width_mm` 表示本次折弯的跨距，`flat_length_mm` 沿该弯的展开方向量取。普通平行折弯表的格式不变。

#### 按折弯表预览部分展开

打开[四边托盘](testdata/mechanical/tray.osd)，用 `inspect` 固定底板，预览第 1、4 道折弯各展开一半。

```json
{"what":"flat","params":{"stage":{"fixedPanel":2,"unfold":[1,4],"percent":50}},"start":0,"limit":4}
```

`unfold` 必填，按折弯表从 1 编号，主轮廓在前，横向法兰在后。传 `[]` 可读取原始折叠状态。`fixedPanel` 是从 1 开始的主轮廓直段序号，默认沿用设计的固定直段。`percent` 是 0 至 100 的整数，默认 100。`start` 从 0 开始，`limit` 默认 6，最多 16。

`bends` 返回原角度 `original`、当前角度 `angle`、当前内半径 `radius`、展开长度 `allowance` 和中面折弯中心线 `from/to`。托盘的第 1、4 道剩余角度绝对值均为 45°，第 2、3 道仍为 90°。完全展开的折弯带用 `radius:0` 表示平面。`meshBounds` 是临时网格的轴对齐包围盒。结果附文档和修订号。移除 `params.stage` 恢复完整毛坯查询。预览不改变零件、工艺表或 DXF 输出，也不预测回弹和模具干涉。

端部裁剪记录在 `sheet.endCuts`。直接编辑时斜接角用 `angle`，撕裂深度用 `depth`。设置 `endCuts:[]` 可移除裁剪。先折弯，最后裁剪。已有裁剪的端部不能继续追加法兰，槽口不得跨入折弯区、斜切边或相交的孔槽。单个钣金基体最多 64 次切除，双侧斜接占两次。

对[斜接支架](testdata/mechanical/miter-bracket.osd) 调用 `inspect {"what":"flat"}` 可读取实际外轮廓 `outline` 和点数 `outlineCount`。用 `params.start` 与 `limit` 分页，`nextStart` 给出下一页的起点。`blankArea` 仍为矩形毛坯面积，`netArea` 和 `cutLength` 使用斜切、撕裂后的轮廓。展开查询及导出不会改变折叠模型。

`sheet.bendDetails` 按 `angles` 顺序，每项可用 `radius` 覆盖全局 `insideRadius`。转折起点有 `jogHeight`，紧接着的 `return` 角与起点相反。`fixedPanel` 是固定直段，`panelKeys` 和折弯 `key` 是持久编号，修改尺寸时保留。用 `inspect {"what":"flat"}` 查展开结果及实际内半径。

以下 `build_part` 参数建立带两个孔的 U 形支架。直接调用 `create_feature` 时传入内层 `params` 的内容。钣金必须是第一个特征。

```json
{
  "newPart": true,
  "ops": [{"type":"feature","params":{"kind":"sheet","sheet":{
    "width":45,"thickness":2,"insideRadius":3,"kFactor":0.4,
    "lengths":[30,20,40],"angles":[90,90],
    "holes":[{"segment":1,"offset":10,"across":9,"diameter":6},
             {"segment":3,"offset":16,"across":22.5,"diameter":8}]
  }}}]
}
```

- 单位为 mm 和度。直段 `lengths` 按切点计算，折弯 `angles` 个数比直段数少 1。常规折弯角绝对值至少 0.001° 且小于 180°，`hem` 与 `curl` 的角度见上表。正角上折、负角下折。K 因子在 0 到 1 之间。孔的 `segment` 从 1 计，`offset` 沿该段从起点量，`across` 从板宽的 Z = 0 边量。仅支持直段内部互不相交的圆孔。
- `manage_feature` 的 `update` 可用 `params.sheet` 局部修改字段，数组整组替换。配置可用 `$last.width`、`$last.thickness`、`$last.insideRadius`、`$last.kFactor`、`$last.length1`、`$last.bend1`、`$last.curlAngle1`（圆卷边）、`$last.bendRadius1`（局部半径）、`$last.hole1Diameter`、`$last.hole1Offset`、`$last.hole1Across` 等参数。
- `inspect` 的 `what:"flat"` 返回展开长宽、板厚、折弯与孔总数、折弯中心及余量、孔中心及直径，数组受 `limit` 限制，可检查 `truncated`。示例应得 101.938052 × 45 mm。用 `export` 的 `format:"flat-dxf"` 导出毫米展开图，用 `step-exact` 导出折叠实体。展开要求历史位于末尾，所有后续特征已压缩。

##### 逐弯补偿和 CSV

- `create_feature` 和 `build_part` 的 `feature` 操作可用 `sheet.bendRules`。省略或空数组沿用全局 K。提供数组时每个转角对应一个对象，`{}` 继承，`{"mode":"k","value":0}` 明确指定局部 K 为零。`allowance` 和 `deduction` 以毫米计，对应中性层弧长和外侧虚尖扣除。转角用度，正负决定折弯方向。有效 K 超出 0–1、内弧弦长退化或扣除精度不足时拒绝提交。
- `manage_feature.update` 传 `params.sheet.bendRules` 整组替换，或单独传 `params.bendCSV`（完整 UTF-8 CSV 文本，最大 1 MiB）。`build_part` 中的 `manage_feature` 可用 `featureId:"$last"`。模式按折弯位置共用，配置参数按模式是 `f2.kFactor1`、`f2.allowance1` 或 `f2.deduction1`，全局 K 仍是 `f2.kFactor`。禁止换模式覆盖方程。
- `inspect.what=flat` 增加 `overrideCount`，每道弯有 `mode`、`effectiveK`、`allowance`、`deduction` 与 `center`。继承全局 K 时 `mode` 为 `k` 且 `inherited:true`。`export.format=bend-csv` 导出折弯明细。仅修改 `rule_mode` 和 `rule_value` 两列。`global` 时值为空。导入时核对折弯编号和来源几何，按当前模型重算结果列。±90° 时外侧切线退距等于外半径，导出时保留浮点数的往返精度。
- 在[四孔支架](testdata/r7/bent-bracket.osd)上按顺序调用 `manage_feature` 和 `inspect`，展开长应为 101.8 mm。对照[样本 CSV](testdata/r7/compensated-bracket.csv)。

```jsonl
{"action":"update","featureId":"f2","params":{"sheet":{"bendRules":[{"mode":"allowance","value":6.2},{"mode":"deduction","value":4.4}]}}}
{"what":"flat","limit":4}
```

#### 孔径选型与智能扣件

先用 `assembly.inspect` 确认零件实例 ID。`assembly` 的 `toolbox_catalog` 带 `params.fastener` 时预览，不带时列出标准件库。通过 `inspect {"what":"schema","kind":"fastener"}` 可读取参数说明。

```jsonl
{"action":"toolbox_catalog","componentId":"c2","params":{"fastener":{"kind":"socket_cap_screw","washers":"both","headDirection":{"y":-1}},"requireExact":true}}
{"action":"insert_toolbox","componentId":"c2","docId":"d1","revision":6,"params":{"fastener":{"kind":"socket_cap_screw","washers":"both","headDirection":{"y":-1}},"requireExact":true}}
```

- 第二行使用预览返回的 `docId` 和 `revision`，保留相同选项。`plan.sets` 按孔返回 `boreId`、从头到螺母的 `stack`、夹持厚度 `grip`、最短长度 `requiredLength`、伸出量 `protrusion` 和 `parts`。提交成功后各零件含 `id`，可整体撤销。`plan.skipped` 列出识别后未采用的孔及原因。
- `componentId` 为零件或刚性子装配中的零件路径。`fastener.boreIds` 指定该零件上的圆柱面 ID，指定时必须全部可用。省略则搜索可匹配的孔。支持两端有平面支承的 ISO 普通间隙通孔，直径容差 ±0.05 mm。自动叠层要求同轴且紧贴。避开盲孔、螺纹孔、开槽和不完整孔壁。
- `kind` 选 `hex_bolt` 或 `socket_cap_screw`，`washers` 选 `both`、`head`、`nut` 或 `none`。方向用世界坐标 `headDirection` 指向头侧，默认朝孔轴最大分量的正方向。`size` 可筛选规格，`length` 指定杆长，`extraThreads` 指定最少伸出牙数，默认 2。
- `requireExact:true` 对试装后的装配做 OCCT 实体干涉检查，新扣件发生重叠会拒绝写入。省略时仅检查选型、轴线和配合。此功能使用简化的公称螺母孔，不评估牙型接触或承载力。修改板厚后重新核对杆长。
- 手动插入继续使用 `{"action":"insert_toolbox","params":{"kind":"hex_nut","size":"M6","nominalBore":true}}`。`nominalBore` 仅用于螺母，默认按底孔直径建模。

#### 装配实例的配置与明细表

- `assembly` 的 `insert` 可选 `configurationId`，省略则跟随源零件。对已有直接实例调用 `{"action":"set_configuration","componentId":"c2","configurationId":"cfg18"}`。空字符串恢复跟随，未传入标识则拒绝。实例配置不会改变已打开源零件的活动行。阵列继承源实例。
- `assembly` 的 `inspect` 以 `configurationId` 表示固定引用，`resolvedId` 与 `configurationName` 表示实际使用行，`configurations` 列出可选行。源行失效时返回 `configurationError`，不会静默替换，需重新指定或撤销源修改。失败时禁用质量、干涉和几何交付。
- `assembly.properties` 的 `params.excludeFromBom` 为布尔值，传 `true` 排除，`false` 恢复。直接零件和子装配都可使用。子装配只允许单独修改该项。`assembly.inspect` 以 `hidden` 和 `excludeFromBom` 分别标识隐藏与排除，默认值为假。明细表跳过被排除的整组实例，装配物理质量及几何保持不变。
- `assembly.properties` 用最新 `assembly.inspect` 的 `docId`、`revision` 和直接零件 `componentId`。`params` 只传要改的字段，合为一次可撤销修改。`density` 为可计算的正数，单位 kg/m³。材料和零件说明为不含控制字符的单行 UTF-8 文本，各最多 4096 字节。空字符串清除材料名、说明或颜色，清除名称后保留原密度。`color` 使用 `#rrggbb`。阵列继承种子，刚性子装配内部请先改源再刷新。概要中超长说明设 `descriptionTruncated`，指定直接零件可查全文。
- `drawing.auto_balloon` 建立关联明细表。`drawing.inspect` 返回 `docId`、`revision`、`bom[]` 中的表标识 `id`、毫米宽高、超框时的 `outsideFrame` 和 `rows`。各行包含 `item`、零件名、配置、材料、说明和数量。`massBasis` 为 `mesh` 或 `occt` 时有单件质量 `kgEach`，为 `unavailable` 时用 `refresh_bom` 重算。在[铝板表面处理](testdata/r5/finish-plates.osa)中，同配置零件按不同表面要求分为数量 2 和 1 两行，单纯改色不会拆行。
- `drawing.edit_bom` 的 `bom` 对象填本次查询的图纸标识、修订号、表标识、项目号与新说明。只覆盖图纸行，传 `""` 恢复零件说明。旧修订拒绝写入，重新查询后确认目标。以下标识和修订号只作示例。

```jsonl
{"action":"properties","componentId":"c2","docId":"d1","revision":3,"params":{"material":"6061-T6 铝合金","density":2700,"color":"#4b8fd6","description":"本色阳极氧化","transparent":false}}
{"action":"edit_bom","bom":{"docId":"d2","revision":5,"id":"bom6","item":1,"description":"本色阳极氧化，按样板验收"}}
```

#### 大型装配分页

`assembly` 的 `inspect` 用 `params.start` 指定从零开始的偏移。总览中的 `components`、`mates`、`features` 各自使用相同偏移和页长，`params.limit` 默认 64，最大 64。三项总数分别为 `componentCount`、`mateCount` 和 `featureCount`。指定子装配 `componentId` 后，分页对象是 `leaves`，总数为 `leafCount`，默认每页 12 条，最大 64 条。负数参数无效。零件局部面和边的摘要只接受条数限制。

任一分页集合还有数据时，返回 `nextStart`。将其作为下一次的 `params.start`，带上首份响应的 `docId` 和 `revision`。出现修订冲突时从第一页重读。以下第二行的标识与修订号需替换为实际值。

```jsonl
{"action":"inspect","params":{"start":0,"limit":16}}
{"action":"inspect","docId":"d1","revision":3,"params":{"start":16,"limit":16}}
{"action":"inspect","componentId":"c3","params":{"start":0,"limit":4}}
```

总览中的 `activeInstances` 统计已解析的未压缩零件实例，包括隐藏件和阵列副本。`geometrySources` 和 `sourceTriangles` 按共享显示几何去重计数。比如 [AS1 阵列](ASSEMBLY_PERFORMANCE.md)有 64 个根组件，1,152 个活动叶实例，5 个源网格和 3,520 个源三角形。完整显示的三角形数量还取决于各源的使用次数。查询预算可用 `inspect` 的 `{"what":"runtime","kind":"geometry"}`。

#### 刚性子装配与配合路径

用 `workspace.open` 打开[双工位导向样件](testdata/r5/rigid-guide.osa)。以下依次是 `assembly` 的查询参数，每行一次调用。

```jsonl
{"action":"inspect"}
{"action":"inspect","componentId":"c3"}
{"action":"inspect","componentId":"c3/c2","limit":4}
{"action":"inspect","componentId":"pat6:c3:1:0/c3","limit":4}
{"action":"mass"}
```

- 总览中 `c3` 是刚性组，`leafCount` 为 2，`patternInstances` 最多给出 32 个顶层阵列副本 ID。查组可得内部零件路径与装配坐标，查完整路径可得当前零件局部的面、边、拓扑标识及装配位姿。每类默认 12 条，`limit` 最高 64 条。样件质量统计 `componentCount` 为 6，包含隐藏件，去除压缩件。
- `mate` 或 `update_mate` 中的销轴圆柱面写作 `{"componentId":"c3","subPath":"c2","refKind":"face","topoId":"f3:side:0:0:0"}`。父配合按完整路径重新解析，允许内层阵列路径。顶层阵列副本只可检查，不能单独配合。变换、压缩、爆炸等传入组 ID。
- 在另一装配体中 `insert` 可传 `sourceDocId` 或 `sourcePath` 指向 `.osa`，整个装配按当前姿态嵌入为刚性快照。不能同时提供零件预设或配置。重新读取它时，先 `inspect` 取得父装配的 `docId` 和 `revision`，再传 `{"action":"refresh","componentId":"c3","docId":"实际父文档 ID","revision":12}`，替换成当前值。来源替换、编辑未结束、配合失效和版本过期均不提交。没有独立源文档的样件内部组仅可离线使用。

#### 柔性子装配

用 `workspace.open` 打开[双工位限位推杆](testdata/advanced/flexible-pair.osa)。以下各行均为 `assembly` 参数。写入前用刚取得的 `docId` 和 `revision` 替换示例值。第一次定位只改变第一工位。第二行程用 `c3/m5` 独立驱动。

```jsonl
{"action":"inspect","componentId":"c2"}
{"action":"drive_mate","mateId":"c2/m5","driver":"position","value":32,"docId":"当前装配 ID","revision":1}
{"action":"move","componentId":"c3/c3","delta":[0,0,5]}
{"action":"inspect","componentId":"c2"}
{"action":"flexible","componentId":"c2","params":{"flexible":false},"docId":"当前装配 ID","revision":3}
```

- `insert` 传 `params.flexible=true` 插入柔性子装配。已插入的实例用 `flexible` 在刚性与柔性间切换。`fixed=true` 固定组坐标系，内部活动件仍可运动。
- 用 `inspect` 查询直接组的 `leaves` 和 `joints`。限位使用 `driver="position"`，单位 mm 或 °。对内部机械配合可传 `driver="A"` 和角度。位移、旋转和绝对位姿使用完整活动件路径和装配坐标。父配合的参考仍写作 `{"componentId":"c2","subPath":"c3","refKind":"face","topoId":"f4:cap_top"}`。
- 内部机械传动和线性耦合需要固定承载坐标系。运动路径不可穿过刚性实例，阵列副本不可单独移动。超出行程的增量移动停在限位，超范围绝对定位、与外部约束冲突的驱动会被拒绝。

#### 装配限位

在[滑套行程](testdata/r5/limited-slide.osa)上依次调用 `assembly`。滑套 `c3` 初始在 20 mm。超过允许范围的平移会停在端点，指定绝对位置时超范围则拒绝。更新配合仍需传两个参考。

```json
{"action":"inspect"}
{"action":"move","componentId":"c3","delta":[0,0,100]}
{"action":"drive_mate","mateId":"m5","driver":"position","value":23}
{"action":"update_mate","mateId":"m5","mateKind":"limitDistance","refA":{"componentId":"c2","refKind":"face","topoId":"f3:cap_bot"},"refB":{"componentId":"c3","refKind":"face","topoId":"f3:cap_bot"},"flip":true,"alignment":"aligned","params":{"min":8,"max":35}}
```

- `mate` 和 `update_mate` 接受 `limitDistance`（mm）或 `limitAngle`（度）。`params.min`、`params.max` 必须成对提供，允许两者为零或相等。涉及平面时沿平面法向测距，可为负，`flip` 反向测量。点距与轴距非负。角度取 0–180°，`flip` 改用补角。可同时传 `docId` 和 `revision` 防止提交过期编辑。
- `inspect` 返回 `components[].remainingDof` 和有效限位的 `mates[].limit`，后者含 `value/min/max/toLower/toUpper/unit/status`，单位为 `mm` 或 `deg`。状态有 `lower/inside/upper/locked/outside`。压缩或失效的限位只返回边界和诊断，不给出当前位置。距离配合未满足平行条件时也不会把投影距离当作有效读数。
- 在[摆板开合](testdata/r5/limited-hinge.osa)上用 `{"action":"drive_mate","mateId":"m6","driver":"position","value":90}` 可将原 35° 的摆角调至 90°。返回新的 `limit`。定位只改变姿态，保留 15°–110° 区间。传动链上的转角按齿比、导程分步累计。相冲突的配合、越界或过期修订均不提交。支持单轴转动和直线导向的限位检查，不能替代运动仿真或通用路径碰撞检查。

#### 直线行程检查

用 `workspace.open` 打开[双止挡导轨](testdata/r5/flanged-slide.osa)，再将以下参数传给 `assembly`。移动件为 `c3`，参照件为 `c2`。也可用 `inspect` 查询 `{"what":"schema","kind":"linear_travel"}`。

```json
{"action":"linear_travel","componentId":"c3","params":{"againstId":"c2","direction":[0,0,1],"minOffset":-100,"maxOffset":100,"intervals":12,"tolerance":0.001}}
```

结果中 `sampled:true`，`ranges` 有一个区间，`start.offset` 约为 −80 mm，`end.offset` 约为 80 mm，`span` 为 160 mm。`mass` 约为 0.531402 kg。两端 `centerOfMass.z` 约为 −43.10249 和 49.77997 mm。

使用 `inspect` 的 `{"what":"snapshot","source":"live","view":"iso"}` 可查看当前装配材质。有组件的装配默认隐藏标准基准面，手动显示后实时截图也会包含基准面。行程查询保留当前姿态，查看端点可在桌面端「直线行程检查」中拖动滑块。

- 两个 ID 均为未压缩零件的完整实例路径。`direction` 为世界方向，自动归一化。偏移相对当前装配位置，单位 mm，范围在 ±10⁷ 内且从小到大。可传顶层 `docId` 和 `revision`。计算期间切换或编辑装配会使结果失效。
- `intervals` 为 2–64，默认 12。`step` 是均匀采样步长。`tolerance` 控制干涉边界的细化宽度，范围 0.00001–1 mm，默认 0.001 mm，须小于步长。最多 160 次检查，时限两分钟。达到上限仍未完成时返回错误。
- 每个端点包含移动件原点世界坐标 `position`、两件合计重心 `centerOfMass` 和偏移 `offset`。`blockedOffset` 为容差内另一次实测干涉位置，省略表示到达扫描边界。全部采样位置干涉时 `ranges` 为空。
- 仅用 OCCT 检查两件在试移后的实体交集，允许接触。忽略其他组件和配合，支持固定件，不改变姿态或撤销栈。窄小的障碍和间隙可能漏检，采样结果不能证明连续路径无碰撞。

#### 装配机械配合

用 `workspace.open` 打开 [双齿轮样件](testdata/r5/gear-pair.osa) 的本机绝对路径。对 `assembly` 依次传入下列参数。第一步可查看配合 ID，第二步驱动小齿轮，第三步由大齿轮反向驱动。

```json
{"action":"inspect"}
{"action":"drive_mate","mateId":"m8","driver":"A","value":450}
{"action":"drive_mate","mateId":"m8","driver":"B","value":-90}
```

- `drive_mate` 的 `value` 是本次角度增量（度），默认驱动 A。每次成功执行产生一条撤销记录。返回 `drive.angleA`、`drive.angleB`（累计角度）与 `drive.travel`（毫米）。示例两次结果分别为 450° / −225° 与 630° / −315°。被抑制或失效的配合、固定的输入端、无法满足全部约束的运动均不会提交。
- `insert` 预设件含 `gear20`、`gear40`。创建或编辑时使用 `mate` / `update_mate`，用 `refA`、`refB` 指定不同零部件的参考。此时 `mateKind:"gear"` 的 `value` 为正齿数比 A/B，要求平行轴，默认 A 与 B 反向。`rack` 的 A 为小齿轮轴、B 为垂直于轴的齿条方向，只支持 A 输入。`screw` 要求同轴。后两者的 `value` 是每转行程（mm），`flip:true` 翻转传动方向。编辑会重新设定起始姿态。
- 需另用标准配合保持支撑方向。轴参考可用圆柱面、圆边或轴；齿条方向可用直边或平面法向。驱动不执行碰撞检测，需要时在提交后调用 `assembly.interference`。多圈输入应使用 `drive_mate`。

#### 参考点与装夹坐标系

`ref_geom` 的 `action=point` 可用 `kind=xyz` 与 `origin:[x,y,z]`，或 `kind=edge` 与直边、圆弧或椭圆弧的 `edgeTopoId` 及 `datum:{fraction:0.5}`（0 到 1，按长度计），或 `kind=center` 与圆、椭圆及其弧段的 `edgeTopoId`。交点使用 `datum.refs` 传引用 ID。按三平面、两轴、轴与平面的顺序，分别为 `planes`、`axes`、`axisPlane`。有歧义或不相交时返回错误。

沿边固定距离时，将 `inspect what="edges"` 返回的 `topoId` 填入 `edgeTopoId`。选择两端都有顶点名称的直边、圆弧或椭圆弧。例如，以下请求在距终点 3 mm 处创建一个参考点。

```json
{"action":"point","kind":"edge","edgeTopoId":"<topoId>","datum":{"distance":3,"fromEnd":true}}
```

- `distance` 是毫米数，必须大于零且小于实际边长。`fromEnd` 默认省略，从初次选择的起点量起。距离和比例不能同时填写。改为按比例时，传完整的 `id`、`kind`、`edgeTopoId` 和 `datum.fraction`。
- `inspect what="references"` 返回 `distance`、`fromEnd` 和实际起算端的 `startVertexId`。名称随上游特征重建，边的遍历方向变化不会交换起算端。零件格式为 v55。边缩短到指定距离以内时，重建会报告错误。
- 圆弧按解析半径和有向圆心角计算，椭圆弧按积分弧长定位。闭合圆和椭圆没有可选端点。两侧壁之间经验证的两条独立交线可通过各自的 `@j+` 或 `@j-` 名称区分。只能使用 `inspect` 返回的完整标识。

从 `inspect what="edges"` 读到 `startVertexId` 或 `endVertexId` 后，可直接向 `ref_geom` 传下面的定义。也适用于 `build_part` 的 `type="ref_geom"`。提交后将其保存为带顶点名称的边线端点，`inspect what="references"` 返回 `method="edge"`、`edgeTopoId`、`vertexId` 和求值位置 `afterId`。不要同时传坐标、比例或另一条边线。

```json
{"action":"point","kind":"vertex","datum":{"refs":["<startVertexId>"]}}
```

`action=frame` 的 `datum` 包含 `originId`（默认全局原点）、`xRef`、`yRef`（X/Y/Z、参考轴 ID 或参考点 ID）和可选 `flipX`、`flipY`。优先保留 X 方向。对点或坐标系传 `id` 和完整定义可保留 ID 更新，删除用 `action=delete_datum`。使用坐标系 ID 作为 `plane` 即可在其 XY 面建模，不叠加偏移。

以下 `build_part` 请求在全局 Z=15 mm 处定义原点，沿全局 +Y、−X 建立局部 X、Y。批处理中 `$pt1`、`$cs1`、`$rp1`、`$ra1` 表示文档内第一个参考点、坐标系、自建基准面和参考轴，省略序号取该类最后一项。

```json
{"newPart":true,"ops":[
  {"type":"ref_geom","params":{"action":"add_plane","kind":"offset","base":"front","offset":15}},
  {"type":"ref_geom","params":{"action":"point","kind":"planes","datum":{"refs":["$rp1","top","right"]}}},
  {"type":"ref_geom","params":{"action":"point","kind":"xyz","origin":[0,10,15]}},
  {"type":"ref_geom","params":{"action":"frame","datum":{"originId":"$pt1","xRef":"$pt2","yRef":"X","flipY":true}}},
  {"type":"primitive","params":{"kind":"box","plane":"$cs","width":80,"height":40,"depth":12}}
]}
```

### 追踪零件实体面、边和顶点

按 `build_part` 加载 [圆环槽与密封圈](testdata/advanced/ring-clearance.json)，可用下列 `inspect` 请求追踪槽两侧的面。示例中的 ID 来自空白零件，其他文档应从 `faces` 或 `references` 读取实际 ID。

```json
{"what":"references","kind":"history","id":"f4:cap_top"}
```

`events` 按特征顺序给出 `generated`、`split`、`replaced`、`deleted`，最后追加相邻两次重建中核实的 `merged` 事件。`featureId` 限定产生变化的特征，`start/limit` 按事件分页，每页最多 64 条。用 `inspect` 的 `{"what":"edges","limit":8}` 取得边的 `topoId`，可核对的直边、圆弧和轮廓交线端点另有 `startVertexId`、`endVertexId`。将其中一个值作为 `history` 查询的 `id`，即可查看对应的支撑面事件和该边或顶点的 `resolution`。三平面顶点仍使用 v46 命名。拉伸轮廓的端面和两张解析侧壁可共同定位圆弧端点。三个支撑相同时，`|rim+`、`|rim-` 按截面方向区分两个交点。相切、分裂或重复的支撑不自动命名。带分支顶点或弧长起点的文件需要 v54。

双向拔模的腰线直边或弧线在两个端点均能确认时，`inspect what="edges"` 返回 `neutralSection:true`。每个端点对应四张侧壁，由同一特征的两条源图元分别生成正、负两侧，`|waist+`、`|waist-` 区分截面交点。可直接将返回的顶点 ID 用于 `targetVertexId`、`ref_geom` 或测量。对[双向带孔透镜](testdata/advanced/lens-split-draft.json)，两角点间距为 16 mm。切换至连续斜率时腰线消失，不会自动改绑到端盖。

在 `create_feature` 或 `build_part` 的 `feature` 操作中传 `targetVertexId`，即可按该顶点在拉伸轴上的投影确定终止位置。例如在[透镜样例](testdata/advanced/lens-draft.json)之后，从上端面圆弧取实际的 `startVertexId` 填入下例。新矩形的面积是 6 mm²，深度随透镜变化。此处使用 Front 草图平面。

```json
{"kind":"extrude","plane":"front","profile":{"kind":"rect","center":[24,3],"width":3,"height":2},"merge":false,"targetVertexId":"<startVertexId>"}
```

`targetVertexId` 隐含 `endCondition:"upToVertex"`，不能同时指定终止面、贯穿、中面或方向 2。`inspect what="features"` 保留原始 `targetVertexId`。只有当前重建能解析终止位置时才返回 `targetPoint` 和 `stopDepth`。压缩特征时不返回上一次的坐标。`manage_feature action="update"` 可以在 `params` 中改选顶点，或用 `{"endCondition":"blind","depth":3}` 改回固定深度。保存的特征只依赖顶点名称和历史，不依赖视口边线编号。

### 创建和编辑关联基准面

用 `inspect` 查 `{"what":"references"}`。要更名或隐藏一项，向 `manage_feature` 传该行的 `kind` 和 `featureId`，后者取该行的 `id`。`plane`、`axis`、`point`、`frame` 分别也接受 `$rp1`、`$ra1`、`$pt1`、`$cs1` 等文档相对别名。建议带 `docId` 和 `ifRevision`，避免改到另一个修订。示例中的两条命令要分别发送。

```json
{"action":"rename","kind":"plane","featureId":"$rp1","name":"顶面限位"}
```

```json
{"action":"set_visible","kind":"plane","featureId":"$rp1","visible":false}
```

重新查询时隐藏项有 `hidden:true`。四类参考的显示状态随零件保存，可以撤销、重做。隐藏不改变依赖它们的几何。重名时请用持久 ID。标准面名称在建草图时仍指标准面，同名参考面请传 ID。

`ref_geom` 的 `add_plane` 新建基准面。`edit_plane` 需要已有的 `id` 和完整定义，保留基准面 ID、显示状态及下游引用。省略名称时沿用原名。先通过 `inspect what="references"` 读取平面定义，`method` 对应写入时的 `kind`。在局部坐标系中查询也不会改变构造用的全局 `points`。详细参数见 `inspect what="schema" kind="reference_plane"`。

| `kind` | 支撑和定位 |
|---|---|
| `offset` | `base` 取标准面或参考面 ID，默认 Front。也可单独传平面面号 `faceTopoId`。有一个 `pointIds` 时先平移支撑面经过该参考点，再沿面法向偏移 `offset` 毫米。新建时 `count` 可为 1 至 10，创建间距为 `offset` 的独立平面，返回最后一个 ID。 |
| `threePoint` | 三个不同且不共线的 `pointIds`。第一个点为原点，第二点给出 X 方向，第三点决定 Y 轴正侧。也可改传三个固定坐标 `points`。 |
| `angle` | `base` 或 `faceTopoId`，加旋转角 `angle`（度）。以 `secondId` 指定参考轴，或以 `edgeTopoId` 指定直边、圆边或圆弧。省略时绕支撑面 X 轴。 |
| `midplane` | `base` 或 `faceTopoId`，加第二平面 `secondId`。新建时取平行面中间面或相交面等距角平分面。查询的 `bisect:false` 表示旧文件沿用原点平均规则。 |
| `normal` | 全局 `origin` 和非零 `normal`，各含三个数。 |

以下 `build_part` 例子在过参考点的平面上方 3 mm 处终止 8 × 5 mm 的凸台。初始高度 13 mm，体积 520 mm³。

```json
{"newPart":true,"ops":[
  {"type":"ref_geom","params":{"action":"point","kind":"xyz","origin":[0,0,10]}},
  {"type":"ref_geom","params":{"action":"add_plane","base":"Front","pointIds":["$op1"],"offset":3}},
  {"type":"feature","params":{"kind":"extrude","plane":"front","targetDatumId":"$op2","profile":{"kind":"rect","width":8,"height":5}}}
]}
```

再调用 `ref_geom`，把偏移量改为 4 mm。体积更新为 560 mm³。

```json
{"action":"edit_plane","id":"$rp","kind":"offset","base":"Front","pointIds":["$pt"],"offset":4}
```

单独调用 `ref_geom` 时可传入最新的 `docId` 和 `ifRevision`。批量提交时只在 `build_part` 顶层传这两个字段。过期写入会返回 `revision_conflict`。编辑会先试算引用链，循环依赖、失效参考或下游重建失败时保留原模型。使用参考点关联或新等距中间面的零件需要文档格式 v55。

### 用关联基准轴驱动圆周阵列

在空零件中调用 `build_part`。两个参考点定义一条通过 (20, 0, 0) 的 +Z 轴。8 × 4 × 3 mm 的方块沿这条轴旋转 90° 后，副本中心的 Y 坐标为 −20 mm。两块实体的总体积为 192 mm³。

```json
{"newPart":true,"requireExact":true,"ops":[
  {"type":"ref_geom","params":{"action":"point","kind":"xyz","origin":[20,0,0]}},
  {"type":"ref_geom","params":{"action":"point","kind":"xyz","origin":[20,0,10]}},
  {"type":"ref_geom","params":{"action":"add_axis","kind":"pointPair","name":"轴位","pointIds":["$op1","$op2"]}},
  {"type":"primitive","params":{"kind":"box","plane":"front","width":8,"height":4,"depth":3}},
  {"type":"feature","params":{"kind":"circularPattern","axis":"$op3","sourceFeature":"$op4","count":2,"angle":90,"individualBodies":true}}
]}
```

再向 `ref_geom` 发送下面的完整定义，改为过第一点、与前视面垂直的反向法轴。原轴 ID 和阵列引用保留，副本中心的 Y 坐标变为 +20 mm。

```json
{"action":"edit_axis","id":"$ra","kind":"pointNormal","params":{"plane1":"Front","pointIds":["$pt1"],"flip":true}}
```

- `pointPair` 的原点取第一个参考点，方向指向第二个。交换点序会同时移动原点和改变方向。`pointNormal` 需要一个点和 `plane1`。两种定义都可单独传 `flip` 反向，保存时需要零件格式 v55。
- 要复用现有参考点或以弧线上的测点建轴，用 `pointPair` 指定点 ID。固定坐标用 `twoPoint` 的 `a`、`b` 或 `dir` 的 `origin`、`dir`。两平面交线用 `twoPlane` 的 `plane1` 和 `plane2`。
- 编辑前用 `inspect what="references"` 获取 `id`、`method`、`pointIds`、平面和方向。在已有零件中建议传持久 ID、`docId` 和 `ifRevision`。同一批次可用 `$opN`。重合点、平行面、循环依赖、失效参考及破坏既有配置方程的编辑会被拒绝。参数详见 `inspect what="schema" kind="reference_axis"`。

#### 直接用两个实体顶点建轴

用 `inspect what="edges"` 取得 `startVertexId` 和 `endVertexId`。将下例中的占位值换成两个实际的顶点 ID，它们可来自不同的边。第一点决定原点，`flip` 反转方向。模型已有修改时请传入最新的 `docId` 和 `ifRevision`。

```json
{"action":"add_axis","kind":"vertexPair","params":{"vertexIds":["<起始顶点 ID>","<方向顶点 ID>"],"flip":false}}
```

`ref_geom` 与 `build_part` 共用这一写法。提交后，`inspect what="references"` 返回的轴定义为 `pointPair`，可查看 `pointIds` 和两个来源的 `vertexIds`。两个新建的隐藏参考点与轴作为一次修改提交。若使用 `edit_axis` 和 `vertexPair` 重新定义，轴 ID 不变，两个新点替代原来的引用。原有参考点保留，可继续供其他特征使用。交换已有点的次序时，请直接传 `pointPair` 和原 `pointIds`，这样不会多建点。重复、失效或无法唯一定位的顶点会导致整个操作失败。

顶点 ID 在对应的几何关系保留时可以复用。调整尺寸或阵列方向后，先用 `inspect` 查询当前修订和端点。把驱动轴改为引用自身的阵列副本会形成循环依赖，操作会被拒绝。基准面失效时，引用它的实体分割或曲面剪裁也会报错。可通过 `inspect what="references"` 查看原因，修复上游后再提交。

#### 在阵列副本上复核命名交线

[月牙分度配方](testdata/advanced/crescent-axis.json)用 `build_part` 在新零件中建立分度轴、双向拔模、独立实体阵列和三种配置。它会切换到新零件，请先保存当前修改。要核对带测点的版本，直接打开[月牙分度与可调轴](testdata/advanced/crescent-axis.osd)。存档额外保留了材质、两个沿边定位的参考点和「测点连线」。测点使用重建后的拓扑 ID，不能用静态配方里的操作编号替代。

用 `inspect what="references"` 对照「起始测点」与「相邻测点」。两者的 `edgeTopoId` 都以 `@j+` 结尾，`startVertexId` 指向上端。后者还含 `instance_1`。切换配置时，这些 ID 保持不变，点的坐标随阵列重算。测值见[三组位置与体积](README.md#用倾轴阵列核对拓扑命名)。

向 `workspace` 发送下面的参数，可把当前配置的两个测点一起改为距上端 2 mm。`$pt3` 与 `$pt4` 是该存档中的序号别名。在自己的模型上请先查询引用，再用实际 ID。

```json
{"action":"configure","params":{"action":"set","parameters":{"$pt3.distance":"2","$pt4.distance":"2"}},"requireExact":true}
```

### 用参考几何终止拉伸

在空零件上调用 `build_part`，让第一个凸台到达参考点所在的高度。以下矩形在前视基准面绘制，沿 +Z 拉伸 9 mm，体积为 540 mm³。

```json
{
  "ops": [
    {"type":"ref_geom","params":{"action":"point","kind":"xyz","origin":[2,3,9]}},
    {"type":"feature","params":{"kind":"extrude","plane":"front","profile":{"kind":"rect","width":10,"height":6},"targetDatumId":"$op1"}}
  ]
}
```

`targetDatumId` 可用于 `create_feature` 和 `manage_feature` 的 `update`。可填 `inspect what="references"` 中的 ID、标准基准面名，或文档中的 `$pt1`、`$rp1`、`$cs1`。省略数字时取该类最后一项。批量命令还可用 `$op1` 这一类先前操作的结果。零件中只保存实际 ID。

- 参考点使用 `upToVertex`，位置按拉伸轴投影。基准面和坐标系的 XY 平面默认使用 `upToSurface`。两种情况都可省略 `endCondition`。
- 平面也支持 `offsetFromSurface`。以毫米为单位填写 `depth`，沿目标面法向计算偏移。正值在目标面前停止，负值越过目标面。仅支持单向凸台或切除，同次选择只能指定一个终止目标。
- `inspect what="features"` 返回 `targetDatumId` 和实际终止方式。可解析时还有 `targetPoint` 或未偏移的 `targetPlane`，以及含偏移的 `stopDepth`。修改、撤销、重开和回退时按特征顺序重新计算，来源丢失时停止重建该特征。

### 参考点与边线方向

查看 `inspect what="schema" kind="edge_point"` 获取参考点参数。比例 0、1 对应端点，其他比例按长度计算。直边在两端可命名时保留起点，圆弧和斜截椭圆弧要求两端均可命名。旧文件的直边中点可省略 `startVertexId`。改成非对称内部比例时，若能确认方向和两个端点，则记录起点。两侧壁的交线若是有符号且两端可命名的直线或解析椭圆弧，可按长度定位。未经解析验证的折线分支仅接受可命名的端点。用 `inspect what="references"` 核对 `vertexId` 或 `startVertexId`。丢失起点时可从原边的两个端点中重选，用 `manage_feature action="repair"` 单独修复，保留原比例或距离。

`resolution.status` 可为 `unchanged`、`remapped`、`support_split`、`merged` 或 `support_missing`。一对一替换时可读 `newTopoId`。分裂后仅剩一个子项，或在连续两次重建中确认分裂子面合回原平面时，都需要人工核对 `candidates`，候选过多时另给 `candidateCount`。保留旧显示或超过 65536 条名称变化时标记 `retained` 或 `historyLimited`，不提供解析结果。`basis=featureHistory` 来自成功重建步骤的实体面名称，不记录单纯的形状变化、开放片体或内核的全部历史。

```json
{"what":"select","kind":"face","params":{"parentTopoId":"f4:cap_top","splitBy":"f7","area":{"min":740},"mode":"one"}}
```

返回面积约 754.768 mm² 的内圆面。可把其 `topoId` 用作 `create_feature.faceTopoId`，或传给 `inspect what=measure`。另一侧环面的面积约 643.241 mm²。`parentTopoId` 只匹配直接父面，多次分裂用历史追踪。`inspect what=references kind=repair` 仍按使用者之前的历史取候选，优先列出匹配原面的直接子面。必须显式确认替换目标。修改文档时用 `docId/ifRevision` 防止错用旧快照。

`inspect` 的 `what=references` 可按 `id`、`limit` 过滤并查看失效原因。`references`、`measure`、`mass` 和三维零件 `export` 允许传 `frameId` 指定输出坐标系，直接输入的点仍为全局坐标。距离查询只返回一对最近点 `closest`。平面取无限延伸的支撑平面，圆弧对仅支持法线平行的情况。以下 `inspect` 示例使用[装夹样件](testdata/r3/fixture-frame.osd)的 ID，最短距离为 20 mm。

```json
{"what":"measure","frameId":"cs19","refs":[{"kind":"refPoint","id":"pt17"},{"edgeTopoId":"edge:f16:cap_top|f16:side:0:1:0#0"}]}
```

#### 圆环体与解析面测量

`create_primitive` 或 `build_part` 的 `type="primitive"` 支持 `torus`。`majorRadius` 为圆环中心到管截面中心的距离，必须大于管半径 `radius`。可用 `diameter` 给出管径。空间定位使用 `worldCenter` 和 `normal`（默认 +Y），也可沿指定草图平面的法向旋转。

```json
{"kind":"torus","worldCenter":[1,2,3],"normal":[1,2,2],"majorRadius":18,"radius":2,"requireExact":true}
```

用 `inspect` 选取圆环面，再将返回的 `topoId` 传给测量。以下每行分别调用一次。

```jsonl
{"what":"select","kind":"face","params":{"geometry":"torus","majorRadius":18,"radius":2,"mode":"one"}}
{"what":"measure","refs":[{"faceTopoId":"<topoId>"}]}
{"what":"measure","refs":[{"faceTopoId":"<topoId>","mode":"center"},{"point":[1,2,0]}]}
```

- 单面测量、面列表和筛选结果的 `areaBasis="occt"` 表示按真实裁剪边界积分，单位 mm²。`mesh` 表示三角面面积之和。圆环面可取 `center` 或 `axis`，球面可取 `center`。上例的中心距离为 3 mm。
- 圆锥面支持 `mode="apex"` 提取锥顶。`halfAngleDeg` 为有符号半角，沿轴向前进 z 后半径为 `radius − z × tan(半角)`。筛选时 `params.coneAngleDeg` 用无符号的完整夹角。
- 旋转轮廓的外环允许以直线沿旋转轴闭合。精确重建检查线段、圆弧、椭圆与三次样条的极值，内孔不能触轴。

#### 按实际边界量取距离

`inspect` 使用 `what="measure"` 和 `params.requireExact=true`。也可在面或边引用中使用 `mode="trimmed"`。输入 `bodyIndex` 自动启用此方式。可带 `docId`、`ifRevision` 防止引用过期，计算期间编辑或切换文档会废弃结果。

- 单选面返回 `area` 和 `perimeter`，包含内孔边，不计周期接缝。单选边返回 `length`，可识别弧段和样条。单选实体返回 `area` 与 `volume`。
- 两个引用可组合零件面、边、实体、点坐标、命名顶点、参考点或中心、锥顶。`distance` 和 `closest` 是实际边界的最短距离及一对最近点，保留 OCCT 返回的数值精度。实体视作包含内部的闭集，相交或内含时距离为零。需判断重叠体积时使用装配干涉检查。
- `basis="occt"` 的测量需要当前版本的 OCCT 组件和可验证的引用。公共边必须能通过相邻面唯一确定。来自同一圆环的两段半圆柱，只有验证支撑、连通性和外部边界后才合计。无唯一对应时返回错误。无限轴、延长线和无限平面沿用普通 `geometry` 或 `axis`，请省略精确边界选项。

在空白零件上把[圆环槽与密封圈](testdata/advanced/ring-clearance.json)传给 `build_part`。该样件有一个 R2.5 的半圆截面环槽和独立的 R2 圆环，两者主半径均为 18 mm，设计间隙为 0.5 mm。接着分别调用 `inspect`。

```jsonl
{"what":"measure","refs":[{"bodyIndex":0},{"bodyIndex":1}]}
{"what":"select","kind":"face","params":{"geometry":"torus","majorRadius":18}}
{"what":"measure","params":{"requireExact":true},"refs":[{"faceTopoId":"f7:rev:0:0:0"},{"faceTopoId":"f10:rev:0:0:0"}]}
```

面 ID 为新建样件的示例。实际使用时以 `select` 结果为准。装配中在各引用内增加 `componentId`，取已求解的实际实例路径。零件坐标系可用 `frameId` 指定，输入坐标仍按世界坐标，返回的最近点和分量使用所选坐标系。

#### 轴线与实例测量

`inspect.what=measure` 接受一或两个 `refs`。每项的 `mode` 默认为 `geometry`。圆或圆弧的 `center` 表示圆心，`axis` 表示过圆心的法轴。圆柱、圆锥和圆环面可选 `axis` 量轴线，直边可选 `axis` 量延长线。平面及轴线无限延伸，边线按实际有限段取最近点。轴与平面的夹角以平面为准，轴与直线、另一轴或平面的夹角范围均为 0–90°。

测量命名顶点时，`refs` 中使用 `{"kind":"vertex","id":"<endVertexId>"}`。单选的 `basis="topology"` 表示通过当前支撑面和端点求得，`center` 是报告坐标系中的顶点坐标。装配中还须指定完整的 `componentId`。可与椭圆弧配对求距离（`basis="analytic"`），也可与实际裁剪面或边配对做 OCCT 测量。名称失效时返回错误，请勿同时传 `point`。

对 `inspect what=edges` 中由模型确认的 `ellipse` 和 `ellipseArc`，`geometry` 单选返回实际周长或弧长。`center` 返回椭圆中心，`axis` 返回通过该中心且垂直于截面的直线。斜截圆锥时，这条直线通常与圆锥轴线不同。单选轴线时 `center` 为轴上一点，`direction` 为单位方向。

椭圆截线可与点、有限直线段、支撑平面或轴线配对。输出 `basis=analytic`，`closest` 中的最近点按输入顺序给出。有限弧仅使用有效角度范围和两个端点。例如，先从边列表中复制截线的 `topoId`，再测量到给定点的最短距离。

```json
{"what":"measure","refs":[{"edgeTopoId":"<椭圆截线 topoId>"},{"point":[7.537,1.23,9.11]}]}
```

测量两条曲线之间的距离，或需要把平面限制在面边界内时，使用 `requireExact=true` 请求 OCCT 实际边界。两条相邻面的公共边须能唯一匹配。只有端点和曲线类型的引用无法还原椭圆截线。

装配中先调用 `assembly.inspect` 查到具体零件的完整实例路径与局部拓扑。将完整路径作为 `componentId`，与配合用的父组 ID 和 `subPath` 分开。带 `componentId` 的点为零件局部坐标，面与边需指定 `faceTopoId` 或 `edgeTopoId`。不带实例路径的显式点为装配坐标。返回的 `closest` 按输入顺序排列，始终使用未爆炸的装配位置。装配不接受零件 `frameId`，不接受隐藏、压缩或失效的零件。

打开[双工位样件](testdata/r5/rigid-guide.osa) 后调用下列 `inspect` 参数，预期 `kind=axis-axis`、`distance=105`、`angle=0`。

```json
{"what":"measure","refs":[{"componentId":"c3/c2","mode":"axis","faceTopoId":"f3:side:0:0:0"},{"componentId":"pat6:c3:1:0/c2","mode":"axis","faceTopoId":"f3:side:0:0:0"}]}
```

#### 视口与引用诊断

- `inspect {"what":"runtime"}` 返回平台、架构、OCCT 组件可用状态和视口状态。原生三维视口完成一帧后返回 `viewport:"webgl2"` 与缓冲区像素宽高。工程图显示 `viewport:"svg"` 与画布的 CSS 尺寸。`docType`、`docId` 与 `revision` 标识已显示的内容，`boot` 与 `visible` 表示前端启动阶段和页面可见状态。零件返回树节点数量 `features`、活动可见曲面数 `visibleSurfaces` 和视口中已提交的参考点、坐标系标记数量 `datumPoints`、`datumFrames`，装配体返回树中的 `components`、`mates` 和视口里可见的子装配零件数 `assemblyLeaves`，工程图返回 `views`、`dimensions` 和已提交标注框数 `controls`。不含标签内容或隐藏画布的统计。无窗口为 `headless`，等待就绪可能返回 `loading` 或 `pending`，图形上下文中断为 `lost`。
- `inspect` 的 `faces`、`edges` 可带 `problem`（`ambiguous`、`missing`、`split`）。只选无错误的标识。实体细节特征不会将失效的边面 ID 转为近邻坐标搜索。创建、参数编辑和批处理对新出现的下游特征错误拒绝提交。

#### 按几何条件选面和边

`inspect` 的 `what=select` 在同一修订的已完成零件上查找对象，返回可传给后续命令的 `topoId`。查询不改变屏幕选择。下面先在有两个同半径通孔的零件上找穿过指定点的孔轴，再查孔口边。第二次调用要换成第一步读到的真实标识和修订号。

```json
{"what":"select","kind":"face","params":{"geometry":"cylinder","axis":[0,0,1],"axisPoint":[10,0,0],"radius":3,"mode":"one"}}
```

```json
{"what":"select","kind":"edge","params":{"docId":"doc1","ifRevision":4,"adjacentTo":["hole-wall-id"],"geometry":"circular","furthest":[0,0,1],"mode":"one"}}
```

- `mode=one` 仅在唯一且标识可用时返回顶层 `topoId`。找不到、歧义或引用失效分别返回 `no_match`、`ambiguous_selection`、`unstable_reference`，用 `detail.matches` 细化条件。默认 `mode=all`，按 `start` 和 `limit` 分页，每页默认 8、最多 24 个。原样重放 `nextInspect`，修改文档后重新查询。
- 每个条件都须满足。可按 `featureId`、从零计数的 `bodyIndex`、`center`（面参考点、圆心、椭圆中心或两端中点）与 `adjacentTo` 限定。相邻面须逐一共边，边须属于列出的每个面。共点不计。面支持 `plane/cylinder/cone/sphere/torus/general`、`area` 和平面的有向 `normal`。边支持 `line/circle/arc/circular/ellipse/ellipseArc/polyline`、`length`、`convex`、`cylinderRoot`，其中 `circular` 合并圆和圆弧。
- `radius`、`length`、`area` 支持数值或含端点区间（如 `{"min":18,"max":19}`，任一界可省）。`axis` 不区分正负，`axisPoint` 检查点到轴线的距离。`furthest` 按指定方向找最远对象，同一高度优先选朝外平面或整体处在该高度的边。默认 `tolerance=0.000001`（mm，面积用 mm²）和 `angleTolerance=0.5` 度。
- `source=previewTopology` 使用建模面的解析属性与预览拓扑。圆柱与垂直平面的交圆可保留设计半径。面积见 `areaBasis`。极值及缺少解析来源的曲线仍可能近似，最终交付要检查精确结果。返回的向量仅描述参考点、方向和轴。

#### 精确 STEP 和 IGES 导出

`export` 的 `step-exact`（零件或装配）与 `iges`（零件）默认执行完整回读，成功返回 `readbackVerified:true`、`exact.model` 和 `exact.readback`。若只需快速写出，单次请求可传 `params.skipReadback:true`。`workspace` 的 `settings` 返回的 `verifyExactExport` 仅表示桌面导出窗口的偏好，默认关闭，独立于 MCP 请求。

```json
{"format":"step-exact","path":"/models/slide.step","params":{"docId":"a1","ifRevision":8,"skipReadback":true}}
```

快速写出保留源几何、装配引用、文件长度和结束记录检查。成功返回 `readbackVerified:false`、`bytes` 和 `exact.kernel`，并按需附带选择范围、坐标系或装配计数。省略 `exact.model`、`exact.readback` 和质量属性。此时未检查输出几何与原模型是否一致。旧版 OCCT 工作进程不支持快速写出时会报错，可更新组件或省略 `skipReadback`。展开毛坯、SOLIDWORKS 和其他格式不接受 `skipReadback:true`。

精确模型导出会把请求上下文传给转换、回读和最终写入检查。零件 STEP、IGES 和装配 STEP 导出每次调用 OCCT 进程的时限为 6 分钟，调用方更短的请求期限仍生效。在「导出精确模型」窗口取消，或在服务端收到请求上下文取消信号时，尚未替换的目标保持原样。已完成的替换不可撤回。`workspace` 的 `cancel_rebuild` 只用于重建。

#### 导出 SOLIDWORKS 文件（实验性）

对活动文档调用 `export`，传入匹配的格式和绝对路径。先用 `inspect` 获取当前 `docId` 与 `revision`，替换示例值。导出不递增修订号，可能替换已有目标文件。

```json
{"format":"sldasm","path":"/models/slide.sldasm","docId":"a1","ifRevision":8}
```

| 文档 | `format` | 回读范围 |
| --- | --- | --- |
| 零件 | `sldprt` | 当前配置的实体和独立曲面，回读检查实体数、独立曲面面数、体积及面积。单个闭合实体可做双向差集，多实体或混合件可比较重心和惯量。离线写入整件统一的材料及密度，不保留逐实体材料 |
| 装配体 | `sldasm` | 未压缩组件当前显示位置的固定副本，检查定义数、实例数、子装配数、位置和几何。每个组件至少要有一个实体，可带独立片体。另查总质量、各层隐藏及 openSolid 的排除明细表状态 |
| 工程图 | `slddrw` | 全部图纸，先用 `validate_drawing` 检查图纸。写出纸面线条、文字和图片，回读为非关联预览或静态矢量图元 |

三平台由 openSolid 离线写入，不启动 SOLIDWORKS，不需要 COM、VBScript 或用户模板。工作区摘要中的 `offlineSolidWorksExport` 列出当前可用的格式。工程图支持本地写入，零件和装配还需随包的 OCCT 与 SLDPRT 组件。

成功导出和成对保存会返回 `writer: "openSolid-offline"`、`experimental: true`、`scope` 和 `readbackVerified: true`。三维导出另有 `exact.model` 和 `exact.readback`。工作区状态 `solidWorksGeometryReadback:true` 表示可以复核工程随附的解析几何。使用 `export` 导出 SLDPRT、SLDASM 时，若有从工程重新打开、通过 B-Rep 及重新编码记录逐字节对照并实际采用的定义，`revalidatedDefinitions` 返回其数量。多个实例共享一个定义时只计一次。工作区状态 `solidWorksSheetBodies:true` 表示可写独立曲面。`solidWorksMixedAssembly:true` 表示装配零件可以同时包含实体和独立片体。这类装配的 `scope` 为 `fixed instances with separate sheet bodies`，面数和面积按未压缩的零件实例累计。零件的 `scope` 分为 `saved solids`、`sheet bodies`、`saved solids and sheet bodies`。用 `exact.model.surfaceFaces` 和 `surfaceArea` 核对独立曲面面数及面积（mm²）。回读由 openSolid 在替换目标文件前完成，结果不代表收件方已验证文件。特征历史、配合和制图关联不会随交换文件恢复。详细限制见[导出指南](GUIDE.md#实验性导出-solidworks-文件)。

当 `workspace.status` 的 `solidWorksExplodedView` 为真时，打开原件的报告可带 `explodedView`、`explodedActive` 和 `explodedComponents`。数量为零或省略表示没有可核实的平移步骤。用 `assembly` 的 `inspect` 查阅 `explodeViewId`、`explodeName`、`explodeStepCount` 和 `explodeFactor`。顶层组件的 `pos` 始终是装配位置，展开时另有 `displayPos`，单位均为 mm。

要交付收拢的装配体，先对 `assembly` 传入 `{"action":"explode","params":{"explodeFactor":0}}`。设为 1 可完全展开。导出 `sldasm` 时结果中的 `explodeFactor` 表示写出的显示状态，交换副本不含可收拢的步骤。保存为 `.osa` 可保留步骤和当前比例。质量评估、干涉检查和精确 STEP 继续使用未爆炸的坐标。

需要可编辑副本时，改用 `workspace` 显式保存。这个操作递增修订号，返回 `path`、`editablePath` 和 `experimental:true`。在该标签内再次调用 `save` 时可省略 `path`，沿用已选的两个目标。文档引用、自动恢复和备份使用 `editablePath`。`workspace` 的 `settings` 返回 `defaultSolidWorks`，默认 `false`。该偏好只影响桌面保存面板，MCP 首次保存须明确给出路径。

```json
{"action":"save","path":"/models/slide.sldasm","docId":"a1","ifRevision":8}
```

#### 读取 SLDDRW 缓存图纸

用 `workspace` 查看源文件可提供的图纸、分辨率、模型和配置，无须加载模型。清单按 `offset` 和 `limit` 翻页。模型名最多显示 64 个，每页图纸最多列 32 张视图。

```json
{"action":"open","path":"/models/layout.SLDDRW","params":{"reportOnly":true}}
```

省略 `reportOnly` 即创建独立的工程图标签。`sheetCount` 是源页数，`cachedSheets` 是有预览或可用矢量图元的页数。`vectorSheets` 统计整页矢量及线稿，`formatSheets` 单独统计仅有矢量图框或表格的页。报告中的 `sheets[].vectorCount` 和 `textCount` 分别为图元总数及其中的文字数量。

报告的 `sheets[].preview` 记录选用的缓存来源，`pixelWidth` 和 `pixelHeight` 为实际像素尺寸。若文档级位图的纸面和图案与活动页缩略图匹配，导入器可改用分辨率更高的版本。此时来源为 `Preview`。其他页仍使用各自的缓存。

调用 `drawing` 的 `inspect` 查看活动页的 `background`。`reportOnly` 的 `sheets[].reviewLayout` 为真表示该页含 openSolid 已排版的审阅底图。活动页的 `background.reviewLayout` 仅在沿用该排版时为真。切换到其他纸张尺寸或方向会重新适配，并省略该字段。提供图片时，同样返回 `pixelWidth` 和 `pixelHeight`。`preview` 表示有可用图片，`mode` 是当前显示方式。`vectorScope` 为 `sheet` 时有静态整页，为 `linework` 时仅有线稿，不含着色或位图，为 `format` 时仅有图框和表格图元，不含模型视图。后两种默认优先显示预览。接口不传输图片或原始图元。

`reportOnly` 的 `sheets[].staticItemCount` 和 `drawing inspect` 的 `background.staticItemCount` 表示能核对的原图明细行数。只识别单个 `Item #`、`Name` 两列表格，逐项检查连续编号和完整单元格。用 `drawing` 读取 `staticItems.rows` 中的 `item` 和 `name`，`start` 从 0 开始，默认 12 行，最多 64 行。结果含 `total`、`truncated` 和 `associative:false`。没有可识别清单时省略这些字段。

```json
{"action":"inspect","params":{"includeAnnotations":true,"start":0,"limit":12}}
```

原图明细不提供组件标识、数量或质量，不参与自动序号与 BOM 刷新。只有静态清单而没有关联 BOM 时，`validate_drawing` 加 `requireBom:true` 会报告 `bom_missing`。

使用当前图纸的 `docId` 与修订号，通过 `drawing` 切换底图。可用值为 `vector` 或 `preview`，切换会递增修订号并可撤销。未提供对应底图时请求会失败。

```json
{"action":"update_sheet","docId":"d1","ifRevision":3,"params":{"backgroundMode":"vector"}}
```

底图没有尺寸或模型关联，不可据此量测。另存 `.osdrw` 会保留可用图层及当前选择，`pdf`、`pdf-all` 和 `svg` 导出使用各页当前选择。不能从静态底图创建加工用 DXF。

#### 查找参考引用

导入后或重新打开 `.osa`、`.osdrw` 时，可用 `workspace` 按实例或工程视图查看当前文档记录的来源。

```json
{"action":"references","params":{"offset":0,"limit":24}}
```

用 `{"action":"references","params":{"reportOnly":true}}` 只取总数和内嵌几何用量，返回空的 `rows`，此时不能传非零分页参数。工作区状态的 `referenceArchiveSizes` 表示支持统计。存在导入归档时，`archiveBytes` 按实际共享的几何和显示缓存计一次，`referencedBytes` 按每个列出的引用重复计入。分页不改变两个计数。遇到 `truncated=true` 时只包含截止到截断处的引用。两项都是内嵌数据字节数，不能直接推算进程内存、文件大小或导入预算。

支持 `docId` 和 `ifRevision` 核对活动文档。每页最多 64 行。`rows` 包括层级 `depth`、使用位置 `use`、文件名或内嵌名称 `file`、引用配置及状态。原文件名与找到的文件名不同时，`original` 给出旧名。`folder` 仅显示已知的外部链接或打开的文档位置，不会把 SOLIDWORKS 源路径当作可访问文件。`linked` 表示记录了链接，未检查文件是否存在。`static` 是静态视图记录，`mesh` 和 `inferred` 分别表示显示网格和推断件。`renamed`、`virtual` 和 `imported` 记录原始来源。已保存的来源不会因修改内嵌实例而变为实时链接。

`count` 为清单行数，含重复实例。`more` 表示仍有下一页。若 `truncated` 为真，清单超过深度或数量上限，不能用于判断全部引用齐备。此查询不启动几何转换器，也不扫描文件夹。

#### 离线打开 SLDASM

返回的 `flexiblePlacements` 表示从柔性子装配中按实例恢复保存位置的零件数量，零值省略。仅使用与父级位置吻合、没有过期且记录完整的组。普通导入后实例位置固定，导出保留当前姿态。

调用 `workspace` 预查最近保存的配置、实例名称、全局姿态和缺件。`world.pos` 的单位为 mm，`world.rot` 是单位四元数。报告模式不创建文档，也不转换几何。`available` 表示找到候选文件或虚拟组件，仍须导入验证。

```json
{"action":"open","path":"/models/Machine.SLDASM","params":{"reportOnly":true,"searchRoots":["/models/parts"],"offset":0,"limit":24}}
```

`workspace(action="status")` 的 `solidWorksRenamedParts` 表示是否具备本地读取和导入改名零件的能力。可用 `searchRoots` 指定最多 8 个绝对目录。仅在按名称找不到零件时，检查这些目录顶层的 SLDPRT 文件，要求创建标识、修改标记、原名、配置编号和名称匹配且具有已保存的分区。多个候选会报缺件。可检查的文件最多 256 个、合计 256 MiB，不递归搜索改名文件。

`renamedInstances` 统计按上述规则匹配的实例，零值省略。每个实例保留原始 `source.file`，另以 `source.resolvedFile` 给出实际文件名。两者都只含文件名。下例在报告中只列改名项，仍可通过 `missingFileNames` 查看整机缺件数量。

```json
{"action":"open","path":"/models/Machine.SLDASM","params":{"searchRoots":["/models/parts"],"reportOnly":true,"onlyRenamed":true}}
```

可用 `onlyIssues:true` 过滤引用问题，与 `onlyRenamed:true` 互斥。`offset` 从零开始，`limit` 最多 64，根据 `matching`、`more` 翻页。选中 `configurations` 中的 `id` 后按编号打开，也可用 `configuration` 指定名称。

```json
{"action":"open","path":"/models/Machine.SLDASM","params":{"configurationId":"0","searchRoots":["/models/parts"]}}
```

默认在活动引用缺失或不能转换时保持工作区不变。需要查看局部几何时显式传 `allowPartial:true`。检查 `import.missing`、`unsupported`、`needsUpdate`、`assemblyFeatures`、`flexible` 和 `renamedInstances`。导入结果的 `instances` 最多列出 12 条，优先列失败记录，其次列改名项。`assembly(action="inspect")` 返回来源和压缩状态。`assembly(action="mass",params={"requireExact":true})` 只统计已还原的有效零件。普通导入固定实例，不创建配合。使用 `workspace(action="save")` 另存到新的 `.osa` 路径。

`reportOnly` 报告中的 `missing` 按实例计数，`missingFileNames` 按不区分大小写的非空文件名去重。`cachedInstances` 是有匹配显示缓存和有效位置的未压缩零件实例数，包含隐藏件，零值省略。这些计数不受分页影响。报告不返回网格。

检测到可用缓存时，预查报告的 `cacheSource` 或导入结果的 `import.cacheSource` 给出来源。`displayLists` 表示内联显示列表，`faceTessellations` 表示布局 16000、17000、18000 的分离面缓存。后者限单层刚性装配的最近保存配置，须通过 v2 目录、按序引用的数据流及每个流内的槽位、创建及修改标记、实例变换、配置、面标识和共享引用校验。不读取过期流补缺。`cachedInstances` 计数可以包含有完整源零件的实例。

`workspace(action="open",path="/path/to/machine.SLDASM",params={"useCachedMeshes":true})` 启用与桌面版常规打开相同的恢复流程。优先加载引用的零件，再按完整实例路径匹配保存的几何。同一模型与配置只有一个可信的几何定义时才复用省略的记录。装配加工的内嵌分区须与整个零件唯一匹配。有 OCCT 时自动尝试推断旋转、拉伸、切除和扫描特征，剩余可用网格保留原位置。另加 `skipInference:true` 仅跳过特征拟合，仍可匹配内嵌实体。该选项要求启用 `useCachedMeshes` 且不能用于 `reportOnly`。未补齐的实例仍需 `allowPartial:true` 才可压缩导入。

| `import` 字段 | 实例来源 | `assembly inspect` 标记 |
| --- | --- | --- |
| `loadedInstances` | 成功读取的源零件 | 源文件及配置 |
| `machinedInstances` | `loadedInstances` 中通过双向差集验证、已保留装配切除的实例 | `solidWorks.bodyPartition` |
| `unverifiedCuts` | 检测到绑定分区但未能确认切除的记录，保留原零件 | 需另行核对 |
| `partitionInstances` | 缺少源零件时与整个实例匹配的内嵌实体 | `solidWorks.bodyPartition` |
| `inferredInstances` | 通过 OCCT 核对的推断件 | `solidWorks.inferred` |
| `pairedTurnInstances` | 分别重建两个同轴旋转实体的实例数 | 逐实例的 `solidWorks.turnedBodies` 为 2 |
| `fittedBearingInstances` | 通过拟合重建为单实体的轴承实例数 | `solidWorks.bearingBalls` 记录滚珠数量 |
| `cylinderOverlays` | 推断件中分离出重复圆柱显示面的实例数 | `solidWorks.cylinderOverlay` |
| `meshInstances` | 仅有缓存网格 | `solidWorks.meshOnly` |

`inferredInstances`、`fittedBearingInstances`、`cylinderOverlays` 和 `meshInstances` 为零时省略。`missing`、`unsupported` 记录原始引用问题，可能包含已恢复实例。存在活动网格时不能导出整机精确 STEP。精确特征数按实例累计，一个零件可能有多个特征，导入的实体基体本身没有原始特征历史。

`import.mixedInstances` 统计 `loadedInstances` 中同时含独立曲面和实体的实例，零值省略。`loadedDefinitions` 按已使用的源零件配置去重。`cachedDefinitions` 是复用工作区几何的源定义数，与显示缓存的 `cachedInstances` 分开统计。装配切除计数不再计入缺件恢复总数。空子装配保留 `solidWorks.emptyAssembly` 标记和位姿，不计作零件。装配显示和质量只计实体。活动独立曲面随 `sldasm` 导出，仍会阻止整机精确 STEP 导出。用 `assembly(action="inspect")` 的 `components[].importedSurfaceFaces` 或子装配的 `leaves[].importedSurfaceFaces` 定位零件。`open_part` 返回相同的源曲面数，可在零件标签中单独导出精确 STEP。

使用 `assembly(action="inspect",componentId="c3")` 获取子装配的 `leaves[].id`，再调用 `assembly(action="open_part",docId="a1",revision=5,componentId="c3/c2")`。用当前装配的文档标识、修订号和实际零件路径替换示例值。返回活动零件的 `docId`、`revision`、`features`、`sketches` 和 `exactReady`。编辑会同步到这一实例。切回装配并重新读取修订号，再另存 `.osa`。适用于自包含的 SOLIDWORKS 装配中的活动内嵌零件。

工作区状态的 `solidWorksTurnPair` 表示可以尝试重建同一零件中的两个同轴旋转体。启用 `useCachedMeshes` 时，若有两个独立闭壳且原件缺失，程序检查各自的几何和双向差集。导入报告或 `assembly(action="infer_features")` 返回的 `pairedTurnInstances` 已计入 `inferredInstances`。每个这样的实例只占明细表中一个零件的用量。核对尺寸时，可用 `assembly(action="open_part")` 检查两个独立的旋转特征。

工作区能力 `solidWorksBearingFit` 表示具备单排球轴承简化件拟合能力。`fittedBearingInstances` 属于 `inferredInstances`。含此类零件时 `assembly(action="infer_features")` 还会返回 `bearingGeometry:"singleSolid"`。内圈、外圈和球构成一个静态实体，不能据此获得滚动配合或独立运动。请对照图纸核查尺寸。

工作区能力 `solidWorksCylinderOverlay` 表示支持识别重复的圆柱显示面。仅处理同轴、等径、同范围且朝外的完整显示面，保留的一层须与其余面闭合。导入报告和 `assembly(action="infer_features")` 的 `cylinderOverlays` 是 `inferredInstances` 的子集。它不表示创建了螺纹。

对于已有的独立刚性装配，`assembly(action="infer_features",docId="...",revision=...)` 在新标签页创建副本，默认保留全部组件。`params={"inferredOnly":true}` 仅保留之前和本次重建的活动推断件及其已编辑参数，包括以单一实体保存的拟合轴承，排除直接读取的原始实体和剩余网格。返回新文档的 `docId`、`revision`、`inferredInstances`、`exactCount`、`meshOnlyCount` 和 `exactReady`。显示缓存无法恢复原始特征历史、约束和配合，推断尺寸须核对。详见[识别范围与验证条件](GUIDE.md#从缓存网格推断特征)。

若预查报告中有 `mateRecords`，可在完整导入时请求重建。`indexedMateKinds` 仅统计类型已确认的记录，合计可小于 `mateRecords`，几何是否能匹配须看重建结果。`recoverMates` 不能和 `reportOnly`、`useCachedMeshes` 或 `allowPartial` 同用。

```json
{"action":"open","path":"/models/Machine.SLDASM","params":{"recoverMates":true,"searchRoots":["/models/parts"]}}
```

比较顶层 `recoveredMateCount` 与 `import.mateRecords`。`import.recoveredMates` 最多列出 12 组源编号 `sourceId`、当前配合 `id` 与 `kind`。其余配合可通过 `assembly` 检查。`fixed:true` 表示所有实例仍固定。需要修改距离并重新求解时，先将相应实例设为浮动。保留最新 `docId` 和 `ifRevision`。

布局 16000 会核对圆柱引用的类别和两份位姿下的轴上点、方向、半径。若解析面不唯一，可通过当前分离缓存中唯一对应的面标识、法向、面积和双向表面覆盖来区分候选，最终引用仍来自配套零件的解析几何。单一配置的独立配合清单核对通过后，可识别 `indexedMateKinds.width`。仅重建四平面居中形式。`assembly(action="inspect",limit=32)` 的 `mates[].widthFaces` 按 `[[A,C],[B,D]]` 列出 `compA` 和 `compB` 各自的两个面 ID。同类配合按完整面组去重，反向选取也只保留第一条。

配齐源零件并使用 `recoverMates:true` 时，公开发动机样件的 `recoveredMateCount` 为 26，其中 8 条为 `width`。水泵恢复 5 条配合。仅提供装配文件时，用 `useCachedMeshes:true` 可分别得到发动机的 5 个推断件与 10 个网格、水泵的 7 个推断件与 7 个网格。无法据此恢复配合或导出整机精确 STEP。可通过 `assembly(action="infer_features",params={"inferredOnly":true})` 在新副本导出推断件，两个样件的副本均通过回读。

每条配合须引用两个活动的顶层单实体零件，且均不含独立曲面。布局 14000、15000、16000 和 19000 尝试恢复同心、平面重合、距离、平行和垂直配合。平行和垂直配合只约束方向。布局 14000、16000 可用配置记录与创建时间核对装配旧名。布局 17000 仅恢复类型记录、双份圆柱支撑和保存姿态均能核对的同心配合，跳过 `InPlace` 约束组。纵槽分割的多片圆柱壁须共用两端平面且边界完整。压缩实例、支撑歧义和无法核对的记录会跳过。装配含加工、柔性、过期记录或缺件，或配合全部无法验证时，重建失败，当前文档保持不变。未恢复原始自由度锁定状态。可用 `inspect` 查询 `{"what":"schema","kind":"sldasm"}`。

#### 查看 SLDPRT 配置并按编号打开

先调用 `workspace` 读取目录，无须启动转换器，也不会改变当前文档。

```json
{"action":"open","path":"/path/to/part.SLDPRT","params":{"reportOnly":true}}
```

在 `configurations` 里选取 `partition=true` 的记录，用它的 `id` 字符串再次调用 `workspace`。可同时指定 `sketchMode`。未指定编号时仍由本地读取器判断保存时的配置。目录里有分区仅表明文件中有该记录，几何仍须经 OCCT 复核。

`configurations[].materialDensity` 只在源配置、材料库、材料全名、编号与密度记录能唯一核对时返回，单位 kg/m³。打开后 `imported.parasolid` 或 `reconstruction.parasolid` 保留该来源。源密度缺失时按目录 ID、完整名称或已登记牌号匹配，例如 `AISI 304`、`1060-H18`、`1060 Alloy` 和 `Aluminum Bronze`。未知牌号不会按相似文字推断密度。

```json
{"action":"open","path":"/path/to/part.SLDPRT","params":{"configurationId":"0","sketchMode":"auto"}}
```

#### 从 SLDPRT 重建可编辑特征

使用 `workspace` 的显式模式。普通打开保留文件里存储的实体和可识别的独立草图。布局 17000 中指定轮廓的草图可独立编辑，无法验证所选区域时拒绝重建该特征。重建模式需要本地读取器与 OCCT，不调用 Windows SOLIDWORKS。

```json
{"action":"open","path":"/path/to/part.SLDPRT","params":{"sketchMode":"rebuild"}}
```

1. 打开成功时得到新的未保存零件、`requireExact:true`、`featureCount`、`reconstruction` 和三条可直接传给 `inspect` 的查询。重建使用真实的 openSolid 特征，编辑草图可改变实体。此时没有只读的 `imported` 基体。
2. `inspectSketches` 列出 `sourceId`、`detached:false` 和使用该轮廓的 `featureId`。`inspectFeatures` 分页返回 `reconstructedFrom`，含源 ID、源草图 ID、当时采用的 `rule`，以及从面支撑推断时的 `faceSupport:true`。`nextInspect` 直接检查当前精确结果。调用前后保留 `docId` 和 `ifRevision`。
3. `reconstruction` 是导入时的记录，`parasolid` 包含拟合和草图统计，`comparisonAtImport` 表示当时通过双向差集、体积和面积检验。源实体与重建实体的面数可以不同。`inferred:true` 提醒调用端核对终止条件、方向和特征关联。历史记录不会证明修改后的零件仍匹配。需要复核时另开源文件为 `auto` 或 `require`，切回候选后按下节比较。
4. 若 `parasolid.sketchStatus="defeatured"`，源文件明确标记历史已移除。`require` 会拒绝缺少原草图的文件。`rebuild` 可按解析面推断回转截面、与圆锥相切的球头及一个可选的径向通孔，仍须通过上述精确比较。成功时 `reconstruction.derivedFromGeometry=true`，`reconstructedFrom.rule` 为 `inferredRevolve` 或 `inferredCrossHole`。这两步可以共用同一简化实体的 `sourceId`，没有原始 `sketchSourceId`。新生成的轴向长度和球头半径可编辑。
5. 支持范围和容量见[桌面版说明](GUIDE.md#freecadsolidworks-与-autodesk-fusion-零件交换)。不支持或不匹配时返回错误，保留原工作区。需要保留源实体时显式重试 `auto`，不要将独立草图标为可驱动源实体。

非对称双向拉伸和部分旋转的 `reconstructedFrom.rule` 分别为 `twoDir` 和 `partialRevolve`。`reconstruction.directionVerifiedSteps` 记录通过方向试算的步骤数，没有时省略。每份历史最多允许一项需要试算的特征，正反方向均匹配或均不匹配时拒绝重建。`inspect what=features` 可查看双向拉伸的 `both`、`depth` 和 `depth2`，反向拉伸会返回 `reverse:true`。

布局 14000 的单圆薄壁基体通过尺寸端点、方向和整件几何核对后，返回 `reconstructedFrom.rule=thinRing`。`inspect what=features` 返回 `thin:true`、`depth`、`thinThickness` 和 `thinType`。`one` 表示从草图圆向外偏置，`reverse` 表示向内，独立于轴向的 `reverse` 布尔值。通过 `manage_feature action=update` 修改 `params.depth` 和 `params.thinThickness`。要改草图直径，先查该草图的 `kind=dimensions`，再按 `sourceDimension` 修改，避免混用草图和特征中的同名 D1。

#### 检查旧版草图和抽壳

对保存有 OLE 分区的旧版零件也使用同一条 `workspace open`。普通打开看 `imported.parasolid`，参数化重建看 `reconstruction.parasolid`。识别出的统一记录版本在 `sketchLayout`，它是二进制布局编号。原始文字位置计数在 `labelPositions`，为零时可省略。

- 布局 4700 仅尝试平面直线草图、一次单向拉伸和可选的末步单开口向内抽壳。厚度和深度须与源记录相符。内壁、方向和开口须与保存的最终实体匹配。失败时可显式重试 `auto`。
- `reconstruction.inwardShells` 统计导入时识别的抽壳。通过 `inspectFeatures` 查看当前 `thickness`、`shellOutward`、`openingCount` 及 `reconstructedFrom.rule="inwardShell"`。开口数为 1–8 时还返回 `openingTopoIds`，指向抽壳前的输入面。
- 用 `manage_feature action=update` 修改壁厚。下面的 `build_part` 调用先试算，再核对 `inspection.comparison`。将 `f18` 替换为当前特征 ID。用自带的 SW 2011 空心立方体测试时，壁厚由 1 改为 2 mm，单独增加材料 288 mm³。

```json
{
  "dryRun": true,
  "requireExact": true,
  "ops": [{"type":"manage_feature","params":{"action":"update","featureId":"f18","params":{"thickness":2}}}],
  "inspect": {"what":"compare"}
}
```

#### 按原始标注修改尺寸

先用 `inspectSketches` 取实际草图 ID，再调用 `inspect`。下列 ID 和数值仅用于演示。检查分页的 `nextInspect`，读取当前的 `sourceDimension`、`driving`、`value` 和 `unit`。原始文本只用于核对。

```json
{"what":"sketches","sketchId":"sk12","kind":"dimensions"}
```

同一张导入草图中的唯一原始名称可直接用于 `sketch`。名称区分大小写，多张草图可以各有一个 `D1`。若同名、缺失或属于本地新建尺寸，改用查询返回的 `dimensionId`（即尺寸行的 `id`）。两个选择参数只能传一个。提供文档的实际 `docId` 和 `ifRevision` 可防止过期写入。

```json
{"action":"update_dimension","sketchId":"sk12","params":{"sourceDimension":"D1","value":7.5}}
```

**文字位置和驱动数值可以分别编辑。** 对每个 `update_dimension` 只给出 `value`、`labelPos` 或 `restoreLabel:true` 中的一项。位置用草图局部坐标，单位始终为 mm，角度标注也一样。可直接传入 `[0,0]`。位置操作可以使用同样的 `docId`、`ifRevision` 保护，也能放进 `build_part`。下面是两次独立调用的参数。

```json
{"action":"update_dimension","sketchId":"sk12","params":{"sourceDimension":"D1","labelPos":[-12,15]}}
```

```json
{"action":"update_dimension","sketchId":"sk12","params":{"sourceDimension":"D1","restoreLabel":true}}
```

`inspect what=sketches kind=dimensions` 在有定位数据时返回 `pos`，记录当前文字锚点。导入时通过验证的锚点另有 `sourcePos` 和草图级 `sourcePositionCount`。若无 `sourcePos`，恢复请求会报错，仍可设置新位置。视口可为避让文字临时偏移显示。单独移动标注不会触发几何求解、重建或更改当前编辑状态。重复设置相同位置保留原修订号。

- 修改数值时，草图已关闭且指定 `sketchId` 会求解、重建、检查并提交一个可撤销的操作，返回 `deltaVolume`。正在编辑该草图时保留编辑会话，需另调用 `finish`。正在编辑其他草图时拒绝。独立导入草图不改变原实体。长度用 mm，角度用度。不能直接改参考尺寸。
- `inspect` 的 `what:"sketches"` 在存在外部参考时报告 `referenceCount`、`linkedCount` 和 `fixedCount`。分别为原有数、当前关联数和固定数。删除后有 `removedCount`。解除关联后可留下自由图元。加 `kind:"entities"` 与 `sketchId` 查询 `sourceReference:true` 的图元及当前的 `edgeTopoId`、`edgeEndpoint`。来源不确定时会保留固定参考。
- `add_dimension` 与 `add_relation` 在交互命令和批处理中均支持图元 ID、`$1` 起的图元序号和 `$last`。调用前先编辑目标草图。
- 批量改闭合草图时，用 `build_part` 先试算。核对 `ok`、`check` 和 `summary.deltaVolume`。确认后使用相同 `ops` 和 `requireExact`，把 `commitGuard` 中的字段放到顶层并去掉 `dryRun`。保持默认的原子提交方式，任一步失败则不提交。

```json
{"dryRun":true,"requireExact":true,"ops":[
  {"type":"sketch","params":{"action":"update_dimension","sketchId":"sk12","sourceDimension":"D1","value":7.5}}
]}
```

#### 按实体建模、测量和导出

在空白零件中给 `build_part` 传入[多实体逆序相减](testdata/advanced/body-selection.json)。先将 40 × 40 × 30 mm 块沿 X 复制两次，再用 `combineOp:"subtract", bodyIndices:[1,0]` 指定第一份副本为主实体，减掉原件。未被选中的第二份副本仍然存在。`inspect what=features` 可查每步的 `inputBodyCount`、选择顺序、来源面及命名槽。选择摘要只列前 16 项。

| 调用 | 参数 |
| --- | --- |
| `create_feature` | `{"kind":"moveCopyBody","params":{"bodyIndices":[1],"delta":[10,0,0],"copy":true,"count":1}}` |
| `create_feature` | `{"kind":"splitBody","params":{"mirrorPlane":"Right","bodyIndices":[0],"consumeBodies":[1]}}` |
| `create_feature` | `{"kind":"deleteKeepBody","params":{"keepBodies":true,"bodyIndices":[0,2]}}` |
| `inspect` | `{"what":"exact","params":{"bodyIndices":[0],"density":7850}}` |
| `export` | `{"format":"step-exact","path":"/tmp/selected.step","params":{"bodyIndices":[0],"docId":"替换为当前文档 ID","ifRevision":3}}` |

表中各行独立举例。编号从零开始，分割的 `consumeBodies` 按过滤前输出顺序选择，正半在负半之前。不传 `bodyIndices` 表示全部，删除或保留命令必须明确选择。精确测量和导出可用单个 `bodyIndex` 或非空且不重复的 `bodyIndices`。最多选择 256 项，限封闭零件，支持 `frameId`。`build_part` 的 `dryRun` 内嵌 `inspect.what=exact` 按试建结果编号，坐标系固定为世界。导出子集限 `step-exact` 和 `iges`，请传入从 `inspect what=summary` 取得的 `docId`、`ifRevision`（填 `revision` 的值）。精确导出不改变文档修订号。`inspect what=schema kind=exact` 提供按需帮助。

#### 提交前检查精确几何

在 `build_part` 中使用 `dryRun:true` 时可增加一次精确查询。试算不打开新标签，不修改当前模型。查询按零件世界坐标执行，须结束草图编辑，不接受 `frameId`、`bodyIndex` 或局部选择参数。

- `"inspect":{"what":"exact","density":2700}` 调用 OCCT，`inspection.model` 返回实体和曲面计数、体积及面积。含闭合实体时，`inspection.massProperties` 返回质量、质心和惯量。统一密度单位 kg/m³，省略时依次采用实体材料、源配置密度、零件材料和默认值 7850。
- `"inspect":{"what":"compare"}` 比较试算结果与修改前的零件。检查另一件时加 `params.referenceDocId`，可同时提供 `params.referenceRevision`。双方都需要单一精确实体，不含独立曲面。差集方向和容差见[两个零件的几何比较](#两个零件的几何比较)。
- `inspection.comparison.missing` 是试算后去掉的材料，`extra` 为新增材料。即使总体积相同，两个方向也可能都有实体。比较结果由调用方判断，`ok:true` 只表示操作成功。预期修改形状时，`match:false` 很正常。
- `volumeResidualMM3` 是（候选体积 − 参考体积）−（新增体积 − 移除体积）。`volumeToleranceMM3` 取 0.000001 mm³ 和两件较大体积乘 10⁻⁸ 中的更大值。残差绝对值未超限，且各方向的残余体积未超出对应原实体体积和容差之和时，`volumeConsistent` 才为真。这项检查不能替代位置和形状检查。
- 出现失败步骤或 `volumeConsistent:false` 时不返回可提交的凭据。若成功比较了另一个标签，`commitGuard` 还会包含 `referenceGuard`。提交时将 **全部** `commitGuard` 字段放在顶层，去掉 `dryRun` 和 `inspect`，保持原操作和选项。任一受保护文档被关闭或修改时提交会失败，需重新读取和试算。

例如在已打开的零件上，先试算改变已恢复的直径。以下标识须换成当前文档的实际值。

```json
{
  "docId":"doc2","ifRevision":8,"dryRun":true,"requireExact":true,
  "ops":[{"type":"sketch","params":{"action":"update_dimension","sketchId":"sk12","sourceDimension":"D1","value":7.5}}],
  "inspect":{"what":"compare","params":{"referenceDocId":"doc1","referenceRevision":3}}
}
```

#### 两个零件的几何比较

在两个标签页中分别打开参考零件和候选零件，激活候选，调用 `workspace` 的 `{"action":"status"}`。按返回值填写活动文档和参考页的 ID 与修订号，再调用 `inspect`。

```json
{"what":"compare","params":{"docId":"doc2","ifRevision":8,"referenceDocId":"doc1","referenceRevision":3}}
```

- 两个模型各需一个可精确重建的封闭实体，使用当前世界坐标，不自动配准。比较前后检查双方修订号，切换或关闭候选页、修改任一零件都会使过期结果失效。
- 同一零件的修改前后对比传 `params.undoSteps`（1 至 100），例如 `{"what":"compare","params":{"undoSteps":1}}` 与上一次修改前的快照比较；`volumeDelta` 为 `candidate - reference`，`changed` 表示 `comparison.match == false`。历史快照只在内存中只读重建，不切换活动页、不撤销任何修改；`docId`/`ifRevision` 仍保护当前模型。若没有足够历史记录则报错。
- `comparison.missing` 是参考件减候选件，`extra` 是候选件减参考件，分别返回残余实体数、体积（mm³）及非空时的质心（mm）。`match` 还要求壳数一致，体积和面积在积分容差内。两次差集使用 OCCT 的 0.000001 mm 模糊容差。通过表示在该容差下未发现材料差异，拓扑分割、参数依赖、材料属性和制造公差需要另外核对。

#### 失效引用与精确交付

- `inspect` 的 `what=sketches` 提供 `supportRef` 和失效时的 `supportError`。用 `sketch` 的 `action=reattach`、`sketchId` 和 `faceTopoId` 或 `plane` 重选。可作为 `build_part` 的 `sketch` 操作，整批成功后关联文档只刷新一次。
- `assembly` 的 `action=inspect` 对失效配合返回 `status=dangling`、`brokenRefs`、错误和原参考。用 `action=repair_mate`、`mateId` 尝试唯一几何匹配。手动替换使用 `action=update_mate`，传入 `mateId`、完整 `refA`、`refB` 和相应的 `refC`、`refD`、`mateKind`、`value`、`alignment`、`flip`、`lockRotation`。失败不提交。
- `assembly` 另补充支持 4 类扩展配合（`profile_center`、`slot`、`hinge`、`linear_coupler`），可通过顶层字段或 `params` 传入 `minValue`/`maxValue`/`ratio`/`reverse`/`slotLength`/`slotMode`/`useAngleLimits`；支持 `mirror`（镜像放置或反向镜像件）、`replace`（替换并尝试自动重连配合）、`copy_with_mates`（随配合复制）、`pattern`（含 `pattern_driven` 特征驱动阵列）、`assembly_cut`/`assembly_hole_series`（非破坏性装配体特征，不修改源 `.osd` 文件）、`clearance`（最小间隙验证）、`hole_alignment`（同轴孔对齐检查）以及 `toolbox_catalog`/`insert_toolbox`（ISO/GB 螺栓、螺钉、螺母、垫圈与深沟球轴承）。

独立 `draft` 特征可选择 `neutralPlane` 或 `neutralFaceTopoId`。`faceFilter:"side"` 根据中性面法向筛选垂直侧壁，`"cylindrical"` 选择轴线平行该法向的圆柱。也可以传 `faceTopoIds` 精选壁面，`bodyIndex` 用于限定实体。正角度在中性面正侧增加材料，负角度去除材料。

```json
{"kind":"draft","draft":5,"neutralPlane":"front","faceFilter":"side","bodyIndex":0}
```

`thread` 在唯一圆柱壁上生成实体螺纹。存在多个候选时从 `inspect what=faces` 取 `targetFaceTopoId`。孔壁、轴颈均可用 `threadOp:"cut"` 切削或 `"extrude"` 增材。`threadPitch` 优先于 `threadSize`，后者支持 `M12`、`M10×1`、`1/4-28`、`#8-32` 等。省略英制牙数时可用 `threadStandard:"UNF"` 指定细牙。规格只用于推导螺距。`reverse` 切换起始端，`threadStartOffset` 从该端量起。轴向 `depth` 至少半个螺距，最多 128 个螺距，默认用剩余长度的 75%。`threadPhase` 为度，`threadStarts` 为 1 到 8。`inspect what=features` 返回导程 `lead`。下例在直径 12 mm 的轴上切左旋双头螺纹。

```json
{"strict":true,"requireExact":true,"ops":[
  {"type":"feature","kind":"extrude","plane":"top","depth":20,"profile":{"kind":"circle","radius":6}},
  {"type":"feature","kind":"thread","threadOp":"cut","faceFilter":"cylindrical","threadSize":"M12","threadStarts":2,"threadPhase":40,"threadLeftHand":true,"reverse":true,"threadStartOffset":1,"depth":10}
]}
```

`splitLine` 分割面且保留材料。`wrap` 每次选择一个平面或圆柱面，`wrapType` 取 `emboss`、`deboss` 或 `scribe`。可用独立的 `targetFaceTopoId` 或 `faceFilter:"cylindrical"` 选圆柱。存在多个圆柱壁时用 `inspect what=faces` 先选定目标。圆柱上的 `u` 是从草图法向对应的母线起算的弧长，`v` 从壁面轴向中点起算，均以 mm 为单位。

```json
{"strict":true,"requireExact":true,"ops":[
  {"type":"feature","kind":"extrude","plane":"top","depth":30,"profile":{"kind":"circle","radius":20}},
  {"type":"feature","kind":"wrap","plane":"front","faceFilter":"cylindrical","wrapType":"emboss","thickness":2,"profile":{"kind":"rect","width":12,"height":6}}
]}
```

`ribMode:"normal"` 对草图中线两侧等距偏移，`ribMode:"parallel"` 把开放链的两端延伸到支撑面并在草图两侧对称加厚。开放折线指定 `closed:false`。`upToNext` 会检查接触面是否完整，并拒绝中途撞到其他实体。定深用 `depth`，支撑面用 `targetFaceTopoId` 或 `faceFilter`，独立于草图的 `faceTopoId`。普通拉伸也支持该终止面选择。未指定方向、深度或终止条件的筋沿用包围盒裁剪。

以下 `build_part` 在 60 × 30 × 5 mm 底板上建立厚 3 mm 的三角筋，整体体积为 10200 mm³。

```json
{"strict":true,"requireExact":true,"ops":[
  {"type":"feature","kind":"extrude","plane":"front","depth":5,"profile":{"kind":"rect","width":60,"height":30}},
  {"type":"feature","kind":"rib","ribMode":"parallel","plane":"top","faceFilter":"front","thickness":3,"profile":{"kind":"line","a":[-20,-5],"b":[20,-25]}}
]}
```

在已有圆柱的 +Z 端面调用 `create_feature`，参数 `{"kind":"dome","faceFilter":"front","depth":5}`。可用 `faceTopoIds` 指定完整的圆盘，`reverse:true` 改为内凹，`elliptical:true` 改为半椭球。高度大于底圆半径时自动使用半椭球。精确模式拒绝多环和非圆边界。

带 ODB1 分组的新导入零件按实体提供 `bodyIndex`。多实体精确重建后，实体清单里 `measurementBasis:"occt"` 表示该实体的面积与体积来自 OCCT。多实体对应不唯一时保留 `mesh`，不会按编号猜测。原生分组写入 v31 零件。

单向 `extrude` 可使用 `endCondition:"upToNext"` 并省略深度。`inspect` 的 `what:"features"` 会返回本次命中的 `nextPlane`。使用 `requireExact:true` 时，端盖必须完整落在下一平面上，凸台和切除还会检查整段范围。下例可在高 30 mm 的方块内从上向下切到下一个平面。

```json
{"kind":"extrude","op":"cut","plane":"front","offset":30,"reverse":true,"profile":{"kind":"circle","radius":3},"endCondition":"upToNext"}
```

对到下一平面、到指定平面、面偏移或到顶点的单向拉伸，`inspect what="features"` 可返回 `stopDepth`。在草图局部坐标 `(u, v)` 处，沿实际拉伸方向的有符号距离为 `atOrigin + du × u + dv × v` mm。系数已包含反向和面偏移的影响。原点可能在轮廓外。计算拔模端点时应代入该端点在草图坐标系下的平面坐标。未能解析终止平面时没有这组系数。

- [浅锥台](testdata/advanced/shallow-inclined-draft.json)把半径 0.14 mm 的圆按斜率 −0.2 拔模至 `z + 0.1y = 0.45`。终止深度为 `0.45 − 0.1v` mm。连同独立底板体积约为 32.013713 mm³。半径改为 0.08 mm 时，锥尖在截面之前，批处理拒绝该操作。
- [短直槽](testdata/advanced/short-slot-inclined-draft.json)把宽 9.6 mm、中心距 0.4 mm 的槽拉伸至 `z + 0.2y = 5`。终止深度为 `5 − 0.2v` mm。OCCT 计算的体积与底板合计约 866.310268 mm³。关闭精确重建时，显示网格的弦线会低估圆弧所占的面积，验收实体体积请保留 `requireExact:true`。可按 `featureId` 查询 `inspect what="faces"`，核对槽体的四张平面和两张锥面。

[双弯空心型材](testdata/advanced/spatial-sweep.json) 使用 `sweep`、`holes`、`pathPoints3d` 和 `bendRadius`，可改用 `sweep_cut` 切除。`pathPoints3d` 是 2–1025 个世界坐标 `[x,y,z]`，保存为三维草图，不能和其他路径参数同传。也可供 `curvePattern` 沿原折线布置实例。带弯曲半径的定截面空间扫描要求开放直线链，拐点必须有足够长度插入相切弯头。二维 `pathSketchId` 可直接使用相切圆弧、直线和整圆。带自动弯头的扫描写入 v29 零件。

不设 `bendRadius` 时，开放的三维直线链还可按拐点处的截面直接过渡。下例与[折角管架](testdata/phase0/sketch3d-pipe-frame.osd)一致。相邻截面用直纹面连接，切向在折角处可以不连续。截面取进出方向的平分面，体积为 3263.106481 mm³。需要圆滑过渡时请指定弯曲半径。

```json
{"kind":"sweep","plane":"right","profile":{"kind":"circle","radius":4},"pathPoints3d":[[0,0,0],[40,0,0],[40,30,20]]}
```

折角模式支持 2–64 段直线，最多 256 片曲面。截面限直线、圆弧和圆组成的单个无孔闭环，不能添加薄壁、引导线、扭转或缩放。程序检查每段的截面投影和非相邻段间距。若轮廓包络不能保证净距，精确导出会报告对应路径段。`inspect(what="features")` 可读取 `pathKind="sketch3d"` 和三维草图中参与路径的直线数 `pathLines`。

[三圈空心螺旋管](testdata/advanced/helical-sweep.json) 先用 `ref_geom` 的 `action:"add_curve",kind:"helix"` 建立螺旋线，再用 `pathCurveId:"$op1"` 做扫描。可用 `inspect what:"schema" kind:"helix"` 查询参数。扭转和缩放按实际弧长分配，绕路径切线按最小转动标架叠加 `twistDeg`。截面坐标相对路径起点，偏心量随比例改变。精确螺旋扫描需要非零螺距、恒定路径半径和足够的圈间净距。锥形螺旋线与平面涡状线仍可用于普通显示或曲线阵列。

[偏心变径接头](testdata/advanced/hollow-loft.json) 可直接作为 `build_part` 参数。`loft` 和 `boundary` 的每个 `profiles[].profile.holes` 按同一顺序放置 1–32 个孔，也可提供带孔的 `profileSketchIds`。各截面孔数须一致。直纹适用平行截面的直线、圆和圆弧，`loftContinuity:"natural"` 及双截面 `blendEnds` 可用三次样条和倾斜端面。自然三次边界的引导线仅约束外壁。不指定方式的新建无引导线多环实体采用自然三次。`op:"cut"` 保留内孔内材料。`inspect what=features` 返回 `portCount`，`inspect what=surfaces id=<特征 ID>` 中的 `loftSkin.patchesPerContour` 按外壁、各内壁顺序列出插值曲面片数。样件中 `params:{"patch":8,"uv":[0.35,0]}` 读取内孔起始圆。保存为 `.osd` 后，原图元标识继续决定孔的对应关系。

[方口转倾斜圆口](testdata/advanced/loft-ends.json) 使用 `boundary`，改为 `loft` 也可生成。两端设置 `blendEnds:[{"continuity":"G1","gain":1.5},{"continuity":"G2","gain":0.7}]`，按 `profiles` 顺序排列。G0 只连接位置，G1 沿各自截面法向进入或离开，G2 再约束沿放样方向的法曲率为零。强度 `gain` 取 0.1–4，省略为 1，G0 不调整强度。两截面不能相交、垂直或折返。`manage_feature update` 以完整数组替换设置，切回 `loftContinuity` 或 `ruled:true` 会清除独立端部。`inspect what:"surfaces" id:<特征 ID> params:{patch:0,uv:[0.38,1]}` 可读取封盖和布尔运算前的侧壁微分。

[引导过渡块](testdata/advanced/guided-boundary.json) 提供完整 `build_part` 输入。`boundary` 通过 `profiles` 或 `profileSketchIds` 定义封闭截面，`op:"cut"` 用于切除。新建无引导线特征默认使用 `loftContinuity:"natural"`，也可以选 `ruled:true`。三维拟合点 `guidePoints3d` 以世界 XYZ 毫米为单位，自动创建可编辑的隐藏 3D 草图。已有二维或三维引导草图请传 `guideSketchIds` 并显式设置 `loftContinuity:"natural"`。每条引导线的控制位置必须对齐各截面对应分段点，允许反向输入。用 `inspect` 的 `surfaces` 对自然三次边界实体查询封盖和布尔运算前的侧壁微分。

`pattern`、`circularPattern`、`curvePattern` 和 `sketchPattern` 的 `sourceFeature` 也可引用解析扫描、管路、放样和边界。`mirror` 指定 `sourceFeature` 可只镜像一次切除。新阵列的各凸台副本可分别用 `bodyIndex` 测量或导出。草图驱动阵列会将拉伸和旋转的材料重心或孔位中心投影到点位草图。计算重心时仅计入选中区域，扣除内孔，并按实际旋转角度积分。无法解析中心的种子需要指定世界坐标 `patternOrigin`。同一草图点改位置或重排后会保留实例编号，删除点后用新点补位会使原有引用失效。`inspect` 的 `what="features"` 返回 `reservedSiteCount`，包括已删除点和与种子重合的点，显式指定基准时还返回 `patternOrigin`。以下操作可追加在双弯型材示例之后。

```json
{"type":"feature","kind":"sketchPattern","sourceFeature":"$op1","plane":"front","patternOrigin":{"x":0,"y":0,"z":0},"points":[[0,0],[0,120],[0,240]]}
```

[安装板阵列示例](testdata/advanced/driven-patterns.json) 可以直接作为 `build_part` 的参数。种子孔位于半径 25 mm 的圆上，`curvePattern` 以实际弧长均分成 8 个孔，`sketchPattern` 再复制到 4 个定位点。`sourceFeature` 可以用 `$op2` 引用本批第二步。点阵列按源拉伸或孔组的投影质心定位，自动略过原位置。曲线阵列用 `pathProfile`、`pathSketchId` 或 `pathCurveId` 指定一条路径，`count` 包含种子。传 `distance` 表示定距，`equalSpacing:true` 改为等分，`tangentAlign:true` 令姿态随切线旋转。

单实体 `check.source="occt"` 表示已对精确重建产生的三角化结果检查开放边、非流形边和方向，体积取自 B-Rep。严格模式遇到开边时会尝试重建该步，只有新网格也通过检查才能继续。缺少组件、模型含开放曲面或无法安全区分多实体时保留原检查。

使用 `create_feature` 建立双向拔模凸台。`draft` 和 `draft2` 单位为度，绝对值均须小于 45。第二角度非零时从草图向第二侧独立拔模，正值向外扩张。省略或传 0 则沿用贯穿两侧的连续斜率。带孔轮廓、精确线性／圆周阵列复用相同截面定义。

```json
{"kind":"extrude","profile":{"kind":"rect","width":40,"height":30},"depth":20,"draft":4,"both":true,"depth2":12,"draft2":-2}
```

`assembly` 的 `clearance`、`interference`、`mass` 操作可在 `params` 内指定 `requireExact:true`。精确模式通过 OCCT 计算，缺少组件、精确历史或有效配合时返回错误。`componentIds` 省略时使用全部未压缩实例，子装配 ID 自动展开。`docId` 和 `revision` 可用于防止将选择用于已变化的装配。

```json
{"action":"clearance","params":{"requireExact":true,"componentIds":["c2","c3"],"minClearance":0.2,"limit":8}}
```

- `clearance` 默认阈值 2 mm。`nearest` 给出最近的一对、距离和世界坐标见证点。正间隙严格小于阈值记为 `clearance_violation`。`ignoreTouching:true` 可以排除接触，不影响最小距离。
- `interference` 只列干涉，`includeCoincidence:true` 同时列接触。干涉对含交集体积和质心，`totalVolume` 是各对体积之和。最多列 64 对，优先较小距离和较大交集，`truncated` 不影响统计。
- `mass` 默认返回 `basis:"mesh"`，按装配网格估算。指定 `params.requireExact:true` 后返回 `basis:"occt"`，可用 `params.componentIds` 限定实例，并返回相对质心和原点的惯量张量。两种模式的体积（mm³）、面积（mm²）、质量（kg）和世界坐标 `centerOfMass:[x,y,z]`（mm）均保留计算精度。重叠零件分别计重。

装配加工可以用 `featureId` 局部修改。以下 `assembly` 调用以一个从 Z=0 到 30 mm 的居中矩形块为例，替换返回的 ID 后执行下一条。

```json
{"action":"assembly_cut","params":{"profileKind":"rect","width":6,"height":5,"planeOrigin":{"z":30},"through":true,"requireExact":true}}
{"action":"assembly_cut","featureId":"af1","params":{"width":8,"requireExact":true}}
{"action":"assembly_hole_series","params":{"holeType":"counterbore","holeStandard":"ISO","holeSize":"M4","planeOrigin":{"z":30},"holeCenters":[{"x":-12,"y":0},{"x":12,"y":0}],"through":true,"requireExact":true}}
{"action":"inspect","featureId":"af1"}
```

用 `scopeCompIds` 限制加工范围，默认包含所有相交实例。`planeNormal`、`planeXDir` 可定向加工平面，`depth` 为盲孔全径深度，`drillPointAngle` 只用于单向盲孔，0 表示平底。`requireExact` 每次请求单独指定，要求完整装配可精确构建且当前特征确实移除材料，否则不提交。`inspect` 的 `displayTargets` 和 `changedInstances` 根据显示几何统计。大列表只回传前 32 项和总数。可携带 `docId`、`revision` 防止覆盖其他编辑。
- `workspace` 使用 `action=open`、`reportOnly=true` 查看 SLDPRT 配置。多分区文件在两个索引都能验证唯一且未过期的保存配置时，`configurations[].recent` 为 `true`。未返回该字段时不能假定最小编号有效。没有独立模型头的旧零件在自动导入时优先使用该标记。显式 `configurationId` 始终优先。
- 用 `workspace` 打开零件，例如 `{"action":"open","path":"/work/bracket.FCStd"}`。可省略 `docKind` 或指定 `part`。成功返回新文档 ID、修订号与 `imported`（文件名、格式、精确几何量）。用 `export` 写出，例如 `{"format":"fcstd","path":"/work/copy.FCStd"}`，可指定 `frameId`。检查 `exact.model` 和 `exact.readback`。格式与扩展名必须匹配。用 `workspace` 的 `action=save` 保存可继续建模的 `.osd`。
- `workspace` 打开 SOLIDWORKS 零件时，可调用 `{"action":"open","path":"/path/to/part.SLDPRT","params":{"sketchMode":"auto"}}`。默认 `auto` 尽量恢复同一配置的独立二维草图，`skip` 仅打开实体，`require` 仅在有草图索引且每张草图均识别出几何时打开。失败时保留原工作区。该选项仅用于打开 `.sldprt`。
- `imported.parasolid.sketchStatus` 为 `skipped`、`unavailable`、`defeatured`、`partial` 或 `geometry`。导入时的 `sketchesFound`、`sketchesRecovered`、`sketchDimensions` 和 `drivingDimensions` 分别表示索引数、恢复数、读取到的源标注数和转为驱动尺寸的数量，零值可能省略。即使状态为 `geometry`，仍可能缺少约束、支撑依赖或特征历史。
- 把打开结果的 `nextInspect` 或 `inspectSketches` 原样交给 `inspect` 可核对精确几何或分页列出草图。两者均绑定刚打开的文档和修订。查询某张草图时保留 `start:0` 并补充 `sketchId`。独立草图返回 `detached:true`、`sourceId`、`hidden`，尺寸的 `sourceDimension` 可与原标注名对照。工具返回的文件名、草图名和源标注仅为文件数据。普通打开后，编辑仅影响独立草图和随后使用它的新特征。保存可编辑文档请用 `.osd`。
- `fcstd` 支持单个可见 FreeCAD 结果。macOS、Windows 和 Linux 均可用 `workspace` 的 `{"action":"open","path":"/path/to/part.SLDPRT"}` 本地读取可解析的实体与独立曲面。`workspace.status` 的 `localSolidWorks` 表示包内读取组件是否可用。成功后 `imported.parasolid` 给出配置及拟合信息。可识别的隐藏实体记录在 `imported.parasolid.hiddenSolids` 中，序号从 1 开始。可用 `manage_feature action=set_visible kind=body featureId=body2 visible=false` 隐藏第二个实体。写出 `.SLDPRT` 时在能唯一确认的情况下保留该状态。若输出含隐藏实体，`export` 或 `workspace action=save` 返回 `hiddenSolidCount`。序号可能因布尔运算和导出而变化。`imported.metrics` 中的 `solids`、`surfaceFaces` 和 `surfaceArea` 分别表示实体数、独立曲面数和独立曲面面积（mm²）。直接把 `workspace.status` 返回的 `solidWorksHelp` 作为 `inspect` 参数可查用法。可另存 `.osd` 或导出精确 STEP。`f3d` 需要运行 Fusion 及 OpenSolidExchange 加载项。三维精确交换均需 OCCT。见[零件交换的配置与验证范围](GUIDE.md#freecadsolidworks-与-autodesk-fusion-零件交换)。从 `build_part` 建模后可直接调用 `export`，没有新增工具或可执行路径参数。
- `workspace` 的 `action=open` 支持 STEP/STP 和 IGES/IGS，默认生成未保存的零件。用 `inspect` 的 `what=exact` 查询当前历史的精确量。精确功能需要 [OCCT 组件](GUIDE.md#精确交换与图纸交付)。[精确 STEP 和 IGES 导出](#精确-step-和-iges-导出)默认返回精简的 `exact.model` 和 `exact.readback`，快速写出时省略。旧 `format=step` 仍走网格 STEP。工程图用 `pdf` 导出当前页，`pdf-all` 逐页重建整册。
- 普通打开自包含 STEP 时，`coloredFaces` 给出读取到颜色的显示面组数，零值省略。`inspect` 的 `what=faces` 为有颜色的实体面返回 `color`（sRGB `#rrggbb`）。
- `workspace(action="open")` 打开 STEP、IGES、SLDPRT 零件或 STEP、SLDASM 装配时，共用工作区 64 MiB 几何归档预算。可保留一份 STEP 或 IGES，或最多 256 个 SLDPRT 配置。SLDASM 每次重新解析装配关系和引用，只复用核对过的零件定义。较大的 STEP 装配归档和 8 MiB 起的 SLDPRT 归档会尝试压缩到此预算内。缓存中所有定义的解压后用量限 128 MiB，保留的解析几何同时计入两项预算。文件内容、导入模式和内核组件须匹配，SLDPRT 还须匹配读取组件和 `configurationId`。同一 STEP 的普通打开与 `docKind:"assembly"` 分开处理。自动选择配置与显式编号分开处理。命中时返回 `importCacheHit: true`，未命中时省略。SLDASM 需所有源定义命中且引用完整才返回该标记，部分命中见 `import.cachedDefinitions`。`reportOnly` 只读配置，不填充几何缓存。切换 `sketchMode` 可复用同一基体，每次均重新处理草图，`rebuild` 仍要求通过双向差集。后续调用使用新文档的 `docId` 和 `revision`。响应不包含几何归档或网格数组。
- SLDPRT 读取进程在一次转换内复用 B 样条投影采样点，不会触发 `importCacheHit`。该字段只表示复用了工作区内已验证的几何归档。

普通质量查询用 `{"what":"mass","density":2700}`，省略密度时按材质。已完成、具有 OCCT 结果的零件使用 B-Rep 积分，返回 `basis:"occt"`。独立开放曲面不计入实体表面积或质量。普通装配、编辑中的草图或仅有显示网格时，用 `basis:"mesh"` 标记网格计算。包围盒仍来自显示网格，标为 `boundsBasis:"mesh"`。需要精确装配质量可用下述 `exact`。质量、重心、体积和惯量不会预先四舍五入到小数点后四位。

`workspace.open` 重建摘要、`inspect` 的 `summary` 和截图元数据优先使用内核体积。活动文档资源中各实体的面积与体积优先取 OCCT，并列出密度与质量，逐实体的 `measurementBasis` 说明来源，面、边计数仍为显示拓扑。

对含闭合实体的文档，`inspect` 的 `what:"exact"` 另返回 `massProperties`，包括 `mass`（kg）、`density`（kg/m³）、`centerOfMass`（mm）、`inertiaCom` 和 `inertiaOrigin`（kg·mm²）。两组张量均含 `ixx, iyy, izz, ixy, ixz, iyz`，非对角分量采用负积惯量。独立开放曲面不计入质量，纯曲面不返回该字段。

- 零件可指定 `density` 与 `frameId` 试算，密度为 0 或省略时依次采用实体材料、源配置密度、零件材料和默认值 7850 kg/m³。以[夹具样件](testdata/r3/fixture-frame.osd)为例，`{"what":"exact","density":2700,"frameId":"cs19"}` 的质量约为 0.14456364 kg，原点张量中的 `ixz` 约为 26.15676 kg·mm²。查询不修改文档。
- 多种密度的零件用 `massSource:"occt_per_body"` 标识。通过 `ref_geom` 的 `{"action":"set_material","params":{"bodyId":"body2","materialId":"brass"}}` 指定第二个实体的材料，再用 `inspect` 的 `{"what":"exact"}` 查询组合质量和体积加权密度。按 `params.bodyIndices` 选择子集时沿用各实体原有材料。多材料精确计算要求 1–256 个实体的解析支撑可唯一匹配。匹配失败时可省略异材质测量，明确传入统一密度试算。
- 装配返回 `densityBasis:"per-component"`，按单件材料和装配姿态计算，报告等效密度，不接受全局密度覆盖或局部坐标系。[双工位样件](testdata/r5/rigid-guide.osa)的质量约为 1.32051819 kg，质心为 (52.5, 0, 13.21312) mm。

在装配中，`inspect` 的 `{"what":"exact"}` 与 `export` 的 `{"format":"step-exact","path":"rigid-guide.step"}` 使用未爆炸的装配坐标。结果含 `parts`、`instances`、可选的 `subassemblies`、`basis:"assembled"` 与 `scope:"unsuppressed"`。包括隐藏件，跳过压缩件，重叠体积按实例分别统计。精确 STEP 保留产品名、层级与刚性放置。装配不接受 `iges` 或 `frameId`。不支持的特征、自由曲面、失效配合及回读不符均会中止导出。

用[双工位样件](testdata/r5/rigid-guide.osa) 验证时，两种模式均返回 3 个零件定义、6 个零件实例、2 个子装配实例。默认回读模式下，`exact.readback.solids` 为 6，`exact.readback.volume` 约为 166470.792107 mm³。传入 `params.skipReadback:true` 时，`readbackVerified` 为 `false`，无 `exact.readback` 字段。

通过 `workspace` 打开刚才导出的 STEP 时，可指定 `docKind:"assembly"` 读入产品结构。双工位示例返回 `rootCount:4`、`bodyCount:6`、`fixed:true`。从 `assembly.inspect` 重新查询新分配的实例路径和拓扑标识，不能复用源装配中的 ID。导入的组件全部固定，按需用 `assembly.fix` 切换。不恢复配合、阵列规则、爆炸步骤和原始参数。只支持自包含的封闭实体 STEP，容量限制见 [精确交换与图纸交付](GUIDE.md#精确交换与图纸交付)。保存新文档请用 `.osa` 后缀，源 STEP 不作为保存路径。

STEP 装配转换的工作进程时限为 6 分钟。较慢的文件需为客户端留出转换、重建及传输时间。中止对应的 HTTP 请求可停止转换，提交前取消不会添加文档。单独发送 `notifications/cancelled` 不会中止正在执行的请求。大量重复的导入归档可自动保存为独立 `.osa` v10，需使用支持 v10 的应用重开。另见[大型装配分页](#大型装配分页)。

```json
{"action":"open","docKind":"assembly","path":"rigid-guide.step"}
```

在 `assembly` 中用 `action:"inspect"` 获取根组件和刚性组 ID。用 `componentId` 指定组时，`leaves` 含子零件的完整路径、`color`（sRGB）、`material` 及 `density`（kg/m³）。组列表中的长材料名会标记 `materialTruncated`。指定叶节点路径可取完整材料名。示例的黄铜轴套为 `#d4a45f`、8500 kg/m³。材料缺失时不提供名称，缺少密度时默认 7850 kg/m³。

以下请求按顺序调用 `build_part`、`inspect`、`export`，将示例路径换成可写位置。

```json
{"newPart":true,"ops":[{"type":"primitive","params":{"kind":"cylinder","radius":10,"depth":32}}]}
```
```json
{"what":"exact"}
```
```json
{"format":"step-exact","path":"cylinder.step"}
```

#### 椭圆外环与椭圆孔

`ellipse` 可用于完整外环或 `profile.holes`。`rx` 和 `ry` 为两条半轴长度，`angleDeg` 为第一半轴相对于草图 X 轴的角度。旋转的椭圆、圆和样条可作为不同内孔。例中净截面积为 191π mm²。用 `inspect what=profile` 可核对 `exact.ellipses`、`exact.loops` 和 `exact.area`。

```json
{"kind":"extrude","plane":"front","depth":10,
 "profile":{"kind":"ellipse","rx":20,"ry":10,"angleDeg":35,
            "holes":[{"kind":"circle","radius":3}]}}
```

[扭转变径椭圆风管](testdata/advanced/elliptic-duct.json)可作为 `build_part` 参数。拉伸、旋转和填充保留完整椭圆边。变截面扫描采用正权有理二次曲线。椭圆孔不得与外轮廓或其它孔相切，旋转轴不得穿过椭圆。

#### 二次曲线的拉伸、旋转与切除

`create_feature` 与 `build_part` 都能内联指定轮廓。[圆弧槽凸台](testdata/advanced/conic-slot.json)的以下参数可直接交给 `build_part`。第一步在平面上创建一块有理二次曲线截面的凸台，第二步用圆弧槽口切穿凸台。

```json
{
  "requireExact": true,
  "ops": [
    {
      "type": "feature",
      "params": {
        "kind": "extrude", "depth": 12,
        "profile": {
          "kind": "conic", "points": [[5,5],[45,5],[25,30]], "rho": 0.65
        }
      }
    },
    {
      "type": "feature",
      "params": {
        "kind": "extrude", "op": "cut", "depth": 12,
        "profile": {
          "kind": "centerpoint_arc_slot", "center": [25,8],
          "radius": 6, "width": 2, "startAngleDeg": 30, "endAngleDeg": 150
        }
      }
    }
  ]
}
```

| `profile.kind` | 平面参数 | 闭合方式 |
|---|---|---|
| `conic` | `points` 依次为起点、终点和两条端切线的交点。`rho` 默认为 0.5，须大于 0.01 且小于 0.99。 | 连接首尾端点 |
| `parabola` | `points` 依次为焦点、顶点和曲线上两个端点，例如 `[[0,10],[0,0],[-10,2.5],[10,2.5]]`。 | 连接首尾端点 |
| `partial_ellipse` | `rx`、`ry`、`center`、`angleDeg`、`startAngleDeg`、`endAngleDeg` 和 `cw`。椭圆参数角随半轴一起旋转。 | 连接首尾端点 |
| `centerpoint_arc_slot` | `center`、中心线 `radius`、总宽 `width`、起止角 `startAngleDeg` 和 `endAngleDeg`、顺时针 `cw`。 | 两段同心圆弧及两段半圆 |

四种截面均支持直壁拉伸、旋转及对应的切除。前三项用一条曲线和它的弦闭合，截面不带孔，不使用薄壁或拔模。已有草图可以用 `sketchId`。以 `sketch(action="check_profile")` 的 `exact.area` 检查面积，`exact.quadratics` 是草图截面中的二次曲线段数。圆弧槽按圆弧计数。`inspect(what="sketches")` 返回的 `startAngleRad` 和 `endAngleRad` 使用弧度。

旋转时，截面应位于轴的一侧。闭合弦可以整段在轴上，曲线内部和圆弧槽不得接触或穿过轴。单段二次曲线绕闭合弦旋转时，内核将曲线精确分成两段，使每个旋转面只包含一个轴上端点。旋转一整圈还会沿角度方向分割闭合接缝。草图的分段数与选区标识保持不变。可用草图 X、Y 轴，或以 `axis:"entity"` 和 `axisEntityId` 指定直线或中心线。下例把半椭圆绕长轴旋转一周，生成体积为 `60π` mm³ 的椭球。精确重建需使用配套的 OCCT 交换组件。

```json
{"newPart":true,"requireExact":true,"ops":[{"type":"feature","params":{"kind":"revolve","plane":"front","axis":"x","angle":360,"profile":{"kind":"partial_ellipse","rx":5,"ry":3,"endAngleDeg":180}}}]}
```

#### 样条与混合截面

`create_feature` 与 `build_part` 的 `feature` 均可用 `profile.kind:"spline"`，`points` 为毫米坐标对。`closed:true` 至少三点，允许末尾重复一次首点。开放样条至少两点。混合截面用 `kind:"chain"`，在 `segments` 中放入 `line`（`a,b`）、`arc`（`center,start,end,cw`）、开放 `spline` 或开放 `polyline`。外环与每个孔各自闭合，`holes` 放在轮廓层。示例用于 `build_part`。

```json
{"ops":[{"type":"feature","params":{"kind":"extrude","depth":6,
  "profile":{"kind":"chain","segments":[
    {"kind":"arc","center":[0,0],"start":[0,10],"end":[0,-10]},
    {"kind":"polyline","points":[[0,-10],[30,-10],[30,10]]},
    {"kind":"spline","points":[[30,10],[20,18],[10,16],[0,10]]}
  ],"holes":[{"kind":"spline","closed":true,"points":[[18,0],[15,-3],[12,0],[15,3]]}]}
}}]}
```

- `inspect.what:"sketches"` 的样条含 `closed`、`pointCount` 及最多 64 个拟合点，超过时标记 `pointsTruncated`。`inspect.what:"profile"` 或 `sketch.action:"check_profile"` 的 `exact` 含 `eligible` 和失败原因 `error`，成功时提供净面积 `area`（mm²）、`loops`、非零的 `lines/arcs/cubics/ellipses` 段数及接合前的 `maxJoinGap`（mm）。精确判断使用曲线，采样轮廓仍以 `extrudable` 判断。`inspect.what:"exact"` 另验整件。
- `revolve` 支持 `axis:"x"|"y"` 或 `axisEntityId` 引用同一草图直线，`angle` 单位为度。可用 `reverse:true`、`midplane:true`，或 `both:true,angle2:50` 双向旋转。各方向输入至少 0.01°，合计不超过 360°。`manage_feature.update` 可修改方向和角度。实体样条切除、精确导出与限制见[桌面说明](GUIDE.md#样条截面与旋转)。

#### 精确重建和持久引用

- 按需调用 `inspect` 的 `{"what":"schema","kind":"repair"}` 取得引用替换示例。将 `kind` 换成 `set_kernel`、`diagnose` 或 `sldprt` 可读取对应参数和示例。

- 用 `inspect` 的 `{"what":"rebuild"}` 查询当前零件最近一次提交的重建情况。支持纯文本客户端和 `docId`、`ifRevision` 校验。查询不发起重建，编辑草图或拖动时先结束会话。`rebuild` 按活动特征计数，`kernel` 按展开阵列等操作后的 OCCT 步骤计数。`firstEvaluated` 是本次开始计算的特征 ID，全部命中时省略。`retried:true` 表示增量失败后已从头复算。`cachedHistory` 为保留的旧检查点数量。零值可以省略。另返回回退位置、问题总数和前 8 个问题。
- 从上述结果或完整客户端的 `inspect` 请求 `{"what":"summary"}` 读取 `kernel.source`、`required`、`steps`、`reusedSteps`、`nativeDisplay` 和可选的 `metrics`、`featureId`、`reason`。来源有 `empty`（无几何）、`occt`（精确检查点）、`archive`（存档预览）、`mesh`（网格）、`inspected`（旧组件只提供几何量）及 `retained`（上次有效显示，禁止交付）。`workspace` 支持 `{"action":"set_kernel","requireExact":true}`，传 `false` 恢复自动模式。可附 `docId` 和 `ifRevision` 防止覆盖新编辑。
- 自动模式下，`workspace` 打开无后续特征、仅含导入实体且归档至少 8 MiB 的 `.osd` 时，校验通过后返回 `kernel:"archive"` 和 `volumeBasis:"archive"`。总体积来自存档。`inspect` 的 `summary` 提供同一体积来源及各实体的 `measurementBasis`，普通 `mass` 按网格估算。此状态没有本次 OCCT 检查点。`inspect` 的 `rebuild` 返回带修订号的 `nextInspect`，按需调用 `exact` 可复核原始 B-Rep。严格模式、显式重建和精确导出仍使用 OCCT，复杂曲面可能超时。响应不含显示网格或 B-Rep 数据。
- `create_primitive`、`create_feature`、`build_part` 可传 `requireExact:true`。成功后保留严格模式，无法精确重建时取消操作。批处理在提交前对最终历史执行校验，支持 `dryRun:true`。使用 `workspace.rebuild` 或 `force_rebuild` 时检查失败结果中的 `issues` 与 `blockedBy`。
- 用 `inspect` 的 `{"what":"references","kind":"repair"}` 列出绑定，加 `id` 筛选引用方，再加 `source`（绑定的 `from` 值）查询可用目标。支持 `start` 与 `limit`，检查 `truncated`。候选按引用处的历史位置及对象类型筛选。
- `targets[].lineage` 提示候选的历史来源。须从 `targets[].id` 明确选择替代项。参考点有 `kind:"vertex"` 绑定时可重选来源边或可追溯后代边上的端点，`displayBodyId` 用于定位当前可核对的实体。换边和换端点须分开提交。关联投影改用 `sketch` 的 `rebind` 操作。
- 单次修复使用 `manage_feature`，例如 `{"action":"repair","featureId":"sk2","params":{"docId":"part1","revision":5,"replacements":{"oldFace":"newFace"},"preview":true}}`。将示意 ID 和修订号替换为检查结果，确认后用原修订号传 `preview:false`。同一引用方的多个替换同时生效。批处理的操作为 `{"type":"manage_feature","params":{"action":"repair","featureId":"sk2","params":{"replacements":{"oldFace":"newFace"}}}}`，将 `docId`、`ifRevision`、`dryRun` 放在 `build_part` 外层。

#### 草图诊断与批量校验

- `sketch` 的 `diagnose` 可返回逐图元活动度 `mobility`、冲突分组 `conflictGroups`、部分冗余 `partial`。`mobility` 最多返回 16 项，可用 `entityIds` 筛选。`axes:"xy"` 且带 `direction` 表示沿当前切线移动，多个点可能共享同一自由度。请以 `dof` 读取整张草图的自由度。遇到 `diagnosticsLimited` 或 `mobilityTruncated` 时，结果只覆盖部分诊断或图元。
- `inspect` 传 `{"what":"profile","sketchId":"sk2","limit":12}`。省略 `sketchId` 时检查正在编辑的草图。返回普通轮廓提取结果 `extrudable`、`closedProfiles`、`holeCount` 及问题的类型、级别、图元 ID、局部锚点。请检查 `truncated`。曲线交点按采样段计算，文字只统计轮廓。
- `sketch` 的 `add_entities` 整组成功才写入，支持普通实体的 `pts` 和内联轮廓语法。可用 `toggle_construction` 和 `entityIds` 切换构造几何。独立调用 `check_profile` 返回诊断，至多显示 16 项。
- `build_part` 中在 `sketch` 的 `add_entities` 和 `finish` 之间加入 `{"type":"sketch","params":{"action":"check_profile"}}` 可严格校验。遇到错误、警告、截断或缺少闭合区域会失败，默认回滚整批。普通建模允许选择混合轮廓中的可用区域。

用 `sketch` 试算正在编辑的轮廓。`gapTolerance` 默认为 0.1 mm，须大于 0.0001 mm 且不超过 1 mm。

```json
{"action":"repair_profile","params":{"preview":true,"gapTolerance":0.05}}
```

`repair` 中的 `joins`、`maxGap`、`duplicates`、`profiles` 和 `holes` 分别给出重合关系数、最大间隙、转为构造几何的重复图元数、轮廓数和内孔数。`constraints` 和 `construction` 各最多列出 16 个 ID，超出时有 `truncated`。核对后去掉 `preview`，传入试算返回的 `docId`，用 `revision` 设置 `ifRevision`，保留同一公差。整次修复可一次撤销。批处理中在 `check_profile` 前加 `{"type":"sketch","params":{"action":"repair_profile","gapTolerance":0.05}}`，用外层 `dryRun:true` 试算。

仅闭合可唯一配对的开放端点，重复处理限于无保护关系的完全重合直线、圆及圆弧。分叉、自交、部分重叠、求解冲突或修复后仍有警告时请手动处理。

#### 约束诊断与一次性调整

使用 `sketch` 的 `diagnose` 查询当前草图，或传 `sketchId` 检查未在编辑的草图。返回 `status`（under、fully、over、conflict）、`solved`、`dof`、残差、冗余与冲突 ID、关联图元状态和精简的约束行。可用 `dimensionId` 精确查找一项关系或尺寸，或用 `entityIds` 筛选关联行。行、图元和各类问题各最多 64 项，超出时有 `truncated`，不含显示网格。冗余候选受方程排序影响，应按设计意图选择。

以 [双孔板](testdata/r4/constraint-check.osd) 为例，以下每行分别调用一次 `sketch`。带 `repairs` 的 `diagnose` 仅在副本上试算。对正在编辑的草图执行 `repair` 时重新校验，整组一次提交。若存在冲突、未知或重复 ID、内置拐角约束或受配置保护的尺寸，保留原草图。

```jsonl
{"action":"diagnose","sketchId":"sk2","entityIds":["e18","e20"]}
{"action":"edit","sketchId":"sk2"}
{"action":"diagnose","repairs":[{"id":"d24","action":"reference"},{"id":"d25","action":"remove"}]}
{"action":"repair","sketchId":"sk2","repairs":[{"id":"d24","action":"reference"},{"id":"d25","action":"remove"}]}
{"action":"update_dimension","dimensionId":"d23","value":7}
{"action":"diagnose","dimensionId":"d24"}
{"action":"finish"}
```

两线间距在 `inspect.what=sketches` 中附带 `parallelLines` 图元 ID，在 `sketch.diagnose` 中标有 `requiresParallel:true`。若切换为驱动或移除关系会使夹角变为自由量，预览和提交都会提示保留平行关系，或同时将该距离改为参考。

此时 d24 的 `driving` 为 false，测得直径 14 mm。换用 `driving` 操作可把参考尺寸按实测值转回驱动。`build_part` 里可用 `{"type":"sketch","params":{"action":"repair","repairs":[{"id":"$last","action":"reference"}]}}` 转换当前草图最后一项约束，失败按批次回滚。`inspect.what=runtime` 的 `sketchIssues` 和 `sketchDimensions` 指属性管理器中待检查项和可切换的尺寸数。

#### 带尺寸的草图拐角

单次 `build_part` 可以创建、标注并拉伸带圆角及倒角的矩形。以下参数省略外层的工具调用信封。

```json
{"ops":[
  {"type":"sketch","action":"begin","plane":"front"},
  {"type":"sketch","action":"add_entities","entities":[{"kind":"rect","a":[0,0],"b":[80,50]}]},
  {"type":"sketch","action":"add_relation","relation":{"kind":"fixed","a":{"entity":"$1","point":0}}},
  {"type":"sketch","action":"add_dimension","dimension":{"kind":"distance","a":{"entity":"$1","point":0},"b":{"entity":"$1","point":1},"value":80}},
  {"type":"sketch","action":"add_dimension","dimension":{"kind":"distance","refs":["$1","$3"],"value":50}},
  {"type":"sketch","action":"fillet","idA":"$4","idB":"$1","radius":6},
  {"type":"sketch","action":"chamfer","idA":"$1","idB":"$2","d1":7,"d2":3},
  {"type":"sketch","action":"check_profile"},
  {"type":"sketch","action":"finish"},
  {"type":"feature","kind":"extrude","sketchId":"$last","depth":8}
]}
```

- `fillet` 与 `chamfer` 接受图元 ID，或按当前草图图元顺序计数的 `$1`、`$2` 等，含构造几何体。批处理的 `add_dimension` 与 `add_relation` 也可用这些序号。矩形先生成四条边。每次处理拐角会追加连接图元和虚拟交点。两条边必须为可修剪的有限直线，倒角的 `d1` 作用于 `idA`，`d2` 作用于 `idB`。省略 `d2` 会按等距创建，两个距离后续可独立修改。
- `add_relation` 的 `horizontal` 和 `vertical` 可通过 `refs` 传入一条直线或中心线，约束其两个端点。对齐两个已知点时用 `a` 与 `b`。`add_dimension` 的圆弧尺寸使用 `radius`、`diameter` 或 `arcLength`，在 `refs` 传入一个圆弧 ID，`value` 以毫米计。`inspect` 的草图尺寸摘要通过 `arcId` 返回标注所引用的圆弧。
- 用 `add_relation` 的 `coincident` 将端点约束到二维草图原点时，将一个点引用设为 `{"entity":"","point":0}`，另一个设为端点引用。单步和 `build_part` 均支持。
- `add_relation` 用 `pointOnLine` 关联线段，用 `pointOnCircle` 关联圆或圆弧。用 `a` 指定点，在 `refs` 传入目标 ID。`requireTouch: true` 验证接触在所选线段或弧段范围内并保持目标位置，可用 `snapTolerance` 指定接触前允许的最大间隙和端点最大修正距离，单位为毫米。已有约束已确定接触关系时，重复操作不会新增关系。单步和 `build_part` 均适用，批处理可用 `$1` 等图元序号。
- 手动关联实体几何时，`relation.modelEdge` 传入 `{topoId,endpoint?}`，以 `relation.modelEntity` 声明替身 ID，再将该 ID 用在 `refs` 或点引用的 `entity` 中。草图工具的 `anchors`、`inferred` 和端点拖动的 `contacts` 可用 `modelEdge` 直接指定吸附来源。关联构造几何与约束同一次提交，也一起撤销。
- `trim` 接受 `trail`，也可用 `entityId` 和二维 `point` 剪裁指定实体上的一段。批处理中可用 `$1` 等图元序号。剪裁圆弧时保留仍存在的端点关联及半径尺寸。未命中或切口被现有约束恢复时返回错误，草图和撤销记录保持当前状态。
- 剪裁切口上已有的点在线上或圆上关系会转为端点重合，沿用原关系 ID。显式添加相同的重合不会重复提交。两个端点的重合关系可替代已经涵盖的点曲线关系。
- `convert` 可用 `edgeTopoId` 配合 `edgeEndpoint: "start" | "end"` 关联投影实体顶点。省略 `edgeEndpoint` 时转换整条边。可用 `faceTopoId` 转换面边界。单步和 `build_part` 均支持，`inspect` 的草图图元包含所引用的顶点端。
- 桌面视口编辑二维草图时，默认可直接选取与草图平面共面的实体顶点和边。MCP 通过 `sketch action=convert` 按拓扑 ID 显式投影，来源也可以位于草图平面之外。
- `sketch action=add_dimension` 的 `dimension.modelRefs` 可声明最多两个 `{id,edge:{topoId,endpoint?}}`。在 `dimension.refs` 或 `dimension.a.entity`、`dimension.b.entity` 中使用这些 `id`。新引用以关联构造几何与标注一同提交，已有引用会复用。测量固定参考时设置 `dimension.reference:true`。单步和 `build_part` 均支持。
- `inspect` 的 `what:"sketches"` 可按 `sketchId` 过滤。返回的 `corners` 含连接图元 `id`、虚拟交点 `vertex`、两条线及 `dimensionIds`。`dimensions` 给出尺寸类型、数值和可选参考标志。编辑草图时可单独或在批处理中使用 `update_dimension`，传入真实 `dimensionId` 和 `value`。单独调用 `delete_entities` 删除连接图元可还原尖角。关联尺寸会重新指向原直线。修剪冲突、尺寸过大和无效序号在默认批处理中整批回退。
- `distance` 的 `a`、`b` 为点引用。没有 `refs` 时一个空点代表原点，`dir` 可选 `horizontal`、`vertical` 或 `aligned`。一个直线 `refs` 加 `a` 测垂距，两个平行直线 `refs` 测线间距。可传 `reference:true` 创建只读参考尺寸。零件窗口的 `inspect` 使用 `what:"runtime"` 时，`sketchCorners` 与 `cornerDimensions` 统计当前属性面板中的拐角和可编辑尺寸入口。

#### 草图转换引用

- `sketch` 的 `convert` 操作接受 `edgeTopoId` 或 `faceTopoId`。面会转换整组边界。单独调用返回 `createdIds`。可用 `inspect {"what":"sketches"}` 查询图元来源。对已转换的点，`edgeEndpoint` 表示当前边的遍历端，能追踪时另有 `vertexId`。曲线保存起点时返回 `startVertexId`。
- 用 `inspect` 查询 `{"what":"sketches","sketchId":"sk12","kind":"projections"}`，将 `sk12` 换为目标草图。只列出仍保存了投影引用的图元，默认每页 8 项，最多 24 项。沿用 `nextInspect` 的文档与修订号读下一页。返回的 `sketches[0].projections` 不带采样坐标。`id` 和 `kind` 指草图图元，`sourceKind` 和 `edgeTopoId` 指原边。转换顶点时查看 `edgeEndpoint` 和可用的 `vertexId`，转换曲线时查看可用的 `startVertexId`，整面转换还提供 `faceTopoId`。投影记录保留上次保存的来源，遇到 `supportError` 需先检查支撑。断开关联的图元不再列出。
- 在编辑中的草图上用 `rebind`，传 `entityIds:[id]` 和 `edgeTopoId`。指定 `edgeEndpoint:"start"` 或 `"end"` 时，投影点跟随该端点，直线段、圆弧或椭圆弧以该端点为起点。指定曲线方向要求两个端点都有可区分的拓扑名。解除关联用 `detach` 和 `entityIds`。可带 `docId`、`ifRevision`、`sketchId` 检查当前编辑会话。
- 相邻平面分离后，`convert` 可以关联投影两端仍能唯一确定的直边。使用 `inspect what=edges` 返回的完整 `topoId`，包括分支后缀。
- `build_part` 可以按顺序执行 `sketch` 的 `begin`、`convert`、`check_profile`、`finish`，再执行 `feature`，其中 `sketchId:"$last"` 指向当前零件最后创建的草图。批处理失败按默认策略撤销整批。退出草图时如果重建失败，单独调用会保持编辑状态。
- 修复已有草图时，在同一批次执行 `sketch` 的 `edit`（带 `sketchId`）、一次或多次 `rebind` 或 `detach` 和 `finish`。省略 `finish` 会拒绝提交。默认整批提交或回滚，可一次撤销。用批次顶层的 `docId`、`ifRevision` 保护试算结果。
- 不要在批处理中猜测拓扑标识。先用 `inspect` 选择已有的有效源边或面。

#### 历史与依赖

- `inspect {"what":"dependencies"}` 返回显式引用图。指定 `id` 时返回 `node`、直接 `parents` 和全部下游 `dependents`。节点的 `rebuildParents` 和 `rebuildChildren` 另列本次沿面替换历史形成的依赖，删除和压缩的级联范围仍按原始引用确定。检查 `truncated` 和 `limit`。未指定目标的布尔运算由试算验证。
- `manage_feature` 的 `delete`、`suppress`，`sketch` 的 `delete` 和 `ref_geom` 的删除操作如影响关联项会拒绝执行。核对范围后才传 `"cascade":true`。删除影响全部零件配置，压缩作用于当前配置。撤销一次恢复整次操作。`ref_geom` 创建 `kind:"edge"` 的轴时可传 `edgeTopoId` 保存来源。
- `workspace` 的 `rebuild` 复用未变历史，`force_rebuild` 完整重建。零件的 `rebuild` 摘要含复用数 `reused`、求值数 `evaluated`、首个变化特征 `firstChanged`（如有）、显示网格复用标记 `reusedDisplay` 和 `forced`。
- `workspace` 的 `undo`、`redo` 在零件副本上恢复并校验历史，支持 `cancel_rebuild`。只有重建成功且活动文档和修订号仍匹配时才移动历史位置。导入件的历史、`build_part` 试算与保存基线共用只读归档，修改的参数彼此隔离。`save`、备份和 `recover` 仍使用包含完整归档的文档，工具响应只返回摘要。

#### 取消零件重建与检查显示预算

- 零件重建期间，可从另一会话调用 `inspect {"what":"rebuild"}`。如有 `runningRevision`，把它和 `docId` 传给 `workspace`，例如 `{"action":"cancel_rebuild","docId":"part1","ifRevision":5}`。请替换示例值。`cancelRequested:true` 表示已向匹配的任务发出取消请求。未找到任务或活动文档、修订号已变化时返回 `false`。原请求结束后再检查结果。已取消的任务不会写入模型或移动历史位置。该操作不覆盖装配体、工程图或任意批处理。
- `create_feature`、`manage_feature` 的 `update` 以及 `build_part` 的特征计算（含圆角网格布尔运算）及最终 OCCT 校验会响应原 HTTP 请求的取消。取消事务时会回滚本次请求中的改动。
- 在草图编辑期间撤销或重做时，`inspect {"what":"rebuild"}` 仅返回 `docId`、`revision`、`runningRevision`，便于另一个会话取消操作。结束草图编辑后再查询已提交的几何与重建诊断。
- `inspect {"what":"runtime","kind":"progress"}` 返回原生进度窗口的 `visible`，显示时可读 `progress.cancelable`。`inspect {"what":"runtime","kind":"geometry"}` 查询零件或装配体的 `bodyRev`、`paged`、`policy` 和 `estimated`。`policy` 记录 `lightweight`、`memoryMiB` 和 `gpuMiB`，默认预算为 512 和 256 MiB。`estimated` 按共享源统计 `sources`、`triangles`、`memoryBytes` 和 `gpuBytes`，包括尚未加载的源。这是完整显示几何的估算值，不代表进程或驱动实际占用。
- 在树中多选时，视口按整组所需的源几何核算预算，包括尚未请求的页。总量超出任一预算时保留已有可见几何。无头 `--mcp-stdio` 会话默认没有画布，`paged` 为 `false`，仍可查询估算值。
- `estimated.sources` 统计显示网格来源。要确认精确实体数，请查 `inspect {"what":"exact"}` 的 `model.solids`。例如[环形件阵列](testdata/advanced/ring-array.osd)的 100 个实体由两个源网格显示，合计 57,600 个三角形。
- 视口分批传输已离散化的几何，未加载的可见项以包围盒占位。`snapshot` 会拒绝截取缺少可见实体的画面。请在画布上加载可见项或提高预算。MCP 只返回汇总，复测步骤见[高分屏硬件实测](GUIDE.md#高分屏硬件实测)。

#### 配置、方程和设计表

`inspect` 的 `what=design` 返回活动配置 ID、配置列表、变量、可写参数键、当前值和表达式，存在设计意图时同时返回 `intent`。可按 `id`、`featureId` 或 `sketchId` 过滤参数。`id` 可填节点持久 ID，或 `$last`（末项特征）、`$pt1`、`$rp1` 等别名。默认分别返回最多 50 个参数和变量，`limit` 上限 128。两列使用相同的零基 `start`。若有 `nextStart`，原样保留筛选条件，将其作为下一页的 `start`，并带上 `docId` 和 `ifRevision`（上页的 `revision`）。某列先读完时该列返回空数组。打开早期设计表时先核对原参数列，新参考参数取原模型值。只提交改动的单元格。

- 定坐标点提供 `.x`、`.y`、`.z`。边线内点按定义提供 `.distance`（mm）或 `.fraction`（0 与 1 之间）。终点、圆心及相交点的位置由几何决定。距离达到边长时，整次更新失败。
- 基准面提供 `.offset` 或 `.angle`，保留原定义的翻转方向。拉伸 `offsetFromSurface` 用 `.endOffset`，正值提前终止，负值越过目标面。已有拔模的拉伸可用 `.draft`、`.draft2`，角度须在 −45° 与 45° 之间，角度归零后保留配置列。各配置共用同一组支撑与终止引用。
- 简单矩形拉伸提供 `<featureId>.width`/`.height`。单圆拉伸提供 `.radius` 和 `.diameter`，一次只写一项，另一项同步为数值。两者同时驱动会报错。同心双圆拉伸提供 `.outerDiameter`、`.innerDiameter`。
- 单个拉伸使用的透镜或月牙轮廓可提供 `.radiusA`、`.radiusB` 和 `.centerDistance`。前提是两弧仅用两条端点重合约束闭合，允许额外的完整圆孔。投影、块、驱动尺寸、复用草图或按整圆选区建模时请查询实际参数列。修改时固定 A 圆心和 A 到 B 的方向，保留圆孔的中心和半径。三项在同一行中一起求值，两个交点及孔周间隙必须保留。
- 双孔 `.pitch` 保持中点和方向。均布孔组 `.boltCircleDiameter` 保持中心和起始角。单孔的圆周阵列可用阵列 ID 的 `.boltCircleDiameter` 驱动种子孔位置，`.count` 包括种子。具体可写列以当前 `inspect what=design` 为准。

向 `workspace` 传 `action=configure` 和 `params`。其中 `action` 支持 `create`（按 `name` 复制并激活）、`set`（修改活动配置）、`activate`、`delete`（按 `id`）、`rename`、`import_csv`。参数值和变量表达式均为字符串。设置变量为空串可删除变量，参数改成普通数值可解除方程驱动。变量可相互引用，循环、除零或无解会拒绝提交。

在修改前可以调用 `inspect`，把拟提交的 `params` 原样放在 `params.change`，设置 `what=design`、`kind=preview`。下面用[月牙与随动量柱](testdata/advanced/crescent-stop.osd)的「外扩」配置试算。`id` 只筛选结果，不限制一起求值的参数。

```json
{"what":"design","kind":"preview","id":"f12","params":{
  "requireExact":true,
  "change":{"action":"set","parameters":{
    "f12.radiusA":"11","f12.radiusB":"9.5","f12.centerDistance":"13.2"
  }}
}}
```

成功时 `preview=true`、`committed=false`。`name` 和 `configurationCount` 描述试算后的配置。返回的 `docId` 与 `revision` 属于**当前未修改的文档**。这次结果应有两个实体，`volume` 约为 1708.183038 mm³，`deltaVolume` 约为 +404.788080 mm³。`exact` 说明试算体积是否经过 OCCT 重建验证，`deltaExact` 要求原件与试算件都通过。`source` 标明试算来源。可用 `start` 和 `limit` 分页，每次需保留完整变更和原文档的修订条件。无临时配置 ID、原始网格或撤销记录。试算 `import_csv` 时使用 `change.csv` 提供表格内容。

要提交，调用 `workspace`，传 `action=configure`、`params=<上述 change>`、`docId` 和 `ifRevision=<上述 revision>`。试算与提交都可使用 `$last.depth`、`$pt1.z`、`$rp.offset` 等键。若要求精确重建，在两次调用都传 `requireExact=true`（提交时放在顶层）。这一检查只作用于本次操作。文档已处于严格模式时，省略该选项也会执行严格检查。`$opN` 只在 `build_part` 中有效。

**旧版服务**　在 `initialize` 的 `serverInfo.version` 中核对版本。配置试算和单次精确配置提交需要桌面版 3.7.0 或更高。3.6.0 会接受 `configure` 中的 `requireExact`，却不会据此拒绝未通过精确验证的结果。Python SDK 0.5.0 在发送此类写操作前检查版本，无法确认支持时会抛出 `ToolError`。普通配置修改仍可用。

例如将下面的参数交给 `build_part`。原来两圆相距 12 mm，若单独把 A 半径改成 30 mm，会暂时失去交点。通过一个配置操作把两个半径和圆心距分别改成 30、22、26 mm，可以直接得到合法轮廓。

```json
{"ops":[
  {"type":"feature","params":{"kind":"extrude","plane":"front","depth":4,"profile":{"kind":"crescent","a":[-6,0],"b":[6,0],"radius":10}}},
  {"type":"configure","params":{"action":"create","name":"Wide","variables":{"step":"2mm"},"parameters":{"$op1.radiusA":"15*step","$op1.radiusB":"11*step","$op1.centerDistance":"13*step"}}}
]}
```

也可用 `build_part` 将同一变量用于参考点、关联平面和拉伸。初始高度为 8 + 6 − 2 = 12 mm，第二个配置为 10 + 5 + 2 = 17 mm，体积从 480 变为 680 mm³。批处理内可用 `$opN`、`$ptN` 和 `$rpN` 定位参数，单独的 `workspace` 请求请用查询返回的完整参数键。

```json
{"ops":[
  {"type":"ref_geom","params":{"action":"point","kind":"xyz","origin":[0,0,8]}},
  {"type":"ref_geom","params":{"action":"add_plane","base":"Front","pointIds":["$op1"],"offset":6}},
  {"type":"feature","params":{"kind":"extrude","plane":"front","profile":{"kind":"rect","width":10,"height":4},"targetDatumId":"$op2","endCondition":"offsetFromSurface","depth":2}},
  {"type":"configure","params":{"action":"create","name":"装配厚度","variables":{"h":"10mm"},"parameters":{"$op1.z":"h","$pt1.x":"-h","$rp.offset":"h/2","$last.endOffset":"-h/5"}}}
]}
```

以下 `build_part` 操作在一次撤销中生成两种板厚，`$last` 代表当前特征树末尾的特征。

```json
{"ops":[
  {"type":"primitive","params":{"kind":"box","width":30,"height":20,"depth":8}},
  {"type":"configure","params":{"action":"create","name":"厚板","variables":{"板厚":"8mm"},"parameters":{"$last.depth":"板厚*3"},"suppressed":{"$last":false}}}
]}
```

使用 `export` 的 `format=design-csv` 保存设计表，`workspace` 的 `{"action":"configure","params":{"action":"import_csv"},"path":"…/plate-family.csv"}` 读入，或用 `params.csv` 内联文本。表头为 `id,name,active,var:变量名,param:参数键,suppress:特征ID`。新增行留空 id。仅 name 必填，省略 active 列时首行激活，提供 active 列时必须恰好一行 true。未列出的列继承原配置，新行继承当前配置。替换全部行前校验公式、求解尺寸并重建每一行。

试算或提交设计表时，显式传 `requireExact=true` 会逐行检查 OCCT 结果，包含所有未激活的配置。某行压缩了全部实体、缺少可验证的精确结果时，会返回该行名称，整张表保持原样。`build_part` 中的 `configure` 操作从批次顶层读取此选项。只需要查看当前行体积时，试算结果中的 `volume` 和 `deltaVolume` 对应导入后的活动配置。

#### 关键参数约定提示

- **贴面切除默认向实体内部延伸**：在 `create_primitive` / `create_feature` 中，当 `op: "cut"` 作用在已有实体面（`faceTopoId` / `faceIndex` 或基于实体面的草图）且未显式指定 `reverse`（且非 `midplane`）时，默认 `reverse = true`（朝面法向反方向切入实体）。
- **`through: true` 自动推导终止条件**：`create_feature(kind="extrude", through=true)` 无需重复传入 `endCondition: "through"` 或 `depth`。
- **边/面选择器与特征过滤**：`edgeFilter` 支持 `all`、`top`、`bottom`、`vertical`、`convex`、`concave`；`faceFilter` 支持 `top`、`bottom`、`side`；亦可先用 `inspect(what="faces"|"edges", featureId="...")` 按特征精确过滤后获取 `topoId` 传入 `faceTopoIds` / `edgeTopoIds`。`inspect(what="sketches")` 同时返回 `planeXDir` 与 `planeYDir`。
- **文档恢复**　桌面版默认每分钟写入恢复副本，覆盖保存时备份上一版本。用 `workspace(action="settings")` 查询当前间隔和备份开关。`workspace(action="list_recovery")` 返回本机恢复副本的 `entries`，每项含 `id/title/kind/savedAt/backup`。关闭覆盖保存前备份不会删除已有副本。`workspace(action="recover", recoveryId="…")` 在未保存标签中打开选定副本。保存时请指定新路径。标签 ID 为不透明字符串，请使用返回值，跨会话引用依靠源文件路径或嵌入文档。
- **尺寸检查**：`drawing(action="inspect")` 按当前图纸返回视图有效比例与纸面包围框 `bounds=[xmin,ymin,xmax,ymax]`，以及 `dimensions` 摘要，可用 `viewId` 或 `dimensionId` 过滤尺寸。`linked` 随可识别几何更新，`local` 仅跟随视图，`dangling` 表示引用失效，此时省略失效尺寸的数值并返回 `dimensionError`，当前图纸无法导出 SVG/DXF。
- **添加与修复**　`add_dimension` 可在顶层或 `dimension` 内指定 `viewId`。点对 `p1/p2`、圆心 `center`、文字位置 `textPos` 均用纸面毫米，接受 `[x,y]` 或 `{x,y}`。`distance` 是 `linear` 的别名。线性尺寸可关联真实顶点、圆心和圆柱侧视轮廓端点。`reattach_dimension` 传顶层 `dimensionId` 和新 `dimension`，匹配失败时保留原标注。`delete_dimension` 传顶层 `dimensionId`。
- **圆尺寸单位**　`dimension.kind` 为 `diameter` 或 `radius` 时，`modelDiameter`、`modelRadius`、`radius` 三选一。标注 Ø26 时任意比例均可传 `modelDiameter:26` 或 `modelRadius:13`。旧字段 `radius` 使用纸面毫米，在 1∶2 图上应为 `6.5`。默认要求关联到模型圆边，显式 `allowLocalRadius:true` 才允许用纸面半径建立局部标注。

- **工程图自动比例与参数**：`drawing(action="create_from_doc")` 支持 `paperSize`、`orientation`、`scale`、`projectionMethod`（兼容 `first`/`firstAngle`、`third`/`thirdAngle`）与 `includeIso`；当采用默认 `1:1` 比例且零件在所选图幅下会超出图框或与标题栏重叠时，会自动选用合适的标准缩小比例（`1:2`、`1:2.5`、`1:4`、`1:5` 等）。
- **工程图注释坐标格式**　`drawing(action="add_view"|"move_view"|"add_bom")` 的顶层 `pos` 使用数组 `[x,y]`。`add_note` 和 `update_note` 的 `note.pos` 支持 `[x,y]` 和 `{x,y}`。

### 3 个只读资源（Resources）

| URI | MIME | 内容 |
|---|---|---|
| `opensolid://workspace` | `application/json` | 当前打开的全部文档标签、活动文档 ID/类型/标题/单位/修订号、脏状态与撤销/重做状态 |
| `opensolid://document/active` | `application/json` | 活动文档紧凑摘要（特征、草图、参考几何、实体统计、体积与包围盒，无原始顶点数组） |
| `opensolid://document/active/topology` | `application/json` | 活动零件的面组与边组紧凑 `topoId` 描述列表（默认最多 50 项） |

### 1 个内置提示词（Prompt）

- `model_part`（可选参数 `goal`）：向外部 Agent 提供 openSolid 坐标约定与无草图优先建模工作流指南。

---

## 5. 已验证结果与 Token 效率指标

2026-12-24 本地 HTTP 回归中，11 项工具均有简短描述。默认工具清单 8,495 B（上限 8,500 B），初始化 1,373 B（其中说明 1,161 B），合计 9,868 B。零件配置清单 10,219 B（上限 10,240 B），纯文本配置 7 项工具共 6,118 B（上限 6,500 B）。`TestMCPTextWorkflowFromGuide` 读取指南中的 JSON，检查试算、版本保护下的正式提交、厚度、截面积与贴面拾取。

2026-12-12 在 macOS 使用包内 OCCT 组件通过了圆柱 MCP 建模、精确测量、STEP 导出与回读、草图及配合修复、批处理失败隔离、PDF 写入保护。配置和父子关系回归通过，工具数保持 11，工具清单由回归限制在 10240 字节内。

以下是此前版本的测试记录（`desktop/`）。

- **Go 竞态全量测试**：`go test -race -count=1 ./...` 全部通过（`desktop` 17.1s、`internal/cad` 3.9s、`internal/mcp` 1.4s）。
- **前端与打包验证**：`bun run typecheck && bun run build` 通过（产物 `openSolid.app` 约 14.5 MB，`src/mygo.ts` 保持同步）。
- **真实 1206 端口生命周期验证**（针对打包后的 `openSolid.app`）：
  - 启动后约 `109–572ms` 内 `/health` 就绪；
  - 协议版本 `2025-06-18` / `2025-03-26` / `2024-11-05` 协商、`Mcp-Session-Id` 会话创建与 `DELETE /mcp` 销毁后返回 `404` 全部通过；
  - 非本机 `Origin` 与 `Host` 均返回 `403`；SSE 流实时收到 `notifications/resources/updated`；
  - `OPEN_SOLID_MCP_DISABLED=1` 禁用与 1206 端口已占用降级启动均通过；
  - 文档处于未保存脏状态且存在活跃 SSE 流时发送 `SIGTERM`，应用干净退出（退出码 `0`，约 `1.08s`）并立即释放 `1206` 端口。
- **无草图端到端建模验证**：通过 HTTP MCP 对 `127.0.0.1:1206` 零草图构建机械法兰盘（底板 `box` + 圆柱凸台 `cylinder` + 贴面 `through` 通孔切除 + 4× ISO 沉头孔 `hole` + 顶边倒角 `chamfer`），几何检查 `watertight: true`、`openEdges: 0`、`volume: 118341.05 mm³`、包围盒 `[-50,-40,0]..[50,40,36]`；同步验证了 `build_part` 原子回滚（含 `newPart: true` 失败不残留空标签）、撤销/重做、`.osd`/STEP/STL 导出、装配体与工程图 SVG 导出。
- **Token 效率实测（零原始网格泄漏）**：
  - `TestMCPTokenEfficiencyAndBudgets` 实测 `tools/list` 共 11 个工具，占 8435 字节，上限为 8500 字节。加上 `initialize` 合计 9843 字节。`build_part` 可删除既有内容，`export` 可替换目标文件，两者沿用 MCP 默认的 `destructiveHint=true`。
  - 创建一个长方体的 `create_primitive` 响应占 381 字节，约 95 个 token。
  - `inspect(check)` 响应：`256 bytes`（约 `64 tokens`）
  - `inspect(mass)` 响应：`322 bytes`（约 `80 tokens`）
  - `inspect(summary)` 响应：`993 bytes`（约 `248 tokens`）
  - `build_part`（4 步操作）响应：`578 bytes`（约 `144 tokens`）

---

### 高级零件特征、3D 曲线、实体直接编辑与材质/拔模评估（MCP 扩展）

- **`create_feature` / `build_part`**（支持顶层字段或嵌套在 `params` 中传参）：
  - 扫描切除 / 放样切除 / 边界凸台与边界切除：`kind` 支持 `sweep` / `loft` / `boundary`（`op: "boss"|"cut"`，或便捷别名 `sweep_cut` / `loft_cut` / `boundary_cut`），`sweep` 亦可通过 `pathCurveId` 沿 3D 螺旋线/投影曲线/组合曲线扫描。
  - 实体与高级特征：`kind` 新增 `splitLine`（分割线）、`thread`（物理螺旋螺纹：`threadOp: "cut"|"extrude"`, `threadStandard`, `threadSize`, `threadPitch`, `threadStartOffset`, `threadLeftHand`）、`dome`（圆顶：`depth`, `reverse`, `elliptical`, `continuousDome`）、`wrap`（包覆：`wrapType: "emboss"|"deboss"|"scribe"`, `thickness`）、`splitBody`（分割实体：`mirrorPlane`/`faceTopoId`/`sketchId`, `consumeBodies`, `consumeCut`）、`moveCopyBody`（移动/复制实体：`bodyIndices`, `delta`, `rotX/Y/Z`, `copy`, `count`）、`deleteKeepBody`（删除/保留实体：`bodyIndices`, `keepBodies`）、`curvePattern`（曲线驱动阵列：`pathCurveId`/`pathSketchId`, `count`, `distance`, `equalSpacing`, `tangentAlign`）、`sketchPattern`（草图驱动阵列：`sketchId` 或内联 `points`）。
  - 圆角与缩放增强：`fillet` 支持 `filletType: "variable"`（`radiusStart`/`radiusMid`/`radiusEnd`）与 `"full_round"`（3 个相邻面 `faceTopoIds`）；`scale` 支持非均匀缩放（`scaleX`/`scaleY`/`scaleZ`）。
- **`ref_geom`**：
  - `action: "add_curve"`（`kind: "helix"|"projected"|"composite"`）与 `delete_curve` 管理 3D 参数化曲线；
  - `action: "set_material"`（`materialId`，可选 `bodyId`）与 `clear_material` 更新材质、显示和 `inspect(what="mass")` 采用的默认密度。
- **`inspect`（零原始网格输出）**：
  - `what: "curves"` 返回 3D 曲线紧凑摘要（`id`/`name`/`kind`/`length`/`pointCount`/`closed`）；
  - `what: "materials"` 返回 22 种工程材料及当前零件和实体的指定情况。
  - `what: "draft_analysis"`（可选 `normal` 拔模方向与 `angle` 基准角）返回正拔模/需要拔模/负拔模面计数、面积与逐面 `topoId` 角度分类。

---

### 材质查询、预演与导出

`inspect` 的 `what="materials"` 以 `sourceDensity` 单独返回当前有效的源配置密度。目录 `materials[].density` 保持标准值。`what="mass"` 使用源密度时返回 `densityBasis:"source_configuration"`，显式试算密度返回 `override`，多实体分配返回 `per-body`。`ref_geom` 指定或清除整个零件材质会取消源密度，指定单个 `bodyId` 只覆盖该实体。撤销或清除该实体的指定可恢复继承。

把[叶轮视窗 JSON](testdata/advanced/impeller-window.json) 整体作为 `build_part` 的参数，可在新零件中创建并指定 30 个实体的材质。`inspect` 使用 `{"what":"faces","bodyIndex":5}` 可查第一片叶片的两个端面和四个圆柱侧壁。`{"what":"exact"}` 的 `massSource` 应为 `occt_per_body`，总体积约 139816.178 mm³，质量约 0.373515 kg。将[配套零件](testdata/advanced/impeller-window.osd) 重开后可重复核对。

用 `inspect` 查询可用材质和当前修订。`params.category` 可用 `metal`、`plastic`、`glass` 或 `wood`，也可按 `id` 精确查询。省略过滤条件可列出完整目录。材料记录含 `family`、`density`（kg/m³）、颜色、金属度、粗糙度、不透明度和适用的 `transmission`、`ior`、`clearcoat`。可通过 `{"what":"schema","kind":"materials"}` 获取调用示例。

未指定的光学参数会省略。石墨黑 ABS 和蓝色聚碳酸酯带有 `clearcoat`，视口在缺少 `ior` 时用 1.5 计算反射。硼硅玻璃与亚克力使用各自的 `ior` 1.47 和 1.49。通过 `inspect` 的 `what="snapshot"` 和 `source="live"` 可查看桌面版 WebGL 效果。

连续换材时，可把每次 `ref_geom` 返回的 `docId` 和 `revision` 传给截图请求。`live`、`auto` 和 `software` 均核对版本，即使关闭了 `includeMeta`，版本不符时仍会返回 `revision_conflict`。重新读取摘要确认文档后再截图。只需图像时，`includeMeta:false` 可省去包围盒和体积统计。

```json
{"what":"snapshot","view":"top","params":{"source":"live","docId":"d1","ifRevision":5,"includeMeta":false}}
```

```json
{"what":"materials","params":{"category":"glass"},"limit":3}
```

将返回的 `docId` 和 `revision` 代入 `ref_geom` 的版本保护字段。省略 `bodyId` 修改零件默认值。实体指定优先，清除后恢复继承。`bodyMaterials` 使用当前重建的实体编号，持久化使用唯一来源面。若来源面发生一对一替换，材质会跟随新面。来源删除、分裂、合并冲突或历史超出记录上限时暂停应用，`unresolvedCount` 表示暂时无法匹配的指定数。恢复来源特征后重新计算。

```json
{"action":"set_material","docId":"d1","ifRevision":4,"params":{"bodyId":"body1","materialId":"clear_glass"}}
```

在 `build_part` 中将版本保护字段放在顶层。`dryRun` 默认只列出预演结果实际使用或指定的材质。提交时将同一 `ops` 与返回的 `commitGuard` 一并发送。整个批次可一次撤销。

```json
{"docId":"d1","ifRevision":5,"dryRun":true,"ops":[
  {"type":"ref_geom","params":{"action":"set_material","materialId":"brushed_steel"}},
  {"type":"ref_geom","params":{"action":"clear_material","bodyId":"body1"}}
],"inspect":{"what":"materials"}}
```

装配中用 `assembly.properties` 的 `params.material` 填写目录 ID 或完整名称以覆盖实例外观，清空后恢复来源材质。显式 `color` 优先于材质底色。实例密度单独设置。`inspect` 的 `what:"snapshot"` 软件渲染采用简化高光，仅将最近的透明表面和不透明背景合成。需要保留光学参数时，可用 `export` 导出含 `KHR_materials_transmission`、`KHR_materials_ior` 或 `KHR_materials_clearcoat` 的 GLB。响应仅含文件摘要。

```json
{"format":"glb","path":"/path/to/model.glb","docId":"d1","ifRevision":5}
```

### 延伸、等距和解除剪裁

`create_feature` 与 `build_part` 共用 `sourceFeature`，可填写实际曲面 ID 或批处理引用 `$last`、`$op1`。以下参数生成圆形拉伸曲面，将半径从 10 增至 12 mm，向起端延长 5 mm，再加厚 2 mm。最终是外径 28 mm、长度 25 mm 的圆管。

```json
{"newPart":true,"strict":true,"requireExact":true,"ops":[
  {"type":"feature","kind":"surfaceExtrude","plane":"front","depth":20,"profile":{"kind":"circle","radius":10}},
  {"type":"feature","kind":"surfaceOffset","sourceFeature":"$last","distance":2},
  {"type":"feature","kind":"surfaceExtend","sourceFeature":"$last","extendSide":"v0","distance":5},
  {"type":"feature","kind":"thicken","sourceFeature":"$last","thickness":2}
]}
```

- `surfaceExtend` 需要正数 `distance`，`extendSide` 默认 `v1`。拉伸曲面支持 `v0 / v1`，单片样条还支持 `u0 / u1`。距离按正交参数方向的中间等参线弧长计算，并不保证各处等长。
- `surfaceOffset` 需要带符号的 `distance`，绝对值不小于 0.001 mm。适用于解析拉伸、平面填充和未剪裁的单片 C2 样条。连续样条偏移按原控制网与累计法向距离求值。先延伸样条，再偏移。
- `surfaceUntrim` 以 `surfaceTrim` 为源，`count:1` 恢复最后一次剪裁前的边界，`count:0` 或省略表示去掉连续的所有剪裁。无法还原输入文件自带且没有文档历史的孔洞或裁边。
- 用 `manage_feature(action="update")` 调整 `params.distance`、`params.extendSide` 或 `params.count`。单片样条派生面可通过 `inspect(what="surfaces",params={"uv":[0.5,0.5]})` 查询位置、切向和曲率，也可用 `params.boundary={"side":"u0","t":0.5}` 查询边界。指定法向加厚特征 ID 时，`wallPoints` 给出对应两侧点。见[有理圆柱面示例](testdata/advanced/offset-sheet.json)。

### 用基准面或 NURBS 替换端面

`replaceFace` 作用于直壁实体的一个平面端部。用 `faceTopoId` 或 `faceFilter` 选原端面，`bodyIndex` 只限制这一端的选择。在 `plane`、`targetFaceTopoId`、`sourceFeature` 中任选一项指定新的支撑。被替换端面和参考平面可以分属两个实体。批处理可直接引用前面的基准面或曲面。

```json
{"strict":true,"requireExact":true,"ops":[
  {"type":"primitive","kind":"tube","from":[0,0,0],"to":[0,0,10],"outerRadius":10,"innerRadius":5},
  {"type":"ref_geom","action":"add_plane","kind":"normal","origin":[0,0,12],"normal":[0.19,0.08,1]},
  {"type":"feature","kind":"replaceFace","faceFilter":"front","plane":"$op2"}
]}
```

- 平面按无限支撑延伸。`distance` 为沿替换平面法向的有符号偏移，正方向取朝向原端面外侧的一侧。`plane` 可指定标准平面、基准面 ID 或 `$rp1` 等别名。
- [曲面样件](testdata/advanced/replacement-cap.json) 以 `sourceFeature` 消耗单片未剪裁 NURBS。控制网沿原端面法向投影后需为单调平行网格，权重可分离。`distance` 沿原端面外法向，整片控制网的高度范围不得越过侧壁下界。需要严格 B-Rep。
- 用 `manage_feature(action="update")` 修改 `params.distance` 或切换来源。可在配置、方程中引用 `<特征 ID>.replaceOffset`。`inspect(what="references",kind="history",id="<原面 ID>")` 可以取得 `replaced` 记录和新面 ID。老面上的引用仍须按各自作用的历史阶段解析。

### 使用原有面直接修改实体

用 `inspect(what="faces")` 获取实体索引和面 ID。`create_feature` 或 `build_part.ops` 中的 `type:"feature"` 接受 `faceTopoIds` 或 `faceFilter`，以及可选的 `bodyIndex`。过滤器会选中范围内的所有匹配面。下列参数分别演示加高正面、将孔向右移动 8 mm 并将直径放大 2 mm、补平一个孔。示例面 ID 需要换成当前模型的实际值。

```json
{"kind":"moveFace","faceFilter":"front","distance":4,"requireExact":true}
```
```json
{"kind":"moveFace","faceTopoIds":["import:face6"],"distance":-1,"delta":[8,-4,0],"requireExact":true}
```
```json
{"kind":"deleteFace","faceTopoIds":["import:face6"],"requireExact":true}
```

`distance` 的正方向为实体外法向。`delta` 使用模型坐标，单位 mm。平面取法向投影，完整圆柱壁可横移或改变半径。删除并修补仅接受独立直通孔、平底盲孔或实心圆柱凸台的完整圆柱壁。多层沉孔、断开的面、相交孔和含过渡面的端口不能作为一个完整孔删除。指定 `requireExact:true` 时，OCCT 不能验证结果会使操作失败。

`inspect(what="features")` 给出 `faceTopoIds`、移动距离及向量。可用 `manage_feature(action="update",featureId="…",params={"distance":0.5,"delta":[-10,3,0]})` 修改移动面。设计表以 `<featureId>.moveOffset`、`.moveX`、`.moveY`、`.moveZ` 传递带符号的长度。参见[配置驱动孔位](testdata/advanced/direct-faces.json)。

### 专业机械设计

以下示例沿用现有工具。尺寸用 mm，角度用度。几何 ID 随文档而异，请从当前文档的 `inspect` 或 `assembly` 查询结果中取值。可用 `inspect {"what":"schema","kind":"plastic"}` 查参数，也可查询 `sheet`、`wall`、`weldBead` 或 `motion_study`。钣金操作见[成形与展开](#钣金折弯圆孔与展开)。

#### 角焊缝

在两相邻平面的内角选择两个面 ID，将下列参数传给 `create_feature`。面 ID 来自[断续焊样件](testdata/mechanical/stitch-weld.osd)的两个方管。样件已带有此焊缝，试建前先回退该特征，或直接编辑已有的 `f6`。

```json
{"kind":"weldBead","faceTopoIds":["f5:wm1:side:0:1","f5:wm2:side:0:3"],"params":{"weldLeg":4,"weldLength":10,"weldPitch":18,"weldOffset":3}}
```

每段为直线三角截面实体。`weldOffset` 为起端留空，`weldEndOffset` 为末端留空，`reverse:true` 从另一端起算。`weldPitch` 为起点间距，非零时必须大于单段长度。只建立能完整落在两面的焊段，最多 128 段，焊脚跨孔或越界会拒绝。该例得到三段共 30 mm。`inspect {"what":"cut_list"}` 使用 `weldLengthMm` 单独汇总。用下列 `manage_feature` 参数改为连续焊，从距端部 2 mm 处焊到另一端。

```json
{"action":"update","featureId":"f6","params":{"weldment":{"weldLeg":3,"weldLength":0,"weldPitch":0,"weldOffset":2}}}
```

`weldLeg` 沿第一个选面，`weldLeg2` 沿第二个选面，后者省略或为 0 时采用等焊脚。指定 `weldThroat` 则按实际夹角求两个相等的焊脚，此时不能同时指定非零焊脚。切换尺寸方式时请将原方式的字段设为 0。以下两组 `manage_feature` 参数可在样件上依次应用。

```json
{"action":"update","featureId":"f6","params":{"weldment":{"weldLeg":3,"weldLeg2":4,"weldThroat":0,"weldLength":0,"weldPitch":0,"weldOffset":3,"weldEndOffset":7}}}
```

```json
{"action":"update","featureId":"f6","params":{"weldment":{"weldLeg":0,"weldLeg2":0,"weldThroat":3,"weldOffset":3,"weldEndOffset":6,"weldLength":10,"weldPitch":18}}}
```

用 `inspect {"what":"cut_list"}` 查看焊缝行的 `weldSection`。`leg1`、`leg2`、`throat` 以 mm 计，`areaMm2` 为截面积，`angleDeg` 为截面夹角。第一组的喉厚为 2.4 mm、焊长 40 mm。第二组共两段，截面积 9 mm²、焊长 20 mm。几何喉厚按根部到两焊趾连线段的最短距离计算，不含熔深。

#### 塑料件与壁厚

下例为 `build_part` 的单步操作，创建带四条径向支撑筋的中空螺丝柱。若要合并到已有实体，在特征参数中加上平面 `faceTopoId`。使用 `create_feature` 时可将 `plastic` 放在 `params` 内。位置 `x,y` 相对支撑面局部包围框中心，未选择面时相对前视基准面原点。`rotation` 为平面内旋转角。

```json
{"ops":[{"type":"feature","params":{"kind":"plastic","plastic":{"kind":"boss","bore":3,"height":7.5,"thickness":1.25,"nominalWall":2.5,"ribCount":4,"ribLength":4,"ribThickness":1.25,"rotation":45}}}]}
```

| `plastic.kind` | 除 `thickness`、`nominalWall`、`height` 外的尺寸 |
| --- | --- |
| `boss` | `bore` 为底孔直径，外径等于孔径加两倍柱壁厚。可设 `ribCount` 为 1 到 12 的整数，需同时给出筋厚 `ribThickness` 和从外圆量到筋端中心的长度 `ribLength` |
| `rib` | `length` 为筋长，`draft` 为单侧拔模角，范围 0° 到 20° |
| `snapHook` | `width`、`hookDepth`、`hookHeight`、`leadAngle` 分别为宽度、扣合量、钩端高度和导入角 |
| `lip`、`groove` | `length`、`width` 和可选的外圆角 `cornerRadius`。凹槽必须有支撑面，`clearance` 是单侧间隙 |

带筋柱的筋与柱等高，首条取 `rotation` 指定的局部方向。多条均布时 `inspect` 的 `features` 结果含 `ribSpacingDeg`，`plasticRules` 中的 `ribRatio` 是筋厚除以名义壁厚，`ribReach` 是轴心至筋端中心的距离。用 `manage_feature` 的 `params.plastic` 局部更新尺寸。传入 `{"ribCount":0}` 会同时移除支撑筋及其尺寸。`inspect` 的 `what:"features"` 返回 `plastic` 和 `plasticRules`。下例在 `inspect` 中测量指定实体面，请将 ID 替换为当前面的拓扑 ID。

```json
{"what":"wall","params":{"faceTopoId":"f15:cap_top","minimum":2,"maximum":4,"samples":128}}
```

结果含有效数 `accepted`、剔除数 `rejected`、均值 `mean`、超出上下限的数量 `thin` 和 `thick`、极值点 `thinnest` 和 `thickest`。按网格面面积分配 1 到 512 个采样点，默认 128 点。取沿内法线第一次出射距离，对壁法线偏角大于 20° 时剔除。该方法不能保证找出全件最薄处。

单实体可直接检查整个零件。多实体时还要给出目标实体上任意面的 `faceTopoId`。

```json
{"what":"wall","params":{"wholeBody":true,"minimum":2,"maximum":4}}
```

整实体模式默认 512 点。`measuredFaces` 是存在有效测点的面数。若射线中点附近有更薄的截面，该射线计入 `obstructed` 和 `rejected`。因此在薄板上，沿侧面测得的板长通常不会算作壁厚。极值包含来源 `faceTopoId`，不返回测点云。

#### 传动与运动研究

传给 `assembly` 的 `action:"mate"` 或 `"update_mate"` 应带有 `refA`、`refB`。下表中的参数放在 `params.transmission` 内，传动比和升程自动计算，省略 `value`。

| `mateKind` | `transmission` 示例 | 约束与读数 |
| --- | --- | --- |
| `belt` | `{"diameterA":28,"diameterB":56}` | 两平行转轴，`flip:true` 表示交叉。角速度比的绝对值为 A、B 节径之比 |
| `chain` | `{"teethA":24,"teethB":12,"pitch":6.35}` | 两平行转轴，同向，齿数为 3 到 5000 的整数。按齿数比驱动，建议偶数节数需另校核张紧量 |
| `cam` | `{"lift":10,"lobes":1,"phaseDeg":0,"riseDeg":120,"dwellDeg":60,"returnDeg":120}` | A 为转轴，B 为与其垂直的直动方向。每周期为推程、远休止、回程、近休止。可指定 `camLaw`，默认简谐 |

皮带和链条的中心距必须大于两节圆半径之和。`drive.path` 返回中心距、包角、节线长，链条还给出建议节数和对应长度。先用普通配合支撑各轴。用 `drive_mate` 对输入端增加角位移时，求解器同步传播各级旋转和从动件行程，并检查已有配合与限位。

凸轮的 `transmission.camLaw` 可选 `harmonic`（简谐）、`cycloidal`（摆线）、`poly345`（五次多项式）、`poly4567`（七次多项式）。省略时用简谐。显式给出该字段的配合随装配保存为 v13。`lobes` 为每转 1 至 32 个周期，各段角度与相位都以单周期 360° 表示。推程、回程均至少 1°，远休止非负，三者之和不超过 360°，缺省为 180°、0°、180°。改变运动规律不会生成或替换实体轮廓。

用 `inspect {"what":"schema","kind":"cam_curve"}` 查询参数。以下 `assembly` 请求在未选参考时也可试算，`flip` 反向时行程、速度与加速度变号。`rpm` 为正数，范围 0.001 到 6000，默认 60。

```json
{"action":"cam_curve","params":{"transmission":{"lift":10,"camLaw":"poly345","riseDeg":90,"dwellDeg":60,"returnDeg":120},"rpm":30,"limit":3}}
```

返回每周期主动轴转角 `degrees`、周期 `period`（s）、速度峰值 `peakSpeed`（此例 37.5 mm/s）、加速度峰值 `peakAcceleration`（约 230.94 mm/s²）和 `accelerationJump`。`points` 每页 1 至 16 行，默认 4 行，用 `nextStart` 续取。行程相对轴角 0°。在加速度突变处，`incomingAcceleration` 为轴角增大到交界前的值，`acceleration` 为交界后的值。用 `export` 导出所有非等间距采样点时去掉分页参数。

```json
{"format":"cam-csv","path":"cam.csv","params":{"transmission":{"lift":10,"camLaw":"poly345","riseDeg":90,"dwellDeg":60,"returnDeg":120},"rpm":30}}
```

**马达与运动研究**

1. 用 `workspace {"action":"new","docKind":"driveTrain"}` 创建联动样件。用 `assembly {"action":"inspect"}` 查看驱动配合和已保存的 `study`。
2. 用以下 `assembly` 参数读取第 6 通道，首行对应 1 秒时凸轮从动件的 10 mm 升程。查询不提交位姿。

   ```json
   {"action":"motion_study","params":{"channel":6,"start":30,"limit":3}}
   ```

3. 下列 `assembly` 参数保存一个马达。负转速表示反转。`constant` 为恒速，`smooth` 为余弦平滑启停，`oscillate` 为一次往复。时长 0.05 到 600 秒，采样率 1 到 120 帧/秒。采样间隔至少 4 个、至多 1200 个，包含起止帧。

   ```json
   {"action":"motion_study","params":{"mode":"save","study":{"mateId":"m15","driver":"A","profile":"constant","rpm":30,"duration":2,"fps":30}}}
   ```

4. 使用 `export` 的 `format:"motion-csv"` 和绝对 `path` 导出已保存研究的全部通道。要把第 30 帧的位置提交给模型，用 `assembly {"action":"motion_study","params":{"mode":"apply","frame":30}}`，可一步撤销。`mode:"remove"` 只删除研究定义。

分段速度曲线使用 `profile:"keyframes"` 和 `study.keys`。2 至 32 个节点均需填写 `time`（秒）和 `percent`（相对带符号 `rpm` 的 −100 至 100，至少一个非零）。首末时刻为 0 和 `duration`，相邻节点至少相隔 0.0001 秒。速度线性插值。保存该定义至少使用装配格式 v12。其他曲线不传 `keys`。

下面的 `assembly` 示例可用于联动装配。预览第 10 帧时，马达在 1.25 s 反向，返回 `[1.25,157.5,0,-720]`。每个转速过零点都参与行程限位检查。导出的等间隔帧不额外插入极值点。

```json
{"action":"motion_study","params":{"study":{"mateId":"m15","driver":"A","profile":"keyframes","rpm":30,"duration":2,"fps":8,"keys":[{"time":0,"percent":0},{"time":0.5,"percent":100},{"time":1,"percent":100},{"time":1.5,"percent":-100},{"time":2,"percent":0}]},"channel":0,"start":10,"limit":1}}
```

预览默认返回 8 行，每次最多 32 行。`channel` 与 `start` 均从 0 开始，按 `nextStart` 续取。每行依次为时间、位置、速度、加速度，单位见 `columns`。马达角是从当前位姿起算的增量，配合读数为连续角度或直线行程，`analytic:true` 表示马达或逐帧核实的传动关系使用解析导数，`false` 表示由位置差分估计。请关注 `warning` 并核对采样率。结果不含碰撞检测、力或载荷。

### W3-A 焊件（Weldments）、结构型材库与工程图切割清单（MCP 扩展）

`structuralMember` 可直接用 `pathPoints3d` 按世界坐标给出连续折线，系统保存其三维草图。下例给出 300 mm 和 200 mm 两段中心线。40×40×3 方管斜接后，最长边分别为 320 mm 和 220 mm，两件总体积为 222000 mm³。运行后可用 `inspect what=cut_list` 查看构件编号，再用 `weldmentTrim` 选择构件。`inspect what=schema` 支持结构构件、剪裁、端盖和角撑板。

```json
{"strict":true,"requireExact":true,"ops":[
  {"type":"feature","kind":"structuralMember","pathPoints3d":[[0,0,0],[300,0,0],[300,200,0]],"standard":"GB","profileType":"square_tube","profileSize":"40x40x3","cornerTreatment":"end_miter"}
]}
```

[混合型材示例](testdata/advanced/weldment-stock.json) 可作为 `build_part` 参数。`inspect` 和 `export` 均可复用同一组 `params.stock`。不传 `stock` 输出切割清单，传入后输出直材排料。以下是相应的两次调用参数。

```json
{"what":"cut_list","params":{"stock":{"lengths":[600,1000],"kerf":3,"endTrim":5,"allowance":2}}}
```

```json
{"format":"cut-csv","path":"/tmp/saw-plan.csv","params":{"stock":{"lengths":[600,1000],"kerf":3,"endTrim":5,"allowance":2}}}
```

每根采购料两端各留 `endTrim`，每件加 `allowance` 并预留一道 `kerf`，含最后一件。单位 mm，原料向下、尺寸及余量向上取整至 0.001 mm。`from`、`to` 是从原料端部计量的毛坯区间。排料按材质和型材分组，先最小化采购总长，再最小化根数。每组最多 24 件时在共享搜索预算内尝试穷举，未证明最优时 `optimal:false`。每次可处理 4096 件、16 种采购长度。`start` 和 `limit` 对排料结果按原料根数分页，汇总数值对应全部原料。`excluded` 计入端盖、角撑板、曲线件等未参与排料的件数。示例中采购 2400 mm、成品 1575 mm、工艺损耗 70 mm、余料 755 mm。

- **`create_feature` / `build_part`**（全部参数均支持顶层或 `params` 对象，`tools/list` 仍严格保持 11 个工具且 `<= 10,240` 字节）：
  - `structuralMember` 沿 `pathPoints3d`、`sketchId` 或 `sketchIds` 生成独立构件，可指定 `segmentIds`、`rotationDeg`、`locateOffset`、`mirrorProfile`、`cornerTreatment` 和 `weldGap`。`standard` 可选 GB、ISO、DIN、ANSI 或 CUSTOM。可用 `inspect what=weldment_profiles` 并在 `params` 指定 `standard`、`profileType`、`size` 查单个截面，省略 `size` 时按 `start`、`limit` 分页。
  - `CUSTOM` 的 `profileSize` 单位为毫米。`square_tube`、`rect_tube`、`angle_iron` 使用宽×高×厚，`round_pipe` 用外径×厚，`c_channel`、`i_beam` 用高×翼缘宽×腹板厚×翼缘厚。`round_bar` 和 `flat_bar` 分别用直径和宽×高。`x` 或 `×` 均可作为分隔符。
  - **`weldmentTrim`（剪裁/延伸）**：将 `targetBodyIds`/`targetBodyIdxs` 剪裁或延伸至 `toolPlane`、`faceTopoIds` 或 `toolBodyIds`/`toolBodyIdxs`（`trimType: "end_trim"|"end_miter"|"end_butt1"|"end_butt2"`，`allowExtension`、`weldGap`），自动更新构件切割长度与端面角度。
  - **`endCap`（顶端盖）**：在管端面（`faceTopoIds` 或 `memberId`/`bodyIndex` 搭配 `capEnd`）添加 `capDirection: "outward"|"inward"|"internal"` 封盖板，支持 `thickness`、`thicknessRatio`（0–1）/ `insetOffset` 以及 `cornerTreatmentCap: "none"|"chamfer"|"fillet"` + `cornerSize`。
  - **`gusset`（角撑板）**：在两个相邻结构平面（`faceTopoIds`）之间创建 `gussetProfile: "triangular"|"polygonal"` 加强筋板，支持 `d1`/`d2`/`d3`/`d4`、`thickness`、`thicknessSide: "both"|"inner"|"outer"` 与 `location: "start"|"mid"|"end"` + `locationOffset`。
- **`inspect`（零原始网格输出）**：
  - `what: "weldment_profiles"` 返回内置 ISO/GB/ANSI/DIN 名义截面目录（截面积与理论线重）；
  - `what: "cut_list"` 返回自动按型材、精确切割长度、端面角度与材质分组的焊件切割清单（`itemNo`、`quantity`、`description`、`lengthMm`、`angle1Deg`、`angle2Deg`、`material`、`unitMassKg`、`totalMassKg`）。
- **`drawing`**：
  - `action: "cut_list_table"` 在 `.osdrw` 工程图上插入关联零件的**焊件切割清单表**（`viewId`, `pos`），支持完整 **SVG、UTF-8 R2007 DXF 与矢量 PDF** 导出。

---

### 视觉快照（`inspect(what="snapshot")`）与 Token 效率优化（2026-12-13）

- **推荐交互工作流**：默认推荐**逐步增量建模**（`create_primitive` / `create_feature` / `sketch`），每一步即时更新桌面端实时 3D 视口并可通过 `inspect(what="snapshot")` 进行视觉检验；仅在需要紧密耦合的原子事务时使用 `build_part`。
- **视觉图像快照 `inspect(what="snapshot")`**（兼容别名 `screenshot` / `image` / `render`）：
  - 返回标准 MCP `image` 内容块（Base64 编码）+ 可选紧凑文本元数据（`view`, `width`, `height`, `bytes`, `renderer`, `docId`, `docType`, `revision`, `bodyCount`, `volume`, `bounds`），绝不在 `structuredContent` 中重复编码图像数据。
  - 参数（均支持顶层或 `params` 对象）：
    - `view`：`iso`（默认）、`current`（实时视口当前视角）、`front`、`back`、`top`、`bottom`、`right`、`left`、`trimetric`、`multi`（2×2 四视图拼图，默认 `ISO | FRONT / TOP | RIGHT`，开启国标习惯时侧视为 `LEFT`）、`section`（剖视图，可配 `normal` 与 `origin`）。
    - `width` / `height`：默认单视图 `640×480`、四视图 `800×600`（范围 `[160, 1280]`）。
    - `format`：`jpeg`（默认，约 14–30 KB）、`png`、`webp`（实时 WebGL 视口支持；无头模式自动回退 `jpeg`）；`quality`：`30..95`（默认 `80`）。
    - `keepCamera`：实时 GUI 捕获后是否保留新视角（默认 `false`，捕获后自动恢复用户原相机姿态）。
    - `source`：`auto`（默认：有桌面窗口时调用 `window.__openSolidCapture` 捕获实时 WebGL/SVG 视口，无头或未就绪时自动回退纯 Go 光栅化渲染器）、`live`、`software`。
    - `includeMeta`：默认 `true`。
- **Token 效率与易用性优化**：
  - `initialize.instructions` 精简为紧凑结构化指令（`7,690B → 1,337B`，**-82.6%**）；握手总大小（`initialize` + `tools/list`）从 `16,112B` 降至 `9,554B`（**-40.7%**）。
  - `mcp.JSONResult` 默认不再在 `structuredContent` 中重复输出整份 JSON（工具未声明 `outputSchema`），单步建模响应从 `~620–675B` 降至 `~319B`（**-51%**）。
  - `inspect(what="weldment_profiles")` 支持 `standard` / `profileType` / `limit` 过滤；`inspect(what="materials")` 支持 `category` / `limit` 过滤；`inspect(what="features"|"mass"|"measure")` 省略无意义零值/空字段。
  - `workspace(action="new")` 支持 `title` / `name` 自定义新建文档标题；`create_feature(kind="hole")` 的 `holeType` 兼容 `simple` / `drill` / `plain` / `cbore` / `csink` / `tapped` 等常见别名并在非法值报错中列出合法枚举。

---

## 6. 持续维护规范（强制执行）

**后续凡是对 openSolid Desktop 进行任何建模内核、服务接口或文档能力变更，都必须同步适配 MCP 层，避免桌面能力与 AI Agent 能力脱节：**

1. **新增或修改 CAD 特征 / 参数 / 装配 / 工程图 / 导出能力时**：
   - 同步更新 `desktop/mcp_server.go`（工具/资源 schema 与摘要结构）、`desktop/mcp_modeling.go`（无草图映射与 `build_part` 批处理支持）或 `desktop/mcp_tools.go`（对应工具处理逻辑）。
   - 若修改了 `Solid` 的任何导出方法签名，同时执行 `bun run generate` 同步 `desktop/src/mygo.ts`。
2. **保持无草图优先与 Token 效率红线**：
   - 优先扩展现有 11 个高杠杆工具的 `action`/`kind` 枚举，不要无节制堆砌大量零散工具。
   - **严禁**在任何 MCP 工具或资源响应中输出原始网格顶点、法线、索引或三角片数组。
   - 所有新增建模特征都应尽量提供无草图（inline profile / primitive / 拓扑过滤）调用路径并接入 `build_part`。
3. **测试与文档同步更新**：
   - 在 `desktop/mcp_test.go`（以及协议变更时在 `desktop/internal/mcp/server_test.go`）补充对应自动化测试，确保 `go test -race ./...` 全部通过。
   - 同步更新本文件（`desktop/MCP.md`）中的工具参考与能力说明。

### 拉伸和旋转选区

`inspect({"what":"sketches"})` 的 `contours` 列出区域的 `id`、嵌套层级 `depth` 和净面积 `area`（mm²）。内层区域的 `parentId` 指向直接外层。由直线、圆弧、圆及椭圆割线分出的区域还可返回 `sourceIds`。用区域 ID 引用完整边界，源图元 ID 仅用于核对。

`create_feature` 和 `build_part` 的非薄壁 `extrude` 与 `revolve` 都支持以下两种选择方法。

- `contourIds` 可传多个区域 ID。同一草图的相邻选区合并后去除公共边。跨草图时把其他同平面草图的 ID 放入 `profileSketchIds`，各草图的材料区域不得相交或相切。旋转轴 `axisEntityId` 来自主草图，选取局部直线后仍使用原轴的完整方向。
- `contourPoints` 接受 1 至 2048 对草图局部坐标 `[[x,y],...]`，单位为 mm。选择包含该点的最内层解析区域。点落在边界、轮廓之外或重复命中同一区域时会拒绝操作。仅限单草图，可使用内联 `profile`，不得同时指定 `contourIds`、额外截面草图或 `regions`。创建时会将点解析为持久标识，后续重建跟随标识。`inspect` 的 `what="features"` 返回保存的 `contourIds`。

`contourPoints` 也可选取单条抛物线、有理二次曲线或椭圆弧与弦闭合的区域，以及中心点圆弧槽。短弧和大于半圈的椭圆弧均按原始曲线判断，点选不能落在曲线或弦上。

在同一草图中用一条非构造直线切开一个完整椭圆，线段须覆盖两个交点。任选一侧即可按椭圆弧与弦重建，选中两侧则恢复完整椭圆。旋转时可直接引用这条割线作为轴。相切割线、部分样条和带孔的椭圆弓形尚不支持。

省略选区时，普通草图按包含层级自动填充，同一层的相邻分区共用一圈外边界。独立的闭合椭圆和样条可用作外环或孔。对于内联截面，未指定选区时 `holes` 应为外轮廓中的独立闭环。显式选区时可以用它提供参与分区的其他轮廓。下例选中两个半径 5 mm 的圆的交集，拉伸 3 mm。体积应为 `3 × (50 × acos(0.6) − 24)` mm³。

```json
{"newPart":true,"requireExact":true,"ops":[{"type":"feature","params":{"kind":"extrude","plane":"front","depth":3,"profile":{"kind":"circle","center":[0,0],"radius":5},"holes":[{"kind":"circle","center":[6,0],"radius":5}],"contourPoints":[[3,0]]}}]}
```

无草图调用可用 `inner` 选主草图第 1 层区域，用 `outer` 选第 0 层区域。以下参数在已有实体上切除中心圆，改为 `["outer"]` 可切除外环。

```json
{"kind":"extrude","op":"cut","attach":"top","depth":5,"profile":{"kind":"circle","radius":10},"holes":[{"kind":"circle","radius":4}],"contourIds":["inner"]}
```

### 倾斜终止、拔模与缩放

`extrude` 可用 `targetFaceTopoId` 和 `endCondition:"upToSurface"` 指定倾斜终止平面。使用 `"offsetFromSurface"` 时，`depth` 是沿终止平面法向留出的距离。椭圆、闭合样条、二次曲线加弦和圆弧槽支持单向、无拔模、非薄壁拉伸。只有整个轮廓位于终止面起始侧时才能完成。可用 `inspect what:"features"` 核对 `targetFaceTopoId` 与原始目标面的 `targetPlane.point`、`targetPlane.normal`。

[圆弓拔模示例](testdata/advanced/arc-draft.json)可直接作为 `build_part` 参数。半径 10 mm 的半圆截面内有一个半径 2 mm 的圆孔，拉伸 5 mm，拔模角为 8°，预期体积约 835.30741 mm³。也可对圆和割线使用 `contourPoints` 选单侧后设置 `draft`。单条圆弧可与 1 至 32 条直边围成凸轮廓，允许平行端面和完整圆孔。不要把圆弓当作内孔。

用 `inspect {"what":"schema","kind":"crescent"}` 查看月牙轮廓参数。给 `create_feature` 或 `build_part` 的 `feature` 操作传 `"profile":{"kind":"crescent","a":[-6,0],"b":[6,0],"radius":10}`，即可从圆盘 A 中减去圆盘 B。可另给 `radius2` 指定 B 的半径。交换两圆及其半径保留另一侧。需要两个相交且交点可区分的圆，过近、内含、相切、孔尖封闭或圆孔穿壁均会被精确拔模拒绝。

- [双向月牙](testdata/advanced/crescent-split-draft.json)向两侧分别拉伸 5 mm 和 3 mm，两段斜率分别为 0.2 和 0.1，含半径 2 mm 的偏心孔，体积约 1920.926116 mm³。
- [斜截月牙](testdata/advanced/crescent-inclined-draft.json)用三个参考点建立平面 `z + 0.2y = 5`，首个凸台以 `targetDatumId` 终止于该面，体积约 1267.582554 mm³。可用 `upToSurface`、`offsetFromSurface`，或让 `upToNext` 对已有实体寻找可覆盖完整截面的平面。
- [月牙与随动量柱](testdata/advanced/crescent-stop.osd)带三行配置。查 `inspect what=references` 获取弧上点的 `startVertexId` 和 `distance`，查 `inspect what=design` 获取各配置 ID。在 `workspace` 中用 `configure` 切换，检查量柱特征的 `stopDepth.atOrigin`。经过验证的两锥交线会提供 `ellipseArc`。沿边定位时用命名端点及弧长，`inspect what=edges` 的 `length` 保留四位小数。精确测量请用 `inspect what=measure`。

使用 `sketch` 的 `add_entities` 也可以直接绘制普通弧，`pts` 顺序为第一圆心、第二圆心、公共交点。可选的 `dimensions` 把两个半径作为驱动尺寸加入草图。下例需已进入草图。

```json
{"action":"add_entities","entities":[{"kind":"crescent","pts":[{"x":-6,"y":0},{"x":6,"y":0},{"x":0,"y":-8}],"dimensions":["radius","radius2"]}]}
```

[带偏心孔的透镜拔模](testdata/advanced/lens-draft.json)可直接交给 `build_part`。在 `profile` 中用 `{"kind":"lens","a":[-6,0],"b":[6,0],"radius":10}` 取两圆盘的相交部分。`a`、`b` 是两个圆心，`radius` 是第一半径，第二半径 `radius2` 默认与第一半径相同。两圆必须有两个独立的交点。示例另带半径 1.4 mm 的圆孔，拉伸 5 mm，拔模 8°，精确体积约 497.28630 mm³。

可改用 `profile.kind="chain"` 或在现有草图上用 `contourPoints`，选择含至少两段凸圆弧的闭合截面。多弧拔模允许最多 32 条直边与圆弧，角点须严格凸且不相切。可带完整圆孔，支持平行端面和单向倾斜终止。薄壁、通孔式无限拔模、角点消失或孔穿出外壁会被拒绝。`inspect what="edges"` 返回的两条相对交线带有不同的 `@j+`、`@j-` 后缀，测量和曲面混接应使用完整的 `topoId` 与 `supportFaces`。用 `inspect what="features"` 可核对 `draft` 和 `midplane`。

[倾斜面透镜](testdata/advanced/lens-inclined-draft.json)先创建法向沿 `[0,0.2,1]` 的底板，再用 `upToNext` 把带圆孔的透镜拔模并入底板。OCCT 核对整张终止面及体积，样例总体积约为 3076.244342 mm³。也可用 `targetFaceTopoId` 指定 `upToSurface` 或 `offsetFromSurface`。新切换至偏移终止时，未指定的 `depth` 为零。倾斜终止仅支持单向，整段必须能验证侧壁、交线和孔间隙。

[双孔斜面透镜](testdata/advanced/lens-inclined-pilots.json)使用法向为 `[0,0.4,1]` 的底板、斜率 0.2 和位于不同高度的两处圆孔。每个孔按自身与端面的交线检查，合并体积约 3155.195679 mm³。将第一孔半径从 0.95 mm 缩小到 0.76 mm 会使孔尖恰好落在端面上，整批拒绝。单段和双段拔模也会检查孔间及孔壁间隙。

独立保留该凸台时，`inspect what="edges"` 中已验证的斜截边类型为 `ellipseArc` 或 `ellipse`。可读取 `length`、`center`、`normal`、`majorRadius` 和 `minorRadius`。用 `inspect what="select" kind="edge"` 配合 `params.geometry="ellipseArc"` 和 `furthest` 寻找某方向的最远弧线。对已验证的截线会在真实弧段内求极值，结果给出长轴方向 `majorAxis`。用 `ref_geom action="point" kind="center"` 取椭圆中心。两端唯一命名的 `ellipseArc` 还可用 `kind="edge"` 与 `datum.fraction` 指定弧长比例。完整椭圆没有固定接缝，不能指定比例。

[双向拔模与随动量柱](testdata/advanced/draft-gauges.osd)是可打开的零件文件。在 `inspect what="features"` 中可看到后两个拉伸的 `targetVertexId` 和 `stopDepth`。按首个特征的 ID 用 `manage_feature` 的 `action="update"` 和 `params={"depth":7}` 修改深度。左柱的 `atOrigin` 仍为 7，右柱由 12 变为 14。对照修改前后的两个顶点 ID，它们应保持不变。

[双向透镜拔模](testdata/advanced/lens-split-draft.json)在同一草图两侧设置 `both:true`、`depth:5`、`depth2:3`、`draft:8`、`draft2:12`。也可用 `endCondition:"twoDir"` 启用方向 2。`depth2` 省略时沿用主深度。第一角以草图正法向为基准，`reverse:true` 会反转主方向。`draft2` 非零时以第二侧向外的距离为基准，正值使外壁扩张、孔收缩。零值延续第一侧斜率。斜率不同才在中性面形成腰线。示例体积约 791.16471 mm³，有两个端面和六个锥面。用 `manage_feature action="update"` 修改第二角度，或传 `params:{"both":false}` 退出双向模式。

[偏心切除与缩放示例](testdata/advanced/scale-after-cut.json)先做偏心通孔，再放大两倍并在右侧壁打盲孔。`scaleFactor` 是统一比例。`scaleX`、`scaleY`、`scaleZ` 可分别设定，省略的轴沿用统一比例。请为每根轴提供有效正数。每个逻辑实体绕自己的体积质心缩放。多区域或成组阵列共用质心，阵列创建时选择 `individualBodies:true` 可让各副本独立缩放。若切除、合并等使质心需要重新积分，工作进程会测量此前的 B-Rep，成功后才会验证依赖它的特征。严格检查请使用 `requireExact:true` 和 `inspect what:"rebuild"`。若多组实体的解析支撑无法唯一配对，检查选区或调整分组。

圆周阵列的 `axis` 可用 `x`、`y`、`z`、参考轴 ID、`$ra` 或 `$raN`。也可同时指定 `axisOrigin` 和非零的 `axisDir`，各含三个数，此时省略 `axis`。镜像的 `mirrorPlane` 可用基准面 ID、`$rp` 或 `$rpN`。无编号别名选最后一项，编号从 1 开始。每个特征使用执行当时的基准。以下 `build_part` 参数在 X = 20 mm 处建轴，将箱体绕轴转过 180° 生成一个独立副本。

```json
{"newPart":true,"requireExact":true,"ops":[
  {"type":"ref_geom","params":{"action":"add_axis","kind":"twoPoint","a":[20,0,0],"b":[20,0,10]}},
  {"type":"primitive","params":{"kind":"box","plane":"front","width":8,"height":4,"depth":3}},
  {"type":"feature","params":{"kind":"circularPattern","sourceFeature":"$last","axis":"$ra","count":2,"individualBodies":true}}
]}
```

### 薄壁与沿曲线文字

`extrude` 与 `revolve` 设置 `thin:true`、`thinThickness` 和 `thinType` 后可以使用独立的开放直线、圆弧链和闭合轮廓。转角按偏移直线与圆弧的交点连接。偏移导致轮廓消失、自交或没有可用交点时应减小厚度或调整源草图。非相切圆弧转角暂不支持拔模。

对活动草图调用 `sketch` 的 `add_text` 时，`params.text.curveId` 可指向直线、中心线、圆、圆弧、椭圆、椭圆弧或样条。建议先以 `construction:true` 添加基线，将返回的图元 ID 填到下例的 `e1` 处。结束草图后可用 `sketchId` 拉伸或旋转内置字形。非圆曲线按弧长积分定位，精确重建会拒绝无稳定切向的基线。

```json
{"action":"add_text","params":{"text":{"text":"I I","height":10,"spacing":100,"curveId":"e1"}}}
```

### 草图点、尺寸和拖动试算

在 `sketch` 的 `begin` 后，可以用一次 `add_entities` 明确起点、指定尺寸并连续衔接两条线。以下参数假定从空草图开始。`$1` 表示当前草图的第一条图元，`$last` 在处理当前图元的 `anchors` 前解析。点的编号从 0 开始。

```json
{"action":"add_entities","entities":[
  {"kind":"line","pts":[{"x":0,"y":0},{"x":6,"y":-6}],
   "anchors":[{"kind":"coincident","point":0}],"dimensions":["length","angle"]},
  {"kind":"line","pts":[{"x":6,"y":-6},{"x":30,"y":10}],
   "anchors":[{"kind":"coincident","point":0,"targetEntity":"$1","targetPoint":1}]}
]}
```

- 直接传 `pts` 的简单图元和复合图形支持 `anchors`。与原点重合用 `coincident`，省略 `targetEntity` 和 `targetPoint`。与已有点重合时，填写目标图元和点编号。固定点用 `fixed`，其他吸附可用 `midpoint`、`pointOnLine`、`pointOnCircle` 加 `targetEntity`。仅保留能求解、减小自由度且不引入冗余的自动关系。用 `inspect` 的 `sketches` 复核。要强制施加约束，另用 `add_relation`。
- 对边角矩形的任一输入角点，或中心矩形的第二个输入角点，可用 `{"point":0,"kind":"pointOnLine"}` 省略 `targetEntity` 和 `targetPoint` 来请求「草图原点在线上」。`point` 指定输入角点。若生成的矩形边包含该角点且原点位于该边内部，才添加关系。中心矩形使用 `point:1`。
- `sketch` 的 `mirror` 在活动二维草图中使用 `entityIds` 指定待镜像图元，`axisId` 指定直线或中心线。两者可使用真实 ID 或 `$1`、`$last` 等草图序号。默认 `copy:true`，一次提交所有图元的镜像副本。
- `dimensions` 根据输入几何创建驱动尺寸。直线、中心线和中点线支持 `length` 和 `angle`。方向角在草图局部坐标系内从 +X 逆时针计，示例为 315°，单线角度约束带 `dir:"xAxis"`。圆和圆弧可指定 `diameter` 或 `radius`，矩形可指定 `width` 和 `height`。固定宽高的旋转矩形使用两条边的长度。正方形只需一个长度和一条相等关系。
- `midpointline` 依次给中点、端点。`rect` 可选 `mode` 为 `corner`、`center`、`threePt`、`threePtCenter` 或 `parallelogram`。`slot` 可选 `straight`、`centerStraight` 或 `arc`，给定 `width`。圆弧槽使用圆心、起点、终点和 `cw`。完整示例和参数可按需请求 `{"what":"schema","kind":"sketch"}`。
- 对上例的第二条线，`{"action":"move","params":{"entityId":"$last","pointIndex":1,"point":[32,15],"preview":true}}` 只求解预览，响应返回实际位置、自由度和版本。确认后去掉 `preview` 再提交。一次只能选择点移动、整体 `delta:[dx,dy]` 或圆的 `radius`。点移动允许最多两个 `contacts`，例如 `[{"kind":"midpoint","targetEntity":"$1"}]`。移动和吸附可一次撤销。`build_part` 内的移动预览统一用批次级 `dryRun`。
- 点移动的预览和提交都返回实际位置 `solvedPoint`。实际位置到请求点的直线距离以 mm 计，四舍五入到小数点后四位，非零时返回 `targetErrorMm`。例如一条长 10 mm 的直线，起点与原点重合，终点为 `[10,0]`，仅约束长度时，将终点拖向 `[-7,0]` 会得到 `solvedPoint:[-10,0]` 和 `targetErrorMm:3`。
- 圆弧两端分别与弦的两个端点有重合关系时，移动圆心（`pointIndex:0`）到弦中点并指定上述 `midpoint` 接触即可生成半圆。单个中点接触还会返回解析后的目标图元 ID `midpointEntity`。
- 移动直线端点到水平或竖直位置时，单独传 `contacts:[{"kind":"horizontal"}]` 或 `contacts:[{"kind":"vertical"}]`，无需目标图元。试算与提交应使用相同的端点、坐标和 `contacts`。
- 拖动端点到草图原点用 `point:[0,0]` 和 `contacts:[{"kind":"coincident"}]`，同时提交移动与重合关系。

### 画线组合吸附与关系去重

`sketch` 和 `build_part` 的 sketch 操作都支持在 `add_entities` 的直接 `pts` 图元中传入 `inferred` 关系数组。`__new__` 指本次创建的图元，`$1` 指当前草图中第一个图元。服务先试算位置关系，再试算方向等关系，仅保留独立且能求解的候选。以下示例用于空草图。

```json
{"action":"add_entities","entities":[
  {"kind":"line","pts":[{"x":40,"y":-10},{"x":40,"y":70}]},
  {"kind":"line","pts":[{"x":0,"y":0},{"x":40,"y":0}],"inferred":[
    {"kind":"horizontal","refs":["__new__"]},
    {"kind":"pointOnLine","refs":["$1"],"a":{"entity":"__new__","point":1}},
    {"kind":"coincident","a":{"entity":"__new__","point":0},"b":{"entity":"","point":0}}
  ]}
]}
```

`inspect` 的 `what=sketches` 返回已标记自动关系的 `inferredIds`。通过 `add_relation` 重复添加同一关系会复用原标识。整线水平／竖直与对应两端点的同向关系等价，交换重合点顺序也不会重复添加。

### 3.5 原生几何和仿真

`workspace(action="open",path=...)` 可打开 .brep、.kicad_pcb、嘉立创标准版 PCB JSON 或 Gerber (.gbr/.ger/.gko/.gm1/.gtl/.gbl)。PCB 只生成机械参考草图。用 `export` 的 `format="brep"` 回读校验原生零件。严格建模使用 `requireExact=true`。

装配体导出支持 urdf、mjcf、sdf 或 usda。MJCF 与 SDF 可在 params.drives 按 URDF 关节名设置非负 damping 与 friction。仅 MJCF 可用 mimic 指定同类关节，关系为当前关节坐标 = offset + ratio × 目标关节坐标，ratio 不能为零。角度用弧度，长度用米。示例需要装配中存在对应关节。

```json
{"format":"mjcf","path":"/path/to/robot.xml","params":{"drives":{"joint_1":{"damping":0.05,"friction":0.01}}}}
```

### 3.5.1 多区域和精确重建

`create_feature` 以及 `build_part` 的 feature 操作支持 `regions`。拉伸和旋转可在同一草图中指定 1 至 128 个独立截面，每个截面单独声明 `holes`。区域不可相交或相切，岛可放在另一截面的孔内。不要与 `profile`、`sketchId`、`contourIds`、薄壁或顶层 `holes` 混用。

下面的 `build_part` 示例创建高度 4 mm 的圆环、内岛与独立圆柱。OCCT 应返回 3 个实体，体积为 352π mm³。

```json
{"newPart":true,"requireExact":true,"ops":[{"type":"feature","params":{"kind":"extrude","plane":"front","depth":4,"merge":false,"regions":[{"kind":"circle","radius":10,"holes":[{"kind":"circle","radius":5}]},{"kind":"circle","radius":2},{"kind":"circle","center":[18,0],"radius":3}]}}]}
```

- `inspect` 的 `what="profile"` 返回 `exact.regions`、`exact.loops`、`exact.area`。示例分别为 3、4、88π mm²。截面有效性只说明能编码该截面。
- `inspect` 的 `what="rebuild"` 用 `brepVerified` 表示当前已提交重建是否持有经 OCCT 验证的 B-Rep。检查 `kernel.source`、`kernel.metrics.solids`、`kernel.reusedSteps`，失败时读取 `kernel.featureId` 和 `kernel.reason`。自动模式可能保留预览。使用 `requireExact:true` 可在整批操作失败时回滚。
- 选择已有轮廓时使用 `inspect` 的 `what="sketches"` 返回的区域 ID。完整闭环跟随组成它的源图元。闭环破损、引用分叉或合并后不能唯一定位时应检查并重新选择。不要根据显示顺序构造 ID。对编辑过的实体做草图阵列，可显式传入 `patternOrigin:{"x":3,"y":-5,"z":7}`，坐标单位为 mm。

### 曲线引用和装配干涉的检查

`assembly {"action":"interference","requireExact":true}` 使用 OCCT。`examined` 统计进入精确检查的实例对，`reusedPairs` 统计其中复用的结果，零时省略。`totalVolume` 为所有干涉对体积之和，多重重叠区域会多次计入。`limit` 只限制明细数量。相同规则也适用于精确间隙检查。

`ref_geom` 创建的组合曲线若提供边标识，重建时必须唯一解析。失效的边不会退回保存端点。投影曲线逐一核对目标面，任一失效都会报告错误。`assembly` 的 `action:"interference"` 在网格检查中返回 `kernel:"mesh"`，沿用 `includeCoincidence` 和原有组件顺序。交付前使用 `requireExact:true` 另做精确检查。
