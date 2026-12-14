package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	srv := NewServer(ServerInfo{
		Name:         "openSolid-test",
		Version:      "0.9.0",
		Instructions: "Use sketchless tools to model parts.",
	})

	srv.AddTool(Tool{
		Name:        "echo",
		Description: "Echo input message",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"msg": map[string]any{"type": "string"},
			},
			"required": []string{"msg"},
		},
		Annotations: &ToolAnnotations{
			ReadOnlyHint:    BoolPtr(true),
			DestructiveHint: BoolPtr(false),
			IdempotentHint:  BoolPtr(true),
		},
	}, func(_ context.Context, raw json.RawMessage) (*ToolResult, error) {
		args, err := DecodeArgs[struct {
			Msg string `json:"msg"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if args.Msg == "" {
			return nil, InvalidParamsError("msg is required")
		}
		return JSONResult(map[string]any{"echo": args.Msg, "len": len(args.Msg)}), nil
	})

	srv.AddTool(Tool{
		Name:        "fail_tool",
		Description: "Returns a tool-level error",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, raw json.RawMessage) (*ToolResult, error) {
		args, err := DecodeArgs[struct {
			Mode string `json:"mode"`
		}](raw)
		if err != nil {
			return nil, err
		}
		switch args.Mode {
		case "panic":
			panic("boom")
		case "goerr":
			return nil, errors.New("cad rebuild failed")
		default:
			return ErrorResult("geometry invalid"), nil
		}
	})

	srv.AddResource(Resource{
		URI:         "opensolid://workspace",
		Name:        "Workspace",
		Description: "Open tabs summary",
		MimeType:    "application/json",
	}, func(_ context.Context, uri string) (*ResourceContent, error) {
		return JSONResourceContent(uri, map[string]any{"activeDoc": "doc-1", "tabs": 1})
	})

	srv.AddResourceTemplate(ResourceTemplate{
		URITemplate: "opensolid://feature/{id}",
		Name:        "Feature",
		MimeType:    "application/json",
	}, func(uri string) bool {
		return strings.HasPrefix(uri, "opensolid://feature/")
	}, func(_ context.Context, uri string) (*ResourceContent, error) {
		id := strings.TrimPrefix(uri, "opensolid://feature/")
		return JSONResourceContent(uri, map[string]any{"featureId": id})
	})

	srv.AddPrompt(Prompt{
		Name:        "model_part",
		Description: "Sketchless CAD modeling guidance",
		Arguments: []PromptArg{
			{Name: "goal", Description: "Part to build", Required: true},
		},
	}, func(_ context.Context, args map[string]string) (*PromptResult, error) {
		goal := args["goal"]
		if goal == "" {
			goal = "bracket"
		}
		return &PromptResult{
			Description: "Modeling instructions",
			Messages: []PromptMessage{
				{
					Role:    "user",
					Content: ContentBlock{Type: "text", Text: "Build " + goal + " using build_part."},
				},
			},
		}, nil
	})

	return srv
}

func startTestServer(t *testing.T, srv *Server) string {
	t.Helper()
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown returned error: %v", err)
		}
	})
	return "http://" + srv.Addr()
}

func postRPC(t *testing.T, baseURL, sessionID string, payload any) (*http.Response, []byte) {
	t.Helper()
	var body []byte
	switch v := payload.(type) {
	case string:
		body = []byte(v)
	default:
		var err error
		body, err = json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
	}

	req, err := http.NewRequest(http.MethodPost, baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		req.Header.Set(headerSessionID, sessionID)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /mcp failed: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, data
}

func TestInitializeAndVersionNegotiation(t *testing.T) {
	srv := newTestServer(t)
	baseURL := startTestServer(t, srv)

	cases := []struct {
		name      string
		requested string
		want      string
	}{
		{"latest 2025-06-18", "2025-06-18", "2025-06-18"},
		{"2025-03-26", "2025-03-26", "2025-03-26"},
		{"2024-11-05", "2024-11-05", "2024-11-05"},
		{"unknown falls back to latest", "2099-01-01", LatestProtocolVersion},
		{"empty falls back to latest", "", LatestProtocolVersion},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := postRPC(t, baseURL, "", map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "initialize",
				"params": map[string]any{
					"protocolVersion": tc.requested,
					"clientInfo":      map[string]any{"name": "test-client", "version": "1.0"},
				},
			})
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status=%d body=%s", resp.StatusCode, body)
			}
			sid := resp.Header.Get(headerSessionID)
			if len(sid) < 16 {
				t.Fatalf("expected crypto-random Mcp-Session-Id, got %q", sid)
			}
			if gotPV := resp.Header.Get(headerProtocolVersion); gotPV != tc.want {
				t.Fatalf("header protocolVersion=%q want %q", gotPV, tc.want)
			}

			var rpcResp struct {
				JSONRPC string           `json:"jsonrpc"`
				ID      int              `json:"id"`
				Result  InitializeResult `json:"result"`
				Error   *RPCError        `json:"error"`
			}
			if err := json.Unmarshal(body, &rpcResp); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if rpcResp.Error != nil {
				t.Fatalf("unexpected error: %+v", rpcResp.Error)
			}
			if rpcResp.Result.ProtocolVersion != tc.want {
				t.Fatalf("negotiated=%q want %q", rpcResp.Result.ProtocolVersion, tc.want)
			}
			if rpcResp.Result.ServerInfo.Name != "openSolid-test" {
				t.Fatalf("serverInfo.name=%q", rpcResp.Result.ServerInfo.Name)
			}
			if rpcResp.Result.Capabilities.Tools == nil || rpcResp.Result.Capabilities.Resources == nil || rpcResp.Result.Capabilities.Prompts == nil {
				t.Fatalf("expected tools/resources/prompts capabilities, got %+v", rpcResp.Result.Capabilities)
			}

			// Send notifications/initialized -> 202 Accepted with empty body.
			nResp, nBody := postRPC(t, baseURL, sid, map[string]any{
				"jsonrpc": "2.0",
				"method":  "notifications/initialized",
			})
			if nResp.StatusCode != http.StatusAccepted {
				t.Fatalf("initialized notification status=%d want 202", nResp.StatusCode)
			}
			if len(nBody) != 0 {
				t.Fatalf("expected empty body for notification, got %q", nBody)
			}
		})
	}
}

func TestToolsResourcesPromptsAndErrors(t *testing.T) {
	srv := newTestServer(t)
	baseURL := startTestServer(t, srv)

	// Initialize session.
	initResp, _ := postRPC(t, baseURL, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": ProtocolVersion20250618},
	})
	sid := initResp.Header.Get(headerSessionID)

	// ping
	resp, body := postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "ping",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"result":{}`) {
		t.Fatalf("ping failed: status=%d body=%s", resp.StatusCode, body)
	}

	// tools/list
	resp, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/list",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/list status=%d", resp.StatusCode)
	}
	var listRes struct {
		Result ListToolsResult `json:"result"`
	}
	if err := json.Unmarshal(body, &listRes); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listRes.Result.Tools) != 2 || listRes.Result.Tools[0].Name != "echo" {
		t.Fatalf("unexpected tools list: %+v", listRes.Result.Tools)
	}
	if listRes.Result.Tools[0].Annotations == nil || !*listRes.Result.Tools[0].Annotations.ReadOnlyHint {
		t.Fatalf("expected readOnlyHint=true on echo tool")
	}

	// tools/call success (checks compact JSON + structuredContent + no HTML escaping)
	resp, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "echo",
			"arguments": map[string]any{"msg": "a<b&c>d"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/call status=%d body=%s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), `\u003c`) {
		t.Fatalf("expected unescaped HTML chars in compact JSON, got %s", body)
	}
	var callRes struct {
		Result ToolResult `json:"result"`
		Error  *RPCError  `json:"error"`
	}
	if err := json.Unmarshal(body, &callRes); err != nil {
		t.Fatalf("unmarshal tools/call: %v", err)
	}
	if callRes.Error != nil || callRes.Result.IsError {
		t.Fatalf("unexpected error: %+v / %+v", callRes.Error, callRes.Result)
	}
	if len(callRes.Result.Content) != 1 || !strings.Contains(callRes.Result.Content[0].Text, `"echo":"a<b&c>d"`) {
		t.Fatalf("unexpected content: %+v", callRes.Result.Content)
	}
	if callRes.Result.StructuredContent != nil {
		t.Fatalf("expected structuredContent to be omitted by default to avoid 2x token duplication, got %+v", callRes.Result.StructuredContent)
	}

	// tools/call returning ErrorResult -> isError: true
	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params":  map[string]any{"name": "fail_tool", "arguments": map[string]any{"mode": "result"}},
	})
	callRes = struct {
		Result ToolResult `json:"result"`
		Error  *RPCError  `json:"error"`
	}{}
	_ = json.Unmarshal(body, &callRes)
	if callRes.Error != nil || !callRes.Result.IsError || callRes.Result.Content[0].Text != "geometry invalid" {
		t.Fatalf("expected tool isError=true, got %s", body)
	}

	// tools/call returning Go error -> isError: true
	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "tools/call",
		"params":  map[string]any{"name": "fail_tool", "arguments": map[string]any{"mode": "goerr"}},
	})
	callRes = struct {
		Result ToolResult `json:"result"`
		Error  *RPCError  `json:"error"`
	}{}
	_ = json.Unmarshal(body, &callRes)
	if callRes.Error != nil || !callRes.Result.IsError || callRes.Result.Content[0].Text != "cad rebuild failed" {
		t.Fatalf("expected Go error -> isError=true, got %s", body)
	}

	// tools/call panic recovery -> -32603
	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "tools/call",
		"params":  map[string]any{"name": "fail_tool", "arguments": map[string]any{"mode": "panic"}},
	})
	var errRes struct {
		Error *RPCError `json:"error"`
	}
	_ = json.Unmarshal(body, &errRes)
	if errRes.Error == nil || errRes.Error.Code != ErrCodeInternal {
		t.Fatalf("expected -32603 on panic, got %s", body)
	}

	// tools/call invalid params -> -32602
	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      8,
		"method":  "tools/call",
		"params":  map[string]any{"name": "echo", "arguments": map[string]any{}},
	})
	errRes.Error = nil
	_ = json.Unmarshal(body, &errRes)
	if errRes.Error == nil || errRes.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 for missing msg, got %s", body)
	}

	// tools/call unknown tool -> -32602
	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      9,
		"method":  "tools/call",
		"params":  map[string]any{"name": "no_such_tool"},
	})
	errRes.Error = nil
	_ = json.Unmarshal(body, &errRes)
	if errRes.Error == nil || errRes.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 for unknown tool, got %s", body)
	}

	// resources/list & resources/read (static + template + missing)
	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "resources/list",
	})
	if !strings.Contains(string(body), `"opensolid://workspace"`) {
		t.Fatalf("resources/list missing workspace: %s", body)
	}

	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      11,
		"method":  "resources/read",
		"params":  map[string]any{"uri": "opensolid://workspace"},
	})
	var readRes struct {
		Result ReadResourceResult `json:"result"`
		Error  *RPCError          `json:"error"`
	}
	if err := json.Unmarshal(body, &readRes); err != nil {
		t.Fatalf("unmarshal resources/read: %v", err)
	}
	if readRes.Error != nil || len(readRes.Result.Contents) != 1 || !strings.Contains(readRes.Result.Contents[0].Text, `"activeDoc":"doc-1"`) {
		t.Fatalf("resources/read workspace failed: %s", body)
	}

	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      12,
		"method":  "resources/read",
		"params":  map[string]any{"uri": "opensolid://feature/feat-42"},
	})
	if !strings.Contains(string(body), `feat-42`) {
		t.Fatalf("resources/read template failed: %s", body)
	}

	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      13,
		"method":  "resources/read",
		"params":  map[string]any{"uri": "opensolid://missing"},
	})
	errRes.Error = nil
	_ = json.Unmarshal(body, &errRes)
	if errRes.Error == nil || errRes.Error.Code != ErrCodeResourceNotFound {
		t.Fatalf("expected -32002 for missing resource, got %s", body)
	}

	// prompts/list & prompts/get
	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      14,
		"method":  "prompts/list",
	})
	if !strings.Contains(string(body), `"model_part"`) {
		t.Fatalf("prompts/list missing model_part: %s", body)
	}

	_, body = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      15,
		"method":  "prompts/get",
		"params":  map[string]any{"name": "model_part", "arguments": map[string]string{"goal": "flange"}},
	})
	if !strings.Contains(string(body), "Build flange using build_part.") {
		t.Fatalf("prompts/get failed: %s", body)
	}

	// Standard JSON-RPC errors: -32700 parse error, -32600 invalid request, -32601 method not found
	resp, body = postRPC(t, baseURL, sid, "{not-json")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("parse error expected 400, got %d", resp.StatusCode)
	}
	errRes.Error = nil
	_ = json.Unmarshal(body, &errRes)
	if errRes.Error == nil || errRes.Error.Code != ErrCodeParse {
		t.Fatalf("expected -32700, got %s", body)
	}

	_, body = postRPC(t, baseURL, sid, map[string]any{"jsonrpc": "1.0", "id": 16, "method": "ping"})
	errRes.Error = nil
	_ = json.Unmarshal(body, &errRes)
	if errRes.Error == nil || errRes.Error.Code != ErrCodeInvalidRequest {
		t.Fatalf("expected -32600, got %s", body)
	}

	_, body = postRPC(t, baseURL, sid, map[string]any{"jsonrpc": "2.0", "id": 17, "method": "unknown/method"})
	errRes.Error = nil
	_ = json.Unmarshal(body, &errRes)
	if errRes.Error == nil || errRes.Error.Code != ErrCodeMethodNotFound {
		t.Fatalf("expected -32601, got %s", body)
	}
}

