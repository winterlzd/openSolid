package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeArgsWithReportAliasesAndUnknownFields(t *testing.T) {
	type sampleArgs struct {
		Kind       string    `json:"kind"`
		Center     []float64 `json:"center,omitempty"`
		Width      float64   `json:"width,omitempty"`
		Height     float64   `json:"height,omitempty"`
		Depth      float64   `json:"depth,omitempty"`
		Radius     float64   `json:"radius,omitempty"`
		HoleType   string    `json:"holeType,omitempty"`
		EdgeFilter string    `json:"edgeFilter,omitempty"`
	}

	opts := DecodeOptions{
		Aliases: map[string]string{
			"pos":          "center",
			"r":            "radius",
			"filletradius": "radius",
		},
		IgnoreKeys: []string{"params", "ifRevision", "docId"},
	}

	// 1. Synonym aliases + snake_case auto-collapse + ignored envelope keys -> zero warnings.
	raw := json.RawMessage(`{
		"kind": "box",
		"pos": [10, 20],
		"width": 50,
		"height": 30,
		"depth": 10,
		"filletRadius": 4,
		"hole_type": "counterbore",
		"edge_filter": "top",
		"ifRevision": 3,
		"docId": "doc-1"
	}`)
	got, rep, err := DecodeArgsWithReport[sampleArgs](raw, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Center) != 2 || got.Center[0] != 10 || got.Center[1] != 20 {
		t.Fatalf("alias pos->center failed: %+v", got.Center)
	}
	if got.Radius != 4 {
		t.Fatalf("alias filletRadius->radius failed: %v", got.Radius)
	}
	if got.HoleType != "counterbore" || got.EdgeFilter != "top" {
		t.Fatalf("snake_case normalization failed: holeType=%q edgeFilter=%q", got.HoleType, got.EdgeFilter)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("expected 0 warnings, got %v", rep.Warnings)
	}

	// 2. Explicit canonical key must NOT be overwritten by alias.
	rawBoth := json.RawMessage(`{"kind":"box","radius":9,"r":2}`)
	gotBoth, _, err := DecodeArgsWithReport[sampleArgs](rawBoth, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotBoth.Radius != 9 {
		t.Fatalf("expected canonical radius=9 to win over alias r=2, got %v", gotBoth.Radius)
	}

	// 3. Unknown fields trigger edit-distance suggestions and generic ignored notice.
	rawBad := json.RawMessage(`{"kind":"box","z_height":15,"radus":3,"completelyUnrelatedXyz":1}`)
	_, repBad, err := DecodeArgsWithReport[sampleArgs](rawBad, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(repBad.UnknownFields) != 3 {
		t.Fatalf("expected 3 unknown fields, got %v", repBad.UnknownFields)
	}
	joined := strings.Join(repBad.Warnings, "\n")
	if !strings.Contains(joined, `unknown field "z_height" (did you mean "height"?)`) {
		t.Fatalf("expected z_height -> height suggestion, got:\n%s", joined)
	}
	if !strings.Contains(joined, `unknown field "radus" (did you mean "radius"?)`) {
		t.Fatalf("expected radus -> radius suggestion, got:\n%s", joined)
	}
	if !strings.Contains(joined, `unknown field "completelyUnrelatedXyz" (ignored)`) {
		t.Fatalf("expected generic ignored warning, got:\n%s", joined)
	}

	// 4. Short unknown keys must not produce unrelated 2-char suggestions (e.g. "z" != "op").
	type depthOnlyArgs struct {
		Kind  string  `json:"kind"`
		Op    string  `json:"op,omitempty"`
		To    string  `json:"to,omitempty"`
		Depth float64 `json:"depth,omitempty"`
	}
	_, repShort, err := DecodeArgsWithReport[depthOnlyArgs](json.RawMessage(`{"kind":"extrude","z":10,"z_height":15}`), DecodeOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	shortJoined := strings.Join(repShort.Warnings, "\n")
	if !strings.Contains(shortJoined, `unknown field "z" (ignored)`) {
		t.Fatalf("expected short unknown key z to be ignored without bogus suggestion, got:\n%s", shortJoined)
	}
	if !strings.Contains(shortJoined, `unknown field "z_height" (did you mean "depth"?)`) {
		t.Fatalf("expected z_height on depth-only struct to suggest depth, got:\n%s", shortJoined)
	}

	// 5. Empty / null inputs decode cleanly to zero value.
	if _, _, err := DecodeArgsWithReport[sampleArgs](nil, opts); err != nil {
		t.Fatalf("nil raw should decode cleanly: %v", err)
	}
	if _, _, err := DecodeArgsWithReport[sampleArgs](json.RawMessage("null"), opts); err != nil {
		t.Fatalf("null raw should decode cleanly: %v", err)
	}
}

func TestServerToolListFilterAndSessionProfile(t *testing.T) {
	srv := NewServer(ServerInfo{Name: "test", Version: "1.0"})
	srv.AddTool(Tool{Name: "core_tool", InputSchema: map[string]any{"type": "object"}}, func(context.Context, json.RawMessage) (*ToolResult, error) {
		return TextResult("ok"), nil
	})
	srv.AddTool(Tool{Name: "extra_tool", InputSchema: map[string]any{"type": "object"}}, func(context.Context, json.RawMessage) (*ToolResult, error) {
		return TextResult("ok"), nil
	})
	srv.SetToolListFilter(func(ctx context.Context, tools []Tool) []Tool {
		if ToolProfileFromContext(ctx) != "lite" {
			return tools
		}
		var out []Tool
		for _, tool := range tools {
			if tool.Name == "core_tool" {
				out = append(out, tool)
			}
		}
		return out
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	post := func(url, sid, method string, params any) (http.Header, map[string]any) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if sid != "" {
			req.Header.Set(headerSessionID, sid)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post %s: %v", method, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode %s: %v", method, err)
		}
		return resp.Header, out
	}

	// Initialize with ?profile=lite; session should remember profile on subsequent calls.
	hdr, _ := post(ts.URL+"/mcp?profile=lite", "", "initialize", map[string]any{"protocolVersion": LatestProtocolVersion})
	sid := hdr.Get(headerSessionID)
	if sid == "" {
		t.Fatalf("expected session id")
	}

	// Subsequent tools/list WITHOUT ?profile=lite inherits session profile "lite".
	_, listResp := post(ts.URL+"/mcp", sid, "tools/list", map[string]any{})
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "core_tool" {
		t.Fatalf("expected inherited lite profile with 1 tool, got %+v", tools)
	}

	// Unprofiled request returns all 2 tools.
	_, fullResp := post(ts.URL+"/mcp", "", "tools/list", map[string]any{})
	fullTools := fullResp["result"].(map[string]any)["tools"].([]any)
	if len(fullTools) != 2 {
		t.Fatalf("expected 2 tools without profile, got %d", len(fullTools))
	}
}
