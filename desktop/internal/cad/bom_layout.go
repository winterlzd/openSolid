package cad

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Offsets are in sheet millimetres from the top left, positive downward.
// Layout is derived from BOM rows for display and export, never persisted.
type BOMLayout struct {
	Width        float64    `json:"width"`
	Height       float64    `json:"height"`
	HeaderHeight float64    `json:"headerHeight"`
	Lines        []Line2D   `json:"lines"`
	Labels       []BOMLabel `json:"labels"`
}

type BOMLabel struct {
	Text   string  `json:"text"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Size   float64 `json:"size"`
	Header bool    `json:"header,omitempty"`
}

func defaultBOMColumns() []string {
	return []string{"itemNo", "partName", "description", "quantity", "material", "mass"}
}

// NewBOMTable preserves an explicit user position. Automatic placement
// leaves 5 mm of clearance to the right of the table inside the drawing frame.
func (s *DrawingSheet) NewBOMTable(id, viewID string, pos Vec2) *BOMTable {
	bom := &BOMTable{ID: id, ViewID: viewID, Pos: pos, ShowHeader: true, Columns: defaultBOMColumns(), Rows: []BOMRow{}}
	if pos == (Vec2{}) {
		w, h := PaperDimensions(s.PaperSize, s.Orientation)
		bom.Pos = V2(math.Max(30, w-15-bom.Layout().Width), h-18)
	}
	return bom
}

func (b *BOMTable) OutsideFrame(s *DrawingSheet, layout BOMLayout) bool {
	lo, hi := s.InnerFrame()
	return b.Pos.X < lo.X || b.Pos.Y > hi.Y || b.Pos.X+layout.Width > hi.X || b.Pos.Y-layout.Height < lo.Y
}

// Keep numeric designations and Latin words together when they fit.
// Long identifiers and CJK text can break at rune boundaries.
func wrapBOMCell(raw string, width, size float64, bold bool) []string {
	var lines []string
	for _, para := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		s := strings.TrimSpace(para)
		for s != "" {
			used := 0.
			end, breakAt, phrase := len(s), 0, 0
			for i, r := range s {
				w := estimateTextWidthMM(string(r), size, bold)
				if i > 0 && used+w > width {
					end = i
					if breakAt > 0 && !unicode.IsSpace(r) && r < 128 {
						end = breakAt
					} else if phrase > 0 {
						end = phrase
					} else if strings.ContainsRune("，。；、：！？）】", r) || utf8.RuneLen(r) == len(s)-i && unicode.Is(unicode.Han, r) {
						// Avoid starting a line with punctuation or a lone final ideograph.
						if _, n := utf8.DecodeLastRuneInString(s[:i]); i > n {
							end = i - n
						}
					}
					break
				}
				if unicode.IsSpace(r) {
					breakAt = i
				}
				used += w
				if strings.ContainsRune("，。；、：！？", r) && used >= width*.5 {
					phrase = i + utf8.RuneLen(r)
					breakAt = 0
				}
			}
			lines = append(lines, strings.TrimSpace(s[:end]))
			s = strings.TrimSpace(s[end:])
		}
	}
	return lines
}

func (b *BOMTable) Layout() BOMLayout {
	var out BOMLayout
	cols := b.Columns
	if len(cols) == 0 {
		cols = defaultBOMColumns()
	}
	widths := make([]float64, len(cols))
	for i, c := range cols {
		widths[i] = bomColWidth(c)
		out.Width += widths[i]
	}
	const pitch = 4.
	addRow := func(row *BOMRow) {
		header := row == nil
		size := 2.8
		if header {
			size = 3
		}
		n := 1
		cells := make([][]string, len(cols))
		for i, col := range cols {
			text := bomColHeader(col)
			if !header {
				text = bomCellText(*row, col)
				if col == "mass" && len(b.MeasuredVolumes) > 0 {
					if b.MassError != "" {
						text = "待重算"
					} else {
						text = strconv.FormatFloat(row.MassKg, 'f', 6, 64)
					}
				}
			}
			cells[i] = wrapBOMCell(text, widths[i]-3, size, header)
			n = max(n, len(cells[i]))
		}
		top := out.Height
		height := 7 + float64(n-1)*pitch
		out.Height += height
		if header {
			out.HeaderHeight = height
		}
		if top > 0 {
			out.Lines = append(out.Lines, Line2D{A: V2(0, top), B: V2(out.Width, top)})
		}
		x := 0.
		for i, cell := range cells {
			y := top + (height-pitch*float64(len(cell)-1))*.5 + size*.4
			for _, text := range cell {
				out.Labels = append(out.Labels, BOMLabel{Text: text, X: x + widths[i]/2, Y: y, Width: widths[i] - 3, Size: size, Header: header})
				y += pitch
			}
			x += widths[i]
		}
	}
	if b.ShowHeader {
		addRow(nil)
	}
	for i := range b.Rows {
		addRow(&b.Rows[i])
	}
	if out.Height == 0 {
		out.Height = 7
	}
	x := 0.
	for _, w := range widths[:len(widths)-1] {
		x += w
		out.Lines = append(out.Lines, Line2D{A: V2(x, 0), B: V2(x, out.Height)})
	}
	return out
}