func TestSessionLifecycleAndDelete(t *testing.T) {
	srv := newTestServer(t)
	baseURL := startTestServer(t, srv)

	// Initialize creates a session.
	initResp, _ := postRPC(t, baseURL, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": ProtocolVersion20250618},
	})
	sid := initResp.Header.Get(headerSessionID)
	if sid == "" {
		t.Fatal("missing session id")
	}

	// Unknown session ID -> 404.
	resp, _ := postRPC(t, baseURL, "nonexistent-session", map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "ping",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown session expected 404, got %d", resp.StatusCode)
	}

	// DELETE without session ID -> 400.
	delReq, _ := http.NewRequest(http.MethodDelete, baseURL+"/mcp", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE failed: %v", err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("DELETE without session expected 400, got %d", delResp.StatusCode)
	}

	// DELETE with valid session ID -> 204.
	delReq, _ = http.NewRequest(http.MethodDelete, baseURL+"/mcp", nil)
	delReq.Header.Set(headerSessionID, sid)
	delResp, err = http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE failed: %v", err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE expected 204, got %d", delResp.StatusCode)
	}

	// Reusing deleted session ID -> 404.
	resp, _ = postRPC(t, baseURL, sid, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "ping",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted session expected 404, got %d", resp.StatusCode)
	}

	// RequireSession mode rejects missing session ID with 400.
	srv.SetRequireSession(true)
	resp, _ = postRPC(t, baseURL, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "ping",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing session with RequireSession expected 400, got %d", resp.StatusCode)
	}
}

