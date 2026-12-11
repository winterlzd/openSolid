package mcp

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// NormalizeLoopbackAddr normalizes addr and guarantees it targets a loopback interface.
// Empty addr defaults to DefaultAddr ("127.0.0.1:1206").
// Wildcard host forms like ":0" or ":1206" are pinned to "127.0.0.1:<port>".
// Any non-loopback host returns an error to prevent accidental LAN exposure.
func NormalizeLoopbackAddr(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return DefaultAddr, nil
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	if host == "" {
		return net.JoinHostPort("127.0.0.1", port), nil
	}
	if !isLoopbackHost(host) {
		return "", fmt.Errorf("MCP server must bind to loopback only, refusing %q", addr)
	}
	return net.JoinHostPort(host, port), nil
}

// isLoopbackHost reports whether host refers exclusively to the local machine.
func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// ValidateHost enforces DNS-rebinding protection on the HTTP Host header.
// Allows localhost, 127.0.0.1, and [::1] (with optional port).
func ValidateHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return true
	}
	// Try splitting host:port; if no port, validate raw host.
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		// Handle bare IPv6 "[::1]" or bare hostname "localhost" or "127.0.0.1".
		h = host
	}
	return isLoopbackHost(h)
}

// ValidateOrigin enforces DNS-rebinding protection per the MCP Streamable HTTP spec:
//   - Clients without an Origin header (CLI tools, native SDK agents, curl) are allowed.
//   - Browser requests with an Origin header are allowed only if the Origin host is
//     localhost, 127.0.0.1, or ::1 (with http or https scheme).
//   - All other origins are rejected.
func ValidateOrigin(origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	if strings.EqualFold(origin, "null") {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Host == "" {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

// applyLoopbackCORS sets permissive CORS headers only when an explicit loopback
// Origin header is present on the request.
func applyLoopbackCORS(w http.ResponseWriter, origin string) {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "POST, GET, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept, Mcp-Session-Id, MCP-Protocol-Version")
	w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, MCP-Protocol-Version")
}
