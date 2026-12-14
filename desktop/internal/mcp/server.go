package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	headerSessionID       = "Mcp-Session-Id"
	headerProtocolVersion = "MCP-Protocol-Version"

	defaultMaxBodyBytes      int64 = 4 << 20 // 4 MiB
	defaultKeepAliveInterval       = 25 * time.Second
)

type registeredTool struct {
	tool    Tool
	handler ToolHandler
}

type registeredResource struct {
	resource Resource
	handler  ResourceHandler
}

type registeredResourceTemplate struct {
	template ResourceTemplate
	match    func(uri string) bool
	handler  ResourceHandler
}

type registeredPrompt struct {
	prompt  Prompt
	handler PromptHandler
}

type toolProfileCtxKey struct{}

// WithToolProfile attaches a URL/session tool profile name to ctx.
func WithToolProfile(ctx context.Context, profile string) context.Context {
	p := strings.ToLower(strings.TrimSpace(profile))
	if p == "" {
		return ctx
	}
	return context.WithValue(ctx, toolProfileCtxKey{}, p)
}

// ToolProfileFromContext returns the active tool profile from ctx, or "".
func ToolProfileFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(toolProfileCtxKey{}).(string)
	return v
}

// ToolListFilter customizes the tools returned by tools/list for a request context
// (e.g., pruning tools or enriching schemas for ?profile=part).
type ToolListFilter func(ctx context.Context, tools []Tool) []Tool

// Server implements a standard MCP Streamable HTTP + JSON-RPC 2.0 server
// (with legacy SSE /sse + /message fallback) bound strictly to loopback.
type Server struct {
	info                ServerInfo
	maxBodyBytes        int64
	keepAliveInterval   time.Duration
	requireSession      bool
	logger              func(format string, args ...any)
	toolListFilter      ToolListFilter
	profileInstructions map[string]string

	regMu             sync.RWMutex
	toolOrder         []string
	tools             map[string]registeredTool
	resourceOrder     []string
	resources         map[string]registeredResource
	resourceTemplates []registeredResourceTemplate
	promptOrder       []string
	prompts           map[string]registeredPrompt

	sessions *sessionManager

	srvMu        sync.Mutex
	listener     net.Listener
	httpServer   *http.Server
	boundAddr    string
	shutdownCh   chan struct{}
	serveDone    chan struct{}
	started      bool
	connMu       sync.Mutex
	shuttingDown bool
	newConns     map[net.Conn]struct{}
}

// NewServer creates a new MCP server with the given server identity.
func NewServer(info ServerInfo) *Server {
	if strings.TrimSpace(info.Name) == "" {
		info.Name = "openSolid"
	}
	if strings.TrimSpace(info.Version) == "" {
		info.Version = "0.1.0"
	}

	return &Server{
		info:              info,
		maxBodyBytes:      defaultMaxBodyBytes,
		keepAliveInterval: defaultKeepAliveInterval,
		tools:             make(map[string]registeredTool),
		resources:         make(map[string]registeredResource),
		prompts:           make(map[string]registeredPrompt),
		sessions:          newSessionManager(),
		shutdownCh:        make(chan struct{}),
	}
}

// SetLogger sets an optional printf-style logger for server diagnostics.
func (s *Server) SetLogger(fn func(format string, args ...any)) {
	s.srvMu.Lock()
	s.logger = fn
	s.srvMu.Unlock()
}

// SetInstructions sets optional server instructions returned in initialize.
func (s *Server) SetInstructions(instructions string) {
	s.srvMu.Lock()
	s.info.Instructions = instructions
	s.srvMu.Unlock()
}

// SetProfileInstructions narrows the initialize guidance for clients with
// a reduced tool catalog. The default instructions are untouched.
func (s *Server) SetProfileInstructions(profile, instructions string) {
	s.srvMu.Lock()
	defer s.srvMu.Unlock()
	if s.profileInstructions == nil {
		s.profileInstructions = make(map[string]string)
	}
	s.profileInstructions[strings.ToLower(strings.TrimSpace(profile))] = instructions
}

// SetToolListFilter configures an optional request-scoped filter/transformer for tools/list.
func (s *Server) SetToolListFilter(fn ToolListFilter) {
	s.regMu.Lock()
	s.toolListFilter = fn
	s.regMu.Unlock()
}

