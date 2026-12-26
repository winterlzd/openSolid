package cad

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDrawingFinishAssociativityAndRecovery(t *testing.T) {
	doc := NewDrawingDoc("精磨板", "A3", "landscape")
	sh := doc.ActiveSheet()
	p := NewPresetPart("plate")
	v := &DrawingView{ID: "front", Kind: "model", SourceKind: "part", EmbeddedPart: p, Orientation: "front", Scale: 1, DisplayStyle: "hlr", Pos: V2(150, 150)}
	sh.Views = []*DrawingView{v}
	b := doc.Rebuild(sh.ID, nil)
	lo, allow := .8, .3
	f := &FinishSpec{Removal: "required", Value: 1.6, Lower: &lo, Parameter: "Ra", Precision: 1, Process: "精磨", Lay: "multi", AllAround: true, Allowance: &allow}
	pt, pos := V2(160, 150), V2(190, 180)
	applyControl(t, sh, b, ControlEdit{Action: "set", ViewID: v.ID, Anchor: &pt, Pos: &pos, Finish: f}, "finish")
	k := sh.Controls[0].Target
	for _, bad := range []ControlEdit{
		{Action: "set", ID: "finish", Label: "Z"},
		{Action: "set", ID: "finish", Label: "Z", Finish: f},
		{Action: "set", ID: "finish", Finish: f, Spec: &ControlSpec{Kind: "flatness", Value: .02, Precision: 2}},
		{Action: "set", ID: "finish", Finish: &FinishSpec{Parameter: "Ra", Removal: "required", Value: 1.64, Precision: 1}},
		{Action: "delete", ID: "finish", Finish: f},
		{Action: "move", ID: "finish", Pos: &pt},
	} {
		if _, _, err := sh.TrialControl(b, bad, ""); err == nil {
			t.Fatal("invalid trial accepted", bad)
		}
	}
	v.Pos, v.Scale = V2(170, 155), 1.5
	p.Sketches[0].Entities[4].Radius = 14
	b = doc.Rebuild(sh.ID, nil)
	cur := findControlView(t, b, "finish")
	if cur.Error != "" || cur.Item.Target != k || len(cur.Layout.Triangle) != 3 || !strings.Contains(cur.Caption, "0.8-1.6 µm") || !reflect.DeepEqual(cur.Item.Finish, f) {
		t.Fatal(cur.Item, cur.Error)
	}
	assertVec2Near(t, cur.Item.Anchor, V2(191, 155), .001, "hole resize")
	assertVec2Near(t, cur.Item.Pos, V2(221, 185), .001, "paper offset")
	raw, err := MarshalDrawing(doc)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := UnmarshalDrawing(raw)
	if err != nil || reopened.Version != finishDrawingVersion || !reflect.DeepEqual(reopened.ActiveSheet().Controls, sh.Controls) {
		t.Fatal("finish round trip", err)
	}
	reopened.Version = limitDrawingVersion
	forged, err := json.Marshal(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = UnmarshalDrawing(forged); err == nil {
		t.Fatal("accepted a finish in legacy version")
	}
	p.Sketches[0].Entities = p.Sketches[0].Entities[:4]
	b = doc.Rebuild(sh.ID, nil)
	broken := findControlView(t, b, "finish")
	if broken.Error == "" || broken.Item.Anchor != cur.Item.Anchor {
		t.Fatal("lost missing-link marker", broken.Item)
	}
	for _, ex := range exporters {
		var buf bytes.Buffer
		if err = ex.fn(&buf, doc, sh.ID, b); err == nil || buf.Len() != 0 {
			t.Fatal("detached export", ex.n, err, buf.Len())
		}
	}
	fix := V2(170, 200)
	applyControl(t, sh, b, ControlEdit{Action: "reattach", ID: "finish", Anchor: &fix}, "")
	if err = sh.CheckExport(b); err != nil || !reflect.DeepEqual(sh.Controls[0].Finish, f) || sh.Controls[0].Target == k {
		t.Fatal("reattach", err)
	}
	for _, ex := range exporters {
		var buf bytes.Buffer
		if err = ex.fn(&buf, doc, sh.ID, b); err != nil {
			t.Fatal(ex.n, err)
		}
		s := buf.String()
		label, allowance := "Ra 0.8-1.6", "0.3"
		if ex.n == "PDF" {
			s = pdfContentStream(t, buf.Bytes())
			label, allowance = pdfBMPText(label), pdfBMPText(allowance)
		}
		if !strings.Contains(s, label) || !strings.Contains(s, allowance) {
			t.Fatal("missing finish labels", ex.n)
		}
	}
	applyControl(t, sh, b, ControlEdit{Action: "delete", ID: "finish"}, "")
	raw, err = MarshalDrawing(doc)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := UnmarshalDrawing(raw)
	if err != nil || legacy.Version >= finishDrawingVersion {
		t.Fatal("unnecessary format bump", err)
	}
}
