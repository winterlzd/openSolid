# SOLIDWORKS 文件兼容性验证

## 如何选择交付文件

在 openSolid 中保留可编辑的 `.osd`、`.osa` 或 `.osdrw`。通过「文件 → 导出 SOLIDWORKS 文件（实验性）…」写出交换副本。Windows、macOS、Linux 均使用本地写入器。导出不连接 SOLIDWORKS，不需要网络或用户模板。批量转换和成对保存使用同一条离线路径，操作说明见[用户指南](GUIDE.md#实验性导出-solidworks-文件)。

| 文件 | 接收方可以查看的内容 | 交付前需另行核对 |
| --- | --- | --- |
| SLDPRT | 当前配置的闭合实体、开放片体或两者的组合，包含可转换的样条曲面、空腔及多个实体 | 不重建原特征树。材料按文档级处理，多材料件请另核质量。仅有网格或不支持的精确曲面可能拒绝转换。 |
| SLDASM | 内嵌虚拟组件、子装配（含已确认的空框架）、重复实例、显隐、明细表排除设置和当前显示位置。每个零件要有实体，可带独立片体 | 固定位置，不恢复爆炸步骤、运动、配合或外部文件关系。缺失的零件不能凭预览补齐。核对隐藏件、明细表和装配加工。 |
| SLDDRW | 多页图纸、纸张尺寸、比例、纸面线段、文字注释及图片 | 图纸与三维模型不关联。表格和尺寸为纸面表达。1∶1 图纸的线条在草图中，其他比例在图纸格式中编辑。若输入仅有预览，输出图片的清晰度受原缓存限制。 |

写出时从当前模型构造容器、对象表、几何、引用及图纸记录。只有导入后未修改且通过校验的零件才可保留解析几何。转换器按支持的记录类型重新编号并写入几何及拓扑，不复制源文档的属性链、外部引用和宏。[固定记录的来源和重建方式](internal/exchange/swlayouts/README.md)列出所用的三个 MIT 授权项目。导出前后由 openSolid 独立回读。三维件还需要安装包内的 OCCT 与 SLDPRT 组件。检查报错时请先核对缺件、精确重建结果和支持范围，保留源文件。

`.osd` 和 `.osa` 可选存放一份由 openSolid 重建的解析几何记录。它能减少样条、相切过渡和曲面接缝再次转换时的误差。记录按独立归档去重，单份限 8 MiB 加帧头，合计限 32 MiB。打开工程时只解析数据。再次导出时，openSolid 在私有目录生成候选文件，独立读回并重新编码。只有当前 B-Rep 和重新编码的几何记录均逐字节一致时，才继续对该文件执行常规发布检查。旧文件、记录不符或编辑过几何时，从当前模型重新转换并照常校验。保存记录可能增大工程文件。

导出多实体零件时保留明确设置的实体显隐，顺序变化时按照几何特征重新匹配。混合显隐的实体无法可靠对应时会中止导出。视口的临时「孤立」与悬停预览不改变交付文件。

装配内嵌文档的内部名称连同编号最多占 31 个 UTF-16 代码单元，实例树保留独立的名称。实测超过 31 个单元时，SOLIDWORKS 可能报告打开成功，随后压缩引用该零件的全部实例。用中文和补充平面字符分别做了边界测试。验收时请检查每个未压缩实例及其引用，不能只看打开结果。

导出装配前请确认当前展开比例。需要交付收拢状态时请先收拢。读入的爆炸视图仅支持核对通过的顶层组件平移，保存至 `.osa` 后可调整。验证时分别核对装配坐标和显示坐标，避免把收拢时的物理位置当作展开时的显示位置。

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

若原装配的零件在其他目录，可在第一步设置 `OPEN_SOLID_SW_VERIFY_ROOTS`。使用系统的路径列表分隔符连接多个绝对目录，Windows 用分号，macOS 和 Linux 用冒号。仅对 `.sldasm` 输入生效。此时导入使用「打开 SOLIDWORKS 装配体并定位引用」的完整引用检查。若原件仅在恢复文件名后才能由 SOLIDWORKS 打开，第二步应传入单独的对照清单，并先核对文件内容和清单顺序。

若有 Windows 版 SOLIDWORKS，可在单个空白会话中执行第二步。请使用上一步日志中 `Output` 打印的目录，只测试可信的本地副本。验证器不随程序安装，要求 Windows PowerShell、.NET Framework 编译器和随 SOLIDWORKS 安装的 Interop 程序集。当前检查器会调用高精度质量属性接口，实测环境为 2027 SP0。

```powershell
$dir = Read-Host '输入上一步 Output 对应的目录'
powershell.exe -NoProfile -File .\scripts\verify-solidworks.ps1 -Directory $dir
```

要测试缺件恢复，可让第一步使用缺少外部引用的目录，验证时另备一个含完整引用的目录。按同一顺序在第二份清单列出同名、内容相同的源装配副本，将该清单交给 `-ReferenceList`。这样可以让 SOLIDWORKS 解析所有原始零件，避免它在只读打开时等待手动定位。没有完整原件时，单独记录输出自检结果。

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
- 零件用 [IBody2.GetExtremePoint](https://help.solidworks.com/2025/english/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IBody2~GetExtremePoint.html) 测量模型在 X、Y、Z 三轴上的最小和最大坐标。对比原件时每个坐标最多相差 0.002 mm，重建前后最多相差 0.00001 mm。这样可区分体积接近的钣金折弯件与展开件。六个极值仍无法保证每个内孔的位置一致。
- 零件还核对实体数、可识别的隐藏状态、独立曲面面数及面积。装配体核对组件计数、解析状态和各零件相对于装配原点的刚体变换。通过 [IComponent2.GetBodies3](https://help.solidworks.com/2026/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IComponent2~GetBodies3.html) 分别取每个实例的实体和片体，逐一比对实体体积、独立曲面面数和面积。两者均在强制重建前后对每种零件的实体及片体调用 [IBody2.Check3](https://help.solidworks.com/2022/english/api/sldworksapi/SOLIDWORKS.Interop.sldworks~SOLIDWORKS.Interop.sldworks.IBody2~Check3.html)，检查坏边、曲面自交、几何连续性等。通过检查的实体和片体总数记为 `checkedBodies`。零件使用 [GetMassProperties2](https://help.solidworks.com/2024/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IModelDocExtension~GetMassProperties2.html) 的最高精度（2）比较源体积与 SOLIDWORKS 体积，再执行强制重建。体积和独立曲面面积的源模型比对与重建前后比对采用的相对差上限分别为 10⁻⁵ 和 10⁻⁷，绝对容差下限分别为 10⁻⁶ mm³ 和 10⁻⁶ mm²。
- 脚本要求单个空白会话。只关闭本轮实际打开并复核路径的文档。关闭前后均等待 [SOLIDWORKS 空闲事件](https://help.solidworks.com/2026/English/api/sldworksapi/SOLIDWORKS.Interop.sldworks~SOLIDWORKS.Interop.sldworks.DSldworksEvents_OnIdleNotifyEventHandler.html)，让延迟的引用和状态栏消息先处理完。启动脚本后请等它结束再打开其他文档。
- 装配体对每个零件实例和子装配分别读取隐藏标记和 [GetExcludeFromBOM2](https://help.solidworks.com/2025/english/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IComponent2~GetExcludeFromBOM2.html) 的当前配置值，在位置、姿态和几何相符的候选中逐项匹配。父装配的状态不会写进子级。仅查看模式只核对保存位置。
- 装配体始终以 [IMassProperty2.Volume](https://help.solidworks.com/2022/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IMassProperty2~Volume.html) 为准。对整个装配启用高精度和包含隐藏组件，执行 [Recalculate](https://help.solidworks.com/2026/english/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IMassProperty2~Recalculate.html)，不选中任何单件。打开、重建和原件对照三个阶段分别保留 `opened`、`rebuilt`、`original` 前缀的 `ExtensionMM3` 和 `InstanceSumMM3`。前者来自文档扩展接口，后者是实测逐实例体积之和。若各零件均无实例加工、使用活动配置且缩放为 1，另要求实例之和与总成结果在 10⁻⁵ 相对容差或 10⁻⁶ mm³ 绝对容差内相符。
- 对可识别的矩形样条片体和偏移薄壁，[验证脚本](scripts/SurfaceIntegral.cs)还使用 SOLIDWORKS 的 [ISurface.Evaluate](https://help.solidworks.com/2020/english/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.ISurface~Evaluate.html) 读取位置及一阶导数，沿各节点区间积分。核对四条边界并确认两种积分阶数收敛后使用积分值。例子 `normal-canopy.osd` 的文档质量属性体积为 2880.688119 mm³，按曲面分段积分为 2880.720322 mm³，与源模型相符。日志另列 `openedMassPropertyMM3` 及 `rebuiltMassPropertyMM3`，保留两次原始读数。
- 工程图逐页激活，检查名称、顺序、活动页、纸张宽高、比例以及是否有图元。还需查看实际排版，特别是文字、表格、遮挡和超出纸面的视图。
- GitHub Actions 只运行第一步。真实 SOLIDWORKS 检查独立进行，不需要在 CI 机器上安装 SOLIDWORKS。

## 实机记录与样件

在 Windows 的 SOLIDWORKS Design 2027 SP0（API 35.0.0）中，使用测试副本进行只读验证。结果按具体样件记录，不代表所有版本和模型。

- [仓库测试集](solidworks_validation_test.go)中的 13 件零件、7 件装配和 5 份工程图（6 页）通过验证，25 份输出的打开错误和警告均为零。其中包括 100 个实体的环形阵列、三个纯曲面件、样条凸轮和手柄、薄壁罩、混合实体和片体的装配、两级滑台和双页焊件图。7 件装配共 30 个零件实例、7 个子装配的世界坐标变换和显隐、明细表排除设置一致，含两个空定位框架。重复零件样件覆盖四种显隐和排除组合，重建前后 10 个组件中各有 5 个隐藏、5 个排除。联接板使用当前标准件库及指定的板件加工范围，旧版 v5 夹具中的螺钉与轴承切削方向无效，原文件仍被拒绝。原始焊件图的 1∶1 辅助视图与表格重叠并超出纸面，导出照原样保留。带 `-book` 的对照副本将辅助视图调为 1∶8，并用 1∶2 A4 纵向图作为活动页。
- 上述 25 份文件共检查 141 个实体或片体。13 件零件重建前后的六个极值不变。另对 13 件公开装配核对 166 个零件位置和 6 个子装配位置，含发动机、水泵、差速器和齿轮箱。13 份输出的打开错误和警告均为零，均通过原件对照。部分原件有打开警告。
- 在 [四实体板](testdata/phase0/sketch2d-adv-plate.osd) 中隐藏第一个和第三个实体后另行导出。SOLIDWORKS 读到 2 个可见、2 个隐藏实体，隐藏体积分别为 75005.5223 和 4873.1036 mm³。另将沉头孔板唯一的实体隐藏，读到 0 个可见实体和 1 个隐藏实体。两份文件打开、重建均通过。
- 实机检查了检验安装板、形位公差、焊件和高级视图共 5 页。原生注释单独计算全宽字符的间距、旋转及对齐，避免中文沿用窄工程字体的间距。着色视图的透明区域可透出底色及图线。SOLIDWORKS 的字体回退仍可能使文字宽度与预览不同，请检查紧凑的表格和引出线。
- 在一个空白会话中同时打开 2 件零件、5 件装配和 2 份图纸，连同内嵌文档共 34 个。加载完成后再次核对各文档的路径、图纸列表、三维体积及 20 个零件实例的位置和实体，9 份主文件的打开错误和警告均为零。另将 4 件零件、5 件装配和 3 份图纸读回并再次导出，12 份输出与前一轮文件通过 SOLIDWORKS 对照。
- 图纸设置相同仍可能发生图面位移。另以 5 份本地导出件和 3 份公开图纸（齿轮、直四发动机和机械臂）为输入，连续进行三轮离线导入和导出。第一轮进入静态审阅布局后，8 份文件共 11 页的逐页图像、静态矢量数据和活动页预览在三轮间均保持一致。第三轮在 SOLIDWORKS 中全部通过只读打开和上一轮图纸设置对照。另查看了齿轮总装、检验板和焊件图的底部说明。[回归测试](internal/exchange/slddrw_review_test.go)还覆盖保存为 `.osdrw` 再导出和纸张方向变化。
- 扩展检查了 69 份仓库样件。首轮 63 份通过，补齐 `sketch2d-adv-plate.osd`、`sketch3d-pipe-frame.osd` 和 `knit.osd` 的精确导出并复核后，共 66 份通过。四个独立拉伸分别写入零件复核体积，最大相对差低于 0.1 ppm。三维折线路径扫描体积在 openSolid 中为 3263.106481 mm³，SOLIDWORKS 中为 3263.105836 mm³。其余 3 份在写出前报告问题。除旧版联接板外，`missing-hole.osdrw` 的尺寸引用失效，`loose-end.osd` 没有可导出的几何。各测试集有重合，请勿相加。
- [旧版三片曲面](testdata/advanced/knit.osd)的精确面积为 764.487378 mm²，SOLIDWORKS 常规整件读数为 764.496597 mm²，相差 12.06 ppm。[只读测量脚本](scripts/SurfaceIntegral.cs) 用 [CreateSheetBody](https://help.solidworks.com/2025/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IFace2~CreateSheetBody.html) 在内存中分别测量两个带边界的平面，再在 SOLIDWORKS 返回的完整样条面上分别做 12 阶和 16 阶积分。两次合计均为 764.487378 mm²，强制重建后复核一致。以圆弓形公式和独立的 G2 截面积分计算得到相同结果。保留原 10 ppm 校验阈值。脚本不会保存模型。
- 对于公开三维样件，先将原始文件读入 openSolid，导出到空目录，再分别用 openSolid 和 SOLIDWORKS 读回。在原件也能独立打开时，另比较同一配置的原件与输出件体积。下表链接固定到测试时的来源版本。公开测试模型未随程序分发。
- 同批对照的 60 份公开文件含 57 件零件、2 件装配（17 个零件位置）和 1 份三页图纸。输出件打开错误和警告均为零，60 份原件对照均通过。原件中有两份打开警告。含柔性子装配的发动机组共对照 5 个装配体，72 个零件位置一致。
- [机械臂子装配](https://github.com/nyanekere/SolidWorks-Robotic-Arm-Project/tree/093a8f88a158a9ad95c4a93ad728fd9b1a61f9e4)含 28 个零件实例。openSolid 的体积为 2630708.111126 mm³。SOLIDWORKS 整个装配高精度重算和逐实例求和均为 2630708.326973 mm³，重建后不变。另一个读数 `GetMassProperties2(2,…)` 为 2630753.366841 mm³，超出源模型对照容差。复测前后的原始差异保留在日志中。

| 来源 | 核对范围 |
| --- | --- |
| [2∶1 齿轮传动](https://github.com/Parsahm86/Design-of-a-2-1-Spur-Gear-Drive-solidworks/tree/284bb5728edf9a63b758886d5946213540759d25)、[单级齿轮箱](https://github.com/ShreyanshGupta05/Single-stage-spur-gearbox/tree/6414f5bce1243ca097e3503ab6ba728deb2896b8)、[发动机](https://github.com/joshmapili/Engine-Design-Parts-and-Assembly-Using-SolidWorks/tree/3e565fe03c9eaa8c71f8d4d58174512c64d42beb) | 19 个零件，包括齿轮、箱体、双实体轴封、活塞及曲轴。另检查 2 组件齿轮装配和 15 组件发动机装配。未补齐齿轮箱总装缺少的 Toolbox 零件。 |
| [直列四缸发动机](https://github.com/safwanikbal/Inline-4-Internal-Combustion-Engine-Solidworks/tree/e021519b284f96e151a921a4a030b7800068208b)、上述齿轮传动 | 装配工程图和齿轮工程图共 4 页。逐页缩略图为 640 × 480。核对活动页并去掉白边后，分别获得 989 × 764 和 992 × 702 像素的静态图，适合检查版面，不能用于精确量测。 |
| [工业机械臂](https://github.com/FryFr/Industria_Robotics_Arm_Project/tree/6785544580d56fa0ec4a38450087d967950f345f)、[机器人项目](https://github.com/nyanekere/SolidWorks-Robotic-Arm-Project/tree/093a8f88a158a9ad95c4a93ad728fd9b1a61f9e4) | 另检查了 28 件零件、4 件装配及 27 份单页工程图的离线输出。32 份三维文件在打开、重建和实体检查时通过，82 个零件和 2 个子装配的位置通过对照，未计入原件对照批次。连同上一行的两份，29 份输出共 31 页，全部可打开，错误和警告均为零。齿轮及直四发动机两份原件通过图纸设置对照。其余 27 份原件在本机 Makers 版的空白会话均返回 65536。抽取两份校验内容一致的更名副本，`OpenDoc6` 和 `OpenDoc7` 结果相同。[错误码表](https://help.solidworks.com/2025/english/api/swconst/SOLIDWORKS.Interop.swconst~SOLIDWORKS.Interop.swconst.swFileLoadError_e.html)将该值列为同名文档已打开，本次 `swxJRNL.swj` 对 27 份原件逐一记录了学生版文件需要教育版才能打开的提示。该组只统计输出件检查，不代表与原件的图面或模型关联一致。 |
| [行星齿轮减速器](https://github.com/MrJoenin/Robot-Actuator-Planetary-Gear-box-/tree/9cf8be659bff3fd26dd1e7bf56f69f62b4bfb680) | `carrier.SLDPRT` 的 4 个实体中有 1 个隐藏，体积约 2562.36 mm³。总装 `Assem7.SLDASM` 缺少引用，不计为通过。 |
| [差速器](https://github.com/yusufberk0/differential-gear-assembly/tree/e97acda4d12f9a3e8d253d8995dbb1c5bea19a34) | 8 个零件定义，20 个实例，含两个重复的锥齿轮和各 6 个螺栓、螺母。按引用合计 138296777 字节，按实际共享存储 91192860 字节。导入时仅扣除重复的精确几何，计入 112057480 字节和全部 701954 个三角形。20 个位置及逐实例几何均通过实机核对。原件有警告 2，输出件错误、警告均为零，原件与输出件在 SOLIDWORKS 中的总体积分别为 19360921.797590 和 19360921.797066 mm³。 |
| [管钳](https://github.com/Parsahm86/Pipe-Wrench-SolidWorks-Design/tree/116acf99a6ef1de303e0e28b8b5698830d33d5ec) | openSolid 以 `1.CAD/Parts` 为搜索目录，将 `Part1`、`Part2`、`part3-2` 分别定位到 `Fixed jaw`、`Cage`、`Movable jaw`。原装配直接在 SOLIDWORKS 中打开时缺件，错误码为 2。仅为原件对照按引用名摆放文件，逐字节核对副本。展开状态下输出件的 5 个实例位置和 6 个实体通过检查，SOLIDWORKS 中原件与输出件总体积分别为 104252.232695 和 104252.232660 mm³。 再用 openSolid 保存为 `.osa`、重开并离线输出收拢状态。与 SOLIDWORKS 对原件执行 `ShowExploded2` 收拢后的 5 个变换一致，输出文件打开时无错误或警告。旧工程缺少解析几何时，`Part1` 的重心偏差 0.000013346 mm 超出 0.00001 mm 的校验阈值，阻止该次导出。 |
| [皮带滚轮](https://github.com/drjquang/belt_roller/tree/67c4d83be6b4523d8989a9baa5229f2a041a0170) | 5 个独立零件和两个 11 实例装配。每套缺少 4 个相同的内六角紧固件引用。按缓存去除重复圆柱显示面后重建，保留固定底座与 10 个零件的平移爆炸显示。 |
| [槽轮机构](https://github.com/Ngav1357/Gear-assembly-/tree/69c48d386b1be993a81842faa0c898e5da273f59) | 6 个独立零件通过对照。装配的缓存修改标记与引用记录不一致，不用过期数据补齐缺件。 |
| [openAMR 移动机器人](https://github.com/openAMRobot/openamr-platform-hw/tree/00381494630dd5dd376c02b277d33ac600e379d1/mechanical/cad/production_files) | 16 件零件和 11 份工程图（12 页）通过原件对照。旧版盖板、盖板法兰和支架均含多个已保存分区，按文件索引选到折弯配置，原件、输出件与重建件的六个极值一致。图纸以静态图像交付，核对页名、纸张尺寸、比例和活动页。 |
| [openAMR 配套紧固件](https://github.com/openAMRobot/openamr/tree/c6527193397d490e0c771ba13f8af92a17137d9b/docs/hardware/CAD_files/SW17_full_project) | 从上行生产文件夹取底座、中心支架、支撑和激光雷达支架装配，在缺少紧固件的条件下离线重建 83 个实例。其中 16 个抽芯铆钉各保留套筒和芯杆两个实体。M4、M5、M6、M8 铆螺母的过轴圆形截面使用精确的有理二次圆弧，排除实际边界以外的自交面。只在 SOLIDWORKS 对照原件时补齐紧固件。4 份输出的 87 个活动实例均匹配原件，打开、实体检查和强制重建均通过。输出无警告，原件的打开警告码均为 32。 |
| [多级齿轮箱](https://github.com/adhan0523/gearbox-design-solidworks/tree/af6f7a061b6ec04e420b2d0367b3e8901fd84f71) | 7 个独立零件，另核对 Day 4 的 11 个实例和 Day 5 的 15 个实例。Day 5 中 4 个缺少原件的实例用两种单排球轴承重建，每件分别含 12 或 20 个滚珠。9 个零件定义的实体检查均通过，重建后逐实例位置一致。SOLIDWORKS 按实例合计的原件体积为 161287.905317 mm³，输出为 161287.905305 mm³。原件警告码为 34，输出为零。 |
| [双轴承装配](https://github.com/Dhrumil2118/Double_Bearing_Assembly/tree/0e9c8649851796266e797298090e99199efb416a) | 原件保存为收拢状态。10 个组件可在 openSolid 中展开并另存为 `.osa`。展开与收拢的两个离线输出均通过实机检查。对原件的只读副本调用 [ShowExploded2](https://help.solidworks.com/2026/english/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IAssemblyDoc~ShowExploded2.html) 切换视图，展开后全部 10 个实例的变换与输出件一致。 |
| [潜水泵](https://github.com/FLagbusted/submersible-water-pump-3d-model/tree/ba78a8ce9d260a11aedb74807c137cc9b926e89d) | `upper part.SLDPRT` 含 2 个实体和 1 个开放片体。原件与输出件在 SOLIDWORKS 中测得体积 12857.929094 mm³，独立曲面面积 2335.022984 mm²。叶轮有 39 个面和 94 条边。离线导出后再打开、再导出，两次输出逐字节一致，均通过 SOLIDWORKS 实体检查。电机保留 6 个实体和 139 个面，体积与原件相同。螺母、螺纹中段和下段按完整样条、权重及边界重建。下段的 SOLIDWORKS 原件及输出件体积相差约 0.00000002 mm³，早期 OCCT 读数与输出件相差约 1.05 mm³。总装含 14 个实例、20 个实体和 1 个独立片体。恢复 13 个平移步骤后，输出的 14 个位置与原件正常打开及仅查看时一致，体积均约为 171784.4971 mm³。 |
| [机械臂](https://github.com/Z-billi/roboArm/tree/b0071f6844370981ce9442562431a37a596f8f93) | 22 个独立零件全部通过原件对照，包含轴承内外圈、628 面大齿轮、431 面传动齿轮、座体、中臂膀和步进电机。`装配体1.SLDASM` 导出的 28 个零件位置与「仅查看」读到的保存位置一致。正常打开原件时有 15 个位置发生变化，因此 `matchesOriginal` 为假。`装配体2.SLDASM` 中两个空夹爪框架与 20 个零件的位置和体积通过对照。仅底座和其中一台步进电机有装配切除，切除量分别约为 3.37 和 42.22 mm³。SOLIDWORKS 高精度重算的原件和输出件总体积分别为 1842163.772041 和 1842163.772065 mm³。扩展接口另记为 1842163.320694 和 1842163.324138 mm³。 |
