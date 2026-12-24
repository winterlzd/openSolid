# 法兰轴套总成的 MCP 建模与验收示例

本例通过 openSolid 的 `--mcp-stdio` 接口从空工作区创建四种零件、九件装配和一张 A3 工程图，然后重新打开原生文件和 STEP 检查几何。最后在副本里将六孔法兰改为八孔，检查装配、尺寸、明细表和技术说明。设计与试验数据见[验收报告](验收报告.md)，调用格式见 [MCP 指南](../../MCP.md#ai-自主设计闭环意图验收修正与交付)。

## 在 macOS 上运行

使用含本轮功能及 OCCT 的桌面应用、Python 3.9 或更新版本和系统自带的 `sips`。Python 客户端仅用标准库。若需构建应用，在 `desktop/` 下运行 `bun install` 和 `bun run build`。随后在仓库根目录执行以下命令。

```bash
bash desktop/scripts/ai-flange/replay_all.sh ./flange-result
```

脚本会创建指定目录，目录已存在时直接退出。省略路径时会创建独立临时目录并打印路径。默认使用 `desktop/build/darwin-arm64/openSolid.app`，其次使用 `/Applications/openSolid.app`。可用 `OPEN_SOLID_EXE` 指定可执行文件的路径。各阶段会在当前目录写入文件，请通过 `replay_all.sh` 启动整套流程。

## 检查结果

先打开 `法兰轴套总成工程图.pdf` 查看五个视图与四行明细。用本轮构建的应用打开 `法兰轴套总成.osa` 可检查配合及阵列，打开 `法兰轴套总成工程图.osdrw` 可检查关联标注。移动时保持四个 `.osd`、一个 `.osa` 和一个 `.osdrw` 在同一目录并保留原文件名。

| 阶段 | 关键动作 | 回读依据 |
|---|---|---|
| [1 零件](stage1_parts.py) | `build_part` 同批定义几何、支撑面、公式与验收项。`dryRun` 精确验收通过后携带 `commitGuard` 提交 | 四个单实体的外形、体积、孔参数与闭合性，主法兰间隙修改及恢复 |
| [2 装配](stage2_assembly.py) | 固定主法兰，创建三组同心和重合配合，安装件采用 `pattern_driven` | 六个配合、五个阵列副本、八对接触、零干涉、质量和 BOM |
| [3 出图](stage3_drawing.py) | 从投影候选取点，绑定组件和节圆，生成 A-A 轴向剖面、精确明细、序号与 PDF | `expectedDimensions`、`requireLinkedDimensions`、`requireInsideFrame`、`requireExact` 和 `requireBom` |
| [4 重开](stage4_verify.py) | 新进程打开六个原生文件和五份 STEP，写出并读回 CSV | `verification.json` 的 `parts`、`assembly`、`drawing`、`stepReadback`、`raster` |
| [5 改参与修正](stage5_acceptance.py) | 逐面测量孔壁与配合间隙，改变孔数、外径和高度，测试撤销、拒绝错误导出、重算明细与移动副本 | `acceptance` 下的 `sixHoles`、`eightHolesTrial`、`occtRadialClearanceMM`、`drawingGuards`、`rebuild` 和 `relocation` |

`verification.json` 记录数值和验收结果。`diagnostics.jsonl` 保存各阶段的请求与响应，包含故意触发的失败和本机绝对路径。`diagnostics.md` 是过程摘要，`state.json` 在阶段间传递预期值。成功时最后打印 `REPLAY VERIFIED` 和输出目录。

## 复用示例时注意

- 长度用毫米，Y 轴向上。`配合间隙` 表示直径差，径向间隙为其一半。`节圆直径 = 法兰外径 - 28 mm`。试验改变变量后仍按原始六孔需求验收，以确认能检出偏差。
- 同心配合锁定自转，便于检查静态装配。螺钉采用光杆模型，紧固方式、螺纹、沉孔和配合公差待确认。图纸用于设计验证。
- 本例按固定建模顺序断言特征、组件、面和视图 ID。移植到其他文档时，从 `createdIds`、`inspect` 和投影候选重新获取 ID。`docId` 保护活动标签，跨文档先切换，保存后使用返回的新修订号。
- `ray` 读取显示网格。小间隙用两个对应圆柱面作 `inspect what=measure` 的 `refs`，要求 `requireExact:true` 并核对 `basis:"occt"`。检查整个组件的最小距离时，贴合端面会得到零。
- 自动校验要求 `ok` 和 `exportReady` 同时成立。自由文字须显式更新，仍需复核图纸排版与着色警告。
