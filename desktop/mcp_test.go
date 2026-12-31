package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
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

	for _, tool := range tl.Tools {
		if tool.Name == "create_feature" || tool.Name == "create_primitive" {
			props := tool.InputSchema["properties"].(map[string]any)
			ops := props["op"].(map[string]any)["enum"].([]any)
			if slices.Contains(ops, any("surface")) != (tool.Name == "create_feature") {
				t.Fatalf("unexpected surface operation in %s: %v", tool.Name, ops)
			}
		}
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

func TestMCPDrawingSectionAndPrintedLabel(t *testing.T) {
	c := referenceClient(t, newSolid())
	part := c.mustTool("create_primitive", objMap{"kind": "cylinder", "plane": "front", "diameter": 32, "depth": 12})
	c.mustTool("drawing", objMap{"action": "create_from_doc", "sourceDocId": part["docId"], "paperSize": "A3", "includeIso": false})
	inspect := objMap{"action": "inspect"}
	front := c.mustTool("drawing", inspect)["views"].([]any)[0].(objMap)
	pos := front["pos"].([]any)
	x, y := pos[0].(float64), pos[1].(float64)
	cut := objMap{"action": "add_view", "viewKind": "section", "parentViewId": front["id"], "pos": []int{340, 140}, "scale": 1, "sectionLine": objMap{"start": []float64{x, y - 25}, "end": []float64{x, y + 25}, "mode": "straight"}}
	section := c.mustTool("drawing", cut)
	views := c.mustTool("drawing", inspect)["views"].([]any)
	if view := views[len(views)-1].(objMap); view["id"] != section["createdId"] || num(view, "hatchLineCount") <= 0 {
		t.Fatal(view)
	}
	add := objMap{"action": "add_dimension", "viewId": front["id"], "dimension": objMap{"kind": "diameter", "modelDiameter": 32, "center": pos, "textPos": []int{55, 170}}}
	dim := c.mustTool("drawing", add)["createdId"]
	// The elbow is inside the frame but the printed text extends to its left.
	c.mustTool("drawing", objMap{"action": "move_dimension", "dimensionId": dim, "pos": []int{27, 170}})
	row := c.mustTool("drawing", objMap{"action": "inspect", "dimensionId": dim})["dimensions"].([]any)[0].(objMap)
	if row["labelBounds"].([]any)[0].(float64) >= 25 || row["pos"].([]any)[0].(float64) < 25 {
		t.Fatal(row)
	}
	strict := objMap{"action": "validate_drawing", "requireInsideFrame": true}
	if got := c.mustTool("drawing", strict); got["ok"] != false || !strings.Contains(fmt.Sprint(got["issues"]), "dimension_label_outside_frame") {
		t.Fatal(got)
	}
	c.mustTool("workspace", objMap{"action": "undo"})
	if got := c.mustTool("drawing", strict); got["ok"] != true {
		t.Fatal(got)
	}
	add["dimension"].(objMap)["overrideText"] = "Ø30"
	other := c.mustTool("drawing", add)["createdId"].(string)
	strict["expectedDimensions"] = objMap{other: 32}
	if got := c.mustTool("drawing", strict); got["ok"] != false || !strings.Contains(fmt.Sprint(got["issues"]), "dimension_text_override") {
		t.Fatal(got)
	}
}

func TestMCPRelativeSourceFolder(t *testing.T) {
	c := referenceClient(t, newSolid())
	orig, moved := t.TempDir(), t.TempDir()
	part, asm, sheet := "轴.osd", "装配.osa", "图纸.osdrw"
	portable := objMap{"relativeSources": true}
	built := c.mustTool("create_primitive", objMap{"kind": "cylinder", "plane": "top", "diameter": 20, "depth": 10})
	partPath := filepath.Join(orig, part)
	if msg := toolCallErrorMessage(t, c, "workspace", objMap{"action": "save", "path": partPath, "params": portable}); !strings.Contains(msg, "relativeSources") {
		t.Fatalf("unexpected part save: %s", msg)
	}
	c.mustTool("workspace", objMap{"action": "save", "path": partPath, "ifRevision": built["revision"]})
	a := c.mustTool("workspace", objMap{"action": "new", "docKind": "assembly"})
	c.mustTool("assembly", objMap{"action": "insert", "sourceDocId": built["docId"]})
	c.mustTool("workspace", objMap{"action": "save", "path": filepath.Join(orig, asm), "params": portable})
	d := c.mustTool("drawing", objMap{"action": "create_from_doc", "sourceDocId": a["docId"], "paperSize": "A3", "includeIso": false})
	c.mustTool("drawing", objMap{"action": "auto_balloon"})
	table := func() objMap { return c.mustTool("drawing", objMap{"action": "inspect"})["bom"].([]any)[0].(objMap) }
	info := c.mustTool("drawing", objMap{"action": "inspect"})
	c.mustTool("drawing", objMap{"action": "edit_bom", "bom": objMap{"id": table()["id"], "item": 1, "description": "单独研磨", "docId": d["docId"], "revision": info["revision"]}})
	c.mustTool("workspace", objMap{"action": "save", "path": filepath.Join(orig, sheet), "params": portable})
	initial := num(table(), "totalMassKg")
	for _, name := range []string{part, asm, sheet} {
		data, err := os.ReadFile(filepath.Join(orig, name))
		if err != nil {
			t.Fatal(err)
		}
		if name != part && (bytes.Contains(data, []byte(orig)) || bytes.Contains(data, []byte(`"sourceDocId"`)) || !bytes.Contains(data, []byte("./"+part))) {
			t.Fatalf("%s retains a link to the original folder or tab", name)
		}
		if err := os.WriteFile(filepath.Join(moved, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	open := func(name string) any {
		return c.mustTool("workspace", objMap{"action": "open", "path": filepath.Join(moved, name)})["docId"]
	}
	switchTo := func(id any) { c.mustTool("workspace", objMap{"action": "switch", "docId": id}) }
	check := func(want float64) {
		row := table()
		if want <= 0 || math.Abs(num(row, "totalMassKg")-want) > 1e-5 || row["rows"].([]any)[0].(objMap)["description"] != "单独研磨" {
			t.Fatalf("wrong source or lost manual description: want %g, got %v", want, row)
		}
	}
	// Both folders stay open. First exercise the drawing's disk assembly cache,
	// then load the copied assembly and verify propagation through its live tab.
	copyDrawing := open(sheet)
	check(initial)
	c.mustTool("workspace", objMap{"action": "save"})
	if raw, err := os.ReadFile(filepath.Join(moved, sheet)); err != nil || !bytes.Contains(raw, []byte("./"+asm)) {
		t.Fatalf("ordinary resave lost relative references: %v", err)
	}
	copyPart := open(part)
	for i, depth := range []int{20, 30} {
		if i == 1 {
			open(asm)
		}
		switchTo(copyPart)
		c.mustTool("workspace", objMap{"action": "configure", "params": objMap{"action": "set", "parameters": objMap{str(built, "createdId") + ".depth": fmt.Sprintf("%dmm", depth)}}})
		switchTo(copyDrawing)
		check(initial * float64(depth) / 10)
		switchTo(d["docId"])
		check(initial)
	}
}

func TestMCPBatchIntentAndBoltCircleValidation(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	before := c.mustTool("inspect", objMap{"what": "summary"})
	checks := []objMap{
		{"name": "孔数", "kind": "holeCount", "featureId": "$op2", "expected": 5},
		{"name": "分布圆", "kind": "boltCircleDiameter", "featureId": "$op2", "expected": 54},
		{"name": "贯穿", "kind": "holeThrough", "featureId": "$op2", "expected": true},
		{"name": "孔径", "kind": "holeDiameter", "featureId": "$op2", "expected": 4},
	}
	request := objMap{"newPart": true, "dryRun": true, "strict": true, "inspect": objMap{"what": "validate_part", "params": objMap{"requireExact": exchange.Available()}}, "ops": []objMap{
		{"type": "primitive", "params": objMap{"kind": "tube", "plane": "top", "outerDiameter": 84, "innerDiameter": 18, "depth": 6}},
		{"type": "feature", "params": objMap{"kind": "hole", "attach": "top", "diameter": 4, "through": true, "boltCircle": objMap{"diameter": 48, "count": 5, "startAngleDeg": 12, "center": []float64{1, -2}}}},
		{"type": "design_intent", "params": objMap{"goal": "可调节孔位置的环形盘", "variables": objMap{"PCD": "54mm", "径": "20mm"}, "parameters": objMap{"$op1.innerDiameter": "径", "$op1.outerDiameter": "径*4", "$op2.boltCircleDiameter": "PCD"}, "acceptance": checks}},
	}}
	preview := c.mustTool("build_part", request)
	inspection := preview["inspection"].(objMap)
	if preview["ok"] != true || preview["commitGuard"] == nil || inspection["ok"] != true || inspection["docId"] != nil || len(inspection["checks"].([]any)) != len(checks) {
		t.Fatalf("unexpected validation preview: %v", preview)
	}
	if exchange.Available() {
		volume := num(inspection["exact"].(objMap)["model"].(objMap), "volume")
		if math.Abs(volume-6*math.Pi*(40*40-10*10-5*2*2)) > 1e-5 {
			t.Fatalf("preview volume %v", volume)
		}
	}
	checks[1]["expected"] = 48
	bad := c.mustTool("build_part", request)
	if bad["ok"] != false || bad["commitGuard"] != nil || !strings.Contains(fmt.Sprint(bad["inspection"]), "acceptance_failed") {
		t.Fatalf("incorrect pitch circle accepted: %v", bad)
	}
	if live := c.mustTool("inspect", objMap{"what": "summary"}); live["docId"] != before["docId"] || live["revision"] != before["revision"] {
		t.Fatalf("trial touched active tab: %v", live)
	}
	checks[1]["expected"] = 54
	delete(request, "dryRun")
	delete(request, "inspect")
	for key, value := range preview["commitGuard"].(objMap) {
		request[key] = value
	}
	built := c.mustTool("build_part", request)
	ids := built["createdIds"].([]any)
	if len(ids) != 2 {
		t.Fatalf("non-creating intent consumed an ID: %v", built)
	}
	read := c.mustTool("workspace", objMap{"action": "design_intent"})
	if read["intent"].(objMap)["acceptance"].([]any)[1].(objMap)["featureId"] != ids[1] {
		t.Fatalf("unresolved check reference: %v", read)
	}
	c.mustTool("workspace", objMap{"action": "design_intent", "params": objMap{"variables": objMap{"PCD": "58mm"}}})
	if got := c.mustTool("inspect", objMap{"what": "validate_part"}); got["ok"] != false || num(got, "issueCount") != 1 {
		t.Fatalf("position-only change missed: %v", got)
	}
	for i, row := range c.mustTool("inspect", objMap{"what": "holes"})["holes"].([]any) {
		uv := row.(objMap)["uv"].([]any)
		a := (12 + float64(i)*72) * math.Pi / 180
		if math.Abs(uv[0].(float64)-1-29*math.Cos(a)) > 1e-4 || math.Abs(uv[1].(float64)+2-29*math.Sin(a)) > 1e-4 {
			t.Fatalf("hole %d moved off its radius: %v", i, uv)
		}
	}
	path := filepath.Join(t.TempDir(), "ring.osd")
	c.mustTool("workspace", objMap{"action": "save", "path": path})
	c2 := referenceClient(t, newSolid())
	c2.mustTool("workspace", objMap{"action": "open", "path": path})
	params := parameterMap(c2.mustTool("inspect", objMap{"what": "design"}))
	if math.Abs(params[ids[1].(string)+".boltCircleDiameter"]-58) > 1e-7 || params[ids[0].(string)+".innerDiameter"] != 20 {
		t.Fatalf("lost parameters after reopen: %v", params)
	}
	if msg := toolCallErrorMessage(t, c2, "workspace", objMap{"action": "configure", "params": objMap{"action": "set", "parameters": objMap{ids[0].(string) + ".innerDiameter": "90"}}}); !strings.Contains(msg, "内径") {
		t.Fatalf("reversed diameters accepted: %s", msg)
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
	if out := c.mustTool("assembly", map[string]any{"action": "interference"}); out["kernel"] != "mesh" {
		t.Fatal(out)
	}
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

func TestMCPSystemSettings(t *testing.T) {
	s := newSolid()
	s.recoveryDir = t.TempDir()
	c := referenceClient(t, s)
	read := func() map[string]any { return c.mustTool("workspace", map[string]any{"action": "settings"}) }
	before := read()
	if before["language"] != "zh-CN" || num(before, "recoveryMinutes") != 1 || before["backup"] != true || before["recoveryAvailable"] != true {
		t.Fatal(before)
	}
	ws := newWorkspace()
	defer ws.setLanguage("zh-CN")
	ws.applyPreferences(s, []settingsPage{{Rows: []settingRow{{Key: "language", Value: "ja"}, {Key: "backup", Value: "false"}, {Key: "recoveryMinutes", Value: "10"}, {Key: "windowBlur", Value: "false"}}}})
	s.SetGBViews(true)
	s.setRecoveryOptions(-1, true)
	got := read()
	if got["language"] != "ja" || !ws.blurDisabled.Peek() || got["gbViews"] != true || got["backup"] != false || num(got, "recoveryMinutes") != 10 || s.recoveryInterval() != 10*time.Minute {
		t.Fatal(got)
	}
	_, fid := buildPlateInActivePart(t, s, 12)
	path := filepath.Join(t.TempDir(), "option.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	in, err := s.GetFeature(fid)
	if err != nil {
		t.Fatal(err)
	}
	in.Depth = 16
	if _, err := s.UpdateFeature(fid, in); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	if entries, err := s.ListRecovery(); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestMCPDesktopHome(t *testing.T) {
	s := newDesktopSolid()
	s.recoveryDir = t.TempDir()
	c := referenceClient(t, s)
	checkHome := func() {
		t.Helper()
		if status := c.mustTool("workspace", objMap{"action": "status"}); status["docType"] != "home" || status["activeDocId"] != "" {
			t.Fatal(status)
		}
		if page := c.mustTool("inspect", objMap{"what": "summary", "start": 0}); page["docType"] != "home" {
			t.Fatal(page)
		}
		if _, failed, _ := c.callTool("create_primitive", objMap{"kind": "box", "width": 10, "height": 10, "depth": 10}); !failed {
			t.Fatal("modeled on Home")
		}
		state := c.mustTool("inspect", map[string]any{"what": "summary"})
		if state["docType"] != "home" || state["docId"] != "" || len(s.ListOpenDocs()) != 0 || s.IsDirty() {
			t.Fatal(state)
		}
	}
	checkHome()
	if entries, ok := c.mustTool("workspace", objMap{"action": "recent"})["entries"].([]any); !ok || len(entries) != 0 {
		t.Fatal("expected empty recent list")
	}
	batch := objMap{"newPart": true, "dryRun": true, "ops": []any{objMap{"type": "primitive", "kind": "box", "width": 10, "height": 10, "depth": 10}}}
	trial := c.mustTool("build_part", batch)
	checkHome()
	batch["dryRun"] = false
	guard := trial["commitGuard"].(objMap)
	batch["ifRevision"] = guard["ifRevision"]
	c.mustTool("build_part", batch)
	if len(s.ListOpenDocs()) != 1 || s.State().Volume < 999 {
		t.Fatal("new part batch failed from Home")
	}
	c.mustTool("workspace", objMap{"action": "close"})
	checkHome()
	if _, failed, _ := c.callTool("build_part", batch); !failed {
		t.Fatal("accepted stale Home preview")
	}
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "assembly"})
	if state := s.State(); state.DocType != "assembly" || len(state.Tabs) != 1 {
		t.Fatal(state.Tabs)
	}
	path := filepath.Join(t.TempDir(), "case.osa")
	c.mustTool("workspace", map[string]any{"action": "save", "path": path})
	c.mustTool("workspace", map[string]any{"action": "close"})
	checkHome()
	entries := c.mustTool("workspace", map[string]any{"action": "recent"})["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["path"] != path {
		t.Fatal(entries)
	}
	c.mustTool("workspace", map[string]any{"action": "open", "path": path})
	if state := s.State(); state.DocType != "assembly" || len(state.Tabs) != 1 {
		t.Fatal(state.Tabs)
	}
}

func TestMCPRenderImages(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	buildPlateInActivePart(t, s, 12)
	part := s.State()
	dir := t.TempDir()
	path := filepath.Join(dir, "plate.png")
	opts := objMap{"width": 192, "height": 144, "samples": 4, "view": "front", "background": "transparent"}
	params := objMap{"render": opts, "docId": part.DocID, "ifRevision": part.Revision}
	args := objMap{"format": "render", "path": path, "params": params}
	read := func() image.Image {
		t.Helper()
		out := c.mustTool("export", args)
		data, err := os.ReadFile(args["path"].(string))
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds() != image.Rect(0, 0, 192, 144) || num(out, "width") != 192 || out["renderer"] != "cpu-raytrace" {
			t.Fatal(out, img.Bounds())
		}
		return img
	}
	img := read()
	alpha := func(x, y int) uint32 { _, _, _, a := img.At(x, y).RGBA(); return a }
	if alpha(0, 0) != 0 || alpha(96, 72) != 0 || alpha(46, 72) != 65535 {
		t.Fatal("front view lost silhouette or central through hole")
	}
	opts["appearances"] = objMap{"": "brass", "body1": "copper"}
	red, _, blue, _ := read().At(46, 72).RGBA()
	if red <= blue || s.State().Material != nil {
		t.Fatal("expected copper only in output", red, blue)
	}
	opts["appearances"] = objMap{"": "missing-material"}
	if r := c.rpc("tools/call", objMap{"name": "export", "arguments": args}); r.Error == nil || r.Error.Code != mcp.ErrCodeInvalidParams {
		t.Fatal("accepted missing material")
	}
	delete(opts, "appearances")
	if s.State().Revision != part.Revision {
		t.Fatal("render edited the part")
	}
	before, _ := os.ReadFile(path)
	params["ifRevision"] = part.Revision + 1
	if _, failed, _ := c.callTool("export", args); !failed {
		t.Fatal("stale revision rendered")
	}
	params["ifRevision"] = part.Revision
	opts["only"] = "missing"
	if _, failed, _ := c.callTool("export", args); !failed {
		t.Fatal("missing selection rendered")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("failed export replaced image")
	}
	delete(opts, "only")
	delete(params, "ifRevision")
	delete(params, "docId")
	c.mustTool("workspace", objMap{"action": "new", "docKind": "assembly"})
	for _, x := range []int{-52, 52} {
		c.mustTool("assembly", objMap{"action": "insert", "sourceDocId": part.DocID, "pos": []int{x, 0, 0}})
	}
	img = read()
	if alpha(20, 72) != 65535 || alpha(172, 72) != 65535 || alpha(96, 72) != 0 {
		t.Fatal("assembly instance poses not applied")
	}
	args["path"] = filepath.Join(dir, "assembly.jpg")
	if _, failed, _ := c.callTool("export", args); !failed {
		t.Fatal("transparent JPEG was accepted")
	}
	opts["background"] = "solid"
	opts["color"] = "#fa4010"
	opts["ground"] = false
	red, green, blue, _ := read().At(0, 0).RGBA()
	if red < 60000 || green > 19000 || blue > 7000 {
		t.Fatal(red, green, blue)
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

func TestMCPVertexHistoryDisplayAndCancelRebuild(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "front", "width": 20, "height": 15, "depth": 8})
	edge := c.mustTool("inspect", obj{"what": "edges", "limit": 1})["edges"].([]any)[0].(obj)
	for _, key := range []string{"topoId", "startVertexId", "endVertexId"} {
		id := str(edge, key)
		if id == "" {
			t.Fatal(edge)
		}
		history := c.mustTool("inspect", obj{"what": "references", "kind": "history", "id": id})
		res := history["resolution"].(obj)
		if names := cad.TopoID(id).SupportFaces(); len(names) < 2 || len(history["events"].([]any)) != len(names) {
			t.Fatal("missing supporting face events", names, history)
		}
		if res["status"] != "unchanged" || res["newTopoId"] != id {
			t.Fatal(res)
		}
	}
	budget := c.mustTool("inspect", obj{"what": "runtime", "kind": "geometry"})
	if num(budget["estimated"].(obj), "sources") != 1 || num(budget["estimated"].(obj), "gpuBytes") <= 0 {
		t.Fatal(budget)
	}
	c.mustTool("build_part", obj{"ops": []obj{{"type": "feature", "kind": "fillet", "radius": 2, "edgeFilter": "vertical"}}})
	before := s.State()
	entered, release := make(chan struct{}), make(chan struct{})
	s.activatePart = func(context.Context, *cad.Document, *cad.BuildResult, *cad.BuildResult) error {
		close(entered)
		<-release
		return nil
	}
	done := make(chan error, 1)
	go func() { _, err := s.checkedRebuild(true, nil, before.DocID, before.Revision); done <- err }()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("no rebuild job")
	}
	state := c.mustTool("inspect", obj{"what": "rebuild"})
	if num(state, "runningRevision") != float64(before.Revision) {
		t.Fatal(state)
	}
	for _, rev := range []int{before.Revision + 1, before.Revision} {
		got := c.mustTool("workspace", obj{"action": "cancel_rebuild", "docId": before.DocID, "ifRevision": rev})
		if got["cancelRequested"] != (rev == before.Revision) {
			t.Fatal(got)
		}
	}
	close(release)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatal(err)
	}
	if after := s.State(); after.Revision != before.Revision || after.BodyRev != before.BodyRev || after.Volume != before.Volume || s.CancelRebuild(before.DocID, before.Revision) {
		t.Fatal(after.Revision)
	}
}

func TestMCPHistoryCancellation(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	observer := newMCPTestClient(t, strings.TrimPrefix(c.baseURL, "http://"))
	c.mustTool("create_primitive", obj{"kind": "box", "width": 20, "height": 15, "depth": 8})
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	if _, err := s.AddRectangle(cad.V2(1, 2), cad.V2(5, 9)); err != nil {
		t.Fatal(err)
	}
	c.mustTool("workspace", obj{"action": "set_units", "units": "cm"})
	c.mustTool("workspace", obj{"action": "undo"})
	before := s.State()
	if !before.CanUndo || !before.CanRedo || before.Sketch == nil {
		t.Fatal("fixture requires both history stacks")
	}
	for _, action := range []string{"undo", "redo"} {
		entered, done := make(chan struct{}), make(chan struct{})
		s.activatePart = func(ctx context.Context, _ *cad.Document, _, _ *cad.BuildResult) error {
			close(entered)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				return fmt.Errorf("timed out waiting for cancellation")
			}
		}
		go func() {
			defer close(done)
			t.Run(action, func(sub *testing.T) {
				worker := *c
				worker.t = sub
				_, failed, text := worker.callTool("workspace", obj{"action": action, "docId": before.DocID, "ifRevision": before.Revision})
				c.nextID = worker.nextID
				if !failed || !strings.Contains(text, "重建已取消") {
					sub.Fatal(text)
				}
			})
		}()
		select {
		case <-entered:
		case <-done:
			t.Fatal("worker never entered history rebuild")
		case <-time.After(5 * time.Second):
			t.Fatal("history request blocked")
		}
		running := observer.mustTool("inspect", obj{"what": "rebuild"})
		cancel := observer.mustTool("workspace", obj{"action": "cancel_rebuild", "docId": running["docId"], "ifRevision": running["runningRevision"]})
		<-done
		if len(running) != 3 || !reflect.DeepEqual(s.State().Sketch, before.Sketch) {
			t.Fatal("reported stale build or changed the active sketch", running)
		}
		if after := s.State(); cancel["cancelRequested"] != true || after.Revision != before.Revision || after.BodyRev != before.BodyRev || after.UndoLabel != before.UndoLabel || after.RedoLabel != before.RedoLabel || after.Volume != before.Volume {
			t.Fatal("cancellation changed history", action, cancel, after.Revision)
		}
	}
	s.activatePart = nil
	if _, failed, _ := observer.callTool("inspect", obj{"what": "rebuild"}); !failed {
		t.Fatal("reported committed geometry while editing a sketch")
	}
	c.mustTool("workspace", obj{"action": "redo", "docId": before.DocID, "ifRevision": before.Revision})
	if s.State().Units != "cm" {
		t.Fatal("lost redo after cancel")
	}
}

func TestMCPCancelFilletBatch(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "front", "width": 20, "height": 15, "depth": 8})
	before := s.State()
	a := &mcpAdapter{svc: s}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	feature := obj{"type": "feature", "kind": "fillet", "radius": 2, "edgeFilter": "vertical"}
	raw, err := json.Marshal(obj{"title": "cancelled fillet", "ops": []obj{feature}, "rollbackOnError": false})
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.handleBuildPart(ctx, raw)
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].Text, context.Canceled.Error()) {
		t.Fatal(res, err)
	}
	after := s.State()
	if after.Title != before.Title || after.Revision != before.Revision || after.UndoLabel != before.UndoLabel || after.Volume != before.Volume {
		t.Fatal("cancelled fillet batch changed the active part")
	}
}

func TestMCPRebindDatumVertex(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "width": 20, "height": 15, "depth": 8})
	edge := c.mustTool("inspect", obj{"what": "edges", "limit": 1})["edges"].([]any)[0].(obj)
	c.mustTool("ref_geom", obj{"action": "point", "kind": "edge", "edgeTopoId": edge["topoId"], "datum": obj{"fraction": 0}})
	before := s.State()
	id := before.Datums[0].ID
	lookup := obj{"what": "references", "kind": "repair", "id": id}
	bindings := c.mustTool("inspect", lookup)["bindings"].([]any)
	if len(bindings) != 2 || bindings[0].(obj)["from"] != edge["startVertexId"] || bindings[0].(obj)["kind"] != "vertex" {
		t.Fatal(bindings, edge)
	}
	lookup["source"] = edge["startVertexId"]
	targets := c.mustTool("inspect", lookup)["targets"].([]any)
	if len(targets) != 1 || targets[0].(obj)["id"] != edge["endVertexId"] || targets[0].(obj)["displayBodyId"] != before.Bodies[0].ID {
		t.Fatal(targets)
	}
	params := obj{"docId": before.DocID, "revision": before.Revision, "preview": true, "replacements": obj{str(edge, "startVertexId"): edge["endVertexId"]}}
	req := obj{"action": "repair", "featureId": id, "params": params}
	c.mustTool("manage_feature", req)
	if after := s.State(); after.Revision != before.Revision || after.Datums[0].Pos != before.Datums[0].Pos {
		t.Fatal("trial changed point")
	}
	params["preview"] = false
	c.mustTool("manage_feature", req)
	if after := s.State(); after.Datums[0].Pos == before.Datums[0].Pos || *after.Datums[0].Input.Fraction != 1 {
		t.Fatal(after.Datums)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if after := s.State(); after.Datums[0].Pos != before.Datums[0].Pos || *after.Datums[0].Input.Fraction != 0 {
		t.Fatal(after.Datums)
	}
}

func TestMCPProfileRepairPreviewBatchAndUndo(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	pts := []cad.Vec2{cad.V2(0, 0), cad.V2(20, 0), cad.V2(20, 10), cad.V2(0, 10), cad.V2(0, .03)}
	var lines []obj
	for i := 0; i < 4; i++ {
		lines = append(lines, obj{"kind": "line", "pts": pts[i : i+2]})
	}
	c.mustTool("sketch", obj{"action": "add_entities", "entities": lines})
	base := s.State()
	args := obj{"action": "repair_profile", "docId": base.DocID, "ifRevision": base.Revision, "preview": true, "gapTolerance": .05}
	preview := c.mustTool("sketch", args)
	if preview["preview"] != true || num(preview["repair"].(obj), "joins") != 1 || s.State().Revision != base.Revision {
		t.Fatal(preview)
	}
	args["preview"] = false
	committed := c.mustTool("sketch", args)
	if num(committed, "revision") != float64(s.State().Revision) || c.mustTool("sketch", obj{"action": "check_profile"})["extrudable"] != true {
		t.Fatal(committed)
	}
	if _, bad, _ := c.callTool("sketch", args); !bad {
		t.Fatal("stale profile edit")
	}
	if undo := s.Undo(); !reflect.DeepEqual(undo.Sketch.Entities, base.Sketch.Entities) || len(undo.Sketch.Constraints) != 0 {
		t.Fatal(undo.Sketch)
	}
	c.mustTool("sketch", obj{"action": "cancel"})
	op := func(params obj) obj { return obj{"type": "sketch", "params": params} }
	c.mustTool("build_part", obj{"ops": []obj{op(obj{"action": "begin", "plane": "front"}), op(obj{"action": "add_entities", "entities": lines}), op(obj{"action": "repair_profile"}), op(obj{"action": "check_profile"}), op(obj{"action": "finish"})}})
	if len(s.State().Sketches) != 1 {
		t.Fatal("missing batch sketch")
	}
}

func TestMCPAxisInference(t *testing.T) {
	type obj = map[string]any
	s, in, base := moveFixture(t)
	c := referenceClient(t, s)
	move := obj{"action": "move", "entityId": in.EntityID, "pointIndex": 1, "point": []int{31, 9}, "contacts": []obj{{"kind": "horizontal"}}, "preview": true}
	if result := c.mustTool("sketch", move); num(result, "dof") != float64(base.Dof-1) || s.State().Revision != in.Revision {
		t.Fatal(result)
	}
	delete(move, "preview")
	c.mustTool("sketch", move)
	if got := s.State().Sketch; got.Dof != base.Dof-1 || !got.Constraints[0].Inferred {
		t.Fatal(got)
	}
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
	if !bytes.Contains(b, []byte("/BaseFont /OpenSolidDrawingGB")) || !bytes.Contains(b, []byte("/FontFile2")) {
		t.Fatal("drawing PDF did not embed the GB lettering face")
	}
	for format, want := range map[string]string{"svg": "data:font/woff2;base64,", "dxf": "\nOpenSolidDrawingGB.ttf\n"} {
		path := filepath.Join(filepath.Dir(dest), "安装板."+format)
		c.mustTool("export", map[string]any{"format": format, "path": path})
		data, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Contains(data, []byte(want)) {
			t.Fatalf("drawing %s export is missing the default lettering: %v", format, readErr)
		}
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

func TestMCPNavigationSummary(t *testing.T) {
	c := referenceClient(t, newSolid())
	reply := c.mustTool("inspect", map[string]any{"what": "runtime", "kind": "navigation"})
	if reply["viewport"] != "headless" || reply["navigation"] != nil || len(reply) != 2 {
		t.Fatal(reply)
	}
	raw := map[string]any{"docType": "part", "navigation": map[string]any{
		"displayLink": true, "blurredFrames": 36.0, "fallback": true, "over24Ms": 3.0, "width": 1200.0, "positions": []float64{1, 2, 3}, "calls": []int{1},
	}}
	if !reflect.DeepEqual(compactRuntimeInfo(raw)["navigation"], map[string]any{"displayLink": true, "blurredFrames": 36.0, "fallback": true, "over24Ms": 3.0, "width": 1200.0}) {
		t.Fatal(compactRuntimeInfo(raw))
	}
	raw["navigation"] = map[string]any{"fenceFrames": 24, "fenceMedianMs": 14.0, "fenceP95Ms": 21.0, "samples": []float64{1, 2, 3}}
	if !reflect.DeepEqual(compactRuntimeInfo(raw)["navigation"], map[string]any{"fenceFrames": 24, "fenceMedianMs": 14.0, "fenceP95Ms": 21.0}) {
		t.Fatal(compactRuntimeInfo(raw))
	}
	raw["docType"] = "assembly"
	raw["navigation"] = map[string]any{"deferredAssemblyEdges": true, "culledAssemblyCopies": 240, "copies": []string{"c1"}}
	if !reflect.DeepEqual(compactRuntimeInfo(raw)["navigation"], map[string]any{"deferredAssemblyEdges": true, "culledAssemblyCopies": 240}) {
		t.Fatal(compactRuntimeInfo(raw))
	}
}

func TestMCPWorkspaceDiagnostics(t *testing.T) {
	home := compactRuntimeInfo(map[string]any{"docType": "home", "homeUI": "appkit", "homeVisible": true, "workspaceVisible": false, "folders": []string{"private"}})
	if len(home) != 4 || home["homeUI"] != "appkit" || home["homeVisible"] != true || home["workspaceVisible"] != false {
		t.Fatal(home)
	}
	c := referenceClient(t, newSolid())
	idle := c.mustTool("inspect", map[string]any{"what": "runtime", "kind": "progress"})
	if len(idle) != 1 || idle["visible"] != false {
		t.Fatal(idle)
	}
	got := c.mustTool("inspect", map[string]any{"what": "runtime", "kind": "workspace"})
	if len(got) != 3 || got["canvasOnly"] != nil || got["workspaceUI"] != nil || got["viewport"] != "headless" {
		t.Fatal(got)
	}
	info := compactRuntimeInfo(map[string]any{"workspaceUI": "mygo", "canvasOnly": true, "layers": []string{"private"}, "viewport": "svg", "webglProfile": "software"})
	if len(info) != 3 || info["canvasOnly"] != true || info["workspaceUI"] != "mygo" || info["viewport"] != "svg" {
		t.Fatal(info)
	}
	for _, profile := range []string{"standard", "compatibility", "software"} {
		info := compactRuntimeInfo(map[string]any{"viewport": "webgl2", "webglProfile": profile})
		if info["webglProfile"] != profile {
			t.Fatal(info)
		}
	}
	if info := compactRuntimeInfo(map[string]any{"viewport": "webgl2", "webglProfile": []string{"private"}}); len(info) != 1 {
		t.Fatal(info)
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

func TestMCPConvertCornerBesideSplitFace(t *testing.T) {
	t.Setenv("OPEN_SOLID_OCCT_WORKER", filepath.Join(t.TempDir(), "absent"))
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_feature", objMap{
		"kind": "extrude", "plane": "front", "depth": 10,
		"profile": objMap{"kind": "rect", "a": []int{0, 0}, "b": []int{40, 30}},
	})
	c.mustTool("create_feature", objMap{
		"kind": "extrude", "op": "cut", "plane": "front", "through": true,
		"profile": objMap{"kind": "rect", "a": []int{-2, 12}, "b": []int{8, 18}},
	})
	var source string
	for _, edge := range c.mustTool("inspect", objMap{"what": "edges", "limit": 80})["edges"].([]any) {
		item := edge.(objMap)
		a, b := item["start"].([]any), item["end"].([]any)
		if item["kind"] == "line" && a[0] == 0.0 && b[0] == 0.0 && a[1] == 30.0 && b[1] == 30.0 {
			source = str(item, "topoId")
			break
		}
	}
	if source == "" {
		t.Fatal("missing the corner beside the cut")
	}
	c.mustTool("sketch", objMap{"action": "begin", "plane": "top"})
	c.mustTool("sketch", objMap{"action": "convert", "edgeTopoId": source})
	if e := s.State().Sketch.Entities[0]; e.Projection == nil || string(e.Projection.EdgeID) != source || math.Abs(e.Pts[0].Dist(e.Pts[1])-10) > 1e-8 {
		t.Fatalf("wrong linked segment: %+v", e)
	}
	c.mustTool("sketch", objMap{"action": "finish"})
}

func TestMCPFaceSketchProjectsVertexAndSnapsDrawing(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "Front", "width": 40, "height": 25, "depth": 12})
	top := c.mustTool("inspect", obj{"what": "faces", "normal": []float64{0, 0, 1}})["faces"].([]any)[0].(obj)
	c.mustTool("sketch", obj{"action": "begin", "faceTopoId": top["topoId"]})
	c.mustTool("sketch", obj{"action": "convert", "faceTopoId": top["topoId"]})
	converted := s.State().Sketch
	e := converted.Entities[0]
	edge := e.Projection.EdgeID
	c.mustTool("sketch", obj{"action": "convert", "edgeTopoId": edge, "edgeEndpoint": "start"})
	sk := s.State().Sketch
	vertex := sk.Entities[4]
	if vertex.Kind != cad.EntityPoint || vertex.Projection.Endpoint != "start" || !vertex.Construction ||
		(vertex.Pts[0].Dist(e.Pts[0]) > 1e-7 && vertex.Pts[0].Dist(e.Pts[1]) > 1e-7) {
		t.Fatalf("source vertex was not projected along with its edge: %+v", vertex)
	}
	picked := cad.PointRef{Entity: vertex.ID, Point: 0}
	a, b := vertex.Pts[0], e.Pts[0].Add(e.Pts[1]).Scale(0.5)
	n, err := s.AddEntityEx(EntityInput{Kind: "line", Pts: []cad.Vec2{a, b}}, []RelationInput{
		{Kind: "coincident", A: cad.PointRef{Entity: "__new__", Point: 0}, B: picked},
		{Kind: "midpoint", A: cad.PointRef{Entity: "__new__", Point: 1}, Refs: []string{e.ID}},
	})
	if err != nil || len(n.Sketch.RedundantIDs) != 0 || len(n.Sketch.Constraints) != 2 {
		t.Fatalf("line snap failed: %v, %+v", err, n.Sketch)
	}
	center := a.Add(cad.V2(5, 0))
	n, err = s.AddEntityEx(EntityInput{Kind: "circle", Pts: []cad.Vec2{center}, Radius: 5}, []RelationInput{
		{Kind: "pointOnCircle", A: picked, Refs: []string{"__new__"}},
	})
	if err != nil || len(n.Sketch.Constraints) != 3 || len(n.Sketch.RedundantIDs) != 0 ||
		math.Abs(n.Sketch.Entities[len(n.Sketch.Entities)-1].Radius-5) > 1e-8 {
		t.Fatalf("circle snap failed: %v, %+v", err, n.Sketch)
	}
	var rearEdge string
	for _, raw := range c.mustTool("inspect", obj{"what": "edges"})["edges"].([]any) {
		e := raw.(obj)
		if e["start"].([]any)[2] == float64(0) && e["end"].([]any)[2] == float64(0) {
			rearEdge = str(e, "topoId")
			break
		}
	}
	if rearEdge == "" {
		t.Fatal("missing edge parallel to and behind sketch support")
	}
	c.mustTool("sketch", obj{"action": "convert", "edgeTopoId": rearEdge})
	if p := s.State().Sketch.Entities[len(n.Sketch.Entities)].Projection; p == nil || string(p.EdgeID) != rearEdge {
		t.Fatalf("explicit conversion lost the off-plane source: %+v", p)
	}
	c.mustTool("sketch", obj{"action": "finish"})
	path := filepath.Join(t.TempDir(), "face-projection.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	opened, err := newSolid().OpenPath(path)
	if err != nil || opened.Sketches[1].Entities[4].Projection.Endpoint != "start" {
		t.Fatalf("vertex projection did not survive reopening: %v", err)
	}
}

func TestMCPDimensionUsesModelEdgeWithoutPreconverting(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "Front", "width": 40, "height": 25, "depth": 12})
	top := c.mustTool("inspect", obj{"what": "faces", "normal": []float64{0, 0, 1}})["faces"].([]any)[0].(obj)
	var edge obj
	for _, raw := range c.mustTool("inspect", obj{"what": "edges"})["edges"].([]any) {
		e := raw.(obj)
		if e["start"].([]any)[2] == float64(12) && e["end"].([]any)[2] == float64(12) {
			edge = e
			break
		}
	}
	if edge == nil {
		t.Fatal("missing support edge")
	}
	c.mustTool("sketch", obj{"action": "begin", "faceTopoId": top["topoId"]})
	in := obj{"kind": "distance", "reference": true, "value": edge["length"], "dir": "aligned",
		"a": obj{"entity": "@edge", "point": 0}, "b": obj{"entity": "@edge", "point": 1},
		"modelRefs": []obj{{"id": "@edge", "edge": obj{"topoId": edge["topoId"]}}}}
	in["b"] = obj{"entity": "@edge", "point": 50}
	if _, failed, _ := c.callTool("sketch", obj{"action": "add_dimension", "dimension": in}); !failed || len(s.State().Sketch.Entities) != 0 {
		t.Fatal("invalid dimension left a projected entity behind")
	}
	in["b"] = obj{"entity": "@edge", "point": 1}
	c.mustTool("sketch", obj{"action": "add_dimension", "dimension": in})
	sk := s.State().Sketch
	if len(sk.Entities) != 1 || len(sk.Constraints) != 1 || !sk.Entities[0].Construction || sk.Constraints[0].Driving ||
		sk.Constraints[0].A.Entity != sk.Entities[0].ID || sk.Constraints[0].B.Entity != sk.Entities[0].ID {
		t.Fatalf("unexpected reference dimension or source: %+v", sk)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if restored := s.State().Sketch; len(restored.Entities) != 0 || len(restored.Constraints) != 0 {
		t.Fatal("undo must remove both reference and dimension")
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

func TestMCPSheetMetalBatchAndFlatExport(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	sheet := map[string]any{"kind": "sheet", "sheet": drilledSheetInput().Sheet}
	ops := []any{map[string]any{"type": "feature", "params": sheet}, map[string]any{"type": "configure", "params": map[string]any{"action": "create", "name": "加宽", "parameters": map[string]string{"$last.width": "50"}}}}
	c.mustTool("build_part", map[string]any{"ops": ops})
	got := c.mustTool("inspect", map[string]any{"what": "flat", "limit": 1})
	if num(got, "width") != 50 || num(got, "holeCount") != 4 || num(got, "bendCount") != 2 || len(got["holes"].([]any)) != 1 || got["truncated"] != true {
		t.Fatal(got)
	}
	path := filepath.Join(t.TempDir(), "展开.dxf")
	c.mustTool("export", map[string]any{"format": "flat-dxf", "path": path})
	if raw, err := os.ReadFile(path); err != nil || bytes.Count(raw, []byte("CIRCLE\n8\nHOLES")) != 4 {
		t.Fatal("flat DXF", err)
	}
	if len(s.Undo().Features) != 0 {
		t.Fatal("batch undo")
	}
	if _, bad, _ := c.callTool("inspect", map[string]any{"what": "flat"}); !bad {
		t.Fatal("non-sheet blank")
	}
	snap := c.mustTool("create_feature", sheet)
	id := str(snap, "createdId")
	update := func(p map[string]any) map[string]any {
		return map[string]any{"action": "update", "featureId": id, "params": map[string]any{"sheet": p}}
	}
	c.mustTool("manage_feature", update(map[string]any{"angles": []float64{60, -45}}))
	flat := c.mustTool("inspect", map[string]any{"what": "flat"})
	if num(flat, "width") != 45 || len(flat["holes"].([]any)) != 4 || math.Abs(num(flat, "length")-(90+3.8*105*math.Pi/180)) > 0.0001 {
		t.Fatal("missing patch fields", flat)
	}
	rev := s.State().Revision
	if _, bad, _ := c.callTool("manage_feature", update(map[string]any{"width": 5})); !bad || rev != s.State().Revision {
		t.Fatal("touching edge accepted")
	}
	if _, bad, _ := c.callTool("build_part", map[string]any{"ops": []any{map[string]any{"type": "manage_feature", "params": update(map[string]any{"width": 60})}, ops[0]}}); !bad || rev != s.State().Revision {
		t.Fatal("second base in batch")
	}
	if got := c.mustTool("inspect", map[string]any{"what": "flat"}); num(got, "width") != 45 {
		t.Fatal("partial update")
	}
}

func TestMCPDrawingTolerance(t *testing.T) {
	s, _, _, _, v := plateDrawing(t)
	c := referenceClient(t, s)
	d := thicknessDim(v)
	p := 3
	d.Limits = &cad.DimensionTolerance{Kind: "deviation", Upper: 0.021, Precision: &p}
	added := c.mustTool("drawing", map[string]any{"action": "add_dimension", "dimension": d})
	id := str(added, "createdId")
	inspect := func(want string) {
		t.Helper()
		out := c.mustTool("drawing", map[string]any{"action": "inspect", "dimensionId": id})
		dims := out["dimensions"].([]any)
		if len(dims) != 1 || str(dims[0].(map[string]any), "label") != want {
			t.Fatalf("want %s, got %v", want, dims)
		}
	}
	inspect("12.000 +0.021/0.000")
	set := func(kind string, up, low float64) map[string]any {
		return map[string]any{"action": "set_tolerance", "dimensionId": id, "limits": map[string]any{"kind": kind, "upper": up, "lower": low}}
	}
	rev := s.State().Revision
	if _, bad, _ := c.callTool("drawing", set("limits", -2, 1)); !bad || s.State().Revision != rev {
		t.Fatal("reversed limits accepted")
	}
	c.mustTool("drawing", set("limits", .02, -.01))
	inspect("11.99 - 12.02")
	c.mustTool("drawing", map[string]any{"action": "move_dimension", "dimensionId": id, "pos": []float64{275, 190}})
	row := c.mustTool("drawing", map[string]any{"action": "inspect", "dimensionId": id})["dimensions"].([]any)[0].(map[string]any)
	a := row["pos"].([]any)
	if a[0] != float64(275) || a[1] != float64(190) || row["status"] != "linked" {
		t.Fatal("moved dimension", row)
	}
	c.mustTool("drawing", set("none", 0, 0))
	inspect("12")
	c.mustTool("workspace", map[string]any{"action": "undo"})
	inspect("11.99 - 12.02")
}

func TestMCPMechanicalMateDrive(t *testing.T) {
	s, _, in := driveFixture(t)
	c := referenceClient(t, s)
	out := c.mustTool("assembly", map[string]any{"action": "mate", "mateKind": "gear", "refA": in.RefA, "refB": in.RefB, "value": .5})
	id := str(out, "createdId")
	if id == "" {
		t.Fatal(out)
	}
	move := map[string]any{"action": "drive_mate", "driver": "A", "mateId": id, "value": 810}
	changed := c.mustTool("assembly", move)
	if d := changed["drive"].(map[string]any); math.Abs(num(d, "angleA")-810) > 1e-5 || math.Abs(num(d, "angleB")+405) > 1e-5 {
		t.Fatal(d)
	}
	row := c.mustTool("assembly", map[string]any{"action": "inspect"})["mates"].([]any)[0].(map[string]any)
	if str(row, "kind") != "gear" || math.Abs(num(row["drive"].(map[string]any), "angleB")+405) > 1e-5 {
		t.Fatal(row)
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	assertServiceDrive(t, s.State(), 0, 0, 0)
	move["driver"] = "bad"
	if _, failed, _ := c.callTool("assembly", move); !failed {
		t.Fatal("invalid driver accepted")
	}
	assertServiceDrive(t, s.Redo(), 810, -405, 0)
}

func TestMCPRuntimeOnlyActivePresentation(t *testing.T) {
	for kind, keys := range map[string][]string{"part": {"projection", "selectionFilters", "features", "visibleSurfaces", "datumPoints", "datumFrames", "modelDimensions", "sketchCorners", "cornerDimensions", "sketchIssues", "sketchDimensions"}, "assembly": {"projection", "selectionFilters", "components", "assemblyLeaves", "mates"}, "drawing": {"views", "dimensions"}} {
		raw := map[string]any{"docType": kind, "projection": "orthographic", "selectionFilters": []string{"edge", "face"}, "features": 1, "visibleSurfaces": 1, "components": 2, "assemblyLeaves": 6, "mates": 3, "views": 4, "dimensions": 5, "datumPoints": 2, "datumFrames": 1, "modelDimensions": 6, "sketchCorners": 2, "cornerDimensions": 3, "sketchIssues": 2, "sketchDimensions": 5,
			"boot": "ready", "visible": false, "rawData": []int{1, 2}, "text": "private label"}
		compact := compactRuntimeInfo(raw)
		if len(compact) != 3+len(keys) || compact["boot"] != "ready" || compact["visible"] != false || compact["docType"] != kind {
			t.Fatal(kind, compact)
		}
		for _, k := range keys {
			if !reflect.DeepEqual(compact[k], raw[k]) {
				t.Fatal(k, compact)
			}
		}
	}
}

func TestMCPDrawingShadingPreview(t *testing.T) {
	s, _, _, snap, _ := plateDrawing(t)
	c := referenceClient(t, s)
	var view *cad.ProjectedViewResult
	for _, vs := range snap.Drawing.Views {
		if vs.View.Orientation == "iso" {
			view = s.ws.activeTab().drwBuild.Views[vs.View.ID]
			break
		}
	}
	if view == nil || len(view.ShadedTris) == 0 {
		t.Fatal("missing shaded projection")
	}
	view.ShadedPNG, view.ShadedPaths = "private-png", nil
	if summary := (&mcpAdapter{svc: s}).mutationSummary(""); summary.RasterViews != 1 {
		t.Fatal(summary)
	}
	raw, err := json.Marshal(c.mustTool("drawing", map[string]any{"action": "inspect"}))
	if err != nil || !bytes.Contains(raw, []byte(`"shadingPreview":"raster"`)) || !bytes.Contains(raw, []byte(`"shading":"clipped"`)) || bytes.Contains(raw, []byte("private-png")) || bytes.Contains(raw, []byte("shadedTris")) {
		t.Fatal(string(raw), err)
	}
	for _, kind := range []string{"part", "assembly", "drawing"} {
		info := compactRuntimeInfo(map[string]any{"docType": kind, "rasterViews": 1, "shadedPng": "private-png"})
		if (info["rasterViews"] == 1) != (kind == "drawing") || info["shadedPng"] != nil {
			t.Fatal(info)
		}
	}
}

func TestMCPDrillPointAndHoleSections(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	hole := map[string]any{
		"kind": "hole", "plane": "front", "offset": 24, "points": [][]float64{{-12, 0}, {12, 0}},
		"depth": 12, "diameter": 8, "countersink": 14, "countersinkAngle": 90, "drillPointAngle": 135,
	}
	request := map[string]any{"newPart": true, "ops": []map[string]any{
		{"type": "primitive", "params": map[string]any{"kind": "box", "width": 60, "height": 40, "depth": 24}},
		{"type": "feature", "params": hole},
	}}
	batch := c.mustTool("build_part", request)
	if !batch["check"].(map[string]any)["watertight"].(bool) {
		t.Fatal("open mesh")
	}
	id := s.State().Features[1].ID
	check := func(angle, total float64) {
		t.Helper()
		q := c.mustTool("inspect", map[string]any{"what": "features", "featureId": id})
		item := q["features"].([]any)[0].(map[string]any)
		h := item["hole"].(map[string]any)
		if num(h, "pointAngle") != angle || math.Abs(num(h, "headDepth")-3) > 1e-7 || math.Abs(num(h, "totalDepth")-total) > 1e-7 {
			t.Fatal(h)
		}
	}
	check(135, 13.65685424949238)
	update := map[string]any{"action": "update", "featureId": id, "params": map[string]any{"drillPointAngle": 0}}
	c.mustTool("manage_feature", update)
	check(0, 12)
	before := s.State()
	for _, bad := range []map[string]any{{"drillPointAngle": 180}, {"depth": 2}, {"countersinkAngle": 200}, {"diameter": 15}} {
		update["params"] = bad
		if _, failed, _ := c.callTool("manage_feature", update); !failed || s.State().Revision != before.Revision {
			t.Fatal("invalid edit mutated part", bad)
		}
	}
	hole["points"] = [][]float64{{1, 0}, {2, 0}}
	if _, failed, _ := c.callTool("build_part", request); !failed || s.State().DocID != before.DocID {
		t.Fatal("overlapping holes escaped batch rollback")
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	check(135, 13.65685424949238)
	c.mustTool("workspace", map[string]any{"action": "redo"})
	check(0, 12)
}

func TestMCPDetailPropagateAndHollow(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	box := map[string]any{"kind": "box", "plane": "top", "width": 80, "height": 60, "depth": 30}
	round := map[string]any{"kind": "fillet", "radius": 6, "edgeFilter": "vertical"}
	batch := func(last map[string]any) map[string]any {
		ops := []map[string]any{{"type": "primitive", "params": box}, {"type": "feature", "params": round}}
		if last != nil {
			ops = append(ops, map[string]any{"type": "feature", "params": last})
		}
		return map[string]any{"newPart": true, "ops": ops}
	}
	c.mustTool("build_part", batch(nil))
	edges := c.mustTool("inspect", map[string]any{"what": "edges", "limit": 100})["edges"].([]any)
	var id string
	for _, obj := range edges {
		e := obj.(map[string]any)
		if e["kind"] == "arc" && num(e, "radius") == 6 && e["center"].([]any)[1].(float64) > 29 {
			id = str(e, "topoId")
			break
		}
	}
	if id == "" {
		t.Fatal("missing top arc")
	}
	chamfer := map[string]any{"kind": "chamfer", "edgeTopoIds": []string{id}, "distance": 2, "tangentProp": true}
	fid := str(c.mustTool("create_feature", chamfer), "createdId")
	info := func(id string) map[string]any {
		t.Helper()
		return c.mustTool("inspect", map[string]any{"what": "features", "featureId": id})["features"].([]any)[0].(map[string]any)
	}
	f := info(fid)
	if num(f, "selectedEdges") != 1 || num(f, "detailEdges") != 8 || f["tangentProp"] != true {
		t.Fatal(f)
	}
	start := s.State()
	if _, bad, _ := c.callTool("manage_feature", map[string]any{"action": "update", "featureId": fid, "params": map[string]any{"tangentProp": false}}); !bad || s.State().Revision != start.Revision {
		t.Fatal("incomplete chain changed history")
	}
	shell := map[string]any{"kind": "shell", "thickness": 2, "faceFilter": "top"}
	round["radius"] = 31
	if _, bad, _ := c.callTool("build_part", batch(shell)); !bad || s.State().DocID != start.DocID {
		t.Fatal("overlap was not atomic")
	}
	round["radius"] = 6
	c.mustTool("build_part", batch(shell))
	fid = s.State().Features[2].ID
	if info(fid)["shellOutward"] != false {
		t.Fatal("inward default")
	}
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": fid, "params": map[string]any{"shellOutward": true, "thickness": 3}})
	if info(fid)["shellOutward"] != true {
		t.Fatal("no outward shell")
	}
	c.mustTool("workspace", map[string]any{"action": "undo"})
	if info(fid)["shellOutward"] != false {
		t.Fatal("undo")
	}
	c.mustTool("workspace", map[string]any{"action": "redo"})
	requireOCCT(t)
	out := c.mustTool("export", map[string]any{"format": "step-exact", "path": filepath.Join(t.TempDir(), "外壳.step")})
	model := out["exact"].(map[string]any)["model"].(map[string]any)
	if math.Abs(num(model, "volume")-(roundedArea(86, 66, 9)*33-roundedArea(80, 60, 6)*30)) > .0002 {
		t.Fatal(model)
	}
}

func TestMCPDetailAngleAndDoubleDistance(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "top", "width": 80, "height": 60, "depth": 30})
	feat := map[string]any{"kind": "chamfer", "edgeFilter": "vertical", "distance": 3, "chamferAngle": 30, "reverse": true}
	id := str(c.mustTool("create_feature", feat), "createdId")
	sn := s.State()
	if math.Abs(sn.Volume-(144000-4*30.*3*3*math.Tan(math.Pi/6)/2)) > .001 {
		t.Fatal("angle", sn.Volume)
	}
	op := map[string]any{"action": "update", "featureId": id, "params": map[string]any{"distance2": 4}}
	if _, bad, _ := c.callTool("manage_feature", op); !bad || s.State().Revision != sn.Revision {
		t.Fatal("distance and angle conflict")
	}
	op["params"] = map[string]any{"distance2": 4, "chamferAngle": 0}
	c.mustTool("manage_feature", op)
	if math.Abs(s.State().Volume-(144000-4*30.*3*4/2)) > .001 {
		t.Fatal("double distance")
	}
}

func TestMCPSketchCornerBatchDimensions(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	type obj = map[string]any
	sketch := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	steps := []obj{
		sketch(obj{"action": "begin", "plane": "front"}),
		sketch(obj{"action": "add_entities", "entities": []obj{{"kind": "rect", "a": []float64{0, 0}, "b": []float64{80, 50}}}}),
		sketch(obj{"action": "add_relation", "relation": obj{"kind": "fixed", "a": obj{"entity": "$1", "point": 0}}}),
		sketch(obj{"action": "add_dimension", "dimension": obj{"kind": "distance", "a": obj{"entity": "$1", "point": 0}, "b": obj{"entity": "$1", "point": 1}, "value": 80}}),
		sketch(obj{"action": "add_dimension", "dimension": obj{"kind": "distance", "refs": []string{"$1", "$3"}, "value": 50}}),
		sketch(obj{"action": "fillet", "idA": "$4", "idB": "$1", "radius": 6}),
		sketch(obj{"action": "chamfer", "idA": "$1", "idB": "$2", "d1": 7, "d2": 3}),
		sketch(obj{"action": "check_profile"}),
		sketch(obj{"action": "finish"}),
		{"type": "feature", "params": obj{"kind": "extrude", "sketchId": "$last", "depth": 8}},
	}
	unchangedSketch(t, s, func() {
		fail := append([]obj{}, steps...)
		fail[6] = sketch(obj{"action": "chamfer", "idA": "$1", "idB": "$2", "d1": 77})
		if _, bad, msg := c.callTool("build_part", obj{"ops": fail}); !bad {
			t.Fatal("accepted overlapping setbacks", msg)
		}
		fail[6] = sketch(obj{"action": "fillet", "idA": "$19", "idB": "$1", "radius": 3})
		if _, bad, msg := c.callTool("build_part", obj{"ops": fail}); !bad {
			t.Fatal("accepted missing side", msg)
		}
	})
	c.mustTool("build_part", obj{"ops": steps})
	before := s.State()
	if len(before.Features) != 1 || math.Abs(before.Volume-(80*50-7.*3/2-36*(1-math.Pi/4))*8) > 1 {
		t.Fatal("unexpected volume", before.Volume)
	}
	lookup := func() obj {
		report := c.mustTool("inspect", obj{"what": "sketches"})
		raw, _ := json.Marshal(report)
		if bytes.Contains(raw, []byte("regionTris")) || bytes.Contains(raw, []byte("vertices")) {
			t.Fatal("raw mesh exposed")
		}
		return report["sketches"].([]any)[0].(obj)
	}
	info := lookup()
	corners := info["corners"].([]any)
	if len(corners) != 2 || corners[1].(obj)["idA"] != info["entities"].([]any)[0].(obj)["id"] || len(info["dimensions"].([]any)) != 5 {
		t.Fatal("missing compact corner info", info)
	}
	rad := corners[0].(obj)["dimensionIds"].([]any)[0]
	ch := corners[1].(obj)["dimensionIds"].([]any)
	c.mustTool("sketch", obj{"action": "edit", "sketchId": info["id"]})
	unchangedSketch(t, s, func() {
		for _, p := range []obj{
			{"action": "chamfer", "idA": "$2", "idB": "$3", "d1": 3, "d2": 0},
			{"action": "update_dimension", "dimensionId": rad, "value": 60},
		} {
			if _, bad, _ := c.callTool("sketch", p); !bad {
				t.Fatal("invalid edit accepted", p)
			}
		}
	})
	c.mustTool("sketch", obj{"action": "update_dimension", "dimensionId": rad, "value": 9})
	c.mustTool("build_part", obj{"ops": []obj{sketch(obj{"action": "update_dimension", "dimensionId": ch[1], "value": 6})}})
	last := c.mustTool("sketch", obj{"action": "chamfer", "idA": "$2", "idB": "$3", "d1": 4})
	if last["createdId"] == nil || lookup()["corners"].([]any)[2].(obj)["id"] != last["createdId"] {
		t.Fatal("missing created id", last)
	}
	c.mustTool("sketch", obj{"action": "delete_entities", "entityIds": []any{last["createdId"]}})
	if len(lookup()["corners"].([]any)) != 2 {
		t.Fatal("corner not restored")
	}
	c.mustTool("sketch", obj{"action": "finish"})
	if got := s.State().Volume; math.Abs(got-(80*50-7.*6/2-81*(1-math.Pi/4))*8) > 2 {
		t.Fatal("edits did not propagate", got)
	}
}

func TestMCPDatumBatchAndMeasurement(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	type obj = map[string]any
	ref := func(p obj) obj { return obj{"type": "ref_geom", "params": p} }
	ops := []obj{
		ref(obj{"action": "add_plane", "kind": "offset", "base": "front", "offset": 15}),
		ref(obj{"action": "point", "kind": "planes", "datum": obj{"refs": []string{"$rp1", "top", "right"}}}),
		ref(obj{"action": "point", "kind": "xyz", "origin": []float64{0, 10, 15}}),
		ref(obj{"action": "frame", "datum": obj{"originId": "$pt1", "xRef": "$pt2", "yRef": "X", "flipY": true}}),
		{"type": "primitive", "params": obj{"kind": "box", "plane": "$cs", "width": 80, "height": 40, "depth": 12}},
	}
	unchangedSketch(t, s, func() {
		bad := append(slices.Clone(ops), ref(obj{"action": "frame", "datum": obj{"xRef": "$pt9"}}))
		if _, fail, _ := c.callTool("build_part", obj{"ops": bad}); !fail {
			t.Fatal("invalid datum not rolled back")
		}
	})
	c.mustTool("build_part", obj{"ops": ops})
	state := s.State()
	if len(state.Datums) != 3 || len(state.Sketches) != 1 || state.Sketches[0].SupportRef.Kind != "refFrame" || state.Sketches[0].Plane.Origin.Z != 15 {
		t.Fatal("frame not used")
	}
	pt, pt2, frame := state.Datums[0].ID, state.Datums[1].ID, state.Datums[2].ID
	r := c.mustTool("inspect", obj{"what": "references", "frameId": frame})
	if num(r, "count") != 4 || r["references"].([]any)[2].(obj)["origin"].([]any)[0].(float64) != 10 {
		t.Fatal(r)
	}
	data, _ := json.Marshal(r)
	if len(data) > 1300 || bytes.Contains(data, []byte("triangles")) || bytes.Contains(data, []byte("positions")) {
		t.Fatal("verbose or raw references", string(data))
	}
	if got := c.mustTool("inspect", obj{"what": "mass", "frameId": frame}); got["centerOfMass"].([]any)[2].(float64) != 6 {
		t.Fatal(got)
	}
	m := c.mustTool("inspect", obj{"what": "measure", "refs": []obj{{"kind": "refPoint", "id": pt2}}, "frameId": frame})
	if num(m, "dx") != 10 || num(m, "dy") != 0 || num(m, "dz") != 0 {
		t.Fatal(m)
	}
	out := c.mustTool("export", obj{"format": "obj", "frameId": frame, "path": filepath.Join(t.TempDir(), "local.obj")})
	if num(out, "bytes") < 1 || out["frameId"] != frame {
		t.Fatal(out)
	}
	unchangedSketch(t, s, func() {
		for _, arg := range []obj{
			{"action": "point", "kind": "xyz", "origin": []float64{9}},
			{"action": "frame", "id": frame, "datum": obj{"xRef": pt, "originId": pt}},
			{"action": "delete_datum", "id": pt},
			{"action": "delete_datum", "id": state.Features[0].ID},
		} {
			if _, fail, _ := c.callTool("ref_geom", arg); !fail {
				t.Fatal(arg)
			}
		}
	})
	c.mustTool("ref_geom", obj{"action": "point", "id": pt2, "origin": []float64{0, -20, 15}})
	if s.State().Sketches[0].Plane.XDir.Y != -1 {
		t.Fatal("direction did not reverse")
	}
	c.mustTool("ref_geom", obj{"action": "delete_datum", "id": frame, "cascade": true})
	if z := s.State(); len(z.Features) != 0 || len(z.Datums) != 2 {
		t.Fatal(z.Features)
	}
	if z := s.Undo(); len(z.Datums) != 3 || len(z.Features) != 1 {
		t.Fatal("undo")
	}
}

func TestMCPLegacyMidpointEdit(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	if _, err := s.OpenPath("testdata/r3/fixture-frame.osd"); err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	read := func() obj {
		return c.mustTool("inspect", obj{"what": "references", "id": "pt17"})["references"].([]any)[0].(obj)
	}
	before := read()
	if before["startVertexId"] != nil || num(before, "fraction") != .5 || before["error"] != nil {
		t.Fatal(before)
	}
	c.mustTool("ref_geom", obj{"action": "point", "id": "pt17", "kind": "edge", "edgeTopoId": before["edgeTopoId"], "datum": obj{"fraction": .25}})
	after := read()
	if str(after, "startVertexId") == "" || after["edgeTopoId"] != before["edgeTopoId"] || num(after, "fraction") != .25 || after["error"] != nil {
		t.Fatal(after)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if back := read(); !reflect.DeepEqual(before, back) {
		t.Fatal("undo migrated the old reference", back)
	}
}

func TestMCPFixtureFrameExactAndMeasurement(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	if _, err := s.OpenPath("testdata/r3/fixture-frame.osd"); err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	id := s.State().Datums[1].Input.EdgeID
	e := obj{"edgeTopoId": id}
	r := c.mustTool("inspect", obj{"what": "measure", "refs": []obj{e}, "frameId": "cs19"})
	if num(r, "radius") != 10 || math.Abs(num(r, "length")-math.Pi*20) > 0.0001 {
		t.Fatal(r)
	}
	m := c.mustTool("inspect", obj{"what": "measure", "refs": []obj{{"kind": "refPoint", "id": "pt17"}, e}, "frameId": "cs19"})
	if num(m, "distance") != 20 || num(m, "dx") != 20 || len(m["closest"].([]any)) != 2 {
		t.Fatal(m)
	}
	if _, bad, _ := c.callTool("inspect", obj{"what": "measure", "refs": []obj{e}, "frameId": "bad"}); !bad {
		t.Fatal("missing output frame")
	}
	requireOCCT(t)
	before := s.State()
	props := c.mustTool("inspect", obj{"what": "exact", "frameId": "cs19", "density": 2700})
	mass := props["massProperties"].(obj)
	center := mass["centerOfMass"].(obj)
	if props["frameId"] != "cs19" || num(mass, "density") != 2700 || math.Abs(num(mass, "mass")-53542.08881569215*2700e-9) > 1e-9 ||
		math.Abs(num(center, "z")+6.0215157836663) > 1e-8 || math.Abs(num(mass["inertiaOrigin"].(obj), "ixz")-26.156757564425) > 1e-6 {
		t.Fatal("exact local mass", props)
	}
	for _, input := range []obj{{"what": "exact", "density": -1}, {"what": "exact", "frameId": "bad"}} {
		if _, failed, _ := c.callTool("inspect", input); !failed {
			t.Fatal("accepted invalid exact query", input)
		}
	}
	if next := s.State(); next.Revision != before.Revision || next.Dirty != before.Dirty {
		t.Fatal("inspection changed part")
	}
	dst := filepath.Join(t.TempDir(), "在装夹坐标系下.step")
	out := c.mustTool("export", obj{"format": "step-exact", "path": dst, "frameId": "cs19"})
	exact := out["exact"].(obj)["readback"].(obj)
	if math.Abs(num(exact, "volume")-53542.08881569215) > 1e-5 || out["frameId"] != "cs19" {
		t.Fatal(out)
	}
}

func TestMCPPmiBatchDrawingInspection(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	ops := []obj{
		{"type": "primitive", "params": obj{"kind": "box", "width": 80, "height": 60, "depth": 12}},
		{"type": "pmi", "params": obj{"action": "auto", "limits": obj{"kind": "symmetric", "upper": .1}}},
	}
	unchangedSketch(t, s, func() {
		bad := append(slices.Clone(ops), obj{"type": "pmi", "params": obj{"action": "set", "refs": []string{"missing"}}})
		if _, fail, _ := c.callTool("build_part", obj{"ops": bad}); !fail {
			t.Fatal("bad annotation committed")
		}
	})
	c.mustTool("build_part", obj{"ops": ops})
	data := c.mustTool("inspect", obj{"what": "pmi", "limit": 2})
	if num(data, "count") != 3 || data["truncated"] != true || len(data["dimensions"].([]any)) != 2 {
		t.Fatal(data)
	}
	raw, _ := json.Marshal(data)
	if len(raw) > 900 || bytes.Contains(raw, []byte("positions")) || bytes.Contains(raw, []byte("indices")) || bytes.Contains(raw, []byte("triangles")) {
		t.Fatal("oversized", string(raw))
	}
	first := data["dimensions"].([]any)[0].(obj)
	id := str(first, "id")
	if str(first, "label") != "80 ±0.1" || len(first["refs"].([]any)) != 2 {
		t.Fatal(first)
	}
	change := func(p obj) { c.mustTool("manage_feature", obj{"action": "pmi", "params": p}) }
	change(obj{"action": "set", "id": id, "limits": obj{"kind": "limits", "lower": -.2, "upper": .1, "precision": 2}})
	change(obj{"action": "move", "id": id, "offset": obj{"x": 5, "y": -1}})
	verify := func() obj { return c.mustTool("inspect", obj{"what": "pmi", "id": id})["dimensions"].([]any)[0].(obj) }
	if item := verify(); str(item, "label") != "79.80 - 80.10" || num(item["offset"].(obj), "x") != 5 {
		t.Fatal(item)
	}
	change(obj{"action": "hide", "id": id})
	if verify()["hidden"] != true {
		t.Fatal("missing hidden flag")
	}
	change(obj{"action": "show", "id": id})
	f := filepath.Join(t.TempDir(), "复核表.csv")
	c.mustTool("export", obj{"format": "pmi-csv", "path": f})
	csv, err := os.ReadFile(f)
	if err != nil || !bytes.Contains(csv, []byte("79.80 - 80.10")) {
		t.Fatal(err, string(csv))
	}
	unchangedSketch(t, s, func() {
		for _, edit := range []obj{
			{"action": "set", "refs": []string{"missing"}},
			{"action": "set", "id": id, "limits": obj{"kind": "symmetric", "upper": .1, "precision": 0}},
			{"action": "delete", "id": "bad"}, {"action": "auto"},
		} {
			if _, fail, _ := c.callTool("manage_feature", obj{"action": "pmi", "params": edit}); !fail {
				t.Fatal("accepted bad edit", edit)
			}
		}
	})
	c.mustTool("drawing", obj{"action": "create_from_doc", "paperSize": "A3"})
	c.mustTool("drawing", obj{"action": "import_pmi", "dimensionId": id})
	inspected := c.mustTool("drawing", obj{"action": "inspect"})
	raw, _ = json.Marshal(inspected)
	if !bytes.Contains(raw, []byte(`"shading":"clipped"`)) || bytes.Contains(raw, []byte("shadedPaths")) || bytes.Contains(raw, []byte("shadedTris")) {
		t.Fatal("drawing inspection payload", string(raw))
	}
	one := inspected["dimensions"].([]any)
	if len(one) != 1 || one[0].(obj)["modelId"] != id || one[0].(obj)["label"] != "79.80 - 80.10" {
		t.Fatal(one)
	}
	if _, fail, _ := c.callTool("drawing", obj{"action": "set_tolerance", "dimensionId": one[0].(obj)["id"], "limits": obj{"kind": "none"}}); !fail {
		t.Fatal("changed a derived tolerance")
	}
	c.mustTool("drawing", obj{"action": "import_pmi"})
	if p := c.mustTool("drawing", obj{"action": "inspect"}); len(p["dimensions"].([]any)) != 3 {
		t.Fatal(p)
	}
	if _, fail, _ := c.callTool("drawing", obj{"action": "import_pmi"}); !fail {
		t.Fatal("reimported sizes")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if p := c.mustTool("drawing", obj{"action": "inspect"}); len(p["dimensions"].([]any)) != 1 {
		t.Fatal(p)
	}
}

func TestMCPSurfacesCreateInspectAndEdit(t *testing.T) {
	type obj = map[string]any
	cdoc := newSolid()
	c := referenceClient(t, cdoc)
	x := obj{"kind": "surfaceExtrude", "plane": "Front", "depth": 24, "depth2": 6, "profile": obj{"kind": "polyline", "points": [][]float64{{-20, -10}, {10, -10}, {10, 20}}, "closed": false}}
	trim := obj{"kind": "surfaceTrim", "sourceFeature": "$last", "plane": "Front", "offset": 9}
	ops := []obj{{"type": "feature", "params": x}, {"type": "feature", "params": trim}}
	unchangedSketch(t, cdoc, func() {
		bad := append(slices.Clone(ops), obj{"type": "feature", "params": obj{"kind": "surfaceTrim", "sourceFeature": "$last", "plane": "Right", "offset": 200}})
		if _, fail, _ := c.callTool("build_part", obj{"ops": bad}); !fail {
			t.Fatal("committed failed surface batch")
		}
	})
	c.mustTool("build_part", obj{"ops": ops})
	st := cdoc.State()
	if len(st.Bodies) != 0 || len(st.Surfaces) != 1 || len(st.Features) != 2 || st.Volume != 0 {
		t.Fatal(len(st.Surfaces), st.Volume)
	}
	src, dest := st.Features[0].ID, st.Features[1].ID
	inspect := func(id string) obj {
		t.Helper()
		summary := c.mustTool("inspect", obj{"what": "surfaces", "id": id, "limit": 1})
		enc, _ := json.Marshal(summary)
		if len(enc) > 700 || bytes.Contains(enc, []byte("positions")) || bytes.Contains(enc, []byte("vertices")) || bytes.Contains(enc, []byte("normals")) || bytes.Contains(enc, []byte("triangles")) {
			t.Fatal(string(enc))
		}
		items := summary["surfaces"].([]any)
		if len(items) != 1 {
			t.Fatal(summary)
		}
		return items[0].(obj)
	}
	if got := inspect(""); got["id"] != dest || got["sourceFeature"] != src || num(got, "area") != 900 || num(got, "boundaryLoops") != 1 {
		t.Fatal(got)
	}
	if got := inspect(src); got["consumedBy"] != dest || num(got, "area") != 1800 {
		t.Fatal(got)
	}
	if got := c.mustTool("inspect", obj{"what": "summary"}); num(got, "surfaceCount") != 1 || num(got, "volume") != 0 || num(got, "surfaceArea") != 900 {
		t.Fatal(got)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if len(cdoc.State().Features) > 0 || len(cdoc.State().Sketches) > 0 || len(cdoc.State().Surfaces) > 0 {
		t.Fatal("surface batch undo")
	}
	c.mustTool("workspace", obj{"action": "redo"})
	unchangedSketch(t, cdoc, func() {
		if _, fail, _ := c.callTool("manage_feature", obj{"action": "update", "featureId": src, "params": obj{"depth": 9}}); !fail {
			t.Fatal("broke trim")
		}
		for _, bad := range []obj{
			{"kind": "surfaceExtrude", "profile": obj{"kind": "circle", "radius": 12}, "depth": 8, "op": "cut"},
			{"kind": "extrude", "profile": obj{"kind": "circle", "radius": 12}, "depth": 8, "op": "surface"},
			{"kind": "surfaceTrim", "sourceFeature": src, "plane": "Top"},
			{"kind": "surfaceLoft", "profiles": []obj{{"profile": obj{"kind": "circle", "radius": 10}}, {"profile": obj{"kind": "circle", "radius": 5}}}},
		} {
			if _, fail, _ := c.callTool("create_feature", bad); !fail {
				t.Fatalf("invalid %v", bad)
			}
		}
	})
	c.mustTool("manage_feature", obj{"action": "update", "featureId": dest, "params": obj{"trimOffset": 5, "reverse": true}})
	if got := inspect(dest); num(got, "area") != 660 || got["reverse"] != true {
		t.Fatal(got)
	}
	c.mustTool("manage_feature", obj{"action": "set_visible", "featureId": dest, "visible": false})
	if inspect(dest)["hidden"] != true {
		t.Fatal("hidden")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if inspect(dest)["hidden"] == true {
		t.Fatal("hidden undo")
	}
	loft := c.mustTool("create_feature", obj{"kind": "surfaceLoft", "profiles": []obj{
		{"plane": "Front", "profile": obj{"kind": "circle", "radius": 12}},
		{"plane": "Front", "offset": 20, "profile": obj{"kind": "circle", "radius": 6}},
	}})
	if num(loft, "bodyCount") != 0 || num(loft, "surfaceCount") != 2 || num(loft, "volume") != 0 {
		t.Fatal(loft)
	}
	got := inspect(str(loft, "createdId"))
	if num(got, "boundaryLoops") != 2 || math.Abs(num(got, "area")-18*math.Pi*math.Sqrt(436)) > .17 {
		t.Fatal(got)
	}
	m := c.mustTool("inspect", obj{"what": "surfaces", "limit": 1})
	if num(m, "count") != 2 || m["truncated"] != true {
		t.Fatal(m)
	}
	if exchange.Available() {
		exact := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
		if num(exact, "surfaceFaces") < 2 || num(exact, "volume") != 0 || math.Abs(num(exact, "surfaceArea")-660-18*math.Pi*math.Sqrt(436)) > 1e-5 {
			t.Fatal(exact)
		}
		path := filepath.Join(t.TempDir(), "曲面.step")
		saved := c.mustTool("export", obj{"format": "step-exact", "path": path})
		if saved["exact"] == nil {
			t.Fatal(saved)
		}
		c.mustTool("workspace", obj{"action": "open", "path": path})
		if num(inspect("import"), "boundaryLoops") != 3 {
			t.Fatal("lost open boundaries")
		}
	}
}

func TestMCPThickenAndIndependentBodies(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	line := obj{"kind": "surfaceExtrude", "plane": "Front", "depth": 30, "profile": obj{"kind": "polyline", "closed": false, "points": [][]float64{{0, 0}, {20, 0}, {20, 15}}}}
	spec := obj{"kind": "thicken", "sourceFeature": "$last", "thickness": 4, "midplane": true}
	ops := []obj{{"type": "feature", "params": line}, {"type": "feature", "params": spec}}
	unchangedSketch(t, s, func() {
		spec["reverse"] = true
		if _, fail, _ := c.callTool("build_part", obj{"ops": ops}); !fail {
			t.Fatal("ambiguous side was accepted")
		}
		delete(spec, "reverse")
	})
	c.mustTool("build_part", obj{"ops": ops})
	st := s.State()
	if len(st.Bodies) != 1 || len(st.Surfaces) != 0 || len(st.Features) != 2 || math.Abs(st.Volume-4200) > 1e-5 {
		t.Fatalf("volume %g, warnings %v", st.Volume, st.Warnings)
	}
	src, id := st.Features[0].ID, st.Features[1].ID
	inspect := func() obj {
		return c.mustTool("inspect", obj{"what": "features", "featureId": id})["features"].([]any)[0].(obj)
	}
	if got := inspect(); got["sourceFeature"] != src || got["midplane"] != true || got["merge"] != false || num(got, "thickness") != 4 {
		t.Fatal(got)
	}
	if got := c.mustTool("inspect", obj{"what": "surfaces", "id": src})["surfaces"].([]any)[0].(obj); got["consumedBy"] != id {
		t.Fatal(got)
	}
	unchangedSketch(t, s, func() {
		for _, item := range []obj{
			{"kind": "thicken", "sourceFeature": src, "thickness": 3},
			{"kind": "thicken", "sourceFeature": src, "thickness": 3, "profile": obj{"kind": "circle", "radius": 10}},
			{"kind": "thicken", "sourceFeature": id, "thickness": 3},
		} {
			if _, fail, _ := c.callTool("create_feature", item); !fail {
				t.Fatal(item)
			}
		}
		if _, fail, _ := c.callTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"thickness": 0}}); !fail {
			t.Fatal("zero thickness")
		}
	})
	c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"thickness": 2, "midplane": false, "reverse": true}})
	if got := inspect(); got["reverse"] != true || got["midplane"] != false || num(got, "thickness") != 2 {
		t.Fatal(got)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("create_feature", obj{"kind": "extrude", "depth": 10, "merge": false, "profile": obj{"kind": "circle", "center": []float64{70, 0}, "radius": 5}})
	if len(s.State().Bodies) != 2 {
		t.Fatal("did not preserve independent body")
	}
	if exchange.Available() {
		exact := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
		if num(exact, "solids") != 2 || num(exact, "surfaceFaces") != 0 || math.Abs(num(exact, "volume")-4200-250*math.Pi) > 1e-5 {
			t.Fatal(exact)
		}
	}
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("manage_feature", obj{"action": "suppress", "featureId": id})
	if st := s.State(); len(st.Bodies) != 0 || len(st.Surfaces) != 1 {
		t.Fatal("suppression did not restore source")
	}
}

func TestMCPRuledLoftWorkflow(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	section := func(z, r float64) obj {
		return obj{"plane": "Front", "offset": z, "profile": obj{"kind": "circle", "radius": r}}
	}
	loft := obj{"kind": "loft", "ruled": true, "profiles": []obj{section(0, 15), section(24, 8), section(48, 15)}}
	bore := obj{"kind": "loft", "ruled": true, "op": "cut", "profiles": []obj{section(-2, 3), section(50, 3)}}
	ops := []obj{{"type": "feature", "params": loft}, {"type": "feature", "params": bore}}
	unchangedSketch(t, s, func() {
		miss := obj{"kind": "loft", "ruled": true, "op": "cut", "profiles": []obj{section(52, 3), section(58, 2)}}
		if _, fail, _ := c.callTool("build_part", obj{"ops": []obj{ops[0], {"type": "feature", "params": miss}}}); !fail {
			t.Fatal("missed cut committed")
		}
		for _, bad := range []obj{
			{"kind": "loft", "ruled": true, "profiles": []obj{section(0, 2), section(8, 4), section(2, 7)}},
			{"kind": "loft", "ruled": true, "profiles": []obj{section(0, 2), {"plane": "Front", "offset": 12, "profile": obj{"kind": "polyline", "points": [][]float64{{0, 0}, {20, 0}}, "closed": false}}}},
			{"kind": "loft", "ruled": true, "profiles": []obj{section(2, 4), section(5, 3)}, "profileSketchIds": []string{"a", "b"}},
			{"kind": "extrude", "ruled": true, "profile": obj{"kind": "circle", "radius": 15}, "depth": 22},
		} {
			if _, fail, _ := c.callTool("create_feature", bad); !fail {
				t.Fatal("accepted", bad)
			}
		}
	})
	c.mustTool("build_part", obj{"ops": ops})
	st := s.State()
	want := math.Pi * (48.*(15*15+15*8+8*8)/3 - 48*3*3)
	if len(st.Features) != 2 || len(st.Bodies) != 1 || len(st.Sketches) != 5 || math.Abs(st.Volume-want) > want*.003 {
		t.Fatal(st.Volume, want, len(st.Features))
	}
	id := st.Features[0].ID
	r := c.mustTool("inspect", obj{"what": "features", "featureId": id})["features"].([]any)[0].(obj)
	ids := r["profileSketchIds"].([]any)
	if r["ruled"] != true || len(ids) != 3 {
		t.Fatal(r)
	}
	update := func(p obj) {
		t.Helper()
		c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": p})
	}
	if exchange.Available() {
		m := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
		if num(m, "solids") != 1 || math.Abs(num(m, "volume")-want) > 1e-4 {
			t.Fatal(m)
		}
	}
	update(obj{"profileSketchIds": []any{ids[2], ids[1], ids[0]}})
	if math.Abs(s.State().Volume-st.Volume) > 1e-5 || s.State().FeatureDetails[0].Params.SketchID != ids[2] {
		t.Fatal("inconsistent first section")
	}
	update(obj{"ruled": false})
	if s.State().FeatureDetails[0].Params.Ruled {
		t.Fatal("failed to restore smooth loft")
	}
	if exchange.Available() {
		// The two symmetric Catmull–Rom spans have r(t) = 15 - 3.5t
		// - 14t² + 10.5t³ and |z'(t)| = 12 + 48t - 36t² on the first
		// half. Integrate π(r²-3²)|z'| to include the downstream bore.
		smooth := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
		if num(smooth, "solids") != 1 || math.Abs(num(smooth, "volume")-math.Pi*27291/5) > .01 {
			t.Fatalf("smooth loft with bore: %v", smooth)
		}
	}
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("workspace", obj{"action": "undo"})
	if st := s.State(); len(st.Features) != 0 || len(st.Sketches) != 0 {
		t.Fatal("lost batch undo")
	}
}

func TestMCPPipeBuildUpdateInspectAndRollback(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	line := obj{"kind": "polyline", "points": [][]float64{{-30, -25}, {30, -25}, {30, 30}}}
	create := obj{"kind": "pipe", "radius": 5, "thickness": 1, "bendRadius": 12, "pathPlane": "Top", "pathOffset": 10, "pathProfile": line}
	op := obj{"type": "feature", "params": create}
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			{"kind": "pipe", "radius": 5, "pathProfile": line},
			{"kind": "pipe", "radius": 5, "bendRadius": 4, "pathProfile": line},
			{"kind": "pipe", "radius": 5, "bendRadius": 12, "pathSketchId": "unknown", "pathProfile": line},
			{"kind": "pipe", "radius": 5, "bendRadius": 12, "pathProfile": line, "profile": line},
			{"kind": "pipe", "radius": 5, "bendRadius": 12, "pathProfile": line, "plane": "Right"},
			{"kind": "pipe", "radius": 5, "bendRadius": 12, "pathProfile": line, "op": "cut"},
			{"kind": "pipe", "radius": 5, "thickness": 5, "pathProfile": obj{"kind": "circle", "radius": 8}},
		} {
			if _, fail, _ := c.callTool("create_feature", bad); !fail {
				t.Fatal("accepted", bad)
			}
		}
		if _, fail, _ := c.callTool("build_part", obj{"ops": []obj{op, {"type": "feature", "params": obj{"kind": "pipe", "radius": 4, "bendRadius": 80, "pathSketchId": "$last"}}}}); !fail {
			t.Fatal("irreversible batch")
		}
	})
	c.mustTool("build_part", obj{"ops": []obj{op}})
	st := s.State()
	if len(st.Features) != 1 || len(st.Sketches) != 1 || len(st.Bodies) != 1 {
		t.Fatal(st.Warnings)
	}
	id := st.Features[0].ID
	inspect := func() obj {
		return c.mustTool("inspect", obj{"what": "features", "featureId": id})["features"].([]any)[0].(obj)
	}
	f := inspect()
	info := f["pipe"].(obj)
	length := 115 - 24 + math.Pi*6
	if f["pathSketchId"] != st.Sketches[0].ID || num(f, "bendRadius") != 12 || num(info, "bends") != 1 || math.Abs(num(info, "length")-length) > 1e-6 || math.Abs(num(info, "volume")-math.Pi*9*length) > 1e-5 {
		t.Fatal(f)
	}
	c.mustTool("workspace", obj{"action": "rebuild"})
	if num(inspect()["pipe"].(obj), "innerRadius") != 4 {
		t.Fatal("lost cached pipe info")
	}
	c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"thickness": 0, "radius": 4}})
	if num(inspect()["pipe"].(obj), "innerRadius") != 0 || s.State().Volume <= st.Volume {
		t.Fatal("failed to restore rod")
	}
	if exchange.Available() {
		model := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
		if math.Abs(num(model, "volume")-math.Pi*16*length) > 1e-4 {
			t.Fatal(model)
		}
	}
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("workspace", obj{"action": "undo"})
	if len(s.State().Sketches) != 0 {
		t.Fatal("leftover path sketch")
	}
	design := obj{"action": "create", "name": "细管", "parameters": map[string]string{"$last.radius": "4", "$last.thickness": "0.8", "$last.bendRadius": "16"}}
	c.mustTool("build_part", obj{"ops": []obj{op, {"type": "configure", "params": design}}})
	params := s.State().FeatureDetails[0].Params
	if params.Radius != 4 || params.Thickness != .8 || params.BendRadius != 16 {
		t.Fatal(params)
	}
}

func TestMCPDrawingControlLifecycle(t *testing.T) {
	type obj = map[string]any
	s, initial := openControlSheet(t)
	c := referenceClient(t, s)
	inspect := func() obj { return c.mustTool("drawing", obj{"action": "inspect"}) }
	edit := func(in obj) obj { return c.mustTool("drawing", obj{"action": "control", "control": in}) }
	reject := func(in obj) {
		t.Helper()
		st := s.State()
		if _, failed, reply := c.callTool("drawing", obj{"action": "control", "control": in}); !failed {
			t.Fatal("should reject", in, reply)
		}
		if s.State().Revision != st.Revision {
			t.Fatal("failed edit mutated sheet")
		}
	}
	if out := inspect(); num(out, "controlCount") != 6 || len(out["controls"].([]any)) != 6 {
		t.Fatal(out)
	}
	pick := obj{"x": 157.2, "y": 255}
	probe := edit(obj{"action": "probe", "viewId": "dv2", "anchor": pick})
	if math.Abs(probe["anchor"].([]any)[0].(float64)-157.4) > 1e-6 || s.State().Revision != initial.Revision {
		t.Fatal("probe", probe)
	}
	reject(obj{"action": "delete", "id": "gdt12"})
	reject(obj{"action": "move", "id": "gdt14", "pos": obj{"x": -1, "y": 22}})
	reject(obj{"action": "set", "id": "gdt12", "label": "C"})
	reject(obj{"action": "set", "id": "gdt15", "spec": obj{"kind": "position", "value": .02, "precision": 2, "datums": []string{"missing"}}})
	reject(obj{"action": "set", "id": "gdt15", "spec": obj{"kind": "position", "value": .025, "precision": 2}})
	edit(obj{"action": "set", "id": "gdt12", "label": "F"})
	checkDatumCell(t, s.State(), "F")
	c.mustTool("workspace", obj{"action": "undo"})
	checkDatumCell(t, s.State(), "A")
	d := str(edit(obj{"action": "set", "viewId": "dv2", "anchor": pick, "pos": obj{"x": 184, "y": 256}, "label": "D"}), "createdId")
	spec := obj{"kind": "position", "diameter": true, "modifier": "M", "value": .025, "precision": 3, "datums": []string{d, "gdt12"}}
	frameID := str(edit(obj{"action": "set", "viewId": "dv2", "anchor": obj{"x": 127.4, "y": 242.68}, "pos": obj{"x": 199, "y": 220}, "spec": spec}), "createdId")
	if d != "gdt18" || frameID != "gdt19" {
		t.Fatal("preview/failure consumed IDs", d, frameID)
	}
	reject(obj{"action": "delete", "id": d})
	edit(obj{"action": "move", "id": frameID, "pos": obj{"x": 200, "y": 226}})
	edit(obj{"action": "reattach", "id": frameID, "viewId": "dv4", "anchor": obj{"x": 238.9, "y": 231}})
	out := c.mustTool("drawing", obj{"action": "inspect", "viewId": "dv4"})
	controls := out["controls"].([]any)
	if num(out, "controlCount") != 8 || len(controls) != 2 {
		t.Fatal(out)
	}
	row := controls[1].(obj)
	if row["id"] != frameID || row["pos"].([]any)[0].(float64) != 200 || row["spec"].(obj)["modifier"] != "M" || row["layout"] != nil || row["target"] != nil {
		t.Fatal(row)
	}
	edit(obj{"action": "delete", "id": frameID})
	edit(obj{"action": "delete", "id": d})
	if num(inspect(), "controlCount") != 6 {
		t.Fatal("wrong count after delete")
	}
}

func TestMCPSketchDiagnosticsAndRepair(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if _, err := s.OpenPath("testdata/r4/constraint-check.osd"); err != nil {
		t.Fatal(err)
	}
	edits := []obj{{"id": "d24", "action": "reference"}, {"id": "d25", "action": "remove"}}
	unchangedSketch(t, s, func() {
		r := c.mustTool("sketch", obj{"action": "diagnose", "sketchId": "sk2"})
		if r["status"] != "over" || num(r, "dof") != 0 || len(r["redundant"].([]any)) != 2 {
			t.Fatal(r)
		}
		b, _ := json.Marshal(r)
		for _, field := range []string{"mesh", "vertices", "indices", "regionTris", "triangles", "normals", "pts"} {
			if bytes.Contains(b, []byte(field)) {
				t.Fatal("raw geometry", field)
			}
		}
		p := c.mustTool("sketch", obj{"action": "diagnose", "sketchId": "sk2", "repairs": edits, "dimensionId": "d24"})
		rows := p["constraints"].([]any)
		if p["status"] != "fully" || p["preview"] != true || len(rows) != 1 || rows[0].(obj)["driving"] != false || num(rows[0].(obj), "value") != 10 {
			t.Fatal(p)
		}
		if _, bad, _ := c.callTool("sketch", obj{"action": "repair", "sketchId": "sk2", "repairs": edits}); !bad {
			t.Fatal("modified closed sketch")
		}
	})
	c.mustTool("sketch", obj{"action": "edit", "sketchId": "sk2"})
	unchangedSketch(t, s, func() {
		if _, bad, _ := c.callTool("sketch", obj{"action": "repair", "sketchId": "wrong", "repairs": edits}); !bad {
			t.Fatal("modified wrong sketch")
		}
		if _, bad, _ := c.callTool("sketch", obj{"action": "repair", "repairs": []obj{edits[0], {"id": "gone", "action": "remove"}}}); !bad {
			t.Fatal("partial commit")
		}
	})
	c.mustTool("sketch", obj{"action": "repair", "repairs": edits})
	got := c.mustTool("sketch", obj{"action": "diagnose", "entityIds": []string{"e20"}})
	if got["status"] != "fully" || len(got["constraints"].([]any)) != 3 {
		t.Fatal(got)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if s.State().Sketch.Status != "over" {
		t.Fatal("repair did not undo")
	}
	c.mustTool("workspace", obj{"action": "redo"})
	c.mustTool("sketch", obj{"action": "update_dimension", "dimensionId": "d23", "value": 7})
	r := c.mustTool("sketch", obj{"action": "diagnose", "dimensionId": "d24"})
	if math.Abs(num(r["constraints"].([]any)[0].(obj), "value")-14) > 1e-8 {
		t.Fatal(r)
	}
}

func TestMCPSketchRepairBatchAndTinyDimension(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	dim := func(kind string, v float64) obj {
		return step(obj{"action": "add_dimension", "dimension": obj{"kind": kind, "refs": []string{"$1"}, "value": v}})
	}
	repair := func(id string) obj {
		return step(obj{"action": "repair", "repairs": []obj{{"action": "reference", "id": id}}})
	}
	ops := []obj{step(obj{"action": "begin", "plane": "front"}), step(obj{"action": "add_entities", "entities": []obj{{"kind": "circle", "radius": 5}}}), dim("radius", 5), dim("diameter", 10), repair("$last"), step(obj{"action": "finish"})}
	unchangedSketch(t, s, func() {
		fail := slices.Clone(ops)
		fail[4] = repair("not-a-dimension")
		if _, bad, _ := c.callTool("build_part", obj{"ops": fail}); !bad {
			t.Fatal("batch accepted missing dimension")
		}
	})
	c.mustTool("build_part", obj{"ops": ops})
	sk := s.State().Sketches[0]
	if sk.Status != "under" || sk.Dof != 2 || sk.Constraints[1].Driving {
		t.Fatal("bad batch", sk)
	}
	c.mustTool("sketch", obj{"action": "edit", "sketchId": sk.ID})
	c.mustTool("sketch", obj{"action": "update_dimension", "dimensionId": sk.Constraints[0].ID, "value": .000095})
	d := c.mustTool("sketch", obj{"action": "diagnose"})
	if math.Abs(num(d["constraints"].([]any)[1].(obj), "value")-.00019) > 1e-10 {
		t.Fatal(d)
	}
	inspect := c.mustTool("inspect", obj{"what": "sketches"})
	circle := inspect["sketches"].([]any)[0].(obj)["entities"].([]any)[0].(obj)
	if math.Abs(num(circle, "radius")-.000095) > 1e-10 {
		t.Fatal("compact precision", circle)
	}
}

func TestMCPSketchAxisRelationsAndArcDimensions(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	c.mustTool("build_part", obj{"ops": []obj{
		step(obj{"action": "begin", "plane": "front"}),
		step(obj{"action": "add_entities", "entities": []obj{
			{"kind": "line", "a": []float64{40, 20}, "b": []float64{90, 26}},
			{"kind": "line", "a": []float64{25, 50}, "b": []float64{33, 90}},
			{"kind": "arc", "center": []float64{55, 75}, "start": []float64{65, 75}, "end": []float64{55, 65}, "cw": true},
		}}),
		step(obj{"action": "add_relation", "relation": obj{"kind": "horizontal", "refs": []string{"$1"}, "a": obj{"entity": "$1", "point": 0}}}),
		step(obj{"action": "add_relation", "relation": obj{"kind": "vertical", "refs": []string{"$2"}}}),
		step(obj{"action": "add_dimension", "dimension": obj{"kind": "diameter", "refs": []string{"$3"}, "value": 20}}),
		step(obj{"action": "finish"}),
	}})
	sk := s.State().Sketches[0]
	h, v, arc := sk.Entities[0].Pts, sk.Entities[1].Pts, sk.Entities[2]
	if math.Abs(h[0].Y-23) > 1e-7 || math.Abs(h[1].Y-23) > 1e-7 ||
		math.Abs(v[0].X-29) > 1e-7 || math.Abs(v[1].X-29) > 1e-7 {
		t.Fatalf("line relations moved away from the original midpoints: %v %v", h, v)
	}
	c.mustTool("sketch", obj{"action": "edit", "sketchId": sk.ID})
	c.mustTool("sketch", obj{"action": "add_dimension", "dimension": obj{
		"kind": "arcLength", "refs": []string{arc.ID}, "value": 10 * math.Pi / 3,
	}})
	report := c.mustTool("inspect", obj{"what": "sketches"})
	dims := report["sketches"].([]any)[0].(obj)["dimensions"].([]any)
	if len(dims) != 2 || dims[0].(obj)["arcId"] != arc.ID || dims[1].(obj)["arcId"] != arc.ID ||
		dims[1].(obj)["kind"] != "arcLength" || math.Abs(num(dims[1].(obj), "value")-10*math.Pi/3) > 1e-4 {
		t.Fatalf("unexpected arc dimension report: %v", dims)
	}
}

func TestMCPSketchOriginCoincidence(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", obj{"ops": []obj{
		{"type": "sketch", "action": "begin", "plane": "front"},
		{"type": "sketch", "action": "add_entities", "entities": []obj{
			{"kind": "line", "a": []float64{4, 7}, "b": []float64{12, 19}},
		}},
		{"type": "sketch", "action": "add_relation", "relation": obj{
			"kind": "coincident", "a": obj{"entity": "", "point": 0}, "b": obj{"entity": "$1", "point": 0},
		}},
	}})
	sk := s.State().Sketch
	if len(sk.Entities) != 1 || len(sk.Constraints) != 1 || sk.Constraints[0].A != (cad.PointRef{}) ||
		sk.Constraints[0].B.Entity != sk.Entities[0].ID || sk.Entities[0].Pts[0].Len() > 1e-7 {
		t.Fatalf("expected the line endpoint to be constrained to the sketch origin: %+v", sk)
	}
}

func TestMCPSketchOriginSnap(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", obj{"ops": []obj{
		{"type": "sketch", "action": "begin", "plane": "front"},
		{"type": "sketch", "action": "add_entities", "entities": []obj{
			{"kind": "rect", "pts": []cad.Vec2{{}, cad.V2(30, 25)}, "anchors": []obj{{"kind": "coincident", "point": 0}}},
		}},
	}})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "point", "pts": []cad.Vec2{cad.V2(-20, -20)}},
	}})
	before := s.State()
	move := obj{"action": "move", "entityId": "$last", "point": []int{0, 0}, "contacts": []obj{{"kind": "coincident"}}}
	c.mustTool("sketch", move)
	sk := s.State().Sketch
	var originRefs []cad.PointRef
	for _, constraint := range sk.Constraints {
		if constraint.Kind == cad.Coincident && constraint.B == (cad.PointRef{}) && constraint.Inferred {
			originRefs = append(originRefs, constraint.A)
		}
	}
	last := sk.Entities[len(sk.Entities)-1]
	if len(originRefs) != 2 || originRefs[0].Entity != sk.Entities[0].ID || originRefs[1] != (cad.PointRef{Entity: last.ID}) || last.Pts[0].Len() > 1e-7 {
		t.Fatalf("expected inferred origin references for the rectangle corner and the dragged point: %v, %v", originRefs, last.Pts)
	}
	if undone := s.Undo(); !reflect.DeepEqual(undone.Sketch.Entities, before.Sketch.Entities) || len(undone.Sketch.Constraints) != len(before.Sketch.Constraints) {
		t.Fatal("undo must remove the origin relation and restore the moved point")
	}
}

func TestMCPSketchMirrorCopiesAndRejectsCurvedAxis(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "centerline", "pts": []cad.Vec2{cad.V2(0, -20), cad.V2(0, 20)}},
		{"kind": "line", "pts": []cad.Vec2{cad.V2(10, 5), cad.V2(16, 12)}},
		{"kind": "arc", "pts": []cad.Vec2{cad.V2(25, 10), cad.V2(29, 10), cad.V2(25, 14)}},
	}})
	before := s.State().Sketch
	unchangedSketch(t, s, func() {
		if _, bad, _ := c.callTool("sketch", obj{"action": "mirror", "axisId": "$3", "entityIds": []string{"$2"}}); !bad {
			t.Fatal("accepted an arc as the mirror axis")
		}
	})
	c.mustTool("sketch", obj{"action": "mirror", "axisId": "$1", "entityIds": []string{"$2", "$3"}})
	after := s.State().Sketch
	if len(after.Entities) != 5 || len(after.Constraints) != 2 || !after.Solved ||
		!reflect.DeepEqual(after.Entities[:3], before.Entities) {
		t.Fatalf("mirror failed to copy both sources with symmetry: %+v", after)
	}
	for i, e := range after.Entities[3:] {
		for j, p := range e.Pts {
			source := before.Entities[i+1].Pts[j]
			if p.Dist(cad.V2(-source.X, source.Y)) > 1e-7 {
				t.Fatalf("mirror returned %v for %v", p, source)
			}
		}
	}
	if undone := s.Undo().Sketch; !reflect.DeepEqual(undone.Entities, before.Entities) || len(undone.Constraints) != 0 {
		t.Fatal("mirror must undo as one transaction")
	}
}

func TestMCPRectangleOriginEdgeSnap(t *testing.T) {
	type obj = map[string]any
	for _, tc := range []struct {
		name, mode string
		a, b       cad.Vec2
		point      int
		want       bool
	}{
		{"horizontal", "corner", cad.V2(-40, 0), cad.V2(48, -25), 0, true},
		{"vertical", "corner", cad.V2(-40, -25), cad.V2(0, 45), 1, true},
		{"center", "center", cad.V2(10, 35), cad.V2(35, 0), 1, true},
		{"extension", "corner", cad.V2(20, 0), cad.V2(48, -25), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			c.mustTool("build_part", obj{"ops": []obj{
				{"type": "sketch", "action": "begin", "plane": "front"},
				{"type": "sketch", "action": "add_entities", "entities": []obj{
					{"kind": "rect", "mode": tc.mode, "pts": []cad.Vec2{tc.a, tc.b},
						"anchors": []obj{{"kind": "pointOnLine", "point": tc.point}}},
				}},
			}})
			sk := s.State().Sketch
			var edgeID string
			for _, rel := range sk.Constraints {
				if rel.Kind == cad.PointOnLine && rel.A == (cad.PointRef{}) && rel.Inferred {
					if edgeID != "" {
						t.Fatal("duplicate origin contact")
					}
					edgeID = rel.Refs[0]
				}
			}
			if (edgeID != "") != tc.want || !sk.Solved || len(sk.RedundantIDs) != 0 {
				t.Fatalf("incorrect origin contact: %+v", sk)
			}
			if !tc.want {
				return
			}
			for _, edge := range sk.Entities {
				if edge.ID != edgeID {
					continue
				}
				p := edge.Pts[0].Add(cad.V2(5, 5))
				c.mustTool("sketch", obj{"action": "move", "entityId": edgeID, "pointIndex": 0, "point": []float64{p.X, p.Y}})
				break
			}
			for _, edge := range s.State().Sketch.Entities {
				if edge.ID == edgeID && math.Abs(edge.Pts[0].Cross(edge.Pts[1]))/edge.Pts[0].Dist(edge.Pts[1]) > 1e-6 {
					t.Fatalf("edge moved away from the origin: %v", edge.Pts)
				}
			}
		})
	}
}

func TestMCPSketchPointSnapChecksSegmentAndSharesDragUndo(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	lines := []obj{
		{"kind": "line", "a": []float64{10, 20}, "b": []float64{30, 20}},
		{"kind": "line", "a": []float64{38, -20}, "b": []float64{38, 120}},
	}
	c.mustTool("sketch", obj{"action": "add_entities", "entities": lines})
	before := s.State().Sketch
	source, target := before.Entities[0].ID, before.Entities[1].ID
	relation := obj{"action": "add_relation", "relation": obj{
		"kind": "pointOnLine", "refs": []string{target}, "a": obj{"entity": source, "point": 1}, "requireTouch": true,
	}}
	unchangedSketch(t, s, func() {
		if _, bad, _ := c.callTool("sketch", relation); !bad {
			t.Fatal("attached a point before reaching the segment")
		}
	})
	s.BeginSketchDrag()
	drop := cad.Vec2{X: 38, Y: 45}
	if _, err := s.DragPoint(source, 1, drop); err != nil {
		t.Fatal(err)
	}
	c.mustTool("sketch", relation)
	c.mustTool("sketch", relation)
	after := s.EndSketchDrag(true).Sketch
	if len(after.Constraints) != 1 || after.Entities[0].Pts[1].Dist(drop) > 1e-8 ||
		!reflect.DeepEqual(before.Entities[1].Pts, after.Entities[1].Pts) {
		t.Fatalf("drop did not attach once with the target in place: %+v", after)
	}
	s.Undo()
	undone := s.State().Sketch
	if undone == nil || len(undone.Constraints) != 0 || !reflect.DeepEqual(undone.Entities[0].Pts, before.Entities[0].Pts) {
		t.Fatal("undo did not restore both geometry and relation")
	}
	s.Redo()
	if got := s.State().Sketch; got == nil || len(got.Constraints) != 1 || got.Entities[0].Pts[1].Dist(drop) > 1e-8 {
		t.Fatal("redo did not restore the snapped point")
	}

	step := func(params obj) obj { return obj{"type": "sketch", "params": params} }
	batch := func(y float64) []obj {
		return []obj{
			step(obj{"action": "begin", "plane": "front"}),
			step(obj{"action": "add_entities", "entities": []obj{
				{"kind": "line", "a": []float64{10, 20}, "b": []float64{38, y}}, lines[1],
			}}),
			step(obj{"action": "add_relation", "relation": obj{
				"kind": "pointOnLine", "refs": []string{"$2"}, "a": obj{"entity": "$1", "point": 1}, "requireTouch": true,
			}}),
			step(obj{"action": "finish"}),
		}
	}
	unchangedSketch(t, s, func() {
		if _, bad, _ := c.callTool("build_part", obj{"newPart": true, "ops": batch(150)}); !bad {
			t.Fatal("attached a point to the extension of a segment")
		}
	})
	c.mustTool("build_part", obj{"newPart": true, "ops": batch(45)})
	if got := s.State().Sketches[0]; len(got.Constraints) != 1 || got.Constraints[0].Kind != cad.PointOnLine {
		t.Fatalf("batch did not attach point: %+v", got)
	}
}

func TestMCPSketchConstrainedArcSnapKeepsTargetAndExistingDiagnostics(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	relation := func(kind string, refs ...string) obj {
		return step(obj{"action": "add_relation", "relation": obj{"kind": kind, "refs": refs}})
	}
	c.mustTool("build_part", obj{"ops": []obj{
		step(obj{"action": "begin", "plane": "front"}),
		step(obj{"action": "add_entities", "entities": []obj{
			{"kind": "arc", "center": []float64{0, 0}, "start": []float64{0, 120}, "end": []float64{0, -120}},
			{"kind": "line", "a": []float64{-96, 10}, "b": []float64{-118, 10}},
			{"kind": "line", "a": []float64{-96, -10}, "b": []float64{-118, -10}},
			{"kind": "line", "a": []float64{0, 0}, "b": []float64{0, 48}, "construction": true},
			{"kind": "line", "a": []float64{0, 0}, "b": []float64{0, -48}, "construction": true},
		}}),
		relation("fixed", "$1"),
		step(obj{"action": "add_relation", "relation": obj{"kind": "fixed", "a": obj{"entity": "$2", "point": 0}}}),
		step(obj{"action": "add_relation", "relation": obj{"kind": "fixed", "a": obj{"entity": "$3", "point": 0}}}),
		relation("horizontal", "$2"),
		relation("horizontal", "$3"),
		relation("fixed", "$4"),
		relation("fixed", "$5"),
		relation("collinear", "$4", "$5"),
		step(obj{"action": "finish"}),
	}})
	sk := s.State().Sketches[0]
	c.mustTool("sketch", obj{"action": "edit", "sketchId": sk.ID})
	before := s.State().Sketch
	target := before.Entities[0]
	for index, source := range before.Entities[1:3] {
		snap := index == 0
		y := source.Pts[0].Y
		if snap {
			s.BeginSketchDrag()
			if _, err := s.DragPoint(source.ID, 1, cad.Vec2{X: -119.55, Y: y + 0.12}); err != nil {
				t.Fatal(err)
			}
		}
		input := obj{
			"kind": "pointOnCircle", "refs": []string{target.ID}, "a": obj{"entity": source.ID, "point": 1},
			"requireTouch": snap, "snapTolerance": 0.8,
		}
		c.mustTool("sketch", obj{"action": "add_relation", "relation": input})
		if snap {
			s.EndSketchDrag(true)
		}
		after := s.State().Sketch
		end := after.Entities[index+1].Pts[1]
		if math.Abs(end.X+math.Sqrt(120*120-y*y)) > 1e-7 || math.Abs(end.Y-y) > 1e-7 ||
			!reflect.DeepEqual(after.Entities[0].Pts, target.Pts) ||
			!reflect.DeepEqual(after.RedundantIDs, before.RedundantIDs) || after.Dof != before.Dof-index-1 {
			t.Fatalf("snap=%v: endpoint=%v, DOF=%d, redundant=%v", snap, end, after.Dof, after.RedundantIDs)
		}
		c.mustTool("sketch", obj{"action": "add_relation", "relation": input})
		if len(s.State().Sketch.Constraints) != len(before.Constraints)+index+1 {
			t.Fatal("repeated arc attachment added redundant relations")
		}
	}
}

func TestMCPSketchArcTrimPreservesEndsAndRemovesDuplicateRemainder(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	outerX, cutX := -math.Sqrt(120*120-48*48), -math.Sqrt(120*120-10*10)
	linesAndArcs := []obj{
		{"kind": "arc", "center": []float64{0, 0}, "start": []float64{outerX, 48}, "end": []float64{outerX, -48}},
		{"kind": "line", "a": []float64{outerX, 48}, "b": []float64{0, 48}},
		{"kind": "line", "a": []float64{outerX, -48}, "b": []float64{0, -48}},
		{"kind": "line", "a": []float64{cutX, 10}, "b": []float64{-96, 10}},
		{"kind": "line", "a": []float64{cutX, -10}, "b": []float64{-96, -10}},
		{"kind": "arc", "center": []float64{0, 0}, "start": []float64{cutX, -10}, "end": []float64{outerX, -48}},
	}
	ops := []obj{
		step(obj{"action": "begin", "plane": "front"}),
		step(obj{"action": "add_entities", "entities": linesAndArcs}),
		step(obj{"action": "add_dimension", "dimension": obj{"kind": "radius", "refs": []string{"$1"}, "value": 120}}),
	}
	for i, id := range []string{"$2", "$3"} {
		ops = append(ops, step(obj{"action": "add_relation", "relation": obj{
			"kind": "coincident", "refs": []string{id, "$1"},
			"a": obj{"entity": id, "point": 0}, "b": obj{"entity": "$1", "point": i + 1},
		}}))
	}
	for _, id := range []string{"$4", "$5"} {
		ops = append(ops, step(obj{"action": "add_relation", "relation": obj{
			"kind": "pointOnCircle", "refs": []string{"$1"}, "a": obj{"entity": id, "point": 0},
		}}))
	}
	finish := step(obj{"action": "finish"})
	c.mustTool("build_part", obj{"ops": append(slices.Clone(ops), finish)})
	before := s.State().Sketches[0]
	c.mustTool("sketch", obj{"action": "edit", "sketchId": before.ID})
	stroke := obj{"action": "trim", "trail": [][]float64{{-124, 0}, {-116, 0}}}
	c.mustTool("sketch", stroke)
	after := s.State().Sketch
	if len(after.Entities) != len(linesAndArcs) || after.Entities[5].ID == before.Entities[5].ID {
		t.Fatalf("duplicate arc remained after trim: %+v", after.Entities)
	}
	if after.Entities[0].Pts[2].Dist(cad.V2(cutX, 10)) > 1e-7 ||
		after.Entities[5].Pts[1].Dist(cad.V2(cutX, -10)) > 1e-7 ||
		after.Constraints[2].B.Entity != after.Entities[5].ID || after.Constraints[0].Value != 120 {
		t.Fatalf("trim lost the cut, original end relation, or radius: %+v", after)
	}
	for i, keep := range []cad.PointRef{{Entity: after.Entities[0].ID, Point: 2}, {Entity: after.Entities[5].ID, Point: 1}} {
		join := after.Constraints[3+i]
		if join.ID != before.Constraints[3+i].ID || join.Kind != cad.Coincident || join.B != keep {
			t.Fatalf("contact at the cut was not reused for coincidence: %+v", join)
		}
		unchangedSketch(t, s, func() {
			c.mustTool("sketch", obj{"action": "add_relation", "relation": obj{"kind": "coincident", "a": join.B, "b": join.A}})
		})
	}
	unchangedSketch(t, s, func() {
		if _, bad, msg := c.callTool("sketch", stroke); !bad {
			t.Fatal("reported a second cut through the gap", msg)
		}
	})
	s.Undo()
	if got := s.State().Sketch; !reflect.DeepEqual(got.Entities, before.Entities) {
		t.Fatal("one undo did not restore the original arcs")
	}
	s.Redo()
	if got := s.State().Sketch; !reflect.DeepEqual(got.Entities, after.Entities) {
		t.Fatal("redo did not restore the cut")
	}

	click := step(obj{"action": "trim", "entityId": "$1", "point": []float64{-120, 0}})
	c.mustTool("build_part", obj{"newPart": true, "ops": append(slices.Clone(ops), click, finish)})
	batched := s.State().Sketches[0]
	if len(batched.Entities) != len(linesAndArcs) || batched.Entities[0].Pts[2].Dist(cad.V2(cutX, 10)) > 1e-7 {
		t.Fatal("batched click did not remove the selected arc span")
	}
}

func TestMCPSketchTrimRejectsCutRestoredBySolver(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	c.mustTool("build_part", obj{"ops": []obj{
		step(obj{"action": "begin", "plane": "front"}),
		step(obj{"action": "add_entities", "entities": []obj{
			{"kind": "line", "a": []float64{0, 0}, "b": []float64{20, 0}},
			{"kind": "line", "a": []float64{10, -5}, "b": []float64{10, 5}},
		}}),
		step(obj{"action": "add_relation", "relation": obj{"kind": "fixed", "a": obj{"entity": "$1", "point": 0}}}),
		step(obj{"action": "add_dimension", "dimension": obj{"kind": "distance", "dir": "horizontal", "value": 20,
			"a": obj{"entity": "$1", "point": 0}, "b": obj{"entity": "$1", "point": 1}}}),
		step(obj{"action": "finish"}),
	}})
	sk := s.State().Sketches[0]
	c.mustTool("sketch", obj{"action": "edit", "sketchId": sk.ID})
	unchangedSketch(t, s, func() {
		if _, bad, msg := c.callTool("sketch", obj{"action": "trim", "entityId": sk.Entities[0].ID,
			"point": []float64{16, 0}}); !bad || !strings.Contains(msg, "切口") {
			t.Fatal("reported success despite restoring the old endpoint", msg)
		}
	})
}

func TestMCPDistanceRepairRetainsParallelism(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	s.BeginSketch("Front")
	var ids []string
	for _, y := range []float64{0, 10} {
		next, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(0, y), cad.V2(40, y)}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, next.Created)
	}
	dist, err := s.AddDimension(DimensionInput{Kind: "distance", Refs: ids, Value: 10, Reference: true})
	if err != nil {
		t.Fatal(err)
	}
	promote := obj{"action": "driving", "id": dist.Created}
	check := func(plan []obj) {
		t.Helper()
		unchangedSketch(t, s, func() {
			for _, action := range []string{"diagnose", "repair"} {
				if _, bad, msg := c.callTool("sketch", obj{"action": action, "repairs": plan}); !bad || !strings.Contains(msg, "平行") {
					t.Fatal("freed angle", msg)
				}
			}
		})
	}
	check([]obj{promote})
	parallel, err := s.AddRelation(RelationInput{Kind: "parallel", Refs: ids})
	if err != nil {
		t.Fatal(err)
	}
	remove := obj{"action": "remove", "id": parallel.Created}
	check([]obj{promote, remove})
	row := c.mustTool("sketch", obj{"action": "diagnose", "dimensionId": dist.Created})["constraints"].([]any)[0].(obj)
	if row["requiresParallel"] != true {
		t.Fatal(row)
	}
	c.mustTool("sketch", obj{"action": "repair", "repairs": []obj{promote}})
	check([]obj{remove})
	c.mustTool("sketch", obj{"action": "repair", "repairs": []obj{remove, {"action": "reference", "id": dist.Created}}})
	if got := s.State().Sketch; got.Constraints[0].Driving || got.Dof != 8 {
		t.Fatal("failed to release both", got)
	}
}

func TestMCPRigidAssemblyLeafTopologyAndRefresh(t *testing.T) {
	s := newSolid()
	src := shaftModule(t, s)
	parent, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	c.mustTool("assembly", map[string]any{"action": "insert", "presetKind": "plate"})
	c.mustTool("assembly", map[string]any{"action": "insert", "sourceDocId": src.DocID, "pos": []int{80, 10, 0}})
	snap := s.State()
	axis, end := shaftMates(t, snap)
	inspect := func(id string) map[string]any {
		return c.mustTool("assembly", map[string]any{"action": "inspect", "componentId": id, "limit": 4})
	}
	info := inspect("")
	id := axis.RefB.ComponentID
	root := inspect(id)
	if num(root, "leafCount") != 2 || root["rigid"] != true || root["leaves"].([]any)[0].(map[string]any)["subPath"] != axis.RefB.SubPath {
		t.Fatalf("root: %v", root)
	}
	leaf := inspect(id + "/" + axis.RefB.SubPath)
	faces := leaf["faces"].([]any)
	if leaf["componentId"] != id || leaf["space"] != "part-local" || len(faces) < 3 || len(faces) > 4 || len(leaf["edges"].([]any)) > 4 {
		t.Fatal("leaf detail")
	}
	found := false
	for _, f := range faces {
		if f.(map[string]any)["topoId"] == string(axis.RefB.TopoID) {
			found = true
		}
	}
	if !found {
		t.Fatal("missing pin surface")
	}
	for _, m := range []MateInput{axis, end} {
		c.mustTool("assembly", map[string]any{"action": "mate", "mateKind": m.Kind, "alignment": m.Alignment, "refA": m.RefA, "refB": m.RefB})
	}
	for _, args := range []map[string]any{
		{"action": "refresh", "docId": parent.DocID, "revision": info["revision"], "componentId": id},
		{"action": "inspect", "componentId": id + "/unknown"},
		{"action": "insert", "sourceDocId": parent.DocID},
		{"action": "insert", "sourceDocId": src.DocID, "configurationId": "default"},
	} {
		if _, bad, _ := c.callTool("assembly", args); !bad {
			t.Fatalf("invalid input: %v", args)
		}
	}
	info = inspect("")
	if num(info, "totalDof") != 1 || info["mates"].([]any)[0].(map[string]any)["subPathB"] != axis.RefB.SubPath {
		t.Fatal("mate paths lost")
	}
	c.mustTool("assembly", map[string]any{"action": "refresh", "docId": info["docId"], "revision": info["revision"], "componentId": id})
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatal(err)
	}
	inst := inspect("pat6:c3:1:0/c3")
	if inst["pos"].([]any)[0] != float64(105) || inst["componentId"] != "pat6:c3:1:0" || inst["subPath"] != "c3" {
		t.Fatal("wrong pattern leaf")
	}
	mass := c.mustTool("assembly", map[string]any{"action": "mass"})
	if num(mass, "componentCount") != 6 || round4(num(mass, "volume")) != num(inspect(""), "totalVolume") {
		t.Fatal(mass)
	}
}

func TestMCPAssemblySmallMass(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	part := c.mustTool("create_primitive", obj{"kind": "box", "plane": "front", "width": 1, "height": 1, "depth": 0.12503})
	c.mustTool("assembly", obj{"action": "create_from_parts", "partDocIds": []string{str(part, "docId")}})
	for _, basis := range []string{"mesh", "occt"} {
		if basis == "occt" && !exchange.Available() {
			continue
		}
		mass := c.mustTool("assembly", obj{"action": "mass", "params": obj{"requireExact": basis == "occt"}})
		if mass["basis"] != basis || math.Abs(num(mass, "volume")-0.12503) > 1e-9 || math.Abs(num(mass, "area")-2.50012) > 1e-9 ||
			math.Abs(num(mass, "mass")-0.12503*7850e-9) > 1e-13 || math.Abs(mass["centerOfMass"].([]any)[2].(float64)-0.062515) > 1e-9 {
			t.Fatal("lost small mass or coordinates", mass)
		}
	}
}

func TestMCPLinearTravel(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("workspace", obj{"action": "new", "docKind": "assembly"})
	insert := func(z int) string {
		return str(c.mustTool("assembly", obj{"action": "insert", "presetKind": "plate", "pos": []int{0, 0, z}, "fixed": true}), "createdId")
	}
	fixed, moving := insert(0), insert(4)
	insert(16) // third component must not affect pair contact or mass
	before := s.State()
	params := obj{"againstId": fixed, "direction": []int{0, 0, 3}, "minOffset": 0, "maxOffset": 24, "intervals": 4, "tolerance": 0.001}
	args := obj{"action": "linear_travel", "componentId": moving, "docId": before.DocID, "revision": before.Revision, "params": params}
	c.mustTool("inspect", obj{"what": "schema", "kind": "linear_travel"})
	r := c.mustTool("assembly", args)
	if r["sampled"] != true || num(r, "step") != 6 || len(r["ranges"].([]any)) != 1 || num(r, "checks") > 7 || r["docId"] != before.DocID {
		t.Fatal(r)
	}
	w := r["ranges"].([]any)[0].(obj)
	first, last := w["start"].(obj), w["end"].(obj)
	if math.Abs(num(w, "span")-16) > 0.001 || num(first, "offset") < 8-1e-6 || num(first, "blockedOffset") >= 8 || last["blockedOffset"] != nil || num(last, "offset") != 24 || math.Abs(num(first["position"].(obj), "z")-12) > 0.001 || math.Abs(num(first["centerOfMass"].(obj), "z")-12) > 0.001 || math.Abs(num(last["centerOfMass"].(obj), "z")-20) > 1e-6 {
		t.Fatal(w)
	}
	if math.Abs(num(r, "mass")-2*(80*60-100*math.Pi)*12*7850e-9) > 1e-8 {
		t.Fatal(r)
	}
	for _, bad := range []obj{{"direction": []int{0, 0}}, {"direction": []any{0, nil, 1}}, {"revision": 0}, {"revision": nil}, {"docId": ""}, {"tolerance": 0}, {"intervals": 0}} {
		bad["action"], bad["componentId"], bad["params"] = "linear_travel", moving, params
		if reply := c.rpc("tools/call", obj{"name": "assembly", "arguments": bad}); reply.Error == nil || reply.Error.Code != mcp.ErrCodeInvalidParams {
			t.Fatal("invalid travel arguments accepted", bad, reply.Error)
		}
	}
	for key, value := range map[string]any{"direction": []int{0, 0, 0}, "componentId": fixed, "againstId": "absent", "docId": "stale", "revision": before.Revision + 1, "maxOffset": 0, "tolerance": -1, "intervals": 65} {
		bad := obj{}
		for k, v := range args {
			bad[k] = v
		}
		bad[key] = value
		if _, failed, _ := c.callTool("assembly", bad); !failed {
			t.Fatal("invalid study accepted", key)
		}
	}
	after := s.State()
	if after.DocID != before.DocID || after.Revision != before.Revision || after.BodyRev != before.BodyRev || after.UndoLabel != before.UndoLabel || after.Assembly.Components[1].Pose != before.Assembly.Components[1].Pose || !after.Assembly.Components[1].Fixed {
		t.Fatal("study mutated assembly")
	}
}

func TestMCPFlangedSlide(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	before, err := s.OpenPath("testdata/r5/flanged-slide.osa")
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	r := c.mustTool("assembly", obj{"action": "linear_travel", "componentId": "c3", "params": obj{"againstId": "c2", "direction": []int{0, 0, 1}, "minOffset": -100, "maxOffset": 100}})
	if num(r, "checks") > 17 || math.Abs(num(r, "mass")-0.5314017427941262) > 1e-8 || len(r["ranges"].([]any)) != 1 || s.State().Revision != before.Revision {
		t.Fatal(r)
	}
	span := r["ranges"].([]any)[0].(obj)
	if math.Abs(num(span, "span")-160) > 1e-6 {
		t.Fatal(span)
	}
	for _, tc := range []struct {
		side      string
		z, center float64
	}{{"start", -80, -43.10249143}, {"end", 80, 49.77997233}} {
		end := span[tc.side].(obj)
		if math.Abs(num(end, "offset")-tc.z) > 1e-6 || math.Abs(num(end["centerOfMass"].(obj), "z")-tc.center) > 1e-6 || math.Abs(num(end, "blockedOffset")-tc.z) > 0.001 || math.Abs(num(end, "blockedOffset")) <= 80 {
			t.Fatal(end)
		}
		// The independent limit mate clamps a commanded overshoot at the
		// same position as the geometry-only travel check.
		c.mustTool("assembly", obj{"action": "move", "componentId": "c3", "delta": []float64{0, 0, 3 * tc.z}})
		if pos := s.State().Assembly.Components[1].Pose.Pos.Z; math.Abs(pos-tc.z) > 1e-5 {
			t.Fatal(pos, tc)
		}
	}
}

func TestMCPAssemblyInstanceMeasurements(t *testing.T) {
	s := newSolid()
	doc, err := s.OpenPath("testdata/r5/rigid-guide.osa")
	if err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	rev, bodyRev, undo := tab.rev, tab.bodyRev, len(tab.undo)
	c := referenceClient(t, s)
	type obj = map[string]any
	ref := func(id, mode string) obj { return obj{"componentId": id, "mode": mode, "faceTopoId": "f3:side:0:0:0"} }
	const a, b = "c3/c2", "pat6:c3:1:0/c2"
	if len(doc.Assembly.Leaves) != 4 {
		t.Fatal("pattern leaves missing")
	}
	var id string
	for _, e := range doc.Assembly.Leaves[0].Bodies[0].EdgeGroups {
		if e.CurveKind == "circle" && e.Center.Z > 59 {
			id = e.TopoID
		}
	}
	if id == "" {
		t.Fatal("missing cap edge")
	}
	rim := func(p, mode string) obj { return obj{"componentId": p, "mode": mode, "edgeTopoId": id} }
	measure := func(refs ...obj) obj {
		return c.mustTool("inspect", obj{"what": "measure", "refs": refs})
	}
	check := func(want float64, kind string, refs ...obj) {
		t.Helper()
		r := measure(refs...)
		if r["kind"] != kind || math.Abs(num(r, "distance")-want) > 1e-5 || len(r["closest"].([]any)) != 2 {
			t.Fatalf("expected %s distance %g, got %v", kind, want, r)
		}
	}
	check(105, "axis-axis", ref(a, "axis"), ref(b, "axis"))
	check(0, "axis-axis", ref(a, "axis"), obj{"componentId": "c2", "mode": "axis", "faceTopoId": "f3:side:0:1:0"})
	check(85, "distance", rim(a, "geometry"), rim(b, "geometry"))
	check(95, "distance", rim(a, "geometry"), rim(b, "center"))
	check(105, "distance", rim(a, "center"), rim(b, "center"))
	check(105, "distance", ref(b, "axis"), rim(a, "center"))
	check(105, "distance", obj{"componentId": a, "point": []int{2, 3, 4}}, obj{"componentId": b, "point": []int{2, 3, 4}})
	check(48, "face-face", obj{"componentId": b, "faceTopoId": "f3:cap_top"}, obj{"componentId": "c2", "faceTopoId": "f3:cap_top"})
	if got := measure(rim(b, "geometry")); math.Abs(num(got, "length")-math.Pi*20) > 1e-4 || num(got, "radius") != 10 {
		t.Fatal(got)
	}
	for _, invalid := range []obj{
		ref("c3", "axis"), ref("", "axis"), ref("c3/absent", "axis"), ref(a, "center"), ref(b, "invalid"), rim(b+"/c2", "center"),
		{"componentId": a, "edgeTopoId": "missing", "a": []int{0, 0, 0}, "b": []int{9, 0, 0}},
		{"componentId": a, "edgeTopoId": id, "faceTopoId": "f3:cap_top"},
		{"componentId": a, "kind": "point", "point": []float64{0, 1}},
		{"componentId": a, "faceTopoId": "f3:cap_bot", "mode": "axis"},
	} {
		if _, failed, _ := c.callTool("inspect", obj{"what": "measure", "refs": []obj{invalid}}); !failed {
			t.Fatal("invalid measurement accepted", invalid)
		}
	}
	if tab.rev != rev || tab.bodyRev != bodyRev || len(tab.undo) != undo {
		t.Fatal("measurement mutated document")
	}
	if _, err := s.SetExplodeFactor(1); err != nil {
		t.Fatal(err)
	}
	check(48, "face-face", obj{"componentId": a, "faceTopoId": "f3:cap_top"}, obj{"componentId": "c2", "faceTopoId": "f3:cap_top"})
	s.SetVisible("component", "c3", false)
	if _, failed, _ := c.callTool("inspect", obj{"what": "measure", "refs": []obj{ref(b, "axis")}}); !failed {
		t.Fatal("hidden leaf remained measurable")
	}
	s.Undo()
	check(105, "axis-axis", ref(a, "axis"), ref(b, "axis"))
}

func TestMCPAssemblyExactExport(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	s.SetVisible("component", "c3", false)
	base := s.State()
	check := func(out obj, readback bool) {
		t.Helper()
		if num(out, "parts") != 3 || num(out, "instances") != 6 || num(out, "subassemblies") != 2 || out["scope"] != "unsuppressed" || out["basis"] != "assembled" {
			t.Fatal("wrong assembly scope", out)
		}
		keys := []string{"model"}
		if readback {
			keys = append(keys, "readback")
		}
		for _, key := range keys {
			m := out[key].(obj)
			if num(m, "solids") != 6 || num(m, "cylinders") != 14 || math.Abs(num(m, "volume")-(115200+16320*math.Pi)) > 1e-5 {
				t.Fatal("wrong assembly metrics", key, m)
			}
		}
		raw, _ := json.Marshal(out)
		if len(raw) > 1200 || bytes.Contains(raw, []byte("positions")) || bytes.Contains(raw, []byte("archive")) {
			t.Fatalf("unexpected payload (%d bytes)", len(raw))
		}
	}
	check(c.mustTool("inspect", obj{"what": "exact"}), false)
	if s.State().Revision != base.Revision {
		t.Fatal("inspection changed the document")
	}
	dst := filepath.Join(t.TempDir(), "双工位.step")
	if err := os.WriteFile(dst, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range []obj{{"format": "iges", "path": dst}, {"format": "step-exact", "frameId": "cs1", "path": dst}} {
		if _, failed, _ := c.callTool("export", args); !failed {
			t.Fatal("unexpected success", args)
		}
		if got, _ := os.ReadFile(dst); string(got) != "keep" {
			t.Fatal("original file changed")
		}
	}
	check(c.mustTool("export", obj{"format": "step-exact", "path": dst})["exact"].(obj), true)
	if got := s.State(); got.BodyRev != base.BodyRev || got.Dirty != base.Dirty || got.UndoLabel != base.UndoLabel || !strings.Contains(got.Message, "6 个零件实例") {
		t.Fatal("export changed model", got.Message)
	}
	if snap, err := s.OpenPath(dst); err != nil || snap.Imported == nil || snap.Imported.Metrics.Solids != 6 || snap.Path != "" {
		t.Fatal("reopen STEP", err)
	}
	if _, err := s.OpenPath("testdata/r5/mixed-plates.osa"); err != nil {
		t.Fatal(err)
	}
	if got := c.mustTool("inspect", obj{"what": "exact"}); num(got, "instances") != 3 {
		t.Fatal(got)
	}
	c.mustTool("assembly", obj{"action": "suppress", "componentId": "c3"})
	if got := c.mustTool("inspect", obj{"what": "exact"}); num(got, "instances") != 2 || num(got["model"].(obj), "solids") != 2 {
		t.Fatal(got)
	}
}

func TestMCPStepPartColors(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	file := filepath.Join(t.TempDir(), "彩色.STP")
	c.mustTool("export", obj{"format": "step-exact", "path": file})
	opened := c.mustTool("workspace", obj{"action": "open", "path": file})
	if num(opened, "coloredFaces") == 0 || opened["importCacheHit"] != nil || opened["kernel"] != "occt" {
		t.Fatal(opened)
	}
	reopened := c.mustTool("workspace", obj{"action": "open", "path": file})
	if reopened["importCacheHit"] != true || reopened["docId"] == opened["docId"] ||
		reopened["volume"] != opened["volume"] || reopened["coloredFaces"] != opened["coloredFaces"] ||
		reopened["bodies"] != nil || reopened["archive"] != nil {
		t.Fatal("expected an independent compact import", reopened)
	}
	check := func(state Snapshot) {
		t.Helper()
		counts := map[string]int{}
		for _, b := range state.Bodies {
			counts[b.Color]++
			for _, f := range b.FaceGroups {
				if f.Color != b.Color {
					t.Fatalf("face color %q, body %q", f.Color, b.Color)
				}
			}
		}
		for _, color := range []string{"#829ab0", "#c9d3d8", "#d4a45f"} {
			if counts[color] != 2 {
				t.Fatalf("STEP colors: %v", counts)
			}
		}
	}
	check(s.State())
	faces := c.mustTool("inspect", obj{"what": "faces"})
	if faces["faces"].([]any)[0].(obj)["color"] == nil {
		t.Fatal(faces)
	}
	path := filepath.Join(t.TempDir(), "彩色.osd")
	c.mustTool("workspace", obj{"action": "save", "path": path})
	tab := s.ws.activeTab()
	archive := tab.partDoc.Imported.Archive
	c.mustTool("workspace", obj{"action": "set_units", "units": "cm"})
	if len(tab.undo) == 0 || tab.undo[len(tab.undo)-1].part == nil || !s.IsDirty() {
		t.Fatal("missing imported part checkpoint")
	}
	for _, action := range []string{"undo", "redo", "undo"} {
		result := c.mustTool("workspace", obj{"action": action})
		if s.IsDirty() != (action == "redo") || (tab.partDoc.Units == "cm") != (action == "redo") ||
			&tab.partDoc.Imported.Archive[0] != &archive[0] || result["archive"] != nil || result["bodies"] != nil {
			t.Fatal("imported history, dirty state or compact response", action, result)
		}
		check(s.State())
	}
	state, err := newSolid().OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	check(state)

	// Move the first solid's style onto just its first face. Other faces
	// must remain unset, including when the definition is reused.
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	face := regexp.MustCompile(`(#\d+)\s*=\s*ADVANCED_FACE\s*\(`).FindSubmatch(data)
	solid := regexp.MustCompile(`(#\d+)\s*=\s*MANIFOLD_SOLID_BREP\s*\(`).FindSubmatch(data)
	if face == nil || solid == nil {
		t.Fatal("missing STEP face or solid")
	}
	style := regexp.MustCompile(`STYLED_ITEM\s*\([^;]*,\s*(` + string(solid[1]) + `)\s*\)\s*;`).FindSubmatchIndex(data)
	if style == nil {
		t.Fatal("missing STEP face or style")
	}
	partial := filepath.Join(t.TempDir(), "面色.step")
	data = bytes.Join([][]byte{data[:style[2]], face[1], data[style[3]:]}, nil)
	if err := os.WriteFile(partial, data, 0600); err != nil {
		t.Fatal(err)
	}
	mixed, err := newSolid().OpenPath(partial)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range mixed.Bodies {
		colored := 0
		for _, f := range b.FaceGroups {
			if f.Color != "" {
				colored++
			}
		}
		if b.Color == "" && colored == 1 && len(b.FaceGroups) > 1 {
			return
		}
	}
	t.Fatal("individual STEP face color lost or applied to the entire body")
}

func TestMCPAssemblyInspectPages(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	all := c.mustTool("assembly", obj{"action": "inspect"})
	for _, id := range []string{"", "c3"} {
		field, total := "components", "componentCount"
		if id != "" {
			field, total = "leaves", "leafCount"
		}
		full := c.mustTool("assembly", obj{"action": "inspect", "componentId": id})
		rows := full[field].([]any)
		if len(rows) < 2 || num(full, total) != float64(len(rows)) {
			t.Fatal(full)
		}
		for i := 0; i <= len(rows); i++ {
			page := c.mustTool("assembly", obj{"action": "inspect", "componentId": id, "docId": all["docId"], "revision": all["revision"], "params": obj{"start": i, "limit": 1}})
			if num(page, "start") != float64(i) || !reflect.DeepEqual(page[field], rows[i:min(i+1, len(rows))]) || i+1 < len(rows) && num(page, "nextStart") != float64(i+1) {
				t.Fatal(i, page)
			}
		}
	}
	if num(all, "activeInstances") != 6 || num(all, "geometrySources") < 1 || num(all, "sourceTriangles") < 1 {
		t.Fatal(all)
	}
	for _, params := range []obj{{"start": -1}, {"limit": -1}} {
		args := obj{"action": "inspect", "params": params}
		if r := c.rpc("tools/call", obj{"name": "assembly", "arguments": args}); r.Error == nil || r.Error.Code != mcp.ErrCodeInvalidParams {
			t.Fatal("invalid page accepted", params)
		}
	}
}

func TestMCPAssemblyLargePages(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertComponent(InsertComponentInput{PresetKind: "block", Fixed: true}); err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	a := tab.asmDoc
	seed := a.Components[0]
	for i := 1; i < 130; i++ {
		c := *seed
		c.ID = a.NewID("c")
		c.Pose.Pos.X = float64(i) * 100
		a.Components = append(a.Components, &c)
	}
	for range 66 {
		a.Mates = append(a.Mates, &cad.Mate{ID: a.NewID("m"), Suppressed: true})
	}
	for range 133 {
		a.Features = append(a.Features, &cad.AssemblyFeature{ID: a.NewID("f"), Kind: cad.AsmFeatExtrudeCut, Suppressed: true})
	}
	s.rebuildTabLocked(tab)
	c := referenceClient(t, s)
	first := c.mustTool("assembly", obj{"action": "inspect"})
	if num(first, "componentCount") != 130 || num(first, "activeInstances") != 130 || num(first, "mateCount") != 66 || num(first, "featureCount") != 133 || num(first, "nextStart") != 64 {
		t.Fatal("incorrect assembly totals")
	}
	for _, start := range []int{0, 64, 128, 132, 133, 1 << 51} {
		page := c.mustTool("assembly", obj{"action": "inspect", "docId": first["docId"], "ifRevision": first["revision"], "params": obj{"start": start, "limit": 512}})
		if (start < 69 && num(page, "nextStart") != float64(start+64)) || (start >= 69 && page["nextStart"] != nil) {
			t.Fatal("wrong continuation", start)
		}
		for field, count := range map[string]int{"components": 130, "mates": 66, "features": 133} {
			rows := page[field].([]any)
			if len(rows) != min(64, max(count-start, 0)) {
				t.Fatal(field, start, len(rows))
			}
			for j, row := range rows {
				var id string
				switch field {
				case "components":
					id = a.Components[start+j].ID
				case "mates":
					id = a.Mates[start+j].ID
				case "features":
					id = a.Features[start+j].ID
				}
				if row.(obj)["id"] != id {
					t.Fatal("skipped or reordered item", field, start+j)
				}
			}
		}
	}
	if _, err := s.ToggleComponentFixed(seed.ID); err != nil {
		t.Fatal(err)
	}
	if _, failed, _ := c.callTool("assembly", obj{"action": "inspect", "docId": first["docId"], "revision": first["revision"], "params": obj{"start": 64}}); !failed {
		t.Fatal("accepted page from an obsolete revision")
	}
}

func TestMCPStepAssemblyImport(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	dst := filepath.Join(t.TempDir(), "装配.STP")
	c.mustTool("export", obj{"format": "step-exact", "path": dst})
	original, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	base := s.State()
	badPath := filepath.Join(t.TempDir(), "broken.step")
	if err := os.WriteFile(badPath, []byte("not STEP"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []obj{
		{"action": "open", "path": dst, "docKind": "drawing"},
		{"action": "open", "path": "n.iges", "docKind": "assembly"},
		{"action": "open", "path": badPath, "docKind": "assembly"},
	} {
		if _, failed, _ := c.callTool("workspace", arg); !failed {
			t.Fatal("unexpected import", arg)
		}
		if got := s.State(); got.DocID != base.DocID || got.Revision != base.Revision || len(got.Tabs) != len(base.Tabs) {
			t.Fatal("failed import changed workspace")
		}
	}
	info := c.mustTool("workspace", obj{"action": "open", "path": dst, "docKind": "assembly"})
	if num(info, "rootCount") != 4 || num(info, "bodyCount") != 6 || info["fixed"] != true || info["docType"] != "assembly" || info["importCacheHit"] != nil {
		t.Fatal(info)
	}
	info2 := c.mustTool("workspace", obj{"action": "open", "path": dst, "docKind": "assembly"})
	if info2["importCacheHit"] != true || info2["docId"] == info["docId"] || info2["volume"] != info["volume"] {
		t.Fatal("repeat STEP did not create an independent tab from cache", info2)
	}
	verifyStyle := func(summary obj, material, color string, density float64) {
		t.Helper()
		if summary["material"] != material || summary["color"] != color || math.Abs(num(summary, "density")-density) > 1e-6 {
			t.Fatalf("missing assembly style: %v", summary)
		}
	}
	overview := c.mustTool("assembly", obj{"action": "inspect"})
	if num(overview, "activeInstances") != 6 || num(overview, "geometrySources") != 3 {
		t.Fatal("repeated subassemblies must share unmodified geometry", overview)
	}
	verifyStyle(overview["components"].([]any)[0].(obj), "合金钢", "#829ab0", 7850)
	subgroup := c.mustTool("assembly", obj{"action": "inspect", "componentId": "c3"})
	verifyStyle(subgroup["leaves"].([]any)[1].(obj), "黄铜", "#d4a45f", 8500)
	opened := s.State()
	if opened.DocID == base.DocID || opened.Path != "" || !opened.Dirty || opened.Assembly.TotalDOF != 0 || len(opened.Assembly.Mates) != 0 {
		t.Fatal("expected a new fixed assembly snapshot")
	}
	if _, failed, _ := c.callTool("workspace", obj{"action": "save", "path": dst}); !failed {
		t.Fatal("native save overwrote STEP")
	}
	if after, err := os.ReadFile(dst); err != nil || !bytes.Equal(after, original) {
		t.Fatal("source modified", err)
	}
	var refs []obj
	sources := make(map[string][]BodyView)
	for _, comp := range slices.Concat(opened.Assembly.Components, opened.Assembly.Leaves) {
		if comp.GeometryOf == "" {
			sources[comp.ID] = comp.Bodies
		}
	}
	for _, leaf := range opened.Assembly.Leaves {
		if leaf.PartName != "销轴" {
			continue
		}
		bodies := leaf.Bodies
		if leaf.GeometryOf != "" {
			bodies = sources[leaf.GeometryOf]
		}
		if len(bodies) != 1 {
			t.Fatal("missing shaft geometry", leaf.ID, leaf.GeometryOf)
		}
		for _, f := range bodies[0].FaceGroups {
			if f.SurfaceKind == string(cad.SurfaceCylinder) {
				refs = append(refs, obj{"componentId": leaf.ID, "faceTopoId": f.TopoID, "mode": "axis"})
				break
			}
		}
	}
	if len(refs) != 2 {
		t.Fatalf("missing STEP shaft axes: %+v", refs)
	}
	dist := c.mustTool("inspect", obj{"what": "measure", "refs": refs})
	if math.Abs(num(dist, "distance")-105) > 1e-6 {
		t.Fatal("imported axes", dist)
	}
	precise := c.mustTool("inspect", obj{"what": "exact"})
	combined := precise["massProperties"].(obj)
	if precise["densityBasis"] != "per-component" || math.Abs(num(combined, "mass")-1.3205181947475757) > 1e-9 || math.Abs(num(combined["centerOfMass"].(obj), "x")-52.5) > 1e-8 || math.Abs(num(combined["inertiaCom"].(obj), "iyy")-4383.669408666) > 1e-5 {
		t.Fatal("material density lost on STEP import", precise)
	}
	mass := c.mustTool("assembly", obj{"action": "mass", "params": obj{"requireExact": true}})
	for i, axis := range []string{"x", "y", "z"} {
		if math.Abs(mass["centerOfMass"].([]any)[i].(float64)-num(combined["centerOfMass"].(obj), axis)) > 1e-9 {
			t.Fatal("STEP mass query disagrees with exact inspection", axis, mass, combined)
		}
	}
	if _, failed, _ := c.callTool("inspect", obj{"what": "exact", "density": 2700}); !failed {
		t.Fatal("uniform assembly density accepted")
	}
	id := opened.Assembly.Components[0].ID
	c.mustTool("assembly", obj{"action": "fix", "componentId": id})
	if s.State().Assembly.TotalDOF != 6 {
		t.Fatal("cannot float imported part")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	path := filepath.Join(t.TempDir(), "自包含.osa")
	c.mustTool("workspace", obj{"action": "save", "path": path})
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	s2 := newSolid()
	again, err := s2.OpenPath(path)
	if err != nil || again.Assembly == nil || again.Assembly.TotalDOF != 0 || len(again.Assembly.Leaves) != 4 {
		t.Fatal("offline assembly lost", err)
	}
	offline := referenceClient(t, s2)
	verifyStyle(offline.mustTool("assembly", obj{"action": "inspect", "componentId": "c5/c3", "limit": 1}), "黄铜", "#d4a45f", 8500)
	rechecked := offline.mustTool("inspect", obj{"what": "measure", "refs": refs})
	if math.Abs(num(rechecked, "distance")-105) > 1e-6 {
		t.Fatal("offline axes changed", rechecked)
	}
	rep, err := s2.InspectExact()
	if err != nil || rep.Parts != 3 || rep.Instances != 6 || math.Abs(rep.Model.Volume-(115200+16320*math.Pi)) > 1e-5 {
		t.Fatal(err, rep)
	}
}

func TestMCPAssemblyPropertyPatch(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	start, err := s.OpenPath("testdata/r5/rigid-guide.osa")
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	inspect := func(id string) obj {
		return c.mustTool("assembly", obj{"action": "inspect", "componentId": id, "limit": 1})
	}
	req := func(snapshot obj, id string, params obj) obj {
		return obj{"action": "properties", "componentId": id, "docId": snapshot["docId"], "revision": snapshot["revision"], "params": params}
	}
	before := inspect("")
	for _, bad := range []obj{
		req(before, "c3", obj{"color": "#123456"}),
		req(before, "c3", obj{"excludeFromBom": true, "material": "钢"}),
		req(before, "pat6:c2:1:0", obj{"excludeFromBom": true}),
		req(before, "c3/c2", obj{"density": 2700}),
		req(before, "pat6:c2:1:0", obj{"material": "铝"}),
		req(before, "c2", obj{"transparent": true, "color": "#fff"}),
		req(before, "c2", obj{"density": 0, "material": "铝"}),
		req(before, "c2", obj{"description": "line\nbreak"}),
		req(before, "c2", obj{"description": strings.Repeat("钢", 1366)}),
		req(obj{"docId": "other", "revision": start.Revision}, "c2", obj{"material": "铝"}),
	} {
		if _, failed, _ := c.callTool("assembly", bad); !failed {
			t.Fatal("unexpected edit", bad["componentId"])
		}
	}
	for _, bad := range []obj{{}, {"density": 2700, "matrial": "Al"}, {"material": 42}, {"excludeFromBom": "true"}} {
		if res := c.rpc("tools/call", obj{"name": "assembly", "arguments": req(before, "c2", bad)}); res.Error == nil {
			t.Fatalf("invalid patch accepted: %v", bad)
		}
	}
	if now := s.State(); now.Revision != start.Revision || now.Dirty {
		t.Fatal("rejected patch wrote data")
	}
	desc := strings.Repeat("喷砂", 28)
	edit := req(before, "c2", obj{"color": "#4B8FD6", "material": " 6061-T6 铝合金  ", "description": desc, "density": 2700, "transparent": true, "excludeFromBom": true})
	after := c.mustTool("assembly", edit)
	if after["excludeFromBom"] != true || after["changed"] != true || after["docId"] != start.DocID || num(after, "revision") <= num(before, "revision") {
		t.Fatal(after)
	}
	if _, bad, _ := c.callTool("assembly", edit); !bad {
		t.Fatal("stale patch")
	}
	if same := c.mustTool("assembly", req(after, "c2", obj{"density": 2700, "color": "#4B8FD6"})); same["changed"] != false || same["revision"] != after["revision"] {
		t.Fatal(same)
	}
	if brief := inspect("")["components"].([]any)[0].(obj); brief["descriptionTruncated"] != true || brief["description"] != strings.Repeat("喷砂", 24) {
		t.Fatal(brief)
	}
	for _, id := range []string{"c2", "pat6:c2:1:0"} {
		detail := inspect(id)
		if detail["excludeFromBom"] != true || detail["color"] != "#4b8fd6" || detail["transparent"] != true || detail["material"] != "6061-T6 铝合金" || detail["density"] != 2700. || detail["description"] != desc {
			t.Fatal(detail)
		}
		if id != "c2" && detail["patternSourceId"] != "c2" {
			t.Fatal("no source", detail)
		}
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if v := inspect("c2"); v["excludeFromBom"] == true || v["material"] != "合金钢" || v["density"] != 7850. || v["color"] != "#829ab0" || v["transparent"] == true || v["description"] != start.Assembly.Components[0].Description {
		t.Fatal(v)
	}
	c.mustTool("workspace", obj{"action": "redo"})
	if inspect("c2")["excludeFromBom"] != true {
		t.Fatal("redo lost BOM setting")
	}
	c.mustTool("assembly", req(inspect("c2"), "c2", obj{"description": "", "color": "", "transparent": false, "excludeFromBom": false}))
	if v := inspect("c2"); v["excludeFromBom"] == true || v["color"] != nil || v["transparent"] == true || v["description"] != nil || v["density"] != 2700. {
		t.Fatal(v)
	}
	bom := func() float64 { return num(c.mustTool("assembly", obj{"action": "generate_bom"}), "totalQuantity") }
	all := bom()
	group := inspect("c3")
	added := c.mustTool("assembly", req(group, "c3", obj{"excludeFromBom": true}))
	if added["excludeFromBom"] != true || added["changed"] != true {
		t.Fatal(added)
	}
	now := inspect("c3")
	qty := bom()
	if qty >= all || qty <= 0 || now["volume"] != group["volume"] || now["hidden"] != group["hidden"] ||
		now["excludeFromBom"] != true || now["leaves"].([]any)[0].(obj)["excludeFromBom"] != true {
		t.Fatal("group flag", all, qty, now)
	}
	c.mustTool("assembly", req(now, "c3", obj{"excludeFromBom": false}))
	if bom() != all || inspect("c3")["excludeFromBom"] != nil {
		t.Fatal("failed to restore group BOM")
	}
}

func TestMCPDrawingPurchaseNotes(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	a, err := s.OpenPath("testdata/r5/finish-plates.osa")
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	c.mustTool("drawing", obj{"action": "create_from_doc", "sourceDocId": a.DocID, "paperSize": "A3"})
	c.mustTool("drawing", obj{"action": "auto_balloon"})
	read := func() (obj, obj, []any) {
		d := c.mustTool("drawing", obj{"action": "inspect"})
		b := d["bom"].([]any)[0].(obj)
		return d, b, b["rows"].([]any)
	}
	d, b, rows := read()
	// The embedded drawing font wraps both material names to two lines.
	if len(rows) != 2 || rows[0].(obj)["qty"] != 2. || rows[1].(obj)["description"] != "黑色阳极氧化" || b["width"] != 146. || b["height"] != 29. || b["outsideFrame"] != nil {
		t.Fatal(b)
	}
	id := str(b, "id")
	req := func(d obj, i int, desc string) obj {
		return obj{"action": "edit_bom", "bom": obj{"docId": d["docId"], "revision": d["revision"], "id": id, "item": i, "description": desc}}
	}
	for _, bad := range []obj{req(d, 3, "采购说明"), req(d, 1, "含\n控制符"), req(d, 2, strings.Repeat("表面", 700))} {
		if _, fail, _ := c.callTool("drawing", bad); !fail {
			t.Fatal("invalid cell accepted")
		}
	}
	if _, err := s.UpdateBOMCell(id, str(rows[0].(obj), "partName"), "拒绝同名"); err == nil {
		t.Fatal("ambiguous name")
	}
	desc := "本色阳极氧化，外观面不得有夹痕，四周去毛刺，按样板验收，单件独立包装"
	if out := c.mustTool("drawing", req(d, 1, desc)); out["changed"] != true {
		t.Fatal(out)
	}
	if _, bad, _ := c.callTool("drawing", req(d, 2, "stale")); !bad {
		t.Fatal("accepted stale item")
	}
	d, b, rows = read()
	if rows[0].(obj)["description"] != desc || b["height"] != 33. || b["outsideFrame"] != nil {
		t.Fatal(b)
	}
	if out := c.mustTool("drawing", req(d, 1, desc)); out["changed"] != false {
		t.Fatal("no-op", out)
	}
	p := filepath.Join(t.TempDir(), "purchase.osdrw")
	if err := s.SavePath(p); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Drawing; got.BOMTables[0].Rows[0].Description != desc || got.BOMLayouts[id].Height != 33 {
		t.Fatal(got.BOMTables)
	}
	d, _, _ = read()
	c.mustTool("drawing", req(d, 1, ""))
	_, _, rows = read()
	if rows[0].(obj)["description"] != "本色阳极氧化" {
		t.Fatal(rows)
	}
	if _, err = s.MoveBOMTable(id, cad.V2(280, 26)); err != nil {
		t.Fatal(err)
	}
	_, b, _ = read()
	if b["outsideFrame"] != true {
		t.Fatal(b)
	}
}

func TestMCPBendRulesAndTableTransaction(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	spec := drilledSheetInput().Sheet
	spec.Angles = []float64{90, 90}
	spec.BendRules = []cad.BendRule{{Mode: "k", Value: 0}, {Mode: "deduction", Value: 4.4}}
	set := func(id string, params obj) obj { return obj{"action": "update", "featureId": id, "params": params} }
	batch := func(ops ...obj) obj {
		items := []obj{{"type": "feature", "params": obj{"kind": "sheet", "sheet": spec}}}
		for _, patch := range ops {
			items = append(items, obj{"type": "manage_feature", "params": set("$last", patch)})
		}
		return obj{"ops": items}
	}
	data, err := os.ReadFile("testdata/r7/compensated-bracket.csv")
	if err != nil {
		t.Fatal(err)
	}
	table := obj{"bendCSV": string(data)}
	bad := obj{"sheet": obj{"bendRules": []any{obj{}, obj{"mode": "allowance", "value": 30}}}}
	if _, fail, _ := c.callTool("build_part", batch(table, bad)); !fail || len(s.State().Features) != 0 {
		t.Fatal("partial table import")
	}
	c.mustTool("build_part", batch(table))
	snap := s.State()
	id := snap.Features[0].ID
	check := func(count int, length float64) obj {
		t.Helper()
		flat := c.mustTool("inspect", obj{"what": "flat", "limit": 1})
		if int(num(flat, "overrideCount")) != count || math.Abs(num(flat, "length")-length) > 1e-7 || flat["truncated"] != true {
			t.Fatal("wrong flat", flat)
		}
		return flat["bends"].([]any)[0].(obj)
	}
	if b := check(2, 101.8); b["mode"] != "allowance" || num(b, "allowance") != 6.2 || math.Abs(num(b, "effectiveK")-.4735212943395) > 1e-8 || math.Abs(num(b, "deduction")-3.8) > 1e-9 {
		t.Fatal(b)
	}
	dest := filepath.Join(t.TempDir(), "折弯表.csv")
	c.mustTool("export", obj{"format": "bend-csv", "path": dest})
	out, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(out, bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))) {
		t.Fatal("CSV data", string(out), err)
	}
	for _, patch := range []obj{
		obj{"bendCSV": "wrong"},
		obj{"bendCSV": string(data), "sheet": obj{"width": 32}},
		obj{"sheet": obj{"bendRules": []any{obj{"mode": "k"}, obj{}}}},
		obj{"sheet": obj{"bendRules": []any{obj{"mode": "k", "vlaue": .2}, obj{}}}},
	} {
		if res := c.rpc("tools/call", obj{"name": "manage_feature", "arguments": set(id, patch)}); res.Error == nil {
			t.Fatalf("accepted bad patch %v", patch)
		}
	}
	if _, fail, _ := c.callTool("manage_feature", set(id, bad)); !fail || s.State().Revision != snap.Revision {
		t.Fatal("mutated on failure")
	}
	c.mustTool("manage_feature", set(id, obj{"sheet": obj{"bendRules": []any{obj{}, obj{"mode": "k", "value": 0}}}}))
	if b := check(1, 90+3.4*math.Pi); b["inherited"] != true {
		t.Fatal(b)
	}
	c.mustTool("manage_feature", set(id, obj{"sheet": obj{"bendRules": []any{}}}))
	check(0, 90+3.8*math.Pi)
	c.mustTool("manage_feature", set(id, table))
	check(2, 101.8)
	s.Undo()
	check(0, 90+3.8*math.Pi)
}

func TestMCPPatternAfterSourceDrag(t *testing.T) {
	s, _, base := rigidPair(t)
	id := base.Assembly.Components[1].ID
	base, err := s.AddComponentPattern(cad.ComponentPattern{Kind: "linear", SourceIDs: []string{id}, Count1: 2, Dir1: cad.V3(1, 0, 0), Spacing1: 90})
	if err != nil {
		t.Fatal(err)
	}
	client := referenceClient(t, s)
	serial, err := s.StartComponentDrag(base.DocID, base.Revision, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DragComponentFrame(serial, cad.V3(140, 45, 1)); err != nil {
		t.Fatal(err)
	}
	end, err := s.FinishComponentDrag(serial, true)
	if err != nil || end == nil {
		t.Fatal(err)
	}
	instance := base.Assembly.Components[2].ID
	info := client.mustTool("assembly", map[string]any{"action": "inspect", "componentId": instance})
	if info["patternSourceId"] != id || num(info, "revision") != float64(end.Revision) || math.Abs(info["pos"].([]any)[0].(float64)-230) > .01 {
		t.Fatal(info)
	}
}

func TestMCPTravelBoundsAndAtomicEdit(t *testing.T) {
	type obj = map[string]any
	for _, hinge := range []bool{false, true} {
		s, component, in := limitFixture(t, hinge)
		c := referenceClient(t, s)
		info := c.mustTool("assembly", obj{"action": "inspect", "componentId": component})
		if _, active := info["dragAxis"]; active != hinge {
			t.Fatalf("unexpected drag axis for hinge=%v: %v", hinge, info)
		}
		args := obj{"action": "mate", "mateKind": in.Kind, "refA": in.RefA, "refB": in.RefB, "flip": in.Flip, "alignment": in.Alignment}
		rev := s.State().Revision
		for _, invalid := range []obj{nil, {"min": 1}, {"max": 5}, {"min": nil, "max": 5}, {"min": 2, "max": 3, "miin": 1}} {
			args["params"] = invalid
			if r := c.rpc("tools/call", obj{"name": "assembly", "arguments": args}); r.Error == nil || s.State().Revision != rev {
				t.Fatalf("invalid bounds %+v", invalid)
			}
		}
		args["params"] = obj{"min": *in.Min, "max": *in.Max}
		id := str(c.mustTool("assembly", args), "createdId")
		if id == "" {
			t.Fatal("missing mate id")
		}
		check := func(pos float64, unit, status string, dof int) {
			t.Helper()
			out := c.mustTool("assembly", obj{"action": "inspect"})
			rows := out["mates"].([]any)
			m := rows[len(rows)-1].(obj)
			r := m["limit"].(obj)
			if m["id"] != id || r["unit"] != unit || r["status"] != status || math.Abs(num(r, "value")-pos) > 1e-5 || math.Abs(num(r, "toLower")+num(r, "toUpper")-num(r, "max")+num(r, "min")) > 1e-7 {
				t.Fatal(m)
			}
			if got := out["components"].([]any)[1].(obj)["remainingDof"]; got != float64(dof) {
				t.Fatal("remainingDof", got)
			}
		}
		action, unit, init, delta, locked := "move", "mm", 20., 100., 0.
		if hinge {
			action, unit, init, delta, locked = "rotate", "deg", 35., 120., 45.
		}
		check(init, unit, "inside", 1)
		position := obj{"action": "drive_mate", "driver": "position", "mateId": id}
		rev = s.State().Revision
		if r := c.rpc("tools/call", obj{"name": "assembly", "arguments": position}); r.Error == nil {
			t.Fatal("missing target")
		}
		position["value"] = *in.Max + 1
		if _, failed, _ := c.callTool("assembly", position); !failed || s.State().Revision != rev {
			t.Fatal("outside target accepted")
		}
		position["value"] = *in.Min
		out := c.mustTool("assembly", position)
		if out["limit"].(obj)["status"] != "lower" {
			t.Fatal(out)
		}
		check(*in.Min, unit, "lower", 1)
		c.mustTool("workspace", obj{"action": "undo"})
		check(init, unit, "inside", 1)
		c.mustTool("assembly", obj{"action": action, "componentId": component, "delta": []float64{0, 0, delta}})
		check(*in.Max, unit, "upper", 1)
		args["action"], args["mateId"] = "update_mate", id
		args["params"] = obj{"min": 12, "max": 8}
		rev = s.State().Revision
		if _, failed, _ := c.callTool("assembly", args); !failed || s.State().Revision != rev {
			t.Fatal("reversed bounds committed")
		}
		args["params"] = obj{"min": locked, "max": locked}
		c.mustTool("assembly", args)
		check(locked, unit, "locked", 0)
		c.mustTool("workspace", obj{"action": "undo"})
		check(*in.Max, unit, "upper", 1)
		c.mustTool("workspace", obj{"action": "redo"})
		check(locked, unit, "locked", 0)
	}
}

func TestMCPConicExtrusionProfiles(t *testing.T) {
	type obj = map[string]any
	for _, tc := range []struct {
		id      string
		profile obj
		area    float64
		spans   int
	}{
		{"conic", obj{"points": [][]int{{5, 5}, {45, 5}, {25, 30}}, "rho": .65}, 406.089419651706, 1},
		{"parabola", obj{"points": [][]float64{{0, 10}, {0, 0}, {-10, 2.5}, {10, 2.5}}}, 100. / 3, 1},
		{"partial_ellipse", obj{"rx": 18, "ry": 10, "angleDeg": 25, "endAngleDeg": 180}, 90 * math.Pi, 2},
		{"centerpoint_arc_slot", obj{"radius": 16, "width": 6, "startAngleDeg": 12, "endAngleDeg": 129}, 71.4 * math.Pi, 0},
	} {
		t.Run(tc.id, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			tc.profile["kind"] = tc.id
			c.mustTool("build_part", obj{"ops": []obj{{"type": "feature", "params": obj{"kind": "extrude", "depth": 12, "profile": tc.profile}}}})
			snap := s.State()
			if len(snap.Bodies) != 1 || len(snap.Sketches) != 1 || snap.ExactReadiness.ExactCount != 1 || snap.ExactReadiness.Ready != exchange.Available() {
				t.Fatal(snap.Warnings, snap.ExactReadiness)
			}
			id := snap.Sketches[0].ID
			exact := c.mustTool("sketch", obj{"action": "check_profile", "sketchId": id})["exact"].(obj)
			if exact["eligible"] != true || math.Abs(num(exact, "area")-tc.area) > 1e-7 || num(exact, "quadratics") != float64(tc.spans) {
				t.Fatal(exact)
			}
			sk := c.mustTool("inspect", obj{"what": "sketches", "sketchId": id})["sketches"].([]any)[0].(obj)
			first := sk["entities"].([]any)[0].(obj)
			if first["kind"] != tc.id || tc.id == "conic" && num(first, "rho") != .65 || tc.id == "centerpoint_arc_slot" && (num(first, "width") != 6 || math.Abs(num(first, "startAngleRad")-math.Pi/15) > 1e-9) {
				t.Fatal(first)
			}
		})
	}

	s := newSolid()
	c := referenceClient(t, s)
	unchangedSketch(t, s, func() {
		for _, profile := range []obj{
			{"kind": "conic", "points": [][]int{{1, 2}, {3, 4}, {5, 6}}, "rho": 1},
			{"kind": "parabola", "points": [][]int{{0, 5}, {0, 0}, {-4, 4}, {4, 4}}},
			{"kind": "partial_ellipse", "rx": 18, "ry": 10, "endAngleDeg": 360},
			{"kind": "centerpoint_arc_slot", "radius": 16, "width": 6, "endAngleDeg": 359},
		} {
			if _, fail, _ := c.callTool("create_feature", obj{"kind": "extrude", "depth": 5, "profile": profile}); !fail {
				t.Fatal("accepted invalid curve", profile)
			}
		}
	})
}

func TestMCPSplineChainAndRoundTrip(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	top := obj{"kind": "spline", "points": [][]float64{{30, 10}, {20, 18}, {10, 16}, {0, 10}}}
	left := obj{"kind": "arc", "center": []int{0, 0}, "start": []int{0, 10}, "end": []int{0, -10}}
	base := obj{"kind": "polyline", "points": [][]float64{{0, -10}, {30, -10}, {30, 10}}}
	segs := []obj{left, base, top}
	hole := obj{"kind": "spline", "closed": true, "points": [][]int{{18, 0}, {15, -3}, {12, 0}, {15, 3}, {18, 0}}}
	prof := obj{"kind": "chain", "segments": segs, "holes": []obj{hole}}
	extrude := func(p obj) obj { return obj{"kind": "extrude", "depth": 6, "profile": p} }
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			top, {"kind": "spline", "closed": true, "points": [][]int{{1, 2}, {2}, {3, 4}}},
			{"kind": "spline", "closed": true, "points": [][]int{{1, 2}, {2, 3}, {1, 2}}},
			{"kind": "chain", "segments": []obj{top, left}},
			{"kind": "chain", "segments": []obj{top, prof}},
			{"kind": "chain", "segments": []obj{left, base, hole}},
			{"kind": "chain", "segments": segs, "holes": []obj{{"kind": "circle", "radius": 100}}},
			{"kind": "chain", "segments": segs, "holes": []obj{{"kind": "circle", "radius": 2, "center": []int{31, -5}}}},
			{"kind": "chain", "segments": []obj{top, left, {"kind": "line", "a": []int{0, 1}, "b": []int{0}}}},
		} {
			if _, fail, _ := c.callTool("create_feature", extrude(bad)); !fail {
				t.Fatal("bad chain accepted", bad)
			}
		}
		if _, fail, _ := c.callTool("build_part", obj{"ops": []obj{
			{"type": "feature", "params": extrude(prof)}, {"type": "feature", "params": extrude(top)},
		}}); !fail {
			t.Fatal("open spline was committed")
		}
	})
	c.mustTool("build_part", obj{"ops": []obj{{"type": "feature", "params": extrude(prof)}}})
	snap := s.State()
	if len(snap.Sketches) != 1 || len(snap.Bodies) != 1 {
		t.Fatal(snap.Warnings)
	}
	id := snap.Sketches[0].ID
	info := c.mustTool("sketch", obj{"action": "check_profile", "sketchId": id})["exact"].(obj)
	if info["eligible"] != true || num(info, "loops") != 2 || num(info, "cubics") != 7 || num(info, "arcs") != 1 || num(info, "lines") != 2 {
		t.Fatal(info)
	}
	list := c.mustTool("inspect", obj{"what": "sketches", "sketchId": id})["sketches"].([]any)[0].(obj)
	entities := list["entities"].([]any)
	if len(entities) != 5 || entities[3].(obj)["closed"] != false || entities[4].(obj)["closed"] != true || num(entities[4].(obj), "pointCount") != 4 {
		t.Fatal(list)
	}
	if exchange.Available() {
		model := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
		if math.Abs(num(model, "volume")-6*num(info, "area")) > 1e-5 {
			t.Fatal(info, model)
		}
		for format, ext := range map[string]string{"step-exact": "step", "iges": "iges"} {
			path := filepath.Join(t.TempDir(), "样条截面."+ext)
			c.mustTool("export", obj{"format": format, "path": path})
			body, err := exchange.Import(path, ext)
			if err != nil || body == nil {
				t.Fatalf("%s: %v", format, err)
			}
		}
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if len(s.State().Sketches) != 0 {
		t.Fatal("spline history did not undo")
	}
	c.mustTool("create_feature", obj{"kind": "revolve", "axis": "y", "profile": hole, "reverse": true, "angle": 70, "both": true, "angle2": 50})
	feature := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
	if feature["both"] != true || num(feature, "angle2") != 50 || feature["reverse"] != true || feature["axis"] != "y" {
		t.Fatal(feature)
	}
	unchangedSketch(t, s, func() {
		if _, fail, _ := c.callTool("manage_feature", obj{"action": "update", "featureId": feature["id"], "params": obj{"angle2": 300}}); !fail {
			t.Fatal("over-rotation accepted")
		}
	})
	c.mustTool("manage_feature", obj{"action": "update", "featureId": feature["id"], "params": obj{"angle": .01, "both": false, "midplane": true}})
	if exchange.Available() {
		c.mustTool("inspect", obj{"what": "exact"})
	}
}

func TestMCPDrawingFinishPreviewAndSheetMetadata(t *testing.T) {
	type obj = map[string]any
	s, st := openControlSheet(t)
	c := referenceClient(t, s)
	inspect := func() obj { return c.mustTool("drawing", obj{"action": "inspect", "viewId": "dv3"}) }
	reject := func(args obj) {
		t.Helper()
		before := s.State()
		if _, failed, msg := c.callTool("drawing", args); !failed {
			t.Fatalf("accepted %#v => %s", args, msg)
		}
		after := s.State()
		if before.Revision != after.Revision || !reflect.DeepEqual(before.Drawing, after.Drawing) {
			t.Fatal("rejected input changed sheet")
		}
	}
	fields := obj{"material": "45 钢", "partNo": "P-017", "revision": "C"}
	update := obj{"action": "update_sheet", "titleBlock": fields, "docId": st.DocID, "revision": st.Revision}
	reject(obj{"action": "update_sheet", "sheetId": "missing", "titleBlock": fields})
	reject(obj{"action": "update_sheet", "titleBlock": obj{"material": "skip", "notAKey": "bad"}})
	reject(obj{"action": "update_sheet", "titleBlock": obj{"revision": nil}})
	c.mustTool("drawing", update)
	changed := inspect()
	tb := changed["titleBlock"].(obj)
	if tb["material"] != "45 钢" || tb["revision"] != "C" || tb["partNo"] != "P-017" || tb["drawingNo"] != st.Drawing.TitleBlock.DrawingNo || tb["title"] != st.Drawing.TitleBlock.Title {
		t.Fatal(tb)
	}
	reject(update)
	rev := s.State().Revision
	f := obj{"parameter": "Ra", "value": 1.6, "lower": .8, "precision": 1, "removal": "required", "process": "精磨", "allowance": .3, "allAround": true, "lay": "perpendicular"}
	ed := obj{"action": "set", "viewId": "dv3", "anchor": obj{"x": 126, "y": 110.18}, "pos": obj{"x": 136, "y": 142}, "finish": f, "preview": true, "docId": st.DocID, "revision": rev}
	op := obj{"action": "control", "control": ed}
	preview := c.mustTool("drawing", op)
	item := preview["control"].(obj)
	if preview["preview"] != true || item["id"] != nil || item["min"] == nil || item["max"] == nil || item["layout"] != nil || item["target"] != nil || !strings.Contains(str(item, "caption"), "0.8-1.6 µm") || s.State().Revision != rev || num(inspect(), "finishCount") != 0 {
		t.Fatal(preview)
	}
	ed["preview"] = false
	f["removal"] = "prohibited"
	reject(op)
	f["removal"] = "required"
	f["process"] = "line\nbreak"
	reject(op)
	f["process"] = "精磨"
	f["value"] = 1.64
	reject(op)
	f["value"] = 1.6
	ed["label"] = "F"
	reject(op)
	delete(ed, "label")
	id := str(c.mustTool("drawing", op), "createdId")
	reject(op)
	out := inspect()
	rows := out["controls"].([]any)
	got := rows[len(rows)-1].(obj)
	if id != "gdt18" || got["id"] != id || num(out, "controlCount") != 7 || num(out, "finishCount") != 1 || got["finish"].(obj)["lower"] != .8 || got["spec"] != nil || got["target"] != nil || got["layout"] != nil {
		t.Fatal(out)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if num(inspect(), "finishCount") != 0 {
		t.Fatal("undo retained finish")
	}
	c.mustTool("workspace", obj{"action": "redo"})
	if num(inspect(), "finishCount") != 1 {
		t.Fatal("redo lost finish")
	}
	c.mustTool("drawing", obj{"action": "control", "control": obj{"action": "delete", "id": id}})
	if num(inspect(), "finishCount") != 0 {
		t.Fatal("delete retained finish")
	}
}

// port-sketch3d: 3D Sketch + Sweep integration via MCP (compact responses, zero raw meshes)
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

	// 2. Create a 3D Sketch path with 3d_line + 3d_spline + 3D constraints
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

// port-sketch3d: New 2D entity kinds, Sketch Text, Split, Dynamic Mirror, Transform, Blocks, Fully Define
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

// port-part-adv: End-to-end MCP regression covering 3D curves, advanced body ops, material library & draft analysis.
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

// port-drawing-ext: End-to-end MCP regression for Advanced 2D Drawing Views, Detailing & Missing Annotations/Tables.
func TestMCPDrawingViewsExtWorkflow(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// 1. Build a long part with holes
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

	// 6. Weld Symbol, Auto Hole Callout, Auto + Manual Centerlines, Hole Table, Revision Table + Row (also test nested params!)
	weldRes := c.mustTool("drawing", map[string]any{
		"action": "add_weld",
		"params": map[string]any{
			"weld": map[string]any{
				"viewId": frontID, "weldType": "fillet", "side": "arrow", "size": "5", "tailNote": "TIG",
				"anchor": map[string]any{"x": fx + 30, "y": fy}, "pos": map[string]any{"x": fx + 65, "y": fy + 15},
			},
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_hole_callout", "viewId": frontID, "pos": []float64{fx + 40, fy + 25},
	})
	c.mustTool("drawing", map[string]any{"action": "auto_centerlines", "viewId": frontID})
	c.mustTool("drawing", map[string]any{
		"action": "add_centerline",
		"centerline": map[string]any{
			"viewId": frontID, "p1": map[string]any{"x": fx, "y": fy - 25}, "p2": map[string]any{"x": fx, "y": fy + 25},
		},
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_hole_table", "viewId": frontID, "pos": []float64{260, 270}, "tagPrefix": "A",
	})
	revRes := c.mustTool("drawing", map[string]any{
		"action": "add_revision_table", "pos": []float64{260, 220},
	})
	c.mustTool("drawing", map[string]any{
		"action": "add_revision_row", "id": str(revRes, "createdId"),
		"revisionRow": map[string]any{"zone": "B2", "description": "倒角更新", "approved": "QA"},
	})

	// Inspect & verify compact payload (zero raw mesh arrays!)
	insp, failed, rawTxt := c.callTool("drawing", map[string]any{"action": "inspect"})
	if failed {
		t.Fatalf("drawing inspect failed: %s", rawTxt)
	}
	if strings.Contains(rawTxt, "positions") || strings.Contains(rawTxt, "triangles") {
		t.Fatalf("drawing inspect must never leak raw mesh arrays")
	}
	if num(insp, "hatchCount") != 1 || num(insp, "ordinateDimCount") != 1 || num(insp, "chamferDimCount") != 1 ||
		num(insp, "weldCount") != 1 || num(insp, "holeCalloutCount") < 1 || num(insp, "holeTableCount") != 1 ||
		num(insp, "revisionTableCount") != 1 || num(insp, "centerlineCount") < 1 {
		t.Fatalf("unexpected drawing-ext counts: %+v", insp)
	}

	// Export parity: SVG, UTF-8 DXF, Vector PDF via MCP
	tmpDir := t.TempDir()
	for _, fmtExt := range []string{"svg", "dxf", "pdf"} {
		outPath := filepath.Join(tmpDir, "drawing_ext_sheet."+fmtExt)
		c.mustTool("export", map[string]any{"format": fmtExt, "path": outPath})
		info, err := os.Stat(outPath)
		if err != nil || info.Size() < 300 {
			t.Fatalf("expected non-empty %s export at %s (err=%v)", fmtExt, outPath, err)
		}
	}

	// Delete hatch & weld via unified delete_annotation
	c.mustTool("drawing", map[string]any{"action": "delete_annotation", "id": str(hatRes, "createdId")})
	c.mustTool("drawing", map[string]any{"action": "delete_annotation", "id": str(weldRes, "createdId")})
	inspAfter := c.mustTool("drawing", map[string]any{"action": "inspect"})
	if num(inspAfter, "hatchCount") != 0 || num(inspAfter, "weldCount") != 0 {
		t.Fatalf("expected hatchCount=0 and weldCount=0 after delete_annotation, got %+v", inspAfter)
	}
}

// port-assembly-ext
func TestMCPAssemblyExtAndUndoRedo(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)

	// 1. Create an assembly, query Toolbox catalog, and insert an ISO M8 hex bolt.
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "assembly"})
	cat := c.mustTool("assembly", map[string]any{"action": "toolbox_catalog"})
	catList, _ := cat["catalog"].([]any)
	if len(catList) != 5 {
		t.Fatalf("expected 5 toolbox families via MCP, got %d", len(catList))
	}
	boltRes := c.mustTool("assembly", map[string]any{
		"action":  "insert_toolbox",
		"toolbox": map[string]any{"kind": "hex_bolt", "size": "M8", "length": 30},
		"pos":     []float64{120, 0, 0},
		"fixed":   true,
	})
	if str(boltRes, "createdId") == "" {
		t.Fatalf("expected createdId for insert_toolbox")
	}

	// 2. Insert two plates and add a Profile Center mate with 15 mm offset!
	p1 := c.mustTool("assembly", map[string]any{"action": "insert", "presetKind": "plate", "pos": []float64{0, 0, 0}, "fixed": true})
	c1ID := str(p1, "createdId")
	p2 := c.mustTool("assembly", map[string]any{"action": "insert", "presetKind": "plate", "pos": []float64{30, -15, 60}, "fixed": false})
	c2ID := str(p2, "createdId")

	c.mustTool("assembly", map[string]any{
		"action":   "mate",
		"mateKind": "profile_center",
		"refA":     map[string]any{"componentId": c1ID, "refKind": "plane", "localPoint": map[string]any{"x": 0, "y": 0, "z": 12}, "localNormal": map[string]any{"x": 0, "y": 0, "z": 1}},
		"refB":     map[string]any{"componentId": c2ID, "refKind": "plane", "localPoint": map[string]any{"x": 0, "y": 0, "z": 0}, "localNormal": map[string]any{"x": 0, "y": 0, "z": 1}},
		"value":    15,
		"params":   map[string]any{"alignment": "aligned", "lockRotation": true},
	})

	// 3. Check hole alignment between the two stacked plates (both have central Ø20 hole at X=0, Y=0!).
	ha := c.mustTool("assembly", map[string]any{
		"action": "hole_alignment",
		"params": map[string]any{"maxDeviation": 5, "alignedTol": 0.05},
	})
	if num(ha, "alignedCount") < 1 {
		t.Fatalf("expected >=1 aligned hole pair between stacked plates, got %+v", ha)
	}

	// 4. Check clearance (gap is 15 mm, threshold 20 mm => violation; threshold 10 mm => pass).
	clr := c.mustTool("assembly", map[string]any{
		"action": "clearance",
		"params": map[string]any{"minClearance": 20},
	})
	if num(clr, "violationCount") < 1 {
		t.Fatalf("expected clearance violation below 20 mm, got %+v", clr)
	}

	// 5. Add Assembly Extruded Cut across c1 & verify volume drops and Undo/Redo restores!
	beforeInsp := c.mustTool("assembly", map[string]any{"action": "inspect"})
	volBefore := num(beforeInsp, "totalVolume")
	cutRes := c.mustTool("assembly", map[string]any{
		"action": "assembly_cut",
		"params": map[string]any{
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
	cutID := str(cutRes, "createdId")
	if cutID == "" {
		t.Fatalf("expected createdId for assembly_cut")
	}
	afterCut := c.mustTool("assembly", map[string]any{"action": "inspect"})
	volAfter := num(afterCut, "totalVolume")
	if volAfter >= volBefore-500 {
		t.Fatalf("expected assembly cut to reduce volume: before=%.2f after=%.2f", volBefore, volAfter)
	}

	// 6. Mirror opposite-hand, then Undo twice (undo mirror + undo assembly_cut) and Redo!
	mirRes := c.mustTool("assembly", map[string]any{
		"action": "mirror",
		"params": map[string]any{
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

	// Suppress & delete assembly feature.
	c.mustTool("assembly", map[string]any{"action": "suppress_assembly_feature", "featureId": cutID})
	c.mustTool("assembly", map[string]any{"action": "delete_assembly_feature", "featureId": cutID})

	// 7. Copy with mates & Replace component.
	cwmRes := c.mustTool("assembly", map[string]any{
		"action": "copy_with_mates",
		"params": map[string]any{"sourceCompId": c2ID, "offset": map[string]any{"x": 90, "y": 0, "z": 0}},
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

	// 8. Verify MCP inspect payload contains no raw vertex/triangle mesh arrays!
	rawInspect, _ := json.Marshal(afterRedo)
	for _, forbidden := range []string{"positions", "normals", "indices", "verts"} {
		if strings.Contains(strings.ToLower(string(rawInspect)), `"`+forbidden+`"`) {
			t.Fatalf("MCP inspect leaked raw mesh field %q", forbidden)
		}
	}
}

// port-weldments: End-to-end MCP test for Weldments (structural profiles, 3D sketch structural members,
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
	state := c.mustTool("inspect", map[string]any{"what": "summary"})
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

func TestMCPTokenEfficiencyAndBudgets(t *testing.T) {
	c := referenceClient(t, newSolid())
	for category, entries := range schemaIndexPayload() {
		if kinds, ok := entries.([]string); ok {
			for _, kind := range kinds {
				if _, found := lookupKindSchema(kind); !found {
					t.Errorf("%s lists unavailable schema %q", category, kind)
				}
			}
		}
	}
	for _, kind := range []string{"workspace", "design", "configure", "assembly", "drawing", "export", "refresh_bom", "compare_revision", "check_manufacturability"} {
		schema := c.mustTool("inspect", objMap{"what": "schema", "kind": kind})
		if schema["tool"] == nil || schema["example"] == nil {
			t.Fatalf("missing usage for %s: %v", kind, schema)
		}
	}

	// 1. Handshake budget: initialize + tools/list
	initRes := c.rpc("initialize", map[string]any{
		"protocolVersion": mcp.LatestProtocolVersion,
		"clientInfo":      map[string]any{"name": "budget-test", "version": "1.0"},
	})
	if initRes.Error != nil {
		t.Fatalf("initialize error: %+v", initRes.Error)
	}
	var initPayload struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(initRes.Result, &initPayload); err != nil {
		t.Fatalf("unmarshal initialize: %v", err)
	}
	if len(initPayload.Instructions) > 1600 {
		t.Fatalf("initialize instructions bloated: %d bytes (target <= 1600)", len(initPayload.Instructions))
	}

	toolsRes := c.rpc("tools/list", map[string]any{})
	if toolsRes.Error != nil {
		t.Fatalf("tools/list error: %+v", toolsRes.Error)
	}
	if len(toolsRes.Result) > 8500 {
		t.Fatalf("tools/list too large: %d bytes (target <= 8500)", len(toolsRes.Result))
	}
	var catalog mcp.ListToolsResult
	if err := json.Unmarshal(toolsRes.Result, &catalog); err != nil {
		t.Fatal(err)
	}
	for _, tool := range catalog.Tools {
		if strings.TrimSpace(tool.Description) == "" {
			t.Fatalf("missing description for %s", tool.Name)
		}
		if tool.Name == "build_part" || tool.Name == "export" {
			if a := tool.Annotations; a != nil && a.DestructiveHint != nil && !*a.DestructiveHint {
				t.Fatalf("%s can replace existing content", tool.Name)
			}
		}
	}
	handshakeBytes := len(initRes.Result) + len(toolsRes.Result)
	t.Logf("MCP handshake budget: initialize=%dB (instructions=%dB), tools/list=%dB, total=%dB (~%d tokens)",
		len(initRes.Result), len(initPayload.Instructions), len(toolsRes.Result), handshakeBytes, handshakeBytes/4)
	if handshakeBytes > 10500 {
		t.Fatalf("total handshake too large: %d bytes (target <= 10500)", handshakeBytes)
	}

	// 2. Step-by-step response compactness (no 2x structuredContent duplication)
	stepRes := c.rpc("tools/call", map[string]any{
		"name":      "create_primitive",
		"arguments": map[string]any{"kind": "box", "width": 80, "height": 50, "depth": 15},
	})
	if stepRes.Error != nil {
		t.Fatalf("create_primitive error: %+v", stepRes.Error)
	}
	if strings.Contains(string(stepRes.Result), `"structuredContent"`) {
		t.Fatalf("expected structuredContent omitted for token efficiency, got: %s", string(stepRes.Result))
	}
	t.Logf("create_primitive response size: %d bytes (~%d tokens)", len(stepRes.Result), len(stepRes.Result)/4)
	if len(stepRes.Result) > 450 {
		t.Fatalf("create_primitive response too large: %d bytes (target <= 450): %s", len(stepRes.Result), string(stepRes.Result))
	}

	// 3. Filtered catalog queries stay compact
	wpAll := c.rpc("tools/call", map[string]any{
		"name":      "inspect",
		"arguments": map[string]any{"what": "weldment_profiles"},
	})
	wpFiltered := c.rpc("tools/call", map[string]any{
		"name":      "inspect",
		"arguments": map[string]any{"what": "weldment_profiles", "standard": "ISO", "limit": 5},
	})
	if len(wpFiltered.Result) >= len(wpAll.Result)/2 {
		t.Fatalf("expected filtered weldment_profiles (%dB) << unfiltered (%dB)", len(wpFiltered.Result), len(wpAll.Result))
	}
	matFiltered := c.mustTool("inspect", map[string]any{"what": "materials", "category": "steel", "limit": 3})
	if num(matFiltered, "count") > 3 {
		t.Fatalf("expected materials limit<=3, got %v", matFiltered["count"])
	}
}

func TestMCPWorkspaceTitleAndHoleTypeAliases(t *testing.T) {
	c := referenceClient(t, newSolid())

	// 1. workspace(action="new", title=...) sets document title for part, assembly, and drawing
	p := c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "title": "FlangedBearingHousing"})
	if str(p, "title") != "FlangedBearingHousing" {
		t.Fatalf("expected part title FlangedBearingHousing, got %q", str(p, "title"))
	}
	a := c.mustTool("workspace", map[string]any{"action": "new", "docKind": "assembly", "title": "MainAssembly"})
	if str(a, "title") != "MainAssembly" {
		t.Fatalf("expected assembly title MainAssembly, got %q", str(a, "title"))
	}
	d := c.mustTool("workspace", map[string]any{"action": "new", "docKind": "drawing", "title": "HousingSheet"})
	if str(d, "title") != "HousingSheet" {
		t.Fatalf("expected drawing title HousingSheet, got %q", str(d, "title"))
	}

	// Switch back to part and test holeType aliases ("simple", "drill") + helpful error on invalid value
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": str(p, "docId")})
	c.mustTool("create_primitive", map[string]any{"kind": "box", "width": 80, "height": 60, "depth": 20})

	for idx, alias := range []string{"simple", "drill"} {
		res := c.mustTool("create_feature", map[string]any{
			"kind":     "hole",
			"plane":    "front",
			"offset":   20,
			"holeType": alias,
			"diameter": 8,
			"through":  true,
			"points":   [][]float64{{float64(-15 + idx*30), 0}},
		})
		if str(res, "createdId") == "" {
			t.Fatalf("holeType alias %q failed: %+v", alias, res)
		}
	}

	_, isErr, rawErr := c.callTool("create_feature", map[string]any{
		"kind":     "hole",
		"plane":    "front",
		"offset":   20,
		"holeType": "bogus_hole",
		"diameter": 8,
		"through":  true,
	})
	if !isErr || !strings.Contains(rawErr, "straight") || !strings.Contains(rawErr, "counterbore") {
		t.Fatalf("expected helpful holeType error listing valid values, got isErr=%v raw=%s", isErr, rawErr)
	}
}

func TestMCPSourceDensityAndOverrides(t *testing.T) {
	type obj = map[string]any
	for _, name := range []string{"1060 Alloy", "Unlisted alloy"} {
		t.Run(name, func(t *testing.T) {
			d := cad.NewPresetPart("block")
			d.ApplySourceMaterial(&cad.ParasolidInfo{Material: name, MaterialDensity: 2765})
			data, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "density.osd")
			if err = os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			s := newSolid()
			c := referenceClient(t, s)
			c.mustTool("workspace", obj{"action": "open", "path": file})
			check := func(rho float64, source bool) {
				t.Helper()
				r := c.mustTool("inspect", obj{"what": "mass"})
				if math.Abs(num(r, "density")-rho) > 1e-8 || math.Abs(num(r, "mass")-num(r, "volume")*rho*1e-9) > 1e-10 || (r["densityBasis"] == "source_configuration") != source {
					t.Fatal(r)
				}
			}
			check(2765, true)
			q := c.mustTool("inspect", obj{"what": "materials", "id": "aluminum_1060"})
			if num(q, "sourceDensity") != 2765 || num(q["materials"].([]any)[0].(obj), "density") != 2700 || (q["activeMaterialId"] != nil) != (name == "1060 Alloy") {
				t.Fatal(q)
			}
			if r := c.mustTool("inspect", obj{"what": "mass", "density": 5000}); r["densityBasis"] != "override" || math.Abs(num(r, "density")-5000) > 1e-8 {
				t.Fatal(r)
			}
			c.mustTool("ref_geom", obj{"action": "set_material", "params": obj{"materialId": "abs", "bodyId": "body1"}})
			check(1020, false)
			c.mustTool("ref_geom", obj{"action": "clear_material", "bodyId": "body1"})
			check(2765, true)
			c.mustTool("ref_geom", obj{"action": "set_material", "materialId": "aluminum_1060"})
			check(2700, false)
			if v := s.Undo(); v.SourceDensity != 2765 {
				t.Fatal("undo lost source density")
			}
			check(2765, true)
			if v := s.Redo(); v.SourceDensity != 0 {
				t.Fatal("redo retained obsolete source density")
			}
			check(2700, false)
			c.mustTool("ref_geom", obj{"action": "clear_material"})
			check(7850, false)
		})
	}
}

func TestMCPMaterialOpticsMatchViewport(t *testing.T) {
	// The desktop IPC uses json/v2, while MCP uses encoding/json. A zero
	// IOR on the wire would turn coated ABS into a perfect reflector.
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "width": 20, "height": 12, "depth": 5})
	for _, id := range []string{"abs_plastic", "polycarbonate", "borosilicate_glass", "acrylic", "brass"} {
		c.mustTool("ref_geom", obj{"action": "set_material", "materialId": id, "bodyId": "body1"})
		q := c.mustTool("inspect", obj{"what": "materials", "id": id})
		m := q["materials"].([]any)[0].(obj)
		wire, err := jsonv2.Marshal(s.State().MaterialSpecs[id], e2eJSONOpts)
		if err != nil {
			t.Fatal(err)
		}
		var view obj
		if err := json.Unmarshal(wire, &view); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"ior", "clearcoat", "transmission", "metalness", "roughness", "opacity", "color"} {
			if view[key] != m[key] {
				t.Errorf("%s %s differs between viewport %v and MCP %v", id, key, view[key], m[key])
			}
		}
		if m["transmission"] == nil && m["ior"] != nil || m["transmission"] != nil && num(m, "ior") <= 1 {
			t.Errorf("unexpected optical parameters for %s: %v", id, m)
		}
	}
}

func TestMCPMaterialTransactionsAndPreviews(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "width": 40, "height": 30, "depth": 10})
	before := s.State()
	c.mustTool("inspect", obj{"what": "schema", "kind": "materials"})
	for id, rho := range map[string]float64{"aluminum_1060": 2700, "aluminum_bronze": 7400} {
		q := c.mustTool("inspect", obj{"what": "materials", "params": obj{"category": "metal", "id": id}})
		if num(q, "count") != 1 || num(q["materials"].([]any)[0].(obj), "density") != rho {
			t.Fatal(q)
		}
	}
	glass := c.mustTool("inspect", obj{"what": "materials", "params": obj{"category": "glass"}})
	if num(glass, "count") != 3 || str(glass, "docId") != before.DocID {
		t.Fatal(glass)
	}
	for _, raw := range glass["materials"].([]any) {
		m := raw.(obj)
		if str(m, "family") != "glass" || num(m, "ior") <= 1 || num(m, "transmission") <= 0 {
			t.Fatal(m)
		}
	}
	limited := c.mustTool("inspect", obj{"what": "materials", "category": "plastic", "limit": 2})
	if num(limited, "count") != 2 || limited["truncated"] != true {
		t.Fatal(limited)
	}
	set := obj{"action": "set_material", "docId": before.DocID, "ifRevision": before.Revision, "params": obj{"materialId": "brushed_steel"}}
	result := c.mustTool("ref_geom", set)
	base := s.State()
	if base.Material == nil || base.Material.ID != "brushed_steel" || base.BodyRev != before.BodyRev || int(num(result, "revision")) != base.Revision {
		t.Fatal(result)
	}
	for _, bad := range []obj{set, {"action": "clear_material", "docId": "wrong"}, {"action": "set_material", "params": obj{"bodyId": "body2", "materialId": "abs"}}} {
		if _, failed, _ := c.callTool("ref_geom", bad); !failed || s.State().Revision != base.Revision {
			t.Fatal("rejected edit mutated part", bad)
		}
	}
	ops := []obj{{"type": "ref_geom", "params": obj{"action": "set_material", "materialId": "clear_glass", "bodyId": "body1"}}}
	preview := c.mustTool("build_part", obj{"ops": ops, "dryRun": true, "inspect": obj{"what": "materials"}})
	report := preview["inspection"].(obj)
	if preview["committed"] != false || report["bodyMaterials"].(obj)["body1"] != "clear_glass" || report["docId"] != nil || num(report, "count") != 2 || s.State().Revision != base.Revision {
		t.Fatal(preview)
	}
	commit := preview["commitGuard"].(obj)
	commit["ops"] = ops
	c.mustTool("build_part", commit)
	mass := c.mustTool("inspect", obj{"what": "mass"})
	if mass["materialId"] != "clear_glass" || math.Abs(num(mass, "mass")-0.03) > 1e-8 {
		t.Fatal(mass)
	}
	changed := s.State()
	if changed.MaterialSpecs["clear_glass"].IOR != 1.52 {
		t.Fatal(changed.MaterialSpecs)
	}
	glb := filepath.Join(t.TempDir(), "玻璃.glb")
	c.mustTool("export", obj{"format": "glb", "path": glb, "docId": changed.DocID, "ifRevision": changed.Revision})
	data, err := os.ReadFile(glb)
	if err != nil {
		t.Fatal(err)
	}
	scene, err := exchange.ImportGLB(data)
	if err != nil || len(scene.Materials) != 1 || scene.Materials[0].IOR != 1.52 || scene.Materials[0].Transmission != .92 {
		t.Fatal(err, scene)
	}
	// Export publishes a new status revision. Test rollback against that revision.
	changed = s.State()
	if _, failed, _ := c.callTool("build_part", obj{"ops": []obj{{"type": "ref_geom", "params": obj{"action": "clear_material", "bodyId": "body1"}}, {"type": "ref_geom", "params": obj{"action": "set_material", "materialId": "unknown-material"}}}}); !failed || s.State().Revision != changed.Revision || s.State().BodyMaterials["body1"] != "clear_glass" {
		t.Fatal("batch was not atomic")
	}
	c.mustTool("ref_geom", obj{"action": "clear_material", "params": obj{"bodyId": "body1"}})
	if m := c.mustTool("inspect", obj{"what": "mass"}); m["materialId"] != "brushed_steel" {
		t.Fatal(m)
	}
	if s.Undo().BodyMaterials["body1"] != "clear_glass" || len(s.Redo().BodyMaterials) != 0 {
		t.Fatal("undo/redo lost material or source")
	}
}

func TestMCPImpellerWindowMaterials(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	raw, err := os.ReadFile("testdata/advanced/impeller-window.json")
	if err != nil {
		t.Fatal(err)
	}
	var recipe obj
	if err := json.Unmarshal(raw, &recipe); err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, newSolid())
	result := c.mustTool("build_part", recipe)
	check := result["check"].(obj)
	if check["source"] != "occt" || check["watertight"] != true || num(check, "bodyCount") != 30 {
		t.Fatal(check)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "impeller.osd")
	c.mustTool("workspace", obj{"action": "save", "path": path})
	c = referenceClient(t, newSolid())
	c.mustTool("workspace", obj{"action": "open", "path": path})
	materials := c.mustTool("inspect", obj{"what": "materials", "limit": 1})
	assignments := materials["bodyMaterials"].(obj)
	if len(assignments) != 30 || materials["unresolvedCount"] != nil || assignments["body3"] != "polycarbonate" || assignments["body16"] != "borosilicate_glass" {
		t.Fatal(materials)
	}
	// Each blade is bounded by four circular arcs. A spurious flat at a
	// chord transition breaks both the face count and per-body integration.
	faces := c.mustTool("inspect", obj{"what": "faces", "bodyIndex": 5})["faces"].([]any)
	cylinders := 0
	for _, row := range faces {
		if row.(obj)["kind"] == "cylinder" {
			cylinders++
		}
	}
	if len(faces) != 6 || cylinders != 4 {
		t.Fatal(faces)
	}
	// Volumes computed from the revolved sections, circular segments and
	// perforated disks, with each material's catalog density in kg/m³.
	exact := c.mustTool("inspect", obj{"what": "exact"})
	if exact["massSource"] != "occt_per_body" || math.Abs(num(exact["model"].(obj), "volume")-139816.17781) > .001 ||
		math.Abs(num(exact["massProperties"].(obj), "mass")-.373515104) > 1e-8 {
		t.Fatal(exact)
	}
	glb := filepath.Join(dir, "impeller.glb")
	c.mustTool("export", obj{"format": "glb", "path": glb})
	data, err := os.ReadFile(glb)
	if err != nil {
		t.Fatal(err)
	}
	scene, err := exchange.ImportGLB(data)
	if err != nil || len(scene.Materials) != 6 || len(scene.WorldMeshes()) != 30 {
		t.Fatal("lost bodies or materials on GLB round trip", err)
	}
}

func TestMCPVisualSnapshotCapture(t *testing.T) {
	svc := newSolid()
	var guiRevs []int
	var guiMu sync.Mutex
	svc.enableGUI(func(snap Snapshot) {
		guiMu.Lock()
		guiRevs = append(guiRevs, snap.Revision)
		guiMu.Unlock()
	})
	c := referenceClient(t, svc)

	// Step-by-step incremental modeling (each step triggers live GUI refresh)
	c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part", "title": "SnapshotBracket"})
	c.mustTool("create_primitive", map[string]any{"kind": "box", "plane": "top", "width": 100, "height": 60, "depth": 14})
	c.mustTool("create_primitive", map[string]any{"kind": "cylinder", "plane": "top", "offset": 14, "radius": 20, "depth": 28})
	c.mustTool("create_feature", map[string]any{
		"kind": "hole", "plane": "top", "offset": 42, "holeType": "simple", "diameter": 16, "through": true, "points": [][]float64{{0, 0}},
	})

	guiMu.Lock()
	revCount := len(guiRevs)
	guiMu.Unlock()
	if revCount < 4 {
		t.Fatalf("expected live GUI notifications on every incremental step, got %d", revCount)
	}

	callSnapshot := func(args map[string]any) (mcp.ToolResult, image.Image, []byte, map[string]any) {
		t.Helper()
		rpcRes := c.rpc("tools/call", map[string]any{"name": "inspect", "arguments": args})
		if rpcRes.Error != nil {
			t.Fatalf("snapshot rpc error: %+v", rpcRes.Error)
		}
		var tr mcp.ToolResult
		if err := json.Unmarshal(rpcRes.Result, &tr); err != nil {
			t.Fatalf("unmarshal ToolResult: %v", err)
		}
		if tr.IsError {
			t.Fatalf("snapshot returned tool error: %+v", tr.Content)
		}
		if tr.StructuredContent != nil {
			t.Fatalf("snapshot must not duplicate data in structuredContent")
		}
		if len(tr.Content) < 1 || tr.Content[0].Type != "image" {
			t.Fatalf("expected image content block, got %+v", tr.Content)
		}
		raw, err := base64.StdEncoding.DecodeString(tr.Content[0].Data)
		if err != nil {
			t.Fatalf("base64 decode snapshot: %v", err)
		}
		var img image.Image
		switch tr.Content[0].MimeType {
		case "image/jpeg":
			img, err = jpeg.Decode(bytes.NewReader(raw))
		case "image/png":
			img, err = png.Decode(bytes.NewReader(raw))
		default:
			t.Fatalf("unexpected mimeType %q", tr.Content[0].MimeType)
		}
		if err != nil {
			t.Fatalf("decode %s image: %v", tr.Content[0].MimeType, err)
		}
		var meta map[string]any
		if len(tr.Content) > 1 && tr.Content[1].Type == "text" {
			_ = json.Unmarshal([]byte(tr.Content[1].Text), &meta)
		}
		return tr, img, raw, meta
	}

	assertHasRenderedGeometry := func(img image.Image, name string) {
		t.Helper()
		b := img.Bounds()
		var minLuma, maxLuma uint32 = 1 << 30, 0
		for y := b.Min.Y; y < b.Max.Y; y += 4 {
			for x := b.Min.X; x < b.Max.X; x += 4 {
				r, g, bl, _ := img.At(x, y).RGBA()
				luma := (r*299 + g*587 + bl*114) / 1000
				if luma < minLuma {
					minLuma = luma
				}
				if luma > maxLuma {
					maxLuma = luma
				}
			}
		}
		if maxLuma-minLuma < 12000 {
			t.Fatalf("%s snapshot appears blank/flat (luma range %d..%d)", name, minLuma, maxLuma)
		}
	}

	// 1. Default ISO JPEG snapshot (640x480)
	_, isoImg, isoBytes, isoMeta := callSnapshot(map[string]any{"what": "snapshot"})
	if math.Abs(num(isoMeta, "volume")-svc.State().reportedVolume()) > 1e-4 {
		t.Fatalf("snapshot volume disagrees with the current model: %v", isoMeta)
	}
	if isoImg.Bounds().Dx() != 640 || isoImg.Bounds().Dy() != 480 {
		t.Fatalf("expected 640x480 default iso snapshot, got %v", isoImg.Bounds())
	}
	if len(isoBytes) > 45*1024 {
		t.Fatalf("iso JPEG snapshot too large: %d bytes (budget <= 45KB)", len(isoBytes))
	}
	assertHasRenderedGeometry(isoImg, "iso")
	if str(isoMeta, "renderer") != "software-3d" || num(isoMeta, "bodyCount") < 1 {
		t.Fatalf("unexpected snapshot meta: %+v", isoMeta)
	}
	t.Logf("ISO JPEG 640x480 snapshot: %d bytes (base64 %d chars)", len(isoBytes), base64.StdEncoding.EncodedLen(len(isoBytes)))

	// 2. Multi-view 2x2 contact sheet (800x600 JPEG)
	_, multiImg, multiBytes, multiMeta := callSnapshot(map[string]any{"what": "snapshot", "view": "multi"})
	if multiImg.Bounds().Dx() != 800 || multiImg.Bounds().Dy() != 600 {
		t.Fatalf("expected 800x600 multi snapshot, got %v", multiImg.Bounds())
	}
	if len(multiBytes) > 85*1024 {
		t.Fatalf("multi JPEG snapshot too large: %d bytes (budget <= 85KB)", len(multiBytes))
	}
	assertHasRenderedGeometry(multiImg, "multi")
	if str(multiMeta, "view") != "multi" {
		t.Fatalf("expected view=multi in meta, got %+v", multiMeta)
	}
	t.Logf("Multi 2x2 JPEG 800x600 snapshot: %d bytes", len(multiBytes))
	if str(multiMeta, "sideView") != "right" {
		t.Fatal(multiMeta)
	}
	_, _, rightBefore, _ := callSnapshot(map[string]any{"what": "snapshot", "view": "right"})
	svc.SetGBViews(true)
	_, _, gbBytes, gbMeta := callSnapshot(map[string]any{"what": "snapshot", "view": "quad"})
	_, _, rightAfter, rightMeta := callSnapshot(map[string]any{"what": "snapshot", "view": "right"})
	svc.SetGBViews(false)
	if str(gbMeta, "sideView") != "left" || bytes.Equal(multiBytes, gbBytes) {
		t.Fatalf("multi screenshot did not follow the standard side preference: %+v", gbMeta)
	}
	if str(rightMeta, "view") != "right" || !bytes.Equal(rightBefore, rightAfter) {
		t.Fatal("an explicit right view must preserve the requested basis")
	}

	// 3. Section view snapshot
	_, secImg, secBytes, _ := callSnapshot(map[string]any{"what": "snapshot", "view": "section", "normal": []float64{0, 0, 1}})
	assertHasRenderedGeometry(secImg, "section")
	t.Logf("Section JPEG 640x480 snapshot: %d bytes", len(secBytes))

	// 4. PNG vs JPEG compression check at 640x480
	_, pngImg, pngBytes, _ := callSnapshot(map[string]any{"what": "snapshot", "format": "png"})
	if pngImg.Bounds().Dx() != 640 || pngImg.Bounds().Dy() != 480 {
		t.Fatalf("expected 640x480 png snapshot, got %v", pngImg.Bounds())
	}
	t.Logf("PNG vs JPEG 640x480: PNG=%d bytes, JPEG=%d bytes", len(pngBytes), len(isoBytes))
	previous := pngBytes
	for _, id := range []string{"brushed_steel", "polycarbonate", "clear_glass", ""} {
		action := "set_material"
		if id == "" {
			action = "clear_material"
		}
		edit := c.mustTool("ref_geom", map[string]any{"action": action, "bodyId": "body1", "materialId": id})
		_, _, pixels, meta := callSnapshot(map[string]any{"what": "snapshot", "format": "png", "params": map[string]any{"docId": edit["docId"], "ifRevision": edit["revision"]}})
		if meta["docId"] != edit["docId"] || meta["revision"] != edit["revision"] {
			t.Fatal("snapshot does not match the submitted material revision", meta, edit)
		}
		if meta["renderer"] != "software-3d" || bytes.Equal(pixels, previous) || bytes.Equal(pixels, pngBytes) != (id == "") {
			t.Fatal("unexpected material screenshot", id)
		}
		previous = pixels
	}
	for _, source := range []string{"software", "auto", "live"} {
		for _, stale := range []map[string]any{{"ifRevision": isoMeta["revision"]}, {"docId": "other"}} {
			args := map[string]any{"what": "snapshot", "source": source, "includeMeta": false, "params": stale}
			if _, bad, why := c.callTool("inspect", args); !bad || !strings.Contains(why, "revision_conflict") {
				t.Fatalf("stale %s capture was not rejected: %s", source, why)
			}
		}
	}
	// A tab may change between metadata capture and automatic software fallback.
	staleRev := int(num(isoMeta, "revision"))
	adapter := mcpAdapter{svc: svc}
	if _, data, _, failure := adapter.renderSoftwareSnapshot(snapshotRequest{Width: 160, Height: 120}, mcpRevisionGuard{IfRevision: &staleRev}); failure == nil || len(data) != 0 {
		t.Fatal("software fallback mixed the old revision with the current mesh")
	}

	// 5. Drawing snapshot + standard_3views idempotency (with and without sourceDocId)
	partID := str(c.mustTool("inspect", map[string]any{"what": "summary"}), "docId")
	c.mustTool("drawing", map[string]any{"action": "create_from_doc", "sourceDocId": partID, "paperSize": "A3"})
	c.mustTool("drawing", map[string]any{"action": "standard_3views", "sourceDocId": partID})
	c.mustTool("drawing", map[string]any{"action": "standard_3views"})
	drwInfo := c.mustTool("drawing", map[string]any{"action": "inspect"})
	if views, _ := drwInfo["views"].([]any); len(views) != 4 {
		t.Fatalf("expected standard_3views after create_from_doc to stay at 4 views (no duplicates), got %d", len(views))
	}
	_, drwImg, drwBytes, drwMeta := callSnapshot(map[string]any{"what": "snapshot", "width": 640, "height": 480})
	assertHasRenderedGeometry(drwImg, "drawing")
	if str(drwMeta, "renderer") != "software-2d" {
		t.Fatalf("expected software-2d renderer for drawing, got %+v", drwMeta)
	}
	t.Logf("Drawing JPEG 640x480 snapshot: %d bytes", len(drwBytes))

	// 6. Verify exact section half-space clipping leaves zero vertices on the +normal side
	clipped := clipTriToHalfSpace(cad.V3(0, 0, -10), cad.V3(10, 0, -10), cad.V3(5, 10, 10), cad.V3(0, 0, 0), cad.V3(0, 0, 1))
	if len(clipped) != 2 {
		t.Fatalf("expected 2 clipped triangles for straddling tri (2 in, 1 out), got %d", len(clipped))
	}
	for _, tri := range clipped {
		for _, v := range tri {
			if v.Z > 1e-6 {
				t.Fatalf("clipped triangle vertex leaked past section plane: %+v", v)
			}
		}
	}
	sa, sb, ok := clipSegmentToHalfSpace(cad.V3(0, 0, -10), cad.V3(0, 0, 10), cad.V3(0, 0, 0), cad.V3(0, 0, 1))
	if !ok || sa.Z > 1e-6 || math.Abs(sb.Z) > 1e-6 {
		t.Fatalf("unexpected clipped segment: ok=%v a=%+v b=%+v", ok, sa, sb)
	}
}

func TestMCPModelPartPromptAndBatchStrict(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	srv, stop := startMCPServer(newSolid())
	defer stop()
	c := newMCPTestClient(t, srv.Addr())
	reply := c.rpc("prompts/get", map[string]any{"name": "model_part"})
	var prompt mcp.PromptResult
	if err := json.Unmarshal(reply.Result, &prompt); err != nil || len(prompt.Messages) == 0 {
		t.Fatalf("prompt: %s", reply.Result)
	}
	_, example, found := strings.Cut(prompt.Messages[0].Content.Text, "\n{")
	var batch map[string]any
	if !found || json.Unmarshal([]byte("{"+example), &batch) != nil {
		t.Fatalf("missing executable example: %s", example)
	}
	result := c.mustTool("build_part", batch)
	summary := result["summary"].(map[string]any)
	want := (100*80-(4-math.Pi)*64)*12 + math.Pi*22*22*18 - 6*math.Pi*9*12
	if num(result, "executed") != 3 || num(summary, "bodyCount") != 1 || math.Abs(num(summary, "volume")-want) > want*0.005 || len(stringSlice(summary["warnings"])) != 0 {
		t.Fatalf("prompt geometry: %v", result)
	}
	failed, isErr, txt := c.callTool("build_part", map[string]any{
		"strict": true, "ops": []any{map[string]any{"type": "primitive", "kind": "box", "params": map[string]any{"width": 10, "height": 10, "depth": 10, "offset": 100}}}})
	detail, _ := failed["detail"].(map[string]any)
	bounds, _ := detail["boundsBeforeFailure"].(map[string]any)
	mx := floatSlice(bounds["max"])
	if !isErr || !strings.Contains(txt, "bodyCount increased") || len(mx) != 3 || math.Abs(mx[1]-30) > 0.01 {
		t.Fatalf("expected original bounds on strict rejection: %s", txt)
	}
	after := c.mustTool("inspect", map[string]any{"what": "summary"})
	if num(after, "revision") != num(summary, "revision") {
		t.Fatalf("revision changed: %v", after)
	}

	partial := c.mustTool("build_part", map[string]any{"strict": true, "rollbackOnError": false, "strcit": true, "ops": []any{
		map[string]any{"type": "primitive", "params": map[string]any{"kind": "box", "width": 10, "height": 10, "depth": 10, "offset": 100}},
		map[string]any{"type": "primitive", "params": map[string]any{"kind": "cylinder", "attach": "top", "radius": 8, "depth": 5}},
	}})
	ps := partial["summary"].(map[string]any)
	if num(partial, "executed") != 1 || !containsSubstr(stringSlice(ps["warnings"]), "strcit") || num(ps, "bodyCount") != 1 || math.Abs(num(ps, "deltaVolume")-math.Pi*64*5) > 15 {
		t.Fatalf("partial strict: %v", partial)
	}
}

func TestMCPNestedAliasComposition(t *testing.T) {
	hole, rep, err := decodeFeatureArgs(json.RawMessage(`{"kind":"hole","params":{"bolt_circle":{"pcd":32,"n":6,"start_angle":15,"coutn":5}}}`))
	if err != nil || hole.BoltCircle == nil || hole.BoltCircle.Diameter != 32 || hole.BoltCircle.Count != 6 || hole.BoltCircle.StartAngleDeg != 15 || !containsSubstr(rep.Warnings, "boltCircle.unknown field") {
		t.Fatalf("nested alias: %+v %v %v", hole.BoltCircle, rep, err)
	}
	sk, rep, err := decodeSketchArgs(json.RawMessage(`{"action":"add_entities","entities":[{"kind":"circle","pos":[4,5],"r":2,"raduis":3,"construction":true},{"kind":"line","pts":[{"x":0,"y":0},{"x":2,"y":2}]}]}`))
	if err != nil || len(sk.Entities) != 2 || !bytes.Contains(sk.Entities[0], []byte(`"radius":2`)) || !bytes.Contains(sk.Entities[1], []byte(`"pts"`)) || len(rep.Warnings) != 1 || !containsSubstr(rep.Warnings, "entities[0].unknown field") {
		t.Fatalf("sketch aliases: %s %v %v", sk.Entities, rep, err)
	}
	if _, err := expandRectGridPoints(&mcpRectGridSpec{NX: math.MaxInt, NY: 2, DX: 2, DY: 2}); err == nil {
		t.Fatal("overflowing grid accepted")
	}
}

func TestMCPGuardAgainstStaleRepair(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	srv, stop := startMCPServer(newSolid())
	defer stop()
	c := newMCPTestClient(t, srv.Addr())
	base := c.mustTool("create_primitive", map[string]any{"kind": "box", "size": 20})
	rev := num(base, "revision")
	id := str(base, "docId")
	boss := c.mustTool("create_primitive", map[string]any{"kind": "cylinder", "attach": "top", "radius": 4, "depth": 5, "ifRevision": rev, "docId": id})
	for _, tool := range []string{"workspace", "create_primitive", "create_feature", "build_part"} {
		for _, guard := range []map[string]any{{"ifRevision": rev}, {"docId": "different"}} {
			guard["action"] = "undo"
			guard["ops"] = []any{map[string]any{"type": "primitive", "kind": "box", "size": 10}}
			_, bad, msg := c.callTool(tool, guard)
			if !bad || !strings.Contains(msg, "revision_conflict") {
				t.Fatalf("%s stale request: %s", tool, msg)
			}
		}
	}
	undone := c.mustTool("workspace", map[string]any{"action": "undo", "docId": id, "ifRevision": boss["revision"]})
	if num(undone, "volume") != num(base, "volume") || num(undone, "revision") <= num(boss, "revision") {
		t.Fatalf("undo: %v", undone)
	}
}

func TestMCPExtrudeSelectedContours(t *testing.T) {
	type obj = map[string]any
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())
	result := c.mustTool("build_part", obj{"newPart": true, "ops": []obj{
		{"type": "primitive", "params": obj{"kind": "box", "plane": "top", "width": 40, "height": 40, "depth": 5}},
		{"type": "feature", "params": obj{"kind": "extrude", "op": "cut", "plane": "top", "depth": 7, "offset": -1,
			"profile": obj{"kind": "circle", "radius": 10}, "holes": []obj{{"kind": "circle", "radius": 4}}, "contourIds": []string{"inner"}}},
	}})
	vol := num(result["summary"].(obj), "volume")
	if math.Abs(vol-(8000-80*math.Pi)) > 4 {
		t.Fatalf("inner cut volume %v", vol)
	}
	data := c.mustTool("inspect", obj{"what": "sketches"})
	raw, _ := json.Marshal(data)
	if !bytes.Contains(raw, []byte(`"contours"`)) || bytes.Contains(raw, []byte(`"outer"`)) {
		t.Fatalf("invalid contour summary %s", raw)
	}

	features := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
	id := str(features[1].(obj), "id")
	input, err := svc.GetFeature(id)
	if err != nil || len(input.ContourIDs) != 1 {
		t.Fatal("lost inner selection", err)
	}
	var ring string
	for _, row := range data["sketches"].([]any) {
		sk := row.(obj)
		if str(sk, "id") != input.SketchID {
			continue
		}
		for _, cell := range sk["contours"].([]any) {
			if num(cell.(obj), "depth") == 0 {
				ring = str(cell.(obj), "id")
			}
		}
	}
	beforePreview := svc.State().Volume
	input.EditID = id
	input.ContourIDs = []string{ring}
	preview, err := svc.PreviewFeature(input)
	if err != nil || preview.Error != "" || len(preview.Bodies) == 0 {
		t.Fatal("ring preview failed", err, preview.Error)
	}
	if got := num(c.mustTool("inspect", obj{"what": "summary"}), "volume"); math.Abs(got-vol) > 0.1 {
		t.Fatal("preview mutated part")
	}
	updated, err := svc.UpdateFeature(id, input)
	if err != nil || math.Abs(updated.Volume-(8000-420*math.Pi)) > 5 {
		t.Fatalf("ring cut volume %v: %v", updated.Volume, err)
	}
	// Check each API against its own baseline. Snapshot.Volume describes
	// the preview mesh, while MCP reports verified OCCT volume when available.
	undo := svc.Undo()
	if math.Abs(undo.Volume-beforePreview) > 1e-7 || math.Abs(undo.reportedVolume()-vol) > 1e-4 {
		t.Fatal("contour undo mismatch", undo.Volume, undo.reportedVolume(), beforePreview, vol)
	}
	redo := svc.Redo()
	if math.Abs(redo.Volume-updated.Volume) > 1e-7 || math.Abs(redo.reportedVolume()-updated.reportedVolume()) > 1e-7 {
		t.Fatal("contour redo mismatch", redo.Volume, updated.Volume)
	}
}

func TestMCPCompoundLineSnap(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	client := referenceClient(t, s)
	client.mustTool("sketch", obj{"action": "begin", "plane": "Front"})
	target := obj{"kind": "line", "pts": []obj{{"x": 40, "y": -10}, {"x": 40, "y": 70}}}
	axis := obj{"kind": "horizontal", "refs": []string{"__new__"}}
	line := obj{"kind": "line", "pts": []obj{{"x": 0, "y": 0}, {"x": 40, "y": 0}}, "inferred": []obj{
		axis, {"kind": "pointOnLine", "refs": []string{"$1"}, "a": obj{"entity": "__new__", "point": 1}}, axis,
		{"kind": "fixed", "a": obj{"entity": "__new__"}},
	}}
	client.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{target, line}})
	sk := s.State().Sketch
	if len(sk.Constraints) != 3 || len(sk.RedundantIDs) != 0 || !sk.Solved {
		t.Fatalf("compound snap failed %+v", sk)
	}
	id := sk.Entities[1].ID
	for _, rel := range []obj{
		{"kind": "horizontal", "refs": []string{id}},
		{"kind": "horizontal", "a": obj{"entity": id, "point": 1}, "b": obj{"entity": id}},
		{"kind": "pointOnLine", "refs": []string{sk.Entities[0].ID}, "a": obj{"entity": id, "point": 1}},
	} {
		unchangedSketch(t, s, func() { client.mustTool("sketch", obj{"action": "add_relation", "relation": rel}) })
	}
	info := client.mustTool("inspect", obj{"what": "sketches"})["sketches"].([]any)[0].(obj)
	if len(info["inferredIds"].([]any)) != 3 {
		t.Fatal(info)
	}
}

func TestMCPNumericProjections(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if _, bad, msg := c.callTool("inspect", obj{"what": "views"}); !bad || !strings.Contains(msg, "solid") {
		t.Fatal("empty document", msg)
	}
	buildPlateInActivePart(t, s, 12)
	get := func(args obj) obj {
		t.Helper()
		data, bad, text := c.callTool("inspect", args)
		if bad {
			t.Fatal(text)
		}
		if len(text) > 3600 || strings.Contains(text, "data:image") || strings.Contains(text, "\"triangles\":") || strings.Contains(text, "\"verts\":") {
			t.Fatalf("unexpected projection payload %d: %s", len(text), text)
		}
		t.Logf("inspect(%v) %d bytes", args, len(text))
		if data["units"] != "mm" || data["docId"] != s.State().DocID || int(num(data, "revision")) != s.State().Revision {
			t.Fatal(data)
		}
		return data
	}
	unchangedSketch(t, s, func() {
		def := get(obj{"what": "views"})
		views := def["views"].([]any)
		if len(views) != 3 || views[2].(obj)["view"] != "right" || def["projectionMethod"] != "thirdAngle" {
			t.Fatal(def)
		}
		front := views[0].(obj)
		if front["view"] != "front" || num(front, "circleCount") != 1 || num(front["circles"].([]any)[0].(obj), "diameter") != 20 {
			t.Fatalf("rim missing %+v", front)
		}
		if top := views[1].(obj); top["view"] != "top" || top["modelMin"].([]any)[1] != -12.0 || len(top["map"].([]any)) == 0 {
			t.Fatal(top)
		}
		q := obj{"what": "views", "view": "front", "params": obj{"mapWidth": 0, "probes": [][]float64{{0, 0}, {24, 15}}}}
		one := get(q)["views"].([]any)[0].(obj)
		probes := one["probes"].([]any)
		if one["map"] != nil || len(probes[0].(obj)["materialDepth"].([]any)) != 0 || num(probes[1].(obj), "totalThickness") != 12 {
			t.Fatal(one)
		}
		section := get(obj{"what": "section_view", "at": []float64{0, 15}})["views"].([]any)[0].(obj)
		if num(section, "offset") != 6 || num(section, "loopCount") != 2 || math.Abs(num(section, "sectionArea")-(80*60-100*math.Pi)) > 1 ||
			section["loops"].([]any)[1].(obj)["hole"] != true || len(section["rows"].([]any)[0].(obj)["materialU"].([]any)) != 2 {
			t.Fatal(section)
		}
		empty := get(obj{"what": "section_view", "normal": []int{0, 0, 2}, "origin": []int{90, 30, 14}})["views"].([]any)[0].(obj)
		if empty["empty"] != true || empty["offset"] != 14.0 {
			t.Fatal(empty)
		}
		limited := get(obj{"what": "section", "view": "front", "limit": 1, "bodyIndex": 0})["views"].([]any)[0].(obj)
		if limited["truncated"] != true || len(limited["loops"].([]any)) != 1 || limited["loopCount"] != 2.0 || limited["sectionArea"] != section["sectionArea"] {
			t.Fatal(limited)
		}
		for _, badArgs := range []obj{
			{"what": "section_view", "view": "multi"}, {"what": "views", "view": "multi", "normal": []int{0, 1, 0}},
			{"what": "views", "bodyIndex": 4}, {"what": "views", "view": "iso"}, {"what": "views", "at": []float64{1}},
			{"what": "section_view", "normal": []int{0, 0, 0}}, {"what": "section_view", "view": "top", "normal": []int{1, 0, 0}},
			{"what": "section_view", "offset": 0, "origin": []int{1, 0, 0}}, {"what": "views", "mapWidth": 10000}, {"what": "views", "ifRevision": 0},
		} {
			if _, bad, msg := c.callTool("inspect", badArgs); !bad || msg == "" {
				t.Fatal(badArgs, msg)
			}
		}
		for _, kind := range []string{"views", "section_view"} {
			sch := c.mustTool("inspect", obj{"what": "schema", "kind": kind})
			var ex obj
			if err := json.Unmarshal([]byte(str(sch, "example")), &ex); err != nil {
				t.Fatal(err)
			}
			get(ex)
		}
		s.SetGBViews(true)
		gb := get(obj{"what": "views"})
		side := gb["views"].([]any)[2].(obj)
		if side["view"] != "left" || gb["projectionMethod"] != "firstAngle" || side["modelMax"].([]any)[0] != 12.0 {
			t.Fatal(gb)
		}
		if got := get(obj{"what": "views", "view": "right"})["views"].([]any)[0].(obj)["view"]; got != "right" {
			t.Fatal(got)
		}
		if c.mustTool("inspect", obj{"what": "state"})["sideView"] != "left" {
			t.Fatal("missing side preference")
		}
	})
}

func TestMCPProjectionAssemblyAndSavedDirection(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	s.SetGBViews(true)
	box := c.mustTool("create_primitive", obj{"kind": "box", "plane": "left", "width": 20, "height": 30, "depth": 10, "center": []int{15, 20}})
	bounds := box["bounds"].(obj)
	if bounds["min"].([]any)[0] != -10.0 || bounds["max"].([]any)[2] != 25.0 {
		t.Fatal(box)
	}
	c.mustTool("assembly", obj{"action": "create_from_parts", "partDocIds": []string{str(box, "docId")}})
	c.mustTool("assembly", obj{"action": "insert", "presetKind": "shaft", "pos": []float64{100, 0, 0}})
	all := c.mustTool("inspect", obj{"what": "views", "view": "side"})
	if all["docType"] != "assembly" || num(all, "bodyCount") < 2 || all["componentByBody"] == nil {
		t.Fatal(all)
	}
	pick := c.mustTool("inspect", obj{"what": "pick", "view": "side", "bodyIndex": 0, "probes": [][]float64{{14, 21}}})
	hit := pick["views"].([]any)[0].(obj)["probes"].([]any)[0].(obj)["hit"].(obj)
	if hit["componentId"] == nil || hit["faceTopoId"] == nil || hit["primitiveParams"] != nil || hit["point"].([]any)[0] != -10.0 {
		t.Fatal("assembly hit", hit)
	}
	first := c.mustTool("inspect", obj{"what": "section_view", "view": "side", "bodyIndex": 0})
	if v := first["views"].([]any)[0].(obj); v["view"] != "left" || v["sectionArea"] != 600.0 {
		t.Fatal(v)
	}
	c.mustTool("drawing", obj{"action": "create_from_doc", "sourceDocId": str(box, "docId"), "includeIso": false})
	if sk := s.State().Drawing; sk.ProjectionMethod != "firstAngle" || sk.Views[2].View.Orientation != "left" {
		t.Fatal("missing GB projection")
	}
	c.mustTool("drawing", obj{"action": "create_from_doc", "sourceDocId": str(box, "docId"), "projectionMethod": "third"})
	if sk := s.State().Drawing; sk.ProjectionMethod != "thirdAngle" || sk.Views[2].View.Orientation != "right" {
		t.Fatal("lost explicit projection")
	}
}

func TestMCPShapeAnchorsAndSketchBatch(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "left"})
	point := obj{"kind": "point", "pts": []cad.Vec2{cad.V2(18, 18)}}
	rect := obj{"kind": "rect", "pts": []cad.Vec2{{}, cad.V2(18, 18)}, "square": true,
		"anchors": []obj{{"point": 0, "kind": "fixed"}, {"point": 1, "kind": "coincident", "targetEntity": "$1"}}}
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{point, rect}})
	sk := s.State().Sketch
	if sk.SupportRef.ID != "Left" || len(sk.Entities) != 5 || len(sk.Constraints) != 11 || !sk.Solved || len(sk.RedundantIDs) > 0 {
		t.Fatalf("%+v", sk)
	}
	if len(s.Undo().Sketch.Entities) != 0 {
		t.Fatal("shape undo split")
	}
	c.mustTool("sketch", obj{"action": "cancel"})
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	ops := []obj{step(obj{"action": "begin", "plane": "left"}), step(obj{"action": "add_entities", "entities": []obj{rect}}),
		step(obj{"action": "finish"}), {"type": "feature", "params": obj{"kind": "extrude", "depth": 7, "sketchId": "$last"}}}
	unchangedSketch(t, s, func() {
		if _, bad, _ := c.callTool("build_part", obj{"ops": ops}); !bad {
			t.Fatal("accepted dangling anchor")
		}
	})
	rect["anchors"] = []obj{{"kind": "fixed", "point": 0}}
	c.mustTool("build_part", obj{"ops": ops, "strict": true})
	if got := num(c.mustTool("inspect", obj{"what": "summary"}), "volume"); math.Abs(got-18*18*7) > 1e-6 {
		t.Fatal(got)
	}
}

func TestMCPSketchMovePreviewAndBatch(t *testing.T) {
	type obj = map[string]any
	s, in, _ := moveFixture(t)
	c := referenceClient(t, s)
	params := obj{"entityId": "$1", "pointIndex": 1, "point": []int{30, 24}, "preview": true}
	args := obj{"action": "move", "params": params, "docId": in.DocID, "ifRevision": in.Revision}
	var preview obj
	unchangedSketch(t, s, func() {
		preview = c.mustTool("sketch", args)
		if _, missed := preview["targetErrorMm"]; missed || preview["preview"] != true || !reflect.DeepEqual(preview["solvedPoint"], []any{30.0, 24.0}) {
			t.Fatal(preview)
		}
	})
	params["preview"] = false
	done := c.mustTool("sketch", args)
	if _, missed := done["targetErrorMm"]; missed || done["preview"] != false || done["revision"] == preview["revision"] || !reflect.DeepEqual(done["pts"], preview["pts"]) {
		t.Fatal(done)
	}
	unchangedSketch(t, s, func() {
		if _, bad, _ := c.callTool("sketch", args); !bad {
			t.Fatal("accepted stale move")
		}
		delete(args, "ifRevision")
		params["delta"] = []int{2, 5}
		if _, bad, _ := c.callTool("sketch", args); !bad {
			t.Fatal("accepted ambiguous move")
		}
	})
	c.mustTool("sketch", obj{"action": "cancel"})
	step := func(a string, p obj) obj { p["action"] = a; return obj{"type": "sketch", "params": p} }
	ops := []obj{
		step("begin", obj{"plane": "front"}),
		step("add_entities", obj{"entities": []obj{{"kind": "circle", "pts": []cad.Vec2{cad.V2(1, 2)}, "radius": 3}}}),
		step("move", obj{"entityId": "$last", "delta": []int{5, 6}}),
		step("move", obj{"entityId": "$1", "radius": 10}),
		step("finish", obj{}),
		{"type": "feature", "params": obj{"kind": "extrude", "depth": 5, "sketchId": "$last"}},
	}
	c.mustTool("build_part", obj{"ops": ops, "strict": true})
	result := s.State()
	circle := result.Sketches[0].Entities[0]
	if math.Abs(circle.Radius-10) > 1e-6 || circle.Pts[0].Dist(cad.V2(6, 8)) > 1e-6 || len(result.Bodies) != 1 {
		t.Fatalf("wrong move %+v", circle)
	}
}

func TestMCPSketchMoveAcrossFixedPivot(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{{
		"kind": "line", "pts": []cad.Vec2{{}, cad.V2(10, 0)}, "dimensions": []string{"length"},
		"anchors": []obj{{"kind": "coincident", "point": 0}},
	}}})
	before := s.State()
	args := obj{"action": "move", "entityId": "$1", "pointIndex": 1, "point": []int{-7, 0}, "ifRevision": before.Revision}
	check := func(preview bool) {
		t.Helper()
		args["preview"] = preview
		got := c.mustTool("sketch", args)
		if got["preview"] != preview || !reflect.DeepEqual(got["solvedPoint"], []any{-10., 0.}) || got["targetErrorMm"] != 3.0 {
			t.Fatal(got)
		}
	}
	unchangedSketch(t, s, func() { check(true) })
	check(false)
	sk := s.State().Sketch
	if !sk.Solved || sk.Dof != 1 || sk.Entities[0].Pts[0].Len() > 1e-7 || sk.Entities[0].Pts[1].Dist(cad.V2(-10, 0)) > 1e-7 {
		t.Fatalf("unexpected pivot move: %+v", sk)
	}
	undone := s.Undo().Sketch
	// Undo round-trips through JSON, which omits empty constraint refs.
	want, _ := json.Marshal(before.Sketch.Constraints)
	got, _ := json.Marshal(undone.Constraints)
	if !reflect.DeepEqual(undone.Entities, before.Sketch.Entities) || !bytes.Equal(got, want) {
		t.Fatalf("undo did not restore the dimensioned line: %+v, %s (want %s)", undone.Entities, got, want)
	}
}

func TestMCPBuildPartDryRunWithInspection(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	s.SetGBViews(true)
	events := 0
	s.setChangeObserver(func(Snapshot) { events++ })
	before := s.State()
	numDocs := s.ws.nextDocNum
	var guard, summary obj
	opts := obj{"ops": []obj{{"type": "primitive", "params": obj{"kind": "box", "width": 40, "height": 30, "depth": 8}}}, "strict": true, "dryRun": true}
	unchangedSketch(t, s, func() {
		for _, newPart := range []bool{true, false} {
			opts["newPart"] = newPart
			opts["inspect"] = obj{"what": "views", "mapWidth": 0}
			trial := c.mustTool("build_part", opts)
			guard = trial["commitGuard"].(obj)
			summary = trial["summary"].(obj)
			inspect := trial["inspection"].(obj)
			views := inspect["views"].([]any)
			if len(views) != 3 || views[2].(obj)["view"] != "left" || inspect["revision"] != nil || inspect["docId"] != nil || inspect["nextInspect"] != nil {
				t.Fatal("trial view leaked transient ids", inspect)
			}
			if trial["committed"] != false || trial["dryRun"] != true || trial["createdIds"] != nil || !trial["check"].(obj)["valid"].(bool) || guard["docId"] != before.DocID || int(num(guard, "ifRevision")) != before.Revision || math.Abs(num(summary, "volume")-9600) > 1e-4 {
				t.Fatalf("dry run %+v", trial)
			}
			opts["inspect"] = obj{"what": "section_view", "view": "top", "mapWidth": 0}
			cut := c.mustTool("build_part", opts)["inspection"].(obj)["views"].([]any)[0].(obj)
			if math.Abs(num(cut, "sectionArea")-1200) > 1e-4 {
				t.Fatal(cut)
			}
		}
		for _, a := range []obj{
			{"action": "finish", "preview": true},
			{"action": "add_entities", "params": obj{"preview": true}},
		} {
			if r := c.rpc("tools/call", obj{"name": "sketch", "arguments": a}); r.Error == nil || !strings.Contains(r.Error.Message, "preview") {
				t.Fatalf("unrecognized preview must be rejected: %+v", r)
			}
		}
		for _, a := range []obj{
			{"ops": opts["ops"], "inspect": obj{"what": "views"}},
			{"ops": opts["ops"], "dryRun": true, "inspect": obj{"what": "snapshot"}},
			{"ops": opts["ops"], "dryRun": true, "inspect": obj{"what": "views", "mapWidth": 200}},
			{"ops": opts["ops"], "dryRun": true, "inspect": obj{"what": "views", "direction": []int{1, 0, 0}}},
		} {
			if r := c.rpc("tools/call", obj{"name": "build_part", "arguments": a}); r.Error == nil {
				t.Fatalf("bad inspect payload accepted: %+v", r)
			}
		}
		if _, bad, _ := c.callTool("build_part", obj{"dryRun": true, "newPart": true, "ops": []obj{{"type": "bad"}}}); !bad {
			t.Fatal("invalid trial succeeded")
		}
		partial := c.mustTool("build_part", obj{
			"newPart": true, "dryRun": true, "rollbackOnError": false,
			"ops": []obj{{"type": "primitive", "params": obj{"kind": "box", "width": 8, "height": 8, "depth": 2}}, {"type": "primitive", "params": obj{"kind": "invalid"}}},
		})
		if partial["commitGuard"] != nil || partial["ok"] != false || int(num(partial, "executed")) != 1 || partial["errors"] == nil {
			t.Fatal("partial trial must report the failed op and avoid recommending a commit", partial)
		}
		if events != 0 || s.State().DocID != before.DocID || s.ws.nextDocNum != numDocs || len(s.ws.tabs) != 1 {
			t.Fatal("preview modified live documents, ids or observers")
		}
	})
	delete(opts, "dryRun")
	delete(opts, "inspect")
	for k, v := range guard {
		opts[k] = v
	}
	committed := c.mustTool("build_part", opts)
	if events != 1 || num(committed["summary"].(obj), "volume") != num(summary, "volume") || committed["inspection"] != nil {
		t.Fatal("trial vs commit", committed)
	}
	if _, bad, msg := c.callTool("build_part", opts); !bad || !strings.Contains(msg, "revision_conflict") {
		t.Fatal("stale commit guard accepted", msg)
	}
	// A dry run on an existing solid must account for the existing volume, and must not clear redo history.
	cut := obj{"type": "primitive", "params": obj{"kind": "cylinder", "op": "cut", "attach": "top", "radius": 4, "depth": 20}}
	unchangedSketch(t, s, func() {
		trial := c.mustTool("build_part", obj{"preview": true, "strict": true, "ops": []obj{cut}, "inspect": obj{"what": "views", "view": "top", "probes": [][]int{{0, 0}}, "mapWidth": 0}})
		result := trial["summary"].(obj)
		if num(result, "deltaVolume") >= 0 || num(result, "volume") >= 9600 || events != 1 {
			t.Fatal(trial)
		}
	})
}

func TestMCPBuildPartDryRunSketchAndMidpoint(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	entry := obj{"kind": "midpointline", "mode": "horizontal", "pts": []cad.Vec2{{}, cad.V2(20, 0)}, "anchors": []obj{{"kind": "fixed", "point": 0}}}
	args := obj{"action": "add_entities", "entities": []obj{entry}}
	unchangedSketch(t, s, func() {
		r := c.mustTool("build_part", obj{"dryRun": true, "ops": []obj{{"type": "sketch", "params": args}}})
		sk := r["sketch"].(obj)
		if num(sk, "entities") != 2 || sk["solved"] != true || num(sk, "dof") != 1 || sk["extrudable"] != false {
			t.Fatal(sk)
		}
		if _, bad, _ := c.callTool("build_part", obj{"ops": []obj{{"type": "sketch", "params": args}, {"type": "sketch", "action": "finish", "preview": true}}}); !bad {
			t.Fatal("batch committed unsupported sketch preview")
		}
	})
	c.mustTool("sketch", args)
	sk := s.State().Sketch
	if sk.Dof != 1 || len(sk.Entities) != 2 || sk.Entities[0].Pts[0] != cad.V2(-20, 0) {
		t.Fatalf("midpoint line %+v", sk)
	}
}

func TestMCPArcCenterToChordMidpoint(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	a, b, center, mid := cad.V2(-30, 20), cad.V2(30, 20), cad.V2(0, 14), cad.V2(0, 20)
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "line", "pts": []cad.Vec2{a, b}},
		{"kind": "arc", "pts": []cad.Vec2{center, a, b}, "anchors": []obj{
			{"kind": "coincident", "point": 1, "targetEntity": "$1", "targetPoint": 0},
			{"kind": "coincident", "point": 2, "targetEntity": "$1", "targetPoint": 1},
		}},
	}})
	move := obj{"action": "move", "entityId": "$2", "point": []int{0, 20}, "preview": true, "contacts": []obj{{"kind": "midpoint", "targetEntity": "$1"}}}
	lineID := s.State().Sketch.Entities[0].ID
	checkMove := func() {
		r := c.mustTool("sketch", move)
		if r["midpointEntity"] != lineID || !reflect.DeepEqual(r["solvedPoint"], []any{0., 20.}) {
			t.Fatalf("midpoint result: %v", r)
		}
	}
	unchangedSketch(t, s, checkMove)
	delete(move, "preview")
	checkMove()
	sk := s.State().Sketch
	if sk.Entities[1].Pts[0].Dist(mid) > 1e-6 || sk.Entities[0].Pts[0].Dist(a) > 1e-6 || sk.Entities[0].Pts[1].Dist(b) > 1e-6 ||
		len(sk.Constraints) != 3 || sk.Constraints[2].Kind != cad.Midpoint || len(sk.PartialIDs)+len(sk.RedundantIDs) != 0 {
		t.Fatalf("chord snap %+v %+v", sk.Entities[0], sk.Entities[1])
	}
	if s.Undo().Sketch.Entities[1].Pts[0].Dist(center) > 1e-6 {
		t.Fatal("undo lost center")
	}
}

func TestMCPSketchMoveContacts(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "line", "pts": []cad.Vec2{cad.V2(20, 130), cad.V2(230, 130)}},
		{"kind": "circle", "pts": []cad.Vec2{cad.V2(100, 100)}, "radius": 50},
		{"kind": "point", "pts": []cad.Vec2{cad.V2(260, 185)}},
		{"kind": "arc", "cw": true, "pts": []cad.Vec2{{}, cad.V2(100, 0), cad.V2(0, 100)}},
	}})
	before := s.State()
	enter := obj{"action": "move", "entityId": "$3", "point": []int{140, 130}, "preview": true, "contacts": []obj{
		{"kind": "pointOnLine", "targetEntity": "$1"}, {"kind": "pointOnCircle", "targetEntity": "$2"},
	}}
	unchangedSketch(t, s, func() {
		r := c.mustTool("sketch", enter)
		if !reflect.DeepEqual(r["solvedPoint"], []any{140., 130.}) {
			t.Fatal(r)
		}
	})
	delete(enter, "preview")
	c.mustTool("sketch", enter)
	sk := s.State().Sketch
	if !reflect.DeepEqual(sk.Entities[:2], before.Sketch.Entities[:2]) || len(sk.Constraints) != 2 ||
		sk.Constraints[0].ID == sk.Constraints[1].ID || sk.Entities[2].Pts[0].Dist(cad.V2(140, 130)) > 1e-6 {
		t.Fatalf("intersection did not attach atomically: %+v", sk)
	}
	if !reflect.DeepEqual(s.Undo().Sketch.Entities, before.Sketch.Entities) {
		t.Fatal("undo left geometry")
	}
	unchangedSketch(t, s, func() {
		enter["point"] = []int{130, 130}
		if _, bad, _ := c.callTool("sketch", enter); !bad {
			t.Fatal("second target off curve")
		}
	})
	mid := -math.Sqrt(5000)
	enter["point"] = []float64{mid, mid}
	enter["contacts"] = []obj{{"kind": "midpoint", "targetEntity": "$4"}}
	c.mustTool("sketch", enter)
	sk = s.State().Sketch
	if len(sk.Constraints) != 1 || sk.Constraints[0].Kind != cad.Midpoint || sk.Entities[2].Pts[0].Dist(cad.V2(mid, mid)) > 1e-6 {
		t.Fatal("arc midpoint not preserved", sk)
	}
}

func TestMCPPickVisibleFaceAndReplayParams(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	buildPlateInActivePart(t, s, 12)
	pick := func(view string, points [][]float64) []any {
		t.Helper()
		data := c.mustTool("inspect", obj{"what": "pick", "view": view, "params": obj{"probes": points}})
		v := data["views"].([]any)[0].(obj)
		if v["map"] != nil || data["nextInspect"] != nil {
			t.Fatal(data)
		}
		return v["probes"].([]any)
	}
	var params obj
	unchangedSketch(t, s, func() {
		front := pick("front", [][]float64{{0, 0}, {150, 120}, {15, 5}, {40, 7}})
		if front[0].(obj)["hit"] != nil || front[1].(obj)["hit"] != nil {
			t.Fatal("through hole or outside picked a face", front)
		}
		hit := front[2].(obj)["hit"].(obj)
		if hit["planar"] != true || hit["faceTopoId"] == nil || hit["point"].([]any)[2] != 12.0 || hit["primitiveParams"] == nil {
			t.Fatal(hit)
		}
		if edge := front[3].(obj)["hit"].(obj); edge["warning"] == nil || edge["primitiveParams"] != nil {
			t.Fatal("unsafe boundary suggestion", edge)
		}
		back := pick("back", [][]float64{{-15, 5}})[0].(obj)["hit"].(obj)
		if back["point"].([]any)[2] != 0.0 || back["faceTopoId"] == hit["faceTopoId"] {
			t.Fatal(back)
		}
		stack := c.mustTool("inspect", obj{"what": "pick", "view": "front", "params": obj{"probes": [][]float64{{15, 5}, {0, 0}}, "layers": 2}})
		probes := stack["views"].([]any)[0].(obj)["probes"].([]any)
		solid, hole := probes[0].(obj), probes[1].(obj)
		hidden := solid["behind"].([]any)
		if len(hidden) != 1 || hidden[0].(obj)["faceTopoId"] != back["faceTopoId"] ||
			hidden[0].(obj)["depth"] != 0.0 || solid["hit"].(obj)["depth"] != 12.0 ||
			solid["moreHits"] != nil || len(hole["behind"].([]any)) != 0 || hole["hit"] != nil || front[2].(obj)["behind"] != nil {
			t.Fatal("wrong layered pick", probes)
		}
		params = hidden[0].(obj)["primitiveParams"].(obj)
		for _, bad := range []obj{
			{"what": "views", "layers": 2},
			{"what": "pick", "layers": 9, "probes": [][]int{{0, 0}}},
			{"what": "pick", "layers": 0, "probes": [][]int{{0, 0}}},
			{"what": "pick", "layers": 8, "probes": [][]int{{0, 0}, {1, 0}, {2, 0}, {3, 0}, {4, 0}}},
			{"what": "pick"}, {"what": "pick", "probes": [][]float64{{1}}}, {"what": "pick", "view": "multi", "probes": [][]float64{{1, 2}}}} {
			if _, failure, _ := c.callTool("inspect", bad); !failure {
				t.Fatal(bad)
			}
		}
	})
	params["kind"], params["radius"], params["depth"], params["strict"] = "cylinder", 2, 4, true
	c.mustTool("create_primitive", params)
	after := pick("front", [][]float64{{15, 5}, {-15, 5}})
	if num(after[0].(obj), "totalThickness") != 16 || num(after[1].(obj), "totalThickness") != 12 {
		t.Fatal("wrong side or local center", after, params)
	}
	if _, failure, msg := c.callTool("create_primitive", params); !failure || !strings.Contains(msg, "revision_conflict") {
		t.Fatal("stale picked face accepted", msg)
	}
}

func TestMCPGuardedListPages(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	sketchID, _ := buildPlateInActivePart(t, s, 12)
	var pending obj
	unchangedSketch(t, s, func() {
		for _, kind := range []string{"sketches", "faces", "edges"} {
			args := obj{"what": kind, "limit": 2, "start": 0}
			if kind == "sketches" {
				args["sketchId"] = sketchID
			} else {
				args["bodyIndex"] = 0
			}
			full := c.mustTool("inspect", obj{"what": kind, "limit": 50})[kind].([]any)
			key := "topoId"
			if kind == "sketches" {
				full = full[0].(obj)["entities"].([]any)
				key = "id"
			}
			total, constraints := 0, 0
			for i := 0; i < 100; i++ {
				res := c.mustTool("inspect", args)
				rows := res[kind].([]any)
				if kind == "sketches" {
					detail := rows[0].(obj)
					rows = detail["entities"].([]any)
					rels := detail["constraints"].([]any)
					if len(rels) > 2 {
						t.Fatal(detail)
					}
					constraints += len(rels)
				}
				if len(rows) > 2 || res["start"] != float64(2*i) {
					t.Fatal("page too long", res)
				}
				for _, row := range rows {
					if total >= len(full) || row.(obj)[key] != full[total].(obj)[key] {
						t.Fatal("order changed", row, full)
					}
					total++
				}
				if res["truncated"] != true {
					break
				}
				args = res["nextInspect"].([]any)[0].(obj)
				if args["ifRevision"] != res["revision"] || args["docId"] != res["docId"] {
					t.Fatal("unguarded page", args)
				}
				pending = args
			}
			if total != len(full) || (kind == "sketches" && constraints != len(s.ws.activeTab().partDoc.Sketch(sketchID).Constraints)) {
				t.Fatal("missing rows", total, constraints, full)
			}
		}
		for _, args := range []obj{{"what": "features", "start": -1}, {"what": "sketches", "start": 0, "limit": 25}, {"what": "sketches", "start": 0, "sketchId": "invalid"}} {
			if _, bad, _ := c.callTool("inspect", args); !bad {
				t.Fatal("invalid page accepted", args)
			}
		}
	})
	c.mustTool("workspace", obj{"action": "new", "docKind": "part"})
	if _, bad, msg := c.callTool("inspect", pending); !bad || !strings.Contains(msg, "revision_conflict") {
		t.Fatal("stale page accepted", msg)
	}
}

func TestMCPNumericSketchSizes(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	rect := obj{"kind": "rect", "pts": []cad.Vec2{{}, cad.V2(25, 18)}, "dimensions": []string{"width", "height"}, "anchors": []obj{{"kind": "fixed", "point": 0}}}
	args := obj{"action": "add_entities", "entities": []obj{rect}}
	unchangedSketch(t, s, func() {
		trial := c.mustTool("build_part", obj{"dryRun": true, "ops": []obj{{"type": "sketch", "params": args}}})
		if trial["sketch"].(obj)["dof"] != 0.0 {
			t.Fatal(trial)
		}
		if _, bad, _ := c.callTool("sketch", obj{"action": "add_entities", "entities": []obj{rect, {"kind": "circle", "radius": 3, "dimensions": []string{"length"}}}}); !bad {
			t.Fatal("invalid dimension accepted")
		}
	})
	c.mustTool("sketch", args)
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{{"kind": "circle", "center": []int{8, 8}, "radius": 3, "dimensions": []string{"diameter"}}}})
	sk := s.State().Sketch
	if !sk.Solved || sk.Dof != 2 {
		t.Fatal(sk)
	}
	detail := c.mustTool("inspect", obj{"what": "sketches", "start": 0, "limit": 20, "sketchId": sk.ID})["sketches"].([]any)[0].(obj)
	values := []float64{}
	for _, r := range detail["constraints"].([]any) {
		c := r.(obj)
		if c["driving"] == true {
			values = append(values, num(c, "value"))
		}
	}
	if len(values) != 3 || values[0] != 25 || values[1] != 18 || values[2] != 6 {
		t.Fatal(values)
	}
}

func TestMCPLineAngleFromSketchAxis(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "left"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{{
		"kind": "line", "pts": []cad.Vec2{{}, cad.V2(6, -6)}, "dimensions": []string{"length", "angle"},
		"anchors": []obj{{"kind": "fixed", "point": 0}},
	}}})
	sk := s.State().Sketch
	if !sk.Solved || sk.Dof != 0 {
		t.Fatal(sk)
	}
	detail := c.mustTool("inspect", obj{"what": "sketches", "start": 0, "sketchId": sk.ID})["sketches"].([]any)[0].(obj)
	for _, raw := range detail["constraints"].([]any) {
		r := raw.(obj)
		if r["kind"] == "angle" && r["dir"] == "xAxis" && math.Abs(num(r, "value")-315) < 1e-8 && r["driving"] == true {
			return
		}
	}
	t.Fatalf("orientation in local sketch basis missing: %v", detail)
}

func TestMCPSketchContinueArc(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "Left"})
	entities := []obj{
		{"kind": "line", "pts": []cad.Vec2{cad.V2(-40, 0), {}}},
		{"kind": "tangentArc", "pts": []cad.Vec2{cad.V2(20, 20)}},
		{"kind": "normalArc", "from": obj{"entity": "$1", "point": 0}, "reverse": true, "pts": []cad.Vec2{cad.V2(-50, -10)}},
	}
	args := obj{"action": "add_entities", "entities": entities}
	unchangedSketch(t, s, func() {
		dry := c.mustTool("build_part", obj{"dryRun": true, "ops": []obj{{"type": "sketch", "params": args}}})
		if num(dry["sketch"].(obj), "entities") != 3 || dry["sketch"].(obj)["solved"] != true {
			t.Fatal(dry)
		}
		for _, bad := range []obj{
			{"kind": "tangentArc", "pts": []cad.Vec2{cad.V2(30, 0)}},
			{"kind": "normalArc", "from": obj{"entity": "$1", "point": 2}, "pts": []cad.Vec2{cad.V2(30, 20)}},
			{"kind": "tangentArc", "from": obj{"entity": "$3", "point": 0}, "pts": []cad.Vec2{cad.V2(30, 20)}},
			{"kind": "normalArc", "pts": []cad.Vec2{cad.V2(0, 40)}},
		} {
			if _, failed, _ := c.callTool("sketch", obj{"action": "add_entities", "entities": []obj{entities[0], bad}}); !failed {
				t.Fatal("invalid continuation accepted", bad)
			}
		}
		for key, bad := range (obj{"sketchId": "another-sketch", "docId": "another-doc", "ifRevision": s.State().Revision + 1}) {
			if _, failed, _ := c.callTool("sketch", obj{"action": "add_entities", "entities": entities, key: bad}); !failed {
				t.Fatal("accepted stale", key)
			}
		}
	})
	state := s.State()
	args["docId"], args["ifRevision"], args["sketchId"] = state.DocID, state.Revision, state.Sketch.ID
	added := c.mustTool("sketch", args)
	if num(added, "dof") != 8 || added["solved"] != true || num(added["summary"].(obj), "revision") != float64(s.State().Revision) {
		t.Fatal(added)
	}
	sk := s.State().Sketch
	if !sk.Solved || len(sk.Entities) != 3 || sk.Dof != 8 {
		t.Fatal(sk)
	}
	a, b := sk.Entities[1], sk.Entities[2]
	if a.Pts[0].Dist(cad.V2(0, 20)) > 1e-8 || a.CW || b.Pts[0].Dist(cad.V2(-50, 0)) > 1e-8 || b.CW {
		t.Fatal(a, b)
	}
	byType := map[cad.ConstraintKind]int{}
	for _, r := range sk.Constraints {
		byType[r.Kind]++
	}
	if byType[cad.Coincident] != 2 || byType[cad.Tangent] != 1 || byType[cad.Perpendicular] != 1 {
		t.Fatal(byType)
	}
	if n := len(s.Undo().Sketch.Entities); n != 0 {
		t.Fatal(n)
	}
}

func TestMCPProjectionPicksEachPatternInstance(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	box := c.mustTool("create_primitive", obj{"kind": "box", "plane": "front", "width": 20, "height": 10, "depth": 8})
	c.mustTool("assembly", obj{"action": "create_from_parts", "partDocIds": []string{str(box, "docId")}})
	owner := s.State().Assembly.Components[0].ID
	c.mustTool("assembly", obj{"action": "pattern", "pattern": cad.ComponentPattern{
		Kind: "linear", SourceIDs: []string{owner}, Count1: 3, Dir1: cad.V3(1, 0, 0), Spacing1: 40,
	}})
	parts := s.State().Assembly.Components
	if len(parts) != 3 || parts[2].GeometryOf != owner {
		t.Fatal("expected shared display geometry")
	}
	view := c.mustTool("inspect", obj{"what": "pick", "view": "front", "probes": [][]int{{2, 1}, {42, 1}, {82, 1}}})
	probes := view["views"].([]any)[0].(obj)["probes"].([]any)
	for i, probe := range probes {
		hit, ok := probe.(obj)["hit"].(obj)
		if !ok || hit["componentId"] != parts[i].ID || hit["faceTopoId"] == nil || hit["primitiveParams"] != nil {
			t.Fatal("wrong instance", i, hit)
		}
	}
}

func TestMCPProjectionOverlappingAssemblyDepths(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	box := c.mustTool("create_primitive", obj{"kind": "box", "plane": "front", "width": 24, "height": 12, "depth": 8})
	c.mustTool("assembly", obj{"action": "create_from_parts", "partDocIds": []string{str(box, "docId")}})
	owner := s.State().Assembly.Components[0].ID
	c.mustTool("assembly", obj{"action": "pattern", "pattern": cad.ComponentPattern{
		Kind: "linear", SourceIDs: []string{owner}, Count1: 3, Dir1: cad.V3(0, 0, 1), Spacing1: 20,
	}})
	parts := s.State().Assembly.Components
	world := c.mustTool("inspect", obj{"what": "ray", "origin": []int{3, 1, 24}, "direction": []int{0, 0, 7}, "layers": 2, "limit": 1})
	h := world["hit"].(obj)
	rear := world["behind"].([]any)[0].(obj)
	if h["componentId"] != parts[1].ID || h["distance"] != 4.0 || h["primitiveParams"] != nil ||
		rear["componentId"] != parts[2].ID || rear["distance"] != 16.0 || world["moreHits"] != true ||
		world["totalThickness"] != 12.0 || world["truncated"] != true || world["intervalCount"] != 2.0 {
		t.Fatal("ray from inside a pattern", world)
	}

	probe := func(layers int) obj {
		reply := c.mustTool("inspect", obj{"what": "pick", "view": "front", "probes": [][]int{{3, 1}}, "layers": layers})
		return reply["views"].([]any)[0].(obj)["probes"].([]any)[0].(obj)
	}
	small := probe(3)
	if len(small["behind"].([]any)) != 2 || small["moreHits"] != true {
		t.Fatal("limit and retry", small)
	}
	all := probe(8)
	stack := append([]any{all["hit"]}, all["behind"].([]any)...)
	if len(stack) != 6 || all["moreHits"] != nil || num(all, "totalThickness") != 24 {
		t.Fatal("crossing count", all)
	}
	for i, z := range []float64{48, 40, 28, 20, 8, 0} {
		hit := stack[i].(obj)
		if hit["componentId"] != parts[2-i/2].ID || hit["depth"] != z || hit["primitiveParams"] != nil {
			t.Fatal(i, hit)
		}
	}
}

// Shared with TestPackagedDesktopSmoke. Every response must be exactly one
// JSON line, even when a tool returns instructions or payloads in Chinese.
const headlessScript = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"openSolid测试","version":"1.0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_primitive","arguments":{"kind":"box","plane":"front","width":20,"height":24,"depth":8}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"inspect","arguments":{"what":"views","mapWidth":0}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"inspect","arguments":{"what":"pick","view":"front","probes":[[2,1]],"layers":2}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"inspect","arguments":{"what":"runtime"}}}
`

func assertHeadlessResponses(t *testing.T, raw []byte, gb bool) {
	t.Helper()
	type obj = map[string]any
	lines := bytes.Split(bytes.TrimSuffix(raw, []byte("\n")), []byte("\n"))
	if len(lines) != 6 || !bytes.HasSuffix(raw, []byte("\n")) {
		t.Fatalf("unexpected stdout, %d lines: %.300s", len(lines), raw)
	}
	for i, line := range lines {
		var reply rpcResp
		if err := json.Unmarshal(line, &reply); err != nil || reply.Error != nil || reply.JSONRPC != "2.0" || string(reply.ID) != fmt.Sprint(i+1) {
			t.Fatal(i, string(line), err)
		}
		switch i + 1 {
		case 1:
			var init mcp.InitializeResult
			if err := json.Unmarshal(reply.Result, &init); err != nil || !strings.Contains(init.Instructions, "nextInspect") || init.ServerInfo.Name != "openSolid" {
				t.Fatal(string(line), err)
			}
		case 2:
			var catalog mcp.ListToolsResult
			if err := json.Unmarshal(reply.Result, &catalog); err != nil || len(catalog.Tools) != 7 || len(reply.Result) > 6500 {
				t.Fatalf("tools=%d bytes=%d err=%v", len(catalog.Tools), len(reply.Result), err)
			}
		default:
			var result mcp.ToolResult
			if err := json.Unmarshal(reply.Result, &result); err != nil || result.IsError || len(result.Content) != 1 || result.Content[0].Type != "text" {
				t.Fatal(string(line), err)
			}
			var data obj
			if err := json.Unmarshal([]byte(result.Content[0].Text), &data); err != nil {
				t.Fatal(string(line), err)
			}
			switch i + 1 {
			case 4:
				side, method := "right", "thirdAngle"
				if gb {
					side, method = "left", "firstAngle"
				}
				views := data["views"].([]any)
				if len(views) != 3 || views[2].(obj)["view"] != side || data["projectionMethod"] != method {
					t.Fatal(data)
				}
			case 5:
				probe := data["views"].([]any)[0].(obj)["probes"].([]any)[0].(obj)
				if probe["hit"].(obj)["depth"] != 8.0 || len(probe["behind"].([]any)) != 1 || probe["behind"].([]any)[0].(obj)["depth"] != 0.0 {
					t.Fatal(data)
				}
			case 6:
				if data["viewport"] != "headless" {
					t.Fatal(data)
				}
			}
		}
	}
}

func TestHeadlessMCPStdio(t *testing.T) {
	t.Setenv("OPEN_SOLID_MCP_DISABLED", "0")
	t.Setenv("OPEN_SOLID_MCP_ADDR", "invalid")
	for _, gb := range []bool{true, false} {
		args := []string{"--mcp-stdio", "--profile=text"}
		if gb {
			args = append(args, "--gb-views")
		}
		var out bytes.Buffer
		if err := runHeadlessMCP(context.Background(), args, strings.NewReader(headlessScript), &out); err != nil {
			t.Fatal(err)
		}
		assertHeadlessResponses(t, out.Bytes(), gb)
	}
	for _, args := range [][]string{nil, {"--mcp-stdio", "--profile=typo"}, {"--mcp-stdio", "extra.osd"}, {"--mcp-http", "--profile=text"}, {"--mcp-http"}} {
		if err := runHeadlessMCP(context.Background(), args, strings.NewReader(""), io.Discard); err == nil {
			t.Fatal(args)
		}
	}
	t.Setenv("OPEN_SOLID_MCP_DISABLED", "1")
	for _, mode := range []string{"--mcp-stdio", "--mcp-http"} {
		if err := runHeadlessMCP(context.Background(), []string{mode}, strings.NewReader(headlessScript), io.Discard); err == nil || !strings.Contains(err.Error(), "DISABLED") {
			t.Fatal(mode, err)
		}
	}
}

func TestHeadlessMCPHTTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPEN_SOLID_MCP_DISABLED", "0")
	t.Setenv("OPEN_SOLID_MCP_ADDR", addr)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- runHeadlessMCP(ctx, []string{"--mcp-http", "--gb-views"}, nil, io.Discard)
		close(done)
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(4 * time.Second):
			t.Error("MCP server still running after cancellation")
		}
		assertPortReleased(t, addr)
	}()
	for {
		if conn, err := net.DialTimeout("tcp", addr, 80*time.Millisecond); err == nil {
			_ = conn.Close()
			break
		}
		select {
		case err := <-done:
			t.Fatalf("MCP did not start: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	c := newMCPTestClient(t, addr)
	if m := c.mustTool("inspect", map[string]any{"what": "state"}); m["sideView"] != "left" {
		t.Fatal(m)
	}
	if m := c.mustTool("inspect", map[string]any{"what": "runtime"}); m["viewport"] != "headless" {
		t.Fatal(m)
	}
}

func TestMCPSketchSelectChain(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "Front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{{"kind": "rect", "width": 50, "height": 30}}})
	state := s.State()
	id := state.Sketch.ID
	entity := state.Sketch.Entities[0].ID
	unchangedSketch(t, s, func() {
		ui, err := s.SketchChain(state.DocID, state.Revision, id, entity)
		if err != nil || !ui.Closed || len(ui.EntityIDs) != 4 {
			t.Fatal(ui, err)
		}
		if _, err := s.SketchChain(state.DocID, state.Revision-1, id, entity); err == nil {
			t.Fatal("stale chain accepted")
		}
		schema := c.mustTool("inspect", obj{"what": "schema", "kind": "select_chain"})
		var args obj
		if err := json.Unmarshal([]byte(schema["example"].(string)), &args); err != nil {
			t.Fatal(err)
		}
		args["params"].(obj)["limit"] = 2
		first := c.mustTool("sketch", args)
		rest := c.mustTool("sketch", first["nextSketch"].(obj))
		if first["closed"] != true || first["count"] != 4.0 || first["start"] != 0.0 || rest["start"] != 2.0 || rest["nextSketch"] != nil {
			t.Fatal(first, rest)
		}
		ids := append(first["entityIds"].([]any), rest["entityIds"].([]any)...)
		for i, v := range ui.EntityIDs {
			if ids[i] != v {
				t.Fatal(ids)
			}
		}
		for key, value := range (obj{"start": 4, "limit": 257, "entityId": "$55", "docId": "stale", "ifRevision": 0, "sketchId": "wrong"}) {
			bad := obj{"entityId": "$1", key: value}
			if _, failed, _ := c.callTool("sketch", obj{"action": "select_chain", "params": bad}); !failed {
				t.Fatal("accepted bad option", bad)
			}
		}
	})
	c.mustTool("sketch", obj{"action": "finish"})
	if read := c.mustTool("sketch", obj{"action": "select_chain", "sketchId": id, "params": obj{"entityId": "$last"}}); read["closed"] != true || read["sketchId"] != id {
		t.Fatal(read)
	}
}

func TestMCPFilteredSketchInspection(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "Left"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "line", "pts": []cad.Vec2{{}, cad.V2(6, -6)}, "dimensions": []string{"length", "angle"}, "anchors": []obj{{"kind": "fixed", "point": 0}}},
		{"kind": "circle", "center": []int{-8, 10}, "radius": 3, "dimensions": []string{"diameter"}},
	}})
	sk := s.State().Sketch
	var pending obj
	unchangedSketch(t, s, func() {
		sch := c.mustTool("inspect", obj{"what": "schema", "kind": "sketches"})
		var args obj
		if err := json.Unmarshal([]byte(sch["example"].(string)), &args); err != nil {
			t.Fatal(err)
		}
		args["limit"] = 1
		detail := func(args obj, key string) []any {
			result := c.mustTool("inspect", args)
			if calls, ok := result["nextInspect"].([]any); ok {
				pending = calls[0].(obj)
			}
			d := result["sketches"].([]any)[0].(obj)
			if d["id"] != sk.ID || d["constraints"] != nil || d["entityCount"] != nil || d["solved"] != true || d["entities"] != nil {
				t.Fatal(d)
			}
			return d[key].([]any)
		}
		first := detail(args, "points")[0].(obj)
		if first["pointIndex"] != 0.0 || pending["ifRevision"] != float64(s.State().Revision) || pending["kind"] != "points" || pending["id"] != "$1" || pending["sketchId"] != sk.ID {
			t.Fatal(first, pending)
		}
		last := detail(pending, "points")[0].(obj)
		if last["entityId"] != sk.Entities[0].ID || last["pointIndex"] != 1.0 || !reflect.DeepEqual(last["point"], []any{6.0, -6.0}) {
			t.Fatal(last)
		}
		get := func(kind, id string) []any { return detail(obj{"what": "sketches", "kind": kind, "id": id}, kind) }
		diameters := get("dimensions", "$last")
		if len(diameters) != 1 {
			t.Fatal(diameters)
		}
		dia := diameters[0].(obj)
		if dia["value"] != 6.0 || dia["kind"] != "diameter" || dia["unit"] != "mm" || dia["driving"] != true {
			t.Fatal(dia)
		}
		if vals := get("dimensions", str(dia, "id")); !reflect.DeepEqual(vals, diameters) {
			t.Fatal(vals)
		}
		lines := get("dimensions", "$1")
		if len(lines) != 2 || lines[1].(obj)["unit"] != "deg" || math.Abs(num(lines[1].(obj), "value")-315) > 1e-6 {
			t.Fatal(lines)
		}
		if rels := get("relations", sk.Entities[0].ID); len(rels) != 1 || rels[0].(obj)["kind"] != "fixed" {
			t.Fatal(rels)
		}
		if rows := get("projections", ""); len(rows) != 0 {
			t.Fatal("ordinary geometry returned as a projection", rows)
		}
		if ents := get("segments", ""); len(ents) != 2 {
			t.Fatal(ents)
		}
		for _, bad := range []obj{{"kind": "size"}, {"kind": "points", "id": "$3"}, {"kind": "entities", "id": "missing"}, {"kind": "points", "limit": -1}} {
			if _, fail, _ := c.callTool("inspect", obj{"what": "sketches", "params": bad}); !fail {
				t.Fatal(bad)
			}
		}
	})
	c.mustTool("sketch", obj{"action": "finish"})
	if _, fail, msg := c.callTool("inspect", pending); !fail || !strings.Contains(msg, "revision") {
		t.Fatal(msg)
	}
	if _, fail, _ := c.callTool("inspect", obj{"what": "sketches", "kind": "dimensions"}); !fail {
		t.Fatal("no active sketch")
	}
	result := c.mustTool("inspect", obj{"what": "sketches", "kind": "dimensions", "sketchId": sk.ID})
	if result["sketches"].([]any)[0].(obj)["count"] != 3.0 {
		t.Fatal(result)
	}
}

func TestMCPRayGuardedSupportAndHalfLine(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	buildPlateInActivePart(t, s, 12)
	var params obj
	ray := func(x, y, z, d int) obj {
		return c.mustTool("inspect", obj{"what": "ray", "origin": []int{x, y, z}, "direction": []int{0, 0, d}, "params": obj{"layers": 2}})
	}
	unchangedSketch(t, s, func() {
		if schema := c.mustTool("inspect", obj{"what": "schema", "kind": "ray"}); schema["kind"] != "ray" {
			t.Fatal(schema)
		}
		for _, v := range []obj{ray(0, 0, 40, -1), ray(15, 5, 40, 1), ray(100, 0, 1, 1)} {
			if v["hit"] != nil || num(v, "totalThickness") != 0 || len(v["behind"].([]any)) != 0 {
				t.Fatal(v)
			}
		}
		r := ray(15, 5, 40, -20)
		hit := r["hit"].(obj)
		rear := r["behind"].([]any)[0].(obj)
		if hit["distance"] != 28.0 || rear["distance"] != 40.0 || r["totalThickness"] != 12.0 || r["moreHits"] != nil || hit["faceTopoId"] == rear["faceTopoId"] {
			t.Fatal(r)
		}
		params = hit["primitiveParams"].(obj)
		inside := ray(15, 5, 7, 1)
		if inside["hit"].(obj)["faceTopoId"] != hit["faceTopoId"] || inside["totalThickness"] != 5.0 || len(inside["behind"].([]any)) > 0 {
			t.Fatal(inside)
		}
		edge := ray(40, 7, 15, -2)["hit"].(obj)
		if edge["warning"] == nil || edge["primitiveParams"] != nil {
			t.Fatal(edge)
		}
		for _, bad := range []obj{
			{"what": "ray"},
			{"what": "ray", "origin": []int{0, 0, 5}, "direction": []int{0, 0, 0}},
			{"what": "ray", "origin": []int{0, 0, 5}, "direction": []int{0, -1}},
			{"what": "ray", "origin": []int{0, 0, 5}, "direction": []int{0, 0, 1}, "view": "top"},
			{"what": "ray", "origin": []int{0, 0, 5}, "direction": []int{0, 0, 1}, "layers": 0},
			{"what": "ray", "origin": []int{0, 0, 5}, "direction": []int{0, 0, 1}, "layers": 9},
			{"what": "pick", "probes": [][]int{{0, 0}}, "direction": []int{0, -1, 0}},
		} {
			if _, failure, _ := c.callTool("inspect", bad); !failure {
				t.Fatal(bad)
			}
		}
	})
	params["kind"], params["radius"], params["depth"], params["strict"] = "cylinder", 2, 4, true
	c.mustTool("create_primitive", params)
	if r := ray(15, 5, 40, -1); r["totalThickness"] != 16.0 || r["hit"].(obj)["distance"] != 24.0 {
		t.Fatal(r)
	}
	if _, failure, msg := c.callTool("create_primitive", params); !failure || !strings.Contains(msg, "revision_conflict") {
		t.Fatal(msg)
	}
}

func TestMCPConnectedEdgeSelectionAndProjection(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "width": 48, "height": 32, "depth": 8, "cornerRadius": 4})
	edges := c.mustTool("inspect", obj{"what": "edges", "limit": 80})["edges"].([]any)
	var seed string
	for _, e := range edges {
		v := e.(obj)
		if v["kind"] == "arc" && v["start"].([]any)[1] == 8.0 {
			seed = str(v, "topoId")
			break
		}
	}
	if seed == "" {
		t.Fatal(edges)
	}
	for _, kind := range []string{"loop", "tangent"} {
		if c.mustTool("inspect", obj{"what": "schema", "kind": kind})["kind"] != kind {
			t.Fatal(kind)
		}
	}
	info := s.State()
	group, err := s.SelectConnected(info.DocID, info.Revision, "loop", seed, "")
	if err != nil || len(group.TopoIDs) != 8 || !group.Closed || group.OtherFaceID == "" {
		t.Fatal(group, err)
	}
	if _, err := s.SelectConnected(info.DocID, info.Revision-1, "loop", seed, ""); err == nil {
		t.Fatal("stale")
	}
	c.mustTool("sketch", obj{"action": "begin", "plane": "top"})
	var recipe obj
	unchangedSketch(t, s, func() {
		front := c.mustTool("inspect", obj{"what": "edges", "kind": "loop", "id": seed, "limit": 3})
		if front["total"] != 8.0 || front["truncated"] != true || front["closed"] != true || front["faceTopoId"] != string(group.FaceID) {
			t.Fatal(front)
		}
		recipe = front["convertParams"].(obj)
		if recipe["params"].(obj)["selection"] != "loop" {
			t.Fatal(recipe)
		}
		all := front["topoIds"].([]any)
		for page := front; page["nextInspect"] != nil; {
			page = c.mustTool("inspect", page["nextInspect"].([]any)[0].(obj))
			all = append(all, page["topoIds"].([]any)...)
		}
		if len(all) != len(group.TopoIDs) {
			t.Fatal(all, group)
		}
		for i, id := range all {
			if id != string(group.TopoIDs[i]) {
				t.Fatal(all, group)
			}
		}
		side := c.mustTool("inspect", front["otherLoop"].(obj))
		if side["total"] != 4.0 || side["faceTopoId"] != string(group.OtherFaceID) {
			t.Fatal(side)
		}
		tangent := c.mustTool("inspect", obj{"what": "edges", "kind": "tangent", "id": seed})
		if tangent["total"] != 8.0 || tangent["closed"] != true {
			t.Fatal(tangent)
		}
		faces := c.mustTool("inspect", obj{"what": "faces", "kind": "tangent", "id": group.OtherFaceID})
		if faces["total"] != 8.0 {
			t.Fatal(faces)
		}
		for _, bad := range []obj{
			{"what": "edges", "kind": "loop", "id": seed, "bodyIndex": 1},
			{"what": "edges", "kind": "loop", "id": seed, "params": obj{"faceTopoId": "missing"}},
			{"what": "faces", "kind": "loop", "id": group.FaceID},
			{"what": "edges", "kind": "tangent"},
		} {
			if _, fail, _ := c.callTool("inspect", bad); !fail {
				t.Fatal(bad)
			}
		}
	})
	before := s.State()
	converted := c.mustTool("sketch", recipe)
	if len(converted["createdIds"].([]any)) != 8 || s.State().Revision != before.Revision+1 {
		t.Fatal(converted)
	}
	if _, failure, msg := c.callTool("sketch", recipe); !failure || !strings.Contains(msg, "revision_conflict") {
		t.Fatal(msg)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if sk := s.State().Sketch; sk == nil || len(sk.Entities) != 0 {
		t.Fatal("undo", sk)
	}
}

func TestMCPNavigationAssemblyFixture(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	arrayID := prepareNavigationAssembly(t, c)
	c.mustTool("workspace", map[string]any{"action": "switch", "docId": arrayID})
	current := s.State()
	if current.Assembly == nil || len(current.Assembly.Components) != 64 {
		t.Fatal("component count")
	}
	copies, owners := 0, 0
	for _, v := range current.Assembly.Components {
		if v.GeometryOf != "" {
			copies++
		} else if len(v.Bodies) == 1 {
			owners++
		}
	}
	if copies != 63 || owners != 1 {
		t.Fatal(copies, owners)
	}
	if num(compactRuntimeInfo(map[string]any{"docType": "assembly", "instancedCopies": 64.0}), "instancedCopies") != 64 {
		t.Fatal("missing instance metric")
	}
	t.Setenv("OPEN_SOLID_TEST_PACKAGED", "")
	report := c.mustTool("inspect", map[string]any{"what": "runtime", "kind": "navigation_probe", "source": "fixed2x"})
	if report["started"] != nil || report["viewport"] != "headless" {
		t.Fatal(report)
	}
}

func TestMCPHoleAxesIntentVsRemainingMaterial(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if out := c.mustTool("inspect", obj{"what": "holes"}); out["total"] != 0.0 || len(out["holes"].([]any)) != 0 {
		t.Fatal(out)
	}
	hole := obj{"kind": "hole", "plane": "front", "offset": 24, "points": [][]int{{-12, 0}, {12, 0}}, "depth": 12, "diameter": 8, "countersink": 14, "countersinkAngle": 90, "drillPointAngle": 135}
	ops := []obj{
		{"type": "primitive", "params": obj{"kind": "box", "plane": "front", "width": 60, "height": 40, "depth": 24}},
		{"type": "feature", "params": hole},
	}
	var trial obj
	unchangedSketch(t, s, func() {
		trial = c.mustTool("build_part", obj{"newPart": true, "dryRun": true, "ops": ops, "inspect": obj{"what": "holes", "limit": 1}})["inspection"].(obj)
		if trial["docId"] != nil || trial["revision"] != nil || trial["nextInspect"] != nil || trial["truncated"] != true || trial["total"] != 2.0 {
			t.Fatal(trial)
		}
		site := trial["holes"].([]any)[0].(obj)
		if site["featureId"] != nil || site["axisCheck"] != "at_tip" || site["sourceWall"] != true || site["firstMaterial"] != 13.6569 || site["remainingThickness"] != 10.3431 {
			t.Fatal(site)
		}
	})
	c.mustTool("build_part", obj{"newPart": true, "ops": ops})
	id := s.State().Features[1].ID
	var next obj
	unchangedSketch(t, s, func() {
		first := c.mustTool("inspect", obj{"what": "holes", "featureId": id, "limit": 1})
		if first["count"] != 1.0 || first["reviewIndices"] != nil || first["total"] != 2.0 {
			t.Fatal(first)
		}
		calls := first["nextInspect"].([]any)
		next = calls[0].(obj)
		for _, call := range calls {
			r := c.mustTool("inspect", call.(obj))
			if r["docId"] != first["docId"] || r["revision"] != first["revision"] {
				t.Fatal("stale", r)
			}
			switch call.(obj)["what"] {
			case "holes":
				row := r["holes"].([]any)[0].(obj)
				if row["site"] != 2.0 || row["entry"].([]any)[0] != 12.0 || row["axisCheck"] != "at_tip" || row["depthDelta"] != 0.0 {
					t.Fatal(r)
				}
			case "ray":
				if r["totalThickness"] != 10.3431 {
					t.Fatal(r)
				}
			case "section_view":
				if r["views"] == nil {
					t.Fatal(r)
				}
			default:
				t.Fatal(call)
			}
		}
		for _, bad := range []obj{{"what": "holes", "limit": 25}, {"what": "holes", "bodyIndex": 0}, {"what": "holes", "featureId": "absent"}, {"what": "holes", "view": "top"}} {
			if _, failed, _ := c.callTool("inspect", bad); !failed {
				t.Fatal(bad)
			}
		}
	})
	// A later larger through bore consumes one of the original blind holes.
	c.mustTool("create_feature", obj{"kind": "hole", "plane": "front", "offset": 24, "points": [][]int{{12, 0}}, "diameter": 16, "through": true})
	if _, failed, msg := c.callTool("inspect", next); !failed || !strings.Contains(msg, "revision_conflict") {
		t.Fatal(msg)
	}
	after := c.mustTool("inspect", obj{"what": "holes"})
	sites := after["holes"].([]any)
	if len(sites) != 3 || sites[0].(obj)["axisCheck"] != "at_tip" || sites[1].(obj)["axisCheck"] != "no_bottom" || sites[1].(obj)["sourceWall"] != false || sites[2].(obj)["axisCheck"] != "clear" || sites[2].(obj)["sourceWall"] != true {
		t.Fatal(after)
	}
	if indices := after["reviewIndices"].([]any); len(indices) != 1 || indices[0] != 1.0 {
		t.Fatal(after)
	}
	if origin := after["nextInspect"].([]any)[0].(obj)["origin"].([]any); origin[0] != 12.0 {
		t.Fatal(after)
	}
}

func TestMCPForeignPartExchange(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", map[string]any{"ops": []any{map[string]any{"type": "primitive", "params": map[string]any{"kind": "cylinder", "radius": 5, "depth": 8}}}})
	dst := filepath.Join(t.TempDir(), "零件.FCStd")
	out := c.mustTool("export", map[string]any{"format": "fcstd", "path": dst})
	if num(out, "bytes") <= 0 || out["exact"].(map[string]any)["readback"] == nil {
		t.Fatal(out)
	}
	opened := c.mustTool("workspace", map[string]any{"action": "open", "path": dst})
	raw, _ := json.Marshal(opened)
	if opened["imported"].(map[string]any)["format"] != "fcstd" || math.Abs(num(opened, "volume")-200*math.Pi) > 1e-4 || len(raw) > 2048 || bytes.Contains(raw, []byte("archive")) {
		t.Fatalf("unexpected import summary %s", raw)
	}
	for _, args := range []map[string]any{{"action": "save", "path": dst}, {"action": "open", "path": dst, "docKind": "assembly"}} {
		if _, bad, _ := c.callTool("workspace", args); !bad {
			t.Fatal("unsafe native file operation", args)
		}
	}
	for _, format := range []string{"sldprt", "f3d", "step-exact", "obj"} {
		if _, bad, _ := c.callTool("export", map[string]any{"format": format, "path": dst}); !bad {
			t.Fatal("format mismatch accepted", format)
		}
	}
}

func TestMCPArchivePreviewStatus(t *testing.T) {
	type obj = map[string]any
	t.Setenv("OPEN_SOLID_OCCT_WORKER", filepath.Join(t.TempDir(), "absent"))
	s := newSolid()
	// Exercise the reporting boundary with a deliberate difference between
	// mesh and archive volumes. Archive decoding is covered in exchange.
	tab := s.ws.activeTab()
	tab.partDoc = cad.NewPresetPart("block")
	tab.partBuild = tab.partDoc.Rebuild()
	tab.partDoc.Features = nil
	tab.partDoc.Imported = &cad.ImportedBody{Name: "sample.step", Format: "step"}
	tab.partBuild.Ops = nil
	tab.partBuild.ImportedMetrics = &cad.ExactMetrics{Volume: 48001, Solids: 1}
	tab.partBuild.Kernel = cad.KernelStatus{Source: "archive"}
	state := s.State()
	if state.reportedVolume() != 48001 || state.Volume == 48001 {
		t.Fatal("lost volume basis")
	}
	state.Bodies[0].IndexedTriangles = []byte("private mesh")
	opened := (&mcpAdapter{svc: s}).exchangeOpenSummary(state)
	if opened.Kernel != "archive" || opened.VolumeBasis != "archive" || opened.Volume != 48001 {
		t.Fatal(opened)
	}
	c := referenceClient(t, s)
	info := c.mustTool("inspect", obj{"what": "summary"})
	if info["volumeBasis"] != "archive" || num(info, "volume") != 48001 || info["kernel"].(obj)["source"] != "archive" {
		t.Fatal(info)
	}
	r := c.mustTool("inspect", obj{"what": "rebuild"})
	next := r["nextInspect"].(obj)
	if next["what"] != "exact" || next["docId"] != info["docId"] || next["ifRevision"] != info["revision"] {
		t.Fatal(next)
	}
	if _, bad, _ := c.callTool("inspect", next); !bad {
		t.Fatal("unverified archive reported as exact")
	}
	if mass := c.mustTool("inspect", obj{"what": "mass"}); mass["basis"] != "mesh" || num(mass, "volume") != state.Volume {
		t.Fatal(mass)
	}
	data, err := json.Marshal([]any{info, opened, r})
	if err != nil || bytes.Contains(data, []byte("indexedTriangles")) || bytes.Contains(data, []byte("positions")) {
		t.Fatal("mesh leaked into MCP", err)
	}
}

func TestMCPStrictBuildRollsBackIncludingInlineAndNested(t *testing.T) {
	type obj = map[string]any
	t.Setenv("OPEN_SOLID_OCCT_WORKER", filepath.Join(t.TempDir(), "absent"))
	s := newSolid()
	c := referenceClient(t, s)
	tab := s.ws.activeTab()
	rev := tab.rev
	box := obj{"kind": "box", "width": 12, "height": 5, "depth": 3}
	op := obj{"type": "primitive", "params": box}
	for _, request := range []obj{
		{"requireExact": true, "ops": []any{op}},
		{"newPart": true, "requireExact": true, "ops": []any{op}},
		{"ops": []any{obj{"type": "primitive", "params": obj{"kind": "box", "width": 20, "height": 12, "depth": 4, "requireExact": true}}}},
	} {
		if _, bad, _ := c.callTool("build_part", request); !bad {
			t.Fatal("imprecise build accepted", request)
		}
		if tab.rev != rev || s.ws.activeTab() != tab || len(s.ws.tabs) != 1 || len(tab.undo) != 0 || len(tab.partDoc.Features) > 0 || tab.partDoc.RequireExact {
			t.Fatal("failed exact batch leaked")
		}
	}
	c.mustTool("workspace", obj{"action": "set_kernel", "requireExact": true})
	if !tab.partDoc.RequireExact {
		t.Fatal("empty model cannot enter strict mode")
	}
	rev = tab.rev
	if _, bad, _ := c.callTool("create_primitive", box); !bad || tab.rev != rev || len(tab.partDoc.Features) > 0 {
		t.Fatal("strict mode bypass")
	}
	c.mustTool("workspace", obj{"action": "set_kernel", "requireExact": false})
	c.mustTool("create_primitive", box)
	if tab.partBuild.Kernel.Source != "mesh" || tab.partBuild.Kernel.Reason == "" {
		t.Fatal("missing fallback diagnostics")
	}
}

func TestMCPRepairReferencesFromPrefix(t *testing.T) {
	type obj = map[string]any
	s, id, top := staleSupportFixture(t)
	c := referenceClient(t, s)
	a := c.mustTool("inspect", obj{"what": "references", "kind": "repair", "id": id})
	if a["bindings"].([]any)[0].(obj)["from"] != "obsolete" {
		t.Fatal(a)
	}
	b := c.mustTool("inspect", obj{"what": "references", "kind": "repair", "id": id, "source": "obsolete", "limit": 2})
	if len(b["targets"].([]any)) != 2 || b["truncated"] != true {
		t.Fatal(b)
	}
	params := obj{"docId": a["docId"], "revision": a["revision"], "replacements": obj{"obsolete": top}, "preview": true}
	req := obj{"action": "repair", "featureId": id, "params": params}
	x := c.mustTool("manage_feature", req)
	if x["preview"] != true || x["revision"] != a["revision"] {
		t.Fatal(x)
	}
	params["preview"] = false
	x = c.mustTool("manage_feature", req)
	if num(x, "remaining") != 0 || num(x, "revision") != num(a, "revision")+1 {
		t.Fatal(x)
	}
	if _, bad, _ := c.callTool("manage_feature", req); !bad {
		t.Fatal("revision guard ignored")
	}
}

func TestMCPSolverMobilityAndConflictSets(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	sk := &cad.Sketch{ID: "s", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "p", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 3, Y: 2}}}}}
	s.ws.activeTab().partDoc.Sketches = []*cad.Sketch{sk}
	req := obj{"action": "diagnose", "sketchId": "s"}
	r := c.mustTool("sketch", req)
	if num(r, "dof") != 2 || len(r["mobility"].([]any)) != 1 {
		t.Fatal(r)
	}
	for i := 1; i <= 2; i++ {
		sk.Constraints = append(sk.Constraints, &cad.Constraint{ID: fmt.Sprint("d", i), Kind: cad.Distance, A: cad.PointRef{Entity: "p"}, Dir: "horizontal", Value: float64(i), Driving: true})
	}
	r = c.mustTool("sketch", req)
	if r["solved"] != false || len(r["conflictGroups"].([]any)[0].([]any)) != 2 {
		t.Fatal(r)
	}
}

func TestMCPSolidWorksMultiBodySave(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if c.mustTool("workspace", obj{"action": "settings"})["defaultSolidWorks"] != false {
		t.Fatal("experimental saves should be opt-in")
	}
	s.SetDefaultSolidWorks(true)
	if c.mustTool("workspace", obj{"action": "settings"})["defaultSolidWorks"] != true {
		t.Fatal("save preference not synchronized")
	}
	s.SetDefaultSolidWorks(false)
	c.mustTool("build_part", obj{"ops": []obj{
		{"type": "primitive", "params": obj{"kind": "cylinder", "plane": "front", "radius": 3, "depth": 7}},
		{"type": "primitive", "params": obj{"kind": "box", "plane": "front", "center": []float64{20, 0}, "width": 5, "height": 4, "depth": 7, "merge": false}},
	}})
	file := filepath.Join(t.TempDir(), "双实体.sldprt")
	before := s.State()
	res := c.mustTool("workspace", obj{"action": "save", "path": file, "docId": before.DocID, "ifRevision": before.Revision})
	if res["editablePath"] != file+".osd" || res["writer"] != "openSolid-offline" || res["readbackVerified"] != true || res["scope"] != "saved solids" || res["experimental"] != true || num(res, "revision") != float64(before.Revision+1) {
		t.Fatal(res)
	}
	res = c.mustTool("workspace", obj{"action": "save", "docId": before.DocID, "ifRevision": before.Revision + 1})
	if res["path"] != file || res["editablePath"] != file+".osd" {
		t.Fatal(res)
	}
	other := newSolid()
	if _, err := other.OpenPath(file); err != nil {
		t.Fatal(err)
	}
	got, err := other.InspectExact()
	volume := 63*math.Pi + 140
	if err != nil || got.Model.Solids != 2 || math.Abs(got.Model.Volume-volume) > 1e-6 || got.MassProperties == nil || math.Abs(got.MassProperties.CenterOfMass.X-20*140/volume) > 1e-6 {
		t.Fatalf("misplaced solids: %+v %v", got, err)
	}
	other.SetVisible("body", "body2", false)
	hidden := filepath.Join(t.TempDir(), "隐藏第二个实体.sldprt")
	if err := other.ExportPath("sldprt", hidden); err != nil {
		t.Fatal(err)
	}
	again := newSolid()
	state, err := again.OpenPath(hidden)
	if err != nil || len(state.Bodies) != 2 || state.Bodies[0].Hidden || !state.Bodies[1].Hidden {
		t.Fatal("body visibility lost on reimport", err)
	}
	again.SetVisible("body", "body2", true)
	shown := filepath.Join(t.TempDir(), "显示全部.sldprt")
	if err := again.ExportPath("sldprt", shown); err != nil {
		t.Fatal(err)
	}
	state, err = newSolid().OpenPath(shown)
	if err != nil || len(state.Bodies) != 2 || state.Bodies[0].Hidden || state.Bodies[1].Hidden {
		t.Fatal("visibility override lost on reimport", err)
	}
}

func TestMCPQuickExportScope(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if c.mustTool("workspace", obj{"action": "settings"})["verifyExactExport"] != false {
		t.Fatal("interactive export should default to fast mode")
	}
	s.SetVerifyExactExport(true)
	if c.mustTool("workspace", obj{"action": "settings"})["verifyExactExport"] != true {
		t.Fatal("desktop preference was not synchronized")
	}
	path := filepath.Join(t.TempDir(), "keep.step")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"flat-step", "flat-iges", "sldprt", "sldasm", "slddrw", "fcstd", "f3d", "step", "render"} {
		res := c.rpc("tools/call", obj{"name": "export", "arguments": obj{"format": format, "path": path, "params": obj{"skipReadback": true}}})
		if res.Error == nil || !strings.Contains(res.Error.Message, "skipReadback") {
			t.Fatal("unexpected skipReadback acceptance", format, res.Error)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != "keep" {
		t.Fatal("invalid options changed the destination")
	}
}

func TestMCPQuickExactExport(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	for _, tc := range []struct {
		file, format, frame string
		solids              int
		volume              float64
	}{
		{"r3/fixture-frame.osd", "step-exact", "cs19", 1, 53542.08881569215},
		{"r3/fixture-frame.osd", "iges", "cs19", 1, 53542.08881569215},
		{"r5/rigid-guide.osa", "step-exact", "", 6, 115200 + 16320*math.Pi},
		{"r2/reducer-surface.osd", "step-exact", "", 0, 0},
	} {
		before, err := s.OpenPath(filepath.Join("testdata", tc.file))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "quick."+resolveExportFormatSpec(tc.format).ext)
		params := obj{"skipReadback": true, "docId": before.DocID, "ifRevision": before.Revision}
		args := obj{"format": tc.format, "path": path, "frameId": tc.frame, "params": params}
		s.SetVerifyExactExport(true) // MCP has an independent, per-request option.
		out := c.mustTool("export", args)
		x := out["exact"].(obj)
		if out["readbackVerified"] != false || num(out, "bytes") < 500 || x["kernel"] == nil || str(x, "frameId") != tc.frame || x["model"] != nil || x["readback"] != nil || x["massProperties"] != nil || x["densityBasis"] != nil {
			t.Fatal(tc.file, out)
		}
		if tc.solids == 6 && (num(x, "instances") != 6 || num(x, "parts") != 3 || num(x, "subassemblies") != 2) {
			t.Fatal(x)
		}
		if after := s.State(); after.Revision != before.Revision || after.BodyRev != before.BodyRev || !strings.Contains(after.Message, tr("已跳过回读校验")) {
			t.Fatal(after.Message)
		}
		body, err := exchange.Import(path, exchangeFormat(path))
		if err != nil {
			t.Fatal(err)
		}
		m, _, err := body.ExchangeData()
		if err != nil || int(m.Solids) != tc.solids || math.Abs(m.Volume-tc.volume) > 1e-4 || tc.solids == 0 && (m.SurfaceFaces == 0 || math.Abs(m.SurfaceArea-reducerSurfaceArea()) > 1e-5) {
			t.Fatal(tc.file, m, err)
		}
		s.SetVerifyExactExport(false)
		delete(params, "skipReadback")
		verified := c.mustTool("export", args)
		if verified["readbackVerified"] != true || verified["exact"].(obj)["readback"] == nil {
			t.Fatal(verified)
		}
	}
}

func TestMCPExactExportCancelled(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	a := &mcpAdapter{svc: s}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, format := range []string{"step-exact", "iges", "sldprt"} {
		path := filepath.Join(t.TempDir(), "plate."+format)
		raw, _ := json.Marshal(mcpExportArgs{Format: format, Path: path})
		res, err := a.handleExport(ctx, raw)
		if err != nil || !res.IsError || !strings.Contains(res.Content[0].Text, "导出已取消") {
			t.Fatal(format, res, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("canceled export left a file", err)
		}
	}
}

func TestMCPSolidWorksDrawingBackground(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	before, err := s.OpenPath("testdata/r6/inspection-plate.osdrw")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "plate.slddrw")
	if err := s.ExportDrawingPath("slddrw", file); err != nil {
		t.Fatal(err)
	}
	report := c.mustTool("workspace", obj{"action": "open", "path": file, "params": obj{"reportOnly": true}})
	page := report["sheets"].([]any)[0].(obj)
	if s.State().DocID != before.DocID || page["vectorScope"] != "linework" || num(page, "vectorCount") < 10 || num(page, "textCount") < 5 || num(report, "vectorSheets") != 1 || num(report, "formatSheets") != 0 {
		t.Fatal(report)
	}
	opened := c.mustTool("workspace", obj{"action": "open", "path": file})
	if num(opened, "vectorSheets") != 1 || num(opened, "cachedSheets") != 1 || opened["associative"] != false {
		t.Fatal(opened)
	}
	check := func(mode string) {
		t.Helper()
		info := c.mustTool("drawing", obj{"action": "inspect"})
		bg := info["background"].(obj)
		if bg["mode"] != mode || bg["vectorScope"] != "linework" || bg["preview"] != true || bg["associative"] != false || num(bg, "vectorCount") != num(page, "vectorCount") {
			t.Fatal(bg)
		}
		if num(bg, "pixelWidth") == 0 || num(bg, "pixelHeight") == 0 ||
			num(bg, "pixelWidth") != num(page, "pixelWidth") || num(bg, "pixelHeight") != num(page, "pixelHeight") {
			t.Fatal("preview resolution differs from open report", page, bg)
		}
		for _, summary := range []obj{report, opened, info} {
			raw, _ := json.Marshal(summary)
			if bytes.Contains(raw, []byte(`"primitives"`)) || bytes.Contains(raw, []byte(`"png"`)) || len(raw) > 8192 {
				t.Fatalf("unexpected graphics payload, %d bytes", len(raw))
			}
		}
		snap := s.State().Drawing.Background
		if snap.Mode != mode || (snap.PNG != "") != (mode == "preview") || (len(snap.Primitives) > 0) != (mode == "vector") {
			t.Fatal("snapshot mixed the two display modes")
		}
	}
	check("preview")
	args := obj{"action": "update_sheet", "docId": opened["docId"], "ifRevision": opened["revision"], "params": obj{"backgroundMode": "vector"}}
	for _, bad := range []obj{{"action": "update_sheet", "params": obj{"backgroundMode": "invalid"}}, {"action": "update_sheet", "docId": before.DocID, "params": args["params"]}} {
		if _, failed, _ := c.callTool("drawing", bad); !failed {
			t.Fatal("invalid update", bad)
		}
	}
	c.mustTool("drawing", args)
	check("vector")
	args["params"] = obj{"backgroundMode": "preview"}
	if _, failed, _ := c.callTool("drawing", args); !failed {
		t.Fatal("accepted stale revision")
	}
	s.Undo()
	check("preview")
	s.Redo()
	check("vector")
	copyPath := filepath.Join(t.TempDir(), "copy.osdrw")
	if err := s.SavePath(copyPath); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	state, err := other.OpenPath(copyPath)
	if err != nil || state.Drawing.Background.Mode != "vector" || len(state.Drawing.Background.Primitives) == 0 {
		t.Fatal("missing saved vectors", err)
	}
	if st, err := other.UpdateDrawingSheet(DrawingSheetInput{BackgroundMode: "preview"}); err != nil || st.Drawing.Background.PNG == "" {
		t.Fatal("missing saved preview", err)
	}
	again := filepath.Join(t.TempDir(), "review.SLDDRW")
	if err := other.ExportDrawingPath("slddrw", again); err != nil {
		t.Fatal(err)
	}
	review := c.mustTool("workspace", obj{"action": "open", "path": again, "params": obj{"reportOnly": true}})
	c.mustTool("workspace", obj{"action": "open", "path": again})
	info := c.mustTool("drawing", obj{"action": "inspect"})
	if page["reviewLayout"] == true || review["sheets"].([]any)[0].(obj)["reviewLayout"] != true ||
		info["background"].(obj)["reviewLayout"] != true || !s.State().Drawing.Background.ReviewLayout {
		t.Fatal("incorrect review margin", page, review, info)
	}
}

func TestMCPSolidWorksStaticItems(t *testing.T) {
	// Mirror the saved two-column graphics, without a model or native BOM.
	text := func(x, y float64, value string) cad.DrawPrim {
		return cad.DrawPrim{Kind: "text", Style: "thin", Pts: []cad.Vec2{cad.V2(x, y)}, Text: value, Size: 3}
	}
	p := []cad.DrawPrim{text(12, 25.1, "Item #"), text(36, 25.1, "Name"), text(18, 20.1, "1"), text(37, 20.1, "Pin"), text(18, 15.1, "2"), text(33, 15.1, "A <B&C>")}
	line := func(x, y, u, v float64) {
		p = append(p, cad.DrawPrim{Kind: "line", Style: "thin", Pts: []cad.Vec2{cad.V2(x, y), cad.V2(u, v)}})
	}
	for _, y := range []float64{30, 25, 20} {
		line(10, y, 10, y-5)
		line(25, y, 25, y-5)
	}
	for _, y := range []float64{30, 25, 20} {
		line(55, y, 55, y-5)
	}
	for _, col := range [][2]float64{{10, 25}, {25, 55}} {
		for _, y := range []float64{30, 25} {
			line(col[0], y, col[1], y)
		}
	}
	for _, y := range []float64{20, 15} {
		line(10, y, 25, y)
		line(25, y, 55, y)
	}
	bg := &cad.DrawingBackground{Source: "list.SLDDRW", SourceWidthMM: 100, SourceHeightMM: 100, Mode: "vector", VectorScope: "format", Primitives: p}
	if names := bg.StaticItemNames(); !slices.Equal(names, []string{"Pin", "A <B&C>"}) {
		t.Fatal(names)
	}
	if placed := bg.PaperVectors(100, 108); math.Abs(placed[3].Pts[0].Y-(8+22.5-1.05)) > 1e-6 || p[3].Pts[0].Y != 20.1 {
		t.Fatal("cell text was not centered independently of saved coordinates", placed[3])
	}
	for _, mutate := range []func(*cad.DrawingBackground){
		func(b *cad.DrawingBackground) { b.VectorScope = "linework" },
		func(b *cad.DrawingBackground) { b.Primitives[4].Text = "1" },
		func(b *cad.DrawingBackground) { b.Primitives[3].Rot = 90 },
		func(b *cad.DrawingBackground) { b.Primitives[3] = text(12, 20.1, "Pin") },
		func(b *cad.DrawingBackground) { b.Primitives = b.Primitives[:len(p)-1] },
		func(b *cad.DrawingBackground) { b.Primitives[7] = p[6] },
		func(b *cad.DrawingBackground) { b.Primitives = append(b.Primitives, p...) },
	} {
		bad := *bg
		bad.Primitives = slices.Clone(p)
		mutate(&bad)
		if bad.StaticItemNames() != nil || math.Abs(bad.PaperVectors(100, 108)[2].Pts[0].Y-28.1) > 1e-6 {
			t.Fatal("interpreted or moved unverified graphics")
		}
	}
	d := cad.NewDrawingDoc("list", "A4", "landscape")
	d.ActiveSheet().Background = bg
	file := filepath.Join(t.TempDir(), "list.osdrw")
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("workspace", objMap{"action": "open", "path": file})
	info := c.mustTool("drawing", objMap{"action": "inspect"})
	if info["bom"] != nil || info["staticItems"] != nil || num(info["background"].(objMap), "staticItemCount") != 2 || !slices.Equal(s.State().Drawing.StaticItemNames, bg.StaticItemNames()) {
		t.Fatal(info)
	}
	for i, name := range []string{"Pin", "A <B&C>"} {
		result := c.mustTool("drawing", objMap{"action": "inspect", "params": objMap{"includeAnnotations": true, "start": i, "limit": 1}})
		page := result["staticItems"].(objMap)
		rows := page["rows"].([]any)
		if len(rows) != 1 || num(page, "total") != 2 || page["associative"] != false || page["truncated"] != (i == 0) || rows[0].(objMap)["name"] != name || num(rows[0].(objMap), "item") != float64(i+1) {
			t.Fatal(page)
		}
	}
	if result := c.mustTool("drawing", objMap{"action": "validate_drawing", "params": objMap{"requireBom": true}}); result["ok"] != false || num(result, "errorCount") != 1 || result["issues"].([]any)[0].(objMap)["code"] != "bom_missing" {
		t.Fatal("saved labels counted as a live BOM", result)
	}
	// Read the exported plot through a fresh workspace. Only the paper-space
	// graphics carry the row numbers and names across this format change.
	plot := filepath.Join(t.TempDir(), "list.SLDDRW")
	c.mustTool("export", objMap{"format": "slddrw", "path": plot})
	other := referenceClient(t, newSolid())
	opened := other.mustTool("workspace", objMap{"action": "open", "path": plot})
	if num(opened, "formatSheets") != 1 || opened["associative"] != false {
		t.Fatal(opened)
	}
	copyInfo := other.mustTool("drawing", objMap{"action": "inspect", "params": objMap{"includeAnnotations": true}})
	back := copyInfo["background"].(objMap)
	if back["mode"] != "preview" || back["vectorScope"] != "format" || num(back, "staticItemCount") != 2 || copyInfo["bom"] != nil {
		t.Fatal(copyInfo)
	}
	rows := copyInfo["staticItems"].(objMap)["rows"].([]any)
	if len(rows) != 2 || num(rows[0].(objMap), "item") != 1 || rows[0].(objMap)["name"] != "Pin" || num(rows[1].(objMap), "item") != 2 || rows[1].(objMap)["name"] != "A <B&C>" {
		t.Fatal(rows)
	}
}

func TestMCPSolidWorksExportRoundTrip(t *testing.T) {
	type obj = map[string]any
	for _, tc := range []struct{ format, source string }{
		{"sldprt", "testdata/r2/countersunk-plate.osd"},
		{"sldprt", "testdata/advanced/knit-analytic.osd"},
		{"sldprt", "testdata/advanced/knit.osd"},
		{"sldasm", "testdata/mechanical/drive-train.osa"},
		{"slddrw", "testdata/r6/inspection-plate.osdrw"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			if tc.format != "slddrw" {
				requireSLDPRT(t)
			}
			s := newSolid()
			c := referenceClient(t, s)
			before, err := s.OpenPath(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "样件."+strings.ToUpper(tc.format))
			guard := obj{"docId": before.DocID, "ifRevision": before.Revision}
			status := c.mustTool("workspace", obj{"action": "status"})
			formats := status["offlineSolidWorksExport"].([]any)
			if !slices.Contains(formats, any(tc.format)) {
				t.Fatal("missing offline writer", formats)
			}
			res := c.mustTool("export", obj{"format": tc.format, "path": file, "params": guard})
			if res["writer"] != "openSolid-offline" || str(res, "scope") == "" {
				t.Fatal("missing offline export metadata", res)
			}
			if res["readbackVerified"] != true || res["experimental"] != true || num(res, "bytes") < 512 || s.State().Revision != before.Revision || s.State().Dirty != before.Dirty {
				t.Fatal(res)
			}
			if tc.format == "slddrw" && res["associative"] != false {
				t.Fatal("static drawing must not imply live model links", res)
			}
			if tc.format != "slddrw" && res["exact"].(obj)["readback"] == nil {
				t.Fatal(res)
			}
			raw, _ := json.Marshal(res)
			if len(raw) > 4096 || bytes.Contains(raw, []byte("archive")) {
				t.Fatalf("unexpected export response %d", len(raw))
			}
			other := newSolid()
			reopen, err := other.OpenPath(file)
			if err != nil || !reopen.Dirty || reopen.Path != "" || reopen.DocType != before.DocType {
				t.Fatalf("roundtrip: %v", err)
			}
			switch tc.format {
			case "sldprt":
				if reopen.Imported == nil || reopen.Imported.Parasolid == nil {
					t.Fatal("missing Parasolid body")
				}
				if len(before.Surfaces) > 0 {
					m := reopen.Imported.Metrics
					area, faces := 500., uint32(2)
					if filepath.Base(tc.source) == "knit.osd" {
						area, faces = 764.48737780456, 3
						if status["legacyPlanarArcTrim"] != true {
							t.Fatal("missing legacy trim capability")
						}
						patch := c.mustTool("inspect", obj{"what": "surfaces", "id": "f10"})
						row := patch["surfaces"].([]any)[0].(obj)
						if row["planarArcTrim"] != true || row["uvBasis"] != "rationalSpans" || num(row, "patchCount") != 2 || row["approxInput"] != nil {
							t.Fatal(row)
						}
						check := c.mustTool("inspect", obj{"what": "check"})
						if check["areaBasis"] != "occt" || num(check, "surfaceFaces") != 3 || num(check, "surfaceCount") != 1 ||
							num(check, "surfaceArea") != 764.4874 || check["watertight"] != false {
							t.Fatal(check)
						}
					}
					if status["solidWorksSheetBodies"] != true || res["scope"] != "sheet bodies" || m.Solids != 0 || m.SurfaceFaces != faces || math.Abs(m.SurfaceArea-area) > 1e-6 {
						t.Fatal("unexpected sheet export", res, m)
					}
					break
				}
				// The reader splits periodic faces at their seams. Check the actual
				// 90° frusta, straight bores and 135° drill points, independent of face count.
				hole := math.Pi * ((7*7 + 7*4 + 4*4) + 9*4*4 + 64*math.Tan(math.Pi/8)/3)
				checkExactVolume(t, reopen.Imported.Metrics, 80*60*20-20*100*math.Pi-4*hole)
			case "sldasm":
				if len(other.ws.activeTab().asmBuild.Components) != 5 {
					t.Fatal("missing occurrences")
				}
			case "slddrw":
				bg := other.ws.activeTab().drwDoc.ActiveSheet().Background
				if bg == nil || bg.SourceWidthMM != 420 || bg.SourceHeightMM != 297 || len(bg.Views) != 4 || bg.Views[3].Name != "等轴测" {
					t.Fatal("missing sheet or views")
				}
			}
			original, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err = other.SavePath(file); err == nil {
				t.Fatal("replaced import source")
			}
			guard["ifRevision"] = before.Revision + 1
			if _, bad, _ := c.callTool("export", obj{"format": tc.format, "path": file, "params": guard}); !bad {
				t.Fatal("accepted stale guard")
			}
			if err = s.ExportPath("step-exact", file); err == nil {
				t.Fatal("incorrect suffix")
			}
			if b, err := os.ReadFile(file); err != nil || !bytes.Equal(b, original) {
				t.Fatal("changed previous file", err)
			}
		})
	}
}

func TestMCPInferAssemblyFeatures(t *testing.T) {
	requireOCCT(t)
	// Only the first cylinder is rotational. A displaced rim point on the
	// second is deliberately much too far away to be chord subdivision.
	const n = 64
	m := cad.NewMesh()
	for _, z := range []float64{0, 20} {
		for i := 0; i < n; i++ {
			angle := 2 * math.Pi * float64(i) / n
			m.Verts = append(m.Verts, cad.V3(5*math.Cos(angle), 5*math.Sin(angle), z))
		}
	}
	add := func(id cad.TopoID, a, b, c int) {
		m.Tris = append(m.Tris, cad.Tri{a, b, c})
		m.FaceIDs = append(m.FaceIDs, id)
	}
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		add("wall", i, j, j+n)
		add("wall", i, j+n, i+n)
	}
	for i := 1; i < n-1; i++ {
		add("base", 0, i+1, i)
	}
	for i := 1; i < n-1; i++ {
		add("top", n, i+n, i+n+1)
	}
	good, err := cad.NewImportedMesh("shaft", m)
	if err != nil {
		t.Fatal(err)
	}
	m.Verts[3].X += 1
	bad, err := cad.NewImportedMesh("dented", m)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := bad.InferFeatures(); d != nil {
		t.Fatal("dented mesh was treated as turned stock")
	}
	node := func(i int) cad.ImportedNode {
		return cad.ImportedNode{Pose: cad.IdentityPose(), Part: i, SolidWorks: &cad.SolidWorksInstance{MeshOnly: true}}
	}
	a, err := cad.NewImportedAssembly("test", []*cad.ImportedBody{good, bad}, []cad.ImportedNode{node(0), node(1)})
	if err != nil {
		t.Fatal(err)
	}
	data, err := cad.MarshalAssembly(a)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "stock.osa")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	state, err := s.OpenPath(file)
	if err != nil {
		t.Fatal(err)
	}
	client := referenceClient(t, s)
	type obj = map[string]any
	args := obj{"action": "infer_features", "docId": state.DocID, "revision": state.Revision + 1}
	if _, failed, _ := client.callTool("assembly", args); !failed {
		t.Fatal("accepted stale revision")
	}
	args["revision"] = state.Revision
	result := client.mustTool("assembly", args)
	if num(result, "inferredInstances") != 1 || num(result, "meshOnlyCount") != 1 || result["exactReady"] != false {
		t.Fatal(result)
	}
	before, err := s.SwitchTab(state.DocID)
	if err != nil || before.Dirty || before.ExactReadiness.MeshOnlyCount != 2 {
		t.Fatal("source changed", err)
	}
	args["revision"] = before.Revision
	args["params"] = obj{"inferredOnly": true}
	result = client.mustTool("assembly", args)
	if num(result, "inferredInstances") != 1 || num(result, "meshOnlyCount") != 0 || result["exactReady"] != true {
		t.Fatal(result)
	}
	view := s.State()
	part, err := s.OpenComponentPart(view.Assembly.Components[0].ID)
	if err != nil || len(part.Features) != 1 || len(part.Sketches) != 1 || !part.ExactReadiness.Ready {
		t.Fatal(err, part.Message)
	}
	f := s.ws.activeTab().partDoc.Features[0]
	edited, err := s.UpdateFeature(f.ID, FeatureInput{Kind: "revolve", SketchID: f.SketchID, Op: "boss", Axis: f.Axis, Angle: 180})
	if err != nil || !edited.ExactReadiness.Ready || math.Abs(edited.Volume/part.Volume-.5) > .005 {
		t.Fatal(err, edited.Message, edited.Volume, part.Volume)
	}
	if math.Abs(s.Undo().Volume-part.Volume) > .001 || math.Abs(s.Redo().Volume-edited.Volume) > .001 {
		t.Fatal("revolve undo/redo")
	}
	path := filepath.Join(t.TempDir(), "half.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(path)
	if err != nil || !reopened.ExactReadiness.Ready || math.Abs(reopened.Volume-edited.Volume) > .001 {
		t.Fatal(err, reopened.Volume)
	}
}

func TestMCPSolidWorksCachedAssembly(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	before := s.State()
	path := swCachedFixture(t, false)
	report := c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"reportOnly": true, "onlyIssues": true, "limit": 1}})
	if num(report, "cachedInstances") != 4 || report["cacheSource"] != "displayLists" || num(report, "missing") != 4 || num(report, "missingFileNames") != 1 || num(report, "loadedInstances") != 0 || report["more"] != true {
		t.Fatal(report)
	}
	for _, field := range []string{"positions", "indices", "normals", "transforms"} {
		if strings.Contains(fmt.Sprint(report), field) {
			t.Fatal("exposed preview geometry", field)
		}
	}
	for _, partial := range []bool{false, true} {
		if _, failed, _ := c.callTool("workspace", obj{"action": "open", "path": path, "params": obj{"allowPartial": partial}}); !failed {
			t.Fatal("opened cached geometry as solids")
		}
	}
	if after := s.State(); after.DocID != before.DocID || after.Revision != before.Revision {
		t.Fatal("changed active tab")
	}
	opened := c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"useCachedMeshes": true}})
	if num(opened["import"].(obj), "meshInstances") != 4 || opened["docType"] != "assembly" {
		t.Fatal(opened)
	}
}

func TestMCPSolidWorksSplitCache(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newDesktopSolid()
	c := referenceClient(t, s)
	path := swAssemblyFixture(t, t.TempDir(), swSplitFixture())
	open := func(params obj) obj {
		return c.mustTool("workspace", obj{"action": "open", "path": path, "params": params})
	}
	r := open(obj{"reportOnly": true, "limit": 1})
	if r["cacheSource"] != "faceTessellations" || num(r, "cachedInstances") != 2 || num(r, "missing") != 2 || r["more"] != true {
		t.Fatal(r)
	}
	mesh := open(obj{"useCachedMeshes": true, "skipInference": true})["import"].(obj)
	if mesh["cacheSource"] != "faceTessellations" || num(mesh, "meshInstances") != 2 || s.State().ExactReadiness.Ready {
		t.Fatal(mesh)
	}
	rebuilt := open(obj{"useCachedMeshes": true})["import"].(obj)
	state := s.State()
	if num(rebuilt, "inferredInstances") != 2 || !state.ExactReadiness.Ready || math.Abs(state.Volume-1600) > .01 || len(state.Assembly.Components) != 2 || state.Assembly.Components[1].Pose.Pos.Z != 30 {
		t.Fatal(rebuilt, state.Volume)
	}
	c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "boxes.step")})
}

func TestMCPSolidWorksEngineCache(t *testing.T) {
	file := os.Getenv("OPEN_SOLID_SW_ENGINE_ASM")
	if file == "" {
		t.Skip("set OPEN_SOLID_SW_ENGINE_ASM to EngineFinalAssembly.SLDASM")
	}
	checkSolidWorksAssemblyCache(t, file, "faceTessellations", 5, 10)
}

func TestMCPSolidWorksPumpCache(t *testing.T) {
	dir := os.Getenv("OPEN_SOLID_SW_PUMP_DIR")
	if dir == "" {
		t.Skip("set OPEN_SOLID_SW_PUMP_DIR to the folder containing Assembly pump.SLDASM")
	}
	checkSolidWorksAssemblyCache(t, filepath.Join(dir, "Assembly pump.SLDASM"), "displayLists", 7, 7)
}

func checkSolidWorksAssemblyCache(t *testing.T, file, cache string, inferred, meshes int) {
	t.Helper()
	requireOCCT(t)
	total := inferred + meshes
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, filepath.Base(file))
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	type obj = map[string]any
	s := newDesktopSolid()
	c := referenceClient(t, s)
	r := c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"useCachedMeshes": true}})["import"].(obj)
	if r["cacheSource"] != cache || num(r, "missing") != float64(total) || num(r, "cachedInstances") != float64(total) || num(r, "loadedDefinitions") != 0 || num(r, "inferredInstances") != float64(inferred) || num(r, "meshInstances") != float64(meshes) {
		t.Fatal(r)
	}
	before := s.State()
	saved := filepath.Join(dir, "recovered.osa")
	c.mustTool("workspace", obj{"action": "save", "path": saved})
	s = newDesktopSolid()
	c = referenceClient(t, s)
	c.mustTool("workspace", obj{"action": "open", "path": saved})
	state := s.State()
	if len(state.Assembly.Components) != total || len(before.Assembly.Components) != total || state.ExactReadiness.Ready || math.Abs(before.Volume-state.Volume) > 1e-6 {
		t.Fatal(state.Message, state.Volume)
	}
	for i, leaf := range state.Assembly.Components {
		original := before.Assembly.Components[i]
		if leaf.SolidWorks == nil || original.SolidWorks == nil || *leaf.SolidWorks != *original.SolidWorks {
			t.Fatal("source lost", i)
		}
		// Quaternions may be normalized again on load. Check the represented transform.
		want := original.Pose.ToMat4().M
		for k, value := range leaf.Pose.ToMat4().M {
			if !(math.Abs(value-want[k]) < 1e-10) {
				t.Fatal("placement changed", i, k, want[k], value)
			}
		}
	}
	out := filepath.Join(dir, "full.step")
	if _, failed, _ := c.callTool("export", obj{"format": "step-exact", "path": out}); !failed {
		t.Fatal("exported active mesh as a solid")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("unexpected whole-assembly output", err)
	}
	filtered := c.mustTool("assembly", obj{"action": "infer_features", "docId": state.DocID, "revision": state.Revision, "params": obj{"inferredOnly": true}})
	if num(filtered, "inferredInstances") != float64(inferred) || len(s.State().Assembly.Components) != inferred || num(filtered, "meshOnlyCount") != 0 || filtered["exactReady"] != true {
		t.Fatal(filtered)
	}
	exact := c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(dir, "inferred.step")})["exact"].(obj)
	model, readback := exact["model"].(obj), exact["readback"].(obj)
	if num(model, "solids") != float64(inferred) || num(readback, "solids") != float64(inferred) || math.Abs(num(model, "volume")-num(readback, "volume")) > 1e-5 {
		t.Fatal(exact)
	}
}

func TestMCPSolidWorksPumpMates(t *testing.T) {
	dir := os.Getenv("OPEN_SOLID_SW_PUMP_DIR")
	if dir == "" {
		t.Skip("set OPEN_SOLID_SW_PUMP_DIR to the folder containing Assembly pump.SLDASM with its parts")
	}
	requireSLDPRT(t)
	type obj = map[string]any
	s := newDesktopSolid()
	c := referenceClient(t, s)
	result := c.mustTool("workspace", obj{"action": "open", "path": filepath.Join(dir, "Assembly pump.SLDASM"), "params": obj{"recoverMates": true}})
	meta := result["import"].(obj)
	kinds := meta["indexedMateKinds"].(obj)
	ids := []int{36, 77, 83, 88, 110}
	if num(meta, "mateRecords") != 29 || num(kinds, "concentric") != 14 || num(kinds, "coincident") != 14 || num(kinds, "parallel") != 1 || num(meta, "mixedInstances") != 1 || num(meta, "loadedDefinitions") != 12 || num(meta, "loadedInstances") != 14 || num(result, "recoveredMateCount") != float64(len(ids)) {
		t.Fatal(result)
	}
	saved := filepath.Join(t.TempDir(), "pump.osa")
	c.mustTool("workspace", obj{"action": "save", "path": saved})
	c = referenceClient(t, newDesktopSolid())
	c.mustTool("workspace", obj{"action": "open", "path": saved})
	view := c.mustTool("assembly", obj{"action": "inspect", "limit": 32})
	rows := view["mates"].([]any)
	sources := meta["recoveredMates"].([]any)
	if len(rows) != len(ids) || len(sources) != len(ids) {
		t.Fatal(rows, sources)
	}
	for i, id := range ids {
		row, source := rows[i].(obj), sources[i].(obj)
		kind := "coincident"
		if id == 110 {
			kind = "parallel"
		}
		if num(source, "sourceId") != float64(id) || row["id"] != source["id"] || row["kind"] != kind || row["status"] != "satisfied" {
			t.Fatal(id, row, source)
		}
	}
	out := filepath.Join(t.TempDir(), "pump.step")
	if _, failed, _ := c.callTool("export", obj{"format": "step-exact", "path": out}); !failed {
		t.Fatal("export discarded independent surface")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("unexpected assembly file", err)
	}
	// The open sheet on the cover must not block exporting the motor on its
	// own. Its trimmed splines make the independent readback particularly slow.
	var motor string
	for _, v := range view["components"].([]any) {
		if comp := v.(obj); comp["name"] == "motor<1>" {
			motor = comp["id"].(string)
		}
	}
	if motor == "" {
		t.Fatal("missing motor after reopening pump")
	}
	c.mustTool("assembly", obj{"action": "open_part", "componentId": motor, "docId": view["docId"], "revision": view["revision"]})
	exact := c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "motor.step")})["exact"].(obj)
	for _, key := range []string{"model", "readback"} {
		m := exact[key].(obj)
		if num(m, "solids") != 6 || num(m, "faces") != 260 || math.Abs(num(m, "volume")-41303.94076) > 0.01 {
			t.Fatal(key, m)
		}
	}
}

func TestMCPSolidWorksEngineMates(t *testing.T) {
	path := os.Getenv("OPEN_SOLID_SW_ENGINE_ASM")
	if path == "" {
		t.Skip("set OPEN_SOLID_SW_ENGINE_ASM to EngineFinalAssembly.SLDASM with its six parts")
	}
	requireSLDPRT(t)
	type obj = map[string]any
	s := newDesktopSolid()
	c := referenceClient(t, s)
	open := func(params obj) obj {
		return c.mustTool("workspace", obj{"action": "open", "path": path, "params": params})
	}
	index := open(obj{"reportOnly": true, "limit": 1})
	kinds := index["indexedMateKinds"].(obj)
	if num(index, "mateRecords") != 30 || num(kinds, "concentric") != 15 || num(kinds, "coincident") != 6 || num(kinds, "width") != 9 || index["cacheSource"] != "faceTessellations" {
		t.Fatal(index)
	}
	result := open(obj{"recoverMates": true})
	meta := result["import"].(obj)
	// 40 duplicates 39. 52 and 71 have cylinder references but are not
	// concentric mates. 42 has repeated labels for coplanar faces.
	ids := []int{39, 41, 44, 45, 49, 50, 53, 54, 55, 68, 69, 72, 73, 74, 90, 91, 92, 93, 94, 95, 109, 110, 111, 112, 113, 114}
	if num(meta, "loadedDefinitions") != 6 || num(meta, "loadedInstances") != 15 || num(result, "recoveredMateCount") != float64(len(ids)) || result["fixed"] != true || meta["meshInstances"] != nil {
		t.Fatal(result)
	}
	rows := meta["recoveredMates"].([]any)
	before := s.State()
	if len(rows) != 12 || len(before.Assembly.Mates) != len(ids) || len(before.Assembly.Components) != 15 {
		t.Fatal(rows)
	}
	saved := filepath.Join(t.TempDir(), "engine.osa")
	c.mustTool("workspace", obj{"action": "save", "path": saved})
	s = newDesktopSolid()
	c = referenceClient(t, s)
	c.mustTool("workspace", obj{"action": "open", "path": saved})
	state := s.State()
	if len(state.Assembly.Mates) != len(ids) || len(state.Assembly.Components) != 15 || !state.ExactReadiness.Ready {
		t.Fatal(state.Message, state.ExactReadiness)
	}
	for i, component := range state.Assembly.Components {
		want := before.Assembly.Components[i].Pose.ToMat4().M
		for j, v := range component.Pose.ToMat4().M {
			if !component.Fixed || !(math.Abs(v-want[j]) < 1e-10) {
				t.Fatal("component moved", i, j)
			}
		}
	}
	inspected := c.mustTool("assembly", obj{"action": "inspect", "limit": 32})["mates"].([]any)
	if len(inspected) != len(ids) {
		t.Fatal(len(inspected))
	}
	for i, id := range ids {
		row, old, m := inspected[i].(obj), before.Assembly.Mates[i], state.Assembly.Mates[i]
		if i < len(rows) && (num(rows[i].(obj), "sourceId") != float64(id) || rows[i].(obj)["id"] != m.ID) {
			t.Fatal("unexpected source mate", id, rows[i])
		}
		kind := "concentric"
		switch id {
		case 39, 41, 45:
			kind = "coincident"
		case 50, 53, 69, 72, 91, 93, 110, 112:
			kind = "width"
			if m.RefC == nil || m.RefD == nil || old.RefC == nil || old.RefD == nil || m.RefC.TopoID == "" || m.RefD.TopoID == "" || m.RefC.TopoID != old.RefC.TopoID || m.RefD.TopoID != old.RefD.TopoID || m.RefA.ComponentID != m.RefC.ComponentID || m.RefB.ComponentID != m.RefD.ComponentID || m.RefA.TopoID == m.RefC.TopoID || m.RefB.TopoID == m.RefD.TopoID {
				t.Fatal("width support changed", id, m)
			}
			want := [2][2]cad.TopoID{{m.RefA.TopoID, m.RefC.TopoID}, {m.RefB.TopoID, m.RefD.TopoID}}
			if fmt.Sprint(row["widthFaces"]) != fmt.Sprint(want) {
				t.Fatal("wrong width faces", id, row, want)
			}
		}
		if row["id"] != m.ID || row["kind"] != kind || row["status"] != "satisfied" || m.Kind != kind || m.Status != "satisfied" || len(m.BrokenRefs) != 0 || m.Error != "" ||
			m.RefA.TopoID == "" || m.RefB.TopoID == "" || m.RefA.TopoID != old.RefA.TopoID || m.RefB.TopoID != old.RefB.TopoID || m.RefA.ComponentID != old.RefA.ComponentID || m.RefB.ComponentID != old.RefB.ComponentID {
			t.Fatal(id, row, m)
		}
	}
	c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "complete.step")})

	// A fixed assembly alone cannot prove that the recovered width constrains
	// motion. Float one pin and try the same axial move with and without it.
	pinIndex := slices.IndexFunc(state.Assembly.Components, func(p ComponentView) bool { return p.Name == "2.Piston Pin<1>" })
	widthIndex := slices.Index(ids, 50)
	if pinIndex < 0 || widthIndex < 0 {
		t.Fatal("missing piston pin or width")
	}
	pin := state.Assembly.Components[pinIndex]
	width := state.Assembly.Mates[widthIndex]
	if width.RefA.ComponentID != pin.ID && width.RefB.ComponentID != pin.ID {
		t.Fatal("source width 50 does not reference pin", width)
	}
	checkPin := func(z float64, dof int) {
		t.Helper()
		a := s.State().Assembly
		p := a.Components[pinIndex]
		if p.Fixed || p.ID != pin.ID || p.RemainingDOF != dof || !(p.Pose.Pos.Dist(pin.Pose.Pos.Add(cad.V3(0, 0, z))) < 1e-5) {
			t.Fatal("unexpected pin motion", p.Pose, p.RemainingDOF, z, dof)
		}
		for _, m := range a.Mates {
			if (m.RefA.ComponentID == pin.ID || m.RefB.ComponentID == pin.ID) && m.Status != "satisfied" {
				t.Fatal("pin mate not satisfied", m)
			}
		}
	}
	move := obj{"action": "move", "componentId": pin.ID, "delta": []float64{0, 0, 2}}
	c.mustTool("assembly", obj{"action": "fix", "componentId": pin.ID})
	c.mustTool("assembly", move)
	checkPin(0, 1)
	c.mustTool("assembly", obj{"action": "delete_mate", "mateId": width.ID})
	c.mustTool("assembly", move)
	checkPin(2, 2)
	for range 2 {
		c.mustTool("workspace", obj{"action": "undo"})
	}
	checkPin(0, 1)
	restored := c.mustTool("assembly", obj{"action": "inspect", "limit": 32})["mates"].([]any)
	if len(restored) != len(inspected) || !reflect.DeepEqual(restored[widthIndex], inspected[widthIndex]) {
		t.Fatal("undo changed the four pin references")
	}
}

// A second tessellation of the side is stored as a single display face
// with an intermediate ring. The native cylinder has no seam at that level.
func TestMCPSolidWorksOverlaidCylinder(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newDesktopSolid()
	c := referenceClient(t, s)
	path := swNestedDisplayFixture(t, append(swDisplayName("kit-1@sample/pin-1@kit"), swBandStrips()...))
	args := obj{"action": "open", "path": path, "params": obj{"useCachedMeshes": true}}
	result := c.mustTool("workspace", args)
	report := result["import"].(obj)
	if num(report, "inferredInstances") != 4 || num(report, "cylinderOverlays") != 4 || report["meshInstances"] != nil {
		t.Fatal(report)
	}
	state := s.State()
	view := c.mustTool("assembly", obj{"action": "inspect", "componentId": state.Assembly.Components[0].ID})
	leaf := view["leaves"].([]any)[0].(obj)
	if info := leaf["solidWorks"].(obj); info["cylinderOverlay"] != true || info["inferred"] != true {
		t.Fatal(leaf)
	}
	args["params"] = obj{"useCachedMeshes": true, "skipInference": true}
	report = c.mustTool("workspace", args)["import"].(obj)
	if num(report, "meshInstances") != 4 || report["cylinderOverlays"] != nil {
		t.Fatal("separated a skipped display", report)
	}
	state = s.State()
	fit := c.mustTool("assembly", obj{"action": "infer_features", "docId": state.DocID, "revision": state.Revision, "params": obj{"inferredOnly": true}})
	if num(fit, "cylinderOverlays") != 4 || fit["inferredOnly"] != true || fit["exactReady"] != true || strings.Contains(fmt.Sprint(fit), "positions") {
		t.Fatal(fit)
	}
}

func swNestedMeshFixture(t *testing.T, m *cad.Mesh) string {
	t.Helper()
	faces := map[cad.TopoID][]swTestFacet{}
	var order []cad.TopoID
	for i, tri := range m.Tris {
		id := m.FaceIDs[i]
		if len(faces[id]) == 0 {
			order = append(order, id)
		}
		faces[id] = append(faces[id], swTestFacet{m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]})
	}
	return swNestedDisplayFixture(t, append(swDisplayName("kit-1@sample/pin-1@kit"), swFaceStrips(faces, order)...))
}

func TestMCPSolidWorksTurnedBodies(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	z := cad.V3(0, 0, 1)
	m := cad.CylinderMesh(cad.Vec3{}, z, 4, 5, 48)
	other := cad.CylinderMesh(cad.V3(0, 0, 7), z, 2, 8, 48)
	for i := range other.FaceIDs {
		other.FaceIDs[i] = "b-" + other.FaceIDs[i]
	}
	m.Append(other)
	file := swNestedMeshFixture(t, m)
	s := newDesktopSolid()
	c := referenceClient(t, s)
	if c.mustTool("workspace", obj{"action": "status"})["solidWorksTurnPair"] != exchange.CanReadSolidWorksLocally() {
		t.Fatal("missing turn-pair capability")
	}
	args := obj{"action": "open", "path": file, "params": obj{"useCachedMeshes": true}}
	report := c.mustTool("workspace", args)["import"].(obj)
	if num(report, "inferredInstances") != 4 || num(report, "pairedTurnInstances") != 4 || report["meshInstances"] != nil {
		t.Fatal(report)
	}
	state := s.State()
	view := c.mustTool("assembly", obj{"action": "inspect", "componentId": state.Assembly.Components[0].ID})
	info := view["leaves"].([]any)[0].(obj)["solidWorks"].(obj)
	if num(info, "turnedBodies") != 2 || info["inferred"] != true {
		t.Fatal(info)
	}
	args["params"] = obj{"useCachedMeshes": true, "skipInference": true}
	report = c.mustTool("workspace", args)["import"].(obj)
	if num(report, "meshInstances") != 4 || report["pairedTurnInstances"] != nil {
		t.Fatal(report)
	}
	state = s.State()
	fit := c.mustTool("assembly", obj{"action": "infer_features", "docId": state.DocID, "revision": state.Revision, "params": obj{"inferredOnly": true}})
	if num(fit, "pairedTurnInstances") != 4 || fit["exactReady"] != true || strings.Contains(fmt.Sprint(fit), "positions") {
		t.Fatal(fit)
	}
}

func TestMCPSolidWorksFittedBearing(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	spec := cad.BearingFit{Balls: 8, HalfWidth: 4, InnerRadius: 5, OuterRadius: 11, EdgeRadius: .25, PitchRadius: 8, BallRadius: 1.55, GrooveRadius: 1.5, LeftOffset: 1, RightOffset: 1, Phase: .2}
	plan, err := spec.ExactPlan()
	if err != nil {
		t.Fatal(err)
	}
	original := cad.NewDocument()
	original.Imported, err = exchange.RebuildPart(plan)
	if err != nil {
		t.Fatal(err)
	}
	m := original.Rebuild().Bodies[0]
	file := swNestedMeshFixture(t, m)
	s := newDesktopSolid()
	c := referenceClient(t, s)
	r := c.mustTool("workspace", obj{"action": "open", "path": file, "params": obj{"useCachedMeshes": true}})
	report := r["import"].(obj)
	if num(report, "inferredInstances") != 4 || num(report, "fittedBearingInstances") != 4 || report["meshInstances"] != nil {
		t.Fatal(report)
	}
	state := s.State()
	view := c.mustTool("assembly", obj{"action": "inspect", "componentId": state.Assembly.Components[0].ID})
	leaf := view["leaves"].([]any)[0].(obj)
	if info := leaf["solidWorks"].(obj); num(info, "bearingBalls") != 8 || info["inferred"] != true {
		t.Fatal(leaf)
	}
	fit := c.mustTool("assembly", obj{"action": "infer_features", "docId": state.DocID, "revision": state.Revision, "params": obj{"inferredOnly": true}})
	if num(fit, "fittedBearingInstances") != 4 || fit["exactReady"] != true || fit["bearingGeometry"] != "singleSolid" || strings.Contains(fmt.Sprint(fit), "positions") {
		t.Fatal(fit)
	}
}

func TestMCPSolidWorksAutoInference(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newDesktopSolid()
	c := referenceClient(t, s)
	path := swNestedDisplayFixture(t, append(swDisplayBox("kit-1@sample/pin-1@kit", 4), swDisplayBox("kit-1@sample/pin-2@kit", 4)...))
	open := func(skip bool) obj {
		return c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"useCachedMeshes": true, "skipInference": skip}})
	}
	bad := c.rpc("tools/call", obj{"name": "workspace", "arguments": obj{"action": "open", "path": path, "params": obj{"skipInference": true}}})
	if bad.Error == nil || bad.Error.Code != -32602 || !strings.Contains(bad.Error.Message, "useCachedMeshes") {
		t.Fatal("accepted skipInference without cache")
	}
	raw := open(true)["import"].(obj)
	if num(raw, "meshInstances") != 4 || raw["inferredInstances"] != nil {
		t.Fatal(raw)
	}
	result := open(false)
	r := result["import"].(obj)
	if num(r, "inferredInstances") != 4 || r["meshInstances"] != nil || num(r, "missing") != 4 || num(r, "loadedInstances") != 0 {
		t.Fatal(result)
	}
	view := s.State()
	copy := c.mustTool("assembly", obj{"action": "infer_features", "docId": view.DocID, "revision": view.Revision, "params": obj{"inferredOnly": true}})
	if num(copy, "inferredInstances") != 4 || num(copy, "exactCount") != 4 || copy["exactReady"] != true {
		t.Fatal(copy)
	}
	view = s.State()
	root := c.mustTool("assembly", obj{"action": "inspect", "componentId": view.Assembly.Components[0].ID})
	leaf := root["leaves"].([]any)[0].(obj)
	if leaf["solidWorks"].(obj)["inferred"] != true || leaf["id"] != view.Assembly.Leaves[0].ID {
		t.Fatal("nested provenance or path unavailable", leaf)
	}
	args := obj{"action": "open_part", "componentId": leaf["id"], "docId": view.DocID, "revision": view.Revision + 1}
	if _, failed, _ := c.callTool("assembly", args); !failed {
		t.Fatal("stale open_part")
	}
	args["revision"] = view.Revision
	part := c.mustTool("assembly", args)
	if num(part, "features") != 1 || part["docType"] != "part" || part["exactReady"] != true || strings.Contains(fmt.Sprint(part), "positions") {
		t.Fatal(part)
	}
}

// Run with a locally supplied mixed SLDPRT in configuration 0 (e.g. the
// pump's upper part). No external CAD files are downloaded by the test.
func TestMCPSolidWorksMixedSource(t *testing.T) {
	file := os.Getenv("OPEN_SOLID_SW_MIXED_PART")
	if file == "" {
		t.Skip("set OPEN_SOLID_SW_MIXED_PART to a part containing both solids and sheets")
	}
	requireSLDPRT(t)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	path := swDistanceFixture(t, 4)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "cube.SLDPRT"), data, 0600); err != nil {
		t.Fatal(err)
	}
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	r := c.mustTool("workspace", obj{"action": "open", "path": path})
	meta := r["import"].(obj)
	if num(meta, "mixedInstances") != 2 || num(meta, "loadedInstances") != 2 || num(meta, "loadedDefinitions") != 1 || meta["meshInstances"] != nil {
		t.Fatal(r)
	}
	view := c.mustTool("assembly", obj{"action": "inspect"})
	components := view["components"].([]any)
	faces := num(components[0].(obj), "importedSurfaceFaces")
	if faces < 1 || num(components[1].(obj), "importedSurfaceFaces") != faces {
		t.Fatal(components)
	}
	out := filepath.Join(t.TempDir(), "assembly.step")
	if _, failed, _ := c.callTool("export", obj{"format": "step-exact", "path": out}); !failed {
		t.Fatal("assembly export discarded the sheets")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("unexpected assembly output", err)
	}
	if c.mustTool("workspace", obj{"action": "status"})["solidWorksMixedAssembly"] != true {
		t.Fatal("missing mixed assembly capability")
	}
	dst := filepath.Join(t.TempDir(), "assembly.SLDASM")
	exported := c.mustTool("export", obj{"format": "sldasm", "path": dst})
	exact := exported["exact"].(obj)
	model, check := exact["model"].(obj), exact["readback"].(obj)
	if exported["scope"] != "fixed instances with separate sheet bodies" || num(model, "surfaceFaces") != 2*faces ||
		num(check, "surfaceFaces") != 2*faces || num(check, "surfaceArea") <= 0 ||
		math.Abs(num(model, "surfaceArea")-num(check, "surfaceArea")) > num(model, "surfaceArea")*1e-5 {
		t.Fatal(exported)
	}
	other := referenceClient(t, newSolid())
	reopened := other.mustTool("workspace", obj{"action": "open", "path": dst})
	if num(reopened["import"].(obj), "mixedInstances") != 2 {
		t.Fatal(reopened)
	}
	part := c.mustTool("assembly", obj{"action": "open_part", "componentId": components[0].(obj)["id"], "docId": view["docId"], "revision": view["revision"]})
	if num(part, "importedSurfaceFaces") != faces || len(s.State().Surfaces) == 0 {
		t.Fatal(part)
	}
	c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "part.step")})
}

func TestMCPSolidWorksAssemblyMateRecovery(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	before := s.State()
	path := swDistanceFixture(t, 4)
	schema := c.mustTool("inspect", obj{"what": "schema", "kind": "sldasm"})
	if !strings.Contains(fmt.Sprint(schema), "recoverMates") || !strings.Contains(fmt.Sprint(schema), "mixedInstances") || !strings.Contains(fmt.Sprint(schema), "flexiblePlacements") || !strings.Contains(fmt.Sprint(schema), "centered width") {
		t.Fatal(schema)
	}
	report := c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"reportOnly": true, "limit": 1}})
	if num(report, "mateRecords") != 1 || num(report["indexedMateKinds"].(obj), "distance") != 1 || report["more"] != true || num(report, "loadedInstances") != 0 {
		t.Fatal(report)
	}
	for _, req := range []obj{
		{"action": "open", "path": path, "params": obj{"recoverMates": true, "reportOnly": true}},
		{"action": "open", "path": path, "params": obj{"recoverMates": true, "allowPartial": true}},
		{"action": "new", "params": obj{"recoverMates": true}},
	} {
		if failure := c.rpc("tools/call", obj{"name": "workspace", "arguments": req}); failure.Error == nil || failure.Error.Code != mcp.ErrCodeInvalidParams {
			t.Fatal("accepted incompatible import options", req)
		}
	}
	invalid := obj{"action": "open", "path": swDistanceFixture(t, 5), "params": obj{"recoverMates": true}}
	if _, bad, _ := c.callTool("workspace", invalid); !bad || s.State().DocID != before.DocID || s.State().Revision != before.Revision {
		t.Fatal("invalid reconstruction modified the workspace")
	}
	r := c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"recoverMates": true}})
	if num(r, "recoveredMateCount") != 1 || r["fixed"] != true || num(r["import"].(obj)["recoveredMates"].([]any)[0].(obj), "sourceId") != 42 || r["import"].(obj)["mixedInstances"] != nil || num(r["import"].(obj), "loadedDefinitions") != 1 {
		t.Fatal(r)
	}
	reopened := c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"recoverMates": true}})
	if reopened["importCacheHit"] != true || num(reopened["import"].(obj), "cachedDefinitions") != 1 || reopened["docId"] == r["docId"] || num(reopened, "recoveredMateCount") != 1 {
		t.Fatal(reopened)
	}
	m := c.mustTool("assembly", obj{"action": "inspect"})["mates"].([]any)[0].(obj)
	if m["status"] != "satisfied" || m["kind"] != "distance" || num(m, "value") != 4 {
		t.Fatal(m)
	}
	for kind, class := range map[string]string{"parallel": "moMateParallel", "perpendicular": "moMatePerpendicular"} {
		file := swPlaneMateFixture(t, class, 0, kind == "perpendicular")
		result := c.mustTool("workspace", obj{"action": "open", "path": file, "params": obj{"recoverMates": true}})
		summary := result["import"].(obj)
		if num(summary["indexedMateKinds"].(obj), kind) != 1 || summary["recoveredMates"].([]any)[0].(obj)["kind"] != kind {
			t.Fatal(result)
		}
	}
}

func TestMCPLocalSolidWorksReadOnly(t *testing.T) {
	requireSLDPRT(t)
	c := referenceClient(t, newSolid())
	status := c.mustTool("workspace", map[string]any{"action": "status"})
	if status["localSolidWorks"] != true || c.mustTool("inspect", status["solidWorksHelp"].(map[string]any))["kind"] != "sldprt" {
		t.Fatal("reader or help is missing")
	}
	path, err := filepath.Abs("node_modules/sldprt/samples/sw2022/C00_cube_10mm.SLDPRT")
	if err != nil {
		t.Fatal(err)
	}
	report := c.mustTool("workspace", map[string]any{"action": "open", "path": path, "params": map[string]any{"reportOnly": true}})
	cfg := report["configurations"].([]any)[0].(map[string]any)
	if cfg["partition"] != true {
		t.Fatal("missing saved SLDPRT configuration")
	}
	r := c.mustTool("workspace", map[string]any{"action": "open", "path": path, "params": map[string]any{"configurationId": cfg["id"]}})
	if r["importCacheHit"] != nil {
		t.Fatal("configuration report populated geometry cache")
	}
	data, _ := json.Marshal(r)
	if model := c.mustTool("inspect", r["nextInspect"].(map[string]any))["model"].(map[string]any); math.Abs(num(model, "volume")-1000) > 1e-5 {
		t.Fatal("import follow-up did not measure the newly opened solid")
	}
	if r["imported"].(map[string]any)["parasolid"] == nil || math.Abs(num(r, "volume")-1000) > 1e-5 || len(data) > 2200 {
		t.Fatalf("import summary %.600s", data)
	}
	for _, key := range []string{"archive", "vertices", "indices", "normals", "triangles"} {
		if bytes.Contains(data, []byte(`"`+key+`":[`)) || key == "archive" && bytes.Contains(data, []byte(`"archive":`)) {
			t.Fatalf("raw geometry %s", key)
		}
	}
	second := c.mustTool("workspace", map[string]any{"action": "open", "path": path, "params": map[string]any{"configurationId": cfg["id"], "sketchMode": "skip"}})
	if second["importCacheHit"] != true || second["docId"] == r["docId"] || second["inspectSketches"] != nil || second["volume"] != r["volume"] {
		t.Fatal("reopening the same configuration must apply the new sketch mode", second)
	}
	if active := c.mustTool("workspace", map[string]any{"action": "open", "path": path}); active["importCacheHit"] != nil || active["inspectSketches"] == nil {
		t.Fatal("automatic configuration selection reused an explicit selection", active)
	}
}

func TestMCPRepairBatchPreviewAndCommit(t *testing.T) {
	type obj = map[string]any
	s, id, top := staleSupportFixture(t)
	c := referenceClient(t, s)
	binding := c.mustTool("inspect", obj{"what": "references", "kind": "repair", "id": id})
	op := obj{"type": "manage_feature", "params": obj{"action": "repair", "featureId": id, "params": obj{"replacements": obj{"obsolete": top}}}}
	req := obj{"ops": []obj{op}, "docId": binding["docId"], "ifRevision": binding["revision"], "dryRun": true}
	c.mustTool("build_part", req)
	check := func(expected string) {
		t.Helper()
		a := c.mustTool("inspect", obj{"what": "references", "kind": "repair", "id": id})
		if a["bindings"].([]any)[0].(obj)["from"] != expected {
			t.Fatalf("expected %q got %v", expected, a)
		}
	}
	check("obsolete")
	req["dryRun"] = false
	c.mustTool("build_part", req)
	check(top)
	if _, bad, _ := c.callTool("build_part", req); !bad {
		t.Fatal("stale batch accepted")
	}
}

func TestMCPExactAndRepairRecipes(t *testing.T) {
	c := referenceClient(t, newSolid())
	for kind, tool := range map[string]string{"mass": "inspect", "exact": "inspect", "ellipse": "profile", "surfaceExtrude": "create_feature", "surfaceFill": "create_feature", "surfaceKnit": "create_feature", "thicken": "create_feature", "replaceFace": "create_feature", "history": "inspect", "torus": "create_primitive", "measure": "inspect", "surfaceExtend": "create_feature", "surfaceOffset": "create_feature", "surfaceUntrim": "create_feature", "moveFace": "create_feature", "deleteFace": "create_feature", "flexible": "assembly", "fastener": "assembly", "set_kernel": "workspace", "repair": "manage_feature", "diagnose": "sketch", "sldprt": "workspace", "rib": "create_feature", "dome": "create_feature", "wrap": "create_feature", "splitLine": "create_feature", "thread": "create_feature", "structuralMember": "create_feature", "weldmentTrim": "create_feature", "endCap": "create_feature", "gusset": "create_feature", "cut_list": "inspect", "weldment_profiles": "inspect", "helix": "ref_geom", "loft": "create_feature", "boundary": "create_feature", "fillet": "create_feature", "shell": "create_feature", "sheet": "create_feature", "flat": "inspect"} {
		r := c.mustTool("inspect", map[string]any{"what": "schema", "kind": kind})
		if r["tool"] != tool || r["kind"] != kind || !json.Valid([]byte(str(r, "example"))) {
			t.Fatalf("%s: %v", kind, r)
		}
	}
}

func TestMCPAdvancedSurfaceBatch(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	example := func(kind string) obj {
		t.Helper()
		schema := c.mustTool("inspect", obj{"what": "schema", "kind": kind})
		var out obj
		if err := json.Unmarshal([]byte(str(schema, "example")), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	a := example("surfaceBoundary")
	b := obj{"kind": "surfaceFill", "plane": "top", "profile": obj{"kind": "rect", "a": []int{20, 0}, "b": []int{30, 10}}}
	knit := example("surfaceKnit")
	op := func(v obj) obj { return obj{"type": "feature", "params": v} }
	ops := []obj{op(a), op(b), op(knit)}
	unchangedSketch(t, s, func() {
		for _, ids := range [][]string{{"$op1", "$op3"}, {"$op0", "$op1"}, {"$op1", "$op1"}} {
			if _, err, _ := c.callTool("build_part", obj{"ops": []obj{op(a), op(b), op(obj{"kind": "surfaceKnit", "surfaceIds": ids})}}); !err {
				t.Fatal(ids)
			}
		}
		// This four-line boundary used to be mesh-only. The new exact
		// recipe is also valid as the first child of an open knit.
		if exchange.Available() {
			c.mustTool("build_part", obj{"dryRun": true, "ops": ops, "requireExact": true})
		}
		trial := c.mustTool("build_part", obj{"dryRun": true, "ops": ops, "inspect": obj{"what": "surfaces"}})
		report := trial["inspection"].(obj)
		row := report["surfaces"].([]any)[0].(obj)
		if trial["check"].(obj)["valid"] != true || trial["check"].(obj)["watertight"] != false || trial["commitGuard"] == nil || num(report, "area") != 300 || num(report, "count") != 1 || num(row, "boundaryLength") != 80 || row["id"] != nil || row["surfaceIds"] != nil {
			t.Fatal(trial)
		}
		raw, _ := json.Marshal(trial)
		if len(raw) > 1600 || bytes.Contains(raw, []byte("vertices")) || bytes.Contains(raw, []byte("indices")) || bytes.Contains(raw, []byte("triangles")) {
			t.Fatal(string(raw))
		}
		t.Logf("surface batch trial + inspection %d bytes", len(raw))
	})
	result := c.mustTool("build_part", obj{"ops": ops})
	ids := result["createdIds"].([]any)
	if num(result["summary"].(obj), "surfaceArea") != 300 || num(result, "executed") != 3 {
		t.Fatal(result)
	}
	read := func(id any) obj {
		t.Helper()
		return c.mustTool("inspect", obj{"what": "surfaces", "id": id})["surfaces"].([]any)[0].(obj)
	}
	if read(ids[0])["consumedBy"] != ids[2] || !reflect.DeepEqual(read(ids[2])["surfaceIds"], ids[:2]) {
		t.Fatal(result)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if len(s.State().Features) != 0 || len(s.State().Sketches) != 0 {
		t.Fatal("undo left geometry behind")
	}
	c.mustTool("workspace", obj{"action": "redo"})
	if num(read(ids[2]), "area") != 300 {
		t.Fatal("redo changed area")
	}
	blend := example("surfaceBlend")
	out := c.mustTool("create_feature", blend)
	id := str(out, "createdId")
	before := read(id)
	if before["continuity"] != "G2" || num(before, "boundaryLoops") != 2 {
		t.Fatal(before)
	}
	c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"continuity": "G0"}})
	after := read(id)
	if after["continuity"] != "G0" || num(after, "area") >= num(before, "area") {
		t.Fatal(after, before)
	}
	unchangedSketch(t, s, func() {
		if _, fail, _ := c.callTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"continuity": "G3"}}); !fail {
			t.Fatal("bad blend accepted")
		}
	})
	// Failed op 1 must not alias op 2 in non-atomic mode.
	partial := c.mustTool("build_part", obj{"newPart": true, "rollbackOnError": false, "ops": []obj{op(knit), op(a), op(b), op(knit), op(obj{"kind": "surfaceKnit", "surfaceIds": []string{"$op2", "$op3"}})}})
	if num(partial, "executed") != 3 || len(partial["errors"].([]any)) != 2 || num(partial["summary"].(obj), "surfaceCount") != 1 {
		t.Fatal(partial)
	}
}

func TestMCPAdvancedSolidBatch(t *testing.T) {
	type obj = map[string]any
	box := obj{"type": "primitive", "kind": "box", "width": 40, "height": 30, "depth": 20}
	for _, tc := range []struct {
		name, key string
		feature   obj
		base      bool
		invalid   any
	}{
		{"shell", "faceThickness", obj{"kind": "shell", "faceFilter": "top", "thickness": 2, "faceThickness": obj{"bottom": 4}}, true, obj{"missing": 2}},
		{"fillet", "radiusMid", obj{"kind": "fillet", "filletType": "variable", "radiusStart": 1, "radiusMid": 3, "radiusEnd": 2, "edgeFilter": "vertical"}, true, -1},
		{"fillet", "radiusStations", obj{"kind": "fillet", "filletType": "variable", "radiusStations": []int{1, 2, 1, 3}, "edgeFilter": "vertical"}, true, []int{1, -1}},
		{"sweep", "endScale", obj{"kind": "sweep", "plane": "top", "profile": obj{"kind": "rect", "width": 4, "height": 4}, "pathPlane": "front", "pathProfile": obj{"kind": "line", "a": []int{0, 0}, "b": []int{0, 30}}, "twistDeg": 180, "endScale": 2}, false, -2},
		{"loft", "loftContinuity", obj{"kind": "loft", "loftContinuity": "curvature", "profiles": []obj{{"plane": "front", "profile": obj{"kind": "circle", "radius": 10}}, {"plane": "front", "offset": 25, "profile": obj{"kind": "circle", "radius": 5}}}}, false, "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			schema := c.mustTool("inspect", obj{"what": "schema", "kind": tc.name})
			if schema["optional"].(obj)[tc.key] == nil {
				t.Fatal(schema)
			}
			ops := []obj{}
			if tc.base {
				ops = append(ops, box)
			}
			ops = append(ops, obj{"type": "feature", "params": tc.feature})
			res := c.mustTool("build_part", obj{"ops": ops, "strict": true})
			if res["check"].(obj)["valid"] != true {
				t.Fatal(res)
			}
			volume := num(res["summary"].(obj), "volume")
			t.Logf("%s volume %.4f", tc.name, volume)
			if tc.name == "sweep" && math.Abs(volume-1120) > 1 {
				t.Fatal("unexpected twisted frustum volume", volume)
			}
			if tc.name == "shell" && math.Abs(volume-(40*30*20-36*26*16)) > 1e-4 {
				t.Fatal(volume)
			}
			id := res["createdIds"].([]any)[len(ops)-1]
			get := func() obj { return c.mustTool("manage_feature", obj{"action": "get", "featureId": id})["params"].(obj) }
			params := get()
			if tc.name != "shell" {
				want, _ := json.Marshal(tc.feature[tc.key])
				got, _ := json.Marshal(params[tc.key])
				if !bytes.Equal(got, want) {
					t.Fatal(params)
				}
			} else if overrides := params[tc.key].(obj); len(overrides) != 1 || overrides["bottom"] != nil {
				t.Fatal(params)
			}
			unchangedSketch(t, s, func() {
				if _, fail, _ := c.callTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{tc.key: tc.invalid}}); !fail {
					t.Fatal("invalid edit committed")
				}
			})
			if tc.name == "shell" {
				c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"faceThickness": obj{}}})
				if get()["faceThickness"] != nil {
					t.Fatal("stale thickness override")
				}
				c.mustTool("workspace", obj{"action": "undo"})
				if !reflect.DeepEqual(get()[tc.key], params[tc.key]) {
					t.Fatal("undo lost override")
				}
			}
		})
	}
}

func TestMCPAdvancedHeadlessAndGUIResults(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	changes := make(chan Snapshot, 3)
	s.setChangeObserver(func(snap Snapshot) { changes <- snap })
	args := obj{"kind": "surfaceFill", "params": obj{"profile": obj{"kind": "circle", "radius": 5}}}
	out := c.mustTool("create_feature", args)
	change := <-changes
	if !change.BodiesOmitted || len(change.Surfaces) != 0 || len(change.Sketches) != 0 || float64(change.Revision) != num(out, "revision") || change.DocID != out["docId"] {
		t.Fatal("headless published display data or wrong revision")
	}
	// The headless path must not interfere with a subsequent GUI attachment.
	live := make(chan Snapshot, 2)
	s.enableGUI(func(snap Snapshot) { live <- snap })
	if len((<-live).Surfaces) != 1 {
		t.Fatal("missing initial surface")
	}
	args["offset"] = 10
	out = c.mustTool("create_feature", args)
	snap := <-live
	if snap.BodiesOmitted || len(snap.Surfaces) != 2 || float64(snap.Revision) != num(out, "revision") || snap.Revision <= change.Revision {
		t.Fatal("GUI missed full snapshot")
	}
}

func TestMCPMergedBossContactAndGaps(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	base := obj{"type": "primitive", "params": obj{"kind": "box", "min": []float64{0, 0, 0}, "max": []float64{20, 8, 10}}}
	tower := obj{"type": "primitive", "params": obj{"kind": "box", "min": []float64{0, 8, 0}, "max": []float64{8, 20, 10}}}
	// The closing segment joins the tower along one edge while the foot
	// overlaps the base. The result is a single body with no open edges.
	ear := obj{"kind": "extrude", "plane": "front", "depth": 10, "merge": true, "profile": obj{"kind": "polyline", "points": [][]float64{{8, 16}, {20, 12}, {20, 4}, {12, 4}}}}
	args := obj{"newPart": true, "ops": []obj{base, tower, {"type": "feature", "params": ear}}}
	before := c.mustTool("inspect", obj{"what": "summary"})
	args["strict"] = true
	if _, failed, msg := c.callTool("build_part", args); !failed || !strings.Contains(msg, "non-manifold") || !strings.Contains(msg, "op[2]") {
		t.Fatalf("expected localized failure: %s", msg)
	}
	after := c.mustTool("inspect", obj{"what": "summary"})
	if before["docId"] != after["docId"] || before["revision"] != after["revision"] {
		t.Fatalf("strict batch changed document: %v", after)
	}
	args["strict"] = false
	args["dryRun"] = true
	trial := c.mustTool("build_part", args)
	check := trial["check"].(obj)
	if check["valid"] != false || check["watertight"] != false || num(check, "bodyCount") != 1 || num(check, "openEdges") != 0 || num(check, "nonManifoldEdges") < 1 || check["nonManifoldNear"] == nil || trial["commitGuard"] != nil {
		t.Fatalf("unchecked zero thickness: %+v", trial)
	}
	if !containsSubstr(stringSlice(trial["summary"].(obj)["warnings"]), "non-manifold") {
		t.Fatal(trial)
	}
	ear["profile"] = obj{"kind": "polyline", "points": [][]float64{{8, 16}, {20, 12}, {20, 4}, {8, 4}}}
	args["strict"] = true
	delete(args, "dryRun")
	fixed := c.mustTool("build_part", args)
	if fixed["check"].(obj)["valid"] != true || !s.CheckGeometry().Valid || math.Abs(num(fixed["summary"].(obj), "volume")-3280) > 1e-5 {
		t.Fatal(fixed)
	}
	rows := c.mustTool("inspect", obj{"what": "faces", "normal": []float64{0, 0, 1}})["faces"].([]any)
	ids := map[string]bool{}
	region := ""
	for _, r := range rows {
		f := r.(obj)
		if region == "" {
			region = str(f, "planarRegion")
		}
		if region == "" || region != str(f, "planarRegion") {
			t.Fatal(rows)
		}
		ids[str(f, "topoId")] = true
	}
	if len(ids) != 3 {
		t.Fatalf("lost support provenance %v", rows)
	}
}

func TestMCPMergeRejectsOverlappingBoundsWithoutContact(t *testing.T) {
	type obj = map[string]any
	c := referenceClient(t, newSolid())
	c.mustTool("create_primitive", obj{"kind": "cylinder", "radius": 10, "depth": 12})
	// The second cylinder is in the first one's bounding box corner.
	other := obj{"kind": "cylinder", "radius": 1, "center": []float64{9, 9}, "depth": 12, "merge": true, "strict": true}
	if _, failed, msg := c.callTool("create_primitive", other); !failed || !strings.Contains(msg, "bodyCount increased") {
		t.Fatalf("false merge: %s", msg)
	}
	other["strict"] = false
	if got := c.mustTool("create_primitive", other); num(got, "bodyCount") != 2 || !containsSubstr(stringSlice(got["warnings"]), "merge=true") {
		t.Fatal(got)
	}
}

func TestMCPPartNamingAndSave(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	for i := 0; i < 3; i++ {
		doc := c.mustTool("workspace", map[string]any{"action": "new", "docKind": "part"})
		if doc["title"] != "*零件" || s.ws.activeTab().saveSuggestion() != "" || s.State().Dirty {
			t.Fatalf("unexpected unnamed document: %v", doc)
		}
		c.mustTool("workspace", map[string]any{"action": "close", "docId": doc["docId"]})
	}
	if got := s.ListOpenDocs(); len(got) != 1 || got[0].Title != "*零件" {
		t.Fatalf("initial tab: %v", got)
	}
	dir := t.TempDir()
	for _, name := range []string{"*零件.osd", ".osd", "   .osd"} {
		path := filepath.Join(dir, name)
		if _, failed, _ := c.callTool("workspace", map[string]any{"action": "save", "path": path}); !failed {
			t.Fatalf("accepted placeholder path %q", name)
		}
		// Windows rejects "*" in Stat itself. Inspect the valid parent
		// directory to catch writes under the original or a sanitized name.
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.State().Path; len(entries) != 0 || got != "" {
			t.Fatalf("rejected save %q left files %v or tab path %q", name, entries, got)
		}
	}
	c.mustTool("create_primitive", map[string]any{"kind": "box", "width": 8, "height": 10, "depth": 2})
	path := filepath.Join(dir, "支板.osd")
	s.saveDisk.Lock()
	_, busy, _ := c.callTool("workspace", map[string]any{"action": "save", "path": path})
	s.saveDisk.Unlock()
	if !busy || s.State().Path != "" {
		t.Fatal("overlapping save did not return an error")
	}
	c.mustTool("workspace", map[string]any{"action": "save", "path": path})
	if s.Undo().Title != "支板" || s.Redo().Title != "支板" {
		t.Fatal("history restored the unnamed placeholder")
	}
	c.mustTool("workspace", map[string]any{"action": "new", "replace": true, "title": "  零件1  "})
	if got := s.ws.activeTab().saveSuggestion(); got != "零件1" {
		t.Fatalf("explicit name lost: %q", got)
	}
	c.mustTool("build_part", map[string]any{"newPart": true, "title": "  套筒  ", "ops": []any{
		map[string]any{"type": "primitive", "params": map[string]any{"kind": "cylinder", "radius": 5, "depth": 8}},
	}})
	if got := s.ws.activeTab().saveSuggestion(); got != "套筒" {
		t.Fatalf("batch name lost: %q", got)
	}
	doc := c.mustTool("workspace", map[string]any{"action": "open", "path": path})
	if doc["title"] != "支板" || s.State().Dirty || s.State().Volume != 160 {
		t.Fatalf("saved part did not reopen correctly: %v", doc)
	}
}

func TestMCPSolidWorksDetachedSketches(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	open := func(path, mode string) obj {
		file, err := filepath.Abs(filepath.Join("node_modules/sldprt/samples", path))
		if err != nil {
			t.Fatal(err)
		}
		return obj{"action": "open", "path": file, "params": obj{"sketchMode": mode}}
	}
	const part = "sw2022/C04_cube_hole_5mm.SLDPRT"
	r := c.mustTool("workspace", open(part, "require"))
	p := r["imported"].(obj)["parasolid"].(obj)
	if p["sketchStatus"] != "geometry" || num(p, "sketchesRecovered") != 2 {
		t.Fatal(p)
	}
	next := r["inspectSketches"].(obj)
	list := c.mustTool("inspect", next)
	rows := list["sketches"].([]any)
	if len(rows) != 2 {
		t.Fatal(list)
	}
	sk := rows[1].(obj)
	if sk["source"] != "sldprt" || sk["hidden"] != true || sk["detached"] != true {
		t.Fatal(sk)
	}
	next["sketchId"] = sk["id"]
	detail := c.mustTool("inspect", next)["sketches"].([]any)[0].(obj)
	if num(detail, "entityCount") != 1 || detail["planeXDir"] == nil {
		t.Fatal(detail)
	}
	before := s.State()
	noIndex := open(part, "require")
	noIndex["path"] = legacyPart(t, "index")
	for _, bad := range []obj{open(part, "typo"), noIndex} {
		if _, failed, _ := c.callTool("workspace", bad); !failed {
			t.Fatal("unsafe import", bad)
		}
		after := s.State()
		if after.DocID != before.DocID || after.Revision != before.Revision || len(after.Tabs) != len(before.Tabs) {
			t.Fatal("failed mode changed tabs")
		}
	}
	skip := c.mustTool("workspace", open(part, "skip"))
	if skip["inspectSketches"] != nil || skip["imported"].(obj)["parasolid"].(obj)["sketchStatus"] != "skipped" || len(s.State().Sketches) != 0 {
		t.Fatal(skip)
	}
	for _, args := range []obj{next, r["nextInspect"].(obj)} {
		if _, bad, _ := c.callTool("inspect", args); !bad {
			t.Fatal("stale followup returned a different tab")
		}
	}
}

func TestMCPNurbsProbeAndTransactionalEdit(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	example := func(kind string) obj {
		t.Helper()
		schema := c.mustTool("inspect", obj{"what": "schema", "kind": kind})
		var out obj
		if err := json.Unmarshal([]byte(str(schema, "example")), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	create := example("surfaceNurbs")
	probe := example("surfaces")
	ops := []obj{{"type": "feature", "params": create}}
	trial := obj{"dryRun": true, "ops": ops, "inspect": probe, "requireExact": exchange.Available()}
	check := func(r obj) {
		t.Helper()
		q := r["evaluation"].(obj)
		p := q["point"].(obj)
		row := r["surfaces"].([]any)[0].(obj)
		if num(r, "patchCount") != 1 || num(r, "patch") != 0 || math.Abs(num(q, "meanCurvature")+1./16) > 1e-11 || math.Abs(num(q, "gaussianCurvature")) > 1e-11 ||
			math.Abs(num(p, "x")-4*math.Sqrt2) > 1e-10 || math.Abs(num(p, "y")-4*math.Sqrt2) > 1e-10 || math.Abs(num(p, "z")-6) > 1e-10 ||
			num(row, "degreeU") != 2 || num(row, "countU") != 3 || num(row, "countV") != 2 {
			t.Fatalf("invalid probe %v", r)
		}
	}
	compact := func(v obj) {
		t.Helper()
		raw, _ := json.Marshal(v)
		for _, key := range []string{"points", "vertices", "indices", "triangles", "normals", "net", "poles"} {
			if bytes.Contains(raw, []byte(`"`+key+`":`)) || len(raw) > 2450 {
				t.Fatalf("large or raw response (%d bytes) %.450s", len(raw), raw)
			}
		}
	}
	preview := c.mustTool("build_part", trial)
	compact(preview)
	check(preview["inspection"].(obj))
	if len(s.State().Features) != 0 {
		t.Fatal("preview was committed")
	}
	guard := preview["commitGuard"].(obj)
	r := c.mustTool("build_part", obj{"ops": ops, "ifRevision": guard["ifRevision"], "docId": guard["docId"], "requireExact": exchange.Available()})
	compact(r)
	id := r["createdIds"].([]any)[0]
	probe["id"] = id
	a := c.mustTool("inspect", probe)
	check(a)
	compact(a)
	if len(s.State().Sketches) != 0 {
		t.Fatal("unexpected hidden sketch")
	}
	get := func() []any {
		t.Helper()
		p := c.mustTool("inspect", obj{"what": "surfaces", "id": id, "params": obj{"pole": []int{1, 0}}})
		compact(p)
		return p["pole"].(obj)["point"].([]any)
	}
	edit := func(u, v int, p ...float64) obj {
		return obj{"action": "update", "featureId": id, "params": obj{"pole": obj{"u": u, "v": v, "point": p}}}
	}
	detail := c.mustTool("manage_feature", obj{"action": "get", "featureId": id})
	compact(detail)
	if num(detail["params"].(obj), "countV") != 2 || c.mustTool("inspect", detail["nextInspect"].(obj))["pole"] == nil {
		t.Fatal(detail)
	}
	before := get()
	if len(before) != 4 || before[3] != math.Sqrt(.5) {
		t.Fatal(before)
	}
	unchangedSketch(t, s, func() {
		for _, q := range []obj{edit(-1, 0, 1, 2, 3), edit(1, 0, 1, 2), edit(1, 2, 1, 2, 3)} {
			failure := c.rpc("tools/call", obj{"name": "manage_feature", "arguments": q})
			if failure.Error == nil || failure.Error.Code != mcp.ErrCodeInvalidParams {
				t.Fatal("bad pole indices accepted", q)
			}
		}
		for _, q := range []obj{edit(1, 0, 1, 2, 3, -1), {"action": "update", "featureId": id, "params": obj{"net": obj{"degreeU": 2}}}} {
			if _, bad, _ := c.callTool("manage_feature", q); !bad {
				t.Fatal("accepted invalid edit", q)
			}
		}
		for _, q := range []obj{{"uv": []int{-1, 0}}, {"patch": 1, "uv": []int{0, 1}}, {"pole": []int{1, 0}, "uv": []int{0, 1}}, {"pole": []int{3, 0}}, {"patch": 0}} {
			if _, bad, _ := c.callTool("inspect", obj{"what": "surfaces", "id": id, "params": q}); !bad {
				t.Fatal(q)
			}
		}
		if _, bad, _ := c.callTool("inspect", obj{"what": "surfaces", "docId": "other"}); !bad {
			t.Fatal("wrong document accepted")
		}
		if _, bad, _ := c.callTool("create_feature", obj{"kind": "surfaceNurbs", "params": create["params"], "plane": "top"}); !bad {
			t.Fatal("ignored support")
		}
	})
	compact(c.mustTool("manage_feature", edit(1, 0, 8, 8, 1)))
	after := get()
	if len(after) != 4 || after[3] != before[3] || after[2] != 1. {
		t.Fatal(after)
	}
	if _, bad, _ := c.callTool("inspect", obj{"what": "surfaces", "ifRevision": a["revision"]}); !bad {
		t.Fatal("stale revision accepted")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if !reflect.DeepEqual(get(), before) {
		t.Fatal("undo lost original weight")
	}
	check(c.mustTool("inspect", probe))
	c.mustTool("workspace", obj{"action": "redo"})
	if !reflect.DeepEqual(get(), after) {
		t.Fatal("redo lost edited pole")
	}
	c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": create["params"]})
	check(c.mustTool("inspect", probe))
	c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"insertKnot": obj{"axis": "U", "knot": .5}}})
	refined := c.mustTool("inspect", probe)
	if num(refined["surfaces"].([]any)[0].(obj), "countU") != 4 || !reflect.DeepEqual(refined["uv"], a["uv"]) || math.Abs(num(refined["evaluation"].(obj), "meanCurvature")+1./16) > 1e-11 {
		t.Fatal(refined)
	}
}

func TestMCPNurbsStandaloneAndBlendQueries(t *testing.T) {
	type obj = map[string]any
	c := referenceClient(t, newSolid())
	for _, kind := range []string{"surfaceNurbs", "surfaceBoundary", "surfaceBlend"} {
		schema := c.mustTool("inspect", obj{"what": "schema", "kind": kind})
		var op obj
		if err := json.Unmarshal([]byte(str(schema, "example")), &op); err != nil {
			t.Fatal(err)
		}
		result := c.mustTool("create_feature", op)
		p := c.mustTool("inspect", obj{"what": "surfaces", "id": result["createdId"], "params": obj{"uv": []float64{.25, .5}}})
		if p["evaluation"] == nil || kind == "surfaceBlend" && num(p, "patchCount") != 4 {
			t.Fatal(p)
		}
	}
	if _, bad, _ := c.callTool("inspect", obj{"what": "surfaces", "params": obj{"uv": []int{0, 0}}}); !bad {
		t.Fatal("ambiguous query accepted")
	}
}

func TestMCPCylinderRoots(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	data, err := os.ReadFile("testdata/advanced/root-fillet.json")
	if err != nil {
		t.Fatal(err)
	}
	var batch obj
	if err := json.Unmarshal(data, &batch); err != nil {
		t.Fatal(err)
	}
	ops := batch["ops"].([]any)
	c.mustTool("build_part", obj{"newPart": true, "ops": ops[:2], "strict": true})
	edges := c.mustTool("inspect", obj{"what": "edges", "limit": 100})["edges"].([]any)
	var picks []string
	for _, raw := range edges {
		row := raw.(obj)
		if row["cylinderRoot"] == true {
			if row["kind"] != "line" || row["convex"] != false || row["problem"] != nil {
				t.Fatal(row)
			}
			picks = append(picks, str(row, "topoId"))
		}
	}
	if len(picks) != 2 {
		t.Fatalf("expected two roots, got %v", picks)
	}
	prior := c.mustTool("inspect", obj{"what": "summary"})
	for _, p := range []obj{
		{"kind": "fillet", "edgeFilter": "cylinderRoot", "radius": 1000},
		{"kind": "fillet", "edgeFilter": "cylinderRoot", "radius": 6, "edgeTopoIds": picks},
		{"kind": "chamfer", "edgeFilter": "cylinderRoot", "distance": 1},
	} {
		if _, bad, why := c.callTool("create_feature", p); !bad {
			t.Fatalf("invalid %v accepted, %s", p, why)
		}
	}
	if num(c.mustTool("inspect", obj{"what": "summary"}), "revision") != num(prior, "revision") {
		t.Fatal("rejection changed revision")
	}
	preview := c.mustTool("build_part", obj{"dryRun": true, "ops": ops[2:], "strict": true})
	if preview["ok"] != true || preview["committed"] != false {
		t.Fatal(preview)
	}
	add := c.mustTool("create_feature", obj{"kind": "fillet", "radius": 6, "edgeFilter": "cylinderRoot", "strict": true})
	if num(add, "deltaVolume") <= 0 || num(add, "bodyCount") != 1 {
		t.Fatal(add)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	single := c.mustTool("create_feature", obj{"kind": "fillet", "radius": 6, "edgeTopoIds": picks[:1]})
	if math.Abs(num(add, "deltaVolume")-2*num(single, "deltaVolume")) > .01 {
		t.Fatal(single)
	}
}

func TestMCPExactCylinderRoots(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	c := referenceClient(t, s)
	data, err := os.ReadFile("testdata/advanced/root-fillet.json")
	if err != nil {
		t.Fatal(err)
	}
	var batch map[string]any
	if err := json.Unmarshal(data, &batch); err != nil {
		t.Fatal(err)
	}
	c.mustTool("build_part", batch)
	initial, err := s.InspectExact()
	if err != nil || initial.Model.Solids != 1 || initial.Model.Shells != 1 {
		t.Fatal(initial.Model, err)
	}
	current := s.State()
	f := current.Features[len(current.Features)-1]
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": f.ID, "params": map[string]any{"radius": 4}})
	reduced, err := s.InspectExact()
	if err != nil || reduced.Model.Volume >= initial.Model.Volume {
		t.Fatal(reduced.Model, err)
	}
	s.Undo()
	restored, err := s.InspectExact()
	if err != nil || math.Abs(restored.Model.Volume-initial.Model.Volume) > 1e-5 {
		t.Fatal(restored.Model, err)
	}
}

func TestMCPCompareOpenParts(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	part := func(x int) obj {
		c.mustTool("workspace", obj{"action": "new", "docKind": "part"})
		c.mustTool("create_primitive", obj{"kind": "box", "min": []int{-24, -12, 0}, "max": []int{24, 12, 8}})
		c.mustTool("create_primitive", obj{"kind": "cylinder", "op": "cut", "from": []int{x, 0, -1}, "to": []int{x, 0, 9}, "radius": 3})
		return c.mustTool("workspace", obj{"action": "status"})
	}
	ref, active := part(-10), part(10)
	aid, rid := str(active, "activeDocId"), str(ref, "activeDocId")
	rev := int(num(ref, "revision"))
	if aid == "" || rid == "" || aid == rid {
		t.Fatal(active)
	}
	for _, params := range []obj{{}, {"referenceDocId": aid}, {"referenceDocId": "invalid"}, {"referenceDocId": rid, "referenceRevision": rev + 99}} {
		if _, bad, _ := c.callTool("inspect", obj{"what": "compare", "params": params}); !bad {
			t.Fatal("accepted", params)
		}
	}
	t.Run("OCCT", func(t *testing.T) {
		requireOCCT(t)
		got := c.mustTool("inspect", obj{"what": "compare", "params": obj{"referenceDocId": rid, "referenceRevision": rev}})
		if got["docId"] != aid || got["referenceDocId"] != rid || num(got, "revision") != num(active, "revision") {
			t.Fatal(got)
		}
		diff := got["comparison"].(obj)
		if diff["match"] != false || math.Abs(num(diff["reference"].(obj), "volume")-num(diff["candidate"].(obj), "volume")) > 1.e-6 {
			t.Fatal(diff)
		}
		for key, x := range map[string]float64{"extra": -10, "missing": 10} {
			res := diff[key].(obj)
			if math.Abs(num(res, "volume")-72*math.Pi) > 1e-5 || math.Abs(num(res["center"].(obj), "x")-x) > 1e-6 {
				t.Fatal(key, res)
			}
		}
		if status := c.mustTool("workspace", obj{"action": "status"}); num(status, "revision") != num(active, "revision") || status["activeDocId"] != aid {
			t.Fatal(status)
		}
	})
	a := &mcpAdapter{svc: s}
	pair, failure := a.comparePlans(mcpInspectArgs{ReferenceDocID: rid})
	if failure != nil {
		t.Fatal(failure)
	}
	c.mustTool("workspace", obj{"action": "switch", "docId": rid})
	if !a.comparisonResult(pair, exchange.PartDifference{}).IsError {
		t.Fatal("published to a different active tab")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("workspace", obj{"action": "switch", "docId": aid})
	if !a.comparisonResult(pair, exchange.PartDifference{}).IsError {
		t.Fatal("published a stale comparison")
	}
}

func TestMCPGeometricSelection(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "min": []int{-24, -12, 0}, "max": []int{24, 12, 8}})
	var last obj
	for _, x := range []int{-10, 10} {
		last = c.mustTool("create_primitive", obj{"kind": "cylinder", "op": "cut", "from": []int{x, 0, -1}, "to": []int{x, 0, 9}, "radius": 3})
	}
	query := func(kind string, p obj) obj { return obj{"what": "select", "kind": kind, "params": p} }
	one := func(kind string, p obj) obj {
		t.Helper()
		p["mode"] = "one"
		r := c.mustTool("inspect", query(kind, p))
		if num(r, "total") != 1 || str(r, "topoId") == "" || num(r, "revision") != num(last, "revision") {
			t.Fatal(r)
		}
		row := r["matches"].([]any)[0].(obj)
		if row["topoId"] != r["topoId"] || row["problem"] != nil {
			t.Fatal(row)
		}
		return row
	}
	filter := obj{"geometry": "cylinder", "radius": 3, "axis": []int{0, 0, -1}, "limit": 1, "mode": "one"}
	got, bad, reason := c.callTool("inspect", query("face", filter))
	if !bad || got["error"] != "ambiguous_selection" {
		t.Fatalf("should reject ambiguous selection %v %s", got, reason)
	}
	detail := got["detail"].(obj)
	if num(detail, "total") != 2 || num(detail, "count") != 1 || detail["topoId"] != nil {
		t.Fatal(detail)
	}
	next := detail["nextInspect"].(obj)
	page := c.mustTool("inspect", next)
	if num(page, "start") != 1 || num(page, "count") != 1 || page["matches"].([]any)[0].(obj)["topoId"] == detail["matches"].([]any)[0].(obj)["topoId"] {
		t.Fatal(page)
	}
	filter["axisPoint"] = []int{10, 0, 0}
	hole := one("face", filter)
	if hole["featureId"] != last["createdId"] || math.Abs(num(hole, "radius")-3) > 1e-9 {
		t.Fatal(hole, last)
	}
	top := one("face", obj{"furthest": []int{0, 0, 1}})
	if top["geometry"] != "plane" || math.Abs(num(top, "reach")-8) > 1e-7 {
		t.Fatal(top)
	}
	flat := one("face", obj{"normal": []int{0, 0, 2}, "area": obj{"min": 1000}, "adjacentTo": []any{hole["topoId"]}})
	if flat["topoId"] != top["topoId"] {
		t.Fatal(flat)
	}
	rim := one("edge", obj{"geometry": "circular", "adjacentTo": []any{top["topoId"], hole["topoId"]}, "length": obj{"min": 18, "max": 19}})
	if rim["geometry"] != "circle" || math.Abs(num(rim, "length")-6*math.Pi) > 1e-6 {
		t.Fatal(rim)
	}
	fromFeature := one("edge", obj{"geometry": "circle", "featureId": last["createdId"], "furthest": []int{0, 0, 1}})
	if fromFeature["topoId"] != rim["topoId"] {
		t.Fatal(fromFeature)
	}
	all := c.mustTool("inspect", query("edge", obj{"geometry": "line", "length": 8, "axis": []int{0, 0, -1}}))
	if num(all, "total") != 4 {
		t.Fatal(all)
	}
	if empty := c.mustTool("inspect", query("face", obj{"radius": 20})); num(empty, "total") != 0 {
		t.Fatal(empty)
	}
	for _, p := range []obj{
		{"raddius": 3}, {"Radius": 3}, {"axis": []any{nil, 1, 0}}, {"axis": []int{0, 0, 0}}, {"axisPoint": []int{0, 1}}, {"normal": []int{0, 0, 1}, "angleTolerance": 48},
		{"length": 1}, {"bodyIndex": 3}, {"radius": obj{"max": 1, "min": 2}}, {"adjacentTo": []string{"missing"}}, {"geometry": "line"},
		{"mode": "one", "radius": 9}, {"mode": "one", "start": 1}, {"radius": nil}, {"kind": "edge"},
	} {
		if _, bad, _ := c.callTool("inspect", query("face", p)); !bad {
			t.Fatalf("invalid query accepted %+v", p)
		}
	}
	if status := c.mustTool("workspace", obj{"action": "status"}); num(status, "revision") != num(last, "revision") {
		t.Fatal("selection changed active document")
	}
	c.mustTool("create_feature", obj{"kind": "chamfer", "edgeTopoIds": []any{rim["topoId"]}, "distance": .5, "docId": page["docId"], "ifRevision": page["revision"]})
	if _, bad, why := c.callTool("inspect", next); !bad || !strings.Contains(why, "revision_conflict") {
		t.Fatal("stale page accepted", why)
	}
}

func TestMCPThinRingParameters(t *testing.T) {
	type obj = map[string]any
	c := referenceClient(t, newSolid())
	r := c.mustTool("create_feature", obj{"kind": "extrude", "depth": 8, "profile": obj{"kind": "circle", "radius": 10},
		"params": obj{"thin": true, "thinType": "reverse", "thinThickness": 2, "both": true, "depth2": 3, "reverse": true}})
	get := func() obj {
		return c.mustTool("inspect", obj{"what": "features", "featureId": r["createdId"]})["features"].([]any)[0].(obj)
	}
	f := get()
	if f["thin"] != true || f["thinType"] != "reverse" || num(f, "thinThickness") != 2 || f["both"] != true || f["reverse"] != true || num(f, "depth2") != 3 {
		t.Fatal(f)
	}
	c.mustTool("manage_feature", obj{"action": "update", "featureId": f["id"], "params": obj{"thinThickness": 1, "thinType": "one"}})
	if f := get(); f["thinType"] != "one" || num(f, "thinThickness") != 1 || num(f, "depth") != 8 || num(f, "depth2") != 3 {
		t.Fatal(f)
	}
}

// Optional replay of both native 14000 thin-wall directions in the pump set.
func TestMCPSolidWorksThinRings(t *testing.T) {
	dir := os.Getenv("OPEN_SOLID_SW_PUMP_DIR")
	if dir == "" {
		t.Skip("set OPEN_SOLID_SW_PUMP_DIR to the directory containing Wassel and Warsel")
	}
	requireSLDPRT(t)
	type obj = map[string]any
	for _, tc := range []struct {
		name, side            string
		diameter, wall, depth float64
	}{{"Wassel", "reverse", 9, 1.9, .7}, {"Warsel", "one", 20, 1.5, 3.5}} {
		t.Run(tc.name, func(t *testing.T) {
			c := referenceClient(t, newSolid())
			got := c.mustTool("workspace", obj{"action": "open", "path": filepath.Join(dir, tc.name+".SLDPRT"), "params": obj{"sketchMode": "rebuild"}})
			info := got["reconstruction"].(obj)
			if num(info["parasolid"].(obj), "drivingDimensions") != 1 || info["directionVerifiedSteps"] != nil || got["requireExact"] != true {
				t.Fatal(got)
			}
			path := filepath.Join(t.TempDir(), tc.name+".osd")
			c.mustTool("workspace", obj{"action": "save", "path": path})
			// Reload with a fresh workspace so no in-memory source is available.
			c = referenceClient(t, newSolid())
			c.mustTool("workspace", obj{"action": "open", "path": path})
			f := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
			if f["reconstructedFrom"].(obj)["rule"] != "thinRing" || f["thinType"] != tc.side || num(f, "thinThickness") != tc.wall || num(f, "depth") != tc.depth {
				t.Fatal(f)
			}
			check := func(diameter, wall, depth float64) {
				t.Helper()
				outer := diameter / 2
				if tc.side == "one" {
					outer += wall
				}
				want := math.Pi * wall * (2*outer - wall) * depth
				m := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
				if num(m, "solids") != 1 || math.Abs(num(m, "volume")-want) > 1e-5 {
					t.Fatal("ring volume", m, want)
				}
			}
			check(tc.diameter, tc.wall, tc.depth)
			c.mustTool("sketch", obj{"action": "update_dimension", "sketchId": f["sketchId"], "params": obj{"sourceDimension": "D1", "value": tc.diameter + 2}})
			check(tc.diameter+2, tc.wall, tc.depth)
			c.mustTool("manage_feature", obj{"action": "update", "featureId": f["id"], "params": obj{"depth": tc.depth + 1, "thinThickness": 1.25}})
			check(tc.diameter+2, 1.25, tc.depth+1)
			c.mustTool("workspace", obj{"action": "undo"})
			check(tc.diameter+2, tc.wall, tc.depth)
		})
	}
}

func TestMCPSolidWorksReconstruction(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	path := func(p string) string {
		src, err := filepath.Abs(filepath.Join("node_modules", "sldprt", "samples", p))
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	open := func(mode string) obj {
		return obj{"action": "open", "path": path("sw2022/C04_cube_hole_5mm.SLDPRT"), "params": obj{"sketchMode": mode}}
	}
	ref := c.mustTool("workspace", open("require"))
	got := c.mustTool("workspace", open("rebuild"))
	if ref["importCacheHit"] != nil || got["importCacheHit"] != true || got["requireExact"] != true || got["imported"] != nil || got["docId"] == ref["docId"] || num(got, "featureCount") != 2 {
		t.Fatal(got)
	}
	r := got["reconstruction"].(obj)
	if math.Abs(num(got, "volume")-num(r, "initialVolume")) > 1e-4 {
		t.Fatal("rebuild summary used mesh volume", got)
	}
	if r["inferred"] != true || r["comparisonAtImport"] != true || num(r, "stepCount") != 2 || num(r, "sourceFaces") != 8 {
		t.Fatal(r)
	}
	features := c.mustTool("inspect", got["inspectFeatures"].(obj))["features"].([]any)
	sketches := c.mustTool("inspect", got["inspectSketches"].(obj))["sketches"].([]any)
	for i := range 2 {
		f, sk := features[i].(obj), sketches[i].(obj)
		src := f["reconstructedFrom"].(obj)
		if sk["detached"] != false || sk["featureId"] != f["id"] || sk["sourceId"] != src["sketchSourceId"] || f["sketchId"] != sk["id"] {
			t.Fatal(sk, src)
		}
	}
	if view := c.mustTool("inspect", got["nextInspect"].(obj)); view["model"] == nil {
		t.Fatal(view)
	}
	cmp := obj{"what": "compare", "params": obj{"docId": got["docId"], "ifRevision": got["revision"], "referenceDocId": ref["docId"], "referenceRevision": ref["revision"]}}
	if out := c.mustTool("inspect", cmp)["comparison"].(obj); out["match"] != true {
		t.Fatal(out)
	}
	for _, a := range []obj{{"what": "summary"}, {"what": "summary", "start": 0}} {
		if out := c.mustTool("inspect", a); out["reconstruction"] == nil {
			t.Fatal(out)
		}
	}
	before := c.mustTool("workspace", obj{"action": "status"})
	bad := open("rebuild")
	bad["path"] = legacyPart(t, "thickness")
	if _, failed, _ := c.callTool("workspace", bad); !failed {
		t.Fatal("accepted unsupported history")
	}
	after := c.mustTool("workspace", obj{"action": "status"})
	if before["activeDocId"] != after["activeDocId"] || before["revision"] != after["revision"] || len(before["tabs"].([]any)) != len(after["tabs"].([]any)) {
		t.Fatal("failed import changed workspace", before, after)
	}
}

func TestMCPNetworkPreviewAtThirds(t *testing.T) {
	// The editor inserts a column and a row after the centre of a 3x3 dome.
	// Both axes now have interior patch boundaries at 1/3 and 2/3.
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	grid := [][][]float64{
		{{-40, -30, 0}, {0, -30, 0}, {20, -30, 0}, {40, -30, 0}},
		{{-40, 0, 0}, {0, 0, 26.75}, {20, 0, 13.375}, {40, 0, 0}},
		{{-40, 15, 0}, {0, 15, 13.375}, {20, 15, 6.6875}, {40, 15, 0}},
		{{-40, 30, 0}, {0, 30, 0}, {20, 30, 0}, {40, 30, 0}},
	}
	create := obj{"kind": "surfaceBoundary", "params": obj{"network": obj{"points": grid}}}
	preview := c.mustTool("build_part", obj{"dryRun": true, "ops": []obj{{"type": "feature", "params": create}},
		"inspect": obj{"what": "surfaces", "params": obj{"patch": 8, "uv": []int{0, 0}}}})
	inspection := preview["inspection"].(obj)
	point := inspection["evaluation"].(obj)["point"].(obj)
	if num(inspection, "patchCount") != 9 || num(point, "z") != 6.6875 || len(s.State().Features) != 0 {
		t.Fatal(preview)
	}
}

func TestMCPNetworkInterpolation(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	net := obj{"points": [][][]float64{
		{{0, 0, 0}, {10, 0, 0}, {20, 0, 0}},
		{{0, 8, 0}, {10, 8, 8}, {20, 8, 0}},
		{{0, 16, 0}, {10, 16, 0}, {20, 16, 0}},
	}}
	create := obj{"kind": "surfaceBoundary", "params": obj{"network": net}}
	preview := c.mustTool("build_part", obj{"dryRun": true, "ops": []obj{{"type": "feature", "params": create}},
		"requireExact": exchange.Available(), "inspect": obj{"what": "surfaces", "params": obj{"throughPoint": []int{1, 1}}}})
	compact := func(r obj) {
		t.Helper()
		raw, _ := json.Marshal(r)
		for _, key := range []string{"points", "vertices", "indices", "triangles", "normals", "controlPoints", "patches"} {
			if len(raw) > 2450 || bytes.Contains(raw, []byte(`"`+key+`":`)) {
				t.Fatalf("oversized or raw response (%d bytes) %.480s", len(raw), raw)
			}
		}
	}
	compact(preview)
	if len(s.State().Features) > 0 || preview["inspection"].(obj)["throughPoint"].(obj)["point"].([]any)[2] != 8. {
		t.Fatal(preview)
	}
	r := c.mustTool("create_feature", create)
	id := r["createdId"]
	if id == nil || len(s.State().Sketches) != 0 {
		t.Fatal(r)
	}
	compact(r)
	detail := c.mustTool("manage_feature", obj{"action": "get", "featureId": id})
	compact(detail)
	summary := detail["params"].(obj)
	if num(summary, "countV") != 3 || num(summary, "countU") != 3 || num(summary, "patchCount") != 4 || summary["network"] != "points" || c.mustTool("inspect", detail["nextInspect"].(obj))["throughPoint"] == nil {
		t.Fatal(detail)
	}
	check := func(z float64) {
		t.Helper()
		point := c.mustTool("inspect", obj{"what": "surfaces", "id": id, "params": obj{"throughPoint": []int{1, 1}}})
		compact(point)
		if point["throughPoint"].(obj)["point"].([]any)[2] != z {
			t.Fatal(point)
		}
		for patch := 0; patch < 4; patch++ {
			probe := c.mustTool("inspect", obj{"what": "surfaces", "id": id, "params": obj{"patch": patch, "uv": []int{1 - patch%2, 1 - patch/2}}})
			compact(probe)
			e := probe["evaluation"].(obj)
			p := e["point"].(obj)
			if num(probe, "patchCount") != 4 || num(p, "x") != 10 || num(p, "y") != 8 || num(p, "z") != z || math.Abs(num(e, "gaussianCurvature")-9*z*z/6400) > 1e-10 {
				t.Fatal(probe)
			}
		}
	}
	edit := func(u, v int, p ...float64) obj {
		return obj{"action": "update", "featureId": id, "params": obj{"throughPoint": obj{"u": u, "v": v, "point": p}}}
	}
	unchangedSketch(t, s, func() {
		for _, q := range []obj{edit(-1, 0, 1, 2, 3), edit(1, 0, 1, 2), edit(0, 0, 1, 2, 3, 4), edit(2, 3, 1, 2, 3)} {
			failure := c.rpc("tools/call", obj{"name": "manage_feature", "arguments": q})
			if failure.Error == nil || failure.Error.Code != mcp.ErrCodeInvalidParams {
				t.Fatal("invalid input was accepted", q)
			}
		}
		for _, q := range []obj{edit(1, 1, 0, 0, 0), edit(1, 1, 1, 2, 1e8), {"action": "update", "featureId": id, "params": obj{"network": obj{"points": [][][]int{{{0, 0, 0}}}}}}} {
			if _, bad, _ := c.callTool("manage_feature", q); !bad {
				t.Fatal("invalid grid was accepted", q)
			}
		}
		for _, q := range []obj{{"throughPoint": []int{1, 1}, "uv": []int{1, 0}}, {"throughPoint": []int{1, 1}, "patch": 1}, {"throughPoint": []int{3, 0}}} {
			if _, bad, _ := c.callTool("inspect", obj{"what": "surfaces", "id": id, "params": q}); !bad {
				t.Fatal("invalid query was accepted", q)
			}
		}
		if _, bad, _ := c.callTool("create_feature", obj{"kind": "surfaceBoundary", "params": create["params"], "plane": "front"}); !bad {
			t.Fatal("accepted plane with world-space points")
		}
	})
	check(8)
	compact(c.mustTool("manage_feature", edit(1, 1, 10, 8, 10)))
	check(10)
	c.mustTool("workspace", obj{"action": "undo"})
	check(8)
	c.mustTool("workspace", obj{"action": "redo"})
	check(10)
}

func TestMCPCurveNetworkSketchOrder(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	data, err := os.ReadFile("testdata/advanced/curve-network.json")
	if err != nil {
		t.Fatal(err)
	}
	var recipe obj
	if err = json.Unmarshal(data, &recipe); err != nil {
		t.Fatal(err)
	}
	recipe["requireExact"] = exchange.Available()
	res := c.mustTool("build_part", recipe)
	id := res["createdIds"].([]any)[0]
	detail := c.mustTool("manage_feature", obj{"action": "get", "featureId": id})["params"].(obj)
	if detail["network"] != "curves" || num(detail, "uCount") != 3 || num(detail, "patchCount") != 4 || len(s.State().Sketches) != 6 {
		t.Fatal(detail)
	}
	unchangedSketch(t, s, func() {
		if _, bad, _ := c.callTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"network": obj{"uCount": 2}}}); !bad {
			t.Fatal("accepted mismatched grid")
		}
	})
	result := c.mustTool("create_feature", obj{"kind": "surfaceBoundary", "profileSketchIds": detail["profileSketchIds"], "params": obj{"network": obj{"uCount": 3}}})
	probe := c.mustTool("inspect", obj{"what": "surfaces", "id": result["createdId"], "params": obj{"patch": 3, "uv": []int{0, 0}}})
	if p := probe["evaluation"].(obj)["point"].(obj); math.Abs(num(p, "z")-5) > 1e-12 || num(probe, "patchCount") != 4 || len(s.State().Sketches) != 6 {
		t.Fatal(probe)
	}
}

// A generated source sketch keeps this regression independent of the
// proprietary input. The native circle parser is tested in exchange.
func TestMCPSourceDimensionTransaction(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	c.mustTool("build_part", obj{"ops": []obj{
		step(obj{"action": "begin", "plane": "front"}),
		step(obj{"action": "add_entities", "entities": []obj{{"kind": "circle", "radius": 5}}}),
		step(obj{"action": "add_dimension", "dimension": obj{"kind": "diameter", "refs": []string{"$1"}, "value": 10}}),
		step(obj{"action": "finish"}),
		{"type": "feature", "params": obj{"kind": "extrude", "sketchId": "$last", "depth": 8}},
	}})
	s.mu.Lock()
	sk := s.ws.activeTab().partDoc.Sketches[0]
	sk.SolidWorks = &cad.SolidWorksSketch{ID: 42, Dimensions: []string{"D2 = Ø10"}}
	k := sk.Constraints[0]
	k.SourceDimension = "D2"
	s.mu.Unlock()
	read := func() obj {
		o := c.mustTool("inspect", obj{"what": "sketches", "kind": "dimensions", "sketchId": sk.ID})["sketches"].([]any)[0].(obj)
		return o["dimensions"].([]any)[0].(obj)
	}
	if d := read(); d["sourceDimension"] != "D2" || d["value"] != 10. || d["unit"] != "mm" {
		t.Fatal(d)
	}
	start := s.State()
	args := func(label string, v float64) obj {
		return obj{"action": "update_dimension", "sketchId": sk.ID, "params": obj{"sourceDimension": label, "value": v}}
	}
	for _, bad := range []obj{{"sourceDimension": "D2"}, {"value": 11}, {"sourceDimension": "D2", "dimensionId": k.ID, "value": 11}, {"sourceDimension": "D2", "value": nil}} {
		in := obj{"action": "update_dimension", "sketchId": sk.ID, "params": bad}
		if r := c.rpc("tools/call", obj{"name": "sketch", "arguments": in}); r.Error == nil {
			t.Fatal("invalid selector", bad)
		}
	}
	for _, a := range []obj{args("D1", 11), args("D2", 0), args("D2", -1), {"action": "update_dimension", "sketchId": "unknown", "dimensionId": k.ID, "value": 11}} {
		if _, bad, _ := c.callTool("sketch", a); !bad {
			t.Fatal("invalid value or identifier", a)
		}
	}
	if _, bad, _ := c.callTool("build_part", obj{"ops": []obj{step(args("D2", 12)), step(args("missing", 11))}}); !bad {
		t.Fatal("partial update committed")
	}
	update := args("D2", 12)
	sim := c.mustTool("build_part", obj{"ops": []obj{step(update)}, "dryRun": true, "requireExact": exchange.Available()})
	if sim["committed"] != false || sim["ok"] != true || s.State().Revision != start.Revision || read()["value"] != 10. {
		t.Fatal(sim)
	}
	guard := sim["commitGuard"].(obj)
	for name, v := range guard {
		update[name] = v
	}
	done := c.mustTool("sketch", update)
	change := num(done, "deltaVolume")
	if change <= 0 || change != num(sim["summary"].(obj), "deltaVolume") || read()["value"] != 12. || s.State().Sketch != nil {
		t.Fatal(sim, done)
	}
	if exchange.Available() && math.Abs(change-math.Pi*8*(36-25)) > 1e-3 {
		t.Fatal("diameter delta", done)
	}
	if _, bad, why := c.callTool("sketch", update); !bad || !strings.Contains(why, "revision_conflict") {
		t.Fatal("stale guard", why)
	}
	if a := s.Undo(); a.Sketch != nil || read()["value"] != 10. {
		t.Fatal("undo", read())
	}
	if a := s.Redo(); a.Sketch != nil || read()["value"] != 12. {
		t.Fatal("redo", read())
	}
	c.mustTool("build_part", obj{"ops": []obj{step(obj{"action": "update_dimension", "dimensionId": k.ID, "sketchId": sk.ID, "value": 11})}})
	if read()["value"] != 11. {
		t.Fatal("closed dimensionId", read())
	}
	c.mustTool("sketch", obj{"action": "edit", "sketchId": sk.ID})
	c.mustTool("sketch", args("D2", 10))
	if s.State().Sketch == nil || read()["value"] != 10. {
		t.Fatal("lost edit session")
	}
	c.mustTool("sketch", obj{"action": "cancel"})
	if read()["value"] != 11. {
		t.Fatal("cancel", read())
	}
}

func TestMCPSourceReferenceStatus(t *testing.T) {
	type obj = map[string]any
	sk := &cad.Sketch{SolidWorks: &cad.SolidWorksSketch{ID: 17, ReferenceIDs: []string{"p", "q", "r", "s"}},
		Entities:    []*cad.Entity{{ID: "p", Projection: &cad.ProjectionRef{EdgeID: "edge", CurveKind: "line"}}, {ID: "q"}, {ID: "r"}, {ID: "local"}},
		Constraints: []*cad.Constraint{{Kind: cad.Fixed, Refs: []string{"q"}}, {Kind: cad.Fixed, Refs: []string{"local"}}}}
	out := obj{}
	describeSketchSource(cad.NewDocument(), sk, out, false)
	if out["referenceCount"] != 4 || out["linkedCount"] != 1 || out["fixedCount"] != 1 || out["removedCount"] != 1 {
		t.Fatal(out)
	}
	page, _, err := filteredSketchPage(sk, "entities", "", 0, 4)
	if err != nil {
		t.Fatal(err)
	}
	items := page["entities"].([]obj)
	if items[0]["sourceReference"] != true || fmt.Sprint(items[0]["edgeTopoId"]) != "edge" || items[3]["sourceReference"] != nil {
		t.Fatal(items)
	}
	sk.Constraints = []*cad.Constraint{{ID: "d1", Kind: cad.Diameter, SourceDimension: "D1"}, {ID: "d2", Kind: cad.Radius, SourceDimension: "D1"}}
	sk.ID = "sk"
	doc := cad.NewDocument()
	doc.Sketches = []*cad.Sketch{sk}
	if _, e := applySketchDimension(&docTab{partDoc: doc}, mcpSketchArgs{SketchID: "sk", SourceDimension: "D1", Value: 3}); e == nil || !strings.Contains(e.Error(), "多个") {
		t.Fatal(e)
	}
}

func TestMCPMassMeasurementBasisAndGuards(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	a := &mcpAdapter{svc: s}
	d := c.mustTool("create_primitive", obj{"kind": "cylinder", "plane": "front", "radius": 3, "depth": 7})
	mat := c.mustTool("ref_geom", obj{"action": "set_material", "bodyId": "body1", "materialId": "aluminum_6061_t6"})
	if _, bad, msg := c.callTool("inspect", obj{"what": "mass", "docId": d["docId"], "ifRevision": d["revision"]}); !bad || !strings.Contains(msg, "revision_conflict") {
		t.Fatal("accepted stale mass", msg)
	}
	if _, bad, msg := c.callTool("inspect", obj{"what": "measure", "ifRevision": d["revision"], "refs": []obj{{"bodyIndex": 0}}}); !bad || !strings.Contains(msg, "revision_conflict") {
		t.Fatal("stale measurement", msg)
	}
	x := c.mustTool("inspect", obj{"what": "mass", "docId": mat["docId"], "ifRevision": mat["revision"]})
	v := num(x, "volume")
	if x["materialId"] != "aluminum_6061_t6" || x["boundsBasis"] != "mesh" || x["revision"] != mat["revision"] || math.Abs(num(x, "density")-2700) > 1e-9 || math.Abs(num(x, "mass")-v*2700e-9) > 1e-10 {
		t.Fatal("material density", x)
	}
	state := s.State()
	body := a.compactActiveDoc()["bodies"].([]obj)[0]
	if state.Kernel != nil && state.Kernel.Source == "occt" {
		if x["basis"] != "occt" || body["measurementBasis"] != "occt" || math.Abs(v-63*math.Pi) > 1e-6 || math.Abs(num(x, "area")-60*math.Pi) > 1e-6 || math.Abs(num(body, "volume")-v) > .0001 {
			t.Fatal(x, body)
		}
		if math.Abs(x["centerOfMass"].([]any)[2].(float64)-3.5) > 1e-9 || math.Abs(num(x["inertiaCom"].(obj), "izz")-4.5*num(x, "mass")) > 1e-10 {
			t.Fatal(x)
		}
	} else if x["basis"] != "mesh" || body["measurementBasis"] != "mesh" {
		t.Fatal("missing mesh label", x)
	}
	if math.Abs(num(d, "volume")-v) > .0001 || state.Revision != int(num(mat, "revision")) {
		t.Fatal("different volume or revision", d, x)
	}
	// Adding a second material keeps the geometry basis and changes
	// the density weighting. OCCT integrates each body independently.
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "front", "center": []float64{20, 0}, "width": 5, "height": 4, "depth": 7, "merge": false})
	y := c.mustTool("inspect", obj{"what": "mass"})
	if y["basis"] != x["basis"] || y["densityBasis"] != "per-body" || num(y, "density") <= 2700 || num(y, "density") >= 7850 ||
		y["basis"] == "occt" && math.Abs(num(y, "mass")-(63*math.Pi*2700+140*7850)*1e-9) > 1e-12 {
		t.Fatal("lost body materials", y)
	}
	z := c.mustTool("inspect", obj{"what": "mass", "density": 1000})
	if num(z, "density") != 1000 || math.Abs(num(z, "mass")-num(z, "volume")*1e-6) > 1e-10 {
		t.Fatal(z)
	}
}

func TestMCPBrokenCompositeReference(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", objMap{"kind": "box", "width": 10, "height": 10, "depth": 10})
	rev := s.State().Revision
	edge := c.mustTool("inspect", objMap{"what": "edges", "limit": 1})["edges"].([]any)[0].(objMap)
	args := objMap{"action": "add_curve", "kind": "composite", "edgeTopoId": edge["topoId"], "curveIds": []string{"missing"}}
	if _, failed, _ := c.callTool("ref_geom", args); !failed || s.State().Revision != rev {
		t.Fatal("incomplete composite curve committed")
	}
	delete(args, "curveIds")
	c.mustTool("ref_geom", args)
}

func TestMCPBlockedTrim(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	c := referenceClient(t, newSolid())
	path, err := filepath.Abs(filepath.Join("testdata", "advanced", "trim-260.osd"))
	if err != nil {
		t.Fatal(err)
	}
	c.mustTool("workspace", objMap{"action": "open", "path": path})
	q := c.mustTool("inspect", objMap{"what": "surfaces", "id": "bridge"})["surfaces"].([]any)[0].(objMap)
	if num(q, "fitBlocks") != 5 || num(q, "patchCount") != 38 || num(q, "trimCorners") != 260 || q["weldedSeam"] != true {
		t.Fatal(q)
	}
	if fmt.Sprint(q["trimSupportCounts"]) != "[260 260]" {
		t.Fatal(q)
	}
	params := c.mustTool("manage_feature", objMap{"action": "get", "featureId": "bridge"})["params"].(objMap)
	if num(q, "sheetBatches") != 1 || num(params, "sheetBatchSize") != 128 || num(params, "sheetPatchLimit") != 16384 || num(params, "streamParameterLimit") != 1<<24 || params["supportMatching"] != "indexedAnalytic" || fmt.Sprint(params["trimSupportCounts"]) != "[260 260]" {
		t.Fatal(params)
	}
	for _, s := range q["seams"].([]any) {
		if num(s.(objMap), "samples") != 16900 {
			t.Fatal(s)
		}
	}
	data, err := json.Marshal(q)
	if err != nil || len(data) > 2048 {
		t.Fatal(err, len(data))
	}
	t.Logf("260 edges/side, 5 blocks, 38 patches, %d bytes", len(data))
}

func TestMCPWaveTrim(t *testing.T) {
	checkMCPWave(t, "trim-wave-edit", "[1 1]")
}

func TestMCPOffsetWaveTrim(t *testing.T) {
	checkMCPWave(t, "trim-wave-offset-edit", "[2 2]")
}

func TestMCPVPeriodic(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	for _, tc := range []struct {
		name, id, count string
		area            float64
	}{{"trim-wave-v-edit", "wave", "[2 2]", 772.96122}, {"trim-wind-edit", "spiral", "[5 5]", 5538.42373}, {"trim-fold-edit", "spiral", "[5 5]", 4371.08073}, {"trim-axial-edit", "spiral", "[5 5]", 5475.66031}, {"trim-alternating-edit", "spiral", "[4 5]", 4547.02899}} {
		c := referenceClient(t, newSolid())
		path, err := filepath.Abs("testdata/advanced/" + tc.name + ".osd")
		if err != nil {
			t.Fatal(err)
		}
		c.mustTool("workspace", objMap{"action": "open", "path": path})
		q := c.mustTool("inspect", objMap{"what": "surfaces", "id": tc.id})["surfaces"].([]any)[0].(objMap)
		p := c.mustTool("manage_feature", objMap{"action": "get", "featureId": tc.id})["params"].(objMap)
		if fmt.Sprint(q["periodicVBranchCounts"]) != "[1 1]" || fmt.Sprint(q["periodicFragmentCounts"]) != tc.count || p["fragmentOrder"] != "unwrappedV" || p["splineSupportMatching"] != "periodicVChart" || math.Abs(num(q, "area")-tc.area) > .001 {
			t.Fatal(q, p)
		}
		if tc.id == "spiral" && fmt.Sprint(q["windingBranchCounts"]) != "[1 1]" {
			t.Fatal(q)
		}
		if tc.name == "trim-alternating-edit" {
			if num(p, "nativeEdgeGapLimitMM") != 1e-6 || fmt.Sprint(q["nativeEdgeGapsMM"]) != fmt.Sprint(p["nativeEdgeGapsMM"]) {
				t.Fatal(q, p)
			}
			gaps, ok := q["nativeEdgeGapsMM"].([]any)
			if !ok || len(gaps) != 2 {
				t.Fatal(q)
			}
			for _, g := range gaps {
				if x, ok := g.(float64); !ok || !(x > 0 && x <= 1e-6) {
					t.Fatal(g)
				}
			}
			for _, v := range []objMap{q, p} {
				if fmt.Sprint(v["phaseTurnCounts"]) != "[2 2]" || fmt.Sprint(v["axialTurnCounts"]) != "[2 0]" || v["stationOrder"] != "arcLength" || fmt.Sprint(v["supportKnotCounts"]) != "[38 34]" {
					t.Fatal(v)
				}
			}
		}
		if tc.name == "trim-fold-edit" && (fmt.Sprint(q["phaseTurnCounts"]) != "[2 2]" || fmt.Sprint(p["phaseTurnCounts"]) != "[2 2]" || p["stationOrder"] != "transverseParameter") {
			t.Fatal(q, p)
		}
		if tc.name == "trim-axial-edit" && (fmt.Sprint(q["axialTurnCounts"]) != "[2 0]" || fmt.Sprint(p["axialTurnCounts"]) != "[2 0]" || p["stationOrder"] != "arcLength" || fmt.Sprint(q["supportKnotCounts"]) != "[41 37]") {
			t.Fatal(q, p)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		d, err := cad.UnmarshalDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		id := d.Feature(tc.id).Net.TrimChains[0].Edges[0].EdgeTopoID
		m := c.mustTool("inspect", objMap{"what": "measure", "requireExact": true, "refs": []objMap{{"edgeTopoId": id}}})
		t.Log(tc.name, q["area"], q["periodicFragmentCounts"], p["fragmentOrder"], m["length"])
		if m["basis"] != "occt" || num(m, "length") < 120 || tc.name == "trim-wind-edit" && num(m, "length") < 270 {
			t.Fatal(m)
		}
	}
}

func checkMCPWave(t *testing.T, fixture, expected string) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	c := referenceClient(t, newSolid())
	path, err := filepath.Abs("testdata/advanced/" + fixture + ".osd")
	if err != nil {
		t.Fatal(err)
	}
	c.mustTool("workspace", objMap{"action": "open", "path": path})
	q := c.mustTool("inspect", objMap{"what": "surfaces", "id": "wave"})["surfaces"].([]any)[0].(objMap)
	p := c.mustTool("manage_feature", objMap{"action": "get", "featureId": "wave"})["params"].(objMap)
	t.Log(q["periodicBranchCounts"], q["supportKnotCounts"], q["splitSupportCounts"], q["area"], p["splineSupportMatching"])
	t.Log(q["periodicFragmentCounts"], p["fragmentOrder"])
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	id := d.Feature("wave").Net.TrimChains[0].Edges[0].EdgeTopoID
	length := c.mustTool("inspect", objMap{"what": "measure", "requireExact": true, "refs": []objMap{{"edgeTopoId": id}}})
	t.Log(length)
	if num(length, "length") < 120 || num(length, "length") > 130 {
		t.Fatal(length)
	}
	if fmt.Sprint(q["periodicFragmentCounts"]) != expected || fmt.Sprint(p["periodicFragmentCounts"]) != expected || p["fragmentOrder"] != "unwrappedU" {
		t.Fatal(q, p)
	}
	if fmt.Sprint(q["supportKnotCounts"]) != "[11 11]" || fmt.Sprint(q["periodicBranchCounts"]) != "[1 1]" || fmt.Sprint(q["splitSupportCounts"]) != "[1 1]" || p["splineSupportMatching"] != "periodicUChart" || q["weldedSeam"] != true || math.Abs(num(q, "area")-772.96122) > .001 {
		t.Fatal(q, p)
	}
	if expected == "[2 2]" {
		c.mustTool("sketch", objMap{"action": "edit", "sketchId": "tool"})
		c.mustTool("sketch", objMap{"action": "add_dimension", "dimension": objMap{"kind": "radius", "refs": []string{"bore"}, "value": 19}})
		c.mustTool("sketch", objMap{"action": "finish"})
		c.mustTool("workspace", objMap{"action": "undo"})
		c.mustTool("sketch", objMap{"action": "finish"})
		q = c.mustTool("inspect", objMap{"what": "surfaces", "id": "wave"})["surfaces"].([]any)[0].(objMap)
		p = c.mustTool("manage_feature", objMap{"action": "get", "featureId": "wave"})["params"].(objMap)
		t.Log("undo", q["area"], q["periodicFragmentCounts"], p["periodicFragmentCounts"])
		if math.Abs(num(q, "area")-772.96122) > .001 || fmt.Sprint(q["periodicFragmentCounts"]) != expected || fmt.Sprint(p["periodicFragmentCounts"]) != expected {
			t.Fatal(q, p)
		}
	}
}

func TestMCPMultiSpanTrim(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	c := referenceClient(t, newSolid())
	path, err := filepath.Abs("testdata/advanced/trim-multi-weight.osd")
	if err != nil {
		t.Fatal(err)
	}
	c.mustTool("workspace", objMap{"action": "open", "path": path})
	q := c.mustTool("inspect", objMap{"what": "surfaces", "id": "multi"})["surfaces"].([]any)[0].(objMap)
	p := c.mustTool("manage_feature", objMap{"action": "get", "featureId": "multi"})["params"].(objMap)
	t.Log(q["supportKnotCounts"], q["splitSupportCounts"], q["area"], p["splineSupportMatching"])
	if fmt.Sprint(q["supportKnotCounts"]) != "[12 12]" || fmt.Sprint(p["supportKnotCounts"]) != "[12 12]" || fmt.Sprint(q["axialBranchCounts"]) != "[4 4]" || fmt.Sprint(q["splitSupportCounts"]) != "[4 4]" || p["splineSupportMatching"] != "multiSpanControlNet" || q["weldedSeam"] != true || math.Abs(num(q, "area")-739.035513) > .001 {
		t.Fatal(q, p)
	}
}

func TestMCPBarrelTrim(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	for i, name := range []string{"trim-barrel", "trim-barrel-split"} {
		t.Run(name, func(t *testing.T) {
			c := referenceClient(t, newSolid())
			path, err := filepath.Abs(filepath.Join("testdata", "advanced", name+".osd"))
			if err != nil {
				t.Fatal(err)
			}
			c.mustTool("workspace", objMap{"action": "open", "path": path})
			q := c.mustTool("inspect", objMap{"what": "surfaces", "id": "barrel"})["surfaces"].([]any)[0].(objMap)
			p := c.mustTool("manage_feature", objMap{"action": "get", "featureId": "barrel"})["params"].(objMap)
			t.Log(q["trimSupportCounts"], q["splitSupportCounts"], q["area"], q["internalSeams"])
			if fmt.Sprint(q["trimSupportCounts"]) != "[12 13]" || fmt.Sprint(q["axialBranchCounts"]) != "[12 13]" || p["splineSupportMatching"] != "singleSpanControlNet" || q["weldedSeam"] != true || q["trimCorners"] != nil || math.Abs(num(q, "area")-[]float64{1062.77088, 1091.30071}[i]) > .001 || i == 1 && fmt.Sprint(q["splitSupportCounts"]) != "[2 0]" {
				t.Fatal(q)
			}
		})
	}
}

func TestMCPBooleanTrim(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	c := referenceClient(t, newSolid())
	path, err := filepath.Abs(filepath.Join("testdata", "advanced", "trim-boolean.osd"))
	if err != nil {
		t.Fatal(err)
	}
	c.mustTool("workspace", objMap{"action": "open", "path": path})
	q := c.mustTool("inspect", objMap{"what": "surfaces", "id": "bool"})["surfaces"].([]any)[0].(objMap)
	p := c.mustTool("manage_feature", objMap{"action": "get", "featureId": "bool"})["params"].(objMap)
	if fmt.Sprint(q["axialBranchCounts"]) != "[8 9]" || fmt.Sprint(p["axialBranchCounts"]) != "[8 9]" || num(p, "maxRefinements") != 8 || num(q, "trimCorners") != 16 || q["weldedSeam"] != true || math.Abs(num(q, "area")-1431.6291) > .001 {
		t.Fatal(q, p)
	}
}

func TestMCPSpatialUnequalTrim(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	for _, name := range []string{"trim-space", "trim-space-rational"} {
		t.Run(name, func(t *testing.T) {
			c := referenceClient(t, newSolid())
			path, err := filepath.Abs(filepath.Join("testdata", "advanced", name+".osd"))
			if err != nil {
				t.Fatal(err)
			}
			c.mustTool("workspace", objMap{"action": "open", "path": path})
			q := c.mustTool("inspect", objMap{"what": "surfaces", "id": "space"})["surfaces"].([]any)[0].(objMap)
			params := c.mustTool("manage_feature", objMap{"action": "get", "featureId": "space"})["params"].(objMap)
			if q["speedRemapped"] != (name == "trim-space-rational") || q["weldedSeam"] != true || num(q, "fitBlocks") != 3 || fmt.Sprint(q["trimSupportCounts"]) != "[61 67]" || params["internalCurvatureCheck"] != "secondFormSpectralRadius" || q["internalCurvatureCheck"] != params["internalCurvatureCheck"] {
				t.Fatal(q)
			}
			seams := q["internalSeams"].(objMap)
			if num(seams, "samples") < 127*33 || num(seams, "maxCurvatureJump") > 1e-6 {
				t.Fatal(seams)
			}
		})
	}
}

func TestMCPDoubleCurvedTrim(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	c := referenceClient(t, newSolid())
	path, err := filepath.Abs(filepath.Join("testdata", "advanced", "trim-double.osd"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	c.mustTool("workspace", objMap{"action": "open", "path": path})
	params := c.mustTool("manage_feature", objMap{"action": "get", "featureId": "smooth"})["params"].(objMap)
	if params["supportCurvatureCheck"] != "secondFormSpectralRadius" {
		t.Fatal(params)
	}
	for trial, want := range []float64{1471.62686, 1474.21718, 1471.62686} {
		if trial == 1 {
			chains := doc.Feature("smooth").Net.TrimChains
			for i := range chains {
				chains[i].Gain = 1.05
			}
			c.mustTool("manage_feature", objMap{"action": "update", "featureId": "smooth", "requireExact": true, "params": objMap{"net": objMap{"trimChains": chains}}})
		} else if trial == 2 {
			c.mustTool("workspace", objMap{"action": "undo"})
		}
		q := c.mustTool("inspect", objMap{"what": "surfaces", "id": "smooth"})["surfaces"].([]any)[0].(objMap)
		if q["supportCurvatureCheck"] != params["supportCurvatureCheck"] || q["weldedSeam"] != true || num(q, "fitBlocks") != 2 || num(q, "trimCorners") != 0 || math.Abs(num(q, "area")-want) > 1e-3 || num(q["internalSeams"].(objMap), "samples") < 63*33 {
			t.Fatal(q)
		}
		for _, s := range q["seams"].([]any) {
			if num(s.(objMap), "maxCurvatureJump") > 1e-6 {
				t.Fatal(s)
			}
		}
	}
}

func TestMCPTrimSpatialSamples(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	for _, name := range []string{"trim-open270", "trim-spatial", "trim-periodic"} {
		t.Run(name, func(t *testing.T) {
			svc := newSolid()
			c := referenceClient(t, svc)
			path, err := filepath.Abs(filepath.Join("testdata", "advanced", name+".osd"))
			if err != nil {
				t.Fatal(err)
			}
			c.mustTool("workspace", objMap{"action": "open", "path": path})
			c.mustTool("workspace", objMap{"action": "force_rebuild"})
			id := "spatial"
			if name == "trim-periodic" {
				id = "periodic"
			}
			q := c.mustTool("inspect", objMap{"what": "surfaces", "id": id})["surfaces"].([]any)[0].(objMap)
			if id == "periodic" && (q["meshCheck"] != "periodicChartsBVH" || num(q, "boundaryLoops") != 2 || num(q, "trimCorners") != 4 || num(q, "patchCount") != 2) {
				t.Fatal(q)
			}
			if name == "trim-open270" && q["meshCheck"] != "localChartsBVH" || name == "trim-spatial" && (num(q, "trimCorners") != 2 || num(q, "patchCount") != 2) {
				t.Fatal(q)
			}
			params := c.mustTool("manage_feature", objMap{"action": "get", "featureId": id})["params"].(objMap)
			if num(params, "initialSpansPerBlock") != cad.TrimBlockSpans || num(q, "fitBlocks") != 1 || params["curvatureBasis"] != "secondFundamentalForm" || params["closure"] != "auto" || q["weldedSeam"] != (id == "periodic") {
				t.Fatal(params)
			}
			t.Log(q["meshCheck"], q["seams"])
			if id == "periodic" {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := cad.UnmarshalDocument(raw)
				if err != nil {
					t.Fatal(err)
				}
				chains := doc.Feature(id).Net.TrimChains
				// A half-turn on just one side folds the strip. Reject it
				// without replacing the previous valid surface.
				edges := chains[1].Edges
				chains[1].Edges = append(edges[2:4:4], edges[:2]...)
				rev := svc.State().Revision
				_, bad, msg := c.callTool("manage_feature", objMap{"action": "update", "featureId": id, "params": objMap{"net": objMap{"trimChains": chains}}, "requireExact": true})
				if !bad || !strings.Contains(msg, "折回") || svc.State().Revision != rev {
					t.Fatal(bad, msg)
				}
				after := c.mustTool("inspect", objMap{"what": "surfaces", "id": id})["surfaces"].([]any)[0].(objMap)
				if after["area"] != q["area"] || after["weldedSeam"] != true {
					t.Fatal(after)
				}
			}
		})
	}
}

func TestMCPTrimCornerChains(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	s := newSolid()
	c := referenceClient(t, s)
	for i := range 2 {
		c.mustTool("create_primitive", objMap{"kind": "box", "plane": "front", "offset": 20 * i, "width": 10, "height": 10, "depth": 10, "merge": false, "requireExact": true})
	}
	chains := make([]cad.TrimChain, 2)
	for i := range chains {
		chains[i] = cad.TrimChain{Continuity: "G2", Edges: make([]cad.TrimEdge, 2)}
	}
	for _, raw := range c.mustTool("inspect", objMap{"what": "edges", "limit": 50})["edges"].([]any) {
		e := raw.(objMap)
		i := int(num(e, "bodyIndex"))
		a, b := e["start"].([]any), e["end"].([]any)
		if a[2] != float64(10+i*10) || b[2] != a[2] {
			continue
		}
		slot := 0
		if a[0] == 5.0 && b[0] == 5.0 {
			slot = 1
		} else if a[1] != -5.0 || b[1] != -5.0 {
			continue
		}
		faces := e["supportFaces"].([]any)
		fid := faces[0].(string)
		if strings.Contains(fid, "cap") {
			fid = faces[1].(string)
		}
		chains[i].Edges[slot] = cad.TrimEdge{EdgeTopoID: cad.TopoID(str(e, "topoId")), FaceTopoID: cad.TopoID(fid)}
	}
	args := objMap{"kind": "surfaceNurbs", "requireExact": true, "params": objMap{"net": objMap{"trimChains": chains}}}
	id := c.mustTool("create_feature", args)["createdId"]
	r := c.mustTool("inspect", objMap{"what": "surfaces", "id": id})
	t.Log(r)
	if math.Abs(num(r, "area")-200) > 1e-5 || num(r["surfaces"].([]any)[0].(objMap), "trimCorners") != 1 {
		t.Fatal(r)
	}
	bindings := c.mustTool("inspect", objMap{"what": "references", "kind": "repair", "id": id})["bindings"].([]any)
	if len(bindings) != 8 {
		t.Fatal(bindings)
	}
	owner := strings.Split(string(chains[0].Edges[0].FaceTopoID), ":")[0]
	c.mustTool("manage_feature", objMap{"action": "update", "featureId": owner, "params": objMap{"depth": 8}})
	r = c.mustTool("inspect", objMap{"what": "surfaces", "id": id})
	if math.Abs(num(r, "area")-240) > 1e-5 {
		t.Fatal(r)
	}
	c.mustTool("workspace", objMap{"action": "undo"})
	rev := s.State().Revision
	chains[0].Edges[0].FaceTopoID = chains[1].Edges[0].FaceTopoID
	if _, failed, _ := c.callTool("create_feature", args); !failed || s.State().Revision != rev {
		t.Fatal("invalid support committed")
	}
}

func TestMCPTrimFilletCurvature(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	s := newSolid()
	c := referenceClient(t, s)
	box := objMap{"kind": "box", "plane": "front", "depth": 10, "width": 10, "height": 10, "requireExact": true}
	c.mustTool("create_primitive", box)
	vertical := func(y float64) objMap {
		for _, raw := range c.mustTool("inspect", objMap{"what": "edges", "limit": 60})["edges"].([]any) {
			e := raw.(objMap)
			a, b := e["start"].([]any), e["end"].([]any)
			if a[0] == 5.0 && a[1] == y && b[0] == 5.0 && b[1] == y {
				return e
			}
		}
		t.Fatal("missing generator", y)
		return nil
	}
	c.mustTool("create_feature", objMap{"kind": "fillet", "edgeTopoIds": []any{vertical(5)["topoId"]}, "radius": 2, "requireExact": true})
	box["center"], box["merge"] = []int{0, -14}, false
	c.mustTool("create_primitive", box)
	chains := make([]cad.TrimChain, 2)
	for i, e := range []objMap{vertical(3), vertical(-9)} {
		for _, id := range e["supportFaces"].([]any) {
			if strings.HasSuffix(id.(string), []string{"fillet:arc", "side:0:0:1"}[i]) {
				chains[i] = cad.TrimChain{Gain: .3, Continuity: "G2", Edges: []cad.TrimEdge{{EdgeTopoID: cad.TopoID(str(e, "topoId")), FaceTopoID: cad.TopoID(id.(string))}}}
			}
		}
	}
	for _, level := range []string{"G1", "G2"} {
		chains[0].Continuity = level
		op := objMap{"type": "feature", "kind": "surfaceNurbs", "net": objMap{"trimChains": chains}}
		trial := c.mustTool("build_part", objMap{"ops": []objMap{op}, "dryRun": true, "requireExact": true, "inspect": objMap{"what": "surfaces", "id": "$op1"}})
		seam := trial["inspection"].(objMap)["surfaces"].([]any)[0].(objMap)["seams"].([]any)[0].(objMap)
		want := .5
		if level == "G2" {
			want = 0
		}
		if math.Abs(num(seam, "maxCurvatureJump")-want) > 1e-8 {
			t.Fatal(level, seam)
		}
		t.Log(level, seam)
	}
	c.mustTool("create_feature", objMap{"kind": "fillet", "edgeTopoIds": []any{vertical(-9)["topoId"]}, "radius": 3, "requireExact": true})
	e := vertical(-12)
	for _, raw := range e["supportFaces"].([]any) {
		if strings.HasSuffix(raw.(string), "fillet:arc") {
			chains[1].Edges[0] = cad.TrimEdge{EdgeTopoID: cad.TopoID(str(e, "topoId")), FaceTopoID: cad.TopoID(raw.(string))}
		}
	}
	if !strings.HasSuffix(string(chains[1].Edges[0].FaceTopoID), "fillet:arc") {
		t.Fatal(e)
	}
	id := c.mustTool("create_feature", objMap{"kind": "surfaceNurbs", "params": objMap{"net": objMap{"trimChains": chains}}, "requireExact": true})["createdId"]
	c.mustTool("workspace", objMap{"action": "force_rebuild"})
	q := c.mustTool("inspect", objMap{"what": "surfaces", "id": id})["surfaces"].([]any)[0].(objMap)
	for _, s := range q["seams"].([]any) {
		if num(s.(objMap), "maxCurvatureJump") > 1e-6 {
			t.Fatal(q)
		}
	}
	out := c.mustTool("export", objMap{"format": "step-exact", "path": filepath.Join(t.TempDir(), "fillet-bridge.step")})["exact"].(objMap)
	read := out["readback"].(objMap)
	if num(read, "surfaceFaces") != 1 || math.Abs(num(read, "surfaceArea")-num(out["model"].(objMap), "surfaceArea")) > 1e-6 {
		t.Fatal(out)
	}
	t.Log("R2 to R3", q["seams"], read["surfaceArea"])
}

func TestMCPTrimRecipe(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	s := newSolid()
	c := referenceClient(t, s)
	data, err := os.ReadFile("testdata/advanced/trim-rings.json")
	var recipe objMap
	if err != nil || json.Unmarshal(data, &recipe) != nil {
		t.Fatal(err)
	}
	recipe["dryRun"] = true
	recipe["inspect"] = objMap{"what": "surfaces", "id": "$op3"}
	trial := c.mustTool("build_part", recipe)
	if len(s.State().Features) != 0 || math.Abs(num(trial["inspection"].(objMap), "area")-348.0347) > .001 {
		t.Fatal(trial)
	}
}

func TestMCPTrimRings(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	s := newSolid()
	c := referenceClient(t, s)
	for i := range 2 {
		c.mustTool("create_primitive", objMap{"kind": "cylinder", "plane": "front", "offset": 20 * i, "radius": 5 + i, "depth": 10, "merge": false, "requireExact": true})
	}
	chains := make([]cad.TrimChain, 2)
	for _, raw := range c.mustTool("inspect", objMap{"what": "edges", "limit": 50})["edges"].([]any) {
		e := raw.(objMap)
		i := int(num(e, "bodyIndex"))
		if e["kind"] != "circle" || e["center"].([]any)[2] != float64(10+i*10) {
			continue
		}
		t.Log(e)
		faces := e["supportFaces"].([]any)
		fid := faces[0].(string)
		if strings.Contains(fid, "cap") {
			fid = faces[1].(string)
		}
		chains[i] = cad.TrimChain{Continuity: "G2", Edges: []cad.TrimEdge{{EdgeTopoID: cad.TopoID(str(e, "topoId")), FaceTopoID: cad.TopoID(fid)}}}
	}
	args := objMap{"kind": "surfaceNurbs", "requireExact": true, "params": objMap{"net": objMap{"trimChains": chains}}}
	id := c.mustTool("create_feature", args)["createdId"]
	r := c.mustTool("inspect", objMap{"what": "surfaces", "id": id})
	t.Log(r)
	internal := r["surfaces"].([]any)[0].(objMap)["internalSeams"].(objMap)
	if num(internal, "samples") < 33 || num(internal, "maxNormalAngleDeg") > 1e-4 || num(internal, "maxCurvatureJump") > 1e-6 {
		t.Fatal(internal)
	}
	out := c.mustTool("export", objMap{"format": "step-exact", "path": filepath.Join(t.TempDir(), "rings.step")})
	exact := out["exact"].(objMap)
	for _, key := range []string{"model", "readback"} {
		m := exact[key].(objMap)
		if num(m, "solids") != 2 || num(m, "surfaceFaces") != 1 || math.Abs(num(m, "surfaceArea")-348.034747) > 1e-5 {
			t.Fatal(m)
		}
	}
	for _, seam := range r["surfaces"].([]any)[0].(objMap)["seams"].([]any) {
		q := seam.(objMap)
		if num(q, "samples") < 65 || num(q, "maxGap") > 1e-6 || num(q, "maxNormalAngleDeg") > 1e-4 || num(q, "maxCurvatureJump") > 1e-6 {
			t.Fatal(q)
		}
	}
}

func TestMCPTrimBridge(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT")
	}
	s := newSolid()
	c := referenceClient(t, s)
	for i := range 2 {
		c.mustTool("create_primitive", objMap{"kind": "box", "plane": "front", "center": []float64{float64(i * 20), 0}, "width": 10, "height": 10, "depth": 10 + i*2, "merge": false, "requireExact": true})
	}
	chains := make([]cad.TrimChain, 2)
	for _, raw := range c.mustTool("inspect", objMap{"what": "edges", "limit": 50})["edges"].([]any) {
		e := raw.(objMap)
		a, b := e["start"].([]any), e["end"].([]any)
		i := int(num(e, "bodyIndex"))
		if a[0] != float64(5+i*10) || b[0] != a[0] || a[2] != float64(10+i*2) || b[2] != a[2] {
			continue
		}
		t.Log(e)
		faces := e["supportFaces"].([]any)
		fid := faces[0].(string)
		if strings.Contains(fid, "side") {
			fid = faces[1].(string)
		}
		chains[i] = cad.TrimChain{Continuity: "G2", Edges: []cad.TrimEdge{{EdgeTopoID: cad.TopoID(str(e, "topoId")), FaceTopoID: cad.TopoID(fid), Reverse: i == 1}}}
	}
	args := objMap{"kind": "surfaceNurbs", "requireExact": true, "params": objMap{"net": objMap{"trimChains": chains}}}
	id := c.mustTool("create_feature", args)["createdId"]
	c.mustTool("workspace", objMap{"action": "force_rebuild"})
	r := c.mustTool("inspect", objMap{"what": "surfaces", "id": id})
	t.Log(r)
	seams := r["surfaces"].([]any)[0].(objMap)["seams"].([]any)
	if len(seams) != 2 {
		t.Fatal(r)
	}
	c.mustTool("export", objMap{"format": "step-exact", "path": filepath.Join(t.TempDir(), "trim.step")})
}

func TestMCPCoonsBridge(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	data, err := os.ReadFile("testdata/advanced/coons-edge-bridge.json")
	var recipe obj
	if err != nil || json.Unmarshal(data, &recipe) != nil {
		t.Fatal(err)
	}
	recipe["requireExact"] = exchange.Available()
	recipe["dryRun"] = true
	recipe["inspect"] = obj{"what": "surfaces", "id": "$op1"}
	trial := c.mustTool("build_part", recipe)
	if len(trial["inspection"].(obj)["surfaces"].([]any)[0].(obj)["blendSides"].([]any)) != 4 || len(s.State().Features) != 0 {
		t.Fatal(trial)
	}
	delete(recipe, "dryRun")
	delete(recipe, "inspect")
	ids := c.mustTool("build_part", recipe)["createdIds"].([]any)
	result := c.mustTool("inspect", obj{"what": "surfaces", "id": ids[2]})
	seams := result["surfaces"].([]any)[0].(obj)["seams"].([]any)
	if len(seams) != 2 {
		t.Fatal(result)
	}
	for _, val := range seams {
		q := val.(obj)
		if num(q, "samples") < 2 || num(q, "maxGap") > 1e-9 || num(q, "maxNormalAngleDeg") > 1e-7 || num(q, "maxCurvatureJump") > 1e-8 {
			t.Fatal(q)
		}
	}
	t.Logf("OCCT=%v seams=%v", exchange.Available(), seams)
	if exchange.Available() {
		out := c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "bridge.step")})
		exact := out["exact"].(obj)
		for _, key := range []string{"model", "readback"} {
			m := exact[key].(obj)
			if num(m, "shells") != 1 || num(m, "surfaceFaces") != 3 || math.Abs(num(m, "area")-264.44387404) > 1e-5 {
				t.Fatal(key, m)
			}
		}
		t.Logf("STEP readback: %v", exact)
	}
}

func TestMCPSurfaceBridgeBatchAndSeamDiagnostics(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	reject := func(name string, args obj) bool {
		t.Helper()
		rpc := c.rpc("tools/call", obj{"name": name, "arguments": args})
		if rpc.Error != nil {
			return rpc.Error.Code == -32602
		}
		var res struct {
			IsError bool `json:"isError"`
		}
		return json.Unmarshal(rpc.Result, &res) == nil && res.IsError
	}
	data, err := os.ReadFile("testdata/advanced/surface-bridge.json")
	var recipe obj
	if err != nil || json.Unmarshal(data, &recipe) != nil {
		t.Fatal(err)
	}
	recipe["requireExact"] = exchange.Available()
	check := func(report obj, trial bool) obj {
		t.Helper()
		raw, _ := json.Marshal(report)
		for _, forbidden := range []string{"points", "controlPoints", "patches", "indices", "triangles", "vertices", "normals"} {
			if len(raw) > 1650 || bytes.Contains(raw, []byte(`"`+forbidden+`":`)) {
				t.Fatalf("unbounded surface report (%d) %.300s", len(raw), raw)
			}
		}
		if num(report, "count") != 1 || num(report, "patchCount") != 1 || report["evaluation"] == nil {
			t.Fatal(report)
		}
		item := report["surfaces"].([]any)[0].(obj)
		if trial && (item["id"] != nil || item["surfaceIds"] != nil || item["consumedBy"] != nil || item["consumed"] != true) {
			t.Fatal("trial exposed IDs", item)
		}
		if len(item["blendEnds"].([]any)) != 2 || len(item["seams"].([]any)) != 2 {
			t.Fatal(item)
		}
		for _, q := range item["seams"].([]any) {
			seam := q.(obj)
			if num(seam, "samples") != 11 || num(seam, "maxGap") > 1e-9 || num(seam, "maxNormalAngleDeg") > 1e-8 || num(seam, "maxCurvatureJump") > 1e-9 {
				t.Fatal(seam)
			}
		}
		return item
	}
	uv := obj{"uv": []float64{.3, .7}}
	recipe["dryRun"] = true
	recipe["inspect"] = obj{"what": "surfaces", "id": "$op3", "params": uv}
	trial := c.mustTool("build_part", recipe)
	check(trial["inspection"].(obj), true)
	if len(s.State().Features) != 0 {
		t.Fatal("preview committed")
	}
	for _, badID := range []string{"$op0", "$op5", "$op03", "abc"} {
		recipe["inspect"] = obj{"what": "surfaces", "id": badID}
		if !reject("build_part", recipe) {
			t.Fatal("accepted invalid dryRun id", badID)
		}
	}
	delete(recipe, "dryRun")
	delete(recipe, "inspect")
	made := c.mustTool("build_part", recipe)["createdIds"].([]any)
	if len(made) != 4 || len(s.State().Sketches) != 0 {
		t.Fatal(made)
	}
	id := made[2].(string)
	get := c.mustTool("manage_feature", obj{"action": "get", "featureId": id})
	inspect := get["nextInspect"].(obj)
	inspect["params"] = uv
	item := check(c.mustTool("inspect", inspect), false)
	if item["consumedBy"] != made[3] || item["id"] != id || len(item["surfaceIds"].([]any)) != 2 {
		t.Fatal(item)
	}
	def, err := s.GetFeature(id)
	if err != nil || len(def.BlendEnds) != 2 {
		t.Fatal(def, err)
	}
	def.BlendEnds[0].Gain = 2
	if current, _ := s.GetFeature(id); current.BlendEnds[0].Gain != .92 {
		t.Fatal("editor alias")
	}
	def.EditID = id
	preview, err := s.PreviewFeature(def)
	if err != nil || preview.Error != "" || len(preview.Bodies) != 1 || len(preview.Bodies[0].Surface.Seams) != 2 || len(preview.BlendBoundaries) != 2 || len(preview.BlendSources) != 2 {
		t.Fatal(err, preview.Error)
	}
	if preview.BlendBoundaries[0][0].Dist(cad.V3(0, -6, 2)) > 1e-10 || preview.BlendBoundaries[1][0].Dist(cad.V3(10, -6, 2)) > 1e-10 {
		t.Fatal("wrong traversal")
	}
	def.BlendEnds[1].Reverse = false
	invalid, err := s.PreviewFeature(def)
	if err != nil || invalid.Error == "" || len(invalid.Bodies) != 0 || len(invalid.BlendBoundaries) != 2 || invalid.BlendBoundaries[1][0].Dist(cad.V3(10, 6, 1)) > 1e-10 {
		t.Fatal("lost invalid pairing overlay", err, invalid.Error)
	}
	first := obj{"side": "u1", "continuity": "G1"}
	last := obj{"side": "v0", "continuity": "G2", "reverse": true}
	update := obj{"action": "update", "featureId": id, "params": obj{"blendEnds": []obj{first, last}}}
	c.mustTool("manage_feature", update)
	got, err := s.GetFeature(id)
	if err != nil || got.BlendEnds[0].Gain != 0 || got.BlendEnds[1].Gain != 0 || got.BlendEnds[0].Continuity != "G1" {
		t.Fatal(err, got)
	}
	report := c.mustTool("inspect", inspect)["surfaces"].([]any)[0].(obj)
	if num(report["seams"].([]any)[0].(obj), "maxCurvatureJump") < 1e-4 {
		t.Fatal(report)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	check(c.mustTool("inspect", inspect), false)
	rev := s.State().Revision
	for _, patch := range []obj{
		{"continuity": "G0"},
		{"blendEnds": []obj{first}},
		{"blendEnds": []obj{first, {"side": "v0", "continuity": "G2", "reversed": true}}},
		{"blendEnds": []obj{first, {"side": "v0", "continuity": "G2"}}},
		{"blendEnds": []obj{first, last}, "continuity": "G1"},
		{"surfaceIds": []any{made[0], made[0]}},
		{"profileSketchIds": []string{"sk1", "sk2"}},
	} {
		update["params"] = patch
		if !reject("manage_feature", update) || s.State().Revision != rev {
			t.Fatal("invalid update altered history", patch)
		}
	}
	check(c.mustTool("inspect", inspect), false)
}

func TestMCPNaturalLoftBuildAndEvaluate(t *testing.T) {
	type obj = map[string]any
	for _, tc := range []struct {
		name    string
		patches int
		solid   bool
	}{{"natural-loft", 8, true}, {"hollow-loft", 16, true}, {"natural-skin", 6, false}} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			raw, err := os.ReadFile("testdata/advanced/" + tc.name + ".json")
			var recipe obj
			if err != nil || json.Unmarshal(raw, &recipe) != nil {
				t.Fatal(err)
			}
			uv := obj{"uv": []float64{.35, 0}, "patch": tc.patches / 2}
			probe := obj{"what": "surfaces", "id": "$op1", "params": uv}
			trial := obj{"ops": recipe["ops"], "dryRun": true, "inspect": probe, "requireExact": exchange.Available()}
			check := func(q obj, preview bool) {
				t.Helper()
				b, _ := json.Marshal(q)
				if len(b) > 1650 || bytes.Contains(b, []byte(`"vertices"`)) || bytes.Contains(b, []byte(`"patches"`)) || preview && bytes.Contains(b, []byte(`"id"`)) {
					t.Fatalf("surface probe leaked data %.350s", b)
				}
				if num(q, "patchCount") != float64(tc.patches) || num(q, "patch") != float64(tc.patches/2) {
					t.Fatal(q)
				}
				p := q["evaluation"].(obj)["point"].(obj)
				x, y, z := num(p, "x"), num(p, "y"), num(p, "z")
				if tc.solid {
					if num(q, "count") != 0 || len(q["surfaces"].([]any)) != 0 || num(q["loftSkin"].(obj), "sectionCount") != 3 || q["loftSkin"].(obj)["stage"] != "beforeCapsAndBoolean" || math.Abs(z-2) > 1e-9 || math.Abs(math.Hypot(x-3, y-1)-10) > 1e-9 {
						t.Fatal(q)
					}
				} else {
					row := q["surfaces"].([]any)[0].(obj)
					if num(q, "count") != 1 || num(row, "patchCount") != 6 || row["loftContinuity"] != "natural" || math.Abs(z-13) > 1e-9 || math.Abs(math.Hypot(x-4, y+5)-math.Sqrt(41)) > 1e-9 {
						t.Fatal(q)
					}
				}
			}
			preview := c.mustTool("build_part", trial)
			check(preview["inspection"].(obj), true)
			if len(s.State().Sketches) > 0 || len(s.State().Features) > 0 {
				t.Fatal("dry run left history")
			}
			guard := preview["commitGuard"].(obj)
			made := c.mustTool("build_part", obj{"ops": recipe["ops"], "docId": guard["docId"], "ifRevision": guard["ifRevision"], "requireExact": exchange.Available()})
			id := made["createdIds"].([]any)[0].(string)
			get := c.mustTool("manage_feature", obj{"action": "get", "featureId": id})
			probe = get["nextInspect"].(obj)
			probe["params"] = uv
			check(c.mustTool("inspect", probe), false)
			uv["patch"] = tc.patches
			if _, fail, _ := c.callTool("inspect", probe); !fail {
				t.Fatal("invalid patch accepted")
			}
			ids := s.State().FeatureDetails[0].Params.ProfileSketchIDs
			update := func(p obj) obj { return obj{"action": "update", "featureId": id, "params": p} }
			unchangedSketch(t, s, func() {
				for _, p := range []obj{
					{"profileSketchIds": []string{ids[0], ids[2], ids[1]}},
					{"ruled": true, "loftContinuity": "natural"},
					{"loftContinuity": "g3"},
					{"twistDeg": 30},
				} {
					if _, fail, _ := c.callTool("manage_feature", update(p)); !fail {
						t.Fatal("bad update accepted", p)
					}
				}
			})
			if tc.solid {
				c.mustTool("manage_feature", update(obj{"ruled": true}))
				if a := s.State().FeatureDetails[0].Params; !a.Ruled || a.LoftContinuity != "" {
					t.Fatal(a)
				}
				c.mustTool("manage_feature", update(obj{"loftContinuity": "natural", "profileSketchIds": []string{ids[2], ids[1], ids[0]}}))
				if a := s.State().FeatureDetails[0].Params; a.Ruled || a.LoftContinuity != "natural" || a.SketchID != ids[2] {
					t.Fatal(a)
				}
			} else {
				unchangedSketch(t, s, func() {
					if _, fail, _ := c.callTool("create_feature", obj{"kind": "thicken", "sourceFeature": id, "thickness": 1}); !fail {
						t.Fatal("unsupported offset accepted")
					}
				})
			}
		})
	}
}

// The radius at t=abs(z-5)/10 is 5-4.5t²+1.5t³. Integrate pi*r² in
// [0,10] for the cut and in [-5,0]+[10,15] for the two protruding ends.
func TestMCPNaturalLoftExactBoolean(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	const overlap = math.Pi * 196283 / 896
	for _, op := range []string{"cut", "boss"} {
		t.Run(op, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			sections := []obj{}
			for i, r := range []int{2, 5, 2} {
				sections = append(sections, obj{"plane": "front", "offset": 10*i - 5, "profile": obj{"kind": "circle", "radius": r}})
			}
			ops := []obj{
				{"type": "feature", "kind": "extrude", "plane": "front", "depth": 10, "profile": obj{"kind": "rect", "width": 40, "height": 40}},
				{"type": "feature", "kind": "loft", "op": op, "params": obj{"merge": op == "boss", "loftContinuity": "natural"}, "profiles": sections},
			}
			r := c.mustTool("build_part", obj{"ops": ops, "requireExact": true})
			id := r["createdIds"].([]any)[1]
			want := 16000 - overlap
			if op == "boss" {
				want += math.Pi * 2222 / 7
			}
			m := s.State().Kernel.Metrics
			if m == nil || m.Solids != 1 || m.Shells != 1 || math.Abs(m.Volume-want) > 1e-4 {
				t.Fatal(m, want)
			}
			q := c.mustTool("inspect", obj{"what": "surfaces", "id": id, "params": obj{"patch": 4, "uv": []float64{.5, 0}}})
			p := q["evaluation"].(obj)["point"].(obj)
			if q["loftSkin"].(obj)["stage"] != "beforeCapsAndBoolean" || math.Abs(num(p, "z")-5) > 1e-9 {
				t.Fatal(q)
			}
			x, err := s.exportExact("step", filepath.Join(t.TempDir(), "natural-"+op+".step"))
			if err != nil || x.Readback == nil || math.Abs(x.Readback.Volume-want) > 1e-4 {
				t.Fatal(x.Readback, err)
			}
		})
	}
}

func TestMCPNaturalLoftTiltedSections(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	middle := obj{"origin": []float64{2, 0, 12}, "normal": []float64{-.15, 0, 1}, "profile": obj{"kind": "circle", "radius": 10}}
	top := obj{"origin": []float64{5, 1, 30}, "normal": []float64{.004, -.003, 1}, "profile": obj{"kind": "circle", "radius": 7}}
	loft := obj{"kind": "loft", "params": obj{"loftContinuity": "natural"}, "profiles": []obj{
		{"plane": "front", "profile": obj{"kind": "rect", "width": 16, "height": 16}}, middle, top,
	}}
	unchangedSketch(t, s, func() {
		middle["normal"] = []float64{.01, 1}
		if _, fail, _ := c.callTool("create_feature", loft); !fail {
			t.Fatal("accepted invalid custom normal")
		}
		middle["normal"] = []float64{-.15, 0, 1}
	})
	id := c.mustTool("create_feature", loft)["createdId"]
	for _, val := range []float64{0, .12, .36, .5, .87, 1} {
		q := c.mustTool("inspect", obj{"what": "surfaces", "id": id, "params": obj{"patch": 5, "uv": []float64{val, 1}}})
		p := q["evaluation"].(obj)["point"].(obj)
		x, y, z := num(p, "x")-5, num(p, "y")-1, num(p, "z")-30
		if math.Abs(x*.004-y*.003+z) > 1e-10 || math.Abs(x*x+y*y+z*z-49) > 1e-8 {
			t.Fatal(q)
		}
	}
	if !exchange.Available() {
		return
	}
	x, err := s.exportExact("step", filepath.Join(t.TempDir(), "inclined.step"))
	if err != nil {
		t.Fatal(err)
	}
	if x.Model.Planes != 2 || x.Model.Solids != 1 || x.Readback == nil || x.Readback.Faces != x.Model.Faces || x.Readback.Volume < 1e3 || math.Abs(x.Model.Volume-x.Readback.Volume) > 1e-4 {
		t.Fatal(x.Model, x.Readback)
	}
}

func TestMCPPreviewExactAndCompare(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	box := obj{"type": "primitive", "params": obj{"kind": "box", "min": []int{-24, -12, 0}, "max": []int{24, 12, 8}}}
	bore := func(x int) obj {
		return obj{"type": "primitive", "params": obj{"kind": "cylinder", "op": "cut", "from": []int{x, 0, -1}, "to": []int{x, 0, 9}, "radius": 3}}
	}
	ref := c.mustTool("build_part", obj{"ops": []obj{box, bore(-10)}})["summary"].(obj)
	rid, rr := ref["docId"].(string), int(num(ref, "revision"))
	current := c.mustTool("build_part", obj{"newPart": true, "ops": []obj{box}})["summary"].(obj)
	aid, rev := current["docId"].(string), int(num(current, "revision"))
	trial := func(view obj) obj {
		return obj{"docId": aid, "ifRevision": rev, "ops": []obj{bore(10)}, "dryRun": true, "inspect": view}
	}
	external := obj{"what": "compare", "params": obj{"referenceDocId": rid, "referenceRevision": rr}}
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			{"what": "compare", "referenceDocId": ""}, {"what": "compare", "density": 3},
			{"what": "compare", "referenceDocId": rid, "params": obj{"referenceDocId": aid}},
			{"what": "exact", "params": obj{"bodyIndex": 0, "bodyIndices": []int{0}}}, {"what": "exact", "frameId": "bad"},
			{"what": "exact", "referenceDocId": rid}, {"what": "compare", "params": obj{"referenceDocId": nil}},
		} {
			if r := c.rpc("tools/call", obj{"name": "build_part", "arguments": trial(bad)}); r.Error == nil || r.Error.Code != -32602 {
				t.Fatal("invalid inspection accepted", bad, r.Error)
			}
		}
		for _, bad := range []obj{
			{"what": "compare", "referenceRevision": rev + 1},
			{"what": "compare", "referenceDocId": rid, "referenceRevision": rr + 1},
			{"what": "compare", "referenceDocId": "absent"},
		} {
			if _, fail, _ := c.callTool("build_part", trial(bad)); !fail {
				t.Fatal("invalid reference accepted", bad)
			}
		}
		stale := obj{"ops": []obj{bore(10)}, "docId": aid, "ifRevision": rev, "referenceGuard": obj{"docId": rid, "ifRevision": rr + 1}}
		if _, fail, _ := c.callTool("build_part", stale); !fail {
			t.Fatal("committed despite stale reference")
		}
		partial := trial(external)
		partial["ops"] = []obj{bore(10), {"type": "bad"}}
		partial["rollbackOnError"] = false
		fail := c.mustTool("build_part", partial)
		if fail["ok"] != false || fail["inspectionSkipped"] != true || fail["commitGuard"] != nil || fail["inspection"] != nil {
			t.Fatal(fail)
		}
	})
	t.Run("OCCT", func(t *testing.T) {
		requireOCCT(t)
		var replay obj
		unchangedSketch(t, s, func() {
			call := func(args obj) obj {
				t.Helper()
				args["requireExact"] = true
				res := c.mustTool("build_part", args)
				raw, _ := json.Marshal(res["inspection"])
				if len(raw) > 1600 || res["committed"] != false || res["createdIds"] != nil || res["commitGuard"] == nil {
					t.Fatal(res)
				}
				for _, k := range []string{"vertices\":[", "indices", "normals", "triangles", "faceIds", "createdId", "preview"} {
					if bytes.Contains(raw, []byte(k)) {
						t.Fatalf("probe data leak %s", raw)
					}
				}
				return res
			}
			const delta = math.Pi * 72
			const remain = 48*24*8 - delta
			ex := call(trial(obj{"what": "exact", "params": obj{"density": 2700}}))["inspection"].(obj)
			if math.Abs(num(ex["model"].(obj), "volume")-remain) > 1e-6 || math.Abs(num(ex["massProperties"].(obj), "mass")-remain*2700e-9) > 1e-10 {
				t.Fatal(ex)
			}
			base := call(trial(obj{"what": "compare"}))
			rep := base["inspection"].(obj)
			diff := rep["comparison"].(obj)
			if diff["volumeConsistent"] != true || math.Abs(num(diff, "volumeResidualMM3")) > num(diff, "volumeToleranceMM3") {
				t.Fatal(diff)
			}
			if base["commitGuard"].(obj)["referenceGuard"] != nil || rep["referenceDocId"] != aid || int(num(rep, "referenceRevision")) != rev || diff["match"] != false || math.Abs(num(diff["missing"].(obj), "volume")-delta) > 1e-6 || num(diff["extra"].(obj), "solids") != 0 {
				t.Fatal(rep)
			}
			other := call(trial(external))
			rep = other["inspection"].(obj)
			diff = rep["comparison"].(obj)
			if rep["referenceDocId"] != rid || int(num(rep, "referenceRevision")) != rr || diff["match"] != false || math.Abs(num(diff["candidate"].(obj), "volume")-num(diff["reference"].(obj), "volume")) > 1e-8 {
				t.Fatal(rep)
			}
			for k, x := range map[string]float64{"missing": 10, "extra": -10} {
				q := diff[k].(obj)
				if math.Abs(num(q, "volume")-delta) > 1e-6 || math.Abs(num(q["center"].(obj), "x")-x) > 1e-8 {
					t.Fatal(k, q)
				}
			}
			newTrial := trial(external)
			newTrial["newPart"], newTrial["ops"] = true, []obj{box, bore(-10)}
			if value := call(newTrial)["inspection"].(obj)["comparison"].(obj)["match"]; value != true {
				t.Fatal(value)
			}
			replay = other["commitGuard"].(obj)
			g := replay["referenceGuard"].(obj)
			if g["docId"] != rid || int(num(g, "ifRevision")) != rr {
				t.Fatal(g)
			}
		})
		replay["ops"] = []obj{bore(10)}
		c.mustTool("workspace", obj{"action": "switch", "docId": rid})
		c.mustTool("workspace", obj{"action": "undo"})
		c.mustTool("workspace", obj{"action": "switch", "docId": aid})
		unchangedSketch(t, s, func() {
			if _, bad, _ := c.callTool("build_part", replay); !bad {
				t.Fatal("stale comparison replayed")
			}
		})
	})
}

func TestMCPPreviewReferenceChangedWhileWorkerRuns(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	box := obj{"kind": "box", "width": 10, "height": 12, "depth": 14}
	ref := c.mustTool("create_primitive", box)
	c.mustTool("workspace", obj{"action": "new", "docKind": "part"})
	cur := c.mustTool("create_primitive", box)
	a := &mcpAdapter{svc: s}
	probe := &previewInspection{args: mcpInspectArgs{What: "compare", ReferenceDocID: str(ref, "docId")}}
	_, guard, fail := a.previewWorkspace(mcpBuildPartArgs{NewPart: true}, probe)
	if fail != nil {
		t.Fatal(fail)
	}
	reply := obj{"commitGuard": guard}
	if problem := probe.comparison.publish(guard, exchange.PartDifference{}, reply); problem != nil || reply["commitGuard"] != nil || reply["next"] == nil {
		t.Fatal(problem, reply)
	}
	c.mustTool("workspace", obj{"action": "switch", "docId": ref["docId"]})
	if f := probe.comparison.publish(guard, exchange.PartDifference{}, obj{}); f == nil || !f.IsError {
		t.Fatal("published to a switched tab")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("workspace", obj{"action": "switch", "docId": cur["docId"]})
	if f := probe.comparison.publish(guard, exchange.PartDifference{}, obj{}); f == nil || !f.IsError {
		t.Fatal("published a stale comparison")
	}
}

func TestMCPSectionBridgeBoundaryProbe(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	raw, err := os.ReadFile("testdata/advanced/blend-ring.json")
	var recipe obj
	if err != nil || json.Unmarshal(raw, &recipe) != nil {
		t.Fatal(err)
	}
	ops := recipe["ops"].([]any)[:3]
	values := obj{"side": "v1", "t": .25}
	probe := obj{"what": "surfaces", "id": "$op1", "params": obj{"boundary": values}}
	preview := obj{"ops": ops, "requireExact": exchange.Available(), "dryRun": true, "inspect": probe}
	result := c.mustTool("build_part", preview)
	check := func(report obj, trial, reverse bool) {
		t.Helper()
		wire, _ := json.Marshal(report)
		if len(wire) > 1100 || bytes.Contains(wire, []byte(`"vertices"`)) || bytes.Contains(wire, []byte(`"triangles"`)) ||
			bytes.Contains(wire, []byte(`"normals"`)) || trial && bytes.Contains(wire, []byte(`"id"`)) {
			t.Fatalf("unexpected probe response %.300s", wire)
		}
		row := report["surfaces"].([]any)[0].(obj)
		sides := row["blendSides"].([]any)
		p := report["boundary"].(obj)
		point := p["point"].(obj)
		sign := -1.
		if reverse {
			sign = 1
		}
		if len(sides) != 2 || sides[0] != "v0" || sides[1] != "v1" || p["closed"] != true || p["reverse"] != reverse ||
			p["side"] != "v1" || math.Abs(num(point, "x")) > 1e-8 || math.Abs(num(point, "y")-8) > 1e-8 || math.Abs(num(point, "z")-8) > 1e-8 ||
			math.Abs(num(p["outward"].(obj), "z")-1) > 1e-8 || math.Abs(num(p["tangent"].(obj), "x")-sign) > 1e-8 ||
			math.Abs(num(p["normal"].(obj), "y")-1) > 1e-8 || math.Abs(num(p, "normalCurvature")) > 1e-8 {
			t.Fatal(p, row)
		}
	}
	check(result["inspection"].(obj), true, false)
	if len(s.State().Features) > 0 {
		t.Fatal("query modified history")
	}
	guard := result["commitGuard"].(obj)
	created := c.mustTool("build_part", obj{"ops": ops, "requireExact": exchange.Available(), "docId": guard["docId"], "ifRevision": guard["ifRevision"]})
	ids := created["createdIds"].([]any)
	probe["id"] = ids[0]
	values["t"], values["reverse"] = .75, true
	q := c.mustTool("inspect", probe)
	check(q, false, true)
	// Reverse traverses from the chosen seam. The probe wraps through
	// zero to the same point and tangent as the unshifted request.
	values["t"], values["seam"] = .875, .125
	shifted := c.mustTool("inspect", probe)
	check(shifted, false, true)
	request := shifted["boundary"].(obj)
	if request["circular"] != true || math.Abs(num(request, "sourceT")-.25) > 1e-14 || num(request, "seam") != .125 {
		t.Fatal(request)
	}
	for _, invalid := range []obj{
		{"boundary": obj{"side": "v1", "t": 0, "seam": 1}}, {"boundary": obj{"side": "v1", "t": .5, "seam": -.1}},
		{"boundary": obj{"side": "v1"}}, {"boundary": obj{"side": "u0", "t": 0}},
		{"boundary": obj{"side": "v0", "t": 1.001}}, {"boundary": obj{"side": "v1", "t": .25, "reversed": true}},
		{"boundary": values, "patch": 0}, {"boundary": values, "uv": []float64{.5, .5}},
	} {
		if _, bad, _ := c.callTool("inspect", obj{"what": "surfaces", "id": ids[0], "params": invalid}); !bad {
			t.Fatal(invalid)
		}
	}
	if _, bad, _ := c.callTool("inspect", obj{"what": "summary", "params": obj{"boundary": values}}); !bad {
		t.Fatal("boundary accepted on summary")
	}
	bridge := c.mustTool("inspect", obj{"what": "surfaces", "id": ids[2], "params": obj{"patch": 3, "uv": []float64{.4, .5}}})
	row := bridge["surfaces"].([]any)[0].(obj)
	if num(row, "patchCount") != 4 || num(row, "boundaryLoops") != 2 || len(row["seams"].([]any)) != 2 || num(q, "revision") != num(bridge, "revision") {
		t.Fatal(bridge)
	}
	inside := row["internalSeams"].(obj)
	if num(inside, "samples") != 68 || num(inside, "maxCurvatureJump") > 1e-10 {
		t.Fatal(inside)
	}
	p := bridge["evaluation"].(obj)["point"].(obj)
	if math.Abs(math.Hypot(num(p, "x"), num(p, "y"))-10) > 1e-9 || math.Abs(num(p, "z")-16) > 1e-9 {
		t.Fatal(p)
	}
	// A closed-section probe and an update use the same seam. A
	// rejected turn must leave both the original revision and start intact.
	left, right := obj{"side": "v1", "continuity": "G2"}, obj{"side": "v0", "continuity": "G2", "seam": .125}
	params := obj{"blendEnds": []obj{left, right}}
	update := obj{"action": "update", "featureId": ids[2], "params": params}
	query := obj{"what": "surfaces", "id": ids[2]}
	for _, badSeam := range []float64{-1, .5, 1} {
		right["seam"] = badSeam
		if _, bad, _ := c.callTool("manage_feature", update); !bad {
			t.Fatal("accepted invalid seam", badSeam)
		}
		if r := c.mustTool("inspect", query); num(r, "revision") != num(bridge, "revision") {
			t.Fatal("failed seam changed revision")
		}
	}
	right["seam"] = .125
	c.mustTool("manage_feature", update)
	get := c.mustTool("inspect", query)
	changed := get["surfaces"].([]any)[0].(obj)
	if num(changed["blendEnds"].([]any)[1].(obj), "seam") != .125 || num(changed["internalSeams"].(obj), "maxCurvatureJump") > 1e-10 {
		t.Fatal(changed)
	}
	s.Undo()
	restored, err := s.GetFeature(ids[2].(string))
	if err != nil || restored.BlendEnds[1].Seam != 0 {
		t.Fatal(err, restored.BlendEnds)
	}
	for _, what := range []string{"surfaces", "surfaceBlend"} {
		schema := c.mustTool("inspect", obj{"what": "schema", "kind": what})
		b, _ := json.Marshal(schema)
		if !bytes.Contains(b, []byte("boundary")) || !bytes.Contains(b, []byte("seam")) || !bytes.Contains(b, []byte("v1")) {
			t.Fatal(schema)
		}
	}
}

func TestMCPDimensionLabelTransaction(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	step := func(p obj) obj { return obj{"type": "sketch", "params": p} }
	c.mustTool("build_part", obj{"ops": []obj{
		step(obj{"action": "begin", "plane": "front"}),
		step(obj{"action": "add_entities", "entities": []obj{{"kind": "circle", "radius": 5}}}),
		step(obj{"action": "add_dimension", "dimension": obj{"kind": "diameter", "refs": []string{"$1"}, "value": 10}}),
		step(obj{"action": "finish"}),
		{"type": "feature", "params": obj{"kind": "extrude", "sketchId": "$last", "depth": 8}},
	}})
	s.mu.Lock()
	tab := s.ws.activeTab()
	sk := tab.partDoc.Sketches[0]
	k := sk.Constraints[0]
	skid, dimid := sk.ID, k.ID
	orig := cad.V2(9, -6)
	sk.SolidWorks = &cad.SolidWorksSketch{ID: 23, Dimensions: []string{"D2=Ø10"}, LabelPositions: map[string]cad.Vec2{"D2": orig}}
	k.SourceDimension, k.Pos, k.LabelPlaced = "D2", orig, true
	s.mu.Unlock()
	read := func(x, y float64) {
		t.Helper()
		o := c.mustTool("inspect", obj{"what": "sketches", "kind": "dimensions", "sketchId": skid})["sketches"].([]any)[0].(obj)
		d := o["dimensions"].([]any)[0].(obj)
		if o["sourcePositionCount"] != 1. || !reflect.DeepEqual(d["pos"], []any{x, y}) || !reflect.DeepEqual(d["sourcePos"], []any{orig.X, orig.Y}) || d["value"] != 10. {
			t.Fatal(o)
		}
	}
	input := func(p obj) obj {
		p["sourceDimension"] = "D2"
		return obj{"action": "update_dimension", "sketchId": skid, "params": p}
	}
	move := input(obj{"labelPos": []int{0, 0}})
	restore := input(obj{"restoreLabel": true})
	read(9, -6)
	start := s.State()
	for _, bad := range []obj{
		{"labelPos": []int{}}, {"labelPos": []int{1}}, {"labelPos": []int{1, 2, 3}}, {"labelPos": []any{1, nil}},
		{"labelPos": []int{0, 10000001}}, {"labelPos": []int{0, 1}, "value": 4}, {"restoreLabel": true, "value": 0}, {"restoreLabel": false},
		{"labelPos": []int{1, 2}, "restoreLabel": true},
	} {
		if r := c.rpc("tools/call", obj{"name": "sketch", "arguments": input(bad)}); r.Error == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, bad, _ := c.callTool("build_part", obj{"ops": []obj{step(move), step(obj{"action": "update_dimension", "sketchId": skid, "dimensionId": "bad", "restoreLabel": true})}}); !bad {
		t.Fatal("accepted invalid batch")
	}
	read(9, -6)
	trial := c.mustTool("build_part", obj{"dryRun": true, "requireExact": exchange.Available(), "ops": []obj{step(move)}})
	if trial["ok"] != true || trial["committed"] != false || s.State().Revision != start.Revision {
		t.Fatal(trial)
	}
	read(9, -6)
	for name, v := range trial["commitGuard"].(obj) {
		move[name] = v
	}
	c.mustTool("sketch", move)
	if _, bad, why := c.callTool("sketch", move); !bad || !strings.Contains(why, "revision_conflict") {
		t.Fatal(why)
	}
	read(0, 0)
	after := s.State()
	if after.BodyRev != start.BodyRev || after.Sketch != nil || after.Volume != start.Volume {
		t.Fatal("display-only edit rebuilt geometry")
	}
	c.mustTool("sketch", input(obj{"labelPos": []int{0, 0}}))
	if s.State().Revision != after.Revision {
		t.Fatal("no-op changed revision")
	}
	s.Undo()
	read(9, -6)
	s.Redo()
	read(0, 0)
	path := filepath.Join(t.TempDir(), "anchor.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := cad.UnmarshalDocument(stored)
	if err != nil {
		t.Fatal(err)
	}
	dim := doc.Sketch(skid).Constraints[0]
	if dim.Pos != (cad.Vec2{}) || !dim.LabelPlaced || doc.Sketch(skid).SolidWorks.LabelPositions["D2"] != orig {
		t.Fatal("anchor lost on reload")
	}
	doc.Sketch(skid).SolidWorks.LabelPositions = map[string]cad.Vec2{"D99": orig}
	if b, _ := doc.Marshal(); b == nil {
		t.Fatal("missing fixture")
	} else if _, err = cad.UnmarshalDocument(b); err == nil {
		t.Fatal("orphan anchor accepted")
	}
	c.mustTool("build_part", obj{"ops": []obj{step(restore)}})
	read(9, -6)
	c.mustTool("sketch", obj{"action": "edit", "sketchId": skid})
	before := s.State()
	for _, q := range []cad.Vec2{cad.V2(0, math.NaN()), cad.V2(math.Inf(1), 0), cad.V2(1e8, 0)} {
		if _, e := s.UpdateDimensionPos(dimid, q); e == nil {
			t.Fatal("accepted invalid label")
		}
	}
	if _, err = s.UpdateDimensionPos("missing", cad.Vec2{}); err == nil || s.State().Revision != before.Revision {
		t.Fatal("bad label mutated sketch")
	}
	if _, err = s.UpdateDimensionPos(dimid, cad.V2(14, 3)); err != nil {
		t.Fatal(err)
	}
	read(14, 3)
	if _, err = s.RestoreDimensionLabels(""); err != nil {
		t.Fatal(err)
	}
	read(9, -6)
	s.Undo()
	read(14, 3)
	c.mustTool("sketch", obj{"action": "update_dimension", "params": obj{"dimensionId": dimid, "restoreLabel": true}})
	read(9, -6)
	if s.State().Sketch == nil {
		t.Fatal("lost active edit")
	}
	c.mustTool("sketch", input(obj{"labelPos": []int{1, -8}}))
	read(1, -8)
	s.CancelSketch()
	read(9, -6)
}

func TestMCPSolidWorksLegacyShell(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	path := legacyPart(t, "")
	open := func(mode string) obj {
		return c.mustTool("workspace", obj{"action": "open", "path": path, "params": obj{"sketchMode": mode}})
	}
	detached := open("require")
	part := open("rebuild")
	input := part["reconstruction"].(obj)
	if num(input, "inwardShells") != 1 || num(input["parasolid"].(obj), "sketchLayout") != 4700 || num(input, "initialFaces") != 11 || part["imported"] != nil || part["requireExact"] != true {
		t.Fatal(part)
	}
	rows := c.mustTool("inspect", part["inspectFeatures"].(obj))["features"].([]any)
	h := rows[1].(obj)
	if h["kind"] != "shell" || h["reconstructedFrom"].(obj)["rule"] != "inwardShell" || h["shellOutward"] != false || num(h, "openingCount") != 1 || len(h["openingTopoIds"].([]any)) != 1 || num(h, "thickness") != 1 {
		t.Fatal(h)
	}
	diff := c.mustTool("inspect", obj{"what": "compare", "params": obj{"referenceDocId": detached["docId"], "referenceRevision": detached["revision"]}})["comparison"].(obj)
	if diff["match"] != true {
		t.Fatal(diff)
	}
	op := func(id any, key string, v int) obj {
		return obj{"type": "manage_feature", "params": obj{"action": "update", "featureId": id, "params": obj{key: v}}}
	}
	steps := []obj{op(h["id"], "thickness", 2), op(rows[0].(obj)["id"], "depth", 12)}
	preview := c.mustTool("build_part", obj{"dryRun": true, "requireExact": true, "ops": steps, "inspect": obj{"what": "compare"}})
	change := preview["inspection"].(obj)["comparison"].(obj)
	if change["volumeConsistent"] != true || math.Abs(num(change["candidate"].(obj), "volume")-840) > 1e-7 || math.Abs(num(change["extra"].(obj), "volume")-416) > 1e-7 || num(change["missing"].(obj), "solids") != 0 {
		t.Fatal(change)
	}
	commit := preview["commitGuard"].(obj)
	commit["requireExact"], commit["ops"] = true, steps
	c.mustTool("build_part", commit)
	actual := func(want float64) {
		t.Helper()
		m, err := s.InspectExact()
		if err != nil {
			t.Fatal(err)
		}
		checkExactVolume(t, m.Model, want)
	}
	actual(840)
	s.Undo()
	actual(424)
	s.Redo()
	actual(840)
	if _, bad, _ := c.callTool("build_part", commit); !bad {
		t.Fatal("stale commit guard")
	}
	if _, bad, _ := c.callTool("build_part", obj{"requireExact": true, "ops": []obj{steps[1], op(h["id"], "thickness", 8)}}); !bad {
		t.Fatal("oversized wall")
	}
	actual(840)
}

func TestMCPNormalWallTrialAndProbes(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	schema := c.mustTool("inspect", obj{"what": "schema", "kind": "thicken"})
	encoded, _ := json.Marshal(schema)
	if !bytes.Contains(encoded, []byte("normalWall")) || !bytes.Contains(encoded, []byte("sourceFeature")) {
		t.Fatal(schema)
	}
	data, err := os.ReadFile("testdata/advanced/normal-wall.json")
	var recipe obj
	if err != nil || json.Unmarshal(data, &recipe) != nil {
		t.Fatal(err)
	}
	ops := recipe["ops"].([]any)
	probe := obj{"what": "surfaces", "id": "$op2", "params": obj{"uv": []float64{.5, .5}}}
	trial := obj{"dryRun": true, "ops": ops, "inspect": probe}
	if _, bad, _ := c.callTool("build_part", trial); !bad {
		t.Fatal("NURBS wall accepted outside strict mode")
	}
	if !exchange.Available() {
		trial["requireExact"] = true
		if _, bad, _ := c.callTool("build_part", trial); !bad || len(s.State().Features) != 0 {
			t.Fatal("missing OCCT consumed input")
		}
		return
	}
	check := func(report obj) {
		t.Helper()
		b, _ := json.Marshal(report)
		if len(b) > 1100 || bytes.Contains(b, []byte(`"vertices"`)) || bytes.Contains(b, []byte(`"normals"`)) || bytes.Contains(b, []byte(`"triangles"`)) || bytes.Contains(b, []byte(`"indices"`)) {
			t.Fatalf("unexpected wall response %.300s", b)
		}
		if report["stage"] != "beforeBoolean" || num(report, "count") != 0 || len(report["surfaces"].([]any)) > 0 {
			t.Fatal(report)
		}
		wall := report["normalWall"].(obj)
		if num(wall, "start") != -.5 || num(wall, "end") != .5 || math.Abs(num(wall, "integralVolume")-334.3079622709189) > 1e-8 || num(wall, "minSampleScale") < .9 {
			t.Fatal(wall)
		}
		z := num(report["evaluation"].(obj)["point"].(obj), "z")
		pts := report["wallPoints"].(obj)
		if math.Abs(z-12.25) > 1e-9 || math.Abs(num(pts["start"].(obj), "z")-11.75) > 1e-9 || math.Abs(num(pts["end"].(obj), "z")-12.75) > 1e-9 {
			t.Fatal(report)
		}
	}
	trial["requireExact"] = true
	r := c.mustTool("build_part", trial)
	check(r["inspection"].(obj))
	if len(s.State().Features) != 0 {
		t.Fatal("dryRun mutated history")
	}
	guard := r["commitGuard"].(obj)
	res := c.mustTool("build_part", obj{"ops": ops, "requireExact": true, "docId": guard["docId"], "ifRevision": guard["ifRevision"]})
	ids := res["createdIds"].([]any)
	probe["id"] = ids[1]
	check(c.mustTool("inspect", probe))
	feature := c.mustTool("inspect", obj{"what": "features", "featureId": ids[1]})["features"].([]any)[0].(obj)
	if num(feature["normalWall"].(obj), "sourceArea") < 334 || feature["sourceFeature"] != ids[0] || feature["midplane"] != true {
		t.Fatal(feature)
	}
	source := c.mustTool("inspect", obj{"what": "surfaces", "id": ids[0]})["surfaces"].([]any)[0].(obj)
	if source["consumedBy"] != ids[1] || source["normalWall"] == nil {
		t.Fatal(source)
	}
	bad := obj{"action": "update", "featureId": ids[1], "params": obj{"thickness": 30}}
	before := s.State()
	if _, failed, _ := c.callTool("manage_feature", bad); !failed {
		t.Fatal("committed a fold")
	}
	if _, failed, _ := c.callTool("inspect", obj{"what": "surfaces", "id": ids[1], "params": obj{"pole": []int{0, 0}}}); !failed {
		t.Fatal("wrong wall probe")
	}
	if s.State().Revision != before.Revision {
		t.Fatal("bad change mutated revision")
	}
	check(c.mustTool("inspect", probe))
}

func TestMCPMergedNormalWallBeforeAndAfterBoolean(t *testing.T) {
	if !exchange.Available() {
		t.Skip("OCCT worker not installed")
	}
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	// A plate with a post reaching halfway into it leaves an interior
	// wire on the lower offset face. Do not count the hole as skin area.
	res := c.mustTool("build_part", obj{"requireExact": true, "ops": []obj{
		{"type": "primitive", "kind": "box", "min": []float64{-2, -2, 0}, "max": []float64{2, 2, 10}},
		{"type": "feature", "kind": "surfaceNurbs", "net": obj{"degreeU": 1, "degreeV": 1, "points": [][][]float64{
			{{-4, -4, 10}, {4, -4, 10}}, {{-4, 4, 10}, {4, 4, 10}},
		}}},
		{"type": "feature", "kind": "thicken", "sourceFeature": "$op2", "midplane": true, "thickness": 1, "merge": true},
	}})
	id := res["createdIds"].([]any)[2]
	probe := c.mustTool("inspect", obj{"what": "surfaces", "id": id, "params": obj{"uv": []float64{.5, .5}}})
	tool := probe["normalWall"].(obj)
	if probe["stage"] != "beforeBoolean" || math.Abs(num(tool, "integralVolume")-64) > 1e-8 || math.Abs(num(tool, "sourceArea")-64) > 1e-8 {
		t.Fatal(probe)
	}
	m := c.mustTool("inspect", obj{"what": "exact"})["model"].(obj)
	if num(m, "solids") != 1 || math.Abs(num(m, "volume")-216) > 1e-6 || math.Abs(num(m, "area")-312) > 1e-6 {
		t.Fatal(m)
	}
}

func TestMCPInspectIncrementalExactRebuild(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	base := c.mustTool("create_primitive", obj{"kind": "box", "width": 40, "height": 30, "depth": 10, "requireExact": true})
	boss := c.mustTool("create_primitive", obj{"kind": "cylinder", "attach": "top", "radius": 8, "depth": 5})
	c.mustTool("create_primitive", obj{"kind": "cylinder", "attach": "top", "radius": 2, "depth": 20, "op": "cut"})
	before := c.mustTool("inspect", obj{"what": "rebuild"})
	if k := before["kernel"].(obj); num(k, "steps") != 3 || num(k, "cachedHistory") != 2 {
		t.Fatal(before)
	}
	c.mustTool("manage_feature", obj{"action": "update", "featureId": boss["createdId"], "params": obj{"depth": 8}})
	if _, bad, _ := c.callTool("inspect", obj{"what": "rebuild", "ifRevision": before["revision"]}); !bad {
		t.Fatal("stale revision accepted")
	}
	report := c.mustTool("inspect", obj{"what": "rebuild", "docId": base["docId"]})
	k := report["kernel"].(obj)
	if k["source"] != "occt" || num(k, "reusedSteps") != 1 || k["firstEvaluated"] != boss["createdId"] || k["retried"] == true || num(report, "issueCount") != 0 {
		t.Fatal(report)
	}
	want := 40*30*10 + math.Pi*(64*8-4*18)
	if got := num(k["metrics"].(obj), "volume"); math.Abs(got-want) > 1e-6 {
		t.Fatalf("wrong incremental result: %v, want %v", got, want)
	}
	data, _ := json.Marshal(report)
	if bytes.Contains(data, []byte("archive")) || bytes.Contains(data, []byte("positions")) || len(data) > 1400 {
		t.Fatalf("unbounded rebuild report %s", data)
	}
	c.mustTool("workspace", obj{"action": "force_rebuild"})
	fresh := c.mustTool("inspect", obj{"what": "rebuild"})["kernel"].(obj)
	if num(fresh, "reusedSteps") != 0 || num(fresh, "cachedHistory") != 0 || fresh["firstEvaluated"] != base["createdId"] || math.Abs(num(fresh["metrics"].(obj), "volume")-want) > 1e-6 {
		t.Fatal(fresh)
	}
}

func TestMCPBodyHistoryExactSelection(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	var args obj
	raw, err := os.ReadFile("testdata/advanced/body-selection.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	check := func(r obj, idx int, volume, x float64) {
		t.Helper()
		m := r["model"].(obj)
		if idx >= 0 && !reflect.DeepEqual(r["bodyIndices"], []any{float64(idx)}) {
			t.Fatal("missing scope", r)
		}
		if math.Abs(num(m, "volume")-volume) > 1e-5 {
			t.Fatal("wrong volume", r)
		}
		if mass, ok := r["massProperties"].(obj); ok && math.Abs(num(mass["centerOfMass"].(obj), "x")-x) > 1e-6 {
			t.Fatal("wrong centroid", r)
		}
	}
	args["dryRun"], args["inspect"] = true, obj{"what": "exact", "params": obj{"bodyIndices": []int{0}, "density": 7850}}
	unchangedSketch(t, s, func() {
		trial := c.mustTool("build_part", args)
		if trial["inspection"] == nil || trial["committed"] != false {
			t.Fatal(trial)
		}
		check(trial["inspection"].(obj), 0, 12000, 25)
	})
	delete(args, "dryRun")
	delete(args, "inspect")
	c.mustTool("build_part", args)
	v := s.State()
	if len(v.Bodies) != 2 {
		t.Fatal("lost unselected body")
	}
	scope := obj{"docId": v.DocID, "ifRevision": v.Revision, "bodyIndices": []int{0}}
	r := c.mustTool("inspect", obj{"what": "exact", "params": scope})
	check(r, 0, 12000, 25)
	check(c.mustTool("inspect", obj{"what": "exact", "bodyIndex": 1}), 1, 48000, 20)
	check(c.mustTool("inspect", obj{"what": "exact"}), -1, 60000, 21)
	if s.State().Revision != v.Revision {
		t.Fatal("inspection modified the document")
	}
	features := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
	last := features[len(features)-1].(obj)
	if num(last, "inputBodyCount") != 3 || len(last["bodyRefs"].([]any)) != 2 || last["combineOp"] != "subtract" {
		t.Fatal(last)
	}
	for _, format := range []string{"step-exact", "iges"} {
		ext := map[string]string{"step-exact": "step", "iges": "iges"}[format]
		dst := filepath.Join(t.TempDir(), "part."+ext)
		result := c.mustTool("export", obj{"format": format, "path": dst, "params": scope})["exact"].(obj)
		check(result, 0, 12000, 25)
		if math.Abs(num(result["readback"].(obj), "volume")-12000) > 1e-4 {
			t.Fatal(result)
		}
		scope["skipReadback"] = true
		quick := c.mustTool("export", obj{"format": format, "path": dst, "params": scope})
		delete(scope, "skipReadback")
		if quick["readbackVerified"] != false || !reflect.DeepEqual(quick["exact"].(obj)["bodyIndices"], []any{float64(0)}) {
			t.Fatal(quick)
		}
		snap, err := newSolid().OpenPath(dst)
		if err != nil || snap.Imported == nil || snap.Imported.Metrics.Solids != 1 || math.Abs(snap.Imported.Metrics.Volume-12000) > 1e-4 {
			t.Fatal("incorrect quick selection", err, snap.Imported)
		}
	}
	scope["ifRevision"] = v.Revision - 1
	if _, failed, _ := c.callTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "guard.step"), "params": scope}); !failed {
		t.Fatal("stale selection")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("workspace", obj{"action": "redo"})
	check(c.mustTool("inspect", obj{"what": "exact", "bodyIndex": 0}), 0, 12000, 25)
	doc := filepath.Join(t.TempDir(), "selection.osd")
	if err := s.SavePath(doc); err != nil {
		t.Fatal(err)
	}
	offline := referenceClient(t, newSolid())
	offline.mustTool("workspace", obj{"action": "open", "path": doc})
	check(offline.mustTool("inspect", obj{"what": "exact", "bodyIndex": 1}), 1, 48000, 20)
}

func TestMCPAssemblyMachining(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	c := referenceClient(t, newSolid())
	c.mustTool("workspace", obj{"action": "new", "docKind": "assembly"})
	c.mustTool("assembly", obj{"action": "insert", "presetKind": "block", "fixed": true})
	id := c.mustTool("assembly", obj{"action": "insert", "presetKind": "block", "fixed": true, "pos": []int{0, 0, 30}})["createdId"]
	cut := c.mustTool("assembly", obj{"action": "assembly_cut", "params": obj{"profileKind": "rect", "width": 6, "height": 5, "through": true, "planeOrigin": obj{"z": 60}, "scopeCompIds": []any{id}, "requireExact": true}})
	c.mustTool("assembly", obj{"action": "assembly_cut", "featureId": cut["createdId"], "params": obj{"width": 8, "requireExact": true}})
	c.mustTool("assembly", obj{"action": "assembly_hole_series", "params": obj{"planeOrigin": obj{"z": 60}, "center": obj{"x": 12}, "holeDiameter": 4, "through": true, "requireExact": true}})
	pair := c.mustTool("assembly", obj{"action": "clearance", "params": obj{"requireExact": true}})
	if num(pair, "contactCount") != 1 || num(pair, "totalVolume") != 0 {
		t.Fatal(pair)
	}
	r := c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "machined.step")})["exact"].(obj)
	if math.Abs(num(r["readback"].(obj), "volume")-(96000-8*5*30-240*math.Pi)) > 1e-4 || num(r, "instances") != 2 {
		t.Fatal(r)
	}
}

func TestMCPSheetMiterRipAndRefold(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	spec := cad.SheetSpec{Lengths: []float64{80}, Angles: []float64{}, Width: 60, Thickness: 2, InsideRadius: 3, KFactor: .4}
	f := map[string]any{"kind": "sheet", "sheet": spec, "sheetOps": []cad.SheetForm{{Kind: "miter", Length: 15, Angle: 90, MiterAngle: 30}}}
	c.mustTool("build_part", map[string]any{"ops": []any{map[string]any{"type": "feature", "params": f}}})
	id := s.State().Features[0].ID
	update := func(data any) map[string]any {
		return map[string]any{"action": "update", "featureId": id, "params": data}
	}
	before := c.mustTool("inspect", map[string]any{"what": "flat"})
	c.mustTool("manage_feature", update(map[string]any{"sheetOps": []cad.SheetForm{{Kind: "rip", At: 27, Gap: 2, Length: 8}}}))
	after := c.mustTool("inspect", map[string]any{"what": "flat"})
	if num(after, "outlineCount") != 10 || len(after["outline"].([]any)) != 10 || math.Abs(num(before, "netArea")-num(after, "netArea")-16) > 1e-6 {
		t.Fatal(after)
	}
	rev := s.State().Revision
	overlap := update(map[string]any{"sheetOps": []cad.SheetForm{{Kind: "rip", At: 28, Gap: 2, Length: 9}}})
	if r := c.rpc("tools/call", map[string]any{"name": "manage_feature", "arguments": overlap}); r.Error == nil || r.Error.Code != -32602 || s.State().Revision != rev {
		t.Fatal("overlap was applied")
	}
	c.mustTool("manage_feature", update(map[string]any{"sheet": map[string]any{"endCuts": []cad.SheetEndCut{{Kind: "rip", Edge: "end", Gap: 1, Depth: 7, At: 25}}}}))
	if got := c.mustTool("inspect", map[string]any{"what": "flat", "limit": 3}); num(got, "outlineCount") != 8 || len(got["outline"].([]any)) != 3 || got["truncated"] != true {
		t.Fatal(got)
	}
	last := c.mustTool("inspect", map[string]any{"what": "flat", "limit": 3, "params": map[string]any{"start": 6}})
	if len(last["outline"].([]any)) != 2 || last["truncated"] != false || num(last, "start") != 6 || last["nextStart"] != nil {
		t.Fatal(last)
	}
	if got := c.rpc("tools/call", map[string]any{"name": "inspect", "arguments": map[string]any{"what": "flat", "params": map[string]any{"start": -1}}}); got.Error == nil {
		t.Fatal("accepted negative sheet offset")
	}
	c.mustTool("manage_feature", update(map[string]any{"sheetOps": []cad.SheetForm{{Kind: "curl", Edge: "start", Angle: -270, Length: 1.5, Radius: 4}}}))
	rolled := c.mustTool("inspect", map[string]any{"what": "flat"})
	b := rolled["bends"].([]any)[0].(map[string]any)
	if b["kind"] != "curl" || b["noDeduction"] != true || math.Abs(num(b, "allowance")-4.8*1.5*math.Pi) > 1e-6 {
		t.Fatal(rolled)
	}
}

func TestMCPWeldBead(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	in := weldmentCorner(t, s)
	c := referenceClient(t, s)
	bead := c.mustTool("create_feature", obj{"kind": "weldBead", "faceTopoIds": []cad.TopoID{in.Faces[0].TopoID, in.Faces[1].TopoID}, "params": obj{"weldLeg": 4, "weldLength": 10, "weldPitch": 18, "weldOffset": 3}})
	id := str(bead, "createdId")
	inspect := func(want float64) {
		t.Helper()
		list, failed, raw := c.callTool("inspect", obj{"what": "cut_list"})
		if failed || num(list, "weldLengthMm") != want || strings.Contains(raw, "positions") {
			t.Fatal(raw)
		}
	}
	inspect(30)
	c.mustTool("manage_feature", obj{"featureId": id, "action": "update", "params": obj{"weldment": obj{"weldLength": 0, "weldPitch": 0, "weldLeg": 3, "weldOffset": 2}}})
	inspect(48)
}

func TestMCPPlasticAndWall(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	ref := moldedBase(t, s)
	c := referenceClient(t, s)
	report := c.mustTool("inspect", obj{"what": "wall", "params": obj{"faceTopoId": ref.TopoID, "minimum": 2, "maximum": 4, "samples": 64}})
	if num(report, "accepted") != 64 || num(report, "mean") != 3 || report["markers"] != nil {
		t.Fatal(report)
	}
	body := c.mustTool("inspect", obj{"what": "wall", "params": obj{"wholeBody": true, "minimum": 2, "maximum": 4}})
	if body["wholeBody"] != true || num(body, "measuredFaces") != 2 || num(body, "thick") != 0 || num(body, "obstructed") == 0 ||
		num(body, "accepted")+num(body, "rejected") != 512 || body["markers"] != nil {
		t.Fatal(body)
	}
	f := obj{"kind": "plastic", "faceTopoId": ref.TopoID, "plastic": moldedParts()[0]}
	c.mustTool("build_part", obj{"ops": []any{obj{"type": "feature", "params": f}}})
	id := s.State().Features[1].ID
	c.mustTool("manage_feature", obj{"action": "update", "featureId": id, "params": obj{"plastic": obj{"thickness": 1.5}}})
	info := c.mustTool("inspect", obj{"what": "features", "featureId": id})["features"].([]any)[0].(obj)
	if num(info["plasticRules"].(obj), "outerDiameter") != 6 || num(info["plastic"].(obj), "x") != -25 {
		t.Fatal(info)
	}
	ref = housingSupport(t, s.State())
	c.mustTool("create_feature", obj{"kind": "plastic", "faceTopoId": ref.TopoID, "params": obj{"plastic": moldedParts()[2]}})
	if len(s.State().Bodies) != 1 || len(s.State().Features) != 3 {
		t.Fatal("merge failed")
	}
	c.mustTool("inspect", obj{"what": "schema", "kind": "plastic"})
	c.mustTool("inspect", obj{"what": "schema", "kind": "wall"})
}

func TestMCPPowerTransmission(t *testing.T) {
	s, _, in := driveFixture(t)
	c := referenceClient(t, s)
	input := map[string]any{"action": "mate", "mateKind": "belt", "refA": in.RefA, "refB": in.RefB, "params": map[string]any{"transmission": map[string]any{"diameterA": 16, "diameterB": 32}}}
	out := c.mustTool("assembly", input)
	id := str(out, "createdId")
	if id == "" {
		t.Fatal(out)
	}
	driven := c.mustTool("assembly", map[string]any{"action": "drive_mate", "mateId": id, "value": 450})
	d := driven["drive"].(map[string]any)
	if math.Abs(num(d, "angleB")-225) > 1e-6 {
		t.Fatal(d)
	}
	row := c.mustTool("assembly", map[string]any{"action": "inspect"})["mates"].([]any)[0].(map[string]any)
	if num(row["transmission"].(map[string]any), "diameterA") != 16 || num(row["drive"].(map[string]any)["path"].(map[string]any), "centers") != 30 {
		t.Fatal(row)
	}
	input["action"], input["mateId"], input["mateKind"] = "update_mate", id, "chain"
	input["params"] = map[string]any{"transmission": map[string]any{"teethA": 12, "teethB": 24, "pitch": 3}}
	c.mustTool("assembly", input)
	rev := s.State().Revision
	for _, bad := range []any{map[string]any{"pitch": 3, "teethA": 10.5, "teethB": 12}, map[string]any{"pitch": 3, "teethA": 12, "teethB": 10, "mismatch": 2}, nil} {
		input["params"] = map[string]any{"transmission": bad}
		reply := c.rpc("tools/call", map[string]any{"name": "assembly", "arguments": input})
		var problem struct {
			IsError bool `json:"isError"`
		}
		if (reply.Error == nil && (json.Unmarshal(reply.Result, &problem) != nil || !problem.IsError)) || s.State().Revision != rev {
			t.Fatal("accepted", bad)
		}
	}
	cam, initial, a, b := pairAssembly(t, "shaft", "block", cad.V3(0, 35, 0))
	cc := referenceClient(t, cam)
	axis := cad.MateRef{ComponentID: b, RefKind: "axis", LocalAxis: cad.V3(0, 1, 0)}
	added := cc.mustTool("assembly", map[string]any{"action": "mate", "mateKind": "cam", "refA": cylinderFace(t, initial, a, 10), "refB": axis,
		"params": map[string]any{"transmission": map[string]any{"lift": 8, "riseDeg": 90, "dwellDeg": 60, "returnDeg": 90}}})
	cc.mustTool("assembly", map[string]any{"action": "drive_mate", "mateId": str(added, "createdId"), "driver": "A", "value": 120})
	assertServiceDrive(t, cam.State(), 120, 0, 8)
}

func TestMCPMotionStudy(t *testing.T) {
	s := newSolid()
	initial, err := s.NewDoc("driveTrain")
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	inspect := c.mustTool("assembly", objMap{"action": "inspect"})
	if num(inspect["study"].(objMap), "rpm") != 30 {
		t.Fatal(inspect)
	}
	c.mustTool("inspect", objMap{"what": "schema", "kind": "motion_study"})
	rows, bad, text := c.callTool("assembly", objMap{"action": "motion_study", "params": objMap{"channel": 6, "start": 30, "limit": 3}})
	if bad || len(text) > 2048 || strings.Contains(text, "poses") || rows["analytic"] != true || num(rows, "frameCount") != 61 || num(rows, "nextStart") != 33 {
		t.Fatal(text)
	}
	frame := rows["samples"].([]any)[0].([]any)
	if frame[0].(float64) != 1 || math.Abs(frame[1].(float64)-10) > 1e-6 || s.State().Revision != initial.Revision {
		t.Fatal(frame)
	}
	for _, p := range []objMap{{"study": nil}, {"study": objMap{"unknown": 1}}, {"channel": -1}, {"frame": 0}, {"mode": "apply"}, {"limit": 33}, {"mode": "remove", "study": *initial.Assembly.Study}, {"mode": "save", "test": true}} {
		reply := c.rpc("tools/call", objMap{"name": "assembly", "arguments": objMap{"action": "motion_study", "params": p}})
		if reply.Error == nil || s.State().Revision != initial.Revision {
			t.Fatal("accepted", p)
		}
	}
	study := *initial.Assembly.Study
	study.RPM = -30
	c.mustTool("assembly", objMap{"action": "motion_study", "params": objMap{"mode": "save", "study": study}})
	if v := s.State(); v.Assembly.Study.RPM != -30 || v.Assembly.Mates[10].Drive.Travel != 0 {
		t.Fatal("save mutated pose")
	}
	path := filepath.Join(t.TempDir(), "curve.csv")
	c.mustTool("export", objMap{"format": "motion-csv", "path": path})
	if b, e := os.ReadFile(path); e != nil || bytes.Count(b, []byte("\n")) != 62 {
		t.Fatal(e, len(b))
	}
	c.mustTool("assembly", objMap{"action": "motion_study", "params": objMap{"mode": "apply", "frame": 30}})
	if math.Abs(s.State().Assembly.Mates[10].Drive.Travel-10) > 1e-5 {
		t.Fatal("not applied")
	}
	c.mustTool("assembly", objMap{"action": "motion_study", "params": objMap{"mode": "remove"}})
	if s.State().Assembly.Study != nil {
		t.Fatal("not removed")
	}
}

func TestMCPSheetPerpendicularFlanges(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	p := cad.SheetSpec{Lengths: []float64{80}, Angles: []float64{}, Width: 60, InsideRadius: 3, Thickness: 2, KFactor: .5}
	ops := []cad.SheetForm{
		{Kind: "miter", Edge: "near", Angle: 90, Length: 14, MiterAngle: 45, Side: "near"},
		{Kind: "flange", Edge: "end", Angle: 90, Length: 10},
	}
	f := map[string]any{"kind": "sheet", "sheet": p, "sheetOps": ops}
	c.mustTool("build_part", map[string]any{"ops": []any{map[string]any{"type": "feature", "params": f}}})
	id := s.State().Features[0].ID
	update := func(data any) map[string]any {
		return map[string]any{"action": "update", "featureId": id, "params": data}
	}
	c.mustTool("manage_feature", update(map[string]any{"sheetOps": []cad.SheetForm{
		{Kind: "flange", Edge: "start", Angle: 90, Length: 10},
		{Kind: "flange", Edge: "far", Angle: -90, Length: 10, Segment: 2},
	}}))
	flat := c.mustTool("inspect", map[string]any{"what": "flat"})
	if num(flat, "bendCount") != 4 || num(flat, "outlineCount") != 13 {
		t.Fatal(flat)
	}
	b := flat["bends"].([]any)[3].(map[string]any)
	if b["edge"] != "far" || b["from"] == nil || b["to"] == nil {
		t.Fatal(b)
	}
	rev := s.State().Revision
	dup := update(map[string]any{"sheetOps": []cad.SheetForm{{Kind: "flange", Edge: "far", Angle: 90, Length: 10}}})
	if r := c.rpc("tools/call", map[string]any{"name": "manage_feature", "arguments": dup}); r.Error == nil || r.Error.Code != -32602 || s.State().Revision != rev {
		t.Fatal("allowed a duplicate side")
	}
	// A replacement row intentionally omits all old miter and radius fields.
	c.mustTool("manage_feature", update(map[string]any{"sheet": map[string]any{"sideFlanges": []cad.SheetSideFlange{{Edge: "near", PanelKey: 1, Angle: 90, Length: 10}}}}))
	in, err := s.GetFeature(id)
	if err != nil || len(in.Sheet.SideFlanges) != 1 || in.Sheet.SideFlanges[0].MiterAngle != 0 || in.Sheet.SideFlanges[0].Side != "" {
		t.Fatal(in.Sheet, err)
	}
}

func TestMCPMotionStudyKeys(t *testing.T) {
	s := newSolid()
	start, err := s.NewDoc("driveTrain")
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	study := objMap{"mateId": start.Assembly.Study.MateID, "driver": "A", "profile": "keyframes", "rpm": 30, "duration": 2, "fps": 8}
	for _, k := range []objMap{{"time": 0}, {"time": 0, "percent": nil}, {"time": 0, "percent": 10, "speed": 0}} {
		study["keys"] = []objMap{k, {"time": 2, "percent": 100}}
		reply := c.rpc("tools/call", objMap{"name": "assembly", "arguments": objMap{"action": "motion_study", "params": objMap{"study": study, "mode": "save"}}})
		if reply.Error == nil || s.State().Revision != start.Revision {
			t.Fatal("accepted invalid motor point", k)
		}
	}
	study["keys"] = []objMap{{"time": 0, "percent": 0}, {"time": .5, "percent": 100}, {"time": 1, "percent": 100}, {"time": 1.5, "percent": -100}, {"time": 2, "percent": 0}}
	rows := c.mustTool("assembly", objMap{"action": "motion_study", "params": objMap{"study": study, "start": 10, "limit": 1}})
	frame := rows["samples"].([]any)[0].([]any)
	if num(rows, "nextStart") != 11 || frame[0] != 1.25 || frame[1] != 157.5 || frame[2] != 0. || frame[3] != -720. || s.State().Revision != start.Revision {
		t.Fatal("keyframe sample", rows)
	}
	c.mustTool("assembly", objMap{"action": "motion_study", "params": objMap{"study": study, "mode": "save"}})
	rows = c.mustTool("assembly", objMap{"action": "motion_study", "params": objMap{"start": 16}})
	if rows["samples"].([]any)[0].([]any)[1] != 90. {
		t.Fatal(rows)
	}
	out := c.mustTool("assembly", objMap{"action": "inspect"})
	if len(out["study"].(objMap)["keys"].([]any)) != 5 {
		t.Fatal("missing keys", out["study"])
	}
}

func TestMCPWeldBeadSection(t *testing.T) {
	s := newSolid()
	in := weldmentCorner(t, s)
	c := referenceClient(t, s)
	c.mustTool("inspect", objMap{"what": "schema", "kind": "weldBead"})
	reply := c.mustTool("create_feature", objMap{"kind": "weldBead", "faceTopoIds": []cad.TopoID{in.Faces[0].TopoID, in.Faces[1].TopoID},
		"params": objMap{"weldLeg": 3, "weldLeg2": 4, "weldOffset": 3, "weldEndOffset": 7}})
	id := str(reply, "createdId")
	check := func(want, area, throat float64) {
		t.Helper()
		list := c.mustTool("inspect", objMap{"what": "cut_list"})
		rows := list["items"].([]any)
		sec := rows[len(rows)-1].(objMap)["weldSection"].(objMap)
		if num(list, "weldLengthMm") != want || math.Abs(num(sec, "areaMm2")-area) > 1e-6 || math.Abs(num(sec, "throat")-throat) > 1e-6 {
			t.Fatal(list)
		}
	}
	check(40, 6, 2.4)
	c.mustTool("manage_feature", objMap{"featureId": id, "action": "update", "params": objMap{"weldment": objMap{
		"weldLeg": 0, "weldLeg2": 0, "weldThroat": 3, "weldOffset": 3, "weldEndOffset": 6, "weldLength": 10, "weldPitch": 18}}})
	check(20, 9, 3)
}

func TestMCPPlasticRibbedBoss(t *testing.T) {
	s := newSolid()
	ref := moldedBase(t, s)
	c := referenceClient(t, s)
	help := c.mustTool("inspect", objMap{"what": "schema", "kind": "plastic"})
	if !strings.Contains(fmt.Sprint(help), "ribCount") {
		t.Fatal(help)
	}
	f := objMap{"kind": "plastic", "faceTopoId": ref.TopoID, "plastic": reinforcedBoss()}
	c.mustTool("build_part", objMap{"ops": []any{objMap{"type": "feature", "params": f}}})
	id := s.State().Features[1].ID
	read := func() objMap {
		return c.mustTool("inspect", objMap{"what": "features", "featureId": id})["features"].([]any)[0].(objMap)
	}
	info := read()
	if num(info, "ribSpacingDeg") != 90 || num(info["plasticRules"].(objMap), "ribRatio") != .5 || num(info["plasticRules"].(objMap), "ribReach") != 7.75 {
		t.Fatal(info)
	}
	update := func(fields objMap) objMap {
		return objMap{"action": "update", "featureId": id, "params": objMap{"plastic": fields}}
	}
	c.mustTool("manage_feature", update(objMap{"ribCount": 6, "ribLength": 4}))
	info = read()
	if num(info, "ribSpacingDeg") != 60 || num(info["plastic"].(objMap), "ribThickness") != 1.25 || num(info["plasticRules"].(objMap), "ribReach") != 6.75 {
		t.Fatal(info)
	}
	before := s.State().Revision
	if reply := c.rpc("tools/call", objMap{"name": "manage_feature", "arguments": update(objMap{"ribCount": 2.5})}); reply.Error == nil || reply.Error.Code != -32602 || before != s.State().Revision {
		t.Fatal("fractional count should be rejected before modelling", reply.Error)
	}
	for _, invalid := range []objMap{{"ribThickness": 3.5}, {"ribCount": 0, "ribLength": 1}} {
		if _, failed, _ := c.callTool("manage_feature", update(invalid)); !failed || before != s.State().Revision {
			t.Fatal("invalid patch committed", invalid)
		}
	}
	c.mustTool("manage_feature", update(objMap{"ribCount": 0}))
	info = read()
	boss := info["plastic"].(objMap)
	if info["ribSpacingDeg"] != nil || boss["ribCount"] != nil || boss["ribLength"] != nil || boss["ribThickness"] != nil || num(boss, "bore") != 3 {
		t.Fatal(info)
	}
}

func TestMCPCamCurve(t *testing.T) {
	s := newSolid()
	start, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	c.mustTool("inspect", objMap{"what": "schema", "kind": "cam_curve"})
	spec := objMap{"lift": 10, "camLaw": "poly345"}
	params := objMap{"transmission": spec, "rpm": 30, "limit": 3}
	rows, bad, text := c.callTool("assembly", objMap{"action": "cam_curve", "params": params})
	if bad || len(text) > 1600 || num(rows, "period") != 2 || num(rows, "nextStart") != 3 || num(rows, "pointCount") < 180 ||
		math.Abs(num(rows, "peakSpeed")-18.75) > 1e-9 || math.Abs(num(rows, "peakAcceleration")-100/math.Sqrt(3)) > 1e-9 ||
		rows["accelerationJump"] != false || rows["law"] != "poly345" || len(rows["points"].([]any)) != 3 {
		t.Fatal(text)
	}
	end := int(num(rows, "pointCount")) - 1
	params["start"] = end
	last := c.mustTool("assembly", objMap{"action": "cam_curve", "params": params})
	if last["nextStart"] != nil || num(last["points"].([]any)[0].(objMap), "time") != 2 {
		t.Fatal(last)
	}
	for _, p := range []objMap{{}, {"transmission": spec, "start": end + 1}, {"transmission": spec, "limit": 17}, {"transmission": spec, "frame": 1}, {"transmission": spec, "rpm": nil}, {"transmission": objMap{"lift": 10, "profile": "poly345"}}} {
		reply := c.rpc("tools/call", objMap{"name": "assembly", "arguments": objMap{"action": "cam_curve", "params": p}})
		if reply.Error == nil {
			t.Fatal("accepted", p)
		}
	}
	path := filepath.Join(t.TempDir(), "trial.csv")
	request := objMap{"format": "cam-csv", "path": path, "params": params}
	if reply := c.rpc("tools/call", objMap{"name": "export", "arguments": request}); reply.Error == nil {
		t.Fatal("paged export")
	}
	delete(params, "start")
	delete(params, "limit")
	c.mustTool("export", request)
	data, err := os.ReadFile(path)
	if err != nil || bytes.Count(data, []byte("\n")) != end+2 || !bytes.HasPrefix(data, []byte("angle_deg,time_s,phase,travel_mm")) || s.State().Revision != start.Revision {
		t.Fatal(err)
	}
	params["rpm"] = 0
	if _, bad, _ := c.callTool("export", request); !bad {
		t.Fatal("invalid rpm")
	}
	if latest, err := os.ReadFile(path); err != nil || !bytes.Equal(data, latest) {
		t.Fatal("overwritten")
	}
}

func TestMCPSheetStage(t *testing.T) {
	s := newSolid()
	snap, err := s.OpenPath(filepath.Join("testdata", "mechanical", "tray.osd"))
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	c.mustTool("inspect", objMap{"what": "schema", "kind": "flat"})
	in := objMap{"unfold": []int{1, 4}, "fixedPanel": 2, "percent": 50}
	params := objMap{"stage": in}
	args := objMap{"what": "flat", "params": params, "limit": 2}
	out, bad, text := c.callTool("inspect", args)
	if bad || len(text) > 1500 || strings.Contains(text, "positions") || num(out, "percent") != 50 || num(out, "bendCount") != 4 || num(out, "panelCount") != 3 || num(out, "nextStart") != 2 || num(out, "revision") != float64(snap.Revision) {
		t.Fatal(text)
	}
	rows := out["bends"].([]any)
	if len(rows) != 2 || math.Abs(num(rows[0].(objMap), "angle")) != 45 || math.Abs(num(rows[1].(objMap), "angle")) != 90 {
		t.Fatal(rows)
	}
	args["start"] = 2
	end := c.mustTool("inspect", args)
	tail := end["bends"].([]any)[1].(objMap)
	if end["nextStart"] != nil || tail["selected"] != true || math.Abs(num(tail, "angle")) != 45 || tail["from"] == nil || tail["edge"] == nil {
		t.Fatal(end)
	}
	for _, v := range []any{nil, objMap{}, objMap{"unfold": nil}, objMap{"unfold": []int{1}, "typo": true}, objMap{"percent": nil, "unfold": []int{1}}} {
		params["stage"] = v
		if r := c.rpc("tools/call", objMap{"name": "inspect", "arguments": args}); r.Error == nil {
			t.Fatal("accepted", v)
		}
	}
	params["stage"] = objMap{"unfold": []int{1, 1}}
	if _, bad, _ := c.callTool("inspect", args); !bad {
		t.Fatal("accepted repeated bend")
	}
	params["stage"] = objMap{"unfold": []int{}}
	if n := c.mustTool("inspect", args); num(n, "fixedPanel") != 2 {
		t.Fatal(n)
	}
	flat := c.mustTool("inspect", objMap{"what": "flat"})
	if flat["netArea"] == nil || flat["meshBounds"] != nil || s.State().Revision != snap.Revision {
		t.Fatal("stage leaked to flat")
	}
}

func TestMCPSpatialCornerSweep(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	params := obj{"kind": "sweep", "plane": "right", "profile": obj{"kind": "circle", "radius": 4},
		"pathPoints3d": [][]int{{0, 0, 0}, {40, 0, 0}, {40, 30, 20}}}
	c.mustTool("build_part", obj{"ops": []obj{{"type": "feature", "params": params}}})
	state := s.State()
	if len(state.Features) != 1 || len(state.Bodies) != 1 || state.ExactReadiness.ExactCount != 1 || state.ExactReadiness.Ready != exchange.Available() {
		t.Fatal(state.ExactReadiness, state.Warnings)
	}
	f := c.mustTool("inspect", obj{"what": "features", "featureId": state.Features[0].ID})["features"].([]any)[0].(obj)
	if f["pathKind"] != "sketch3d" || f["pathSketchId"] == "" || num(f, "pathLines") != 2 || f["bendRadius"] != nil {
		t.Fatal(f)
	}
	if exchange.Available() {
		report, err := s.InspectExact()
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(report.Model.Volume-3263.106480961754) > 1e-5 {
			t.Fatal(report.Model)
		}
	}
}

func TestMCPConicSlotExample(t *testing.T) {
	requireOCCT(t)
	raw, err := os.ReadFile("testdata/advanced/conic-slot.json")
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	referenceClient(t, s).mustTool("build_part", args)
	report, err := s.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	// A 120-degree radius-6 arc of width 2, including two semicircles.
	want := 12 * (406.0894196517056 - 9*math.Pi)
	if report.Model.Solids != 1 || math.Abs(report.Model.Volume-want) > 1e-5 {
		t.Fatalf("want one solid with volume %.9f: %+v", want, report.Model)
	}
}

func TestMCPSolidWorksDisplayedAssembly(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	for _, file := range []string{"testdata/r5/flanged-slide.osa", "testdata/advanced/flexible-pair.osa"} {
		t.Run(filepath.Base(file), func(t *testing.T) {
			s := newSolid()
			before, err := s.OpenPath(file)
			if err != nil {
				t.Fatal(err)
			}
			c := referenceClient(t, s)
			if c.mustTool("workspace", obj{"action": "status"})["solidWorksExplodedView"] != true {
				t.Fatal("missing exploded assembly capability")
			}
			tab := s.ws.activeTab()
			original, err := tab.asmDoc.ExactAssemblyWithSheets(tab.asmBuild)
			if err != nil {
				t.Fatal(err)
			}
			id := before.Assembly.Components[0].ID
			view, err := s.AddExplodedView("展示")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.AddExplodeStep(view.Created, cad.ExplodeStep{ComponentIDs: []string{id}, Direction: cad.V3(0, 1, 0), Distance: 85}); err != nil {
				t.Fatal(err)
			}
			inspect := func() obj { return c.mustTool("assembly", obj{"action": "inspect"}) }
			c.mustTool("assembly", obj{"action": "explode", "params": obj{"explodeFactor": .4}})
			report := inspect()
			if report["explodeName"] != "展示" || report["explodeViewId"] != view.Created || num(report, "explodeFactor") != .4 || num(report, "explodeStepCount") != 1 {
				t.Fatal(report)
			}
			row := report["components"].([]any)[0].(obj)
			if math.Abs(row["displayPos"].([]any)[1].(float64)-row["pos"].([]any)[1].(float64)-34) > 1e-6 {
				t.Fatal(row)
			}
			dir := t.TempDir()
			src := filepath.Join(dir, "editable.osa")
			c.mustTool("workspace", obj{"action": "save", "path": src})
			other := newSolid()
			reopened, err := other.OpenPath(src)
			if err != nil || reopened.Assembly.ExplodeFactor != .4 {
				t.Fatal("saved view", err)
			}
			for _, factor := range []float64{.4, 1, 0} {
				c.mustTool("assembly", obj{"action": "explode", "params": obj{"explodeFactor": factor}})
				dst := filepath.Join(dir, fmt.Sprintf("view-%.1f.SLDASM", factor))
				out := c.mustTool("export", obj{"format": "sldasm", "path": dst})
				if num(out, "explodeFactor") != factor || out["scope"] != "fixed instances" {
					t.Fatal(out)
				}
				doc, _, err := exchange.ImportSolidWorksAssembly(context.Background(), dst, exchange.SolidWorksAssemblyOptions{})
				if err != nil {
					t.Fatal(err)
				}
				loaded, err := doc.ExactAssemblyWithSheets(doc.Rebuild(nil))
				if err != nil {
					t.Fatal(err)
				}
				if len(loaded.Instances) != len(original.Instances) || len(loaded.Groups) != len(original.Groups) {
					t.Fatal("changed hierarchy")
				}
				for j, inst := range original.Instances {
					expected := inst.Pose.Pos
					if inst.ID == id || strings.HasPrefix(inst.ID, id+"/") {
						expected.Y += factor * 85
					}
					if actual := loaded.Instances[j].Pose.Pos; actual.Dist(expected) > 1e-6 {
						t.Fatal(factor, inst.ID, actual, expected)
					}
				}
				if len(original.Groups) > 1 {
					want := original.Groups[1].Pose.Pos
					want.Y += factor * 85
					if loaded.Groups[1].Pose.Pos.Dist(want) > 1e-6 {
						t.Fatal("wrong subassembly position")
					}
				}
			}
			after, err := tab.asmDoc.ExactAssemblyWithSheets(tab.asmBuild)
			if err != nil || after.Instances[0].Pose != original.Instances[0].Pose {
				t.Fatal("physical placement changed", err)
			}
		})
	}
}

func TestMCPSolidWorksRenamedReferences(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	path, dir, _ := swRenamedFixture(t)
	open := func(args obj) obj {
		t.Helper()
		return c.mustTool("workspace", obj{"action": "open", "path": path, "params": args})
	}
	before := s.State()
	if c.mustTool("workspace", obj{"action": "status"})["solidWorksRenamedParts"] != true || !strings.Contains(fmt.Sprint(c.mustTool("inspect", obj{"what": "schema", "kind": "sldasm"})), "onlyRenamed") {
		t.Fatal("missing discovery for renamed references")
	}
	roots := []string{dir}
	if rep := open(obj{"reportOnly": true}); num(rep, "missing") != 2 || num(rep, "missingFileNames") != 1 || rep["renamedInstances"] != nil {
		t.Fatal(rep)
	}
	report := open(obj{"reportOnly": true, "searchRoots": roots, "onlyRenamed": true, "limit": 1})
	if num(report, "renamedInstances") != 2 || num(report, "matching") != 2 || report["more"] != true || num(report, "missing") != 0 || strings.Contains(fmt.Sprint(report), dir) {
		t.Fatal(report)
	}
	row := report["instances"].([]any)[0].(obj)
	if row["source"].(obj)["resolvedFile"] != "改名.sLdPrT" || row["source"].(obj)["file"] != "Part5.SLDPRT" || row["status"] != "available" {
		t.Fatal(row)
	}
	if issues := open(obj{"reportOnly": true, "searchRoots": roots, "onlyIssues": true}); num(issues, "matching") != 0 || s.State().DocID != before.DocID {
		t.Fatal(issues)
	}
	for _, params := range []obj{{"onlyRenamed": true, "searchRoots": roots}, {"onlyRenamed": true, "reportOnly": true}, {"onlyRenamed": true, "onlyIssues": true, "reportOnly": true, "searchRoots": roots}} {
		resp := c.rpc("tools/call", obj{"name": "workspace", "arguments": obj{"action": "open", "path": path, "params": params}})
		if resp.Error == nil || resp.Error.Code != mcp.ErrCodeInvalidParams {
			t.Fatal("accepted incompatible reference filters", params)
		}
	}
	imported := open(obj{"searchRoots": roots})
	result := imported["import"].(obj)
	refs := c.mustTool("workspace", obj{"action": "references", "docId": imported["docId"], "params": obj{"offset": 1, "limit": 1}})
	if num(refs, "count") != 2 || refs["more"] != false || num(refs, "offset") != 1 {
		t.Fatal(refs)
	}
	summary := c.mustTool("workspace", obj{"action": "references", "docId": imported["docId"], "params": obj{"reportOnly": true}})
	if num(summary, "count") != 2 || len(summary["rows"].([]any)) != 0 || num(summary, "archiveBytes") <= 0 ||
		num(summary, "referencedBytes") != 2*num(summary, "archiveBytes") || refs["archiveBytes"] != summary["archiveBytes"] || refs["referencedBytes"] != summary["referencedBytes"] {
		t.Fatal("expected complete archive totals without duplicating shared data", summary, refs)
	}
	for _, p := range []obj{{"limit": 1, "reportOnly": true}, {"offset": 1, "reportOnly": true}} {
		resp := c.rpc("tools/call", obj{"name": "workspace", "arguments": obj{"action": "references", "params": p}})
		if resp.Error == nil || resp.Error.Code != mcp.ErrCodeInvalidParams {
			t.Fatal("accepted pagination with reportOnly", p)
		}
	}
	if r := refs["rows"].([]any)[0].(obj); r["file"] != "改名.sLdPrT" || r["original"] != "Part5.SLDPRT" || r["status"] != "renamed" || r["folder"] != nil {
		t.Fatal(r)
	}
	if _, bad, _ := c.callTool("workspace", obj{"action": "references", "docId": before.DocID}); !bad {
		t.Fatal("accepted stale document guard")
	}
	dirOut := t.TempDir()
	native := filepath.Join(dirOut, "matched.osa")
	c.mustTool("workspace", obj{"action": "save", "path": native})
	other := newSolid()
	if _, err := other.OpenPath(native); err != nil {
		t.Fatal(err)
	}
	e := referenceClient(t, other)
	out := e.mustTool("export", obj{"format": "sldasm", "path": filepath.Join(dirOut, "matched.SLDASM")})
	if num(out, "revalidatedDefinitions") != 1 || out["readbackVerified"] != true || e.mustTool("workspace", obj{"action": "status"})["solidWorksGeometryReadback"] != true {
		t.Fatal("expected one revalidated definition for both instances", out)
	}
	if num(result, "renamedInstances") != 2 || num(result, "loadedDefinitions") != 1 || num(result, "loadedInstances") != 2 || len(result["instances"].([]any)) != 2 || num(imported, "volume") != 2000 {
		t.Fatal(imported)
	}
}

func TestMCPVisibilityRay(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	buildPlateInActivePart(t, s, 12)
	st := s.State()
	args := obj{"what": "ray", "kind": "visible", "origin": []int{15, 5, 40}, "direction": []int{0, 0, -10}, "docId": st.DocID, "ifRevision": st.Revision}
	data := c.mustTool("inspect", args)
	hit, ok := data["hit"].(obj)
	if !ok || hit["id"] != st.Bodies[0].ID || hit["kind"] != "body" || math.Abs(num(hit, "distance")-28) > 1e-7 || len(hit) != 3 || data["basis"] != "display mesh" || s.State().Revision != st.Revision {
		t.Fatal(data)
	}
	args["kind"] = "hidden"
	if h := c.mustTool("inspect", args)["hit"]; h != nil {
		t.Fatal("unexpected hidden object", h)
	}
	hidden := s.SetVisible("body", st.Bodies[0].ID, false)
	if _, failure, msg := c.callTool("inspect", args); !failure || !strings.Contains(msg, "revision_conflict") {
		t.Fatal("stale", msg)
	}
	args["ifRevision"] = hidden.Revision
	if h := c.mustTool("inspect", args)["hit"].(obj); h["id"] != hit["id"] || s.State().Revision != hidden.Revision {
		t.Fatal(h)
	}
	args["kind"] = "visible"
	if h := c.mustTool("inspect", args)["hit"]; h != nil {
		t.Fatal("unexpected visible object", h)
	}
	for k, v := range (obj{"requireExact": true, "layers": 2, "bodyIndex": 0, "limit": 4}) {
		args["params"] = obj{k: v}
		if _, failed, msg := c.callTool("inspect", args); !failed {
			t.Fatal("unexpectedly accepted", k, msg)
		}
	}
}

func TestMCPSolidWorksNativeVisibility(t *testing.T) {
	requireSLDPRT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	s.SetDefaultSolidWorks(false)
	c.mustTool("build_part", obj{"ops": []obj{
		{"type": "primitive", "params": obj{"kind": "cylinder", "plane": "front", "radius": 3, "depth": 7}},
		{"type": "primitive", "params": obj{"kind": "box", "plane": "front", "center": []float64{20, 0}, "width": 5, "height": 4, "depth": 7, "merge": false}},
	}})
	expect := func(file string, count int, volume float64) {
		t.Helper()
		st, err := newSolid().OpenPath(file)
		if err != nil || len(st.Bodies) != 2 {
			t.Fatalf("reopen %s: %v", file, err)
		}
		n := 0
		var hiddenVolume float64
		for _, body := range st.Bodies {
			if body.Hidden {
				n++
				hiddenVolume += body.Volume
			}
		}
		if n != count || math.Abs(hiddenVolume-volume) > 1e-4 {
			t.Fatalf("expected %d hidden solids (volume %.6g); got %d hidden (%.6g)", count, volume, n, hiddenVolume)
		}
	}
	hide := func(id string, visible bool) {
		t.Helper()
		c.mustTool("manage_feature", obj{"action": "set_visible", "kind": "body", "featureId": id, "visible": visible})
	}
	hide("body2", false)
	dir := t.TempDir()
	path := filepath.Join(dir, "hidden-box.sldprt")
	out := c.mustTool("export", obj{"format": "sldprt", "path": path})
	if num(out, "hiddenSolidCount") != 1 {
		t.Fatal(out)
	}
	expect(path, 1, 140)
	hide("body1", false)
	save := filepath.Join(dir, "both.sldprt")
	saved := c.mustTool("workspace", obj{"action": "save", "path": save})
	if num(saved, "hiddenSolidCount") != 2 {
		t.Fatal(saved)
	}
	expect(save, 2, 140+63*math.Pi)
	hide("body2", true)
	saved = c.mustTool("workspace", obj{"action": "save"})
	if num(saved, "hiddenSolidCount") != 1 {
		t.Fatal(saved)
	}
	expect(save, 1, 63*math.Pi)
	hide("body1", true)
	shown := filepath.Join(dir, "both-visible.sldprt")
	out = c.mustTool("export", obj{"format": "sldprt", "path": shown})
	if out["hiddenSolidCount"] != nil {
		t.Fatal(out)
	}
	expect(shown, 0, 0)
}

func TestSolidWorksAdvancedPlateDisplay(t *testing.T) {
	requireSLDPRT(t)
	s := newSolid()
	st, err := s.OpenPath("testdata/phase0/sketch2d-adv-plate.osd")
	if err != nil || len(st.Bodies) != 4 {
		t.Fatalf("plate: %v", err)
	}
	// Exact solid volumes of the slotted plate and the second boss.
	// The display preview contains faceted approximations of their cuts.
	want := []float64{4873.07304, 75005.52228}
	s.SetVisible("body", "body1", false)
	s.SetVisible("body", "body3", false)
	dst := filepath.Join(t.TempDir(), "plate.sldprt")
	if err := s.ExportPath("sldprt", dst); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(dst)
	if err != nil || len(reopened.Bodies) != 4 {
		t.Fatalf("reopen: %v", err)
	}
	var got []float64
	for _, b := range reopened.Bodies {
		if b.Hidden {
			got = append(got, b.Volume)
		}
		t.Logf("%s %.8f hidden=%t", b.ID, b.Volume, b.Hidden)
	}
	slices.Sort(got)
	if !slices.EqualFunc(got, want, func(x, y float64) bool { return math.Abs(x-y) < 1e-3 }) {
		t.Fatalf("hidden volumes %v want %v", got, want)
	}
}

func TestMCPViewIsolation(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	before, err := s.OpenPath("testdata/phase0/sketch2d-adv-plate.osd")
	if err != nil {
		t.Fatal(err)
	}
	params := obj{"mode": "transparent", "docId": before.DocID, "ifRevision": before.Revision, "ids": []string{"body1", "body3"}}
	cmd := obj{"action": "isolate", "params": params}
	result := c.mustTool("manage_feature", cmd)
	v := result["isolation"].(obj)
	if num(v, "count") != 2 || v["mode"] != "transparent" || v["truncated"] != false || s.State().Dirty {
		t.Fatal(result)
	}
	if _, failed, _ := c.callTool("manage_feature", cmd); !failed {
		t.Fatal("stale isolate succeeded")
	}
	delete(params, "ids")
	params["mode"] = "exit"
	params["ifRevision"] = result["revision"]
	if out := c.mustTool("manage_feature", cmd); out["isolation"] != nil || s.State().Isolation != nil {
		t.Fatal(out)
	}
	many := compactIsolation(&ViewIsolation{Mode: "hidden", IDs: make([]string, 200)}).(obj)
	if many["truncated"] != true || len(many["ids"].([]string)) != 32 {
		t.Fatal("unbounded response")
	}
}

func TestMCPDocumentThumbnail(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "front", "width": 20, "height": 15, "depth": 8})
	prev := c.mustTool("workspace", obj{"action": "status"})
	id, rev := str(prev, "activeDocId"), int(num(prev, "revision"))
	c.mustTool("workspace", obj{"action": "new", "docKind": "part"})
	active := c.mustTool("workspace", obj{"action": "status"})
	if id == str(active, "activeDocId") {
		t.Fatal("expected a second tab")
	}
	args := obj{"action": "thumbnail", "docId": id, "ifRevision": rev}
	res := c.rpc("tools/call", obj{"name": "workspace", "arguments": args})
	var tr mcp.ToolResult
	if err := json.Unmarshal(res.Result, &tr); err != nil || len(tr.Content) != 2 || tr.Content[0].MimeType != "image/png" || !strings.Contains(tr.Content[1].Text, `"available":true`) {
		t.Fatalf("thumbnail response: %v %v", res.Error, err)
	}
	var details obj
	if json.Unmarshal([]byte(tr.Content[1].Text), &details) != nil || str(details, "tabId") != id || int(num(details, "tabRevision")) != rev || details["docId"] != nil || details["revision"] != nil {
		t.Fatal("inactive preview changed edit guards", details)
	}
	data, err := base64.StdEncoding.DecodeString(tr.Content[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil || im.Bounds().Dx() != 192 || im.Bounds().Dy() != 120 || im.At(96, 60) == im.At(0, 60) {
		t.Fatal("missing geometry", err)
	}
	if cur := c.mustTool("workspace", obj{"action": "status"}); !reflect.DeepEqual(cur["tabs"], active["tabs"]) || cur["activeDocId"] != active["activeDocId"] {
		t.Fatal(cur)
	}
	for _, bad := range []obj{{"action": "thumbnail", "docId": id, "ifRevision": rev + 1}, {"action": "thumbnail", "docId": "missing", "ifRevision": rev}} {
		if _, failed, _ := c.callTool("workspace", bad); !failed {
			t.Fatal(bad)
		}
	}
	blank := c.mustTool("workspace", obj{"action": "thumbnail", "docId": active["activeDocId"], "ifRevision": active["revision"]})
	if blank["available"] != false {
		t.Fatal(blank)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	part := s.ws.findTab(id)
	part.hiddenIDs = map[string]bool{"body:body1": true}
	if meshes, _ := tabGeometry(part); len(meshes) != 0 {
		t.Fatal("hidden solid in preview")
	}
}

func TestThumbnailGeometry(t *testing.T) {
	m := &cad.Mesh{Verts: []cad.Vec3{{}, {X: 1}, {Y: 1}}, Tris: []cad.Tri{{0, 1, 2}}}
	root := &cad.ResolvedComponent{Comp: &cad.AssemblyComponent{ID: "group", Hidden: true}}
	comp := &cad.ResolvedComponent{Comp: &cad.AssemblyComponent{ID: "leaf"}, OwnerID: "group", WorldMeshes: []*cad.Mesh{m}}
	tab := &docTab{kind: DocKindAssembly, asmBuild: &cad.AssemblyBuildResult{Components: []*cad.ResolvedComponent{comp}, ByID: map[string]*cad.ResolvedComponent{"group": root}}}
	if meshes, _ := tabGeometry(tab); len(meshes) != 0 {
		t.Fatal("hidden group")
	}
	root.Comp.Hidden = false
	meshes, _ := tabGeometry(tab)
	m.Verts[1].X = 2
	if len(meshes) != 1 || meshes[0].mesh.Verts[1].X != 1 || !meshes[0].noEdges {
		t.Fatal("not a bounded copy")
	}
	comp.WorldMeshes = append(comp.WorldMeshes, &cad.Mesh{Tris: make([]cad.Tri, 120000)})
	if meshes, _ := tabGeometry(tab); len(meshes) != 0 {
		t.Fatal("partial preview")
	}
	v := &cad.ProjectedViewResult{VisibleLines: []cad.Line2D{{B: cad.V2(100, 70)}}}
	d := &cad.DrawingBuildResult{SheetWidth: 210, SheetHeight: 297, Views: map[string]*cad.ProjectedViewResult{"front": v}}
	clone := thumbnailDrawing(d)
	v.VisibleLines[0].B.X = 1e10
	if clone == nil || clone.Views["front"].VisibleLines[0].B.X != 100 || thumbnailDrawing(d) != nil {
		t.Fatal("sheet bounds/clone")
	}
}

func TestMCPBoardAndRobot(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	dir := t.TempDir()
	path := filepath.Join(dir, "board.kicad_pcb")
	if e := os.WriteFile(path, []byte(`(kicad_pcb (gr_rect(start 0 0)(end 10 5)(layer "Edge.Cuts")))`), 0600); e != nil {
		t.Fatal(e)
	}
	c.mustTool("workspace", map[string]any{"action": "open", "path": path})
	s.mu.Lock()
	tab := s.ws.activeTab()
	valid := tab.dirty && tab.saveTarget() == "" && len(tab.partDoc.Sketches) == 1
	s.mu.Unlock()
	if !valid {
		t.Fatal("expected unsaved editable PCB sketch")
	}
	if err := s.SavePath(path); err == nil {
		t.Fatal("overwrote PCB source")
	}
	c.mustTool("workspace", map[string]any{"action": "open", "path": "testdata/r5/limited-hinge.osa"})
	for _, format := range []string{"mjcf", "sdf", "usda"} {
		dst := filepath.Join(dir, "out."+format)
		r := c.mustTool("export", map[string]any{"format": format, "path": dst})
		if r["collision"] != "link-local-box" {
			t.Fatal(r)
		}
		if info, e := os.Stat(dst); e != nil || info.Size() == 0 {
			t.Fatal(e)
		}
	}
}

func TestMCPExactDisjointRegions(t *testing.T) {
	type obj = map[string]any
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	svc := newSolid()
	srv, stop := startMCPServer(svc)
	defer stop()
	c := newMCPTestClient(t, srv.Addr())
	params := obj{"kind": "extrude", "plane": "front", "depth": 4, "merge": false}
	args := obj{"newPart": true, "ops": []obj{{"type": "feature", "params": params}}}
	disk := func(x, r float64) obj { return obj{"kind": "circle", "center": []float64{x, 0}, "radius": r} }
	ring := disk(0, 10)
	ring["holes"] = []obj{disk(0, 5)}
	params["regions"] = []obj{ring, disk(8, 2)}
	if _, bad, _ := c.callTool("build_part", args); !bad {
		t.Fatal("accepted a region overlapping the annulus")
	}
	params["regions"] = []obj{ring, disk(0, 2), disk(18, 3)}
	args["requireExact"] = exchange.Available()
	result := c.mustTool("build_part", args)
	rebuild := c.mustTool("inspect", obj{"what": "rebuild"})
	if rebuild["brepVerified"] != exchange.Available() {
		t.Fatalf("wrong verification status: %v", rebuild)
	}
	if exchange.Available() {
		metrics := rebuild["kernel"].(obj)["metrics"].(obj)
		if num(metrics, "solids") != 3 || math.Abs(num(metrics, "volume")-4*88*math.Pi) > 1e-5 {
			t.Fatalf("native metrics %v / %v", metrics, result)
		}
	}
	svc.mu.Lock()
	skID := svc.ws.activeTab().partDoc.Sketches[0].ID
	svc.mu.Unlock()
	profile := c.mustTool("inspect", obj{"what": "profile", "sketchId": skID})["exact"].(obj)
	if num(profile, "regions") != 3 || num(profile, "loops") != 4 || math.Abs(num(profile, "area")-88*math.Pi) > 1e-6 {
		t.Fatalf("region summary %v", profile)
	}
}

func TestMCPProfilePoints(t *testing.T) {
	sk := &cad.Sketch{ID: "s", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
		{ID: "circle", Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 10},
		{ID: "divider", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -15}, {X: 15}}},
	}}
	for _, tc := range []struct {
		input string
		good  bool
	}{
		{"[[0,5]]", true}, {"[[1,1],[0,-5]]", true}, {"[]", false}, {"[[0]]", false}, {"[[0,2,3]]", false},
		{"[[null,4]]", false}, {"[[0,1],[1,1]]", false}, {"[[0,0]]", false}, {"[[10,0]]", false}, {"[[0,20]]", false},
	} {
		var pts [][]*float64
		if err := json.Unmarshal([]byte(tc.input), &pts); err != nil {
			t.Fatal(err)
		}
		ids, err := mcpResolveProfilePoints(sk, pts)
		if tc.good != (err == nil) {
			t.Fatalf("%s returned %v, %v", tc.input, ids, err)
		}
		if tc.good {
			if len(ids) != len(pts) {
				t.Fatal(ids)
			}
			f := &cad.Feature{ID: "boss", Kind: cad.FeatExtrude, Op: "boss", Depth: 6, SketchID: sk.ID, ContourIDs: ids}
			d := cad.NewDocument()
			d.Sketches = []*cad.Sketch{sk}
			d.Features = []*cad.Feature{f}
			b := d.Rebuild()
			if _, err := d.ExactHistory(b); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMCPTrimmedProfileRebuild(t *testing.T) {
	type obj = map[string]any
	svc := newSolid()
	c := referenceClient(t, svc)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "circle", "pts": []obj{{"x": 0, "y": 0}}, "radius": 10},
		{"kind": "line", "pts": []obj{{"x": -15, "y": 2}, {"x": 15, "y": 2}}},
	}})
	id := svc.State().Sketch.ID
	c.mustTool("sketch", obj{"action": "finish"})
	sk := c.mustTool("inspect", obj{"what": "sketches", "sketchId": id})["sketches"].([]any)[0].(obj)
	cells := sk["contours"].([]any)
	if len(cells) != 2 {
		t.Fatalf("expected two arc sectors: %v", sk)
	}
	area := 100*math.Acos(.2) - 2*math.Sqrt(96)
	var capID string
	for _, raw := range cells {
		cell := raw.(obj)
		if len(cell["sourceIds"].([]any)) != 2 || cell["outer"] != nil {
			t.Fatal("expected support IDs only", cell)
		}
		if math.Abs(num(cell, "area")-area) < 1e-4 {
			capID = str(cell, "id")
		}
	}
	if capID == "" {
		t.Fatal("no exact area for circular cap", cells)
	}
	p := obj{"kind": "extrude", "depth": 5, "sketchId": id, "requireExact": exchange.Available()}
	for _, v := range []any{[][]float64{{0, 2}}, [][]float64{{0, 4}, {0, 5}}, [][]float64{{12, 2}}} {
		p["contourPoints"] = v
		if _, bad, _ := c.callTool("create_feature", p); !bad {
			t.Fatalf("accepted ambiguous selection %v", v)
		}
	}
	p["contourPoints"] = [][]float64{{0, 4}}
	p["contourIds"] = []string{capID}
	if _, bad, _ := c.callTool("create_feature", p); !bad {
		t.Fatal("accepted two conflicting selections")
	}
	delete(p, "contourIds")
	c.mustTool("create_feature", p)
	features := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
	if len(features) != 1 {
		t.Fatal("invalid picks mutated the document", features)
	}
	f, err := svc.GetFeature(str(features[0].(obj), "id"))
	if err != nil || !slices.Equal(f.ContourIDs, []string{capID}) {
		t.Fatal("did not persist selection by ID", err, f.ContourIDs)
	}
	if exchange.Available() {
		r := c.mustTool("inspect", obj{"what": "rebuild"})
		if r["brepVerified"] != true {
			t.Fatal("no B-Rep", r)
		}
		metrics := r["kernel"].(obj)["metrics"].(obj)
		if math.Abs(num(metrics, "volume")-5*area) > 1e-4 || num(metrics, "cylinders") != 1 {
			t.Fatal("wrong circular segment", metrics)
		}
	}
	path := filepath.Join(t.TempDir(), "trimmed.osd")
	if err := svc.SavePath(path); err != nil {
		t.Fatal(err)
	}
	restored := newSolid()
	if _, err := restored.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	saved, err := restored.GetFeature(str(features[0].(obj), "id"))
	if err != nil || !slices.Equal(saved.ContourIDs, []string{capID}) {
		t.Fatal("lost selection on reopen", err, saved.ContourIDs)
	}
}

func TestMCPInlineProfilePoints(t *testing.T) {
	type obj = map[string]any
	c := referenceClient(t, newSolid())
	disk := func(x float64) obj { return obj{"kind": "circle", "center": []float64{x, 0}, "radius": 5} }
	params := obj{"kind": "extrude", "plane": "front", "depth": 3, "profile": disk(0), "holes": []obj{disk(6)}, "contourPoints": [][]float64{{3, 0}}}
	batch := obj{"newPart": true, "ops": []obj{{"type": "feature", "params": params}}, "requireExact": exchange.Available()}
	result := c.mustTool("build_part", batch)
	volume := num(result["summary"].(obj), "volume")
	want := 3 * (50*math.Acos(.6) - 24)
	if math.Abs(volume-want) > .1*want || exchange.Available() && math.Abs(volume-want) > 1e-4 {
		t.Fatalf("lens %g want %g", volume, want)
	}
	params["contourPoints"] = [][]float64{{11, 0}}
	if _, bad, _ := c.callTool("build_part", batch); !bad {
		t.Fatal("accepted boundary point")
	}
	delete(params, "contourPoints")
	for _, hole := range []obj{disk(6), disk(12), {"kind": "circle", "radius": 8}} {
		params["holes"] = []obj{hole}
		if _, bad, _ := c.callTool("build_part", batch); !bad {
			t.Fatal("unselected inline hole changed material ownership", hole)
		}
	}
	if got := num(c.mustTool("inspect", obj{"what": "summary"}), "volume"); math.Abs(got-volume) > 1e-4 {
		t.Fatal("invalid atomic pick mutated part")
	}
}

func TestMCPTrimmedRevolveAxis(t *testing.T) {
	type obj = map[string]any
	svc := newSolid()
	c := referenceClient(t, svc)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "circle", "pts": []obj{{"x": 3, "y": 7}}, "radius": 5},
		{"kind": "line", "pts": []obj{{"x": -13, "y": -5}, {"x": 19, "y": 19}}},
	}})
	s := svc.State().Sketch
	c.mustTool("sketch", obj{"action": "finish"})
	p := obj{"kind": "revolve", "sketchId": s.ID, "axis": "entity", "axisEntityId": s.Entities[1].ID, "angle": 180, "contourPoints": [][]float64{{3, 8}}}
	batch := obj{"ops": []obj{{"type": "feature", "params": p}}, "requireExact": exchange.Available()}
	result := c.mustTool("build_part", batch)
	volume := num(result["summary"].(obj), "volume")
	want := 2 * math.Pi * 125 / 3
	if math.Abs(volume-want) > .04*want || exchange.Available() && math.Abs(volume-want) > 1e-4 {
		t.Fatalf("half sphere %g want %g", volume, want)
	}
	feature := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
	f, err := svc.GetFeature(str(feature, "id"))
	if err != nil || len(f.ContourIDs) != 1 || f.AxisEntityID != s.Entities[1].ID {
		t.Fatalf("lost axis or selection: %+v %v", f, err)
	}
	pat := obj{"kind": "sketchPattern", "plane": "front", "points": [][]float64{{25, 10}, {50, 10}}, "sourceFeature": str(feature, "id")}
	batch["ops"] = []obj{{"type": "feature", "params": pat}}
	result = c.mustTool("build_part", batch)
	if got := num(result["summary"].(obj), "volume"); math.Abs(got-3*volume) > .01*volume {
		t.Fatal("pattern volume", got, volume)
	}
	row := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[1].(obj)
	if num(row, "reservedSiteCount") != 2 || row["patternOrigin"] != nil {
		t.Fatal(row)
	}
}

func TestMCPCurvedLabel(t *testing.T) {
	type obj = map[string]any
	svc := newSolid()
	c := referenceClient(t, svc)
	sk := c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	add := c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{{"kind": "circle", "pts": []obj{{"x": 0, "y": 0}}, "radius": 50, "construction": true}}})
	curveID := add["createdIds"].([]any)[0].(string)
	c.mustTool("sketch", obj{"action": "add_text", "params": obj{"text": obj{"text": "I I", "height": 10, "spacing": 100, "curveId": curveID}}})
	c.mustTool("sketch", obj{"action": "finish"})
	params := obj{"kind": "extrude", "sketchId": str(sk, "createdId"), "depth": 3}
	out := c.mustTool("build_part", obj{"requireExact": exchange.Available(), "ops": []obj{{"type": "feature", "params": params}}})
	// Both rectangular letters are rigid in their own tangent frames.
	if volume := num(out["summary"].(obj), "volume"); math.Abs(volume-96) > 1e-4 {
		t.Fatal("letter volume", volume)
	}
}

func TestMCPConicRevolution(t *testing.T) {
	type obj = map[string]any
	for _, tc := range []struct {
		profile obj
		vol     float64
	}{
		{obj{"kind": "partial_ellipse", "rx": 5, "ry": 3, "endAngleDeg": 180}, 60 * math.Pi},
		{obj{"kind": "parabola", "points": [][]float64{{0, 7.5}, {0, -2.5}, {-10, 0}, {10, 0}}}, 200 * math.Pi / 3},
		{obj{"kind": "conic", "points": [][]float64{{-10, 0}, {10, 0}, {0, 5}}, "rho": .5}, 200 * math.Pi / 3},
		{obj{"kind": "conic", "points": [][]float64{{-6, 0}, {6, 0}, {0, 6}}, "rho": math.Sqrt2 - 1}, math.Pi * 216 * (10./3 - math.Pi)},
	} {
		t.Run(str(tc.profile, "kind"), func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			p := obj{"kind": "revolve", "plane": "front", "axis": "x", "angle": 360, "profile": tc.profile}
			batch := obj{"newPart": true, "requireExact": exchange.Available(), "ops": []obj{{"type": "feature", "params": p}}}
			result := c.mustTool("build_part", batch)
			volume := num(result["summary"].(obj), "volume")
			if math.Abs(volume-tc.vol) > .03*tc.vol || exchange.Available() && math.Abs(volume-tc.vol) > .001 {
				t.Fatal("conic volume", volume, tc.vol)
			}
			y := 1.
			if str(tc.profile, "kind") == "parabola" {
				y = -1
			}
			p["contourPoints"] = [][]float64{{0, y}}
			picked := c.mustTool("build_part", batch)
			if got := num(picked["summary"].(obj), "volume"); math.Abs(got-volume) > .001 {
				t.Fatal("picked section differs from full wire", got, volume)
			}
			row := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
			f, err := s.GetFeature(str(row, "id"))
			if err != nil || len(f.ContourIDs) != 1 || !strings.Contains(f.ContourIDs[0], "/wire/") {
				t.Fatal("missing conic wire", err, f)
			}
			before := s.State()
			p["axis"] = "y"
			if _, bad, _ := c.callTool("build_part", batch); !bad {
				t.Fatal("accepted crossing axis")
			}
			if now := s.State(); now.DocID != before.DocID || now.Revision != before.Revision {
				t.Fatal("a failed revolve changed the active part")
			}
		})
	}
}

func TestMCPEllipticCap(t *testing.T) {
	type obj = map[string]any
	svc := newSolid()
	c := referenceClient(t, svc)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "ellipse", "pts": []obj{{"x": 4, "y": 2}}, "rx": 5, "ry": 3},
		{"kind": "line", "pts": []obj{{"x": -3, "y": 2}, {"x": 12, "y": 2}}},
	}})
	s := svc.State().Sketch
	c.mustTool("sketch", obj{"action": "finish"})
	sk := c.mustTool("inspect", obj{"what": "sketches", "sketchId": s.ID})["sketches"].([]any)[0].(obj)
	cells := sk["contours"].([]any)
	if len(cells) != 2 {
		t.Fatalf("unexpected elliptic cap count: %v", cells)
	}
	var ids []string
	for _, raw := range cells {
		cell := raw.(obj)
		src := cell["sourceIds"].([]any)
		if math.Abs(num(cell, "area")-7.5*math.Pi) > 1e-4 || len(src) != 2 || !slices.Contains(src, any(s.Entities[0].ID)) || !slices.Contains(src, any(s.Entities[1].ID)) || cell["outer"] != nil {
			t.Fatal("incomplete cap description", cell)
		}
		ids = append(ids, str(cell, "id"))
	}
	p := obj{"kind": "revolve", "sketchId": s.ID, "axis": "entity", "axisEntityId": s.Entities[1].ID, "angle": 360}
	batch := obj{"ops": []obj{{"type": "feature", "params": p}}, "requireExact": exchange.Available()}
	before := svc.State()
	for _, xy := range [][]float64{{4, 2}, {4, 5}, {40, 12}} {
		p["contourPoints"] = [][]float64{xy}
		if _, bad, _ := c.callTool("build_part", batch); !bad {
			t.Fatalf("accepted ambiguous or missing pick: %v", xy)
		}
		if now := svc.State(); now.DocID != before.DocID || now.Revision != before.Revision {
			t.Fatal("missing pick changed document")
		}
	}
	p["contourPoints"] = [][]float64{{4, 4.999}}
	got := num(c.mustTool("build_part", batch)["summary"].(obj), "volume")
	want := 60 * math.Pi
	if math.Abs(got-want) > .03*want || exchange.Available() && math.Abs(got-want) > 1e-3 {
		t.Fatal("ellipsoid volume", got, want)
	}
	row := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
	f, err := svc.GetFeature(str(row, "id"))
	if err != nil || len(f.ContourIDs) != 1 || !slices.Contains(ids, f.ContourIDs[0]) || f.AxisEntityID != s.Entities[1].ID {
		t.Fatal("lost cap or axis", err, f)
	}
}

func TestMCPProfileNesting(t *testing.T) {
	type obj = map[string]any
	svc := newSolid()
	c := referenceClient(t, svc)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	for _, radius := range []int{4, 10, 7} {
		c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{{"kind": "circle", "pts": []obj{{"x": 2, "y": 2}}, "radius": radius}}})
	}
	sk := c.mustTool("inspect", obj{"what": "sketches", "sketchId": svc.State().Sketch.ID})["sketches"].([]any)[0].(obj)
	levels := map[int]obj{}
	for _, raw := range sk["contours"].([]any) {
		cell := raw.(obj)
		levels[int(num(cell, "depth"))] = cell
	}
	if len(levels) != 3 || levels[0]["parentId"] != nil || str(levels[1], "parentId") != str(levels[0], "id") || str(levels[2], "parentId") != str(levels[1], "id") {
		t.Fatal("incorrect nesting", levels)
	}
}

func exactRebuildExample(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("testdata/advanced/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var batch map[string]any
	if err := json.Unmarshal(raw, &batch); err != nil {
		t.Fatal(err)
	}
	if batch["requireExact"] != true {
		t.Fatalf("example %s lost strict mode", name)
	}
	batch["requireExact"] = exchange.Available()
	return batch
}

func TestMCPArcDraftWithHole(t *testing.T) {
	type obj = map[string]any
	c := referenceClient(t, newSolid())
	r := c.mustTool("build_part", exactRebuildExample(t, "arc-draft"))
	// Integral of the changing circular segment minus the bore frustum.
	const want = 835.3074120889
	v := num(r["summary"].(obj), "volume")
	if math.Abs(v-want) > 5 || exchange.Available() && math.Abs(v-want) > .001 {
		t.Fatalf("arc with round bore: %g, want %g", v, want)
	}
}

func TestMCPExactScale(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	// The off-centre bore changes the origin about which the solid scales.
	// A subsequent blind hole must start on the displaced right wall.
	batch := exactRebuildExample(t, "scale-after-cut")
	result := c.mustTool("build_part", batch)
	items := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
	if len(items) != 4 || num(items[2].(obj), "scaleFactor") != 2 {
		t.Fatal("scale not described", items)
	}
	if exchange.Available() {
		volume := num(result["summary"].(obj), "volume")
		want := (2400-25*math.Pi)*18*8 - 2*math.Pi
		if math.Abs(volume-want) > .001 {
			t.Fatalf("scaled geometry %g, want %g", volume, want)
		}
		s.mu.Lock()
		tab := s.ws.activeTab()
		pos := tab.partDoc.Sketch(tab.partDoc.Features[3].SketchID).Plane.Origin.X
		metrics := tab.partBuild.Kernel.Metrics
		s.mu.Unlock()
		wantX := 60 + 15*25*math.Pi/(2400-25*math.Pi)
		if math.Abs(pos-wantX) > 1e-7 || metrics == nil || metrics.Shells != 1 || metrics.Faces != 9 {
			t.Fatalf("wrong drill support at %g, want %g, model %+v", pos, wantX, metrics)
		}
	}
	for _, p := range []obj{{"kind": "scale", "scaleX": 2}, {"kind": "scale", "scaleFactor": 1, "scaleY": -2}} {
		if _, bad, _ := c.callTool("create_feature", p); !bad {
			t.Fatalf("accepted invalid scale %+v", p)
		}
	}
	c.mustTool("create_feature", obj{"kind": "scale", "scaleX": 1.05, "scaleY": 1, "scaleZ": 1})
	items = c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
	if len(items) != 5 || num(items[4].(obj), "scaleX") != 1.05 || num(items[4].(obj), "scaleZ") != 1 {
		t.Fatal("invalid trial changed history", items)
	}
}

func TestMCPArcDraft(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
	c.mustTool("sketch", obj{"action": "add_entities", "entities": []obj{
		{"kind": "circle", "pts": []obj{{"x": 0, "y": 0}}, "radius": 10},
		{"kind": "line", "pts": []obj{{"x": -15, "y": 0}, {"x": 15, "y": 0}}},
	}})
	id := s.State().Sketch.ID
	c.mustTool("sketch", obj{"action": "finish"})
	angle := math.Atan(.17) * 180 / math.Pi
	p := obj{"kind": "extrude", "sketchId": id, "contourPoints": [][]float64{{0, 4}}, "depth": 5, "draft": angle}
	result := c.mustTool("build_part", obj{"requireExact": exchange.Available(), "ops": []obj{{"type": "feature", "params": p}}})
	v := num(result["summary"].(obj), "volume")
	if math.Abs(v-898.9328627778634) > 5 || exchange.Available() && math.Abs(v-898.9328627778634) > .001 {
		t.Fatal("drafted segment volume", v)
	}
	feature := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
	in, err := s.GetFeature(str(feature, "id"))
	if err != nil || len(in.ContourIDs) != 1 || math.Abs(num(feature, "draft")-angle) > .0001 {
		t.Fatal("lost cell or draft", feature, err)
	}
	if !exchange.Available() {
		return
	}
	var chains []cad.TrimChain
	for _, raw := range c.mustTool("inspect", obj{"what": "edges", "limit": 20})["edges"].([]any) {
		e := raw.(obj)
		edge := str(e, "topoId")
		if !strings.Contains(edge, "@p") {
			continue
		}
		a, b := e["start"].([]any), e["end"].([]any)
		face := e["supportFaces"].([]any)[0].(string)
		chains = append(chains, cad.TrimChain{Continuity: "G0", Edges: []cad.TrimEdge{{EdgeTopoID: cad.TopoID(edge), FaceTopoID: cad.TopoID(face), Reverse: a[2].(float64) > b[2].(float64)}}})
	}
	if len(chains) != 2 {
		t.Fatal(chains)
	}
	bridge := c.mustTool("create_feature", obj{"kind": "surfaceNurbs", "requireExact": true, "params": obj{"net": obj{"trimChains": chains}}})["createdId"]
	get := c.mustTool("manage_feature", obj{"action": "get", "featureId": bridge})
	if get["nextInspect"].(obj)["params"] != nil || get["params"].(obj)["trimContinuity"].([]any)[0] != "G0" {
		t.Fatal(get)
	}
	for _, depth := range []int{5, 7} {
		if depth == 7 {
			c.mustTool("manage_feature", obj{"action": "update", "featureId": feature["id"], "params": obj{"depth": depth}})
		}
		c.mustTool("workspace", obj{"action": "force_rebuild"})
		q := c.mustTool("inspect", obj{"what": "surfaces", "id": bridge})
		out := c.mustTool("export", obj{"format": "step-exact", "path": filepath.Join(t.TempDir(), "branch.step")})["exact"].(obj)["readback"].(obj)
		if num(out, "surfaceFaces") != 1 || math.Abs(num(out, "surfaceArea")-num(q, "area")) > 1e-4 {
			t.Fatal(out, q)
		}
		t.Logf("branch bridge depth %d, STEP area %.8f", depth, num(out, "surfaceArea"))
	}
}

func TestMCPInstanceDatum(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", obj{"newPart": true, "requireExact": exchange.Available(), "ops": []obj{
		{"type": "ref_geom", "params": obj{"action": "add_axis", "kind": "twoPoint", "a": []int{20, 0, 0}, "b": []int{20, 0, 10}}},
		{"type": "ref_geom", "params": obj{"action": "add_plane", "kind": "offset", "base": "right", "offset": 70}},
		{"type": "primitive", "params": obj{"kind": "box", "plane": "front", "width": 8, "height": 4, "depth": 3}},
		{"type": "feature", "params": obj{"kind": "circularPattern", "sourceFeature": "$last", "axis": "$ra1", "count": 2, "individualBodies": true}},
		{"type": "feature", "params": obj{"kind": "mirror", "mirrorPlane": "$rp", "merge": false}},
	}})
	items := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
	s.mu.Lock()
	doc := s.ws.activeTab().partDoc
	axis, plane := doc.RefAxes[0].ID, doc.RefPlanes[0].ID
	s.mu.Unlock()
	if len(items) != 3 || str(items[1].(obj), "axis") != axis || str(items[2].(obj), "mirrorPlane") != plane || num(items[1].(obj), "angle") != 360 {
		t.Fatal(items)
	}
	seed := str(items[0].(obj), "id")
	for _, p := range []obj{
		{"axisOrigin": []int{0, 1, 2}},
		{"axisDir": []int{0, 0, 1}},
		{"axisOrigin": []int{0, 0, 0}, "axisDir": []int{0, 0, 0}},
		{"axis": "$ra", "axisOrigin": []int{0, 0, 0}, "axisDir": []int{0, 0, 1}},
		{"axis": "$ra9"},
	} {
		p["kind"], p["sourceFeature"], p["count"] = "circularPattern", seed, 2
		if _, bad, _ := c.callTool("create_feature", p); !bad {
			t.Fatalf("invalid axis fell back to default: %v", p)
		}
	}
	c.mustTool("create_feature", obj{"kind": "circularPattern", "sourceFeature": seed, "count": 2, "axisOrigin": []int{-20, 0, 0}, "axisDir": []int{0, 0, 3}})
	items = c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
	if len(items) != 4 || items[3].(obj)["axisDir"].([]any)[2].(float64) != 1 || items[3].(obj)["axisOrigin"].([]any)[0].(float64) != -20 {
		t.Fatal(items)
	}
}

func TestMCPInclinedEllipse(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("ref_geom", obj{"action": "add_plane", "kind": "threePoint", "points": [][]int{{0, 0, 20}, {8, 0, 14}, {0, 10, 20}}})
	base := c.mustTool("create_feature", obj{"kind": "extrude", "plane": "$rp", "depth": 24, "profile": obj{"kind": "rect", "width": 100, "height": 60}})
	target := str(base, "createdId") + ":cap_bot"
	profile := obj{"kind": "ellipse", "rx": 5, "ry": 3, "center": []int{2, -10}}
	params := obj{"kind": "extrude", "plane": "front", "profile": profile, "merge": false, "targetFaceTopoId": target, "endCondition": "offsetFromSurface", "depth": 2}
	batch := obj{"requireExact": exchange.Available(), "ops": []obj{{"type": "feature", "params": params}}}
	result := c.mustTool("build_part", batch)
	vol := num(result["summary"].(obj), "volume")
	const plate = 100 * 60 * 24
	const want = 15 * math.Pi * 16
	s.mu.Lock()
	tab := s.ws.activeTab()
	plan, err := tab.partDoc.ExactHistory(tab.partBuild)
	s.mu.Unlock()
	if err != nil || len(plan.Steps) != 2 {
		t.Fatalf("missing inclined extrusion %v", err)
	}
	// Even without the worker, the exact tool must carry the integral of
	// the affine height over the ellipse. Only the preview is tessellated.
	p := plan.Steps[1].Values
	if len(p) < 11 || p[0] != 8 || p[10] != 0 || math.Abs(math.Ldexp(p[1], int(p[2]))-want) > 1e-9 {
		t.Fatal("wrong inclined extrusion plan", p)
	}
	if math.Abs(vol-plate-want) > .02*want || exchange.Available() && math.Abs(vol-plate-want) > .001 {
		t.Fatalf("inclined extrusion volume %g, want %g", vol-plate, want)
	}
	meta := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[1].(obj)
	if str(meta, "targetFaceTopoId") != target || str(meta, "endCondition") != "offsetFromSurface" || math.Abs(meta["targetPlane"].(obj)["normal"].([]any)[2].(float64)+.8) > 1e-6 {
		t.Fatal("wrong limit", meta)
	}
	law := meta["stopDepth"].(obj)
	if math.Abs(num(law, "atOrigin")-17.5) > 1e-8 || math.Abs(num(law, "du")+.75) > 1e-8 || math.Abs(num(law, "dv")) > 1e-8 {
		t.Fatal("wrong offset plane in sketch coordinates", law)
	}
}

func TestMCPLensDraft(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if schema := c.mustTool("inspect", obj{"what": "schema", "kind": "lens"}); schema["kind"] != "lens" || schema["tool"] != "profile" {
		t.Fatalf("lens not discoverable: %v", schema)
	}
	r := c.mustTool("build_part", exactRebuildExample(t, "lens-draft"))
	// Integral of two circular segments at a fixed centre spacing, less
	// the exact frustum swept by the off-centre bore.
	const want = 497.286295524
	v := num(r["summary"].(obj), "volume")
	if math.Abs(v-want) > 1.5 || exchange.Available() && math.Abs(v-want) > .0005 {
		t.Fatalf("drafted lens with bore: %g, want %g", v, want)
	}
	feature := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
	branches := func() map[string]string {
		ids := map[string]string{}
		for _, raw := range c.mustTool("inspect", obj{"what": "edges", "limit": 16})["edges"].([]any) {
			e := raw.(obj)
			id := str(e, "topoId")
			if _, sign, ok := strings.Cut(id, "@j"); ok {
				if e["kind"] != "polyline" || e["problem"] != nil || len(e["supportFaces"].([]any)) != 2 {
					t.Fatal(e)
				}
				ids[sign] = id
			}
		}
		return ids
	}
	before := branches()
	if before["+"] == "" || before["-"] == "" || num(feature, "draft") != 8 {
		t.Fatal(before, feature)
	}
	c.mustTool("manage_feature", obj{"action": "update", "featureId": feature["id"], "params": obj{"depth": 6, "draft": 6, "midplane": true}})
	if got := branches(); before["+"] != got["+"] || before["-"] != got["-"] {
		t.Fatalf("junctions changed: %v -> %v", before, got)
	}
	updated := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
	if updated["midplane"] != true || num(updated, "draft") != 6 {
		t.Fatal(updated)
	}
	for _, profile := range []obj{
		{"kind": "lens", "a": []int{-6, 0}, "b": []int{6, 0}, "radius": 6},
		{"kind": "lens", "a": []int{-6, 0}, "b": []int{6, 0}, "radius": 15, "radius2": 2},
		{"kind": "lens", "a": []int{-6, 0}, "b": []int{6, 0}, "radius": 10, "radius2": 0},
		{"kind": "lens", "a": []int{0, 0}, "b": []int{0, 0}, "radius": 10},
		{"kind": "lens", "a": []int{0, 0}, "b": []int{1}, "radius": 10},
	} {
		if _, bad, _ := c.callTool("create_feature", obj{"kind": "extrude", "profile": profile, "depth": 4, "draft": 7}); !bad {
			t.Fatalf("accepted %v", profile)
		}
	}
	if n := len(c.mustTool("inspect", obj{"what": "features"})["features"].([]any)); n != 1 {
		t.Fatal("failed edit changed history")
	}
	// Distinct radii. The first arc is a major arc of the smaller disk.
	c.mustTool("build_part", obj{"newPart": true, "requireExact": exchange.Available(), "ops": []obj{{"type": "feature", "params": obj{
		"kind": "extrude", "draft": -10, "depth": 4, "profile": obj{"kind": "lens", "a": []int{-6, 0}, "b": []int{6, 0}, "radius": 9, "radius2": 16},
	}}}})
	if got := branches(); len(got) != 2 {
		t.Fatal(got)
	}
}

func TestMCPLensSplitDraft(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	r := c.mustTool("build_part", exactRebuildExample(t, "lens-split-draft"))
	const want = 791.1647052796352
	got := num(r["summary"].(obj), "volume")
	if math.Abs(got-want) > 2.5 || exchange.Available() && math.Abs(got-want) > .001 {
		t.Fatalf("double draft volume %g", got)
	}
	read := func() obj { return c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj) }
	first := read()
	if first["both"] != true || num(first, "depth2") != 3 || num(first, "draft2") != 12 || num(first, "draft") != 8 {
		t.Fatal(first)
	}
	var waistIDs []string
	waist := func() []string {
		var keys, ids []string
		for _, raw := range c.mustTool("inspect", obj{"what": "edges", "limit": 24})["edges"].([]any) {
			e := raw.(obj)
			if e["kind"] != "arc" && e["kind"] != "circle" || math.Abs(e["center"].([]any)[2].(float64)) > 1e-6 {
				continue
			}
			if e["kind"] == "circle" {
				if e["startVertexId"] != nil || e["endVertexId"] != nil || e["neutralSection"] != nil {
					t.Fatal("closed bore has no corners", e)
				}
			} else {
				a, z := str(e, "startVertexId"), str(e, "endVertexId")
				if a == z || len(cad.TopoID(a).SupportFaces()) != 4 || len(cad.TopoID(z).SupportFaces()) != 4 || e["neutralSection"] != true {
					t.Fatal("missing waist names", e)
				}
				ids = append(ids, a, z)
			}
			keys = append(keys, str(e, "topoId"))
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
		if len(ids) != 2 || waistIDs != nil && !slices.Equal(waistIDs, ids) {
			t.Fatal("changed waist", waistIDs, ids)
		}
		waistIDs = ids
		slices.Sort(keys)
		return keys
	}
	keys := waist()
	if len(keys) != 3 {
		t.Fatal("missing neutral edges", keys)
	}
	update := func(p obj) obj { return obj{"action": "update", "featureId": first["id"], "params": p} }
	c.mustTool("manage_feature", update(obj{"draft2": 9, "depth2": 4}))
	if other := waist(); !slices.Equal(keys, other) || num(read(), "draft2") != 9 {
		t.Fatal(keys, other, read())
	}
	before := s.State()
	if _, bad, _ := c.callTool("manage_feature", update(obj{"draft2": 45})); !bad || s.State().Revision != before.Revision {
		t.Fatal("invalid draft changed part")
	}
	s.Undo()
	if num(read(), "draft2") != 12 || !slices.Equal(keys, waist()) {
		t.Fatal("undo lost double draft", read())
	}
	s.Redo()
	if num(read(), "draft2") != 9 {
		t.Fatal("redo", read())
	}
	c.mustTool("manage_feature", update(obj{"both": false}))
	if plain := read(); plain["both"] == true || num(plain, "draft2") != 0 {
		t.Fatal(plain)
	}
	c.mustTool("manage_feature", update(obj{"endCondition": "twoDir", "depth2": 3, "draft2": 12}))
	if other := waist(); !slices.Equal(keys, other) {
		t.Fatalf("lost original waist after re-enabling: %v -> %v", keys, other)
	}
	for _, id := range waistIDs {
		history := c.mustTool("inspect", obj{"what": "references", "kind": "history", "id": id})
		if len(history["events"].([]any)) != 4 || history["resolution"].(obj)["newTopoId"] != id {
			t.Fatal(history)
		}
	}
	vertex := func(id string) obj { return obj{"kind": "vertex", "id": id} }
	m := c.mustTool("inspect", obj{"what": "measure", "refs": []obj{vertex(waistIDs[0]), vertex(waistIDs[1])}})
	if math.Abs(num(m, "distance")-16) > 1e-7 {
		t.Fatal("neutral span", m)
	}
	ops := []obj{
		{"type": "ref_geom", "params": obj{"action": "point", "kind": "vertex", "datum": obj{"refs": waistIDs[:1]}}},
		{"type": "feature", "params": obj{"kind": "extrude", "plane": "front", "offset": -7, "profile": obj{"kind": "rect", "center": []int{30, 0}, "width": 3, "height": 2}, "merge": false, "targetVertexId": waistIDs[0]}},
	}
	batch := c.mustTool("build_part", obj{"ops": ops, "requireExact": exchange.Available()})
	if v := num(batch["summary"].(obj), "volume"); math.Abs(v-got-42) > .001 {
		t.Fatal("bad waist termination", v, got)
	}
	if k := s.State().Datums[0]; k.VertexID != cad.TopoID(waistIDs[0]) || math.Abs(k.Pos.Z) > 1e-7 {
		t.Fatal(k)
	}
}

func TestMCPLensVertexLimit(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	built := c.mustTool("build_part", exactRebuildExample(t, "lens-draft"))
	baseVolume := num(built["summary"].(obj), "volume")
	features := func() []any { return c.mustTool("inspect", obj{"what": "features"})["features"].([]any) }
	first := features()[0].(obj)
	var arc obj
	for _, raw := range c.mustTool("inspect", obj{"what": "edges", "limit": 24})["edges"].([]any) {
		e := raw.(obj)
		if e["kind"] == "arc" && e["center"].([]any)[2].(float64) > 1 {
			arc = e
			break
		}
	}
	start, end := str(arc, "startVertexId"), str(arc, "endVertexId")
	if start == "" || end == "" || start == end {
		t.Fatal(arc)
	}
	history := c.mustTool("inspect", obj{"what": "references", "kind": "history", "id": start})
	if len(history["events"].([]any)) != 3 || history["resolution"].(obj)["newTopoId"] != start {
		t.Fatal(history)
	}
	for _, r := range []float64{0, .25} {
		c.mustTool("ref_geom", obj{"action": "point", "kind": "edge", "edgeTopoId": arc["topoId"], "datum": obj{"fraction": r}})
	}
	rows := c.mustTool("inspect", obj{"what": "references"})["references"].([]any)
	if len(rows) != 2 || rows[0].(obj)["vertexId"] != start || rows[1].(obj)["startVertexId"] != start {
		t.Fatal(rows)
	}
	p := obj{"kind": "extrude", "plane": "front", "profile": obj{"kind": "rect", "center": []int{24, 3}, "width": 3, "height": 2}, "merge": false, "targetVertexId": start}
	before := s.State()
	for _, bad := range []obj{{"endCondition": "through"}, {"both": true}, {"faceFilter": "top"}, {"targetVertexId": "vertex:lost|x|y|rim+"}, {"targetVertexId": arc["topoId"]}, {"targetVertexId": "", "endCondition": "upToVertex"}} {
		in := maps.Clone(p)
		maps.Copy(in, bad)
		if _, failed, _ := c.callTool("create_feature", in); !failed || s.State().Revision != before.Revision {
			t.Fatal("accepted conflicting target", in)
		}
	}
	got := c.mustTool("build_part", obj{"requireExact": exchange.Available(), "ops": []obj{{"type": "feature", "params": p}}})
	if v := num(got["summary"].(obj), "volume"); math.Abs(v-baseVolume-30) > .001 {
		t.Fatal("endpoint volume", v, baseVolume)
	}
	second := features()[1].(obj)
	check := func(id string, depth float64) {
		t.Helper()
		meta := features()[1].(obj)
		if meta["endCondition"] != "upToVertex" || meta["targetVertexId"] != id || math.Abs(meta["targetPoint"].([]any)[2].(float64)-depth) > 1e-6 || math.Abs(num(meta["stopDepth"].(obj), "atOrigin")-depth) > 1e-7 {
			t.Fatal(meta)
		}
	}
	check(start, 5)
	toggle := obj{"action": "suppress", "featureId": second["id"]}
	c.mustTool("manage_feature", toggle)
	if inactive := features()[1].(obj); inactive["targetVertexId"] != start || inactive["targetPoint"] != nil || inactive["stopDepth"] != nil {
		t.Fatal("inactive extrusion reported a live endpoint", inactive)
	}
	c.mustTool("manage_feature", toggle)
	check(start, 5)
	patch := func(f obj, params obj) {
		c.mustTool("manage_feature", obj{"action": "update", "featureId": f["id"], "params": params})
	}
	patch(first, obj{"depth": 7, "draft": 4})
	check(start, 7)
	patch(second, obj{"targetVertexId": end})
	check(end, 7)
	s.Undo()
	check(start, 7)
	s.Redo()
	check(end, 7)
	patch(second, obj{"endCondition": "blind", "depth": 3})
	if meta := features()[1].(obj); meta["targetVertexId"] != nil || num(meta, "depth") != 3 {
		t.Fatal(meta)
	}
}

func TestMCPLensInclinedDraft(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	example := exactRebuildExample(t, "lens-inclined-draft")
	built := c.mustTool("build_part", example)
	if got := num(built["summary"].(obj), "volume"); math.Abs(got-3076.24434210138) > 2 || exchange.Available() && math.Abs(got-3076.24434210138) > .001 {
		t.Fatalf("inclined upToNext volume %g", got)
	}
	features := func() []any { return c.mustTool("inspect", obj{"what": "features"})["features"].([]any) }
	rows := features()
	limit := rows[1].(obj)
	if limit["endCondition"] != "upToNext" || limit["nextPlane"] == nil {
		t.Fatal(limit)
	}
	// Preserve two bodies with a small clearance so the inclined end face
	// and both finite rims remain selectable after the edit.
	plate := str(rows[0].(obj), "id") + ":cap_bot"
	update := func(p obj) obj { return obj{"action": "update", "featureId": limit["id"], "params": p} }
	c.mustTool("manage_feature", update(obj{"targetFaceTopoId": plate, "endCondition": "offsetFromSurface", "depth": .5, "merge": false}))
	read := func() (obj, obj) {
		t.Helper()
		var rim, bore obj
		ids := map[string]int{}
		for _, rec := range c.mustTool("inspect", obj{"what": "edges", "limit": 40})["edges"].([]any) {
			e := rec.(obj)
			switch e["kind"] {
			case "ellipseArc", "ellipse":
				if e["radius"] != nil || e["center"] == nil || e["normal"] == nil || num(e, "length") < 1 {
					t.Fatal("missing analytic section", e)
				}
			default:
				continue
			}
			start, end := str(e, "startVertexId"), str(e, "endVertexId")
			if e["kind"] == "ellipse" {
				if start != "" || end != "" {
					t.Fatal("artificial seam", e)
				}
				bore = e
				continue
			}
			if start == "" || start == end || end == "" {
				t.Fatal("missing signed endpoints", e)
			}
			ids[start]++
			ids[end]++
			if e["center"].([]any)[0].(float64) < 0 {
				rim = e
			}
		}
		if len(ids) != 2 || rim == nil || bore == nil {
			t.Fatal("missing rims", ids, rim, bore)
		}
		for _, n := range ids {
			if n != 2 {
				t.Fatal("inconsistent vertices", ids)
			}
		}
		return rim, bore
	}
	arc, bore := read()
	choice := c.mustTool("inspect", obj{"what": "select", "kind": "edge", "params": obj{"geometry": "ellipseArc", "mode": "one", "furthest": []int{1, 0, 0}}})
	if choice["topoId"] != arc["topoId"] {
		t.Fatal("wrong extreme ellipse", choice, arc)
	}
	z := 5 - .5*math.Hypot(1, .2)
	maxX := (10+.1*z)/math.Sqrt(1-.02*.02) - 6
	row := choice["matches"].([]any)[0].(obj)
	if math.Abs(num(row, "reach")-maxX) > 1e-7 || num(row, "majorRadius") <= num(row, "minorRadius") {
		t.Fatal("incorrect analytic reach", row, maxX)
	}
	c.mustTool("ref_geom", obj{"action": "point", "kind": "edge", "edgeTopoId": arc["topoId"], "datum": obj{"fraction": .375}})
	c.mustTool("ref_geom", obj{"action": "point", "kind": "center", "edgeTopoId": bore["topoId"]})
	before := s.State().Revision
	for _, invalid := range []obj{
		update(obj{"draft2": 3}), update(obj{"depth2": 1}), update(obj{"targetVertexId": arc["startVertexId"], "targetFaceTopoId": plate}),
	} {
		reply := c.rpc("tools/call", obj{"name": "manage_feature", "arguments": invalid})
		if reply.Error == nil || reply.Error.Code != -32602 || s.State().Revision != before {
			t.Fatal("accepted invalid limit", invalid, reply.Error)
		}
	}
	if _, bad, _ := c.callTool("ref_geom", obj{"action": "point", "kind": "edge", "edgeTopoId": bore["topoId"]}); !bad || s.State().Revision != before {
		t.Fatal("accepted a seam on the bore")
	}
	c.mustTool("manage_feature", update(obj{"depth": .65, "draft": 4.2, "both": false, "midplane": false}))
	next := features()[1].(obj)
	if next["targetFaceTopoId"] != plate || next["endCondition"] != "offsetFromSurface" {
		t.Fatal("lost target", next)
	}
	edited, _ := read()
	if edited["topoId"] != arc["topoId"] || edited["length"] == arc["length"] {
		t.Fatal(edited, arc)
	}
	refs := c.mustTool("inspect", obj{"what": "references"})["references"].([]any)
	if !slices.ContainsFunc(refs, func(value any) bool {
		ref := value.(obj)
		return ref["edgeTopoId"] == arc["topoId"] && ref["startVertexId"] == arc["startVertexId"] && num(ref, "fraction") == .375
	}) {
		t.Fatal("lost arc-length origin", refs)
	}
	measure := func(native bool, items ...obj) obj {
		t.Helper()
		return c.mustTool("inspect", obj{"what": "measure", "requireExact": native, "refs": items})
	}
	ref := obj{"edgeTopoId": edited["topoId"]}
	corner := obj{"kind": "vertex", "id": arc["startVertexId"]}
	for _, result := range []obj{measure(false, ref, corner), measure(false, corner, ref)} {
		if result["basis"] != "analytic" || math.Abs(num(result, "distance")) > 1e-8 {
			t.Fatal("named end of an elliptic arc", result)
		}
	}
	analytic := measure(false, ref)
	if analytic["basis"] != "analytic" || math.Abs(num(analytic, "length")-num(edited, "length")) > .0001 {
		t.Fatal("wrong section length", analytic, edited)
	}
	center := measure(false, obj{"edgeTopoId": edited["topoId"], "mode": "center"})
	axis := measure(false, obj{"edgeTopoId": edited["topoId"], "mode": "axis"})
	if center["kind"] != "point" || axis["kind"] != "axis" || !reflect.DeepEqual(center["center"], axis["center"]) || !reflect.DeepEqual(center["center"], analytic["center"]) {
		t.Fatal("wrong section frame", center, axis)
	}
	direction := axis["direction"].([]any)
	if math.Abs(math.Abs(direction[2].(float64))-1/math.Hypot(1, .2)) > 1e-10 {
		t.Fatal("section normal confused with cone axis", axis)
	}
	probe := obj{"point": []float64{7.537, 1.23, 9.11}}
	pair := measure(false, ref, probe)
	reverse := measure(false, probe, ref)
	if pair["basis"] != "analytic" || num(pair, "distance") != num(reverse, "distance") || !reflect.DeepEqual(pair["closest"].([]any)[0], reverse["closest"].([]any)[1]) {
		t.Fatal("wrong witness order", pair, reverse)
	}
	if exchange.Available() {
		touch := measure(true, ref, corner)
		if touch["basis"] != "occt" || math.Abs(num(touch, "distance")) > 1e-6 {
			t.Fatal("OCCT rim misses selected corner", touch)
		}
		measured := measure(true, ref)
		nearest := measure(true, ref, probe)
		if nearest["basis"] != "occt" || math.Abs(num(nearest, "distance")-num(pair, "distance")) > 1e-6 {
			t.Fatal("section witness disagrees with trimmed edge", nearest, pair)
		}
		if measured["basis"] != "occt" || math.Abs(num(measured, "length")-num(edited, "length")) > .0001 {
			t.Fatal("inconsistent occt section", measured, edited)
		}
	}
}

func TestMCPNamedVertex(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "width": 20, "height": 15, "depth": 8})
	edge := c.mustTool("inspect", obj{"what": "edges", "limit": 1})["edges"].([]any)[0].(obj)
	start, end := str(edge, "startVertexId"), str(edge, "endVertexId")
	vertex := func(name string) obj { return obj{"kind": "vertex", "id": name} }
	measure := func(refs ...obj) obj { return c.mustTool("inspect", obj{"what": "measure", "refs": refs}) }
	if result := measure(vertex(start)); result["basis"] != "topology" || result["kind"] != "point" || !reflect.DeepEqual(result["center"], edge["start"]) {
		t.Fatal(edge, result)
	}
	if result := measure(vertex(end), vertex(start)); num(result, "distance") != num(edge, "length") {
		t.Fatal(edge, result)
	}
	op := func(name string) obj {
		return obj{"type": "ref_geom", "params": obj{"action": "point", "kind": "vertex", "datum": obj{"refs": []string{name}}}}
	}
	before := s.State().Revision
	for _, bad := range []obj{
		vertex("vertex:missing|x|y"), vertex(str(edge, "topoId")),
		{"kind": "vertex", "id": start, "point": []int{1, 2, 3}},
		{"kind": "vertex", "id": start, "edgeTopoId": edge["topoId"]},
		{"kind": "vertex", "faceTopoId": "f1:cap_top"},
		{"kind": "vertex", "id": start, "componentId": "c1"},
	} {
		if _, fail, _ := c.callTool("inspect", obj{"what": "measure", "refs": []obj{bad}}); !fail {
			t.Fatal("accepted invalid measurement", bad)
		}
	}
	if _, fail, _ := c.callTool("build_part", obj{"ops": []obj{op(start), op("vertex:missing|x|y")}}); !fail || s.State().Revision != before || len(s.State().Datums) != 0 {
		t.Fatal("incomplete datum batch committed")
	}
	c.mustTool("build_part", obj{"ops": []obj{op(start)}})
	row := c.mustTool("inspect", obj{"what": "references"})["references"].([]any)[0].(obj)
	if row["vertexId"] != start || row["edgeTopoId"] == nil || row["afterId"] == nil {
		t.Fatal(row)
	}
	point := obj{"kind": "refPoint", "id": row["id"]}
	if m := measure(point, vertex(start)); num(m, "distance") != 0 {
		t.Fatal(m)
	}
	c.mustTool("ref_geom", obj{"action": "point", "kind": "vertex", "id": row["id"], "datum": obj{"refs": []string{end}}})
	if m := measure(point, vertex(end)); num(m, "distance") != 0 {
		t.Fatal(m)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	if m := measure(point, vertex(start)); num(m, "distance") != 0 {
		t.Fatal(m)
	}
}

func TestMCPLensInclinedPilotClearance(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	example := exactRebuildExample(t, "lens-inclined-pilots")
	ops := example["ops"].([]any)
	profile := ops[2].(obj)["params"].(obj)["profile"].(obj)
	hole := profile["holes"].([]any)[0].(obj)
	// The bore at y=3 meets z=5-0.4y exactly at its apex for r=.76.
	// Reject this singular end before publishing any of the three steps.
	before := s.State()
	hole["radius"] = .76
	if _, bad, _ := c.callTool("build_part", example); !bad {
		t.Fatal("accepted a closed bore")
	}
	if after := s.State(); after.DocID != before.DocID || after.Revision != before.Revision || len(after.Features) != 0 {
		t.Fatal("failed batch changed the active part")
	}
	hole["radius"] = .95
	result := c.mustTool("build_part", example)
	// Integrate the lens and bore widths below y=(5-z)/.4 at each z.
	// The smaller bore stays open at its own stop, although its apex
	// would be inside the maximum bounding depth of the lens.
	const want = 2600 + 568.690462934 - 4.452943812 - 9.041840071
	if v := num(result["summary"].(obj), "volume"); math.Abs(v-want) > 2 || exchange.Available() && math.Abs(v-want) > .001 {
		t.Fatalf("two local stops: volume %g want %g", v, want)
	}
}

// Both direct calls and the batch path must honour the selected end.
// A stale request cannot rebind or detach an unrelated sketch entity.
func TestMCPProjectionExplicitEnds(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "Front", "width": 30, "height": 16, "depth": 5})
	var edge obj
	for _, raw := range c.mustTool("inspect", obj{"what": "edges"})["edges"].([]any) {
		e := raw.(obj)
		if num(e, "length") == 30 && e["startVertexId"] != nil && e["endVertexId"] != nil {
			edge = e
			break
		}
	}
	if edge == nil {
		t.Fatal("no named edge")
	}
	c.mustTool("sketch", obj{"action": "begin", "plane": "Front"})
	add := func(p obj) string {
		p["action"], p["edgeTopoId"] = "convert", edge["topoId"]
		return c.mustTool("sketch", p)["createdIds"].([]any)[0].(string)
	}
	entity, point := add(obj{}), add(obj{"edgeEndpoint": "start"})
	current := s.State()
	sid := current.Sketch.ID
	check := func(end string) {
		t.Helper()
		var count int
		for _, raw := range c.mustTool("inspect", obj{"what": "sketches"})["sketches"].([]any) {
			sk := raw.(obj)
			if sk["id"] != sid {
				continue
			}
			for _, row := range sk["entities"].([]any) {
				e := row.(obj)
				switch e["id"] {
				case entity:
					if e["startVertexId"] != edge[end+"VertexId"] || e["vertexId"] != nil {
						t.Fatal("segment", e)
					}
				case point:
					if e["vertexId"] != edge[end+"VertexId"] || e["edgeEndpoint"] != end {
						t.Fatal("point", e)
					}
				default:
					t.Fatal(e)
				}
				count++
			}
		}
		if count != 2 {
			t.Fatal(count)
		}
	}
	check("start")
	page := func(args obj) ([]any, obj) {
		t.Helper()
		out := c.mustTool("inspect", args)
		detail := out["sketches"].([]any)[0].(obj)
		rows := detail["projections"].([]any)
		if detail["id"] != sid || detail["entities"] != nil || detail["constraints"] != nil || num(detail, "count") != float64(len(rows)) {
			t.Fatal(detail)
		}
		for _, raw := range rows {
			row := raw.(obj)
			if row["pts"] != nil || row["sourceKind"] != "line" || row["edgeTopoId"] != edge["topoId"] {
				t.Fatal("unexpected source detail", row)
			}
		}
		if calls, ok := out["nextInspect"].([]any); ok {
			return rows, calls[0].(obj)
		}
		return rows, nil
	}
	first, next := page(obj{"what": "sketches", "kind": "projections", "limit": 1})
	if len(first) != 1 || first[0].(obj)["id"] != entity || first[0].(obj)["startVertexId"] != edge["startVertexId"] ||
		next["kind"] != "projections" || next["ifRevision"] != float64(current.Revision) || next["sketchId"] != sid || next["start"] != 1.0 {
		t.Fatal(first, next)
	}
	if last, more := page(next); len(last) != 1 || more != nil || last[0].(obj)["id"] != point || last[0].(obj)["vertexId"] != edge["startVertexId"] {
		t.Fatal(last, more)
	}
	rebind := func(id, end string) obj {
		return obj{"action": "rebind", "entityIds": []string{id}, "edgeTopoId": edge["topoId"], "edgeEndpoint": end}
	}
	for _, bad := range []obj{
		{"action": "detach", "entityIds": []string{entity}, "ifRevision": current.Revision - 1},
		{"action": "detach", "entityIds": []string{point}, "sketchId": "gone"},
		{"action": "rebind", "entityIds": []string{point}, "docId": "gone", "edgeTopoId": edge["topoId"], "edgeEndpoint": "end"},
		{"action": "rebind", "entityIds": []string{point}, "edgeTopoId": edge["topoId"], "faceTopoId": "not-an-edge"},
	} {
		if _, fail, _ := c.callTool("sketch", bad); !fail || s.State().Revision != current.Revision {
			t.Fatal("accepted stale rebind", bad)
		}
	}
	for _, id := range []string{point, entity} {
		c.mustTool("sketch", rebind(id, "end"))
	}
	check("end")
	if _, failed, msg := c.callTool("inspect", next); !failed || !strings.Contains(msg, "revision") {
		t.Fatal("rebound projections accepted a stale page", msg)
	}
	c.mustTool("sketch", obj{"action": "finish"})
	if saved, more := page(obj{"what": "sketches", "kind": "projections", "sketchId": sid, "id": "$last"}); len(saved) != 1 || more != nil || saved[0].(obj)["vertexId"] != edge["endVertexId"] || saved[0].(obj)["edgeEndpoint"] != "end" {
		t.Fatal(saved, more)
	}
	op := func(args obj) obj { return obj{"type": "sketch", "params": args} }
	batch := []obj{op(obj{"action": "edit", "sketchId": sid}), op(rebind(point, "start")), op(rebind(entity, "start")), op(obj{"action": "finish"})}
	rev := s.State().Revision
	for _, invalid := range [][]obj{
		batch[:3],
		{batch[0], batch[1], op(obj{"action": "rebind", "entityIds": []string{entity}, "edgeTopoId": "missing"}), batch[3]},
		{batch[0], batch[1], op(obj{"action": "detach", "sketchId": "other", "entityIds": []string{entity}}), batch[3]},
		{batch[0], batch[1], op(obj{"action": "finish", "sketchId": "other"})},
		{batch[0], batch[0], batch[3]},
	} {
		if _, fail, _ := c.callTool("build_part", obj{"ops": invalid}); !fail || s.State().Revision != rev || s.State().SketchID != "" {
			t.Fatal("partial sketch edit escaped rollback", invalid)
		}
		check("end")
	}
	c.mustTool("build_part", obj{"ops": batch, "dryRun": true})
	check("end")
	c.mustTool("build_part", obj{"ops": batch, "ifRevision": rev})
	check("start")
	c.mustTool("workspace", obj{"action": "undo"})
	check("end")
	c.mustTool("sketch", obj{"action": "edit", "sketchId": sid})
	c.mustTool("sketch", obj{"action": "detach", "entityIds": []string{entity}})
	if rows, more := page(obj{"what": "sketches", "kind": "projections", "limit": 1}); len(rows) != 1 || more != nil || rows[0].(obj)["id"] != point {
		t.Fatal("detached curve counted in filtered page", rows, more)
	}
	if rows, _ := page(obj{"what": "sketches", "kind": "projections", "id": "$1"}); len(rows) != 0 {
		t.Fatal("detached curve still projected", rows)
	}
}

// The partial disks above the first point of contact with z+a*y=c
// contribute to both checks. Reference values come from integrating
// r²(asin(h/r)+π/2)+h sqrt(r²-h²)+span*(h+r), h=clamp((c-z)/a,-r,r).
func TestMCPInclinedShallowAndShortSlot(t *testing.T) {
	type obj = map[string]any
	for _, tc := range []struct {
		name                 string
		plate, tool          float64
		sides, planes, cones int
	}{
		{"shallow-inclined-draft", 32, .013712659037397, 24, 2, 1},
		{"short-slot-inclined-draft", 400, 466.310268221296, 26, 4, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			batch := exactRebuildExample(t, tc.name)
			out := c.mustTool("build_part", batch)
			v := num(out["summary"].(obj), "volume")
			// MCP rounds the sum to four decimal places. Without OCCT the
			// circular ends are inscribed polygons. Budget the fractional
			// disk area lost to their chords on the tool alone.
			tol := .0001
			if !exchange.Available() {
				theta := 2 * math.Pi / float64(tc.sides)
				tol = .00005 + tc.tool*(1-math.Sin(theta)/theta)
			}
			if math.Abs(v-tc.plate-tc.tool) > tol {
				t.Fatalf("draft + separate stop volume %.10f, want %.10f ± %.9g", v, tc.plate+tc.tool, tol)
			}
			f := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[1].(obj)
			if f["endCondition"] != "upToNext" || f["nextPlane"] == nil {
				t.Fatal(f)
			}
			origin, slope := .45, -.1
			if tc.cones == 2 {
				origin, slope = 5, -.2
			}
			law := f["stopDepth"].(obj)
			if math.Abs(num(law, "atOrigin")-origin) > 1e-8 || math.Abs(num(law, "du")) > 1e-8 || math.Abs(num(law, "dv")-slope) > 1e-8 {
				t.Fatal(law)
			}
			faces := c.mustTool("inspect", obj{"what": "faces", "featureId": f["id"], "limit": 16})["faces"].([]any)
			counts := map[string]int{}
			seen := map[string]bool{}
			for _, item := range faces {
				face := item.(obj)
				id := str(face, "topoId")
				if id == "" || seen[id] || face["problem"] != nil {
					t.Fatal("lost analytic wall", face)
				}
				seen[id] = true
				counts[str(face, "kind")]++
			}
			if counts["cone"] != tc.cones || counts["plane"] != tc.planes || len(seen) != tc.planes+tc.cones {
				t.Fatal("wrong inclinations", counts, faces)
			}
			if tc.cones == 1 {
				before := s.State().Revision
				batch["ops"].([]any)[2].(obj)["params"].(obj)["profile"].(obj)["radius"] = .08
				if _, failed, _ := c.callTool("build_part", batch); !failed || s.State().Revision != before {
					t.Fatal("created a cone beyond its apex")
				}
			}
		})
	}
}

// These are native desktop parts. A geometry-only import would match the
// first volume while losing the two distinct, independently driven stops.
func TestMCPDraftReferenceParts(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	check := func(t *testing.T, snap Snapshot, bodies int, volume float64) {
		t.Helper()
		if snap.Kernel == nil || snap.Kernel.Source != "occt" || snap.Kernel.Metrics == nil || len(snap.Bodies) != bodies || math.Abs(snap.reportedVolume()-volume) > 1e-5 {
			t.Fatalf("expected %d solids and %.10f mm³, got %d and %.10f, kernel %+v", bodies, volume, len(snap.Bodies), snap.reportedVolume(), snap.Kernel)
		}
	}
	for _, tc := range []struct {
		name   string
		bodies int
		volume float64
	}{
		{"lens-inclined-pilots", 1, 3155.195679050715},
		{"short-slot-inclined-draft", 2, 866.310268221296},
		{"draft-gauges", 3, 905.164705279635},
		{"crescent-split-draft", 1, 1920.926115574955},
		{"crescent-inclined-draft", 1, 1267.582556343901},
		{"crescent-stop", 2, 1303.394958222855},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			snap, err := s.OpenPath(filepath.Join("testdata", "advanced", tc.name+".osd"))
			if err != nil {
				t.Fatal(err)
			}
			check(t, snap, tc.bodies, tc.volume)
			c := referenceClient(t, s)
			dst := filepath.Join(t.TempDir(), tc.name+".step")
			readback := c.mustTool("export", obj{"format": "step-exact", "path": dst})["exact"].(obj)["readback"].(obj)
			if math.Abs(num(readback, "volume")-tc.volume) > 1e-4 {
				t.Fatal("STEP changed the volume", readback)
			}
			if tc.name != "draft-gauges" {
				return
			}
			var targets [2]string
			gauges := func(c *mcpTestClient, depth float64) {
				t.Helper()
				rows := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)
				if len(rows) != 3 {
					t.Fatal("lost feature history", rows)
				}
				for i, h := range []float64{7, 7 + depth} {
					row := rows[i+1].(obj)
					id := str(row, "targetVertexId")
					if id == "" || targets[i] != "" && id != targets[i] || len(cad.TopoID(id).SupportFaces()) != 4-i || math.Abs(num(row["stopDepth"].(obj), "atOrigin")-h) > 1e-9 {
						t.Fatal("lost gauge", i, row)
					}
					targets[i] = id
				}
			}
			gauges(c, 5)
			if len(snap.Datums) != 1 || snap.Datums[0].VertexID != cad.TopoID(targets[0]) {
				t.Fatal("datum lost the waist", snap.Datums)
			}
			// Integrate 2*r²*acos(6/r)-12*sqrt(r²-36)-π*(11.4-r)² over
			// both draft bands, then add two 3×2 prisms of height 7 and 14.
			const edited = 1161.432676763163
			c.mustTool("manage_feature", obj{"action": "update", "featureId": snap.Features[0].ID, "params": obj{"depth": 7}})
			check(t, s.State(), 3, edited)
			gauges(c, 7)
			saved := filepath.Join(t.TempDir(), "量柱.osd")
			if err := s.SavePath(saved); err != nil {
				t.Fatal(err)
			}
			fresh := newSolid()
			reopened, err := fresh.OpenPath(saved)
			if err != nil {
				t.Fatal(err)
			}
			check(t, reopened, 3, edited)
			gauges(referenceClient(t, fresh), 7)
			c.mustTool("workspace", obj{"action": "undo"})
			check(t, s.State(), 3, tc.volume)
			gauges(c, 5)
		})
	}
}

// A parameter patch must be applied to the same snapshot it was read from,
// even when two clients address a feature with the same ID.
func TestMCPFeatureRevisionGuards(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	other := newMCPTestClient(t, strings.TrimPrefix(c.baseURL, "http://"))
	c.mustTool("create_primitive", objMap{"kind": "box", "width": 20, "height": 10, "depth": 3})
	first := s.State()
	id := first.Features[0].ID
	edit := objMap{"action": "update", "featureId": id, "docId": first.DocID, "ifRevision": first.Revision, "params": objMap{"depth": 5}}
	read, err := s.GetFeature(id)
	if err != nil {
		t.Fatal(err)
	}
	c.mustTool("manage_feature", edit)
	live := s.State()
	if live.Revision != first.Revision+1 || math.Abs(live.reportedVolume()-1000) > 1e-6 {
		t.Fatal(live.Revision, live.reportedVolume())
	}
	// The initial read can be current, yet go stale before the rebuild.
	if _, err := s.applyFeature(t.Context(), id, read, true, first.DocID, first.Revision); err == nil {
		t.Fatal("applied a stale parameter patch")
	}
	for _, action := range []string{"get", "update", "pmi", "delete", "suppress", "reorder", "rollback", "repair", "rename", "set_visible", "isolate"} {
		for _, guard := range []objMap{{"ifRevision": first.Revision}, {"docId": "other", "ifRevision": live.Revision}} {
			guard["action"], guard["featureId"] = action, id
			if r, fail, msg := other.callTool("manage_feature", guard); !fail || r["error"] != "revision_conflict" {
				t.Fatalf("%s ignored guard: %s", action, msg)
			}
		}
	}
	op := objMap{"type": "manage_feature", "params": edit}
	if _, failed, _ := other.callTool("build_part", objMap{"ops": []objMap{op}}); !failed {
		t.Fatal("accepted a per-operation guard")
	}
	if cur := s.State(); cur.Revision != live.Revision || cur.UndoLabel != live.UndoLabel || cur.reportedVolume() != live.reportedVolume() {
		t.Fatal("a rejected operation modified the part")
	}
	other.mustTool("manage_feature", objMap{"action": "rename", "featureId": id, "name": "Pilot", "docId": live.DocID, "ifRevision": live.Revision})
	cur := s.State()
	if cur.Revision != live.Revision+1 || cur.Features[0].Name != "Pilot" {
		t.Fatal("guarded rename failed")
	}
	other.mustTool("workspace", objMap{"action": "undo", "docId": cur.DocID, "ifRevision": cur.Revision})
	if got := s.State(); got.Features[0].Name != live.Features[0].Name || got.reportedVolume() != live.reportedVolume() {
		t.Fatal("guarded undo failed")
	}
}

func TestMCPDatumExtrusionLimits(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	op := func(kind string, args obj) obj { return obj{"type": kind, "params": args} }
	base := obj{"kind": "extrude", "plane": "front", "profile": obj{"kind": "rect", "width": 10, "height": 6}, "targetDatumId": "$op1"}
	ops := []obj{
		op("ref_geom", obj{"action": "point", "kind": "xyz", "origin": []int{2, 3, 9}}),
		op("ref_geom", obj{"action": "frame", "datum": obj{"originId": "$pt"}}),
		op("ref_geom", obj{"action": "add_plane", "kind": "offset", "base": "Front", "offset": 15}),
		op("feature", base),
	}
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			{"targetDatumId": "$op5"}, {"targetDatumId": "$pt99"}, {"targetDatumId": "$ra"},
			{"targetDatumId": "", "depth": 4}, {"targetDatumId": nil, "depth": 4}, {"targetFaces": []obj{{"topoId": "x"}}},
			{"endCondition": "blind", "depth": 5}, {"endCondition": "upToSurface"},
			{"targetFaceTopoId": "stale"}, {"targetVertexId": "vertex:x|y|z"}, {"faceFilter": "top"},
			{"both": true}, {"midplane": true}, {"through": true}, {"depth2": 4},
		} {
			in := maps.Clone(base)
			maps.Copy(in, bad)
			trial := append(slices.Clone(ops[:3]), op("feature", in))
			if _, fail, _ := c.callTool("build_part", obj{"ops": trial}); !fail {
				t.Fatal("accepted conflicting limit", bad)
			}
		}
	})
	c.mustTool("build_part", obj{"ops": ops, "requireExact": exchange.Available()})
	state := s.State()
	pt, cs, plane := state.Datums[0].ID, state.Datums[1].ID, state.RefPlanes[0].ID
	id := state.Features[0].ID
	feature := func() obj {
		return c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[0].(obj)
	}
	check := func(want, mode string, height float64) {
		t.Helper()
		item := feature()
		if item["targetDatumId"] != want || item["endCondition"] != mode || item["targetFaceTopoId"] != nil || item["targetVertexId"] != nil {
			t.Fatal("wrong limit", item)
		}
		if (item["targetPoint"] != nil) != (mode == "upToVertex") || (item["targetPlane"] != nil) != (mode != "upToVertex") {
			t.Fatal("wrong resolved target", item)
		}
		if stop, ok := item["stopDepth"].(obj); !ok || math.Abs(num(stop, "atOrigin")-height) > 1e-8 || num(stop, "du") != 0 || num(stop, "dv") != 0 {
			t.Fatal("stale stop", item)
		}
		if v := num(c.mustTool("inspect", obj{"what": "mass"}), "volume"); math.Abs(v-height*60) > .001 {
			t.Fatal("volume", v, height)
		}
		in, err := s.GetFeature(id)
		if err != nil || in.TargetDatumID != want || len(in.TargetFaces) != 0 || in.TargetVertex != nil {
			t.Fatal("selection leaked derived coordinates", err, in)
		}
	}
	update := func(p obj) obj { return obj{"action": "update", "featureId": id, "params": p} }
	check(pt, "upToVertex", 9)
	c.mustTool("ref_geom", obj{"action": "point", "kind": "xyz", "id": pt, "origin": []int{8, -1, 12}})
	check(pt, "upToVertex", 12)
	c.mustTool("manage_feature", update(obj{"targetDatumId": "$cs1"}))
	check(cs, "upToSurface", 12)
	c.mustTool("manage_feature", update(obj{"endCondition": "offsetFromSurface", "depth": -1.5}))
	check(cs, "offsetFromSurface", 13.5)
	c.mustTool("manage_feature", update(obj{"targetDatumId": "$rp"}))
	check(plane, "offsetFromSurface", 16.5)
	s.Undo()
	check(cs, "offsetFromSurface", 13.5)
	s.Redo()
	check(plane, "offsetFromSurface", 16.5)
	toggle := obj{"action": "suppress", "featureId": id}
	c.mustTool("manage_feature", toggle)
	if item := feature(); item["targetDatumId"] != plane || item["targetPlane"] != nil || item["stopDepth"] != nil {
		t.Fatal("suppressed stop", item)
	}
	c.mustTool("manage_feature", toggle)
	check(plane, "offsetFromSurface", 16.5)
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			{"targetDatumId": "$pt", "targetVertexId": "vertex:x|y|z"},
			{"targetDatumId": "$cs", "targetFaces": []obj{{"topoId": "x"}}},
			{"targetDatumId": "$rp9"}, {"targetDatumId": "$pt1", "endCondition": "upToSurface"},
			{"targetDatumId": nil}, {"targetDatumId": ""}, {"targetDatumId": "top"},
		} {
			if _, fail, _ := c.callTool("build_part", obj{"ops": []obj{op("manage_feature", update(bad))}}); !fail {
				t.Fatal("accepted conflicting edit", bad)
			}
		}
	})
	c.mustTool("manage_feature", update(obj{"endCondition": "twoDir", "depth": 4, "depth2": 6}))
	if item := feature(); item["targetDatumId"] != nil || item["targetPlane"] != nil || item["both"] != true {
		t.Fatal("stale target", item)
	}
	c.mustTool("build_part", obj{"ops": []obj{
		op("ref_geom", obj{"action": "point", "kind": "xyz", "origin": []int{0, 0, 8}}),
		op("manage_feature", update(obj{"targetDatumId": "$op1"})),
	}})
	check(s.State().Datums[1].ID, "upToVertex", 8)
	// Direct sketchless command and a referenced profile stay independent.
	c.mustTool("create_feature", obj{"kind": "extrude", "plane": "front", "merge": false,
		"profile": obj{"kind": "circle", "radius": 1, "center": []int{25, 0}}, "targetDatumId": "$rp1"})
	mass := c.mustTool("inspect", obj{"what": "mass"})
	want, basis := 480+15*math.Pi, "occt"
	if !exchange.Available() {
		// The display mesh uses an inscribed regular polygon. Check the
		// independent 15 mm height against its area, not a circular solid.
		basis = "mesh"
		sketches := s.State().Sketches
		if len(sketches) != 2 || len(sketches[1].Entities) != 1 || sketches[1].Entities[0].Kind != cad.EntityCircle {
			t.Fatal("missing independent circle sketch")
		}
		n := float64(len(sketches[1].Entities[0].Polyline()))
		if n < 24 {
			t.Fatal("unexpected circle resolution", n)
		}
		want = 480 + 15*n*math.Sin(2*math.Pi/n)/2
	}
	if v := num(mass, "volume"); mass["basis"] != basis || math.Abs(v-want) > 1e-5 {
		t.Fatal("second body", mass["basis"], v, want)
	}
}

func TestMCPLinkedPlanes(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	ref := func(params obj) obj { return obj{"type": "ref_geom", "params": params} }
	point := func(x, y, z int) obj { return ref(obj{"action": "point", "kind": "xyz", "origin": []int{x, y, z}}) }
	ops := []obj{
		point(0, 0, 10), point(10, 0, 10), point(0, 10, 14),
		ref(obj{"action": "add_plane", "kind": "threePoint", "pointIds": []string{"$op1", "$pt2", "$op3"}}),
		ref(obj{"action": "point", "kind": "axisPlane", "datum": obj{"refs": []string{"Z", "$op4"}}}),
		ref(obj{"action": "add_plane", "base": "front", "pointIds": []string{"$op5"}, "offset": 2, "count": 2, "name": "Stop"}),
		ref(obj{"action": "edit_plane", "id": "$op6", "base": "Front", "pointIds": []string{"$pt"}, "offset": 3}),
		{"type": "feature", "params": obj{"kind": "extrude", "plane": "front", "targetDatumId": "$op7", "profile": obj{"kind": "rect", "width": 8, "height": 5}}},
	}
	c.mustTool("build_part", obj{"ops": ops, "requireExact": exchange.Available()})
	state := s.State()
	if len(state.RefPlanes) != 3 || len(state.Datums) != 4 {
		t.Fatal(state.RefPlanes, state.Datums)
	}
	rp := state.RefPlanes[2]
	if rp.Name != "Stop 2" || rp.Origin.Z != 13 || rp.Input == nil {
		t.Fatal("bad round trip", rp)
	}
	get := func(id string) obj {
		t.Helper()
		report := c.mustTool("inspect", obj{"what": "references", "id": id})
		rows := report["references"].([]any)
		if len(rows) != 1 {
			t.Fatal(report)
		}
		return rows[0].(obj)
	}
	check := func(height float64) {
		t.Helper()
		if v := num(c.mustTool("inspect", obj{"what": "mass"}), "volume"); math.Abs(v-40*height) > 1e-5 {
			t.Fatal("volume", v, height)
		}
		if z := get(rp.ID)["origin"].([]any)[2].(float64); math.Abs(z-height) > 1e-9 {
			t.Fatal("stale position", z)
		}
	}
	slope := get(state.RefPlanes[0].ID)
	if slope["method"] != "threePoint" || slope["pointIds"].([]any)[1] != state.Datums[1].ID {
		t.Fatal(slope)
	}
	info := get(rp.ID)
	if info["method"] != "offset" || info["base"] != "Front" || info["offset"] != float64(3) || info["pointIds"].([]any)[0] != state.Datums[3].ID {
		t.Fatal(info)
	}
	check(13)
	c.mustTool("ref_geom", obj{"action": "edit_plane", "id": "$rp", "base": "Front", "pointIds": []string{"$pt4"}, "offset": 4, "docId": state.DocID, "ifRevision": state.Revision})
	check(14)
	c.mustTool("ref_geom", obj{"action": "point", "id": "$pt1", "kind": "xyz", "origin": []int{0, 0, 8}})
	check(12)
	s.Undo()
	check(14)
	s.Redo()
	check(12)
	unchangedSketch(t, s, func() {
		for _, action := range []string{"point", "frame", "edit_plane", "add_plane", "add_axis", "edit_axis", "add_curve", "delete_plane", "delete_datum", "delete_axis", "delete_curve", "set_material", "clear_material"} {
			for _, guard := range []obj{{"docId": state.DocID + "x"}, {"ifRevision": state.Revision}} {
				guard["action"] = action
				if _, bad, msg := c.callTool("ref_geom", guard); !bad || !strings.Contains(msg, "revision_conflict") {
					t.Fatal("unguarded", guard, msg)
				}
			}
		}
		for _, bad := range []obj{
			{"action": "edit_plane"}, {"action": "edit_plane", "id": "$rp", "base": "$rp"},
			{"action": "edit_plane", "id": "$rp1", "base": "$rp3"}, {"action": "edit_plane", "id": "$rp", "base": "Front", "offset": -9},
			{"action": "edit_plane", "id": "$rp1", "base": "Front", "pointIds": []string{"$pt4"}},
			{"action": "add_plane", "id": "$rp"}, {"action": "add_plane", "base": "$rp99"},
			{"action": "add_plane", "count": 0}, {"action": "add_plane", "kind": "midplane", "secondId": "Front"},
			{"action": "add_plane", "kind": "angle", "edgeTopoId": "not-an-edge", "angle": 15},
			{"action": "add_plane", "kind": "angle", "secondId": "$rp", "angle": 25},
			{"action": "add_plane", "kind": "threePoint", "pointIds": []string{"$pt2", "$pt1", "$pt2"}},
			{"action": "add_plane", "kind": "offset", "base": "front", "pointIds": []string{"$pt100"}},
			{"action": "delete_plane", "id": "$rp1"},
		} {
			if _, failed, _ := c.callTool("ref_geom", bad); !failed {
				t.Fatal("accepted", bad)
			}
		}
		for _, last := range []obj{
			{"action": "add_plane", "pointIds": []string{"$op3"}},
			{"action": "edit_plane", "id": "$rp", "pointIds": []string{"$op1"}, "base": "$rp"},
			{"action": "add_plane", "docId": "ignored"},
		} {
			if _, failed, _ := c.callTool("build_part", obj{"ops": []obj{point(2, 4, 6), ref(last)}}); !failed {
				t.Fatal("batch committed", last)
			}
		}
	})
	check(12)
}

func TestMCPDatumEdgeDistance(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "Front", "width": 20, "height": 14, "depth": 12})
	var edge obj
	for _, row := range c.mustTool("inspect", obj{"what": "edges"})["edges"].([]any) {
		e := row.(obj)
		if num(e, "length") == 12 && str(e, "startVertexId") != "" && str(e, "endVertexId") != "" {
			edge = e
			break
		}
	}
	if edge == nil {
		t.Fatal("no named vertical edge")
	}
	fromEnd := edge["end"].([]any)[2].(float64) == 12
	start, end := str(edge, "startVertexId"), str(edge, "endVertexId")
	if fromEnd {
		start, end = end, start
	}
	input := func(data obj) obj {
		return obj{"action": "point", "kind": "edge", "edgeTopoId": edge["topoId"], "datum": data}
	}
	op := func(data obj) obj { return obj{"type": "ref_geom", "params": data} }
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			input(obj{"distance": 0}), input(obj{"distance": 12}), input(obj{"distance": -1}),
			input(obj{"distance": 2, "fraction": .4}), input(obj{"fromEnd": true}),
			{"action": "point", "kind": "edge", "edgeTopoId": edge["topoId"], "distance": 5},
			input(obj{"distance": nil}), input(obj{"distance": 10, "fraction": nil}), input(obj{"fromEnd": false}),
			{"action": "frame", "datum": obj{"distance": 1}},
			{"action": "point", "kind": "xyz", "origin": []int{0, 0, 1}, "datum": obj{"distance": 1}},
		} {
			if _, failed, _ := c.callTool("ref_geom", bad); !failed {
				t.Fatal("accepted incompatible distance", bad)
			}
			if _, failed, _ := c.callTool("build_part", obj{"ops": []obj{op(bad)}}); !failed {
				t.Fatal("batch accepted", bad)
			}
		}
	})
	c.mustTool("build_part", obj{"ops": []obj{
		op(input(obj{"distance": 3.5, "fromEnd": fromEnd})),
		op(obj{"action": "add_plane", "pointIds": []string{"$op1"}, "base": "Front"}),
	}})
	state := s.State()
	id, top := state.Datums[0].ID, state.Features[0].ID
	check := func(anchor string, atEnd bool, z float64) {
		t.Helper()
		s1 := s.State()
		v := s1.Datums[0]
		if v.Error != "" || v.ID != id || v.Input.Distance == nil || *v.Input.Distance != 3.5 || v.Input.FromEnd != atEnd ||
			string(v.StartVertexID) != anchor || v.Input.Fraction != nil || math.Abs(v.Pos.Z-z) > 1e-9 || math.Abs(s1.RefPlanes[0].Origin.Z-z) > 1e-9 {
			t.Fatal("distance binding", v, s1.RefPlanes)
		}
		v1 := c.mustTool("inspect", obj{"what": "references", "id": id})["references"].([]any)[0].(obj)
		if v1["fraction"] != nil || v1["startVertexId"] != anchor || v1["fromEnd"] != atEnd || num(v1, "distance") != 3.5 || v1["afterId"] != top {
			t.Fatal(v1)
		}
		*v.Input.Distance = 42
		if *s.State().Datums[0].Input.Distance != 3.5 {
			t.Fatal("distance pointer leaked")
		}
	}
	check(start, fromEnd, 8.5)
	resize := func(h float64) obj { return obj{"action": "update", "featureId": top, "params": obj{"depth": h}} }
	c.mustTool("manage_feature", resize(25))
	check(start, fromEnd, 21.5)
	unchangedSketch(t, s, func() {
		if _, fail, _ := c.callTool("manage_feature", resize(3)); !fail {
			t.Fatal("committed a point outside the edge")
		}
	})
	check(start, fromEnd, 21.5)
	change := input(obj{"distance": 3.5, "fromEnd": !fromEnd})
	change["id"] = "$pt"
	c.mustTool("ref_geom", change)
	check(end, !fromEnd, 3.5)
	s.Undo()
	check(start, fromEnd, 21.5)
	s.Redo()
	check(end, !fromEnd, 3.5)
}

func TestMCPDatumDesign(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	change := func(params map[string]string) obj {
		return obj{"type": "configure", "params": obj{"action": "create", "name": "装配厚度", "variables": obj{"h": "10mm"}, "parameters": params}}
	}
	ops := []obj{
		{"type": "ref_geom", "params": obj{"action": "point", "kind": "xyz", "origin": []int{0, 0, 8}}},
		{"type": "ref_geom", "params": obj{"action": "add_plane", "base": "Front", "pointIds": []string{"$op1"}, "offset": 6}},
		{"type": "feature", "params": obj{"kind": "extrude", "plane": "front", "profile": obj{"kind": "rect", "width": 10, "height": 4}, "endCondition": "offsetFromSurface", "targetDatumId": "$op2", "depth": 2}},
	}
	unchangedSketch(t, s, func() {
		for _, bad := range []map[string]string{
			{"$op1.z": "h", "$pt.z": "h*2"}, {"$pt3.y": "h"}, {"$rp.x": "h"},
			{"$rp.offset": "-20"}, {"$op2.offset": "0", "$last.endOffset": "8"},
		} {
			if _, failed, _ := c.callTool("build_part", obj{"ops": append(slices.Clone(ops), change(bad))}); !failed {
				t.Fatal("accepted invalid design", bad)
			}
		}
	})
	ops = append(ops, change(map[string]string{"$op1.z": "h", "$pt1.x": "-h", "$rp.offset": "h/2", "$last.endOffset": "-h/5"}))
	c.mustTool("build_part", obj{"ops": ops, "requireExact": exchange.Available()})
	ss := s.State()
	pt, plane, base := ss.Datums[0].ID, ss.RefPlanes[0].ID, ss.Features[0].ID
	if math.Abs(ss.Volume-680) > 1e-5 || ss.RefPlanes[0].Origin.Z != 15 || ss.Datums[0].Pos.X != -10 {
		t.Fatal("wrong configured geometry", ss.Volume, ss.RefPlanes, ss.Datums)
	}
	for _, filter := range []struct {
		query, key, expr string
		count            int
	}{
		{"$pt", pt + ".z", "h", 3}, {pt, pt + ".x", "-h", 3}, {"$rp1", plane + ".offset", "h/2", 1}, {base, base + ".endOffset", "-h/5", 3},
	} {
		out := c.mustTool("inspect", obj{"what": "design", "id": filter.query})
		rows := out["parameters"].([]any)
		found := false
		for _, row := range rows {
			p := row.(obj)
			if str(p, "key") == filter.key && str(p, "expression") == filter.expr && p["driven"] == true {
				found = true
			}
		}
		if !found || len(rows) != filter.count {
			t.Fatal(filter, out)
		}
	}
	unchangedSketch(t, s, func() {
		for _, request := range []obj{
			{"action": "point", "kind": "xyz", "id": pt, "origin": []int{-10, 0, 11}},
			{"action": "edit_plane", "id": plane, "base": "Front", "pointIds": []string{pt}, "offset": 3},
		} {
			if _, failed, _ := c.callTool("ref_geom", request); !failed {
				t.Fatal("manual edit erased equation", request)
			}
			if _, failed, _ := c.callTool("build_part", obj{"ops": []obj{{"type": "ref_geom", "params": request}}}); !failed {
				t.Fatal("batch edit erased equation", request)
			}
		}
		if _, failed, _ := c.callTool("manage_feature", obj{"action": "update", "featureId": base, "params": obj{"depth": 1}}); !failed {
			t.Fatal("manual offset erased equation")
		}
	})
	set := func(params obj) obj { return c.mustTool("workspace", obj{"action": "configure", "params": params}) }
	if got := num(set(obj{"action": "set", "variables": obj{"h": "12"}}), "volume"); got != 816 {
		t.Fatal(got)
	}
	if got := num(set(obj{"action": "activate", "id": "default"}), "volume"); got != 480 {
		t.Fatal(got)
	}
	if got := num(set(obj{"action": "activate", "id": ss.Design.ActiveID}), "volume"); got != 816 {
		t.Fatal(got)
	}
	if math.Abs(s.Undo().Volume-480) > 1e-5 {
		t.Fatal("configuration undo lost original dimensions")
	}
}

func TestMCPCrescentDraft(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if schema := c.mustTool("inspect", obj{"what": "schema", "kind": "crescent"}); schema["kind"] != "crescent" || schema["tool"] != "profile" {
		t.Fatal(schema)
	}
	// Integrate A minus A∩B at each Z, clipping all three disks (including
	// the bore) by y <= (5-z)/.2 for the oblique example.
	for _, part := range []struct {
		name     string
		volume   float64
		branches int
	}{
		{"crescent-split-draft", 1920.926115574955, 4},
		{"crescent-inclined-draft", 1267.582556343901, 2},
	} {
		c.mustTool("build_part", exactRebuildExample(t, part.name))
		snap := s.State()
		diff := math.Abs(snap.reportedVolume() - part.volume)
		if diff > 4 || exchange.Available() && (diff > 2e-5 || snap.Kernel.Source != "occt") {
			t.Fatal(part.name, snap.reportedVolume(), snap.Kernel)
		}
		joints := 0
		for _, raw := range c.mustTool("inspect", obj{"what": "edges", "limit": 64})["edges"].([]any) {
			e := raw.(obj)
			if strings.Contains(str(e, "topoId"), "@j") {
				if e["kind"] != "ellipseArc" || e["problem"] != nil || e["startVertexId"] == nil || e["endVertexId"] == nil {
					t.Fatal("unproved joint", e)
				}
				joints++
			}
			if e["kind"] == "arc" && num(e, "radius") == 10 && e["center"].([]any)[0].(float64) == -6 {
				if math.Abs(num(e, "length")-20*(math.Pi-math.Acos(.6))) > .0001 {
					t.Fatal("major arc length", e)
				}
			}
		}
		if joints != part.branches {
			t.Fatal(part.name, joints)
		}
	}
	state := s.State()
	if len(state.Datums) != 3 || state.RefPlanes[0].ID != state.FeatureDetails[0].Params.TargetDatumID {
		t.Fatal("lost inclined limit")
	}
	unchangedSketch(t, s, func() {
		for _, profile := range []obj{
			{"kind": "crescent", "a": []int{0, 0}, "b": []int{12, 0}, "radius": 6},
			{"kind": "crescent", "a": []int{0, 0}, "b": []int{1, 0}, "radius": 9, "radius2": 7},
			{"kind": "crescent", "a": []int{0, 0}, "b": []int{12, 0}, "radius": 10, "holes": []obj{{"kind": "circle", "center": []int{6, 0}, "radius": 1}}},
			{"kind": "crescent", "a": []int{0, 0}, "b": []int{12, 0}, "radius": 10, "radius2": 0},
		} {
			if _, failed, _ := c.callTool("create_feature", obj{"kind": "extrude", "profile": profile, "depth": 3}); !failed {
				t.Fatal("accepted", profile)
			}
		}
	})
}

func TestMCPCrescentConfigurationHistory(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	st, err := s.OpenPath(filepath.Join("testdata", "advanced", "crescent-stop.osd"))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Datums) != 4 || len(st.RefPlanes) != 2 || len(st.Features) != 2 || len(st.Design.Configurations) != 3 {
		t.Fatal("missing history")
	}
	c := referenceClient(t, s)
	type obj = map[string]any
	mark := st.Datums[3]
	if mark.StartVertexID == "" || !strings.Contains(string(mark.Input.EdgeID), "@j") || mark.AfterID != st.Features[0].ID {
		t.Fatal(mark)
	}
	// For each variant the gauge volume is 4π times its height, including
	// the positive shift of half the distance from the measured point.
	cases := []struct{ length, height, base float64 }{
		{1.25, 2.849860609548, 1267.582556343901},
		{2, 1.629484391969, 954.5680397158396},
		{1, 2.9, 1060.6692557214885},
	}
	check := func(i int) {
		t.Helper()
		snap := s.State()
		tc := cases[i]
		want := tc.base + 4*math.Pi*tc.height
		if len(snap.Bodies) != 2 || snap.Kernel.Source != "occt" || math.Abs(snap.reportedVolume()-want) > 2e-5 || snap.BodyMaterials[snap.Bodies[1].ID] != "brass" {
			t.Fatal(i, snap.reportedVolume(), want, snap.BodyMaterials)
		}
		pt := snap.Datums[3]
		if pt.ID != mark.ID || pt.StartVertexID != mark.StartVertexID || pt.Input.EdgeID != mark.Input.EdgeID ||
			pt.Error != "" || pt.Input.Distance == nil || *pt.Input.Distance != tc.length || pt.Pos.Y < 7 ||
			math.Abs(pt.Pos.Z+tc.length/2-tc.height) > 1e-8 || math.Abs(snap.RefPlanes[1].Origin.Z-tc.height) > 1e-8 {
			t.Fatal(i, pt, snap.RefPlanes[1])
		}
		feature := c.mustTool("inspect", obj{"what": "features"})["features"].([]any)[1].(obj)
		if feature["targetDatumId"] != st.RefPlanes[1].ID || math.Abs(num(feature["stopDepth"].(obj), "atOrigin")-tc.height) > 1e-8 {
			t.Fatal(i, feature)
		}
	}
	check(0)
	for _, i := range []int{1, 2, 0, 2} {
		c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "activate", "id": st.Design.Configurations[i].ID}})
		check(i)
	}
	c.mustTool("workspace", obj{"action": "undo"})
	check(0)
	c.mustTool("workspace", obj{"action": "redo"})
	check(2)
	saved := filepath.Join(t.TempDir(), "saved.osd")
	if err := s.SavePath(saved); err != nil {
		t.Fatal(err)
	}
	s = newSolid()
	if _, err := s.OpenPath(saved); err != nil {
		t.Fatal(err)
	}
	c = referenceClient(t, s)
	check(2)
	c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "activate", "id": "default"}})
	check(0)
}

func TestMCPSketchDiskPair(t *testing.T) {
	type obj = map[string]any
	for _, kind := range []string{"lens", "crescent"} {
		s := newSolid()
		c := referenceClient(t, s)
		c.mustTool("sketch", obj{"action": "begin", "plane": "front"})
		add := func(p obj) obj { return obj{"action": "add_entities", "entities": []obj{p}} }
		contact := []obj{{"x": -6, "y": 0}, {"x": 6, "y": 0}, {"x": 0, "y": -8}}
		if _, failed, _ := c.callTool("sketch", add(obj{"kind": kind, "pts": contact[:2]})); !failed {
			t.Fatal("missing crossing")
		}
		c.mustTool("sketch", add(obj{"kind": kind, "pts": contact, "dimensions": []string{"radius", "radius2"}}))
		sk := s.State().Sketch
		if !sk.Solved || len(sk.Entities) != 2 || len(sk.Constraints) != 4 || sk.Entities[1].CW != (kind == "crescent") {
			t.Fatal(sk)
		}
		c.mustTool("sketch", obj{"action": "finish"})
		c.mustTool("create_feature", obj{"kind": "extrude", "sketchId": sk.ID, "depth": 5})
		want := 5 * (200*math.Acos(.6) - 96)
		if kind == "crescent" {
			want = 500*math.Pi - want
		}
		state := s.State()
		if !exchange.Available() {
			// Each polygonal arc contributes a fan of triangles minus the
			// triangle to its chord. The inner wall has negative sweep.
			segment := func(arc *cad.Entity, sweep float64) float64 {
				n := float64(len(arc.Polyline()) - 1)
				if n < 16 {
					t.Fatal("unexpected arc resolution", n)
				}
				return 50 * (n*math.Sin(sweep/n) - math.Sin(sweep))
			}
			a := 2 * math.Acos(.6)
			b := a
			if kind == "crescent" {
				a, b = 2*math.Pi-a, -b
			}
			want = 5 * (segment(sk.Entities[0], a) + segment(sk.Entities[1], b))
		} else if state.Kernel == nil || state.Kernel.Source != "occt" {
			t.Fatal("missing exact disk pair", state.Kernel)
		}
		if got := state.reportedVolume(); math.Abs(got-want) > 1e-5 {
			t.Fatal(kind, got, want)
		}
	}
}

func TestMCPDiskPairDesign(t *testing.T) {
	type obj = map[string]any
	for _, kind := range []string{"lens", "crescent"} {
		t.Run(kind, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			op := obj{"type": "feature", "params": obj{"kind": "extrude", "depth": 4, "plane": "front",
				"profile": obj{"kind": kind, "a": []int{-6, 0}, "b": []int{6, 0}, "radius": 10}}}
			edit := func(cells obj) obj {
				return obj{"type": "configure", "params": obj{"action": "create", "name": "Wide", "variables": obj{"step": "2mm"}, "parameters": cells}}
			}
			unchangedSketch(t, s, func() {
				for _, bad := range []obj{
					{"$op1.centerDistance": "10*step"},
					{"$last.radiusB": "11*step"},
					{"$last.radiusA": "11", "$op1.radiusA": "12"},
				} {
					if _, failed, _ := c.callTool("build_part", obj{"ops": []obj{op, edit(bad)}}); !failed {
						t.Fatal(bad)
					}
				}
			})
			c.mustTool("build_part", obj{"requireExact": exchange.Available(), "ops": []obj{op, edit(obj{
				"$op1.radiusA": "15*step", "$last.radiusB": "11*step", "$op1.centerDistance": "13*step",
			})}})
			snap := s.State()
			id := snap.Features[0].ID
			params := parameterMap(c.mustTool("inspect", obj{"what": "design", "id": id}))
			if len(params) != 4 || math.Abs(params[id+".radiusA"]-30) > 1e-9 || math.Abs(params[id+".radiusB"]-22) > 1e-9 || params[id+".centerDistance"] != 26 {
				t.Fatal(params)
			}
			// Disk overlap is the sum of the two sectors less the kite.
			alpha := math.Acos((900. + 676 - 484) / (2 * 30 * 26))
			beta := math.Acos((484. + 676 - 900) / (2 * 22 * 26))
			area := 900*alpha + 484*beta - 30*26*math.Sin(alpha)
			if kind == "crescent" {
				area = 900*math.Pi - area
			}
			diff := math.Abs(snap.reportedVolume() - 4*area)
			if diff > 15 || exchange.Available() && diff > 2e-5 {
				t.Fatal(diff, snap.Kernel)
			}
			c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "activate", "id": "default"}})
			sid := s.ws.activeTab().partDoc.Features[0].SketchID
			if _, err := s.EditSketch(sid); err != nil {
				t.Fatal(err)
			}
			current, err := s.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{{X: 20, Y: 30}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.FinishSketch(); err == nil || !strings.Contains(err.Error(), "Wide") || s.State().Sketch == nil {
				t.Fatal("discarded a driven size from another row", err)
			}
			// Restoring the pair before leaving edit mode must also restore
			// the independent values and expressions in the inactive row.
			s.DeleteEntities([]string{current.Sketch.Entities[2].ID})
			if _, err = s.FinishSketch(); err != nil {
				t.Fatal(err)
			}
			c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "activate", "id": snap.Design.ActiveID}})
			if math.Abs(s.State().reportedVolume()-snap.reportedVolume()) > 1e-7 {
				t.Fatal("configuration lost after sketch edit")
			}
		})
	}
}

func TestMCPCrescentResize(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	state, err := s.OpenPath(filepath.Join("testdata", "advanced", "crescent-stop.osd"))
	if err != nil {
		t.Fatal(err)
	}
	c := referenceClient(t, s)
	first := state.Datums[3]
	fid := state.Features[0].ID
	change := func(a, b, spacing string) obj {
		return obj{"action": "configure", "params": obj{"action": "set", "parameters": obj{
			fid + ".radiusA": a, fid + ".radiusB": b, fid + ".centerDistance": spacing,
		}}}
	}
	// Independent calculation: at each z, intersect circles of radii
	// A+.2z and B-.2z. Integrate speed on the positive-Y branch from
	// z+.2y=5, and integrate the horizontal slices of retained material.
	for _, tc := range []struct {
		a, b, spacing string
		point         cad.Vec3
		volume        float64
	}{
		{"11", "9.5", "13.2", cad.V3(2.472046090843, 7.710445438606, 2.277075219298), 1708.183041366883},
		{"12", "9", "15", cad.V3(4.270385538715, 7.088074398428, 2.394234066840), 2189.896171794207},
		{"9", "11", "13", cad.V3(-.334708479204, 7.572822040915, 2.287197442588), 1063.268413181550},
		{"10", "10", "12", cad.V3(.741620203183, 7.977969645437, 2.224860609548), 1303.394960962746},
	} {
		c.mustTool("workspace", change(tc.a, tc.b, tc.spacing))
		snap := s.State()
		p := snap.Datums[3]
		if p.Input.EdgeID != first.Input.EdgeID || p.StartVertexID != first.StartVertexID || p.Pos.Sub(tc.point).Len() > 1e-8 ||
			math.Abs(snap.RefPlanes[1].Origin.Z-p.Pos.Z-.625) > 1e-8 || math.Abs(snap.reportedVolume()-tc.volume) > 3e-5 || snap.Kernel.Source != "occt" {
			t.Fatal(tc, p, snap.RefPlanes[1].Origin, snap.reportedVolume())
		}
	}
	unchangedSketch(t, s, func() {
		if _, failed, _ := c.callTool("workspace", change("10", "10", "8")); !failed {
			t.Fatal("the notch must not touch the bore")
		}
	})
}

func TestMCPDesignPages(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	if _, failed, _ := c.callTool("inspect", obj{"what": "design", "id": "$last"}); !failed {
		t.Fatal("resolved a nonexistent feature")
	}
	c.mustTool("create_primitive", obj{"kind": "box", "width": 24, "height": 12, "depth": 3})
	vars := map[string]string{"F": "6", "A": "1", "C": "3", "B": "2", "E": "5"}
	c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "set", "variables": vars}})
	list := func(start int) obj {
		return c.mustTool("inspect", obj{"what": "design", "featureId": "$last", "start": start, "limit": 2})
	}
	a, b, d := list(0), list(2), list(4)
	for i, item := range []obj{a, b, d} {
		if item["truncated"] != (i < 2) || num(item, "start") != float64(i*2) || num(item, "variableCount") != 5 || num(item, "parameterCount") != 3 ||
			len(item["parameters"].([]any)) != []int{2, 1, 0}[i] || len(item["variables"].([]any)) != []int{2, 2, 1}[i] ||
			item["docId"] != s.State().DocID || num(item, "revision") != float64(s.State().Revision) {
			t.Fatal(i, item)
		}
	}
	if num(a, "nextStart") != 2 || num(b, "nextStart") != 4 || d["nextStart"] != nil || d["variables"].([]any)[0].(obj)["name"] != "F" {
		t.Fatal(a, b, d)
	}
	end := list(1 << 30)
	if len(end["parameters"].([]any)) != 0 || len(end["variables"].([]any)) != 0 || end["truncated"] != false {
		t.Fatal(end)
	}
	if _, failed, _ := c.callTool("inspect", obj{"what": "design", "start": -1}); !failed {
		t.Fatal("negative offset")
	}
	c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "set", "variables": obj{"A": "7"}}})
	if _, failed, _ := c.callTool("inspect", obj{"what": "design", "docId": a["docId"], "ifRevision": a["revision"], "start": 2}); !failed {
		t.Fatal("mixed revisions")
	}
}

func TestMCPReferenceVisibility(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	for _, op := range []obj{
		{"action": "add_plane", "kind": "offset", "base": "Front", "name": "Front", "offset": 7},
		{"action": "add_axis", "kind": "twoPlane", "plane1": "$rp", "plane2": "Top"},
		{"action": "point", "kind": "xyz", "origin": []int{2, 3, 4}},
		{"action": "frame", "datum": obj{"originId": "$pt", "xRef": "X", "yRef": "Y"}},
	} {
		c.mustTool("ref_geom", op)
	}
	// The standard name wins over a custom display name. An explicit
	// reference continues to use the persistent plane ID.
	c.mustTool("create_primitive", obj{"kind": "box", "plane": "Front", "width": 12, "height": 8, "depth": 3})
	c.mustTool("create_feature", obj{"kind": "extrude", "plane": "$rp", "profile": obj{"kind": "circle", "radius": 1}, "depth": 2, "merge": false})
	state := s.State()
	if state.Sketches[0].SupportRef.Kind != "standard" || state.Sketches[1].SupportRef.ID != state.RefPlanes[0].ID {
		t.Fatal(state.Sketches)
	}
	refs := []struct{ kind, alias, key, id string }{
		{"plane", "$rp1", "refPlane", state.RefPlanes[0].ID},
		{"axis", "$ra", "refAxis", state.RefAxes[0].ID},
		{"point", "$pt", "refPoint", state.Datums[0].ID},
		{"frame", "$cs", "refFrame", state.Datums[1].ID},
	}
	toggle := func(kind, id string, v bool) obj {
		return obj{"action": "set_visible", "kind": kind, "featureId": id, "visible": v}
	}
	check := func(i int, want bool) {
		t.Helper()
		r := refs[i]
		snap := s.State()
		n := 0
		for _, key := range snap.HiddenIDs {
			if key == r.key+":"+r.id {
				n++
			}
		}
		if (n == 1) != want || n > 1 {
			t.Fatal(r.key, n, snap.HiddenIDs)
		}
		rows := c.mustTool("inspect", obj{"what": "references", "id": r.id})["references"].([]any)
		if len(rows) != 1 || (rows[0].(obj)["hidden"] == true) != want {
			t.Fatal(r, rows)
		}
	}
	for i, r := range refs {
		c.mustTool("manage_feature", toggle(r.kind, r.alias, false))
		check(i, true)
		c.mustTool("workspace", obj{"action": "undo"})
		check(i, false)
		c.mustTool("workspace", obj{"action": "redo"})
		check(i, true)
	}
	c.mustTool("manage_feature", obj{"action": "rename", "kind": "plane", "featureId": "$rp", "name": "Roof"})
	if s.State().Sketches[1].Support != "Roof" {
		t.Fatal("stale support label")
	}
	unchangedSketch(t, s, func() {
		for _, invalid := range []obj{toggle("axis", "$rp", true), toggle("plane", "$rp9", false), toggle("frame", "$pt", true)} {
			if _, failed, _ := c.callTool("manage_feature", invalid); !failed {
				t.Fatal("unresolved target", invalid)
			}
		}
	})
	path := filepath.Join(t.TempDir(), "datums.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	s = newSolid()
	if _, err := s.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	c = referenceClient(t, s)
	for i, r := range refs {
		check(i, true)
		c.mustTool("manage_feature", toggle(r.key, r.id, true))
		check(i, false)
	}
	if st := s.State(); st.Sketches[1].Support != "Roof" || st.Sketches[1].SupportRef.ID != refs[0].id || math.Abs(st.reportedVolume()-state.reportedVolume()) > 1e-7 {
		t.Fatal("visibility changed geometry or identity", st.Sketches)
	}
}

func TestMCPConfigurationPreview(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("ref_geom", obj{"action": "point", "kind": "xyz", "origin": []int{3, 4, 5}})
	c.mustTool("create_primitive", obj{"kind": "box", "width": 20, "height": 12, "depth": 4})
	start := s.State()
	change := obj{"action": "create", "name": "preview", "variables": obj{"h": "10mm", "t": "5"}, "parameters": obj{"$last.depth": "h", "$pt.z": "h+t"}}
	args := obj{"what": "design", "kind": "preview", "id": "$pt", "limit": 1, "params": obj{"change": change}, "requireExact": exchange.Available(), "docId": start.DocID, "ifRevision": start.Revision}
	tab := s.ws.activeTab()
	undo := len(tab.undo)
	trial := c.mustTool("inspect", args)
	if trial["committed"] != false || trial["preview"] != true || trial["docId"] != start.DocID || num(trial, "revision") != float64(start.Revision) || trial["name"] != "preview" || num(trial, "configurationCount") != 2 ||
		trial["activeId"] != nil || trial["configurations"] != nil || trial["intent"] != nil || num(trial, "bodyCount") != 1 || math.Abs(num(trial, "volume")-2400) > 1e-6 || math.Abs(num(trial, "deltaVolume")-1440) > 1e-6 ||
		num(trial, "nextStart") != 1 || num(trial, "parameterCount") != 3 || num(trial, "variableCount") != 2 {
		t.Fatal(trial)
	}
	if exchange.Available() && (trial["exact"] != true || trial["deltaExact"] != true || trial["source"] != "occt") {
		t.Fatal(trial)
	}
	args["start"] = 2
	last := c.mustTool("inspect", args)
	p := last["parameters"].([]any)[0].(obj)
	if last["truncated"] != false || len(last["variables"].([]any)) != 0 || p["key"] != start.Datums[0].ID+".z" || num(p, "value") != 15 || p["expression"] != "h+t" {
		t.Fatal(last)
	}
	for _, bad := range []obj{
		{"what": "design", "kind": "preview"},
		{"what": "design", "kind": "preview", "change": obj{"action": "set", "paramters": obj{"$last.depth": "5"}}},
		{"what": "design", "kind": "preview", "change": obj{"action": "set", "parameters": obj{"$last.depth": "0"}}},
		{"what": "design", "kind": "preview", "change": obj{"action": "set", "parameters": obj{"$last.depth": "5", start.Features[0].ID + ".depth": "9"}}},
		{"what": "design", "kind": "preview", "change": change, "docId": "wrong"},
		{"what": "design", "kind": "preview", "change": change, "ifRevision": start.Revision + 1},
		{"what": "design", "change": change}, {"what": "summary", "change": change},
	} {
		if _, failed, _ := c.callTool("inspect", bad); !failed {
			t.Fatal("accepted", bad)
		}
	}
	if tab.rev != start.Revision || len(tab.undo) != undo || len(s.State().Design.Configurations) != 1 || s.State().Datums[0].Pos.Z != 5 {
		t.Fatal("trial committed")
	}
	commit := obj{"action": "configure", "params": change, "requireExact": exchange.Available(), "docId": trial["docId"], "ifRevision": trial["revision"]}
	actual := c.mustTool("workspace", commit)
	if num(actual, "volume") != 2400 || tab.rev != start.Revision+1 || len(tab.undo) != undo+1 || s.State().Datums[0].Pos.Z != 15 {
		t.Fatal(actual)
	}
	if _, failed, _ := c.callTool("inspect", args); !failed {
		t.Fatal("stale page")
	}
	if _, failed, _ := c.callTool("workspace", commit); !failed {
		t.Fatal("stale commit")
	}
	if s.Undo().Datums[0].Pos.Z != 5 {
		t.Fatal("undo did not restore datum")
	}
}

func TestMCPConfigurationPreviewExactGuard(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	// A configuration can be valid on an empty part but has no OCCT volume.
	// In 3.6 requireExact on configure was accepted without checking it.
	before := s.State()
	create := obj{"action": "create", "name": "EmptyTrial"}
	if _, failed, _ := c.callTool("workspace", obj{"action": "configure", "params": create, "requireExact": true}); !failed {
		t.Fatal("strict configuration on an empty part succeeded")
	}
	if st := s.State(); st.Revision != before.Revision || st.Design.ActiveID != before.Design.ActiveID {
		t.Fatal("rejected strict change was committed")
	}
	c.mustTool("create_primitive", obj{"kind": "box", "width": 20, "height": 12, "depth": 4})
	s.activatePart = func(_ context.Context, _ *cad.Document, b, _ *cad.BuildResult) error {
		b.Kernel = cad.KernelStatus{Source: "mesh"}
		return nil
	}
	start := s.State()
	change := obj{"action": "set", "parameters": obj{"$last.depth": "2"}}
	probe := obj{"what": "design", "kind": "preview", "change": change}
	mesh := c.mustTool("inspect", probe)
	if mesh["exact"] != false || mesh["deltaExact"] != false || mesh["source"] != "mesh" || math.Abs(num(mesh, "volume")-480) > 1e-6 {
		t.Fatal(mesh)
	}
	probe["requireExact"] = true
	if _, failed, _ := c.callTool("inspect", probe); !failed {
		t.Fatal("mesh-only preview passed exact check")
	}
	if _, failed, _ := c.callTool("workspace", obj{"action": "configure", "params": change, "requireExact": true}); !failed {
		t.Fatal("mesh-only commit passed exact check")
	}
	if s.State().Revision != start.Revision || s.State().Volume != start.Volume {
		t.Fatal("failed exact edit committed")
	}
}

// All Go builds of this table are valid. Only the active configuration has
// an OCCT volume, so a strict import must reject the second row by name.
func TestMCPConfigurationPreviewInactiveCSV(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "width": 20, "height": 12, "depth": 4})
	start := s.State()
	fid := start.Features[0].ID
	head := "name,active,param:" + fid + ".depth,suppress:" + fid + "\n"
	change := obj{"action": "import_csv", "csv": head + "量产,true,3,false\n空白件,false,8,true\n"}
	probe := obj{"what": "design", "kind": "preview", "change": change}
	commit := obj{"action": "configure", "params": change, "requireExact": true}
	unchangedSketch(t, s, func() {
		auto := c.mustTool("inspect", probe)
		if num(auto, "configurationCount") != 2 || math.Abs(num(auto, "volume")-720) > 1e-6 {
			t.Fatal(auto)
		}
		probe["requireExact"] = true
		batch := obj{"requireExact": true, "ops": []any{obj{"type": "configure", "params": change}}}
		for _, tc := range []struct {
			tool string
			args obj
		}{{"inspect", probe}, {"workspace", commit}, {"build_part", batch}} {
			if _, failed, text := c.callTool(tc.tool, tc.args); !failed || !strings.Contains(text, "空白件") {
				t.Errorf("%s failed to identify the inactive row: %s", tc.tool, text)
			}
		}
	})
	change["csv"] = head + "量产,true,3,false\n加厚,false,8,false\n"
	valid := c.mustTool("inspect", probe)
	if valid["exact"] != true || math.Abs(num(valid, "volume")-720) > 1e-6 {
		t.Fatal("wrong active row", valid)
	}
	c.mustTool("workspace", commit)
	next := s.State()
	if next.Revision != start.Revision+1 || len(next.Design.Configurations) != 2 || math.Abs(next.reportedVolume()-720) > 1e-6 {
		t.Fatal("bad table", next.Revision, next.Design)
	}
	if undo := s.Undo(); len(undo.Design.Configurations) != 1 || math.Abs(undo.reportedVolume()-960) > 1e-6 {
		t.Fatal("partial import", undo.Design)
	}
}

func TestMCPConfigurationPreviewStrictCSVWorker(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", obj{"kind": "box", "width": 5, "height": 3, "depth": 2, "requireExact": true})
	start := s.State()
	fid := start.Features[0].ID
	csv := "name,active,param:" + fid + ".depth\n有效,true,3\n失败行,false,17\n"
	change := cad.DesignChange{Action: "import_csv", CSV: csv}
	s.activatePart = func(ctx context.Context, doc *cad.Document, b, previous *cad.BuildResult) error {
		if doc.Features[0].Depth == 17 {
			return fmt.Errorf("worker rejected inactive row")
		}
		return exchange.ActivatePartContext(ctx, doc, b, previous)
	}
	unchangedSketch(t, s, func() {
		if _, err := s.PreviewConfiguration(change, start.DocID, start.Revision); err == nil || !strings.Contains(err.Error(), "失败行") {
			t.Errorf("ignored inactive row in preview: %v", err)
		}
		if _, err := s.Configure(change, start.DocID, start.Revision); err == nil || !strings.Contains(err.Error(), "失败行") {
			t.Errorf("ignored inactive row in configure: %v", err)
		}
	})
	unchangedSketch(t, s, func() {
		args := obj{"requireExact": true, "ops": []any{obj{"type": "configure", "params": change}}}
		if _, failed, text := c.callTool("build_part", args); !failed || !strings.Contains(text, "失败行") {
			t.Fatal("ignored inactive row in batch", text)
		}
	})
}

func TestMCPLinkedAxesAndExactPattern(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	link := func(params obj) obj { return obj{"type": "ref_geom", "params": params} }
	ops := []obj{
		link(obj{"action": "point", "kind": "xyz", "origin": []int{20, 0, 0}}),
		link(obj{"action": "point", "kind": "xyz", "origin": []int{20, 0, 10}}),
		link(obj{"action": "add_axis", "kind": "pointPair", "name": "轴位", "pointIds": []string{"$op1", "$op2"}}),
		{"type": "primitive", "params": obj{"kind": "box", "plane": "front", "width": 8, "height": 4, "depth": 3}},
		{"type": "feature", "params": obj{"kind": "circularPattern", "axis": "$op3", "sourceFeature": "$op4", "count": 2, "angle": 90, "individualBodies": true}},
	}
	c.mustTool("build_part", obj{"requireExact": exchange.Available(), "ops": ops})
	start := s.State()
	id := start.RefAxes[0].ID
	check := func(x, sign float64, kind string) {
		t.Helper()
		state := s.State()
		if len(state.RefAxes) != 1 || state.RefAxes[0].ID != id || state.RefAxes[0].Dir != cad.V3(0, 0, sign) || state.RefAxes[0].Origin.X != x ||
			len(state.Bodies) != 2 || len(state.Features) != 2 || s.ws.activeTab().partDoc.Features[1].Axis != id || math.Abs(state.reportedVolume()-192) > 1e-5 {
			t.Fatal(state.RefAxes, state.Features, state.reportedVolume())
		}
		if exchange.Available() && (state.Kernel == nil || state.Kernel.Source != "occt" || state.Kernel.Metrics == nil || state.Kernel.Metrics.Solids != 2) {
			t.Fatal("unverified", state.Kernel)
		}
		tab := s.ws.activeTab()
		center := func(i int) cad.Vec3 { a, b := tab.partBuild.Bodies[i].Bounds(); return a.Add(b).Scale(.5) }
		base, copy := center(0), center(1)
		want := cad.V3(x-sign*base.Y, sign*(base.X-x), base.Z)
		if copy.Dist(want) > 1e-6 {
			t.Fatal("pattern did not follow", base, copy, want)
		}
		item := c.mustTool("inspect", obj{"what": "references", "id": id})["references"].([]any)[0].(obj)
		if item["method"] != kind || item["pointIds"].([]any)[0] != start.Datums[0].ID || item["name"] != "轴位" || item["id"] != id {
			t.Fatal(item)
		}
		if kind == "pointNormal" && (item["plane1"] != "Front" || item["flip"] != true) {
			t.Fatal(item)
		}
	}
	check(20, 1, "pointPair")
	c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "set", "parameters": obj{"$pt1.x": "24", "$pt2.x": "24"}}})
	check(24, 1, "pointPair")
	edit := obj{"action": "edit_axis", "id": "$ra", "kind": "pointNormal", "plane1": "front", "pointIds": []string{"$pt1"}, "flip": true}
	stale := maps.Clone(edit)
	stale["ifRevision"] = start.Revision
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			stale, {"action": "edit_axis", "kind": "pointPair", "pointIds": []string{"$pt1", "$pt2"}},
			{"action": "add_axis", "id": id, "kind": "pointNormal", "plane1": "front", "pointIds": []string{"$pt1"}},
			{"action": "edit_axis", "id": "$ra1", "kind": "pointPair", "pointIds": []string{"$pt", "$pt2"}},
			{"action": "edit_axis", "id": "$ra", "kind": "pointNormal", "pointIds": []string{"$pt1"}, "base": "Right"},
			{"action": "add_axis", "kind": "pointPair", "pointIds": []string{"$pt1", "$pt2"}, "origin": []int{0, 0, 0}},
			{"action": "add_axis", "kind": "twoPoint", "a": []int{1, 2}, "b": []int{3, 4, 5}},
			{"action": "add_axis", "kind": "twoPlane", "plane1": "Front", "plane2": "Top", "dir": []int{1, 0, 0}},
			{"action": "add_axis", "kind": "dir", "a": []int{0, 0, 0}, "b": []int{3, 4, 5}, "dir": []int{1, 0, 0}},
		} {
			if _, failed, _ := c.callTool("ref_geom", bad); !failed {
				t.Fatal("accepted", bad)
			}
		}
		if _, failed, _ := c.callTool("ref_geom", obj{"action": "delete_datum", "id": "$pt1"}); !failed {
			t.Fatal("orphaned pattern")
		}
		if _, failed, _ := c.callTool("build_part", obj{"ops": []obj{link(edit), link(obj{"action": "edit_axis", "id": "$op1", "kind": "pointPair", "pointIds": []string{"$pt1", "$pt1"}})}}); !failed {
			t.Fatal("partial axis edit")
		}
	})
	c.mustTool("ref_geom", edit)
	check(24, -1, "pointNormal")
	s.Undo()
	check(24, 1, "pointPair")
	s.Redo()
	check(24, -1, "pointNormal")
	path := filepath.Join(t.TempDir(), "axis.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	check(24, -1, "pointNormal")
	c.mustTool("build_part", obj{"ops": []obj{link(obj{"action": "edit_axis", "id": "$ra", "kind": "pointPair", "pointIds": []string{"$pt1", "$pt2"}})}})
	check(24, 1, "pointPair")
}

func TestMCPLinkedAxisDesignGuard(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	c := referenceClient(t, s)
	part := c.mustTool("build_part", obj{"newPart": true, "ops": []obj{
		{"type": "ref_geom", "params": obj{"action": "point", "kind": "xyz", "origin": []int{0, 0, 0}}},
		{"type": "ref_geom", "params": obj{"action": "add_axis", "kind": "dir", "dir": []int{0, 1, 0}}},
		{"type": "primitive", "params": obj{"kind": "cylinder", "plane": "top", "diameter": 120, "depth": 12}},
		{"type": "feature", "params": obj{"kind": "hole", "attach": obj{"face": "top", "featureId": "$op3"}, "points": [][]float64{{46, 0}}, "diameter": 8.5, "through": true}},
		{"type": "feature", "params": obj{"kind": "circularPattern", "sourceFeature": "$op4", "axis": "$op2", "angle": 360, "count": 6}},
	}})
	ids := part["createdIds"].([]any)
	pcd := ids[4].(string) + ".boltCircleDiameter"
	edit := obj{"action": "edit_axis", "id": "$ra", "kind": "pointNormal", "params": obj{"plane1": "Top", "pointIds": []string{"$pt"}}}
	configure := func(params obj) { c.mustTool("workspace", obj{"action": "configure", "params": params}) }
	reject := func(want string) {
		t.Helper()
		state := s.State()
		unchangedSketch(t, s, func() {
			msg := toolCallErrorMessage(t, c, "ref_geom", edit)
			if !strings.Contains(msg, pcd) || !strings.Contains(msg, want) {
				t.Fatal(msg)
			}
			if _, err := s.PreviewRefAxis(RefAxisInput{ID: ids[1].(string), Kind: "pointNormal", Plane1: "Top", PointIDs: []string{ids[0].(string)}}, state.DocID, state.Revision); err == nil || !strings.Contains(err.Error(), pcd) {
				t.Fatal(err)
			}
		})
	}
	// Even a coincident axis can move independently in the next configuration.
	// A rebind may not silently remove a formula or a value in an inactive row.
	configure(obj{"action": "set", "variables": obj{"size": "92mm"}, "parameters": obj{pcd: "size"}})
	reject("方程")
	c.mustTool("workspace", obj{"action": "undo"})
	configure(obj{"action": "create", "name": "Smaller", "parameters": obj{pcd: "88"}})
	configure(obj{"action": "activate", "id": "default"})
	reject("独立")
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("workspace", obj{"action": "undo"})
	c.mustTool("ref_geom", edit)
	unchangedSketch(t, s, func() {
		if _, failed, _ := c.callTool("workspace", obj{"action": "configure", "params": obj{"action": "set", "parameters": obj{pcd: "88"}}}); !failed {
			t.Fatal("linked axis accepted a stale pitch circle")
		}
	})
	configure(obj{"action": "set", "parameters": obj{"$pt1.x": "2", ids[4].(string) + ".count": "8"}})
	state := s.State()
	if state.RefAxes[0].Origin.X != 2 || state.RefAxes[0].Dir != cad.V3(0, 1, 0) || state.Features[2].Error != "" || state.FeatureDetails[2].Params.Count != 8 {
		t.Fatal(state.RefAxes, state.Features)
	}
}

func TestMCPVertexAxis(t *testing.T) {
	type obj = map[string]any
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	c := referenceClient(t, s)
	_, ids := pickedPlateDiagonal(t, s)
	shape := func(vertices []cad.TopoID) obj {
		return obj{"action": "add_axis", "kind": "vertexPair", "params": obj{"vertexIds": vertices}}
	}
	batch := func(ops ...obj) obj {
		var rows []obj
		for _, in := range ops {
			rows = append(rows, obj{"type": "ref_geom", "params": in})
		}
		return obj{"ops": rows, "requireExact": exchange.Available()}
	}
	unchangedSketch(t, s, func() {
		for _, bad := range []obj{
			shape(ids[:1]), shape([]cad.TopoID{ids[0], ids[0]}),
			{"action": "add_axis", "kind": "vertexPair", "vertexIds": ids, "a": []int{0, 0, 0}},
			{"action": "add_axis", "kind": "vertexPair", "vertexIds": ids, "pointIds": []string{"$pt1", "$pt2"}},
			{"action": "add_axis", "kind": "twoPlane", "plane1": "Front", "plane2": "Top", "vertexIds": ids},
			{"action": "point", "kind": "xyz", "origin": []int{0, 0, 0}, "vertexIds": ids},
		} {
			if _, failed, _ := c.callTool("ref_geom", bad); !failed {
				t.Fatal("invalid vertex axis", bad)
			}
		}
		if _, failed, _ := c.callTool("build_part", batch(shape(ids), shape([]cad.TopoID{ids[1], "vertex:missing"}))); !failed {
			t.Fatal("partial vertex pair accepted")
		}
	})
	c.mustTool("build_part", batch(shape(ids)))
	st := s.State()
	if len(st.RefAxes) != 1 || len(st.Datums) != 2 {
		t.Fatal("partial vertex pair", st.RefAxes, st.Datums)
	}
	id := st.RefAxes[0].ID
	verify := func(pair []cad.TopoID, first int) {
		t.Helper()
		row := c.mustTool("inspect", obj{"what": "references", "id": id})["references"].([]any)[0].(obj)
		got := row["vertexIds"].([]any)
		pts := row["pointIds"].([]any)
		if row["method"] != "pointPair" || len(got) != 2 || len(pts) != 2 || row["id"] != id {
			t.Fatal(row)
		}
		state := s.State()
		if len(state.Datums) != first+2 {
			t.Fatal("lost independent points", state.Datums)
		}
		for i, v := range pair {
			if got[i] != string(v) || pts[i] != state.Datums[first+i].ID || !state.Datums[first+i].Hidden {
				t.Fatal(row)
			}
		}
	}
	verify(ids, 0)
	reversed := []cad.TopoID{ids[1], ids[0]}
	c.mustTool("ref_geom", obj{"action": "edit_axis", "kind": "vertexPair", "id": "$ra", "params": obj{"vertexIds": reversed, "flip": true}})
	verify(reversed, 2)
	if s.State().RefAxes[0].Dir.Dist(st.RefAxes[0].Dir) > 1e-9 {
		t.Fatal("flipped order")
	}
	c.mustTool("workspace", obj{"action": "undo"})
	verify(ids, 0)
	c.mustTool("workspace", obj{"action": "undo"})
	if after := s.State(); len(after.Datums) > 0 || len(after.RefAxes) > 0 {
		t.Fatal("partial undo")
	}
	c.mustTool("ref_geom", shape(ids))
	if after := s.State(); len(after.Datums) != 2 || len(after.RefAxes) != 1 || after.RefAxes[0].Input.Kind != "pointPair" {
		t.Fatal("failed live vertex selection", after.RefAxes)
	}
}
