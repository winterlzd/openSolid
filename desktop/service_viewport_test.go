package main

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Compare both transfer strategies on the same rebuilt geometry. The two
// feature meshes represent 100 separate OCCT solids, not 100 page requests.
func TestOCCTPagedRingArray(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	full, err := s.OpenPath(filepath.Join("testdata", "advanced", "ring-array.osd"))
	if err != nil {
		t.Fatal(err)
	}
	exact, err := s.InspectExact()
	if err != nil || exact.Model.Solids != 100 || exact.Model.Faces != 600 || math.Abs(exact.Model.Volume-722400*math.Pi) > 1e-4 {
		t.Fatal("ring array failed exact check", err, exact.Model)
	}
	if err = s.ConfigureViewport(s.viewportPolicy()); err != nil {
		t.Fatal(err)
	}
	manifest := s.State()
	if manifest.Dirty || manifest.Revision != full.Revision || manifest.BodyRev != full.BodyRev || len(manifest.Bodies) != len(full.Bodies) || len(full.Bodies) == 0 {
		t.Fatal("paging changed the document or lost a source")
	}
	wireSize := func(v any) int {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return len(data)
	}
	var triangles, pageBytes int
	for i, stub := range manifest.Bodies {
		want := full.Bodies[i]
		if stub.Deferred == nil || stub.ID != want.ID || len(stub.IndexedTriangles)+len(stub.Positions)+len(stub.Normals)+len(stub.Edges)+len(stub.FaceGroups)+len(stub.EdgeGroups) != 0 {
			t.Fatalf("invalid manifest entry %d", i)
		}
		page, err := s.ViewportPage(t.Context(), manifest.DocID, manifest.BodyRev, []ViewportRequest{{Index: stub.Deferred.Index, BodyID: stub.ID}})
		if err != nil || len(page) != 1 || page[0].Triangles != want.Triangles || !reflect.DeepEqual(page[0].FaceGroups, want.FaceGroups) || !reflect.DeepEqual(page[0].EdgeGroups, want.EdgeGroups) {
			t.Fatalf("source %d did not preserve picking topology: %v", i, err)
		}
		if len(page[0].IndexedTriangles) == 0 && (len(page[0].Positions) != 9*want.Triangles || len(page[0].Normals) != len(page[0].Positions)) {
			t.Fatalf("missing triangle data for source %d", i)
		}
		triangles += page[0].Triangles
		pageBytes += wireSize(page)
	}
	initial, all := wireSize(manifest), wireSize(full)
	t.Logf("%d sources, %d triangles, unpaged snapshot %d B, manifest %d B, pages %d B", len(full.Bodies), triangles, all, initial, pageBytes)
	if triangles < 32768 || initial >= all || pageBytes == 0 {
		t.Fatal("large model did not use deferred transfer")
	}
}

