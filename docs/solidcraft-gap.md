# openSolid 与 SolidCraft 的工作流对照

2026-12-16。以 [SolidCraft v0.66.0][release] 为公开对照，范围是零件、草图、装配、工程图、交互性能与自动化，不含仿真和渲染。依据为 [SolidCraft 项目说明][sc]、[命令清单][commands]、[MCP 协议说明][scmcp]，以及 openSolid 的源码、回归测试和操作回放。SolidCraft 的公开资料说明了可用入口，无法证明每条命令在同一零件上的求解质量。本文没有在同一台 Mac 上对两款应用做帧率排名。

## 先看能否改完尺寸再交付

一条可复测的判断标准是：同一零件改尺寸后，选中的面仍是原来的面，体积、质心和剖面仍正确，保存重开后还能导出并读回精确 STEP。能在视口看到结果，只覆盖了这条流程的一部分。

1. **特征重建。** [SolidCraft v0.65.0 记录](https://github.com/tangency-labs/solidcraft/releases/tag/v0.65.0)列出读回 STEP 后的分裂圆柱壁、带圆角和底部倒角的盒体抽壳，以及 G2 圆角的修复和加速。openSolid 已能在编辑时校验受支持的 OCCT 历史并复用未变前缀，但并非所有可选特征都能进入精确历史。当前已补三个已有样件，见下表。下一组应覆盖圆角与孔相交、导入后分裂的圆柱壁、上游改变后重选面和关联尺寸。
2. **大装配与下游引用。** SolidCraft 公布的 STEP 装配导入上限是 100,000 个实体；openSolid 的 [交换协议](../desktop/internal/exchange/assembly_request.go) 分别限制 4,096 个零件定义和 4,096 个实例，[导入](../desktop/internal/cad/assembly_import.go) 还检查三角形总量。实体、定义和实例不是同一单位，不能据此计算性能倍数。更有意义的对照是重复件与不同零件分开测首次载入、峰值内存、改孔距后的配合和剖视标注。
3. **脚本与互操作。** SolidCraft 的 `model.select` 能按几何属性和邻接关系筛选，唯一匹配模式会报告歧义。openSolid 本轮加入[组合筛选和歧义报告](../desktop/MCP.md#按几何条件选面和边)，限已完成零件的面与边。面积、极值与部分曲线来自预览拓扑。已有的 [FCStd、SLDPRT、F3D 路径](../desktop/README.md#freecadsolidworks-与-autodesk-fusion-零件交换) 也不意味着能还原原厂草图、配合及特征历史。

### v0.66.0 源码复核

对照标签指向 [6cadd4b](https://github.com/tangency-labs/solidcraft/tree/6cadd4bc4ecbb1de6221fe4bfca0c13580e90b8d)。以下按输入条件和可验证结果比较。

| 场景 | SolidCraft 公开契约 | openSolid 起点 [fcef5ce](https://github.com/winterlzd/openSolid/tree/fcef5ce) 和本轮检验标准 |
|---|---|---|
| [混接](https://github.com/tangency-labs/solidcraft/blob/v0.66.0/crates/engine/src/schema/surface_blend.rs) | 两条实体边链，可分别指定连续性、饱满度、对齐与接缝 | 两张平行截面草图，沿共同法向作 G0/G1/G2 过渡。应检查端部导数、精确测量及交换回读。不能据此推断与任意邻面相切 |
| [边界曲面](https://github.com/tangency-labs/solidcraft/blob/v0.66.0/crates/engine/src/schema/surface_boundary.rs) | 支持边界环或 U/V 曲线网，参数有明确排斥关系 | 四条首尾相接的开放草图形成 Coons 网格。应拒绝折叠或角点不一致，检查非平面片体进入 OCCT 的条件 |
| [几何选择](https://github.com/tangency-labs/solidcraft/blob/v0.66.0/crates/engine/src/schema/model_select.rs) | 合并几何类型与邻面条件，可要求唯一结果并列出歧义 | 按 ID、射线或视图坐标拾取，需能筛选同半径不同位置的孔和边，歧义时保留选择权 |
| 文件交换 | [命令表][commands]不能证明可恢复 SOLIDWORKS 的草图或特征历史 | 此项独立用 SLDPRT 实测。检查离线读取、应用内修改、断开源文件后重开、精确 STEP 回读以及失败时工作区不变 |

### 修改后先比较再提交

[精确试算](../desktop/MCP.md#提交前检查精确几何)可在隔离工作区读取修改后的 OCCT 质量与拓扑摘要，或与修改前的实体、另一个打开的参考件做双向差集。体积相同也可能形状不同。比较会核对整件体积变化与差集净量，记录两者残差，带着参考件版本再提交。

同一 SW 2026 样件可定位 23 处原始尺寸文字，包括同值圆角和斜面草图。独立草图与特征重建两种模式均按各自的局部坐标保存。修改文字位置不改变几何，原始字体和排版没有复刻。此项依据为[离线读取器与合成反例](../desktop/internal/exchange/sldprt_annotations_test.go)及样件交互回放，不能外推到其他文件布局。

对一个 SW 2026 重建件分别增、减 23 个驱动标注，每次只改一项，长度变化 0.1 mm、角度变化 0.1°。46 次试算均检测到形状变化。其中特定角度的正负两次修改都保持总体积，移除和新增体积各约 4.537856 mm³。46 次检查的最大残差约 0.000126 mm³，小于各自的体积核对容差。只验证这份样件与上述局部参数变化。

### v27 的单片法向加厚和质量属性

[SolidCraft 的曲面输入定义](https://github.com/tangency-labs/solidcraft/blob/6cadd4bc4ecbb1de6221fe4bfca0c13580e90b8d/crates/engine/src/schema/surface.rs#L159-L175)允许指定一组源体、正负厚度、对称加厚和布尔操作，另有偏移面、延伸与曲面光顺入口。openSolid 当前可对一张未剪裁的 C² NURBS 控制网加厚、改方向或与已有实体合并，另保留已有的解析截面加厚。还缺多片一起等距与相交裁剪、任意选面、延伸和光顺。

- [双曲率曲板](../desktop/testdata/advanced/normal-wall.json)的源面积为 334.307962 mm²。总厚度 1 mm，沿正法向、逆法向和对称加厚体积分别为 346.086243、322.529682、334.307962 mm³。即使厚度相同，体积也随偏移方向变化。按节点区间估算法向偏移的局部正则性，局部折叠或校验预算不足会失败。
- [带权非均匀曲板](../desktop/testdata/advanced/normal-canopy.json)有四个节点单元。1.2 mm 对称加厚后，独立积分和精确内核结果均为约 2880.720322 mm³、5049.864868 mm²。原面积算法给出 5045.103633 mm²。新算法沿参数域边界计入剪裁和内孔，矩形参数域的六面等距体按节点单元一起积分体积、质心与惯量，其他形状继续走通用体积积分。见[斜切与惯量回归](../desktop/internal/exchange/normal_wall_test.go)。
- [MCP 试算](../desktop/MCP.md#单张-nurbs-法向加厚)可核对法向两端位置与布尔前的体积。用 8×8×1 曲板和 4×4×10 支柱重叠 0.5 mm，布尔前板体积 64 mm³，合并后为 216 mm³、312 mm²。STEP 回读保留两个等距面，连接侧壁有样条近似误差。面内采样和回读只对相应样件提供证据。

### v26 的闭合边界起点

SolidCraft 的两条支撑链可独立指定接缝。openSolid 现在可为两条闭合拉伸或放样边界[分别选取起点](../desktop/internal/cad/surface_bridge_seam.go)，同时设置反向、连续性和强度。尚未把这个能力扩展到任意实体边链。跨过参数零点时保留原显示顶点，解析曲面按实际起点重分段。

[45° 错位变径接头](../desktop/testdata/advanced/shifted-ring.json)用两条整圆验证。若对有理圆弧直接平移参数，端部仍满足 G2，但各象限内角速度不一致，独立检查 STEP 得到内部分片边法曲率差达 0.02998/mm。现在对整圆各站的控制点做同一角度变换，保留端部横向导数。回读 10 段端部共享边和 4 条内部接缝，每段 1001 点，内部分片边最大法曲率差 4.31×10⁻¹⁶/mm 以内，最大端部间隙 7.27×10⁻⁹ mm 以内。这些是样件的采样结果。

取 `S=10t³−15t⁴+6t⁵`、`C=cos(45°)`、`D=√(464−192C)`。沿 `z=8+Dt+(16−D)S` 积分截面积 `π[64(1−S)²+144S²+192CS(1−S)]`，加两端圆柱得到 10090.340266 mm³。端部相位对齐后恢复 10369.627092 mm³。此处使用的是圆弧实际转角，不能把每段上的参数值直接当作等弧长。

### v25 的闭合混接与接缝精度

SolidCraft 的曲面混接可指定任意支撑边链。openSolid 这轮增加了[截面边界](../desktop/internal/cad/surface_bridge_sections.go)，支持从拉伸、直纹和自然三次放样中选取整条首末边界，能连接两个完整闭环。v25 的起缝位置沿用源曲面。任意实体边链和跨剪裁面的约束仍未覆盖。

- [同轴变径接头](../desktop/testdata/advanced/blend-ring.json)由两个圆筒与四片 G2 过渡面组成。令 `S=10t³−15t⁴+6t⁵`，沿过渡段的半径为 `8+4S`，高度为 `8+16S+√272(t−S)`。加两端圆柱后积分体积 10369.627092 mm³，改为两端 G0 时等于圆柱和圆台体积之和。编辑与撤销、STEP 与 IGES 回读通过。
- [偏心样件](../desktop/testdata/advanced/flared-nozzle.json)的三站自然放样经强度 1.2 与 0.8 的曲率过渡接到圆筒。沿闭环按弧长积分，使用均方根间距与端部速度的比值，避免重复计入起点。OCCT 实体 16 面，体积 16149.942254 mm³，与独立积分相符。
- [缝合组件](../desktop/geometry/surfaces.cpp)将同一条三维边在两面上的参数曲线重算精度设为 10⁻⁸ mm，保留原缝合上限 10⁻⁶ mm。此前两条几何重合、参数速度不同的边会被拒绝。校验重合边通过，另有真实 10⁻⁵ mm 间隙的反例仍拒绝缝合。[回归](../desktop/internal/exchange/knit_test.go)直接使用原生曲面输入。
- 独立进程读回两个 STEP，各检查 8 段端部共享边和 4 段内部接缝，每段 1001 点。比较三维边与两面上的位置、无向法向夹角和横向法曲率。最大采样差小于 8×10⁻⁹ mm、3.5×10⁻⁸° 和 2×10⁻¹⁵/mm。采样未覆盖整面。MCP 可[查询端部方向和单点法曲率](../desktop/MCP.md#截面边界与闭合混接)，继续使用原有工具。

### v24 的非等距和倾斜截面放样

[SolidCraft 的放样参数](https://github.com/tangency-labs/solidcraft/blob/v0.66.0/crates/engine/src/schema/surface.rs)覆盖导轨、端部饱满度和截面来源。[放样控制柄](https://github.com/tangency-labs/solidcraft/blob/v0.66.0/crates/engine/src/schema/loft_handles.rs)可查询截面对应点。openSolid 这条精确路径使用有序单链草图，自动配对角点与起始缝，端部采用自然条件。手动连接线、任意导轨和多环插值仍有差距。

- [有理放样](../desktop/internal/cad/loft_interpolation.go)按首截面法向的投影距离建立自然三次插值，沿 V 方向保持 C²。U 方向的分段保留原折角。相邻片在不同区间使用各自的 [0,1] 参数，解释导数时需要计入间距。圆弧使用正权重的公共分母，未对预览折线重新拟合。
- [偏心圆样件](../desktop/testdata/advanced/natural-loft.json)的半径分两段，局部 t∈[0,1] 上分别为 `6+(37t−5t³)/8` 和 `10+(66t−135t²+45t³)/8`。积分 `π∫r² dz` 得 123211π/48 mm³。OCCT 封口和 STEP、IGES 回读均为 1 个实体、1 个壳、10 个面，体积 8064.141093 mm³。另测了合并与切除、方到圆的倾斜端面和 [直线、圆弧、样条混合的开放曲面](../desktop/testdata/advanced/natural-skin.json)。
- [局部检查](../desktop/internal/cad/loft_guard.go)利用控制点差向量和齐次细分检查各片的切向量，拒绝无法证明局部正则的区间。[窄颈回归](../desktop/internal/cad/loft_interpolation_test.go)包含 25 个采样位置都为正但区间内半径降为零的反例。全局干涉仍须由 OCCT 检查。建议通过 [MCP 试算](../desktop/MCP.md#自然三次放样)配合 `requireExact:true` 验收。

### v23 的混接与交付试验

SolidCraft 的公开接口可以选择两条实体边链。openSolid 现在可以直接读取两张未剪裁 NURBS 或曲线网曲面的自然外边界，或者沿用两张平行草图。起端和末端可分别设置 G0、G1、G2，G1/G2 可分别设置强度。任意实体的局部边链、闭合接缝定位和跨多个剪裁面的连续性传播仍有差距。

- [曲面边界混接](../desktop/testdata/advanced/surface-bridge.json) 连接两张次数和权重不同、参数方向相反的曲面。沿接缝汇总节点，用 de Boor 极形算法提取各段，再分别从相邻曲面计算齐次位置和一、二阶导数。两端均为 G2 时，OCCT 生成一个开放壳，共 3 个面，面积约 409.589676 mm²。
- [三片顶盖](../desktop/testdata/advanced/bridge-solid.json) 将两张二次曲面和中间的五次过渡面缝合到侧壁和底面，得到一个 8 面实体。每片的投影面积为 160 mm²，横向二次基函数的积分为 1/3。起末片的高度系数均值为 8/3，中间片的均值为 23.2/6。体积可独立复算为 `4800 + 160/3 × (16/3 + 23.2/6)` mm³。两端改成 G1 后中间片均值变为 4。严格编辑和撤销均与积分值一致。
- 两个样件都已用 OCCT 7.9.3 校验，保存重开以及 STEP、IGES 回读通过。另在 Python 中独立读取 STEP，沿 4 条接缝分别取 1001 点，比较位置、切平面与接缝横向法曲率。最大采样差小于 3×10⁻¹⁴ mm、5×10⁻¹³ 度和 3×10⁻¹⁵/mm。此检查针对上述模型和内核版本，不能作为整面误差保证。
- MCP 继续使用 `create_feature`、`build_part` 和 `inspect`。批处理可在缝合后按操作号检查中间曲面。详情见[混接参数](../desktop/MCP.md#两侧曲面边界混接)及[内核回归](../desktop/internal/cad/surface_bridge_test.go)。

### v22 的 U/V 曲线网

- [六条交叉样条](../desktop/testdata/advanced/curve-network.json) 分为有序的 U 与 V 两组。Gordon 插值将两个方向的曲线插值相加，再扣除交点的张量积插值。按格构造有理 Bézier 面片，经过全部输入曲线。例中得到 1 个开放壳、4 个面，面积 **372.496425 mm²**。另测圆弧网、反向曲线与错开 0.002 mm 的交点。
- [穿过点阵的顶盖](../desktop/testdata/advanced/network-solid.json) 采用自然三次插值。沿每一方向，中点基函数在前半段为 `(3t−t³)/2`，后半段为镜像，平均值为 5/8。顶盖体积贡献为 `320 × 高差 × 25/64`。高差 8 与 12 mm 时，精确实体分别为 **4200 和 4700 mm³**，与积分一致。两个样件都做了保存重开及 STEP、IGES 回读，见[自动回归](../desktop/service_nurbs_test.go)。
- 仍要求每向 2–8 条有序的平面草图，逐个交点分段，位置差不超过 10⁻⁸ mm。圆弧每段至多 90°。支持显式交点和曲线方向自动翻转，尚不能自动分解任意空间边链，也没有通用自由曲面裁剪。曲线网连续性受输入曲线影响。

### v21 可复测结果

1. **独立曲面与实体。** [曲面顶盖批处理](../desktop/testdata/advanced/nurbs-solid.json) 用 3 × 3 的双二次控制网作为 20 × 16 × 10 mm 底座的顶面。中间控制点比周边高 `a`，高度增量为 `4a·u(1−u)v(1−v)`。积分得到体积 `320 × (10+a/9)`。取 9 和 18 mm，OCCT 报告 **3520 和 3840 mm³**。初始质心为 (0, 0, 5.52) mm，一个实体、六个面，STEP 与 IGES 回读通过。一个边界点产生 0.002 mm 缝隙时，严格模式拒绝该次修改。见[服务回归](../desktop/service_nurbs_test.go)。
2. **边界与连续性。** 直线、圆弧和三次插值样条分成有理 Bézier 段。配对段在齐次坐标中统一分母和次数，构造四边 Coons 或沿截面共同法向的三次、五次过渡。检查边界、端部导数、法向和曲率，插入节点应保持原形。[新版混接](../desktop/testdata/advanced/coons-blend.osd) 重放 [knit.json](../desktop/testdata/advanced/knit.json) 得到 1 个开放壳、4 个面、面积 **764.4874 mm²**。旧 [knit.osd](../desktop/testdata/advanced/knit.osd) 保持原有网格定义。v21 尚不能指定两条任意实体边及各自的支撑面，缺少多排 U/V 曲线网与自由裁剪。
3. **离线零件。** 用 [Actions 组件](https://github.com/winterlzd/openSolid/actions/runs/49695327925) 和 MCP 对 SW 2026 私有样件实测。保存实体为 1 体、1 壳，13 个平面、26 个圆柱面，体积 **49920.187795 mm³**。独立 OCCT 读回 STEP 为 **49920.187807 mm³**。导入阶段有拟合，采样偏差不构成全域误差保证。加入外部参考恢复后，另得 7 张可编辑草图，43 个图元、107 条约束（含 23 个驱动尺寸），逐个增加 0.1（长度用 mm，角度用度）、撤销、重做。每张都有闭合轮廓，5 张完全定义，第 1、4 张各余 2 个自由度。草图与保存实体独立，原始依赖关系、特征历史和标注排布仍有缺口。另测 3 个 SW 2022 样件共恢复 4 张草图，SW 2011 的 OLE 样件也已从压缩索引恢复直线草图。版本覆盖以这些样件为限。

4. **柱根过渡。** [柱根圆角](../desktop/testdata/advanced/root-fillet.json) 的两条相贯直边采用 R6 时 OCCT 体积为 **11034.4011 mm³**，将半径改为 4 mm 后为 **11008.5170 mm³**。检查 STEP、IGES、单边与双边、斜端板、贯穿槽切开的柱壁和失效引用。适用于圆柱与平行于轴线的平面之间有完整支撑带的恒半径凹边。一般曲面交线仍是缺口。
5. **几何筛选。** 两个 Ø6 通孔同轴向，先只按半径与轴向查询会得到两个候选。增加轴线上一点只保留一面，再按该面及顶面共边得到完整孔口。见 [MCP 回归](../desktop/mcp_test.go) 的 `TestMCPGeometricSelection`。圆柱与垂直端面的交圈采用已知轴和半径，以避免将裁剪弦上的新增顶点当成设计圆上的点。

6. **可选参数化重建。** 使用 `workspace.open` 的 `params.sketchMode="rebuild"` 另读同一 SW 2026 样件。得到 7 张草图驱动的 2 个凸台、5 个切除与 1 个柱根圆角。2 张草图关联唯一吻合的实体面。迭代重建时依次消耗第 6、5 张草图，符合记录中的 ID。OCCT 体积 **49920.187770 mm³**，面积 **18157.258786 mm²**，1 体、1 壳、54 面。与第 3 项各做一次材料差集，均无残余实体。分别读回两份 STEP 再做双向差集也为空。面数不同，方向、终止条件和拓扑关联有推断值。保存重开后将第五张草图的直径 7 改为 7.5 mm，体积变为 **49886.022950 mm³**，变化量与 6 mm 厚材料的两圆面积差相符，撤销、重做和改后重开均通过。
7. **关联编辑。** 独立草图用 5 个固定构造图元保留参考。重建时用 5 个投影取代相应锁定约束，剩余 102 条草图约束。第 4、5 张各引用一段圆弧，第 6 张引用直线，第 7 张引用两个顶点。另有两个中点按原始关系恢复。用 [MCP 试算](../desktop/MCP.md#按原始标注修改尺寸) 从同一初始文档分别把 20 个长度和 3 个角度增、减 0.1 mm 或 0.1°，46 次均通过。另将全部 23 项各增加一次并原子提交，OCCT 得到 1 体 1 壳、**50033.160643 mm³**。单独把第 4 张草图的槽角从 30° 改到 30.1°，体积不变，双向差集却各有 **4.537856 mm³**，可检出槽的移动。撤销后差集恢复为空。仅验证这组扰动，不能据此推断任意尺寸组合的稳定性。
8. **反例与复现。** 见 [合成历史](../desktop/internal/exchange/sldprt_history_test.go) 和 [三份 SW 2022 及一份 SW 2011 样件](../desktop/service_sldprt_test.go)。孔位平移 0.1 mm 时，即使面积和体积不变也会拒绝。源文件未附加到仓库。只在能独立读取实体、索引可核对、轮廓及参数受支持、完整重建通过时提交候选。未测试任意文件、原厂特征标识或原厂再生行为。
9. **旧版抽壳。** [OLE 读取器](../desktop/internal/exchange/sldprt_compound.go)仅使用保存配置。布局 4700 的试件恢复 4 条线段和 10 个约束，另有单向凸台和一个朝内的末步抽壳。按内壁偏移和支撑平面识别开口，OCCT 体积为 424 mm³。合并壁厚和深度修改后增加 416 mm³。截断、损坏、非唯一开口和不同壁厚均不能按此规则重建。

### v19 精确重建回归

基线为 [bc8aee5](https://github.com/winterlzd/openSolid/commit/bc8aee5d54e8fac1e06c592faa85ecc7377dab8d)。下面三个样件此前均会被 `--strict-exact` 拒绝。数据来自 Linux x64、OCCT 7.9.3 的 openSolid 本地回归，不是两款软件的同机跑分。

| 样件 | 解析基准和回读 | 适用边界 |
|---|---|---|
| [四棱变半径圆角](../desktop/testdata/advanced/fillet.osd) | 40×30×20，四条竖棱的等距半径为 1、2、1、3 mm。保形三次半径律 `r(t)` 的平方积分为 919/315，材料体积为 24000 − 20(4 − π)×919/315 = **23949.9126 mm³**；方向另由质心和两个端面的面积验证 | 单个实体、两个相互垂直的平面之间的凸直边。保留同一半径律和边方向；若圆角交叠、切削超出材料或结果分裂，拒绝精确结果 |
| [加厚底板外壳](../desktop/testdata/advanced/shell.osd) | 40×30×20，顶面开口、侧壁 2、底 4 mm。材料体积 = 40×30×20 − 36×26×16 = **9,024 mm³**。底改 5、总高改 26 后为 **11,544 mm³**。另用质心验证相对两侧的不等壁厚没有对调 | 多厚度限单个全平面实体。逐面检查生成面的实际偏移；分裂共面导致歧义、开口与保留面冲突或保留面消失时拒绝精确输出 |
| [零曲率端部放样](../desktop/testdata/advanced/loft.osd) | 高 25，半径 10 → 5 mm，预览网格约 4,688.0019 mm³。令 `h(t)=10t³−15t⁴+6t⁵`，半径 `10−5h(t)`，积分体积 = 25π(50 + 25×181/462) = **4,696.2390 mm³**。端部换为法向时用三次曲线，体积为 **4,656.2891 mm³** | 两个平行截面、同轴单圆、无引导线。OCCT 旋转三次或五次 Bézier 母线，不以离散切片近似曲面。偏心、带孔或普通平滑放样不在此路径内 |

在 `desktop/` 目录配置 `OPEN_SOLID_OCCT_WORKER` 指向本次构建的内核后运行：

```sh
go run ./cmd/opensolid-cli check testdata/advanced/fillet.osd --strict-exact
go run ./cmd/opensolid-cli check testdata/advanced/shell.osd --strict-exact
go run ./cmd/opensolid-cli inspect testdata/advanced/loft.osd --exact --json
go test -count=1 -run 'Test(ExactStraightSweep|AnalyticStationFillet|AnalyticHollowBlock|MultiShell|ControlledCircularLoft|StrictAdvancedMCPExamples)' . ./internal/exchange
```

[外壳服务测试](../desktop/service_detail_test.go)验证严格编辑、撤销重做、保存重开和 STEP / IGES 导回；[放样交换测试](../desktop/internal/exchange/loft_interop_test.go)还覆盖倾斜反向截面和放样切除。变截面扭转扫描和旧版 v19 混接缝合样件仍应在严格模式下拒绝，不得将网格替作精确结果。另有 [无扭转直线扫描正例](../desktop/testdata/advanced/sweep-linear.json)：4×4 mm 方截面沿 30 mm 直线渐变为 8×8 mm，按比例积分是 16×30×(1+2+4)/3＝**1120 mm³**；实体保留六个真平面，末端倍率改 3 后为 **2080 mm³**。上述五件原始样件未改动。另加[解析片体缝合正例](../desktop/testdata/advanced/knit-analytic.osd)：20×10 和 20×15 mm 的平面共用一条 20 mm 边，合为面积 **500 mm²** 的单个开放壳。STEP / IGES 回读均为 2 面、7 边、1 壳、0 实体。CLI `check --strict-exact --json` 用 `scope: "surfaceBoundaries"` 与 `watertight: false` 区分开放片体与封闭实体。原来的混接正例不能以网格替代精确输出。

### v20：将解析闭壳缝成实体

[圆筒闭壳样件](../desktop/testdata/advanced/knit-solid.osd) 由两张圆盖和一张圆柱壁组成。严格 B-Rep 从解析来源缝成单个实体，体积 **640π ≈ 2010.6193 mm³**，质心为 **(0, 0, 5) mm**；STEP 和 IGES 回读后均是一个实体，无游离曲面。少盖、缝隙及无严格模式时拒绝提交，默认缝合仍生成开放片体。[分组缝合样件](../desktop/testdata/advanced/knit-staged.osd) 先把壁与底缝成一张开放片体，再与顶盖组成该实体。两次缝合分别校验各自的边界和拓扑。顶盖上的贯穿孔经重新排序、编辑孔径、保存重开仍保留；Ø6 孔的 STEP / IGES 体积均为 **550π ≈ 1727.8760 mm³**。这里没有实现深层嵌套、裁剪或导入片体通用修复、组合内外多壳、任意自由曲面或 G2 缝合。

## 哪些差距最影响工作

| 场景 | SolidCraft 公开能力 | openSolid 当前能力和差距 |
|---|---|---|
| 让模型发现命令并验证结果 | `list_commands`、`describe_command`、`execute`、`batch`、紧凑输出和逐步增量。可独立无头运行或桥接应用。`view.pick` 支持世界射线，窗口连接后还能按像素拾取 | 桌面进程提供 11 个工具、按需参数指南和原子批处理。新增 7 工具纯文本配置，能从三视图定位、剖切、测厚、按投影坐标选面再核对。桌面包可直接以 `--mcp-stdio` 或 `--mcp-http` 启动独立工作区，也可通过桌面 HTTP 操作活动文档。可按世界射线拾取与测厚，用孔向导设计记录和最终实体逐孔核对。部分命令尚无完整参数指南，按窗口像素拾取、跨文档差异报告与协作桥接仍有差距 |
| 手工草图 | 约束与自动约束、样条、切弧、曲率、编辑和诊断命令 | 回放发现连线起点附近的抖动曾误切圆弧，快速连续点击还可能丢失前段关联。现按有顺序的事件处理，附着实际图元 ID，并在抬起时提交一次。空间索引降低大草图选点代价。能按初始方向选择相切或法向弧，分支前停止选链，按类型过滤并在重叠候选中循环选择。可切换相邻面的闭环、投影单个孔口和选取解析相切组。复杂曲率关系、自由曲面上的相切传播与更多输入设备仍需验证 |
| 复杂零件 | 历史特征、曲面边界、填补、混接、缝合、自由形状，以及塑料件规则、卡扣与唇边 | 已有草图、拉伸、旋转、圆形扫描、直纹、非等距自然三次与部分端部受控放样、分面壁厚、有限裁剪与加厚，以及钣金和焊件。精确缝合支持指定来源的开放片体或可定向闭壳；任意裁剪与高阶自由曲面、完整塑料件规则仍有差距。对关键步骤要检查修改后的几何和下游引用，不能只数按钮 |
| 装配与图纸 | 零部件、关节、干涉、爆炸图、BOM、剖视、标注、标题栏和多种输出 | 可做刚性子装配、配合、BOM、工程图和关联检查。左右侧基准面、数值投影与新图纸默认值一致。重复实例可共享局部几何、合并绘制，按姿态分别拾取和测量。大装配首屏、拓扑变化后的引用保持与复杂剖视表达仍需用同一批样件验收 |
| 交换与扩展 | 官方列出 OpenUSD、FreeCAD、Rhino、URDF 等交换路径及 WebAssembly 插件 | openSolid 已有 OCCT 交换、STEP/IGES、网格与图纸导出。精确交换限受支持的几何和特征组合。进一步扩大精确回读验证和文件互操作，比在工具面板列出未实现选项更有价值 |
| 浏览器与 Mac | 官方提供[浏览器版](https://solidcraft.io/app)和桌面版 | openSolid 在桌面 WebView 中执行 Three.js。此次减少高分屏连续导航时的填充量、重复拾取、轮廓和显示拓扑构造。用户报告的帧率差还需要同机、同窗、同模型的配对数据 |

## 按官方教程验收

| 参考操作 | 可重放步骤和判断依据 |
|---|---|
| [草图模式][modes]、[画线][line]、[相切圆弧自动切换][transition] | 在原点按 `L` 画第一段，在端点附近移动几像素再画第二段，应得到两条相连直线。先离开、回到端点、再移出，或按 `A`，应预览切弧。完成后恢复画线。双击结束链，按住拖出再释放只画一段 |
| [相切与法向圆弧][tangent] | 从线、弧或开放样条的端点开始，沿切向或法向先移出小段距离，再指定终点。返回端点附近重选意图。检查顺逆方向、相切或垂直关系及修改后的求解。失败后核对已有几何、版本和撤销栈 |
| [选择其他][other]、[选择链][chain] | 在交叉线中切换候选，Ctrl 追加相接的链。删除后应保留仅交叉而不相接的线。右键临时隐藏实体前面，在后面建草图，核对其坐标和法向，退出列表后前面恢复 |
| [选择环][loop]、[选择相切][tangency]、[转换实体引用][convert] | 在有通孔的矩形板上新建草图。快速切前视、按 F，再右击外边选环，可切换到另一相邻面。切回后投影得到四条线，撤销一次全部移除。选面后按住 Ctrl 点孔边，转换只得到一个圆。相切组限于已识别的直线、圆弧及共享直母线的平面或圆柱面 |
| [选择过滤器][filters] | F5 显示工具栏，E 过滤边线、X 过滤面、V 过滤顶点。F6 暂停或恢复组合。在二维草图限定端点，再用 Ctrl 框选追加点。切为线段过滤，尺寸和关系图标不再拦截单击。模型的过滤与草图分开保留，目前未覆盖工程图标注等全部类型 |
| [透视图][perspective] | 默认正交。同一观察射线在前后平行平面的横纵坐标应相同。启用透视图后，离轴射线在两个面上的坐标应不同。检查近距离缩放不会截掉深零件。尚无修改透视距离的面板 |
| [自动关系][auto]、[捕捉][snap]、[快速捕捉][quick] | 网格捕捉默认关闭。按住 Ctrl 临时抑制自动关系。单击快捷捕捉只限定下一图元，双击工具栏按钮锁定。拖近端点、中点或曲线后释放，检查真实几何关系和单次撤销。无法求解的附加关系不应破坏原草图 |
| [直线属性][linepm]、[草图选项][options] | 启用屏幕输入，点原点，输入 `32`、Tab、`30`、Enter。检查局部终点约为 (27.7128,16)，长度与角度都是驱动尺寸，自由度为 0。修改单线方向跨过 0° 或正好翻转 180° 后仍能求解。矩形按宽、高输入，圆按直径输入 |
| [边角矩形][corner]、[三点中心矩形][center]、[直槽口][straight]、[圆心圆弧槽][arcslot]、[三点圆弧槽][three] | Shift 画正方形。三点中心矩形依次指定中心、半长方向和宽度。普通直槽最后一点确定宽度，圆弧槽则是第四点。检查顺逆时针、优弧、闭合、相切和拉伸。指定宽度可跳过最后一步 |
| [中键][middle]、[视图旋转][rotate]、[平移][pan]、[滚转][roll]、[缩放][zoom]、[上一视图][prev] | 中键旋转，Ctrl + 中键平移，Shift + 中键缩放。方向键旋转，Shift 配合方向键转 90°，Alt 配合左右键滚转。Z 缩小，Shift + Z 放大。回到前一视图时检查定向与缩放。Mac 触控板捏合与合成滚轮事件不能算两次 |
| [标准三视图][views]、[第一角与第三角投影][proj]、[剖视图][sections] | 用非对称零件检查切换前后的孔位、局部坐标、截面和侧视方向。切换后重新打开旧文件，确认支撑没有镜像。投影视图是正交表达，MCP 的数值查询不创建工程图，也不替代正式剖视标注 |

快捷键与手势详见[桌面操作说明](../desktop/README.md#2d-草图交互)。已覆盖的路径见[浏览器回放](../desktop/scripts/verify-interactions.mjs)、[输入状态测试](../desktop/tests/sketch_input.test.ts)和[内核/服务端测试](../desktop/service_sketch_shape_test.go)。上述验收针对列出的操作，未覆盖 SolidWorks 所有工具和状态组合。

## 国标习惯

[GB/T 14692—2008《技术制图 投影法》][gbproj]、[GB/T 4458.1—2002《机械制图 图样画法 视图》][gbviews]、[GB/T 4458.6—2002《机械制图 图样画法 剖视图和断面图》][gbsections] 是相关标准。链接为国家标准公开信息页。此设置实现侧视偏好与第一角法默认布局，未做制图全条文符合性认证。

| 设置 | 主视 | 俯视 | 右侧图位 | 草图局部 U、V 与法向 |
|---|---|---|---|---|
| 默认关闭，第三角法 | 左下 | 主视上方 | 右视 | −Z、+Y、+X |
| 开启，第一角法 | 左上 | 主视下方 | 左视 | +Z、+Y、−X |

更改的是新视图、侧基准面入口、标准快捷命令和新图纸的默认投影。旧文件中已明确指定的方向、图纸属性和自动化指令继续按原义解释。MCP 用 `side` 跟随偏好，用 `left` 或 `right` 指定物理方向。详见[非对称样件测试](../desktop/service_views_test.go)。

## 可复测的性能结果

以下 CPU 样本取自同一 Linux 工作区（AMD EPYC 9V74、Go 1.27.5、Bun 1.4.5）。基线为 [f310167](https://github.com/winterlzd/openSolid/commit/f310167cc8dc6c5ab715dd45cb4bc6522daeadd8) 的对应实现，射线和拖动也可以在新代码中直接对照。计时受运行环境影响，数值用于定位热点。

| 样本与命令，在 `desktop/` 执行 | 基线 | 更新后 | 测量范围 |
|---|---:|---:|---|
| `bun scripts/bench-sketch.ts 4000`，画线 | 35.088 ms | 0.042 ms | 4,000 个分散图元，60 次移动的中位数，热索引，不含绘制与求解 |
| 同上，选择 | 38.547 ms | 0.004 ms | 仅正对草图平面的同一组输入，密集重叠场景收益会降低 |
| `bun scripts/bench-picking.ts`，160,000 面片 | 6.454 ms | 0.013 ms | 单射线中位数，两次累计均命中 208 次。该样件一次性建立 BVH 用时 84.8 ms，不能忽略首次载入代价 |
| `bun scripts/bench-topology.ts`，25,600 面片 | 83.38 / 40.34 ms | 7.80 / 0.17 ms | 零件 / 装配体中位数。合成圆环提供分组、边及法线，装配体可跳过重算 |
| `go test . -run '^$' -bench BenchmarkSketchMove -benchmem -benchtime=500ms` | 907 µs、21,136 B | 7.4 µs、394 B | 已有 10 张矩形草图，拖动活动草图的线段。平均服务时间和 JSON 体积，松开后仍完整提交 |

[草图与拾取对照图](images/v2.4.0/sketch.png)采用对数刻度。十倍差异在横轴上占相同距离。

第二组测试以 [d664a41](https://github.com/winterlzd/openSolid/commit/d664a412a3d2669b68f35d26e7793814cd960aa4) 为基线。重复件在基线中展开局部几何，更新后用同一快照里的 `geometryOf` 引用。位姿、材质和选中状态仍属各自实例。

| 样本 | 基线 | 更新后 | 测量范围 |
|---|---:|---:|---|
| `bun scripts/bench-assembly.ts`，静止相机 | 2.400 / 5.633 ms | 0.138 / 0.479 ms | 121 实例共 46,464 面片，预热后 240 次拾取的中位数 / P95。127 次顶点、5 次边线、108 次未命中 |
| 同上，边旋转边拾取 | 2.235 / 4.364 ms | 0.174 / 0.379 ms | 123 次顶点、10 次边线、107 次未命中。两组命中 ID 和顺序的校验值与基线一致 |
| `BENCH_PICK=1 bun test ./tests/viewport_pick.test.ts` | 0.081 / 0.049 ms | 0.017 / 0.012 ms | 2 万个模拟顶点和边段，单次边线 / 顶点拾取中位耗时 |
| `go test -v . -run TestAssemblySnapshotSharesOnlyIdenticalLocalGeometry` | 1,730,298 B | 157,811 B | 相同结果展开与共享后的整份 JSON。24 个重复件另有一个不同配置，校验未混用几何 |

**重复件绘制。** 运行 `OPEN_SOLID_ASSEMBLY_FRAMES=60 bun run test:interactions`。在 Linux Chromium、SwiftShader 的 640 × 480 WebGL 2 画布内交替绘制 11 × 11 个立方体，每件姿态独立。逐件和合并绘制分别预热 4 帧，各测 60 帧。比较相同视角的像素和三角形数量。[绘制调用图](images/v2.4.0/assembly.png)只对照本测试两种模式。

| 比较项 | 逐件绘制 | 合并绘制 |
|---|---:|---:|
| 不透明，含边线，每帧调用 | 242 | 2 |
| 一个零件临时隐藏单面 | 242 | 4 |
| 隐藏、压缩、透明、线框、独立姿态与选中状态混合 | 238 | 8 |
| 带剖切的着色模式 | 120 | 5 |
| 不透明场景提交时间中位数 / P95 | 2.7 / 7.6 ms | 0.7 / 2.4 ms |

两种模式的不透明场景均提交 10,164 个三角形。69,058 个前景像素中，最大颜色通道差超过 4 的像素有 2 个。调用次数与 CPU 端提交时间不能直接换算成显示帧率。

**导航回放。** 在 `desktop/` 运行 `OPEN_SOLID_NAV_TRIALS=3 bun run test:interactions`。以下为 Linux Chromium、SwiftShader、2 倍像素比，前视面半径 42 和 16 mm 的同心圆拉伸 40 mm。每轮回到同一定向和缩放，中键转动 36 步。交替先后顺序，每种模式取三轮，每轮均采到 35 个帧间隔，最后一帧场景共 20 次绘制调用。

| 高分屏加速 | 操作缓冲区 | 三轮平均帧间隔（ms） | 三轮 P95（ms） |
|---|---|---|---|
| 关闭 | 2,434 × 1,478 | 181.4、175.7、159.5 | 300.0、299.9、250.0 |
| 开启 | 1,648 × 1,000 | 104.3、117.6、104.3 | 200.0、200.0、316.7 |

[三轮导航对照图](images/v2.4.0/navigation.png)中，开启加速后平均帧间隔的中位数下降约 41%。第三轮加速时的长帧仍高于关闭时的长帧。停止后均恢复 2,434 × 1,478，CSS 边界与文档修订号不变。自动测试检查分辨率、手势与采样完整性，帧时间只作记录。该数据受共享 CPU 负载影响，不能外推到 Apple GPU。

**Mac 同机验收。** 在同一台 Mac 上固定电源模式、屏幕刷新率、窗口像素比、几何和边线设置，预热后各做三轮旋转、平移和缩放。记录静止与操作分辨率、首次拾取、帧间隔中位数和 P95。对同一零件与装配分别比较浏览器 SolidCraft、openSolid 开关加速前后。打包烟测在可见 WKWebView 中可采样平移，并对 64 件装配交替测试固定和自适应 2,400 × 1,500 缓冲区。模拟的缓冲区负载不能代表真实 Retina 屏幕。MCP `inspect` 的 `what=runtime` 可读取最近一次导航数据。后台窗口会节流，不能作为真机对照。

## 下一步优先级

1. 用带孔板、相切槽、角度跨零连线和重叠投影做真实鼠标与触控板回放。继续核对触控板手势、尺寸拖动和密集装配选择，记录图元、关系、自由度和撤销结果。已覆盖的选择过滤不包含剖视标注、焊接符号及网格面片等类别。
2. 在高分屏真机测首次大件导入和多实例装配。将建立空间索引的成本与连续导航拆开，验证复用、取消过期构造和内存峰值，保持面、边与图元标识不变。
3. 以参数改型为目标拓展命令指南与试算报告，重点追踪孔、装配配合与工程图关联是否一起更新。对无视觉客户端优先提供异常的位置、差值和可重试参数。[带孔板流程和数值边界](../desktop/MCP.md#纯文本建模与验证)可作为回归基准。
4. 扩充精确模型回读和复杂曲面基准，逐项验证体积、边界、面引用与图纸关联，再评估塑料件规则和额外交换格式。

[release]: https://github.com/tangency-labs/solidcraft/releases/tag/v0.66.0
[sc]: https://github.com/tangency-labs/solidcraft/blob/v0.66.0/README.md
[commands]: https://github.com/tangency-labs/solidcraft/blob/v0.66.0/docs/features.md
[scmcp]: https://github.com/tangency-labs/solidcraft/blob/v0.66.0/docs/mcp.md
[gbproj]: https://openstd.samr.gov.cn/bzgk/gb/newGbInfo?hcno=1072044E4F129FBC0423C354C2D6FE51
[gbviews]: https://openstd.samr.gov.cn/bzgk/gb/newGbInfo?hcno=1B3AE836354647D640A592D775EDB683
[gbsections]: https://openstd.samr.gov.cn/bzgk/gb/newGbInfo?hcno=98FC4489987C8309C89CC2816AFFCE9C
[modes]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/c_Sketch_Modes.htm
[line]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Sketching_Lines.htm
[transition]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Autotransitioning.htm
[auto]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Using_Automatic_Relations.htm
[snap]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/c_Sketch_Snaps.htm
[quick]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/c_Quick_Snaps.htm
[linepm]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/HIDD_DVE_SKETCH_LINE_CMD.htm
[options]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/HIDD_OPTIONS_SKETCH.htm
[corner]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Sketching_Corner_Rectangles.htm
[center]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Sketching_3_Point_Center_Rectangles.htm
[straight]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Sketch_Creating_Straight_Slot.htm
[arcslot]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Sketch_Creating_Centerpoint_Arc_Slot.htm
[three]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Sketch_Creating_3_Point_Arc_Slot.htm
[middle]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/r_Middle_Mouse_Button.htm
[rotate]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_rotate_view.htm
[pan]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_pan_fundamentals.htm
[roll]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_roll_view.htm
[zoom]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_zoom_in_out.htm
[prev]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_previous_view.htm
[views]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/c_Standard_3_View.htm
[proj]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/c_First_Angle_and_Third_Angle_Projection.htm
[sections]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/c_Section_Views_in_Drawings.htm
[tangent]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Sketching_Tangent_Arcs.htm
[other]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/HIDD_SelectOther_dlg.htm
[chain]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Select_Chain.htm
[filters]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/r_Selection_Filter_selection.htm
[perspective]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_perspective_fundamentals.htm
[loop]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Select_Loop.htm
[tangency]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/c_tangent_selection.htm
[convert]: https://help.solidworks.com/2025/english/SolidWorks/sldworks/t_Using_Convert_Entities.htm
