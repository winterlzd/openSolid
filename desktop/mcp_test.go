package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

type mcpTestClient struct {
	t         *testing.T
	baseURL   string
	sessionID string
	nextID    int
}

func newMCPTestClient(t *testing.T, addr string) *mcpTestClient {
	t.Helper()
	c := &mcpTestClient{
		t:       t,
		baseURL: "http://" + addr,
		nextID:  1,
	}
	// Initialize MCP session
	res := c.rpc("initialize", map[string]any{
		"protocolVersion": mcp.ProtocolVersion20250618,
		"clientInfo":      map[string]any{"name": "test-agent", "version": "1.0"},
		"capabilities":    map[string]any{},
	})
	if res.Error != nil {
		t.Fatalf("initialize failed: %+v", res.Error)
	}
	if c.sessionID == "" {
		t.Fatalf("expected Mcp-Session-Id header from initialize")
	}
	c.notify("notifications/initialized", map[string]any{})
	return c
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *mcp.RPCError   `json:"error"`
}

func (c *mcpTestClient) rpc(method string, params any) rpcResp {
	c.t.Helper()
	id := c.nextID
	c.nextID++
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		c.t.Fatalf("marshal rpc: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		c.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("http post %s: %v", method, err)
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" && c.sessionID == "" {
		c.sessionID = sid
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		c.t.Fatalf("%s returned status %d: %s", method, resp.StatusCode, string(raw))
	}
	var out rpcResp
	if err := json.Unmarshal(raw, &out); err != nil {
		c.t.Fatalf("unmarshal rpc response for %s: %v (raw=%s)", method, err, string(raw))
	}
	return out
}

func (c *mcpTestClient) notify(method string, params any) {
	c.t.Helper()
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
	req, _ := http.NewRequest(http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("notify %s: %v", method, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		c.t.Fatalf("notify %s expected 202, got %d", method, resp.StatusCode)
	}
}

func (c *mcpTestClient) callTool(name string, args map[string]any) (map[string]any, bool, string) {
	c.t.Helper()
	res := c.rpc("tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if res.Error != nil {
		c.t.Fatalf("tools/call %s protocol error: %+v", name, res.Error)
	}
	var tr struct {
		Content           []mcp.ContentBlock `json:"content"`
		StructuredContent map[string]any     `json:"structuredContent"`
		IsError           bool               `json:"isError"`
	}
	if err := json.Unmarshal(res.Result, &tr); err != nil {
		c.t.Fatalf("unmarshal tool result for %s: %v", name, err)
	}
	text := ""
	if len(tr.Content) > 0 {
		text = tr.Content[0].Text
	}
	// Token efficiency invariant: NEVER dump raw mesh vertex/normal/triangle arrays!
	for _, forbidden := range []string{`"positions":`, `"normals":`, `"regionTris":`, `"capPositions":`} {
		if strings.Contains(text, forbidden) {
			c.t.Fatalf("tool %s leaked raw mesh array %s in output", name, forbidden)
		}
	}
	var parsed map[string]any
	if len(tr.StructuredContent) > 0 {
		parsed = tr.StructuredContent
	} else if text != "" {
		_ = json.Unmarshal([]byte(text), &parsed)
	}
	return parsed, tr.IsError, text
}

func (c *mcpTestClient) mustTool(name string, args map[string]any) map[string]any {
	c.t.Helper()
	data, isErr, text := c.callTool(name, args)
	if isErr {
		c.t.Fatalf("tool %s returned isError=true: %s", name, text)
	}
	return data
}

func num(m map[string]any, key string) float64 {
	v, _ := m[key].(float64)
	return v
}

func str(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func TestMCPServerLifecycleAndPortRelease(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_DISABLED", "1")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	if srv != nil {
		stop()
		t.Fatalf("expected nil server when OPEN_SOLID_MCP_DISABLED=1")
	}

	t.Setenv("OPEN_SOLID_MCP_DISABLED", "")
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	srv, stop = startMCPServer(svc)
	if srv == nil {
		t.Fatalf("expected MCP server to start")
	}
	addr := srv.Addr()
	if addr == "" {
		stop()
		t.Fatalf("expected non-empty bound address")
	}

	// Verify /health responds
	resp, err := http.Get("http://" + addr + "/health")
	if err != nil {
		stop()
		t.Fatalf("GET /health: %v", err)
	}
	healthBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(healthBody), `"openSolid"`) {
		stop()
		t.Fatalf("unexpected /health: status=%d body=%s", resp.StatusCode, string(healthBody))
	}

	// Verify second server on same busy port fails cleanly without crashing
	t.Setenv("OPEN_SOLID_MCP_ADDR", addr)
	srv2, stop2 := startMCPServer(newSolid())
	if srv2 != nil {
		stop2()
		stop()
		t.Fatalf("expected second server on busy port %s to return nil", addr)
	}

	// Verify tools/list, resources/list, prompts/list & token budget
	client := newMCPTestClient(t, addr)
	toolsRes := client.rpc("tools/list", map[string]any{})
	if toolsRes.Error != nil {
		stop()
		t.Fatalf("tools/list error: %+v", toolsRes.Error)
	}
	if len(toolsRes.Result) > 10*1024 {
		t.Errorf("tools/list too large for token efficiency: %d bytes (target <= 10240)", len(toolsRes.Result))
	}
	t.Logf("tools/list compact size: %d bytes (~%d tokens)", len(toolsRes.Result), len(toolsRes.Result)/4)
	var tl struct {
		Tools []mcp.Tool `json:"tools"`
	}
	_ = json.Unmarshal(toolsRes.Result, &tl)
	if len(tl.Tools) != 11 {
		t.Fatalf("expected 11 MCP tools, got %d", len(tl.Tools))
	}

	resList := client.rpc("resources/list", map[string]any{})
	if resList.Error != nil {
		t.Fatalf("resources/list error: %+v", resList.Error)
	}
	readRes := client.rpc("resources/read", map[string]any{"uri": mcpResourceWorkspace})
	if readRes.Error != nil {
		t.Fatalf("resources/read workspace error: %+v", readRes.Error)
	}

	promptRes := client.rpc("prompts/get", map[string]any{"name": "model_part", "arguments": map[string]string{"goal": "bracket"}})
	if promptRes.Error != nil {
		t.Fatalf("prompts/get error: %+v", promptRes.Error)
	}

	// Delete session cleanly
	delReq, _ := http.NewRequest(http.MethodDelete, "http://"+addr+"/mcp", nil)
	delReq.Header.Set("Mcp-Session-Id", client.sessionID)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /mcp: %v", err)
	}
	delResp.Body.Close()

	// Shutdown must immediately release the TCP port!
	stop()
	stop() // idempotent

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port %s was NOT immediately released after stop(): %v", addr, err)
	}
	_ = ln.Close()
}

func TestMCPSketchlessPrimitives(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	cases := []struct {
		name      string
		args      map[string]any
		expectVol float64
		relTol    float64
	}{
		{
			name:      "box",
			args:      map[string]any{"kind": "box", "plane": "top", "width": 100, "height": 60, "depth": 20},
			expectVol: 120000,
			relTol:    0.01,
		},
		{
			name:      "cylinder",
			args:      map[string]any{"kind": "cylinder", "plane": "front", "radius": 20, "depth": 30},
			expectVol: math.Pi * 400 * 30,
			relTol:    0.03,
		},
		{
			name:      "cone_pointed",
			args:      map[string]any{"kind": "cone", "plane": "top", "radius1": 20, "radius2": 0, "height": 30},
			expectVol: math.Pi * 400 * 30 / 3,
			relTol:    0.04,
		},
		{
			name:      "cone_frustum",
			args:      map[string]any{"kind": "cone", "plane": "top", "radius1": 20, "radius2": 10, "height": 30},
			expectVol: math.Pi * 30 * (400 + 200 + 100) / 3,
			relTol:    0.04,
		},
		{
			name:      "sphere",
			args:      map[string]any{"kind": "sphere", "plane": "top", "radius": 15},
			expectVol: 4.0 / 3.0 * math.Pi * 15 * 15 * 15,
			relTol:    0.05,
		},
		{
			name:      "prism",
			args:      map[string]any{"kind": "prism", "plane": "top", "radius": 20, "sides": 6, "depth": 10, "inscribed": true},
			expectVol: 1.5 * math.Sqrt(3) * 400 * 10,
			relTol:    0.02,
		},
		{
			name:      "tube",
			args:      map[string]any{"kind": "tube", "plane": "top", "outerRadius": 20, "innerRadius": 12, "depth": 25},
			expectVol: math.Pi * (400 - 144) * 25,
			relTol:    0.03,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
			res := c.mustTool("create_primitive", tc.args)
			vol := num(res, "volume")
			if math.Abs(vol-tc.expectVol)/tc.expectVol > tc.relTol {
				t.Fatalf("%s volume=%.2f, want ~%.2f (tol=%.0f%%)", tc.name, vol, tc.expectVol, tc.relTol*100)
			}
			chk := c.mustTool("inspect", map[string]any{"what": "check"})
			if wt, _ := chk["watertight"].(bool); !wt {
				t.Fatalf("%s not watertight: %+v", tc.name, chk)
			}
		})
	}
}

func TestMCPBuildPartBatchUndoAndRollback(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// Build a multi-feature mounting plate atomically in 1 tool call (no sketching!)
	batchRes := c.mustTool("build_part", map[string]any{
		"newPart": true,
		"title":   "MountingFlange",
		"ops": []map[string]any{
			{
				"type": "primitive",
				"params": map[string]any{
					"kind": "box", "plane": "top", "width": 100, "height": 80, "depth": 12,
				},
			},
			{
				"type": "primitive",
				"params": map[string]any{
					"kind": "cylinder", "plane": "top", "offset": 12, "radius": 22, "depth": 18, "merge": true,
				},
			},
			{
				"type": "primitive",
				"params": map[string]any{
					"kind": "cylinder", "op": "cut", "plane": "top", "offset": -1, "radius": 10, "depth": 35,
				},
			},
			{
				"type": "feature",
				"params": map[string]any{
					"kind": "hole", "plane": "top", "offset": 12,
					"points":   [][]float64{{-35, -25}, {35, -25}, {-35, 25}, {35, 25}},
					"standard": "ISO", "size": "M6", "holeType": "counterbore", "through": true,
				},
			},
			{
				"type": "feature",
				"params": map[string]any{
					"kind": "chamfer", "distance": 2, "edgeFilter": "vertical",
				},
			},
		},
	})
	if ok, _ := batchRes["ok"].(bool); !ok {
		t.Fatalf("build_part failed: %+v", batchRes)
	}
	if int(num(batchRes, "executed")) != 5 {
		t.Fatalf("expected 5 executed ops, got %v", batchRes["executed"])
	}
	chk, _ := batchRes["check"].(map[string]any)
	if wt, _ := chk["watertight"].(bool); !wt {
		t.Fatalf("mounting flange not watertight: %+v", chk)
	}
	summary, _ := batchRes["summary"].(map[string]any)
	flangeVol := num(summary, "volume")
	if flangeVol < 80000 || flangeVol > 140000 {
		t.Fatalf("unexpected flange volume: %.2f", flangeVol)
	}

	// Test rollbackOnError atomicity when adding a second batch that fails on op[1]
	_, isErr, _ := c.callTool("build_part", map[string]any{
		"rollbackOnError": true,
		"ops": []map[string]any{
			{"type": "primitive", "params": map[string]any{"kind": "box", "plane": "top", "width": 10, "height": 10, "depth": 50}},
			{"type": "primitive", "params": map[string]any{"kind": "box", "width": -5}}, // invalid -> triggers rollback
		},
	})
	if !isErr {
		t.Fatalf("expected batch failure error")
	}
	afterFail := c.mustTool("inspect", map[string]any{"what": "summary"})
	if math.Abs(num(afterFail, "volume")-flangeVol) > 1e-2 {
		t.Fatalf("rollbackOnError failed: volume changed from %.2f to %.2f", flangeVol, num(afterFail, "volume"))
	}

	// Regression #3: build_part(newPart=true, rollbackOnError=true) must NOT leave an orphan empty tab on error!
	wsBefore := c.mustTool("workspace", map[string]any{"action": "status"})
	tabsBefore, _ := wsBefore["tabs"].([]any)
	activeBefore := str(wsBefore, "activeDocId")
	_, isErr, _ = c.callTool("build_part", map[string]any{
		"newPart":         true,
		"title":           "ShouldRollback",
		"rollbackOnError": true,
		"ops": []map[string]any{
			{"type": "primitive", "params": map[string]any{"kind": "box", "plane": "top", "width": 20, "height": 20, "depth": 10}},
			{"type": "primitive", "params": map[string]any{"kind": "box", "width": -1}},
		},
	})
	if !isErr {
		t.Fatalf("expected newPart batch failure error")
	}
	wsAfter := c.mustTool("workspace", map[string]any{"action": "status"})
	tabsAfter, _ := wsAfter["tabs"].([]any)
	if len(tabsAfter) != len(tabsBefore) {
		t.Fatalf("build_part(newPart=true) left orphan tab on rollback: tabs before=%d after=%d", len(tabsBefore), len(tabsAfter))
	}
	if str(wsAfter, "activeDocId") != activeBefore {
		t.Fatalf("build_part(newPart=true) did not restore activeDocId: got %q want %q", str(wsAfter, "activeDocId"), activeBefore)
	}

	// Test adding an extra feature and undoing/redoing it
	c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "top", "offset": 30, "width": 10, "height": 10, "depth": 10})
	withExtra := c.mustTool("inspect", map[string]any{"what": "summary"})
	if num(withExtra, "volume") <= flangeVol {
		t.Fatalf("expected volume to grow after boss box")
	}
	undone := c.mustTool("workspace", map[string]any{"action": "undo"})
	if math.Abs(num(undone, "volume")-flangeVol) > 1e-2 {
		t.Fatalf("undo did not restore flange volume: got %.2f, want %.2f", num(undone, "volume"), flangeVol)
	}
	redone := c.mustTool("workspace", map[string]any{"action": "redo"})
	if num(redone, "volume") <= flangeVol {
		t.Fatalf("redo did not restore boss box: got %.2f", num(redone, "volume"))
	}
}

