package cad

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

type dxfTag struct {
	code int
	val  string
}

func parseDXFTags(t *testing.T, raw string) []dxfTag {
	t.Helper()
	if !utf8.ValidString(raw) {
		t.Fatal("DXF output is not valid UTF-8")
	}
	trimmed := strings.TrimSuffix(raw, "\n")
	lines := strings.Split(trimmed, "\n")
	if len(lines)%2 != 0 {
		t.Fatalf("DXF line count must be even, got %d", len(lines))
	}
	tags := make([]dxfTag, 0, len(lines)/2)
	for i := 0; i < len(lines); i += 2 {
		code, err := strconv.Atoi(strings.TrimSpace(lines[i]))
		if err != nil {
			t.Fatalf("invalid DXF group code at line %d: %q (%v)", i+1, lines[i], err)
		}
		tags = append(tags, dxfTag{code: code, val: lines[i+1]})
	}
	if len(tags) < 2 || tags[len(tags)-1].code != 0 || tags[len(tags)-1].val != "EOF" {
		t.Fatalf("DXF must end with 0/EOF")
	}
	return tags
}

type dxfRecord struct {
	kind string
	tags []dxfTag
}

func (r dxfRecord) first(code int) (string, bool) {
	for _, tg := range r.tags {
		if tg.code == code {
			return tg.val, true
		}
	}
	return "", false
}

func (r dxfRecord) all(code int) []string {
	var out []string
	for _, tg := range r.tags {
		if tg.code == code {
			out = append(out, tg.val)
		}
	}
	return out
}

func splitDXFSections(t *testing.T, tags []dxfTag) map[string][]dxfTag {
	t.Helper()
	sections := make(map[string][]dxfTag)
	for i := 0; i < len(tags); i++ {
		if tags[i].code == 0 && tags[i].val == "SECTION" {
			if i+1 >= len(tags) || tags[i+1].code != 2 {
				t.Fatalf("SECTION missing name at tag %d", i)
			}
			name := tags[i+1].val
			start := i + 2
			end := start
			for end < len(tags) && !(tags[end].code == 0 && tags[end].val == "ENDSEC") {
				end++
			}
			if end >= len(tags) {
				t.Fatalf("SECTION %s missing ENDSEC", name)
			}
			sections[name] = tags[start:end]
			i = end
		}
	}
	return sections
}

func splitDXFRecords(tags []dxfTag) []dxfRecord {
	var out []dxfRecord
	for i := 0; i < len(tags); {
		if tags[i].code != 0 {
			i++
			continue
		}
		rec := dxfRecord{kind: tags[i].val}
		j := i + 1
		for j < len(tags) && tags[j].code != 0 {
			rec.tags = append(rec.tags, tags[j])
			j++
		}
		out = append(out, rec)
		i = j
	}
	return out
}

func parseHexHandle(t *testing.T, h string) uint64 {
	t.Helper()
	if h == "" || h != strings.ToUpper(h) {
		t.Fatalf("handle %q must be non-empty uppercase hex", h)
	}
	v, err := strconv.ParseUint(h, 16, 64)
	if err != nil || v == 0 {
		t.Fatalf("invalid hex handle %q: %v", h, err)
	}
	return v
}