// SetRequireSession configures whether non-initialize requests without a
// Mcp-Session-Id header are rejected with 400 Bad Request.
// Regardless of this setting, any non-empty Mcp-Session-Id is strictly validated
// (unknown or closed sessions always receive 404 Not Found).
func (s *Server) SetRequireSession(require bool) {
	s.srvMu.Lock()
	s.requireSession = require
	s.srvMu.Unlock()
}

// AddTool registers or replaces an MCP tool.
func (s *Server) AddTool(t Tool, h ToolHandler) {
	if t.InputSchema == nil {
		t.InputSchema = map[string]any{"type": "object"}
	}
	s.regMu.Lock()
	if _, exists := s.tools[t.Name]; !exists {
		s.toolOrder = append(s.toolOrder, t.Name)
	}
	s.tools[t.Name] = registeredTool{tool: t, handler: h}
	s.regMu.Unlock()
}

// RemoveTool unregisters a tool by name.
func (s *Server) RemoveTool(name string) bool {
	s.regMu.Lock()
	defer s.regMu.Unlock()
	if _, exists := s.tools[name]; !exists {
		return false
	}
	delete(s.tools, name)
	for i, n := range s.toolOrder {
		if n == name {
			s.toolOrder = append(s.toolOrder[:i], s.toolOrder[i+1:]...)
			break
		}
	}
	return true
}

// AddResource registers or replaces a static-URI MCP resource.
func (s *Server) AddResource(r Resource, h ResourceHandler) {
	s.regMu.Lock()
	if _, exists := s.resources[r.URI]; !exists {
		s.resourceOrder = append(s.resourceOrder, r.URI)
	}
	s.resources[r.URI] = registeredResource{resource: r, handler: h}
	s.regMu.Unlock()
}

// AddResourceTemplate registers a dynamic URI-template resource matcher.
func (s *Server) AddResourceTemplate(tmpl ResourceTemplate, match func(uri string) bool, h ResourceHandler) {
	s.regMu.Lock()
	s.resourceTemplates = append(s.resourceTemplates, registeredResourceTemplate{
		template: tmpl,
		match:    match,
		handler:  h,
	})
	s.regMu.Unlock()
}

// AddPrompt registers or replaces an MCP prompt.
func (s *Server) AddPrompt(p Prompt, h PromptHandler) {
	s.regMu.Lock()
	if _, exists := s.prompts[p.Name]; !exists {
		s.promptOrder = append(s.promptOrder, p.Name)
	}
	s.prompts[p.Name] = registeredPrompt{prompt: p, handler: h}
	s.regMu.Unlock()
}

// NotifyToolsChanged broadcasts notifications/tools/list_changed to active SSE streams.
func (s *Server) NotifyToolsChanged() {
	s.broadcastNotification("notifications/tools/list_changed", nil)
}

// NotifyResourcesChanged broadcasts notifications/resources/list_changed to active SSE streams.
func (s *Server) NotifyResourcesChanged() {
	s.broadcastNotification("notifications/resources/list_changed", nil)
}

// NotifyResourceUpdated broadcasts notifications/resources/updated for uri to active SSE streams.
func (s *Server) NotifyResourceUpdated(uri string) {
	s.broadcastNotification("notifications/resources/updated", map[string]string{"uri": uri})
}

func (s *Server) broadcastNotification(method string, params any) {
	payload, err := CompactJSON(JSONRPCNotification{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return
	}
	s.sessions.broadcast(sseEvent{Event: "message", Data: payload})
}

// Start synchronously binds the loopback TCP listener and starts serving HTTP requests.
// Empty addr defaults to DefaultAddr ("127.0.0.1:1206").
// Passing ":0" or "127.0.0.1:0" binds an ephemeral loopback port discoverable via Addr().
// Returns an error immediately if addr is non-loopback or the port is already in use.
func (s *Server) Start(addr string) error {
	normalized, err := NormalizeLoopbackAddr(addr)
	if err != nil {
		return err
	}

	s.srvMu.Lock()
	defer s.srvMu.Unlock()
	if s.started {
		return errors.New("mcp server already started")
	}

	ln, err := net.Listen("tcp", normalized)
	if err != nil {
		return fmt.Errorf("mcp listen %s: %w", normalized, err)
	}

	shutdownCh := make(chan struct{})
	serveDone := make(chan struct{})

	s.connMu.Lock()
	s.shuttingDown = false
	s.newConns = make(map[net.Conn]struct{})
	s.connMu.Unlock()

	httpSrv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ConnState: func(c net.Conn, st http.ConnState) {
			s.connMu.Lock()
			switch st {
			case http.StateNew:
				if s.shuttingDown {
					s.connMu.Unlock()
					_ = c.Close()
					return
				}
				s.newConns[c] = struct{}{}
			default:
				delete(s.newConns, c)
			}
			s.connMu.Unlock()
		},
	}

	s.listener = ln
	s.httpServer = httpSrv
	s.boundAddr = ln.Addr().String()
	s.shutdownCh = shutdownCh
	s.serveDone = serveDone
	s.started = true

	go func() {
		defer close(serveDone)
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logf("mcp http serve error: %v", err)
		}
	}()

	return nil
}