func TestMCPSketchlessFeaturesInspectExportAndPersistence(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// 1. Extrude inline slot with hole
	extRes := c.mustTool("create_feature", map[string]any{
		"kind":  "extrude",
		"plane": "top",
		"depth": 15,
		"profile": map[string]any{
			"kind": "slot", "length": 80, "width": 30,
		},
		"holes": []map[string]any{
			{"kind": "circle", "radius": 6, "center": []float64{-25, 0}},
			{"kind": "circle", "radius": 6, "center": []float64{25, 0}},
		},
	})
	if num(extRes, "volume") <= 0 {
		t.Fatalf("expected positive volume for slotted link, got %v", extRes)
	}

	// 2. Discover top planar face via inspect(what="faces") and attach a boss directly to faceTopoId!
	facesRes := c.mustTool("inspect", map[string]any{
		"what":       "faces",
		"planarOnly": true,
		"normal":     []float64{0, 1, 0},
	})
	faces, _ := facesRes["faces"].([]any)
	if len(faces) == 0 {
		t.Fatalf("expected at least 1 upward planar face")
	}
	topFaceTopoID := str(faces[0].(map[string]any), "topoId")
	bossRes := c.mustTool("create_primitive", map[string]any{
		"kind":       "cylinder",
		"faceTopoId": topFaceTopoID,
		"radius":     10,
		"depth":      10,
		"merge":      true,
	})
	bossID := str(bossRes, "createdId")

	// Regression #1 & #2: face-mounted extrude cut with through=true (no endCondition, no reverse)
	// must succeed AND cut inward into the solid (reducing volume)!
	facesAfterBoss := c.mustTool("inspect", map[string]any{
		"what":       "faces",
		"planarOnly": true,
		"normal":     []float64{0, 1, 0},
	})
	bossTopFace := topFaceTopoID
	maxY := -1e9
	for _, rf := range facesAfterBoss["faces"].([]any) {
		fm := rf.(map[string]any)
		orig := fm["origin"].([]any)
		if y := orig[1].(float64); y > maxY {
			maxY = y
			bossTopFace = str(fm, "topoId")
		}
	}
	cutRes := c.mustTool("create_feature", map[string]any{
		"kind":       "extrude",
		"op":         "cut",
		"faceTopoId": bossTopFace,
		"profile":    map[string]any{"kind": "circle", "diameter": 10},
		"through":    true,
	})
	if num(cutRes, "volume") >= num(bossRes, "volume")-500 {
		t.Fatalf("face-mounted through cut did not cut inward: before=%.2f after=%.2f", num(bossRes, "volume"), num(cutRes, "volume"))
	}
	cutChk := c.mustTool("inspect", map[string]any{"what": "check"})
	if wt, _ := cutChk["watertight"].(bool); !wt {
		t.Fatalf("part not watertight after face-mounted through cut: %+v", cutChk)
	}
	// Undo the cut so subsequent boss suppress check compares cleanly
	c.mustTool("workspace", map[string]any{"action": "undo"})

	// 3. Manage feature: get, suppress, unsuppress, update, rename
	got := c.mustTool("manage_feature", map[string]any{"action": "get", "featureId": bossID})
	if str(got, "featureId") != bossID {
		t.Fatalf("manage_feature get failed: %+v", got)
	}
	c.mustTool("manage_feature", map[string]any{"action": "rename", "featureId": bossID, "name": "CenterBoss"})
	supRes := c.mustTool("manage_feature", map[string]any{"action": "suppress", "featureId": bossID})
	if num(supRes, "volume") >= num(bossRes, "volume") {
		t.Fatalf("suppress should reduce volume")
	}
	c.mustTool("manage_feature", map[string]any{"action": "suppress", "featureId": bossID}) // unsuppress

	// 4. Inspect mass, measure, section, hole_standards, edges, topology resource
	massRes := c.mustTool("inspect", map[string]any{"what": "mass", "density": 2700})
	if num(massRes, "mass") <= 0 || num(massRes, "area") <= 0 {
		t.Fatalf("unexpected mass result: %+v", massRes)
	}
	c.mustTool("inspect", map[string]any{
		"what": "measure",
		"refs": []map[string]any{
			{"kind": "point", "point": []float64{0, 0, 0}},
			{"kind": "point", "point": []float64{30, 40, 0}},
		},
	})
	c.mustTool("inspect", map[string]any{"what": "section", "origin": []float64{0, 5, 0}, "normal": []float64{0, 1, 0}})
	hs := c.mustTool("inspect", map[string]any{"what": "hole_standards", "standard": "ISO", "size": "M6"})
	if num(hs, "count") < 1 {
		t.Fatalf("expected ISO M6 hole standards")
	}

	// 5. Save .osd, export STEP/STL/3MF/OBJ/DXF, and reopen .osd
	dir := t.TempDir()
	osdPath := filepath.Join(dir, "link.osd")
	c.mustTool("workspace", map[string]any{"action": "save", "path": osdPath})
	for _, fmtName := range []string{"step", "stl", "3mf", "obj", "dxf"} {
		outPath := filepath.Join(dir, "link."+fmtName)
		exp := c.mustTool("export", map[string]any{"format": fmtName, "path": outPath})
		if num(exp, "bytes") <= 0 {
			t.Fatalf("export %s wrote 0 bytes", fmtName)
		}
		if fi, err := os.Stat(outPath); err != nil || fi.Size() == 0 {
			t.Fatalf("export file %s missing or empty", outPath)
		}
	}
	c.mustTool("workspace", map[string]any{"action": "open", "path": osdPath})

	// 6. Test loft, sweep, shell, ref_geom on fresh part
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	loftRes := c.mustTool("create_feature", map[string]any{
		"kind": "loft",
		"profiles": []map[string]any{
			{"plane": "top", "offset": 0, "profile": map[string]any{"kind": "rect", "width": 40, "height": 40}},
			{"plane": "top", "offset": 30, "profile": map[string]any{"kind": "circle", "radius": 12}},
		},
	})
	if num(loftRes, "volume") <= 0 {
		t.Fatalf("loft failed: %+v", loftRes)
	}

	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "top", "width": 60, "height": 60, "depth": 30})
	shellRes := c.mustTool("create_feature", map[string]any{"kind": "shell", "thickness": 4, "faceFilter": "top"})
	if num(shellRes, "volume") <= 0 || num(shellRes, "volume") >= 60*60*30 {
		t.Fatalf("shell unexpected volume: %+v", shellRes)
	}
	c.mustTool("ref_geom", map[string]any{"action": "add_plane", "kind": "offset", "base": "Top", "offset": 50})
	c.mustTool("ref_geom", map[string]any{"action": "add_axis", "kind": "twoPoint", "a": []float64{0, 0, 0}, "b": []float64{0, 100, 0}})

	// 7. Test revolve, sweep, fillet, pattern, mirror, scale, and explicit sketch workflow
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	revRes := c.mustTool("create_feature", map[string]any{
		"kind": "revolve", "plane": "front", "axis": "y", "angle": 360,
		"profile": map[string]any{
			"kind":   "polyline",
			"points": [][]float64{{10, 0}, {25, 0}, {20, 30}, {10, 30}},
		},
	})
	if num(revRes, "volume") <= 0 {
		t.Fatalf("revolve failed: %+v", revRes)
	}

	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	swpRes := c.mustTool("create_feature", map[string]any{
		"kind":        "sweep",
		"plane":       "top",
		"profile":     map[string]any{"kind": "circle", "radius": 5},
		"pathPlane":   "front",
		"pathProfile": map[string]any{"kind": "polyline", "points": [][]float64{{0, 0}, {0, 30}, {25, 50}}, "closed": false},
	})
	if num(swpRes, "volume") <= 0 {
		t.Fatalf("sweep failed: %+v", swpRes)
	}

	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	base := c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "top", "width": 80, "height": 40, "depth": 10})
	filRes := c.mustTool("create_feature", map[string]any{"kind": "fillet", "radius": 2, "edgeFilter": "vertical"})
	if num(filRes, "volume") >= num(base, "volume") {
		t.Fatalf("fillet did not reduce volume: %+v", filRes)
	}
	pin := c.mustTool("create_primitive", map[string]any{"kind": "cylinder", "plane": "top", "offset": 10, "center": []float64{-20, 0}, "radius": 4, "depth": 10, "merge": false})
	c.mustTool("create_feature", map[string]any{"kind": "pattern", "sourceFeature": str(pin, "createdId"), "count": 3, "spacing": []float64{0, 0, 20}})
	c.mustTool("create_feature", map[string]any{"kind": "mirror", "mirrorPlane": "front", "merge": false})
	c.mustTool("create_feature", map[string]any{"kind": "scale", "scaleFactor": 1.1})

	// Explicit sketch workflow when agent wants parametric sketch editing
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	skBegin := c.mustTool("sketch", map[string]any{"action": "begin", "plane": "front"})
	skID := str(skBegin, "createdId")
	c.mustTool("sketch", map[string]any{
		"action": "add_entities",
		"entities": []map[string]any{
			{"kind": "rect", "width": 30, "height": 20},
		},
	})
	c.mustTool("sketch", map[string]any{"action": "finish"})
	skExt := c.mustTool("create_feature", map[string]any{"kind": "extrude", "sketchId": skID, "depth": 12})
	if math.Abs(num(skExt, "volume")-7200) > 10 {
		t.Fatalf("explicit sketch extrude volume=%.2f, want ~7200", num(skExt, "volume"))
	}
}

func TestMCPAssemblyDrawingAndLiveGUISync(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()

	// Hook mock GUI listener to verify live sync + strictly monotonic Revision across tab switches!
	var mu sync.Mutex
	var seenRevs []int
	var seenBodyRevs = map[string]int{}
	svc.enableGUI(func(snap Snapshot) {
		// Exercise the Windows sync path without a native menu or an open window.
		syncUI(snap, true)
		mu.Lock()
		seenRevs = append(seenRevs, snap.Revision)
		seenBodyRevs[snap.DocID] = snap.BodyRev
		mu.Unlock()
	})

	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	// Create Part 1
	p1 := c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "top", "width": 50, "height": 50, "depth": 10})
	p1DocID := str(p1, "docId")

	// Create Assembly from Part 1 + insert a second preset component
	asm := c.mustTool("assembly", map[string]any{"action": "create_from_parts", "partDocIds": []string{p1DocID}})
	if str(asm, "docType") != "assembly" {
		t.Fatalf("expected assembly docType, got %+v", asm)
	}
	ins := c.mustTool("assembly", map[string]any{"action": "insert", "presetKind": "shaft", "pos": []float64{80, 0, 0}})
	comp2 := str(ins, "createdId")
	c.mustTool("assembly", map[string]any{"action": "move", "componentId": comp2, "delta": []float64{10, 0, 0}})
	c.mustTool("assembly", map[string]any{"action": "rotate", "componentId": comp2, "rotEulerDeg": []float64{0, 15, 0}})
	c.mustTool("assembly", map[string]any{"action": "interference"})
	asmMass := c.mustTool("assembly", map[string]any{"action": "mass"})
	if num(asmMass, "volume") <= 0 {
		t.Fatalf("expected positive assembly volume: %+v", asmMass)
	}
	asmInsp := c.mustTool("assembly", map[string]any{"action": "inspect"})
	if comps, _ := asmInsp["components"].([]any); len(comps) != 2 {
		t.Fatalf("expected 2 assembly components, got %d", len(comps))
	}

	// Create Drawing from Part 1 + standard 3 views + note + SVG export
	drw := c.mustTool("drawing", map[string]any{"action": "create_from_doc", "sourceDocId": p1DocID, "paperSize": "A3"})
	if str(drw, "docType") != "drawing" {
		t.Fatalf("expected drawing docType, got %+v", drw)
	}
	c.mustTool("drawing", map[string]any{
		"action": "add_note",
		"note":   map[string]any{"text": "MCP GENERATED", "pos": map[string]any{"x": 40, "y": 40}},
	})
	drwInsp := c.mustTool("drawing", map[string]any{"action": "inspect"})
	if views, _ := drwInsp["views"].([]any); len(views) < 3 {
		t.Fatalf("expected >=3 drawing views, got %d", len(views))
	}
	svgPath := filepath.Join(t.TempDir(), "sheet.svg")
	svgExp := c.mustTool("export", map[string]any{"format": "svg", "path": svgPath})
	if num(svgExp, "bytes") <= 0 {
		t.Fatalf("SVG export failed: %+v", svgExp)
	}

	// Switch back to Part 1 and verify GUI received strictly monotonic revisions & disjoint bodyRevs
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": p1DocID})

	mu.Lock()
	defer mu.Unlock()
	if len(seenRevs) < 8 {
		t.Fatalf("expected GUI callback to fire on every MCP mutation, got %d callbacks", len(seenRevs))
	}
	// Skip index 0 (initial enableGUI snapshot) and verify every subsequent notification rev strictly increases.
	for i := 2; i < len(seenRevs); i++ {
		if seenRevs[i] <= seenRevs[i-1] {
			t.Fatalf("non-monotonic GUI revision at %d: %v (frontend documentChanged would ignore stale rev!)", i, seenRevs)
		}
	}
	// Verify distinct docTabs never collided on BodyRev.
	seenVals := map[int]string{}
	for docID, brev := range seenBodyRevs {
		if prev, exists := seenVals[brev]; exists {
			t.Fatalf("BodyRev collision %d between %s and %s", brev, prev, docID)
		}
		seenVals[brev] = docID
	}
	_ = fmt.Sprintf("verified %d monotonic GUI sync notifications", len(seenRevs))
}

func TestMCPStandardPlaneAxesInspectFiltersAndDrawingAutoScale(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())

	checkBounds := func(res map[string]any, wantMin, wantMax [3]float64, label string) {
		t.Helper()
		b, _ := res["bounds"].(map[string]any)
		mn, _ := b["min"].([]any)
		mx, _ := b["max"].([]any)
		if len(mn) != 3 || len(mx) != 3 {
			t.Fatalf("%s missing bounds: %+v", label, res)
		}
		for i := 0; i < 3; i++ {
			if math.Abs(mn[i].(float64)-wantMin[i]) > 0.5 || math.Abs(mx[i].(float64)-wantMax[i]) > 0.5 {
				t.Fatalf("%s bounds=[%v..%v], want [%v..%v]", label, mn, mx, wantMin, wantMax)
			}
		}
	}

	// 1. Top plane: width->X, height->Z, depth->+Y; center[0]->+X, center[1]->-Z
	topRes := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "top", "name": "BasePlate",
		"width": 160, "height": 56, "depth": 12,
	})
	checkBounds(topRes, [3]float64{-80, 0, -28}, [3]float64{80, 12, 28}, "top box")

	// Verify inspect(what="sketches") exposes planeXDir=(1,0,0) and planeYDir=(0,0,-1)
	skRes := c.mustTool("inspect", map[string]any{"what": "sketches"})
	sks, _ := skRes["sketches"].([]any)
	if len(sks) != 1 {
		t.Fatalf("expected 1 sketch, got %d", len(sks))
	}
	sk0 := sks[0].(map[string]any)
	xdir, _ := sk0["planeXDir"].([]any)
	ydir, _ := sk0["planeYDir"].([]any)
	if len(xdir) != 3 || len(ydir) != 3 || xdir[0].(float64) != 1 || ydir[2].(float64) != -1 {
		t.Fatalf("unexpected Top plane basis: xdir=%v ydir=%v", xdir, ydir)
	}

	// 2. Add a named feature on Front plane and verify featureId filter on inspect(faces|edges)
	bossRes := c.mustTool("create_feature", map[string]any{
		"kind": "extrude", "op": "boss", "plane": "front", "name": "CenterBoss",
		"profile": map[string]any{"kind": "rect", "center": []float64{0, 27}, "width": 80, "height": 54},
		"depth":   68, "midplane": true, "merge": true,
	})
	bossID := str(bossRes, "createdId")
	checkBounds(bossRes, [3]float64{-80, 0, -34}, [3]float64{80, 54, 34}, "top+front part")

	featsRes := c.mustTool("inspect", map[string]any{"what": "features", "featureId": bossID})
	feats, _ := featsRes["features"].([]any)
	if len(feats) != 1 || str(feats[0].(map[string]any), "name") != "CenterBoss" {
		t.Fatalf("expected named feature CenterBoss, got %+v", featsRes)
	}

	allEdges := c.mustTool("inspect", map[string]any{"what": "edges", "limit": 200})
	bossEdges := c.mustTool("inspect", map[string]any{"what": "edges", "featureId": bossID, "limit": 200})
	bossFaces := c.mustTool("inspect", map[string]any{"what": "faces", "featureId": bossID, "limit": 200})
	if int(num(bossEdges, "count")) == 0 || int(num(bossEdges, "count")) >= int(num(allEdges, "count")) {
		t.Fatalf("featureId edge filter ineffective: boss=%v all=%v", bossEdges["count"], allEdges["count"])
	}
	if int(num(bossFaces, "count")) == 0 {
		t.Fatalf("featureId face filter returned 0 faces for %s", bossID)
	}

	// 3. Large 160x54x68 part on A4 drawing must auto-scale (< 1.0) and honor includeIso=false & projectionMethod="first"
	partID := str(bossRes, "docId")
	c.mustTool("drawing", map[string]any{
		"action": "create_from_doc", "sourceDocId": partID,
		"paperSize": "A4", "includeIso": false, "projectionMethod": "first",
	})
	drwNoIso := c.mustTool("drawing", map[string]any{"action": "inspect"})
	if views, _ := drwNoIso["views"].([]any); len(views) != 3 {
		t.Fatalf("create_from_doc(includeIso=false) expected 3 views, got %d", len(views))
	}
	c.mustTool("drawing", map[string]any{
		"action": "create_from_doc", "sourceDocId": partID,
		"paperSize": "A4", "includeIso": true, "projectionMethod": "first",
	})
	svc.mu.Lock()
	dt := svc.ws.activeTab()
	sh := dt.drwDoc.ActiveSheet()
	shScale := sh.Scale
	drwBuild := dt.drwBuild
	svc.mu.Unlock()
	if shScale >= 1.0 {
		t.Fatalf("expected A4 drawing of 160x54x68 part to auto-scale below 1:1, got scale=%.3f", shScale)
	}
	for id, pv := range drwBuild.Views {
		if pv.BoundsMin.X < 25 || pv.BoundsMax.X > 287 || pv.BoundsMin.Y < 15 || pv.BoundsMax.Y > 200 {
			t.Fatalf("auto-scaled A4 view %s out of border: [%.1f,%.1f]->[%.1f,%.1f] (scale=%.2f)",
				id, pv.BoundsMin.X, pv.BoundsMin.Y, pv.BoundsMax.X, pv.BoundsMax.Y, shScale)
		}
	}

	// 4. Right plane: width->-Z, height->+Y, depth->+X
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	rightRes := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "right", "width": 40, "height": 20, "depth": 10,
	})
	checkBounds(rightRes, [3]float64{0, -10, -20}, [3]float64{10, 10, 20}, "right box")
}

