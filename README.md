<p align="center">
  <img src="docs/images/opensolid-logo.png" alt="openSolid" height="72" />
  &nbsp;&nbsp;&nbsp;&nbsp;
  <a href="https://github.com/egoist/mygo">
    <img src="https://github.com/user-attachments/assets/c3eee9bc-5f22-4032-95b6-776e8381910a" alt="MyGo!!!!!" height="72" />
  </a>
</p>

<p align="center">
  <strong>简体中文</strong> · <a href="README.en.md">English</a> · <a href="README.ja.md">日本語</a>
</p>

# openSolid

openSolid 是一款跨平台参数化 CAD 原型，保留了 **SolidWorks 的草图、特征树和视口操作习惯**。桌面版内置 **MCP（Model Context Protocol）服务**，让 AI 助手和你在同一份文档上工作。你可以让助手先建出零件，再双击特征改尺寸、撤销某一步，或从零件生成工程图。

[法兰座样件](docs/examples/flange.osd) · [MCP 接入与工具参考](desktop/MCP.md) · [运行桌面版](#运行与项目结构)

## v2.8.0 · 给叶轮换材质

打开[叶轮视窗](desktop/testdata/advanced/impeller-window.osd)，选中圆形视窗，在「评估 → 材质与渲染」里切换材料。下图只更换视窗，其他 29 个实体保持不变。22 种材料可选，密度参与质量计算。

![v2.8.0 · 给叶轮换材质](docs/images/impeller-workspace.png)

硼硅玻璃 | 石墨黑 ABS | 黄铜
--- | --- | ---
![硼硅玻璃](docs/images/window-glass.jpg) | ![石墨黑 ABS](docs/images/window-abs.jpg) | ![黄铜](docs/images/window-brass.jpg)

### 检查滑套行程

打开[双止挡导轨](desktop/testdata/r5/flanged-slide.osa)，在「装配体 → 干涉检查 → 直线行程检查」沿 Z 轴扫描 −100 到 100 mm。滑套可从 −80 mm 移到 +80 mm。拖动滑块查看两个止挡位置，关闭预览恢复原位。有限采样可能漏掉窄小干涉。

![检查滑套行程](docs/images/travel-workspace.png)

*工作区截图来自浏览器交互测试，换材对比来自打包应用的 WebGL 视口。*

## 连接本地 MCP

启动 [openSolid Desktop](desktop/) 并保持窗口打开。服务默认随应用启动，退出时关闭。可先在终端检查服务是否就绪，返回值应包含 `"status":"ok"`。

```bash
curl -fsS http://127.0.0.1:1206/health
```

在同一台电脑的 MCP 客户端中选择 **Streamable HTTP**，填入 `http://127.0.0.1:1206/mcp`。如果客户端使用 `mcpServers` 配置，可将以下条目合并到现有配置中。

```json
{
  "mcpServers": {
    "openSolid": {
      "url": "http://127.0.0.1:1206/mcp"
    }
  }
}
```

服务仅监听本机回环地址。连接的客户端可以修改文档和写入文件，请只接入可信客户端。启动前设置 `OPEN_SOLID_MCP_DISABLED=1` 可关闭服务，设置 `OPEN_SOLID_MCP_ADDR=127.0.0.1:1207` 可改用其他端口。

如果要让客户端独立建模，可直接启动桌面可执行文件并传入 `--mcp-stdio --profile=text`，无需打开窗口或占用端口。使用 Python SDK 时，可传 `--mcp-http` 仅启动回环服务。两个独立模式都从空白工作区开始，可加 `--gb-views` 使用左视图与第一角法。退出前请显式保存。[接入示例和生命周期](desktop/MCP.md#启动独立建模进程)

## 试一试，让助手建一个法兰座

将下面的要求发给已连接的助手。也可以直接下载 [flange.osd](docs/examples/flange.osd)，在桌面版中用「文件 → 打开」查看同一个零件。

> 用 openSolid 的 `build_part` 在新标签页逐步创建法兰座，单位为 mm。以上视基准面原点为中心，做一块 110 × 80 × 12 的底板，四条竖边倒 R10 圆角。在板上同心叠加两个圆柱凸台，下层 Ø60 高 10，上层 Ø46 高 18。中心切一个 Ø28 通孔。用异型孔向导在四角做 4 个 ISO M8 柱形沉头通孔，孔中心距为 84 × 56，关于原点对称。完成后检查实体数、开边数和总高度。

| 第 2 步 · 底板和圆角 | 第 4 步 · 两级凸台 | 第 6 步 · 中心孔和安装孔 |
| :---: | :---: | :---: |
| ![底板四角已倒圆](docs/images/flange-step-2.jpg) | ![底板上叠加同心圆柱凸台](docs/images/flange-step-4.jpg) | ![法兰座中心通孔及四个沉头安装孔](docs/images/flange-step-6.jpg) |

这三张图来自 MCP 的 `inspect` 工具。传入 `{"what":"snapshot","view":"current"}` 时，助手可以按需查看当前三维视口。默认只返回文字摘要，不传原始网格。用 `{"what":"check"}` 检查几何，再从 `summary` 读取特征数和包围盒，即可核对结果。这个样件有 **6 个特征、1 个封闭实体、0 条开边，总高 40 mm**。

**无视觉模型** 可连接 `http://127.0.0.1:1206/mcp?profile=text`。从 `inspect` 的 `{"what":"summary"}` 开始，按需调用 `views` 读三视图和厚度、`section_view` 读截面、`pick` 取可见面、`ray` 沿空间射线测厚、`holes` 复核孔向导的孔位。`build_part` 支持 `dryRun:true` 试算。[用带孔板验证完整流程](desktop/MCP.md#纯文本建模与验证)。

<details>
<summary>查看截图所用的 build_part 参数</summary>

将以下 JSON 作为 `build_part` 的 `arguments` 传入。这里的 `offset` 从上视基准面量起，两个凸台分别从 12 mm 和 22 mm 处开始。中心孔从底面切入 42 mm，穿过总高 40 mm 的零件。

```json
{
  "newPart": true,
  "title": "法兰座",
  "mode": "live",
  "ops": [
    {"type": "primitive", "params": {
      "kind": "box", "plane": "top", "width": 110, "height": 80, "depth": 12
    }},
    {"type": "feature", "params": {
      "kind": "fillet", "radius": 10, "edgeFilter": "vertical"
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "offset": 12, "radius": 30, "depth": 10
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "offset": 22, "radius": 23, "depth": 18
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "op": "cut", "radius": 14, "depth": 42
    }},
    {"type": "feature", "params": {
      "kind": "hole", "plane": "top", "offset": 12, "standard": "ISO",
      "size": "M8", "holeType": "counterbore", "through": true,
      "points": [[-42, -28], [42, -28], [42, 28], [-42, 28]]
    }}
  ]
}
```

</details>

### 如何控制助手的修改

- **逐步查看** · `build_part` 的 `live` 模式每步刷新视口，也能逐步撤销。中途失败时，已提交的步骤会保留。先用 `inspect` 读取 `state`，确认从哪一步继续。
- **整批提交** · 省略 `mode` 时使用 `atomic` 模式，默认任一步失败就回滚整批。适合一次应用一组已经确定的修改。
- **避免覆盖手动修改** · 让助手先用 `inspect` 读取活动文档和 `revision`，再把修订号作为 `ifRevision` 传给 `manage_feature` 的 `update` 操作。期间若切换文档或修改了模型，服务会拒绝过期的写入。

MCP 共提供 11 个工具、3 个只读资源和 1 个内置提示词 `model_part`。助手还可以操作草图与参考几何、查询面和边、管理装配体、标注工程图及导出文件。完整参数和调用示例见 [MCP 手册](desktop/MCP.md)。

![openSolid Desktop 中通过 MCP 创建的法兰座，左侧特征树依次列出拉伸、圆角、切除和异型孔向导](docs/images/flange-workspace.png)

## 沿用 SolidWorks 的操作习惯

使用 MCP 的无草图建模时，助手只需给出长方体和圆柱的参数，openSolid 会自动生成可编辑的草图和特征。打开法兰座，在左侧设计树双击 **「拉伸3」**，属性管理器会显示上层凸台的深度 **18 mm**。将它改成 **14 mm** 并确认，零件总高会变为 **36 mm**。撤销一次即可恢复原高度。

| 想做什么 | 桌面版操作 |
| --- | --- |
| 从草图开始 | 选基准面或平面，进入草图，用 `L` 画直线、`R` 画矩形、`C` 画圆。用「智能尺寸」标注后，切到「特征」做拉伸或切除。 |
| 转动、平移、缩放 | 拖动鼠标中键旋转，按住 `Ctrl`（macOS 也可用 `⌘`）拖动中键平移，滚轮围绕光标缩放。双击中键或按 `F` 适合窗口。 |
| 切换观察方向 | 按空格打开视图定向。用 `Ctrl/⌘ + 7` 切到等轴测，`Ctrl/⌘ + 8` 正视于选定平面。 |
| 选中并投影边线 | 右键边线选「选择环」或「选择相切」。在草图中选面后按住 Ctrl 点孔边，可单独转换孔口。 |
| 框选多个对象 | 从左往右框选完全落在框内的对象，从右往左选中与框相交的对象。 |
| 快速找命令 | `S` 在光标旁打开快捷工具栏，`W` 搜索命令，`Enter` 确认特征，`Esc` 取消预览。 |

按 `L` 连续画线，双击结束链，`A` 在直线和相切圆弧之间切换。齿轮设置里开启「绘制时在屏幕上输入尺寸」后，点起点、输入长度、按 `Tab` 输入角度，再按 `Enter` 确认。旋转或缩放时默认开启「高分屏导航加速」，可在设置中关闭。

侧视默认是右视，新图纸使用第三角法。打开 **设置 → 视图与投影 → 国标习惯（左视图 · 第一角法）**，标准侧视、草图侧基准面、`Ctrl/⌘ + 4` 和 MCP 三视图会改用左视，新图纸采用第一角法。已保存的支撑和视图保留原方向。详见 [SolidCraft 对照和 SolidWorks 教程验收记录](docs/solidcraft-gap.md)。

### 从零件到工程图

在「特征」页选择「生成工程图」，或让助手调用 `drawing` 的 `create_from_doc`。下图使用同一个法兰座，在 A3 图纸上按第一视角放置标准三视图和等轴测图，再通过 MCP 调整布局、添加中心符号线和尺寸。

![法兰座的 A3 工程图，包含主视图、俯视图、左视图、等轴测图和尺寸标注](docs/images/flange-drawing.png)

改模型后可用 `drawing` 的 `inspect` 操作检查尺寸关联。其中 `local` 尺寸随视图移动，修改模型后需重新核对；`linked` 尺寸可随识别到的几何自动更新。

## 运行与项目结构

本文的 MCP、截图和快捷键均来自 **[跨平台桌面版](desktop/README.md)**，支持 macOS、Windows 和 Linux。它使用 Go、mygo、TypeScript 和 Three.js，支持零件（`.osd`）、装配体（`.osa`）和工程图（`.osdrw`）。

在 macOS 上准备 Go 1.27.4 和 Bun 1.4.x，从仓库根目录运行开发版。

```bash
cd desktop
bun install
bun run dev
```

在 `desktop/` 中运行 `bun run build` 打包 macOS 应用。Windows 和 Linux 由 [GitHub Actions](.github/workflows/desktop.yml) 构建。

**兼容性** · 桌面版可交换 FreeCAD `.FCStd` 零件几何，macOS、Windows 和 Linux 均提供 `.sldprt` 离线读取器，适用于部分闭合实体。可从部分新版文件恢复独立草图、几何关系和驱动尺寸。普通打开保留原实体。也可从「文件 → 重建 SOLIDWORKS 零件特征或装配配合…」尝试生成可编辑的拉伸、切除、整周旋转和柱根圆角。仅当精确重建与导入实体的双向差集为空且几何指标一致时才打开。部分参数与关联来自推断。Windows 上的 `.sldprt` 导出和 Fusion `.f3d` 交换仍需原厂应用，尚待实机验证。[`.sldasm`](desktop/README.md#离线打开-solidworks-装配体) 默认保留保存时的固定姿态，可选择恢复部分顶层配合。`.slddrw` 仅显示已保存的预览，暂不支持 `.f3z`。OCCT 7.9.3 用于受支持的零件重建及精确 STEP / IGES 交换。详见[桌面版说明](desktop/README.md#freecadsolidworks-与-autodesk-fusion-零件交换)。

## 许可证

openSolid 自有代码及文档采用 [MIT 许可证](LICENSE)。第三方依赖和随附资源保留各自的许可证与版权声明，包括 OCCT（LGPL 2.1 及 OCCT 例外）和 SLDPRT 读取库（Apache 2.0）。