func TestWriteDrawingDXFR2007StructureHandlesAndOwners(t *testing.T) {
	doc := NewDrawingDoc("轴承座工程图", "A3", "landscape")
	sh := doc.ActiveSheet()
	sh.TitleBlock.Title = "轴承座-主壳体"
	sh.TitleBlock.DrawingNo = "OS-2026-001"
	sh.TitleBlock.Scale = "1:1"
	sh.TitleBlock.Revision = "A"

	sh.Views = []*DrawingView{
		{
			ID:          "v1",
			Name:        "主视图",
			Kind:        "standard",
			Orientation: "front",
			Scale:       1,
			Pos:         V2(120, 160),
			ShowLabel:   true,
		},
		{
			ID:          "v2",
			Name:        "剖视图",
			Kind:        "section",
			Orientation: "front",
			Scale:       1,
			Pos:         V2(250, 160),
			SectionLine: &SectionLineSpec{Start: V2(100, 130), End: V2(140, 130), Label: "A"},
		},
		{
			ID:           "v3",
			Name:         "局部放大",
			Kind:         "detail",
			Orientation:  "front",
			Scale:        2,
			Pos:          V2(330, 160),
			DetailCircle: &DetailCircleSpec{Center: V2(120, 160), Radius: 12, Label: "B"},
		},
	}
	sh.Centermarks = []*DrawingCentermark{{ID: "cm1", Center: V2(120, 160), Radius: 6}}
	sh.Balloons = []*DrawingBalloon{{ID: "b1", ItemNo: 1, Anchor: V2(125, 165), Elbow: V2(140, 185), TextPos: V2(155, 185)}}
	sh.Notes = []*DrawingNote{
		{ID: "n1", Text: "未注倒角 C1，去毛刺", Pos: V2(40, 40), FontSize: 3.5, HasLeader: true, LeaderTarget: V2(80, 120)},
	}
	bom := sh.NewBOMTable("bom1", "v1", Vec2{})
	bom.Rows = []BOMRow{{ItemNo: 1, PartName: "轴承座", Description: "阳极氧化", Quantity: 2, Material: "6061-T6", MassKg: 0.456}}
	sh.BOMTables = []*BOMTable{bom}

	sh.Dimensions = []*DrawingDimension{
		{
			ID: "dim-h", Kind: "linear", ViewID: "v1",
			P1: V2(80, 120), P2: V2(160, 120), TextPos: V2(120, 108), Value: 80,
		},
		{
			ID: "dim-v", Kind: "linear", ViewID: "v1",
			P1: V2(80, 120), P2: V2(80, 190), TextPos: V2(68, 155), Value: 70,
		},
	}

	build := &DrawingBuildResult{
		Views: map[string]*ProjectedViewResult{
			"v1": {
				ViewID:       "v1",
				Scale:        1,
				VisibleLines: []Line2D{{A: V2(80, 120), B: V2(160, 120)}, {A: V2(80, 120), B: V2(80, 190)}},
				HiddenLines:  []Line2D{{A: V2(95, 135), B: V2(145, 135)}},
				HatchLines:   []Line2D{{A: V2(100, 140), B: V2(110, 150)}},
				BoundsMin:    V2(80, 120),
				BoundsMax:    V2(160, 190),
				controlEdges: map[string]controlEdge{
					"e-line": {kind: "line", a: V2(80, 120), b: V2(160, 120)},
				},
			},
			"v2": {
				ViewID:       "v2",
				Scale:        1,
				VisibleLines: []Line2D{{A: V2(220, 120), B: V2(280, 190)}},
				BoundsMin:    V2(220, 120),
				BoundsMax:    V2(280, 190),
			},
			"v3": {
				ViewID:       "v3",
				Scale:        2,
				VisibleLines: []Line2D{{A: V2(310, 140), B: V2(350, 180)}},
				BoundsMin:    V2(310, 140),
				BoundsMax:    V2(350, 180),
			},
		},
	}
	var err error
	if sh.Controls, _, err = sh.TrialControl(build, ControlEdit{
		Action: "set", ViewID: "v1",
		Anchor: &Vec2{X: 120, Y: 120}, Pos: &Vec2{X: 120, Y: 100}, Label: "A",
	}, "d1"); err != nil {
		t.Fatalf("add datum: %v", err)
	}

	var buf bytes.Buffer
	if err := WriteDrawingDXF(&buf, doc, sh.ID, build); err != nil {
		t.Fatalf("WriteDrawingDXF: %v", err)
	}

	raw := buf.String()
	tags := parseDXFTags(t, raw)
	sections := splitDXFSections(t, tags)
	for _, sec := range []string{"HEADER", "CLASSES", "TABLES", "BLOCKS", "ENTITIES", "OBJECTS"} {
		if _, ok := sections[sec]; !ok {
			t.Fatalf("missing required R2007 section %s", sec)
		}
	}

	// Verify HEADER variables
	hdr := sections["HEADER"]
	hdrVars := make(map[string][]dxfTag)
	for i := 0; i < len(hdr); {
		if hdr[i].code != 9 {
			i++
			continue
		}
		name := hdr[i].val
		j := i + 1
		for j < len(hdr) && hdr[j].code != 9 {
			hdrVars[name] = append(hdrVars[name], hdr[j])
			j++
		}
		i = j
	}
	if v := hdrVars["$ACADVER"]; len(v) != 1 || v[0].code != 1 || v[0].val != "AC1021" {
		t.Fatalf("$ACADVER = %+v, want AC1021", v)
	}
	if v := hdrVars["$INSUNITS"]; len(v) != 1 || v[0].code != 70 || v[0].val != "4" {
		t.Fatalf("$INSUNITS = %+v, want 4", v)
	}
	if v := hdrVars["$MEASUREMENT"]; len(v) != 1 || v[0].code != 70 || v[0].val != "1" {
		t.Fatalf("$MEASUREMENT = %+v, want 1", v)
	}
	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	extMax := hdrVars["$EXTMAX"]
	if len(extMax) != 3 || extMax[0].code != 10 || extMax[1].code != 20 || extMax[2].code != 30 {
		t.Fatalf("$EXTMAX malformed: %+v", extMax)
	}
	gotW, _ := strconv.ParseFloat(extMax[0].val, 64)
	gotH, _ := strconv.ParseFloat(extMax[1].val, 64)
	if math.Abs(gotW-sw) > 1e-6 || math.Abs(gotH-shH) > 1e-6 {
		t.Fatalf("$EXTMAX = (%v,%v), want sheet mm (%v,%v)", gotW, gotH, sw, shH)
	}
	if len(hdrVars["$HANDSEED"]) != 1 || hdrVars["$HANDSEED"][0].code != 5 {
		t.Fatalf("missing $HANDSEED in HEADER")
	}
	handseed := parseHexHandle(t, hdrVars["$HANDSEED"][0].val)

	// Track all handles across TABLES, BLOCKS, ENTITIES, OBJECTS.
	seenHandles := make(map[string]string)
	var maxHandle uint64
	registerHandle := func(h, ctx string) {
		v := parseHexHandle(t, h)
		if prev, dup := seenHandles[h]; dup {
			t.Fatalf("duplicate handle %s in %s (already in %s)", h, ctx, prev)
		}
		seenHandles[h] = ctx
		if v > maxHandle {
			maxHandle = v
		}
	}

	// Verify TABLES
	tableRecs := splitDXFRecords(sections["TABLES"])
	tablesSeen := make(map[string]bool)
	definedLtypes := make(map[string]bool)
	definedLayers := make(map[string]bool)
	var curTableName, curTableHandle string
	var modelSpaceBRHandle, paperSpaceBRHandle string
	var layerPlotStyleHandles []string
	var layerLtypeRefs []string

	for _, rec := range tableRecs {
		switch rec.kind {
		case "TABLE":
			name, _ := rec.first(2)
			h, _ := rec.first(5)
			owner, _ := rec.first(330)
			if owner != "0" {
				t.Fatalf("TABLE %s owner = %q, want 0", name, owner)
			}
			registerHandle(h, "TABLE:"+name)
			tablesSeen[name] = true
			curTableName, curTableHandle = name, h
		case "ENDTAB":
			curTableName, curTableHandle = "", ""
		default:
			hCode := 5
			if rec.kind == "DIMSTYLE" {
				hCode = 105
			}
			h, ok := rec.first(hCode)
			if !ok {
				t.Fatalf("table record %s missing handle code %d", rec.kind, hCode)
			}
			owner, _ := rec.first(330)
			if owner != curTableHandle {
				t.Fatalf("table record %s owner = %q, want %q", rec.kind, owner, curTableHandle)
			}
			registerHandle(h, "TABLE_REC:"+curTableName+":"+rec.kind)
			name, _ := rec.first(2)
			switch rec.kind {
			case "LTYPE":
				definedLtypes[name] = true
			case "LAYER":
				definedLayers[name] = true
				if lt, ok := rec.first(6); ok {
					layerLtypeRefs = append(layerLtypeRefs, lt)
				}
				if ps, ok := rec.first(390); ok {
					layerPlotStyleHandles = append(layerPlotStyleHandles, ps)
				}
			case "BLOCK_RECORD":
				if name == "*Model_Space" {
					modelSpaceBRHandle = h
				} else if name == "*Paper_Space" {
					paperSpaceBRHandle = h
				}
			}
		}
	}
	for _, wantTab := range []string{"VPORT", "LTYPE", "LAYER", "STYLE", "VIEW", "UCS", "APPID", "DIMSTYLE", "BLOCK_RECORD"} {
		if !tablesSeen[wantTab] {
			t.Fatalf("missing required table %s", wantTab)
		}
	}
	if modelSpaceBRHandle == "" || paperSpaceBRHandle == "" {
		t.Fatalf("missing *Model_Space or *Paper_Space BLOCK_RECORD")
	}
	for _, lt := range layerLtypeRefs {
		if !definedLtypes[lt] {
			t.Fatalf("LAYER references undefined linetype %q", lt)
		}
	}

	// Verify BLOCKS
	blockRecs := splitDXFRecords(sections["BLOCKS"])
	if len(blockRecs) != 4 {
		t.Fatalf("expected 4 records in BLOCKS (2 spaces x BLOCK/ENDBLK), got %d", len(blockRecs))
	}
	for _, rec := range blockRecs {
		h, _ := rec.first(5)
		owner, _ := rec.first(330)
		registerHandle(h, "BLOCKS:"+rec.kind)
		if owner != modelSpaceBRHandle && owner != paperSpaceBRHandle {
			t.Fatalf("BLOCKS %s has unexpected owner %q", rec.kind, owner)
		}
	}

	// Verify OBJECTS
	objRecs := splitDXFRecords(sections["OBJECTS"])
	var placeholderHandle string
	for _, rec := range objRecs {
		h, _ := rec.first(5)
		registerHandle(h, "OBJECTS:"+rec.kind)
		if rec.kind == "ACDBPLACEHOLDER" {
			placeholderHandle = h
		}
	}
	if placeholderHandle == "" {
		t.Fatal("missing ACDBPLACEHOLDER in OBJECTS")
	}
	for _, ps := range layerPlotStyleHandles {
		if ps != placeholderHandle {
			t.Fatalf("LAYER plot style 390 = %q, want %q", ps, placeholderHandle)
		}
	}

	// Verify ENTITIES
	entRecs := splitDXFRecords(sections["ENTITIES"])
	if len(entRecs) == 0 {
		t.Fatal("ENTITIES section is empty")
	}
	var lineCount, circleCount, solidCount, textCount int
	var foundChineseTitle, foundRotatedDim, foundSectionDup, foundGDTText bool
	sectionLabelCount := 0

	for _, rec := range entRecs {
		h, ok := rec.first(5)
		if !ok {
			t.Fatalf("entity %s missing handle", rec.kind)
		}
		registerHandle(h, "ENTITIES:"+rec.kind)
		owner, _ := rec.first(330)
		if owner != modelSpaceBRHandle {
			t.Fatalf("entity %s owner = %q, want *Model_Space %q", rec.kind, owner, modelSpaceBRHandle)
		}
		layer, _ := rec.first(8)
		if !definedLayers[layer] {
			t.Fatalf("entity %s references undefined layer %q", rec.kind, layer)
		}
		subclasses := rec.all(100)
		if len(subclasses) < 2 || subclasses[0] != "AcDbEntity" {
			t.Fatalf("entity %s invalid subclasses %v", rec.kind, subclasses)
		}
		switch rec.kind {
		case "LINE":
			lineCount++
			if subclasses[1] != "AcDbLine" {
				t.Fatalf("LINE subclass = %v, want AcDbLine", subclasses)
			}
		case "CIRCLE":
			circleCount++
			if subclasses[1] != "AcDbCircle" {
				t.Fatalf("CIRCLE subclass = %v, want AcDbCircle", subclasses)
			}
		case "SOLID":
			solidCount++
			if subclasses[1] != "AcDbTrace" {
				t.Fatalf("SOLID subclass = %v, want AcDbTrace", subclasses)
			}
		case "TEXT":
			textCount++
			if len(subclasses) != 3 || subclasses[1] != "AcDbText" || subclasses[2] != "AcDbText" {
				t.Fatalf("TEXT subclasses = %v, want [AcDbEntity AcDbText AcDbText]", subclasses)
			}
			// Verify group 73 only appears after the second AcDbText subclass marker.
			secondAcDbTextIdx := -1
			acDbTextSeen := 0
			for idx, tg := range rec.tags {
				if tg.code == 100 && tg.val == "AcDbText" {
					acDbTextSeen++
					if acDbTextSeen == 2 {
						secondAcDbTextIdx = idx
					}
				}
				if tg.code == 73 && (secondAcDbTextIdx < 0 || idx < secondAcDbTextIdx) {
					t.Fatalf("TEXT group 73 appeared before second AcDbText marker: %+v", rec.tags)
				}
			}
			txt, _ := rec.first(1)
			if layer == "TITLEBLOCK" && txt == "轴承座-主壳体" {
				foundChineseTitle = true
			}
			if layer == "SECTION" && txt == "A" {
				sectionLabelCount++
			}
			if layer == "DIMENSION" {
				if angStr, ok := rec.first(50); ok {
					ang, _ := strconv.ParseFloat(angStr, 64)
					if math.Abs(ang) > 1 {
						foundRotatedDim = true
					}
				}
			}
			if layer == "GDT" {
				if v73, ok := rec.first(73); ok && v73 == "2" {
					foundGDTText = true
				}
			}
		default:
			t.Fatalf("unexpected entity type %q", rec.kind)
		}
	}
	if sectionLabelCount == 2 {
		foundSectionDup = true
	}

	if lineCount == 0 || circleCount < 2 || solidCount < 5 || textCount == 0 {
		t.Fatalf("unexpected entity counts: lines=%d circles=%d solids=%d texts=%d", lineCount, circleCount, solidCount, textCount)
	}
	if !foundChineseTitle {
		t.Fatal("missing UTF-8 Chinese title text in TITLEBLOCK")
	}
	if !foundRotatedDim {
		t.Fatal("missing rotated vertical dimension text (code 50)")
	}
	if !foundSectionDup {
		t.Fatalf("expected 2 duplicate section labels, got %d", sectionLabelCount)
	}
	if !foundGDTText {
		t.Fatal("missing GDT middle-aligned text with 73=2 after second AcDbText")
	}

	if handseed <= maxHandle {
		t.Fatalf("$HANDSEED (%X) must be > max handle (%X)", handseed, maxHandle)
	}
}