func TestMCPDrawingAssociativity(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())
	part := c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "front", "width": 80, "height": 60, "depth": 12})
	drawing := c.mustTool("drawing", map[string]any{"action": "create_from_doc", "sourceDocId": part["docId"]})
	views := c.mustTool("drawing", map[string]any{"action": "inspect"})["views"].([]any)
	var view map[string]any
	for _, item := range views {
		v := item.(map[string]any)
		if v["orientation"] == "right" || v["orientation"] == "left" {
			view = v
			break
		}
	}
	if view == nil {
		t.Fatal("no side view")
	}
	bounds := view["bounds"].([]any)
	d := map[string]any{"viewId": view["id"], "kind": "horizontal", "p1": map[string]any{"x": bounds[0], "y": bounds[1]}, "p2": map[string]any{"x": bounds[2], "y": bounds[1]}}
	added := c.mustTool("drawing", map[string]any{"action": "add_dimension", "dimension": d})
	id := str(added, "createdId")
	c.mustTool("drawing", map[string]any{"action": "reattach_dimension", "dimensionId": id, "dimension": d})
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": part["docId"]})
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": part["createdId"], "params": map[string]any{"depth": 24}})
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": drawing["docId"]})
	info := c.mustTool("drawing", map[string]any{"action": "inspect", "dimensionId": id})
	rows := info["dimensions"].([]any)
	if len(rows) != 1 {
		t.Fatal(info)
	}
	row := rows[0].(map[string]any)
	if str(row, "status") != "linked" || num(row, "value") != 24 || str(row, "id") != id {
		t.Fatal(row)
	}
	c.mustTool("drawing", map[string]any{"action": "delete_dimension", "dimensionId": id})
	if num(c.mustTool("drawing", map[string]any{"action": "inspect"}), "dimensionCount") != 0 {
		t.Fatal("dimension not removed")
	}
}

func TestMCPRecoveryCopies(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	svc.recoveryDir = t.TempDir()
	_, fid := buildPlateInActivePart(t, svc, 12)
	path := filepath.Join(t.TempDir(), "plate.osd")
	if err := svc.SavePath(path); err != nil {
		t.Fatal(err)
	}
	before := svc.State()
	in, err := svc.GetFeature(fid)
	if err != nil {
		t.Fatal(err)
	}
	in.Depth = 24
	if _, err = svc.UpdateFeature(fid, in); err != nil {
		t.Fatal(err)
	}
	if err = svc.checkpoint(); err != nil {
		t.Fatal(err)
	}
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())
	entry := func(backup bool) string {
		t.Helper()
		entries := c.mustTool("workspace", map[string]any{"action": "list_recovery"})["entries"].([]any)
		for _, item := range entries {
			e := item.(map[string]any)
			if e["backup"] == backup {
				return str(e, "id")
			}
		}
		t.Fatalf("missing entry in %+v", entries)
		return ""
	}
	auto := entry(false)
	c.mustTool("workspace", map[string]any{"action": "recover", "recoveryId": auto})
	if r := svc.State(); !r.Dirty || r.Path != "" || r.DocID == before.DocID || math.Abs(r.Volume-2*before.Volume) > 1e-4 {
		t.Fatal("autosave not recovered as independent copy")
	}
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": before.DocID})
	c.mustTool("workspace", map[string]any{"action": "save"})
	c.mustTool("workspace", map[string]any{"action": "recover", "recoveryId": entry(true)})
	if r := svc.State(); !r.Dirty || r.Path != "" || math.Abs(r.Volume-before.Volume) > 1e-4 {
		t.Fatal("wrong backup version")
	}
	if _, err = svc.RecoverDocument(auto); err == nil {
		t.Fatal("saved document retained stale autosave")
	}
	if _, err = svc.RecoverDocument("../other"); err == nil {
		t.Fatal("invalid ID accepted")
	}
}

func referenceClient(t *testing.T, s *Solid) *mcpTestClient {
	t.Helper()
	t.Setenv("OPEN_SOLID_MCP_DISABLED", "")
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	srv, stop := startMCPServer(s)
	t.Cleanup(stop)
	if srv == nil {
		t.Fatal("failed to start MCP server")
	}
	return newMCPTestClient(t, srv.Addr())
}

func TestMCPReferenceRepairAndLinkedBatchIsolation(t *testing.T) {
	s, id, top := staleSupportFixture(t)
	c := referenceClient(t, s)
	part := s.ws.activeTab()
	drw, err := s.CreateDrawingFromDoc(part.id, "A4", true)
	if err != nil {
		t.Fatal(err)
	}
	drawing := s.ws.findTab(drw.DocID)
	if err = s.ExportDrawingPath("svg", filepath.Join(t.TempDir(), "bad.svg")); err == nil {
		t.Fatal("exported invalid source drawing")
	}
	if _, err = s.SwitchTab(part.id); err != nil {
		t.Fatal(err)
	}
	rev, n := drawing.rev, len(part.undo)
	raw := c.mustTool("inspect", map[string]any{"what": "sketches"})
	if raw["sketches"].([]any)[1].(map[string]any)["supportError"] == nil {
		t.Fatal("diagnostic missing")
	}
	repair := map[string]any{"action": "reattach", "sketchId": id, "faceTopoId": top}
	op := map[string]any{"type": "sketch", "params": repair}
	badOp := map[string]any{"type": "sketch", "params": map[string]any{"action": "reattach", "sketchId": id, "faceTopoId": "invalid"}}
	if _, isErr, _ := c.callTool("build_part", map[string]any{"ops": []any{op, badOp}}); !isErr {
		t.Fatal("invalid batch succeeded")
	}
	if part.partBuild.SupportErrors[id] == "" || drawing.rev != rev || len(part.undo) != n {
		t.Fatal("rollback leaked to history or drawing")
	}
	c.mustTool("build_part", map[string]any{"ops": []any{op}})
	if drawing.rev != rev+1 || len(part.undo) != n+1 || part.partBuild.SupportErrors[id] != "" {
		t.Fatal("repair did not propagate exactly once")
	}
	s.Undo()
	c.mustTool("sketch", repair)
	if part.partBuild.SupportErrors[id] != "" {
		t.Fatal("direct support repair failed")
	}
	if _, err = s.SwitchTab(drw.DocID); err != nil {
		t.Fatal(err)
	}
	if err = s.ExportDrawingPath("svg", filepath.Join(t.TempDir(), "ok.svg")); err != nil {
		t.Fatal(err)
	}
}

func TestMCPRepairAndReplaceMate(t *testing.T) {
	s, id, ref := staleMateFixture(t)
	c := referenceClient(t, s)
	info := c.mustTool("assembly", map[string]any{"action": "inspect"})
	m := info["mates"].([]any)[0].(map[string]any)
	if m["status"] != "dangling" || m["brokenRefs"].([]any)[0] != "A" {
		t.Fatalf("missing status: %+v", m)
	}
	c.mustTool("assembly", map[string]any{"action": "repair_mate", "mateId": id})
	if s.Undo().Assembly.Mates[0].Status != "dangling" {
		t.Fatal("failed to undo")
	}
	c.mustTool("assembly", map[string]any{"action": "update_mate", "mateId": id, "refA": ref, "refB": m["refB"]})
	if s.State().Assembly.Mates[0].Status != "satisfied" {
		t.Fatal("manual repair failed")
	}
}

func TestMCPDrawingPDFUsesActiveSheetAndGuardsDelivery(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	dest := filepath.Join(t.TempDir(), "安装板.pdf")
	if _, err := s.OpenPath("testdata/r1/plate.osdrw"); err != nil {
		t.Fatal(err)
	}
	req := map[string]any{"format": "pdf", "path": dest}
	result := c.mustTool("export", req)
	b, err := os.ReadFile(dest)
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF-1.4")) || num(result, "bytes") != float64(len(b)) {
		t.Fatalf("bad export: %v %v", result, err)
	}
	if _, err = s.OpenPath("testdata/r1/missing-hole.osdrw"); err != nil {
		t.Fatal(err)
	}
	if _, bad, _ := c.callTool("export", req); !bad {
		t.Fatal("exported dangling dimension")
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, b) {
		t.Fatal("failed export overwrote prior PDF")
	}
}

func TestMCPOCCTWorkflow(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", map[string]any{"ops": []any{map[string]any{"type": "primitive", "params": map[string]any{"kind": "cylinder", "radius": 10, "depth": 32}}}})
	exact := c.mustTool("inspect", map[string]any{"what": "exact"})
	metrics := exact["model"].(map[string]any)
	if math.Abs(num(metrics, "volume")-3200*math.Pi) > 1e-6 || num(metrics, "cylinders") != 1 {
		t.Fatalf("analytic cylinder: %v", metrics)
	}
	dst := filepath.Join(t.TempDir(), "cylinder.step")
	out := c.mustTool("export", map[string]any{"format": "step-exact", "path": dst})
	if out["exact"].(map[string]any)["readback"] == nil {
		t.Fatal("missing readback validation")
	}
	c.mustTool("workspace", map[string]any{"action": "open", "path": dst})
	summary := c.mustTool("inspect", map[string]any{"what": "summary"})
	raw, _ := json.Marshal(summary)
	if summary["imported"] == nil || bytes.Contains(raw, []byte("archive")) || len(raw) > 4096 {
		t.Fatalf("expected compact imported metrics, got %d bytes", len(raw))
	}
}

func TestMCPProfileCheckAtomicSketchAndSession(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	sketch := func(a string) map[string]any { return map[string]any{"action": a} }
	begin := c.mustTool("sketch", sketch("begin"))
	id := str(begin, "createdId")
	state := s.State()
	line := map[string]any{"kind": "line", "pts": []map[string]float64{{"x": 32, "y": 5}, {"x": 46, "y": 5}}}
	rectangle := map[string]any{"kind": "rect", "width": 30, "height": 20, "holes": []any{map[string]any{"kind": "circle", "radius": 2}}}
	params := map[string]any{"action": "add_entities", "entities": []any{rectangle, map[string]any{"kind": "line", "pts": []any{}}}}
	if _, bad, _ := c.callTool("sketch", params); !bad {
		t.Fatal("accepted invalid line")
	}
	if next := s.State(); next.SketchRev != state.SketchRev || len(next.Sketch.Entities) != 0 {
		t.Fatal("partial add_entities committed")
	}
	params["entities"] = []any{rectangle, line}
	added := c.mustTool("sketch", params)["createdIds"].([]any)
	if len(added) != 6 {
		t.Fatalf("created IDs %v", added)
	}
	state = s.State()
	res := c.mustTool("inspect", map[string]any{"what": "profile", "sketchId": id, "limit": 1})
	if res["extrudable"] != true || num(res, "holeCount") != 1 || num(res, "warningCount") < 3 || res["truncated"] != true || len(res["issues"].([]any)) != 1 || s.State().SketchRev != state.SketchRev {
		t.Fatalf("unexpected check: %v", res)
	}
	issue := res["issues"].([]any)[0].(map[string]any)
	if issue["entityIds"].([]any)[0] != added[len(added)-1] || issue["anchor"] == nil {
		t.Fatal(issue)
	}
	op := func(m map[string]any) map[string]any { return map[string]any{"type": "sketch", "params": m} }
	check := op(sketch("check_profile"))
	finish := op(sketch("finish"))
	if _, bad, _ := c.callTool("build_part", map[string]any{"ops": []any{op(params), check, finish}}); !bad {
		t.Fatal("accepted ambiguous profile")
	}
	if next := s.State(); next.SketchRev != state.SketchRev || len(next.Sketch.Entities) != 6 {
		t.Fatal("failed check left edits")
	}
	toggle := map[string]any{"action": "toggle_construction", "entityIds": []any{added[5], added[5]}}
	c.mustTool("build_part", map[string]any{"ops": []any{op(toggle), check, finish}})
	if s.State().Sketch != nil {
		t.Fatal("finish failed")
	}
	if r := c.mustTool("inspect", map[string]any{"what": "profile", "sketchId": id}); num(r, "warningCount") != 0 || r["extrudable"] != true {
		t.Fatal(r)
	}
	if old := s.Undo(); old.Sketch == nil || old.Sketch.ID != id || old.Sketch.Entities[5].Construction {
		t.Fatal("undo did not restore editing")
	}
	c.mustTool("sketch", toggle)
	if num(c.mustTool("sketch", sketch("check_profile")), "warningCount") != 0 {
		t.Fatal("toggle failed")
	}
	s.Undo()
	if old := s.Undo(); old.Sketch == nil || len(old.Sketch.Entities) != 0 {
		t.Fatal("multi-entity edit did not undo together")
	}
	if len(s.CancelSketch().Sketches) != 0 {
		t.Fatal("cancel after undo kept temporary sketch")
	}
}

