package exchange

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"math"
	"strconv"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

//go:embed swlayouts/drawing.zip
var swDrawingData string

var swDrawingLayout = loadSWLayout(swDrawingData)

// A sheet is a native 2D sketch and a detail folder. Imported PRP tokens and
// model names are never expanded and no live external reference is created.
type swSheetGeometry struct {
	points   []cad.Vec2
	ids      map[cad.Vec2]int
	lines    [][2]int
	notes    []swSheetNote
	pictures []swSheetPicture
}

type swSheetNote struct {
	at          cad.Vec2
	text        string
	size, angle float64
	advances    []float64 // paper millimetres, one per UTF-16 code unit
}

func (g *swSheetGeometry) point(p cad.Vec2) int {
	// Merge endpoints to 1 nm in paper space, including closed polylines.
	p.X = math.Round(p.X*1e6) / 1e6
	p.Y = math.Round(p.Y*1e6) / 1e6
	if g.ids == nil {
		g.ids = make(map[cad.Vec2]int)
	}
	if id, ok := g.ids[p]; ok {
		return id
	}
	id := len(g.points)
	g.ids[p] = id
	g.points = append(g.points, p)
	return id
}

func (p *swPlot) segment(a, b cad.Vec2) {
	if p.err != nil || a.Sub(b).Len() < 1e-5 {
		return
	}
	g := &p.geometry
	i, j := g.point(a), g.point(b)
	if len(g.points) >= 65535 || len(g.lines) >= 65534 {
		p.err = fmt.Errorf("SLDDRW 单张图纸的草图点或线段过多，请拆分图纸")
		return
	}
	if i != j {
		g.lines = append(g.lines, [2]int{i, j})
	}
}

// Native sketch pictures hold top-down RGB or RGBA, a bottom-left origin
// and a separate pixel scale for each paper axis. Embedded images remain
// independent of the sheet thumbnail and require no external image file.
type swSheetPicture struct {
	image      image.Image
	x, y, w, h float64
	id         int
	alpha      bool
}

func (pic swSheetPicture) name() string { return "SketchBitmap" + strconv.Itoa(pic.id) }

