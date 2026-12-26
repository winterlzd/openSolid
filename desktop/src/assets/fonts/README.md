# 工程图制图字库

`OpenSolidDrawingGB.ttf` 和 `OpenSolidDrawingGB.woff2` 来自同一份字库。汉字使用朱雀仿宋字形，按 GB/T 14691—1993 的长仿宋比例调整字面和字宽。拉丁字母、希腊字母及数字使用 ISO 3098 B 型直体字形，标称笔画宽度为字高的十分之一。

- 朱雀仿宋由璇玑造字及贡献者制作，原版和本项目的字库派生版本保留 SIL Open Font License 1.1 许可。 [朱雀仿宋](https://github.com/TrionesType/zhuque) · [OFL 许可](OFL-Zhuque.txt)
- NormStroke 字形来自上游 SVG，按 CC0 1.0 提供。打包时将其单线字形扩展为同笔画宽度的闭合轮廓。 [固定版本 SVG](https://github.com/octycs/norm-stroke/blob/e4f7be3ee482d3026f19b7afae88c1e0c193316a/font/NormStroke.svg) · [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/)

使用 [build-drawing-font.py](../../../scripts/build-drawing-font.py) 和上述固定版本的 `NormStroke.svg` 可从项目内的 `ZhuqueFangsong-Regular.ttf` 重新生成字库。