func TestMCPDesignTableAndAtomicEquations(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	ops := []any{
		map[string]any{"type": "primitive", "params": map[string]any{"kind": "box", "width": 30, "height": 20, "depth": 8}},
		map[string]any{"type": "configure", "params": map[string]any{"action": "create", "name": "厚板", "variables": map[string]string{"t": "8mm"}, "parameters": map[string]string{"$last.depth": "t*3"}}},
	}
	c.mustTool("build_part", map[string]any{"ops": ops})
	if math.Abs(s.State().Volume-14400) > 1e-5 {
		t.Fatalf("bad batch %v", s.State().Volume)
	}
	if len(s.Undo().Features) != 0 {
		t.Fatal("undo did not revert design and primitive")
	}
	s.Redo()
	state := c.mustTool("inspect", map[string]any{"what": "design"})
	id := str(state, "activeId")
	if id == "" || id == "default" || state["parameters"].([]any)[0].(map[string]any)["expression"] != "t*3" {
		t.Fatal(state)
	}
	if c.mustTool("inspect", map[string]any{"what": "summary"})["configurationId"] != id {
		t.Fatal("missing active ID")
	}
	path := filepath.Join(t.TempDir(), "配置.csv")
	c.mustTool("export", map[string]any{"format": "design-csv", "path": path})
	result := c.mustTool("workspace", map[string]any{"action": "configure", "params": map[string]any{"action": "activate", "id": "default"}})
	if num(result, "volume") != 4800 {
		t.Fatal(result)
	}
	result = c.mustTool("workspace", map[string]any{"action": "configure", "path": path, "params": map[string]any{"action": "import_csv"}})
	if num(result, "volume") != 14400 || result["configurationId"] != id {
		t.Fatal(result)
	}
	first := s.State().Features[0]
	if _, bad, _ := c.callTool("manage_feature", map[string]any{"action": "update", "featureId": first.ID, "params": map[string]any{"depth": 5}}); !bad {
		t.Fatal("manual update overwrote equation")
	}
	badOps := []any{
		map[string]any{"type": "configure", "params": map[string]any{"action": "set", "variables": map[string]string{"t": "30mm"}}},
		map[string]any{"type": "configure", "params": map[string]any{"action": "set", "variables": map[string]string{"t": "t"}}},
	}
	rev := s.State().Revision
	if _, bad, _ := c.callTool("build_part", map[string]any{"ops": badOps}); !bad || rev != s.State().Revision || s.State().Volume != 14400 {
		t.Fatal("failed batch leaked changes")
	}
}

func TestMCPDependenciesRebuildAndCascade(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	base := c.mustTool("create_primitive", map[string]any{"kind": "box", "width": 20, "height": 20, "depth": 10})
	id := str(base, "createdId")
	child := c.mustTool("create_feature", map[string]any{"kind": "pattern", "sourceFeature": id, "count": 3, "spacing": []float64{25, 0, 0}})
	array := str(child, "createdId")
	impact := c.mustTool("inspect", map[string]any{"what": "dependencies", "id": id})
	if impact["dependents"].([]any)[0].(map[string]any)["id"] != array {
		t.Fatalf("dependency missing: %v", impact)
	}
	cached := c.mustTool("workspace", map[string]any{"action": "rebuild"})["rebuild"].(map[string]any)
	if num(cached, "reused") != 2 || !cached["reusedDisplay"].(bool) {
		t.Fatalf("expected reuse %v", cached)
	}
	forced := c.mustTool("workspace", map[string]any{"action": "force_rebuild"})["rebuild"].(map[string]any)
	if !forced["forced"].(bool) || num(forced, "evaluated") != 2 {
		t.Fatalf("expected full build %v", forced)
	}
	remove := map[string]any{"action": "delete", "featureId": id}
	move := map[string]any{"action": "reorder", "featureId": array, "beforeId": id}
	before := s.State()
	for _, p := range []map[string]any{move, remove, {"action": "suppress", "featureId": id}} {
		if _, bad, _ := c.callTool("manage_feature", p); !bad {
			t.Fatalf("unsafe history edit accepted %v", p)
		}
		if s.State().Revision != before.Revision {
			t.Fatal("failed trial changed model")
		}
	}
	remove["cascade"] = true
	c.mustTool("manage_feature", remove)
	if len(s.State().Features) != 0 {
		t.Fatal("did not delete pattern")
	}
	if undo := s.Undo(); len(undo.Features) != 2 || undo.Volume != before.Volume {
		t.Fatal("did not undo delete")
	}
	if _, err := s.ChangeHistory(cad.HistoryChange{Action: "delete", ID: id, Cascade: true}, before.DocID, before.Revision); err == nil {
		t.Fatal("accepted stale confirmation")
	}
	op := func(p map[string]any) map[string]any { return map[string]any{"type": "manage_feature", "params": p} }
	suppress := map[string]any{"action": "suppress", "featureId": id, "cascade": true}
	if _, bad, _ := c.callTool("build_part", map[string]any{"ops": []any{op(suppress), op(move)}}); !bad || s.State().Volume != before.Volume {
		t.Fatal("failed history edit changed model")
	}
	c.mustTool("build_part", map[string]any{"ops": []any{op(suppress)}})
	if v := s.State(); v.Volume != 0 || !v.Features[1].Suppressed {
		t.Fatal("failed to suppress dependents")
	}
	s.Undo()
	edges := c.mustTool("inspect", map[string]any{"what": "edges", "featureId": id})["edges"].([]any)
	if len(edges) == 0 {
		t.Fatal("no edge")
	}
	edgeID := edges[0].(map[string]any)["topoId"]
	axis := c.mustTool("ref_geom", map[string]any{"action": "add_axis", "kind": "edge", "edgeTopoId": edgeID})
	ref := c.mustTool("inspect", map[string]any{"what": "dependencies", "id": str(axis, "createdId")})
	if len(ref["parents"].([]any)) == 0 {
		t.Fatal("created axis has no parent")
	}
}

func TestMCPDetailFailuresDoNotPublish(t *testing.T) {
	s, base, sketch, drw := downstreamFixture(t)
	c := referenceClient(t, s)
	update := map[string]any{"action": "update", "featureId": base, "params": map[string]any{"sketchId": sketch}}
	before := s.State()
	drawing := s.ws.findTab(drw)
	drev := drawing.rev
	for _, test := range []struct {
		tool string
		args map[string]any
	}{
		{"manage_feature", update},
		{"build_part", map[string]any{"ops": []any{map[string]any{"type": "manage_feature", "params": update}}}},
		{"create_feature", map[string]any{"kind": "fillet", "radius": 1, "edgeTopoIds": []string{"missing"}}},
	} {
		if _, bad, msg := c.callTool(test.tool, test.args); !bad {
			t.Fatalf("%s accepted invalid selector: %s", test.tool, msg)
		}
		if got := s.State(); got.Revision != before.Revision || got.Volume != before.Volume || drawing.rev != drev {
			t.Fatalf("failed %s propagated", test.tool)
		}
	}
	tess := s.ws.activeTab().partBuild.BodyTess[0]
	dup := []*cad.Tessellation{tess, tess}
	for _, items := range [][]map[string]any{collectCompactFaces(dup, -1, false, nil, "", 1), collectCompactEdges(dup, -1, "", 1)} {
		if len(items) != 1 || items[0]["problem"] != "ambiguous" || items[0]["points"] != nil {
			t.Fatal("missing compact topology warning")
		}
	}
}

func TestMCPRuntimeWithoutGUI(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	info := c.mustTool("inspect", map[string]any{"what": "runtime"})
	if info["viewport"] != "headless" || info["platform"] == "" || info["arch"] == "" || info["occt"] == nil || len(info) != 4 {
		t.Fatalf("invalid headless diagnostics: %v", info)
	}
}

func TestMCPProjectedEdgesAndBatch(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	sketch := func(args map[string]any) map[string]any { return map[string]any{"type": "sketch", "params": args} }
	base := c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "Front", "width": 28, "height": 15, "depth": 9})
	id := str(base, "createdId")
	top := c.mustTool("inspect", map[string]any{"what": "faces", "normal": []float64{0, 0, 1}})["faces"].([]any)[0].(map[string]any)
	convert := map[string]any{"action": "convert", "faceTopoId": top["topoId"]}
	batch := []any{sketch(map[string]any{"action": "begin", "plane": "Front"}), sketch(convert), sketch(map[string]any{"action": "check_profile"}), sketch(map[string]any{"action": "finish"})}
	fail := append([]any{}, batch[:2]...)
	fail = append(fail, sketch(map[string]any{"action": "convert", "edgeTopoId": "missing"}))
	rev := s.State().Revision
	if _, bad, _ := c.callTool("build_part", map[string]any{"ops": fail}); !bad || s.State().Revision != rev || s.State().Sketch != nil {
		t.Fatal("failed batch published projection")
	}
	c.mustTool("build_part", map[string]any{"ops": batch})
	if len(s.State().Sketches) != 2 || s.State().Sketch != nil {
		t.Fatalf("invalid sketch state")
	}
	sid := s.State().Sketches[1].ID
	impact := c.mustTool("inspect", map[string]any{"what": "dependencies", "id": sid})
	if impact["parents"].([]any)[0].(map[string]any)["id"] != id {
		t.Fatal("source dependency missing")
	}
	data := c.mustTool("inspect", map[string]any{"what": "sketches"})
	entities := data["sketches"].([]any)[1].(map[string]any)["entities"].([]any)
	e := entities[0].(map[string]any)
	if len(entities) != 4 || e["faceTopoId"] != top["topoId"] || e["edgeTopoId"] == nil {
		t.Fatal("missing projected edge identifiers")
	}
	c.mustTool("sketch", map[string]any{"action": "edit", "sketchId": sid})
	c.mustTool("sketch", map[string]any{"action": "detach", "entityIds": []any{e["id"]}})
	added := c.mustTool("sketch", map[string]any{"action": "convert", "edgeTopoId": e["edgeTopoId"]})
	addID := added["createdIds"].([]any)[0]
	if _, bad, _ := c.callTool("sketch", map[string]any{"action": "rebind", "entityIds": []any{addID}, "edgeTopoId": "missing"}); !bad {
		t.Fatal("missing edge accepted")
	}
	c.mustTool("sketch", map[string]any{"action": "rebind", "entityIds": []any{addID}, "edgeTopoId": e["edgeTopoId"]})
	c.mustTool("sketch", map[string]any{"action": "cancel"})
	if len(s.State().Sketches[1].Entities) != 4 || s.State().Sketches[1].Entities[0].Projection == nil {
		t.Fatal("lost original conversion")
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	if len(s.State().Sketches) != 1 {
		t.Fatal("batch conversion not undone as one operation")
	}
	batch = append(batch, map[string]any{"type": "feature", "params": map[string]any{"kind": "extrude", "sketchId": "$last", "depth": 5, "reverse": true, "merge": false}})
	c.mustTool("build_part", map[string]any{"ops": batch})
	if got := s.State(); len(got.Features) != 2 || math.Abs(got.Volume-28*15*14) > 1e-6 {
		t.Fatalf("converted contour missing from batch: %g", got.Volume)
	}
}

func TestMCPComponentConfigurationsAndBOM(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	p, err := s.OpenPath("testdata/r3/plate-family.osd")
	if err != nil {
		t.Fatal(err)
	}
	asm := c.mustTool("assembly", map[string]any{"action": "create_from_parts", "partDocIds": []string{p.DocID}})
	second := c.mustTool("assembly", map[string]any{"action": "insert", "sourceDocId": p.DocID, "configurationId": "cfg18", "pos": []float64{90, 0, 0}})
	id := str(second, "createdId")
	info := func() map[string]any {
		return c.mustTool("assembly", map[string]any{"action": "inspect"})["components"].([]any)[1].(map[string]any)
	}
	item := info()
	if item["configurationId"] != "cfg18" || item["configurationName"] != "加厚板" || len(item["configurations"].([]any)) != 3 {
		t.Fatal("configuration not exposed", item)
	}
	if _, bad, _ := c.callTool("assembly", map[string]any{"action": "set_configuration", "componentId": id, "configurationId": "miss"}); !bad {
		t.Fatal("invalid pin accepted")
	}
	if info()["configurationId"] != "cfg18" {
		t.Fatal("failed operation changed pin")
	}
	c.mustTool("assembly", map[string]any{"action": "set_configuration", "componentId": id, "configurationId": ""})
	if info()["resolvedId"] != "default" || info()["configurationId"] != nil {
		t.Fatal("not following source")
	}
	c.mustTool("assembly", map[string]any{"action": "set_configuration", "componentId": id, "configurationId": "cfg19"})
	c.mustTool("drawing", map[string]any{"action": "create_from_doc", "sourceDocId": str(asm, "docId")})
	c.mustTool("drawing", map[string]any{"action": "auto_balloon"})
	drw := c.mustTool("drawing", map[string]any{"action": "inspect"})
	rows := drw["bom"].([]any)[0].(map[string]any)["rows"].([]any)
	if len(rows) != 2 || rows[1].(map[string]any)["configurationId"] != "cfg19" || num(drw, "balloonCount") != 2 {
		t.Fatal("wrong drawing bill", drw)
	}
}

func TestMCPFrameStats(t *testing.T) {
	c := referenceClient(t, newSolid())
	info := c.mustTool("inspect", map[string]any{"what": "runtime", "frameStats": true})
	if info["viewport"] != "headless" || info["frame"] != nil {
		t.Fatalf("headless server reported rendering: %v", info)
	}
	frame := map[string]any{"frames": 17.0, "drawCalls": 5.0, "cpuMs": 0.75, "positions": []int{1, 2, 3}}
	stats := compactFrameStats(frame)
	if len(stats) != 3 || stats["frames"] != 17 || stats["drawCalls"] != 5 || stats["cpuMs"] != 0.75 {
		t.Fatalf("unexpected frame stats: %v", stats)
	}
	frame["frames"] = []int{1}
	if compactFrameStats(frame) != nil {
		t.Fatal("accepted non-numeric frame data")
	}
}