func (pic *swSheetPicture) write(a *swArchive) error {
	r := pic.image.Bounds()
	w, h := r.Dx(), r.Dy()
	if w < 1 || h < 1 || w > 16384 || h > 16384 || w*h > (partLimit-6)/3 || !(pic.w > 0 && pic.h > 0) {
		return fmt.Errorf("SLDDRW 草图图片尺寸无效")
	}
	opaque, ok := pic.image.(interface{ Opaque() bool })
	pic.alpha = !ok || !opaque.Opaque()
	channels := 3
	if pic.alpha {
		channels = 4
		if w*h > (partLimit-6)/channels {
			return fmt.Errorf("SLDDRW 透明草图图片过大")
		}
	}
	data := make([]byte, 6+channels*w*h)
	binary.LittleEndian.PutUint16(data, 0xffff)
	swPut32(data, 2, len(data)-6)
	if pic.alpha {
		// Keep the paper visible around shaded views. Draw straight RGBA
		// directly into the stream, respecting a cropped input's stride.
		dst := &image.NRGBA{Pix: data[6:], Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
		draw.Draw(dst, dst.Bounds(), pic.image, r.Min, draw.Src)
	} else {
		// Opaque pictures need only three bytes per pixel and one scanline.
		at := 6
		row := image.NewRGBA(image.Rect(0, 0, w, 1))
		for y := r.Min.Y; y < r.Max.Y; y++ {
			draw.Draw(row, row.Bounds(), pic.image, image.Pt(r.Min.X, y), draw.Src)
			for x := 0; x < 4*w; x += 4 {
				copy(data[at:at+3], row.Pix[x:x+3])
				at += 3
			}
		}
	}
	return a.add("Contents/"+pic.name(), data)
}

func (d *swDrawing) picture(pic swSheetPicture) {
	d.object("moSketchBitmap_c")
	d.u16(0x8043)
	d.next++
	d.text("Picture" + strconv.Itoa(pic.id))
	// Picture and profile share the generic feature header. A picture
	// has no dependent sketch handles and carries its own bitmap record.
	h := d.layout["@/profile"]
	d.Write(h[:8])
	d.u32(10000 + pic.id)
	d.Write(h[12:147])
	d.object("moSketchBitmapData_c")
	r := pic.image.Bounds()
	w, hp := r.Dx(), r.Dy()
	d.Write(swDoubles(pic.x/1000, pic.y/1000, 0, pic.w/(1000*float64(w)), pic.h/(1000*float64(hp)), 0))
	d.u32(w)
	d.u32(hp)
	d.u32(0)
	d.text(pic.name())
	d.u32(1)
	d.u32(0)
	// The transparency mode selects the bitmap stride as well as blending.
	if pic.alpha {
		d.u32(1) // swSketchPictureTransparencyFromFile
	} else {
		d.u32(0)
	}
	d.number(0)
	d.u32(0xffffff)
	d.Write(make([]byte, 13))
}

// Class definitions and instances share one MFC object table, including
// nested annotations. IDs of later sheets cannot be copied from the first.
type swDrawing struct {
	swBuffer
	camera                []byte
	layout                swLayout
	next                  int
	classes               map[string]int
	active, sketch        int
	pictures, annotations int
}

func newSWDrawing(a *swArchive, first string, n int) (*swDrawing, error) {
	l, err := swDrawingLayout()
	if err != nil {
		return nil, err
	}
	if err = a.addDefaults(context.Background(), l); err != nil {
		return nil, err
	}
	name := func(key string) []byte { return bytes.Replace(l[key], swString("Sheet1"), swString(first), 1) }
	if err = a.add("Header2", name("@/header")); err != nil {
		return nil, err
	}
	d := &swDrawing{layout: l, next: 0x82, classes: make(map[string]int)}
	d.Write(name("@/document"))
	d.u16(6 + n) // six document folders, then the sheets
	d.Write(l["@/folders"])
	return d, nil
}

func (d *swDrawing) object(name string) int {
	if ref := d.classes[name]; ref != 0 {
		d.u16(0x8000 | ref)
	} else {
		d.classes[name] = d.next
		d.next++
		d.u16(0xffff)
		d.u16(1)
		d.u16(len(name))
		d.WriteString(name)
	}
	d.next++
	return d.next - 1
}

func (d *swDrawing) feature(class, name string, id int, key string) int {
	return d.featureHeader(class, name, id, d.layout[key])
}
func (d *swDrawing) featureHeader(class, name string, id int, b []byte) int {
	obj := d.object(class)
	d.u16(0x8043) // moNodeName_c, in the fixed document header
	d.next++
	d.text(name)
	d.Write(b[:8])
	d.u32(id)
	d.Write(b[12:])
	return obj
}

func (d *swDrawing) geometry(g *swSheetGeometry) {
	d.object("sgSketch")
	d.u32(len(g.points))
	point := bytes.Clone(d.layout["@/point"])
	for i, p := range g.points {
		swPut32(point, 6, i+1)
		binary.LittleEndian.PutUint64(point[76:], math.Float64bits(p.X/1000))
		binary.LittleEndian.PutUint64(point[84:], math.Float64bits(p.Y/1000))
		d.Write(point)
	}
	d.u32(len(g.lines))
	line := bytes.Clone(d.layout["@/line"])
	for i, e := range g.lines {
		swPut32(line, 6, i+1)
		binary.LittleEndian.PutUint16(line[74:], uint16(e[0]))
		binary.LittleEndian.PutUint16(line[76:], uint16(e[1]))
		d.Write(line)
	}
	d.Write(d.layout["@/empty"])
	d.object("sgLineHandle")
	d.next++ // empty suObList in the handle
	h := d.layout["@/handle"]
	d.Write(h[:48])
	d.u32(len(g.points) + 1)
	d.u32(len(g.lines) + 1)
	d.Write(h[56:])
}

func (d *swDrawing) annotation(n swSheetNote, folder int) {
	b := d.layout["@/note"]
	// Plot coordinates specify a baseline. A native note starts at the
	// upper left, and the text direction rotates around its insertion point.
	top := n.at.Add(cad.V2(0, n.size).Rotate(n.angle))
	xyz := swDoubles(top.X/1000, top.Y/1000, 0)
	d.annotations++
	id := d.object("moDisplayNote_c")
	d.Write(b[2:4])
	d.u16(folder)
	d.Write(b[6:8])
	d.object("moCompNote_c")
	d.Write(b[10:88])
	d.object("moNoteData_c")
	d.u16(0x8043)
	d.next++
	d.text("Note" + strconv.Itoa(d.annotations))
	d.Write(b[108:130])
	d.u16(folder)
	d.Write(b[132:134])
	d.object("moAbsolutePoint_c")
	d.Write(xyz)
	d.Write(xyz)
	d.Write(b[184:253])
	d.object("moGenericText_c")
	d.text(n.text)
	d.Write(xyz)
	// An explicit character format carries the cap height in metres and
	// the rotation in radians. No machine-specific font path is embedded.
	d.u32(1)
	d.object("utCharFormat_c")
	d.text("Arial")
	height := n.size / 1000
	d.number(height)
	d.u32(0)
	d.number(n.angle)
	d.u32(0)
	d.Write(swDoubles(.001, 1, 0, 0, 1))
	d.Write(b[293:345])
	width := 0.0
	for _, advance := range n.advances {
		width += advance / 1000
	}
	lineHeight := height / .7
	ascent := lineHeight * .83
	d.Write(swDoubles(width, lineHeight))
	d.Write(b[361:391])
	d.object("moGenTextDataList_c")
	d.object("suObArray")
	chars := utf16.Encode([]rune(n.text))
	d.u16(len(chars) + 1)
	d.object("moTextDataLineHead_c")
	float := func(x float64) { d.u32(int(math.Float32bits(float32(x)))) }
	d.u32(0)
	d.u32(len(chars) - 1)
	float(lineHeight)
	float(width)
	float(ascent)
	d.Write(b[419:517])
	float(lineHeight)
	float(0)
	float(ascent)
	d.Write(b[529:547])
	x := 0.0
	for i, c := range chars {
		d.object("moTextDataChar_c")
		d.u32(i)
		d.u32(i)
		advance := n.advances[i] / 1000
		float(lineHeight)
		float(advance)
		float(ascent)
		float(lineHeight - ascent)
		d.u32(0)
		d.u16(0)
		float(x)
		x += advance
		d.u16(0)
		d.u16(int(c))
	}
	d.Write(b[627:667])
	d.u16(id)
	d.Write(b[669:800])
	// Duplicate display IDs leave earlier notes in the tree but invisible.
	d.u32(20000 + d.annotations)
	d.Write(b[804:822])
	d.Write(xyz)
	d.Write(b[846:852])
	d.object("moAttachPointData_c")
	d.Write(xyz)
	d.Write(xyz)
	d.Write(b[902:1255])
	d.Write(swDoubles(1, 0, 0, 0)) // no distance from the paper-space anchor
	d.Write(b[1287:1297])
	d.text(n.text)
	d.Write(b[1305:1343])
	d.object("moFavoriteHandle_c")
	d.Write(b[1345:])
}

func (d *swDrawing) profile(g *swSheetGeometry, base, serial int, format bool) (int, int) {
	pre := "@/"
	key := func(a, b string) string {
		if format {
			return pre + b
		}
		return pre + a
	}
	num := strconv.Itoa(serial)
	plane := d.feature("moRefPlane_c", "基准面"+num, base, key("plane", "formatPlane"))
	d.object("moAbsoluteRefPlnData_c")
	d.Write(d.layout[key("absolute", "formatAbsolute")])
	body := d.layout[key("profile", "formatProfile")]
	sketch := d.featureHeader("moProfileFeature_c", "草图"+num, base+1, body[:26])
	d.u16(len(g.pictures))
	for _, pic := range g.pictures {
		d.picture(pic)
	}
	d.Write(body[28:])
	d.geometry(g)
	d.object("moCompRefPlane_c")
	d.next++ // moTransRefPlaneData_c
	comp := d.layout[key("component", "formatComponent")]
	d.Write(comp[:89])
	d.u16(plane)
	d.Write(comp[91:])
	folder := d.feature("moDetailFolder_c", "细节"+num, base+2, key("detail", "formatDetail"))
	d.u16(len(g.notes))
	for _, n := range g.notes {
		d.annotation(n, folder)
	}
	d.Write(d.layout["@/detailEnd"])
	return sketch, folder
}

func (d *swDrawing) sheet(a *swArchive, sh *cad.DrawingSheet, i int, active bool, g *swSheetGeometry) error {
	// 0x7fff switches to the extended index representation. Do not wrap a
	// short reference into another object or publish a partial directory.
	cost := 64 + 3*len(g.pictures)
	for _, n := range g.notes {
		cost += 12 + len(n.advances)
	}
	if d.next+cost+128 >= 0x7fff {
		return fmt.Errorf("图纸 %s 的注释对象超出 SLDDRW 容量", sh.Name)
	}
	if d.Len()+len(g.points)*142+len(g.lines)*92+cost*160+65536 > partLimit {
		return fmt.Errorf("SLDDRW 图纸定义过大")
	}
	for j := range g.pictures {
		d.pictures++
		g.pictures[j].id = d.pictures
		if err := g.pictures[j].write(a); err != nil {
			return err
		}
	}
	base := 2
	if i > 0 {
		base += 1000 + 12*i
	}
	page := d.feature("moDrSheet", sh.Name, base, "@/sheet")
	if active {
		d.active, d.sketch = page, base+2
	}
	// A populated sheet sketch forces SOLIDWORKS to reset the sheet
	// scale to 1:1 on load. All plotted coordinates are already on paper.
	// For other scales put linework in the sheet format, whose geometry
	// always uses paper metres. Notes remain independent annotations.
	sheetGeometry := swSheetGeometry{notes: g.notes}
	formatGeometry := swSheetGeometry{pictures: g.pictures}
	linework := &sheetGeometry
	if sh.Scale != 1 {
		linework = &formatGeometry
	}
	linework.points, linework.lines = g.points, g.lines
	sketch, details := d.profile(&sheetGeometry, base+1, 2*i+1, false)
	suffix := strconv.Itoa(i + 1)
	format := d.feature("moDrTemplate", "图纸格式"+suffix, base+4, "@/format")
	fs, fd := d.profile(&formatGeometry, base+5, 2*i+2, true)
	bom := d.feature("moBomTemplate_c", "材料明细表定位点"+suffix, base+8, "@/anchor")
	w, h := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
	paper := func(style byte) {
		d.number(math.Max(1, sh.Scale))
		d.number(math.Max(1, 1/sh.Scale))
		d.WriteByte(12)
		d.WriteByte(style)
		d.number(h / 1000)
		d.number(w / 1000)
		d.WriteByte(1)
	}
	paper(0)
	d.u16(fs)
	d.Write(d.layout["@/formatList"])
	d.next++
	d.u16(fd)
	d.Write(d.layout["@/formatEnd"])
	d.u16(bom)
	d.Write(d.layout["@/paper"])
	paper(12)
	d.u16(sketch)
	d.Write(d.layout["@/style"])
	d.text("") // self-contained format
	d.u16(format)
	// The sheet camera and the initial active-view camera are independent.
	// Leave room for the task pane without changing the sheet scale.
	const zoom = .90
	camera := swDoubles((1-zoom)*w/2000, (1-zoom)*h/2000, 0, zoom)
	if active {
		d.camera = camera
	}
	d.Write(d.layout["@/camera"][:6])
	d.Write(camera)
	d.WriteByte(0)
	d.next++
	d.u16(details)
	d.Write(d.layout["@/sheetEnd"])
	return nil
}

func (d *swDrawing) finish(a *swArchive) error {
	if d.active == 0 {
		return fmt.Errorf("SLDDRW 缺少活动图纸")
	}
	d.Write(d.layout["@/settings"])
	view := bytes.Clone(d.layout["@/view"])
	// Settings allocate eleven table entries before moView_c.
	delta := d.next + 11 - 0x481
	for offsets := d.layout["@/offsets"]; len(offsets) > 0; offsets = offsets[2:] {
		swShiftRefs(view, delta, int(binary.LittleEndian.Uint16(offsets)))
	}
	binary.LittleEndian.PutUint16(view[2263:], uint16(d.active))
	swPut32(view, 2343, d.sketch)
	copy(view[2417:], d.camera)
	d.Write(view)
	return a.add("Contents/Definition", d.Bytes())
}