func TestSecurityOriginHostAndLoopbackBind(t *testing.T) {
	srv := newTestServer(t)

	// Non-loopback listen addresses must be refused.
	for _, badAddr := range []string{"0.0.0.0:1206", "192.168.1.10:1206", "example.com:1206"} {
		if err := srv.Start(badAddr); err == nil {
			t.Fatalf("expected Start(%q) to fail for non-loopback address", badAddr)
		}
	}

	// ":0" should normalize to loopback 127.0.0.1:<port>.
	if err := srv.Start(":0"); err != nil {
		t.Fatalf("Start(:0) failed: %v", err)
	}
	defer srv.Close()
	host, _, err := net.SplitHostPort(srv.Addr())
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("expected :0 to bind 127.0.0.1, got %q", srv.Addr())
	}

	// Test Origin & Host validation via Handler().
	h := srv.Handler()
	originCases := []struct {
		origin string
		host   string
		want   int
	}{
		{"", "127.0.0.1:1206", http.StatusOK},
		{"http://localhost:5173", "127.0.0.1:1206", http.StatusOK},
		{"http://127.0.0.1:1206", "localhost:1206", http.StatusOK},
		{"https://[::1]:8443", "[::1]:1206", http.StatusOK},
		{"https://evil.com", "127.0.0.1:1206", http.StatusForbidden},
		{"http://localhost.evil.com", "127.0.0.1:1206", http.StatusForbidden},
		{"null", "127.0.0.1:1206", http.StatusForbidden},
		{"", "evil.com:1206", http.StatusForbidden},
	}

	for _, tc := range originCases {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1206/health", nil)
		req.Host = tc.host
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("origin=%q host=%q: status=%d want %d body=%s", tc.origin, tc.host, rec.Code, tc.want, rec.Body.String())
		}
		if tc.want == http.StatusOK && tc.origin != "" {
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.origin {
				t.Errorf("expected CORS Allow-Origin=%q, got %q", tc.origin, got)
			}
		}
	}
}

