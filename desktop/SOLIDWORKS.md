# SOLIDWORKS 文件兼容性验证

## 如何选择交付文件

在 openSolid 中保留可编辑的 `.osd`、`.osa` 或 `.osdrw`。通过「文件 → 导出 SOLIDWORKS 文件（实验性）…」写出交换副本。Windows、macOS、Linux 均使用本地写入器。导出不连接 SOLIDWORKS，不需要网络或用户模板。批量转换和成对保存使用同一条离线路径，操作说明见[用户指南](GUIDE.md#实验性导出-solidworks-文件)。

| 文件 | 接收方可以查看的内容 | 交付前需另行核对 |
| --- | --- | --- |
| SLDPRT | 当前配置的闭合实体、开放片体或两者的组合，包含可转换的样条曲面、空腔及多个实体 | 不重建原特征树。材料按文档级处理，多材料件请另核质量。仅有网格或不支持的精确曲面可能拒绝转换。 |
| SLDASM | 内嵌虚拟组件、子装配（含已确认的空框架）、重复实例和固定位置 | 不恢复运动、配合或外部文件关系。缺失的零件不能凭预览补齐。核对隐藏件、明细表和装配加工。 |
| SLDDRW | 多页图纸、纸张尺寸、比例、纸面线段、文字注释及图片 | 图纸与三维模型不关联。表格和尺寸为纸面表达。1∶1 图纸的线条在草图中，其他比例在图纸格式中编辑。若输入仅有预览，输出图片的清晰度受原缓存限制。 |

写出时从当前模型构造容器、对象表、几何、引用及图纸记录。解析几何保留仅对当前会话中未修改且通过校验的导入件生效。转换器按支持的记录类型重新编号并写入几何及拓扑，不复制源文档的属性链、外部引用和宏。[固定记录的来源和重建方式](internal/exchange/swlayouts/README.md)列出所用的三个 MIT 授权项目。导出前后由 openSolid 独立回读。三维件还需要安装包内的 OCCT 与 SLDPRT 组件。检查报错时请先核对缺件、精确重建结果和支持范围，保留源文件。

## 复现步骤

先在 `desktop/` 下准备本平台的交换组件。以下示例使用 Windows PowerShell。第一步只运行 openSolid，macOS 与 Linux 上设置同名环境变量、切换到对应的组件路径后也可执行。测试会在临时目录下新建 `openSolid-check-*`，输出文件及导出前的对照数据。

```powershell
$env:OPEN_SOLID_OCCT_WORKER = (Resolve-Path .\resources\windows-amd64\occt\opensolid-occt.exe).Path
$env:OPEN_SOLID_SW_VERIFY_DIR = [IO.Path]::GetTempPath()
go test -v -count=1 -timeout=15m -run '^TestSolidWorksInteropFiles$' .
```

要复测自己下载的样件，可以在运行同一个测试前将 `OPEN_SOLID_SW_VERIFY_LIST` 设为一个 UTF-8 JSON 文件路径。使用非空数组列出要测试的文件，支持绝对路径和相对于清单的路径。请保留原装配的依赖目录。设置清单后只运行列出的样件，输出名带顺序编号。同名输入不会相互覆盖。大型样件需要相应延长 `-timeout`。

```json
["gear/spur gear_iso-20T.SLDPRT", "gear/ass-superGear-40-20.SLDASM", "gear/spur gear_iso-DrawingFile.SLDDRW"]
```

若有 Windows 版 SOLIDWORKS，可在单个空白会话中执行第二步。请使用上一步日志中 `Output` 打印的目录，只测试可信的本地副本。验证器不随程序安装，要求 Windows PowerShell、.NET Framework 编译器和随 SOLIDWORKS 安装的 Interop 程序集。当前检查器会调用高精度质量属性接口，实测环境为 2027 SP0。

```powershell
$dir = Read-Host '输入上一步 Output 对应的目录'
powershell.exe -NoProfile -File .\scripts\verify-solidworks.ps1 -Directory $dir
```

如果输入清单只含原始 SOLIDWORKS 文件，可以用以下命令替代第二步。它会按编号配对，在关闭输出件后另行只读打开原件。不要传入从外部取得、未经检查的路径清单。

```powershell
powershell.exe -NoProfile -File .\scripts\verify-solidworks.ps1 -Directory $dir -ReferenceList $env:OPEN_SOLID_SW_VERIFY_LIST
```

[验证器](scripts/VerifySolidWorks.cs)使用 [OpenDoc6](https://help.solidworks.com/2025/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.ISldWorks~OpenDoc6.html) 以静默、只读模式打开文件，记录版本、实际文件名、文档类型、[错误](https://help.solidworks.com/2026/English/api/swconst/SOLIDWORKS.Interop.swconst~SOLIDWORKS.Interop.swconst.swFileLoadError_e.html)和[警告](https://help.solidworks.com/2024/English/api/swconst/SOLIDWORKS.Interop.swconst~SOLIDWORKS.Interop.swconst.swFileLoadWarning_e.html)。它只关闭自己验证的文档，丢弃内存中的重建结果。每个文件输出一行 JSON。关闭后检查会话是否为空，最后再检查进程是否仍在响应。请同时检查脚本退出状态。若校验失败，进程返回非零值。

- `ok` 表示输出件通过了检查，包括打开时错误和警告均为零。只有 `compareSource` 同为真时，才有相邻的 `.expected.json` 参与比对。单独传入其他目录只能做打开检查和文档内部检查。
- `matchesOriginal` 单独记录原件对照结果。原件打开警告保留在 `originalWarnings` 中。缺少输出、原件打不开、零件实体数或隐藏体积不符、装配组件数或位置不符、三维体积或图纸设置不符，都会使带清单的验证返回失败。输出件即使能正常打开、重建，也可能不符合原件。
- `placements` 和 `groupPlacements` 分别记录活动零件、子装配的位姿数。按两类分别检查世界变换矩阵，重复位置按出现次数计。若原装配正常加载时位置不一致，再用 SOLIDWORKS 的「仅查看」模式读一次保存的显示位置，另记为 `matchesSavedPlacements`。该结果只用来区分保存位置和重新求解后的状态，正常加载的差异仍计为失败。
- 用 [IComponent2.GetBodies3](https://help.solidworks.com/2026/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IComponent2~GetBodies3.html) 读取每个位置对应的零件实体。按实例核对实体数和体积，可发现切除结果分配给其他同名零件的问题。`checkedInstances` 记录核对数量，`compareInstanceGeometry` 表明是否与导出前逐个定义的 OCCT 测量值进行了对照。旧版对照文件只含位置。原件与重建前后的逐实例比对独立进行。「仅查看」模式只比对位姿。
- 逐实例测量时，只有每个实体都标为 `swNormalBody_e`、零件活动配置与引用配置相同且实体数一致，才使用零件文档的二级精度体积。初次读数可能仍来自低精度缓存。逐个定义重算并要求两次连续结果在 10⁻⁷ 相对容差或 10⁻⁶ mm³ 绝对容差内一致，四次仍不稳定则报错。`definitionVolumes` 和 `originalDefinitionVolumes` 分别记录输出和原件中符合该条件的数量。装配加工产生的实例实体仍用 [IBody2.GetMassProperties](https://help.solidworks.com/2026/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IBody2~GetMassProperties.html) 分别测量。后者没有可指定的精度级别。例如直四发动机的活塞头在原装配中的单实体读数为 16526.08066 mm³，相同配置的零件单独打开后测得 16525.88937 mm³。
- 零件核对实体数、可识别的隐藏状态、独立曲面面数及面积。装配体核对组件计数、解析状态和各零件相对于装配原点的刚体变换。两者均在强制重建前后对每种零件的实体及片体调用 [IBody2.Check3](https://help.solidworks.com/2022/english/api/sldworksapi/SOLIDWORKS.Interop.sldworks~SOLIDWORKS.Interop.sldworks.IBody2~Check3.html)，检查坏边、曲面自交、几何连续性等。通过检查的实体和片体总数记为 `checkedBodies`。使用 [GetMassProperties2](https://help.solidworks.com/2024/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IModelDocExtension~GetMassProperties2.html) 的最高精度（2）比较源体积与 SOLIDWORKS 体积，再执行强制重建。源模型比对和重建前后比对的体积与独立曲面面积相对差上限分别为 10⁻⁵ 和 10⁻⁷，绝对容差下限分别为 10⁻⁶ mm³ 和 10⁻⁶ mm²。
- 对可识别的矩形样条片体和偏移薄壁，[验证脚本](scripts/SurfaceIntegral.cs)还使用 SOLIDWORKS 的 [ISurface.Evaluate](https://help.solidworks.com/2020/english/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.ISurface~Evaluate.html) 读取位置及一阶导数，沿各节点区间积分。核对四条边界并确认两种积分阶数收敛后使用积分值。例子 `normal-canopy.osd` 的文档质量属性体积为 2880.688119 mm³，按曲面分段积分为 2880.720322 mm³，与源模型相符。日志另列 `openedMassPropertyMM3` 及 `rebuiltMassPropertyMM3`，保留两次原始读数。
- 工程图逐页激活，检查名称、顺序、活动页、纸张宽高、比例以及是否有图元。还需查看实际排版，特别是文字、表格、遮挡和超出纸面的视图。
- GitHub Actions 只运行第一步。真实 SOLIDWORKS 检查独立进行，不需要在 CI 机器上安装 SOLIDWORKS。

## 实机记录与样件

在 Windows 的 SOLIDWORKS Design 2027 SP0（API 35.0.0）中，使用测试副本进行只读验证。结果按具体样件记录，不代表所有版本和模型。

- [仓库测试集](solidworks_validation_test.go)中的 10 件零件、5 件装配和 5 份工程图（6 页）通过验证，20 份输出的打开错误和警告均为零。其中包括 100 个实体的环形阵列、两个纯曲面件、样条凸轮和手柄、薄壁罩、两级滑台和双页焊件图。5 件装配共 20 个零件、5 个子装配的世界坐标变换一致，含两个空定位框架。联接板使用当前标准件库及指定的板件加工范围，旧版 v5 夹具中的螺钉与轴承切削方向无效，原文件仍被拒绝。原始焊件图的 1∶1 辅助视图与表格重叠并超出纸面，导出照原样保留。带 `-book` 的对照副本将辅助视图调为 1∶8，并用 1∶2 A4 纵向图作为活动页。
- 实机检查了检验安装板、形位公差、焊件和高级视图共 5 页。原生注释单独计算全宽字符的间距、旋转及对齐，避免中文沿用窄工程字体的间距。着色视图的透明区域可透出底色及图线。SOLIDWORKS 的字体回退仍可能使文字宽度与预览不同，请检查紧凑的表格和引出线。
- 扩展检查了 69 份仓库样件，63 份输出通过 SOLIDWORKS 检查（46 件零件、10 件装配、7 份图纸）。其余 6 份在写出前报告问题。除旧版联接板外，`knit.osd`、`sketch2d-adv-plate.osd` 和 `sketch3d-pipe-frame.osd` 存在仅网格特征，`missing-hole.osdrw` 的尺寸引用失效，`loose-end.osd` 没有可导出的几何。各测试集有重合，请勿相加。
- 对于公开三维样件，先将原始文件读入 openSolid，导出到空目录，再分别用 openSolid 和 SOLIDWORKS 读回。在原件也能独立打开时，另比较同一配置的原件与输出件体积。下表链接固定到测试时的来源版本。公开测试模型未随程序分发。
- 同批对照的 43 份公开文件含 40 件零件、2 件装配（17 个零件位置）和 1 份三页图纸。输出件打开错误和警告均为零，43 份原件对照均通过。原件中有两份打开警告。另对照了含柔性子装配的发动机组，5 个装配体的 72 个零件位置一致。

| 来源 | 核对范围 |
| --- | --- |
| [2∶1 齿轮传动](https://github.com/Parsahm86/Design-of-a-2-1-Spur-Gear-Drive-solidworks/tree/284bb5728edf9a63b758886d5946213540759d25)、[单级齿轮箱](https://github.com/ShreyanshGupta05/Single-stage-spur-gearbox/tree/6414f5bce1243ca097e3503ab6ba728deb2896b8)、[发动机](https://github.com/joshmapili/Engine-Design-Parts-and-Assembly-Using-SolidWorks/tree/3e565fe03c9eaa8c71f8d4d58174512c64d42beb) | 19 个零件，包括齿轮、箱体、双实体轴封、活塞及曲轴。另检查 2 组件齿轮装配和 15 组件发动机装配。未补齐齿轮箱总装缺少的 Toolbox 零件。 |
| [直列四缸发动机](https://github.com/safwanikbal/Inline-4-Internal-Combustion-Engine-Solidworks/tree/e021519b284f96e151a921a4a030b7800068208b)、上述齿轮传动 | 装配工程图和齿轮工程图共 4 页。逐页缩略图为 640 × 480。核对活动页并去掉白边后，分别获得 989 × 764 和 992 × 702 像素的静态图，适合检查版面，不能用于精确量测。 |
| [工业机械臂](https://github.com/FryFr/Industria_Robotics_Arm_Project/tree/6785544580d56fa0ec4a38450087d967950f345f)、[机器人项目](https://github.com/nyanekere/SolidWorks-Robotic-Arm-Project/tree/093a8f88a158a9ad95c4a93ad728fd9b1a61f9e4) | 另检查了 27 份单页工程图的静态导出。连同上一行的两份，29 份输出共 31 页，全部可打开，错误和警告均为零。此组部分原件在当前 SOLIDWORKS 会话返回 65536，不能用输出件打开成功来证明与原件完全一致。 |
| [行星齿轮减速器](https://github.com/MrJoenin/Robot-Actuator-Planetary-Gear-box-/tree/9cf8be659bff3fd26dd1e7bf56f69f62b4bfb680) | `carrier.SLDPRT` 的 4 个实体中有 1 个隐藏，体积约 2562.36 mm³。总装 `Assem7.SLDASM` 缺少引用，不计为通过。 |
| [水泵上盖](https://github.com/FLagbusted/submersible-water-pump-3d-model/tree/ba78a8ce9d260a11aedb74807c137cc9b926e89d) | `upper part.SLDPRT` 含 2 个实体和 1 个开放片体。原件与输出件在 SOLIDWORKS 中测得体积 12857.929094 mm³，独立曲面面积 2335.022984 mm²。 |
| [机械臂](https://github.com/Z-billi/roboArm/tree/b0071f6844370981ce9442562431a37a596f8f93) | 核对了轴承内外圈、628 面大齿轮、座体和中臂膀。`装配体1.SLDASM` 导出的 28 个零件位置与「仅查看」读到的保存位置一致。正常打开原件时有 15 个位置发生变化，因此 `matchesOriginal` 为假。`装配体2.SLDASM` 中两个空夹爪框架与 20 个零件的位置和体积通过对照。仅底座和其中一台步进电机有装配切除，切除量分别约为 3.37 和 42.22 mm³。原件和输出件在 SOLIDWORKS 中的总体积为 1842163.320694 和 1842163.324138 mm³。 |
