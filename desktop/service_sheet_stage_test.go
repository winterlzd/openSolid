package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSheetStagePreviewGuard(t *testing.T) {
	s := newSolid()
	snap, err := s.OpenPath(filepath.Join("testdata", "mechanical", "tray.osd"))
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.SheetPattern()
	if err != nil {
		t.Fatal(err)
	}
	v := 50
	in := cad.SheetStageInput{FixedPanel: 2, Unfold: []int{1, 4}, Percent: &v}
	out, err := s.PreviewSheetStage(t.Context(), in, snap.DocID, snap.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Bodies) != 1 || len(out.Bodies[0].IndexedTriangles) == 0 || len(out.Bodies[0].Positions) != 0 || len(out.Bodies[0].EdgeGroups) != 0 || len(out.Stage.Bends) != 4 || out.Stage.Percent != 50 {
		t.Fatal("preview")
	}
	for i, b := range out.Stage.Bends {
		selected := i == 0 || i == 3
		if b.Selected != selected || math.Abs(b.Angle) != map[bool]float64{true: 45, false: 90}[selected] {
			t.Fatal(i, b)
		}
	}
	seen := map[string]bool{}
	for _, f := range out.Bodies[0].FaceGroups {
		if out.Stage.PanelFaces[f.TopoID] != 0 || out.Stage.BendFaces[f.TopoID] != 0 {
			seen[f.TopoID] = true
		}
	}
	if len(seen) != 14 {
		t.Fatalf("pick targets missing from tessellation: %v", seen)
	}
	out.Stage.Bends[0].Angle = 0
	_, mesh, err := s.sheetStage(t.Context(), in, exportTarget{id: snap.DocID, rev: snap.Revision})
	if err != nil {
		t.Fatal(err)
	}
	raw := buildBodyViewsFromMeshes([]*cad.Mesh{mesh})
	plain, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := json.Marshal(out.Bodies)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("tray preview body: %d to %d bytes", len(plain), len(compressed))
	if len(compressed) >= len(plain) || !reflect.DeepEqual(raw[0].Edges, out.Bodies[0].Edges) || !reflect.DeepEqual(raw[0].FaceGroups, out.Bodies[0].FaceGroups) {
		t.Fatal("compact geometry")
	}
	packed := out.Bodies[0].IndexedTriangles
	word := binary.LittleEndian
	count := 3 * raw[0].Triangles
	start := len(packed) - 4*count
	if start <= 0 || start%48 != 0 {
		t.Fatal("indexed buffer shape")
	}
	for i := 0; i < count; i++ {
		base := int(word.Uint32(packed[start+i*4:])) * 24
		if base+24 > start/2 {
			t.Fatal("vertex", i)
		}
		for j := 0; j < 3; j++ {
			b := base + 8*j
			if word.Uint64(packed[b:]) != math.Float64bits(raw[0].Positions[i*3+j]) || word.Uint64(packed[start/2+b:]) != math.Float64bits(raw[0].Normals[i*3+j]) {
				t.Fatal("position/normal order changed", i, j)
			}
		}
	}
	packed[0] ^= 0xff
	if _, err := s.PreviewSheetStage(t.Context(), in, snap.DocID, snap.Revision+1); err == nil {
		t.Fatal("revision")
	}
	if _, err := s.PreviewSheetStage(t.Context(), in, snap.DocID+"!", snap.Revision); err == nil {
		t.Fatal("wrong tab")
	}
	hidden, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.PreviewSheetStage(hidden, in, snap.DocID, snap.Revision); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel", err)
	}
	after, err := s.SheetPattern()
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("preview changed the blank", err)
	}
	if check := s.State(); check.Revision != snap.Revision || check.CanUndo || check.Bodies[0].Positions[0] != snap.Bodies[0].Positions[0] {
		t.Fatal("preview changed the part")
	}
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PreviewSheetStage(t.Context(), in, snap.DocID, snap.Revision); err == nil {
		t.Fatal("stale tab")
	}
}