func TestHealthEndpoint(t *testing.T) {
	srv := newTestServer(t)
	baseURL := startTestServer(t, srv)

	resp, err := http.Get(baseURL + "/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if data["status"] != "ok" || data["name"] != "openSolid-test" || data["protocol"] != "mcp-streamable-http" || data["endpoint"] != "/mcp" {
		t.Fatalf("unexpected health payload: %+v", data)
	}
}

func TestConcurrentRequests(t *testing.T) {
	srv := newTestServer(t)
	baseURL := startTestServer(t, srv)

	initResp, _ := postRPC(t, baseURL, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      0,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": ProtocolVersion20250618},
	})
	sid := initResp.Header.Get(headerSessionID)

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			msg := fmt.Sprintf("worker-%d", idx)
			resp, body := postRPC(t, baseURL, sid, map[string]any{
				"jsonrpc": "2.0",
				"id":      idx + 1,
				"method":  "tools/call",
				"params": map[string]any{
					"name":      "echo",
					"arguments": map[string]any{"msg": msg},
				},
			})
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), msg) {
				errs <- fmt.Errorf("worker %d failed: status=%d body=%s", idx, resp.StatusCode, body)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestSSEDisconnectAndImmediatePortReleaseOnShutdown(t *testing.T) {
	srv := newTestServer(t)
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	boundAddr := srv.Addr()
	baseURL := "http://" + boundAddr

	// Starting a second server on the exact same port must fail synchronously.
	dup := NewServer(ServerInfo{Name: "dup", Version: "0.1"})
	if err := dup.Start(boundAddr); err == nil {
		_ = dup.Close()
		t.Fatalf("expected second server bind on %s to fail", boundAddr)
	}

	// Create session and attach an SSE stream.
	initResp, _ := postRPC(t, baseURL, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": ProtocolVersion20250618},
	})
	sid := initResp.Header.Get(headerSessionID)

	sseReq, _ := http.NewRequest(http.MethodGet, baseURL+"/mcp", nil)
	sseReq.Header.Set("Accept", "text/event-stream")
	sseReq.Header.Set(headerSessionID, sid)
	sseClient := &http.Client{}
	sseResp, err := sseClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /mcp SSE failed: %v", err)
	}
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status=%d", sseResp.StatusCode)
	}

	reader := bufio.NewReader(sseResp.Body)
	// Read initial ": connected\n\n" comment.
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, ": connected") {
		t.Fatalf("expected initial SSE comment, got %q err=%v", line, err)
	}
	_, _ = reader.ReadString('\n')

	// Broadcast resource updated notification and verify SSE receives it.
	srv.NotifyResourceUpdated("opensolid://document/active")
	var gotData string
	for range 4 {
		l, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE notification: %v", err)
		}
		if strings.HasPrefix(l, "data: ") {
			gotData = strings.TrimSpace(strings.TrimPrefix(l, "data: "))
			break
		}
	}
	if !strings.Contains(gotData, `"notifications/resources/updated"`) || !strings.Contains(gotData, `"opensolid://document/active"`) {
		t.Fatalf("unexpected SSE notification: %q", gotData)
	}

	// Start draining SSE in background to detect immediate EOF on Shutdown.
	sseClosed := make(chan struct{})
	go func() {
		defer close(sseClosed)
		_, _ = io.Copy(io.Discard, sseResp.Body)
		sseResp.Body.Close()
	}()

	// Shutdown MUST complete quickly (not block on SSE stream) and release TCP port immediately.
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Shutdown took too long with active SSE stream: %v", elapsed)
	}

	select {
	case <-sseClosed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("SSE client did not disconnect after Shutdown")
	}

	// Immediately verify the TCP port is free and can be bound right away with zero sleep.
	ln, err := net.Listen("tcp", boundAddr)
	if err != nil {
		t.Fatalf("port %s was not immediately released after Shutdown: %v", boundAddr, err)
	}
	_ = ln.Close()
}

