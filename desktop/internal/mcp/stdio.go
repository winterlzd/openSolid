package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// ServeStdio runs one private MCP session without opening a network socket.
// Calls run in input order, including dependent edits sent back-to-back.
// The caller owns both streams and closes the input to end a blocked read.
func (s *Server) ServeStdio(ctx context.Context, input io.Reader, output io.Writer) error {
	var sess *session
	defer func() {
		if sess != nil {
			s.sessions.delete(sess.id)
		}
	}()
	reader := bufio.NewReaderSize(input, 32<<10)
	writer := json.NewEncoder(output)
	writer.SetEscapeHTML(false)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, oversized, err := readMessage(reader, s.maxBodyBytes)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		req, failure := parseMessage(line, oversized)
		if failure != nil {
			if err := writer.Encode(errorResponse(nil, failure)); err != nil {
				return err
			}
			continue
		}
		if req == nil {
			continue
		}
		if sess == nil && req.Method != "initialize" && req.Method != "ping" {
			if !req.IsNotification() {
				resp := errorResponse(req.ID, NewRPCError(ErrCodeInvalidRequest, "initialize the MCP session first"))
				if err := writer.Encode(resp); err != nil {
					return err
				}
			}
			continue
		}
		response, created := s.dispatchRequest(ctx, req, sess)
		if created != nil {
			sess = created
		}
		if response == nil {
			continue
		}
		// The stdio catalog is fixed for the lifetime of this process.
		if init, ok := response.Result.(*InitializeResult); ok {
			c := init.Capabilities
			if c.Tools != nil {
				c.Tools.ListChanged = false
			}
			if c.Resources != nil {
				c.Resources.ListChanged = false
			}
			if c.Prompts != nil {
				c.Prompts.ListChanged = false
			}
		}
		if err := writer.Encode(response); err != nil {
			return err
		}
	}
}

// Drain the remainder of a long line so its tail cannot be treated as a
// second request. ReadLine also recognizes CRLF on Windows.
func readMessage(reader *bufio.Reader, limit int64) (line []byte, oversized bool, err error) {
	for {
		fragment, more, err := reader.ReadLine()
		if errors.Is(err, io.EOF) && (len(line) > 0 || oversized) {
			return bytes.TrimSpace(line), oversized, nil
		}
		if err != nil {
			return nil, false, err
		}
		if int64(len(line))+int64(len(fragment)) > limit {
			oversized = true
		}
		if !oversized {
			line = append(line, fragment...)
		}
		if !more {
			return bytes.TrimSpace(line), oversized, nil
		}
	}
}

func parseMessage(line []byte, oversized bool) (*JSONRPCRequest, *RPCError) {
	if oversized {
		return nil, NewRPCError(ErrCodeInvalidRequest, "request exceeds MCP message size limit")
	}
	if len(line) == 0 {
		return nil, nil
	}
	if !utf8.Valid(line) || !json.Valid(line) {
		return nil, NewRPCError(ErrCodeParse, "expected one UTF-8 JSON message per line")
	}
	var req JSONRPCRequest
	if line[0] != '{' || json.Unmarshal(line, &req) != nil || req.JSONRPC != "2.0" {
		return nil, NewRPCError(ErrCodeInvalidRequest, "expected one JSON-RPC 2.0 object per line")
	}
	if !req.IsNotification() {
		c := req.ID[0]
		if c != '"' && c != '-' && (c < '0' || c > '9') {
			return nil, NewRPCError(ErrCodeInvalidRequest, "request id must be a number or string")
		}
	}
	if req.Method == "" {
		// Accept client responses silently. An unrecognized object is not
		// a notification and must produce a protocol error.
		var response struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if !req.IsNotification() && json.Unmarshal(line, &response) == nil && (response.Result != nil || response.Error != nil) {
			return nil, nil
		}
		return nil, NewRPCError(ErrCodeInvalidRequest, "missing JSON-RPC method")
	}
	return &req, nil
}