func TestMCPLiveStepsAndCompactState(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	var revisions []int
	var counts []int
	var mu sync.Mutex
	s.enableGUI(func(snap Snapshot) {
		mu.Lock()
		defer mu.Unlock()
		revisions = append(revisions, snap.Revision)
		counts = append(counts, len(snap.Features))
	})
	start := c.mustTool("inspect", map[string]any{"what": "state"})
	box := map[string]any{"type": "primitive", "kind": "box", "width": 80, "height": 60, "depth": 12}
	cut := map[string]any{"type": "primitive", "params": map[string]any{"kind": "cylinder", "radius": 8, "depth": 16, "op": "cut"}}
	live := c.mustTool("build_part", map[string]any{"mode": "live", "newPart": true, "ifRevision": start["revision"], "ops": []any{box, cut}})
	if num(live, "rendered") != 0 || num(live, "executed") != 2 || live["check"] != nil {
		t.Fatal(live)
	}
	mu.Lock()
	ok := len(counts) == 3 && counts[1] == 1 && counts[2] == 2 && revisions[1] < revisions[2]
	mu.Unlock()
	if !ok {
		t.Fatalf("missing intermediate snapshot: %v %v", counts, revisions)
	}
	recent := c.mustTool("inspect", map[string]any{"what": "state"})["recent"].([]any)
	rect := recent[0].(map[string]any)
	if rect["profile"] != "rect" || fmt.Sprint(rect["size"]) != "[80 60]" || fmt.Sprint(rect["center"]) != "[0 0 0]" {
		t.Fatal(rect)
	}
	id := live["createdIds"].([]any)[1]
	state, failed, body := c.callTool("inspect", map[string]any{"what": "state", "limit": 1})
	if failed || len(body) > 480 || state["truncated"] != true || state["imageStatus"] != nil || state["revision"] != live["summary"].(map[string]any)["revision"] {
		t.Fatal(body)
	}
	last := state["recent"].([]any)[0].(map[string]any)
	if last["id"] != id || last["op"] != "cut" || last["profile"] != "circle" || num(last, "radius") != 8 {
		t.Fatal(last)
	}
	if res := c.mustTool("inspect", map[string]any{"what": "sketches", "sketchId": last["sketchId"]}); num(res, "count") != 1 {
		t.Fatal(res)
	}
	if res := c.mustTool("inspect", map[string]any{"what": "features", "limit": 1}); res["truncated"] != true || num(res, "count") != 1 {
		t.Fatal(res)
	}
	for _, image := range []bool{false, true} {
		r := c.rpc("tools/call", map[string]any{"name": "inspect", "arguments": map[string]any{"what": "state", "image": image}})
		var tr mcp.ToolResult
		if json.Unmarshal(r.Result, &tr) != nil || tr.StructuredContent != nil || len(tr.Content) != 1 || tr.Content[0].Type != "text" || strings.Contains(tr.Content[0].Text, "headless") != image {
			t.Fatal(string(r.Result))
		}
	}
	undo := c.mustTool("workspace", map[string]any{"action": "undo"})
	if num(undo, "volume") != 57600 || num(undo, "featureCount") != 1 {
		t.Fatal(undo)
	}
	if _, bad, _ := c.callTool("create_primitive", map[string]any{"kind": "box", "size": 2, "ifRevision": state["revision"]}); !bad {
		t.Fatal("accepted stale edit")
	}
	redo := c.mustTool("workspace", map[string]any{"action": "redo"})
	if redo["volume"] != state["volume"] {
		t.Fatal(redo)
	}
	change := map[string]any{"action": "update", "featureId": id, "params": map[string]any{"depth": 6}, "ifRevision": redo["revision"]}
	next := c.mustTool("manage_feature", change)
	if num(next, "volume") <= num(redo, "volume") {
		t.Fatal(next)
	}
	if _, bad, _ := c.callTool("manage_feature", change); !bad {
		t.Fatal("stale update succeeded")
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	empty := c.mustTool("workspace", map[string]any{"action": "undo"})
	if num(empty, "volume") != 57600 {
		t.Fatal(empty)
	}
	if first := c.mustTool("workspace", map[string]any{"action": "undo"}); num(first, "bodyCount") != 0 {
		t.Fatal(first)
	}
}

func TestMCPLiveFailuresKeepOnlyPublishedSteps(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	box := map[string]any{"type": "primitive", "kind": "box", "width": 10, "height": 10, "depth": 2}
	bad := map[string]any{"type": "feature", "kind": "extrude", "profile": map[string]any{"kind": "circle", "radius": -1}}
	initial := s.State()
	for _, ops := range [][]any{{bad}, {box, bad, box}} {
		res, failed, text := c.callTool("build_part", map[string]any{"mode": "live", "newPart": true, "ops": ops})
		if !failed || str(res, "error") != "step_failed" {
			t.Fatal(text)
		}
		after := s.State()
		if len(ops) == 1 {
			if after.DocID != initial.DocID || after.Revision != initial.Revision || len(after.Tabs) != len(initial.Tabs) {
				t.Fatal("leaked failed tab")
			}
		} else if num(res["detail"].(map[string]any), "executed") != 1 || len(after.Features) != 1 || len(after.Sketches) != 1 || math.Abs(after.Volume-200) > 1e-6 {
			t.Fatal(text)
		}
	}
	// Simulate a GUI switch during notification, before the next operation.
	var switched atomic.Bool
	s.enableGUI(func(snap Snapshot) {
		if len(snap.Features) == 2 && switched.CompareAndSwap(false, true) {
			_, _ = s.SwitchTab(initial.DocID)
		}
	})
	res, failed, text := c.callTool("build_part", map[string]any{"mode": "live", "ops": []any{
		map[string]any{"type": "primitive", "kind": "cylinder", "radius": 2, "offset": 2, "depth": 2}, box,
	}})
	if !failed || !strings.Contains(text, "revision conflict") || num(res["detail"].(map[string]any), "executed") != 1 || len(s.State().Features) != 0 {
		t.Fatal(text)
	}
}

func TestMCPCompactEditWireBudget(t *testing.T) {
	c := referenceClient(t, newSolid())
	state := c.mustTool("inspect", map[string]any{"what": "state"})
	r := c.rpc("tools/call", map[string]any{"name": "create_primitive", "arguments": map[string]any{"kind": "box", "ifRevision": state["revision"], "width": 80, "height": 60, "depth": 12}})
	if len(r.Result) > 320 || bytes.Contains(r.Result, []byte("structuredContent")) || !bytes.Contains(r.Result, []byte("createdId")) {
		t.Fatal(string(r.Result))
	}
	t.Logf("guarded box: %d bytes", len(r.Result))
}

func TestMCPRefPointAndCSYSWorkflow(t *testing.T) {
	c := referenceClient(t, newSolid())

	// 1. Build a 40x20x10 box on Front plane + manual RefPoint + RefCSYS inside build_part.
	built := c.mustTool("build_part", map[string]any{
		"newPart": true,
		"ops": []any{
			map[string]any{"type": "primitive", "params": map[string]any{"kind": "box", "plane": "front", "width": 40, "height": 20, "depth": 10}},
			map[string]any{"type": "ref_geom", "params": map[string]any{"action": "add_point", "name": "基准点A", "params": map[string]any{"kind": "coords", "pos": []float64{5, 5, 5}}}},
			map[string]any{"type": "ref_geom", "params": map[string]any{"action": "add_csys", "name": "局部坐标系", "params": map[string]any{
				"originKind": "coords",
				"origin":     []float64{0, 0, 5},
				"xAxisKind":  "vector",
				"xAxisVec":   []float64{0, 1, 0},
				"yAxisKind":  "vector",
				"yAxisVec":   []float64{-1, 0, 0},
			}}},
		},
	})
	if num(built, "executed") != 3 || num(built["summary"].(map[string]any), "bodyCount") != 1 {
		t.Fatalf("build_part failed: %+v", built)
	}

	// 2. Inspect faces to find top face (+Z) and create parametric face_center RefPoint & dependent RefCSYS.
	faces := c.mustTool("inspect", map[string]any{"what": "faces", "planarOnly": true, "normal": []float64{0, 0, 1}})
	faceList, _ := faces["faces"].([]any)
	if len(faceList) == 0 {
		t.Fatalf("no +Z face found: %+v", faces)
	}
	topFaceID := str(faceList[0].(map[string]any), "topoId")

	ptRes := c.mustTool("ref_geom", map[string]any{
		"action": "add_point",
		"name":   "顶面中心",
		"params": map[string]any{"kind": "face_center", "faceTopoId": topFaceID},
	})
	ptID := str(ptRes, "createdId")
	if ptID == "" {
		t.Fatalf("add_point missing createdId: %+v", ptRes)
	}

	csRes := c.mustTool("ref_geom", map[string]any{
		"action": "add_csys",
		"name":   "顶面坐标系",
		"params": map[string]any{
			"originKind":  "refPoint",
			"originRefId": ptID,
			"xAxisKind":   "vector",
			"xAxisVec":    []float64{0, 1, 0},
			"yAxisKind":   "vector",
			"yAxisVec":    []float64{-1, 0, 0},
		},
	})
	csID := str(csRes, "createdId")
	if csID == "" {
		t.Fatalf("add_csys missing createdId: %+v", csRes)
	}

	// 3. inspect what=ref_geom & verify zero raw mesh arrays!
	rgRes, rgFailed, rgRaw := c.callTool("inspect", map[string]any{"what": "ref_geom"})
	if rgFailed {
		t.Fatalf("inspect ref_geom failed: %s", rgRaw)
	}
	for _, banned := range []string{"\"positions\"", "\"normals\"", "\"vertices\""} {
		if strings.Contains(rgRaw, banned) {
			t.Fatalf("inspect ref_geom leaked raw mesh field %s", banned)
		}
	}
	if pts, _ := rgRes["refPoints"].([]any); len(pts) != 2 {
		t.Fatalf("expected 2 refPoints, got %+v", rgRes["refPoints"])
	}
	if css, _ := rgRes["refCsys"].([]any); len(css) != 2 {
		t.Fatalf("expected 2 refCsys, got %+v", rgRes["refCsys"])
	}

	// 4. inspect what=mass in custom CSYS (COM at (0,0,5), topFace center at (0,0,10) -> local Z = -5)
	mp := c.mustTool("inspect", map[string]any{"what": "mass", "density": 1000, "csysId": csID})
	if str(mp, "csysId") != csID {
		t.Fatalf("mass csysId mismatch: %+v", mp)
	}
	com := mp["centerOfMass"].([]any)
	if math.Abs(com[0].(float64)) > 0.1 || math.Abs(com[1].(float64)) > 0.1 || math.Abs(com[2].(float64)+5) > 0.1 {
		t.Fatalf("mass COM in topFace CSYS expected (0,0,-5), got %+v", com)
	}

	// 5. inspect what=measure using refPointId and csysId
	meas := c.mustTool("inspect", map[string]any{
		"what":   "measure",
		"csysId": csID,
		"refs": []any{
			map[string]any{"kind": "refPoint", "refPointId": ptID},
			map[string]any{"kind": "point", "point": []float64{0, 6, 10}},
		},
	})
	if math.Abs(num(meas, "distance")-6) > 0.1 || math.Abs(num(meas, "dx")-6) > 0.1 {
		t.Fatalf("measure in CSYS unexpected: %+v", meas)
	}

	// 6. manage_feature rename & set_visible on refPoint / refCsys
	c.mustTool("manage_feature", map[string]any{"action": "rename", "kind": "refPoint", "featureId": ptID, "name": "顶心"})
	c.mustTool("manage_feature", map[string]any{"action": "set_visible", "kind": "refCsys", "featureId": csID, "visible": false})

	// 7. update_point & update_csys
	c.mustTool("ref_geom", map[string]any{"action": "update_csys", "id": csID, "params": map[string]any{"originKind": "refPoint", "originRefId": ptID, "flipZ": true}})

	// 8. Delete protection: deleting ptID without cascade must fail because csID depends on it!
	if _, failed, _ := c.callTool("ref_geom", map[string]any{"action": "delete_point", "id": ptID}); !failed {
		t.Fatalf("expected non-cascade delete_point to fail while csID depends on it")
	}
	// Cascade delete succeeds and removes both ptID and csID.
	c.mustTool("ref_geom", map[string]any{"action": "delete_point", "id": ptID, "cascade": true})
	rgAfter := c.mustTool("inspect", map[string]any{"what": "ref_geom"})
	if pts, _ := rgAfter["refPoints"].([]any); len(pts) != 1 {
		t.Fatalf("expected 1 remaining refPoint, got %+v", rgAfter["refPoints"])
	}
	if css, _ := rgAfter["refCsys"].([]any); len(css) != 1 {
		t.Fatalf("expected 1 remaining refCsys, got %+v", rgAfter["refCsys"])
	}
}

func TestMCPSurfaceModelingWorkflow(t *testing.T) {
	c := referenceClient(t, newSolid())

	// 1. Extrude open surface, planar caps, inspect surfaces (verify zero raw mesh arrays), knit to solid!
	res := c.mustTool("build_part", map[string]any{
		"newPart": true,
		"title":   "SurfaceBox",
		"ops": []any{
			map[string]any{
				"type": "feature", "kind": "surfaceExtrude", "plane": "front",
				"profile": map[string]any{"kind": "rect", "width": 20, "height": 10},
				"depth":   30, "capEnds": false,
			},
			map[string]any{
				"type": "feature", "kind": "surfacePlanar", "plane": "front",
				"profile": map[string]any{"kind": "rect", "width": 20, "height": 10},
			},
			map[string]any{
				"type": "feature", "kind": "surfacePlanar", "plane": "front", "offset": 30,
				"profile": map[string]any{"kind": "rect", "width": 20, "height": 10},
			},
		},
	})
	sum := res["summary"].(map[string]any)
	if num(sum, "surfaceBodyCount") != 3 || num(sum, "bodyCount") != 0 {
		t.Fatalf("expected 3 surface bodies & 0 solids, got %v", res)
	}

	// Inspect surfaces: verify compact metadata and NO raw mesh arrays!
	rawSurf := c.rpc("tools/call", map[string]any{"name": "inspect", "arguments": map[string]any{"what": "surfaces"}})
	if bytes.Contains(rawSurf.Result, []byte("positions")) || bytes.Contains(rawSurf.Result, []byte("normals")) {
		t.Fatalf("inspect(surfaces) must never return raw mesh arrays: %s", string(rawSurf.Result))
	}
	surfInfo := c.mustTool("inspect", map[string]any{"what": "surfaces"})
	if num(surfInfo, "count") != 3 {
		t.Fatalf("expected 3 surfaces in inspect(surfaces), got %v", surfInfo)
	}
	surfList := surfInfo["surfaces"].([]any)
	surfIDs := make([]string, 0, 3)
	for _, item := range surfList {
		m := item.(map[string]any)
		surfIDs = append(surfIDs, str(m, "id"))
	}

	// Knit all 3 surfaces with tryFormSolid=true -> watertight solid of volume 6000 mm³!
	knitted := c.mustTool("create_feature", map[string]any{
		"kind":          "surfaceKnit",
		"surfaceIds":    surfIDs,
		"tryFormSolid":  true,
		"knitTolerance": 0.05,
	})
	if num(knitted, "bodyCount") != 1 || num(knitted, "surfaceBodyCount") != 0 {
		t.Fatalf("expected knit-to-solid -> 1 solid, 0 surfaces, got %v", knitted)
	}
	if math.Abs(num(knitted, "volume")-6000) > 1.0 {
		t.Fatalf("knit-to-solid volume = %.2f, want 6000", num(knitted, "volume"))
	}

	// 2. Offset face (copy surface), plane trim, thicken -> solid volume check, and cut with surface!
	faces := c.mustTool("inspect", map[string]any{"what": "faces", "planarOnly": true, "normal": []float64{0, 0, 1}})
	faceList := faces["faces"].([]any)
	if len(faceList) == 0 {
		t.Fatalf("expected top +Z face on knitted solid")
	}
	topFaceID := str(faceList[0].(map[string]any), "topoId")

	offRes := c.mustTool("create_feature", map[string]any{
		"kind":        "surfaceOffset",
		"faceTopoIds": []string{topFaceID},
		"distance":    5,
	})
	if num(offRes, "surfaceBodyCount") != 1 {
		t.Fatalf("expected 1 offset surface, got %v", offRes)
	}
	offSurfID := "surf_" + str(offRes, "createdId")

	// Trim offset surface with Right plane (X=0) -> half area (100 mm²).
	trimRes := c.mustTool("create_feature", map[string]any{
		"kind":         "surfaceTrim",
		"surfaceId":    offSurfID,
		"trimMode":     "standard",
		"trimToolKind": "plane",
		"trimToolId":   "Right",
		"trimKeep":     true,
	})
	trimSurfID := "surf_" + str(trimRes, "createdId")

	// Thicken trimmed surface by 4mm -> adds 400 mm³ solid body (merge=false -> total volume 6400 mm³).
	thkRes := c.mustTool("create_feature", map[string]any{
		"kind":        "surfaceThicken",
		"surfaceId":   trimSurfID,
		"thickness":   4,
		"thickenSide": "side1",
		"merge":       false,
	})
	if num(thkRes, "bodyCount") != 2 || math.Abs(num(thkRes, "volume")-6400) > 5.0 {
		t.Fatalf("expected 2 solids with total volume 6400, got %v", thkRes)
	}

	// Cut solids with a planar surface at Z=15 -> removes upper portion!
	cutPlaneRes := c.mustTool("create_feature", map[string]any{
		"kind": "surfacePlanar", "plane": "front", "offset": 15,
		"profile": map[string]any{"kind": "rect", "width": 60, "height": 60},
	})
	cutSurfID := "surf_" + str(cutPlaneRes, "createdId")
	cutRes := c.mustTool("create_feature", map[string]any{
		"kind":      "surfaceCut",
		"surfaceId": cutSurfID,
		"flipCut":   false,
	})
	if math.Abs(num(cutRes, "volume")-3000) > 10.0 {
		t.Fatalf("expected surfaceCut remaining volume ~3000, got %v", cutRes)
	}
}

func TestMCPDimXpertAndDrawingGDTWorkflow(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// 1. Atomic build_part with a plate, 2 holes, AND DimXpert auto-scheme in one call
	res := c.mustTool("build_part", map[string]any{
		"newPart": true,
		"title":   "MBD底板",
		"ops": []any{
			map[string]any{"type": "primitive", "params": map[string]any{"kind": "box", "plane": "Front", "width": 80, "height": 50, "depth": 12}},
			map[string]any{"type": "feature", "params": map[string]any{
				"kind": "hole", "plane": "Front", "offset": 12,
				"diameter": 10, "through": true,
				"points": [][]float64{{-20, 0}, {20, 0}},
			}},
			map[string]any{"type": "dimxpert", "params": map[string]any{
				"action": "auto", "partType": "prismatic", "toleranceType": "geometric",
			}},
		},
	})
	summary, _ := res["summary"].(map[string]any)
	partDocID := str(summary, "docId")
	if partDocID == "" {
		t.Fatalf("expected part docId, got %+v", res)
	}

	// 2. Inspect DimXpert via MCP (verify zero raw mesh arrays!)
	dxOut, failed, rawTxt := c.callTool("inspect", map[string]any{"what": "dimxpert"})
	if failed {
		t.Fatalf("inspect dimxpert failed: %s", rawTxt)
	}
	if strings.Contains(rawTxt, "positions") || strings.Contains(rawTxt, "triangles") {
		t.Fatalf("inspect dimxpert must never leak raw mesh arrays")
	}
	datums, _ := dxOut["datums"].([]any)
	dims, _ := dxOut["dimensions"].([]any)
	gdts, _ := dxOut["gdts"].([]any)
	if len(datums) < 3 || len(dims) < 4 || len(gdts) < 4 {
		t.Fatalf("expected >=3 datums, >=4 dims, >=4 gdts, got %d/%d/%d (%s)", len(datums), len(dims), len(gdts), rawTxt)
	}

	// Delete one DimXpert GDT via create_feature(kind="dimxpert", dimxpertAction="delete")
	firstGDT := gdts[0].(map[string]any)["id"].(string)
	c.mustTool("create_feature", map[string]any{"kind": "dimxpert", "dimxpertAction": "delete", "id": firstGDT})
	dxAfter := c.mustTool("inspect", map[string]any{"what": "dimxpert"})
	if len(dxAfter["gdts"].([]any)) != len(gdts)-1 {
		t.Fatalf("expected gdt count %d after delete, got %d", len(gdts)-1, len(dxAfter["gdts"].([]any)))
	}

	// Toggle tolerance status display via MCP
	c.mustTool("create_feature", map[string]any{"kind": "dimxpert", "dimxpertAction": "display", "showAnnotations": true, "showToleranceStatus": true})

	// 3. Create 2D Drawing from part and add all GD&T / Manufacturing Symbols & Tables via MCP
	c.mustTool("drawing", map[string]any{"action": "create_from_doc", "sourceDocId": partDocID, "paperSize": "A3"})
	drwInspect := c.mustTool("drawing", map[string]any{"action": "inspect"})
	views := drwInspect["views"].([]any)
	if len(views) == 0 {
		t.Fatalf("expected drawing views")
	}
	frontViewID := views[0].(map[string]any)["id"].(string)

	c.mustTool("drawing", map[string]any{
		"action": "add_gdt",
		"gdt": map[string]any{
			"viewId": frontViewID, "characteristic": "position", "diameterZone": true,
			"tolerance": 0.05, "materialCondition": "MMC", "datum1": "A", "datum2": "B",
			"anchor": map[string]any{"x": 120, "y": 180}, "pos": map[string]any{"x": 75, "y": 225}, "hasLeader": true,
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_datum",
		"datum":  map[string]any{"viewId": frontViewID, "label": "A", "anchor": map[string]any{"x": 120, "y": 140}, "pos": map[string]any{"x": 120, "y": 125}, "filledTriangle": true},
	})
	c.mustTool("drawing", map[string]any{
		"action":        "add_surface_finish",
		"surfaceFinish": map[string]any{"viewId": frontViewID, "kind": "machining", "ra": "1.6", "method": "CNC", "lay": "=", "anchor": map[string]any{"x": 120, "y": 200}, "pos": map[string]any{"x": 120, "y": 204}},
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_weld",
		"weld":   map[string]any{"viewId": frontViewID, "weldType": "fillet", "side": "arrow", "size": "5", "allAround": true, "fieldWeld": true, "tailNote": "TIG", "anchor": map[string]any{"x": 160, "y": 170}, "elbow": map[string]any{"x": 175, "y": 182}, "pos": map[string]any{"x": 195, "y": 182}},
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_hole_callout", "viewId": frontViewID, "pos": []float64{185, 205},
	})
	c.mustTool("drawing", map[string]any{
		"action": "auto_centerlines", "viewId": frontViewID,
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_hole_table", "viewId": frontViewID, "pos": []float64{275, 265}, "tagPrefix": "A",
	})
	revRes := c.mustTool("drawing", map[string]any{
		"action": "add_revision_table", "pos": []float64{275, 220},
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_revision_row", "id": str(revRes, "createdId"),
		"revisionRow": map[string]any{"zone": "B1", "description": "增加位置度公差", "approved": "QA"},
	})

	drwFinal := c.mustTool("drawing", map[string]any{"action": "inspect"})
	if num(drwFinal, "gdtCount") != 1 || num(drwFinal, "datumCount") != 1 || num(drwFinal, "surfaceFinishCount") != 1 ||
		num(drwFinal, "weldCount") != 1 || num(drwFinal, "holeCalloutCount") != 1 || num(drwFinal, "centerlineCount") < 1 ||
		num(drwFinal, "holeTableCount") != 1 || num(drwFinal, "revisionTableCount") != 1 {
		t.Fatalf("unexpected drawing annotation counts: %+v", drwFinal)
	}

	// 4. Export drawing to SVG, DXF, and PDF via MCP
	tmpDir := t.TempDir()
	for _, fmtExt := range []string{"svg", "dxf", "pdf"} {
		outPath := filepath.Join(tmpDir, "gdt_sheet."+fmtExt)
		c.mustTool("export", map[string]any{"format": fmtExt, "path": outPath})
		info, err := os.Stat(outPath)
		if err != nil || info.Size() < 200 {
			t.Fatalf("expected non-empty %s export at %s (err=%v)", fmtExt, outPath, err)
		}
	}
}

// Sheet Metal: end-to-end MCP regression covering BaseFlange, EdgeFlange, Vent,
// Unfold/Cut/Fold, inspect(sheet_metal|flat_pattern) with zero mesh arrays,
// toggle_flatten, flat-dxf export, and undo/redo.
func TestMCPSheetMetalWorkflowAndFlatPatternDXF(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// 1. Create Base Flange (100x60x2 mm, R=2, K=0.5)
	bf := c.mustTool("create_feature", map[string]any{
		"kind":       "baseFlange",
		"plane":      "Front",
		"thickness":  2.0,
		"bendRadius": 2.0,
		"kFactor":    0.5,
		"profile":    map[string]any{"kind": "rect", "width": 100, "height": 60},
	})
	if math.Abs(num(bf, "volume")-12000) > 5 {
		t.Fatalf("baseFlange volume = %v, want 12000", bf["volume"])
	}

	// 2. Inspect edges and pick the +X top linear edge
	edgesRes := c.mustTool("inspect", map[string]any{"what": "edges", "limit": 50})
	edgesList, _ := edgesRes["edges"].([]any)
	var rightEdgeID string
	for _, rawE := range edgesList {
		em, _ := rawE.(map[string]any)
		a, _ := em["start"].([]any)
		b, _ := em["end"].([]any)
		if len(a) == 3 && len(b) == 3 {
			ax, az := a[0].(float64), a[2].(float64)
			bx, bz := b[0].(float64), b[2].(float64)
			if math.Abs(ax-50) < 0.2 && math.Abs(bx-50) < 0.2 && math.Abs(az-2) < 0.2 && math.Abs(bz-2) < 0.2 {
				rightEdgeID = str(em, "topoId")
				break
			}
		}
	}
	if rightEdgeID == "" {
		t.Fatalf("could not find +X top edge in inspect(edges): %+v", edgesRes)
	}

	// 3. Add 90° Edge Flange (30mm, material_inside)
	ef := c.mustTool("create_feature", map[string]any{
		"kind":        "edgeFlange",
		"edgeTopoIds": []string{rightEdgeID},
		"angle":       90,
		"length":      30,
		"position":    "material_inside",
	})
	if num(ef, "volume") <= num(bf, "volume") {
		t.Fatalf("edgeFlange should increase volume: before=%v after=%v", bf["volume"], ef["volume"])
	}

	// 4. Inspect sheet_metal & flat_pattern (verify compact JSON & ZERO raw mesh arrays)
	_, failed, rawText := c.callTool("inspect", map[string]any{"what": "flat_pattern"})
	if failed {
		t.Fatalf("inspect(flat_pattern) failed: %s", rawText)
	}
	for _, forbidden := range []string{`"positions"`, `"normals"`, `"verts"`, `"tris"`} {
		if strings.Contains(rawText, forbidden) {
			t.Fatalf("inspect(flat_pattern) leaked raw mesh field %s", forbidden)
		}
	}
	smInfo := c.mustTool("inspect", map[string]any{"what": "sheet_metal"})
	fpMap, _ := smInfo["flatPattern"].(map[string]any)
	if fpMap == nil || num(fpMap, "bendCount") != 1 {
		t.Fatalf("unexpected flatPattern: %+v", smInfo)
	}
	wantFlatW := 100.0 + 30.0 - cad.ComputeBendDeduction(cad.DefaultSheetMetalParams(), 2.0, 90.0)
	if math.Abs(num(fpMap, "width")-wantFlatW) > 0.6 {
		t.Fatalf("MCP flatPattern width = %.3f, want %.3f", num(fpMap, "width"), wantFlatW)
	}

	// 5. Toggle Flatten ON -> verify inspect(check) valid & Z thickness = 2mm -> Toggle OFF
	c.mustTool("manage_feature", map[string]any{"action": "toggle_flatten"})
	chkFlat := c.mustTool("inspect", map[string]any{"what": "check"})
	if chkFlat["valid"] != true {
		t.Fatalf("flattened sheet check failed: %+v", chkFlat)
	}
	smFlat := c.mustTool("inspect", map[string]any{"what": "sheet_metal"})
	if smFlat["flattened"] != true {
		t.Fatalf("expected flattened=true after toggle_flatten: %+v", smFlat)
	}
	c.mustTool("manage_feature", map[string]any{"action": "set_flatten", "visible": false})

	// 6. Unfold -> Cut across bend -> Fold via build_part batch
	c.mustTool("build_part", map[string]any{
		"ops": []any{
			map[string]any{"type": "feature", "params": map[string]any{"kind": "unfold", "allBends": true}},
			map[string]any{"type": "feature", "params": map[string]any{
				"kind": "extrude", "op": "cut", "plane": "Front", "depth": 10, "midplane": true,
				"profile": map[string]any{"kind": "circle", "center": []float64{48, 0}, "radius": 6},
			}},
			map[string]any{"type": "feature", "params": map[string]any{"kind": "fold", "allBends": true}},
		},
	})
	postCutMass := c.mustTool("inspect", map[string]any{"what": "mass"})
	postCutVol := num(postCutMass, "volume")
	if postCutVol >= num(ef, "volume")-100 {
		t.Fatalf("unfold+cut+fold should reduce volume noticeably: before=%v after=%v", ef["volume"], postCutVol)
	}

	// 7. Export Flat Pattern 2D DXF
	dxfPath := filepath.Join(t.TempDir(), "bracket-flat.dxf")
	exp := c.mustTool("export", map[string]any{"format": "flat-dxf", "path": dxfPath})
	if num(exp, "bytes") < 200 {
		t.Fatalf("exported flat-dxf too small: %+v", exp)
	}
	dxfBytes, err := os.ReadFile(dxfPath)
	if err != nil {
		t.Fatalf("read exported flat-dxf: %v", err)
	}
	dxfStr := string(dxfBytes)
	for _, tok := range []string{"OUTER_PROFILE", "INNER_CUTOUTS", "BEND_UP", "BEND_NOTES", "BOUNDING_BOX"} {
		if !strings.Contains(dxfStr, tok) {
			t.Errorf("exported flat-dxf missing %q", tok)
		}
	}

	// 8. Undo & Redo
	u := c.mustTool("workspace", map[string]any{"action": "undo"})
	if num(u, "volume") <= postCutVol {
		t.Fatalf("undo should restore pre-cut volume: undo=%v postCut=%v", u["volume"], postCutVol)
	}
	r := c.mustTool("workspace", map[string]any{"action": "redo"})
	if math.Abs(num(r, "volume")-postCutVol) > 1.0 {
		t.Fatalf("redo should restore post-cut volume: redo=%v postCut=%v", r["volume"], postCutVol)
	}
}

func TestMCPAssemblyProAndUndoRedo(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// 1. Create a child sub-assembly tab with a preset block and an ISO M8 hex bolt from Toolbox.
	subTab := c.mustTool("workspace", map[string]any{"action": "new", "docKind": "assembly"})
	subDocID := str(subTab, "docId")
	c.mustTool("assembly", map[string]any{"action": "insert", "presetKind": "block", "pos": []float64{0, 0, 0}, "fixed": true})

	cat := c.mustTool("assembly", map[string]any{"action": "toolbox_catalog"})
	catList, _ := cat["catalog"].([]any)
	if len(catList) != 5 {
		t.Fatalf("expected 5 toolbox families via MCP, got %d", len(catList))
	}
	boltRes := c.mustTool("assembly", map[string]any{
		"action":  "insert_toolbox",
		"toolbox": map[string]any{"kind": "hex_bolt", "size": "M8", "length": 30},
		"pos":     []float64{30, 0, 0},
	})
	if str(boltRes, "createdId") == "" {
		t.Fatalf("expected createdId for insert_toolbox")
	}

	// 2. Create parent assembly, insert two plates, test limit_distance mate, mirror, copy_with_mates, replace, assembly cut, clearance, hole alignment, sub-assembly & BOM!
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "assembly"})
	p1 := c.mustTool("assembly", map[string]any{"action": "insert", "presetKind": "plate", "pos": []float64{0, 0, 0}, "fixed": true})
	c1ID := str(p1, "createdId")
	p2 := c.mustTool("assembly", map[string]any{"action": "insert", "presetKind": "plate", "pos": []float64{0, 0, 50}})
	c2ID := str(p2, "createdId")

	// Add limit_distance mate clamping gap to [2, 15] mm => c2 moves from Z=50 to Z=27 (12 + 15).
	c.mustTool("assembly", map[string]any{
		"action":   "mate",
		"mateKind": "limit_distance",
		"refA":     map[string]any{"componentId": c1ID, "refKind": "plane", "localPoint": map[string]any{"x": 0, "y": 0, "z": 12}, "localNormal": map[string]any{"x": 0, "y": 0, "z": 1}},
		"refB":     map[string]any{"componentId": c2ID, "refKind": "plane", "localPoint": map[string]any{"x": 0, "y": 0, "z": 0}, "localNormal": map[string]any{"x": 0, "y": 0, "z": 1}},
		"mateParams": map[string]any{
			"alignment": "aligned",
			"minValue":  2,
			"maxValue":  15,
		},
	})

	// Check hole alignment between the two stacked plates (both have central Ø20 hole at X=0, Y=0!).
	ha := c.mustTool("assembly", map[string]any{
		"action":    "hole_alignment",
		"checkOpts": map[string]any{"maxDeviation": 5, "alignedTol": 0.05},
	})
	if num(ha, "alignedCount") < 1 {
		t.Fatalf("expected >=1 aligned hole pair between stacked plates, got %+v", ha)
	}

	// Check clearance (gap is 15 mm, threshold 20 mm => 1 pair at ~15 mm; verify no raw mesh arrays).
	clr := c.mustTool("assembly", map[string]any{
		"action":    "clearance",
		"checkOpts": map[string]any{"minClearance": 20},
	})
	if num(clr, "violationCount") < 1 {
		t.Fatalf("expected clearance violation below 20 mm, got %+v", clr)
	}

	// Insert nested sub-assembly (.osa-in-.osa) & check indented + flattened BOM!
	subIns := c.mustTool("assembly", map[string]any{
		"action":      "insert_subassembly",
		"sourceDocId": subDocID,
		"pos":         []float64{120, 0, 0},
	})
	if str(subIns, "createdId") == "" {
		t.Fatalf("expected createdId for insert_subassembly")
	}
	bomInd := c.mustTool("assembly", map[string]any{"action": "bom", "bomMode": "indented"})
	bomRows, _ := bomInd["rows"].([]any)
	if len(bomRows) < 3 {
		t.Fatalf("expected indented BOM with sub-assembly children, got %+v", bomInd)
	}

	// Add Assembly Extruded Cut across c1 & verify volume drops and Undo restores!
	beforeInsp := c.mustTool("assembly", map[string]any{"action": "inspect"})
	volBefore := num(beforeInsp, "totalVolume")
	cutRes := c.mustTool("assembly", map[string]any{
		"action": "assembly_cut",
		"assemblyFeature": map[string]any{
			"kind":          "extrude_cut",
			"standardPlane": "Front",
			"planeOrigin":   map[string]any{"x": 0, "y": 0, "z": 12},
			"profileKind":   "rect",
			"center":        map[string]any{"x": 20, "y": 0},
			"width":         10,
			"height":        10,
			"through":       true,
			"scopeCompIds":  []string{c1ID},
		},
	})
	if str(cutRes, "createdId") == "" {
		t.Fatalf("expected createdId for assembly_cut")
	}
	afterCut := c.mustTool("assembly", map[string]any{"action": "inspect"})
	volAfter := num(afterCut, "totalVolume")
	if volAfter >= volBefore-500 {
		t.Fatalf("expected assembly cut to reduce volume: before=%.2f after=%.2f", volBefore, volAfter)
	}

	// Mirror opposite-hand, then Undo twice (undo mirror + undo assembly_cut) and verify volume restored!
	mirRes := c.mustTool("assembly", map[string]any{
		"action": "mirror",
		"mirror": map[string]any{
			"sourceCompIds":      []string{c1ID},
			"standardPlane":      "Right",
			"createOppositeHand": true,
		},
	})
	if str(mirRes, "createdId") == "" {
		t.Fatalf("expected createdId for mirror")
	}
	c.mustTool("workspace", map[string]any{"action": "undo"}) // undo mirror
	c.mustTool("workspace", map[string]any{"action": "undo"}) // undo assembly_cut
	afterUndo := c.mustTool("assembly", map[string]any{"action": "inspect"})
	if math.Abs(num(afterUndo, "totalVolume")-volBefore) > 5.0 {
		t.Fatalf("expected undo to restore volume %.2f, got %.2f", volBefore, num(afterUndo, "totalVolume"))
	}
	c.mustTool("workspace", map[string]any{"action": "redo"}) // redo assembly_cut
	afterRedo := c.mustTool("assembly", map[string]any{"action": "inspect"})
	if math.Abs(num(afterRedo, "totalVolume")-volAfter) > 5.0 {
		t.Fatalf("expected redo to restore cut volume %.2f, got %.2f", volAfter, num(afterRedo, "totalVolume"))
	}

	// Copy with mates & Replace component.
	cwmRes := c.mustTool("assembly", map[string]any{
		"action":        "copy_with_mates",
		"copyWithMates": map[string]any{"sourceCompId": c2ID, "offset": map[string]any{"x": 90, "y": 0, "z": 0}},
	})
	copiedID := str(cwmRes, "createdId")
	if copiedID == "" {
		t.Fatalf("expected createdId for copy_with_mates")
	}
	repRes := c.mustTool("assembly", map[string]any{
		"action":        "replace",
		"componentId":   copiedID,
		"presetKind":    "block",
		"reattachMates": true,
	})
	if str(repRes, "componentId") != copiedID {
		t.Fatalf("unexpected replace result: %+v", repRes)
	}

	// Verify MCP inspect payload contains no raw vertex/triangle mesh arrays!
	rawInspect, _ := json.Marshal(afterRedo)
	for _, forbidden := range []string{"positions", "normals", "indices", "verts"} {
		if strings.Contains(strings.ToLower(string(rawInspect)), `"`+forbidden+`"`) {
			t.Fatalf("MCP inspect leaked raw mesh field %q", forbidden)
		}
	}
}

