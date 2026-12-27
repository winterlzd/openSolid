package main

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Match mygo/ipc.go wire serialization (encoding/json/v2 encodes nil slices as []
// rather than null, matching the runtime behavior in WKWebView/WebView2/WebKitGTK).
var e2eJSONOpts = json.JoinOptions(
	jsonv1.FormatDurationAsNano(true),
	jsontext.EscapeForJS(true),
)

type e2eBridge struct {
	mu  sync.RWMutex
	svc *Solid
}

func newE2EBridge() *e2eBridge {
	return &e2eBridge{svc: newSolid()}
}

func (b *e2eBridge) reset() Snapshot {
	b.mu.Lock()
	b.svc = newSolid()
	snap := b.svc.State()
	b.mu.Unlock()
	return snap
}

func (b *e2eBridge) current() *Solid {
	b.mu.RLock()
	svc := b.svc
	b.mu.RUnlock()
	return svc
}

func (b *e2eBridge) handler(distDir string) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/__e2e/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		snap := b.reset()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": snap})
	})

	mux.HandleFunc("/__e2e/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"result": b.current().State()})
	})

	// A deterministic pause at the worker boundary lets a real browser send
	// Esc while a small model is rebuilding. Only the test bridge has this hook.
	mux.HandleFunc("POST /__e2e/wait-for-rebuild", func(w http.ResponseWriter, r *http.Request) {
		s := b.current()
		started := make(chan struct{})
		s.mu.Lock()
		s.activatePart = func(ctx context.Context, _ *cad.Document, _, _ *cad.BuildResult) error {
			s.mu.Lock()
			s.activatePart = nil
			s.mu.Unlock()
			close(started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(8 * time.Second):
				return fmt.Errorf("Esc did not reach the worker")
			}
		}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.(http.Flusher).Flush()
		select {
		case <-started:
			fmt.Fprint(w, "true")
		case <-r.Context().Done():
		case <-time.After(8 * time.Second):
			fmt.Fprint(w, "false")
		}
	})

	// Seed a damaged support as it could arrive from a saved document. A
	// normal feature edit would correctly reject the dangling downstream node.
	mux.HandleFunc("POST /__e2e/split-support", func(w http.ResponseWriter, r *http.Request) {
		s := b.current()
		d := cad.NewPresetPart("block")
		var base cad.TopoID
		for _, f := range d.Rebuild().BodyTess[0].FaceGroups {
			if f.Normal.Z > .99 {
				base = f.ID
			}
		}
		line := &cad.Sketch{ID: "divider", Name: "分割草图", Plane: cad.PlaneXY(), Hidden: true, Entities: []*cad.Entity{{ID: "cutLine", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-24, 0), cad.V2(24, 0)}}}}
		child := &cad.Sketch{ID: "supported", Name: "下游草图", Plane: cad.PlaneXY(), SupportRef: &cad.SupportRef{Kind: "face", Face: &cad.FaceRef{TopoID: base}}}
		d.Sketches = append(d.Sketches, line, child)
		d.Features = append(d.Features, &cad.Feature{ID: "divide", Name: "分割线", Kind: cad.FeatSplitLine, SketchID: line.ID, TargetFaces: []cad.FaceRef{{TopoID: base}}})
		build := d.RebuildFrom(nil)
		s.mu.Lock()
		tab := s.ws.activeTab()
		tab.partDoc, tab.partBuild = d, build
		tab.bodyRev++
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"problem": build.SupportErrors[child.ID]})
	})

	mux.HandleFunc("/rpc/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		fullName := strings.TrimPrefix(r.URL.Path, "/rpc/")
		methodName, ok := strings.CutPrefix(fullName, "Solid.")
		if !ok || methodName == "" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": fmt.Sprintf("unknown target: %s", fullName)})
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		res, code, err := invokeSolidRPC(r.Context(), b.current(), methodName, body)
		if err != nil {
			writeJSON(w, code, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": res})
	})

	fs := http.FileServer(http.Dir(distDir))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			target := filepath.Join(distDir, filepath.Clean(r.URL.Path))
			if info, err := os.Stat(target); err == nil && !info.IsDir() {
				fs.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFile(w, r, filepath.Join(distDir, "index.html"))
	})

	return mux
}