func TestLegacySSEFallback(t *testing.T) {
	srv := newTestServer(t)
	baseURL := startTestServer(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/sse", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /sse failed: %v", err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	var endpoint string
	for range 4 {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read /sse endpoint: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			endpoint = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
			break
		}
	}
	if !strings.HasPrefix(endpoint, "/message?sessionId=") {
		t.Fatalf("unexpected legacy SSE endpoint: %q", endpoint)
	}

	// Post ping to /message endpoint.
	msgResp, err := http.Post(baseURL+endpoint, "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":99,"method":"ping"}`))
	if err != nil {
		t.Fatalf("POST /message failed: %v", err)
	}
	msgResp.Body.Close()
	if msgResp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /message status=%d want 202", msgResp.StatusCode)
	}

	// Read JSON-RPC response from SSE stream.
	var msgData string
	for range 6 {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read /sse message: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			msgData = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
			break
		}
	}
	if !strings.Contains(msgData, `"id":99`) || !strings.Contains(msgData, `"result":{}`) {
		t.Fatalf("unexpected legacy SSE response: %q", msgData)
	}
}

func TestBatchProtocolHeaderAndDeleteClosesSSE(t *testing.T) {
	srv := newTestServer(t)
	baseURL := startTestServer(t, srv)

	// Initialize session.
	initResp, _ := postRPC(t, baseURL, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": ProtocolVersion20250618},
	})
	sid := initResp.Header.Get(headerSessionID)

	// Unsupported MCP-Protocol-Version header -> 400.
	badReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"ping"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set(headerSessionID, sid)
	badReq.Header.Set(headerProtocolVersion, "1999-01-01")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("POST failed: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unsupported protocol header expected 400, got %d", badResp.StatusCode)
	}

	// JSON-RPC batch with 1 request + 1 notification -> array of 1 response.
	batchResp, batchBody := postRPC(t, baseURL, sid, []any{
		map[string]any{"jsonrpc": "2.0", "id": 10, "method": "ping"},
		map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"},
	})
	if batchResp.StatusCode != http.StatusOK {
		t.Fatalf("batch status=%d body=%s", batchResp.StatusCode, batchBody)
	}
	var batchOut []JSONRPCResponse
	if err := json.Unmarshal(batchBody, &batchOut); err != nil || len(batchOut) != 1 {
		t.Fatalf("expected 1 batch response, got err=%v body=%s", err, batchBody)
	}

	// Open SSE stream tied to session, then DELETE /mcp -> SSE closes immediately.
	sseReq, _ := http.NewRequest(http.MethodGet, baseURL+"/mcp", nil)
	sseReq.Header.Set("Accept", "text/event-stream")
	sseReq.Header.Set(headerSessionID, sid)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /mcp SSE failed: %v", err)
	}
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		_, _ = io.Copy(io.Discard, sseResp.Body)
		sseResp.Body.Close()
	}()

	delReq, _ := http.NewRequest(http.MethodDelete, baseURL+"/mcp", nil)
	delReq.Header.Set(headerSessionID, sid)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE failed: %v", err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE status=%d want 204", delResp.StatusCode)
	}

	select {
	case <-sseDone:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("SSE stream did not close on DELETE /mcp")
	}
}

func TestResourceTemplateDiscoveryAndRead(t *testing.T) {
	srv := newTestServer(t)
	srv.AddResourceTemplate(ResourceTemplate{URITemplate: "opensolid://schema/{kind}", Name: "schema"}, func(uri string) bool { return strings.HasPrefix(uri, "opensolid://schema/") }, func(_ context.Context, uri string) (*ResourceContent, error) {
		return JSONResourceContent(uri, map[string]string{"kind": strings.TrimPrefix(uri, "opensolid://schema/")})
	})
	base := startTestServer(t, srv)
	for method, want := range map[string]string{"resources/templates/list": "opensolid://schema/{kind}", "resources/read": "opensolid://schema/box"} {
		_, body := postRPC(t, base, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": map[string]string{"uri": "opensolid://schema/box"}})
		if !strings.Contains(string(body), want) || strings.Contains(string(body), `"error":`) {
			t.Fatalf("%s: %s", method, body)
		}
	}
}

func TestServeStdioLifecycle(t *testing.T) {
	s := newTestServer(t)
	s.SetProfileInstructions("Text", "Start here")
	ctx := WithToolProfile(context.Background(), " TEXT ")
	lines := []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":"early","method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":-2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":"hello","method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":"client","result":{"ok":true}}`,
		`{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"echo","arguments":{"msg":"草图\n&<>"}}}`,
		`{"jsonrpc":"2.0","id":18,"method":"not-a-method"}`,
		`{"jsonrpc":"2.0","id":19,"method":"resources/read","params":{"uri":"opensolid://workspace"}}`,
	}
	var out bytes.Buffer
	if err := s.ServeStdio(ctx, strings.NewReader(strings.Join(lines, "\r\n")), &out); err != nil {
		t.Fatal(err)
	}
	if n := s.sessions.count(); n != 0 {
		t.Fatalf("leaked %d stdio sessions", n)
	}
	want := []string{`"early"`, "-2", `"hello"`, "17", "18", "19"}
	replies := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(replies) != len(want) {
		t.Fatal(out.String())
	}
	for i, line := range replies {
		var msg struct {
			JSONRPC    string
			ID, Result json.RawMessage
			Error      *RPCError
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.JSONRPC != "2.0" || string(msg.ID) != want[i] {
			t.Fatal(i, line, err)
		}
		switch i {
		case 0, 4:
			if msg.Error == nil || msg.Error.Code != []int{ErrCodeInvalidRequest, ErrCodeMethodNotFound}[i/4] {
				t.Fatal(line)
			}
			continue
		case 2:
			var init InitializeResult
			if err := json.Unmarshal(msg.Result, &init); err != nil || init.Instructions != "Start here" || init.ProtocolVersion != "2025-06-18" || init.Capabilities.Tools.ListChanged || init.Capabilities.Resources.ListChanged || init.Capabilities.Prompts.ListChanged {
				t.Fatal(line, err)
			}
		case 3:
			if !strings.Contains(line, "草图") {
				t.Fatal(line)
			}
		case 5:
			if !strings.Contains(line, "doc-1") {
				t.Fatal(line)
			}
		}
		if msg.Error != nil || len(msg.Result) == 0 {
			t.Fatal(line)
		}
	}
}