// Addr returns the actual bound TCP address (e.g. "127.0.0.1:1206"), or "" if not running.
func (s *Server) Addr() string {
	s.srvMu.Lock()
	defer s.srvMu.Unlock()
	return s.boundAddr
}

// Shutdown immediately closes all active SSE streams, closes the TCP listener,
// and waits for active HTTP requests to finish until ctx expires.
func (s *Server) Shutdown(ctx context.Context) error {
	s.srvMu.Lock()
	if !s.started {
		s.srvMu.Unlock()
		return nil
	}
	httpSrv := s.httpServer
	ln := s.listener
	shutdownCh := s.shutdownCh
	serveDone := s.serveDone

	s.started = false
	s.httpServer = nil
	s.listener = nil
	s.boundAddr = ""
	s.srvMu.Unlock()

	// 1. Immediately unblock all open SSE streams and preconnected zero-request sockets
	// so Shutdown waits only for genuinely active in-flight requests.
	select {
	case <-shutdownCh:
	default:
		close(shutdownCh)
	}
	s.sessions.closeAll()

	s.connMu.Lock()
	s.shuttingDown = true
	staleNew := make([]net.Conn, 0, len(s.newConns))
	for c := range s.newConns {
		staleNew = append(staleNew, c)
	}
	s.newConns = nil
	s.connMu.Unlock()
	for _, c := range staleNew {
		_ = c.Close()
	}

	// 2. Gracefully shut down HTTP server (closes TCP listener synchronously first).
	var shutdownErr error
	if httpSrv != nil {
		httpSrv.SetKeepAlivesEnabled(false)
		shutdownErr = httpSrv.Shutdown(ctx)
		if shutdownErr != nil {
			_ = httpSrv.Close()
		}
	}
	if ln != nil {
		_ = ln.Close()
	}

	// 3. Wait for Serve goroutine exit so port release is guaranteed on return.
	if serveDone != nil {
		select {
		case <-serveDone:
		case <-ctx.Done():
			if httpSrv != nil {
				_ = httpSrv.Close()
			}
			<-serveDone
		}
	}

	return shutdownErr
}

// Close shuts down the server with a short bounded timeout.
func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return s.Shutdown(ctx)
}

// Handler returns the HTTP handler for /mcp, /health, /sse, and /message.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleMCP)
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/sse", s.handleLegacySSE)
	mux.HandleFunc("/message", s.handleLegacyMessage)
	return mux
}

func (s *Server) getShutdownCh() <-chan struct{} {
	s.srvMu.Lock()
	ch := s.shutdownCh
	s.srvMu.Unlock()
	return ch
}

func (s *Server) isSessionRequired() bool {
	s.srvMu.Lock()
	req := s.requireSession
	s.srvMu.Unlock()
	return req
}

func (s *Server) logf(format string, args ...any) {
	s.srvMu.Lock()
	fn := s.logger
	s.srvMu.Unlock()
	if fn != nil {
		fn(format, args...)
	}
}

// --- HTTP Endpoints ---

