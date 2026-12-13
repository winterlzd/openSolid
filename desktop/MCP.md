# openSolid Desktop Local MCP Server

openSolid Desktop 内置默认开启的本地 **Model Context Protocol (MCP)** 服务，允许外部 AI Agent 直接连接正在运行的 openSolid 桌面应用进行**无草图（Sketchless）参数化 3D 建模**、装配体管理、工程图生成、几何检查与多格式导出，并实时同步刷新桌面端 3D 视口与特征树。

## 1. 服务概览与生命周期

- **默认监听地址**：`http://127.0.0.1:1206/mcp`（应用启动时默认自动开启）
- **健康检查**：`GET http://127.0.0.1:1206/health`
- **协议实现**：标准 MCP Streamable HTTP（`POST` / `GET` / `DELETE` / `OPTIONS /mcp`，JSON-RPC 2.0），并附带兼容旧客户端的 Legacy SSE 回退端点（`GET /sse` + `POST /message`）
- **协议版本协商**：支持 `2025-06-18`（默认）、`2025-03-26`、`2024-11-05`，支持 `Mcp-Session-Id` 会话管理与 `MCP-Protocol-Version`
- **服务标识**：`name: "openSolid"`，`version: "0.3.0"`
- **实时 GUI 同步**：所有通过 MCP 执行的变更均写入参数化 `cad.Document`、进入标准撤销/重做栈，并经单调递增工作区修订号触发 `document:changed` 事件，打开的 openSolid 窗口会实时刷新 3D 模型与特征树，同时向已连接的 SSE 客户端推送 `notifications/resources/updated`。Windows 关闭原生菜单栏后仍通过同一事件同步工作区。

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

先启动 openSolid Desktop，确认 `http://127.0.0.1:1206/health` 返回 `{"status":"ok",...}`。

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

若使用仅支持 stdio 桥接的旧版 Claude Desktop，可通过 `mcp-remote` 转发到本地端点：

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

