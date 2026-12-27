package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

func TestMCPLowTierAliasesUnknownFieldsAndJITGuidance(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// 1. Synonym aliases: pos->center, dia->diameter, length->depth, z_height unknown warning
	res := c.mustTool("create_primitive", map[string]any{
		"kind":     "cylinder",
		"plane":    "top",
		"pos":      []float64{10, -5},
		"dia":      40,
		"length":   20,
		"z_height": 99, // unknown field -> should warn with suggestion
	})
	wantVol := math.Pi * 20 * 20 * 20
	if vol := num(res, "volume"); math.Abs(vol-wantVol)/wantVol > 0.03 {
		t.Fatalf("alias cylinder volume=%.2f, want ~%.2f", vol, wantVol)
	}
	warns := stringSlice(res["warnings"])
	if !containsSubstr(warns, `unknown field "z_height"`) || !containsSubstr(warns, `did you mean`) {
		t.Fatalf("expected unknown field suggestion for z_height, got warnings=%v", warns)
	}

	// 2. Synonym aliases on feature: filletRadius -> radius, edge_filter -> edgeFilter
	filletRes := c.mustTool("create_feature", map[string]any{
		"kind":         "fillet",
		"filletRadius": 2,
		"edge_filter":  "top",
	})
	if num(filletRes, "deltaVolume") >= 0 {
		t.Fatalf("expected fillet to reduce volume, got deltaVolume=%v", filletRes["deltaVolume"])
	}

	// 3. JIT minimal example injection on validation failure & candidate edge hints
	_, isErr, errText := c.callTool("create_primitive", map[string]any{
		"kind":  "box",
		"width": 50, // missing height and depth
	})
	if !isErr || !strings.Contains(errText, "Example:") || !strings.Contains(errText, `"kind":"box"`) {
		t.Fatalf("expected JIT Example on box error, got isErr=%v text=%s", isErr, errText)
	}

	_, isErr, edgeErrText := c.callTool("create_feature", map[string]any{
		"kind":       "fillet",
		"radius":     1,
		"edgeFilter": "nonexistent_filter",
	})
	if !isErr || !strings.Contains(edgeErrText, "Valid edgeFilter:") || !strings.Contains(edgeErrText, "Sample edgeTopoIds:") || !strings.Contains(edgeErrText, "Example:") {
		t.Fatalf("expected candidate edge hints & Example on edge failure, got: %s", edgeErrText)
	}

	// 4. On-demand schema via inspect(what="schema") and resource template opensolid://schema/{kind}
	holeSchema := c.mustTool("inspect", map[string]any{"what": "schema", "kind": "hole"})
	if str(holeSchema, "kind") != "hole" || !strings.Contains(str(holeSchema, "example"), `"boltCircle"`) {
		t.Fatalf("unexpected inspect schema for hole: %+v", holeSchema)
	}
	idxSchema := c.mustTool("inspect", map[string]any{"what": "schema"})
	if _, ok := idxSchema["primitives"]; !ok {
		t.Fatalf("expected schema index primitives list, got: %+v", idxSchema)
	}

	readBox := c.rpc("resources/read", map[string]any{"uri": "opensolid://schema/box"})
	if readBox.Error != nil {
		t.Fatalf("resources/read opensolid://schema/box error: %+v", readBox.Error)
	}
	var resRead mcp.ReadResourceResult
	if err := json.Unmarshal(readBox.Result, &resRead); err != nil || len(resRead.Contents) == 0 || !strings.Contains(resRead.Contents[0].Text, `"cornerRadius"`) {
		t.Fatalf("expected opensolid://schema/box content with cornerRadius, got %s", string(readBox.Result))
	}
	readMissing := c.rpc("resources/read", map[string]any{"uri": "opensolid://schema/does_not_exist"})
	if readMissing.Error == nil || readMissing.Error.Code != mcp.ErrCodeResourceNotFound {
		t.Fatalf("expected resource not found for unknown schema kind, got %+v", readMissing.Error)
	}
}