func (s *Server) checkSecurity(w http.ResponseWriter, r *http.Request) bool {
	if !ValidateHost(r.Host) {
		writeCompactJSON(w, http.StatusForbidden, map[string]string{
			"error": "forbidden host",
		})
		return false
	}
	origin := r.Header.Get("Origin")
	if !ValidateOrigin(origin) {
		writeCompactJSON(w, http.StatusForbidden, map[string]string{
			"error": "forbidden origin",
		})
		return false
	}
	applyLoopbackCORS(w, origin)
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !s.checkSecurity(w, r) {
		return
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	s.regMu.RLock()
	toolCount := len(s.tools)
	resCount := len(s.resources) + len(s.resourceTemplates)
	promptCount := len(s.prompts)
	s.regMu.RUnlock()

	payload := map[string]any{
		"status":           "ok",
		"name":             s.info.Name,
		"version":          s.info.Version,
		"protocol":         "mcp-streamable-http",
		"endpoint":         "/mcp",
		"protocolVersions": SupportedProtocolVersions,
		"tools":            toolCount,
		"resources":        resCount,
		"prompts":          promptCount,
		"sessions":         s.sessions.count(),
	}
	if addr := s.Addr(); addr != "" {
		payload["addr"] = addr
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		return
	}
	writeCompactJSON(w, http.StatusOK, payload)
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if !s.checkSecurity(w, r) {
		return
	}
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("Allow", "POST, GET, DELETE, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPost:
		s.handleMCPPost(w, r)
	case http.MethodGet:
		s.handleMCPGetSSE(w, r)
	case http.MethodDelete:
		s.handleMCPDelete(w, r)
	default:
		w.Header().Set("Allow", "POST, GET, DELETE, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleMCPPost(w http.ResponseWriter, r *http.Request) {
	if ct := strings.TrimSpace(r.Header.Get("Content-Type")); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || mediaType != "application/json" {
			writeCompactJSON(w, http.StatusUnsupportedMediaType, map[string]string{
				"error": "Content-Type must be application/json",
			})
			return
		}
	}

	if pv := strings.TrimSpace(r.Header.Get(headerProtocolVersion)); pv != "" {
		if !IsSupportedProtocolVersion(pv) {
			writeCompactJSON(w, http.StatusBadRequest, map[string]string{
				"error": fmt.Sprintf("unsupported %s: %s", headerProtocolVersion, pv),
			})
			return
		}
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, s.maxBodyBytes+1))
	if err != nil {
		writeCompactJSON(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   NewRPCError(ErrCodeParse, "failed to read request body"),
		})
		return
	}
	if int64(len(body)) > s.maxBodyBytes {
		writeCompactJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
			"error": "request body too large",
		})
		return
	}

	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		writeCompactJSON(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   NewRPCError(ErrCodeParse, "empty request body"),
		})
		return
	}

	// Support both single JSON-RPC object and JSON-RPC batch arrays.
	if trimmed[0] == '[' {
		s.handleMCPPostBatch(w, r, trimmed)
		return
	}

	var req JSONRPCRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		writeCompactJSON(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   NewRPCError(ErrCodeParse, fmt.Sprintf("parse error: %v", err)),
		})
		return
	}

	sessionID := strings.TrimSpace(r.Header.Get(headerSessionID))
	var sess *session
	if req.Method != "initialize" {
		if sessionID != "" {
			var ok bool
			sess, ok = s.sessions.get(sessionID)
			if !ok {
				writeCompactJSON(w, http.StatusNotFound, map[string]string{
					"error": "session not found",
				})
				return
			}
		} else if s.isSessionRequired() {
			writeCompactJSON(w, http.StatusBadRequest, map[string]string{
				"error": "missing Mcp-Session-Id header",
			})
			return
		}
	}

	profile := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("profile")))
	if profile == "" && sess != nil {
		profile = sess.getProfile()
	} else if profile != "" && sess != nil {
		sess.setProfile(profile)
	}
	reqCtx := WithToolProfile(r.Context(), profile)

	resp, newSess := s.dispatchRequest(reqCtx, &req, sess)
	if newSess != nil {
		if profile != "" {
			newSess.setProfile(profile)
		}
		w.Header().Set(headerSessionID, newSess.id)
		w.Header().Set(headerProtocolVersion, newSess.getProtocolVersion())
	} else if sess != nil {
		w.Header().Set(headerSessionID, sess.id)
		w.Header().Set(headerProtocolVersion, sess.getProtocolVersion())
	}

	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeCompactJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMCPPostBatch(w http.ResponseWriter, r *http.Request, body []byte) {
	var rawItems []json.RawMessage
	if err := json.Unmarshal(body, &rawItems); err != nil {
		writeCompactJSON(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   NewRPCError(ErrCodeParse, fmt.Sprintf("parse error: %v", err)),
		})
		return
	}
	if len(rawItems) == 0 {
		writeCompactJSON(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   NewRPCError(ErrCodeInvalidRequest, "empty batch"),
		})
		return
	}

	sessionID := strings.TrimSpace(r.Header.Get(headerSessionID))
	var sess *session
	if sessionID != "" {
		var ok bool
		sess, ok = s.sessions.get(sessionID)
		if !ok {
			writeCompactJSON(w, http.StatusNotFound, map[string]string{
				"error": "session not found",
			})
			return
		}
	}

	profile := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("profile")))
	if profile == "" && sess != nil {
		profile = sess.getProfile()
	} else if profile != "" && sess != nil {
		sess.setProfile(profile)
	}
	reqCtx := WithToolProfile(r.Context(), profile)

	responses := make([]*JSONRPCResponse, 0, len(rawItems))
	var createdSess *session
	reqSession := s.isSessionRequired()
	for _, raw := range rawItems {
		var req JSONRPCRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			responses = append(responses, &JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   NewRPCError(ErrCodeInvalidRequest, "invalid request in batch"),
			})
			continue
		}
		if req.Method != "initialize" && sess == nil && createdSess == nil && reqSession {
			writeCompactJSON(w, http.StatusBadRequest, map[string]string{
				"error": "missing Mcp-Session-Id header",
			})
			return
		}
		activeSess := sess
		if activeSess == nil {
			activeSess = createdSess
		}
		resp, newSess := s.dispatchRequest(reqCtx, &req, activeSess)
		if newSess != nil {
			if profile != "" {
				newSess.setProfile(profile)
			}
			createdSess = newSess
		}
		if resp != nil {
			responses = append(responses, resp)
		}
	}

	if createdSess != nil {
		w.Header().Set(headerSessionID, createdSess.id)
		w.Header().Set(headerProtocolVersion, createdSess.getProtocolVersion())
	} else if sess != nil {
		w.Header().Set(headerSessionID, sess.id)
		w.Header().Set(headerProtocolVersion, sess.getProtocolVersion())
	}

	if len(responses) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeCompactJSON(w, http.StatusOK, responses)
}

