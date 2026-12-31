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

[MCP 接入与工具参考](desktop/MCP.md) · [运行桌面版](#运行与项目结构)

**试用 3.7 的随动量柱**　打开[带偏心孔的月牙](desktop/testdata/advanced/crescent-stop.osd)，在配置管理器里从「外扩」切换到「内收」，再选「直壁」。黄铜量柱沿同一条侧壁交线定位，高度依次为 2.850、1.629 和 2.900 mm。[查看建模步骤](desktop/README.md#试用月牙拔模和随动量柱) · [性能实测](desktop/MODELING_PERFORMANCE.md)

![外扩配置中的月牙、偏心孔和黄铜量柱](docs/images/v3.7.0-crescent-stop.png)

[月牙分度与可调轴](desktop/testdata/advanced/crescent-axis.osd)展示了另一个用法。把八等分切换为倾轴六等分，原件和第一个副本上的[两个测点](desktop/README.md#用倾轴阵列核对拓扑命名)仍沿各自的交线距上端 1.25 mm。

直接启动时，MyGo 原生[主页](docs/images/desktop-home.png)会弹出。可以新建零件、装配体或工程图，也可以打开最近的文件和文件夹。最近文档最多显示十条，带「恢复」标记的项目会以未保存的副本打开。

点击主页或标题栏的齿轮，在「设置 → 外观 → 语言」切换简体中文、英语或日语。确认后立即生效，下次启动会保留选择。

## 材质与渲染

在零件或装配体的[渲染工具页](desktop/README.md#材质与渲染)中，用普通视口取景，设置外观、环境光、相机和输出尺寸。点击「开始渲染」后，CPU 光线追踪器会将图片保存为 PNG 或 JPEG。下图用[齿轮副样件](desktop/testdata/r5/gear-pair.osa)渲染，两个齿轮分别使用拉丝钢和铜外观。

![齿轮副渲染结果](docs/images/render-gears.jpg)

可为整个零件或单个实体指定金属、塑料、玻璃等材质，在视口中比较反射、高光和透光效果。材料密度参与质量和重心计算。装配实例可继承零件材质，也可单独设置外观。

![材质与渲染](docs/images/impeller-workspace.png)

硼硅玻璃 | 石墨黑 ABS | 黄铜
--- | --- | ---
![硼硅玻璃](docs/images/window-glass.jpg) | ![石墨黑 ABS](docs/images/window-abs.jpg) | ![黄铜](docs/images/window-brass.jpg)

## 专业机械设计

从[四边托盘](desktop/testdata/mechanical/tray.osd)、[钣金支架](desktop/testdata/mechanical/miter-bracket.osd)、[焊接框架](desktop/testdata/mechanical/stitch-weld.osd)和[塑料外壳](desktop/testdata/mechanical/housing.osd)开始，修改斜接法兰、断续角焊缝或螺丝柱，检查展开轮廓、焊缝总长和面壁厚。

打开[传动装配](desktop/testdata/mechanical/drive-train.osa)，选择「传动与运动 → 运动研究」。将时间轴拖到 1 秒，观察皮带、链条与偏心凸轮联动，查看从动件的 10 mm 升程。可以导出位置、速度和加速度 CSV。计算范围为配合运动学，详见[示例和限制](desktop/GUIDE.md#专业机械设计)。

## 装配直线行程检查

选择移动件和参照件，设置方向和扫描范围，即可查看可移动区间及两端的重心。拖动滑块或播放动画可预览运动，关闭后恢复原位。检查只覆盖所选两件，有限采样可能漏掉狭窄的干涉区域。

![装配直线行程检查](docs/images/travel-workspace.png)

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

## MCP 建模与几何检查

助手可以批量创建特征、预览修改并检查实体是否闭合。`inspect` 可按需返回视口截图、截面、孔位和包围盒。

圆角 | 凸台 | 通孔与沉头孔
:---: | :---: | :---:
![圆角](docs/images/flange-step-2.jpg) | ![凸台](docs/images/flange-step-4.jpg) | ![通孔与沉头孔](docs/images/flange-step-6.jpg)

**无视觉模型** 可连接 `http://127.0.0.1:1206/mcp?profile=text`。从 `inspect` 的 `{"what":"summary"}` 开始，按需调用 `views` 读三视图和厚度、`section_view` 读截面、`pick` 取可见面、`ray` 沿空间射线测厚、`holes` 复核孔向导的孔位。`build_part` 支持 `dryRun:true` 试算。[纯文本建模与验证](desktop/MCP.md#纯文本建模与验证)。

### 如何控制助手的修改

- **逐步查看** · `build_part` 的 `live` 模式每步刷新视口，也能逐步撤销。中途失败时，已提交的步骤会保留。先用 `inspect` 读取 `state`，确认从哪一步继续。
- **整批提交** · 省略 `mode` 时使用 `atomic` 模式，默认任一步失败就回滚整批。适合一次应用一组已经确定的修改。
- **避免覆盖手动修改** · 让助手先用 `inspect` 读取活动文档和 `revision`，再把修订号作为 `ifRevision` 传给 `manage_feature` 的 `update` 操作。期间若切换文档或修改了模型，服务会拒绝过期的写入。

MCP 共提供 11 个工具、3 个只读资源和 1 个内置提示词 `model_part`。助手还可以操作草图与参考几何、查询面和边、管理装配体、标注工程图及导出文件。完整参数和调用示例见 [MCP 手册](desktop/MCP.md)。

![可编辑的特征树与三维视口](docs/images/flange-workspace.png)

## 沿用 SolidWorks 的操作习惯

双击特征树中的特征即可编辑尺寸。确认后，模型按特征顺序重建。通过 MCP 创建的基本体也保留可编辑的草图和特征。

| 想做什么 | 桌面版操作 |
| --- | --- |
| 从草图开始 | 选基准面或平面，进入草图，用 `L` 画直线、`R` 画矩形、`C` 画圆。用「智能尺寸」标注后，切到「特征」做拉伸或切除。 |
| 转动、平移、缩放 | 拖动鼠标中键旋转，按住 `Ctrl`（macOS 也可用 `⌘`）拖动中键平移，滚轮围绕光标缩放。双击中键或按 `F` 适合窗口。 |
| 切换观察方向 | 按空格打开视图定向。用 `Ctrl/⌘ + 7` 切到等轴测，`Ctrl/⌘ + 8` 正视于选定平面。 |
| 选中并投影边线 | 右键边线选「选择环」或「选择相切」。在草图中选面后按住 Ctrl 点孔边，可单独转换孔口。 |
| 框选多个对象 | 从左往右框选完全落在框内的对象，从右往左选中与框相交的对象。 |
| 快速找命令 | `S` 在光标旁打开快捷工具栏，`W` 搜索命令，`Enter` 确认特征，`Esc` 取消预览。 |

按 `L` 连续画线，双击结束链，`A` 在直线和相切圆弧之间切换。齿轮设置里开启「绘制时在屏幕上输入尺寸」后，点起点、输入长度、按 `Tab` 输入角度，再按 `Enter` 确认。旋转或缩放时默认开启「高分屏导航加速」，可在设置中关闭。

侧视默认是右视，新图纸使用第三角法。打开 **设置 → 视图与投影 → 国标习惯（左视图 · 第一角法）**，标准侧视、草图侧基准面、`Ctrl/⌘ + 4` 和 MCP 三视图会改用左视，新图纸采用第一角法。已保存的支撑和视图保留原方向。

### 从零件到工程图

从零件生成工程图后，可布置标准三视图和等轴测图，添加中心符号线与尺寸。MCP 也支持创建视图和调整布局。

![工程图视图与尺寸标注](docs/images/flange-drawing.png)

改模型后可用 `drawing` 的 `inspect` 操作检查尺寸关联。其中 `local` 尺寸随视图移动，修改模型后需重新核对；`linked` 尺寸可随识别到的几何自动更新。

## 运行与项目结构

本文的 MCP、截图和快捷键均来自 **[跨平台桌面版](desktop/README.md)**，支持 macOS、Windows 和 Linux。它使用 Go、mygo、TypeScript 和 Three.js，支持零件（`.osd`）、装配体（`.osa`）和工程图（`.osdrw`）。

在 macOS 上准备 Go 和 Bun，从仓库根目录运行开发版。

```bash
cd desktop
bun install
bun run dev
```

在 `desktop/` 中运行 `bun run build` 打包 macOS 应用。Windows 和 Linux 由 [GitHub Actions](.github/workflows/desktop.yml) 构建。

**兼容性** · 桌面版可交换 FreeCAD `.FCStd` 零件几何，macOS、Windows 和 Linux 均提供 `.sldprt` 离线读取器，可读取受支持的闭合实体和开放曲面。可从部分新版文件恢复独立草图、几何关系和驱动尺寸。普通打开保留原实体。也可从「文件 → 重建 SOLIDWORKS 零件特征或装配配合…」尝试生成可编辑的拉伸、切除、整周旋转和柱根圆角。仅当精确重建与导入实体的双向差集为空且几何指标一致时才打开。部分参数与关联来自推断。三平台都可由 openSolid [离线导出 SOLIDWORKS 文件](desktop/GUIDE.md#实验性导出-solidworks-文件)，支持最终实体、独立曲面、固定装配和非关联图纸。已在 Windows 的 SOLIDWORKS 2027 SP0 上只读打开样件并检查重建结果，见[验证记录与限制](desktop/SOLIDWORKS.md)。Fusion `.f3d` 交换仍需原厂应用。[`.sldasm`](desktop/GUIDE.md#离线打开-solidworks-装配体) 默认保留保存时的固定姿态，可选择恢复部分顶层配合。`.slddrw` 可读取已保存的预览和部分静态矢量图元。暂不支持 `.f3z`。OCCT 用于受支持的零件重建及精确 STEP / IGES 交换。详见[桌面版说明](desktop/GUIDE.md#freecadsolidworks-与-autodesk-fusion-零件交换)。

## 许可证

openSolid 自有代码及文档采用 [MIT 许可证](LICENSE)。第三方依赖和随附资源保留各自的许可证与版权声明，包括 OCCT（LGPL 2.1 及 OCCT 例外）和 SLDPRT 读取库（Apache 2.0）。