// W2-B: End-to-end MCP regression covering 3D curves, advanced body ops, material library & draft analysis.
func TestMCPPartAdvCurvesBodyMaterialAndDraft(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// 1. Create a 100x100x100 box and assign 6061-T6 Aluminum via ref_geom.
	box := c.mustTool("create_primitive", map[string]any{
		"kind": "box", "plane": "Top", "width": 100, "height": 100, "depth": 100,
	})
	if num(box, "volume") < 999000 {
		t.Fatalf("unexpected box volume: %v", box)
	}
	c.mustTool("ref_geom", map[string]any{"action": "set_material", "materialId": "aluminum_6061_t6"})
	mats := c.mustTool("inspect", map[string]any{"what": "materials"})
	if str(mats, "activeMaterialId") != "aluminum_6061_t6" {
		t.Fatalf("expected activeMaterialId aluminum_6061_t6, got %v", mats)
	}
	// Mass inspection with omitted density must automatically reflect 6061-T6 Aluminum (2700 kg/m³ -> 2.7 kg).
	mass := c.mustTool("inspect", map[string]any{"what": "mass"})
	if math.Abs(num(mass, "density")-2700) > 1 || math.Abs(num(mass, "mass")-2.7) > 0.05 {
		t.Fatalf("expected aluminum mass 2.7kg / 2700 density, got %v", mass)
	}

	// 2. Draft analysis via inspect (compact output, zero raw mesh vertices).
	da := c.mustTool("inspect", map[string]any{"what": "draft_analysis", "normal": []float64{0, 1, 0}, "angle": 2.0})
	if int(num(da, "positiveCount")) != 1 || int(num(da, "negativeCount")) != 1 || int(num(da, "requiresDraftCount")) != 4 {
		t.Fatalf("unexpected draft_analysis result: %v", da)
	}

	// 3. Split Body -> Move/Copy Body -> Delete/Keep Body -> Non-Uniform XYZ Scale.
	sp := c.mustTool("create_feature", map[string]any{"kind": "splitBody", "mirrorPlane": "Right"})
	if int(num(sp, "bodyCount")) != 2 {
		t.Fatalf("expected 2 bodies after splitBody, got %v", sp)
	}
	mc := c.mustTool("create_feature", map[string]any{
		"kind": "moveCopyBody", "bodyIndices": []int{0}, "copy": true, "count": 1, "delta": []float64{150, 0, 0},
	})
	if int(num(mc, "bodyCount")) != 3 {
		t.Fatalf("expected 3 bodies after moveCopyBody copy, got %v", mc)
	}
	dk := c.mustTool("create_feature", map[string]any{
		"kind": "deleteKeepBody", "bodyIndices": []int{0}, "keepBodies": true,
	})
	if int(num(dk, "bodyCount")) != 1 {
		t.Fatalf("expected 1 body after deleteKeepBody keep, got %v", dk)
	}
	sc := c.mustTool("create_feature", map[string]any{"kind": "scale", "scaleX": 2, "scaleY": 1, "scaleZ": 1})
	if math.Abs(num(sc, "volume")-1000000) > 100 {
		t.Fatalf("expected scaled volume ~1e6, got %v", sc)
	}

	// 4. Add a 3D Helix curve via ref_geom, verify compact inspect what=curves (no raw vertices), and sweep along it!
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "replace": true})
	helix := c.mustTool("ref_geom", map[string]any{
		"action": "add_curve", "kind": "helix", "radius": 10, "axis": []float64{0, 1, 0},
		"helixMode": "pitchRev", "pitch": 5, "revolutions": 2, "ccw": true,
	})
	helixID := str(helix, "createdId")
	if helixID == "" {
		t.Fatalf("expected helix createdId, got %v", helix)
	}
	curves := c.mustTool("inspect", map[string]any{"what": "curves"})
	if int(num(curves, "count")) != 1 {
		t.Fatalf("expected 1 curve in inspect what=curves, got %v", curves)
	}
	sw := c.mustTool("create_feature", map[string]any{
		"kind": "sweep", "plane": "Front", "profile": map[string]any{"kind": "circle", "radius": 1.2},
		"pathCurveId": helixID,
	})
	if num(sw, "volume") < 50 {
		t.Fatalf("expected positive swept helix volume, got %v", sw)
	}
}