func (s *Server) handleMCPGetSSE(w http.ResponseWriter, r *http.Request) {
	accept := r.Header.Get("Accept")
	if accept != "" && !strings.Contains(accept, "text/event-stream") && !strings.Contains(accept, "*/*") {
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	sessionID := strings.TrimSpace(r.Header.Get(headerSessionID))
	var sess *session
	if sessionID != "" {
		sess, ok = s.sessions.get(sessionID)
		if !ok {
			writeCompactJSON(w, http.StatusNotFound, map[string]string{
				"error": "session not found",
			})
			return
		}
	} else if s.isSessionRequired() {
		writeCompactJSON(w, http.StatusBadRequest, map[string]string{
			"error": "missing Mcp-Session-Id header",
		})
		return
	}

	var st *sseStream
	if sess != nil {
		st, ok = sess.addStream(s.sessions.nextStreamID())
		if !ok {
			writeCompactJSON(w, http.StatusNotFound, map[string]string{
				"error": "session closed",
			})
			return
		}
		defer sess.removeStream(st.id)
		w.Header().Set(headerSessionID, sess.id)
	} else {
		st = s.sessions.addOrphanStream()
		defer s.sessions.removeOrphanStream(st.id)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()

	s.pumpSSE(r.Context(), w, flusher, st, sess)
}

func (s *Server) handleMCPDelete(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.Header.Get(headerSessionID))
	if sessionID == "" {
		writeCompactJSON(w, http.StatusBadRequest, map[string]string{
			"error": "missing Mcp-Session-Id header",
		})
		return
	}
	if !s.sessions.delete(sessionID) {
		writeCompactJSON(w, http.StatusNotFound, map[string]string{
			"error": "session not found",
		})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Legacy 2024-11-05 SSE Fallback (/sse + /message) ---

func (s *Server) handleLegacySSE(w http.ResponseWriter, r *http.Request) {
	if !s.checkSecurity(w, r) {
		return
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", "GET, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	sess, err := s.sessions.create(ProtocolVersion20241105)
	if err != nil {
		http.Error(w, "failed to create session", http.StatusInternalServerError)
		return
	}
	if p := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("profile"))); p != "" {
		sess.setProfile(p)
	}
	defer s.sessions.delete(sess.id)

	st, ok := sess.addStream(s.sessions.nextStreamID())
	if !ok {
		return
	}
	defer sess.removeStream(st.id)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /message?sessionId=%s\n\n", sess.id)
	flusher.Flush()

	s.pumpSSE(r.Context(), w, flusher, st, sess)
}

func (s *Server) handleLegacyMessage(w http.ResponseWriter, r *http.Request) {
	if !s.checkSecurity(w, r) {
		return
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", "POST, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(r.Header.Get(headerSessionID))
	}
	if sessionID == "" {
		writeCompactJSON(w, http.StatusBadRequest, map[string]string{
			"error": "missing sessionId",
		})
		return
	}
	sess, ok := s.sessions.get(sessionID)
	if !ok {
		writeCompactJSON(w, http.StatusNotFound, map[string]string{
			"error": "session not found",
		})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, s.maxBodyBytes+1))
	if err != nil || int64(len(body)) > s.maxBodyBytes {
		writeCompactJSON(w, http.StatusBadRequest, map[string]string{
			"error": "invalid body",
		})
		return
	}

	var req JSONRPCRequest
	if err := json.Unmarshal(bytes.TrimSpace(body), &req); err != nil {
		errBytes, _ := CompactJSON(JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   NewRPCError(ErrCodeParse, fmt.Sprintf("parse error: %v", err)),
		})
		sess.send(sseEvent{Event: "message", Data: errBytes})
		w.WriteHeader(http.StatusAccepted)
		return
	}

	profile := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("profile")))
	if profile == "" {
		profile = sess.getProfile()
	} else {
		sess.setProfile(profile)
	}
	resp, _ := s.dispatchRequest(WithToolProfile(r.Context(), profile), &req, sess)
	if resp != nil {
		if b, err := CompactJSON(resp); err == nil {
			sess.send(sseEvent{Event: "message", Data: b})
		}
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) pumpSSE(ctx context.Context, w http.ResponseWriter, flusher http.Flusher, st *sseStream, sess *session) {
	shutdownCh := s.getShutdownCh()
	var sessDone <-chan struct{}
	if sess != nil {
		sessDone = sess.done
	}

	ticker := time.NewTicker(s.keepAliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-shutdownCh:
			return
		case <-sessDone:
			return
		case <-st.done:
			return
		case ev := <-st.events:
			if ev.Event != "" {
				if _, err := fmt.Fprintf(w, "event: %s\n", ev.Event); err != nil {
					return
				}
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", ev.Data); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// --- JSON-RPC 2.0 Dispatcher ---

func (s *Server) dispatchRequest(ctx context.Context, req *JSONRPCRequest, sess *session) (*JSONRPCResponse, *session) {
	// Client responses (no method) are accepted silently with 202.
	if req.Method == "" && req.JSONRPC == "2.0" && !req.IsNotification() {
		return nil, nil
	}

	if req.JSONRPC != "2.0" || req.Method == "" {
		if req.IsNotification() {
			return nil, nil
		}
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Error:   NewRPCError(ErrCodeInvalidRequest, "invalid JSON-RPC 2.0 request"),
		}, nil
	}

	// Handle notifications (no response returned).
	if req.IsNotification() {
		switch req.Method {
		case "notifications/initialized":
			if sess != nil {
				sess.markInitialized()
			}
		case "notifications/cancelled":
			// Accepted cleanly.
		}
		return nil, nil
	}

	id := normalizeID(req.ID)
	switch req.Method {
	case "initialize":
		res, newSess, rpcErr := s.handleInitialize(req.Params, sess)
		if rpcErr != nil {
			return errorResponse(id, rpcErr), nil
		}
		s.srvMu.Lock()
		if specific := s.profileInstructions[ToolProfileFromContext(ctx)]; specific != "" {
			res.Instructions = specific
		}
		s.srvMu.Unlock()
		return resultResponse(id, res), newSess

	case "ping":
		return resultResponse(id, map[string]any{}), nil

	case "tools/list":
		return resultResponse(id, s.handleListTools(ctx)), nil

	case "tools/call":
		res, rpcErr := s.handleCallTool(ctx, req.Params)
		if rpcErr != nil {
			return errorResponse(id, rpcErr), nil
		}
		return resultResponse(id, res), nil

	case "resources/list":
		return resultResponse(id, s.handleListResources()), nil

	case "resources/templates/list":
		return resultResponse(id, s.handleListResourceTemplates()), nil

	case "resources/read":
		res, rpcErr := s.handleReadResource(ctx, req.Params)
		if rpcErr != nil {
			return errorResponse(id, rpcErr), nil
		}
		return resultResponse(id, res), nil

	case "prompts/list":
		return resultResponse(id, s.handleListPrompts()), nil

	case "prompts/get":
		res, rpcErr := s.handleGetPrompt(ctx, req.Params)
		if rpcErr != nil {
			return errorResponse(id, rpcErr), nil
		}
		return resultResponse(id, res), nil

	default:
		return errorResponse(id, NewRPCError(ErrCodeMethodNotFound, fmt.Sprintf("method not found: %s", req.Method))), nil
	}
}

func (s *Server) handleInitialize(rawParams json.RawMessage, existingSess *session) (*InitializeResult, *session, *RPCError) {
	var params InitializeParams
	if len(bytes.TrimSpace(rawParams)) > 0 {
		if err := json.Unmarshal(rawParams, &params); err != nil {
			return nil, nil, InvalidParamsError("invalid initialize params: %v", err)
		}
	}

	negotiated := NegotiateProtocolVersion(params.ProtocolVersion)

	var newSess *session
	if existingSess != nil {
		existingSess.setProtocolVersion(negotiated)
	} else {
		var err error
		newSess, err = s.sessions.create(negotiated)
		if err != nil {
			return nil, nil, NewRPCError(ErrCodeInternal, "failed to allocate session")
		}
	}

	s.regMu.RLock()
	hasResources := len(s.resources) > 0 || len(s.resourceTemplates) > 0
	hasPrompts := len(s.prompts) > 0
	s.regMu.RUnlock()

	s.srvMu.Lock()
	info := s.info
	s.srvMu.Unlock()

	caps := ServerCapabilities{
		Tools: &ToolsCapability{ListChanged: true},
	}
	if hasResources {
		caps.Resources = &ResourcesCapability{ListChanged: true}
	}
	if hasPrompts {
		caps.Prompts = &PromptsCapability{ListChanged: true}
	}

	res := &InitializeResult{
		ProtocolVersion: negotiated,
		Capabilities:    caps,
		ServerInfo: Implementation{
			Name:    info.Name,
			Version: info.Version,
		},
		Instructions: info.Instructions,
	}
	return res, newSess, nil
}

func (s *Server) handleListTools(ctx context.Context) ListToolsResult {
	s.regMu.RLock()
	out := make([]Tool, 0, len(s.toolOrder))
	for _, name := range s.toolOrder {
		if rt, ok := s.tools[name]; ok {
			out = append(out, rt.tool)
		}
	}
	filter := s.toolListFilter
	s.regMu.RUnlock()
	if filter != nil {
		out = filter(ctx, out)
	}
	return ListToolsResult{Tools: out}
}

func (s *Server) handleCallTool(ctx context.Context, rawParams json.RawMessage) (res *ToolResult, rpcErr *RPCError) {
	var params CallToolParams
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, InvalidParamsError("invalid tools/call params: %v", err)
	}
	if strings.TrimSpace(params.Name) == "" {
		return nil, InvalidParamsError("tool name is required")
	}

	s.regMu.RLock()
	rt, ok := s.tools[params.Name]
	s.regMu.RUnlock()
	if !ok {
		return nil, InvalidParamsError("unknown tool: %s", params.Name)
	}

	args := params.Arguments
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage("{}")
	}

	defer func() {
		if r := recover(); r != nil {
			s.logf("mcp tool %q panic: %v", params.Name, r)
			res = nil
			rpcErr = NewRPCError(ErrCodeInternal, fmt.Sprintf("internal error in tool %s", params.Name))
		}
	}()

	result, err := rt.handler(ctx, args)
	if err != nil {
		if re, ok := AsRPCError(err); ok {
			return nil, re
		}
		return ErrorResult(err.Error()), nil
	}
	if result == nil {
		return TextResult("ok"), nil
	}
	if result.Content == nil {
		result.Content = []ContentBlock{}
	}
	return result, nil
}

