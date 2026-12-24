# 大型装配实测与复现

2026-12-24 在 Apple M2、8 GB 内存、macOS 27.3.1 上对照 `96ee922` 和本次桌面版改动。两版使用同一份 OCCT 7.9.3 工作进程、Go 1.27.5 darwin/arm64 和 Bun 1.4.5。Windows 和 Linux 未在本机测试。

**重复件越多，重建、存盘和显示的收益越大。** 1,152 件 AS1 阵列重开时只需 5 份源网格。Framework Laptop 13 整机有 107 份不同的源网格，首次 STEP 转换仍需 4 分 38 秒。经常打开同一装配时，建议首次导入后另存 `.osa`，退出应用后也能直接重开。

## 样件与规模

链接固定到下载时的提交。第三方模型保留在仓库外。AS1 阵列是用真实几何生成的重复件压力测试，另外四项直接使用公开文件。

| 样件 | 本地文件 | STEP 字节数 | 叶实例 | 展开三角形 | 重开源网格 | 源三角形 |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| [CAx-IF AS1，AP214](https://raw.githubusercontent.com/kovacsv/occt-import-js/41e470890ae0f9dc69ac50ffd5fc73e03576f4eb/test/testfiles/cax-if/as1-oc-214.stp) | `as1-oc-214.stp` | 433,606 | 18 | 8,892 | 5 | 3,520 |
| [AS1 8×8 阵列生成脚本](scripts/bench-step-array.ts) | `array.step` | 467,099 | 1,152 | 569,088 | 5 | 3,520 |
| [Framework Laptop 16 主板外壳](https://raw.githubusercontent.com/FrameworkComputer/Framework-Laptop-16/790482ba30cae5cabca4506f91c361cb836eac53/Case/mb_case_assy_11112025.stp) | `case16.stp` | 8,619,753 | 19 | 114,242 | 8 | 106,714 |
| [Framework Laptop 16 底壳](https://raw.githubusercontent.com/FrameworkComputer/Framework-Laptop-16/790482ba30cae5cabca4506f91c361cb836eac53/Framework%20Laptop%2016%20Bottom%20Cover.stp) | `fw16.stp` | 13,915,856 | 58 | 450,873 | 24 | 424,593 |
| [Framework Laptop 13 整机](https://raw.githubusercontent.com/FrameworkComputer/Framework-Laptop-13/9680262347b80efe2314673bf1f26eb955165fca/Framework%20Laptop%2013%20CAD.stp) | `fw13.stp` | 21,301,844 | 107 | 533,018 | 107 | 533,018 |

阵列生成脚本在 STEP 产品树中增加 64 个刚性放置，间距 300 mm，沿用 AS1 的几何和子装配引用。脚本校验输入文件，拒绝覆盖已有输出。各文件的 SHA-256 如下。

```text
bc7964773fa00c1ddedc80b58930ae531f91cfc5f1f42d693f903b4dc88c21ca  as1-oc-214.stp
dbd759e62c0c8a9035c35d2266afccf504be40608f0716be496140e427518323  array.step
2828453685494c159f9aa9706d1cce58d1a067d73e0e61ce29e63a02745b730f  case16.stp
c71f2653844a3cdc1aea5024c4e7845cc1cb3d14daaff03070411accdd5119cc  fw16.stp
19778e9a7c8f229451922b42717647c7cf9f4a7ef05a09a36c368d4480127f31  fw13.stp
```

## 导入、保存与重开

各单元格按“基线 → 本次”排列，单位为毫秒。前三项是三次独立进程的中位数。底壳和整机各测一次，无法据此判断小幅变化是否稳定。整机在基线的两分钟时限内未完成，后续阶段没有基线数据。

| 样件 | 首次导入 STEP | 同一工作区再次导入 | 保存 `.osa` | 关闭后重开 `.osa` |
| --- | ---: | ---: | ---: | ---: |
| AS1 | 678.8 → 673.8 | 681.7 → 4.5 | 6.8 → 5.5 | 14.7 → 4.4 |
| AS1 阵列 | 1,191.9 → 711.2 | 1,189.8 → 28.7 | 240.3 → 16.6 | 887.2 → 37.6 |
| 16 主板外壳 | 14,614.2 → 14,606.9 | 14,641.5 → 119.4 | 45.8 → 42.6 | 197.5 → 125.8 |
| 16 底壳 | 52,747.0 → 52,560.9 | 56,602.0 → 619.6 | 140.3 → 122.1 | 1,074.9 → 650.5 |
| 13 整机 | 超时 → 278,052.8 | — → 797.4 | — → 221.4 | — → 592.8 |

`BenchmarkOpenSTEPAssembly` 每轮新建工作区，按首次导入、保存、关标签、再次导入、关标签和打开 `.osa` 的顺序执行。首次导入没有应用缓存，未清除系统文件缓存。`open` 计到服务返回视口快照，含读取、解析、重建及构造快照，后续 JSON 编码、前端和 GPU 工作另计。保留桌面版的分页策略。`save` 使用临时目录内的新文件，不含覆盖旧文件时的备份。

| 样件 | `.osa` 文件大小，B | 基准进程峰值驻留集，MiB | 每轮 Go 累计分配，MB |
| --- | ---: | ---: | ---: |
| AS1 | 1,447,612 → 589,989 | 56.7 → 41.5 | 132.3 → 45.8 |
| AS1 阵列 | 93,042,209 → 2,785,448 | 1,160.3 → 109.5 | 5,105.1 → 207.8 |
| 16 主板外壳 | 19,983,229 → 18,420,136 | 394.0 → 389.8 | 1,060.0 → 731.0 |
| 16 底壳 | 62,496,898 → 59,368,152 | 933.3 → 930.8 | 4,786.2 → 3,057.1 |
| 13 整机 | — → 104,946,270 | — → 1,052.8 | — → 3,318.7 |

峰值取自 macOS `/usr/bin/time -l` 对测试二进制的记录，未把独立工作进程、WebView 和 GPU 的内存相加。累计分配取自 `-benchmem` 的 `B/op`，覆盖整轮操作、三份快照的 JSON 编码和校验。文件中有创建时间，字节数会小幅变化。

AS1 阵列在基线重开后有 1,152 份源网格，本次有 5 份。首份快照的 `json.Marshal` 长度从 1,163,852 B 增至 1,929,595 B。共享后源几何低于分页阈值，首份快照直接携带几何，省去逐页请求。

## 关闭装配后的内存

保留另一个装配标签，导入样件再关闭它。`TestLargeSTEPAssemblyClose` 在每个阶段执行两次 Go 垃圾回收，读取 `runtime.MemStats.HeapAlloc`。下表为三次独立进程的中位数，单位为 MiB。数据包含工作区的导入缓存，反映仍在使用的 Go 堆内存。操作系统回收物理内存的时机与此不同。

| 样件 | 导入前 | 打开后 | 关闭后 |
| --- | ---: | ---: | ---: |
| AS1 阵列 | 0.588 → 0.593 | 298.539 → 38.868 | 298.538 → 1.168 |
| 16 主板外壳 | 0.594 → 0.594 | 73.092 → 62.558 | 73.092 → 13.778 |

原来关闭最右侧的装配标签并保留其他文档时，标签列表的底层数组会继续引用已关闭装配。现在关闭标签、删除组件或从命令历史弹出记录时都会移除数组中的残留引用。工作区仍可复用最近一次符合条件的导入结果，直至缓存被替换或退出应用。

## 原生窗口中的完整显示与平移

两套 macOS arm64 应用各独立启动三次，按基线先、新版先、基线先的顺序交替测试。每次启动后在同一窗口依次打开 AS1 阵列、再次导入、重开原生文件，各阶段之间关闭装配标签。从 MCP 发起打开计时，到 `source=live` 的 640×480 等轴测截图成功为止。包含跨进程请求、约 200 ms 的检查间隔和截图开销。基线首次显示的是占位框，直到可见几何完整后才能截图。基线测试只适配旧版可用的统计字段和缓存标记，两版使用相同的实时截图条件。

| 打开方式 | 基线三轮，秒 | 本次三轮，秒 | 中位数，秒 |
| --- | --- | --- | ---: |
| 首次 STEP | 4.160 / 4.081 / 4.076 | 1.246 / 1.190 / 1.275 | 4.081 → 1.246 |
| 再次 STEP | 4.483 / 4.401 / 4.244 | 0.351 / 0.335 / 0.359 | 4.401 → 0.351 |
| `.osa` 重开 | 3.935 / 3.870 / 3.909 | 0.337 / 0.366 / 0.391 | 3.909 → 0.366 |

修复关闭标签后的残留引用并重新打包后，另做了一次独立复测。首次 STEP、再次 STEP 和 `.osa` 重开到完整截图分别为 1.287、0.362 和 0.345 秒，三轮平移均为每帧 15 次绘制调用。这次验收单独记录，未并入上表的配对计时。

新版在三轮共九次打开中均确认了 64 个根组件、1,152 个可见叶实例和 1,152 个合批实例。两版均在第一轮重开后回放三轮平移，设备像素比为 2，移动时 1200×750，静止后恢复 2400×1500。绘制调用按开启动态模糊时的遥测统计。

| 平移指标 | 基线三轮 | 本次三轮 |
| --- | --- | --- |
| 每帧绘制调用 | 2,309 / 2,309 / 2,309 | 15 / 15 / 15 |
| 连续输入提交速率，帧/秒 | 64.2 / 67.8 / 66.7 | 113.6 / 119.9 / 120.3 |
| 连续提交间隔 P95，ms | 22 / 17 / 17 | 9 / 9 / 9 |
| 每次等待 GPU 完成时的采样速率，帧/秒 | 37.7 / 32.4 / 46.3 | 49.1 / 52.3 / 49.8 |
| 输入到 GPU 完成的中位数，ms | 25 / 32 / 19 | 19 / 16 / 21 |
| 输入到 GPU 完成的 P95，ms | 37 / 37 / 29 | 32 / 35 / 29 |

每轮连续提交统计 35 个帧间隔。另一轮逐帧等待 WebGL fence，预热 4 帧，记录 24 个样本，耗时包含调度和轮询。两版逐帧等待时均触发自适应回退。提交速率不能换算为实际屏幕刷新率，测试未测量扫描输出。

## 拖动、拾取和重建

在 AS1 阵列中把第一个根组件改为浮动。对照两版同一 `DragComponent` 接口，单次服务端更新从 102.747 ms 降到 0.723 ms，累计分配从 188.69 MB 降至 2.65 MB。每轮 5 次，取三轮中位数。这里保留包含全部组件状态的旧接口，排除编码和绘制。

另在本次版本内比较两条路径，使用与 mygo 一致的 `encoding/json/v2` 配置，每轮 50 次，取三轮中位数。每次测量包含求解、结果构造和编码，不含导入、按下、松手、消息派发、解码或绘制。

| 一次拖动更新 | 耗时 | 编码字节数/帧 | Go 累计分配，B/次 |
| --- | ---: | ---: | ---: |
| 全部组件状态，省略网格 | 3.491 ms | 936,600 | 4,037,804 |
| 移动根组件和 18 个叶实例的绝对位姿 | 0.040 ms | 6,815 | 43,108 |

拖动用独立副本试算。无顶层配合、活动柔性组件和顶层阵列时只传移动件位姿，其他情况更新完整预览。画布复用静止实例的合批缓冲。松手后提交一次，Esc、失焦、切换文档或新修订会丢弃试算。浏览器回放用实际画布轮廓核对 54 像素的水平拖动，校验取消、单次撤销和切换文档，并检查旧位置没有残留悬停高亮。

拾取用 32×32 个圆环，共 393,216 个三角形。每种相机状态预热 20 次，记录 240 次，以下取三轮统计量的中位数。只测 CPU 拾取，首次构造空间索引发生在预热期。命中顺序指纹两版相同。

| 相机状态 | 拾取中位数，ms | P95，ms | 命中顺序指纹 |
| --- | ---: | ---: | ---: |
| 静止 | 0.1944 → 0.0680 | 0.4522 → 0.1476 | `-880073501` |
| 连续旋转 | 0.2968 → 0.0580 | 0.5050 → 0.0881 | `2031170781` |

内核合成样件均为 32 个刚性子装配，每个包含 32 个实例。每个定义附带 16 KiB 模拟归档负载，未调用 OCCT。每项每轮执行 3 次，取三轮中位数。保存只测内存中的序列化，重开和重建均包含模型检查。

| 定义数 | 保存，ms | 重开并重建，ms | 单独重建，ms | 重开后的源网格 |
| --- | ---: | ---: | ---: | ---: |
| 4 | 26.879 → 3.405 | 78.001 → 7.087 | 30.319 → 3.271 | 1,024 → 4 |
| 1,024 | 27.645 → 27.535 | 78.219 → 65.715 | 30.303 → 28.894 | 1,024 → 1,024 |

## 数据一致性与限制

- 各次计时检查体积、实例数、展开三角形数和警告。另用 `TestLargeSTEPAssemblyRoundTrip` 检查 AS1 阵列及三份 Framework 文件的 BOM、网格统计、逐件标识、名称、位姿、颜色、材料、密度、隐藏状态、体积及包围盒，覆盖再次导入和保存重开。
- 两版打开 AS1 阵列时，按导入零件体积和实例数汇总均为 48,929,153.711893 mm³。另用 `inspect what=exact` 对基线 STEP、新版 STEP 和新版 `.osa` 重新计算整套装配，三份完整报告一致，均为 5 个定义、1,152 个实体、10,240 个面、48,929,153.967304 mm³。逐件累加和整体积分相差 0.255411 mm³，相对差为 5.22×10⁻⁹，低于[装配质量校验](internal/exchange/assembly_mass.go)原有的 10⁻⁶ 相对容差。
- 用旧版打包应用保存 AS1 阵列，再由新版读取、另存并重新打开，1,152 个实例和体积保持一致。旧版打开 v10 时明确提示支持上限为 v9。新版命令行重建 `.osa` 后与原文档 JSON 内容相同，`check` 报告开放边为零，STL 导出含 569,088 个三角形。
- 用打包应用的 MCP stdio 接口按修订号分页，根组件每页 7 个，子装配叶实例每页 8 个。每次遍历共 202 页，得到 64 个根组件和 1,152 个互不重复的叶实例。解除最后一个根组件的固定状态并移动 `(12, 7, −3) mm`，其下 18 件同向移动，其他 1,134 件保持原位。撤销、重做和另存重开后逐件核对了位置。
- 同一工作区保留最近一份符合条件的导入结果，按文件内容、导入方式和内核组件匹配。大于 64 MiB 的 STEP 装配结果先尝试快速压缩，仍然过大时跳过缓存。每次命中都建新文档。切换到另一个符合条件的文件会替换缓存。
- 独立 `.osa` 中重复导入归档合计至少 64 KiB 且满足展开预算时，根级 `sharedArchives` 使用 v10。旧版应用无法打开 v10。其余文件沿用所需的最低版本。工程图内嵌装配维持原格式。旧文件仍可读。历史和备份保留独立实例参数，几何共享限于只读归档或同一次重建内相同配置的局部几何。
- STEP 装配转换时限由 2 分钟增至 6 分钟。首次转换仍受 OCCT 解析和实体有效性检查影响。保留自包含、封闭实体、最多 8 层子装配和 4,096 个节点、展开归档 128 MiB 及 100 万个三角形的限制。
- 在打包应用中打开 Framework Laptop 13 整机，等系统进度窗口显示后中止 MCP HTTP 请求。从取消到确认进度窗口关闭、当前文档和全部标签及修订号保持不变，最终安装包两次测得 301 ms 和 293 ms，含轮询和查询。随后在原文档创建长方体并撤销，视口中的特征数依次为 0、1、0，程序退出时未遗留临时文件。另用独立 AppKit 窗口验证「取消」按钮和 Esc 均触发回调。
- 试验中 `Octopus.stp`、`odrive.step`、`sparky.stp` 未满足封闭实体要求，`Stealthburner.step` 和 `MiniSB_Bowden.step` 未通过 B-Rep 校验，`biped.STEP` 展开归档超过 128 MiB。这些文件未计入成功样本。千件阵列未覆盖数千个独立复杂定义或大量联动配合。

## 复测命令

在 `desktop/` 下执行。以下示例用 macOS arm64 暂存的 OCCT 组件，外部样件放在新建的临时目录中。将上表的其他源文件下载到同一目录，切换 `OPEN_SOLID_BENCH_ASSEMBLY` 即可单测。

```bash
samples=$(mktemp -d)
curl -fL https://raw.githubusercontent.com/kovacsv/occt-import-js/41e470890ae0f9dc69ac50ffd5fc73e03576f4eb/test/testfiles/cax-if/as1-oc-214.stp -o "$samples/as1-oc-214.stp"
bun scripts/bench-step-array.ts "$samples/as1-oc-214.stp" "$samples/array.step"
shasum -a 256 "$samples/as1-oc-214.stp" "$samples/array.step"
export OPEN_SOLID_OCCT_WORKER="$PWD/resources/darwin-arm64/occt/opensolid-occt"
export OPEN_SOLID_BENCH_ASSEMBLY="$samples/array.step"
go test -c -o "$samples/assembly.test" .
/usr/bin/time -l "$samples/assembly.test" -test.run='^$' -test.bench='^BenchmarkOpenSTEPAssembly$' -test.benchtime=1x -test.v -test.benchmem -test.timeout=10m
"$samples/assembly.test" -test.run='^TestLargeSTEPAssemblyRoundTrip$' -test.v -test.timeout=10m
"$samples/assembly.test" -test.run='^TestLargeSTEPAssemblyClose$' -test.v -test.timeout=10m
```

每次测峰值和关闭后的堆用量时单独启动测试进程。复测旧版可将[服务层测试文件](service_large_assembly_test.go)的 `BenchmarkOpenSTEPAssembly`、`BenchmarkSTEPAssemblyDrag`、`TestLargeSTEPAssemblyClose` 及所需导入放进基线工作区的测试文件，保留基线的导入、存储和显示代码。以下拖动测试使用 AS1 阵列。

```bash
"$samples/assembly.test" -test.run='^$' -test.bench='^BenchmarkSTEPAssemblyDrag$' -test.benchtime=5x -test.count=3 -test.benchmem
"$samples/assembly.test" -test.run='^$' -test.bench='^BenchmarkSTEPAssemblyDragJSON$' -test.benchtime=50x -test.count=3 -test.benchmem
go test -run '^$' -bench '^BenchmarkLargeAssembly$' -benchtime=3x -count=3 -benchmem ./internal/cad
bun scripts/bench-assembly.ts 32
OPEN_SOLID_E2E_FOCUS=assembly bun run test:interactions
```

原生窗口需要桌面会话和已打包的应用。请单独运行，其他同时使用 OCCT 的进程会影响帧时间，也可能干扰退出时的临时目录检查。

```bash
bun run build
OPEN_SOLID_TEST_PACKAGED=1 OPEN_SOLID_NAV_MODEL=as1-array OPEN_SOLID_NAV_FENCES=1 go test -count=1 -timeout 240s -v -run '^TestPackagedDesktopSmoke$' .
```

将上表的 `fw13.stp` 下载到样件目录后，可单独验证导入期间取消 HTTP 请求及原生进度窗口的行为。

```bash
OPEN_SOLID_TEST_PACKAGED=1 OPEN_SOLID_TEST_CANCEL_ASSEMBLY="$samples/fw13.stp" go test -count=1 -timeout 90s -v -run '^(TestMacProgress|TestPackagedDesktopSmoke)$' .
```
