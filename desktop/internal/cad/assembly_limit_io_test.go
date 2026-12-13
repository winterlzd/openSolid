package cad

import (
	"bytes"
	"testing"
)

func TestLimitVersionPropagationAndRequiredZeroEndpoints(t *testing.T) {
	child := testSubAsm("joint", testLeafComp("a"), testLeafComp("b"))
	child.Mates = []*Mate{{ID: "stop", Kind: MateLimitDistance, Suppressed: true, RefA: pointRef("a", Vec3{}), RefB: pointRef("b", Vec3{})}}
	root := testSubAsm("machine", &AssemblyComponent{ID: "c", EmbeddedAssembly: child, Pose: IdentityPose()})
	body, err := root.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := UnmarshalAssembly(body)
	if err != nil || doc.Version != 5 || doc.Components[0].EmbeddedAssembly.Version != 5 {
		t.Fatalf("nested .osa version %v", err)
	}
	for _, change := range [][2]string{{`"version": 5`, `"version": 4`}, {`"min": 0`, `"min": null`}, {`"max": 0`, `"maxMissing": 0`}, {`"min": 0`, `"min": -1`}, {`"min": 0`, `"min": 2`}} {
		if _, err := UnmarshalAssembly(bytes.Replace(body, []byte(change[0]), []byte(change[1]), 1)); err == nil {
			t.Fatalf("accepted %v", change)
		}
	}
	drawing := testDrawingWithAssembly(root)
	file, err := drawing.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	d, err := UnmarshalDrawing(file)
	if err != nil || d.Version != 9 {
		t.Fatal("engineering drawing", err)
	}
	if _, err = UnmarshalDrawing(bytes.Replace(file, []byte(`"version": 9`), []byte(`"version": 8`), 1)); err == nil {
		t.Fatal("accepted old drawing")
	}
	child.Mates[0].Min = 1
	if _, err = drawing.Marshal(); err == nil {
		t.Fatal("saved invalid bounds")
	}
	child.Mates = nil
	body, err = root.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	doc, err = UnmarshalAssembly(body)
	if err != nil || doc.Version != 4 || doc.Components[0].EmbeddedAssembly.Version != 1 {
		t.Fatal("upgraded after deletion", err)
	}
}