func (s *Server) handleListResources() ListResourcesResult {
	s.regMu.RLock()
	defer s.regMu.RUnlock()
	out := make([]Resource, 0, len(s.resourceOrder))
	for _, uri := range s.resourceOrder {
		if rr, ok := s.resources[uri]; ok {
			out = append(out, rr.resource)
		}
	}
	return ListResourcesResult{Resources: out}
}

func (s *Server) handleListResourceTemplates() ListResourceTemplatesResult {
	s.regMu.RLock()
	defer s.regMu.RUnlock()
	out := make([]ResourceTemplate, 0, len(s.resourceTemplates))
	for _, tmpl := range s.resourceTemplates {
		out = append(out, tmpl.template)
	}
	return ListResourceTemplatesResult{ResourceTemplates: out}
}

func (s *Server) handleReadResource(ctx context.Context, rawParams json.RawMessage) (res *ReadResourceResult, rpcErr *RPCError) {
	var params ReadResourceParams
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, InvalidParamsError("invalid resources/read params: %v", err)
	}
	if strings.TrimSpace(params.URI) == "" {
		return nil, InvalidParamsError("resource uri is required")
	}

	s.regMu.RLock()
	var handler ResourceHandler
	if rr, ok := s.resources[params.URI]; ok {
		handler = rr.handler
	} else {
		for _, tmpl := range s.resourceTemplates {
			if tmpl.match != nil && tmpl.match(params.URI) {
				handler = tmpl.handler
				break
			}
		}
	}
	s.regMu.RUnlock()

	if handler == nil {
		return nil, NewRPCError(ErrCodeResourceNotFound, fmt.Sprintf("resource not found: %s", params.URI))
	}

	defer func() {
		if r := recover(); r != nil {
			s.logf("mcp resource %q panic: %v", params.URI, r)
			res = nil
			rpcErr = NewRPCError(ErrCodeInternal, fmt.Sprintf("internal error reading resource %s", params.URI))
		}
	}()

	content, err := handler(ctx, params.URI)
	if err != nil {
		if re, ok := AsRPCError(err); ok {
			return nil, re
		}
		return nil, NewRPCError(ErrCodeInternal, err.Error())
	}
	contents := []ResourceContent{}
	if content != nil {
		if content.URI == "" {
			content.URI = params.URI
		}
		contents = append(contents, *content)
	}
	return &ReadResourceResult{Contents: contents}, nil
}

