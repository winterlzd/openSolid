# SOLIDWORKS 文件兼容性验证

## 如何选择交付文件

在 openSolid 中保留可编辑的 `.osd`、`.osa` 或 `.osdrw`。通过「文件 → 导出 SOLIDWORKS 文件（实验性）…」写出交换副本。Windows、macOS、Linux 均使用本地写入器。导出不连接 SOLIDWORKS，不需要网络或用户模板。批量转换和成对保存使用同一条离线路径，操作说明见[用户指南](GUIDE.md#实验性导出-solidworks-文件)。

| 文件 | 接收方可以查看的内容 | 交付前需另行核对 |
| --- | --- | --- |
| SLDPRT | 当前配置的闭合实体、开放片体或两者的组合，包含可转换的样条曲面、空腔及多个实体 | 不重建原特征树。材料按文档级处理，多材料件请另核质量。仅有网格或不支持的精确曲面可能拒绝转换。 |
| SLDASM | 内嵌虚拟组件、子装配、重复实例和固定位置 | 不恢复运动、配合或外部文件关系。缺失的零件不能凭预览补齐。核对隐藏件、明细表和装配加工。 |
| SLDDRW | 多页图纸、纸张尺寸、比例、纸面线段、文字注释及图片 | 图纸与三维模型不关联。表格和尺寸为纸面表达。1∶1 图纸的线条在草图中，其他比例在图纸格式中编辑。若输入仅有预览，输出保留该图像的分辨率。 |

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

[验证器](scripts/VerifySolidWorks.cs)使用 [OpenDoc6](https://help.solidworks.com/2025/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.ISldWorks~OpenDoc6.html) 以静默、只读模式打开文件，记录版本、实际文件名、文档类型、[错误](https://help.solidworks.com/2026/English/api/swconst/SOLIDWORKS.Interop.swconst~SOLIDWORKS.Interop.swconst.swFileLoadError_e.html)和[警告](https://help.solidworks.com/2024/English/api/swconst/SOLIDWORKS.Interop.swconst~SOLIDWORKS.Interop.swconst.swFileLoadWarning_e.html)。它只关闭自己验证的文档，丢弃内存中的重建结果。每个文件输出一行 JSON。若校验失败，进程返回非零值。

- `ok` 表示输出件通过了检查，包括打开时错误和警告均为零。只有 `compareSource` 同为真时，才有相邻的 `.expected.json` 参与比对。单独传入其他目录只能做打开检查和文档内部检查。
- `matchesOriginal` 单独记录原件对照结果。原件打开警告保留在 `originalWarnings` 中。缺少输出、原件打不开、零件实体数或隐藏体积不符、装配组件数或位置不符、三维体积或图纸设置不符，都会使带清单的验证返回失败。输出件即使能正常打开、重建，也可能不符合原件。
- 零件核对实体数、可识别的隐藏状态、独立曲面面数及面积。装配体核对组件计数、解析状态和各零件相对于装配原点的刚体变换。两者均在强制重建前后对每种零件的实体及片体调用 [IBody2.Check3](https://help.solidworks.com/2022/english/api/sldworksapi/SOLIDWORKS.Interop.sldworks~SOLIDWORKS.Interop.sldworks.IBody2~Check3.html)，检查坏边、曲面自交、几何连续性等。通过检查的实体和片体总数记为 `checkedBodies`。使用 [GetMassProperties2](https://help.solidworks.com/2024/English/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.IModelDocExtension~GetMassProperties2.html) 的最高精度（2）比较源体积与 SOLIDWORKS 体积，再执行强制重建。源模型比对和重建前后比对的体积与独立曲面面积相对差上限分别为 10⁻⁵ 和 10⁻⁷，绝对容差下限分别为 10⁻⁶ mm³ 和 10⁻⁶ mm²。
- 对可识别的矩形样条片体和偏移薄壁，[验证脚本](scripts/SurfaceIntegral.cs)还使用 SOLIDWORKS 的 [ISurface.Evaluate](https://help.solidworks.com/2020/english/api/sldworksapi/SolidWorks.Interop.sldworks~SolidWorks.Interop.sldworks.ISurface~Evaluate.html) 读取位置及一阶导数，沿各节点区间积分。核对四条边界并确认两种积分阶数收敛后使用积分值。例子 `normal-canopy.osd` 的文档质量属性体积为 2880.688119 mm³，按曲面分段积分为 2880.720322 mm³，与源模型相符。日志另列 `openedMassPropertyMM3` 及 `rebuiltMassPropertyMM3`，保留两次原始读数。
- 工程图逐页激活，检查名称、顺序、活动页、纸张宽高、比例以及是否有图元。还需查看实际排版，特别是文字、表格、遮挡和超出纸面的视图。
- GitHub Actions 只运行第一步。真实 SOLIDWORKS 检查独立进行，不需要在 CI 机器上安装 SOLIDWORKS。

## 实机记录与样件

在 Windows 的 SOLIDWORKS Design 2027 SP0（API 35.0.0）中，使用测试副本进行只读验证。结果按具体样件记录，不代表所有版本和模型。

- [仓库测试集](solidworks_validation_test.go)中的 10 件零件、4 件装配和 5 份工程图通过验证。其中包括 100 个实体的环形阵列、两个纯曲面件、样条凸轮和手柄、薄壁罩、两级滑台和双页焊件图。4 件装配共 18 个零件实例的世界坐标变换一致。联接板使用当前标准件库及指定的板件加工范围，旧版 v5 夹具中的螺钉与轴承切削方向无效，原文件仍被拒绝。原始焊件图的 1∶1 辅助视图与表格重叠并超出纸面，导出照原样保留。带 `-book` 的对照副本将辅助视图调为 1∶8，并用 1∶2 A4 纵向图作为活动页。
- 对于公开三维样件，先将原始文件读入 openSolid，导出到空目录，再分别用 openSolid 和 SOLIDWORKS 读回。在原件也能独立打开时，另比较同一配置的原件与输出件体积。下表链接固定到测试时的来源版本。公开测试模型未随程序分发。

| 来源 | 核对范围 |
| --- | --- |
| [2∶1 齿轮传动](https://github.com/Parsahm86/Design-of-a-2-1-Spur-Gear-Drive-solidworks/tree/284bb5728edf9a63b758886d5946213540759d25)、[单级齿轮箱](https://github.com/ShreyanshGupta05/Single-stage-spur-gearbox/tree/6414f5bce1243ca097e3503ab6ba728deb2896b8)、[发动机](https://github.com/joshmapili/Engine-Design-Parts-and-Assembly-Using-SolidWorks/tree/3e565fe03c9eaa8c71f8d4d58174512c64d42beb) | 19 个零件，包括齿轮、箱体、双实体轴封、活塞及曲轴。另检查 2 组件齿轮装配和 15 组件发动机装配。未补齐齿轮箱总装缺少的 Toolbox 零件。 |
| [直列四缸发动机](https://github.com/safwanikbal/Inline-4-Internal-Combustion-Engine-Solidworks/tree/e021519b284f96e151a921a4a030b7800068208b)、上述齿轮传动 | 装配工程图和齿轮工程图共 4 页。输入仅有可用的 640 × 480 静态预览，适合检查页数和版面，不能用于精确量测。 |
| [工业机械臂](https://github.com/FryFr/Industria_Robotics_Arm_Project/tree/6785544580d56fa0ec4a38450087d967950f345f)、[机器人项目](https://github.com/nyanekere/SolidWorks-Robotic-Arm-Project/tree/093a8f88a158a9ad95c4a93ad728fd9b1a61f9e4) | 另检查了 27 份单页工程图的静态导出。此组部分原件在当前 SOLIDWORKS 会话返回 65536，不能用输出件打开成功来证明与原件完全一致。 |
| [行星齿轮减速器](https://github.com/MrJoenin/Robot-Actuator-Planetary-Gear-box-/tree/9cf8be659bff3fd26dd1e7bf56f69f62b4bfb680) | `carrier.SLDPRT` 的 4 个实体中有 1 个隐藏，体积约 2562.36 mm³。总装 `Assem7.SLDASM` 缺少引用，不计为通过。 |
| [水泵上盖](https://github.com/FLagbusted/submersible-water-pump-3d-model/tree/ba78a8ce9d260a11aedb74807c137cc9b926e89d) | `upper part.SLDPRT` 含 2 个实体和 1 个开放片体。原件与输出件在 SOLIDWORKS 中测得体积 12857.929094 mm³，独立曲面面积 2335.022984 mm²。 |
| [机械臂](https://github.com/Z-billi/roboArm/tree/b0071f6844370981ce9442562431a37a596f8f93) | 核对轴承内圈和外圈，外圈保留 86 个面。原件 `夹爪.SLDASM` 没有活动组件。 |