# 5. 逐步显示带孔法兰盘的构建过程（build_part）
curl -s -X POST http://127.0.0.1:1206/mcp \
  -H 'Content-Type: application/json' \
  -H "Mcp-Session-Id: $SESSION_ID" \
  -d '{
    "jsonrpc":"2.0","id":3,"method":"tools/call",
    "params":{
      "name":"build_part",
      "arguments":{
        "mode":"live","newPart":true,"title":"Flange",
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

### 推荐流程：一步一调用

1. 用 `inspect {"what":"state"}` 确认当前文档和 `revision`。要在独立标签建模可先调用 `workspace {"action":"new","docKind":"part"}`。
2. 每次只创建或修改一个特征。把上一步返回的 `revision` 传给 `ifRevision`，直接复用 `createdId`、`volume` 和 `bounds`。这样通常不必重新读取整个特征树。
3. 需要定位时用 `inspect` 查询特定 `featureId` 的面或边、指定 `sketchId` 的草图。结束前用 `inspect {"what":"check"}` 校验几何。

以下各行分别是一次 `tools/call` 的 `params`。示例从空白零件开始，实际使用时替换修订号和特征 ID。前三次操作后可以根据文字结果或视口图像调整后续操作。

```jsonl
{"name":"inspect","arguments":{"what":"state"}}
{"name":"create_primitive","arguments":{"ifRevision":1,"kind":"box","width":80,"height":60,"depth":12}}
{"name":"create_primitive","arguments":{"ifRevision":2,"kind":"cylinder","offset":12,"radius":22,"depth":18}}
{"name":"manage_feature","arguments":{"action":"update","ifRevision":3,"featureId":"f18","params":{"depth":20}}}
{"name":"inspect","arguments":{"what":"state","limit":1,"image":true}}
{"name":"inspect","arguments":{"what":"check"}}
```

- `ifRevision` 适用于 `create_primitive`、`create_feature`、`manage_feature(action=update)` 和 `build_part` 顶层。工作区切换或修改导致不匹配时，当前步骤不写入。重新读取 `state`，核对文档和目标后再继续。带修订号的单步创建和修改会等待窗口绘制，未确认时返回 `viewport` 状态。此时操作已提交，切勿直接重发。
- `state` 返回活动文档及修订号、实体数、体积和零件包围盒。零件的 `recent` 默认列出末尾 4 个特征，`limit` 上限 16。能识别的单圆和顺序闭合的轴对齐矩形附带模型空间中心 `center`，矩形 `size` 为草图局部宽高。其他轮廓可按 `sketchId` 查询。正在编辑时还会返回草图 ID。警告最多 3 条。遇到 `truncated:true` 可按需获取 `summary`。查询 `features` 或 `sketches` 时可以显式传 `limit` 限制条数。
- **图像完全按需**。只有支持视觉的 Agent 在确实需要看图时才传 `what:"state",image:true`。服务先返回文字，文档 ID 和修订号一致时另附标准 MCP `type:"image"` 块，`mimeType:"image/jpeg"`，长边最多 640 像素。只读取当前三维画布，沿用当前相机、隐藏和剖切状态，不截取桌面、菜单或其他窗口。无窗口、工程图、视口未就绪、上下文丢失或帧过期时，仅返回文字及 `imageStatus`。纯文字客户端省略 `image` 即可，不需要协商额外能力。
- `state`、带修订号的单步创建/修改及 `live` 成功结果在 `content[0].text` 中提供单份紧凑 JSON。按标准 `isError` 判断工具错误。旧调用继续兼容 2025-06-18 的 `structuredContent`，更早协议仅发内容块。不要把图像数据拼进文本提示词。

### 已知多步操作时使用 live

`build_part` 传 `mode:"live"` 可减少往返。每一步独立提交、刷新窗口并进入撤销栈。窗口确认绘制对应修订后，中间帧保留约 250 ms。等待期间不持有文档锁。无窗口时继续逐步提交并跳过画面等待。响应只汇总 `executed`、已确认绘制数 `rendered`、`createdIds` 和最终 `summary`。若需根据每步结果决定下一步，用上面的单步调用。

```json
{"mode":"live","newPart":true,"ops":[
  {"type":"primitive","params":{"kind":"box","width":80,"height":60,"depth":12}},
  {"type":"primitive","params":{"kind":"cylinder","radius":22,"offset":12,"depth":18}},
  {"type":"primitive","params":{"kind":"cylinder","op":"cut","radius":12,"depth":32}}
]}
```

失败时停止后续操作。`step_failed` 的 `detail.opIndex` 从 0 开始，`detail.executed` 是已提交步数。第一步失败不会留下新标签。`frame_unconfirmed` 表示最后一步已提交但画面未确认。遇到这些错误或连接中断，先读取 `state` 再决定从哪一步继续。要回退已提交的步骤，逐次调用 `workspace {"action":"undo"}`。实时模式不接受 `rollbackOnError`。


### 兼容与建模约定

1. **无草图直建（Sketchless-First）**：外部 Agent 无需按 GUI 方式逐步“新建草图 → 画边 → 添加约束 → 退出草图 → 拉伸”。使用 `build_part`、`create_primitive` 与 `create_feature` 可直接声明 3D 基本体或内联 2D 轮廓（`rect`、`circle`、`polygon`、`slot`、`ellipse`、`polyline` + 可选 `holes` 内孔），适配器自动在 `cad.Document` 中生成结构化隐藏草图与参数化特征，保持完整特征历史、可撤销、可保存为 `.osd` 并可导出 STEP/STL/3MF/OBJ。
2. **兼容已有批处理**。省略 `mode` 或选 `atomic` 时整批只发布一次。默认失败回滚，`rollbackOnError:false` 可保留成功项。对已有零件的成功批处理可一次撤销。
3. **控制输出**。维持 11 个工具、3 个资源和 1 个提示词。禁止通过工具、资源或图片元数据输出原始网格顶点、法线、索引和三角片数组。

### 坐标与基准面约定

- 默认单位：`mm`（Y 轴朝上的右手坐标系，与 SolidWorks / 工程图视图基一致）
- `front` / `Front`：XY 平面，2D 局部轴 `(u, v) = (+X, +Y)`，拉伸法向 `+Z`
- `top` / `Top`：XZ 平面，2D 局部轴 `(u, v) = (+X, -Z)`，拉伸法向 `+Y`
- `right` / `Right`：YZ 平面，2D 局部轴 `(u, v) = (-Z, +Y)`，拉伸法向 `+X`
- `create_primitive(kind="box")` 尺寸映射：`width` 沿平面局部轴 `u`、`height` 沿平面局部轴 `v`、`depth` 沿平面法向拉伸（例如在 `top` 面上：`width = X`，`height = Z`，`depth = Y`）；`cylinder` / `cone` / `prism` / `tube` 均支持以 `depth` 或 `height` 指定沿法向拉伸长度。
- 除标准基准面外，`plane` / `faceTopoId` 支持引用已有参考基准面 ID、已有实体平面 `topoId`（通过 `inspect(what="faces")` 查询），以及沿法向偏移 `offset`（mm）或自定义 `origin` + `normal`。

---

## 4. 工具、资源与提示词参考

### 11 个 MCP 工具

| 工具名 | 作用 | 核心参数 |
|---|---|---|
| `workspace` | 多文档标签、文件读写、单位、撤销/重做与重建 | `action`: `status` \| `new` \| `open` \| `save` \| `list_recovery` \| `recover` \| `switch` \| `close` \| `set_units` \| `undo` \| `redo` \| `rebuild` \| `force_rebuild` \| `configure`；可选 `docKind` (`part`\|`assembly`\|`drawing`)、`docId`、`path`、`units` (`mm`\|`cm`\|`m`\|`in`)、`replace` |
| `inspect` | 只读查询几何、拓扑、DimXpert PMI 与工程评估（零顶点数组） | `what`: `state`（可选 `image`） \| `summary` \| `runtime` \| `dependencies` \| `design` \| `dimxpert` \| `profile` \| `exact` \| `faces` \| `edges` \| `surfaces` \| `features` \| `sketches` \| `sketches3d` \| `ref_geom` \| `curves` \| `materials` \| `draft_analysis` \| `mass` \| `check` \| `measure` \| `section` \| `hole_standards` \| `sheet_metal` \| `flat_pattern`；可选过滤 `bodyIndex`、`planarOnly`、`normal`、`origin`、`featureId`、`density`、`angle`、`csysId`（按自定义参考坐标系输出质量属性或测量坐标/差值）、`refs`（支持 `refPointId`）、`standard`、`size`、`limit`（面和边默认 50） |
| `create_primitive` | 无草图 3D 基本体（凸台或切除） | `kind`: `box` \| `cylinder` \| `cone` \| `sphere` \| `prism` \| `tube`；`op`: `boss`(默认) \| `cut`；支撑 `plane` / `faceTopoId` / `offset` / `center`；尺寸 `width`/`height`/`depth`/`radius`/`diameter`/`radius1`/`radius2`/`outerRadius`/`innerRadius`/`wall`/`sides`/`inscribed`/`midplane`/`reverse`/`merge`/`name` |
| `create_feature` | 无草图内联轮廓特征、曲面特征、钣金、高级实体特征与 DimXpert 3D PMI | `kind`: `extrude` \| `revolve` \| `sweep` \| `loft` \| `boundary` \| `hole` \| `fillet` \| `chamfer` \| `shell` \| `draft` \| `rib` \| `pattern` \| `circularPattern` \| `curvePattern` \| `sketchPattern` \| `mirror` \| `scale` \| `combine` \| `splitLine` \| `thread` \| `dome` \| `wrap` \| `splitBody` \| `moveCopyBody` \| `deleteKeepBody` \| `surfaceExtrude` \| `surfaceRevolve` \| `surfaceSweep` \| `surfaceLoft` \| `surfacePlanar` \| `surfaceOffset` \| `surfaceTrim` \| `surfaceKnit` \| `surfaceThicken` \| `surfaceCut` \| `dimxpert` \| `baseFlange` \| `edgeFlange` \| `miterFlange` \| `hem` \| `jog` \| `sketchedBend` \| `closedCorner` \| `vent` \| `unfold` \| `fold`（所有附加参数均可顶层或放入 `params`） |
| `build_part` | 多步建模，`mode` 可选 `live` 或 `atomic`（兼容默认） | `ops`: `[{type: "primitive"\|"feature"\|"ref_geom"\|"manage_feature"\|"sketch"\|"configure"\|"dimxpert", params: {...}}]`；可选 `ifRevision`、`newPart`、`title`、`units`、原子模式 `rollbackOnError` |
| `manage_feature` | 编辑、查询、删除或回退特征历史 | `action`: `get` \| `update` \| `delete` \| `suppress` \| `reorder` \| `rollback` \| `rename` \| `set_visible` \| `set_flatten` \| `toggle_flatten`；`featureId`、`beforeId`、`name`、`visible`、`kind`、`params` |
| `ref_geom` | 创建、编辑或删除参考基准面、轴、点、坐标系、3D 曲线与材质 | `action`: `add_plane` \| `add_axis` \| `delete_plane` \| `delete_axis` \| `add_point` \| `update_point` \| `delete_point` \| `add_csys` \| `update_csys` \| `delete_csys` \| `add_curve` \| `delete_curve` \| `set_material` \| `clear_material`（参数可顶层或放入 `params`） |
| `sketch` | 显式 2D/3D 参数化草图与高级工具 | `action`: `begin` \| `reattach` \| `convert` \| `rebind` \| `detach` \| `check_profile` \| `toggle_construction` \| `edit` \| `finish` \| `cancel` \| `delete` \| `add_entities`（含 `parabola`/`conic`/`partial_ellipse`/`centerpoint_arc_slot`） \| `add_relation` \| `add_dimension` \| `update_dimension` \| `fillet` \| `chamfer` \| `offset` \| `mirror` \| `trim` \| `pattern` \| `delete_entities` \| `add_text` \| `split` \| `dynamic_mirror` \| `transform` \| `block` \| `fully_define` \| `sketch3d`（通过 `params.op`: `begin`/`edit`/`finish`/`cancel`/`delete`/`add_entities`/`add_constraint`/`update_dimension`/`delete_entities`/`delete_constraint`） |
| `export` | 导出零件、装配体、草图或工程图到磁盘 | `format`: `design-csv` \| `step-exact` \| `iges` \| `pdf` \| `pdf-all` \| `step` \| `stl` \| `3mf` \| `obj` \| `svg` \| `dxf` \| `flat-dxf`；`path`；导出草图 DXF 时可选 `sketchId` |
| `assembly` | 3D 装配体创建、高级/机械配合、子装配体、装配体特征、间隙/孔对齐检查、BOM 与标准件库 | `action`: `create_from_parts` \| `insert` \| `insert_subassembly` \| `insert_toolbox` \| `toolbox_catalog` \| `set_configuration` \| `remove` \| `transform` \| `move` \| `rotate` \| `fix` \| `suppress` \| `mirror` \| `replace` \| `copy_with_mates` \| `mate` \| `repair_mate` \| `update_mate` \| `delete_mate` \| `pattern` \| `explode` \| `assembly_cut` \| `assembly_hole_series` \| `delete_assembly_feature` \| `suppress_assembly_feature` \| `interference` \| `clearance` \| `hole_alignment` \| `mass` \| `bom` \| `inspect` |
| `drawing` | 2D 工程图创建、高级视图、BOM、序号、GD&T 符号、详图注释与表格 | `action`: `create_from_doc` \| `add_sheet` \| `switch_sheet` \| `update_sheet` \| `standard_3views` \| `add_view`（支持 `sectionLine.mode=straight\|offset\|half\|aligned`） \| `move_view` \| `delete_view` \| `auxiliary` \| `break` \| `crop` \| `broken_out` \| `alt_pos` \| `tangent` \| `hatch` \| `ordinate` \| `chamfer` \| `import_items` \| `add_dimension` \| `reattach_dimension` \| `delete_dimension` \| `add_note` \| `add_bom` \| `auto_balloon` \| `auto_centermarks` \| `add_gdt` \| `add_datum` \| `add_surface_finish` \| `add_weld` \| `add_hole_callout` \| `add_centerline` \| `auto_centerlines` \| `add_hole_table` \| `add_revision_table` \| `add_revision_row` \| `delete_annotation` \| `inspect` |

#### 装配实例的配置与明细表

- `assembly` 的 `insert` 可选 `configurationId`，省略则跟随源零件。对已有直接实例调用 `{"action":"set_configuration","componentId":"c2","configurationId":"cfg18"}`。空字符串恢复跟随，未传入标识则拒绝。实例配置不会改变已打开源零件的活动行。阵列继承源实例。
- `assembly` 的 `inspect` 以 `configurationId` 表示固定引用，`resolvedId` 与 `configurationName` 表示实际使用行，`configurations` 列出可选行。源行失效时返回 `configurationError`，不会静默替换，需重新指定或撤销源修改。失败时禁用质量、干涉和几何交付。
- `drawing` 的 `auto_balloon` 可建立关联明细表，`inspect` 返回 `bom[].rows`，包括序号、零件名、配置标识、材料、数量和网格单件质量 `kgEach`。不返回网格或源文档。可用 [三种安装板](testdata/r5/mixed-plates.osa) 验证。

#### 视口与引用诊断

- `inspect {"what":"runtime"}` 返回平台、架构、OCCT 组件可用状态和视口状态。原生三维视口完成一帧后返回 `viewport:"webgl2"`、像素宽高、对应的文档 ID 与修订号，以及树中当前显示的特征节点数。无窗口为 `headless`，等待就绪可能返回 `loading` 或 `pending`，图形上下文中断为 `lost`。工程图使用独立画布。
- `inspect {"what":"runtime","frameStats":true}` 在三维视口就绪时附带 `frame`。其中 `frames` 为当前窗口视口累计提交帧数，`drawCalls` 为最近一帧主场景绘制调用数（不含渐变背景），`cpuMs` 为该帧从刷新回调开始到提交绘制的主线程耗时，单位毫秒。该值不包含等待下一帧的时间，也不能用于推算 GPU 完成时间或屏幕帧率。查询本身不触发重绘，缺少窗口或统计时省略此字段。
- `inspect` 的 `faces`、`edges` 可带 `problem`（`ambiguous`、`missing`、`split`）。只选无错误的标识。实体细节特征不会将失效的边面 ID 转为近邻坐标搜索。创建、参数编辑和批处理对新出现的下游特征错误拒绝提交。

#### 失效引用与精确交付

- `inspect` 的 `what=sketches` 提供 `supportRef` 和失效时的 `supportError`。用 `sketch` 的 `action=reattach`、`sketchId` 和 `faceTopoId` 或 `plane` 重选。可作为 `build_part` 的 `sketch` 操作，原子模式整批成功后关联文档只刷新一次。
- `assembly` 的 `action=inspect` 对失效配合返回 `status=dangling`、`brokenRefs`、错误和原参考。用 `action=repair_mate`、`mateId` 尝试唯一几何匹配。手动替换使用 `action=update_mate`，传入 `mateId`、完整 `refA`、`refB` 和相应的 `refC`、`refD`、`mateKind`、`value`、`alignment`、`flip`、`lockRotation`。失败不提交。
- `assembly` 现支持 9 类高级与机械配合（`mateKind`）：`limit_distance`、`limit_angle`、`profile_center`、`gear`、`rack_pinion`、`screw`、`slot`、`hinge`、`linear_coupler`，可通过 `minValue`/`maxValue`/`ratio`/`ratioA`/`ratioB`/`pitch`/`pitchDiameter`/`pitchMode`/`reverse`/`slotLength`/`slotMode`/`useAngleLimits` 或 `mateParams` 传参；支持 `mirror`（镜像放置或反向镜像件）、`replace`（替换并尝试自动重连配合）、`copy_with_mates`（随配合复制）、`pattern`（含 `pattern_driven` 特征驱动阵列）、`insert_subassembly`（嵌套 `.osa` 子装配体）、`assembly_cut` / `assembly_hole_series`（装配体级切除/孔系列，不修改源 `.osd` 文件）、`clearance`（最小间隙检查）、`hole_alignment`（同轴孔对齐检查）、`bom`（`parts_only`/`top_level`/`indented` 三种明细表模式），以及 `toolbox_catalog` / `insert_toolbox`（GB/T 5782 六角螺栓、ISO 4762 内六角螺钉、ISO 4032 六角螺母、ISO 7089 平垫圈、ISO 15 深沟球轴承 608/6000–6206）。所有查询仅返回结构化几何与工程数据，绝不返回原始三角网格数组。
- `workspace` 的 `action=open` 支持 STEP/STP 和 IGES/IGS，生成未保存的零件。用 `inspect` 的 `what=exact` 查询当前历史的精确量。精确功能需要 [OCCT 组件](README.md#精确交换与图纸交付)。`export` 的 `format=step-exact` 或 `iges` 在成功后返回 `exact.model` 和 `exact.readback`，均为精简几何量，不返回 B-Rep 或网格。旧 `format=step` 仍走网格 STEP。工程图用 `pdf` 导出当前页，`pdf-all` 逐页重建整册。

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

#### 草图诊断与批量校验

- `inspect` 传 `{"what":"profile","sketchId":"sk2","limit":12}`。省略 `sketchId` 时检查正在编辑的草图。返回普通轮廓提取结果 `extrudable`、`closedProfiles`、`holeCount` 及问题的类型、级别、图元 ID、局部锚点。请检查 `truncated`。曲线交点按采样段计算，文字只统计轮廓。
- `sketch` 的 `add_entities` 整组成功才写入，支持普通实体的 `pts` 和内联轮廓语法。可用 `toggle_construction` 和 `entityIds` 切换构造几何。独立调用 `check_profile` 返回诊断，至多显示 16 项。
- `build_part` 中在 `sketch` 的 `add_entities` 和 `finish` 之间加入 `{"type":"sketch","params":{"action":"check_profile"}}` 可严格校验。遇到错误、警告、截断或缺少闭合区域会失败，原子模式默认回滚整批。普通建模允许选择混合轮廓中的可用区域。

#### 草图转换引用

- `sketch` 的 `convert` 操作接受 `edgeTopoId` 或 `faceTopoId`。面会转换整组边界。单独调用返回 `createdIds`。可用 `inspect {"what":"sketches"}` 查询图元来源。重选一条边用 `rebind` 和 `entityIds:[id]`、`edgeTopoId`。解除关联用 `detach` 和 `entityIds`。
- `build_part` 可以按顺序执行 `sketch` 的 `begin`、`convert`、`check_profile`、`finish`，再执行 `feature`，其中 `sketchId:"$last"` 指向当前零件最后创建的草图。原子模式失败按默认策略撤销整批。退出草图时如果重建失败，单独调用会保持编辑状态。
- 不要在批处理中猜测拓扑标识。先用 `inspect` 选择已有的有效源边或面。

#### 历史与依赖

- `inspect {"what":"dependencies"}` 返回显式引用图。指定 `id` 时返回 `node`、直接 `parents` 和全部下游 `dependents`。检查 `truncated` 和 `limit`。未指定目标的布尔运算由试算验证。
- `manage_feature` 的 `delete`、`suppress`，`sketch` 的 `delete` 和 `ref_geom` 的删除操作如影响关联项会拒绝执行。核对范围后才传 `"cascade":true`。删除影响全部零件配置，压缩作用于当前配置。撤销一次恢复整次操作。`ref_geom` 创建 `kind:"edge"` 的轴、参考点与参考坐标系时会自动保存 `TopoID` 与父引用，随前序特征重建同步更新。`inspect {"what":"ref_geom"}` 返回所有参考几何体紧凑列表，`inspect {"what":"mass","csysId":"..."}` 与 `inspect {"what":"measure","csysId":"..."}` 支持按指定参考坐标系输出质心、包围盒、惯性张量与测量差值。
- `workspace` 的 `rebuild` 复用未变历史，`force_rebuild` 完整重建。零件的 `rebuild` 摘要含复用数 `reused`、求值数 `evaluated`、首个变化特征 `firstChanged`（如有）、显示网格复用标记 `reusedDisplay` 和 `forced`。

#### 配置、方程和设计表

`inspect` 的 `what=design` 返回活动配置 ID、配置列表、变量、可写参数键、当前值和表达式。可按 `featureId` 或 `sketchId` 过滤。默认分别返回最多 50 个参数和变量，`limit` 上限 128。参数键按持久 ID 生成。

向 `workspace` 传 `action=configure` 和 `params`。其中 `action` 支持 `create`（按 `name` 复制并激活）、`set`（修改活动配置）、`activate`、`delete`（按 `id`）、`rename`、`import_csv`。参数值和变量表达式均为字符串。设置变量为空串可删除变量，参数改成普通数值可解除方程驱动。变量可相互引用，循环、除零或无解会拒绝提交。

以下 `build_part` 操作在一次撤销中生成两种板厚，`$last` 代表当前特征树末尾的特征。

```json
{"ops":[
  {"type":"primitive","params":{"kind":"box","width":30,"height":20,"depth":8}},
  {"type":"configure","params":{"action":"create","name":"厚板","variables":{"板厚":"8mm"},"parameters":{"$last.depth":"板厚*3"},"suppressed":{"$last":false}}}
]}
```

使用 `export` 的 `format=design-csv` 保存设计表，`workspace` 的 `{"action":"configure","params":{"action":"import_csv"},"path":"…/plate-family.csv"}` 读入，或用 `params.csv` 内联文本。表头为 `id,name,active,var:变量名,param:参数键,suppress:特征ID`。新增行留空 id。仅 name 必填，省略 active 列时首行激活，提供 active 列时必须恰好一行 true。未列出的列继承原配置，新行继承当前配置。替换全部行前校验公式、求解尺寸并重建每一行。

#### 钣金（Sheet Metal）

- **创建与编辑钣金特征**：通过现有 `create_feature` 或 `build_part`（`type:"feature"`）传入 `kind` 为 `baseFlange`、`edgeFlange`、`miterFlange`、`hem`、`jog`、`sketchedBend`、`closedCorner`、`vent`、`unfold`、`fold`。参数可写在 `sheetMetal` 对象或顶层（如 `thickness`、`bendRadius`、`kFactor`、`bendAllowanceMode`、`autoRelief`、`angle`、`length`、`position`、`miterGap`、`hemType`、`gap`、`cornerType`、`ribWidth`、`sparWidth`、`ribCount`、`sparCount`、`bendIds`、`allBends`、`fixedFaceTopoId`）。
- **检查钣金参数与展平**：`inspect` 传 `what:"sheet_metal"` 或 `what:"flat_pattern"` 返回紧凑 JSON（钣金默认参数 `params`、是否展平 `flattened`、全部折弯记录 `bends` 含折弯系数 `bendAllowance`/`bendDeduction`，以及展平包围盒 `width`/`height`/`area`/`bendLines`），不含任何原始网格数组。
- **实时展平切换**：`manage_feature` 传 `action:"toggle_flatten"` 或 `action:"set_flatten"`（`visible:true/false` 或 `params:{"flattened":true}`）。
- **导出展平 2D DXF**：`export` 传 `format:"flat-dxf"` 与 `path`，按标准图层（`OUTER_PROFILE`、`INNER_CUTOUTS`、`BEND_UP`、`BEND_DOWN`、`BEND_NOTES`、`BOUNDING_BOX`）导出 AutoCAD R12 ASCII DXF。

#### 关键参数约定提示

- **贴面切除默认向实体内部延伸**：在 `create_primitive` / `create_feature` 中，当 `op: "cut"` 作用在已有实体面（`faceTopoId` / `faceIndex` 或基于实体面的草图）且未显式指定 `reverse`（且非 `midplane`）时，默认 `reverse = true`（朝面法向反方向切入实体）。
- **`through: true` 自动推导终止条件**：`create_feature(kind="extrude", through=true)` 无需重复传入 `endCondition: "through"` 或 `depth`。
- **边/面选择器与特征过滤**：`edgeFilter` 支持 `all`、`top`、`bottom`、`vertical`、`convex`、`concave`；`faceFilter` 支持 `top`、`bottom`、`side`；亦可先用 `inspect(what="faces"|"edges", featureId="...")` 按特征精确过滤后获取 `topoId` 传入 `faceTopoIds` / `edgeTopoIds`。`inspect(what="sketches")` 同时返回 `planeXDir` 与 `planeYDir`。
- **文档恢复**：`workspace(action="list_recovery")` 返回本机恢复副本的 `entries`，每项含 `id/title/kind/savedAt/backup`。`workspace(action="recover", recoveryId="…")` 在未保存标签中打开选定副本。保存时请指定新路径。标签 ID 为不透明字符串，请使用返回值，跨会话引用依靠源文件路径或嵌入文档。
- **尺寸检查**：`drawing(action="inspect")` 按当前图纸返回视图有效比例与纸面包围框 `bounds=[xmin,ymin,xmax,ymax]`，以及 `dimensions` 摘要，可用 `viewId` 或 `dimensionId` 过滤尺寸。`linked` 随可识别几何更新，`local` 仅跟随视图，`dangling` 表示引用失效，此时省略失效尺寸的数值并返回 `dimensionError`，当前图纸无法导出 SVG/DXF。
- **添加与修复**：`add_dimension` 的 `dimension` 传入 `viewId`、`kind`、点对 `p1/p2` 或圆的 `center/radius`，可选 `textPos`。位置用纸面毫米坐标对象 `{"x":10,"y":20}`。只有捕捉到可识别顶点或圆边才建立模型关联。用 `reattach_dimension` 传入顶层 `dimensionId` 和新的 `dimension`，匹配失败时原标注保持不变。用 `delete_dimension` 和顶层 `dimensionId` 删除标注。无需返回网格或投影线段。

- **工程图自动比例与参数**：`drawing(action="create_from_doc")` 支持 `paperSize`、`orientation`、`scale`、`projectionMethod`（兼容 `first`/`firstAngle`、`third`/`thirdAngle`）与 `includeIso`；当采用默认 `1:1` 比例且零件在所选图幅下会超出图框或与标题栏重叠时，会自动选用合适的标准缩小比例（`1:2`、`1:2.5`、`1:4`、`1:5` 等）。
- **工程图高级视图与详图标注（W2-E）**：`drawing` 新增 `auxiliary`（辅助视图）、`add_view` 剖面模式 `sectionLine.mode`（`offset` 阶梯剖 / `half` 半剖 / `aligned` 旋转剖）、`break`（水平/竖直断开视图，视觉缩短同时保留真实未缩短模型尺寸；`annotation.clear=true` 取消）、`crop`（圆形/多边形剪裁视图；`annotation.clear=true` 移除）、`broken_out`（局部剖视图）、`alt_pos`（交替位置细双点画线叠加）、`tangent`（相切边 `visible`/`phantom`/`removed`）、`hatch`（区域剖面线/纯色填充）、`ordinate`（水平/竖直坐标尺寸）、`chamfer`（`2 × 45°`/`C2`/`2 × 2` 倒角尺寸）与 `import_items`（从关联 `.osd` 零件一键导入驱动草图尺寸与特征参数并自动去重）；以上全部支持 SVG、ASCII DXF 与矢量 PDF 完整导出。
- **工程图注释坐标格式**：`drawing(action="add_view"|"move_view"|"add_bom")` 的顶层 `pos` 使用数组 `[x, y]`；`drawing(action="add_note")` 中的 `note` 对象透传 `cad.DrawingNote`，其位置字段为 `{text, pos: {x, y}}`。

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

2026-12-12 在 macOS arm64 打包应用上，使用 2025-06-18 会话建模。样件为 80 × 60 × 12 mm 底板、半径 22 mm 高 18 mm 的圆柱、半径 12 mm 的中心切孔和四个直径 6 mm 安装孔。底板使用带修订号的单步调用，其余三步使用 `live`，实测 `executed=3`、`rendered=3`、`watertight=true`、`openEdges=0`。原生窗口测试另验证修改深度后 JPEG 随修订变化、逐步撤销、STEP 回读和退出释放端口。

| 调用 | JSON-RPC result 字节 | 仅文本 token | 整个 result token |
|---|---:|---:|---:|
| 创建底板，带 ifRevision | 286 | 83 | 98 |
| live 追加三步 | 354 | 106 | 124 |
| inspect summary | 2326 | 366 | 770 |
| inspect state | 848 | 243 | 271 |
| inspect state，limit=1 | 432 | 123 | 140 |

使用 `js-tiktoken` 的 `o200k_base` 分别计数 `content[0].text` 和紧凑 UTF-8 JSON 的 `result`。客户端转发方式、文档 ID 和分词器会影响实际用量。图像未计入表中。11 个工具的 `tools/list` 实测 9958 字节。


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
  - `tools/list`（全部 11 个工具）：`9963 bytes`（约 `2490 tokens`，HTTP 响应体 `9997 bytes`）
  - `create_primitive` 响应：`216 bytes`（约 `54 tokens`）
  - `inspect(check)` 响应：`256 bytes`（约 `64 tokens`）
  - `inspect(mass)` 响应：`322 bytes`（约 `80 tokens`）
  - `inspect(summary)` 响应：`993 bytes`（约 `248 tokens`）
  - `build_part`（4 步操作）响应：`578 bytes`（约 `144 tokens`）

---

### W2-B 高级零件特征、3D 曲线、实体直接编辑与材质/拔模评估（MCP 扩展）

- **`create_feature` / `build_part`**：
  - 扫描切除 / 放样切除 / 边界凸台与边界切除：`kind` 支持 `sweep` / `loft` / `boundary`（`op: "boss"|"cut"`，或便捷别名 `sweep_cut` / `loft_cut` / `boundary_cut`），`sweep` 亦可通过 `pathCurveId` 沿 3D 螺旋线/投影曲线/组合曲线扫描。
  - 实体与高级特征：`kind` 新增 `splitLine`（分割线）、`thread`（物理螺旋螺纹：`threadOp: "cut"|"extrude"`, `threadStandard`, `threadSize`, `threadPitch`, `threadStartOffset`, `threadLeftHand`）、`dome`（圆顶：`depth`, `reverse`, `elliptical`, `continuousDome`）、`wrap`（包覆：`wrapType: "emboss"|"deboss"|"scribe"`, `thickness`）、`splitBody`（分割实体：`mirrorPlane`/`faceTopoId`/`sketchId`, `consumeBodies`, `consumeCut`）、`moveCopyBody`（移动/复制实体：`bodyIndices`, `delta`, `rotX/Y/Z`, `copy`, `count`）、`deleteKeepBody`（删除/保留实体：`bodyIndices`, `keepBodies`）、`curvePattern`（曲线驱动阵列：`pathCurveId`/`pathSketchId`, `count`, `distance`, `equalSpacing`, `tangentAlign`）、`sketchPattern`（草图驱动阵列：`sketchId` 或内联 `points`）。
  - 圆角与缩放增强：`fillet` 支持 `filletType: "variable"`（`radiusStart`/`radiusMid`/`radiusEnd`）与 `"full_round"`（3 个相邻面 `faceTopoIds`）；`scale` 支持非均匀缩放（`scaleX`/`scaleY`/`scaleZ`）。
- **`ref_geom`**：
  - `action: "add_curve"`（`kind: "helix"|"projected"|"composite"`）与 `delete_curve` 管理 3D 参数化曲线；
  - `action: "set_material"`（`materialId`, 可选 `bodyId`）与 `clear_material` 指定标准 SolidWorks 工程材料库（12 种金属/塑料/木材），自动驱动 `inspect(what="mass")` 密度计算。
- **`inspect`（零原始网格输出）**：
  - `what: "curves"` 返回 3D 曲线紧凑摘要（`id`/`name`/`kind`/`length`/`pointCount`/`closed`）；
  - `what: "materials"` 返回 12 种标准材料目录及当前零件/实体材质；
  - `what: "draft_analysis"`（可选 `normal` 拔模方向与 `angle` 基准角）返回正拔模/需要拔模/负拔模面计数、面积与逐面 `topoId` 角度分类。

---

### W3-A 焊件（Weldments）、结构型材库与工程图切割清单（MCP 扩展）

- **`create_feature` / `build_part`**（全部参数均支持顶层或 `params` 对象，`tools/list` 仍严格保持 11 个工具且 `<= 10,240` 字节）：
  - **`structuralMember`（结构构件）**：沿 2D 草图或 3D 草图（`sketchId` / `sketchIds` / 可选 `segmentIds`）扫掠内置 ISO / GB / ANSI 标准型材（方管 `20×20×2`–`80×80×5`、矩形管 `40×20×2.5`–`80×40×4`、圆管 `DN15`–`DN50`、等边角钢 `L30`–`L50`、槽钢 `C80`/`C100`、工字钢/H型钢 `I100`/`H100`），生成独立结构实体并记录切割长度、斜接角度与材质；支持 `cornerTreatment: "end_miter"|"end_butt1"|"end_butt2"|"none"`、`weldGap`、`rotationDeg`、`mirrorProfile`、`mirrorAxis`、`locateOffset`。
  - **`weldmentTrim`（剪裁/延伸）**：将 `targetBodyIds`/`targetBodyIdxs` 剪裁或延伸至 `toolPlane`、`faceTopoIds` 或 `toolBodyIds`/`toolBodyIdxs`（`trimType: "end_trim"|"end_miter"|"end_butt1"|"end_butt2"`，`allowExtension`、`weldGap`），自动更新构件切割长度与端面角度。
  - **`endCap`（顶端盖）**：在管端面（`faceTopoIds` 或 `bodyIndex`+`capEnd`）添加 `capDirection: "outward"|"inward"|"internal"` 封盖板，支持 `thickness`、`thicknessRatio`（0–1）/ `insetOffset` 以及 `cornerTreatmentCap: "none"|"chamfer"|"fillet"` + `cornerSize`。
  - **`gusset`（角撑板）**：在两个相邻结构平面（`faceTopoIds`）之间创建 `gussetProfile: "triangular"|"polygonal"` 加强筋板，支持 `d1`/`d2`/`d3`/`d4`、`thickness`、`thicknessSide: "both"|"inner"|"outer"` 与 `location: "start"|"mid"|"end"` + `locationOffset`。
- **`inspect`（零原始网格输出）**：
  - `what: "weldment_profiles"` 返回内置 ISO/GB/ANSI 标准结构型材目录（截面积与理论线重）；
  - `what: "cut_list"` 返回自动按型材、精确切割长度、端面角度与材质分组的焊件切割清单（`itemNo`、`quantity`、`description`、`lengthMm`、`angle1Deg`、`angle2Deg`、`material`、`unitMassKg`、`totalMassKg`）。
- **`drawing`**：
  - `action: "cut_list_table"` 在 `.osdrw` 工程图上插入关联零件的**焊件切割清单表**（`viewId`, `pos`），支持完整 **SVG、ASCII DXF 与矢量 PDF** 导出。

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