func (s *Server) handleListPrompts() ListPromptsResult {
	s.regMu.RLock()
	defer s.regMu.RUnlock()
	out := make([]Prompt, 0, len(s.promptOrder))
	for _, name := range s.promptOrder {
		if rp, ok := s.prompts[name]; ok {
			out = append(out, rp.prompt)
		}
	}
	return ListPromptsResult{Prompts: out}
}

func (s *Server) handleGetPrompt(ctx context.Context, rawParams json.RawMessage) (res *PromptResult, rpcErr *RPCError) {
	var params GetPromptParams
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, InvalidParamsError("invalid prompts/get params: %v", err)
	}
	if strings.TrimSpace(params.Name) == "" {
		return nil, InvalidParamsError("prompt name is required")
	}

	s.regMu.RLock()
	rp, ok := s.prompts[params.Name]
	s.regMu.RUnlock()
	if !ok {
		return nil, InvalidParamsError("unknown prompt: %s", params.Name)
	}

	defer func() {
		if r := recover(); r != nil {
			s.logf("mcp prompt %q panic: %v", params.Name, r)
			res = nil
			rpcErr = NewRPCError(ErrCodeInternal, fmt.Sprintf("internal error in prompt %s", params.Name))
		}
	}()

	result, err := rp.handler(ctx, params.Arguments)
	if err != nil {
		if re, ok := AsRPCError(err); ok {
			return nil, re
		}
		return nil, NewRPCError(ErrCodeInternal, err.Error())
	}
	if result == nil {
		return &PromptResult{Messages: []PromptMessage{}}, nil
	}
	if result.Messages == nil {
		result.Messages = []PromptMessage{}
	}
	return result, nil
}

// --- Helpers ---

func normalizeID(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage("null")
	}
	return trimmed
}

func resultResponse(id json.RawMessage, result any) *JSONRPCResponse {
	return &JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}
}

func errorResponse(id json.RawMessage, err *RPCError) *JSONRPCResponse {
	return &JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   err,
	}
}

func writeCompactJSON(w http.ResponseWriter, status int, v any) {
	b, err := CompactJSON(v)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"internal serialization error"}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