func TestMCPLowTierGeometricGuardAndStrictMode(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// Base plate 100 x 60 x 12 -> size = [100, 12, 60], deltaVolume = 72000
	base := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 100, "height": 60, "depth": 12,
	})
	if math.Abs(num(base, "deltaVolume")-72000) > 1 {
		t.Fatalf("expected deltaVolume=72000, got %v", base["deltaVolume"])
	}
	sz := floatSlice(base["size"])
	if len(sz) != 3 || math.Abs(sz[0]-100) > 0.1 || math.Abs(sz[1]-12) > 0.1 || math.Abs(sz[2]-60) > 0.1 {
		t.Fatalf("expected size=[100,12,60], got %v", sz)
	}

	// 1. Cut that completely misses the solid -> deltaVolume==0 + empty-cut warning
	missCut := c.mustTool("create_primitive", map[string]any{
		"kind": "cylinder", "op": "cut", "plane": "top", "offset": 50, "radius": 10, "depth": 10,
	})
	if num(missCut, "deltaVolume") != 0 {
		t.Fatalf("expected deltaVolume=0 on missed cut, got %v", missCut["deltaVolume"])
	}
	if !containsSubstr(stringSlice(missCut["warnings"]), "cut removed 0 volume") {
		t.Fatalf("expected empty-cut warning, got %v", missCut["warnings"])
	}

	// 2. Same missed cut with strict:true -> rolls back and returns error with bounds
	revBeforeStrict := num(missCut, "revision")
	_, isErr, strictText := c.callTool("create_primitive", map[string]any{
		"kind": "cylinder", "op": "cut", "plane": "top", "offset": 50, "radius": 10, "depth": 10, "strict": true,
	})
	if !isErr || !strings.Contains(strictText, "cut removed 0 volume") || !strings.Contains(strictText, "Current bounds:") {
		t.Fatalf("expected strict empty-cut error with bounds, got isErr=%v text=%s", isErr, strictText)
	}
	afterStrict := c.mustTool("inspect", map[string]any{"what": "summary"})
	if num(afterStrict, "revision") != revBeforeStrict {
		t.Fatalf("strict failure should have rolled back revision %v, got %v", revBeforeStrict, afterStrict["revision"])
	}

	// 3. Detached boss with merge:true -> bodyCount 1->2 warning
	detached := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "offset": 50, "width": 20, "height": 20, "depth": 10, "merge": true,
	})
	if !containsSubstr(stringSlice(detached["warnings"]), "merge=true but bodyCount increased (1->2)") {
		t.Fatalf("expected detached merge warning, got %v", detached["warnings"])
	}

	// 4. Detached boss with strict:true -> rolls back cleanly
	_, isErr, detStrictErr := c.callTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "offset": 90, "width": 10, "height": 10, "depth": 10, "merge": true, "strict": true,
	})
	if !isErr || !strings.Contains(detStrictErr, "bodyCount increased") {
		t.Fatalf("expected strict detached-body error, got isErr=%v text=%s", isErr, detStrictErr)
	}

	// 5. build_part partial-failure diagnostics report succeededOps, boundsBeforeFailure, and example
	failBatch, isErr, failRaw := c.callTool("build_part", map[string]any{
		"newPart":         true,
		"rollbackOnError": true,
		"ops": []map[string]any{
			{"type": "primitive", "params": map[string]any{"kind": "box", "plane": "top", "width": 40, "height": 40, "depth": 10}},
			{"type": "primitive", "params": map[string]any{"kind": "cylinder", "attach": "top", "radius": 10, "depth": 15}},
			{"type": "feature", "params": map[string]any{"kind": "fillet", "radius": 2, "edgeFilter": "invalid_edge"}},
		},
	})
	if !isErr {
		t.Fatalf("expected build_part to fail on step 2")
	}
	detail, _ := failBatch["detail"].(map[string]any)
	if detail == nil || num(detail, "succeededOps") != 2 || detail["boundsBeforeFailure"] == nil || detail["example"] == nil {
		t.Fatalf("expected succeededOps=2, boundsBeforeFailure, and example in batch failure detail, got: %s", failRaw)
	}
}

func TestMCPLowTierSemanticAttachAndWorldCoordinates(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// 1. Semantic attach chain: base box -> attach:"top" cylinder boss -> attach:{"face":"top","featureId":"$last"} through hole -> attach:"front" cut pocket
	c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 100, "height": 80, "depth": 12,
	})
	boss := c.mustTool("create_primitive", map[string]any{
		"kind": "cylinder", "attach": "top", "radius": 20, "depth": 18, "merge": true,
	})
	if num(boss, "bodyCount") != 1 {
		t.Fatalf("attach:top boss should merge into 1 body, got bodyCount=%v warnings=%v", boss["bodyCount"], boss["warnings"])
	}
	sz := floatSlice(boss["size"])
	if len(sz) != 3 || math.Abs(sz[1]-30) > 0.2 {
		t.Fatalf("expected total height 12+18=30mm, got size=%v", sz)
	}

	holeRes := c.mustTool("create_feature", map[string]any{
		"kind":     "hole",
		"attach":   map[string]any{"face": "top", "featureId": "$last"},
		"diameter": 12,
		"through":  true,
	})
	if num(holeRes, "deltaVolume") >= -1000 {
		t.Fatalf("expected through hole on $last top face to remove substantial volume, got deltaVolume=%v", holeRes["deltaVolume"])
	}

	// Cut attached to "front" face must auto-flip inward and remove material!
	frontCut := c.mustTool("create_feature", map[string]any{
		"kind":    "extrude",
		"op":      "cut",
		"attach":  "front",
		"profile": map[string]any{"kind": "rect", "center": []float64{0, 6}, "width": 20, "height": 6},
		"depth":   10,
	})
	if num(frontCut, "deltaVolume") >= -100 {
		t.Fatalf("expected attach:front cut to flip inward and remove material, got deltaVolume=%v warnings=%v", frontCut["deltaVolume"], frontCut["warnings"])
	}
	chk := c.mustTool("inspect", map[string]any{"what": "check"})
	if wt, _ := chk["watertight"].(bool); !wt {
		t.Fatalf("semantic attach part not watertight: %+v", chk)
	}

	// 2. World-coordinate box via worldCenter + size3
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	wBox := c.mustTool("create_primitive", map[string]any{
		"kind":        "box",
		"worldCenter": []float64{10, 20, -5},
		"size3":       []float64{40, 20, 30},
	})
	if math.Abs(num(wBox, "volume")-24000) > 1 {
		t.Fatalf("worldCenter box volume=%v, want 24000", wBox["volume"])
	}
	bounds := wBox["bounds"].(map[string]any)
	mn, mx := floatSlice(bounds["min"]), floatSlice(bounds["max"])
	if math.Abs(mn[0]-(-10)) > 0.1 || math.Abs(mn[1]-10) > 0.1 || math.Abs(mn[2]-(-20)) > 0.1 ||
		math.Abs(mx[0]-30) > 0.1 || math.Abs(mx[1]-30) > 0.1 || math.Abs(mx[2]-10) > 0.1 {
		t.Fatalf("worldCenter box bounds mismatch: min=%v max=%v", mn, mx)
	}

	// 3. World-coordinate box via min + max
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	mmBox := c.mustTool("create_primitive", map[string]any{
		"kind": "box",
		"min":  []float64{0, 0, 0},
		"max":  []float64{50, 10, 30},
	})
	if math.Abs(num(mmBox, "volume")-15000) > 1 {
		t.Fatalf("min/max box volume=%v, want 15000", mmBox["volume"])
	}

	// 4. World-coordinate diagonal cylinder via from..to (3-4-5 triangle -> length 50)
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	diagCyl := c.mustTool("create_primitive", map[string]any{
		"kind":   "cylinder",
		"from":   []float64{0, 0, 0},
		"to":     []float64{30, 40, 0},
		"radius": 10,
	})
	wantDiagVol := math.Pi * 100 * 50
	if vol := num(diagCyl, "volume"); math.Abs(vol-wantDiagVol)/wantDiagVol > 0.03 {
		t.Fatalf("from..to diagonal cylinder volume=%.2f, want ~%.2f", vol, wantDiagVol)
	}

	// 5. World-coordinate tube via from..to
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	wTube := c.mustTool("create_primitive", map[string]any{
		"kind":        "tube",
		"from":        []float64{0, 0, 0},
		"to":          []float64{0, 40, 0},
		"outerRadius": 15,
		"wall":        3,
	})
	wantTubeVol := math.Pi * (15*15 - 12*12) * 40
	if vol := num(wTube, "volume"); math.Abs(vol-wantTubeVol)/wantTubeVol > 0.03 {
		t.Fatalf("from..to tube volume=%.2f, want ~%.2f", vol, wantTubeVol)
	}

	// 6. Error edge cases: min >= max and from == to
	_, isErr, _ := c.callTool("create_primitive", map[string]any{
		"kind": "box", "min": []float64{10, 0, 0}, "max": []float64{5, 10, 10},
	})
	if !isErr {
		t.Fatalf("expected error for box min >= max")
	}
	_, isErr, _ = c.callTool("create_primitive", map[string]any{
		"kind": "cylinder", "from": []float64{1, 2, 3}, "to": []float64{1, 2, 3}, "radius": 5,
	})
	if !isErr {
		t.Fatalf("expected error for cylinder from == to")
	}
}

