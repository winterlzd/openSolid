package cad

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image/png"
	"math"
	"testing"
)

func makeMetricBox(t testing.TB, name, format string, size int) *ImportedBody {
	t.Helper()
	box := makeSolidOSM1ImportedBody(t, name, 20, 15, 5, bytes.Repeat([]byte{1}, size))
	data := append([]byte(nil), box.Archive[:52]...)
	data = append(data, "OAF1"...)
	faces := box.Archive[52:]
	for _, area := range []float64{300, 300, 100, 100, 75, 75} {
		data = append(data, faces[:60]...)
		data = binary.LittleEndian.AppendUint64(data, 0)
		data = binary.LittleEndian.AppendUint64(data, math.Float64bits(area))
		faces = faces[60:]
	}
	imp, err := NewImportedBody(name, format, append(data, faces...))
	if err != nil {
		t.Fatal(err)
	}
	return imp
}

func TestDrawingCheckpointSharesOnlyArchive(t *testing.T) {
	part := NewDocument()
	// Include OAF1 exact metrics: forStorage must see the archive header to
	// choose version 41 before the checkpoint separates the binary data.
	imp := makeMetricBox(t, "source.step", "step", 65536)
	part.Imported = imp
	doc := NewDrawingDoc("test", "A3", "landscape")
	vs := CreateStandard3Views(doc, doc.ActiveSheet(), "part", "", "", part, nil, true)
	before, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := doc.Checkpoint()
	if err != nil || cp == nil || len(cp.archives) != 1 || len(cp.JSON) >= len(part.Imported.Archive) {
		t.Fatal("checkpoint copied archive", err)
	}
	vs[0].Pos.X += 20
	part.Imported.Name = "changed"
	restored, err := cp.Restore()
	if err != nil {
		t.Fatal(err)
	}
	after, err := restored.Marshal()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("checkpoint changed document", err)
	}
	for _, v := range restored.ActiveSheet().Views {
		if &v.EmbeddedPart.Imported.Archive[0] != &part.Imported.Archive[0] {
			t.Fatal("archive was copied")
		}
	}
	if _, err := UnmarshalDrawing(after); err != nil {
		t.Fatal(err)
	}
	if _, err := UnmarshalDrawing([]byte(cp.JSON)); err == nil {
		t.Fatal("accepted internal checkpoint as standalone drawing")
	}
}

func TestDrawingProjectionReuse(t *testing.T) {
	part := NewPresetPart("block")
	source := staticWeldPartResolver{part, part.Rebuild()}
	doc := NewDrawingDoc("test", "A3", "landscape")
	vs := CreateStandard3Views(doc, doc.ActiveSheet(), "part", "p", "", part, nil, true)
	vs[2].DisplayStyle = "hlv"
	vs[2].Kind, vs[2].Orientation = "standard", "iso"
	views := 0
	old := doc.RebuildWithProgress("", source, nil, func(current, total int) {
		views++
		if current != views || total != 4 {
			t.Fatalf("view %d/%d", current, total)
		}
	})
	if views != 4 {
		t.Fatal("missing view progress")
	}
	before, _ := json.Marshal(old)
	front, top, iso := vs[0], vs[1], vs[3]
	delta := V2(9, -4)
	front.Pos = front.Pos.Add(delta)
	vs[2].Pos = vs[2].Pos.Add(delta)
	iso.Pos = iso.Pos.Add(delta)
	iso.ShowLabel = false
	next := doc.RebuildFrom("", source, old)
	if &next.Views[top.ID].VisibleLines[0] != &old.Views[top.ID].VisibleLines[0] {
		t.Fatal("unchanged view regenerated")
	}
	if after, _ := json.Marshal(old); !bytes.Equal(after, before) {
		t.Fatal("previous snapshot changed")
	}
	a, b := old.Views[front.ID], next.Views[front.ID]
	hidden := next.Views[vs[2].ID].HiddenLines
	if b.BoundsMin != a.BoundsMin.Add(delta) || len(hidden) == 0 || hidden[0].A != old.Views[vs[2].ID].HiddenLines[0].A.Add(delta) || b.SnapPoints[0] != a.SnapPoints[0].Add(delta) {
		t.Fatal("incomplete shift")
	}
	if len(b.controlEdges) == 0 || b.controlDepth == nil || b.controlDepth.offset != delta {
		t.Fatal("missing control index")
	}
	for k, e := range a.controlEdges {
		if b.controlEdges[k].a != e.a.Add(delta) {
			t.Fatal("control left behind")
		}
	}
	for k, e := range a.anchors {
		if b.anchors[k].pos != e.pos.Add(delta) {
			t.Fatal("dimension left behind")
		}
	}
	u, v := old.Views[iso.ID], next.Views[iso.ID]
	if v.Caption != "" || v.CaptionPos != nil || v.ShadedTris[0].A != u.ShadedTris[0].A.Add(delta) || v.ShadedPaths[0].Path == u.ShadedPaths[0].Path {
		t.Fatal("stale shading or caption")
	}
	front.Scale = 2
	top.DisplayStyle = "wireframe"
	iso.Orientation = "top"
	changed := doc.RebuildFrom("", source, next)
	full := doc.Rebuild("", source)
	for _, view := range []*DrawingView{front, top, iso} {
		x, _ := json.Marshal(changed.Views[view.ID])
		y, _ := json.Marshal(full.Views[view.ID])
		if !bytes.Equal(x, y) {
			t.Fatal("stale projection", view.ID)
		}
	}
	source.build = part.Rebuild()
	newBuild := doc.RebuildFrom("", source, changed)
	if &newBuild.Views[front.ID].VisibleLines[0] == &changed.Views[front.ID].VisibleLines[0] {
		t.Fatal("stale source build")
	}
}

func TestDrawingDensePreviewAndVectorExport(t *testing.T) {
	doc := NewDrawingDoc("test", "A3", "landscape")
	vs := CreateStandard3Views(doc, doc.ActiveSheet(), "part", "", "", NewPresetPart("block"), nil, true)
	build := doc.Rebuild("", nil)
	p := build.Views[vs[3].ID]
	p.BoundsMin, p.BoundsMax = V2(0, 0), V2(1, 1)
	p.ShadedPaths = nil
	p.ShadedTris = make([]ProjectedTri, 8193)
	for i := range p.ShadedTris {
		p.ShadedTris[i] = ProjectedTri{V2(0, 0), V2(1, 0), V2(0, 1), "#ff0000", 1}
	}
	p.ShadedTris[8192] = ProjectedTri{V2(0, 0), V2(.5, 0), V2(0, .5), "#0000ff", 1}
	p.prepareShading(build.SheetHeight)
	raw, err := base64.StdEncoding.DecodeString(p.ShadedPNG)
	if err != nil || len(p.ShadedPaths) != 0 {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, _, blue, _ := img.At(1, 30).RGBA()
	red, _, _, _ := img.At(20, 30).RGBA()
	_, _, _, alpha := img.At(30, 1).RGBA()
	if blue != 65535 || red != 65535 || alpha != 0 {
		t.Fatal("incorrect coordinates, depth order or transparency")
	}
	var svg bytes.Buffer
	if err := WriteDrawingSVG(&svg, doc, "", build); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(svg.Bytes(), []byte(`fill="#0000ff"`)) || bytes.Contains(svg.Bytes(), []byte("data:image")) {
		t.Fatal("lost vector shading")
	}
}
