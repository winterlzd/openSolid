package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

var referenceHeadings = []string{"文件名", "原文件名", "引用配置", "引用状态", "零部件或视图", "文件夹"}
var referenceLabels = map[string]string{
	"open":       "打开的文档",
	"linked":     "外部引用",
	"embedded":   "内嵌副本",
	"snapshot":   "保存的副本",
	"unresolved": "未解析",
	"suppressed": "已压缩",
	"renamed":    "已改名",
	"imported":   "已导入",
	"virtual":    "虚拟零部件",
	"static":     "静态视图",
	"toolbox":    "标准件",
	"mesh":       "缓存网格",
	"inferred":   "推断件",
	"partition":  "内嵌实体",
}

type referenceRow struct {
	index, depth int
	fields       [6]string
}

func referenceRows(rows []FileReference, filter string, flat, renamed bool) []referenceRow {
	filter = strings.ToLower(strings.TrimSpace(filter))
	out := make([]referenceRow, 0, len(rows))
	for _, r := range rows {
		if renamed && r.Original == "" {
			continue
		}
		state := tr(referenceLabels[r.Status])
		if r.Suppressed && r.Status != "suppressed" {
			state += " · " + tr("已压缩")
		}
		if r.Hidden {
			state += " · " + tr("已隐藏")
		}
		row := referenceRow{r.Index, r.Depth, [6]string{r.File, r.Original, r.Configuration, state, r.Use, r.Folder}}
		if filter != "" && !strings.Contains(strings.ToLower(strings.Join(row.fields[:], "\t")), filter) {
			continue
		}
		if flat {
			row.depth = 0
		}
		out = append(out, row)
	}
	if flat {
		sort.SliceStable(out, func(i, j int) bool { return out[i].fields[0] < out[j].fields[0] })
	}
	return out
}

// The list is plain tabular text. Names supplied by an imported document
// must not add rows, alter columns or turn into spreadsheet formulas.
func referenceTSV(rows []referenceRow) string {
	var b strings.Builder
	for i, h := range referenceHeadings {
		if i > 0 {
			b.WriteByte('\t')
		}
		b.WriteString(tr(h))
	}
	for _, r := range rows {
		b.WriteByte('\n')
		for i, field := range r.fields {
			if i > 0 {
				b.WriteByte('\t')
			}
			field = strings.Join(strings.FieldsFunc(field, func(r rune) bool { return r == '\t' || r == '\r' || r == '\n' }), " ")
			first := strings.TrimSpace(field)
			if first != "" && strings.ContainsAny(first[:1], "@=+-") {
				b.WriteByte('\'')
			}
			b.WriteString(field)
		}
	}
	return b.String()
}

func referenceDialog(list *ReferenceList, closeDialog func()) {
	ctx := ui.Current()
	query, notice := ui.NewSignal(""), ui.NewSignal("")
	flat, renamed := ui.NewSignal(false), ui.NewSignal(false)
	rows := ui.NewMemoFunc(func() []referenceRow { return referenceRows(list.Rows, query.Get(), flat.Get(), renamed.Get()) }, nil)
	width := func() style.Length { return style.Px(max(320, min(1000, ctx.Size().Get().Width-92))) }
	height := func() style.Length { return style.Px(max(240, min(590, ctx.Size().Get().Height-110))) }
	ui.Column().Style(style.Width(width), style.Height(height), style.Padding(12), style.Gap(10)).Children(func() {
		ui.Text(tr("查找参考引用")+" · "+list.Title).Style(style.FontWeight(style.Bold), style.NoWrap(true))
		row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.TextInput(query).Placeholder(tr("按名称、配置或文件夹筛选")).Style(style.Grow(1), style.MinWidth(40)).AutoFocus()
			ui.Checkbox(flat, tr("平坦视图"))
			ui.Checkbox(renamed, tr("只看改名项"))
		})
		var columns []ui.TableColumn
		for i, title := range referenceHeadings {
			columns = append(columns, ui.TableColumn{Title: tr(title), Width: []float32{185, 150, 105, 126, 202, 0}[i], MinWidth: 80})
		}
		ui.Table(rows, func(r referenceRow) int { return r.index }, columns, func(r referenceRow, col int) {
			text := r.fields[col]
			if col == 0 && r.depth > 0 {
				text = strings.Repeat("    ", r.depth) + text
			}
			ui.Text(text).Tooltip(r.fields[col]).Style(style.NoWrap(true), style.FontSize(12))
		}).RowHeight(27).Select(ui.NewSignal(0)).Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { ui.Text(tr("没有匹配的引用")) })
		if list.Truncated {
			ui.Text(tr("引用数量超出上限，仅显示前 16384 项"))
		} else if list.ReferencedBytes > list.ArchiveBytes {
			ui.Text(fmt.Sprintf("%s %.2f MiB · %s %.2f MiB", tr("内嵌归档"), float64(list.ArchiveBytes)/(1<<20),
				tr("按引用合计"), float64(list.ReferencedBytes)/(1<<20))).Style(style.FontSize(12))
		}
		row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%d / %d", len(rows.Get()), len(list.Rows)) })
			ui.Text(func() string {
				if notice.Get() != "" {
					return notice.Get()
				}
				return tr("列表按实例显示，导入文件名仅供核对。")
			}).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12))
			ui.Button(tr("复制列表")).Disabled(func() bool { return len(rows.Get()) == 0 }).OnClick(func() {
				if err := mygo.Clipboard.Write(transfer.TextData(referenceTSV(rows.Get()))); err != nil {
					notice.Set(tr("复制失败"))
				} else {
					notice.Set(tr("列表已复制"))
				}
			})
			ui.Button(tr("关闭")).OnClick(closeDialog)
		})
	})
}