func TestMCPLowTierCompoundMacrosRoundedBoxBoltCircleAndRectGrid(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// 1. Rounded box via cornerRadius
	rbox := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 100, "height": 60, "depth": 12, "cornerRadius": 8,
	})
	wantRoundedVol := (100*60 - (4-math.Pi)*64) * 12
	if vol := num(rbox, "volume"); math.Abs(vol-wantRoundedVol)/wantRoundedVol > 0.02 {
		t.Fatalf("rounded box volume=%.2f, want ~%.2f", vol, wantRoundedVol)
	}

	// Reject cornerRadius >= min(w,h)/2
	_, isErr, _ := c.callTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 40, "height": 20, "depth": 10, "cornerRadius": 10,
	})
	if !isErr {
		t.Fatalf("expected error when cornerRadius == min(w,h)/2")
	}

	// 2. Bolt-circle 6-hole pattern on rounded box top face
	bcRes := c.mustTool("create_feature", map[string]any{
		"kind":       "hole",
		"attach":     "top",
		"diameter":   6,
		"through":    true,
		"boltCircle": map[string]any{"diameter": 40, "count": 6, "startAngleDeg": 30},
	})
	want6Holes := 6 * math.Pi * 3 * 3 * 12
	removed := -num(bcRes, "deltaVolume")
	if math.Abs(removed-want6Holes)/want6Holes > 0.05 {
		t.Fatalf("boltCircle 6 holes removed=%.2f, want ~%.2f", removed, want6Holes)
	}

	// 3. Rectangular grid 2x2 holes on fresh plate
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 120, "height": 80, "depth": 10,
	})
	rgRes := c.mustTool("create_feature", map[string]any{
		"kind":     "hole",
		"attach":   "top",
		"diameter": 8,
		"through":  true,
		"rectGrid": map[string]any{"dx": 80, "dy": 50, "nx": 2, "ny": 2},
	})
	want4Holes := 4 * math.Pi * 4 * 4 * 10
	removed4 := -num(rgRes, "deltaVolume")
	if math.Abs(removed4-want4Holes)/want4Holes > 0.05 {
		t.Fatalf("rectGrid 4 holes removed=%.2f, want ~%.2f", removed4, want4Holes)
	}
	chk := c.mustTool("inspect", map[string]any{"what": "check"})
	if wt, _ := chk["watertight"].(bool); !wt {
		t.Fatalf("rectGrid plate not watertight: %+v", chk)
	}
}