func TestWriteDrawingDXFSanitizesControlCodesAndPreventsInjection(t *testing.T) {
	doc := NewDrawingDoc("安全测试", "A4", "landscape")
	sh := doc.ActiveSheet()
	injected := "正常中文\r\n0\nLINE\n8\nGDT\n10\n0\n20\n0\n11\n99\n21\n99\x00\x07\x1b\x7f\u2028^J^M^@^?\xff"
	sh.TitleBlock.Title = injected
	sh.Notes = []*DrawingNote{
		{ID: "n1", Text: "10^3\t公差\r说明\n0\nCIRCLE\n8\nNOTES", Pos: V2(50, 50), FontSize: 3.5},
	}
	bom := sh.NewBOMTable("bom1", "v1", Vec2{})
	bom.Rows = []BOMRow{{ItemNo: 1, PartName: "零件\n0\nSOLID", Description: "描述^J换行", Quantity: 1, Material: "钢", MassKg: 0.1}}
	sh.BOMTables = []*BOMTable{bom}

	build := doc.Rebuild(sh.ID, nil)
	var buf bytes.Buffer
	if err := WriteDrawingDXF(&buf, doc, sh.ID, build); err != nil {
		t.Fatalf("WriteDrawingDXF: %v", err)
	}

	tags := parseDXFTags(t, buf.String())
	sections := splitDXFSections(t, tags)
	ents := splitDXFRecords(sections["ENTITIES"])

	var foundSanitizedTitle, foundSanitizedNote bool
	for _, rec := range ents {
		layer, _ := rec.first(8)
		// No GDT lines, no NOTES circles, no SOLID entities should have been injected.
		if rec.kind == "LINE" && layer == "GDT" {
			t.Fatalf("injected LINE entity on GDT layer: %+v", rec)
		}
		if rec.kind == "CIRCLE" && layer == "NOTES" {
			t.Fatalf("injected CIRCLE entity on NOTES layer: %+v", rec)
		}
		if rec.kind == "SOLID" {
			t.Fatalf("injected SOLID entity: %+v", rec)
		}
		if rec.kind == "TEXT" {
			txt, _ := rec.first(1)
			for _, r := range txt {
				if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == '\u2028' || r == '\u2029' {
					t.Fatalf("unsanitized control rune U+%04X in TEXT %q", r, txt)
				}
			}
			if layer == "TITLEBLOCK" && strings.HasPrefix(txt, "正常中文 ") {
				foundSanitizedTitle = true
				if !strings.Contains(txt, "^ J^ M^ @^ ?") {
					t.Fatalf("caret control codes were not escaped in %q", txt)
				}
			}
			if layer == "NOTES" && strings.HasPrefix(txt, "10^3 ") {
				foundSanitizedNote = true
			}
		}
	}
	if !foundSanitizedTitle || !foundSanitizedNote {
		t.Fatalf("expected sanitized title (%v) and note (%v)", foundSanitizedTitle, foundSanitizedNote)
	}
}

func TestWriteDrawingDXFErrorCases(t *testing.T) {
	doc := NewDrawingDoc("err", "A4", "landscape")
	if err := WriteDrawingDXF(nil, doc, "", nil); err == nil {
		t.Fatal("expected error for nil writer")
	}
	var buf bytes.Buffer
	if err := WriteDrawingDXF(&buf, nil, "", nil); err == nil || buf.Len() != 0 {
		t.Fatalf("expected error with 0 bytes for nil doc, got err=%v bytes=%d", err, buf.Len())
	}
}