func invokeSolidRPC(ctx context.Context, svc *Solid, methodName string, rawArgs []byte) (any, int, error) {
	v := reflect.ValueOf(svc)
	m := v.MethodByName(methodName)
	if !m.IsValid() && len(methodName) > 0 {
		capName := strings.ToUpper(methodName[:1]) + methodName[1:]
		m = v.MethodByName(capName)
	}
	if !m.IsValid() {
		return nil, http.StatusNotFound, fmt.Errorf("method Solid.%s not found", methodName)
	}

	mType := m.Type()
	var argsRaw []jsontext.Value
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &argsRaw, e2eJSONOpts); err != nil {
			return nil, http.StatusBadRequest, fmt.Errorf("invalid args array: %w", err)
		}
	}
	in := make([]reflect.Value, mType.NumIn())
	// Like mygo, supply the caller context separately from serialized arguments.
	first := 0
	if len(in) != 0 && mType.In(0) == reflect.TypeFor[context.Context]() {
		in[0], first = reflect.ValueOf(ctx), 1
	}
	if len(argsRaw) != len(in)-first {
		return nil, http.StatusBadRequest, fmt.Errorf("Solid.%s expects %d args, got %d", methodName, len(in)-first, len(argsRaw))
	}
	for i := first; i < len(in); i++ {
		argPtr := reflect.New(mType.In(i))
		if err := json.Unmarshal(argsRaw[i-first], argPtr.Interface(), e2eJSONOpts); err != nil {
			return nil, http.StatusBadRequest, fmt.Errorf("arg %d for Solid.%s: %w", i, methodName, err)
		}
		in[i] = argPtr.Elem()
	}

	out := m.Call(in)
	errType := reflect.TypeFor[error]()
	switch len(out) {
	case 0:
		return nil, http.StatusOK, nil
	case 1:
		if out[0].Type().Implements(errType) {
			if !out[0].IsNil() {
				return nil, http.StatusBadRequest, out[0].Interface().(error)
			}
			return nil, http.StatusOK, nil
		}
		return out[0].Interface(), http.StatusOK, nil
	case 2:
		if out[1].Type().Implements(errType) && !out[1].IsNil() {
			return nil, http.StatusBadRequest, out[1].Interface().(error)
		}
		return out[0].Interface(), http.StatusOK, nil
	default:
		return nil, http.StatusInternalServerError, fmt.Errorf("unsupported signature for Solid.%s", methodName)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v, e2eJSONOpts)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// TestE2EServe starts a live headless HTTP JSON-RPC + static dist/ server when
// OPEN_SOLID_E2E_PORT is set, allowing Playwright WebGL E2E suites to drive
// the real Solid service & Go CAD kernel without AppKit/WebView overhead.
func TestE2EServe(t *testing.T) {
	port := strings.TrimSpace(os.Getenv("OPEN_SOLID_E2E_PORT"))
	if port == "" {
		t.Skip("OPEN_SOLID_E2E_PORT not set")
	}
	distDir := os.Getenv("OPEN_SOLID_E2E_DIST")
	if distDir == "" {
		distDir = "dist"
	}
	if _, err := os.Stat(filepath.Join(distDir, "index.html")); err != nil {
		t.Fatalf("missing frontend build at %s (run bun run build:web first): %v", distDir, err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("listen 127.0.0.1:%s: %v", port, err)
	}
	defer ln.Close()

	bridge := newE2EBridge()
	if path := os.Getenv("OPEN_SOLID_E2E_EXAMPLE"); path != "" {
		if _, err := bridge.current().OpenPath(path); err != nil {
			t.Fatal(err)
		}
	}
	srv := &http.Server{Handler: bridge.handler(distDir)}

	fmt.Printf("E2E_LISTEN=http://%s\n", ln.Addr().String())
	_ = os.Stdout.Sync()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		_ = srv.Close()
	}()

	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		t.Fatalf("serve error: %v", err)
	}
}

// TestBrowserInteractions owns its server. Only loopback requests from the
// isolated test browser are needed, with a fresh in-memory document per case.
func TestBrowserInteractions(t *testing.T) {
	if os.Getenv("OPEN_SOLID_E2E_BROWSER") != "1" {
		t.Skip("run bun run test:interactions with Node and Chrome/Chromium installed")
	}
	dist := os.Getenv("OPEN_SOLID_E2E_DIST")
	if dist == "" {
		dist = "dist"
	}
	bridge := newE2EBridge()
	if path := os.Getenv("OPEN_SOLID_E2E_EXAMPLE"); os.Getenv("OPEN_SOLID_E2E_FOCUS") == "assembly-navigation" && path != "" {
		if _, err := bridge.current().OpenPath(path); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("OPEN_SOLID_E2E_FOCUS") == "solidworks-export" {
		requireSLDPRT(t)
		dir := t.TempDir()
		// Only replace the OS picker. Exercise the actual commands, filters,
		// writers, readback and publication in a private folder.
		bridge.current().saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
			if len(o.Filters) == 0 || len(o.Filters[0].Extensions) != 1 {
				return "", fmt.Errorf("missing file filter")
			}
			prefix := "export"
			if len(o.Filters) == 2 {
				prefix = "save"
			}
			return filepath.Join(dir, prefix+"."+o.Filters[0].Extensions[0]), nil
		}
	}
	server := httptest.NewServer(bridge.handler(dist))
	defer server.Close()
	script := "scripts/verify-interactions.mjs"
	if os.Getenv("OPEN_SOLID_E2E_FOCUS") == "advanced" {
		script = "tests/advanced_interactions.mjs"
	}
	cmd := exec.CommandContext(t.Context(), "node", script, server.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

// Test the zero-dependency SDK against a real server without touching a user's
// desktop, the default port or an existing document.
func TestPythonMCPInteractions(t *testing.T) {
	if os.Getenv("OPEN_SOLID_E2E_SDK") != "1" {
		t.Skip("set OPEN_SOLID_E2E_SDK=1 to run the Python MCP client")
	}
	t.Setenv("OPEN_SOLID_MCP_DISABLED", "")
	t.Setenv("OPEN_SOLID_MCP_ADDR", "127.0.0.1:0")
	srv, stop := startMCPServer(newSolid())
	defer stop()
	cmd := exec.CommandContext(t.Context(), "python3", "-B", "tests/live_text_client.py", "http://"+srv.Addr()+"/mcp?profile=text")
	cmd.Dir = filepath.Join("..", "sdk", "python")
	cmd.Env = append(os.Environ(), "PYTHONPATH=.", "PYTHONOPTIMIZE=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