func TestMCPLowTierToolProfilesPromptAndSnapshotTriad(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()

	postProfile := func(path, sid, method string, params any) (string, []byte) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		req, _ := http.NewRequest(http.MethodPost, "http://"+srv.Addr()+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if sid != "" {
			req.Header.Set("Mcp-Session-Id", sid)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post %s %s: %v", path, method, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.Header.Get("Mcp-Session-Id"), raw
	}

	// 1. ?profile=part hides assembly & drawing, enriches core modeling schemas, and stays <= 10240B
	sid, _ := postProfile("/mcp?profile=part", "", "initialize", map[string]any{"protocolVersion": mcp.LatestProtocolVersion})
	_, listRaw := postProfile("/mcp", sid, "tools/list", map[string]any{})
	var rpcOut struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(listRaw, &rpcOut); err != nil {
		t.Fatalf("unmarshal part profile tools/list: %v", err)
	}
	t.Logf("?profile=part tools/list size: %d bytes (~%d tokens)", len(rpcOut.Result), len(rpcOut.Result)/4)
	if len(rpcOut.Result) > 10*1024 {
		t.Fatalf("?profile=part tools/list exceeded 10KB budget: %d bytes", len(rpcOut.Result))
	}
	var tl struct {
		Tools []mcp.Tool `json:"tools"`
	}
	_ = json.Unmarshal(rpcOut.Result, &tl)
	if len(tl.Tools) != 9 {
		t.Fatalf("expected 9 tools in ?profile=part, got %d", len(tl.Tools))
	}
	for _, tool := range tl.Tools {
		if tool.Name == "assembly" || tool.Name == "drawing" {
			t.Fatalf("unexpected %s tool in ?profile=part", tool.Name)
		}
		if tool.Name == "create_primitive" {
			props := tool.InputSchema["properties"].(map[string]any)
			for _, key := range []string{"attach", "worldCenter", "size3", "from", "to", "cornerRadius", "strict"} {
				if _, ok := props[key]; !ok {
					t.Fatalf("expected enriched property %q on create_primitive in ?profile=part", key)
				}
			}
		}
	}

	// 2. ?profile=part_lite returns 6 core tools
	_, liteRaw := postProfile("/mcp?profile=part_lite", "", "tools/list", map[string]any{})
	var liteOut struct {
		Result struct {
			Tools []mcp.Tool `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal(liteRaw, &liteOut)
	if len(liteOut.Result.Tools) != 6 {
		t.Fatalf("expected 6 tools in ?profile=part_lite, got %d", len(liteOut.Result.Tools))
	}

	// 3. model_part prompt includes few-shot JSON example with attach, cornerRadius, boltCircle
	c := newMCPTestClient(t, srv.Addr())
	promptRes := c.rpc("prompts/get", map[string]any{"name": "model_part"})
	if promptRes.Error != nil {
		t.Fatalf("prompts/get model_part error: %+v", promptRes.Error)
	}
	pText := string(promptRes.Result)
	for _, needle := range []string{"cornerRadius", "boltCircle", `attach`} {
		if !strings.Contains(pText, needle) {
			t.Fatalf("expected %q in model_part prompt, got: %s", needle, pText)
		}
	}

	// 4. Software snapshot overlays RGB XYZ axis triad + bounding dimensions text
	c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 100, "height": 80, "depth": 36,
	})
	for _, view := range []string{"iso", "multi"} {
		snapRPC := c.rpc("tools/call", map[string]any{
			"name": "inspect",
			"arguments": map[string]any{
				"what": "snapshot", "view": view, "format": "png",
				"width": 640, "height": 480, "source": "software",
			},
		})
		if snapRPC.Error != nil {
			t.Fatalf("snapshot %s rpc error: %+v", view, snapRPC.Error)
		}
		var tr mcp.ToolResult
		_ = json.Unmarshal(snapRPC.Result, &tr)
		if len(tr.Content) == 0 || tr.Content[0].Type != "image" {
			t.Fatalf("expected image content block for %s snapshot", view)
		}
		rawPNG, err := base64.StdEncoding.DecodeString(tr.Content[0].Data)
		if err != nil {
			t.Fatalf("decode base64 %s snapshot: %v", view, err)
		}
		img, err := png.Decode(bytes.NewReader(rawPNG))
		if err != nil {
			t.Fatalf("decode png %s snapshot: %v", view, err)
		}
		// Check bottom-left corner of first pane (ISO) for Red (+X), Green (+Y), Blue (+Z) triad pixels.
		paneH := img.Bounds().Dy()
		if view == "multi" {
			paneH /= 2
		}
		hasRed, hasGreen, hasBlue := false, false, false
		for y := paneH - 60; y < paneH; y++ {
			for x := 0; x < 70; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				rr, gg, bb := r>>8, g>>8, b>>8
				if rr > 180 && gg < 90 && bb < 90 {
					hasRed = true
				}
				if gg > 120 && rr < 80 && bb < 100 {
					hasGreen = true
				}
				if bb > 180 && rr < 90 && gg < 140 {
					hasBlue = true
				}
			}
		}
		if !hasRed || !hasGreen || !hasBlue {
			t.Fatalf("snapshot view=%s missing RGB triad pixels (R=%v G=%v B=%v)", view, hasRed, hasGreen, hasBlue)
		}
		// Check top-right bounding dimension label pixels are drawn.
		paneW := img.Bounds().Dx()
		if view == "multi" {
			paneW /= 2
		}
		darkLabelPixels := 0
		for y := 4; y < 24; y++ {
			for x := max(0, paneW-130); x < paneW; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if (r>>8) < 90 && (g>>8) < 90 && (b>>8) < 100 {
					darkLabelPixels++
				}
			}
		}
		if darkLabelPixels < 15 {
			t.Fatalf("snapshot view=%s missing top-right bounding dimension label pixels (count=%d)", view, darkLabelPixels)
		}
	}

	// Verify right view preserves perpendicular +X red dot on top of green/blue axes.
	rightSnap := c.rpc("tools/call", map[string]any{
		"name": "inspect",
		"arguments": map[string]any{
			"what": "snapshot", "view": "right", "format": "png",
			"width": 320, "height": 240, "source": "software",
		},
	})
	var rightTR mcp.ToolResult
	_ = json.Unmarshal(rightSnap.Result, &rightTR)
	rightRaw, _ := base64.StdEncoding.DecodeString(rightTR.Content[0].Data)
	rightImg, err := png.Decode(bytes.NewReader(rightRaw))
	if err != nil {
		t.Fatalf("decode right snapshot: %v", err)
	}
	hasRed, hasGreen, hasBlue := false, false, false
	for y := 180; y < 240; y++ {
		for x := 0; x < 70; x++ {
			r, g, b, _ := rightImg.At(x, y).RGBA()
			rr, gg, bb := r>>8, g>>8, b>>8
			if rr > 180 && gg < 90 && bb < 90 {
				hasRed = true
			}
			if gg > 120 && rr < 80 && bb < 100 {
				hasGreen = true
			}
			if bb > 180 && rr < 90 && gg < 140 {
				hasBlue = true
			}
		}
	}
	if !hasRed || !hasGreen || !hasBlue {
		t.Fatalf("right view snapshot lost perpendicular +X red dot or in-plane Y/Z axes (R=%v G=%v B=%v)", hasRed, hasGreen, hasBlue)
	}
	t.Run("text client can replay inspection suggestions without an image", func(t *testing.T) {
		type obj = map[string]any
		textID, initRaw := postProfile("/mcp?profile=text", "", "initialize", obj{"protocolVersion": mcp.LatestProtocolVersion})
		var initReply struct{ Result mcp.InitializeResult }
		if err := json.Unmarshal(initRaw, &initReply); err != nil || len(initRaw) > 1200 || !strings.Contains(initReply.Result.Instructions, "nextInspect") || strings.Contains(initReply.Result.Instructions, "snapshot") {
			t.Fatalf("text profile initialization %d bytes: %s, %v", len(initRaw), initRaw, err)
		}
		t.Logf("text profile initialize %d bytes", len(initRaw))
		textClient := &mcpTestClient{t: t, baseURL: "http://" + srv.Addr(), sessionID: textID, nextID: 2}
		textClient.notify("notifications/initialized", obj{})
		result := textClient.rpc("tools/list", obj{}).Result
		var tools struct {
			Tools []mcp.Tool `json:"tools"`
		}
		if err := json.Unmarshal(result, &tools); err != nil || len(tools.Tools) != 7 || len(result) > 6500 {
			t.Fatalf("text profile tool count=%d size=%d error=%v", len(tools.Tools), len(result), err)
		}
		t.Logf("text profile tools/list %d bytes", len(result))
		if strings.Contains(string(result), "thumbnail") {
			t.Fatal("image action in text-only schema")
		}
		if _, bad, _ := textClient.callTool("workspace", obj{"action": "thumbnail", "docId": "missing", "ifRevision": 1}); !bad {
			t.Fatal("text session requested an image")
		}
		for _, tool := range tools.Tools {
			switch tool.Name {
			case "create_primitive", "sketch", "build_part":
				props := tool.InputSchema["properties"].(obj)
				if props["docId"] == nil || props["ifRevision"] == nil {
					t.Fatal("missing trial guards", tool.Name)
				}
			}
			if tool.Name == "inspect" {
				if strings.Contains(string(result), `"snapshot"`) {
					t.Fatal("text profile offered an image")
				}
				props := tool.InputSchema["properties"].(obj)
				for _, key := range []string{"what", "view", "offset", "probes", "layers", "at", "mapWidth", "ifRevision", "docId", "start", "featureId", "sketchId", "planarOnly"} {
					if props[key] == nil {
						t.Fatal(key)
					}
				}
			}
		}
		textClient.mustTool("workspace", obj{"action": "new", "docKind": "part"})
		buildPlateInActivePart(t, svc, 12)
		unchangedSketch(t, svc, func() {
			summary := textClient.mustTool("inspect", obj{"what": "summary"})
			if summary["bodyCount"] != 1.0 || summary["features"] != nil || summary["sketches"] != nil {
				t.Fatal("text client should get counts first", summary)
			}
			next := summary["nextInspect"].([]any)
			if len(next) != 3 {
				t.Fatal(next)
			}
			for _, call := range next {
				res := textClient.mustTool("inspect", call.(obj))
				if res["docId"] != summary["docId"] || res["revision"] != summary["revision"] {
					t.Fatal("unguarded summary follow-up", res)
				}
				if sketches, ok := res["sketches"].([]any); ok && sketches[0].(obj)["entities"] != nil {
					t.Fatal("sketch list should not expand entities", res)
				}
			}
			base := textClient.mustTool("inspect", obj{"what": "views", "bodyIndex": 0})
			calls, ok := base["nextInspect"].([]any)
			if !ok || len(calls) != 2 {
				t.Fatal(base)
			}
			for _, raw := range calls {
				args := raw.(obj)
				if args["ifRevision"] != base["revision"] || args["docId"] != base["docId"] || args["bodyIndex"] != 0.0 {
					t.Fatal(args)
				}
				res := textClient.mustTool("inspect", args)
				view := res["views"].([]any)[0].(obj)
				if res["nextInspect"] != nil || view["map"] != nil {
					t.Fatal("expanding follow-up", res)
				}
				switch args["what"] {
				case "views":
					if view["view"] != "front" || view["probes"].([]any)[0].(obj)["totalThickness"] != 0.0 {
						t.Fatal(view)
					}
				case "section_view":
					// 80 mm plate, 20 mm cylindrical void, 12 mm thick. The
					// section is taken on tessellated geometry (sagitta at -X).
					const ideal = (80 - 20) * 12
					spans := view["rows"].([]any)[0].(obj)["materialU"].([]any)
					if view["view"] != "top" || view["loopCount"] != 2.0 ||
						math.Abs(num(view, "sectionArea")-ideal) > ideal*0.0005 ||
						len(spans) != 2 || math.Abs(spans[0].([]any)[1].(float64)+10) > 0.02 ||
						math.Abs(spans[1].([]any)[0].(float64)-10) > 0.02 {
						t.Fatal(view)
					}
				default:
					t.Fatal(args)
				}
			}
		})
		if next := c.mustTool("inspect", obj{"what": "views"})["nextInspect"]; next != nil {
			t.Fatal("profile leaked to other sessions")
		}
	})

}

func TestMCPLowTierReviewRegressions(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// 1. box.thickness maps to depth (not wall), while tube.thickness maps to wall
	plate := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 100, "height": 80, "thickness": 12,
	})
	if math.Abs(num(plate, "volume")-96000) > 1 {
		t.Fatalf("box with thickness=12 expected volume=96000, got %v", plate["volume"])
	}
	if len(stringSlice(plate["warnings"])) != 0 {
		t.Fatalf("box with thickness alias should produce 0 warnings, got %v", plate["warnings"])
	}

	// 2. hole with pos/center drills at [25, 10] instead of silently defaulting to [0, 0]
	h1 := c.mustTool("create_feature", map[string]any{
		"kind": "hole", "attach": "top", "pos": []float64{25, 10}, "diameter": 8, "through": true,
	})
	wantHoleVol := math.Pi * 4 * 4 * 12
	if removed := -num(h1, "deltaVolume"); math.Abs(removed-wantHoleVol)/wantHoleVol > 0.05 {
		t.Fatalf("hole at pos=[25,10] removed=%.2f, want ~%.2f", removed, wantHoleVol)
	}
	// Repeating exact same hole at [25, 10] must fail with "未切到实体" + Current bounds (proving h1 was at [25,10], not [0,0]).
	_, isDupErr, dupText := c.callTool("create_feature", map[string]any{
		"kind": "hole", "attach": "top", "points": [][]float64{{25, 10}}, "diameter": 8, "through": true,
	})
	if !isDupErr || !strings.Contains(dupText, "Current bounds:") {
		t.Fatalf("duplicate hole at [25,10] should fail with Current bounds hint, got isErr=%v text=%s", isDupErr, dupText)
	}
	// Hole at [0,0] must still remove full volume.
	hOrigin := c.mustTool("create_feature", map[string]any{
		"kind": "hole", "attach": "top", "points": [][]float64{{0, 0}}, "diameter": 8, "through": true,
	})
	if removed := -num(hOrigin, "deltaVolume"); math.Abs(removed-wantHoleVol)/wantHoleVol > 0.05 {
		t.Fatalf("origin hole removed=%.2f, want ~%.2f", removed, wantHoleVol)
	}

	// 3. create_feature(kind="extrude") migrates top-level pos -> profile.center
	extCut := c.mustTool("create_feature", map[string]any{
		"kind":    "extrude",
		"op":      "cut",
		"attach":  "top",
		"pos":     []float64{-25, 0},
		"profile": map[string]any{"kind": "circle", "r": 5},
		"depth":   12,
	})
	wantExtCut := math.Pi * 25 * 12
	if removed := -num(extCut, "deltaVolume"); math.Abs(removed-wantExtCut)/wantExtCut > 0.05 {
		t.Fatalf("extrude cut with top-level pos removed=%.2f, want ~%.2f", removed, wantExtCut)
	}

	// 4. Nested aliases & unknown fields in attach, boltCircle, rectGrid, and front-face boltCircle
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "width": 100, "height": 80, "depth": 30,
	})
	bcFront := c.mustTool("create_feature", map[string]any{
		"kind":       "hole",
		"attach":     map[string]any{"face": "front", "feature_id": "$last"},
		"diameter":   6,
		"through":    true,
		"boltCircle": map[string]any{"pos": []float64{0, 15}, "dia": 20, "n": 4, "start_angle": 45, "bogusOpt": 1},
	})
	want4FrontHoles := 4 * math.Pi * 3 * 3 * 80
	if removed := -num(bcFront, "deltaVolume"); math.Abs(removed-want4FrontHoles)/want4FrontHoles > 0.06 {
		t.Fatalf("front-face boltCircle with nested aliases removed=%.2f, want ~%.2f", removed, want4FrontHoles)
	}
	if !containsSubstr(stringSlice(bcFront["warnings"]), `boltCircle.unknown field "bogusOpt"`) {
		t.Fatalf("expected nested boltCircle unknown field warning, got %v", bcFront["warnings"])
	}

	// 5. build_part with sketch(action="begin", attach="top") mounts on Y=30 (not Y=0)
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	batchRes := c.mustTool("build_part", map[string]any{
		"ops": []map[string]any{
			{"type": "primitive", "params": map[string]any{"kind": "box", "plane": "top", "width": 60, "height": 60, "depth": 12}},
			{"type": "sketch", "params": map[string]any{"action": "begin", "attach": "top"}},
			{"type": "sketch", "params": map[string]any{"action": "add_entities", "entities": []map[string]any{{"kind": "circle", "center": []float64{0, 0}, "radius": 10}}}},
			{"type": "sketch", "params": map[string]any{"action": "finish"}},
			{"type": "feature", "params": map[string]any{"kind": "extrude", "op": "boss", "sketchId": "$last", "depth": 18, "merge": true}},
		},
	})
	batchSum := batchRes["summary"].(map[string]any)
	batchSz := floatSlice(batchSum["size"])
	if len(batchSz) != 3 || math.Abs(batchSz[1]-30) > 0.2 {
		t.Fatalf("build_part sketch attach=top should extrude from Y=12 to Y=30, got size=%v", batchSz)
	}

	// 6. World-coordinate edge cases: size3 alone, world cut + cornerRadius, partial min/from errors, attach override warning
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	szOnly := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "size3": []float64{40, 20, 30}, "cornerRadius": 4,
	})
	wantSzVol := (40*30 - (4-math.Pi)*16) * 20
	if vol := num(szOnly, "volume"); math.Abs(vol-wantSzVol)/wantSzVol > 0.03 {
		t.Fatalf("size3-only rounded box volume=%.2f, want ~%.2f", vol, wantSzVol)
	}
	wCut := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "op": "cut", "worldCenter": []float64{0, 0, 0}, "size3": []float64{10, 20, 10}, "attach": "top",
	})
	if removed := -num(wCut, "deltaVolume"); math.Abs(removed-2000) > 5 {
		t.Fatalf("worldCenter box cut removed=%.2f, want 2000", removed)
	}
	if !containsSubstr(stringSlice(wCut["warnings"]), "world-coordinate placement overrides attach") {
		t.Fatalf("expected override warning when combining worldCenter + attach, got %v", wCut["warnings"])
	}
	_, isErr, partialMinErr := c.callTool("create_primitive", map[string]any{
		"kind": "box", "min": []float64{0, 0, 0},
	})
	if !isErr || !strings.Contains(partialMinErr, "min and max") {
		t.Fatalf("expected clear error for min without max, got isErr=%v text=%s", isErr, partialMinErr)
	}
	_, isErr, partialFromErr := c.callTool("create_primitive", map[string]any{
		"kind": "cylinder", "from": []float64{0, 0, 0}, "radius": 5,
	})
	if !isErr || !strings.Contains(partialFromErr, "from and to") {
		t.Fatalf("expected clear error for from without to, got isErr=%v text=%s", isErr, partialFromErr)
	}

	// 7. Type-mismatch decode error preserves -32602 AND injects JIT Example
	badTypeRPC := c.rpc("tools/call", map[string]any{
		"name":      "create_primitive",
		"arguments": map[string]any{"kind": "box", "width": "not_a_number", "height": 20, "depth": 10},
	})
	if badTypeRPC.Error == nil || badTypeRPC.Error.Code != mcp.ErrCodeInvalidParams || !strings.Contains(badTypeRPC.Error.Message, "Example:") {
		t.Fatalf("expected -32602 with JIT Example on bad arg type, got %+v", badTypeRPC.Error)
	}

	// 8. ?profile=part schema validity: every array has items, every enum has type=string
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": map[string]any{}})
	req, _ := http.NewRequest(http.MethodPost, "http://"+srv.Addr()+"/mcp?profile=part", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post ?profile=part tools/list: %v", err)
	}
	defer resp.Body.Close()
	var partList struct {
		Result struct {
			Tools []mcp.Tool `json:"tools"`
		} `json:"result"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&partList)
	for _, tool := range partList.Result.Tools {
		if tool.Name != "create_primitive" && tool.Name != "create_feature" {
			continue
		}
		props, _ := tool.InputSchema["properties"].(map[string]any)
		for k, rawProp := range props {
			pm, _ := rawProp.(map[string]any)
			if pm["type"] == "array" && pm["items"] == nil {
				t.Fatalf("tool %s property %q has type=array without items", tool.Name, k)
			}
			if pm["enum"] != nil && pm["type"] != "string" {
				t.Fatalf("tool %s property %q has enum without type=string", tool.Name, k)
			}
		}
	}

	// 9. handleSketch wires sketchErr (JIT Example) and appendSketchWarns (unknown-field warnings) across post-update_dimension and 3D sketch actions
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	// Error outside active sketch on fillet / offset / finish_3d includes JIT Example
	for _, failArgs := range []map[string]any{
		{"action": "fillet", "radius": 2},
		{"action": "offset", "distance": 3},
		{"action": "finish_3d"},
	} {
		_, isErr, txt := c.callTool("sketch", failArgs)
		if !isErr || !strings.Contains(txt, "Example:") {
			t.Fatalf("sketch(%v) expected isErr with JIT Example, got isErr=%v text=%s", failArgs["action"], isErr, txt)
		}
	}
	// 2D sketch post-update_dimension actions preserve unknown-field warnings
	c.mustTool("sketch", map[string]any{"action": "begin", "plane": "top"})
	added2D := c.mustTool("sketch", map[string]any{
		"action": "add_entities",
		"entities": []map[string]any{
			{"kind": "line", "a": []float64{0, 0}, "b": []float64{30, 0}},
		},
	})
	eids := stringSlice(added2D["createdIds"])
	offRes := c.mustTool("sketch", map[string]any{
		"action":    "offset",
		"entityIds": eids,
		"distance":  5,
		"bogusOff":  1,
	})
	if !containsSubstr(stringSlice(offRes["warnings"]), `unknown field "bogusOff"`) {
		t.Fatalf("sketch(offset) dropped unknown-field warning, got warnings=%v", offRes["warnings"])
	}
	delRes := c.mustTool("sketch", map[string]any{
		"action":    "delete_entities",
		"entityIds": []string{},
		"bogusDel":  1,
	})
	if !containsSubstr(stringSlice(delRes["warnings"]), `unknown field "bogusDel"`) {
		t.Fatalf("sketch(delete_entities) dropped unknown-field warning, got warnings=%v", delRes["warnings"])
	}
	c.mustTool("sketch", map[string]any{"action": "finish"})

	// 3D sketch actions preserve unknown-field warnings on begin_3d, add_entities_3d, and finish_3d
	b3d := c.mustTool("sketch", map[string]any{"action": "begin_3d", "bogus3d": 1})
	if !containsSubstr(stringSlice(b3d["warnings"]), `unknown field "bogus3d"`) {
		t.Fatalf("sketch(begin_3d) dropped unknown-field warning, got warnings=%v", b3d["warnings"])
	}
	_, isBad3D, bad3DTxt := c.callTool("sketch", map[string]any{
		"action": "add_entities_3d",
		"entities3d": []map[string]any{
			{"kind": "invalid_kind", "pts": []map[string]float64{{"x": 0, "y": 0, "z": 0}, {"x": 10, "y": 0, "z": 0}}},
		},
	})
	if !isBad3D || !strings.Contains(bad3DTxt, "Example:") {
		t.Fatalf("sketch(add_entities_3d) invalid kind expected JIT Example, got isErr=%v text=%s", isBad3D, bad3DTxt)
	}
	e3d := c.mustTool("sketch", map[string]any{
		"action": "add_entities_3d",
		"entities3d": []map[string]any{
			{"kind": "3d_line", "pts": []map[string]float64{{"x": 0, "y": 0, "z": 0}, {"x": 10, "y": 0, "z": 0}}},
		},
		"bogusEnt3d": 1,
	})
	e3dSum, _ := e3d["summary"].(map[string]any)
	if !containsSubstr(stringSlice(e3dSum["warnings"]), `unknown field "bogusEnt3d"`) {
		t.Fatalf("sketch(add_entities_3d) dropped unknown-field warning, got summary=%v", e3dSum)
	}
	f3d := c.mustTool("sketch", map[string]any{"action": "finish_3d", "bogusFin3d": 1})
	if !containsSubstr(stringSlice(f3d["warnings"]), `unknown field "bogusFin3d"`) {
		t.Fatalf("sketch(finish_3d) dropped unknown-field warning, got warnings=%v", f3d["warnings"])
	}

	// 10. Unknown-field warnings survive on ERROR paths (primitive, feature, build_part, sketch, sketch check_profile, -32602)
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	_, isErr, primTypoErr := c.callTool("create_primitive", map[string]any{
		"kind": "box", "width": 50, "height": 30, "z_depth": 10,
	})
	if !isErr || !strings.Contains(primTypoErr, `unknown field "z_depth"`) || !strings.Contains(primTypoErr, "Example:") {
		t.Fatalf("create_primitive error dropped unknown-field warning, got isErr=%v text=%s", isErr, primTypoErr)
	}
	c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "top", "width": 40, "height": 40, "depth": 10})
	_, isErr, featTypoErr := c.callTool("create_feature", map[string]any{
		"kind": "fillet", "edgeFilter": "top", "raduis": 2,
	})
	if !isErr || !strings.Contains(featTypoErr, `unknown field "raduis"`) || !strings.Contains(featTypoErr, `"radius"`) {
		t.Fatalf("create_feature error dropped unknown-field warning, got isErr=%v text=%s", isErr, featTypoErr)
	}
	batchErrObj, isErr, batchTypoErr := c.callTool("build_part", map[string]any{
		"ops": []map[string]any{
			{"type": "primitive", "params": map[string]any{"kind": "box", "width": 40, "height": 30, "z_depth": 10}},
		},
	})
	batchMsg, _ := batchErrObj["message"].(string)
	batchDetail, _ := batchErrObj["detail"].(map[string]any)
	if !isErr || !strings.Contains(batchMsg, `unknown field "z_depth"`) || !containsSubstr(stringSlice(batchDetail["warnings"]), `unknown field "z_depth"`) {
		t.Fatalf("build_part error dropped unknown-field warning, got isErr=%v text=%s", isErr, batchTypoErr)
	}
	// sketch check_profile wires sketchErr + unknown-field warnings, and sketch errors include action-specific Example + typo warnings
	_, isErr, cpErr := c.callTool("sketch", map[string]any{
		"action": "check_profile", "sketchId": "missing_sk", "bogusCP": 1,
	})
	if !isErr || !strings.Contains(cpErr, "Example:") || !strings.Contains(cpErr, `unknown field "bogusCP"`) {
		t.Fatalf("sketch(check_profile) error expected Example + unknown field warning, got isErr=%v text=%s", isErr, cpErr)
	}
	_, isErr, filErr := c.callTool("sketch", map[string]any{
		"action": "fillet", "raduis": 4,
	})
	if !isErr || !strings.Contains(filErr, `"action":"fillet"`) || !strings.Contains(filErr, `unknown field "raduis"`) {
		t.Fatalf("sketch(fillet) error expected action-specific Example + typo warning, got isErr=%v text=%s", isErr, filErr)
	}
	badSketchRPC := c.rpc("tools/call", map[string]any{
		"name":      "sketch",
		"arguments": map[string]any{"action": "update_dimension", "dimId": "d1", "value": 20},
	})
	if badSketchRPC.Error == nil || badSketchRPC.Error.Code != mcp.ErrCodeInvalidParams || !strings.Contains(badSketchRPC.Error.Message, `unknown field "dimId"`) || !strings.Contains(badSketchRPC.Error.Message, `"action":"update_dimension"`) {
		t.Fatalf("sketch(update_dimension) -32602 expected unknown-field warning + action Example, got %+v", badSketchRPC.Error)
	}
	skBegin := c.mustTool("sketch", map[string]any{"action": "begin", "plane": "top"})
	skID, _ := skBegin["createdId"].(string)
	c.mustTool("sketch", map[string]any{"action": "add_entities", "entities": []map[string]any{{"kind": "rect", "width": 20, "height": 20}}})
	c.mustTool("sketch", map[string]any{"action": "finish"})
	cpOK := c.mustTool("sketch", map[string]any{"action": "check_profile", "sketchId": skID, "bogusCP": 1})
	if !containsSubstr(stringSlice(cpOK["warnings"]), `unknown field "bogusCP"`) {
		t.Fatalf("sketch(check_profile) success dropped unknown-field warning, got %v", cpOK)
	}
}