func TestPagedAssemblyRoundTripAndStalePage(t *testing.T) {
	s := newSolid()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	full, err := s.InsertComponent(InsertComponentInput{PresetKind: "block", Fixed: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureViewport(ViewportPolicy{Lightweight: true, MemoryMiB: 64, GPUMiB: 32}); err != nil {
		t.Fatal(err)
	}
	p := s.State()
	c := p.Assembly.Components[0]
	b := c.Bodies[0]
	if p.Revision != full.Revision || p.BodyRev != full.BodyRev || b.Deferred == nil || len(b.Positions)+len(b.FaceGroups)+len(b.Edges) > 0 || b.Deferred.Max.X <= b.Deferred.Min.X {
		t.Fatal(b)
	}
	req := []ViewportRequest{{c.ID, b.Deferred.Index, b.ID}}
	page, err := s.ViewportPage(t.Context(), p.DocID, p.BodyRev, req)
	want := full.Assembly.Components[0].Bodies[0]
	if err != nil || len(page) != 1 || !reflect.DeepEqual(page[0].Positions, want.Positions) || !reflect.DeepEqual(page[0].FaceGroups, want.FaceGroups) || !reflect.DeepEqual(page[0].EdgeGroups, want.EdgeGroups) {
		t.Fatal(err, page)
	}
	for _, bad := range [][]ViewportRequest{nil, {{"wrong", 0, b.ID}}, {{c.ID, -1, b.ID}}, {{c.ID, 0, "wrong"}}, make([]ViewportRequest, 17)} {
		if _, err = s.ViewportPage(t.Context(), p.DocID, p.BodyRev, bad); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err = s.InsertComponent(InsertComponentInput{PresetKind: "plate", Fixed: true, HasPos: true, Pos: cad.V3(100, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ViewportPage(t.Context(), p.DocID, p.BodyRev, req); err == nil {
		t.Fatal("stale page")
	}
}

func TestPagedPartBudgetAndLoad(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 10)
	if err := s.ConfigureViewport(ViewportPolicy{MemoryMiB: 64, GPUMiB: 32}); err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	base := tab.partBuild.BodyTess[0]
	for i := 1; i < 64; i++ {
		tab.partBuild.BodyTess = append(tab.partBuild.BodyTess, base)
	}
	state := s.State()
	if len(state.Bodies) != 64 || state.Bodies[12].Deferred.Index != 12 {
		t.Fatal(len(state.Bodies))
	}
	req := []ViewportRequest{{Index: 12, BodyID: base.BodyID}}
	page, err := s.ViewportPage(t.Context(), state.DocID, state.BodyRev, req)
	if err != nil || !reflect.DeepEqual(page[0].Normals, base.Normals) || !s.StateFor(state.BodyRev).BodiesOmitted {
		t.Fatal(err)
	}
	if _, err = s.ViewportPage(t.Context(), "other", state.BodyRev, req); err == nil {
		t.Fatal("wrong tab")
	}
	if s.pageGeometry(displaySize{MemoryBytes: 64 << 20, GPUBytes: 32 << 20}, false) || !s.pageGeometry(displaySize{MemoryBytes: 65 << 20}, false) || !s.pageGeometry(displaySize{GPUBytes: 33 << 20}, false) {
		t.Fatal("budget")
	}
}

func TestPagedSharedAssemblyAndHiddenOwners(t *testing.T) {
	s := newSolid()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureViewport(ViewportPolicy{true, 64, 32}); err != nil {
		t.Fatal(err)
	}
	snap, err := s.InsertComponent(InsertComponentInput{PresetKind: "block", Fixed: true})
	if err != nil {
		t.Fatal(err)
	}
	id := snap.Assembly.Components[0].ID
	snap, err = s.AddComponentPattern(cad.ComponentPattern{Kind: "linear", SourceIDs: []string{id}, Dir1: cad.V3(1, 0, 0), Spacing1: 100, Count1: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Assembly.Components) != 10 || assemblySize(s.ws.activeTab().asmBuild.Components).Sources != 1 {
		t.Fatal("expected one source for ten instances")
	}
	for _, c := range snap.Assembly.Components[1:] {
		if c.GeometryOf != id || len(c.Bodies) != 0 {
			t.Fatal(c.ID, c.GeometryOf)
		}
	}
	b := snap.Assembly.Components[0].Bodies[0]
	req := []ViewportRequest{{id, b.Deferred.Index, b.ID}}
	if p, err := s.ViewportPage(t.Context(), snap.DocID, snap.BodyRev, req); err != nil || len(p) != 1 || len(p[0].Positions) == 0 {
		t.Fatal(err)
	}
	hidden := s.SetVisible("component", id, false)
	if !hidden.Assembly.Components[0].Hidden || hidden.BodyRev == snap.BodyRev {
		t.Fatal("missing visibility revision")
	}
	if _, err := s.ViewportPage(t.Context(), snap.DocID, snap.BodyRev, req); err == nil {
		t.Fatal("accepted pre-hide page")
	}
}

func TestPagedArchivePackingCancellationAndBudget(t *testing.T) {
	s := newSolid()
	if err := s.ConfigureViewport(ViewportPolicy{false, 64, 32}); err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	tab.partDoc = cad.NewPresetPart("block")
	tab.partBuild = tab.partDoc.Rebuild()
	tab.partBuild.Kernel = cad.KernelStatus{Source: "archive"}
	m := tab.partBuild.BodyTess[0]
	for m.Triangles < 32768 {
		m.Positions = append(m.Positions, m.Positions...)
		m.Normals = append(m.Normals, m.Normals...)
		m.Triangles *= 2
	}
	state := s.State()
	if state.Bodies[0].Deferred == nil || len(state.Bodies[0].IndexedTriangles) != 0 {
		t.Fatal("archive packed before request")
	}
	req := []ViewportRequest{{Index: 0, BodyID: m.BodyID}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.ViewportPage(ctx, state.DocID, state.BodyRev, req); err != context.Canceled || s.lastPacked.data != nil {
		t.Fatal(err)
	}
	first, err := s.ViewportPage(t.Context(), state.DocID, state.BodyRev, req)
	if err != nil || len(first[0].IndexedTriangles) == 0 || len(first[0].Positions) != 0 || len(first[0].FaceGroups) != len(m.FaceGroups) {
		t.Fatal("archive transfer", err)
	}
	second, err := s.ViewportPage(t.Context(), state.DocID, state.BodyRev, req)
	if err != nil || &second[0].IndexedTriangles[0] != &first[0].IndexedTriangles[0] {
		t.Fatal("no bounded buffer reuse", err)
	}
	oversize := *m
	oversize.Positions = make([]float64, 9*180000)
	tab.partBuild.BodyTess[0] = &oversize
	tab.bodyRev++
	if _, err = s.ViewportPage(t.Context(), state.DocID, tab.bodyRev, req); err == nil {
		t.Fatal("accepted oversized single body")
	}
}