func TestServeStdioRecoversMalformedMessages(t *testing.T) {
	s := newTestServer(t)
	const ping = `{"jsonrpc":"2.0","id":22,"method":"ping"}`
	s.maxBodyBytes = 1 << 16
	// An overlong message containing another valid request in its last
	// fragment must be discarded in full. The next line remains readable.
	input := strings.Join([]string{"", "\t", "{}", "[{}]", "{", "\xff", `{"jsonrpc":"2.0","id":null,"method":"ping"}`,
		strings.Repeat(" ", 1<<17) + ping, ping + strings.Repeat(" ", 1<<16-len(ping))}, "\n")
	var out bytes.Buffer
	if err := s.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	expected := []int{ErrCodeInvalidRequest, ErrCodeInvalidRequest, ErrCodeParse, ErrCodeParse, ErrCodeInvalidRequest, ErrCodeInvalidRequest, 0}
	replies := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(replies) != len(expected) {
		t.Fatal(out.String())
	}
	for i, code := range expected {
		var response JSONRPCResponse
		if err := json.Unmarshal([]byte(replies[i]), &response); err != nil {
			t.Fatal(err, replies[i])
		}
		if code == 0 {
			if response.Error != nil || string(response.ID) != "22" {
				t.Fatal(replies[i])
			}
		} else if response.Error == nil || response.Error.Code != code || string(response.ID) != "null" {
			t.Fatal(replies[i])
		}
	}
}

func TestServeStdioDisconnect(t *testing.T) {
	s := newTestServer(t)
	const init = `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	r, w := io.Pipe()
	_ = r.Close()
	defer w.Close()
	if err := s.ServeStdio(context.Background(), strings.NewReader(init), w); !errors.Is(err, io.ErrClosedPipe) || s.sessions.count() != 0 {
		t.Fatalf("write failure %v, sessions=%d", err, s.sessions.count())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.ServeStdio(ctx, strings.NewReader(init), io.Discard); !errors.Is(err, context.Canceled) || s.sessions.count() != 0 {
		t.Fatal(err)
	}
}