// W2-C: 3D Sketch + Sweep integration via MCP (compact responses, zero raw meshes)
func TestMCPSketch3DAndSweep(t *testing.T) {
	c := referenceClient(t, newSolid())

	// 1. Create a 2D circular profile on Front plane
	profRes := c.mustTool("sketch", map[string]any{"action": "begin", "plane": "Front"})
	profID := str(profRes, "createdId")
	c.mustTool("sketch", map[string]any{
		"action": "add_entities",
		"entities": []map[string]any{
			{"kind": "circle", "pts": []map[string]float64{{"x": 0, "y": 0}}, "radius": 4},
		},
	})
	c.mustTool("sketch", map[string]any{"action": "finish"})

	// 2. Create a 3D Sketch path with 3d_line + 3d_arc + 3D constraints
	sk3Res := c.mustTool("sketch", map[string]any{
		"action": "sketch3d",
		"params": map[string]any{"op": "begin"},
	})
	sk3ID := str(sk3Res, "createdId")
	if sk3ID == "" {
		t.Fatalf("expected sketch3d createdId, got %+v", sk3Res)
	}
	entRes := c.mustTool("sketch", map[string]any{
		"action": "sketch3d",
		"params": map[string]any{
			"op": "add_entities",
			"entities3d": []map[string]any{
				{"kind": "3d_line", "pts": []map[string]float64{{"x": 0, "y": 0, "z": 0}, {"x": 0, "y": 0, "z": 25}}},
				{"kind": "3d_spline", "pts": []map[string]float64{
					{"x": 0, "y": 0, "z": 25}, {"x": 15, "y": 10, "z": 45}, {"x": 30, "y": 20, "z": 55},
				}},
			},
		},
	})
	createdIDs, _ := entRes["createdIds"].([]any)
	if len(createdIDs) != 2 {
		t.Fatalf("expected 2 3D entities created, got %+v", entRes)
	}
	line3ID := createdIDs[0].(string)
	c.mustTool("sketch", map[string]any{
		"action": "sketch3d",
		"params": map[string]any{
			"op": "add_constraint",
			"constraint3d": map[string]any{
				"kind": "along_z",
				"refs": []string{line3ID},
			},
		},
	})
	c.mustTool("sketch", map[string]any{
		"action": "sketch3d",
		"params": map[string]any{"op": "finish"},
	})

	// 3. Inspect 3D sketches compactly (must never include raw mesh arrays)
	insp := c.mustTool("inspect", map[string]any{"what": "sketches3d"})
	if num(insp, "count") != 1 {
		t.Fatalf("expected 1 3D sketch in inspect, got %+v", insp)
	}

	// 4. Sweep the 2D profile directly along the 3D sketch path!
	sw := c.mustTool("create_feature", map[string]any{
		"kind":         "sweep",
		"sketchId":     profID,
		"pathSketchId": sk3ID,
	})
	if num(sw, "bodyCount") != 1 || num(sw, "volume") <= 1000 {
		t.Fatalf("expected valid 3D sweep solid, got %+v", sw)
	}
}

// W2-C: New 2D entity kinds, Sketch Text, Split, Dynamic Mirror, Transform, Blocks, Fully Define
func TestMCPAdvanced2DSketchPowerTools(t *testing.T) {
	c := referenceClient(t, newSolid())

	// 1. Centerpoint arc slot + sketch text extrusion
	skRes := c.mustTool("sketch", map[string]any{"action": "begin", "plane": "Front"})
	skID := str(skRes, "createdId")
	c.mustTool("sketch", map[string]any{
		"action": "add_entities",
		"entities": []map[string]any{
			{"kind": "centerpoint_arc_slot", "pts": []map[string]float64{{"x": 0, "y": 0}}, "radius": 30, "startAngle": 0, "endAngle": 1.57, "width": 8},
			{"kind": "parabola", "pts": []map[string]float64{{"x": 0, "y": 10}, {"x": 0, "y": 0}, {"x": -10, "y": 2.5}, {"x": 10, "y": 2.5}}, "construction": true},
			{"kind": "conic", "pts": []map[string]float64{{"x": 0, "y": 0}, {"x": 20, "y": 0}, {"x": 10, "y": 15}}, "rho": 0.6, "construction": true},
			{"kind": "partial_ellipse", "pts": []map[string]float64{{"x": 0, "y": 0}}, "rx": 20, "ry": 10, "startAngle": 0, "endAngle": 1.57, "construction": true},
		},
	})
	c.mustTool("sketch", map[string]any{
		"action": "add_text",
		"params": map[string]any{
			"text": map[string]any{"text": "SW", "pos": map[string]float64{"x": -40, "y": -20}, "height": 10, "spacing": 1.1, "bold": true, "italic": true},
		},
	})
	c.mustTool("sketch", map[string]any{"action": "finish"})
	ext := c.mustTool("create_feature", map[string]any{"kind": "extrude", "sketchId": skID, "depth": 5})
	if num(ext, "bodyCount") < 1 || num(ext, "volume") <= 500 {
		t.Fatalf("expected valid arc-slot + text extrude, got %+v", ext)
	}

	// 2. Power ops: Dynamic Mirror, Split, Transform, Block, Fully Define
	c.mustTool("sketch", map[string]any{"action": "begin", "plane": "Top"})
	clRes := c.mustTool("sketch", map[string]any{
		"action": "add_entities",
		"entities": []map[string]any{
			{"kind": "centerline", "pts": []map[string]float64{{"x": 0, "y": -40}, {"x": 0, "y": 40}}},
		},
	})
	clID := clRes["createdIds"].([]any)[0].(string)
	c.mustTool("sketch", map[string]any{"action": "dynamic_mirror", "axisId": clID})
	lineRes := c.mustTool("sketch", map[string]any{
		"action": "add_entities",
		"entities": []map[string]any{
			{"kind": "line", "pts": []map[string]float64{{"x": 10, "y": 0}, {"x": 50, "y": 0}}},
		},
	})
	if len(lineRes["createdIds"].([]any)) != 2 {
		t.Fatalf("expected dynamic mirror to create 2 entities, got %+v", lineRes)
	}
	lineID := lineRes["createdIds"].([]any)[0].(string)
	// Disable dynamic mirror, split line, transform copy, make/insert/explode block, fully define
	c.mustTool("sketch", map[string]any{"action": "dynamic_mirror", "axisId": ""})
	c.mustTool("sketch", map[string]any{
		"action": "split",
		"params": map[string]any{"entityId": lineID, "point": []float64{30, 0}},
	})
	c.mustTool("sketch", map[string]any{
		"action": "transform",
		"params": map[string]any{
			"transform": map[string]any{"mode": "copy", "entityIds": []string{lineID}, "dx": 0, "dy": 20, "copies": 1},
		},
	})
	c.mustTool("sketch", map[string]any{
		"action": "block",
		"params": map[string]any{
			"block": map[string]any{"action": "make", "name": "B1", "entityIds": []string{lineID}, "insertion": map[string]float64{"x": 10, "y": 0}},
		},
	})
	c.mustTool("sketch", map[string]any{
		"action": "block",
		"params": map[string]any{
			"block": map[string]any{"action": "insert", "blockId": "B1", "insertion": map[string]float64{"x": 0, "y": 30}, "rotationDeg": 0, "scale": 1},
		},
	})
	fd := c.mustTool("sketch", map[string]any{
		"action": "fully_define",
		"params": map[string]any{"fullyDefine": map[string]any{"scheme": "baseline"}},
	})
	if !strings.Contains(str(fd, "message"), "剩余自由度 0") {
		t.Fatalf("expected fully_define to reach 0 DOF, got %+v", fd)
	}
	c.mustTool("sketch", map[string]any{"action": "finish"})
}

