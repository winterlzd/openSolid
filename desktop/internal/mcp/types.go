package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// DefaultAddr is the default loopback address for the openSolid MCP server.
const DefaultAddr = "127.0.0.1:1206"

// Supported MCP protocol versions, ordered newest to oldest.
const (
	ProtocolVersion20250618 = "2025-06-18"
	ProtocolVersion20250326 = "2025-03-26"
	ProtocolVersion20241105 = "2024-11-05"
	LatestProtocolVersion   = ProtocolVersion20250618
)

// SupportedProtocolVersions lists all MCP protocol versions supported by this server.
var SupportedProtocolVersions = []string{
	ProtocolVersion20250618,
	ProtocolVersion20250326,
	ProtocolVersion20241105,
}

// IsSupportedProtocolVersion reports whether v is a supported MCP protocol version.
func IsSupportedProtocolVersion(v string) bool {
	for _, s := range SupportedProtocolVersions {
		if s == v {
			return true
		}
	}
	return false
}

// NegotiateProtocolVersion returns the client's requested version if supported,
// otherwise the server's latest supported version per the MCP specification.
func NegotiateProtocolVersion(requested string) string {
	if IsSupportedProtocolVersion(requested) {
		return requested
	}
	return LatestProtocolVersion
}

// Standard JSON-RPC 2.0 and MCP error codes.
const (
	ErrCodeParse            = -32700
	ErrCodeInvalidRequest   = -32600
	ErrCodeMethodNotFound   = -32601
	ErrCodeInvalidParams    = -32602
	ErrCodeInternal         = -32603
	ErrCodeResourceNotFound = -32002
)

// RPCError represents a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("jsonrpc error %d: %s", e.Code, e.Message)
}

// NewRPCError constructs a JSON-RPC 2.0 error.
func NewRPCError(code int, message string, data ...any) *RPCError {
	err := &RPCError{Code: code, Message: message}
	if len(data) > 0 {
		err.Data = data[0]
	}
	return err
}

// InvalidParamsError constructs a -32602 Invalid params error.
func InvalidParamsError(format string, args ...any) *RPCError {
	return &RPCError{
		Code:    ErrCodeInvalidParams,
		Message: fmt.Sprintf(format, args...),
	}
}

// JSONRPCRequest represents an incoming JSON-RPC 2.0 request or notification.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// IsNotification reports whether the message is a JSON-RPC notification (no id field).
func (r *JSONRPCRequest) IsNotification() bool {
	return len(bytes.TrimSpace(r.ID)) == 0
}

// JSONRPCResponse represents an outgoing JSON-RPC 2.0 response.
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// JSONRPCNotification represents a server-initiated JSON-RPC 2.0 notification.
type JSONRPCNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// ServerInfo identifies the MCP server implementation.
type ServerInfo struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Instructions string `json:"-"`
}

// Implementation describes a client or server implementation in wire payloads.
type Implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// InitializeParams is sent by the client in the initialize request.
type InitializeParams struct {
	ProtocolVersion string         `json:"protocolVersion"`
	Capabilities    map[string]any `json:"capabilities,omitempty"`
	ClientInfo      Implementation `json:"clientInfo,omitempty"`
}

// ServerCapabilities declares the MCP capabilities supported by the server.
type ServerCapabilities struct {
	Tools     *ToolsCapability     `json:"tools,omitempty"`
	Resources *ResourcesCapability `json:"resources,omitempty"`
	Prompts   *PromptsCapability   `json:"prompts,omitempty"`
}

// ToolsCapability describes tool-related server capabilities.
type ToolsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

// ResourcesCapability describes resource-related server capabilities.
type ResourcesCapability struct {
	Subscribe   bool `json:"subscribe,omitempty"`
	ListChanged bool `json:"listChanged,omitempty"`
}

// PromptsCapability describes prompt-related server capabilities.
type PromptsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

// InitializeResult is returned by the server in response to initialize.
type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      Implementation     `json:"serverInfo"`
	Instructions    string             `json:"instructions,omitempty"`
}

// ToolAnnotations provides optional behavioral hints for MCP tools.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// Tool describes an MCP tool exposed via tools/list.
type Tool struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	InputSchema map[string]any   `json:"inputSchema"`
	Annotations *ToolAnnotations `json:"annotations,omitempty"`
}

// ContentBlock represents an entry in a ToolResult's content array.
type ContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// ToolResult is the output of tools/call.
type ToolResult struct {
	Content           []ContentBlock `json:"content"`
	StructuredContent any            `json:"structuredContent,omitempty"`
	IsError           bool           `json:"isError,omitempty"`
}

// ToolHandler handles a tools/call invocation.
// Returning an *RPCError sends a JSON-RPC protocol error.
// Returning any other non-nil error converts to a ToolResult with IsError: true.
type ToolHandler func(ctx context.Context, args json.RawMessage) (*ToolResult, error)

// CallToolParams is the input to tools/call.
type CallToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ListToolsResult is the output of tools/list.
type ListToolsResult struct {
	Tools []Tool `json:"tools"`
}

// Resource describes an MCP resource exposed via resources/list.
type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceTemplate describes a parameterized URI template exposed via resources/templates/list.
type ResourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceContent represents an item returned by resources/read.
type ResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// ResourceHandler resolves a resources/read request for the given URI.
type ResourceHandler func(ctx context.Context, uri string) (*ResourceContent, error)