func stringSlice(v any) []string {
	arr, _ := v.([]any)
	out := make([]string, 0, len(arr))
	for _, x := range arr {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func floatSlice(v any) []float64 {
	arr, _ := v.([]any)
	out := make([]float64, 0, len(arr))
	for _, x := range arr {
		if f, ok := x.(float64); ok {
			out = append(out, f)
		}
	}
	return out
}

func containsSubstr(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestMCPTextWorkflowFromGuide(t *testing.T) {
	type obj = map[string]any
	doc, err := os.ReadFile("MCP.md")
	if err != nil {
		t.Fatal(err)
	}
	_, src, found := strings.Cut(string(doc), "<!-- text-workflow -->")
	_, src, lang := strings.Cut(src, "```json")
	src, _, closed := strings.Cut(src, "```")
	if !found || !lang || !closed {
		t.Fatal("missing text-workflow JSON in MCP.md")
	}
	var args obj
	if err := json.Unmarshal([]byte(src), &args); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	c := referenceClient(t, s)
	before := s.State()
	preview := c.mustTool("build_part", args)
	if preview["committed"] != false || preview["ok"] != true || preview["check"].(obj)["valid"] != true || s.State().Revision != before.Revision {
		t.Fatal(preview)
	}
	view := preview["inspection"].(obj)["views"].([]any)[0].(obj)
	probes := view["probes"].([]any)
	if len(probes) != 2 || probes[0].(obj)["totalThickness"] != 0.0 || probes[1].(obj)["totalThickness"] != 8.0 {
		t.Fatal(probes)
	}
	delete(args, "dryRun")
	delete(args, "inspect")
	for k, v := range preview["commitGuard"].(obj) {
		args[k] = v
	}
	c.mustTool("build_part", args)
	section := c.mustTool("inspect", obj{"what": "section_view", "view": "top", "offset": 4, "at": []int{0}})
	cut := section["views"].([]any)[0].(obj)
	if cut["loopCount"] != 2.0 || math.Abs(num(cut, "sectionArea")-(40*30-16*math.Pi)) > 1 {
		t.Fatal(cut)
	}
	result := c.mustTool("inspect", obj{"what": "pick", "view": "top", "probes": [][]int{{10, 0}}})
	hit := result["views"].([]any)[0].(obj)["probes"].([]any)[0].(obj)["hit"].(obj)
	if hit["primitiveParams"] == nil {
		t.Fatal(hit)
	}
}