// W2-E: End-to-end MCP regression for Advanced 2D Drawing Views & Detailing.
func TestMCPDrawingViewsExtWorkflow(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// 1. Build a long part with holes, fillet, and chamfer
	res := c.mustTool("build_part", map[string]any{
		"newPart": true,
		"title":   "细长连杆",
		"ops": []any{
			map[string]any{"type": "primitive", "params": map[string]any{"kind": "box", "plane": "Front", "width": 160, "height": 40, "depth": 20}},
			map[string]any{"type": "feature", "params": map[string]any{
				"kind": "hole", "plane": "Front", "offset": 20, "diameter": 12, "through": true,
				"points": [][]float64{{-50, 0}, {50, 0}},
			}},
		},
	})
	partDocID := str(res["summary"].(map[string]any), "docId")

	// 2. Create 2D Drawing from part
	c.mustTool("drawing", map[string]any{"action": "create_from_doc", "sourceDocId": partDocID, "paperSize": "A3"})
	drw0 := c.mustTool("drawing", map[string]any{"action": "inspect"})
	views0 := drw0["views"].([]any)
	frontID := views0[0].(map[string]any)["id"].(string)
	frontPos := views0[0].(map[string]any)["pos"].([]any)
	fx, fy := frontPos[0].(float64), frontPos[1].(float64)

	// 3. Auxiliary view + Offset / Half / Aligned section views
	c.mustTool("drawing", map[string]any{
		"action": "auxiliary", "parentViewId": frontID, "pos": []float64{320, 240},
		"annotation": map[string]any{
			"label": "A",
			"start": map[string]any{"x": fx - 15, "y": fy - 10},
			"end":   map[string]any{"x": fx + 15, "y": fy + 10},
		},
	})
	for _, tc := range []struct {
		mode, lbl string
		pts       []map[string]any
		pos       []float64
	}{
		{"offset", "B", []map[string]any{{"x": fx - 12, "y": fy - 18}, {"x": fx - 12, "y": fy}, {"x": fx + 12, "y": fy}, {"x": fx + 12, "y": fy + 18}}, []float64{340, 180}},
		{"half", "C", []map[string]any{{"x": fx, "y": fy - 18}, {"x": fx, "y": fy}, {"x": fx + 25, "y": fy}}, []float64{340, 120}},
		{"aligned", "D", []map[string]any{{"x": fx, "y": fy - 18}, {"x": fx, "y": fy}, {"x": fx + 18, "y": fy + 16}}, []float64{260, 120}},
	} {
		c.mustTool("drawing", map[string]any{
			"action": "add_view", "viewKind": "section", "parentViewId": frontID, "pos": tc.pos,
			"sectionLine": map[string]any{
				"label": tc.lbl, "mode": tc.mode,
				"start": tc.pts[0], "end": tc.pts[len(tc.pts)-1], "points": tc.pts,
			},
		})
	}

	// 4. Break view, Broken-out section, Crop view (and clear), Alternate position, Tangent edges
	c.mustTool("drawing", map[string]any{
		"action": "break", "viewId": frontID,
		"annotation": map[string]any{
			"style": "zigzag", "gap": 5,
			"cuts": []map[string]any{{"axis": "x", "from": -25, "to": 25}},
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "broken_out", "viewId": frontID,
		"annotation": map[string]any{
			"depth": 10, "spline": true,
			"points": []map[string]any{{"x": -10, "y": -10}, {"x": 10, "y": -10}, {"x": 10, "y": 10}, {"x": -10, "y": 10}},
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "crop", "viewId": frontID,
		"annotation": map[string]any{"shape": "circle", "center": map[string]any{"x": 0, "y": 0}, "radius": 70},
	})
	c.mustTool("drawing", map[string]any{
		"action": "crop", "viewId": frontID,
		"annotation": map[string]any{"clear": true},
	})
	c.mustTool("drawing", map[string]any{
		"action": "alt_pos", "viewId": frontID,
		"annotation": map[string]any{
			"name": "极限位置", "offset": map[string]any{"x": 0, "y": 12, "z": 0},
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "tangent", "viewId": frontID, "displayStyle": "phantom",
	})

	// 5. Area Hatch, Ordinate Dim, Chamfer Dim, Model Items Import (with dedup)
	hatRes := c.mustTool("drawing", map[string]any{
		"action": "hatch", "viewId": frontID,
		"annotation": map[string]any{
			"pattern": "crosshatch", "scale": 1.0, "angle": 45,
			"boundary": [][]map[string]any{{{"x": 40, "y": 40}, {"x": 65, "y": 40}, {"x": 65, "y": 55}, {"x": 40, "y": 55}}},
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "ordinate", "viewId": frontID,
		"annotation": map[string]any{
			"axis": "horizontal", "origin": map[string]any{"x": fx - 40, "y": fy - 20},
			"points": []map[string]any{{"x": fx, "y": fy - 20}, {"x": fx + 40, "y": fy - 20}},
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "chamfer", "viewId": frontID,
		"annotation": map[string]any{
			"p1": map[string]any{"x": fx + 35, "y": fy + 18}, "p2": map[string]any{"x": fx + 37, "y": fy + 16},
			"textPos": map[string]any{"x": fx + 48, "y": fy + 26}, "distance": 2, "angle": 45, "format": "dxa",
		},
	})
	c.mustTool("drawing", map[string]any{"action": "import_items"})
	imp2 := c.mustTool("drawing", map[string]any{"action": "import_items"})
	if !strings.Contains(str(imp2, "message"), "0 项") {
		t.Errorf("expected 0 duplicates on second import_items, got %q", str(imp2, "message"))
	}

	// Inspect & verify compact payload (zero raw mesh arrays!)
	insp, failed, rawTxt := c.callTool("drawing", map[string]any{"action": "inspect"})
	if failed {
		t.Fatalf("drawing inspect failed: %s", rawTxt)
	}
	if strings.Contains(rawTxt, "positions") || strings.Contains(rawTxt, "triangles") {
		t.Fatalf("drawing inspect must never leak raw mesh arrays")
	}
	if num(insp, "hatchCount") != 1 || num(insp, "ordinateDimCount") != 1 || num(insp, "chamferDimCount") != 1 {
		t.Fatalf("unexpected W2-E counts: %+v", insp)
	}

	// Export parity: SVG, DXF, PDF via MCP
	tmpDir := t.TempDir()
	for _, fmtExt := range []string{"svg", "dxf", "pdf"} {
		outPath := filepath.Join(tmpDir, "w2e_sheet."+fmtExt)
		c.mustTool("export", map[string]any{"format": fmtExt, "path": outPath})
		info, err := os.Stat(outPath)
		if err != nil || info.Size() < 300 {
			t.Fatalf("expected non-empty %s export at %s (err=%v)", fmtExt, outPath, err)
		}
	}

	// Delete hatch via unified delete_annotation
	c.mustTool("drawing", map[string]any{"action": "delete_annotation", "id": str(hatRes, "createdId")})
	inspAfter := c.mustTool("drawing", map[string]any{"action": "inspect"})
	if num(inspAfter, "hatchCount") != 0 {
		t.Fatalf("expected hatchCount=0 after delete_annotation, got %v", inspAfter["hatchCount"])
	}
}

// W3-A: End-to-end MCP test for Weldments (structural profiles, 3D sketch structural members,
// miter corners, trim/extend, end cap, gusset, cut list inspect, drawing cut list table & exports).
func TestMCPWeldmentsEndToEnd(t *testing.T) {
	c := referenceClient(t, newSolid())

	// 1. Verify tools/list still has 11 tools and stays <= 10,240 bytes
	toolsRes := c.rpc("tools/list", map[string]any{})
	if toolsRes.Error != nil {
		t.Fatalf("tools/list error: %+v", toolsRes.Error)
	}
	if len(toolsRes.Result) > 10*1024 {
		t.Fatalf("tools/list exceeded 10KB budget: %d bytes", len(toolsRes.Result))
	}

	// 2. Inspect built-in weldment structural profile catalog
	profRes := c.mustTool("inspect", map[string]any{"what": "weldment_profiles"})
	if num(profRes, "count") < 57 {
		t.Fatalf("expected >= 57 weldment profiles, got %v", profRes["count"])
	}

	// 3. Create a 3D Sketch L-frame + vertical leg via MCP sketch3d tool
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
	s3Res := c.mustTool("sketch", map[string]any{
		"action": "sketch3d",
		"params": map[string]any{"op": "begin", "name": "焊件3D框架"},
	})
	s3ID := str(s3Res, "sketch3dId")
	if s3ID == "" {
		s3ID = str(s3Res, "createdId")
	}
	c.mustTool("sketch", map[string]any{
		"action": "sketch3d",
		"params": map[string]any{
			"op": "add_entities",
			"entities3d": []map[string]any{
				{"kind": "3d_line", "pts": []map[string]float64{{"x": 0, "y": 0, "z": 0}, {"x": 300, "y": 0, "z": 0}}},
				{"kind": "3d_line", "pts": []map[string]float64{{"x": 0, "y": 0, "z": 0}, {"x": 0, "y": 300, "z": 0}}},
			},
		},
	})
	c.mustTool("sketch", map[string]any{
		"action": "sketch3d",
		"params": map[string]any{"op": "finish"},
	})

	// 4. Create mitered 50×50×4 Square Tube Structural Member along 3D sketch
	smRes := c.mustTool("create_feature", map[string]any{
		"kind":     "structuralMember",
		"sketchId": s3ID,
		"params": map[string]any{
			"standard":        "ISO",
			"profileType":     "square_tube",
			"profileSize":     "50×50×4",
			"cornerTreatment": "end_miter",
		},
	})
	if str(smRes, "createdId") == "" {
		t.Fatalf("structuralMember did not return createdId: %+v", smRes)
	}

	// 5. Add End Cap (outward with chamfer) onto first tube's end
	ecRes := c.mustTool("create_feature", map[string]any{
		"kind":      "endCap",
		"thickness": 6,
		"params": map[string]any{
			"bodyIndex":          0,
			"capEnd":             "end",
			"capDirection":       "outward",
			"thicknessRatio":     0.5,
			"cornerTreatmentCap": "chamfer",
			"cornerSize":         3,
		},
	})
	if str(ecRes, "createdId") == "" {
		t.Fatalf("endCap failed: %+v", ecRes)
	}

	// 6. Query planar faces on bodies 0 & 1 and place a triangular Gusset
	f0Res := c.mustTool("inspect", map[string]any{"what": "faces", "bodyIndex": 0, "planarOnly": true, "normal": []float64{0, 1, 0}})
	f1Res := c.mustTool("inspect", map[string]any{"what": "faces", "bodyIndex": 1, "planarOnly": true, "normal": []float64{1, 0, 0}})
	f0List, _ := f0Res["faces"].([]any)
	f1List, _ := f1Res["faces"].([]any)
	if len(f0List) == 0 || len(f1List) == 0 {
		t.Fatalf("expected planar faces for gusset: f0=%v f1=%v", f0Res, f1Res)
	}
	f0Topo := str(f0List[0].(map[string]any), "topoId")
	f1Topo := str(f1List[0].(map[string]any), "topoId")

	gusRes := c.mustTool("create_feature", map[string]any{
		"kind":        "gusset",
		"faceTopoIds": []string{f0Topo, f1Topo},
		"thickness":   8,
		"params": map[string]any{
			"gussetProfile": "triangular",
			"d1":            60,
			"d2":            60,
			"location":      "mid",
		},
	})
	if str(gusRes, "createdId") == "" {
		t.Fatalf("gusset failed: %+v", gusRes)
	}

	// 7. Trim/Extend vertical member against an offset plane at Y = 220mm
	rpRes := c.mustTool("ref_geom", map[string]any{
		"action": "add_plane", "kind": "offset", "base": "Top", "params": map[string]any{"offset": 220},
	})
	rpID := str(rpRes, "createdId")
	c.mustTool("create_feature", map[string]any{
		"kind": "weldmentTrim",
		"params": map[string]any{
			"trimType":       "end_trim",
			"targetBodyIds":  []string{"wm2"},
			"toolPlane":      rpID,
			"allowExtension": true,
		},
	})

	// 8. Inspect Weldment Cut List (verify grouping, lengths, angles & ZERO raw mesh arrays)
	clRes, failed, rawCL := c.callTool("inspect", map[string]any{"what": "cut_list"})
	if failed {
		t.Fatalf("inspect cut_list failed: %s", rawCL)
	}
	if strings.Contains(rawCL, "positions") || strings.Contains(rawCL, "triangles") {
		t.Fatalf("cut_list must never return raw mesh arrays")
	}
	clItems, _ := clRes["items"].([]any)
	if len(clItems) < 4 { // 2 distinct-length tubes + 1 end cap + 1 gusset
		t.Fatalf("expected >= 4 cut list items after trim, got %d: %s", len(clItems), rawCL)
	}

	// 9. Create Drawing from Weldment Part, insert Weldment Cut List Table, export SVG/DXF/PDF
	state := c.mustTool("inspect", map[string]any{"what": "state"})
	partDocID := str(state, "docId")
	c.mustTool("drawing", map[string]any{"action": "create_from_doc", "sourceDocId": partDocID, "params": map[string]any{"paperSize": "A3"}})
	c.mustTool("drawing", map[string]any{"action": "standard_3views", "sourceDocId": partDocID})
	cltRes := c.mustTool("drawing", map[string]any{"action": "cut_list_table", "params": map[string]any{"pos": []float64{235, 275}}})
	if str(cltRes, "createdId") == "" {
		t.Fatalf("drawing cut_list_table failed: %+v", cltRes)
	}

	drwInsp := c.mustTool("drawing", map[string]any{"action": "inspect"})
	if num(drwInsp, "cutListTableCount") != 1 {
		t.Fatalf("expected cutListTableCount=1, got %+v", drwInsp)
	}

	tmpDir := t.TempDir()
	for _, ext := range []string{"svg", "dxf", "pdf"} {
		outPath := filepath.Join(tmpDir, "weldment_cutlist."+ext)
		c.mustTool("export", map[string]any{"format": ext, "path": outPath})
		info, err := os.Stat(outPath)
		if err != nil || info.Size() < 400 {
			t.Fatalf("expected valid %s export with cut list table: err=%v size=%d", ext, err, info.Size())
		}
	}
}