// ListResourcesResult is the output of resources/list.
type ListResourcesResult struct {
	Resources []Resource `json:"resources"`
}

// ListResourceTemplatesResult is the output of resources/templates/list.
type ListResourceTemplatesResult struct {
	ResourceTemplates []ResourceTemplate `json:"resourceTemplates"`
}

// ReadResourceParams is the input to resources/read.
type ReadResourceParams struct {
	URI string `json:"uri"`
}

// ReadResourceResult is the output of resources/read.
type ReadResourceResult struct {
	Contents []ResourceContent `json:"contents"`
}

// PromptArg describes an argument accepted by an MCP prompt.
type PromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// Prompt describes an MCP prompt exposed via prompts/list.
type Prompt struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Arguments   []PromptArg `json:"arguments,omitempty"`
}

// PromptMessage represents a message in a prompts/get result.
type PromptMessage struct {
	Role    string       `json:"role"`
	Content ContentBlock `json:"content"`
}

// PromptResult is the output of prompts/get.
type PromptResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

// GetPromptParams is the input to prompts/get.
type GetPromptParams struct {
	Name      string            `json:"name"`
	Arguments map[string]string `json:"arguments,omitempty"`
}

// PromptHandler resolves a prompts/get request.
type PromptHandler func(ctx context.Context, args map[string]string) (*PromptResult, error)

// ListPromptsResult is the output of prompts/list.
type ListPromptsResult struct {
	Prompts []Prompt `json:"prompts"`
}

// --- Token-efficient helper constructors ---

// BoolPtr returns a pointer to v (convenience for ToolAnnotations).
func BoolPtr(v bool) *bool { return &v }

// CompactJSON marshals v into compact UTF-8 JSON without HTML escaping.
func CompactJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b, nil
}

// JSONResult serializes v into compact JSON inside a single text content block.
// It intentionally omits duplicate structuredContent (since tools do not declare
// outputSchema) to cut wire and LLM token consumption in half (~50% savings).
func JSONResult(v any) *ToolResult {
	b, err := CompactJSON(v)
	if err != nil {
		return ErrorResult(fmt.Sprintf("json encode error: %v", err))
	}
	return &ToolResult{
		Content: []ContentBlock{{Type: "text", Text: string(b)}},
	}
}

// StructuredJSONResult serializes v into both text content and structuredContent
// for callers that explicitly require MCP structuredContent.
func StructuredJSONResult(v any) *ToolResult {
	b, err := CompactJSON(v)
	if err != nil {
		return ErrorResult(fmt.Sprintf("json encode error: %v", err))
	}
	return &ToolResult{
		Content:           []ContentBlock{{Type: "text", Text: string(b)}},
		StructuredContent: v,
	}
}

// TextResult creates a concise text ToolResult.
func TextResult(text string) *ToolResult {
	return &ToolResult{
		Content: []ContentBlock{{Type: "text", Text: text}},
	}
}

// ImageResult returns a compact MCP image content block plus optional concise
// text metadata. Base64 image data and metadata are never duplicated.
func ImageResult(mimeType, base64Data string, meta map[string]any) *ToolResult {
	blocks := []ContentBlock{{
		Type:     "image",
		Data:     base64Data,
		MimeType: mimeType,
	}}
	if len(meta) > 0 {
		if b, err := CompactJSON(meta); err == nil {
			blocks = append(blocks, ContentBlock{Type: "text", Text: string(b)})
		}
	}
	return &ToolResult{Content: blocks}
}

// ErrorResult creates a tool-level error ToolResult (isError: true).
func ErrorResult(msg string) *ToolResult {
	return &ToolResult{
		Content: []ContentBlock{{Type: "text", Text: msg}},
		IsError: true,
	}
}

// ErrorfResult creates a formatted tool-level error ToolResult (isError: true).
func ErrorfResult(format string, args ...any) *ToolResult {
	return ErrorResult(fmt.Sprintf(format, args...))
}

// JSONErrorResult creates a structured tool-level error ToolResult (isError: true).
func JSONErrorResult(code, message string, detail ...any) *ToolResult {
	payload := map[string]any{
		"error":   code,
		"message": message,
	}
	if len(detail) > 0 && detail[0] != nil {
		payload["detail"] = detail[0]
	}
	b, err := CompactJSON(payload)
	if err != nil {
		return ErrorResult(message)
	}
	return &ToolResult{
		Content: []ContentBlock{{Type: "text", Text: string(b)}},
		IsError: true,
	}
}

// JSONResourceContent builds a compact JSON ResourceContent item.
func JSONResourceContent(uri string, v any) (*ResourceContent, error) {
	b, err := CompactJSON(v)
	if err != nil {
		return nil, err
	}
	return &ResourceContent{
		URI:      uri,
		MimeType: "application/json",
		Text:     string(b),
	}, nil
}

// DecodeArgs decodes raw JSON tool arguments into T.
// Returns an *RPCError with ErrCodeInvalidParams if decoding fails.
func DecodeArgs[T any](raw json.RawMessage) (T, error) {
	var out T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return out, nil
	}
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return out, InvalidParamsError("invalid arguments: %v", err)
	}
	return out, nil
}

// AsRPCError extracts an *RPCError from err if present.
func AsRPCError(err error) (*RPCError, bool) {
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) {
		return rpcErr, true
	}
	return nil, false
}
